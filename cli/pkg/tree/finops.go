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
	entries := sel.Entries
	if len(entries) == 0 {
		return false
	}

	line := strings.Repeat("─", sectionWidth)
	fmt.Fprintln(w, line)
	fmt.Fprintf(w, "FINOPS RECOMMENDATIONS (Potential savings: ~%s/month)\n", formatMonthlyUSD(sel.Total))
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
