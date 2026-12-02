package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 34: an EC2 instance with an auto-assigned public IPv4
// (associate_public_ip_address = true) AND a standalone Elastic IP
// associated with it was billed the ~$3.65/mo "in-use public IPv4" rate
// twice — once on the instance, once on the aws_eip resource. AWS releases
// the auto-assigned address when an Elastic IP is associated, so there is
// exactly one address and one charge. The parser now clears PublicIPv4 on
// any instance an aws_eip / aws_eip_association (or the CFN/Pulumi
// equivalents) points at; the EIP resource keeps its own charge.

func eipByName(rs []model.Resource) map[string]model.Resource {
	out := map[string]model.Resource{}
	var walk func([]model.Resource)
	walk = func(list []model.Resource) {
		for _, r := range list {
			out[r.Name] = r
			walk(r.Children)
		}
	}
	walk(rs)
	return out
}

func TestTerraformEIPClearsInstancePublicIPv4_ConfigGraph(t *testing.T) {
	// Fresh plan: `instance = aws_instance.web.id` is "known after apply", so
	// it is absent from planned_values and must be resolved from the config
	// reference graph.
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_instance.web", "type": "aws_instance", "name": "web",
				"values": {"instance_type": "t3.micro", "associate_public_ip_address": true}},
			{"address": "aws_instance.bare", "type": "aws_instance", "name": "bare",
				"values": {"instance_type": "t3.micro", "associate_public_ip_address": true}},
			{"address": "aws_eip.web", "type": "aws_eip", "name": "web", "values": {"domain": "vpc"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_instance.web", "type": "aws_instance", "expressions": {
				"instance_type": {"constant_value": "t3.micro"},
				"associate_public_ip_address": {"constant_value": true}}},
			{"address": "aws_instance.bare", "type": "aws_instance", "expressions": {
				"instance_type": {"constant_value": "t3.micro"},
				"associate_public_ip_address": {"constant_value": true}}},
			{"address": "aws_eip.web", "type": "aws_eip", "expressions": {
				"instance": {"references": ["aws_instance.web.id", "aws_instance.web"]}}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := eipByName(infra.Resources)
	if byName["web"].Type == "ec2" && byName["web"].PublicIPv4 {
		t.Errorf("aws_instance.web PublicIPv4 = true, want false (Elastic IP associated → auto-assigned released)")
	}
	if !byName["bare"].PublicIPv4 {
		t.Errorf("aws_instance.bare PublicIPv4 = false, want true (no Elastic IP → keeps its auto-assigned charge)")
	}
}

func TestTerraformEIPClearsInstancePublicIPv4_StateFile(t *testing.T) {
	// Applied state: no configuration graph, but the association carries the
	// real instance id directly.
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_instance.web", "type": "aws_instance", "name": "web",
				"values": {"id": "i-abc123", "instance_type": "t3.micro", "associate_public_ip_address": true}},
			{"address": "aws_eip_association.web", "type": "aws_eip_association", "name": "web",
				"values": {"instance_id": "i-abc123", "allocation_id": "eipalloc-1"}},
			{"address": "aws_eip.web", "type": "aws_eip", "name": "web",
				"values": {"id": "eipalloc-1", "domain": "vpc"}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if r := eipByName(infra.Resources)["web"]; r.Type == "ec2" && r.PublicIPv4 {
		t.Errorf("aws_instance.web PublicIPv4 = true, want false (aws_eip_association matches by instance_id)")
	}
}

func TestCloudFormationEIPClearsInstancePublicIPv4(t *testing.T) {
	const cfn = `{
  "Resources": {
    "Web": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "t3.micro", "NetworkInterfaces": [{"DeviceIndex": "0", "AssociatePublicIpAddress": true}]}},
    "Bare": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "t3.micro", "NetworkInterfaces": [{"DeviceIndex": "0", "AssociatePublicIpAddress": true}]}},
    "WebEIP": {"Type": "AWS::EC2::EIP", "Properties": {"Domain": "vpc", "InstanceId": {"Ref": "Web"}}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := eipByName(infra.Resources)
	if byName["Web"].PublicIPv4 {
		t.Errorf("CFN Web PublicIPv4 = true, want false (AWS::EC2::EIP InstanceId Ref)")
	}
	if !byName["Bare"].PublicIPv4 {
		t.Errorf("CFN Bare PublicIPv4 = false, want true (no EIP)")
	}
}

func TestPulumiEIPClearsInstancePublicIPv4(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:ec2/instance:Instance::web", "type": "aws:ec2/instance:Instance", "custom": true,
      "inputs": {"instanceType": "t3.micro", "associatePublicIpAddress": true}, "outputs": {"id": "i-web"}},
    {"urn": "urn:pulumi:s::p::aws:ec2/instance:Instance::bare", "type": "aws:ec2/instance:Instance", "custom": true,
      "inputs": {"instanceType": "t3.micro", "associatePublicIpAddress": true}, "outputs": {"id": "i-bare"}},
    {"urn": "urn:pulumi:s::p::aws:ec2/eip:Eip::web", "type": "aws:ec2/eip:Eip", "custom": true,
      "inputs": {"instance": "i-web"}}
  ]}
}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := eipByName(infra.Resources)
	if byName["web"].PublicIPv4 {
		t.Errorf("Pulumi web PublicIPv4 = true, want false (aws:ec2/eip:Eip instance input)")
	}
	if !byName["bare"].PublicIPv4 {
		t.Errorf("Pulumi bare PublicIPv4 = false, want true (no EIP)")
	}
}
