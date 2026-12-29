package tree

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/history"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// RenderHistoryList prints the "COST HISTORY" console section for a
// history.List() result — one row per saved snapshot, most recent first
// (List already returns them in that order).
func RenderHistoryList(w io.Writer, snapshots []history.Snapshot) {
	printSectionHeader(w, i18n.T("COST HISTORY (%s)", snapshotCount(len(snapshots))))

	if len(snapshots) == 0 {
		fmt.Fprintln(w, i18n.T("No snapshots saved yet. Save one with: cloudcosttree history save <name> -f <config>"))
		fmt.Fprintln(w, strings.Repeat("─", sectionWidth))
		return
	}

	nameWidth := 20
	for _, s := range snapshots {
		nameWidth = max(nameWidth, displayWidth(s.Name))
	}
	rows := make([]labeledValue, 0, len(snapshots))
	for _, s := range snapshots {
		rows = append(rows, labeledValue{
			padRightDisplay(s.Name, nameWidth) + " " + s.SavedAt.Format("2006-01-02 15:04") + " ",
			i18n.T("%s/month (%d resources, score %d/%s)", formatMonthlyUSD(s.TotalMonthly), s.ResourceCount, s.ScoreNumeric, s.ScoreGrade),
		})
	}
	printValuesAt(w, 0, rows)
	fmt.Fprintln(w, strings.Repeat("─", sectionWidth))
}

// RenderHistoryCompare prints the "COST HISTORY COMPARISON" console section
// for a history.Compare(a, b) result — a is the "before" snapshot, b the
// "after" one.
func RenderHistoryCompare(w io.Writer, a, b history.Snapshot, result history.CompareResult) {
	printSectionHeader(w, i18n.T("COST HISTORY COMPARISON: %s -> %s", a.Name, b.Name))

	printValuesAt(w, 23, []labeledValue{
		{i18n.T("Before (%s):", a.SavedAt.Format("2006-01-02")), perMonth(formatMonthlyUSD(result.TotalBefore))},
		{i18n.T("After (%s):", b.SavedAt.Format("2006-01-02")), perMonth(formatMonthlyUSD(result.TotalAfter))},
		{i18n.T("Delta:"), perMonth(formatDeltaUSD(result.TotalDelta)) + " (" + formatDeltaPercent(result.TotalBefore, result.TotalDelta) + ")"},
		{i18n.T("Cost Score:"), fmt.Sprintf("%d/%s -> %d/%s (%s)", result.ScoreBefore, result.GradeBefore, result.ScoreAfter, result.GradeAfter, formatScoreDelta(result.ScoreDelta))},
	})
	if result.CatalogChanged {
		fmt.Fprintln(w, i18n.T("Note: the AWS price catalog was also refreshed between these snapshots — some \"Changed\" deltas below may be a rate change, not a config change (see each entry's cause)."))
	}
	fmt.Fprintln(w)

	if len(result.ByType) > 0 {
		fmt.Fprintln(w, i18n.T("By type:"))
		byType := append([]history.TypeDelta(nil), result.ByType...)
		sort.SliceStable(byType, func(i, j int) bool {
			return byType[i].Delta > byType[j].Delta || (byType[i].Delta == byType[j].Delta && byType[i].Type < byType[j].Type)
		})
		rows := make([]comparisonSummaryRow, 0, len(byType))
		for _, t := range byType {
			if t.Delta == 0 {
				continue
			}
			rows = append(rows, comparisonSummaryRow{left: "  " + t.Type, right: perMonth(formatDeltaUSD(t.Delta))})
		}
		if len(rows) == 0 {
			fmt.Fprintln(w, i18n.T("  (no change)"))
		} else {
			printComparisonSummaryRows(w, rows)
		}
		fmt.Fprintln(w)
	}

	printResourceDeltaGroup(w, i18n.T("Added"), result.Added, "+")
	printResourceDeltaGroup(w, i18n.T("Removed"), result.Removed, "-")
	printResourceDeltaGroup(w, i18n.T("Changed"), result.Changed, "~")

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
	printSectionHeader(w, i18n.T("COST ALLOCATION BY TAG: %s", result.TagKey))

	if len(result.Groups) > 0 {
		rows := make([]comparisonSummaryRow, 0, len(result.Groups))
		for _, g := range result.Groups {
			rows = append(rows, comparisonSummaryRow{
				left:  "  " + g.Group,
				right: fmt.Sprintf("%s -> %s (%s)", perMonth(formatMonthlyUSD(g.Before)), perMonth(formatMonthlyUSD(g.After)), formatDeltaUSD(g.Delta)),
			})
		}
		printComparisonSummaryRows(w, rows)
		fmt.Fprintln(w)
	}

	if len(result.Moved) > 0 {
		fmt.Fprintln(w, i18n.T("Moved (%d):", len(result.Moved)))
		rows := make([]comparisonSummaryRow, 0, len(result.Moved))
		for _, m := range result.Moved {
			rows = append(rows, comparisonSummaryRow{
				left:  i18n.T("  ~ %s [%s] moved %s -> %s", m.Path, m.Type, m.FromGroup, m.ToGroup),
				right: perMonth(formatMonthlyUSD(m.BeforeMonthly)) + " -> " + perMonth(formatMonthlyUSD(m.AfterMonthly)),
			})
		}
		printComparisonSummaryRows(w, rows)
		fmt.Fprintln(w)
	}

	printTagGroupDeltaGroup(w, i18n.T("Added"), result.Added, "+")
	printTagGroupDeltaGroup(w, i18n.T("Removed"), result.Removed, "-")
	printTagGroupDeltaGroup(w, i18n.T("Changed"), result.Changed, "~")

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
			right: perMonth(formatDeltaUSD(d.Delta)),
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
			right: perMonth(formatDeltaUSD(d.Delta)),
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
		return " " + i18n.T("(config change)")
	case "price":
		return " " + i18n.T("(price change)")
	case "usage":
		return " " + i18n.T("(usage change)")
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
	fmt.Fprintln(w, i18n.T("✓ Saved snapshot %q to %s", snap.Name, path))
	resources, violations := i18n.T("%d resources", snap.ResourceCount), i18n.T("%d policy violations", snap.PolicyViolations)
	if snap.ResourceCount == 1 {
		resources = i18n.T("%d resource", 1)
	}
	if snap.PolicyViolations == 1 {
		violations = i18n.T("%d policy violation", 1)
	}
	fmt.Fprintf(w, "  %s, %s, %s, %s, %s\n", perMonth(formatMonthlyUSD(snap.TotalMonthly)), resources,
		i18n.T("%s potential savings", formatMonthlyUSD(snap.PotentialSavings)), violations, i18n.T("Cost Score %d/%s", snap.ScoreNumeric, snap.ScoreGrade))
	fmt.Fprintln(w, i18n.T("  Track this over time: \"cloudcosttree history list\" to see every snapshot, \"cloudcosttree history compare %s <other-name>\" to diff against one.", snap.Name))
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

func snapshotCount(n int) string {
	if n == 1 {
		return i18n.N("%d snapshot", n)
	}
	return i18n.N("%d snapshots", n)
}
