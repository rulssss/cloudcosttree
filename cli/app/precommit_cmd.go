package app

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
	"github.com/rulssss/cloudcosttree/cli/pkg/precommit"
	"github.com/rulssss/cloudcosttree/cli/pkg/priceoverrides"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
	"github.com/rulssss/cloudcosttree/cli/pkg/usagefile"
)

func printPrecommitUsage() {
	writeHelp(os.Stdout, `{B}precommit{R} - price what a commit changes, for a pre-commit hook.

Run by the "cloudcosttree" hook of pre-commit (https://pre-commit.com) with
the staged files it matched. Finds the Terraform/OpenTofu root modules,
Terragrunt units and Atmos roots those files belong to (a changed module is
traced to the roots that use it), prices the staged version of each, and
compares it with the last commit. Fails the commit only when a cap you set
is exceeded.

By default it runs offline: no cloud credentials, no remote state, no state
lock, and nothing written to your working tree. Terraform/OpenTofu is
planned in a temporary copy of the staged files with a local backend and
throwaway provider credentials; Terragrunt and Atmos use the static scan.
Providers are cached in ~/.cloudcosttree/tf-plugin-cache (or your own
TF_PLUGIN_CACHE_DIR): the first run downloads them, later runs take a few
seconds per root.

{B}Usage:{R}
	cloudcosttree precommit [options] [files...]

	With no files (or with --all-files), every root in the repository is
	priced. In pre-commit's pre-push stage (PRE_COMMIT_FROM_REF and
	PRE_COMMIT_TO_REF set) the pushed commits are priced against where they
	branched from the remote branch (their merge base), instead of the
	staged files against the last commit.

{B}Options:{R}
	-h, --help             Show this help and exit
	--max-monthly-cost <n> Fail if a changed root costs more than $<n>/month
	--max-monthly-increase <n|n%>
	                       Fail if the commit adds more than $<n>/month (or
	                       <n>% of the previous cost) to a root (CloudCostTree
	                       Roots; on Free the increase is shown, not enforced)
	--all-files            Price every root, not only those the files touch
	--any-format           Also price changed files that aren't Terraform,
	                       Terragrunt or Atmos (CloudFormation, Pulumi,
	                       this tool's YAML/JSON), when they're recognized
	--no-diff              Don't compare with the last commit
	--live                 Plan with your own credentials and backend instead
	                       of offline (slower; takes the state lock; not for
	                       pre-push)
	--strict               Fail when a root can't be priced (by default it
	                       is reported and the commit goes on)
	--hook                 Set by the hook definition: the files deleted by
	                       the commit count too (pre-commit never passes
	                       them), and no files means nothing to price
	--usage <path>         Real per-resource traffic overlay (see "usage --help")
	--price-overrides <path>
	                       Flat % negotiated/EDP discount per resource type
	-prices <path>         AWS price catalog in JSON (default: data/prices.json)

{B}Exit codes:{R}
	0   Priced, or nothing to price, and no cap exceeded
	1   A cap was exceeded, a root couldn't be priced with --strict, or
	    the run itself failed (not a Git repository, no price catalog,
	    a bad --usage/--price-overrides file, ...)

{=}{B}.pre-commit-config.yaml:{R}
{=}	repos:
{=}	  - repo: https://github.com/rulssss/cloudcosttree
{=}	    rev: vX.Y.Z
{=}	    hooks:
{=}	      - id: cloudcosttree          # builds from source (Free)
{=}	        args: [--max-monthly-cost=5000]
{=}	      # or: - id: cloudcosttree-system   # uses the installed binary

{B}Examples:{R}
	cloudcosttree precommit stacks/app/main.tf
	cloudcosttree precommit --all-files --max-monthly-cost 5000
	cloudcosttree precommit --max-monthly-increase 200 modules/vpc/main.tf
`)
}

func parsePrecommitCLI(args []string) (cfg cliConfig, ok bool) {
	if hasHelpFlag(args) {
		printPrecommitUsage()
		return cliConfig{mode: modeHelp}, true
	}
	cfg = cliConfig{mode: modePrecommit, pricesPath: cost.DefaultPricesPath()}

	value := func(rest []string, i *int, name string) (string, bool) {
		*i++
		if *i >= len(rest) {
			printError("%s needs a value", name)
			return "", false
		}
		return rest[*i], true
	}

	// Every option takes one or two dashes, with its value after a space
	// or "=" (pre-commit configs usually write args: [--flag=value]).
	rest := make([]string, len(args))
	for i, a := range args {
		if strings.HasPrefix(a, "--") && a != "--" {
			a = a[1:]
		}
		rest[i] = a
	}
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		switch {
		case arg == "-max-monthly-cost":
			raw, ok := value(rest, &i, "--max-monthly-cost")
			if !ok {
				return cliConfig{}, false
			}
			if cfg.maxMonthlyCost, ok = parseMaxMonthlyCostValue(raw); !ok {
				return cliConfig{}, false
			}
			cfg.maxMonthlyCostSet = true
		case strings.HasPrefix(arg, "-max-monthly-cost="):
			v, ok := parseMaxMonthlyCostValue(strings.TrimPrefix(arg, "-max-monthly-cost="))
			if !ok {
				return cliConfig{}, false
			}
			cfg.maxMonthlyCost, cfg.maxMonthlyCostSet = v, true
		case arg == "-max-monthly-increase":
			raw, ok := value(rest, &i, "--max-monthly-increase")
			if !ok {
				return cliConfig{}, false
			}
			if cfg.maxMonthlyIncrease, ok = parseMaxMonthlyIncreaseValue(raw); !ok {
				return cliConfig{}, false
			}
			cfg.maxMonthlyIncreaseSet = true
		case strings.HasPrefix(arg, "-max-monthly-increase="):
			v, ok := parseMaxMonthlyIncreaseValue(strings.TrimPrefix(arg, "-max-monthly-increase="))
			if !ok {
				return cliConfig{}, false
			}
			cfg.maxMonthlyIncrease, cfg.maxMonthlyIncreaseSet = v, true
		case arg == "-all-files":
			cfg.precommitAllFiles = true
		case arg == "-any-format":
			cfg.precommitAnyFormat = true
		case arg == "-no-diff":
			cfg.precommitNoDiff = true
		case arg == "-live":
			cfg.precommitLive = true
		case arg == "-strict":
			cfg.precommitStrict = true
		case arg == "-hook":
			cfg.precommitHook = true
		case arg == "-usage":
			v, ok := value(rest, &i, "--usage")
			if !ok {
				return cliConfig{}, false
			}
			cfg.usagePath = v
		case strings.HasPrefix(arg, "-usage="):
			cfg.usagePath = strings.TrimPrefix(arg, "-usage=")
		case arg == "-price-overrides":
			v, ok := value(rest, &i, "--price-overrides")
			if !ok {
				return cliConfig{}, false
			}
			cfg.priceOverridesPath = v
		case strings.HasPrefix(arg, "-price-overrides="):
			cfg.priceOverridesPath = strings.TrimPrefix(arg, "-price-overrides=")
		case arg == "-prices":
			v, ok := value(rest, &i, "-prices")
			if !ok {
				return cliConfig{}, false
			}
			cfg.pricesPath = v
		case strings.HasPrefix(arg, "-prices="):
			cfg.pricesPath = strings.TrimPrefix(arg, "-prices=")
		case arg == "--":
			cfg.precommitFiles = append(cfg.precommitFiles, rest[i+1:]...)
			i = len(rest)
		case strings.HasPrefix(arg, "-"):
			printError("unknown option %q for precommit", arg)
			printPrecommitUsage()
			return cliConfig{}, false
		default:
			cfg.precommitFiles = append(cfg.precommitFiles, arg)
		}
	}
	return cfg, true
}

// precommitResult is one root priced at one version (staged or HEAD).
type precommitResult struct {
	totals  budget.Totals
	missing bool  // no infrastructure at this version: $0
	err     error // couldn't be priced
	// standInAZRegions: regions whose Availability Zone list was the
	// offline plan's stand-in (parser.StandInData).
	standInAZRegions []string
	leftOut          []string // parser.TakeSAMNotice, TakeLoopNotice
}

// precommitRefreshPrices is autoRefreshPriceCatalogIfStale; tests replace
// it so they never download into the repository's catalog.
var precommitRefreshPrices = autoRefreshPriceCatalogIfStale

func runPrecommit(cfg cliConfig) {
	os.Exit(precommitRun(cfg))
}

// precommitRun is runPrecommit without the exit, for tests.
func precommitRun(cfg cliConfig) int {
	cwd, err := os.Getwd()
	if err != nil {
		printError("%v", err)
		return 1
	}
	repo, err := precommit.RepoRoot(cwd)
	if err != nil {
		printError("%v", err)
		return 1
	}

	tmp, err := os.MkdirTemp("", "cloudcosttree-precommit-")
	if err != nil {
		printError("could not create a temporary directory: %v", err)
		return 1
	}
	defer os.RemoveAll(tmp)
	interrupted, stop := watchInterrupt()
	defer stop()

	// pre-push (and `pre-commit run --from-ref A --to-ref B`): pre-commit
	// names the pushed range; price its end against where it branched off.
	// Otherwise the staged files against the last commit.
	fromRef, toRef := os.Getenv("PRE_COMMIT_FROM_REF"), os.Getenv("PRE_COMMIT_TO_REF")
	pushRange := fromRef != "" && toRef != ""
	if pushRange && cfg.precommitLive {
		printError("--live prices your working tree, not the commits being pushed (PRE_COMMIT_FROM_REF/PRE_COMMIT_TO_REF are set): run the pre-push hook without --live")
		return 1
	}

	// The previous commit: HEAD, or for a pushed range where it branched
	// off (pre-commit picks the range's files from that merge base too).
	baseRef := "HEAD"
	if pushRange {
		for _, ref := range []string{fromRef, toRef} {
			if !precommit.HasCommit(repo, ref) {
				printError("PRE_COMMIT_FROM_REF/PRE_COMMIT_TO_REF: %q is not a commit in this repository", ref)
				return 1
			}
		}
		if baseRef, err = precommit.MergeBase(repo, fromRef, toRef); err != nil {
			printError("%v", err)
			return 1
		}
	}

	// The changed files. The hook also counts the files the commit
	// deletes, which pre-commit never passes (deleting a .tfvars or a
	// module file changes a cost too); with nothing left there is nothing
	// to price, and that is decided before copying anything (the hook runs
	// on every commit).
	files := make([]string, 0, len(cfg.precommitFiles))
	for _, f := range cfg.precommitFiles {
		files = append(files, repoRelative(repo, cwd, f))
	}
	if cfg.precommitHook && !cfg.precommitAllFiles {
		from, to := "", ""
		if pushRange {
			from, to = baseRef, toRef
		}
		deleted, err := precommit.DeletedFiles(repo, from, to)
		if err != nil {
			printError("%v", err)
			return 1
		}
		for _, f := range deleted {
			if precommit.Candidate(f, cfg.precommitAnyFormat) {
				files = append(files, f)
			}
		}
		if len(files) == 0 {
			return 0
		}
	}

	current := filepath.Join(tmp, "staged")
	if pushRange {
		if err := os.MkdirAll(current, 0o755); err != nil {
			printError("could not create a temporary directory: %v", err)
			return 1
		}
		if err := precommit.ExportCommit(repo, toRef, current); err != nil {
			printError("%v", err)
			return 1
		}
	} else if err := precommit.CheckoutIndex(repo, current); err != nil {
		printError("%v", err)
		return 1
	}

	// Before the first commit an empty tree: every root is new, at $0.
	baseline := ""
	if !cfg.precommitNoDiff {
		baseline = filepath.Join(tmp, "head")
		if err := os.MkdirAll(baseline, 0o755); err != nil {
			printError("could not create a temporary directory: %v", err)
			return 1
		}
		if precommit.HasCommit(repo, baseRef) {
			if err := precommit.ExportCommit(repo, baseRef, baseline); err != nil {
				printError("%v", err)
				return 1
			}
		}
	}

	idx, err := precommit.Scan(current)
	if err != nil {
		printError("could not read the staged files: %v", err)
		return 1
	}

	var roots []precommit.Root
	if cfg.precommitAllFiles || (len(files) == 0 && !cfg.precommitHook) {
		roots = idx.AllRoots()
	} else {
		var skipped []precommit.Skipped
		roots, skipped = idx.RootsForFiles(files, precommit.Options{AnyFormat: cfg.precommitAnyFormat, BaseTree: baseline})
		for _, sk := range skipped {
			if sk.Reason != "" {
				printNotice(os.Stderr, "note", "%s: not priced: %s.", sk.File, sk.Reason)
			}
		}
	}
	if len(roots) == 0 {
		fmt.Println(i18n.T("cloudcosttree: no infrastructure in these changes to price."))
		return 0
	}

	cfg.pricesPath = precommitRefreshPrices(cfg.pricesPath)
	// The catalog, --usage and --price-overrides are shared by every root:
	// one that can't be read would leave every root unpriced and no cap
	// checked, so the run fails instead. (A root's own pricing error, a
	// region the catalog lacks, stays that root's.)
	if err := precommitPreflight(cfg); err != nil {
		printError("%v", err)
		return 1
	}
	if cfg.precommitLive {
		defaultPluginCache()
	}
	increaseEnforced := cfg.maxMonthlyIncreaseSet && baseline != "" && edition.Current().Governance().IncreaseCap()

	var (
		failed     []string
		unpriced   int
		sumCur     float64
		sumBase    float64
		compared   = baseline != ""
		deltaKnown = compared
		violations []policy.Violation
		// roots whose offline plan used the stand-in AZ list
		standInAZRoots []string
	)
	for _, root := range roots {
		if interrupted() {
			fmt.Println(i18n.T("cloudcosttree: interrupted."))
			return 130
		}
		opts := parser.LoadOptions{Offline: !cfg.precommitLive, Kind: loadKind(root.Kind), RepoRoot: current}
		curPath := filepath.Join(current, filepath.FromSlash(root.Path))
		if cfg.precommitLive {
			// The working tree is the staged tree while pre-commit runs
			// (it stashes everything unstaged), and only there do the
			// real .terraform and backend configuration live.
			curPath = filepath.Join(repo, filepath.FromSlash(root.Path))
			opts.RepoRoot = repo
		}
		cur := pricePrecommitRoot(cfg, root, curPath, opts)

		if interrupted() {
			fmt.Println(i18n.T("cloudcosttree: interrupted."))
			return 130
		}
		var base precommitResult
		if compared {
			// Offline even with --live: the copy of the last commit has no
			// initialized backend (an init there would need your
			// -backend-config and take the state lock again).
			baseOpts := parser.LoadOptions{Offline: true, Kind: opts.Kind, RepoRoot: baseline}
			base = pricePrecommitRoot(cfg, root, filepath.Join(baseline, filepath.FromSlash(root.Path)), baseOpts)
		}

		printPrecommitLine(root, cur, base, compared)
		for _, notice := range cur.leftOut {
			if notice != "" {
				printNotice(os.Stderr, "note", "%s: %s", root.Path, notice)
			}
		}
		if len(cur.standInAZRegions) > 0 {
			standInAZRoots = append(standInAZRoots, root.Path)
		}

		if cur.err != nil {
			failed = append(failed, root.Path)
			continue
		}
		if cur.totals.SomeUnpriced {
			unpriced++
		}
		sumCur += cur.totals.Monthly
		if compared {
			if base.err != nil {
				deltaKnown = false
			}
			sumBase += base.totals.Monthly
		}

		if cfg.maxMonthlyCostSet && !cur.missing {
			if v := budget.CheckTotal(cfg.maxMonthlyCost, cur.totals); v != nil {
				v.ResourceName = root.Path
				violations = append(violations, *v)
			}
		}
		if increaseEnforced && base.err != nil {
			printNotice(os.Stderr, "note", "%s: --max-monthly-increase can't be checked, the last commit couldn't be priced (%s).", root.Path, firstLine(base.err))
			if cfg.precommitStrict {
				failed = append(failed, i18n.T("%s (last commit)", root.Path))
			}
		}
		if increaseEnforced && base.err == nil {
			v, note := budget.CheckIncrease(cfg.maxMonthlyIncrease, base.totals, cur.totals)
			if note != "" {
				printNotice(os.Stderr, "note", "%s: %s", root.Path, note)
			}
			if v != nil {
				v.ResourceName = root.Path
				violations = append(violations, *v)
			}
		}
	}

	if interrupted() {
		// The last root's plan was stopped: its result means nothing.
		fmt.Println(i18n.T("cloudcosttree: interrupted."))
		return 130
	}

	if len(roots) > 1 {
		line := "  " + textwidth.PadRight(i18n.T("total"), 40) + " " + fmt.Sprint(monthlyUSD(sumCur))
		if deltaKnown {
			line += "   " + deltaUSD(sumCur-sumBase)
		}
		fmt.Println(line)
	}
	if unpriced > 0 {
		fmt.Println(i18n.T("  Some resources couldn't be priced and aren't in these totals: run cloudcosttree on the root for details."))
	}
	if len(standInAZRoots) > 0 {
		// Planned without credentials (offline, or --live falling back),
		// an Availability Zone list is the region's default one, not
		// necessarily the account's: say so wherever a count may rest on
		// it.
		fmt.Println(i18n.T("  Availability Zones in %s: the region's default list (planned without AWS credentials); your account may list a different set (--live with credentials uses yours).", strings.Join(standInAZRoots, ", ")))
	}
	if cfg.maxMonthlyIncreaseSet && cfg.precommitNoDiff {
		printNotice(os.Stderr, "note", "--max-monthly-increase judges the change against the last commit, so --no-diff leaves nothing to check.")
	}

	code := 0
	for _, v := range violations {
		fmt.Printf("✗ %s: %s\n", v.ResourceName, i18n.Tr(v.Detail))
		code = 1
	}
	if len(failed) > 0 {
		if cfg.precommitStrict {
			fmt.Println(i18n.T("✗ %d root(s) couldn't be priced (--strict): %s", len(failed), strings.Join(failed, ", ")))
			code = 1
		} else {
			fmt.Println(i18n.T("  %d root(s) couldn't be priced; the commit goes on (use --strict to block).", len(failed)))
		}
	}
	return code
}

// precommitPreflight reads the inputs every root is priced with.
func precommitPreflight(cfg cliConfig) error {
	if _, err := cost.LoadPriceCatalogsForRegions(cfg.pricesPath, nil, "us-east-1"); err != nil {
		return i18n.Errorf("could not load the price catalog: %w", err)
	}
	if cfg.usagePath != "" {
		file, err := usagefile.Load(cfg.usagePath)
		if err != nil {
			return i18n.Errorf("could not load usage file: %w", err)
		}
		// Only the misspelled fields: an entry may well belong to a root
		// this commit doesn't touch, which isn't priced here.
		for _, n := range unknownUsageFieldsNote(file) {
			printNotice(os.Stderr, "note", "%s", n)
		}
	}
	if cfg.priceOverridesPath != "" {
		if _, err := priceoverrides.Load(cfg.priceOverridesPath); err != nil {
			return err
		}
	}
	return nil
}

// pricePrecommitRoot prices root at path (one version of it).
func pricePrecommitRoot(cfg cliConfig, root precommit.Root, path string, opts parser.LoadOptions) precommitResult {
	if !precommitRootExists(root, path) {
		return precommitResult{missing: true}
	}
	infra, err := parser.LoadInfrastructureWith(path, "", opts)
	standIns := parser.TakeStandInData()
	leftOut := []string{parser.TakeSAMNotice(), parser.TakeLoopNotice()}
	if errors.Is(err, parser.ErrNoSupportedResources) {
		// Nothing priceable left (or only free resources): $0.
		return precommitResult{standInAZRegions: standIns.AvailabilityZoneRegions, leftOut: leftOut}
	}
	if err != nil {
		return precommitResult{err: inRepoTerms(err, opts.RepoRoot)}
	}
	_, breakdown, err := estimateLoaded(infra, cfg.pricesPath, cfg.usagePath, cfg.priceOverridesPath, nil)
	if err != nil {
		return precommitResult{err: err}
	}
	return precommitResult{totals: budgetTotals(breakdown), standInAZRegions: standIns.AvailabilityZoneRegions, leftOut: leftOut}
}

// precommitRootExists reports whether root still holds infrastructure at
// path; a root added or deleted by the commit is $0 on its missing side.
func precommitRootExists(root precommit.Root, path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	switch root.Kind {
	case precommit.KindTerraform:
		return info.IsDir() && precommit.HasTerraformSource(path)
	case precommit.KindTerragrunt:
		// The file, not a parsed unit: a unit that no longer parses is an
		// error to report, not a unit that went away.
		_, err := os.Stat(filepath.Join(path, "terragrunt.hcl"))
		return info.IsDir() && err == nil
	case precommit.KindAtmos:
		return info.IsDir() && parser.LooksLikeAtmosRoot(path)
	default:
		return !info.IsDir()
	}
}

func printPrecommitLine(root precommit.Root, cur, base precommitResult, compared bool) {
	name := root.Path
	if root.Kind != precommit.KindTerraform {
		name += " (" + root.Kind.String() + ")"
	}
	if cur.err != nil {
		fmt.Printf("  %-40s %s\n", name, i18n.T("⚠ couldn't be priced: %s", firstLine(cur.err)))
		return
	}

	line := fmt.Sprintf("  %-40s %s", name, monthlyUSD(cur.totals.Monthly))
	switch {
	case !compared:
	case cur.missing && base.missing:
	case cur.missing:
		line += "   " + i18n.T("removed (was %s)", monthlyUSD(base.totals.Monthly))
	case base.missing:
		line += "   " + i18n.T("new")
	case base.err != nil:
		line += "   " + i18n.T("(last commit couldn't be priced)")
	default:
		line += "   " + deltaUSD(cur.totals.Monthly-base.totals.Monthly)
	}
	if cur.totals.SomeUnpriced {
		line += "   " + i18n.T("(some resources unpriced)")
	}
	fmt.Println(line)
}

func monthlyUSD(v float64) string { return i18n.T("%s/month", fmt.Sprintf("$%.2f", v)) }

func deltaUSD(d float64) string {
	switch {
	case d > 0.005:
		return i18n.T("%s vs last commit", fmt.Sprintf("+$%.2f", d))
	case d < -0.005:
		return i18n.T("%s vs last commit", fmt.Sprintf("-$%.2f", -d))
	default:
		return i18n.T("no change vs last commit")
	}
}

// inRepoTerms rewrites paths inside the temporary copy at tree (the
// staged tree or the last commit's) as repository-relative ones: the copy
// is gone by the time anyone reads the message.
func inRepoTerms(err error, tree string) error {
	if tree == "" {
		return err
	}
	msg := strings.ReplaceAll(err.Error(), tree+string(filepath.Separator), "")
	if msg == err.Error() {
		return err
	}
	return &rewrittenError{msg: msg, tree: tree + string(filepath.Separator), err: err}
}

type rewrittenError struct {
	msg  string
	tree string // what was taken out of err's message
	err  error
}

func (e *rewrittenError) Error() string { return e.msg }
func (e *rewrittenError) Localized() string {
	return strings.ReplaceAll(i18n.Err(e.err), e.tree, "")
}
func (e *rewrittenError) Unwrap() error { return e.err }

// firstLine is err's message up to its first line break: a full Terraform
// diagnostic belongs to `cloudcosttree <root>`, not to a hook's summary.
func firstLine(err error) string {
	var ds *parser.DataSourceLookupError
	if errors.As(err, &ds) {
		names := make([]string, 0, len(ds.Sources))
		for _, s := range ds.Sources {
			names = append(names, "data."+s.Type)
		}
		return i18n.T("needs AWS credentials for %s (try --live)", strings.Join(uniqueStrings(names), ", "))
	}
	msg := err.Error()
	if strings.Contains(msg, "No value for required variable") {
		return i18n.T("it has required variables with no value: a module whose caller the hook can't trace, or a root that gets them from -var-file or CI")
	}
	first, _, _ := strings.Cut(msg, "\n")
	remote := strings.Contains(first, "is remote (git::, a registry)")
	msg, _, _ = strings.Cut(i18n.Err(err), "\n")
	// A Terragrunt root is one unit: "unit .:" says nothing.
	msg = strings.TrimPrefix(msg, i18n.T("unit %s: ", "."))
	if remote {
		msg = i18n.T("%s (try --live)", msg)
	}
	return strings.TrimSpace(msg)
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// repoRelative turns a file argument (relative to cwd, as pre-commit
// passes them from the repository root) into a repository-relative path.
func repoRelative(repo, cwd, f string) string {
	abs := f
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(cwd, f)
	}
	repoReal, err1 := filepath.EvalSymlinks(repo)
	dirReal, err2 := filepath.EvalSymlinks(filepath.Dir(abs))
	if err1 == nil && err2 == nil {
		if rel, err := filepath.Rel(repoReal, filepath.Join(dirReal, filepath.Base(abs))); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	if rel, err := filepath.Rel(repo, abs); err == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(f)
}

// defaultPluginCache points Terraform at ~/.cloudcosttree/tf-plugin-cache
// when the user has no provider cache of their own (--live: the offline
// mode sets its own).
func defaultPluginCache() {
	if os.Getenv("TF_PLUGIN_CACHE_DIR") != "" {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	dir := filepath.Join(home, ".cloudcosttree", "tf-plugin-cache")
	if os.MkdirAll(dir, 0o755) == nil {
		_ = os.Setenv("TF_PLUGIN_CACHE_DIR", dir)
	}
}

// loadKind is what parser.LoadOptions.Kind calls root's kind ("" for a
// file, whose format is detected from its content).
func loadKind(k precommit.Kind) string {
	switch k {
	case precommit.KindTerraform:
		return "terraform"
	case precommit.KindTerragrunt:
		return "terragrunt"
	case precommit.KindAtmos:
		return "atmos"
	default:
		return ""
	}
}

// watchInterrupt catches Ctrl-C during a run instead of letting it kill the
// process: Terraform, started in the same process group, gets the signal
// too and stops, its loader returns, and every deferred cleanup runs (the
// temporary copies, the offline TF_DATA_DIR, a --live plan file in your
// working tree). interrupted reports whether it happened; stop stops
// watching.
func watchInterrupt() (interrupted func() bool, stop func()) {
	var hit atomic.Bool
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-ch:
				hit.Store(true)
			case <-done:
				return
			}
		}
	}()
	return hit.Load, func() {
		signal.Stop(ch)
		close(done)
	}
}
