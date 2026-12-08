package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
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

// extraPoliciesForMaxMonthlyCost turns cfg's --max-monthly-cost flag (if
// set) into the synthetic policy runPolicyChecksForReport's extra parameter
// expects. nil when the flag wasn't set, or the edition won't enforce it.
func extraPoliciesForMaxMonthlyCost(cfg cliConfig) []policy.Policy {
	if !cfg.maxMonthlyCostSet {
		return nil
	}
	return edition.Current().Governance().CostCap(cfg.maxMonthlyCost)
}

// runPolicyChecksForReport evaluates the report's policies (policiesPath,
// or the default locations) plus extra against infra, returning the
// violations and whether any of them should fail the run's exit code.
func runPolicyChecksForReport(infra model.Infrastructure, pricesPath, policiesPath string, extra []policy.Policy, quiet bool) ([]policy.Violation, bool) {
	return edition.Current().Governance().Evaluate(infra, pricesPath, policiesPath, extra, quiet)
}

// flowLogsHook carries what --flow-logs needs from the analyze command:
// where the price catalog is, and where to write the priced render view.
type flowLogsHook struct {
	pricesPath string
	view       *tree.MeasuredDataTransferView
}

// withUsagePreEstimateHooks is loadAndEstimate's usageOverride for
// --with-usage (and --flow-logs when flowLogs is non-nil).
func withUsagePreEstimateHooks(stackName, accountsPath string, flowLogs *flowLogsHook) func(model.Infrastructure, string) (model.Infrastructure, error) {
	opts := edition.PreEstimateOptions{StackName: stackName, AccountsPath: accountsPath}
	if flowLogs != nil {
		opts.FlowLogs = true
		opts.PricesPath = flowLogs.pricesPath
		opts.View = flowLogs.view
	}
	return edition.Current().Usage().PreEstimateHook(opts)
}

// fetchUsageRecommendations is --with-usage's FinOps step, called from
// computeFinOpsSelection only when cfg.withUsage is set.
func fetchUsageRecommendations(infra model.Infrastructure, pricesPath, accountsPath string) ([]finops.Recommendation, map[[2]string]bool) {
	return edition.Current().Usage().Recommendations(infra, pricesPath, accountsPath)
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

// printCredentialFallbackNoticeIfPro surfaces parser.TakeCredentialFallbackNotice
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
func printCredentialFallbackNoticeIfPro() {
	notice := parser.TakeCredentialFallbackNotice()
	if notice == "" || !isPro() {
		return
	}
	printNotice(os.Stderr, "warning", "%s", notice)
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

	fmt.Fprintf(os.Stderr, "\n--write-changes: %d change(s) written, %d skipped -> %s\n", len(result.Written), len(result.Skipped), result.OutDir)
	if len(result.Skipped) > 0 {
		fmt.Fprintf(os.Stderr, "  see %s for what couldn't be safely applied and why\n", filepath.Join(result.OutDir, "WHATIF_CHANGES.md"))
	}
}
