package tree

import (
	"fmt"
	"io"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
)

// RenderFinOpsRecommendations prints the FinOps recommendations section for
// a finops.Selection (see finops.SelectForDisplay for how it was built):
// either the cost-first recommendation list, or — when there's no real
// economic savings — a condensed "nothing major, here's a governance nudge"
// fallback. Prints nothing and returns false when there's truly nothing to
// report (no savings and no governance nudge either); when it returns true,
// the following Render*Legend call should be given precededByBar=false (this
// section's own closing bar already separates it from Legend) — pass
// `!printed` as that argument.
func RenderFinOpsRecommendations(w io.Writer, sel finops.Selection) bool {
	if sel.Fallback {
		return renderFinOpsFallback(w, sel.GovernanceNudge)
	}
	return renderFinOpsEntries(w, sel)
}

func renderFinOpsEntries(w io.Writer, sel finops.Selection) bool {
	return renderFinOpsEntriesTitled(w, sel, "FINOPS RECOMMENDATIONS")
}

func renderFinOpsEntriesTitled(w io.Writer, sel finops.Selection, title string) bool {
	entries := sel.Entries
	if len(entries) == 0 {
		return false
	}

	line := strings.Repeat("─", sectionWidth)
	fmt.Fprintln(w, line)
	fmt.Fprintf(w, "%s (Potential savings: ~%s/month)\n", title, formatMonthlyUSD(sel.Total))
	if pct := sel.AddressableSharePercent(); pct >= 0.5 {
		fmt.Fprintf(w, "~%.0f%% of the ~%s/month estimate is addressable by the recommendations below.\n", pct, formatMonthlyUSD(sel.MonthlyTotal))
	}
	if sel.Combined {
		fmt.Fprintln(w, "Recommendations on the same resource overlap, so they're combined in this total, not added up.")
	}
	fmt.Fprintln(w, line)
	for _, r := range entries {
		printWrappedBullet(w, "• ", "  ", r.Resource)
		printWrappedBullet(w, "  → ", "    ", r.Message)
		if r.EstimatedSavings > 0 {
			printWrappedBullet(w, "  ", "  ", fmt.Sprintf("Estimated savings: %s/month", formatMonthlyUSD(r.EstimatedSavings)))
		}
	}
	fmt.Fprintln(w, line)
	return true
}

// RenderFinOpsForChange is RenderFinOpsRecommendations for a diff: sel is
// the whole current infrastructure's selection, scope what the change adds
// or modifies. It lists the recommendations on what the change touches and
// sums up the rest of the infrastructure in one line that says how to see
// them (analyze currentPath), so the report answers "what does this change
// do" without re-listing every finding the infrastructure already had.
// Prints nothing, like RenderFinOpsRecommendations, when the whole
// infrastructure has nothing to report.
func RenderFinOpsForChange(w io.Writer, sel finops.Selection, scope ChangeScope, currentPath string) bool {
	if len(sel.Entries) == 0 && len(sel.GovernanceNudge) == 0 {
		return false
	}
	change, rest := finops.SplitSelection(sel, scope.Contains)

	line := strings.Repeat("─", sectionWidth)
	if !change.Fallback {
		renderFinOpsEntriesTitled(w, change, "FINOPS — IN THIS CHANGE")
	} else {
		fmt.Fprintln(w, line)
		fmt.Fprintln(w, "FINOPS — IN THIS CHANGE")
		fmt.Fprintln(w, line)
		if len(change.GovernanceNudge) == 0 {
			printWrappedBullet(w, "• ", "  ", noneFoundMessage(scope))
		} else {
			printWrappedBullet(w, "• ", "  ", finopsChangeNoSavings)
			fmt.Fprintln(w, "• Recommended governance improvements:")
			for _, nudge := range change.GovernanceNudge {
				printWrappedBullet(w, "  → ", "    ", nudge)
			}
		}
		fmt.Fprintln(w, line)
	}

	if n := rest.CostCount(); n > 0 {
		printWrappedBullet(w, "", "", fmt.Sprintf("Rest of the infrastructure: %s (~%s/month). Details: cloudcosttree analyze %s",
			pluralCount(n, "more recommendation"), formatMonthlyUSD(rest.Total), currentPath))
		fmt.Fprintln(w, line)
	} else if n := len(rest.GovernanceNudge); n > 0 {
		printWrappedBullet(w, "", "", fmt.Sprintf("Rest of the infrastructure: no cost savings found, %s. Details: cloudcosttree analyze %s",
			pluralCount(n, "governance improvement"), currentPath))
		fmt.Fprintln(w, line)
	}
	return true
}

// renderFinOpsFallback prints the "no significant savings found" report: a
// one-line notice plus one condensed bullet per distinct governance finding,
// instead of a per-resource list — this is the branch that exists
// specifically so a config with no real savings doesn't get padded out with
// a dozen low-value naming/tagging bullets.
func renderFinOpsFallback(w io.Writer, governanceNudge []string) bool {
	if len(governanceNudge) == 0 {
		return false
	}

	line := strings.Repeat("─", sectionWidth)
	fmt.Fprintln(w, line)
	fmt.Fprintln(w, "FINOPS RECOMMENDATIONS (Potential savings: ~$0/month)")
	fmt.Fprintln(w, line)
	printWrappedBullet(w, "• ", "  ", "No significant cost-saving opportunities were detected in this infrastructure.")
	fmt.Fprintln(w, "• Recommended governance improvements:")
	for _, nudge := range governanceNudge {
		printWrappedBullet(w, "  → ", "    ", nudge)
	}
	fmt.Fprintln(w, line)
	return true
}

// printWrappedBullet word-wraps text to fit inside sectionWidth (the same
// width as the box's "─" border), so a long resource label or message never
// spills past the line above/below it. The first line gets prefix (e.g.
// "  → "); wrapped continuation lines get continuation, which should be the
// same visual width as prefix so the wrapped text stays aligned under the
// first line's content instead of the box's left edge.
func printWrappedBullet(w io.Writer, prefix, continuation, text string) {
	width := sectionWidth - displayWidth(continuation)
	if width < 20 {
		width = 20
	}

	lines := wrapWords(text, width)
	if len(lines) == 0 {
		return
	}

	fmt.Fprintln(w, prefix+lines[0])
	for _, line := range lines[1:] {
		fmt.Fprintln(w, continuation+line)
	}
}

// wrapWords greedily packs whitespace-separated words into lines no wider
// than width (measured the same way the rest of the tree renderer measures
// display width, so multi-byte characters like "×" or accented vowels count
// as one column each).
func wrapWords(text string, width int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}

	lines := make([]string, 0, 2)
	current := words[0]
	for _, word := range words[1:] {
		if displayWidth(current)+1+displayWidth(word) > width {
			lines = append(lines, current)
			current = word
			continue
		}
		current += " " + word
	}
	return append(lines, current)
}
