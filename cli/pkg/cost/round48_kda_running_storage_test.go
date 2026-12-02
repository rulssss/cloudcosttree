package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 48 (companion to the round 47 Managed Flink KPU-count fix): AWS
// allocates 50 GB of running application storage per KPU at $0.10/GB-month.
// HourlyRate adds that term only once the catalog carries the rate and only
// for Flink apps (Count > 0), scaled per-KPU by the trailing resourceCount
// multiplier.
func TestHourlyRateKinesisAnalyticsRunningStorage(t *testing.T) {
	noStorage := &PriceCatalog{resourceHourly: map[string]float64{"kinesis_analytics_application": 0.11}}
	withStorage := &PriceCatalog{
		resourceHourly:                          map[string]float64{"kinesis_analytics_application": 0.11},
		kinesisAnalyticsRunningStorageGBMonthly: 0.10,
	}

	flink := model.Resource{Type: "kinesis_analytics_application", Count: 2} // 2 KPU Flink floor

	got, err := noStorage.HourlyRate(flink)
	if err != nil {
		t.Fatalf("HourlyRate (no storage rate): %v", err)
	}
	if math.Abs(got-0.22) > 1e-9 {
		t.Errorf("no storage rate: %v, want 0.22 (compute only, unchanged)", got)
	}

	got, err = withStorage.HourlyRate(flink)
	if err != nil {
		t.Fatalf("HourlyRate (with storage rate): %v", err)
	}
	// (0.11 compute + 50GB × $0.10/GB-mo as hourly) × 2 KPU
	perKPU := 0.11 + (50*0.10)/float64(HoursPerMonth)
	want := perKPU * 2
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("with storage rate: %v, want %v", got, want)
	}

	// SQL / Studio app (Count 0 → resourceCount defaults to 1): no storage
	// term, unchanged.
	sql := model.Resource{Type: "kinesis_analytics_application"}
	got, err = withStorage.HourlyRate(sql)
	if err != nil {
		t.Fatalf("HourlyRate (SQL app): %v", err)
	}
	if math.Abs(got-0.11) > 1e-9 {
		t.Errorf("SQL app: %v, want 0.11 (flat single-KPU rate, no storage)", got)
	}
}
