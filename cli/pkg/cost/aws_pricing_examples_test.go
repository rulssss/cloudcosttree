package cost

import (
	"errors"
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Worked examples from AWS's own pricing pages (read 2026-12-02), priced by
// the real engine against the real us-east-1 catalog: a check of the
// formula and the catalog together. Two documented conventions differ from
// the pages and are applied to the expected values:
//   - list price: no account-level free tier is subtracted (decision
//     2026-12-02; the pages' examples subtract it);
//   - a month is 730 hours (the AWS Pricing Calculator's convention; some
//     page examples use a 30- or 31-day month).
//
// Rates are written exactly as the page states them, so a change in AWS's
// price shows up here as well as in the catalog checks.
type awsExample struct {
	name    string // page and example
	r       model.Resource
	monthly float64 // what AWS's numbers give under the conventions above
}

func checkAWSExamples(t *testing.T, cases []awsExample) {
	t.Helper()
	c := realCatalog(t)
	for _, tc := range cases {
		h, err := c.HourlyRate(tc.r)
		got := h * HoursPerMonth
		// 0.1%: AWS states some rates per second and the catalog per hour.
		if err != nil || math.Abs(got-tc.monthly) > 0.001*tc.monthly+1e-9 {
			t.Errorf("%s: monthly = %.6f, err = %v; AWS gives %.6f", tc.name, got, err, tc.monthly)
		}
	}
}

func TestAWSPricingExamplesComputeAndStorage(t *testing.T) {
	const hourlyFromSecond = 3600.0
	checkAWSExamples(t, []awsExample{
		// aws.amazon.com/lambda/pricing, "Ephemeral storage, Example 3: BERT
		// inference": 6M requests, 280 ms, 4096 MB, 2048 MB ephemeral.
		// 6M x $0.20/M + 6,720,000 GB-s x $0.0000166667 + (2048-512) MB:
		// 2,520,000 GB-s x $0.0000000309.
		{"lambda BERT inference", model.Resource{Type: "lambda_function", Name: "bert", MonthlyUsageQuantity: 6e6,
			LambdaAvgDurationMs: 280, LambdaMemoryMB: 4096, LambdaEphemeralStorageMB: 2048},
			6*0.20 + 6_720_000*0.0000166667 + 2_520_000*0.0000000309},
		// Lambda "Ephemeral storage, Example 1: Mobile application backend":
		// 3M requests, 120 ms, 1536 MB: 540,000 GB-s.
		{"lambda mobile backend", model.Resource{Type: "lambda_function", Name: "mobile", MonthlyUsageQuantity: 3e6,
			LambdaAvgDurationMs: 120, LambdaMemoryMB: 1536},
			3*0.20 + 540_000*0.0000166667},

		// aws.amazon.com/fargate/pricing, Example 1 (Linux/x86: $0.000011244
		// per vCPU-s, $0.000001235 per GB-s, $0.0000000308 per GB-s of
		// ephemeral storage beyond the 20 GB included), one task, 1 vCPU,
		// 2 GB, 30 GB ephemeral, running all month.
		{"fargate linux x86", model.Resource{Type: "ecs_service", Name: "x86", PodVCPU: 1, PodMemoryGB: 2, SizeGB: 30},
			HoursPerMonth * hourlyFromSecond * (0.000011244 + 2*0.000001235 + 10*0.0000000308)},
		// Fargate Example 2 (Linux/ARM: $0.0000089944, $0.0000009889).
		{"fargate linux arm", model.Resource{Type: "ecs_service", Name: "arm", PodVCPU: 1, PodMemoryGB: 2, SizeGB: 30, ECSCPUArchitecture: "ARM64"},
			HoursPerMonth * hourlyFromSecond * (0.0000089944 + 2*0.0000009889 + 10*0.0000000308)},
		// Fargate Example 4 (Windows) states $0.0000254167/vCPU-s and
		// $0.0000027778/GB-s, about twice what AWS's Price List bills today
		// (USE1-Fargate-Windows-vCPU-Hours:perCPU $0.046552/h,
		// -GB-Hours $0.00511175/h; the OS license $0.046/vCPU-h matches):
		// the page's example is out of date, the Price List is what AWS
		// bills (checked 2026-12-02).
		{"fargate windows", model.Resource{Type: "ecs_service", Name: "win", PodVCPU: 1, PodMemoryGB: 2, ECSOperatingSystemFamily: "WINDOWS_SERVER_2019_FULL"},
			HoursPerMonth * (0.046552 + 0.046 + 2*0.00511175)},

		// aws.amazon.com/ebs/pricing, a full month of each example volume.
		// The page's examples use "a region that charges" generic rates; the
		// us-east-1 Price List rates are used here. Ex 1 gp3: 2,000 GB x
		// $0.08 + (10,000 - 3,000 free) IOPS x $0.005 + (500 - 125 free) MB/s
		// x $0.04 (EBS:VolumeP-Throughput.gp3, the page's example uses $0.06).
		{"ebs gp3", model.Resource{Type: "ebs", Name: "gp3", VolumeType: "gp3", SizeGB: 2000, IOPS: 10000, Throughput: 500},
			2000*0.08 + 7000*0.005 + 375*0.04},
		// Ex 3 io2 volume B: 2,000 GB x $0.125 + 32,000 IOPS x $0.065 +
		// 28,000 IOPS x $0.0455 (EBS:VolumeP-IOPS.io2.tier2; the page rounds
		// it to $0.046).
		{"ebs io2 tiered iops", model.Resource{Type: "ebs", Name: "io2", VolumeType: "io2", SizeGB: 2000, IOPS: 60000},
			2000*0.125 + 32000*0.065 + 28000*0.0455},
		// Ex 4 io1: 2,000 GB x $0.125 + 1,000 IOPS x $0.065.
		{"ebs io1", model.Resource{Type: "ebs", Name: "io1", VolumeType: "io1", SizeGB: 2000, IOPS: 1000},
			2000*0.125 + 1000*0.065},
		{"ebs gp2", model.Resource{Type: "ebs", Name: "gp2", VolumeType: "gp2", SizeGB: 2000}, 2000 * 0.10},
		{"ebs st1", model.Resource{Type: "ebs", Name: "st1", VolumeType: "st1", SizeGB: 2000}, 2000 * 0.045},
		{"ebs sc1", model.Resource{Type: "ebs", Name: "sc1", VolumeType: "sc1", SizeGB: 2000}, 2000 * 0.015},

		// aws.amazon.com/vpc/pricing: NAT gateway $0.045/hour + $0.045/GB
		// processed (the page's example is Ohio, same rates as N. Virginia).
		{"nat gateway 100 GB", model.Resource{Type: "nat_gateway", Name: "nat", NATDataGB: 100},
			HoursPerMonth*0.045 + 100*0.045},
		// VPC pricing, public IPv4: $0.005/hour per address.
		{"public ipv4 (eip)", model.Resource{Type: "eip", Name: "ip"}, HoursPerMonth * 0.005},

		// aws.amazon.com/kms/pricing: $1/month per key.
		{"kms key", model.Resource{Type: "kms_key", Name: "k"}, 1},
		// aws.amazon.com/secrets-manager/pricing: $0.40 per secret-month.
		{"secrets manager secret", model.Resource{Type: "secretsmanager", Name: "s"}, 0.40},

		// aws.amazon.com/eks/pricing: $0.10/cluster-hour standard support,
		// $0.60 extended ($0.10 + $0.50).
		{"eks standard support", model.Resource{Type: "eks_cluster", Name: "eks"}, HoursPerMonth * 0.10},
		{"eks extended support", model.Resource{Type: "eks_cluster", Name: "eks-ext", EKSUpgradePolicySupportType: "EXTENDED"},
			HoursPerMonth * 0.60},
	})
}

func TestAWSPricingExamplesDatabasesAndCaches(t *testing.T) {
	checkAWSExamples(t, []awsExample{
		// docs.aws.amazon.com/AmazonElastiCache/latest/dg/Scaling-serverless:
		// "if you set a minimum usage limit of 100,000 ECPUs/second then you
		// will be charged at least $1.224 per hour (using ECPU prices in
		// us-east-1)" (Redis OSS, $0.0034 per million ECPUs), plus a declared
		// 10 GB storage minimum at $0.125/GB-hour.
		{"elasticache serverless minimums", model.Resource{Type: "elasticache_serverless", Name: "cache", InstanceType: "redis", MinCapacity: 100000, SizeGB: 10},
			HoursPerMonth * (1.224 + 10*0.125)},
	})
}

func TestAWSPricingExamplesRequestTiers(t *testing.T) {
	checkAWSExamples(t, []awsExample{
		// aws.amazon.com/api-gateway/pricing, REST "Example 2": 15 billion
		// calls = 333M x $3.50/M + 667M x $2.80/M + 14B x $2.38/M =
		// $36,353.10 (API calls only; the page adds data transfer out).
		{"api gateway rest 15B calls", model.Resource{Type: "api_gateway", Name: "rest", MonthlyUsageQuantity: 15e9},
			333*3.50 + 667*2.80 + 14000*2.38},
		// HTTP APIs "Example 1": 432 million requests = 300M x $1.00/M +
		// 132M x $0.90/M = $418.80.
		{"api gateway http 432M requests", model.Resource{Type: "api_gateway", Name: "http", APIGatewayType: "HTTP", MonthlyUsageQuantity: 432e6},
			300*1.00 + 132*0.90},
	})
}

func TestAWSPricingExamplesStepFunctionsExpress(t *testing.T) {
	checkAWSExamples(t, []awsExample{
		// aws.amazon.com/step-functions/pricing, Express Example 3: 1M
		// workflows of 30 s billed at 64 MB: 1M x $1.00/M + 1,875,000 GB-s x
		// $0.00001667 = $32.26.
		{"express 1M x 30 s", model.Resource{Type: "step_functions", Name: "etl", StepFunctionsType: "EXPRESS",
			MonthlyUsageQuantity: 1e6, LambdaAvgDurationMs: 30000},
			1.00 + 1_875_000*0.00001667},
		// Express Example 4: 100M workflows of 10 s, 64 MB: 62,500,000
		// GB-s. The page applies its rounded per-GB-hour tiers ($482.97);
		// AWS's Price List bills per GB-second: 3.6M x $0.00001667 +
		// 14.4M x $0.00000833 + 44.5M x $0.00000456, plus $100 requests.
		{"express 100M x 10 s", model.Resource{Type: "step_functions", Name: "fanout", StepFunctionsType: "EXPRESS",
			MonthlyUsageQuantity: 100e6, LambdaAvgDurationMs: 10000},
			100 + 3.6e6*0.00001667 + 14.4e6*0.00000833 + 44.5e6*0.00000456},
		// Standard workflows bill per state transition ($0.000025): the
		// page's Example 1 without its free 4,000 = 400,000 x $0.000025.
		{"standard 400k transitions", model.Resource{Type: "step_functions", Name: "std", MonthlyUsageQuantity: 400000},
			400000 * 0.000025},
	})
}

func TestAWSPricingExamplesKinesisDataStreams(t *testing.T) {
	checkAWSExamples(t, []awsExample{
		// aws.amazon.com/kinesis/data-streams/pricing, on-demand standard
		// Example 1: 1,000 records/s of 3 KB, one consumer: 7,413.12 GB
		// written x $0.08 + 7,413.12 GB read x $0.04 + the stream-hour
		// ($0.04; the page uses 30 x 24 h, here 730 h).
		{"on-demand 7,413 GB in and out", model.Resource{Type: "kinesis_stream", Name: "od", KinesisStreamMode: "ON_DEMAND",
			MonthlyUsageQuantity: 7413.12, ReadGB: 7413.12},
			7413.12*0.08 + 7413.12*0.04 + HoursPerMonth*0.04},
		// Provisioned example: 4 shards ($0.015/shard-hour), 100 records/s
		// of 35 KB = 2 PUT payload units each = 535,680,000 units/month (a
		// 31-day month on the page) x $0.014/M, plus extended retention up
		// to 7 days ($0.020/shard-hour). Shard-hours here use 730 h.
		{"provisioned 4 shards, 535.68M units, 7-day retention", model.Resource{Type: "kinesis_stream", Name: "prov",
			KinesisStreamShardCount: 4, KinesisRetentionHours: 168, KinesisPutPayloadUnits: 535_680_000},
			4*HoursPerMonth*0.015 + 535.68*0.014 + 4*HoursPerMonth*0.020},
		// Nothing declared: only the fixed part.
		{"on-demand no traffic", model.Resource{Type: "kinesis_stream", Name: "idle", KinesisStreamMode: "ON_DEMAND"},
			HoursPerMonth * 0.04},
		// Provisioned long-term retention: "an additional $0.023/GB-month
		// for storage and $0.021 per GB for data retrievals". 1 shard,
		// 30-day retention (720 h), 730 GB written (1 GB/h) keeps 552 GB
		// past 7 days; 100 GB read from it. The 24h-7d band is the $0.020
		// shard-hour addon, not per GB.
		{"provisioned 30-day retention", model.Resource{Type: "kinesis_stream", Name: "lt",
			KinesisStreamShardCount: 1, KinesisRetentionHours: 720, MonthlyUsageQuantity: 730, KinesisLongTermReadGB: 100},
			HoursPerMonth*0.015 + HoursPerMonth*0.020 + 552*0.023 + 100*0.021},
		// Enhanced fan-out reads: "$0.013 per GB" (provisioned).
		{"provisioned EFO reads", model.Resource{Type: "kinesis_stream", Name: "efo", KinesisStreamShardCount: 1, KinesisEFOReadGB: 1000},
			HoursPerMonth*0.015 + 1000*0.013},
		// On-demand standard, 7-day retention: 1 GB/h written keeps 144 GB
		// in the 24h-7d band (Price List OnDemand-ExtendedRetention-ByteHrs
		// $0.10/GB-month); EFO reads $0.05/GB (OnDemand-BilledOutgoingEFOBytes).
		{"on-demand 7-day retention + EFO", model.Resource{Type: "kinesis_stream", Name: "od7", KinesisStreamMode: "ON_DEMAND",
			KinesisRetentionHours: 168, MonthlyUsageQuantity: 730, KinesisEFOReadGB: 100},
			HoursPerMonth*0.04 + 730*0.08 + 144*0.10 + 100*0.05},
		// On-demand 30 days with a declared average of 1,000 GB retained:
		// split 144:552 between the bands ($0.10 and $0.023).
		{"on-demand declared retained GB", model.Resource{Type: "kinesis_stream", Name: "od30", KinesisStreamMode: "ON_DEMAND",
			KinesisRetentionHours: 720, KinesisRetainedGB: 1000},
			HoursPerMonth*0.04 + 1000*144.0/696*0.10 + 1000*552.0/696*0.023},
	})
}

func TestAWSPricingExamplesMSK(t *testing.T) {
	checkAWSExamples(t, []awsExample{
		// aws.amazon.com/msk/pricing, Example 4: 3 express.m7g.large brokers
		// ($0.408/h), 1,000 GB written x $0.01 + 1,000 GB-months stored x
		// $0.10 (the page uses a 744-hour month; here 730).
		{"express 3 brokers, 1 TB in and stored", model.Resource{Type: "msk_cluster", Name: "express",
			InstanceType: "express.m7g.large", Count: 3, MonthlyUsageQuantity: 1000, StoredGB: 1000},
			3*HoursPerMonth*0.408 + 1000*0.01 + 1000*0.10},
		// Example 1, broker hours only: 3 kafka.m7g.large at $0.204/h (the
		// page's storage is a cluster-wide average, not a per-broker
		// volume_size).
		{"standard 3 brokers", model.Resource{Type: "msk_cluster", Name: "std", InstanceType: "kafka.m7g.large", Count: 3},
			3 * HoursPerMonth * 0.204},
		// Serverless example: 100 partitions ($0.0015/partition-hour),
		// cluster-hour $0.75, 3,100 GB in x $0.10, 6,200 GB out x $0.05,
		// 100 GB-months stored x $0.10.
		{"serverless 100 partitions", model.Resource{Type: "msk_serverless_cluster", Name: "sls",
			MSKPartitions: 100, MonthlyUsageQuantity: 3100, ReadGB: 6200, StoredGB: 100},
			HoursPerMonth*0.75 + 100*HoursPerMonth*0.0015 + 3100*0.10 + 6200*0.05 + 100*0.10},
		{"serverless nothing declared", model.Resource{Type: "msk_serverless_cluster", Name: "idle"}, HoursPerMonth * 0.75},
	})
}

func TestAWSPricingExamplesPrivateLink(t *testing.T) {
	checkAWSExamples(t, []awsExample{
		// aws.amazon.com/privatelink/pricing, Example 3 for one endpoint: a
		// resource endpoint ($0.02/h) processing 6 PB = 1 PB x $0.01 + 4 PB
		// x $0.006 + 1 PB x $0.004 (AWS counts the ladder across all of a
		// region's endpoints; one endpoint here).
		{"resource endpoint 6 PB", model.Resource{Type: "vpc_endpoint", Name: "res", VpcEndpointType: "Resource", ELBDataProcessedGB: 6 * 1048576},
			HoursPerMonth*0.02 + 1048576*0.01 + 4194304*0.006 + 1048576*0.004},
		// Example 2: 5 GB through an interface endpoint x $0.01, plus its
		// ENI-hour ($0.01; one subnet).
		{"interface endpoint 5 GB", model.Resource{Type: "vpc_endpoint", Name: "if", VpcEndpointType: "Interface", ELBDataProcessedGB: 5},
			HoursPerMonth*0.01 + 5*0.01},
		// Two subnets bill two ENI-hours; the endpoint's data is billed once.
		{"interface endpoint 2 subnets, 100 GB", model.Resource{Type: "vpc_endpoint", Name: "if2", VpcEndpointType: "Interface", Count: 2, ELBDataProcessedGB: 100},
			2*HoursPerMonth*0.01 + 100*0.01},
		// Gateway Load Balancer endpoint: $0.01/h + $0.0035/GB (us-east-1
		// Price List; the page lists no GWLB rates).
		{"gwlb endpoint 1,000 GB", model.Resource{Type: "vpc_endpoint", Name: "gw", VpcEndpointType: "GatewayLoadBalancer", ELBDataProcessedGB: 1000},
			HoursPerMonth*0.01 + 1000*0.0035},
		// Gateway endpoints process for free.
		{"gateway endpoint", model.Resource{Type: "vpc_endpoint", Name: "s3", ELBDataProcessedGB: 1000}, 0},
	})
}

func TestAWSPricingExamplesOpenSearch(t *testing.T) {
	// aws.amazon.com/opensearch-service/pricing, Example 1 (730 h, as the
	// page): 3 r6g.xlarge.search data nodes ($0.335/h) with 500 GB gp2
	// each ($0.135/GB-month), 3 c6g.large.search managers ($0.113/h),
	// 2 ultrawarm1.medium.search ($0.238/h) and 3 TB (3,072 GB) of
	// UltraWarm managed storage ($0.024/GB-month): $1,604.83 printed.
	data := model.Resource{Type: "opensearch_domain", Name: "logs", InstanceType: "r6g.xlarge.search", Count: 3,
		VolumeType: "gp2", SizeGB: 500, OpenSearchManagedStorageGB: 3072}
	master := model.Resource{Type: "opensearch_domain_master", Name: "logs-master", InstanceType: "c6g.large.search", Count: 3}
	warm := model.Resource{Type: "opensearch_domain_warm", Name: "logs-warm", InstanceType: "ultrawarm1.medium.search", Count: 2}
	checkAWSExamples(t, []awsExample{
		{"example 1 data nodes + managed storage", data, 3*HoursPerMonth*0.335 + 1500*0.135 + 3072*0.024},
		{"example 1 managers", master, 3 * HoursPerMonth * 0.113},
		{"example 1 ultrawarm nodes", warm, 2 * HoursPerMonth * 0.238},
		// io1 bills storage and every provisioned IOPS per data node
		// (us-east-1 Price List: ES:PIOPS-Storage $0.169/GB-month,
		// ES:PIOPS $0.088 per IOPS-month).
		{"io1 2 nodes, 100 GB, 1,000 IOPS", model.Resource{Type: "opensearch_domain", Name: "io1", InstanceType: "r6g.xlarge.search", Count: 2,
			VolumeType: "io1", SizeGB: 100, OpenSearchIOPS: 1000},
			2 * (HoursPerMonth*0.335 + 100*0.169 + 1000*0.088)},
	})
	total := 0.0
	c := realCatalog(t)
	for _, r := range []model.Resource{data, master, warm} {
		h, err := c.HourlyRate(r)
		if err != nil {
			t.Fatal(err)
		}
		total += h * HoursPerMonth
	}
	if math.Abs(total-1604.83) > 0.01 {
		t.Errorf("example 1 total = %.3f, AWS prints $1,604.83", total)
	}
}

func TestAWSPricingExamplesNeptuneAnalytics(t *testing.T) {
	zero, two := 0, 2
	checkAWSExamples(t, []awsExample{
		// aws.amazon.com/neptune/pricing, example 4: a 256 m-NCU graph with
		// no standby replicas, $7.68 an hour ($15.36 for 2 hours); a month
		// of it here.
		{"256 m-NCU, no replicas", model.Resource{Type: "neptune_analytics_graph", Name: "pr", Count: 256, NeptuneGraphReplicas: &zero},
			HoursPerMonth * 7.68},
		// Replicas bill "equivalent to the m-NCUs selected for the graph"
		// each (CreateGraph API reference); not declared = AWS's default 1.
		{"16 m-NCU, default replica", model.Resource{Type: "neptune_analytics_graph", Name: "def", Count: 16},
			2 * HoursPerMonth * 0.48},
		{"16 m-NCU, 2 replicas", model.Resource{Type: "neptune_analytics_graph", Name: "two", Count: 16, NeptuneGraphReplicas: &two},
			3 * HoursPerMonth * 0.48},
	})
	// A size AWS doesn't sell can't be priced.
	if _, err := realCatalog(t).HourlyRate(model.Resource{Type: "neptune_analytics_graph", Name: "odd", Count: 100}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("100 m-NCU: err = %v, want ErrUnpriced", err)
	}
}

func TestAWSPricingExamplesIdentityDNSAndLoadBalancers(t *testing.T) {
	checkAWSExamples(t, []awsExample{
		// aws.amazon.com/cognito/pricing, 950,000 MAUs. List price: the
		// page subtracts 10,000 free MAUs on Lite/Essentials; here they're
		// billed (decision 2026-12-02). Essentials $0.015, Plus $0.020;
		// Lite $0.0055 to 100,000 MAUs then $0.0046 (the page's rungs).
		{"cognito essentials 950k", model.Resource{Type: "cognito_user_pool", Name: "ess", CognitoUserPoolTier: "ESSENTIALS", MonthlyUsageQuantity: 950000},
			950000 * 0.015},
		{"cognito plus 950k", model.Resource{Type: "cognito_user_pool", Name: "plus", CognitoUserPoolTier: "PLUS", MonthlyUsageQuantity: 950000},
			950000 * 0.020},
		{"cognito lite 950k", model.Resource{Type: "cognito_user_pool", Name: "lite", CognitoUserPoolTier: "LITE", MonthlyUsageQuantity: 950000},
			100000*0.0055 + 850000*0.0046},
		// aws.amazon.com/cloud-map/pricing, Example 1: 75 registered EC2
		// instances x $0.10 + 13,125,000 discovery calls (75 x 175,000) x
		// $1.00/M = $20.62 (the page adds 10 DynamoDB tables as $1.00 more).
		{"cloud map 75 instances", model.Resource{Type: "servicediscovery_service", Name: "svc", CloudMapRegisteredInstances: 75,
			CloudMapInstancesKnown: true, MonthlyUsageQuantity: 75 * 175000},
			75*0.10 + 13.125},
		// aws.amazon.com/route53/pricing: $0.50 per hosted zone (first 25).
		{"route53 hosted zone", model.Resource{Type: "route53_zone", Name: "z"}, 0.50},
		// aws.amazon.com/elasticloadbalancing/pricing, ALB Example 1: 1.08
		// LCUs x $0.008 + $0.0225 an hour = $0.03114/h (the page multiplies
		// by 24 x 30; here 730 h).
		{"alb example 1", model.Resource{Type: "alb", Name: "alb", ConsumedLCUs: 1.08}, HoursPerMonth * 0.03114},
		// NLB Example 1: 1.08 NLCUs x $0.006 + $0.0225 = $0.02898/h.
		{"nlb example 1", model.Resource{Type: "nlb", Name: "nlb", ConsumedLCUs: 1.08}, HoursPerMonth * (1.08*0.006 + 0.0225)},
	})
}

func TestAWSPricingExamplesDynamoDBAndAlarms(t *testing.T) {
	checkAWSExamples(t, []awsExample{
		// DynamoDB on-demand, us-east-1 Price List: $0.625 per million write
		// request units, $0.125 per million read request units, Standard
		// storage $0.25/GB-month (list price, no free 25 GB). The pricing
		// page's on-demand Example 1 workload: 3.55M writes, 3.55M reads,
		// 27 GB.
		{"dynamodb on-demand 3.55M/3.55M, 27 GB", model.Resource{Type: "dynamodb_table", Name: "t", DynamoMode: "on-demand",
			DynamoDBOnDemandReadRequestUnits: 3.55e6, DynamoDBOnDemandWriteRequestUnits: 3.55e6, StoredGB: 27},
			3.55*0.125 + 3.55*0.625 + 27*0.25},
		// Provisioned: $0.00065 per WCU-hour, $0.00013 per RCU-hour.
		{"dynamodb provisioned 100 WCU / 100 RCU", model.Resource{Type: "dynamodb_table", Name: "p", DynamoWCU: 100, DynamoRCU: 100},
			HoursPerMonth * 100 * (0.00065 + 0.00013)},
		// aws.amazon.com/cloudwatch/pricing: $0.10 per standard-resolution
		// alarm metric, $0.30 high-resolution.
		{"cloudwatch alarm", model.Resource{Type: "cloudwatch_alarm", Name: "a"}, 0.10},
		{"cloudwatch alarm high-res", model.Resource{Type: "cloudwatch_alarm", Name: "h", CloudWatchAlarmHighResolution: true}, 0.30},
	})
}
