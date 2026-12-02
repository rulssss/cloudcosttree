package pricing

import (
	"context"
	"testing"
)

// TestInterRegionDataOutPerGBBuildsThePerDestinationMatrix confirms
// interRegionDataOutPerGB picks the "InterRegion Outbound" AWS-Region ->
// AWS-Region products for the requested source region, keyed by destination,
// and ignores the internet-egress / intra-region / other-source decoys that
// share the (not region-scoped) AWSDataTransfer bulk file.
func TestInterRegionDataOutPerGBBuildsThePerDestinationMatrix(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "IR-USE2",
			attributes: map[string]string{
				"fromRegionCode": "us-east-1", "toRegionCode": "us-east-2",
				"transferType": "InterRegion Outbound", "fromLocationType": "AWS Region", "toLocationType": "AWS Region",
				"usagetype": "USE1-USE2-AWS-Out-Bytes",
			},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.01"}},
		},
		bulkFixtureProduct{
			sku: "IR-EUW1",
			attributes: map[string]string{
				"fromRegionCode": "us-east-1", "toRegionCode": "eu-west-1",
				"transferType": "InterRegion Outbound", "fromLocationType": "AWS Region", "toLocationType": "AWS Region",
				"usagetype": "USE1-EUW1-AWS-Out-Bytes",
			},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.02"}},
		},
		// Decoys that must NOT appear in the matrix.
		bulkFixtureProduct{sku: "OUT", attributes: map[string]string{
			"fromRegionCode": "us-east-1", "transferType": "AWS Outbound", "usagetype": "DataTransfer-Out-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.09"}}},
		bulkFixtureProduct{sku: "XAZ", attributes: map[string]string{
			"fromRegionCode": "us-east-1", "transferType": "IntraRegion", "usagetype": "DataTransfer-Regional-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.01"}}},
		bulkFixtureProduct{sku: "IR-OTHERSRC", attributes: map[string]string{
			"fromRegionCode": "eu-west-1", "toRegionCode": "us-east-1",
			"transferType": "InterRegion Outbound", "fromLocationType": "AWS Region", "toLocationType": "AWS Region",
			"usagetype": "EUW1-USE1-AWS-Out-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.02"}}},
		bulkFixtureProduct{sku: "IR-EDGE", attributes: map[string]string{
			"fromRegionCode": "us-east-1", "toRegionCode": "",
			"transferType": "InterRegion Outbound", "toLocationType": "AWS Edge Location",
			"usagetype": "USE1-CloudFront-Out-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.06"}}},
	)
	bc := newTestBulkClient("AWSDataTransfer", "us-east-1", f)

	got, err := interRegionDataOutPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("interRegionDataOutPerGB: %v", err)
	}
	want := map[string]float64{"us-east-2": 0.01, "eu-west-1": 0.02}
	if len(got) != len(want) {
		t.Fatalf("matrix = %v, want %v", got, want)
	}
	for dst, rate := range want {
		if got[dst] != rate {
			t.Errorf("matrix[%s] = %v, want %v", dst, got[dst], rate)
		}
	}
}

// TestInterRegionDataOutPerGBMissingSource errors rather than returning an
// empty matrix when the source region sells no InterRegion Outbound product.
func TestInterRegionDataOutPerGBMissingSource(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{sku: "IR-OTHERSRC", attributes: map[string]string{
			"fromRegionCode": "eu-west-1", "toRegionCode": "us-east-1",
			"transferType": "InterRegion Outbound", "fromLocationType": "AWS Region", "toLocationType": "AWS Region",
			"usagetype": "EUW1-USE1-AWS-Out-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.02"}}},
	)
	bc := newTestBulkClient("AWSDataTransfer", "us-east-1", f)

	if _, err := interRegionDataOutPerGB(context.Background(), bc, "us-east-1"); err == nil {
		t.Fatal("interRegionDataOutPerGB: want error for a source region with no products, got nil")
	}
}
