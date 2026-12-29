package app

import (
	"fmt"
	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/internal/buildinfo"
	"github.com/rulssss/cloudcosttree/cli/pkg/ci"
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

type commandMode string

const (
	modeTree              commandMode = "tree"
	modeDiff              commandMode = "diff"
	modeAnalyze           commandMode = "analyze"
	modeUpdatePrices      commandMode = "update-prices"
	modeGeneratePrices    commandMode = "generate-prices"
	modeEditionCommand    commandMode = "edition-command" // license/policy/guard/org, run by the linked edition
	modeCI                commandMode = "ci"
	modeHistory           commandMode = "history"
	modeUsageFile         commandMode = "usage"
	modeListInstanceTypes commandMode = "list-instance-types"
	modeDemo              commandMode = "demo"
	modeIAM               commandMode = "iam"
	modeMCP               commandMode = "mcp"
	modePrecommit         commandMode = "precommit"
	modeHelp              commandMode = "help"
)

type cliConfig struct {
	mode         commandMode
	configPath   string
	baselinePath string
	currentPath  string
	// planBaseline: "ci diff"/"ci comment" got one Terraform/OpenTofu plan
	// JSON (currentPath) and compare it with its own prior state (see
	// ci_plan.go); baselinePath is then empty.
	planBaseline bool
	pricesPath   string
	paramsPath   string
	detailed     bool
	// dryParse is "tree" mode's -dry-parse flag: validate that the parser
	// recognizes the input file and count what it found, without pricing
	// anything — a fast debug/CI check for "does this tool even understand
	// this file" that skips loading a price catalog entirely. See
	// runDryParse in main.go.
	dryParse     bool
	whatIfFlags  map[string]string
	whatIfTarget string
	// scenarioPath is "analyze"'s -scenario flag: a YAML file declaring
	// several {target, flags} what-if changes applied together against the
	// same evolving infrastructure (see loadScenarioFile in scenario.go and
	// tree.RunWhatIfScenario) — the multi-resource counterpart to
	// whatIfTarget/whatIfFlags above, which only ever simulate a single
	// --target. Mutually exclusive with them (parseAnalyzeCLI rejects
	// combining --scenario with --target or an individual what-if flag).
	scenarioPath string
	// writeChangesPath is "analyze"'s -write-changes flag (CloudCostTree
	// Roots): a directory to write the what-if simulation's result into as a
	// fresh copy of configPath, patching only the literal-valued attributes
	// that changed — the original input is never opened for writing. See
	// pkg/writeback and writeWhatIfChanges in gates.go. Only
	// meaningful together with whatIfTarget/whatIfFlags or scenarioPath
	// (parseAnalyzeCLI rejects it alone, the same way a bare --target with
	// no flags is rejected elsewhere).
	writeChangesPath string
	// optimize is "analyze"'s -optimize flag: auto-builds a what-if scenario
	// from the currently-visible FinOps recommendations (the same tier-
	// capped list computeFinOpsSelection already computes) whose
	// finops.Fix is safe to apply mechanically (present and not
	// NeedsReview — see tree.BuildOptimizeChanges), then runs it through the
	// exact same RunWhatIfScenario path -scenario uses. Mutually exclusive
	// with --target/an individual what-if flag/--scenario (parseAnalyzeCLI
	// rejects combining them, same class of check as --scenario vs
	// --target). Free, like every what-if simulation and --write-changes — only
	// --with-usage on top needs the official edition.
	optimize          bool
	exportFormat      string
	exportPath        string
	includeGovernance bool
	updateRegions     []string
	catalogURL        string

	// listRegion is "list-instance-types"'s -region flag: which of the
	// catalog's per-region price sets to read the real, fully-discovered
	// EC2 instance types/RDS instance classes from (see
	// cost.LoadPriceCatalogForRegion) — empty falls back to the catalog's
	// own declared default region, same as every other command.
	listRegion string

	// withUsage is "analyze" and "diff"'s -with-usage flag: a Roots-only,
	// opt-in call to the user's own read-only AWS credentials for real
	// CloudWatch utilization + live EC2 Spot pricing (see pkg/usage and
	// fetchUsageRecommendations in gates.go). For "analyze", only
	// meaningful when mode == modeAnalyze and len(whatIfFlags) == 0 — see
	// runAnalyze. For "diff", runDiff applies it to both the baseline and
	// current file's own loadAndEstimate call, each against its own live
	// CloudWatch data.
	withUsage bool

	// reconcile is the -reconcile flag on "analyze" and "diff": a Roots-only,
	// opt-in, backward-looking pass that reads what AWS actually billed (Cost
	// Explorer, the user's own read-only credentials) and shows it next to
	// the list-price estimate. Separate from -with-usage (different
	// question). Cost Explorer bills the user $0.01 per request, so results
	// are cached ~12h on disk; -reconcile-refresh forces a re-query.
	// reconcileDays overrides the lookback window (default 14; a window over
	// 14 days falls back to service-level resolution — see pkg/actuals).
	// reconcileTag groups the comparison by a cost-allocation tag key.
	reconcile        bool
	reconcileRefresh bool
	reconcileDays    int
	reconcileTag     string

	// flowLogs is the -flow-logs flag on "analyze": a Roots-only, opt-in pass
	// that reads the infrastructure's *existing* VPC Flow Logs (CloudWatch
	// Logs destination) to measure cross-AZ / inter-AZ regional data transfer
	// — the one data-transfer dimension --with-usage's CloudWatch metrics
	// can't isolate. It never enables Flow Logs (that would change infra and
	// cost money); it only reads what's already there, via CloudWatch Logs
	// Insights (AWS bills the scan ~$0.005/GB). Implies -with-usage: the
	// cross-AZ total needs the same credential scope, and the NAT-Gateway ->
	// Gateway-VPC-endpoint recommendation it upgrades needs the measured NAT
	// data-processing volume --with-usage already collects.
	flowLogs bool

	// stackName is "analyze" and "diff"'s -stack-name flag: the name of the
	// *deployed* stack a CloudFormation template was applied as. A plain
	// template carries no such name itself (unlike a Terraform plan/state
	// or a Pulumi stack export, which are both deployment-aware), so
	// --with-usage on a CloudFormation input needs it to resolve real
	// resource IDs via cloudformation:DescribeStackResources — see
	// the edition's CloudFormation resource-ID resolution (pkg/edition). Ignored
	// for every other input format, the same as paramsPath is ignored
	// outside CloudFormation. "diff" uses the same single flag value for
	// both its baseline and current file — the ordinary case is the same
	// deployed stack captured at two points in time, so one name covers
	// both.
	stackName string

	// accountsPath is "analyze" and "diff"'s -accounts flag: an optional accounts.yaml
	// mapping a resource address/name pattern to the IAM role_arn
	// --with-usage's live AWS calls should assume for that resource —
	// falls back to ./accounts.yaml then ~/.cloudcosttree/accounts.yaml
	// when empty (see accounts.Resolve), the same convention policiesPath
	// uses. A resource matching no entry (or when no accounts.yaml exists
	// at all) uses the default AWS credential chain, --with-usage's
	// original single-account behavior — see pkg/accounts and
	// fetchUsageRecommendations in gates.go.
	accountsPath string

	// usagePath is the shared -usage flag on tree/analyze/diff (mirrors
	// policiesPath below): a local YAML overlay (pkg/usagefile) declaring
	// real expected monthly traffic for request/GB/event-billed resources
	// (lambda_function, sqs, sns, ...) — available on every plan, no AWS
	// credentials needed. Empty means "no override", the documented
	// assumed-volume default applies exactly as always.
	usagePath string

	// priceOverridesPath is the shared -price-overrides flag on
	// tree/analyze/diff: a local YAML file (pkg/priceoverrides) declaring a
	// flat %-discount per resource type (and optionally region) applied on
	// top of the published catalog — a local EDP/negotiated-discount
	// override, no AWS credentials needed, available on every plan. Empty
	// means "no override", the catalog's on-demand rate applies exactly as
	// always.
	priceOverridesPath string

	// usageFileSubcommand/usageFilePath/usageFileForce are only set for
	// mode == modeUsageFile — see parseUsageFileCLI in usage_cmd.go.
	usageFileSubcommand string
	usageFilePath       string
	usageFileForce      bool
	usageFileFor        string // usage init --for <infra>

	// policiesPath is the --policies flag value shared by tree/analyze/diff
	// and ci (optional: the edition falls back to ./policies.yaml or
	// ~/.cloudcosttree/policies.yaml when empty).
	policiesPath string

	// maxMonthlyCost/maxMonthlyCostSet are tree/analyze/diff's (and ci
	// report/check/diff/comment's) shared --max-monthly-cost flag: the
	// total budget cap, checked by the core on every plan (pkg/budget,
	// reportGates) and reported as a blocking violation, so it reuses the
	// existing exit-code path. maxMonthlyCostSet distinguishes "flag not
	// passed" from "--max-monthly-cost 0".
	maxMonthlyCost    float64
	maxMonthlyCostSet bool
	// maxMonthlyIncrease/maxMonthlyIncreaseSet are diff/ci diff/ci
	// comment's --max-monthly-increase: the budget per change, in dollars
	// or a percentage of the baseline (budget.Increase). Enforced when the
	// linked edition says so (edition.Governance.IncreaseCap).
	maxMonthlyIncrease    budget.Increase
	maxMonthlyIncreaseSet bool

	// precommit*: only set for mode == modePrecommit (parsePrecommitCLI in
	// precommit_cmd.go). precommitFiles are the staged files pre-commit
	// passed; the flags are that command's own.
	precommitFiles     []string
	precommitAllFiles  bool
	precommitAnyFormat bool
	precommitNoDiff    bool
	precommitLive      bool
	precommitStrict    bool
	precommitHook      bool // run by the pre-commit hook (see --hook)

	// ciSubcommand/ciFormat are only set for mode == modeCI — see
	// parseCICLI in ci.go. ciFormat is the -format flag's value ("json",
	// the default, or "md"), shared by report/check/diff.
	ciSubcommand string
	ciFormat     string

	// ciCommentTarget/ciCommentBehavior are only set for ciSubcommand ==
	// "comment" — see parseCICommentCLI in ci_comment.go. ciCommentTarget
	// is already fully resolved (every field defaulted from the
	// platform's conventional CI environment variables, documented in
	// CI.md) by the time parsing finishes, so runCIComment passes it to
	// ci.PostComment with no further lookups.
	ciCommentTarget   ci.CommentTarget
	ciCommentBehavior string

	// suggest: any ci command got -suggest (ci_suggest.go).
	suggest bool

	// historySubcommand/historyName/historyName2/historyForce are only set
	// for mode == modeHistory — see parseHistoryCLI in history_cmd.go.
	// historyName is the snapshot name for save/delete (and the "before"
	// name for compare); historyName2 is the "after" name for compare.
	// historyFilePath is the destination path for "export" and the source
	// path for "import" — distinct from configPath (save's infra file).
	historySubcommand string
	historyName       string
	historyName2      string
	historyForce      bool
	historyFilePath   string

	// historyFailOnDriftPct/historyFailOnDriftAbs are "history compare"'s
	// -fail-on-drift-pct/-fail-on-drift-abs flags (either, both, or neither
	// may be set; 0 means "no check" for that one — see
	// driftExceedsThreshold in history_cmd.go). Both exist because
	// history.CompareResult's TotalDeltaPct is 0 whenever the "before"
	// snapshot's total was itself 0 — a brand-new, previously-untracked
	// stack showing up with a real dollar cost would otherwise silently
	// pass a percent-only check.
	historyFailOnDriftPct float64
	historyFailOnDriftAbs float64

	// historyGroupByTag is "history compare"'s -group-by-tag <key> flag —
	// empty means the flag wasn't passed (base compare output only). See
	// history.CompareByTag and runHistoryCompare.
	historyGroupByTag string

	// historyTrendLimit is "history trend"'s -last flag: how many of the
	// most recently saved snapshots to include (0 means "all") — see
	// runHistoryTrend in history_cmd.go.
	historyTrendLimit int

	// iamPlanPath/iamOutputFormat/iamOutputFile are only set for mode ==
	// modeIAM — see parseIAMCLI in iam_cmd.go. configPath is the positional
	// target (a Terraform directory, a CloudFormation template, a Pulumi
	// stack export, or a `terraform show -json` plan file). iamPlanPath is
	// only meaningful together with a directory configPath (mirrors
	// iamatic's own --plan precedence: the plan's real per-resource
	// create/update/delete overwrites the directory scan's blanket grant
	// for the same resource type).
	iamPlanPath     string
	iamOutputFormat string
	iamOutputFile   string
	// iamSplit writes the policy as several managed policies that each fit
	// IAM's size quota (<file>-1.json, <file>-2.json, ...). Needs json + -o.
	iamSplit bool
	// iamStatePath is only meaningful together with a directory configPath,
	// same precedence rule as iamPlanPath: an already-applied Terraform
	// state's real, already-resolved attribute values (including a
	// resolved arn where the provider exports one) overwrite the directory
	// scan's declared-or-nothing values for the same resource — the exact
	// ARN a resource whose identifier a static scan can never know
	// pre-apply. Applied after iamPlanPath so a state overlay wins if both
	// are given.
	iamStatePath string
	// iamAccountID/iamRegion fill the corresponding ARN segments for the Roots
	// ARN-scoped policy; empty => that segment is wildcarded ("*"). Ignored
	// on Free (which always emits Resource:"*").
	iamAccountID string
	iamRegion    string
	// iamUsedBy is a role's ARN: compare the policy with what that role has
	// and has used, instead of printing it (see runIAMUsedBy).
	iamUsedBy string

	// editionRun is only set for mode == modeEditionCommand: the parsed
	// license/policy/guard/org command, run after Startup (see
	// parseEditionCommand). Its result is the process exit status.
	editionRun func() int
}

// colorRed/colorYellow/colorBold/colorReset are blanked at startup (see
// init below) when ci.DisableColor reports we should skip ANSI escapes —
// either the NO_COLOR convention or a detected CI system, where raw
// "\033[31m" bytes would otherwise show up as literal noise in the log
// instead of being rendered.
var (
	colorRed    = "\033[31m"
	colorYellow = "\033[33m"
	colorBold   = "\033[1m"
	colorReset  = "\033[0m"
)

func init() {
	if ci.DisableColor() {
		colorRed, colorYellow, colorBold, colorReset = "", "", "", ""
	}
}

func printUsage() {
	writeHelp(os.Stdout, `{B}CloudCostTree{R} - estimate cloud infrastructure costs in a hierarchical tree.
Try it now -- no files, no AWS account needed: cloudcosttree demo

{B}Usage:{R}
	cloudcosttree <infrastructure_file> [options]
	cloudcosttree [command] [arguments]

{B}Commands:{R}
	analyze         What-if simulation, FinOps recommendations, and policy checks
	diff            Compare the cost of two infrastructure states
	demo            Run a bundled example -- no files or AWS account needed
	update-prices   Refresh the AWS price catalog (no AWS account or credentials)
	policy          Enforce cost governance, tagging, and best-practice rules
	usage           Scaffold a --usage file: real expected monthly traffic overrides
	ci              Pipeline-friendly output and PR/MR comments (see CI.md)
	history         Save cost analysis over time and compare trends
	license         Manage your CloudCostTree Roots subscription
	guard           Local, apply-time policy gate for "terraform apply" / "tofu apply"
	precommit       Price what a commit changes (the pre-commit hook; no credentials)
	org             One report for many stacks: cost by team, account and env (Roots)
	iam             The least-privilege IAM policy a deployment needs (no AWS account)
	mcp             MCP server so AI assistants (Claude, Cursor, Copilot) can price your IaC
	version         Print the version and edition of this binary

	With no command, cloudcosttree prices the given infrastructure_file and
	prints its cost tree. Any file (or Terraform/Terragrunt/Atmos directory)
	is accepted -- the format is auto-detected from its content.

{B}Options:{R}
	-h, --help      Show this help and exit
	--version       Same as "version"
	--lang <code>   Language of the texts: en, es, pt, de or ja, on any command.
	                Default: CLOUDCOSTTREE_LANG, else the computer's language
	                when run in a terminal, else English. Pull request comments
	                and Slack messages stay in English unless you set one of the
	                two; JSON and CSV always do.

	Set CLOUDCOSTTREE_DEBUG=1 to see the full output of a failed Terraform,
	Terragrunt or Atmos run (and the raw AWS errors behind any warning).

	OpenTofu works like Terraform: a .tf/.tofu directory is planned with
	tofu when it is the only one installed, or when the directory is an
	OpenTofu one (.tofu files, an OpenTofu lock file). Set
	CLOUDCOSTTREE_TF_BINARY=tofu (or terraform, or a path) to choose.

Run 'cloudcosttree COMMAND --help' for more information on a command.
`)
}

// exportsToStdout reports whether an --export path means "write to stdout"
// — either no path at all (`--export json`) or the conventional Unix "-"
// (`--export json:-`, what the VS Code extension's cliRunner.ts always
// passes, and what CI.md's own `gh pr comment --body-file -` example
// implies is already supported). Every exportPath == "" comparison that
// decides "should the console report stay quiet" / "should exportReport
// write to os.Stdout instead of a file" must go through this, not a bare
// == "" check, or "-" silently becomes a literal filename on disk instead
// of stdout — exactly what broke the extension's JSON parsing before this
// existed (a stray "-.json" file, and "Please wait..." leaking onto the
// stdout the extension expected to be pure JSON).
func exportsToStdout(path string) bool {
	return path == "" || path == "-"
}

func printError(format string, args ...any) {
	message := i18n.T(format, args...)
	label := i18n.T("Error: ")
	// Not a terminal (the VS Code extension reading stderr, a CI log, a
	// redirect): no ANSI color and no hard 62-column wrapping — the reader
	// renders/reflows text itself, and hard-wrapped continuation lines
	// plus raw escape codes are exactly what made errors unreadable in the
	// extension's banner. The message's own line breaks are kept.
	if !isTerminal(os.Stderr) {
		fmt.Fprintln(os.Stderr, label+message)
		return
	}
	for i, line := range errorLines(message, tree.SectionWidth) {
		if i == 0 {
			fmt.Fprintf(os.Stderr, "%s%s%s %s\n", colorRed, strings.TrimSpace(label), colorReset, strings.TrimPrefix(line, label))
		} else {
			fmt.Fprintln(os.Stderr, line)
		}
	}
}

// isTerminal reports whether f is an interactive terminal (character
// device) rather than a pipe, file, or the extension's captured stderr.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// errorLines word-wraps an "Error: "-prefixed message to width, keeping the
// message's own line breaks and each line's leading indentation (so a
// structured multi-line error, e.g. parser.DataSourceLookupError's list of
// failing data blocks, stays a readable list instead of collapsing into one
// paragraph). A single-line message wraps exactly as before.
var listMarkerRE = regexp.MustCompile(`^(?:\d+\.|-) `)

func errorLines(message string, width int) []string {
	prefix := i18n.T("Error: ")
	hang := strings.Repeat(" ", textwidth.Of(prefix))
	var out []string
	for i, raw := range strings.Split(message, "\n") {
		if i == 0 {
			out = append(out, wrapWithHangingIndent(prefix, raw, width)...)
			continue
		}
		if strings.TrimSpace(raw) == "" {
			out = append(out, "")
			continue
		}
		body := strings.TrimLeft(raw, " ")
		lead := hang + raw[:len(raw)-len(body)]
		// A list item ("1. ...", "- ...") continues under its text, not
		// under its marker.
		if m := listMarkerRE.FindString(body); m != "" {
			lead += m
			body = body[len(m):]
		}
		out = append(out, wrapWithHangingIndent(lead, body, width)...)
	}
	return out
}

// noticeLabel is a printNotice label in the current language.
func noticeLabel(label string) string {
	switch label {
	case "note":
		return i18n.T("note")
	case "warning":
		return i18n.T("warning")
	case "budget":
		return i18n.T("budget")
	case "payment":
		return i18n.T("payment")
	}
	return label
}

// printNotice prints a colored "label: message" line to w, word-wrapped to
// tree.SectionWidth so it lines up with the report's own section separators
// below it instead of spilling past their edges the way a single unwrapped
// fmt.Fprintf line does. Every note:/warning: nudge printed before a report
// (gates.go, ci.go, usage_note.go, ...) goes through this instead of
// each call site hand-rolling its own wrapping (or, until now, none at all).
func printNotice(w io.Writer, label, format string, args ...any) {
	msg := i18n.T(format, args...)
	label = noticeLabel(label)
	plainPrefix := label + ": "
	width := tree.SectionWidth
	if os.Getenv(i18n.DataEnvVar) != "" {
		// The VS Code extension shows the notice in its own layout. Lines
		// cut here can't be joined again in Japanese, which has no spaces.
		width = math.MaxInt32
	}
	for i, line := range wrapWithHangingIndent(plainPrefix, msg, width) {
		if i == 0 {
			fmt.Fprintf(w, "%s%s:%s %s\n", colorYellow, label, colorReset, strings.TrimPrefix(line, plainPrefix))
		} else {
			fmt.Fprintln(w, line)
		}
	}
}

// wrapWithHangingIndent word-wraps prefix+msg to width, keeping prefix only
// on the first line and indenting every continuation line by len(prefix)
// spaces instead — so the message reads as one aligned paragraph under the
// label rather than the label repeating, or a line overflowing width.
func wrapWithHangingIndent(prefix, msg string, width int) []string {
	hang := textwidth.Of(prefix)
	avail := width - hang
	if avail < 20 {
		avail = width
	}
	lines := textwidth.Wrap(msg, avail)
	if len(lines) == 0 {
		return []string{prefix}
	}
	for i := range lines {
		if i == 0 {
			lines[i] = prefix + lines[i]
		} else {
			lines[i] = strings.Repeat(" ", hang) + lines[i]
		}
	}
	return lines
}

func isHelpFlag(arg string) bool {
	return arg == "--help" || arg == "-help" || arg == "-h"
}

func hasHelpFlag(args []string) bool {
	for _, arg := range args {
		if isHelpFlag(arg) {
			return true
		}
	}
	return false
}

// chooseLanguage takes --lang out of the command line, before any command
// reads it, and sets the language of the texts shown in the terminal.
func chooseLanguage() error {
	rest, lang, err := i18n.FromArgs(os.Args[1:])
	if err != nil {
		return err
	}
	os.Args = append(os.Args[:1:1], rest...)
	i18n.Set(i18n.Choose(lang, isTerminal(os.Stdout) && isTerminal(os.Stderr) && !ci.Detected()))
	i18n.SetAsked(i18n.Asked(lang))
	return nil
}

func parseCLI() (cfg cliConfig, ok bool) {
	// Every command is dispatched to its own parser here, before the
	// top-level help fallback below. Each parser handles its own
	// "-h"/"--help"/"-help" (the subcommand groups via their first
	// sub-argument, tree/analyze/diff/update-prices via a hasHelpFlag(args)
	// check at the top of the function) and prints its own dedicated help
	// page. Dispatching first is what keeps a generic "--help" anywhere on
	// the line from shadowing the command-specific help (a real,
	// previously-shipped bug: the subcommands' own "-h" cases were
	// unreachable dead code before this ordering).
	if len(os.Args) >= 2 {
		switch os.Args[1] {
		case "policy":
			return parseEditionCommand("policy", os.Args[2:])
		case "ci":
			return parseCICLI(os.Args[2:])
		case "history":
			return parseHistoryCLI(os.Args[2:])
		case "license":
			return parseEditionCommand("license", os.Args[2:])
		case "usage":
			return parseUsageFileCLI(os.Args[2:])
		case "guard":
			return parseEditionCommand("guard", os.Args[2:])
		case "org":
			return parseEditionCommand("org", os.Args[2:])
		case "demo":
			return parseDemoCLI(os.Args[2:])
		case "iam":
			return parseIAMCLI(os.Args[2:])
		case "mcp":
			return parseMCPCLI(os.Args[2:])
		case "precommit":
			return parsePrecommitCLI(os.Args[2:])
		case "diff":
			return parseDiffCLI(normalizeLongFlags(os.Args[2:]))
		case "analyze":
			return parseAnalyzeCLI(normalizeLongFlags(os.Args[2:]))
		case "update-prices":
			return parseUpdatePricesCLI(normalizeLongFlags(os.Args[2:]))
		case "generate-prices":
			return parseGeneratePricesCLI(normalizeLongFlags(os.Args[2:]))
		case "list-instance-types":
			return parseListInstanceTypesCLI(normalizeLongFlags(os.Args[2:]))
		case "version", "--version", "-version":
			// "cloudcosttree v0.2.32 (official)" / "cloudcosttree dev
			// (open-source)": the release this binary was built from and the
			// edition linked into it.
			fmt.Printf("cloudcosttree %s (%s)\n", buildinfo.Resolved(), edition.Current().Name())
			return cliConfig{mode: modeHelp}, true
		case "help":
			// `cloudcosttree help` / `cloudcosttree help <command>` — an
			// alias for the top-level overview / `<command> --help`, the
			// way `docker help [command]` works.
			if len(os.Args) >= 3 && !isHelpFlag(os.Args[2]) {
				os.Args = append([]string{os.Args[0], os.Args[2], "--help"}, os.Args[3:]...)
				return parseCLI()
			}
			printUsage()
			return cliConfig{mode: modeHelp}, true
		}
	}

	// No recognized command: either the bare `cloudcosttree <file>` form, a
	// top-level help request, or nothing at all.
	if len(os.Args) < 2 || isHelpFlag(os.Args[1]) {
		printUsage()
		return cliConfig{mode: modeHelp}, len(os.Args) >= 2
	}

	return parseTreeCLI(normalizeLongFlags(os.Args[1:]))
}

// whatIfBooleanFlags lists what-if flags that take no value: their mere
// presence on the command line sets the flag to "true".
var whatIfBooleanFlags = map[string]bool{
	"multi-az":    true,
	"no-multi-az": true,
}

// whatIfValueFlags lists what-if flags that require a value, either as a
// separate argument ("--flag value") or "--flag=value".
var whatIfValueFlags = map[string]bool{
	"iops":                 true,
	"throughput":           true,
	"snapshot-size":        true,
	"data-out":             true,
	"data-in":              true,
	"nat-data":             true,
	"nat-type":             true,
	"elastic-ips":          true,
	"rds-backup-retention": true,
	"dynamo-rcu":           true,
	"dynamo-wcu":           true,
	"dynamo-mode":          true,
	"table-class":          true,
	"os":                   true,
	"region":               true,
	"instance-type":        true,
	"instance-class":       true,
	"count":                true,
	"desired-capacity":     true,
	"auto-scaling-min":     true,
	"auto-scaling-max":     true,
	"root-volume-size":     true,
	"root-volume-type":     true,
	"volume-size":          true,
	"volume-type":          true,
	"storage-type":         true,
	"allocated-storage":    true,
	"backup-storage":       true,
	"lb-type":              true,
	"lb-scheme":            true,
	"retention-days":       true,
	"hours-per-month":      true,
	"lambda-memory":        true,
	"lambda-architecture":  true,
	"shards":               true,
	"ecs-vcpu":             true,
	"ecs-memory":           true,
}

func parseAnalyzeCLI(args []string) (cfg cliConfig, ok bool) {
	if hasHelpFlag(args) {
		printAnalyzeUsage()
		return cliConfig{mode: modeHelp}, true
	}

	pricesPath := cost.DefaultPricesPath()
	paramsPath := ""
	whatIfTarget := ""
	whatIfFlags := map[string]string{}
	scenarioPath := ""
	writeChangesPath := ""
	optimize := false
	exportFormat := ""
	exportPath := ""
	includeGovernance := false
	detailed := false
	withUsage := false
	reconcile := false
	reconcileRefresh := false
	reconcileDays := 0
	reconcileTag := ""
	flowLogs := false
	stackName := ""
	accountsPath := ""
	policiesPath := ""
	usagePath := ""
	priceOverridesPath := ""
	maxMonthlyCost := 0.0
	maxMonthlyCostSet := false
	positionals := make([]string, 0, 1)

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-detailed":
			detailed = true
		case arg == "-include-governance":
			includeGovernance = true

		case arg == "-with-usage":
			withUsage = true

		case arg == "-reconcile":
			reconcile = true

		case arg == "-reconcile-refresh":
			reconcile = true
			reconcileRefresh = true

		case arg == "-reconcile-days", arg == "--reconcile-days":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			reconcile = true
			d, valid := parseReconcileDays(args[i])
			if !valid {
				return cliConfig{}, false
			}
			reconcileDays = d

		case strings.HasPrefix(arg, "-reconcile-days="), strings.HasPrefix(arg, "--reconcile-days="):
			reconcile = true
			_, raw, _ := strings.Cut(arg, "=")
			d, valid := parseReconcileDays(raw)
			if !valid {
				return cliConfig{}, false
			}
			reconcileDays = d

		case arg == "-cost-allocation-tag", arg == "--cost-allocation-tag":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			reconcile = true
			reconcileTag = strings.TrimSpace(args[i])
			if reconcileTag == "" {
				printError("--cost-allocation-tag needs a tag key")
				return cliConfig{}, false
			}

		case strings.HasPrefix(arg, "-cost-allocation-tag="), strings.HasPrefix(arg, "--cost-allocation-tag="):
			reconcile = true
			_, raw, _ := strings.Cut(arg, "=")
			reconcileTag = strings.TrimSpace(raw)
			if reconcileTag == "" {
				printError("--cost-allocation-tag needs a tag key")
				return cliConfig{}, false
			}

		case arg == "-stack-name", arg == "--stack-name":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			stackName = args[i]

		case strings.HasPrefix(arg, "-stack-name="), strings.HasPrefix(arg, "--stack-name="):
			_, stackName, _ = strings.Cut(arg, "=")

		case arg == "-max-monthly-cost", arg == "--max-monthly-cost":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			v, valid := parseMaxMonthlyCostValue(args[i])
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case strings.HasPrefix(arg, "-max-monthly-cost="), strings.HasPrefix(arg, "--max-monthly-cost="):
			_, raw, _ := strings.Cut(arg, "=")
			v, valid := parseMaxMonthlyCostValue(raw)
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case arg == "-accounts":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			accountsPath = args[i]

		case strings.HasPrefix(arg, "-accounts="):
			accountsPath = strings.TrimPrefix(arg, "-accounts=")

		case arg == "-prices":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			pricesPath = args[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-policies":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			policiesPath = args[i]

		case strings.HasPrefix(arg, "-policies="):
			policiesPath = strings.TrimPrefix(arg, "-policies=")

		case arg == "-usage":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			usagePath = args[i]

		case strings.HasPrefix(arg, "-usage="):
			usagePath = strings.TrimPrefix(arg, "-usage=")

		case arg == "-price-overrides":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			priceOverridesPath = args[i]

		case strings.HasPrefix(arg, "-price-overrides="):
			priceOverridesPath = strings.TrimPrefix(arg, "-price-overrides=")

		case arg == "-params", arg == "--params":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			paramsPath = args[i]

		case strings.HasPrefix(arg, "-params="), strings.HasPrefix(arg, "--params="):
			_, paramsPath, _ = strings.Cut(arg, "=")

		case arg == "-export", arg == "--export":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			format, path, err := parseExportSpec(args[i])
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path

		case strings.HasPrefix(arg, "--export="), strings.HasPrefix(arg, "-export="):
			_, spec, _ := strings.Cut(arg, "=")
			format, path, err := parseExportSpec(spec)
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path

		case arg == "-t", arg == "--target":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			whatIfTarget = args[i]

		case strings.HasPrefix(arg, "--target="):
			whatIfTarget = strings.TrimPrefix(arg, "--target=")

		case arg == "-flow-logs":
			// Implies --with-usage: same credential scope, and the
			// NAT-Gateway -> Gateway-VPC-endpoint recommendation it upgrades
			// needs the measured NAT data-processing volume --with-usage
			// collects. See cliConfig.flowLogs.
			flowLogs = true
			withUsage = true

		case arg == "-scenario", arg == "--scenario":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			scenarioPath = args[i]

		case strings.HasPrefix(arg, "-scenario="), strings.HasPrefix(arg, "--scenario="):
			_, scenarioPath, _ = strings.Cut(arg, "=")

		case arg == "-write-changes", arg == "--write-changes":
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			writeChangesPath = args[i]

		case strings.HasPrefix(arg, "-write-changes="), strings.HasPrefix(arg, "--write-changes="):
			_, writeChangesPath, _ = strings.Cut(arg, "=")

		case arg == "-optimize", arg == "--optimize":
			optimize = true

		case arg == "-region":
			// normalizeLongFlags rewrites "--region" to "-region" for
			// list-instance-types and iam, so the what-if branch below
			// (which only sees "--" flags) never matches the space form
			// "--region us-west-2" — the first example of this help.
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			whatIfFlags["region"] = args[i]

		case strings.HasPrefix(arg, "--") && whatIfBooleanFlags[strings.TrimPrefix(arg, "--")]:
			whatIfFlags[strings.TrimPrefix(arg, "--")] = "true"

		case strings.HasPrefix(arg, "--") && whatIfValueFlags[strings.TrimPrefix(arg, "--")]:
			i++
			if i >= len(args) {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			whatIfFlags[strings.TrimPrefix(arg, "--")] = args[i]

		case strings.HasPrefix(arg, "--") && strings.Contains(arg, "="):
			parts := strings.SplitN(strings.TrimPrefix(arg, "--"), "=", 2)
			if len(parts) == 2 && whatIfBooleanFlags[parts[0]] {
				// multi-az/no-multi-az are presence-only flags (their mere
				// appearance on the command line sets them, no value
				// syntax to speak of) — every other what-if flag on this
				// CLI supports "--flag=value", so silently falling through
				// to the generic printUsage() below for these two was a
				// confusing dead end. A specific message pointing at the
				// actual fix (drop the "=...", or use the opposite flag)
				// is worth the extra lines.
				opposite := "no-" + parts[0]
				if trimmed := strings.TrimPrefix(parts[0], "no-"); trimmed != parts[0] {
					opposite = trimmed
				}
				printError("--%s takes no value — use --%s (or --%s to mean the opposite), not --%s=%s", parts[0], parts[0], opposite, parts[0], parts[1])
				return cliConfig{}, false
			}
			if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" || !whatIfValueFlags[parts[0]] {
				printAnalyzeUsage()
				return cliConfig{}, false
			}
			whatIfFlags[parts[0]] = parts[1]

		case strings.HasPrefix(arg, "-"):
			printError("unknown flag %q for 'analyze' mode", arg)
			return cliConfig{}, false

		default:
			positionals = append(positionals, arg)
		}
	}

	if len(positionals) != 1 {
		printAnalyzeUsage()
		return cliConfig{}, false
	}

	if scenarioPath != "" && (whatIfTarget != "" || len(whatIfFlags) > 0) {
		printError("--scenario cannot be combined with --target or an individual what-if flag; put every target's flags in the scenario file instead")
		return cliConfig{}, false
	}

	if optimize && (scenarioPath != "" || whatIfTarget != "" || len(whatIfFlags) > 0) {
		printError("--optimize cannot be combined with --target, an individual what-if flag, or --scenario")
		return cliConfig{}, false
	}

	if writeChangesPath != "" && scenarioPath == "" && len(whatIfFlags) == 0 && !optimize {
		printError("--write-changes requires a what-if change to write: pass --target with a flag, --scenario, or --optimize")
		return cliConfig{}, false
	}

	return cliConfig{
		mode:               modeAnalyze,
		detailed:           detailed,
		configPath:         positionals[0],
		optimize:           optimize,
		pricesPath:         pricesPath,
		paramsPath:         paramsPath,
		scenarioPath:       scenarioPath,
		writeChangesPath:   writeChangesPath,
		whatIfFlags:        whatIfFlags,
		whatIfTarget:       whatIfTarget,
		exportFormat:       exportFormat,
		exportPath:         exportPath,
		includeGovernance:  includeGovernance,
		withUsage:          withUsage,
		reconcile:          reconcile,
		reconcileRefresh:   reconcileRefresh,
		reconcileDays:      reconcileDays,
		reconcileTag:       reconcileTag,
		flowLogs:           flowLogs,
		stackName:          stackName,
		accountsPath:       accountsPath,
		policiesPath:       policiesPath,
		usagePath:          usagePath,
		priceOverridesPath: priceOverridesPath,
		maxMonthlyCost:     maxMonthlyCost,
		maxMonthlyCostSet:  maxMonthlyCostSet,
	}, true
}

// parseMaxMonthlyCostValue parses --max-monthly-cost's raw string argument,
// shared by parseAnalyzeCLI/parseTreeCLI/parseDiffCLI and ci.go's three
// parsers so the validation and error message stay identical everywhere the
// flag is accepted.
func parseMaxMonthlyCostValue(raw string) (float64, bool) {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v < 0 {
		printError("--max-monthly-cost must be a non-negative number, got %q", raw)
		return 0, false
	}
	return v, true
}

// parseMaxMonthlyIncreaseValue validates a --max-monthly-increase value
// ("200", "$200", "15%"), shared by every parser that accepts the flag.
func parseMaxMonthlyIncreaseValue(raw string) (budget.Increase, bool) {
	v, err := budget.ParseIncrease(raw)
	if err != nil {
		printError("%v", err)
		return budget.Increase{}, false
	}
	return v, true
}

// parseReconcileDays validates a --reconcile-days value: a positive integer.
// A window over 14 days is allowed but degrades to service-level resolution
// (per-instance Cost Explorer data isn't available past 14 days) — pkg/actuals
// handles that split; the CLI just needs a sane count.
func parseReconcileDays(raw string) (int, bool) {
	d, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || d < 1 {
		printError("--reconcile-days must be a positive integer, got %q", raw)
		return 0, false
	}
	return d, true
}

// parseExportSpec splits a "--export" value of the form "<format>" or
// "<format>:<path>" into its canonical format name and destination path
// (empty when omitted, meaning "write only the export to stdout").
func parseExportSpec(raw string) (format string, path string, err error) {
	formatPart, path, _ := strings.Cut(raw, ":")
	parsed, err := export.ParseFormat(formatPart)
	if err != nil {
		return "", "", err
	}
	return string(parsed), path, nil
}

// equalsFlags are the flags with a value that every parser reads as
// -name=value, so --name=value has to reach them that way.
var equalsFlags = map[string]bool{
	"--baseline": true, "--prices": true, "--for": true, "--policies": true,
	"--accounts": true, "--usage": true, "--price-overrides": true,
}

func normalizeLongFlags(args []string) []string {
	normalized := make([]string, 0, len(args))
	for _, arg := range args {
		switch arg {
		case "--baseline":
			normalized = append(normalized, "-baseline")
		case "--prices":
			normalized = append(normalized, "-prices")
		case "--for":
			normalized = append(normalized, "-for")
		case "--detailed":
			normalized = append(normalized, "-detailed")
		case "-d":
			normalized = append(normalized, "-detailed")
		case "--include-governance":
			normalized = append(normalized, "-include-governance")
		case "--with-usage":
			normalized = append(normalized, "-with-usage")
		case "--reconcile":
			normalized = append(normalized, "-reconcile")
		case "--reconcile-refresh":
			normalized = append(normalized, "-reconcile-refresh")
		case "--flow-logs":
			normalized = append(normalized, "-flow-logs")
		case "--policies":
			normalized = append(normalized, "-policies")
		case "--accounts":
			normalized = append(normalized, "-accounts")
		case "--usage":
			normalized = append(normalized, "-usage")
		case "--price-overrides":
			normalized = append(normalized, "-price-overrides")
		case "--force":
			normalized = append(normalized, "-force")
		case "--global":
			normalized = append(normalized, "-global")
		case "--pack":
			normalized = append(normalized, "-pack")
		case "--block":
			normalized = append(normalized, "-block")
		case "--format":
			normalized = append(normalized, "-format")
		case "--plan":
			normalized = append(normalized, "-plan")
		case "--state":
			normalized = append(normalized, "-state")
		case "--output":
			normalized = append(normalized, "-output")
		case "--split":
			normalized = append(normalized, "-split")
		case "--account-id":
			normalized = append(normalized, "-account-id")
		case "--region":
			normalized = append(normalized, "-region")
		case "--used-by":
			normalized = append(normalized, "-used-by")
		default:
			if name, _, ok := strings.Cut(arg, "="); ok && equalsFlags[name] {
				arg = arg[1:] // --prices=x is -prices=x, as --prices x is -prices x
			}
			normalized = append(normalized, arg)
		}
	}
	return normalized
}

func parseTreeCLI(args []string) (cfg cliConfig, ok bool) {
	if hasHelpFlag(args) {
		printTreeUsage()
		return cliConfig{mode: modeHelp}, true
	}

	pricesPath := cost.DefaultPricesPath()
	paramsPath := ""
	detailed := false
	exportFormat := ""
	exportPath := ""
	includeGovernance := false
	policiesPath := ""
	usagePath := ""
	priceOverridesPath := ""
	dryParse := false
	maxMonthlyCost := 0.0
	maxMonthlyCostSet := false
	positionals := make([]string, 0, 1)

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-detailed":
			detailed = true

		case arg == "-dry-parse", arg == "--dry-parse":
			dryParse = true

		case arg == "-include-governance":
			includeGovernance = true

		case arg == "-max-monthly-cost", arg == "--max-monthly-cost":
			i++
			if i >= len(args) {
				printTreeUsage()
				return cliConfig{}, false
			}
			v, valid := parseMaxMonthlyCostValue(args[i])
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case strings.HasPrefix(arg, "-max-monthly-cost="), strings.HasPrefix(arg, "--max-monthly-cost="):
			_, raw, _ := strings.Cut(arg, "=")
			v, valid := parseMaxMonthlyCostValue(raw)
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case arg == "-prices":
			i++
			if i >= len(args) {
				printTreeUsage()
				return cliConfig{}, false
			}
			pricesPath = args[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-policies":
			i++
			if i >= len(args) {
				printTreeUsage()
				return cliConfig{}, false
			}
			policiesPath = args[i]

		case strings.HasPrefix(arg, "-policies="):
			policiesPath = strings.TrimPrefix(arg, "-policies=")

		case arg == "-usage":
			i++
			if i >= len(args) {
				printTreeUsage()
				return cliConfig{}, false
			}
			usagePath = args[i]

		case strings.HasPrefix(arg, "-usage="):
			usagePath = strings.TrimPrefix(arg, "-usage=")

		case arg == "-price-overrides":
			i++
			if i >= len(args) {
				printTreeUsage()
				return cliConfig{}, false
			}
			priceOverridesPath = args[i]

		case strings.HasPrefix(arg, "-price-overrides="):
			priceOverridesPath = strings.TrimPrefix(arg, "-price-overrides=")

		case arg == "-params", arg == "--params":
			i++
			if i >= len(args) {
				printTreeUsage()
				return cliConfig{}, false
			}
			paramsPath = args[i]

		case strings.HasPrefix(arg, "-params="), strings.HasPrefix(arg, "--params="):
			_, paramsPath, _ = strings.Cut(arg, "=")

		case arg == "-export", arg == "--export":
			i++
			if i >= len(args) {
				printTreeUsage()
				return cliConfig{}, false
			}
			format, path, err := parseExportSpec(args[i])
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path

		case strings.HasPrefix(arg, "--export="), strings.HasPrefix(arg, "-export="):
			_, spec, _ := strings.Cut(arg, "=")
			format, path, err := parseExportSpec(spec)
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path

		case strings.HasPrefix(arg, "-"):
			printError("unknown flag %q for 'tree' mode", arg)
			return cliConfig{}, false

		default:
			positionals = append(positionals, arg)
		}
	}

	if len(positionals) != 1 {
		printTreeUsage()
		return cliConfig{}, false
	}

	return cliConfig{
		mode:               modeTree,
		configPath:         positionals[0],
		pricesPath:         pricesPath,
		paramsPath:         paramsPath,
		usagePath:          usagePath,
		priceOverridesPath: priceOverridesPath,
		detailed:           detailed,
		dryParse:           dryParse,
		exportFormat:       exportFormat,
		exportPath:         exportPath,
		includeGovernance:  includeGovernance,
		policiesPath:       policiesPath,
		maxMonthlyCost:     maxMonthlyCost,
		maxMonthlyCostSet:  maxMonthlyCostSet,
	}, true
}

func parseDiffCLI(args []string) (cfg cliConfig, ok bool) {
	if hasHelpFlag(args) {
		printDiffUsage()
		return cliConfig{mode: modeHelp}, true
	}

	pricesPath := cost.DefaultPricesPath()
	paramsPath := ""
	baselinePath := ""
	exportFormat := ""
	exportPath := ""
	includeGovernance := false
	withUsage := false
	reconcile := false
	reconcileRefresh := false
	reconcileDays := 0
	reconcileTag := ""
	stackName := ""
	accountsPath := ""
	policiesPath := ""
	usagePath := ""
	priceOverridesPath := ""
	maxMonthlyCost := 0.0
	maxMonthlyCostSet := false
	maxMonthlyIncrease := budget.Increase{}
	maxMonthlyIncreaseSet := false
	positionals := make([]string, 0, 2)

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-include-governance":
			includeGovernance = true

		case arg == "-with-usage":
			withUsage = true

		case arg == "-reconcile":
			reconcile = true

		case arg == "-reconcile-refresh":
			reconcile = true
			reconcileRefresh = true

		case arg == "-reconcile-days", arg == "--reconcile-days":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			reconcile = true
			d, valid := parseReconcileDays(args[i])
			if !valid {
				return cliConfig{}, false
			}
			reconcileDays = d

		case strings.HasPrefix(arg, "-reconcile-days="), strings.HasPrefix(arg, "--reconcile-days="):
			reconcile = true
			_, raw, _ := strings.Cut(arg, "=")
			d, valid := parseReconcileDays(raw)
			if !valid {
				return cliConfig{}, false
			}
			reconcileDays = d

		case arg == "-cost-allocation-tag", arg == "--cost-allocation-tag":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			reconcile = true
			reconcileTag = strings.TrimSpace(args[i])
			if reconcileTag == "" {
				printError("--cost-allocation-tag needs a tag key")
				return cliConfig{}, false
			}

		case strings.HasPrefix(arg, "-cost-allocation-tag="), strings.HasPrefix(arg, "--cost-allocation-tag="):
			reconcile = true
			_, raw, _ := strings.Cut(arg, "=")
			reconcileTag = strings.TrimSpace(raw)
			if reconcileTag == "" {
				printError("--cost-allocation-tag needs a tag key")
				return cliConfig{}, false
			}

		case arg == "-stack-name", arg == "--stack-name":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			stackName = args[i]

		case strings.HasPrefix(arg, "-stack-name="), strings.HasPrefix(arg, "--stack-name="):
			_, stackName, _ = strings.Cut(arg, "=")

		case arg == "-accounts":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			accountsPath = args[i]

		case strings.HasPrefix(arg, "-accounts="):
			accountsPath = strings.TrimPrefix(arg, "-accounts=")

		case arg == "-max-monthly-cost", arg == "--max-monthly-cost":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			v, valid := parseMaxMonthlyCostValue(args[i])
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case strings.HasPrefix(arg, "-max-monthly-cost="), strings.HasPrefix(arg, "--max-monthly-cost="):
			_, raw, _ := strings.Cut(arg, "=")
			v, valid := parseMaxMonthlyCostValue(raw)
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case arg == "-max-monthly-increase", arg == "--max-monthly-increase":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			v, valid := parseMaxMonthlyIncreaseValue(args[i])
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyIncrease, maxMonthlyIncreaseSet = v, true

		case strings.HasPrefix(arg, "-max-monthly-increase="), strings.HasPrefix(arg, "--max-monthly-increase="):
			_, raw, _ := strings.Cut(arg, "=")
			v, valid := parseMaxMonthlyIncreaseValue(raw)
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyIncrease, maxMonthlyIncreaseSet = v, true

		case arg == "-policies":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			policiesPath = args[i]

		case strings.HasPrefix(arg, "-policies="):
			policiesPath = strings.TrimPrefix(arg, "-policies=")

		case arg == "-usage":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			usagePath = args[i]

		case strings.HasPrefix(arg, "-usage="):
			usagePath = strings.TrimPrefix(arg, "-usage=")

		case arg == "-price-overrides":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			priceOverridesPath = args[i]

		case strings.HasPrefix(arg, "-price-overrides="):
			priceOverridesPath = strings.TrimPrefix(arg, "-price-overrides=")

		case arg == "-baseline":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			baselinePath = args[i]

		case strings.HasPrefix(arg, "-baseline="):
			baselinePath = strings.TrimPrefix(arg, "-baseline=")

		case arg == "-prices":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			pricesPath = args[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-params", arg == "--params":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			paramsPath = args[i]

		case strings.HasPrefix(arg, "-params="), strings.HasPrefix(arg, "--params="):
			_, paramsPath, _ = strings.Cut(arg, "=")

		case arg == "-export", arg == "--export":
			i++
			if i >= len(args) {
				printDiffUsage()
				return cliConfig{}, false
			}
			format, path, err := parseExportSpec(args[i])
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path

		case strings.HasPrefix(arg, "--export="), strings.HasPrefix(arg, "-export="):
			_, spec, _ := strings.Cut(arg, "=")
			format, path, err := parseExportSpec(spec)
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path

		case strings.HasPrefix(arg, "-"):
			printError("unknown flag %q for 'diff' mode", arg)
			return cliConfig{}, false

		default:
			positionals = append(positionals, arg)
		}
	}

	if baselinePath != "" {
		if len(positionals) != 1 {
			printDiffUsage()
			return cliConfig{}, false
		}
		return cliConfig{
			mode:                  modeDiff,
			baselinePath:          baselinePath,
			currentPath:           positionals[0],
			pricesPath:            pricesPath,
			paramsPath:            paramsPath,
			usagePath:             usagePath,
			priceOverridesPath:    priceOverridesPath,
			exportFormat:          exportFormat,
			exportPath:            exportPath,
			includeGovernance:     includeGovernance,
			withUsage:             withUsage,
			reconcile:             reconcile,
			reconcileRefresh:      reconcileRefresh,
			reconcileDays:         reconcileDays,
			reconcileTag:          reconcileTag,
			stackName:             stackName,
			accountsPath:          accountsPath,
			policiesPath:          policiesPath,
			maxMonthlyCost:        maxMonthlyCost,
			maxMonthlyCostSet:     maxMonthlyCostSet,
			maxMonthlyIncrease:    maxMonthlyIncrease,
			maxMonthlyIncreaseSet: maxMonthlyIncreaseSet,
		}, true
	}

	if len(positionals) != 2 {
		printDiffUsage()
		return cliConfig{}, false
	}

	return cliConfig{
		mode:                  modeDiff,
		baselinePath:          positionals[0],
		currentPath:           positionals[1],
		pricesPath:            pricesPath,
		paramsPath:            paramsPath,
		usagePath:             usagePath,
		priceOverridesPath:    priceOverridesPath,
		exportFormat:          exportFormat,
		exportPath:            exportPath,
		includeGovernance:     includeGovernance,
		withUsage:             withUsage,
		reconcile:             reconcile,
		reconcileRefresh:      reconcileRefresh,
		reconcileDays:         reconcileDays,
		reconcileTag:          reconcileTag,
		stackName:             stackName,
		accountsPath:          accountsPath,
		policiesPath:          policiesPath,
		maxMonthlyCost:        maxMonthlyCost,
		maxMonthlyCostSet:     maxMonthlyCostSet,
		maxMonthlyIncrease:    maxMonthlyIncrease,
		maxMonthlyIncreaseSet: maxMonthlyIncreaseSet,
	}, true
}

// parseUpdatePricesCLI parses the public, no-AWS-account "update-prices"
// command: it just downloads the project's published catalog over HTTPS,
// so it only takes an output path and an (advanced/testing) URL override.
func parseUpdatePricesCLI(args []string) (cfg cliConfig, ok bool) {
	if hasHelpFlag(args) {
		printUpdatePricesUsage()
		return cliConfig{mode: modeHelp}, true
	}

	pricesPath := cost.DefaultPricesPath()
	catalogURL := ""

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-prices":
			i++
			if i >= len(args) {
				printUpdatePricesUsage()
				return cliConfig{}, false
			}
			pricesPath = args[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-url":
			i++
			if i >= len(args) {
				printUpdatePricesUsage()
				return cliConfig{}, false
			}
			catalogURL = args[i]

		case strings.HasPrefix(arg, "-url="):
			catalogURL = strings.TrimPrefix(arg, "-url=")

		default:
			printUpdatePricesUsage()
			return cliConfig{}, false
		}
	}

	return cliConfig{
		mode:       modeUpdatePrices,
		pricesPath: pricesPath,
		catalogURL: catalogURL,
	}, true
}

// parseGeneratePricesCLI parses the internal "generate-prices" command: the
// one that actually calls the AWS Price List API with real credentials to
// (re)build the catalog from scratch. It's not meant for end users — it's
// what this project's own scheduled automation runs — so it's deliberately
// left out of printUsage, even though it's a real, supported command.
func parseGeneratePricesCLI(args []string) (cfg cliConfig, ok bool) {
	if hasHelpFlag(args) {
		printGeneratePricesUsage()
		return cliConfig{mode: modeHelp}, true
	}
	pricesPath := cost.DefaultPricesPath()
	var regions []string

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-prices":
			i++
			if i >= len(args) {
				printUsage()
				return cliConfig{}, false
			}
			pricesPath = args[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-regions":
			i++
			if i >= len(args) {
				printUsage()
				return cliConfig{}, false
			}
			regions = splitRegions(args[i])

		case strings.HasPrefix(arg, "-regions="):
			regions = splitRegions(strings.TrimPrefix(arg, "-regions="))

		default:
			printUsage()
			return cliConfig{}, false
		}
	}

	return cliConfig{
		mode:          modeGeneratePrices,
		pricesPath:    pricesPath,
		updateRegions: regions,
	}, true
}

// parseListInstanceTypesCLI parses "list-instance-types": a small internal
// command that dumps the resolved catalog's real, fully-discovered EC2
// instance types and RDS instance classes as JSON. Not meant for end users
// directly — it's what the VS Code extension's What-If picker shells out to
// for its searchable instance-type/instance-class lists (see
// vscode-extension/src/cliRunner.ts's listInstanceTypes) — so, like
// generate-prices, it's deliberately left out of printUsage.
func parseListInstanceTypesCLI(args []string) (cfg cliConfig, ok bool) {
	if hasHelpFlag(args) {
		printListInstanceTypesUsage()
		return cliConfig{mode: modeHelp}, true
	}
	pricesPath := cost.DefaultPricesPath()
	var region string

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-prices":
			i++
			if i >= len(args) {
				printUsage()
				return cliConfig{}, false
			}
			pricesPath = args[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-region":
			i++
			if i >= len(args) {
				printUsage()
				return cliConfig{}, false
			}
			region = args[i]

		case strings.HasPrefix(arg, "-region="):
			region = strings.TrimPrefix(arg, "-region=")

		default:
			printUsage()
			return cliConfig{}, false
		}
	}

	return cliConfig{
		mode:       modeListInstanceTypes,
		pricesPath: pricesPath,
		listRegion: region,
	}, true
}

func splitRegions(raw string) []string {
	var regions []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			regions = append(regions, part)
		}
	}
	return regions
}

func validateConfigPath(path string) error {
	if parser.IsTFCWorkspaceRef(path) {
		return nil // no local file to check; LoadInfrastructure fetches the workspace's state live
	}

	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return i18n.Errorf("file does not exist: %s", path)
		}
		return i18n.Errorf("cannot access file %s: %w", path, err)
	}
	if info.IsDir() {
		if parser.LooksLikeAtmosRoot(path) || parser.LooksLikeTerragruntRoot(path) || parser.LooksLikePlainTerraformDir(path) {
			return nil
		}
		return i18n.Errorf("%s is a directory, but has no .tf/.tofu, terragrunt.hcl, or atmos.yaml/atmos.yml files under it, so it doesn't look like a Terraform/OpenTofu, Terragrunt, or Atmos root. Only those three formats accept a directory as input — every other format (a raw .tfstate file, this tool's own YAML/JSON schema, a CloudFormation template, a Pulumi stack export) needs the file itself, not its containing folder", path)
	}
	return nil
}
