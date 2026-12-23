package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// A task definition that allows both EC2 and FARGATE doesn't say where it
// runs; the service does. testdata/ecsmixed is a real first plan
// (Terraform 1.15.6) with five such task definitions (1024 cpu / 2048 MiB),
// each run by a service declaring a different placement.

func TestECSMixedCompatibilityTaskDefinitionFirstPlan(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "ecsmixed", "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		service string
		want    ecsSize
		ec2     bool
	}{
		{"aws_ecs_service.fargate", sizeAPI, false},   // launch_type = "FARGATE"
		{"aws_ecs_service.spot", sizeAPI, false},      // strategy: FARGATE + FARGATE_SPOT only
		{"aws_ecs_service.ec2", unresolved, true},     // launch_type = "EC2": no Fargate charge
		{"aws_ecs_service.none", unresolved, false},   // cluster default: not known
		{"aws_ecs_service.custom", unresolved, false}, // FARGATE + an EC2 capacity provider
	}
	for _, c := range cases {
		if got := ecsSizeAt(t, infra, c.service); got != c.want {
			t.Errorf("%s size = %v, want %v", c.service, got, c.want)
		}
		r, _ := findResourceByAddress(infra.Resources, c.service)
		if r.ECSEC2LaunchType != c.ec2 {
			t.Errorf("%s ECSEC2LaunchType = %v, want %v", c.service, r.ECSEC2LaunchType, c.ec2)
		}
	}
	for _, td := range []string{"fargate", "spot", "ec2", "none", "custom"} {
		if got := ecsTypeAt(t, infra, "aws_ecs_task_definition."+td); got != "ecs_task_definition_referenced" {
			t.Errorf("task definition %s type = %s, want ecs_task_definition_referenced", td, got)
		}
	}
}

// The same decision when the service's task_definition is a known value
// (a re-plan, a state file), and in CloudFormation and Pulumi.
func TestECSMixedCompatibilityTaskDefinitionByValue(t *testing.T) {
	service := func(infra model.Infrastructure, name string) model.Resource {
		t.Helper()
		for _, r := range flattenModelResources(infra.Resources) {
			if r.Type == "ecs_service" && r.Name == name {
				return r
			}
		}
		t.Fatalf("no ecs_service %s", name)
		return model.Resource{}
	}
	check := func(format string, infra model.Infrastructure) {
		t.Helper()
		if r := service(infra, "fg"); r.PodVCPU != 1 || r.PodMemoryGB != 2 {
			t.Errorf("%s: Fargate service size = %v/%v, want 1/2", format, r.PodVCPU, r.PodMemoryGB)
		}
		if r := service(infra, "cps"); r.PodVCPU != 1 || r.PodMemoryGB != 2 {
			t.Errorf("%s: FARGATE-strategy service size = %v/%v, want 1/2", format, r.PodVCPU, r.PodMemoryGB)
		}
		if r := service(infra, "def"); r.PodVCPU != 0 || r.PodMemoryGB != 0 {
			t.Errorf("%s: default-capacity service size = %v/%v, want unresolved", format, r.PodVCPU, r.PodMemoryGB)
		}
	}

	tf, err := buildTerraformInfrastructure([]byte(`{"planned_values": {"root_module": {"resources": [
		{"address": "aws_ecs_task_definition.app", "type": "aws_ecs_task_definition", "name": "app",
		 "values": {"family": "app", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["EC2", "FARGATE"]}},
		{"address": "aws_ecs_service.fg", "type": "aws_ecs_service", "name": "fg",
		 "values": {"task_definition": "app:3", "desired_count": 1, "launch_type": "FARGATE"}},
		{"address": "aws_ecs_service.cps", "type": "aws_ecs_service", "name": "cps",
		 "values": {"task_definition": "app:3", "desired_count": 1, "capacity_provider_strategy": [{"capacity_provider": "FARGATE_SPOT", "weight": 1}]}},
		{"address": "aws_ecs_service.def", "type": "aws_ecs_service", "name": "def",
		 "values": {"task_definition": "app:3", "desired_count": 1}}
	]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	check("terraform", tf)

	cfn, err := loadCloudFormationBytes([]byte(`{"Resources": {
		"app": {"Type": "AWS::ECS::TaskDefinition", "Properties": {"RequiresCompatibilities": ["EC2", "FARGATE"], "Cpu": "1024", "Memory": "2048"}},
		"fg":  {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 1, "LaunchType": "FARGATE", "TaskDefinition": {"Ref": "app"}}},
		"cps": {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 1, "TaskDefinition": {"Ref": "app"},
		        "CapacityProviderStrategy": [{"CapacityProvider": "FARGATE", "Weight": 1}]}},
		"def": {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 1, "TaskDefinition": {"Ref": "app"}}}
	}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	check("cloudformation", cfn)

	pulumi, err := loadPulumiBytes([]byte(`{"deployment": {"resources": [
		{"urn": "urn:pulumi:s::p::aws:ecs/taskDefinition:TaskDefinition::app", "type": "aws:ecs/taskDefinition:TaskDefinition", "custom": true,
		 "inputs": {"family": "app", "requiresCompatibilities": ["EC2", "FARGATE"], "cpu": "1024", "memory": "2048"}},
		{"urn": "urn:pulumi:s::p::aws:ecs/service:Service::fg", "type": "aws:ecs/service:Service", "custom": true,
		 "inputs": {"desiredCount": 1, "launchType": "FARGATE", "taskDefinition": "app"}},
		{"urn": "urn:pulumi:s::p::aws:ecs/service:Service::cps", "type": "aws:ecs/service:Service", "custom": true,
		 "inputs": {"desiredCount": 1, "taskDefinition": "app", "capacityProviderStrategies": [{"capacityProvider": "FARGATE", "weight": 1}]}},
		{"urn": "urn:pulumi:s::p::aws:ecs/service:Service::def", "type": "aws:ecs/service:Service", "custom": true,
		 "inputs": {"desiredCount": 1, "taskDefinition": "app"}}
	]}}`))
	if err != nil {
		t.Fatal(err)
	}
	check("pulumi", pulumi)
}

func flattenModelResources(rs []model.Resource) []model.Resource {
	var out []model.Resource
	for _, r := range rs {
		out = append(out, r)
		out = append(out, flattenModelResources(r.Children)...)
	}
	return out
}
