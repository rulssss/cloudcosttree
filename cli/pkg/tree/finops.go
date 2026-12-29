package tree

import (
	"fmt"
	"io"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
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
	return renderFinOpsEntriesTitled(w, sel, i18n.T("FINOPS RECOMMENDATIONS"))
}

func renderFinOpsEntriesTitled(w io.Writer, sel finops.Selection, title string) bool {
	entries := sel.Entries
	if len(entries) == 0 {
		return false
	}

	line := strings.Repeat("─", sectionWidth)
	fmt.Fprintln(w, line)
	fmt.Fprintln(w, i18n.T("%s (Potential savings: ~%s/month)", title, formatMonthlyUSD(sel.Total)))
	if pct := sel.AddressableSharePercent(); pct >= 0.5 {
		fmt.Fprintln(w, i18n.T("~%.0f%% of the ~%s/month estimate is addressable by the recommendations below.", pct, formatMonthlyUSD(sel.MonthlyTotal)))
	}
	if sel.Combined {
		fmt.Fprintln(w, i18n.T("Recommendations on the same resource overlap, so they're combined in this total, not added up."))
	}
	fmt.Fprintln(w, line)
	for _, r := range entries {
		printWrappedBullet(w, "• ", "  ", i18n.Tr(r.Resource))
		printWrappedBullet(w, "  → ", "    ", i18n.Tr(r.Message))
		if r.EstimatedSavings > 0 {
			printWrappedBullet(w, "  ", "  ", i18n.T("Estimated savings: %s/month%s", formatMonthlyUSD(r.EstimatedSavings), resourceCountNote(i18n.Here, r.ResourceCount())))
		}
	}
	fmt.Fprintln(w, line)
	return true
}

// resourceCountNote says a savings figure is the sum of n resources whose
// findings read the same, "" for one.
func resourceCountNote(p i18n.Printer, n int) string {
	if n < 2 {
		return ""
	}
	return p.Say(" (%d resources)", n)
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
		renderFinOpsEntriesTitled(w, change, i18n.T("FINOPS — IN THIS CHANGE"))
	} else {
		fmt.Fprintln(w, line)
		fmt.Fprintln(w, i18n.T("FINOPS — IN THIS CHANGE"))
		fmt.Fprintln(w, line)
		if len(change.GovernanceNudge) == 0 {
			printWrappedBullet(w, "• ", "  ", i18n.Tr(noneFoundMessage(scope)))
		} else {
			printWrappedBullet(w, "• ", "  ", i18n.T(finopsChangeNoSavings))
			fmt.Fprintln(w, "• "+i18n.T("Recommended governance improvements:"))
			for _, nudge := range change.GovernanceNudge {
				printWrappedBullet(w, "  → ", "    ", i18n.Tr(nudge))
			}
		}
		fmt.Fprintln(w, line)
	}

	if n := rest.CostCount(); n > 0 {
		text := i18n.T("Rest of the infrastructure: %d more recommendations (~%s/month). Details: cloudcosttree analyze %s", n, formatMonthlyUSD(rest.Total), currentPath)
		if n == 1 {
			text = i18n.T("Rest of the infrastructure: 1 more recommendation (~%s/month). Details: cloudcosttree analyze %s", formatMonthlyUSD(rest.Total), currentPath)
		}
		printWrappedBullet(w, "", "", text)
		fmt.Fprintln(w, line)
	} else if n := len(rest.GovernanceNudge); n > 0 {
		text := i18n.T("Rest of the infrastructure: no cost savings found, %d governance improvements. Details: cloudcosttree analyze %s", n, currentPath)
		if n == 1 {
			text = i18n.T("Rest of the infrastructure: no cost savings found, 1 governance improvement. Details: cloudcosttree analyze %s", currentPath)
		}
		printWrappedBullet(w, "", "", text)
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
	fmt.Fprintln(w, i18n.T("FINOPS RECOMMENDATIONS (Potential savings: ~$0/month)"))
	fmt.Fprintln(w, line)
	printWrappedBullet(w, "• ", "  ", i18n.T("No significant cost-saving opportunities were detected in this infrastructure."))
	fmt.Fprintln(w, "• "+i18n.T("Recommended governance improvements:"))
	for _, nudge := range governanceNudge {
		printWrappedBullet(w, "  → ", "    ", i18n.Tr(nudge))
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

// wrapWords packs text into lines no wider than width.
func wrapWords(text string, width int) []string { return textwidth.Wrap(text, width) }
