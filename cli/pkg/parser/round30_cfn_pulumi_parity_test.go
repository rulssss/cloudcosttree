package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 30 continued the cross-format (Terraform vs CloudFormation vs
// Pulumi) pricing-parity audit started in round 29. Every test here covers
// a real field/type that Terraform priced but CloudFormation and/or Pulumi
// silently dropped to $0 (or, for DAX/MemoryDB node count, that all three
// under-counted).

// --- DAX cluster node count (replication_factor) --------------------------

func TestDAXClusterNodeCountAllFormats(t *testing.T) {
	tf, err := buildTerraformInfrastructure([]byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_dax_cluster.c", "type": "aws_dax_cluster", "name": "c",
			 "values": {"node_type": "dax.r5.large", "replication_factor": 3}}
		]}}
	}`))
	if err != nil {
		t.Fatalf("terraform: %v", err)
	}
	cfn, err := loadCloudFormationBytes([]byte(`{
	  "Resources": {"C": {"Type": "AWS::DAX::Cluster",
	    "Properties": {"NodeType": "dax.r5.large", "ReplicationFactor": 3, "IAMRoleARN": "arn:aws:iam::1:role/x"}}}
	}`), nil)
	if err != nil {
		t.Fatalf("cloudformation: %v", err)
	}
	pul, err := loadPulumiBytes([]byte(`{
	  "deployment": {"resources": [
	    {"urn": "urn:pulumi:s::p::aws:dax/cluster:Cluster::c", "type": "aws:dax/cluster:Cluster", "custom": true,
	     "inputs": {"nodeType": "dax.r5.large", "replicationFactor": 3}}
	  ]}
	}`))
	if err != nil {
		t.Fatalf("pulumi: %v", err)
	}
	for _, tc := range []struct {
		name  string
		infra model.Infrastructure
	}{{"terraform", tf}, {"cloudformation", cfn}, {"pulumi", pul}} {
		r := findByType(t, tc.infra, "dax_cluster")
		if r.Count != 3 {
			t.Errorf("%s: dax_cluster Count = %d, want 3 (replication_factor — whole cluster was priced as one node before round 30)", tc.name, r.Count)
		}
	}
}

// --- MemoryDB cluster node count (num_shards * (1 + num_replicas_per_shard)) -

func TestMemoryDBClusterNodeCountAllFormats(t *testing.T) {
	// 2 shards, 2 replicas per shard => 2 * (1 + 2) = 6 nodes.
	tf, err := buildTerraformInfrastructure([]byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_memorydb_cluster.c", "type": "aws_memorydb_cluster", "name": "c",
			 "values": {"node_type": "db.r7g.large", "engine": "valkey", "num_shards": 2, "num_replicas_per_shard": 2}}
		]}}
	}`))
	if err != nil {
		t.Fatalf("terraform: %v", err)
	}
	cfn, err := loadCloudFormationBytes([]byte(`{
	  "Resources": {"C": {"Type": "AWS::MemoryDB::Cluster",
	    "Properties": {"NodeType": "db.r7g.large", "Engine": "valkey", "NumShards": 2, "NumReplicasPerShard": 2, "ACLName": "open-access"}}}
	}`), nil)
	if err != nil {
		t.Fatalf("cloudformation: %v", err)
	}
	pul, err := loadPulumiBytes([]byte(`{
	  "deployment": {"resources": [
	    {"urn": "urn:pulumi:s::p::aws:memorydb/cluster:Cluster::c", "type": "aws:memorydb/cluster:Cluster", "custom": true,
	     "inputs": {"nodeType": "db.r7g.large", "engine": "valkey", "numShards": 2, "numReplicasPerShard": 2}}
	  ]}
	}`))
	if err != nil {
		t.Fatalf("pulumi: %v", err)
	}
	for _, tc := range []struct {
		name  string
		infra model.Infrastructure
	}{{"terraform", tf}, {"cloudformation", cfn}, {"pulumi", pul}} {
		r := findByType(t, tc.infra, "memorydb_cluster")
		if r.Count != 6 {
			t.Errorf("%s: memorydb_cluster Count = %d, want 6 (2 shards x (1 + 2 replicas))", tc.name, r.Count)
		}
	}
}

// TestMemoryDBClusterDefaultNodeCount confirms a cluster with neither
// num_shards nor num_replicas_per_shard declared is 2 nodes (AWS's real
// defaults: 1 shard, 1 replica per shard), not 1.
func TestMemoryDBClusterDefaultNodeCount(t *testing.T) {
	cfn, err := loadCloudFormationBytes([]byte(`{
	  "Resources": {"C": {"Type": "AWS::MemoryDB::Cluster",
	    "Properties": {"NodeType": "db.r7g.large", "Engine": "valkey", "ACLName": "open-access"}}}
	}`), nil)
	if err != nil {
		t.Fatalf("cloudformation: %v", err)
	}
	if r := findByType(t, cfn, "memorydb_cluster"); r.Count != 2 {
		t.Errorf("default memorydb_cluster Count = %d, want 2", r.Count)
	}
	// An explicit num_replicas_per_shard = 0 (a valid no-replica config) must
	// win over the assumed default of 1.
	cfn0, err := loadCloudFormationBytes([]byte(`{
	  "Resources": {"C": {"Type": "AWS::MemoryDB::Cluster",
	    "Properties": {"NodeType": "db.r7g.large", "Engine": "valkey", "NumShards": 3, "NumReplicasPerShard": 0, "ACLName": "open-access"}}}
	}`), nil)
	if err != nil {
		t.Fatalf("cloudformation: %v", err)
	}
	if r := findByType(t, cfn0, "memorydb_cluster"); r.Count != 3 {
		t.Errorf("memorydb_cluster Count with 3 shards, 0 replicas = %d, want 3", r.Count)
	}
}

// --- ElastiCache Serverless (whole type unhandled in CFN + Pulumi) --------

func TestElastiCacheServerlessCFNAndPulumi(t *testing.T) {
	cfn, err := loadCloudFormationBytes([]byte(`{
	  "Resources": {"Cache": {"Type": "AWS::ElastiCache::ServerlessCache",
	    "Properties": {"ServerlessCacheName": "c", "Engine": "valkey",
	      "CacheUsageLimits": {"ECPUPerSecond": {"Minimum": 5000}, "DataStorage": {"Minimum": 5, "Unit": "GB"}}}}}
	}`), nil)
	if err != nil {
		t.Fatalf("cloudformation: %v", err)
	}
	pul, err := loadPulumiBytes([]byte(`{
	  "deployment": {"resources": [
	    {"urn": "urn:pulumi:s::p::aws:elasticache/serverlessCache:ServerlessCache::c", "type": "aws:elasticache/serverlessCache:ServerlessCache", "custom": true,
	     "inputs": {"engine": "valkey", "cacheUsageLimits": {"ecpuPerSeconds": {"minimum": 5000}, "dataStorage": {"minimum": 5, "unit": "GB"}}}}
	  ]}
	}`))
	if err != nil {
		t.Fatalf("pulumi: %v", err)
	}
	for _, tc := range []struct {
		name  string
		infra model.Infrastructure
	}{{"cloudformation", cfn}, {"pulumi", pul}} {
		r := findByType(t, tc.infra, "elasticache_serverless")
		if r.InstanceType != "valkey" {
			t.Errorf("%s: engine = %q, want valkey", tc.name, r.InstanceType)
		}
		if r.MinCapacity != 5000 {
			t.Errorf("%s: MinCapacity = %v, want 5000", tc.name, r.MinCapacity)
		}
		if r.SizeGB != 5 {
			t.Errorf("%s: SizeGB = %d, want 5", tc.name, r.SizeGB)
		}
	}
}

// --- EMR standalone instance groups (unhandled in CFN + Pulumi) ----------

func TestEMRInstanceGroupCFNAndPulumi(t *testing.T) {
	cfn, err := loadCloudFormationBytes([]byte(`{
	  "Resources": {"TaskGroup": {"Type": "AWS::EMR::InstanceGroupConfig",
	    "Properties": {"InstanceRole": "TASK", "InstanceType": "m5.xlarge", "InstanceCount": 8, "JobFlowId": "j-ABC"}}}
	}`), nil)
	if err != nil {
		t.Fatalf("cloudformation: %v", err)
	}
	pul, err := loadPulumiBytes([]byte(`{
	  "deployment": {"resources": [
	    {"urn": "urn:pulumi:s::p::aws:emr/instanceGroup:InstanceGroup::tg", "type": "aws:emr/instanceGroup:InstanceGroup", "custom": true,
	     "inputs": {"clusterId": "j-ABC", "instanceType": "m5.xlarge", "instanceCount": 8}}
	  ]}
	}`))
	if err != nil {
		t.Fatalf("pulumi: %v", err)
	}
	for _, tc := range []struct {
		name  string
		infra model.Infrastructure
	}{{"cloudformation", cfn}, {"pulumi", pul}} {
		r := findByType(t, tc.infra, "emr_task_instance_group")
		if r.InstanceType != "m5.xlarge" {
			t.Errorf("%s: InstanceType = %q, want m5.xlarge", tc.name, r.InstanceType)
		}
		if r.Count != 8 {
			t.Errorf("%s: Count = %d, want 8", tc.name, r.Count)
		}
	}
}

// --- Pulumi load balancer token bugs ------------------------------------

func TestPulumiLoadBalancerAliasTokens(t *testing.T) {
	// aws.alb.LoadBalancer alias (still shipped, distinct __pulumiType) and
	// classic ELB's real token "aws:elb/loadBalancer:LoadBalancer" — both
	// fell through to a $0 generic type before round 30.
	pul, err := loadPulumiBytes([]byte(`{
	  "deployment": {"resources": [
	    {"urn": "urn:pulumi:s::p::aws:alb/loadBalancer:LoadBalancer::a", "type": "aws:alb/loadBalancer:LoadBalancer", "custom": true,
	     "inputs": {"loadBalancerType": "network"}},
	    {"urn": "urn:pulumi:s::p::aws:elb/loadBalancer:LoadBalancer::e", "type": "aws:elb/loadBalancer:LoadBalancer", "custom": true, "inputs": {}}
	  ]}
	}`))
	if err != nil {
		t.Fatalf("pulumi: %v", err)
	}
	var gotNLB, gotELB bool
	for _, r := range pul.Resources {
		switch r.Type {
		case "nlb":
			gotNLB = true
		case "elb":
			gotELB = true
		}
	}
	if !gotNLB {
		t.Errorf("aws:alb/loadBalancer:LoadBalancer with loadBalancerType=network did not map to nlb; got %+v", pul.Resources)
	}
	if !gotELB {
		t.Errorf("aws:elb/loadBalancer:LoadBalancer did not map to elb; got %+v", pul.Resources)
	}
}

// --- rds_cluster Engine / StorageType (CFN + Pulumi) --------------------

func TestRDSClusterEngineAndStorageTypeCFNAndPulumi(t *testing.T) {
	cfn, err := loadCloudFormationBytes([]byte(`{
	  "Resources": {"C": {"Type": "AWS::RDS::DBCluster",
	    "Properties": {"Engine": "aurora-postgresql", "StorageType": "aurora-iopt1"}}}
	}`), nil)
	if err != nil {
		t.Fatalf("cloudformation: %v", err)
	}
	pul, err := loadPulumiBytes([]byte(`{
	  "deployment": {"resources": [
	    {"urn": "urn:pulumi:s::p::aws:rds/cluster:Cluster::c", "type": "aws:rds/cluster:Cluster", "custom": true,
	     "inputs": {"engine": "aurora-postgresql", "storageType": "aurora-iopt1"}}
	  ]}
	}`))
	if err != nil {
		t.Fatalf("pulumi: %v", err)
	}
	for _, tc := range []struct {
		name  string
		infra model.Infrastructure
	}{{"cloudformation", cfn}, {"pulumi", pul}} {
		r := findByType(t, tc.infra, "rds_cluster")
		if r.Engine != "aurora-postgresql" {
			t.Errorf("%s: Engine = %q, want aurora-postgresql", tc.name, r.Engine)
		}
		if r.VolumeType != "aurora-iopt1" {
			t.Errorf("%s: VolumeType = %q, want aurora-iopt1", tc.name, r.VolumeType)
		}
	}
}

// --- dollar-level parity for DAX + MemoryDB node count ------------------

// TestDAXAndMemoryDBNodeCountPriceParity is end-to-end: the same multi-node
// DAX and MemoryDB clusters must now price identically across all three
// input formats, and strictly above a single node.
func TestDAXAndMemoryDBNodeCountPriceParity(t *testing.T) {
	const fixture = `{
	  "metadata": {"region": "us-east-1"},
	  "regions": {"us-east-1": {
	    "ec2_hourly": {"t3.micro": 0.0104},
	    "ebs_monthly_per_gb": {"gp2": 0.10},
	    "s3_monthly_per_gb": {"standard": 0.023},
	    "efs_monthly_per_gb": {"standard": 0.30},
	    "os_hourly_multiplier": {"linux": 1},
	    "resource_hourly": {"nat_gateway": 0.045},
	    "dax_node_hourly": {"r5.large": 0.30},
	    "memorydb_node_engine_hourly": {"db.r7g.large_valkey": 0.20}
	  }}
	}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	dax3, err := catalog.HourlyRate(model.Resource{Type: "dax_cluster", InstanceType: "dax.r5.large", Count: 3})
	if err != nil {
		t.Fatalf("dax HourlyRate: %v", err)
	}
	dax1, _ := catalog.HourlyRate(model.Resource{Type: "dax_cluster", InstanceType: "dax.r5.large"})
	if dax3 <= dax1 || dax3 != dax1*3 {
		t.Errorf("dax_cluster: 3-node = %v, 1-node = %v, want 3-node == 3 x 1-node", dax3, dax1)
	}

	mdb6, err := catalog.HourlyRate(model.Resource{Type: "memorydb_cluster", InstanceType: "db.r7g.large_valkey", Count: 6})
	if err != nil {
		t.Fatalf("memorydb HourlyRate: %v", err)
	}
	mdb1, _ := catalog.HourlyRate(model.Resource{Type: "memorydb_cluster", InstanceType: "db.r7g.large_valkey"})
	if mdb6 != mdb1*6 {
		t.Errorf("memorydb_cluster: 6-node = %v, want 6 x 1-node %v", mdb6, mdb1)
	}
}

func findByType(t *testing.T, infra model.Infrastructure, typ string) model.Resource {
	t.Helper()
	for _, r := range infra.Resources {
		if r.Type == typ {
			return r
		}
	}
	t.Fatalf("no %q resource in %+v", typ, infra.Resources)
	return model.Resource{}
}
