package writeback

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

func TestGenerateChangedFiles_Terraform_LiteralPatched(t *testing.T) {
	src := t.TempDir()
	mainTF := `resource "aws_instance" "web" {
  instance_type = "t3.medium"
  ami           = "ami-123"
}
`
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "web", Address: "aws_instance.web", InstanceType: "m5.large"},
	}}
	changes := []tree.TargetChange{{Target: "aws_instance.web", Flags: map[string]string{"instance-type": "m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 {
		t.Fatalf("expected 1 written change, got %+v", result.Written)
	}

	patched, err := os.ReadFile(filepath.Join(out, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patched), `instance_type = "m5.large"`) {
		t.Fatalf("expected patched instance_type, got:\n%s", patched)
	}
	if !strings.Contains(string(patched), `ami           = "ami-123"`) {
		t.Fatalf("expected unrelated attribute untouched, got:\n%s", patched)
	}

	// Original must be untouched.
	original, err := os.ReadFile(filepath.Join(src, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if string(original) != mainTF {
		t.Fatalf("original input was modified:\n%s", original)
	}
}

// Moving a large gp2 volume to gp3 sets a throughput the gp2 block never
// declared. It is added only next to a type that was written: AWS rejects a
// throughput on a volume that stays gp2.
func TestGenerateChangedFiles_Terraform_GP3Performance(t *testing.T) {
	flags := map[string]string{"volume-type": "gp3", "iops": "6000", "throughput": "250"}
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ebs", Name: "data", Address: "aws_ebs_volume.data", VolumeType: "gp3", SizeGB: 2000, IOPS: 6000, Throughput: 250},
	}}
	for _, c := range []struct {
		name, typeExpr string
		written        int
	}{
		{"literal type", `"gp2"`, 3},
		{"type in a variable", `var.volume_type`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := t.TempDir()
			mainTF := "resource \"aws_ebs_volume\" \"data\" {\n  availability_zone = \"us-east-1a\"\n  size              = 2000\n  type              = " + c.typeExpr + "\n}\n"
			if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(t.TempDir(), "out")
			result, err := GenerateChangedFiles(src, out, []tree.TargetChange{{Target: "aws_ebs_volume.data", Flags: flags}}, simulated)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Written) != c.written || len(result.Skipped) != 3-c.written {
				t.Fatalf("written %+v, skipped %+v", result.Written, result.Skipped)
			}
			raw, err := os.ReadFile(filepath.Join(out, "main.tf"))
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(strings.Fields(string(raw)), " ")
			for _, want := range []string{`type = "gp3"`, "iops = 6000", "throughput = 250"} {
				if strings.Contains(got, want) != (c.written > 0) {
					t.Errorf("%q in the output = %v:\n%s", want, c.written == 0, raw)
				}
			}
		})
	}
}

func TestGenerateChangedFiles_Terraform_LambdaMemoryPatched(t *testing.T) {
	src := t.TempDir()
	mainTF := `resource "aws_lambda_function" "api" {
  function_name = "api"
  memory_size   = 1024
  handler       = "index.handler"
}
`
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "lambda_function", Name: "api", Address: "aws_lambda_function.api", LambdaMemoryMB: 512},
	}}
	changes := []tree.TargetChange{{Target: "aws_lambda_function.api", Flags: map[string]string{"lambda-memory": "512"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 {
		t.Fatalf("expected 1 written change, got %+v", result.Written)
	}

	patched, err := os.ReadFile(filepath.Join(out, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patched), "memory_size   = 512") {
		t.Fatalf("expected patched memory_size, got:\n%s", patched)
	}
	if !strings.Contains(string(patched), `handler       = "index.handler"`) {
		t.Fatalf("expected unrelated attribute untouched, got:\n%s", patched)
	}
}

func TestGenerateChangedFiles_Terraform_ElastiCacheNodeTypePatched(t *testing.T) {
	src := t.TempDir()
	mainTF := `resource "aws_elasticache_replication_group" "cache" {
  replication_group_id = "sessions"
  node_type            = "cache.r5.large"
  engine               = "redis"
}
`
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
		t.Fatal(err)
	}

	// The simulated model carries the composed "<node_type>_<engine>" key —
	// writeback must splice the BARE node type into node_type.
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "elasticache_cluster", Name: "cache", Address: "aws_elasticache_replication_group.cache", InstanceType: "cache.r6g.large_redis"},
	}}
	changes := []tree.TargetChange{{Target: "aws_elasticache_replication_group.cache", Flags: map[string]string{"instance-class": "cache.r6g.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 {
		t.Fatalf("expected 1 written change, got %+v", result.Written)
	}
	patched, err := os.ReadFile(filepath.Join(out, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patched), `node_type            = "cache.r6g.large"`) {
		t.Fatalf("expected node_type patched to the bare Graviton type, got:\n%s", patched)
	}
	if strings.Contains(string(patched), "_redis") {
		t.Fatalf("engine suffix leaked into HCL:\n%s", patched)
	}
	if !strings.Contains(string(patched), `engine               = "redis"`) {
		t.Fatalf("unrelated engine attribute changed:\n%s", patched)
	}
}

func TestGenerateChangedFiles_Terraform_NonLiteralSkipped(t *testing.T) {
	src := t.TempDir()
	mainTF := `resource "aws_db_instance" "db" {
  instance_class = var.instance_class
}
`
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "rds", Name: "db", Address: "aws_db_instance.db", InstanceType: "db.m5.large"},
	}}
	changes := []tree.TargetChange{{Target: "aws_db_instance.db", Flags: map[string]string{"instance-class": "db.m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 {
		t.Fatalf("expected no writes for a non-literal attribute, got %+v", result.Written)
	}
	if len(result.Skipped) != 1 || !strings.Contains(result.Skipped[0].Reason, "not a plain literal") {
		t.Fatalf("expected a not-a-plain-literal skip, got %+v", result.Skipped)
	}

	// File must be byte-identical to the source: nothing should have been
	// written for a change that was entirely skipped.
	patched, err := os.ReadFile(filepath.Join(out, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if string(patched) != mainTF {
		t.Fatalf("file was modified despite the only change being skipped:\n%s", patched)
	}
}

func TestGenerateChangedFiles_OwnSchema(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "infra.yaml")
	original := "name: demo\nprovider: aws\nregion: us-east-1\nresources:\n  - type: ec2\n    name: web\n    instance_type: t3.medium\n"
	if err := os.WriteFile(inputPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{
		Name: "demo", Provider: "aws", Region: "us-east-1",
		Resources: []model.Resource{{Type: "ec2", Name: "web", InstanceType: "m5.large"}},
	}
	changes := []tree.TargetChange{{Target: "web", Flags: map[string]string{"instance-type": "m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(inputPath, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 || len(result.Written) != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}

	patched, err := os.ReadFile(filepath.Join(out, "infra_cct.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patched), "m5.large") {
		t.Fatalf("expected patched instance_type in own-schema output, got:\n%s", patched)
	}

	originalAfter, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(originalAfter) != original {
		t.Fatalf("original own-schema input was modified:\n%s", originalAfter)
	}
}

func TestGenerateChangedFiles_OwnSchema_SameDirAsInput(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "infra.yaml")
	original := "name: demo\nresources:\n  - type: ec2\n    name: web\n    instance_type: t3.medium\n"
	if err := os.WriteFile(inputPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	// A file already sitting in the same directory — proves the own-schema
	// path doesn't require (or clobber the contents of) an empty directory
	// the way the Terraform/Terragrunt path does.
	if err := os.WriteFile(filepath.Join(src, "unrelated.txt"), []byte("do not touch"), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{{Type: "ec2", Name: "web", InstanceType: "m5.large"}}}
	changes := []tree.TargetChange{{Target: "web", Flags: map[string]string{"instance-type": "m5.large"}}}

	result, err := GenerateChangedFiles(inputPath, src, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}

	if _, err := os.Stat(filepath.Join(src, "infra_cct.yaml")); err != nil {
		t.Fatalf("expected infra_cct.yaml next to the original: %v", err)
	}
	unrelated, err := os.ReadFile(filepath.Join(src, "unrelated.txt"))
	if err != nil || string(unrelated) != "do not touch" {
		t.Fatalf("unrelated file in the same directory was disturbed: %v %q", err, unrelated)
	}
	originalAfter, err := os.ReadFile(inputPath)
	if err != nil || string(originalAfter) != original {
		t.Fatalf("original own-schema input was modified: %v", err)
	}
}

func TestGenerateChangedFiles_TerragruntInputsFallback(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "live", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "modules", "ec2"), 0o755); err != nil {
		t.Fatal(err)
	}

	terragruntHCL := `terraform {
  source = "../../modules/ec2"
}

inputs = {
  instance_type = "t3.medium"
  environment   = "prod"
}
`
	if err := os.WriteFile(filepath.Join(src, "live", "app", "terragrunt.hcl"), []byte(terragruntHCL), 0o644); err != nil {
		t.Fatal(err)
	}

	moduleTF := `variable "instance_type" {
  type = string
}

resource "aws_instance" "app" {
  ami           = "ami-123"
  instance_type = var.instance_type
}
`
	if err := os.WriteFile(filepath.Join(src, "modules", "ec2", "main.tf"), []byte(moduleTF), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "app", Address: "aws_instance.app", StackPath: "live/app", InstanceType: "m5.large"},
	}}
	changes := []tree.TargetChange{{Target: "aws_instance.app", Flags: map[string]string{"instance-type": "m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 || result.Written[0].File != filepath.Join("live", "app", "terragrunt.hcl") {
		t.Fatalf("expected the change written to live/app/terragrunt.hcl, got %+v", result.Written)
	}

	patched, err := os.ReadFile(filepath.Join(out, "live", "app", "terragrunt.hcl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patched), `instance_type = "m5.large"`) {
		t.Fatalf("expected inputs.instance_type patched, got:\n%s", patched)
	}
	if !strings.Contains(string(patched), `environment   = "prod"`) && !strings.Contains(string(patched), `environment = "prod"`) {
		t.Fatalf("expected the other input key preserved, got:\n%s", patched)
	}

	// The module file itself must be untouched — the value came from
	// terragrunt.hcl's inputs, not a literal on the resource block.
	moduleAfter, err := os.ReadFile(filepath.Join(out, "modules", "ec2", "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if string(moduleAfter) != moduleTF {
		t.Fatalf("module file was modified, expected it untouched:\n%s", moduleAfter)
	}

	originalHCL, err := os.ReadFile(filepath.Join(src, "live", "app", "terragrunt.hcl"))
	if err != nil {
		t.Fatal(err)
	}
	if string(originalHCL) != terragruntHCL {
		t.Fatalf("original terragrunt.hcl was modified:\n%s", originalHCL)
	}
}

// TestGenerateChangedFiles_DisambiguatedTargetResolves is a regression test
// for a bug where findResource only ever matched a target by exact Address
// or exact Name — it never understood the "name#N" disambiguation syntax
// the what-if simulator itself accepts (tree.FindResourceByNameExact,
// tree.ParseTargetIndex) for picking between several resources sharing a
// name. Confirmed live against a Terragrunt multi-env fixture: three
// "web"-named instances across dev/staging/prod resolved correctly for the
// console what-if report ("-t web#2" applied to the right one), but
// --write-changes reported "web#2: resource not found in the simulated
// infrastructure" for the identical target, every time — any Terragrunt
// multi-env setup (same resource name reused per environment) or any
// Terraform count/for_each resource could never use --write-changes with a
// bare disambiguated name, only a full Terraform address.
func TestGenerateChangedFiles_DisambiguatedTargetResolves(t *testing.T) {
	src := t.TempDir()
	for _, env := range []string{"dev", "prod"} {
		if err := os.MkdirAll(filepath.Join(src, "live", env, "webapp"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(src, "modules", "webapp"), 0o755); err != nil {
		t.Fatal(err)
	}

	moduleTF := `variable "instance_type" {
  type = string
}

resource "aws_instance" "web" {
  ami           = "ami-123"
  instance_type = var.instance_type
}
`
	if err := os.WriteFile(filepath.Join(src, "modules", "webapp", "main.tf"), []byte(moduleTF), 0o644); err != nil {
		t.Fatal(err)
	}
	devHCL := `terraform {
  source = "../../../modules/webapp"
}

inputs = {
  instance_type = "t3.micro"
}
`
	if err := os.WriteFile(filepath.Join(src, "live", "dev", "webapp", "terragrunt.hcl"), []byte(devHCL), 0o644); err != nil {
		t.Fatal(err)
	}
	prodHCL := `terraform {
  source = "../../../modules/webapp"
}

inputs = {
  instance_type = "m5.large"
}
`
	if err := os.WriteFile(filepath.Join(src, "live", "prod", "webapp", "terragrunt.hcl"), []byte(prodHCL), 0o644); err != nil {
		t.Fatal(err)
	}

	// Both instances share the same bare Name "web" AND the same Address
	// ("aws_instance.web" — Address is just "type.name", not stack-
	// qualified, in this tool's static Terragrunt-fallback parse path, see
	// pkg/parser/terragrunt.go:534) — realistic for a Terragrunt multi-env
	// layout, and exactly the case that needs "#N" to disambiguate at all.
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "web", Address: "aws_instance.web", StackPath: "live/dev/webapp", InstanceType: "t3.micro"},
		{Type: "ec2", Name: "web", Address: "aws_instance.web", StackPath: "live/prod/webapp", InstanceType: "m5.xlarge"},
	}}
	changes := []tree.TargetChange{{Target: "web#2", Flags: map[string]string{"instance-type": "m5.xlarge"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips for a valid disambiguated target, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 || result.Written[0].File != filepath.Join("live", "prod", "webapp", "terragrunt.hcl") {
		t.Fatalf("expected the change written to live/prod/webapp/terragrunt.hcl (the #2 match), got %+v", result.Written)
	}

	patchedProd, err := os.ReadFile(filepath.Join(out, "live", "prod", "webapp", "terragrunt.hcl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patchedProd), `instance_type = "m5.xlarge"`) {
		t.Fatalf("expected prod's inputs.instance_type patched to m5.xlarge, got:\n%s", patchedProd)
	}

	patchedDev, err := os.ReadFile(filepath.Join(out, "live", "dev", "webapp", "terragrunt.hcl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patchedDev), `instance_type = "t3.micro"`) {
		t.Fatalf("dev's terragrunt.hcl should be untouched (only #2/prod targeted), got:\n%s", patchedDev)
	}
}

func TestGenerateChangedFiles_UnsupportedFormat(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "state.json")
	// Shaped like a raw Terraform state file (terraform_version + resources).
	stateJSON := `{"terraform_version":"1.5.0","resources":[]}`
	if err := os.WriteFile(inputPath, []byte(stateJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "out")
	_, err := GenerateChangedFiles(inputPath, out, nil, model.Infrastructure{})
	if err == nil {
		t.Fatal("expected an error for an unsupported input format (.tfstate)")
	}
}

// A plan JSON is a snapshot too: refused, also with text before the JSON
// (Atlantis' $SHOWFILE), and nothing is written.
func TestGenerateChangedFiles_PlanJSONIsUnsupported(t *testing.T) {
	for _, name := range []string{"terraform-1.15.6-module-count.json", "atlantis-showfile-with-warnings.json"} {
		inputPath := filepath.Join("..", "parser", "testdata", "planjson", name)
		out := filepath.Join(t.TempDir(), "out")
		_, err := GenerateChangedFiles(inputPath, out, nil, model.Infrastructure{})
		if err == nil || !strings.Contains(err.Error(), "unsupported input format") {
			t.Errorf("%s: err = %v, want unsupported input format", name, err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: output written for a plan JSON", name)
		}
	}
}

func TestGenerateChangedFiles_RefusesOutputInsideInput(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(`resource "aws_instance" "web" {}`), 0o644); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(src, "nested-out")
	_, err := GenerateChangedFiles(src, out, nil, model.Infrastructure{})
	if err == nil {
		t.Fatal("expected an error when outDir is inside the input directory")
	}
}

// TestGenerateChangedFiles_OwnSchema_NeverAddsUndeclaredFields guards
// against exactly the bug a re-marshal-the-whole-struct approach used to
// have: RunWhatIf's estimation pipeline backfills fields like a
// per-resource Region purely for pricing lookups — those must never leak
// into the written file just because they're non-empty on the *resolved*
// model.Resource. Only the field(s) the change actually touched should
// ever appear.
func TestGenerateChangedFiles_OwnSchema_NeverAddsUndeclaredFields(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "infra.yaml")
	original := "name: demo\nresources:\n  - type: ec2\n    name: web\n    instance_type: t3.medium\n"
	if err := os.WriteFile(inputPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	// Simulates what the real estimation pipeline does: Region backfilled
	// on the resource even though the source file never declared one.
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "web", InstanceType: "m5.large", Region: "us-east-1"},
	}}
	changes := []tree.TargetChange{{Target: "web", Flags: map[string]string{"instance-type": "m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(inputPath, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 || len(result.Written) != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}

	patched, err := os.ReadFile(filepath.Join(out, "infra_cct.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(patched), "region") {
		t.Fatalf("output should not have gained a 'region' field the source never declared:\n%s", patched)
	}
	if !strings.Contains(string(patched), "m5.large") {
		t.Fatalf("expected the actual requested change to be present, got:\n%s", patched)
	}
}

// TestGenerateChangedFiles_OwnSchema_PreservesYAMLComments confirms the
// yaml.Node-based patch (as opposed to a full re-marshal) keeps a
// hand-written comment intact.
func TestGenerateChangedFiles_OwnSchema_PreservesYAMLComments(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "infra.yaml")
	original := "name: demo\nresources:\n  # the main web server\n  - type: ec2\n    name: web\n    instance_type: t3.medium\n"
	if err := os.WriteFile(inputPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{{Type: "ec2", Name: "web", InstanceType: "m5.large"}}}
	changes := []tree.TargetChange{{Target: "web", Flags: map[string]string{"instance-type": "m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(inputPath, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 || len(result.Written) != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}

	patched, err := os.ReadFile(filepath.Join(out, "infra_cct.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patched), "# the main web server") {
		t.Fatalf("expected the original comment to survive, got:\n%s", patched)
	}
	if !strings.Contains(string(patched), "m5.large") {
		t.Fatalf("expected the actual requested change to be present, got:\n%s", patched)
	}
}

func TestGenerateChangedFiles_Terraform_StructuralAddSkipped(t *testing.T) {
	src := t.TempDir()
	mainTF := `resource "aws_instance" "web" {
  instance_type = "t3.medium"
}
`
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "web", Address: "aws_instance.web", InstanceType: "t3.medium"},
		{Type: "rds", Name: "read-replica-1", InstanceType: "db.r6g.large"},
	}}
	changes := []tree.TargetChange{{Add: &model.Resource{Type: "rds", Name: "read-replica-1", InstanceType: "db.r6g.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 {
		t.Fatalf("expected no written changes for a structural add, got %+v", result.Written)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Target != "read-replica-1" || result.Skipped[0].Flag != "add" {
		t.Fatalf("expected one skipped add for read-replica-1, got %+v", result.Skipped)
	}
	if !strings.Contains(result.Skipped[0].Reason, "not supported") && !strings.Contains(result.Skipped[0].Reason, "aren't supported") {
		t.Errorf("Skipped[0].Reason = %q, want it to say this isn't supported", result.Skipped[0].Reason)
	}
}

// TestGenerateChangedFiles_OwnSchema_RemoveMissingTargetSkipped covers the
// one way an own-schema remove: still gets skipped — the target genuinely
// isn't in the source file. See TestGenerateChangedFiles_OwnSchema_RemoveYAML/
// JSON below for the (now-supported) case where it is.
func TestGenerateChangedFiles_OwnSchema_RemoveMissingTargetSkipped(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "infra.yaml")
	original := "name: demo\nprovider: aws\nregion: us-east-1\nresources:\n  - type: ec2\n    name: web\n    instance_type: t3.medium\n"
	if err := os.WriteFile(inputPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{
		Name: "demo", Provider: "aws", Region: "us-east-1",
		Resources: []model.Resource{{Type: "ec2", Name: "web", InstanceType: "t3.medium"}},
	}
	changes := []tree.TargetChange{{Target: "old-server", Remove: true}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(inputPath, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 {
		t.Fatalf("expected no written changes for a remove target not in the source, got %+v", result.Written)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Target != "old-server" || result.Skipped[0].Flag != "remove" {
		t.Fatalf("expected one skipped remove for old-server, got %+v", result.Skipped)
	}
	if !strings.Contains(result.Skipped[0].Reason, "not found") {
		t.Errorf("Skipped[0].Reason = %q, want it to say the resource wasn't found", result.Skipped[0].Reason)
	}
}

// TestGenerateChangedFiles_OwnSchema_RemoveYAML covers --optimize's real
// use case for a Remove fix (a --with-usage-confirmed AWS orphan): this
// tool's own YAML schema is just structured data, so deleting one resource
// needs no HCL block-parsing the way Terraform/Terragrunt would (see
// GenerateChangedFiles' still-unsupported HCL remove: path) — just splicing
// the matching list entry out.
func TestGenerateChangedFiles_OwnSchema_RemoveYAML(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "infra.yaml")
	original := "name: demo\nprovider: aws\nregion: us-east-1\nresources:\n  - type: ec2\n    name: web\n    instance_type: t3.medium\n  - type: ebs\n    name: orphaned-volume\n    size_gb: 100\n"
	if err := os.WriteFile(inputPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{
		Name: "demo", Provider: "aws", Region: "us-east-1",
		Resources: []model.Resource{{Type: "ec2", Name: "web", InstanceType: "t3.medium"}},
	}
	changes := []tree.TargetChange{{Target: "orphaned-volume", Remove: true}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(inputPath, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 || result.Written[0].Target != "orphaned-volume" || result.Written[0].Flag != "remove" {
		t.Fatalf("expected one written remove for orphaned-volume, got %+v", result.Written)
	}

	patched, err := os.ReadFile(filepath.Join(out, "infra_cct.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(patched), "orphaned-volume") {
		t.Fatalf("expected orphaned-volume to be removed, got:\n%s", patched)
	}
	if !strings.Contains(string(patched), "name: web") {
		t.Fatalf("expected the untouched resource to survive, got:\n%s", patched)
	}

	// Original must be untouched.
	if orig, err := os.ReadFile(inputPath); err != nil || !strings.Contains(string(orig), "orphaned-volume") {
		t.Fatalf("original input was modified or unreadable: %v", err)
	}
}

// TestGenerateChangedFiles_OwnSchema_RemoveJSON is the same as
// TestGenerateChangedFiles_OwnSchema_RemoveYAML, against the JSON encoding
// of this tool's own schema instead — a separate code path
// (removeJSONResource vs removeYAMLResource) worth its own direct coverage.
// TestGenerateChangedFiles_OwnSchema_DisambiguatedTargetPatchesJSON is
// findJSONResourceMap's own regression: a "#N" disambiguated target (the
// same syntax -t/--target and tree.FindResourceByNameExact already support
// for a bare duplicate name) resolves fine against the in-memory simulated
// tree, but the on-disk JSON lookup used to only ever compare the literal
// "name" field — so "web#2" here always reported "resource not found in the
// source file", even though the identical target works for Terraform.
func TestGenerateChangedFiles_OwnSchema_DisambiguatedTargetPatchesJSON(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "infra.json")
	original := `{"name":"demo","resources":[{"type":"ec2","name":"web","instance_type":"t3.medium"},{"type":"ec2","name":"web","instance_type":"t3.medium"}]}`
	if err := os.WriteFile(inputPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{
		Name: "demo",
		Resources: []model.Resource{
			{Type: "ec2", Name: "web", InstanceType: "t3.medium"},
			{Type: "ec2", Name: "web", InstanceType: "m5.large"},
		},
	}
	changes := []tree.TargetChange{{Target: "web#2", Flags: map[string]string{"instance-type": "m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(inputPath, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 || result.Written[0].Target != "web#2" {
		t.Fatalf("expected one written change for web#2, got %+v", result.Written)
	}

	patched, err := os.ReadFile(filepath.Join(out, "infra_cct.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal(patched, &doc); err != nil {
		t.Fatalf("patched output isn't valid JSON: %v\n%s", err, patched)
	}
	resources := doc["resources"].([]interface{})
	first := resources[0].(map[string]interface{})
	second := resources[1].(map[string]interface{})
	if first["instance_type"] != "t3.medium" {
		t.Errorf("web#1's instance_type = %v, want it untouched (t3.medium)", first["instance_type"])
	}
	if second["instance_type"] != "m5.large" {
		t.Errorf("web#2's instance_type = %v, want the patched value (m5.large)", second["instance_type"])
	}
}

// TestGenerateChangedFiles_OwnSchema_DisambiguatedTargetPatchesYAML is the
// YAML counterpart of the JSON test just above (findYAMLResourceNode's own
// "name#N" parsing).
func TestGenerateChangedFiles_OwnSchema_DisambiguatedTargetPatchesYAML(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "infra.yaml")
	original := "name: demo\nresources:\n  - type: ec2\n    name: web\n    instance_type: t3.medium\n  - type: ec2\n    name: web\n    instance_type: t3.medium\n"
	if err := os.WriteFile(inputPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{
		Name: "demo",
		Resources: []model.Resource{
			{Type: "ec2", Name: "web", InstanceType: "t3.medium"},
			{Type: "ec2", Name: "web", InstanceType: "m5.large"},
		},
	}
	changes := []tree.TargetChange{{Target: "web#2", Flags: map[string]string{"instance-type": "m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(inputPath, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 || result.Written[0].Target != "web#2" {
		t.Fatalf("expected one written change for web#2, got %+v", result.Written)
	}

	patched, err := os.ReadFile(filepath.Join(out, "infra_cct.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	occurrences := strings.Count(string(patched), "t3.medium")
	if occurrences != 1 {
		t.Errorf("expected exactly one untouched web#1 (t3.medium), got %d occurrences in:\n%s", occurrences, patched)
	}
	if !strings.Contains(string(patched), "m5.large") {
		t.Errorf("expected web#2 patched to m5.large, got:\n%s", patched)
	}
}

func TestGenerateChangedFiles_OwnSchema_RemoveJSON(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "infra.json")
	original := `{"name":"demo","provider":"aws","region":"us-east-1","resources":[{"type":"ec2","name":"web","instance_type":"t3.medium"},{"type":"ebs","name":"orphaned-volume","size_gb":100}]}`
	if err := os.WriteFile(inputPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{
		Name: "demo", Provider: "aws", Region: "us-east-1",
		Resources: []model.Resource{{Type: "ec2", Name: "web", InstanceType: "t3.medium"}},
	}
	changes := []tree.TargetChange{{Target: "orphaned-volume", Remove: true}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(inputPath, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 || result.Written[0].Target != "orphaned-volume" || result.Written[0].Flag != "remove" {
		t.Fatalf("expected one written remove for orphaned-volume, got %+v", result.Written)
	}

	patched, err := os.ReadFile(filepath.Join(out, "infra_cct.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(patched), "orphaned-volume") {
		t.Fatalf("expected orphaned-volume to be removed, got:\n%s", patched)
	}
	if !strings.Contains(string(patched), `"web"`) {
		t.Fatalf("expected the untouched resource to survive, got:\n%s", patched)
	}
}

// TestGenerateChangedFiles_OwnSchema_RemoveNestedChild covers a resource
// nested under a parent's "children" list (this schema's module-like
// grouping) — removeYAMLResource must recurse into it, not just scan the
// top-level resources list the way a naive implementation might.
func TestGenerateChangedFiles_OwnSchema_RemoveNestedChild(t *testing.T) {
	src := t.TempDir()
	inputPath := filepath.Join(src, "infra.yaml")
	original := "name: demo\nprovider: aws\nregion: us-east-1\nresources:\n  - type: module\n    name: app\n    children:\n      - type: ebs\n        name: orphaned-volume\n        size_gb: 100\n"
	if err := os.WriteFile(inputPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Name: "demo", Provider: "aws", Region: "us-east-1"}
	changes := []tree.TargetChange{{Target: "orphaned-volume", Remove: true}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(inputPath, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 {
		t.Fatalf("expected one written remove, got %+v", result.Written)
	}

	patched, err := os.ReadFile(filepath.Join(out, "infra_cct.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(patched), "orphaned-volume") {
		t.Fatalf("expected the nested orphaned-volume to be removed, got:\n%s", patched)
	}
	if !strings.Contains(string(patched), "name: app") {
		t.Fatalf("expected the parent module to survive, got:\n%s", patched)
	}
}

// TestGenerateChangedFiles_Terraform_RemoveDeletesBlock covers --optimize's
// real use case for a Remove fix (a --with-usage-confirmed AWS orphan)
// against real Terraform HCL: the whole `resource` block is deleted,
// everything else in the file survives untouched.
func TestGenerateChangedFiles_Terraform_RemoveDeletesBlock(t *testing.T) {
	src := t.TempDir()
	mainTF := `resource "aws_instance" "web" {
  instance_type = "t3.medium"
}

resource "aws_ebs_volume" "orphaned_volume" {
  size = 100
}
`
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "web", Address: "aws_instance.web", InstanceType: "t3.medium"},
		{Type: "ebs", Name: "orphaned_volume", Address: "aws_ebs_volume.orphaned_volume", SizeGB: 100},
	}}
	changes := []tree.TargetChange{{Target: "aws_ebs_volume.orphaned_volume", Remove: true}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("expected no skips, got %+v", result.Skipped)
	}
	if len(result.Written) != 1 || result.Written[0].Target != "aws_ebs_volume.orphaned_volume" || result.Written[0].Flag != "remove" {
		t.Fatalf("expected one written remove, got %+v", result.Written)
	}

	patched, err := os.ReadFile(filepath.Join(out, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(patched), "orphaned_volume") {
		t.Fatalf("expected the orphaned_volume block to be removed, got:\n%s", patched)
	}
	if !strings.Contains(string(patched), `resource "aws_instance" "web"`) {
		t.Fatalf("expected the untouched resource to survive, got:\n%s", patched)
	}

	// Original must be untouched.
	original, err := os.ReadFile(filepath.Join(src, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if string(original) != mainTF {
		t.Fatalf("original input was modified:\n%s", original)
	}
}

// TestGenerateChangedFiles_Terraform_RemoveCountSkipped covers the one case
// this refuses outright even for a resource that does exist and isn't
// ambiguous: with count/for_each, one `resource` block backs every
// instance, so deleting it would remove all of them, not just the specific
// orphaned index a Remove fix names.
// TestGenerateChangedFiles_Terraform_CountAttributePatchSkipped is
// patchAttribute's own count/for_each guard, the flag-change counterpart to
// RemoveCountSkipped just below. Regression: before this guard existed,
// patching #3's instance-type on a 3-instance count block silently rewrote
// the single shared HCL attribute, which also changed instances #1 and #2
// — this test fails if that literal ever changes on disk for anything but
// the exact skip this asserts.
func TestGenerateChangedFiles_Terraform_CountAttributePatchSkipped(t *testing.T) {
	src := t.TempDir()
	mainTF := `resource "aws_instance" "web" {
  count         = 3
  instance_type = "t3.micro"
}
`
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "web", Address: "aws_instance.web[0]", InstanceType: "t3.micro"},
		{Type: "ec2", Name: "web", Address: "aws_instance.web[1]", InstanceType: "t3.micro"},
		{Type: "ec2", Name: "web", Address: "aws_instance.web[2]", InstanceType: "m5.xlarge"},
	}}
	changes := []tree.TargetChange{{Target: "web#3", Flags: map[string]string{"instance-type": "m5.xlarge"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 {
		t.Fatalf("expected no written changes for a count'd resource, got %+v", result.Written)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Flag != "instance-type" {
		t.Fatalf("expected one skipped instance-type change, got %+v", result.Skipped)
	}
	if !strings.Contains(result.Skipped[0].Reason, "count") {
		t.Errorf("Skipped[0].Reason = %q, want it to mention count", result.Skipped[0].Reason)
	}

	patched, err := os.ReadFile(filepath.Join(out, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if string(patched) != mainTF {
		t.Fatalf("expected the file untouched (instances #1/#2 must not be silently bumped to m5.xlarge too), got:\n%s", patched)
	}
}

func TestGenerateChangedFiles_Terraform_RemoveCountSkipped(t *testing.T) {
	src := t.TempDir()
	mainTF := `resource "aws_ebs_volume" "data" {
  count = 3
  size  = 100
}
`
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ebs", Name: "data", Address: "aws_ebs_volume.data[1]", SizeGB: 100},
	}}
	changes := []tree.TargetChange{{Target: "aws_ebs_volume.data[1]", Remove: true}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 {
		t.Fatalf("expected no written changes for a count'd resource, got %+v", result.Written)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Flag != "remove" {
		t.Fatalf("expected one skipped remove, got %+v", result.Skipped)
	}
	if !strings.Contains(result.Skipped[0].Reason, "count") {
		t.Errorf("Skipped[0].Reason = %q, want it to mention count", result.Skipped[0].Reason)
	}

	patched, err := os.ReadFile(filepath.Join(out, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if string(patched) != mainTF {
		t.Fatalf("expected the file untouched, got:\n%s", patched)
	}
}

// TestGenerateChangedFiles_Terraform_RemoveAmbiguousSkipped mirrors
// applyOne's own ambiguous-match handling: the same type.name pair declared
// in more than one file is refused rather than guessed at, same as a flag
// change would be.
func TestGenerateChangedFiles_Terraform_RemoveAmbiguousSkipped(t *testing.T) {
	src := t.TempDir()
	block := `resource "aws_ebs_volume" "orphaned_volume" {
  size = 100
}
`
	if err := os.WriteFile(filepath.Join(src, "a.tf"), []byte(block), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "b.tf"), []byte(block), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ebs", Name: "orphaned_volume", Address: "aws_ebs_volume.orphaned_volume", SizeGB: 100},
	}}
	changes := []tree.TargetChange{{Target: "aws_ebs_volume.orphaned_volume", Remove: true}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 {
		t.Fatalf("expected no written changes for an ambiguous remove, got %+v", result.Written)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Flag != "remove" {
		t.Fatalf("expected one skipped remove, got %+v", result.Skipped)
	}
	if !strings.Contains(result.Skipped[0].Reason, "ambiguous") {
		t.Errorf("Skipped[0].Reason = %q, want it to say ambiguous", result.Skipped[0].Reason)
	}
}

// TestGenerateChangedFiles_TerragruntInputs_PreservesCommentsAndOrder is a
// regression test for --write-changes rewriting a terragrunt.hcl's whole
// `inputs = {...}` object (via a fresh cty.ObjectVal) rather than editing
// the one changed value: comments inside the block were dropped and keys
// re-sorted alphabetically. The value is now spliced in over exactly its
// old byte range, leaving everything else byte-for-byte.
func TestGenerateChangedFiles_TerragruntInputs_PreservesCommentsAndOrder(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "live", "prod"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "modules", "ec2"), 0o755); err != nil {
		t.Fatal(err)
	}

	terragruntHCL := `terraform {
  source = "../../modules/ec2"
}

inputs = {
  # production is sized up
  instance_type = "m5.xlarge"
  name          = "prod-web"
  monitoring    = true
}
`
	if err := os.WriteFile(filepath.Join(src, "live", "prod", "terragrunt.hcl"), []byte(terragruntHCL), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "modules", "ec2", "main.tf"), []byte(`variable "instance_type" { type = string }
resource "aws_instance" "app" {
  instance_type = var.instance_type
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "app", Address: "aws_instance.app", StackPath: "live/prod", InstanceType: "t3.small"},
	}}
	changes := []tree.TargetChange{{Target: "aws_instance.app", Flags: map[string]string{"instance-type": "t3.small"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 || len(result.Written) != 1 {
		t.Fatalf("want 1 written / 0 skipped, got %+v / %+v", result.Written, result.Skipped)
	}

	got, err := os.ReadFile(filepath.Join(out, "live", "prod", "terragrunt.hcl"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(terragruntHCL, `instance_type = "m5.xlarge"`, `instance_type = "t3.small"`, 1)
	if string(got) != want {
		t.Fatalf("only the value should change.\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestGenerateChangedFiles_AtmosStackVarsPatched checks the Atmos analogue
// of the Terragrunt-inputs fallback: a component whose module reads
// `var.instance_type`, with the real value in the stack YAML's
// `components.terraform.<c>.vars`. Before this, an Atmos root fell through
// to "no terragrunt.hcl found for this unit" and every change was skipped.
func TestGenerateChangedFiles_AtmosStackVarsPatched(t *testing.T) {
	src := t.TempDir()
	writeFileTree(t, src, map[string]string{
		"atmos.yaml": "components:\n  terraform:\n    base_path: components/terraform\nstacks:\n  base_path: stacks\n",
		"components/terraform/web/main.tf": `resource "aws_instance" "app" {
  instance_type = var.instance_type
}
`,
		"components/terraform/web/variables.tf": "variable \"instance_type\" {\n  type    = string\n  default = \"m5.large\"\n}\n",
		"stacks/dev.yaml":                       "components:\n  terraform:\n    web:\n      vars:\n        instance_type: m5.large\n",
		"stacks/prod.yaml":                      "components:\n  terraform:\n    web:\n      vars:\n        # prod runs bigger\n        instance_type: m5.xlarge\n        region: us-west-2\n",
	})

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "app", Address: "aws_instance.app", StackPath: "dev/web", InstanceType: "m5.large"},
		{Type: "ec2", Name: "app", Address: "aws_instance.app", StackPath: "prod/web", InstanceType: "t3.small"},
	}}
	changes := []tree.TargetChange{{Target: "app#2", Flags: map[string]string{"instance-type": "t3.small"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Skipped) != 0 || len(result.Written) != 1 {
		t.Fatalf("want 1 written / 0 skipped, got %+v / %+v", result.Written, result.Skipped)
	}
	if result.Written[0].File != filepath.Join("stacks", "prod.yaml") {
		t.Fatalf("want write to stacks/prod.yaml, got %q", result.Written[0].File)
	}

	prod, _ := os.ReadFile(filepath.Join(out, "stacks", "prod.yaml"))
	if !strings.Contains(string(prod), "instance_type: t3.small") {
		t.Fatalf("prod.yaml not patched:\n%s", prod)
	}
	if !strings.Contains(string(prod), "# prod runs bigger") || !strings.Contains(string(prod), "region: us-west-2") {
		t.Fatalf("prod.yaml lost its comment or other key:\n%s", prod)
	}
	dev, _ := os.ReadFile(filepath.Join(out, "stacks", "dev.yaml"))
	if !strings.Contains(string(dev), "instance_type: m5.large") {
		t.Fatalf("dev.yaml should be untouched:\n%s", dev)
	}
}

// TestGenerateChangedFiles_SharedModuleLiteralRefused: when a Terragrunt
// unit / Atmos stack's resource value is a *literal* in the shared
// module/component .tf (not var.<name>), --write-changes must refuse —
// patching that one file would change every unit that uses the module, not
// just the target.
func TestGenerateChangedFiles_SharedModuleLiteralRefused(t *testing.T) {
	src := t.TempDir()
	writeFileTree(t, src, map[string]string{
		"root.hcl":                 "",
		"live/dev/terragrunt.hcl":  "terraform {\n  source = \"../../modules/ec2\"\n}\n",
		"live/prod/terragrunt.hcl": "terraform {\n  source = \"../../modules/ec2\"\n}\n",
		"modules/ec2/main.tf": `resource "aws_instance" "app" {
  instance_type = "m5.large"
}
`,
	})

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "app", Address: "aws_instance.app", StackPath: "live/dev", InstanceType: "m5.large"},
		{Type: "ec2", Name: "app", Address: "aws_instance.app", StackPath: "live/prod", InstanceType: "t3.small"},
	}}
	changes := []tree.TargetChange{{Target: "app#2", Flags: map[string]string{"instance-type": "t3.small"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 || len(result.Skipped) != 1 {
		t.Fatalf("want 0 written / 1 skipped, got %+v / %+v", result.Written, result.Skipped)
	}
	if !strings.Contains(result.Skipped[0].Reason, "shared across units") {
		t.Fatalf("skip reason should call out the shared module, got: %q", result.Skipped[0].Reason)
	}
	mod, _ := os.ReadFile(filepath.Join(out, "modules", "ec2", "main.tf"))
	if !strings.Contains(string(mod), `instance_type = "m5.large"`) {
		t.Fatalf("shared module must be untouched:\n%s", mod)
	}
}

// TestGenerateChangedFiles_PlainSharedLocalModule_LiteralRefused: a local
// module reused by two `module` blocks has the same all-instances-at-once
// footgun as a count/for_each resource block — patching the module's .tf
// changes every instantiation. --write-changes must refuse, untouched.
func TestGenerateChangedFiles_PlainSharedLocalModule_LiteralRefused(t *testing.T) {
	src := t.TempDir()
	moduleTF := `resource "aws_instance" "server" {
  instance_type = "t3.medium"
}
`
	writeFileTree(t, src, map[string]string{
		"modules/app/main.tf": moduleTF,
		"main.tf": `module "app_us" {
  source        = "./modules/app"
}

module "app_eu" {
  source        = "./modules/app"
}
`,
	})

	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "server", Address: "module.app_eu.aws_instance.server", InstanceType: "m5.large"},
	}}
	changes := []tree.TargetChange{{Target: "server", Flags: map[string]string{"instance-type": "m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 || len(result.Skipped) != 1 {
		t.Fatalf("want 0 written / 1 skipped, got %+v / %+v", result.Written, result.Skipped)
	}
	if !strings.Contains(result.Skipped[0].Reason, "instantiated more than once") {
		t.Fatalf("skip reason should call out the reused module, got: %q", result.Skipped[0].Reason)
	}
	mod, _ := os.ReadFile(filepath.Join(out, "modules", "app", "main.tf"))
	if string(mod) != moduleTF {
		t.Fatalf("reused module must be untouched:\n%s", mod)
	}
}

// A single `module` block with count is still "more than one instance" — same refusal.
func TestGenerateChangedFiles_PlainSharedLocalModule_CountRefused(t *testing.T) {
	src := t.TempDir()
	moduleTF := "resource \"aws_instance\" \"server\" {\n  instance_type = \"t3.medium\"\n}\n"
	writeFileTree(t, src, map[string]string{
		"modules/app/main.tf": moduleTF,
		"main.tf":             "module \"app\" {\n  source = \"./modules/app\"\n  count  = 3\n}\n",
	})
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "server", Address: "module.app.aws_instance.server[0]", InstanceType: "m5.large"},
	}}
	changes := []tree.TargetChange{{Target: "server", Flags: map[string]string{"instance-type": "m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 || len(result.Skipped) != 1 {
		t.Fatalf("want 0 written / 1 skipped, got %+v / %+v", result.Written, result.Skipped)
	}
	if !strings.Contains(result.Skipped[0].Reason, "instantiated more than once") {
		t.Fatalf("skip reason should call out the count'd module, got: %q", result.Skipped[0].Reason)
	}
	if string(mustRead(t, filepath.Join(out, "modules", "app", "main.tf"))) != moduleTF {
		t.Fatal("module with count must be untouched")
	}
}

// Regression guard: a local module used by exactly ONE `module` block is
// safe to patch — the new shared-module guard must not over-refuse it.
func TestGenerateChangedFiles_PlainSingleUseLocalModule_Patched(t *testing.T) {
	src := t.TempDir()
	writeFileTree(t, src, map[string]string{
		"modules/app/main.tf": "resource \"aws_instance\" \"server\" {\n  instance_type = \"t3.medium\"\n}\n",
		"main.tf":             "module \"app\" {\n  source = \"./modules/app\"\n}\n",
	})
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "server", Address: "module.app.aws_instance.server", InstanceType: "m5.large"},
	}}
	changes := []tree.TargetChange{{Target: "server", Flags: map[string]string{"instance-type": "m5.large"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 1 || len(result.Skipped) != 0 {
		t.Fatalf("want 1 written / 0 skipped, got %+v / %+v", result.Written, result.Skipped)
	}
	if !strings.Contains(string(mustRead(t, filepath.Join(out, "modules", "app", "main.tf"))), `instance_type = "m5.large"`) {
		t.Fatal("single-use module should have been patched")
	}
}

// remove: in a reused local module is refused for the same reason.
func TestGenerateChangedFiles_PlainSharedLocalModule_RemoveRefused(t *testing.T) {
	src := t.TempDir()
	moduleTF := "resource \"aws_ebs_volume\" \"data\" {\n  size = 100\n}\n"
	writeFileTree(t, src, map[string]string{
		"modules/app/main.tf": moduleTF,
		"main.tf":             "module \"a\" {\n  source = \"./modules/app\"\n}\nmodule \"b\" {\n  source = \"./modules/app\"\n}\n",
	})
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ebs", Name: "data", Address: "module.b.aws_ebs_volume.data", SizeGB: 100},
	}}
	changes := []tree.TargetChange{{Target: "data", Remove: true}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 || len(result.Skipped) != 1 {
		t.Fatalf("want 0 written / 1 skipped, got %+v / %+v", result.Written, result.Skipped)
	}
	if !strings.Contains(result.Skipped[0].Reason, "instantiated more than once") {
		t.Fatalf("skip reason should call out the reused module, got: %q", result.Skipped[0].Reason)
	}
	if string(mustRead(t, filepath.Join(out, "modules", "app", "main.tf"))) != moduleTF {
		t.Fatal("reused module must be untouched by remove")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeFileTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestGenerateChangedFiles_AtmosVarsImportOnlyValueSkipped: a var whose
// value comes from an Atmos import: (a catalog file), not the stack file
// itself, must be skipped with a message pointing there — the static
// parser doesn't follow import chains and neither does writeback.
func TestGenerateChangedFiles_AtmosVarsImportOnlyValueSkipped(t *testing.T) {
	src := t.TempDir()
	writeFileTree(t, src, map[string]string{
		"atmos.yaml":                            "stacks:\n  base_path: stacks\ncomponents:\n  terraform:\n    base_path: components/terraform\n",
		"components/terraform/web/main.tf":      "resource \"aws_instance\" \"app\" {\n  instance_type = var.instance_type\n}\n",
		"components/terraform/web/variables.tf": "variable \"instance_type\" { type = string }\n",
		// prod.yaml only imports the sizing; it declares no vars.instance_type of its own.
		"stacks/catalog/sizing.yaml": "components:\n  terraform:\n    web:\n      vars:\n        instance_type: m5.large\n",
		"stacks/prod.yaml":           "import:\n  - catalog/sizing\ncomponents:\n  terraform:\n    web:\n      vars:\n        region: us-east-1\n",
	})
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "app", Address: "aws_instance.app", StackPath: "prod/web", InstanceType: "t3.small"},
	}}
	changes := []tree.TargetChange{{Target: "app", Flags: map[string]string{"instance-type": "t3.small"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 0 || len(result.Skipped) != 1 {
		t.Fatalf("want 0 written / 1 skipped, got %+v / %+v", result.Written, result.Skipped)
	}
	if !strings.Contains(result.Skipped[0].Reason, "import:") {
		t.Fatalf("skip reason should point at the import chain, got: %q", result.Skipped[0].Reason)
	}
}

// TestGenerateChangedFiles_AtmosVarsNumericAndQuoted covers a numeric var
// and a double-quoted string var — both patched in place, style kept.
func TestGenerateChangedFiles_AtmosVarsNumericAndQuoted(t *testing.T) {
	src := t.TempDir()
	writeFileTree(t, src, map[string]string{
		"atmos.yaml": "stacks:\n  base_path: stacks\n",
		"components/terraform/db/main.tf": `resource "aws_db_instance" "main" {
  allocated_storage = var.allocated_storage
  instance_class    = var.instance_class
}
`,
		"components/terraform/db/variables.tf": "variable \"allocated_storage\" { type = number }\nvariable \"instance_class\" { type = string }\n",
		"stacks/prod.yaml":                     "components:\n  terraform:\n    db:\n      vars:\n        allocated_storage: 100   # GB\n        instance_class: \"db.m5.large\"\n",
	})
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "rds", Name: "main", Address: "aws_db_instance.main", StackPath: "prod/db", SizeGB: 500, InstanceType: "db.t3.medium"},
	}}
	changes := []tree.TargetChange{{Target: "main", Flags: map[string]string{"allocated-storage": "500", "instance-class": "db.t3.medium"}}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	if len(result.Written) != 2 || len(result.Skipped) != 0 {
		t.Fatalf("want 2 written / 0 skipped, got %+v / %+v", result.Written, result.Skipped)
	}
	got, _ := os.ReadFile(filepath.Join(out, "stacks", "prod.yaml"))
	if !strings.Contains(string(got), "allocated_storage: 500   # GB") {
		t.Errorf("numeric var not patched in place (comment/spacing kept):\n%s", got)
	}
	if !strings.Contains(string(got), `instance_class: "db.t3.medium"`) {
		t.Errorf("quoted string var not patched keeping its quotes:\n%s", got)
	}
}

// The real what-if flow passes the simulation, where a removed resource is
// already gone: the removal must be looked up in the original. Before
// GenerateChangedFilesFrom every Terraform removal was skipped as "not
// found" (found verifying --write-changes against examples/terraform/webapp).
func TestGenerateChangedFilesFrom_RemoveLooksUpOriginal(t *testing.T) {
	src := t.TempDir()
	mainTF := `resource "aws_instance" "web" {
  instance_type = "t3.medium"
}

resource "aws_db_instance" "staging" {
  instance_class = "db.m5.xlarge"
}
`
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
		t.Fatal(err)
	}
	web := model.Resource{Type: "ec2", Name: "web", Address: "aws_instance.web", InstanceType: "t3.medium"}
	staging := model.Resource{Type: "rds", Name: "staging", Address: "aws_db_instance.staging", InstanceType: "db.m5.xlarge"}
	original := model.Infrastructure{Resources: []model.Resource{web, staging}}
	simulated := model.Infrastructure{Resources: []model.Resource{web}}
	changes := []tree.TargetChange{{Target: "aws_db_instance.staging", Remove: true}}

	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFilesFrom(src, out, changes, original, simulated)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Skipped) != 0 || len(result.Written) != 1 {
		t.Fatalf("want the removal written, got written=%+v skipped=%+v", result.Written, result.Skipped)
	}
	patched, err := os.ReadFile(filepath.Join(out, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(patched), "aws_db_instance") || !strings.Contains(string(patched), `resource "aws_instance" "web"`) {
		t.Fatalf("want only the staging block removed, got:\n%s", patched)
	}
}

func TestTfTypeNameKeyWithDot(t *testing.T) {
	for addr, want := range map[string][2]string{
		`aws_instance.web["a.b"]`:                  {"aws_instance", "web"},
		`module.m["x.y"].aws_instance.web[0]`:      {"aws_instance", "web"},
		`module.vpc.aws_instance.web`:              {"aws_instance", "web"},
		`aws_instance.web["has]bracket.and.dots"]`: {"aws_instance", "web"},
	} {
		ty, name, ok := tfTypeName(addr)
		if !ok || ty != want[0] || name != want[1] {
			t.Errorf("tfTypeName(%s) = %s, %s, %v; want %v", addr, ty, name, ok, want)
		}
	}
}

// --count on a clustered service writes the service's own node-count
// attribute, never the count meta-argument (which would mean N clusters);
// a replication group's node count comes from several attributes, so it is
// skipped with a reason and the file stays as it was.
func TestGenerateChangedFiles_Terraform_ServiceCount(t *testing.T) {
	const kafka = `resource "aws_msk_cluster" "kafka" {
  cluster_name           = "events"
  number_of_broker_nodes = 3
  broker_node_group_info {
    instance_type = "kafka.m5.large"
  }
}
`
	const cache = `resource "aws_elasticache_replication_group" "cache" {
  replication_group_id = "sessions"
  node_type            = "cache.r6g.large"
  num_cache_clusters   = 2
}
`
	src := t.TempDir()
	for name, body := range map[string]string{"kafka.tf": kafka, "cache.tf": cache} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "msk_cluster", Name: "events", Address: "aws_msk_cluster.kafka", InstanceType: "kafka.m5.xlarge", Count: 6},
		{Type: "elasticache_cluster", Name: "sessions", Address: "aws_elasticache_replication_group.cache", InstanceType: "cache.r6g.large_redis", Count: 4},
	}}
	changes := []tree.TargetChange{
		{Target: "aws_msk_cluster.kafka", Flags: map[string]string{"count": "6", "instance-type": "kafka.m5.xlarge"}},
		{Target: "aws_elasticache_replication_group.cache", Flags: map[string]string{"count": "4"}},
	}
	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatalf("GenerateChangedFiles: %v", err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	want := strings.NewReplacer("= 3", "= 6", "m5.large", "m5.xlarge").Replace(kafka)
	if got := read("kafka.tf"); got != want {
		t.Errorf("kafka.tf =\n%s\nwant\n%s", got, want)
	}
	if got := read("cache.tf"); got != cache {
		t.Errorf("cache.tf changed:\n%s", got)
	}
	if len(result.Written) != 2 {
		t.Errorf("Written = %+v, want the two MSK changes", result.Written)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Flag != "count" || !strings.Contains(result.Skipped[0].Reason, "aws_elasticache_replication_group") {
		t.Errorf("Skipped = %+v, want the replication group's count with a reason", result.Skipped)
	}
}

// A SageMaker app's instance_type holds its app_type in the own schema:
// --instance-type goes to sagemaker_app_instance_type.
func TestGenerateChangedFiles_OwnSchema_SageMakerApp(t *testing.T) {
	src := filepath.Join(t.TempDir(), "infra.yaml")
	if err := os.WriteFile(src, []byte("resources:\n  - name: app\n    type: sagemaker_app\n    instance_type: kernelgateway\n    sagemaker_app_instance_type: ml.t3.medium\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	simulated := model.Infrastructure{Resources: []model.Resource{{Name: "app", Type: "sagemaker_app", InstanceType: "kernelgateway", SageMakerAppInstanceType: "ml.m5.large"}}}
	out := t.TempDir()
	if _, err := GenerateChangedFiles(src, out, []tree.TargetChange{{Target: "app", Flags: map[string]string{"instance-type": "ml.m5.large"}}}, simulated); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "infra_cct.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); !strings.Contains(got, " instance_type: kernelgateway") || !strings.Contains(got, "sagemaker_app_instance_type: ml.m5.large") {
		t.Errorf("infra_cct.yaml =\n%s", got)
	}
}

// The storage flags and --shards write each service's own attribute; one
// that isn't declared is skipped, never added.
func TestGenerateChangedFiles_Terraform_ServiceStorage(t *testing.T) {
	const mainTF = `resource "aws_msk_cluster" "kafka" {
  broker_node_group_info {
    storage_info {
      ebs_storage_info {
        volume_size = 1000
        provisioned_throughput {
          enabled           = true
          volume_throughput = 250
        }
      }
    }
  }
}
resource "aws_opensearch_domain" "search" {
  ebs_options {
    ebs_enabled = true
    volume_size = 100
    volume_type = "gp3"
  }
}
resource "aws_fsx_lustre_file_system" "scratch" {
  storage_capacity            = 1200
  per_unit_storage_throughput = 125
}
resource "aws_fsx_ontap_file_system" "nas" {
  throughput_capacity_per_ha_pair = 384
}
resource "aws_kinesis_stream" "events" {
  shard_count = 2
}
`
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "main.tf"), []byte(mainTF), 0o644); err != nil {
		t.Fatal(err)
	}
	simulated := model.Infrastructure{Resources: []model.Resource{
		{Type: "msk_cluster", Name: "kafka", Address: "aws_msk_cluster.kafka", SizeGB: 2000, MSKProvisionedThroughputMibps: 500},
		{Type: "opensearch_domain", Name: "search", Address: "aws_opensearch_domain.search", SizeGB: 300, VolumeType: "io1", OpenSearchIOPS: 3000},
		{Type: "fsx_lustre_file_system", Name: "scratch", Address: "aws_fsx_lustre_file_system.scratch", SizeGB: 2400, FSxThroughputCapacity: 500},
		{Type: "fsx_ontap_file_system", Name: "nas", Address: "aws_fsx_ontap_file_system.nas", FSxThroughputCapacity: 768},
		{Type: "kinesis_stream", Name: "events", Address: "aws_kinesis_stream.events", KinesisStreamShardCount: 5},
	}}
	changes := []tree.TargetChange{
		{Target: "aws_msk_cluster.kafka", Flags: map[string]string{"volume-size": "2000", "throughput": "500"}},
		{Target: "aws_opensearch_domain.search", Flags: map[string]string{"volume-size": "300", "volume-type": "io1", "iops": "3000"}},
		{Target: "aws_fsx_lustre_file_system.scratch", Flags: map[string]string{"volume-size": "2400", "throughput": "500"}},
		{Target: "aws_fsx_ontap_file_system.nas", Flags: map[string]string{"throughput": "768"}},
		{Target: "aws_kinesis_stream.events", Flags: map[string]string{"shards": "5"}},
	}
	out := filepath.Join(t.TempDir(), "out")
	result, err := GenerateChangedFiles(src, out, changes, simulated)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(out, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer("= 1000", "= 2000", "= 250", "= 500", "= 100\n", "= 300\n", `"gp3"`, `"io1"`,
		"= 1200", "= 2400", "= 125", "= 500", "shard_count = 2", "shard_count = 5").Replace(mainTF)
	if string(got) != want {
		t.Errorf("main.tf =\n%s\nwant\n%s", got, want)
	}
	if len(result.Skipped) != 2 {
		t.Errorf("Skipped = %+v, want OpenSearch's undeclared iops and ONTAP's per-HA-pair throughput", result.Skipped)
	}
}

// resolvedValue and ownSchemaField must name the same model field.
func TestOwnSchemaFieldPerType(t *testing.T) {
	for _, c := range []struct{ flag, typ, want string }{
		{"iops", "ebs", "iops"},
		{"iops", "opensearch_domain", "opensearch_iops"},
		{"iops", "fsx_ontap_file_system", "fsx_provisioned_iops"},
		{"throughput", "msk_cluster", "msk_provisioned_throughput_mibps"},
		{"throughput", "fsx_lustre_file_system", "fsx_throughput_capacity"},
		{"shards", "kinesis_stream", "kinesis_stream_shard_count"},
	} {
		if got, ok := ownSchemaField(c.flag, c.typ); !ok || got != c.want {
			t.Errorf("ownSchemaField(%s, %s) = %q, %v, want %s", c.flag, c.typ, got, ok, c.want)
		}
	}
}

// A CloudFormation template isn't this tool's own YAML, though both parse
// as YAML.
func TestGenerateChangedFiles_CloudFormationYAMLIsUnsupported(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	_, err := GenerateChangedFiles("../cfnyaml/testdata/shop.yaml", out, nil, model.Infrastructure{})
	if err == nil || !strings.Contains(err.Error(), "unsupported input format") {
		t.Errorf("err = %v, want unsupported input format", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Error("output written for a CloudFormation template")
	}
}
