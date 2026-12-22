package tree

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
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
		return fmt.Errorf("text format: unsupported report")
	}
	return bw.Flush()
}

// textTopResources is how many of the costliest resources a single-file
// text report lists.
const textTopResources = 5

func writeTreeText(bw *bufio.Writer, j treeJSON) {
	fmt.Fprintf(bw, "CloudCostTree: %s (%d resources, %d billable)\n", textMonthly(j.MonthlyUSD), j.TotalResources, j.BillableResources)

	top := j.CostDistribution
	if len(top) > textTopResources {
		top = top[:textTopResources]
	}
	width := 0
	for _, e := range top {
		width = max(width, textWidth(e.Resource))
	}
	for _, e := range top {
		fmt.Fprintf(bw, "  %s  %s (%.0f%%)\n", textPad(e.Resource, width), textMonthly(e.MonthlyUSD), e.PctOfTotal)
	}
	if more := len(j.CostDistribution) - len(top); more > 0 {
		fmt.Fprintf(bw, "  … and %d more\n", more)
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
		lines = append(lines, line{"+", c.Resource, c.DeltaMonthlyUSD})
	}
	for _, c := range j.Modified {
		lines = append(lines, line{"!", c.Resource, c.DeltaMonthlyUSD})
	}
	for _, c := range j.Removed {
		lines = append(lines, line{"-", c.Resource, c.DeltaMonthlyUSD})
	}
	width := 0
	for _, l := range lines {
		width = max(width, textWidth(l.label))
	}
	for _, l := range lines {
		fmt.Fprintf(bw, "%s %s  %s\n", l.marker, textPad(l.label, width), textSignedMonthly(l.delta))
	}
	if len(lines) == 0 {
		fmt.Fprintln(bw, "  No resource changes the cost.")
	}

	writeUnpricedText(bw, unpricedDiffNodes(j.CurrentTree))
	writeViolationsText(bw, j.PolicyViolations)
	writeBasisText(bw)
}

func writeUnpricedText(bw *bufio.Writer, names []string) {
	if len(names) == 0 {
		return
	}
	noun := "resources"
	if len(names) == 1 {
		noun = "resource"
	}
	fmt.Fprintf(bw, "Not priced (no rate in the catalog, counted as $0): %d %s: %s\n", len(names), noun, strings.Join(names, ", "))
}

func writeViolationsText(bw *bufio.Writer, violations []policyViolationJSON) {
	for _, v := range violations {
		verdict := "WARNING"
		switch strings.ToLower(v.Action) {
		case "error", "deny":
			verdict = "BLOCKED"
		}
		fmt.Fprintf(bw, "%s (%s): %s\n", verdict, v.Policy, v.Detail)
	}
}

func writeBasisText(bw *bufio.Writer) {
	fmt.Fprintln(bw, "Prices: AWS on-demand list price, before discounts, credits and tax.")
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

func textMonthly(v float64) string { return fmt.Sprintf("$%.2f/month", v) }

func textSignedMonthly(v float64) string {
	switch {
	case v > 0:
		return fmt.Sprintf("+$%.2f/month", v)
	case v < 0:
		return fmt.Sprintf("-$%.2f/month", math.Abs(v))
	default:
		return "$0.00/month"
	}
}

// textDelta is the headline change; no percentage when there was nothing
// before (any increase from $0 is not a percentage of anything).
func textDelta(delta, baseline, pct float64) string {
	if baseline <= 0 {
		return textSignedMonthly(delta)
	}
	return fmt.Sprintf("%s, %+.1f%%", textSignedMonthly(delta), pct)
}

// textWidth is a label's width in runes (labels hold "→").
func textWidth(s string) int { return len([]rune(s)) }

func textPad(s string, width int) string {
	if n := width - textWidth(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}
