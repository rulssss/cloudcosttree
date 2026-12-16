package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testTFBinary resolves the binary a real-plan test runs with, skipping
// the test when neither terraform nor tofu is installed.
func testTFBinary(t *testing.T, dir string) TFBinary {
	t.Helper()
	bin, err := ResolveTFBinary(dir)
	if err != nil {
		t.Skipf("no terraform/tofu binary: %v", err)
	}
	return bin
}

// fakePATH points PATH at a fresh directory holding an executable stub for
// each of names, and clears CLOUDCOSTTREE_TF_BINARY. It returns the
// directory.
func fakePATH(t *testing.T, names ...string) string {
	t.Helper()
	bin := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(bin, n), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv(TFBinaryEnv, "")
	return bin
}

func TestResolveTFBinary(t *testing.T) {
	plainDir := func(t *testing.T) string {
		d := t.TempDir()
		writeFile(t, filepath.Join(d, "main.tf"), "")
		return d
	}
	tofuFileDir := func(t *testing.T) string {
		d := plainDir(t)
		writeFile(t, filepath.Join(d, "extra.tofu"), "")
		return d
	}
	tofuLockDir := func(t *testing.T) string {
		d := plainDir(t)
		writeFile(t, filepath.Join(d, ".terraform.lock.hcl"), `provider "registry.opentofu.org/hashicorp/aws" {}`)
		return d
	}
	terraformLockDir := func(t *testing.T) string {
		d := plainDir(t)
		writeFile(t, filepath.Join(d, ".terraform.lock.hcl"), `provider "registry.terraform.io/hashicorp/aws" {}`)
		return d
	}
	tofuModuleDir := func(t *testing.T) string {
		d := t.TempDir()
		writeFile(t, filepath.Join(d, "main.tf"), `module "db" { source = "./modules/db" }`)
		writeFile(t, filepath.Join(d, "modules", "db", "main.tofu"), "")
		return d
	}
	tofuInitDir := func(t *testing.T) string {
		d := plainDir(t)
		if err := os.MkdirAll(filepath.Join(d, ".terraform", "providers", "registry.opentofu.org"), 0o750); err != nil {
			t.Fatal(err)
		}
		return d
	}

	cases := []struct {
		name      string
		installed []string
		dir       func(*testing.T) string
		want      string // "" = error
		errHas    string
	}{
		{"only terraform", []string{"terraform"}, plainDir, "terraform", ""},
		{"only tofu", []string{"tofu"}, plainDir, "tofu", ""},
		{"neither", nil, plainDir, "", "neither terraform nor tofu"},
		{"both, no hint: terraform as before", []string{"terraform", "tofu"}, plainDir, "terraform", ""},
		{"both, terraform lock file", []string{"terraform", "tofu"}, terraformLockDir, "terraform", ""},
		{"both, .tofu file", []string{"terraform", "tofu"}, tofuFileDir, "tofu", ""},
		{"both, OpenTofu lock file", []string{"terraform", "tofu"}, tofuLockDir, "tofu", ""},
		// A leftover .terraform/ from one local `tofu init` is no hint: only
		// committed files (.tofu, the lock file) are.
		{"both, only a leftover tofu .terraform/", []string{"terraform", "tofu"}, tofuInitDir, "terraform", ""},
		{"both, .tofu in a local module", []string{"terraform", "tofu"}, tofuModuleDir, "tofu", ""},
		{".tofu in a local module, only terraform", []string{"terraform"}, tofuModuleDir, "", "needs OpenTofu"},
		{".tofu files, only terraform", []string{"terraform"}, tofuFileDir, "", "needs OpenTofu"},
		{".tofu files, neither", nil, tofuFileDir, "", "needs OpenTofu"},
		{"only terraform, OpenTofu lock file: terraform", []string{"terraform"}, tofuLockDir, "terraform", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pathDir := fakePATH(t, tc.installed...)
			got, err := ResolveTFBinary(tc.dir(t))
			if tc.want == "" {
				if err == nil || !strings.Contains(err.Error(), tc.errHas) {
					t.Fatalf("want error containing %q, got %+v, %v", tc.errHas, got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Name != tc.want || got.Path != filepath.Join(pathDir, tc.want) {
				t.Fatalf("got %+v, want %s from %s", got, tc.want, pathDir)
			}
		})
	}
}

func TestResolveTFBinaryExplicit(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "main.tofu"), "")

	t.Run("name overrides the .tofu hint", func(t *testing.T) {
		pathDir := fakePATH(t, "terraform", "tofu")
		t.Setenv(TFBinaryEnv, "terraform")
		got, err := ResolveTFBinary(dir)
		if err != nil || got.Name != "terraform" || got.Path != filepath.Join(pathDir, "terraform") {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("absolute path to a pinned tofu", func(t *testing.T) {
		fakePATH(t, "terraform")
		pinned := filepath.Join(t.TempDir(), "tofu-1.9.1")
		writeFile(t, pinned, "#!/bin/sh\n")
		if err := os.Chmod(pinned, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(TFBinaryEnv, pinned)
		got, err := ResolveTFBinary(dir)
		if err != nil || got.Name != "tofu" || got.Path != pinned {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("missing binary is an error, no fall-back", func(t *testing.T) {
		fakePATH(t, "terraform")
		t.Setenv(TFBinaryEnv, "tofu")
		_, err := ResolveTFBinary(dir)
		if err == nil || !strings.Contains(err.Error(), TFBinaryEnv+"=tofu") {
			t.Fatalf("want a clear error naming the variable, got %v", err)
		}
	})
	t.Run("blank value is unset", func(t *testing.T) {
		fakePATH(t, "tofu")
		t.Setenv(TFBinaryEnv, "  ")
		got, err := ResolveTFBinary(dir)
		if err != nil || got.Name != "tofu" {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
}

func TestTFBinaryNamed(t *testing.T) {
	pathDir := fakePATH(t, "terraform", "tofu")
	got, err := TFBinaryNamed("tofu")
	if err != nil || got.Path != filepath.Join(pathDir, "tofu") {
		t.Fatalf("got %+v, %v", got, err)
	}

	// A pinned path of the same kind wins over PATH.
	pinned := filepath.Join(t.TempDir(), "tofu")
	writeFile(t, pinned, "#!/bin/sh\n")
	if err := os.Chmod(pinned, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(TFBinaryEnv, pinned)
	if got, err := TFBinaryNamed("tofu"); err != nil || got.Path != pinned {
		t.Fatalf("pinned tofu: got %+v, %v", got, err)
	}
	// ... but not over a different kind.
	if got, err := TFBinaryNamed("terraform"); err != nil || got.Path != filepath.Join(pathDir, "terraform") {
		t.Fatalf("terraform with a pinned tofu: got %+v, %v", got, err)
	}

	fakePATH(t, "terraform")
	if _, err := TFBinaryNamed("tofu"); err == nil || !strings.Contains(err.Error(), "tofu is not installed") {
		t.Fatalf("want not-installed error, got %v", err)
	}
}

func TestTFBinaryName(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/bin/terraform":   "terraform",
		"/opt/tf/terraform1.9": "terraform",
		"/usr/bin/tofu":        "tofu",
		`C:\bin\tofu.exe`:      "tofu",
		"/opt/tofu-1.9.1":      "tofu",
		"/opt/OpenTofu":        "tofu",
	} {
		if got := tfBinaryName(in); got != want {
			t.Errorf("tfBinaryName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAsksToRunInit(t *testing.T) {
	for _, tc := range []struct {
		msg, suffix string
		want        bool
	}{
		{`Error: Backend initialization required, please run "terraform init"`, "", true},
		{`Error: Backend initialization required, please run "tofu init"`, "", true},
		{`please run "tofu init -reconfigure"`, " -reconfigure", true},
		{`please run "terraform init -reconfigure"`, " -reconfigure", true},
		{`please run "tofu init -reconfigure"`, "", false},
		{`unrelated`, "", false},
	} {
		if got := asksToRunInit(tc.msg, tc.suffix); got != tc.want {
			t.Errorf("asksToRunInit(%q, %q) = %v, want %v", tc.msg, tc.suffix, got, tc.want)
		}
	}
}

func chmodExec(path string) error { return os.Chmod(path, 0o755) }

func TestTerragruntEnv(t *testing.T) {
	dir := fakePATH(t, "terraform", "tofu")
	if got := terragruntEnv([]string{"A=1"}); got != nil {
		t.Fatalf("unset: got %v, want nil (inherit)", got)
	}
	t.Setenv(TFBinaryEnv, "tofu")
	got := terragruntEnv([]string{"A=1"})
	// The fake PATH has no terragrunt: the redesigned CLI is assumed.
	want := []string{"A=1", "TG_TF_PATH=" + filepath.Join(dir, "tofu")}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := terragruntEnv([]string{"TG_TF_PATH=/opt/terraform"}); got != nil {
		t.Fatalf("user's own TG_TF_PATH must win, got %v", got)
	}
	if got := terragruntEnv([]string{"TERRAGRUNT_TFPATH=/opt/terraform"}); got != nil {
		t.Fatalf("user's own TERRAGRUNT_TFPATH must win, got %v", got)
	}
	t.Setenv(TFBinaryEnv, "nope")
	if got := terragruntEnv(nil); got != nil {
		t.Fatalf("invalid value: got %v, want nil", got)
	}
}

// A relative CLOUDCOSTTREE_TF_BINARY is relative to where cloudcosttree
// ran; every command runs with Dir set elsewhere, so it must be absolute.
func TestExplicitTFBinaryRelativePathIsAbsolute(t *testing.T) {
	cwd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, "bin", "tofu"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	t.Setenv(TFBinaryEnv, "./bin/tofu")
	bin, ok, err := ExplicitTFBinary()
	if err != nil || !ok {
		t.Fatalf("ExplicitTFBinary: %v %v", ok, err)
	}
	if !filepath.IsAbs(bin.Path) || bin.Name != "tofu" {
		t.Fatalf("got %+v, want an absolute tofu path", bin)
	}
	env := terragruntEnv(nil)
	want := "TG_TF_PATH=" + bin.Path
	found := false
	for _, e := range env {
		if e == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("TG_TF_PATH not absolute in %v", env)
	}
}

func TestTerragruntTFPathVarFollowsVersion(t *testing.T) {
	for _, tc := range []struct {
		version, want string
	}{
		{"terragrunt version v0.67.4", "TERRAGRUNT_TFPATH"},
		{"terragrunt version v0.73.0", "TG_TF_PATH"},
		{"terragrunt version 1.1.4", "TG_TF_PATH"},
	} {
		dir := fakePATH(t, "tofu")
		script := "#!/bin/sh\necho '" + tc.version + "'\n"
		if err := os.WriteFile(filepath.Join(dir, "terragrunt"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(TFBinaryEnv, "tofu")
		got := terragruntEnv(nil)
		if len(got) != 1 || !strings.HasPrefix(got[0], tc.want+"=") {
			t.Errorf("%s: env = %v, want only %s", tc.version, got, tc.want)
		}
	}
}
