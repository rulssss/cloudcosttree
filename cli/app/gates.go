package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
	"github.com/rulssss/cloudcosttree/cli/pkg/reconcile"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
	"github.com/rulssss/cloudcosttree/cli/pkg/writeback"
)

// This file is the core's side of the edition seam (see pkg/edition): the
// thin call-site helpers every command uses for whatever the linked edition
// provides (reading the AWS account, policy evaluation), plus the display
// gates that only depend on whether the edition is Active.

// isPro reports whether the linked edition's paid features are unlocked.
func isPro() bool { return edition.Current().Active() }

// diffBase is the baseline side of a diff, for the checks that judge a
// change (--max-monthly-increase, policies reading monthly_cost_increase).
type diffBase struct {
	infra  model.Infrastructure
	totals budget.Totals
}

// reportGates evaluates everything that can fail a report's run: the
// policies (policies.yaml, by the linked edition) and the budget caps
// (pkg/budget, by the core: --max-monthly-cost on every plan,
// --max-monthly-increase where the edition enforces it). base is nil
// outside a diff. Returns the violations and whether any of them blocks.
func reportGates(cfg cliConfig, infra model.Infrastructure, current budget.Totals, base *diffBase, quiet bool) ([]policy.Violation, bool) {
	var baseInfra *model.Infrastructure
	if base != nil {
		baseInfra = &base.infra
	}
	violations, blocking := edition.Current().Governance().Evaluate(infra, cfg.pricesPath, cfg.priceOverridesPath, cfg.policiesPath, baseInfra, quiet)
	for _, v := range budgetViolations(cfg, current, base) {
		violations = append(violations, v)
		if v.Blocking() {
			blocking = true
		}
	}
	return violations, blocking
}

// budgetViolations checks cfg's budget caps against the report's totals.
func budgetViolations(cfg cliConfig, current budget.Totals, base *diffBase) []policy.Violation {
	var out []policy.Violation
	if cfg.maxMonthlyCostSet {
		if v := budget.CheckTotal(cfg.maxMonthlyCost, current); v != nil {
			out = append(out, *v)
		}
	}
	if cfg.maxMonthlyIncreaseSet {
		switch {
		case base == nil:
			printNotice(os.Stderr, "note", "--max-monthly-increase judges a change, so it only applies when comparing two versions (a baseline): nothing to check here.")
		case edition.Current().Governance().IncreaseCap():
			v, note := budget.CheckIncrease(cfg.maxMonthlyIncrease, base.totals, current)
			if note != "" {
				printNotice(os.Stderr, "note", "%s", note)
			}
			if v != nil {
				out = append(out, *v)
			}
		}
	}
	return out
}

// budgetTotals is b's monthly total and whether any resource in it
// couldn't be priced.
func budgetTotals(b cost.Breakdown) budget.Totals {
	t := budget.Totals{Monthly: b.Monthly}
	var walk func([]cost.Breakdown)
	walk = func(nodes []cost.Breakdown) {
		for _, n := range nodes {
			if n.Unavailable {
				t.SomeUnpriced = true
				return
			}
			walk(n.Children)
		}
	}
	walk(b.Children)
	return t
}

// flowLogsHook carries what --flow-logs needs from the analyze command:
// where the price catalog is, and where to write the priced render view.
type flowLogsHook struct {
	pricesPath, priceOverridesPath string
	view                           *tree.MeasuredDataTransferView
}

// withUsagePreEstimateHooks is loadAndEstimate's usageOverride for
// --with-usage (and --flow-logs when flowLogs is non-nil).
func withUsagePreEstimateHooks(stackName, accountsPath string, flowLogs *flowLogsHook) func(model.Infrastructure, string) (model.Infrastructure, error) {
	opts := edition.PreEstimateOptions{StackName: stackName, AccountsPath: accountsPath}
	if flowLogs != nil {
		opts.FlowLogs = true
		opts.PricesPath = flowLogs.pricesPath
		opts.PriceOverridesPath = flowLogs.priceOverridesPath
		opts.View = flowLogs.view
	}
	return edition.Current().Usage().PreEstimateHook(opts)
}

// fetchUsageRecommendations is --with-usage's FinOps step, called from
// computeFinOpsSelection only when cfg.withUsage is set.
func fetchUsageRecommendations(infra model.Infrastructure, pricesPath, priceOverridesPath, accountsPath string) ([]finops.Recommendation, map[[2]string]bool) {
	return edition.Current().Usage().Recommendations(infra, pricesPath, priceOverridesPath, accountsPath)
}

// fetchDiscountCoverage is --with-usage's Savings Plan / reservation
// coverage step.
func fetchDiscountCoverage(infra model.Infrastructure, pricesPath, priceOverridesPath, accountsPath string, treeTotalMonthly float64) finops.CoverageResult {
	return edition.Current().Usage().Coverage(infra, pricesPath, priceOverridesPath, accountsPath, treeTotalMonthly)
}

// reconcileOptions carries the --reconcile* flags into fetchReconciliation.
type reconcileOptions struct {
	days         int    // 0 => the edition's default lookback
	tagKey       string // "" => no per-tag roll-up
	forceRefresh bool
	accountsPath string
}

// fetchReconciliation is --reconcile: what the account was actually billed,
// lined up against the estimate tree.
func fetchReconciliation(infra model.Infrastructure, breakdown cost.Breakdown, opts reconcileOptions) reconcile.ReconcileResult {
	return edition.Current().Usage().Reconcile(infra, breakdown, edition.ReconcileOptions{
		Days:         opts.days,
		TagKey:       opts.tagKey,
		ForceRefresh: opts.forceRefresh,
		AccountsPath: opts.accountsPath,
	})
}

// printCredentialFallbackNotices prints, on every tier, which `data`
// lookups a credential-free plan answered with stand-in values
// (parser.TakeStandInData): the estimate rests on them, an
// Availability Zone list above all. Then it surfaces
// parser.TakeCredentialFallbackNotice
// (set when a .tf provider's own AWS auth failed and CloudCostTree
// transparently retried with throwaway credentials — see
// retryPlanCredentialFree in pkg/parser/parser.go) only on Roots. The fallback
// itself always runs regardless of license tier -- a static cost preview
// never depended on real AWS credentials in the first place, Free or Roots --
// but the notice's actual advice ("point AWS_PROFILE at valid credentials")
// only matters to someone who could use --with-usage, i.e. Roots. Showing it
// on Free just reads as an alarming, unactionable error about a real AWS
// account Free never needed in the first place. Must be called once, right
// after every parser.LoadInfrastructure (family) call — see
// TakeCredentialFallbackNotice's own doc comment for why this is a pop, not
// a plain getter.
func printCredentialFallbackNotices() {
	standIn, fallback := takeLoadNotices()
	if standIn != "" {
		printNotice(os.Stderr, "note", "%s", standIn)
	}
	if fallback != "" {
		printNotice(os.Stderr, "warning", "%s", fallback)
	}
}

// takeStandInNotice pops parser.TakeStandInData's notice. A variable so
// tests can stand in for a credential-free plan without running Terraform.
var takeStandInNotice = func() string { return parser.TakeStandInData().Notice }

// takeLoadNotices pops the notices the last parser.LoadInfrastructure
// left (see printCredentialFallbackNotices): the stand-in notice, or the one
// about what was left out of a template (SAM resources, loops), on every
// tier, the credential-fallback one only on Roots ("" on Free).
func takeLoadNotices() (standIn, fallback string) {
	standIn = takeStandInNotice()
	// Never both: one is about a plan, the other about a template.
	if sam := parser.TakeSAMNotice(); sam != "" {
		standIn = sam
	}
	if loops := parser.TakeLoopNotice(); loops != "" {
		if standIn != "" {
			loops = i18n.Join([]string{standIn, loops}, " ")
		}
		standIn = loops
	}
	fallback = parser.TakeCredentialFallbackNotice()
	if !isPro() {
		fallback = ""
	}
	return standIn, fallback
}

// takeStandInNoticeForReply is printCredentialFallbackNotices for a caller
// that hands the stand-in notice to someone instead of printing it: the MCP
// tools put it in their reply, since an assistant never sees the server's
// stderr. The Roots fallback warning still goes to stderr, as before.
func takeStandInNoticeForReply() string {
	standIn, fallback := takeLoadNotices()
	if fallback != "" {
		printNotice(os.Stderr, "warning", "%s", fallback)
	}
	return standIn
}

// writeWhatIfChanges is --write-changes: the call into pkg/writeback that
// writes the simulated change into a new directory (the original input is
// never modified). A writeback error (unsupported input format, an
// unwritable output directory, ...) is reported as a warning — this is an
// addition on top of an already-complete report, not something that should
// fail the run.
func writeWhatIfChanges(cfg cliConfig, changes []tree.TargetChange, original, simulated model.Infrastructure) {
	result, err := writeback.GenerateChangedFilesFrom(cfg.configPath, cfg.writeChangesPath, changes, original, simulated)
	if err != nil {
		printNotice(os.Stderr, "warning", "--write-changes: %v", err)
		return
	}

	fmt.Fprintln(os.Stderr, "\n"+i18n.T("--write-changes: %d change(s) written, %d skipped -> %s", len(result.Written), len(result.Skipped), result.OutDir))
	if len(result.Skipped) > 0 {
		fmt.Fprintln(os.Stderr, i18n.T("  see %s for what couldn't be safely applied and why", filepath.Join(result.OutDir, "WHATIF_CHANGES.md")))
	}
}
