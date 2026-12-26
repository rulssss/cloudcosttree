package parser

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// forceTerragruntStaticMode makes exec.LookPath("terragrunt") fail for the
// duration of the test, so loadTerragruntInfrastructure takes its
// credential-free static branch deterministically — whether or not a
// `terragrunt` binary happens to be installed on the machine running the
// tests. The static path never shells out to anything, so an empty PATH is
// safe for it.
func forceTerragruntStaticMode(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", "")
}

func TestParseTerragruntVersion(t *testing.T) {
	cases := []struct {
		in           string
		major, minor int
		ok           bool
	}{
		{"terragrunt version 1.1.4", 1, 1, true},
		{"terragrunt version v0.67.4", 0, 67, true},
		{"terragrunt version 0.73.0\n", 0, 73, true},
		{"v0.55.1", 0, 55, true},
		{"terragrunt version DEV", 0, 0, false},
		{"", 0, 0, false},
	}
	for _, c := range cases {
		major, minor, ok := parseTerragruntVersion(c.in)
		if ok != c.ok || (ok && (major != c.major || minor != c.minor)) {
			t.Errorf("parseTerragruntVersion(%q) = %d,%d,%v; want %d,%d,%v",
				c.in, major, minor, ok, c.major, c.minor, c.ok)
		}
	}
}

func TestTerragruntCLIArgSpellings(t *testing.T) {
	joinNew := strings.Join(terragruntCLI{redesigned: true}.runAllPlanArgs(), " ")
	if joinNew != "run --all plan --non-interactive -- -out=tfplan.binary -input=false -no-color" {
		t.Errorf("redesigned plan args = %q", joinNew)
	}
	joinNewShow := strings.Join(terragruntCLI{redesigned: true}.showJSONArgs(), " ")
	if joinNewShow != "show -json tfplan.binary --non-interactive" {
		t.Errorf("redesigned show args = %q", joinNewShow)
	}

	joinOld := strings.Join(terragruntCLI{redesigned: false}.runAllPlanArgs(), " ")
	if joinOld != "run-all plan --terragrunt-non-interactive -out=tfplan.binary -input=false -no-color" {
		t.Errorf("legacy plan args = %q", joinOld)
	}
	joinOldShow := strings.Join(terragruntCLI{redesigned: false}.showJSONArgs(), " ")
	if joinOldShow != "show -json tfplan.binary --terragrunt-non-interactive" {
		t.Errorf("legacy show args = %q", joinOldShow)
	}
}

// A parent terragrunt.hcl that isn't a unit is skipped with the flag each
// spelling knows, before `--` in the redesigned one.
func TestTerragruntCLIExcludeDirs(t *testing.T) {
	dirs := []string{"/repo/live", "/repo/live/eu"}
	joinNew := strings.Join(terragruntCLI{redesigned: true, excludeDirs: dirs}.runAllPlanArgs("-refresh=false"), " ")
	if want := "run --all plan --non-interactive --queue-exclude-dir /repo/live --queue-exclude-dir /repo/live/eu -- -out=tfplan.binary -input=false -no-color -refresh=false"; joinNew != want {
		t.Errorf("redesigned plan args = %q, want %q", joinNew, want)
	}
	joinOld := strings.Join(terragruntCLI{redesigned: false, excludeDirs: dirs}.runAllPlanArgs(), " ")
	if want := "run-all plan --terragrunt-non-interactive --terragrunt-exclude-dir /repo/live --terragrunt-exclude-dir /repo/live/eu -out=tfplan.binary -input=false -no-color"; joinOld != want {
		t.Errorf("legacy plan args = %q, want %q", joinOld, want)
	}
}

// TestLoadInfrastructure_TerragruntLivePlan exercises the real live path end
// to end against whatever `terragrunt` is installed. Opt-in via
// CCT_TERRAGRUNT_LIVE_TEST=1 — it runs a real `terragrunt run --all plan`,
// which downloads the AWS provider (~40-60s) and so is too slow for the
// default `go test ./...` on a machine that happens to have terragrunt. The
// fixture generates its own local backend + a fake-credential aws provider
// so `plan` needs no AWS account, and points two units at one in-tree
// module.
func TestLoadInfrastructure_TerragruntLivePlan(t *testing.T) {
	if os.Getenv("CCT_TERRAGRUNT_LIVE_TEST") == "" {
		t.Skip("set CCT_TERRAGRUNT_LIVE_TEST=1 to run the live terragrunt end-to-end test")
	}
	if _, err := exec.LookPath("terragrunt"); err != nil {
		t.Skip("no terragrunt binary in PATH")
	}
	_, tfErr := exec.LookPath("terraform")
	_, tofuErr := exec.LookPath("tofu")
	if tfErr != nil && tofuErr != nil {
		t.Skip("no terraform/tofu binary in PATH")
	}

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "root.hcl"), `
remote_state {
  backend = "local"
  generate = {
    path      = "backend.tf"
    if_exists = "overwrite_terragrunt"
  }
  config = { path = "terraform.tfstate" }
}

generate "provider" {
  path      = "provider.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<PROV
provider "aws" {
  region                      = "us-east-1"
  access_key                  = "fake"
  secret_key                  = "fake"
  skip_credentials_validation = true
  skip_metadata_api_check     = true
  skip_requesting_account_id  = true
}
PROV
}
`)
	writeFile(t, filepath.Join(dir, "modules/s3/main.tf"), `
variable "name" { type = string }
resource "aws_s3_bucket" "b" { bucket = var.name }
`)
	writeFile(t, filepath.Join(dir, "live/dev/terragrunt.hcl"), `
include "root" { path = find_in_parent_folders("root.hcl") }
terraform { source = "../../modules/s3" }
inputs = { name = "dev-bkt" }
`)
	writeFile(t, filepath.Join(dir, "live/prod/terragrunt.hcl"), `
include "root" { path = find_in_parent_folders("root.hcl") }
terraform { source = "../../modules/s3" }
inputs = { name = "prod-bkt" }
`)
	// A parent config with no .tf and no generate block: run --all would
	// run it as a unit and fail ("Did not find any Terraform files")
	// unless it's excluded.
	writeFile(t, filepath.Join(dir, "live/terragrunt.hcl"), `
inputs = { team = "platform" }
`)
	// A unit with no terraform.source: Terragrunt plans its own .tf.
	writeFile(t, filepath.Join(dir, "live/inplace/terragrunt.hcl"), `
include "root" { path = find_in_parent_folders("root.hcl") }
inputs = { name = "inplace-bkt" }
`)
	writeFile(t, filepath.Join(dir, "live/inplace/main.tf"), `
variable "name" { type = string }
resource "aws_s3_bucket" "b" { bucket = var.name }
`)

	infra, err := LoadInfrastructure(dir, "")
	if err != nil {
		t.Fatalf("LoadInfrastructure (live terragrunt): %v", err)
	}

	byUnit := map[string]int{}
	for _, r := range flattenResources(infra.Resources) {
		if r.Type == "s3" || r.Type == "s3_bucket" {
			byUnit[r.StackPath]++
		}
	}
	for _, want := range []string{"live/dev", "live/inplace", "live/prod"} {
		if byUnit[want] == 0 {
			t.Errorf("live plan: missing an S3 bucket for unit %q (got %v)", want, byUnit)
		}
	}
}
