package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// A service whose capacity provider strategy names FARGATE_SPOT is marked,
// in every format, so pkg/cost can disclose the on-demand rate; FARGATE
// alone, a launch type, the EC2 launch type and no strategy are not.
func TestECSServiceFargateSpotMarked(t *testing.T) {
	want := map[string]bool{"spot": true, "mixed": true, "fg": false, "lt": false, "ec2": false}
	check := func(format string, infra model.Infrastructure) {
		t.Helper()
		seen := map[string]bool{}
		for _, r := range flattenModelResources(infra.Resources) {
			if r.Type != "ecs_service" {
				continue
			}
			seen[r.Name] = true
			if w, ok := want[r.Name]; ok && r.ECSFargateSpot != w {
				t.Errorf("%s: %s ECSFargateSpot = %v, want %v", format, r.Name, r.ECSFargateSpot, w)
			}
		}
		for name := range want {
			if !seen[name] {
				t.Errorf("%s: no ecs_service %s", format, name)
			}
		}
	}

	tf, err := buildTerraformInfrastructure([]byte(`{"planned_values": {"root_module": {"resources": [
		{"address": "aws_ecs_service.spot", "type": "aws_ecs_service", "name": "spot",
		 "values": {"task_definition": "app:3", "desired_count": 1, "capacity_provider_strategy": [{"capacity_provider": "FARGATE_SPOT", "weight": 1}]}},
		{"address": "aws_ecs_service.mixed", "type": "aws_ecs_service", "name": "mixed",
		 "values": {"task_definition": "app:3", "desired_count": 1, "capacity_provider_strategy": [{"capacity_provider": "FARGATE", "base": 1, "weight": 1}, {"capacity_provider": "fargate_spot", "weight": 3}]}},
		{"address": "aws_ecs_service.fg", "type": "aws_ecs_service", "name": "fg",
		 "values": {"task_definition": "app:3", "desired_count": 1, "capacity_provider_strategy": [{"capacity_provider": "FARGATE", "weight": 1}]}},
		{"address": "aws_ecs_service.lt", "type": "aws_ecs_service", "name": "lt",
		 "values": {"task_definition": "app:3", "desired_count": 1, "launch_type": "FARGATE"}},
		{"address": "aws_ecs_service.ec2", "type": "aws_ecs_service", "name": "ec2",
		 "values": {"task_definition": "app:3", "desired_count": 1, "launch_type": "EC2"}}
	]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	check("terraform", tf)

	cfn, err := loadCloudFormationBytes([]byte(`{"Resources": {
		"spot":  {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 1, "TaskDefinition": "app:3", "CapacityProviderStrategy": [{"CapacityProvider": "FARGATE_SPOT", "Weight": 1}]}},
		"mixed": {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 1, "TaskDefinition": "app:3", "CapacityProviderStrategy": [{"CapacityProvider": "FARGATE", "Base": 1, "Weight": 1}, {"CapacityProvider": "FARGATE_SPOT", "Weight": 3}]}},
		"fg":    {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 1, "TaskDefinition": "app:3", "CapacityProviderStrategy": [{"CapacityProvider": "FARGATE", "Weight": 1}]}},
		"lt":    {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 1, "TaskDefinition": "app:3", "LaunchType": "FARGATE"}},
		"ec2":   {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 1, "TaskDefinition": "app:3", "LaunchType": "EC2"}}
	}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	check("cloudformation", cfn)

	pulumi, err := loadPulumiBytes([]byte(`{"deployment": {"resources": [
		{"urn": "urn:pulumi:s::p::aws:ecs/service:Service::spot", "type": "aws:ecs/service:Service", "custom": true,
		 "inputs": {"desiredCount": 1, "taskDefinition": "app", "capacityProviderStrategies": [{"capacityProvider": "FARGATE_SPOT", "weight": 1}]}},
		{"urn": "urn:pulumi:s::p::aws:ecs/service:Service::mixed", "type": "aws:ecs/service:Service", "custom": true,
		 "inputs": {"desiredCount": 1, "taskDefinition": "app", "capacityProviderStrategies": [{"capacityProvider": "FARGATE", "base": 1, "weight": 1}, {"capacityProvider": "FARGATE_SPOT", "weight": 3}]}},
		{"urn": "urn:pulumi:s::p::aws:ecs/service:Service::fg", "type": "aws:ecs/service:Service", "custom": true,
		 "inputs": {"desiredCount": 1, "taskDefinition": "app", "capacityProviderStrategies": [{"capacityProvider": "FARGATE", "weight": 1}]}},
		{"urn": "urn:pulumi:s::p::aws:ecs/service:Service::lt", "type": "aws:ecs/service:Service", "custom": true,
		 "inputs": {"desiredCount": 1, "taskDefinition": "app", "launchType": "FARGATE"}},
		{"urn": "urn:pulumi:s::p::aws:ecs/service:Service::ec2", "type": "aws:ecs/service:Service", "custom": true,
		 "inputs": {"desiredCount": 1, "taskDefinition": "app", "launchType": "EC2"}}
	]}}`))
	if err != nil {
		t.Fatal(err)
	}
	check("pulumi", pulumi)
}
