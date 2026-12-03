package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Express bills memory in 64 MB chunks (at least one) and duration rounded
// up to 100 ms; no declared duration prices the requests only.
func TestStepFunctionsExpressDurationRounding(t *testing.T) {
	c := &PriceCatalog{
		usageBasedPerUnitRates: map[string]float64{"step_functions_express": 0.000001},
		usageRateTiers:         map[string][]DataTransferTier{"step_functions_express_duration": {{UpToGB: 0, PricePerGB: 0.00001667}}},
	}
	for _, tc := range []struct {
		name     string
		memMB    float64
		durMs    float64
		wantGBms float64 // GB-seconds per execution
	}{
		{"default one 64 MB chunk", 0, 1000, 1.0 * 64 / 1024},
		{"100 MB is two chunks", 100, 1000, 1.0 * 128 / 1024},
		{"1,250 ms rounds up to 1.3 s", 0, 1250, 1.3 * 64 / 1024},
	} {
		r := model.Resource{Type: "step_functions", StepFunctionsType: "EXPRESS", MonthlyUsageQuantity: 1e6,
			LambdaAvgDurationMs: tc.durMs, StepFunctionsMemoryMB: tc.memMB}
		got, ok := c.UsageBasedMonthly(r)
		want := 1.0 + 1e6*tc.wantGBms*0.00001667
		if !ok || math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: monthly = %v, want %v", tc.name, got, want)
		}
	}
	got, _ := c.UsageBasedMonthly(model.Resource{Type: "step_functions", StepFunctionsType: "EXPRESS", MonthlyUsageQuantity: 1e6})
	if math.Abs(got-1.0) > 1e-9 {
		t.Errorf("no declared duration: monthly = %v, want $1.00 (requests only)", got)
	}
}
