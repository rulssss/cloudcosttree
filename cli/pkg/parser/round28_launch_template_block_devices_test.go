package parser

import "testing"

// TestBuildTerraformInfrastructureASGBlockDevicesFromLaunchTemplate covers
// round 28: aws_autoscaling_group's launch_template cross-reference
// (launchTemplateIndex) resolved instance_type but never the referenced
// aws_launch_template's own real block_device_mappings — round 27 fixed
// this exact gap for aws_instance, but explicitly deferred the identical
// one-level-of-indirection-further gap for ASGs/node groups. Since ASGs are
// arguably the single most common real-world EC2 pattern (asg_launch_template_test.go's
// own doc comment), and launch templates commonly declare explicit root/data
// volume sizes, this had the same "silently $0 for a near-universal
// pattern" shape. Confirms the basic case (root-shaped volume, gp3 below its
// free IOPS/throughput baseline) and a secondary dimension (a second volume
// with real billable io2 IOPS above zero), AND the part most likely to have
// a subtle bug: each spawned "ebs" child must carry the SAME Count as the
// fleet's own resolved desired_capacity (3), not the default-1 an
// unadorned Children entry would otherwise get — pkg/cost/calculator.go
// prices Children independently of their parent, so without this a
// 3-instance ASG's real per-instance storage would price as if only one
// instance had it.
func TestBuildTerraformInfrastructureASGBlockDevicesFromLaunchTemplate(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_launch_template.app_lt",
						"type": "aws_launch_template",
						"name": "app_lt",
						"values": {
							"id": "lt-0123abcd",
							"name": "app-lt",
							"instance_type": "t3.medium",
							"block_device_mappings": [
								{"device_name": "/dev/xvda", "ebs": {"volume_size": 50, "volume_type": "gp3", "iops": 2000, "throughput": 100}},
								{"device_name": "/dev/sdf", "ebs": {"volume_size": 20, "volume_type": "io2", "iops": 400}}
							]
						}
					},
					{
						"address": "aws_autoscaling_group.app",
						"type": "aws_autoscaling_group",
						"name": "app",
						"values": {
							"launch_template": {"id": "lt-0123abcd"},
							"desired_capacity": 3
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

	var asg *struct {
		typ      string
		count    int
		children int
	}
	for _, r := range infra.Resources {
		if r.Name != "app" {
			continue
		}
		asg = &struct {
			typ      string
			count    int
			children int
		}{r.Type, r.Count, len(r.Children)}
		if r.Type != "ec2" || r.Count != 3 {
			t.Fatalf("app = %+v, want Type=ec2 Count=3", r)
		}
		if len(r.Children) != 2 {
			t.Fatalf("app children = %d, want 2", len(r.Children))
		}
		root, data := r.Children[0], r.Children[1]
		// Declared 2000/100: inside gp3's free baseline, so nothing extra is
		// billed when pricing (pkg/cost/storage_baseline.go).
		if root.Type != "ebs" || root.SizeGB != 50 || root.VolumeType != "gp3" || root.IOPS != 2000 || root.Throughput != 100 {
			t.Errorf("children[0] = %+v, want ebs SizeGB=50 VolumeType=gp3 IOPS=2000 Throughput=100", root)
		}
		// io2 has no free IOPS baseline -- secondary dimension, 400 fully
		// billable.
		if data.Type != "ebs" || data.SizeGB != 20 || data.VolumeType != "io2" || data.IOPS != 400 {
			t.Errorf("children[1] = %+v, want ebs SizeGB=20 VolumeType=io2 IOPS=400", data)
		}
		// The count-threading check: every child must carry the fleet's own
		// resolved Count (3), not the default-1 a bare Children entry gets.
		if root.Count != 3 || data.Count != 3 {
			t.Errorf("children Count = %d/%d, want 3/3 (must mirror the ASG's own desired_capacity)", root.Count, data.Count)
		}
		if root.DesiredZero || data.DesiredZero || root.AutoScalingMax != 0 || data.AutoScalingMax != 0 {
			t.Errorf("children DesiredZero/AutoScalingMax should be zero-value when Count itself is set")
		}
	}
	if asg == nil {
		t.Fatal("app resource not found")
	}
}

// TestBuildTerraformInfrastructureASGBlockDevicesFromLaunchConfiguration
// covers the legacy aws_launch_configuration path -- a real, distinct
// schema shape from aws_launch_template's flat block_device_mappings list
// (root_block_device is its own singular block, ebs_block_device a
// separate list, the same split aws_instance itself uses), folded uniformly
// into one flat child list here for consistency with the launch_template
// case (see ebsChildrenFromBlockDevices' doc comment for why). Also covers
// the AutoScalingMax/AutoScalingMin fallback path (no desired_capacity
// declared) threading through to the children the same way Count does
// above.
func TestBuildTerraformInfrastructureASGBlockDevicesFromLaunchConfiguration(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_launch_configuration.app_lc",
						"type": "aws_launch_configuration",
						"name": "app_lc",
						"values": {
							"name": "app-lc",
							"instance_type": "t3.small",
							"root_block_device": [{"volume_size": 80, "volume_type": "gp3"}],
							"ebs_block_device": [
								{"device_name": "/dev/sdb", "volume_size": 10, "volume_type": "gp2"}
							]
						}
					},
					{
						"address": "aws_autoscaling_group.app",
						"type": "aws_autoscaling_group",
						"name": "app",
						"values": {
							"launch_configuration": "app-lc",
							"max_size": 5,
							"min_size": 2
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

	for _, r := range infra.Resources {
		if r.Name != "app" {
			continue
		}
		if r.Type != "ec2" || r.Count != 0 || r.AutoScalingMax != 5 || r.AutoScalingMin != 2 {
			t.Fatalf("app = %+v, want Type=ec2 Count=0 AutoScalingMax=5 AutoScalingMin=2", r)
		}
		if len(r.Children) != 2 {
			t.Fatalf("app children = %d, want 2 (root_block_device + ebs_block_device, folded uniformly)", len(r.Children))
		}
		for i, c := range r.Children {
			if c.Type != "ebs" {
				t.Errorf("children[%d].Type = %q, want ebs", i, c.Type)
			}
			if c.Count != 0 || c.AutoScalingMax != 5 || c.AutoScalingMin != 2 {
				t.Errorf("children[%d] Count/AutoScalingMax/AutoScalingMin = %d/%d/%d, want 0/5/2 (must mirror the ASG's own max_size/min_size fallback)", i, c.Count, c.AutoScalingMax, c.AutoScalingMin)
			}
		}
		if r.Children[0].SizeGB != 80 || r.Children[0].VolumeType != "gp3" {
			t.Errorf("children[0] = %+v, want root_block_device SizeGB=80 VolumeType=gp3", r.Children[0])
		}
		if r.Children[1].SizeGB != 10 || r.Children[1].VolumeType != "gp2" {
			t.Errorf("children[1] = %+v, want ebs_block_device SizeGB=10 VolumeType=gp2", r.Children[1])
		}
	}
}

// TestBuildTerraformInfrastructureEKSNodeGroupBlockDevicesFromLaunchTemplate
// covers aws_eks_node_group's identical launch_template indirection,
// including the real, supported AWS combination where a node group declares
// instance_types directly AND still references a launch_template purely for
// its block_device_mappings (the node group's instance_types simply
// overrides the launch template's own InstanceType in that case) -- the
// lookup must not skip the block device resolution just because
// instanceType already resolved from instance_types.
func TestBuildTerraformInfrastructureEKSNodeGroupBlockDevicesFromLaunchTemplate(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_launch_template.gpu",
						"type": "aws_launch_template",
						"name": "gpu",
						"values": {
							"name": "gpu-lt",
							"instance_type": "g5.xlarge",
							"block_device_mappings": [
								{"device_name": "/dev/xvda", "ebs": {"volume_size": 100, "volume_type": "gp3"}}
							]
						}
					},
					{
						"address": "aws_eks_node_group.via_lt",
						"type": "aws_eks_node_group",
						"name": "via_lt",
						"values": {
							"launch_template": {"name": "gpu-lt"},
							"scaling_config": {"desired_size": 2}
						}
					},
					{
						"address": "aws_eks_node_group.overridden_type",
						"type": "aws_eks_node_group",
						"name": "overridden_type",
						"values": {
							"instance_types": ["m5.large"],
							"launch_template": {"name": "gpu-lt"},
							"scaling_config": {"desired_size": 4}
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

	byName := map[string]struct {
		instanceType string
		count        int
		children     int
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			instanceType string
			count        int
			children     int
		}{r.InstanceType, r.Count, len(r.Children)}
	}

	viaLT := byName["via_lt"]
	if viaLT.instanceType != "g5.xlarge" || viaLT.count != 2 || viaLT.children != 1 {
		t.Errorf("via_lt = %+v, want InstanceType=g5.xlarge Count=2 children=1", viaLT)
	}

	// instance_types overrides the launch template's own InstanceType, but
	// the launch template's block_device_mappings must still be resolved
	// and its child's Count must still mirror this node group's own
	// desired_size (4), not via_lt's (2).
	overridden := byName["overridden_type"]
	if overridden.instanceType != "m5.large" || overridden.count != 4 || overridden.children != 1 {
		t.Errorf("overridden_type = %+v, want InstanceType=m5.large Count=4 children=1 (block devices resolved even though instance_types was already set)", overridden)
	}
}

// TestBuildTerraformInfrastructureASGUnresolvedHasNoBlockDeviceChildren is
// the pre-fix-shaped regression: an ASG whose launch_template reference
// can't be resolved at all (e.g. mixed_instances_policy, or simply no
// matching aws_launch_template in the plan) must stay exactly as unpriced
// as before this round -- no children spawned, since spawning real-looking
// "ebs" storage costs under a resource whose own compute cost is honestly
// unpriced would be a confidently-wrong number, not an honest gap.
func TestBuildTerraformInfrastructureASGUnresolvedHasNoBlockDeviceChildren(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_autoscaling_group.orphan",
						"type": "aws_autoscaling_group",
						"name": "orphan",
						"values": {
							"launch_template": {"id": "lt-doesnotexist"},
							"desired_capacity": 3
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
	if r.Type != "autoscaling_group_unresolved" {
		t.Errorf("Type = %q, want autoscaling_group_unresolved", r.Type)
	}
	if len(r.Children) != 0 {
		t.Errorf("children = %d, want 0 (no real launch template resolved)", len(r.Children))
	}
}

// TestLoadCloudFormationASGAndNodeGroupBlockDevices covers the same round
// 28 fix for CloudFormation's AWS::AutoScaling::AutoScalingGroup and
// AWS::EKS::Nodegroup -- both cross-reference AWS::EC2::LaunchTemplate by
// logical-ID Ref (cfnCrossRefIndex), whose LaunchTemplateData.
// BlockDeviceMappings real schema (confirmed against schema.cloudformation.
// us-east-1.amazonaws.com/aws-ec2-launchtemplate.json) DOES expose a real
// Throughput field on its Ebs sub-object -- unlike AWS::EC2::Instance's
// otherwise-identical-looking BlockDeviceMappings (round 27, confirmed
// absent there), a real schema difference this test also exercises.
func TestLoadCloudFormationASGAndNodeGroupBlockDevices(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "AppLT": {"Type": "AWS::EC2::LaunchTemplate", "Properties": {"LaunchTemplateData": {
      "InstanceType": "t3.medium",
      "BlockDeviceMappings": [
        {"DeviceName": "/dev/xvda", "Ebs": {"VolumeSize": 60, "VolumeType": "gp3", "Throughput": 200}}
      ]
    }}},
    "AppASG": {"Type": "AWS::AutoScaling::AutoScalingGroup", "Properties": {
      "LaunchTemplate": {"LaunchTemplateId": {"Ref": "AppLT"}, "Version": "1"},
      "MinSize": 1, "MaxSize": 5, "DesiredCapacity": 3
    }},
    "AppNodegroup": {"Type": "AWS::EKS::Nodegroup", "Properties": {
      "NodeRole": "arn:aws:iam::1:role/x",
      "LaunchTemplate": {"Id": {"Ref": "AppLT"}},
      "ScalingConfig": {"DesiredSize": 2, "MinSize": 1, "MaxSize": 4}
    }}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]struct {
		count    int
		children []struct {
			sizeGB     int
			volumeType string
			throughput float64
			count      int
		}
	}{}
	for _, r := range infra.Resources {
		entry := struct {
			count    int
			children []struct {
				sizeGB     int
				volumeType string
				throughput float64
				count      int
			}
		}{count: r.Count}
		for _, c := range r.Children {
			entry.children = append(entry.children, struct {
				sizeGB     int
				volumeType string
				throughput float64
				count      int
			}{c.SizeGB, c.VolumeType, c.Throughput, c.Count})
		}
		byName[r.Name] = entry
	}

	asg := byName["AppASG"]
	if asg.count != 3 || len(asg.children) != 1 {
		t.Fatalf("AppASG = %+v, want Count=3 children=1", asg)
	}
	// Confirms Throughput really is read here (unlike AWS::EC2::Instance);
	// the declared 200 MiB/s is kept, the free 125 is subtracted when pricing.
	if c := asg.children[0]; c.sizeGB != 60 || c.volumeType != "gp3" || c.throughput != 200 || c.count != 3 {
		t.Errorf("AppASG child = %+v, want SizeGB=60 VolumeType=gp3 Throughput=200 Count=3", c)
	}

	ng := byName["AppNodegroup"]
	if ng.count != 2 || len(ng.children) != 1 {
		t.Fatalf("AppNodegroup = %+v, want Count=2 children=1", ng)
	}
	if c := ng.children[0]; c.sizeGB != 60 || c.count != 2 {
		t.Errorf("AppNodegroup child = %+v, want SizeGB=60 Count=2 (mirrors node group's own DesiredSize, not the ASG's)", c)
	}
}

// TestLoadCloudFormationASGLaunchConfigurationBlockDevices covers the
// legacy AWS::AutoScaling::LaunchConfiguration path -- a distinct code path
// from AWS::EC2::LaunchTemplate above (cfnBlockDeviceSpecs is called
// against a different Properties root: LaunchConfiguration's own top-level
// Properties rather than LaunchTemplate's nested LaunchTemplateData), so it
// needs its own coverage rather than relying on the LaunchTemplate test to
// prove the wiring. AWS::AutoScaling::LaunchConfiguration's own real
// registry schema (schema.cloudformation.us-east-1.amazonaws.com/
// aws-autoscaling-launchconfiguration.json) also confirms a real Throughput
// field on its Ebs sub-object, same as LaunchTemplateData's.
func TestLoadCloudFormationASGLaunchConfigurationBlockDevices(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "AppLC": {"Type": "AWS::AutoScaling::LaunchConfiguration", "Properties": {
      "InstanceType": "t3.small",
      "BlockDeviceMappings": [
        {"DeviceName": "/dev/xvda", "Ebs": {"VolumeSize": 30, "VolumeType": "gp3", "Throughput": 180}}
      ]
    }},
    "AppASG": {"Type": "AWS::AutoScaling::AutoScalingGroup", "Properties": {
      "LaunchConfigurationName": {"Ref": "AppLC"},
      "MinSize": 1, "MaxSize": 3, "DesiredCapacity": 2
    }}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	for _, r := range infra.Resources {
		if r.Name != "AppASG" {
			continue
		}
		if r.Type != "ec2" || r.Count != 2 {
			t.Fatalf("AppASG = %+v, want Type=ec2 Count=2", r)
		}
		if len(r.Children) != 1 {
			t.Fatalf("AppASG children = %d, want 1", len(r.Children))
		}
		c := r.Children[0]
		// Declared 180 MiB/s (the free 125 is subtracted when pricing).
		if c.SizeGB != 30 || c.VolumeType != "gp3" || c.Throughput != 180 || c.Count != 2 {
			t.Errorf("AppASG child = %+v, want SizeGB=30 VolumeType=gp3 Throughput=180 Count=2", c)
		}
		return
	}
	t.Fatal("AppASG resource not found")
}

// TestLoadPulumiASGAndNodeGroupBlockDevices covers the same round 28 fix
// for Pulumi's aws:autoscaling/group:Group and aws:eks/nodeGroup:NodeGroup,
// whose blockDeviceMappings/rootBlockDevice+ebsBlockDevices fields mirror
// Terraform's identical camelCase-translated field names (confirmed against
// the real pulumi-aws registry docs).
func TestLoadPulumiASGAndNodeGroupBlockDevices(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/launchTemplate:LaunchTemplate::app_lt", "type": "aws:ec2/launchTemplate:LaunchTemplate", "custom": true, "inputs": {
        "instanceType": "t3.medium",
        "blockDeviceMappings": [
          {"deviceName": "/dev/xvda", "ebs": {"volumeSize": 40, "volumeType": "gp3", "iops": 3500}}
        ]
      }, "outputs": {"id": "lt-abc123", "name": "app-lt"}},
      {"urn": "urn:pulumi:stack::proj::aws:autoscaling/group:Group::app", "type": "aws:autoscaling/group:Group", "custom": true, "inputs": {
        "launchTemplate": {"id": "lt-abc123"},
        "desiredCapacity": 3
      }},
      {"urn": "urn:pulumi:stack::proj::aws:eks/nodeGroup:NodeGroup::workers", "type": "aws:eks/nodeGroup:NodeGroup", "custom": true, "inputs": {
        "launchTemplate": {"name": "app-lt"},
        "scalingConfig": {"desiredSize": 5}
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]struct {
		count    int
		children int
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			count    int
			children int
		}{r.Count, len(r.Children)}
	}

	if got := byName["app"]; got.count != 3 || got.children != 1 {
		t.Errorf("app = %+v, want Count=3 children=1 (resolved by launchTemplate.id)", got)
	}
	if got := byName["workers"]; got.count != 5 || got.children != 1 {
		t.Errorf("workers = %+v, want Count=5 children=1 (resolved by launchTemplate.name)", got)
	}

	for _, r := range infra.Resources {
		if r.Name != "app" {
			continue
		}
		// Declared 3500 IOPS (the free 3000 is subtracted when pricing).
		if c := r.Children[0]; c.SizeGB != 40 || c.VolumeType != "gp3" || c.IOPS != 3500 || c.Count != 3 {
			t.Errorf("app child = %+v, want SizeGB=40 VolumeType=gp3 IOPS=3500 Count=3", c)
		}
	}
}
