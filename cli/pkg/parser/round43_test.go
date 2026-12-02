package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 43: an ecs_service with an explicit launch_type of "EC2" / "EXTERNAL"
// runs on an EC2/external capacity pool that has no per-task charge — the
// parser flags it (ECSEC2LaunchType) so pkg/cost prices the service line at
// $0 rather than the flat Fargate-derived assumed baseline x desired_count.
func TestRound43ECSEC2LaunchTypeFlaggedAcrossFormats(t *testing.T) {
	t.Run("terraform", func(t *testing.T) {
		data := []byte(`{"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_service.ec2", "type": "aws_ecs_service", "name": "ec2",
				"values": {"desired_count": 20, "launch_type": "EC2"}},
			{"address": "aws_ecs_service.ext", "type": "aws_ecs_service", "name": "ext",
				"values": {"desired_count": 3, "launch_type": "EXTERNAL"}},
			{"address": "aws_ecs_service.fg", "type": "aws_ecs_service", "name": "fg",
				"values": {"desired_count": 2, "launch_type": "FARGATE"}}
		]}}}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatalf("buildTerraformInfrastructure: %v", err)
		}
		by := map[string]bool{}
		for _, r := range infra.Resources {
			by[r.Name] = r.ECSEC2LaunchType
		}
		if !by["ec2"] || !by["ext"] {
			t.Errorf("EC2/EXTERNAL services not flagged: %+v", by)
		}
		if by["fg"] {
			t.Errorf("FARGATE service wrongly flagged as EC2 launch type")
		}
	})

	t.Run("cloudformation", func(t *testing.T) {
		const cfn = `{"Resources": {
			"Ec2Svc": {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 20, "LaunchType": "EC2"}},
			"FgSvc": {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 2, "LaunchType": "FARGATE"}}
		}}`
		infra, err := loadCloudFormationBytes([]byte(cfn), nil)
		if err != nil {
			t.Fatalf("loadCloudFormationBytes: %v", err)
		}
		by := map[string]bool{}
		for _, r := range infra.Resources {
			by[r.Name] = r.ECSEC2LaunchType
		}
		if !by["Ec2Svc"] || by["FgSvc"] {
			t.Errorf("CFN launch-type flag wrong: %+v", by)
		}
	})

	t.Run("pulumi", func(t *testing.T) {
		const pul = `{"deployment": {"resources": [
			{"urn": "urn:pulumi:s::p::aws:ecs/service:Service::ec2", "type": "aws:ecs/service:Service", "custom": true,
				"inputs": {"desiredCount": 20, "launchType": "EC2"}}
		]}}`
		infra, err := loadPulumiBytes([]byte(pul))
		if err != nil {
			t.Fatalf("loadPulumiBytes: %v", err)
		}
		for _, r := range infra.Resources {
			if r.Name == "ec2" && !r.ECSEC2LaunchType {
				t.Errorf("Pulumi EC2 launch-type service not flagged")
			}
		}
	})
}

// Round 43: aws_batch_compute_environment is priced at its min_vcpus floor,
// not desired_vcpus (which AWS Batch scales dynamically) — the parser reads
// min_vcpus into MinCapacity regardless of whether desired_vcpus is set.
func TestRound43BatchReadsMinVCPUAlongsideDesired(t *testing.T) {
	data := []byte(`{"planned_values": {"root_module": {"resources": [
		{"address": "aws_batch_compute_environment.ce", "type": "aws_batch_compute_environment", "name": "ce",
			"values": {"compute_resources": [{"type": "EC2", "instance_type": ["c5.xlarge"],
				"min_vcpus": 16, "desired_vcpus": 128, "max_vcpus": 256}]}}
	]}}}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	var ce model.Resource
	for _, r := range infra.Resources {
		if r.Name == "ce" {
			ce = r
		}
	}
	if ce.MinCapacity != 16 {
		t.Errorf("MinCapacity = %v, want 16 (min_vcpus)", ce.MinCapacity)
	}
	if ce.BatchDesiredVCPU != 128 {
		t.Errorf("BatchDesiredVCPU = %v, want 128 (kept for export)", ce.BatchDesiredVCPU)
	}
}
