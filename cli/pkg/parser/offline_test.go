package parser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// fakeToolsOnPath puts executables named after each tool first on PATH;
// running any of them creates <dir>/<tool>.ran. Returns dir.
func fakeToolsOnPath(t *testing.T, tools ...string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fakes need a POSIX shell")
	}
	dir := t.TempDir()
	for _, tool := range tools {
		script := "#!/bin/sh\ntouch '" + filepath.Join(dir, tool+".ran") + "'\nexit 1\n"
		if err := os.WriteFile(filepath.Join(dir, tool), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func assertNotRun(t *testing.T, dir string, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := os.Stat(filepath.Join(dir, tool+".ran")); err == nil {
			t.Errorf("offline mode ran %q; it must go straight to the static scan", tool)
		}
	}
}

// Offline Terragrunt and Atmos never try the live plan, even with the
// binary on PATH (measured: without credentials the live attempt costs
// 52-56 s before it falls back to the same static scan).
func TestLoadInfrastructureWithOfflineSkipsLiveTerragrunt(t *testing.T) {
	fixture := filepath.Join("..", "..", "..", "examples", "terragrunt", "terragrunt-demo")
	if _, err := os.Stat(fixture); err != nil {
		t.Skipf("examples/terragrunt/terragrunt-demo not found: %v", err)
	}
	fakes := fakeToolsOnPath(t, "terragrunt", "terraform", "tofu")

	infra, err := LoadInfrastructureWith(fixture, "", LoadOptions{Offline: true})
	if err != nil {
		t.Fatalf("offline Terragrunt: %v", err)
	}
	if len(infra.Resources) == 0 {
		t.Fatal("offline Terragrunt scan found no resources")
	}
	assertNotRun(t, fakes, "terragrunt", "terraform", "tofu")
}

func TestLoadInfrastructureWithOfflineSkipsLiveAtmos(t *testing.T) {
	fixture := filepath.Join("..", "..", "..", "examples", "atmos", "basic")
	if _, err := os.Stat(fixture); err != nil {
		t.Skipf("examples/atmos/basic not found: %v", err)
	}
	fakes := fakeToolsOnPath(t, "atmos", "terraform", "tofu")

	infra, err := LoadInfrastructureWith(fixture, "", LoadOptions{Offline: true})
	if err != nil {
		t.Fatalf("offline Atmos: %v", err)
	}
	if len(infra.Resources) == 0 {
		t.Fatal("offline Atmos scan found no resources")
	}
	assertNotRun(t, fakes, "atmos", "terraform", "tofu")
}

func TestAuthFailureReasonOffline(t *testing.T) {
	got := authFailureReason(offlineAuthFailure)
	if !strings.Contains(got, "without AWS credentials by design") {
		t.Errorf("authFailureReason(offline) = %q, want the offline explanation", got)
	}
}

// offlineTestEnv removes every AWS credential source and points
// AWS_PROFILE at a profile that doesn't exist: an offline plan must not
// care.
func offlineTestEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_DEFAULT_PROFILE", "TF_DATA_DIR"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	t.Setenv("AWS_PROFILE", "cloudcosttree-no-such-profile")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", os.DevNull)
	t.Setenv("AWS_CONFIG_FILE", os.DevNull)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
}

func requireLiveTF(t *testing.T) {
	t.Helper()
	if os.Getenv("CCT_TERRAFORM_LIVE_TEST") == "" {
		t.Skip("set CCT_TERRAFORM_LIVE_TEST=1 to run the live offline-plan tests")
	}
	if _, err := ResolveTFBinary(t.TempDir()); err != nil {
		t.Skipf("no terraform/tofu binary: %v", err)
	}
}

// An S3 backend with no credentials fails at init in a normal run
// (measured); offline overrides it to local, plans, and leaves nothing
// behind but the lock file it may write.
func TestOfflinePlanS3BackendNoCredentials(t *testing.T) {
	requireLiveTF(t)
	offlineTestEnv(t)

	dir := t.TempDir()
	mainTF := `terraform {
  backend "s3" {
    bucket = "cloudcosttree-no-such-bucket"
    key    = "app.tfstate"
    region = "us-east-1"
  }
}

provider "aws" {
  region  = "us-east-1"
  profile = "cloudcosttree-no-such-profile"
}

resource "aws_instance" "web" {
  ami           = "ami-0123456789abcdef0"
  instance_type = "t3.micro"
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(mainTF), 0o600); err != nil {
		t.Fatal(err)
	}

	infra, err := LoadInfrastructureWith(dir, "", LoadOptions{Offline: true})
	if err != nil {
		t.Fatalf("offline plan with an S3 backend and no credentials: %v", err)
	}
	found := false
	for _, r := range infra.Resources {
		if r.Name == "web" {
			found = true
		}
	}
	if !found {
		t.Errorf("aws_instance.web missing from the offline plan: %+v", infra.Resources)
	}

	for _, leftover := range []string{".terraform", offlineOverrideFile, "tfplan", "terraform.tfstate"} {
		if _, err := os.Stat(filepath.Join(dir, leftover)); err == nil {
			t.Errorf("offline plan left %s in the analyzed directory", leftover)
		}
	}
}

// A data source that needs a real AWS lookup can't be planned offline: the
// error names it and says why (no credentials by design), not "your
// credentials are invalid".
func TestOfflinePlanDataSourceNeedsAWS(t *testing.T) {
	requireLiveTF(t)
	offlineTestEnv(t)

	dir := t.TempDir()
	mainTF := `provider "aws" {
  region = "us-east-1"
}

data "aws_ami" "al2023" {
  most_recent = true
  owners      = ["amazon"]
}

resource "aws_instance" "web" {
  ami           = data.aws_ami.al2023.id
  instance_type = "t3.micro"
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(mainTF), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := LoadInfrastructureWith(dir, "", LoadOptions{Offline: true})
	var dsErr *DataSourceLookupError
	if !errors.As(err, &dsErr) {
		t.Fatalf("want a DataSourceLookupError, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "aws_ami") || !strings.Contains(err.Error(), "by design") {
		t.Errorf("error should name data.aws_ami and the offline reason, got:\n%v", err)
	}
}

// A registry that can't be reached is a network problem, never "an error
// in your .tf files" (seen live: OpenTofu with registry.opentofu.org
// blocked by a proxy).
func TestIsInitDownloadFailure(t *testing.T) {
	tofu := `tofu init -input=false -no-color failed: exit status 1: Error: Failed to resolve provider packages

Could not resolve provider hashicorp/aws: could not connect to
registry.opentofu.org: failed to request discovery document`
	if !isInitDownloadFailure(tofu) {
		t.Error("OpenTofu's unreachable-registry init error should be a download failure")
	}
	if isInitDownloadFailure(`Error: Unsupported argument

An argument named "instance_typo" is not expected here.`) {
		t.Error("a configuration error is not a download failure")
	}
}

func TestProfileRegion(t *testing.T) {
	cfg := "[default]\nregion = us-east-1\n\n[profile dev]\noutput = json\nregion = eu-west-1\n\n[profile other]\nregion=sa-east-1\n"
	cases := map[string]string{"default": "us-east-1", "dev": "eu-west-1", "other": "sa-east-1", "missing": ""}
	for profile, want := range cases {
		if got := profileRegion(cfg, profile); got != want {
			t.Errorf("profileRegion(%q) = %q, want %q", profile, got, want)
		}
	}
}

func TestOfflineRegion(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config")
	if err := os.WriteFile(cfgPath, []byte("[profile dev]\nregion = eu-west-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		env  []string
		want string
	}{
		{[]string{"AWS_REGION=us-west-2", "AWS_PROFILE=dev", "AWS_CONFIG_FILE=" + cfgPath}, "us-west-2"},
		{[]string{"AWS_DEFAULT_REGION=ap-south-1", "AWS_PROFILE=dev", "AWS_CONFIG_FILE=" + cfgPath}, "ap-south-1"},
		{[]string{"AWS_PROFILE=dev", "AWS_CONFIG_FILE=" + cfgPath}, "eu-west-1"},
		{[]string{"AWS_CONFIG_FILE=" + cfgPath}, ""},
	}
	for _, c := range cases {
		if got := offlineRegion(c.env, ""); got != c.want {
			t.Errorf("offlineRegion(%v) = %q, want %q", c.env, got, c.want)
		}
	}
	// The provider block's own profile wins over AWS_PROFILE.
	if got := offlineRegion([]string{"AWS_PROFILE=other", "AWS_CONFIG_FILE=" + cfgPath}, "dev"); got != "eu-west-1" {
		t.Errorf("provider profile dev: region %q, want eu-west-1", got)
	}
}

// A repository's own override.tf that sets an S3 backend, TF_WORKSPACE
// naming a workspace only the real backend has, TF_CLI_ARGS_init with a
// -backend-config, and a region that only the profile carries: the
// offline plan still plans locally.
func TestOfflinePlanIgnoresRepoOverridesAndShellSettings(t *testing.T) {
	requireLiveTF(t)
	offlineTestEnv(t)

	awsConfig := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(awsConfig, []byte("[profile cloudcosttree-no-such-profile]\nregion = eu-west-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", awsConfig)
	t.Setenv("AWS_REGION", "")
	os.Unsetenv("AWS_REGION")
	t.Setenv("AWS_DEFAULT_REGION", "")
	os.Unsetenv("AWS_DEFAULT_REGION")
	t.Setenv("TF_WORKSPACE", "prod")
	t.Setenv("TF_CLI_ARGS_init", "-backend-config=bucket=cloudcosttree-no-such-bucket")

	dir := t.TempDir()
	files := map[string]string{
		"main.tf":     "provider \"aws\" {}\n\nresource \"aws_instance\" \"web\" {\n  ami           = \"ami-0123456789abcdef0\"\n  instance_type = \"t3.micro\"\n}\n",
		"override.tf": "terraform {\n  backend \"s3\" {\n    bucket = \"cloudcosttree-no-such-bucket\"\n    key    = \"k\"\n    region = \"us-east-1\"\n  }\n}\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	infra, err := LoadInfrastructureWith(dir, "", LoadOptions{Offline: true, Kind: "terraform"})
	if err != nil {
		t.Fatalf("offline plan: %v", err)
	}
	if len(infra.Resources) == 0 {
		t.Fatal("no resources")
	}
	if infra.Resources[0].Region != "" && infra.Resources[0].Region != "eu-west-1" {
		t.Errorf("region = %q, want the profile's eu-west-1", infra.Resources[0].Region)
	}
}

// A root emptied of priceable resources is ErrNoSupportedResources, which
// the hook reads as $0, not as a failure.
func TestOfflinePlanEmptyRootIsNoSupportedResources(t *testing.T) {
	requireLiveTF(t)
	offlineTestEnv(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte("provider \"aws\" {\n  region = \"us-east-1\"\n}\n\nvariable \"x\" {\n  default = 1\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadInfrastructureWith(dir, "", LoadOptions{Offline: true})
	if !errors.Is(err, ErrNoSupportedResources) {
		t.Fatalf("want ErrNoSupportedResources, got %v", err)
	}
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Sources built from Terragrunt's path functions resolve; anything else
// is unresolved, not mistaken for a remote source.
func TestReadTerragruntUnitConfigEvaluatesPathFunctions(t *testing.T) {
	repo := t.TempDir()
	writeFiles(t, repo, map[string]string{"root.hcl": "", "live/dev/app/x": ""})
	unit := filepath.Join(repo, "live", "dev", "app")
	cases := map[string]string{
		`"${get_repo_root()}/modules/vpc"`:                     filepath.Join(repo, "modules", "vpc"),
		`"${get_repo_root()}//modules/vpc"`:                    filepath.Join(repo, "modules", "vpc"),
		`"${get_terragrunt_dir()}/../../../modules/vpc"`:       filepath.Join(repo, "modules", "vpc"),
		`"${get_path_to_repo_root()}/modules/vpc"`:             filepath.Join(repo, "modules", "vpc"),
		`"${dirname(find_in_parent_folders("root.hcl"))}/m/v"`: filepath.Join(repo, "m", "v"),
	}
	for expr, want := range cases {
		hcl := "terraform {\n  source = " + expr + "\n}\n"
		if err := os.WriteFile(filepath.Join(unit, "terragrunt.hcl"), []byte(hcl), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := readTerragruntUnitConfig(filepath.Join(unit, "terragrunt.hcl"), repo)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		dir, problem := terragruntUnitModule(unit, cfg)
		if problem != "" || dir != filepath.Clean(want) {
			t.Errorf("%s: module %q (problem %q), want %q", expr, dir, problem, want)
		}
	}

	for expr, wantProblem := range map[string]string{
		`"${local.base}/vpc"`:                    "isn't a path the offline scan can work out",
		`"git::https://example.com/m.git//vpc"`:  "is remote",
		`"${get_parent_terragrunt_dir()}/m"`:     "isn't a path the offline scan can work out",
		`"tfr:///terraform-aws-modules/vpc/aws"`: "is remote",
	} {
		hcl := "terraform {\n  source = " + expr + "\n}\n"
		if err := os.WriteFile(filepath.Join(unit, "terragrunt.hcl"), []byte(hcl), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := readTerragruntUnitConfig(filepath.Join(unit, "terragrunt.hcl"), repo)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if _, problem := terragruntUnitModule(unit, cfg); !strings.Contains(problem, wantProblem) {
			t.Errorf("%s: problem %q, want it to say %q", expr, problem, wantProblem)
		}
	}
}

// Offline, a unit whose module doesn't parse (or whose terragrunt.hcl
// doesn't) is an error, never $0; outside offline it stays a skipped
// warning, as before.
func TestOfflineTerragruntBrokenUnitIsAnError(t *testing.T) {
	cases := map[string]map[string]string{
		"module syntax error": {
			"live/app/terragrunt.hcl": "terraform {\n  source = \"../../modules/q\"\n}\n",
			"modules/q/main.tf":       "resource \"aws_sqs_queue\" \"q\" {\n",
		},
		"missing module": {
			"live/app/terragrunt.hcl": "terraform {\n  source = \"../../modules/none\"\n}\n",
		},
		"terragrunt.hcl syntax error": {
			"live/app/terragrunt.hcl": "terraform {\n  source = \"../../modules/q\"\n",
			"modules/q/main.tf":       "resource \"aws_sqs_queue\" \"q\" {}\n",
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, files)
			_, err := LoadInfrastructureWith(filepath.Join(dir, "live", "app"), "", LoadOptions{Offline: true, Kind: "terragrunt"})
			if err == nil || errors.Is(err, ErrNoSupportedResources) {
				t.Fatalf("offline: err = %v, want a real error (not $0)", err)
			}
		})
	}
}

func TestOfflineAtmosBrokenComponentIsAnError(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"atmos.yaml":                     "components:\n  terraform:\n    base_path: components/terraform\nstacks:\n  base_path: stacks\n",
		"stacks/dev.yaml":                "components:\n  terraform:\n    q: {}\n",
		"components/terraform/q/main.tf": "resource \"aws_sqs_queue\" \"q\" {\n",
	})
	_, err := LoadInfrastructureWith(dir, "", LoadOptions{Offline: true, Kind: "atmos"})
	if err == nil || errors.Is(err, ErrNoSupportedResources) {
		t.Fatalf("offline: err = %v, want a real error (not $0)", err)
	}
}

func TestOfflineOverrideFor(t *testing.T) {
	dir := t.TempDir()
	plain := offlineOverrideFor(dir, "")
	if strings.Contains(plain, "assume_role") {
		t.Errorf("no assume_role in the root, yet the override has one:\n%s", plain)
	}
	for _, want := range []string{"allowed_account_ids         = null", "forbidden_account_ids       = null", `backend "local"`} {
		if !strings.Contains(plain, want) {
			t.Errorf("override lacks %q:\n%s", want, plain)
		}
	}

	writeFiles(t, dir, map[string]string{"providers.tf": `provider "aws" {
  region = "us-east-1"
  assume_role {
    role_arn = "arn:aws:iam::123456789012:role/deploy"
  }
  assume_role_with_web_identity {
    role_arn                = "arn:aws:iam::123456789012:role/ci"
    web_identity_token_file = "/token"
  }
}

provider "aws" {
  alias = "other"
  default_tags {
    tags = {}
  }
}
`})
	got := offlineOverrideFor(dir, "")
	if !strings.Contains(got, "assume_role {\n    role_arn = \"\"\n  }") || !strings.Contains(got, "assume_role_with_web_identity {\n    role_arn           = \"\"\n    web_identity_token = \"cloudcosttree\"\n  }") {
		t.Errorf("override doesn't replace the assume_role blocks:\n%s", got)
	}
	if strings.Contains(got, "default_tags") {
		t.Errorf("an aliased provider's blocks leaked into the override:\n%s", got)
	}
}

// A root whose provider assumes a role and pins its account plans offline
// (the override replaces both; without it the provider calls STS).
func TestOfflinePlanProviderAssumesRole(t *testing.T) {
	requireLiveTF(t)
	offlineTestEnv(t)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"main.tf": `provider "aws" {
  region              = "us-east-1"
  allowed_account_ids = ["123456789012"]
  assume_role {
    role_arn = "arn:aws:iam::123456789012:role/deploy"
  }
}

resource "aws_instance" "web" {
  ami           = "ami-0123456789abcdef0"
  instance_type = "t3.micro"
}
`})
	infra, err := LoadInfrastructureWith(dir, "", LoadOptions{Offline: true, Kind: "terraform"})
	if err != nil {
		t.Fatalf("offline plan: %v", err)
	}
	if len(infra.Resources) == 0 {
		t.Fatal("no resources")
	}
}

// The static scan follows local module calls: a resource in a module the
// unit's module calls is priced, with the call's arguments applied.
func TestStaticScanFollowsLocalModuleCalls(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"live/app/terragrunt.hcl": "terraform {\n  source = \"../../modules/vpc\"\n}\ninputs = {\n  size = \"m5.xlarge\"\n}\n",
		"modules/vpc/main.tf":     "variable \"size\" {}\nmodule \"web\" {\n  source = \"../web\"\n  type   = var.size\n}\nmodule \"remote\" {\n  source = \"git::https://example.com/x.git\"\n}\n",
		"modules/web/main.tf":     "variable \"type\" { default = \"t3.micro\" }\nresource \"aws_instance\" \"w\" {\n  ami           = \"ami-1\"\n  instance_type = var.type\n}\nresource \"aws_nat_gateway\" \"n\" {}\n",
	})
	infra, err := LoadInfrastructureWith(filepath.Join(dir, "live", "app"), "", LoadOptions{Offline: true, Kind: "terragrunt"})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for _, r := range rs {
			found[r.Type] = r.InstanceType
			walk(r.Children)
		}
	}
	walk(infra.Resources)
	if _, ok := found["nat_gateway"]; !ok {
		t.Errorf("the nested module's NAT gateway is missing: %v", found)
	}
	if found["ec2"] != "m5.xlarge" {
		t.Errorf("instance type %q, want m5.xlarge passed down from the unit's inputs (types: %v)", found["ec2"], found)
	}
}
