package pricing

import (
	"context"
	"fmt"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// dynamoUnitPriceMonthly fetches the provisioned-capacity per-unit monthly
// price for group ("DDB-ReadUnits" or "DDB-WriteUnits"): AWS bills the first
// 25 units/month free and a flat hourly rate beyond that, so
// maxBeginRangeDimension picks the real (non-free-tier) rate.
func dynamoUnitPriceMonthly(ctx context.Context, bc *bulkClient, region, group string) (float64, error) {
	f, err := bc.region(ctx, "AmazonDynamoDB", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["group"] == group
	})
	hourly, ok := maxBeginRangeDimension(products)
	if !ok {
		return 0, fmt.Errorf("DynamoDB %s price not found in %s", group, region)
	}
	return hourly * cost.HoursPerMonth, nil
}

func dynamoRCUPriceMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoUnitPriceMonthly(ctx, bc, region, "DDB-ReadUnits")
}

func dynamoWCUPriceMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoUnitPriceMonthly(ctx, bc, region, "DDB-WriteUnits")
}

// dynamoRWCUPriceMonthly fetches Global Tables' provisioned replicated
// write capacity unit (rWCU) price — a separate line item AWS bills for
// each region a table replicates writes to, on top of (not instead of) the
// origin region's own WCU. Same "DDB-ReplicatedWriteUnits" group shape as
// DDB-ReadUnits/DDB-WriteUnits: a zero-cost free-tier dimension plus the
// real per-unit rate beyond it.
func dynamoRWCUPriceMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoUnitPriceMonthly(ctx, bc, region, "DDB-ReplicatedWriteUnits")
}

// dynamoOnDemandRequestUnitPrice fetches the real per-request-unit price for
// an on-demand DynamoDB table: the same "group" as provisioned capacity
// (e.g. "DDB-ReadUnits") holds two distinct SKUs — one with usagetype
// "ReadCapacityUnit-Hrs" (provisioned, the tiered hourly rate
// dynamoRCUPriceMonthly above reads) and one with usagetype
// "ReadRequestUnits" (on-demand, a single flat per-unit rate, confirmed
// against the real bulk offer file) — so group alone isn't enough to
// disambiguate; usageTypeSuffix picks the on-demand one specifically.
// group is also exact (not just a prefix match), so this never accidentally
// picks up the separate Infrequent Access variant ("DDB-ReadUnitsIA").
func dynamoOnDemandRequestUnitPrice(ctx context.Context, bc *bulkClient, region, group, usageTypeSuffix string) (float64, error) {
	f, err := bc.region(ctx, "AmazonDynamoDB", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["group"] == group
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], usageTypeSuffix)
	})
	if !ok {
		return 0, fmt.Errorf("DynamoDB on-demand %s price not found in %s", usageTypeSuffix, region)
	}
	return price, nil
}

// dynamoOnDemandReadRequestUnitPrice fetches AWS's real $/Read Request Unit
// rate for on-demand DynamoDB — the exact per-unit price
// PriceCatalog.UsageBasedMonthly's "dynamodb_table" on-demand case
// multiplies against a table's real consumed read request units (from a
// --usage file or --with-usage's live CloudWatch data).
func dynamoOnDemandReadRequestUnitPrice(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoOnDemandRequestUnitPrice(ctx, bc, region, "DDB-ReadUnits", "ReadRequestUnits")
}

// dynamoOnDemandWriteRequestUnitPrice is
// dynamoOnDemandReadRequestUnitPrice's Write Request Unit counterpart.
func dynamoOnDemandWriteRequestUnitPrice(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoOnDemandRequestUnitPrice(ctx, bc, region, "DDB-WriteUnits", "WriteRequestUnits")
}

// dynamoDBStreamsReadRequestUnitPrice fetches DynamoDB Streams' real
// per-read-request-unit rate (GetRecords API, usagetype "Streams-Requests",
// group "DDB-StreamsReadRequests") beyond AWS's real 2.5M-request/month
// free tier — maxBeginRangeDimension picks the real (non-free-tier) rate,
// same tiered-pricing pattern dynamoUnitPriceMonthly already uses for
// provisioned capacity's own free tier.
func dynamoDBStreamsReadRequestUnitPrice(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonDynamoDB", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["group"] == "DDB-StreamsReadRequests"
	})
	price, ok := maxBeginRangeDimension(products)
	if !ok {
		return 0, fmt.Errorf("DynamoDB Streams read request unit price not found in %s", region)
	}
	return price, nil
}
