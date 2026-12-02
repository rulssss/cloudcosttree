package cost

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func testUsageRangeCatalog() *PriceCatalog {
	return &PriceCatalog{
		usageBasedPerUnitRates: map[string]float64{
			"lambda_function": 0.0000002,
			"sqs":             0.0000004,
			// Real on-demand rates: $1.25/million WRU, $0.25/million RRU
			// (confirmed against the real bulk offer file).
			"dynamodb_table":       0.00000025,
			"dynamodb_table_write": 0.00000125,
			// Arbitrary but distinct rates, just to prove the storage term
			// never gets a range even though the compute/ingest term does.
			"aurora_dsql_cluster":          0.0000001,
			"aurora_dsql_cluster_storage":  0.33,
			"kinesis_video_stream":         0.0119,
			"kinesis_video_stream_storage": 0.023,
			"cloudwatch_log_group":         0.5,
			"cloudwatch_log_group_storage": 0.03,
		},
		lambdaPerGBSecondUSD: 0.0000166667,
	}
}

func TestUsageBasedMonthlyRangeNoStdDevMeansNoRange(t *testing.T) {
	catalog := testUsageRangeCatalog()
	// A --usage file value (or the assumed default) never sets StdDev —
	// this is the exact scenario a hand-typed number represents, and it
	// must never get a fabricated range.
	r := model.Resource{Type: "sqs", MonthlyUsageQuantity: 2_000_000}
	point, ok := catalog.UsageBasedMonthly(r)
	if !ok {
		t.Fatal("expected ok=true for the point estimate")
	}
	if _, _, ok := catalog.UsageBasedMonthlyRange(r, point); ok {
		t.Fatal("expected ok=false with MonthlyUsageQuantityStdDev unset — nothing was actually measured")
	}
}

func TestUsageBasedMonthlyRangeSingleTermScalesByCoefficientOfVariation(t *testing.T) {
	catalog := testUsageRangeCatalog()
	r := model.Resource{Type: "sqs", MonthlyUsageQuantity: 2_000_000, MonthlyUsageQuantityStdDev: 200_000} // 10% CV
	point, ok := catalog.UsageBasedMonthly(r)
	if !ok {
		t.Fatal("expected ok=true for the point estimate")
	}

	low, high, ok := catalog.UsageBasedMonthlyRange(r, point)
	if !ok {
		t.Fatal("expected ok=true with a real StdDev set")
	}
	wantSpread := point * 0.10
	if diff := (point - low) - wantSpread; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("low spread = %v, want %v (10%% of point)", point-low, wantSpread)
	}
	if diff := (high - point) - wantSpread; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("high spread = %v, want %v (10%% of point)", high-point, wantSpread)
	}
}

func TestUsageBasedMonthlyRangeLowClampedAtZero(t *testing.T) {
	catalog := testUsageRangeCatalog()
	// A stddev bigger than the mean itself (highly bursty/spiky real
	// traffic) must never push the low end of the range negative — a
	// resource can't cost less than $0.
	r := model.Resource{Type: "sqs", MonthlyUsageQuantity: 1_000, MonthlyUsageQuantityStdDev: 5_000}
	point, ok := catalog.UsageBasedMonthly(r)
	if !ok {
		t.Fatal("expected ok=true for the point estimate")
	}
	low, _, ok := catalog.UsageBasedMonthlyRange(r, point)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if low != 0 {
		t.Errorf("low = %v, want 0 (clamped, never negative)", low)
	}
}

func TestUsageBasedMonthlyRangeLambdaScalesWholeFigureByRequestsCV(t *testing.T) {
	catalog := testUsageRangeCatalog()
	r := model.Resource{
		Type:                       "lambda_function",
		MonthlyUsageQuantity:       1_000_000,
		MonthlyUsageQuantityStdDev: 100_000, // 10% CV
		LambdaAvgDurationMs:        500,
		LambdaMemoryMB:             256,
	}
	point, ok := catalog.UsageBasedMonthly(r)
	if !ok {
		t.Fatal("expected ok=true for the point estimate")
	}
	low, high, ok := catalog.UsageBasedMonthlyRange(r, point)
	if !ok {
		t.Fatal("expected ok=true")
	}
	// Both the per-request and GB-seconds compute terms are linear in
	// requests (memory/duration held fixed), so requests' 10% CV applies
	// to the WHOLE point figure exactly, even though Lambda's formula has
	// two terms.
	wantSpread := point * 0.10
	if diff := (point - low) - wantSpread; diff > 1e-6 || diff < -1e-6 {
		t.Errorf("low spread = %v, want %v", point-low, wantSpread)
	}
	if diff := (high - point) - wantSpread; diff > 1e-6 || diff < -1e-6 {
		t.Errorf("high spread = %v, want %v", high-point, wantSpread)
	}
}

func TestUsageBasedMonthlyRangeAuroraDSQLOnlyScalesComputeTermNotStorage(t *testing.T) {
	catalog := testUsageRangeCatalog()
	r := model.Resource{
		Type:                       "aurora_dsql_cluster",
		MonthlyUsageQuantity:       10_000, // DPUs
		MonthlyUsageQuantityStdDev: 1_000,  // 10% CV on compute alone
		AuroraDSQLStorageGB:        500,    // a live snapshot, no variance signal at all
	}
	point, ok := catalog.UsageBasedMonthly(r)
	if !ok {
		t.Fatal("expected ok=true for the point estimate")
	}
	low, high, ok := catalog.UsageBasedMonthlyRange(r, point)
	if !ok {
		t.Fatal("expected ok=true")
	}
	// The dollar spread must equal the COMPUTE term's own variance
	// (stddev x dpuRate), not 10% of the combined compute+storage total —
	// spreading uncertainty across the zero-variance storage term would
	// overstate the range.
	wantDollarStdDev := 1_000.0 * 0.0000001
	if diff := (point - low) - wantDollarStdDev; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("low spread = %v, want %v (compute term's own dollar stddev only)", point-low, wantDollarStdDev)
	}
	if diff := (high - point) - wantDollarStdDev; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("high spread = %v, want %v", high-point, wantDollarStdDev)
	}
	// Sanity: the storage term is a real, non-trivial share of the point
	// total, so a bug that scaled the WHOLE total by 10% would produce a
	// visibly bigger spread than this test's want above.
	storageCost := 500.0 * 0.33
	if storageCost <= 0 || storageCost >= point {
		t.Fatalf("test setup sanity check failed: storageCost=%v point=%v", storageCost, point)
	}
}

func TestUsageBasedMonthlyRangeDynamoDBCombinesReadAndWriteIndependently(t *testing.T) {
	catalog := testUsageRangeCatalog()
	r := model.Resource{
		Type:                                    "dynamodb_table",
		DynamoMode:                              "on-demand",
		DynamoDBOnDemandReadRequestUnits:        10_000_000,
		DynamoDBOnDemandReadRequestUnitsStdDev:  1_000_000, // 10% CV
		DynamoDBOnDemandWriteRequestUnits:       2_000_000,
		DynamoDBOnDemandWriteRequestUnitsStdDev: 400_000, // 20% CV
	}
	point, ok := catalog.UsageBasedMonthly(r)
	if !ok {
		t.Fatal("expected ok=true for the point estimate")
	}
	low, high, ok := catalog.UsageBasedMonthlyRange(r, point)
	if !ok {
		t.Fatal("expected ok=true")
	}

	readDollarStdDev := 1_000_000.0 * 0.00000025
	writeDollarStdDev := 400_000.0 * 0.00000125
	wantDollarStdDev := readDollarStdDev*readDollarStdDev + writeDollarStdDev*writeDollarStdDev // compared as squares below
	gotSpread := point - low
	if diff := gotSpread*gotSpread - wantDollarStdDev; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("(point-low)^2 = %v, want %v (sqrt of sum of read/write dollar variances)", gotSpread*gotSpread, wantDollarStdDev)
	}
	if diff := (high - point) - gotSpread; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("range must be symmetric: high-point = %v, point-low = %v", high-point, gotSpread)
	}
}

func TestUsageBasedMonthlyRangeDynamoDBProvisionedNeverHasRange(t *testing.T) {
	catalog := testUsageRangeCatalog()
	r := model.Resource{
		Type:                                   "dynamodb_table",
		DynamoMode:                             "provisioned",
		DynamoDBOnDemandReadRequestUnits:       10_000_000,
		DynamoDBOnDemandReadRequestUnitsStdDev: 1_000_000,
	}
	// UsageBasedMonthly itself never prices a provisioned table this way
	// (see its own "dynamodb_table" case) — pointMonthly is whatever
	// HourlyRate's separate provisioned-capacity path computed;
	// UsageBasedMonthlyRange must independently refuse to attach a range
	// too, not just inherit ok=false from a point figure of 0.
	if _, _, ok := catalog.UsageBasedMonthlyRange(r, 42.0); ok {
		t.Fatal("expected ok=false for a provisioned table — its real cost/variance isn't from this per-request path at all")
	}
}
