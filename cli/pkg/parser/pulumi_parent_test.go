package parser

import "testing"

// TestLoadPulumiNestsResourcesViaParent covers a real gap: `pulumi stack
// export`'s own real "parent" field on every resource (the URN of a
// ComponentResource/resource that declared it as a child) was never read
// at all -- every Pulumi stack export produced a flat top-level list
// regardless of real declared parenting, while the equivalent Terraform
// depends_on/CloudFormation DependsOn already nested resources.
func TestLoadPulumiNestsResourcesViaParent(t *testing.T) {
	data := []byte(`{
		"deployment": {
			"resources": [
				{"urn": "urn:pulumi:stack::proj::aws:ec2/instance:Instance::web", "type": "aws:ec2/instance:Instance", "custom": true, "inputs": {"instanceType": "m5.large"}},
				{
					"urn": "urn:pulumi:stack::proj::aws:ebs/volume:Volume::data",
					"type": "aws:ebs/volume:Volume",
					"custom": true,
					"parent": "urn:pulumi:stack::proj::aws:ec2/instance:Instance::web",
					"inputs": {"size": 100, "type": "gp3"}
				}
			]
		}
	}`)

	infra, err := loadPulumiBytes(data)
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1 (only the ec2 instance at top level): %+v", len(infra.Resources), infra.Resources)
	}
	instance := infra.Resources[0]
	if instance.Name != "web" {
		t.Fatalf("top-level resource Name = %q, want web", instance.Name)
	}
	if len(instance.Children) != 1 || instance.Children[0].Name != "data" {
		t.Fatalf("web.Children = %+v, want [data]", instance.Children)
	}
}

// TestLoadPulumiParentPointingAtComponentStaysTopLevel confirms a resource
// whose real parent is a ComponentResource (filtered out entirely, never a
// converted node) stays a top-level sibling instead of vanishing or
// erroring -- the "no resolved parent" fallback.
func TestLoadPulumiParentPointingAtComponentStaysTopLevel(t *testing.T) {
	data := []byte(`{
		"deployment": {
			"resources": [
				{"urn": "urn:pulumi:stack::proj::my:component:MyComponent::app", "type": "my:component:MyComponent", "custom": false},
				{
					"urn": "urn:pulumi:stack::proj::aws:ec2/instance:Instance::web",
					"type": "aws:ec2/instance:Instance",
					"custom": true,
					"parent": "urn:pulumi:stack::proj::my:component:MyComponent::app",
					"inputs": {"instanceType": "m5.large"}
				}
			]
		}
	}`)

	infra, err := loadPulumiBytes(data)
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 || infra.Resources[0].Name != "web" {
		t.Fatalf("infra.Resources = %+v, want [web] at top level (component parent has nowhere real to attach)", infra.Resources)
	}
}
