// Package edition is the seam between the open-source CloudCostTree core and
// an optional closed edition linked into the same binary.
//
// The core never reads an AWS account, never evaluates governance policies,
// never narrows IAM Resource ARNs and never deals with licenses: it asks the
// registered Edition. A plain build of the core runs with the open-source
// stub below, which keeps every such feature soft-degraded (a one-line note,
// the rest of the report unaffected). The official CloudCostTree build
// registers its own Edition from an init function before main runs.
package edition

import (
	"io"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
	"github.com/rulssss/cloudcosttree/cli/pkg/reconcile"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

// Edition is everything the core delegates to the linked edition.
type Edition interface {
	// Name is "open-source" for the stub, or the edition's own name.
	Name() string
	// Active reports whether the edition's paid features are unlocked for
	// this run (a valid Roots license, for the official build).
	Active() bool
	// Startup runs once per invocation, after the command line is parsed
	// and before the command itself runs.
	Startup()
	Usage() Usage
	Governance() Governance
	IAM() IAMScoper
	// Command returns the edition-provided command group called name
	// ("license", "policy", "guard"), or false when this edition has none.
	Command(name string) (Command, bool)
}

// OrgReporter is an optional Edition capability, found with a type
// assertion on Current(): the organization report (many stacks in one
// report), behind the MCP server's org_report tool. summary is a few plain
// lines an assistant reads first; doc is the report itself, encodable as
// JSON. An edition without it makes the tool say where to get it.
type OrgReporter interface {
	OrgReport(orgFile, pricesPath string) (summary string, doc any, err error)
}

// RoleComparer is an optional Edition capability, found like OrgReporter:
// "iam --used-by", which compares what the scanned infrastructure needs with
// what a role of the user's AWS account has and has used.
type RoleComparer interface {
	CompareRole(needed iam.Result, roleARN string) (RoleComparison, error)
}

// RoleComparison is RoleComparer's report. It also encodes as JSON.
type RoleComparison interface {
	RenderText(w io.Writer)
}

// PreEstimateFunc rewrites an infrastructure before it is priced. region
// is the inferred pricing region (may be "").
type PreEstimateFunc func(infra model.Infrastructure, region string) (model.Infrastructure, error)

// PreEstimateOptions configures Usage.PreEstimateHook.
type PreEstimateOptions struct {
	StackName    string // -stack-name (CloudFormation only)
	AccountsPath string // --accounts
	// FlowLogs enables --flow-logs; PricesPath, PriceOverridesPath
	// and View are only used then.
	FlowLogs           bool
	PricesPath         string
	PriceOverridesPath string
	// View receives the measured data-transfer render view (--flow-logs).
	View *tree.MeasuredDataTransferView
}

// ReconcileOptions carries the --reconcile* flags.
type ReconcileOptions struct {
	Days         int    // 0 => the edition's default lookback
	TagKey       string // "" => no per-tag roll-up
	ForceRefresh bool
	AccountsPath string
}

// Usage is --with-usage / --flow-logs / --reconcile / --accounts /
// -stack-name: everything that reads the user's own AWS account.
type Usage interface {
	// PreEstimateHook returns the step that enriches an infrastructure
	// with live account data before it is priced.
	PreEstimateHook(PreEstimateOptions) PreEstimateFunc
	// Recommendations returns the usage-based FinOps recommendations and
	// every (type, instance type) group real reserved-coverage data was
	// found for (see the core's suppressRedundantReservedCandidates).
	Recommendations(infra model.Infrastructure, pricesPath, priceOverridesPath, accountsPath string) ([]finops.Recommendation, map[[2]string]bool)
	// Coverage matches the account's Savings Plans / reservations against
	// infra's steady-state capacity.
	Coverage(infra model.Infrastructure, pricesPath, priceOverridesPath, accountsPath string, treeTotalMonthly float64) finops.CoverageResult
	// Reconcile lines the estimate up against what the account was billed.
	Reconcile(infra model.Infrastructure, breakdown cost.Breakdown, opts ReconcileOptions) reconcile.ReconcileResult
}

// Governance is policy evaluation (policies.yaml) and the per-change budget
// cap. The total cap (--max-monthly-cost) is not here: the core enforces it
// on every edition (see pkg/budget).
type Governance interface {
	// IncreaseCap reports whether this edition enforces
	// --max-monthly-increase (pkg/budget.CheckIncrease); when it doesn't,
	// it prints its own one-line note saying so.
	IncreaseCap() bool
	// Evaluate resolves, loads and evaluates the policies for a report and
	// returns the violations and whether any blocks. baseline is the
	// infrastructure a diff compares against (nil outside a diff), for the
	// policies that judge a change rather than a state. The costs the
	// policies read have priceOverridesPath's discounts ("" for none), like
	// the report's.
	Evaluate(infra model.Infrastructure, pricesPath, priceOverridesPath, policiesPath string, baseline *model.Infrastructure, quiet bool) ([]policy.Violation, bool)
	// Check is Evaluate for a caller that has to know what happened (the
	// MCP server, whose reader never sees stderr): policiesPath is
	// required, nothing is looked up, nothing is printed, and a file that
	// can't be loaded or evaluated is an error rather than "no violations".
	Check(infra model.Infrastructure, pricesPath, priceOverridesPath, policiesPath string, baseline *model.Infrastructure) (PolicyCheck, error)
	// CheckLoadable reports an error when an explicitly named policies
	// file can't be loaded (ci check / ci diff are the build gate).
	CheckLoadable(path string) error
}

// PolicyCheck is what Governance.Check found.
type PolicyCheck struct {
	// Enforced is false when this edition or plan doesn't evaluate
	// policies: the rest is then empty, which is not a pass.
	Enforced bool
	// Policies is how many the file declares.
	Policies   int
	Violations []policy.Violation
	// Skipped has one line per policy that couldn't apply to this run.
	Skipped []string
}

// IAMScoper narrows an IAM policy's Resource to the deployment's ARNs.
type IAMScoper interface {
	// Scope builds the ARN-scoped policy document. Only called when the
	// edition is Active.
	Scope(result iam.Result, opts iam.ARNOptions) (iam.Document, []iam.ScopeNote)
	// Scopable is how many mapped instances scoping could narrow, or -1
	// when this edition can't tell.
	Scopable(result iam.Result) int
	// Review flags cost-heavy permissions in the IAM policies the
	// configuration itself declares for its application (e.g. a DynamoDB
	// Scan over a whole table). Only called when the edition is Active; the
	// open-source edition returns nothing.
	Review(policies []iam.DeclaredPolicy, opts iam.ReviewOptions) []iam.CostFinding
}

// Command is an edition-provided command group.
type Command interface {
	// Parse parses the arguments after the command name. It returns
	// run == nil when parsing alone finished the command: ok is true
	// after printing help, false after a usage error (exit status 1).
	// Otherwise run is called once the core has run Startup, and its
	// result is the process exit status.
	Parse(args []string) (run func() int, ok bool)
}

// Colors are the ANSI sequences the core is using for this run (empty
// strings when color is disabled).
type Colors struct {
	Bold, Yellow, Reset string
}

// Host is what the core lends an edition, so edition code reports errors,
// notices and estimates exactly like the rest of the CLI.
type Host interface {
	PrintError(format string, args ...any)
	PrintNotice(w io.Writer, label, format string, args ...any)
	Colors() Colors
	NormalizeLongFlags(args []string) []string
	OpenURL(rawURL string) error
	AutoRefreshPriceCatalog(pricesPath string) string
	ValidateConfigPath(path string) error
	LoadAndEstimate(configPath, pricesPath, paramsPath, usagePath, priceOverridesPath string, override PreEstimateFunc) (model.Infrastructure, cost.Breakdown, error)
	// LoadAndEstimateNoted is LoadAndEstimate returning the notice about
	// the data lookups answered with stand-in values, or what was left
	// out of a template (parser.SplitNotice), "" when there were none, instead of
	// printing it.
	LoadAndEstimateNoted(configPath, pricesPath, paramsPath, usagePath, priceOverridesPath string) (model.Infrastructure, cost.Breakdown, string, error)
	// InputNotes says what in the local files changed nothing or isn't
	// known: a misspelled name would otherwise be ignored in silence.
	InputNotes(pricesPath, paramsPath, usagePath, priceOverridesPath string, infras ...model.Infrastructure) []string
	InferRegion(infra model.Infrastructure) string
	CollectRegions(infra model.Infrastructure) []string
	// Version is this binary's release ("v0.2.32", or "dev" for an
	// unstamped build), as `cloudcosttree version` prints it.
	Version() string
}

var (
	current Edition = openSource{}
	host    Host
)

// Register installs e as the edition for this process. Called from an
// init function of the edition's own package.
func Register(e Edition) { current = e }

// Current returns the registered edition (the open-source stub by default).
func Current() Edition { return current }

// Swap installs e and returns the previous edition. For tests.
func Swap(e Edition) Edition {
	prev := current
	current = e
	return prev
}

// SetHost installs the core's Host. Called by the CLI's own init.
func SetHost(h Host) { host = h }

// CurrentHost returns the Host installed by SetHost (nil before that).
func CurrentHost() Host { return host }
