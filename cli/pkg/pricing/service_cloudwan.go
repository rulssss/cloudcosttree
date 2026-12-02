package pricing

import (
	"context"
	"fmt"
)

// cloudWANVPCAttachmentHourly fetches AWS Cloud WAN's per-VPC-attachment
// hourly rate (usagetype suffix "CloudWAN-Attachment-Hours", filtered by
// "operation" == "CloudWANVPC" -- confirmed against the real bulk
// AWSCloudWAN offer file: $0.065/hr in us-east-1). Same billing shape as
// this project's already-priced "transit_gateway" (aws_ec2_transit_gateway_
// vpc_attachment): a flat per-attachment-hour fee, one Terraform resource
// == exactly one billable attachment (confirmed via aws_networkmanager_
// vpc_attachment's real schema: no count/quantity argument exists).
func cloudWANVPCAttachmentHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCloudWAN", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CloudWANVPC"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CloudWAN-Attachment-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Cloud WAN VPC attachment price not found in %s", region)
	}
	return price, nil
}

// cloudWANVPCDataPerGB fetches Cloud WAN's real per-GB data processing
// charge for a VPC attachment (usagetype suffix "CloudWAN-Bytes", operation
// "CloudWANVPC" -- confirmed: $0.02/GB in us-east-1, a genuinely separate
// billed dimension from cloudWANVPCAttachmentHourly's per-hour fee, same
// shape as the existing "transit_gateway" TGWDataGB/TransitGatewayData
// PricePerGB pair).
func cloudWANVPCDataPerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCloudWAN", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CloudWANVPC"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CloudWAN-Bytes")
	})
	if !ok {
		return 0, fmt.Errorf("Cloud WAN VPC data processing price not found in %s", region)
	}
	return price, nil
}

// cloudWANConnectAttachmentHourly fetches Cloud WAN Connect's per-attachment
// hourly rate (operation "CloudWANConnect", same "CloudWAN-Attachment-Hours"
// usagetype suffix as the VPC attachment above -- confirmed: no separate
// "CloudWAN-Bytes" SKU exists for this operation, so Connect attachments
// have no real per-GB dimension to price, mirroring how this project's
// existing "transit_gateway_connect" also has no data-processing charge).
func cloudWANConnectAttachmentHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCloudWAN", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CloudWANConnect"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CloudWAN-Attachment-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Cloud WAN Connect attachment price not found in %s", region)
	}
	return price, nil
}

// cloudWANS2SVPNAttachmentHourly fetches Cloud WAN's Site-to-Site VPN
// attachment hourly rate (operation "CloudWANS2SVPN", "CloudWAN-Attachment-
// Hours" usagetype suffix -- confirmed: $0.065/hr in us-east-1, same rate as
// the VPC/Connect attachments above but a genuinely separate SKU per
// region).
func cloudWANS2SVPNAttachmentHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCloudWAN", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CloudWANS2SVPN"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CloudWAN-Attachment-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Cloud WAN Site-to-Site VPN attachment price not found in %s", region)
	}
	return price, nil
}

// cloudWANS2SVPNDataPerGB fetches Cloud WAN's real per-GB data processing
// charge for a Site-to-Site VPN attachment (usagetype suffix "CloudWAN-
// Bytes", operation "CloudWANS2SVPN" -- confirmed: $0.02/GB in us-east-1,
// same shape as cloudWANVPCDataPerGB above but a genuinely separate SKU).
func cloudWANS2SVPNDataPerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCloudWAN", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CloudWANS2SVPN"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CloudWAN-Bytes")
	})
	if !ok {
		return 0, fmt.Errorf("Cloud WAN Site-to-Site VPN data processing price not found in %s", region)
	}
	return price, nil
}

// cloudWANTGWPeeringHourly fetches Cloud WAN's Transit Gateway peering
// hourly rate -- a real, separate SKU from the three attachment types above
// (confirmed: its own usagetype suffix "CloudWAN-Peering-Hours", not
// "CloudWAN-Attachment-Hours"; operation "CloudWANTGWPeering"; $0.065/hr in
// us-east-1 but $0.08/hr in eu-west-1, confirmed to genuinely vary by
// region unlike the other three). No "-Bytes" SKU exists for this
// operation either, matching Connect's no-data-charge shape above.
func cloudWANTGWPeeringHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCloudWAN", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CloudWANTGWPeering"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CloudWAN-Peering-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Cloud WAN Transit Gateway peering price not found in %s", region)
	}
	return price, nil
}

// cloudWANCoreNetworkEdgeHourly fetches Cloud WAN's per-edge-location hourly
// rate (operation "CloudWANCoreNetworkEdge", usagetype suffix "CloudWAN-
// CoreNetworkEdge-Hours" -- confirmed against the real bulk AWSCloudWAN
// offer file: $0.50/hr in us-east-1, its own genuinely separate SKU from
// every attachment/peering fee above). Round 24: this was the one operation
// service_cloudwan.go never fetched at all, so every real Cloud WAN core
// network (aws_networkmanager_core_network) priced as a flat $0 regardless
// of how many regional edges it actually ran -- often a bigger real charge
// than any single attachment fee this file already prices. See
// model.Resource.CloudWANCoreNetworkEdges' doc comment for how the real
// edge count is resolved per format.
func cloudWANCoreNetworkEdgeHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCloudWAN", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CloudWANCoreNetworkEdge"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CloudWAN-CoreNetworkEdge-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Cloud WAN Core Network Edge price not found in %s", region)
	}
	return price, nil
}
