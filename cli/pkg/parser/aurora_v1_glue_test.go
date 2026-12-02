package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesAuroraServerlessV1EngineModeAndMinCapacity
// covers the Terraform aws_rds_cluster case's direct (non-cross-referenced)
// read of engine_mode/scaling_configuration.min_capacity — see
// pkg/parser/parser.go's aws_rds_cluster case and pkg/cost/prices.go's
// "rds_cluster" case for how EngineMode/MinCapacity are used to price
// Aurora Serverless v1 by real declared ACU instead of the old flat
// provisioned-instance stand-in.
func TestBuildTerraformInfrastructureResolvesAuroraServerlessV1EngineModeAndMinCapacity(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_rds_cluster.serverless",
						"type": "aws_rds_cluster",
						"name": "serverless",
						"values": {
							"engine_mode": "serverless",
							"scaling_configuration": [{"min_capacity": 4, "max_capacity": 16}]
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
	if r.Type != "rds_cluster" {
		t.Errorf("Type = %q, want rds_cluster", r.Type)
	}
	if r.EngineMode != "serverless" {
		t.Errorf("EngineMode = %q, want serverless", r.EngineMode)
	}
	if r.MinCapacity != 4 {
		t.Errorf("MinCapacity = %v, want 4", r.MinCapacity)
	}
}

// TestBuildTerraformInfrastructureProvisionedAuroraClusterLeavesEngineModeAndMinCapacityZero
// confirms a normal provisioned Aurora cluster (no engine_mode declared) is
// left with a zero-value EngineMode/MinCapacity, so pkg/cost/prices.go's
// serverless-v1 branch is never mistakenly taken for it.
func TestBuildTerraformInfrastructureProvisionedAuroraClusterLeavesEngineModeAndMinCapacityZero(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_rds_cluster.provisioned",
						"type": "aws_rds_cluster",
						"name": "provisioned",
						"values": {"backup_retention_period": 7}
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
	if r.EngineMode != "" {
		t.Errorf("EngineMode = %q, want empty (no engine_mode declared)", r.EngineMode)
	}
	if r.MinCapacity != 0 {
		t.Errorf("MinCapacity = %v, want 0 (no scaling_configuration declared)", r.MinCapacity)
	}
}

// TestBuildTerraformInfrastructureResolvesGlueJobWorkerTypeAndCount covers
// the new aws_glue_job case, which reuses InstanceType for worker_type and
// Count for number_of_workers (see pkg/cost/prices.go's "glue_job" case for
// how these map to AWS's DPU-hour billing).
func TestBuildTerraformInfrastructureResolvesGlueJobWorkerTypeAndCount(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_glue_job.etl",
						"type": "aws_glue_job",
						"name": "etl",
						"values": {"worker_type": "G.2X", "number_of_workers": 6}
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
	if r.Type != "glue_job" {
		t.Errorf("Type = %q, want glue_job", r.Type)
	}
	if r.InstanceType != "G.2X" {
		t.Errorf("InstanceType = %q, want G.2X", r.InstanceType)
	}
	if r.Count != 6 {
		t.Errorf("Count = %d, want 6", r.Count)
	}
}

// TestLoadCloudFormationResolvesAuroraServerlessV1EngineModeAndMinCapacity
// mirrors the Terraform coverage above for AWS::RDS::DBCluster.
func TestLoadCloudFormationResolvesAuroraServerlessV1EngineModeAndMinCapacity(t *testing.T) {
	const sample = `{
  "Resources": {
    "ServerlessCluster": {
      "Type": "AWS::RDS::DBCluster",
      "Properties": {
        "EngineMode": "serverless",
        "ScalingConfiguration": {"MinCapacity": 2, "MaxCapacity": 16}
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
	if r.EngineMode != "serverless" {
		t.Errorf("EngineMode = %q, want serverless", r.EngineMode)
	}
	if r.MinCapacity != 2 {
		t.Errorf("MinCapacity = %v, want 2", r.MinCapacity)
	}
}

// TestLoadCloudFormationProvisionedAuroraClusterLeavesEngineModeAndMinCapacityZero
// mirrors the Terraform provisioned-cluster case for CloudFormation.
func TestLoadCloudFormationProvisionedAuroraClusterLeavesEngineModeAndMinCapacityZero(t *testing.T) {
	const sample = `{
  "Resources": {
    "ProvisionedCluster": {
      "Type": "AWS::RDS::DBCluster",
      "Properties": {}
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
	if r.EngineMode != "" {
		t.Errorf("EngineMode = %q, want empty", r.EngineMode)
	}
	if r.MinCapacity != 0 {
		t.Errorf("MinCapacity = %v, want 0", r.MinCapacity)
	}
}

// TestLoadPulumiResolvesAuroraServerlessV1EngineModeAndMinCapacity mirrors
// the Terraform coverage above for aws:rds/cluster:Cluster.
func TestLoadPulumiResolvesAuroraServerlessV1EngineModeAndMinCapacity(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:rds/cluster:Cluster::serverless", "type": "aws:rds/cluster:Cluster", "custom": true, "inputs": {"engineMode": "serverless", "scalingConfiguration": {"minCapacity": 8, "maxCapacity": 32}}}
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
	if r.EngineMode != "serverless" {
		t.Errorf("EngineMode = %q, want serverless", r.EngineMode)
	}
	if r.MinCapacity != 8 {
		t.Errorf("MinCapacity = %v, want 8", r.MinCapacity)
	}
}

// TestLoadPulumiProvisionedAuroraClusterLeavesEngineModeAndMinCapacityZero
// mirrors the Terraform provisioned-cluster case for Pulumi.
func TestLoadPulumiProvisionedAuroraClusterLeavesEngineModeAndMinCapacityZero(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:rds/cluster:Cluster::provisioned", "type": "aws:rds/cluster:Cluster", "custom": true, "inputs": {}}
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
	if r.EngineMode != "" {
		t.Errorf("EngineMode = %q, want empty", r.EngineMode)
	}
	if r.MinCapacity != 0 {
		t.Errorf("MinCapacity = %v, want 0", r.MinCapacity)
	}
}
