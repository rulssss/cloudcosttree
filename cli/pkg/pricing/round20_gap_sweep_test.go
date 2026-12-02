package pricing

import (
	"context"
	"testing"
)

// TestMSKBrokerInstanceHourlyPricesIncludesExpressBrokers covers a round-21
// finding: mskBrokerInstanceHourlyPrices only ever cut on the "Kafka."
// usagetype prefix, so MSK Express brokers (group "ExpressBroker",
// usagetype prefix "Express.") — a real, separate, ~2x-pricier broker
// family confirmed against the real bulk offer file (express.m7g.large
// $0.408/hr vs kafka.m7g.large $0.204/hr in us-east-1) — got no map entry
// at all. A real aws_msk_cluster declaring an Express broker instance type
// found nothing in the price map before this fix.
func TestMSKBrokerInstanceHourlyPricesIncludesExpressBrokers(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "KAFKA_M7G_LARGE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Kafka.m7g.large", "operation": "RunBroker"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.204"}},
		},
		bulkFixtureProduct{
			sku: "EXPRESS_M7G_LARGE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Express.m7g.large", "operation": "RunBroker"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.408"}},
		},
		bulkFixtureProduct{
			sku: "EXPRESS_M7G_XLARGE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Express.m7g.xlarge", "operation": "RunBroker"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.816"}},
		},
	)
	bc := newTestBulkClient("AmazonMSK", "us-east-1", f)

	prices, err := mskBrokerInstanceHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("mskBrokerInstanceHourlyPrices: %v", err)
	}
	want := map[string]float64{"kafka.m7g.large": 0.204, "express.m7g.large": 0.408, "express.m7g.xlarge": 0.816}
	for brokerType, wantPrice := range want {
		if got := prices[brokerType]; got != wantPrice {
			t.Errorf("prices[%q] = %v, want %v", brokerType, got, wantPrice)
		}
	}
	if len(prices) != len(want) {
		t.Errorf("len(prices) = %d, want %d: %v", len(prices), len(want), prices)
	}
}

// TestELBDataProcessedPerGB covers a round-22 finding: Classic ELB's real,
// separate per-GB data-processing rate ("DataProcessing-Bytes") had no
// fetcher at all — only the flat per-hour "LoadBalancerUsage" attachment
// fee was ever fetched (elbHourlyPrices). Confirms the fetcher picks the
// Classic ELB family specifically and ignores same-usagetype decoys from
// other load balancer families.
func TestELBDataProcessedPerGB(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "CLASSIC", productFamily: "Load Balancer",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-DataProcessing-Bytes"},
			onDemand:   []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.008"}},
		},
		// Real, confirmed-existing decoy: same usagetype suffix, but the
		// ALB family's own LCU-driven data-processing dimension is priced
		// differently and must not be picked here.
		bulkFixtureProduct{
			sku: "ALB_DECOY", productFamily: "Load Balancer-Application",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-DataProcessing-Bytes"},
			onDemand:   []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.02"}},
		},
	)
	bc := newTestBulkClient("AWSELB", "us-east-1", f)

	price, err := elbDataProcessedPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("elbDataProcessedPerGB: %v", err)
	}
	if price != 0.008 {
		t.Errorf("price = %v, want 0.008 (Classic ELB family, not the ALB decoy)", price)
	}
}
