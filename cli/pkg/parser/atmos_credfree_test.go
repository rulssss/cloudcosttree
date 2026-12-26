package parser

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestAtmosCredentialFreeRetryLive: Atmos stacks whose plans can't
// authenticate get the credential-free retry and plan live against the
// mock, instead of the static scan. The dev stack sets its profile, an
// allowed account and a role to assume in the stack's `providers` section
// (prod has none, in the same component folder), which Atmos writes to
// providers_override.tf.json: the retry's override has to win over it.
// Opt-in (CCT_ATMOS_LIVE_TEST=1): it runs the real atmos binary and
// downloads the AWS provider.
func TestAtmosCredentialFreeRetryLive(t *testing.T) {
	if os.Getenv("CCT_ATMOS_LIVE_TEST") == "" {
		t.Skip("set CCT_ATMOS_LIVE_TEST=1 to run the live atmos end-to-end test")
	}
	if _, err := exec.LookPath("atmos"); err != nil {
		t.Skip("no atmos binary in PATH")
	}
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("no terraform binary in PATH")
	}
	withoutAWSCredentials(t)
	t.Setenv("ATMOS_TELEMETRY_ENABLED", "false")

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "atmos.yaml"), `
base_path: "."
components:
  terraform:
    base_path: "components/terraform"
    apply_auto_approve: false
    deploy_run_init: true
    init_run_reconfigure: true
    auto_generate_backend_file: false
stacks:
  base_path: "stacks"
  included_paths: ["**/*"]
  name_pattern: "{stage}"
`)
	module := strings.Replace(credentialFreeTerragruntModule, `variable "instance_type"`, `provider "aws" {
  region = "us-east-1"
}
variable "instance_type"`, 1)
	writeFile(t, filepath.Join(dir, "components/terraform/web/main.tf"), module)
	writeFile(t, filepath.Join(dir, "stacks/dev.yaml"), `
vars:
  stage: dev
components:
  terraform:
    web:
      providers:
        aws:
          profile: cloudcosttree-test-missing-profile
          allowed_account_ids: ["111111111111"]
          assume_role:
            role_arn: arn:aws:iam::111111111111:role/deploy
      vars:
        instance_type: t3.medium
`)
	writeFile(t, filepath.Join(dir, "stacks/prod.yaml"), `
vars:
  stage: prod
components:
  terraform:
    web:
      vars:
        instance_type: m5.large
`)

	TakeStandInData()
	TakeCredentialFallbackNotice()
	infra, err := LoadInfrastructure(dir, "")
	if err != nil {
		t.Fatalf("LoadInfrastructure: %v", err)
	}
	got := instancesByStack(infra.Resources)
	if got["dev/web"]["t3.medium"] != 2 || got["prod/web"]["m5.large"] != 2 {
		t.Fatalf("instances = %v, want 2 t3.medium in dev/web and 2 m5.large in prod/web (the live plan's count)", got)
	}
	if TakeStandInData().Notice == "" {
		t.Error("no stand-in notice: the lookups were not answered by the mock")
	}
	if TakeCredentialFallbackNotice() == "" {
		t.Error("no credential-fallback notice")
	}
	assertNoCredentialFreeOverrideLeft(t, dir)
	if _, err := os.Stat(filepath.Join(dir, "components/terraform/web", atmosPlanFile)); !os.IsNotExist(err) {
		t.Errorf("plan file left in the component folder (%v)", err)
	}
}
