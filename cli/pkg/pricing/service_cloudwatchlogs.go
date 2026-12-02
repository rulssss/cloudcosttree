package pricing

import (
	"context"
	"fmt"
)

// cloudWatchLogsIngestPerGB fetches CloudWatch Logs' real per-GB ingestion
// rate for the Standard log class (usagetype suffix "DataProcessing-Bytes",
// operation "PutLogEvents", confirmed against the real bulk offer file:
// $0.50/GB in us-east-1).
//
// version=="Current" is a real, deliberate filter, not a guess: us-east-1
// uniquely publishes BOTH an unprefixed "Legacy"-version SKU
// ("DataProcessing-Bytes", no region prefix) AND the normal prefixed
// "Current"-version one ("USE1-DataProcessing-Bytes") for this exact
// usagetype -- confirmed this session by also checking eu-west-1, which
// only has the "Current" version ("EU-DataProcessing-Bytes"). Both
// us-east-1 rows match hasUsageTypeSuffix's usual suffix check and happen
// to price identically today, but without this filter the choice between
// them would depend on Go's non-deterministic map iteration order over
// f.Products -- a real correctness trap, not just belt-and-suspenders.
func cloudWatchLogsIngestPerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudWatch", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["version"] == "Current"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "DataProcessing-Bytes") && p.Attributes["operation"] == "PutLogEvents"
	})
	if !ok {
		return 0, fmt.Errorf("CloudWatch Logs ingestion price not found in %s", region)
	}
	return price, nil
}

// cloudWatchLogsStoragePerGBMonth fetches CloudWatch Logs' real per-GB-month
// storage rate for the Standard log class (usagetype suffix
// "TimedStorage-ByteHrs", confirmed: $0.03/GB-month in us-east-1). Same
// version=="Current" filter and reasoning as cloudWatchLogsIngestPerGB's
// doc comment -- this usagetype has the identical us-east-1-only
// Legacy/Current duplicate.
func cloudWatchLogsStoragePerGBMonth(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudWatch", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["version"] == "Current"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "TimedStorage-ByteHrs")
	})
	if !ok {
		return 0, fmt.Errorf("CloudWatch Logs storage price not found in %s", region)
	}
	return price, nil
}

// cloudWatchLogsIAIngestPerGB fetches CloudWatch Logs' real per-GB ingestion
// rate for the Infrequent Access log class (usagetype suffix
// "DataProcessingIA-Bytes", confirmed: $0.25/GB in us-east-1, genuinely
// half the Standard-class rate). No version filter here -- confirmed this
// session that, unlike the Standard-class rows above, this usagetype's
// version attribute is empty/unset in the real bulk file (no Legacy/Current
// duplicate exists for it), so adding the filter would break the match
// instead of disambiguating it.
func cloudWatchLogsIAIngestPerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudWatch", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "DataProcessingIA-Bytes") && p.Attributes["operation"] == "PutLogEvents"
	})
	if !ok {
		return 0, fmt.Errorf("CloudWatch Logs Infrequent Access ingestion price not found in %s", region)
	}
	return price, nil
}

// cloudWatchLogsIAStoragePerGBMonth fetches CloudWatch Logs' real
// per-GB-month storage rate for the Infrequent Access log class (usagetype
// suffix "TimedStorage-IA-ByteHrs", confirmed: $0.018/GB-month in
// us-east-1). No version filter -- same reasoning as
// cloudWatchLogsIAIngestPerGB's doc comment.
func cloudWatchLogsIAStoragePerGBMonth(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudWatch", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "TimedStorage-IA-ByteHrs")
	})
	if !ok {
		return 0, fmt.Errorf("CloudWatch Logs Infrequent Access storage price not found in %s", region)
	}
	return price, nil
}
