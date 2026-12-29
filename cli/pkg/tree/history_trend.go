package tree

import (
	"fmt"
	"io"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/history"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// sparklineBlocks are the 8 unicode block levels used to render a
// sparkline, lowest to highest — the same "one glyph per data point" trick
// tools like spark(1) use, kept dependency-free since it's just a string of
// runes.
var sparklineBlocks = []rune("▁▂▃▄▅▆▇█")

// sparkline renders values as a single line of block characters, scaled
// between their own min and max. A flat series (min == max, including a
// single value) renders as a middle-height line rather than the bottom —
// "no change" should read as flat, not as "low."
func sparkline(values []float64) string {
	if len(values) == 0 {
		return ""
	}
	min, max := values[0], values[0]
	for _, v := range values {
		if v < min {
			min = v
		}
		if v > max {
			max = v
		}
	}

	out := make([]rune, len(values))
	span := max - min
	for i, v := range values {
		if span == 0 {
			out[i] = sparklineBlocks[len(sparklineBlocks)/2]
			continue
		}
		level := int((v - min) / span * float64(len(sparklineBlocks)-1))
		out[i] = sparklineBlocks[level]
	}
	return string(out)
}

// chronological reorders snapshots (which history.List already returns
// newest-first) into oldest-first, optionally keeping only the `limit` most
// recently saved (limit <= 0 means "no limit").
func chronological(snapshots []history.Snapshot, limit int) []history.Snapshot {
	trimmed := snapshots
	if limit > 0 && limit < len(trimmed) {
		trimmed = trimmed[:limit]
	}
	out := make([]history.Snapshot, len(trimmed))
	for i, s := range trimmed {
		out[len(trimmed)-1-i] = s
	}
	return out
}

func monthlyValues(series []history.Snapshot) []float64 {
	values := make([]float64, len(series))
	for i, s := range series {
		values[i] = s.TotalMonthly
	}
	return values
}

func scoreValues(series []history.Snapshot) []float64 {
	values := make([]float64, len(series))
	for i, s := range series {
		values[i] = float64(s.ScoreNumeric)
	}
	return values
}

// RenderHistoryTrend prints the "COST TREND" console section: an ASCII
// sparkline of total monthly cost (and Cost Score) across saved snapshots,
// oldest to newest. snapshots is newest-first, as history.List() already
// returns it. limit <= 0 means "every saved snapshot"; otherwise only the
// `limit` most recently saved ones are shown.
func RenderHistoryTrend(w io.Writer, snapshots []history.Snapshot, limit int) {
	if len(snapshots) == 0 {
		printSectionHeader(w, i18n.T("COST TREND (%s)", snapshotCount(0)))
		fmt.Fprintln(w, i18n.T("No snapshots saved yet. Save one with: cloudcosttree history save <name> -f <config>"))
		fmt.Fprintln(w, strings.Repeat("─", sectionWidth))
		return
	}

	series := chronological(snapshots, limit)

	title := i18n.T("COST TREND (%s)", snapshotCount(len(series)))
	if limit > 0 && limit < len(snapshots) {
		title = i18n.T("COST TREND (last %d of %d snapshots)", len(series), len(snapshots))
	}
	printSectionHeader(w, title)

	if len(series) == 1 {
		s := series[0]
		fmt.Fprintln(w, i18n.T("Only one snapshot saved (%s, %s) -- need at least 2 for a trend.", s.Name, s.SavedAt.Format("2006-01-02")))
		fmt.Fprintln(w, strings.Repeat("─", sectionWidth))
		return
	}

	first, last := series[0], series[len(series)-1]
	delta := last.TotalMonthly - first.TotalMonthly

	minMonthly, maxMonthly := first.TotalMonthly, first.TotalMonthly
	for _, s := range series {
		if s.TotalMonthly < minMonthly {
			minMonthly = s.TotalMonthly
		}
		if s.TotalMonthly > maxMonthly {
			maxMonthly = s.TotalMonthly
		}
	}

	fmt.Fprintf(w, "%s  %s -> %s  (%s -> %s)\n",
		sparkline(monthlyValues(series)), perMonth(formatMonthlyUSD(first.TotalMonthly)), perMonth(formatMonthlyUSD(last.TotalMonthly)),
		first.SavedAt.Format("2006-01-02"), last.SavedAt.Format("2006-01-02"))
	printValuesAt(w, 13, []labeledValue{
		{i18n.T("Delta:"), perMonth(formatDeltaUSD(delta)) + " (" + formatDeltaPercent(first.TotalMonthly, delta) + ")   " +
			i18n.T("Range:") + " " + formatMonthlyUSD(minMonthly) + " - " + perMonth(formatMonthlyUSD(maxMonthly))},
		{i18n.T("Cost Score:"), fmt.Sprintf("%s  %d/%s -> %d/%s",
			sparkline(scoreValues(series)), first.ScoreNumeric, first.ScoreGrade, last.ScoreNumeric, last.ScoreGrade)},
	})

	fmt.Fprintln(w, strings.Repeat("─", sectionWidth))
}
