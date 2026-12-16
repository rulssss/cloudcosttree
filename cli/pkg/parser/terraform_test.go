package parser

import (
	"os"
	"path/filepath"
	"testing"
)

// terraformDataFixtureDir writes a minimal, offline Terraform root using
// only the built-in terraform_data resource (Terraform core since 1.4, no
// provider plugin download needed) — real `terraform init`/`plan`/`show`
// calls against it are fast and hermetic, unlike every other fixture in
// this package's test suite, which would need a real cloud provider.
// Skips the test if terraform isn't installed, matching this package's
// production behavior (loadTerraformInfrastructure itself degrades the
// same way via exec.LookPath).
//
// terraform_data isn't a resource type this AWS-only tool prices, so
// buildTerraformInfrastructure always rejects a plan containing only one
// with "terraform plan contains no supported resources" — every test below
// that uses this fixture is written around that real, deterministic error
// rather than needing a real AWS provider (network + credentials) just to
// reach a successful build.
func terraformDataFixtureDir(t *testing.T) string {
	t.Helper()
	if _, err := ResolveTFBinary(t.TempDir()); err != nil {
		t.Skipf("no terraform/tofu binary, skipping real-plan test: %v", err)
	}

	dir := t.TempDir()
	const config = `resource "terraform_data" "test" {
  input = "hello"
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(config), 0o644); err != nil {
		t.Fatalf("write main.tf: %v", err)
	}
	return dir
}

func TestLoadTerraformInfrastructureKeepingPlanRetainsPlanEvenOnADownstreamError(t *testing.T) {
	dir := terraformDataFixtureDir(t)

	_, planFile, cleanup, err := LoadTerraformInfrastructureKeepingPlan(dir)
	if err == nil {
		t.Fatal("expected the terraform_data-only fixture to fail buildTerraformInfrastructure's supported-resource check, got nil error")
	}
	if planFile == "" {
		t.Fatal("expected a non-empty plan file path even though the overall call errored — the plan itself was saved successfully before that later failure")
	}
	if _, statErr := os.Stat(planFile); statErr != nil {
		t.Fatalf("plan file %s should still exist before cleanup: %v", planFile, statErr)
	}

	cleanup()

	if _, statErr := os.Stat(planFile); !os.IsNotExist(statErr) {
		t.Errorf("plan file %s should be removed after cleanup, stat err = %v", planFile, statErr)
	}
}

func TestLoadTerraformInfrastructureCleansUpPlanAutomaticallyEvenOnError(t *testing.T) {
	dir := terraformDataFixtureDir(t)

	_, err := loadTerraformInfrastructure(dir)
	if err == nil {
		t.Fatal("expected the terraform_data-only fixture to fail, got nil error")
	}

	if _, statErr := os.Stat(filepath.Join(dir, "tfplan")); !os.IsNotExist(statErr) {
		t.Errorf("plan file should have been cleaned up automatically despite the error, stat err = %v", statErr)
	}
}

func TestEnsureTerraformInitializedRunsInitWhenNotYetInitialized(t *testing.T) {
	dir := terraformDataFixtureDir(t)

	if err := ensureTerraformInitialized(dir, testTFBinary(t, dir)); err != nil {
		t.Fatalf("ensureTerraformInitialized on a fresh directory: %v", err)
	}
}

// TestEnsureTerraformInitializedSkipsReinitWhenAlreadyInitialized is the
// regression guard for the dead-branch bug: both arms of the original
// ensureTerraformInitialized used to call "terraform init" unconditionally,
// so a directory that already had ".terraform" was silently re-initialized
// on every call anyway. main.tf here declares a syntactically invalid
// provider source — real "terraform init" fails on it instantly and
// deterministically (a client-side validation error, no network call
// involved) — so if the fixed function still tried to re-init despite
// ".terraform" already existing, this test fails loudly instead of passing
// either way.
func TestEnsureTerraformInitializedSkipsReinitWhenAlreadyInitialized(t *testing.T) {
	if _, err := ResolveTFBinary(t.TempDir()); err != nil {
		t.Skipf("no terraform/tofu binary, skipping real-plan test: %v", err)
	}
	dir := t.TempDir()

	const config = `terraform {
  required_providers {
    bogus = {
      source = "not a valid source!!"
    }
  }
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(config), 0o644); err != nil {
		t.Fatalf("write main.tf: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".terraform"), 0o755); err != nil {
		t.Fatalf("mkdir .terraform: %v", err)
	}

	if err := ensureTerraformInitialized(dir, testTFBinary(t, dir)); err != nil {
		t.Errorf("expected ensureTerraformInitialized to skip re-init (and never hit the real init failure this config would cause), got: %v", err)
	}
}
