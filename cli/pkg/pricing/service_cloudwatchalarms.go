package pricing

import (
	"context"
	"fmt"
)

// cloudWatchAlarmStandardMonthly fetches CloudWatch's real per-alarm-metric
// monthly rate for a standard-resolution alarm (usagetype suffix
// "CW:AlarmMonitorUsage", confirmed against the real bulk offer file:
// $0.10/alarm-metric-month in us-east-1) — a real, flat, statically-priced
// dimension, unlike "cloudwatch_metric_alarm" (service_misc.go's
// cloudWatchMetricMonthly), which despite its name fetches a different
// real SKU entirely (CW:MetricMonitorUsage, CloudWatch Custom Metrics'
// per-published-metric rate, not alarms). AWS also publishes a separate
// "Global-CW:AlarmMonitorUsage" free-tier SKU (first 10 alarms/account)
// with an empty regionCode, same shape as Global-StateTransition/
// Global-DataProcessing-Bytes -- the plain regionCode==region filter below
// already excludes it, no special case needed.
func cloudWatchAlarmStandardMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudWatch", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CW:AlarmMonitorUsage")
	})
	if !ok {
		return 0, fmt.Errorf("CloudWatch standard-resolution alarm price not found in %s", region)
	}
	return price, nil
}

// cloudWatchAlarmHighResolutionMonthly fetches CloudWatch's real
// per-alarm-metric monthly rate for a high-resolution alarm (period under
// 60 seconds -- usagetype suffix "CW:HighResAlarmMonitorUsage", confirmed:
// $0.30/alarm-metric-month in us-east-1, 3x the standard rate).
func cloudWatchAlarmHighResolutionMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudWatch", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CW:HighResAlarmMonitorUsage")
	})
	if !ok {
		return 0, fmt.Errorf("CloudWatch high-resolution alarm price not found in %s", region)
	}
	return price, nil
}

// cloudWatchCompositeAlarmMonthly fetches CloudWatch's real flat
// per-composite-alarm monthly rate (usagetype suffix
// "CW:CompositeAlarmMonitorUsage", confirmed: $0.50/composite-alarm-month
// in us-east-1). A composite alarm has no period/resolution concept of its
// own (confirmed against both Terraform's and CloudFormation's real
// schemas: aws_cloudwatch_composite_alarm/AWS::CloudWatch::CompositeAlarm
// have no period-equivalent argument at all) -- always this one rate.
func cloudWatchCompositeAlarmMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudWatch", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CW:CompositeAlarmMonitorUsage")
	})
	if !ok {
		return 0, fmt.Errorf("CloudWatch composite alarm price not found in %s", region)
	}
	return price, nil
}
