package parser

import "testing"

// TestBuildTerraformInfrastructureReadsCloudWatchAlarmResolution covers
// round 16's CloudWatch Alarm gap: aws_cloudwatch_metric_alarm and
// aws_cloudwatch_composite_alarm were previously completely unmapped (no
// case at all), falling through to the generic fallback. A declared period
// under 60 seconds means the real, separate, 3x-more-expensive
// high-resolution rate applies; a composite alarm has no period concept at
// all.
func TestBuildTerraformInfrastructureReadsCloudWatchAlarmResolution(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_cloudwatch_metric_alarm.highres",
						"type": "aws_cloudwatch_metric_alarm",
						"name": "highres",
						"values": {"period": 10}
					},
					{
						"address": "aws_cloudwatch_metric_alarm.standard",
						"type": "aws_cloudwatch_metric_alarm",
						"name": "standard",
						"values": {"period": 300}
					},
					{
						"address": "aws_cloudwatch_composite_alarm.composite",
						"type": "aws_cloudwatch_composite_alarm",
						"name": "composite",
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
		Type    string
		HighRes bool
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type    string
			HighRes bool
		}{r.Type, r.CloudWatchAlarmHighResolution}
	}
	if got := byName["highres"]; got.Type != "cloudwatch_alarm" || !got.HighRes {
		t.Errorf("highres = %+v, want Type=cloudwatch_alarm HighRes=true", got)
	}
	if got := byName["standard"]; got.Type != "cloudwatch_alarm" || got.HighRes {
		t.Errorf("standard = %+v, want Type=cloudwatch_alarm HighRes=false", got)
	}
	if got := byName["composite"]; got.Type != "cloudwatch_composite_alarm" {
		t.Errorf("composite = %+v, want Type=cloudwatch_composite_alarm", got)
	}
}

// TestLoadCloudFormationAndPulumiReadCloudWatchAlarmResolution covers round
// 16's CloudWatch Alarm gap for CloudFormation and Pulumi input.
func TestLoadCloudFormationAndPulumiReadCloudWatchAlarmResolution(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "HighRes": {"Type": "AWS::CloudWatch::Alarm", "Properties": {"Period": 10}},
    "Standard": {"Type": "AWS::CloudWatch::Alarm", "Properties": {"Period": 300}},
    "Composite": {"Type": "AWS::CloudWatch::CompositeAlarm", "Properties": {"AlarmRule": "ALARM(x)"}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	cfnByName := map[string]struct {
		Type    string
		HighRes bool
	}{}
	for _, r := range cfnInfra.Resources {
		cfnByName[r.Name] = struct {
			Type    string
			HighRes bool
		}{r.Type, r.CloudWatchAlarmHighResolution}
	}
	if got := cfnByName["HighRes"]; got.Type != "cloudwatch_alarm" || !got.HighRes {
		t.Errorf("CFN HighRes = %+v, want Type=cloudwatch_alarm HighRes=true", got)
	}
	if got := cfnByName["Standard"]; got.Type != "cloudwatch_alarm" || got.HighRes {
		t.Errorf("CFN Standard = %+v, want Type=cloudwatch_alarm HighRes=false", got)
	}
	if got := cfnByName["Composite"]; got.Type != "cloudwatch_composite_alarm" {
		t.Errorf("CFN Composite = %+v, want Type=cloudwatch_composite_alarm", got)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:cloudwatch/metricAlarm:MetricAlarm::highres", "type": "aws:cloudwatch/metricAlarm:MetricAlarm", "custom": true, "inputs": {"period": 10}},
      {"urn": "urn:pulumi:stack::proj::aws:cloudwatch/metricAlarm:MetricAlarm::standard", "type": "aws:cloudwatch/metricAlarm:MetricAlarm", "custom": true, "inputs": {"period": 300}},
      {"urn": "urn:pulumi:stack::proj::aws:cloudwatch/compositeAlarm:CompositeAlarm::composite", "type": "aws:cloudwatch/compositeAlarm:CompositeAlarm", "custom": true, "inputs": {"alarmRule": "ALARM(x)"}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	pulumiByName := map[string]struct {
		Type    string
		HighRes bool
	}{}
	for _, r := range pulumiInfra.Resources {
		pulumiByName[r.Name] = struct {
			Type    string
			HighRes bool
		}{r.Type, r.CloudWatchAlarmHighResolution}
	}
	if got := pulumiByName["highres"]; got.Type != "cloudwatch_alarm" || !got.HighRes {
		t.Errorf("Pulumi highres = %+v, want Type=cloudwatch_alarm HighRes=true", got)
	}
	if got := pulumiByName["standard"]; got.Type != "cloudwatch_alarm" || got.HighRes {
		t.Errorf("Pulumi standard = %+v, want Type=cloudwatch_alarm HighRes=false", got)
	}
	if got := pulumiByName["composite"]; got.Type != "cloudwatch_composite_alarm" {
		t.Errorf("Pulumi composite = %+v, want Type=cloudwatch_composite_alarm", got)
	}
}
