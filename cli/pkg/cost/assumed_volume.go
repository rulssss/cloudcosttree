package cost

import (
	"fmt"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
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
var assumedVolumeReasons = map[string]func() string{
	"sqs":                     assumedRequests,
	"sqs_fifo":                assumedRequests,
	"sns":                     assumedRequests,
	"sns_fifo":                assumedRequests,
	"api_gateway":             assumedRequests,
	"guardduty":               func() string { return i18n.N("%s events/month", humanCount(AssumedMonthlyEvents)) },
	"kinesis_firehose":        func() string { return i18n.N("%s GB ingested/month", humanCount(AssumedMonthlyGB)) },
	"cloudfront":              assumedTransfer,
	"cloudfront_distribution": assumedTransfer,
	"lambda_function":         func() string { return "" }, // lambdaAssumedInfo builds it
	"dynamodb_table": func() string {
		return i18n.N("baseline read/write capacity (no declared RCU/WCU, and no real on-demand usage)")
	},
}

func assumedRequests() string {
	return i18n.N("%s requests/month", humanCount(AssumedMonthlyRequests))
}

func assumedTransfer() string {
	return i18n.N("%s GB transferred/month", humanCount(AssumedMonthlyGB))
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
	describe, eligible := assumedVolumeReasons[t]
	if !eligible {
		return "", false
	}
	reason = describe()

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
		} else if _, _, ok := p.dynamoOnDemandRates(resource.TableClass); ok {
			return i18n.N("%s read and %s write request units/month (on-demand)", humanCount(AssumedMonthlyRequests), humanCount(AssumedMonthlyRequests)), true
		}
		if _, ok := p.resourceHourly["dynamodb_table"]; !ok {
			return "", false
		}
		return reason, true
	}

	if t == "lambda_function" {
		return p.lambdaAssumedInfo(resource)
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

// lambdaAssumedInfo is assumedVolumeInfo for a Lambda function. It can't key
// off UsageBasedMonthly like the other types: that prices any function that
// declares its memory (a Terraform one always does, 128 MB by default) from
// lambdaMonthly, which still assumes the invocations when no --usage entry or
// CloudWatch data gives them. Names only what the function doesn't declare.
func (p *PriceCatalog) lambdaAssumedInfo(resource model.Resource) (reason string, assumed bool) {
	if resource.DeclaredZeroUsage || resource.MonthlyUsageQuantity > 0 {
		return "", false
	}
	if _, ok := p.lambdaMonthly(resource); !ok {
		if _, ok := p.resourceHourly["lambda_function"]; !ok {
			return "", false // no rate at all: priced $0, not assumed
		}
	}
	reason = i18n.N("%s invocations/month", humanCount(AssumedMonthlyRequests))
	if resource.LambdaMemoryMB <= 0 {
		reason = i18n.N("%s, %s MB memory", reason, humanCount(AssumedLambdaMemoryGB*1024))
	}
	if resource.LambdaAvgDurationMs <= 0 {
		reason = i18n.N("%s, %s ms avg duration", reason, humanCount(AssumedLambdaAvgDurationSeconds*1000))
	}
	return reason, true
}

// fargateSpotAssumedNote discloses that a service using FARGATE_SPOT is
// priced at the on-demand Fargate rate.
const fargateSpotAssumedNote = "on-demand Fargate rates for its FARGATE_SPOT tasks: AWS's price list publishes no Fargate Spot rate, and Spot tasks are billed at a discount that varies, so they cost less than shown"

// assumedProvisionedConcurrencyMB is the memory of a function that declares
// none, for a provisioned concurrency whose function isn't known.
const assumedProvisionedConcurrencyMB = 128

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
		return i18n.N("0 invocations/month: it only runs while CloudFormation deploys the stack (a custom-resource handler)"), true
	}
	// An EC2 instance whose AMI's operating system couldn't be read
	// (model.Resource.OSAssumed) is priced at the Linux rate. Not when the
	// compute line bills nothing (stopped, or on a Dedicated Host).
	if t == "ec2" && resource.OSAssumed && resource.OS == "" && resource.OSUnsupported == "" &&
		!resource.EC2Stopped && !strings.EqualFold(strings.TrimSpace(resource.Tenancy), "host") {
		return i18n.N("Linux rates: the operating system of its AMI can't be read from the configuration (a literal AMI ID, or an image looked up outside the plan); if it runs Windows, RHEL or SUSE, set it in What-If (OS, or --os)"), true
	}
	declaredSize := resource.StoredGB > 0 || resource.DeclaredZeroUsage
	switch t {
	case "s3_bucket", "ecr_repository", "ecr_public_repository", "efs_file_system":
		if declaredSize {
			return "", false // usage file monthly_stored_gb
		}
	}
	switch t {
	case "ecs_service", "ecs_task_definition":
		// HourlyRate's flat resourceHourly fallback is Fargate's smallest
		// task (0.25 vCPU / 0.5 GB) whenever no real size was found: the
		// task definition is outside this configuration, a data source an
		// older provider doesn't expose cpu/memory for, or one that allows
		// EC2 too run by a service that doesn't declare Fargate. EC2 launch type costs nothing here (its instances
		// are priced), and a scaled-to-zero service costs nothing either.
		if resource.ECSEC2LaunchType || resource.DesiredZero {
			return "", false
		}
		// FARGATE_SPOT in the service's capacity provider strategy: AWS's
		// price list has no Fargate Spot rate (AmazonECS publishes OnDemand
		// terms only, checked 2026-12-23), so the tasks are priced at the
		// on-demand rate, with or without a real task size.
		spot := ""
		if t == "ecs_service" && resource.ECSFargateSpot {
			spot = i18n.N(fargateSpotAssumedNote)
		}
		if resource.PodVCPU > 0 || resource.PodMemoryGB > 0 {
			if spot != "" {
				return spot, true
			}
			return "", false
		}
		why := i18n.N("no single Fargate cpu/memory could be read for the task definition it runs (it's outside this configuration, its task_definition can pick more than one, or it allows EC2 too and the service doesn't declare Fargate with its launch type or capacity provider strategy)")
		if t == "ecs_task_definition" {
			why = i18n.N("its cpu/memory aren't declared, or it isn't FARGATE-only")
		}
		size := i18n.N("the smallest Fargate task size (0.25 vCPU / 0.5 GB per task): %s; set the real size in What-If (Task vCPU / Task memory, or --ecs-vcpu / --ecs-memory)", why)
		if spot != "" {
			size = i18n.N("%s; %s", size, spot)
		}
		return flat(size)
	case "s3_bucket":
		return flat(i18n.N("%s GB stored (S3 Standard); the configuration doesn't say how much the bucket holds (declare monthly_stored_gb in a --usage file)", humanCount(AssumedBucketGB)))
	case "ecr_repository":
		return flat(i18n.N("%s GB of images stored (declare monthly_stored_gb in a --usage file)", humanCount(AssumedECRGB)))
	case "ecr_public_repository":
		return flat(i18n.N("%s GB of images stored (declare monthly_stored_gb in a --usage file)", humanCount(AssumedECRPublicGB)))
	case "cloudwatch_log_group":
		return flat(i18n.N("%s GB of logs ingested/month", humanCount(AssumedLogGBPerMonth)))
	case "securityhub":
		return flat(i18n.N("%s compliance checks/month (declare monthly_checks in a --usage file)", humanCount(AssumedMonthlyComplianceChecks)))
	case "config":
		return flat(i18n.N("%s configuration items/month (declare monthly_config_items in a --usage file)", humanCount(AssumedMonthlyConfigItems)))
	case "cloudtrail":
		return flat(i18n.N("%s events/month (declare monthly_events in a --usage file)", humanCount(AssumedMonthlyEvents)))
	case "efs_file_system":
		// Always the assumed size (HourlyRate's own efs_file_system case).
		return i18n.N("%s GB stored; the configuration doesn't say how much the file system holds (declare monthly_stored_gb in a --usage file)", humanCount(AssumedFileSystemGB)), true
	case "route53_health_check":
		if resource.Route53HealthCheckEndpoint == "" {
			return i18n.N("an endpoint in AWS; one outside AWS costs more (declare endpoint: non_aws in a --usage file)"), true
		}
	case "msk_cluster":
		if resource.MSKStorageMode == "TIERED" && resource.MSKTieredStoredGB <= 0 && resource.MSKTieredReadGB <= 0 && !resource.DeclaredZeroUsage {
			return i18n.N("no charge for tiered storage: AWS bills the GB kept in the low-cost tier and the GB read back from it (declare monthly_tiered_stored_gb and monthly_tiered_read_gb in a --usage file)"), true
		}
	case "kinesis_stream":
		if note := kinesisRetentionNote(resource); note != "" {
			return note, true
		}
	case "opensearch_domain", "opensearch_domain_master", "opensearch_domain_warm":
		var notes []string
		if n := openSearchExtendedSupportNote(resource.OpenSearchEngineVersion); n != "" {
			notes = append(notes, n)
		}
		if t == "opensearch_domain" && strings.EqualFold(resource.VolumeType, "gp3") && (resource.OpenSearchIOPS > 0 || resource.OpenSearchThroughput > 0) {
			notes = append(notes, i18n.N("no charge for the declared gp3 IOPS/throughput: AWS bills what exceeds the amount included with storage but doesn't publish how much OpenSearch includes"))
		}
		if len(notes) > 0 {
			reason := notes[0]
			for _, n := range notes[1:] {
				reason = i18n.N("%s; %s", reason, n)
			}
			return reason, true
		}
	case "rds", "rds_cluster", "rds_cluster_instance", "elasticache_cluster":
		if note := dbExtendedSupportNote(resource); note != "" {
			return note, true
		}
	case "lambda_provisioned_concurrency_config":
		if resource.LambdaMemoryMB <= 0 {
			return i18n.N("%d MB of memory per execution (Lambda's default): the function it is for isn't in the configuration, or its memory isn't known", assumedProvisionedConcurrencyMB), true
		}
	case "rds_proxy":
		if len(resource.RDSProxyTargetInstanceClasses) == 0 {
			return i18n.N("2 vCPUs (AWS's per-proxy minimum; the target database isn't in the configuration)"), true
		}
	}
	return "", false
}

// dynamoOnDemandRates are DynamoDB's real on-demand per-request-unit rates
// (read, write) for the table's class, when the catalog carries them.
// Standard-Infrequent-Access has its own, higher request rates.
func (p *PriceCatalog) dynamoOnDemandRates(tableClass string) (read, write float64, ok bool) {
	key := "dynamodb_table"
	switch dynamoTableClass(tableClass) {
	case "standard":
	case "standard-infrequent-access":
		key = "dynamodb_table_ia"
	default:
		return 0, 0, false
	}
	read, ok1 := p.usageBasedPerUnitRates[key]
	write, ok2 := p.usageBasedPerUnitRates[key+"_write"]
	return read, write, ok1 && ok2 && read > 0 && write > 0
}

// dynamoTableClass normalizes a declared table_class to the catalog's key:
// "" means STANDARD (AWS's default); AWS's enum is underscore-separated
// ("STANDARD_INFREQUENT_ACCESS"), the catalog's keys hyphenated.
func dynamoTableClass(declared string) string {
	c := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(declared)), "_", "-")
	if c == "" {
		return "standard"
	}
	return c
}

// DynamoOnDemandReadRate is the on-demand $ per read request unit for a
// table class ("" / STANDARD or STANDARD_INFREQUENT_ACCESS), from the
// catalog; ok is false when the catalog doesn't carry it.
func (p *PriceCatalog) DynamoOnDemandReadRate(tableClass string) (float64, bool) {
	read, _, ok := p.dynamoOnDemandRates(tableClass)
	return read, ok
}
