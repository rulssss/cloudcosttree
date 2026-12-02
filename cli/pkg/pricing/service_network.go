package pricing

import (
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// elbFamilyToCatalogKey maps AWS's ELB productFamily attribute to this
// catalog's resource_hourly keys.
var elbFamilyToCatalogKey = map[string]string{
	"Load Balancer":             "elb",
	"Load Balancer-Application": "alb",
	"Load Balancer-Network":     "nlb",
	"Load Balancer-Gateway":     "gwlb",
}

// elbHourlyPrices fetches the per-hour price of every load balancer type
// (classic ELB, ALB, NLB, GWLB) in one call: AWSELB's per-region product
// list is small enough that they all come back together.
func elbHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSELB", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := make(map[string]float64, len(elbFamilyToCatalogKey))
	for family, catalogKey := range elbFamilyToCatalogKey {
		price, ok := findProduct(products, func(p product) bool {
			return p.Family == family && matchesUsageTypeExact(p.Attributes["usagetype"], "LoadBalancerUsage", "TS", "Outposts")
		})
		if !ok {
			return nil, fmt.Errorf("load balancer type %q not found in %s", catalogKey, region)
		}
		setPrice(prices, catalogKey, price)
	}
	return prices, nil
}

// elbLCUHourlyPrices fetches every load balancer family's real per-LCU-hour
// rate (Load Balancer Capacity Units — confirmed against the real bulk
// offer file: usagetype "LCUUsage", genuinely separate from
// elbHourlyPrices' flat "LoadBalancerUsage" per-hour attachment fee, e.g.
// $0.008/LCU-hr for ALB vs $0.006/hr for NLB in us-east-1). Classic ELB has
// no LCU billing at all (it's the older, pre-LCU pricing model), so this
// only ever returns alb/nlb/gwlb.
func elbLCUHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSELB", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	prices := map[string]float64{}
	for family, catalogKey := range elbFamilyToCatalogKey {
		if catalogKey == "elb" {
			continue
		}
		price, ok := findProduct(products, func(p product) bool {
			return p.Family == family && matchesUsageTypeExact(p.Attributes["usagetype"], "LCUUsage", "TS", "Outposts")
		})
		if !ok {
			continue
		}
		setPrice(prices, catalogKey, price)
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no LCU prices found in %s", region)
	}
	return prices, nil
}

// elbDataProcessedPerGB fetches Classic ELB's real, separate per-GB data-
// processing rate — confirmed against the real bulk offer file: usagetype
// "DataProcessing-Bytes", $0.008/GB in us-east-1, genuinely distinct from
// elbHourlyPrices' flat "LoadBalancerUsage" per-hour attachment fee (the
// same "flat attachment fee + separate real traffic-driven surcharge" shape
// elbLCUHourlyPrices already models for ALB/NLB/GWLB, just billed per-GB
// instead of per-LCU since Classic ELB predates LCU pricing). Only ever
// applied from a real declared value (--usage file's monthly_data_processed_gb,
// see model.Resource.ELBDataProcessedGB's doc comment), never an assumed
// baseline.
func elbDataProcessedPerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSELB", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return p.Family == "Load Balancer" && matchesUsageTypeExact(p.Attributes["usagetype"], "DataProcessing-Bytes", "TS", "Outposts")
	})
	if !ok {
		return 0, fmt.Errorf("Classic ELB data processing price not found in %s", region)
	}
	return price, nil
}

// natGatewayPrices fetches NAT Gateway's per-hour and per-GB-processed
// prices in one call.
func natGatewayPrices(ctx context.Context, bc *bulkClient, region string) (hourly, perGB float64, err error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return 0, 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "NAT Gateway"
	})

	hourly, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "NatGateway-Hours")
	})
	if !ok {
		return 0, 0, fmt.Errorf("NAT Gateway hourly price not found in %s", region)
	}

	perGB, ok = findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "NatGateway-Bytes")
	})
	if !ok {
		return 0, 0, fmt.Errorf("NAT Gateway per-GB price not found in %s", region)
	}

	return hourly, perGB, nil
}

// elasticIPHourly fetches the hourly price of an in-use public IPv4 address
// (what AWS bills a running instance's Elastic IP under since Feb 2024).
func elasticIPHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonVPC", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "PublicIPv4:InUseAddress")
	})
	if !ok {
		return 0, fmt.Errorf("Elastic IP (PublicIPv4 in-use) price not found in %s", region)
	}
	return price, nil
}

// dataOutPricePerGB fetches the internet-egress rate for the first tier of
// usage (AWS's tiered "first 10TB/month" band), the flat approximation this
// catalog's data_out_price_per_gb models. The fromRegionCode check is kept
// even though bc.region already requests region's file specifically:
// confirmed (this session, diffing real bulk downloads) that
// AWSDataTransfer's bulk files are NOT region-scoped the way most other
// services' are — every region's file contains every region's products
// (plus some Global-only entries with no fromRegionCode at all) — so
// dropping this filter would pick an arbitrary region's price depending on
// Go map iteration order.
func dataOutPricePerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSDataTransfer", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["fromRegionCode"] == region && a["transferType"] == "AWS Outbound"
	})
	price, ok := dimensionAtBeginRange(products, 0)
	if !ok {
		return 0, fmt.Errorf("internet data transfer out price not found in %s", region)
	}
	return price, nil
}

// dataInPricePerGB fetches the internet-to-region inbound transfer rate
// (AWSDataTransfer, transferType "AWS Inbound", usagetype
// "<REGION>-DataTransfer-In-Bytes"; $0.000 per GB in us-east-1, verified
// 2026-12-01).
func dataInPricePerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSDataTransfer", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["toRegionCode"] == region && a["transferType"] == "AWS Inbound" && hasUsageTypeSuffix(a["usagetype"], "DataTransfer-In-Bytes")
	})
	price, ok := dimensionAtBeginRange(products, 0)
	if !ok {
		return 0, fmt.Errorf("internet data transfer in price not found in %s", region)
	}
	return price, nil
}

// crossAZDataPerGB fetches AWS's flat per-GB rate for regional data transfer
// that crosses an Availability Zone boundary inside one region — the
// "IntraRegion" transferType, usagetype suffix "DataTransfer-Regional-Bytes",
// a single 0–Inf price dimension (confirmed against the live bulk file:
// $0.01/GB in us-east-1 / eu-west-1 / ap-southeast-1 / sa-east-1, description
// "regional data transfer - in/out/between EC2 AZs or using elastic IPs or
// ELB"). AWS bills it in each direction — see
// cost.RegionalPrices.CrossAZDataPricePerGB. The fromRegionCode filter is
// load-bearing for the same reason dataOutPricePerGB documents: AWSDataTransfer
// bulk files aren't region-scoped.
func crossAZDataPerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSDataTransfer", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["fromRegionCode"] == region &&
			a["transferType"] == "IntraRegion" &&
			hasUsageTypeSuffix(a["usagetype"], "DataTransfer-Regional-Bytes")
	})
	price, ok := dimensionAtBeginRange(products, 0)
	if !ok {
		return 0, fmt.Errorf("cross-AZ regional data transfer price not found in %s", region)
	}
	return price, nil
}

// dataOutTiers fetches the full tiered internet-egress ladder for region —
// the same "AWS Outbound" product dataOutPricePerGB reads, but every price
// dimension instead of just the first. Real AWS structure (confirmed
// against the live bulk file): one SKU per fromRegionCode with several
// price dimensions covering 0-10TB / 10-50TB / 50-150TB / >150TB per month.
// Returned sorted by where each tier starts, the last ending at +Inf.
// AWS's free 100 GB/month is a billing credit, not a tier, so it isn't here.
func dataOutTiers(ctx context.Context, bc *bulkClient, region string) ([]cost.DataTransferTier, error) {
	f, err := bc.region(ctx, "AWSDataTransfer", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["fromRegionCode"] == region && a["transferType"] == "AWS Outbound"
	})

	type rung struct{ begin, end, price float64 }
	var rungs []rung
	for _, p := range products {
		for _, d := range p.Dimensions {
			rungs = append(rungs, rung{begin: d.BeginRange, end: d.EndRange, price: d.USD})
		}
	}
	if len(rungs) == 0 {
		return nil, fmt.Errorf("internet data transfer out tiers not found in %s", region)
	}
	sort.Slice(rungs, func(i, j int) bool { return rungs[i].begin < rungs[j].begin })

	tiers := make([]cost.DataTransferTier, 0, len(rungs))
	for _, r := range rungs {
		end := r.end
		// The final tier's endRange is "Inf" -> parseRange gives +Inf, which
		// encoding/json can't marshal. Store 0 as the "no upper bound"
		// sentinel; cost.PriceCatalog.dataOutMonthly treats it that way.
		if math.IsInf(end, 1) {
			end = 0
		}
		tiers = append(tiers, cost.DataTransferTier{UpToGB: end, PricePerGB: r.price})
	}
	return tiers, nil
}

// interRegionDataOutPerGB fetches the per-GB rate for data leaving region for
// every other AWS region — the "InterRegion Outbound" transferType with both
// endpoints an "AWS Region" (confirmed against the live bulk file: one SKU per
// (fromRegionCode, toRegionCode) pair, a single 0-Inf price dimension,
// usagetype "<SRC>-<DST>-AWS-Out-Bytes"). Rates vary by pair — mostly
// $0.02/GB from us-east-1, but $0.01 to us-east-2, $0.05 to eu (EU Sovereign)
// and $0.08 to some newer AP regions — so the whole matrix is returned, keyed
// by destination region code. The fromRegionCode filter is load-bearing for
// the same reason dataOutPricePerGB documents: AWSDataTransfer bulk files
// aren't region-scoped.
func interRegionDataOutPerGB(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AWSDataTransfer", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["fromRegionCode"] == region &&
			a["transferType"] == "InterRegion Outbound" &&
			a["fromLocationType"] == "AWS Region" &&
			a["toLocationType"] == "AWS Region" &&
			a["toRegionCode"] != "" && a["toRegionCode"] != region
	})
	out := map[string]float64{}
	for _, p := range products {
		dst := p.Attributes["toRegionCode"]
		for _, d := range p.Dimensions {
			if d.BeginRange != 0 {
				continue
			}
			// Duplicate SKUs for the same destination (e.g. an IPv6 usagetype
			// variant) are expected to price identically; if they ever differ,
			// keep the higher rate rather than silently under-charging.
			if d.USD > out[dst] {
				out[dst] = d.USD
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("inter-region data transfer out rates not found in %s", region)
	}
	return out, nil
}
