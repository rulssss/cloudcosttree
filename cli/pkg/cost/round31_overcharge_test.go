package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 31 pivoted the gap-sweep from silent-$0 / underprice bugs to
// overcharge bugs — cases where the tool produces a confidently-too-high
// number. These cover the two shipped fixes.

// --- Fix 1: ASG/node group without desired_capacity prices at min_size ----

// TestResourceCountUnsetDesiredCapacityUsesMinSize is the core of round 31's
// flagship fix. AWS's CreateAutoScalingGroup reference: "If you do not
// specify a desired capacity, the default is the minimum size of the group."
// The parser sets both AutoScalingMax and AutoScalingMin when a plan doesn't
// resolve desired_capacity; resourceCount must pick the min.
func TestResourceCountUnsetDesiredCapacityUsesMinSize(t *testing.T) {
	got := resourceCount(model.Resource{AutoScalingMin: 2, AutoScalingMax: 20})
	if got != 2 {
		t.Errorf("resourceCount(min=2,max=20) = %d, want 2 (AWS launches min_size when desired_capacity is unset; pricing at max_size was a ~10x overcharge)", got)
	}
}

// TestEstimateASGFleetPricesAtMinNotMax is end-to-end: a fleet with min_size
// 2 / max_size 20 and no resolved desired count, plus a per-node root
// volume, must price at 2 nodes, not 20 — compute and the round-27/28 EBS
// child both.
func TestEstimateASGFleetPricesAtMinNotMax(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {"us-east-1": {
    "ec2_hourly": {"m5.large": 0.096},
    "ebs_monthly_per_gb": {"gp2": 0.10},
    "s3_monthly_per_gb": {"standard": 0.023},
    "efs_monthly_per_gb": {"standard": 0.30},
    "os_hourly_multiplier": {"linux": 1},
    "resource_hourly": {"nat_gateway": 0.045}
  }}
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	calc := NewCalculator(catalog)

	infra := model.Infrastructure{
		Name: "test",
		Resources: []model.Resource{{
			Type: "ec2", Name: "workers", InstanceType: "m5.large", OS: "linux",
			AutoScalingMin: 2, AutoScalingMax: 20,
			Children: []model.Resource{
				{Type: "ebs", Name: "workers-root", SizeGB: 100, VolumeType: "gp2", AutoScalingMin: 2, AutoScalingMax: 20},
			},
		}},
	}
	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	perNode := 0.096 + monthlyToHourly(0.10*100)
	want := 2 * perNode
	if diff := breakdown.Hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("fleet hourly = %v, want %v (2 nodes = min_size, not 20 = max_size)", breakdown.Hourly, want)
	}
}

// --- Fix 2: RDS automated-backup storage phantom charge ------------------

func rdsBackupTestCatalog(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {"us-east-1": {
    "ec2_hourly": {"t3.micro": 0.0104},
    "ebs_monthly_per_gb": {"gp2": 0.10},
    "s3_monthly_per_gb": {"standard": 0.023},
    "efs_monthly_per_gb": {"standard": 0.30},
    "os_hourly_multiplier": {"linux": 1},
    "resource_hourly": {"nat_gateway": 0.045, "rds": 0.171},
    "rds_instance_hourly": {"db.m5.large": 0.171},
    "rds_backup_retention_price_per_gb_day": 0.0031233
  }}
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// TestRDSBackupNoPhantomChargeWithoutUsage: a plain 500 GB RDS instance with
// 30-day retention and no measured BackupStorage must add $0 of backup-
// storage cost (AWS's free allocation covers backups up to 100% of DB
// storage). Before round 31 this added perGBDay*500*30 ~= $47/mo of phantom
// cost.
func TestRDSBackupNoPhantomChargeWithoutUsage(t *testing.T) {
	catalog := rdsBackupTestCatalog(t)
	base := model.Resource{Type: "rds", Name: "db", InstanceType: "db.m5.large", Engine: "mysql", OS: "linux", SizeGB: 500, VolumeType: "gp2"}
	noBackup, err := catalog.HourlyRate(base)
	if err != nil {
		t.Fatalf("HourlyRate (no backup): %v", err)
	}
	withRetention := base
	withRetention.BackupDays = 30
	got, err := catalog.HourlyRate(withRetention)
	if err != nil {
		t.Fatalf("HourlyRate (30-day retention): %v", err)
	}
	if diff := got - noBackup; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("30-day retention added %v/hr of backup cost, want 0 (free allocation covers backups up to DB storage)", diff)
	}
}

// TestRDSBackupChargesOnlyExcessOverFreeAllocation: with a measured
// BackupStorage above the DB's own storage, only the excess bills, per
// GB-month, NOT multiplied by retention days.
func TestRDSBackupChargesOnlyExcessOverFreeAllocation(t *testing.T) {
	catalog := rdsBackupTestCatalog(t)
	base := model.Resource{Type: "rds", Name: "db", InstanceType: "db.m5.large", Engine: "mysql", OS: "linux", SizeGB: 100, VolumeType: "gp2"}
	baseHourly, err := catalog.HourlyRate(base)
	if err != nil {
		t.Fatalf("HourlyRate base: %v", err)
	}

	r := base
	r.BackupDays = 30
	r.BackupStorage = 400 // 300 GB above the 100 GB free allocation
	got, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	perGBMonth := 0.0031233 * (HoursPerMonth / 24.0)
	wantExtra := monthlyToHourly(perGBMonth * 300)
	if diff := (got - baseHourly) - wantExtra; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("backup cost = %v/hr, want %v/hr (300 GB excess x per-GB-month, no x days)", got-baseHourly, wantExtra)
	}

	// Doubling the retention window must NOT change the charge — the old
	// code multiplied by BackupDays.
	r60 := r
	r60.BackupDays = 60
	got60, err := catalog.HourlyRate(r60)
	if err != nil {
		t.Fatalf("HourlyRate 60-day: %v", err)
	}
	if diff := got60 - got; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("60-day retention priced %v/hr vs 30-day %v/hr — must be equal (backup storage is not days * full size)", got60, got)
	}
}
