package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateCloudWatchAlarmResolutionRedirect is synthetic-fixture
// regression coverage for round 16: aws_cloudwatch_metric_alarm/
// aws_cloudwatch_composite_alarm were previously completely unrecognized.
// A real declared period under 60 seconds redirects to the separate,
// 3x-more-expensive high-resolution rate; a composite alarm always uses
// its own flat rate regardless of any period-like field.
func TestHourlyRateCloudWatchAlarmResolutionRedirect(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {
        "cloudwatch_alarm": 0.00013698630136986301,
        "cloudwatch_alarm_highres": 0.00041095890410958903,
        "cloudwatch_composite_alarm": 0.0006849315068493151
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

	standard, err := catalog.HourlyRate(model.Resource{Type: "cloudwatch_alarm"})
	if err != nil {
		t.Fatalf("HourlyRate(standard): %v", err)
	}
	if diff := standard - 0.00013698630136986301; diff > 1e-15 || diff < -1e-15 {
		t.Errorf("standard rate = %v, want 0.00013698630136986301 (the flat cloudwatch_alarm rate)", standard)
	}

	highres, err := catalog.HourlyRate(model.Resource{Type: "cloudwatch_alarm", CloudWatchAlarmHighResolution: true})
	if err != nil {
		t.Fatalf("HourlyRate(highres): %v", err)
	}
	if diff := highres - 0.00041095890410958903; diff > 1e-15 || diff < -1e-15 {
		t.Errorf("highres rate = %v, want 0.00041095890410958903 (must redirect to cloudwatch_alarm_highres, not the standard rate)", highres)
	}
	if highres <= standard {
		t.Errorf("highres rate = %v, want strictly greater than standard rate %v", highres, standard)
	}

	composite, err := catalog.HourlyRate(model.Resource{Type: "cloudwatch_composite_alarm"})
	if err != nil {
		t.Fatalf("HourlyRate(composite): %v", err)
	}
	if diff := composite - 0.0006849315068493151; diff > 1e-15 || diff < -1e-15 {
		t.Errorf("composite rate = %v, want 0.0006849315068493151", composite)
	}

	// A composite alarm carrying CloudWatchAlarmHighResolution=true (which
	// no real parser ever sets for this type) must NOT redirect -- only
	// "cloudwatch_alarm" ever consults that field.
	compositeUnaffected, err := catalog.HourlyRate(model.Resource{Type: "cloudwatch_composite_alarm", CloudWatchAlarmHighResolution: true})
	if err != nil {
		t.Fatalf("HourlyRate(composite, HighRes set): %v", err)
	}
	if compositeUnaffected != composite {
		t.Errorf("composite rate with HighRes set = %v, want unchanged %v (composite alarms have no resolution concept)", compositeUnaffected, composite)
	}
}
