package parser

import (
	"path/filepath"
	"strings"
	"testing"
)

// buildTerragruntInPlaceFixture is a tree mixing a unit with a
// terraform.source and units whose .tf sit next to their terragrunt.hcl
// (Terragrunt plans those from their own folder), plus parent configs that
// must never count as units.
func buildTerragruntInPlaceFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	writeFile(t, filepath.Join(dir, "root.hcl"), "remote_state {\n  backend = \"local\"\n}\n")
	// A parent terragrunt.hcl that only units include: no .tf next to it.
	writeFile(t, filepath.Join(dir, "live/terragrunt.hcl"), `
terraform {
  extra_arguments "common" {
    commands = ["plan"]
  }
}
`)

	writeFile(t, filepath.Join(dir, "modules/web/variables.tf"), `
variable "instance_type" {
  default = "t3.micro"
}
`)
	writeFile(t, filepath.Join(dir, "modules/web/main.tf"), `
resource "aws_instance" "web" {
  ami           = "ami-12345678"
  instance_type = var.instance_type
}
`)
	writeFile(t, filepath.Join(dir, "live/sourced/terragrunt.hcl"), `
include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../modules/web"
}

inputs = {
  instance_type = "m5.large"
}
`)

	// No terraform block: the module is the unit's own folder.
	writeFile(t, filepath.Join(dir, "live/inplace/terragrunt.hcl"), `
include "root" {
  path = find_in_parent_folders("root.hcl")
}

inputs = {
  instance_type = "m5.large"
}
`)
	writeFile(t, filepath.Join(dir, "live/inplace/variables.tf"), `
variable "instance_type" {
  default = "t3.micro"
}
`)
	writeFile(t, filepath.Join(dir, "live/inplace/main.tf"), `
resource "aws_instance" "web" {
  ami           = "ami-12345678"
  instance_type = var.instance_type
}
`)

	// A terraform block without a source, .tf next to it: a unit too.
	writeFile(t, filepath.Join(dir, "live/tfblock/terragrunt.hcl"), `
terraform {
  extra_arguments "common" {
    commands = ["plan"]
  }
}
`)
	writeFile(t, filepath.Join(dir, "live/tfblock/main.tf"), `
resource "aws_ebs_volume" "data" {
  availability_zone = "us-east-1a"
  size              = 100
  type              = "gp3"
}
`)

	// Only the JSON form of Terraform next to it: a unit.
	writeFile(t, filepath.Join(dir, "live/jsononly/terragrunt.hcl"), "")
	writeFile(t, filepath.Join(dir, "live/jsononly/main.tf.json"), `{"resource": {"aws_ebs_volume": {"data": {"availability_zone": "us-east-1a", "size": 20, "type": "gp3"}}}}`)

	// A parent config one level down (env-wide), nothing to plan in it.
	writeFile(t, filepath.Join(dir, "live/prod/terragrunt.hcl"), "locals {\n  env = \"prod\"\n}\n")
	// A folder that holds other files but no .tf: not a unit.
	writeFile(t, filepath.Join(dir, "live/prod/README.md"), "notes\n")

	// Terragrunt's own copy of an in-place unit: never a second unit.
	writeFile(t, filepath.Join(dir, "live/inplace/.terragrunt-cache/abc/def/terragrunt.hcl"), "inputs = {}\n")
	writeFile(t, filepath.Join(dir, "live/inplace/.terragrunt-cache/abc/def/main.tf"), `resource "aws_instance" "web" {}`)
	return dir
}

func TestDiscoverTerragruntUnitsInPlace(t *testing.T) {
	dir := buildTerragruntInPlaceFixture(t)
	units, err := discoverTerragruntUnits(dir, true)
	if err != nil {
		t.Fatalf("discoverTerragruntUnits: %v", err)
	}
	var got []string
	for _, u := range units {
		got = append(got, u.RelPath)
	}
	want := []string{"live/inplace", "live/jsononly", "live/sourced", "live/tfblock"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("units = %v, want %v (parents live/ and live/prod/ are not units)", got, want)
	}
}

// The terragrunt.hcl files run --all must skip: not units, and no
// generate block (one with a generate block gets .tf from Terragrunt and
// plans as before). Units are never excluded, a root.hcl is never seen.
func TestDiscoverTerragruntTreePlanExcludes(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "root.hcl"), "inputs = {}\n")
	writeFile(t, filepath.Join(dir, "terragrunt.hcl"), "locals { env = \"x\" }\n")
	writeFile(t, filepath.Join(dir, "live/terragrunt.hcl"), "inputs = { team = \"a\" }\n")
	writeFile(t, filepath.Join(dir, "live/eu/terragrunt.hcl"), "terraform {\n  extra_arguments \"x\" {\n    commands = [\"plan\"]\n  }\n}\n")
	writeFile(t, filepath.Join(dir, "gen/terragrunt.hcl"), "generate \"provider\" {\n  path     = \"provider.tf\"\n  if_exists = \"overwrite\"\n  contents = \"\"\n}\n")
	writeFile(t, filepath.Join(dir, "live/eu/web/terragrunt.hcl"), "terraform { source = \"../../../modules/web\" }\n")
	writeFile(t, filepath.Join(dir, "live/inplace/terragrunt.hcl"), "inputs = {}\n")
	writeFile(t, filepath.Join(dir, "live/inplace/main.tf"), "resource \"aws_s3_bucket\" \"b\" {}\n")

	units, excludes, err := discoverTerragruntTree(dir, false, false)
	if err != nil {
		t.Fatalf("discoverTerragruntTree: %v", err)
	}
	var gotUnits []string
	for _, u := range units {
		gotUnits = append(gotUnits, u.RelPath)
	}
	if want := "live/eu/web,live/inplace"; strings.Join(gotUnits, ",") != want {
		t.Errorf("units = %v, want %s", gotUnits, want)
	}
	want := []string{dir, filepath.Join(dir, "live"), filepath.Join(dir, "live/eu")}
	if strings.Join(excludes, ",") != strings.Join(want, ",") {
		t.Errorf("planExcludes = %v, want %v (gen/ has a generate block)", excludes, want)
	}

	// The units list is the same as before.
	plain, err := discoverTerragruntUnits(dir, false)
	if err != nil || len(plain) != len(units) {
		t.Errorf("discoverTerragruntUnits = %v, %v; want the same %d units", plain, err, len(units))
	}
}

func TestLooksLikeTerragruntRootInPlaceUnit(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "terragrunt.hcl"), "inputs = {}\n")
	writeFile(t, filepath.Join(dir, "main.tf"), `resource "aws_instance" "x" {}`)
	if !LooksLikeTerragruntRoot(dir) {
		t.Error("LooksLikeTerragruntRoot = false, want true (terragrunt.hcl with .tf next to it)")
	}

	parentOnly := t.TempDir()
	writeFile(t, filepath.Join(parentOnly, "terragrunt.hcl"), "terraform {\n  extra_arguments \"x\" {\n    commands = [\"plan\"]\n  }\n}\n")
	if LooksLikeTerragruntRoot(parentOnly) {
		t.Error("LooksLikeTerragruntRoot = true, want false (terraform block without source, no .tf)")
	}
}

func TestTerragruntUnitModulesInPlace(t *testing.T) {
	dir := buildTerragruntInPlaceFixture(t)
	got := TerragruntUnitModules(dir, dir)
	want := map[string]string{
		"live/sourced":  filepath.Join(dir, "modules/web"),
		"live/inplace":  filepath.Join(dir, "live/inplace"),
		"live/tfblock":  filepath.Join(dir, "live/tfblock"),
		"live/jsononly": filepath.Join(dir, "live/jsononly"),
	}
	if len(got) != len(want) {
		t.Fatalf("TerragruntUnitModules = %v, want %d units", got, len(want))
	}
	for rel, wantDir := range want {
		m, ok := got[filepath.Join(dir, rel)]
		if !ok {
			t.Errorf("%s: missing", rel)
			continue
		}
		if m.Dir != wantDir || m.Problem != "" {
			t.Errorf("%s: module = %+v, want Dir %s and no problem", rel, m, wantDir)
		}
	}
}

func TestTerragruntUnitModuleNoSourceNoTF(t *testing.T) {
	dir := t.TempDir()
	_, problem := terragruntUnitModule(dir, terragruntUnitConfig{})
	if problem == "" {
		t.Error("a unit with no source and no .tf must report why it has no module")
	}
}

// The same module, used through terraform.source and copied next to a
// terragrunt.hcl with the same inputs, must scan to the same resources.
func TestCollectStaticTerragruntResourcesInPlace(t *testing.T) {
	dir := buildTerragruntInPlaceFixture(t)
	units, err := discoverTerragruntUnitsMode(dir, true, true)
	if err != nil {
		t.Fatalf("discoverTerragruntUnitsMode: %v", err)
	}
	resources, err := collectStaticTerragruntResourcesMode(units, true, dir)
	if err != nil {
		t.Fatalf("collectStaticTerragruntResourcesMode: %v", err)
	}
	type key struct{ stack, typ string }
	got := map[key][]string{}
	for _, r := range flattenResources(resources) {
		got[key{r.StackPath, r.Type}] = append(got[key{r.StackPath, r.Type}], r.InstanceType+"|"+r.VolumeType)
	}
	for _, stack := range []string{"live/sourced", "live/inplace"} {
		v := got[key{stack, "ec2"}]
		if len(v) != 1 || v[0] != "m5.large|" {
			t.Errorf("%s ec2 = %v, want one m5.large (inputs override the variable default)", stack, v)
		}
	}
	if v := got[key{"live/tfblock", "ebs"}]; len(v) != 1 || v[0] != "|gp3" {
		t.Errorf("live/tfblock ebs = %v, want one gp3 volume", v)
	}
}
