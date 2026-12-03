package pricing

import (
	"context"
	"fmt"
	"strings"
)

// rdsExtendedSupportHourlyPrices reads RDS / Aurora Extended Support rates
// from the AmazonRDS bulk file. AWS publishes one row per engine major
// version and pricing year, usagetype "ExtendedSupport:<years>:<engine>"
// (for example "ExtendedSupport:Yr1-Yr2:MySQL5.7" at $0.10 per vCPU-hour,
// "ExtendedSupport:Yr3:PostgreSQL11" at $0.20), with a region-code prefix
// outside us-east-1, and per-ACU-hour rows for Aurora Serverless v2 under
// "ExtendedSupport:<years>:ASv2:<engine>". Some ASv2 rows are also listed
// as "ASv2-ExtendedSupport:<years>:<engine>" with the same rate; both
// forms are stored under the canonical key "<years>:ASv2:<engine>".
//
// The map key is the part after "ExtendedSupport:", e.g. "Yr1-Yr2:MySQL5.7"
// or "Yr3:ASv2:AuroraPostgreSQL13".
func rdsExtendedSupportHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && strings.Contains(a["usagetype"], "ExtendedSupport:")
	})
	prices := map[string]float64{}
	for _, p := range products {
		key, ok := rdsExtendedSupportKey(p.Attributes["usagetype"])
		if !ok {
			continue
		}
		if price, ok := firstPrice([]product{p}); ok && price > 0 {
			setPrice(prices, key, price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no RDS Extended Support prices found in %s", region)
	}
	return prices, nil
}

// rdsExtendedSupportKey turns an Extended Support usagetype into its
// catalog key, or ok=false when it isn't one (an unexpected prefix).
func rdsExtendedSupportKey(usageType string) (string, bool) {
	i := strings.Index(usageType, "ExtendedSupport:")
	if i < 0 {
		return "", false
	}
	prefix, rest := usageType[:i], usageType[i+len("ExtendedSupport:"):]
	asv2 := false
	if p, ok := strings.CutSuffix(prefix, "ASv2-"); ok {
		prefix, asv2 = p, true
	}
	if !isRegionCodePrefix(prefix) {
		return "", false
	}
	years, engine, ok := strings.Cut(rest, ":")
	if !ok || years == "" || engine == "" {
		return "", false
	}
	if asv2 {
		if strings.HasPrefix(engine, "ASv2:") {
			return "", false
		}
		engine = "ASv2:" + engine
	}
	return years + ":" + engine, true
}

// isRegionCodePrefix reports whether prefix is empty or a region code
// followed by a hyphen ("USE2-", "EU-", "APN1-").
func isRegionCodePrefix(prefix string) bool {
	if prefix == "" {
		return true
	}
	code, ok := strings.CutSuffix(prefix, "-")
	if !ok || code == "" {
		return false
	}
	for _, r := range code {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// elastiCacheExtendedSupportHourlyPrices reads ElastiCache (Redis OSS)
// Extended Support rates: per node-hour by node type, usagetype
// "<region>-ExtendedSupportYr1_Yr2-NodeUsage:<type>" and
// "<region>-ExtendedSupportYr3-NodeUsage:<type>" (cache.m5.large in
// us-east-1: $0.125 and $0.25). Keyed "Yr1_Yr2:cache.m5.large".
func elastiCacheExtendedSupportHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonElastiCache", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && strings.Contains(a["usagetype"], "ExtendedSupport")
	})
	prices := map[string]float64{}
	for _, p := range products {
		key, ok := elastiCacheExtendedSupportKey(p.Attributes["usagetype"])
		if !ok {
			continue
		}
		if price, ok := firstPrice([]product{p}); ok && price > 0 {
			setPrice(prices, key, price)
		}
	}
	if len(prices) == 0 {
		return nil, fmt.Errorf("no ElastiCache Extended Support prices found in %s", region)
	}
	return prices, nil
}

func elastiCacheExtendedSupportKey(usageType string) (string, bool) {
	i := strings.Index(usageType, "ExtendedSupport")
	if i < 0 || !isRegionCodePrefix(usageType[:i]) {
		return "", false
	}
	years, nodeType, ok := strings.Cut(strings.TrimPrefix(usageType[i:], "ExtendedSupport"), "-NodeUsage:")
	if !ok || nodeType == "" || (years != "Yr1_Yr2" && years != "Yr3") {
		return "", false
	}
	return years + ":" + strings.ToLower(nodeType), true
}
