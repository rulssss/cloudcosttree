package usagefile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestLoadParsesFile(t *testing.T) {
	const content = `version: "1.0"
resources:
  aws_lambda_function.api:
    monthly_invocations: 5000000
    avg_duration_ms: 800
  aws_sqs_queue.jobs:
    monthly_requests: 2000000
`
	path := filepath.Join(t.TempDir(), "usage.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	f, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(f.Resources) != 2 {
		t.Fatalf("len(f.Resources) = %d, want 2", len(f.Resources))
	}
	lambda := f.Resources["aws_lambda_function.api"]
	if lambda.MonthlyInvocations != 5_000_000 || lambda.AvgDurationMs != 800 {
		t.Errorf("lambda entry = %+v, want MonthlyInvocations=5000000 AvgDurationMs=800", lambda)
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("expected an error for a missing file")
	}
}

func TestLoadMalformedYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.yaml")
	if err := os.WriteFile(path, []byte("not: valid: yaml: [["), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected an error for malformed YAML")
	}
}

func TestResourceUsageQuantityPriority(t *testing.T) {
	cases := []struct {
		name string
		u    ResourceUsage
		want float64
	}{
		{"invocations only", ResourceUsage{MonthlyInvocations: 10}, 10},
		{"requests only", ResourceUsage{MonthlyRequests: 20}, 20},
		{"gb only", ResourceUsage{MonthlyGB: 30}, 30},
		{"events only", ResourceUsage{MonthlyEvents: 40}, 40},
		{"checks only", ResourceUsage{MonthlyChecks: 50}, 50},
		{"config items only", ResourceUsage{MonthlyConfigItems: 60}, 60},
		{"nothing set", ResourceUsage{}, 0},
		{"invocations wins over requests when both set by mistake", ResourceUsage{MonthlyInvocations: 10, MonthlyRequests: 20}, 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.u.quantity(); got != tc.want {
				t.Errorf("quantity() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestApplyMatchesByAddressIncludingChildren(t *testing.T) {
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{Type: "lambda_function", Name: "api", Address: "aws_lambda_function.api"},
			{
				Type: "ec2", Name: "web", Address: "aws_instance.web",
				Children: []model.Resource{
					{Type: "sqs", Name: "jobs", Address: "aws_sqs_queue.jobs"},
				},
			},
			{Type: "sns", Name: "alerts", Address: "aws_sns_topic.alerts"}, // no matching entry
		},
	}
	file := File{Resources: map[string]ResourceUsage{
		"aws_lambda_function.api": {MonthlyInvocations: 5_000_000, AvgDurationMs: 800},
		"aws_sqs_queue.jobs":      {MonthlyRequests: 2_000_000},
	}}

	got := Apply(infra, file)

	if got.Resources[0].MonthlyUsageQuantity != 5_000_000 || got.Resources[0].LambdaAvgDurationMs != 800 {
		t.Errorf("lambda resource = %+v, want overridden", got.Resources[0])
	}
	if got.Resources[1].Children[0].MonthlyUsageQuantity != 2_000_000 {
		t.Errorf("nested sqs resource = %+v, want MonthlyUsageQuantity=2000000", got.Resources[1].Children[0])
	}
	if got.Resources[2].MonthlyUsageQuantity != 0 {
		t.Errorf("sns resource with no file entry = %+v, want unchanged (0)", got.Resources[2])
	}
}

func TestApplySetsConsumedLCUsForLoadBalancer(t *testing.T) {
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{Type: "alb", Name: "web", Address: "aws_lb.web"},
		},
	}
	file := File{Resources: map[string]ResourceUsage{
		"aws_lb.web": {AvgLCUs: 42},
	}}

	got := Apply(infra, file)

	if got.Resources[0].ConsumedLCUs != 42 {
		t.Errorf("ConsumedLCUs = %v, want 42", got.Resources[0].ConsumedLCUs)
	}
}

// TestApplySetsELBDataProcessedGBForClassicELB covers round 22's fix:
// Classic ELB bills a real, separate per-GB data-processing rate
// (model.Resource.ELBDataProcessedGB) that AvgLCUs above doesn't cover
// (Classic ELB has no LCU billing at all).
func TestApplySetsELBDataProcessedGBForClassicELB(t *testing.T) {
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{Type: "elb", Name: "classic", Address: "aws_elb.classic"},
		},
	}
	file := File{Resources: map[string]ResourceUsage{
		"aws_elb.classic": {MonthlyDataProcessedGB: 500},
	}}

	got := Apply(infra, file)

	if got.Resources[0].ELBDataProcessedGB != 500 {
		t.Errorf("ELBDataProcessedGB = %v, want 500", got.Resources[0].ELBDataProcessedGB)
	}
}

// TestApplySetsBackupVaultResourceTypeAndTier covers round 19's fix:
// backup_vault requires both an explicit protected-resource-type and a real
// stored-GB figure from a --usage file (neither is derivable from the
// vault's own IaC declaration) -- see
// model.Resource.BackupVaultProtectedResourceType's doc comment.
func TestApplySetsBackupVaultResourceTypeAndTier(t *testing.T) {
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{Type: "backup_vault", Name: "vault", Address: "aws_backup_vault.vault"},
		},
	}
	file := File{Resources: map[string]ResourceUsage{
		"aws_backup_vault.vault": {MonthlyGB: 500, BackupResourceType: "s3", BackupStorageTier: "cold"},
	}}

	got := Apply(infra, file)

	r := got.Resources[0]
	if r.MonthlyUsageQuantity != 500 {
		t.Errorf("MonthlyUsageQuantity = %v, want 500", r.MonthlyUsageQuantity)
	}
	if r.BackupVaultProtectedResourceType != "s3" {
		t.Errorf("BackupVaultProtectedResourceType = %q, want s3", r.BackupVaultProtectedResourceType)
	}
	if r.BackupVaultStorageTier != "cold" {
		t.Errorf("BackupVaultStorageTier = %q, want cold", r.BackupVaultStorageTier)
	}
}

func TestApplyEmptyFileChangesNothing(t *testing.T) {
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{Type: "lambda_function", Name: "api", Address: "aws_lambda_function.api"},
		},
	}
	got := Apply(infra, File{})
	if got.Resources[0].MonthlyUsageQuantity != 0 {
		t.Errorf("expected no change with an empty file, got %+v", got.Resources[0])
	}
}

func TestApplyResourceWithNoAddressNeverMatchesEmptyStringKey(t *testing.T) {
	// A resource from a non-Terraform input format (own YAML/JSON,
	// CloudFormation, Pulumi) has an empty Address — must never
	// accidentally match a file entry keyed by "" either, even though (see
	// TestApplyFallsBackToNameWhenAddressIsEmpty below) it can match by Name.
	infra := model.Infrastructure{
		Resources: []model.Resource{{Type: "lambda_function", Name: ""}},
	}
	file := File{Resources: map[string]ResourceUsage{"": {MonthlyInvocations: 999}}}

	got := Apply(infra, file)
	if got.Resources[0].MonthlyUsageQuantity != 0 {
		t.Errorf("expected a resource with empty Address and empty Name to never match, got %+v", got.Resources[0])
	}
}

// TestApplyFallsBackToNameWhenAddressIsEmpty is a regression test for a bug
// where --usage overrides only ever matched Terraform's Address, so the
// feature silently did nothing for every non-Terraform input format (this
// tool's own YAML/JSON schema, CloudFormation, a CDK-synthesized template,
// a Pulumi stack export, a raw .tfstate) — confirmed live against
// own-schema-with-usage/infra.yaml: declaring 5x the default Lambda
// invocation count changed the reported price by exactly $0. Name is the
// natural fallback key for these formats since none of them have
// Terraform's count/for_each multi-instance ambiguity.
func TestApplyFallsBackToNameWhenAddressIsEmpty(t *testing.T) {
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{Type: "lambda_function", Name: "image-resizer"}, // no Address: own-schema/CFN/Pulumi/.tfstate input
		},
	}
	file := File{Resources: map[string]ResourceUsage{
		"image-resizer": {MonthlyInvocations: 5_000_000, AvgDurationMs: 250},
	}}

	got := Apply(infra, file)
	if got.Resources[0].MonthlyUsageQuantity != 5_000_000 || got.Resources[0].LambdaAvgDurationMs != 250 {
		t.Errorf("Name-matched resource = %+v, want MonthlyUsageQuantity=5000000, LambdaAvgDurationMs=250", got.Resources[0])
	}
}

// TestApplyPrefersAddressOverNameWhenBothPresent confirms Terraform input
// (which sets both Address and Name) still matches by the more specific
// Address, not accidentally falling back to Name — Address is what
// disambiguates count/for_each instances that could otherwise share a Name.
func TestApplyPrefersAddressOverNameWhenBothPresent(t *testing.T) {
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{Type: "lambda_function", Name: "api", Address: "aws_lambda_function.api[0]"},
		},
	}
	file := File{Resources: map[string]ResourceUsage{
		"aws_lambda_function.api[0]": {MonthlyInvocations: 1_000},
		"api":                        {MonthlyInvocations: 999_999_999}, // must NOT be used
	}}

	got := Apply(infra, file)
	if got.Resources[0].MonthlyUsageQuantity != 1_000 {
		t.Errorf("MonthlyUsageQuantity = %v, want 1000 (matched by Address, not the Name-keyed decoy entry)", got.Resources[0].MonthlyUsageQuantity)
	}
}

func TestMatchedAddresses(t *testing.T) {
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{Type: "lambda_function", Address: "aws_lambda_function.api"},
			{Type: "sns", Address: "aws_sns_topic.alerts"},
		},
	}
	file := File{Resources: map[string]ResourceUsage{
		"aws_lambda_function.api":   {MonthlyInvocations: 1},
		"aws_lambda_function.stale": {MonthlyInvocations: 1}, // no longer in infra
	}}

	matched := MatchedAddresses(infra, file)
	if len(matched) != 1 || !matched["aws_lambda_function.api"] {
		t.Errorf("matched = %v, want exactly {aws_lambda_function.api}", matched)
	}
}

func TestApplySetsDynamoDBOnDemandReadWriteRequestUnits(t *testing.T) {
	infra := model.Infrastructure{Resources: []model.Resource{
		{Type: "dynamodb_table", DynamoMode: "on-demand", Name: "orders"},
	}}
	file := File{Resources: map[string]ResourceUsage{
		"orders": {MonthlyDynamoReadRequestUnits: 1_000_000, MonthlyDynamoWriteRequestUnits: 250_000},
	}}

	out := Apply(infra, file)
	r := out.Resources[0]
	if r.DynamoDBOnDemandReadRequestUnits != 1_000_000 {
		t.Errorf("DynamoDBOnDemandReadRequestUnits = %v, want 1000000", r.DynamoDBOnDemandReadRequestUnits)
	}
	if r.DynamoDBOnDemandWriteRequestUnits != 250_000 {
		t.Errorf("DynamoDBOnDemandWriteRequestUnits = %v, want 250000", r.DynamoDBOnDemandWriteRequestUnits)
	}
	// MonthlyUsageQuantity (the generic field every other usage type reuses)
	// must stay untouched -- DynamoDB's two real numbers are independent
	// fields, not routed through quantity().
	if r.MonthlyUsageQuantity != 0 {
		t.Errorf("MonthlyUsageQuantity = %v, want 0 (unused for dynamodb_table)", r.MonthlyUsageQuantity)
	}
}

// TestApplySetsRound13UsageFields covers the three round-13 gap-sweep
// --usage file fields: CloudFront Origin Shield request count, S3
// replicated GB, and DynamoDB Streams read request units -- each a
// separate real AWS-billed dimension from every pre-existing field (see
// each's own model.Resource doc comment), so none should leak into
// MonthlyUsageQuantity or each other.
func TestApplySetsRound13UsageFields(t *testing.T) {
	infra := model.Infrastructure{Resources: []model.Resource{
		{Type: "cloudfront_distribution", Name: "cdn", CloudFrontOriginShieldEnabled: true},
		{Type: "s3_bucket_replication", Name: "repl", S3ReplicationTimeControlEnabled: true},
		{Type: "dynamodb_table", Name: "events", DynamoDBStreamEnabled: true},
	}}
	file := File{Resources: map[string]ResourceUsage{
		"cdn":    {MonthlyOriginShieldRequests: 5_000_000},
		"repl":   {MonthlyReplicatedGB: 750},
		"events": {MonthlyStreamReadRequestUnits: 4_000_000},
	}}

	out := Apply(infra, file)
	if got := out.Resources[0].CloudFrontOriginShieldRequests; got != 5_000_000 {
		t.Errorf("CloudFrontOriginShieldRequests = %v, want 5000000", got)
	}
	if got := out.Resources[1].S3ReplicatedGB; got != 750 {
		t.Errorf("S3ReplicatedGB = %v, want 750", got)
	}
	if got := out.Resources[2].DynamoDBStreamReadRequestUnits; got != 4_000_000 {
		t.Errorf("DynamoDBStreamReadRequestUnits = %v, want 4000000", got)
	}
	for i, r := range out.Resources {
		if r.MonthlyUsageQuantity != 0 {
			t.Errorf("Resources[%d].MonthlyUsageQuantity = %v, want 0", i, r.MonthlyUsageQuantity)
		}
	}
}
