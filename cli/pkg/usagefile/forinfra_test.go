package usagefile

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"gopkg.in/yaml.v3"
)

// "usage init --for" writes entries named after the infrastructure's own
// resources, pre-filled with today's assumption, and leaves out what a
// usage file can't change.
func TestRenderForInfrastructure(t *testing.T) {
	root := cost.Breakdown{Children: []cost.Breakdown{
		{Resource: model.Resource{Type: "lambda_function", Name: "ApiF70053CD"}, AssumedVolume: true, AssumedVolumeReason: "1M invocations/month"},
		{Resource: model.Resource{Type: "lambda_function", Name: "DeployHandler", DeployTimeOnly: true}, AssumedVolume: true},
		{Resource: model.Resource{Type: "dynamodb_table", Address: "aws_dynamodb_table.data", DynamoMode: "on-demand"}, AssumedVolume: true},
		{Resource: model.Resource{Type: "s3_bucket", Name: "Site"}, AssumedVolume: true, AssumedVolumeReason: "10 GB stored"},
		{Resource: model.Resource{Type: "vpc", Name: "Vpc"}},
	}}
	out := RenderForInfrastructure("template.json", root)

	var f File
	if err := yaml.Unmarshal([]byte(out), &f); err != nil {
		t.Fatalf("generated file doesn't parse: %v\n%s", err, out)
	}
	if got := f.Resources["ApiF70053CD"].MonthlyInvocations; got != cost.AssumedMonthlyRequests {
		t.Errorf("lambda monthly_invocations = %v, want the assumption %v", got, cost.AssumedMonthlyRequests)
	}
	if got := f.Resources["aws_dynamodb_table.data"].MonthlyDynamoWriteRequestUnits; got != cost.AssumedMonthlyRequests {
		t.Errorf("dynamo write units = %v", got)
	}
	if got := f.Resources["Site"].MonthlyStoredGB; got != cost.AssumedBucketGB {
		t.Errorf("S3 monthly_stored_gb = %v, want the assumption %v", got, cost.AssumedBucketGB)
	}
	for _, absent := range []string{"DeployHandler", "Vpc"} {
		if _, ok := f.Resources[absent]; ok {
			t.Errorf("%s must not be an entry", absent)
		}
	}
	if !strings.Contains(out, "cloudcosttree template.json --usage") {
		t.Errorf("the run hint should name the infrastructure:\n%s", out)
	}
}

func TestAmplifyUsageFieldsApply(t *testing.T) {
	f := File{Resources: map[string]ResourceUsage{"aws_amplify_app.web": {MonthlyBuildMinutes: 300, MonthlyStoredGB: 2, MonthlyServedGB: 10}}}
	infra := Apply(model.Infrastructure{Resources: []model.Resource{{Type: "amplify_app", Address: "aws_amplify_app.web"}}}, f)
	r := infra.Resources[0]
	if r.AmplifyBuildMinutes != 300 || r.StoredGB != 2 || r.AmplifyServedGB != 10 {
		t.Errorf("applied = %+v", r)
	}
}
