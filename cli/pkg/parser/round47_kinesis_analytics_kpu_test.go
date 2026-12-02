package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 47: an Amazon Managed Service for Apache Flink application
// (aws_kinesisanalyticsv2_application) was priced at a flat single
// KPU-hour. AWS actually bills a Flink app for its processing KPUs
// (ceil(parallelism / parallelism_per_kpu)) PLUS one mandatory
// orchestration KPU — so the real floor is 2 KPU, and a parallel app is a
// multiple of that. The parser now carries that KPU count onto
// Resource.Count. SQL and Studio/Zeppelin apps stay at the flat single-KPU
// rate (Count 0 → resourceCount defaults to 1).

func TestKDAFlinkKPUCount(t *testing.T) {
	cases := []struct {
		name              string
		runtime           string
		configType        string
		parallelism       int
		parallelismPerKPU int
		want              int
	}{
		{"flink default (no parallelism_configuration)", "FLINK-1_18", "", 0, 0, 2},
		{"flink DEFAULT config ignores declared parallelism", "FLINK-1_20", "DEFAULT", 8, 4, 2},
		{"flink CUSTOM 8 / 2", "FLINK-1_19", "CUSTOM", 8, 2, 5},
		{"flink CUSTOM 10 / 4 rounds up", "FLINK-1_15", "CUSTOM", 10, 4, 4},
		{"flink CUSTOM 1 / 1", "FLINK-1_13", "CUSTOM", 1, 1, 2},
		{"flink CUSTOM with zero values falls back to 1/1", "FLINK-1_18", "CUSTOM", 0, 0, 2},
		{"sql app unchanged", "SQL-1_0", "", 0, 0, 0},
		{"zeppelin studio notebook unchanged", "ZEPPELIN-FLINK-3_0", "CUSTOM", 4, 1, 0},
		{"empty runtime unchanged", "", "", 0, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := kdaFlinkKPUCount(tc.runtime, tc.configType, tc.parallelism, tc.parallelismPerKPU)
			if got != tc.want {
				t.Errorf("kdaFlinkKPUCount(%q, %q, %d, %d) = %d, want %d",
					tc.runtime, tc.configType, tc.parallelism, tc.parallelismPerKPU, got, tc.want)
			}
		})
	}
}

func TestTerraformKDAFlinkKPUCount(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_kinesisanalyticsv2_application.flink", "type": "aws_kinesisanalyticsv2_application", "name": "flink", "values": {
				"runtime_environment": "FLINK-1_18",
				"application_configuration": [{"flink_application_configuration": [{"parallelism_configuration": [{
					"configuration_type": "CUSTOM", "parallelism": 8, "parallelism_per_kpu": 2}]}]}]
			}},
			{"address": "aws_kinesisanalyticsv2_application.plain", "type": "aws_kinesisanalyticsv2_application", "name": "plain", "values": {
				"runtime_environment": "FLINK-1_20"
			}},
			{"address": "aws_kinesisanalyticsv2_application.sql", "type": "aws_kinesisanalyticsv2_application", "name": "sql", "values": {
				"runtime_environment": "SQL-1_0"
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
	if r := byName["flink"]; r.Type != "kinesis_analytics_application" || r.Count != 5 {
		t.Errorf("flink = %+v, want Type=kinesis_analytics_application Count=5 (ceil(8/2)+1)", r)
	}
	if r := byName["plain"]; r.Type != "kinesis_analytics_application" || r.Count != 2 {
		t.Errorf("plain = %+v, want Count=2 (1 processing + 1 orchestration)", r)
	}
	if r := byName["sql"]; r.Type != "kinesis_analytics_application" || r.Count != 0 {
		t.Errorf("sql = %+v, want Count=0 (flat single-KPU rate unchanged)", r)
	}
}

func TestCloudFormationKDAFlinkKPUCount(t *testing.T) {
	const cfn = `{
  "Resources": {
    "FlinkApp": {"Type": "AWS::KinesisAnalyticsV2::Application", "Properties": {
      "RuntimeEnvironment": "FLINK-1_19",
      "ApplicationConfiguration": {"FlinkApplicationConfiguration": {"ParallelismConfiguration": {
        "ConfigurationType": "CUSTOM", "Parallelism": 6, "ParallelismPerKPU": 2}}}
    }},
    "PlainApp": {"Type": "AWS::KinesisAnalyticsV2::Application", "Properties": {"RuntimeEnvironment": "FLINK-1_18"}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if r := byName["FlinkApp"]; r.Type != "kinesis_analytics_application" || r.Count != 4 {
		t.Errorf("FlinkApp = %+v, want Count=4 (ceil(6/2)+1)", r)
	}
	if r := byName["PlainApp"]; r.Type != "kinesis_analytics_application" || r.Count != 2 {
		t.Errorf("PlainApp = %+v, want Count=2", r)
	}
}

func TestPulumiKDAFlinkKPUCount(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:kinesisanalyticsv2/application:Application::flink", "type": "aws:kinesisanalyticsv2/application:Application", "custom": true,
      "inputs": {"runtimeEnvironment": "FLINK-1_20", "applicationConfiguration": {"flinkApplicationConfiguration": {"parallelismConfiguration": {
        "configurationType": "CUSTOM", "parallelism": 12, "parallelismPerKpu": 4}}}}},
    {"urn": "urn:pulumi:s::p::aws:kinesisanalyticsv2/application:Application::plain", "type": "aws:kinesisanalyticsv2/application:Application", "custom": true,
      "inputs": {"runtimeEnvironment": "FLINK-1_18"}}
  ]}
}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if r := byName["flink"]; r.Type != "kinesis_analytics_application" || r.Count != 4 {
		t.Errorf("flink = %+v, want Count=4 (ceil(12/4)+1)", r)
	}
	if r := byName["plain"]; r.Type != "kinesis_analytics_application" || r.Count != 2 {
		t.Errorf("plain = %+v, want Count=2", r)
	}
}
