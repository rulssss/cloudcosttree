package parser

import "testing"

// TestBuildTerraformInfrastructureBatchComputeEnvironmentEC2 covers the
// real gap found in the round-11 gap sweep: aws_batch_compute_environment
// previously had zero representation at all (fell through the generic
// default case with no pricing-relevant fields captured). EC2-type
// compute_resources.min_vcpus (the billed floor) and desired_vcpus (kept
// for the JSON export only) are both captured — see
// model.Resource.MinCapacity / .BatchDesiredVCPU's doc comment.
func TestBuildTerraformInfrastructureBatchComputeEnvironmentEC2(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_batch_compute_environment.ec2",
						"type": "aws_batch_compute_environment",
						"name": "ec2",
						"values": {
							"compute_resources": [{
								"type": "EC2",
								"instance_type": ["m5.large"],
								"desired_vcpus": 8,
								"min_vcpus": 0,
								"max_vcpus": 16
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
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "batch_compute_environment" {
		t.Errorf("Type = %q, want batch_compute_environment", r.Type)
	}
	if r.BatchComputeEnvironmentType != "EC2" {
		t.Errorf("BatchComputeEnvironmentType = %q, want EC2", r.BatchComputeEnvironmentType)
	}
	if r.InstanceType != "m5.large" {
		t.Errorf("InstanceType = %q, want m5.large", r.InstanceType)
	}
	if r.BatchDesiredVCPU != 8 {
		t.Errorf("BatchDesiredVCPU = %v, want 8", r.BatchDesiredVCPU)
	}
}

// TestBuildTerraformInfrastructureBatchComputeEnvironmentOptimalInstanceType
// confirms instance_type=["optimal"] (Batch's real shorthand for "let
// Batch choose") is left as an empty InstanceType rather than guessed.
func TestBuildTerraformInfrastructureBatchComputeEnvironmentOptimalInstanceType(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_batch_compute_environment.ec2",
						"type": "aws_batch_compute_environment",
						"name": "ec2",
						"values": {
							"compute_resources": [{
								"type": "EC2",
								"instance_type": ["optimal"],
								"desired_vcpus": 8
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
	r := infra.Resources[0]
	if r.InstanceType != "" {
		t.Errorf("InstanceType = %q, want empty for instance_type=[\"optimal\"]", r.InstanceType)
	}
}

// TestBuildTerraformInfrastructureBatchComputeEnvironmentSpotStaysUnpriceable
// confirms a SPOT compute environment is still parsed (visible in the
// tree) but doesn't carry EC2-only pricing fields — pkg/cost.HourlyRate's
// "batch_compute_environment" case is what actually leaves it unpriced.
func TestBuildTerraformInfrastructureBatchComputeEnvironmentSpotStaysUnpriceable(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_batch_compute_environment.spot",
						"type": "aws_batch_compute_environment",
						"name": "spot",
						"values": {
							"compute_resources": [{
								"type": "SPOT",
								"instance_type": ["m5.large"],
								"desired_vcpus": 8,
								"bid_percentage": 50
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
	r := infra.Resources[0]
	if r.BatchComputeEnvironmentType != "SPOT" {
		t.Errorf("BatchComputeEnvironmentType = %q, want SPOT", r.BatchComputeEnvironmentType)
	}
	if r.InstanceType != "" || r.BatchDesiredVCPU != 0 {
		t.Errorf("SPOT compute environment should not carry EC2-only pricing fields, got InstanceType=%q BatchDesiredVCPU=%v", r.InstanceType, r.BatchDesiredVCPU)
	}
}
