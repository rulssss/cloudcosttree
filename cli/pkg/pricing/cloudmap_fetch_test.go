package pricing

import (
	"context"
	"testing"
)

// AWSCloudMap us-east-1 rows (verified 2026-12-01).
func TestCloudMapFetchers(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{sku: "RES", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Cloud-Map-Resources"},
			onDemand: []fixtureDimension{{unit: "CloudMapResource", beginRange: "0", endRange: "Inf", usd: "0.1000000000"}}},
		bulkFixtureProduct{sku: "API", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Cloud-Map-API-Calls"},
			onDemand: []fixtureDimension{{unit: "CloudMapAPICall", beginRange: "0", endRange: "Inf", usd: "0.0000010000"}}},
		bulkFixtureProduct{sku: "DIR", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Cloud-Map-DIR-API-Calls"},
			onDemand: []fixtureDimension{{unit: "CloudMapAPICall", beginRange: "0", endRange: "Inf", usd: "0.0000099000"}}},
	)
	bc := newTestBulkClient("AWSCloudMap", "us-east-1", f)
	if got, err := cloudMapInstanceMonthly(context.Background(), bc, "us-east-1"); err != nil || got != 0.10 {
		t.Errorf("per instance = %v, err = %v; want 0.10", got, err)
	}
	if got, err := cloudMapAPICallPrice(context.Background(), bc, "us-east-1"); err != nil || got != 0.000001 {
		t.Errorf("per API call = %v, err = %v; want 0.000001 (not the DIR decoy)", got, err)
	}
}
