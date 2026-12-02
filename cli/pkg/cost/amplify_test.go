package cost

import (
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
