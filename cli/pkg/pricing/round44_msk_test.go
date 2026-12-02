package pricing

import (
	"context"
	"testing"
)

// Round 44: mskStorageThroughputPerMibpsMonthly fetches MSK's provisioned
// storage throughput rate (usagetype "Kafka.Throughput", operation
// "RunVolume") — distinct from the GP2 per-GB storage rate.
func TestMSKStorageThroughputPerMibpsMonthly(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			productFamily: "Managed Streaming for Apache Kafka (MSK)",
			attributes:    map[string]string{"regionCode": "us-east-1", "operation": "RunVolume", "usagetype": "USE1-Kafka.Throughput"},
			onDemand:      []fixtureDimension{{unit: "MiBps-Mo", beginRange: "0", endRange: "Inf", usd: "0.08"}},
		},
		bulkFixtureProduct{
			productFamily: "Managed Streaming for Apache Kafka (MSK)",
			attributes:    map[string]string{"regionCode": "us-east-1", "operation": "RunVolume", "usagetype": "USE1-Kafka.Storage.GP2"},
			onDemand:      []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.10"}},
		},
	)
	bc := newTestBulkClient("AmazonMSK", "us-east-1", f)

	rate, err := mskStorageThroughputPerMibpsMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("mskStorageThroughputPerMibpsMonthly: %v", err)
	}
	if rate != 0.08 {
		t.Errorf("MSK throughput rate = %v, want 0.08 (not the 0.10 GP2 storage rate)", rate)
	}
}
