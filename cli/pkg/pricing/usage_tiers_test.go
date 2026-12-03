package pricing

import (
	"context"
	"strings"
	"testing"
)

// AmazonKinesisFirehose eu-west-2 (verified 2026-12-02): the same BilledBytes
// ladder is listed under PutRecord and PutRecordBatch.
func TestUsageRateTiersAcceptsIdenticalDuplicatesOnly(t *testing.T) {
	row := func(op, t2 string) bulkFixtureProduct {
		return bulkFixtureProduct{attributes: map[string]string{"regionCode": "eu-west-2", "usagetype": "EUW2-BilledBytes", "operation": op},
			onDemand: []fixtureDimension{
				{unit: "GB", beginRange: "0", endRange: "512000", usd: "0.035"},
				{unit: "GB", beginRange: "512000", endRange: "2048000", usd: t2},
				{unit: "GB", beginRange: "2048000", endRange: "Inf", usd: "0.024"},
			}}
	}
	var spec usageTierSpec
	for _, s := range usageTierSpecs {
		if s.key == "kinesis_firehose" {
			spec = s
		}
	}
	same := newTestBulkClient("AmazonKinesisFirehose", "eu-west-2", newBulkFileFixture(row("PutRecord", "0.03"), row("PutRecordBatch", "0.03")))
	ladder, err := usageRateTiers(context.Background(), same, "eu-west-2", spec)
	if err != nil || len(ladder) != 3 || ladder[0].UpToGB != 512000 || ladder[1].PricePerGB != 0.03 || ladder[2].UpToGB != 0 {
		t.Fatalf("ladder = %+v, err = %v; want 3 rungs, the last open-ended", ladder, err)
	}
	different := newTestBulkClient("AmazonKinesisFirehose", "eu-west-2", newBulkFileFixture(row("PutRecord", "0.03"), row("PutRecordBatch", "0.031")))
	if _, err := usageRateTiers(context.Background(), different, "eu-west-2", spec); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("different ladders: err = %v, want an ambiguity error", err)
	}
}
