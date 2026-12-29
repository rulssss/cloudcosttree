package parser

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser/awsmock"

	"gopkg.in/yaml.v3"
)

// Atmos (Cloud Posse) is a config/orchestration layer over Terraform, not a
// new IaC dialect: an atmos.yaml at the root declares where stacks and
// component modules live; stack YAML under stacks/ declares, per component,
// a `vars` block (often assembled via `import:`-based catalog/mixin
// inheritance, Atmos's own deep-merge); each named component maps to a real
// Terraform root module under components/terraform/<name>/. This file
// mirrors pkg/parser/terragrunt.go's exact shape: discover every
// (stack, component) pair, try a live resolution (shell out to the real
// `atmos` binary, reusing the existing terraform-show-JSON pipeline), and
// fall back to a static, credential-free scan (each stack's own directly
// declared vars merged over the component module's variable defaults, then
// a structural resource-block scan) when that isn't possible.

// atmosStackComponent is one (stack, component) pair to resolve — the Atmos
// analogue of terragruntUnit. RelPath ("<stack>/<component>", e.g.
// "dev/webapp") becomes model.Resource.StackPath, the same flat grouping
// label Terragrunt's RelPath already provides. StackFile is only set in
// static mode (the absolute path of the YAML file this pair's own direct
// vars were found in) so resolveAtmosStackComponentVars can re-read it
// lazily, mirroring how resolveTerragruntUnitConfig is called per unit.
type atmosStackComponent struct {
	Stack     string
	Component string
	RelPath   string
	StackFile string
	// Command is the binary Atmos plans this pair with (live path only:
	// the resolved components.terraform.command from describe stacks).
	Command string
	// AWSProviderBlocks are the nested block types the stack's resolved
	// `providers.aws` section sets (live path only, from describe stacks):
	// Atmos writes them to providers_override.tf.json at plan time, so the
	// credential-free retry must neutralize an assume_role there too.
	AWSProviderBlocks map[string]bool
}

// atmosConfig holds the two atmos.yaml settings this loader needs, with
// Atmos's own documented defaults applied when a key is omitted.
type atmosConfig struct {
	StacksBasePath              string
	ComponentsTerraformBasePath string
	// TerraformCommand is atmos.yaml's components.terraform.command (the
	// binary Atmos plans with, e.g. "tofu"); "" when not set.
	TerraformCommand string
}

// atmosIgnoredStackDirs lists directory names skipped entirely while
// discovering static stacks — Atmos's own "catalog"/"mixins" convention for
// shared, not-directly-runnable stack fragments pulled in via `import:`.
// This is a naming-convention heuristic, not something Atmos enforces
// structurally: a repo with a differently-named catalog directory would
// need this extended. It only affects the static fallback's completeness,
// never the live path (which asks the atmos binary itself which stacks
// exist).
var atmosIgnoredStackDirs = map[string]bool{
	"catalog": true,
	"mixins":  true,
}

// LooksLikeAtmosRoot reports whether dir contains an atmos.yaml or
// atmos.yml file directly — the one unambiguous signal that a directory is
// an Atmos root, checked before Terragrunt/plain-Terraform in
// LoadInfrastructure's directory branch (an Atmos root's
// components/terraform/*/ subdirectories are plain .tf module directories
// that must never be mistaken for a bare Terraform root or walked by the
// Terragrunt discoverer). Also used by the CLI's validateConfigPath to
// accept an Atmos root directory as input.
func LooksLikeAtmosRoot(dir string) bool {
	for _, name := range []string{"atmos.yaml", "atmos.yml"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

// atmosYAMLFile is the small subset of atmos.yaml's schema this loader
// reads: where stacks and component modules live. Every other atmos.yaml
// setting (providers, workflows, integrations, ...) is irrelevant to cost
// estimation and left unparsed.
type atmosYAMLFile struct {
	Components struct {
		Terraform struct {
			BasePath string `yaml:"base_path"`
			Command  string `yaml:"command"`
		} `yaml:"terraform"`
	} `yaml:"components"`
	Stacks struct {
		BasePath string `yaml:"base_path"`
	} `yaml:"stacks"`
}

// loadAtmosConfig reads rootDir's atmos.yaml/atmos.yml, applying Atmos's own
// conventional defaults ("stacks", "components/terraform") for either path
// when omitted.
func loadAtmosConfig(rootDir string) (atmosConfig, error) {
	var path string
	for _, name := range []string{"atmos.yaml", "atmos.yml"} {
		candidate := filepath.Join(rootDir, name)
		if _, err := os.Stat(candidate); err == nil {
			path = candidate
			break
		}
	}
	if path == "" {
		return atmosConfig{}, i18n.Errorf("no atmos.yaml/atmos.yml found in %s", rootDir)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return atmosConfig{}, err
	}
	var f atmosYAMLFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return atmosConfig{}, i18n.Errorf("parse %s: %w", path, err)
	}

	cfg := atmosConfig{
		StacksBasePath:              f.Stacks.BasePath,
		ComponentsTerraformBasePath: f.Components.Terraform.BasePath,
		TerraformCommand:            strings.TrimSpace(f.Components.Terraform.Command),
	}
	if cfg.StacksBasePath == "" {
		cfg.StacksBasePath = "stacks"
	}
	if cfg.ComponentsTerraformBasePath == "" {
		cfg.ComponentsTerraformBasePath = "components/terraform"
	}
	return cfg, nil
}

// loadAtmosInfrastructure is the entry point for an Atmos root directory —
// mirrors loadTerragruntInfrastructure exactly: try the live path first
// (accurate, requires the "atmos" binary plus working cloud
// credentials/backend access for any component whose vars depend on
// another component's remote state), falling back to a static,
// credential-free scan when that isn't possible.
func loadAtmosInfrastructure(rootDir string) (model.Infrastructure, error) {
	return loadAtmosInfrastructureMode(rootDir, false)
}

// loadAtmosInfrastructureMode is loadAtmosInfrastructure; offline skips the
// live plan and goes straight to the static scan (see LoadOptions.Offline).
func loadAtmosInfrastructureMode(rootDir string, offline bool) (model.Infrastructure, error) {
	cfg, err := loadAtmosConfig(rootDir)
	if err != nil {
		return model.Infrastructure{}, i18n.Errorf("could not read Atmos config in %s: %w", rootDir, err)
	}

	// A CLOUDCOSTTREE_TF_BINARY that names no executable is an error, as
	// for every other input, never a silent plan with Atmos's default.
	if _, _, err := ExplicitTFBinary(); err != nil {
		return model.Infrastructure{}, err
	}

	var (
		resources []model.Resource
		mode      string
	)

	_, atmosErr := exec.LookPath("atmos")
	if offline {
		// Static scan, by request: nothing to warn about.
	} else if atmosErr == nil {
		stacksOut, describeErr := atmosDescribeStacks(rootDir)
		if describeErr == nil {
			pairs := collectAtmosStackComponentsFromDescribe(stacksOut)
			// The binary each pair plans with only matters for the live
			// path; the static scan runs neither terraform nor tofu (and
			// reads .tofu files itself), so a pair no installed binary can
			// plan sends the whole root there, keeping one consistent mode.
			plans, binErr := planAtmosPairs(rootDir, cfg, pairs)
			if binErr != nil {
				warnf("can't plan the Atmos stacks live (%v), falling back to static mode", binErr)
			} else if len(pairs) > 0 {
				// "atmos describe stacks" is pure YAML/config resolution — it
				// succeeds even with zero cloud credentials, so its success
				// alone can't be treated as "live mode worked". The real
				// signal is whether any per-pair `atmos terraform plan`
				// actually produced resources: if every pair failed (e.g. no
				// AWS credentials at all, the common case this loader must
				// tolerate), fall through to static instead of erroring out
				// — confirmed by actually running this against a real atmos
				// binary with no credentials configured, which surfaced this
				// exact gap.
				if live := collectLiveAtmosResources(rootDir, plans); len(live) > 0 {
					resources = live
					mode = "live"
				} else {
					warnf("live Atmos plan produced no resources for any stack/component (missing credentials/backend access?), falling back to static mode")
				}
			} else {
				warnf("'atmos describe stacks' found no components, falling back to static mode")
			}
		} else {
			warnf("'atmos describe stacks' failed, falling back to static mode (no credentials/live plan): %v", describeErr)
		}
	} else {
		warnf("'atmos' binary not found in PATH, falling back to static mode (no credentials/live plan)")
	}

	if mode == "" {
		stacksDir := filepath.Join(rootDir, cfg.StacksBasePath)
		pairs, err := discoverAtmosStaticStacksMode(stacksDir, true, offline)
		if err != nil {
			return model.Infrastructure{}, i18n.Errorf("could not walk the Atmos stacks tree in %s: %w", stacksDir, err)
		}
		if len(pairs) == 0 {
			return model.Infrastructure{}, i18n.Errorf("no stack/component declarations found under %s", stacksDir)
		}
		resources, err = collectStaticAtmosResourcesMode(rootDir, cfg, pairs, offline)
		if err != nil {
			return model.Infrastructure{}, err
		}
	}

	if len(resources) == 0 {
		return model.Infrastructure{}, i18n.Errorf("%w found in any Atmos stack under %s", ErrNoSupportedResources, rootDir)
	}

	infra := model.Infrastructure{
		Name:      filepath.Base(strings.TrimRight(rootDir, string(filepath.Separator))),
		Provider:  inferTerraformProvider(resources),
		Resources: resources,
	}
	return finalizeInfrastructure(infra)
}

// ---------------------------------------------------------------------------
// Live path: shell out to the real "atmos" binary for config resolution
// (which correctly handles import:/catalog/mixin inheritance through
// Atmos's own deep-merge, needing no cloud credentials by itself) and for
// the actual plan, reusing the existing terraform-show-JSON pipeline the
// plain .tf and Terragrunt loaders already use.
// ---------------------------------------------------------------------------

// atmosPlanFile is the plan filename passed to `atmos terraform plan ...
// -out=`, written into (and read back from) each component's resolved
// working directory. A single component directory is reused across
// multiple stacks (component != unit, unlike Terragrunt), but pairs are
// always resolved one at a time, sequentially, so a shared constant name is
// safe — the same posture terragruntPlanFile already relies on.
const atmosPlanFile = "atmos-tfplan.binary"

// newAtmosCmd builds an *exec.Cmd for the "atmos" binary with
// ATMOS_TELEMETRY_ENABLED=false forced into its environment. Confirmed by
// actually running a real atmos binary: on a HOME directory that has never
// run atmos before (a brand-new install, or any HOME atmos hasn't recorded
// consent under — including a test's temp HOME), atmos prints a one-time
// "Telemetry Enabled" notice to *stdout*, ahead of the actual output. For
// every other atmos subcommand that's cosmetic noise, but for
// atmosDescribeStacks/atmosDescribeComponent (which parse stdout as JSON)
// it corrupts the parse outright — silently and permanently degrading a
// brand-new user straight to static mode with no indication why. Forcing
// this env var here (rather than relying on the end user's own shell/HOME
// state) makes CloudCostTree's own invocations behave identically
// regardless of whether the caller has ever run atmos before.
func newAtmosCmd(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("atmos", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "ATMOS_TELEMETRY_ENABLED=false")
	return cmd
}

// atmosCommandEnv is Atmos's own override for
// components.terraform.command.
const atmosCommandEnv = "ATMOS_COMPONENTS_TERRAFORM_COMMAND"

// atmosPairPlan is one (stack, component) pair ready to plan: the folder
// Atmos plans it in, the ATMOS_COMPONENTS_TERRAFORM_COMMAND to hand Atmos
// ("" leaves Atmos's own configuration in charge), and the binary that
// reads the plan back (a plan file is only readable by the tool that wrote
// it).
type atmosPairPlan struct {
	atmosStackComponent
	workDir  string
	override string
	bin      TFBinary
}

// planAtmosPairs decides, for every pair, where and with which binary it
// is planned (atmosPairBinary). The first pair no installed binary can
// plan is the error: the caller falls back to the static scan.
func planAtmosPairs(rootDir string, cfg atmosConfig, pairs []atmosStackComponent) ([]atmosPairPlan, error) {
	plans := make([]atmosPairPlan, 0, len(pairs))
	for _, p := range pairs {
		workDir := resolveComponentWorkingDir(rootDir, cfg, p.Stack, p.Component)
		override, bin, err := atmosPairBinary(rootDir, cfg, p, workDir)
		if err != nil {
			return nil, i18n.Errorf("stack %s, component %s: %w", p.Stack, p.Component, err)
		}
		plans = append(plans, atmosPairPlan{p, workDir, override, bin})
	}
	return plans, nil
}

// atmosPairBinary is the binary one pair plans with, decided per component
// so one component's .tofu files never move the others:
//   - ATMOS_COMPONENTS_TERRAFORM_COMMAND set, or a command the project
//     configured (describe stacks reports it merged from atmos.yaml, its
//     imports and atmos.d/, and the stack manifests): Atmos's own choice,
//     no override.
//   - otherwise (Atmos's default, "terraform"): ResolveTFBinary's rules on
//     the component folder (CLOUDCOSTTREE_TF_BINARY, then the .tofu/lock
//     hints, then whichever is installed), handed to Atmos as the override.
//     A plain terraform default fails on a machine that only has tofu, and
//     on a component written in .tofu.
func atmosPairBinary(rootDir string, cfg atmosConfig, p atmosStackComponent, workDir string) (override string, bin TFBinary, err error) {
	configured := p.Command
	if configured == "" {
		configured = cfg.TerraformCommand
	}
	if env := strings.TrimSpace(os.Getenv(atmosCommandEnv)); env != "" {
		if configured == "" {
			configured = env
		}
		bin, err = atmosShowBinary(rootDir, configured)
		return "", bin, err
	}
	if configured != "" && configured != "terraform" {
		bin, err = atmosShowBinary(rootDir, configured)
		return "", bin, err
	}
	bin, err = ResolveTFBinary(workDir)
	if err != nil {
		return "", TFBinary{}, err
	}
	return bin.Path, bin, nil
}

// atmosShowBinary is the binary that reads back a plan Atmos wrote with
// command (the component's resolved components.terraform.command from
// `atmos describe stacks`): a plan file is only readable by the tool that
// wrote it. A relative path is relative to the Atmos root, a bare name is
// looked up in PATH, and "" means Atmos's default, "terraform".
func atmosShowBinary(rootDir, command string) (TFBinary, error) {
	if command == "" {
		command = "terraform"
	}
	if strings.ContainsAny(command, `/\`) && !filepath.IsAbs(command) {
		command = filepath.Join(rootDir, command)
	}
	path, err := exec.LookPath(command)
	if err != nil {
		return TFBinary{}, i18n.Errorf("%s (the Atmos components.terraform.command) is not installed or not in PATH", command)
	}
	// Absolute: the show runs with Dir set to the component folder, which
	// would resolve a relative path against itself.
	if abs, absErr := filepath.Abs(path); absErr == nil {
		path = abs
	}
	return TFBinary{Path: path, Name: tfBinaryName(path)}, nil
}

func runAtmosOutput(dir string, args ...string) ([]byte, error) {
	output, err := newAtmosCmd(dir, args...).CombinedOutput()
	if err != nil {
		return nil, &toolError{cmd: "atmos " + strings.Join(args, " "), err: err, output: strings.TrimSpace(string(output))}
	}
	return output, nil
}

// atmosDescribeStackEntry/atmosDescribeComponentEntry are the (partial)
// shape of `atmos describe stacks --format json`'s output: a map keyed by
// stack name, each holding its resolved per-component `vars` — already
// merged through any `import:` chain by Atmos itself.
type atmosDescribeStackEntry struct {
	Components struct {
		Terraform map[string]atmosDescribeComponentEntry `json:"terraform"`
	} `json:"components"`
}

type atmosDescribeComponentEntry struct {
	Vars map[string]interface{} `json:"vars"`
	// Command is the component's resolved components.terraform.command
	// (atmos.yaml, the stack, or ATMOS_COMPONENTS_TERRAFORM_COMMAND).
	Command string `json:"command"`
	// Providers is the component's resolved `providers` section.
	Providers map[string]any `json:"providers"`
}

func atmosDescribeStacks(rootDir string) (map[string]atmosDescribeStackEntry, error) {
	data, err := runAtmosOutput(rootDir, "describe", "stacks", "--format", "json")
	if err != nil {
		return nil, err
	}
	var out map[string]atmosDescribeStackEntry
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, i18n.Errorf("parse 'atmos describe stacks' output: %w", err)
	}
	return out, nil
}

// atmosDescribeComponentInfo is the (partial) shape of `atmos describe
// component <c> -s <s> --format json`'s output — used only to learn a
// component's real working directory (Atmos supports overriding component
// paths), not for its vars (the live path gets those from
// atmosDescribeStacks already).
type atmosDescribeComponentInfo struct {
	ComponentInfo struct {
		ComponentPath string `json:"component_path"`
	} `json:"component_info"`
}

func atmosDescribeComponent(rootDir, component, stack string) (atmosDescribeComponentInfo, error) {
	data, err := runAtmosOutput(rootDir, "describe", "component", component, "-s", stack, "--format", "json")
	if err != nil {
		return atmosDescribeComponentInfo{}, err
	}
	var out atmosDescribeComponentInfo
	if err := json.Unmarshal(data, &out); err != nil {
		return atmosDescribeComponentInfo{}, i18n.Errorf("parse 'atmos describe component %s -s %s' output: %w", component, stack, err)
	}
	return out, nil
}

// collectAtmosStackComponentsFromDescribe flattens atmosDescribeStacks'
// output into a sorted []atmosStackComponent, giving the live path the same
// deterministic iteration order the static path already has.
func collectAtmosStackComponentsFromDescribe(out map[string]atmosDescribeStackEntry) []atmosStackComponent {
	var pairs []atmosStackComponent
	for stack, entry := range out {
		for component, c := range entry.Components.Terraform {
			pairs = append(pairs, atmosStackComponent{
				Stack:     stack,
				Component: component,
				RelPath:   stack + "/" + component,
				Command:   c.Command,

				AWSProviderBlocks: atmosAWSProviderBlocks(c.Providers),
			})
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].RelPath < pairs[j].RelPath })
	return pairs
}

// atmosAWSProviderBlocks is the set of keys in a resolved `providers`
// section's aws entry whose value is an object or a list of objects (the
// nested blocks, as in jsonAWSProviderBlocks), nil when there is none.
func atmosAWSProviderBlocks(providers map[string]any) map[string]bool {
	var out map[string]bool
	for _, aws := range jsonObjects(providers["aws"]) {
		for k, v := range aws {
			if len(jsonObjects(v)) > 0 {
				if out == nil {
					out = map[string]bool{}
				}
				out[k] = true
			}
		}
	}
	return out
}

// resolveComponentWorkingDir learns component's real Terraform working
// directory for stack via `atmos describe component`, falling back to the
// conventional components/terraform/<component> path (the same path the
// static fallback always uses) when describe fails or omits it.
func resolveComponentWorkingDir(rootDir string, cfg atmosConfig, stack, component string) string {
	defaultDir := filepath.Join(rootDir, cfg.ComponentsTerraformBasePath, component)

	info, err := atmosDescribeComponent(rootDir, component, stack)
	if err != nil || info.ComponentInfo.ComponentPath == "" {
		return defaultDir
	}
	if filepath.IsAbs(info.ComponentInfo.ComponentPath) {
		return info.ComponentInfo.ComponentPath
	}
	return filepath.Join(rootDir, info.ComponentInfo.ComponentPath)
}

// runAtmosPlan runs `atmos terraform plan <component> -s <stack>`, passing
// -out=planFile through to the underlying `terraform plan` (Atmos forwards
// anything after "--" verbatim), written relative to that component's own
// working directory — mirroring runTerragruntRunAllPlan's -out= handling.
// override, when set, is the binary Atmos plans with
// (ATMOS_COMPONENTS_TERRAFORM_COMMAND; see atmosPairBinary).
// credentialFree drops the profile variables (credentialFreeEnv) from the
// environment; extra goes to terraform plan after the default flags.
func runAtmosPlan(rootDir, component, stack, planFile, override string, credentialFree bool, extra ...string) error {
	args := append([]string{"terraform", "plan", component, "-s", stack,
		"--", "-out=" + planFile, "-input=false", "-no-color"}, extra...)
	cmd := newAtmosCmd(rootDir, args...)
	if credentialFree {
		cmd.Env = credentialFreeEnv(cmd.Environ())
	}
	if override != "" {
		cmd.Env = append(cmd.Env, atmosCommandEnv+"="+override)
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return &toolError{cmd: "atmos " + strings.Join(args, " "), err: err, output: strings.TrimSpace(string(output))}
	}
	return nil
}

// runAtmosTerraformShowJSON runs a plain `terraform show -json` (or
// `tofu show -json`: bin is the binary Atmos planned with) directly (not
// through atmos — its own "terraform show" passthrough behavior isn't
// reliable enough to depend on for JSON output) inside workDir, the same
// directory runAtmosPlan just wrote planFile into.
func runAtmosTerraformShowJSON(bin TFBinary, workDir, planFile string) ([]byte, error) {
	cmd := exec.Command(bin.Path, "show", "-json", planFile)
	cmd.Dir = workDir
	output, diag, err := stdoutAndDiagnostics(cmd)
	if err != nil {
		return nil, &toolError{cmd: bin.Name + " show -json " + planFile, err: err, output: diag}
	}
	return output, nil
}

// collectLiveAtmosResources loops over every discovered (stack, component)
// pair, planning and reading each back through the same terraform-show-JSON
// pipeline plain Terraform/Terragrunt already use. A single pair's failure
// (plan error, unreadable JSON, unsupported plan shape) warns and skips
// rather than aborting the whole run, exactly like Terragrunt's live path.
// The pairs whose plan failed authenticating to AWS get the credential-free
// retry (retryAtmosCredentialFree) before they are skipped. Resources keep
// the pairs' order either way.
func collectLiveAtmosResources(rootDir string, plans []atmosPairPlan) []model.Resource {
	results := make([][]model.Resource, len(plans))
	authErrs := map[int]error{}
	for i, p := range plans {
		res, err := planAtmosPair(rootDir, p, false)
		if err != nil && isAWSAuthFailure(err) {
			authErrs[i] = err
			continue
		}
		if err != nil {
			warnf("stack %s: %v, skipping", p.RelPath, err)
			continue
		}
		results[i] = res
	}
	if len(authErrs) > 0 {
		retryAtmosCredentialFree(rootDir, plans, authErrs, results)
	}
	var all []model.Resource
	for _, r := range results {
		all = append(all, r...)
	}
	return all
}

// planAtmosPair plans one pair and reads its plan back. credentialFree
// and extra are runAtmosPlan's.
func planAtmosPair(rootDir string, p atmosPairPlan, credentialFree bool, extra ...string) ([]model.Resource, error) {
	if err := runAtmosPlan(rootDir, p.Component, p.Stack, atmosPlanFile, p.override, credentialFree, extra...); err != nil {
		return nil, i18n.Errorf("could not plan (%w)", err)
	}
	// `atmos terraform plan -out=` writes the plan file straight into the
	// component's own working directory, which is version-controlled
	// source (components/terraform/<component>/) — unlike the plain-.tf
	// loader's plan, which lives in a temp dir. Remove it once read back
	// so a live run never leaves a stray binary artifact (or a would-be
	// accidental commit) behind in the user's repo.
	planPath := filepath.Join(p.workDir, atmosPlanFile)

	data, err := runAtmosTerraformShowJSON(p.bin, p.workDir, atmosPlanFile)
	_ = os.Remove(planPath)
	if err != nil {
		return nil, i18n.Errorf("could not read the plan (%w)", err)
	}

	// The component folder is where the plan ran, so its .tf (for_each
	// expressions the plan JSON only lists the references of) are read.
	stackInfra, err := buildTerraformInfrastructureInDir(data, p.workDir)
	if err != nil {
		return nil, err
	}
	return setStackPath(stackInfra.Resources, p.RelPath), nil
}

// retryAtmosCredentialFree is retryPlanCredentialFree for the Atmos pairs
// in failed (index -> the authentication error): the override goes into
// each one's component folder, one mock answers them all, and each plans
// once more with -refresh=false and without the profile variables. What
// plans lands in results; a pair that fails again is skipped with its
// retry error, as any other failed pair.
func retryAtmosCredentialFree(rootDir string, plans []atmosPairPlan, failed map[int]error, results [][]model.Resource) {
	setStandInData(nil)
	idx := make([]int, 0, len(failed))
	for i := range plans {
		if _, ok := failed[i]; ok {
			idx = append(idx, i)
		}
	}
	var (
		dirs  []string
		roots []mockRoot
		seen  = map[string]bool{}
	)
	for _, i := range idx {
		d := plans[i].workDir
		if seen[d] {
			continue
		}
		seen[d] = true
		dirs = append(dirs, d)
		roots = append(roots, mockRoot{dir: d, dataDir: terraformDataDir(d, os.Environ())})
	}
	blocked := blockedMockActionsAcross(roots)
	lookups := lookupPolicyFor(roots)
	mock := startDataSourceMockFor(func() map[string]bool { return blocked }, func() awsmock.LookupPolicy { return lookups })
	if mock != nil {
		defer mock.Close()
	}
	// A folder's provider blocks: the component's own .tf, plus every
	// stack's `providers` section planned there (Atmos rewrites
	// providers_override.tf.json for each stack, so the file on disk only
	// tells about the last one). One override serves every stack in the
	// folder; a block written for one stack and absent from another's is
	// harmless (checked with the AWS provider 5.100 and 6.75).
	nested := map[string]map[string]bool{}
	for _, i := range idx {
		d := plans[i].workDir
		if nested[d] == nil {
			nested[d] = defaultAWSProviderBlocks(d)
		}
		for k := range plans[i].AWSProviderBlocks {
			nested[d][k] = true
		}
	}
	cleanup, err := writeCredentialFreeOverrides(dirs, func(d string) string {
		return credentialFreeOverride(mock, nested[d])
	})
	if err != nil {
		for _, i := range idx {
			warnf("stack %s: %v, skipping", plans[i].RelPath, failed[i])
		}
		return
	}
	defer cleanup()

	planned := false
	var firstAuth error
	for _, i := range idx {
		res, err := planAtmosPair(rootDir, plans[i], true, "-refresh=false")
		if err != nil {
			warnf("stack %s: %v, skipping", plans[i].RelPath, err)
			continue
		}
		results[i] = res
		if !planned {
			firstAuth = failed[i]
		}
		planned = true
	}
	if planned {
		setStandInData(mock)
		setCredentialFallbackNoticeFor(firstAuth)
	}
}

// ---------------------------------------------------------------------------
// Static fallback: never invokes atmos/terraform. Reads each stack YAML
// file's own directly-declared vars for one component (import: chains are
// not followed — a real gap this mode accepts, same as Terragrunt's static
// path accepting "can't resolve a remote module source") merged over that
// component module's variables.tf defaults, then structurally scans the
// module's resource blocks — reusing loadModuleVariableDefaults/
// mergeTerragruntInputs/scanModuleResourcesStatic/buildResourceTree
// unchanged from terragrunt.go.
// ---------------------------------------------------------------------------

// atmosStackFile is the (partial) shape of one stack YAML file read
// directly, with no import: resolution — only this file's own
// components.terraform.<name>.vars are visible.
type atmosStackFile struct {
	Components struct {
		Terraform map[string]struct {
			Vars map[string]interface{} `yaml:"vars"`
		} `yaml:"terraform"`
	} `yaml:"components"`
}

func parseAtmosStackFile(path string) (*atmosStackFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f atmosStackFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// discoverAtmosStaticStacks walks stacksDir looking for every YAML file
// that directly declares at least one components.terraform.<name> entry,
// returning one atmosStackComponent per (stack, component) found, sorted by
// RelPath for deterministic merge/iteration order. Directories matching
// atmosIgnoredStackDirs (catalog/mixins) are skipped entirely — they hold
// import-only fragments, never a runnable stack of their own. When warn is
// true, a stack file that fails to parse (as opposed to one that parses
// fine but simply declares no components directly, e.g. a pure import
// fragment sitting outside catalog/mixins) prints a warning instead of
// silently vanishing with no indication why.
func discoverAtmosStaticStacks(stacksDir string, warn bool) ([]atmosStackComponent, error) {
	return discoverAtmosStaticStacksMode(stacksDir, warn, false)
}

// discoverAtmosStaticStacksMode is discoverAtmosStaticStacks; strict (the
// offline mode) makes a stack file that doesn't parse an error.
func discoverAtmosStaticStacksMode(stacksDir string, warn, strict bool) ([]atmosStackComponent, error) {
	var pairs []atmosStackComponent

	err := filepath.WalkDir(stacksDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != stacksDir && atmosIgnoredStackDirs[strings.ToLower(d.Name())] {
				return filepath.SkipDir
			}
			return nil
		}

		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".yaml" && ext != ".yml" {
			return nil
		}

		f, err := parseAtmosStackFile(path)
		if err != nil {
			if strict {
				relPath, relErr := filepath.Rel(stacksDir, path)
				if relErr != nil {
					relPath = path
				}
				return i18n.Errorf("%s: %w", filepath.ToSlash(relPath), err)
			}
			if warn {
				relPath, relErr := filepath.Rel(stacksDir, path)
				if relErr != nil {
					relPath = path
				}
				warnf("could not read %s (%v), skipping", relPath, err)
			}
			return nil
		}
		if len(f.Components.Terraform) == 0 {
			return nil
		}

		rel, relErr := filepath.Rel(stacksDir, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		stackName := strings.TrimSuffix(rel, filepath.Ext(rel))

		components := make([]string, 0, len(f.Components.Terraform))
		for component := range f.Components.Terraform {
			components = append(components, component)
		}
		sort.Strings(components)
		for _, component := range components {
			pairs = append(pairs, atmosStackComponent{
				Stack:     stackName,
				Component: component,
				RelPath:   stackName + "/" + component,
				StackFile: path,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(pairs, func(i, j int) bool { return pairs[i].RelPath < pairs[j].RelPath })
	return pairs, nil
}

// resolveAtmosStackComponentVars re-reads stackFile and returns just
// component's own directly-declared vars (empty, not an error, if that
// stack file doesn't declare that component at all) — called lazily during
// static collection, mirroring resolveTerragruntUnitConfig.
func resolveAtmosStackComponentVars(stackFile, component string) (map[string]interface{}, error) {
	f, err := parseAtmosStackFile(stackFile)
	if err != nil {
		return nil, err
	}
	c, ok := f.Components.Terraform[component]
	if !ok {
		return map[string]interface{}{}, nil
	}
	return c.Vars, nil
}

// collectStaticAtmosResources loops over every discovered (stack,
// component) pair, resolving vars purely from YAML + the component
// module's own variable defaults, then structurally scanning that module's
// resource blocks — reusing every helper terragrunt.go's static path
// already established rather than reimplementing any of it.
func collectStaticAtmosResources(rootDir string, cfg atmosConfig, pairs []atmosStackComponent) ([]model.Resource, error) {
	return collectStaticAtmosResourcesMode(rootDir, cfg, pairs, false)
}

// collectStaticAtmosResourcesMode is collectStaticAtmosResources; strict
// (the offline mode) makes a component module that doesn't parse an
// error, so a broken component never reads as $0. A component directory
// that isn't there is still skipped: the static scan doesn't follow
// metadata.component, so that is its normal limit, not a broken commit.
func collectStaticAtmosResourcesMode(rootDir string, cfg atmosConfig, pairs []atmosStackComponent, strict bool) ([]model.Resource, error) {
	var all []model.Resource
	for _, p := range pairs {
		vars, err := resolveAtmosStackComponentVars(p.StackFile, p.Component)
		if err != nil {
			warnf("stack %s: could not read stack vars (%v), skipping", p.RelPath, err)
			continue
		}

		moduleDir := filepath.Join(rootDir, cfg.ComponentsTerraformBasePath, p.Component)
		defaults, err := loadModuleVariableDefaults(moduleDir)
		if err != nil {
			warnf("stack %s: could not read component %s's variable defaults (%v), skipping", p.RelPath, moduleDir, err)
			continue
		}

		merged := mergeTerragruntInputs(defaults, vars)

		scanned, err := scanModuleResourcesStaticMode(moduleDir, merged, strict)
		if err != nil && strict {
			return nil, i18n.Errorf("stack %s: component %s: %w", p.RelPath, p.Component, err)
		}
		if err != nil || len(scanned) == 0 {
			warnf("stack %s: no supported resources found in component %s, skipping", p.RelPath, moduleDir)
			continue
		}

		resources := buildResourceTree(scanned, nil, nil)
		all = append(all, setStackPath(resources, p.RelPath)...)
	}
	return all, nil
}
