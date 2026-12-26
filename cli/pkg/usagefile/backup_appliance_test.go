package usagefile

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestApplySetsBackupApplianceCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.yml")
	const yml = `version: "1.0"
resources:
  aws_backup_vault.onprem:
    monthly_gb: 1000
    backup_resource_type: mssql_database
    backup_appliance_nodes: 2
    monthly_snapshots: 300
    monthly_log_backup_recovery_point_hours: 720
    monthly_copy_to_appliance_gb: 200
`
	if err := os.WriteFile(path, []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	infra := model.Infrastructure{Resources: []model.Resource{{Type: "backup_vault", Name: "onprem", Address: "aws_backup_vault.onprem"}}}
	r := Apply(infra, file).Resources[0]
	if r.BackupApplianceNodes != 2 || r.BackupApplianceMonthlySnapshots != 300 || r.BackupApplianceLogBackupRecoveryPointHours != 720 {
		t.Errorf("appliance counts = %d/%v/%v, want 2/300/720", r.BackupApplianceNodes, r.BackupApplianceMonthlySnapshots, r.BackupApplianceLogBackupRecoveryPointHours)
	}
	if r.BackupApplianceCopyToApplianceGB != 200 {
		t.Errorf("BackupApplianceCopyToApplianceGB = %v, want 200", r.BackupApplianceCopyToApplianceGB)
	}
	if r.MonthlyUsageQuantity != 1000 || r.BackupVaultProtectedResourceType != "mssql_database" {
		t.Errorf("storage = %v %q, want 1000 mssql_database", r.MonthlyUsageQuantity, r.BackupVaultProtectedResourceType)
	}
}

// monthly_gb: 0 through the real usage file and the real price catalog:
// $0 for the vault alone, the appliance node fee when nodes are declared
// next to it, and still unpriced when nothing is declared.
func TestBackupVaultZeroUsageThroughCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.yml")
	const yml = `version: "1.0"
resources:
  aws_backup_vault.zero:
    monthly_gb: 0
  aws_backup_vault.nodes:
    monthly_gb: 0
    backup_appliance_nodes: 2
`
	if err := os.WriteFile(path, []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion("../../../data/prices.json", "us-east-1")
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	infra := Apply(model.Infrastructure{Resources: []model.Resource{
		{Type: "backup_vault", Name: "zero", Address: "aws_backup_vault.zero"},
		{Type: "backup_vault", Name: "nodes", Address: "aws_backup_vault.nodes"},
		{Type: "backup_vault", Name: "unset", Address: "aws_backup_vault.unset"},
	}}, file)

	if hourly, err := catalog.HourlyRate(infra.Resources[0]); err != nil || hourly != 0 {
		t.Errorf("monthly_gb: 0 = %v, %v; want $0", hourly, err)
	}
	nodeMonthly, ok := catalog.UsageBasedMonthly(model.Resource{Type: "backup_vault", BackupApplianceNodes: 1})
	if !ok || nodeMonthly <= 0 {
		t.Fatalf("the catalog has no appliance node rate (%v, %v)", nodeMonthly, ok)
	}
	if got, ok := catalog.UsageBasedMonthly(infra.Resources[1]); !ok || math.Abs(got-2*nodeMonthly) > 1e-9 {
		t.Errorf("monthly_gb: 0 + 2 nodes = %v, %v; want 2 x %v", got, ok, nodeMonthly)
	}
	if _, err := catalog.HourlyRate(infra.Resources[2]); !errors.Is(err, cost.ErrUnpriced) {
		t.Errorf("no usage entry: err = %v, want ErrUnpriced", err)
	}
}
