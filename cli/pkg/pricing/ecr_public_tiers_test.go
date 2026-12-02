package pricing

import (
	"context"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// AmazonECRPublic us-east-1 (verified 2026-12-01): TimedStorage-ByteHrs
// 0-50 at $0.00 ("50 GB-Mo Free storage") and 50-Inf at $0.10.
func TestECRPublicStorageRateTakesThePaidTierAndFreeAllowance(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{sku: "S", attributes: map[string]string{
		"regionCode": "us-east-1", "usagetype": "USE1-TimedStorage-ByteHrs",
	}, onDemand: []fixtureDimension{
		{unit: "GB-Mo", beginRange: "0", endRange: "50", usd: "0.0000000000"},
		{unit: "GB-Mo", beginRange: "50", endRange: "Inf", usd: "0.1000000000"},
	}})
	perGB, freeGB, err := ecrPublicStorageRate(context.Background(), newTestBulkClient("AmazonECRPublic", "us-east-1", f), "us-east-1")
	if err != nil || perGB != 0.10 || freeGB != 50 {
		t.Fatalf("perGB = %v, freeGB = %v, err = %v; want 0.10, 50", perGB, freeGB, err)
	}
}

func TestECRPublicAssumedSizeInsideFreeAllowanceIsZero(t *testing.T) {
	out := &cost.RegionalPrices{ResourceHourly: map[string]float64{}, ECRPublicPerGBMonthly: 0.10, ECRPublicFreeGBMonthly: 50}
	fetchFallbackResourceHourly(out)
	if rate, ok := out.ResourceHourly["ecr_public_repository"]; !ok || rate != 0 {
		t.Errorf("rate = %v (present %v); want a stored real $0 (10 GB < 50 GB free)", rate, ok)
	}
}
