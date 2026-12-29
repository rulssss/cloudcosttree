package tree

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
)

// RenderCIText writes the "ci ... -format text" report: a few plain lines,
// no color, no Markdown. It is made for a tool that shows a step's output
// as preformatted text next to the plan, the way Atlantis puts a custom
// step's output inside the ```diff block of its PR comment (where a
// Markdown table shows raw). Lines that describe a change start with the
// same markers that block colors: "+" added, "-" removed, "!" modified.
//
// doc must come from BuildTreeDocument or BuildComparisonDocument.
func RenderCIText(doc export.Document, w io.Writer) error {
	bw := bufio.NewWriter(w)
	switch j := doc.JSON.(type) {
	case comparisonJSON:
		writeComparisonText(bw, j)
	case treeJSON:
		writeTreeText(bw, j)
	default:
		return i18n.Errorf("text format: unsupported report")
	}
	return bw.Flush()
}

// textTopResources is how many of the costliest resources a single-file
// text report lists.
const textTopResources = 5

func writeTreeText(bw *bufio.Writer, j treeJSON) {
	fmt.Fprintln(bw, i18n.Plural(j.TotalResources, "CloudCostTree: %s (%d resource, %d billable)", "CloudCostTree: %s (%d resources, %d billable)", textMonthly(j.MonthlyUSD), j.TotalResources, j.BillableResources))

	top := j.CostDistribution
	if len(top) > textTopResources {
		top = top[:textTopResources]
	}
	width := 0
	for _, e := range top {
		width = max(width, textwidth.Of(i18n.Tr(e.Resource)))
	}
	for _, e := range top {
		fmt.Fprintf(bw, "  %s  %s (%.0f%%)\n", textwidth.PadRight(i18n.Tr(e.Resource), width), textMonthly(e.MonthlyUSD), e.PctOfTotal)
	}
	if more := len(j.CostDistribution) - len(top); more > 0 {
		fmt.Fprintln(bw, "  "+i18n.T("… and %d more", more))
	}

	writeUnpricedText(bw, unpricedCostNodes(j.Resources))
	writeViolationsText(bw, j.PolicyViolations)
	writeBasisText(bw)
}

func writeComparisonText(bw *bufio.Writer, j comparisonJSON) {
	fmt.Fprintf(bw, "CloudCostTree: %s -> %s (%s)\n", textMonthly(j.BaselineMonthlyUSD), textMonthly(j.CurrentMonthlyUSD), textDelta(j.DeltaMonthlyUSD, j.BaselineMonthlyUSD, j.DeltaPct))

	type line struct {
		marker, label string
		delta         float64
	}
	var lines []line
	for _, c := range j.Added {
		lines = append(lines, line{"+", i18n.Tr(c.Resource), c.DeltaMonthlyUSD})
	}
	for _, c := range j.Modified {
		lines = append(lines, line{"!", i18n.Tr(c.Resource), c.DeltaMonthlyUSD})
	}
	for _, c := range j.Removed {
		lines = append(lines, line{"-", i18n.Tr(c.Resource), c.DeltaMonthlyUSD})
	}
	width := 0
	for _, l := range lines {
		width = max(width, textwidth.Of(l.label))
	}
	for _, l := range lines {
		fmt.Fprintf(bw, "%s %s  %s\n", l.marker, textwidth.PadRight(l.label, width), textSignedMonthly(l.delta))
	}
	if len(lines) == 0 {
		fmt.Fprintln(bw, "  "+i18n.T("No resource changes the cost."))
	}

	writeUnpricedText(bw, unpricedDiffNodes(j.CurrentTree))
	writeViolationsText(bw, j.PolicyViolations)
	writeBasisText(bw)
}

func writeUnpricedText(bw *bufio.Writer, names []string) {
	if len(names) == 0 {
		return
	}
	fmt.Fprintln(bw, i18n.Plural(len(names), "Not priced (no rate in the catalog, counted as $0): %d resource: %s", "Not priced (no rate in the catalog, counted as $0): %d resources: %s", len(names), strings.Join(names, ", ")))
}

func writeViolationsText(bw *bufio.Writer, violations []policyViolationJSON) {
	for _, v := range violations {
		verdict := i18n.T("WARNING")
		switch strings.ToLower(v.Action) {
		case "error", "deny":
			verdict = i18n.T("BLOCKED")
		}
		fmt.Fprintf(bw, "%s (%s): %s\n", verdict, v.Policy, i18n.Tr(v.Detail))
	}
}

func writeBasisText(bw *bufio.Writer) {
	fmt.Fprintln(bw, i18n.T("Prices: AWS on-demand list price, before discounts, credits and tax."))
}

func unpricedCostNodes(nodes []resourceCostNode) []string {
	var out []string
	for _, n := range nodes {
		if n.NotAvailable {
			out = append(out, n.Name)
		}
		out = append(out, unpricedCostNodes(n.Children)...)
	}
	return out
}

func unpricedDiffNodes(nodes []resourceDiffNode) []string {
	var out []string
	for _, n := range nodes {
		if n.NotAvailable {
			out = append(out, n.Name)
		}
		out = append(out, unpricedDiffNodes(n.Children)...)
	}
	return out
}

func textMonthly(v float64) string { return i18n.T("%s/month", formatMonthlyUSD(v)) }

func textSignedMonthly(v float64) string { return i18n.T("%s/month", formatDeltaUSD(v)) }

// textDelta is the headline change; no percentage when there was nothing
// before (any increase from $0 is not a percentage of anything).
func textDelta(delta, baseline, pct float64) string {
	if baseline <= 0 {
		return textSignedMonthly(delta)
	}
	return fmt.Sprintf("%s, %+.1f%%", textSignedMonthly(delta), pct)
}
