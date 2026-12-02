package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesSNSTopicName covers the
// Terraform aws_sns_topic case's real declared "name" read — feeds
// --with-usage's real NumberOfMessagesPublished CloudWatch metric (see
// pkg/usage/cloudwatch.go's "sns" case).
func TestBuildTerraformInfrastructureResolvesSNSTopicName(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_sns_topic.alerts",
						"type": "aws_sns_topic",
						"name": "alerts",
						"values": {"name": "alerts"}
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
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "sns" {
		t.Errorf("Type = %q, want sns", r.Type)
	}
	if r.SNSTopicName != "alerts" {
		t.Errorf("SNSTopicName = %q, want alerts", r.SNSTopicName)
	}
}

// TestBuildTerraformInfrastructureResolvesGuardDutyAccountID covers the
// Terraform aws_guardduty_detector case's real declared/computed
// "account_id" read — feeds --with-usage's real AnalyzedCount CloudWatch
// metric (see pkg/usage/cloudwatch.go's "guardduty" case).
func TestBuildTerraformInfrastructureResolvesGuardDutyAccountID(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_guardduty_detector.main",
						"type": "aws_guardduty_detector",
						"name": "main",
						"values": {"account_id": "111122223333"}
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
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "guardduty" {
		t.Errorf("Type = %q, want guardduty", r.Type)
	}
	if r.GuardDutyAccountID != "111122223333" {
		t.Errorf("GuardDutyAccountID = %q, want 111122223333", r.GuardDutyAccountID)
	}
}

// TestLoadCloudFormationResolvesSNSTopicName mirrors the Terraform
// coverage above for AWS::SNS::Topic.
func TestLoadCloudFormationResolvesSNSTopicName(t *testing.T) {
	const sample = `{
  "Resources": {
    "Alerts": {
      "Type": "AWS::SNS::Topic",
      "Properties": {"TopicName": "alerts"}
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "sns" || r.SNSTopicName != "alerts" {
		t.Errorf("Alerts = %+v, want Type=sns SNSTopicName=alerts", r)
	}
}

// TestLoadCloudFormationGuardDutyHasNoAccountID confirms CloudFormation
// input leaves GuardDutyAccountID empty — AWS::GuardDuty::Detector has no
// AccountId property at all (the account is implicit to the stack's
// deploy target), a real, documented cross-format gap, not a bug.
func TestLoadCloudFormationGuardDutyHasNoAccountID(t *testing.T) {
	const sample = `{
  "Resources": {
    "Detector": {
      "Type": "AWS::GuardDuty::Detector",
      "Properties": {}
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	r := infra.Resources[0]
	if r.Type != "guardduty" {
		t.Errorf("Type = %q, want guardduty", r.Type)
	}
	if r.GuardDutyAccountID != "" {
		t.Errorf("GuardDutyAccountID = %q, want empty (no such CFN property exists)", r.GuardDutyAccountID)
	}
}

// TestLoadPulumiResolvesSNSTopicName mirrors the Terraform coverage above
// for aws:sns/topic:Topic.
func TestLoadPulumiResolvesSNSTopicName(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:sns/topic:Topic::alerts", "type": "aws:sns/topic:Topic", "custom": true, "inputs": {
        "name": "alerts"
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "sns" || r.SNSTopicName != "alerts" {
		t.Errorf("alerts = %+v, want Type=sns SNSTopicName=alerts", r)
	}
}

// TestLoadPulumiResolvesGuardDutyAccountID mirrors the Terraform coverage
// above for aws:guardduty/detector:Detector — accountId is a real,
// computed Output (only present post-deploy), read the same way
// Outputs.id/arn already are elsewhere.
func TestLoadPulumiResolvesGuardDutyAccountID(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:guardduty/detector:Detector::main", "type": "aws:guardduty/detector:Detector", "custom": true, "inputs": {}, "outputs": {
        "accountId": "111122223333"
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "guardduty" {
		t.Errorf("Type = %q, want guardduty", r.Type)
	}
	if r.GuardDutyAccountID != "111122223333" {
		t.Errorf("GuardDutyAccountID = %q, want 111122223333", r.GuardDutyAccountID)
	}
}
