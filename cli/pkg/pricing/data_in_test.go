package pricing

import (
	"context"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// The inbound rate comes from AWS (it used to be a hard-coded 0).
func TestDataInPriceComesFromAWS(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{sku: "IN", attributes: map[string]string{"toRegionCode": "us-east-1", "transferType": "AWS Inbound", "usagetype": "DataTransfer-In-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.0000000000"}}},
		bulkFixtureProduct{sku: "OUT", attributes: map[string]string{"fromRegionCode": "us-east-1", "transferType": "AWS Outbound", "usagetype": "DataTransfer-Out-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.09"}}},
	)
	bc := newTestBulkClient("AWSDataTransfer", "us-east-1", f)
	if got, err := dataInPricePerGB(context.Background(), bc, "us-east-1"); err != nil || got != 0 {
		t.Errorf("got %v, err %v; want the published $0", got, err)
	}
	if _, err := dataInPricePerGB(context.Background(), newTestBulkClient("AWSDataTransfer", "us-east-1", newBulkFileFixture()), "us-east-1"); err == nil {
		t.Error("no inbound row must be an error (not a silent $0)")
	}
}

// The rds_proxy fallback (targets unknown: 2 vCPU) used a fixed $0.015 in
// every region; it now uses the region's fetched rate (sa-east-1 $0.030).
func TestRDSProxyFallbackUsesTheRegionRate(t *testing.T) {
	out := &cost.RegionalPrices{ResourceHourly: map[string]float64{}, RDSProxyPerVCPUHourly: 0.03,
		RDSInstanceHourly: map[string]float64{"db.t3.micro": 0.017}}
	fetchFallbackResourceHourly(out)
	if got := out.ResourceHourly["rds_proxy"]; got != 0.06 {
		t.Errorf("rds_proxy fallback = %v, want 2 vCPU x $0.030 = 0.06", got)
	}
}
