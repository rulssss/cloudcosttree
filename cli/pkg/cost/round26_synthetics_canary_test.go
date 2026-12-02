package cost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateSyntheticsCanary is synthetic-fixture regression coverage
// for round 26's fix: aws_synthetics_canary had zero dispatch at all — the
// resource resolved to "synthetics_canary" via the generic type normalizer
// but HourlyRate had no case for it, so it was always priced at a silent
// $0. Fixture rate below is the real, curl'd bulk offer file value
// confirmed this session (us-east-1, service AmazonCloudWatch, SKU
// 5UHPES8UN3HUSRZ5): usagetype "USE1-CW:Canary-runs" = $0.0012/run.
func TestHourlyRateSyntheticsCanary(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"synthetics_canary_per_run": 0.0012}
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

	// Basic pricing: rate(5 minutes) -> (730*60)/5 = 8760 runs/month.
	fiveMin, err := catalog.HourlyRate(model.Resource{
		Type: "synthetics_canary", SyntheticsCanaryScheduleExpression: "rate(5 minutes)",
	})
	if err != nil {
		t.Fatalf("HourlyRate(rate(5 minutes)): %v", err)
	}
	wantFiveMin := monthlyToHourly(8760 * 0.0012)
	if diff := fiveMin - wantFiveMin; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("HourlyRate(rate(5 minutes)) = %v, want %v", fiveMin, wantFiveMin)
	}
	// Pre-fix silent-$0 regression: before this round, this resource type
	// had no case in HourlyRate's switch at all, so it always priced at
	// exactly 0 regardless of schedule. Confirm it's a real nonzero number
	// now.
	if fiveMin <= 0 {
		t.Errorf("HourlyRate(rate(5 minutes)) = %v, want > 0 (was silently 0 before this round's fix)", fiveMin)
	}

	// rate(1 hour) -> 730/1 = 730 runs/month.
	oneHour, err := catalog.HourlyRate(model.Resource{
		Type: "synthetics_canary", SyntheticsCanaryScheduleExpression: "rate(1 hour)",
	})
	if err != nil {
		t.Fatalf("HourlyRate(rate(1 hour)): %v", err)
	}
	wantOneHour := monthlyToHourly(730 * 0.0012)
	if diff := oneHour - wantOneHour; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("HourlyRate(rate(1 hour)) = %v, want %v", oneHour, wantOneHour)
	}
	// A canary running every hour must cost strictly less than one running
	// every 5 minutes.
	if oneHour >= fiveMin {
		t.Errorf("HourlyRate(rate(1 hour)) = %v, want strictly less than rate(5 minutes)'s %v", oneHour, fiveMin)
	}

	// cron(...) expressions are deliberately never estimated -- must return
	// an ErrUnpriced-wrapping error, not a guessed number or a silent $0.
	_, err = catalog.HourlyRate(model.Resource{
		Type: "synthetics_canary", SyntheticsCanaryScheduleExpression: "cron(0 * * * ? *)",
	})
	if err == nil {
		t.Fatal("HourlyRate(cron(...)): want an error, got nil")
	}
	if !errors.Is(err, ErrUnpriced) {
		t.Errorf("HourlyRate(cron(...)) error = %v, want it to wrap ErrUnpriced", err)
	}

	// A malformed/unrecognized expression must also be unpriced, not a
	// silent $0 or a panic.
	_, err = catalog.HourlyRate(model.Resource{
		Type: "synthetics_canary", SyntheticsCanaryScheduleExpression: "every 5 minutes",
	})
	if err == nil {
		t.Fatal("HourlyRate(malformed expression): want an error, got nil")
	}

	// A missing schedule expression entirely (raw partial scan) must also
	// be unpriced.
	_, err = catalog.HourlyRate(model.Resource{Type: "synthetics_canary"})
	if err == nil {
		t.Fatal("HourlyRate(no schedule expression): want an error, got nil")
	}
}

// TestHourlyRateSyntheticsCanaryUnpriced confirms a missing catalog rate
// still reports as genuinely unpriced (an error), not a fabricated $0 or a
// panic.
func TestHourlyRateSyntheticsCanaryUnpriced(t *testing.T) {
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
	if _, err := catalog.HourlyRate(model.Resource{
		Type: "synthetics_canary", SyntheticsCanaryScheduleExpression: "rate(5 minutes)",
	}); err == nil {
		t.Error("HourlyRate with no Synthetics canary rate in catalog: want an error, got nil")
	}
}

// TestCanaryRunsPerMonth directly exercises the schedule.expression parser
// with a few edge cases HourlyRate's own test above doesn't already cover.
func TestCanaryRunsPerMonth(t *testing.T) {
	cases := []struct {
		expr string
		want float64
	}{
		{"rate(1 minute)", HoursPerMonth * 60},
		{"rate(10 minutes)", HoursPerMonth * 60 / 10},
		{"RATE(2 HOURS)", HoursPerMonth / 2},
	}
	for _, c := range cases {
		got, err := canaryRunsPerMonth(c.expr)
		if err != nil {
			t.Errorf("canaryRunsPerMonth(%q): unexpected error: %v", c.expr, err)
			continue
		}
		if diff := got - c.want; diff > 1e-9 || diff < -1e-9 {
			t.Errorf("canaryRunsPerMonth(%q) = %v, want %v", c.expr, got, c.want)
		}
	}

	if _, err := canaryRunsPerMonth("cron(0/5 * * * ? *)"); !errors.Is(err, ErrUnpriced) {
		t.Errorf("canaryRunsPerMonth(cron) error = %v, want ErrUnpriced", err)
	}
	if _, err := canaryRunsPerMonth("rate(0 minutes)"); !errors.Is(err, ErrUnpriced) {
		t.Errorf("canaryRunsPerMonth(rate(0 minutes)) error = %v, want ErrUnpriced", err)
	}
	if _, err := canaryRunsPerMonth(""); !errors.Is(err, ErrUnpriced) {
		t.Errorf("canaryRunsPerMonth(\"\") error = %v, want ErrUnpriced", err)
	}
}
