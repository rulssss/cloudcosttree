package pricing

import (
	"context"
	"testing"
)

func TestElastiCacheNodeEngineReservedPrices(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku:           "RES",
			productFamily: "Cache Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "cache.r6g.large", "cacheEngine": "Redis",
				"usagetype": "USE1-NodeUsage:cache.r6g.large",
			},
			reserved: &bulkFixtureReservedTerm{
				leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "0.113",
			},
		},
		// Decoy: an ExtendedSupport surcharge row must be skipped.
		bulkFixtureProduct{
			sku:           "EXT",
			productFamily: "Cache Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "cache.r6g.large", "cacheEngine": "Redis",
				"usagetype": "USE1-ExtendedSupport:cache.r6g.large",
			},
			reserved: &bulkFixtureReservedTerm{leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "9.99"},
		},
	)
	bc := newTestBulkClient("AmazonElastiCache", "us-east-1", f)

	got, err := elastiCacheNodeEngineReservedPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("elastiCacheNodeEngineReservedPrices: %v", err)
	}
	if got["cache.r6g.large_redis"] != 0.113 {
		t.Errorf("cache.r6g.large_redis = %v, want 0.113 (composed key, ExtendedSupport skipped)", got["cache.r6g.large_redis"])
	}
}

func TestRedshiftNodeInstanceReservedPrices(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku:           "RES",
			productFamily: "Compute Instance",
			attributes:    map[string]string{"regionCode": "us-east-1", "instanceType": "ra3.xlplus"},
			reserved: &bulkFixtureReservedTerm{
				leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "0.649",
			},
		},
		// 3yr must be ignored.
		bulkFixtureProduct{
			sku:           "RES3",
			productFamily: "Compute Instance",
			attributes:    map[string]string{"regionCode": "us-east-1", "instanceType": "ra3.4xlarge"},
			reserved:      &bulkFixtureReservedTerm{leaseContractLength: "3yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "1.2"},
		},
	)
	bc := newTestBulkClient("AmazonRedshift", "us-east-1", f)

	got, err := redshiftNodeInstanceReservedPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("redshiftNodeInstanceReservedPrices: %v", err)
	}
	if got["ra3.xlplus"] != 0.649 {
		t.Errorf("ra3.xlplus = %v, want 0.649", got["ra3.xlplus"])
	}
	if _, ok := got["ra3.4xlarge"]; ok {
		t.Error("3yr reserved term must not be picked up by the 1yr fetcher")
	}
}
