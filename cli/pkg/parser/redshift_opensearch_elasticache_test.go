package parser

import "testing"

// ---- Redshift ----

// TestBuildTerraformInfrastructureResolvesRedshiftNodeFields covers the
// Terraform aws_redshift_cluster case's real node_type/number_of_nodes
// read — see pkg/cost/prices.go's "redshift" case for how these replace
// the old flat ra3.large-only stand-in.
func TestBuildTerraformInfrastructureResolvesRedshiftNodeFields(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_redshift_cluster.warehouse",
						"type": "aws_redshift_cluster",
						"name": "warehouse",
						"values": {"node_type": "ra3.xlplus", "number_of_nodes": 3}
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
	if r.Type != "redshift" {
		t.Errorf("Type = %q, want redshift (pkg/cost, pkg/finops, pkg/actuals all key on this exact string)", r.Type)
	}
	if r.InstanceType != "ra3.xlplus" {
		t.Errorf("InstanceType = %q, want ra3.xlplus", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
}

// TestLoadCloudFormationResolvesRedshiftNodeFields mirrors the Terraform
// coverage above for AWS::Redshift::Cluster.
func TestLoadCloudFormationResolvesRedshiftNodeFields(t *testing.T) {
	const sample = `{
  "Resources": {
    "Warehouse": {
      "Type": "AWS::Redshift::Cluster",
      "Properties": {"NodeType": "ra3.xlplus", "NumberOfNodes": 3}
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
	if r.Type != "redshift" {
		t.Errorf("Type = %q, want redshift", r.Type)
	}
	if r.InstanceType != "ra3.xlplus" {
		t.Errorf("InstanceType = %q, want ra3.xlplus", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
}

// TestLoadPulumiResolvesRedshiftNodeFields mirrors the Terraform coverage
// above for aws:redshift/cluster:Cluster.
func TestLoadPulumiResolvesRedshiftNodeFields(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:redshift/cluster:Cluster::warehouse", "type": "aws:redshift/cluster:Cluster", "custom": true, "inputs": {"nodeType": "ra3.xlplus", "numberOfNodes": 3}}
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
	if r.Type != "redshift" {
		t.Errorf("Type = %q, want redshift", r.Type)
	}
	if r.InstanceType != "ra3.xlplus" {
		t.Errorf("InstanceType = %q, want ra3.xlplus", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
}

// ---- OpenSearch ----

// TestBuildTerraformInfrastructureResolvesOpenSearchClusterConfig covers
// the Terraform aws_opensearch_domain case's nested cluster_config.
// instance_type/instance_count read.
func TestBuildTerraformInfrastructureResolvesOpenSearchClusterConfig(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_opensearch_domain.search",
						"type": "aws_opensearch_domain",
						"name": "search",
						"values": {
							"cluster_config": [{"instance_type": "r6g.large.search", "instance_count": 3}]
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
	if r.InstanceType != "r6g.large.search" {
		t.Errorf("InstanceType = %q, want r6g.large.search", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
}

// TestLoadCloudFormationResolvesOpenSearchClusterConfig mirrors the
// Terraform coverage above for AWS::OpenSearchService::Domain.
func TestLoadCloudFormationResolvesOpenSearchClusterConfig(t *testing.T) {
	const sample = `{
  "Resources": {
    "Search": {
      "Type": "AWS::OpenSearchService::Domain",
      "Properties": {
        "ClusterConfig": {"InstanceType": "r6g.large.search", "InstanceCount": 3}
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
	if r.InstanceType != "r6g.large.search" {
		t.Errorf("InstanceType = %q, want r6g.large.search", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
}

// TestLoadCloudFormationResolvesLegacyElasticsearchClusterConfig confirms
// the older AWS::Elasticsearch::Domain's differently-named
// ElasticsearchClusterConfig block is also read (same shared code path as
// AWS::OpenSearchService::Domain above).
func TestLoadCloudFormationResolvesLegacyElasticsearchClusterConfig(t *testing.T) {
	const sample = `{
  "Resources": {
    "Search": {
      "Type": "AWS::Elasticsearch::Domain",
      "Properties": {
        "ElasticsearchClusterConfig": {"InstanceType": "m5.large.elasticsearch", "InstanceCount": 2}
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
	if r.InstanceType != "m5.large.elasticsearch" {
		t.Errorf("InstanceType = %q, want m5.large.elasticsearch", r.InstanceType)
	}
	if r.Count != 2 {
		t.Errorf("Count = %d, want 2", r.Count)
	}
}

// TestLoadPulumiResolvesOpenSearchClusterConfig mirrors the Terraform
// coverage above for aws:opensearch/domain:Domain.
func TestLoadPulumiResolvesOpenSearchClusterConfig(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:opensearch/domain:Domain::search", "type": "aws:opensearch/domain:Domain", "custom": true, "inputs": {
        "clusterConfig": {"instanceType": "r6g.large.search", "instanceCount": 3}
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
	if r.InstanceType != "r6g.large.search" {
		t.Errorf("InstanceType = %q, want r6g.large.search", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
}

// ---- ElastiCache (classic) ----

// TestBuildTerraformInfrastructureResolvesElastiCacheClusterNodeEngine
// covers the Terraform aws_elasticache_cluster case's node_type+engine
// composition into InstanceType, and num_cache_nodes into Count.
func TestBuildTerraformInfrastructureResolvesElastiCacheClusterNodeEngine(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elasticache_cluster.cache",
						"type": "aws_elasticache_cluster",
						"name": "cache",
						"values": {"node_type": "cache.r6g.large", "engine": "valkey", "num_cache_nodes": 1}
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
	if r.InstanceType != "cache.r6g.large_valkey" {
		t.Errorf("InstanceType = %q, want cache.r6g.large_valkey", r.InstanceType)
	}
	if r.Count != 1 {
		t.Errorf("Count = %d, want 1", r.Count)
	}
}

// TestBuildTerraformInfrastructureElastiCacheClusterEngineDefaultsToRedis
// confirms an aws_elasticache_cluster with no declared engine composes
// InstanceType with Terraform's own real "redis" default, not an
// arbitrarily invented one.
func TestBuildTerraformInfrastructureElastiCacheClusterEngineDefaultsToRedis(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elasticache_cluster.cache",
						"type": "aws_elasticache_cluster",
						"name": "cache",
						"values": {"node_type": "cache.t3.micro", "num_cache_nodes": 1}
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
	if got := infra.Resources[0].InstanceType; got != "cache.t3.micro_redis" {
		t.Errorf("InstanceType = %q, want cache.t3.micro_redis", got)
	}
}

// TestBuildTerraformInfrastructureResolvesElastiCacheReplicationGroupNodeEngine
// covers the Terraform aws_elasticache_replication_group case — same
// node_type+engine composition, but Count from num_cache_clusters instead
// of num_cache_nodes.
func TestBuildTerraformInfrastructureResolvesElastiCacheReplicationGroupNodeEngine(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elasticache_replication_group.cache",
						"type": "aws_elasticache_replication_group",
						"name": "cache",
						"values": {"node_type": "cache.r6g.large", "engine": "redis", "num_cache_clusters": 3}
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
	if r.InstanceType != "cache.r6g.large_redis" {
		t.Errorf("InstanceType = %q, want cache.r6g.large_redis", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
}

// TestLoadCloudFormationResolvesElastiCacheCacheClusterNodeEngine mirrors
// the Terraform aws_elasticache_cluster coverage for
// AWS::ElastiCache::CacheCluster — confirms the CFN-specific
// "CacheNodeType"/"NumCacheNodes" property names are read correctly.
func TestLoadCloudFormationResolvesElastiCacheCacheClusterNodeEngine(t *testing.T) {
	const sample = `{
  "Resources": {
    "Cache": {
      "Type": "AWS::ElastiCache::CacheCluster",
      "Properties": {"CacheNodeType": "cache.r6g.large", "Engine": "memcached", "NumCacheNodes": 2}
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
	if r.InstanceType != "cache.r6g.large_memcached" {
		t.Errorf("InstanceType = %q, want cache.r6g.large_memcached", r.InstanceType)
	}
	if r.Count != 2 {
		t.Errorf("Count = %d, want 2", r.Count)
	}
}

// TestLoadCloudFormationResolvesElastiCacheReplicationGroupNodeEngine
// confirms AWS::ElastiCache::ReplicationGroup reads the differently-named
// "NumCacheClusters" property instead of CacheCluster's "NumCacheNodes" —
// same shared CFN case, disambiguated by the real resource type string.
func TestLoadCloudFormationResolvesElastiCacheReplicationGroupNodeEngine(t *testing.T) {
	const sample = `{
  "Resources": {
    "Cache": {
      "Type": "AWS::ElastiCache::ReplicationGroup",
      "Properties": {"CacheNodeType": "cache.r6g.large", "Engine": "redis", "NumCacheClusters": 3}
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
	if r.InstanceType != "cache.r6g.large_redis" {
		t.Errorf("InstanceType = %q, want cache.r6g.large_redis", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3 (from NumCacheClusters, not NumCacheNodes)", r.Count)
	}
}

// TestLoadPulumiResolvesElastiCacheReplicationGroupNodeEngine mirrors the
// Terraform aws_elasticache_replication_group coverage for
// aws:elasticache/replicationGroup:ReplicationGroup — confirms Pulumi's
// "numCacheClusters" input is read instead of Cluster's "numCacheNodes".
func TestLoadPulumiResolvesElastiCacheReplicationGroupNodeEngine(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:elasticache/replicationGroup:ReplicationGroup::cache", "type": "aws:elasticache/replicationGroup:ReplicationGroup", "custom": true, "inputs": {
        "nodeType": "cache.r6g.large", "engine": "redis", "numCacheClusters": 3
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
	if r.InstanceType != "cache.r6g.large_redis" {
		t.Errorf("InstanceType = %q, want cache.r6g.large_redis", r.InstanceType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3 (from numCacheClusters, not numCacheNodes)", r.Count)
	}
}
