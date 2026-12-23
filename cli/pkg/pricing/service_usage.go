package pricing

import (
	"context"
	"fmt"
	"strings"
)

// The assumed usage volume these per-unit rates get multiplied by (to
// produce ResourceHourly's flat monthly figure) now lives in
// cost.AssumedMonthlyRequests etc. — see that constant block's doc comment
// for why: pkg/cost.PriceCatalog.UsageBasedMonthly needs the exact same
// baseline as a fallback for whichever real input (--usage file,
// --with-usage) a resource doesn't have, and pkg/cost can't import this
// package (the dependency already runs the other way).

// kinesisStreamShardHourly fetches the per-shard hourly rate for a
// PROVISIONED-mode Kinesis Data Stream, multiplied at HourlyRate time by
// the resource's real declared shard_count (model.Resource.
// KinesisStreamShardCount) — see pkg/cost.PriceCatalog.HourlyRate's
// "kinesis_stream" case.
func kinesisStreamShardHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonKinesis", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Storage-ShardHour")
	})
	if !ok {
		return 0, fmt.Errorf("Kinesis shard-hour price not found in %s", region)
	}
	return price, nil
}

// kinesisStreamOnDemandHourly fetches ON_DEMAND-mode Kinesis Data Streams'
// flat per-stream-hour base fee (confirmed against the real bulk offer
// file's "OnDemand-StreamHour" usagetype) — a genuinely different real rate
// from PROVISIONED mode's per-shard charge above, not a heuristic. Excludes
// on-demand's separate per-GB ingress/egress and extended-retention
// components, same "the flat base rate, not the full usage-metered bill"
// scope every other fixed-capacity fetcher in this file has.
func kinesisStreamOnDemandHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonKinesis", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "OnDemand-StreamHour")
	})
	if !ok {
		return 0, fmt.Errorf("Kinesis on-demand stream-hour price not found in %s", region)
	}
	return price, nil
}

// kinesisExtendedRetentionShardHourly fetches PROVISIONED-mode Kinesis Data
// Streams' extended retention addon rate (usagetype "Extended-ShardHour",
// confirmed against the real bulk offer file: $0.020 per extended
// shard-hour in us-east-1, with the product's own attributes confirming the
// real billing band this covers: "standardStorageRetentionIncluded": "1
// day", "maximumExtendedStorage": "7 days" — i.e. only the 24-168h
// retention band; beyond 168h is the separate, usage-based
// LongTermRetention-ByteHrs dimension, not modeled here since it needs real
// stored bytes, not a declared attribute).
func kinesisExtendedRetentionShardHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonKinesis", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Extended-ShardHour")
	})
	if !ok {
		return 0, fmt.Errorf("Kinesis extended retention shard-hour price not found in %s", region)
	}
	return price, nil
}

// kinesisEnhancedFanoutConsumerShardHourly fetches Enhanced Fan-Out's real
// per-consumer-shard-hour rate (usagetype "EnhancedFanoutHour", confirmed
// against the real bulk offer file: $0.015 per enhanced fan-out
// consumer-shard hour in us-east-1).
func kinesisEnhancedFanoutConsumerShardHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonKinesis", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "EnhancedFanoutHour")
	})
	if !ok {
		return 0, fmt.Errorf("Kinesis enhanced fan-out consumer-shard-hour price not found in %s", region)
	}
	return price, nil
}

// usagePerUnitRateSpecs are per-unit rates read by one usagetype each,
// keyed as stored in UsageBasedPerUnitRates (checked against the us-east-1
// offer files 2026-12-02):
//   - Kinesis Data Streams: ON_DEMAND (standard) data written $0.08/GB,
//     read with GetRecords $0.04/GB; PROVISIONED PUT payload units
//     $0.014 per million.
//   - Kinesis retention and enhanced fan-out: on-demand retention
//     $0.10/GB-month (1-7 days) and $0.023/GB-month (beyond 7 days),
//     on-demand EFO reads $0.05/GB; provisioned long-term retention
//     $0.023/GB-month storage + $0.021/GB retrieval, EFO reads $0.013/GB.
//   - MSK tiered storage (storage_mode TIERED, standard brokers): stored
//     $0.06/GB-month, data retrieval $0.0015/GB.
//   - MSK Express brokers: data written $0.01/GB, stored data
//     $0.10/GB-month. Data written has two rows under one usagetype:
//     operation Data-In (m7g brokers, a regional rate: $0.0105 in
//     mx-central-1, $0.02 in eu-west-3) and Data-In-Bundled[:m8g] (m8g
//     brokers, $0.01 in every region, checked 2026-12-22 against the
//     2026-12-07 offer files); the operation picks one.
//   - MSK Serverless: partition-hour $0.0015, data in $0.10/GB, data out
//     $0.05/GB, storage $0.10/GB-month.
//   - Gateway Load Balancer endpoints: data processed $0.0035/GB.
//   - OpenSearch: managed storage (UltraWarm, cold, OR1 remote store)
//     $0.024/GB-month; io1 provisioned IOPS $0.088 per IOPS-month.
//
// operation, when set, keeps only the rows with that operation attribute,
// for a usagetype AWS bills at more than one rate.
var usagePerUnitRateSpecs = []struct{ key, service, usageType, operation string }{
	{"kinesis_stream_ondemand_ingest", "AmazonKinesis", "OnDemand-BilledIncomingBytes", ""},
	{"kinesis_stream_ondemand_read", "AmazonKinesis", "OnDemand-BilledOutgoingBytes", ""},
	{"kinesis_stream_put_payload_unit", "AmazonKinesis", "PutRequestPayloadUnits", ""},
	{"kinesis_ondemand_extended_retention", "AmazonKinesis", "OnDemand-ExtendedRetention-ByteHrs", ""},
	{"kinesis_ondemand_long_term_retention", "AmazonKinesis", "OnDemand-LongTermRetention-ByteHrs", ""},
	{"kinesis_ondemand_efo_read", "AmazonKinesis", "OnDemand-BilledOutgoingEFOBytes", ""},
	{"kinesis_long_term_retention", "AmazonKinesis", "LongTermRetention-ByteHrs", ""},
	{"kinesis_long_term_read", "AmazonKinesis", "LongTermRetention-ReadBytes", ""},
	{"kinesis_efo_read", "AmazonKinesis", "ReadBytes", ""},
	{"msk_express_ingest", "AmazonMSK", "Express.In-Bytes", "Data-In"},
	{"msk_express_ingest_m8g", "AmazonMSK", "Express.In-Bytes", "Data-In-Bundled:m8g"},
	{"msk_tiered_storage", "AmazonMSK", "Kafka.Storage.Tiered", ""},
	{"msk_tiered_read", "AmazonMSK", "Kafka.DataRetrieval.Tiered", ""},
	{"msk_express_storage", "AmazonMSK", "Express.Storage", ""},
	{"msk_serverless_partition_hour", "AmazonMSK", "KafkaServerless-PartitionHours", ""},
	{"msk_serverless_ingest", "AmazonMSK", "KafkaServerless-In-Bytes", ""},
	{"msk_serverless_read", "AmazonMSK", "KafkaServerless-Out-Bytes", ""},
	{"msk_serverless_storage", "AmazonMSK", "KafkaServerless-StorageHours", ""},
	{"vpc_endpoint_gwlbe_data", "AmazonVPC", "VpcEndpoint-GWLBE-Bytes", ""},
	{"opensearch_managed_storage", "AmazonES", "ES:Managed-Storage", ""},
	{"opensearch_io1_iops", "AmazonES", "ES:PIOPS", ""},
}

// usagePerUnitRate fetches the rate of one usagetype in a region.
func usagePerUnitRate(ctx context.Context, bc *bulkClient, region, service, usageType, operation string) (float64, error) {
	f, err := bc.region(ctx, service, region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return regionPrefixedUsageType(p.Attributes["usagetype"], usageType) &&
			(operation == "" || p.Attributes["operation"] == operation)
	})
	if !ok {
		if operation != "" {
			return 0, fmt.Errorf("%s %s (%s) price not found in %s", service, usageType, operation, region)
		}
		return 0, fmt.Errorf("%s %s price not found in %s", service, usageType, region)
	}
	return price, nil
}

// regionPrefixedUsageType reports whether usageType is canonical itself or
// canonical behind a region-code prefix ("EU-", "USE1-", "APN1-": upper-case
// letters and digits). Stricter than hasUsageTypeSuffix, whose plain
// "-"+canonical suffix also matches a different usagetype that merely ends
// the same way: Kinesis "ReadBytes" (enhanced fan-out reads) inside
// "LongTermRetention-ReadBytes", and "LongTermRetention-ByteHrs"
// (provisioned) inside "OnDemand-LongTermRetention-ByteHrs".
func regionPrefixedUsageType(usageType, canonical string) bool {
	if usageType == canonical {
		return true
	}
	prefix, ok := strings.CutSuffix(usageType, "-"+canonical)
	if !ok || prefix == "" {
		return false
	}
	for _, r := range prefix {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// fargateTaskHourly fetches Fargate's Linux/x86 vCPU-hour and GB-hour
// rates and combines them for an assumed 0.25 vCPU / 0.5 GB task (Fargate's
// smallest supported size) running continuously — a fixed hourly rate
// given that assumed task size, used for both "ecs_service" and
// "ecs_task_definition".
func fargateTaskHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonECS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	vcpuPrice, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Fargate-vCPU-Hours:perCPU")
	})
	if !ok {
		return 0, fmt.Errorf("Fargate vCPU-hour price not found in %s", region)
	}
	gbPrice, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Fargate-GB-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Fargate GB-hour price not found in %s", region)
	}
	const assumedTaskVCPU = 0.25
	const assumedTaskGB = 0.5
	return assumedTaskVCPU*vcpuPrice + assumedTaskGB*gbPrice, nil
}

// fargateVCPUHourly and fargateGBHourly are fargateTaskHourly's raw-rate
// counterparts — the same two Fargate dimensions, but returned
// un-combined, for pkg/cost's "k8s_workload" type (a rendered Kubernetes
// manifest's real declared pod vCPU/memory, see pkg/parser/kubernetes.go),
// which needs to multiply against a real declared size instead of the
// fixed 0.25vCPU/0.5GB assumption fargateTaskHourly bakes in for
// ecs_service/ecs_task_definition/eks_fargate_profile. Deliberately two
// separate functions (and two separate GetProducts calls) rather than
// refactoring fargateTaskHourly to share a helper — fargateTaskHourly's
// three existing callers are already-shipped, already-tested pricing
// behavior this change doesn't touch at all.
func fargateVCPUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonECS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Fargate-vCPU-Hours:perCPU")
	})
	if !ok {
		return 0, fmt.Errorf("Fargate vCPU-hour price not found in %s", region)
	}
	return price, nil
}

func fargateGBHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonECS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Fargate-GB-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Fargate GB-hour price not found in %s", region)
	}
	return price, nil
}

// fargateARMVCPUHourly and fargateARMGBHourly are fargateVCPUHourly/
// fargateGBHourly's ARM64/Graviton counterparts — confirmed against the real
// AmazonECS bulk offer file as genuinely separate SKUs (usagetype suffixes
// "Fargate-ARM-vCPU-Hours:perCPU"/"Fargate-ARM-GB-Hours", ~20% cheaper than
// the Linux/x86 rate in us-east-1), not a discount applied to the same rate.
// Selected at pkg/cost.HourlyRate's "ecs_service"/"ecs_task_definition" case
// by the task's real declared runtime_platform.cpu_architecture (see
// model.Resource.ECSCPUArchitecture's doc comment).
func fargateARMVCPUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonECS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Fargate-ARM-vCPU-Hours:perCPU")
	})
	if !ok {
		return 0, fmt.Errorf("Fargate ARM vCPU-hour price not found in %s", region)
	}
	return price, nil
}

func fargateARMGBHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonECS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Fargate-ARM-GB-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Fargate ARM GB-hour price not found in %s", region)
	}
	return price, nil
}

// fargateWindowsVCPUHourly and fargateWindowsGBHourly are fargateVCPUHourly/
// fargateGBHourly's Windows counterparts — confirmed against the real
// AmazonECS bulk offer file as genuinely separate SKUs (usagetype suffixes
// "Fargate-Windows-vCPU-Hours:perCPU"/"Fargate-Windows-GB-Hours",
// operatingSystem=Windows, ~15% pricier than the Linux/x86 rate in
// us-east-1). Windows Fargate also bills a third, separate per-vCPU OS
// license fee on top of these two — see fargateWindowsOSHourly. Selected at
// pkg/cost.HourlyRate's "ecs_service"/"ecs_task_definition" case by the
// task's real declared runtime_platform.operating_system_family (see
// model.Resource.ECSOperatingSystemFamily's doc comment).
func fargateWindowsVCPUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonECS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Fargate-Windows-vCPU-Hours:perCPU")
	})
	if !ok {
		return 0, fmt.Errorf("Fargate Windows vCPU-hour price not found in %s", region)
	}
	return price, nil
}

func fargateWindowsGBHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonECS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Fargate-Windows-GB-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Fargate Windows GB-hour price not found in %s", region)
	}
	return price, nil
}

// fargateWindowsOSHourly fetches Windows Fargate's real, separate per-vCPU
// OS license fee — confirmed against the real AmazonECS bulk offer file as
// its own SKU (usagetype suffix "Fargate-Windows-OS-Hours:perCPU",
// attributes.cputype="OS License Fee", $0.046/vCPU-hr in us-east-1), on top
// of (not instead of) the Windows vCPU/GB compute rates above — a real third
// billable dimension this catalog would otherwise silently drop if only
// vCPU/GB were fetched.
func fargateWindowsOSHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonECS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Fargate-Windows-OS-Hours:perCPU")
	})
	if !ok {
		return 0, fmt.Errorf("Fargate Windows OS license fee price not found in %s", region)
	}
	return price, nil
}

// fargateEphemeralStorageGBHourly fetches Fargate's real per-GB-hour rate
// for task ephemeral storage declared above the always-free 20GB baseline
// (aws_ecs_task_definition's ephemeral_storage.size_in_gib, 21-200GiB
// range) — confirmed against the real AmazonECS bulk offer file: a single
// flat rate SKU (usagetype suffix "Fargate-EphemeralStorage-GB-Hours",
// $0.000111/GB-hr in us-east-1) with no separate free-tier price
// dimension, since AWS simply doesn't meter the free 20GB at all. See
// pkg/cost.HourlyRate's "ecs_service"/"ecs_task_definition" case for how
// this combines with resource.SizeGB.
func fargateEphemeralStorageGBHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonECS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Fargate-EphemeralStorage-GB-Hours")
	})
	if !ok {
		return 0, fmt.Errorf("Fargate ephemeral storage GB-hour price not found in %s", region)
	}
	return price, nil
}

// kinesisFirehosePerGB fetches Firehose's standard ingestion rate ($/GB,
// first tier).
func kinesisFirehosePerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonKinesisFirehose", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "BilledBytes") &&
			!strings.Contains(p.Attributes["usagetype"], "Iceberg") &&
			!strings.Contains(p.Attributes["usagetype"], "MSK") &&
			!strings.Contains(p.Attributes["usagetype"], "VendedLogs") &&
			!strings.Contains(p.Attributes["usagetype"], "KDS-no-rounding") &&
			!strings.Contains(p.Attributes["usagetype"], "DirectPUT-no-rounding")
	})
	if !ok {
		return 0, fmt.Errorf("Kinesis Firehose per-GB price not found in %s", region)
	}
	return price, nil
}

// apiGatewayPerRequest fetches API Gateway's REST API first-tier
// per-request rate.
func apiGatewayPerRequest(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonApiGateway", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ApiGatewayRequest")
	})
	if !ok {
		return 0, fmt.Errorf("API Gateway per-request price not found in %s", region)
	}
	return price, nil
}

// apiGatewayHttpPerRequest fetches API Gateway's HTTP API (v2) first-tier
// per-request rate — a real, distinct usagetype ("ApiGatewayHttpRequest")
// from REST API's "ApiGatewayRequest" above, confirmed against the real
// bulk offer file: HTTP API is $1.00/million requests in us-east-1 vs REST
// API's $3.50/million — a genuine ~3.5x difference this tool didn't
// previously distinguish (every "api_gateway" resource, REST or HTTP, was
// priced off the REST rate regardless of its real APIGatewayType).
// hasUsageTypeSuffix's exact-suffix match (not a plain strings.HasSuffix)
// is what keeps "ApiGatewayRequest" itself from also matching this call.
func apiGatewayHttpPerRequest(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonApiGateway", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ApiGatewayHttpRequest")
	})
	if !ok {
		return 0, fmt.Errorf("API Gateway HTTP API per-request price not found in %s", region)
	}
	return price, nil
}

// dataSyncPerGBPrice fetches AWS DataSync's Basic-mode per-GB-copied rate
// (task_mode's real Terraform default) — filtered on the absence of a
// "taskMode" attribute, since Enhanced mode's per-GB entries carry
// taskMode="Enhanced" and are priced differently (plus a separate
// per-task-execution charge Enhanced mode has that Basic doesn't — see
// pkg/cost.HourlyRate's "datasync_task" case for why Enhanced mode is
// deliberately left unpriced rather than approximated).
func dataSyncPerGBPrice(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSDataSync", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["taskMode"] == ""
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Transferred-Bytes")
	})
	if !ok {
		return 0, fmt.Errorf("DataSync Basic-mode per-GB price not found in %s", region)
	}
	return price, nil
}

// kinesisVideoIngestPerGB fetches Kinesis Video Streams' standard-tier
// per-GB ingestion rate (usagetype "BytesIn", operation "PutMedia") — not
// the cheaper "Warm" storage-class variant, which no Terraform attribute
// on aws_kinesis_video_stream lets this tool distinguish (see
// model.Resource.KinesisVideoStreamName's doc comment).
func kinesisVideoIngestPerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonKinesisVideo", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "BytesIn") && p.Attributes["operation"] == "PutMedia"
	})
	if !ok {
		return 0, fmt.Errorf("Kinesis Video Streams ingestion per-GB price not found in %s", region)
	}
	return price, nil
}

// kinesisVideoStoragePerGBMonth fetches Kinesis Video Streams'
// standard-tier per-GB-month storage rate (usagetype "BytesHr", operation
// "PutMedia") — same standard-tier-only scope as kinesisVideoIngestPerGB.
func kinesisVideoStoragePerGBMonth(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonKinesisVideo", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "BytesHr") && p.Attributes["operation"] == "PutMedia"
	})
	if !ok {
		return 0, fmt.Errorf("Kinesis Video Streams storage per-GB-month price not found in %s", region)
	}
	return price, nil
}

// auroraDSQLPerDPU fetches Aurora DSQL's real per-DPU rate — the region-
// scoped SKU, not the identically-priced "Global-" one (empty regionCode)
// AWS also publishes for this service.
func auroraDSQLPerDPU(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AuroraDSQL", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "DSQL-DistributedProcessingUnits")
	})
	if !ok {
		return 0, fmt.Errorf("Aurora DSQL per-DPU price not found in %s", region)
	}
	return price, nil
}

// auroraDSQLStoragePerGBMonth fetches Aurora DSQL's real per-GB-month
// storage rate.
func auroraDSQLStoragePerGBMonth(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AuroraDSQL", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "DSQL-Storage-ByteHrs")
	})
	if !ok {
		return 0, fmt.Errorf("Aurora DSQL storage per-GB-month price not found in %s", region)
	}
	return price, nil
}

// guardDutyPerEvent fetches GuardDuty's first-tier CloudTrail
// events-analyzed rate — its most broadly-applicable data source (every
// account with GuardDuty enabled analyzes CloudTrail management events).
func guardDutyPerEvent(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonGuardDuty", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "PaidEventsAnalyzed")
	})
	if !ok {
		return 0, fmt.Errorf("GuardDuty per-event price not found in %s", region)
	}
	return price, nil
}

// securityHubPerCheck fetches Security Hub's first-tier compliance-check
// rate.
func securityHubPerCheck(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSSecurityHub", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "PaidComplianceCheck")
	})
	if !ok {
		return 0, fmt.Errorf("Security Hub per-check price not found in %s", region)
	}
	return price, nil
}

// configPerItem fetches AWS Config's per-configuration-item-recorded rate.
func configPerItem(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSConfig", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CustomConfigItemRecorded")
	})
	if !ok {
		return 0, fmt.Errorf("Config per-item price not found in %s", region)
	}
	return price, nil
}

// cloudTrailPerEvent fetches CloudTrail's per-data-event-recorded rate
// (management event trails' first copy is free; data event trails --
// S3 object-level/Lambda invocation logging via event_selector/
// advanced_event_selector, the dominant real-world CloudTrail cost driver
// -- are paid from the first event, which is what this models). Confirmed
// against the real bulk offer file's product descriptions: "DataEventsRecorded"
// ($0.000001/event, "AWS CloudTrail Data Events Recorded") is the real SKU
// for that; "PaidEventsRecorded" ($0.00002/event, "AWS CloudTrail Paid
// Events Recorded" -- 20x pricier) is a different real dimension entirely
// (management events on a 2nd+ trail duplicating the same region's
// captured events, not data events at all) that this fetcher previously
// used by mistake -- a silent 20x overcharge for anyone using --usage
// file's monthly_events on a cloudtrail resource with the intended
// data-events-logging meaning.
func cloudTrailPerEvent(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSCloudTrail", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "DataEventsRecorded")
	})
	if !ok {
		return 0, fmt.Errorf("CloudTrail per-event price not found in %s", region)
	}
	return price, nil
}

// cloudFrontPerGBOut fetches CloudFront's first-tier US data-transfer-out
// rate. CloudFront is priced by geographic zone rather than AWS region, so
// the fromLocation/productFamily filter below always selects the "United
// States" zone regardless of which region's bulk file this happened to be
// read from; region is only used to pick which of AmazonCloudFront's
// per-region bulk files to download (the Bulk API still requires one, even
// though the underlying rate isn't region-scoped) — added as an explicit
// parameter here since, unlike GetProducts, the Bulk API has no equivalent
// of "just call it without a region filter."
func cloudFrontPerGBOut(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	// CloudFront's "United States" zone rate does not live in any real
	// AWS region's bulk file — confirmed this session by downloading
	// AmazonCloudFront/us-east-1 (only 5 products, all Origin
	// Shield/Lambda@Edge, no data-transfer-out pricing at all) and finding
	// the actual "US-DataTransfer-Out-Bytes"/"United States" product only
	// under the synthetic pseudo-region key "aws-other". region is kept as
	// a parameter (matching every other bulk-migrated fetcher's signature,
	// and its call site already has it in scope) but deliberately unused
	// for bc.region's region-key argument — the rate genuinely isn't
	// AWS-region-scoped, matching this function's pre-migration GetProducts
	// call, which never filtered by region either.
	f, err := bc.region(ctx, "AmazonCloudFront", "aws-other")
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["fromLocation"] == "United States" && a["productFamily"] == "Data Transfer"
	})
	filtered := make([]product, 0, len(products))
	for _, p := range products {
		if p.Attributes["usagetype"] == "US-DataTransfer-Out-Bytes" {
			filtered = append(filtered, p)
		}
	}
	price, ok := dimensionAtBeginRange(filtered, 0)
	if !ok {
		return 0, fmt.Errorf("CloudFront US data transfer out price not found")
	}
	return price, nil
}

// cloudFrontOriginShieldPerRequest fetches CloudFront Origin Shield's real
// per-request rate (usagetype suffix "Requests-OriginShield", $0.0075 per
// 10,000 requests = $0.00000075/request in us-east-1). Unlike
// cloudFrontPerGBOut above, this rate genuinely is present in each real
// AWS region's own bulk file (not only the "aws-other" pseudo-region), so
// it's fetched the same straightforward per-region way as any other
// resource.
func cloudFrontOriginShieldPerRequest(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudFront", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Requests-OriginShield")
	})
	if !ok {
		return 0, fmt.Errorf("CloudFront Origin Shield request price not found in %s", region)
	}
	return price, nil
}

// lambdaRatesUSD fetches Lambda's per-request rate and its per-GB-second
// compute rates for both architectures — x86_64 ("Lambda-GB-Second") and
// arm64/Graviton ("Lambda-GB-Second-ARM", confirmed as a distinct real
// usagetype in the bulk offer file, consistently cheaper than x86_64 at
// every tier, e.g. $0.0000133334 vs $0.0000166667/GB-s in us-east-1's first
// tier). hasUsageTypeSuffix's exact-suffix match (not a plain
// strings.HasSuffix) is what keeps the x86_64 lookup from also matching the
// "-ARM" variant.
func lambdaRatesUSD(ctx context.Context, bc *bulkClient, region string) (perRequest, perGBSecond, perGBSecondARM, perEphemeralGBSecond, perEphemeralGBSecondARM float64, err error) {
	f, err := bc.region(ctx, "AWSLambda", region)
	if err != nil {
		return 0, 0, 0, 0, 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	perRequest, ok := findProduct(products, func(p product) bool {
		// Exactly "<REGION>-Request": a suffix match also took
		// "Lambda-Managed-Instances-Request" ($0.20/M where the region's
		// real rate is $0.27/M in af-south-1) and "Global-Request" (the
		// free-tier row, $0).
		return matchesUsageTypeExact(p.Attributes["usagetype"], "Request", "Global")
	})
	if !ok {
		return 0, 0, 0, 0, 0, fmt.Errorf("Lambda per-request price not found in %s", region)
	}

	perGBSecond, ok = findProduct(products, func(p product) bool {
		return matchesUsageTypeExact(p.Attributes["usagetype"], "Lambda-GB-Second", "Global")
	})
	if !ok {
		return 0, 0, 0, 0, 0, fmt.Errorf("Lambda per-GB-second price not found in %s", region)
	}

	perGBSecondARM, ok = findProduct(products, func(p product) bool {
		return matchesUsageTypeExact(p.Attributes["usagetype"], "Lambda-GB-Second-ARM", "Global")
	})
	if !ok {
		return 0, 0, 0, 0, 0, fmt.Errorf("Lambda per-GB-second (ARM) price not found in %s", region)
	}

	// perEphemeralGBSecond/perEphemeralGBSecondARM are ephemeral_storage's
	// real, separate per-GB-second rate (usagetype "Lambda-Storage-GB-Second"/
	// "-ARM", confirmed against the real bulk offer file: $0.0000000309/GB-s
	// for both architectures in us-east-1 — a distinct SKU from compute's
	// GB-second rate above, only the amount of storage above the free 512MB
	// tier is billed, see PriceCatalog.UsageBasedMonthly's "lambda_function"
	// case).
	perEphemeralGBSecond, ok = findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Lambda-Storage-GB-Second")
	})
	if !ok {
		return 0, 0, 0, 0, 0, fmt.Errorf("Lambda ephemeral storage per-GB-second price not found in %s", region)
	}

	perEphemeralGBSecondARM, ok = findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Lambda-Storage-GB-Second-ARM")
	})
	if !ok {
		return 0, 0, 0, 0, 0, fmt.Errorf("Lambda ephemeral storage per-GB-second (ARM) price not found in %s", region)
	}

	return perRequest, perGBSecond, perGBSecondARM, perEphemeralGBSecond, perEphemeralGBSecondARM, nil
}

// sqsPerRequest fetches SQS standard queue's first-tier per-request rate.
func sqsPerRequest(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSQueueService", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["queueType"] == "Standard"
	})
	price, ok := dimensionAtBeginRange(products, 0)
	if !ok {
		return 0, fmt.Errorf("SQS per-request price not found in %s", region)
	}
	return price, nil
}

// sqsFifoPerRequest is sqsPerRequest's real, separate FIFO-queue rate
// (queueType "FIFO (first-in, first-out)") — confirmed against the real
// bulk offer file: $0.00000035/request vs Standard's $0.00000024/request in
// us-east-1, a real ~46% premium, not the same rate this catalog
// previously priced every aws_sqs_queue at regardless of its real declared
// fifo_queue. AWS's newer "Fair queue" mode (queueType "Fair", a separate,
// cheaper real SKU) isn't fetched here — confirmed against the real
// @pulumi/aws provider schema that no Terraform/Pulumi-declarable attribute
// selects it yet, so there's nothing to dispatch on.
func sqsFifoPerRequest(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AWSQueueService", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["queueType"] == "FIFO (first-in, first-out)"
	})
	price, ok := dimensionAtBeginRange(products, 0)
	if !ok {
		return 0, fmt.Errorf("SQS FIFO per-request price not found in %s", region)
	}
	return price, nil
}

// snsPerRequest fetches SNS's beyond-free-tier per-request rate.
func snsPerRequest(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonSNS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	filtered := make([]product, 0, len(products))
	for _, p := range products {
		if hasUsageTypeSuffix(p.Attributes["usagetype"], "Requests-Tier1") {
			filtered = append(filtered, p)
		}
	}
	price, ok := maxBeginRangeDimension(filtered)
	if !ok {
		return 0, fmt.Errorf("SNS per-request price not found in %s", region)
	}
	return price, nil
}

// snsFifoPerRequest is snsPerRequest's real, separate FIFO-topic rate
// (usagetype suffix "F-Request-Tier1", confirmed against the real bulk
// AmazonSNS offer file: a single flat $0.0000003/request dimension with no
// free tier — genuinely cheaper than Standard's $0.0000005/request beyond
// its free 1M/month, not the same rate this catalog previously priced every
// aws_sns_topic at regardless of its real declared fifo_topic). Only one
// dimension exists for this usagetype (begin=0, end=Inf), so
// dimensionAtBeginRange(products, 0) — not maxBeginRangeDimension, which
// snsPerRequest needs to skip Standard's separate free-tier dimension —
// resolves it directly.
func snsFifoPerRequest(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonSNS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && hasUsageTypeSuffix(a["usagetype"], "F-Request-Tier1")
	})
	price, ok := dimensionAtBeginRange(products, 0)
	if !ok {
		return 0, fmt.Errorf("SNS FIFO per-request price not found in %s", region)
	}
	return price, nil
}
