package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

func TestLooksLikeAtmosRoot(t *testing.T) {
	t.Run("atmos.yaml present", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "atmos.yaml"), "base_path: \".\"\n")
		if !LooksLikeAtmosRoot(dir) {
			t.Error("LooksLikeAtmosRoot = false, want true (atmos.yaml present)")
		}
	})

	t.Run("atmos.yml present", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "atmos.yml"), "base_path: \".\"\n")
		if !LooksLikeAtmosRoot(dir) {
			t.Error("LooksLikeAtmosRoot = false, want true (atmos.yml present)")
		}
	})

	t.Run("neither present", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "main.tf"), "")
		if LooksLikeAtmosRoot(dir) {
			t.Error("LooksLikeAtmosRoot = true, want false (no atmos.yaml/.yml)")
		}
	})

	t.Run("nonexistent dir", func(t *testing.T) {
		if LooksLikeAtmosRoot(filepath.Join(t.TempDir(), "does-not-exist")) {
			t.Error("LooksLikeAtmosRoot = true, want false (nonexistent dir)")
		}
	})
}

func TestLoadAtmosConfig(t *testing.T) {
	t.Run("defaults applied when omitted", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "atmos.yaml"), "base_path: \".\"\n")
		cfg, err := loadAtmosConfig(dir)
		if err != nil {
			t.Fatalf("loadAtmosConfig: %v", err)
		}
		if cfg.StacksBasePath != "stacks" {
			t.Errorf("StacksBasePath = %q, want %q", cfg.StacksBasePath, "stacks")
		}
		if cfg.ComponentsTerraformBasePath != "components/terraform" {
			t.Errorf("ComponentsTerraformBasePath = %q, want %q", cfg.ComponentsTerraformBasePath, "components/terraform")
		}
	})

	t.Run("explicit values honored", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "atmos.yaml"), `
stacks:
  base_path: "my-stacks"
components:
  terraform:
    base_path: "my-components/tf"
`)
		cfg, err := loadAtmosConfig(dir)
		if err != nil {
			t.Fatalf("loadAtmosConfig: %v", err)
		}
		if cfg.StacksBasePath != "my-stacks" {
			t.Errorf("StacksBasePath = %q, want %q", cfg.StacksBasePath, "my-stacks")
		}
		if cfg.ComponentsTerraformBasePath != "my-components/tf" {
			t.Errorf("ComponentsTerraformBasePath = %q, want %q", cfg.ComponentsTerraformBasePath, "my-components/tf")
		}
	})

	t.Run("missing atmos.yaml errors", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := loadAtmosConfig(dir); err == nil {
			t.Error("loadAtmosConfig on a dir with no atmos.yaml/.yml = nil error, want an error")
		}
	})
}

func TestDiscoverAtmosStaticStacks(t *testing.T) {
	dir := t.TempDir()
	stacksDir := filepath.Join(dir, "stacks")

	writeFile(t, filepath.Join(stacksDir, "catalog", "storage.yaml"), `
components:
  terraform:
    storage:
      vars:
        volume_type: gp3
`)
	writeFile(t, filepath.Join(stacksDir, "dev.yaml"), `
import:
  - catalog/storage
components:
  terraform:
    webapp:
      vars:
        instance_type: t3.micro
    storage:
      vars:
        size_gb: 20
`)
	writeFile(t, filepath.Join(stacksDir, "prod.yaml"), `
components:
  terraform:
    webapp:
      vars:
        instance_type: m5.large
`)
	// An import-only fragment sitting outside catalog/ — should be silently
	// skipped (no direct components), not an error.
	writeFile(t, filepath.Join(stacksDir, "shared-mixin.yaml"), `
import:
  - catalog/storage
`)

	pairs, err := discoverAtmosStaticStacks(stacksDir, true)
	if err != nil {
		t.Fatalf("discoverAtmosStaticStacks: %v", err)
	}

	var relPaths []string
	for _, p := range pairs {
		relPaths = append(relPaths, p.RelPath)
	}
	want := []string{"dev/storage", "dev/webapp", "prod/webapp"}
	if len(relPaths) != len(want) {
		t.Fatalf("got %v, want %v", relPaths, want)
	}
	for i, w := range want {
		if relPaths[i] != w {
			t.Errorf("relPaths[%d] = %q, want %q (full: %v)", i, relPaths[i], w, relPaths)
		}
	}
}

func TestResolveAtmosStackComponentVars(t *testing.T) {
	dir := t.TempDir()
	stackFile := filepath.Join(dir, "dev.yaml")
	writeFile(t, stackFile, `
components:
  terraform:
    webapp:
      vars:
        instance_type: t3.micro
`)

	t.Run("direct vars extracted", func(t *testing.T) {
		vars, err := resolveAtmosStackComponentVars(stackFile, "webapp")
		if err != nil {
			t.Fatalf("resolveAtmosStackComponentVars: %v", err)
		}
		if vars["instance_type"] != "t3.micro" {
			t.Errorf("vars[instance_type] = %v, want t3.micro", vars["instance_type"])
		}
	})

	t.Run("missing component returns empty not error", func(t *testing.T) {
		vars, err := resolveAtmosStackComponentVars(stackFile, "storage")
		if err != nil {
			t.Fatalf("resolveAtmosStackComponentVars: %v", err)
		}
		if len(vars) != 0 {
			t.Errorf("vars = %v, want empty for an undeclared component", vars)
		}
	})
}

// buildAtmosFixture writes an atmos-demo-shaped fixture (mirroring
// examples/atmos/basic/) under t.TempDir(): two Terraform components
// (webapp: aws_instance, storage: aws_ebs_volume) and three environment
// stacks each overriding the component's variable defaults.
func buildAtmosFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	writeFile(t, filepath.Join(dir, "atmos.yaml"), `
components:
  terraform:
    base_path: "components/terraform"
stacks:
  base_path: "stacks"
`)

	writeFile(t, filepath.Join(dir, "components/terraform/webapp/main.tf"), `
resource "aws_instance" "app" {
  ami           = "ami-0c55b159cbfafe1f0"
  instance_type = var.instance_type
}
`)
	writeFile(t, filepath.Join(dir, "components/terraform/webapp/variables.tf"), `
variable "instance_type" {
  type    = string
  default = "t3.micro"
}
`)

	writeFile(t, filepath.Join(dir, "components/terraform/storage/main.tf"), `
resource "aws_ebs_volume" "data" {
  availability_zone = "us-east-1a"
  size              = var.size_gb
  type              = var.volume_type
}
`)
	writeFile(t, filepath.Join(dir, "components/terraform/storage/variables.tf"), `
variable "size_gb" {
  type    = number
  default = 20
}

variable "volume_type" {
  type    = string
  default = "gp3"
}
`)

	writeFile(t, filepath.Join(dir, "stacks/catalog/storage.yaml"), `
components:
  terraform:
    storage:
      vars:
        volume_type: gp3
`)
	writeFile(t, filepath.Join(dir, "stacks/dev.yaml"), `
import:
  - catalog/storage
components:
  terraform:
    webapp:
      vars:
        instance_type: t3.micro
    storage:
      vars:
        size_gb: 20
        volume_type: gp3
`)
	writeFile(t, filepath.Join(dir, "stacks/staging.yaml"), `
import:
  - catalog/storage
components:
  terraform:
    webapp:
      vars:
        instance_type: t3.small
    storage:
      vars:
        size_gb: 50
        volume_type: gp3
`)
	writeFile(t, filepath.Join(dir, "stacks/prod.yaml"), `
import:
  - catalog/storage
components:
  terraform:
    webapp:
      vars:
        instance_type: m5.large
    storage:
      vars:
        size_gb: 200
        volume_type: io2
`)

	return dir
}

// flattenAtmosResources walks resources and their Children into a flat
// slice, mirroring flattenResources in terraform_state_test.go — needed
// because buildResourceTree may nest resources under a synthetic parent.
func flattenAtmosResources(resources []model.Resource) []model.Resource {
	var out []model.Resource
	for _, r := range resources {
		out = append(out, r)
		out = append(out, flattenAtmosResources(r.Children)...)
	}
	return out
}

func TestLoadAtmosInfrastructure_StaticFallback(t *testing.T) {
	dir := buildAtmosFixture(t)

	cfg, err := loadAtmosConfig(dir)
	if err != nil {
		t.Fatalf("loadAtmosConfig: %v", err)
	}

	pairs, err := discoverAtmosStaticStacks(filepath.Join(dir, cfg.StacksBasePath), true)
	if err != nil {
		t.Fatalf("discoverAtmosStaticStacks: %v", err)
	}
	if len(pairs) != 6 {
		t.Fatalf("len(pairs) = %d, want 6 (3 stacks x 2 components)", len(pairs))
	}

	resources, err := collectStaticAtmosResources(dir, cfg, pairs)
	if err != nil {
		t.Fatalf("collectStaticAtmosResources: %v", err)
	}
	flat := flattenAtmosResources(resources)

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
		{"dev/webapp", "ec2", "t3.micro", 0, ""},
		{"staging/webapp", "ec2", "t3.small", 0, ""},
		{"prod/webapp", "ec2", "m5.large", 0, ""},
		{"dev/storage", "ebs", "", 20, "gp3"},
		{"staging/storage", "ebs", "", 50, "gp3"},
		{"prod/storage", "ebs", "", 200, "io2"},
	}
	for _, c := range cases {
		r, ok := byStackAndType[c.stackPath+"|"+c.resType]
		if !ok {
			t.Errorf("no resource found for stack %q type %q (have: %v)", c.stackPath, c.resType, byStackAndType)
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
}

// TestLoadInfrastructure_RealAtmosDemoFixture runs the actual, committed
// examples/atmos/basic/ fixture (not a synthetic t.TempDir() copy) through
// the real public entry point, LoadInfrastructure — the same one
// cmd/cloudcosttree calls — end to end in static mode (no "atmos" binary is
// assumed to be on the test runner's PATH). This is the test that would
// catch examples/atmos/basic/ silently rotting out of sync with atmos.go.
func TestLoadInfrastructure_RealAtmosDemoFixture(t *testing.T) {
	fixture := filepath.Join("..", "..", "..", "examples", "atmos", "basic")
	if _, err := os.Stat(fixture); err != nil {
		t.Skipf("examples/atmos/basic not found at %s: %v", fixture, err)
	}

	infra, err := LoadInfrastructure(fixture, "")
	if err != nil {
		t.Fatalf("LoadInfrastructure(%s): %v", fixture, err)
	}

	flat := flattenAtmosResources(infra.Resources)
	stackPaths := map[string]bool{}
	for _, r := range flat {
		stackPaths[r.StackPath] = true
	}
	for _, want := range []string{"dev/webapp", "dev/storage", "staging/webapp", "staging/storage", "prod/webapp", "prod/storage"} {
		if !stackPaths[want] {
			t.Errorf("missing expected StackPath %q in real fixture output (got: %v)", want, stackPaths)
		}
	}
}

// TestLoadInfrastructure_RealAtmosDemoAdvancedFixture runs the larger,
// multi-region examples/atmos/advanced/ fixture (7 components x 4
// stacks = 28 stack/component pairs, spanning 12 distinct billable AWS
// resource types, with a real multi-level catalog+mixin import hierarchy)
// through the same real public entry point as the simpler fixture test
// above. Unlike that one, this is the "not just mini infras" complexity
// check: it asserts every stack is present and that a representative
// resource from each of the 7 component kinds resolved with the right
// per-region/per-tier attribute values, confirming the static fallback
// scales past a two-component toy example.
func TestLoadInfrastructure_RealAtmosDemoAdvancedFixture(t *testing.T) {
	fixture := filepath.Join("..", "..", "..", "examples", "atmos", "advanced")
	if _, err := os.Stat(fixture); err != nil {
		t.Skipf("examples/atmos/advanced not found at %s: %v", fixture, err)
	}

	infra, err := LoadInfrastructure(fixture, "")
	if err != nil {
		t.Fatalf("LoadInfrastructure(%s): %v", fixture, err)
	}

	flat := flattenAtmosResources(infra.Resources)
	byStackAndType := map[string]model.Resource{}
	for _, r := range flat {
		byStackAndType[r.StackPath+"|"+r.Type] = r
	}

	stacks := []string{"dev", "staging", "prod-us-east-1", "prod-eu-west-1"}
	components := []string{"web", "database", "cache", "storage", "api", "messaging", "edge"}

	wantStackPaths := map[string]bool{}
	for _, stack := range stacks {
		for _, component := range components {
			wantStackPaths[stack+"/"+component] = true
		}
	}
	gotStackPaths := map[string]bool{}
	for _, r := range flat {
		gotStackPaths[r.StackPath] = true
	}
	for want := range wantStackPaths {
		if !gotStackPaths[want] {
			t.Errorf("missing expected StackPath %q (got: %v)", want, gotStackPaths)
		}
	}

	cases := []struct {
		stackPath  string
		resType    string
		checkField string
		want       interface{}
	}{
		{"dev/web", "ec2", "InstanceType", "t3.micro"},
		{"staging/web", "ec2", "InstanceType", "t3.small"},
		{"prod-us-east-1/web", "ec2", "InstanceType", "m5.large"},
		{"prod-eu-west-1/web", "ec2", "InstanceType", "m5.xlarge"},
		{"dev/database", "rds", "InstanceType", "db.t3.micro"},
		{"prod-eu-west-1/database", "rds", "InstanceType", "db.m5.xlarge"},
		{"prod-us-east-1/database", "rds", "MultiAZ", true},
		{"dev/database", "rds", "MultiAZ", false},
		{"dev/storage", "ebs", "VolumeType", "gp3"},
		{"prod-eu-west-1/storage", "ebs", "VolumeType", "io2"},
		{"dev/storage", "ebs", "Region", "us-east-1"},
		{"prod-eu-west-1/storage", "ebs", "Region", "eu-west-1"},
		{"dev/api", "lambda_function", "LambdaMemoryMB", 128},
		{"prod-us-east-1/api", "lambda_function", "LambdaMemoryMB", 1024},
		{"dev/api", "dynamodb_table", "DynamoRCU", 5},
		{"prod-us-east-1/api", "dynamodb_table", "DynamoMode", "on-demand"},
		{"dev/cache", "elasticache_cluster", "Region", "us-east-1"},
		{"prod-eu-west-1/cache", "elasticache_cluster", "Region", "eu-west-1"},
		{"dev/messaging", "sqs", "Region", "us-east-1"},
		{"dev/messaging", "sns", "Region", "us-east-1"},
		{"dev/edge", "alb", "Region", "us-east-1"},
		{"dev/edge", "nat_gateway", "Region", "us-east-1"},
		{"dev/edge", "cloudfront_distribution", "Region", "us-east-1"},
	}
	for _, c := range cases {
		r, ok := byStackAndType[c.stackPath+"|"+c.resType]
		if !ok {
			t.Errorf("no resource found for stack %q type %q", c.stackPath, c.resType)
			continue
		}
		var got interface{}
		switch c.checkField {
		case "InstanceType":
			got = r.InstanceType
		case "MultiAZ":
			got = r.MultiAZ
		case "VolumeType":
			got = r.VolumeType
		case "Region":
			got = r.Region
		case "LambdaMemoryMB":
			got = r.LambdaMemoryMB
		case "DynamoRCU":
			got = r.DynamoRCU
		case "DynamoMode":
			got = r.DynamoMode
		}
		if got != c.want {
			t.Errorf("%s (%s).%s = %v, want %v", c.stackPath, c.resType, c.checkField, got, c.want)
		}
	}
}

func TestLoadInfrastructure_RoutesAtmosRootBeforeTerragrunt(t *testing.T) {
	dir := buildAtmosFixture(t)

	if !LooksLikeAtmosRoot(dir) {
		t.Fatal("LooksLikeAtmosRoot on a fixture atmos.yaml root = false, want true")
	}
	if LooksLikeTerragruntRoot(dir) {
		t.Error("LooksLikeTerragruntRoot on an Atmos-only root = true, want false (no terragrunt.hcl anywhere)")
	}
	if LooksLikePlainTerraformDir(dir) {
		t.Error("LooksLikePlainTerraformDir on an Atmos root's own top directory = true, want false (its .tf files live under components/terraform/*, not directly in dir)")
	}

	infra, err := LoadInfrastructure(dir, "")
	if err != nil {
		t.Fatalf("LoadInfrastructure on an Atmos root: %v", err)
	}
	if len(infra.Resources) == 0 {
		t.Error("LoadInfrastructure on an Atmos root returned no resources")
	}
}
