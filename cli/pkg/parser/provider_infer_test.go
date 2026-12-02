package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestInferTerraformProviderFromAddress(t *testing.T) {
	amplify := []model.Resource{{Type: "amplify_app", Address: "aws_amplify_app.web"}, {Type: "amplify_branch", Address: "module.site.aws_amplify_branch.main"}}
	if got := inferTerraformProvider(amplify); got != "aws" {
		t.Errorf("Amplify-only file: provider = %q, want aws", got)
	}
	if got := inferTerraformProvider([]model.Resource{{Type: "x", Address: "random_id.suffix"}}); got != "terraform" {
		t.Errorf("non-AWS resource: provider = %q, want terraform", got)
	}
	for addr, want := range map[string]string{
		"aws_s3_bucket.site":                    "aws_s3_bucket",
		"module.app.aws_lambda_function.api[0]": "aws_lambda_function",
		"module.a.module.b.aws_sqs_queue.q":     "aws_sqs_queue",
		"":                                      "",
	} {
		if got := terraformAddressType(addr); got != want {
			t.Errorf("terraformAddressType(%q) = %q, want %q", addr, got, want)
		}
	}
}
