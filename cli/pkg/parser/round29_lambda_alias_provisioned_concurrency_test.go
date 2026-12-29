package parser

import "testing"

// TestLoadCloudFormationResolvesLambdaAliasProvisionedConcurrency covers
// round 29's AWS::Lambda::Alias.ProvisionedConcurrencyConfig fix. Before
// this round, cloudformation.go had no case for AWS::Lambda::Alias at all --
// the property shape hadn't been confirmed against live CloudFormation, so
// it was deliberately left unmapped rather than guessed at. Confirmed now
// against the real registry schema (schema.cloudformation.us-east-1.
// amazonaws.com/aws-lambda-alias.json):
// ProvisionedConcurrencyConfig.ProvisionedConcurrentExecutions is a real,
// required-once-present integer property. This mirrors Terraform's
// dedicated aws_lambda_provisioned_concurrency_config resource: Count
// carries ProvisionedConcurrentExecutions, and LambdaArchitecture is
// cross-referenced from the aliased AWS::Lambda::Function (via FunctionName's
// {"Ref": "..."} to that function's logical ID) declared in the same
// template.
func TestLoadCloudFormationResolvesLambdaAliasProvisionedConcurrency(t *testing.T) {
	const sample = `{
  "Resources": {
    "MyFunction": {
      "Type": "AWS::Lambda::Function",
      "Properties": {"MemorySize": 512, "Architectures": ["arm64"]}
    },
    "MyAlias": {
      "Type": "AWS::Lambda::Alias",
      "Properties": {
        "FunctionName": {"Ref": "MyFunction"},
        "FunctionVersion": "1",
        "Name": "live",
        "ProvisionedConcurrencyConfig": {"ProvisionedConcurrentExecutions": 5}
      }
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}
	found := false
	for _, r := range infra.Resources {
		if r.Type == "lambda_provisioned_concurrency_config" {
			found = true
			if r.Count != 5 {
				t.Errorf("MyAlias.Count = %d, want 5", r.Count)
			}
			if r.LambdaArchitecture != "arm64" {
				t.Errorf("MyAlias.LambdaArchitecture = %q, want \"arm64\" (cross-referenced from MyFunction)", r.LambdaArchitecture)
			}
			if r.LambdaMemoryMB != 512 {
				t.Errorf("MyAlias.LambdaMemoryMB = %d, want MyFunction's 512", r.LambdaMemoryMB)
			}
		}
	}
	if !found {
		t.Fatalf("no lambda_provisioned_concurrency_config resource found in %+v (was previously unmapped entirely)", infra.Resources)
	}
}

// TestLoadCloudFormationPlainLambdaAliasStaysLambdaAlias covers the negative
// case: an AWS::Lambda::Alias with no ProvisionedConcurrencyConfig block
// falls through to the same generic "lambda_alias" type the pre-round-29
// fallback would have produced -- still counted in total_resources
// (correctly $0: a plain alias has no real AWS charge of its own), not
// dropped from the tree entirely.
func TestLoadCloudFormationPlainLambdaAliasStaysLambdaAlias(t *testing.T) {
	const sample = `{
  "Resources": {
    "MyFunction": {"Type": "AWS::Lambda::Function", "Properties": {"MemorySize": 128}},
    "MyAlias": {
      "Type": "AWS::Lambda::Alias",
      "Properties": {"FunctionName": {"Ref": "MyFunction"}, "FunctionVersion": "1", "Name": "live"}
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	found := false
	for _, r := range infra.Resources {
		if r.Name == "MyAlias" {
			found = true
			if r.Type != "lambda_alias" || r.Count != 0 {
				t.Errorf("MyAlias = %+v, want Type=lambda_alias Count=0", r)
			}
		}
	}
	if !found {
		t.Fatalf("MyAlias missing from tree entirely: %+v", infra.Resources)
	}
}

// The memory of the function is what provisioned concurrency is billed by.
func TestNewLambdaFunctionSpec(t *testing.T) {
	for name, c := range map[string]struct {
		memoryMB int
		declared bool
		want     int
	}{
		"declared":              {1024, true, 1024},
		"not declared":          {0, false, 128},
		"declared, not a value": {0, true, 0},
	} {
		if got := newLambdaFunctionSpec(nil, c.memoryMB, c.declared).memoryMB; got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}
