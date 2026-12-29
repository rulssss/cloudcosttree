package tree

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
	"github.com/rulssss/cloudcosttree/cli/pkg/score"
)

// scoreSummaryKV computes the Cost Score (see pkg/score) for recs/violations
// normalized by resourceCount, and formats it as the shared "Cost Score" row
// every Build*Document below appends to its Summary — recs should be the
// full, uncapped recommendation list (see computeFinOpsSelection's second
// return value), not finopsSel.Entries, so a Free-tier display cap never
// skews the score. Returns the KV alongside the raw score.Score so callers
// can also set it on their JSON payload.
func scoreSummaryKV(recs []finops.Recommendation, violations []policy.Violation, resourceCount int) (export.KV, score.Score) {
	sc := score.Compute(recs, violations, resourceCount)
	return export.KV{Key: i18n.Mark("Cost Score"), Value: fmt.Sprintf("%d/%s", sc.Numeric, sc.Grade)}, sc
}

func scoreJSONOf(sc score.Score) scoreJSON {
	var breakdown []scoreBreakdownEntryJSON
	for _, e := range sc.Breakdown {
		breakdown = append(breakdown, scoreBreakdownEntryJSON{Label: e.Label, Points: e.Points, Count: e.Count})
	}
	return scoreJSON{Numeric: sc.Numeric, Grade: sc.Grade, Breakdown: breakdown}
}

// BuildTreeDocument converts a plain cost tree (the same data Render prints)
// into a format-agnostic export.Document. sourcePath is the infrastructure
// file the cost tree was computed from (e.g. "examples/yaml/aws-basic.yaml"),
// shown in the title instead of infra.Name/environment: the latter is
// already in the Environment summary row below, so repeating it in the
// title is redundant, while the source file is the one bit of context
// that's otherwise missing from the report. finopsSel is the same
// finops.Selection the caller already computed for the console's
// RenderFinOpsRecommendations — passed in rather than recomputed here so a
// quiet, export-only run (no console output) still gets the FinOps section
// without loading the price catalog a second time. violations is the same
// policy evaluation result the caller already computed for the console's
// RenderPolicyViolations (empty when no --policies applied), for the same
// reason.
func BuildTreeDocument(infra model.Infrastructure, breakdown cost.Breakdown, detailed bool, sourcePath string, finopsSel finops.Selection, recs []finops.Recommendation, violations []policy.Violation, isPro bool, withUsage bool) export.Document {
	children, _ := collapseBreakdowns(breakdown.Children, "")
	allNodes := flattenBreakdowns(children)
	billable := countBillableResources(children)

	environment := strings.TrimSpace(infra.Name)
	if environment == "" {
		environment = "production"
	}
	provider := strings.ToUpper(strings.TrimSpace(infra.Provider))
	if provider == "" {
		provider = "AWS"
	}

	scoreKV, sc := scoreSummaryKV(recs, violations, len(allNodes))
	summary := []export.KV{
		{Key: i18n.Mark("Provider"), Value: provider},
		{Key: i18n.Mark("Environment"), Value: environment, Name: true},
		{Key: i18n.Mark("Total resources"), Value: strconv.Itoa(len(allNodes))},
		{Key: i18n.Mark("Billable resources"), Value: strconv.Itoa(billable)},
		{Key: i18n.Mark("Current Total"), Value: i18n.N("%s/month", formatMonthlyUSD(breakdown.Monthly))},
	}
	if breakdown.HasMonthlyRange {
		summary = append(summary, export.KV{
			Key:   i18n.Mark("Total range"),
			Value: i18n.N("%s/month (±1σ measured usage variance)", formatMonthlyRangeUSD(breakdown.MonthlyRangeLow, breakdown.MonthlyRangeHigh)),
		})
	}
	summary = append(summary,
		// Daily derived from the same cost.HoursPerMonth Hourly uses (see
		// renderer.go's identical fix) so the two figures reconcile.
		export.KV{Key: i18n.Mark("Daily"), Value: i18n.N("%s/day", formatSummaryUSD(breakdown.Monthly/cost.HoursPerMonth*24))},
		export.KV{Key: i18n.Mark("Hourly"), Value: i18n.N("%s/hour", formatSummaryUSD(breakdown.Monthly/cost.HoursPerMonth))},
		export.KV{Key: i18n.Mark("Pricing basis"), Value: i18n.N(pricingBasisDisclosure)},
		scoreKV,
	)

	tables := []export.Table{
		{
			Title:   i18n.Mark("Infrastructure Tree"),
			Headers: treeResourceHeaders(detailed),
			Rows:    buildResourceTreeExportRows(children, detailed),
		},
		{
			Title:   i18n.Mark("Cost Distribution"),
			Headers: []string{"#", i18n.Mark("Resource"), i18n.Mark("% of Total"), i18n.Mark("Monthly")},
			Rows:    buildDistributionRows(cost.Breakdown{Monthly: breakdown.Monthly, Children: children}, detailed),
		},
	}

	generatedAt := time.Now()
	title := i18n.N("Infrastructure Cost Tree — %s", sourcePath)
	resourceNodes := buildResourceCostNodes(children)
	distribution := buildCostDistributionEntries(cost.Breakdown{Monthly: breakdown.Monthly, Children: children})

	csvTables := []export.CSVTable{
		{
			Title:   "Summary",
			Headers: []string{"key", "value"},
			Rows: [][]string{
				{"provider", strings.ToLower(provider)},
				{"environment", environment},
				{"source_file", sourcePath},
				{"total_resources", strconv.Itoa(len(allNodes))},
				{"billable_resources", strconv.Itoa(billable)},
				{"monthly_usd", csvFloat(breakdown.Monthly)},
				{"daily_usd", csvFloat(breakdown.Monthly / cost.HoursPerMonth * 24)},
				{"hourly_usd", csvFloat(breakdown.Monthly / cost.HoursPerMonth)},
			},
		},
		{
			Title:   "Resources",
			Headers: resourceCostCSVHeaders,
			Rows:    flattenResourceCostNodesCSV(resourceNodes, 0),
		},
		{
			Title:   "Cost Distribution",
			Headers: costDistributionCSVHeaders,
			Rows:    costDistributionCSVRows(distribution),
		},
	}

	finopsSummary, finopsTable, finopsCSVRows, finopsPayload, hasFinOps := buildFinOpsSection(infra, finopsSel)
	if hasFinOps {
		summary = append(summary, finopsSummary)
		tables = append(tables, finopsTable)
		csvTables = append(csvTables, export.CSVTable{Title: "FinOps Recommendations", Headers: finopsCSVHeaders, Rows: finopsCSVRows})
	}

	policySummary, policyTable, policyCSVRows, policyPayload, hasPolicy := buildPolicySection(violations)
	if hasPolicy {
		summary = append(summary, policySummary)
		tables = append(tables, policyTable)
		csvTables = append(csvTables, export.CSVTable{Title: "Policy Violations", Headers: policyCSVHeaders, Rows: policyCSVRows})
	}

	return export.Document{
		Title:       title,
		GeneratedAt: generatedAt,
		Summary:     summary,
		Tables:      tables,
		Notes:       assumedVolumeNotes(children, isPro, withUsage),
		JSON: treeJSON{
			Title:                    title,
			GeneratedAt:              generatedAt,
			Provider:                 strings.ToLower(provider),
			Environment:              environment,
			SourceFile:               sourcePath,
			TotalResources:           len(allNodes),
			BillableResources:        billable,
			MonthlyUSD:               round2(breakdown.Monthly),
			DailyUSD:                 round2(breakdown.Monthly / cost.HoursPerMonth * 24),
			HourlyUSD:                round2(breakdown.Monthly / cost.HoursPerMonth),
			TotalMonthlyRangeLowUSD:  rangeLowUSD(breakdown),
			TotalMonthlyRangeHighUSD: rangeHighUSD(breakdown),
			PricingBasis:             "list_on_demand",
			Resources:                resourceNodes,
			CostDistribution:         distribution,
			Score:                    scoreJSONOf(sc),
			Tier:                     tierString(isPro),
			WithUsage:                withUsage,
			FinOps:                   finopsPayload,
			PolicyViolations:         policyPayload,
		},
		CSV: csvTables,
	}
}

// treeResourceHeaders mirrors Render's own detailed switch: the Hour/Week
// columns only appear in detailed mode, matching the console tree exactly.
func treeResourceHeaders(detailed bool) []string {
	if detailed {
		return []string{i18n.Mark("Resource"), i18n.Mark("Type"), i18n.Mark("Hourly"), i18n.Mark("Weekly"), i18n.Mark("Monthly")}
	}
	return []string{i18n.Mark("Resource"), i18n.Mark("Type"), i18n.Mark("Monthly")}
}

// buildResourceTreeExportRows builds the "Infrastructure Tree" export
// table's rows: when the infrastructure came from a Terragrunt root,
// top-level resources are grouped into named stack sections first (each
// further grouped by module inside it); when it declares Terraform modules
// but no stacks, top-level resources are grouped into named module sections
// directly (a heading row, e.g. "networking (module.vpc)", followed by that
// module's own rows one depth deeper) exactly like the console tree;
// otherwise it's the identical flat rendering used before module support
// existed. Unlike buildComparisonExportRows, buildResourceRows carries no
// cross-sibling numbering (no name#N keys), so splitting nodes into
// per-stack/per-module slices and building each independently is always
// safe.
func buildResourceTreeExportRows(nodes []cost.Breakdown, detailed bool) []export.Row {
	moduleOf := func(n cost.Breakdown) string { return n.Resource.ModulePath }
	stackOf := func(n cost.Breakdown) string { return n.Resource.StackPath }

	if hasStacks(nodes, stackOf) {
		return buildStackGroupedResourceTreeExportRows(nodes, detailed, stackOf, moduleOf)
	}
	if !hasModules(nodes, moduleOf) {
		return buildResourceRows(nodes, 0, detailed)
	}
	return buildModuleGroupedResourceTreeExportRows(nodes, detailed, moduleOf)
}

func buildModuleGroupedResourceTreeExportRows(nodes []cost.Breakdown, detailed bool, moduleOf func(cost.Breakdown) string) []export.Row {
	groups := groupByModule(nodes, moduleOf)
	sortModuleGroupsByCategory(groups, breakdownResourceTypes)

	rows := make([]export.Row, 0, len(nodes)*2)
	for _, group := range groups {
		heading := moduleHeading(group.Path, breakdownResourceTypes(group.Nodes))
		rows = append(rows, export.Row{Cells: []string{heading}})
		rows = append(rows, buildResourceRows(group.Nodes, 1, detailed)...)
	}
	return rows
}

// buildStackGroupedResourceTreeExportRows is the export counterpart of
// renderStackGroupedSummaryTree: one heading row per Terragrunt stack (depth
// 0), its contents nested one depth deeper — either that stack's own
// module-grouped sections (shiftExportRowsDepth'd down by one) or a plain
// resource block when that stack has no Terraform modules of its own.
func buildStackGroupedResourceTreeExportRows(nodes []cost.Breakdown, detailed bool, stackOf, moduleOf func(cost.Breakdown) string) []export.Row {
	groups := groupByModule(nodes, stackOf)
	sortStackGroupsByPath(groups)

	rows := make([]export.Row, 0, len(nodes)*2)
	for _, group := range groups {
		rows = append(rows, export.Row{Cells: []string{stackHeading(group.Path)}})
		if hasModules(group.Nodes, moduleOf) {
			rows = append(rows, shiftExportRowsDepth(buildModuleGroupedResourceTreeExportRows(group.Nodes, detailed, moduleOf), 1)...)
		} else {
			rows = append(rows, buildResourceRows(group.Nodes, 1, detailed)...)
		}
	}
	return rows
}

// shiftExportRowsDepth adds delta to every row's Depth — used to nest an
// already-built (stack- or module-agnostic) block of export rows one level
// deeper without rebuilding it, when it's reused inside an outer grouping
// (e.g. a module-grouped section reused inside a stack section).
func shiftExportRowsDepth(rows []export.Row, delta int) []export.Row {
	shifted := make([]export.Row, len(rows))
	for i, row := range rows {
		row.Depth += delta
		shifted[i] = row
	}
	return shifted
}

// ownName is export.Row.Names for a resource's label at cell col: the name
// alone is the user's, while one we added to ("web ×3", "web [120 h/month]")
// has a text of ours around it.
func ownName(col int, label string) []int {
	if strings.ContainsAny(label, "[×") {
		return nil
	}
	return []int{col}
}

func buildResourceRows(nodes []cost.Breakdown, depth int, detailed bool) []export.Row {
	ordered := orderBreakdowns(nodes)

	rows := make([]export.Row, 0, len(ordered))
	for _, node := range ordered {
		cells := []string{
			mergedLabel(node.Resource, node.Merged),
			strings.ToUpper(node.Resource.Type),
		}
		if detailed {
			cells = append(cells, freeAwareCompactUSD(node.Hourly, node.Unavailable), freeAwareCompactUSD(node.Weekly, node.Unavailable))
		}
		cells = append(cells, freeAwareCompactUSD(node.Monthly, node.Unavailable))

		rows = append(rows, export.Row{Depth: depth, Cells: cells, Names: ownName(0, cells[0])})
		rows = append(rows, buildResourceRows(node.Children, depth+1, detailed)...)
	}
	return rows
}

// freeAwareCompactUSD/freeAwareMonthlyUSD mirror the console renderer's own
// "(free)"/"[Not available]" handling (see isFreeResource /
// renderSummaryTree's `right := "(free)"` default) so export tables never
// show a bare "$0.000"/"$0.00" for resources that don't carry a cost, and
// never show that same "$0.00" for a resource that simply couldn't be
// priced (see cost.Breakdown.Unavailable).
func freeAwareCompactUSD(value float64, unavailable bool) string {
	if unavailable {
		return i18n.N("[Not available]")
	}
	if value <= 0 {
		return i18n.N("(free)")
	}
	return formatCompactUSD(value)
}

func freeAwareMonthlyUSD(value float64, unavailable bool) string {
	if unavailable {
		return i18n.N("[Not available]")
	}
	if value <= 0 {
		return i18n.N("(free)")
	}
	return formatMonthlyUSD(value)
}

func buildDistributionRows(breakdown cost.Breakdown, detailed bool) []export.Row {
	drivers := computeTopCostDrivers(breakdown, detailed)
	rows := make([]export.Row, 0, len(drivers))
	for i, d := range drivers {
		rows = append(rows, export.Row{Cells: []string{strconv.Itoa(i + 1), d.label, d.pct, d.cost}})
	}
	return rows
}

func orderBreakdowns(nodes []cost.Breakdown) []cost.Breakdown {
	ordered := append([]cost.Breakdown(nil), nodes...)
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

// BuildComparisonDocument converts a baseline/current diff (the same data
// RenderComparison prints) into a format-agnostic export.Document.
// baselinePath/currentPath are the two compared infrastructure files, shown
// in the title in place of the (often generic, e.g. "terraform") environment
// name, which is already in the Environment summary row below. finopsSel is
// the same finops.Selection the caller already computed (against
// currentInfra) for the console's RenderFinOpsRecommendations — see
// BuildTreeDocument for why it's passed in rather than recomputed here.
// violations is likewise the policy evaluation result already computed
// against currentInfra for the console's RenderPolicyViolations.
func BuildComparisonDocument(baselineInfra model.Infrastructure, baseline cost.Breakdown, currentInfra model.Infrastructure, current cost.Breakdown, baselinePath, currentPath string, finopsSel finops.Selection, recs []finops.Recommendation, violations []policy.Violation, isPro, withUsage bool) export.Document {
	baselineChildren, _ := collapseBreakdowns(baseline.Children, "")
	currentChildren, _ := collapseBreakdowns(current.Children, "")
	comparison := buildComparison(baselineChildren, currentChildren, baseline.Monthly, current.Monthly)

	environment := strings.TrimSpace(currentInfra.Name)
	if environment == "" {
		environment = "production"
	}
	provider := strings.ToUpper(strings.TrimSpace(currentInfra.Provider))
	if provider == "" {
		provider = "AWS"
	}

	scoreKV, sc := scoreSummaryKV(recs, violations, len(flattenBreakdowns(currentChildren)))
	summary := []export.KV{
		{Key: i18n.Mark("Provider"), Value: provider},
		{Key: i18n.Mark("Environment"), Value: environment, Name: true},
		{Key: i18n.Mark("Total Previous"), Value: i18n.N("%s/month", formatMonthlyUSD(comparison.BaselineMonthly))},
		{Key: i18n.Mark("Total Current"), Value: i18n.N("%s/month", formatMonthlyUSD(comparison.CurrentMonthly))},
		{Key: i18n.Mark("Δ Cost"), Value: i18n.N("%s/month (%s)", formatDeltaUSD(comparison.DeltaMonthly), formatDeltaPercent(comparison.BaselineMonthly, comparison.DeltaMonthly))},
		{Key: i18n.Mark("Resources added"), Value: strconv.Itoa(len(comparison.Added))},
		{Key: i18n.Mark("Resources modified"), Value: strconv.Itoa(len(comparison.Modified))},
		{Key: i18n.Mark("Resources removed"), Value: strconv.Itoa(len(comparison.Removed))},
		scoreKV,
	}

	tables := []export.Table{
		{
			Title:   i18n.Mark("Changes Summary"),
			Headers: []string{i18n.Mark("Change"), i18n.Mark("Resource"), i18n.Mark("Δ Monthly")},
			Rows:    buildComparisonChangeRows(comparison),
		},
		{
			Title:   i18n.Mark("Current Tree"),
			Headers: []string{i18n.Mark("Resource"), i18n.Mark("Type"), i18n.Mark("Monthly"), i18n.Mark("Δ Monthly")},
			Rows:    buildComparisonExportRows(currentChildren, comparison.CurrentChangeBy),
		},
		{
			Title:   i18n.Mark("Cost Distribution (Current)"),
			Headers: []string{"#", i18n.Mark("Resource"), i18n.Mark("% of Total"), i18n.Mark("Monthly")},
			Rows:    buildDistributionRows(cost.Breakdown{Monthly: current.Monthly, Children: currentChildren}, false),
		},
	}

	generatedAt := time.Now()
	title := i18n.N("Infrastructure Cost Comparison — %s vs %s", baselinePath, currentPath)
	currentTreeNodes := buildResourceDiffNodes(currentChildren, nil, comparison.CurrentChangeBy)
	distribution := buildCostDistributionEntries(cost.Breakdown{Monthly: current.Monthly, Children: currentChildren})
	deltaPct := deltaPercent(comparison.BaselineMonthly, comparison.DeltaMonthly)

	csvTables := []export.CSVTable{
		{
			Title:   "Summary",
			Headers: []string{"key", "value"},
			Rows: [][]string{
				{"provider", strings.ToLower(provider)},
				{"environment", environment},
				{"baseline_file", baselinePath},
				{"current_file", currentPath},
				{"baseline_monthly_usd", csvFloat(comparison.BaselineMonthly)},
				{"current_monthly_usd", csvFloat(comparison.CurrentMonthly)},
				{"delta_monthly_usd", csvFloat(comparison.DeltaMonthly)},
				{"delta_pct", csvFloat(deltaPct)},
				{"resources_added", strconv.Itoa(len(comparison.Added))},
				{"resources_modified", strconv.Itoa(len(comparison.Modified))},
				{"resources_removed", strconv.Itoa(len(comparison.Removed))},
			},
		},
		{
			Title:   "Changes",
			Headers: []string{"change", "resource", "delta_monthly_usd"},
			Rows:    comparisonChangesCSVRows(comparison),
		},
		{
			Title:   "Current Tree",
			Headers: resourceDiffCSVHeaders,
			Rows:    flattenResourceDiffNodesCSV(currentTreeNodes, 0),
		},
		{
			Title:   "Cost Distribution (Current)",
			Headers: costDistributionCSVHeaders,
			Rows:    costDistributionCSVRows(distribution),
		},
	}

	// FinOps: what the change adds or modifies first (expanded, right after
	// the change summary), the rest of the infrastructure after (folded).
	var finopsPayload, finopsChangePayload *finopsJSON
	if d, ok := buildDiffFinOps(currentInfra, finopsSel, NewChangeScope(baseline, current)); ok {
		summary = append(summary, d.summary...)
		tables = append(tables[:1], append([]export.Table{d.changeTable}, tables[1:]...)...)
		if d.hasRest {
			tables = append(tables, d.restTable)
		}
		csvTables = append(csvTables, d.csvTables...)
		finopsPayload, finopsChangePayload = d.payload, d.changePayload
	}

	policySummary, policyTable, policyCSVRows, policyPayload, hasPolicy := buildPolicySection(violations)
	if hasPolicy {
		summary = append(summary, policySummary)
		tables = append(tables, policyTable)
		csvTables = append(csvTables, export.CSVTable{Title: "Policy Violations", Headers: policyCSVHeaders, Rows: policyCSVRows})
	}

	return export.Document{
		Title:       title,
		GeneratedAt: generatedAt,
		Summary:     summary,
		Tables:      tables,
		Notes:       assumedVolumeNotes(currentChildren, isPro, withUsage),
		JSON: comparisonJSON{
			Title:              title,
			GeneratedAt:        generatedAt,
			Provider:           strings.ToLower(provider),
			Environment:        environment,
			BaselineFile:       baselinePath,
			CurrentFile:        currentPath,
			BaselineMonthlyUSD: round2(comparison.BaselineMonthly),
			CurrentMonthlyUSD:  round2(comparison.CurrentMonthly),
			DeltaMonthlyUSD:    round2(comparison.DeltaMonthly),
			DeltaPct:           deltaPct,
			Added:              buildComparisonChangeJSON(comparison.Added),
			Modified:           buildComparisonChangeJSON(comparison.Modified),
			Removed:            buildComparisonChangeJSON(comparison.Removed),
			CurrentTree:        currentTreeNodes,
			CostDistribution:   distribution,
			Score:              scoreJSONOf(sc),
			Tier:               tierString(isPro),
			WithUsage:          withUsage,
			FinOps:             finopsPayload,
			FinOpsChange:       finopsChangePayload,
			PolicyViolations:   policyPayload,
		},
		CSV: csvTables,
	}
}

func comparisonChangesCSVRows(comparison comparisonResult) [][]string {
	rows := make([][]string, 0, len(comparison.Added)+len(comparison.Modified)+len(comparison.Removed))
	for _, c := range comparison.Added {
		rows = append(rows, []string{"added", c.SummaryLabel, csvFloat(c.DeltaMonthly)})
	}
	for _, c := range comparison.Modified {
		rows = append(rows, []string{"modified", c.SummaryLabel, csvFloat(c.DeltaMonthly)})
	}
	for _, c := range comparison.Removed {
		rows = append(rows, []string{"removed", c.SummaryLabel, csvFloat(c.DeltaMonthly)})
	}
	return rows
}

func buildComparisonChangeRows(comparison comparisonResult) []export.Row {
	rows := make([]export.Row, 0, len(comparison.Added)+len(comparison.Modified)+len(comparison.Removed))
	for _, c := range comparison.Added {
		rows = append(rows, export.Row{Cells: []string{i18n.N("added"), c.SummaryLabel, formatDeltaUSD(c.DeltaMonthly)}, Names: ownName(1, c.SummaryLabel)})
	}
	for _, c := range comparison.Modified {
		rows = append(rows, export.Row{Cells: []string{i18n.N("modified"), c.SummaryLabel, formatDeltaUSD(c.DeltaMonthly)}, Names: ownName(1, c.SummaryLabel)})
	}
	for _, c := range comparison.Removed {
		rows = append(rows, export.Row{Cells: []string{i18n.N("removed"), c.SummaryLabel, formatDeltaUSD(c.DeltaMonthly)}, Names: ownName(1, c.SummaryLabel)})
	}
	return rows
}

// buildComparisonTreeRows mirrors renderComparisonNode's path/key bookkeeping
// (see comparison.go's buildComparisonEntries) so a row's ★-changed lookup
// matches the same hierarchical key used by the console renderer, but emits
// export.Row instead of writing to an io.Writer.
func buildComparisonTreeRows(nodes []cost.Breakdown, path []string, currentChangeBy map[string]resourceChange, depth int) []export.Row {
	entries := buildComparisonEntries(nodes, path, depth)

	rows := make([]export.Row, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, buildComparisonEntryRows(entry, currentChangeBy, depth)...)
	}
	return rows
}

// buildComparisonEntryRows builds one comparison entry's own export.Row plus
// its children's (recursing at depth+1), the export counterpart of
// comparison.go's printComparisonEntry. Factored out so
// buildComparisonExportRows (module-grouped tree export) can build rows for
// entries already bucketed by module, without re-deriving path/key
// bookkeeping per group — see buildComparisonExportRows for why that matters.
func buildComparisonEntryRows(entry comparisonEntry, currentChangeBy map[string]resourceChange, depth int) []export.Row {
	label := resourceLabel(entry.node.Resource)
	deltaCell := ""
	if change, changed := currentChangeBy[entry.key]; changed {
		label += " ★"
		deltaCell = formatDeltaUSD(change.DeltaMonthly)
	}

	rows := []export.Row{{
		Depth: depth,
		Cells: []string{label, strings.ToUpper(entry.node.Resource.Type), freeAwareMonthlyUSD(aggregateMonthly(entry.node), aggregateUnavailable(entry.node)), deltaCell},
		Names: ownName(0, label),
	}}
	rows = append(rows, buildComparisonTreeRows(entry.node.Children, entry.path, currentChangeBy, depth+1)...)
	return rows
}

// buildComparisonExportRows builds the "Current Tree" export table's rows:
// when the infrastructure came from a Terragrunt root, top-level resources
// are grouped into named stack sections first (each further grouped by
// module inside it); when it declares Terraform modules but no stacks,
// top-level resources are grouped into named module sections directly (a
// heading row, e.g. "networking (module.vpc)", followed by that module's
// own rows one depth deeper) exactly like the console tree; otherwise it's
// the identical flat rendering used before module support existed.
//
// entries is built once via buildComparisonEntries(nodes, nil, 0) — the same
// global top-level pass buildComparisonTreeRows itself would do — before
// bucketing by stack/module, so every entry's key still matches
// buildComparison/flattenForComparison's own numbering (which, per
// comparisonName, is itself now stack+module-scoped — see comparison.go).
// Grouping first and then handing each group its own fresh
// buildComparisonEntries call would renumber "name#N" locally per group
// instead of globally, breaking the ★-changed lookup for any name that
// repeats across groups.
func buildComparisonExportRows(nodes []cost.Breakdown, currentChangeBy map[string]resourceChange) []export.Row {
	moduleOf := func(n cost.Breakdown) string { return n.Resource.ModulePath }
	stackOf := func(n cost.Breakdown) string { return n.Resource.StackPath }

	if !hasStacks(nodes, stackOf) && !hasModules(nodes, moduleOf) {
		return buildComparisonTreeRows(nodes, nil, currentChangeBy, 0)
	}

	entries := buildComparisonEntries(nodes, nil, 0)

	if hasStacks(nodes, stackOf) {
		return buildStackGroupedComparisonExportRows(entries, currentChangeBy)
	}

	groups := groupByModule(entries, comparisonEntryModulePath)
	sortModuleGroupsByCategory(groups, comparisonEntryResourceTypes)
	return buildModuleGroupedComparisonExportRows(groups, currentChangeBy)
}

func buildModuleGroupedComparisonExportRows(groups []moduleGroup[comparisonEntry], currentChangeBy map[string]resourceChange) []export.Row {
	rows := make([]export.Row, 0, len(groups)*2)
	for _, group := range groups {
		heading := moduleHeading(group.Path, comparisonEntryResourceTypes(group.Nodes))
		rows = append(rows, export.Row{Cells: []string{heading}})
		for _, entry := range group.Nodes {
			rows = append(rows, buildComparisonEntryRows(entry, currentChangeBy, 1)...)
		}
	}
	return rows
}

// buildStackGroupedComparisonExportRows is the export counterpart of
// renderStackGroupedComparisonTree: one heading row per Terragrunt stack,
// its entries nested one depth deeper — either that stack's own
// module-grouped sections (shifted down by one) or a plain per-entry block
// when that stack has no Terraform modules of its own.
func buildStackGroupedComparisonExportRows(entries []comparisonEntry, currentChangeBy map[string]resourceChange) []export.Row {
	groups := groupByModule(entries, comparisonEntryStackPath)
	sortStackGroupsByPath(groups)

	rows := make([]export.Row, 0, len(entries)*2)
	for _, group := range groups {
		rows = append(rows, export.Row{Cells: []string{stackHeading(group.Path)}})
		if hasModules(group.Nodes, comparisonEntryModulePath) {
			moduleGroups := groupByModule(group.Nodes, comparisonEntryModulePath)
			sortModuleGroupsByCategory(moduleGroups, comparisonEntryResourceTypes)
			rows = append(rows, shiftExportRowsDepth(buildModuleGroupedComparisonExportRows(moduleGroups, currentChangeBy), 1)...)
		} else {
			for _, entry := range group.Nodes {
				rows = append(rows, buildComparisonEntryRows(entry, currentChangeBy, 1)...)
			}
		}
	}
	return rows
}

// BuildWhatIfDocument converts a what-if report (the same data RenderWhatIf
// prints) into a format-agnostic export.Document. sourcePath is the
// infrastructure file the what-if simulation was run against, shown in the
// title in place of the (often generic, e.g. "terraform") environment name,
// which is already in the Environment summary row below. finopsSel is the
// same finops.Selection the caller already computed (against
// report.SimulatedInfra) for the console's RenderFinOpsRecommendations — see
// BuildTreeDocument for why it's passed in rather than recomputed here.
// violations is likewise the policy evaluation result already computed
// against report.SimulatedInfra for the console's RenderPolicyViolations.
func BuildWhatIfDocument(report WhatIfReport, sourcePath string, finopsSel finops.Selection, recs []finops.Recommendation, violations []policy.Violation, isPro bool) export.Document {
	environment := strings.TrimSpace(report.SimulatedInfra.Name)
	if environment == "" {
		environment = "terraform"
	}
	provider := strings.ToUpper(strings.TrimSpace(report.SimulatedInfra.Provider))
	if provider == "" {
		provider = "AWS"
	}

	summary := []export.KV{
		{Key: i18n.Mark("Provider"), Value: provider},
		{Key: i18n.Mark("Environment"), Value: environment, Name: true},
		{Key: i18n.Mark("Original Total"), Value: i18n.N("%s/month", formatMonthlyUSD(report.OriginalTotal))},
		{Key: i18n.Mark("New Total"), Value: i18n.N("%s/month", formatMonthlyUSD(report.NewTotal))},
		{Key: i18n.Mark("Δ Cost"), Value: i18n.N("%s/month (%s)", formatSignedCurrency(report.DeltaTotal), formatSignedPercent(report.OriginalTotal, report.DeltaTotal))},
	}

	displayNodes := buildWhatIfDisplayTree(report.NewTree.Children, nil, report.DeltaByKey)
	collapsed, _ := collapseWhatIfDisplay(displayNodes, "")

	tables := []export.Table{
		{
			Title:   i18n.Mark("Changes Applied"),
			Headers: []string{i18n.Mark("Flag"), i18n.Mark("Value"), i18n.Mark("Target"), i18n.Mark("Δ Monthly")},
			Rows:    buildWhatIfChangeRows(report.Changes),
		},
		{
			Title:   i18n.Mark("Infrastructure Tree (What-If)"),
			Headers: []string{i18n.Mark("Resource"), i18n.Mark("Type"), i18n.Mark("Monthly"), i18n.Mark("Δ Monthly")},
			Rows:    buildWhatIfTreeExportRows(collapsed),
		},
	}

	generatedAt := time.Now()
	title := i18n.N("What-If Analysis — %s", sourcePath)
	resourceNodes := buildResourceWhatIfNodes(collapsed)
	deltaPct := deltaPercent(report.OriginalTotal, report.DeltaTotal)
	scoreKV, sc := scoreSummaryKV(recs, violations, len(flattenResourceWhatIfNodesCSV(resourceNodes, 0)))
	summary = append(summary, scoreKV)

	csvTables := []export.CSVTable{
		{
			Title:   "Summary",
			Headers: []string{"key", "value"},
			Rows: [][]string{
				{"provider", strings.ToLower(provider)},
				{"environment", environment},
				{"source_file", sourcePath},
				{"original_total_usd", csvFloat(report.OriginalTotal)},
				{"new_total_usd", csvFloat(report.NewTotal)},
				{"delta_total_usd", csvFloat(report.DeltaTotal)},
				{"delta_pct", csvFloat(deltaPct)},
			},
		},
		{
			Title:   "Changes Applied",
			Headers: []string{"flag", "value", "target", "delta_monthly_usd"},
			Rows:    whatIfChangesCSVRows(report.Changes),
		},
		{
			Title:   "Resources",
			Headers: resourceWhatIfCSVHeaders,
			Rows:    flattenResourceWhatIfNodesCSV(resourceNodes, 0),
		},
	}

	finopsSummary, finopsTable, finopsCSVRows, finopsPayload, hasFinOps := buildFinOpsSection(report.SimulatedInfra, finopsSel)
	if hasFinOps {
		summary = append(summary, finopsSummary)
		tables = append(tables, finopsTable)
		csvTables = append(csvTables, export.CSVTable{Title: "FinOps Recommendations", Headers: finopsCSVHeaders, Rows: finopsCSVRows})
	}

	policySummary, policyTable, policyCSVRows, policyPayload, hasPolicy := buildPolicySection(violations)
	if hasPolicy {
		summary = append(summary, policySummary)
		tables = append(tables, policyTable)
		csvTables = append(csvTables, export.CSVTable{Title: "Policy Violations", Headers: policyCSVHeaders, Rows: policyCSVRows})
	}

	return export.Document{
		Title:       title,
		GeneratedAt: generatedAt,
		Summary:     summary,
		Tables:      tables,
		// A what-if run never reads --with-usage (see cmd main's runWhatIf).
		Notes: assumedVolumeRowNotes(collectWhatIfAssumedReasons(report.NewTree.Children), isPro, false),
		JSON: whatIfJSON{
			Title:            title,
			GeneratedAt:      generatedAt,
			Provider:         strings.ToLower(provider),
			Environment:      environment,
			SourceFile:       sourcePath,
			OriginalTotalUSD: round2(report.OriginalTotal),
			NewTotalUSD:      round2(report.NewTotal),
			DeltaTotalUSD:    round2(report.DeltaTotal),
			DeltaPct:         deltaPct,
			SomeNotAvailable: report.SomeNotAvailable,
			ChangesApplied:   buildWhatIfChangeJSON(report.Changes),
			Resources:        resourceNodes,
			Score:            scoreJSONOf(sc),
			Tier:             tierString(isPro),
			FinOps:           finopsPayload,
			PolicyViolations: policyPayload,
		},
		CSV: csvTables,
	}
}

func whatIfChangesCSVRows(changes []WhatIfChange) [][]string {
	rows := make([][]string, 0, len(changes))
	for _, c := range changes {
		rows = append(rows, []string{c.Flag, strings.TrimSpace(c.Value), c.Target, csvFloat(c.DeltaMonthly)})
	}
	return rows
}

func buildWhatIfChangeRows(changes []WhatIfChange) []export.Row {
	rows := make([]export.Row, 0, len(changes))
	for _, c := range changes {
		rows = append(rows, export.Row{Cells: []string{"--" + c.Flag, strings.TrimSpace(c.Value), c.Target, formatSignedCurrency(c.DeltaMonthly)}, Names: []int{0, 1, 2}})
	}
	return rows
}

// buildWhatIfTreeExportRows builds the "Infrastructure Tree (What-If)"
// export table's rows: when the infrastructure declares Terraform modules,
// top-level resources are grouped into named module sections (a heading
// row, followed by that module's own rows one depth deeper) exactly like
// the console what-if tree; otherwise it's the identical flat rendering
// used before module support existed. Like buildResourceRows,
// buildWhatIfTreeRows carries no cross-sibling numbering, so splitting
// nodes into per-module slices is always safe.
func buildWhatIfTreeExportRows(nodes []whatIfDisplayNode) []export.Row {
	moduleOf := func(n whatIfDisplayNode) string { return n.Resource.ModulePath }
	stackOf := func(n whatIfDisplayNode) string { return n.Resource.StackPath }

	if hasStacks(nodes, stackOf) {
		return buildStackGroupedWhatIfTreeExportRows(nodes, stackOf, moduleOf)
	}
	if !hasModules(nodes, moduleOf) {
		return buildWhatIfTreeRows(nodes, 0)
	}
	return buildModuleGroupedWhatIfTreeExportRows(nodes, moduleOf)
}

func buildModuleGroupedWhatIfTreeExportRows(nodes []whatIfDisplayNode, moduleOf func(whatIfDisplayNode) string) []export.Row {
	groups := groupByModule(nodes, moduleOf)
	sortModuleGroupsByCategory(groups, whatIfResourceTypes)

	rows := make([]export.Row, 0, len(nodes)*2)
	for _, group := range groups {
		heading := moduleHeading(group.Path, whatIfResourceTypes(group.Nodes))
		rows = append(rows, export.Row{Cells: []string{heading}})
		rows = append(rows, buildWhatIfTreeRows(group.Nodes, 1)...)
	}
	return rows
}

// buildStackGroupedWhatIfTreeExportRows is the export counterpart of
// renderStackGroupedWhatIfSummaryTree: one heading row per Terragrunt stack,
// its contents nested one depth deeper — either that stack's own
// module-grouped sections (shifted down by one) or a plain resource block
// when that stack has no Terraform modules of its own.
func buildStackGroupedWhatIfTreeExportRows(nodes []whatIfDisplayNode, stackOf, moduleOf func(whatIfDisplayNode) string) []export.Row {
	groups := groupByModule(nodes, stackOf)
	sortStackGroupsByPath(groups)

	rows := make([]export.Row, 0, len(nodes)*2)
	for _, group := range groups {
		rows = append(rows, export.Row{Cells: []string{stackHeading(group.Path)}})
		if hasModules(group.Nodes, moduleOf) {
			rows = append(rows, shiftExportRowsDepth(buildModuleGroupedWhatIfTreeExportRows(group.Nodes, moduleOf), 1)...)
		} else {
			rows = append(rows, buildWhatIfTreeRows(group.Nodes, 1)...)
		}
	}
	return rows
}

func buildWhatIfTreeRows(nodes []whatIfDisplayNode, depth int) []export.Row {
	ordered := orderWhatIfDisplayNodes(nodes)

	rows := make([]export.Row, 0, len(ordered))
	for _, node := range ordered {
		monthly := aggregateWhatIfMonthly(node)
		delta := aggregateWhatIfDelta(node)

		monthlyCell := freeAwareMonthlyUSD(monthly, false)
		deltaCell := ""
		switch {
		case node.NotAvailable:
			// monthly/delta are placeholder zeros here (see
			// estimateWhatIfResource), not a real priced value — showing
			// "(free)" would read as a confirmed $0 cost instead of "this
			// configuration couldn't be priced at all".
			monthlyCell = i18n.N("N/A")
			deltaCell = i18n.N("N/A")
		case math.Abs(delta) > 0.00001:
			deltaCell = formatSignedCurrency(delta)
		}

		rows = append(rows, export.Row{
			Depth: depth,
			Cells: []string{mergedLabel(node.Resource, node.Merged), strings.ToUpper(node.Resource.Type), monthlyCell, deltaCell},
			Names: ownName(0, mergedLabel(node.Resource, node.Merged)),
		})
		rows = append(rows, buildWhatIfTreeRows(node.Children, depth+1)...)
	}
	return rows
}
