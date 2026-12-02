package pricing

import (
	"context"
	"testing"
)

// AmazonCloudFront aws-other rows (verified 2026-12-01).
func TestCloudFrontFunctionRateFromRealRows(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{sku: "CFF", attributes: map[string]string{"usagetype": "Executions-CloudFrontFunctions", "location": "Any"},
		onDemand: []fixtureDimension{
			{unit: "Executions", beginRange: "0", endRange: "2000000", usd: "0.0000000000"},
			{unit: "Executions", beginRange: "2000000", endRange: "Inf", usd: "0.0000001000"},
		}})
	per, free, err := cloudFrontFunctionRate(context.Background(), newTestBulkClient("AmazonCloudFront", "aws-other", f), "us-east-1")
	if err != nil || per != 0.0000001 || free != 2000000 {
		t.Fatalf("per = %v, free = %v, err = %v", per, free, err)
	}
}
