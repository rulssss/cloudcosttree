package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 47: a Kinesis Data Analytics / Managed Apache Flink application's
// cost scales with its real billed KPU count (processing KPUs + the
// mandatory orchestration KPU), carried onto Resource.Count by the parser.
// The flat catalog rate is one KPU-hour; the generic resourceCount
// multiplication in HourlyRate turns it into the real figure. A Count of 0
// (SQL / Studio apps) leaves the single-KPU rate unchanged.
func TestHourlyRateKinesisAnalyticsScalesWithKPUCount(t *testing.T) {
	catalog := &PriceCatalog{
		resourceHourly: map[string]float64{"kinesis_analytics_application": 0.11},
	}

	// Count unset → 1 KPU (unchanged from before this round).
	got, err := catalog.HourlyRate(model.Resource{Type: "kinesis_analytics_application"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if math.Abs(got-0.11) > 1e-9 {
		t.Errorf("count unset = %v, want 0.11 (one KPU)", got)
	}

	// Flink app floor: 1 processing + 1 orchestration = 2 KPU.
	got, err = catalog.HourlyRate(model.Resource{Type: "kinesis_analytics_application", Count: 2})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if math.Abs(got-0.22) > 1e-9 {
		t.Errorf("count=2 = %v, want 0.22 (Flink 2-KPU floor)", got)
	}

	// parallelism 8 / parallelism_per_kpu 2 → ceil(8/2)+1 = 5 KPU.
	got, err = catalog.HourlyRate(model.Resource{Type: "kinesis_analytics_application", Count: 5})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if math.Abs(got-0.55) > 1e-9 {
		t.Errorf("count=5 = %v, want 0.55", got)
	}
}
