package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 47: a multi-variant SageMaker endpoint's cost is the sum over every
// production variant of instance_rate × initial_instance_count. The parser
// puts the first variant on the sagemaker_endpoint resource and the rest as
// synthetic sagemaker_endpoint children; the calculator's tree summation
// adds them. Previously only the first variant was priced.
func TestSageMakerEndpointSumsEveryVariant(t *testing.T) {
	catalog := &PriceCatalog{
		sagemakerEndpointHourly: map[string]float64{
			"ml.m5.xlarge":  0.23,
			"ml.c5.2xlarge": 0.408,
		},
	}
	calc := NewCalculator(catalog)

	endpoint := model.Resource{
		Type:         "sagemaker_endpoint",
		Name:         "ab-endpoint",
		InstanceType: "ml.m5.xlarge",
		Count:        1,
		Children: []model.Resource{{
			Type:         "sagemaker_endpoint",
			Name:         "ab-endpoint-variant-2",
			InstanceType: "ml.c5.2xlarge",
			Count:        2,
		}},
	}

	breakdown, err := calc.Estimate(model.Infrastructure{Name: "t", Resources: []model.Resource{endpoint}})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	// 1 × 0.23 (variant 1) + 2 × 0.408 (variant 2) = 1.046/hr.
	want := (1*0.23 + 2*0.408) * HoursPerMonth
	if math.Abs(breakdown.Monthly-want) > 1e-6 {
		t.Errorf("endpoint total Monthly = %v, want %v (both variants)", breakdown.Monthly, want)
	}
}
