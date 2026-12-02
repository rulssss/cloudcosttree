package pricing

import (
	"context"
	"testing"
)

// TestSNSFifoPerRequestUsesFIFORateNotStandard covers a round-24 finding:
// aws_sns_topic's real declared fifo_topic was never read, so every FIFO
// topic priced at Standard's real, tiered per-request rate ($0.50/million
// beyond its 1M/month free tier) instead of FIFO's real, separate, flat,
// no-free-tier rate — confirmed against the real bulk AmazonSNS offer file:
// Standard $0.0000005/request vs FIFO's cheaper $0.0000003/request, a ~40%
// overcharge for every FIFO topic before this fetcher existed. Confirms the
// new fetcher picks the real "F-Request-Tier1" usagetype and does not
// cross-match Standard's "Requests-Tier1" free-tier dimension.
func TestSNSFifoPerRequestUsesFIFORateNotStandard(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku:        "STANDARD_FREE",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Requests-Tier1"},
			onDemand:   []fixtureDimension{{unit: "Requests", beginRange: "0", endRange: "1000000", usd: "0"}},
		},
		bulkFixtureProduct{
			sku:        "STANDARD_PAID",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Requests-Tier1"},
			onDemand:   []fixtureDimension{{unit: "Requests", beginRange: "1000000", endRange: "Inf", usd: "0.0000005"}},
		},
		bulkFixtureProduct{
			sku:        "FIFO",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-F-Request-Tier1"},
			onDemand:   []fixtureDimension{{unit: "Requests", beginRange: "0", endRange: "Inf", usd: "0.0000003"}},
		},
	)
	bc := newTestBulkClient("AmazonSNS", "us-east-1", f)

	standard, err := snsPerRequest(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("snsPerRequest: %v", err)
	}
	if standard != 0.0000005 {
		t.Errorf("standard = %v, want 0.0000005 (real paid tier, must skip the free-tier dimension)", standard)
	}

	fifo, err := snsFifoPerRequest(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("snsFifoPerRequest: %v", err)
	}
	if fifo != 0.0000003 {
		t.Errorf("fifo = %v, want 0.0000003 (FIFO rate, not Standard's pricier 0.0000005)", fifo)
	}
}
