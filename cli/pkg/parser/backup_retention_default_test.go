package parser

import "testing"

// An RDS/Aurora/DocumentDB resource that doesn't declare its backup
// retention gets AWS's default of 1 day, not 0 (which in AWS means backups
// are disabled). Found verifying the well-architected policy pack: a
// "backups must be enabled" rule flagged every undeclared database.
func TestBackupRetentionDefaultsToAWSDefault(t *testing.T) {
	cases := []struct {
		name string
		got  int
		want int
	}{
		{"terraform absent", backupRetentionDays(map[string]interface{}{}, "backup_retention_period"), 1},
		{"terraform unknown until apply", backupRetentionDays(map[string]interface{}{"backup_retention_period": nil}, "backup_retention_period"), 1},
		{"terraform declared 0 (disabled)", backupRetentionDays(map[string]interface{}{"backup_retention_period": float64(0)}, "backup_retention_period"), 0},
		{"terraform declared 14", backupRetentionDays(map[string]interface{}{"backup_retention_period": float64(14)}, "backup_retention_period"), 14},
		{"cloudformation absent", cfnBackupRetentionDays(map[string]interface{}{}, nil), 1},
		{"cloudformation declared 0", cfnBackupRetentionDays(map[string]interface{}{"BackupRetentionPeriod": float64(0)}, nil), 0},
		{"cloudformation declared 7", cfnBackupRetentionDays(map[string]interface{}{"BackupRetentionPeriod": "7"}, nil), 7},
		{"pulumi absent", pulumiBackupRetentionDays(map[string]interface{}{}), 1},
		{"pulumi declared 0", pulumiBackupRetentionDays(map[string]interface{}{"backupRetentionPeriod": float64(0)}), 0},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, c.got, c.want)
		}
	}
}
