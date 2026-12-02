package tree

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/history"
)

// RenderHistoryList prints the "COST HISTORY" console section for a
// history.List() result — one row per saved snapshot, most recent first
// (List already returns them in that order).
func RenderHistoryList(w io.Writer, snapshots []history.Snapshot) {
	printSectionHeader(w, fmt.Sprintf("COST HISTORY (%d %s)", len(snapshots), pluralWord(len(snapshots), "snapshot", "snapshots")))

	if len(snapshots) == 0 {
		fmt.Fprintln(w, "No snapshots saved yet. Save one with: cloudcosttree history save <name> -f <config>")
		fmt.Fprintln(w, strings.Repeat("─", sectionWidth))
		return
	}

	rows := make([]comparisonSummaryRow, 0, len(snapshots))
	for _, s := range snapshots {
		left := fmt.Sprintf("%-20s %s", s.Name, s.SavedAt.Format("2006-01-02 15:04"))
		right := fmt.Sprintf("%s/month (%d resources, score %d/%s)", formatMonthlyUSD(s.TotalMonthly), s.ResourceCount, s.ScoreNumeric, s.ScoreGrade)
		rows = append(rows, comparisonSummaryRow{left: left, right: right})
	}
	printComparisonSummaryRows(w, rows)
	fmt.Fprintln(w, strings.Repeat("─", sectionWidth))
}

// RenderHistoryCompare prints the "COST HISTORY COMPARISON" console section
// for a history.Compare(a, b) result — a is the "before" snapshot, b the
// "after" one.
func RenderHistoryCompare(w io.Writer, a, b history.Snapshot, result history.CompareResult) {
	printSectionHeader(w, fmt.Sprintf("COST HISTORY COMPARISON: %s -> %s", a.Name, b.Name))

	fmt.Fprintf(w, "Before (%s):   %s/month\n", a.SavedAt.Format("2006-01-02"), formatMonthlyUSD(result.TotalBefore))
	fmt.Fprintf(w, "After (%s):    %s/month\n", b.SavedAt.Format("2006-01-02"), formatMonthlyUSD(result.TotalAfter))
	fmt.Fprintf(w, "Delta:              %s/month (%s)\n", formatDeltaUSD(result.TotalDelta), formatDeltaPercent(result.TotalBefore, result.TotalDelta))
	fmt.Fprintf(w, "Cost Score:         %d/%s -> %d/%s (%s)\n", result.ScoreBefore, result.GradeBefore, result.ScoreAfter, result.GradeAfter, formatScoreDelta(result.ScoreDelta))
	if result.CatalogChanged {
		fmt.Fprintln(w, "Note: the AWS price catalog was also refreshed between these snapshots — some \"Changed\" deltas below may be a rate change, not a config change (see each entry's cause).")
	}
	fmt.Fprintln(w)

	if len(result.ByType) > 0 {
		fmt.Fprintln(w, "By type:")
		byType := append([]history.TypeDelta(nil), result.ByType...)
		sort.SliceStable(byType, func(i, j int) bool {
			return byType[i].Delta > byType[j].Delta || (byType[i].Delta == byType[j].Delta && byType[i].Type < byType[j].Type)
		})
		rows := make([]comparisonSummaryRow, 0, len(byType))
		for _, t := range byType {
			if t.Delta == 0 {
				continue
			}
			rows = append(rows, comparisonSummaryRow{left: "  " + t.Type, right: fmt.Sprintf("%s/month", formatDeltaUSD(t.Delta))})
		}
		if len(rows) == 0 {
			fmt.Fprintln(w, "  (no change)")
		} else {
			printComparisonSummaryRows(w, rows)
		}
		fmt.Fprintln(w)
	}

	printResourceDeltaGroup(w, "Added", result.Added, "+")
	printResourceDeltaGroup(w, "Removed", result.Removed, "-")
	printResourceDeltaGroup(w, "Changed", result.Changed, "~")

	fmt.Fprintln(w, strings.Repeat("─", sectionWidth))
}

// RenderHistoryCompareByTag prints the "COST ALLOCATION BY TAG" console
// section for a history.CompareByTag(a, b, tagKey) result — an additive
// section alongside RenderHistoryCompare's own output, answering a
// different question ("why did group X's total change") than the resource-
// cause attribution above (see history.CompareByTag's doc comment: a
// resource's own cost is tag-independent, so retagging never explains its
// own delta).
func RenderHistoryCompareByTag(w io.Writer, a, b history.Snapshot, result history.TagGroupCompareResult) {
	printSectionHeader(w, fmt.Sprintf("COST ALLOCATION BY TAG: %s", result.TagKey))

	if len(result.Groups) > 0 {
		rows := make([]comparisonSummaryRow, 0, len(result.Groups))
		for _, g := range result.Groups {
			rows = append(rows, comparisonSummaryRow{
				left:  "  " + g.Group,
				right: fmt.Sprintf("%s/month -> %s/month (%s)", formatMonthlyUSD(g.Before), formatMonthlyUSD(g.After), formatDeltaUSD(g.Delta)),
			})
		}
		printComparisonSummaryRows(w, rows)
		fmt.Fprintln(w)
	}

	if len(result.Moved) > 0 {
		fmt.Fprintf(w, "Moved (%d):\n", len(result.Moved))
		rows := make([]comparisonSummaryRow, 0, len(result.Moved))
		for _, m := range result.Moved {
			rows = append(rows, comparisonSummaryRow{
				left:  fmt.Sprintf("  ~ %s [%s] moved %s -> %s", m.Path, m.Type, m.FromGroup, m.ToGroup),
				right: fmt.Sprintf("%s/month -> %s/month", formatMonthlyUSD(m.BeforeMonthly), formatMonthlyUSD(m.AfterMonthly)),
			})
		}
		printComparisonSummaryRows(w, rows)
		fmt.Fprintln(w)
	}

	printTagGroupDeltaGroup(w, "Added", result.Added, "+")
	printTagGroupDeltaGroup(w, "Removed", result.Removed, "-")
	printTagGroupDeltaGroup(w, "Changed", result.Changed, "~")

	fmt.Fprintln(w, strings.Repeat("─", sectionWidth))
}

func printTagGroupDeltaGroup(w io.Writer, title string, deltas []history.TagGroupResourceDelta, kind string) {
	if len(deltas) == 0 {
		return
	}
	fmt.Fprintf(w, "%s (%d):\n", title, len(deltas))
	rows := make([]comparisonSummaryRow, 0, len(deltas))
	for _, d := range deltas {
		rows = append(rows, comparisonSummaryRow{
			left:  fmt.Sprintf("  %s [%s] %s [%s]%s", kind, d.Group, d.Path, d.Type, causeSuffix(d.Cause)),
			right: fmt.Sprintf("%s/month", formatDeltaUSD(d.Delta)),
		})
	}
	printComparisonSummaryRows(w, rows)
	fmt.Fprintln(w)
}

func printResourceDeltaGroup(w io.Writer, title string, deltas []history.ResourceDelta, kind string) {
	if len(deltas) == 0 {
		return
	}
	fmt.Fprintf(w, "%s (%d):\n", title, len(deltas))
	rows := make([]comparisonSummaryRow, 0, len(deltas))
	for _, d := range deltas {
		rows = append(rows, comparisonSummaryRow{
			left:  fmt.Sprintf("  %s %s [%s]%s", kind, d.Path, d.Type, causeSuffix(d.Cause)),
			right: fmt.Sprintf("%s/month", formatDeltaUSD(d.Delta)),
		})
	}
	printComparisonSummaryRows(w, rows)
	fmt.Fprintln(w)
}

// causeSuffix renders a Changed entry's attributed Cause inline — "unknown"
// is deliberately not shown at all (it's the honest default, not a finding
// worth calling out), and Added/Removed entries never set Cause in the
// first place, so this is a no-op for them.
func causeSuffix(cause string) string {
	switch cause {
	case "config":
		return " (config change)"
	case "price":
		return " (price change)"
	case "usage":
		return " (usage change)"
	default:
		return ""
	}
}

// RenderHistorySaved prints the confirmation line for `history save`. The
// trailing "track this over time" line exists because a save on its own is
// a dead end otherwise — path tells you where the file landed, but nothing
// here previously said what to actually do with it next (see the VS Code
// extension's identical "Save Snapshot" button, which had the same gap in
// its own success toast).
func RenderHistorySaved(w io.Writer, snap history.Snapshot, path string) {
	fmt.Fprintf(w, "✓ Saved snapshot %q to %s\n", snap.Name, path)
	fmt.Fprintf(w, "  %s/month, %d %s, %s potential savings, %d policy %s, Cost Score %d/%s\n",
		formatMonthlyUSD(snap.TotalMonthly), snap.ResourceCount, pluralWord(snap.ResourceCount, "resource", "resources"),
		formatMonthlyUSD(snap.PotentialSavings), snap.PolicyViolations, pluralWord(snap.PolicyViolations, "violation", "violations"),
		snap.ScoreNumeric, snap.ScoreGrade)
	fmt.Fprintf(w, "  Track this over time: \"cloudcosttree history list\" to see every snapshot, \"cloudcosttree history compare %s <other-name>\" to diff against one.\n", snap.Name)
}

// formatScoreDelta renders a Cost Score point change with an explicit sign
// — unlike formatDeltaUSD's cost deltas, a positive score delta is the good
// direction (healthier stack), so this deliberately doesn't reuse that
// helper's "value" framing to avoid implying cost-style coloring/meaning.
func formatScoreDelta(delta int) string {
	if delta > 0 {
		return fmt.Sprintf("+%d", delta)
	}
	if delta < 0 {
		return fmt.Sprintf("%d", delta)
	}
	return "0"
}

func pluralWord(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}
