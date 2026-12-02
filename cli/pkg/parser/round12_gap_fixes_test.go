package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesOpenSearchEBSAndMasterWarm covers
// the aws_opensearch_domain case's real ebs_options (per-data-node
// storage) and cluster_config.dedicated_master_*/warm_* (synthetic
// Children) reads — see pkg/parser/parser.go's aws_opensearch_domain case
// and pkg/cost/prices.go's "opensearch_domain"/"opensearch_domain_master"/
// "opensearch_domain_warm" cases.
func TestBuildTerraformInfrastructureResolvesOpenSearchEBSAndMasterWarm(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_opensearch_domain.logs",
						"type": "aws_opensearch_domain",
						"name": "logs",
						"values": {
							"cluster_config": [{
								"instance_type": "m5.large.search",
								"instance_count": 3,
								"dedicated_master_enabled": true,
								"dedicated_master_type": "m5.large.search",
								"dedicated_master_count": 3,
								"warm_enabled": true,
								"warm_type": "ultrawarm1.medium.search",
								"warm_count": 2
							}],
							"ebs_options": [{
								"ebs_enabled": true,
								"volume_type": "gp3",
								"volume_size": 100,
								"throughput": 250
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
	if r.Type != "opensearch_domain" {
		t.Fatalf("Type = %q, want opensearch_domain", r.Type)
	}
	if r.VolumeType != "gp3" || r.SizeGB != 100 {
		t.Errorf("VolumeType/SizeGB = %q/%d, want gp3/100", r.VolumeType, r.SizeGB)
	}
	// iops/throughput are deliberately NOT read into the shared IOPS/
	// Throughput fields -- this catalog has no real OpenSearch per-unit
	// rate for them, and reusing those fields would let HourlyRate's
	// generic non-RDS surcharge silently charge the unrelated EC2/EBS
	// per-unit rate on top (see the aws_opensearch_domain case's doc
	// comment).
	if r.IOPS != 0 || r.Throughput != 0 {
		t.Errorf("IOPS/Throughput = %d/%v, want 0/0 (not read from ebs_options)", r.IOPS, r.Throughput)
	}
	if len(r.Children) != 2 {
		t.Fatalf("len(r.Children) = %d, want 2: %+v", len(r.Children), r.Children)
	}
	var sawMaster, sawWarm bool
	for _, c := range r.Children {
		switch c.Type {
		case "opensearch_domain_master":
			sawMaster = true
			if c.InstanceType != "m5.large.search" || c.Count != 3 {
				t.Errorf("master child = %+v, want instance_type m5.large.search, count 3", c)
			}
		case "opensearch_domain_warm":
			sawWarm = true
			if c.InstanceType != "ultrawarm1.medium.search" || c.Count != 2 {
				t.Errorf("warm child = %+v, want instance_type ultrawarm1.medium.search, count 2", c)
			}
		default:
			t.Errorf("unexpected child type %q", c.Type)
		}
	}
	if !sawMaster || !sawWarm {
		t.Errorf("sawMaster=%v sawWarm=%v, want both true", sawMaster, sawWarm)
	}
}

// TestBuildTerraformInfrastructureOpenSearchNoMasterOrWarmHasNoChildren
// confirms a domain with no dedicated_master_enabled/warm_enabled declared
// gets no synthetic children at all (not empty-but-priced placeholders).
func TestBuildTerraformInfrastructureOpenSearchNoMasterOrWarmHasNoChildren(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_opensearch_domain.logs",
						"type": "aws_opensearch_domain",
						"name": "logs",
						"values": {
							"cluster_config": [{"instance_type": "m5.large.search", "instance_count": 1}]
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
	r := infra.Resources[0]
	if len(r.Children) != 0 {
		t.Errorf("len(r.Children) = %d, want 0: %+v", len(r.Children), r.Children)
	}
	if r.SizeGB != 0 || r.VolumeType != "" {
		t.Errorf("SizeGB/VolumeType = %d/%q, want 0/\"\" (no ebs_options declared)", r.SizeGB, r.VolumeType)
	}
}

// TestBuildTerraformInfrastructureElastiCacheClusterModeShardingCount
// covers aws_elasticache_replication_group's real num_node_groups x
// (1 + replicas_per_node_group) total node count -- see
// pkg/parser/parser.go's aws_elasticache_replication_group case.
func TestBuildTerraformInfrastructureElastiCacheClusterModeShardingCount(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elasticache_replication_group.cache",
						"type": "aws_elasticache_replication_group",
						"name": "cache",
						"values": {
							"node_type": "cache.r6g.large",
							"engine": "redis",
							"num_node_groups": 3,
							"replicas_per_node_group": 2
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
	r := infra.Resources[0]
	if r.Type != "elasticache_cluster" {
		t.Fatalf("Type = %q, want elasticache_cluster", r.Type)
	}
	if r.Count != 9 {
		t.Errorf("Count = %d, want 9 (3 node groups x (1 primary + 2 replicas))", r.Count)
	}
}

// TestBuildTerraformInfrastructureElastiCacheNodeGroupConfigurationCount
// covers the per-shard node_group_configuration form (real, valid
// alongside num_node_groups, letting each shard declare its own
// replica_count instead of a uniform replicas_per_node_group).
func TestBuildTerraformInfrastructureElastiCacheNodeGroupConfigurationCount(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elasticache_replication_group.cache",
						"type": "aws_elasticache_replication_group",
						"name": "cache",
						"values": {
							"node_type": "cache.r6g.large",
							"engine": "redis",
							"num_node_groups": 2,
							"node_group_configuration": [
								{"replica_count": 1},
								{"replica_count": 3}
							]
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
	if r := infra.Resources[0]; r.Count != 6 {
		t.Errorf("Count = %d, want 6 ((1+1) + (1+3), per-shard replica_count)", r.Count)
	}
}

// TestBuildTerraformInfrastructureElastiCacheClusterModeDisabledUnaffected
// confirms the pre-existing num_cache_clusters path is unchanged when
// cluster-mode sharding isn't declared.
func TestBuildTerraformInfrastructureElastiCacheClusterModeDisabledUnaffected(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elasticache_replication_group.cache",
						"type": "aws_elasticache_replication_group",
						"name": "cache",
						"values": {
							"node_type": "cache.r6g.large",
							"engine": "redis",
							"num_cache_clusters": 2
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
	if r := infra.Resources[0]; r.Count != 2 {
		t.Errorf("Count = %d, want 2 (num_cache_clusters, cluster mode disabled)", r.Count)
	}
}

// TestBuildTerraformInfrastructureFSxStorageCapacity covers all 4
// aws_fsx_*_file_system types' real declared storage_capacity read into
// SizeGB.
func TestBuildTerraformInfrastructureFSxStorageCapacity(t *testing.T) {
	cases := []struct {
		tfType   string
		wantType string
	}{
		{"aws_fsx_windows_file_system", "fsx_windows_file_system"},
		{"aws_fsx_lustre_file_system", "fsx_lustre_file_system"},
		{"aws_fsx_openzfs_file_system", "fsx_openzfs_file_system"},
		{"aws_fsx_ontap_file_system", "fsx_ontap_file_system"},
	}
	for _, tc := range cases {
		t.Run(tc.tfType, func(t *testing.T) {
			data := []byte(`{
				"planned_values": {
					"root_module": {
						"resources": [
							{
								"address": "` + tc.tfType + `.fs",
								"type": "` + tc.tfType + `",
								"name": "fs",
								"values": {"storage_capacity": 512}
							}
						]
					}
				}
			}`)
			infra, err := buildTerraformInfrastructure(data)
			if err != nil {
				t.Fatalf("buildTerraformInfrastructure: %v", err)
			}
			r := infra.Resources[0]
			if r.Type != tc.wantType {
				t.Errorf("Type = %q, want %q", r.Type, tc.wantType)
			}
			if r.SizeGB != 512 {
				t.Errorf("SizeGB = %d, want 512", r.SizeGB)
			}
		})
	}
}

// TestBuildTerraformInfrastructureFSxNoStorageCapacityLeavesSizeGBZero
// confirms a real restore-from-backup FSx (storage_capacity legitimately
// absent) doesn't invent a value.
func TestBuildTerraformInfrastructureFSxNoStorageCapacityLeavesSizeGBZero(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_fsx_windows_file_system.fs",
						"type": "aws_fsx_windows_file_system",
						"name": "fs",
						"values": {}
					}
				]
			}
		}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if r := infra.Resources[0]; r.SizeGB != 0 {
		t.Errorf("SizeGB = %d, want 0", r.SizeGB)
	}
}

// TestBuildTerraformInfrastructureECSTaskDefinitionEphemeralStorage covers
// aws_ecs_task_definition's real declared ephemeral_storage.size_in_gib
// read into SizeGB, both directly on the task definition and via
// aws_ecs_service's task_definition cross-reference.
func TestBuildTerraformInfrastructureECSTaskDefinitionEphemeralStorage(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_ecs_task_definition.app",
						"type": "aws_ecs_task_definition",
						"name": "app",
						"values": {
							"family": "app",
							"requires_compatibilities": ["FARGATE"],
							"cpu": "512",
							"memory": "1024",
							"ephemeral_storage": [{"size_in_gib": 50}]
						}
					},
					{
						"address": "aws_ecs_service.app",
						"type": "aws_ecs_service",
						"name": "app",
						"values": {
							"task_definition": "app",
							"desired_count": 2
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
	var sawTaskDef, sawService bool
	for i := range infra.Resources {
		r := &infra.Resources[i]
		switch r.Type {
		// "_referenced" because aws_ecs_service.app resolves this task
		// definition -- its Fargate compute is priced through that service
		// line instead, see referencedFargateTaskDefinitions' doc comment.
		// SizeGB stays populated for introspection even though this
		// resource itself prices as (free).
		case "ecs_task_definition_referenced":
			sawTaskDef = true
			if r.SizeGB != 50 {
				t.Errorf("task_definition SizeGB = %d, want 50", r.SizeGB)
			}
		case "ecs_service":
			sawService = true
			if r.SizeGB != 50 {
				t.Errorf("service (cross-referenced) SizeGB = %d, want 50", r.SizeGB)
			}
		}
	}
	if !sawTaskDef || !sawService {
		t.Errorf("sawTaskDef=%v sawService=%v, want both true", sawTaskDef, sawService)
	}
}
