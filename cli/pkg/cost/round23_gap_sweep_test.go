package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateRDSStorageUsesRDSOwnRateNotEBS covers a round-23 finding:
// "rds" storage (aws_db_instance's real declared storage_capacity) reused
// plain EC2 EBS's per-GB rate instead of RDS's own real, separate storage
// SKU -- confirmed against the real bulk offer file: RDS gp3 is $0.115/GB-mo
// vs EC2 EBS gp3's $0.08/GB-mo in us-east-1, a ~44% underprice. Multi-AZ's
// real RDS storage rate is a clean, uniform 2x Single-AZ's for every
// storage_type, selected directly via resource.MultiAZ rather than through
// the generic per-engine compute multiplier (which would apply the wrong,
// non-2x ratio for SQL Server/Oracle editions).
func TestHourlyRateRDSStorageUsesRDSOwnRateNotEBS(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10, "gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"kms_key": 1.0},
      "rds_instance_hourly": {"db.t3.micro": 0.017},
      "rds_storage_single_az_per_gb_month": {"gp3": 0.115},
      "rds_storage_multi_az_per_gb_month": {"gp3": 0.23}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	singleAZ, err := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.t3.micro", VolumeType: "gp3", SizeGB: 100})
	if err != nil {
		t.Fatalf("HourlyRate(Single-AZ): %v", err)
	}
	wantSingleAZ := 0.017 + monthlyToHourly(100*0.115)
	if !almostEqual(singleAZ, wantSingleAZ) {
		t.Errorf("HourlyRate(Single-AZ) = %v, want %v (RDS's own $0.115/GB-mo rate, not EBS's $0.08)", singleAZ, wantSingleAZ)
	}

	multiAZ, err := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.t3.micro", VolumeType: "gp3", SizeGB: 100, MultiAZ: true})
	if err != nil {
		t.Fatalf("HourlyRate(Multi-AZ): %v", err)
	}
	// No rds_multiaz_multiplier configured in this fixture, so compute
	// stays at the Single-AZ instance rate -- isolates the storage
	// component's own real 2x Multi-AZ premium.
	wantMultiAZ := 0.017 + monthlyToHourly(100*0.23)
	if !almostEqual(multiAZ, wantMultiAZ) {
		t.Errorf("HourlyRate(Multi-AZ) = %v, want %v (RDS storage's own real 2x Multi-AZ rate)", multiAZ, wantMultiAZ)
	}
}

// TestHourlyRateRDSStorageFallsBackToEBSRateWhenCatalogMissingRDSRate covers
// the transitional case: a price catalog that hasn't been regenerated since
// rdsStoragePerGBMonthPrices was added has no rds_storage_single_az_per_gb_month
// entry at all -- must fall back to the old ebs_monthly_per_gb rate rather
// than going unpriced, the same "never a regression, only an improvement
// when known" posture every other real-rate-when-known field in this
// catalog already uses.
func TestHourlyRateRDSStorageFallsBackToEBSRateWhenCatalogMissingRDSRate(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10, "gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"kms_key": 1.0},
      "rds_instance_hourly": {"db.t3.micro": 0.017}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.t3.micro", VolumeType: "gp3", SizeGB: 100})
	if err != nil {
		t.Fatalf("HourlyRate: %v (must fall back to ebs_monthly_per_gb, not go unpriced)", err)
	}
	want := 0.017 + monthlyToHourly(100*0.08)
	if !almostEqual(hourly, want) {
		t.Errorf("HourlyRate = %v, want %v (EBS gp3 fallback rate)", hourly, want)
	}
}
