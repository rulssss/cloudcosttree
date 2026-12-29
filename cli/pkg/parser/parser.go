package parser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cfnyaml"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"

	"gopkg.in/yaml.v3"
)

// LoadInfrastructure reads and parses an infrastructure config file. Besides
// this tool's own YAML/JSON schema and Terraform .tf (evaluated via a live
// `terraform plan`), it also recognizes, by sniffing the JSON's shape rather
// than the file extension (all of these are typically ".json"): a raw
// Terraform state file (schema version 4), a CloudFormation template's
// Resources section (its YAML form too, see pkg/cfnyaml), and a `pulumi stack export` deployment.
//
// path may also be a directory: if it contains an atmos.yaml/atmos.yml, it's
// treated as an Atmos root (see pkg/parser/atmos.go); otherwise it's treated as a Terragrunt root (see
// pkg/parser/terragrunt.go) — every terragrunt.hcl unit found under it is
// merged into one model.Infrastructure, each resource tagged with which
// unit it came from (model.Resource.StackPath). Both run a live plan
// (`atmos terraform plan` / `terragrunt run-all plan`) when possible,
// falling back to a static, credential-free scan (declared inputs + module
// variable defaults) when the relevant binary is missing or the live plan
// fails.
//
// path may also be a `tfc://<org>/<workspace>` (Terraform Cloud) or
// `tfe://<hostname>/<org>/<workspace>` (Terraform Enterprise) reference
// instead of a real filesystem path — see tfc.go. That workspace's current
// state version is fetched live over the TFC/TFE API (auth via the
// TFE_TOKEN env var) and priced exactly like a local .tfstate file.
//
// paramsPath is only used for a CloudFormation template: an optional JSON
// file ({"ParamName": value, ...}) supplying values for template Parameters
// that have no Default, the same role a tfvars file plays for Terraform. It
// is ignored for every other format; pass "" when not needed.
func LoadInfrastructure(path, paramsPath string) (model.Infrastructure, error) {
	if IsTFCWorkspaceRef(path) {
		return LoadTFCWorkspace(path)
	}

	if info, err := os.Stat(path); err == nil && info.IsDir() {
		if LooksLikeAtmosRoot(path) {
			return loadAtmosInfrastructure(path)
		}
		if LooksLikeTerragruntRoot(path) {
			return loadTerragruntInfrastructure(path)
		}
		if LooksLikePlainTerraformDir(path) {
			return loadTerraformInfrastructure(path)
		}
		return loadTerragruntInfrastructure(path)
	}

	if tfsource.IsSourceFile(path) {
		return loadTerraformInfrastructure(path)
	}

	data, err := readInput(path)
	if err != nil {
		return model.Infrastructure{}, i18n.Errorf("read config file: %w", err)
	}
	if bytes.HasPrefix(data, zipMagic) {
		return model.Infrastructure{}, errSavedPlanFile
	}

	// Checked before detectFormat (which only ever probes JSON and always
	// misses on YAML input, see its own doc comment) — a rendered
	// Kubernetes manifest is YAML with no apiVersion/kind analogue in this
	// tool's own YAML/JSON schema, so there's no collision risk either way.
	if LooksLikeKubernetesManifest(data) {
		return loadKubernetesInfrastructure(data)
	}

	if cfnyaml.Is(data) {
		if data, err = cfnyaml.ToJSON(data); err != nil {
			return model.Infrastructure{}, err
		}
	}

	switch detectFormat(data) {
	case formatTerraformState:
		return loadTerraformStateBytes(data)
	case formatCloudFormation:
		overrides, err := loadCFNParamsFile(paramsPath)
		if err != nil {
			return model.Infrastructure{}, err
		}
		return loadCloudFormationBytes(data, overrides)
	case formatPulumi:
		return loadPulumiBytes(data)
	case formatTerraformPlan:
		payload, probe, _ := terraformPlanPayload(data)
		dirs, writtenAt := planJSONSourceDirs(path)
		return loadTerraformPlanBytes(payload, probe, dirs, writtenAt)
	default:
		return loadInfrastructureFromBytes(data)
	}
}

// sourceFormat identifies which converter should handle a given input file.
type sourceFormat int

const (
	formatNative sourceFormat = iota // this tool's own YAML/JSON schema
	formatTerraformState
	formatCloudFormation
	formatPulumi
	formatTerraformPlan
)

// detectFormat sniffs a handful of top-level JSON keys distinctive enough to
// identify each format without ambiguity, falling back to formatNative (this
// tool's own YAML/JSON schema, parsed by loadInfrastructureFromBytes) for
// anything else — including YAML files, which fail the json.Unmarshal probe
// immediately and fall through unchanged.
func detectFormat(data []byte) sourceFormat {
	// A plan JSON first: it may start with text Terraform printed before
	// it (see terraformPlanPayload), which the probe below can't parse.
	if _, _, ok := terraformPlanPayload(data); ok {
		return formatTerraformPlan
	}
	var probe struct {
		Resources        json.RawMessage `json:"Resources"`
		TerraformVersion json.RawMessage `json:"terraform_version"`
		LowerResources   json.RawMessage `json:"resources"`
		Deployment       json.RawMessage `json:"deployment"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return formatNative
	}

	switch {
	case probe.Deployment != nil:
		return formatPulumi
	case probe.Resources != nil:
		// CloudFormation's top-level "Resources" (capital R) is an object
		// keyed by logical ID; this tool's own "resources" (lowercase, see
		// model.Infrastructure) is unrelated and always an array, so there's
		// no ambiguity between the two even though both are named similarly.
		return formatCloudFormation
	case probe.TerraformVersion != nil && probe.LowerResources != nil:
		return formatTerraformState
	default:
		return formatNative
	}
}

func loadInfrastructureFromBytes(data []byte) (model.Infrastructure, error) {
	var infra model.Infrastructure
	if err := yaml.Unmarshal(data, &infra); err != nil {
		return model.Infrastructure{}, i18n.Errorf("parse config file: %w", err)
	}

	return finalizeInfrastructure(infra)
}

// finalizeInfrastructure runs the same validate+normalize pipeline every
// loader ends with, on an already-built model.Infrastructure value (as
// opposed to loadInfrastructureFromBytes, which starts from raw YAML/JSON
// bytes) — used by the state/CloudFormation/Pulumi converters, which build
// the struct directly instead of unmarshaling it.
func finalizeInfrastructure(infra model.Infrastructure) (model.Infrastructure, error) {
	// Paths with no data sources to read (a scan across Atmos/Terragrunt
	// stacks, a static read, CloudFormation, Pulumi) still classify every
	// recorded AMI: a public SSM parameter path gives the OS, anything else
	// is assumed Linux with the note. The plan and state paths ran the
	// indexed pass already (ImageID is cleared once classified).
	applyEC2AMIPlatforms(infra.Resources, nil)
	if err := validate(infra); err != nil {
		return model.Infrastructure{}, err
	}
	return normalizeInfrastructure(infra), nil
}

// loadTerraformInfrastructure evaluates a live "terraform plan" against
// path's directory. path may be a single .tf file within the root module
// (only its parent directory matters — Terraform itself always plans the
// whole directory, never just one file) or the root directory itself.
func loadTerraformInfrastructure(path string) (model.Infrastructure, error) {
	infra, _, _, cleanup, err := loadTerraformInfrastructureKeepingPlan(path, nil, true)
	defer cleanup()
	return infra, err
}

// LoadTerraformInfrastructureKeepingPlan is loadTerraformInfrastructure's
// plan-retaining variant, for a caller (currently only "guard" — see
// cmd/cloudcosttree/guard_cmd.go) that needs to `terraform apply` the exact
// same plan this evaluated: re-planning between check and apply would be a
// TOCTOU gap (infrastructure could drift in between), and a plain
// `terraform apply` with no plan file re-plans internally anyway, defeating
// the whole point of gating on what will actually be applied.
//
// Deliberately never allows the credential-free fallback (see
// retryPlanCredentialFree) that every other caller of this file's functions
// gets: guard exists specifically to gate a real `terraform apply` against
// this exact saved plan, so a plan computed with throwaway credentials
// would let guard "pass" against a plan that doesn't reflect what applying
// with the real (broken) credentials would actually do — the opposite of
// what an apply-time safety gate is for. If guard's own AWS credentials
// don't work, that has to be a hard, visible failure, not a silent
// preview.
//
// Returns the saved plan file's real path and a cleanup closure the caller
// must run (typically deferred) once it's done with the plan — whether
// apply ran or not, and even on an error return, since a partial run can
// still have left a plan file on disk. planFile and cleanup are always
// usable (never nil/empty together) once ensureTerraformInitialized
// succeeds, so a caller can safely defer cleanup() right after checking the
// LookPath/init error.
func LoadTerraformInfrastructureKeepingPlan(path string) (infra model.Infrastructure, planFile string, cleanup func(), err error) {
	infra, planFile, _, cleanup, err = loadTerraformInfrastructureKeepingPlan(path, nil, false)
	return infra, planFile, cleanup, err
}

// LoadTerraformInfrastructureKeepingPlanWith is
// LoadTerraformInfrastructureKeepingPlan planned by an explicitly chosen
// binary instead of ResolveTFBinary's pick (guard: the wrapped
// "tofu apply" / "terraform apply" decides, since the binary that applies
// a saved plan must be the one that wrote it).
func LoadTerraformInfrastructureKeepingPlanWith(path string, bin TFBinary) (infra model.Infrastructure, planFile string, cleanup func(), err error) {
	infra, planFile, _, cleanup, err = loadTerraformInfrastructureKeepingPlan(path, &bin, false)
	return infra, planFile, cleanup, err
}

// TerraformConfigDir is the root module directory for path: path itself
// when it is a directory, otherwise the directory holding the file. A
// saved plan from LoadTerraformInfrastructureKeepingPlan lives elsewhere
// (a temporary directory), so `apply <planFile>` runs from here.
func TerraformConfigDir(path string) string { return terraformConfigDir(path) }

// terraformConfigDir is the root module directory for path: path itself
// when it is a directory, otherwise the directory holding the file.
func terraformConfigDir(path string) string {
	dir := path
	if info, statErr := os.Stat(path); statErr != nil || !info.IsDir() {
		dir = filepath.Dir(path)
	}
	if dir == "" {
		dir = "."
	}
	return dir
}

func loadTerraformInfrastructureKeepingPlan(path string, forced *TFBinary, allowCredentialFreeFallback bool) (infra model.Infrastructure, planFile string, bin TFBinary, cleanup func(), err error) {
	noop := func() {}
	dir := terraformConfigDir(path)

	if forced != nil {
		bin = *forced
	} else if bin, err = ResolveTFBinary(dir); err != nil {
		return model.Infrastructure{}, "", bin, noop, err
	}

	if err := ensureTerraformInitialized(dir, bin); err != nil {
		return model.Infrastructure{}, "", bin, noop, err
	}

	// A file of our own for each run, never a fixed "tfplan" in the
	// configuration: that is the name people give their own saved plans
	// (`terraform plan -out tfplan`), which this used to overwrite and then
	// delete. It goes in a private temporary directory outside the
	// configuration, so a run that is killed before cleanup leaves no saved
	// plan (which can hold sensitive values) where `git add` or
	// --write-changes would pick it up; two runs never share one.
	tmpDir, err := os.MkdirTemp("", "cloudcosttree-plan-")
	if err != nil {
		return model.Infrastructure{}, "", bin, noop, i18n.Errorf("could not create a temporary directory for the plan: %w", err)
	}
	planPath := filepath.Join(tmpDir, "plan.tfplan")
	planName := planPath
	cleanup = func() { _ = os.RemoveAll(tmpDir) }

	if err := runTerraformPlan(dir, bin, planName, allowCredentialFreeFallback); err != nil {
		return model.Infrastructure{}, planPath, bin, cleanup, err
	}

	// Same binary as the plan: a saved plan file is only readable by the
	// tool that wrote it.
	output, err := runTerraformOutput(dir, bin, "show", "-json", planName)
	if err != nil {
		return model.Infrastructure{}, planPath, bin, cleanup, err
	}

	built, err := buildTerraformInfrastructureInDir(output, dir)
	if err != nil {
		return model.Infrastructure{}, planPath, bin, cleanup, err
	}

	final, err := finalizeInfrastructure(built)
	return final, planPath, bin, cleanup, err
}

func runTerraformCommand(dir string, bin TFBinary, args ...string) error {
	return runTerraformCommandEnv(dir, nil, bin, args...)
}

// terraformInit lets one init run at a time. The report of an organization
// plans several stacks at once, and Terraform's provider cache
// (TF_PLUGIN_CACHE_DIR, plugin_cache_dir in .terraformrc, or this tool's own)
// can't be written by two of them: the second fails with "Failed to install
// provider ... file exists". Plans still run in parallel.
var terraformInit sync.Mutex

// runTerraformCommandEnv is runTerraformCommand with an explicit process
// environment (nil = inherit this process's environment unchanged).
func runTerraformCommandEnv(dir string, env []string, bin TFBinary, args ...string) error {
	if len(args) > 0 && args[0] == "init" {
		terraformInit.Lock()
		defer terraformInit.Unlock()
	}
	cmd := exec.Command(bin.Path, args...)
	cmd.Dir = dir
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	if err != nil {
		cleaned := strings.TrimSpace(string(output))
		if cleaned == "" {
			return i18n.Errorf("%s %s failed: %w", bin.Name, strings.Join(args, " "), err)
		}
		return i18n.Errorf("%s %s failed: %w: %s", bin.Name, strings.Join(args, " "), err, cleaned)
	}
	return nil
}

// ensureTerraformInitialized runs "terraform init" only the first time a
// directory is planned — a previously-fixed-looking bug had both branches
// of this check calling init unconditionally, so every single Terraform run
// (tree/analyze/diff/ci/policy check/guard) re-initialized and re-verified
// providers over the network even when ".terraform" already existed from a
// prior run in the same directory. terraform init is idempotent, so this
// was silently wasteful rather than incorrect, but it's real cost this
// project doesn't need to pay on every invocation.
func ensureTerraformInitialized(dir string, bin TFBinary) error {
	terraformDir := filepath.Join(dir, ".terraform")
	if _, err := os.Stat(terraformDir); err != nil {
		if !os.IsNotExist(err) {
			return i18n.Errorf("could not read the Terraform directory: %w", err)
		}
		return runTerraformCommand(dir, bin, "init", "-input=false", "-no-color")
	}
	return nil
}

// reinitErrorTitles are Terraform's own diagnostic titles (checked against
// Terraform 1.15) for a ".terraform" directory that no longer matches the
// configuration; a plain "terraform init" fixes each of them.
var reinitErrorTitles = []string{
	"Module not installed",
	"Required plugins are not installed",
	"Inconsistent dependency lock file",
	"Module source has changed",
	"Module version requirements have changed",
}

// needsReinit reports whether a failed plan only needs "terraform init" to
// be run again.
func needsReinit(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, title := range reinitErrorTitles {
		if strings.Contains(msg, title) {
			return true
		}
	}
	return false
}

// awsAPIErrorLine pulls just the AWS API's own error line (e.g. "api error
// InvalidClientTokenId: The security token included in the request is
// invalid.") out of a wrapped Terraform plan error, dropping the "terraform
// plan ... failed: exit status 1: Planning failed. Terraform encountered an
// error while generating this plan." boilerplate before it and the
// "with provider[...]" resource-reference block after it -- neither of
// which helps diagnose a credentials problem. Falls back to the untrimmed
// error when the expected "Error: "/blank-line markers aren't found, so a
// differently-shaped message never gets silently swallowed.
func awsAPIErrorLine(err error) string {
	msg := err.Error()
	start := strings.Index(msg, "Error: ")
	if start == -1 {
		return msg
	}
	rest := msg[start+len("Error: "):]
	if end := strings.Index(rest, "\n\n"); end != -1 {
		rest = rest[:end]
	}
	return strings.TrimSpace(rest)
}

// credentialFreeOverrideFile is written into the analyzed directory, only
// ever temporarily (see retryPlanCredentialFree), to fall a real
// provider "aws" block's failed authentication back to a credential-free
// preview. Named distinctively enough that it can't plausibly collide with
// a file a real Terraform config already has, and so it sorts after any
// override file the configuration has of its own (override.tf,
// providers_override.tf.json, which Atmos generates from a stack's
// `providers` section): Terraform merges override files in lexical order,
// so the last one wins, and a `profile` set by an earlier one would
// otherwise come back (confirmed with Atmos 1.235.1 and Terraform 1.15.6).
const credentialFreeOverrideFile = "zzzz_cloudcosttree_credential_override.tf"

// credentialFallbackNotice holds the most recent credential-free-fallback
// message, if any, for the caller to decide whether it's worth surfacing
// (cmd/cloudcosttree only prints it on Roots — see TakeCredentialFallbackNotice
// doc comment for why this lives here, package-level, instead of being
// threaded through LoadInfrastructure's many format branches as a return
// value).
var credentialFallbackNotice string

func setCredentialFallbackNotice(msg string) {
	credentialFallbackNotice = msg
}

// TakeCredentialFallbackNotice returns and clears the most recent
// credential-free-fallback notice set by runTerraformPlan's retry (empty if
// none happened on the last LoadInfrastructure-family call). A one-shot
// "pop" rather than a plain getter specifically so a caller loading two
// infrastructures in one process (e.g. "diff"'s baseline + current) can't
// mistake the first load's leftover notice for the second's.
//
// Deliberately package-level state instead of a return value threaded
// through LoadInfrastructure/loadTerraformInfrastructure/
// LoadTerraformInfrastructureKeepingPlan and every one of their ~10 format
// branches (most of which can never produce this notice at all) — this
// package has no concept of CloudCostTree's own license tier (Free/Roots) by
// design, so it can't decide FOR the caller whether the notice is worth
// printing; it can only make the fact available. Safe because this CLI is
// single-threaded and single-invocation-per-process: every call site takes
// the notice immediately after its own LoadInfrastructure call, before any
// other one could overwrite it.
func TakeCredentialFallbackNotice() string {
	notice := credentialFallbackNotice
	credentialFallbackNotice = ""
	return notice
}

// isAWSAuthFailure reports whether err is Terraform failing to authenticate
// its AWS provider -- GetCallerIdentity rejecting the resolved credentials
// outright, the named `profile` not existing/loading at all (a distinct
// failure that happens earlier, before any credentials are even evaluated),
// or the credential chain finding nothing at all to try ("No valid
// credential sources found" -- the AWS SDK's own umbrella message once
// every source, including an EC2/ECS IMDS lookup, has been exhausted; the
// exact failure a bare CI runner with no AWS setup at all hits, confirmed
// live via this repo's own cost-guard.yml/cloudcosttree.yml workflows).
// Either way, the fix is the same: the provider has nothing usable to
// authenticate with.
func isAWSAuthFailure(err error) bool {
	msg := fullErrorText(err)
	return strings.Contains(msg, "GetCallerIdentity") ||
		strings.Contains(msg, "failed to get shared config profile") ||
		strings.Contains(msg, "No valid credential sources found") ||
		// The provider's assume_role / assume_role_with_web_identity
		// couldn't be used here: no permission to assume the role, or no
		// web-identity token (a CI token file absent on this machine).
		// The credential-free retry neutralizes both blocks
		// (awsProviderAuthOverride).
		strings.Contains(msg, "Cannot assume IAM Role")
}

// retryPlanCredentialFree retries the plan with a Terraform override file
// (https://developer.hashicorp.com/terraform/language/files/override)
// merged into the real provider "aws" block: profile cleared (a set
// `profile` is resolved before access_key/secret_key are even considered,
// so leaving it in place still fails even with throwaway keys — confirmed
// empirically, not just from docs), throwaway access_key/secret_key, and
// the three skip_* flags that skip every AWS call authentication would
// otherwise need. Terraform merges an override file's block into the
// matching real one attribute by attribute, so region/tags/anything else
// declared stays exactly as written — this only ever touches credential
// resolution. Scoped to the single unaliased provider "aws" block; a config
// using aliased/multi-region AWS providers isn't covered by this fallback,
// a documented limitation rather than a silent half-fix.
func retryPlanCredentialFree(dir string, bin TFBinary, planPath string) error {
	// The `data` lookups that can be answered without changing the
	// estimate go to a local mock (see datamock.go); the rest still fail
	// with the throwaway keys, as before. The override's endpoints block
	// replaces one the provider has of its own (an override's nested
	// block replaces the original's): only for this fallback plan.
	setStandInData(nil)
	mock := startDataSourceMock(dir, terraformDataDir(dir, os.Environ()))
	if mock != nil {
		defer mock.Close()
	}
	cleanup, err := writeCredentialFreeOverrides([]string{dir}, func(d string) string {
		return credentialFreeOverride(mock, defaultAWSProviderBlocks(d))
	})
	if err != nil {
		return err
	}
	defer cleanup()

	// The override clears the provider block's own `profile`, but the AWS
	// SDK still reads AWS_PROFILE/AWS_DEFAULT_PROFILE from the environment
	// and fails ("failed to get shared config profile, <name>") before the
	// override's throwaway keys are ever used when that profile doesn't
	// exist — which used to fail every .tf file, data sources or not.
	//
	// -refresh=false: for infrastructure that is already deployed (a
	// non-empty state), a normal plan first refreshes every managed
	// resource with a real Describe*/Get* call, and every one of those
	// fails with the throwaway keys ("AuthFailure"), so the fallback used to
	// fail for exactly the "already applied" case it should cover. Skipping
	// the refresh plans from the state as last recorded — the right input
	// for a cost preview, which never needed live drift detection. Data
	// sources are still read (Terraform always reads them), so a real AWS
	// lookup in a `data` block still fails below, as before. Confirmed
	// against a real local state holding an aws_nat_gateway.
	err = runTerraformCommandEnv(dir, credentialFreeEnv(os.Environ()), bin, "plan", "-refresh=false", "-out="+planPath, "-input=false", "-no-color")
	if err == nil {
		setStandInData(mock)
	}
	return err
}

// envWithout returns env minus every KEY=... entry whose key is in keys.
func envWithout(env []string, keys ...string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		drop := false
		for _, k := range keys {
			if strings.HasPrefix(kv, k+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}

func runTerraformPlan(dir string, bin TFBinary, planPath string, allowCredentialFreeFallback bool) error {
	err := runTerraformCommand(dir, bin, "plan", "-out="+planPath, "-input=false", "-no-color")
	if err == nil {
		return nil
	}

	// ensureTerraformInitialized only inits when ".terraform" is missing, so
	// an interrupted init (network cut mid-download), a newly added module
	// call, a new provider or a changed lock file leaves a ".terraform" that
	// every later run trips over ("Module not installed", ...). Re-run init
	// once and plan again; the retried plan's error then goes through the
	// same backend/credential checks below.
	if needsReinit(err) {
		if initErr := runTerraformCommand(dir, bin, "init", "-input=false", "-no-color"); initErr != nil {
			return i18n.Errorf("the Terraform modules or providers for %s could not be downloaded (the previous %s init was incomplete or the configuration changed since). Check network/registry access, then run %s init in %s: %w", dir, bin.Name, bin.Name, dir, initErr)
		}
		err = runTerraformCommand(dir, bin, "plan", "-out="+planPath, "-input=false", "-no-color")
		if err == nil {
			return nil
		}
	}

	if strings.Contains(err.Error(), "Backend initialization required") || asksToRunInit(err.Error(), "") {
		return i18n.Errorf("%s requires HCP/a remote backend. Connect to HCP first, or run %s init in %s: %w", bin.Name, bin.Name, dir, err)
	}

	if asksToRunInit(err.Error(), " -reconfigure") || strings.Contains(err.Error(), "Unsetting the previously set backend") {
		return i18n.Errorf("%s requires reconfiguring the remote backend. Connect to HCP, or run %s init -reconfigure in %s: %w", bin.Name, bin.Name, dir, err)
	}

	// Terraform validates the AWS provider's credentials (an STS
	// GetCallerIdentity call, or a named `profile` failing to load) before
	// it can plan anything at all, whether or not --with-usage is in play —
	// planning a live .tf file (as opposed to a .tfstate/JSON/YAML input,
	// which needs no provider) always needs this to succeed. Rather than
	// just failing, automatically retry once with a credential-free
	// override (unless allowCredentialFreeFallback is false -- guard: see
	// LoadTerraformInfrastructureKeepingPlan's doc comment for why a
	// real-apply gate can never use this): real infra can still be
	// cost-previewed with expired/missing keys, exactly as if the user had
	// hand-added the same throwaway-credentials trick documented in the
	// README. Only report an error if even that fails (e.g. the plan itself
	// needs a real value only AWS could have supplied, unrelated to
	// authentication) -- or the fallback wasn't attempted at all, in which
	// case the message just explains the original failure clearly instead
	// of retrying.
	if isAWSAuthFailure(err) {
		if !allowCredentialFreeFallback {
			return i18n.Errorf(
				"could not authenticate to AWS to evaluate this Terraform plan: the credentials this provider \"aws\" block resolves to (env vars, its own `profile`/`region`, SSO, or an instance role) are missing, expired, or invalid. Point AWS_PROFILE/AWS_ACCESS_KEY_ID at valid credentials -- guard gates a real terraform apply, so (unlike analyze/tree/diff) it never falls back to a credential-free preview: %s",
				awsAPIErrorLine(err),
			)
		}

		if fallbackErr := retryPlanCredentialFree(dir, bin, planPath); fallbackErr == nil {
			setCredentialFallbackNoticeFor(err)
			return nil
		} else {
			// The fallback's own failure is a DIFFERENT error than the
			// original auth failure -- almost always a `data` source (e.g.
			// data "aws_ami") that has to make a real, live AWS call to
			// resolve its value (an AMI lookup, an AZ list, ...), which no
			// credential override can fake; the fake keys just fail that
			// call too. Surface the fallback's own error, not the original
			// one repeated, since that's what actually still blocks this
			// specific file. When Terraform names the failing data
			// blocks (it reports every one, not just the first), return a
			// DataSourceLookupError that lists each with a hardcode hint
			// instead of the raw AWS API error wall.
			if sources := parseFailedDataSources(fallbackErr.Error()); len(sources) > 0 {
				return &DataSourceLookupError{AuthFailure: awsAPIErrorLine(err), Sources: sources, Err: fallbackErr}
			}
			// The fallback got past authentication and Terraform still
			// refused the plan WITHOUT any AWS API call failing: the .tf
			// itself is broken (a type mismatch between modules, a failed
			// variable validation, a missing argument, ...). terraform
			// plan fails the same way with valid credentials, so neither
			// "use your credentials" nor "hardcode a data source" helps;
			// telling the user that used to send them hunting for a data
			// block that didn't exist. Show Terraform's own diagnostic.
			if !isAWSAPICallFailure(fallbackErr.Error()) {
				return &TerraformConfigError{AuthFailure: awsAPIErrorLine(err), Dir: dir, Err: fallbackErr, Binary: bin.Name}
			}
			return i18n.Errorf(
				"could not authenticate to AWS (%s), and the automatic credential-free fallback also failed: %s — this file likely has a `data` source (e.g. data \"aws_ami\") that needs a real, live AWS lookup no credential override can fake. Your configuration doesn't need any changes: run with your AWS credentials (AWS_PROFILE or AWS_ACCESS_KEY_ID) and it works as-is. Without credentials, analyze the deployed stack's .tfstate instead (needs no AWS account), or, only to analyze with no credentials at all, replace that data source with a fixed value",
				awsAPIErrorLine(err),
				awsAPIErrorLine(fallbackErr),
			)
		}
	}

	// Terraform validates the configuration before it ever authenticates,
	// so a broken .tf (type mismatch, failed validation, missing argument)
	// fails the first plan with no AWS call made. Show Terraform's own
	// diagnostic the same clear way the credential-free fallback does,
	// instead of the raw "terraform plan ... failed: exit status 1" dump.
	if isTerraformConfigFailure(err.Error()) {
		return &TerraformConfigError{Dir: dir, Err: err, Binary: bin.Name}
	}

	return err
}

func runTerraformOutput(dir string, bin TFBinary, args ...string) ([]byte, error) {
	return runTerraformOutputEnv(dir, nil, bin, args...)
}

// asksToRunInit reports whether msg is Terraform's or OpenTofu's advice
// to run `<binary> init<suffix>` (suffix "" or " -reconfigure"); the two
// tools print the same message with their own command name.
func asksToRunInit(msg, suffix string) bool {
	return strings.Contains(msg, `please run "terraform init`+suffix+`"`) ||
		strings.Contains(msg, `please run "tofu init`+suffix+`"`)
}

// stdoutAndDiagnostics runs cmd and returns its stdout alone, plus
// stdout+stderr combined (trimmed) for error messages. Commands whose
// output is parsed as JSON (terraform/terragrunt show -json) must never
// mix stderr in: Terraform prints warnings there ("There are some problems
// with the CLI configuration" for an unreadable ~/.terraformrc or a bad
// TF_CLI_CONFIG_FILE) and Terragrunt logs there, which broke the JSON
// parse ("invalid character 'T' looking for beginning of value").
func stdoutAndDiagnostics(cmd *exec.Cmd) ([]byte, string, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		combined := strings.TrimSpace(strings.TrimSpace(stdout.String()) + "\n" + strings.TrimSpace(stderr.String()))
		return nil, combined, err
	}
	return stdout.Bytes(), "", nil
}

type terraformShow struct {
	PlannedValues struct {
		RootModule *terraformModule `json:"root_module"`
	} `json:"planned_values"`
	// PriorState holds the data sources Terraform read while planning
	// (addresses "data.<type>.<name>", module-qualified when nested):
	// they never appear in planned_values. Only read by
	// buildECSTaskDefPlans today.
	PriorState struct {
		Values struct {
			RootModule *terraformModule `json:"root_module"`
		} `json:"values"`
	} `json:"prior_state"`
	Variables       map[string]terraformVariable `json:"variables"`
	ResourceChanges []terraformResourceChange    `json:"resource_changes"`
	Configuration   struct {
		ProviderConfig map[string]terraformProviderConfig `json:"provider_config"`
		// RootModule (unlike PlannedValues.RootModule above) is the plan's
		// static reference graph: every resource's own declared attribute
		// expressions, including which OTHER resource address each one
		// references — present even for an attribute whose real value is
		// still unknown pre-apply (e.g. a Lambda's ARN, which needs a real
		// AWS account id this credential-free-preview tool never has). This
		// is the only reliable way to confirm "this aws_lambda_permission
		// targets this aws_api_gateway_rest_api" without ever calling AWS —
		// see apiGatewayLambdaProxyTargets.
		RootModule terraformConfigModule `json:"root_module"`
	} `json:"configuration"`
	// sourceDir is the configuration directory the plan was made from, set
	// only when this run planned a directory itself (a plan JSON file has
	// none): it lets ecsForEachMappings read for_each expressions the plan
	// JSON only lists the references of. dataDir is the TF_DATA_DIR that
	// plan used, whose modules/modules.json says where each module call
	// (remote ones included) was installed.
	sourceDir string
	dataDir   string
	// planSourceDirs: for a plan JSON passed as a file, the folders whose
	// .tf may be what it was made from (see ecsForEachMappings): read only
	// where they agree with the plan.
	planSourceDirs []string
	// planWrittenAt is when that plan JSON was written: a folder whose
	// .tf changed after it isn't read.
	planWrittenAt time.Time
}

// terraformConfigModule/terraformConfigModuleCall/terraformConfigResource
// mirror `terraform show -json`'s "configuration.root_module" shape — see
// terraformShow.Configuration.RootModule's doc comment for why this,
// rather than planned_values, is needed for cross-resource correlation.
type terraformConfigModule struct {
	Resources   []terraformConfigResource            `json:"resources"`
	ModuleCalls map[string]terraformConfigModuleCall `json:"module_calls"`
	// Outputs: only each output's references are read, to follow a
	// module.NAME.OUTPUT reference to what it names (see ecs_module_refs.go).
	Outputs map[string]terraformConfigOutput `json:"outputs"`
}

type terraformConfigOutput struct {
	Expression terraformExpression `json:"expression"`
}

type terraformConfigModuleCall struct {
	// Source is the module call's source argument as written ("./svc",
	// "terraform-aws-modules/ecs/aws"); only local paths are followed, to
	// read a module's .tf files (see ecsForEachMappings).
	Source string                `json:"source"`
	Module terraformConfigModule `json:"module"`
	// Expressions: the arguments the call passes in (one per input
	// variable), relative to the calling module; ForEachExpression/
	// CountExpression: nil when the call has none. Read to follow a
	// var.NAME reference out of the module (see ecs_module_refs.go).
	Expressions       map[string]terraformExpression `json:"expressions"`
	ForEachExpression *terraformExpression           `json:"for_each_expression"`
	CountExpression   *terraformExpression           `json:"count_expression"`
}

type terraformConfigResource struct {
	Address     string                         `json:"address"`
	Type        string                         `json:"type"`
	Expressions map[string]terraformExpression `json:"expressions"`
	// ForEachExpression is the block's for_each argument (nil without
	// one); only its references are read (see readECSServicePlan).
	ForEachExpression *terraformExpression `json:"for_each_expression"`
}

// terraformResourceChange is one entry of `terraform show -json`'s
// resource_changes array — the only place a plan's delete/replace actions
// live. planned_values (above) only ever reflects the post-apply state, so
// a resource being destroyed never appears there at all; Change.Before is
// the one place its real, pre-destroy attribute values (id/arn/size/...)
// can still be read from.
type terraformResourceChange struct {
	Address           string          `json:"address"`
	Type              string          `json:"type"`
	Name              string          `json:"name"`
	ProviderConfigKey string          `json:"provider_config_key"`
	Change            terraformChange `json:"change"`
}

// terraformChange is a resource change's before/after detail.
type terraformChange struct {
	Actions []string               `json:"actions"`
	Before  map[string]interface{} `json:"before"`
	// AfterUnknown marks the attributes whose planned value is "known after
	// apply" (true), mirroring the attribute's shape; planned_values omits
	// them, which looks the same as unset there.
	AfterUnknown map[string]interface{} `json:"after_unknown"`
}

// terraformVariable is a resolved input variable value from the plan (after
// applying tfvars/env/CLI overrides), keyed by variable name.
type terraformVariable struct {
	Value interface{} `json:"value"`
}

// terraformProviderConfig is a `provider "aws" { ... }` block as captured in
// the plan's configuration section. ModuleAddress is empty for the root
// module's provider config.
type terraformProviderConfig struct {
	Name          string                         `json:"name"`
	ModuleAddress string                         `json:"module_address"`
	Expressions   map[string]terraformExpression `json:"expressions"`
}

type terraformExpression struct {
	ConstantValue interface{} `json:"constant_value"`
	References    []string    `json:"references"`
	// NestedBlocks holds a legacy-style repeatable nested block's own real
	// array-of-per-block-expression-maps shape (see UnmarshalJSON's doc
	// comment) -- nil for the common {constant_value, references} attribute
	// shape. Only ever populated by that custom UnmarshalJSON, never set
	// directly, and only ever read by asgLaunchTemplateInstanceTypes.
	NestedBlocks []map[string]terraformExpression `json:"-"`
}

// UnmarshalJSON tolerates the one real shape terraform show -json's
// "expressions" map can take beyond a plain {constant_value, references}
// object: a legacy-style repeatable nested BLOCK (as opposed to a modern
// list/set-typed Attribute) is serialized as a JSON *array* of per-block
// expression maps directly under the block's own key — confirmed against a
// real aws_batch_compute_environment plan (compute_resources, MaxItems 1 in
// practice but still schema-typed as a repeatable NestedBlock), which
// crashed this decoder for the entire plan (not just that one resource)
// before this existed, since Go's encoding/json fails the whole parent
// Unmarshal on any single field type mismatch. Parsed into NestedBlocks
// (see its own doc comment) rather than discarded outright — used by
// asgLaunchTemplateInstanceTypes to resolve aws_autoscaling_group's nested
// launch_template.id reference; every other caller still only ever looks up
// a top-level resource attribute by key (ConstantValue/References), which
// stays correctly empty for this shape.
func (e *terraformExpression) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var blocks []map[string]terraformExpression
		if err := json.Unmarshal(data, &blocks); err != nil {
			// A genuinely unrecognized array shape -- stay empty rather
			// than fail the whole plan, the same crash-avoidance posture
			// this function has always had.
			*e = terraformExpression{}
			return nil
		}
		*e = terraformExpression{NestedBlocks: blocks}
		return nil
	}
	type alias terraformExpression
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*e = terraformExpression(a)
	return nil
}

type terraformModule struct {
	// Address is a child module's own address ("module.app"); empty on the
	// root module.
	Address      string              `json:"address"`
	Resources    []terraformResource `json:"resources"`
	ChildModules []terraformModule   `json:"child_modules"`
}

type terraformResource struct {
	Address string `json:"address"`
	// Mode is "managed" or "data" (a data source read during the plan).
	Mode string `json:"mode"`
	Type string `json:"type"`
	Name string `json:"name"`
	// ProviderConfigKey is Terraform's own "which provider block this
	// resource actually uses" identifier — "aws" for the default/unaliased
	// provider, "aws.eu" for a root-declared `provider "aws" { alias = "eu"
	// ... }`, or "module.<address>:aws.eu" when a child module resource
	// inherits that same aliased provider passed down via the module call's
	// `providers = {...}` argument. See regionForProviderKey's doc comment
	// for how this resolves back to a real region.
	ProviderConfigKey string                 `json:"provider_config_key"`
	DependsOn         []string               `json:"depends_on"`
	Values            map[string]interface{} `json:"values"`
}

type terraformNode struct {
	address  string
	resource model.Resource
	depends  []string
	children []*terraformNode
	parent   *terraformNode
}

func buildTerraformInfrastructure(data []byte) (model.Infrastructure, error) {
	return buildTerraformInfrastructureInDir(data, "")
}

// buildTerraformInfrastructureInDir is buildTerraformInfrastructure for a
// plan this run made from the configuration in dir ("" when unknown), with
// the TF_DATA_DIR the environment gives it.
func buildTerraformInfrastructureInDir(data []byte, dir string) (model.Infrastructure, error) {
	dataDir := ""
	if dir != "" {
		dataDir = terraformDataDir(dir, os.Environ())
	}
	return buildTerraformInfrastructureInDirs(data, dir, dataDir)
}

// buildTerraformInfrastructureInDirs is buildTerraformInfrastructureInDir
// with the plan's TF_DATA_DIR given (the offline plan uses its own).
func buildTerraformInfrastructureInDirs(data []byte, dir, dataDir string) (model.Infrastructure, error) {
	var show terraformShow
	if err := json.Unmarshal(data, &show); err != nil {
		return model.Infrastructure{}, i18n.Errorf("parse terraform json: %w", err)
	}
	show.sourceDir = dir
	show.dataDir = dataDir
	return buildTerraformInfrastructureFromShow(show)
}

// buildTerraformInfrastructureFromShow is buildTerraformInfrastructure on an
// already parsed plan (LoadTerraformPlanBaseline builds one whose
// planned_values are the plan's prior state).
func buildTerraformInfrastructureFromShow(show terraformShow) (model.Infrastructure, error) {
	if show.PlannedValues.RootModule == nil {
		return model.Infrastructure{}, i18n.Errorf("terraform show json: root_module not found")
	}

	resources := collectTerraformResources(show.PlannedValues.RootModule, buildProviderRegionIndex(show), associationReferenceParents(show))
	if len(resources) == 0 {
		return model.Infrastructure{}, i18n.Errorf("terraform plan contains %w", ErrNoSupportedResources)
	}
	applyAPIGatewayLambdaProxyTargets(resources, apiGatewayLambdaProxyTargets(show))
	applyKinesisConsumerShardCounts(resources, kinesisConsumerShardCounts(show))
	applyS3LifecycleConfigs(resources, s3LifecycleBuckets(show))
	applyLoadBalancerIPv4Counts(resources, loadBalancerIPv4Counts(show))
	applyScheduledHours(resources, planScheduledHours(show))
	applyECSTaskDefinitionPlans(resources, buildECSTaskDefPlans(show))
	applyASGLaunchTemplateInstanceTypes(resources, asgLaunchTemplateInstanceTypes(show))
	applyEC2AMIPlatforms(resources, buildAMIPlatformIndex(dataSourcesOf(show.PriorState.Values.RootModule)))
	applyEIPAssociatedPublicIPs(resources, eipAssociatedInstanceAddrs(show))
	applyRDSReplicaSourceAttributes(resources, rdsReplicaSourceAttributes(show))
	applyRDSProxyTargets(resources, rdsProxyTargetInstanceClasses(show))
	applyRDSClusterInstanceStorageType(resources, rdsClusterInstanceStorageTypes(show))
	applyRDSClusterInstanceEngines(resources, rdsClusterInstanceEngines(show))
	applyClientVPNAssociationCounts(resources, clientVPNAssociationCounts(show))
	applyAmplifyWAFApps(resources, amplifyWAFApps(show))
	applyAmplifyUnknownBuildSizes(resources, amplifyUnknownBuildSizes(show))
	applyCloudMapRegisteredInstances(resources, cloudMapRegisteredInstances(show))

	infra := model.Infrastructure{
		Name:             "terraform",
		Provider:         inferTerraformProvider(resources),
		Region:           resolveTerraformProviderRegion(show),
		Resources:        resources,
		PendingDeletions: extractPendingDeletions(show),
	}

	return infra, nil
}

// pendingDeletionTypes are the only Terraform resource types
// extractPendingDeletions looks at — the three types --with-usage's
// orphan-on-destroy check (pkg/usage.FetchOrphanedByDestroy) needs to know
// about. Deliberately narrow: every other type's convertTerraformResource
// branch may cross-reference other declared resources (launch templates,
// SageMaker endpoint configs, S3 lifecycle configs, serverless ACU/NCU
// cluster joins) which extractPendingDeletions doesn't build indexes for,
// since a resource about to be destroyed is never a target of those
// cross-references in a way this check cares about.
var pendingDeletionTypes = map[string]bool{
	"aws_instance":   true,
	"aws_ebs_volume": true,
	"aws_eip":        true,
}

// extractPendingDeletions reads resource_changes (never used by the main
// tree build above, which only reads planned_values) to find every
// resource this plan will destroy — including a replace's delete half,
// since the physical AWS resource is genuinely destroyed in both cases.
// The result is never priced or rendered in the cost tree; it exists only
// so --with-usage can warn about a dependent (an EBS volume/EIP) that's
// attached to a doomed instance but isn't itself being destroyed in the
// same plan.
func extractPendingDeletions(show terraformShow) []model.Resource {
	providerRegions := buildProviderRegionIndex(show)
	var deletions []model.Resource
	for _, rc := range show.ResourceChanges {
		if !pendingDeletionTypes[rc.Type] {
			continue
		}
		if !containsTerraformAction(rc.Change.Actions, "delete") {
			continue
		}
		if rc.Change.Before == nil {
			continue
		}

		res := terraformResource{Address: rc.Address, Type: rc.Type, Name: rc.Name, ProviderConfigKey: rc.ProviderConfigKey, Values: rc.Change.Before}
		converted, err := convertTerraformResource(res, launchTemplateIndex{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, providerRegions)
		if err != nil || converted == nil {
			continue
		}
		converted.Address = rc.Address
		converted.Tags = getTags(rc.Change.Before)
		converted.Untaggable = untaggableTerraformTypes[rc.Type]
		converted.ResourceID = getStringAttr(rc.Change.Before, "id")
		converted.ARN = getStringAttr(rc.Change.Before, "arn")
		deletions = append(deletions, *converted)
	}
	return deletions
}

func containsTerraformAction(actions []string, action string) bool {
	for _, a := range actions {
		if a == action {
			return true
		}
	}
	return false
}

// resolveTerraformProviderRegion reads the region the deployment actually runs
// in from the root module's `provider "aws" { region = ... }` block, resolving
// a `region = var.x` reference against the plan's effective variable values
// (which already account for tfvars/env/CLI overrides). This is the real
// infrastructure-wide default region; per-resource attributes like
// availability_zone (see inferTerraformRegion) are a fallback for resources
// that don't inherit it, since many resource types (e.g. aws_db_instance)
// don't expose a region attribute at all.
func resolveTerraformProviderRegion(show terraformShow) string {
	// show.Configuration.ProviderConfig is a Go map, whose iteration order is
	// randomized per run -- returning on the first match found (as this used
	// to) meant a plan declaring both a default `provider "aws" {...}` and
	// an aliased one (e.g. `provider "aws" { alias = "eu" ... }`, a common
	// multi-region/us-east-1-for-ACM pattern) could silently resolve a
	// different infra-wide default region between two runs of the exact
	// same, unchanged plan JSON. Fixed by preferring the unaliased/default
	// provider deterministically, with a stable (sorted-key) fallback when
	// every declared aws provider is aliased.
	var fallbackKey, fallbackRegion string
	for key, pc := range show.Configuration.ProviderConfig {
		if pc.ModuleAddress != "" {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(pc.Name), "aws") {
			continue
		}
		regionExpr, ok := pc.Expressions["region"]
		if !ok {
			continue
		}
		region := terraformExpressionStringValue(regionExpr, show.Variables)
		if region == "" {
			continue
		}
		// Terraform's plan JSON keys a provider_config entry by its bare
		// name ("aws") for the unaliased/default provider, and by
		// "name.alias" (e.g. "aws.eu") for every aliased one. The unaliased
		// provider is the real infra-wide default every resource without
		// its own `provider = aws.x` meta-argument inherits, so it always
		// wins over an aliased provider when both are declared.
		if !strings.Contains(key, ".") {
			return region
		}
		if fallbackKey == "" || key < fallbackKey {
			fallbackKey = key
			fallbackRegion = region
		}
	}
	// No unaliased root aws provider was declared at all (every aws
	// provider block uses an alias) -- fall back to the lexicographically
	// first provider_config_key instead of Go's randomized map order, so
	// the same plan always resolves the same region across runs, even
	// though which aliased provider "wins" here is still an arbitrary (but
	// now stable) choice.
	return fallbackRegion
}

// buildProviderRegionIndex maps every root-declared aws provider's own key
// ("aws" for the default/unaliased provider, "aws.eu" for a `provider "aws"
// { alias = "eu" ... }`) to its real region. Provider aliases can only be
// *declared* in the root module (a child module can only receive one passed
// down via a module call's `providers = {...}` argument), so this only ever
// needs to look at show.Configuration.ProviderConfig entries with an empty
// ModuleAddress -- see regionForProviderKey for how a resource's own
// (possibly module-qualified) provider_config_key resolves back into this
// index.
func buildProviderRegionIndex(show terraformShow) map[string]string {
	index := map[string]string{}
	for key, pc := range show.Configuration.ProviderConfig {
		if pc.ModuleAddress != "" {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(pc.Name), "aws") {
			continue
		}
		regionExpr, ok := pc.Expressions["region"]
		if !ok {
			continue
		}
		region := terraformExpressionStringValue(regionExpr, show.Variables)
		if region == "" {
			continue
		}
		index[key] = region
	}
	return index
}

// regionForProviderKey resolves a resource's own ProviderConfigKey (e.g.
// "aws.eu", or "module.database:aws.eu" for a child-module resource using an
// alias passed down from the root) into a real region via index (see
// buildProviderRegionIndex) -- the module-address prefix, if any, is
// stripped before lookup, since the alias itself is always declared at root
// scope regardless of which module actually uses it. Returns "" when
// providerConfigKey is empty (an older plan JSON without this field, or a
// non-aws provider) or the key isn't in index (e.g. the provider block had
// no static/variable-resolvable region expression at all).
func regionForProviderKey(providerConfigKey string, index map[string]string) string {
	if providerConfigKey == "" {
		return ""
	}
	key := providerConfigKey
	if idx := strings.LastIndex(key, ":"); idx != -1 {
		key = key[idx+1:]
	}
	return index[key]
}

func terraformExpressionStringValue(expr terraformExpression, variables map[string]terraformVariable) string {
	if s, ok := expr.ConstantValue.(string); ok {
		if trimmed := strings.TrimSpace(strings.ToLower(s)); trimmed != "" {
			return trimmed
		}
	}

	for _, ref := range expr.References {
		varName := strings.TrimPrefix(ref, "var.")
		if varName == ref {
			continue
		}
		v, ok := variables[varName]
		if !ok {
			continue
		}
		if s, ok := v.Value.(string); ok {
			if trimmed := strings.TrimSpace(strings.ToLower(s)); trimmed != "" {
				return trimmed
			}
		}
	}

	return ""
}

func collectTerraformResources(module *terraformModule, providerRegions map[string]string, referenceParents map[string]string) []model.Resource {
	return buildResourceTree(flattenTerraformResources(module), providerRegions, referenceParents)
}

// buildResourceTree converts a flat list of terraformResource (however it was
// obtained: walked from a plan's nested root_module/child_modules, or built
// directly from a raw state file's flat resource list) into the nested
// []model.Resource tree, grouping by declared dependencies and then by
// module, exactly as collectTerraformResources always has. providerRegions
// (see buildProviderRegionIndex) is nil for callers with no plan
// "configuration" section to build it from (a raw state file, or an
// Atmos/Terragrunt scan across stacks) — regionForProviderKey handles a nil
// index the same as an empty one, so those callers just don't get the
// aliased-provider region signal, same as before this field existed.
func buildResourceTree(all []terraformResource, providerRegions map[string]string, referenceParents map[string]string) []model.Resource {
	launchTemplates := buildLaunchTemplateIndex(all)
	sagemakerEndpointConfigs := buildSagemakerEndpointConfigIndex(all)
	s3LifecycleConfigs := buildS3LifecycleConfigIndex(all)
	clusterServerlessACUs := buildClusterServerlessACUIndex(all, "aws_rds_cluster")
	clusterServerlessNCUs := buildClusterServerlessACUIndex(all, "aws_neptune_cluster")
	docdbClusterStorageTypes := buildClusterStorageTypeIndex(all, "aws_docdb_cluster")
	neptuneClusterStorageTypes := buildClusterStorageTypeIndex(all, "aws_neptune_cluster")
	taskDefFargate := buildTaskDefinitionFargateIndex(all)
	referencedTaskDefs := referencedFargateTaskDefinitions(all, taskDefFargate)
	lambdaFunctionArchitectures := buildLambdaFunctionArchitectureIndex(all)
	clientVPNAssociations := buildClientVPNAssociationIndex(all)
	amplifyWAFARNs := buildAmplifyWAFIndex(all)

	nodes := make(map[string]*terraformNode, len(all))
	order := make([]string, 0, len(all))
	for _, r := range all {
		// A data source Terraform reads only at apply time is listed in
		// planned_values like a resource. It creates nothing: it has no cost
		// of its own (what it looks up is billed where it is managed) and
		// takes no tags.
		if r.Mode == "data" {
			continue
		}
		converted, err := convertTerraformResource(r, launchTemplates, sagemakerEndpointConfigs, s3LifecycleConfigs, clusterServerlessACUs, clusterServerlessNCUs, docdbClusterStorageTypes, neptuneClusterStorageTypes, taskDefFargate, referencedTaskDefs, lambdaFunctionArchitectures, clientVPNAssociations, providerRegions)
		if err != nil || converted == nil {
			continue
		}
		converted.Untaggable = untaggableTerraformTypes[r.Type]
		converted.PublicIPv4Count = terraformPublicIPv4Count(converted.Type, r.Values)
		// Populate ModulePath from the same address Terraform itself uses
		// to group resources into modules — "module.vpc.aws_instance.foo"
		// for a plan, or a state resource's synthetic address built in
		// flattenTerraformStateResources ("<module>.<type>.<name>[N]").
		// terraformModulePath is the same helper already used below to
		// build the `modules` map for the dependency-nesting heuristic, so
		// this is guaranteed consistent with it.
		converted.ModulePath = terraformModulePath(r.Address)
		converted.Tags = getTags(r.Values)
		converted.ResourceID = getStringAttr(r.Values, "id")
		converted.ARN = getStringAttr(r.Values, "arn")
		converted.Address = r.Address
		if converted.Type == "amplify_app" && converted.ARN != "" && amplifyWAFARNs[converted.ARN] {
			converted.AmplifyWAF = true
		}
		nodes[r.Address] = &terraformNode{address: r.Address, resource: *converted, depends: r.DependsOn}
		order = append(order, r.Address)
	}

	modules := make(map[string][]*terraformNode)
	for _, addr := range order {
		n := nodes[addr]
		if n == nil {
			continue
		}
		modulePath := terraformModulePath(addr)
		modules[modulePath] = append(modules[modulePath], n)
	}

	for _, addr := range order {
		n := nodes[addr]
		if n == nil {
			continue
		}
		for _, dep := range n.depends {
			parent := nodes[dep]
			if parent == nil {
				continue
			}
			n.parent = parent
			parent.children = append(parent.children, n)
			break
		}
	}

	// Nest an Aurora/Neptune cluster_instance under its own cluster when
	// depends_on didn't already resolve a parent (the common case: Terraform
	// only exposes cluster_identifier = aws_rds_cluster.x.id as an implicit
	// reference, not an explicit depends_on) -- see
	// buildClusterInstanceParentIndex's doc comment for why this narrow,
	// two-type-pair nesting is safe where a general implicit-reference
	// resolver wouldn't be.
	clusterInstanceParents := map[string]string{}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndex(all, "aws_rds_cluster_instance", "aws_rds_cluster") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndex(all, "aws_neptune_cluster_instance", "aws_neptune_cluster") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndex(all, "aws_docdb_cluster_instance", "aws_docdb_cluster") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_eks_node_group", "cluster_name", "aws_eks_cluster", "name") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_eks_fargate_profile", "cluster_name", "aws_eks_cluster", "name") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	// aws_eks_capability's cluster_name is a plain user-declared string
	// (like aws_eks_node_group's above), not a computed ARN/id, so
	// Values-based matching alone is enough.
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_eks_capability", "cluster_name", "aws_eks_cluster", "name") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	// Six $0-cost "glue" resource types that otherwise render as
	// flat/orphaned nodes in real-world Terraform: they're near-universally
	// referenced by attribute (e.g. load_balancer_arn = aws_lb.x.arn), not
	// an explicit depends_on, so without this they'd never nest under their
	// real logical parent. aws_autoscaling_attachment's autoscaling_group_name
	// is a plain user-declared string (like EKS's cluster_name above), so
	// Values-based matching alone is enough. The other five all reference
	// their parent's *computed* arn/id, which is only resolved in Values
	// for an already-applied input (a real terraform state file, or a
	// state pulled from a TFC/TFE workspace) — a plan preview (this tool's
	// primary use case) leaves it genuinely unknown (confirmed: this
	// crashed exactly this way against a real aws_lb/aws_lb_listener plan
	// during testing, since Values-based matching against an empty/unknown
	// ARN never matches anything). referenceParents (built by the caller
	// from a plan's static configuration/reference graph when one is
	// available — see terraformShow.Configuration.RootModule's doc comment
	// for why that graph stays resolvable even when the real value isn't)
	// covers the plan-preview case; the Values-based attempt right after it
	// is what still covers the already-applied-state case, where
	// referenceParents is nil/empty (no config graph exists for a bare
	// state file) but the real ARN/id is sitting right in Values.
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_autoscaling_attachment", "autoscaling_group_name", "aws_autoscaling_group", "name") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range referenceParents {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_lb_listener", "load_balancer_arn", "aws_lb", "arn") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_lb_listener", "load_balancer_arn", "aws_alb", "arn") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_route_table_association", "route_table_id", "aws_route_table", "id") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_lb_target_group_attachment", "target_group_arn", "aws_lb_target_group", "arn") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_eip_association", "instance_id", "aws_instance", "id") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_volume_attachment", "instance_id", "aws_instance", "id") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	// aws_guardduty_detector_feature/aws_s3_bucket_replication_configuration:
	// second, Values-based attempt (not a replacement) at the same two
	// pairs already in associationReferenceParentSpecs above -- covers an
	// already-applied state file, where the real detector id/bucket name
	// sits directly in Values, same dual-mechanism pattern aws_lb_listener
	// and the cluster_instance types already use.
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_guardduty_detector_feature", "detector_id", "aws_guardduty_detector", "id") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	for instanceAddr, clusterAddr := range buildClusterInstanceParentIndexAttrs(all, "aws_s3_bucket_replication_configuration", "bucket", "aws_s3_bucket", "bucket") {
		clusterInstanceParents[instanceAddr] = clusterAddr
	}
	// Walked via `order` (not by ranging the map above) so multiple
	// instances of the same cluster attach in the same deterministic order
	// every run, not Go's randomized map iteration order.
	for _, addr := range order {
		clusterAddr, ok := clusterInstanceParents[addr]
		if !ok {
			continue
		}
		n := nodes[addr]
		if n == nil || n.parent != nil {
			continue
		}
		parent := nodes[clusterAddr]
		if parent == nil {
			continue
		}
		n.parent = parent
		parent.children = append(parent.children, n)
	}

	for _, moduleNodes := range modules {
		moduleRoot := findModuleRootNode(moduleNodes)
		if moduleRoot == nil {
			continue
		}
		for _, n := range moduleNodes {
			if n == moduleRoot || n.parent != nil {
				continue
			}
			// Only genuine VPC/networking furniture gets folded under the
			// module's root here — see isVPCScopedFurniture's doc comment.
			// A real, potentially costed resource (EC2, RDS, Lambda, S3, an
			// EBS volume, ...) with no dependency-resolved parent stays a
			// top-level sibling instead of silently adopted by whichever
			// VPC/subnet happens to be in the same module: pkg/tree's
			// summarizeVPCChildren only ever surfaces an EIP/NAT Gateway
			// from a VPC's children plus a generic "subnets + routing"
			// catch-all, so anything else adopted here would vanish from
			// the visible tree while still counting toward the total.
			if !isVPCScopedFurniture(n.resource.Type) {
				continue
			}
			n.parent = moduleRoot
			moduleRoot.children = append(moduleRoot.children, n)
		}
	}

	result := make([]model.Resource, 0, len(order))
	for _, addr := range order {
		n := nodes[addr]
		if n == nil || n.parent != nil {
			continue
		}
		result = append(result, toModelResource(n))
	}

	return result
}

func flattenTerraformResources(module *terraformModule) []terraformResource {
	result := make([]terraformResource, 0, len(module.Resources))
	result = append(result, module.Resources...)
	for i := range module.ChildModules {
		result = append(result, flattenTerraformResources(&module.ChildModules[i])...)
	}
	return result
}

// flattenConfigResources recursively walks a plan's "configuration" module
// tree (root + every child module, prefixing each child's resource
// addresses with "module.<call name>." the same way planned_values
// addressing does) into a flat map keyed by that fully-qualified address —
// the config-side counterpart to flattenTerraformResources, needed to
// resolve cross-resource references (see terraformConfigResource) no
// matter which module a resource is declared in.
//
// Inside a child module, Terraform records both a resource's own "address"
// and every reference in its expressions relative to that module
// ("aws_ecs_task_definition.api", not "module.ecs.aws_ecs_task_definition.api"),
// while planned_values -- which every post-build annotation pass matches
// against -- always carries the fully-qualified form. So each stored
// resource gets its Address and its resource references qualified with the
// same prefix here, once, rather than every caller having to remember to:
// before this, all of those cross-reference passes (ECS task definition
// de-duplication, ASG launch template, EIP/instance, Kinesis consumers,
// API Gateway proxy targets, RDS replica/proxy/cluster storage, association
// parents) silently never matched for any resource declared in a module --
// confirmed against a real modular ECS Fargate plan whose service and task
// definition were both charged the same Fargate compute.
func flattenConfigResources(mod terraformConfigModule, prefix string, out map[string]terraformConfigResource) {
	for _, r := range mod.Resources {
		if prefix != "" {
			r = qualifyConfigResource(r, prefix)
		}
		out[r.Address] = r
	}
	for callName, call := range mod.ModuleCalls {
		flattenConfigResources(call.Module, prefix+"module."+callName+".", out)
	}
}

// qualifyConfigResource returns a copy of r with its Address and every
// same-module resource reference in its expressions (including legacy
// nested blocks) prefixed with prefix. Only references that name a
// resource are touched: var./local./module./data./count./each./path./
// self./terraform. references keep their module-relative form, since no
// cross-reference pass resolves them against planned_values.
func qualifyConfigResource(r terraformConfigResource, prefix string) terraformConfigResource {
	r.Address = prefix + r.Address
	if len(r.Expressions) > 0 {
		r.Expressions = qualifyExpressions(r.Expressions, prefix)
	}
	if r.ForEachExpression != nil {
		q := qualifyExpressions(map[string]terraformExpression{"for_each": *r.ForEachExpression}, prefix)["for_each"]
		r.ForEachExpression = &q
	}
	return r
}

func qualifyExpressions(exprs map[string]terraformExpression, prefix string) map[string]terraformExpression {
	out := make(map[string]terraformExpression, len(exprs))
	for k, e := range exprs {
		if len(e.References) > 0 {
			refs := make([]string, len(e.References))
			for i, ref := range e.References {
				if isResourceReference(ref) {
					ref = prefix + ref
				}
				refs[i] = ref
			}
			e.References = refs
		}
		if len(e.NestedBlocks) > 0 {
			blocks := make([]map[string]terraformExpression, len(e.NestedBlocks))
			for i, b := range e.NestedBlocks {
				blocks[i] = qualifyExpressions(b, prefix)
			}
			e.NestedBlocks = blocks
		}
		out[k] = e
	}
	return out
}

// isResourceReference reports whether a Terraform expression reference
// names a managed resource ("<type>.<name>[...]") rather than one of
// Terraform's other reference roots.
func isResourceReference(ref string) bool {
	root, _, _ := strings.Cut(ref, ".")
	switch root {
	case "var", "local", "module", "data", "count", "each", "path", "self", "terraform":
		return false
	}
	return strings.Contains(ref, ".")
}

// stripIndexSuffix removes a planned_values address's trailing count/
// for_each index (e.g. "aws_lambda_permission.apigw[0]" ->
// "aws_lambda_permission.apigw") — configuration-side addresses never carry
// one, since the index itself is a runtime value.
func stripIndexSuffix(address string) string {
	if idx := strings.IndexByte(address, '['); idx != -1 {
		return address[:idx]
	}
	return address
}

// referencedResourceAddress scans expr's real Terraform references for one
// that names exactly one resource of type wantType. Terraform's plan JSON
// conveniently lists both the bare resource address (e.g.
// "aws_lambda_function.foo") and every attribute path through it (e.g.
// "aws_lambda_function.foo.invoke_arn") as separate entries in the same
// References list — stripping any "module.<name>." prefix pairs and
// checking what's left is exactly 2 segments long ("<type>.<name>") is what
// picks out the bare form over the attribute-suffixed ones, confirmed
// against a real `terraform show -json` plan.
// associationReferenceParentSpecs lists, for each of five $0-cost "glue"
// resource types, the child's own reference attribute and the real parent
// type(s) it can point at — see associationReferenceParents' doc comment
// for why this is resolved from the plan's config/reference graph rather
// than planned_values. aws_lb_listener needs two parent types since
// aws_lb/aws_alb are separate Terraform resource types for the same
// underlying schema. aws_eip_association/aws_volume_attachment each have a
// second valid parent (network_interface_id/volume_id) not listed here —
// instance_id is the common real-world case, and an unmatched resource
// just stays flat rather than mis-nesting. The three cluster_instance pairs
// duplicate what buildClusterInstanceParentIndex(all, "aws_*_cluster_instance",
// "aws_*_cluster") already Values-matches on cluster_identifier — kept as a
// second, reference-based attempt (not a replacement) since idiomatic
// Terraform almost always writes cluster_identifier as a reference (e.g.
// "cluster_identifier = aws_neptune_cluster.main.id"), which is itself
// unresolved in planned_values pre-apply, same failure mode discovered
// while testing the association pairs above — confirmed against a real
// `terraform plan` for aws_neptune_cluster_instance, whose planned "id" is
// genuinely computed, not merely a copy of the literal cluster_identifier
// string a naive reading of the schema might suggest.
var associationReferenceParentSpecs = []struct {
	instanceType string
	refAttr      string
	parentTypes  []string
}{
	{"aws_lb_listener", "load_balancer_arn", []string{"aws_lb", "aws_alb"}},
	{"aws_route_table_association", "route_table_id", []string{"aws_route_table"}},
	{"aws_lb_target_group_attachment", "target_group_arn", []string{"aws_lb_target_group"}},
	{"aws_eip_association", "instance_id", []string{"aws_instance"}},
	{"aws_volume_attachment", "instance_id", []string{"aws_instance"}},
	{"aws_rds_cluster_instance", "cluster_identifier", []string{"aws_rds_cluster"}},
	{"aws_neptune_cluster_instance", "cluster_identifier", []string{"aws_neptune_cluster"}},
	{"aws_docdb_cluster_instance", "cluster_identifier", []string{"aws_docdb_cluster"}},
	// aws_guardduty_detector_feature's detector_id and
	// aws_s3_bucket_replication_configuration's bucket both genuinely
	// reference their parent's *computed* id/ARN (GuardDuty detector IDs
	// and, for an auto-named bucket, its real name are only known after
	// apply) — resolved from the config/reference graph like the three
	// cluster_instance pairs above, not planned_values.
	{"aws_guardduty_detector_feature", "detector_id", []string{"aws_guardduty_detector"}},
	{"aws_s3_bucket_replication_configuration", "bucket", []string{"aws_s3_bucket"}},
}

// associationReferenceParents resolves associationReferenceParentSpecs'
// child->parent pairs from show's static configuration/reference graph, not
// planned_values — because every one of these parent attributes (an ARN or
// id) is genuinely *computed*, unresolved in planned_values until a real
// `terraform apply` runs. Confirmed against a real aws_lb/aws_lb_listener
// plan during testing: Values-based matching against an unresolved ARN
// never matches anything, silently leaving a resource flat. See
// terraformShow.Configuration.RootModule's doc comment for why the
// reference graph stays resolvable even when the real value isn't.
//
// Keyed per planned instance: each child instance (count/for_each and
// module instances included) gets the parent instance its reference names
// (plannedRefIndex); a reference to a multi-instance block as a whole
// (each.key) stays flat rather than mis-nesting.
func associationReferenceParents(show terraformShow) map[string]string {
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	if show.PlannedValues.RootModule == nil {
		return nil
	}
	planned := flattenTerraformResources(show.PlannedValues.RootModule)
	byType := map[string]plannedRefIndex{}
	for _, r := range planned {
		if byType[r.Type] == nil {
			byType[r.Type] = plannedRefIndex{}
		}
		byType[r.Type].add(r.Address)
	}

	// Planned child address -> planned parent address: the parent instance
	// the child's reference names, in the child's module instance
	// (plannedRefIndex).
	parents := map[string]string{}
	for _, spec := range associationReferenceParentSpecs {
		for _, r := range planned {
			if r.Type != spec.instanceType {
				continue
			}
			cr, ok := configIndex[stripAllIndexes(r.Address)]
			if !ok {
				continue
			}
			expr, ok := cr.Expressions[spec.refAttr]
			if !ok {
				continue
			}
			for _, parentType := range spec.parentTypes {
				ref, ok := referencedResourceAddress(expr, parentType)
				if !ok {
					continue
				}
				if parentAddr, ok := byType[parentType].resolve(r.Address, ref); ok {
					parents[r.Address] = parentAddr
				}
				break
			}
		}
	}
	return parents
}

func referencedResourceAddress(expr terraformExpression, wantType string) (string, bool) {
	for _, ref := range expr.References {
		// Split outside [...]: a for_each key with a dot (site["a.b"]) is
		// one segment, so the reference to that one instance is found
		// instead of falling through to the whole block's.
		parts := splitAddressOutsideBrackets(ref)
		for len(parts) >= 2 && parts[0] == "module" {
			parts = parts[2:]
		}
		if len(parts) == 2 && parts[0] == wantType {
			return ref, true
		}
	}
	return "", false
}

// terraformExpressionConstantString reads expr's literal constant string
// value (e.g. `type = "AWS_PROXY"`), returning ok=false when the attribute
// is instead a reference/interpolation (never guess what an unresolved
// expression would evaluate to).
func terraformExpressionConstantString(expr terraformExpression) (string, bool) {
	s, ok := expr.ConstantValue.(string)
	return s, ok
}

// apiGatewayIntegrationTypeAttr/apiGatewayAPIRefAttr/apiGatewayTargetAttr
// name which attribute carries an integration's real proxy-type/parent-API/
// backend-target for each of the two real Terraform resource types this
// covers — aws_api_gateway_integration (REST) uses "type"/"rest_api_id"/
// "uri", aws_apigatewayv2_integration (HTTP) uses
// "integration_type"/"api_id"/"integration_uri". Confirmed against a real
// plan for each, not assumed from docs alone.
var apiGatewayIntegrationAttrs = map[string]struct {
	integrationType string
	apiRef          string
	target          string
	apiType         string
}{
	"aws_api_gateway_integration":  {"type", "rest_api_id", "uri", "aws_api_gateway_rest_api"},
	"aws_apigatewayv2_integration": {"integration_type", "api_id", "integration_uri", "aws_apigatewayv2_api"},
}

// apiGatewayAuthAttrs is the method/route-level authorization attribute for
// each format — aws_api_gateway_method's "authorization" (REST) and
// aws_apigatewayv2_route's "authorization_type" (HTTP) — both confirmed
// "NONE" in a real plan's resolved values when no auth is configured.
var apiGatewayAuthAttrs = map[string]struct {
	authAttr string
	apiRef   string
	apiType  string
}{
	"aws_api_gateway_method": {"authorization", "rest_api_id", "aws_api_gateway_rest_api"},
	"aws_apigatewayv2_route": {"authorization_type", "api_id", "aws_apigatewayv2_api"},
}

// apiGatewayAuthorizerAttrs is the authorizer resource's own parent-API
// reference attribute for each format.
var apiGatewayAuthorizerAttrs = map[string]struct {
	apiRef  string
	apiType string
}{
	"aws_api_gateway_authorizer":  {"rest_api_id", "aws_api_gateway_rest_api"},
	"aws_apigatewayv2_authorizer": {"api_id", "aws_apigatewayv2_api"},
}

// apiGatewayInfraWideAdvancedFeatureTypes are resource types that, if
// present ANYWHERE in the parsed infrastructure, disqualify every
// api_gateway resource from apiGatewayLambdaProxyTargets — a deliberately
// coarse (infrastructure-wide rather than precisely correlated to one
// specific API) check for custom domains, usage plans (API keys/
// throttling), and WAF, since precisely tracing each of these back to a
// specific API requires resolving a multi-hop reference chain through a
// stage resource this parser doesn't otherwise need to model. Coarse in
// the safe direction only: it can suppress a real opportunity it
// couldn't precisely rule out, never produce a false positive.
var apiGatewayInfraWideAdvancedFeatureTypes = map[string]bool{
	"aws_api_gateway_usage_plan":    true,
	"aws_api_gateway_domain_name":   true,
	"aws_apigatewayv2_domain_name":  true,
	"aws_wafv2_web_acl_association": true,
}

// stageThrottles reports whether an HTTP API stage limits its requests, by
// default or on a route.
func stageThrottles(values map[string]interface{}) bool {
	if throttles(getNestedBlock(values, "default_route_settings")) {
		return true
	}
	for _, route := range getBlockList(values, "route_settings") {
		if throttles(route) {
			return true
		}
	}
	return false
}

// throttles reads a settings block's limits. Unset is null or 0 on an HTTP API
// and -1 on a REST one.
func throttles(settings map[string]interface{}) bool {
	return getFloat(settings, "throttling_rate_limit") > 0 || getFloat(settings, "throttling_burst_limit") > 0
}

// apiGatewayLambdaProxyTargets computes, for every REST/HTTP API Gateway
// resource in show, its real declared Lambda backend's function_name —
// but ONLY when every check below positively confirms it, never when a
// check is merely inconclusive (see
// model.Resource.APIGatewayLambdaProxySimpleTarget's doc comment for the
// full list of what's checked). Returns a map keyed by the API's own
// planned_values address (aws_api_gateway_rest_api.*/aws_apigatewayv2_api.*).
func apiGatewayLambdaProxyTargets(show terraformShow) map[string]string {
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	if len(configIndex) == 0 || show.PlannedValues.RootModule == nil {
		return nil
	}

	// Infrastructure-wide coarse disqualifier — see
	// apiGatewayInfraWideAdvancedFeatureTypes's doc comment.
	for _, cr := range configIndex {
		if apiGatewayInfraWideAdvancedFeatureTypes[cr.Type] {
			return nil
		}
	}

	// Everything is per planned instance (module instances included): each
	// method, authorizer, integration and permission resolves the API and
	// Lambda instance it names in its own module instance (plannedRefIndex),
	// and results are keyed by the API's planned address.
	flat := flattenTerraformResources(show.PlannedValues.RootModule)
	byType := map[string]plannedRefIndex{}
	values := map[string]terraformResource{}
	for _, r := range flat {
		if byType[r.Type] == nil {
			byType[r.Type] = plannedRefIndex{}
		}
		byType[r.Type].add(r.Address)
		values[r.Address] = r
	}
	refOf := func(r terraformResource, attr, typ string) (string, bool) {
		cr, ok := configIndex[stripAllIndexes(r.Address)]
		if !ok {
			return "", false
		}
		return referencedResourceAddress(cr.Expressions[attr], typ)
	}

	disqualified := map[string]bool{}   // API instance -> disqualified
	lambdaTarget := map[string]string{} // API instance -> its single confirmed Lambda instance
	recordLambda := func(apiAddr, lambdaAddr string) {
		if disqualified[apiAddr] {
			return
		}
		if existing, ok := lambdaTarget[apiAddr]; ok && existing != lambdaAddr {
			disqualified[apiAddr] = true
			delete(lambdaTarget, apiAddr)
			return
		}
		lambdaTarget[apiAddr] = lambdaAddr
	}
	// A disqualifier whose API can't be pinned to one instance disqualifies
	// every instance it could be (never lets a guarded API through).
	disqualify := func(r terraformResource, attr, apiType string) {
		if ref, ok := refOf(r, attr, apiType); ok {
			for _, api := range byType[apiType].candidates(r.Address, ref) {
				disqualified[api] = true
			}
		}
	}

	for _, r := range flat {
		// Any non-"NONE" method/route authorization, or any authorizer
		// resource at all, disqualifies its parent API — a custom Lambda/
		// Cognito authorizer or IAM auth isn't something a Function URL
		// identically replicates.
		if authAttr, ok := apiGatewayAuthAttrs[r.Type]; ok {
			auth, _ := r.Values[authAttr.authAttr].(string)
			if !strings.EqualFold(strings.TrimSpace(auth), "NONE") && strings.TrimSpace(auth) != "" {
				disqualify(r, authAttr.apiRef, authAttr.apiType)
			}
			continue
		}
		// A declared request limit: a Function URL has none.
		if r.Type == "aws_apigatewayv2_stage" && stageThrottles(r.Values) {
			disqualify(r, "api_id", "aws_apigatewayv2_api")
			continue
		}
		if r.Type == "aws_api_gateway_method_settings" && throttles(getNestedBlock(r.Values, "settings")) {
			disqualify(r, "rest_api_id", "aws_api_gateway_rest_api")
			continue
		}
		if authorizerAttr, ok := apiGatewayAuthorizerAttrs[r.Type]; ok {
			disqualify(r, authorizerAttr.apiRef, authorizerAttr.apiType)
			continue
		}

		// Integrations: must be a simple AWS_PROXY Lambda pass-through,
		// targeting exactly one Lambda per API.
		attrs, ok := apiGatewayIntegrationAttrs[r.Type]
		if !ok {
			continue
		}
		cr := configIndex[stripAllIndexes(r.Address)]
		apiRef, ok := refOf(r, attrs.apiRef, attrs.apiType)
		if !ok {
			continue
		}
		apiAddr, ok := byType[attrs.apiType].resolve(r.Address, apiRef)
		if !ok {
			// Which API this integration belongs to is unknown: none of
			// the candidates can be confirmed as a single-Lambda proxy.
			disqualify(r, attrs.apiRef, attrs.apiType)
			continue
		}
		integrationType, ok := terraformExpressionConstantString(cr.Expressions[attrs.integrationType])
		if !ok || !strings.EqualFold(integrationType, "AWS_PROXY") {
			disqualified[apiAddr] = true
			continue
		}
		lambdaRef, ok := refOf(r, attrs.target, "aws_lambda_function")
		if !ok {
			// A non-Lambda AWS_PROXY target (e.g. another HTTP backend), or
			// a target this parser can't resolve — conservatively
			// disqualify rather than guess.
			disqualified[apiAddr] = true
			continue
		}
		lambdaAddr, ok := byType["aws_lambda_function"].resolve(r.Address, lambdaRef)
		if !ok {
			disqualified[apiAddr] = true
			continue
		}
		recordLambda(apiAddr, lambdaAddr)
	}

	// A real aws_lambda_permission granting apigateway.amazonaws.com
	// invocation, scoped to this same API, is what actually wires the
	// integration up at runtime — without it AWS rejects every real
	// invocation, so its absence means this isn't really connected.
	permittedForAPI := map[string]string{} // API instance -> permitted Lambda instance
	for _, r := range flat {
		if r.Type != "aws_lambda_permission" {
			continue
		}
		cr := configIndex[stripAllIndexes(r.Address)]
		principal, ok := terraformExpressionConstantString(cr.Expressions["principal"])
		if !ok || principal != "apigateway.amazonaws.com" {
			continue
		}
		lambdaRef, ok := refOf(r, "function_name", "aws_lambda_function")
		if !ok {
			continue
		}
		lambdaAddr, ok := byType["aws_lambda_function"].resolve(r.Address, lambdaRef)
		if !ok {
			continue
		}
		for _, apiType := range []string{"aws_api_gateway_rest_api", "aws_apigatewayv2_api"} {
			if apiRef, ok := refOf(r, "source_arn", apiType); ok {
				if apiAddr, ok := byType[apiType].resolve(r.Address, apiRef); ok {
					permittedForAPI[apiAddr] = lambdaAddr
				}
				break
			}
		}
	}

	out := map[string]string{}
	for apiAddr, lambdaAddr := range lambdaTarget {
		if disqualified[apiAddr] || permittedForAPI[apiAddr] != lambdaAddr {
			continue
		}
		if functionName, _ := values[lambdaAddr].Values["function_name"].(string); functionName != "" {
			out[apiAddr] = functionName
		}
	}
	return out
}

// kinesisConsumerRef is the stream a consumer reads and its shard count.
type kinesisConsumerRef struct {
	stream string
	shards int
}

// kinesisConsumerShardCounts resolves every aws_kinesis_stream_consumer's
// real stream_arn reference to its owning aws_kinesis_stream, returning
// consumer config address -> that stream's real declared shard_count. Uses
// the same configuration-expression reference mechanism as
// apiGatewayLambdaProxyTargets (referencedResourceAddress) rather than
// stream_arn's resolved string value -- a computed ARN is "known after
// apply" for a stream declared in the same configuration, so matching by
// value would almost never resolve; the config-time reference does.
func kinesisConsumerShardCounts(show terraformShow) map[string]kinesisConsumerRef {
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	if len(configIndex) == 0 {
		return nil
	}

	var flat []terraformResource
	if show.PlannedValues.RootModule != nil {
		flat = flattenTerraformResources(show.PlannedValues.RootModule)
	}
	shardCountByStream := map[string]int{}
	streams := plannedRefIndex{}
	for _, r := range flat {
		if r.Type == "aws_kinesis_stream" {
			shardCountByStream[r.Address] = getInt(r.Values, "shard_count")
			streams.add(r.Address)
		}
	}
	if len(shardCountByStream) == 0 {
		return nil
	}

	// Keyed by the planned consumer address: each consumer instance gets
	// the shard count of the stream instance it names (plannedRefIndex).
	out := map[string]kinesisConsumerRef{}
	for _, r := range flat {
		if r.Type != "aws_kinesis_stream_consumer" {
			continue
		}
		cr, ok := configIndex[stripAllIndexes(r.Address)]
		if !ok {
			continue
		}
		ref, ok := referencedResourceAddress(cr.Expressions["stream_arn"], "aws_kinesis_stream")
		if !ok {
			continue
		}
		if stream, ok := streams.resolve(r.Address, ref); ok {
			out[r.Address] = kinesisConsumerRef{stream: stream, shards: shardCountByStream[stream]}
		}
	}
	return out
}

// asgLaunchTemplateInstanceTypes resolves, for every aws_autoscaling_group
// whose launch_template.id references a same-plan aws_launch_template,
// that launch template's own real declared instance_type — read straight
// from planned_values, since instance_type is a plain config literal, not a
// computed attribute. This is the config-graph counterpart to
// buildLaunchTemplateIndex's byID map: an ASG's launch_template.id block
// referencing `aws_launch_template.app.id` (the standard, idiomatic way to
// wire the two together) leaves that id genuinely "known after apply" for a
// launch template that's never actually been created yet — the single most
// common real-world state a first-time `terraform plan` preview is in — so
// byID's resolved-value join never matches there (see its own doc comment).
// Without this, an ASG using that idiomatic pattern silently prices at $0
// on every first-time preview, exactly the "silently wrong, not merely
// approximate" failure this project treats as worse than an honest
// unpriced gap. launch_template is a legacy-style repeatable nested BLOCK,
// not a plain attribute, so its reference lives in
// terraformExpression.NestedBlocks (see that field's doc comment) rather
// than a top-level ConstantValue/References — the same
// "MaxItems 1 in practice" shape buildTaskDefinitionFargateIndex's sibling
// functions were confirmed against.
// asgLaunchTemplateRef is what asgLaunchTemplateInstanceTypes resolves for
// one ASG: its launch template's instance type and EBS volumes.
type asgLaunchTemplateRef struct {
	instanceType string
	blockDevices []blockDeviceSpec
	// imageID is the template's image_id (model.Resource.ImageID).
	imageID string
}

func asgLaunchTemplateInstanceTypes(show terraformShow) map[string]asgLaunchTemplateRef {
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	if len(configIndex) == 0 {
		return nil
	}

	var flat []terraformResource
	if show.PlannedValues.RootModule != nil {
		flat = flattenTerraformResources(show.PlannedValues.RootModule)
	}
	templateByAddress := map[string]asgLaunchTemplateRef{}
	templates := plannedRefIndex{}
	for _, r := range flat {
		if r.Type != "aws_launch_template" {
			continue
		}
		templates.add(r.Address)
		if it := getString(r.Values, "instance_type"); it != "" {
			templateByAddress[r.Address] = asgLaunchTemplateRef{
				instanceType: it,
				blockDevices: launchTemplateBlockDevices(r.Values),
				imageID:      getString(r.Values, "image_id"),
			}
		}
	}
	if len(templateByAddress) == 0 {
		return nil
	}

	// Keyed by the planned ASG address (see plannedRefIndex).
	out := map[string]asgLaunchTemplateRef{}
	for _, r := range flat {
		if r.Type != "aws_autoscaling_group" {
			continue
		}
		cr, ok := configIndex[stripAllIndexes(r.Address)]
		if !ok {
			continue
		}
		expr, ok := cr.Expressions["launch_template"]
		if !ok || len(expr.NestedBlocks) == 0 {
			continue
		}
		idExpr, ok := expr.NestedBlocks[0]["id"]
		if !ok {
			continue
		}
		ref, ok := referencedResourceAddress(idExpr, "aws_launch_template")
		if !ok {
			continue
		}
		if lt, ok := templates.resolve(r.Address, ref); ok {
			if tmpl, ok := templateByAddress[lt]; ok {
				out[r.Address] = tmpl
			}
		}
	}
	return out
}

// applyASGLaunchTemplateInstanceTypes patches an "autoscaling_group_unresolved"
// node (see convertTerraformResource's "aws_autoscaling_group" case) into a
// real, priced "ec2" node once asgLaunchTemplateInstanceTypes resolves its
// real instance type via the plan's static reference graph. A post-build
// tree-walk-and-patch, same shape as applyReferencedFargateTaskDefinitions/
// applyKinesisConsumerShardCounts, because convertTerraformResource's
// single-pass, per-resource conversion has no access to show's
// "configuration" section (see buildLaunchTemplateIndex's doc comment for
// why the ASG case couldn't just read its own attributes instead). Sets
// Type/InstanceType and attaches the launch template's EBS volume
// children — Count/DesiredZero/AutoScalingMax/AutoScalingMin were already
// correctly computed by the original conversion regardless of whether
// instanceType resolved.
func applyASGLaunchTemplateInstanceTypes(resources []model.Resource, templates map[string]asgLaunchTemplateRef) {
	if len(templates) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "autoscaling_group_unresolved" {
				if ref, ok := templates[rs[i].Address]; ok {
					rs[i].Type = "ec2"
					rs[i].InstanceType = ref.instanceType
					rs[i].ImageID = ref.imageID
					rs[i].OSAssumed = ref.imageID == ""
					// The launch template's EBS volumes, one set per
					// instance: the same children the resolved-id path in
					// convertTerraformResource attaches. Without this, the
					// common first-plan case (template id still "known
					// after apply") priced the instances but silently
					// dropped their disks.
					r := rs[i]
					rs[i].Children = append(rs[i].Children, ebsChildrenFromBlockDevices(ref.blockDevices, r.Name, r.Region, r.Count, r.DesiredZero, r.AutoScalingMax, r.AutoScalingMin)...)
				}
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}

// eipAssociatedInstanceAddrs returns the set of aws_instance addresses that
// have a standalone Elastic IP associated with them — via aws_eip.instance
// or aws_eip_association.instance_id. AWS releases an instance's
// auto-assigned public IPv4 address the moment an Elastic IP is associated
// (the instance ends up with exactly one public address), so such an
// instance must not also be charged the auto-assigned-IP rate on top of the
// aws_eip resource's own charge — both bill at the same real
// "in-use public IPv4 address" SKU (~$3.65/mo), so counting the instance's
// too is a clean 2x overcharge on that line.
//
// Resolved primarily from the plan's static reference graph, because the
// idiomatic wiring (`instance = aws_instance.web.id`) leaves that attribute
// "known after apply" — absent from planned_values — on the common
// first-time-plan preview. The planned_values pass right after it covers an
// already-applied state file, where the real instance id sits directly in
// the association's attributes but no configuration graph exists. Same
// dual-mechanism shape as associationReferenceParents + the Values-based
// buildClusterInstanceParentIndexAttrs calls above. Keyed by the instance's
// planned address: each EIP/association instance marks the instance its
// reference names (plannedRefIndex).
func eipAssociatedInstanceAddrs(show terraformShow) map[string]bool {
	out := map[string]bool{}

	if show.PlannedValues.RootModule != nil {
		flat := flattenTerraformResources(show.PlannedValues.RootModule)

		// Config reference graph, per planned EIP/association instance:
		// the instance it names (plannedRefIndex), keyed by planned address.
		configIndex := map[string]terraformConfigResource{}
		flattenConfigResources(show.Configuration.RootModule, "", configIndex)
		instances := plannedRefIndex{}
		for _, r := range flat {
			if r.Type == "aws_instance" {
				instances.add(r.Address)
			}
		}
		for _, r := range flat {
			var refAttr string
			switch r.Type {
			case "aws_eip":
				refAttr = "instance"
			case "aws_eip_association":
				refAttr = "instance_id"
			default:
				continue
			}
			cr, ok := configIndex[stripAllIndexes(r.Address)]
			if !ok {
				continue
			}
			if ref, ok := referencedResourceAddress(cr.Expressions[refAttr], "aws_instance"); ok {
				if inst, ok := instances.resolve(r.Address, ref); ok {
					out[inst] = true
				}
			}
		}

		instanceAddrByID := map[string]string{}
		for _, r := range flat {
			if r.Type != "aws_instance" {
				continue
			}
			if id := getString(r.Values, "id"); id != "" {
				instanceAddrByID[id] = r.Address
			}
		}
		for _, r := range flat {
			var idAttr string
			switch r.Type {
			case "aws_eip":
				idAttr = "instance"
			case "aws_eip_association":
				idAttr = "instance_id"
			default:
				continue
			}
			if id := getString(r.Values, idAttr); id != "" {
				if addr, ok := instanceAddrByID[id]; ok {
					out[addr] = true
				}
			}
		}
	}
	return out
}

// applyEIPAssociatedPublicIPs clears PublicIPv4 on every "ec2" node whose
// planned Address is in eipInstances — see
// eipAssociatedInstanceAddrs. A post-build tree walk, same shape as
// applyReferencedFargateTaskDefinitions.
func applyEIPAssociatedPublicIPs(resources []model.Resource, eipInstances map[string]bool) {
	if len(eipInstances) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "ec2" && rs[i].PublicIPv4 && eipInstances[rs[i].Address] {
				rs[i].PublicIPv4 = false
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}

// clientVPNAssociationCounts resolves, for every aws_ec2_client_vpn_endpoint,
// how many aws_ec2_client_vpn_network_association resources reference it —
// see buildClientVPNAssociationIndex's doc comment for why this matters
// (AWS bills the endpoint-hours rate per associated subnet, not per
// endpoint). Same dual join as eipAssociatedInstanceAddrs above: the config
// reference graph (an association's client_vpn_endpoint_id is "known after
// apply" for a not-yet-created endpoint, so only the *config* expression —
// not planned_values — carries the reference in a plan run) plus a
// planned_values literal-id fallback for an already-applied state file.
// Keyed by the endpoint instance's planned address: each planned
// association instance counts once for the instance it names (see
// plannedRefIndex; a count = 3 association block is three). An
// endpoint whose associations live in a different plan/stack resolves to
// nothing and keeps the flat one-endpoint-hour price — a documented gap,
// not a guess, same posture as rdsProxyTargetInstanceClasses.
func clientVPNAssociationCounts(show terraformShow) map[string]int {
	out := map[string]int{}
	if show.PlannedValues.RootModule == nil {
		return out
	}
	flat := flattenTerraformResources(show.PlannedValues.RootModule)

	// Every planned association instance (count = 3 is three) adds one to
	// the endpoint instance it names; keyed by planned endpoint address.
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	endpoints := plannedRefIndex{}
	for _, r := range flat {
		if r.Type == "aws_ec2_client_vpn_endpoint" {
			endpoints.add(r.Address)
		}
	}
	for _, r := range flat {
		if r.Type != "aws_ec2_client_vpn_network_association" {
			continue
		}
		cr, ok := configIndex[stripAllIndexes(r.Address)]
		if !ok {
			continue
		}
		if ref, ok := referencedResourceAddress(cr.Expressions["client_vpn_endpoint_id"], "aws_ec2_client_vpn_endpoint"); ok {
			if endpoint, ok := endpoints.resolve(r.Address, ref); ok {
				out[endpoint]++
			}
		}
	}

	endpointAddrByID := map[string]string{}
	for _, r := range flat {
		if r.Type != "aws_ec2_client_vpn_endpoint" {
			continue
		}
		if id := getString(r.Values, "id"); id != "" {
			endpointAddrByID[id] = r.Address
		}
	}
	if len(endpointAddrByID) > 0 {
		// A second, independent count from real applied ids -- takes
		// over when the config-graph pass above under-resolves (an
		// already-applied plan's planned_values carries literal ids the
		// config expressions don't need to reference by address
		// anymore). Merged with the config-graph count via max, not
		// summed, since both passes count the same real associations.
		literal := map[string]int{}
		for _, r := range flat {
			if r.Type != "aws_ec2_client_vpn_network_association" {
				continue
			}
			if id := getString(r.Values, "client_vpn_endpoint_id"); id != "" {
				if addr, ok := endpointAddrByID[id]; ok {
					literal[addr]++
				}
			}
		}
		for addr, n := range literal {
			if n > out[addr] {
				out[addr] = n
			}
		}
	}
	return out
}

// applyClientVPNAssociationCounts sets Count on every "ec2_client_vpn_endpoint"
// node whose real Address (or its block-level form) is in counts — see
// clientVPNAssociationCounts. A post-build tree walk, same shape as
// applyReferencedFargateTaskDefinitions.
func applyClientVPNAssociationCounts(resources []model.Resource, counts map[string]int) {
	if len(counts) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "ec2_client_vpn_endpoint" {
				if n, ok := counts[rs[i].Address]; ok {
					rs[i].Count = n
				}
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}

// rdsReplicaSourceAttrs carries the storage/engine attributes a read
// replica inherits from its source DB instance and that idiomatic Terraform
// never repeats on the replica itself. rawIOPS/rawThroughput are the
// source's declared values, copied as-is (the free gp3 baseline is
// subtracted when pricing, pkg/cost/storage_baseline.go).
type rdsReplicaSourceAttrs struct {
	engine        string
	licenseModel  string
	volumeType    string
	sizeGB        int
	rawIOPS       int
	rawThroughput float64
	engineVersion string
	esDisabled    bool
}

// rdsReplicaSourceAttributes resolves, for every aws_db_instance that is a
// read replica (replicate_source_db set), the storage/engine attributes of
// its source DB instance in the same plan. A replica always provisions its
// own full copy of the source's storage and is billed the source's real
// per-engine instance rate (plus any SQL Server/Oracle license premium) —
// but the idiomatic replica block declares neither allocated_storage nor
// engine/storage_type/iops (they're inherited), so reading the replica's own
// (empty) attributes silently priced its storage at $0 and dropped it to the
// generic, non-per-engine instance rate.
//
// Same dual-mechanism join as associationReferenceParents: the config
// reference graph (replicate_source_db = aws_db_instance.primary.identifier
// leaves .identifier "known after apply" for a not-yet-created source) plus
// a planned_values fallback matching the replica's literal
// replicate_source_db against a source's declared identifier/id for an
// already-applied state file. A cross-region replica (replicate_source_db is
// a full ARN, source not in this plan) resolves to nothing here and keeps
// the pre-existing behavior — a documented gap, not a guess.
func rdsReplicaSourceAttributes(show terraformShow) map[string]rdsReplicaSourceAttrs {
	if show.PlannedValues.RootModule == nil {
		return nil
	}
	flat := flattenTerraformResources(show.PlannedValues.RootModule)

	sourceByAddr := map[string]terraformResource{}
	sourceByIdentifier := map[string]terraformResource{}
	sources := plannedRefIndex{}
	for _, r := range flat {
		if r.Type != "aws_db_instance" {
			continue
		}
		sourceByAddr[r.Address] = r
		sources.add(r.Address)
		if id := getString(r.Values, "identifier"); id != "" {
			sourceByIdentifier[id] = r
		}
		if id := getString(r.Values, "id"); id != "" {
			sourceByIdentifier[id] = r
		}
	}

	sourceAddrByReplica := map[string]string{}
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	for addr, cr := range configIndex {
		if cr.Type != "aws_db_instance" {
			continue
		}
		if srcAddr, ok := referencedResourceAddress(cr.Expressions["replicate_source_db"], "aws_db_instance"); ok {
			sourceAddrByReplica[addr] = srcAddr
		}
	}

	out := map[string]rdsReplicaSourceAttrs{}
	for _, r := range flat {
		if r.Type != "aws_db_instance" {
			continue
		}
		var src terraformResource
		found := false
		// The source instance it names (plannedRefIndex).
		if ref, ok := sourceAddrByReplica[stripAllIndexes(r.Address)]; ok {
			if srcAddr, ok := sources.resolve(r.Address, ref); ok {
				src, found = sourceByAddr[srcAddr]
			}
		}
		if !found {
			if raw := getString(r.Values, "replicate_source_db"); raw != "" {
				src, found = sourceByIdentifier[raw]
			}
		}
		if !found {
			continue
		}
		out[r.Address] = rdsReplicaSourceAttrs{
			engine:        getString(src.Values, "engine"),
			licenseModel:  getString(src.Values, "license_model"),
			volumeType:    getString(src.Values, "storage_type"),
			sizeGB:        getInt(src.Values, "allocated_storage"),
			rawIOPS:       getInt(src.Values, "iops"),
			rawThroughput: getFloat(src.Values, "storage_throughput"),
			engineVersion: getString(src.Values, "engine_version"),
			esDisabled:    extendedSupportDisabled(getString(src.Values, "engine_lifecycle_support")),
		}
	}
	return out
}

// applyRDSReplicaSourceAttributes fills a read replica "rds" node's inherited
// storage/engine attributes from its source (see rdsReplicaSourceAttributes),
// but only where the replica didn't declare its own value — a replica can
// legally override allocated_storage/storage_type. A post-build tree walk,
// same shape as applyReferencedFargateTaskDefinitions.
func applyRDSReplicaSourceAttributes(resources []model.Resource, replicaAttrs map[string]rdsReplicaSourceAttrs) {
	if len(replicaAttrs) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "rds" {
				if a, ok := replicaAttrs[rs[i].Address]; ok {
					if rs[i].Engine == "" {
						rs[i].Engine = a.engine
					}
					if rs[i].LicenseModel == "" {
						rs[i].LicenseModel = a.licenseModel
					}
					// A replica runs the source's major version.
					if rs[i].DBEngineVersion == "" {
						rs[i].DBEngineVersion = a.engineVersion
						rs[i].DBExtendedSupportDisabled = rs[i].DBExtendedSupportDisabled || a.esDisabled
					}
					if rs[i].SizeGB == 0 {
						// The replica declared no storage of its own → inherit
						// the source's whole storage spec and re-run the free-
						// baseline math against the now-known engine/type/size.
						if rs[i].VolumeType == "" {
							rs[i].VolumeType = a.volumeType
						}
						rs[i].SizeGB = a.sizeGB
						rs[i].IOPS = a.rawIOPS
						rs[i].Throughput = a.rawThroughput
					} else if rs[i].VolumeType == "" {
						rs[i].VolumeType = a.volumeType
					}
				}
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}

// rdsProxyTargetInstanceClasses resolves, for every aws_db_proxy, the DB
// instance classes its aws_db_proxy_target resources point at — a single
// aws_db_instance (db_instance_identifier) or every member of an
// aws_rds_cluster (db_cluster_identifier → the cluster's
// aws_rds_cluster_instance blocks). AWS bills an RDS Proxy at
// $0.015/vCPU-hour of the summed vCPU of these targets (min 2), so pkg/cost
// needs the real class list rather than a flat 2-vCPU assumption.
//
// Same dual join as rdsReplicaSourceAttributes: the config reference graph
// (aws_db_proxy_target.db_proxy_name = aws_db_proxy.x.name, left "known
// after apply" for a not-yet-created proxy) plus a planned_values literal
// fallback for an already-applied state file. Keyed by the aws_db_proxy
// instance's planned address. A target in another stack/plan resolves to nothing and the proxy
// keeps the flat-baseline price — a documented gap, not a guess.
func rdsProxyTargetInstanceClasses(show terraformShow) map[string][]string {
	if show.PlannedValues.RootModule == nil {
		return nil
	}
	flat := flattenTerraformResources(show.PlannedValues.RootModule)

	// Every value is keyed by planned address, so two instances of one
	// block never overwrite each other; references go through
	// plannedRefIndex (the instance they name, in the same module instance).
	classByDBInstanceAddr := map[string]string{}
	classByDBInstanceID := map[string]string{}
	proxyAddrByName := map[string]string{}
	clusterAddrByID := map[string]string{}
	dbInstances, proxies, clusters := plannedRefIndex{}, plannedRefIndex{}, plannedRefIndex{}
	for _, r := range flat {
		switch r.Type {
		case "aws_db_instance":
			cls := getString(r.Values, "instance_class")
			classByDBInstanceAddr[r.Address] = cls
			dbInstances.add(r.Address)
			for _, k := range []string{"identifier", "id"} {
				if v := getString(r.Values, k); v != "" {
					classByDBInstanceID[v] = cls
				}
			}
		case "aws_db_proxy":
			proxies.add(r.Address)
			for _, k := range []string{"name", "id"} {
				if v := getString(r.Values, k); v != "" {
					proxyAddrByName[v] = r.Address
				}
			}
		case "aws_rds_cluster":
			clusters.add(r.Address)
			for _, k := range []string{"cluster_identifier", "id"} {
				if v := getString(r.Values, k); v != "" {
					clusterAddrByID[v] = r.Address
				}
			}
		}
	}

	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	refOf := func(r terraformResource, attr, typ string) (string, bool) {
		cr, ok := configIndex[stripAllIndexes(r.Address)]
		if !ok {
			return "", false
		}
		return referencedResourceAddress(cr.Expressions[attr], typ)
	}

	// Cluster instance → its cluster; cluster → its member instance classes.
	classesByClusterAddr := map[string][]string{}
	for _, r := range flat {
		if r.Type != "aws_rds_cluster_instance" {
			continue
		}
		cls := getString(r.Values, "instance_class")
		if cls == "" {
			continue
		}
		clusterAddr := ""
		if ref, ok := refOf(r, "cluster_identifier", "aws_rds_cluster"); ok {
			clusterAddr, _ = clusters.resolve(r.Address, ref)
		}
		if clusterAddr == "" {
			if lit := getString(r.Values, "cluster_identifier"); lit != "" {
				clusterAddr = clusterAddrByID[lit]
			}
		}
		if clusterAddr != "" {
			classesByClusterAddr[clusterAddr] = append(classesByClusterAddr[clusterAddr], cls)
		}
	}

	// aws_db_proxy_target: resolve its proxy and its target(s).
	out := map[string][]string{}
	for _, r := range flat {
		if r.Type != "aws_db_proxy_target" {
			continue
		}
		proxyAddr := ""
		if ref, ok := refOf(r, "db_proxy_name", "aws_db_proxy"); ok {
			proxyAddr, _ = proxies.resolve(r.Address, ref)
		}
		if proxyAddr == "" {
			proxyAddr = proxyAddrByName[getString(r.Values, "db_proxy_name")]
		}
		if proxyAddr == "" {
			continue
		}

		if ref, ok := refOf(r, "db_instance_identifier", "aws_db_instance"); ok {
			if inst, ok := dbInstances.resolve(r.Address, ref); ok {
				if cls := classByDBInstanceAddr[inst]; cls != "" {
					out[proxyAddr] = append(out[proxyAddr], cls)
					continue
				}
			}
		}
		if lit := getString(r.Values, "db_instance_identifier"); lit != "" {
			if cls := classByDBInstanceID[lit]; cls != "" {
				out[proxyAddr] = append(out[proxyAddr], cls)
				continue
			}
		}
		clusterAddr := ""
		if ref, ok := refOf(r, "db_cluster_identifier", "aws_rds_cluster"); ok {
			clusterAddr, _ = clusters.resolve(r.Address, ref)
		}
		if clusterAddr == "" {
			if lit := getString(r.Values, "db_cluster_identifier"); lit != "" {
				clusterAddr = clusterAddrByID[lit]
			}
		}
		if clusterAddr != "" {
			out[proxyAddr] = append(out[proxyAddr], classesByClusterAddr[clusterAddr]...)
		}
	}
	return out
}

// applyRDSProxyTargets fills each rds_proxy node's target instance-class
// list (see rdsProxyTargetInstanceClasses). A post-build tree walk, same
// shape as applyRDSReplicaSourceAttributes.
func applyRDSProxyTargets(resources []model.Resource, targets map[string][]string) {
	if len(targets) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "rds_proxy" {
				if classes, ok := targets[rs[i].Address]; ok && len(classes) > 0 {
					rs[i].RDSProxyTargetInstanceClasses = classes
				}
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}

// rdsClusterInstanceStorageTypes resolves, for every aws_rds_cluster_instance,
// the storage_type declared on its owning aws_rds_cluster ("aurora" |
// "aurora-iopt1"; empty defaults to Standard). Aurora's I/O-Optimized
// per-instance compute rate is an exact +30% over Standard, and the
// storage_type is a cluster-level argument the instance resource itself has
// no copy of — same cluster_identifier cross-reference DocDB/Neptune already
// use (buildClusterStorageTypeIndex), but as a keyed-by-address post-build
// pass (mirroring rdsProxyTargetInstanceClasses) so it doesn't add another
// parameter to convertTerraformResource's already-long signature. Config
// reference graph plus a planned-values literal fallback; keyed by the
// aws_rds_cluster_instance's address.
func rdsClusterInstanceStorageTypes(show terraformShow) map[string]string {
	if show.PlannedValues.RootModule == nil {
		return nil
	}
	flat := flattenTerraformResources(show.PlannedValues.RootModule)

	storageTypeByClusterAddr := map[string]string{}
	storageTypeByClusterID := map[string]string{}
	clusters := plannedRefIndex{}
	for _, r := range flat {
		if r.Type != "aws_rds_cluster" {
			continue
		}
		clusters.add(r.Address)
		st := getString(r.Values, "storage_type")
		if st == "" {
			continue
		}
		storageTypeByClusterAddr[r.Address] = st
		for _, k := range []string{"cluster_identifier", "id"} {
			if v := getString(r.Values, k); v != "" {
				storageTypeByClusterID[v] = st
			}
		}
	}

	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)

	out := map[string]string{}
	for _, r := range flat {
		if r.Type != "aws_rds_cluster_instance" {
			continue
		}
		// The cluster instance it names (plannedRefIndex); a resolved
		// cluster with no storage_type is the standard default, so the
		// literal fallback below can't pick another cluster's.
		if cr, ok := configIndex[stripAllIndexes(r.Address)]; ok {
			if ref, ok := referencedResourceAddress(cr.Expressions["cluster_identifier"], "aws_rds_cluster"); ok {
				if clusterAddr, ok := clusters.resolve(r.Address, ref); ok {
					if st := storageTypeByClusterAddr[clusterAddr]; st != "" {
						out[r.Address] = st
					}
					continue
				}
			}
		}
		if lit := getString(r.Values, "cluster_identifier"); lit != "" {
			if st := storageTypeByClusterID[lit]; st != "" {
				out[r.Address] = st
			}
		}
	}
	return out
}

// applyRDSClusterInstanceStorageType fills each rds_cluster_instance node's
// ClusterStorageType from its owning cluster (see
// rdsClusterInstanceStorageTypes). A post-build tree walk.
func applyRDSClusterInstanceStorageType(resources []model.Resource, byAddr map[string]string) {
	if len(byAddr) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "rds_cluster_instance" && rs[i].ClusterStorageType == "" {
				if st, ok := byAddr[rs[i].Address]; ok {
					rs[i].ClusterStorageType = st
				}
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}

// applyKinesisConsumerShardCounts mirrors
// applyAPIGatewayLambdaProxyTargets's tree-walk-and-match-by-Address
// pattern.
func applyKinesisConsumerShardCounts(resources []model.Resource, refs map[string]kinesisConsumerRef) {
	if len(refs) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "kinesis_stream_consumer" {
				if ref, ok := refs[rs[i].Address]; ok {
					rs[i].KinesisConsumerShardCount = ref.shards
					rs[i].KinesisConsumerStream = ref.stream
				}
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}

// applyAPIGatewayLambdaProxyTargets walks resources (including Children,
// the same nested-tree shape every other post-build annotation pass in this
// package uses) and stamps APIGatewayLambdaProxySimpleTarget onto every
// "api_gateway" node whose real Terraform Address is a key in targets — a
// no-op when targets is nil/empty (nothing confirmed).
func applyAPIGatewayLambdaProxyTargets(resources []model.Resource, targets map[string]string) {
	if len(targets) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "api_gateway" {
				if target, ok := targets[rs[i].Address]; ok {
					rs[i].APIGatewayLambdaProxySimpleTarget = target
				}
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}

func terraformModulePath(address string) string {
	idx := strings.LastIndex(address, ".aws_")
	if idx == -1 {
		return ""
	}
	return address[:idx]
}

// vpcScopedFurnitureTypes lists resource types that are genuinely "part of
// a VPC's own plumbing" — safe to fold under a module's VPC/subnet root
// node when they have no dependency-resolved parent of their own. This
// matters because Terraform's plan JSON only ever exposes an *explicit*
// `depends_on = [...]` block in a resource's DependsOn — not the far more
// common implicit reference (`vpc_id = aws_vpc.main.id`), so almost every
// subnet/route table/NAT gateway in ordinary, idiomatic Terraform ends up
// as an "orphan" needing this fallback, not just genuinely parent-less
// resources. Anything NOT in this set (aws_instance, aws_db_instance,
// aws_lambda_function, aws_s3_bucket, ...) is real, potentially costed
// infrastructure with no true nesting relationship to a VPC — see
// buildResourceTree's module-root adoption loop for why folding it in here
// anyway would silently bury its cost from the visible tree.
var vpcScopedFurnitureTypes = map[string]bool{
	"subnet": true, "route_table": true, "network_acl": true,
	"security_group": true, "eip": true, "nat_gateway": true,
	"vpn_gateway": true, "vpn_connection": true, "vpc_endpoint": true,
	"internet_gateway":       true,
	"default_security_group": true, "default_route_table": true,
	"default_network_acl": true, "default_vpc": true,
	// route_table_association/eip_association fall back here when the
	// direct attribute-based nesting in buildResourceTree (route_table_id →
	// aws_route_table, instance_id → aws_instance) doesn't fire — e.g. a
	// route table association keyed by gateway_id instead of subnet_id, or
	// an EIP association keyed by network_interface_id instead of
	// instance_id.
	"route_table_association": true, "eip_association": true,
}

func isVPCScopedFurniture(resourceType string) bool {
	return vpcScopedFurnitureTypes[strings.ToLower(strings.TrimSpace(resourceType))]
}

func findModuleRootNode(nodes []*terraformNode) *terraformNode {
	if len(nodes) == 0 {
		return nil
	}

	for _, n := range nodes {
		if n.resource.Type == "vpc" {
			return n
		}
	}

	for _, n := range nodes {
		if n.resource.Type == "subnet" {
			return n
		}
	}

	// No VPC or subnet: nothing to fold the network furniture under. It
	// stays at the top level instead of nesting under whichever resource
	// came first (an aws_eip under an aws_amplify_app).
	return nil
}

func toModelResource(n *terraformNode) model.Resource {
	resource := n.resource
	if len(n.children) == 0 {
		return resource
	}

	// Preserve any Children convertTerraformResource already set at dispatch
	// time (e.g. aws_vpn_connection's synthetic transit_gateway attachment
	// child) rather than overwriting them -- a resource type that both sets
	// its own Children AND is VPC-scoped-furniture-foldable (see
	// vpcScopedFurnitureTypes) can legitimately gain module-fold children
	// here too, and silently dropping the dispatch-time ones in that case
	// (confirmed: this happened to a real aws_vpn_connection whose
	// transit_gateway child vanished, replaced by an unrelated same-module
	// vpn_connection sibling folded in below) would be a real, silent
	// pricing loss, not just a display quirk.
	children := make([]model.Resource, 0, len(resource.Children)+len(n.children))
	children = append(children, resource.Children...)
	for _, child := range n.children {
		children = append(children, toModelResource(child))
	}
	resource.Children = children
	return resource
}

// launchTemplateIndex resolves an aws_autoscaling_group's launch_template/
// launch_configuration reference to the instance_type declared on that
// separate resource — the first of four cross-references this tool's
// otherwise single-pass, per-resource parsers make (see
// sagemakerEndpointConfigIndex/clusterServerlessACUIndex below for the other
// three — clusterServerlessACUIndex itself is built twice, once for Aurora's
// aws_rds_cluster and once for Neptune's aws_neptune_cluster — and
// buildLaunchTemplateIndex's doc comment for why this one earns an
// exception).
type launchTemplateIndex struct {
	// byID maps an aws_launch_template's own real, resolved "id" attribute
	// (e.g. "lt-0123abcd...") to its instance_type — this is the join key
	// aws_autoscaling_group's launch_template.id block carries once
	// Terraform has actually applied both resources (a real .tfstate file,
	// or a plan re-run against existing infrastructure); a plan creating
	// both for the first time leaves the id unknown, so this join simply
	// finds nothing and the ASG stays unpriced, same as any other missing-
	// required-field gap.
	byID map[string]string
	// byName maps an aws_launch_template's own "name" attribute (known even
	// pre-apply, unlike "id") to its instance_type -- aws_autoscaling_group's
	// launch_template block accepts either id or name (mutually exclusive,
	// per the real AWS provider schema); before this field existed, an ASG
	// referencing its launch template by name alone always missed this join
	// and stayed unresolved/priced $0, even though the launch template's
	// real instance_type was declared right there in the same plan.
	byName map[string]string
	// byConfigName maps an aws_launch_configuration's own "name" (its join
	// key — ASGs reference launch configurations by name, not ID) to its
	// instance_type.
	byConfigName map[string]string
	// blockDevicesByID/blockDevicesByName/blockDevicesByConfigName mirror
	// byID/byName/byConfigName above, but resolve to the launch template's/
	// launch configuration's own real declared EBS volumes (round 28) — see
	// ebsChildrenFromBlockDevices' doc comment for why a launch template's
	// block_device_mappings needs its own index at all (aws_autoscaling_group/
	// aws_eks_node_group's own attributes never carry volume info any more
	// than they carry instance_type).
	blockDevicesByID         map[string][]blockDeviceSpec
	blockDevicesByName       map[string][]blockDeviceSpec
	blockDevicesByConfigName map[string][]blockDeviceSpec
	// imageByID/imageByName/imageByConfigName resolve the same joins to the
	// template's/configuration's image_id, the AMI its instances boot
	// (model.Resource.ImageID; see ami_platform.go).
	imageByID         map[string]string
	imageByName       map[string]string
	imageByConfigName map[string]string
}

// imageFor returns the image_id of the launch template an id or name
// names, "" when neither resolves.
func (idx launchTemplateIndex) imageFor(id, name string) string {
	if id != "" {
		if image := idx.imageByID[id]; image != "" {
			return image
		}
	}
	if name != "" {
		return idx.imageByName[name]
	}
	return ""
}

// buildLaunchTemplateIndex scans every resource once before conversion to
// resolve aws_autoscaling_group's real cost: unlike every other resource
// type this parser handles, an ASG's own attributes never carry an
// instance_type at all — that lives entirely on the separate
// aws_launch_template/aws_launch_configuration resource it references by
// ID/name, not by Terraform resource address. This is one of four places
// this package cross-references between two independently-declared
// resources (see sagemakerEndpointConfigIndex/clusterServerlessACUIndex
// below for the other three) — everywhere else that cross-referencing would
// help, it's deliberately NOT done (e.g. Amazon Bedrock Provisioned
// Throughput's custom/fine-tuned model_arn stays unresolved rather than
// adding a fifth cross-reference, or an ASG's mixed_instances_policy, which
// no cross-reference could resolve at all — see their own doc
// comments), because there's no viable single-resource
// alternative: an ASG's own block simply has nothing to substitute in.
// launchTemplateBlockDevices reads an aws_launch_template's
// block_device_mappings into blockDeviceSpecs. Shared by
// buildLaunchTemplateIndex (resolved-id join) and
// asgLaunchTemplateInstanceTypes (config-reference join), so an ASG gets its
// launch template's EBS volumes whichever way the template is matched.
func launchTemplateBlockDevices(values map[string]interface{}) []blockDeviceSpec {
	var specs []blockDeviceSpec
	for _, bdm := range getBlockList(values, "block_device_mappings") {
		ebs := getNestedBlock(bdm, "ebs")
		if ebs == nil {
			continue
		}
		volumeType := getString(ebs, "volume_type")
		specs = append(specs, blockDeviceSpec{
			deviceName: getString(bdm, "device_name"),
			sizeGB:     getInt(ebs, "volume_size"),
			volumeType: volumeType,
			iops:       getInt(ebs, "iops"),
			throughput: getFloat(ebs, "throughput"),
		})
	}
	return specs
}

func buildLaunchTemplateIndex(all []terraformResource) launchTemplateIndex {
	idx := launchTemplateIndex{
		byID:                     map[string]string{},
		byName:                   map[string]string{},
		byConfigName:             map[string]string{},
		blockDevicesByID:         map[string][]blockDeviceSpec{},
		blockDevicesByName:       map[string][]blockDeviceSpec{},
		blockDevicesByConfigName: map[string][]blockDeviceSpec{},
		imageByID:                map[string]string{},
		imageByName:              map[string]string{},
		imageByConfigName:        map[string]string{},
	}
	for _, r := range all {
		switch r.Type {
		case "aws_launch_template":
			id := getStringAttr(r.Values, "id")
			name := getStringAttr(r.Values, "name")
			if image := getString(r.Values, "image_id"); image != "" {
				if id != "" {
					idx.imageByID[id] = image
				}
				if name != "" {
					idx.imageByName[name] = image
				}
			}
			instanceType := getString(r.Values, "instance_type")
			if instanceType == "" {
				continue
			}
			if id != "" {
				idx.byID[id] = instanceType
			}
			if name != "" {
				idx.byName[name] = instanceType
			}
			// block_device_mappings (round 28) -- a flat list, unlike
			// aws_instance's separate root_block_device/ebs_block_device (see
			// ebsChildrenFromBlockDevices' doc comment), each entry's "ebs"
			// nested block carries the same volume_size/volume_type/iops/
			// throughput fields aws_instance's blocks expose, stored as
			// declared (the free gp3 baseline is subtracted when pricing).
			specs := launchTemplateBlockDevices(r.Values)
			if len(specs) > 0 {
				if id != "" {
					idx.blockDevicesByID[id] = specs
				}
				if name != "" {
					idx.blockDevicesByName[name] = specs
				}
			}
		case "aws_launch_configuration":
			name := getStringAttr(r.Values, "name")
			if name == "" {
				continue
			}
			if instanceType := getString(r.Values, "instance_type"); instanceType != "" {
				idx.byConfigName[name] = instanceType
			}
			if image := getString(r.Values, "image_id"); image != "" {
				idx.imageByConfigName[name] = image
			}
			// root_block_device/ebs_block_device (round 28): same real
			// schema shape aws_instance's identical blocks expose (both
			// blocks carry volume_size/volume_type/iops/throughput), but
			// folded into one flat list here rather than "root goes on the
			// resource itself" the way aws_instance's fix does -- see
			// ebsChildrenFromBlockDevices' doc comment for why: pricing is
			// identical regardless of role, and this keeps the ASG/node
			// group use site's handling of aws_launch_template's rootless
			// block_device_mappings and aws_launch_configuration's
			// root+data blocks uniform rather than two different shapes.
			var specs []blockDeviceSpec
			if root := getNestedBlock(r.Values, "root_block_device"); root != nil {
				volumeType := getString(root, "volume_type")
				specs = append(specs, blockDeviceSpec{
					sizeGB:     getInt(root, "volume_size"),
					volumeType: volumeType,
					iops:       getInt(root, "iops"),
					throughput: getFloat(root, "throughput"),
				})
			}
			for _, ebd := range getBlockList(r.Values, "ebs_block_device") {
				volumeType := getString(ebd, "volume_type")
				specs = append(specs, blockDeviceSpec{
					deviceName: getString(ebd, "device_name"),
					sizeGB:     getInt(ebd, "volume_size"),
					volumeType: volumeType,
					iops:       getInt(ebd, "iops"),
					throughput: getFloat(ebd, "throughput"),
				})
			}
			if len(specs) > 0 {
				idx.blockDevicesByConfigName[name] = specs
			}
		}
	}
	return idx
}

// sagemakerEndpointConfigIndex resolves an aws_sagemaker_endpoint's
// endpoint_config_name reference to the instance_type (and instance count)
// declared on the separate aws_sagemaker_endpoint_configuration resource it
// names — same two-pass cross-reference pattern as launchTemplateIndex above
// (see its doc comment), the second of four exceptions to this package's
// otherwise single-resource parsing (see clusterServerlessACUIndex below for
// the other two — Aurora and Neptune Serverless).
type sagemakerEndpointConfigIndex map[string][]sagemakerEndpointVariant

// sagemakerEndpointVariant is the priced slice of one of an endpoint
// config's production variants: its instance_type and its
// initial_instance_count. AWS bills every instance behind an instance-based
// real-time endpoint, so a production variant with initial_instance_count =
// 2 (the minimum for an SLA-backed HA endpoint — SageMaker only guarantees
// availability across AZs at 2+) costs twice a single-instance endpoint.
// count is 0 when the config declares no explicit initial_instance_count;
// the caller leaves model.Resource.Count at 0 so resourceCount defaults it
// to 1.
type sagemakerEndpointVariant struct {
	instanceType string
	count        int
	// volumeGB is production_variants[*].volume_size_in_gb — an optional ML
	// storage volume (GB), only valid for instance types without local
	// NVMe, billed per GB-month per instance at the same rate as a notebook
	// volume. 0 when unset.
	volumeGB int
}

// buildSagemakerEndpointConfigIndex scans every resource once before
// conversion, keyed by aws_sagemaker_endpoint_configuration's own "name"
// (endpoints reference configs by name, not ID) to every instance-based
// production variant it declares. Terraform's production_variants is a list
// because SageMaker supports multi-variant (A/B-test / shadow) endpoints —
// AWS provisions and bills the instances of *every* variant, and
// initial_variant_weight only routes request traffic between them, so each
// variant's instance_type × initial_instance_count adds to the bill.
// Serverless variants (serverless_config, no instance_type) are skipped —
// they have no fixed-capacity charge.
func buildSagemakerEndpointConfigIndex(all []terraformResource) sagemakerEndpointConfigIndex {
	idx := sagemakerEndpointConfigIndex{}
	for _, r := range all {
		if r.Type != "aws_sagemaker_endpoint_configuration" {
			continue
		}
		name := getStringAttr(r.Values, "name")
		if name == "" {
			continue
		}
		for _, pv := range getBlockList(r.Values, "production_variants") {
			if instanceType := getString(pv, "instance_type"); instanceType != "" {
				idx[name] = append(idx[name], sagemakerEndpointVariant{
					instanceType: instanceType,
					count:        getInt(pv, "initial_instance_count"),
					volumeGB:     getInt(pv, "volume_size_in_gb"),
				})
			}
		}
	}
	return idx
}

// sagemakerEndpointResource builds the priced model.Resource for an
// aws_sagemaker_endpoint (or its CloudFormation / Pulumi equivalent) from
// its resolved production variants: the first instance-based variant sits
// on the endpoint resource itself, and every additional one becomes a
// synthetic "sagemaker_endpoint" child so the tree sums their instance
// costs — the same parent-plus-priced-children shape aws_opensearch_domain's
// dedicated-master / warm node pools use. An empty slice (an
// endpoint_config_name reference that isn't in this same plan/state) yields
// the same unpriced, InstanceType-"" endpoint as before, staying visible in
// the report rather than vanishing.
func sagemakerEndpointResource(name, region string, variants []sagemakerEndpointVariant) *model.Resource {
	ep := &model.Resource{Type: "sagemaker_endpoint", Name: name, Region: region}
	for i, v := range variants {
		if i == 0 {
			ep.InstanceType = v.instanceType
			ep.Count = v.count
			ep.SizeGB = v.volumeGB
			continue
		}
		ep.Children = append(ep.Children, model.Resource{
			Type:         "sagemaker_endpoint",
			Name:         fmt.Sprintf("%s-variant-%d", name, i+1),
			InstanceType: v.instanceType,
			Count:        v.count,
			SizeGB:       v.volumeGB,
			Region:       region,
		})
	}
	return ep
}

// buildClientVPNAssociationIndex counts the aws_ec2_client_vpn_network_association
// resources pointing at each Client VPN endpoint, keyed by the endpoint's
// real id (client_vpn_endpoint_id on the association == the endpoint's own
// id once both are applied — the same post-apply-id join key
// launchTemplateIndex uses). AWS's "ClientVPN-EndpointHours" charge
// ($0.10/hr in us-east-1) is billed per *subnet association*, not per
// endpoint — its bulk offer description reads literally "per Client VPN
// Endpoint Association Hour", and an endpoint with zero associations costs
// $0. A typical HA Client VPN associates one subnet per AZ (2-3), so
// pricing it as a single flat endpoint-hour undercharged the fixed cost by
// 1/N. An endpoint whose associations aren't in this same plan/state (a
// separate module, or an unresolved plan reference) isn't in the index and
// falls back to one endpoint-hour, same conservative "unresolved
// cross-reference keeps the old estimate" posture as launchTemplateIndex.
func buildClientVPNAssociationIndex(all []terraformResource) map[string]int {
	idx := map[string]int{}
	for _, r := range all {
		if r.Type != "aws_ec2_client_vpn_network_association" {
			continue
		}
		if endpointID := getString(r.Values, "client_vpn_endpoint_id"); endpointID != "" {
			idx[endpointID]++
		}
	}
	return idx
}

// buildAmplifyWAFIndex collects the literal resource_arn of every
// aws_wafv2_web_acl_association that targets an Amplify app
// ("arn:<partition>:amplify:<region>:<account>:apps/<app-id>", the form
// AWS WAF's AssociateWebACL documents for Amplify). Amplify bills a fixed
// firewall fee per app with a web ACL attached (AWSAmplify "AmplifyWAF"),
// so buildResourceTree sets AmplifyWAF on the aws_amplify_app whose own arn
// is in this set. Values-based: it resolves in a state file and for an
// already-applied app in a plan; a not-yet-created app's arn is unknown in
// planned_values, which amplifyWAFApps covers from the config graph.
func buildAmplifyWAFIndex(all []terraformResource) map[string]bool {
	idx := map[string]bool{}
	for _, r := range all {
		if r.Type != "aws_wafv2_web_acl_association" {
			continue
		}
		if arn := getString(r.Values, "resource_arn"); isAmplifyAppARN(arn) {
			idx[arn] = true
		}
	}
	return idx
}

// isAmplifyAppARN reports whether arn names an Amplify (Gen 1/2 Hosting)
// app: "arn:<partition>:amplify:<region>:<account>:apps/<app-id>". Gen 3
// apps ("amplifygen3") are billed by account plan and not matched here.
func isAmplifyAppARN(arn string) bool {
	parts := strings.SplitN(arn, ":", 6)
	if len(parts) != 6 || parts[0] != "arn" || parts[2] != "amplify" {
		return false
	}
	appID, ok := strings.CutPrefix(parts[5], "apps/")
	return ok && appID != "" && !strings.Contains(appID, "/")
}

// amplifyWAFApps resolves, from the plan's config reference graph, which
// planned aws_amplify_app instances a planned
// aws_wafv2_web_acl_association's resource_arn references (e.g.
// resource_arn = aws_amplify_app.site.arn) — the case buildAmplifyWAFIndex
// can't see, since a not-yet-created app's arn is "known after apply".
// Per planned association instance, so one switched off (count = 0, or in a
// module instance that isn't planned) adds no fee; the app is the instance
// the reference names (site["a.b"] only that one; plannedRefIndex). An
// association whose resource_arn is a variable or another module's output
// resolves to nothing: no fee is added rather than a guessed one.
func amplifyWAFApps(show terraformShow) map[string]bool {
	out := map[string]bool{}
	if show.PlannedValues.RootModule == nil {
		return out
	}
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	planned := flattenTerraformResources(show.PlannedValues.RootModule)
	apps := plannedRefIndex{}
	for _, r := range planned {
		if r.Type == "aws_amplify_app" {
			apps.add(r.Address)
		}
	}
	for _, r := range planned {
		if r.Type != "aws_wafv2_web_acl_association" {
			continue
		}
		cr, ok := configIndex[stripAllIndexes(r.Address)]
		if !ok {
			continue
		}
		ref, ok := referencedResourceAddress(cr.Expressions["resource_arn"], "aws_amplify_app")
		if !ok {
			continue
		}
		if app, ok := apps.resolve(r.Address, ref); ok {
			out[app] = true
		}
	}
	return out
}

// amplifyUnknownBuildSizes lists the planned aws_amplify_app instances
// whose job_config.build_compute_type is "known after apply" because it is
// computed from another resource: planned_values omits it, which would read
// as unset and price the STANDARD_8GB default.
//
// after_unknown alone can't tell: the attribute is Optional+Computed in the
// AWS provider, so a null (AWS's documented default, STANDARD_8GB) is
// "known after apply" too (measured on a real plan). The configuration
// expression decides: only variable references (always known at plan time,
// so the value is null) stay the default; a reference to a resource, data
// source, module output or local (which can hide one) is unknown.
func amplifyUnknownBuildSizes(show terraformShow) map[string]bool {
	out := map[string]bool{}
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	for _, rc := range show.ResourceChanges {
		if rc.Type != "aws_amplify_app" || !amplifyBuildSizeAfterUnknown(rc.Change.AfterUnknown["job_config"]) {
			continue
		}
		cr, ok := configIndex[stripAllIndexes(rc.Address)]
		if !ok {
			continue
		}
		for _, block := range cr.Expressions["job_config"].NestedBlocks {
			for _, ref := range block["build_compute_type"].References {
				if !strings.HasPrefix(ref, "var.") {
					out[rc.Address] = true
				}
			}
		}
	}
	return out
}

// amplifyBuildSizeAfterUnknown reads after_unknown's job_config: true for
// the whole block, or a list of blocks with build_compute_type true.
func amplifyBuildSizeAfterUnknown(v interface{}) bool {
	switch jc := v.(type) {
	case bool:
		return jc
	case []interface{}:
		for _, block := range jc {
			switch b := block.(type) {
			case bool:
				if b {
					return true
				}
			case map[string]interface{}:
				if b["build_compute_type"] == true {
					return true
				}
			}
		}
	}
	return false
}

// applyAmplifyUnknownBuildSizes marks those apps' build size unresolved
// (unpriced build minutes, with the reason in the report).
func applyAmplifyUnknownBuildSizes(resources []model.Resource, unknown map[string]bool) {
	if len(unknown) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "amplify_app" && unknown[rs[i].Address] && rs[i].AmplifyBuildComputeType == "" {
				rs[i].AmplifyBuildComputeType = model.AmplifyBuildComputeTypeUnresolved
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}

// applyAmplifyWAFApps sets AmplifyWAF on every "amplify_app" whose planned
// address apps names (see amplifyWAFApps).
func applyAmplifyWAFApps(resources []model.Resource, apps map[string]bool) {
	if len(apps) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "amplify_app" && apps[rs[i].Address] {
				rs[i].AmplifyWAF = true
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}

// s3LifecycleConfigIndex resolves an aws_s3_bucket's real lifecycle
// configuration status — whether pkg/finops's ruleS3NoLifecyclePolicy
// should nudge it — via the modern, separate
// aws_s3_bucket_lifecycle_configuration resource (AWS provider v4+), keyed
// by the bucket name/ID it references. Set membership is the whole point
// (no per-bucket data beyond "one exists"), so this is a set, not a map to
// bool.
type s3LifecycleConfigIndex map[string]bool

// buildS3LifecycleConfigIndex scans every aws_s3_bucket_lifecycle_configuration
// resource once before conversion, keyed by its "bucket" attribute — a
// reference to the aws_s3_bucket resource's real bucket name once both are
// applied, the same post-apply-ID join key launchTemplateIndex uses for an
// ASG's launch_template.id. A bucket managed by the deprecated
// lifecycle_rule block directly (provider v3 and earlier) isn't covered by
// this index at all; convertTerraformResource checks that separately on the
// aws_s3_bucket resource itself, so between the two forms every real
// lifecycle configuration is caught regardless of which the caller's
// provider version uses.
func buildS3LifecycleConfigIndex(all []terraformResource) s3LifecycleConfigIndex {
	idx := s3LifecycleConfigIndex{}
	for _, r := range all {
		if r.Type != "aws_s3_bucket_lifecycle_configuration" {
			continue
		}
		if bucket := getString(r.Values, "bucket"); bucket != "" {
			idx[bucket] = true
		}
	}
	return idx
}

// s3LifecycleBuckets returns the planned addresses of the buckets an
// aws_s3_bucket_lifecycle_configuration names. s3LifecycleConfigIndex joins the
// two by the bucket's name, which is unknown in the configuration's "bucket"
// while the plan still has to create the bucket; the reference isn't.
//
// A reference that could be any instance of a for_each (through each.key)
// counts for all of them: the only use is a nudge to add a rule, and it must
// not go to a bucket that has one.
func s3LifecycleBuckets(show terraformShow) map[string]bool {
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	if len(configIndex) == 0 || show.PlannedValues.RootModule == nil {
		return nil
	}
	flat := flattenTerraformResources(show.PlannedValues.RootModule)
	buckets := plannedRefIndex{}
	for _, r := range flat {
		if r.Type == "aws_s3_bucket" && r.Mode != "data" {
			buckets.add(r.Address)
		}
	}
	out := map[string]bool{}
	for _, r := range flat {
		if r.Type != "aws_s3_bucket_lifecycle_configuration" {
			continue
		}
		ref, ok := referencedResourceAddress(configIndex[stripAllIndexes(r.Address)].Expressions["bucket"], "aws_s3_bucket")
		if !ok {
			continue
		}
		for _, bucket := range buckets.candidates(r.Address, ref) {
			out[bucket] = true
		}
	}
	return out
}

// applyS3LifecycleConfigs marks the buckets s3LifecycleBuckets found.
func applyS3LifecycleConfigs(resources []model.Resource, buckets map[string]bool) {
	for i := range resources {
		if resources[i].Type == "s3_bucket" && buckets[resources[i].Address] {
			resources[i].LifecycleConfigured = true
		}
		applyS3LifecycleConfigs(resources[i].Children, buckets)
	}
}

// clusterServerlessACUIndex resolves a Serverless v2 cluster_instance's real
// min-capacity floor (ACU for Aurora, NCU for Neptune — same block shape on
// both services) via the separate cluster resource it belongs to — the
// third and fourth cross-references this parser makes (see
// launchTemplateIndex's doc comment for the first two): a Serverless v2
// instance's own attributes never carry its real min/max scaling range at
// all — that lives entirely on the owning cluster's
// serverlessv2_scaling_configuration block, joined by the same
// cluster_identifier both resources share. Same "post-apply ID join" caveat
// as launchTemplateIndex: a plan creating both for the first time may leave
// cluster_identifier unresolved, in which case a cluster_instance simply
// finds nothing here and pkg/cost falls back to its assumed floor, exactly
// as it did before this index existed.
type clusterServerlessACUIndex map[string]float64

// buildClusterServerlessACUIndex scans every resource of clusterType (
// "aws_rds_cluster" for Aurora, "aws_neptune_cluster" for Neptune — both
// expose an identical serverlessv2_scaling_configuration block) once before
// conversion, keyed by its own cluster_identifier, to the min_capacity
// declared there. A cluster with no such block (not Serverless v2 at all) or
// no min_capacity set is simply absent from the index.
func buildClusterServerlessACUIndex(all []terraformResource, clusterType string) clusterServerlessACUIndex {
	idx := clusterServerlessACUIndex{}
	for _, r := range all {
		if r.Type != clusterType {
			continue
		}
		id := getStringAttr(r.Values, "cluster_identifier")
		if id == "" {
			continue
		}
		scaling := getNestedBlock(r.Values, "serverlessv2_scaling_configuration")
		if scaling == nil {
			continue
		}
		if minCapacity := getFloat(scaling, "min_capacity"); minCapacity > 0 {
			idx[id] = minCapacity
		}
	}
	return idx
}

// buildClusterStorageTypeIndex scans every resource of clusterType (
// "aws_docdb_cluster" for DocumentDB, "aws_neptune_cluster" for Neptune —
// both expose an identical storage_type argument) once before conversion,
// keyed by its own cluster_identifier (same real attribute
// buildClusterServerlessACUIndex already relies on for this exact
// cross-reference shape), to its declared storage_type. A cluster that
// doesn't declare storage_type at all is simply absent from the index —
// see model.Resource.ClusterStorageType's doc comment for how an absent
// entry resolves to Terraform's own real "standard" default at
// price-lookup time, not a guess made here.
func buildClusterStorageTypeIndex(all []terraformResource, clusterType string) map[string]string {
	idx := map[string]string{}
	for _, r := range all {
		if r.Type != clusterType {
			continue
		}
		id := getStringAttr(r.Values, "cluster_identifier")
		if id == "" {
			continue
		}
		if storageType := getStringAttr(r.Values, "storage_type"); storageType != "" {
			idx[id] = storageType
		}
	}
	return idx
}

// buildClusterInstanceParentIndex scans every resource of clusterType once
// (keyed by its own cluster_identifier, same real attribute
// buildClusterServerlessACUIndex already relies on for this exact purpose)
// and every resource of instanceType (whose own cluster_identifier is a
// reference to that cluster, same field buildClusterServerlessACUIndex's
// caller reads for the Serverless v2 ACU cross-reference), returning
// instanceAddress -> clusterAddress for every instance that resolves —
// narrow, purpose-built nesting for this one specific real relationship
// (Aurora cluster + cluster_instance, Neptune's or DocumentDB's equivalent),
// not a general-purpose implicit-reference resolver (see buildResourceTree's
// own doc comment on isVPCScopedFurniture for why a general resolver is
// deliberately avoided). Without this, a cluster's instance(s) show as
// top-level siblings of their own cluster in the tree rather than nested
// under it, even though the storage/backup charge (on the cluster) and the
// compute charge (on each instance) are two real, correctly-summed halves
// of the same Aurora/Neptune/DocumentDB deployment. A thin wrapper around
// buildClusterInstanceParentIndexAttrs for the common case where both sides
// share the same attribute name.
func buildClusterInstanceParentIndex(all []terraformResource, instanceType, clusterType string) map[string]string {
	return buildClusterInstanceParentIndexAttrs(all, instanceType, "cluster_identifier", clusterType, "cluster_identifier")
}

// capacityReservationOS maps aws_ec2_capacity_reservation's real
// instance_platform values (the exact strings the AWS provider's schema
// accepts) to the catalog's osHourlyMultiplier keys (see
// pkg/pricing/service_ec2.go's osMultipliers, which populates exactly
// "linux"/"windows"/"rhel"/"sles" — not "suse"). Only the base OS family is
// mapped; SQL-Server-bundled platforms ("Windows with SQL Server ...") have
// no corresponding multiplier in the catalog at all, so they're left
// unmapped here and surface as pkg/cost.HourlyRate's real "unsupported os"
// error rather than being guessed at.
func capacityReservationOS(instancePlatform string) string {
	switch instancePlatform {
	case "Linux/UNIX":
		return "linux"
	case "Windows":
		return "windows"
	case "Red Hat Enterprise Linux":
		return "rhel"
	case "SUSE Linux":
		return "sles"
	default:
		return ""
	}
}

// lightsailBlueprintOS maps aws_lightsail_instance's real, required
// blueprint_id (e.g. "amazon_linux_2", "windows_server_2022") to "windows"
// or "" (the catalog's existing Linux/Unix default) for HourlyRate's OS
// field, the same role capacityReservationOS plays for EC2's Linux/Windows
// split. Unlike bundle_id (a fixed enum this catalog cross-references
// directly against real bulk pricing), blueprint_id is an open-ended,
// AWS-curated catalog with no published static list — a genuinely opaque
// reference in the general case, same class of gap as an AMI lookup or
// WorkSpaces' bundle_id. It isn't fully opaque, though: every real AWS
// Lightsail OS blueprint is a short, human-readable slug (amazon_linux_2,
// ubuntu_22_04, debian_12, freebsd_13, opensuse_leap, centos_stream_9,
// windows_server_2022, windows_server_2019, ...), and Windows is the only
// OS family Lightsail offers whose name contains "windows" — no Linux
// distribution or app blueprint (wordpress, lamp, gitlab, magento, ...)
// does or plausibly could collide with it. Confirmed against the real bulk
// offer file that Windows bundles are a genuinely separate, materially
// pricier SKU family from Linux at the same size (e.g. 0.5GB: $0.0067/hr
// Linux vs $0.0128/hr Windows in us-east-1, an ~90% markup) — leaving this
// undetected would silently underprice every real Windows Lightsail
// instance by that much, not just leave it unpriced.
func lightsailBlueprintOS(blueprintID string) string {
	if strings.Contains(strings.ToLower(blueprintID), "windows") {
		return "windows"
	}
	return ""
}

// buildClusterInstanceParentIndexAttrs is buildClusterInstanceParentIndex's
// general form for the same real relationship where the two sides don't
// share an attribute name -- e.g. an aws_eks_cluster's own identity is its
// "name", not a "cluster_identifier" it declares itself, while
// aws_eks_node_group/aws_eks_fargate_profile reference it via "cluster_name".
// clusterIDAttr is read off clusterType (its own declared identity value),
// instanceRefAttr is read off instanceType (its reference to that value).
func buildClusterInstanceParentIndexAttrs(all []terraformResource, instanceType, instanceRefAttr, clusterType, clusterIDAttr string) map[string]string {
	clusterAddrByID := map[string]string{}
	for _, r := range all {
		if r.Type != clusterType {
			continue
		}
		if id := getStringAttr(r.Values, clusterIDAttr); id != "" {
			clusterAddrByID[id] = r.Address
		}
	}
	if len(clusterAddrByID) == 0 {
		return nil
	}

	parents := map[string]string{}
	for _, r := range all {
		if r.Type != instanceType {
			continue
		}
		clusterID := getString(r.Values, instanceRefAttr)
		if clusterID == "" {
			continue
		}
		if clusterAddr, ok := clusterAddrByID[clusterID]; ok {
			parents[r.Address] = clusterAddr
		}
	}
	return parents
}

// taskDefinitionFargateSize is one aws_ecs_task_definition's real declared
// Fargate cpu/memory, already converted to vCPU/GB units (matching
// model.Resource.PodVCPU/PodMemoryGB's own units, so both can share
// pkg/cost.snapToValidFargateSize). ephemeralStorageGB is the task's real
// declared ephemeral_storage.size_in_gib (matching model.Resource.SizeGB's
// reused meaning for these two types — see pkg/cost.HourlyRate's
// "ecs_service"/"ecs_task_definition" case). cpuArchitecture/osFamily are
// the task's real declared runtime_platform.cpu_architecture/
// operating_system_family (matching model.Resource.ECSCPUArchitecture/
// ECSOperatingSystemFamily's own meaning).
type taskDefinitionFargateSize struct {
	vcpu               float64
	memGB              float64
	ephemeralStorageGB float64
	cpuArchitecture    string
	osFamily           string
	// ec2Only: requires_compatibilities excludes FARGATE (EC2/EXTERNAL
	// only), so a service running it is on an EC2/external capacity pool
	// whatever its launch_type says (e.g. none, with an EC2 capacity
	// provider): no Fargate charge, its cost is the instances'.
	ec2Only bool
	// mixed: requires_compatibilities allows FARGATE and something else
	// (["EC2","FARGATE"]). The task definition doesn't say where it runs,
	// so a service takes this size only when it declares Fargate itself
	// (see applyServiceTaskDefinitionSize).
	mixed bool
}

// applyServiceTaskDefinitionSize is applyTaskDefinitionSize for a service
// whose placement onFargate reports (ecsServiceRunsOnFargate): a
// mixed-compatibility task definition's size applies only on Fargate;
// otherwise the service keeps the disclosed smallest size.
func applyServiceTaskDefinitionSize(r *model.Resource, size taskDefinitionFargateSize, onFargate bool) {
	if size.mixed && !onFargate {
		return
	}
	applyTaskDefinitionSize(r, size)
}

// ecsServiceRunsOnFargate: the service itself says it runs on Fargate,
// with launch_type FARGATE or a capacity provider strategy made only of
// FARGATE/FARGATE_SPOT. No launch_type and no strategy means the
// cluster's default capacity provider, which the configuration doesn't
// show; an EC2 capacity provider in the strategy leaves the split unknown.
func ecsServiceRunsOnFargate(launchType string, capacityProviders []string) bool {
	if strings.EqualFold(strings.TrimSpace(launchType), "FARGATE") {
		return true
	}
	if len(capacityProviders) == 0 {
		return false
	}
	for _, cp := range capacityProviders {
		switch strings.ToUpper(strings.TrimSpace(cp)) {
		case "FARGATE", "FARGATE_SPOT":
		default:
			return false
		}
	}
	return true
}

// ecsUsesFargateSpot: the capacity provider strategy names FARGATE_SPOT.
func ecsUsesFargateSpot(capacityProviders []string) bool {
	for _, cp := range capacityProviders {
		if strings.EqualFold(strings.TrimSpace(cp), "FARGATE_SPOT") {
			return true
		}
	}
	return false
}

// ecsCapacityProviders lists the capacity_provider of each strategy block
// (Terraform's capacity_provider_strategy; key names vary by format).
func ecsCapacityProviders(blocks []map[string]interface{}, key string) []string {
	var out []string
	for _, b := range blocks {
		if s, ok := b[key].(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// ecsFargateCompatibility reads requires_compatibilities: whether FARGATE is
// allowed at all, and whether something else is allowed too.
func ecsFargateCompatibility(compat []string) (fargate, mixed bool) {
	for _, c := range compat {
		if strings.EqualFold(strings.TrimSpace(c), "FARGATE") {
			fargate = true
		}
	}
	return fargate, fargate && len(compat) > 1
}

// applyTaskDefinitionSize gives a service the size of the task definition
// it runs, or marks it EC2/external-only (no Fargate charge).
func applyTaskDefinitionSize(r *model.Resource, size taskDefinitionFargateSize) {
	if size.ec2Only {
		r.ECSEC2LaunchType = true
		return
	}
	r.PodVCPU = size.vcpu
	r.PodMemoryGB = size.memGB
	r.SizeGB = int(size.ephemeralStorageGB)
	r.ECSCPUArchitecture = size.cpuArchitecture
	r.ECSOperatingSystemFamily = size.osFamily
}

// taskDefinitionFargateIndex maps an aws_ecs_task_definition's own real
// "family" and "arn" (both real ways aws_ecs_service's task_definition
// attribute can reference it) to its Fargate size — see
// buildTaskDefinitionFargateIndex.
type taskDefinitionFargateIndex map[string]taskDefinitionFargateSize

// buildTaskDefinitionFargateIndex scans every aws_ecs_task_definition once
// before conversion, indexed by both "family" and "arn" (aws_ecs_service's
// task_definition attribute can reference either — a bare family name, a
// "family:revision" string, or the task definition's ARN via a Terraform
// reference like aws_ecs_task_definition.app.arn). Indexes task
// definitions whose requires_compatibilities allows FARGATE. One that
// allows EC2 too is marked mixed: it doesn't say which launch type a
// referencing service uses, so only a service that declares Fargate itself
// takes its size (applyServiceTaskDefinitionSize) -- guessing Fargate for
// an EC2-launched service would be a confidently wrong number, not just an
// unpriced gap (per this project's standing "never guess" rule). cpu/memory are Terraform's own real
// top-level string attributes on the task definition (AWS CPU units/1024 =
// vCPU, MB/1024 = GB, the same units model.Resource.PodVCPU/PodMemoryGB
// already use for k8s_workload) -- both are AWS-mandatory when FARGATE is
// in requires_compatibilities, so an entry only appears here when both
// parsed successfully.
func buildTaskDefinitionFargateIndex(all []terraformResource) taskDefinitionFargateIndex {
	idx := taskDefinitionFargateIndex{}
	for _, r := range all {
		if r.Type != "aws_ecs_task_definition" {
			continue
		}
		size, ok := fargateSizeFromTaskDefinition(r.Values)
		if !ok {
			continue
		}
		if family := getString(r.Values, "family"); family != "" {
			idx[family] = size
		}
		if arn := getStringAttr(r.Values, "arn"); arn != "" {
			idx[arn] = size
		}
	}
	return idx
}

// fargateSizeFromTaskDefinition reads one aws_ecs_task_definition's real
// Fargate size from its planned values, with the rules documented on
// buildTaskDefinitionFargateIndex: requires_compatibilities allows FARGATE
// (mixed when it allows something else too), cpu and memory both declared.
func fargateSizeFromTaskDefinition(values map[string]interface{}) (taskDefinitionFargateSize, bool) {
	compat := getStringList(values, "requires_compatibilities")
	if ecsCompatExcludesFargate(compat) {
		return taskDefinitionFargateSize{ec2Only: true}, true
	}
	fargate, mixed := ecsFargateCompatibility(compat)
	if !fargate {
		return taskDefinitionFargateSize{}, false
	}
	cpuUnits := getNumericString(values, "cpu")
	memoryMB := getNumericString(values, "memory")
	if cpuUnits <= 0 || memoryMB <= 0 {
		return taskDefinitionFargateSize{}, false
	}
	runtimePlatform := getNestedBlock(values, "runtime_platform")
	return taskDefinitionFargateSize{
		vcpu:               cpuUnits / 1024,
		memGB:              memoryMB / 1024,
		ephemeralStorageGB: getFloat(getNestedBlock(values, "ephemeral_storage"), "size_in_gib"),
		cpuArchitecture:    getString(runtimePlatform, "cpu_architecture"),
		osFamily:           getString(runtimePlatform, "operating_system_family"),
		mixed:              mixed,
	}, true
}

// ecsCompatExcludesFargate reports a task definition declared only for EC2
// and/or EXTERNAL (["EC2"], ["EXTERNAL"], ["EC2","EXTERNAL"]): it can only
// run on an EC2/external capacity pool whose cost is the instances', so it
// carries no Fargate charge of its own. An empty list (not declared), any
// FARGATE, or any other value (MANAGED_INSTANCES, whose instances and
// management fee aren't modelled) stays undecided: never priced as free.
func ecsCompatExcludesFargate(compat []string) bool {
	if len(compat) == 0 {
		return false
	}
	for _, c := range compat {
		switch strings.ToUpper(strings.TrimSpace(c)) {
		case "EC2", "EXTERNAL":
		default:
			return false
		}
	}
	return true
}

// ecsClusterShortName reduces an aws_ecs_service "cluster" attribute (a bare
// cluster name, or the cluster ARN
// "arn:aws:ecs:<region>:<acct>:cluster/<name>") to the plain name AWS/ECS's
// CloudWatch "ClusterName" dimension uses. "default" is ECS's own implicit
// cluster when the attribute is omitted entirely.
func ecsClusterShortName(cluster string) string {
	cluster = strings.TrimSpace(cluster)
	if cluster == "" {
		return "default"
	}
	if idx := strings.LastIndex(cluster, "/"); idx != -1 {
		return cluster[idx+1:]
	}
	return cluster
}

// ecsServiceMetricName is the AWS/ECS "ServiceName" CloudWatch dimension for
// an aws_ecs_service: its declared "name" attribute, falling back to the
// Terraform block label when the parser couldn't read one.
func ecsServiceMetricName(declaredName, blockLabel string) string {
	if n := strings.TrimSpace(declaredName); n != "" {
		return n
	}
	return blockLabel
}

// resolveTaskDefinitionFargateSize resolves aws_ecs_service's real declared
// task_definition attribute against idx -- either a bare "family" or
// "family:revision" string, or a Terraform-resolved ARN.
func resolveTaskDefinitionFargateSize(idx taskDefinitionFargateIndex, taskDefinition string) (taskDefinitionFargateSize, bool) {
	if taskDefinition == "" {
		return taskDefinitionFargateSize{}, false
	}
	if size, ok := idx[taskDefinition]; ok {
		return size, true
	}
	if family, _, found := strings.Cut(taskDefinition, ":"); found {
		if size, ok := idx[family]; ok {
			return size, true
		}
	}
	return taskDefinitionFargateSize{}, false
}

// referencedFargateTaskDefinitions returns the set of aws_ecs_task_definition
// "family"/"arn" identifiers (the same two join keys taskDefinitionFargateIndex
// itself indexes by) that at least one aws_ecs_service in the same plan
// successfully resolves via resolveTaskDefinitionFargateSize. A task
// definition in this set already has its real Fargate compute cost counted
// through that service's own "ecs_service" line (see pkg/cost.HourlyRate's
// "ecs_service"/"ecs_task_definition" case) -- pricing the standalone
// aws_ecs_task_definition a second time would double-count the estimate for
// this project's single most common ECS Fargate pattern: a task definition
// plus the service that runs it, always declared together. Only used to
// suppress that second charge (see convertTerraformResource's
// "aws_ecs_task_definition" case) -- a task definition nobody's service
// references yet still gets the existing flat-baseline fallback, unchanged.
func referencedFargateTaskDefinitions(all []terraformResource, idx taskDefinitionFargateIndex) map[string]bool {
	referenced := map[string]bool{}
	for _, r := range all {
		if r.Type != "aws_ecs_service" {
			continue
		}
		taskDefinition := getString(r.Values, "task_definition")
		if _, ok := resolveTaskDefinitionFargateSize(idx, taskDefinition); !ok {
			continue
		}
		referenced[taskDefinition] = true
		if family, _, found := strings.Cut(taskDefinition, ":"); found {
			referenced[family] = true
		}
	}
	return referenced
}

// lambdaFunctionArchitectureIndex maps an aws_lambda_function's own real
// "function_name", "arn", and "qualified_arn" (all real ways
// aws_lambda_provisioned_concurrency_config's function_name attribute can
// reference it -- Terraform's real schema accepts "Name or ARN of the
// Lambda Function") to its real declared architecture ("x86_64"/"arm64",
// see lambdaArchitectureFrom) -- same "index by every real reference form,
// resolve at the referencing resource" pattern as
// taskDefinitionFargateIndex/buildTaskDefinitionFargateIndex above.
type lambdaFunctionArchitectureIndex map[string]string

// buildLambdaFunctionArchitectureIndex scans every aws_lambda_function once
// before conversion. Used by aws_lambda_provisioned_concurrency_config to
// resolve its real declared architecture -- unlike memory_size (which lives
// only on the referenced function and can't be cross-referenced at all, see
// pkg/pricing.lambdaProvisionedConcurrencyGBSecondHourly's doc comment),
// architecture only has two real values and is safe to resolve here.
func buildLambdaFunctionArchitectureIndex(all []terraformResource) lambdaFunctionArchitectureIndex {
	idx := lambdaFunctionArchitectureIndex{}
	for _, r := range all {
		if r.Type != "aws_lambda_function" {
			continue
		}
		arch := lambdaArchitectureFrom(getStringList(r.Values, "architectures"))
		if arch == "" {
			continue
		}
		if functionName := getString(r.Values, "function_name"); functionName != "" {
			idx[functionName] = arch
		}
		if arn := getStringAttr(r.Values, "arn"); arn != "" {
			idx[arn] = arch
		}
		if qualifiedARN := getStringAttr(r.Values, "qualified_arn"); qualifiedARN != "" {
			idx[qualifiedARN] = arch
		}
	}
	return idx
}

// bedrockModelIDToCatalogName maps a Bedrock foundation model ID (the
// version-qualified form, e.g. "amazon.nova-lite-v1:0" — any trailing
// context-window variant segment like ":300k" is stripped before this
// lookup by bedrockModelCatalogKey, since AWS Price List's Provisioned
// Throughput rate for a model doesn't vary by context window) to this
// tool's normalized price-catalog key fragment (matching
// pkg/pricing.bedrockProvisionedThroughputModelHourly's key derivation:
// lowercased, spaces stripped). Confirmed against AWS's own "Supported
// Region and models for Provisioned Throughput" doc and the real bulk offer
// file, region by region (not just us-east-1 — Provisioned Throughput
// availability is genuinely region-restricted per model, confirmed against
// live data for every entry below): Amazon's own Nova/Titan models
// (available in a several-region subset, us-east-1 among them) and Meta
// Llama 3.1/3.2 (available in us-west-2 only — a Llama model_arn resolves
// fine everywhere, but only prices successfully when the analyzed region's
// own catalog actually has a us-west-2-fetched Llama rate). Anthropic
// Claude and Cohere models are purchasable via the same Bedrock API (per
// AWS's own docs) but confirmed to have zero matching SKU in every region's
// real bulk offer file this project checked — consistent with those
// needing a negotiated/quote-only rate rather than a self-service one, see
// pkg/pricing.bedrockProvisionedThroughputModelHourly's doc comment.
var bedrockModelIDToCatalogName = map[string]string{
	"amazon.nova-micro-v1:0":            "novamicro",
	"amazon.nova-lite-v1:0":             "novalite",
	"amazon.nova-pro-v1:0":              "novapro",
	"amazon.nova-canvas-v1:0":           "novacanvas",
	"amazon.nova-2-lite-v1:0":           "nova2.0lite",
	"amazon.titan-text-express-v1":      "titantextg1express",
	"amazon.titan-text-lite-v1":         "titantextg1lite",
	"amazon.titan-text-premier-v1:0":    "titantextg1premier",
	"amazon.titan-image-generator-v1":   "titanimagegeneratorg1",
	"amazon.titan-image-generator-v2:0": "titanimagegeneratorv2",
	"amazon.titan-embed-text-v1":        "titanembeddingsg1text",
	"amazon.titan-embed-text-v1:2":      "titanembeddingsg1text",
	"amazon.titan-embed-image-v1":       "titanembeddingsg1image",
	"amazon.titan-embed-image-v1:0":     "titanembeddingsg1image",
	// Meta Llama 3.1/3.2 — Provisioned Throughput only in us-west-2.
	"meta.llama3-1-70b-instruct-v1:0": "llama3.170b",
	"meta.llama3-1-8b-instruct-v1:0":  "llama3.18b",
	"meta.llama3-2-11b-instruct-v1:0": "llama3.211b",
	"meta.llama3-2-1b-instruct-v1:0":  "llama3.21b",
	"meta.llama3-2-3b-instruct-v1:0":  "llama3.23b",
	"meta.llama3-2-90b-instruct-v1:0": "llama3.290b",
}

// bedrockModelCatalogKey resolves an aws_bedrock_provisioned_model_throughput
// resource's model_arn + commitment_duration into the composite
// "<model>_<commitment tier>" key pkg/cost's "bedrock_provisioned_throughput"
// case looks up. Returns ok=false when model_arn can't be resolved: either
// it references a custom/fine-tuned/imported model (a
// "/custom-model/"|"/provisioned-model/"|"/imported-model/" ARN segment —
// resolving the base model those are fine-tuned from would need a
// cross-reference this project deliberately limits to its four existing
// cases (ASG, SageMaker endpoint, Aurora Serverless v2's cluster join,
// Neptune Serverless's cluster join — see
// launchTemplateIndex/sagemakerEndpointConfigIndex/clusterServerlessACUIndex
// above), or it's a foundation model this table doesn't cover yet.
func bedrockModelCatalogKey(modelArn, commitmentDuration string) (string, bool) {
	// ARN shape is arn:partition:service:region:account-id:resource, where
	// resource is "<resource-type>/<resource-id>" — a foundation model has
	// no account-id segment (it's AWS-owned, not account-owned), so its ARN
	// reads ...:region::foundation-model/<id> (a bare colon, not a slash,
	// immediately precedes "foundation-model").
	modelID := modelArn
	switch {
	case strings.Contains(modelArn, "foundation-model/"):
		modelID = modelArn[strings.LastIndex(modelArn, "foundation-model/")+len("foundation-model/"):]
	case strings.Contains(modelArn, "custom-model/"),
		strings.Contains(modelArn, "provisioned-model/"),
		strings.Contains(modelArn, "imported-model/"):
		return "", false
	}
	// Strip a trailing context-window variant segment (e.g.
	// "amazon.nova-lite-v1:0:300k" -> "amazon.nova-lite-v1:0") — Provisioned
	// Throughput purchases require a contextual model ID, but the price
	// doesn't vary by context window, only by base model.
	if parts := strings.SplitN(modelID, ":", 3); len(parts) == 3 {
		modelID = parts[0] + ":" + parts[1]
	}
	catalogName, ok := bedrockModelIDToCatalogName[modelID]
	if !ok {
		return "", false
	}
	var tier string
	switch commitmentDuration {
	case "SixMonths":
		tier = "6months"
	case "OneMonth":
		tier = "1month"
	case "":
		tier = "nocommit"
	default:
		return "", false
	}
	return catalogName + "_" + tier, true
}

func convertTerraformResource(res terraformResource, launchTemplates launchTemplateIndex, sagemakerEndpointConfigs sagemakerEndpointConfigIndex, s3LifecycleConfigs s3LifecycleConfigIndex, clusterServerlessACUs clusterServerlessACUIndex, clusterServerlessNCUs clusterServerlessACUIndex, docdbClusterStorageTypes map[string]string, neptuneClusterStorageTypes map[string]string, taskDefFargate taskDefinitionFargateIndex, referencedTaskDefs map[string]bool, lambdaFunctionArchitectures lambdaFunctionArchitectureIndex, clientVPNAssociations map[string]int, providerRegions map[string]string) (*model.Resource, error) {
	name := normalizeTerraformResourceName(res)

	// A resource's own region/availability_zone attribute (when it exposes
	// one) is the most specific signal and wins first. Most AWS resource
	// types don't expose either, though -- for those, the provider block the
	// resource actually uses (res.ProviderConfigKey, e.g. "aws.eu" for a
	// `provider = aws.eu` meta-argument) is a real per-resource signal this
	// tool used to ignore entirely, silently falling back to the single
	// infrastructure-wide default region for EVERY resource that didn't set
	// its own AZ -- the common case for a genuinely multi-region Terraform
	// config (aliased providers), and the exact pattern
	// cost.NewCalculatorWithRegions exists to price correctly. Only when
	// neither signal is available does this stay "" or the caller's
	// eventual infra-wide default fallback.
	region := inferTerraformRegion(res.Values)
	if region == "" {
		region = regionForProviderKey(res.ProviderConfigKey, providerRegions)
	}

	switch res.Type {
	// root_block_device/ebs_block_device are real, extremely common
	// aws_instance attributes AWS bills as ordinary EBS storage on top of
	// the instance's own compute rate -- confirmed against the real
	// terraform-provider-aws schema (both blocks expose volume_size/
	// volume_type/iops/throughput, same field names aws_ebs_volume's own
	// case above already reads). Previously left entirely unread here, so
	// any real Terraform aws_instance declaring an explicit root volume
	// size/type (a standard, near-universal production pattern -- e.g.
	// `root_block_device { volume_size = 50, volume_type = "gp3" }`) or
	// extra data volumes inline (ebs_block_device) had that whole real
	// storage cost silently dropped to $0, even though HourlyRate's "ec2"
	// case has always known how to price resource.SizeGB/VolumeType/IOPS/
	// Throughput on an "ec2" resource (added for --what-if, never wired to
	// a real parsed instance until now). root_block_device's real values
	// go directly on this resource's own SizeGB/VolumeType/IOPS/Throughput
	// (AWS bills exactly one root volume per instance, same "one root
	// volume" cardinality aws_launch_template's identical block encodes);
	// each ebs_block_device entry becomes its own "ebs" Children resource,
	// same "spawns an implicit AWS-billed sub-resource" pattern
	// aws_vpn_connection's transit_gateway attachment child above uses --
	// AWS bills each additional data volume as its own independent EBS
	// volume, not folded into the instance's single root-volume rate. Not
	// declaring root_block_device at all (root volume size then comes from
	// the AMI's own snapshot, unknowable without a real AWS lookup) leaves
	// SizeGB 0, the same "don't guess" posture as everything else this
	// parser can't resolve statically.
	// aws_spot_instance_request is aws_instance's Spot-market sibling — the
	// same instance schema (instance_type/ami/root_block_device/...), always
	// Spot. Previously an unsupported type (silent $0); handled here so it at
	// least surfaces as unpriced Spot capacity rather than vanishing.
	case "aws_instance", "aws_spot_instance_request":
		r := &model.Resource{
			Type:         "ec2",
			Name:         name,
			InstanceType: getString(res.Values, "instance_type"),
			Tenancy:      getString(res.Values, "tenancy"),
			PublicIPv4:   getBool(res.Values, "associate_public_ip_address"),
			EC2Stopped:   ec2StateStopped(getString(res.Values, "instance_state")),
			// instance_market_options { market_type = "spot" } makes a plain
			// aws_instance Spot-market capacity; aws_spot_instance_request is
			// always Spot. See model.Resource.SpotMarket.
			SpotMarket: res.Type == "aws_spot_instance_request" ||
				strings.EqualFold(getString(getNestedBlock(res.Values, "instance_market_options"), "market_type"), "spot"),
			Region: region,
		}
		// The AMI decides the OS rate (see ami_platform.go). ami is
		// Optional when a launch_template supplies the image; empty also
		// when it's only known after apply (an image looked up at apply
		// time): then the OS is unknown and priced as Linux, disclosed.
		r.ImageID = getString(res.Values, "ami")
		if r.ImageID == "" {
			if lt := getNestedBlock(res.Values, "launch_template"); lt != nil {
				r.ImageID = launchTemplates.imageFor(getString(lt, "id"), getString(lt, "name"))
			}
		}
		if r.ImageID == "" {
			r.OSAssumed = true
		}
		if root := getNestedBlock(res.Values, "root_block_device"); root != nil {
			volumeType := getString(root, "volume_type")
			r.SizeGB = getInt(root, "volume_size")
			r.VolumeType = volumeType
			r.IOPS = getInt(root, "iops")
			r.Throughput = getFloat(root, "throughput")
		}
		for i, ebd := range getBlockList(res.Values, "ebs_block_device") {
			volumeType := getString(ebd, "volume_type")
			childName := name + "-ebs-" + strconv.Itoa(i)
			if deviceName := getString(ebd, "device_name"); deviceName != "" {
				childName = name + " (" + deviceName + ")"
			}
			r.Children = append(r.Children, model.Resource{
				Type:       "ebs",
				Name:       childName,
				SizeGB:     getInt(ebd, "volume_size"),
				VolumeType: volumeType,
				IOPS:       getInt(ebd, "iops"),
				Throughput: getFloat(ebd, "throughput"),
				Region:     region,
			})
		}
		return r, nil
	// aws_spot_fleet_request / aws_ec2_fleet launch `target_capacity`
	// weighted units spread across the instance types in
	// launch_specification / launch_template_config overrides, picked per the
	// allocation strategy. Previously unsupported (silent $0). Now: when
	// every spec resolves to ONE distinct instance type, price it as that
	// many Spot (or on-demand) instances; otherwise emit an
	// "ec2_fleet_unresolved" node that renders [Not available] rather than
	// $0 — a weighted multi-type fleet has no single defensible rate. Same
	// distinct-unresolved-type pattern as aws_autoscaling_group below.
	case "aws_spot_fleet_request", "aws_ec2_fleet":
		spot := true
		capacity := getInt(res.Values, "target_capacity")
		if res.Type == "aws_ec2_fleet" {
			if tcs := getNestedBlock(res.Values, "target_capacity_specification"); tcs != nil {
				capacity = getInt(tcs, "total_target_capacity")
				// default_target_capacity_type is "spot" or "on-demand"; a
				// fleet is priced as Spot unless it's explicitly on-demand.
				spot = !strings.EqualFold(getString(tcs, "default_target_capacity_type"), "on-demand")
			}
		}
		fleetTypes := map[string]bool{}
		for _, ls := range getBlockList(res.Values, "launch_specification") {
			if it := getString(ls, "instance_type"); it != "" {
				fleetTypes[strings.ToLower(it)] = true
			}
		}
		for _, ltc := range getBlockList(res.Values, "launch_template_config") {
			overrides := append(getBlockList(ltc, "overrides"), getBlockList(ltc, "override")...)
			for _, ov := range overrides {
				if it := getString(ov, "instance_type"); it != "" {
					fleetTypes[strings.ToLower(it)] = true
				}
			}
			if len(overrides) == 0 {
				// No per-type overrides: the referenced launch template's own
				// instance_type is the whole fleet (cross-ref, same index the
				// ASG case uses).
				if lts := getNestedBlock(ltc, "launch_template_specification"); lts != nil {
					id := getString(lts, "id", "launch_template_id")
					ltName := getString(lts, "name", "launch_template_name")
					if it := launchTemplates.byID[id]; it != "" {
						fleetTypes[strings.ToLower(it)] = true
					} else if it := launchTemplates.byName[ltName]; it != "" {
						fleetTypes[strings.ToLower(it)] = true
					}
				}
			}
		}
		fleetType := ""
		if len(fleetTypes) == 1 {
			for t := range fleetTypes {
				fleetType = t
			}
		}
		fleetResourceType := "ec2"
		if fleetType == "" {
			fleetResourceType = "ec2_fleet_unresolved"
		}
		r := &model.Resource{
			Type:         fleetResourceType,
			Name:         name,
			InstanceType: fleetType,
			SpotMarket:   spot,
			Region:       region,
		}
		if capacity > 0 {
			r.Count = capacity
		}
		return r, nil
	// aws_autoscaling_group is the one resource this parser cross-
	// references another declared resource for (see launchTemplateIndex's
	// doc comment) — its own attributes never carry an instance_type,
	// only a reference (by real ID for launch_template, by name for the
	// older launch_configuration) to a separate resource that does.
	// mixed_instances_policy (multiple possible instance types with
	// weighted overrides) isn't resolved — an ASG configured that way
	// stays unpriced, a documented gap rather than a guess at which
	// override instance type actually gets used.
	case "aws_autoscaling_group":
		instanceType := ""
		imageID := ""
		var blockDevices []blockDeviceSpec
		if lt := getNestedBlock(res.Values, "launch_template"); lt != nil {
			imageID = launchTemplates.imageFor(getString(lt, "id"), getString(lt, "name"))
			if id := getString(lt, "id"); id != "" {
				instanceType = launchTemplates.byID[id]
				blockDevices = launchTemplates.blockDevicesByID[id]
			}
			if instanceType == "" {
				// launch_template.id and .name are mutually exclusive in the
				// real AWS provider schema -- id is only known post-apply, so
				// a plan/config that references its launch template by name
				// alone (a common, entirely valid pattern) must be resolved
				// here too, not just by id.
				if ltName := getString(lt, "name"); ltName != "" {
					instanceType = launchTemplates.byName[ltName]
					blockDevices = launchTemplates.blockDevicesByName[ltName]
				}
			}
		}
		if instanceType == "" {
			if configName := getString(res.Values, "launch_configuration"); configName != "" {
				instanceType = launchTemplates.byConfigName[configName]
				blockDevices = launchTemplates.blockDevicesByConfigName[configName]
				imageID = launchTemplates.imageByConfigName[configName]
			}
		}
		// An unresolved cross-reference (mixed_instances_policy, or simply a
		// brand-new plan where the launch_template's real "id" is still
		// "known after apply") leaves instanceType empty — the ASG still
		// shows up in the tree and total_resources, priced $0, rather than
		// vanishing from the report the way an unmapped CloudFormation/
		// Pulumi type used to (see convertCFNResource's default case).
		// Deliberately NOT Type "ec2" here: validateResource requires
		// instance_type for that type and fails the *entire* infrastructure
		// load on one bad resource (the right behavior for a hand-authored
		// own-schema YAML typo) — a distinct, unmapped-looking type avoids
		// that hard failure the same way any other unmapped type does,
		// while still resolving to "ec2" once the reference is known.
		resourceType := "ec2"
		if instanceType == "" {
			resourceType = "autoscaling_group_unresolved"
		}
		r := &model.Resource{
			Type:         resourceType,
			Name:         name,
			InstanceType: instanceType,
			Region:       region,
		}
		// The template's AMI (see ami_platform.go). An unresolved ASG gets
		// it later with its instance type (applyASGLaunchTemplateInstanceTypes).
		if resourceType == "ec2" {
			r.ImageID = imageID
			r.OSAssumed = imageID == ""
		}
		r.AutoScaled = true
		if desired := getInt(res.Values, "desired_capacity"); desired > 0 {
			r.Count = desired
		} else if isExplicitZeroInt(res.Values, "desired_capacity") {
			// desired_capacity was explicitly declared as 0 (a deliberate
			// scale-to-zero), not simply omitted -- must not fall back to
			// max_size/min_size below, which would silently overcharge for
			// instances that aren't actually running.
			r.DesiredZero = true
		} else {
			r.AutoScalingMax = getInt(res.Values, "max_size")
			r.AutoScalingMin = getInt(res.Values, "min_size")
		}
		// Round 28: the launch template's/launch configuration's own real
		// declared EBS volumes, one per instance in the fleet -- see
		// ebsChildrenFromBlockDevices' doc comment for why each child copies
		// r's own already-resolved Count/DesiredZero/AutoScalingMax/
		// AutoScalingMin rather than defaulting to 1. Only attached once
		// instanceType itself resolved (resourceType == "ec2") -- blockDevices
		// is only ever populated alongside a resolved instanceType anyway
		// (see buildLaunchTemplateIndex), but gating explicitly here avoids
		// ever pricing real storage under an "autoscaling_group_unresolved"
		// node whose own compute cost stays unpriced.
		if resourceType == "ec2" {
			r.Children = append(r.Children, ebsChildrenFromBlockDevices(blockDevices, name, region, r.Count, r.DesiredZero, r.AutoScalingMax, r.AutoScalingMin)...)
		}
		return r, nil
	// Round 28: aws_elastic_beanstalk_environment provisions a real hidden
	// EC2 Auto Scaling group (and, for a load-balanced environment, a real
	// load balancer) behind an internal CloudFormation nested stack that
	// never shows up as a separate aws_instance/aws_lb resource in the
	// plan -- see elasticBeanstalkEnvironmentResource's doc comment for the
	// real, cited AWS-documented dimensions this reads (never a guess).
	case "aws_elastic_beanstalk_environment":
		var settings []beanstalkSetting
		for _, s := range getBlockList(res.Values, "setting") {
			settings = append(settings, beanstalkSetting{
				namespace: getString(s, "namespace"),
				name:      getString(s, "name"),
				value:     getString(s, "value"),
			})
		}
		return elasticBeanstalkEnvironmentResource(settings, name, region), nil
	case "aws_ebs_volume":
		volumeType := getString(res.Values, "type", "volume_type")
		return &model.Resource{
			Type:       "ebs",
			Name:       name,
			SizeGB:     getInt(res.Values, "size"),
			VolumeType: volumeType,
			IOPS:       getInt(res.Values, "iops"),
			Throughput: getFloat(res.Values, "throughput"),
			Region:     region,
		}, nil
	case "aws_ebs_block_device":
		volumeType := getString(res.Values, "volume_type", "type")
		return &model.Resource{
			Type:       "ebs",
			Name:       name,
			SizeGB:     getInt(res.Values, "volume_size"),
			VolumeType: volumeType,
			IOPS:       getInt(res.Values, "iops"),
			Throughput: getFloat(res.Values, "throughput"),
			Region:     region,
		}, nil
	// LifecycleConfigured checks both ways the AWS provider expresses a
	// lifecycle rule (see s3LifecycleConfigIndex's doc comment): the
	// modern, separate aws_s3_bucket_lifecycle_configuration resource
	// (cross-referenced by bucket name/ID, s3LifecycleConfigs), or the
	// older deprecated lifecycle_rule block still accepted directly on
	// aws_s3_bucket itself.
	case "aws_s3_bucket":
		bucketID := getString(res.Values, "bucket", "id")
		hasLifecycle := s3LifecycleConfigs[bucketID] || getNestedBlock(res.Values, "lifecycle_rule") != nil
		return &model.Resource{
			Type:                "s3_bucket",
			Name:                name,
			Region:              region,
			LifecycleConfigured: hasLifecycle,
		}, nil
	// aws_s3_bucket_replication_configuration: rule[].status/
	// rule[].destination.replication_time.status are real, always-
	// statically-declared attributes -- see model.Resource.
	// S3ReplicationEnabled's doc comment for why only the RTC $/GB
	// surcharge is priced (needs a --usage-file S3ReplicatedGB input;
	// plain replication data transfer's rate genuinely depends on an
	// unresolved destination region, so it's deliberately left unpriced
	// rather than guessed). Nested under its source aws_s3_bucket via
	// "bucket" above (associationReferenceParentSpecs).
	case "aws_s3_bucket_replication_configuration":
		replicationEnabled := false
		rtcEnabled := false
		for _, rule := range getBlockList(res.Values, "rule") {
			if strings.EqualFold(getString(rule, "status"), "Enabled") {
				replicationEnabled = true
			}
			destination := getNestedBlock(rule, "destination")
			replicationTime := getNestedBlock(destination, "replication_time")
			if strings.EqualFold(getString(replicationTime, "status"), "Enabled") {
				rtcEnabled = true
			}
		}
		return &model.Resource{
			Type:                            "s3_bucket_replication",
			Name:                            name,
			S3ReplicationEnabled:            replicationEnabled,
			S3ReplicationTimeControlEnabled: rtcEnabled,
			Region:                          region,
		}, nil
	// availability_zone_name/throughput_mode/provisioned_throughput_in_mibps
	// are real, always-statically-declared top-level attributes — unlike
	// the file system's actual stored data (usage-driven, no Terraform
	// attribute expresses it), see model.Resource.EFSOneZone's doc comment.
	case "aws_efs_file_system":
		return &model.Resource{
			Type:                          "efs_file_system",
			Name:                          name,
			EFSOneZone:                    getString(res.Values, "availability_zone_name") != "",
			EFSThroughputMode:             getString(res.Values, "throughput_mode"),
			EFSProvisionedThroughputMibps: getFloat(res.Values, "provisioned_throughput_in_mibps"),
			Region:                        region,
		}, nil
	case "aws_db_instance":
		engine := getString(res.Values, "engine")
		volumeType := getString(res.Values, "storage_type")
		allocatedStorage := getInt(res.Values, "allocated_storage")
		return &model.Resource{
			Type:         "rds",
			Name:         name,
			InstanceType: getString(res.Values, "instance_class"),
			SizeGB:       allocatedStorage,
			VolumeType:   volumeType,
			IOPS:         getInt(res.Values, "iops"),
			Throughput:   getFloat(res.Values, "storage_throughput"),
			MultiAZ:      getBool(res.Values, "multi_az"),
			BackupDays:   backupRetentionDays(res.Values, "backup_retention_period"),
			Region:       region,
			// A read replica whose replicate_source_db is a full ARN is
			// cross-region by definition — its source can't be in this plan,
			// so rdsReplicaSourceAttributes never resolves its storage/engine.
			// With no allocated_storage of its own, $0 storage + a generic
			// instance rate is a silent undercharge; flag it so HourlyRate
			// surfaces [Not available] instead.
			RDSCrossRegionReplicaUnpriced: allocatedStorage == 0 &&
				strings.HasPrefix(getString(res.Values, "replicate_source_db"), "arn:"),
			// Engine/LicenseModel: real, always-statically-declared
			// attributes -- see model.Resource.LicenseModel's doc comment
			// for how cost.PriceCatalog uses this pair to look up the real
			// per-engine/edition Multi-AZ premium instead of the flat
			// region-wide fallback every engine used to get regardless of
			// its real SQL Server/Oracle edition.
			Engine:                    engine,
			LicenseModel:              getString(res.Values, "license_model"),
			DBEngineVersion:           getString(res.Values, "engine_version"),
			DBExtendedSupportDisabled: extendedSupportDisabled(getString(res.Values, "engine_lifecycle_support")),
		}, nil
	case "aws_rds_cluster":
		// engine_mode/scaling_configuration.min_capacity are Aurora
		// Serverless v1's declared capacity — read directly here (unlike
		// v2's serverlessv2_scaling_configuration, v1's scaling_configuration
		// lives on this same resource, not a separate
		// aws_rds_cluster_instance, so no cross-reference/index is needed).
		// A normal provisioned cluster leaves both zero-value; see
		// pkg/cost/prices.go's "rds_cluster" case for how EngineMode is used.
		r := &model.Resource{
			Type:        "rds_cluster",
			Name:        name,
			BackupDays:  backupRetentionDays(res.Values, "backup_retention_period"),
			Region:      region,
			EngineMode:  getString(res.Values, "engine_mode"),
			MinCapacity: getFloat(getNestedBlock(res.Values, "scaling_configuration"), "min_capacity"),
			Engine:      getString(res.Values, "engine"),
			VolumeType:  getString(res.Values, "storage_type"),
			// Only a Multi-AZ DB cluster (below) bills compute here; an
			// Aurora cluster's instances inherit these
			// (rdsClusterInstanceEngines).
			DBEngineVersion:           getString(res.Values, "engine_version"),
			DBExtendedSupportDisabled: extendedSupportDisabled(getString(res.Values, "engine_lifecycle_support")),
		}
		// db_cluster_instance_class present => this is a non-Aurora "Multi-AZ
		// DB cluster" (MySQL/PostgreSQL, 1 writer + 2 readable standbys), which
		// carries its own bundled compute + storage cost on this resource —
		// unlike a provisioned Aurora cluster (whose cost is on the sibling
		// aws_rds_cluster_instance and leaves these unset here). See
		// pkg/cost/prices.go's "rds_cluster" case (multiAZDBCluster).
		if instanceClass := getString(res.Values, "db_cluster_instance_class"); instanceClass != "" {
			allocated := getInt(res.Values, "allocated_storage")
			r.InstanceType = instanceClass
			r.SizeGB = allocated
			r.IOPS = getInt(res.Values, "iops")
			r.Throughput = getFloat(res.Values, "storage_throughput")
			r.MultiAZ = true
		}
		return r, nil
	// aws_rds_cluster_instance is where Aurora's actual per-node compute cost
	// lives — aws_rds_cluster above is just the cluster's storage/backup
	// metadata. The generic "strip aws_" fallback would have produced
	// "rds_cluster_instance" with no instance_class read at all, so every
	// Aurora writer/reader instance silently priced at $0 (and, since the
	// renderer folds zero-cost children into their parent row, vanished from
	// the tree entirely instead of showing as an unpriced resource).
	case "aws_rds_cluster_instance":
		r := &model.Resource{
			Type:            "rds_cluster_instance",
			Name:            name,
			InstanceType:    getString(res.Values, "instance_class"),
			Region:          region,
			Engine:          getString(res.Values, "engine"),
			DBEngineVersion: getString(res.Values, "engine_version"),
		}
		// Aurora Serverless v2's real min ACU floor lives on the separate
		// aws_rds_cluster resource this instance belongs to (see
		// clusterServerlessACUIndex's doc comment) — resolved here when
		// possible; pkg/cost falls back to its assumed 0.5 ACU floor when
		// MinCapacity is left at 0 (cross-reference unresolved, or this
		// isn't a db.serverless instance at all).
		if strings.EqualFold(r.InstanceType, "db.serverless") {
			if clusterID := getString(res.Values, "cluster_identifier"); clusterID != "" {
				if acu, ok := clusterServerlessACUs[clusterID]; ok {
					r.MinCapacity = acu
				}
			}
		}
		return r, nil
	case "aws_dynamodb_table":
		gsiRCU, gsiWCU := dynamoGSICapacity(res.Values)
		return &model.Resource{
			Type:         "dynamodb_table",
			Name:         name,
			DynamoMode:   terraformDynamoMode(getString(res.Values, "billing_mode")),
			DynamoRCU:    getInt(res.Values, "read_capacity"),
			DynamoWCU:    getInt(res.Values, "write_capacity"),
			DynamoGSIRCU: gsiRCU,
			DynamoGSIWCU: gsiWCU,
			TableClass:   getString(res.Values, "table_class"),
			// DynamoReplicaCount: Global Tables V2's "replica" blocks — see
			// model.Resource.DynamoReplicaCount's doc comment. A replica
			// carries no read_capacity/write_capacity of its own (inherited
			// from the table), so only the count is read here.
			DynamoReplicaCount: len(getBlockList(res.Values, "replica")),
			// stream_enabled/stream_view_type are real, always-statically-
			// declared attributes -- see model.Resource.DynamoDBStreamEnabled's
			// doc comment for the real per-read-request-unit surcharge this
			// enables (needs a --usage-file DynamoDBStreamReadRequestUnits
			// input, genuinely usage-driven).
			DynamoDBStreamEnabled:  getBool(res.Values, "stream_enabled"),
			DynamoDBStreamViewType: getString(res.Values, "stream_view_type"),
			Region:                 region,
		}, nil
	// aws_verifiedaccess_endpoint's endpoint_type picks which of AWS's two
	// real per-Application-hour rates applies: "cidr" is the non-HTTP rate,
	// "load-balancer"/"network-interface" (HTTP/HTTPS) are the higher one —
	// see pkg/pricing.verifiedAccessHTTPEndpointHourly/
	// verifiedAccessNonHTTPEndpointHourly's doc comments for the real AWS
	// rates. Encoded as two distinct resourceHourly catalog keys (like
	// alb/nlb/gwlb above) rather than a dedicated field, since it's the
	// only thing that changes price.
	case "aws_verifiedaccess_endpoint":
		resourceType := "verifiedaccess_endpoint"
		if strings.EqualFold(getString(res.Values, "endpoint_type"), "cidr") {
			resourceType = "verifiedaccess_endpoint_non_http"
		}
		return &model.Resource{Type: resourceType, Name: name, Region: region}, nil
	// aws_vpclattice_service is a flat per-hour charge with no
	// capacity/config attribute that changes price — see
	// pkg/pricing.vpcLatticeServiceHourly's doc comment for why the
	// service_network it's associated with isn't priced separately.
	case "aws_vpclattice_service":
		return &model.Resource{Type: "vpclattice_service", Name: name, Region: region}, nil
	// aws_prometheus_scraper is a flat per-hour charge with no capacity
	// attribute — see pkg/pricing.prometheusScraperHourly's doc comment
	// for why the workspace it sends metrics to (aws_prometheus_workspace)
	// isn't priced at all: no capacity attribute, and no real CloudWatch
	// metric exists for its storage component to refine with --with-usage
	// either.
	case "aws_prometheus_scraper":
		return &model.Resource{Type: "prometheus_scraper", Name: name, Region: region}, nil
	// aws_datasync_task is billed purely by GB copied (Basic mode) — no
	// capacity attribute of its own; task_mode picks Basic vs Enhanced (see
	// model.Resource.DataSyncTaskMode's doc comment for why Enhanced stays
	// unpriced). Real cost only appears with --with-usage's real
	// CloudWatch BytesTransferred data; otherwise ErrUnpriced (see
	// pkg/cost.HourlyRate's "datasync_task"/usageOnlyNoFallbackTypes
	// handling) rather than a guessed flat number.
	case "aws_datasync_task":
		return &model.Resource{
			Type:             "datasync_task",
			Name:             name,
			DataSyncTaskMode: getString(res.Values, "task_mode"),
			Region:           region,
		}, nil
	// aws_kinesis_video_stream: real ingestion+storage only, see
	// model.Resource.KinesisVideoStreamName's doc comment for why
	// consumption isn't priced. Terraform's "id" is the stream's ARN, not
	// its name — CloudWatch's StreamName dimension needs the real declared
	// "name" attribute captured here instead.
	case "aws_kinesis_video_stream":
		return &model.Resource{
			Type:                       "kinesis_video_stream",
			Name:                       name,
			KinesisVideoStreamName:     getString(res.Values, "name"),
			KinesisVideoRetentionHours: getInt(res.Values, "data_retention_in_hours"),
			Region:                     region,
		}, nil
	// aws_dsql_cluster has no capacity attribute at all (billed purely by
	// real DPU usage + storage) — see model.Resource.AuroraDSQLStorageGB's
	// doc comment. Terraform's id is the cluster's plain identifier (not
	// an ARN), which already matches CloudWatch's ResourceId dimension
	// directly, so unlike DataSync/Kinesis Video no separate name/id
	// capture is needed here.
	case "aws_dsql_cluster":
		return &model.Resource{Type: "aurora_dsql_cluster", Name: name, Region: region}, nil
	// aws_sfn_state_machine has no capacity attribute at all (billed purely
	// by real state-transition/request volume) -- "type" is real and
	// statically declared (Terraform's own real default is "STANDARD" when
	// omitted), see model.Resource.StepFunctionsType's doc comment for how
	// it picks between Standard's per-transition rate and Express's
	// per-request rate.
	case "aws_sfn_state_machine":
		return &model.Resource{
			Type:              "step_functions",
			Name:              name,
			StepFunctionsType: getString(res.Values, "type"),
			Region:            region,
		}, nil
	// aws_cloudwatch_log_group has no capacity attribute at all (billed
	// purely by real ingested/stored bytes -- retention_in_days doesn't
	// correlate with volume). "log_group_class" is real and statically
	// declared (Terraform's own real default is "STANDARD" when omitted),
	// see model.Resource.CloudWatchLogGroupClass's doc comment for how it
	// picks between the Standard and Infrequent Access rate pairs.
	// Terraform's real "id" for this resource is the log group name itself
	// (no ARN mismatch), which ResourceID already carries generically --
	// no separate name capture needed here (unlike DataSync/Kinesis Video).
	case "aws_cognito_user_pool":
		return &model.Resource{
			Type:                "cognito_user_pool",
			Name:                name,
			Region:              region,
			CognitoUserPoolTier: getString(res.Values, "user_pool_tier"),
		}, nil
	case "aws_cloudwatch_log_group":
		return &model.Resource{
			Type:                            "cloudwatch_log_group",
			Name:                            name,
			CloudWatchLogGroupClass:         getString(res.Values, "log_group_class"),
			CloudWatchLogGroupRetentionDays: getInt(res.Values, "retention_in_days"),
			Region:                          region,
		}, nil
	// aws_cloudwatch_metric_alarm bills a real, flat per-alarm-metric
	// monthly fee -- no usage input needed at all, unlike Step Functions/
	// CloudWatch Log Group above. "period" (seconds) is real and
	// statically declared; under 60 means high-resolution (a real,
	// separate, 3x-more-expensive rate) -- see
	// model.Resource.CloudWatchAlarmHighResolution's doc comment. A
	// metric-math alarm (real "metric_query" blocks instead of a flat
	// metric_name/namespace/period) leaves period at its zero value here,
	// which HighResolution's `> 0` check correctly treats as standard
	// resolution, not high -- matching this rate's real billing basis
	// (each underlying metric queried bills its own alarm-metric-month,
	// which this single-resource read can't count without walking
	// metric_query, a known scope gap, not a wrong number: it just prices
	// the one metric this read can see).
	case "aws_cloudwatch_metric_alarm":
		period := getInt(res.Values, "period")
		return &model.Resource{
			Type:                          "cloudwatch_alarm",
			Name:                          name,
			CloudWatchAlarmHighResolution: period > 0 && period < 60,
			Region:                        region,
		}, nil
	// aws_cloudwatch_composite_alarm has no period/resolution concept at
	// all (confirmed against its real schema) -- always the flat
	// per-composite-alarm rate.
	case "aws_cloudwatch_composite_alarm":
		return &model.Resource{Type: "cloudwatch_composite_alarm", Name: name, Region: region}, nil
	// aws_elasticache_cluster reuses InstanceType for "<node_type>_<engine>"
	// (same composition aws_memorydb_cluster already uses, ~line 1587 —
	// engine changes the price for the same node type) and Count for
	// num_cache_nodes. engine defaults to "redis", Terraform's own real
	// default for this resource.
	case "aws_elasticache_cluster":
		engine := strings.ToLower(getString(res.Values, "engine"))
		if engine == "" {
			engine = "redis"
		}
		return &model.Resource{
			Type:            "elasticache_cluster",
			Name:            name,
			InstanceType:    strings.ToLower(getString(res.Values, "node_type")) + "_" + engine,
			Count:           getInt(res.Values, "num_cache_nodes"),
			Region:          region,
			Engine:          engine,
			DBEngineVersion: getString(res.Values, "engine_version"),
		}, nil
	// aws_elasticache_replication_group is Redis/Valkey in replication/
	// cluster mode — far more commonly declared in real Terraform than the
	// single-node aws_elasticache_cluster above. Count reads either
	// num_cache_clusters (cluster-mode-disabled: total nodes including the
	// primary) or, when cluster-mode-enabled sharding is declared instead
	// (num_node_groups/replicas_per_node_group — real, top-level,
	// mutually exclusive with num_cache_clusters, confirmed against the
	// provider's own schema), the real total node count across every
	// shard: num_node_groups * (1 + replicas_per_node_group) -- each node
	// group is 1 primary plus its own replicas. When node_group_configuration
	// blocks are declared too (real, only valid alongside num_node_groups —
	// the per-shard form, letting each shard's replica_count differ instead
	// of a uniform replicas_per_node_group), each block's own real
	// replica_count is summed instead — more precise than the uniform
	// formula when shards genuinely have different replica counts.
	case "aws_elasticache_replication_group":
		engine := strings.ToLower(getString(res.Values, "engine"))
		if engine == "" {
			engine = "redis"
		}
		count := getInt(res.Values, "num_cache_clusters")
		if nodeGroups := getInt(res.Values, "num_node_groups"); nodeGroups > 0 {
			count = nodeGroups * (1 + getInt(res.Values, "replicas_per_node_group"))
			if configs := getBlockList(res.Values, "node_group_configuration"); len(configs) > 0 {
				count = 0
				for _, cfg := range configs {
					count += 1 + getInt(cfg, "replica_count")
				}
			}
		}
		return &model.Resource{
			Type:            "elasticache_cluster",
			Name:            name,
			InstanceType:    strings.ToLower(getString(res.Values, "node_type")) + "_" + engine,
			Count:           count,
			Region:          region,
			Engine:          engine,
			DBEngineVersion: getString(res.Values, "engine_version"),
		}, nil
	// aws_elasticache_serverless_cache reuses InstanceType for engine
	// ("redis"/"memcached"/"valkey" — each has a genuinely distinct
	// ECPU-hour and GB-hour rate, see pkg/pricing/service_misc.go's
	// elastiCacheServerlessRates), MinCapacity for
	// cache_usage_limits.ecpu_per_second.minimum, and SizeGB for
	// cache_usage_limits.data_storage.minimum. Unlike every other
	// Serverless resource this tool prices, a cache with no declared
	// minimum is NOT primed with an invented floor here at parse time —
	// AWS's real ECPU metering floor is genuinely $0 (see
	// pkg/cost/prices.go's "elasticache_serverless" case), and its real
	// storage floor (1GB, 0.1GB for Valkey) depends on engine, which only
	// the pricing layer, not the parser, should decide.
	case "aws_elasticache_serverless_cache":
		limits := getNestedBlock(res.Values, "cache_usage_limits")
		return &model.Resource{
			Type:         "elasticache_serverless",
			Name:         name,
			InstanceType: getString(res.Values, "engine"),
			MinCapacity:  getFloat(getNestedBlock(limits, "ecpu_per_second"), "minimum"),
			SizeGB:       getInt(getNestedBlock(limits, "data_storage"), "minimum"),
			Region:       region,
		}, nil
	// aws_msk_cluster (Kafka), aws_opensearch_domain/aws_elasticsearch_domain,
	// aws_docdb_cluster(_instance) (DocumentDB), aws_neptune_cluster(_instance),
	// and aws_globalaccelerator_accelerator were entirely unsupported before
	// this pass — silently dropped by the generic "aws_"-prefix fallback
	// only when the stripped name happened to already match a catalog key
	// (it didn't, for any of these), otherwise priced at $0 via the same
	// "unknown resourceHourly key" gap as aws_cloudwatch_metric_alarm and
	// aws_rds_cluster_instance were. docdb_cluster/neptune_cluster
	// (the cluster resource itself) are left with no fetcher and price at
	// $0 deliberately — AWS bills DocumentDB/Neptune per instance-hour, not
	// per cluster, so that's the correct number for the cluster resource,
	// not a gap.
	// aws_msk_cluster reuses InstanceType for broker_node_group_info's
	// instance_type (AWS's real per-broker-type rate, discovered from the
	// bulk file's usagetype — see pkg/pricing/service_misc.go's
	// mskBrokerInstanceHourlyPrices), Count for number_of_broker_nodes (the
	// generic trailing multiplier in pkg/cost.HourlyRate scales the
	// per-broker total by this — the case must NOT also multiply by Count
	// itself, the same lesson aws_glue_job's number_of_workers already
	// established), and SizeGB for each broker's EBS volume size. Every one
	// of these is a required Terraform attribute on a real aws_msk_cluster,
	// so there's no assumed-floor fallback here the way Aurora Serverless
	// needs one for a value Terraform can legitimately leave unset.
	case "aws_msk_cluster":
		ebsStorage := getNestedBlock(getNestedBlock(getNestedBlock(res.Values, "broker_node_group_info"), "storage_info"), "ebs_storage_info")
		provThroughput := 0
		if pt := getNestedBlock(ebsStorage, "provisioned_throughput"); pt != nil && getBool(pt, "enabled") {
			provThroughput = getInt(pt, "volume_throughput")
		}
		return &model.Resource{
			Type:                          "msk_cluster",
			Name:                          name,
			InstanceType:                  getString(getNestedBlock(res.Values, "broker_node_group_info"), "instance_type"),
			Count:                         getInt(res.Values, "number_of_broker_nodes"),
			SizeGB:                        getInt(ebsStorage, "volume_size"),
			MSKProvisionedThroughputMibps: provThroughput,
			MSKStorageMode:                strings.ToUpper(getString(res.Values, "storage_mode")),
			Region:                        region,
		}, nil
	// instance_type/engine_type mirror pkg/pricing.m2InstanceEngineHourlyPrices'
	// composed "<instance_type>_<engine_type>" key (engine genuinely changes
	// the price, same as MemoryDB/ElastiCache node types). Count
	// (high_availability_config.desired_capacity) defaults to 0 when no HA
	// block is declared, which resourceCount (pkg/cost/prices.go) already
	// treats as "1 instance" — matching a real single-instance M2
	// environment with no HighAvailabilityConfig at all.
	case "aws_m2_environment":
		return &model.Resource{
			Type:         "m2_environment",
			Name:         name,
			InstanceType: getString(res.Values, "instance_type") + "_" + getString(res.Values, "engine_type"),
			Count:        getInt(getNestedBlock(res.Values, "high_availability_config"), "desired_capacity"),
			Region:       region,
		}, nil
	case "aws_msk_serverless_cluster":
		return &model.Resource{Type: "msk_serverless_cluster", Name: name, Region: region}, nil
	// cluster_config.instance_type/instance_count (data nodes) plus
	// ebs_options.volume_size/volume_type (per-data-node EBS storage —
	// SizeGB/VolumeType reused, same fields "ebs" itself uses) — see
	// pkg/cost/prices.go's "opensearch_domain" case for how these price.
	// iops goes to its own field (OpenSearchIOPS, priced for io1 at
	// OpenSearch's own ES:PIOPS rate), never to the shared IOPS/Throughput
	// fields: HourlyRate's generic non-RDS surcharge would charge them at
	// EC2/EBS's unrelated per-unit rate. gp3 IOPS/throughput above the
	// included amount aren't priced: AWS doesn't state OpenSearch's gp3
	// baseline on any page read (2026-12-02). dedicated_master_*/warm_* become synthetic
	// "opensearch_domain_master"/"opensearch_domain_warm" Children (real,
	// separately-billed node pools with their own count, so they can't
	// just add to this resource's own Count the way msk_cluster's broker
	// count does) — same parent-plus-priced-children pattern as
	// aws_medialive_channel's video outputs.
	case "aws_opensearch_domain", "aws_elasticsearch_domain":
		clusterConfig := getNestedBlock(res.Values, "cluster_config")
		version := getString(res.Values, "engine_version")
		if res.Type == "aws_elasticsearch_domain" {
			version = legacyElasticsearchVersion(getString(res.Values, "elasticsearch_version"), hasKey(res.Values, "elasticsearch_version"))
		}
		domain := &model.Resource{
			Type:                    "opensearch_domain",
			Name:                    name,
			InstanceType:            getString(clusterConfig, "instance_type"),
			Count:                   getInt(clusterConfig, "instance_count"),
			Region:                  region,
			OpenSearchEngineVersion: version,
		}
		ebsOptions := getNestedBlock(res.Values, "ebs_options")
		if getBool(ebsOptions, "ebs_enabled") {
			domain.VolumeType = getString(ebsOptions, "volume_type")
			domain.SizeGB = getInt(ebsOptions, "volume_size")
			domain.OpenSearchIOPS = getInt(ebsOptions, "iops")
			domain.OpenSearchThroughput = getInt(ebsOptions, "throughput")
		}
		if getBool(clusterConfig, "dedicated_master_enabled") {
			domain.Children = append(domain.Children, model.Resource{
				Type:                    "opensearch_domain_master",
				Name:                    name + "-master",
				InstanceType:            getString(clusterConfig, "dedicated_master_type"),
				Count:                   getInt(clusterConfig, "dedicated_master_count"),
				Region:                  region,
				OpenSearchEngineVersion: version,
			})
		}
		if getBool(clusterConfig, "warm_enabled") {
			domain.Children = append(domain.Children, model.Resource{
				Type:                    "opensearch_domain_warm",
				Name:                    name + "-warm",
				InstanceType:            getString(clusterConfig, "warm_type"),
				Count:                   getInt(clusterConfig, "warm_count"),
				Region:                  region,
				OpenSearchEngineVersion: version,
			})
		}
		return domain, nil
	case "aws_docdb_cluster":
		return &model.Resource{
			Type:               "docdb_cluster",
			Name:               name,
			BackupDays:         getInt(res.Values, "backup_retention_period"),
			Region:             region,
			ClusterStorageType: getString(res.Values, "storage_type"),
		}, nil
	case "aws_docdb_cluster_instance":
		r := &model.Resource{
			Type:         "docdb_cluster_instance",
			Name:         name,
			InstanceType: getString(res.Values, "instance_class"),
			Region:       region,
		}
		// DocumentDB's real storage_type (standard/iopt1) lives on the
		// separate aws_docdb_cluster resource this instance belongs to —
		// same cluster_identifier cross-reference as Neptune Serverless's
		// MinCapacity below, see buildClusterStorageTypeIndex's doc comment.
		if clusterID := getString(res.Values, "cluster_identifier"); clusterID != "" {
			if storageType, ok := docdbClusterStorageTypes[clusterID]; ok {
				r.ClusterStorageType = storageType
			}
		}
		return r, nil
	case "aws_neptune_cluster":
		return &model.Resource{Type: "neptune_cluster", Name: name, Region: region, ClusterStorageType: getString(res.Values, "storage_type")}, nil
	case "aws_neptune_cluster_instance":
		r := &model.Resource{
			Type:         "neptune_cluster_instance",
			Name:         name,
			InstanceType: getString(res.Values, "instance_class"),
			Region:       region,
		}
		// Neptune Serverless's real min NCU floor lives on the separate
		// aws_neptune_cluster resource this instance belongs to — same
		// cross-reference as Aurora Serverless v2's db.serverless case
		// above, see clusterServerlessACUIndex's doc comment.
		if strings.EqualFold(r.InstanceType, "db.serverless") {
			if clusterID := getString(res.Values, "cluster_identifier"); clusterID != "" {
				if ncu, ok := clusterServerlessNCUs[clusterID]; ok {
					r.MinCapacity = ncu
				}
			}
		}
		// Neptune's real storage_type (standard/iopt1) lives on the same
		// owning aws_neptune_cluster resource — same cross-reference as the
		// MinCapacity lookup just above, see buildClusterStorageTypeIndex's
		// doc comment.
		if clusterID := getString(res.Values, "cluster_identifier"); clusterID != "" {
			if storageType, ok := neptuneClusterStorageTypes[clusterID]; ok {
				r.ClusterStorageType = storageType
			}
		}
		return r, nil
	case "aws_globalaccelerator_accelerator":
		return &model.Resource{Type: "global_accelerator", Name: name, Region: region}, nil
	// AWS creates one real, separately-billed firewall endpoint per
	// subnet_mapping block (one per AZ — "Each subnet must belong to a
	// different Availability Zone" is the real schema constraint), not one
	// per firewall — networkFirewallEndpointHourly (pkg/pricing) fetches the
	// real per-endpoint rate; Count here is what makes resourceCount
	// (pkg/cost/prices.go) multiply it by the real declared endpoint count
	// instead of assuming a single endpoint.
	case "aws_networkfirewall_firewall":
		return &model.Resource{
			Type:   "network_firewall",
			Name:   name,
			Count:  len(getBlockList(res.Values, "subnet_mapping")),
			Region: region,
		}, nil
	// aws_amplify_app's job_config.build_compute_type picks the build
	// minute rate (STANDARD_8GB $0.01, LARGE_16GB $0.025, XLARGE_72GB
	// $0.10 in us-east-1); unset is AWS's STANDARD_8GB default. Volumes
	// come from a usage file; the firewall fee from a WAF association
	// (buildAmplifyWAFIndex / amplifyWAFApps).
	case "aws_amplify_app":
		r := &model.Resource{Type: "amplify_app", Name: name, Region: region}
		if jc := getBlockList(res.Values, "job_config"); len(jc) > 0 {
			r.AmplifyBuildComputeType = getString(jc[0], "build_compute_type")
		}
		return r, nil
	case "aws_wafv2_web_acl":
		return &model.Resource{
			Type:         "waf_web_acl",
			Name:         name,
			Region:       region,
			WAFRuleCount: len(getBlockList(res.Values, "rule")),
		}, nil
	// aws_fsx_windows_file_system reads the real declared storage_capacity
	// (GiB) — a real, required-in-practice attribute (only legitimately
	// absent when restoring from a backup) — into SizeGB, priced at a real
	// fetched per-GB rate in pkg/cost's "fsx_windows_file_system" case;
	// falls back to the same fixed assumed-capacity resourceHourly figure
	// as before when unset (see fetchFallbackResourceHourly). MultiAZ
	// (reused from RDS/DMS/FSx-ONTAP/OpenZFS below) reads deployment_type —
	// a real, genuinely ~1.77x-2x pricier separate rate (see
	// fsxDeploymentTypeIsMultiAZ's doc comment), not a same-rate HA
	// convenience flag.
	case "aws_fsx_windows_file_system":
		dt, tp, iops := fsxExtrasTF(res.Values)
		return &model.Resource{Type: "fsx_windows_file_system", Name: name, SizeGB: getInt(res.Values, "storage_capacity"), MultiAZ: fsxDeploymentTypeIsMultiAZ(dt), FSxDeploymentType: dt, FSxThroughputCapacity: tp, FSxProvisionedIOPS: iops, Region: region}, nil
	// aws_lightsail_instance reuses InstanceType to carry bundle_id — a
	// Lightsail bundle (e.g. "nano_2_0") isn't a compute instance type in
	// the EC2 sense, but it plays the exact same role HourlyRate needs: the
	// single attribute that selects which flat rate applies. OS reuses the
	// same field EC2 uses for its Linux/Windows split — see
	// lightsailBlueprintOS's doc comment for why blueprint_id (not
	// bundle_id) is what actually determines Linux vs Windows pricing here.
	case "aws_lightsail_instance":
		return &model.Resource{
			Type:         "lightsail_instance",
			Name:         name,
			InstanceType: getString(res.Values, "bundle_id"),
			OS:           lightsailBlueprintOS(getString(res.Values, "blueprint_id")),
			Region:       region,
		}, nil
	// aws_lightsail_database reuses InstanceType to carry bundle_id, same
	// pattern as aws_lightsail_instance above — the "_ha" infix a bundle_id
	// like "large_ha_2_0" carries fully encodes the High Availability
	// variant, so no separate field is needed.
	case "aws_lightsail_database":
		return &model.Resource{
			Type:         "lightsail_database",
			Name:         name,
			InstanceType: getString(res.Values, "bundle_id"),
			Region:       region,
		}, nil
	// aws_workspaces_workspace reuses InstanceType to carry
	// workspace_properties.compute_type_name and WorkspacesRunningMode to
	// carry .running_mode — bundle_id itself (also required on this
	// resource) is an opaque reference this tool can't resolve without a
	// live DescribeWorkspaceBundles call, same class of gap as an AMI
	// lookup, so it's deliberately not read here.
	case "aws_workspaces_workspace":
		props := getNestedBlock(res.Values, "workspace_properties")
		return &model.Resource{
			Type:                  "workspaces_workspace",
			Name:                  name,
			InstanceType:          getString(props, "compute_type_name"),
			WorkspacesRunningMode: getString(props, "running_mode"),
			Region:                region,
		}, nil
	// aws_codebuild_fleet reuses InstanceType to carry compute_type and
	// Count to carry base_capacity — compute_configuration is only
	// meaningful for two of compute_type's three real branches (see
	// cost.PriceCatalog.HourlyRate's "codebuild_fleet" case): its
	// instance_type sub-attribute for CUSTOM_INSTANCE_TYPE,
	// vcpu/memory/machine_type for ATTRIBUTE_BASED_COMPUTE.
	case "aws_codebuild_fleet":
		computeConfig := getNestedBlock(res.Values, "compute_configuration")
		return &model.Resource{
			Type:                          "codebuild_fleet",
			Name:                          name,
			InstanceType:                  getString(res.Values, "compute_type"),
			CodeBuildFleetEnvironmentType: getString(res.Values, "environment_type"),
			CodeBuildFleetInstanceType:    getString(computeConfig, "instance_type"),
			CodeBuildFleetVCPU:            getInt(computeConfig, "vcpu"),
			CodeBuildFleetMemoryGiB:       getInt(computeConfig, "memory"),
			CodeBuildFleetMachineType:     getString(computeConfig, "machine_type"),
			Count:                         getInt(res.Values, "base_capacity"),
			Region:                        region,
		}, nil
	// aws_sagemaker_app reuses InstanceType to carry app_type and adds
	// SageMakerAppInstanceType for resource_spec.instance_type — see
	// cost.PriceCatalog.HourlyRate's "sagemaker_app" case for the 3-shape
	// branch this feeds.
	case "aws_sagemaker_app":
		return &model.Resource{
			Type:                     "sagemaker_app",
			Name:                     name,
			InstanceType:             getString(res.Values, "app_type"),
			SageMakerAppInstanceType: getString(getNestedBlock(res.Values, "resource_spec"), "instance_type"),
			Region:                   region,
		}, nil
	// aws_media_convert_queue reuses Count to carry
	// reservation_plan_settings.reserved_slots — see
	// cost.PriceCatalog.HourlyRate's "media_convert_queue" case.
	case "aws_media_convert_queue":
		return &model.Resource{
			Type:                    "media_convert_queue",
			Name:                    name,
			MediaConvertPricingPlan: getString(res.Values, "pricing_plan"),
			Count:                   getInt(getNestedBlock(res.Values, "reservation_plan_settings"), "reserved_slots"),
			Region:                  region,
		}, nil
	// aws_medialive_channel prices its own real input rate directly, and
	// builds one synthetic "medialive_channel_output" child per real
	// declared video output (see model.Resource.MediaLiveChannelClass's
	// doc comment and cost.PriceCatalog.HourlyRate's
	// "medialive_channel_output" case for why). An output is resolved by
	// joining encoder_settings.output_groups[].outputs[]'s
	// video_description_name back to the matching
	// encoder_settings.video_descriptions[] entry (there's no other way
	// to know which output uses which codec/resolution — outputs and
	// video descriptions are declared as two separate lists, linked only
	// by that name); an output whose name doesn't resolve to any declared
	// video_descriptions entry is silently skipped rather than guessed at
	// (matches the "unresolved cross-reference stays unpriced" posture
	// this tool already uses elsewhere, e.g. Bedrock Provisioned
	// Throughput's unresolved custom models).
	case "aws_medialive_channel":
		channelClass := getString(res.Values, "channel_class")
		inputSpec := getNestedBlock(res.Values, "input_specification")
		channel := &model.Resource{
			Type:                     "medialive_channel",
			Name:                     name,
			MediaLiveChannelClass:    channelClass,
			MediaLiveInputCodec:      getString(inputSpec, "codec"),
			MediaLiveInputResolution: getString(inputSpec, "input_resolution"),
			MediaLiveInputMaxBitrate: getString(inputSpec, "maximum_bitrate"),
			Region:                   region,
		}

		encoderSettings := getNestedBlock(res.Values, "encoder_settings")
		videoDescByName := map[string]map[string]interface{}{}
		for _, vd := range getBlockList(encoderSettings, "video_descriptions") {
			if vdName := getString(vd, "name"); vdName != "" {
				videoDescByName[vdName] = vd
			}
		}

		for _, og := range getBlockList(encoderSettings, "output_groups") {
			for _, out := range getBlockList(og, "outputs") {
				vd, ok := videoDescByName[getString(out, "video_description_name")]
				if !ok {
					continue
				}
				if child := medialiveOutputChildFromVideoDescription(vd, channelClass, region); child != nil {
					channel.Children = append(channel.Children, *child)
				}
			}
		}
		return channel, nil
	case "aws_directory_service_directory":
		return &model.Resource{
			Type:                    "directory_service",
			Name:                    name,
			Region:                  region,
			DirectoryServiceType:    getString(res.Values, "type"),
			DirectoryServiceSize:    getString(res.Values, "size"),
			DirectoryServiceEdition: getString(res.Values, "edition"),
		}, nil
	// aws_quicksight_user — round 25's new resource type, no CloudFormation
	// equivalent exists (see model.Resource.QuickSightUserRole's doc
	// comment). user_role is Required with no schema default, so an empty
	// value here means it genuinely wasn't captured (a raw state file/
	// partial scan), not a real declared choice.
	case "aws_quicksight_user":
		return &model.Resource{
			Type:               "quicksight_user",
			Name:               name,
			Region:             region,
			QuickSightUserRole: getString(res.Values, "user_role"),
		}, nil
	// aws_dax_cluster reuses InstanceType to carry node_type — DAX node
	// prices range too widely (t3.small to r5.24xlarge) for a flat rate,
	// same reasoning as Lightsail's bundle_id. Count is replication_factor,
	// DAX's real total node count (a required attribute — "a replication
	// factor of 1 creates a single-node cluster, without any read
	// replicas"); production DAX is always >=3, so without this the whole
	// cluster was priced as one node. Count is scaled by the generic
	// resourceCount multiplier, NOT in pkg/cost.HourlyRate's per-node
	// "dax_cluster" case — same posture as msk_cluster/memorydb_cluster.
	case "aws_dax_cluster":
		return &model.Resource{
			Type:         "dax_cluster",
			Name:         name,
			InstanceType: getString(res.Values, "node_type"),
			Count:        getInt(res.Values, "replication_factor"),
			Region:       region,
		}, nil
	// aws_mq_broker reuses InstanceType to carry the broker instance type —
	// same reasoning as aws_dax_cluster's node_type.
	case "aws_mq_broker":
		return &model.Resource{
			Type:         "mq_broker",
			Name:         name,
			InstanceType: getString(res.Values, "host_instance_type"),
			MQEngineType: getString(res.Values, "engine_type"),
			MultiAZ:      getString(res.Values, "deployment_mode") == "ACTIVE_STANDBY_MULTI_AZ" || getString(res.Values, "deployment_mode") == "CLUSTER_MULTI_AZ",
			Region:       region,
		}, nil
	case "aws_backup_vault":
		return &model.Resource{Type: "backup_vault", Name: name, Region: region}, nil
	case "aws_cloudhsm_v2_hsm":
		return &model.Resource{Type: "cloudhsm", Name: name, Region: region}, nil
	// AWS bills one real ENI/IP per declared ip_address block (a required,
	// repeatable block — typically 2+, one per AZ, up to 10), not one flat
	// unit per endpoint — route53ResolverEndpointHourly (pkg/pricing)
	// fetches the real per-IP rate; Count here is what makes resourceCount
	// (pkg/cost/prices.go) multiply it by the real declared IP count.
	case "aws_route53_resolver_endpoint":
		return &model.Resource{
			Type:   "route53_resolver_endpoint",
			Name:   name,
			Count:  len(getBlockList(res.Values, "ip_address")),
			Region: region,
		}, nil
	// aws_sagemaker_notebook_instance reuses InstanceType to carry
	// instance_type — same reasoning as aws_dax_cluster's node_type.
	// SizeGB carries volume_size (the ML storage volume in GB — priced per
	// GB-month in HourlyRate's "sagemaker_notebook" case).
	case "aws_sagemaker_notebook_instance":
		return &model.Resource{
			Type:         "sagemaker_notebook",
			Name:         name,
			InstanceType: getString(res.Values, "instance_type"),
			SizeGB:       getInt(res.Values, "volume_size"),
			Region:       region,
		}, nil
	// aws_sagemaker_endpoint (real-time inference) is the second resource
	// this parser cross-references another declared resource for (see
	// sagemakerEndpointConfigIndex's doc comment) — its own attributes
	// never carry an instance_type, only a reference by name to a separate
	// aws_sagemaker_endpoint_configuration resource that does. Falls back
	// to unpriced (nil, nil) when the referenced config isn't found in this
	// same plan/state, same as an ASG whose launch template can't be
	// resolved.
	case "aws_sagemaker_endpoint":
		// An unresolved reference (the config isn't in this same plan/
		// state) still shows up in the tree and total_resources, priced $0,
		// rather than vanishing from the report entirely: see
		// aws_autoscaling_group's identical "autoscaling_group_unresolved"
		// fix above. Type "sagemaker_endpoint" is fine unresolved though —
		// unlike "ec2", validateResource has no required-field check for
		// sagemaker_endpoint, so an empty InstanceType doesn't fail the
		// whole load the way it would have for the ASG case. Every
		// production variant is priced (first on this resource, the rest as
		// synthetic children) — see sagemakerEndpointResource's doc comment.
		return sagemakerEndpointResource(name, region, sagemakerEndpointConfigs[getString(res.Values, "endpoint_config_name")]), nil
	// aws_transfer_server's real declared protocols is a list -- AWS bills
	// per-protocol-hour, uniformly at the same rate for every protocol
	// (SFTP/FTP/FTPS/AS2, confirmed against the real AWSTransfer bulk offer
	// file), so a server with N protocols enabled (a real, common config for
	// legacy client compatibility) bills N protocol-hours, not one.
	// protocols is not Required in Terraform's real schema; AWS's own real
	// default when omitted is a single SFTP protocol (confirmed via the
	// provider docs), so Count is left at 0 (defaults to 1 via
	// resourceCount) when the list is empty/undeclared.
	case "aws_transfer_server":
		return &model.Resource{
			Type:   "transfer_server",
			Name:   name,
			Count:  len(getStringList(res.Values, "protocols")),
			Region: region,
		}, nil
	// aws_dx_connection reuses InstanceType to carry bandwidth ("1Gbps",
	// "10Gbps", ...) — same reasoning as aws_dax_cluster's node_type.
	// aws_dx_hosted_connection (created by a Direct Connect Partner, not
	// usually self-declared) isn't mapped — this catalog only fetched
	// Dedicated connection port prices.
	case "aws_dx_connection":
		return &model.Resource{
			Type:                  "direct_connect_connection",
			Name:                  name,
			InstanceType:          getString(res.Values, "bandwidth"),
			DirectConnectLocation: getString(res.Values, "location"),
			Region:                region,
		}, nil
	case "aws_ecr_repository":
		return &model.Resource{Type: "ecr_repository", Name: name, Region: region}, nil
	// aws_cloudsearch_domain reuses InstanceType to carry
	// scaling_parameters.desired_instance_type ("search.medium", ...) — the
	// pricing dispatch (pkg/cost/prices.go's "cloudsearch_domain" case) and
	// its per-instance-type catalog (pkg/pricing.cloudSearchInstanceHourlyPrices)
	// already existed with no Terraform/CloudFormation/Pulumi case reading
	// into them at all.
	case "aws_cloudsearch_domain":
		return &model.Resource{
			Type:         "cloudsearch_domain",
			Name:         name,
			InstanceType: getString(getNestedBlock(res.Values, "scaling_parameters"), "desired_instance_type"),
			Region:       region,
		}, nil
	// aws_mwaa_environment reuses InstanceType to carry environment_class
	// ("mw1.small", ...). The environment fee covers a baseline of 1
	// worker + 2 schedulers + 2 web servers; min_workers / schedulers /
	// min_webservers above those baselines bill as extra component-hours
	// (see pkg/cost.HourlyRate's "mwaa_environment" case). Unset leaves
	// them 0 → AWS defaults (1 / 2 / 2) → no extra charge.
	case "aws_mwaa_environment":
		return &model.Resource{
			Type:              "mwaa_environment",
			Name:              name,
			InstanceType:      getString(res.Values, "environment_class"),
			MWAAMinWorkers:    getInt(res.Values, "min_workers"),
			MWAASchedulers:    getInt(res.Values, "schedulers"),
			MWAAMinWebservers: getInt(res.Values, "min_webservers"),
			Region:            region,
		}, nil
	// aws_acmpca_certificate_authority: usage_mode selects between two
	// differently-priced flat monthly fees at parse time (same pattern
	// aws_lb's load_balancer_type already uses to pick alb/nlb) — General
	// Purpose is Terraform's default when usage_mode is unset, and by far
	// the more common case.
	case "aws_acmpca_certificate_authority":
		if strings.EqualFold(getString(res.Values, "usage_mode"), "SHORT_LIVED_CERTIFICATE") {
			return &model.Resource{Type: "acm_pca_short_lived_certificate", Name: name, Region: region}, nil
		}
		return &model.Resource{Type: "acm_pca_general_purpose", Name: name, Region: region}, nil
	// aws_fsx_lustre_file_system/aws_fsx_openzfs_file_system/
	// aws_fsx_ontap_file_system read the real declared storage_capacity
	// (GiB), same "real value when available, same fixed assumed-capacity
	// fallback otherwise" treatment as aws_fsx_windows_file_system above.
	// OpenZFS/ONTAP also read deployment_type into MultiAZ, same as
	// Windows above — Lustre has no Multi-AZ deployment type in the real
	// AWS API at all; its deployment_type (SCRATCH_* vs PERSISTENT_*) goes
	// on FSxDeploymentType instead, because Scratch storage bills a rate of
	// its own (see pkg/cost.lustreIsScratch). Lustre's storage_type/
	// per_unit_storage_throughput (see fsxLustreExtrasTF) select a real,
	// different per-GB storage rate — carried on VolumeType/
	// FSxThroughputCapacity (reused fields, not double-purposed with their
	// EBS/Windows-Multi-AZ meaning for any other resource type) for
	// pkg/cost.HourlyRate's "fsx_lustre_file_system" case to look up.
	case "aws_fsx_lustre_file_system":
		deploymentType, storageType, throughput := fsxLustreExtrasTF(res.Values)
		return &model.Resource{
			Type:                  "fsx_lustre_file_system",
			Name:                  name,
			SizeGB:                getInt(res.Values, "storage_capacity"),
			VolumeType:            storageType,
			FSxThroughputCapacity: throughput,
			FSxDeploymentType:     deploymentType,
			Region:                region,
		}, nil
	case "aws_fsx_openzfs_file_system":
		dt, tp, iops := fsxExtrasTF(res.Values)
		return &model.Resource{Type: "fsx_openzfs_file_system", Name: name, SizeGB: getInt(res.Values, "storage_capacity"), MultiAZ: fsxDeploymentTypeIsMultiAZ(dt), FSxDeploymentType: dt, FSxThroughputCapacity: tp, FSxProvisionedIOPS: iops, Region: region}, nil
	case "aws_fsx_ontap_file_system":
		dt, tp, iops := fsxExtrasTF(res.Values)
		return &model.Resource{Type: "fsx_ontap_file_system", Name: name, SizeGB: getInt(res.Values, "storage_capacity"), MultiAZ: fsxDeploymentTypeIsMultiAZ(dt), FSxDeploymentType: dt, FSxThroughputCapacity: tp, FSxProvisionedIOPS: iops, Region: region}, nil
	// aws_kinesisanalyticsv2_application (Amazon Managed Service for Apache
	// Flink): Count carries the real billed KPU count — processing KPUs
	// from parallelism_configuration plus the mandatory orchestration KPU
	// — so the flat catalog per-KPU-hour rate is multiplied by it via the
	// generic resourceCount path. 0 for SQL/Studio apps leaves them at the
	// single-KPU rate unchanged. See kdaFlinkKPUCount's doc comment.
	case "aws_kinesisanalyticsv2_application":
		runtimeEnv, configType, parallelism, parallelismPerKPU := kdaFlinkExtrasTF(res.Values)
		return &model.Resource{
			Type:   "kinesis_analytics_application",
			Name:   name,
			Count:  kdaFlinkKPUCount(runtimeEnv, configType, parallelism, parallelismPerKPU),
			Region: region,
		}, nil
	case "aws_apprunner_service":
		return &model.Resource{Type: "apprunner_service", Name: name, Region: region}, nil
	case "aws_ecrpublic_repository":
		return &model.Resource{Type: "ecr_public_repository", Name: name, Region: region}, nil
	// aws_ssm_parameter: tier selects between free (Standard,
	// Intelligent-Tiering under 4KB) and priced (Advanced, and large
	// Intelligent-Tiering parameters) storage — only Advanced is mapped
	// since that's the only tier with a flat per-parameter-hour SKU; Standard
	// is Terraform's default when tier is unset.
	case "aws_ssm_parameter":
		if strings.ToLower(getString(res.Values, "tier")) != "advanced" {
			return nil, nil
		}
		return &model.Resource{Type: "ssm_parameter_advanced", Name: name, Region: region}, nil
	// aws_timestreaminfluxdb_db_instance reuses InstanceType to carry
	// db_instance_type ("db.influx.medium", ...) — same reasoning as
	// aws_dax_cluster's node_type. MultiAZ reads deployment_type
	// ("WITH_MULTIAZ_STANDBY" vs the default "SINGLE_AZ") — a real,
	// separate, exactly-2x-pricier SKU (see
	// pkg/pricing.timestreamInfluxDBInstanceMultiAZHourlyPrices's doc
	// comment), not a same-rate HA convenience flag. The resource shipped
	// as "..._db_instance" (terraform-provider-aws #37963); the earlier
	// "aws_timestreaminfluxdb_instance" spelling here never matched a real
	// resource, so every Terraform-declared Timestream for InfluxDB
	// instance was silently priced at $0.
	case "aws_timestreaminfluxdb_db_instance":
		return &model.Resource{
			Type:         "timestream_influxdb_instance",
			Name:         name,
			InstanceType: getString(res.Values, "db_instance_type"),
			MultiAZ:      strings.EqualFold(getString(res.Values, "deployment_type"), "WITH_MULTIAZ_STANDBY"),
			// SizeGB/VolumeType carry allocated_storage (Required, GiB) and
			// db_storage_type (the IOPS tier — default InfluxIOIncludedT1),
			// priced per GB-month in HourlyRate's case.
			SizeGB:     getInt(res.Values, "allocated_storage"),
			VolumeType: getString(res.Values, "db_storage_type"),
			Region:     region,
		}, nil
	// aws_emr_cluster: InstanceType carries master_instance_group's
	// instance_type and EMRMasterInstanceCount its instance_count (1 or 3 —
	// a 3-node group is real multi-master HA), while EMRCoreInstanceType/
	// EMRCoreInstanceCount carry core_instance_group's (see
	// model.Resource.EMRCoreInstanceType's doc comment for what's
	// deliberately not modeled — task groups, instance fleets).
	case "aws_emr_cluster":
		master := getNestedBlock(res.Values, "master_instance_group")
		core := getNestedBlock(res.Values, "core_instance_group")
		r := &model.Resource{
			Type:                   "emr_cluster",
			Name:                   name,
			InstanceType:           getString(master, "instance_type"),
			EMRMasterInstanceCount: getInt(master, "instance_count"),
			Region:                 region,
		}
		if core != nil {
			r.EMRCoreInstanceType = getString(core, "instance_type")
			count := getInt(core, "instance_count")
			if count <= 0 {
				count = 1
			}
			r.EMRCoreInstanceCount = count
		}
		return r, nil
	// aws_emr_instance_group is EMR's real, separate mechanism for task
	// nodes (aws_emr_cluster's own master_instance_group/core_instance_group
	// blocks don't cover them — see pkg/cost.HourlyRate's
	// "emr_task_instance_group" case for why this stays an unnested
	// top-level resource rather than resolved under its owning cluster).
	case "aws_emr_instance_group":
		count := getInt(res.Values, "instance_count")
		if count <= 0 {
			count = 1
		}
		return &model.Resource{
			Type:         "emr_task_instance_group",
			Name:         name,
			InstanceType: getString(res.Values, "instance_type"),
			Count:        count,
			Region:       region,
		}, nil
	// aws_kendra_index reuses InstanceType to carry edition
	// ("developer"/"enterprise", normalized from Terraform's
	// DEVELOPER_EDITION/ENTERPRISE_EDITION) — same reasoning as
	// aws_dax_cluster's node_type. GenAI Enterprise Edition isn't mapped:
	// aws_kendra_index doesn't expose it as an edition value yet.
	case "aws_kendra_index":
		edition := "enterprise"
		if strings.ToLower(getString(res.Values, "edition")) == "developer_edition" {
			edition = "developer"
		}
		capacityUnits := getNestedBlock(res.Values, "capacity_units")
		return &model.Resource{
			Type:                       "kendra_index",
			Name:                       name,
			InstanceType:               edition,
			KendraQueryCapacityUnits:   getInt(capacityUnits, "query_capacity_units"),
			KendraStorageCapacityUnits: getInt(capacityUnits, "storage_capacity_units"),
			Region:                     region,
		}, nil
	// aws_memorydb_cluster reuses InstanceType to carry "<node_type>_<engine>"
	// (engine defaults to "redis", Terraform's own default) — see
	// pkg/cost.HourlyRate's "memorydb_cluster" case for why engine can't be
	// dropped from the key.
	case "aws_memorydb_cluster":
		engine := strings.ToLower(getString(res.Values, "engine"))
		if engine == "" {
			engine = "redis"
		}
		return &model.Resource{
			Type:         "memorydb_cluster",
			Name:         name,
			InstanceType: strings.ToLower(getString(res.Values, "node_type")) + "_" + engine,
			Count:        memoryDBNodeCount(getInt(res.Values, "num_shards"), hasKey(res.Values, "num_replicas_per_shard"), getInt(res.Values, "num_replicas_per_shard")),
			Region:       region,
		}, nil
	// aws_managedblockchain_node's instance_type lives inside a nested
	// node_configuration block, unlike every other InstanceType-bearing
	// resource above (all flat attributes) — same nested-block extraction
	// aws_emr_cluster needed (see getNestedBlock's doc comment).
	case "aws_managedblockchain_node":
		nodeConfig := getNestedBlock(res.Values, "node_configuration")
		return &model.Resource{
			Type:         "managedblockchain_node",
			Name:         name,
			InstanceType: getString(nodeConfig, "instance_type"),
			Region:       region,
		}, nil
	case "aws_gamelift_fleet":
		return &model.Resource{
			Type:         "gamelift_fleet",
			Name:         name,
			InstanceType: getString(res.Values, "ec2_instance_type"),
			Region:       region,
		}, nil
	// aws_mskconnect_connector: fixed capacity only comes from
	// capacity.provisioned_capacity (mcu_count * worker_count, reused as
	// Count — the generic per-unit multiplier every resourceHourly entry
	// already gets); a connector configured with capacity.autoscaling
	// instead has no fixed capacity this tool can know, so it's left
	// unmapped (same "documented gap" posture as aws_ssm_parameter's
	// Standard tier).
	case "aws_mskconnect_connector":
		capacity := getNestedBlock(res.Values, "capacity")
		provisioned := getNestedBlock(capacity, "provisioned_capacity")
		if provisioned == nil {
			return nil, nil
		}
		mcuCount := getInt(provisioned, "mcu_count")
		workerCount := getInt(provisioned, "worker_count")
		if mcuCount <= 0 {
			mcuCount = 1
		}
		if workerCount <= 0 {
			workerCount = 1
		}
		return &model.Resource{
			Type:   "mskconnect_connector",
			Name:   name,
			Count:  mcuCount * workerCount,
			Region: region,
		}, nil
	// aws_docdbelastic_cluster's total priced capacity is
	// shard_capacity (vCPU per shard) * shard_count, reused as Count.
	case "aws_docdbelastic_cluster":
		shardCapacity := getInt(res.Values, "shard_capacity")
		shardCount := getInt(res.Values, "shard_count")
		if shardCapacity <= 0 {
			shardCapacity = 1
		}
		if shardCount <= 0 {
			shardCount = 1
		}
		return &model.Resource{
			Type:   "docdb_elastic_cluster",
			Name:   name,
			Count:  shardCapacity * shardCount,
			Region: region,
		}, nil
	// aws_opensearchserverless_collection has no capacity attribute at all
	// (OCU limits are set separately) — priced at an assumed floor, see
	// pkg/cost.HourlyRate's "opensearchserverless_collection" case.
	case "aws_opensearchserverless_collection":
		return &model.Resource{Type: "opensearchserverless_collection", Name: name, Region: region}, nil
	// aws_osis_pipeline's min_units is a real, already-declared attribute
	// (reused as Count) — see pkg/cost.HourlyRate's "osis_pipeline" case.
	// aws_appstream_fleet reuses InstanceType/Count to carry instance_type/
	// compute_capacity.desired_instances (a nested block, same extraction
	// aws_emr_cluster needed).
	case "aws_appstream_fleet":
		computeCapacity := getNestedBlock(res.Values, "compute_capacity")
		desired := getInt(computeCapacity, "desired_instances")
		if desired <= 0 {
			desired = 1
		}
		return &model.Resource{
			Type:         "appstream_fleet",
			Name:         name,
			InstanceType: getString(res.Values, "instance_type"),
			Count:        desired,
			Region:       region,
		}, nil
	// aws_storagegateway_gateway: only the FILE_FSX_SMB gateway type has a
	// fixed hourly fee of its own — every other gateway_type (FILE_S3,
	// STORED, CACHED, VTL) genuinely has no fixed fee, so those are
	// deliberately left unmapped/free (see storageGatewayFSxSMBHourly's doc
	// comment).
	case "aws_storagegateway_gateway":
		if strings.ToUpper(getString(res.Values, "gateway_type")) != "FILE_FSX_SMB" {
			return nil, nil
		}
		return &model.Resource{Type: "storagegateway_fsx_smb", Name: name, Region: region}, nil
	// aws_ec2_host reuses InstanceType to carry instance_family — a whole
	// Dedicated Host is billed by family, not individual instance size.
	// instance_type (a specific size like "m5.2xlarge") is the mutually
	// exclusive alternative Terraform attribute; a host declared that way is
	// still billed by the exact same per-family rate (AWS's own billing
	// dimension never changes), so the family prefix — everything before
	// the first "." — is derived from it rather than left unpriced.
	case "aws_ec2_host":
		family := getString(res.Values, "instance_family")
		if family == "" {
			if instanceType := getString(res.Values, "instance_type"); instanceType != "" {
				if dot := strings.Index(instanceType, "."); dot > 0 {
					family = instanceType[:dot]
				}
			}
		}
		if family == "" {
			return nil, nil
		}
		return &model.Resource{
			Type:         "ec2_dedicated_host",
			Name:         name,
			InstanceType: family,
			Region:       region,
		}, nil
	// aws_neptunegraph_graph's provisioned_memory (NCU) is a real,
	// already-declared attribute — reused as Count, same reasoning as
	// aws_redshiftserverless_workgroup's base_capacity.
	case "aws_neptunegraph_graph":
		provisionedMemory := getInt(res.Values, "provisioned_memory")
		if provisionedMemory <= 0 {
			provisionedMemory = 16
		}
		r := &model.Resource{
			Type:   "neptune_analytics_graph",
			Name:   name,
			Count:  provisionedMemory,
			Region: region,
		}
		if hasKey(res.Values, "replica_count") {
			n := getInt(res.Values, "replica_count")
			r.NeptuneGraphReplicas = &n
		}
		return r, nil
	// aws_qbusiness_index reuses InstanceType/Count to carry type
	// ("starter"/"enterprise", normalized from Terraform's STARTER/
	// ENTERPRISE default)/capacity_configuration.units.
	case "aws_qbusiness_index":
		edition := strings.ToLower(getString(res.Values, "type"))
		if edition == "" {
			edition = "starter"
		}
		units := getInt(getNestedBlock(res.Values, "capacity_configuration"), "units")
		if units <= 0 {
			units = 1
		}
		return &model.Resource{
			Type:         "qbusiness_index",
			Name:         name,
			InstanceType: edition,
			Count:        units,
			Region:       region,
		}, nil
	// aws_ebs_snapshot reuses SnapshotSize — HourlyRate already adds
	// snapshotSizePricePerGBMonthly for any resource.SnapshotSize > 0
	// unconditionally (previously only ever set by RDS's backup handling),
	// so this needs no new pricing wiring at all. volume_size is a
	// Computed attribute Terraform only knows post-apply — present in a
	// real .tfstate file, absent (and thus 0, unpriced) in a plan for a
	// not-yet-created snapshot.
	case "aws_ec2_client_vpn_endpoint":
		// AWS bills the endpoint-hour rate per associated subnet, not per
		// endpoint (see buildClientVPNAssociationIndex). Count == 0 (no
		// resolvable associations) falls back to one endpoint-hour via
		// resourceCount, rather than $0, since the associations may live in
		// a module this scan can't see.
		return &model.Resource{
			Type:   "ec2_client_vpn_endpoint",
			Name:   name,
			Count:  clientVPNAssociations[getStringAttr(res.Values, "id")],
			Region: region,
		}, nil
	// aws_glue_job reuses InstanceType for worker_type (the same field's
	// existing role for any non-EC2 "type/class/tier" concept, e.g. RDS
	// instance_class, DAX node_type) and Count for number_of_workers — AWS
	// bills Glue jobs per-DPU-hour, and worker_type determines both how
	// many DPUs each worker consumes and whether the standard or
	// memory-optimized rate applies (see pkg/cost.HourlyRate's "glue_job"
	// case). Terraform-only for now — no CloudFormation/Pulumi case yet,
	// same posture as newer/less-common resources elsewhere in this file
	// (e.g. Managed Blockchain).
	case "aws_glue_job":
		return &model.Resource{
			Type:         "glue_job",
			Name:         name,
			InstanceType: getString(res.Values, "worker_type"),
			Count:        getInt(res.Values, "number_of_workers"),
			Region:       region,
		}, nil
	// aws_lambda_provisioned_concurrency_config reuses Count to carry
	// provisioned_concurrent_executions — see pkg/cost.HourlyRate's
	// "lambda_provisioned_concurrency_config" case for the assumed-memory
	// caveat. LambdaArchitecture, unlike memory, IS cross-referenceable: its
	// real declared function_name resolves against
	// lambdaFunctionArchitectures (see buildLambdaFunctionArchitectureIndex)
	// to the referenced aws_lambda_function's real architecture.
	case "aws_lambda_provisioned_concurrency_config":
		count := getInt(res.Values, "provisioned_concurrent_executions")
		if count <= 0 {
			count = 1
		}
		return &model.Resource{
			Type:               "lambda_provisioned_concurrency_config",
			Name:               name,
			Count:              count,
			Region:             region,
			LambdaArchitecture: lambdaFunctionArchitectures[getString(res.Values, "function_name")],
		}, nil
	case "aws_ebs_snapshot":
		return &model.Resource{
			Type:         "ebs_snapshot",
			Name:         name,
			SnapshotSize: getInt(res.Values, "volume_size"),
			Region:       region,
		}, nil
	case "aws_osis_pipeline":
		minUnits := getInt(res.Values, "min_units")
		if minUnits <= 0 {
			minUnits = 1
		}
		return &model.Resource{
			Type:   "osis_pipeline",
			Name:   name,
			Count:  minUnits,
			Region: region,
		}, nil
	// aws_dms_replication_instance reuses InstanceType to carry
	// replication_instance_class — same reasoning as aws_dax_cluster's
	// node_type.
	case "aws_dms_replication_instance":
		return &model.Resource{
			Type:         "dms_replication_instance",
			Name:         name,
			InstanceType: getString(res.Values, "replication_instance_class"),
			MultiAZ:      getBool(res.Values, "multi_az"),
			Region:       region,
		}, nil
	// aws_dms_replication_config is DMS's newer serverless replication mode
	// (as opposed to aws_dms_replication_instance's provisioned instance
	// above) — billed per-DCU-hour instead of a fixed instance-class rate.
	// compute_config.min_capacity_units/multi_az reuse MinCapacity/MultiAZ
	// the same way Aurora/Neptune Serverless v2 and
	// aws_dms_replication_instance do respectively (see MinCapacity's doc
	// comment). Previously had no case at all, so a real
	// aws_dms_replication_config resolved to "dms_replication_config" via
	// the generic type normalizer but with every cost-relevant field empty
	// — always unpriced regardless of what was really declared.
	case "aws_dms_replication_config":
		computeConfig := getNestedBlock(res.Values, "compute_config")
		return &model.Resource{
			Type:        "dms_replication_config",
			Name:        name,
			MinCapacity: getFloat(computeConfig, "min_capacity_units"),
			MultiAZ:     getBool(computeConfig, "multi_az"),
			Region:      region,
		}, nil
	// aws_synthetics_canary is priced by CloudWatch Synthetics' real flat
	// per-run rate combined with a real runs/month figure derived from the
	// canary's own declared schedule.expression -- see
	// pkg/cost.PriceCatalog.HourlyRate's "synthetics_canary" case and
	// pkg/cost.canaryRunsPerMonth's doc comment for exactly which
	// expression forms are supported. Previously had no case at all (only
	// IAM policy mappings existed for this resource), so it fell through
	// to the generic type normalizer with every cost-relevant field empty
	// -- silently $0 regardless of what schedule was really declared.
	case "aws_synthetics_canary":
		return &model.Resource{
			Type:                               "synthetics_canary",
			Name:                               name,
			SyntheticsCanaryScheduleExpression: getString(getNestedBlock(res.Values, "schedule"), "expression"),
			Region:                             region,
		}, nil
	// aws_emrserverless_application prices its own real initial_capacity
	// worker groups only -- see model.Resource.EMRServerlessWorkerVCPU's
	// doc comment for why maximum_capacity is deliberately never priced,
	// and pkg/cost.PriceCatalog.HourlyRate's "emrserverless_application"/
	// "emrserverless_application_worker_group" cases for how the synthetic
	// per-entry children below get priced. Each initial_capacity entry's
	// worker_configuration.{cpu,memory,disk} are real declared strings like
	// "2 vCPU"/"4 GB"/"20 GB" (Required for cpu/memory, Optional for disk --
	// see emrServerlessParseWorkerResourceString's doc comment). Previously
	// had no case at all (only IAM policy mappings existed), so it fell
	// through to the generic type normalizer with no worker groups at all
	// -- silently $0 regardless of what initial_capacity was really
	// declared.
	case "aws_emrserverless_application":
		architecture := getString(res.Values, "architecture")
		app := &model.Resource{
			Type:                      "emrserverless_application",
			Name:                      name,
			EMRServerlessArchitecture: architecture,
			Region:                    region,
		}
		for _, ic := range getBlockList(res.Values, "initial_capacity") {
			icConfig := getNestedBlock(ic, "initial_capacity_config")
			if icConfig == nil {
				continue
			}
			workerConfig := getNestedBlock(icConfig, "worker_configuration")
			app.Children = append(app.Children, model.Resource{
				Type:                        "emrserverless_application_worker_group",
				Name:                        getString(ic, "initial_capacity_type"),
				Count:                       getInt(icConfig, "worker_count"),
				EMRServerlessArchitecture:   architecture,
				EMRServerlessWorkerVCPU:     emrServerlessParseWorkerResourceString(getString(workerConfig, "cpu")),
				EMRServerlessWorkerMemoryGB: emrServerlessParseWorkerResourceString(getString(workerConfig, "memory")),
				EMRServerlessWorkerDiskGB:   emrServerlessParseWorkerResourceString(getString(workerConfig, "disk")),
				Region:                      region,
			})
		}
		return app, nil
	// aws_ec2_capacity_reservation reuses InstanceType/Count to carry
	// instance_type/instance_count — see pkg/cost.HourlyRate's
	// "ec2_capacity_reservation" case for why this needs no dedicated
	// fetched rate of its own. instance_platform/tenancy are real, always
	// statically-declared attributes on this resource (unlike aws_instance's
	// ami, which needs a live DescribeImages call to resolve an OS) — reused
	// via the same OS/Tenancy fields aws_instance populates above.
	case "aws_ec2_capacity_reservation":
		count := getInt(res.Values, "instance_count")
		if count <= 0 {
			count = 1
		}
		return &model.Resource{
			Type:         "ec2_capacity_reservation",
			Name:         name,
			InstanceType: getString(res.Values, "instance_type"),
			OS:           capacityReservationOS(getString(res.Values, "instance_platform")),
			Tenancy:      getString(res.Values, "tenancy"),
			Count:        count,
			Region:       region,
		}, nil
	// aws_codepipeline is priced at a flat monthly fee per active pipeline
	// — Count/InstanceType aren't relevant here.
	case "aws_codepipeline":
		return &model.Resource{Type: "codepipeline", Name: name, Region: region}, nil
	// aws_redshiftserverless_workgroup's base_capacity (RPU) is a real,
	// already-declared attribute on this same resource — unlike Aurora/
	// Neptune Serverless above, no assumed floor is needed. Terraform
	// itself has no explicit default (AWS defaults an unset workgroup to
	// 128 RPU), so that's this dispatch's fallback too.
	case "aws_redshiftserverless_workgroup":
		baseCapacity := getInt(res.Values, "base_capacity")
		if baseCapacity <= 0 {
			baseCapacity = 128
		}
		return &model.Resource{
			Type:   "redshiftserverless_workgroup",
			Name:   name,
			Count:  baseCapacity,
			Region: region,
		}, nil
	// aws_bedrock_provisioned_model_throughput's model_units is a real,
	// already-declared attribute — no assumed floor needed, same pattern as
	// aws_redshiftserverless_workgroup above. model_arn and
	// commitment_duration are both declared directly on this one resource
	// too (unlike aws_autoscaling_group/aws_sagemaker_endpoint above), so no
	// cross-reference pre-pass is needed — see bedrockModelCatalogKey's doc
	// comment for how the model/commitment pair resolves to a catalog key,
	// and for the cases (unmapped model, custom/fine-tuned/imported model
	// ARN) that render unresolved instead of guessed.
	case "aws_bedrock_provisioned_model_throughput":
		modelUnits := getInt(res.Values, "model_units")
		if modelUnits <= 0 {
			modelUnits = 1
		}
		resourceType := "bedrock_provisioned_throughput"
		key, ok := bedrockModelCatalogKey(
			getString(res.Values, "model_arn"),
			getString(res.Values, "commitment_duration"),
		)
		if !ok {
			resourceType = "bedrock_provisioned_throughput_unresolved"
		}
		return &model.Resource{
			Type:         resourceType,
			Name:         name,
			InstanceType: key,
			Count:        modelUnits,
			Region:       region,
		}, nil
	case "aws_nat_gateway":
		return &model.Resource{
			Type:   "nat_gateway",
			Name:   name,
			Region: region,
		}, nil
	case "aws_lb":
		typeName := "alb"
		switch strings.ToLower(getString(res.Values, "load_balancer_type")) {
		case "network":
			typeName = "nlb"
		case "gateway":
			typeName = "gwlb"
		}
		return &model.Resource{
			Type:   typeName,
			Name:   name,
			Region: region,
		}, nil
	case "aws_alb":
		return &model.Resource{
			Type:   "alb",
			Name:   name,
			Region: region,
		}, nil
	// origin[].origin_shield.enabled is a real, always-statically-declared
	// attribute -- true when ANY declared origin has it on (see
	// model.Resource.CloudFrontOriginShieldEnabled's doc comment; the real
	// per-request surcharge itself needs a --usage-file request-count
	// input, CloudFrontOriginShieldRequests, since no IaC attribute
	// expresses expected traffic volume ahead of time).
	case "aws_cloudfront_distribution":
		originShieldEnabled := false
		for _, origin := range getBlockList(res.Values, "origin") {
			if getBool(getNestedBlock(origin, "origin_shield"), "enabled") {
				originShieldEnabled = true
				break
			}
		}
		return &model.Resource{
			Type:                          "cloudfront_distribution",
			Name:                          name,
			Region:                        region,
			CloudFrontOriginShieldEnabled: originShieldEnabled,
		}, nil
	case "aws_vpn_connection":
		r := &model.Resource{
			Type:               "vpn_connection",
			Name:               name,
			Region:             region,
			VPNTunnelBandwidth: getString(res.Values, "tunnel_bandwidth"),
		}
		// transit_gateway_id (set instead of the default vpn_gateway_id)
		// attaches this VPN connection to a Transit Gateway, which bills its
		// own real, separate flat per-hour attachment fee on top of the VPN
		// connection's own rate above -- confirmed against the real bulk
		// offer file: attachmentType "AWS Site-to-Site VPN", operation
		// "TransitGatewayVPN", the exact same $0.05/hr + $0.02/GB rate this
		// catalog already fetches for the VPC-attachment case (see
		// pkg/pricing.transitGatewayVPCAttachmentHourly's doc comment) --
		// reused here as a Children entry rather than adding a new fetcher,
		// same "spawns an implicit AWS-billed sub-resource" pattern
		// opensearch_domain's dedicated master/warm children already use.
		if getString(res.Values, "transit_gateway_id") != "" {
			r.Children = append(r.Children, model.Resource{
				Type:   "transit_gateway",
				Name:   name + "-tgw-attachment",
				Region: region,
			})
		}
		return r, nil
	case "aws_lambda_function":
		return &model.Resource{
			Type:                     "lambda_function",
			Name:                     name,
			Region:                   region,
			LambdaMemoryMB:           getInt(res.Values, "memory_size"),
			LambdaArchitecture:       lambdaArchitectureFrom(getStringList(res.Values, "architectures")),
			LambdaEphemeralStorageMB: getInt(getNestedBlock(res.Values, "ephemeral_storage"), "size"),
			// snap_start.apply_on's only real accepted value is
			// "PublishedVersions" -- see model.Resource.LambdaSnapStartApplyOn's
			// doc comment for the real GB-second surcharge this enables.
			LambdaSnapStartApplyOn: getString(getNestedBlock(res.Values, "snap_start"), "apply_on"),
		}, nil
	// aws_ecs_service's real declared desired_count and, when its
	// task_definition can be resolved against a Fargate-compatible
	// aws_ecs_task_definition (see buildTaskDefinitionFargateIndex), that
	// task's real cpu/memory -- launch_type "EC2"/"EXTERNAL" is an explicit
	// real signal the service does NOT run on Fargate even if its task
	// definition happens to be Fargate-compatible, so the cross-reference
	// is skipped for those (never a guess in the direction of a
	// confidently wrong number).
	case "aws_ecs_service":
		r := &model.Resource{
			Type:           "ecs_service",
			Name:           name,
			Region:         region,
			ECSServiceName: ecsServiceMetricName(getString(res.Values, "name"), name),
			ECSClusterName: ecsClusterShortName(getString(res.Values, "cluster")),
		}
		if desired := getInt(res.Values, "desired_count"); desired > 0 {
			r.Count = desired
		} else if isExplicitZeroInt(res.Values, "desired_count") {
			// desired_count was explicitly declared as 0 (a deliberate
			// scale-to-zero service), not simply omitted -- same
			// DesiredZero mechanism the aws_autoscaling_group case above
			// uses, so resourceCount doesn't fall back to the default-1
			// assumption for a service that's genuinely not running.
			r.DesiredZero = true
		}
		launchType := strings.ToLower(strings.TrimSpace(getString(res.Values, "launch_type")))
		if launchType == "ec2" || launchType == "external" {
			r.ECSEC2LaunchType = true
		} else {
			providers := ecsCapacityProviders(getBlockList(res.Values, "capacity_provider_strategy"), "capacity_provider")
			r.ECSFargateSpot = ecsUsesFargateSpot(providers)
			if size, ok := resolveTaskDefinitionFargateSize(taskDefFargate, getString(res.Values, "task_definition")); ok {
				applyServiceTaskDefinitionSize(r, size, ecsServiceRunsOnFargate(launchType, providers))
			}
		}
		return r, nil
	// aws_ecs_task_definition's real cpu/memory only means Fargate pricing
	// when requires_compatibilities is unambiguously exactly ["FARGATE"] --
	// see buildTaskDefinitionFargateIndex's doc comment for why a
	// multi-compatibility (EC2+FARGATE) task definition stays at the flat
	// baseline instead.
	case "aws_ecs_task_definition":
		r := &model.Resource{
			Type:   "ecs_task_definition",
			Name:   name,
			Region: region,
		}
		compat := getStringList(res.Values, "requires_compatibilities")
		if len(compat) == 1 && strings.EqualFold(compat[0], "FARGATE") {
			if cpuUnits := getNumericString(res.Values, "cpu"); cpuUnits > 0 {
				r.PodVCPU = cpuUnits / 1024
			}
			if memoryMB := getNumericString(res.Values, "memory"); memoryMB > 0 {
				r.PodMemoryGB = memoryMB / 1024
			}
			r.SizeGB = getInt(getNestedBlock(res.Values, "ephemeral_storage"), "size_in_gib")
			runtimePlatform := getNestedBlock(res.Values, "runtime_platform")
			r.ECSCPUArchitecture = getString(runtimePlatform, "cpu_architecture")
			r.ECSOperatingSystemFamily = getString(runtimePlatform, "operating_system_family")
		} else if ecsCompatExcludesFargate(compat) {
			r.ECSEC2LaunchType = true
		}
		// Already resolved by (and priced through) some aws_ecs_service in
		// this same plan -- see referencedFargateTaskDefinitions' doc
		// comment for why pricing this standalone resource too would
		// double-count the exact same running Fargate compute. Descriptive
		// fields above (PodVCPU, architecture, ephemeral storage size) stay
		// populated for introspection; only the Type changes, which is all
		// pkg/cost.HourlyRate keys pricing off, so this resource prices as
		// (free) instead of a second Fargate compute charge.
		if referencedTaskDefs[getString(res.Values, "family")] || referencedTaskDefs[getStringAttr(res.Values, "arn")] {
			r.Type = "ecs_task_definition_referenced"
		}
		return r, nil
	// upgrade_policy.support_type/compute_config.enabled are real, always-
	// statically-declared attributes — see model.Resource.
	// EKSUpgradePolicySupportType/EKSAutoModeEnabled's doc comments for why
	// support_type is read literally (no version->EOL inference) and why
	// Auto Mode's compute is priced as an informational warning, not a $
	// figure.
	case "aws_eks_cluster":
		return &model.Resource{
			Type:                        "eks_cluster",
			Name:                        name,
			Region:                      region,
			EKSUpgradePolicySupportType: getString(getNestedBlock(res.Values, "upgrade_policy"), "support_type"),
			EKSAutoModeEnabled:          getBool(getNestedBlock(res.Values, "compute_config"), "enabled"),
		}, nil
	// aws_eks_capability's real declared "type" (ACK/KRO/ARGOCD) selects
	// which of the three distinct real flat per-capability-hour rates
	// applies -- see pkg/cost.HourlyRate's "eks_capability" case. Nested
	// under its aws_eks_cluster via cluster_name above, same mechanism as
	// aws_eks_node_group/aws_eks_fargate_profile.
	case "aws_eks_capability":
		return &model.Resource{
			Type:           "eks_capability",
			Name:           name,
			CapabilityType: getString(res.Values, "type"),
			Region:         region,
		}, nil
	// aws_eks_fargate_profile has no viable single-resource cpu/memory to
	// read: unlike aws_ecs_task_definition (which at least declares cpu/
	// memory directly on the resource, even though this parser doesn't yet
	// read them either), a Fargate profile only selects
	// which pods (by namespace/label selector) get scheduled onto Fargate;
	// the actual per-pod vCPU/memory request lives in the Kubernetes pod
	// spec, a data source no format this tool reads exposes. Priced via
	// resourceHourly["eks_fargate_profile"], reusing the exact same
	// fargateTaskHourly fetch ECS Fargate already uses (see
	// pkg/pricing/service_usage.go) rather than App Runner's different
	// compute-unit rate — EKS Fargate and ECS Fargate bill the same
	// underlying Fargate compute at the same per-vCPU/per-GB rate, and
	// share the same 0.25 vCPU/0.5 GB minimum task size.
	case "aws_eks_fargate_profile":
		return &model.Resource{
			Type:   "eks_fargate_profile",
			Name:   name,
			Region: region,
		}, nil
	// aws_eks_node_group's worker nodes are billed as plain EC2 instances
	// (the EKS control plane's own per-cluster fee is eks_cluster's,
	// already fetched separately). Round 25: contrary to this case's former
	// assumption, this resource genuinely needs the same launch_template
	// cross-reference aws_autoscaling_group does -- confirmed against the
	// real schema (launch_template's id/name/version block is byte-for-byte
	// identical in shape to ASG's): "If you don't specify an instance type
	// in a launch template or for instance_types, then t3.medium is used"
	// (AWS's own docs), meaning a node group that sets its instance type
	// only on the referenced launch template (the standard way to pick a
	// GPU type, Bottlerocket, or a custom AMI) previously priced its entire
	// worker fleet at $0 -- instance_types was simply absent, and the
	// generic "ec2" type with an empty InstanceType prices as unpriced/$0.
	case "aws_eks_node_group":
		scalingConfig := getNestedBlock(res.Values, "scaling_config")
		instanceType := getString(res.Values, "instance_types")
		// blockDevices is looked up from the referenced launch_template
		// independent of whether instanceType above already resolved from
		// the node group's own instance_types -- a real node group can
		// declare instance_types directly AND still reference a
		// launch_template purely for its block_device_mappings/other config
		// (a real, supported AWS combination: the launch template's own
		// InstanceType is simply overridden by the node group's
		// instance_types in that case), so gating the volume lookup on
		// instanceType having been unresolved would wrongly miss real
		// storage on that common combination.
		var blockDevices []blockDeviceSpec
		if lt := getNestedBlock(res.Values, "launch_template"); lt != nil {
			if id := getString(lt, "id"); id != "" {
				blockDevices = launchTemplates.blockDevicesByID[id]
				if instanceType == "" {
					instanceType = launchTemplates.byID[id]
				}
			}
			if len(blockDevices) == 0 {
				if ltName := getString(lt, "name"); ltName != "" {
					blockDevices = launchTemplates.blockDevicesByName[ltName]
					if instanceType == "" {
						instanceType = launchTemplates.byName[ltName]
					}
				}
			}
		}
		r := &model.Resource{
			Type:         "ec2",
			Name:         name,
			InstanceType: instanceType,
			// capacity_type "SPOT" (vs "ON_DEMAND"/"CAPACITY_BLOCK") — a plain
			// static enum. See model.Resource.SpotMarket.
			SpotMarket: strings.EqualFold(getString(res.Values, "capacity_type"), "SPOT"),
			Region:     region,
		}
		var ltImage string
		if lt := getNestedBlock(res.Values, "launch_template"); lt != nil {
			ltImage = launchTemplates.imageFor(getString(lt, "id"), getString(lt, "name"))
		}
		setEKSNodeGroupOS(r, getString(res.Values, "ami_type"), ltImage)
		r.AutoScaled = true
		if desired := getInt(scalingConfig, "desired_size"); desired > 0 {
			r.Count = desired
		} else if isExplicitZeroInt(scalingConfig, "desired_size") {
			// desired_size was explicitly declared as 0 (a deliberate
			// scale-to-zero node group), not simply omitted -- see the
			// identical aws_autoscaling_group case above for why this must
			// not fall back to max_size/min_size.
			r.DesiredZero = true
		} else {
			r.AutoScalingMax = getInt(scalingConfig, "max_size")
			r.AutoScalingMin = getInt(scalingConfig, "min_size")
		}
		// Round 28: same per-instance EBS volume children as
		// aws_autoscaling_group's identical fix above -- see
		// ebsChildrenFromBlockDevices' doc comment. Attached even when
		// instanceType itself stayed unresolved (unlike the ASG case, a node
		// group's own Type is always "ec2", never an "..._unresolved"
		// placeholder), since real storage cost exists on the fleet's worker
		// nodes regardless of whether this tool could resolve their
		// instance_type.
		r.Children = append(r.Children, ebsChildrenFromBlockDevices(blockDevices, name, region, r.Count, r.DesiredZero, r.AutoScalingMax, r.AutoScalingMin)...)
		return r, nil
	// aws_batch_compute_environment has no charge of its own — AWS Batch
	// delegates all billing to the underlying EC2/Fargate/Spot compute it
	// provisions (confirmed real billing architecture, no separate Batch
	// SKU exists). Only "EC2" is captured with pricing-relevant fields
	// today; see model.Resource.BatchComputeEnvironmentType's doc comment
	// for why SPOT/FARGATE/FARGATE_SPOT stay unpriced rather than guessed.
	// instance_type=["optimal"] (Batch's real shorthand for "let Batch
	// choose") is deliberately left as an empty InstanceType for the same
	// "never guess" reason.
	case "aws_batch_compute_environment":
		computeResources := getNestedBlock(res.Values, "compute_resources")
		envType := getString(computeResources, "type")
		r := &model.Resource{
			Type:                        "batch_compute_environment",
			Name:                        name,
			Region:                      region,
			BatchComputeEnvironmentType: envType,
		}
		if strings.ToUpper(strings.TrimSpace(envType)) == "EC2" {
			if it := getString(computeResources, "instance_type"); it != "optimal" {
				r.InstanceType = it
			}
			// min_vcpus is the floor AWS Batch always maintains (TF: "the
			// minimum number of EC2 vCPUs that an environment should
			// maintain"). desired_vcpus is AWS-Batch-managed — it scales up
			// on job-queue demand and back down to min_vcpus when the queue
			// drains — so it's an initial hint, not a billable floor: same
			// posture as ASG max_size (round 31) / desired_capacity:null
			// (round 32). Priced at min_vcpus (0/unset → the CE idles at
			// zero cost, like an ASG with min_size = 0). BatchDesiredVCPU is
			// still carried for the JSON export / a future --with-usage path.
			r.MinCapacity = float64(getInt(computeResources, "min_vcpus"))
			if desired := getInt(computeResources, "desired_vcpus"); desired > 0 {
				r.BatchDesiredVCPU = float64(desired)
			}
		}
		return r, nil
	// Terraform's actual resource type names don't match this catalog's
	// abbreviated pricing keys for these — the generic fallback below (which
	// just strips "aws_" and lowercases) silently produced "sqs_queue",
	// "sns_topic", "guardduty_detector", etc., none of which are a key in
	// resourceHourly/usageBasedPerUnitRates, so every one of these priced
	// as a silent, unexplained $0 despite being explicitly documented as
	// supported (README's "Supported AWS resources") — indistinguishable
	// from a resource this tool intentionally prices as free (a subnet, a
	// security group). Confirmed via a real Terraform state fixture in the
	// mega-testing pass that found this: every type below returned exactly
	// $0.00 before this mapping existed.
	// aws_sqs_queue's "id" is the queue's URL, not its name — CloudWatch's
	// QueueName dimension needs the real declared "name" captured here
	// instead (see model.Resource.SQSQueueName's doc comment). fifo_queue
	// selects a real, separate, ~46% pricier per-request rate (see
	// pkg/pricing.sqsFifoPerRequest's doc comment) — never read before this,
	// so every FIFO queue silently priced at the cheaper Standard rate.
	case "aws_sqs_queue":
		queueType := "sqs"
		if getBool(res.Values, "fifo_queue") {
			queueType = "sqs_fifo"
		}
		return &model.Resource{Type: queueType, Name: name, SQSQueueName: getString(res.Values, "name"), Region: region}, nil
	// SNSTopicName feeds --with-usage's real NumberOfMessagesPublished
	// CloudWatch metric — see model.Resource.SNSTopicName's doc comment.
	// fifo_topic selects a real, separate, cheaper per-request rate (round
	// 24: usagetype "F-Request-Tier1" has no free tier and a flat
	// $0.0000003/request vs Standard's tiered $0.0000005/request beyond its
	// free tier — confirmed against the real bulk AmazonSNS offer file) —
	// never read before this, so every FIFO topic silently priced at the
	// pricier Standard rate, same shape as aws_sqs_queue's fifo_queue above.
	case "aws_sns_topic":
		topicType := "sns"
		if getBool(res.Values, "fifo_topic") {
			topicType = "sns_fifo"
		}
		return &model.Resource{Type: topicType, Name: name, SNSTopicName: getString(res.Values, "name"), Region: region}, nil
	// aws_api_gateway_rest_api (REST) and aws_apigatewayv2_api (HTTP) price
	// identically but need different --with-usage CloudWatch handling —
	// see model.Resource.APIGatewayType/APIGatewayName's doc comment.
	case "aws_api_gateway_rest_api":
		return &model.Resource{
			Type: "api_gateway", Name: name, Region: region,
			APIGatewayType: "REST", APIGatewayName: getString(res.Values, "name"),
		}, nil
	case "aws_apigatewayv2_api":
		return &model.Resource{Type: "api_gateway", Name: name, Region: region, APIGatewayType: "HTTP"}, nil
	// GuardDutyAccountID feeds --with-usage's real AnalyzedCount
	// CloudWatch metric — see model.Resource.GuardDutyAccountID's doc
	// comment.
	case "aws_guardduty_detector":
		return &model.Resource{Type: "guardduty", Name: name, GuardDutyAccountID: getString(res.Values, "account_id"), Region: region}, nil
	// aws_guardduty_detector_feature's real declared "name"/"status" are
	// surfaced only as an informational finding (pkg/finops) -- see
	// model.Resource.GuardDutyFeatureName's doc comment for why no dollar
	// figure is attached. Nested under its aws_guardduty_detector via
	// detector_id above (associationReferenceParentSpecs).
	case "aws_guardduty_detector_feature":
		return &model.Resource{
			Type:                   "guardduty_detector_feature",
			Name:                   name,
			GuardDutyFeatureName:   getString(res.Values, "name"),
			GuardDutyFeatureStatus: getString(res.Values, "status"),
			Region:                 region,
		}, nil
	case "aws_securityhub_account":
		return &model.Resource{Type: "securityhub", Name: name, Region: region}, nil
	case "aws_config_configuration_recorder":
		return &model.Resource{Type: "config", Name: name, Region: region}, nil
	// kinesis_firehose's real source (Direct PUT/KDS/MSK) is a genuine
	// pricing fork, not just a --with-usage nicety — see
	// model.Resource.KinesisFirehoseSourceType's doc comment for why a
	// KDS-sourced stream must price at $0, not the flat heuristic.
	case "aws_kinesis_firehose_delivery_stream":
		sourceType := ""
		if getNestedBlock(res.Values, "kinesis_source_configuration") != nil {
			sourceType = "KDS"
		} else if getNestedBlock(res.Values, "msk_source_configuration") != nil {
			sourceType = "MSK"
		}
		return &model.Resource{
			Type:                      "kinesis_firehose",
			Name:                      name,
			KinesisFirehoseSourceType: sourceType,
			KinesisFirehoseStreamName: getString(res.Values, "name"),
			Region:                    region,
		}, nil
	case "aws_secretsmanager_secret":
		return &model.Resource{Type: "secretsmanager", Name: name, Region: region}, nil
	// aws_kms_key/aws_route53_zone/aws_route53_health_check were already
	// fully wired for CloudFormation and Pulumi input (see
	// convertCFNResource/convertPulumiResource) and pkg/pricing's
	// kmsKeyMonthly/route53HostedZoneMonthly/route53HealthCheckMonthly, but
	// had no Terraform case at all — Terraform-declared KMS keys and
	// Route53 zones/health checks, the most common IaC format this tool
	// sees, were silently unpriced despite the backend fully supporting
	// them.
	case "aws_kms_key":
		return &model.Resource{Type: "kms_key", Name: name, Region: region}, nil
	case "aws_route53_zone":
		return &model.Resource{Type: "route53_zone", Name: name, Region: region}, nil
	// fms_policy is a flat, real, confirmed-identical rate across every
	// protection type (Round 7 sweep) — see fmsPolicyMonthly's doc
	// comment.
	case "aws_fms_policy":
		return &model.Resource{Type: "fms_policy", Name: name, Region: region}, nil
	// route53recoverycontrolconfig_cluster has no capacity attribute at
	// all — a flat, real, confirmed per-cluster rate (Round 7 sweep). See
	// route53RecoveryControlClusterHourly's doc comment.
	case "aws_route53recoverycontrolconfig_cluster":
		return &model.Resource{Type: "route53recoverycontrolconfig_cluster", Name: name, Region: region}, nil
	// type/measure_latency/request_interval feed
	// route53HealthCheckOptionalFeatureCount's real per-feature surcharge
	// (Round 7 sweep) — see pkg/cost/prices.go's "route53_health_check"
	// case for how that count combines with the flat base rate.
	case "aws_route53_health_check":
		return &model.Resource{
			Type:                               "route53_health_check",
			Name:                               name,
			Region:                             region,
			Route53HealthCheckOptionalFeatures: route53HealthCheckOptionalFeatureCount(getString(res.Values, "type"), getBool(res.Values, "measure_latency"), getInt(res.Values, "request_interval")),
			Route53HealthCheckEndpoint:         route53HealthCheckEndpoint(getString(res.Values, "type"), getString(res.Values, "fqdn"), getString(res.Values, "ip_address")),
		}, nil
	// options.export/certificate_authority_arn/domain_name/
	// subject_alternative_names feed acmCertificateExportDomainCounts' real
	// per-domain export surcharge — see that function's and
	// pkg/cost.HourlyRate's "acm_certificate" case's doc comments.
	case "aws_acm_certificate":
		exportEnabled := strings.EqualFold(getString(getNestedBlock(res.Values, "options"), "export"), "ENABLED")
		wildcard, standard := acmCertificateExportDomainCounts(exportEnabled, getString(res.Values, "certificate_authority_arn"), getString(res.Values, "domain_name"), getStringList(res.Values, "subject_alternative_names"))
		return &model.Resource{
			Type:                          "acm_certificate",
			Name:                          name,
			Region:                        region,
			ACMCertificateWildcardDomains: wildcard,
			ACMCertificateStandardDomains: standard,
		}, nil
	// aws_kinesis_stream was already fully wired for CloudFormation and
	// Pulumi input, but had no Terraform case at all — see
	// model.Resource.KinesisStreamShardCount/KinesisStreamMode's doc
	// comment for why ON_DEMAND and PROVISIONED are priced differently.
	case "aws_kinesis_stream":
		return &model.Resource{
			Type:                    "kinesis_stream",
			Name:                    name,
			KinesisStreamShardCount: getInt(res.Values, "shard_count"),
			KinesisStreamMode:       getString(getNestedBlock(res.Values, "stream_mode_details"), "stream_mode"),
			KinesisRetentionHours:   getInt(res.Values, "retention_period"),
			Region:                  region,
		}, nil
	// aws_kinesis_stream_consumer (Enhanced Fan-Out) carries no shard count
	// of its own -- KinesisConsumerShardCount is resolved separately, after
	// the tree is built, from its real stream_arn reference to the owning
	// aws_kinesis_stream's shard_count (see kinesisConsumerShardCounts'
	// doc comment, same config-expression cross-reference mechanism as
	// apiGatewayLambdaProxyTargets).
	case "aws_kinesis_stream_consumer":
		return &model.Resource{
			Type:   "kinesis_stream_consumer",
			Name:   name,
			Region: region,
		}, nil
	// aws_workmail_user: resource existence itself is the priced unit — no
	// CloudFormation equivalent exists (confirmed: no AWS::WorkMail::*
	// resource provider in AWS's own CFN registry), so this is
	// Terraform/Pulumi only.
	case "aws_workmail_user":
		return &model.Resource{Type: "workmail_user", Name: name, Region: region}, nil
	// aws_shield_subscription: same account-level-enablement pattern as
	// aws_guardduty_detector/aws_securityhub_account — resource existence
	// itself is the priced unit. No CloudFormation equivalent exists
	// (confirmed: AWS::Shield::Subscription isn't among the CFN registry's
	// real Shield resource types — only Protection/ProtectionGroup/
	// DRTAccess/ProactiveEngagement are).
	case "aws_shield_subscription":
		return &model.Resource{Type: "shield_subscription", Name: name, Region: region}, nil
	// aws_athena_capacity_reservation reuses Count to carry the real
	// declared target_dpus — same reuse pattern as Redshift's
	// number_of_nodes; multiplied automatically by
	// pkg/cost.PriceCatalog.HourlyRate's generic resourceCount multiplier.
	case "aws_athena_capacity_reservation":
		return &model.Resource{
			Type:   "athena_capacity_reservation",
			Name:   name,
			Count:  getInt(res.Values, "target_dpus"),
			Region: region,
		}, nil
	// aws_finspace_kx_cluster reuses InstanceType/Count to carry
	// capacity_configuration.node_type/.node_count. No CloudFormation
	// equivalent exists (confirmed: only AWS::FinSpace::Environment is in
	// AWS's own CFN resource specification, not a Kx-cluster-level type).
	case "aws_finspace_kx_cluster":
		capacity := getNestedBlock(res.Values, "capacity_configuration")
		return &model.Resource{
			Type:         "finspace_kx_cluster",
			Name:         name,
			InstanceType: getString(capacity, "node_type"),
			Count:        getInt(capacity, "node_count"),
			Region:       region,
		}, nil
	// aws_lightsail_container_service reuses InstanceType/Count to carry
	// power/scale.
	case "aws_lightsail_container_service":
		return &model.Resource{
			Type:         "lightsail_container_service",
			Name:         name,
			InstanceType: getString(res.Values, "power"),
			Count:        getInt(res.Values, "scale"),
			Region:       region,
		}, nil
	case "aws_appstream_image_builder":
		return &model.Resource{
			Type:         "appstream_image_builder",
			Name:         name,
			InstanceType: getString(res.Values, "instance_type"),
			Region:       region,
		}, nil
	// aws_api_gateway_stage reuses InstanceType to carry the real declared
	// cache_cluster_size only when cache_cluster_enabled is true — see
	// pkg/cost.PriceCatalog.HourlyRate's "api_gateway_stage_cache" case for
	// why an empty InstanceType (the common case, no cache) prices at $0
	// rather than erroring.
	case "aws_api_gateway_stage":
		cacheSize := ""
		if getBool(res.Values, "cache_cluster_enabled") {
			cacheSize = getString(res.Values, "cache_cluster_size")
		}
		return &model.Resource{
			Type:         "api_gateway_stage_cache",
			Name:         name,
			InstanceType: cacheSize,
			Region:       region,
		}, nil
	case "aws_db_proxy":
		return &model.Resource{Type: "rds_proxy", Name: name, Region: region}, nil
	// aws_redshift_cluster reuses InstanceType for node_type and Count for
	// number_of_nodes (Terraform's own real default is 1, applied
	// automatically by resourceCount's Count<=0 fallback — not an invented
	// floor added here). See pkg/cost/prices.go's "redshift" case for how
	// these replace the old flat ra3.large-only stand-in with AWS's real
	// per-node-type rate.
	case "aws_redshift_cluster":
		return &model.Resource{
			Type:         "redshift",
			Name:         name,
			InstanceType: getString(res.Values, "node_type"),
			Count:        getInt(res.Values, "number_of_nodes"),
			Region:       region,
		}, nil
	case "aws_ec2_transit_gateway_vpc_attachment":
		return &model.Resource{Type: "transit_gateway", Name: name, Region: region}, nil
	// aws_ec2_transit_gateway_connect and aws_ec2_transit_gateway_peering_attachment
	// are real, separate SKUs from the VPC attachment above (confirmed
	// against the real bulk offer file: same $0.05/hr rate, but a distinct
	// "operation" attribute — "TransitGatewayConnect"/"TransitGatewayPeering"
	// vs "TransitGatewayVPC" — not the ambiguous "attachmentType" attribute,
	// whose value for Peering is confusingly just "Transit Gateway"). Kept
	// as their own resource types rather than reusing "transit_gateway" so
	// they're priced by the generic resourceHourly lookup with no
	// pkg/cost changes needed.
	case "aws_ec2_transit_gateway_connect":
		return &model.Resource{Type: "transit_gateway_connect", Name: name, Region: region}, nil
	case "aws_ec2_transit_gateway_peering_attachment":
		return &model.Resource{Type: "transit_gateway_peering", Name: name, Region: region}, nil
	// AWS Cloud WAN attachments: aws_networkmanager_vpc_attachment/
	// aws_networkmanager_connect_attachment/aws_networkmanager_site_to_site_
	// vpn_attachment/aws_networkmanager_transit_gateway_peering. Confirmed
	// via each resource's real Terraform schema: no count/quantity argument
	// exists on any of them, so exactly one resource == exactly one
	// billable attachment/peering, same 1:1 shape as the Transit Gateway
	// attachment types above. Real, separate bulk-API SKUs confirmed for
	// each (see pkg/pricing/service_cloudwan.go's fetch functions) — kept
	// as their own resource types (not folded into "transit_gateway") so
	// cloudwan_connect_attachment/cloudwan_tgw_peering are priced by the
	// generic resourceHourly lookup with no pkg/cost changes needed, while
	// cloudwan_vpc_attachment/cloudwan_s2s_vpn_attachment additionally
	// combine with a real per-GB data rate (see model.Resource.CloudWANDataGB's
	// doc comment) — that traffic volume isn't declared anywhere in this
	// resource's own Terraform schema, so it's left for the user's own
	// YAML/JSON schema to set directly, same "own-schema-only" posture as
	// TGWDataGB/NATDataGB.
	case "aws_networkmanager_vpc_attachment":
		return &model.Resource{Type: "cloudwan_vpc_attachment", Name: name, Region: region}, nil
	case "aws_networkmanager_connect_attachment":
		return &model.Resource{Type: "cloudwan_connect_attachment", Name: name, Region: region}, nil
	case "aws_networkmanager_site_to_site_vpn_attachment":
		return &model.Resource{Type: "cloudwan_s2s_vpn_attachment", Name: name, Region: region}, nil
	case "aws_networkmanager_transit_gateway_peering":
		return &model.Resource{Type: "cloudwan_tgw_peering", Name: name, Region: region}, nil
	// aws_networkmanager_core_network's real edge count (see
	// model.Resource.CloudWANCoreNetworkEdges' doc comment for the real,
	// separate $0.50/hr-per-edge SKU this drives) never lives in a plain
	// static field: it's resolved here from whichever of Terraform's own
	// two real attributes is actually present — the "edges" computed
	// attribute AWS exports post-apply (confirmed real schema field,
	// authoritative when present), or else the pre-apply "base_policy_regions"
	// list the create_base_policy bootstrapping pattern sets (confirmed real
	// schema field: "conflicts with base_policy_document", so this is the
	// only pre-apply case with a genuinely countable, non-JSON-blob edge
	// count). Neither present (e.g. base_policy_document's opaque JSON, or
	// no base policy configured at all) leaves this at 0, which pkg/cost.
	// HourlyRate's "cloudwan_core_network" case treats as AWS's own
	// single-region default of 1 edge.
	case "aws_networkmanager_core_network":
		edges := len(getBlockList(res.Values, "edges"))
		if edges == 0 {
			edges = len(getStringList(res.Values, "base_policy_regions"))
		}
		return &model.Resource{Type: "cloudwan_core_network", Name: name, Region: region, CloudWANCoreNetworkEdges: edges}, nil
	// vpc_endpoint_type genuinely changes whether AWS charges anything at
	// all for this resource — Gateway endpoints (the Terraform default,
	// and the only type this tool priced before this case existed) have no
	// billing SKU whatsoever; Interface/GatewayLoadBalancer/Resource each
	// have their own real per-hour rate. Count carries subnet_ids' real
	// length — one ENI billed per AZ for Interface/GatewayLoadBalancer
	// endpoints. See pkg/cost/prices.go's "vpc_endpoint" remap for how
	// these combine, and pkg/pricing/service_misc.go's vpc_endpoint_*
	// fetchers for the real per-type rates.
	case "aws_vpc_endpoint":
		return &model.Resource{
			Type:            "vpc_endpoint",
			Name:            name,
			VpcEndpointType: getString(res.Values, "vpc_endpoint_type"),
			Count:           getListLen(res.Values, "subnet_ids"),
			Region:          region,
		}, nil
	default:
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(res.Type)), "aws_") {
			return nil, nil
		}
		resourceType := normalizeTerraformResourceType(res.Type)
		if resourceType == "" {
			return nil, nil
		}
		return &model.Resource{
			Type:   resourceType,
			Name:   name,
			Region: region,
		}, nil
	}
}

// medialiveOutputChildFromVideoDescription builds a synthetic
// "medialive_channel_output" model.Resource from one
// encoder_settings.video_descriptions[] block — see
// convertTerraformResource's "aws_medialive_channel" case. Only
// h264_settings (codec "avc") and h265_settings (codec "hevc") are real,
// reachable codec_settings suboptions in Terraform's schema; a video
// description using frame_capture_settings (a periodic still-image
// capture, not a continuous encoded video stream) or with no
// codec_settings block at all returns nil — there's no real CHANNEL_OUTPUT
// rate for either case to look up.
func medialiveOutputChildFromVideoDescription(vd map[string]interface{}, channelClass, region string) *model.Resource {
	codecSettings := getNestedBlock(vd, "codec_settings")
	name := getString(vd, "name")
	width := getInt(vd, "width")
	height := getInt(vd, "height")

	if h264 := getNestedBlock(codecSettings, "h264_settings"); h264 != nil {
		return &model.Resource{
			Type:                        "medialive_channel_output",
			Name:                        name,
			InstanceType:                "avc",
			MediaLiveChannelClass:       channelClass,
			MediaLiveOutputWidth:        width,
			MediaLiveOutputHeight:       height,
			MediaLiveOutputBitrateBps:   getInt(h264, "bitrate"),
			MediaLiveOutputFramerate:    medialiveFramerateFromFraction(getFloat(h264, "framerate_numerator"), getFloat(h264, "framerate_denominator")),
			MediaLiveOutputQualityLevel: getString(h264, "quality_level"),
			Region:                      region,
		}
	}
	if h265 := getNestedBlock(codecSettings, "h265_settings"); h265 != nil {
		return &model.Resource{
			Type:                      "medialive_channel_output",
			Name:                      name,
			InstanceType:              "hevc",
			MediaLiveChannelClass:     channelClass,
			MediaLiveOutputWidth:      width,
			MediaLiveOutputHeight:     height,
			MediaLiveOutputBitrateBps: getInt(h265, "bitrate"),
			MediaLiveOutputFramerate:  medialiveFramerateFromFraction(getFloat(h265, "framerate_numerator"), getFloat(h265, "framerate_denominator")),
			Region:                    region,
		}
	}
	return nil
}

// medialiveFramerateFromFraction converts MediaLive's real
// framerate_numerator/framerate_denominator pair into frames/second. A
// zero or missing denominator (framerate_denominator is Optional on
// h264_settings, unlike h265_settings where it's Required) returns 0,
// which cost.PriceCatalog.HourlyRate's "medialive_channel_output" case
// treats as "framerate not resolvable" rather than a real 0fps value.
func medialiveFramerateFromFraction(numerator, denominator float64) float64 {
	if denominator <= 0 {
		return 0
	}
	return numerator / denominator
}

// emrServerlessParseWorkerResourceString parses one of
// aws_emrserverless_application's worker_configuration.{cpu,memory,disk}
// strings (Terraform)/WorkerConfiguration.{Cpu,Memory,Disk}
// (CloudFormation)/workerConfiguration.{cpu,memory,disk} (Pulumi) -- e.g.
// "2 vCPU"/"0.25 vCPU"/"4 GB"/"20 GB". vCPU/GB are the only units every one
// of the three real schemas documents as supported (confirmed against the
// real CloudFormation registry schema's CpuSize/MemorySize/DiskSize
// definitions and the Terraform/Pulumi provider docs), so this only needs
// the leading numeric prefix, not a real unit parser. Returns 0 for an
// empty or unparseable string -- callers treat that as "not declared" (see
// model.Resource.EMRServerlessWorkerDiskGB's doc comment for why disk
// specifically has a legitimate reason to be empty). Shared across all
// three IaC parsers (this file, cloudformation.go, pulumi.go), same
// "package-level helper, no duplication" convention as
// medialiveFramerateFromFraction above.
func emrServerlessParseWorkerResourceString(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return v
}

func normalizeTerraformResourceType(terraformType string) string {
	resourceType := strings.TrimSpace(strings.ToLower(terraformType))
	resourceType = strings.TrimPrefix(resourceType, "aws_")
	return resourceType
}

func inferTerraformRegion(values map[string]interface{}) string {
	// "location" is deliberately NOT a candidate here: every real AWS
	// resource type that exposes an attribute by that name uses it for
	// something that isn't an AWS region string at all --
	// aws_dx_connection/aws_dx_hosted_connection/aws_dx_lag's `location` is
	// a Direct Connect physical colocation facility code (e.g. "EqDC2"),
	// and aws_guardduty_ipset/aws_guardduty_threatintelset's `location` is
	// an S3 object URI. Treating either as a region silently mispriced
	// Direct Connect (wrong/nonexistent region) and could hard-fail the
	// whole run when the bogus "region" isn't in the price catalog at all.
	region := strings.TrimSpace(strings.ToLower(getString(values, "region", "aws_region", "availability_zone", "availability_zone")))
	if region == "" {
		return ""
	}
	trimmed := strings.TrimRightFunc(region, func(r rune) bool {
		return r >= 'a' && r <= 'z'
	})
	if trimmed == "" {
		return region
	}
	return trimmed
}

// regionFromARN extracts the region field of a standard AWS ARN
// ("arn:partition:service:region:account-id:resource"), the real deployed
// region straight from AWS itself rather than a declared config value —
// used by the Pulumi loader (which, unlike Terraform's provider blocks, has
// no other per-resource region signal at all: a `pulumi stack export`
// never carries which explicit aws.Provider a resource used). Returns ""
// for a region-less ARN (global services like S3/IAM/CloudFront leave that
// field empty by design) or anything that isn't a well-formed ARN.
func regionFromARN(arn string) string {
	parts := strings.SplitN(arn, ":", 6)
	if len(parts) < 4 || parts[0] != "arn" {
		return ""
	}
	return strings.TrimSpace(strings.ToLower(parts[3]))
}

func inferTerraformProvider(resources []model.Resource) string {
	for _, r := range resources {
		switch r.Type {
		case "ec2", "ebs", "s3_bucket", "efs_file_system", "rds", "rds_cluster", "dynamodb_table", "elasticache_cluster", "nat_gateway", "alb", "nlb", "cloudfront_distribution", "vpn_connection", "lambda_function", "ecs_service", "ecs_task_definition", "eks_cluster":
			return "aws"
		}
		// Any AWS provider resource (aws_amplify_app, aws_cognito_user_pool,
		// ...): found with an Amplify-only file that has none of the types
		// above and was reported as "Provider: TERRAFORM".
		if strings.HasPrefix(terraformAddressType(r.Address), "aws_") {
			return "aws"
		}
	}
	return "terraform"
}

// terraformAddressType returns the resource type of a Terraform address
// ("module.app.aws_s3_bucket.site[0]" -> "aws_s3_bucket"), or "".
func terraformAddressType(address string) string {
	// Split outside [...]: a module key with a dot (module.m["a.b"]) stays
	// one segment.
	parts := splitAddressOutsideBrackets(address)
	for i := 0; i+1 < len(parts); i++ {
		switch parts[i] {
		case "module":
			i++ // skip the module name
			continue
		case "data":
			continue // skip the data source marker
		}
		return parts[i]
	}
	return ""
}

func getString(values map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if raw, ok := values[key]; ok {
			switch v := raw.(type) {
			case string:
				return v
			case []interface{}:
				if len(v) > 0 {
					if s, ok := v[0].(string); ok {
						return s
					}
				}
			case json.Number:
				return v.String()
			}
		}
	}
	return ""
}

// getNestedBlock reads a single-instance Terraform block attribute (e.g.
// aws_emr_cluster's master_instance_group) out of values. Terraform's
// state/plan JSON represents a non-repeated block as a one-element list
// containing its own attributes map — this returns that inner map, or nil
// if the block is absent (not configured at all, or the resource uses a
// different config shape, e.g. instance fleets instead of instance groups).
func getNestedBlock(values map[string]interface{}, key string) map[string]interface{} {
	raw, ok := values[key]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []interface{}:
		if len(v) > 0 {
			if m, ok := v[0].(map[string]interface{}); ok {
				return m
			}
		}
	case map[string]interface{}:
		return v
	}
	return nil
}

// getBlockList reads a repeated Terraform block attribute (e.g.
// aws_dynamodb_table's global_secondary_index, which a table may declare
// zero, one, or many of) out of values — every entry, unlike getNestedBlock
// above which only ever returns the first. Non-list/absent values (the
// block was never configured) return nil, not an error.
func getBlockList(values map[string]interface{}, key string) []map[string]interface{} {
	raw, ok := values[key]
	if !ok {
		return nil
	}
	list, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	blocks := make([]map[string]interface{}, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]interface{}); ok {
			blocks = append(blocks, m)
		}
	}
	return blocks
}

// route53HealthCheckOptionalFeatureCount counts how many of AWS's real,
// separately-billed "optional health check features" (HTTPS, string
// matching, fast request_interval, latency measurement — each its own
// real, confirmed $1/mo AWS-endpoint surcharge) a declared health check
// enables. Shared across all 3 input formats (Terraform/CloudFormation/
// Pulumi) since the underlying real AWS attributes are the same, just
// different casing/names per format.
func route53HealthCheckOptionalFeatureCount(checkType string, measureLatency bool, requestInterval int) int {
	checkType = strings.ToUpper(strings.TrimSpace(checkType))
	count := 0
	if strings.Contains(checkType, "HTTPS") {
		count++
	}
	if strings.Contains(checkType, "STR_MATCH") {
		count++
	}
	if requestInterval == 10 {
		count++
	}
	if measureLatency {
		count++
	}
	return count
}

// route53HealthCheckEndpoint classifies a health check's endpoint for
// pricing (see model.Resource.Route53HealthCheckEndpoint): "aws" when it
// has no endpoint (CALCULATED, CLOUDWATCH_METRIC, RECOVERY_CONTROL), when
// the endpoint is empty here (computed from another resource, e.g. a load
// balancer's dns_name, unknown until apply), or when it's an AWS hostname;
// "" for a domain or IP written by hand, which can't be told apart.
func route53HealthCheckEndpoint(checkType, fqdn, ip string) string {
	switch strings.ToUpper(strings.TrimSpace(checkType)) {
	case "CALCULATED", "CLOUDWATCH_METRIC", "RECOVERY_CONTROL":
		return "aws"
	}
	fqdn = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	ip = strings.TrimSpace(ip)
	if fqdn == "" && ip == "" {
		return "aws"
	}
	for _, suffix := range awsHostnameSuffixes {
		if strings.HasSuffix(fqdn, suffix) {
			return "aws"
		}
	}
	return ""
}

// awsHostnameSuffixes are hostnames only AWS resources have (load
// balancers, API Gateway, S3 websites, CloudFront, Global Accelerator,
// Elastic Beanstalk, Lambda function URLs, App Runner, Amplify).
var awsHostnameSuffixes = []string{
	".amazonaws.com", ".amazonaws.com.cn", ".cloudfront.net", ".awsglobalaccelerator.com",
	".elasticbeanstalk.com", ".on.aws", ".awsapprunner.com", ".amplifyapp.com",
}

// getStringList reads a top-level list-of-strings attribute (e.g.
// aws_acm_certificate's subject_alternative_names) out of values, keeping
// every element — unlike getString, which only ever returns the first.
func getStringList(values map[string]interface{}, key string) []string {
	raw, ok := values[key]
	if !ok {
		return nil
	}
	list, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// lambdaArchitectureFrom normalizes an aws_lambda_function's real declared
// "architectures" list (Terraform)/"Architectures" (CloudFormation)/
// "architectures" (Pulumi) — AWS only ever allows one element in practice
// (multi-architecture is not actually supported, despite the schema being a
// list) — to model.Resource.LambdaArchitecture's "x86_64"/"arm64" values.
// Empty input returns "", which callers (cost.PriceCatalog.UsageBasedMonthly)
// treat the same as "x86_64", matching every IaC tool's real default.
func lambdaArchitectureFrom(architectures []string) string {
	for _, a := range architectures {
		if strings.EqualFold(strings.TrimSpace(a), "arm64") {
			return "arm64"
		}
	}
	return ""
}

// acmCertificateExportDomainCounts computes an "acm_certificate" resource's
// real count of wildcard vs. standard FQDNs AWS will bill the export
// surcharge for — shared across all 3 input formats (Terraform/
// CloudFormation/Pulumi) since the underlying real AWS billing rule is the
// same, just different attribute names/casing per format. Both are zero
// unless export is explicitly enabled (AWS's real default is DISABLED,
// free) and the certificate isn't Private-CA-issued (a non-empty
// certificateAuthorityArn means it's billed under Private CA's entirely
// separate SKUs instead — the real "Certificate Exported"/Exportable
// "Certificate Issued" SKUs are only ever tagged certificateType "Amazon
// Public"). domainName and sans are deduplicated together since AWS bills
// per distinct domain name in the certificate, not per attribute they came
// from.
func acmCertificateExportDomainCounts(exportEnabled bool, certificateAuthorityArn, domainName string, sans []string) (wildcard, standard int) {
	if !exportEnabled || strings.TrimSpace(certificateAuthorityArn) != "" {
		return 0, 0
	}
	domains := make([]string, 0, 1+len(sans))
	if domainName != "" {
		domains = append(domains, domainName)
	}
	domains = append(domains, sans...)
	seen := make(map[string]bool, len(domains))
	for _, d := range domains {
		d = strings.TrimSpace(d)
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		if strings.HasPrefix(d, "*.") {
			wildcard++
		} else {
			standard++
		}
	}
	return wildcard, standard
}

// getListLen returns the length of a top-level list-of-scalars attribute
// (e.g. subnet_ids) — unlike getBlockList, this doesn't require each
// element to be a nested block/map, just present in the list at all.
func getListLen(values map[string]interface{}, key string) int {
	raw, ok := values[key]
	if !ok {
		return 0
	}
	list, ok := raw.([]interface{})
	if !ok {
		return 0
	}
	return len(list)
}

// dynamoGSICapacity sums a provisioned-mode aws_dynamodb_table's
// global_secondary_index blocks' own read_capacity/write_capacity — see
// model.Resource.DynamoGSIRCU/DynamoGSIWCU's doc comment for why this is
// summed rather than kept per-index. On-demand GSIs carry no
// read_capacity/write_capacity attributes at all, so this is naturally 0/0
// for them (getInt on an absent key already returns 0).
func dynamoGSICapacity(values map[string]interface{}) (rcu, wcu int) {
	for _, gsi := range getBlockList(values, "global_secondary_index") {
		rcu += getInt(gsi, "read_capacity")
		wcu += getInt(gsi, "write_capacity")
	}
	return rcu, wcu
}

// hasKey reports whether key is present in values at all (regardless of its
// value, including an explicit zero/false/null) -- getInt/getBool/getString
// can't distinguish "the field was declared as its zero value" from "the
// field was never declared," which matters wherever that difference changes
// pricing (e.g. an ASG's desired_capacity=0, a deliberate scale-to-zero,
// vs. desired_capacity simply never being set).
func hasKey(values map[string]interface{}, key string) bool {
	_, ok := values[key]
	return ok
}

// isExplicitZeroInt reports whether key is present AND holds a numeric JSON
// value equal to 0 -- the precise condition a deliberate "scale to zero"
// (desired_capacity = 0, desired_count = 0, desired_size = 0, ...) produces.
// hasKey alone is too loose here: HashiCorp's plan-JSON spec says an unknown
// value "may be omitted OR set to null", so `{"desired_capacity": null}`
// (still-unknown after apply) also satisfies hasKey, and getInt turns that
// null into 0 -- misreading an unresolved count as an intentional zero and
// silently pricing the whole fleet (plus its EBS children) at $0. Requiring
// an actual JSON number that equals 0 excludes null while still catching the
// real explicit-zero case.
func isExplicitZeroInt(values map[string]interface{}, key string) bool {
	raw, ok := values[key]
	if !ok {
		return false
	}
	switch v := raw.(type) {
	case int:
		return v == 0
	case int64:
		return v == 0
	case float64:
		return v == 0
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i == 0
		}
	}
	return false
}

// ec2StateStopped reports whether an aws_instance's real instance_state
// attribute ("running"/"stopped"/"stopping"/...) means AWS is not billing
// for compute. "stopping" is included: an instance in that transient state
// is already not running a workload and settles to "stopped". Any other
// value (including "" -- state unknown pre-apply) is treated as running,
// the safe default.
func ec2StateStopped(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "stopped", "stopping":
		return true
	}
	return false
}

// memoryDBNodeCount computes an aws_memorydb_cluster's real total node count
// from num_shards * (1 + num_replicas_per_shard), applying AWS's own real
// defaults: 1 shard and 1 replica per shard when the attribute is omitted
// (so a default cluster is 2 nodes, not 1). replicasSet distinguishes an
// omitted num_replicas_per_shard (→ AWS default 1) from an explicit 0 (a
// valid no-replica config) — getInt alone can't. Shared by all three
// parsers (Terraform/CloudFormation/Pulumi); the count is applied by the
// generic resourceCount multiplier, not pkg/cost.HourlyRate's per-node
// "memorydb_cluster" case.
func memoryDBNodeCount(shards int, replicasSet bool, replicas int) int {
	if shards <= 0 {
		shards = 1
	}
	if !replicasSet {
		replicas = 1
	}
	if replicas < 0 {
		replicas = 0
	}
	return shards * (1 + replicas)
}

// getTags extracts a resource's tags from its Terraform plan/state
// attributes. Prefers "tags_all" (the provider-merged view that includes
// default_tags set at the provider level) over the resource's own "tags",
// falling back to "tags" when "tags_all" isn't present — mirrors how
// Terraform itself recommends reading tags for policy purposes.
func getTags(values map[string]interface{}) map[string]string {
	raw, ok := values["tags_all"]
	if !ok {
		raw, ok = values["tags"]
	}
	if !ok {
		return nil
	}
	m, ok := raw.(map[string]interface{})
	if !ok || len(m) == 0 {
		return nil
	}
	tags := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			tags[k] = s
		}
	}
	if len(tags) == 0 {
		return nil
	}
	return tags
}

// getStringAttr reads a plain string attribute (e.g. "id", "arn") out of a
// Terraform resource's raw Values map, mirroring getTags' presence/type-
// assertion pattern above but for a scalar instead of a nested map. Returns
// "" when the key is absent (a brand-new resource in a plan, whose
// planned_values leaves computed attributes like "id" unknown) or isn't a
// string.
func getStringAttr(values map[string]interface{}, key string) string {
	raw, ok := values[key]
	if !ok {
		return ""
	}
	s, ok := raw.(string)
	if !ok {
		return ""
	}
	return s
}

// fsxDeploymentTypeIsMultiAZ reports whether a real declared FSx
// deployment_type/DeploymentType/deploymentType (Windows: "MULTI_AZ_1";
// OpenZFS: "MULTI_AZ_1"; ONTAP: "MULTI_AZ_1"/"MULTI_AZ_2") selects the
// Multi-AZ SKU rather than one of the several real Single-AZ variants
// (Windows/OpenZFS: "SINGLE_AZ_1"/"SINGLE_AZ_2"; OpenZFS also
// "SINGLE_AZ_HA_1"/"SINGLE_AZ_HA_2"; ONTAP: "SINGLE_AZ_1"/"SINGLE_AZ_2") —
// confirmed against the real bulk offer file that every "MULTI_AZ_*" prefix
// maps to the same separately-priced Multi-AZ storage SKU regardless of
// generation suffix. Shared by Terraform/CloudFormation/Pulumi.
func fsxDeploymentTypeIsMultiAZ(deploymentType string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(deploymentType)), "MULTI_AZ")
}

// fsxTotalThroughput resolves an FSx file system's real total provisioned
// throughput (MBps): throughput_capacity directly when set, otherwise (an
// ONTAP scale-out / Gen-2 file system) throughput_capacity_per_ha_pair x
// ha_pairs — the two are mutually exclusive in the real schema, and the
// per-HA-pair form was never read before, so those file systems silently
// priced their entire throughput SKU at $0.
func fsxTotalThroughput(throughputCapacity, perHAPair, haPairs int) int {
	if throughputCapacity > 0 {
		return throughputCapacity
	}
	if perHAPair > 0 {
		if haPairs < 1 {
			haPairs = 1
		}
		return perHAPair * haPairs
	}
	return 0
}

// fsxExtrasTF pulls the throughput/deployment-type/provisioned-IOPS trio a
// Terraform aws_fsx_*_file_system carries beyond storage_capacity. Reading
// throughput_capacity_per_ha_pair / ha_pairs / disk_iops_configuration is
// harmless for the file-system types that don't have them (always 0/absent).
func fsxExtrasTF(vals map[string]interface{}) (deploymentType string, totalThroughput, provisionedIOPS int) {
	deploymentType = strings.ToUpper(strings.TrimSpace(getString(vals, "deployment_type")))
	totalThroughput = fsxTotalThroughput(
		getInt(vals, "throughput_capacity"),
		getInt(vals, "throughput_capacity_per_ha_pair"),
		getInt(vals, "ha_pairs"),
	)
	if blk := getNestedBlock(vals, "disk_iops_configuration"); blk != nil &&
		strings.EqualFold(getString(blk, "mode"), "USER_PROVISIONED") {
		provisionedIOPS = getInt(blk, "iops")
	}
	return
}

// fsxLustreExtrasTF pulls the deployment-type/storage-tier trio Terraform's
// aws_fsx_lustre_file_system carries beyond storage_capacity that select a
// real, different per-GB storage rate (see
// pkg/pricing.fsxLustreStorageTierPerGBMonthly's doc comment for why this
// is a tier-selection, not the throughput_capacity/deployment_type
// Multi-AZ-detection fsxExtrasTF above handles for Windows/OpenZFS/ONTAP —
// Lustre has no Multi-AZ deployment type at all). storageType defaults to
// "SSD" — Terraform's own real default when storage_type is unset — with
// "_read" appended when drive_cache_type is the real declared "READ" (only
// meaningful, and only ever set, for HDD; matches the real bulk offer
// file's separate ".RC20" storage SKU for an HDD file system provisioned
// with a 20% SSD read cache).
func fsxLustreExtrasTF(vals map[string]interface{}) (deploymentType, storageType string, throughput int) {
	deploymentType = strings.ToUpper(strings.TrimSpace(getString(vals, "deployment_type")))
	storageType = strings.ToLower(strings.TrimSpace(getString(vals, "storage_type")))
	if storageType == "" {
		storageType = "ssd"
	}
	if storageType == "hdd" && strings.EqualFold(getString(vals, "drive_cache_type"), "READ") {
		storageType = "hdd_read"
	}
	throughput = getInt(vals, "per_unit_storage_throughput")
	return
}

// kdaFlinkKPUCount returns how many Kinesis Processing Units an Amazon
// Managed Service for Apache Flink application (aws_kinesisanalyticsv2_
// application) actually bills, given its declared runtime_environment and
// parallelism_configuration. AWS bills a Flink app for its stream-
// processing KPUs *plus* "a single additional KPU per application, used
// for orchestration" (https://aws.amazon.com/kinesis/data-analytics/
// pricing/). Processing KPUs = ceil(parallelism / parallelism_per_kpu);
// both default to 1 when the parallelism_configuration block is absent or
// its configuration_type is DEFAULT (only CUSTOM makes the declared
// parallelism / parallelism_per_kpu values effective — see the resource's
// real schema). So the real floor for any running Flink app is 2 KPU, not
// the single KPU the flat catalog "kinesis_analytics_application" rate
// ($0.11/KPU-hr) assumes.
//
// Returns 0 — leaving the resource at the catalog's flat single-KPU rate,
// unchanged — for SQL applications (runtime_environment "SQL-1_0": no
// orchestration KPU, auto-scales from a 1-KPU floor) and for
// Studio/Zeppelin notebooks ("ZEPPELIN-FLINK-*", billed at the distinct
// interactive KPU rate this tool doesn't model separately).
func kdaFlinkKPUCount(runtimeEnv, configurationType string, parallelism, parallelismPerKPU int) int {
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(runtimeEnv)), "FLINK") {
		return 0
	}
	p, ppk := 1, 1
	if strings.EqualFold(strings.TrimSpace(configurationType), "CUSTOM") {
		if parallelism > 0 {
			p = parallelism
		}
		if parallelismPerKPU > 0 {
			ppk = parallelismPerKPU
		}
	}
	processing := (p + ppk - 1) / ppk // ceil(p / ppk)
	if processing < 1 {
		processing = 1
	}
	return processing + 1 // + the mandatory per-application orchestration KPU
}

// kdaFlinkExtrasTF pulls the four values kdaFlinkKPUCount needs out of an
// aws_kinesisanalyticsv2_application's Terraform state/plan JSON, walking
// application_configuration -> flink_application_configuration ->
// parallelism_configuration (each a single-instance block).
func kdaFlinkExtrasTF(vals map[string]interface{}) (runtimeEnv, configurationType string, parallelism, parallelismPerKPU int) {
	runtimeEnv = getString(vals, "runtime_environment")
	pc := getNestedBlock(getNestedBlock(getNestedBlock(vals, "application_configuration"), "flink_application_configuration"), "parallelism_configuration")
	if pc == nil {
		return
	}
	configurationType = getString(pc, "configuration_type")
	parallelism = getInt(pc, "parallelism")
	parallelismPerKPU = getInt(pc, "parallelism_per_kpu")
	return
}

// awsDefaultBackupRetentionDays is the automated-backup retention AWS
// applies when it isn't declared: 1 day for an RDS DB instance created by
// the API/CLI/Terraform (RDS User Guide, "Backup retention period"), an
// RDS/Aurora DB cluster (CloudFormation schema AWS::RDS::DBCluster,
// default 1) and a DocumentDB cluster (DocumentDB CreateDBCluster API,
// "Default: 1"). 0 is different: it means backups are disabled, so an
// absent attribute must not read as 0.
const awsDefaultBackupRetentionDays = 1

// backupRetentionDays reads a backup retention attribute, or AWS's default
// when it is absent (or unknown until apply).
func backupRetentionDays(values map[string]interface{}, key string) int {
	if v, ok := values[key]; !ok || v == nil {
		return awsDefaultBackupRetentionDays
	}
	return getInt(values, key)
}

func getInt(values map[string]interface{}, key string) int {
	if raw, ok := values[key]; ok {
		switch v := raw.(type) {
		case int:
			return v
		case int64:
			return int(v)
		case float64:
			return int(v)
		case json.Number:
			if i, err := v.Int64(); err == nil {
				return int(i)
			}
		}
	}
	return 0
}

// getFloat mirrors getInt but preserves a fractional value — needed for
// serverlessv2_scaling_configuration.min_capacity (Aurora/Neptune Serverless
// v2's ACU/NCU floor is declared in 0.5 increments, e.g. 0.5, 1, 1.5; getInt
// would truncate 0.5 to 0).
func getFloat(values map[string]interface{}, key string) float64 {
	if raw, ok := values[key]; ok {
		switch v := raw.(type) {
		case float64:
			return v
		case int:
			return float64(v)
		case int64:
			return float64(v)
		case json.Number:
			if f, err := v.Float64(); err == nil {
				return f
			}
		}
	}
	return 0
}

// getNumericString reads an attribute Terraform's own real provider schema
// types as a string but that always holds a plain number (e.g.
// aws_ecs_task_definition's "cpu"/"memory", declared TypeString in the AWS
// provider schema -- real Terraform config writes cpu = "256", not cpu =
// 256) -- getFloat alone doesn't handle this, since a JSON plan/state
// serializes a TypeString attribute as a JSON string, not a JSON number.
func getNumericString(values map[string]interface{}, key string) float64 {
	raw, ok := values[key]
	if !ok {
		return 0
	}
	s, ok := raw.(string)
	if !ok {
		return 0
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return f
}

// terraformDynamoMode maps aws_dynamodb_table's "billing_mode" values
// ("PROVISIONED", "PAY_PER_REQUEST", or unset which Terraform/AWS default
// to "PROVISIONED") to the "provisioned"/"on-demand" vocabulary
// pkg/cost/prices.go's DynamoMode handling expects (shared with the tool's
// own YAML/JSON schema and --what-if's -dynamo-mode flag).
func terraformDynamoMode(billingMode string) string {
	if strings.EqualFold(strings.TrimSpace(billingMode), "PAY_PER_REQUEST") {
		return "on-demand"
	}
	return "provisioned"
}

// blockDeviceSpec is a normalized, format-agnostic snapshot of one real EBS
// volume declared on a launch template's/launch configuration's own block
// device mapping (Terraform's aws_launch_template.block_device_mappings/
// aws_launch_configuration.root_block_device+ebs_block_device, CloudFormation's
// AWS::EC2::LaunchTemplate LaunchTemplateData.BlockDeviceMappings, or
// Pulumi's aws:ec2/launchTemplate:LaunchTemplate.blockDeviceMappings) —
// captured once, at cross-reference-index-build time, by each of this
// package's three parsers (round 28) so the eventual aws_autoscaling_group/
// aws_eks_node_group join (see launchTemplateIndex's doc comment) doesn't
// need a second, format-specific re-read. iops/throughput are the declared
// values; the free gp3 baseline is subtracted when pricing
// (pkg/cost/storage_baseline.go).
type blockDeviceSpec struct {
	deviceName string
	sizeGB     int
	volumeType string
	iops       int
	throughput float64
}

// ebsChildrenFromBlockDevices turns a launch template's/launch
// configuration's resolved block device specs into "ebs" Children resources
// for an aws_autoscaling_group/aws_eks_node_group-derived "ec2" fleet
// resource — round 28, the launch-template-indirection counterpart to round
// 27's aws_instance root_block_device/ebs_block_device fix. One child per
// declared volume, root and data alike: unlike aws_instance's own
// root_block_device (a distinct singular block from ebs_block_device), a
// launch template's block_device_mappings is a single flat list with no
// root-vs-additional distinction in its own schema (confirmed against the
// real terraform-provider-aws/CloudFormation registry/pulumi-aws schemas —
// same "no viable distinction" shape round 27 already established for
// CloudFormation's identical AWS::EC2::Instance.BlockDeviceMappings), and
// pricing doesn't depend on that distinction anyway (AWS bills every EBS
// volume the same per-GB/type/iops/throughput rate regardless of role) — so
// this treats aws_launch_configuration's root_block_device/ebs_block_device
// the same uniform way for consistency, rather than folding root onto the
// fleet resource itself the way aws_instance does.
//
// Each child's own Count/DesiredZero/AutoScalingMax/AutoScalingMin mirror
// the fleet resource's own already-resolved fields exactly. This is the one
// part of this fix that actually needs care: pkg/cost/calculator.go's
// sumBreakdown prices every Children entry independently of its parent (via
// its own resourceCount(child) call in pkg/cost/prices.go's HourlyRate, not
// a multiply-by-parent-Count step), so a plain, uncounted "ebs" child would
// price as if only ONE instance in the whole fleet carried that volume,
// silently undercounting an N-instance ASG/node group's real storage cost by
// a factor of N. Copying the same resolved count fields here makes
// resourceCount(child) apply the identical per-instance multiplier the
// parent's own compute cost already gets, so a 5-instance ASG with a 50GB
// gp3 launch-template volume prices 5x that volume's real monthly rate, not
// 1x.
func ebsChildrenFromBlockDevices(specs []blockDeviceSpec, namePrefix, region string, count int, desiredZero bool, autoScalingMax, autoScalingMin int) []model.Resource {
	if len(specs) == 0 {
		return nil
	}
	children := make([]model.Resource, 0, len(specs))
	for i, spec := range specs {
		childName := namePrefix + "-ebs-" + strconv.Itoa(i)
		if spec.deviceName != "" {
			childName = namePrefix + " (" + spec.deviceName + ")"
		}
		children = append(children, model.Resource{
			Type:           "ebs",
			Name:           childName,
			SizeGB:         spec.sizeGB,
			VolumeType:     spec.volumeType,
			IOPS:           spec.iops,
			Throughput:     spec.throughput,
			Region:         region,
			Count:          count,
			DesiredZero:    desiredZero,
			AutoScalingMax: autoScalingMax,
			AutoScalingMin: autoScalingMin,
		})
	}
	return children
}

// beanstalkSetting is a normalized, format-agnostic snapshot of one real
// Elastic Beanstalk configuration option — Terraform's
// aws_elastic_beanstalk_environment.setting block, CloudFormation's
// AWS::ElasticBeanstalk::Environment.OptionSettings list, and Pulumi's
// aws:elasticbeanstalk/environment:Environment.settings all carry the exact
// same three real fields (confirmed against each format's real schema): a
// namespace identifying which AWS resource the option belongs to (e.g.
// "aws:autoscaling:asg"), the option's name within that namespace (e.g.
// "MinSize"), and its string value.
type beanstalkSetting struct {
	namespace string
	name      string
	value     string
}

// beanstalkSettingValue returns one namespace/name pair's real declared
// value, or "" if that option isn't explicitly set on this environment —
// namespace/name matching is case-insensitive since none of the three input
// formats validates the casing of these plain string attributes
// client-side, even though AWS's own docs always show them in one fixed
// case.
func beanstalkSettingValue(settings []beanstalkSetting, namespace, name string) string {
	for _, s := range settings {
		if strings.EqualFold(s.namespace, namespace) && strings.EqualFold(s.name, name) {
			return s.value
		}
	}
	return ""
}

// beanstalkSettingInt parses one namespace/name pair's real declared value
// as an integer, falling back to def when the option is unset or its value
// doesn't parse — def is always a real AWS-documented default passed in by
// the caller, never a guess made here.
func beanstalkSettingInt(settings []beanstalkSetting, namespace, name string, def int) int {
	v := strings.TrimSpace(beanstalkSettingValue(settings, namespace, name))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

// beanstalkFirstInstanceType resolves an Elastic Beanstalk environment's
// real declared EC2 instance type. "aws:ec2:instances"/"InstanceTypes" (a
// comma-separated list) is the newer option and, per AWS's own docs, wins
// over the older "aws:autoscaling:launchconfiguration"/"InstanceType"
// single value when both are set ("If specified, the new option takes
// precedence over the previous one"); only its first element matters for
// pricing the same way aws_autoscaling_group's mixed_instances_policy
// override list only prices the first/primary type. Neither option has a
// fixed real default -- AWS's own command-options-general docs list both as
// "Varies by account and Region" -- so an environment that declares neither
// resolves to "" (left unpriced) rather than a guessed instance type.
func beanstalkFirstInstanceType(settings []beanstalkSetting) string {
	if list := beanstalkSettingValue(settings, "aws:ec2:instances", "InstanceTypes"); list != "" {
		if first := strings.TrimSpace(strings.Split(list, ",")[0]); first != "" {
			return first
		}
	}
	return strings.TrimSpace(beanstalkSettingValue(settings, "aws:autoscaling:launchconfiguration", "InstanceType"))
}

// elasticBeanstalkEnvironmentResource builds a synthetic "ec2"-shaped
// resource (mirroring aws_autoscaling_group's cross-reference-free fleet
// pattern above) for an Elastic Beanstalk environment — round 28. Every
// dimension is read from the environment's own real declared settings
// (identical namespace/name/value shape across all three input formats, see
// beanstalkSetting's doc comment) or a real, citable AWS-documented default;
// never a guessed number:
//
//   - InstanceType: beanstalkFirstInstanceType above. Left "" (unpriced,
//     resourceType falls back to "elastic_beanstalk_environment_unresolved"
//     the same way aws_autoscaling_group falls back to
//     "autoscaling_group_unresolved") when neither real option is declared,
//     since neither has a citable fixed default.
//   - EnvironmentType ("aws:elasticbeanstalk:environment"/"EnvironmentType",
//     values "SingleInstance"/"LoadBalanced") really does default to
//     "LoadBalanced" when unset — AWS's own command-options-general docs
//     document this default explicitly.
//   - A SingleInstance environment forces Count to exactly 1 rather than
//     reading MinSize/MaxSize at all — AWS's own docs state plainly that
//     "[a]lthough a single-instance environment does use the Amazon EC2
//     Auto Scaling service, settings for the minimum number of instances,
//     maximum number of instances, and desired capacity are all set to 1",
//     confirmed at
//     docs.aws.amazon.com/elasticbeanstalk/latest/dg/using-features-managing-env-types.html
//     — a real, cited AWS override of whatever aws:autoscaling:asg settings
//     might otherwise say, not this codebase's own assumption.
//   - A LoadBalanced environment reads real declared
//     "aws:autoscaling:asg"/MinSize and MaxSize into AutoScalingMin/Max,
//     falling back to AWS's own documented real defaults (MinSize 1,
//     MaxSize 4 — the same command-options-general docs table) when either
//     is unset — the same "real documented default, not a guess" standard
//     this codebase already applies elsewhere (e.g. RDS Custom's
//     deploymentModel default).
//   - A LoadBalanced environment's real load balancer is added as an
//     "elb"/"alb"/"nlb" Children entry (LoadBalancerType — the same
//     "aws:elasticbeanstalk:environment" namespace, defaulting to "classic"
//     per AWS's own docs) — added unconditionally whenever the environment
//     is load-balanced, independent of whether InstanceType resolved, since
//     the load balancer is a real, separately-billed resource regardless of
//     whether the EC2 fleet's own compute cost could be priced. Only the
//     flat per-hour LB charge is priced here; LCU/data-processing charges
//     depend on real traffic volume this tool has no static signal for, so
//     those stay unpriced — the same split every other usage-dependent
//     dimension in this codebase already makes (see e.g. aws_lb's own
//     ConsumedLCUs handling in pkg/cost/prices.go).
func elasticBeanstalkEnvironmentResource(settings []beanstalkSetting, name, region string) *model.Resource {
	instanceType := beanstalkFirstInstanceType(settings)
	singleInstance := strings.EqualFold(strings.TrimSpace(beanstalkSettingValue(settings, "aws:elasticbeanstalk:environment", "EnvironmentType")), "SingleInstance")

	resourceType := "ec2"
	if instanceType == "" {
		resourceType = "elastic_beanstalk_environment_unresolved"
	}
	r := &model.Resource{
		Type:         resourceType,
		Name:         name,
		InstanceType: instanceType,
		Region:       region,
	}

	if singleInstance {
		r.Count = 1
		return r
	}

	r.AutoScalingMin = beanstalkSettingInt(settings, "aws:autoscaling:asg", "MinSize", 1)
	r.AutoScalingMax = beanstalkSettingInt(settings, "aws:autoscaling:asg", "MaxSize", 4)

	lbType := "elb"
	switch strings.ToLower(strings.TrimSpace(beanstalkSettingValue(settings, "aws:elasticbeanstalk:environment", "LoadBalancerType"))) {
	case "network":
		lbType = "nlb"
	case "application":
		lbType = "alb"
	}
	// aws:ec2:vpc ELBScheme defaults to public; ELBSubnets is a comma-separated
	// list.
	scheme := strings.TrimSpace(beanstalkSettingValue(settings, "aws:ec2:vpc", "ELBScheme"))
	subnets := strings.FieldsFunc(beanstalkSettingValue(settings, "aws:ec2:vpc", "ELBSubnets"), func(c rune) bool { return c == ',' || c == ' ' })
	r.Children = append(r.Children, model.Resource{
		Type:            lbType,
		Name:            name + " (load balancer)",
		Region:          region,
		PublicIPv4Count: lbAddresses{kind: lbType, internal: strings.EqualFold(scheme, "internal"), zones: len(subnets)}.count(),
	})

	return r
}

// getBool reads a plain boolean attribute out of a Terraform resource's raw
// Values map — mirrors cfnBool/pulumiBool's equivalents for the other input
// formats. Absent (e.g. a brand-new resource in a plan whose
// planned_values doesn't include a defaulted-but-not-yet-known attribute)
// or non-bool is treated as false.
func getBool(values map[string]interface{}, key string) bool {
	if raw, ok := values[key]; ok {
		if b, ok := raw.(bool); ok {
			return b
		}
	}
	return false
}

func normalizeTerraformResourceName(res terraformResource) string {
	if res.Name != "" {
		candidate := stripTerraformIndex(res.Name)
		if !isGenericTerraformName(candidate) {
			return candidate
		}
	}

	if res.Address != "" {
		parts := splitAddressOutsideBrackets(res.Address)
		if len(parts) > 0 {
			namePart := stripTerraformIndex(parts[len(parts)-1])
			if namePart != "" && !isGenericTerraformName(namePart) {
				return namePart
			}
			if len(parts) > 1 {
				typePart := parts[len(parts)-2]
				if strings.HasPrefix(typePart, "aws_") {
					return strings.TrimPrefix(typePart, "aws_")
				}
				return typePart
			}
			return res.Address
		}
	}

	return "terraform-resource"
}

func stripTerraformIndex(name string) string {
	if idx := strings.Index(name, "["); idx >= 0 {
		return name[:idx]
	}
	return name
}

func isGenericTerraformName(name string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(name))
	if trimmed == "" {
		return true
	}
	return trimmed == "this" || strings.HasPrefix(trimmed, "this_")
}

func validate(infra model.Infrastructure) error {
	if strings.TrimSpace(infra.Name) == "" {
		return i18n.Errorf("config validation: name is required")
	}
	if strings.TrimSpace(infra.Provider) == "" {
		return i18n.Errorf("config validation: provider is required")
	}
	if len(infra.Resources) == 0 {
		return i18n.Errorf("config validation: at least one resource is required")
	}

	for _, resource := range infra.Resources {
		if err := validateResource(resource); err != nil {
			return err
		}
	}

	return nil
}

func validateResource(resource model.Resource) error {
	if strings.TrimSpace(resource.Type) == "" {
		return i18n.Errorf("config validation: resource type is required")
	}
	if strings.TrimSpace(resource.Name) == "" {
		return i18n.Errorf("config validation: resource name is required for type %q", resource.Type)
	}

	switch strings.ToLower(strings.TrimSpace(resource.Type)) {
	case "ec2":
		if strings.TrimSpace(resource.InstanceType) == "" {
			return i18n.Errorf("config validation: ec2 resource %q requires instance_type", resource.Name)
		}
	case "ebs":
		if resource.SizeGB <= 0 {
			return i18n.Errorf("config validation: ebs resource %q requires size_gb greater than 0", resource.Name)
		}
	}

	for _, child := range resource.Children {
		if err := validateResource(child); err != nil {
			return err
		}
	}

	return nil
}

// DefaultExamplePath returns the bundled AWS example config path relative to the module root.
func DefaultExamplePath() string {
	return filepath.Join("examples", "yaml", "aws-basic.yaml")
}

// cloudMapRegisteredInstances maps each aws_service_discovery_service
// instance (planned address) to the number of
// instances ECS registers into it: every aws_ecs_service whose
// service_registries.registry_arn references it contributes its task count
// (desired_count; explicit 0 = none; unset = 1, the same default the ECS
// service's own price uses). AWS bills Cloud Map per registered instance.
func cloudMapRegisteredInstances(show terraformShow) map[string]int {
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	if len(configIndex) == 0 || show.PlannedValues.RootModule == nil {
		return nil
	}
	planned := flattenTerraformResources(show.PlannedValues.RootModule)
	registries := plannedRefIndex{}
	for _, r := range planned {
		if r.Type == "aws_service_discovery_service" {
			registries.add(r.Address)
		}
	}
	// Per planned ECS service instance: its tasks go to the registry
	// instance each service_registries block names (plannedRefIndex), keyed
	// by the registry's planned address. A service switched off (count = 0)
	// has no instance and registers nothing.
	out := map[string]int{}
	for _, r := range planned {
		if r.Type != "aws_ecs_service" {
			continue
		}
		cr, ok := configIndex[stripAllIndexes(r.Address)]
		if !ok {
			continue
		}
		tasks := 0
		switch n := getInt(r.Values, "desired_count"); {
		case n > 0:
			tasks = n
		case isExplicitZeroInt(r.Values, "desired_count"):
		default:
			tasks = 1
		}
		for _, block := range cr.Expressions["service_registries"].NestedBlocks {
			ref, ok := referencedResourceAddress(block["registry_arn"], "aws_service_discovery_service")
			if !ok {
				continue
			}
			if reg, ok := registries.resolve(r.Address, ref); ok {
				out[reg] += tasks
			}
		}
	}
	return out
}

func applyCloudMapRegisteredInstances(resources []model.Resource, counts map[string]int) {
	if len(counts) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if n, ok := counts[rs[i].Address]; ok && strings.HasSuffix(rs[i].Type, "discovery_service") {
				rs[i].CloudMapRegisteredInstances = n
				rs[i].CloudMapInstancesKnown = true
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}
