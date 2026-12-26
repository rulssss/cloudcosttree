package cost

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateLambdaUnaffectedByRealMemoryWithoutCatalogSupport builds a
// catalog fixture with no usage_based_per_unit_rates/lambda_per_gb_second_usd
// (deliberately, not the repo's real bundled catalog — that one is expected
// to gain real Lambda support over time as update-prices/generate-prices
// runs for real, which would make this test's premise go stale if it
// depended on the live file) — confirming a Lambda resource with a real
// LambdaMemoryMB set still produces exactly the same figure as one with no
// override at all: HourlyRate must fall back to the flat
// resourceHourly["lambda_function"] figure whenever the catalog lacks the
// raw rate, regardless of what the resource itself declares.
func TestHourlyRateLambdaUnaffectedByRealMemoryWithoutCatalogSupport(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"lambda_function": 0.05},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	plain := model.Resource{Type: "lambda_function"}
	withMemory := model.Resource{Type: "lambda_function", LambdaMemoryMB: 3008}

	plainRate, err := catalog.HourlyRate(plain)
	if err != nil {
		t.Fatalf("HourlyRate(plain): %v", err)
	}
	memoryRate, err := catalog.HourlyRate(withMemory)
	if err != nil {
		t.Fatalf("HourlyRate(withMemory): %v", err)
	}
	if plainRate != memoryRate {
		t.Errorf("plainRate = %v, memoryRate = %v, want equal (catalog has no raw Lambda rate yet, so LambdaMemoryMB must be inert)", plainRate, memoryRate)
	}
}

// TestHourlyRateLambdaWithRealCatalogSupport builds a catalog (via the real
// JSON-loading path, not a struct literal) that does have the raw Lambda
// rate, confirming HourlyRate's new lambda_function branch actually wires
// UsageBasedMonthly's output through (monthly -> hourly conversion
// included), rather than only being exercised at the unit level.
func TestHourlyRateLambdaWithRealCatalogSupport(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"lambda_function": 0.05},
      "usage_based_per_unit_rates": {"lambda_function": 0.0000002},
      "lambda_per_gb_second_usd": 0.0000166667,
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	plain := model.Resource{Type: "lambda_function"}
	withMemory := model.Resource{Type: "lambda_function", LambdaMemoryMB: 1024}

	plainRate, err := catalog.HourlyRate(plain)
	if err != nil {
		t.Fatalf("HourlyRate(plain): %v", err)
	}
	if plainRate != 0.05 {
		t.Errorf("plainRate = %v, want the flat resource_hourly figure 0.05 (no override set)", plainRate)
	}

	memoryRate, err := catalog.HourlyRate(withMemory)
	if err != nil {
		t.Fatalf("HourlyRate(withMemory): %v", err)
	}
	if memoryRate == plainRate {
		t.Error("memoryRate == plainRate, want a different (usage-based) figure now that the catalog supports it and LambdaMemoryMB is set")
	}
	wantGBSeconds := float64(AssumedMonthlyRequests) * 1.0 * AssumedLambdaAvgDurationSeconds // 1024MB = 1GB
	wantMonthly := float64(AssumedMonthlyRequests)*0.0000002 + wantGBSeconds*0.0000166667
	wantHourly := wantMonthly / HoursPerMonth
	if diff := memoryRate - wantHourly; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("memoryRate = %v, want %v", memoryRate, wantHourly)
	}
}

// TestHourlyRateCloudWatchAlarmIsNotFree loads the repo's real bundled
// catalog and confirms cloudwatch_metric_alarm prices at a real, nonzero
// rate — regression coverage for a bug where the catalog's resource_hourly
// key didn't match the type's actual normalized name
// (aws_cloudwatch_metric_alarm normalizes to "cloudwatch_metric_alarm", but
// the catalog fetcher stored it under "cloudwatch_metric"). That mismatch
// produced no error — HourlyRate's generic fallback silently returns 0 for
// any resourceHourly key it can't find, indistinguishable from a resource
// this tool intentionally prices as free.
func TestHourlyRateCloudWatchAlarmIsNotFree(t *testing.T) {
	path := filepath.Join("..", "..", "..", "data", "prices.json")
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "cloudwatch_metric_alarm"})
	if err != nil {
		t.Fatalf("HourlyRate(cloudwatch_metric_alarm): %v", err)
	}
	if rate <= 0 {
		t.Errorf("HourlyRate(cloudwatch_metric_alarm) = %v, want > 0 (this type has a real AWS rate in the catalog)", rate)
	}
}

// TestHourlyRateVPCEndpointDispatchesByRealType loads the repo's real
// bundled catalog and confirms a vpc_endpoint's rate depends on its real
// declared vpc_endpoint_type — Round 7 sweep regression coverage for a bug
// where every vpc_endpoint (Gateway, Interface, GatewayLoadBalancer,
// Resource alike) was charged the exact same flat Interface/PrivateLink
// rate regardless of type, because the parsers discarded vpc_endpoint_type
// entirely. Gateway endpoints (S3/DynamoDB, and Terraform/CloudFormation's
// real default for an unset vpc_endpoint_type) have no billing SKU
// whatsoever and must price at a genuine $0; the other three types each
// have their own real nonzero rate.
func TestHourlyRateVPCEndpointDispatchesByRealType(t *testing.T) {
	path := filepath.Join("..", "..", "..", "data", "prices.json")
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	gatewayRate, err := catalog.HourlyRate(model.Resource{Type: "vpc_endpoint", VpcEndpointType: "Gateway"})
	if err != nil {
		t.Fatalf("HourlyRate(Gateway): %v", err)
	}
	if gatewayRate != 0 {
		t.Errorf("HourlyRate(Gateway) = %v, want exactly 0 (no real SKU exists for Gateway endpoints)", gatewayRate)
	}

	unsetTypeRate, err := catalog.HourlyRate(model.Resource{Type: "vpc_endpoint"})
	if err != nil {
		t.Fatalf("HourlyRate(unset vpc_endpoint_type): %v", err)
	}
	if unsetTypeRate != 0 {
		t.Errorf("HourlyRate(unset vpc_endpoint_type) = %v, want exactly 0 (Terraform/CloudFormation both default to Gateway)", unsetTypeRate)
	}

	for _, endpointType := range []string{"Interface", "GatewayLoadBalancer", "Resource"} {
		rate, err := catalog.HourlyRate(model.Resource{Type: "vpc_endpoint", VpcEndpointType: endpointType})
		if err != nil {
			t.Errorf("HourlyRate(%s): %v", endpointType, err)
			continue
		}
		if rate <= 0 {
			t.Errorf("HourlyRate(%s) = %v, want > 0 (this type has a real AWS rate in the catalog)", endpointType, rate)
		}
	}
}

// TestHourlyRateAuroraClusterInstancePricesFromAuroraRates loads the repo's
// real bundled catalog and confirms an rds_cluster_instance (Aurora's actual
// compute node) prices from Aurora's own per-node rate table — which round
// 44 established is genuinely ~1.1-1.2x a plain RDS instance of the same
// class, with I/O-Optimized a further +30% on top. (It must still be
// priced at all — the original regression this covers was a $0.)
func TestHourlyRateAuroraClusterInstancePricesFromAuroraRates(t *testing.T) {
	path := filepath.Join("..", "..", "..", "data", "prices.json")
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	standard, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.r5.large"})
	if err != nil {
		t.Fatalf("HourlyRate(rds_cluster_instance): %v", err)
	}
	rdsRate, err := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.r5.large"})
	if err != nil {
		t.Fatalf("HourlyRate(rds): %v", err)
	}
	if standard <= rdsRate {
		t.Errorf("Aurora db.r5.large = %v, plain RDS = %v — want Aurora strictly higher (its own per-node rate, ~1.2x)", standard, rdsRate)
	}
	if ratio := standard / rdsRate; ratio > 1.35 {
		t.Errorf("Aurora/RDS ratio = %v, want ~1.1-1.25 (a modest premium, not a whole tier)", ratio)
	}

	// I/O-Optimized (owning cluster storage_type "aurora-iopt1") is a
	// uniform ~+30% over Aurora Standard.
	ioOpt, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.r5.large", ClusterStorageType: "aurora-iopt1"})
	if err != nil {
		t.Fatalf("HourlyRate(rds_cluster_instance iopt1): %v", err)
	}
	if r := ioOpt / standard; r < 1.28 || r > 1.32 {
		t.Errorf("I/O-Optimized / Standard ratio = %v, want ~1.30", r)
	}
}

// TestHourlyRateDynamoDBAddsGSICapacityOnTopOfTable is a regression test for
// GSI write/read amplification: before DynamoGSIRCU/DynamoGSIWCU existed,
// HourlyRate only ever priced a provisioned table's own read_capacity/
// write_capacity, silently ignoring every global_secondary_index's own
// provisioned throughput — understating the real bill (and the on-demand
// savings estimate) for any table with indexes, since GSIs are billed on
// top of the table's capacity, not folded into it.
func TestHourlyRateDynamoDBAddsGSICapacityOnTopOfTable(t *testing.T) {
	path := filepath.Join("..", "..", "..", "data", "prices.json")
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	noCapacity := model.Resource{Type: "dynamodb_table", DynamoMode: "provisioned"}
	tableOnly := model.Resource{Type: "dynamodb_table", DynamoMode: "provisioned", DynamoRCU: 10, DynamoWCU: 5}
	withGSI := model.Resource{
		Type: "dynamodb_table", DynamoMode: "provisioned", DynamoRCU: 10, DynamoWCU: 5,
		DynamoGSIRCU: 10, DynamoGSIWCU: 5,
	}

	zeroRate, err := catalog.HourlyRate(noCapacity)
	if err != nil {
		t.Fatalf("HourlyRate(noCapacity): %v", err)
	}
	// noCapacity (no real RCU/WCU/GSI declared at all) must still fall back
	// to the flat assumed-baseline heuristic, same posture as every other
	// usage-based type — it must not silently price at $0.
	if zeroRate <= 0 {
		t.Fatalf("HourlyRate(noCapacity) = %v, want > 0 (flat assumed-baseline fallback)", zeroRate)
	}

	baseRate, err := catalog.HourlyRate(tableOnly)
	if err != nil {
		t.Fatalf("HourlyRate(tableOnly): %v", err)
	}
	withGSIRate, err := catalog.HourlyRate(withGSI)
	if err != nil {
		t.Fatalf("HourlyRate(withGSI): %v", err)
	}

	// Once real RCU/WCU is declared, the flat assumed-baseline heuristic
	// must NOT also be added on top (a confirmed real double-charge this
	// was a regression test for) — so tableOnly's whole rate is purely its
	// own RCU/WCU cost, and the GSI (which duplicates the table's own
	// RCU/WCU exactly) must add exactly that same amount again on top,
	// doubling the total.
	if baseRate <= 0 {
		t.Fatalf("tableOnly's rate = %v, want > 0", baseRate)
	}
	gsiDelta := withGSIRate - baseRate
	if math.Abs(gsiDelta-baseRate) > 1e-9 {
		t.Errorf("GSI delta = %v, want %v (equal to the table's own RCU/WCU cost — the GSI duplicates it exactly, doubling the total)", gsiDelta, baseRate)
	}
}

// TestHourlyRateDynamoDBTableClassAcceptsRealUnderscoredEnum is a
// regression test for a real, silently-unpriced bug: Terraform,
// CloudFormation, and Pulumi all parse table_class verbatim as AWS's own
// enum value, which is underscore-separated ("STANDARD_INFREQUENT_ACCESS"),
// while the price catalog's class keys are hyphenated
// ("standard-infrequent-access") -- an unnormalized lookup made every real
// STANDARD_INFREQUENT_ACCESS table hit the "unsupported dynamo table-class"
// error path and render as "[Not available]" instead of being priced at its
// real Standard-IA rates.
func TestHourlyRateDynamoDBTableClassAcceptsRealUnderscoredEnum(t *testing.T) {
	catalog := &PriceCatalog{
		dynamoRCUPricePerUnitMonthly:   10,
		dynamoWCUPricePerUnitMonthly:   10,
		dynamoIARCUPricePerUnitMonthly: 12.3,
		dynamoIAWCUPricePerUnitMonthly: 12.46,
	}

	resource := model.Resource{
		Type:       "dynamodb_table",
		DynamoMode: "provisioned",
		DynamoRCU:  10,
		DynamoWCU:  10,
		TableClass: "STANDARD_INFREQUENT_ACCESS",
	}

	rate, err := catalog.HourlyRate(resource)
	if err != nil {
		t.Fatalf("HourlyRate() = error %v, want a priced rate (real AWS table_class enum must resolve)", err)
	}
	want := monthlyToHourly(10*12.3 + 10*12.46)
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (RCU+WCU at the Standard-IA rates)", rate, want)
	}
}

// TestHourlyRateDynamoDBReplicatedWriteCapacityAddsRWCUPerReplica is a
// regression test for Global Tables' replicated write capacity: a
// DynamoReplicaCount > 0 must add resource.DynamoWCU worth of rWCU cost
// *per replica region*, on top of (not instead of) the table's own base
// WCU — and, per the "watch out for double-multiplying Count" caveat, this
// must not itself be re-multiplied by resourceCount's generic
// hourly *= resource.Count at the end (DynamoReplicaCount is an
// independent dimension, exercised here with Count left unset/1 so any
// accidental extra multiplication would still show up as a wrong ratio).
func TestHourlyRateDynamoDBReplicatedWriteCapacityAddsRWCUPerReplica(t *testing.T) {
	catalog := &PriceCatalog{
		dynamoWCUPricePerUnitMonthly:  10,
		dynamoRWCUPricePerUnitMonthly: 10,
	}

	noReplicas := model.Resource{Type: "dynamodb_table", DynamoMode: "provisioned", DynamoWCU: 5}
	twoReplicas := model.Resource{Type: "dynamodb_table", DynamoMode: "provisioned", DynamoWCU: 5, DynamoReplicaCount: 2}

	baseRate, err := catalog.HourlyRate(noReplicas)
	if err != nil {
		t.Fatalf("HourlyRate(noReplicas): %v", err)
	}
	withReplicasRate, err := catalog.HourlyRate(twoReplicas)
	if err != nil {
		t.Fatalf("HourlyRate(twoReplicas): %v", err)
	}

	wcuDelta := monthlyToHourly(5 * 10)
	if diff := baseRate - wcuDelta; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("baseRate = %v, want %v (just the base WCU, no replicas)", baseRate, wcuDelta)
	}
	rwcuDelta := withReplicasRate - baseRate
	wantRWCUDelta := monthlyToHourly(5 * 2 * 10) // DynamoWCU * DynamoReplicaCount * rate
	if diff := rwcuDelta - wantRWCUDelta; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rWCU delta = %v, want %v (5 WCU x 2 replicas x rate)", rwcuDelta, wantRWCUDelta)
	}
}

// TestHourlyRateVerifiedAccessEndpointUsesEndpointTypeSpecificRate confirms
// the HTTP and non-HTTP Verified Access endpoint types resolve to their own
// distinct resourceHourly catalog entries (set by the parser via
// resource.Type, not a dedicated field — see parser.go's
// aws_verifiedaccess_endpoint case).
func TestHourlyRateVerifiedAccessEndpointUsesEndpointTypeSpecificRate(t *testing.T) {
	catalog := &PriceCatalog{
		resourceHourly: map[string]float64{
			"verifiedaccess_endpoint":          0.27,
			"verifiedaccess_endpoint_non_http": 0.20,
		},
	}

	http, err := catalog.HourlyRate(model.Resource{Type: "verifiedaccess_endpoint"})
	if err != nil {
		t.Fatalf("HourlyRate(verifiedaccess_endpoint): %v", err)
	}
	if http != 0.27 {
		t.Errorf("http rate = %v, want 0.27", http)
	}

	nonHTTP, err := catalog.HourlyRate(model.Resource{Type: "verifiedaccess_endpoint_non_http"})
	if err != nil {
		t.Fatalf("HourlyRate(verifiedaccess_endpoint_non_http): %v", err)
	}
	if nonHTTP != 0.20 {
		t.Errorf("non-HTTP rate = %v, want 0.20", nonHTTP)
	}
}

func TestHourlyRateVpcLatticeServiceUsesFlatResourceHourly(t *testing.T) {
	catalog := &PriceCatalog{resourceHourly: map[string]float64{"vpclattice_service": 0.025}}

	rate, err := catalog.HourlyRate(model.Resource{Type: "vpclattice_service"})
	if err != nil {
		t.Fatalf("HourlyRate(vpclattice_service): %v", err)
	}
	if rate != 0.025 {
		t.Errorf("rate = %v, want 0.025", rate)
	}
}

// TestHourlyRateDataSyncTaskUnpricedWithoutUsage confirms datasync_task
// (a usage-only type with no resourceHourly heuristic fallback — see
// usageOnlyNoFallbackTypes) returns ErrUnpriced, not a silent $0, when no
// real MonthlyUsageQuantity is set (no --usage file, no --with-usage data).
func TestHourlyRateDataSyncTaskUnpricedWithoutUsage(t *testing.T) {
	catalog := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{"datasync_task": 0.0125}}

	_, err := catalog.HourlyRate(model.Resource{Type: "datasync_task"})
	if !errors.Is(err, ErrUnpriced) {
		t.Fatalf("HourlyRate(datasync_task, no usage) err = %v, want ErrUnpriced", err)
	}
}

// TestHourlyRateDataSyncTaskPricedFromRealUsage confirms Basic-mode
// datasync_task prices correctly once a real MonthlyUsageQuantity (GB
// transferred) is set, e.g. by --with-usage's CloudWatch BytesTransferred.
func TestHourlyRateDataSyncTaskPricedFromRealUsage(t *testing.T) {
	catalog := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{"datasync_task": 0.0125}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "datasync_task", MonthlyUsageQuantity: 1000})
	if err != nil {
		t.Fatalf("HourlyRate(datasync_task, 1000GB): %v", err)
	}
	want := monthlyToHourly(1000 * 0.0125)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (1000GB x $0.0125/GB)", hourly, want)
	}
}

// TestHourlyRateDataSyncEnhancedModeAlwaysUnpriced confirms Enhanced mode
// stays unpriced even with real usage data set — its per-task-execution
// charge isn't modeled, so pricing it as Basic mode would understate the
// real bill (see HourlyRate's "datasync_task" case comment).
func TestHourlyRateDataSyncEnhancedModeAlwaysUnpriced(t *testing.T) {
	catalog := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{"datasync_task": 0.0125}}

	_, err := catalog.HourlyRate(model.Resource{Type: "datasync_task", DataSyncTaskMode: "ENHANCED", MonthlyUsageQuantity: 1000})
	if !errors.Is(err, ErrUnpriced) {
		t.Fatalf("HourlyRate(datasync_task Enhanced, with usage data) err = %v, want ErrUnpriced", err)
	}
}

// TestHourlyRateKinesisVideoStreamCombinesIngestAndStorage confirms the
// two-rate formula: ingestion is priced directly from MonthlyUsageQuantity,
// and storage is *derived* (ingestion-per-hour x retention hours), not a
// separate usage input.
func TestHourlyRateKinesisVideoStreamCombinesIngestAndStorage(t *testing.T) {
	catalog := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{
		"kinesis_video_stream":         0.0085,
		"kinesis_video_stream_storage": 0.023,
	}}

	// 730 GB/month ingested (1 GB/hour average, HoursPerMonth=730), 24h
	// retention -> avg stored = 1GB/hr x 24h = 24GB.
	r := model.Resource{Type: "kinesis_video_stream", MonthlyUsageQuantity: HoursPerMonth, KinesisVideoRetentionHours: 24}

	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	wantIngest := HoursPerMonth * 0.0085
	wantStorage := 24 * 0.023
	want := monthlyToHourly(wantIngest + wantStorage)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (ingest %v + storage %v)", hourly, want, wantIngest, wantStorage)
	}
}

// TestHourlyRateKinesisVideoStreamZeroRetentionMeansNoStorageCost confirms
// the real AWS edge case where data_retention_in_hours=0 (Terraform's own
// default) means the stream doesn't persist data at all -- storage cost
// should be exactly $0, not an error.
func TestHourlyRateKinesisVideoStreamZeroRetentionMeansNoStorageCost(t *testing.T) {
	catalog := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{
		"kinesis_video_stream":         0.0085,
		"kinesis_video_stream_storage": 0.023,
	}}

	r := model.Resource{Type: "kinesis_video_stream", MonthlyUsageQuantity: 1000, KinesisVideoRetentionHours: 0}

	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(1000 * 0.0085)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (ingestion only, zero storage)", hourly, want)
	}
}

func TestHourlyRateKinesisVideoStreamUnpricedWithoutUsage(t *testing.T) {
	catalog := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{
		"kinesis_video_stream":         0.0085,
		"kinesis_video_stream_storage": 0.023,
	}}

	_, err := catalog.HourlyRate(model.Resource{Type: "kinesis_video_stream"})
	if !errors.Is(err, ErrUnpriced) {
		t.Fatalf("HourlyRate err = %v, want ErrUnpriced", err)
	}
}

func TestHourlyRateAuroraDSQLComputeOnlyWithoutStorage(t *testing.T) {
	catalog := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{
		"aurora_dsql_cluster": 0.000008,
	}}

	// No AuroraDSQLStorageGB set (e.g. a --usage-file-declared DPU figure
	// with no live --with-usage data) -- must still price the compute
	// side, storage silently contributing $0, not an error.
	hourly, err := catalog.HourlyRate(model.Resource{Type: "aurora_dsql_cluster", MonthlyUsageQuantity: 10_000_000})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(10_000_000 * 0.000008)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (compute only)", hourly, want)
	}
}

func TestHourlyRateAuroraDSQLAddsStorageWhenPresent(t *testing.T) {
	catalog := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{
		"aurora_dsql_cluster":         0.000008,
		"aurora_dsql_cluster_storage": 0.33,
	}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "aurora_dsql_cluster", MonthlyUsageQuantity: 10_000_000, AuroraDSQLStorageGB: 50})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(10_000_000*0.000008 + 50*0.33)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (compute + storage)", hourly, want)
	}
}

func TestHourlyRateAuroraDSQLUnpricedWithoutUsage(t *testing.T) {
	catalog := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{
		"aurora_dsql_cluster":         0.000008,
		"aurora_dsql_cluster_storage": 0.33,
	}}

	_, err := catalog.HourlyRate(model.Resource{Type: "aurora_dsql_cluster"})
	if !errors.Is(err, ErrUnpriced) {
		t.Fatalf("HourlyRate err = %v, want ErrUnpriced", err)
	}
}

// TestHourlyRateKinesisFirehoseKDSSourcedIsFree is a regression test for a
// real pre-existing pricing bug this fix corrects: before
// KinesisFirehoseSourceType existed, every kinesis_firehose resource got
// the same flat assumed-volume heuristic regardless of its real source —
// overcharging a KDS-sourced stream, which AWS doesn't separately bill for
// ingestion at all (that data is already billed via the source Kinesis
// Data Stream).
func TestHourlyRateKinesisFirehoseKDSSourcedIsFree(t *testing.T) {
	catalog := &PriceCatalog{resourceHourly: map[string]float64{"kinesis_firehose": 0.05}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "kinesis_firehose", KinesisFirehoseSourceType: "KDS"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0 {
		t.Errorf("hourly = %v, want 0 (KDS-sourced Firehose has no ingestion charge of its own)", hourly)
	}
}

// TestHourlyRateKinesisFirehoseDirectPUTKeepsHeuristicFallback confirms
// the fix above doesn't regress the common case: a Direct-PUT-sourced
// stream (no source type declared) still gets the existing flat heuristic
// when no real usage data is set.
func TestHourlyRateKinesisFirehoseDirectPUTKeepsHeuristicFallback(t *testing.T) {
	catalog := &PriceCatalog{resourceHourly: map[string]float64{"kinesis_firehose": 0.05}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "kinesis_firehose"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.05 {
		t.Errorf("hourly = %v, want 0.05 (unchanged heuristic fallback)", hourly)
	}
}

// TestHourlyRateKinesisStreamProvisionedMultipliesRealShardCount confirms
// the shard-count-aware fix: PROVISIONED mode multiplies the real per-shard
// rate by the real declared shard_count, not the old flat "assume 1 shard"
// heuristic.
func TestHourlyRateKinesisStreamProvisionedMultipliesRealShardCount(t *testing.T) {
	catalog := &PriceCatalog{resourceHourly: map[string]float64{"kinesis_stream": 0.015, "kinesis_stream_ondemand": 0.04}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "kinesis_stream", KinesisStreamShardCount: 5})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.075 {
		t.Errorf("hourly = %v, want 0.075 (5 shards x 0.015/shard-hour)", hourly)
	}
}

// TestHourlyRateKinesisStreamProvisionedDefaultsToOneShard confirms a
// missing/zero shard_count (shouldn't happen for a real PROVISIONED
// stream, but guards against an unparsed value) falls back to 1 shard
// rather than pricing at $0.
func TestHourlyRateKinesisStreamProvisionedDefaultsToOneShard(t *testing.T) {
	catalog := &PriceCatalog{resourceHourly: map[string]float64{"kinesis_stream": 0.015}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "kinesis_stream"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.015 {
		t.Errorf("hourly = %v, want 0.015 (defaults to 1 shard)", hourly)
	}
}

// TestHourlyRateKinesisStreamOnDemandUsesFlatStreamRate confirms ON_DEMAND
// mode uses the separate flat per-stream-hour rate, ignoring shard_count
// entirely (a real, different rate structure, not the per-shard charge).
func TestHourlyRateKinesisStreamOnDemandUsesFlatStreamRate(t *testing.T) {
	catalog := &PriceCatalog{resourceHourly: map[string]float64{"kinesis_stream": 0.015, "kinesis_stream_ondemand": 0.04}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "kinesis_stream", KinesisStreamMode: "ON_DEMAND", KinesisStreamShardCount: 5})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.04 {
		t.Errorf("hourly = %v, want 0.04 (ON_DEMAND flat rate, shard_count ignored)", hourly)
	}
}

// TestHourlyRateAthenaCapacityReservationMultipliesRealTargetDPUs confirms
// the generic resourceCount multiplier (resource.Count, populated from the
// real declared target_dpus) applies on top of the flat per-DPU rate.
func TestHourlyRateAthenaCapacityReservationMultipliesRealTargetDPUs(t *testing.T) {
	catalog := &PriceCatalog{resourceHourly: map[string]float64{"athena_capacity_reservation": 0.30}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "athena_capacity_reservation", Count: 24})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if diff := hourly - 7.2; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want 7.2 (24 DPUs x 0.30/DPU-hour)", hourly)
	}
}

func TestHourlyRateFinSpaceKxClusterMultipliesRealNodeCount(t *testing.T) {
	catalog := &PriceCatalog{finSpaceKxNodeHourly: map[string]float64{"kx.s.2xlarge": 1.26}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "finspace_kx_cluster", InstanceType: "kx.s.2xlarge", Count: 2})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 2.52 {
		t.Errorf("hourly = %v, want 2.52 (2 nodes x 1.26/hour)", hourly)
	}
}

func TestHourlyRateLightsailContainerServiceMultipliesRealScale(t *testing.T) {
	catalog := &PriceCatalog{lightsailContainerServicePowerHourly: map[string]float64{"micro": 0.0134086}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "lightsail_container_service", InstanceType: "micro", Count: 3})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 3 * 0.0134086
	if hourly != want {
		t.Errorf("hourly = %v, want %v (3 nodes x micro rate)", hourly, want)
	}
}

func TestHourlyRateLightsailDatabaseStripsGenerationSuffixAndHAInfix(t *testing.T) {
	catalog := &PriceCatalog{lightsailDatabaseBundleMonthly: map[string]float64{"large_ha": 225.6722}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "lightsail_database", InstanceType: "large_ha_2_0"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(225.6722)
	if hourly != want {
		t.Errorf("hourly = %v, want %v (large_ha_2_0 must resolve to the large_ha monthly rate)", hourly, want)
	}
}

func TestHourlyRateLightsailDatabaseUnsupportedBundleIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{lightsailDatabaseBundleMonthly: map[string]float64{"micro": 14.7168}}

	_, err := catalog.HourlyRate(model.Resource{Type: "lightsail_database", InstanceType: "2xlarge_2_0"})
	if err == nil {
		t.Fatal("HourlyRate: want an error for an unconfirmed bundle_id (2xlarge), got nil")
	}
}

func TestHourlyRateWorkspacesAlwaysOnDefaultsToValueComputeType(t *testing.T) {
	catalog := &PriceCatalog{workspacesAlwaysOnMonthly: map[string]float64{"value": 25}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "workspaces_workspace"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(25)
	if hourly != want {
		t.Errorf("hourly = %v, want %v (no compute_type_name/running_mode declared must default to VALUE/ALWAYS_ON, Terraform's own real schema defaults)", hourly, want)
	}
}

func TestHourlyRateWorkspacesAutoStopUsesBaseFeeOnly(t *testing.T) {
	catalog := &PriceCatalog{
		workspacesAlwaysOnMonthly:     map[string]float64{"value": 25},
		workspacesAutoStopBaseMonthly: map[string]float64{"value": 7.25},
	}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "workspaces_workspace", InstanceType: "value", WorkspacesRunningMode: "AUTO_STOP",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(7.25)
	if hourly != want {
		t.Errorf("hourly = %v, want %v (AutoStop must use the base fee, not the AlwaysOn rate)", hourly, want)
	}
}

func TestHourlyRateWorkspacesUnsupportedComputeTypeIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{workspacesAlwaysOnMonthly: map[string]float64{"value": 25}}

	_, err := catalog.HourlyRate(model.Resource{Type: "workspaces_workspace", InstanceType: "graphics"})
	if err == nil {
		t.Fatal("HourlyRate: want an error for GRAPHICS (no confirmed real bundle for the legacy tier), got nil")
	}
}

func TestHourlyRateCodebuildFleetGeneralComposesGenerationTag(t *testing.T) {
	catalog := &PriceCatalog{codebuildFleetGeneralHourly: map[string]float64{
		"linux:x86-64.g1.medium": 0.36,
		"mac:arm.m2.large":       0.36,
	}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "codebuild_fleet", InstanceType: "build_general1_medium",
		CodeBuildFleetEnvironmentType: "LINUX_CONTAINER",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.36 {
		t.Errorf("hourly = %v, want 0.36 (LINUX_CONTAINER + BUILD_GENERAL1_MEDIUM must resolve to x86-64.g1.medium)", hourly)
	}

	// Mac's family ("arm.m2") already carries its own generation tag, so no
	// extra ".g1" must be inserted.
	hourly, err = catalog.HourlyRate(model.Resource{
		Type: "codebuild_fleet", InstanceType: "build_general1_large",
		CodeBuildFleetEnvironmentType: "MAC_ARM",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.36 {
		t.Errorf("hourly = %v, want 0.36 (MAC_ARM + BUILD_GENERAL1_LARGE must resolve to arm.m2.large, not arm.m2.g1.large)", hourly)
	}
}

func TestHourlyRateCodebuildFleetGeneralUnsupportedSizeForFamilyIsUnpriced(t *testing.T) {
	// Real bulk data confirms Windows only has medium/large BUILD_GENERAL1
	// sizes — small must correctly stay unpriced, not silently interpolated.
	catalog := &PriceCatalog{codebuildFleetGeneralHourly: map[string]float64{"windows:x86-64.g1.medium": 0.648}}

	_, err := catalog.HourlyRate(model.Resource{
		Type: "codebuild_fleet", InstanceType: "build_general1_small",
		CodeBuildFleetEnvironmentType: "WINDOWS_EC2",
	})
	if err == nil {
		t.Fatal("HourlyRate: want an error for WINDOWS_EC2 + BUILD_GENERAL1_SMALL (no confirmed real shape), got nil")
	}
}

func TestHourlyRateCodebuildFleetCustomInstanceType(t *testing.T) {
	catalog := &PriceCatalog{codebuildFleetCustomInstanceHourly: map[string]float64{"linux:r7a.48xlarge": 30.0}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "codebuild_fleet", InstanceType: "custom_instance_type",
		CodeBuildFleetEnvironmentType: "LINUX_EC2", CodeBuildFleetInstanceType: "r7a.48xlarge",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 30.0 {
		t.Errorf("hourly = %v, want 30.0", hourly)
	}
}

func TestHourlyRateCodebuildFleetCustomInstanceTypeMissingInstanceTypeErrors(t *testing.T) {
	catalog := &PriceCatalog{codebuildFleetCustomInstanceHourly: map[string]float64{"linux:r7a.48xlarge": 30.0}}

	_, err := catalog.HourlyRate(model.Resource{
		Type: "codebuild_fleet", InstanceType: "custom_instance_type",
		CodeBuildFleetEnvironmentType: "LINUX_EC2",
	})
	if err == nil {
		t.Fatal("HourlyRate: want an error when compute_configuration.instance_type is missing, got nil")
	}
}

func TestHourlyRateCodebuildFleetAttributeBasedPicksCheapestSatisfyingShape(t *testing.T) {
	catalog := &PriceCatalog{codebuildFleetAttributeBasedHourly: map[string]float64{
		"linux:x86-64.2cpu.4gib":  0.18,
		"linux:x86-64.4cpu.8gib":  0.36,
		"linux:x86-64.8cpu.16gib": 0.72,
	}}

	// Requesting 3 vcpu/6 GiB must skip the too-small 2cpu.4gib shape and
	// pick the cheapest shape that actually satisfies both minimums
	// (4cpu.8gib), not just the closest by vcpu alone.
	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "codebuild_fleet", InstanceType: "attribute_based_compute",
		CodeBuildFleetEnvironmentType: "LINUX_EC2",
		CodeBuildFleetVCPU:            3,
		CodeBuildFleetMemoryGiB:       6,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.36 {
		t.Errorf("hourly = %v, want 0.36 (cheapest shape satisfying vcpu>=3 AND memory>=6GiB)", hourly)
	}
}

func TestHourlyRateCodebuildFleetAttributeBasedRespectsMachineType(t *testing.T) {
	catalog := &PriceCatalog{codebuildFleetAttributeBasedHourly: map[string]float64{
		"linux:x86-64.48cpu.96gib":      0.72,
		"linux:x86-64.48cpu.96gib.nvme": 0.80,
	}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "codebuild_fleet", InstanceType: "attribute_based_compute",
		CodeBuildFleetEnvironmentType: "LINUX_EC2",
		CodeBuildFleetVCPU:            48, CodeBuildFleetMemoryGiB: 96,
		CodeBuildFleetMachineType: "NVME",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.80 {
		t.Errorf("hourly = %v, want 0.80 (machine_type=NVME must pick the .nvme shape, not the cheaper GENERAL one)", hourly)
	}
}

func TestHourlyRateCodebuildFleetAttributeBasedNoSatisfyingShapeIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{codebuildFleetAttributeBasedHourly: map[string]float64{"linux:x86-64.8cpu.16gib": 0.72}}

	_, err := catalog.HourlyRate(model.Resource{
		Type: "codebuild_fleet", InstanceType: "attribute_based_compute",
		CodeBuildFleetEnvironmentType: "LINUX_EC2",
		CodeBuildFleetVCPU:            96, CodeBuildFleetMemoryGiB: 192,
	})
	if err == nil {
		t.Fatal("HourlyRate: want an error when no real shape satisfies the requested vcpu/memory, got nil")
	}
}

func TestHourlyRateCodebuildFleetMultipliesBaseCapacity(t *testing.T) {
	catalog := &PriceCatalog{codebuildFleetGeneralHourly: map[string]float64{"linux:x86-64.g1.medium": 0.36}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "codebuild_fleet", InstanceType: "build_general1_medium",
		CodeBuildFleetEnvironmentType: "LINUX_CONTAINER", Count: 4,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 4 * 0.36
	if hourly != want {
		t.Errorf("hourly = %v, want %v (4 machines x 0.36/hour base_capacity)", hourly, want)
	}
}

func TestHourlyRateSagemakerAppKernelGatewayInstancePriced(t *testing.T) {
	catalog := &PriceCatalog{sagemakerAppInstanceHourly: map[string]float64{"kernelgateway:ml.t3.medium": 0.05}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "sagemaker_app", InstanceType: "kernelgateway", SageMakerAppInstanceType: "ml.t3.medium",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.05 {
		t.Errorf("hourly = %v, want 0.05", hourly)
	}
}

func TestHourlyRateSagemakerAppKernelGatewaySystemTranslatesToT3Medium(t *testing.T) {
	catalog := &PriceCatalog{sagemakerAppInstanceHourly: map[string]float64{"kernelgateway:ml.t3.medium": 0.05}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "sagemaker_app", InstanceType: "kernelgateway", SageMakerAppInstanceType: "system",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.05 {
		t.Errorf("hourly = %v, want 0.05 (\"system\" must translate to ml.t3.medium for KernelGateway, AWS's own documented behavior)", hourly)
	}
}

func TestHourlyRateSagemakerAppRStudioServerProUsesRServerBucket(t *testing.T) {
	catalog := &PriceCatalog{sagemakerAppInstanceHourly: map[string]float64{"rstudioserverpro:ml.c5.9xlarge": 1.836}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "sagemaker_app", InstanceType: "rstudioserverpro", SageMakerAppInstanceType: "ml.c5.9xlarge",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 1.836 {
		t.Errorf("hourly = %v, want 1.836", hourly)
	}
}

func TestHourlyRateSagemakerAppTensorBoardIgnoresDeclaredInstanceType(t *testing.T) {
	catalog := &PriceCatalog{sagemakerAppTensorBoardHourly: 0.126}

	// TensorBoard always runs on a fixed real shape (ml.r5.large) — a
	// declared SageMakerAppInstanceType, even a bogus one, must be ignored.
	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "sagemaker_app", InstanceType: "tensorboard", SageMakerAppInstanceType: "ml.p4d.24xlarge",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.126 {
		t.Errorf("hourly = %v, want 0.126", hourly)
	}
}

func TestHourlyRateSagemakerAppCanvasUsesFlatSessionRate(t *testing.T) {
	catalog := &PriceCatalog{sagemakerAppCanvasSessionHourly: 1.9}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "sagemaker_app", InstanceType: "canvas"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 1.9 {
		t.Errorf("hourly = %v, want 1.9", hourly)
	}
}

func TestHourlyRateSagemakerAppJupyterServerIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{sagemakerAppInstanceHourly: map[string]float64{"kernelgateway:ml.t3.medium": 0.05}}

	// JupyterServer has no real billable instance rate at all (confirmed
	// absent from bulk data, not just missing from this fixture) — must
	// stay unpriced, not fall back to some other app_type's rate.
	_, err := catalog.HourlyRate(model.Resource{Type: "sagemaker_app", InstanceType: "jupyterserver"})
	if err == nil {
		t.Fatal("HourlyRate: want an error for JupyterServer (no real billable rate), got nil")
	}
}

func TestHourlyRateSagemakerAppMissingInstanceTypeErrors(t *testing.T) {
	catalog := &PriceCatalog{sagemakerAppInstanceHourly: map[string]float64{"kernelgateway:ml.t3.medium": 0.05}}

	_, err := catalog.HourlyRate(model.Resource{Type: "sagemaker_app", InstanceType: "kernelgateway"})
	if err == nil {
		t.Fatal("HourlyRate: want an error when resource_spec.instance_type is missing, got nil")
	}
}

func TestHourlyRateMediaConvertReservedQueueMultipliesReservedSlots(t *testing.T) {
	catalog := &PriceCatalog{mediaConvertReservedSlotMonthly: 400}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "media_convert_queue", MediaConvertPricingPlan: "RESERVED", Count: 3,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 3 * monthlyToHourly(400)
	if hourly != want {
		t.Errorf("hourly = %v, want %v (3 reserved_slots x $400/slot/month)", hourly, want)
	}
}

func TestHourlyRateMediaConvertOnDemandQueueIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{mediaConvertReservedSlotMonthly: 400}

	// ON_DEMAND is the real Terraform default when pricing_plan is unset —
	// an empty MediaConvertPricingPlan must behave the same as explicit
	// "ON_DEMAND", both unpriced.
	_, err := catalog.HourlyRate(model.Resource{Type: "media_convert_queue"})
	if err == nil {
		t.Fatal("HourlyRate: want an error for an ON_DEMAND/unset pricing_plan queue, got nil")
	}

	_, err = catalog.HourlyRate(model.Resource{Type: "media_convert_queue", MediaConvertPricingPlan: "ON_DEMAND"})
	if err == nil {
		t.Fatal("HourlyRate: want an error for an explicit ON_DEMAND pricing_plan queue, got nil")
	}
}

func TestHourlyRateMedialiveChannelInput(t *testing.T) {
	catalog := &PriceCatalog{mediaLiveInputHourly: map[string]float64{"standard:avc:hd:<10mbps": 0.234}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "medialive_channel", MediaLiveChannelClass: "STANDARD",
		MediaLiveInputCodec: "AVC", MediaLiveInputResolution: "HD", MediaLiveInputMaxBitrate: "MAX_10_MBPS",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.234 {
		t.Errorf("hourly = %v, want 0.234", hourly)
	}
}

func TestHourlyRateMedialiveChannelInputUnsupportedEnumIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{mediaLiveInputHourly: map[string]float64{"standard:avc:hd:<10mbps": 0.234}}

	_, err := catalog.HourlyRate(model.Resource{
		Type: "medialive_channel", MediaLiveChannelClass: "STANDARD",
		MediaLiveInputCodec: "AVC", MediaLiveInputResolution: "HD", MediaLiveInputMaxBitrate: "MAX_20_MBPS",
	})
	if err == nil {
		t.Fatal("HourlyRate: want an error for a real enum value with no fetched rate for this combination, got nil")
	}
}

func TestHourlyRateMedialiveOutputAVCBitrateTieredForSDHDStandard(t *testing.T) {
	catalog := &PriceCatalog{mediaLiveOutputHourly: map[string]float64{
		"single:avc:sd:standard:<=30fps:10-20mbps": 0.0649,
	}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "medialive_channel_output", InstanceType: "avc",
		MediaLiveChannelClass: "SINGLE_PIPELINE",
		MediaLiveOutputWidth:  720, MediaLiveOutputHeight: 480,
		MediaLiveOutputBitrateBps: 15_000_000, MediaLiveOutputFramerate: 30,
		MediaLiveOutputQualityLevel: "STANDARD_QUALITY",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.0649 {
		t.Errorf("hourly = %v, want 0.0649", hourly)
	}
}

func TestHourlyRateMedialiveOutputAVCUHDIgnoresBitrate(t *testing.T) {
	// Real bulk data confirms AVC UHD is a flat rate regardless of
	// declared bitrate — an absurd 999mbps-equivalent value must still
	// resolve via the "na" bucket, not fail to find a match.
	catalog := &PriceCatalog{mediaLiveOutputHourly: map[string]float64{
		"standard:avc:uhd:standard:<=30fps:na": 2.808,
	}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "medialive_channel_output", InstanceType: "avc",
		MediaLiveChannelClass: "STANDARD",
		MediaLiveOutputWidth:  3840, MediaLiveOutputHeight: 2160,
		MediaLiveOutputBitrateBps: 999_000_000, MediaLiveOutputFramerate: 25,
		MediaLiveOutputQualityLevel: "STANDARD_QUALITY",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 2.808 {
		t.Errorf("hourly = %v, want 2.808", hourly)
	}
}

func TestHourlyRateMedialiveOutputAVCEnhancedIgnoresBitrate(t *testing.T) {
	catalog := &PriceCatalog{mediaLiveOutputHourly: map[string]float64{
		"single:avc:hd:enhanced:<=30fps:na": 1.2636,
	}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "medialive_channel_output", InstanceType: "avc",
		MediaLiveChannelClass: "SINGLE_PIPELINE",
		MediaLiveOutputWidth:  1280, MediaLiveOutputHeight: 720,
		MediaLiveOutputBitrateBps: 5_000_000, MediaLiveOutputFramerate: 30,
		MediaLiveOutputQualityLevel: "ENHANCED_QUALITY",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 1.2636 {
		t.Errorf("hourly = %v, want 1.2636 (Enhanced quality is always a flat rate, bitrate never tiers it)", hourly)
	}
}

func TestHourlyRateMedialiveOutputHEVCAlwaysStandardQuality(t *testing.T) {
	catalog := &PriceCatalog{mediaLiveOutputHourly: map[string]float64{
		"single:hevc:hd:standard:30-60fps:na": 2.1168,
	}}

	hourly, err := catalog.HourlyRate(model.Resource{
		Type: "medialive_channel_output", InstanceType: "hevc",
		MediaLiveChannelClass: "SINGLE_PIPELINE",
		MediaLiveOutputWidth:  1280, MediaLiveOutputHeight: 720,
		MediaLiveOutputBitrateBps: 8_000_000, MediaLiveOutputFramerate: 60,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 2.1168 {
		t.Errorf("hourly = %v, want 2.1168 (HEVC has no quality_level field, must always resolve to the Standard-quality rate)", hourly)
	}
}

func TestHourlyRateMedialiveOutputMissingHeightIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{mediaLiveOutputHourly: map[string]float64{"single:avc:sd:standard:<=30fps:na": 999}}

	_, err := catalog.HourlyRate(model.Resource{
		Type: "medialive_channel_output", InstanceType: "avc",
		MediaLiveChannelClass: "SINGLE_PIPELINE", MediaLiveOutputFramerate: 30,
		MediaLiveOutputQualityLevel: "STANDARD_QUALITY",
	})
	if err == nil {
		t.Fatal("HourlyRate: want an error when height is missing (can't classify a resolution tier), got nil")
	}
}

func TestHourlyRateMedialiveOutputMissingFramerateIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{mediaLiveOutputHourly: map[string]float64{"single:avc:sd:standard:<=30fps:na": 999}}

	_, err := catalog.HourlyRate(model.Resource{
		Type: "medialive_channel_output", InstanceType: "avc",
		MediaLiveChannelClass: "SINGLE_PIPELINE", MediaLiveOutputHeight: 480,
		MediaLiveOutputQualityLevel: "STANDARD_QUALITY",
	})
	if err == nil {
		t.Fatal("HourlyRate: want an error when framerate is unresolvable (h264_settings' framerate fields are optional), got nil")
	}
}

func TestHourlyRateMedialiveOutputMPEG2CodecIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{mediaLiveOutputHourly: map[string]float64{"single:avc:sd:standard:<=30fps:na": 999}}

	_, err := catalog.HourlyRate(model.Resource{
		Type: "medialive_channel_output", InstanceType: "mpeg2",
		MediaLiveChannelClass: "SINGLE_PIPELINE", MediaLiveOutputHeight: 480, MediaLiveOutputFramerate: 30,
	})
	if err == nil {
		t.Fatal("HourlyRate: want an error for a codec with no real Terraform codec_settings block (mpeg2_settings doesn't exist), got nil")
	}
}

func TestCalculatorSumsMedialiveChannelWithOutputChildren(t *testing.T) {
	catalog := &PriceCatalog{
		mediaLiveInputHourly:  map[string]float64{"standard:avc:hd:<10mbps": 0.234},
		mediaLiveOutputHourly: map[string]float64{"standard:avc:hd:standard:<=30fps:10-20mbps": 0.6904},
	}
	channel := model.Resource{
		Type: "medialive_channel", Name: "live", MediaLiveChannelClass: "STANDARD",
		MediaLiveInputCodec: "AVC", MediaLiveInputResolution: "HD", MediaLiveInputMaxBitrate: "MAX_10_MBPS",
		Children: []model.Resource{
			{
				Type: "medialive_channel_output", Name: "rendition-1", InstanceType: "avc",
				MediaLiveChannelClass: "STANDARD", MediaLiveOutputWidth: 1920, MediaLiveOutputHeight: 1080,
				MediaLiveOutputBitrateBps: 15_000_000, MediaLiveOutputFramerate: 25, MediaLiveOutputQualityLevel: "STANDARD_QUALITY",
			},
		},
	}

	calc := NewCalculator(catalog)
	breakdown, err := calc.Estimate(model.Infrastructure{Resources: []model.Resource{channel}})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	want := 0.234 + 0.6904
	if diff := breakdown.Hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("Hourly = %v, want %v (input rate + the one output child's rate summed)", breakdown.Hourly, want)
	}
}

func TestHourlyRateAppStreamImageBuilderUsesImageBuilderRate(t *testing.T) {
	catalog := &PriceCatalog{appStreamImageBuilderInstanceHourly: map[string]float64{"stream.standard.large": 0.10}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "appstream_image_builder", InstanceType: "stream.standard.large"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.10 {
		t.Errorf("hourly = %v, want 0.10", hourly)
	}
}

// TestHourlyRateAPIGatewayStageCacheDisabledIsFree confirms the common
// case (no cache_cluster_enabled, InstanceType empty) prices at exactly $0
// rather than erroring — most stages have no cache at all.
func TestHourlyRateAPIGatewayStageCacheDisabledIsFree(t *testing.T) {
	catalog := &PriceCatalog{apiGatewayStageCacheHourly: map[string]float64{"1.6": 0.038}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "api_gateway_stage_cache"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0 {
		t.Errorf("hourly = %v, want 0 (no cache_cluster_enabled)", hourly)
	}
}

func TestHourlyRateAPIGatewayStageCacheEnabledUsesRealSize(t *testing.T) {
	catalog := &PriceCatalog{apiGatewayStageCacheHourly: map[string]float64{"1.6": 0.038}}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "api_gateway_stage_cache", InstanceType: "1.6"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.038 {
		t.Errorf("hourly = %v, want 0.038", hourly)
	}
}

// TestHourlyRateAPIGatewayFlatFallbackDispatchesByRealType is a regression
// test for a bug where every "api_gateway" resource's flat, assumed-volume
// resourceHourly figure (used when no MonthlyUsageQuantity override is set)
// was priced off the REST API rate regardless of its real APIGatewayType —
// even though HTTP API's real per-request rate is genuinely ~3.5x cheaper
// (see model.Resource.APIGatewayType's doc comment).
func TestHourlyRateAPIGatewayFlatFallbackDispatchesByRealType(t *testing.T) {
	catalog := &PriceCatalog{resourceHourly: map[string]float64{
		"api_gateway":      0.001,
		"api_gateway_http": 0.0003,
	}}

	rest, err := catalog.HourlyRate(model.Resource{Type: "api_gateway", APIGatewayType: "REST"})
	if err != nil {
		t.Fatalf("HourlyRate REST: %v", err)
	}
	if rest != 0.001 {
		t.Errorf("REST hourly = %v, want 0.001", rest)
	}

	http, err := catalog.HourlyRate(model.Resource{Type: "api_gateway", APIGatewayType: "HTTP"})
	if err != nil {
		t.Fatalf("HourlyRate HTTP: %v", err)
	}
	if http != 0.0003 {
		t.Errorf("HTTP hourly = %v, want 0.0003 (the api_gateway_http rate, not the REST rate)", http)
	}
}

// TestHourlyRateKinesisFirehoseDirectPUTUsesRealUsageOverHeuristic
// confirms real usage (--usage file or --with-usage) still takes priority
// over the heuristic for the Direct-PUT case, same as every other
// usage-based type.
func TestHourlyRateKinesisFirehoseDirectPUTUsesRealUsageOverHeuristic(t *testing.T) {
	catalog := &PriceCatalog{
		resourceHourly:         map[string]float64{"kinesis_firehose": 0.05},
		usageBasedPerUnitRates: map[string]float64{"kinesis_firehose": 0.029},
	}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "kinesis_firehose", MonthlyUsageQuantity: 1000})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(1000 * 0.029)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (real usage, not the heuristic)", hourly, want)
	}
}

// TestHourlyRateRDSGP3IOPSThroughputUsesRDSOwnRateNotEBS confirms RDS's
// dedicated gp3 IOPS/throughput rate is used (never the generic EC2-EBS
// rate the "ebs" case's own IOPS/Throughput surcharge uses) — a real
// pricing bug this project would otherwise introduce, since RDS's real
// Provisioned IOPS/throughput rate is a genuinely different, separate SKU
// from plain EBS's (confirmed against the real bulk offer file).
func TestHourlyRateRDSGP3IOPSThroughputUsesRDSOwnRateNotEBS(t *testing.T) {
	catalog := &PriceCatalog{
		rdsInstanceHourly:                   map[string]float64{"db.r6g.large": 0.226},
		rdsGP3IOPSPricePerUnitMonthly:       map[string]float64{"single-az": 0.02, "multi-az": 0.04},
		rdsGP3ThroughputPricePerMBpsMonthly: map[string]float64{"single-az": 0.08, "multi-az": 0.16},
		// Deliberately different (and wrong for RDS) generic EBS rate --
		// if the "rds" case ever fell back to this, the test would catch it.
		iopsPricePerUnitMonthly:       0.005,
		throughputPricePerMBpsMonthly: 0.04,
	}

	r := model.Resource{
		Type: "rds", InstanceType: "db.r6g.large", VolumeType: "gp3",
		IOPS: 4000, Throughput: 200, // declared: 1,000 / 75 above gp3's free baseline
	}
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	wantIOPSThroughput := monthlyToHourly(1000*0.02 + 75*0.08)
	wantInstance := 0.226
	if diff := hourly - (wantInstance + wantIOPSThroughput); diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (RDS gp3 rate, not the EC2-EBS rate)", hourly, wantInstance+wantIOPSThroughput)
	}
}

// TestHourlyRateRDSGP3IOPSThroughputMultiAZUsesMultiAZRate confirms Multi-AZ
// RDS storage IOPS/throughput is billed at its own real, separate rate
// (roughly double Single-AZ's, confirmed against the real bulk offer file)
// rather than the generic multiAZMultiplier (which only applies to the
// instance-class rate, applied earlier in HourlyRate's "rds" case, before
// this surcharge is added).
func TestHourlyRateRDSGP3IOPSThroughputMultiAZUsesMultiAZRate(t *testing.T) {
	catalog := &PriceCatalog{
		rdsInstanceHourly:                   map[string]float64{"db.r6g.large": 0.226},
		rdsGP3IOPSPricePerUnitMonthly:       map[string]float64{"single-az": 0.02, "multi-az": 0.04},
		rdsGP3ThroughputPricePerMBpsMonthly: map[string]float64{"single-az": 0.08, "multi-az": 0.16},
		multiAZMultiplier:                   2,
	}

	r := model.Resource{
		Type: "rds", InstanceType: "db.r6g.large", VolumeType: "gp3",
		IOPS: 4000, Throughput: 200, MultiAZ: true, // 1,000 / 75 above the baseline
	}
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	wantInstance := 0.226 * 2 // multiAZMultiplier applies to the instance rate
	wantIOPSThroughput := monthlyToHourly(1000*0.04 + 75*0.16)
	if diff := hourly - (wantInstance + wantIOPSThroughput); diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (Multi-AZ IOPS/throughput rate, not multiAZMultiplier applied twice)", hourly, wantInstance+wantIOPSThroughput)
	}
}

// TestHourlyRateEBSIOPSThroughputStillUsesGenericRate confirms the "rds"
// type's dedicated skip in the generic IOPS/Throughput surcharge doesn't
// accidentally affect "ebs" resources, which still need that generic
// EC2-EBS rate.
func TestHourlyRateEBSIOPSThroughputStillUsesGenericRate(t *testing.T) {
	catalog := &PriceCatalog{
		ebsMonthlyPerGB:               map[string]float64{"gp3": 0.08},
		iopsPricePerUnitMonthly:       0.005,
		throughputPricePerMBpsMonthly: 0.04,
	}
	r := model.Resource{Type: "ebs", SizeGB: 100, VolumeType: "gp3", IOPS: 4000, Throughput: 200} // 1,000 / 75 billed
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(100*0.08 + 1000*0.005 + 75*0.04)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (ebs should still use the generic EC2-EBS rate)", hourly, want)
	}
}

// TestHourlyRateDMSReplicationInstanceMultiAZUsesRealMultiAZRate confirms a
// Multi-AZ DMS instance is priced at its own real, separate rate (roughly
// double Single-AZ's, confirmed against the real bulk offer file) instead
// of always falling back to the Single-AZ rate regardless of the resource's
// declared multi_az attribute.
func TestHourlyRateDMSReplicationInstanceMultiAZUsesRealMultiAZRate(t *testing.T) {
	catalog := &PriceCatalog{
		dmsInstanceHourly:        map[string]float64{"dms.t3.medium": 0.0745},
		dmsInstanceMultiAZHourly: map[string]float64{"dms.t3.medium": 0.149},
	}

	single, err := catalog.HourlyRate(model.Resource{Type: "dms_replication_instance", InstanceType: "dms.t3.medium"})
	if err != nil {
		t.Fatalf("HourlyRate (single-az): %v", err)
	}
	if single != 0.0745 {
		t.Errorf("single-az hourly = %v, want 0.0745", single)
	}

	multi, err := catalog.HourlyRate(model.Resource{Type: "dms_replication_instance", InstanceType: "dms.t3.medium", MultiAZ: true})
	if err != nil {
		t.Fatalf("HourlyRate (multi-az): %v", err)
	}
	if multi != 0.149 {
		t.Errorf("multi-az hourly = %v, want 0.149 (the real Multi-AZ rate, not the Single-AZ rate)", multi)
	}
}

// TestHourlyRateEC2DedicatedTenancyUsesDedicatedRate confirms
// tenancy="dedicated" prices at the real, separate Dedicated Instance rate
// (not the Shared-tenancy rate), and a non-Linux OS at its own real
// Dedicated rate. Rates: m7i.large in mx-central-1 from the AWS bulk file
// (2026-12-22): Shared Linux 0.10584; Dedicated Linux
// 0.11642, Dedicated Windows 0.20842.
func TestHourlyRateEC2DedicatedTenancyUsesDedicatedRate(t *testing.T) {
	catalog := &PriceCatalog{
		ec2HourlyUSD:               map[string]float64{"m7i.large": 0.10584},
		ec2DedicatedHourlyUSD:      map[string]float64{"m7i.large": 0.11642},
		osHourlyMultiplier:         map[string]float64{"linux": 1, "windows": 2},
		ec2DedicatedNonLinuxHourly: map[string]map[string]float64{"windows": {"m7i.large": 0.20842}},
	}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "m7i.large", Tenancy: "dedicated"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0.11642 {
		t.Errorf("hourly = %v, want 0.11642 (the Dedicated rate, not Shared's)", hourly)
	}

	hourlyWindows, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "m7i.large", Tenancy: "dedicated", OS: "windows"})
	if err != nil {
		t.Fatalf("HourlyRate (windows): %v", err)
	}
	if hourlyWindows != 0.20842 {
		t.Errorf("windows hourly = %v, want 0.20842 (the real Dedicated Windows rate, not 0.11642 x the multiplier)", hourlyWindows)
	}
}

// TestHourlyRateEC2HostTenancyIsFreeNotSharedRate confirms tenancy="host"
// prices the instance's own compute line item at a real, confirmed $0 (the
// Dedicated Host itself carries the cost, tracked as its own
// ec2_dedicated_host resource) rather than silently falling back to the
// Shared-tenancy rate, which would double-count the host's own charge.
func TestHourlyRateEC2HostTenancyIsFreeNotSharedRate(t *testing.T) {
	catalog := &PriceCatalog{
		ec2HourlyUSD:       map[string]float64{"m5.large": 0.096},
		osHourlyMultiplier: map[string]float64{"linux": 1},
	}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "m5.large", Tenancy: "host"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0 {
		t.Errorf("hourly = %v, want 0 (host tenancy bills the Dedicated Host, not the instance)", hourly)
	}
}

// TestHourlyRateTransitGatewayDataProcessing confirms a declared
// transit_gateway TGWDataGB is billed at the real per-GB data processing
// rate on top of the flat per-hour attachment fee already in resourceHourly
// — previously never consulted at all.
func TestHourlyRateTransitGatewayDataProcessing(t *testing.T) {
	catalog := &PriceCatalog{
		resourceHourly:               map[string]float64{"transit_gateway": 0.05},
		transitGatewayDataPricePerGB: 0.02,
	}
	hourly, err := catalog.HourlyRate(model.Resource{Type: "transit_gateway", TGWDataGB: 1000})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 0.05 + monthlyToHourly(1000*0.02)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v", hourly, want)
	}
}

// TestHourlyRateECSTaskDefinitionUsesRealCPUMemoryOverFlatBaseline confirms
// a Fargate task definition with real declared cpu/memory prices against
// that real size (via the same Fargate vCPU/GB rate + size-snapping
// k8s_workload uses), not the flat 0.25vCPU/0.5GB resourceHourly baseline.
func TestHourlyRateECSTaskDefinitionUsesRealCPUMemoryOverFlatBaseline(t *testing.T) {
	catalog := &PriceCatalog{
		resourceHourly:    map[string]float64{"ecs_task_definition": 0.01, "ecs_service": 0.01},
		fargateVCPUHourly: 0.04048,
		fargateGBHourly:   0.004445,
	}

	hourly, err := catalog.HourlyRate(model.Resource{Type: "ecs_task_definition", PodVCPU: 4, PodMemoryGB: 8})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 4*0.04048 + 8*0.004445
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (real Fargate size, not the flat baseline)", hourly, want)
	}

	// No real cpu/memory resolved (CFN/Pulumi input, or EC2 launch type) --
	// falls back to the flat baseline unchanged, not a regression.
	flatHourly, err := catalog.HourlyRate(model.Resource{Type: "ecs_task_definition"})
	if err != nil {
		t.Fatalf("HourlyRate (fallback): %v", err)
	}
	if flatHourly != 0.01 {
		t.Errorf("fallback hourly = %v, want 0.01 (flat baseline)", flatHourly)
	}
}

// TestHourlyRateECSServiceMultipliesByRealDesiredCount confirms an
// ecs_service with a real resolved Fargate size is multiplied by its real
// declared desired_count (via the generic resourceCount mechanism), not
// priced as a single task regardless of how many are actually running.
func TestHourlyRateECSServiceMultipliesByRealDesiredCount(t *testing.T) {
	catalog := &PriceCatalog{
		fargateVCPUHourly: 0.04048,
		fargateGBHourly:   0.004445,
	}
	hourly, err := catalog.HourlyRate(model.Resource{Type: "ecs_service", PodVCPU: 1, PodMemoryGB: 2, Count: 10})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := (1*0.04048 + 2*0.004445) * 10
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (per-task rate x real desired_count)", hourly, want)
	}
}

// TestHourlyRateALBLCUSurchargeOnlyWhenDeclared confirms a declared
// ConsumedLCUs (from --usage) adds the real per-LCU-hour surcharge on top
// of the flat attachment fee, and that an ALB with no declared LCUs prices
// exactly as before this surcharge existed (no regression for the common
// no-usage-file case).
func TestHourlyRateALBLCUSurchargeOnlyWhenDeclared(t *testing.T) {
	catalog := &PriceCatalog{
		resourceHourly: map[string]float64{"alb": 0.0225},
		lcuHourlyRate:  map[string]float64{"alb": 0.008},
	}

	plain, err := catalog.HourlyRate(model.Resource{Type: "alb"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if plain != 0.0225 {
		t.Errorf("plain hourly = %v, want 0.0225 (no LCU surcharge without a declared value)", plain)
	}

	withLCU, err := catalog.HourlyRate(model.Resource{Type: "alb", ConsumedLCUs: 25})
	if err != nil {
		t.Fatalf("HourlyRate (with LCU): %v", err)
	}
	want := 0.0225 + 25*0.008
	if diff := withLCU - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v", withLCU, want)
	}
}

func testReservedCatalog() *PriceCatalog {
	return &PriceCatalog{
		ec2HourlyUSD:                        map[string]float64{"t3.medium": 0.0416},
		ec2ReservedHourly:                   map[string]float64{"t3.medium": 0.029},
		rdsInstanceHourly:                   map[string]float64{"db.t3.medium": 0.068},
		rdsReservedHourly:                   map[string]float64{"db.t3.medium": 0.048},
		elastiCacheNodeEngineHourly:         map[string]float64{"cache.r6g.large_redis": 0.201},
		elastiCacheNodeEngineReservedHourly: map[string]float64{"cache.r6g.large_redis": 0.113},
		redshiftNodeInstanceHourly:          map[string]float64{"ra3.xlplus": 1.086},
		redshiftNodeInstanceReservedHourly:  map[string]float64{"ra3.xlplus": 0.649},
		openSearchInstanceHourly:            map[string]float64{"m5.large.search": 0.128, "m5.large.elasticsearch": 0.128},
		openSearchInstanceReservedHourly:    map[string]float64{"m5.large.search": 0.082},
		osHourlyMultiplier: map[string]float64{
			"linux":   1,
			"windows": 2,
		},
		multiAZMultiplier: 2,
	}
}

func TestReservedSavingsHourlyElastiCacheAndRedshift(t *testing.T) {
	catalog := testReservedCatalog()

	ec, ok := catalog.ReservedSavingsHourly(model.Resource{Type: "elasticache_cluster", InstanceType: "cache.r6g.large_redis"})
	if !ok {
		t.Fatal("elasticache_cluster: expected a reserved rate")
	}
	if diff := ec - (0.201 - 0.113); diff > 1e-9 || diff < -1e-9 {
		t.Errorf("elasticache savings = %v, want %v", ec, 0.201-0.113)
	}

	rs, ok := catalog.ReservedSavingsHourly(model.Resource{Type: "redshift", InstanceType: "ra3.xlplus", Count: 2})
	if !ok {
		t.Fatal("redshift: expected a reserved rate")
	}
	if diff := rs - (1.086-0.649)*2; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("redshift savings = %v, want %v (×2 nodes)", rs, (1.086-0.649)*2)
	}

	if _, ok := catalog.ReservedSavingsHourly(model.Resource{Type: "elasticache_cluster", InstanceType: "cache.m5.large_redis"}); ok {
		t.Error("elasticache_cluster with no matching reserved rate should return ok=false")
	}
}

func TestReservedSavingsHourlyOpenSearch(t *testing.T) {
	catalog := testReservedCatalog()

	// Data node, master node and warm node all price from the same map.
	for _, typ := range []string{"opensearch_domain", "opensearch_domain_master", "opensearch_domain_warm"} {
		s, ok := catalog.ReservedSavingsHourly(model.Resource{Type: typ, InstanceType: "m5.large.search", Count: 3})
		if !ok {
			t.Fatalf("%s: expected a reserved rate", typ)
		}
		if diff := s - (0.128-0.082)*3; diff > 1e-9 || diff < -1e-9 {
			t.Errorf("%s savings = %v, want %v (×3 nodes)", typ, s, (0.128-0.082)*3)
		}
	}

	if _, ok := catalog.ReservedSavingsHourly(model.Resource{Type: "opensearch_domain", InstanceType: "r5.large.search"}); ok {
		t.Error("opensearch_domain with no matching reserved rate should return ok=false")
	}
}

func TestReservedSavingsHourlyEC2(t *testing.T) {
	catalog := testReservedCatalog()
	r := model.Resource{Type: "ec2", InstanceType: "t3.medium"}

	savings, ok := catalog.ReservedSavingsHourly(r)
	if !ok {
		t.Fatal("expected a reserved rate to be found")
	}
	want := 0.0416 - 0.029
	if diff := savings - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("savings = %v, want %v", savings, want)
	}
}

// TestReservedSavingsHourlyEC2NonLinuxHasNoFigure: the catalog's reserved
// rates are Linux/UNIX only. Scaling both rates by the OS's on-demand
// multiplier (the previous behavior) assumed the license part is
// discounted like the compute part, which is a made-up figure; with OS now
// read from the AMI this path is common, so it reports no figure.
func TestReservedSavingsHourlyEC2NonLinuxHasNoFigure(t *testing.T) {
	catalog := testReservedCatalog()
	for _, r := range []model.Resource{
		{Type: "ec2", InstanceType: "t3.medium", OS: "windows"},
		{Type: "ec2", InstanceType: "t3.medium", OS: "rhel"},
		{Type: "ec2", InstanceType: "t3.medium", OSUnsupported: "Windows with SQL Server Standard"},
	} {
		if savings, ok := catalog.ReservedSavingsHourly(r); ok {
			t.Errorf("%+v: savings = %v, want no figure", r, savings)
		}
	}
	if _, ok := catalog.ReservedSavingsHourly(model.Resource{Type: "ec2", InstanceType: "t3.medium", OS: "linux"}); !ok {
		t.Error(`OS "linux" (What-If --os linux): want the Linux figure`)
	}
}

func TestReservedSavingsHourlyEC2AppliesCount(t *testing.T) {
	catalog := testReservedCatalog()
	r := model.Resource{Type: "ec2", InstanceType: "t3.medium", Count: 3}

	savings, ok := catalog.ReservedSavingsHourly(r)
	if !ok {
		t.Fatal("expected a reserved rate to be found")
	}
	want := (0.0416 - 0.029) * 3
	if diff := savings - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("savings = %v, want %v", savings, want)
	}
}

func TestReservedSavingsHourlyRDSMultiAZ(t *testing.T) {
	catalog := testReservedCatalog()
	r := model.Resource{Type: "rds", InstanceType: "db.t3.medium", MultiAZ: true}

	savings, ok := catalog.ReservedSavingsHourly(r)
	if !ok {
		t.Fatal("expected a reserved rate to be found")
	}
	want := (0.068 - 0.048) * 2
	if diff := savings - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("savings = %v, want %v (multi-AZ multiplier applied to both rates)", savings, want)
	}
}

func TestReservedSavingsHourlyUnknownInstanceType(t *testing.T) {
	catalog := testReservedCatalog()
	r := model.Resource{Type: "ec2", InstanceType: "z9.giant"}

	if _, ok := catalog.ReservedSavingsHourly(r); ok {
		t.Fatal("expected ok=false for an instance type with no on-demand or reserved rate")
	}
}

func TestReservedSavingsHourlyOnDemandKnownButReservedMissing(t *testing.T) {
	catalog := testReservedCatalog()
	catalog.ec2HourlyUSD["m5.large"] = 0.096 // on-demand priced, but no reserved rate fetched yet
	r := model.Resource{Type: "ec2", InstanceType: "m5.large"}

	if _, ok := catalog.ReservedSavingsHourly(r); ok {
		t.Fatal("expected ok=false when only the on-demand rate is known")
	}
}

func TestReservedSavingsHourlyUnsupportedResourceType(t *testing.T) {
	catalog := testReservedCatalog()
	r := model.Resource{Type: "ebs", VolumeType: "gp3", SizeGB: 100}

	if _, ok := catalog.ReservedSavingsHourly(r); ok {
		t.Fatal("expected ok=false for a resource type Reserved Instances don't apply to")
	}
}

func TestReservedSavingsHourlyMissingInstanceType(t *testing.T) {
	catalog := testReservedCatalog()
	r := model.Resource{Type: "ec2"}

	if _, ok := catalog.ReservedSavingsHourly(r); ok {
		t.Fatal("expected ok=false when instance_type is empty")
	}
}

func TestSpotSavingsHourly(t *testing.T) {
	catalog := testReservedCatalog() // ec2HourlyUSD["t3.medium"] = 0.0416
	r := model.Resource{Type: "ec2", InstanceType: "t3.medium"}

	savings, ok := catalog.SpotSavingsHourly(r, 0.0125)
	if !ok {
		t.Fatal("expected a spot savings figure to be found")
	}
	want := 0.0416 - 0.0125
	if diff := savings - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("savings = %v, want %v", savings, want)
	}
}

func TestSpotSavingsHourlyAppliesCount(t *testing.T) {
	catalog := testReservedCatalog()
	r := model.Resource{Type: "ec2", InstanceType: "t3.medium", Count: 4}

	savings, ok := catalog.SpotSavingsHourly(r, 0.0125)
	if !ok {
		t.Fatal("expected a spot savings figure to be found")
	}
	want := (0.0416 - 0.0125) * 4
	if diff := savings - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("savings = %v, want %v", savings, want)
	}
}

func TestSpotSavingsHourlyUnknownInstanceType(t *testing.T) {
	catalog := testReservedCatalog()
	r := model.Resource{Type: "ec2", InstanceType: "z9.giant"}

	if _, ok := catalog.SpotSavingsHourly(r, 0.01); ok {
		t.Fatal("expected ok=false for an instance type with no on-demand rate")
	}
}

func TestSpotSavingsHourlyNonPositiveSpotPrice(t *testing.T) {
	catalog := testReservedCatalog()
	r := model.Resource{Type: "ec2", InstanceType: "t3.medium"}

	if _, ok := catalog.SpotSavingsHourly(r, 0); ok {
		t.Fatal("expected ok=false for a zero/missing spot price")
	}
	if _, ok := catalog.SpotSavingsHourly(r, -0.01); ok {
		t.Fatal("expected ok=false for a negative spot price")
	}
}

func TestSpotSavingsHourlyNonEC2Type(t *testing.T) {
	catalog := testReservedCatalog()
	r := model.Resource{Type: "rds", InstanceType: "db.t3.medium"}

	if _, ok := catalog.SpotSavingsHourly(r, 0.01); ok {
		t.Fatal("expected ok=false: Spot Instances don't apply to RDS")
	}
}

func TestLightsailBaseBundleName(t *testing.T) {
	cases := map[string]string{
		"nano_2_0":    "nano",
		"nano_3_0":    "nano",
		"2xlarge_3_0": "2xlarge",
		"micro_2_0":   "micro",
		"nano":        "nano",
	}
	for in, want := range cases {
		if got := lightsailBaseBundleName(in); got != want {
			t.Errorf("lightsailBaseBundleName(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestHourlyRateMWAASumsTierComponents confirms HourlyRate charges an MWAA
// environment its tier's Environment fee plus a per-hour charge only for
// workers/schedulers/web servers ABOVE the baseline the environment fee
// already covers (1 worker + 2 schedulers + 2 web servers) — a default
// environment (no declared min_workers/schedulers/min_webservers) pays the
// Environment fee alone.
func TestHourlyRateMWAASumsTierComponents(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "mwaa_component_hourly": {
        "micro_environment": 0.29,
        "small_environment": 0.49,
        "small_scheduler": 0.055,
        "small_webserver": 0.055,
        "small_worker": 0.055
      }
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	microRate, err := catalog.HourlyRate(model.Resource{Type: "mwaa_environment", InstanceType: "mw1.micro"})
	if err != nil {
		t.Fatalf("HourlyRate(micro): %v", err)
	}
	if diff := microRate - 0.29; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("microRate = %v, want 0.29 (Environment only, no separate Scheduler/WebServer/Worker)", microRate)
	}

	smallRate, err := catalog.HourlyRate(model.Resource{Type: "mwaa_environment", InstanceType: "mw1.small"})
	if err != nil {
		t.Fatalf("HourlyRate(small): %v", err)
	}
	if diff := smallRate - 0.49; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("smallRate = %v, want 0.49 (Environment fee only for a default environment)", smallRate)
	}

	// One extra worker (min_workers=2, one over the included 1) and one
	// extra scheduler (schedulers=3, one over the included 2) each add a
	// component-hour; min_webservers=2 is exactly the baseline, adds nothing.
	scaledRate, err := catalog.HourlyRate(model.Resource{
		Type: "mwaa_environment", InstanceType: "mw1.small",
		MWAAMinWorkers: 2, MWAASchedulers: 3, MWAAMinWebservers: 2,
	})
	if err != nil {
		t.Fatalf("HourlyRate(small scaled): %v", err)
	}
	if diff := scaledRate - (0.49 + 0.055 + 0.055); diff > 1e-9 || diff < -1e-9 {
		t.Errorf("scaledRate = %v, want %v (Environment + 1 extra worker + 1 extra scheduler)", scaledRate, 0.49+0.055+0.055)
	}

	if _, err := catalog.HourlyRate(model.Resource{Type: "mwaa_environment", InstanceType: "mw1.2xlarge"}); err == nil {
		t.Error("HourlyRate(2xlarge) = nil error, want an error (tier not in the fixture catalog)")
	}
}

// TestHourlyRateAuroraServerlessV2UsesACURate confirms an
// rds_cluster_instance whose InstanceType is "db.serverless" is priced
// using the assumed-0.5-ACU-floor x the real ACU rate, not looked up in
// rdsInstanceHourly (where "db.serverless" would never appear — it isn't a
// fixed instance class at all).
func TestHourlyRateAuroraServerlessV2UsesACURate(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "aurora_serverless_v2_acu_hourly": 0.12
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.serverless"})
	if err != nil {
		t.Fatalf("HourlyRate(db.serverless): %v", err)
	}
	want := 0.5 * 0.12
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (0.5 assumed ACU x 0.12/ACU-hr)", rate, want)
	}
}

// TestHourlyRateAuroraServerlessV2UsesRealMinCapacityWhenResolved confirms
// that a resource whose MinCapacity was resolved via pkg/parser's
// clusterServerlessACUIndex cross-reference (a real min_capacity read off
// the owning aws_rds_cluster) is priced against that real ACU value instead
// of the assumed 0.5 floor.
func TestHourlyRateAuroraServerlessV2UsesRealMinCapacityWhenResolved(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "aurora_serverless_v2_acu_hourly": 0.12
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.serverless", MinCapacity: 4})
	if err != nil {
		t.Fatalf("HourlyRate(db.serverless, MinCapacity=4): %v", err)
	}
	want := 4 * 0.12
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (real 4 ACU x 0.12/ACU-hr, not the 0.5 assumed floor)", rate, want)
	}
}

// TestHourlyRateAuroraServerlessV2WithoutACURateErrors confirms
// "db.serverless" errors (rather than silently pricing at $0) when the
// catalog has no real Aurora Serverless v2 ACU rate at all.
func TestHourlyRateAuroraServerlessV2WithoutACURateErrors(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	if _, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.serverless"}); err == nil {
		t.Error("HourlyRate(db.serverless) = nil error, want an error (no ACU rate in this fixture)")
	}
}

// TestHourlyRateAuroraServerlessV1UsesACURate is the Serverless v1
// regression test for the mis-pricing bug found and fixed this session: an
// "rds_cluster" resource with EngineMode="serverless" must price via
// MinCapacity x the real v1 ACU rate, never
// resourceHourly["rds_cluster"] (the flat smallest-provisioned-instance
// stand-in every other rds_cluster falls back to).
func TestHourlyRateAuroraServerlessV1UsesACURate(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045, "rds_cluster": 0.017},
      "os_hourly_multiplier": {"linux": 1},
      "aurora_serverless_v1_acu_hourly": 0.06
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster", EngineMode: "serverless", MinCapacity: 8})
	if err != nil {
		t.Fatalf("HourlyRate(v1 serverless, MinCapacity=8): %v", err)
	}
	want := 8 * 0.06
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (8 ACU x 0.06/ACU-hr) -- got the old resource_hourly[\"rds_cluster\"] stand-in (0.017) if this fails at 0.017", rate, want)
	}
}

// TestHourlyRateAuroraServerlessV1UsesAssumedFloorWhenMinCapacityUnset
// confirms v1's real 1 ACU floor (distinct from v2's 0.5) applies when
// MinCapacity wasn't resolved.
func TestHourlyRateAuroraServerlessV1UsesAssumedFloorWhenMinCapacityUnset(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "aurora_serverless_v1_acu_hourly": 0.06
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster", EngineMode: "serverless"})
	if err != nil {
		t.Fatalf("HourlyRate(v1 serverless, no MinCapacity): %v", err)
	}
	want := 1.0 * 0.06
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (1 ACU assumed floor x 0.06/ACU-hr, not v2's 0.5)", rate, want)
	}
}

// TestHourlyRateProvisionedRDSClusterPricesAtZero confirms a normal
// provisioned cluster (EngineMode empty, the default/zero value) prices at
// $0, never resource_hourly["rds_cluster"]'s smallest-instance stand-in.
// aws_rds_cluster and aws_rds_cluster_instance are sibling resources in the
// tree, summed independently by Calculator.Estimate; the real per-node cost
// lives entirely on rds_cluster_instance (see the adjacent
// TestHourlyRateAuroraInstance-style tests), so the stand-in being non-zero
// here was a real double-count bug -- fixed this session. Matches
// Neptune/DocDB's own cluster resource, which also carries no separate
// AWS charge.
func TestHourlyRateProvisionedRDSClusterPricesAtZero(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045, "rds_cluster": 0.017},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster"})
	if err != nil {
		t.Fatalf("HourlyRate(provisioned rds_cluster): %v", err)
	}
	if rate != 0 {
		t.Errorf("rate = %v, want 0 (real cost lives on rds_cluster_instance; the 0.017 stand-in would double-count on top of it)", rate)
	}
}

// TestHourlyRateGlueJobIsUsageMetered (round 43) confirms every glue_job
// resolves to ErrUnpriced regardless of worker_type / number_of_workers —
// AWS Glue bills DPU-seconds only while a job run executes, so a defined
// job has zero always-on cost and pricing it as continuous 730-hour DPU
// consumption overcharged by 10-25x. Returning ErrUnpriced (not the old
// plain error on missing fields) also means a pythonshell job — which
// declares neither worker_type nor number_of_workers — no longer aborts
// the whole estimate.
func TestHourlyRateGlueJobIsUsageMetered(t *testing.T) {
	catalog := &PriceCatalog{}
	for _, r := range []model.Resource{
		{Type: "glue_job", InstanceType: "g.1x", Count: 10},
		{Type: "glue_job", InstanceType: "g.4x", Count: 2},
		{Type: "glue_job", InstanceType: "g.16x", Count: 1},
		{Type: "glue_job"}, // pythonshell shape: no worker_type / number_of_workers
	} {
		if _, err := catalog.HourlyRate(r); !errors.Is(err, ErrUnpriced) {
			t.Errorf("HourlyRate(%+v) err = %v, want ErrUnpriced", r, err)
		}
	}
}

func mskCatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "msk_broker_instance_hourly": {"kafka.m5.xlarge": 0.34, "kafka.t3.small": 0.0418},
      "msk_storage_gb_monthly": 0.10
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// TestHourlyRateMSKClusterPricesBrokerPlusStorageTimesCount confirms a real
// 3-broker kafka.m5.xlarge cluster prices as (broker rate + storage rate)
// per broker, times the real broker count — and explicitly NOT
// broker-rate-times-count² (the Count-double-multiply regression class
// glue_job's number_of_workers already established a test for).
func TestHourlyRateMSKClusterPricesBrokerPlusStorageTimesCount(t *testing.T) {
	catalog := mskCatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "msk_cluster", InstanceType: "kafka.m5.xlarge", Count: 3, SizeGB: 1000})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	perBroker := 0.34 + (1000*0.10)/HoursPerMonth
	want := perBroker * 3
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v ((broker + storage) x 3, not x 9)", rate, want)
	}
}

// TestHourlyRateMSKClusterNoStorageOmitsStorageComponent confirms a
// cluster with no declared EBS volume size (SizeGB unset) prices as pure
// broker-hour, not an error and not an invented storage floor.
func TestHourlyRateMSKClusterNoStorageOmitsStorageComponent(t *testing.T) {
	catalog := mskCatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "msk_cluster", InstanceType: "kafka.t3.small", Count: 1})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if rate != 0.0418 {
		t.Errorf("rate = %v, want 0.0418 (broker-hour only, no storage component)", rate)
	}
}

// TestHourlyRateMSKClusterUnknownBrokerTypeIsUnpriced confirms an
// unrecognized broker instance_type errors as ErrUnpriced, not a silent $0.
func TestHourlyRateMSKClusterUnknownBrokerTypeIsUnpriced(t *testing.T) {
	catalog := mskCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "msk_cluster", InstanceType: "kafka.m7g.24xlarge", Count: 1}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("err = %v, want ErrUnpriced for an unrecognized broker instance_type", err)
	}
}

// TestHourlyRateMSKClusterMissingInstanceTypeErrors confirms a missing
// broker instance_type fails loudly — every real aws_msk_cluster always
// declares this (a required Terraform/CloudFormation/Pulumi attribute), so
// its absence means malformed input, not a genuine catalog gap.
func TestHourlyRateMSKClusterMissingInstanceTypeErrors(t *testing.T) {
	catalog := mskCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "msk_cluster", Count: 3}); err == nil {
		t.Error("HourlyRate(no instance_type) = nil error, want an error")
	}
}

func elastiCacheServerlessCatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "elasticache_serverless_ecpu_hourly": {"redis": 0.0000000034, "memcached": 0.0000000034, "valkey": 0.0000000023},
      "elasticache_serverless_storage_gb_hourly": {"redis": 0.125, "memcached": 0.125, "valkey": 0.084}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// TestHourlyRateElastiCacheServerlessRedisWithDeclaredLimits confirms a
// cache with a real declared cache_usage_limits (both ECPU and storage
// minimums set) prices as ecpu/s*3600*ecpuRate + storageGB*storageRate exactly,
// with no floor substitution.
func TestHourlyRateElastiCacheServerlessRedisWithDeclaredLimits(t *testing.T) {
	catalog := elastiCacheServerlessCatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "elasticache_serverless", InstanceType: "redis", MinCapacity: 5000, SizeGB: 20})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 5000*3600*0.0000000034 + 20*0.125 // ECPUs/s x seconds/hour x $/ECPU
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v", rate, want)
	}
}

// TestHourlyRateElastiCacheServerlessNoECPUFloorWhenMinCapacityUnset
// confirms AWS's real metering behavior: idle ECPU usage is genuinely $0,
// not an invented floor the way every other Serverless resource in this
// codebase assumes one.
func TestHourlyRateElastiCacheServerlessNoECPUFloorWhenMinCapacityUnset(t *testing.T) {
	catalog := elastiCacheServerlessCatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "elasticache_serverless", InstanceType: "redis", SizeGB: 20})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 20 * 0.125 // ECPU contributes exactly $0
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (ECPU component must be $0, not a floor)", rate, want)
	}
}

// TestHourlyRateElastiCacheServerlessAppliesRealStorageFloorWhenUnset
// confirms AWS's real documented metering minimums apply when
// data_storage.minimum isn't declared: 1GB for Redis/Memcached, 0.1GB for
// Valkey (confirmed against AWS's own ElastiCache Serverless pricing page).
func TestHourlyRateElastiCacheServerlessAppliesRealStorageFloorWhenUnset(t *testing.T) {
	catalog := elastiCacheServerlessCatalogFixture(t)

	redisRate, err := catalog.HourlyRate(model.Resource{Type: "elasticache_serverless", InstanceType: "redis"})
	if err != nil {
		t.Fatalf("HourlyRate(redis): %v", err)
	}
	if diff := redisRate - 1*0.125; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("redis rate = %v, want %v (1GB real metering floor)", redisRate, 1*0.125)
	}

	valkeyRate, err := catalog.HourlyRate(model.Resource{Type: "elasticache_serverless", InstanceType: "valkey"})
	if err != nil {
		t.Fatalf("HourlyRate(valkey): %v", err)
	}
	if diff := valkeyRate - 0.1*0.084; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("valkey rate = %v, want %v (0.1GB real metering floor)", valkeyRate, 0.1*0.084)
	}
}

// TestHourlyRateElastiCacheServerlessUnknownEngineIsUnpriced confirms an
// unrecognized engine errors as ErrUnpriced, not a silent $0.
func TestHourlyRateElastiCacheServerlessUnknownEngineIsUnpriced(t *testing.T) {
	catalog := elastiCacheServerlessCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "elasticache_serverless", InstanceType: "keydb"}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("err = %v, want ErrUnpriced for an unrecognized engine", err)
	}
}

// TestHourlyRateElastiCacheServerlessMissingEngineErrors confirms a
// missing engine fails loudly — every real aws_elasticache_serverless_cache
// always declares this required attribute.
func TestHourlyRateElastiCacheServerlessMissingEngineErrors(t *testing.T) {
	catalog := elastiCacheServerlessCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "elasticache_serverless"}); err == nil {
		t.Error("HourlyRate(no engine) = nil error, want an error")
	}
}

func redshiftCatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "redshift_node_instance_hourly": {"dc2.large": 0.25, "ra3.xlplus": 1.086}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// TestHourlyRateRedshiftPricesRealNodeTypeTimesCount confirms a real
// multi-node Redshift cluster prices as node-type rate x real
// number_of_nodes — explicitly not the old flat ra3.large-only stand-in,
// and explicitly not rate x count² (same Count-double-multiply regression
// class as msk_cluster/glue_job's tests).
func TestHourlyRateRedshiftPricesRealNodeTypeTimesCount(t *testing.T) {
	catalog := redshiftCatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "redshift", InstanceType: "ra3.xlplus", Count: 3})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 1.086 * 3
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (1.086 x 3, not x 9)", rate, want)
	}
}

// TestHourlyRateRedshiftDefaultsToOneNodeWhenCountUnset confirms a
// single-node cluster (number_of_nodes unset — Terraform's own real
// default) prices as exactly one node's rate, via resourceCount's
// existing Count<=0 fallback, not an invented floor added in the
// "redshift" case itself.
func TestHourlyRateRedshiftDefaultsToOneNodeWhenCountUnset(t *testing.T) {
	catalog := redshiftCatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "redshift", InstanceType: "dc2.large"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if rate != 0.25 {
		t.Errorf("rate = %v, want 0.25 (1 node)", rate)
	}
}

// TestHourlyRateRedshiftUnknownNodeTypeIsUnpriced confirms an unrecognized
// node_type errors as ErrUnpriced, not a silent $0.
func TestHourlyRateRedshiftUnknownNodeTypeIsUnpriced(t *testing.T) {
	catalog := redshiftCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "redshift", InstanceType: "rg.12xlarge"}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("err = %v, want ErrUnpriced for an unrecognized node_type", err)
	}
}

// TestHourlyRateRedshiftMissingNodeTypeErrors confirms a missing node_type
// fails loudly — a real, required Terraform/CloudFormation/Pulumi
// attribute.
func TestHourlyRateRedshiftMissingNodeTypeErrors(t *testing.T) {
	catalog := redshiftCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "redshift", Count: 3}); err == nil {
		t.Error("HourlyRate(no node_type) = nil error, want an error")
	}
}

func openSearchCatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "opensearch_instance_hourly": {"m5.large.search": 0.142, "r6g.large.search": 0.167}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// TestHourlyRateOpenSearchPricesRealInstanceTypeTimesCount confirms a
// real 3-data-node domain prices as instance-type rate x real
// cluster_config.instance_count, not the old flat m5.large.search-only
// stand-in.
func TestHourlyRateOpenSearchPricesRealInstanceTypeTimesCount(t *testing.T) {
	catalog := openSearchCatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "opensearch_domain", InstanceType: "r6g.large.search", Count: 3})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 0.167 * 3
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (0.167 x 3, not x 9)", rate, want)
	}
}

// TestHourlyRateOpenSearchUnknownInstanceTypeIsUnpriced confirms an
// unrecognized instance_type errors as ErrUnpriced.
func TestHourlyRateOpenSearchUnknownInstanceTypeIsUnpriced(t *testing.T) {
	catalog := openSearchCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "opensearch_domain", InstanceType: "c6g.4xlarge.search", Count: 1}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("err = %v, want ErrUnpriced for an unrecognized instance_type", err)
	}
}

// TestHourlyRateOpenSearchMissingInstanceTypeErrors confirms a missing
// instance_type fails loudly.
func TestHourlyRateOpenSearchMissingInstanceTypeErrors(t *testing.T) {
	catalog := openSearchCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "opensearch_domain", Count: 3}); err == nil {
		t.Error("HourlyRate(no instance_type) = nil error, want an error")
	}
}

func elastiCacheCatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "elasticache_node_engine_hourly": {"cache.r6g.large_redis": 0.226, "cache.r6g.large_valkey": 0.163}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// TestHourlyRateElastiCacheClusterPricesRealNodeEngineTimesCount confirms
// a real replication group prices as (node_type, engine) rate x real node
// count, and that the same node type resolves to a genuinely different
// price for a different engine (not the old flat cache.t3.micro/Redis-only
// stand-in).
func TestHourlyRateElastiCacheClusterPricesRealNodeEngineTimesCount(t *testing.T) {
	catalog := elastiCacheCatalogFixture(t)

	redisRate, err := catalog.HourlyRate(model.Resource{Type: "elasticache_cluster", InstanceType: "cache.r6g.large_redis", Count: 3})
	if err != nil {
		t.Fatalf("HourlyRate(redis): %v", err)
	}
	wantRedis := 0.226 * 3
	if diff := redisRate - wantRedis; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("redis rate = %v, want %v", redisRate, wantRedis)
	}

	valkeyRate, err := catalog.HourlyRate(model.Resource{Type: "elasticache_cluster", InstanceType: "cache.r6g.large_valkey", Count: 3})
	if err != nil {
		t.Fatalf("HourlyRate(valkey): %v", err)
	}
	wantValkey := 0.163 * 3
	if diff := valkeyRate - wantValkey; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("valkey rate = %v, want %v (must not pick redis's rate)", valkeyRate, wantValkey)
	}
}

// TestHourlyRateElastiCacheClusterUnknownNodeEngineIsUnpriced confirms an
// unrecognized node_type/engine combination errors as ErrUnpriced.
func TestHourlyRateElastiCacheClusterUnknownNodeEngineIsUnpriced(t *testing.T) {
	catalog := elastiCacheCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "elasticache_cluster", InstanceType: "cache.m7g.xlarge_memcached", Count: 1}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("err = %v, want ErrUnpriced for an unrecognized node_type/engine", err)
	}
}

// TestHourlyRateElastiCacheClusterMissingNodeTypeErrors confirms a missing
// InstanceType fails loudly.
func TestHourlyRateElastiCacheClusterMissingNodeTypeErrors(t *testing.T) {
	catalog := elastiCacheCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "elasticache_cluster", Count: 3}); err == nil {
		t.Error("HourlyRate(no node_type) = nil error, want an error")
	}
}

func m2CatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "m2_instance_engine_hourly": {"m5.large_microfocus": 5.55, "m5.large_bluage": 0.31}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// TestHourlyRateM2EnvironmentPricesRealInstanceEngineTimesDesiredCapacity
// confirms an m2_environment's rate is (instance_type, engine_type) rate x
// real high_availability_config.desired_capacity (parsed into resource.Count),
// and that the same instance type resolves to a genuinely different price
// for the two real engines (Enterprise Server/microfocus is real-world
// ~18x pricier per vCPU than Blu Age Runtime/bluage — not a typo).
func TestHourlyRateM2EnvironmentPricesRealInstanceEngineTimesDesiredCapacity(t *testing.T) {
	catalog := m2CatalogFixture(t)

	// The provider's own spelling of the type, "M2." prefix included.
	if got, err := catalog.HourlyRate(model.Resource{Type: "m2_environment", InstanceType: "m2.m5.large_bluage"}); err != nil || got != 0.31 {
		t.Errorf("m2.m5.large_bluage = %v, %v, want 0.31", got, err)
	}

	microfocusRate, err := catalog.HourlyRate(model.Resource{Type: "m2_environment", InstanceType: "m5.large_microfocus", Count: 2})
	if err != nil {
		t.Fatalf("HourlyRate(microfocus): %v", err)
	}
	wantMicrofocus := 5.55 * 2
	if diff := microfocusRate - wantMicrofocus; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("microfocus rate = %v, want %v", microfocusRate, wantMicrofocus)
	}

	bluageRate, err := catalog.HourlyRate(model.Resource{Type: "m2_environment", InstanceType: "m5.large_bluage", Count: 2})
	if err != nil {
		t.Fatalf("HourlyRate(bluage): %v", err)
	}
	wantBluage := 0.31 * 2
	if diff := bluageRate - wantBluage; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("bluage rate = %v, want %v (must not pick microfocus's rate)", bluageRate, wantBluage)
	}
}

// TestHourlyRateM2EnvironmentNoHAConfigDefaultsToSingleInstance confirms an
// m2_environment with no high_availability_config block (Count left at its
// zero value by the parser) prices as exactly 1 instance, matching a real
// M2 environment's default (no HighAvailabilityConfig = single instance).
func TestHourlyRateM2EnvironmentNoHAConfigDefaultsToSingleInstance(t *testing.T) {
	catalog := m2CatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "m2_environment", InstanceType: "m5.large_microfocus"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if diff := rate - 5.55; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want 5.55 (1 instance, no desired_capacity multiplier)", rate)
	}
}

// TestHourlyRateM2EnvironmentUnknownInstanceEngineIsUnpriced confirms an
// unrecognized instance_type/engine_type combination errors as ErrUnpriced.
func TestHourlyRateM2EnvironmentUnknownInstanceEngineIsUnpriced(t *testing.T) {
	catalog := m2CatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "m2_environment", InstanceType: "c5.2xlarge_microfocus", Count: 1}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("err = %v, want ErrUnpriced for an unrecognized instance_type/engine_type", err)
	}
}

// TestHourlyRateM2EnvironmentMissingInstanceTypeErrors confirms a missing
// InstanceType fails loudly.
func TestHourlyRateM2EnvironmentMissingInstanceTypeErrors(t *testing.T) {
	catalog := m2CatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "m2_environment", Count: 2}); err == nil {
		t.Error("HourlyRate(no instance_type) = nil error, want an error")
	}
}

func vpcEndpointCatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {
        "vpc_endpoint_gateway": 0,
        "vpc_endpoint_interface": 0.01,
        "vpc_endpoint_gatewayloadbalancer": 0.01,
        "vpc_endpoint_resource": 0.02
      }
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// TestHourlyRateVpcEndpointRemapsByRealType is synthetic-fixture regression
// coverage (independent of the repo's live data/prices.json) for the
// Round 7 sweep fix to a real production bug: every vpc_endpoint used to be
// charged the exact same flat Interface/PrivateLink rate regardless of its
// real declared vpc_endpoint_type, silently overcharging free Gateway
// endpoints (S3/DynamoDB) and mispricing GatewayLoadBalancer/Resource
// endpoints. Confirms each real type remaps to its own catalog key, and
// that a real subnet_ids count (one ENI billed per AZ, carried as
// resource.Count) multiplies through Interface's rate via the generic
// resourceCount step, not a Gateway endpoint's real $0.
func TestHourlyRateVpcEndpointRemapsByRealType(t *testing.T) {
	catalog := vpcEndpointCatalogFixture(t)

	gatewayRate, err := catalog.HourlyRate(model.Resource{Type: "vpc_endpoint", VpcEndpointType: "Gateway", Count: 3})
	if err != nil {
		t.Fatalf("HourlyRate(Gateway): %v", err)
	}
	if gatewayRate != 0 {
		t.Errorf("Gateway rate = %v, want exactly 0 regardless of subnet count", gatewayRate)
	}

	interfaceRate, err := catalog.HourlyRate(model.Resource{Type: "vpc_endpoint", VpcEndpointType: "Interface", Count: 3})
	if err != nil {
		t.Fatalf("HourlyRate(Interface): %v", err)
	}
	if diff := interfaceRate - 0.03; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("Interface rate = %v, want 0.03 (0.01/hr x 3 AZs)", interfaceRate)
	}

	gwlbeRate, err := catalog.HourlyRate(model.Resource{Type: "vpc_endpoint", VpcEndpointType: "GatewayLoadBalancer", Count: 1})
	if err != nil {
		t.Fatalf("HourlyRate(GatewayLoadBalancer): %v", err)
	}
	if diff := gwlbeRate - 0.01; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("GatewayLoadBalancer rate = %v, want 0.01", gwlbeRate)
	}

	resourceRate, err := catalog.HourlyRate(model.Resource{Type: "vpc_endpoint", VpcEndpointType: "Resource"})
	if err != nil {
		t.Fatalf("HourlyRate(Resource): %v", err)
	}
	if diff := resourceRate - 0.02; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("Resource rate = %v, want 0.02", resourceRate)
	}

	unsetTypeRate, err := catalog.HourlyRate(model.Resource{Type: "vpc_endpoint", Count: 3})
	if err != nil {
		t.Fatalf("HourlyRate(unset vpc_endpoint_type): %v", err)
	}
	if unsetTypeRate != 0 {
		t.Errorf("unset vpc_endpoint_type rate = %v, want exactly 0 (Terraform/CloudFormation both default to Gateway)", unsetTypeRate)
	}
}

// TestHourlyRateVpcEndpointServiceNetworkIsUnpriced confirms ServiceNetwork
// (a real Terraform/CloudFormation/Pulumi enum value with no confirmed real
// AWS SKU found in the Round 7 sweep) returns ErrUnpriced rather than
// silently defaulting to 0 or to another type's rate.
func TestHourlyRateVpcEndpointServiceNetworkIsUnpriced(t *testing.T) {
	catalog := vpcEndpointCatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "vpc_endpoint", VpcEndpointType: "ServiceNetwork"}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("err = %v, want ErrUnpriced for ServiceNetwork", err)
	}
}

func route53HealthCheckCatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {
        "route53_health_check": 0.000684931506849315,
        "route53_health_check_option": 0.001369863013698630,
        "fms_policy": 0.136986301369863,
        "route53recoverycontrolconfig_cluster": 2.5
      }
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// TestHourlyRateRoute53HealthCheckOptionalFeaturesStack is synthetic-
// fixture regression coverage (independent of the repo's live
// data/prices.json) for the Round 7 sweep refinement: each real declared
// optional feature (HTTPS, string matching, fast request_interval,
// latency measurement) adds its own separate surcharge on top of the flat
// base rate, not a single flat "any optional feature" charge.
func TestHourlyRateRoute53HealthCheckOptionalFeaturesStack(t *testing.T) {
	catalog := route53HealthCheckCatalogFixture(t)

	baseRate, err := catalog.HourlyRate(model.Resource{Type: "route53_health_check"})
	if err != nil {
		t.Fatalf("HourlyRate(no optional features): %v", err)
	}
	if diff := baseRate - 0.000684931506849315; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("base rate = %v, want 0.000684931506849315 (no surcharge)", baseRate)
	}

	twoFeatureRate, err := catalog.HourlyRate(model.Resource{Type: "route53_health_check", Route53HealthCheckOptionalFeatures: 2})
	if err != nil {
		t.Fatalf("HourlyRate(2 optional features): %v", err)
	}
	wantTwoFeature := 0.000684931506849315 + 2*0.001369863013698630
	if diff := twoFeatureRate - wantTwoFeature; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("2-feature rate = %v, want %v (base + 2x surcharge)", twoFeatureRate, wantTwoFeature)
	}
}

func acmCertificateExportCatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {
        "acm_certificate_export_standard": 0.0007990867579908676,
        "acm_certificate_export_wildcard": 0.009018264840182647
      }
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// TestHourlyRateACMCertificateExportSurcharge is synthetic-fixture
// regression coverage (independent of the repo's live data/prices.json)
// for AWS's 2026 public-certificate export feature: a certificate with no
// exportable domains is free, and each real exportable standard/wildcard
// FQDN adds its own separate, differently-rated surcharge — confirmed
// end-to-end against the real bulk rates ($7.00 standard / $79.00
// wildcard, amortized to monthly here) via the CLI before this test was
// written.
func TestHourlyRateACMCertificateExportSurcharge(t *testing.T) {
	catalog := acmCertificateExportCatalogFixture(t)

	freeRate, err := catalog.HourlyRate(model.Resource{Type: "acm_certificate"})
	if err != nil {
		t.Fatalf("HourlyRate(no exportable domains): %v", err)
	}
	if freeRate != 0 {
		t.Errorf("rate = %v, want 0 for a certificate with no exportable domains", freeRate)
	}

	mixedRate, err := catalog.HourlyRate(model.Resource{Type: "acm_certificate", ACMCertificateStandardDomains: 2, ACMCertificateWildcardDomains: 1})
	if err != nil {
		t.Fatalf("HourlyRate(2 standard + 1 wildcard): %v", err)
	}
	want := 2*0.0007990867579908676 + 1*0.009018264840182647
	if diff := mixedRate - want; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("rate = %v, want %v (2 standard + 1 wildcard surcharge)", mixedRate, want)
	}
}

// TestHourlyRateACMCertificateExportUnpricedWhenRegionHasNoRate is
// regression coverage for a real gap the full multi-region regen surfaced:
// me-central-2's bulk catalog has no "ACM" service code at all, so
// acm_certificate_export_standard/wildcard are absent from that region's
// resourceHourly — a bare map lookup would silently default to $0 (a false
// "this is genuinely free" answer) for an exportable certificate there.
// HourlyRate must instead report ErrUnpriced, exactly like every other
// confirmed-absent AWS rate in this catalog, and only for the affected
// domain category — a non-exported certificate (both counts 0) stays free
// even in a region missing these rates entirely.
func TestHourlyRateACMCertificateExportUnpricedWhenRegionHasNoRate(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "me-central-2"},
  "regions": {
    "me-central-2": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"fms_policy": 0.136986301369863}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "me-central-2")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	freeRate, err := catalog.HourlyRate(model.Resource{Type: "acm_certificate"})
	if err != nil {
		t.Fatalf("HourlyRate(no exportable domains, rate-less region): %v", err)
	}
	if freeRate != 0 {
		t.Errorf("rate = %v, want 0 for a non-exported certificate even where the export rate is missing", freeRate)
	}

	if _, err := catalog.HourlyRate(model.Resource{Type: "acm_certificate", ACMCertificateStandardDomains: 1}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("err = %v, want ErrUnpriced for a standard exportable domain in a region with no published rate", err)
	}
	if _, err := catalog.HourlyRate(model.Resource{Type: "acm_certificate", ACMCertificateWildcardDomains: 1}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("err = %v, want ErrUnpriced for a wildcard exportable domain in a region with no published rate", err)
	}
}

// TestHourlyRateFmsPolicyAndRoute53RecoveryControlClusterAreFlatRates
// confirms both Round 7 sweep additions price at their real flat
// per-resource rate through the generic resourceHourly lookup — neither
// needs a special-cased switch branch since AWS charges the same rate
// regardless of what the resource declares.
func TestHourlyRateFmsPolicyAndRoute53RecoveryControlClusterAreFlatRates(t *testing.T) {
	catalog := route53HealthCheckCatalogFixture(t)

	fmsRate, err := catalog.HourlyRate(model.Resource{Type: "fms_policy"})
	if err != nil {
		t.Fatalf("HourlyRate(fms_policy): %v", err)
	}
	if diff := fmsRate - 0.136986301369863; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("fms_policy rate = %v, want 0.136986301369863", fmsRate)
	}

	arcRate, err := catalog.HourlyRate(model.Resource{Type: "route53recoverycontrolconfig_cluster"})
	if err != nil {
		t.Fatalf("HourlyRate(route53recoverycontrolconfig_cluster): %v", err)
	}
	if arcRate != 2.5 {
		t.Errorf("route53recoverycontrolconfig_cluster rate = %v, want 2.5", arcRate)
	}
}

// TestHourlyRateEMRClusterSumsMasterAndCore confirms an emr_cluster's rate
// is (master EC2 + master EMR markup) + coreCount * (core EC2 + core EMR
// markup) — each node type's plain EC2 rate plus EMR's own per-instance-hour
// fee, summed across exactly 1 master node and the declared core fleet size.
func TestHourlyRateEMRClusterSumsMasterAndCore(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.xlarge": 0.192, "r5.2xlarge": 0.504},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "emr_instance_type_hourly": {"m5.xlarge": 0.048, "r5.2xlarge": 0.126}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{
		Type:                 "emr_cluster",
		InstanceType:         "m5.xlarge",
		EMRCoreInstanceType:  "r5.2xlarge",
		EMRCoreInstanceCount: 4,
	})
	if err != nil {
		t.Fatalf("HourlyRate(emr_cluster): %v", err)
	}
	want := (0.192 + 0.048) + 4*(0.504+0.126)
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (1 master m5.xlarge + 4 core r5.2xlarge)", rate, want)
	}
}

// TestHourlyRateEMRClusterMasterOnlyOmitsCore confirms a cluster with no
// core_instance_group (EMRCoreInstanceType empty) prices only the master
// node, rather than erroring or assuming a core fleet exists.
func TestHourlyRateEMRClusterMasterOnlyOmitsCore(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.xlarge": 0.192},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "emr_instance_type_hourly": {"m5.xlarge": 0.048}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "emr_cluster", InstanceType: "m5.xlarge"})
	if err != nil {
		t.Fatalf("HourlyRate(emr_cluster): %v", err)
	}
	want := 0.192 + 0.048
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (master only)", rate, want)
	}
}

// TestHourlyRateNeptuneServerlessUsesNCURate mirrors
// TestHourlyRateAuroraServerlessV2UsesACURate for Neptune Serverless's
// assumed 1 NCU floor.
func TestHourlyRateNeptuneServerlessUsesNCURate(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"placeholder": 0},
      "neptune_instance_hourly": {"db.r5.large": 0.348},
      "os_hourly_multiplier": {"linux": 1},
      "neptune_serverless_ncu_hourly": 0.1608
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "neptune_cluster_instance", InstanceType: "db.serverless"})
	if err != nil {
		t.Fatalf("HourlyRate(db.serverless): %v", err)
	}
	if diff := rate - 0.1608; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (1 assumed NCU x 0.1608/NCU-hr)", rate, 0.1608)
	}

	// A real instance_class is priced per-class from neptune_instance_hourly,
	// unaffected by the serverless dispatch.
	realRate, err := catalog.HourlyRate(model.Resource{Type: "neptune_cluster_instance", InstanceType: "db.r5.large"})
	if err != nil {
		t.Fatalf("HourlyRate(db.r5.large): %v", err)
	}
	if realRate != 0.348 {
		t.Errorf("realRate = %v, want the per-class neptune_instance_hourly figure 0.348", realRate)
	}
}

// TestHourlyRateNeptuneServerlessUsesRealMinCapacityWhenResolved mirrors
// TestHourlyRateAuroraServerlessV2UsesRealMinCapacityWhenResolved: a
// resource whose MinCapacity was resolved via pkg/parser's
// clusterServerlessACUIndex cross-reference is priced against that real NCU
// value instead of the assumed 1 NCU floor.
func TestHourlyRateNeptuneServerlessUsesRealMinCapacityWhenResolved(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"placeholder": 0},
      "neptune_instance_hourly": {"db.r5.large": 0.348},
      "os_hourly_multiplier": {"linux": 1},
      "neptune_serverless_ncu_hourly": 0.1608
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "neptune_cluster_instance", InstanceType: "db.serverless", MinCapacity: 5})
	if err != nil {
		t.Fatalf("HourlyRate(db.serverless, MinCapacity=5): %v", err)
	}
	want := 5 * 0.1608
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (real 5 NCU x 0.1608/NCU-hr, not the 1 NCU assumed floor)", rate, want)
	}
}

// TestHourlyRateNeptuneInstancePricedPerRealClass confirms
// neptune_cluster_instance is priced from the real declared instance_class
// (via neptune_instance_hourly), not a single flat db.r5.large-benchmarked
// rate applied to every class — the bug this catalog previously had (see
// docdb_cluster_instance's own equivalent fix for the same bug class).
func TestHourlyRateNeptuneInstancePricedPerRealClass(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"placeholder": 0},
      "neptune_instance_hourly": {"db.r5.large": 0.348, "db.t3.medium": 0.082},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	large, err := catalog.HourlyRate(model.Resource{Type: "neptune_cluster_instance", InstanceType: "db.r5.large"})
	if err != nil {
		t.Fatalf("HourlyRate(db.r5.large): %v", err)
	}
	if large != 0.348 {
		t.Errorf("db.r5.large rate = %v, want 0.348", large)
	}

	medium, err := catalog.HourlyRate(model.Resource{Type: "neptune_cluster_instance", InstanceType: "db.t3.medium"})
	if err != nil {
		t.Fatalf("HourlyRate(db.t3.medium): %v", err)
	}
	if medium != 0.082 {
		t.Errorf("db.t3.medium rate = %v, want 0.082 (not silently mispriced at the db.r5.large rate)", medium)
	}

	if _, err := catalog.HourlyRate(model.Resource{Type: "neptune_cluster_instance", InstanceType: "db.unknown.class"}); err == nil {
		t.Error("expected an unpriced error for an instance class not in neptune_instance_hourly, got nil")
	}
}

// TestHourlyRateBatchComputeEnvironmentEC2PricesMinVCPUFloor confirms an
// EC2-type aws_batch_compute_environment is priced at its min_vcpus floor
// (the vCPU count AWS Batch always maintains), converted to a real instance
// count via ec2_instance_vcpu — NOT at desired_vcpus, which Batch scales
// dynamically and returns to min_vcpus when the job queue is idle (round
// 43). min_vcpus of 0 → a real $0.
func TestHourlyRateBatchComputeEnvironmentEC2PricesMinVCPUFloor(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.large": 0.096},
      "ec2_instance_vcpu": {"m5.large": 2},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"placeholder": 0},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	// min_vcpus 8 / 2 vCPUs-per-m5.large = 4 instances x $0.096/hr. A large
	// desired_vcpus alongside it does NOT inflate the price.
	rate, err := catalog.HourlyRate(model.Resource{
		Type: "batch_compute_environment", BatchComputeEnvironmentType: "EC2",
		InstanceType: "m5.large", MinCapacity: 8, BatchDesiredVCPU: 256,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if want := 4 * 0.096; math.Abs(rate-want) > 1e-9 {
		t.Errorf("rate = %v, want %v (4 instances from min_vcpus=8, not desired_vcpus=256)", rate, want)
	}

	// A non-multiple floor rounds up (5/2 -> 3 instances), never down.
	rounded, err := catalog.HourlyRate(model.Resource{
		Type: "batch_compute_environment", BatchComputeEnvironmentType: "EC2",
		InstanceType: "m5.large", MinCapacity: 5,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if want := 3 * 0.096; math.Abs(rounded-want) > 1e-9 {
		t.Errorf("rounded rate = %v, want %v (ceil(5/2)=3 instances)", rounded, want)
	}

	// SPOT stays unpriced -- no live Spot price is resolvable from bulk data.
	if _, err := catalog.HourlyRate(model.Resource{
		Type: "batch_compute_environment", BatchComputeEnvironmentType: "SPOT",
		InstanceType: "m5.large", MinCapacity: 8,
	}); err == nil {
		t.Error("expected an unpriced error for a SPOT compute environment, got nil")
	}

	// min_vcpus 0 (the common default), only a desired_vcpus set → a real
	// $0: the environment idles at zero vCPUs when its queue drains.
	zero, err := catalog.HourlyRate(model.Resource{
		Type: "batch_compute_environment", BatchComputeEnvironmentType: "EC2",
		InstanceType: "m5.large", BatchDesiredVCPU: 64,
	})
	if err != nil {
		t.Fatalf("HourlyRate(min_vcpus 0): %v", err)
	}
	if zero != 0 {
		t.Errorf("min_vcpus=0 rate = %v, want 0", zero)
	}
}

// TestHourlyRateS3IntelligentTieringAddsMonitoringFee confirms an
// intelligent_tiering S3 bucket's monthly cost includes the real
// Monitoring-Automation-INT per-object fee (applied against the documented
// AssumedS3ObjectCount baseline) on top of its per-GB storage rate, and
// that a plain "standard" bucket of the same size is unaffected.
func TestHourlyRateS3IntelligentTieringAddsMonitoringFee(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023, "intelligent_tiering": 0.023},
      "s3_intelligent_tiering_monitoring_per_1k_objects_monthly": 0.0025,
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"placeholder": 0},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	standardRate, err := catalog.HourlyRate(model.Resource{Type: "s3", SizeGB: 100, VolumeType: "standard"})
	if err != nil {
		t.Fatalf("HourlyRate(standard): %v", err)
	}
	wantStandard := (0.023 * 100) / HoursPerMonth
	if diff := standardRate - wantStandard; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("standard rate = %v, want %v (no monitoring fee)", standardRate, wantStandard)
	}

	itRate, err := catalog.HourlyRate(model.Resource{Type: "s3", SizeGB: 100, VolumeType: "intelligent_tiering"})
	if err != nil {
		t.Fatalf("HourlyRate(intelligent_tiering): %v", err)
	}
	wantIT := (0.023*100 + AssumedS3ObjectCount/1000*0.0025) / HoursPerMonth
	if diff := itRate - wantIT; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("intelligent_tiering rate = %v, want %v (storage + monitoring fee)", itRate, wantIT)
	}
	if itRate <= standardRate {
		t.Errorf("intelligent_tiering rate (%v) should be strictly higher than standard (%v) at the same size", itRate, standardRate)
	}
}

// TestHourlyRateBedrockProvisionedThroughput confirms model_units (carried
// as resource.Count) multiplies the per-model-unit rate looked up by the
// "<model>_<commitment tier>" composite key parser.bedrockModelCatalogKey
// builds, and that an unresolved/unmapped key is an unpriced error, not a
// hard failure.
func TestHourlyRateBedrockProvisionedThroughput(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "bedrock_provisioned_throughput_model_hourly": {"novalite_1month": 55.0}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "bedrock_provisioned_throughput", InstanceType: "novalite_1month", Count: 2})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if rate != 110.0 {
		t.Errorf("rate = %v, want 110.0 (2 model units x $55.00/hr)", rate)
	}

	if _, err := catalog.HourlyRate(model.Resource{Type: "bedrock_provisioned_throughput", InstanceType: "novapro_1month", Count: 1}); err == nil {
		t.Error("HourlyRate with an unmapped model/commitment combination: want an unpriced error, got nil")
	}

	if _, err := catalog.HourlyRate(model.Resource{Type: "bedrock_provisioned_throughput_unresolved", Count: 1}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("HourlyRate(bedrock_provisioned_throughput_unresolved): want not priced (ErrUnpriced), got %v", err)
	}
}

// TestHourlyRateOpenSearchServerlessUsesAssumedOCUFloor confirms an
// opensearchserverless_collection prices at 4 assumed OCUs (2 indexing + 2
// search) x the real per-OCU rate.
func TestHourlyRateOpenSearchServerlessUsesAssumedOCUFloor(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "opensearchserverless_ocu_hourly": 0.24
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	rate, err := catalog.HourlyRate(model.Resource{Type: "opensearchserverless_collection"})
	if err != nil {
		t.Fatalf("HourlyRate(opensearchserverless_collection): %v", err)
	}
	want := 4 * 0.24
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (4 assumed OCU x 0.24/OCU-hr)", rate, want)
	}
}

// testDiscountCatalog is a small, self-contained fixture for
// ApplyPriceOverrides tests — deterministic rates independent of whatever
// data/prices.json currently holds.
func testDiscountCatalog(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.large": 0.096},
      "rds_instance_hourly": {"db.t3.medium": 0.30},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

func TestApplyPriceOverridesDiscountsMatchingType(t *testing.T) {
	catalog := testDiscountCatalog(t)
	r := model.Resource{Type: "ec2", InstanceType: "m5.large"}

	before, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate before override: %v", err)
	}

	catalog.ApplyPriceOverrides(map[string]float64{"ec2": 0.10})

	after, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate after override: %v", err)
	}

	want := before * 0.90
	if diff := after - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("discounted rate = %v, want %v (10%% off %v)", after, want, before)
	}
}

func TestApplyPriceOverridesDoesNotAffectOtherTypes(t *testing.T) {
	catalog := testDiscountCatalog(t)
	rdsResource := model.Resource{Type: "rds", InstanceType: "db.t3.medium"}

	before, err := catalog.HourlyRate(rdsResource)
	if err != nil {
		t.Fatalf("HourlyRate before override: %v", err)
	}

	catalog.ApplyPriceOverrides(map[string]float64{"ec2": 0.10})

	after, err := catalog.HourlyRate(rdsResource)
	if err != nil {
		t.Fatalf("HourlyRate after override: %v", err)
	}
	if after != before {
		t.Errorf("rds rate = %v, want unchanged %v (override only names ec2)", after, before)
	}
}

func TestApplyPriceOverridesNilIsANoop(t *testing.T) {
	catalog := testDiscountCatalog(t)
	r := model.Resource{Type: "ec2", InstanceType: "m5.large"}

	before, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate before: %v", err)
	}

	catalog.ApplyPriceOverrides(nil)

	after, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate after: %v", err)
	}
	if after != before {
		t.Errorf("rate = %v, want unchanged %v (nil override map must be a no-op)", after, before)
	}
}

// TestHourlyRateUndeclaredVolumeTypeDefaultsToGP2 is a regression test:
// HourlyRate's ec2/ebs/rds cases used to default an unset VolumeType to
// "gp3" when computing storage cost — but AWS's real default (EC2
// CreateVolume, RDS CreateDBInstance) when no volume/storage type is
// declared is "gp2", not "gp3". Since gp3 is billed ~20% cheaper per
// GB-month than gp2, defaulting to it silently underpriced every EC2 root
// volume / standalone EBS volume / RDS instance storage that didn't
// explicitly declare a type. This confirms the fallback now matches the
// gp2 rate, not the gp3 rate.
func TestHourlyRateUndeclaredVolumeTypeDefaultsToGP2(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10, "gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "rds_instance_hourly": {"db.t3.micro": 0.017},
      "rds_storage_single_az_per_gb_month": {"gp2": 0.10},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	// rds storage uses its own real rds_storage_single_az_per_gb_month
	// rate (see pkg/pricing.rdsStoragePerGBMonthPrices' doc comment for
	// why it's a real, separate SKU from plain EC2 EBS's equivalent) --
	// happens to be the same $0.10/GB-mo as EC2/EBS's gp2 rate in this
	// fixture only to keep this test's single shared wantGP2Hourly figure
	// meaningful across all 3 cases; the real catalog's two rates are NOT
	// generally equal (see TestHourlyRateRDSStorageUsesRDSOwnRateNotEBS).
	gp2MonthlyPerGB := 0.10
	wantGP2Hourly := monthlyToHourly(gp2MonthlyPerGB * 100)

	cases := []struct {
		name     string
		resource model.Resource
		base     float64 // non-storage hourly component to subtract out
	}{
		{"ec2 root volume", model.Resource{Type: "ec2", InstanceType: "t3.micro", OS: "linux", SizeGB: 100}, 0.0104},
		{"standalone ebs", model.Resource{Type: "ebs", SizeGB: 100}, 0},
		{"rds storage", model.Resource{Type: "rds", InstanceType: "db.t3.micro", SizeGB: 100}, 0.017},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hourly, err := catalog.HourlyRate(tc.resource)
			if err != nil {
				t.Fatalf("HourlyRate: %v", err)
			}
			storageHourly := hourly - tc.base
			if math.Abs(storageHourly-wantGP2Hourly) > 0.0000001 {
				t.Errorf("storage component = %v, want %v (gp2 rate — must not silently default to the cheaper gp3 rate)", storageHourly, wantGP2Hourly)
			}
		})
	}
}

// TestHourlyRateDynamoDBOnDemandUsesRealConsumedCapacity is the on-demand
// counterpart to TestHourlyRateDynamoDBAddsGSICapacityOnTopOfTable: a
// dynamodb_table with DynamoMode "on-demand" and real declared read/write
// request units (from a --usage file, or --with-usage's live CloudWatch
// data) must price from real
// (ReadRequestUnits*rate + WriteRequestUnits*rate), not the flat
// assumed-baseline heuristic — and, separately, without one declared at
// all, must still fall back to that same flat heuristic rather than $0.
func TestHourlyRateDynamoDBOnDemandUsesRealConsumedCapacity(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10, "gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"dynamodb_table": 0.0039},
      "dynamo_rcu_price_per_unit_monthly": 0.0949,
      "dynamo_wcu_price_per_unit_monthly": 0.4745,
      "usage_based_per_unit_rates": {"dynamodb_table": 0.000000125, "dynamodb_table_write": 0.000000625},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	noUsage := model.Resource{Type: "dynamodb_table", DynamoMode: "on-demand"}
	noUsageRate, err := catalog.HourlyRate(noUsage)
	if err != nil {
		t.Fatalf("HourlyRate(noUsage): %v", err)
	}
	// No request data: an on-demand table is priced per request at an
	// assumed volume (1M reads + 1M writes, disclosed), not the provisioned
	// 5 RCU/5 WCU baseline (a capacity an on-demand table doesn't have).
	read, write, ok := catalog.dynamoOnDemandRates("")
	if !ok {
		t.Fatal("fixture catalog should carry on-demand per-request rates")
	}
	if want := monthlyToHourly(AssumedMonthlyRequests*read + AssumedMonthlyRequests*write); math.Abs(noUsageRate-want) > 1e-12 {
		t.Errorf("HourlyRate(noUsage) = %v, want %v (assumed per-request volume, not $0 and not provisioned capacity)", noUsageRate, want)
	}

	withUsage := model.Resource{
		Type: "dynamodb_table", DynamoMode: "on-demand",
		DynamoDBOnDemandReadRequestUnits:  1_000_000,
		DynamoDBOnDemandWriteRequestUnits: 500_000,
	}
	rate, err := catalog.HourlyRate(withUsage)
	if err != nil {
		t.Fatalf("HourlyRate(withUsage): %v", err)
	}
	wantMonthly := 1_000_000*0.000000125 + 500_000*0.000000625
	wantHourly := monthlyToHourly(wantMonthly)
	if math.Abs(rate-wantHourly) > 1e-9 {
		t.Errorf("HourlyRate(withUsage) = %v, want %v (real RRU/WRU * real rates, not the flat baseline)", rate, wantHourly)
	}
	if math.Abs(rate-noUsageRate) < 1e-9 {
		t.Errorf("HourlyRate(withUsage) = %v, must differ from the flat-baseline fallback %v", rate, noUsageRate)
	}
}

// An arm64 function (or one with extra ephemeral storage) that declares no
// memory, duration or requests was priced from the catalog's flat
// lambda_function figure, which is the x86 rate: found by verifying `usage
// init --for` round-trips (the generated file re-priced it at arm64).
func TestHourlyRateLambdaAssumedVolumeHonoursArchitecture(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"lambda_function": 0.0019863047945205482},
      "usage_based_per_unit_rates": {"lambda_function": 0.0000002},
      "lambda_per_gb_second_usd": 0.0000166667,
      "lambda_per_gb_second_arm_usd": 0.0000133334,
      "lambda_ephemeral_per_gb_second_usd": 0.0000000309,
      "lambda_ephemeral_per_gb_second_arm_usd": 0.0000000247,
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	monthly := func(r model.Resource) float64 {
		t.Helper()
		h, err := catalog.HourlyRate(r)
		if err != nil {
			t.Fatal(err)
		}
		return math.Round(h*HoursPerMonth*100) / 100
	}
	gbs := float64(AssumedMonthlyRequests) * AssumedLambdaMemoryGB * AssumedLambdaAvgDurationSeconds
	req := float64(AssumedMonthlyRequests) * 0.0000002

	if got, want := monthly(model.Resource{Type: "lambda_function"}), math.Round((req+gbs*0.0000166667)*100)/100; got != want {
		t.Errorf("x86 assumed = %v, want %v (unchanged)", got, want)
	}
	if got, want := monthly(model.Resource{Type: "lambda_function", LambdaArchitecture: "arm64"}), math.Round((req+gbs*0.0000133334)*100)/100; got != want {
		t.Errorf("arm64 assumed = %v, want %v (arm64 GB-second rate)", got, want)
	}
	// 10 GB ephemeral: 9.5 GB billable x requests x duration.
	eph := float64(AssumedMonthlyRequests) * 9.5 * AssumedLambdaAvgDurationSeconds * 0.0000000309
	if got, want := monthly(model.Resource{Type: "lambda_function", LambdaEphemeralStorageMB: 10240}), math.Round((req+gbs*0.0000166667+eph)*100)/100; got != want {
		t.Errorf("x86 + 10 GB ephemeral assumed = %v, want %v", got, want)
	}
}
