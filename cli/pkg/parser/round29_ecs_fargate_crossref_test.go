package parser

import "testing"

// TestLoadCloudFormationResolvesECSServiceFargateSizeFromTaskDefinition
// covers round 29's AWS::ECS::Service -> AWS::ECS::TaskDefinition
// cross-reference fix. Before this round, CloudFormation input never
// resolved a service's TaskDefinition into its referenced task definition's
// real cpu/memory the way Terraform's aws_ecs_service case always has,
// leaving PodVCPU/PodMemoryGB at 0 (the flat baseline fallback) regardless
// of what was really declared -- the single most common real-world ECS
// Fargate pattern (a task definition plus the service that runs it,
// declared together). TaskDefinition's {"Ref": "..."} is CloudFormation's
// own documented, recommended way to reference a task definition (Ref
// resolves to the real task definition ARN). The standalone task
// definition must also flip to "ecs_task_definition_referenced" so its
// compute isn't double-counted.
func TestLoadCloudFormationResolvesECSServiceFargateSizeFromTaskDefinition(t *testing.T) {
	const sample = `{
  "Resources": {
    "MyTaskDef": {
      "Type": "AWS::ECS::TaskDefinition",
      "Properties": {
        "RequiresCompatibilities": ["FARGATE"],
        "Cpu": "1024",
        "Memory": "2048",
        "EphemeralStorage": {"SizeInGiB": 30},
        "RuntimePlatform": {"CpuArchitecture": "ARM64", "OperatingSystemFamily": "LINUX"}
      }
    },
    "MyService": {
      "Type": "AWS::ECS::Service",
      "Properties": {
        "DesiredCount": 3,
        "TaskDefinition": {"Ref": "MyTaskDef"}
      }
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var foundSvc, foundTaskDef bool
	for i := range infra.Resources {
		r := &infra.Resources[i]
		switch r.Name {
		case "MyService":
			foundSvc = true
			if r.Type != "ecs_service" || r.Count != 3 {
				t.Errorf("MyService = %+v, want Type=ecs_service Count=3", r)
			}
			if r.PodVCPU != 1 || r.PodMemoryGB != 2 {
				t.Errorf("MyService PodVCPU/PodMemoryGB = %v/%v, want 1/2", r.PodVCPU, r.PodMemoryGB)
			}
			if r.SizeGB != 30 {
				t.Errorf("MyService.SizeGB = %d, want 30 (ephemeral storage)", r.SizeGB)
			}
			if r.ECSCPUArchitecture != "ARM64" || r.ECSOperatingSystemFamily != "LINUX" {
				t.Errorf("MyService arch/os = %q/%q, want ARM64/LINUX", r.ECSCPUArchitecture, r.ECSOperatingSystemFamily)
			}
		case "MyTaskDef":
			foundTaskDef = true
			if r.Type != "ecs_task_definition_referenced" {
				t.Errorf("MyTaskDef.Type = %q, want \"ecs_task_definition_referenced\" (double-count suppression)", r.Type)
			}
		}
	}
	if !foundSvc || !foundTaskDef {
		t.Fatalf("missing resources: foundSvc=%v foundTaskDef=%v, got %+v", foundSvc, foundTaskDef, infra.Resources)
	}
}

// TestLoadCloudFormationECSServiceEC2LaunchTypeSkipsCrossRef covers the
// negative case: an explicit EC2 (or EXTERNAL) LaunchType is a real signal
// the service does NOT run on Fargate even if its task definition happens
// to be Fargate-compatible -- same "never guess" posture as parser.go's
// "aws_ecs_service" case.
func TestLoadCloudFormationECSServiceEC2LaunchTypeSkipsCrossRef(t *testing.T) {
	const sample = `{
  "Resources": {
    "MyTaskDef": {
      "Type": "AWS::ECS::TaskDefinition",
      "Properties": {"RequiresCompatibilities": ["FARGATE"], "Cpu": "1024", "Memory": "2048"}
    },
    "MyService": {
      "Type": "AWS::ECS::Service",
      "Properties": {"DesiredCount": 2, "LaunchType": "EC2", "TaskDefinition": {"Ref": "MyTaskDef"}}
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	for _, r := range infra.Resources {
		if r.Name == "MyService" && (r.PodVCPU != 0 || r.PodMemoryGB != 0) {
			t.Errorf("MyService PodVCPU/PodMemoryGB = %v/%v, want 0/0 (EC2 LaunchType must skip the Fargate cross-reference)", r.PodVCPU, r.PodMemoryGB)
		}
		if r.Name == "MyTaskDef" && r.Type != "ecs_task_definition" {
			t.Errorf("MyTaskDef.Type = %q, want \"ecs_task_definition\" (not referenced by any Fargate service)", r.Type)
		}
	}
}

// TestLoadPulumiResolvesECSServiceFargateSizeFromTaskDefinition is the
// Pulumi counterpart above -- a stack export's Inputs carry the service's
// real resolved taskDefinition value (typically the task definition's own
// resolved arn output), matched via
// pulumiCrossRefIndex.taskDefinitionFargateSize.
func TestLoadPulumiResolvesECSServiceFargateSizeFromTaskDefinition(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ecs/taskDefinition:TaskDefinition::td", "type": "aws:ecs/taskDefinition:TaskDefinition", "custom": true,
       "inputs": {"family": "app", "requiresCompatibilities": ["FARGATE"], "cpu": "512", "memory": "1024",
                  "runtimePlatform": {"cpuArchitecture": "X86_64", "operatingSystemFamily": "LINUX"}},
       "outputs": {"arn": "arn:aws:ecs:us-east-1:123456789012:task-definition/app:1"}},
      {"urn": "urn:pulumi:stack::proj::aws:ecs/service:Service::svc", "type": "aws:ecs/service:Service", "custom": true,
       "inputs": {"desiredCount": 2, "taskDefinition": "arn:aws:ecs:us-east-1:123456789012:task-definition/app:1"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var foundSvc, foundTaskDef bool
	for _, r := range infra.Resources {
		if r.Type == "ecs_service" {
			foundSvc = true
			if r.Count != 2 {
				t.Errorf("svc.Count = %d, want 2", r.Count)
			}
			if r.PodVCPU != 0.5 || r.PodMemoryGB != 1 {
				t.Errorf("svc PodVCPU/PodMemoryGB = %v/%v, want 0.5/1", r.PodVCPU, r.PodMemoryGB)
			}
			if r.ECSCPUArchitecture != "X86_64" {
				t.Errorf("svc.ECSCPUArchitecture = %q, want X86_64", r.ECSCPUArchitecture)
			}
		}
		if r.Type == "ecs_task_definition_referenced" {
			foundTaskDef = true
		}
	}
	if !foundSvc {
		t.Fatalf("no ecs_service resource found in %+v", infra.Resources)
	}
	if !foundTaskDef {
		t.Fatalf("task definition never flipped to ecs_task_definition_referenced (double-count risk): %+v", infra.Resources)
	}
}

// A CloudFormation / Pulumi service with no LaunchType running a task
// definition declared only for EC2 is on EC2 capacity: no Fargate charge.
func TestCFNAndPulumiServiceRunningEC2OnlyTaskDefinitionIsNotFargate(t *testing.T) {
	const cfn = `{
  "Resources": {
    "Td": {"Type": "AWS::ECS::TaskDefinition", "Properties": {"RequiresCompatibilities": ["EC2"], "Cpu": "1024", "Memory": "2048"}},
    "Svc": {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 2, "TaskDefinition": {"Ref": "Td"}}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	for _, r := range infra.Resources {
		if r.Name == "Svc" && (!r.ECSEC2LaunchType || r.PodVCPU != 0) {
			t.Errorf("CFN Svc: ECSEC2LaunchType=%v PodVCPU=%v, want EC2", r.ECSEC2LaunchType, r.PodVCPU)
		}
	}

	const pulumi = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ecs/taskDefinition:TaskDefinition::td", "type": "aws:ecs/taskDefinition:TaskDefinition", "custom": true,
       "inputs": {"family": "batch", "requiresCompatibilities": ["EC2"], "cpu": "1024", "memory": "2048"}},
      {"urn": "urn:pulumi:stack::proj::aws:ecs/service:Service::svc", "type": "aws:ecs/service:Service", "custom": true,
       "inputs": {"desiredCount": 2, "taskDefinition": "batch"}}
    ]
  }
}`
	pinfra, err := loadPulumiBytes([]byte(pulumi))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var found bool
	for _, r := range pinfra.Resources {
		if r.Type == "ecs_service" {
			found = true
			if !r.ECSEC2LaunchType || r.PodVCPU != 0 {
				t.Errorf("Pulumi svc: ECSEC2LaunchType=%v PodVCPU=%v, want EC2", r.ECSEC2LaunchType, r.PodVCPU)
			}
		}
	}
	if !found {
		t.Fatal("no Pulumi ecs_service")
	}
}
