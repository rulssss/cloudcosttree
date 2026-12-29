package parser

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
)

// terragruntUnit is one runnable Terragrunt "unit": a directory containing a
// terragrunt.hcl file that either declares a `terraform { source = ... }`
// block or sits next to .tf/.tofu files of its own (a unit Terragrunt plans
// from its own folder), as opposed to a root/parent terragrunt.hcl that's
// only `include`d by other units and has neither.
type terragruntUnit struct {
	Dir     string // absolute directory containing this unit's terragrunt.hcl
	RelPath string // path relative to the discovery root, e.g. "live/prod/us-east-1/mysql" — becomes model.Resource.StackPath
}

// terragruntIgnoredDirs lists directory names skipped entirely while
// discovering units — generated/cached copies of a unit's own config
// (.terragrunt-cache), Terraform's own cache (.terraform), and VCS metadata
// (.git) — so they're never mistaken for additional, duplicate units.
var terragruntIgnoredDirs = map[string]bool{
	".terragrunt-cache": true,
	".terraform":        true,
	".git":              true,
}

// LooksLikeTerragruntRoot reports whether dir contains at least one runnable
// Terragrunt unit anywhere under it. Used by cmd/cloudcosttree/cli.go (a
// separate package, hence exported) to decide whether a directory argument
// should be accepted at all, and by LoadInfrastructure to decide whether a
// directory argument should be routed to loadTerragruntInfrastructure.
// LooksLikePlainTerraformDir reports whether dir directly contains at least
// one plain ".tf" or OpenTofu ".tofu" file (not a Terragrunt unit) — i.e. the ordinary layout of
// a Terraform root module split across main.tf/variables.tf/outputs.tf/...,
// which "terraform plan" reads as a whole directory regardless of which
// single file within it you point at. Only the immediate directory is
// checked, not subdirectories (a module's own .tf files a level down don't
// make the parent itself a root). Used by LoadInfrastructure/
// validateConfigPath to accept a directory for plain Terraform the same way
// LooksLikeTerragruntRoot already does for Terragrunt.
func LooksLikePlainTerraformDir(dir string) bool {
	return tfsource.DirHasSource(dir)
}

func LooksLikeTerragruntRoot(dir string) bool {
	// warn=false: this is only a yes/no pre-check (cli.go's
	// validateConfigPath calls it before LoadInfrastructure ever runs the
	// real discovery pass below) — surfacing parse-error warnings here too
	// would print every one of them twice per invocation.
	units, err := discoverTerragruntUnits(dir, false)
	return err == nil && len(units) > 0
}

// TerragruntUnitDirs returns the directory of every runnable Terragrunt
// unit under root (a terragrunt.hcl with its own terraform source, or with
// .tf/.tofu files next to it), sorted,
// by the same rule a Terragrunt directory is estimated with. A parent
// config that only other units include is not a unit.
func TerragruntUnitDirs(root string) []string {
	units, err := discoverTerragruntUnits(root, false)
	if err != nil {
		return nil
	}
	dirs := make([]string, 0, len(units))
	for _, u := range units {
		dirs = append(dirs, u.Dir)
	}
	return dirs
}

// UnitModule is where a Terragrunt unit's module is: Dir is the local
// module directory its terraform.source names, or the unit's own folder
// when it has no source and its .tf sit next to it (absolute, cleaned), or ""
// with Problem saying why the static scan has none (a remote source, one
// it can't evaluate, an unreadable terragrunt.hcl).
type UnitModule struct {
	Dir     string
	Problem string
}

// TerragruntUnitModules maps the directory of every runnable Terragrunt
// unit under root to its module (see UnitModule). repoRoot is what
// get_repo_root() means in a source ("" to look for the .git above the
// unit).
func TerragruntUnitModules(root, repoRoot string) map[string]UnitModule {
	units, err := discoverTerragruntUnits(root, false)
	if err != nil {
		return nil
	}
	out := make(map[string]UnitModule, len(units))
	for _, u := range units {
		cfg, err := readTerragruntUnitConfig(filepath.Join(u.Dir, "terragrunt.hcl"), repoRoot)
		if err != nil {
			out[u.Dir] = UnitModule{Problem: i18n.N("its terragrunt.hcl can't be read (%v)", err)}
			continue
		}
		dir, problem := terragruntUnitModule(u.Dir, cfg)
		out[u.Dir] = UnitModule{Dir: dir, Problem: problem}
	}
	return out
}

// terragruntUnitModule is the local module directory a unit runs, or why
// the static scan has none.
func terragruntUnitModule(unitDir string, cfg terragruntUnitConfig) (dir, problem string) {
	switch {
	case !cfg.HasSource:
		// Terragrunt plans the unit's own folder: its .tf are the module.
		if hasTerraformSourceFiles(unitDir) {
			return filepath.Clean(unitDir), ""
		}
		// Not a unit to discovery (no source and no .tf of its own).
		return "", i18n.N("it has no terraform.source and no .tf/.tofu files of its own")
	case cfg.Unresolved:
		return "", i18n.N("its terraform.source isn't a path the offline scan can work out (it uses a local, an include or a function it doesn't evaluate)")
	case !isLocalModuleSource(cfg.Source):
		return "", i18n.N("its terraform.source %q is remote (git::, a registry): the offline scan can't read it", cfg.Source)
	}
	dir = cfg.Source
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(unitDir, dir)
	}
	return filepath.Clean(dir), ""
}

// terragruntUnitLayers is what the static scan reads for a unit: with a
// terraform.source, the module with the unit's own folder copied over it
// (see moduleLayers), as Terragrunt runs it; without one, the unit's own
// folder.
func terragruntUnitLayers(unitDir, moduleDir string, cfg terragruntUnitConfig) moduleLayers {
	unitDir = filepath.Clean(unitDir)
	if !cfg.HasSource || unitDir == moduleDir {
		return singleLayer(moduleDir)
	}
	return moduleLayers{roots: []string{moduleDir, unitDir}, rel: "."}
}

// discoverTerragruntUnits walks root looking for every terragrunt.hcl that
// declares its own `terraform { source = ... }` or has .tf/.tofu files next
// to it, returning one terragruntUnit per match, sorted by RelPath for
// deterministic merge/iteration order. When warn is true, a terragrunt.hcl
// that fails to parse (as opposed to one that parses fine but is neither,
// e.g. a root/parent config — a completely normal, silent non-match)
// prints a warning instead of silently vanishing from the tree with no
// indication why.
func discoverTerragruntUnits(root string, warn bool) ([]terragruntUnit, error) {
	return discoverTerragruntUnitsMode(root, warn, false)
}

// discoverTerragruntUnitsMode is discoverTerragruntUnits; strict makes a
// terragrunt.hcl that fails to parse an error (the offline mode: a broken
// unit must not read as one that went away).
func discoverTerragruntUnitsMode(root string, warn, strict bool) ([]terragruntUnit, error) {
	units, _, err := discoverTerragruntTree(root, warn, strict)
	return units, err
}

// discoverTerragruntTree is discoverTerragruntUnitsMode plus planExcludes:
// the folders of the terragrunt.hcl files that are not units (no
// terraform.source, no .tf of their own) and have no `generate` block.
// Terragrunt's run --all still runs each of those as a unit and fails ("Did
// not find any Terraform files"), which broke the whole live plan; the
// caller excludes them (terragruntCLI.excludeDirs). One with a `generate`
// block is left in: Terragrunt writes .tf into it, so it plans (backend and
// provider only, or whatever resources it generates), as before.
func discoverTerragruntTree(root string, warn, strict bool) (units []terragruntUnit, planExcludes []string, err error) {
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && terragruntIgnoredDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(d.Name(), "terragrunt.hcl") {
			return nil
		}

		info, err := inspectTerragruntConfig(path)
		if err != nil {
			if strict {
				relPath, relErr := filepath.Rel(root, path)
				if relErr != nil {
					relPath = path
				}
				return i18n.Errorf("%s: %w", filepath.ToSlash(relPath), err)
			}
			if warn {
				relPath, relErr := filepath.Rel(root, path)
				if relErr != nil {
					relPath = path
				}
				warnf("could not read %s (%v), skipping", relPath, err)
			}
			return nil
		}
		dir := filepath.Dir(path)
		if !info.hasSource && !hasTerraformSourceFiles(dir) {
			// A parent config other units include (or a folder with
			// nothing to plan): not a unit.
			if !info.hasGenerate {
				planExcludes = append(planExcludes, dir)
			}
			return nil
		}

		rel, err := filepath.Rel(root, dir)
		if err != nil {
			rel = dir
		}
		units = append(units, terragruntUnit{Dir: dir, RelPath: filepath.ToSlash(rel)})
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	sort.Slice(units, func(i, j int) bool { return units[i].RelPath < units[j].RelPath })
	sort.Strings(planExcludes)
	return units, planExcludes, nil
}

// inspectTerragruntFile does a syntax-only (non-evaluating) scan of a
// terragrunt.hcl file: it reports whether the file declares its own
// `terraform` block with a source (a unit, whatever sits next to it; one
// without, is a unit only when its folder holds .tf files, which the
// caller checks) and collects every `dependency` block's literal
// `config_path` (relative to this file's directory). Anything that isn't a
// plain string literal — Terragrunt functions like find_in_parent_folders(),
// references to `local.x`, etc. — can't be evaluated at the syntax level and
// is simply omitted; that's fine here since dependency paths are only used
// as an informational aid, never required.
func inspectTerragruntFile(path string) (hasSource bool, dependencyConfigPaths []string, err error) {
	info, err := inspectTerragruntConfig(path)
	return info.hasSource, info.dependencyConfigPaths, err
}

// terragruntConfigInfo is what inspectTerragruntConfig reads from a
// terragrunt.hcl without evaluating it.
type terragruntConfigInfo struct {
	hasSource             bool
	hasGenerate           bool // at least one `generate` block
	dependencyConfigPaths []string
}

// inspectTerragruntConfig is inspectTerragruntFile, also reporting whether
// the file has a `generate` block (see discoverTerragruntTree).
func inspectTerragruntConfig(path string) (terragruntConfigInfo, error) {
	var info terragruntConfigInfo
	src, err := os.ReadFile(path)
	if err != nil {
		return info, err
	}

	f, diags := hclsyntax.ParseConfig(src, path, hcl.InitialPos)
	if diags.HasErrors() {
		return info, diags
	}
	body, ok := f.Body.(*hclsyntax.Body)
	if !ok {
		return info, i18n.Errorf("terragrunt.hcl: unexpected body type")
	}

	for _, block := range body.Blocks {
		switch block.Type {
		case "terraform":
			if _, ok := block.Body.Attributes["source"]; ok {
				info.hasSource = true
			}
		case "dependency":
			if attr, ok := block.Body.Attributes["config_path"]; ok {
				if s, ok := literalStringValue(attr.Expr); ok {
					info.dependencyConfigPaths = append(info.dependencyConfigPaths, s)
				}
			}
		case "dependencies":
			if attr, ok := block.Body.Attributes["paths"]; ok {
				info.dependencyConfigPaths = append(info.dependencyConfigPaths, literalStringListValues(attr.Expr)...)
			}
		case "generate":
			info.hasGenerate = true
		}
	}

	return info, nil
}

// setStackPath recursively tags resources (and every descendant) with
// stackPath — mirroring how the Terraform converter already threads
// ModulePath down through nested Children — so grouping by stack works
// regardless of how deep a resource ended up nested.
func setStackPath(resources []model.Resource, stackPath string) []model.Resource {
	for i := range resources {
		resources[i].StackPath = stackPath
		if len(resources[i].Children) > 0 {
			resources[i].Children = setStackPath(resources[i].Children, stackPath)
		}
	}
	return resources
}

// warnf prints a non-fatal, per-unit notice to stderr — used when one unit
// out of many can't be resolved (live or static), which shouldn't abort the
// whole run, mirroring the "swallowed as a warning" precedent already used
// for FinOps catalog failures (see cmd/cloudcosttree/main.go).
func warnf(format string, args ...interface{}) {
	fmt.Fprintln(os.Stderr, i18n.T("Warning: ")+i18n.T(format, args...))
}

// ---------------------------------------------------------------------------
// Live-plan path: run Terragrunt itself (via `run-all plan` + per-unit
// `show -json`), reusing the exact same terraform-show-JSON pipeline the
// plain .tf loader already uses.
// ---------------------------------------------------------------------------

const terragruntPlanFile = "tfplan.binary"

// newTerragruntCmd builds an *exec.Cmd for the "terragrunt" binary.
// Terragrunt picks its own Terraform/OpenTofu binary (TG_TF_PATH, or
// terraform_binary in terragrunt.hcl); CLOUDCOSTTREE_TF_BINARY, when set,
// is handed to it as TG_TF_PATH (TERRAGRUNT_TFPATH before Terragrunt
// v0.73, which newer releases deprecate) unless the user already set
// either of those.
func newTerragruntCmd(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("terragrunt", args...)
	cmd.Dir = dir
	cmd.Env = terragruntEnv(os.Environ())
	return cmd
}

// terragruntEnv is env plus the binary variable from
// CLOUDCOSTTREE_TF_BINARY (see newTerragruntCmd); nil (inherit) when there
// is nothing to add.
func terragruntEnv(env []string) []string {
	bin, ok, err := ExplicitTFBinary()
	if !ok || err != nil {
		return nil
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, "TG_TF_PATH=") || strings.HasPrefix(kv, "TERRAGRUNT_TFPATH=") {
			return nil
		}
	}
	return append(append([]string(nil), env...), terragruntTFPathVar(cachedTerragruntCLI())+"="+bin.Path)
}

// terragruntTFPathVar is the variable this Terragrunt reads its binary
// from: only the one it knows, since v0.73+ warns about the old name (and
// refuses it in strict mode).
func terragruntTFPathVar(c terragruntCLI) string {
	if c.redesigned {
		return "TG_TF_PATH"
	}
	return "TERRAGRUNT_TFPATH"
}

// terragruntCLICache keeps detectTerragruntCLI's answer per Terragrunt
// binary (path + modification time, so an upgrade in place is noticed by
// a long-running `cloudcosttree mcp`): terragruntEnv runs for every
// terragrunt call, one per unit for show.
var terragruntCLICache sync.Map

func cachedTerragruntCLI() terragruntCLI {
	path, err := exec.LookPath("terragrunt")
	if err != nil {
		return detectTerragruntCLI()
	}
	key := path
	if info, err := os.Stat(path); err == nil {
		key += "@" + info.ModTime().String()
	}
	if c, ok := terragruntCLICache.Load(key); ok {
		return c.(terragruntCLI)
	}
	c := detectTerragruntCLI()
	terragruntCLICache.Store(key, c)
	return c
}

func runTerragruntCommand(dir string, args ...string) error {
	cmd := newTerragruntCmd(dir, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return &toolError{cmd: "terragrunt " + strings.Join(args, " "), err: err, output: strings.TrimSpace(string(output))}
	}
	return nil
}

// runTerragruntCommandCredentialFree is runTerragruntCommand without the
// profile variables (credentialFreeEnv). It starts from cmd.Environ(), the
// environment a plain run gets, PWD included: Terragrunt names a unit's
// .terragrunt-cache folder after the path it sees, so a stale PWD (an
// explicit Env keeps this process's own) plans into another folder than
// the `show` that reads it back (seen with Terragrunt 1.1.4 under a
// symlinked temp dir).
func runTerragruntCommandCredentialFree(dir string, args ...string) error {
	cmd := newTerragruntCmd(dir, args...)
	cmd.Env = credentialFreeEnv(cmd.Environ())
	output, err := cmd.CombinedOutput()
	if err != nil {
		return &toolError{cmd: "terragrunt " + strings.Join(args, " "), err: err, output: strings.TrimSpace(string(output))}
	}
	return nil
}

func runTerragruntOutput(dir string, args ...string) ([]byte, error) {
	cmd := newTerragruntCmd(dir, args...)
	output, diag, err := stdoutAndDiagnostics(cmd)
	if err != nil {
		return nil, &toolError{cmd: "terragrunt " + strings.Join(args, " "), err: err, output: diag}
	}
	return output, nil
}

// terragruntCLI captures which command spelling this installed Terragrunt
// expects. Terragrunt's v0.73.0 "CLI redesign" replaced `run-all <cmd>` with
// `run --all -- <cmd>` and every `--terragrunt-`-prefixed flag with an
// unprefixed one (`--terragrunt-non-interactive` -> `--non-interactive`);
// from v1.0.0 the old spellings are gone entirely ("unknown command:
// run-all"). detectTerragruntCLI reads `terragrunt --version` to pick the
// spelling up front; runTerragruntRunAllPlan still flips and retries once if
// the probe guessed wrong (an unreadable version string, or a boundary
// release), so a wrong guess self-corrects instead of dropping straight to
// the static scan.
type terragruntCLI struct {
	// redesigned is true for Terragrunt >= v0.73.0 (the only form from
	// v1.0.0 on): `run --all -- <cmd>` and `--non-interactive`.
	redesigned bool
	// excludeDirs are the folders run --all must skip
	// (discoverTerragruntTree's planExcludes), as absolute paths. Terragrunt
	// reads them as glob patterns: a path with `*`, `?` or `[` in it may not
	// match, and that folder then runs as before (the run fails as it did).
	excludeDirs []string
}

// detectTerragruntCLI probes `terragrunt --version`. An unreadable or
// unparseable version defaults to the redesigned spelling (every currently
// supported Terragrunt), with runTerragruntRunAllPlan's flip-retry as the
// backstop.
func detectTerragruntCLI() terragruntCLI {
	out, err := exec.Command("terragrunt", "--version").CombinedOutput()
	if err != nil {
		return terragruntCLI{redesigned: true}
	}
	major, minor, ok := parseTerragruntVersion(string(out))
	if !ok {
		return terragruntCLI{redesigned: true}
	}
	return terragruntCLI{redesigned: major > 0 || minor >= 73}
}

// terragruntVersionRE matches the "1.1.4" / "v0.67.4" in `terragrunt
// version 1.1.4` (and tolerates a leading `v`, and extra build metadata).
var terragruntVersionRE = regexp.MustCompile(`(?:version\s+)?v?(\d+)\.(\d+)\.(\d+)`)

func parseTerragruntVersion(s string) (major, minor int, ok bool) {
	m := terragruntVersionRE.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	major, _ = strconv.Atoi(m[1])
	minor, _ = strconv.Atoi(m[2])
	return major, minor, true
}

// runAllPlanArgs is the "plan every unit" command; extra goes to each
// unit's terraform plan after the default flags.
func (c terragruntCLI) runAllPlanArgs(extra ...string) []string {
	planArgs := append([]string{"-out=" + terragruntPlanFile, "-input=false", "-no-color"}, extra...)
	if c.redesigned {
		args := []string{"run", "--all", "plan", "--non-interactive"}
		for _, d := range c.excludeDirs {
			args = append(args, "--queue-exclude-dir", d)
		}
		return append(append(args, "--"), planArgs...)
	}
	args := []string{"run-all", "plan", "--terragrunt-non-interactive"}
	for _, d := range c.excludeDirs {
		args = append(args, "--terragrunt-exclude-dir", d)
	}
	return append(args, planArgs...)
}

func (c terragruntCLI) showJSONArgs() []string {
	nonInteractive := "--non-interactive"
	if !c.redesigned {
		nonInteractive = "--terragrunt-non-interactive"
	}
	return []string{"show", "-json", terragruntPlanFile, nonInteractive}
}

// runTerragruntRunAllPlan runs a single "plan every unit" pass from the
// discovery root. Terragrunt itself resolves the unit dependency graph from
// `dependency`/`dependencies` blocks and plans every unit in topological
// order (honoring `mock_outputs` for units whose upstream dependency isn't
// deployed yet) — deliberately relying on Terragrunt's own executor here
// instead of reimplementing a topo-sort, so this tool never needs its own
// dependency-ordering logic. `-out=` is passed straight through to each
// unit's own underlying `terraform plan`, written relative to that unit's
// working directory — see runTerragruntShowJSON for why `show` must be
// invoked from the same directory.
//
// cli.redesigned (from detectTerragruntCLI) chooses the command spelling; if
// that first attempt is rejected as a CLI-syntax error, the spelling is
// flipped in place (so the caller's later `show` uses the same one) and
// retried once. Only a rejection that survives the flip degrades to the
// static scan.
func runTerragruntRunAllPlan(rootDir string, cli *terragruntCLI) error {
	err := runTerragruntCommand(rootDir, cli.runAllPlanArgs()...)
	if err != nil && isTerragruntSyntaxRejection(err) {
		cli.redesigned = !cli.redesigned
		err = runTerragruntCommand(rootDir, cli.runAllPlanArgs()...)
	}
	return err
}

func runTerragruntShowJSON(unitDir string, cli terragruntCLI) ([]byte, error) {
	return runTerragruntOutput(unitDir, cli.showJSONArgs()...)
}

// isTerragruntSyntaxRejection reports whether err is Terragrunt refusing the
// command spelling this tool passed — either the pre-0.73 `run-all` /
// `--terragrunt-`-prefixed flags on a Terragrunt that removed them (or is in
// strict mode), or the redesigned `run --all` / `--non-interactive` on a
// pre-0.73 one. runTerragruntRunAllPlan uses it to flip spelling and retry;
// loadTerragruntInfrastructure uses it, after that retry also failed, to
// degrade to the static scan instead of surfacing a fatal error. The fix
// then is "upgrade CloudCostTree / Terragrunt", not "fix your HCL".
//
// The match is on phrases Terragrunt itself emits for this, not just any
// message that happens to contain "run-all" — every error from
// runTerragruntCommand already carries the command's argument string in its
// prefix, so a loose check would swallow genuine config errors too.
func isTerragruntSyntaxRejection(err error) bool {
	msg := strings.ToLower(fullErrorText(err))
	phrases := []string{
		// pre-redesign spellings rejected by Terragrunt >= v0.73 / v1.x
		`unknown command "run-all"`,
		`unknown command: "run-all"`, // v1.x wording
		"unknown command 'run-all'",
		"no longer forwards unknown commands", // v1.x: "...unknown commands by default"
		"the run-all command is deprecated",   // strict mode
		"run-all has been removed",
		"run-all is no longer supported",
		"unknown flag: --terragrunt-non-interactive",
		"flag provided but not defined: -terragrunt-non-interactive", // v1.x wording
		"--terragrunt-non-interactive` flag has been removed",
		"--terragrunt-non-interactive flag has been removed",
		"--terragrunt-non-interactive is no longer supported",
		"flag `--terragrunt-non-interactive` is deprecated", // strict mode
		"flag --terragrunt-non-interactive is deprecated",
		// redesigned spellings rejected by a pre-v0.73 Terragrunt (the
		// flip-retry direction) — the top-level `run` command and the
		// unprefixed flag both postdate v0.73
		`unknown command "run"`,
		`unknown command: "run"`,
		"unknown flag: --non-interactive",
		"flag provided but not defined: -non-interactive",
		"flag provided but not defined: -all",
	}
	for _, p := range phrases {
		if strings.Contains(msg, p) {
			return true
		}
	}
	return false
}

// loadTerragruntInfrastructure is the entry point for a Terragrunt root
// directory. It always runs unit discovery first (needed for StackPath
// grouping either way), then tries the live path (accurate, requires the
// `terragrunt` binary plus working cloud credentials/backend access) and
// falls back to a static, credential-free HCL scan when that isn't
// possible — e.g. this is a bare modules catalog with no deployed `live/`
// stacks, or there's no network/credentials available.
func loadTerragruntInfrastructure(rootDir string) (model.Infrastructure, error) {
	return loadTerragruntInfrastructureMode(rootDir, false, "")
}

// loadTerragruntInfrastructureMode is loadTerragruntInfrastructure; offline
// skips the live plan and goes straight to the static scan (see
// LoadOptions.Offline).
func loadTerragruntInfrastructureMode(rootDir string, offline bool, repoRoot string) (model.Infrastructure, error) {
	units, planExcludes, err := discoverTerragruntTree(rootDir, true, offline)
	if err != nil {
		return model.Infrastructure{}, i18n.Errorf("could not walk the Terragrunt tree in %s: %w", rootDir, err)
	}
	if len(units) == 0 {
		return model.Infrastructure{}, i18n.Errorf("no runnable terragrunt.hcl found under %s (a unit's terragrunt.hcl sets terraform.source, or has .tf/.tofu files next to it)", rootDir)
	}

	var (
		resources []model.Resource
		mode      string
	)

	if _, _, err := ExplicitTFBinary(); err != nil {
		return model.Infrastructure{}, err
	}

	if offline {
		// Static scan, by request: nothing to warn about.
	} else if _, err := exec.LookPath("terragrunt"); err == nil {
		cli := detectTerragruntCLI()
		cli.excludeDirs = planExcludes
		planStart := time.Now()
		planErr := runTerragruntRunAllPlan(rootDir, &cli)
		switch {
		case planErr == nil:
			live, lerr := collectLiveTerragruntResources(units, cli, planStart)
			if lerr != nil {
				return model.Infrastructure{}, lerr
			}
			// `terragrunt run-all plan` can exit 0 while every unit's own
			// `show -json` read-back fails or yields nothing usable (an
			// unreadable plan file, an unsupported plan shape). Treating that
			// as a successful live run would surface a hard "no supported
			// resources" error a step later instead of the useful degraded
			// report — so fall through to the static scan, mirroring the
			// same "did the plan actually produce resources?" guard the Atmos
			// loader already applies to its per-pair results.
			if len(live) > 0 {
				resources = live
				mode = "live"
			} else {
				warnf("terragrunt run-all plan produced no resources for any unit (missing credentials/backend access?), falling back to static mode")
			}
		case isAWSAuthFailure(planErr):
			// The same credential-free retry plain Terraform gets
			// (retryPlanCredentialFree), so a unit's `data` lookups reach
			// the mock instead of sending the whole tree to the static
			// scan; only if that fails too does the static scan run.
			if live, retryErr := retryTerragruntCredentialFree(rootDir, units, cli); retryErr == nil {
				resources = live
				mode = "live"
				setCredentialFallbackNoticeFor(planErr)
			} else {
				planWithoutCredentials.Store(true)
				warnf("terragrunt plan couldn't authenticate to AWS; showing a credential-free static preview instead%s", debugDetail(retryErr))
			}
		case isTerragruntSyntaxRejection(planErr):
			// Both the version-appropriate spelling and the flipped retry
			// were rejected as CLI syntax — an unusual Terragrunt (strict
			// mode rejecting even the redesigned form, or a version far
			// outside the tested range). Falling back to the static scan
			// keeps the run useful.
			planWithoutCredentials.Store(true)
			warnf("this Terragrunt rejects both the redesigned ('run --all') and legacy ('run-all') command syntax CloudCostTree tries — falling back to static mode (credential-free preview). Upgrade CloudCostTree, or disable Terragrunt strict mode, for a live plan. Underlying error: %v", planErr)
		default:
			// A non-auth failure (an HCL syntax error in a unit, a broken
			// `terraform { source = ... }`, a backend-config typo) is a real
			// problem the static scan would only paper over with a silent
			// stderr warning — surface it, the same way the plain-.tf loader
			// only falls back on an auth failure and reports everything else.
			return model.Infrastructure{}, i18n.Errorf(
				"terragrunt run-all plan failed in %s: %w\n\n"+
					"This is not an AWS-credentials problem, so CloudCostTree did not fall back to its credential-free static scan (which would hide the underlying error). Fix the reported Terragrunt/Terraform error, or point CloudCostTree at a tree that parses cleanly",
				rootDir, planErr)
		}
	} else {
		warnf("'terragrunt' binary not found in PATH, falling back to static mode (no credentials/live plan)")
	}

	if mode == "" {
		resources, err = collectStaticTerragruntResourcesMode(units, offline, repoRoot)
		if err != nil {
			return model.Infrastructure{}, err
		}
	}

	if len(resources) == 0 {
		return model.Infrastructure{}, i18n.Errorf("%w found in any Terragrunt unit under %s", ErrNoSupportedResources, rootDir)
	}

	infra := model.Infrastructure{
		Name:      filepath.Base(strings.TrimRight(rootDir, string(filepath.Separator))),
		Provider:  inferTerraformProvider(resources),
		Resources: resources,
	}
	return finalizeInfrastructure(infra)
}

// collectLiveTerragruntResources loops over every discovered unit (in
// deterministic RelPath order) reading back the plan `runTerragruntRunAllPlan`
// already produced, feeding each unit's `show -json` output straight into
// the existing, unchanged buildTerraformInfrastructure (see parser.go) —
// Terragrunt's `show -json` emits the exact same schema as `terraform show
// -json` since Terragrunt only shells out to Terraform, so this pipeline is
// 100% reused, not reimplemented.
//
// since is when the plan started: the folder whose plan file was written
// from then on is the one Terragrunt ran Terraform in (see
// terragruntPlannedDir), and its .tf are read for what the plan JSON only
// lists the references of.
func collectLiveTerragruntResources(units []terragruntUnit, cli terragruntCLI, since time.Time) ([]model.Resource, error) {
	var all []model.Resource
	for _, unit := range units {
		data, err := runTerragruntShowJSON(unit.Dir, cli)
		if err != nil {
			warnf("unit %s: could not read the plan (%v), skipping", unit.RelPath, err)
			continue
		}

		unitInfra, err := buildTerraformInfrastructureInDir(data, terragruntPlannedDir(unit, since))
		if err != nil {
			warnf("unit %s: %v, skipping", unit.RelPath, err)
			continue
		}

		all = append(all, setStackPath(unitInfra.Resources, unit.RelPath)...)
	}
	return all, nil
}

// ---------------------------------------------------------------------------
// Static fallback: never invokes terraform/terragrunt. Reads each unit's
// terragrunt.hcl `inputs` (merged over its module's variables.tf defaults —
// the exact same "defaults, then explicit overrides win" pattern
// pkg/parser/cloudformation.go's resolveCFNParams already uses for CFN
// Parameters) and structurally scans that module's `resource` blocks.
// ---------------------------------------------------------------------------

func collectStaticTerragruntResources(units []terragruntUnit) ([]model.Resource, error) {
	return collectStaticTerragruntResourcesMode(units, false, "")
}

// collectStaticTerragruntResourcesMode is collectStaticTerragruntResources.
// strict (the offline mode) makes a unit it can't read an error instead
// of a skipped warning, so a broken unit never reads as $0; a unit with
// nothing priceable is still skipped. repoRoot: see TerragruntUnitModules.
func collectStaticTerragruntResourcesMode(units []terragruntUnit, strict bool, repoRoot string) ([]model.Resource, error) {
	var all []model.Resource
	skip := func(unit terragruntUnit, why error) error {
		if strict {
			return i18n.Errorf("unit %s: %v", unit.RelPath, why)
		}
		warnf("unit %s: %v, skipping", unit.RelPath, why)
		return nil
	}
	for _, unit := range units {
		hclPath := filepath.Join(unit.Dir, "terragrunt.hcl")
		cfg, err := readTerragruntUnitConfig(hclPath, repoRoot)
		if err != nil {
			if err := skip(unit, i18n.Errorf("could not read terragrunt.hcl (%v)", err)); err != nil {
				return nil, err
			}
			continue
		}
		moduleDir, problem := terragruntUnitModule(unit.Dir, cfg)
		if problem != "" {
			if err := skip(unit, i18n.Errorf("%s", problem)); err != nil {
				return nil, err
			}
			continue
		}
		layers := terragruntUnitLayers(unit.Dir, moduleDir, cfg)
		defaults, err := loadLayerVariableDefaults(layers)
		if err != nil {
			if err := skip(unit, i18n.Errorf("could not read module %s (%v)", moduleDir, err)); err != nil {
				return nil, err
			}
			continue
		}

		vars := mergeTerragruntInputs(defaults, cfg.Inputs)

		scanned, err := scanModuleTreeStatic(layers, vars, strict, "", 0)
		if err != nil {
			if err := skip(unit, i18n.Errorf("could not read module %s (%v)", moduleDir, err)); err != nil {
				return nil, err
			}
			continue
		}
		if len(scanned) == 0 {
			warnf("unit %s: no supported resources found in module %s, skipping", unit.RelPath, moduleDir)
			continue
		}

		resources := buildResourceTree(scanned, nil, nil)
		all = append(all, setStackPath(resources, unit.RelPath)...)
	}
	return all, nil
}

// resolveTerragruntUnitConfig reads one unit's terragrunt.hcl and returns its
// `terraform { source = ... }` literal plus every literal key of its
// top-level `inputs = { ... }` attribute. Any inputs value that isn't a
// plain literal (a `dependency.x.outputs.y` reference, a `local.x`, a
// function call, ...) is silently omitted — exactly mirroring
// resolveCFNValue's "leave any other intrinsic unresolved" behavior in
// pkg/parser/cloudformation.go.
func resolveTerragruntUnitConfig(path string) (source string, inputs map[string]interface{}, err error) {
	cfg, err := readTerragruntUnitConfig(path, "")
	if err != nil {
		return "", nil, err
	}
	return cfg.Source, cfg.Inputs, nil
}

// terragruntUnitConfig is what the static scan reads from a unit's
// terragrunt.hcl.
type terragruntUnitConfig struct {
	Source     string // terraform.source, evaluated ("" when Unresolved)
	HasSource  bool   // the terraform block sets source at all
	Unresolved bool   // ... but not to anything evaluable here
	Inputs     map[string]interface{}
}

// readTerragruntUnitConfig reads path (a terragrunt.hcl). The source may
// use get_terragrunt_dir(), get_repo_root() (repoRoot, or the directory
// above holding .git), get_path_to_repo_root(), find_in_parent_folders()
// and dirname(): "${get_repo_root()}/modules/vpc" is as common as a
// relative path. Locals, includes and other functions are not evaluated.
func readTerragruntUnitConfig(path, repoRoot string) (terragruntUnitConfig, error) {
	cfg := terragruntUnitConfig{Inputs: map[string]interface{}{}}
	src, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}

	f, diags := hclsyntax.ParseConfig(src, path, hcl.InitialPos)
	if diags.HasErrors() {
		return cfg, diags
	}
	body, ok := f.Body.(*hclsyntax.Body)
	if !ok {
		return cfg, i18n.Errorf("terragrunt.hcl: unexpected body type")
	}

	for _, block := range body.Blocks {
		if block.Type != "terraform" {
			continue
		}
		attr, ok := block.Body.Attributes["source"]
		if !ok {
			continue
		}
		cfg.HasSource = true
		if s, ok := literalStringValue(attr.Expr); ok {
			cfg.Source = s
		} else if s, ok := evalTerragruntString(attr.Expr, filepath.Dir(path), repoRoot); ok {
			cfg.Source = s
		} else {
			cfg.Unresolved = true
		}
	}
	if attr, ok := body.Attributes["inputs"]; ok {
		for k, v := range literalObjectValues(attr.Expr) {
			cfg.Inputs[k] = v
		}
	}
	return cfg, nil
}

// evalTerragruntString evaluates expr with the path functions Terragrunt
// sources use (see readTerragruntUnitConfig); false when it uses anything
// else or doesn't come out a string.
func evalTerragruntString(expr hclsyntax.Expression, unitDir, repoRoot string) (string, bool) {
	unitDir, _ = filepath.Abs(unitDir)
	root := func() (string, error) {
		if repoRoot != "" {
			return filepath.Abs(repoRoot)
		}
		for d := unitDir; ; d = filepath.Dir(d) {
			if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
				return d, nil
			}
			if filepath.Dir(d) == d {
				return "", i18n.Errorf("no .git above %s", unitDir)
			}
		}
	}
	noArgs := func(f func() (string, error)) function.Function {
		return function.New(&function.Spec{
			Type: function.StaticReturnType(cty.String),
			Impl: func([]cty.Value, cty.Type) (cty.Value, error) {
				s, err := f()
				if err != nil {
					return cty.NilVal, err
				}
				return cty.StringVal(filepath.ToSlash(s)), nil
			},
		})
	}
	ctx := &hcl.EvalContext{Functions: map[string]function.Function{
		"get_terragrunt_dir": noArgs(func() (string, error) { return unitDir, nil }),
		"get_repo_root":      noArgs(root),
		"get_path_to_repo_root": noArgs(func() (string, error) {
			r, err := root()
			if err != nil {
				return "", err
			}
			return filepath.Rel(unitDir, r)
		}),
		"dirname": function.New(&function.Spec{
			Params: []function.Parameter{{Name: "path", Type: cty.String}},
			Type:   function.StaticReturnType(cty.String),
			Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
				return cty.StringVal(filepath.ToSlash(filepath.Dir(filepath.FromSlash(args[0].AsString())))), nil
			},
		}),
		"find_in_parent_folders": function.New(&function.Spec{
			VarParam: &function.Parameter{Name: "args", Type: cty.String},
			Type:     function.StaticReturnType(cty.String),
			Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
				name := "terragrunt.hcl"
				if len(args) > 0 {
					name = args[0].AsString()
				}
				for d := filepath.Dir(unitDir); ; d = filepath.Dir(d) {
					p := filepath.Join(d, filepath.FromSlash(name))
					if _, err := os.Stat(p); err == nil {
						return cty.StringVal(filepath.ToSlash(p)), nil
					}
					if filepath.Dir(d) == d {
						break
					}
				}
				if len(args) > 1 {
					return args[1], nil
				}
				return cty.NilVal, i18n.Errorf("%s not found above %s", name, unitDir)
			},
		}),
	}}
	v, diags := expr.Value(ctx)
	if diags.HasErrors() || v.IsNull() || !v.IsKnown() || v.Type() != cty.String {
		return "", false
	}
	return filepath.FromSlash(v.AsString()), true
}

// isLocalModuleSource reports whether a Terraform/Terragrunt module `source`
// string is a plain local relative/absolute filesystem path, as opposed to a
// remote source this tool can't fetch without shelling out to
// terraform/terragrunt itself: a go-getter-style forced protocol
// ("git::...", "hg::...", "s3::..."), an http(s) URL, or a registry
// shorthand — none of those use a bare "." / "/" prefix the way a local path
// does. A local path may still carry Terragrunt's "//" subdirectory marker
// ("../../modules//vpc": copy modules/, use vpc/), which names the same
// directory as "../../modules/vpc" (filepath.Clean folds the "//").
func isLocalModuleSource(source string) bool {
	if source == "" {
		return false
	}
	if strings.Contains(source, "::") || strings.HasPrefix(source, "//") {
		return false
	}
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		return false
	}
	return strings.HasPrefix(source, ".") || strings.HasPrefix(source, "/") || filepath.IsAbs(source)
}

// loadModuleVariableDefaults structurally scans every *.tf file directly
// inside moduleDir for `variable "x" { default = <literal> }` blocks,
// returning the literal defaults found (a variable with no default, or
// whose default isn't a plain literal, is simply absent from the result —
// scanModuleResourcesStaticMode then has no value for it unless terragrunt.hcl's
// own `inputs` supplies one).
func loadModuleVariableDefaults(moduleDir string) (map[string]interface{}, error) {
	return loadLayerVariableDefaults(singleLayer(moduleDir))
}

// loadLayerVariableDefaults is loadModuleVariableDefaults over the files a
// moduleLayers reads.
func loadLayerVariableDefaults(layers moduleLayers) (map[string]interface{}, error) {
	files, err := layers.sourceFiles()
	if err != nil {
		return nil, err
	}

	defaults := map[string]interface{}{}
	for _, file := range files {
		body, err := parseHCLBody(file)
		if err != nil {
			continue
		}
		for _, block := range body.Blocks {
			if block.Type != "variable" || len(block.Labels) != 1 {
				continue
			}
			attr, ok := block.Body.Attributes["default"]
			if !ok {
				continue
			}
			if v, ok := literalGoValue(attr.Expr); ok {
				defaults[block.Labels[0]] = v
			}
		}
	}
	return defaults, nil
}

// mergeTerragruntInputs merges a module's variable defaults with a unit's
// explicit terragrunt.hcl `inputs`, inputs winning — a direct port of
// resolveCFNParams' "defaults first, explicit override wins" pattern
// (pkg/parser/cloudformation.go), not a new merge strategy.
func mergeTerragruntInputs(defaults, inputs map[string]interface{}) map[string]interface{} {
	merged := make(map[string]interface{}, len(defaults)+len(inputs))
	for k, v := range defaults {
		merged[k] = v
	}
	for k, v := range inputs {
		merged[k] = v
	}
	return merged
}

// scanModuleResourcesStaticMode structurally scans every *.tf file directly
// inside moduleDir for `resource "aws_x" "name" { ... }` blocks, resolving
// each attribute convertTerraformResource already knows how to read
// (instance_type, size/volume_size, type/volume_type, region, ...) either as
// a literal or as a `var.<name>` reference against vars. Anything else (a
// reference to another resource, a function call, a for_each/count
// expression) is left absent from that resource's Values, exactly the same
// "leave unresolved" degradation used throughout this tool's other static
// readers. The result is a synthetic []terraformResource fed straight into
// the existing convertTerraformResource/buildResourceTree (see parser.go),
// reusing the entire resource-type-mapping switch instead of duplicating it.
//
// strict makes a file that doesn't parse an error instead of a file
// skipped.
func scanModuleResourcesStaticMode(moduleDir string, vars map[string]interface{}, strict bool) ([]terraformResource, error) {
	return scanModuleTreeStatic(singleLayer(moduleDir), vars, strict, "", 0)
}

// maxStaticModuleDepth bounds how deep scanModuleTreeStatic follows local
// module calls (a cycle of local modules is a Terraform error anyway).
const maxStaticModuleDepth = 10

// scanModuleTreeStatic is scanModuleResourcesStaticMode for the module the
// layers make up (see moduleLayers), called as prefix ("module.a.module.b." or "" for the top).
// Local module calls (source "./x" or "../x") are followed, each with its
// arguments resolved like resource attributes (a literal, or var.x of the
// caller) over the child's own variable defaults; a remote module call is
// not (it isn't in the tree). count/for_each on a module call are not
// evaluated: the module counts once. The same resource address in two
// files is a Terraform error ("Duplicate resource configuration"): strict
// reports it, otherwise it counts once, with a warning.
func scanModuleTreeStatic(layers moduleLayers, vars map[string]interface{}, strict bool, prefix string, depth int) ([]terraformResource, error) {
	files, err := layers.sourceFiles()
	if err != nil {
		return nil, err
	}

	var resources []terraformResource
	declaredIn := map[string]string{}
	for _, file := range files {
		body, err := parseHCLBody(file)
		if err != nil {
			if strict {
				return nil, err
			}
			continue
		}
		for _, block := range body.Blocks {
			if block.Type == "module" && len(block.Labels) == 1 && depth < maxStaticModuleDepth {
				child, err := scanStaticModuleCall(layers, block, vars, strict, prefix, depth)
				if err != nil {
					return nil, err
				}
				resources = append(resources, child...)
				continue
			}
			if block.Type != "resource" || len(block.Labels) != 2 {
				continue
			}
			resType, resName := block.Labels[0], block.Labels[1]
			if !strings.HasPrefix(resType, "aws_") {
				continue
			}

			values := map[string]interface{}{}
			for attrName, attr := range block.Body.Attributes {
				if v, ok := resolveAttrValue(attr.Expr, vars); ok {
					values[attrName] = v
				} else if attrName == "internal" {
					// Not the same as leaving it out: see
					// terraformPublicIPv4Count.
					values[attrName] = unknownValue
				}
			}

			address := prefix + resType + "." + resName
			if first, dup := declaredIn[address]; dup {
				if strict {
					return nil, i18n.Errorf("%s is declared twice (%s and %s)", address, first, file)
				}
				warnf("%s is declared twice (%s and %s), counting it once", address, first, file)
				continue
			}
			declaredIn[address] = file

			resources = append(resources, terraformResource{
				Address: address,
				Type:    resType,
				Name:    resName,
				Values:  values,
			})
		}
	}
	return resources, nil
}

// scanStaticModuleCall scans the module a `module "name" {}` block in
// caller calls, when its source is a local path.
func scanStaticModuleCall(caller moduleLayers, block *hclsyntax.Block, callerVars map[string]interface{}, strict bool, prefix string, depth int) ([]terraformResource, error) {
	attr, ok := block.Body.Attributes["source"]
	if !ok {
		return nil, nil
	}
	source, ok := literalStringValue(attr.Expr)
	if !ok || !(strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../")) {
		return nil, nil
	}
	child := caller.child(source)
	defaults, err := loadLayerVariableDefaults(child)
	if err != nil {
		if strict {
			return nil, i18n.Errorf("module %q: %w", block.Labels[0], err)
		}
		return nil, nil
	}
	args := map[string]interface{}{}
	for name, a := range block.Body.Attributes {
		switch name {
		case "source", "version", "count", "for_each", "providers", "depends_on":
			continue
		}
		if v, ok := resolveAttrValue(a.Expr, callerVars); ok {
			args[name] = v
		}
	}
	return scanModuleTreeStatic(child, mergeTerragruntInputs(defaults, args), strict, prefix+"module."+block.Labels[0]+".", depth+1)
}

// resolveAttrValue resolves one resource-block attribute expression to a Go
// value convertTerraformResource can read: either a plain literal, or a
// `var.<name>` reference looked up in vars. Anything else (a reference to
// another resource/data source, a function call, an indexed/for
// expression) reports ok=false rather than guessing.
func resolveAttrValue(expr hclsyntax.Expression, vars map[string]interface{}) (interface{}, bool) {
	if v, ok := literalGoValue(expr); ok {
		return v, true
	}

	trav, ok := expr.(*hclsyntax.ScopeTraversalExpr)
	if !ok || len(trav.Traversal) != 2 {
		return nil, false
	}
	root, ok := trav.Traversal[0].(hcl.TraverseRoot)
	if !ok || root.Name != "var" {
		return nil, false
	}
	attr, ok := trav.Traversal[1].(hcl.TraverseAttr)
	if !ok {
		return nil, false
	}
	v, ok := vars[attr.Name]
	return v, ok
}

// ---------------------------------------------------------------------------
// Small HCL helpers shared by both the unit-discovery and static-fallback
// scans above — all structural/literal-only, deliberately not evaluating
// any Terragrunt/Terraform function or variable reference beyond the plain
// `var.<name>` case resolveAttrValue itself special-cases.
// ---------------------------------------------------------------------------

func parseHCLBody(path string) (*hclsyntax.Body, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, diags := hclsyntax.ParseConfig(src, path, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, diags
	}
	body, ok := f.Body.(*hclsyntax.Body)
	if !ok {
		return nil, i18n.Errorf("%s: unexpected body type", path)
	}
	return body, nil
}

func literalStringValue(expr hclsyntax.Expression) (string, bool) {
	v, ok := literalGoValue(expr)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func literalStringListValues(expr hclsyntax.Expression) []string {
	list, ok := expr.(*hclsyntax.TupleConsExpr)
	if !ok {
		return nil
	}
	var out []string
	for _, item := range list.Exprs {
		if s, ok := literalStringValue(item); ok {
			out = append(out, s)
		}
	}
	return out
}

// literalObjectValues reads a `{ key = value, ... }` object constructor
// expression (as used by terragrunt.hcl's `inputs` attribute) into a plain
// Go map, one entry per key whose value is itself a plain literal — any
// other value (a reference, a function call, a nested object/list) is
// simply omitted, left for the caller to treat as "not statically known".
func literalObjectValues(expr hclsyntax.Expression) map[string]interface{} {
	obj, ok := expr.(*hclsyntax.ObjectConsExpr)
	if !ok {
		return nil
	}

	values := make(map[string]interface{}, len(obj.Items))
	for _, item := range obj.Items {
		keyVal, diags := item.KeyExpr.Value(nil)
		if diags.HasErrors() || keyVal.Type() != cty.String {
			continue
		}
		if v, ok := literalGoValue(item.ValueExpr); ok {
			values[keyVal.AsString()] = v
		}
	}
	return values
}

// literalGoValue evaluates expr with a nil EvalContext — which only
// succeeds when expr is a plain literal (a quoted string, number, or bool
// with no interpolation, variable reference, or function call) — and
// converts the result to the same Go types encoding/json would produce
// (string, float64, bool), so it can flow into terraformResource.Values
// exactly like a value read from a real `terraform show -json` plan.
func literalGoValue(expr hclsyntax.Expression) (interface{}, bool) {
	v, diags := expr.Value(nil)
	if diags.HasErrors() || v.IsNull() || !v.IsKnown() {
		return nil, false
	}

	switch v.Type() {
	case cty.String:
		return v.AsString(), true
	case cty.Bool:
		return v.True(), true
	case cty.Number:
		f, _ := v.AsBigFloat().Float64()
		return f, true
	default:
		return nil, false
	}
}
