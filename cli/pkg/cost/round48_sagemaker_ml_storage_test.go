package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 48: SageMaker notebook / endpoint ML storage volumes bill per
// GB-month. HourlyRate adds the storage term only once the catalog carries
// sagemakerMLStorageGBMonthly (a pre-this-field catalog leaves the resource
// priced exactly as before).
func TestHourlyRateSageMakerNotebookMLStorage(t *testing.T) {
	base := &PriceCatalog{sagemakerNotebookHourly: map[string]float64{"ml.t3.medium": 0.0582}}
	withStorage := &PriceCatalog{
		sagemakerNotebookHourly:     map[string]float64{"ml.t3.medium": 0.0582},
		sagemakerMLStorageGBMonthly: 0.14,
	}
	nb := model.Resource{Type: "sagemaker_notebook", InstanceType: "ml.t3.medium", SizeGB: 200}

	got, err := base.HourlyRate(nb)
	if err != nil {
		t.Fatalf("HourlyRate (no storage rate): %v", err)
	}
	if math.Abs(got-0.0582) > 1e-9 {
		t.Errorf("no storage rate: %v, want 0.0582 (instance only, unchanged)", got)
	}

	got, err = withStorage.HourlyRate(nb)
	if err != nil {
		t.Fatalf("HourlyRate (with storage rate): %v", err)
	}
	want := 0.0582 + (0.14*200)/float64(HoursPerMonth)
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("with storage rate: %v, want %v (instance + 200GB × $0.14/GB-mo)", got, want)
	}
}

func TestHourlyRateSageMakerEndpointVariantMLStorage(t *testing.T) {
	catalog := &PriceCatalog{
		sagemakerEndpointHourly:     map[string]float64{"ml.m5.xlarge": 0.23},
		sagemakerMLStorageGBMonthly: 0.14,
	}
	// 2 instances, each with a 512 GB volume: storage bills per instance
	// (via the trailing resourceCount multiplier).
	ep := model.Resource{Type: "sagemaker_endpoint", InstanceType: "ml.m5.xlarge", Count: 2, SizeGB: 512}
	got, err := catalog.HourlyRate(ep)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := (0.23 + (0.14*512)/float64(HoursPerMonth)) * 2
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("endpoint = %v, want %v (2 × (instance + 512GB storage))", got, want)
	}
}
