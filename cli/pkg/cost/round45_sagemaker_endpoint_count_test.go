package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 45: an aws_sagemaker_endpoint's cost scales with its endpoint
// config's production_variants[0].initial_instance_count. AWS bills every
// instance behind an instance-based real-time inference endpoint, so a
// 2-instance HA endpoint (the minimum for an SLA-backed deployment) costs
// twice a single-instance one. The parser now carries that count onto
// Resource.Count; the generic resourceCount multiplication in HourlyRate
// does the rest. Previously the parser read only instance_type and every
// endpoint was priced as one instance (1/N undercharge for HA endpoints).
func TestHourlyRateSageMakerEndpointScalesWithInstanceCount(t *testing.T) {
	catalog := &PriceCatalog{
		sagemakerEndpointHourly: map[string]float64{"ml.m5.xlarge": 0.23},
	}

	// Count unset → 1 instance (unchanged from before).
	got, err := catalog.HourlyRate(model.Resource{Type: "sagemaker_endpoint", InstanceType: "ml.m5.xlarge"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if math.Abs(got-0.23) > 1e-9 {
		t.Errorf("count unset = %v, want 0.23 (one instance)", got)
	}

	// initial_instance_count = 3 → 3 * 0.23 = 0.69/hr.
	got, err = catalog.HourlyRate(model.Resource{Type: "sagemaker_endpoint", InstanceType: "ml.m5.xlarge", Count: 3})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if math.Abs(got-0.69) > 1e-9 {
		t.Errorf("count=3 = %v, want 0.69 (three instances)", got)
	}
}
