package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesASGLaunchTemplateOnFreshPlan
// covers a real "silently prices $0" bug: an aws_autoscaling_group wired to
// its aws_launch_template via `launch_template { id = aws_launch_template.x.id }`
// — Terraform's standard, idiomatic way to declare the two together — used
// to always stay unpriced on a brand-new (never applied) `terraform plan`,
// because the launch template's real "id" is genuinely "known after apply"
// and so is absent from planned_values; buildLaunchTemplateIndex's byID map
// only ever resolves against a real .tfstate / already-applied infra. This
// is arguably the single most common real-world EC2 Terraform pattern
// (production fleets almost always use an ASG, not a bare aws_instance), so
// this gap meant a large share of a first-time user's real compute cost
// could silently disappear from the very first preview they ever run.
// Confirmed against a real `terraform show -json` shape in this session.
func TestBuildTerraformInfrastructureResolvesASGLaunchTemplateOnFreshPlan(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_launch_template.app", "type": "aws_launch_template", "name": "app",
				"values": {"instance_type": "t3.medium", "image_id": "ami-0c101f26f147fa7fd"}},
			{"address": "aws_autoscaling_group.app", "type": "aws_autoscaling_group", "name": "app",
				"values": {"desired_capacity": 2, "max_size": 4, "min_size": 2}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_launch_template.app", "type": "aws_launch_template", "expressions": {
				"instance_type": {"constant_value": "t3.medium"},
				"image_id": {"constant_value": "ami-0c101f26f147fa7fd"}
			}},
			{"address": "aws_autoscaling_group.app", "type": "aws_autoscaling_group", "expressions": {
				"desired_capacity": {"constant_value": 2},
				"max_size": {"constant_value": 4},
				"min_size": {"constant_value": 2},
				"launch_template": [
					{
						"id": {"references": ["aws_launch_template.app.id", "aws_launch_template.app"]},
						"version": {"constant_value": "$Latest"}
					}
				]
			}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]struct {
		typ, instanceType string
		count             int
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			typ, instanceType string
			count             int
		}{r.Type, r.InstanceType, r.Count}
	}

	app := byName["app"]
	if app.typ != "ec2" {
		t.Fatalf("app Type = %q, want %q (resolved via the plan's static reference graph instead of staying autoscaling_group_unresolved/free)", app.typ, "ec2")
	}
	if app.instanceType != "t3.medium" {
		t.Errorf("app InstanceType = %q, want %q", app.instanceType, "t3.medium")
	}
	if app.count != 2 {
		t.Errorf("app Count = %d, want 2 (desired_capacity, unaffected by this fix)", app.count)
	}
}

// TestBuildTerraformInfrastructureASGWithNoLaunchTemplateReferenceStaysUnresolved
// confirms an ASG with no resolvable launch_template/launch_configuration at
// all (e.g. mixed_instances_policy, or a config with no "configuration"
// section) still degrades to the pre-existing, honest
// autoscaling_group_unresolved/(free) fallback rather than guessing.
func TestBuildTerraformInfrastructureASGWithNoLaunchTemplateReferenceStaysUnresolved(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_autoscaling_group.app", "type": "aws_autoscaling_group", "name": "app",
				"values": {"desired_capacity": 2, "max_size": 4, "min_size": 2}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 || infra.Resources[0].Type != "autoscaling_group_unresolved" {
		t.Fatalf("resources = %+v, want one autoscaling_group_unresolved node", infra.Resources)
	}
}

// TestBuildTerraformInfrastructureFreshPlanASGGetsLaunchTemplateEBS covers
// the disk half of the fresh-plan case above: the config-reference fallback
// resolved the launch template's instance type but not its
// block_device_mappings, so a first-time preview priced the instances and
// silently dropped their EBS volumes. Also pins AutoScaled on a group
// declared with desired_capacity (which sets Count, not AutoScalingMin/Max).
func TestBuildTerraformInfrastructureFreshPlanASGGetsLaunchTemplateEBS(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_launch_template.web", "type": "aws_launch_template", "name": "web",
				"values": {"instance_type": "m5.large", "image_id": "ami-0c101f26f147fa7fd",
					"block_device_mappings": [{"device_name": "/dev/xvda", "ebs": [{"volume_size": 50, "volume_type": "gp3"}]}]}},
			{"address": "aws_autoscaling_group.web", "type": "aws_autoscaling_group", "name": "web",
				"values": {"desired_capacity": 2, "max_size": 6, "min_size": 2}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_launch_template.web", "type": "aws_launch_template", "expressions": {
				"instance_type": {"constant_value": "m5.large"}
			}},
			{"address": "aws_autoscaling_group.web", "type": "aws_autoscaling_group", "expressions": {
				"desired_capacity": {"constant_value": 2},
				"launch_template": [
					{"id": {"references": ["aws_launch_template.web.id", "aws_launch_template.web"]}}
				]
			}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	for _, r := range infra.Resources {
		if r.Name != "web" || r.Type == "launch_template" {
			continue
		}
		if r.Type != "ec2" || r.InstanceType != "m5.large" || r.Count != 2 {
			t.Fatalf("web = %+v, want ec2 m5.large Count=2", r)
		}
		if !r.AutoScaled {
			t.Error("an aws_autoscaling_group must be marked AutoScaled even when desired_capacity is set")
		}
		if len(r.Children) != 1 {
			t.Fatalf("web children = %d, want the launch template's 1 EBS volume", len(r.Children))
		}
		ebs := r.Children[0]
		if ebs.Type != "ebs" || ebs.SizeGB != 50 || ebs.VolumeType != "gp3" || ebs.Count != 2 {
			t.Errorf("child = %+v, want ebs SizeGB=50 VolumeType=gp3 Count=2 (one volume per instance)", ebs)
		}
		return
	}
	t.Fatal("web ASG not found")
}
