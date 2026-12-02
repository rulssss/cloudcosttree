package cost

import (
	"fmt"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// assumedVolumeReasons lists the resource types whose flat resourceHourly
// catalog rate is a pure assumed-usage-volume placeholder (see
// usage_assumptions.go's doc comment for exactly which AWS services these
// are and why), each mapped to a short human description of that baseline.
//
// This is deliberately its own small set, not derived from
// pkg/usage.isUtilizationSupportedType (a broader list of types --with-usage
// bothers querying CloudWatch for at all, which also includes types like
// ec2/rds/alb/ebs that are priced from real declared config, never an
// assumed volume) — every key here must be both a pure-assumed-volume type
// AND one --with-usage can actually refine, so the "add --with-usage for a
// real number" nudge this drives never promises something --with-usage
// can't deliver. securityhub/config/cloudtrail also use the same flat
// resourceHourly assumed-volume fallback (see usage_assumptions.go) but
// aren't in pkg/usage.isUtilizationSupportedType yet, so they're
// deliberately left out here too.
var assumedVolumeReasons = map[string]string{
	"sqs":                     fmt.Sprintf("%s requests/month", humanCount(AssumedMonthlyRequests)),
	"sqs_fifo":                fmt.Sprintf("%s requests/month", humanCount(AssumedMonthlyRequests)),
	"sns":                     fmt.Sprintf("%s requests/month", humanCount(AssumedMonthlyRequests)),
	"sns_fifo":                fmt.Sprintf("%s requests/month", humanCount(AssumedMonthlyRequests)),
	"api_gateway":             fmt.Sprintf("%s requests/month", humanCount(AssumedMonthlyRequests)),
	"guardduty":               fmt.Sprintf("%s events/month", humanCount(AssumedMonthlyEvents)),
	"kinesis_firehose":        fmt.Sprintf("%s GB ingested/month", humanCount(AssumedMonthlyGB)),
	"cloudfront":              fmt.Sprintf("%s GB transferred/month", humanCount(AssumedMonthlyGB)),
	"cloudfront_distribution": fmt.Sprintf("%s GB transferred/month", humanCount(AssumedMonthlyGB)),
	"lambda_function": fmt.Sprintf("%s invocations/month, %s MB memory, %s ms avg duration",
		humanCount(AssumedMonthlyRequests), humanCount(AssumedLambdaMemoryGB*1024), humanCount(AssumedLambdaAvgDurationSeconds*1000)),
	"dynamodb_table": "baseline read/write capacity (no declared RCU/WCU, and no real on-demand usage)",
}

// humanCount formats a plain number the way this catalog's assumed-volume
// figures read best at their real magnitudes (1,000,000 -> "1M", 100,000 ->
// "100K") -- %g avoids a misleading ".0" for the exact round figures every
// usage_assumptions.go constant currently is, while still handling a
// fractional one (e.g. AssumedMonthlyGB = 1.0) correctly either way.
func humanCount(n float64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%gM", n/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%gK", n/1_000)
	default:
		return fmt.Sprintf("%g", n)
	}
}

// assumedVolumeInfo reports whether resource's HourlyRate came from the
// flat, assumed-usage-volume resourceHourly fallback rather than a real
// declared/measured usage figure, and if so, assumedVolumeReasons' short
// description of that baseline. Must be called on the exact same resource
// right after HourlyRate priced it successfully (err == nil) -- it re-checks
// UsageBasedMonthly and resourceHourly rather than threading a new return
// value through HourlyRate's own giant switch, so it has to be kept in sync
// with HourlyRate's own fallback decisions by hand:
//   - the default case's "real usage, else resourceHourly[lookupType], else
//     unpriced" block (this file's package sibling prices.go, around
//     "A real, resource-specific volume ... takes priority over the flat,
//     assumed-volume resourceHourly figure")
//   - kinesis_firehose's KDS-sourced exception (a real, confirmed $0 --
//     never "assumed")
//   - dynamodb_table's dedicated block's two identical-shaped fallbacks
//     (provisioned: real RCU/WCU declared vs. the flat baseline; on-demand:
//     UsageBasedMonthly vs. the same flat baseline)
func (p *PriceCatalog) assumedVolumeInfo(resource model.Resource) (reason string, assumed bool) {
	t := strings.ToLower(strings.TrimSpace(resource.Type))
	if resource.DeployTimeOnly {
		return "", false // see assumedSizeInfo
	}
	reason, eligible := assumedVolumeReasons[t]
	if !eligible {
		return "", false
	}

	if t == "kinesis_firehose" && resource.KinesisFirehoseSourceType == "KDS" {
		// A real, confirmed $0 (that data's ingestion is already billed via
		// the source Kinesis Data Stream) -- not an assumption.
		return "", false
	}

	if t == "dynamodb_table" {
		mode := strings.ToLower(strings.TrimSpace(resource.DynamoMode))
		if mode == "" {
			mode = "provisioned"
		}
		if mode == "provisioned" {
			if resource.DynamoRCU > 0 || resource.DynamoWCU > 0 || resource.DynamoGSIRCU > 0 || resource.DynamoGSIWCU > 0 {
				return "", false
			}
		} else if _, ok := p.UsageBasedMonthly(resource); ok {
			return "", false
		} else if _, _, ok := p.dynamoOnDemandRates(); ok {
			return fmt.Sprintf("%s read and %s write request units/month (on-demand)", humanCount(AssumedMonthlyRequests), humanCount(AssumedMonthlyRequests)), true
		}
		if _, ok := p.resourceHourly["dynamodb_table"]; !ok {
			return "", false
		}
		return reason, true
	}

	if _, ok := p.UsageBasedMonthly(resource); ok {
		return "", false
	}
	if _, ok := p.resourceHourly[t]; !ok {
		// No fallback rate baked either -- HourlyRate silently priced this
		// at $0 (a separate, pre-existing gap, not this resource's own
		// assumed baseline) or it's actually usageOnlyNoFallbackTypes and
		// already came back Unavailable instead of reaching here.
		return "", false
	}
	return reason, true
}

// assumedSizeInfo reports a flat fallback that --with-usage can't refine:
// the amount stored or ingested isn't in any IaC attribute, so the catalog
// prices a fixed baseline (found with the FinanzasRosa examples: an S3
// bucket's 10 GB, an ECR repository's 10 GB and a log group's 1 GB were
// in the total with no disclosure). Called only when assumedVolumeInfo
// found nothing.
func (p *PriceCatalog) assumedSizeInfo(resource model.Resource) (reason string, assumed bool) {
	t := strings.ToLower(strings.TrimSpace(resource.Type))
	flat := func(reason string) (string, bool) {
		if rate, ok := p.resourceHourly[t]; !ok || rate == 0 {
			// No fallback, or the assumption costs nothing (ECR Public's
			// 10 GB is inside its free allowance): nothing to disclose.
			return "", false
		}
		if _, ok := p.UsageBasedMonthly(resource); ok {
			return "", false
		}
		return reason, true
	}
	if resource.DeployTimeOnly {
		return "0 invocations/month: it only runs while CloudFormation deploys the stack (a custom-resource handler)", true
	}
	switch t {
	case "s3_bucket":
		return flat(fmt.Sprintf("%s GB stored (S3 Standard); the configuration doesn't say how much the bucket holds", humanCount(AssumedBucketGB)))
	case "ecr_repository":
		return flat(fmt.Sprintf("%s GB of images stored", humanCount(AssumedECRGB)))
	case "ecr_public_repository":
		return flat(fmt.Sprintf("%s GB of images stored", humanCount(AssumedECRPublicGB)))
	case "cloudwatch_log_group":
		return flat(fmt.Sprintf("%s GB of logs ingested/month", humanCount(AssumedLogGBPerMonth)))
	case "securityhub":
		return flat(fmt.Sprintf("%s compliance checks/month (declare monthly_checks in a --usage file)", humanCount(AssumedMonthlyComplianceChecks)))
	case "config":
		return flat(fmt.Sprintf("%s configuration items/month (declare monthly_config_items in a --usage file)", humanCount(AssumedMonthlyConfigItems)))
	case "cloudtrail":
		return flat(fmt.Sprintf("%s events/month (declare monthly_events in a --usage file)", humanCount(AssumedMonthlyEvents)))
	case "efs_file_system":
		// Always the assumed size (HourlyRate's own efs_file_system case).
		return fmt.Sprintf("%s GB stored; the configuration doesn't say how much the file system holds", humanCount(AssumedFileSystemGB)), true
	case "rds_proxy":
		if len(resource.RDSProxyTargetInstanceClasses) == 0 {
			return "2 vCPUs (AWS's per-proxy minimum; the target database isn't in the configuration)", true
		}
	}
	return "", false
}

// dynamoOnDemandRates are DynamoDB's real on-demand per-request-unit rates
// (read, write), when the catalog carries them.
func (p *PriceCatalog) dynamoOnDemandRates() (read, write float64, ok bool) {
	read, ok1 := p.usageBasedPerUnitRates["dynamodb_table"]
	write, ok2 := p.usageBasedPerUnitRates["dynamodb_table_write"]
	return read, write, ok1 && ok2 && read > 0 && write > 0
}
