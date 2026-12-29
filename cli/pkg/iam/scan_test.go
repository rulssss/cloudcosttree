package iam

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing temp fixture: %v", err)
	}
	return path
}

func TestScanCloudFormation(t *testing.T) {
	tmpl := `{
		"Resources": {
			"MyBucket": {"Type": "AWS::S3::Bucket", "Properties": {"BucketName": "cfn-bucket"}},
			"MyRole": {"Type": "AWS::IAM::Role", "Properties": {"RoleName": "cfn-role"}},
			"MyFunc": {"Type": "AWS::Lambda::Function", "Properties": {"FunctionName": "cfn-fn", "Role": {"Fn::GetAtt": ["MyRole", "Arn"]}}},
			"MyWeirdThing": {"Type": "AWS::SomeService::NotMapped", "Properties": {}}
		}
	}`
	path := writeTempFile(t, "template.json", tmpl)

	scan, err := ScanCloudFormation(path)
	if err != nil {
		t.Fatalf("ScanCloudFormation: %v", err)
	}

	wantTypes := []string{"aws_s3_bucket", "aws_iam_role", "aws_lambda_function"}
	for _, want := range wantTypes {
		if !scan.HasType(want) {
			t.Errorf("expected resource type %q in scan result, got %v", want, scan.Instances)
		}
	}
	if len(scan.Instances) != len(wantTypes) {
		t.Errorf("expected %d instances, got %d: %v", len(wantTypes), len(scan.Instances), scan.Instances)
	}

	if len(scan.Unmapped) != 1 || scan.Unmapped[0] != "AWS::SomeService::NotMapped" {
		t.Errorf("expected unmapped = [AWS::SomeService::NotMapped], got %v", scan.Unmapped)
	}

	// literal Properties captured; intrinsic-function property dropped.
	if got := attrOf(mustInstance(t, scan, "aws_s3_bucket"), "bucketname"); got != "cfn-bucket" {
		t.Errorf("BucketName = %q, want %q", got, "cfn-bucket")
	}
	if got := attrOf(mustInstance(t, scan, "aws_lambda_function"), "functionname"); got != "cfn-fn" {
		t.Errorf("FunctionName = %q, want %q", got, "cfn-fn")
	}
	if got := attrOf(mustInstance(t, scan, "aws_lambda_function"), "role"); got != "" {
		t.Errorf("Fn::GetAtt Role should be dropped, got %q", got)
	}
}

// TestScanCloudFormationFlattensNestedLiteralBlock covers the 2026-09-14
// fix: AWS::Budgets::Budget's real budget name lives inside a nested
// "Budget": {"BudgetName": ...} block. cfnLiteralProps must flatten a
// genuine literal nested block one level, but must NOT flatten (or
// misinterpret) an intrinsic-function object like {"Fn::GetAtt": [...]}
// even though it's the same JSON object shape, and must NOT overwrite an
// existing top-level property with a same-named nested one.
func TestScanCloudFormationFlattensNestedLiteralBlock(t *testing.T) {
	tmpl := `{
		"Resources": {
			"MyBudget": {"Type": "AWS::Budgets::Budget", "Properties": {"Budget": {"BudgetName": "monthly-cap", "BudgetType": "COST"}}},
			"MyFunc": {"Type": "AWS::Lambda::Function", "Properties": {"FunctionName": "cfn-fn", "Role": {"Fn::GetAtt": ["MyRole", "Arn"]}}},
			"SingleBlockList": {"Type": "AWS::S3::MultiRegionAccessPointPolicy", "Properties": {"Details": [{"Name": "single-item-list-flattens"}]}}
		}
	}`
	path := writeTempFile(t, "template.json", tmpl)

	scan, err := ScanCloudFormation(path)
	if err != nil {
		t.Fatalf("ScanCloudFormation: %v", err)
	}

	if got := attrOf(mustInstance(t, scan, "aws_budgets_budget"), "budgetname"); got != "monthly-cap" {
		t.Errorf("nested Budget.BudgetName flattened = %q, want %q", got, "monthly-cap")
	}
	if got := attrOf(mustInstance(t, scan, "aws_lambda_function"), "role"); got != "" {
		t.Errorf("Fn::GetAtt must still be dropped, not misread as a literal block, got %q", got)
	}
	if got := attrOf(mustInstance(t, scan, "aws_s3control_multi_region_access_point_policy"), "name"); got != "single-item-list-flattens" {
		t.Errorf("a single-element array of one literal block must flatten too, got %q", got)
	}
}

func TestScanCloudFormationSecurityGroupRuleBothDirections(t *testing.T) {
	tmpl := `{
		"Resources": {
			"Ingress": {"Type": "AWS::EC2::SecurityGroupIngress", "Properties": {}},
			"Egress": {"Type": "AWS::EC2::SecurityGroupEgress", "Properties": {}}
		}
	}`
	path := writeTempFile(t, "sg.json", tmpl)

	scan, err := ScanCloudFormation(path)
	if err != nil {
		t.Fatalf("ScanCloudFormation: %v", err)
	}
	if len(scan.Unmapped) != 0 {
		t.Errorf("expected no unmapped types, got %v", scan.Unmapped)
	}
	if !scan.HasType("aws_security_group_rule") {
		t.Errorf("expected both Ingress and Egress to map to aws_security_group_rule, got %v", scan.Instances)
	}
	if len(scan.Instances) != 2 {
		t.Errorf("expected 2 instances (one per rule block), got %d", len(scan.Instances))
	}
}

func TestScanPulumi(t *testing.T) {
	export := `{
		"deployment": {
			"resources": [
				{"urn": "urn:pulumi:dev::proj::aws:s3/bucket:Bucket::mybucket", "type": "aws:s3/bucket:Bucket", "custom": true, "inputs": {"bucket": "pulumi-bucket"}, "outputs": {"arn": "arn:aws:s3:::pulumi-bucket"}},
				{"urn": "urn:pulumi:dev::proj::aws:iam/role:Role::myrole", "type": "aws:iam/role:Role", "custom": true, "outputs": {"name": "pulumi-role"}},
				{"urn": "urn:pulumi:dev::proj::pulumi:pulumi:Stack::proj-dev", "type": "pulumi:pulumi:Stack", "custom": false},
				{"urn": "urn:pulumi:dev::proj::custom:weird:Thing::x", "type": "custom:weird:Thing", "custom": true}
			]
		}
	}`
	path := writeTempFile(t, "export.json", export)

	scan, err := ScanPulumi(path)
	if err != nil {
		t.Fatalf("ScanPulumi: %v", err)
	}

	if !scan.HasType("aws_s3_bucket") || !scan.HasType("aws_iam_role") {
		t.Errorf("expected aws_s3_bucket and aws_iam_role, got %v", scan.Instances)
	}
	if len(scan.Instances) != 2 {
		t.Errorf("expected exactly 2 instances (component resource skipped), got %d: %v", len(scan.Instances), scan.Instances)
	}
	if len(scan.Unmapped) != 1 || scan.Unmapped[0] != "custom:weird:Thing" {
		t.Errorf("expected unmapped = [custom:weird:Thing], got %v", scan.Unmapped)
	}

	// outputs.arn is the best-case scoping input.
	if got := attrOf(mustInstance(t, scan, "aws_s3_bucket"), "arn"); got != "arn:aws:s3:::pulumi-bucket" {
		t.Errorf("pulumi outputs.arn = %q, want the resolved bucket ARN", got)
	}
	if got := mustInstance(t, scan, "aws_s3_bucket").Name; got != "mybucket" {
		t.Errorf("pulumi resource name = %q, want %q", got, "mybucket")
	}
}

// TestScanToPolicyEndToEnd exercises the full pipeline a real CLI command
// would use: scan a template -> LookupInstances -> Build a policy document,
// for both CloudFormation and Pulumi input, confirming both converge on the
// same policy (same underlying infra, different formats).
func TestScanToPolicyEndToEnd(t *testing.T) {
	cfnTmpl := `{
		"Resources": {
			"Fn": {"Type": "AWS::Lambda::Function", "Properties": {"Role": {"Fn::GetAtt": ["Role", "Arn"]}}},
			"Role": {"Type": "AWS::IAM::Role", "Properties": {}}
		}
	}`
	cfnPath := writeTempFile(t, "cfn.json", cfnTmpl)

	pulumiExport := `{
		"deployment": {
			"resources": [
				{"urn": "urn:pulumi:dev::proj::aws:lambda/function:Function::fn", "type": "aws:lambda/function:Function", "custom": true, "inputs": {"role": "arn:aws:iam::111122223333:role/r"}},
				{"urn": "urn:pulumi:dev::proj::aws:iam/role:Role::role", "type": "aws:iam/role:Role", "custom": true}
			]
		}
	}`
	pulumiPath := writeTempFile(t, "pulumi.json", pulumiExport)

	cfnScan, err := ScanCloudFormation(cfnPath)
	if err != nil {
		t.Fatalf("ScanCloudFormation: %v", err)
	}
	pulumiScan, err := ScanPulumi(pulumiPath)
	if err != nil {
		t.Fatalf("ScanPulumi: %v", err)
	}

	cfnResult := LookupInstances(cfnScan.Instances)
	pulumiResult := LookupInstances(pulumiScan.Instances)

	sort.Strings(cfnResult.Actions)
	sort.Strings(pulumiResult.Actions)

	if len(cfnResult.Actions) == 0 {
		t.Fatal("expected non-empty action list from CFN scan")
	}
	if len(cfnResult.Actions) != len(pulumiResult.Actions) {
		t.Fatalf("CFN and Pulumi scans of equivalent infra produced different action counts:\nCFN: %v\nPulumi: %v", cfnResult.Actions, pulumiResult.Actions)
	}
	for i := range cfnResult.Actions {
		if cfnResult.Actions[i] != pulumiResult.Actions[i] {
			t.Fatalf("CFN and Pulumi scans diverged at action %d: %q vs %q", i, cfnResult.Actions[i], pulumiResult.Actions[i])
		}
	}

	doc := Build(cfnResult.Actions)
	if doc.Version != "2012-10-17" {
		t.Errorf("unexpected policy version %q", doc.Version)
	}
	if len(doc.Statements) != 1 || !doc.Statements[0].Resource.isWildcard() {
		t.Errorf("unexpected policy statement shape: %+v", doc.Statements)
	}

	foundPassRole := false
	for _, a := range doc.Statements[0].Action {
		if a == "iam:PassRole" {
			foundPassRole = true
		}
	}
	if !foundPassRole {
		t.Errorf("expected iam:PassRole (aws_lambda_function needs it to attach the IAM role) in %v", doc.Statements[0].Action)
	}
}
