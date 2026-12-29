package tree

import (
	"fmt"
	"slices"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/history"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// This file converts history.Snapshot / history.CompareResult data — the
// same data RenderHistoryList/RenderHistoryCompare print to the console —
// into export.Document, so `history list`/`history compare` get md/html/
// json/csv/pr-comment exports for free via export.Render, same as every
// other command.

// BuildHistoryListDocument builds the export.Document for `history list`.
func BuildHistoryListDocument(snapshots []history.Snapshot) export.Document {
	table := export.Table{
		Title:   "Cost History",
		Headers: []string{i18n.Mark("Name"), i18n.Mark("Saved At"), i18n.Mark("Monthly"), i18n.Mark("Resources"), i18n.Mark("Potential Savings"), i18n.Mark("Violations"), i18n.Mark("Cost Score")},
	}
	csvRows := make([][]string, 0, len(snapshots))
	for _, s := range snapshots {
		scoreCell := fmt.Sprintf("%d/%s", s.ScoreNumeric, s.ScoreGrade)
		table.Rows = append(table.Rows, export.Row{Cells: []string{
			s.Name,
			s.SavedAt.Format(time.RFC3339),
			formatMonthlyUSD(s.TotalMonthly),
			fmt.Sprintf("%d", s.ResourceCount),
			formatMonthlyUSD(s.PotentialSavings),
			fmt.Sprintf("%d", s.PolicyViolations),
			scoreCell,
		}, Names: []int{0}})
		csvRows = append(csvRows, []string{
			s.Name, s.SavedAt.Format(time.RFC3339), fmt.Sprintf("%.2f", s.TotalMonthly),
			fmt.Sprintf("%d", s.ResourceCount), fmt.Sprintf("%.2f", s.PotentialSavings), fmt.Sprintf("%d", s.PolicyViolations),
			scoreCell,
		})
	}

	return export.Document{
		Title:       i18n.Mark("Cost History"),
		GeneratedAt: time.Now(),
		Summary:     []export.KV{{Key: i18n.Mark("Snapshots"), Value: fmt.Sprintf("%d", len(snapshots))}},
		Tables:      []export.Table{table},
		JSON:        snapshots,
		CSV:         []export.CSVTable{{Title: "Cost History", Headers: []string{"name", "saved_at", "monthly", "resources", "potential_savings", "violations", "cost_score"}, Rows: csvRows}},
	}
}

// historyCompareJSON is the FormatJSON payload for `history compare`. ByTag
// is nil unless --group-by-tag was passed — omitted from the JSON entirely
// in that case, rather than present-but-empty, so a consumer can tell "not
// requested" apart from "requested, found nothing to report."
type historyCompareJSON struct {
	Before history.Snapshot               `json:"before"`
	After  history.Snapshot               `json:"after"`
	Result history.CompareResult          `json:"result"`
	ByTag  *history.TagGroupCompareResult `json:"by_tag,omitempty"`
}

// BuildHistoryCompareDocument builds the export.Document for
// `history compare <name1> <name2>`. byTag is the --group-by-tag result
// (nil when the flag wasn't passed): when set, its allocation view is
// rendered into the Tables/CSV blocks too, not just the JSON — same data
// the console's "COST ALLOCATION BY TAG" section shows.
func BuildHistoryCompareDocument(a, b history.Snapshot, result history.CompareResult, byTag *history.TagGroupCompareResult) export.Document {
	summary := []export.KV{
		{Key: i18n.Mark("Before"), Value: fmt.Sprintf("%s (%s)", a.Name, a.SavedAt.Format("2006-01-02"))},
		{Key: i18n.Mark("After"), Value: fmt.Sprintf("%s (%s)", b.Name, b.SavedAt.Format("2006-01-02"))},
		{Key: i18n.Mark("Total Before"), Value: i18n.N("%s/month", formatMonthlyUSD(result.TotalBefore))},
		{Key: i18n.Mark("Total After"), Value: i18n.N("%s/month", formatMonthlyUSD(result.TotalAfter))},
		{Key: i18n.Mark("Delta"), Value: i18n.N("%s/month (%s)", formatDeltaUSD(result.TotalDelta), formatDeltaPercent(result.TotalBefore, result.TotalDelta))},
		{Key: i18n.Mark("Cost Score"), Value: fmt.Sprintf("%d/%s -> %d/%s (%s)", result.ScoreBefore, result.GradeBefore, result.ScoreAfter, result.GradeAfter, formatScoreDelta(result.ScoreDelta))},
	}
	if result.CatalogChanged {
		summary = append(summary, export.KV{Key: i18n.Mark("Note"), Value: i18n.N("The AWS price catalog was also refreshed between these snapshots — some \"Changed\" deltas may be a rate change, not a config change.")})
	}

	byTypeTable := export.Table{Title: i18n.Mark("Cost by Type"), Headers: []string{i18n.Mark("Type"), i18n.Mark("Before"), i18n.Mark("After"), i18n.Mark("Delta")}}
	for _, t := range result.ByType {
		byTypeTable.Rows = append(byTypeTable.Rows, export.Row{Cells: []string{t.Type, formatMonthlyUSD(t.Before), formatMonthlyUSD(t.After), formatDeltaUSD(t.Delta)}})
	}

	changesTable := export.Table{Title: i18n.Mark("Resource Changes"), Headers: []string{i18n.Mark("Change"), i18n.Mark("Resource"), i18n.Mark("Type"), i18n.Mark("Delta"), i18n.Mark("Cause")}}
	appendDeltaRows(&changesTable, i18n.N("Added"), result.Added)
	appendDeltaRows(&changesTable, i18n.N("Removed"), result.Removed)
	appendDeltaRows(&changesTable, i18n.N("Changed"), result.Changed)

	// CSV mirror of the two display tables above. `history compare` carried
	// no CSV representation at all before this — `--export csv` errored out —
	// so this also closes that, not just the by-tag gap.
	byTypeCSV := export.CSVTable{Title: "Cost by Type", Headers: []string{"type", "before", "after", "delta"}}
	for _, t := range result.ByType {
		byTypeCSV.Rows = append(byTypeCSV.Rows, []string{t.Type, money(t.Before), money(t.After), money(t.Delta)})
	}
	changesCSV := export.CSVTable{Title: "Resource Changes", Headers: []string{"change", "resource", "type", "delta", "cause"}}
	appendDeltaCSVRows(&changesCSV, "Added", result.Added)
	appendDeltaCSVRows(&changesCSV, "Removed", result.Removed)
	appendDeltaCSVRows(&changesCSV, "Changed", result.Changed)

	tables := []export.Table{byTypeTable, changesTable}
	csvTables := []export.CSVTable{byTypeCSV, changesCSV}

	if byTag != nil {
		allocTable, allocCSV := buildTagAllocationTables(*byTag)
		tables = append(tables, allocTable)
		csvTables = append(csvTables, allocCSV)

		changeTable, changeCSV := buildTagGroupChangeTables(*byTag)
		if len(changeTable.Rows) > 0 {
			tables = append(tables, changeTable)
			csvTables = append(csvTables, changeCSV)
		}
	}

	return export.Document{
		Title:       i18n.N("Cost History Comparison: %s -> %s", a.Name, b.Name),
		GeneratedAt: time.Now(),
		Summary:     summary,
		Tables:      tables,
		CSV:         csvTables,
		JSON:        historyCompareJSON{Before: a, After: b, Result: result, ByTag: byTag},
	}
}

// money formats a dollar amount as a plain CSV numeric cell ("109.50",
// never "$109.50"), matching CSVTable's "usable in a spreadsheet" contract.
func money(v float64) string { return fmt.Sprintf("%.2f", v) }

// buildTagAllocationTables renders TagGroupCompareResult.Groups — each tag
// value's before/after/delta total — as a display table and its CSV mirror.
// byTag.Groups is always non-empty here (history.CompareByTag errors rather
// than returning an all-"(untagged)" result).
func buildTagAllocationTables(byTag history.TagGroupCompareResult) (export.Table, export.CSVTable) {
	title := i18n.N("Cost Allocation by Tag: %s", byTag.TagKey)
	table := export.Table{Title: title, Headers: []string{i18n.Mark("Group"), i18n.Mark("Before"), i18n.Mark("After"), i18n.Mark("Delta")}}
	csv := export.CSVTable{Title: title, Headers: []string{"group", "before", "after", "delta"}}
	for _, g := range byTag.Groups {
		table.Rows = append(table.Rows, export.Row{Cells: []string{
			tagGroup(g.Group), formatMonthlyUSD(g.Before), formatMonthlyUSD(g.After), formatDeltaUSD(g.Delta),
		}, Names: tagNames(0, g.Group)})
		csv.Rows = append(csv.Rows, []string{g.Group, money(g.Before), money(g.After), money(g.Delta)})
	}
	return table, csv
}

// tagGroup is a tag's value; the label of the resources without the tag is
// ours.
func tagGroup(group string) string {
	if group == history.MissingTagLabel {
		return i18n.N("(untagged)")
	}
	return group
}

// tagNames is export.Row.Names for the cell at col showing those groups: the
// user's own unless one is "(untagged)".
func tagNames(col int, groups ...string) []int {
	if slices.Contains(groups, history.MissingTagLabel) {
		return nil
	}
	return []int{col}
}

// buildTagGroupChangeTables renders the four ways a tag group's total can
// move — a resource reallocated between groups (Moved), and genuine adds/
// removes/in-place changes scoped to a group — as one combined display
// table and its CSV mirror. Returns zero-row tables when there's nothing to
// report (the caller drops them so md/html don't show an empty section).
func buildTagGroupChangeTables(byTag history.TagGroupCompareResult) (export.Table, export.CSVTable) {
	table := export.Table{Title: i18n.Mark("Tag Group Changes"), Headers: []string{i18n.Mark("Change"), i18n.Mark("Group"), i18n.Mark("Resource"), i18n.Mark("Type"), i18n.Mark("Delta"), i18n.Mark("Cause")}}
	csv := export.CSVTable{Title: "Tag Group Changes", Headers: []string{"change", "group", "resource", "type", "delta", "cause"}}

	for _, m := range byTag.Moved {
		group := i18n.N("%s -> %s", tagGroup(m.FromGroup), tagGroup(m.ToGroup))
		delta := m.AfterMonthly - m.BeforeMonthly
		table.Rows = append(table.Rows, export.Row{Cells: []string{i18n.N("Moved"), group, m.Path, m.Type, formatDeltaUSD(delta), ""}, Names: append(tagNames(1, m.FromGroup, m.ToGroup), 2, 3)})
		csv.Rows = append(csv.Rows, []string{"Moved", group, m.Path, m.Type, money(delta), ""})
	}
	appendTagGroupDeltaRows(&table, &csv, i18n.N("Added"), byTag.Added)
	appendTagGroupDeltaRows(&table, &csv, i18n.N("Removed"), byTag.Removed)
	appendTagGroupDeltaRows(&table, &csv, i18n.N("Changed"), byTag.Changed)

	return table, csv
}

func appendTagGroupDeltaRows(table *export.Table, csv *export.CSVTable, kind string, deltas []history.TagGroupResourceDelta) {
	for _, d := range deltas {
		cause := displayCause(d.Cause)
		table.Rows = append(table.Rows, export.Row{Cells: []string{kind, tagGroup(d.Group), d.Path, d.Type, formatDeltaUSD(d.Delta), cause}, Names: append(tagNames(1, d.Group), 2, 3)})
		csv.Rows = append(csv.Rows, []string{kind, d.Group, d.Path, d.Type, money(d.Delta), cause})
	}
}

// BuildHistoryTrendDocument builds the export.Document for `history trend`.
// snapshots/limit follow the same convention as RenderHistoryTrend
// (newest-first input, limit <= 0 meaning "no limit").
func BuildHistoryTrendDocument(snapshots []history.Snapshot, limit int) export.Document {
	series := chronological(snapshots, limit)

	table := export.Table{Title: i18n.Mark("Cost Trend"), Headers: []string{i18n.Mark("Name"), i18n.Mark("Saved At"), i18n.Mark("Monthly"), i18n.Mark("Cost Score")}}
	csvRows := make([][]string, 0, len(series))
	for _, s := range series {
		scoreCell := fmt.Sprintf("%d/%s", s.ScoreNumeric, s.ScoreGrade)
		table.Rows = append(table.Rows, export.Row{Cells: []string{s.Name, s.SavedAt.Format(time.RFC3339), formatMonthlyUSD(s.TotalMonthly), scoreCell}, Names: []int{0}})
		csvRows = append(csvRows, []string{s.Name, s.SavedAt.Format(time.RFC3339), fmt.Sprintf("%.2f", s.TotalMonthly), scoreCell})
	}

	summary := []export.KV{{Key: i18n.Mark("Snapshots"), Value: fmt.Sprintf("%d", len(series))}}
	if len(series) >= 2 {
		first, last := series[0], series[len(series)-1]
		delta := last.TotalMonthly - first.TotalMonthly
		summary = append(summary,
			export.KV{Key: i18n.Mark("First"), Value: fmt.Sprintf("%s (%s)", first.Name, first.SavedAt.Format("2006-01-02"))},
			export.KV{Key: i18n.Mark("Last"), Value: fmt.Sprintf("%s (%s)", last.Name, last.SavedAt.Format("2006-01-02"))},
			export.KV{Key: i18n.Mark("Delta"), Value: i18n.N("%s/month (%s)", formatDeltaUSD(delta), formatDeltaPercent(first.TotalMonthly, delta))},
			export.KV{Key: i18n.Mark("Sparkline"), Value: sparkline(monthlyValues(series))},
		)
	}

	return export.Document{
		Title:       i18n.Mark("Cost Trend"),
		GeneratedAt: time.Now(),
		Summary:     summary,
		Tables:      []export.Table{table},
		JSON:        series,
		CSV:         []export.CSVTable{{Title: "Cost Trend", Headers: []string{"name", "saved_at", "monthly", "cost_score"}, Rows: csvRows}},
	}
}

func appendDeltaRows(table *export.Table, kind string, deltas []history.ResourceDelta) {
	for _, d := range deltas {
		// "unknown" (and Added/Removed's always-empty Cause) render as a
		// blank cell — same "don't show a non-finding" convention as the
		// console's causeSuffix, not the raw internal string.
		table.Rows = append(table.Rows, export.Row{Cells: []string{kind, d.Path, d.Type, formatDeltaUSD(d.Delta), displayCause(d.Cause)}, Names: []int{1, 2}})
	}
}

func appendDeltaCSVRows(csv *export.CSVTable, kind string, deltas []history.ResourceDelta) {
	for _, d := range deltas {
		csv.Rows = append(csv.Rows, []string{kind, d.Path, d.Type, money(d.Delta), displayCause(d.Cause)})
	}
}

// displayCause keeps only the three real attribution values, blanking
// "unknown" / "" — the same convention causeSuffix uses for the console.
func displayCause(cause string) string {
	switch cause {
	case "config":
		return i18n.N("config")
	case "price":
		return i18n.N("price")
	case "usage":
		return i18n.N("usage")
	}
	return ""
}
