package edition

import (
	"fmt"
	"os"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
	"github.com/rulssss/cloudcosttree/cli/pkg/reconcile"
)

// RootsURL is where the open-source build points for the features it leaves
// to the official build.
const RootsURL = "https://cloudcosttree.com/roots"

// openSource is the edition of a plain build of the core: no license, no
// AWS account reads, no policy engine, no ARN scoping. Every such feature
// prints one note and the rest of the run is unaffected.
type openSource struct{}

func (openSource) Name() string                   { return "open-source" }
func (openSource) Active() bool                   { return false }
func (openSource) Startup()                       {}
func (openSource) Usage() Usage                   { return openUsage{} }
func (openSource) Governance() Governance         { return openGovernance{} }
func (openSource) IAM() IAMScoper                 { return openIAM{} }
func (openSource) Command(string) (Command, bool) { return nil, false }

// note prints a notice through the Host when there is one.
func note(format string, args ...any) {
	if h := CurrentHost(); h != nil {
		h.PrintNotice(os.Stderr, "note", format, args...)
		return
	}
	fmt.Fprintln(os.Stderr, "note: "+fmt.Sprintf(format, args...))
}

// usageNoted keeps --with-usage's note to one line per run: the
// pre-estimate hook and the recommendations step both reach it.
var usageNoted bool

func noteWithUsage() {
	if usageNoted {
		return
	}
	usageNoted = true
	note("--with-usage reads live data from your own AWS account, which is part of CloudCostTree Roots (official build): %s — this run continues without it.", RootsURL)
}

type openUsage struct{}

func (openUsage) PreEstimateHook(opts PreEstimateOptions) PreEstimateFunc {
	return func(infra model.Infrastructure, _ string) (model.Infrastructure, error) {
		noteWithUsage()
		if opts.FlowLogs {
			note("--flow-logs reads your VPC Flow Logs, which is part of CloudCostTree Roots (official build): %s — cross-AZ transfer stays unpriced and disclosed.", RootsURL)
		}
		return infra, nil
	}
}

func (openUsage) Recommendations(model.Infrastructure, string, string, string) ([]finops.Recommendation, map[[2]string]bool) {
	noteWithUsage()
	return nil, nil
}

func (openUsage) Coverage(model.Infrastructure, string, string, string, float64) finops.CoverageResult {
	return finops.CoverageResult{}
}

func (openUsage) Reconcile(model.Infrastructure, cost.Breakdown, ReconcileOptions) reconcile.ReconcileResult {
	note("--reconcile reads what AWS actually billed (Cost Explorer), which is part of CloudCostTree Roots (official build): %s — this run shows the estimate only.", RootsURL)
	return reconcile.ReconcileResult{}
}

type openGovernance struct{}

func (openGovernance) IncreaseCap() bool {
	note("--max-monthly-increase (a budget per change) is enforced by CloudCostTree Roots (official build): %s — this run shows the increase but won't enforce it.", RootsURL)
	return false
}

func (openGovernance) Evaluate(_ model.Infrastructure, _, _, policiesPath string, _ *model.Infrastructure, _ bool) ([]policy.Violation, bool) {
	if policiesPath == "" {
		if _, err := os.Stat(policy.DefaultFileName); err != nil {
			return nil, false
		}
	}
	note("Cost guardrails and tag/FinOps policies are evaluated by CloudCostTree Roots (official build): %s — this run stays informational.", RootsURL)
	return nil, false
}

func (openGovernance) Check(model.Infrastructure, string, string, string, *model.Infrastructure) (PolicyCheck, error) {
	return PolicyCheck{}, nil
}

func (openGovernance) CheckLoadable(string) error { return nil }

type openIAM struct{}

func (openIAM) Scope(result iam.Result, _ iam.ARNOptions) (iam.Document, []iam.ScopeNote) {
	return iam.Build(result.Actions), nil
}

func (openIAM) Scopable(iam.Result) int { return -1 }

func (openIAM) Review([]iam.DeclaredPolicy, iam.ReviewOptions) []iam.CostFinding { return nil }
