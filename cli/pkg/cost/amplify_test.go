package cost

import (
	"errors"
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// AWSAmplify us-east-1 (verified 2026-12-01): $0.01/build minute,
// $0.023/GB stored, $0.15/GB served, $0.30 per million SSR requests.
func TestAmplifyAppPricedFromUsage(t *testing.T) {
	c := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{
		"amplify_build_minute": 0.01, "amplify_storage_gb": 0.023, "amplify_served_gb": 0.15, "amplify_ssr_request": 0.0000003,
	}}
	h, err := c.HourlyRate(model.Resource{Type: "amplify_app"})
	if err != nil || h != 0 {
		t.Fatalf("no usage: h = %v, err = %v; want $0", h, err)
	}
	// 300 min x $0.01 + 2 GB x $0.023 + 10 GB x $0.15 + 1M x $0.30/M = 3 + 0.046 + 1.5 + 0.3
	h, err = c.HourlyRate(model.Resource{Type: "amplify_app", AmplifyBuildMinutes: 300, StoredGB: 2, AmplifyServedGB: 10, MonthlyUsageQuantity: 1_000_000})
	if err != nil || math.Abs(h*HoursPerMonth-4.846) > 1e-9 {
		t.Errorf("monthly = %v, err = %v; want 4.846", h*HoursPerMonth, err)
	}
}

// amplifyRates is the AWSAmplify us-east-1 file as read 2026-12-09: the four
// rates above plus Large16GB $0.025/min, XLarge72GB $0.10/min, SSR compute
// $0.0000555556/GB-second ($0.20/GB-hour) and the $15/month firewall fee.
func amplifyRates() *PriceCatalog {
	return &PriceCatalog{usageBasedPerUnitRates: map[string]float64{
		"amplify_build_minute": 0.01, "amplify_storage_gb": 0.023, "amplify_served_gb": 0.15, "amplify_ssr_request": 0.0000003,
		"amplify_build_minute_large16gb": 0.025, "amplify_build_minute_xlarge72gb": 0.1,
		"amplify_ssr_compute_gb_second": 0.0000555556, "amplify_waf_month": 15,
	}}
}

func amplifyMonthly(t *testing.T, c *PriceCatalog, r model.Resource) float64 {
	t.Helper()
	r.Type = "amplify_app"
	h, err := c.HourlyRate(r)
	if err != nil {
		t.Fatalf("%+v: %v", r, err)
	}
	return h * HoursPerMonth
}

func TestAmplifyBuildComputeTypePicksItsOwnRate(t *testing.T) {
	c := amplifyRates()
	for typ, want := range map[string]float64{
		"":             3,   // unset = STANDARD_8GB (AWS default)
		"STANDARD_8GB": 3,   // 300 x $0.01
		"LARGE_16GB":   7.5, // 300 x $0.025
		"large_16gb":   7.5,
		"XLARGE_72GB":  30, // 300 x $0.10
	} {
		got := amplifyMonthly(t, c, model.Resource{AmplifyBuildMinutes: 300, AmplifyBuildComputeType: typ})
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%q: monthly = %v, want %v", typ, got, want)
		}
	}
}

func TestAmplifyUnknownBuildComputeTypeIsUnpriced(t *testing.T) {
	_, err := amplifyRates().HourlyRate(model.Resource{Type: "amplify_app", AmplifyBuildMinutes: 300, AmplifyBuildComputeType: "MEGA_1TB"})
	if !errors.Is(err, ErrUnpriced) {
		t.Fatalf("err = %v, want ErrUnpriced (never priced at the standard rate)", err)
	}
	// No build minutes declared: the size doesn't matter, nothing to price.
	if _, err := amplifyRates().HourlyRate(model.Resource{Type: "amplify_app", AmplifyBuildComputeType: "MEGA_1TB"}); err != nil {
		t.Fatalf("no build minutes: err = %v", err)
	}
}

func TestAmplifyLargeBuildRateMissingIsUnpriced(t *testing.T) {
	c := amplifyRates()
	delete(c.usageBasedPerUnitRates, "amplify_build_minute_large16gb")
	_, err := c.HourlyRate(model.Resource{Type: "amplify_app", AmplifyBuildMinutes: 10, AmplifyBuildComputeType: "LARGE_16GB"})
	if !errors.Is(err, ErrUnpriced) {
		t.Fatalf("err = %v, want ErrUnpriced", err)
	}
}

func TestAmplifySSRComputeGBHours(t *testing.T) {
	// 10 GB-hours x 3600 s x $0.0000555556 = $2.000002 (AWS's $0.20/GB-hour)
	got := amplifyMonthly(t, amplifyRates(), model.Resource{AmplifySSRComputeGBHours: 10})
	if math.Abs(got-10*3600*0.0000555556) > 1e-9 {
		t.Errorf("monthly = %v", got)
	}
}

func TestAmplifyWAFFeeIsFixedPerApp(t *testing.T) {
	c := amplifyRates()
	if got := amplifyMonthly(t, c, model.Resource{AmplifyWAF: true}); math.Abs(got-15) > 1e-9 {
		t.Errorf("WAF, no usage: monthly = %v, want 15", got)
	}
	// Plan's end-to-end example: 300 Large min + 10 GB-h SSR + firewall.
	got := amplifyMonthly(t, c, model.Resource{AmplifyWAF: true, AmplifyBuildMinutes: 300, AmplifyBuildComputeType: "LARGE_16GB", AmplifySSRComputeGBHours: 10})
	if math.Abs(got-(7.5+10*3600*0.0000555556+15)) > 1e-9 {
		t.Errorf("monthly = %v, want ~24.50", got)
	}
	delete(c.usageBasedPerUnitRates, "amplify_waf_month")
	if _, err := c.HourlyRate(model.Resource{Type: "amplify_app", AmplifyWAF: true}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("WAF rate missing: err = %v, want ErrUnpriced", err)
	}
}

func TestAmplifyUnresolvedBuildComputeTypeIsUnpriced(t *testing.T) {
	_, err := amplifyRates().HourlyRate(model.Resource{Type: "amplify_app", AmplifyBuildMinutes: 300, AmplifyBuildComputeType: model.AmplifyBuildComputeTypeUnresolved})
	if !errors.Is(err, ErrUnpriced) {
		t.Fatalf("err = %v, want ErrUnpriced (never priced at the standard rate)", err)
	}
}

// A region with no Amplify Hosting rates at all: an app with a WAF attached
// is unpriced, not a silent $0.
func TestAmplifyWAFWithNoAmplifyRatesIsUnpriced(t *testing.T) {
	c := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{}}
	if _, err := c.HourlyRate(model.Resource{Type: "amplify_app", AmplifyWAF: true}); !errors.Is(err, ErrUnpriced) {
		t.Fatalf("err = %v, want ErrUnpriced", err)
	}
}
