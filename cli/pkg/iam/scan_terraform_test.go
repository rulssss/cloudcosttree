package iam

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanTerraformHCL(t *testing.T) {
	dir := t.TempDir()
	mainTf := `
resource "aws_s3_bucket" "b" {
  bucket = "my-bucket"
}

resource "aws_iam_role" "r" {
  name = "my-role"
}

module "child" {
  source = "./child"
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(mainTf), 0o644); err != nil {
		t.Fatal(err)
	}
	childDir := filepath.Join(dir, "child")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatal(err)
	}
	childTf := `
resource "aws_lambda_function" "f" {
  function_name = "my-fn"
}
`
	if err := os.WriteFile(filepath.Join(childDir, "main.tf"), []byte(childTf), 0o644); err != nil {
		t.Fatal(err)
	}

	scan, err := ScanTerraformHCL(dir)
	if err != nil {
		t.Fatalf("ScanTerraformHCL: %v", err)
	}

	for _, want := range []string{"aws_s3_bucket", "aws_iam_role", "aws_lambda_function"} {
		inst, ok := scan.Instance(want)
		if !ok {
			t.Errorf("expected resource type %q in scan result, got %v", want, scan.Instances)
			continue
		}
		if inst.Action != ActionAll {
			t.Errorf("expected %q to have ActionAll, got %v", want, inst.Action)
		}
	}
	if len(scan.Instances) != 3 {
		t.Errorf("expected exactly 3 instances (child module recursed), got %d: %v", len(scan.Instances), scan.Instances)
	}

	// literal-attribute harvest: each declared identifier must be captured
	// under its normalized key so arn.go can scope against it.
	if got := attrOf(mustInstance(t, scan, "aws_s3_bucket"), "bucket"); got != "my-bucket" {
		t.Errorf("aws_s3_bucket.bucket = %q, want %q", got, "my-bucket")
	}
	if got := attrOf(mustInstance(t, scan, "aws_iam_role"), "name"); got != "my-role" {
		t.Errorf("aws_iam_role.name = %q, want %q", got, "my-role")
	}
	if got := attrOf(mustInstance(t, scan, "aws_lambda_function"), "function_name"); got != "my-fn" {
		t.Errorf("aws_lambda_function.function_name = %q, want %q", got, "my-fn")
	}
}

// TestScanTerraformHCLSkipsInterpolatedAttrs confirms a non-literal
// identifier is left out of Attrs entirely (never guessed) — the ARN then
// falls back to "*".
func TestScanTerraformHCLSkipsInterpolatedAttrs(t *testing.T) {
	dir := t.TempDir()
	tf := `
variable "env" { type = string }

resource "aws_s3_bucket" "b" {
  bucket = "assets-${var.env}"
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(tf), 0o644); err != nil {
		t.Fatal(err)
	}
	scan, err := ScanTerraformHCL(dir)
	if err != nil {
		t.Fatalf("ScanTerraformHCL: %v", err)
	}
	inst := mustInstance(t, scan, "aws_s3_bucket")
	if got := attrOf(inst, "bucket"); got != "" {
		t.Errorf("interpolated bucket should not be captured, got %q", got)
	}
}

func TestScanTerraformPlan(t *testing.T) {
	plan := `{
		"format_version": "1.2",
		"terraform_version": "1.9.0",
		"resource_changes": [
			{
				"address": "aws_s3_bucket.b",
				"type": "aws_s3_bucket",
				"name": "b",
				"change": {"actions": ["create"], "after": {"bucket": "planned-bucket"}}
			},
			{
				"address": "aws_db_instance.old",
				"type": "aws_db_instance",
				"name": "old",
				"change": {"actions": ["delete"], "before": {"identifier": "legacy-db"}}
			},
			{
				"address": "aws_lambda_function.f",
				"type": "aws_lambda_function",
				"name": "f",
				"change": {"actions": ["update"], "after": {"function_name": "fn", "arn": "arn:aws:lambda:us-east-1:111122223333:function:fn"}}
			},
			{
				"address": "aws_iam_role.noop",
				"type": "aws_iam_role",
				"name": "noop",
				"change": {"actions": ["no-op"]}
			},
			{
				"address": "aws_instance.replace",
				"type": "aws_instance",
				"name": "replace",
				"change": {"actions": ["delete", "create"]}
			}
		]
	}`
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(path, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}

	scan, err := ScanTerraformPlan(path)
	if err != nil {
		t.Fatalf("ScanTerraformPlan: %v", err)
	}

	cases := map[string]Action{
		"aws_s3_bucket.b":       ActionCreate,
		"aws_db_instance.old":   ActionDelete,
		"aws_lambda_function.f": ActionUpdate,
		"aws_instance.replace":  ActionAll, // replace = delete+create
	}
	for key, want := range cases {
		inst, ok := scan.Instance(key)
		if !ok {
			t.Errorf("expected %q in plan scan result, got %v", key, scan.Instances)
			continue
		}
		if inst.Action != want {
			t.Errorf("%q: expected action %v, got %v", key, want, inst.Action)
		}
	}
	if _, ok := scan.Instance("aws_iam_role.noop"); ok {
		t.Errorf("expected no-op resource aws_iam_role.noop to be excluded, got %v", scan.Instances)
	}
	if len(scan.Instances) != len(cases) {
		t.Errorf("expected %d instances, got %d: %v", len(cases), len(scan.Instances), scan.Instances)
	}

	// attribute harvest from change.after / change.before
	if got := attrOf(mustInstance(t, scan, "aws_s3_bucket.b"), "bucket"); got != "planned-bucket" {
		t.Errorf("plan after.bucket = %q, want %q", got, "planned-bucket")
	}
	if got := attrOf(mustInstance(t, scan, "aws_db_instance.old"), "identifier"); got != "legacy-db" {
		t.Errorf("plan before.identifier = %q, want %q", got, "legacy-db")
	}
	if got := attrOf(mustInstance(t, scan, "aws_lambda_function.f"), "arn"); got != "arn:aws:lambda:us-east-1:111122223333:function:fn" {
		t.Errorf("plan after.arn = %q, want the resolved lambda ARN", got)
	}
}

// TestScanTerraformPlanFlattensSingleNestedBlock covers the 2026-09-14 fix:
// aws_s3control_multi_region_access_point_policy's real name lives inside a
// `details { name = ... }` block, which Terraform's plan JSON represents as
// a single-element list (a MaxItems:1 nested block resolves the same way a
// NestingSingle one would). planChangeAttrs must flatten it one level, but
// must NOT overwrite an existing top-level key, and must NOT guess when the
// list has more than one element (an unambiguous multi-block case would
// need to pick one, which isn't safe).
func TestScanTerraformPlanFlattensSingleNestedBlock(t *testing.T) {
	plan := `{
		"format_version": "1.2",
		"terraform_version": "1.9.0",
		"resource_changes": [
			{
				"address": "aws_s3control_multi_region_access_point_policy.p",
				"type": "aws_s3control_multi_region_access_point_policy",
				"name": "p",
				"change": {"actions": ["create"], "after": {"account_id": "111122223333", "details": [{"name": "my-mrap", "policy": "{}"}]}}
			},
			{
				"address": "aws_placeholder.top_level_wins",
				"type": "aws_placeholder",
				"name": "top_level_wins",
				"change": {"actions": ["create"], "after": {"name": "outer", "nested": [{"name": "inner"}]}}
			},
			{
				"address": "aws_placeholder.multi_block_stays_dropped",
				"type": "aws_placeholder",
				"name": "multi_block_stays_dropped",
				"change": {"actions": ["create"], "after": {"nested": [{"name": "a"}, {"name": "b"}]}}
			}
		]
	}`
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(path, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	scan, err := ScanTerraformPlan(path)
	if err != nil {
		t.Fatalf("ScanTerraformPlan: %v", err)
	}

	if got := attrOf(mustInstance(t, scan, "aws_s3control_multi_region_access_point_policy.p"), "name"); got != "my-mrap" {
		t.Errorf("details[0].name flattened = %q, want %q", got, "my-mrap")
	}
	if got := attrOf(mustInstance(t, scan, "aws_placeholder.top_level_wins"), "name"); got != "outer" {
		t.Errorf("a top-level key must win over a same-named nested one, got %q, want %q", got, "outer")
	}
	if got := attrOf(mustInstance(t, scan, "aws_placeholder.multi_block_stays_dropped"), "name"); got != "" {
		t.Errorf("a multi-element nested block list must stay dropped (ambiguous), got %q", got)
	}
}

// TestScanTerraformEndToEnd confirms an HCL-only scan and a plan-based scan
// of the same infra both flow through LookupInstances/Build into a usable
// policy, with the plan version correctly excluding a Delete-only
// resource's Create actions (an HCL-only scan can't tell, so it grants
// everything).
func TestScanTerraformEndToEnd(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`
resource "aws_lambda_function" "f" {
  function_name = "my-fn"
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	hclScan, err := ScanTerraformHCL(dir)
	if err != nil {
		t.Fatalf("ScanTerraformHCL: %v", err)
	}
	result := LookupInstances(hclScan.Instances)
	doc := Build(result.Actions)
	if len(doc.Statements) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(doc.Statements))
	}

	foundCreate := false
	for _, a := range doc.Statements[0].Action {
		if a == "lambda:CreateFunction" {
			foundCreate = true
		}
	}
	if !foundCreate {
		t.Errorf("expected lambda:CreateFunction in HCL-only (ActionAll) scan, got %v", doc.Statements[0].Action)
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(planPath, []byte(`{
		"format_version": "1.2",
		"resource_changes": [
			{"address": "aws_lambda_function.f", "type": "aws_lambda_function", "name": "f", "change": {"actions": ["delete"]}}
		]
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	planScan, err := ScanTerraformPlan(planPath)
	if err != nil {
		t.Fatalf("ScanTerraformPlan: %v", err)
	}
	planResult := LookupInstances(planScan.Instances)
	planDoc := Build(planResult.Actions)

	for _, a := range planDoc.Statements[0].Action {
		if a == "lambda:CreateFunction" {
			t.Errorf("delete-only plan should not grant lambda:CreateFunction, got %v", planDoc.Statements[0].Action)
		}
	}
}

func mustInstance(t *testing.T, scan ScanResult, key string) ResourceInstance {
	t.Helper()
	inst, ok := scan.Instance(key)
	if !ok {
		t.Fatalf("no instance %q in scan; have %v", key, scan.Instances)
	}
	return inst
}
