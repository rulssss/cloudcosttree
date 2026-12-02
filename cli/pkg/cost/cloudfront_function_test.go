package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestCloudFrontFunctionBeyondFreeExecutions(t *testing.T) {
	c := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{"cloudfront_function": 0.0000001}, cloudFrontFunctionFreeExecutions: 2000000}
	for qty, want := range map[float64]float64{0: 0, 1_500_000: 0, 3_000_000: 0.10, 12_000_000: 1.00} {
		h, err := c.HourlyRate(model.Resource{Type: "cloudfront_function", MonthlyUsageQuantity: qty})
		if err != nil || math.Abs(h*HoursPerMonth-want) > 1e-9 {
			t.Errorf("%v executions: monthly = %v, err = %v; want %v", qty, h*HoursPerMonth, err, want)
		}
	}
}
