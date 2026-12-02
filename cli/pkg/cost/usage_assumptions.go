package cost

// The constants below document the usage baseline assumed for every AWS
// service billed purely by request/GB/event, with no fixed capacity charge
// at all (lambda_function, sqs, sns, api_gateway, cloudfront, guardduty,
// securityhub, config, cloudtrail, kinesis_firehose): a modest
// small-service volume, applied consistently across all of them. The
// per-unit rate multiplied by this baseline is always a real AWS price
// (see pkg/pricing/service_usage.go's fetchers); only the volume itself is
// an assumption.
//
// Exported (and living in pkg/cost rather than pkg/pricing, which depends
// on this package and not the reverse) so both the catalog generator
// (pkg/pricing/region.go, which bakes the assumed volume into
// ResourceHourly's flat monthly figure) and PriceCatalog.UsageBasedMonthly
// (which falls back to this same baseline for whichever inputs a --usage
// file or --with-usage didn't override) compute from one shared number —
// the same role HoursPerMonth already plays for every hourly-to-monthly
// conversion in this package and pkg/pricing alike.
const (
	AssumedMonthlyRequests         = 1_000_000 // Lambda invocations, SQS/SNS/API Gateway requests
	AssumedMonthlyGB               = 1.0       // Kinesis Firehose ingested, CloudFront data transferred
	AssumedMonthlyEvents           = 100_000   // GuardDuty/CloudTrail events analyzed/recorded
	AssumedMonthlyConfigItems      = 100       // AWS Config configuration items recorded
	AssumedMonthlyComplianceChecks = 1_000     // Security Hub compliance checks

	// AssumedFileSystemGB is EFS's assumed stored capacity — no Terraform/
	// CloudFormation/Pulumi attribute expresses expected data volume ahead
	// of time (storage is genuinely usage-driven, same reasoning as
	// AssumedMonthlyGB above), so this is used both to bake a flat
	// ResourceHourly["efs_file_system"] figure at catalog-generation time
	// and, at analyze time, by HourlyRate's own "efs_file_system" case
	// (which additionally selects the real storage-class rate and adds any
	// real Provisioned Throughput surcharge on top of this same assumed
	// size — see model.Resource.EFSOneZone/EFSProvisionedThroughputMibps).
	AssumedFileSystemGB = 10.0

	// The flat fallbacks below are baked by pkg/pricing (region.go) into
	// resource_hourly for types whose stored/ingested amount no IaC
	// attribute declares; kept here so the report can disclose them (see
	// assumedSizeInfo). pkg/pricing's tests pin them to the generator's own
	// constants.
	AssumedBucketGB      = 10.0 // S3 bucket (Terraform/CloudFormation s3_bucket)
	AssumedECRGB         = 10.0 // ECR repository
	AssumedECRPublicGB   = 10.0 // ECR Public repository
	AssumedLogGBPerMonth = 1.0  // CloudWatch log group ingestion

	// AssumedS3ObjectCount is S3 Intelligent-Tiering's assumed real object
	// count — same reasoning as AssumedFileSystemGB: the real
	// Monitoring-Automation-INT fee (confirmed against the real AmazonS3
	// bulk offer file: $0.0025 per 1,000 objects/month) is billed per real
	// object count, and no Terraform/CloudFormation/Pulumi attribute
	// expresses a bucket's expected object count ahead of time. Used by
	// HourlyRate's "s3" case when the resource's real declared storage
	// class is intelligent_tiering.
	AssumedS3ObjectCount = 10_000.0

	// AssumedLambdaMemoryGB/AssumedLambdaAvgDurationSeconds are Lambda's
	// two assumed-workload dimensions (AWS bills Lambda by memory ×
	// duration, not request count alone) — 256MB/300ms, a modest default.
	AssumedLambdaMemoryGB           = 0.25
	AssumedLambdaAvgDurationSeconds = 0.3
	// AssumedLambdaGBSeconds combines all three assumptions into the
	// total monthly GB-seconds pkg/pricing's catalog generator bakes into
	// ResourceHourly["lambda_function"].
	AssumedLambdaGBSeconds = float64(AssumedMonthlyRequests) * AssumedLambdaMemoryGB * AssumedLambdaAvgDurationSeconds
)
