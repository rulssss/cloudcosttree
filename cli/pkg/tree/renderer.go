package tree

import (
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
)

const (
	sectionWidth     = 62
	maxTreeLineWidth = 72
)

// SectionWidth is sectionWidth exported for callers outside this package
// (see cmd/cloudcosttree's printNotice) that print their own lines above or
// below a report and want them to line up with this package's own section
// separators instead of overflowing past them.
const SectionWidth = sectionWidth

// Render prints a hierarchical cost tree with aligned currency columns.
// By default it renders a monthly-only summary; detailed mode includes
// Hour/Week/Month blocks. isPro and withUsage are this run's license tier
// and whether --with-usage was passed -- used only to word the assumed-
// usage-volume nudge below (see assumedVolumeTrailer); nothing else in this
// function depends on either.
func Render(w io.Writer, infra model.Infrastructure, breakdown cost.Breakdown, detailed bool, isPro bool, withUsage bool) {
	children, _ := collapseBreakdowns(breakdown.Children, "")
	allNodes := flattenBreakdowns(children)
	billableCount := countBillableResources(children)
	environment := strings.TrimSpace(infra.Name)
	if environment == "" {
		environment = "production"
	}
	provider := strings.ToUpper(strings.TrimSpace(infra.Provider))
	if provider == "" {
		provider = "AWS"
	}

	printSectionHeader(w, i18n.T("INFRASTRUCTURE SUMMARY"))
	fmt.Fprintln(w, i18n.T("Provider: %s", provider))
	fmt.Fprintln(w, i18n.T("Environment: %s", environment))
	fmt.Fprintln(w, i18n.T("Total resources: %d", len(allNodes)))
	fmt.Fprintln(w, i18n.T("Billable resources: %d", billableCount))
	fmt.Fprintln(w)
	totals := []labeledValue{{i18n.T("Current Total:"), perMonth(formatMonthlyUSD(breakdown.Monthly))}}
	if breakdown.HasMonthlyRange {
		// The point above stays the headline; this line shows the real
		// measured spread around it (±1 standard deviation of day-to-day
		// usage variance, combined across every usage-priced resource --
		// see cost.sumBreakdownStdDev). Only ever printed when --with-usage
		// produced real CloudWatch measurements; a --usage file or the
		// assumed default never fabricates a range.
		totals = append(totals, labeledValue{"  " + i18n.T("Range:"),
			perMonth(formatMonthlyRangeUSD(breakdown.MonthlyRangeLow, breakdown.MonthlyRangeHigh)) +
				"   " + i18n.T("(±1σ measured usage variance, --with-usage)")})
	}
	// Daily must be derived from the same cost.HoursPerMonth (730 =
	// 24*30.42) Hourly uses, not a flat /30 -- otherwise the two adjacent
	// figures don't reconcile (Hourly*24 != Daily for the same Monthly
	// total), a real, visible internal inconsistency fixed this session.
	hourly := breakdown.Monthly / cost.HoursPerMonth
	totals = append(totals,
		labeledValue{i18n.T("Daily:"), i18n.T("%s/day", formatSummaryUSD(hourly*24))},
		labeledValue{i18n.T("Hourly:"), i18n.T("%s/hour", formatSummaryUSD(hourly))})
	printLabeledValues(w, totals)
	printPricingBasisDisclosure(w)
	if aggregateUnavailable(breakdown) {
		printWarning(w,
			i18n.T("One or more resources could not be priced (see \"[Not available]\" in the tree) —"),
			i18n.T("Current Total doesn't include their real cost, don't assume they're free."))
		for _, u := range collectUnavailableReasons(children) {
			fmt.Fprintf(w, "  • %s\n", i18n.Tr(u.label))
			for _, line := range wrapWords(i18n.Tr(u.reason), maxTreeLineWidth-4) {
				fmt.Fprintf(w, "    %s\n", line)
			}
		}
	}
	if aggregateAssumedVolume(breakdown) {
		printAssumedVolumeBlock(w, i18n.N("Current Total"), collectAssumedVolumeReasons(children), isPro, withUsage)
	}

	fmt.Fprintln(w)
	treeTitle := i18n.T("INFRASTRUCTURE TREE")
	if detailed {
		treeTitle = i18n.T("INFRASTRUCTURE TREE (Detailed)")
	}
	printSectionHeader(w, treeTitle)
	fmt.Fprintln(w)

	header := fmt.Sprintf("%s (%s) [%s]", infra.Name, strings.ToUpper(infra.Provider), perMonth(formatMonthlyUSD(breakdown.Monthly)))
	fmt.Fprintln(w, header)
	fmt.Fprintln(w, "│")

	if detailed {
		renderSummaryTree(w, children, true)
	} else {
		renderSummaryTree(w, children, false)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w)

	distributionTitle := i18n.T("COST DISTRIBUTION")
	if detailed {
		distributionTitle = i18n.T("COST DISTRIBUTION (Full)")
	}
	printSectionHeader(w, distributionTitle)
	printTopCostDrivers(w, cost.Breakdown{Monthly: breakdown.Monthly, Children: children}, detailed)
	fmt.Fprintln(w)
}

// RenderLegend prints the tree-mode Legend footer. Call it last — after
// RenderFinOpsRecommendations — passing precededByBar as whatever that call
// returned, so Legend only adds its own separator bar when FinOps had no
// recommendations to print one itself.
func RenderLegend(w io.Writer, detailed bool, precededByBar bool) {
	lines := []string{i18n.T("(free)") + "  = " + i18n.T("Resource with no direct cost")}
	if !detailed {
		lines = append(lines, i18n.T("Use -d or --detailed to see hourly and weekly prices"))
	}
	lines = append(lines, i18n.T("Flags: --help to see all available flags"))
	printLegend(w, precededByBar, lines...)
}

// renderSummaryTree prints the top-level cost tree. When the infrastructure
// came from a Terragrunt root (any node's Resource.StackPath is non-empty),
// top-level nodes are grouped into named stack sections first, each further
// grouped by Terraform module inside it (see renderStackGroupedSummaryTree).
// Otherwise, when it declares Terraform modules (any node's
// Resource.ModulePath is non-empty) but no stacks, top-level nodes are
// grouped into named module sections directly, same as always; with
// neither, it falls back to the flat rendering used before module support
// existed.
func renderSummaryTree(w io.Writer, nodes []cost.Breakdown, detailed bool) {
	moduleOf := func(n cost.Breakdown) string { return n.Resource.ModulePath }
	stackOf := func(n cost.Breakdown) string { return n.Resource.StackPath }

	switch {
	case hasStacks(nodes, stackOf):
		renderStackGroupedSummaryTree(w, nodes, detailed, stackOf, moduleOf)
	case hasModules(nodes, moduleOf):
		renderModuleGroupedSummaryTree(w, nodes, detailed, moduleOf)
	default:
		renderFlatSummaryTree(w, nodes, detailed)
	}
}

// renderFlatSummaryTree is the original (pre-module) top-level renderer:
// one row per top-level resource, in resourceOrderKey/name order, with a
// blank separator between each.
func renderFlatSummaryTree(w io.Writer, nodes []cost.Breakdown, detailed bool) {
	compact := compactBreakdownNodes(nodes)

	rows := make([]summaryTreeRow, 0, len(compact)*3)
	for i, node := range compact {
		isLast := i == len(compact)-1
		branch := "├── "
		childPrefix := "│   "
		if isLast {
			branch = "└── "
			childPrefix = "    "
		}

		rows = append(rows, buildSummaryNodeRows(branch, childPrefix, node, detailed)...)

		if !isLast {
			rows = append(rows, summaryTreeRow{blankAfter: true})
		}
	}

	printSummaryRows(w, rows)
}

// renderModuleGroupedSummaryTree groups top-level nodes by Terraform module
// and prints one section per module (heading line, then that module's rows
// indented one level deeper), with a blank separator between modules. Each
// module's own rows reuse buildSummaryNodeRows/compactBreakdownNodes
// unchanged — grouping only changes how top-level nodes are bucketed and
// indented, never the cost math or the curated vpc/database/generic-children
// row shapes.
func renderModuleGroupedSummaryTree(w io.Writer, nodes []cost.Breakdown, detailed bool, moduleOf func(cost.Breakdown) string) {
	printSummaryRows(w, buildModuleGroupedSummaryRows(nodes, detailed, moduleOf))
}

// buildModuleGroupedSummaryRows is the row-building half of
// renderModuleGroupedSummaryTree, split out so renderStackGroupedSummaryTree
// can reuse the identical module-grouped section layout nested one level
// deeper inside each stack, instead of duplicating it.
func buildModuleGroupedSummaryRows(nodes []cost.Breakdown, detailed bool, moduleOf func(cost.Breakdown) string) []summaryTreeRow {
	groups := groupByModule(nodes, moduleOf)
	sortModuleGroupsByCategory(groups, breakdownResourceTypes)

	rows := make([]summaryTreeRow, 0, len(nodes)*3)
	for i, group := range groups {
		isLast := i == len(groups)-1
		branch := "├── "
		childPrefix := "│   "
		if isLast {
			branch = "└── "
			childPrefix = "    "
		}

		heading := moduleHeading(group.Path, breakdownResourceTypes(group.Nodes))
		rows = append(rows, summaryTreeRow{left: branch + i18n.Tr(heading)})

		for _, row := range buildCompactSummaryRows(group.Nodes, detailed) {
			rows = append(rows, prefixSummaryRow(row, childPrefix))
		}

		if !isLast {
			rows = append(rows, summaryTreeRow{blankAfter: true})
		}
	}

	return rows
}

// renderStackGroupedSummaryTree groups top-level nodes by Terragrunt stack
// (unit) and prints one section per stack (heading line, e.g. "stack:
// live/prod/us-east-1/mysql"), with that stack's own nodes rendered one
// level deeper — either as their own module-grouped sub-sections (when that
// stack's unit declares Terraform modules, the common case for any
// non-trivial module) or as a plain compact block otherwise — mirroring
// renderModuleGroupedSummaryTree one level up.
func renderStackGroupedSummaryTree(w io.Writer, nodes []cost.Breakdown, detailed bool, stackOf, moduleOf func(cost.Breakdown) string) {
	groups := groupByModule(nodes, stackOf)
	sortStackGroupsByPath(groups)

	rows := make([]summaryTreeRow, 0, len(nodes)*3)
	for i, group := range groups {
		isLast := i == len(groups)-1
		branch := "├── "
		childPrefix := "│   "
		if isLast {
			branch = "└── "
			childPrefix = "    "
		}

		rows = append(rows, summaryTreeRow{left: branch + i18n.Tr(stackHeading(group.Path))})

		innerRows := buildCompactSummaryRows(group.Nodes, detailed)
		if hasModules(group.Nodes, moduleOf) {
			innerRows = buildModuleGroupedSummaryRows(group.Nodes, detailed, moduleOf)
		}
		for _, row := range innerRows {
			rows = append(rows, prefixSummaryRow(row, childPrefix))
		}

		if !isLast {
			rows = append(rows, summaryTreeRow{blankAfter: true})
		}
	}

	printSummaryRows(w, rows)
}

// compactBreakdownNodes sorts top-level nodes into their display order and
// folds security_group / *_attachment resources into a single free
// "security_group + attachments" line. Shared by the flat and
// module-grouped renderers.
func compactBreakdownNodes(nodes []cost.Breakdown) []cost.Breakdown {
	ordered := append([]cost.Breakdown(nil), nodes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		li := resourceOrderKey(ordered[i].Resource.Type)
		lj := resourceOrderKey(ordered[j].Resource.Type)
		if li != lj {
			return li < lj
		}
		return strings.ToLower(ordered[i].Resource.Name) < strings.ToLower(ordered[j].Resource.Name)
	})

	compact := make([]cost.Breakdown, 0, len(ordered))
	hasSecurityGroup := false
	hasAttachment := false
	for _, node := range ordered {
		t := strings.ToLower(strings.TrimSpace(node.Resource.Type))
		if t == "security_group" {
			hasSecurityGroup = true
			continue
		}
		if strings.HasSuffix(t, "attachment") {
			hasAttachment = true
			continue
		}
		compact = append(compact, node)
	}

	if hasSecurityGroup || hasAttachment {
		compact = append(compact, cost.Breakdown{Resource: model.Resource{Type: "summary_free", Name: "security_group + attachments"}})
	}
	return compact
}

// buildCompactSummaryRows builds the row list for one flat list of top-level
// nodes (already sorted/folded by compactBreakdownNodes), with no blank
// separator between entries — used for a single module's block, which
// renders as one tight section rather than blank-separated top-level items.
func buildCompactSummaryRows(nodes []cost.Breakdown, detailed bool) []summaryTreeRow {
	compact := compactBreakdownNodes(nodes)

	rows := make([]summaryTreeRow, 0, len(compact)*3)
	for i, node := range compact {
		isLast := i == len(compact)-1
		branch := "├── "
		childPrefix := "│   "
		if isLast {
			branch = "└── "
			childPrefix = "    "
		}
		rows = append(rows, buildSummaryNodeRows(branch, childPrefix, node, detailed)...)
	}
	return rows
}

// buildSummaryNodeRows returns one top-level node's row(s): vpc/"database"/
// any node with its own costed descendants get expanded into curated child
// rows (see summarize*Children); everything else is a single aggregated row.
func buildSummaryNodeRows(branch, childPrefix string, node cost.Breakdown, detailed bool) []summaryTreeRow {
	t := strings.ToLower(strings.TrimSpace(node.Resource.Type))
	switch {
	case t == "vpc":
		return renderSummaryNodeWithChildrenRows(branch, childPrefix, node, summarizeVPCChildren(node), detailed)
	case t == "rds" && strings.EqualFold(strings.TrimSpace(node.Resource.Name), "database"):
		return renderSummaryNodeWithChildrenRows(branch, childPrefix, node, summarizeDatabaseChildren(node), detailed)
	case t == "summary_free":
		return []summaryTreeRow{{left: branch + i18n.T("security_group + attachments"), right: i18n.T("(free)")}}
	case hasCostedChildren(node):
		// Any other resource type whose children carry their own cost
		// (e.g. Terraform grouping several count-expanded siblings under
		// one of their own as a parent) gets expanded the same way
		// vpc/database do, instead of silently folding that cost into
		// one aggregated row.
		return renderSummaryNodeWithChildrenRows(branch, childPrefix, node, summarizeGenericChildren(node), detailed)
	default:
		monthly := aggregateMonthly(node)
		right := i18n.T("(free)")
		if aggregateUnavailable(node) {
			right = i18n.T("[Not available]")
		} else if monthly > 0 {
			right = perMonth(formatMonthlyUSD(monthly))
		}
		row := summaryTreeRow{left: branch + i18n.Tr(mergedLabel(node.Resource, node.Merged)), right: right}
		if detailed && monthly > 0 && !node.Unavailable {
			row.showCost = true
			row.costPrefix = childPrefix
			row.hourly = aggregateHourly(node)
			row.weekly = aggregateWeekly(node)
			row.monthly = monthly
		}
		return []summaryTreeRow{row}
	}
}

// breakdownResourceTypes flattens a module's top-level nodes (and every
// descendant) into their resource types, feeding moduleHeading's category
// guess.
func breakdownResourceTypes(nodes []cost.Breakdown) []string {
	flat := flattenBreakdowns(nodes)
	types := make([]string, 0, len(flat))
	for _, n := range flat {
		types = append(types, n.Resource.Type)
	}
	return types
}

// printSummaryRows computes one shared left-column width across all rows
// (so dollar amounts line up down the whole tree, not just within one node
// or module) and prints them. A row with no right-hand text (a module
// heading) prints as plain text with no trailing padding.
func printSummaryRows(w io.Writer, rows []summaryTreeRow) {
	leftCol := 50
	for _, row := range rows {
		if row.blankAfter {
			continue
		}
		if displayWidth(row.left)+2 > leftCol {
			leftCol = displayWidth(row.left) + 2
		}
	}

	for _, row := range rows {
		if row.blankAfter {
			fmt.Fprintln(w, "│")
			continue
		}
		if row.right == "" {
			fmt.Fprintln(w, row.left)
		} else {
			fmt.Fprintln(w, alignMonthlyColumns(row.left, row.right, leftCol))
		}
		if row.showCost {
			printCostBlockCompact(w, row.costPrefix, row.hourly, row.weekly, row.monthly)
			fmt.Fprintln(w, treeSpacerFromPrefix(row.costPrefix))
		}
	}
}

func printCostBlockCompact(w io.Writer, prefix string, hourly, weekly, monthly float64) {
	titles := []string{i18n.T("Hour"), i18n.T("Week"), i18n.T("Month")}
	values := []string{formatCompactUSD(hourly), formatCompactUSD(weekly), formatCompactUSD(monthly)}
	head, row := prefix, prefix
	for i, minimum := range []int{7, 8, 8} {
		// Always one space between columns, also for a long title or amount.
		col := max(minimum, displayWidth(titles[i])+1, displayWidth(values[i])+1)
		head += padRightDisplay(titles[i], col)
		row += padRightDisplay(values[i], col)
	}
	fmt.Fprintln(w, head)
	fmt.Fprintln(w, row)
}

func treeSpacerFromPrefix(prefix string) string {
	b := strings.Builder{}
	b.Grow(len(prefix))
	for _, r := range prefix {
		if r == '│' {
			b.WriteRune('│')
		} else {
			b.WriteRune(' ')
		}
	}
	return b.String()
}

type summaryChild struct {
	label        string
	monthly      float64
	hourly       float64
	weekly       float64
	delta        float64
	free         bool
	notAvailable bool
}

type summaryTreeRow struct {
	left       string
	right      string
	blankAfter bool
	showCost   bool
	costPrefix string
	hourly     float64
	weekly     float64
	monthly    float64
}

func renderSummaryNodeWithChildrenRows(branch, childPrefix string, node cost.Breakdown, children []summaryChild, detailed bool) []summaryTreeRow {
	rows := make([]summaryTreeRow, 0, 1+len(children))
	rootUnavailable := aggregateUnavailable(node)
	rootRight := perMonth(formatMonthlyUSD(aggregateMonthly(node)))
	if rootUnavailable {
		rootRight = i18n.T("[Not available]")
	}
	rootRow := summaryTreeRow{
		left:  branch + i18n.Tr(resourceLabel(node.Resource)),
		right: rootRight,
	}
	if detailed && aggregateMonthly(node) > 0 && !rootUnavailable {
		rootRow.showCost = true
		rootRow.costPrefix = childPrefix
		rootRow.hourly = aggregateHourly(node)
		rootRow.weekly = aggregateWeekly(node)
		rootRow.monthly = aggregateMonthly(node)
	}
	rows = append(rows, rootRow)

	for i, child := range children {
		isLast := i == len(children)-1
		cBranch := "├── "
		if isLast {
			cBranch = "└── "
		}

		right := i18n.T("(free)")
		if child.notAvailable {
			right = i18n.T("[Not available]")
		} else if !child.free && child.monthly > 0 {
			right = perMonth(formatMonthlyUSD(child.monthly))
		}

		row := summaryTreeRow{
			left:  childPrefix + cBranch + child.label,
			right: right,
		}
		if detailed && !child.free && !child.notAvailable && child.monthly > 0 {
			row.showCost = true
			if isLast {
				row.costPrefix = childPrefix + "    "
			} else {
				row.costPrefix = childPrefix + "│   "
			}
			row.hourly = child.hourly
			row.weekly = child.weekly
			row.monthly = child.monthly
		}
		rows = append(rows, row)
	}

	return rows
}

func summarizeVPCChildren(node cost.Breakdown) []summaryChild {
	flat := flattenBreakdowns(node.Children)
	children := make([]summaryChild, 0, 3)

	for _, child := range flat {
		t := strings.ToLower(strings.TrimSpace(child.Resource.Type))
		if t == "eip" {
			children = append(children, summaryChild{label: i18n.Tr(mergedLabel(child.Resource, child.Merged)), monthly: child.Monthly, hourly: child.Hourly, weekly: child.Weekly, notAvailable: child.Unavailable})
			break
		}
	}
	for _, child := range flat {
		t := strings.ToLower(strings.TrimSpace(child.Resource.Type))
		if t == "nat_gateway" {
			children = append(children, summaryChild{label: i18n.Tr(mergedLabel(child.Resource, child.Merged)), monthly: child.Monthly, hourly: child.Hourly, weekly: child.Weekly, notAvailable: child.Unavailable})
			break
		}
	}

	children = append(children, summaryChild{label: i18n.T("subnets + routing"), free: true})
	return children
}

func summarizeDatabaseChildren(node cost.Breakdown) []summaryChild {
	flat := flattenBreakdowns(node.Children)
	children := make([]summaryChild, 0, 3)

	for _, child := range flat {
		t := strings.ToLower(strings.TrimSpace(child.Resource.Type))
		if t == "rds" && !strings.EqualFold(strings.TrimSpace(child.Resource.Name), strings.TrimSpace(node.Resource.Name)) {
			children = append(children, summaryChild{label: fmt.Sprintf("%s [RDS]%s", strings.TrimSpace(child.Resource.Name), mergedSuffix(child.Merged)), monthly: child.Monthly, hourly: child.Hourly, weekly: child.Weekly, notAvailable: child.Unavailable})
			break
		}
	}
	for _, child := range flat {
		t := strings.ToLower(strings.TrimSpace(child.Resource.Type))
		if t == "ebs" {
			volType := strings.ToUpper(strings.TrimSpace(child.Resource.VolumeType))
			if volType == "" {
				volType = "GP3"
			}
			children = append(children, summaryChild{label: fmt.Sprintf("%s [EBS %s]%s", strings.TrimSpace(child.Resource.Name), volType, mergedSuffix(child.Merged)), monthly: child.Monthly, hourly: child.Hourly, weekly: child.Weekly, notAvailable: child.Unavailable})
			break
		}
	}
	for _, child := range flat {
		t := strings.ToLower(strings.TrimSpace(child.Resource.Type))
		if t == "sqs_queue" {
			children = append(children, summaryChild{label: fmt.Sprintf("%s [SQS]%s", strings.TrimSpace(child.Resource.Name), mergedSuffix(child.Merged)), free: true})
			break
		}
	}

	if len(children) == 0 {
		children = append(children, summaryChild{label: i18n.T("other resources"), free: true})
	}

	return children
}

// hasCostedChildren reports whether any descendant of node (at any depth)
// carries its own nonzero monthly cost. Used to decide whether a node's
// children deserve their own rows instead of being silently folded into the
// parent's aggregated total.
func hasCostedChildren(node cost.Breakdown) bool {
	for _, child := range flattenBreakdowns(node.Children) {
		if child.Monthly > 0 || child.Unavailable {
			return true
		}
	}
	return false
}

// summarizeGenericChildren is the resource-type-agnostic counterpart to
// summarizeVPCChildren/summarizeDatabaseChildren: rather than hand-picking
// which child types to surface, it shows the node's own cost (if any) plus
// every descendant that carries its own cost, rolling the rest into one
// free "other resources" line.
func summarizeGenericChildren(node cost.Breakdown) []summaryChild {
	children := make([]summaryChild, 0, 4)

	if node.Unavailable {
		children = append(children, summaryChild{
			label:        i18n.T("%s (own)", mergedLabel(node.Resource, node.Merged)),
			notAvailable: true,
		})
	} else if node.Monthly > 0 {
		children = append(children, summaryChild{
			label:   i18n.T("%s (own)", mergedLabel(node.Resource, node.Merged)),
			monthly: node.Monthly,
			hourly:  node.Hourly,
			weekly:  node.Weekly,
		})
	}

	hasFree := false
	for _, child := range flattenBreakdowns(node.Children) {
		if child.Unavailable {
			children = append(children, summaryChild{
				label:        i18n.Tr(mergedLabel(child.Resource, child.Merged)),
				notAvailable: true,
			})
			continue
		}
		if child.Monthly > 0 {
			children = append(children, summaryChild{
				label:   i18n.Tr(mergedLabel(child.Resource, child.Merged)),
				monthly: child.Monthly,
				hourly:  child.Hourly,
				weekly:  child.Weekly,
			})
			continue
		}
		hasFree = true
	}

	if hasFree || len(children) == 0 {
		children = append(children, summaryChild{label: i18n.T("other resources"), free: true})
	}

	return children
}

func printSectionHeader(w io.Writer, title string) {
	line := strings.Repeat("─", sectionWidth)
	fmt.Fprintln(w, line)
	fmt.Fprintln(w, centerText(title, sectionWidth))
	fmt.Fprintln(w, line)
	fmt.Fprintln(w)
}

// printLegend prints a shared "Legend:" footer at the very end of a report —
// after everything else, including the FinOps recommendations block —
// explaining only the symbols/hints that actually appear in that particular
// report, so each RenderLegend/Render*Legend function passes its own subset
// of lines instead of one generic block that half-applies everywhere.
// precededByBar controls the separator bar above "Legend:": callers pass
// false when the FinOps recommendations block already printed one directly
// above (see RenderFinOpsRecommendations), so Legend doesn't double it up.
func printLegend(w io.Writer, precededByBar bool, lines ...string) {
	if precededByBar {
		fmt.Fprintln(w, strings.Repeat("─", sectionWidth))
	}
	fmt.Fprintln(w, i18n.T("Legend:"))
	for _, line := range lines {
		fmt.Fprintf(w, "  %s\n", line)
	}
}

func centerText(text string, width int) string {
	textWidth := displayWidth(text)
	if textWidth >= width {
		return text
	}
	left := (width - textWidth) / 2
	right := width - textWidth - left
	return strings.Repeat(" ", left) + text + strings.Repeat(" ", right)
}

func alignMonthlyColumns(left, right string, width int) string {
	maxLeft := width - 2
	lineLimit := terminalLineWidth(maxTreeLineWidth)
	fitLeft := lineLimit - 6 - displayWidth(right)
	if fitLeft < maxLeft {
		maxLeft = fitLeft
	}
	if maxLeft < 8 {
		maxLeft = 8
	}
	if displayWidth(left) > maxLeft {
		left = truncateDisplay(left, maxLeft)
	}

	gap := width - displayWidth(left)
	if gap < 2 {
		gap = 2
	}
	return left + strings.Repeat(" ", gap) + right
}

func displayWidth(value string) int { return textwidth.Of(value) }

func truncateDisplay(value string, maxWidth int) string { return textwidth.Truncate(value, maxWidth) }

func padRightDisplay(value string, width int) string { return textwidth.PadRight(value, width) }

func padLeftDisplay(value string, width int) string { return textwidth.PadLeft(value, width) }

func perMonth(amount string) string { return i18n.T("%s/month", amount) }

type labeledValue struct{ label, value string }

// printLabeledValues prints one "label value" line each, the values aligned.
func printLabeledValues(w io.Writer, rows []labeledValue) {
	col := 0
	for _, r := range rows {
		col = max(col, displayWidth(r.label))
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%s %s\n", padRightDisplay(r.label, col), r.value)
	}
}

// printValuesAt is printLabeledValues with the values at column col, or
// further right when a translated label needs it.
func printValuesAt(w io.Writer, col int, rows []labeledValue) {
	for _, r := range rows {
		col = max(col, displayWidth(r.label)+1)
	}
	for _, r := range rows {
		fmt.Fprintln(w, padRightDisplay(r.label, col)+r.value)
	}
}

// printWarning prints a "⚠" notice of two parts. In English each
// one is a line; a translation, whose length differs, is wrapped.
func printWarning(w io.Writer, first, second string) {
	if i18n.Current() == i18n.English {
		fmt.Fprintf(w, "⚠ %s\n  %s\n", first, second)
		return
	}
	gap := " "
	if i18n.Current() == i18n.Japanese {
		gap = "" // no space between sentences
	}
	printWrapped(w, "⚠ ", "  ", first+gap+second, maxTreeLineWidth)
}

func printWrapped(w io.Writer, prefix, continuation, text string, width int) {
	for i, line := range wrapWords(text, width-displayWidth(continuation)) {
		if i == 0 {
			fmt.Fprintln(w, prefix+line)
		} else {
			fmt.Fprintln(w, continuation+line)
		}
	}
}

func terminalLineWidth(defaultWidth int) int {
	cols := strings.TrimSpace(os.Getenv("COLUMNS"))
	if cols == "" {
		return defaultWidth
	}
	n, err := strconv.Atoi(cols)
	if err != nil {
		return defaultWidth
	}
	if n < 40 {
		return defaultWidth
	}
	// Keep a small safety margin to avoid wrapping on borders.
	return n - 2
}

func aggregateMonthly(node cost.Breakdown) float64 {
	total := node.Monthly
	for _, child := range node.Children {
		total += aggregateMonthly(child)
	}
	return total
}

func aggregateHourly(node cost.Breakdown) float64 {
	total := node.Hourly
	for _, child := range node.Children {
		total += aggregateHourly(child)
	}
	return total
}

func aggregateWeekly(node cost.Breakdown) float64 {
	total := node.Weekly
	for _, child := range node.Children {
		total += aggregateWeekly(child)
	}
	return total
}

// unavailableReasonRow is one resource the estimate couldn't price, plus the
// real reason from cost.HourlyRate's ErrUnpriced message.
type unavailableReasonRow struct {
	label  string
	reason string
}

// trimUnpricedSentinel returns cost.Breakdown.UnavailableReason without the
// ": no price available for this configuration" tail every ErrUnpriced
// message carries (see cost.unpricedf) — boilerplate that says nothing a
// reader needs. Returns "" for an empty/whitespace reason.
func trimUnpricedSentinel(reason string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(reason), ": "+cost.ErrUnpriced.Error()))
}

// collectUnavailableReasons walks the (already-collapsed) breakdown tree for
// every node cost.HourlyRate couldn't price and that carries a real reason
// string, returning them in tree order with exact (label, reason) duplicates
// removed. Feeds the list printed under the "could not be priced" banner so
// "[Not available]" in the tree isn't a dead end — every ErrUnpriced message
// (a Spot instance, an instance type AWS doesn't sell in the region, AWS
// Batch on SPOT/Fargate, ...) is now shown, not just computed and dropped.
func collectUnavailableReasons(nodes []cost.Breakdown) []unavailableReasonRow {
	var out []unavailableReasonRow
	seen := map[string]bool{}
	var walk func([]cost.Breakdown)
	walk = func(bs []cost.Breakdown) {
		for _, b := range bs {
			if b.Unavailable {
				reason := trimUnpricedSentinel(b.UnavailableReason)
				if reason != "" {
					label := mergedLabel(b.Resource, b.Merged)
					if key := label + "\x00" + reason; !seen[key] {
						seen[key] = true
						out = append(out, unavailableReasonRow{label: label, reason: reason})
					}
				}
			}
			walk(b.Children)
		}
	}
	walk(nodes)
	return out
}

// aggregateUnavailable reports whether node or any descendant couldn't be
// priced (cost.Breakdown.Unavailable) — used so a folded/aggregated row
// still surfaces "[Not available]" instead of silently reading as "(free)"
// or a cost total that's missing one of its parts.
func aggregateUnavailable(node cost.Breakdown) bool {
	if node.Unavailable {
		return true
	}
	for _, child := range node.Children {
		if aggregateUnavailable(child) {
			return true
		}
	}
	return false
}

// assumedVolumeRow is one resource priced from cost.Breakdown.AssumedVolume's
// flat assumed-usage-volume fallback, plus the short description of that
// baseline.
type assumedVolumeRow struct {
	label  string
	reason string
	// notMeasurable: --with-usage can't replace this baseline, so no
	// trailer suggests it (cost.Breakdown.AssumedNotMeasurable).
	notMeasurable bool
}

// collectAssumedVolumeReasons walks the (already-collapsed) breakdown tree
// for every node priced from an assumed usage volume, returning them in tree
// order with exact (label, reason) duplicates removed -- the same shape
// collectUnavailableReasons already uses for the "could not be priced"
// banner.
func collectAssumedVolumeReasons(nodes []cost.Breakdown) []assumedVolumeRow {
	var out []assumedVolumeRow
	seen := map[string]bool{}
	var walk func([]cost.Breakdown)
	walk = func(bs []cost.Breakdown) {
		for _, b := range bs {
			if b.AssumedVolume && b.AssumedVolumeReason != "" {
				label := mergedLabel(b.Resource, b.Merged)
				if key := label + "\x00" + b.AssumedVolumeReason; !seen[key] {
					seen[key] = true
					out = append(out, assumedVolumeRow{label: label, reason: b.AssumedVolumeReason, notMeasurable: b.AssumedNotMeasurable})
				}
			}
			walk(b.Children)
		}
	}
	walk(nodes)
	return out
}

// aggregateAssumedVolume reports whether node or any descendant was priced
// from an assumed usage volume (cost.Breakdown.AssumedVolume) -- the
// AssumedVolume analog of aggregateUnavailable.
func aggregateAssumedVolume(node cost.Breakdown) bool {
	if node.AssumedVolume {
		return true
	}
	for _, child := range node.Children {
		if aggregateAssumedVolume(child) {
			return true
		}
	}
	return false
}

// assumedVolumeTrailer is the tier/flag-dependent sentence appended after
// each assumed-volume resource's baseline description, telling the reader
// exactly what would turn that placeholder into a real number:
//   - Free: nudge to upgrade (--with-usage itself is Roots-gated).
//   - Roots, --with-usage not passed this run: nudge to pass the flag.
//   - Roots, --with-usage passed: the flag is already on, so this resource
//     simply had no real CloudWatch data to use this run (e.g. brand new,
//     no traffic yet) -- promising "add --with-usage" here would be false.
func assumedVolumeTrailer(isPro, withUsage bool) string {
	switch {
	case !isPro:
		return i18n.N("Add --with-usage for a real number (CloudCostTree Roots).")
	case !withUsage:
		return i18n.N("Add --with-usage to this run for a real number.")
	default:
		return i18n.N("No real usage data was available for this resource this run -- showing the assumed baseline.")
	}
}

// assumedVolumeNotes formats collectAssumedVolumeReasons(nodes) as one
// export.Document.Notes string per resource -- the Markdown/HTML/PR-comment/
// Slack renderers each print/join doc.Notes as standalone lines (see
// pkg/export's writeMarkdownNotes/renderHTML/renderSlack), unlike the
// console banner's own header + indented bullet list, so this collapses
// each resource down to a single self-contained sentence instead. Returns
// nil (never an empty non-nil slice) when nothing was assumed, so a caller
// building export.Document{Notes: assumedVolumeNotes(...)} gets the same
// "omit the field" behavior the JSON/omitempty tag already gives every
// other Notes producer.
func assumedVolumeNotes(nodes []cost.Breakdown, isPro, withUsage bool) []string {
	return assumedVolumeRowNotes(collectAssumedVolumeReasons(nodes), isPro, withUsage)
}

// printAssumedVolumeBlock prints the console banner listing every resource
// priced from an assumed value (nothing when reasons is empty), shared by
// the tree, what-if and diff reports; total names the figure they feed.
func printAssumedVolumeBlock(w io.Writer, total string, reasons []assumedVolumeRow, isPro, withUsage bool) {
	if len(reasons) == 0 {
		return
	}
	printWarning(w,
		i18n.T("One or more resources are priced from an assumed usage volume, size or OS, not your real one —"),
		i18n.T("treat their %s contribution as a rough placeholder.", total))
	trailer := assumedVolumeTrailer(isPro, withUsage)
	for _, a := range reasons {
		fmt.Fprintf(w, "  • %s\n", i18n.Tr(a.label))
		text := i18n.T("assumed %s. %s", a.reason, trailer)
		if a.notMeasurable {
			text = i18n.T("assumed %s.", a.reason)
		}
		for _, line := range wrapWords(text, maxTreeLineWidth-4) {
			fmt.Fprintf(w, "    %s\n", line)
		}
	}
}

// assumedVolumeRowNotes is assumedVolumeNotes for already-collected rows.
func assumedVolumeRowNotes(reasons []assumedVolumeRow, isPro, withUsage bool) []string {
	if len(reasons) == 0 {
		return nil
	}
	trailer := assumedVolumeTrailer(isPro, withUsage)
	notes := make([]string, 0, len(reasons))
	for _, r := range reasons {
		if r.notMeasurable {
			notes = append(notes, i18n.N("%s — assumed %s.", r.label, r.reason))
			continue
		}
		notes = append(notes, i18n.N("%s — assumed %s. %s", r.label, r.reason, trailer))
	}
	return notes
}

func collapseBreakdowns(nodes []cost.Breakdown, parentKey string) ([]cost.Breakdown, cost.Breakdown) {
	if len(nodes) == 0 {
		return nil, cost.Breakdown{}
	}

	merged := make(map[string]*cost.Breakdown, len(nodes))
	order := make([]string, 0, len(nodes))
	carry := cost.Breakdown{}

	for _, node := range nodes {
		children, childCarry := collapseBreakdowns(node.Children, collapseKey(node.Resource))
		// childCarry.Children (any grandchild carried up because it shared a
		// same-label child's own collapse key) must be appended here, not
		// dropped: this node's Children previously lost that grandchild's
		// cost entirely (present in nothing -- not this node's total, not any
		// row) whenever a same-label sibling carried a costed child of its
		// own into itself. See the "carried costed grandchild" fix note
		// below at the parentKey branch for how that carried Children slice
		// is threaded further up when this node itself gets carried again.
		node.Children = append(children, childCarry.Children...)
		node.Hourly += childCarry.Hourly
		node.Weekly += childCarry.Weekly
		node.Monthly += childCarry.Monthly
		node.Merged += childCarry.Merged
		// A carried-up child that couldn't be priced must mark this node
		// Unavailable too, or its missing cost silently vanishes from every
		// merged/collapsed total with no [Not available] marker anywhere.
		if childCarry.Unavailable && !node.Unavailable {
			node.Unavailable = true
			node.UnavailableReason = childCarry.UnavailableReason
		}
		// Same reasoning as Unavailable just above -- a carried-up child
		// priced from an assumed volume must not let that fact silently
		// vanish when it's folded into this node's total.
		if childCarry.AssumedVolume && !node.AssumedVolume {
			node.AssumedVolume = true
			node.AssumedVolumeReason = childCarry.AssumedVolumeReason
			node.AssumedNotMeasurable = childCarry.AssumedNotMeasurable
		}

		key := collapseKey(node.Resource)
		if parentKey != "" && key == parentKey {
			carry.Hourly += node.Hourly
			carry.Weekly += node.Weekly
			carry.Monthly += node.Monthly
			carry.Merged += node.Merged
			carry.Children = append(carry.Children, node.Children...)
			if node.Unavailable && !carry.Unavailable {
				carry.Unavailable = true
				carry.UnavailableReason = node.UnavailableReason
			}
			if node.AssumedVolume && !carry.AssumedVolume {
				carry.AssumedVolume = true
				carry.AssumedVolumeReason = node.AssumedVolumeReason
				carry.AssumedNotMeasurable = node.AssumedNotMeasurable
			}
			continue
		}
		if existing, ok := merged[key]; ok {
			existing.Hourly += node.Hourly
			existing.Weekly += node.Weekly
			existing.Monthly += node.Monthly
			existing.Merged += node.Merged
			existing.Children = append(existing.Children, node.Children...)
			// Same-label siblings merging into one "xN" row must never let a
			// priced sibling silently overwrite/hide an unpriced one -- the
			// merged row has to stay flagged Unavailable if ANY contributor
			// was, the same OR-in behavior collapseWhatIfDisplay already has.
			if node.Unavailable && !existing.Unavailable {
				existing.Unavailable = true
				existing.UnavailableReason = node.UnavailableReason
			}
			if node.AssumedVolume && !existing.AssumedVolume {
				existing.AssumedVolume = true
				existing.AssumedVolumeReason = node.AssumedVolumeReason
				existing.AssumedNotMeasurable = node.AssumedNotMeasurable
			}
			continue
		}

		copyNode := node
		merged[key] = &copyNode
		order = append(order, key)
	}

	result := make([]cost.Breakdown, 0, len(order))
	for _, key := range order {
		result = append(result, *merged[key])
	}

	return result, carry
}

// collapseKey identifies which sibling resources collapseBreakdowns/
// collapseWhatIfDisplay should merge into a single "×N" row. It's scoped by
// Terragrunt stack and Terraform module (in that order) as well as the
// resource's own display label, so same-named/same-shaped resources that
// merely happen to live in different stacks or modules (e.g. the same
// module's "bucket" resource deployed under both live/dev and live/prod)
// are never silently summed into one row attributed to a single module/stack
// heading — mirroring the identical fix applied to comparisonName in
// comparison.go for the same reason. Input with no StackPath/ModulePath at
// all (the common case) is unaffected: this returns exactly what it always
// has.
func collapseKey(resource model.Resource) string {
	key := strings.ToLower(strings.TrimSpace(resourceLabel(resource)))
	if module := strings.ToLower(strings.TrimSpace(resource.ModulePath)); module != "" {
		key = module + "/" + key
	}
	if stack := strings.ToLower(strings.TrimSpace(resource.StackPath)); stack != "" {
		key = stack + "/" + key
	}
	return key
}

func resourceOrderKey(resourceType string) int {
	t := strings.ToLower(strings.TrimSpace(resourceType))
	switch t {
	case "vpc":
		return 0
	case "internet_gateway", "subnet", "route_table", "route", "route_table_association", "security_group", "security_group_rule", "nat_gateway", "eip", "default_route_table", "default_network_acl", "default_security_group", "db_subnet_group", "vpc_endpoint", "vpn_connection", "vpn_gateway", "transit_gateway", "alb", "nlb", "elb":
		return 1
	case "ec2", "eks_cluster", "ecs_service", "ecs_task_definition", "lambda_function":
		return 2
	case "ebs", "efs", "efs_file_system", "s3", "s3_bucket", "cloudfront_distribution":
		return 3
	case "rds", "rds_cluster", "dynamodb_table", "elasticache_cluster", "redshift":
		return 4
	default:
		return 9
	}
}

func printTopCostDrivers(w io.Writer, breakdown cost.Breakdown, detailed bool) {
	rows := computeTopCostDrivers(breakdown, detailed)
	if len(rows) == 0 {
		fmt.Fprintln(w, i18n.T("No cost drivers found."))
		return
	}
	for i := range rows {
		if rows[i].others {
			rows[i].label = i18n.T("others")
		}
	}
	printDistributionRows(w, rows)
}

// computeTopCostDrivers is the data half of printTopCostDrivers, split out so
// the export builders (BuildTreeDocument) can reuse the exact same ranking
// and "others" rollup logic without printing anything.
func computeTopCostDrivers(breakdown cost.Breakdown, detailed bool) []distributionRow {
	total := breakdown.Monthly
	if total <= 0 {
		return nil
	}

	drivers := flattenBreakdowns(breakdown.Children)
	filtered := drivers[:0]
	for _, driver := range drivers {
		if driver.Monthly <= 0 {
			continue
		}
		filtered = append(filtered, driver)
	}
	drivers = filtered

	if len(drivers) == 0 {
		return nil
	}

	sort.Slice(drivers, func(i, j int) bool {
		return drivers[i].Monthly > drivers[j].Monthly
	})

	shares := make([]float64, len(drivers))
	for i, d := range drivers {
		shares[i] = d.Monthly / total * 100
	}
	percentages := largestRemainderPercents(shares)

	if detailed {
		rows := make([]distributionRow, 0, len(drivers))
		for _, d := range drivers {
			pct := (d.Monthly / total) * 100
			rows = append(rows, distributionRow{
				label: detailedDriverLabel(d),
				pct:   fmt.Sprintf("%.1f%%", pct),
				cost:  formatMonthlyUSD(d.Monthly),
			})
		}
		return rows
	}

	limit := 3
	rows := make([]distributionRow, 0, limit+1)
	if len(drivers) <= limit {
		for i, d := range drivers {
			rows = append(rows, distributionRow{
				label: driverLabel(d.Resource),
				pct:   fmt.Sprintf("%d%%", percentages[i]),
				cost:  formatMonthlyUSD(d.Monthly),
			})
		}
		return rows
	}

	for i := 0; i < limit; i++ {
		d := drivers[i]
		rows = append(rows, distributionRow{
			label: driverLabel(d.Resource),
			pct:   fmt.Sprintf("%d%%", percentages[i]),
			cost:  formatMonthlyUSD(d.Monthly),
		})
	}

	othersPct := 0
	othersMonthly := 0.0
	for i := limit; i < len(drivers); i++ {
		othersPct += percentages[i]
		othersMonthly += drivers[i].Monthly
	}

	rows = append(rows, distributionRow{
		label:  "others",
		others: true,
		pct:    fmt.Sprintf("%d%%", othersPct),
		cost:   formatMonthlyUSD(othersMonthly),
	})

	return rows
}

// largestRemainderPercents rounds shares (percent values, in descending
// order) to whole percents that sum to 100: every share is floored, then the
// points still missing go one each to the largest fractional parts (the
// earlier, costlier row on a tie). Since the shares are sorted, a row never
// ends up above a costlier row. Before this, every share was truncated and
// the last row took the whole leftover, so $7.52 of $192.64 (3.9%) printed
// 5% while $9.00 (4.7%) printed 4%.
func largestRemainderPercents(shares []float64) []int {
	out := make([]int, len(shares))
	missing := 100
	for i, s := range shares {
		out[i] = int(math.Floor(s))
		missing -= out[i]
	}
	if missing <= 0 {
		return out
	}
	order := make([]int, len(shares))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		fa := shares[order[a]] - math.Floor(shares[order[a]])
		fb := shares[order[b]] - math.Floor(shares[order[b]])
		return fa > fb
	})
	for i := 0; missing > 0 && len(order) > 0; i = (i + 1) % len(order) {
		out[order[i]]++
		missing--
	}
	return out
}

type distributionRow struct {
	others bool // the "others" rollup, not a resource with that name
	label  string
	pct    string
	cost   string
}

func printDistributionRows(w io.Writer, rows []distributionRow) {
	labelWidth := 18
	pctWidth := 0

	for _, row := range rows {
		if displayWidth(row.label) > labelWidth {
			labelWidth = displayWidth(row.label)
		}
		if displayWidth(row.pct) > pctWidth {
			pctWidth = displayWidth(row.pct)
		}
	}

	for i, row := range rows {
		fmt.Fprintf(
			w,
			"%d. %s  %s  (%s)\n",
			i+1,
			padRightDisplay(row.label, labelWidth),
			padLeftDisplay(row.pct, pctWidth),
			row.cost,
		)
	}
}

func driverLabel(resource model.Resource) string {
	label := resourceLabel(resource)
	label = strings.TrimSpace(label)
	if idx := strings.Index(label, "["); idx >= 0 {
		label = strings.TrimSpace(label[:idx])
	}
	return withStackModuleSuffix(label, resource)
}

func detailedDriverLabel(driver cost.Breakdown) string {
	r := driver.Resource
	t := strings.ToLower(strings.TrimSpace(r.Type))
	name := strings.TrimSpace(r.Name)
	if name == "" {
		name = driverLabel(r)
	}

	switch t {
	case "ec2":
		instanceType := strings.TrimSpace(r.InstanceType)
		if instanceType == "" {
			instanceType = "unknown"
		}
		return withStackModuleSuffix(fmt.Sprintf("%s (%s)", name, instanceType), r)
	case "eip":
		return withStackModuleSuffix(fmt.Sprintf("%s [EIP]", name), r)
	default:
		return driverLabel(r)
	}
}

// withStackModuleSuffix appends a resource's Terragrunt stack and/or
// Terraform module context to a Cost Distribution label (e.g. "bucket
// (live/prod/storage)", or "vpc (live/prod/us-east-1/mysql › module.vpc)"
// when both apply), so a same-named/same-shaped resource that repeats
// across stacks or modules (e.g. the same module deployed under both
// live/dev and live/prod) stays distinguishable even in the flat,
// stack/module-agnostic distribution ranking. A no-op for resources outside
// any stack or module.
func withStackModuleSuffix(label string, resource model.Resource) string {
	stack := strings.TrimSpace(resource.StackPath)
	module := strings.TrimSpace(resource.ModulePath)

	switch {
	case stack != "" && module != "":
		return fmt.Sprintf("%s (%s › %s)", label, stack, module)
	case stack != "":
		return fmt.Sprintf("%s (%s)", label, stack)
	case module != "":
		return fmt.Sprintf("%s (%s)", label, module)
	default:
		return label
	}
}

func flattenBreakdowns(nodes []cost.Breakdown) []cost.Breakdown {
	result := make([]cost.Breakdown, 0)
	for _, node := range nodes {
		result = append(result, node)
		result = append(result, flattenBreakdowns(node.Children)...)
	}
	return result
}

func countBillableResources(nodes []cost.Breakdown) int {
	total := 0
	for _, node := range nodes {
		if node.Monthly > 0 {
			total++
		}
		total += countBillableResources(node.Children)
	}
	return total
}

// mergedLabel appends a "×N" suffix to a resource's label when N distinct
// same-label resources were summed into this single row by collapseBreakdowns
// (e.g. several ec2 instances that ended up with the same instance type),
// so the total isn't mistaken for a single resource's cost.
func mergedLabel(resource model.Resource, merged int) string {
	if merged > 1 {
		return i18n.N("%s ×%d", resourceLabel(resource), merged)
	}
	return resourceLabel(resource)
}

// mergedSuffix returns " ×N" when N distinct same-label resources were
// summed into one row by collapseBreakdowns/collapseWhatIfDisplay, or ""
// when there's nothing to disambiguate.
func mergedSuffix(merged int) string {
	if merged > 1 {
		return fmt.Sprintf(" ×%d", merged)
	}
	return ""
}

// resourceLabel names a resource by name and kind. One the configuration stops
// on a schedule also says the hours it is priced for: "main [RDS instance, 196
// h/month]".
func resourceLabel(resource model.Resource) string {
	label := kindLabel(resource)
	if !resource.ScheduledHours || resource.HoursPerMonth <= 0 {
		return label
	}
	if inner, ok := strings.CutSuffix(label, "]"); ok {
		return i18n.N("%s, %.0f h/month]", inner, resource.HoursPerMonth)
	}
	return i18n.N("%s [%.0f h/month]", label, resource.HoursPerMonth)
}

func kindLabel(resource model.Resource) string {
	name := strings.TrimSpace(resource.Name)
	if name == "" {
		name = strings.ReplaceAll(strings.ToLower(resource.Type), "_", " ")
	}

	if isGenericResourceName(name, resource.Type) {
		switch strings.ToLower(resource.Type) {
		case "nat_gateway":
			return "NAT Gateway"
		case "alb":
			return "ALB"
		case "nlb":
			return "NLB"
		case "cloudfront_distribution":
			return "CloudFront distribution"
		case "rds":
			return "RDS instance"
		case "rds_cluster":
			return "RDS cluster"
		case "dynamodb_table":
			return "DynamoDB table"
		case "elasticache_cluster":
			return "ElastiCache cluster"
		case "efs_file_system":
			return "EFS file system"
		case "s3_bucket":
			return "S3 bucket"
		case "lambda_function":
			return "Lambda function"
		case "ecs_service":
			return "ECS service"
		case "ecs_task_definition", "ecs_task_definition_referenced":
			return "ECS task definition"
		case "eks_cluster":
			return "EKS cluster"
		case "vpn_connection":
			return "VPN connection"
		}
	}

	switch strings.ToLower(resource.Type) {
	case "ec2":
		instanceType := strings.TrimSpace(resource.InstanceType)
		if instanceType == "" {
			instanceType = "unknown"
		}
		return fmt.Sprintf("%s [EC2 %s]", name, instanceType)
	case "ebs":
		volumeType := resource.VolumeType
		if volumeType == "" {
			// Match pkg/cost/prices.go's HourlyRate default: AWS's real
			// CreateVolume default VolumeType is "gp2", not "gp3" — showing
			// "gp3" here would mislabel what this resource is actually
			// priced as.
			volumeType = "gp2"
		}
		return fmt.Sprintf("%s [EBS %s %dGB]", name, strings.ToUpper(volumeType), resource.SizeGB)
	case "s3_bucket":
		return fmt.Sprintf("%s [S3 bucket]", name)
	case "efs_file_system":
		return fmt.Sprintf("%s [EFS file system]", name)
	case "rds":
		return fmt.Sprintf("%s [RDS instance]", name)
	case "rds_cluster":
		return fmt.Sprintf("%s [RDS cluster]", name)
	case "dynamodb_table":
		return fmt.Sprintf("%s [DynamoDB table]", name)
	case "elasticache_cluster":
		return fmt.Sprintf("%s [ElastiCache cluster]", name)
	case "nat_gateway":
		return fmt.Sprintf("%s [NAT Gateway]", name)
	case "alb":
		return fmt.Sprintf("%s [ALB]", name)
	case "nlb":
		return fmt.Sprintf("%s [NLB]", name)
	case "cloudfront_distribution":
		return fmt.Sprintf("%s [CloudFront distribution]", name)
	case "vpn_connection":
		return fmt.Sprintf("%s [VPN connection]", name)
	case "lambda_function":
		return fmt.Sprintf("%s [Lambda function]", name)
	case "ecs_service":
		return fmt.Sprintf("%s [ECS service]", name)
	case "ecs_task_definition", "ecs_task_definition_referenced":
		return fmt.Sprintf("%s [ECS task definition]", name)
	case "eks_cluster":
		return fmt.Sprintf("%s [EKS cluster]", name)
	case "eks_capability":
		capType := strings.TrimSpace(resource.CapabilityType)
		if capType == "" {
			capType = "unknown"
		}
		return fmt.Sprintf("%s [EKS Capability %s]", name, capType)
	case "guardduty_detector_feature":
		return fmt.Sprintf("%s [GuardDuty %s]", name, resource.GuardDutyFeatureName)
	case "s3_bucket_replication":
		return fmt.Sprintf("%s [S3 Replication]", name)
	case "s3":
		return fmt.Sprintf("%s [S3 storage]", name)
	case "efs":
		return fmt.Sprintf("%s [EFS storage]", name)
	case "infrastructure":
		return name
	default:
		return fmt.Sprintf("%s [%s]", name, strings.ToUpper(resource.Type))
	}
}

func isGenericResourceName(name, resourceType string) bool {
	return strings.EqualFold(name, resourceType) || strings.EqualFold(name, strings.TrimPrefix(resourceType, "aws_")) || strings.HasPrefix(name, "this[")
}

func formatMonthlyUSD(value float64) string {
	return fmt.Sprintf("$%.2f", value)
}

// formatMonthlyRangeUSD renders a low–high dollar band as "$480.12 – $540.44".
func formatMonthlyRangeUSD(low, high float64) string {
	return fmt.Sprintf("%s – %s", formatMonthlyUSD(low), formatMonthlyUSD(high))
}

// pricingBasisDisclosure is the always-present one-liner that keeps the
// headline honest: every figure in the report is AWS on-demand list price,
// before any commitment discount, credit or tax is applied. Printed in the
// Current Total block of every cost report (written to be readable on its
// own, with no hedging). Once
// account-level Savings Plan / RI coverage is shown alongside list price,
// this text is superseded by a version that names the effective rate.
const pricingBasisDisclosure = "List price · AWS on-demand · before Savings Plans / Reserved Instances / free tier / credits / tax."

// printPricingBasisDisclosure writes pricingBasisDisclosure word-wrapped to
// the tree width, so it lines up with the rest of the Current Total block
// instead of overflowing past it.
func printPricingBasisDisclosure(w io.Writer) {
	for _, line := range wrapWords(i18n.T(pricingBasisDisclosure), maxTreeLineWidth) {
		fmt.Fprintln(w, line)
	}
}

func formatSummaryUSD(value float64) string {
	return fmt.Sprintf("$%.2f", value)
}

func formatCompactUSD(value float64) string {
	if value >= 1 {
		return fmt.Sprintf("$%.2f", value)
	}
	return fmt.Sprintf("$%.3f", value)
}
