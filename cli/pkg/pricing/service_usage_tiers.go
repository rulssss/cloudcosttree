package pricing

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// usageTierSpec names one per-unit rate (its key in
// UsageBasedPerUnitRates) whose AWS product carries volume tiers, and the
// rows it comes from: the same filter its per-unit fetcher uses, so the
// first rate and the ladder always come from the same AWS row.
type usageTierSpec struct {
	key, service string
	match        func(a map[string]string, region string) bool
}

// usageTierSpecs are the per-unit rates AWS publishes as a volume ladder
// (found 2026-12-02: they were priced at the first tier at any volume,
// e.g. 15 billion REST API calls at $3.50/M = $52,500 instead of AWS's
// $36,353 for the first 15B on its ladder).
var usageTierSpecs = []usageTierSpec{
	{"api_gateway", "AmazonApiGateway", func(a map[string]string, region string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "ApiGatewayRequest")
	}},
	{"api_gateway_http", "AmazonApiGateway", func(a map[string]string, region string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "ApiGatewayHttpRequest")
	}},
	{"sqs", "AWSQueueService", func(a map[string]string, region string) bool {
		// "Requests-RBP" in some regions, "Requests-Tier1" in others.
		return a["regionCode"] == region && a["queueType"] == "Standard" &&
			(hasUsageTypeSuffix(a["usagetype"], "Requests-RBP") || hasUsageTypeSuffix(a["usagetype"], "Requests-Tier1"))
	}},
	{"sqs_fifo", "AWSQueueService", func(a map[string]string, region string) bool {
		return a["regionCode"] == region && a["queueType"] == "FIFO (first-in, first-out)" &&
			(hasUsageTypeSuffix(a["usagetype"], "Requests-FIFO-RBP") || hasUsageTypeSuffix(a["usagetype"], "Requests-FIFO-Tier1"))
	}},
	{"sns", "AmazonSNS", func(a map[string]string, region string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "Requests-Tier1")
	}},
	{"securityhub", "AWSSecurityHub", func(a map[string]string, region string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "PaidComplianceCheck")
	}},
	// Step Functions Express duration, per GB-second (its per-request
	// rate is the flat "step_functions_express").
	{"step_functions_express_duration", "AmazonStates", func(a map[string]string, region string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "StepFunctions-GB-Second")
	}},
	// VPC interface (PrivateLink) and resource endpoints' data
	// processing: $0.01/GB to 1 PB, $0.006 to 5 PB, $0.004 beyond
	// (us-east-1). Only a ladder: no flat rate is stored for them.
	{"vpc_endpoint_interface_data", "AmazonVPC", func(a map[string]string, region string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "VpcEndpoint-Bytes")
	}},
	{"vpc_endpoint_resource_data", "AmazonVPC", func(a map[string]string, region string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "VpcResource-Consumer-Bytes")
	}},
	{"kinesis_firehose", "AmazonKinesisFirehose", func(a map[string]string, region string) bool {
		u := a["usagetype"]
		return a["regionCode"] == region && hasUsageTypeSuffix(u, "BilledBytes") &&
			!strings.Contains(u, "Iceberg") && !strings.Contains(u, "MSK") && !strings.Contains(u, "VendedLogs") &&
			!strings.Contains(u, "KDS-no-rounding") && !strings.Contains(u, "DirectPUT-no-rounding")
	}},
}

// usageRateTiers reads spec's ladder for region. Several matching AWS
// products are fine only when their ladders are identical (Firehose lists
// the same prices under PutRecord and PutRecordBatch); different ladders
// mean the filter is ambiguous: reported, never guessed. A single-rung
// product returns nil: its flat per-unit rate already says everything.
func usageRateTiers(ctx context.Context, bc *bulkClient, region string, spec usageTierSpec) ([]cost.DataTransferTier, error) {
	f, err := bc.region(ctx, spec.service, region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool { return spec.match(a, region) })
	if len(products) == 0 {
		return nil, fmt.Errorf("%s price tiers not found in %s", spec.key, region)
	}
	ladder := ladderOf(products[0])
	for _, p := range products[1:] {
		if !sameLadder(ladder, ladderOf(p)) {
			return nil, fmt.Errorf("%s price tiers: %d matching AWS products with different prices in %s (ambiguous filter)", spec.key, len(products), region)
		}
	}
	if len(ladder) < 2 {
		return nil, nil
	}
	return ladder, nil
}

func ladderOf(p product) []cost.DataTransferTier {
	dims := append([]dimension(nil), p.Dimensions...)
	sort.Slice(dims, func(i, j int) bool { return dims[i].BeginRange < dims[j].BeginRange })
	ladder := make([]cost.DataTransferTier, 0, len(dims))
	for _, d := range dims {
		end := d.EndRange
		if math.IsInf(end, 1) {
			end = 0 // last rung: JSON can't hold +Inf (same convention as DataOutTiersPerGB)
		}
		ladder = append(ladder, cost.DataTransferTier{UpToGB: end, PricePerGB: d.USD})
	}
	return ladder
}

func sameLadder(a, b []cost.DataTransferTier) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].UpToGB != b[i].UpToGB || !samePrice(a[i].PricePerGB, b[i].PricePerGB) {
			return false
		}
	}
	return true
}
