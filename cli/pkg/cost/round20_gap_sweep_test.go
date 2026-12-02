package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateFSxMultiAZStorage is synthetic-fixture regression coverage
// for round 20's fix: fsx_windows_file_system/fsx_openzfs_file_system/
// fsx_ontap_file_system now select the real, separate Multi-AZ per-GB rate
// when resource.MultiAZ is true (set by the parser from a real declared
// deployment_type), instead of always pricing against the cheaper
// Single-AZ rate.
func TestHourlyRateFSxMultiAZStorage(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"kms_key": 1.0},
      "fsx_windows_per_gb_monthly": 0.13,
      "fsx_windows_multiaz_per_gb_monthly": 0.23,
      "fsx_ontap_per_gb_monthly": 0.125,
      "fsx_ontap_multiaz_per_gb_monthly": 0.25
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

	singleAZ, err := catalog.HourlyRate(model.Resource{Type: "fsx_windows_file_system", SizeGB: 500})
	if err != nil {
		t.Fatalf("HourlyRate(Single-AZ): %v", err)
	}
	wantSingleAZ := monthlyToHourly(500 * 0.13)
	if !almostEqual(singleAZ, wantSingleAZ) {
		t.Errorf("HourlyRate(Single-AZ) = %v, want %v", singleAZ, wantSingleAZ)
	}

	multiAZ, err := catalog.HourlyRate(model.Resource{Type: "fsx_windows_file_system", SizeGB: 500, MultiAZ: true})
	if err != nil {
		t.Fatalf("HourlyRate(Multi-AZ): %v", err)
	}
	wantMultiAZ := monthlyToHourly(500 * 0.23)
	if !almostEqual(multiAZ, wantMultiAZ) {
		t.Errorf("HourlyRate(Multi-AZ) = %v, want %v", multiAZ, wantMultiAZ)
	}
	if multiAZ <= singleAZ {
		t.Errorf("HourlyRate(Multi-AZ) = %v should be pricier than Single-AZ = %v", multiAZ, singleAZ)
	}

	ontapMultiAZ, err := catalog.HourlyRate(model.Resource{Type: "fsx_ontap_file_system", SizeGB: 1024, MultiAZ: true})
	if err != nil {
		t.Fatalf("HourlyRate(ONTAP Multi-AZ): %v", err)
	}
	wantOntapMultiAZ := monthlyToHourly(1024 * 0.25)
	if !almostEqual(ontapMultiAZ, wantOntapMultiAZ) {
		t.Errorf("HourlyRate(ONTAP Multi-AZ) = %v, want %v", ontapMultiAZ, wantOntapMultiAZ)
	}
}

// TestHourlyRateTimestreamInfluxDBMultiAZ is synthetic-fixture regression
// coverage for round 20's fix: timestream_influxdb_instance now selects the
// real, separate Multi-AZ hourly rate when resource.MultiAZ is true,
// instead of always pricing against the cheaper Single-AZ rate.
func TestHourlyRateTimestreamInfluxDBMultiAZ(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"kms_key": 1.0},
      "timestream_influxdb_instance_hourly": {"db.influx.large": 0.239},
      "timestream_influxdb_instance_multiaz_hourly": {"db.influx.large": 0.478}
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

	singleAZ, err := catalog.HourlyRate(model.Resource{Type: "timestream_influxdb_instance", InstanceType: "db.influx.large"})
	if err != nil {
		t.Fatalf("HourlyRate(Single-AZ): %v", err)
	}
	if !almostEqual(singleAZ, 0.239) {
		t.Errorf("HourlyRate(Single-AZ) = %v, want 0.239", singleAZ)
	}

	multiAZ, err := catalog.HourlyRate(model.Resource{Type: "timestream_influxdb_instance", InstanceType: "db.influx.large", MultiAZ: true})
	if err != nil {
		t.Fatalf("HourlyRate(Multi-AZ): %v", err)
	}
	if !almostEqual(multiAZ, 0.478) {
		t.Errorf("HourlyRate(Multi-AZ) = %v, want 0.478 (exactly 2x Single-AZ)", multiAZ)
	}
}

// TestHourlyRateACMPCAUsageMode is synthetic-fixture regression coverage
// for round 20's fix: aws_acmpca_certificate_authority's real declared
// usage_mode now selects between acm_pca_general_purpose ($400/mo) and the
// newly-tracked acm_pca_short_lived_certificate ($50/mo, ~8x cheaper),
// instead of unconditionally dispatching every CA to General Purpose.
func TestHourlyRateACMPCAUsageMode(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"acm_pca_general_purpose": 0.5479452, "acm_pca_short_lived_certificate": 0.0684932}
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

	general, err := catalog.HourlyRate(model.Resource{Type: "acm_pca_general_purpose"})
	if err != nil {
		t.Fatalf("HourlyRate(general): %v", err)
	}
	shortLived, err := catalog.HourlyRate(model.Resource{Type: "acm_pca_short_lived_certificate"})
	if err != nil {
		t.Fatalf("HourlyRate(short-lived): %v", err)
	}
	if shortLived >= general {
		t.Errorf("HourlyRate(short-lived) = %v should be cheaper than general = %v", shortLived, general)
	}
	if ratio := general / shortLived; ratio < 7.5 || ratio > 8.5 {
		t.Errorf("general/short-lived ratio = %v, want ~8x", ratio)
	}
}

// TestHourlyRateELBDataProcessedGB is synthetic-fixture regression coverage
// for round 22's fix: "elb" (Classic ELB) now adds a real per-GB
// data-processing surcharge on top of its flat per-hour rate when a real
// declared ELBDataProcessedGB exists (from a --usage file), the Classic-ELB
// counterpart to alb/nlb/gwlb's ConsumedLCUs surcharge.
func TestHourlyRateELBDataProcessedGB(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"elb": 0.025},
      "elb_data_processed_per_gb": 0.008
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

	base, err := catalog.HourlyRate(model.Resource{Type: "elb"})
	if err != nil {
		t.Fatalf("HourlyRate(no usage): %v", err)
	}
	if !almostEqual(base, 0.025) {
		t.Errorf("HourlyRate(no usage) = %v, want 0.025 (flat rate only, unaffected)", base)
	}

	withUsage, err := catalog.HourlyRate(model.Resource{Type: "elb", ELBDataProcessedGB: 500})
	if err != nil {
		t.Fatalf("HourlyRate(500 GB): %v", err)
	}
	want := 0.025 + monthlyToHourly(500*0.008)
	if !almostEqual(withUsage, want) {
		t.Errorf("HourlyRate(500 GB) = %v, want %v (flat rate + data-processing surcharge)", withUsage, want)
	}
	if withUsage <= base {
		t.Errorf("HourlyRate(500 GB) = %v should be pricier than base = %v", withUsage, base)
	}
}
