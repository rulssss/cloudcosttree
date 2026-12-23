package cost

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// A region whose catalog has RDS's own storage rates but not the declared
// type: AWS doesn't sell that type there, so it's unpriced, never the EBS
// rate. RDS rates are ap-east-2's real ones with io2 left out (as a region
// without RDS io2 would be); ebs io2 0.1278 is ap-east-2's real EBS rate,
// which must not be used. Every other rate is ap-east-2's from the
// published catalog (2026-12-22).
func TestHourlyRateRDSStorageUnsoldTypeIsUnpricedNotEBS(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "ap-east-2"},
  "regions": {
    "ap-east-2": {
      "ec2_hourly": {"t3.micro": 0.0122},
      "ebs_monthly_per_gb": {"gp2": 0.108, "gp3": 0.0864, "io1": 0.1278, "io2": 0.1278},
      "s3_monthly_per_gb": {"standard": 0.0225},
      "efs_monthly_per_gb": {"standard": 0.324},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"kms_key": 0.0013698630136986301},
      "rds_instance_hourly": {"db.t3.micro": 0.025},
      "rds_storage_single_az_per_gb_month": {"gp2": 0.124, "gp3": 0.124, "io1": 0.135},
      "rds_storage_multi_az_per_gb_month": {"gp2": 0.248, "gp3": 0.248, "io1": 0.27}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "ap-east-2")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	got, err := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.t3.micro", VolumeType: "gp3", SizeGB: 100, MultiAZ: true})
	if err != nil {
		t.Fatalf("HourlyRate(gp3 Multi-AZ): %v", err)
	}
	if want := 0.025 + monthlyToHourly(100*0.248); !almostEqual(got, want) {
		t.Errorf("HourlyRate(gp3 Multi-AZ) = %v, want %v (RDS's real Multi-AZ rate)", got, want)
	}

	for _, multiAZ := range []bool{false, true} {
		_, err = catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.t3.micro", VolumeType: "io2", SizeGB: 100, MultiAZ: multiAZ})
		if !errors.Is(err, ErrUnpriced) || !strings.Contains(err.Error(), "doesn't sell") {
			t.Errorf("HourlyRate(io2, MultiAZ=%v) err = %v, want unpriced because AWS doesn't sell it (never EBS io2's 0.1278)", multiAZ, err)
		}
	}

	_, err = catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.t3.micro", VolumeType: "aurora-iopt1", SizeGB: 100})
	if !errors.Is(err, ErrUnpriced) || !strings.Contains(err.Error(), "unknown rds storage type") {
		t.Errorf("HourlyRate(unknown type) err = %v, want the unknown-type reason", err)
	}
}
