package model

import "strings"

// usageBasedResourceTypes lists the resource types AWS bills purely by
// request/GB/event, no fixed capacity charge at all, mirroring
// cost.PriceCatalog.UsageBasedMonthly's own set.
var usageBasedResourceTypes = map[string]bool{
	"lambda_function": true, "sqs": true, "sqs_fifo": true, "sns": true, "api_gateway": true,
	"cloudfront": true, "cloudfront_distribution": true,
	"guardduty": true, "securityhub": true, "config": true,
	"cloudtrail": true, "kinesis_firehose": true,
}

// HasAssumedUsageVolume reports whether at least one usage-based resource
// (children included) is still priced from CloudCostTree's documented
// assumed monthly volume: no --usage entry and no other real signal for
// MonthlyUsageQuantity. analyze prints its "assumes a default monthly
// volume" note from this; the org report flags the stack's row with it.
func HasAssumedUsageVolume(resources []Resource) bool {
	for _, r := range resources {
		if usageBasedResourceTypes[strings.ToLower(r.Type)] && r.MonthlyUsageQuantity <= 0 {
			return true
		}
		if HasAssumedUsageVolume(r.Children) {
			return true
		}
	}
	return false
}
