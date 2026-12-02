package pricing

import (
	"context"
	"encoding/json"
	"math"
	"testing"
)

// TestDataOutTiersReadsTheWholeLadder confirms dataOutTiers returns every
// rung of the "AWS Outbound" internet-egress product, sorted by where each
// tier starts, ignoring same-region / inbound / other-region-source decoys.
func TestDataOutTiersReadsTheWholeLadder(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku:           "OUT",
			productFamily: "Data Transfer",
			attributes: map[string]string{
				"fromRegionCode": "us-east-1",
				"transferType":   "AWS Outbound",
				"usagetype":      "DataTransfer-Out-Bytes",
			},
			// Deliberately out of order to prove sorting.
			onDemand: []fixtureDimension{
				{unit: "GB", beginRange: "153600", endRange: "Inf", usd: "0.05"},
				{unit: "GB", beginRange: "0", endRange: "10240", usd: "0.09"},
				{unit: "GB", beginRange: "51200", endRange: "153600", usd: "0.07"},
				{unit: "GB", beginRange: "10240", endRange: "51200", usd: "0.085"},
			},
		},
		// Decoys that must NOT be picked.
		bulkFixtureProduct{sku: "IN", attributes: map[string]string{
			"fromRegionCode": "us-east-1", "transferType": "AWS Inbound", "usagetype": "DataTransfer-In-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.00"}}},
		bulkFixtureProduct{sku: "OTHER", attributes: map[string]string{
			"fromRegionCode": "eu-west-1", "transferType": "AWS Outbound", "usagetype": "DataTransfer-Out-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.11"}}},
	)
	bc := newTestBulkClient("AWSDataTransfer", "us-east-1", f)

	tiers, err := dataOutTiers(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("dataOutTiers: %v", err)
	}
	if len(tiers) != 4 {
		t.Fatalf("got %d tiers, want 4: %+v", len(tiers), tiers)
	}
	wantUpTo := []float64{10240, 51200, 153600, 0} // +Inf stored as 0 sentinel (JSON-safe)
	wantRate := []float64{0.09, 0.085, 0.07, 0.05}
	for i, tr := range tiers {
		if tr.UpToGB != wantUpTo[i] || tr.PricePerGB != wantRate[i] {
			t.Errorf("tier %d = {UpTo %v, $%v}, want {UpTo %v, $%v}", i, tr.UpToGB, tr.PricePerGB, wantUpTo[i], wantRate[i])
		}
		if math.IsInf(tr.UpToGB, 0) {
			t.Errorf("tier %d UpToGB is +/-Inf — encoding/json can't marshal it (this is what broke a full regen)", i)
		}
	}
	// Regression: the whole ladder must survive a JSON round-trip, since
	// generate-prices marshals the catalog to data/prices.json.
	if _, err := json.Marshal(tiers); err != nil {
		t.Fatalf("json.Marshal(tiers): %v", err)
	}

	// The scalar first-tier rate stays consistent with tier 0.
	flat, err := dataOutPricePerGB(context.Background(), bc, "us-east-1")
	if err != nil || flat != 0.09 {
		t.Errorf("dataOutPricePerGB = %v, %v; want 0.09", flat, err)
	}
}
