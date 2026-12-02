package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 36 follow-up: aws_spot_fleet_request / aws_ec2_fleet (+ CFN / Pulumi
// equivalents) were unsupported types → silent $0. Now: a fleet that resolves
// to ONE instance type prices as that many Spot/on-demand instances; a
// weighted multi-type fleet becomes "ec2_fleet_unresolved" → [Not available].

func fleetByName(rs []model.Resource) map[string]model.Resource {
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

func TestTerraformSpotFleetSingleType(t *testing.T) {
	data := []byte(`{"planned_values": {"root_module": {"resources": [
		{"address": "aws_spot_fleet_request.one", "type": "aws_spot_fleet_request", "name": "one",
			"values": {"target_capacity": 5, "launch_specification": [{"instance_type": "m5.large"}, {"instance_type": "m5.large"}]}},
		{"address": "aws_spot_fleet_request.many", "type": "aws_spot_fleet_request", "name": "many",
			"values": {"target_capacity": 8, "launch_specification": [{"instance_type": "m5.large"}, {"instance_type": "c5.xlarge"}]}},
		{"address": "aws_ec2_fleet.od", "type": "aws_ec2_fleet", "name": "od",
			"values": {"target_capacity_specification": [{"total_target_capacity": 3, "default_target_capacity_type": "on-demand"}],
				"launch_template_config": [{"override": [{"instance_type": "m5.large"}]}]}}
	]}}}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := fleetByName(infra.Resources)

	if got := byName["one"]; got.Type != "ec2" || got.InstanceType != "m5.large" || !got.SpotMarket || got.Count != 5 {
		t.Errorf("one = %+v; want ec2/m5.large/spot/count5", got)
	}
	if got := byName["many"]; got.Type != "ec2_fleet_unresolved" || got.InstanceType != "" || !got.SpotMarket || got.Count != 8 {
		t.Errorf("many = %+v; want ec2_fleet_unresolved/spot/count8", got)
	}
	if got := byName["od"]; got.Type != "ec2" || got.InstanceType != "m5.large" || got.SpotMarket || got.Count != 3 {
		t.Errorf("od = %+v; want ec2/m5.large/on-demand/count3", got)
	}
}

func TestCloudFormationSpotFleetAndEC2Fleet(t *testing.T) {
	tmpl := []byte(`{"Resources": {
		"SF": {"Type": "AWS::EC2::SpotFleet", "Properties": {"SpotFleetRequestConfigData": {
			"TargetCapacity": 6,
			"LaunchTemplateConfigs": [{"Overrides": [{"InstanceType": "r5.large"}, {"InstanceType": "r5.xlarge"}]}]}}},
		"EF": {"Type": "AWS::EC2::EC2Fleet", "Properties": {
			"TargetCapacitySpecification": {"TotalTargetCapacity": 4, "DefaultTargetCapacityType": "spot"},
			"LaunchTemplateConfigs": [{"Overrides": [{"InstanceType": "m6i.large"}]}]}}
	}}`)

	infra, err := loadCloudFormationBytes(tmpl, nil)
	if err != nil {
		t.Fatalf("ParseCloudFormationTemplate: %v", err)
	}
	byName := fleetByName(infra.Resources)

	if got := byName["SF"]; got.Type != "ec2_fleet_unresolved" || got.Count != 6 || !got.SpotMarket {
		t.Errorf("SF = %+v; want ec2_fleet_unresolved/count6/spot", got)
	}
	if got := byName["EF"]; got.Type != "ec2" || got.InstanceType != "m6i.large" || got.Count != 4 || !got.SpotMarket {
		t.Errorf("EF = %+v; want ec2/m6i.large/count4/spot", got)
	}
}

func TestPulumiSpotFleetAndFleet(t *testing.T) {
	state := []byte(`{"deployment": {"resources": [
		{"urn": "urn:pulumi:x::y::aws:ec2/spotFleetRequest:SpotFleetRequest::sf", "type": "aws:ec2/spotFleetRequest:SpotFleetRequest", "custom": true,
			"inputs": {"targetCapacity": 7, "launchSpecifications": [{"instanceType": "t3.large"}, {"instanceType": "t3.large"}]}},
		{"urn": "urn:pulumi:x::y::aws:ec2/fleet:Fleet::f", "type": "aws:ec2/fleet:Fleet", "custom": true,
			"inputs": {"targetCapacitySpecification": {"totalTargetCapacity": 2, "defaultTargetCapacityType": "spot"},
				"launchTemplateConfigs": [{"overrides": [{"instanceType": "c7g.large"}, {"instanceType": "c7g.xlarge"}]}]}}
	]}}`)

	infra, err := loadPulumiBytes(state)
	if err != nil {
		t.Fatalf("ParsePulumiStack: %v", err)
	}
	byName := fleetByName(infra.Resources)

	if got := byName["sf"]; got.Type != "ec2" || got.InstanceType != "t3.large" || got.Count != 7 || !got.SpotMarket {
		t.Errorf("sf = %+v; want ec2/t3.large/count7/spot", got)
	}
	if got := byName["f"]; got.Type != "ec2_fleet_unresolved" || got.Count != 2 || !got.SpotMarket {
		t.Errorf("f = %+v; want ec2_fleet_unresolved/count2/spot", got)
	}
}
