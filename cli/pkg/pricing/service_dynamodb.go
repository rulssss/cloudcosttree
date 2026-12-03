package pricing

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// dynamoCapacityPriceMonthly fetches the provisioned-capacity per-unit
// monthly price for group ("DDB-ReadUnits", "DDB-WriteUnitsIA", ...) and
// its capacity usagetype: AWS bills Standard's first 25 units/month free
// and a flat hourly rate beyond that, so maxBeginRangeDimension picks the
// real (non-free-tier) rate. The usagetype matters because a group also
// holds the on-demand request row ("DDB-ReadUnitsIA" has both
// IA-ReadCapacityUnit-Hrs and IA-ReadRequestUnits, both starting at 0);
// without it the per-request price was taken as the capacity price
// (2026-12-02).
func dynamoCapacityPriceMonthly(ctx context.Context, bc *bulkClient, region, group, usageTypeSuffix string) (float64, error) {
	f, err := bc.region(ctx, "AmazonDynamoDB", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["group"] == group && hasUsageTypeSuffix(a["usagetype"], usageTypeSuffix)
	})
	hourly, ok := maxBeginRangeDimension(products)
	if !ok {
		return 0, fmt.Errorf("DynamoDB %s price not found in %s", group, region)
	}
	return hourly * cost.HoursPerMonth, nil
}

func dynamoRCUPriceMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoCapacityPriceMonthly(ctx, bc, region, "DDB-ReadUnits", "ReadCapacityUnit-Hrs")
}

func dynamoWCUPriceMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoCapacityPriceMonthly(ctx, bc, region, "DDB-WriteUnits", "WriteCapacityUnit-Hrs")
}

// dynamoRWCUPriceMonthly fetches Global Tables' provisioned replicated
// write capacity unit (rWCU) price — a separate line item AWS bills for
// each region a table replicates writes to, on top of (not instead of) the
// origin region's own WCU. Same "DDB-ReplicatedWriteUnits" group shape as
// DDB-ReadUnits/DDB-WriteUnits: a zero-cost free-tier dimension plus the
// real per-unit rate beyond it.
func dynamoRWCUPriceMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoCapacityPriceMonthly(ctx, bc, region, "DDB-ReplicatedWriteUnits", "ReplWriteCapacityUnit-Hrs")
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
// same tiered-pricing pattern dynamoCapacityPriceMonthly already uses for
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

// Standard-Infrequent-Access table class: its own AWS groups
// (DDB-ReadUnitsIA, DDB-WriteUnitsIA, DDB-ReplicatedWriteUnitsIA), one flat
// rate each, no free tier. These replace the fixed 1.25 multiplier the
// catalog applied to the Standard rates (2026-12-02: the real ratios are
// 1.23 to 1.25 and differ by unit and region).
func dynamoIARCUPriceMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoCapacityPriceMonthly(ctx, bc, region, "DDB-ReadUnitsIA", "IA-ReadCapacityUnit-Hrs")
}

func dynamoIAWCUPriceMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoCapacityPriceMonthly(ctx, bc, region, "DDB-WriteUnitsIA", "IA-WriteCapacityUnit-Hrs")
}

func dynamoIARWCUPriceMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoCapacityPriceMonthly(ctx, bc, region, "DDB-ReplicatedWriteUnitsIA", "IA-ReplWriteCapacityUnit-Hrs")
}

func dynamoIAOnDemandReadRequestUnitPrice(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoOnDemandRequestUnitPrice(ctx, bc, region, "DDB-ReadUnitsIA", "IA-ReadRequestUnits")
}

func dynamoIAOnDemandWriteRequestUnitPrice(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return dynamoOnDemandRequestUnitPrice(ctx, bc, region, "DDB-WriteUnitsIA", "IA-WriteRequestUnits")
}

// dynamoStorageTiers fetches table storage per GB-month by table class, as
// AWS publishes it: Standard's first 25 GB-month at $0 then the paid rate,
// Standard-IA one flat rate. The class is told apart by volumeType ("Amazon
// DynamoDB - Indexed DataStore" vs "... - IA"), not the usagetype: the IA
// usagetype ("EU-IA-TimedStorage-ByteHrs") also ends in
// "-TimedStorage-ByteHrs".
func dynamoStorageTiers(ctx context.Context, bc *bulkClient, region string) (map[string][]cost.DataTransferTier, error) {
	f, err := bc.region(ctx, "AmazonDynamoDB", region)
	if err != nil {
		return nil, err
	}
	classes := map[string]string{
		"standard":                   "Amazon DynamoDB - Indexed DataStore",
		"standard-infrequent-access": "Amazon DynamoDB - Indexed DataStore - IA",
	}
	out := map[string][]cost.DataTransferTier{}
	for class, volumeType := range classes {
		var dims []dimension
		for _, p := range f.products(func(a map[string]string) bool {
			return a["regionCode"] == region && a["productFamily"] == "Database Storage" &&
				a["volumeType"] == volumeType && strings.HasSuffix(a["usagetype"], "TimedStorage-ByteHrs")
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
		out[class] = ladder
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("DynamoDB storage prices not found in %s", region)
	}
	return out, nil
}
