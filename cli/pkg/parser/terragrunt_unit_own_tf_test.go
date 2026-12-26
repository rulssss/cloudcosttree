package parser

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// unitOwnTFFiles is a unit with a terraform.source and .tf of its own.
// Terragrunt copies the module into .terragrunt-cache and the unit's
// folder over it (checked live on Terragrunt 1.1.4): live/app/extra.tf
// replaces modules/app/extra.tf, own.tf adds a variable and a resource,
// and the sub/ folders merge.
func unitOwnTFFiles() map[string]string {
	return map[string]string{
		"modules/app/main.tf": `
variable "size" {
  default = "t3.micro"
}
resource "aws_instance" "app" {
  ami           = "ami-12345678"
  instance_type = var.size
}
`,
		"modules/app/extra.tf": `
resource "aws_ebs_volume" "mod_extra" {
  availability_zone = "us-east-1a"
  size              = 10
  type              = "gp3"
}
`,
		"modules/app/sub/main.tf": `
resource "aws_ebs_volume" "mod_sub" {
  availability_zone = "us-east-1a"
  size              = 11
  type              = "gp2"
}
`,
		"live/app/terragrunt.hcl": `
terraform {
  source = "../../modules/app"
}
inputs = {
  unit_type = "m5.large"
}
`,
		"live/app/extra.tf": `
resource "aws_ebs_volume" "unit_extra" {
  availability_zone = "us-east-1a"
  size              = 50
  type              = "st1"
}
`,
		"live/app/own.tf": `
variable "unit_type" {
  default = "t3.small"
}
resource "aws_instance" "own" {
  ami           = "ami-12345678"
  instance_type = var.unit_type
}
module "sub" {
  source = "./sub"
}
`,
		"live/app/sub/other.tf": `
resource "aws_ebs_volume" "unit_sub" {
  availability_zone = "us-east-1a"
  size              = 13
  type              = "sc1"
}
`,
	}
}

// staticUnitAddresses loads dir's Terragrunt tree with the strict static
// scan and returns "address=instance_type|volume_type" per resource.
func staticUnitAddresses(t *testing.T, dir string) []string {
	t.Helper()
	infra, err := LoadInfrastructureWith(filepath.Join(dir, "live"), "", LoadOptions{Offline: true, Kind: "terragrunt"})
	if err != nil {
		t.Fatalf("offline load: %v", err)
	}
	var got []string
	for _, r := range flattenResources(infra.Resources) {
		got = append(got, r.Address+"="+r.InstanceType+"|"+r.VolumeType)
	}
	sort.Strings(got)
	return got
}

func TestStaticTerragruntUnitReadsItsOwnTF(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, unitOwnTFFiles())

	got := staticUnitAddresses(t, dir)
	want := []string{
		"aws_ebs_volume.unit_extra=|st1",
		"aws_instance.app=t3.micro|",
		// The unit's own variable takes the unit's inputs.
		"aws_instance.own=m5.large|",
		"module.sub.aws_ebs_volume.mod_sub=|gp2",
		"module.sub.aws_ebs_volume.unit_sub=|sc1",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("resources:\n%s\nwant (the plan Terragrunt runs: module + unit, unit's extra.tf replacing the module's):\n%s",
			strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Without .tf of its own the unit still reads only its module.
func TestStaticTerragruntUnitWithoutOwnTFUnchanged(t *testing.T) {
	dir := t.TempDir()
	files := unitOwnTFFiles()
	delete(files, "live/app/extra.tf")
	delete(files, "live/app/own.tf")
	delete(files, "live/app/sub/other.tf")
	writeFiles(t, dir, files)

	got := staticUnitAddresses(t, dir)
	want := []string{
		"aws_ebs_volume.mod_extra=|gp3",
		"aws_instance.app=t3.micro|",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("resources:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// OpenTofu's rule over the merged files: the unit's main.tofu hides the
// module's main.tf.
func TestStaticTerragruntUnitTofuTwinAcrossLayers(t *testing.T) {
	dir := t.TempDir()
	files := unitOwnTFFiles()
	delete(files, "live/app/own.tf")
	files["live/app/main.tofu"] = `
resource "aws_instance" "tofu" {
  ami           = "ami-12345678"
  instance_type = "c5.large"
}
`
	writeFiles(t, dir, files)

	got := staticUnitAddresses(t, dir)
	want := []string{
		"aws_ebs_volume.unit_extra=|st1",
		"aws_instance.tofu=c5.large|",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("resources:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The same address in the module and in the unit (different files) is a
// Terraform error: the strict scan says so instead of pricing it twice;
// the non-strict fallback counts it once.
func TestStaticTerragruntUnitDuplicateAddress(t *testing.T) {
	dir := t.TempDir()
	files := unitOwnTFFiles()
	files["live/app/dup.tf"] = `
resource "aws_instance" "app" {
  ami           = "ami-12345678"
  instance_type = "m5.xlarge"
}
`
	writeFiles(t, dir, files)

	_, err := LoadInfrastructureWith(filepath.Join(dir, "live"), "", LoadOptions{Offline: true, Kind: "terragrunt"})
	if err == nil || errors.Is(err, ErrNoSupportedResources) || !strings.Contains(err.Error(), "aws_instance.app is declared twice") {
		t.Fatalf("offline: err = %v, want the duplicate named", err)
	}

	units, err := discoverTerragruntUnitsMode(filepath.Join(dir, "live"), false, false)
	if err != nil {
		t.Fatal(err)
	}
	resources, err := collectStaticTerragruntResourcesMode(units, false, dir)
	if err != nil {
		t.Fatalf("non-strict: %v", err)
	}
	n := 0
	for _, r := range flattenResources(resources) {
		if r.Address == "aws_instance.app" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("non-strict: aws_instance.app counted %d times, want 1", n)
	}
}

// A missing module is still an error with the unit's own .tf there.
func TestStaticTerragruntUnitOwnTFMissingModule(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"live/app/terragrunt.hcl": "terraform {\n  source = \"../../modules/none\"\n}\n",
		"live/app/own.tf":         "resource \"aws_sqs_queue\" \"q\" {}\n",
	})
	_, err := LoadInfrastructureWith(filepath.Join(dir, "live", "app"), "", LoadOptions{Offline: true, Kind: "terragrunt"})
	if err == nil || errors.Is(err, ErrNoSupportedResources) {
		t.Fatalf("offline: err = %v, want the missing module reported", err)
	}
}

func TestModuleLayersChild(t *testing.T) {
	l := moduleLayers{roots: []string{"/m", "/u"}, rel: "."}
	if c := l.child("./sub"); len(c.roots) != 2 || c.rel != "sub" {
		t.Errorf("./sub = %+v, want both roots at sub", c)
	}
	if c := l.child("./sub").child("../other"); len(c.roots) != 2 || c.rel != "other" {
		t.Errorf("./sub then ../other = %+v, want both roots at other (still inside the copy)", c)
	}
	if c := l.child("../shared"); len(c.roots) != 1 || c.roots[0] != filepath.Clean("/shared") || c.rel != "." {
		t.Errorf("../shared = %+v, want the module side only", c)
	}
	if c := singleLayer("/m").child("./x"); len(c.roots) != 1 || c.roots[0] != filepath.Clean("/m/x") {
		t.Errorf("single ./x = %+v", c)
	}
}
