package pricing

import (
	"context"
	"testing"
)

// Round 33: elastiCacheNodeEngineHourlyPrices / ...ReservedPrices keyed by
// (instanceType, engine) with last-write-wins, excluding only
// "ExtendedSupport" usagetypes. AWS's bulk file also carries, under the same
// productFamily/instanceType/cacheEngine, "<REGION>-Outpost-NodeUsage:..."
// (the cheaper Outpost-hardware rate) and "<REGION>-SyncDurability-NodeUsage:..."
// (a Multi-AZ durability surcharge, ~18% of the node rate, present for
// Valkey). Whichever the bulk file listed last silently overwrote the real
// rate — underpricing ~1/3 of node types (every Graviton Valkey rate landed
// on the SyncDurability surcharge, 5.5x too low). Confirmed against the real
// AmazonElastiCache us-east-1 bulk file.

func TestElastiCacheNodeEngineHourlyExcludesOutpostAndSyncDurability(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "M5_VALKEY", productFamily: "Cache Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "cache.m5.large", "cacheEngine": "Valkey", "usagetype": "NodeUsage:cache.m5.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.1248"}},
		},
		bulkFixtureProduct{
			sku: "M5_VALKEY_OUTPOST", productFamily: "Cache Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "cache.m5.large", "cacheEngine": "Valkey", "usagetype": "USE1-Outpost-NodeUsage:cache.m5.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.048"}},
		},
		bulkFixtureProduct{
			sku: "R6G_VALKEY_SYNC", productFamily: "Cache Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "cache.r6g.large", "cacheEngine": "Valkey", "usagetype": "USE1-SyncDurability-NodeUsage:cache.r6g.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.0297"}},
		},
		bulkFixtureProduct{
			sku: "R6G_VALKEY", productFamily: "Cache Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "cache.r6g.large", "cacheEngine": "Valkey", "usagetype": "NodeUsage:cache.r6g.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.1648"}},
		},
	)
	bc := newTestBulkClient("AmazonElastiCache", "us-east-1", f)

	prices, err := elastiCacheNodeEngineHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("elastiCacheNodeEngineHourlyPrices: %v", err)
	}
	if prices["cache.m5.large_valkey"] != 0.1248 {
		t.Errorf("cache.m5.large_valkey = %v, want 0.1248 (must not pick the Outpost rate 0.048)", prices["cache.m5.large_valkey"])
	}
	if prices["cache.r6g.large_valkey"] != 0.1648 {
		t.Errorf("cache.r6g.large_valkey = %v, want 0.1648 (must not pick the SyncDurability surcharge 0.0297)", prices["cache.r6g.large_valkey"])
	}
}

func TestElastiCacheNodeEngineReservedExcludesOutpostAndSyncDurability(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "R6G_REDIS_RSV", productFamily: "Cache Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "cache.r6g.large", "cacheEngine": "Redis", "usagetype": "NodeUsage:cache.r6g.large"},
			reserved:   &bulkFixtureReservedTerm{leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "0.141"},
		},
		bulkFixtureProduct{
			sku: "R6G_REDIS_RSV_OUTPOST", productFamily: "Cache Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "cache.r6g.large", "cacheEngine": "Redis", "usagetype": "USE1-Outpost-NodeUsage:cache.r6g.large"},
			reserved:   &bulkFixtureReservedTerm{leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "0.06"},
		},
	)
	bc := newTestBulkClient("AmazonElastiCache", "us-east-1", f)

	got, err := elastiCacheNodeEngineReservedPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("elastiCacheNodeEngineReservedPrices: %v", err)
	}
	if got["cache.r6g.large_redis"] != 0.141 {
		t.Errorf("cache.r6g.large_redis = %v, want 0.141 (Outpost reserved rate 0.06 must be excluded)", got["cache.r6g.large_redis"])
	}
}
