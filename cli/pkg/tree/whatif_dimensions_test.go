package tree

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// unitHourly is the catalog's hourly rate for one unit (node, broker,
// instance) of r, failing the test when the catalog has none: a zero rate
// would make every delta below trivially right.
func unitHourly(t *testing.T, catalog *cost.PriceCatalog, r model.Resource) float64 {
	t.Helper()
	r.Count = 1
	h, err := catalog.HourlyRate(r)
	if err != nil || h <= 0 {
		t.Fatalf("HourlyRate(%s %s) = %v, %v: want a real catalog rate", r.Type, r.InstanceType, h, err)
	}
	return h
}

func assertDelta(t *testing.T, got, want float64) {
	t.Helper()
	if diff := got - want; diff > 0.01 || diff < -0.01 {
		t.Errorf("DeltaTotal = %.4f, want %.4f", got, want)
	}
}

// --count on a clustered service changes its node/broker count: the
// delta is the added units at the catalog's per-unit rate.
func TestRunWhatIfCountOnClusteredServices(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	cases := []model.Resource{
		{Name: "cache", Type: "elasticache_cluster", InstanceType: "cache.r6g.large_redis", Count: 2},
		{Name: "search", Type: "opensearch_domain", InstanceType: "r6g.large.search", Count: 3},
		{Name: "kafka", Type: "msk_cluster", InstanceType: "kafka.m5.large", Count: 3},
		{Name: "dw", Type: "redshift", InstanceType: "ra3.xlplus", Count: 2},
		{Name: "dax", Type: "dax_cluster", InstanceType: "dax.r5.large", Count: 3},
	}
	for _, r := range cases {
		t.Run(r.Type, func(t *testing.T) {
			hourly := unitHourly(t, catalog, r)
			infra := model.Infrastructure{Region: "us-east-1", Resources: []model.Resource{r}}
			report, err := RunWhatIf(infra, map[string]string{"count": "+2"}, r.Name, testPricesPath(t), "")
			if err != nil {
				t.Fatalf("RunWhatIf: %v", err)
			}
			if got := report.SimulatedInfra.Resources[0].Count; got != r.Count+2 {
				t.Errorf("Count = %d, want %d", got, r.Count+2)
			}
			assertDelta(t, report.DeltaTotal, 2*hourly*cost.HoursPerMonth)
		})
	}
}

// --instance-type on a service whose price reads its node/broker type.
func TestRunWhatIfInstanceTypeOnServices(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	cases := []struct {
		r     model.Resource
		newIT string
	}{
		{model.Resource{Name: "search", Type: "opensearch_domain", InstanceType: "r6g.large.search", Count: 2}, "r6g.xlarge.search"},
		{model.Resource{Name: "kafka", Type: "msk_cluster", InstanceType: "kafka.m5.large", Count: 3}, "kafka.m5.xlarge"},
		{model.Resource{Name: "dw", Type: "redshift", InstanceType: "ra3.xlplus", Count: 2}, "ra3.4xlarge"},
		{model.Resource{Name: "dax", Type: "dax_cluster", InstanceType: "dax.r5.large", Count: 3}, "dax.r5.xlarge"},
	}
	for _, c := range cases {
		t.Run(c.r.Type, func(t *testing.T) {
			before := unitHourly(t, catalog, c.r)
			after := c.r
			after.InstanceType = c.newIT
			afterHourly := unitHourly(t, catalog, after)
			infra := model.Infrastructure{Region: "us-east-1", Resources: []model.Resource{c.r}}
			report, err := RunWhatIf(infra, map[string]string{"instance-type": c.newIT}, c.r.Name, testPricesPath(t), "")
			if err != nil {
				t.Fatalf("RunWhatIf: %v", err)
			}
			assertDelta(t, report.DeltaTotal, float64(c.r.Count)*(afterHourly-before)*cost.HoursPerMonth)
		})
	}
}

// --instance-class on MemoryDB keeps the engine suffix the model's
// composed key carries, as on ElastiCache.
func TestRunWhatIfInstanceClassMemoryDBRecomposesEngine(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	r := model.Resource{Name: "mem", Type: "memorydb_cluster", InstanceType: "db.r6g.large_redis", Count: 2}
	before := unitHourly(t, catalog, r)
	after := r
	after.InstanceType = "db.r6g.xlarge_redis"
	afterHourly := unitHourly(t, catalog, after)
	infra := model.Infrastructure{Region: "us-east-1", Resources: []model.Resource{r}}
	report, err := RunWhatIf(infra, map[string]string{"instance-class": "db.r6g.xlarge"}, "mem", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	if got := report.SimulatedInfra.Resources[0].InstanceType; got != "db.r6g.xlarge_redis" {
		t.Errorf("InstanceType = %q, want the recomposed db.r6g.xlarge_redis", got)
	}
	assertDelta(t, report.DeltaTotal, 2*(afterHourly-before)*cost.HoursPerMonth)
}

// --instance-class on DocumentDB/Neptune instances.
func TestRunWhatIfInstanceClassDocDBNeptune(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	for _, r := range []model.Resource{
		{Name: "doc", Type: "docdb_cluster_instance", InstanceType: "db.r6g.large"},
		{Name: "graph", Type: "neptune_cluster_instance", InstanceType: "db.r6g.large"},
	} {
		t.Run(r.Type, func(t *testing.T) {
			before := unitHourly(t, catalog, r)
			after := r
			after.InstanceType = "db.r6g.xlarge"
			afterHourly := unitHourly(t, catalog, after)
			infra := model.Infrastructure{Region: "us-east-1", Resources: []model.Resource{r}}
			report, err := RunWhatIf(infra, map[string]string{"instance-class": "db.r6g.xlarge"}, r.Name, testPricesPath(t), "")
			if err != nil {
				t.Fatalf("RunWhatIf: %v", err)
			}
			assertDelta(t, report.DeltaTotal, (afterHourly-before)*cost.HoursPerMonth)
		})
	}
}

// A type the flag doesn't apply to is still refused, naming the types it
// does; a type the catalog doesn't know is shown as not available, never
// as $0.
func TestRunWhatIfServiceFlagsRefusalsAndUnknownType(t *testing.T) {
	infra := model.Infrastructure{Region: "us-east-1", Resources: []model.Resource{
		{Name: "fn", Type: "lambda_function"},
		{Name: "search", Type: "opensearch_domain", InstanceType: "r6g.large.search", Count: 2},
	}}
	_, err := RunWhatIf(infra, map[string]string{"count": "3"}, "fn", testPricesPath(t), "")
	if err == nil || !strings.Contains(err.Error(), "does not apply") || !strings.Contains(err.Error(), "opensearch_domain") {
		t.Errorf("count on a Lambda function: err = %v, want a refusal listing the supported types", err)
	}
	report, err := RunWhatIf(infra, map[string]string{"instance-type": "zz9.huge.search"}, "search", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	if !report.SomeNotAvailable {
		t.Error("an instance type the catalog doesn't know: want SomeNotAvailable, not a $0 price")
	}
}

// Types whose InstanceType isn't the bare instance type: a SageMaker app
// keeps its app_type there, a Dedicated Host its family, an M2 environment
// the composed "<type>_<engine>" key.
func TestRunWhatIfInstanceTypeOnReusedField(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	cases := []struct {
		r, after model.Resource
		newIT    string
	}{
		{
			model.Resource{Name: "app", Type: "sagemaker_app", InstanceType: "kernelgateway", SageMakerAppInstanceType: "ml.t3.medium"},
			model.Resource{Name: "app", Type: "sagemaker_app", InstanceType: "kernelgateway", SageMakerAppInstanceType: "ml.m5.large"},
			"ml.m5.large",
		},
		{
			model.Resource{Name: "host", Type: "ec2_dedicated_host", InstanceType: "m5"},
			model.Resource{Name: "host", Type: "ec2_dedicated_host", InstanceType: "r5"},
			"r5.xlarge",
		},
		{
			model.Resource{Name: "mf", Type: "m2_environment", InstanceType: "m5.large_bluage"},
			model.Resource{Name: "mf", Type: "m2_environment", InstanceType: "m5.xlarge_bluage"},
			"m5.xlarge",
		},
	}
	for _, c := range cases {
		t.Run(c.r.Type, func(t *testing.T) {
			want := (unitHourly(t, catalog, c.after) - unitHourly(t, catalog, c.r)) * cost.HoursPerMonth
			infra := model.Infrastructure{Region: "us-east-1", Resources: []model.Resource{c.r}}
			report, err := RunWhatIf(infra, map[string]string{"instance-type": c.newIT}, c.r.Name, testPricesPath(t), "")
			if err != nil {
				t.Fatalf("RunWhatIf: %v", err)
			}
			if want == 0 {
				t.Fatal("both types have the same rate: the case proves nothing")
			}
			assertDelta(t, report.DeltaTotal, want)
		})
	}
	infra := model.Infrastructure{Region: "us-east-1", Resources: []model.Resource{{Name: "tb", Type: "sagemaker_app", InstanceType: "tensorboard"}}}
	if _, err := RunWhatIf(infra, map[string]string{"instance-type": "ml.m5.large"}, "tb", testPricesPath(t), ""); err == nil {
		t.Error("--instance-type on a TensorBoard app (one flat rate): want a refusal, not a $0 change")
	}
}

// A relative --count starts from the count the price uses: an undeclared
// one is 1 (or the group's min_size), not 0.
func TestRunWhatIfRelativeCountFromUndeclared(t *testing.T) {
	for _, c := range []struct {
		r    model.Resource
		want int
	}{
		{model.Resource{Name: "search", Type: "opensearch_domain", InstanceType: "r6g.large.search"}, 3},
		{model.Resource{Name: "asg", Type: "ec2", InstanceType: "t3.micro", AutoScalingMin: 2, AutoScalingMax: 6}, 4},
		{model.Resource{Name: "off", Type: "ec2", InstanceType: "t3.micro", DesiredZero: true}, 2},
	} {
		infra := model.Infrastructure{Region: "us-east-1", Resources: []model.Resource{c.r}}
		report, err := RunWhatIf(infra, map[string]string{"count": "+2"}, c.r.Name, testPricesPath(t), "")
		if err != nil {
			t.Fatalf("RunWhatIf(%s): %v", c.r.Name, err)
		}
		if got := report.SimulatedInfra.Resources[0].Count; got != c.want {
			t.Errorf("%s: Count = %d, want %d", c.r.Name, got, c.want)
		}
	}
}

// whatIfDelta runs flags on r's infrastructure and returns the report.
func whatIfDelta(t *testing.T, flags map[string]string, target string, rs ...model.Resource) (*WhatIfReport, error) {
	t.Helper()
	report, err := RunWhatIf(model.Infrastructure{Region: "us-east-1", Resources: rs}, flags, target, testPricesPath(t), "")
	return &report, err
}

// The storage flags on the managed services: the delta is the catalog's
// price of the changed resource minus the declared one's.
func TestRunWhatIfStorageOnServices(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	price := func(r model.Resource) float64 {
		h, err := catalog.HourlyRate(r)
		if err != nil {
			t.Fatalf("HourlyRate(%+v): %v", r, err)
		}
		return h * cost.HoursPerMonth
	}
	search := model.Resource{Name: "x", Type: "opensearch_domain", InstanceType: "r6g.large.search", Count: 2, SizeGB: 100, VolumeType: "gp3"}
	kafka := model.Resource{Name: "x", Type: "msk_cluster", InstanceType: "kafka.m5.4xlarge", Count: 3, SizeGB: 1000, MSKProvisionedThroughputMibps: 250}
	ontap := model.Resource{Name: "x", Type: "fsx_ontap_file_system", SizeGB: 1024, FSxDeploymentType: "SINGLE_AZ_1", FSxThroughputCapacity: 128}
	lustre := model.Resource{Name: "x", Type: "fsx_lustre_file_system", SizeGB: 1200, VolumeType: "ssd", FSxDeploymentType: "PERSISTENT_2", FSxThroughputCapacity: 125}
	cases := []struct {
		name  string
		r     model.Resource
		flags map[string]string
		edit  func(*model.Resource)
	}{
		{"opensearch size", search, map[string]string{"volume-size": "+100"}, func(r *model.Resource) { r.SizeGB = 200 }},
		{"opensearch io1", search, map[string]string{"volume-type": "io1", "iops": "3000"}, func(r *model.Resource) { r.VolumeType, r.OpenSearchIOPS = "io1", 3000 }},
		{"opensearch without EBS", model.Resource{Name: "x", Type: "opensearch_domain", InstanceType: "r6g.large.search"}, map[string]string{"volume-type": "gp3", "volume-size": "50"}, func(r *model.Resource) { r.VolumeType, r.SizeGB = "gp3", 50 }},
		{"msk", kafka, map[string]string{"volume-size": "2000", "throughput": "500"}, func(r *model.Resource) { r.SizeGB, r.MSKProvisionedThroughputMibps = 2000, 500 }},
		{"fsx ontap", ontap, map[string]string{"volume-size": "2048", "throughput": "256", "iops": "10000"}, func(r *model.Resource) { r.SizeGB, r.FSxThroughputCapacity, r.FSxProvisionedIOPS = 2048, 256, 10000 }},
		{"fsx lustre", lustre, map[string]string{"volume-size": "2400", "throughput": "500"}, func(r *model.Resource) { r.SizeGB, r.FSxThroughputCapacity = 2400, 500 }},
		{"sagemaker notebook", model.Resource{Name: "x", Type: "sagemaker_notebook", InstanceType: "ml.t3.medium", SizeGB: 5}, map[string]string{"volume-size": "500"}, func(r *model.Resource) { r.SizeGB = 500 }},
		{"sagemaker endpoint", model.Resource{Name: "x", Type: "sagemaker_endpoint", InstanceType: "ml.m5.large", Count: 2}, map[string]string{"volume-size": "100"}, func(r *model.Resource) { r.SizeGB = 100 }},
		{"kinesis", model.Resource{Name: "x", Type: "kinesis_stream", KinesisStreamShardCount: 2, KinesisRetentionHours: 48}, map[string]string{"shards": "+3"}, func(r *model.Resource) { r.KinesisStreamShardCount = 5 }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			after := c.r
			c.edit(&after)
			want := price(after) - price(c.r)
			if want == 0 {
				t.Fatal("the change has no price: the case proves nothing")
			}
			report, err := whatIfDelta(t, c.flags, "x", c.r)
			if err != nil {
				t.Fatal(err)
			}
			assertDelta(t, report.DeltaTotal, want)
		})
	}
}

// A flag that would change nothing on the bill, or has no price, is
// refused with the reason.
func TestRunWhatIfStorageRefusals(t *testing.T) {
	for _, c := range []struct {
		r           model.Resource
		flag, value string
		want        string
	}{
		{model.Resource{Type: "kinesis_stream", KinesisStreamMode: "ON_DEMAND"}, "shards", "4", "on-demand"},
		{model.Resource{Type: "kinesis_stream", KinesisStreamShardCount: 2}, "shards", "0", "at least 1"},
		{model.Resource{Type: "opensearch_domain", InstanceType: "r6g.large.search", VolumeType: "gp3", SizeGB: 10}, "iops", "4000", "io1"},
		{model.Resource{Type: "opensearch_domain", InstanceType: "r6g.large.search"}, "volume-size", "10", "--volume-type"},
		{model.Resource{Type: "msk_cluster", InstanceType: "express.m7g.large", Count: 3}, "volume-size", "10", "Express"},
		{model.Resource{Type: "fsx_lustre_file_system", FSxDeploymentType: "SCRATCH_2", SizeGB: 1200}, "throughput", "125", "Scratch"},
		{model.Resource{Type: "fsx_lustre_file_system", FSxDeploymentType: "PERSISTENT_1", VolumeType: "ssd", FSxThroughputCapacity: 50, SizeGB: 1200}, "throughput", "125", "50, 100, 200"},
		{model.Resource{Type: "fsx_lustre_file_system", FSxDeploymentType: "PERSISTENT_2", SizeGB: 1200}, "iops", "5000", "does not apply"},
	} {
		c.r.Name = "x"
		_, err := whatIfDelta(t, map[string]string{c.flag: c.value}, "x", c.r)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("--%s %s on %s: err = %v, want it to mention %q", c.flag, c.value, c.r.Type, err, c.want)
		}
	}
}

// --shards reprices the stream's own consumers, not another unit's stream
// with the same address.
func TestRunWhatIfShardsRepricesConsumers(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	stream := model.Resource{Name: "s", Type: "kinesis_stream", Address: "aws_kinesis_stream.s", KinesisStreamShardCount: 2}
	consumer := model.Resource{Name: "c", Type: "kinesis_stream_consumer", Address: "aws_kinesis_stream_consumer.c", KinesisConsumerStream: stream.Address, KinesisConsumerShardCount: 2}
	other := consumer
	other.Name, other.StackPath = "c2", "other/unit"
	perShard := (unitHourly(t, catalog, model.Resource{Type: "kinesis_stream", KinesisStreamShardCount: 1}) +
		unitHourly(t, catalog, model.Resource{Type: "kinesis_stream_consumer", KinesisConsumerShardCount: 1})) * cost.HoursPerMonth
	report, err := whatIfDelta(t, map[string]string{"shards": "5"}, "aws_kinesis_stream.s", stream, consumer, other)
	if err != nil {
		t.Fatal(err)
	}
	assertDelta(t, report.DeltaTotal, 3*perShard)
}
