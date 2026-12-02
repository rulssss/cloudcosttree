package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesMSKBrokerFields covers the
// Terraform aws_msk_cluster case's real per-broker-type/count/storage
// read — see pkg/parser/parser.go's aws_msk_cluster case and
// pkg/cost/prices.go's "msk_cluster" case for how these price a real
// cluster instead of the old flat kafka.m5.large stand-in.
func TestBuildTerraformInfrastructureResolvesMSKBrokerFields(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_msk_cluster.kafka",
						"type": "aws_msk_cluster",
						"name": "kafka",
						"values": {
							"number_of_broker_nodes": 3,
							"broker_node_group_info": [{
								"instance_type": "kafka.m5.xlarge",
								"storage_info": [{
									"ebs_storage_info": [{"volume_size": 1000}]
								}]
							}]
						}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "msk_cluster" {
		t.Errorf("Type = %q, want msk_cluster", r.Type)
	}
	if r.InstanceType != "kafka.m5.xlarge" {
		t.Errorf("InstanceType = %q, want kafka.m5.xlarge", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
	if r.SizeGB != 1000 {
		t.Errorf("SizeGB = %d, want 1000", r.SizeGB)
	}
}

// TestLoadCloudFormationResolvesMSKBrokerFields mirrors the Terraform
// coverage above for AWS::MSK::Cluster.
func TestLoadCloudFormationResolvesMSKBrokerFields(t *testing.T) {
	const sample = `{
  "Resources": {
    "KafkaCluster": {
      "Type": "AWS::MSK::Cluster",
      "Properties": {
        "NumberOfBrokerNodes": 3,
        "BrokerNodeGroupInfo": {
          "InstanceType": "kafka.m5.xlarge",
          "StorageInfo": {"EBSStorageInfo": {"VolumeSize": 1000}}
        }
      }
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.InstanceType != "kafka.m5.xlarge" {
		t.Errorf("InstanceType = %q, want kafka.m5.xlarge", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
	if r.SizeGB != 1000 {
		t.Errorf("SizeGB = %d, want 1000", r.SizeGB)
	}
}

// TestLoadPulumiResolvesMSKBrokerFields mirrors the Terraform coverage
// above for aws:msk/cluster:Cluster.
func TestLoadPulumiResolvesMSKBrokerFields(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:msk/cluster:Cluster::kafka", "type": "aws:msk/cluster:Cluster", "custom": true, "inputs": {
        "numberOfBrokerNodes": 3,
        "brokerNodeGroupInfo": {
          "instanceType": "kafka.m5.xlarge",
          "storageInfo": {"ebsStorageInfo": {"volumeSize": 1000}}
        }
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.InstanceType != "kafka.m5.xlarge" {
		t.Errorf("InstanceType = %q, want kafka.m5.xlarge", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
	if r.SizeGB != 1000 {
		t.Errorf("SizeGB = %d, want 1000", r.SizeGB)
	}
}

// TestBuildTerraformInfrastructureResolvesElastiCacheServerlessFields
// covers the Terraform aws_elasticache_serverless_cache case's engine and
// cache_usage_limits.{ecpu_per_second,data_storage}.minimum read — see
// pkg/cost/prices.go's "elasticache_serverless" case for how these price,
// including AWS's real (not invented) metering floors.
func TestBuildTerraformInfrastructureResolvesElastiCacheServerlessFields(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elasticache_serverless_cache.cache",
						"type": "aws_elasticache_serverless_cache",
						"name": "cache",
						"values": {
							"engine": "valkey",
							"cache_usage_limits": [{
								"ecpu_per_second": [{"minimum": 5000, "maximum": 10000}],
								"data_storage": [{"minimum": 5, "maximum": 20, "unit": "GB"}]
							}]
						}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "elasticache_serverless" {
		t.Errorf("Type = %q, want elasticache_serverless", r.Type)
	}
	if r.InstanceType != "valkey" {
		t.Errorf("InstanceType = %q, want valkey", r.InstanceType)
	}
	if r.MinCapacity != 5000 {
		t.Errorf("MinCapacity = %v, want 5000", r.MinCapacity)
	}
	if r.SizeGB != 5 {
		t.Errorf("SizeGB = %d, want 5", r.SizeGB)
	}
}

// TestBuildTerraformInfrastructureElastiCacheServerlessNoUsageLimitsLeavesFieldsZero
// confirms a cache with no cache_usage_limits block at all (AWS's own
// default scaling behavior applies) leaves MinCapacity/SizeGB zero-value —
// the real AWS metering floor is applied at pricing time, not invented
// here at parse time.
func TestBuildTerraformInfrastructureElastiCacheServerlessNoUsageLimitsLeavesFieldsZero(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elasticache_serverless_cache.cache",
						"type": "aws_elasticache_serverless_cache",
						"name": "cache",
						"values": {"engine": "redis"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.InstanceType != "redis" {
		t.Errorf("InstanceType = %q, want redis", r.InstanceType)
	}
	if r.MinCapacity != 0 {
		t.Errorf("MinCapacity = %v, want 0", r.MinCapacity)
	}
	if r.SizeGB != 0 {
		t.Errorf("SizeGB = %d, want 0", r.SizeGB)
	}
}
