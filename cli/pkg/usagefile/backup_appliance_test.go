package usagefile

import (
	"os"
	"path/filepath"
	"testing"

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
