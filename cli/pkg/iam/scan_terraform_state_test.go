package iam

import (
	"os"
	"path/filepath"
	"testing"
)

// TestScanTerraformStateRaw covers the raw terraform.tfstate shape — the
// file Terraform itself writes locally, or `terraform state pull > f.json`
// for a remote backend. A managed resource's real, already-resolved
// attributes (including a resolved arn/id AWS assigned on apply) come
// through; a data source is skipped.
func TestScanTerraformStateRaw(t *testing.T) {
	state := `{
		"version": 4,
		"terraform_version": "1.9.0",
		"resources": [
			{
				"mode": "managed",
				"type": "aws_instance",
				"name": "web",
				"instances": [
					{"attributes": {"id": "i-0123456789abcdef0", "arn": "arn:aws:ec2:us-east-1:111122223333:instance/i-0123456789abcdef0", "instance_type": "t3.micro"}}
				]
			},
			{
				"mode": "managed",
				"type": "aws_s3_bucket",
				"name": "assets",
				"instances": [
					{"attributes": {"id": "cct-demo-assets", "bucket": "cct-demo-assets"}}
				]
			},
			{
				"mode": "data",
				"type": "aws_ami",
				"name": "latest",
				"instances": [
					{"attributes": {"id": "ami-0123456789abcdef0"}}
				]
			}
		]
	}`
	path := filepath.Join(t.TempDir(), "terraform.tfstate")
	if err := os.WriteFile(path, []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}

	scan, err := ScanTerraformState(path)
	if err != nil {
		t.Fatalf("ScanTerraformState: %v", err)
	}
	// 2 managed instances + the data source, which the deployer reads on
	// every plan/apply (it used to be skipped: the 2026-12-02 bug).
	if len(scan.Instances) != 3 {
		t.Fatalf("expected 2 managed instances + 1 data source, got %d: %v", len(scan.Instances), scan.Instances)
	}
	if ds := dataSources(scan); len(ds) != 1 || ds[0] != "aws_ami.latest" {
		t.Errorf("data sources = %v, want [aws_ami.latest]", ds)
	}

	inst := mustInstance(t, scan, "aws_instance.web")
	if inst.Action != ActionAll {
		t.Errorf("expected ActionAll, got %v", inst.Action)
	}
	if got := attrOf(inst, "arn"); got != "arn:aws:ec2:us-east-1:111122223333:instance/i-0123456789abcdef0" {
		t.Errorf("state's resolved arn = %q, want the real instance ARN", got)
	}

	bucket := mustInstance(t, scan, "aws_s3_bucket.assets")
	if got := attrOf(bucket, "bucket"); got != "cct-demo-assets" {
		t.Errorf("bucket attr = %q, want %q", got, "cct-demo-assets")
	}
}

// TestScanTerraformStateShowJSON covers `terraform show -json` run with NO
// plan argument — the CURRENT state, structurally distinct from a plan
// (which has resource_changes) even though both nest under "values".
func TestScanTerraformStateShowJSON(t *testing.T) {
	state := `{
		"format_version": "1.2",
		"terraform_version": "1.9.0",
		"values": {
			"root_module": {
				"resources": [
					{"address": "aws_lambda_function.api", "mode": "managed", "type": "aws_lambda_function", "name": "api", "values": {"function_name": "cct-demo-api", "arn": "arn:aws:lambda:us-east-1:111122223333:function:cct-demo-api"}}
				],
				"child_modules": [
					{
						"address": "module.network",
						"resources": [
							{"address": "module.network.aws_vpc.main", "mode": "managed", "type": "aws_vpc", "name": "main", "values": {"id": "vpc-0123456789abcdef0", "cidr_block": "10.0.0.0/16"}}
						]
					}
				]
			}
		}
	}`
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}

	scan, err := ScanTerraformState(path)
	if err != nil {
		t.Fatalf("ScanTerraformState: %v", err)
	}
	if len(scan.Instances) != 2 {
		t.Fatalf("expected 2 instances (root + child module), got %d: %v", len(scan.Instances), scan.Instances)
	}

	fn := mustInstance(t, scan, "aws_lambda_function.api")
	if got := attrOf(fn, "arn"); got != "arn:aws:lambda:us-east-1:111122223333:function:cct-demo-api" {
		t.Errorf("lambda arn = %q, want the resolved function ARN", got)
	}

	vpc := mustInstance(t, scan, "aws_vpc.main")
	if got := attrOf(vpc, "id"); got != "vpc-0123456789abcdef0" {
		t.Errorf("vpc id (from a child module) = %q, want the real vpc id", got)
	}
}

// TestScanTerraformStateRejectsOtherFormats confirms a CloudFormation
// template or Pulumi export don't get misread as a state file.
func TestScanTerraformStateRejectsOtherFormats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-a-state.json")
	if err := os.WriteFile(path, []byte(`{"Resources": {"Foo": {"Type": "AWS::S3::Bucket"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ScanTerraformState(path); err == nil {
		t.Error("expected an error for a CloudFormation template passed as a state file")
	}
}
