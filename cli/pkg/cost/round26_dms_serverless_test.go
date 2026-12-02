package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateDMSServerless is synthetic-fixture regression coverage for
// round 26's fix: aws_dms_replication_config (DMS's newer serverless
// replication mode) had zero dispatch at all — the resource resolved to
// "dms_replication_config" via the generic type normalizer but HourlyRate
// had no case for it, so it was always unpriced regardless of what was
// really declared. Fixture rates below are the real, curl'd bulk offer file
// values confirmed this session (us-east-1, service AWSDatabaseMigrationSvc):
// usagetype "USE1-DMSServerlessRepCapacityUsg:1" = $0.0819344400/DCU-hr,
// "USE1-DMSServerlessRepMultiAZCapacityUsg:1" = $0.1638688800/DCU-hr
// (exactly 2x, a real separate SKU, not an assumed multiplier).
func TestHourlyRateDMSServerless(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"dms_replication_config": 0.08193444},
      "dms_serverless_dcu_hourly": 0.08193444,
      "dms_serverless_dcu_multi_az_hourly": 0.16386888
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

	// Basic pricing: a real declared min_capacity_units (MinCapacity) of 4
	// DCU, Single-AZ, must price at exactly 4 * the per-DCU rate.
	explicit, err := catalog.HourlyRate(model.Resource{
		Type: "dms_replication_config", MinCapacity: 4,
	})
	if err != nil {
		t.Fatalf("HourlyRate(4 DCU): %v", err)
	}
	wantExplicit := 4 * 0.08193444
	if diff := explicit - wantExplicit; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("HourlyRate(4 DCU) = %v, want %v", explicit, wantExplicit)
	}

	// No min_capacity_units declared (CloudFormation/Pulumi's real defaults,
	// or a Terraform plan that never set it) must fall back to an assumed 1
	// DCU floor -- AWS's own real default when the value is left unset, not
	// a guessed baseline.
	floor, err := catalog.HourlyRate(model.Resource{Type: "dms_replication_config"})
	if err != nil {
		t.Fatalf("HourlyRate(floor): %v", err)
	}
	if diff := floor - 0.08193444; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("HourlyRate(floor) = %v, want 0.08193444 (assumed 1 DCU floor)", floor)
	}

	// Multi-AZ must consult the real, separate Multi-AZ per-DCU rate --
	// exactly 2x Single-AZ's rate for the same declared capacity, not a
	// flat multiplier applied to the Single-AZ figure.
	multiAZ, err := catalog.HourlyRate(model.Resource{
		Type: "dms_replication_config", MinCapacity: 4, MultiAZ: true,
	})
	if err != nil {
		t.Fatalf("HourlyRate(multi-az): %v", err)
	}
	wantMultiAZ := 4 * 0.16386888
	if diff := multiAZ - wantMultiAZ; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("HourlyRate(multi-az) = %v, want %v", multiAZ, wantMultiAZ)
	}
	if diff := multiAZ - 2*explicit; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("HourlyRate(multi-az) = %v, want exactly 2x Single-AZ's %v", multiAZ, explicit)
	}

	// Pre-fix silent-wrong-price regression: before this round, a
	// dms_replication_config resource had no case in HourlyRate's switch at
	// all -- it fell through to the switch's default (unpriced) path, never
	// consulting any DMS Serverless rate. Confirm it's a real priced number
	// now, not zero/unpriced -- the actual bug this round fixes.
	if explicit <= 0 {
		t.Errorf("HourlyRate(4 DCU) = %v, want > 0 (was silently 0/unpriced before this round's fix)", explicit)
	}
}

// TestHourlyRateDMSServerlessUnpriced confirms a missing catalog rate still
// reports as genuinely unpriced (an error), not a fabricated $0 or a panic.
func TestHourlyRateDMSServerlessUnpriced(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"ec2": 0.0104}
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
	if _, err := catalog.HourlyRate(model.Resource{Type: "dms_replication_config"}); err == nil {
		t.Error("HourlyRate with no DMS Serverless rate in catalog: want an error, got nil")
	}
}
