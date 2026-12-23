package pricing

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// eksClusterHourly fetches the EKS control-plane hourly rate (a flat
// per-cluster charge, independent of node size/count).
func eksClusterHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEKS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "AmazonEKS-Hours:perCluster")
	})
	if !ok {
		return 0, fmt.Errorf("EKS cluster hourly price not found in %s", region)
	}
	return price, nil
}

// eksCapabilityHourly fetches one of EKS's three managed-add-on
// ("capability") flat per-capability-hour rates — confirmed against the
// real AmazonEKS bulk offer file: three separate real usagetypes
// (...AmazonEKSCapabilities-{ACK,KRO,ArgoCD}-Hours:perCapability), each its
// own real price ($0.005/$0.005/$0.03 in us-east-1). canonicalSuffix is one
// of those three literal suffixes; a separate CR-Hours:perCustomResource
// usage-metered dimension also exists per capability type (billed per
// managed custom resource, not a flat rate) and is deliberately not
// fetched here — no static Terraform attribute or usage input expresses
// how many custom resources a capability will manage.
func eksCapabilityHourly(ctx context.Context, bc *bulkClient, region, canonicalSuffix string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEKS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], canonicalSuffix)
	})
	if !ok {
		return 0, fmt.Errorf("EKS capability price (%s) not found in %s", canonicalSuffix, region)
	}
	return price, nil
}

func eksCapabilityACKHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return eksCapabilityHourly(ctx, bc, region, "AmazonEKSCapabilities-ACK-Hours:perCapability")
}

func eksCapabilityKROHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return eksCapabilityHourly(ctx, bc, region, "AmazonEKSCapabilities-KRO-Hours:perCapability")
}

func eksCapabilityArgoCDHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return eksCapabilityHourly(ctx, bc, region, "AmazonEKSCapabilities-ArgoCD-Hours:perCapability")
}

// eksExtendedSupportHourly fetches EKS Extended Support's real flat
// per-cluster-hour surcharge (usagetype "AmazonEKS-Hours:extendedSupport",
// $0.50/hr in us-east-1) — only added when a cluster's real declared
// upgrade_policy.support_type is explicitly "EXTENDED" (see
// model.Resource.EKSUpgradePolicySupportType's doc comment).
func eksExtendedSupportHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEKS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "AmazonEKS-Hours:extendedSupport")
	})
	if !ok {
		return 0, fmt.Errorf("EKS extended support price not found in %s", region)
	}
	return price, nil
}

// elastiCacheNodeEngineHourlyPrices fetches every real ElastiCache
// (classic) node type's on-demand hourly rate, keyed
// "<node_type>_<engine>" (e.g. "cache.r6g.large_redis") — same composed
// key aws_memorydb_cluster's parsing and pkg/cost.HourlyRate's
// "memorydb_cluster" case already use, since engine genuinely changes the
// price for the same node type (confirmed real: Redis/Memcached share a
// rate, Valkey is cheaper). Same "Cache Instance" productFamily +
// ExtendedSupport-surcharge exclusion elastiCacheNodeHourly above already
// established, just without that function's single node-type filter.
func elastiCacheNodeEngineHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonElastiCache", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Cache Instance" && a["instanceType"] != "" && a["cacheEngine"] != ""
	})

	prices := map[string]float64{}
	for _, p := range products {
		instanceType := p.Attributes["instanceType"]
		// Only the canonical "NodeUsage:<node_type>" line item is the real
		// on-demand node rate. AWS's bulk file also carries, under the same
		// productFamily/instanceType/cacheEngine, prefixed variants that are
		// NOT the standard rate: "<REGION>-Outpost-NodeUsage:..." (the
		// cheaper Outpost-hardware rate, ~40% of the region rate) and
		// "<REGION>-SyncDurability-NodeUsage:..." (a Multi-AZ durability
		// *surcharge*, ~18% of the node rate, present for Valkey). The old
		// last-write-wins loop keyed by (instanceType, engine) let whichever
		// of those the bulk file happened to list last overwrite the real
		// rate, non-deterministically underpricing ~1/3 of all node types
		// (every Graviton Valkey rate landed on the SyncDurability surcharge,
		// 5.5x too low). matchesUsageTypeExact requires the part before the
		// single region-code hyphen to equal one whole token, so a plain
		// "USE1-Outpost-..." / "USE1-SyncDurability-..." / Extended Support
		// prefix is rejected while a bare "NodeUsage:..." (us-east-1) or
		// "USW2-NodeUsage:..." (other regions) still matches.
		if !matchesUsageTypeExact(p.Attributes["usagetype"], "NodeUsage:"+instanceType) {
			continue
		}
		key := strings.ToLower(instanceType) + "_" + strings.ToLower(p.Attributes["cacheEngine"])
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, key, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no ElastiCache node/engine prices found in %s", region)
	}
	return prices, nil
}

// m2InstanceEngineHourlyPrices fetches every real AWS M2 (Mainframe
// Modernization) environment instance type's on-demand hourly rate, keyed
// "<instance_type>_<engine_type>" (e.g. "m5.large_microfocus") — same
// composed-key convention elastiCacheNodeEngineHourlyPrices above uses,
// since engine genuinely changes the price for the same instance type (the
// Blu Age Runtime engine is roughly 18x cheaper per vCPU than the Enterprise
// Server/Micro Focus engine — confirmed real, not a typo). Service code is
// "AWSM2" (not "AWSMainframeModernization"). The bulk file's single
// productFamily ("AWS Managed Services") also carries unrelated dev-tooling
// SKUs (Blu Age/Enterprise Developer, Analyzer, Build Tools — all
// AppStream-based) and a "Blu Age Runtime on EC2" self-managed variant with
// identical rates but a different usagetype suffix; only the two real
// aws_m2_environment engines' productName values are matched here. Free-tier
// usagetype variants (freetier=="Free", price 0) are excluded — a real
// free-tier SKU, not a discount, that would otherwise silently zero out a
// paid instance type depending on map iteration order.
func m2InstanceEngineHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSM2", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] != "" && a["freetier"] != "Free"
	})

	prices := map[string]float64{}
	for _, p := range products {
		var engine string
		switch p.Attributes["productName"] {
		case "Enterprise Server":
			engine = "microfocus"
		case "Blu Age Runtime":
			engine = "bluage"
		default:
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		key := strings.ToLower(p.Attributes["instanceType"]) + "_" + engine
		setPrice(prices, key, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no AWS M2 instance/engine prices found in %s", region)
	}
	return prices, nil
}

// elastiCacheServerlessRates fetches ElastiCache Serverless's two real,
// per-engine on-demand rates — ECPU-hour (compute) and GB-hour (data
// storage) — for all three engines Terraform's aws_elasticache_serverless_
// cache supports (Redis OSS, Memcached, Valkey), confirmed genuinely
// distinct per engine against real AWS bulk data (e.g. Valkey is cheaper
// than Redis/Memcached on both dimensions). Unlike elastiCacheNodeHourly
// above, this doesn't need a single-benchmark stand-in: ElastiCache
// Serverless's bulk products carry a real "cacheEngine" attribute directly
// (Redis/Memcached/Valkey), so every engine's real rate is available with
// no usagetype string-parsing needed — same shape as glueDPUHourlyRates'
// two-rates-in-one-fetch. BackupUsage:<engine> products (also present under
// operation=="CreateServerlessCache") are deliberately excluded — backup
// storage isn't modeled, same posture as RDS backup storage elsewhere in
// this file.
func elastiCacheServerlessRates(ctx context.Context, bc *bulkClient, region string) (ecpuHourly, storageGBHourly map[string]float64, err error) {
	f, err := bc.region(ctx, "AmazonElastiCache", region)
	if err != nil {
		return nil, nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CreateServerlessCache"
	})

	ecpuHourly = map[string]float64{}
	storageGBHourly = map[string]float64{}
	for _, p := range products {
		engine := strings.ToLower(p.Attributes["cacheEngine"])
		if engine == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		switch {
		case strings.Contains(p.Attributes["usagetype"], "ElastiCacheProcessingUnits"):
			ecpuHourly[engine] = price
		case strings.Contains(p.Attributes["usagetype"], "CachedData"):
			storageGBHourly[engine] = price
		}
	}
	if len(ecpuHourly) == 0 || len(storageGBHourly) == 0 {
		return nil, nil, fmt.Errorf("ElastiCache Serverless prices not found in %s", region)
	}
	return ecpuHourly, storageGBHourly, nil
}

// redshiftNodeInstanceHourlyPrices fetches every real Redshift node type's
// on-demand hourly rate, keyed by instance type (e.g. "ra3.xlplus") —
// unlike MSK, Redshift's bulk products carry a real "instanceType"
// attribute directly (confirmed against real bulk data: dc2/ra3/rg
// families, 10 current types), so this needs no usagetype string parsing
// at all — same direct-attribute pattern as ec2DedicatedHostFamilyHourlyPrices.
func redshiftNodeInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonRedshift", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Compute Instance"
	})

	prices := map[string]float64{}
	for _, p := range products {
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		if instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Redshift node instance prices found in %s", region)
	}
	return prices, nil
}

// redshiftNodeInstanceReservedPrices is redshiftNodeInstanceHourlyPrices'
// 1-year no-upfront Reserved Node counterpart, keyed identically by
// lowercased instance type (e.g. "ra3.xlplus"). Feeds
// cost.PriceCatalog.ReservedSavingsHourly for a "redshift" resource
// against the account's held Reserved Nodes (redshift:DescribeReservedNodes).
func redshiftNodeInstanceReservedPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonRedshift", region)
	if err != nil {
		return nil, err
	}
	products := f.reservedProducts(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Compute Instance" && a["instanceType"] != ""
	}, "1yr", "standard", "No Upfront")

	prices := map[string]float64{}
	for _, p := range products {
		it := strings.ToLower(p.Attributes["instanceType"])
		if it == "" {
			continue
		}
		if price, ok := firstPrice([]product{p}); ok {
			setPrice(prices, it, price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Redshift reserved node prices found in %s", region)
	}
	return prices, nil
}

// elastiCacheNodeEngineReservedPrices is elastiCacheNodeEngineHourlyPrices'
// 1-year no-upfront Reserved Cache Node counterpart, keyed identically
// ("<node_type>_<engine>", e.g. "cache.r6g.large_redis"). Feeds
// cost.PriceCatalog.ReservedSavingsHourly for an "elasticache_cluster"
// resource against held Reserved Cache Nodes
// (elasticache:DescribeReservedCacheNodes).
func elastiCacheNodeEngineReservedPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonElastiCache", region)
	if err != nil {
		return nil, err
	}
	products := f.reservedProducts(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Cache Instance" && a["instanceType"] != "" && a["cacheEngine"] != ""
	}, "1yr", "standard", "No Upfront")

	prices := map[string]float64{}
	for _, p := range products {
		instanceType := p.Attributes["instanceType"]
		// Same canonical-usagetype guard as elastiCacheNodeEngineHourlyPrices
		// above — reject the Outpost/SyncDurability/Extended Support prefixed
		// variants so a non-standard line item can't overwrite the real
		// reserved node rate depending on bulk-file order.
		if !matchesUsageTypeExact(p.Attributes["usagetype"], "NodeUsage:"+instanceType) {
			continue
		}
		key := strings.ToLower(instanceType) + "_" + strings.ToLower(p.Attributes["cacheEngine"])
		if price, ok := firstPrice([]product{p}); ok {
			setPrice(prices, key, price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no ElastiCache reserved node prices found in %s", region)
	}
	return prices, nil
}

// transitGatewayVPCAttachmentHourly fetches Transit Gateway's per-VPC-
// attachment hourly rate.
func transitGatewayVPCAttachmentHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["attachmentType"] == "VPC"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "TransitGateway-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Transit Gateway VPC attachment price not found in %s", region)
	}
	return price, nil
}

// transitGatewayDataPerGB fetches Transit Gateway's real per-GB data
// processing charge for a VPC attachment (usagetype "TransitGateway-Bytes",
// confirmed against the real bulk offer file: a genuinely separate billed
// dimension from transitGatewayVPCAttachmentHourly's per-hour attachment
// fee, $0.02/GB in us-east-1) — previously never fetched at all, so a real
// TGW-heavy architecture (multi-VPC hub, Direct Connect) had this whole
// component silently missing rather than flagged unpriced.
func transitGatewayDataPerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["attachmentType"] == "VPC"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "TransitGateway-Bytes")
	})
	if !ok {
		return 0, fmt.Errorf("Transit Gateway data processing price not found in %s", region)
	}
	return price, nil
}

// transitGatewayConnectAttachmentHourly fetches Transit Gateway Connect's
// per-attachment hourly rate — a real, separate SKU from the VPC attachment
// above (confirmed against the real bulk offer file: same $0.05/hr rate in
// us-east-1, but filtered by "operation" == "TransitGatewayConnect", not
// "attachmentType" == "VPC" — attachmentType for this SKU is the real, but
// unhelpfully generic, string "Transit Gateway Connect").
func transitGatewayConnectAttachmentHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "TransitGatewayConnect"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "TransitGateway-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Transit Gateway Connect attachment price not found in %s", region)
	}
	return price, nil
}

// transitGatewayPeeringAttachmentHourly fetches Transit Gateway Peering's
// per-attachment hourly rate — same real, separate SKU shape as Connect
// above (confirmed: $0.05/hr in us-east-1, filtered by "operation" ==
// "TransitGatewayPeering"; this SKU's own "attachmentType" attribute is
// just the bare string "Transit Gateway", which would collide with other
// products if used as the filter instead).
func transitGatewayPeeringAttachmentHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "TransitGatewayPeering"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "TransitGateway-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Transit Gateway Peering attachment price not found in %s", region)
	}
	return price, nil
}

// vpnConnectionHourly fetches a standard Site-to-Site VPN connection's
// hourly rate. AWS doesn't separately bill the Virtual Private Gateway
// itself, only the VPN Connection attached to it — see
// pkg/cost.HourlyRate's "vpn_gateway" case for the confirmed $0.
func vpnConnectionHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "VPN-Usage-Hours:ipsec.1")
	})
	if !ok {
		return 0, fmt.Errorf("VPN connection hourly price not found in %s", region)
	}
	return price, nil
}

// vpnConnectionLargeBandwidthHourly is vpnConnectionHourly's "large"
// tunnel_bandwidth (5 Gbps) counterpart — a real, separate, ~12x pricier SKU
// (usagetype suffix "VPN-large-Usage-Hours:ipsec.1", $0.60/hr in us-east-1
// vs. the standard tier's $0.05/hr), confirmed against the real AmazonVPC
// bulk offer file (attributes.vpnType "VPN Large (5 Gbps)" vs "VPN Standard
// (1.25 Gbps)"). Selected at pkg/cost.HourlyRate's "vpn_connection" case by
// the connection's real declared tunnel_bandwidth/TunnelBandwidth
// (Terraform/CFN)/tunnelBandwidth (Pulumi) — see
// model.Resource.VPNTunnelBandwidth's doc comment.
func vpnConnectionLargeBandwidthHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "VPN-large-Usage-Hours:ipsec.1")
	})
	if !ok {
		return 0, fmt.Errorf("VPN large tunnel bandwidth hourly price not found in %s", region)
	}
	return price, nil
}

// vpcInterfaceEndpointHourly fetches a PrivateLink (Interface) VPC
// endpoint's hourly rate — real bulk data tags this endpointType
// "PrivateLink", not the literal string "Interface" the Terraform/
// CloudFormation/Pulumi schemas use for the same thing (see
// pkg/cost.HourlyRate's "vpc_endpoint" remap for where that translation
// happens).
func vpcInterfaceEndpointHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["endpointType"] == "PrivateLink"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "VpcEndpoint-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("VPC interface endpoint hourly price not found in %s", region)
	}
	return price, nil
}

// vpcGatewayEndpointHourly always returns a real, confirmed $0 — Gateway
// VPC endpoints (the Terraform/CloudFormation default, used for S3/
// DynamoDB) have no billing SKU anywhere in the real AmazonVPC bulk price
// list at all (confirmed by its absence, not assumed): unlike every other
// vpc_endpoint_type, there is no "Gateway" endpointType product family in
// the file whatsoever. No bulk fetch is needed for a value that's the same
// in every region.
func vpcGatewayEndpointHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return 0, nil
}

// vpcGatewayLoadBalancerEndpointHourly fetches a Gateway Load Balancer VPC
// endpoint's hourly rate — a real, separate SKU family
// (endpointType=="Gateway Load Balancer Endpoint") from both Interface/
// PrivateLink and Resource endpoints, confirmed at the same $0.01/hr as
// Interface in us-east-1 but tracked as its own catalog entry since AWS
// prices it independently (no guarantee the two stay equal in every
// region).
func vpcGatewayLoadBalancerEndpointHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["endpointType"] == "Gateway Load Balancer Endpoint"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "VpcEndpoint-GWLBE-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("VPC gateway load balancer endpoint hourly price not found in %s", region)
	}
	return price, nil
}

// vpcResourceEndpointHourly fetches a Resource VPC endpoint's hourly rate
// — a real, separate SKU family (endpointType=="Resource") priced higher
// than Interface/GatewayLoadBalancer endpoints. hasUsageTypeSuffix's exact
// "-<canonical>" boundary already keeps this from cross-matching the
// separate, higher-priced "VpcEndpoint-ODB-Resource-Hours" SKU (Oracle
// Database@AWS's own Resource-endpoint variant), but the explicit
// endpointType filter makes that guarantee self-evident rather than
// incidental.
func vpcResourceEndpointHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["endpointType"] == "Resource"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "VpcEndpoint-Resource-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("VPC resource endpoint hourly price not found in %s", region)
	}
	return price, nil
}

// verifiedAccessHTTPEndpointHourly fetches AWS Verified Access's per-
// Application-hour rate for HTTP endpoints (endpoint_type "load-balancer"/
// "network-interface"). AWS bills this as a two-tier volume rate (a lower
// rate past 148,800 Application-hours/month, an unrealistic threshold for a
// cost estimate); findProduct's cheapest-by-BeginRange tie-break naturally
// picks the entry (begin=0) tier every real deployment actually sees.
func verifiedAccessHTTPEndpointHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "VerifiedAccess-App-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Verified Access HTTP endpoint hourly price not found in %s", region)
	}
	return price, nil
}

// verifiedAccessNonHTTPEndpointHourly fetches AWS Verified Access's flat,
// single-tier per-Application-hour rate for non-HTTP endpoints
// (endpoint_type "cidr", protocol tcp).
func verifiedAccessNonHTTPEndpointHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "VerifiedAccess-non-HTTP-App-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Verified Access non-HTTP endpoint hourly price not found in %s", region)
	}
	return price, nil
}

// vpcLatticeServiceHourly fetches VPC Lattice's flat per-service hourly
// rate. aws_vpclattice_service itself carries no capacity/config attribute
// that changes price — the service_network it's associated with isn't
// separately billed at all (VPC Lattice charges per associated service and
// per resource-in-a-service-network, not per service_network itself).
func vpcLatticeServiceHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "VPCLattice-Service-Hourly")
	})
	if !ok {
		return 0, fmt.Errorf("VPC Lattice service hourly price not found in %s", region)
	}
	return price, nil
}

// route53HostedZoneMonthly fetches the first-25-zones hosted zone rate
// (AWS's per-zone price drops for the 26th zone onward; the first tier is
// what almost every account actually pays).
func route53HostedZoneMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	// Hosted zones are global, not region-scoped (matches the pre-migration
	// GetProducts call, which never filtered by regionCode either) — and,
	// like CloudFront's data-transfer rate, this pricing lives under the
	// synthetic pseudo-region "aws-other" in every real AWS region's bulk
	// index, not under any real region key. Confirmed against the real
	// bulk data this session: us-east-1's and ap-southeast-1's own
	// AmazonRoute53 files have no "HostedZone"/"Health-Check-AWS" products
	// at all.
	f, err := bc.region(ctx, "AmazonRoute53", "aws-other")
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["usagetype"] == "HostedZone"
	})
	price, ok := dimensionAtBeginRange(products, 0)
	if !ok {
		return 0, fmt.Errorf("Route53 hosted zone price not found")
	}
	return price, nil
}

// route53HealthCheckMonthly fetches the standard (AWS-endpoint) health
// check monthly rate beyond AWS's free tier of 50.
func route53HealthCheckMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	// Global, not region-scoped — see route53HostedZoneMonthly's doc
	// comment; same "aws-other" pseudo-region, confirmed the same way.
	f, err := bc.region(ctx, "AmazonRoute53", "aws-other")
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["usagetype"] == "Health-Check-AWS"
	})
	price, ok := maxBeginRangeDimension(products)
	if !ok {
		return 0, fmt.Errorf("Route53 health check price not found")
	}
	return price, nil
}

// route53HealthCheckOptionMonthly fetches the real, separately-billed
// "optional health check feature" surcharge (AWS-endpoint tier, matching
// route53HealthCheckMonthly's own AWS-endpoint assumption above) — AWS
// charges this per distinct optional feature enabled (HTTPS, string
// matching, fast request interval, latency measurement each add their own
// $1.00/mo), not a single flat "any optional feature" charge. See
// pkg/cost.HourlyRate's "route53_health_check" case for how a real
// declared health check's feature count multiplies this.
func route53HealthCheckOptionMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRoute53", "aws-other")
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["usagetype"] == "Health-Check-Option-AWS"
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("Route53 health check option price not found")
	}
	return price, nil
}

// route53NonAWSHealthCheckMonthly and route53NonAWSHealthCheckOptionMonthly
// are the same two charges for a health check of an endpoint outside AWS
// ($0.75 a check, $2.00 an optional feature; global, "aws-other").
func route53NonAWSHealthCheckMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return route53GlobalMonthly(ctx, bc, "Health-Check-Non-AWS")
}

func route53NonAWSHealthCheckOptionMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return route53GlobalMonthly(ctx, bc, "Health-Check-Option-Non-AWS")
}

func route53GlobalMonthly(ctx context.Context, bc *bulkClient, usageType string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRoute53", "aws-other")
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["usagetype"] == usageType
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("Route53 %s price not found", usageType)
	}
	return price, nil
}

// fmsPolicyMonthly fetches AWS Firewall Manager's per-policy-per-Region
// monthly rate — confirmed real and identical ($100.00/mo) across every
// protection type (Security Group, WAF, Network ACL, Network Firewall,
// DNS Firewall, third-party PaloAlto/Fortinet, and Shield alike; Round 7
// sweep, all 13 real SKUs checked), so no `security_service_policy_data.
// type` matching is needed at all — any one real SKU already gives the
// right answer for every policy type. The one real exception AWS
// documents (a Shield Advanced policy is $0 for accounts already
// subscribed to Shield Advanced) can't be resolved here: Shield Advanced
// subscription status isn't a declared Terraform/CloudFormation/Pulumi
// attribute, so a Shield-type policy is deliberately priced at this same
// $100 SKU rather than guessed at $0 — a real, documented, conservative
// default, not a silent inaccuracy.
func fmsPolicyMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSFMS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("Firewall Manager policy price not found in %s", region)
	}
	return price, nil
}

// route53RecoveryControlClusterHourly fetches Route 53 Application Recovery
// Controller's real per-cluster hourly rate — a genuinely flat, global
// charge (confirmed: the real AWSR53AppRecoveryController bulk SKU carries
// no regionCode attribute at all, same "aws-other" pseudo-region as
// route53HealthCheckMonthly above). No safety-rule/routing-control-count
// SKU exists — billing is per-cluster only, matching
// aws_route53recoverycontrolconfig_cluster's own minimal real schema
// (no capacity attribute to size against).
func route53RecoveryControlClusterHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSR53AppRecoveryController", "aws-other")
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["usagetype"] == "Global-Cluster-Hours"
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("Route53 Application Recovery Controller cluster price not found")
	}
	return price, nil
}

// kmsKeyMonthly fetches the per-customer-managed-key monthly rate.
func kmsKeyMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "awskms", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "KMS-Keys")
	})
	if !ok {
		return 0, fmt.Errorf("KMS key price not found in %s", region)
	}
	return price, nil
}

// athenaCapacityReservationPerDPUHourly fetches Athena Capacity
// Reservation's real per-DPU-hour rate — confirmed against the real bulk
// offer file's "ReservedCapacityInDPUHours" usagetype, distinct from
// Athena's per-query on-demand "CodeExecutionInDPUHours" (Spark) SKU.
// Multiplied at HourlyRate time by the real declared target_dpus via the
// generic resourceCount multiplier (same Count-reuse pattern as Redshift's
// number_of_nodes).
func athenaCapacityReservationPerDPUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonAthena", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ReservedCapacityInDPUHours")
	})
	if !ok {
		return 0, fmt.Errorf("Athena capacity reservation DPU-hour price not found in %s", region)
	}
	return price, nil
}

// workMailUserMonthly fetches WorkMail's real per-user monthly rate — the
// "NormalTier" usagetype specifically (its sibling "FreeTier" SKU is a
// promotional 30-day trial rate, not a real ongoing price; same
// real-vs-promotional distinction this codebase already makes elsewhere).
func workMailUserMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonWorkMail", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "WorkMail-NormalTier-UserHrs")
	})
	if !ok {
		return 0, fmt.Errorf("WorkMail user price not found in %s", region)
	}
	return price, nil
}

// shieldSubscriptionMonthly fetches Shield Advanced's flat account-level
// monthly fee — global, not region-scoped (same "aws-other" pseudo-region
// pattern as route53HostedZoneMonthly; confirmed against the real bulk
// data this session: the per-region AWSShield files only carry a
// DataTransfer-Shield-Bytes SKU, "Shield-Monthly-Fee" only exists under the
// empty/"Any" regionCode). Real bulk data shows a tiered
// "$3,000 for First Subscription" / "$0 for additional Subscriptions"
// shape — a real account only ever has one Shield Advanced subscription,
// so the first tier (beginRange 0) is the rate that applies.
func shieldSubscriptionMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSShield", "aws-other")
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["usagetype"] == "Shield-Monthly-Fee"
	})
	price, ok := dimensionAtBeginRange(products, 0)
	if !ok {
		return 0, fmt.Errorf("Shield Advanced subscription price not found")
	}
	return price, nil
}

// secretsManagerSecretMonthly fetches the per-secret monthly rate.
func secretsManagerSecretMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSSecretsManager", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		// AWS is inconsistent about pluralizing this usagetype across
		// regions: most say "...-Secrets", but at least ap-southeast-1
		// says "...-Secret" (singular) for the exact same billable item —
		// matching both forms avoids treating that as "not sold here".
		ut := p.Attributes["usagetype"]
		return hasUsageTypeSuffix(ut, "AWSSecretsManager-Secrets") || hasUsageTypeSuffix(ut, "AWSSecretsManager-Secret")
	})
	if !ok {
		return 0, fmt.Errorf("Secrets Manager secret price not found in %s", region)
	}
	return price, nil
}

// cloudWatchLogIngestionPerGB fetches Logs' data ingestion rate ($/GB),
// used as this catalog's flat "cloudwatch_log_group" base rate (assuming a
// modest ~1GB/month of log volume per group — see fetchMisc).
func cloudWatchLogIngestionPerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudWatch", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Data Payload"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "DataProcessing-Bytes")
	})
	if !ok {
		return 0, fmt.Errorf("CloudWatch Logs ingestion price not found in %s", region)
	}
	return price, nil
}

// cloudWatchMetricMonthly fetches the first-10k-metrics custom metric
// monthly rate (the tier almost every account is in).
func cloudWatchMetricMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudWatch", region)
	if err != nil {
		return 0, err
	}
	// "productFamily"=="Metric" alone is ambiguous — confirmed against the
	// real bulk file for us-east-1: it also matches OpenTelemetry byte
	// ingestion ("CW:OTEL:Bytes", $0.50) and a couple of Container Insights
	// usage types, none of which are the CloudWatch Custom Metrics rate
	// this function wants ($0.30, usagetype "CW:MetricMonitorUsage",
	// groupDescription "CloudWatch Custom Metrics"). This was already
	// ambiguous under GetProducts (same two-condition filter) but happened
	// to resolve consistently there; a bulk file's product order comes from
	// Go map iteration, which has no stable order at all, so the
	// usagetype check below is required for a deterministic, correct
	// result rather than whichever "Metric"-family product Go's map
	// iteration happens to visit first. hasUsageTypeSuffix (not ==) because
	// every region but us-east-1 prefixes it (confirmed against the real
	// ap-southeast-1 bulk file: "APS1-CW:MetricMonitorUsage") — an exact
	// match here silently broke this function in every other region, live-
	// verified this session (ap-southeast-1 went from a correct 0.30/mo
	// pre-migration to "not found" with an exact match).
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Metric" && hasUsageTypeSuffix(a["usagetype"], "CW:MetricMonitorUsage")
	})
	price, ok := dimensionAtBeginRange(products, 0)
	if !ok {
		return 0, fmt.Errorf("CloudWatch custom metric price not found in %s", region)
	}
	return price, nil
}

// mskBrokerInstanceHourlyPrices fetches every real MSK broker type's
// on-demand hourly rate, keyed by instance type (e.g. "kafka.m5.large") —
// unlike EC2/RDS, MSK's bulk products have no "instanceType" attribute at
// all (confirmed against the real AWS Price List Query API service
// attribute list too), so the type has to be parsed out of usagetype
// itself (e.g. "USE1-Kafka.m5.large") instead of read off a dedicated
// field, the way ec2DedicatedHostFamilyHourlyPrices reads "instanceType"
// directly. "RunBroker" (as opposed to "RunVolume" for the separate
// per-GB storage charge, see mskStorageGBMonthly below) is what
// distinguishes a real broker-hour SKU from every other MSK line item that
// also happens to contain the literal "Kafka." substring (e.g.
// "Kafka.Storage.GP2", "Kafka.mcu.general" for MSK Connect).
func mskBrokerInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonMSK", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "RunBroker"
	})

	prices := map[string]float64{}
	for _, p := range products {
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		if _, brokerType, ok := strings.Cut(p.Attributes["usagetype"], "Kafka."); ok && brokerType != "" {
			setPrice(prices, "kafka."+brokerType, price)
			continue
		}
		// MSK Express brokers (group "ExpressBroker") are a real, separate,
		// newer broker family -- confirmed against the real bulk offer file:
		// exactly 2x the equivalent-size standard broker's rate (e.g.
		// express.m7g.large $0.408/hr vs kafka.m7g.large $0.204/hr in
		// us-east-1). Unlike standard brokers, whose usagetype carries the
		// "Kafka." prefix but whose real declared instance_type already
		// includes it too (e.g. "kafka.m5.large"), Express's usagetype
		// prefix is "Express." and its real declared instance_type follows
		// the same self-prefixed convention (confirmed via the product's own
		// computeFamily attribute: "express.m7g.large", not a bare
		// "m7g.large") -- so this key is built the same "prefix.+brokerType"
		// way, just with "express." instead of "kafka.".
		if _, brokerType, ok := strings.Cut(p.Attributes["usagetype"], "Express."); ok && brokerType != "" {
			setPrice(prices, "express."+brokerType, price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no MSK broker instance prices found in %s", region)
	}
	return prices, nil
}

// mskStorageGBMonthly fetches MSK's real per-broker EBS storage rate
// (GP2, the storage class broker_node_group_info.storage_info.
// ebs_storage_info.volume_size actually provisions) — a genuinely
// separate charge from broker compute above, never fetched at all before
// this. MSK also offers a newer "Tiered" storage class this tool doesn't
// model (Terraform's storage_mode attribute, not sized in GB the same
// way), same "priced against the common/default case" posture as this
// file's other not-fully-modeled dimensions.
func mskStorageGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonMSK", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "RunVolume"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Kafka.Storage.GP2")
	})
	if !ok {
		return 0, fmt.Errorf("MSK storage GB-month price not found in %s", region)
	}
	return price, nil
}

// mskStorageThroughputPerMibpsMonthly fetches MSK's provisioned storage
// throughput rate ($/MiBps-month, usagetype "Kafka.Throughput", operation
// "RunVolume" — $0.08/MiBps-mo in us-east-1) — billed per broker on the
// full declared volume_throughput when a broker's EBS provisioned_throughput
// block is enabled (no baseline subtraction; requires kafka.m5.4xlarge or
// larger). Never fetched before this.
func mskStorageThroughputPerMibpsMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonMSK", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "RunVolume"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Kafka.Throughput")
	})
	if !ok {
		return 0, fmt.Errorf("MSK storage throughput price not found in %s", region)
	}
	return price, nil
}

// openSearchInstanceHourlyPrices fetches every real OpenSearch/
// Elasticsearch data-node instance type's on-demand hourly rate, keyed by
// instance type (e.g. "m5.large.search") — confirmed against real bulk
// data: 237 current types under productFamily "Amazon OpenSearch Service
// Instance", each with a direct "instanceType" attribute (no usagetype
// parsing needed, same direct-attribute pattern as Redshift). Prices data
// nodes only — dedicated master nodes (Terraform's dedicated_master_type/
// _count) are a real, separate AWS charge this doesn't model, same
// "priced against the common/default case" posture as MSK's Tiered
// storage class.
func openSearchInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonES", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		// The same productFamily and instanceType also carry each type's
		// Extended Support row (usagetype EnhancedOSExtendedSupport:<type>,
		// see openSearchExtendedSupportHourlyPrices): only the ESInstance
		// rows are the instance rate.
		return a["regionCode"] == region && a["productFamily"] == "Amazon OpenSearch Service Instance" &&
			strings.Contains(a["usagetype"], "ESInstance:")
	})

	prices := map[string]float64{}
	for _, p := range products {
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		if instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no OpenSearch instance prices found in %s", region)
	}
	return prices, nil
}

// openSearchExtendedSupportHourlyPrices fetches the per-instance-hour
// Extended Support surcharge of every OpenSearch/Elasticsearch instance type
// (usagetype EnhancedOSExtendedSupport:<type>, productFamily "Amazon
// OpenSearch Service Instance"), keyed like openSearchInstanceHourlyPrices
// (e.g. "r6g.large.search"). It bills the engine versions whose Extended
// Support "charges are equal to your instance pricing for the extension
// period" (OpenSearch pricing page, read 2026-12-02); in us-east-1 all 237
// rows equal their ESInstance rate. The per-NIH rate (usagetype
// OpenSearchExtendedSupport) is not fetched: AWS doesn't publish the
// normalization factors for OpenSearch, so those versions stay unpriced.
func openSearchExtendedSupportHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonES", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Amazon OpenSearch Service Instance" &&
			strings.Contains(a["usagetype"], "EnhancedOSExtendedSupport:")
	})
	prices := map[string]float64{}
	for _, p := range products {
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		if instanceType == "" {
			continue
		}
		if price, ok := firstPrice([]product{p}); ok {
			setPrice(prices, instanceType, price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no OpenSearch Extended Support prices found in %s", region)
	}
	return prices, nil
}

// openSearchInstanceReservedPrices is openSearchInstanceHourlyPrices'
// 1-year no-upfront Reserved Instance counterpart, keyed identically by
// lowercased instance type (e.g. "m5.large.search"). Feeds
// cost.PriceCatalog.ReservedSavingsHourly for an "opensearch_domain" resource
// (and its master / warm children) against the account's held Reserved
// Instances (es:DescribeReservedInstances). Confirmed against the real
// AmazonES bulk offer file: reserved terms are tagged "1yr"/"3yr" ×
// "standard" × {No Upfront, Partial Upfront, All Upfront}; the No-Upfront
// term is a single recurring "Hrs" dimension, directly comparable to the
// on-demand rate.
func openSearchInstanceReservedPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonES", region)
	if err != nil {
		return nil, err
	}
	products := f.reservedProducts(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Amazon OpenSearch Service Instance" && a["instanceType"] != ""
	}, "1yr", "standard", "No Upfront")

	prices := map[string]float64{}
	for _, p := range products {
		it := strings.ToLower(p.Attributes["instanceType"])
		if it == "" {
			continue
		}
		if price, ok := firstPrice([]product{p}); ok {
			setPrice(prices, it, price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no OpenSearch reserved instance prices found in %s", region)
	}
	return prices, nil
}

// openSearchStorageGBMonthly fetches OpenSearch/Elasticsearch's real
// per-data-node EBS storage rate, keyed by the real ebs_options.volume_type
// enum value (confirmed against the AWS API's own EBSOptions.VolumeType
// documented values: "standard"/"gp2"/"io1"/"gp3" — Terraform's schema
// passes this straight through with no separate enum of its own) — from
// productFamily "Amazon OpenSearch Service Volume" in the same AmazonES
// offer file the instance prices come from. Confirmed real usagetypes:
// "ES:Magnetic-Storage" (standard), "ES:GP2-Storage" (gp2),
// "ES:PIOPS-Storage" (io1), "ES:GP3-Storage" (gp3) — all real, priced
// products in the current bulk offer file. Deliberately does not fetch
// io1's separate per-provisioned-IOPS charge ("ES:PIOPS") or gp3's
// per-provisioned-throughput-above-baseline charge
// ("ES:GP3-Provisioned-ThroughPut") — both real, separate SKUs this
// catalog doesn't model yet, same "priced against the base storage
// dimension only" posture as RDS gp3's own baseline-only IOPS/throughput
// handling before that was added.
func openSearchStorageGBMonthly(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonES", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Amazon OpenSearch Service Volume"
	})

	suffixToVolumeType := map[string]string{
		"ES:Magnetic-Storage": "standard",
		"ES:GP2-Storage":      "gp2",
		"ES:PIOPS-Storage":    "io1",
		"ES:GP3-Storage":      "gp3",
	}
	prices := map[string]float64{}
	for suffix, volumeType := range suffixToVolumeType {
		price, ok := findProduct(products, func(p product) bool {
			return hasUsageTypeSuffix(p.Attributes["usagetype"], suffix)
		})
		if !ok {
			continue
		}
		setPrice(prices, volumeType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no OpenSearch storage prices found in %s", region)
	}
	return prices, nil
}

// docdbStorageTypeBenchmark is the storageType every DocumentDB instance
// fetch below is filtered against. Confirmed against the real AmazonDocDB
// bulk offer file: every real instance class carries two separate
// storageType variants ("Standard" vs "I/O-Optimized" — the same
// General-Purpose/IO-Optimized choice aws_docdb_cluster's own storage_type
// attribute controls, "standard" vs "iopt1"), each priced differently (e.g.
// db.r5.large: $0.277/hr Standard vs $0.3047/hr I/O-Optimized in us-east-1).
// "Standard" is Terraform's own real schema default for storage_type, so
// it's the one basis this catalog prices against — same "one fixed,
// documented basis" posture as rdsMultiAZBenchmarkEngine/"Single-AZ" for
// RDS. A cluster explicitly opting into iopt1 storage isn't cross-referenced
// from its instances (docdb_cluster_instance has no visibility into its
// owning cluster's storage_type), so this is a known, defensible
// simplification, not a silent guess.
const docdbStorageTypeBenchmark = "Standard"

// docdbInstanceClassesInRegion discovers every current-generation
// DocumentDB instance class actually sold in region, same "ask AWS what it
// actually sells" approach as rdsInstanceClassesInRegion/
// discoveredEC2InstanceTypes.
func docdbInstanceClassesInRegion(ctx context.Context, bc *bulkClient, region string) ([]string, error) {
	f, err := bc.region(ctx, "AmazonDocDB", region)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var classes []string
	for _, p := range f.Products {
		a := p.Attributes
		if a["regionCode"] != region || a["storageType"] != docdbStorageTypeBenchmark || a["currentGeneration"] != "Yes" {
			continue
		}
		class := a["instanceType"]
		if class == "" || seen[class] {
			continue
		}
		seen[class] = true
		classes = append(classes, class)
	}
	return classes, nil
}

// documentDBInstancePrice fetches instanceClass's real on-demand hourly rate
// at the docdbStorageTypeBenchmark storage basis.
func documentDBInstancePrice(ctx context.Context, bc *bulkClient, region, instanceClass string) (float64, error) {
	f, err := bc.region(ctx, "AmazonDocDB", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] == instanceClass && a["storageType"] == docdbStorageTypeBenchmark
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("DocumentDB instance hourly price not found for %s in %s", instanceClass, region)
	}
	return price, nil
}

// documentDBInstanceIOOptimizedPrices fetches every real current-generation
// DocumentDB instance class's on-demand hourly rate at the "I/O-Optimized"
// storage basis, keyed by instance class — the real, separate rate a
// docdb_cluster_instance whose owning cluster declared storage_type ==
// "iopt1" actually bills at, instead of docdbStorageTypeBenchmark's
// "Standard" rate every instance was priced at before round 17's
// ClusterStorageType cross-reference (see model.Resource.ClusterStorageType's
// doc comment for the confirmed real $0.277 vs $0.3047/hr db.r5.large
// spread in us-east-1).
func documentDBInstanceIOOptimizedPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonDocDB", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["storageType"] == "I/O-Optimized" && a["currentGeneration"] == "Yes"
	})
	prices := map[string]float64{}
	for _, p := range products {
		instanceClass := p.Attributes["instanceType"]
		if instanceClass == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceClass, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no DocumentDB I/O-Optimized instance prices found in %s", region)
	}
	return prices, nil
}

// docdbBackupStoragePricePerGBMonth fetches DocumentDB's real "beyond free
// allocation" backup storage rate (usagetype "BackupUsage", confirmed
// against the real bulk offer file: $0.021/GB-month in us-east-1) — a
// genuinely separate SKU/rate from RDS's own equivalent
// (rdsBackupStoragePricePerGBMonth), not a reuse of it.
func docdbBackupStoragePricePerGBMonth(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonDocDB", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "BackupUsage")
	})
	if !ok {
		return 0, fmt.Errorf("DocumentDB backup storage price not found in %s", region)
	}
	return price, nil
}

// neptuneVolumeTypeBenchmark is the volumeType every Neptune instance fetch
// below is filtered against. Confirmed against the real AmazonNeptune bulk
// offer file: every real instance class carries two separate volumeType
// variants ("Standard" vs "I/O Optimized" — note the space, not a hyphen,
// and note the attribute name itself: Neptune uses "volumeType", NOT
// DocumentDB's "storageType" (docdbStorageTypeBenchmark above) — a
// different attribute name for the same real Standard/IO-Optimized choice
// aws_neptune_cluster's own storage_type attribute controls ("standard" vs
// "iopt1", confirmed against the real Terraform provider docs). "Standard"
// is Terraform's own real schema default for storage_type, so it's the one
// basis this catalog prices against — same "one fixed, documented basis"
// posture as docdbStorageTypeBenchmark/rdsMultiAZBenchmarkEngine. A cluster
// explicitly opting into iopt1 storage isn't cross-referenced from its
// instances (same known simplification DocDB accepts).
const neptuneVolumeTypeBenchmark = "Standard"

// neptuneInstanceClassesInRegion discovers every current-generation Neptune
// instance class actually sold in region, same "ask AWS what it actually
// sells" approach as docdbInstanceClassesInRegion/rdsInstanceClassesInRegion.
func neptuneInstanceClassesInRegion(ctx context.Context, bc *bulkClient, region string) ([]string, error) {
	f, err := bc.region(ctx, "AmazonNeptune", region)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var classes []string
	for _, p := range f.Products {
		a := p.Attributes
		if a["regionCode"] != region || a["volumeType"] != neptuneVolumeTypeBenchmark || a["currentGeneration"] != "Yes" {
			continue
		}
		class := a["instanceType"]
		if class == "" || seen[class] {
			continue
		}
		seen[class] = true
		classes = append(classes, class)
	}
	return classes, nil
}

// neptuneInstancePrice fetches instanceClass's real on-demand hourly rate
// at the neptuneVolumeTypeBenchmark storage basis — replaces this catalog's
// older single flat db.r5.large-only figure (previously priced every real
// instance_class at that one representative rate regardless of what was
// actually declared, the same bug documentDBInstancePrice fixed for DocDB).
func neptuneInstancePrice(ctx context.Context, bc *bulkClient, region, instanceClass string) (float64, error) {
	f, err := bc.region(ctx, "AmazonNeptune", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] == instanceClass && a["volumeType"] == neptuneVolumeTypeBenchmark
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("Neptune instance hourly price not found for %s in %s", instanceClass, region)
	}
	return price, nil
}

// neptuneInstanceIOOptimizedPrices fetches every real current-generation
// Neptune instance class's on-demand hourly rate at the "I/O Optimized"
// (note the space, not a hyphen — see neptuneVolumeTypeBenchmark's doc
// comment) volume basis, keyed by instance class — the real, separate rate
// a neptune_cluster_instance whose owning cluster declared storage_type ==
// "iopt1" actually bills at, instead of neptuneVolumeTypeBenchmark's
// "Standard" rate every instance was priced at before round 17's
// ClusterStorageType cross-reference.
func neptuneInstanceIOOptimizedPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonNeptune", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["volumeType"] == "I/O Optimized" && a["currentGeneration"] == "Yes"
	})
	prices := map[string]float64{}
	for _, p := range products {
		instanceClass := p.Attributes["instanceType"]
		if instanceClass == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceClass, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Neptune I/O Optimized instance prices found in %s", region)
	}
	return prices, nil
}

// Global Accelerator's flat per-accelerator hourly fee has no fetcher: it
// genuinely isn't exposed anywhere in AWSGlobalAccelerator's Price List API
// data (confirmed against the real bulk offer file for us-east-1 — every
// product in it is a region-pair data-transfer dimension, no flat
// capacity/hourly line item at all, despite AWS's own pricing page
// documenting a real $0.025/hr fee). The aws_globalaccelerator_accelerator
// resource type stays mapped (so it's still visible/counted rather than
// silently dropped) — "global_accelerator" is seeded directly into each
// region's unavailable_resource_types (see markResourceUnavailable) so it
// renders "Not available" rather than a misleading $0.00, until AWS exposes
// this fee through GetProducts, if ever.

// networkFirewallEndpointHourly fetches the flat per-firewall-endpoint
// hourly fee (the GB-processed fee is billed separately and isn't priced by
// this fetcher — same "flat capacity charge only" scope as
// transitGatewayVPCAttachmentHourly/natGatewayPrices above). usagetype
// suffix confirmed against a real attribute dump ("<region-prefix->Endpoint-Hour",
// e.g. "AFS1-Endpoint-Hour" — this catalog's first attempt guessed
// "Firewall-Hours", which doesn't exist).
func networkFirewallEndpointHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSNetworkFirewall", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		// Exactly "<REGION>-Endpoint-Hour": a suffix match also took the
		// IgwFirewall/Secondary/Advanced-Inspection endpoint rows.
		return matchesUsageTypeExact(p.Attributes["usagetype"], "Endpoint-Hour")
	})
	if !ok {
		return 0, fmt.Errorf("Network Firewall endpoint hourly price not found in %s", region)
	}
	return price, nil
}

// wafWebACLMonthly fetches the flat per-Web-ACL monthly fee (per-rule and
// per-request fees are billed separately and aren't priced by this
// fetcher). Matches "WebACLV2" (WAFv2 — what aws_wafv2_web_acl/
// AWS::WAFv2::WebACL/aws:wafv2/webAcl:WebAcl actually create), not the
// older "WebACL" (WAF Classic) — both price identically ($5.00/mo in every
// region sampled), but WebACLV2 is the technically correct SKU for the
// resource this catalog prices. matchesUsageTypeExact requires the whole
// part before the single region-code hyphen to match, correctly rejecting
// the real, differently-priced "ShieldProtected-WebACLV2" variant (Shield
// Advanced-protected resources) a plain suffix match would also catch.
func wafWebACLMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "awswaf", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return matchesUsageTypeExact(p.Attributes["usagetype"], "WebACLV2")
	})
	if !ok {
		return 0, fmt.Errorf("WAF Web ACL monthly price not found in %s", region)
	}
	return price, nil
}

// wafWebACLRuleMonthly fetches WAFv2's real, separate per-rule monthly fee
// (usagetype "RuleV2", confirmed against the real bulk offer file:
// "$1.00 per rule created (prorated hourly)", genuinely additive on top of
// wafWebACLMonthly's flat per-Web-ACL fee, not folded into it) — matched
// the same exact-prefix way as WebACLV2 above, correctly rejecting the
// real, distinctly-priced "ShieldProtected-RuleV2" variant.
func wafWebACLRuleMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "awswaf", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return matchesUsageTypeExact(p.Attributes["usagetype"], "RuleV2")
	})
	if !ok {
		return 0, fmt.Errorf("WAF per-rule monthly price not found in %s", region)
	}
	return price, nil
}

// fsxWindowsPerGBMonthly fetches FSx for Windows File Server's SSD,
// Single-AZ per-GB monthly storage rate — combined with a real declared
// storage_capacity when available (see pkg/cost.HourlyRate's
// "fsx_windows_file_system" case), or the same
// fetched-real-per-GB-rate-times-an-assumed-capacity pattern as
// s3_bucket/efs_file_system otherwise (see fetchFallbackResourceHourly).
// The real bulk offer file's deployment attribute is "deploymentOption"
// (confirmed against a real AmazonFSx offer file download — "deploymentType"
// doesn't exist on any product in this service, which silently zeroed out
// every product.products() match and made this rate permanently
// unavailable until this fix). FSx for Lustre/ONTAP/OpenZFS are
// deliberately left unmapped rather than reusing this Windows rate — their
// pricing models differ enough (Lustre's scratch-vs-persistent tiers,
// ONTAP/OpenZFS throughput-capacity fees) that a shared number would be a
// real guess, not a same-order-of-magnitude stand-in.
func fsxWindowsPerGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "Windows" && a["storageType"] == "SSD" && a["deploymentOption"] == "Single-AZ"
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("FSx Windows storage price not found in %s", region)
	}
	return price, nil
}

// fsxWindowsMultiAZPerGBMonthly is fsxWindowsPerGBMonthly's real, separate
// Multi-AZ SSD rate — confirmed against the real bulk offer file
// (deploymentOption "Multi-AZ", usagetype suffix "Storage.MultiAZ:SSD"):
// $0.23/GB-mo vs Single-AZ's $0.13/GB-mo in us-east-1. A real
// aws_fsx_windows_file_system declared with deployment_type = "MULTI_AZ_1"
// silently priced at the cheaper Single-AZ rate before this fetcher existed.
func fsxWindowsMultiAZPerGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "Windows" && a["storageType"] == "SSD" && a["deploymentOption"] == "Multi-AZ"
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("FSx Windows Multi-AZ storage price not found in %s", region)
	}
	return price, nil
}

// lightsailGeneralPurposeGBToTier maps a Lightsail "General Purpose" Linux
// bundle's memory size (as it appears in the Price List API's "operation"
// attribute, e.g. "Bundle:0.5GB") to the short tier name Terraform's
// bundle_id starts with ("nano_2_0", "nano_3_0", ... all collapse to
// "nano") — confirmed against the real bulk offer file: AWS prices a given
// memory tier identically across bundle_id generations (no separate
// "_2_0"/"_3_0" price point), so this catalog does the same, matching
// lightsailBaseBundleName's generation-suffix stripping in pkg/cost.
var lightsailGeneralPurposeGBToTier = map[string]string{
	"0.5GB": "nano",
	"1GB":   "micro",
	"2GB":   "small",
	"4GB":   "medium",
	"8GB":   "large",
	"16GB":  "xlarge",
	"32GB":  "2xlarge",
}

// lightsailBundleMonthlyPrices fetches every "General Purpose" Linux
// Lightsail bundle's flat monthly price for region (the raw Price List
// entry is an "Hrs"-unit rate, e.g. 0.00672 for nano — this multiplies by
// cost.HoursPerMonth to get the real ~$4.90/mo flat fee; a prior version of
// this fetcher stored the raw hourly figure directly under a map pkg/cost's
// "lightsail_instance" case then divides by HoursPerMonth *again* via
// monthlyToHourly, silently underpricing every Lightsail instance by
// ~730x — caught via an end-to-end CLI run showing a nano instance at
// $0.01/mo instead of the real ~$4.90/mo), keyed by tier name
// ("nano", "micro", ... — see lightsailGeneralPurposeGBToTier). Confirmed
// against the real bulk offer file: bundles are disambiguated by the
// "operation" attribute, not usagetype directly — "Bundle:<size>GB" for
// General Purpose (what this fetcher wants), vs "ComputeOptBundle:<size>GB"
// / "MemoryOptimizedBundle:<size>GB" (different bundle families, deliberately
// left unmapped — Terraform's bundle_id naming for those isn't confirmed)
// and "Bundle:<size>GB_IPv6" (a separate, differently-priced SKU for the
// dual-stack variant, which this catalog also doesn't attempt to
// distinguish by bundle_id, so it's excluded here rather than risk
// silently picking the wrong one). This catalog's first attempt assumed
// usagetype directly embedded the Terraform bundle_id string
// ("BundleUsage:nano_2_0") — it doesn't; usagetype embeds only the memory
// size ("BundleUsage:0.5GB"), which is why the very first run came back
// with an empty lightsail_bundle_monthly map in every region.
func lightsailBundleMonthlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	return lightsailGeneralPurposeBundleMonthlyPrices(ctx, bc, region, "Linux")
}

// lightsailWindowsBundleMonthlyPrices is lightsailBundleMonthlyPrices'
// Windows counterpart — aws_lightsail_instance's blueprint_id (not
// bundle_id) determines Linux vs Windows (see parser.lightsailBlueprintOS's
// doc comment), and the real bulk offer file prices them as two entirely
// separate SKU families at the same memory size, not a shared rate: a
// 0.5GB bundle is $0.0067/hr on Linux vs $0.0128/hr on Windows in
// us-east-1 (~90% pricier), confirmed across every size this catalog has a
// tier name for. Reuses lightsailGeneralPurposeGBToTier as-is: Windows
// bundles exist at the identical GB sizes as Linux (0.5GB..32GB share
// tier names; the same larger, tier-name-less sizes are excluded for both).
func lightsailWindowsBundleMonthlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	return lightsailGeneralPurposeBundleMonthlyPrices(ctx, bc, region, "Windows")
}

func lightsailGeneralPurposeBundleMonthlyPrices(ctx context.Context, bc *bulkClient, region, operatingSystem string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonLightsail", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operatingSystem"] == operatingSystem
	})

	prices := map[string]float64{}
	for _, p := range products {
		operation := p.Attributes["operation"]
		gbPart, ok := strings.CutPrefix(operation, "Bundle:")
		if !ok || strings.Contains(gbPart, "_") {
			continue // not a plain General Purpose bundle, or the _IPv6 variant
		}
		tier, ok := lightsailGeneralPurposeGBToTier[gbPart]
		if !ok {
			continue // a larger tier this catalog doesn't have a short name for
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		prices[tier] = price * cost.HoursPerMonth
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Lightsail %s bundle prices found in %s", operatingSystem, region)
	}
	return prices, nil
}

// directoryServiceHourlyPrices fetches every real AWS Managed Microsoft
// AD/Simple AD/AD Connector type+size/edition combination's on-demand
// hourly rate for region, keyed by model.DirectoryServiceKey — replaces
// this catalog's older single "Microsoft AD"/"Standard" benchmark figure,
// which didn't even match aws_directory_service_directory's own real
// Terraform default (type defaults to "SimpleAD", not "MicrosoftAD").
// Confirmed against the real AWSDirectoryService bulk offer file: rates
// range from $0.05/hr (Simple AD Small) to $0.325/hr (Microsoft AD
// Hybrid) in us-east-1, a 6.5x spread. "Shared Microsoft AD" entries (a
// different resource, aws_directory_service_shared_directory, not modeled
// by this catalog) are deliberately excluded. AD Connector has no distinct
// "Small" SKU of its own in the bulk file — AWS bills it at the same
// combined "Simple AD or AD Connector" Small rate Simple AD Small also
// uses, so that entry is folded into the "adconnector|small" key
// explicitly (confirmed identical to Simple AD Small's own rate in both
// us-east-1 and eu-west-1). Microsoft AD's real edition value (Standard/
// Enterprise/Hybrid) is confusingly carried in the bulk file's
// "directorySize" attribute, not a separate "directoryEdition" one —
// confirmed directly against the raw offer file, not assumed.
func directoryServiceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSDirectoryService", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	for _, p := range products {
		a := p.Attributes
		dsType := a["directoryType"]
		size := a["directorySize"]
		if dsType == "" || size == "" || strings.HasPrefix(dsType, "Shared ") {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		switch dsType {
		case "Microsoft AD":
			setPrice(prices, model.DirectoryServiceKey(dsType, "", size), price)
		case "Simple AD or AD Connector":
			setPrice(prices, model.DirectoryServiceKey("AD Connector", size, ""), price)
		case "Simple AD", "AD Connector":
			setPrice(prices, model.DirectoryServiceKey(dsType, size, ""), price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Directory Service prices found in %s", region)
	}
	return prices, nil
}

// quickSightUserRoleMonthlyPrices fetches Amazon QuickSight's real flat
// per-user monthly subscription rate for region, keyed by the normalized
// (uppercased) user_role this catalog understands. Round 25: confirmed
// against the real AmazonQuickSight bulk offer file — only three of the
// real Terraform user_role enum values (READER, READER_PRO, AUTHOR_PRO)
// have a genuine flat "Enterprise Edition <Role> Subscription" SKU at all;
// AUTHOR/ADMIN/ADMIN_PRO/RESTRICTED_AUTHOR/RESTRICTED_READER have none
// (AWS's own bulk catalog doesn't publish one, matching its public pricing
// page, which lists those under negotiated/capacity pricing instead), so
// they're simply absent from the returned map rather than guessed at.
// hasUsageTypeSuffix's exact-tail-match semantics are what make this safe:
// "Reader-Pro-Enterprise-Month" matches only the real paid SKU
// (USE1-Reader-Pro-Enterprise-Month), not its "-Q" (Amazon Q add-on) or
// "-Free-Trial" siblings, which share the same "group" attribute value but
// have a longer usagetype tail.
func quickSightUserRoleMonthlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonQuickSight", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	roleSuffixes := map[string]string{
		"READER":     "Reader-Enterprise-Month",
		"READER_PRO": "Reader-Pro-Enterprise-Month",
		"AUTHOR_PRO": "Author-Pro-Enterprise-Month",
	}
	prices := map[string]float64{}
	for role, suffix := range roleSuffixes {
		for _, p := range products {
			if !hasUsageTypeSuffix(p.Attributes["usagetype"], suffix) {
				continue
			}
			price, ok := firstPrice([]product{p})
			if !ok {
				continue
			}
			setPrice(prices, role, price)
			break
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no QuickSight user subscription prices found in %s", region)
	}
	return prices, nil
}

// daxNodeHourlyPrices fetches every DAX node type's on-demand hourly price
// for region, keyed by the bulk file's own "instanceType" attribute value
// (e.g. "r4.large" — no "dax." prefix, unlike aws_dax_cluster's real
// node_type) — unlike directoryServiceHourly's single-benchmark approach,
// DAX node types range far too widely in price (t3.small to r5.24xlarge)
// for one shared number to be a reasonable stand-in, same reasoning as
// Lightsail's bundle-keyed pricing. DAX products carry a proper
// "instanceType" attribute (unlike Lightsail, which needed usagetype
// string-parsing), so this fetches every product for the region in one
// call and groups by that attribute directly. Confirmed against the real
// bulk offer file: exactly one clean "NodeUsage" SKU per instance type, no
// duplicate/ambiguous products to disambiguate — but the "dax." prefix
// this catalog's HourlyRate lookup must strip from the real Terraform/
// CloudFormation/Pulumi node_type before matching this map's keys was
// missed until round 18, so every real dax_cluster was silently unpriced
// (see pkg/cost/prices.go's "dax_cluster" case).
func daxNodeHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonDAX", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	for _, p := range products {
		instanceType := p.Attributes["instanceType"]
		if instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no DAX node prices found in %s", region)
	}
	return prices, nil
}

// mqBrokerHourlyPrices fetches every Amazon MQ broker instance type's
// on-demand hourly price for region, keyed by
// model.MQBrokerKey(engine, multiAZ) -> instanceType -> price — replaces
// this catalog's older "whichever matching product for a given instance
// type is seen first wins" grouping, which silently mixed up to 4 real,
// separately-priced engine/deployment-mode combinations into one arbitrary
// number. Confirmed against the real AmazonMQ bulk offer file: for
// mq.m5.large in us-east-1, ActiveMQ Single-AZ and RabbitMQ Single-AZ share
// the same $0.288/hr rate; ActiveMQ Multi-AZ (an active/standby pair) is
// $0.576/hr — 2x; RabbitMQ Multi-AZ (a real 3-node cluster) is $0.864/hr —
// 3x. The bulk file's real "instanceType" attribute has no "mq." prefix
// (e.g. "m5.large", not "mq.m5.large") — Terraform's host_instance_type
// does carry the prefix, stripped at lookup time in pkg/cost/prices.go's
// "mq_broker" case, same as before this fix.
//
// Round 39: the AmazonMQ bulk file also carries, under the same
// brokerEngine/deploymentOption/instanceType/usagetype as the real
// active-standby product, a separate "Cross-region data replication for
// ActiveMQ broker" add-on product (attribute cross-regionDataReplication
// == "Yes", operation "ActiveMQ-CRDR", a flat $0.10/hr for every ActiveMQ
// Multi-AZ m5 size). Because f.products iterates a Go map, whichever of the
// two the range visited last silently overwrote the broker rate with
// $0.10 — a random ~5-50x undercharge that shifted from regen to regen.
// Skip the CRDR add-on so only the real broker-hour product lands here.
func mqBrokerHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonMQ", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]map[string]float64{}
	for _, p := range products {
		a := p.Attributes
		instanceType := a["instanceType"]
		engine := a["brokerEngine"]
		deployment := a["deploymentOption"]
		if instanceType == "" || engine == "" || deployment == "" {
			continue
		}
		// The CRDR add-on shares every identifying attribute with the real
		// active-standby broker product except this one — it is a separate
		// line item ($0.10/hr), not the broker hour.
		if strings.EqualFold(a["cross-regionDataReplication"], "Yes") {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		key := model.MQBrokerKey(engine, deployment == "Multi-AZ")
		if prices[key] == nil {
			prices[key] = map[string]float64{}
		}
		setPrice(prices[key], instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Amazon MQ broker prices found in %s", region)
	}
	return prices, nil
}

// backupVaultResourceTypeKey maps AWS Backup's real bulk-file
// "backup_service" attribute value to this catalog's normalized map key
// (lowercase, spaces/slashes stripped to underscores) — the 13 real
// values confirmed present under vaulttype="BackupVault" (the plain
// aws_backup_vault kind, not the newer "LAGVault"/Logically Air-Gapped
// Vault) with operation="Storage" and no storagetier attribute (which would
// otherwise mean a secondary, lower-cost storage class variant, not the
// base rate) in the real AWSBackup bulk offer file. Resource types billed
// through their own native snapshot pricing instead of a separate AWS
// Backup per-GB fee (confirmed absent from this list entirely: EBS, RDS,
// Aurora (non-DSQL), Redshift, FSx, Neptune, DocumentDB) are intentionally
// not mapped here — there is no AWS Backup-specific rate for them to fetch.
//
// "VMware" is VMware through the Backup gateway (us-east-1 Warm $0.05). The
// upper-case VMWARE_VM, MSSQL_DATABASE, ORACLEDB_DATABASE, NAS_FILESYSTEM
// and SERVER_FILESYSTEM values are a separate product, AWS Backup for
// on-premises and self-managed workloads (the backup appliance), with
// rates of their own (us-east-1 Warm $0.12, Cold $0.035; eu-south-2 and
// il-central-1 Warm $0.132, Cold $0.0385; checked 2026-12-23). That
// product's other line items aren't vault storage: see
// backupApplianceFees.
func backupVaultResourceTypeKey(backupService string) string {
	switch backupService {
	case "VMWARE_VM":
		return "vmware_vm"
	case "MSSQL_DATABASE":
		return "mssql_database"
	case "ORACLEDB_DATABASE":
		return "oracledb_database"
	case "NAS_FILESYSTEM":
		return "nas_filesystem"
	case "SERVER_FILESYSTEM":
		return "server_filesystem"
	case "Aurora DSQL":
		return "aurora_dsql"
	case "DDB":
		return "dynamodb"
	case "EFS":
		return "efs"
	case "EKS":
		return "eks"
	case "S3":
		return "s3"
	case "SAP HANA":
		return "sap_hana"
	case "Timestream":
		return "timestream"
	case "VMware":
		return "vmware"
	default:
		return ""
	}
}

// backupVaultWarmStorageGBMonthlyPrices and
// backupVaultColdStorageGBMonthlyPrices fetch AWS Backup's real per-GB-month
// storage rates for each of the 13 real protected-resource-types confirmed
// above, keyed by backupVaultResourceTypeKey's normalized form. Round 19's
// replacement for the old flat backupVaultPerGBMonthly, which filtered for
// a "BackupUsage" usagetype suffix that no longer exists anywhere in the
// real bulk offer file at all (AWS restructured Backup pricing to be
// per-resource-type and per-tier — Warm storage alone spans a confirmed 10x
// range, $0.01/GB for EKS to $0.10/GB for DynamoDB/Timestream/Aurora DSQL —
// so a single flat number was never going to be defensible again even once
// re-pointed at a real SKU). See model.Resource.BackupVaultProtectedResourceType's
// doc comment for how a resource selects one of these keys.
func backupVaultWarmStorageGBMonthlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	return backupVaultStorageGBMonthlyPrices(ctx, bc, region, "Warm")
}

func backupVaultColdStorageGBMonthlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	return backupVaultStorageGBMonthlyPrices(ctx, bc, region, "Cold")
}

func backupVaultStorageGBMonthlyPrices(ctx context.Context, bc *bulkClient, region, storageTier string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSBackup", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region &&
			a["vaulttype"] == "BackupVault" &&
			a["operation"] == "Storage" &&
			a["storagetier"] == "" &&
			a["storagetype"] == storageTier &&
			// The standard rows, not "WarmStorage-Optimized-ByteHrs-*"
			// (a separate, pricier SKU the map key used to get at random).
			!strings.Contains(a["usagetype"], "Optimized")
	})
	prices := map[string]float64{}
	for _, p := range products {
		key := backupVaultResourceTypeKey(p.Attributes["backup_service"])
		if key == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, key, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no AWS Backup %s storage prices found in %s", storageTier, region)
	}
	return prices, nil
}

// backupApplianceFeeRates are the backup appliance's fees other than vault
// storage (see backupApplianceFees).
type backupApplianceFeeRates struct {
	NodeMonthly                  float64
	SnapshotFee                  map[string]float64
	LogBackupRecoveryPointHourly map[string]float64
	CopyToAppliancePerGB         map[string]float64
}

// backupApplianceFees fetches the backup appliance product's (AWS Backup
// for on-premises and self-managed workloads) fees other than vault
// storage, from the bulk rows: the per-node monthly appliance management
// fee (usagetype "<prefix>-BackupAppliance-Node-Month", no backup_service;
// aws.amazon.com/backup/pricing: "a monthly appliance management fee for
// each node in your backup appliance"), the fixed fee per local snapshot
// ("Snapshot-Creation-FixedFee-<TYPE>", per Count), the local log-backup
// fee per recovery-point-hour ("LogBackup-Creation-Hours-<TYPE>",
// MSSQL_DATABASE and ORACLEDB_DATABASE only) and the per-GB copy from a
// vault back to the appliance ("BackupApplianceCopy-<TYPE>", operation
// DataTransfer; the pricing page's Example 6: "copy it from the vault back
// to the appliance ... 200 x $0.02", incremental; copying to a vault is
// free), the per-type ones keyed by backupVaultResourceTypeKey. Checked
// 2026-12-23: us-east-1 $15 / $0.10 / $0.01 / $0.02, eu-south-2 and
// il-central-1 $16.50 / $0.11 / $0.011 / $0.022.
func backupApplianceFees(ctx context.Context, bc *bulkClient, region string) (backupApplianceFeeRates, error) {
	rates := backupApplianceFeeRates{
		SnapshotFee:                  map[string]float64{},
		LogBackupRecoveryPointHourly: map[string]float64{},
		CopyToAppliancePerGB:         map[string]float64{},
	}
	f, err := bc.region(ctx, "AWSBackup", region)
	if err != nil {
		return rates, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && (a["operation"] == "LocalBackup" || a["operation"] == "DataTransfer")
	})
	for _, p := range products {
		price, ok := firstPrice([]product{p})
		if !ok || price <= 0 {
			continue
		}
		usagetype := p.Attributes["usagetype"]
		service := p.Attributes["backup_service"]
		key := backupVaultResourceTypeKey(service)
		switch op := p.Attributes["operation"]; {
		case op == "LocalBackup" && hasUsageTypeSuffix(usagetype, "BackupAppliance-Node-Month"):
			rates.NodeMonthly = price
		case key == "":
			continue
		case op == "LocalBackup" && hasUsageTypeSuffix(usagetype, "Snapshot-Creation-FixedFee-"+service):
			setPrice(rates.SnapshotFee, key, price)
		case op == "LocalBackup" && hasUsageTypeSuffix(usagetype, "LogBackup-Creation-Hours-"+service):
			setPrice(rates.LogBackupRecoveryPointHourly, key, price)
		case op == "DataTransfer" && hasUsageTypeSuffix(usagetype, "BackupApplianceCopy-"+service):
			setPrice(rates.CopyToAppliancePerGB, key, price)
		}
	}
	if rates.NodeMonthly == 0 && len(rates.SnapshotFee) == 0 && len(rates.LogBackupRecoveryPointHourly) == 0 && len(rates.CopyToAppliancePerGB) == 0 {
		return rates, fmt.Errorf("no AWS Backup appliance fees found in %s", region)
	}
	return rates, nil
}

// cloudHSMHourly fetches CloudHSM's flat per-HSM hourly rate (CloudHSMv2).
// Confirmed against the real bulk offer file: the service code is
// "CloudHSM"; operation "Hourly" (as opposed to "upfront", a reserved-
// capacity purchase option); the hsm1.medium usagetype ends in
// "CloudHSMv2Usage" and the hsm2m.medium one in "CloudHSMv2Usage-hsm2m.m"
// (as opposed to the legacy "CloudHSMUsage" v1 generation or the
// "CloudHSMTrialUsage" free-trial SKU). aws_cloudhsm_v2_hsm carries no HSM
// type of its own (the cluster's hsm_type picks it), so one rate has to
// stand for both: checked 2026-12-23 across all 32 regions with a CloudHSM
// offer file, every region selling both types bills them the same (us-east-1
// 1.60/1.60, il-central-1 2.51/2.51), and six sell only hsm2m.medium
// (ap-southeast-5 1.67, ap-southeast-6 2.09, ap-southeast-7 1.67, ca-west-1
// 2.0, eu-south-2 1.47, mx-central-1 1.68). Before this, those six regions
// had no CloudHSM rate at all. A region whose two rates ever differ is an
// error rather than a pick, since the HSM's real type isn't known here.
func cloudHSMHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "CloudHSM", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "Hourly"
	})
	hsm1, okHSM1 := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CloudHSMv2Usage")
	})
	hsm2m, okHSM2m := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CloudHSMv2Usage-hsm2m.m")
	})
	switch {
	case okHSM1 && okHSM2m:
		if hsm1 != hsm2m {
			return 0, fmt.Errorf("CloudHSM hsm1.medium (%v/hr) and hsm2m.medium (%v/hr) rates differ in %s", hsm1, hsm2m, region)
		}
		return hsm1, nil
	case okHSM1:
		return hsm1, nil
	case okHSM2m:
		return hsm2m, nil
	}
	return 0, fmt.Errorf("CloudHSM hourly price not found in %s", region)
}

// route53ResolverEndpointHourly fetches the flat per-IP-address hourly rate
// for a Resolver endpoint (an endpoint always has at least 2 IP addresses
// across 2 AZs at minimum, but this fetcher returns the single per-IP rate
// — HourlyRate applies it as a flat per-endpoint charge, undercounting a
// multi-IP endpoint, same simplification as this catalog's other
// single-unit flat rates). Confirmed against a real attribute dump: there
// is no separate "Route53Resolver" service code (this catalog's first
// attempt guessed one that doesn't exist, matching nothing in every
// region) — Resolver endpoints are billed under the same "AmazonRoute53"
// service code as hosted zones/health checks, with a usagetype ending in
// "ResolverNetworkInterface".
func route53ResolverEndpointHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRoute53", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ResolverNetworkInterface")
	})
	if !ok {
		return 0, fmt.Errorf("Route53 Resolver endpoint price not found in %s", region)
	}
	return price, nil
}

// transferServerHourly fetches AWS Transfer Family's flat per-server hourly
// fee — confirmed against the real bulk offer file that SFTP, FTPS, FTP,
// and AS2 all share the same "ProtocolHours" rate (this catalog doesn't
// distinguish which protocol(s) a server enables); a separate, pricier
// "WebAppHours" rate exists for the HTTPS/web-app endpoint type but isn't
// fetched here (aws_transfer_server's overwhelmingly common case is an
// SFTP/FTP-family endpoint).
func transferServerHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSTransfer", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ProtocolHours")
	})
	if !ok {
		return 0, fmt.Errorf("Transfer Family server hourly price not found in %s", region)
	}
	return price, nil
}

// ecrPerGBMonthly fetches Amazon ECR's standard per-GB monthly storage
// rate — this catalog's flat "ecr_repository" base rate (a fetched real
// per-GB rate x an assumed capacity, same pattern as
// s3_bucket/efs_file_system/fsx_windows_file_system — see
// fetchFallbackResourceHourly). Confirmed against the real bulk offer file:
// usagetype "TimedStorage-ByteHrs" (no region-code prefix even outside
// us-east-1, unlike almost everything else in this file — hasUsageTypeSuffix
// still matches it correctly either way).
func ecrPerGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonECR", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "TimedStorage-ByteHrs")
	})
	if !ok {
		return 0, fmt.Errorf("ECR storage price not found in %s", region)
	}
	return price, nil
}

// acmPCAGeneralPurposeMonthly fetches ACM Private CA's General-Purpose-mode
// monthly fee per certificate authority (aws_acmpca_certificate_authority's
// default usage_mode; a cheaper "Short-lived certificate" mode also exists
// but isn't fetched here — General Purpose is the overwhelmingly common
// case). Confirmed against the real bulk offer file: usagetype
// "PaidPrivateCA", $400/mo in us-east-1 — public ACM certificates
// (aws_acm_certificate) remain correctly unpriced/free, this only applies
// to the Private CA resource.
func acmPCAGeneralPurposeMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCertificateManager", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "PaidPrivateCA")
	})
	if !ok {
		return 0, fmt.Errorf("ACM Private CA price not found in %s", region)
	}
	return price, nil
}

// acmPCAShortLivedCertificateMonthly is the real, separate, ~8x cheaper flat
// monthly fee AWS charges a Private CA declared with
// usage_mode/UsageMode/usageMode = "SHORT_LIVED_CERTIFICATE" (a real,
// documented mode for short-lived mTLS/service-mesh cert issuance) — a
// distinct "ShortLivedCertificatePrivateCA" usagetype confirmed in the real
// AWSCertificateManager bulk offer file (us-east-1: $50/mo vs General
// Purpose's $400/mo). See aws_acmpca_certificate_authority's parser doc
// comment for why General Purpose was, until round 20, the only mode ever
// fetched.
func acmPCAShortLivedCertificateMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCertificateManager", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ShortLivedCertificatePrivateCA")
	})
	if !ok {
		return 0, fmt.Errorf("ACM Private CA short-lived-certificate price not found in %s", region)
	}
	return price, nil
}

// acmExportableCertificateStandardDomainMonthly and
// acmExportableCertificateWildcardDomainMonthly fetch the real, separate
// public-ACM-certificate export surcharge AWS introduced in 2026 — a
// distinct "ACM" bulk service code (NOT "AWSCertificateManager", which only
// carries Private CA SKUs; confirmed by listing every product in both real
// bulk offer files) with a "Certificate Issued" group whose
// IssueExportablePublicCertificateDomain/
// IssueExportablePublicCertificateWildcardDomain usagetypes carried a real,
// confirmed $7.00 (standard FQDN) / $79.00 (wildcard) charge in us-east-1
// until AWS set them to $0.00 in every region, effective 2026-12-01 (the
// code reads whatever the row says) —
// notably NOT the $15/$149 figures circulating secondhand (e.g. a LinkedIn
// post) at the time this was implemented; those numbers don't appear
// anywhere in the real bulk data. AWS's own pricing page confirms this is
// charged "upon issuance and again only on certificate renewal", i.e. per
// ~13-month ACM renewal cycle, not literally monthly — dividing by 12 here
// amortizes that into this catalog's monthly-figure convention (same as
// every other resourceHourly entry, via monthlyToHourly at the call site),
// not a real AWS monthly rate. Applies only to real ACM-issued public
// certificates with options.export=ENABLED; Private CA certificates and
// imported certificates are unaffected — see model.Resource's
// ACMCertificateWildcardDomains/ACMCertificateStandardDomains doc comment.
func acmExportableCertificateStandardDomainMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "ACM", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "IssueExportablePublicCertificateDomain")
	})
	if !ok {
		return 0, fmt.Errorf("ACM exportable standard certificate price not found in %s", region)
	}
	return price / 12, nil
}

func acmExportableCertificateWildcardDomainMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "ACM", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "IssueExportablePublicCertificateWildcardDomain")
	})
	if !ok {
		return 0, fmt.Errorf("ACM exportable wildcard certificate price not found in %s", region)
	}
	return price / 12, nil
}

// sagemakerNotebookHourlyPrices fetches every SageMaker classic notebook
// instance type's on-demand hourly price for region, keyed by instance type
// (e.g. "ml.t3.medium") — same fetch-all-and-group approach as
// daxNodeHourlyPrices/mqBrokerHourlyPrices, for the same reason (notebook
// instance prices range from ml.t3.medium's ~$0.05/hr to large GPU
// instances well over $60/hr). Confirmed against the real bulk offer file:
// SageMaker's "instanceType" attribute has a "-Notebook" suffix appended
// (e.g. "ml.t3.medium-Notebook", not the plain instance type), and the
// usagetype carries the real distinguishing suffix instead
// ("Notebk:ml.t3.medium") — this fetcher filters on component="Notebook"
// and extracts the instance type from usagetype, not from the
// "instanceType" attribute directly, to sidestep that "-Notebook"
// contamination. Real-time inference endpoints (aws_sagemaker_endpoint,
// component="Hosting" in the real data, usagetype "Host:<type>") are
// fetched separately by sagemakerEndpointHourlyPrices below, once the
// Terraform parser gained a way to resolve that resource's instance_type
// (see pkg/parser's sagemakerEndpointConfigIndex).
func sagemakerNotebookHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonSageMaker", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["component"] == "Notebook"
	})

	prices := map[string]float64{}
	for _, p := range products {
		_, instanceType, ok := strings.Cut(p.Attributes["usagetype"], "Notebk:")
		if !ok || instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no SageMaker notebook instance prices found in %s", region)
	}
	return prices, nil
}

// sagemakerEndpointHourlyPrices fetches every SageMaker real-time inference
// endpoint instance type's on-demand hourly price for region, keyed by
// instance type (e.g. "ml.m5.xlarge") — same fetch-all-and-group approach
// as sagemakerNotebookHourlyPrices above, filtering on component="Hosting"
// and extracting the instance type from usagetype's "Host:<type>" prefix
// (confirmed against the real bulk offer file, same as the notebook
// fetcher's "Notebk:" prefix).
func sagemakerEndpointHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonSageMaker", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["component"] == "Hosting"
	})

	prices := map[string]float64{}
	for _, p := range products {
		_, instanceType, ok := strings.Cut(p.Attributes["usagetype"], "Host:")
		if !ok || instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no SageMaker endpoint instance prices found in %s", region)
	}
	return prices, nil
}

// sagemakerMLStorageGBMonthly fetches SageMaker's per-GB-month ML storage
// rate — the gp2 EBS volume every classic notebook instance carries
// (volume_size, default 5 GB, up to 16 TB) and, optionally, every
// instance-based real-time inference endpoint production variant
// (volume_size_in_gb, only for instance types without local NVMe). Both
// bill at the same real rate: usagetype "Notebk:VolumeUsage.gp2" /
// "Host:VolumeUsage.gp2", both $0.14/GB-Mo in us-east-1, productFamily
// "Storage". Neither was priced before — a notebook or endpoint whose
// volume was deliberately enlarged for a data-heavy workload had that whole
// storage cost silently dropped to $0.
func sagemakerMLStorageGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonSageMaker", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Notebk:VolumeUsage.gp2")
	})
	if !ok {
		return 0, fmt.Errorf("SageMaker ML storage GB-month price not found in %s", region)
	}
	return price, nil
}

// cloudSearchInstanceHourlyPrices fetches every CloudSearch search instance
// type's on-demand hourly price for region, keyed by instance type (e.g.
// "search.small") — same fetch-all-and-group approach as the fetchers
// above (search.small ~$0.06/hr up to search.2xlarge well over $1/hr).
// Confirmed against the real bulk offer file: usagetype
// "SearchInstance:<type>", identical price whether serving CloudSearch's
// 2011 or 2013 API version (two separate SKUs, "CSDomain:001"/"CSDomain:002"
// operations) — this takes whichever is seen first per instance type since
// they're the same price either way.
func cloudSearchInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonCloudSearch", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	for _, p := range products {
		_, instanceType, ok := strings.Cut(p.Attributes["usagetype"], "SearchInstance:")
		if !ok || instanceType == "" {
			continue
		}
		if _, exists := prices[instanceType]; exists {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no CloudSearch instance prices found in %s", region)
	}
	return prices, nil
}

// directConnectPortHourlyPrices fetches AWS Direct Connect's dedicated
// port-hour fee for region, keyed by bandwidth ("1g", "10g", "100g",
// "400g" — aws_dx_connection's actual resource type; hosted connections,
// a different Terraform resource typically created by a Direct Connect
// Partner rather than self-declared, aren't fetched). AWS publishes one
// SKU per physical Direct Connect facility ("<region>-<location>-
// PortUsage:<bandwidth>", the location being the same code
// aws_dx_connection's `location` takes, e.g. "EqDC2"). Within a region
// they're almost always priced identically, but not always: Asia Pacific
// (Tokyo)'s two Taipei facilities (CHT51, CFT52) charge $0.30/$2.25 an
// hour for 1G/10G against $0.285/$2.142 at its Japanese ones (2026-12-02,
// the only such case in any region). So the bandwidth key holds the price
// most of the region's facilities charge (the lowest on a tie, so the
// result doesn't depend on row order), and each facility that charges
// something else gets its own "<location>:<bandwidth>" key (lowercase).
// connectionType filters out the separate, differently-priced "Hosted"
// connection SKUs.
func directConnectPortHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSDirectConnect", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["connectionType"] == "Dedicated"
	})

	prices := map[string]float64{}
	for _, bandwidth := range []string{"1G", "10G", "100G", "400G"} {
		suffix := "-PortUsage:" + bandwidth
		byLocation := map[string]float64{}
		for _, p := range products {
			usageType := p.Attributes["usagetype"]
			if !strings.HasSuffix(usageType, suffix) {
				continue
			}
			price, ok := cheapestTierDimension(p)
			if !ok {
				continue
			}
			head := strings.TrimSuffix(usageType, suffix)
			location := strings.ToLower(head[strings.LastIndex(head, "-")+1:])
			setPrice(byLocation, location, price)
		}
		if len(byLocation) == 0 {
			continue
		}
		key := strings.ToLower(bandwidth)
		common := mostCommonPrice(byLocation)
		prices[key] = common
		for location, price := range byLocation {
			if !samePrice(price, common) {
				prices[location+":"+key] = price
			}
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Direct Connect port prices found in %s", region)
	}
	return prices, nil
}

// mostCommonPrice returns the price most values share, the lowest one on a
// tie.
func mostCommonPrice(values map[string]float64) float64 {
	count := map[float64]int{}
	for _, v := range values {
		count[v]++
	}
	best, bestCount := 0.0, 0
	for price, n := range count {
		if n > bestCount || (n == bestCount && price < best) {
			best, bestCount = price, n
		}
	}
	return best
}

// mwaaTierComponents lists the component suffixes mwaaComponentHourlyPrices
// looks for in each "Airflow-<Tier><Component>" usagetype, longest first so
// e.g. "WebServer" is stripped before a shorter, wrongly-matching suffix
// could be.
var mwaaTierComponents = []string{"Environment", "WebServer", "Scheduler", "Worker"}

// mwaaComponentHourlyPrices fetches every MWAA environment tier's hourly
// rate for each of its billed components (Environment, Scheduler,
// WebServer, Worker) for region, keyed by "<tier>_<component>" lowercase
// (e.g. "small_environment", "small_scheduler"). Confirmed against the
// real bulk offer file: an MWAA environment's real total cost sums all
// four components at its tier — except the cheapest "Micro" tier, which
// AWS bills as a single combined "MicroEnvironment" fee with no separate
// Scheduler/WebServer/Worker line at all (HourlyRate's "mwaa_environment"
// case sums whichever of the four keys exist for a given tier, so Micro's
// missing three just contribute zero rather than erroring). A separate
// "StandardDatabaseStorage" per-GB-month usagetype also exists but isn't
// fetched — this catalog doesn't model MWAA's metadata database storage.
func mwaaComponentHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonMWAA", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	for _, p := range products {
		_, rest, ok := strings.Cut(p.Attributes["usagetype"], "Airflow-")
		if !ok || rest == "" {
			continue
		}
		var tier, component string
		for _, c := range mwaaTierComponents {
			if t, ok := strings.CutSuffix(rest, c); ok {
				tier, component = t, c
				break
			}
		}
		if tier == "" || component == "" {
			continue // e.g. "StandardDatabaseStorage" — not a tier+component pair
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, strings.ToLower(tier)+"_"+strings.ToLower(component), price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no MWAA environment prices found in %s", region)
	}
	return prices, nil
}

// fsxLustrePerGBMonthly fetches FSx for Lustre's Persistent, SSD, 50MB/s-
// per-TiB per-GB monthly storage rate (the slowest PERSISTENT_1 SSD tier) —
// the fallback for a Persistent file system whose declared throughput
// doesn't resolve a tier in fsxLustreStorageTierPerGBMonthly below, and
// (times an assumed capacity) resource_hourly["fsx_lustre_file_system"].
// It is not the default deployment type: AWS, CloudFormation and the
// Terraform provider all default deployment_type to SCRATCH_1, which bills
// fsxLustreScratchPerGBMonthly's rate instead. The real bulk offer file's
// deployment attribute is "deploymentOption", not "deploymentType" (same
// real-attribute-name bug fsxWindowsPerGBMonthly had — see its doc
// comment).
func fsxLustrePerGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "Lustre" && a["storageType"] == "SSD" && a["deploymentOption"] == "Persistent"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Storage.SSD.50")
	})
	if !ok {
		return 0, fmt.Errorf("FSx Lustre storage price not found in %s", region)
	}
	return price, nil
}

// fsxLustreScratchPerGBMonthly fetches FSx for Lustre's Scratch SSD per-GB
// monthly storage rate. In the bulk offer file it is the Lustre SSD row
// with deploymentOption "Single-AZ", no throughputCapacity ("N/A") and a
// usagetype of just "<prefix>-Storage" (us-east-1 USE1-Storage $0.140,
// matching the $0.140/GB-month "scratch file system" example on
// aws.amazon.com/fsx/lustre/pricing). There is one row, so SCRATCH_1 and
// SCRATCH_2 share it. Checked 2026-12-23 across the 40 regions of the
// AmazonFSx region index: every region with a PERSISTENT_1 SSD.50 row also
// has a Scratch row, at a rate that often differs (sa-east-1 0.223 vs
// 0.248, us-west-1 0.154 vs 0.170), and il-central-1 has Scratch (0.163)
// but no PERSISTENT_1 tier at all.
func fsxLustreScratchPerGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "Lustre" && a["storageType"] == "SSD" && a["deploymentOption"] == "Single-AZ"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Storage")
	})
	if !ok {
		return 0, fmt.Errorf("FSx Lustre Scratch storage price not found in %s", region)
	}
	return price, nil
}

// fsxLustreStorageTierPerGBMonthly fetches every real FSx for Lustre
// per-GB monthly storage rate that varies by the file system's declared
// per_unit_storage_throughput (MB/s per TiB) — unlike Windows/OpenZFS/ONTAP,
// where throughput is a separate additive surcharge on top of a flat
// storage rate (see the "Provisioned Throughput" family
// fsxProvisionedRates fetches), Lustre's throughput CHOICE selects a real,
// different storage-tier rate outright (confirmed against the real bulk
// offer file: distinct SKUs per throughput value, no separate additive
// "Provisioned Throughput" line for Lustre at all — see fsxProvisionedRates'
// doc comment). Keyed "<storage_type>|<per_unit_storage_throughput>"
// (storage_type lowercased; "hdd_read" instead of "hdd" when the real
// ".RC20" usagetype suffix is present, i.e. drive_cache_type = "READ"), so
// pkg/cost.HourlyRate's "fsx_lustre_file_system" case can look the real
// rate up directly rather than assuming the cheapest (50 MB/s/TiB SSD, no
// read cache) tier the flat fsxLustrePerGBMonthly rate above represents —
// which is what this catalog fell back to for every Lustre file system
// before this fetcher existed, regardless of the real declared throughput.
// Confirmed real tiers (us-east-1): SSD 50/100/200 (PERSISTENT_1, "Yes"/"No"
// currentGeneration split doesn't matter for pricing) at $0.14/$0.19/$0.29,
// SSD 125/250/500/1000 (PERSISTENT_2) at $0.145/$0.21/$0.34/$0.60, HDD
// 12/40 (PERSISTENT_1 only) at $0.025/$0.083, HDD 12/40 with a 20% SSD read
// cache (".RC20") at $0.041/$0.099. INTELLIGENT_TIERING storage (a newer
// PERSISTENT_2-only option) bills under a completely different
// usage-metered access-pattern model (separate AIA/FA/IA/Monitoring/
// SSDCache SKUs, not a flat per-GB rate) and isn't fetched here — a Lustre
// file system declaring it keeps falling back to the flat rate, same as a
// tier this catalog hasn't fetched yet.
func fsxLustreStorageTierPerGBMonthly(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "Lustre" && a["deploymentOption"] == "Persistent" &&
			(a["storageType"] == "SSD" || a["storageType"] == "HDD")
	})
	rates := map[string]float64{}
	for _, p := range products {
		a := p.Attributes
		throughput := a["throughputCapacity"]
		if throughput == "" || throughput == "N/A" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok || price <= 0 {
			continue
		}
		storageType := strings.ToLower(a["storageType"])
		if strings.HasSuffix(a["usagetype"], ".RC20") {
			storageType += "_read"
		}
		setPrice(rates, storageType+"|"+throughput, price)
	}
	if len(rates) == 0 {
		return nil, fmt.Errorf("no FSx Lustre storage tier prices found in %s", region)
	}
	return rates, nil
}

// kinesisAnalyticsKPUHourly fetches Kinesis Data Analytics' per-KPU
// (Kinesis Processing Unit) hourly rate — this catalog's flat
// "kinesis_analytics_application" rate, representing the single-KPU
// minimum every application runs at least (real running applications often
// scale up to more KPUs, same "documented floor, not a promise" posture as
// this catalog's other usage-based-in-reality flat rates — see
// fetchUsageBasedResourceHourly's doc comment). Confirmed against the real
// bulk offer file: usagetype "KPU-Hour", $0.11/hr in us-east-1. The
// per-KPU running-application-storage fee is fetched separately by
// kinesisAnalyticsRunningStorageGBMonthly; the durable-backup fee (snapshot
// storage, genuinely usage-metered) still isn't.
func kinesisAnalyticsKPUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonKinesisAnalytics", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "KPU-Hour")
	})
	if !ok {
		return 0, fmt.Errorf("Kinesis Data Analytics KPU price not found in %s", region)
	}
	return price, nil
}

// kinesisAnalyticsRunningStorageGBMonthly fetches Amazon Managed Service
// for Apache Flink's running-application-storage rate ($/GB-month) — AWS
// "allocates 50 GB of running application storage per KPU and charges $0.10
// per GB/month" (its pricing page). Confirmed against the real bulk offer
// file: usagetype "RunningApplicationStorage", productFamily "Storage",
// $0.10/GB-mo in us-east-1. HourlyRate multiplies this by 50 GB and, via
// the trailing resourceCount multiplier, by the app's KPU count.
func kinesisAnalyticsRunningStorageGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonKinesisAnalytics", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "RunningApplicationStorage")
	})
	if !ok {
		return 0, fmt.Errorf("Kinesis Data Analytics running application storage price not found in %s", region)
	}
	return price, nil
}

// appRunnerServiceHourly fetches App Runner's per-vCPU-hour and per-GB-hour
// compute rates and combines them with an assumed baseline configuration
// (1 vCPU, 2GB — App Runner's smallest/default instance_configuration) into
// a flat hourly rate for this catalog's "apprunner_service" key, the same
// assumed-baseline-times-two-rates pattern fargateTaskHourly already uses
// (see its doc comment) — aws_apprunner_service's actual cpu/memory
// attributes accept several different string formats ("1024", "1 vCPU",
// ...) this parser doesn't attempt to normalize, same reasoning Fargate's
// fixed assumption already established. Confirmed against the real bulk
// offer file: usagetype "AppRunner-vCPU-hours"/"AppRunner-GB-hours" (build
// minutes and auto-deployment pipeline fees exist separately and aren't
// fetched).
func appRunnerServiceHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSAppRunner", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	vcpuPrice, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "AppRunner-vCPU-hours")
	})
	if !ok {
		return 0, fmt.Errorf("App Runner vCPU-hour price not found in %s", region)
	}
	gbPrice, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "AppRunner-GB-hours")
	})
	if !ok {
		return 0, fmt.Errorf("App Runner GB-hour price not found in %s", region)
	}
	const assumedServiceVCPU = 1.0
	const assumedServiceGB = 2.0
	return assumedServiceVCPU*vcpuPrice + assumedServiceGB*gbPrice, nil
}

// ecrPublicStorageRate fetches Amazon ECR Public's storage rate and its
// always-free allowance. AWS publishes TimedStorage-ByteHrs as two tiers:
// 0-50 GB-month at $0.00 and 50+ at $0.10 in us-east-1 (verified
// 2026-12-01). The old fetcher took the cheapest tier, $0, and the rate
// never reached the catalog (the repository showed "(free)" for any size).
// Returns the paid per-GB-month rate and the free GB-months before it.
func ecrPublicStorageRate(ctx context.Context, bc *bulkClient, region string) (perGB, freeGB float64, err error) {
	f, err := bc.region(ctx, "AmazonECRPublic", region)
	if err != nil {
		return 0, 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "TimedStorage-ByteHrs")
	})
	for _, p := range products {
		for _, d := range p.Dimensions {
			if d.USD > 0 && (perGB == 0 || d.BeginRange < freeGB) {
				perGB, freeGB = d.USD, d.BeginRange
			}
		}
	}
	if perGB <= 0 {
		return 0, 0, fmt.Errorf("ECR Public paid storage tier not found in %s", region)
	}
	return perGB, freeGB, nil
}

// fsxOpenZFSPerGBMonthly fetches FSx for OpenZFS's Single-AZ SSD per-GB
// monthly storage rate — this catalog's flat "fsx_openzfs_file_system"
// base rate, same fetched-rate-times-assumed-capacity pattern as
// fsxWindowsPerGBMonthly. Confirmed against the real bulk offer file:
// usagetype "Storage.SAZ:SSD", operation "CreateFileSystem:OpenZFS".
func fsxOpenZFSPerGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "OpenZFS"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Storage.SAZ:SSD")
	})
	if !ok {
		return 0, fmt.Errorf("FSx OpenZFS storage price not found in %s", region)
	}
	return price, nil
}

// fsxOpenZFSMultiAZPerGBMonthly is fsxOpenZFSPerGBMonthly's real, separate
// Multi-AZ SSD rate — confirmed against the real bulk offer file (usagetype
// suffix "Storage.MAZ:SSD"): exactly 2x Single-AZ's rate ($0.18/GB-mo vs
// $0.09/GB-mo in us-east-1). A real aws_fsx_openzfs_file_system declared
// with deployment_type = "MULTI_AZ_1" silently priced at the cheaper
// Single-AZ rate before this fetcher existed.
func fsxOpenZFSMultiAZPerGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "OpenZFS"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Storage.MAZ:SSD")
	})
	if !ok {
		return 0, fmt.Errorf("FSx OpenZFS Multi-AZ storage price not found in %s", region)
	}
	return price, nil
}

// fsxONTAPPerGBMonthly fetches FSx for NetApp ONTAP's Single-AZ SSD per-GB
// monthly storage rate — this catalog's flat "fsx_ontap_file_system" base
// rate, same pattern as fsxOpenZFSPerGBMonthly. Confirmed against the real
// bulk offer file: usagetype "Storage.SAZ_2N:SSD", operation
// "CreateFileSystem:ONTAP".
func fsxONTAPPerGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "ONTAP"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Storage.SAZ_2N:SSD")
	})
	if !ok {
		return 0, fmt.Errorf("FSx ONTAP storage price not found in %s", region)
	}
	return price, nil
}

// fsxONTAPMultiAZPerGBMonthly is fsxONTAPPerGBMonthly's real, separate
// Multi-AZ SSD rate — confirmed against the real bulk offer file (usagetype
// suffix "Storage.MAZ:SSD"): exactly 2x Single-AZ's rate ($0.25/GB-mo vs
// $0.125/GB-mo in us-east-1). A real aws_fsx_ontap_file_system declared
// with deployment_type = "MULTI_AZ_1"/"MULTI_AZ_2" silently priced at the
// cheaper Single-AZ rate before this fetcher existed.
func fsxONTAPMultiAZPerGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "ONTAP"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Storage.MAZ:SSD")
	})
	if !ok {
		return 0, fmt.Errorf("FSx ONTAP Multi-AZ storage price not found in %s", region)
	}
	return price, nil
}

// fsxWindowsThroughputCapacityPerMibpsMonthly fetches FSx for Windows File
// Server's Single-AZ provisioned throughput rate ($/MiBps-month, confirmed
// against the real bulk offer file: usagetype "ThroughputCapacity",
// operation "CreateFileSystem:Windows") — a genuinely separate billed
// dimension from storage (model.Resource.FSxThroughputCapacity's doc
// comment), independent of stored capacity, same shape as EFS's own
// Provisioned Throughput surcharge (efsProvisionedThroughputPerMibpsMonthly).
func fsxWindowsThroughputCapacityPerMibpsMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "Windows"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ThroughputCapacity")
	})
	if !ok {
		return 0, fmt.Errorf("FSx Windows throughput capacity price not found in %s", region)
	}
	return price, nil
}

// fsxWindowsMultiAZThroughputCapacityPerMibpsMonthly is
// fsxWindowsThroughputCapacityPerMibpsMonthly's real, separate Multi-AZ rate
// (usagetype suffix "ThroughputCapacity.MultiAZ", confirmed ~2x Single-AZ's
// rate: $4.50/MiBps-mo vs $2.20/MiBps-mo in us-east-1).
func fsxWindowsMultiAZThroughputCapacityPerMibpsMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "Windows"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ThroughputCapacity.MultiAZ")
	})
	if !ok {
		return 0, fmt.Errorf("FSx Windows Multi-AZ throughput capacity price not found in %s", region)
	}
	return price, nil
}

// fsxOpenZFSThroughputCapacityPerMibpsMonthly is
// fsxOpenZFSPerGBMonthly's real, separate provisioned-throughput rate
// (usagetype suffix "ThroughputCapacity.SAZ", same deployment-option join
// key as fsxOpenZFSPerGBMonthly's "Storage.SAZ:SSD").
func fsxOpenZFSThroughputCapacityPerMibpsMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "OpenZFS"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ThroughputCapacity.SAZ")
	})
	if !ok {
		return 0, fmt.Errorf("FSx OpenZFS throughput capacity price not found in %s", region)
	}
	return price, nil
}

// fsxOpenZFSMultiAZThroughputCapacityPerMibpsMonthly is
// fsxOpenZFSThroughputCapacityPerMibpsMonthly's real, separate Multi-AZ rate
// (usagetype suffix "ThroughputCapacity.MAZ", same join key as
// fsxOpenZFSMultiAZPerGBMonthly's "Storage.MAZ:SSD").
func fsxOpenZFSMultiAZThroughputCapacityPerMibpsMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "OpenZFS"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ThroughputCapacity.MAZ")
	})
	if !ok {
		return 0, fmt.Errorf("FSx OpenZFS Multi-AZ throughput capacity price not found in %s", region)
	}
	return price, nil
}

// fsxONTAPThroughputCapacityPerMibpsMonthly is fsxONTAPPerGBMonthly's real,
// separate provisioned-throughput rate (usagetype suffix
// "ThroughputCapacity.SAZ_2N", same join key as fsxONTAPPerGBMonthly's
// "Storage.SAZ_2N:SSD").
func fsxONTAPThroughputCapacityPerMibpsMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "ONTAP"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ThroughputCapacity.SAZ_2N")
	})
	if !ok {
		return 0, fmt.Errorf("FSx ONTAP throughput capacity price not found in %s", region)
	}
	return price, nil
}

// fsxONTAPMultiAZThroughputCapacityPerMibpsMonthly is
// fsxONTAPThroughputCapacityPerMibpsMonthly's real, separate Multi-AZ rate
// (usagetype suffix "ThroughputCapacity.MAZ", same join key as
// fsxONTAPMultiAZPerGBMonthly's "Storage.MAZ:SSD").
func fsxONTAPMultiAZThroughputCapacityPerMibpsMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["fileSystemType"] == "ONTAP"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ThroughputCapacity.MAZ")
	})
	if !ok {
		return 0, fmt.Errorf("FSx ONTAP Multi-AZ throughput capacity price not found in %s", region)
	}
	return price, nil
}

// fsxProvisionedRates returns FSx's provisioned-throughput ($/MBps-month)
// and user-provisioned-SSD-IOPS ($/IOPS-month) rates for Windows/OpenZFS/
// NetApp ONTAP, each keyed "<windows|openzfs|ontap>|<deploymentOption>"
// (the bulk file's raw "deploymentOption" attribute, lower-cased) — one
// pass over the AmazonFSx region file. The coarse single-vs-multi scalar
// throughput fetchers above collapse deployment generations and HA
// topologies that the bulk file prices separately: ONTAP Single-AZ Gen-2
// ("Single-AZ_2N-2", $1.60/MBps-mo) is 2.2x Gen-1 ("Single-AZ_2N", $0.72),
// OpenZFS Single-AZ-HA ($0.52/MBps-mo) is 2x plain Single-AZ ($0.26). SSD
// IOPS ("Provisioned IOPS" productFamily) was never fetched at all — every
// user-provisioned-IOPS file system silently priced that dimension at $0.
// FSx for Lustre is excluded (its "Provisioned IOPS"/"Provisioned
// Throughput" families are a different, metadata/P2 model — see
// fsxLustrePerGBMonthly).
func fsxProvisionedRates(ctx context.Context, bc *bulkClient, region string) (throughput, iops map[string]float64, err error) {
	f, err := bc.region(ctx, "AmazonFSx", region)
	if err != nil {
		return nil, nil, err
	}
	throughput = map[string]float64{}
	iops = map[string]float64{}
	products := f.products(func(a map[string]string) bool {
		if a["regionCode"] != region {
			return false
		}
		return a["productFamily"] == "Provisioned Throughput" || a["productFamily"] == "Provisioned IOPS"
	})
	for _, p := range products {
		a := p.Attributes
		fst := strings.ToLower(a["fileSystemType"])
		dep := strings.ToLower(a["deploymentOption"])
		if dep == "" || (fst != "windows" && fst != "openzfs" && fst != "ontap") {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok || price <= 0 {
			continue
		}
		key := fst + "|" + dep
		switch a["productFamily"] {
		case "Provisioned Throughput":
			throughput[key] = price
		case "Provisioned IOPS":
			iops[key] = price
		}
	}
	if len(throughput) == 0 && len(iops) == 0 {
		return nil, nil, fmt.Errorf("no FSx provisioned throughput/IOPS rates found in %s", region)
	}
	return throughput, iops, nil
}

// auroraServerlessV2ACUHourly fetches Aurora Serverless v2's per-ACU
// (Aurora Capacity Unit) hourly rate — identical for Aurora MySQL and
// Aurora PostgreSQL ($0.12/ACU-hr in us-east-1), so this fetcher doesn't
// distinguish engine. Combined with an assumed 0.5 ACU (the minimum
// aws_rds_cluster_instance's serverlessv2_scaling_configuration allows,
// and the default floor when unset) at lookup time — see HourlyRate's
// "rds"/"rds_cluster"/"rds_cluster_instance" case's "db.serverless"
// special-case — the same assumed-baseline pattern fargateTaskHourly/
// appRunnerServiceHourly already use. Confirmed against the real bulk
// offer file: usagetype "Aurora:ServerlessV2Usage" — a genuinely separate,
// cheaper SKU from v1's "Aurora:ServerlessUsage" (see
// auroraServerlessV1ACUHourly below; hasUsageTypeSuffix's "-"+canonical
// suffix rule means the two never cross-match, since "ServerlessV2Usage"
// doesn't end in "-ServerlessUsage").
func auroraServerlessV2ACUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Aurora:ServerlessV2Usage")
	})
	if !ok {
		return 0, fmt.Errorf("Aurora Serverless v2 ACU price not found in %s", region)
	}
	return price, nil
}

// auroraServerlessV2IOOptimizedACUHourly is auroraServerlessV2ACUHourly's
// I/O-Optimized-storage-basis counterpart — a genuinely separate rate
// (usagetype "Aurora:ServerlessV2IOOptimizedUsage", $0.16/ACU-hr vs
// Standard's $0.12 in us-east-1, an exact 1.333x), applied when the owning
// aws_rds_cluster's storage_type is "aurora-iopt1". Same "Aurora MySQL ==
// Aurora PostgreSQL" identity as the Standard rate. (Serverless v1 has no
// I/O-Optimized SKU.)
func auroraServerlessV2IOOptimizedACUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Aurora:ServerlessV2IOOptimizedUsage")
	})
	if !ok {
		return 0, fmt.Errorf("Aurora Serverless v2 I/O-Optimized ACU price not found in %s", region)
	}
	return price, nil
}

// auroraServerlessV1ACUHourly is auroraServerlessV2ACUHourly's Serverless
// v1 counterpart — a genuinely different, separate rate ($0.06/ACU-hr in
// us-east-1, half v2's $0.12), confirmed against the real bulk offer file:
// usagetype "Aurora:ServerlessUsage" (no "V2"). v1 has no separate
// "db.serverless" rds_cluster_instance the way v2 does — its capacity is
// declared directly on aws_rds_cluster's scaling_configuration block (see
// pkg/parser's aws_rds_cluster case), and HourlyRate's "rds_cluster" case
// applies this rate directly to that resource rather than a child instance.
func auroraServerlessV1ACUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Aurora:ServerlessUsage")
	})
	if !ok {
		return 0, fmt.Errorf("Aurora Serverless v1 ACU price not found in %s", region)
	}
	return price, nil
}

// glueDPUHourlyRates fetches AWS Glue's two per-DPU-hour ETL job rates:
// standard (usagetype "ETL-DPU-Hour", $0.44/DPU-hr in us-east-1 — covers
// worker_type Standard/G.1X/G.2X/G.025X) and memory-optimized (usagetype
// "ETL-M-DPU-Hour", $0.52/DPU-hr — covers G.4X/G.8X). Confirmed against the
// real bulk offer file: Glue has several *other* DPU-hour usagetypes too
// (Dev Endpoints, Crawlers, Flex jobs, Interactive Sessions, Ray jobs'
// "ETL-MemOptimized-DPU-Hour" — note "MemOptimized", not "M-DPU-Hour") that
// don't apply to a plain aws_glue_job and are confirmed not to collide with
// either canonical suffix here. See pkg/cost.HourlyRate's "glue_job" case
// for the worker_type -> DPU-count/rate mapping. The two are independent:
// most regions sell only the standard DPU (24 of 34 have no
// "ETL-M-DPU-Hour" row, checked 2026-12-23), so a missing
// memory-optimized rate is 0 (none) and never drops the standard one.
func glueDPUHourlyRates(ctx context.Context, bc *bulkClient, region string) (standard, memoryOptimized float64, err error) {
	f, err := bc.region(ctx, "AWSGlue", region)
	if err != nil {
		return 0, 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	standard, okStandard := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ETL-DPU-Hour")
	})
	memoryOptimized, okMemory := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ETL-M-DPU-Hour")
	})
	if !okStandard && !okMemory {
		return 0, 0, fmt.Errorf("Glue ETL DPU-hour price not found in %s", region)
	}
	return standard, memoryOptimized, nil
}

// ssmAdvancedParameterHourly fetches SSM Parameter Store's Advanced-tier
// per-parameter rate (Standard tier remains correctly free — this catalog
// only maps aws_ssm_parameter's Advanced tier at parse time). Confirmed
// against the real bulk offer file: usagetype "PS-Advanced-Param-Tier1",
// already billed as an hourly dimension ($0.00007/hr in us-east-1, ≈$0.05/mo
// — unlike most "...Monthly" fetchers in this file, which fetch a real
// monthly dimension AWS bills that way and rely on fetchMiscResourceHourly's
// monthlyToHourly conversion, this one is already hourly and is registered
// with monthly=false accordingly).
func ssmAdvancedParameterHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSSystemsManager", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "PS-Advanced-Param-Tier1")
	})
	if !ok {
		return 0, fmt.Errorf("SSM Advanced Parameter price not found in %s", region)
	}
	return price, nil
}

// timestreamInfluxDBInstanceHourlyPrices fetches every Timestream for
// InfluxDB Single-AZ instance type's on-demand hourly price for region,
// keyed by instance type (e.g. "db.influx.medium") — same fetch-all-and-
// group approach as daxNodeHourlyPrices/mqBrokerHourlyPrices (medium
// ~$0.12/hr up to 24xlarge over $11/hr). Confirmed against the real bulk
// offer file: usagetype "InstanceUsage-Db.influx.<size>",
// deploymentOption "Single-AZ", and (unlike SageMaker's notebook
// instances) a clean "instanceType" attribute with no suffix
// contamination, so this groups by that attribute directly rather than
// parsing usagetype. Multi-AZ deployments have their own real, separate
// rate — see timestreamInfluxDBInstanceMultiAZHourlyPrices below.
func timestreamInfluxDBInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonTimestream", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["deploymentOption"] == "Single-AZ"
	})

	prices := map[string]float64{}
	for _, p := range products {
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		if instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Timestream for InfluxDB instance prices found in %s", region)
	}
	return prices, nil
}

// timestreamInfluxDBInstanceMultiAZHourlyPrices is
// timestreamInfluxDBInstanceHourlyPrices' real, separate Multi-AZ rate,
// keyed the same way — confirmed against the real bulk offer file
// (deploymentOption "Multi-AZ"): exactly 2x Single-AZ's rate for every
// instance type (e.g. db.influx.large: $0.478/hr vs $0.239/hr in
// us-east-1). A real aws_timestreaminfluxdb_db_instance declared with
// deployment_type = "WITH_MULTIAZ_STANDBY" silently priced at the cheaper
// Single-AZ rate before this fetcher existed.
func timestreamInfluxDBInstanceMultiAZHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonTimestream", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["deploymentOption"] == "Multi-AZ"
	})

	prices := map[string]float64{}
	for _, p := range products {
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		if instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Timestream for InfluxDB Multi-AZ instance prices found in %s", region)
	}
	return prices, nil
}

// timestreamInfluxDBStorageGBMonthly fetches Timestream for InfluxDB's
// per-GB-month storage rate (productFamily "Influx Optimized Storage"),
// keyed "<t1|t2|t3>|<single-az|multi-az>". db_storage_type
// (InfluxIOIncludedT1/T2/T3 = 3000/12000/16000 provisioned IOPS) selects
// the tier ($0.10/$0.35/$0.50 Single-AZ in us-east-1) and Multi-AZ doubles
// every one ($0.20/$0.70/$1.00). allocated_storage is a Required argument
// (min 20 GiB, 400 for T2/T3) that no parser read before this — every
// Timestream for InfluxDB instance's storage line was $0. The Cluster
// deployment option (a separate resource this tool doesn't model) is
// skipped.
func timestreamInfluxDBStorageGBMonthly(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonTimestream", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Influx Optimized Storage" &&
			(a["deploymentOption"] == "Single-AZ" || a["deploymentOption"] == "Multi-AZ")
	})
	rates := map[string]float64{}
	for _, p := range products {
		ut := p.Attributes["usagetype"]
		var tier string
		switch {
		case strings.HasSuffix(ut, "InfluxIOIncludedT1"):
			tier = "t1"
		case strings.HasSuffix(ut, "InfluxIOIncludedT2"):
			tier = "t2"
		case strings.HasSuffix(ut, "InfluxIOIncludedT3"):
			tier = "t3"
		default:
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok || price <= 0 {
			continue
		}
		az := "single-az"
		if p.Attributes["deploymentOption"] == "Multi-AZ" {
			az = "multi-az"
		}
		setPrice(rates, tier+"|"+az, price)
	}
	if len(rates) == 0 {
		return nil, fmt.Errorf("no Timestream for InfluxDB storage prices found in %s", region)
	}
	return rates, nil
}

// kendraCapacityUnitHourlyPrices fetches Amazon Kendra's per-hour rate for
// an additional query / storage capacity unit on an Enterprise-edition
// index, keyed "query"/"storage" ($0.70/hr each in us-east-1, usagetype
// "Kendra-Query-Capacity-Unit" / "Kendra-Storage-Capacity-Unit" — the
// dashed spelling, the current tier; the older undashed
// "KendraQueryCapacityUnit" is the deprecated $3.50/hr pay-per-unit
// dimension, matched by suffix so the dashed one wins). aws_kendra_index's
// capacity_units block declares these and no parser read it before — an
// index with extra capacity units was priced at the flat base edition
// rate only.
func kendraCapacityUnitHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonKendra", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	rates := map[string]float64{}
	if price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Kendra-Query-Capacity-Unit")
	}); ok {
		setPrice(rates, "query", price)
	}
	if price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Kendra-Storage-Capacity-Unit")
	}); ok {
		setPrice(rates, "storage", price)
	}
	if len(rates) == 0 {
		return nil, fmt.Errorf("no Kendra capacity unit prices found in %s", region)
	}
	return rates, nil
}

// kendraIndexEditionHourlyPrices fetches Amazon Kendra's per-hour base
// capacity fee for each index edition, keyed "developer"/"enterprise".
// Confirmed against the real bulk offer file: Developer Edition has a
// single unambiguous "KendraDeveloperEdition" usagetype ($1.125/hr in
// us-east-1); Enterprise Edition has two — "KendraEnterpriseEdition"
// ($7/hr, groupDescription "Pay Per Query/Storage Capacity Units", an
// older on-demand capacity-add-on pricing dimension) and
// "Kendra-Enterprise-Edition" ($1.40/hr, groupDescription "Enterprise Base
// Query/Storage Capacity") — the latter matches Kendra's publicly
// documented $1.40/hr Enterprise Edition base fee, so that's the one this
// fetches. Kendra's GenAI Enterprise Edition (a newer, separately-priced
// third edition) isn't fetched since Terraform's aws_kendra_index doesn't
// yet expose it as an edition value.
func kendraIndexEditionHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonKendra", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	if price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "KendraDeveloperEdition")
	}); ok {
		setPrice(prices, "developer", price)
	}
	if price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Kendra-Enterprise-Edition")
	}); ok {
		setPrice(prices, "enterprise", price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Kendra index edition prices found in %s", region)
	}
	return prices, nil
}

// memoryDBNodeEngineHourlyPrices fetches every MemoryDB node type's
// on-demand hourly price for region, keyed "<node type>_<engine>" (e.g.
// "db.r6g.large_redis") — confirmed against the real bulk offer file that
// engine (Redis vs. Valkey) genuinely changes the price for the same node
// type (e.g. db.r6g.2xlarge: $1.232/hr Redis vs. $0.8624/hr Valkey), so
// engine can't be dropped from the key the way it can for services with a
// single engine. aws_memorydb_cluster's own "engine" attribute defaults to
// "redis" when unset, same default this fetcher's consumer assumes.
func memoryDBNodeEngineHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonMemoryDB", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	for _, p := range products {
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		engine := strings.ToLower(p.Attributes["engine"])
		if instanceType == "" || engine == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType+"_"+engine, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no MemoryDB node prices found in %s", region)
	}
	return prices, nil
}

// memoryDBNodeEngineReservedPrices is memoryDBNodeEngineHourlyPrices' 1-year
// no-upfront Reserved Node counterpart, keyed identically
// ("<node_type>_<engine>", e.g. "db.r6g.large_redis"). Feeds
// cost.PriceCatalog.ReservedSavingsHourly for a "memorydb_cluster"
// resource — same "No Upfront term has one recurring Hrs dimension,
// directly comparable to the on-demand rate" shape as
// elastiCacheNodeEngineReservedPrices.
func memoryDBNodeEngineReservedPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonMemoryDB", region)
	if err != nil {
		return nil, err
	}
	products := f.reservedProducts(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] != "" && a["engine"] != ""
	}, "1yr", "standard", "No Upfront")

	prices := map[string]float64{}
	for _, p := range products {
		key := strings.ToLower(p.Attributes["instanceType"]) + "_" + strings.ToLower(p.Attributes["engine"])
		if price, ok := firstPrice([]product{p}); ok {
			setPrice(prices, key, price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no MemoryDB reserved node prices found in %s", region)
	}
	return prices, nil
}

// managedBlockchainNodeHourlyPrices fetches every Managed Blockchain peer
// node instance type's on-demand hourly price for region, keyed by instance
// type (e.g. "bc.t3.small"). Confirmed against the real bulk offer file:
// AWSManagedBlockchain's products also include non-node-instance line items
// (a flat per-membership fee, query/access/data-transfer usage charges) —
// all distinguished by having no "instanceType" attribute at all, so
// filtering on that being present is enough to isolate just the node
// products with no usagetype string-parsing needed.
func managedBlockchainNodeHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonManagedBlockchain", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	for _, p := range products {
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		if instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Managed Blockchain node prices found in %s", region)
	}
	return prices, nil
}

// bedrockProvisionedThroughputModelHourly fetches Amazon Bedrock Provisioned
// Throughput's per-model-unit hourly rate for region, keyed
// "<model>_<commitment tier>" (e.g. "novalite_1month") — confirmed against
// the real bulk offer file, region by region: Amazon's own foundation
// models (Nova, Titan) and Meta Llama 3.1/3.2 have a published Provisioned
// Throughput rate, but each is genuinely region-restricted per AWS's own
// "Supported Region and models for Provisioned Throughput" doc (Nova/Titan
// mostly us-east-1 and a handful of others, Llama us-west-2 only) — this
// fetcher runs once per region and simply returns whatever that region's
// own real bulk offer file has, so a model with no rate in a given region
// correctly yields no entry there rather than a guessed/copied one.
// Anthropic Claude and Cohere models are purchasable via the same Bedrock
// API but confirmed to have zero matching SKU in every region's bulk offer
// file this project checked, consistent with those providers requiring a
// negotiated/quote-only rate rather than a self-service published one — so
// this tool prices only what AWS actually publishes, same "never guess"
// discipline as everywhere else.
// A "Custom" feature entry (Provisioned Throughput for a fine-tuned model)
// is deliberately skipped: this tool has no way to resolve which base model
// a custom/imported aws_bedrock_provisioned_model_throughput.model_arn
// refers to without cross-referencing a separate aws_bedrock_custom_model
// resource, a join this project limits to two existing cases (ASG,
// SageMaker endpoint) — see pkg/parser's aws_bedrock_provisioned_model_throughput
// doc comment. Zero-price entries are skipped too: confirmed against the
// same AWS doc that Titan Image Generator G1 (v1 and v2) don't support a
// no-commitment purchase at all, which is why that combination prices at
// $0.00 in the bulk offer file rather than being absent outright.
func bedrockProvisionedThroughputModelHourly(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonBedrock", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	for _, p := range products {
		usageType := p.Attributes["usagetype"]
		feature := p.Attributes["feature"]
		if !strings.Contains(usageType, "-ProvisionedThroughput-") || !strings.HasSuffix(usageType, "-ModelUnits") {
			continue
		}
		if strings.Contains(feature, "Custom") {
			continue
		}
		modelName := p.Attributes["model"]
		if modelName == "" {
			modelName = p.Attributes["titanModelUnit"]
		}
		if modelName == "" {
			modelName = p.Attributes["modelUnit"]
		}
		if modelName == "" {
			continue
		}
		var tier string
		switch {
		case strings.Contains(feature, "no commit"):
			tier = "nocommit"
		case strings.Contains(feature, "6 months"):
			tier = "6months"
		case strings.Contains(feature, "1 month"):
			tier = "1month"
		default:
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok || price <= 0 {
			continue
		}
		key := strings.ToLower(strings.ReplaceAll(modelName, " ", "")) + "_" + tier
		setPrice(prices, key, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Bedrock Provisioned Throughput prices found in %s", region)
	}
	return prices, nil
}

// gameliftInstanceHourlyPrices fetches every GameLift fleet instance type's
// on-demand hourly price for region, keyed by instance type (e.g.
// "c5.large") — GameLift bills a fleet's EC2 capacity under its own service
// code (a flat rate per instance type, not a separate markup on top of
// AmazonEC2 the way EMR's is), confirmed against the real bulk offer file:
// a clean single "BoxUsage:<type>" product per region/instance type, no
// software/tenancy/OS dimensions to disambiguate.
func gameliftInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonGameLift", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	// Every instance type has a Linux and a Windows row (Windows costs
	// more); the map used to keep whichever came last. Linux under the
	// plain key, Windows under "windows:<type>".
	prices := map[string]float64{}
	for _, p := range products {
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		if instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		// A managed fleet bills "Consume<OS>GameLiftInstance"; the same
		// type also has FleetIQ rows (ConsumeLinuxFleetIQOnDemand, a
		// separate, much smaller charge) that used to win at random
		// (c5.large Linux: $0.109 fleet vs $0.017 FleetIQ in us-east-1).
		switch p.Attributes["operation"] {
		case "ConsumeLinuxGameLiftInstance":
			setPrice(prices, instanceType, price)
		case "ConsumeWindowsGameLiftInstance":
			setPrice(prices, "windows:"+instanceType, price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no GameLift instance prices found in %s", region)
	}
	return prices, nil
}

// neptuneServerlessNCUHourly fetches Neptune Serverless's per-NCU hourly
// rate (the Standard, non-IO-Optimized storage configuration) — this
// catalog's basis for an assumed-floor "neptune_cluster_instance" price
// when instance_class is "db.serverless", same architecture as Aurora
// Serverless v2's ACU rate (the real min/max NCU scaling range lives on
// aws_neptune_cluster's serverlessv2_scaling_configuration block, a
// different resource than the aws_neptune_cluster_instance this dispatch
// happens on). Confirmed against the real bulk offer file: a clean single
// "Neptune:ServerlessUsage" usagetype at $0.1608/NCU-hr in us-east-1.
func neptuneServerlessNCUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonNeptune", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Neptune:ServerlessUsage")
	})
	if !ok {
		return 0, fmt.Errorf("Neptune Serverless NCU price not found in %s", region)
	}
	return price, nil
}

// openSearchServerlessOCUHourly fetches OpenSearch Serverless's per-OCU
// hourly rate — every OCU type (search, indexing, ingestion, ...) is
// confirmed to share the same $0.24/OCU-hr rate in the real bulk offer
// file, so this just picks "SearchOCU" as the representative usagetype.
// Combined with an assumed 4-OCU floor (2 indexing + 2 search — AWS's own
// documented minimum billing for a standard collection) at HourlyRate time,
// same "documented minimum, not a promise" posture as Aurora/Neptune
// Serverless above.
func openSearchServerlessOCUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonES", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "SearchOCU")
	})
	if !ok {
		return 0, fmt.Errorf("OpenSearch Serverless OCU price not found in %s", region)
	}
	return price, nil
}

// mskConnectMCUHourly fetches MSK Connect's per-MCU-hour flat rate — this
// catalog's "mskconnect_connector" base rate, multiplied by the connector's
// declared mcu_count * worker_count at HourlyRate time (via resource.Count,
// same generic per-unit-count multiplication every resourceHourly entry
// already gets). Confirmed against the real bulk offer file: a clean single
// "Kafka.mcu.general" usagetype, $0.11/MCU-hr in us-east-1, with no
// instance-type/tier dimensions to disambiguate.
func mskConnectMCUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonMSK", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Kafka.mcu.general")
	})
	if !ok {
		return 0, fmt.Errorf("MSK Connect MCU price not found in %s", region)
	}
	return price, nil
}

// docdbElasticVCPUHourly fetches DocumentDB Elastic Clusters' per-vCPU-hour
// flat rate — this catalog's "docdb_elastic_cluster" base rate, multiplied
// by the cluster's declared shard_capacity * shard_count at HourlyRate time
// (via resource.Count). Confirmed against the real bulk offer file: a clean
// single "ElasticCPUUsage" usagetype, $0.132/vCPU-hr in us-east-1 (separate
// ElasticStorageUsage/ElasticBackupUsage per-GB-month dimensions exist too,
// but aren't fetched — this catalog doesn't model Elastic Clusters'
// storage/backup cost, same scope limit as plain DocumentDB/RDS).
func docdbElasticVCPUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonDocDB", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ElasticCPUUsage")
	})
	if !ok {
		return 0, fmt.Errorf("DocumentDB Elastic vCPU price not found in %s", region)
	}
	return price, nil
}

// codePipelineActivePipelineMonthly fetches CodePipeline's flat monthly fee
// per active pipeline (the first pipeline in an account is free for its
// first 30 days, a promotional detail this catalog doesn't model) —
// confirmed against the real bulk offer file: a clean single
// "activePipeline" usagetype at $1.00/pipeline/month in us-east-1.
func codePipelineActivePipelineMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCodePipeline", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "activePipeline")
	})
	if !ok {
		return 0, fmt.Errorf("CodePipeline active pipeline price not found in %s", region)
	}
	return price, nil
}

// redshiftServerlessRPUHourly fetches Redshift Serverless's per-RPU hourly
// rate — this catalog's "redshiftserverless_workgroup" base rate, multiplied
// by the workgroup's declared base_capacity at HourlyRate time (via
// resource.Count), unlike Aurora/Neptune Serverless above: Redshift
// Serverless's capacity is a real attribute on the same resource
// (aws_redshiftserverless_workgroup's base_capacity), not split across a
// different resource this tool can't cross-reference, so no assumed floor
// is needed here. Confirmed against the real bulk offer file: a clean
// single "Redshift:ServerlessUsage" usagetype, $0.375/RPU-hr in us-east-1
// (the Concurrency Scaling/reserved-capacity discount usagetypes aren't
// fetched — this catalog only models Redshift Serverless's on-demand rate).
func redshiftServerlessRPUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRedshift", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Redshift:ServerlessUsage")
	})
	if !ok {
		return 0, fmt.Errorf("Redshift Serverless RPU price not found in %s", region)
	}
	return price, nil
}

// dmsReplicationInstanceHourlyPrices fetches every DMS replication instance
// type's Single-AZ on-demand hourly price for region, keyed "dms.<type>"
// (matching aws_dms_replication_instance's own replication_instance_class
// naming, e.g. "dms.t3.medium") — confirmed against the real bulk offer
// file: each instance type has both a Single-AZ ("InstanceUsg:dms.<type>")
// and Multi-AZ ("Multi-AZUsg:dms.<type>") usagetype at different prices,
// disambiguated here via the "availabilityZone" attribute ("Single") rather
// than usagetype string-parsing. See dmsReplicationInstanceMultiAZHourlyPrices
// below for the Multi-AZ counterpart.
func dmsReplicationInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	return dmsReplicationInstancePricesByAZ(ctx, bc, region, "Single")
}

// dmsReplicationInstanceMultiAZHourlyPrices fetches every DMS replication
// instance type's Multi-AZ on-demand hourly price — confirmed against the
// real bulk offer file as a genuinely separate, real SKU (availabilityZone
// "Multiple", usagetype "Multi-AZUsg:dms.<type>", exactly 2x the Single-AZ
// rate for every instance type checked in us-east-1) that
// pkg/cost.HourlyRate's "dms_replication_instance" case previously never
// consulted at all, always pricing a Multi-AZ instance at its Single-AZ
// rate regardless of the resource's real declared multi_az attribute.
func dmsReplicationInstanceMultiAZHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	return dmsReplicationInstancePricesByAZ(ctx, bc, region, "Multiple")
}

// dmsServerlessDCUHourly fetches DMS Serverless's real per-DCU on-demand
// hourly rate (Single-AZ) — confirmed against the real bulk offer file: a
// clean single "DMSServerlessRepCapacityUsg:1" usagetype at
// $0.0819344400/DCU-hr in us-east-1, and every other capacity-tier
// usagetype (":2", ":4", ..., ":384") prices at exactly N times this same
// per-unit rate, so the 1-DCU tier's rate is the real per-unit basis, not
// an arbitrary representative pick. See dmsServerlessDCUMultiAZHourly below
// for the Multi-AZ counterpart.
func dmsServerlessDCUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSDatabaseMigrationSvc", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "DMSServerlessRepCapacityUsg:1")
	})
	if !ok {
		return 0, fmt.Errorf("DMS Serverless DCU price not found in %s", region)
	}
	return price, nil
}

// dmsServerlessDCUMultiAZHourly fetches DMS Serverless's real, separate
// Multi-AZ per-DCU hourly rate — confirmed against the real bulk offer file
// as a genuinely separate real SKU (usagetype
// "DMSServerlessRepMultiAZCapacityUsg:1"), exactly 2x
// dmsServerlessDCUHourly's rate for every capacity tier checked in
// us-east-1 (a real standby-replica charge at the same per-DCU rate, not an
// assumed multiplier).
func dmsServerlessDCUMultiAZHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSDatabaseMigrationSvc", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "DMSServerlessRepMultiAZCapacityUsg:1")
	})
	if !ok {
		return 0, fmt.Errorf("DMS Serverless Multi-AZ DCU price not found in %s", region)
	}
	return price, nil
}

func dmsReplicationInstancePricesByAZ(ctx context.Context, bc *bulkClient, region, availabilityZone string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSDatabaseMigrationSvc", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["availabilityZone"] == availabilityZone
	})

	prices := map[string]float64{}
	for _, p := range products {
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		if instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, "dms."+instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no DMS replication instance prices found for availabilityZone %q in %s", availabilityZone, region)
	}
	return prices, nil
}

// appStreamFleetInstanceHourlyPrices fetches every AppStream fleet instance
// type's on-demand hourly price for region, keyed by instance type (e.g.
// "stream.standard.large") — confirmed against the real bulk offer file
// that a single instance type carries many products differing by
// instanceFunction (Fleet/ElasticFleet/ImageBuilder/AppBlockBuilder),
// operatingSystem, and multiSession; this picks the standard
// single-session Windows Fleet product (instanceFunction "Fleet",
// operatingSystem "Windows", multiSession "false") as the representative
// rate, matching aws_appstream_fleet's own defaults (Windows-based fleets
// are by far the most common; Linux/multi-session/BYOL/Elastic fleets
// aren't fetched).
func appStreamFleetInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonAppStream", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operatingSystem"] == "Windows"
	})

	prices := map[string]float64{}
	for _, p := range products {
		if p.Attributes["instanceFunction"] != "Fleet" || p.Attributes["multiSession"] != "false" {
			continue
		}
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		if instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no AppStream fleet instance prices found in %s", region)
	}
	return prices, nil
}

// appStreamImageBuilderInstanceHourlyPrices mirrors
// appStreamFleetInstanceHourlyPrices exactly, but for the ImageBuilder
// instance function instead of Fleet — a separate real rate from Fleet's,
// confirmed against the real bulk offer file, even for the identical
// instance type string (e.g. "stream.standard.large").
func appStreamImageBuilderInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonAppStream", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operatingSystem"] == "Windows"
	})

	prices := map[string]float64{}
	for _, p := range products {
		if p.Attributes["instanceFunction"] != "ImageBuilder" || p.Attributes["multiSession"] != "false" {
			continue
		}
		instanceType := strings.ToLower(p.Attributes["instanceType"])
		if instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, instanceType, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no AppStream image builder instance prices found in %s", region)
	}
	return prices, nil
}

// finSpaceKxNodeHourlyPrices fetches every FinSpace Managed kdb Kx cluster
// node type's on-demand hourly price for region, keyed by node type (e.g.
// "kx.s.2xlarge") — confirmed against the real bulk offer file's
// "KdbNode:<type>" usagetype prefix; excludes the sibling
// "KdbNode:savedownstorage" SKU (a per-GB storage rate, not a node type).
func finSpaceKxNodeHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonFinSpace", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	for _, p := range products {
		_, nodeType, ok := strings.Cut(p.Attributes["usagetype"], "KdbNode:")
		if !ok || nodeType == "" || nodeType == "savedownstorage" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, strings.ToLower(nodeType), price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no FinSpace Kx node prices found in %s", region)
	}
	return prices, nil
}

// lightsailContainerServicePowerHourlyPrices fetches every Lightsail
// Container Service power tier's hourly rate for one node, keyed by the
// lowercased tier name ("nano", "micro", "small", "medium", "large",
// "xlarge") — confirmed against the real bulk offer file's
// "ContainerSvcUsage:<Tier>-<vCPU>CPU-<Mem>GB" usagetype prefix. Explicitly
// excludes the sibling "-Free" promotional SKU (a $0 30-day-trial rate for
// the account's first container service, not the real ongoing Micro rate)
// so the real price always wins regardless of map iteration order.
func lightsailContainerServicePowerHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonLightsail", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	for _, p := range products {
		_, rest, ok := strings.Cut(p.Attributes["usagetype"], "ContainerSvcUsage:")
		if !ok || rest == "" || strings.HasSuffix(rest, "-Free") {
			continue
		}
		tier, _, ok := strings.Cut(rest, "-")
		if !ok || tier == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, strings.ToLower(tier), price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Lightsail container service power prices found in %s", region)
	}
	return prices, nil
}

// lightsailDatabaseGBToTier maps a Lightsail Database bundle's memory size
// (as it appears in the Price List API's "DatabaseUsage:<N>GB[_ha]"
// usagetype) to the short tier name Terraform's bundle_id starts with
// ("micro_2_0", "micro_ha_2_0", ...). Confirmed against AWS's own published
// `aws lightsail get-relational-database-bundles` example output (only 4
// active tiers documented: micro/small/medium/large = 1/2/4/8GB), matching
// this catalog's real bulk data exactly ($15/$30/$60/$115 per month at
// us-east-1's on-demand rate). The real bulk offer file also prices 16GB
// and 32GB tiers (presumably still-billed inactive/legacy bundles — AWS's
// own CLI example explicitly excludes inactive bundles since
// --include-inactive isn't set), but no real bundle_id string for those two
// sizes could be confirmed from any primary source, so they're deliberately
// left out of this map rather than guessed — a bundle_id using one of those
// two sizes correctly falls through to "unsupported lightsail bundle_id" in
// pkg/cost instead of silently mispricing.
var lightsailDatabaseGBToTier = map[string]string{
	"1GB": "micro",
	"2GB": "small",
	"4GB": "medium",
	"8GB": "large",
}

// lightsailDatabaseBundleMonthlyPrices fetches every confirmed Lightsail
// Database bundle's flat monthly price for region, keyed by tier name plus
// an "_ha" suffix for the High Availability variant ("micro", "micro_ha",
// "small", "small_ha", ...) — see lightsailDatabaseGBToTier's doc comment
// for which tiers are confirmed and why the two largest bulk-data tiers are
// deliberately excluded. Same Hrs-unit-but-really-a-flat-fee shape as
// lightsailBundleMonthlyPrices, so this multiplies by cost.HoursPerMonth
// too.
func lightsailDatabaseBundleMonthlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonLightsail", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "RelationalDatabase"
	})

	prices := map[string]float64{}
	for _, p := range products {
		_, rest, ok := strings.Cut(p.Attributes["usagetype"], "DatabaseUsage:")
		if !ok || rest == "" {
			continue
		}
		ha := strings.HasSuffix(rest, "_ha")
		gbPart := strings.TrimSuffix(rest, "_ha")
		tier, ok := lightsailDatabaseGBToTier[gbPart]
		if !ok {
			continue // a tier this catalog doesn't have a confirmed bundle_id for
		}
		if ha {
			tier += "_ha"
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		prices[tier] = price * cost.HoursPerMonth
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Lightsail Database bundle prices found in %s", region)
	}
	return prices, nil
}

// apiGatewayStageCacheHourlyPrices fetches every API Gateway stage cache
// cluster size's hourly rate for region, keyed by the real
// "cacheMemorySizeGb" attribute string exactly as it appears in the bulk
// offer file (e.g. "1.6", "0.5", "118") — confirmed this matches
// Terraform's own cache_cluster_size enum values character-for-character,
// even though the usagetype's own embedded label differs slightly (e.g.
// "ApiGatewayCacheUsage:1.55GB" for the same 1.6GB-attribute product) and
// so can't be used as the match key itself.
func apiGatewayStageCacheHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonApiGateway", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && strings.Contains(a["usagetype"], "ApiGatewayCacheUsage")
	})

	prices := map[string]float64{}
	for _, p := range products {
		size := p.Attributes["cacheMemorySizeGb"]
		if size == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, size, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no API Gateway stage cache prices found in %s", region)
	}
	return prices, nil
}

// storageGatewayFSxSMBHourly fetches AWS Storage Gateway's FSx File Gateway
// fixed hourly software fee — confirmed against the real bulk offer file:
// this is the ONLY Storage Gateway type with a fixed per-hour fee at all
// ("USE1-Gateway-Hrs", $0.69/hr in us-east-1, operation
// "FileFSxWindowsGatewaySoftware"). Every other gateway type (S3 File
// Gateway, Volume Gateway, Tape Gateway) genuinely has no fixed fee of its
// own — AWS bills those purely for the underlying storage/data transferred
// — so aws_storagegateway_gateway's other gateway_type values are correctly
// left unpriced, not a gap.
func storageGatewayFSxSMBHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSStorageGateway", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return p.Attributes["operation"] == "FileFSxWindowsGatewaySoftware"
	})
	if !ok {
		return 0, fmt.Errorf("Storage Gateway FSx SMB price not found in %s", region)
	}
	return price, nil
}

// ec2DedicatedHostFamilyHourlyPrices fetches every EC2 Dedicated Host
// instance family's on-demand hourly price for region, keyed by instance
// family (e.g. "m5", "r8ib", "i4g") — matching aws_ec2_host's own
// instance_family attribute. Confirmed against the real bulk offer file: a
// Dedicated Host is billed per whole host by family, not by individual
// instance size; its "tenancy" attribute is "Host" for the real on-demand
// price and "Reserved" for a Host Reservation commitment price (a
// completely different, non-hourly pricing model this fetcher excludes via
// an API-side filter rather than usagetype string-parsing).
func ec2DedicatedHostFamilyHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Dedicated Host" && a["tenancy"] == "Host"
	})

	prices := map[string]float64{}
	for _, p := range products {
		family := strings.ToLower(p.Attributes["instanceType"])
		if family == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, family, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no EC2 Dedicated Host prices found in %s", region)
	}
	return prices, nil
}

// neptuneAnalyticsGraphNCUHourly fetches Neptune Analytics's per-NCU hourly
// rate — this catalog's "neptune_analytics_graph" base rate, multiplied by
// the graph's declared provisioned_memory at HourlyRate time (via
// resource.Count), same "real declared capacity, no assumed floor" pattern
// as Redshift Serverless/OSIS above. Confirmed against the real bulk offer
// file: every "MemoryOptimizedGraphUsage:<N>-m-NCU" tier (16 NCU through
// 24576 NCU) prices out to exactly $0.03/NCU-hr in us-east-1, so this
// fetches the smallest (16 NCU) tier and divides by 16 rather than needing
// a per-tier lookup map.
func neptuneAnalyticsGraphNCUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonNeptune", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "MemoryOptimizedGraphUsage:16-m-NCU")
	})
	if !ok {
		return 0, fmt.Errorf("Neptune Analytics graph price not found in %s", region)
	}
	const smallestTierNCU = 16.0
	return price / smallestTierNCU, nil
}

// neptuneAnalyticsGraphHourlyPrices fetches the hourly price of every
// Neptune Analytics graph size, keyed by its m-NCU ("16" for usagetype
// MemoryOptimizedGraphUsage:16-m-NCU).
func neptuneAnalyticsGraphHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonNeptune", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CreateGraph"
	})
	prices := map[string]float64{}
	for _, p := range products {
		_, rest, ok := strings.Cut(p.Attributes["usagetype"], "MemoryOptimizedGraphUsage:")
		if !ok {
			continue
		}
		ncu, ok := strings.CutSuffix(rest, "-m-NCU")
		if !ok || ncu == "" {
			continue
		}
		if price, ok := firstPrice([]product{p}); ok {
			setPrice(prices, ncu, price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Neptune Analytics graph prices found in %s", region)
	}
	return prices, nil
}

// mskServerlessClusterHourly fetches MSK Serverless's flat per-cluster
// hourly fee — confirmed against the real bulk offer file: a clean single
// "KafkaServerless-ClusterHours" usagetype, $0.75/hr in us-east-1. Its
// partition-hour, data and storage rates are usagePerUnitRateSpecs.
func mskServerlessClusterHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonMSK", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "KafkaServerless-ClusterHours")
	})
	if !ok {
		return 0, fmt.Errorf("MSK Serverless cluster price not found in %s", region)
	}
	return price, nil
}

// qBusinessIndexEditionHourlyPrices fetches Amazon Q Business's per-index-
// capacity-unit hourly rate for each edition, keyed "starter"/"enterprise"
// — confirmed against the real bulk offer file: "Q-Business-Starter-Index"
// ($0.14/hr) and "Q-Business-Enterprise-Index" ($0.264/hr) in us-east-1,
// each a flat per-unit rate multiplied by aws_qbusiness_index's declared
// capacity_configuration.units (a real attribute, reused as resource.Count
// — same "no assumed floor needed" pattern as Redshift Serverless above).
func qBusinessIndexEditionHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonQ", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	if price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Q-Business-Starter-Index")
	}); ok {
		setPrice(prices, "starter", price)
	}
	if price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Q-Business-Enterprise-Index")
	}); ok {
		setPrice(prices, "enterprise", price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no Amazon Q Business index prices found in %s", region)
	}
	return prices, nil
}

// clientVPNEndpointHourly fetches AWS Client VPN's flat per-endpoint hourly
// fee — confirmed against the real bulk offer file: a clean single
// "ClientVPN-EndpointHours" usagetype, $0.10/hr in us-east-1. The separate
// per-active-connection "ClientVPN-ConnectionHours" usagetype isn't
// fetched — this catalog doesn't model Client VPN's per-connection usage.
func clientVPNEndpointHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ClientVPN-EndpointHours")
	})
	if !ok {
		return 0, fmt.Errorf("Client VPN endpoint price not found in %s", region)
	}
	return price, nil
}

// prometheusScraperHourly fetches Amazon Managed Service for Prometheus'
// fully-managed collector (aws_prometheus_scraper) real per-hour rate —
// the "AMP:CollectorHours" usagetype specifically (its groupDescription in
// the real bulk data literally reads "Managed collector for Prometheus
// metrics"), not the identically-priced but differently-labeled
// "CloudWatch:CollectorHours" sibling SKU (a different destination
// configuration for the same underlying collector). This is deliberately
// the *only* Prometheus-related price this tool fetches — the workspace
// itself (aws_prometheus_workspace) has no capacity attribute and no real
// CloudWatch metric for its storage component at all (confirmed: absent
// from AWS's own published usage-metrics list), so its tiered ingestion/
// storage/query pricing isn't modeled rather than guessed.
func prometheusScraperHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonPrometheus", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "AMP:CollectorHours")
	})
	if !ok {
		return 0, fmt.Errorf("Prometheus scraper (collector) hourly price not found in %s", region)
	}
	return price, nil
}

// lambdaProvisionedConcurrencyGBSecondHourly fetches Lambda's x86 provisioned
// concurrency standby rate — the per-GB-second fee charged continuously for
// each reserved-but-idle provisioned concurrency unit, confirmed against
// the real bulk offer file as a clean single "Lambda-Provisioned-
// Concurrency" usagetype ($0.0000041667/GB-second in us-east-1). Combined
// at HourlyRate time with an assumed 128MB baseline (Lambda's documented
// minimum memory size) times the real provisioned_concurrent_executions
// count — aws_lambda_provisioned_concurrency_config has no memory_size of
// its own; that lives on the aws_lambda_function resource it references, a
// cross-reference this tool's per-resource parsers can't make (same
// "documented floor" posture as Aurora Serverless v2/Fargate's assumed
// baseline). The separate ARM/Graviton rate isn't fetched — this catalog
// doesn't distinguish Lambda architectures.
func lambdaProvisionedConcurrencyGBSecondHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSLambda", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Lambda-Provisioned-Concurrency")
	})
	if !ok {
		return 0, fmt.Errorf("Lambda provisioned concurrency price not found in %s", region)
	}
	return price, nil
}

// lambdaProvisionedConcurrencyARMGBSecondHourly is
// lambdaProvisionedConcurrencyGBSecondHourly's ARM/Graviton counterpart —
// confirmed against the real bulk offer file as a separate usagetype
// ("Lambda-Provisioned-Concurrency-ARM", $0.0000033334/GB-second in
// us-east-1, ~20% cheaper than the x86 rate) that hasUsageTypeSuffix's exact
// suffix match on "Lambda-Provisioned-Concurrency" does not accidentally
// cross-match. Selected at pkg/cost.HourlyRate's
// "lambda_provisioned_concurrency_config" case when the config's real
// declared function_name/functionName resolves (via
// pkg/parser.lambdaFunctionArchitectureIndex) to an arm64 aws_lambda_function.
func lambdaProvisionedConcurrencyARMGBSecondHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSLambda", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Lambda-Provisioned-Concurrency-ARM")
	})
	if !ok {
		return 0, fmt.Errorf("Lambda ARM provisioned concurrency price not found in %s", region)
	}
	return price, nil
}

// lambdaSnapStartCachedGBSecondHourly fetches Lambda SnapStart's Cached-tier
// per-GB-second rate (usagetype "Lambda-SnapStart-Cached-GB-S",
// $0.0000015046/GB-second in us-east-1) — see
// model.Resource.LambdaSnapStartApplyOn's doc comment. Only the Cached tier
// is fetched; the separate per-cold-start Lambda-SnapStart-Restored-GB SKU
// is deliberately not (it needs real invocation/restore-count data this
// tool has no static source for).
func lambdaSnapStartCachedGBSecondHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSLambda", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Lambda-SnapStart-Cached-GB-S")
	})
	if !ok {
		return 0, fmt.Errorf("Lambda SnapStart Cached price not found in %s", region)
	}
	return price, nil
}

// workspacesBundleToComputeTypeName maps the real bulk offer file's
// "bundle" attribute (e.g. "Graphics.g6.4xlarge") to Terraform's
// workspace_properties.compute_type_name enum value it corresponds to
// (e.g. "GRAPHICS_G6_4XLARGE") — confirmed 1:1 against every value in the
// real aws-sdk-go-v2 workspaces.types.Compute enum. "GRAPHICS" (the legacy,
// pre-G4dn/G6 tier) is deliberately excluded: the real bulk offer file has
// no Hardware/Windows/Included SKU for it at all under any running mode,
// so it stays unpriced rather than guessed at.
var workspacesBundleToComputeTypeName = map[string]string{
	"Value":                  "VALUE",
	"Standard":               "STANDARD",
	"Performance":            "PERFORMANCE",
	"Power":                  "POWER",
	"PowerPro":               "POWERPRO",
	"GraphicsPro":            "GRAPHICSPRO",
	"Graphics.g4dn":          "GRAPHICS_G4DN",
	"GraphicsPro.g4dn":       "GRAPHICSPRO_G4DN",
	"GeneralPurpose.4xlarge": "GENERALPURPOSE_4XLARGE",
	"GeneralPurpose.8xlarge": "GENERALPURPOSE_8XLARGE",
	"Graphics.g6.xlarge":     "GRAPHICS_G6_XLARGE",
	"Graphics.g6.2xlarge":    "GRAPHICS_G6_2XLARGE",
	"Graphics.g6.4xlarge":    "GRAPHICS_G6_4XLARGE",
	"Graphics.g6.8xlarge":    "GRAPHICS_G6_8XLARGE",
	"Graphics.g6.16xlarge":   "GRAPHICS_G6_16XLARGE",
	"Graphics.gr6.4xlarge":   "GRAPHICS_GR6_4XLARGE",
	"Graphics.gr6.8xlarge":   "GRAPHICS_GR6_8XLARGE",
	"Graphics.g6f.large":     "GRAPHICS_G6F_LARGE",
	"Graphics.g6f.xlarge":    "GRAPHICS_G6F_XLARGE",
	"Graphics.g6f.2xlarge":   "GRAPHICS_G6F_2XLARGE",
	"Graphics.g6f.4xlarge":   "GRAPHICS_G6F_4XLARGE",
	"Graphics.gr6f.4xlarge":  "GRAPHICS_GR6F_4XLARGE",
}

// workspacesMonthlyPrices fetches WorkSpaces' real per-compute_type_name
// monthly rate for region, for one runningMode ("AlwaysOn" or "AutoStop"),
// keyed by the Terraform compute_type_name enum value. Benchmarked against
// Windows with an AWS-Included license (not Bring-Your-Own-License) — the
// real OS/license actually billed is determined by bundle_id, an opaque
// reference this tool can't resolve without a live
// DescribeWorkspaceBundles call (same class of gap as an AMI lookup);
// Windows Included is AWS's own default/most common real-world config and
// is the self-contained AWS price (BYOL's lower rate hides a real external
// Microsoft licensing cost this tool would otherwise silently omit).
// Filters to the "-AW-HW" usagetype substring specifically to exclude a
// second, differently-priced SKU family for the same (bundle, running
// mode) that the real bulk data also carries — "-WH-HW"/"WSC" usagetypes,
// which the price descriptions self-identify as "WorkSpaces Core", a
// separate product/API this tool doesn't model. Also excludes any
// "-Standby" suffixed usagetype (a secondary failover WorkSpace kept
// ready, a distinct opt-in feature aws_workspaces_workspace's schema has
// no attribute for). For AutoStop this only fetches the always-billed
// "User" monthly base fee, not the additional per-hour "Usage" component —
// real hours-running is unknowable from static config, so like Kinesis
// Data Analytics/Lambda/SQS/SNS elsewhere in this catalog, AutoStop is
// priced as a documented floor rather than guessed at.
func workspacesMonthlyPrices(ctx context.Context, bc *bulkClient, region, runningMode string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonWorkSpaces", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region &&
			a["resourceType"] == "Hardware" &&
			a["operatingSystem"] == "Windows" &&
			a["license"] == "Included" &&
			a["group"] == "User" &&
			a["runningMode"] == runningMode
	})

	prices := map[string]float64{}
	for _, p := range products {
		usagetype := p.Attributes["usagetype"]
		if !strings.Contains(usagetype, "-AW-HW") || strings.Contains(usagetype, "-Standby") {
			continue
		}
		computeType, ok := workspacesBundleToComputeTypeName[p.Attributes["bundle"]]
		if !ok {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		// Stored lowercased: pkg/parser's normalizeResource already
		// lowercases every resource's InstanceType unconditionally (the
		// field compute_type_name is read into), so a real, upstream
		// uppercase enum value like "PERFORMANCE" never survives to
		// HourlyRate's lookup — this catalog is keyed to match.
		setPrice(prices, strings.ToLower(computeType), price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no WorkSpaces %s prices found in %s", runningMode, region)
	}
	return prices, nil
}

// codebuildFleetGeneralHourlyPrices fetches every BUILD_GENERAL1_* reserved
// fleet rate for region, keyed "<os>:<computeType>" (e.g.
// "linux:x86-64.g1.medium", "mac:arm.m2.large") — real bulk data confirms
// this is NOT a uniform 5-size-per-family matrix: Windows only has
// medium/large, GPU only has small/large, Mac (arm.m2) only has
// medium/large; every other family/size combination this fetcher doesn't
// find simply isn't real and correctly stays absent rather than
// interpolated. Real bulk unit is "minutes" (fleets are always-running, so
// AWS's own per-minute rate already represents the true recurring cost —
// see aws_codebuild_fleet's doc comment in pkg/model for why this isn't
// usage-metered like normal CodeBuild build minutes), converted to hourly
// by x60 here so cost.PriceCatalog.HourlyRate needs no special-casing.
func codebuildFleetGeneralHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "CodeBuild", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["computeFamily"] == "Reserved-EC2"
	})

	prices := map[string]float64{}
	for _, p := range products {
		_, rest, ok := strings.Cut(p.Attributes["usagetype"], "Build-Min:")
		if !ok {
			continue
		}
		os, computeType, ok := strings.Cut(rest, ":Reserved:")
		if !ok || computeType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, strings.ToLower(os)+":"+computeType, price*60)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no CodeBuild Fleet BUILD_GENERAL1 prices found in %s", region)
	}
	return prices, nil
}

// codebuildFleetCustomInstanceHourlyPrices fetches every
// CUSTOM_INSTANCE_TYPE reserved fleet rate for region, keyed
// "<os>:<instance_type>" (both lowercased, e.g.
// "linux:r7a.48xlarge") — the real bulk offer file carries a genuine
// "instanceType" attribute here (unlike the BUILD_GENERAL1/attribute-based
// families, which only have a computeType string), matching
// compute_configuration.instance_type directly. Same per-minute-to-hourly
// conversion as codebuildFleetGeneralHourlyPrices.
func codebuildFleetCustomInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "CodeBuild", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["computeFamily"] == "Reserved-EC2-Custom"
	})

	prices := map[string]float64{}
	for _, p := range products {
		os := p.Attributes["operatingSystem"]
		instanceType := p.Attributes["instanceType"]
		if os == "" || instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok || price <= 0 {
			// AWS lists a few GPU types here at $0.00 per minute (e.g.
			// p4d.24xlarge / p5en.48xlarge in us-east-2, 2026-12-01), the
			// only row for them: not a real rate, so it isn't stored and the
			// fleet stays unavailable in that region instead of "(free)".
			continue
		}
		setPrice(prices, strings.ToLower(os)+":"+strings.ToLower(instanceType), price*60)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no CodeBuild Fleet CUSTOM_INSTANCE_TYPE prices found in %s", region)
	}
	return prices, nil
}

// codebuildFleetAttributeBasedHourlyPrices fetches every
// ATTRIBUTE_BASED_COMPUTE reserved fleet rate for region, keyed
// "<os>:<computeType>" (e.g. "linux:x86-64.2cpu.4gib",
// "linux:gpu.4cpu.16gib.nvme") — the real bulk offer file's own fixed
// menu of shapes AWS resolves an ATTRIBUTE_BASED_COMPUTE request against
// (CodeBuild picks the cheapest shape whose vcpu/memory both meet the
// declared minimums; a ".nvme" suffix marks the NVME machine_type variant,
// everything else is GENERAL — confirmed real, no non-nvme/nvme pair ever
// shares an otherwise-identical key). cost.PriceCatalog.HourlyRate parses
// vcpu/memory back out of each candidate key at lookup time to replicate
// that resolution, rather than this catalog trying to pre-resolve for
// every possible (vcpu, memory) input up front.
func codebuildFleetAttributeBasedHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "CodeBuild", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["computeFamily"] == "Reserved-EC2-Attributes"
	})

	prices := map[string]float64{}
	for _, p := range products {
		_, rest, ok := strings.Cut(p.Attributes["usagetype"], "Build-Min:")
		if !ok {
			continue
		}
		os, computeType, ok := strings.Cut(rest, ":Reserved:")
		if !ok || computeType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		setPrice(prices, strings.ToLower(os)+":"+strings.ToLower(computeType), price*60)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no CodeBuild Fleet ATTRIBUTE_BASED_COMPUTE prices found in %s", region)
	}
	return prices, nil
}

// sagemakerAppUsagetypeBucketToAppType maps the real bulk offer file's
// usagetype bucket prefix for aws_sagemaker_app compute (e.g.
// "Studio:KernelGateway-", "RStudio:RServer-") to the real Terraform
// app_type enum value it corresponds to (lowercased to match this
// catalog's other lowercased keys) — confirmed real for every entry.
// "RStudio:RServer-" is the only bucket whose bulk name doesn't literally
// match its app_type ("RStudioServerPro"); every other bucket's bulk name
// is an exact match, including "RStudio:RSessionGateway-" (Round 5's
// original research guessed this was spelled "RSession", which turns out
// not to exist as a real bucket at all — RSessionGateway's bulk bucket
// name matches its Terraform enum value exactly). "Studio:JupyterServer-"
// and "Studio:DetailedProfiler-" are deliberately absent: real bulk data
// has no SKU for either — confirmed structural, not a gap, since AWS's own
// CloudFormation docs state JupyterServer apps only ever run on the
// unbilled "system" instance value.
var sagemakerAppUsagetypeBucketToAppType = map[string]string{
	"Studio:KernelGateway-":    "kernelgateway",
	"Studio:CodeEditor-":       "codeeditor",
	"Studio:JupyterLab-":       "jupyterlab",
	"RStudio:RServer-":         "rstudioserverpro",
	"RStudio:RSessionGateway-": "rsessiongateway",
}

// sagemakerAppInstanceHourlyPrices fetches every real per-instance-type
// SageMaker AI Studio/RStudio app rate for region, keyed
// "<app_type>:<instance_type>" (both lowercased, e.g.
// "kernelgateway:ml.t3.medium") — see
// sagemakerAppUsagetypeBucketToAppType's doc comment for which app_types
// this covers and why the rest don't have (or don't need) a rate here.
// Parses the instance type from the usagetype string itself, not the
// "instanceType" attribute — real bulk data appends a stray "-Notebook"/
// "-RServer"/"-RSession..." suffix onto that attribute for these products
// (e.g. "ml.c5.18xlarge-Notebook"), which the usagetype string doesn't
// carry.
func sagemakerAppInstanceHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonSageMaker", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "RunInstance"
	})

	prices := map[string]float64{}
	for _, p := range products {
		usagetype := p.Attributes["usagetype"]
		_, rest, ok := strings.Cut(usagetype, "-")
		if !ok {
			continue
		}
		for bucket, appType := range sagemakerAppUsagetypeBucketToAppType {
			instanceType, ok := strings.CutPrefix(rest, bucket)
			if !ok || instanceType == "" {
				continue
			}
			price, ok := firstPrice([]product{p})
			if !ok {
				continue
			}
			setPrice(prices, appType+":"+strings.ToLower(instanceType), price)
			break
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no SageMaker App instance prices found in %s", region)
	}
	return prices, nil
}

// sagemakerAppTensorBoardHourly fetches TensorBoard's real fixed hourly
// rate — the only real bulk SKU for this app_type is a single
// "TensorBoard:TensorBoard-ml.r5.large" usagetype, confirmed real: AWS
// runs every TensorBoard app on this one fixed instance size regardless of
// any resource_spec.instance_type declared, so unlike every other priced
// app_type here, a TensorBoard app's declared instance_type is never read.
func sagemakerAppTensorBoardHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonSageMaker", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "TensorBoard:TensorBoard-ml.r5.large")
	})
	if !ok {
		return 0, fmt.Errorf("SageMaker TensorBoard price not found in %s", region)
	}
	return price, nil
}

// sagemakerAppCanvasSessionHourly fetches Canvas's real flat per-session
// hourly rate — confirmed real and NOT instance-type-based at all (a
// completely different billing model from every other app_type here:
// "Canvas:Session-Hrs", billed per hour the Canvas app is open, regardless
// of any resource_spec).
func sagemakerAppCanvasSessionHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonSageMaker", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Canvas:Session-Hrs")
	})
	if !ok {
		return 0, fmt.Errorf("SageMaker Canvas session price not found in %s", region)
	}
	return price, nil
}

// mediaConvertReservedSlotMonthly fetches AWS Elemental MediaConvert's real
// flat monthly price per Reserved Transcode Slot (RTS) — confirmed real
// against the bulk offer file's own "tier": "Reserved" attribute (a single
// SKU, description "MonthlyRTS", unit "Reserved Slots", e.g. $400/slot in
// us-east-1) — matching aws_media_convert_queue's
// reservation_plan_settings.reserved_slots directly. ON_DEMAND queues
// (this resource's real default pricing_plan) aren't priced at all: their
// real rate is a large, granular per-minute matrix keyed by codec/
// resolution/quality/framerate (e.g. "IAD-B-AVC-4K-S-120") this tool has
// no way to pick a single value from statically, unlike the one flat RTS
// rate a RESERVED queue always pays regardless of which jobs run on it.
func mediaConvertReservedSlotMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSElementalMediaConvert", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["tier"] == "Reserved"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "RTS-Y")
	})
	if !ok {
		return 0, fmt.Errorf("MediaConvert reserved slot price not found in %s", region)
	}
	return price, nil
}

// mediaLiveInputHourlyPrices fetches every real On-Demand MediaLive channel
// input rate for region, keyed "<pipeline>:<codec>:<resolution>:<bitRate>"
// (all lowercased, e.g. "standard:avc:hd:10-20mbps") — built directly from
// the bulk offer file's own structured attributes (pipeline/input/
// resolution/bitRate), not by parsing the usagetype string, since the
// string format itself isn't uniform across every combination (see
// mediaLiveOutputHourlyPrices' doc comment for the same reasoning on the
// output side). Only "On Demand" reserveType rows: aws_medialive_channel
// has no reservation/commitment field of its own — MediaLive Reserved
// pricing is purchased as a separate account-level commitment outside
// Terraform's control, not a per-channel resource attribute. FHD-tier CDI
// inputs are deliberately excluded: aws_medialive_channel's
// cdi_input_specification (a real, separate, uncompressed-input concept
// from input_specification) has no codec/bitrate of its own, so there's no
// way to build a matching lookup key for it, and it's confirmed absent
// from the plain input_specification-keyed matrix (only SD/HD/UHD appear
// there).
func mediaLiveInputHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSElementalMediaLive", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CHANNEL_INPUT" && a["reserveType"] == "On Demand"
	})

	prices := map[string]float64{}
	for _, p := range products {
		pipeline := p.Attributes["pipeline"]
		codec := p.Attributes["input"]
		resolution := p.Attributes["resolution"]
		bitRate := p.Attributes["bitRate"]
		if pipeline == "" || codec == "" || resolution == "" || bitRate == "" || resolution == "FHD" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		key := strings.ToLower(pipeline) + ":" + strings.ToLower(codec) + ":" + strings.ToLower(resolution) + ":" + strings.ToLower(bitRate)
		setPrice(prices, key, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no MediaLive input prices found in %s", region)
	}
	return prices, nil
}

// mediaLiveOutputHourlyPrices fetches every real On-Demand MediaLive
// channel video output rate for region, keyed
// "<pipeline>:<codec>:<resolution>:<videoQuality>:<frameRate>:<bitRate>"
// (all lowercased, e.g. "standard:avc:hd:standard:<=30fps:10-20mbps",
// or "...:na" when bitrate doesn't factor into that combination's price —
// confirmed real: bitrate-tiered output pricing only exists for AVC at
// Standard quality and SD/HD resolution; every other real combination
// (AVC at Enhanced quality or UHD, and HEVC at any resolution/quality) is
// a flat rate regardless of declared bitrate). Built from the bulk offer
// file's own structured attributes, not usagetype string parsing — the
// string format has real per-combination variations (a bitrate segment
// only when it applies, reserved-term suffixes, etc.) too irregular to
// reverse-engineer safely. MPEG-2 and AV1 outputs, and the FHD resolution
// tier, are deliberately excluded: none of them are reachable through
// aws_medialive_channel's real Terraform schema at all — its
// video_codec_settings oneof only exposes h264_settings/h265_settings (no
// mpeg2_settings/av1_settings block exists), and FHD only appears for CDI
// inputs and multiplex (a separate aws_medialive_multiplex resource)
// outputs, neither in scope here.
func mediaLiveOutputHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSElementalMediaLive", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["operation"] == "CHANNEL_OUTPUT" && a["reserveType"] == "On Demand"
	})

	prices := map[string]float64{}
	for _, p := range products {
		pipeline := p.Attributes["pipeline"]
		codec := p.Attributes["output"]
		resolution := p.Attributes["resolution"]
		videoQuality := p.Attributes["videoQuality"]
		frameRate := p.Attributes["frameRate"]
		bitRate := p.Attributes["bitRate"]
		if pipeline == "" || codec == "" || resolution == "" || videoQuality == "" || frameRate == "" || bitRate == "" {
			continue
		}
		if codec != "AVC" && codec != "HEVC" {
			continue // MPEG-2/AV1 outputs aren't reachable via Terraform's real schema
		}
		if resolution == "FHD" {
			continue // multiplex-only tier, not a plain channel output
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		key := strings.ToLower(pipeline) + ":" + strings.ToLower(codec) + ":" + strings.ToLower(resolution) + ":" +
			strings.ToLower(videoQuality) + ":" + strings.ToLower(frameRate) + ":" + strings.ToLower(bitRate)
		setPrice(prices, key, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no MediaLive output prices found in %s", region)
	}
	return prices, nil
}

// cloudMapInstanceMonthly fetches AWS Cloud Map's per-registered-instance
// monthly rate (AWSCloudMap usagetype "<REGION>-Cloud-Map-Resources",
// $0.10 per resource-month in us-east-1, verified 2026-12-01). A Cloud Map
// service is billed for each instance registered in it (for ECS, each
// running task); the DNS namespace itself bills as a Route 53 hosted zone
// (route53HostedZoneMonthly).
func cloudMapInstanceMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCloudMap", region)
	if err != nil {
		return 0, err
	}
	price, ok := findProduct(f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "Cloud-Map-Resources")
	}), func(product) bool { return true })
	if !ok || price <= 0 {
		return 0, fmt.Errorf("Cloud Map registered-resource price not found in %s", region)
	}
	return price, nil
}

// cloudMapAPICallPrice fetches AWS Cloud Map's per-call rate for discovery
// API calls (usagetype "<REGION>-Cloud-Map-API-Calls", $1.00 per million in
// us-east-1, verified 2026-12-01). Priced only from a usage file's
// monthly_requests: the call volume isn't in any IaC attribute.
func cloudMapAPICallPrice(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCloudMap", region)
	if err != nil {
		return 0, err
	}
	price, ok := findProduct(f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "Cloud-Map-API-Calls")
	}), func(product) bool { return true })
	if !ok || price <= 0 {
		return 0, fmt.Errorf("Cloud Map API call price not found in %s", region)
	}
	return price, nil
}

// cognitoMAUTiers fetches Cognito user pools' per-MAU price ladders by
// feature plan and the always-free MAU allowance, from the AmazonCognito
// region file (verified us-east-1, 2026-12-01):
//   - "<REGION>-CognitoLiteMAU": 4 rungs, $0.0055 -> $0.0025
//   - "<REGION>-CognitoEssentialsMAU": $0.015
//   - "<REGION>-CognitoPlusMAU": $0.02
//   - "Global-CognitoFreeTierMAU": $0 from 0 to 10,000 (Lite and
//     Essentials; AWS pricing page: permanent, per account; Plus has none).
//
// The rung ranges count MAUs after the free allowance (Lite's first rung
// ends at 90,000 = AWS's "first 100,000 MAUs" minus the 10,000 free).
func cognitoMAUTiers(ctx context.Context, bc *bulkClient, region string) (map[string][]cost.DataTransferTier, float64, error) {
	f, err := bc.region(ctx, "AmazonCognito", region)
	if err != nil {
		return nil, 0, err
	}
	plans := map[string]string{"lite": "CognitoLiteMAU", "essentials": "CognitoEssentialsMAU", "plus": "CognitoPlusMAU"}
	out := map[string][]cost.DataTransferTier{}
	for plan, usage := range plans {
		var dims []dimension
		for _, p := range f.products(func(a map[string]string) bool {
			return hasUsageTypeSuffix(a["usagetype"], usage)
		}) {
			dims = append(dims, p.Dimensions...)
		}
		if len(dims) == 0 {
			continue
		}
		sort.Slice(dims, func(i, j int) bool { return dims[i].BeginRange < dims[j].BeginRange })
		var ladder []cost.DataTransferTier
		for _, d := range dims {
			end := d.EndRange
			if math.IsInf(end, 1) {
				end = 0 // last rung: JSON can't hold +Inf (same convention as DataOutTiersPerGB)
			}
			ladder = append(ladder, cost.DataTransferTier{UpToGB: end, PricePerGB: d.USD})
		}
		out[plan] = ladder
	}
	if len(out) == 0 {
		return nil, 0, fmt.Errorf("Cognito MAU prices not found in %s", region)
	}
	var freeMAU float64
	for _, p := range f.products(func(a map[string]string) bool { return a["usagetype"] == "Global-CognitoFreeTierMAU" }) {
		for _, d := range p.Dimensions {
			if d.USD == 0 && d.EndRange > freeMAU {
				freeMAU = d.EndRange
			}
		}
	}
	if freeMAU <= 0 {
		// Without the free allowance every Lite/Essentials pool would be
		// overcharged by 10,000 MAUs; better no price than a wrong one.
		return nil, 0, fmt.Errorf("Cognito free MAU allowance not found in %s", region)
	}
	return out, freeMAU, nil
}

// cloudFrontFunctionRate fetches CloudFront Functions' per-execution rate
// and the free executions before it, from AmazonCloudFront's global
// "aws-other" file (usagetype "Executions-CloudFrontFunctions", location
// "Any"): $0 for the first 2,000,000 a month, then $0.10 per million
// (verified 2026-12-01).
func cloudFrontFunctionRate(ctx context.Context, bc *bulkClient, region string) (perExecution, freeExecutions float64, err error) {
	f, err := bc.region(ctx, "AmazonCloudFront", "aws-other")
	if err != nil {
		return 0, 0, err
	}
	for _, p := range f.products(func(a map[string]string) bool {
		return a["usagetype"] == "Executions-CloudFrontFunctions"
	}) {
		for _, d := range p.Dimensions {
			if d.USD > 0 && (perExecution == 0 || d.BeginRange < freeExecutions) {
				perExecution, freeExecutions = d.USD, d.BeginRange
			}
		}
	}
	if perExecution <= 0 {
		return 0, 0, fmt.Errorf("CloudFront Functions execution price not found")
	}
	return perExecution, freeExecutions, nil
}

// amplifyHostingRates fetches Amplify Hosting's usage rates from the AWSAmplify
// region file (verified us-east-1, 2026-12-01), keyed for
// UsageBasedPerUnitRates:
//   - amplify_build_minute: "<REGION>-BuildDuration", $0.01 per build minute
//     (the default standard build instance, 4 vCPU / 7 GB)
//   - amplify_storage_gb: "<REGION>-DataStorage", $0.023 per GB-month
//   - amplify_served_gb: "<REGION>-DataTransferOut", $0.15 per GB served
//   - amplify_ssr_request: "<REGION>-HostingComputeRequestCount", $0.30 per million
//
// and (verified us-east-1, eu-west-1, ap-northeast-1, sa-east-1, 2026-12-09):
//   - amplify_build_minute_large16gb: "<REGION>-BuildDuration-Large16GB",
//     $0.025 per build minute (job_config build_compute_type LARGE_16GB)
//   - amplify_build_minute_xlarge72gb: "<REGION>-BuildDuration-XLarge72GB",
//     $0.10 per build minute (XLARGE_72GB)
//   - amplify_ssr_compute_gb_second: "<REGION>-HostingComputeRequestDuration",
//     $0.0000555556 per GB-second ($0.20 per GB-hour), kept in AWS's unit
//   - amplify_waf_month: "<REGION>-AmplifyWAF", $15 per month per app with a
//     WAF web ACL attached (AWS WAF's own ACL/rule/request charges are apart)
//
// The suffix match is exact per hyphen boundary, so "BuildDuration" never
// picks up the Large16GB/XLarge72GB rows.
func amplifyHostingRates(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSAmplify", region)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for key, usage := range map[string]string{
		"amplify_build_minute": "BuildDuration",
		"amplify_storage_gb":   "DataStorage",
		"amplify_served_gb":    "DataTransferOut",
		"amplify_ssr_request":  "HostingComputeRequestCount",

		"amplify_build_minute_large16gb":  "BuildDuration-Large16GB",
		"amplify_build_minute_xlarge72gb": "BuildDuration-XLarge72GB",
		"amplify_ssr_compute_gb_second":   "HostingComputeRequestDuration",
		"amplify_waf_month":               "AmplifyWAF",
	} {
		price, ok := findProduct(f.products(func(a map[string]string) bool {
			return hasUsageTypeSuffix(a["usagetype"], usage)
		}), func(product) bool { return true })
		if ok && price > 0 {
			setPrice(out, key, price)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("Amplify Hosting prices not found in %s", region)
	}
	return out, nil
}

// clusterStorageRates fetches a DocumentDB or Neptune cluster's storage and
// I/O rates (verified us-east-1, 2026-12-01, both $0.10/GB-month standard,
// DocumentDB $0.30 / Neptune $0.225 I/O-Optimized, $0.20 per million I/Os),
// keyed "<prefix>_storage", "<prefix>_storage_iopt1", "<prefix>_io".
func clusterStorageRates(ctx context.Context, bc *bulkClient, region, serviceCode, prefix string) (map[string]float64, error) {
	f, err := bc.region(ctx, serviceCode, region)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for key, usage := range map[string]string{
		prefix + "_storage":       "StorageUsage",
		prefix + "_storage_iopt1": "IO-OptimizedStorageUsage",
		prefix + "_io":            "StorageIOUsage",
	} {
		price, ok := findProduct(f.products(func(a map[string]string) bool {
			return a["regionCode"] == region && matchesUsageTypeExact(a["usagetype"], usage)
		}), func(product) bool { return true })
		if ok && price > 0 {
			setPrice(out, key, price)
		}
	}
	if _, ok := out[prefix+"_storage"]; !ok {
		return nil, fmt.Errorf("%s cluster storage price not found in %s", serviceCode, region)
	}
	return out, nil
}

// redshiftServerlessStorageRate fetches Redshift Managed Storage for
// Serverless ("<REGION>-RMS:Serverless", $0.024 per GB-month in us-east-1,
// verified 2026-12-01).
func redshiftServerlessStorageRate(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRedshift", region)
	if err != nil {
		return 0, err
	}
	price, ok := findProduct(f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && matchesUsageTypeExact(a["usagetype"], "RMS:Serverless")
	}), func(product) bool { return true })
	if !ok || price <= 0 {
		return 0, fmt.Errorf("Redshift Serverless managed storage price not found in %s", region)
	}
	return price, nil
}
