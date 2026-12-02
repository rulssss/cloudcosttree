package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// aws_cloudwatch_log_group's retention_in_days feeds pkg/finops's
// ruleCloudWatchLogsNoRetention governance nudge (unbounded retention grows
// storage cost forever). All three parsers read it.

func TestParsersReadCloudWatchLogGroupRetention(t *testing.T) {
	t.Run("terraform", func(t *testing.T) {
		data := []byte(`{"planned_values": {"root_module": {"resources": [
			{"address": "aws_cloudwatch_log_group.kept", "type": "aws_cloudwatch_log_group", "name": "kept", "values": {"retention_in_days": 90}},
			{"address": "aws_cloudwatch_log_group.forever", "type": "aws_cloudwatch_log_group", "name": "forever", "values": {}}
		]}}}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatalf("buildTerraformInfrastructure: %v", err)
		}
		byName := map[string]model.Resource{}
		for _, r := range infra.Resources {
			byName[r.Name] = r
		}
		if byName["kept"].CloudWatchLogGroupRetentionDays != 90 {
			t.Errorf("kept retention = %d, want 90", byName["kept"].CloudWatchLogGroupRetentionDays)
		}
		if byName["forever"].CloudWatchLogGroupRetentionDays != 0 {
			t.Errorf("forever retention = %d, want 0 (unset)", byName["forever"].CloudWatchLogGroupRetentionDays)
		}
	})

	t.Run("cloudformation", func(t *testing.T) {
		infra, err := loadCloudFormationBytes([]byte(`{"Resources": {
			"LG": {"Type": "AWS::Logs::LogGroup", "Properties": {"RetentionInDays": 30}}
		}}`), nil)
		if err != nil {
			t.Fatalf("loadCloudFormationBytes: %v", err)
		}
		if infra.Resources[0].CloudWatchLogGroupRetentionDays != 30 {
			t.Errorf("retention = %d, want 30", infra.Resources[0].CloudWatchLogGroupRetentionDays)
		}
	})

	t.Run("pulumi", func(t *testing.T) {
		infra, err := loadPulumiBytes([]byte(`{"deployment": {"resources": [
			{"urn": "urn:pulumi:s::p::aws:cloudwatch/logGroup:LogGroup::lg", "type": "aws:cloudwatch/logGroup:LogGroup", "custom": true, "inputs": {"retentionInDays": 14}}
		]}}`))
		if err != nil {
			t.Fatalf("loadPulumiBytes: %v", err)
		}
		if infra.Resources[0].CloudWatchLogGroupRetentionDays != 14 {
			t.Errorf("retention = %d, want 14", infra.Resources[0].CloudWatchLogGroupRetentionDays)
		}
	})
}
