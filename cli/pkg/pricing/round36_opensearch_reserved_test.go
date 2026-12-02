package pricing

import (
	"context"
	"testing"
)

func TestOpenSearchInstanceReservedPrices(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku:           "RES",
			productFamily: "Amazon OpenSearch Service Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "m5.large.search",
				"usagetype": "ESInstance:m5.large",
			},
			reserved: &bulkFixtureReservedTerm{
				leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "0.089",
			},
		},
		// 3yr must be ignored.
		bulkFixtureProduct{
			sku:           "RES3",
			productFamily: "Amazon OpenSearch Service Instance",
			attributes:    map[string]string{"regionCode": "us-east-1", "instanceType": "r5.xlarge.search"},
			reserved:      &bulkFixtureReservedTerm{leaseContractLength: "3yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "0.20"},
		},
		// Partial Upfront must be ignored (a lump-sum term this catalog can't compare).
		bulkFixtureProduct{
			sku:           "RESP",
			productFamily: "Amazon OpenSearch Service Instance",
			attributes:    map[string]string{"regionCode": "us-east-1", "instanceType": "c5.large.search"},
			reserved:      &bulkFixtureReservedTerm{leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "Partial Upfront", hourlyUSD: "0.05"},
		},
	)
	bc := newTestBulkClient("AmazonES", "us-east-1", f)

	got, err := openSearchInstanceReservedPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("openSearchInstanceReservedPrices: %v", err)
	}
	if got["m5.large.search"] != 0.089 {
		t.Errorf("m5.large.search = %v, want 0.089", got["m5.large.search"])
	}
	if _, ok := got["r5.xlarge.search"]; ok {
		t.Error("3yr reserved term must not be picked up by the 1yr fetcher")
	}
	if _, ok := got["c5.large.search"]; ok {
		t.Error("Partial Upfront term must not be picked up by the No Upfront fetcher")
	}
}
