package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateQuickSightUserRealRoleOrUnpriced is synthetic-fixture
// regression coverage for round 25's new "quicksight_user" resource type:
// READER/READER_PRO/AUTHOR_PRO must price at their own real flat monthly
// rate (converted to hourly), while a role with no real AWS SKU (AUTHOR,
// tested here) must return ErrUnpriced rather than silently pricing $0 or
// guessing a number.
func TestHourlyRateQuickSightUserRealRoleOrUnpriced(t *testing.T) {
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
      "quicksight_user_monthly": {
        "READER": 3,
        "READER_PRO": 20,
        "AUTHOR_PRO": 40
      }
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

	reader, err := catalog.HourlyRate(model.Resource{Type: "quicksight_user", QuickSightUserRole: "READER"})
	if err != nil {
		t.Fatalf("HourlyRate(READER): %v", err)
	}
	if diff := reader - monthlyToHourly(3); diff > 1e-12 || diff < -1e-12 {
		t.Errorf("HourlyRate(READER) = %v, want %v (3/mo converted to hourly)", reader, monthlyToHourly(3))
	}

	// Lowercase input must still resolve (real Terraform enum values are
	// uppercase, but this must not depend on the caller's exact casing).
	authorPro, err := catalog.HourlyRate(model.Resource{Type: "quicksight_user", QuickSightUserRole: "author_pro"})
	if err != nil {
		t.Fatalf("HourlyRate(author_pro): %v", err)
	}
	if diff := authorPro - monthlyToHourly(40); diff > 1e-12 || diff < -1e-12 {
		t.Errorf("HourlyRate(author_pro) = %v, want %v", authorPro, monthlyToHourly(40))
	}

	// AUTHOR has no real flat SKU published by AWS -- must error, not
	// silently price $0 or fall back to a nearby tier's rate.
	if _, err := catalog.HourlyRate(model.Resource{Type: "quicksight_user", QuickSightUserRole: "AUTHOR"}); err == nil {
		t.Errorf("HourlyRate(AUTHOR) = nil error, want ErrUnpriced (no real static SKU exists for this role)")
	}
}
