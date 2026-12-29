package parser

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cfnyaml"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
	"gopkg.in/yaml.v3"
)

// LoadOptions changes how LoadInfrastructureWith reads an input. The zero
// value is LoadInfrastructure's own behaviour.
type LoadOptions struct {
	// Offline never uses cloud credentials, never touches remote state and
	// never takes a state lock:
	//   - a plain Terraform/OpenTofu directory is planned with its backend
	//     overridden to "local" (so it plans from empty state: the cost of
	//     the whole configuration as written) and its provider "aws" block
	//     pointed at throwaway credentials, with -refresh=false -lock=false;
	//   - a Terragrunt or Atmos root goes straight to the static scan,
	//     skipping the live plan (which, without credentials, only fails
	//     slowly: measured 52-56 s before falling back).
	// For a plain Terraform directory, path must be a disposable copy (the
	// pre-commit hook's checkout of the index): Offline writes an override
	// file and, when the directory has none, a .terraform.lock.hcl into it.
	// The working directory Terraform keeps (.terraform) goes to a
	// temporary TF_DATA_DIR, never into path.
	// The static scan is strict when Offline: a Terragrunt unit or an
	// Atmos stack/component module that can't be read is an error, not a
	// skipped warning, so a commit that breaks one never reads as a cost
	// drop.
	Offline bool

	// Kind, when set, says what a directory is instead of detecting it:
	// "terraform", "terragrunt" or "atmos". A root module that also has
	// Terragrunt units below it is otherwise read as the Terragrunt tree.
	Kind string

	// RepoRoot is the repository the path belongs to, for a Terragrunt
	// source that uses get_repo_root() (the pre-commit hook analyzes a copy
	// without a .git). "" looks for the .git above the unit.
	RepoRoot string
}

// ErrNoSupportedResources is wrapped by the error every loader returns when
// the input holds nothing it can price (a root emptied by a change, only
// free or unsupported resources): a cost of $0, not a failure, to a caller
// comparing two versions.
var ErrNoSupportedResources = i18n.Errorf("no supported resources")

// LoadInfrastructureWith is LoadInfrastructure with options.
func LoadInfrastructureWith(path, paramsPath string, opts LoadOptions) (model.Infrastructure, error) {
	switch opts.Kind {
	case "":
	case "terraform":
		if opts.Offline {
			return loadTerraformInfrastructureOffline(path)
		}
		return loadTerraformInfrastructure(path)
	case "terragrunt":
		return loadTerragruntInfrastructureMode(path, opts.Offline, opts.RepoRoot)
	case "atmos":
		return loadAtmosInfrastructureMode(path, opts.Offline)
	default:
		return model.Infrastructure{}, i18n.Errorf("unknown kind %q", opts.Kind)
	}
	if !opts.Offline {
		return LoadInfrastructure(path, paramsPath)
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		switch {
		case LooksLikeAtmosRoot(path):
			return loadAtmosInfrastructureMode(path, true)
		case LooksLikeTerragruntRoot(path):
			return loadTerragruntInfrastructureMode(path, true, opts.RepoRoot)
		case LooksLikePlainTerraformDir(path):
			return loadTerraformInfrastructureOffline(path)
		}
		return loadTerragruntInfrastructureMode(path, true, opts.RepoRoot)
	}
	if tfsource.IsSourceFile(path) {
		return loadTerraformInfrastructureOffline(path)
	}
	// Every other format (state, CloudFormation, Pulumi, Kubernetes, this
	// tool's own YAML/JSON) is read from the file alone: already offline.
	return LoadInfrastructure(path, paramsPath)
}

// offlineOverrideFile is written into the planned directory for the length
// of an offline plan. Terraform and OpenTofu both merge a *_override.tf
// file into the real blocks: the backend becomes "local" (also replacing
// a `cloud {}` block) and the unaliased provider "aws" gets throwaway
// credentials and skips every call authentication would make. Checked
// against Terraform 1.15.6 and OpenTofu 1.13.11 with no provider block, an
// S3 backend with a missing profile, and a cloud block: all plan.
// Aliased providers keep their own credentials (the same documented limit
// as retryPlanCredentialFree).
// The name sorts after any override file a repository has of its own
// (override.tf, zz_override.tf): Terraform merges override files in
// lexical order, so the last one wins.
const offlineOverrideFile = "zzzz_cloudcosttree_offline_override.tf"

// offlineOverrideFor is the override for the root module in dir (see
// awsProviderAuthOverride for the account-ID lists and assume_role blocks).
func offlineOverrideFor(dir, endpoints string) string {
	return `terraform {
  backend "local" {}
}

` + throwawayProviderOverride("cloudcosttree-offline", defaultAWSProviderBlocks(dir), endpoints)
}

// throwawayProviderOverride is the provider "aws" block of an offline plan
// or a credential-free retry: throwaway keys named key, every call
// authentication would make skipped, the profile cleared, the account
// lists and assume_role blocks neutralized (awsProviderAuthOverride, from
// nested: the nested block types the real provider has), and endpoints
// (the data-source mock's, or "").
func throwawayProviderOverride(key string, nested map[string]bool, endpoints string) string {
	return `provider "aws" {
  profile                     = ""
  access_key                  = "` + key + `"
  secret_key                  = "` + key + `"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_region_validation      = true
` + awsProviderAuthOverride(nested) + endpoints + "}\n"
}

// awsProviderAuthOverride is what keeps a provider's own account and role
// settings from failing a plan with throwaway keys.
// allowed_account_ids/forbidden_account_ids are cleared (no account ID is
// looked up, so either one fails the plan). A nested block in an override
// replaces the original blocks of its type, so an assume_role or
// assume_role_with_web_identity block the provider has is replaced with
// one that assumes nothing (an empty role_arn): otherwise the provider
// calls STS with the throwaway keys. The web-identity one also needs a
// token, or provider 5.x and 6.x reject the block (a stand-in string; with
// no role it is never sent). Each block is only written when the provider
// has it: a provider version too old to know it would reject it. Checked
// with the AWS provider 5.100 and 6.75, with and without the blocks in the
// real provider.
func awsProviderAuthOverride(nested map[string]bool) string {
	out := "  allowed_account_ids         = null\n  forbidden_account_ids       = null\n"
	if nested["assume_role"] {
		out += "\n  assume_role {\n    role_arn = \"\"\n  }\n"
	}
	if nested["assume_role_with_web_identity"] {
		out += "\n  assume_role_with_web_identity {\n    role_arn           = \"\"\n    web_identity_token = \"cloudcosttree\"\n  }\n"
	}
	return out
}

// defaultAWSProviderProfile is the literal profile the unaliased provider
// "aws" block in dir sets, "" for none.
func defaultAWSProviderProfile(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() || !tfsource.IsSourceFile(e.Name()) {
			continue
		}
		body, err := parseHCLBody(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		for _, block := range body.Blocks {
			if block.Type != "provider" || len(block.Labels) != 1 || block.Labels[0] != "aws" {
				continue
			}
			if _, aliased := block.Body.Attributes["alias"]; aliased {
				continue
			}
			if attr, ok := block.Body.Attributes["profile"]; ok {
				if p, ok := literalStringValue(attr.Expr); ok {
					return p
				}
			}
		}
	}
	return ""
}

// defaultAWSProviderBlocks is the set of nested block types in the
// unaliased provider "aws" blocks of the .tf/.tofu files in dir, and of its
// .tf.json files (Atmos writes a stack's `providers` section, where an
// assume_role often sits, to providers_override.tf.json).
func defaultAWSProviderBlocks(dir string) map[string]bool {
	out := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(e.Name()), ".tf.json") {
			jsonAWSProviderBlocks(filepath.Join(dir, e.Name()), out)
			continue
		}
		if !tfsource.IsSourceFile(e.Name()) {
			continue
		}
		body, err := parseHCLBody(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		for _, block := range body.Blocks {
			if block.Type != "provider" || len(block.Labels) != 1 || block.Labels[0] != "aws" {
				continue
			}
			if _, aliased := block.Body.Attributes["alias"]; aliased {
				continue
			}
			for _, nb := range block.Body.Blocks {
				out[nb.Type] = true
			}
		}
	}
	return out
}

// awsProviderBlocksIn is defaultAWSProviderBlocks over several folders.
func awsProviderBlocksIn(dirs []string) map[string]bool {
	out := map[string]bool{}
	for _, d := range dirs {
		for k := range defaultAWSProviderBlocks(d) {
			out[k] = true
		}
	}
	return out
}

// jsonAWSProviderBlocks adds to out the keys of the unaliased provider
// "aws" in a .tf.json file whose value is an object or a list of objects
// (JSON doesn't tell a nested block from an object attribute; for the
// blocks awsProviderAuthOverride replaces, there is no such attribute).
// Terraform's JSON syntax allows `"provider": {"aws": {...}}`, with a list
// at either level.
func jsonAWSProviderBlocks(path string, out map[string]bool) {
	src, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var doc map[string]any
	if json.Unmarshal(src, &doc) != nil {
		return
	}
	var providers []map[string]any
	for _, p := range jsonObjects(doc["provider"]) {
		providers = append(providers, jsonObjects(p["aws"])...)
	}
	for _, aws := range providers {
		if _, aliased := aws["alias"]; aliased {
			continue
		}
		for k, v := range aws {
			if len(jsonObjects(v)) > 0 {
				out[k] = true
			}
		}
	}
}

// jsonObjects is v as a list of JSON objects: v itself when it is one, its
// object elements when it is a list, nil otherwise.
func jsonObjects(v any) []map[string]any {
	switch t := v.(type) {
	case map[string]any:
		return []map[string]any{t}
	case []any:
		var out []map[string]any
		for _, e := range t {
			if m, ok := e.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

// offlineAuthFailure stands in for an AWS error in the errors an offline
// plan returns: there was no credentials failure, credentials were never
// used (see authFailureReason).
const offlineAuthFailure = "cloudcosttree offline: no AWS credentials used"

// offlinePluginCacheEnv is the provider cache an offline plan uses when the
// user has none: every offline plan starts from a fresh TF_DATA_DIR, so
// without a cache each one would download the AWS provider again (about
// 650 MB, 23-27 s measured; 2.6-3.3 s with the cache).
func offlinePluginCacheEnv(env []string) []string {
	for _, kv := range env {
		if strings.HasPrefix(kv, "TF_PLUGIN_CACHE_DIR=") && kv != "TF_PLUGIN_CACHE_DIR=" {
			return append(env, "TF_PLUGIN_CACHE_MAY_BREAK_DEPENDENCY_LOCK_FILE=true")
		}
	}
	dir := homeCacheDir("tf-plugin-cache")
	if dir == "" || os.MkdirAll(dir, 0o755) != nil {
		return env
	}
	// MAY_BREAK: without it Terraform ignores the cache whenever the
	// directory has no lock file (or one without this platform's hashes)
	// and downloads anyway. The lock file it writes lands in the disposable
	// copy, never in the user's repository.
	return append(env, "TF_PLUGIN_CACHE_DIR="+dir, "TF_PLUGIN_CACHE_MAY_BREAK_DEPENDENCY_LOCK_FILE=true")
}

// homeCacheDir is ~/.cloudcosttree/<name>, or "" without a home directory.
func homeCacheDir(name string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".cloudcosttree", name)
}

// loadTerraformInfrastructureOffline plans path's directory offline (see
// LoadOptions.Offline).
func loadTerraformInfrastructureOffline(path string) (model.Infrastructure, error) {
	dir := terraformConfigDir(path)
	bin, err := ResolveTFBinary(dir)
	if err != nil {
		return model.Infrastructure{}, err
	}

	dataDir, err := os.MkdirTemp("", "cloudcosttree-tfdata-")
	if err != nil {
		return model.Infrastructure{}, i18n.Errorf("could not create a temporary Terraform data directory: %w", err)
	}
	defer os.RemoveAll(dataDir)

	// The mock starts before the override is written (its endpoints go
	// in it); it reads the modules the init below installs only when the
	// plan sends its first EC2 request (awsmock.Config.BlockedEC2Actions).
	overridePath := filepath.Join(dir, offlineOverrideFile)
	setStandInData(nil)
	mock := startDataSourceMock(dir, dataDir)
	if mock != nil {
		defer mock.Close()
	}
	if err := os.WriteFile(overridePath, []byte(offlineOverrideFor(dir, mockEndpoints(mock))), 0o600); err != nil {
		return model.Infrastructure{}, i18n.Errorf("could not write the offline override: %w", err)
	}
	defer os.Remove(overridePath)

	// The plan file lives next to the data directory, outside dir.
	planPath := filepath.Join(dataDir, "tfplan")

	// The region a named profile carried is kept (the provider block may
	// rely on it); the profile itself is dropped with every other setting
	// that would point Terraform at real state: a workspace that only
	// exists in the real backend, extra CLI arguments (-backend-config).
	// Your own AWS credentials are dropped too, every way the SDK finds
	// them (variables, the shared files, SSO, instance metadata): a
	// terraform_remote_state or an aliased provider must not read real
	// state or call AWS with them (both are reported as not priced).
	region := offlineRegion(os.Environ(), defaultAWSProviderProfile(dir))
	env := envWithout(os.Environ(), "AWS_PROFILE", "AWS_DEFAULT_PROFILE", "TF_DATA_DIR", "TF_WORKSPACE",
		"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_SECURITY_TOKEN",
		"AWS_ROLE_ARN", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_ROLE_SESSION_NAME",
		"AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI", "AWS_CONTAINER_AUTHORIZATION_TOKEN",
		"AWS_SHARED_CREDENTIALS_FILE", "AWS_CONFIG_FILE")
	env = envWithoutPrefix(env, "TF_CLI_ARGS")
	env = append(env, "TF_DATA_DIR="+dataDir, "TF_IN_AUTOMATION=1",
		"AWS_SHARED_CREDENTIALS_FILE="+os.DevNull, "AWS_CONFIG_FILE="+os.DevNull, "AWS_EC2_METADATA_DISABLED=true")
	if region != "" {
		env = append(env, "AWS_REGION="+region)
	}
	env = offlinePluginCacheEnv(env)

	if err := runTerraformCommandEnv(dir, env, bin, "init", "-input=false", "-no-color"); err != nil {
		if isInitDownloadFailure(err.Error()) || !isTerraformConfigFailure(err.Error()) {
			return model.Infrastructure{}, i18n.Errorf("the modules or providers for %s could not be downloaded (%s init). Check network/registry access: %s", dir, bin.Name, terraformDiagnostics(err.Error()))
		}
		return model.Infrastructure{}, &TerraformConfigError{Dir: dir, Err: err, Binary: bin.Name}
	}

	if err := runTerraformCommandEnv(dir, env, bin, "plan", "-refresh=false", "-lock=false", "-out="+planPath, "-input=false", "-no-color"); err != nil {
		// No credentials were used, so an AWS API failure here can only
		// be a `data` source that needs a real lookup (data "aws_ami", an
		// AZ list, ...).
		if sources := parseFailedDataSources(err.Error()); len(sources) > 0 {
			return model.Infrastructure{}, &DataSourceLookupError{AuthFailure: offlineAuthFailure, Sources: sources, Err: err}
		}
		if !isAWSAPICallFailure(err.Error()) {
			return model.Infrastructure{}, &TerraformConfigError{Dir: dir, Err: err, Binary: bin.Name}
		}
		return model.Infrastructure{}, i18n.Errorf("%s plan without AWS credentials failed in %s (an AWS lookup needs real credentials): %s", bin.Name, dir, awsAPIErrorLine(err))
	}

	setStandInData(mock)

	output, err := runTerraformOutputEnv(dir, env, bin, "show", "-json", planPath)
	if err != nil {
		return model.Infrastructure{}, err
	}
	built, err := buildTerraformInfrastructureInDirs(output, dir, dataDir)
	if err != nil {
		return model.Infrastructure{}, err
	}
	return finalizeInfrastructure(built)
}

// initDownloadFailures are Terraform's and OpenTofu's diagnostic titles
// for an init that could not reach a registry or a module source: a
// network problem, not an error in the configuration.
var initDownloadFailures = []string{
	"Failed to resolve provider packages",
	"Failed to query available provider packages",
	"Failed to install provider",
	"Failed to download module",
	"could not connect to",
}

func isInitDownloadFailure(msg string) bool {
	for _, s := range initDownloadFailures {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// envWithoutPrefix drops every KEY=... entry whose key starts with prefix.
func envWithoutPrefix(env []string, prefix string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, prefix) {
			out = append(out, kv)
		}
	}
	return out
}

// offlineRegion is the AWS region the environment names: AWS_REGION, then
// AWS_DEFAULT_REGION, then the region of the AWS_PROFILE profile in the
// AWS config file (AWS_CONFIG_FILE or ~/.aws/config); "" when none.
//
// providerProfile is the profile the root's provider "aws" block names:
// its region wins over AWS_PROFILE's, as it does in a normal run.
func offlineRegion(env []string, providerProfile string) string {
	get := func(key string) string {
		for _, kv := range env {
			if strings.HasPrefix(kv, key+"=") {
				return strings.TrimSpace(kv[len(key)+1:])
			}
		}
		return ""
	}
	if r := get("AWS_REGION"); r != "" {
		return r
	}
	if r := get("AWS_DEFAULT_REGION"); r != "" {
		return r
	}
	profile := providerProfile
	if profile == "" {
		profile = get("AWS_PROFILE")
	}
	if profile == "" {
		profile = get("AWS_DEFAULT_PROFILE")
	}
	if profile == "" {
		return ""
	}
	cfg := get("AWS_CONFIG_FILE")
	if cfg == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		cfg = filepath.Join(home, ".aws", "config")
	}
	data, err := os.ReadFile(cfg)
	if err != nil {
		return ""
	}
	return profileRegion(string(data), profile)
}

// profileRegion reads `region` from profile's section of an AWS config
// file ("[profile name]", or "[default]" / "[name]" as the CLI accepts).
func profileRegion(config, profile string) string {
	in := false
	for _, line := range strings.Split(config, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(line[1:], "]"), "profile "))
			in = name == profile
			continue
		}
		if !in {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "region" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// runTerraformOutputEnv is runTerraformOutput with an explicit process
// environment (nil = inherit).
func runTerraformOutputEnv(dir string, env []string, bin TFBinary, args ...string) ([]byte, error) {
	cmd := exec.Command(bin.Path, args...)
	cmd.Dir = dir
	cmd.Env = env
	output, diag, err := stdoutAndDiagnostics(cmd)
	if err != nil {
		if diag == "" {
			return nil, i18n.Errorf("%s %s failed: %w", bin.Name, strings.Join(args, " "), err)
		}
		return nil, i18n.Errorf("%s %s failed: %w: %s", bin.Name, strings.Join(args, " "), err, diag)
	}
	return output, nil
}

// RecognizedInfrastructureFile reports whether path is an infrastructure
// file this package reads on its own (not a directory): a Terraform state,
// a CloudFormation/CDK template, a `pulumi stack export`, a rendered
// Kubernetes manifest, or this tool's own YAML/JSON (a top-level
// `resources:` list). A CI workflow, a docker-compose file or a
// .pre-commit-config.yaml is not.
func RecognizedInfrastructureFile(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if LooksLikeKubernetesManifest(data) {
		return true
	}
	if detectFormat(data) != formatNative || cfnyaml.Is(data) {
		return true
	}
	var probe struct {
		Resources []interface{} `yaml:"resources"`
	}
	return yaml.Unmarshal(data, &probe) == nil && len(probe.Resources) > 0
}
