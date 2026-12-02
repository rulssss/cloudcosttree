package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesVpcEndpointFields covers the
// Terraform aws_vpc_endpoint case's real vpc_endpoint_type/subnet_ids read
// — Round 7 sweep regression coverage for a bug where every vpc_endpoint
// fell through to the generic "aws_" fallback (Type only, VpcEndpointType/
// Count both always empty), silently pricing every endpoint type at the
// same flat Interface rate. See pkg/cost/prices.go's "vpc_endpoint" remap
// for how VpcEndpointType now dispatches to a real per-type rate.
func TestBuildTerraformInfrastructureResolvesVpcEndpointFields(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_vpc_endpoint.s3",
						"type": "aws_vpc_endpoint",
						"name": "s3",
						"values": {
							"vpc_endpoint_type": "Interface",
							"subnet_ids": ["subnet-a", "subnet-b", "subnet-c"]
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
	if r.Type != "vpc_endpoint" {
		t.Errorf("Type = %q, want vpc_endpoint", r.Type)
	}
	if r.VpcEndpointType != "Interface" {
		t.Errorf("VpcEndpointType = %q, want Interface", r.VpcEndpointType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3 (real subnet_ids length)", r.Count)
	}
}

// TestBuildTerraformInfrastructureVpcEndpointGatewayHasNoSubnetIds confirms
// a real Gateway endpoint (subnet_ids forbidden by AWS for this type)
// leaves Count at its zero value, and that vpc_endpoint_type isn't even
// declared (Terraform's real schema default) still comes through as an
// empty string rather than a fabricated "Gateway".
func TestBuildTerraformInfrastructureVpcEndpointGatewayHasNoSubnetIds(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_vpc_endpoint.s3",
						"type": "aws_vpc_endpoint",
						"name": "s3",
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
	r := infra.Resources[0]
	if r.VpcEndpointType != "" {
		t.Errorf("VpcEndpointType = %q, want empty (not declared)", r.VpcEndpointType)
	}
	if r.Count != 0 {
		t.Errorf("Count = %d, want 0 (no subnet_ids)", r.Count)
	}
}

// TestLoadCloudFormationResolvesVpcEndpointFields mirrors the Terraform
// coverage above for AWS::EC2::VPCEndpoint.
func TestLoadCloudFormationResolvesVpcEndpointFields(t *testing.T) {
	const sample = `{
  "Resources": {
    "S3Endpoint": {
      "Type": "AWS::EC2::VPCEndpoint",
      "Properties": {
        "VpcEndpointType": "Interface",
        "SubnetIds": ["subnet-a", "subnet-b", "subnet-c"]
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
	if r.Type != "vpc_endpoint" {
		t.Errorf("Type = %q, want vpc_endpoint", r.Type)
	}
	if r.VpcEndpointType != "Interface" {
		t.Errorf("VpcEndpointType = %q, want Interface", r.VpcEndpointType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3 (real SubnetIds length)", r.Count)
	}
}

// TestLoadPulumiResolvesVpcEndpointFields mirrors the Terraform coverage
// above for aws:ec2/vpcEndpoint:VpcEndpoint.
func TestLoadPulumiResolvesVpcEndpointFields(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/vpcEndpoint:VpcEndpoint::s3", "type": "aws:ec2/vpcEndpoint:VpcEndpoint", "custom": true, "inputs": {
        "vpcEndpointType": "Interface",
        "subnetIds": ["subnet-a", "subnet-b", "subnet-c"]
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
	if r.Type != "vpc_endpoint" {
		t.Errorf("Type = %q, want vpc_endpoint", r.Type)
	}
	if r.VpcEndpointType != "Interface" {
		t.Errorf("VpcEndpointType = %q, want Interface", r.VpcEndpointType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3 (real subnetIds length)", r.Count)
	}
}
