package pricing

import (
	"context"
	"testing"
)

// TestSyntheticsCanaryPerRunExcludesCloudWatchDecoy mirrors
// TestPrometheusScraperHourlyExcludesCloudWatchDecoy's fixture shape: AWS
// publishes a real account-wide free-tier decoy SKU alongside the real
// regional canary-run rate ("Global-CW:Canary-runs", empty regionCode, $0/
// run, group "CW-MonthlyFree-Canaries" -- the first 100 runs/month/account,
// confirmed against the real AmazonCloudWatch bulk offer file this
// session). syntheticsCanaryPerRun must pick the real regional
// "<region>-CW:Canary-runs" SKU, never the $0 decoy.
func TestSyntheticsCanaryPerRunExcludesCloudWatchDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "REAL_CANARY_RUN", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-CW:Canary-runs"},
			onDemand: []fixtureDimension{{unit: "Runs", beginRange: "0", endRange: "Inf", usd: "0.0012"}},
		},
		bulkFixtureProduct{
			sku: "GLOBAL_FREE_TIER_DECOY", attributes: map[string]string{"regionCode": "", "usagetype": "Global-CW:Canary-runs"},
			onDemand: []fixtureDimension{{unit: "Runs", beginRange: "0", endRange: "Inf", usd: "0"}},
		},
	)
	bc := newTestBulkClient("AmazonCloudWatch", "us-east-1", f)

	price, err := syntheticsCanaryPerRun(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("syntheticsCanaryPerRun: %v", err)
	}
	if price != 0.0012 {
		t.Errorf("price = %v, want 0.0012 (must not pick the Global-CW:Canary-runs free-tier decoy)", price)
	}
}
