package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestLoadCloudFormationNestsResourcesViaDependsOn covers a real gap:
// CloudFormation's own explicit DependsOn attribute (a real, always-
// available resource property, unlike Terraform's implicit references)
// was never read at all -- every CFN/CDK template produced a flat
// top-level list regardless of real declared dependencies, while the
// equivalent Terraform depends_on already nested resources.
func TestLoadCloudFormationNestsResourcesViaDependsOn(t *testing.T) {
	tmpl := `{
		"Resources": {
			"MyVPC": {"Type": "AWS::EC2::VPC", "Properties": {"CidrBlock": "10.0.0.0/16"}},
			"MyInstance": {
				"Type": "AWS::EC2::Instance",
				"Properties": {"InstanceType": "m5.large"},
				"DependsOn": "MyVPC"
			},
			"MyVolume": {
				"Type": "AWS::EC2::Volume",
				"Properties": {"Size": 100, "VolumeType": "gp3"},
				"DependsOn": ["MyInstance"]
			}
		}
	}`

	infra, err := loadCloudFormationBytes([]byte(tmpl), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}

	// Only MyVPC should be top-level: MyInstance nests under it via
	// DependsOn, and MyVolume nests under MyInstance the same way.
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1 (only MyVPC at top level): %+v", len(infra.Resources), infra.Resources)
	}
	vpc, ok := byName["MyVPC"]
	if !ok {
		t.Fatalf("MyVPC not found at top level: %+v", infra.Resources)
	}
	if len(vpc.Children) != 1 || vpc.Children[0].Name != "MyInstance" {
		t.Fatalf("MyVPC.Children = %+v, want [MyInstance]", vpc.Children)
	}
	instance := vpc.Children[0]
	if len(instance.Children) != 1 || instance.Children[0].Name != "MyVolume" {
		t.Fatalf("MyInstance.Children = %+v, want [MyVolume]", instance.Children)
	}
}

// TestLoadCloudFormationNoDependsOnStaysFlat confirms a template with no
// DependsOn at all still produces the same flat list as before this
// nesting existed -- no regression for the common case.
func TestLoadCloudFormationNoDependsOnStaysFlat(t *testing.T) {
	tmpl := `{
		"Resources": {
			"MyInstance": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "m5.large"}},
			"MyBucket": {"Type": "AWS::S3::Bucket", "Properties": {}}
		}
	}`

	infra, err := loadCloudFormationBytes([]byte(tmpl), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2 (both top-level, no DependsOn declared)", len(infra.Resources))
	}
}
