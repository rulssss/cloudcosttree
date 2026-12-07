package parser

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCredentialFreeFallbackAnalyzesAlreadyDeployedInfra is opt-in via
// CCT_TERRAFORM_LIVE_TEST=1: it runs a real `terraform init` + `plan` (the
// AWS provider is downloaded once, or reused from TF_PLUGIN_CACHE_DIR).
//
// It pins the already-deployed case of the credential-free fallback: a
// root module whose state already holds a managed resource. A normal plan
// refreshes that resource with a real Describe* call, which with the
// fallback's throwaway keys fails with AuthFailure, so before
// -refresh=false the fallback failed for exactly the "infra is already
// applied and I have no credentials at hand" case (and blamed data
// sources in its message). Reproduced live with an aws_nat_gateway state.
func TestCredentialFreeFallbackAnalyzesAlreadyDeployedInfra(t *testing.T) {
	if os.Getenv("CCT_TERRAFORM_LIVE_TEST") == "" {
		t.Skip("set CCT_TERRAFORM_LIVE_TEST=1 to run the live terraform credential-free test")
	}
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("no terraform binary in PATH")
	}

	dir := t.TempDir()
	mainTF := `provider "aws" {
  region = "us-east-1"
}

resource "aws_nat_gateway" "n" {
  allocation_id = "eipalloc-0123"
  subnet_id     = "subnet-0123"
}
`
	state := `{"version":4,"terraform_version":"1.6.0","serial":1,"lineage":"6b3c1d1e-0000-0000-0000-000000000001","outputs":{},"resources":[{"mode":"managed","type":"aws_nat_gateway","name":"n","provider":"provider[\"registry.terraform.io/hashicorp/aws\"]","instances":[{"schema_version":0,"attributes":{"id":"nat-0123456789abcdef0","allocation_id":"eipalloc-0123","subnet_id":"subnet-0123","connectivity_type":"public","tags":{},"tags_all":{}}}]}],"check_results":null}`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(mainTF), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "terraform.tfstate"), []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}

	// No usable AWS credentials of any kind.
	for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_PROFILE", "AWS_DEFAULT_PROFILE"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", os.DevNull)
	t.Setenv("AWS_CONFIG_FILE", os.DevNull)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")

	infra, err := loadTerraformInfrastructure(dir)
	if err != nil {
		t.Fatalf("credential-free analysis of already-deployed infra failed: %v", err)
	}
	found := false
	for _, r := range infra.Resources {
		if r.Address == "aws_nat_gateway.n" {
			found = true
		}
	}
	if !found {
		t.Errorf("deployed aws_nat_gateway.n missing from the credential-free analysis: %+v", infra.Resources)
	}
	if notice := TakeCredentialFallbackNotice(); notice == "" {
		t.Errorf("expected the credential-free fallback to have been used (notice set)")
	}
}
