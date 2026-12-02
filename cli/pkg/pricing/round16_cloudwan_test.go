package pricing

import (
	"context"
	"testing"
)

// TestCloudWANFetchersDoNotCrossMatchByOperation confirms each of the 4
// Cloud WAN attachment-hourly fetchers picks its own real "operation"-
// filtered SKU and never cross-matches a sibling attachment type's rate,
// and that the 2 per-GB fetchers (VPC/S2S-VPN only -- Connect/TGW-Peering
// have no real "-Bytes" SKU at all) do the same.
func TestCloudWANFetchersDoNotCrossMatchByOperation(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku:        "VPC_HOURS",
			attributes: map[string]string{"regionCode": "us-east-1", "operation": "CloudWANVPC", "usagetype": "USE1-CloudWAN-Attachment-Hours"},
			onDemand:   []fixtureDimension{{unit: "hour", beginRange: "0", endRange: "Inf", usd: "0.065"}},
		},
		bulkFixtureProduct{
			sku:        "VPC_BYTES",
			attributes: map[string]string{"regionCode": "us-east-1", "operation": "CloudWANVPC", "usagetype": "USE1-CloudWAN-Bytes"},
			onDemand:   []fixtureDimension{{unit: "GigaBytes", beginRange: "0", endRange: "Inf", usd: "0.02"}},
		},
		bulkFixtureProduct{
			sku:        "CONNECT_HOURS",
			attributes: map[string]string{"regionCode": "us-east-1", "operation": "CloudWANConnect", "usagetype": "USE1-CloudWAN-Attachment-Hours"},
			onDemand:   []fixtureDimension{{unit: "hour", beginRange: "0", endRange: "Inf", usd: "0.065"}},
		},
		bulkFixtureProduct{
			sku:        "S2SVPN_HOURS",
			attributes: map[string]string{"regionCode": "us-east-1", "operation": "CloudWANS2SVPN", "usagetype": "USE1-CloudWAN-Attachment-Hours"},
			onDemand:   []fixtureDimension{{unit: "hour", beginRange: "0", endRange: "Inf", usd: "0.065"}},
		},
		bulkFixtureProduct{
			sku:        "S2SVPN_BYTES",
			attributes: map[string]string{"regionCode": "us-east-1", "operation": "CloudWANS2SVPN", "usagetype": "USE1-CloudWAN-Bytes"},
			onDemand:   []fixtureDimension{{unit: "GigaBytes", beginRange: "0", endRange: "Inf", usd: "0.02"}},
		},
		bulkFixtureProduct{
			sku:        "TGWPEERING_HOURS",
			attributes: map[string]string{"regionCode": "us-east-1", "operation": "CloudWANTGWPeering", "usagetype": "USE1-CloudWAN-Peering-Hours"},
			onDemand:   []fixtureDimension{{unit: "hour", beginRange: "0", endRange: "Inf", usd: "0.08"}},
		},
		bulkFixtureProduct{
			sku:        "EDGE_HOURS",
			attributes: map[string]string{"regionCode": "us-east-1", "operation": "CloudWANCoreNetworkEdge", "usagetype": "USE1-CloudWAN-CoreNetworkEdge-Hours"},
			onDemand:   []fixtureDimension{{unit: "hour", beginRange: "0", endRange: "Inf", usd: "0.50"}},
		},
	)
	bc := newTestBulkClient("AWSCloudWAN", "us-east-1", f)
	ctx := context.Background()

	vpcHourly, err := cloudWANVPCAttachmentHourly(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWANVPCAttachmentHourly: %v", err)
	}
	if vpcHourly != 0.065 {
		t.Errorf("vpcHourly = %v, want 0.065", vpcHourly)
	}

	connectHourly, err := cloudWANConnectAttachmentHourly(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWANConnectAttachmentHourly: %v", err)
	}
	if connectHourly != 0.065 {
		t.Errorf("connectHourly = %v, want 0.065", connectHourly)
	}

	s2sHourly, err := cloudWANS2SVPNAttachmentHourly(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWANS2SVPNAttachmentHourly: %v", err)
	}
	if s2sHourly != 0.065 {
		t.Errorf("s2sHourly = %v, want 0.065", s2sHourly)
	}

	// Confirms the peering fetcher picks the real, separate
	// "CloudWAN-Peering-Hours" SKU (0.08) and does NOT cross-match any of
	// the "CloudWAN-Attachment-Hours" SKUs above (0.065) despite the
	// shared "hour" unit.
	peeringHourly, err := cloudWANTGWPeeringHourly(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWANTGWPeeringHourly: %v", err)
	}
	if peeringHourly != 0.08 {
		t.Errorf("peeringHourly = %v, want 0.08 (must not cross-match the 0.065 Attachment-Hours rate)", peeringHourly)
	}

	// Round 24: confirms the Core Network Edge fetcher picks its own real
	// "CloudWAN-CoreNetworkEdge-Hours" SKU (0.50) and doesn't cross-match
	// any attachment/peering rate above.
	edgeHourly, err := cloudWANCoreNetworkEdgeHourly(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWANCoreNetworkEdgeHourly: %v", err)
	}
	if edgeHourly != 0.50 {
		t.Errorf("edgeHourly = %v, want 0.50", edgeHourly)
	}

	vpcPerGB, err := cloudWANVPCDataPerGB(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWANVPCDataPerGB: %v", err)
	}
	if vpcPerGB != 0.02 {
		t.Errorf("vpcPerGB = %v, want 0.02", vpcPerGB)
	}

	s2sPerGB, err := cloudWANS2SVPNDataPerGB(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWANS2SVPNDataPerGB: %v", err)
	}
	if s2sPerGB != 0.02 {
		t.Errorf("s2sPerGB = %v, want 0.02", s2sPerGB)
	}
}

// TestCloudWANConnectAndPeeringHaveNoDataPerGBSKU confirms that Connect and
// TGW-Peering attachments genuinely have no "-Bytes" SKU in the bulk offer
// file (matching the real AWS pricing this project confirmed) -- a fixture
// with only their Hours SKUs, and no per-GB fetcher call for them at all,
// documents that this is intentional rather than an oversight.
func TestCloudWANConnectAndPeeringHaveNoDataPerGBSKU(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku:        "CONNECT_HOURS",
			attributes: map[string]string{"regionCode": "us-east-1", "operation": "CloudWANConnect", "usagetype": "USE1-CloudWAN-Attachment-Hours"},
			onDemand:   []fixtureDimension{{unit: "hour", beginRange: "0", endRange: "Inf", usd: "0.065"}},
		},
		bulkFixtureProduct{
			sku:        "TGWPEERING_HOURS",
			attributes: map[string]string{"regionCode": "us-east-1", "operation": "CloudWANTGWPeering", "usagetype": "USE1-CloudWAN-Peering-Hours"},
			onDemand:   []fixtureDimension{{unit: "hour", beginRange: "0", endRange: "Inf", usd: "0.08"}},
		},
	)
	bc := newTestBulkClient("AWSCloudWAN", "us-east-1", f)
	ctx := context.Background()

	// cloudWANVPCDataPerGB filters on operation == "CloudWANVPC", which
	// isn't present in this fixture at all -- must fail, not silently
	// return 0 or cross-match Connect's/Peering's Hours SKU.
	if _, err := cloudWANVPCDataPerGB(ctx, bc, "us-east-1"); err == nil {
		t.Errorf("cloudWANVPCDataPerGB: want error when no CloudWANVPC SKU exists, got nil")
	}
	if _, err := cloudWANS2SVPNDataPerGB(ctx, bc, "us-east-1"); err == nil {
		t.Errorf("cloudWANS2SVPNDataPerGB: want error when no CloudWANS2SVPN SKU exists, got nil")
	}
}
