package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestBuildTerraformInfrastructureResolvesEKSNodeGroupLaunchTemplate covers
// round 25's finding: aws_eks_node_group's instance_types is Optional, and
// when omitted (the standard way to pick a GPU type, Bottlerocket, or a
// custom AMI on a managed node group), the real instance type lives
// entirely on the separate aws_launch_template it references — the same
// cross-reference aws_autoscaling_group already needed, wrongly assumed
// unnecessary for node groups until now.
func TestBuildTerraformInfrastructureResolvesEKSNodeGroupLaunchTemplate(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_launch_template.gpu",
						"type": "aws_launch_template",
						"name": "gpu",
						"values": {"id": "lt-0123abcd", "name": "gpu-lt", "instance_type": "g5.xlarge"}
					},
					{
						"address": "aws_eks_node_group.via_launch_template",
						"type": "aws_eks_node_group",
						"name": "via_launch_template",
						"values": {"launch_template": {"id": "lt-0123abcd", "version": "$Latest"}, "scaling_config": {"desired_size": 2}}
					},
					{
						"address": "aws_eks_node_group.direct",
						"type": "aws_eks_node_group",
						"name": "direct",
						"values": {"instance_types": ["m5.large"], "scaling_config": {"desired_size": 3}}
					},
					{
						"address": "aws_eks_node_group.unresolved",
						"type": "aws_eks_node_group",
						"name": "unresolved",
						"values": {"scaling_config": {"desired_size": 1}}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if got := byName["via_launch_template"]; got.InstanceType != "g5.xlarge" {
		t.Errorf("via_launch_template.InstanceType = %q, want g5.xlarge (resolved from the referenced launch_template)", got.InstanceType)
	}
	if got := byName["direct"]; got.InstanceType != "m5.large" {
		t.Errorf("direct.InstanceType = %q, want m5.large (declared directly, no cross-reference needed)", got.InstanceType)
	}
	if got := byName["unresolved"]; got.InstanceType != "" {
		t.Errorf("unresolved.InstanceType = %q, want empty (neither instance_types nor a resolvable launch_template declared)", got.InstanceType)
	}
}

// TestLoadCloudFormationResolvesEKSNodeGroupLaunchTemplate covers the same
// round 25 gap for CloudFormation, whose LaunchTemplateSpecification uses
// plain "Id"/"Name" properties (confirmed against the real schema
// aws-eks-nodegroup.json) — a different shape from AutoScalingGroup's
// "LaunchTemplateId"/"LaunchTemplateName", not reusable verbatim.
func TestLoadCloudFormationResolvesEKSNodeGroupLaunchTemplate(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Gpu": {"Type": "AWS::EC2::LaunchTemplate", "Properties": {"LaunchTemplateData": {"InstanceType": "g5.xlarge"}}},
    "ViaLaunchTemplate": {"Type": "AWS::EKS::Nodegroup", "Properties": {"NodeRole": "arn:aws:iam::1:role/x", "LaunchTemplate": {"Id": {"Ref": "Gpu"}, "Version": "1"}}},
    "Direct": {"Type": "AWS::EKS::Nodegroup", "Properties": {"NodeRole": "arn:aws:iam::1:role/x", "InstanceTypes": ["m5.large"]}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if got := byName["ViaLaunchTemplate"]; got.InstanceType != "g5.xlarge" {
		t.Errorf("ViaLaunchTemplate.InstanceType = %q, want g5.xlarge", got.InstanceType)
	}
	if got := byName["Direct"]; got.InstanceType != "m5.large" {
		t.Errorf("Direct.InstanceType = %q, want m5.large", got.InstanceType)
	}
}

// TestLoadPulumiResolvesEKSNodeGroupLaunchTemplate covers the same round 25
// gap for Pulumi, whose NodeGroupLaunchTemplate input (confirmed against the
// real @pulumi/aws SDK source) mirrors Terraform's id/name/version shape.
func TestLoadPulumiResolvesEKSNodeGroupLaunchTemplate(t *testing.T) {
	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/launchTemplate:LaunchTemplate::gpu", "type": "aws:ec2/launchTemplate:LaunchTemplate", "custom": true, "inputs": {"instanceType": "g5.xlarge"}, "outputs": {"id": "lt-0123abcd"}},
      {"urn": "urn:pulumi:stack::proj::aws:eks/nodeGroup:NodeGroup::viaLaunchTemplate", "type": "aws:eks/nodeGroup:NodeGroup", "custom": true, "inputs": {"launchTemplate": {"id": "lt-0123abcd", "version": "1"}}},
      {"urn": "urn:pulumi:stack::proj::aws:eks/nodeGroup:NodeGroup::direct", "type": "aws:eks/nodeGroup:NodeGroup", "custom": true, "inputs": {"instanceTypes": ["m5.large"]}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if got := byName["viaLaunchTemplate"]; got.InstanceType != "g5.xlarge" {
		t.Errorf("viaLaunchTemplate.InstanceType = %q, want g5.xlarge", got.InstanceType)
	}
	if got := byName["direct"]; got.InstanceType != "m5.large" {
		t.Errorf("direct.InstanceType = %q, want m5.large", got.InstanceType)
	}
}
