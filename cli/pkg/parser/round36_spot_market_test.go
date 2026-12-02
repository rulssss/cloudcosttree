package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 36: Spot-market EC2 capacity was priced at the full on-demand rate.
// Spot is always <= on-demand (typically 50-70% cheaper) and its real price
// is per-AZ / time-varying (only ec2:DescribeSpotPriceHistory has it), so
// pricing it at on-demand is a large one-sided overcharge. The parsers now
// mark it SpotMarket and cost.HourlyRate leaves it unpriced — same posture
// as batch_compute_environment's SPOT type.

func spotByName(rs []model.Resource) map[string]model.Resource {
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

func TestTerraformSpotMarketDetection(t *testing.T) {
	data := []byte(`{"planned_values": {"root_module": {"resources": [
		{"address": "aws_instance.od", "type": "aws_instance", "name": "od",
			"values": {"instance_type": "m5.large"}},
		{"address": "aws_instance.spot", "type": "aws_instance", "name": "spot",
			"values": {"instance_type": "m5.large", "instance_market_options": [{"market_type": "spot"}]}},
		{"address": "aws_spot_instance_request.sir", "type": "aws_spot_instance_request", "name": "sir",
			"values": {"instance_type": "m5.large"}},
		{"address": "aws_eks_node_group.ng", "type": "aws_eks_node_group", "name": "ng",
			"values": {"instance_types": ["m5.large"], "capacity_type": "SPOT", "scaling_config": [{"desired_size": 3, "max_size": 3, "min_size": 3}]}}
	]}}}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := spotByName(infra.Resources)
	if byName["od"].SpotMarket {
		t.Errorf("od SpotMarket = true, want false (plain on-demand instance)")
	}
	for _, n := range []string{"spot", "sir", "ng"} {
		if !byName[n].SpotMarket {
			t.Errorf("%s SpotMarket = false, want true", n)
		}
	}
}

func TestCloudFormationEKSNodegroupSpotDetection(t *testing.T) {
	const cfn = `{"Resources": {
		"OnDemandNG": {"Type": "AWS::EKS::Nodegroup", "Properties": {
			"InstanceTypes": ["m5.large"], "ScalingConfig": {"DesiredSize": 2, "MaxSize": 2, "MinSize": 2}}},
		"SpotNG": {"Type": "AWS::EKS::Nodegroup", "Properties": {
			"InstanceTypes": ["m5.large"], "CapacityType": "SPOT",
			"ScalingConfig": {"DesiredSize": 2, "MaxSize": 2, "MinSize": 2}}}
	}}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := spotByName(infra.Resources)
	if byName["OnDemandNG"].SpotMarket {
		t.Errorf("OnDemandNG SpotMarket = true, want false")
	}
	if !byName["SpotNG"].SpotMarket {
		t.Errorf("SpotNG SpotMarket = false, want true (CapacityType SPOT)")
	}
}

func TestPulumiSpotMarketDetection(t *testing.T) {
	const stack = `{"deployment": {"resources": [
		{"urn": "urn:pulumi:s::p::aws:ec2/instance:Instance::spotbox", "type": "aws:ec2/instance:Instance", "custom": true,
			"inputs": {"instanceType": "m5.large", "instanceMarketOptions": {"marketType": "spot"}}},
		{"urn": "urn:pulumi:s::p::aws:ec2/spotInstanceRequest:SpotInstanceRequest::sir", "type": "aws:ec2/spotInstanceRequest:SpotInstanceRequest", "custom": true,
			"inputs": {"instanceType": "m5.large"}},
		{"urn": "urn:pulumi:s::p::aws:eks/nodeGroup:NodeGroup::ng", "type": "aws:eks/nodeGroup:NodeGroup", "custom": true,
			"inputs": {"instanceTypes": ["m5.large"], "capacityType": "SPOT", "scalingConfig": {"desiredSize": 2, "maxSize": 2, "minSize": 2}}}
	]}}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := spotByName(infra.Resources)
	for _, n := range []string{"spotbox", "sir", "ng"} {
		if !byName[n].SpotMarket {
			t.Errorf("%s SpotMarket = false, want true", n)
		}
	}
}
