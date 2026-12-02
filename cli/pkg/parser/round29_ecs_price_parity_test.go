package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestECSFargateServiceCFNAndPulumiPriceIdenticallyToTerraform is end-to-end,
// dollar-level coverage for round 29's ECS Fargate cross-reference fix: the
// exact same task definition + service pair (2 vCPU / 4 GB, desired count
// 5), declared via Terraform, CloudFormation, and Pulumi input, must now
// price to the exact same total monthly Fargate compute cost. Before this
// round, CloudFormation and Pulumi input both left PodVCPU/PodMemoryGB at 0
// (the flat baseline fallback) regardless of the real declared task size —
// only Terraform ever resolved the cross-reference.
func TestECSFargateServiceCFNAndPulumiPriceIdenticallyToTerraform(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "fargate_vcpu_hourly": 0.04048,
      "fargate_gb_hourly": 0.004445,
      "resource_hourly": {"ecs_service": 0.02}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	tfData := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.app", "type": "aws_ecs_task_definition", "name": "app",
			 "values": {"family": "app", "cpu": "2048", "memory": "4096", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.app", "type": "aws_ecs_service", "name": "app",
			 "values": {"task_definition": "app:3", "desired_count": 5, "launch_type": "FARGATE"}}
		]}}
	}`)
	tfInfra, err := buildTerraformInfrastructure(tfData)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}

	cfnData := []byte(`{
  "Resources": {
    "MyTaskDef": {"Type": "AWS::ECS::TaskDefinition",
      "Properties": {"RequiresCompatibilities": ["FARGATE"], "Cpu": "2048", "Memory": "4096"}},
    "MyService": {"Type": "AWS::ECS::Service",
      "Properties": {"DesiredCount": 5, "LaunchType": "FARGATE", "TaskDefinition": {"Ref": "MyTaskDef"}}}
  }
}`)
	cfnInfra, err := loadCloudFormationBytes(cfnData, nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}

	pulumiData := []byte(`{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:stack::proj::aws:ecs/taskDefinition:TaskDefinition::td", "type": "aws:ecs/taskDefinition:TaskDefinition", "custom": true,
     "inputs": {"family": "app", "requiresCompatibilities": ["FARGATE"], "cpu": "2048", "memory": "4096"},
     "outputs": {"arn": "arn:aws:ecs:us-east-1:123456789012:task-definition/app:1"}},
    {"urn": "urn:pulumi:stack::proj::aws:ecs/service:Service::svc", "type": "aws:ecs/service:Service", "custom": true,
     "inputs": {"desiredCount": 5, "launchType": "FARGATE", "taskDefinition": "arn:aws:ecs:us-east-1:123456789012:task-definition/app:1"}}
  ]}
}`)
	pulumiInfra, err := loadPulumiBytes(pulumiData)
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}

	// Sum every priced resource's monthly Fargate compute cost (Count-
	// multiplied) -- the referenced task definition itself always prices at
	// (free) via its "ecs_task_definition_referenced" sentinel type, so
	// only the service's own line contributes.
	sumMonthly := func(resources []model.Resource) float64 {
		var total float64
		for _, r := range resources {
			hourly, err := catalog.HourlyRate(r)
			if err != nil {
				continue
			}
			n := r.Count
			if n < 1 {
				n = 1
			}
			total += hourly * float64(n) * cost.HoursPerMonth
		}
		return total
	}

	tfTotal := sumMonthly(tfInfra.Resources)
	cfnTotal := sumMonthly(cfnInfra.Resources)
	pulumiTotal := sumMonthly(pulumiInfra.Resources)

	if tfTotal <= 0 {
		t.Fatalf("Terraform total = %v, want > 0", tfTotal)
	}
	const epsilon = 1e-6
	if diff := cfnTotal - tfTotal; diff > epsilon || diff < -epsilon {
		t.Errorf("CloudFormation total = %v, want == Terraform total %v (round 29 cross-reference fix)", cfnTotal, tfTotal)
	}
	if diff := pulumiTotal - tfTotal; diff > epsilon || diff < -epsilon {
		t.Errorf("Pulumi total = %v, want == Terraform total %v (round 29 cross-reference fix)", pulumiTotal, tfTotal)
	}
}
