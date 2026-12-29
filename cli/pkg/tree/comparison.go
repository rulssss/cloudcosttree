package tree

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

type changeKind string

const (
	changeAdded    changeKind = "+"
	changeRemoved  changeKind = "-"
	changeModified changeKind = "~"
)

type resourceSnapshot struct {
	Node  cost.Breakdown
	Key   string
	Path  []string
	Depth int
}

type resourceChange struct {
	Kind         changeKind
	Baseline     *resourceSnapshot
	Current      *resourceSnapshot
	DeltaMonthly float64
	SummaryLabel string
}

type comparisonResult struct {
	BaselineMonthly float64
	CurrentMonthly  float64
	DeltaMonthly    float64
	Added           []resourceChange
	Removed         []resourceChange
	Modified        []resourceChange
	CurrentChangeBy map[string]resourceChange
}

const (
	comparisonTreeValueColumn = 48
	maxComparisonLineWidth    = 72
)

// RenderComparison prints a side-by-side style cost comparison report.
func RenderComparison(w io.Writer, baselineInfra model.Infrastructure, baseline cost.Breakdown, currentInfra model.Infrastructure, current cost.Breakdown, isPro, withUsage bool) {
	baselineChildren, _ := collapseBreakdowns(baseline.Children, "")
	currentChildren, _ := collapseBreakdowns(current.Children, "")

	comparison := buildComparison(baselineChildren, currentChildren, baseline.Monthly, current.Monthly)

	printSectionHeader(w, i18n.T("INFRASTRUCTURE COST COMPARISON"))
	totals := []labeledValue{
		{i18n.T("Total Previous:"), i18n.T("%s /month", formatMonthlyUSD(comparison.BaselineMonthly))},
		{i18n.T("Total Current:"), i18n.T("%s /month", formatMonthlyUSD(comparison.CurrentMonthly))},
	}
	if current.HasMonthlyRange {
		totals = append(totals, labeledValue{"  " + i18n.T("Current range:"),
			i18n.T("%s /month", formatMonthlyRangeUSD(current.MonthlyRangeLow, current.MonthlyRangeHigh)) +
				"   " + i18n.T("(±1σ measured usage variance, --with-usage)")})
	}
	totals = append(totals, labeledValue{i18n.T("Δ Cost:"), i18n.T("%s /month", formatDeltaUSD(comparison.DeltaMonthly)) + " (" + formatDeltaPercent(comparison.BaselineMonthly, comparison.DeltaMonthly) + ")"})
	printValuesAt(w, 20, totals)
	printPricingBasisDisclosure(w)
	printAssumedVolumeBlock(w, i18n.N("Total Current"), collectAssumedVolumeReasons(currentChildren), isPro, withUsage)
	fmt.Fprintln(w)
	printValuesAt(w, 20, []labeledValue{
		{i18n.T("Resources added:"), strconv.Itoa(len(comparison.Added))},
		{i18n.T("Resources modified:"), strconv.Itoa(len(comparison.Modified))},
		{i18n.T("Resources removed:"), strconv.Itoa(len(comparison.Removed))},
	})
	fmt.Fprintln(w)

	printSectionHeader(w, i18n.T("CHANGES SUMMARY"))
	if len(comparison.Added)+len(comparison.Modified)+len(comparison.Removed) == 0 {
		fmt.Fprintln(w, i18n.T("No changes detected."))
	} else {
		rows := make([]comparisonSummaryRow, 0, len(comparison.Added)+len(comparison.Modified)+len(comparison.Removed))
		for _, c := range comparison.Added {
			rows = append(rows, comparisonSummaryRow{left: fmt.Sprintf("%s %s", c.Kind, i18n.Tr(c.SummaryLabel)), right: perMonth(formatDeltaUSD(c.DeltaMonthly))})
		}
		for _, c := range comparison.Modified {
			rows = append(rows, comparisonSummaryRow{left: fmt.Sprintf("%s %s", c.Kind, i18n.Tr(c.SummaryLabel)), right: perMonth(formatDeltaUSD(c.DeltaMonthly))})
		}
		for _, c := range comparison.Removed {
			rows = append(rows, comparisonSummaryRow{left: fmt.Sprintf("%s %s", c.Kind, i18n.Tr(c.SummaryLabel)), right: perMonth(formatDeltaUSD(c.DeltaMonthly))})
		}
		printComparisonSummaryRows(w, rows)
	}
	fmt.Fprintln(w)

	printSectionHeader(w, i18n.T("INFRASTRUCTURE TREE (Current)")+fmt.Sprintf("   [Δ %s]", formatDeltaUSD(comparison.DeltaMonthly)))
	environment := strings.TrimSpace(currentInfra.Name)
	if environment == "" {
		environment = "production"
	}
	provider := strings.ToUpper(strings.TrimSpace(currentInfra.Provider))
	if provider == "" {
		provider = "AWS"
	}
	fmt.Fprintf(w, "%s (%s) [%s]\n", environment, provider, perMonth(formatMonthlyUSD(comparison.CurrentMonthly)))
	fmt.Fprintln(w, "│")

	renderComparisonTree(w, currentChildren, comparison.CurrentChangeBy)
	fmt.Fprintln(w)

	printSectionHeader(w, i18n.T("COST DISTRIBUTION (Current)"))
	printTopCostDriversComparison(w, cost.Breakdown{Monthly: current.Monthly, Children: currentChildren})
	fmt.Fprintln(w)

}

// RenderComparisonLegend prints the diff-mode Legend footer. Call it last —
// after RenderFinOpsRecommendations — passing precededByBar as whatever that
// call returned; see RenderLegend for why.
func RenderComparisonLegend(w io.Writer, precededByBar bool) {
	printLegend(w, precededByBar,
		legendLine(8, i18n.T("(free)"), i18n.T("Resource with no direct cost")),
		legendLine(8, "★", i18n.T("Resource added, modified, or removed vs. the baseline")),
		legendLine(8, "Δ", i18n.T("Cost difference vs. the baseline")),
		i18n.T("Flags: --help to see all available flags"),
	)
}

// legendLine is one "symbol = meaning" line, the "=" at column col.
func legendLine(col int, symbol, meaning string) string {
	return padRightDisplay(symbol, max(col, displayWidth(symbol)+1)) + "= " + meaning
}

func buildComparison(baselineChildren, currentChildren []cost.Breakdown, baselineMonthly, currentMonthly float64) comparisonResult {
	baselineFlat := flattenForComparison(baselineChildren)
	currentFlat := flattenForComparison(currentChildren)

	baselineByKey := make(map[string]resourceSnapshot, len(baselineFlat))
	for _, snap := range baselineFlat {
		baselineByKey[snap.Key] = snap
	}

	currentByKey := make(map[string]resourceSnapshot, len(currentFlat))
	for _, snap := range currentFlat {
		currentByKey[snap.Key] = snap
	}

	added := make([]resourceChange, 0)
	removed := make([]resourceChange, 0)
	modified := make([]resourceChange, 0)
	currentChanges := make(map[string]resourceChange)

	for _, currentSnap := range currentFlat {
		baselineSnap, exists := baselineByKey[currentSnap.Key]
		if !exists {
			change := resourceChange{
				Kind:         changeAdded,
				Current:      &currentSnap,
				DeltaMonthly: currentSnap.Node.Monthly,
				SummaryLabel: resourceLabel(currentSnap.Node.Resource),
			}
			added = append(added, change)
			currentChanges[currentSnap.Key] = change
			continue
		}

		delta := currentSnap.Node.Monthly - baselineSnap.Node.Monthly
		if resourceChanged(baselineSnap.Node.Resource, currentSnap.Node.Resource) || math.Abs(delta) > 0.00001 {
			change := resourceChange{
				Kind:         changeModified,
				Baseline:     &baselineSnap,
				Current:      &currentSnap,
				DeltaMonthly: delta,
				SummaryLabel: modifiedSummaryLabel(baselineSnap.Node.Resource, currentSnap.Node.Resource),
			}
			modified = append(modified, change)
			currentChanges[currentSnap.Key] = change
		}
	}

	for _, baselineSnap := range baselineFlat {
		if _, exists := currentByKey[baselineSnap.Key]; exists {
			continue
		}

		removed = append(removed, resourceChange{
			Kind:         changeRemoved,
			Baseline:     &baselineSnap,
			DeltaMonthly: -baselineSnap.Node.Monthly,
			SummaryLabel: resourceLabel(baselineSnap.Node.Resource),
		})
	}

	sort.SliceStable(added, func(i, j int) bool {
		return math.Abs(added[i].DeltaMonthly) > math.Abs(added[j].DeltaMonthly)
	})
	sort.SliceStable(modified, func(i, j int) bool {
		return math.Abs(modified[i].DeltaMonthly) > math.Abs(modified[j].DeltaMonthly)
	})
	sort.SliceStable(removed, func(i, j int) bool {
		return math.Abs(removed[i].DeltaMonthly) > math.Abs(removed[j].DeltaMonthly)
	})

	return comparisonResult{
		BaselineMonthly: baselineMonthly,
		CurrentMonthly:  currentMonthly,
		DeltaMonthly:    currentMonthly - baselineMonthly,
		Added:           added,
		Removed:         removed,
		Modified:        modified,
		CurrentChangeBy: currentChanges,
	}
}

func flattenForComparison(nodes []cost.Breakdown) []resourceSnapshot {
	result := make([]resourceSnapshot, 0)

	var walk func(items []cost.Breakdown, path []string, depth int)
	walk = func(items []cost.Breakdown, path []string, depth int) {
		nameCounts := map[string]int{}
		for _, node := range items {
			name := comparisonName(node.Resource)
			nameCounts[name]++
			position := nameCounts[name]

			currentPath := append(append([]string{}, path...), fmt.Sprintf("%s#%d", name, position))
			key := strings.ToLower(strings.Join(currentPath, "/"))
			result = append(result, resourceSnapshot{Node: node, Key: key, Path: currentPath, Depth: depth})

			if len(node.Children) > 0 {
				walk(node.Children, currentPath, depth+1)
			}
		}
	}

	walk(nodes, nil, 0)
	return result
}

// comparisonName builds the identity string flattenForComparison/
// buildComparisonEntries key a resource by, scoped by its Terragrunt stack
// and Terraform module (in that order) as well as its own name/type — so a
// same-named resource in two different modules or stacks (e.g. "app" under
// both live/dev and live/prod) is never cross-matched between baseline and
// current just because they happen to sort into the same position. Input
// with no StackPath/ModulePath at all (the common case) is unaffected: this
// returns exactly what it always has.
func comparisonName(resource model.Resource) string {
	name := strings.TrimSpace(resource.Name)
	if name == "" {
		name = strings.TrimSpace(resource.Type)
	}
	name = strings.ToLower(name)

	if module := strings.ToLower(strings.TrimSpace(resource.ModulePath)); module != "" {
		name = module + "/" + name
	}
	if stack := strings.ToLower(strings.TrimSpace(resource.StackPath)); stack != "" {
		name = stack + "/" + name
	}
	return name
}

func resourceChanged(a, b model.Resource) bool {
	return !strings.EqualFold(strings.TrimSpace(a.Type), strings.TrimSpace(b.Type)) ||
		!strings.EqualFold(strings.TrimSpace(a.Name), strings.TrimSpace(b.Name)) ||
		!strings.EqualFold(strings.TrimSpace(a.InstanceType), strings.TrimSpace(b.InstanceType)) ||
		a.SizeGB != b.SizeGB ||
		!strings.EqualFold(strings.TrimSpace(a.VolumeType), strings.TrimSpace(b.VolumeType)) ||
		!strings.EqualFold(strings.TrimSpace(a.Region), strings.TrimSpace(b.Region))
}

func modifiedSummaryLabel(old, current model.Resource) string {
	if strings.EqualFold(old.Type, "ec2") {
		oldType := strings.TrimSpace(old.InstanceType)
		if oldType == "" {
			oldType = "unknown"
		}
		newType := strings.TrimSpace(current.InstanceType)
		if newType == "" {
			newType = "unknown"
		}
		if !strings.EqualFold(oldType, newType) {
			name := strings.TrimSpace(current.Name)
			if name == "" {
				name = "ec2"
			}
			return i18n.N("%s [EC2 %s → %s]", name, oldType, newType)
		}
	}
	return resourceLabel(current)
}

type comparisonSummaryRow struct {
	left  string
	right string
}

func printComparisonSummaryRows(w io.Writer, rows []comparisonSummaryRow) {
	width := 52
	for _, row := range rows {
		if displayWidth(row.left)+2 > width {
			width = displayWidth(row.left) + 2
		}
	}
	for _, row := range rows {
		fmt.Fprintln(w, alignColumns(row.left, row.right, width))
	}
}

func alignColumns(left, right string, width int) string {
	maxLeft := width - 2
	lineLimit := terminalLineWidth(maxComparisonLineWidth)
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

type comparisonEntry struct {
	node       cost.Breakdown
	path       []string
	key        string
	isEllipsis bool
	isTopLevel bool
}

func comparisonEntryModulePath(e comparisonEntry) string { return e.node.Resource.ModulePath }
func comparisonEntryStackPath(e comparisonEntry) string  { return e.node.Resource.StackPath }

// renderComparisonTree prints the current-tree section of a diff report.
// When the infrastructure came from a Terragrunt root, its top-level
// resources are grouped into named stack sections first (each further
// grouped by Terraform module inside it, see renderStackGroupedComparisonTree);
// with Terraform modules but no stacks, top-level resources are grouped into
// named module sections directly (each a tight block, with module headings
// carrying no cost/delta of their own — see moduleHeading); with neither, it
// falls back to the identical flat rendering used before module support
// existed.
func renderComparisonTree(w io.Writer, nodes []cost.Breakdown, currentChangeBy map[string]resourceChange) {
	moduleOf := func(n cost.Breakdown) string { return n.Resource.ModulePath }
	stackOf := func(n cost.Breakdown) string { return n.Resource.StackPath }

	if !hasStacks(nodes, stackOf) && !hasModules(nodes, moduleOf) {
		renderComparisonNode(w, "", nil, nodes, currentChangeBy, 0)
		return
	}

	// allEntries is built exactly as the flat (depth 0) path always has —
	// same sort, same path/key bookkeeping — since buildComparison's own
	// key computation (flattenForComparison) is module/stack-unaware;
	// grouping below only changes how these already-correctly-keyed entries
	// are bucketed and indented for display, never their keys.
	allEntries := buildComparisonEntries(nodes, nil, 0)

	if hasStacks(nodes, stackOf) {
		renderStackGroupedComparisonTree(w, allEntries, currentChangeBy)
		return
	}

	groups := groupByModule(allEntries, comparisonEntryModulePath)
	sortModuleGroupsByCategory(groups, comparisonEntryResourceTypes)
	renderModuleGroupedComparisonEntries(w, groups, currentChangeBy, "")
}

// renderModuleGroupedComparisonEntries prints one section per module group
// (heading line, then that module's entries indented one level deeper),
// with a blank separator between modules. prefix is the indentation this
// whole block sits at — "" when called directly at the tree's root (the
// original, pre-Terragrunt behavior), or a stack's own childPrefix when
// nested one level under a stack heading (see
// renderStackGroupedComparisonTree), so the exact same section layout is
// reused at either nesting level instead of being duplicated.
func renderModuleGroupedComparisonEntries(w io.Writer, groups []moduleGroup[comparisonEntry], currentChangeBy map[string]resourceChange, prefix string) {
	for i, group := range groups {
		isLast := i == len(groups)-1
		branch := "├── "
		childPrefix := prefix + "│   "
		if isLast {
			branch = "└── "
			childPrefix = prefix + "    "
		}

		heading := moduleHeading(group.Path, comparisonEntryResourceTypes(group.Nodes))
		fmt.Fprintln(w, prefix+branch+i18n.Tr(heading))

		// Rendered at depth 1 (like a vpc/database's own children), so
		// unchanged free resources inside a module get the same noise
		// reduction (selectRelevantEntries) any other nested subtree gets —
		// modules commonly bundle many unpriced resources (subnets, route
		// tables, associations) that would otherwise clutter the section.
		displayed, omitted := selectRelevantEntries(group.Nodes, currentChangeBy, 1)
		if omitted > 0 {
			displayed = append(displayed, comparisonEntry{isEllipsis: true})
		}
		for j, entry := range displayed {
			entryIsLast := j == len(displayed)-1
			entryBranch := "├── "
			entryChildPrefix := childPrefix + "│   "
			if entryIsLast {
				entryBranch = "└── "
				entryChildPrefix = childPrefix + "    "
			}
			printComparisonEntry(w, childPrefix, entryBranch, entryChildPrefix, entry, currentChangeBy, 1)
		}

		if !isLast {
			fmt.Fprintln(w, prefix+"│")
		}
	}
}

// renderStackGroupedComparisonTree groups allEntries by Terragrunt stack
// (unit) and prints one section per stack (heading line, e.g. "stack:
// live/prod/us-east-1/mysql"), with that stack's own entries rendered one
// level deeper — either as their own module-grouped sub-sections (via
// renderModuleGroupedComparisonEntries, reused unchanged) when that stack's
// unit declares Terraform modules, or as a plain filtered block otherwise —
// mirroring renderStackGroupedSummaryTree.
func renderStackGroupedComparisonTree(w io.Writer, allEntries []comparisonEntry, currentChangeBy map[string]resourceChange) {
	groups := groupByModule(allEntries, comparisonEntryStackPath)
	sortStackGroupsByPath(groups)

	for i, group := range groups {
		isLast := i == len(groups)-1
		branch := "├── "
		childPrefix := "│   "
		if isLast {
			branch = "└── "
			childPrefix = "    "
		}

		fmt.Fprintln(w, branch+i18n.Tr(stackHeading(group.Path)))

		if hasModules(group.Nodes, comparisonEntryModulePath) {
			moduleGroups := groupByModule(group.Nodes, comparisonEntryModulePath)
			sortModuleGroupsByCategory(moduleGroups, comparisonEntryResourceTypes)
			renderModuleGroupedComparisonEntries(w, moduleGroups, currentChangeBy, childPrefix)
		} else {
			displayed, omitted := selectRelevantEntries(group.Nodes, currentChangeBy, 1)
			if omitted > 0 {
				displayed = append(displayed, comparisonEntry{isEllipsis: true})
			}
			for j, entry := range displayed {
				entryIsLast := j == len(displayed)-1
				entryBranch := "├── "
				entryChildPrefix := childPrefix + "│   "
				if entryIsLast {
					entryBranch = "└── "
					entryChildPrefix = childPrefix + "    "
				}
				printComparisonEntry(w, childPrefix, entryBranch, entryChildPrefix, entry, currentChangeBy, 1)
			}
		}

		if !isLast {
			fmt.Fprintln(w, "│")
		}
	}
}

// comparisonEntryResourceTypes flattens a module's entries (and every
// descendant) into their resource types, feeding moduleHeading's category
// guess.
func comparisonEntryResourceTypes(entries []comparisonEntry) []string {
	types := make([]string, 0, len(entries))
	for _, e := range entries {
		for _, n := range flattenBreakdowns([]cost.Breakdown{e.node}) {
			types = append(types, n.Resource.Type)
		}
	}
	return types
}

// buildComparisonEntries sorts nodes into display order and assigns each one
// its hierarchical path/key (matching flattenForComparison's own scheme, so
// currentChangeBy lookups agree regardless of how the result is grouped for
// display afterward).
func buildComparisonEntries(nodes []cost.Breakdown, path []string, depth int) []comparisonEntry {
	keyed := keyComparisonNodes(nodes, path)
	entries := make([]comparisonEntry, 0, len(keyed))
	for _, k := range keyed {
		entries = append(entries, comparisonEntry{node: k.node, path: k.path, key: k.key, isTopLevel: depth == 0})
	}
	return entries
}

// keyedComparisonNode is one sibling node with its comparison path/key.
type keyedComparisonNode struct {
	node cost.Breakdown
	path []string
	key  string
}

// keyComparisonNodes gives every sibling its flattenForComparison key and
// returns them in display order (by type, then name). The "#n" suffix that
// tells same-named siblings apart must be numbered in the nodes' ORIGINAL
// order, exactly as flattenForComparison numbers it, and only then sorted:
// numbering after sorting gave two same-named siblings of different types
// (an ALB and an Auto Scaling group both named "web") each other's keys,
// so the diff tree put the instances' cost change on the load balancer.
func keyComparisonNodes(nodes []cost.Breakdown, path []string) []keyedComparisonNode {
	keyed := make([]keyedComparisonNode, 0, len(nodes))
	nameCounts := map[string]int{}
	for _, node := range nodes {
		name := comparisonName(node.Resource)
		nameCounts[name]++
		currentPath := append(append([]string{}, path...), fmt.Sprintf("%s#%d", name, nameCounts[name]))
		keyed = append(keyed, keyedComparisonNode{node: node, path: currentPath, key: strings.ToLower(strings.Join(currentPath, "/"))})
	}
	sort.SliceStable(keyed, func(i, j int) bool {
		li := resourceOrderKey(keyed[i].node.Resource.Type)
		lj := resourceOrderKey(keyed[j].node.Resource.Type)
		if li != lj {
			return li < lj
		}
		return strings.ToLower(keyed[i].node.Resource.Name) < strings.ToLower(keyed[j].node.Resource.Name)
	})
	return keyed
}

func renderComparisonNode(w io.Writer, prefix string, path []string, nodes []cost.Breakdown, currentChangeBy map[string]resourceChange, depth int) {
	allEntries := buildComparisonEntries(nodes, path, depth)

	displayed, omitted := selectRelevantEntries(allEntries, currentChangeBy, depth)
	if omitted > 0 {
		displayed = append(displayed, comparisonEntry{isEllipsis: true})
	}

	for index, entry := range displayed {
		isLast := index == len(displayed)-1
		branch := "├── "
		childPrefix := prefix + "│   "
		if isLast {
			branch = "└── "
			childPrefix = prefix + "    "
		}

		printComparisonEntry(w, prefix, branch, childPrefix, entry, currentChangeBy, depth)

		if depth == 0 && !isLast {
			fmt.Fprintln(w, "│")
		}
	}
}

// printComparisonEntry prints one comparison entry (label, ★ marker, cost,
// Δ) and recurses into its children at depth+1. Factored out of
// renderComparisonNode so renderComparisonTree's module-grouped top-level
// path can print entries the same way without duplicating the
// formatting/recursion logic.
func printComparisonEntry(w io.Writer, prefix, branch, childPrefix string, entry comparisonEntry, currentChangeBy map[string]resourceChange, depth int) {
	if entry.isEllipsis {
		fmt.Fprintln(w, prefix+branch+"...")
		return
	}

	label := i18n.Tr(resourceLabel(entry.node.Resource))
	change, changed := currentChangeBy[entry.key]
	if changed {
		label = fmt.Sprintf("%s ★", label)
	}

	rightParts := make([]string, 0, 2)
	branchMonthly := aggregateMonthly(entry.node)
	if branchMonthly > 0 {
		rightParts = append(rightParts, perMonth(formatMonthlyUSD(branchMonthly)))
	} else if len(entry.node.Children) == 0 {
		rightParts = append(rightParts, i18n.T("(free)"))
	}
	if changed && math.Abs(change.DeltaMonthly) > 0.00001 {
		rightParts = append(rightParts, fmt.Sprintf("Δ (%s)", formatDeltaUSD(change.DeltaMonthly)))
	}

	line := prefix + branch + label
	if len(rightParts) > 0 {
		line = alignColumns(line, strings.Join(rightParts, "   "), comparisonTreeValueColumn)
	}
	fmt.Fprintln(w, line)

	if len(entry.node.Children) > 0 {
		fmt.Fprintln(w, childPrefix+"│")
		renderComparisonNode(w, childPrefix, entry.path, entry.node.Children, currentChangeBy, depth+1)
	}
}

func selectRelevantEntries(entries []comparisonEntry, currentChangeBy map[string]resourceChange, depth int) ([]comparisonEntry, int) {
	if depth == 0 {
		return entries, 0
	}

	selected := make([]comparisonEntry, 0, len(entries))
	selectedIdx := make(map[int]bool)

	for i, entry := range entries {
		if _, changed := currentChangeBy[entry.key]; changed || entry.node.Monthly > 0 {
			selected = append(selected, entry)
			selectedIdx[i] = true
		}
	}

	if len(selected) == 0 && len(entries) > 0 {
		selected = append(selected, entries[0])
		selectedIdx[0] = true
	}

	for i, entry := range entries {
		if selectedIdx[i] {
			continue
		}
		if entry.node.Monthly == 0 {
			selected = append(selected, entry)
			selectedIdx[i] = true
			break
		}
	}

	omitted := 0
	for i := range entries {
		if !selectedIdx[i] {
			omitted++
		}
	}

	return selected, omitted
}

func printTopCostDriversComparison(w io.Writer, breakdown cost.Breakdown) {
	total := breakdown.Monthly
	if total <= 0 {
		fmt.Fprintln(w, i18n.T("No cost drivers found."))
		return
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
		fmt.Fprintln(w, i18n.T("No cost drivers found."))
		return
	}

	sort.Slice(drivers, func(i, j int) bool {
		return drivers[i].Monthly > drivers[j].Monthly
	})

	for i, d := range drivers {
		pct := (d.Monthly / total) * 100
		fmt.Fprintf(w, "%d. %s %5.1f%%   (%s)\n", i+1, padRightDisplay(i18n.Tr(driverLabel(d.Resource)), 25), pct, formatMonthlyUSD(d.Monthly))
	}
}

func formatDeltaUSD(value float64) string {
	sign := ""
	if value > 0 {
		sign = "+"
	} else if value < 0 {
		sign = "-"
	}
	return fmt.Sprintf("%s$%.2f", sign, math.Abs(value))
}

func formatDeltaPercent(base, delta float64) string {
	if base == 0 {
		if delta == 0 {
			return "0.0%"
		}
		if delta > 0 {
			return "+100.0%"
		}
		return "-100.0%"
	}

	pct := (delta / base) * 100
	sign := ""
	if pct > 0 {
		sign = "+"
	} else if pct < 0 {
		sign = "-"
	}
	return fmt.Sprintf("%s%.1f%%", sign, math.Abs(pct))
}
