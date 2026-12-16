package tfsource

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestReadAppliesTofuPrecedence(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"main.tf", "main.tofu", "vars.tf", "only.tofu", "README.md", "Upper.TF"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{
		"main.tf":   false, // shadowed by main.tofu
		"main.tofu": true,
		"vars.tf":   true,
		"only.tofu": true,
		"README.md": false,
		"Upper.TF":  true,
	} {
		if got := Read(filepath.Join(dir, name)); got != want {
			t.Errorf("Read(%s) = %v, want %v", name, got, want)
		}
	}
}

func TestDirHas(t *testing.T) {
	empty, tfOnly, tofuOnly := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(tfOnly, "main.tf"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tofuOnly, "main.tofu"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// A subdirectory named like a source file doesn't count.
	if err := os.Mkdir(filepath.Join(empty, "dir.tofu"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		dir          string
		source, tofu bool
	}{
		{empty, false, false},
		{tfOnly, true, false},
		{tofuOnly, true, true},
	} {
		if got := DirHasSource(tc.dir); got != tc.source {
			t.Errorf("DirHasSource(%s) = %v, want %v", tc.dir, got, tc.source)
		}
		if got := DirHasTofu(tc.dir); got != tc.tofu {
			t.Errorf("DirHasTofu(%s) = %v, want %v", tc.dir, got, tc.tofu)
		}
	}
}

func TestLoadModuleReadsTofuFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("only.tofu", `resource "aws_s3_bucket" "from_tofu" {}`)
	// Twins: OpenTofu reads net.tofu and ignores net.tf.
	write("net.tf", `resource "aws_vpc" "terraform_twin" {}`)
	write("net.tofu", `resource "aws_vpc" "tofu_twin" {}`)
	write("plain.tf", `resource "aws_sqs_queue" "plain" {}`)
	write("x_override.tofu", `resource "aws_sqs_queue" "plain" { name = "o" }`)

	mod, diags := LoadModule(dir)
	if diags.HasErrors() {
		t.Fatal(diags.Error())
	}
	var got []string
	for k := range mod.ManagedResources {
		got = append(got, k)
	}
	sort.Strings(got)
	want := []string{"aws_s3_bucket.from_tofu", "aws_sqs_queue.plain", "aws_vpc.tofu_twin"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("resources = %v, want %v", got, want)
	}
}

func TestUsesTofuFollowsLocalModules(t *testing.T) {
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	write(filepath.Join(root, "live", "main.tf"), `module "net" { source = "../modules/net" }`)
	write(filepath.Join(root, "modules", "net", "main.tf"), `module "db" { source = "./db" }`)
	write(filepath.Join(root, "modules", "net", "db", "main.tofu"), `resource "aws_db_instance" "x" {}`)
	if !UsesTofu(filepath.Join(root, "live")) {
		t.Fatal("a .tofu file two local modules down should count")
	}

	plain := t.TempDir()
	write(filepath.Join(plain, "main.tf"), `
module "remote" { source = "terraform-aws-modules/vpc/aws" }
module "self" { source = "./" }
`)
	if UsesTofu(plain) {
		t.Fatal("no .tofu anywhere: want false (and no loop on a self-reference)")
	}
}

func TestSourceFileMatching(t *testing.T) {
	cases := []struct {
		name         string
		source, tofu bool
	}{
		{"main.tf", true, false},
		{"MAIN.TF", true, false},
		{"main.tofu", true, true},
		{"dir/main.tofu", true, true},
		{"main.TOFU", false, false},
		{"main.Tofu", false, false},
		{"main.tf.json", false, false},
	}
	for _, c := range cases {
		if got := IsSourceFile(c.name); got != c.source {
			t.Errorf("IsSourceFile(%q) = %v", c.name, got)
		}
		if got := IsTofuFile(c.name); got != c.tofu {
			t.Errorf("IsTofuFile(%q) = %v", c.name, got)
		}
	}
}

// OpenTofu pairs x.tf with x.tofu by exact name; on a case-insensitive
// disk (this Mac) os.Stat("main.tofu") would also find "Main.tofu".
func TestShadowedNeedsTheExactTwinName(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(""), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Main.tf")
	write("main.tofu")
	write("net.tf")
	write("net.tofu")
	if Shadowed(filepath.Join(dir, "Main.tf")) {
		t.Error("Main.tf has no exact twin (main.tofu differs in case)")
	}
	if !Shadowed(filepath.Join(dir, "net.tf")) {
		t.Error("net.tf is shadowed by net.tofu")
	}
	if got := realPath(filepath.Join(dir, "Main.tf")); filepath.Base(got) != "Main.tf" {
		t.Errorf("realPath(Main.tf) = %s", got)
	}
}

func TestDiagnosticsErrorNamesTheTofuFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "net.tf"), []byte("resource \"aws_s3_bucket\" \"a\" {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "net.tofu"), []byte("resource \"aws_s3_bucket\" \"a\" {\n  bucket =\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := LoadModule(dir)
	if !diags.HasErrors() {
		t.Fatal("want a parse error")
	}
	if got := DiagnosticsError(diags); !strings.HasPrefix(got, "net.tofu:2: ") {
		t.Fatalf("got %q, want it to name net.tofu:2", got)
	}
}
