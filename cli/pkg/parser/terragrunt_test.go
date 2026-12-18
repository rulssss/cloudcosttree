package parser

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestIsTerragruntSyntaxRejection(t *testing.T) {
	rejects := []string{
		`terragrunt run-all plan failed: exit status 1: Error: unknown command "run-all" for "terragrunt"`,
		"terragrunt run-all plan failed: strict mode is enabled, and the run-all command is deprecated",
		"unknown flag: --terragrunt-non-interactive",
		"the `--terragrunt-non-interactive` flag has been removed, use `--non-interactive`",
		// Terragrunt 1.1.4's exact wordings (verified against the binary)
		`terragrunt run-all plan failed: ERROR unknown command: "run-all". Terragrunt no longer forwards unknown commands by default.`,
		"terragrunt run-all plan failed: ERROR flag provided but not defined: -terragrunt-non-interactive",
		// redesigned syntax rejected by a pre-0.73 Terragrunt (flip-retry direction)
		`terragrunt run --all plan failed: unknown command "run" for "terragrunt"`,
	}
	for _, msg := range rejects {
		if !isTerragruntSyntaxRejection(errors.New(msg)) {
			t.Errorf("isTerragruntSyntaxRejection(%q) = false, want true", msg)
		}
	}

	keeps := []string{
		"terragrunt run-all plan failed: Error: Invalid value for variable",
		"terragrunt run-all plan failed: no valid credential sources found",
		"terragrunt run-all plan failed: Error: Backend initialization required",
		// mentions a deprecation but not of OUR syntax — a module using a
		// deprecated provider argument, say — must NOT be swallowed.
		"terragrunt run-all plan failed: Warning: the \"foo\" argument is deprecated",
	}
	for _, msg := range keeps {
		if isTerragruntSyntaxRejection(errors.New(msg)) {
			t.Errorf("isTerragruntSyntaxRejection(%q) = true, want false", msg)
		}
	}
}

// buildTerragruntFixture writes a terragrunt-demo-shaped tree under
// t.TempDir() that — unlike the committed examples/terragrunt/terragrunt-demo, whose
// storage units point at the git-ignored infra_tests/ checkout — is fully
// self-contained: two local modules (webapp: aws_instance, storage:
// aws_ebs_volume) and four runnable units under live/ that override the
// modules' variable defaults through their own `inputs`. One extra unit
// points at a remote (git::) source to exercise the "can't resolve without
// running terragrunt, skip it" branch without aborting the whole run.
func buildTerragruntFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	// Root/parent config: no `terraform` block, so it must be discovered as
	// a parent only, never as a runnable unit.
	writeFile(t, filepath.Join(dir, "terragrunt.hcl"), `
remote_state {
  backend = "local"
  config = {
    path = "terraform.tfstate"
  }
}
`)

	writeFile(t, filepath.Join(dir, "modules/webapp/main.tf"), `
resource "aws_instance" "app" {
  ami           = "ami-0c55b159cbfafe1f0"
  instance_type = var.instance_type
}
`)
	writeFile(t, filepath.Join(dir, "modules/webapp/variables.tf"), `
variable "instance_type" {
  type    = string
  default = "t3.micro"
}
`)

	writeFile(t, filepath.Join(dir, "modules/storage/main.tf"), `
resource "aws_ebs_volume" "data" {
  availability_zone = "us-east-1a"
  size              = var.size_gb
  type              = var.volume_type
}
`)
	writeFile(t, filepath.Join(dir, "modules/storage/variables.tf"), `
variable "size_gb" {
  type    = number
  default = 20
}

variable "volume_type" {
  type    = string
  default = "gp3"
}
`)

	writeFile(t, filepath.Join(dir, "live/dev/webapp/terragrunt.hcl"), `
include "root" {
  path = find_in_parent_folders()
}

terraform {
  source = "../../../modules/webapp"
}

inputs = {
  instance_type = "t3.small"
}
`)
	writeFile(t, filepath.Join(dir, "live/prod/webapp/terragrunt.hcl"), `
include "root" {
  path = find_in_parent_folders()
}

terraform {
  source = "../../../modules/webapp"
}

dependency "dev_webapp" {
  config_path = "../../dev/webapp"
}

inputs = {
  instance_type = "m5.large"
}
`)
	writeFile(t, filepath.Join(dir, "live/dev/storage/terragrunt.hcl"), `
include "root" {
  path = find_in_parent_folders()
}

terraform {
  source = "../../../modules/storage"
}

inputs = {
  size_gb     = 50
  volume_type = "gp3"
}
`)
	writeFile(t, filepath.Join(dir, "live/prod/storage/terragrunt.hcl"), `
include "root" {
  path = find_in_parent_folders()
}

terraform {
  source = "../../../modules/storage"
}

inputs = {
  size_gb     = 200
  volume_type = "io2"
}
`)

	// A unit whose module lives in another repo: the static scan can't fetch
	// it, so it must be skipped with a warning, not counted and not fatal.
	writeFile(t, filepath.Join(dir, "live/dev/remote/terragrunt.hcl"), `
terraform {
  source = "git::https://example.com/modules.git//vpc?ref=v1.0.0"
}
`)

	return dir
}

func TestLooksLikeTerragruntRoot(t *testing.T) {
	t.Run("runnable unit under it", func(t *testing.T) {
		if !LooksLikeTerragruntRoot(buildTerragruntFixture(t)) {
			t.Error("LooksLikeTerragruntRoot = false, want true (runnable units under live/)")
		}
	})

	t.Run("only a parent config, no terraform block", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "terragrunt.hcl"), "remote_state {\n  backend = \"local\"\n}\n")
		if LooksLikeTerragruntRoot(dir) {
			t.Error("LooksLikeTerragruntRoot = true, want false (no unit declares its own terraform block)")
		}
	})

	t.Run("plain terraform dir", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "main.tf"), `resource "aws_instance" "x" {}`)
		if LooksLikeTerragruntRoot(dir) {
			t.Error("LooksLikeTerragruntRoot = true, want false (plain .tf, no terragrunt.hcl)")
		}
	})
}

func TestDiscoverTerragruntUnits(t *testing.T) {
	dir := buildTerragruntFixture(t)

	// A generated cache copy of a unit that must never be mistaken for
	// another unit of its own.
	writeFile(t, filepath.Join(dir, "live/dev/webapp/.terragrunt-cache/abc/def/terragrunt.hcl"), `
terraform {
  source = "../../../modules/webapp"
}
`)

	units, err := discoverTerragruntUnits(dir, true)
	if err != nil {
		t.Fatalf("discoverTerragruntUnits: %v", err)
	}

	var got []string
	for _, u := range units {
		got = append(got, u.RelPath)
	}
	want := []string{
		"live/dev/remote",
		"live/dev/storage",
		"live/dev/webapp",
		"live/prod/storage",
		"live/prod/webapp",
	}
	if len(got) != len(want) {
		t.Fatalf("RelPaths = %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("RelPaths[%d] = %q, want %q (full: %v)", i, got[i], w, got)
		}
	}
}

func TestTerragruntUnitDirs(t *testing.T) {
	dir := buildTerragruntFixture(t)
	got := TerragruntUnitDirs(dir)
	want := []string{
		filepath.Join(dir, "live/dev/remote"),
		filepath.Join(dir, "live/dev/storage"),
		filepath.Join(dir, "live/dev/webapp"),
		filepath.Join(dir, "live/prod/storage"),
		filepath.Join(dir, "live/prod/webapp"),
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("TerragruntUnitDirs = %v, want %v", got, want)
	}
	if got := TerragruntUnitDirs(filepath.Join(dir, "does-not-exist")); len(got) != 0 {
		t.Fatalf("missing dir: got %v, want none", got)
	}
}

func TestInspectTerragruntFile(t *testing.T) {
	dir := t.TempDir()

	t.Run("runnable unit with dependency", func(t *testing.T) {
		path := filepath.Join(dir, "unit", "terragrunt.hcl")
		writeFile(t, path, `
terraform {
  source = "../../modules/foo"
}

dependency "vpc" {
  config_path = "../vpc"
}

dependencies {
  paths = ["../a", "../b"]
}
`)
		hasTerraform, deps, err := inspectTerragruntFile(path)
		if err != nil {
			t.Fatalf("inspectTerragruntFile: %v", err)
		}
		if !hasTerraform {
			t.Error("hasTerraform = false, want true")
		}
		want := map[string]bool{"../vpc": true, "../a": true, "../b": true}
		if len(deps) != len(want) {
			t.Fatalf("deps = %v, want keys %v", deps, want)
		}
		for _, d := range deps {
			if !want[d] {
				t.Errorf("unexpected dependency path %q (got %v)", d, deps)
			}
		}
	})

	t.Run("parent config, no terraform block", func(t *testing.T) {
		path := filepath.Join(dir, "parent", "terragrunt.hcl")
		writeFile(t, path, `
remote_state {
  backend = "local"
}
`)
		hasTerraform, _, err := inspectTerragruntFile(path)
		if err != nil {
			t.Fatalf("inspectTerragruntFile: %v", err)
		}
		if hasTerraform {
			t.Error("hasTerraform = true, want false (no terraform block)")
		}
	})

	t.Run("terraform block without a source is not a unit", func(t *testing.T) {
		path := filepath.Join(dir, "nosrc", "terragrunt.hcl")
		writeFile(t, path, `
terraform {
  extra_arguments "common" {
    commands = ["plan"]
  }
}
`)
		hasTerraform, _, err := inspectTerragruntFile(path)
		if err != nil {
			t.Fatalf("inspectTerragruntFile: %v", err)
		}
		if hasTerraform {
			t.Error("hasTerraform = true, want false (terraform block has no source)")
		}
	})
}

func TestIsLocalModuleSource(t *testing.T) {
	cases := []struct {
		source string
		want   bool
	}{
		{"./modules/vpc", true},
		{"../../modules/vpc", true},
		{"/abs/path/to/module", true},
		{"", false},
		{"git::https://example.com/modules.git//vpc?ref=v1.0.0", false},
		{"github.com/org/repo//modules/vpc", false},
		{"terraform-aws-modules/vpc/aws", false},
		{"terraform-aws-modules/vpc/aws//modules/subnets", false},
		{"https://example.com/vpc-module.zip", false},
		{"s3::https://s3.amazonaws.com/bucket/vpc.zip", false},
		{"../../modules//vpc", true},
		{"//example.com/modules/vpc", false},
	}
	for _, c := range cases {
		if got := isLocalModuleSource(c.source); got != c.want {
			t.Errorf("isLocalModuleSource(%q) = %v, want %v", c.source, got, c.want)
		}
	}
}

func TestResolveTerragruntUnitConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "terragrunt.hcl")
	writeFile(t, path, `
terraform {
  source = "../modules/webapp"
}

dependency "net" {
  config_path = "../net"
}

inputs = {
  instance_type = "m5.large"
  replicas      = 3
  enabled       = true
  vpc_id        = dependency.net.outputs.vpc_id
}
`)

	source, inputs, err := resolveTerragruntUnitConfig(path)
	if err != nil {
		t.Fatalf("resolveTerragruntUnitConfig: %v", err)
	}
	if source != "../modules/webapp" {
		t.Errorf("source = %q, want %q", source, "../modules/webapp")
	}
	if inputs["instance_type"] != "m5.large" {
		t.Errorf("inputs[instance_type] = %v, want m5.large", inputs["instance_type"])
	}
	if inputs["replicas"] != float64(3) {
		t.Errorf("inputs[replicas] = %v (%T), want 3", inputs["replicas"], inputs["replicas"])
	}
	if inputs["enabled"] != true {
		t.Errorf("inputs[enabled] = %v, want true", inputs["enabled"])
	}
	// A dependency-output reference can't be resolved statically — it must be
	// omitted, not guessed at.
	if _, ok := inputs["vpc_id"]; ok {
		t.Errorf("inputs[vpc_id] = %v, want it omitted (non-literal reference)", inputs["vpc_id"])
	}
}

func TestMergeTerragruntInputs(t *testing.T) {
	defaults := map[string]interface{}{
		"instance_type": "t3.micro",
		"size_gb":       float64(20),
		"volume_type":   "gp3",
	}
	inputs := map[string]interface{}{
		"instance_type": "m5.large",
		"size_gb":       float64(200),
	}
	merged := mergeTerragruntInputs(defaults, inputs)

	if merged["instance_type"] != "m5.large" {
		t.Errorf("instance_type = %v, want m5.large (override wins)", merged["instance_type"])
	}
	if merged["size_gb"] != float64(200) {
		t.Errorf("size_gb = %v, want 200 (override wins)", merged["size_gb"])
	}
	if merged["volume_type"] != "gp3" {
		t.Errorf("volume_type = %v, want gp3 (default kept)", merged["volume_type"])
	}
}

func TestCollectStaticTerragruntResources(t *testing.T) {
	dir := buildTerragruntFixture(t)

	units, err := discoverTerragruntUnits(dir, true)
	if err != nil {
		t.Fatalf("discoverTerragruntUnits: %v", err)
	}

	resources, err := collectStaticTerragruntResources(units)
	if err != nil {
		t.Fatalf("collectStaticTerragruntResources: %v", err)
	}
	flat := flattenResources(resources)

	byStackAndType := map[string]model.Resource{}
	for _, r := range flat {
		byStackAndType[r.StackPath+"|"+r.Type] = r
	}

	cases := []struct {
		stackPath    string
		resType      string
		instanceType string
		sizeGB       int
		volumeType   string
	}{
		{"live/dev/webapp", "ec2", "t3.small", 0, ""},
		{"live/prod/webapp", "ec2", "m5.large", 0, ""},
		{"live/dev/storage", "ebs", "", 50, "gp3"},
		{"live/prod/storage", "ebs", "", 200, "io2"},
	}
	for _, c := range cases {
		r, ok := byStackAndType[c.stackPath+"|"+c.resType]
		if !ok {
			t.Errorf("no resource for stack %q type %q (have: %v)", c.stackPath, c.resType, keysOf(byStackAndType))
			continue
		}
		if c.instanceType != "" && r.InstanceType != c.instanceType {
			t.Errorf("%s: InstanceType = %q, want %q", c.stackPath, r.InstanceType, c.instanceType)
		}
		if c.sizeGB != 0 && r.SizeGB != c.sizeGB {
			t.Errorf("%s: SizeGB = %d, want %d", c.stackPath, r.SizeGB, c.sizeGB)
		}
		if c.volumeType != "" && r.VolumeType != c.volumeType {
			t.Errorf("%s: VolumeType = %q, want %q", c.stackPath, r.VolumeType, c.volumeType)
		}
	}

	// The remote-source unit contributes nothing (it's skipped, not fatal).
	for _, r := range flat {
		if r.StackPath == "live/dev/remote" {
			t.Errorf("live/dev/remote should have been skipped (remote source), got resource %+v", r)
		}
	}
}

func keysOf(m map[string]model.Resource) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestLoadInfrastructure_TerragruntStaticFallback(t *testing.T) {
	forceTerragruntStaticMode(t)
	dir := buildTerragruntFixture(t)

	if !LooksLikeTerragruntRoot(dir) {
		t.Fatal("LooksLikeTerragruntRoot = false on a fixture with runnable units")
	}
	if LooksLikeAtmosRoot(dir) {
		t.Error("LooksLikeAtmosRoot = true on a Terragrunt-only root")
	}

	infra, err := LoadInfrastructure(dir, "")
	if err != nil {
		t.Fatalf("LoadInfrastructure on a Terragrunt root: %v", err)
	}

	stackPaths := map[string]bool{}
	for _, r := range flattenResources(infra.Resources) {
		stackPaths[r.StackPath] = true
	}
	for _, want := range []string{"live/dev/webapp", "live/prod/webapp", "live/dev/storage", "live/prod/storage"} {
		if !stackPaths[want] {
			t.Errorf("missing StackPath %q (got: %v)", want, stackPaths)
		}
	}
}

// TestLoadInfrastructure_RealTerragruntDemoFixture runs the committed
// examples/terragrunt/terragrunt-demo/ tree through the real public entry point in
// static mode (no `terragrunt` binary is assumed on the runner). Every unit
// is fully in-tree, so all three must resolve in a clean checkout — this is
// the assertion that would catch examples/terragrunt/terragrunt-demo/ rotting out of
// sync with terragrunt.go, or a unit silently pointing back at an
// unresolvable module source.
func TestLoadInfrastructure_RealTerragruntDemoFixture(t *testing.T) {
	forceTerragruntStaticMode(t)
	fixture := filepath.Join("..", "..", "..", "examples", "terragrunt", "terragrunt-demo")
	if _, err := os.Stat(fixture); err != nil {
		t.Skipf("examples/terragrunt/terragrunt-demo not found: %v", err)
	}

	infra, err := LoadInfrastructure(fixture, "")
	if err != nil {
		t.Fatalf("LoadInfrastructure(%s): %v", fixture, err)
	}

	stackPaths := map[string]bool{}
	for _, r := range flattenResources(infra.Resources) {
		stackPaths[r.StackPath] = true
	}
	for _, want := range []string{"live/dev/default-sg", "live/dev/storage", "live/prod/storage"} {
		if !stackPaths[want] {
			t.Errorf("missing StackPath %q in real fixture output (got: %v)", want, stackPaths)
		}
	}
}
