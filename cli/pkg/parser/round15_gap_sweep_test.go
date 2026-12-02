package parser

import "testing"

// TestBuildTerraformInfrastructureReadsRDSEngineAndLicenseModel covers
// round 15's RDS Multi-AZ-by-engine gap: aws_db_instance's real
// "license_model" attribute previously wasn't read at all, and "engine"
// was read locally but never persisted onto the resource, so
// cost.PriceCatalog.HourlyRate had no way to look up the real
// per-engine/edition Multi-AZ multiplier (see model.RDSEngineLicenseKey).
func TestBuildTerraformInfrastructureReadsRDSEngineAndLicenseModel(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_db_instance.sqlserver",
						"type": "aws_db_instance",
						"name": "sqlserver",
						"values": {"instance_class": "db.r5.large", "engine": "sqlserver-ee", "license_model": "license-included"}
					},
					{
						"address": "aws_db_instance.mysql",
						"type": "aws_db_instance",
						"name": "mysql",
						"values": {"instance_class": "db.t3.medium", "engine": "mysql"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]struct {
		Engine       string
		LicenseModel string
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Engine       string
			LicenseModel string
		}{r.Engine, r.LicenseModel}
	}
	if got := byName["sqlserver"]; got.Engine != "sqlserver-ee" || got.LicenseModel != "license-included" {
		t.Errorf("sqlserver = %+v, want Engine=sqlserver-ee LicenseModel=license-included", got)
	}
	if got := byName["mysql"]; got.Engine != "mysql" || got.LicenseModel != "" {
		t.Errorf("mysql = %+v, want Engine=mysql LicenseModel=empty", got)
	}
}

// TestBuildTerraformInfrastructureReadsStepFunctionsType covers round 15's
// Step Functions gap: aws_sfn_state_machine was previously completely
// unmapped (no case at all), falling through to the generic fallback.
func TestBuildTerraformInfrastructureReadsStepFunctionsType(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_sfn_state_machine.express",
						"type": "aws_sfn_state_machine",
						"name": "express",
						"values": {"type": "EXPRESS"}
					},
					{
						"address": "aws_sfn_state_machine.standard",
						"type": "aws_sfn_state_machine",
						"name": "standard",
						"values": {}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]struct {
		Type              string
		StepFunctionsType string
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type              string
			StepFunctionsType string
		}{r.Type, r.StepFunctionsType}
	}
	if got := byName["express"]; got.Type != "step_functions" || got.StepFunctionsType != "EXPRESS" {
		t.Errorf("express = %+v, want Type=step_functions StepFunctionsType=EXPRESS", got)
	}
	if got := byName["standard"]; got.Type != "step_functions" || got.StepFunctionsType != "" {
		t.Errorf("standard = %+v, want Type=step_functions StepFunctionsType=empty (Terraform's own real default is STANDARD)", got)
	}
}

// TestBuildTerraformInfrastructureReadsCloudWatchLogGroupClass covers round
// 15's CloudWatch Log Group gap: aws_cloudwatch_log_group was previously
// completely unmapped (no case at all), falling through to the generic
// fallback -- one of the most common resources in any real stack.
func TestBuildTerraformInfrastructureReadsCloudWatchLogGroupClass(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_cloudwatch_log_group.ia",
						"type": "aws_cloudwatch_log_group",
						"name": "ia",
						"values": {"log_group_class": "INFREQUENT_ACCESS"}
					},
					{
						"address": "aws_cloudwatch_log_group.standard",
						"type": "aws_cloudwatch_log_group",
						"name": "standard",
						"values": {}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]struct {
		Type                    string
		CloudWatchLogGroupClass string
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type                    string
			CloudWatchLogGroupClass string
		}{r.Type, r.CloudWatchLogGroupClass}
	}
	if got := byName["ia"]; got.Type != "cloudwatch_log_group" || got.CloudWatchLogGroupClass != "INFREQUENT_ACCESS" {
		t.Errorf("ia = %+v, want Type=cloudwatch_log_group CloudWatchLogGroupClass=INFREQUENT_ACCESS", got)
	}
	if got := byName["standard"]; got.Type != "cloudwatch_log_group" || got.CloudWatchLogGroupClass != "" {
		t.Errorf("standard = %+v, want Type=cloudwatch_log_group CloudWatchLogGroupClass=empty (Terraform's own real default is STANDARD)", got)
	}
}

// TestLoadCloudFormationReadsRDSLicenseModelStepFunctionsAndLogGroup covers
// round 15's three gaps for CloudFormation input.
func TestLoadCloudFormationReadsRDSLicenseModelStepFunctionsAndLogGroup(t *testing.T) {
	const sample = `{
  "Resources": {
    "MyDB": {
      "Type": "AWS::RDS::DBInstance",
      "Properties": {"DBInstanceClass": "db.r5.large", "Engine": "sqlserver-ee", "LicenseModel": "license-included"}
    },
    "MyStateMachine": {
      "Type": "AWS::StepFunctions::StateMachine",
      "Properties": {"StateMachineType": "EXPRESS", "RoleArn": "arn:aws:iam::111122223333:role/x"}
    },
    "MyLogGroup": {
      "Type": "AWS::Logs::LogGroup",
      "Properties": {"LogGroupClass": "INFREQUENT_ACCESS"}
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]struct {
		Type                    string
		Engine                  string
		LicenseModel            string
		StepFunctionsType       string
		CloudWatchLogGroupClass string
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type                    string
			Engine                  string
			LicenseModel            string
			StepFunctionsType       string
			CloudWatchLogGroupClass string
		}{r.Type, r.Engine, r.LicenseModel, r.StepFunctionsType, r.CloudWatchLogGroupClass}
	}
	if got := byName["MyDB"]; got.Type != "rds" || got.Engine != "sqlserver-ee" || got.LicenseModel != "license-included" {
		t.Errorf("MyDB = %+v, want Type=rds Engine=sqlserver-ee LicenseModel=license-included", got)
	}
	if got := byName["MyStateMachine"]; got.Type != "step_functions" || got.StepFunctionsType != "EXPRESS" {
		t.Errorf("MyStateMachine = %+v, want Type=step_functions StepFunctionsType=EXPRESS", got)
	}
	if got := byName["MyLogGroup"]; got.Type != "cloudwatch_log_group" || got.CloudWatchLogGroupClass != "INFREQUENT_ACCESS" {
		t.Errorf("MyLogGroup = %+v, want Type=cloudwatch_log_group CloudWatchLogGroupClass=INFREQUENT_ACCESS", got)
	}
}

// TestLoadPulumiReadsRDSLicenseModelStepFunctionsAndLogGroup covers round
// 15's three gaps for Pulumi input.
func TestLoadPulumiReadsRDSLicenseModelStepFunctionsAndLogGroup(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:rds/instance:Instance::db", "type": "aws:rds/instance:Instance", "custom": true, "inputs": {"instanceClass": "db.r5.large", "engine": "sqlserver-ee", "licenseModel": "license-included"}},
      {"urn": "urn:pulumi:stack::proj::aws:sfn/stateMachine:StateMachine::sm", "type": "aws:sfn/stateMachine:StateMachine", "custom": true, "inputs": {"type": "EXPRESS"}},
      {"urn": "urn:pulumi:stack::proj::aws:cloudwatch/logGroup:LogGroup::lg", "type": "aws:cloudwatch/logGroup:LogGroup", "custom": true, "inputs": {"logGroupClass": "INFREQUENT_ACCESS"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]struct {
		Type                    string
		Engine                  string
		LicenseModel            string
		StepFunctionsType       string
		CloudWatchLogGroupClass string
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type                    string
			Engine                  string
			LicenseModel            string
			StepFunctionsType       string
			CloudWatchLogGroupClass string
		}{r.Type, r.Engine, r.LicenseModel, r.StepFunctionsType, r.CloudWatchLogGroupClass}
	}
	if got := byName["db"]; got.Type != "rds" || got.Engine != "sqlserver-ee" || got.LicenseModel != "license-included" {
		t.Errorf("db = %+v, want Type=rds Engine=sqlserver-ee LicenseModel=license-included", got)
	}
	if got := byName["sm"]; got.Type != "step_functions" || got.StepFunctionsType != "EXPRESS" {
		t.Errorf("sm = %+v, want Type=step_functions StepFunctionsType=EXPRESS", got)
	}
	if got := byName["lg"]; got.Type != "cloudwatch_log_group" || got.CloudWatchLogGroupClass != "INFREQUENT_ACCESS" {
		t.Errorf("lg = %+v, want Type=cloudwatch_log_group CloudWatchLogGroupClass=INFREQUENT_ACCESS", got)
	}
}
