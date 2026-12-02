package pricing

import (
	"context"
	"testing"
)

// TestCrossAZDataPerGBReadsTheIntraRegionRate confirms crossAZDataPerGB picks
// the "IntraRegion" / "DataTransfer-Regional-Bytes" product for the requested
// region and ignores the internet-egress, inbound, and other-region decoys
// that share the (not region-scoped) AWSDataTransfer bulk file.
func TestCrossAZDataPerGBReadsTheIntraRegionRate(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku:           "XAZ",
			productFamily: "Data Transfer",
			attributes: map[string]string{
				"fromRegionCode": "us-east-1",
				"transferType":   "IntraRegion",
				"usagetype":      "DataTransfer-Regional-Bytes",
			},
			onDemand: []fixtureDimension{
				{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.01"},
			},
		},
		// Decoys that must NOT be picked.
		bulkFixtureProduct{sku: "OUT", attributes: map[string]string{
			"fromRegionCode": "us-east-1", "transferType": "AWS Outbound", "usagetype": "DataTransfer-Out-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.09"}}},
		bulkFixtureProduct{sku: "OTHER", attributes: map[string]string{
			"fromRegionCode": "eu-west-1", "transferType": "IntraRegion", "usagetype": "EU-DataTransfer-Regional-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.02"}}},
	)
	bc := newTestBulkClient("AWSDataTransfer", "us-east-1", f)

	price, err := crossAZDataPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("crossAZDataPerGB: %v", err)
	}
	if price != 0.01 {
		t.Fatalf("crossAZDataPerGB = %v, want 0.01", price)
	}
}

// TestCrossAZDataPerGBMissingRegion errors rather than falling back to another
// region's rate when the requested region has no IntraRegion product.
func TestCrossAZDataPerGBMissingRegion(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{sku: "OTHER", attributes: map[string]string{
			"fromRegionCode": "eu-west-1", "transferType": "IntraRegion", "usagetype": "EU-DataTransfer-Regional-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.02"}}},
	)
	bc := newTestBulkClient("AWSDataTransfer", "us-east-1", f)

	if _, err := crossAZDataPerGB(context.Background(), bc, "us-east-1"); err == nil {
		t.Fatal("crossAZDataPerGB: want error for a region with no IntraRegion product, got nil")
	}
}
