package parser

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestNeedsReinit(t *testing.T) {
	positives := []string{
		`Error: Module not installed

  on main.tf line 5:
   5: module "b" {

This module is not yet installed. Run "terraform init" to install all modules required by this configuration.`,
		"Error: Required plugins are not installed",
		"Error: Inconsistent dependency lock file",
		"Error: Module source has changed",
		"Error: Module version requirements have changed",
	}
	for _, msg := range positives {
		if !needsReinit(errors.New(msg)) {
			t.Errorf("needsReinit(%q) = false, want true", msg)
		}
	}
	negatives := []string{
		`Error: Backend initialization required, please run "terraform init"`,
		"Error: No valid credential sources found",
		"api error InvalidClientTokenId: The security token included in the request is invalid.",
	}
	for _, msg := range negatives {
		if needsReinit(errors.New(msg)) {
			t.Errorf("needsReinit(%q) = true, want false", msg)
		}
	}
	if needsReinit(nil) {
		t.Error("needsReinit(nil) = true")
	}
}

// TestPlanReinitializesStaleTerraformDir is opt-in via
// CCT_TERRAFORM_LIVE_TEST=1 and fully offline (local modules and the
// built-in terraform_data resource, no provider download). It pins the
// "stale .terraform" case: init ran once, then a module call was added, so
// ".terraform" exists but no longer matches the configuration. Before the
// fix every later plan failed with "Module not installed" forever.
func TestPlanReinitializesStaleTerraformDir(t *testing.T) {
	if os.Getenv("CCT_TERRAFORM_LIVE_TEST") == "" {
		t.Skip("set CCT_TERRAFORM_LIVE_TEST=1 to run the live terraform re-init test")
	}
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("no terraform binary in PATH")
	}

	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("mod/main.tf", "resource \"terraform_data\" \"x\" {}\n")
	write("main.tf", "module \"a\" {\n  source = \"./mod\"\n}\n")

	if err := ensureTerraformInitialized(dir); err != nil {
		t.Fatalf("first init: %v", err)
	}

	// A module call added after the first init: .terraform now exists but
	// doesn't know module "b", so ensureTerraformInitialized skips init.
	write("main.tf", "module \"a\" {\n  source = \"./mod\"\n}\n\nmodule \"b\" {\n  source = \"./mod\"\n}\n")
	if err := ensureTerraformInitialized(dir); err != nil {
		t.Fatalf("second ensure: %v", err)
	}

	if err := runTerraformPlan(dir, "tfplan", false); err != nil {
		t.Fatalf("plan with a stale .terraform did not recover: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tfplan")); err != nil {
		t.Fatalf("plan file not written: %v", err)
	}
}
