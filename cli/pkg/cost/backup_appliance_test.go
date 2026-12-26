package cost

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// eu-south-2's real AWSBackup rates (checked 2026-12-23) for the backup
// appliance: vault Warm 0.132 / Cold 0.0385 per GB-month, $16.50 per
// node-month, $0.11 per local snapshot, $0.011 per log-backup
// recovery-point-hour (MSSQL/Oracle only), $0.022 per GB copied from a
// vault back to the appliance.
func euSouth2BackupCatalog() *PriceCatalog {
	return &PriceCatalog{
		backupVaultWarmStorageGBMonthly:     map[string]float64{"mssql_database": 0.132, "vmware_vm": 0.132},
		backupVaultColdStorageGBMonthly:     map[string]float64{"mssql_database": 0.0385, "vmware_vm": 0.0385},
		backupApplianceNodeMonthly:          16.5,
		backupApplianceSnapshotFee:          map[string]float64{"mssql_database": 0.11, "vmware_vm": 0.11},
		backupApplianceLogBackupRPHourly:    map[string]float64{"mssql_database": 0.011},
		backupApplianceCopyToAppliancePerGB: map[string]float64{"mssql_database": 0.022, "vmware_vm": 0.022},
	}
}

func TestUsageBasedMonthlyBackupApplianceFees(t *testing.T) {
	p := euSouth2BackupCatalog()
	got, ok := p.UsageBasedMonthly(model.Resource{
		Type: "backup_vault", MonthlyUsageQuantity: 1000, BackupVaultProtectedResourceType: "mssql_database",
		BackupApplianceNodes: 2, BackupApplianceMonthlySnapshots: 300, BackupApplianceLogBackupRecoveryPointHours: 720,
		BackupApplianceCopyToApplianceGB: 200,
	})
	want := 1000*0.132 + 2*16.5 + 300*0.11 + 720*0.011 + 200*0.022
	if !ok || math.Abs(got-want) > 1e-9 {
		t.Errorf("full = %v, %v; want %v (storage + nodes + snapshots + log backups)", got, ok, want)
	}

	// Nodes alone: the appliance fee is per node, whatever it protects.
	got, ok = p.UsageBasedMonthly(model.Resource{Type: "backup_vault", BackupApplianceNodes: 3})
	if !ok || math.Abs(got-3*16.5) > 1e-9 {
		t.Errorf("nodes only = %v, %v; want %v", got, ok, 3*16.5)
	}
}

func TestUsageBasedMonthlyBackupApplianceMissingRateIsUnpriced(t *testing.T) {
	p := euSouth2BackupCatalog()
	cases := map[string]model.Resource{
		// VMware VMs take no log backups: no rate, never a partial figure.
		"log backups for vmware_vm": {Type: "backup_vault", MonthlyUsageQuantity: 100, BackupVaultProtectedResourceType: "vmware_vm", BackupApplianceLogBackupRecoveryPointHours: 10},
		"snapshots with no type":    {Type: "backup_vault", BackupApplianceMonthlySnapshots: 10},
		"snapshots for s3":          {Type: "backup_vault", BackupVaultProtectedResourceType: "s3", BackupApplianceMonthlySnapshots: 10},
		"copy to appliance for s3":  {Type: "backup_vault", BackupVaultProtectedResourceType: "s3", BackupApplianceCopyToApplianceGB: 50},
	}
	for name, r := range cases {
		if got, ok := p.UsageBasedMonthly(r); ok {
			t.Errorf("%s = %v, want unpriced", name, got)
		}
	}

	noNodeRate := euSouth2BackupCatalog()
	noNodeRate.backupApplianceNodeMonthly = 0
	if got, ok := noNodeRate.UsageBasedMonthly(model.Resource{Type: "backup_vault", MonthlyUsageQuantity: 100, BackupVaultProtectedResourceType: "vmware_vm", BackupApplianceNodes: 1}); ok {
		t.Errorf("nodes with no node rate = %v, want unpriced", got)
	}
}

// A declared count with no rate says why, instead of the generic "pass
// --with-usage" message (the user already passed a usage file).
func TestHourlyRateBackupVaultUnpricedReason(t *testing.T) {
	p := euSouth2BackupCatalog()
	for want, r := range map[string]model.Resource{
		"mssql_database and oracledb_database only": {Type: "backup_vault", MonthlyUsageQuantity: 100, BackupVaultProtectedResourceType: "vmware_vm", BackupApplianceLogBackupRecoveryPointHours: 10},
		"needs a backup_resource_type":              {Type: "backup_vault", MonthlyUsageQuantity: 100},
		"pass --with-usage":                         {Type: "backup_vault"},
	} {
		_, err := p.HourlyRate(r)
		if !errors.Is(err, ErrUnpriced) || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want ErrUnpriced containing %q", err, want)
		}
	}
}

// A usage entry that declares only zeros (monthly_gb: 0) is a vault that
// stores nothing: $0, not "billed by real usage". Nodes declared next to
// it are still priced (backup_appliance_nodes isn't a volume field, so the
// entry is zero-traffic all the same).
func TestBackupVaultDeclaredZeroUsageIsFree(t *testing.T) {
	p := euSouth2BackupCatalog()

	zero := model.Resource{Type: "backup_vault", DeclaredZeroUsage: true}
	if got, ok := p.UsageBasedMonthly(zero); !ok || got != 0 {
		t.Errorf("declared zero = %v, %v; want 0, true", got, ok)
	}
	if hourly, err := p.HourlyRate(zero); err != nil || hourly != 0 {
		t.Errorf("HourlyRate(declared zero) = %v, %v; want 0, nil", hourly, err)
	}

	nodes := model.Resource{Type: "backup_vault", DeclaredZeroUsage: true, BackupApplianceNodes: 2}
	if got, ok := p.UsageBasedMonthly(nodes); !ok || math.Abs(got-2*16.5) > 1e-9 {
		t.Errorf("declared zero + 2 nodes = %v, %v; want %v", got, ok, 2*16.5)
	}

	// A declared count with no rate still makes it unpriced, zero or not.
	if got, ok := p.UsageBasedMonthly(model.Resource{Type: "backup_vault", DeclaredZeroUsage: true, BackupVaultProtectedResourceType: "vmware_vm", BackupApplianceLogBackupRecoveryPointHours: 10}); ok {
		t.Errorf("zero storage + log backups for vmware_vm = %v, want unpriced", got)
	}
}
