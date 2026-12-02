package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestBuildTerraformInfrastructureResolvesECSFargateTaskCPUMemory covers
// aws_ecs_task_definition's real cpu/memory attributes, previously never
// read at all -- every Fargate task definition, regardless of real
// declared size, priced at the same flat 0.25vCPU/0.5GB baseline.
func TestBuildTerraformInfrastructureResolvesECSFargateTaskCPUMemory(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_ecs_task_definition.big",
						"type": "aws_ecs_task_definition",
						"name": "big",
						"values": {"family": "big", "cpu": "4096", "memory": "8192", "requires_compatibilities": ["FARGATE"]}
					},
					{
						"address": "aws_ecs_task_definition.mixed",
						"type": "aws_ecs_task_definition",
						"name": "mixed",
						"values": {"family": "mixed", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["EC2", "FARGATE"]}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]struct{ vcpu, memGB float64 }{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct{ vcpu, memGB float64 }{r.PodVCPU, r.PodMemoryGB}
	}
	if byName["big"].vcpu != 4 || byName["big"].memGB != 8 {
		t.Errorf("big PodVCPU/PodMemoryGB = %v, want 4/8", byName["big"])
	}
	if byName["mixed"].vcpu != 0 || byName["mixed"].memGB != 0 {
		t.Errorf("mixed (EC2+FARGATE compat) PodVCPU/PodMemoryGB = %v, want 0/0 (ambiguous launch target, not guessed)", byName["mixed"])
	}
}

// TestBuildTerraformInfrastructureResolvesECSServiceRealCPUMemoryAndCount
// covers aws_ecs_service's real desired_count (never read at all) and its
// task_definition cross-reference into the real Fargate task size.
func TestBuildTerraformInfrastructureResolvesECSServiceRealCPUMemoryAndCount(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_ecs_task_definition.app",
						"type": "aws_ecs_task_definition",
						"name": "app",
						"values": {"family": "app", "cpu": "2048", "memory": "4096", "requires_compatibilities": ["FARGATE"]}
					},
					{
						"address": "aws_ecs_service.app",
						"type": "aws_ecs_service",
						"name": "app",
						"values": {"task_definition": "app:3", "desired_count": 5, "launch_type": "FARGATE"}
					},
					{
						"address": "aws_ecs_service.ec2svc",
						"type": "aws_ecs_service",
						"name": "ec2svc",
						"values": {"task_definition": "app:3", "desired_count": 2, "launch_type": "EC2"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]ecsServiceSummary{}
	for _, r := range infra.Resources {
		byName[r.Name] = ecsServiceSummary{r.PodVCPU, r.PodMemoryGB, r.Count}
	}
	app := byName["app"]
	if app.vcpu != 2 || app.memGB != 4 || app.count != 5 {
		t.Errorf("app = %+v, want vcpu=2 memGB=4 count=5", app)
	}
	ec2svc := byName["ec2svc"]
	if ec2svc.vcpu != 0 || ec2svc.memGB != 0 {
		t.Errorf("ec2svc (launch_type=EC2) PodVCPU/PodMemoryGB = %v/%v, want 0/0 (EC2 launch type, not Fargate)", ec2svc.vcpu, ec2svc.memGB)
	}
	if ec2svc.count != 2 {
		t.Errorf("ec2svc Count = %d, want 2 (desired_count still read regardless of launch type)", ec2svc.count)
	}
}

type ecsServiceSummary struct {
	vcpu, memGB float64
	count       int
}

func TestBuildTerraformInfrastructureCapturesECSServiceCloudWatchDimensions(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_ecs_task_definition.app",
						"type": "aws_ecs_task_definition",
						"name": "app",
						"values": {"family": "app", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}
					},
					{
						"address": "aws_ecs_service.app",
						"type": "aws_ecs_service",
						"name": "app",
						"values": {
							"name": "web-svc",
							"cluster": "arn:aws:ecs:us-east-1:123456789012:cluster/prod-cluster",
							"task_definition": "app:3", "desired_count": 2, "launch_type": "FARGATE"
						}
					},
					{
						"address": "aws_ecs_service.bare",
						"type": "aws_ecs_service",
						"name": "bare",
						"values": {"task_definition": "app:3", "desired_count": 1}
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

	app := byName["app"]
	if app.ECSServiceName != "web-svc" {
		t.Errorf("ECSServiceName = %q, want %q (the declared name attribute)", app.ECSServiceName, "web-svc")
	}
	if app.ECSClusterName != "prod-cluster" {
		t.Errorf("ECSClusterName = %q, want %q (short name from the ARN)", app.ECSClusterName, "prod-cluster")
	}

	bare := byName["bare"]
	if bare.ECSServiceName != "bare" {
		t.Errorf("ECSServiceName = %q, want the block label fallback %q", bare.ECSServiceName, "bare")
	}
	if bare.ECSClusterName != "default" {
		t.Errorf("ECSClusterName = %q, want %q (ECS's implicit cluster when unset)", bare.ECSClusterName, "default")
	}
}

// TestBuildTerraformInfrastructureDoesNotDoubleCountReferencedTaskDefinition
// covers a real double-billing bug: aws_ecs_task_definition + the
// aws_ecs_service that runs it (Terraform's standard, idiomatic ECS Fargate
// pattern — declared together in essentially every real-world config) used
// to each get their own separate Fargate compute charge, roughly doubling
// the estimated cost of every Fargate deployment. A task definition nobody
// references still prices normally (unaffected_task below).
func TestBuildTerraformInfrastructureDoesNotDoubleCountReferencedTaskDefinition(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_ecs_task_definition.app",
						"type": "aws_ecs_task_definition",
						"name": "app",
						"values": {"family": "app", "cpu": "512", "memory": "1024", "requires_compatibilities": ["FARGATE"]}
					},
					{
						"address": "aws_ecs_service.app",
						"type": "aws_ecs_service",
						"name": "app_svc",
						"values": {"task_definition": "app", "desired_count": 2, "launch_type": "FARGATE"}
					},
					{
						"address": "aws_ecs_task_definition.unaffected_task",
						"type": "aws_ecs_task_definition",
						"name": "unaffected_task",
						"values": {"family": "unaffected", "cpu": "256", "memory": "512", "requires_compatibilities": ["FARGATE"]}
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

	referenced := byName["app"]
	if referenced.Type != "ecs_task_definition_referenced" {
		t.Errorf("app (task definition, referenced by aws_ecs_service.app) Type = %q, want %q so it prices as (free) instead of double-counting the service's Fargate compute", referenced.Type, "ecs_task_definition_referenced")
	}
	if referenced.PodVCPU != 0.5 || referenced.PodMemoryGB != 1 {
		t.Errorf("app PodVCPU/PodMemoryGB = %v/%v, want 0.5/1 (descriptive fields still populated even though pricing is suppressed)", referenced.PodVCPU, referenced.PodMemoryGB)
	}

	unaffected := byName["unaffected_task"]
	if unaffected.Type != "ecs_task_definition" {
		t.Errorf("unaffected_task (no referencing service) Type = %q, want %q (still priced normally)", unaffected.Type, "ecs_task_definition")
	}
}

// TestBuildTerraformInfrastructureDoesNotDoubleCountReferencedTaskDefinitionFreshPlan
// covers the same double-billing bug as
// TestBuildTerraformInfrastructureDoesNotDoubleCountReferencedTaskDefinition
// above, but for the far more common real-world shape: a brand-new (never
// applied) `terraform plan`, where aws_ecs_service.app's
// `task_definition = aws_ecs_task_definition.app.arn` is genuinely "known
// after apply" and so is entirely absent from planned_values — confirmed
// against a real `terraform show -json` output in this session. Before
// referencedFargateTaskDefinitionAddresses existed, this exact shape (the
// first-time preview a brand-new user runs against their own real infra)
// always double-counted: both the task definition and the service
// independently fell back to the identical flat-baseline Fargate guess,
// landing on the same number twice.
func TestBuildTerraformInfrastructureDoesNotDoubleCountReferencedTaskDefinitionFreshPlan(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.app", "type": "aws_ecs_task_definition", "name": "app",
				"values": {"family": "app", "cpu": "512", "memory": "1024", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.app", "type": "aws_ecs_service", "name": "app_svc",
				"values": {"desired_count": 2, "launch_type": "FARGATE"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.app", "type": "aws_ecs_task_definition", "expressions": {
				"family": {"constant_value": "app"}, "cpu": {"constant_value": "512"}, "memory": {"constant_value": "1024"},
				"requires_compatibilities": {"constant_value": ["FARGATE"]}
			}},
			{"address": "aws_ecs_service.app", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.app.arn", "aws_ecs_task_definition.app"]},
				"desired_count": {"constant_value": 2},
				"launch_type": {"constant_value": "FARGATE"}
			}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	referenced := byName["app"]
	if referenced.Type != "ecs_task_definition_referenced" {
		t.Errorf("app (task definition, referenced by aws_ecs_service.app.task_definition even though .arn is unresolved) Type = %q, want %q so it prices as (free) instead of double-counting the service's Fargate compute", referenced.Type, "ecs_task_definition_referenced")
	}
}
