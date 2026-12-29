package tree

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// This file builds the typed values assigned to export.Document.JSON for
// FormatJSON. Unlike the Summary/Table/Row values built in export.go (shared,
// formatted display strings for Markdown/CSV/HTML/PR-comment — "$109.50",
// "(free)", uppercase "EC2"), these carry real numbers, the resource's own
// lowercase type, and a genuinely nested resource tree, since that's what a
// program consuming the JSON actually wants.

// resourceCostNode is one entry in a tree-mode "resources" array. It embeds
// model.Resource (already tagged with clean, lowercase, omitempty JSON
// field names: type, name, instance_type, volume_type, iops, ...) so every
// attribute actually set on the resource is available, then adds its cost
// and its own Children — which shadows model.Resource's own Children field
// (same JSON name, but that one holds the pre-cost config tree, not this
// node's cost-bearing children).
type resourceCostNode struct {
	model.Resource
	HourlyUSD  float64 `json:"hourly_usd"`
	WeeklyUSD  float64 `json:"weekly_usd"`
	MonthlyUSD float64 `json:"monthly_usd"`
	Free       bool    `json:"free"`
	// NotAvailable is true when the price catalog has no rate for this
	// resource's exact configuration in its pricing region (see
	// cost.Breakdown.Unavailable) — HourlyUSD/WeeklyUSD/MonthlyUSD are 0 as
	// a placeholder, not a real "this resource is free" price.
	NotAvailable bool `json:"not_available,omitempty"`
	// NotAvailableReason is the human-readable reason the catalog couldn't
	// price this resource (cost.Breakdown.UnavailableReason with the
	// ": no price available for this configuration" sentinel tail trimmed) —
	// present only alongside NotAvailable.
	NotAvailableReason string `json:"not_available_reason,omitempty"`
	// AssumedVolume is true when this resource's price came from a flat,
	// assumed-usage-volume catalog fallback rather than its own real
	// declared/measured usage (see cost.Breakdown.AssumedVolume) --
	// HourlyUSD/WeeklyUSD/MonthlyUSD are still a real dollar figure, just
	// not one grounded in this resource's actual traffic. Deliberately
	// tier/flag-agnostic (see AssumedVolumeReason) -- pair with the
	// top-level treeJSON.Tier/WithUsage to word the right nudge, the same
	// way the CLI console renderer's assumedVolumeTrailer does.
	AssumedVolume bool `json:"assumed_volume,omitempty"`
	// AssumedVolumeReason is a short human description of the assumed
	// baseline (e.g. "1M requests/month"), present only alongside
	// AssumedVolume.
	AssumedVolumeReason string `json:"assumed_volume_reason,omitempty"`
	// AssumedNotMeasurable marks an AssumedVolume baseline --with-usage
	// can't replace (a size no IaC attribute declares: an S3 bucket's GB, an
	// ECS task size), so a consumer doesn't suggest --with-usage for it
	// (cost.Breakdown.AssumedNotMeasurable; the console renderer already
	// skips that nudge).
	AssumedNotMeasurable bool `json:"assumed_not_measurable,omitempty"`
	// MonthlyRangeLowUSD/HighUSD are a confidence range around MonthlyUSD,
	// present only when cost.Breakdown.HasMonthlyRange is true — real
	// measured --with-usage variance (see cost.PriceCatalog.
	// UsageBasedMonthlyRange's doc comment), never an invented +/-X% band.
	// Omitted entirely (not present as 0/0) when there's no real variance
	// to report, so a consumer can tell "no range available" apart from
	// "a genuinely zero-width range."
	MonthlyRangeLowUSD  float64            `json:"monthly_range_low_usd,omitempty"`
	MonthlyRangeHighUSD float64            `json:"monthly_range_high_usd,omitempty"`
	Merged              int                `json:"merged_count,omitempty"`
	Children            []resourceCostNode `json:"children,omitempty"`
}

func buildResourceCostNodes(nodes []cost.Breakdown) []resourceCostNode {
	ordered := orderBreakdowns(nodes)

	result := make([]resourceCostNode, 0, len(ordered))
	for _, node := range ordered {
		costNode := resourceCostNode{
			Resource:      node.Resource,
			HourlyUSD:     round2(node.Hourly),
			WeeklyUSD:     round2(node.Weekly),
			MonthlyUSD:    round2(node.Monthly),
			Free:          !node.Unavailable && node.Hourly <= 0 && node.Weekly <= 0 && node.Monthly <= 0,
			NotAvailable:  node.Unavailable,
			AssumedVolume: node.AssumedVolume,
			Merged:        mergedCount(node.Merged),
			Children:      buildResourceCostNodes(node.Children),
		}
		if node.Unavailable {
			costNode.NotAvailableReason = trimUnpricedSentinel(node.UnavailableReason)
		}
		if node.AssumedVolume {
			costNode.AssumedVolumeReason = node.AssumedVolumeReason
			costNode.AssumedNotMeasurable = node.AssumedNotMeasurable
		}
		if node.HasMonthlyRange {
			costNode.MonthlyRangeLowUSD = round2(node.MonthlyRangeLow)
			costNode.MonthlyRangeHighUSD = round2(node.MonthlyRangeHigh)
		}
		result = append(result, costNode)
	}
	return result
}

// costDistributionEntry is one ranked entry of a "cost_distribution" array.
// Unlike the Markdown/HTML cost distribution table, this is never rolled up
// into a synthetic "others" bucket: a program consuming JSON wants the full
// ranked list of real resources, not a display-only summarization.
type costDistributionEntry struct {
	Rank     int    `json:"rank"`
	Resource string `json:"resource"`
	// Type is the resource's own type (e.g. "ecs_service"), additive and
	// omitted when unknown: two different resources can share one display
	// label ("api (module.ecs)" for both an ECS service and its task
	// definition), and a consumer like the VS Code extension's legend needs
	// it to tell them apart.
	Type       string  `json:"type,omitempty"`
	PctOfTotal float64 `json:"pct_of_total"`
	MonthlyUSD float64 `json:"monthly_usd"`
}

func buildCostDistributionEntries(breakdown cost.Breakdown) []costDistributionEntry {
	total := breakdown.Monthly
	drivers := flattenBreakdowns(breakdown.Children)

	filtered := make([]cost.Breakdown, 0, len(drivers))
	for _, d := range drivers {
		if d.Monthly > 0 {
			filtered = append(filtered, d)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].Monthly > filtered[j].Monthly })

	entries := make([]costDistributionEntry, 0, len(filtered))
	for i, d := range filtered {
		pct := 0.0
		if total > 0 {
			pct = d.Monthly / total * 100
		}
		entries = append(entries, costDistributionEntry{
			Rank:       i + 1,
			Resource:   driverLabel(d.Resource),
			Type:       d.Resource.Type,
			PctOfTotal: round2(pct),
			MonthlyUSD: round2(d.Monthly),
		})
	}
	return entries
}

// scoreJSON is the Cost Score (see pkg/score) shape shared by every
// Build*Document's JSON payload below.
type scoreJSON struct {
	Numeric   int                       `json:"numeric"`
	Grade     string                    `json:"grade"`
	Breakdown []scoreBreakdownEntryJSON `json:"breakdown,omitempty"`
}

// scoreBreakdownEntryJSON mirrors score.BreakdownEntry — a real subtotal
// of the same penalty math behind Numeric, never an invented category.
type scoreBreakdownEntryJSON struct {
	Label  string `json:"label"`
	Points int    `json:"points"`
	Count  int    `json:"count"`
}

// treeJSON is the FormatJSON shape for tree mode (BuildTreeDocument).
type treeJSON struct {
	Title             string    `json:"title"`
	GeneratedAt       time.Time `json:"generated_at"`
	Provider          string    `json:"provider"`
	Environment       string    `json:"environment"`
	SourceFile        string    `json:"source_file"`
	TotalResources    int       `json:"total_resources"`
	BillableResources int       `json:"billable_resources"`
	MonthlyUSD        float64   `json:"monthly_usd"`
	DailyUSD          float64   `json:"daily_usd"`
	HourlyUSD         float64   `json:"hourly_usd"`
	// TotalMonthlyRangeLow/HighUSD span ±1 combined standard deviation
	// around MonthlyUSD (see cost.sumBreakdownStdDev) — present only when
	// --with-usage produced real measured usage variance, omitted entirely
	// otherwise so "no range" is distinguishable from a zero-width one.
	TotalMonthlyRangeLowUSD  float64 `json:"total_monthly_range_low_usd,omitempty"`
	TotalMonthlyRangeHighUSD float64 `json:"total_monthly_range_high_usd,omitempty"`
	// PricingBasis names what every dollar figure in this payload is
	// measured against. "list_on_demand" = AWS on-demand list price before
	// any commitment discount, credit or tax.
	PricingBasis         string                    `json:"pricing_basis"`
	CommitmentCoverage   *commitmentCoverageJSON   `json:"commitment_coverage,omitempty"`
	Reconciliation       *reconcileJSON            `json:"reconciliation,omitempty"`
	MeasuredDataTransfer *measuredDataTransferJSON `json:"measured_data_transfer,omitempty"`
	Resources            []resourceCostNode        `json:"resources"`
	CostDistribution     []costDistributionEntry   `json:"cost_distribution"`
	Score                scoreJSON                 `json:"score"`
	Tier                 string                    `json:"tier"`
	// WithUsage is true when this run passed --with-usage. Read together
	// with each resource's assumed_volume/tier to decide the right nudge to
	// show for a resource still priced from an assumed baseline: Free ->
	// upgrade, Roots without this flag -> pass it, Roots with it already on ->
	// no CloudWatch data was available this run (see resourceCostNode's
	// AssumedVolume doc comment).
	WithUsage        bool                  `json:"with_usage"`
	FinOps           *finopsJSON           `json:"finops,omitempty"`
	PolicyViolations []policyViolationJSON `json:"policy_violations,omitempty"`
}

// commitmentCoverageJSON mirrors finops.CoverageResult for --with-usage
// runs: the steady-state EC2/RDS subtotal at list price vs. what the
// account's held Savings Plans / Reserved Instances actually bill it, kept
// separate from the top-level monthly_usd figure (never blended).
type commitmentCoverageJSON struct {
	SteadyStateListMonthlyUSD      float64               `json:"steady_state_list_monthly_usd"`
	SteadyStateEffectiveMonthlyUSD float64               `json:"steady_state_effective_monthly_usd"`
	CommitmentSavingsMonthlyUSD    float64               `json:"commitment_savings_monthly_usd"`
	WholeStackListMonthlyUSD       float64               `json:"whole_stack_list_monthly_usd,omitempty"`
	WholeStackEffectiveMonthlyUSD  float64               `json:"whole_stack_effective_monthly_usd,omitempty"`
	Covered                        []coveredResourceJSON `json:"covered,omitempty"`
	SavingsPlans                   []savingsPlanJSON     `json:"savings_plans,omitempty"`
}

type coveredResourceJSON struct {
	Resource            string  `json:"resource"`
	UnitsCovered        int     `json:"units_covered"`
	UnitsDeclared       int     `json:"units_declared"`
	ListMonthlyUSD      float64 `json:"list_monthly_usd"`
	EffectiveMonthlyUSD float64 `json:"effective_monthly_usd"`
	Source              string  `json:"source"`
}

type savingsPlanJSON struct {
	Type                 string  `json:"type"`
	CommitmentMonthlyUSD float64 `json:"commitment_monthly_usd"`
	EC2InstanceFamily    string  `json:"ec2_instance_family,omitempty"`
	Expires              string  `json:"expires,omitempty"`
}

// comparisonJSON is the FormatJSON shape for diff mode (BuildComparisonDocument).
type comparisonJSON struct {
	Title              string                  `json:"title"`
	GeneratedAt        time.Time               `json:"generated_at"`
	Provider           string                  `json:"provider"`
	Environment        string                  `json:"environment"`
	BaselineFile       string                  `json:"baseline_file"`
	CurrentFile        string                  `json:"current_file"`
	BaselineMonthlyUSD float64                 `json:"baseline_monthly_usd"`
	CurrentMonthlyUSD  float64                 `json:"current_monthly_usd"`
	DeltaMonthlyUSD    float64                 `json:"delta_monthly_usd"`
	DeltaPct           float64                 `json:"delta_pct"`
	Added              []comparisonChangeJSON  `json:"added"`
	Modified           []comparisonChangeJSON  `json:"modified"`
	Removed            []comparisonChangeJSON  `json:"removed"`
	CurrentTree        []resourceDiffNode      `json:"current_tree"`
	CostDistribution   []costDistributionEntry `json:"cost_distribution"`
	Score              scoreJSON               `json:"score"`
	Tier               string                  `json:"tier"`
	// WithUsage: this run passed --with-usage (see treeJSON.WithUsage).
	WithUsage bool        `json:"with_usage"`
	FinOps    *finopsJSON `json:"finops,omitempty"`
	// FinOpsChange is the FinOps section for the resources the diff adds or
	// modifies only (see ChangeScope), with its own total; FinOps above
	// stays the whole current infrastructure, each entry marked in_change.
	FinOpsChange     *finopsJSON           `json:"finops_change,omitempty"`
	PolicyViolations []policyViolationJSON `json:"policy_violations,omitempty"`
	Reconciliation   *reconcileJSON        `json:"reconciliation,omitempty"`
}

type comparisonChangeJSON struct {
	Resource        string  `json:"resource"`
	DeltaMonthlyUSD float64 `json:"delta_monthly_usd"`
}

func buildComparisonChangeJSON(changes []resourceChange) []comparisonChangeJSON {
	out := make([]comparisonChangeJSON, 0, len(changes))
	for _, c := range changes {
		out = append(out, comparisonChangeJSON{Resource: c.SummaryLabel, DeltaMonthlyUSD: round2(c.DeltaMonthly)})
	}
	return out
}

// resourceDiffNode is one entry in a diff mode "current_tree" array: the
// current resource's own fields/cost, plus whether it changed vs. baseline
// and by how much.
type resourceDiffNode struct {
	model.Resource
	MonthlyUSD      float64 `json:"monthly_usd"`
	Free            bool    `json:"free"`
	Changed         bool    `json:"changed"`
	DeltaMonthlyUSD float64 `json:"delta_monthly_usd,omitempty"`
	// NotAvailable: the catalog has no rate for this resource (see
	// resourceCostNode's own fields): MonthlyUSD 0 is a placeholder.
	NotAvailable       bool   `json:"not_available,omitempty"`
	NotAvailableReason string `json:"not_available_reason,omitempty"`
	// AssumedVolume/AssumedVolumeReason/AssumedNotMeasurable: see
	// resourceCostNode's own fields.
	AssumedVolume        bool   `json:"assumed_volume,omitempty"`
	AssumedVolumeReason  string `json:"assumed_volume_reason,omitempty"`
	AssumedNotMeasurable bool   `json:"assumed_not_measurable,omitempty"`
	// MonthlyRangeLowUSD/HighUSD — see resourceCostNode's own doc comment
	// for what these mean and why they're omitted (not zero-valued) when
	// there's no real measured variance.
	MonthlyRangeLowUSD  float64            `json:"monthly_range_low_usd,omitempty"`
	MonthlyRangeHighUSD float64            `json:"monthly_range_high_usd,omitempty"`
	Children            []resourceDiffNode `json:"children,omitempty"`
}

// buildResourceDiffNodes mirrors buildComparisonTreeRows' path/key bookkeeping
// (see comparison.go's renderComparisonNode) so a node's Changed lookup
// matches the same hierarchical key used by the console renderer.
func buildResourceDiffNodes(nodes []cost.Breakdown, path []string, currentChangeBy map[string]resourceChange) []resourceDiffNode {
	keyed := keyComparisonNodes(nodes, path)

	result := make([]resourceDiffNode, 0, len(keyed))
	for _, k := range keyed {
		node, currentPath, key := k.node, k.path, k.key

		// node.Monthly (own-node cost, not aggregateMonthly's self+every-
		// descendant subtree total) matches tree-mode's buildResourceCostNodes
		// above -- diff-mode's CSV/JSON export has a depth column that
		// invites summing rows into a real total, and a parent's aggregate
		// figure double-counted its own children's cost when summed that
		// way (e.g. a VPC node showing its NAT Gateway child's cost AND the
		// NAT Gateway's own row showing that same cost again).
		monthly := node.Monthly
		diffNode := resourceDiffNode{
			Resource:     node.Resource,
			MonthlyUSD:   round2(monthly),
			Free:         !node.Unavailable && monthly <= 0,
			NotAvailable: node.Unavailable,
			Children:     buildResourceDiffNodes(node.Children, currentPath, currentChangeBy),
		}
		if node.Unavailable {
			diffNode.NotAvailableReason = trimUnpricedSentinel(node.UnavailableReason)
		}
		if node.AssumedVolume {
			diffNode.AssumedVolume = true
			diffNode.AssumedVolumeReason = node.AssumedVolumeReason
			diffNode.AssumedNotMeasurable = node.AssumedNotMeasurable
		}
		if node.HasMonthlyRange {
			diffNode.MonthlyRangeLowUSD = round2(node.MonthlyRangeLow)
			diffNode.MonthlyRangeHighUSD = round2(node.MonthlyRangeHigh)
		}
		if change, changed := currentChangeBy[key]; changed {
			diffNode.Changed = true
			diffNode.DeltaMonthlyUSD = round2(change.DeltaMonthly)
		}
		result = append(result, diffNode)
	}
	return result
}

// whatIfJSON is the FormatJSON shape for what-if mode (BuildWhatIfDocument).
type whatIfJSON struct {
	Title            string    `json:"title"`
	GeneratedAt      time.Time `json:"generated_at"`
	Provider         string    `json:"provider"`
	Environment      string    `json:"environment"`
	SourceFile       string    `json:"source_file"`
	OriginalTotalUSD float64   `json:"original_total_usd"`
	NewTotalUSD      float64   `json:"new_total_usd"`
	DeltaTotalUSD    float64   `json:"delta_total_usd"`
	DeltaPct         float64   `json:"delta_pct"`
	// SomeNotAvailable mirrors WhatIfReport.SomeNotAvailable: true when at
	// least one resource (see each Resources[].not_available) couldn't be
	// priced, meaning NewTotalUSD/DeltaTotalUSD exclude its real cost
	// rather than reflecting "unknown" — a consumer of this JSON should not
	// treat those totals as complete when this is true.
	SomeNotAvailable bool                  `json:"some_not_available,omitempty"`
	ChangesApplied   []whatIfChangeJSON    `json:"changes_applied"`
	Resources        []resourceWhatIfNode  `json:"resources"`
	Score            scoreJSON             `json:"score"`
	Tier             string                `json:"tier"`
	FinOps           *finopsJSON           `json:"finops,omitempty"`
	PolicyViolations []policyViolationJSON `json:"policy_violations,omitempty"`
}

type whatIfChangeJSON struct {
	Flag            string  `json:"flag"`
	Value           string  `json:"value,omitempty"`
	Target          string  `json:"target"`
	DeltaMonthlyUSD float64 `json:"delta_monthly_usd"`
}

func buildWhatIfChangeJSON(changes []WhatIfChange) []whatIfChangeJSON {
	out := make([]whatIfChangeJSON, 0, len(changes))
	for _, c := range changes {
		out = append(out, whatIfChangeJSON{
			Flag:            c.Flag,
			Value:           strings.TrimSpace(c.Value),
			Target:          c.Target,
			DeltaMonthlyUSD: round2(c.DeltaMonthly),
		})
	}
	return out
}

// resourceWhatIfNode is one entry in a what-if mode "resources" array: the
// simulated resource's own fields/cost, plus its simulated delta (0 when the
// change didn't affect this particular resource).
type resourceWhatIfNode struct {
	model.Resource
	MonthlyUSD   float64 `json:"monthly_usd"`
	Free         bool    `json:"free"`
	NotAvailable bool    `json:"not_available,omitempty"`
	// NotAvailableReason: see resourceCostNode's own field.
	NotAvailableReason string  `json:"not_available_reason,omitempty"`
	DeltaMonthlyUSD    float64 `json:"delta_monthly_usd,omitempty"`
	Merged             int     `json:"merged_count,omitempty"`
	// AssumedVolume/AssumedVolumeReason/AssumedNotMeasurable: see
	// resourceCostNode's own fields.
	AssumedVolume        bool                 `json:"assumed_volume,omitempty"`
	AssumedVolumeReason  string               `json:"assumed_volume_reason,omitempty"`
	AssumedNotMeasurable bool                 `json:"assumed_not_measurable,omitempty"`
	Children             []resourceWhatIfNode `json:"children,omitempty"`
}

func buildResourceWhatIfNodes(nodes []whatIfDisplayNode) []resourceWhatIfNode {
	ordered := orderWhatIfDisplayNodes(nodes)

	result := make([]resourceWhatIfNode, 0, len(ordered))
	for _, node := range ordered {
		// node.Monthly/node.Delta (own-node, not aggregateWhatIfMonthly/
		// aggregateWhatIfDelta's self+every-descendant subtree total) match
		// tree-mode's buildResourceCostNodes -- see buildResourceDiffNodes'
		// identical fix above for why an aggregate figure here double-counts
		// when a consumer sums rows via this export's depth column.
		monthly := node.Monthly
		delta := node.Delta

		// A NotAvailable node's monthly/delta are placeholder zeros, not real
		// priced values (see estimateWhatIfResource) — reporting free=true or
		// a nonzero delta here would read as "this got cheaper/free", when
		// what actually happened is the new configuration couldn't be priced
		// at all.
		deltaUSD := 0.0
		if !node.NotAvailable && math.Abs(delta) > 0.00001 {
			deltaUSD = round2(delta)
		}

		result = append(result, resourceWhatIfNode{
			Resource:        node.Resource,
			MonthlyUSD:      round2(monthly),
			Free:            !node.NotAvailable && monthly <= 0,
			NotAvailable:    node.NotAvailable,
			DeltaMonthlyUSD: deltaUSD,
			Merged:          mergedCount(node.Merged),
			Children:        buildResourceWhatIfNodes(node.Children),

			NotAvailableReason:   reasonIf(node.NotAvailable, trimUnpricedSentinel(node.NotAvailableReason)),
			AssumedVolume:        node.AssumedVolume && !node.NotAvailable,
			AssumedVolumeReason:  reasonIf(node.AssumedVolume && !node.NotAvailable, node.AssumedVolumeReason),
			AssumedNotMeasurable: node.AssumedVolume && !node.NotAvailable && node.AssumedNotMeasurable,
		})
	}
	return result
}

func orderWhatIfDisplayNodes(nodes []whatIfDisplayNode) []whatIfDisplayNode {
	ordered := append([]whatIfDisplayNode(nil), nodes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		li := resourceOrderKey(ordered[i].Resource.Type)
		lj := resourceOrderKey(ordered[j].Resource.Type)
		if li != lj {
			return li < lj
		}
		return strings.ToLower(ordered[i].Resource.Name) < strings.ToLower(ordered[j].Resource.Name)
	})
	return ordered
}

// mergedCount returns 0 (omitted from JSON via omitempty) unless merged
// same-label resources were actually summed into this one node, per
// cost.Breakdown.Merged/whatIfDisplayNode.Merged's own "starts at 1" doc.
func mergedCount(merged int) int {
	if merged > 1 {
		return merged
	}
	return 0
}

// tierString is the JSON "tier" value each Build*Document caller passes
// isPro into — a real, authoritative signal (from pkg/license) instead of
// something a consumer (see the VS Code extension's media/main.ts) has to
// infer by scanning finding/notice text for Free-tier upgrade wording.
func tierString(isPro bool) string {
	if isPro {
		return "pro"
	}
	return "free"
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

// rangeLowUSD/rangeHighUSD return the rounded confidence-range bounds of a
// breakdown's total, or 0 when it carries no measured range (so the
// omitempty JSON fields stay absent rather than serializing a fake 0/0).
func rangeLowUSD(b cost.Breakdown) float64 {
	if !b.HasMonthlyRange {
		return 0
	}
	return round2(b.MonthlyRangeLow)
}

func rangeHighUSD(b cost.Breakdown) float64 {
	if !b.HasMonthlyRange {
		return 0
	}
	return round2(b.MonthlyRangeHigh)
}

// deltaPercent mirrors formatSignedPercent/formatDeltaPercent's base==0
// handling, but returns the raw number instead of a formatted "+12.3%" string.
func deltaPercent(base, delta float64) float64 {
	if base == 0 {
		switch {
		case delta == 0:
			return 0
		case delta > 0:
			return 100
		default:
			return -100
		}
	}
	return round2(delta / base * 100)
}

// reasonIf is reason when set, "" otherwise (so omitempty drops it).
func reasonIf(set bool, reason string) string {
	if !set {
		return ""
	}
	return reason
}
