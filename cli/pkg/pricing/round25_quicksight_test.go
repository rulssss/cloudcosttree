package pricing

import (
	"context"
	"testing"
)

// TestQuickSightUserRoleMonthlyPricesSkipsQAddOnAndFreeTrialSKUs confirms
// quickSightUserRoleMonthlyPrices picks the real, plain paid subscription
// SKU for READER/READER_PRO/AUTHOR_PRO and does not cross-match the
// "-Q" (Amazon Q add-on) or "-Free-Trial" siblings that share the same real
// bulk "group" attribute value but a longer usagetype tail — round 25's new
// QuickSight resource type.
func TestQuickSightUserRoleMonthlyPricesSkipsQAddOnAndFreeTrialSKUs(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku:        "READER",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Reader-Enterprise-Month"},
			onDemand:   []fixtureDimension{{unit: "User", beginRange: "0", endRange: "Inf", usd: "3"}},
		},
		bulkFixtureProduct{
			sku:        "READER_FREE_TRIAL",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Reader-Enterprise-Free-Trial"},
			onDemand:   []fixtureDimension{{unit: "User", beginRange: "0", endRange: "Inf", usd: "0"}},
		},
		bulkFixtureProduct{
			sku:        "READER_PRO",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Reader-Pro-Enterprise-Month"},
			onDemand:   []fixtureDimension{{unit: "User", beginRange: "0", endRange: "Inf", usd: "20"}},
		},
		bulkFixtureProduct{
			sku:        "READER_PRO_Q",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Reader-Pro-Enterprise-Month-Q"},
			onDemand:   []fixtureDimension{{unit: "User", beginRange: "0", endRange: "Inf", usd: "25"}},
		},
		bulkFixtureProduct{
			sku:        "AUTHOR_PRO",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Author-Pro-Enterprise-Month"},
			onDemand:   []fixtureDimension{{unit: "User", beginRange: "0", endRange: "Inf", usd: "40"}},
		},
	)
	bc := newTestBulkClient("AmazonQuickSight", "us-east-1", f)

	prices, err := quickSightUserRoleMonthlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("quickSightUserRoleMonthlyPrices: %v", err)
	}
	want := map[string]float64{"READER": 3, "READER_PRO": 20, "AUTHOR_PRO": 40}
	for role, wantPrice := range want {
		if got := prices[role]; got != wantPrice {
			t.Errorf("prices[%s] = %v, want %v", role, got, wantPrice)
		}
	}
	if len(prices) != len(want) {
		t.Errorf("prices = %v, want exactly %d entries (no free-trial/Q-add-on cross-match)", prices, len(want))
	}
}
