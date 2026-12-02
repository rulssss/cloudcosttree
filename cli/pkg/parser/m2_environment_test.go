package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesM2EnvironmentFields covers the
// Terraform aws_m2_environment case's real instance_type/engine_type/
// high_availability_config.desired_capacity read — see
// pkg/cost/prices.go's "m2_environment" case for how these price a real
// environment.
func TestBuildTerraformInfrastructureResolvesM2EnvironmentFields(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_m2_environment.mainframe",
						"type": "aws_m2_environment",
						"name": "mainframe",
						"values": {
							"instance_type": "m5.large",
							"engine_type": "microfocus",
							"high_availability_config": [{"desired_capacity": 2}]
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
	if r.Type != "m2_environment" {
		t.Errorf("Type = %q, want m2_environment", r.Type)
	}
	if r.InstanceType != "m5.large_microfocus" {
		t.Errorf("InstanceType = %q, want m5.large_microfocus", r.InstanceType)
	}
	if r.Count != 2 {
		t.Errorf("Count = %d, want 2", r.Count)
	}
}

// TestBuildTerraformInfrastructureM2EnvironmentNoHAConfigLeavesCountZero
// confirms a real aws_m2_environment with no high_availability_config
// block at all (a legitimate, valid single-instance environment) leaves
// Count at its zero value — resourceCount (pkg/cost/prices.go) already
// treats that as "1 instance", matching AWS's real default.
func TestBuildTerraformInfrastructureM2EnvironmentNoHAConfigLeavesCountZero(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_m2_environment.mainframe",
						"type": "aws_m2_environment",
						"name": "mainframe",
						"values": {
							"instance_type": "m5.large",
							"engine_type": "bluage"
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
	if r.Count != 0 {
		t.Errorf("Count = %d, want 0 (no high_availability_config block)", r.Count)
	}
}

// TestLoadCloudFormationResolvesM2EnvironmentFields mirrors the Terraform
// coverage above for AWS::M2::Environment.
func TestLoadCloudFormationResolvesM2EnvironmentFields(t *testing.T) {
	const sample = `{
  "Resources": {
    "Mainframe": {
      "Type": "AWS::M2::Environment",
      "Properties": {
        "InstanceType": "m5.large",
        "EngineType": "microfocus",
        "HighAvailabilityConfig": {"DesiredCapacity": 2}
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
	if r.Type != "m2_environment" {
		t.Errorf("Type = %q, want m2_environment", r.Type)
	}
	if r.InstanceType != "m5.large_microfocus" {
		t.Errorf("InstanceType = %q, want m5.large_microfocus", r.InstanceType)
	}
	if r.Count != 2 {
		t.Errorf("Count = %d, want 2", r.Count)
	}
}

// TestLoadPulumiResolvesM2EnvironmentFields mirrors the Terraform coverage
// above for aws:m2/environment:Environment.
func TestLoadPulumiResolvesM2EnvironmentFields(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:m2/environment:Environment::mainframe", "type": "aws:m2/environment:Environment", "custom": true, "inputs": {
        "instanceType": "m5.large",
        "engineType": "microfocus",
        "highAvailabilityConfig": {"desiredCapacity": 2}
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
	if r.Type != "m2_environment" {
		t.Errorf("Type = %q, want m2_environment", r.Type)
	}
	if r.InstanceType != "m5.large_microfocus" {
		t.Errorf("InstanceType = %q, want m5.large_microfocus", r.InstanceType)
	}
	if r.Count != 2 {
		t.Errorf("Count = %d, want 2", r.Count)
	}
}
