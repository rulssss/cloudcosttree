package cost

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Found with the FinanzasRosa examples: an S3 bucket (10 GB), an ECR
// repository (10 GB) and a log group (1 GB ingested) were priced from flat
// assumptions that never appeared in the "assumed usage volume" warning.
// Every such baseline is now disclosed, marked as one --with-usage can't
// replace.
func TestFlatSizeAssumptionsAreDisclosed(t *testing.T) {
	calc := NewCalculator(realCatalog(t))
	cases := map[string]string{
		"s3_bucket":            "GB stored",
		"ecr_repository":       "GB of images stored",
		"cloudwatch_log_group": "GB of logs ingested",
		"efs_file_system":      "GB stored",
	}
	for typ, want := range cases {
		b, err := calc.Estimate(model.Infrastructure{Provider: "aws", Region: "us-east-1", Resources: []model.Resource{{Type: typ, Name: "r"}}})
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		leaf := b.Children[0]
		if !leaf.AssumedVolume || !leaf.AssumedNotMeasurable || !strings.Contains(leaf.AssumedVolumeReason, want) {
			t.Errorf("%s: AssumedVolume=%v NotMeasurable=%v reason=%q; want a disclosed %q baseline", typ, leaf.AssumedVolume, leaf.AssumedNotMeasurable, leaf.AssumedVolumeReason, want)
		}
		if leaf.Monthly <= 0 {
			t.Errorf("%s: Monthly = %v, want the assumed baseline's price", typ, leaf.Monthly)
		}
	}
}

func TestIdleOnDemandDynamoDBIsPricedPerRequest(t *testing.T) {
	calc := NewCalculator(realCatalog(t))
	b, err := calc.Estimate(model.Infrastructure{Provider: "aws", Region: "us-east-1", Resources: []model.Resource{{Type: "dynamodb_table", Name: "t", DynamoMode: "on-demand"}}})
	if err != nil {
		t.Fatal(err)
	}
	leaf := b.Children[0]
	// AWS us-east-1: $0.125 per million RRU + $0.625 per million WRU.
	if leaf.Monthly < 0.749 || leaf.Monthly > 0.751 {
		t.Errorf("Monthly = %v, want $0.75 (1M reads + 1M writes on demand), not the provisioned 5/5 baseline", leaf.Monthly)
	}
	if !strings.Contains(leaf.AssumedVolumeReason, "on-demand") {
		t.Errorf("reason = %q, want it to say the volume is an on-demand assumption", leaf.AssumedVolumeReason)
	}
}

func TestDeployTimeLambdaIsZeroAndDisclosed(t *testing.T) {
	calc := NewCalculator(realCatalog(t))
	b, err := calc.Estimate(model.Infrastructure{Provider: "aws", Region: "us-east-1", Resources: []model.Resource{
		{Type: "lambda_function", Name: "handler", DeployTimeOnly: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	leaf := b.Children[0]
	if leaf.Monthly != 0 || !leaf.AssumedVolume || !strings.Contains(leaf.AssumedVolumeReason, "only runs while CloudFormation deploys") {
		t.Errorf("Monthly=%v AssumedVolume=%v reason=%q; want $0 with the deploy-time reason", leaf.Monthly, leaf.AssumedVolume, leaf.AssumedVolumeReason)
	}
}

func TestDeclaredZeroUsageIsARealZero(t *testing.T) {
	calc := NewCalculator(realCatalog(t))
	b, err := calc.Estimate(model.Infrastructure{Provider: "aws", Region: "us-east-1", Resources: []model.Resource{
		{Type: "lambda_function", Name: "fn", DeclaredZeroUsage: true},
		{Type: "dynamodb_table", Name: "t", DynamoMode: "on-demand", DeclaredZeroUsage: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, leaf := range b.Children {
		if leaf.Monthly != 0 || leaf.AssumedVolume || leaf.Unavailable {
			t.Errorf("%s: Monthly=%v Assumed=%v Unavailable=%v; want a real, undisclaimed $0", leaf.Resource.Name, leaf.Monthly, leaf.AssumedVolume, leaf.Unavailable)
		}
	}
}
