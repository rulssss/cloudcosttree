package tree

import (
	"fmt"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/history"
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
		Headers: []string{"Name", "Saved At", "Monthly", "Resources", "Potential Savings", "Violations", "Cost Score"},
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
		}})
		csvRows = append(csvRows, []string{
			s.Name, s.SavedAt.Format(time.RFC3339), fmt.Sprintf("%.2f", s.TotalMonthly),
			fmt.Sprintf("%d", s.ResourceCount), fmt.Sprintf("%.2f", s.PotentialSavings), fmt.Sprintf("%d", s.PolicyViolations),
			scoreCell,
		})
	}

	return export.Document{
		Title:       "Cost History",
		GeneratedAt: time.Now(),
		Summary:     []export.KV{{Key: "Snapshots", Value: fmt.Sprintf("%d", len(snapshots))}},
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
		{Key: "Before", Value: fmt.Sprintf("%s (%s)", a.Name, a.SavedAt.Format("2006-01-02"))},
		{Key: "After", Value: fmt.Sprintf("%s (%s)", b.Name, b.SavedAt.Format("2006-01-02"))},
		{Key: "Total Before", Value: formatMonthlyUSD(result.TotalBefore) + "/month"},
		{Key: "Total After", Value: formatMonthlyUSD(result.TotalAfter) + "/month"},
		{Key: "Delta", Value: fmt.Sprintf("%s/month (%s)", formatDeltaUSD(result.TotalDelta), formatDeltaPercent(result.TotalBefore, result.TotalDelta))},
		{Key: "Cost Score", Value: fmt.Sprintf("%d/%s -> %d/%s (%s)", result.ScoreBefore, result.GradeBefore, result.ScoreAfter, result.GradeAfter, formatScoreDelta(result.ScoreDelta))},
	}
	if result.CatalogChanged {
		summary = append(summary, export.KV{Key: "Note", Value: "The AWS price catalog was also refreshed between these snapshots — some \"Changed\" deltas may be a rate change, not a config change."})
	}

	byTypeTable := export.Table{Title: "Cost by Type", Headers: []string{"Type", "Before", "After", "Delta"}}
	for _, t := range result.ByType {
		byTypeTable.Rows = append(byTypeTable.Rows, export.Row{Cells: []string{t.Type, formatMonthlyUSD(t.Before), formatMonthlyUSD(t.After), formatDeltaUSD(t.Delta)}})
	}

	changesTable := export.Table{Title: "Resource Changes", Headers: []string{"Change", "Resource", "Type", "Delta", "Cause"}}
	appendDeltaRows(&changesTable, "Added", result.Added)
	appendDeltaRows(&changesTable, "Removed", result.Removed)
	appendDeltaRows(&changesTable, "Changed", result.Changed)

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
		Title:       fmt.Sprintf("Cost History Comparison: %s -> %s", a.Name, b.Name),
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
	title := fmt.Sprintf("Cost Allocation by Tag: %s", byTag.TagKey)
	table := export.Table{Title: title, Headers: []string{"Group", "Before", "After", "Delta"}}
	csv := export.CSVTable{Title: title, Headers: []string{"group", "before", "after", "delta"}}
	for _, g := range byTag.Groups {
		table.Rows = append(table.Rows, export.Row{Cells: []string{
			g.Group, formatMonthlyUSD(g.Before), formatMonthlyUSD(g.After), formatDeltaUSD(g.Delta),
		}})
		csv.Rows = append(csv.Rows, []string{g.Group, money(g.Before), money(g.After), money(g.Delta)})
	}
	return table, csv
}

// buildTagGroupChangeTables renders the four ways a tag group's total can
// move — a resource reallocated between groups (Moved), and genuine adds/
// removes/in-place changes scoped to a group — as one combined display
// table and its CSV mirror. Returns zero-row tables when there's nothing to
// report (the caller drops them so md/html don't show an empty section).
func buildTagGroupChangeTables(byTag history.TagGroupCompareResult) (export.Table, export.CSVTable) {
	table := export.Table{Title: "Tag Group Changes", Headers: []string{"Change", "Group", "Resource", "Type", "Delta", "Cause"}}
	csv := export.CSVTable{Title: "Tag Group Changes", Headers: []string{"change", "group", "resource", "type", "delta", "cause"}}

	for _, m := range byTag.Moved {
		group := fmt.Sprintf("%s -> %s", m.FromGroup, m.ToGroup)
		delta := m.AfterMonthly - m.BeforeMonthly
		table.Rows = append(table.Rows, export.Row{Cells: []string{"Moved", group, m.Path, m.Type, formatDeltaUSD(delta), ""}})
		csv.Rows = append(csv.Rows, []string{"Moved", group, m.Path, m.Type, money(delta), ""})
	}
	appendTagGroupDeltaRows(&table, &csv, "Added", byTag.Added)
	appendTagGroupDeltaRows(&table, &csv, "Removed", byTag.Removed)
	appendTagGroupDeltaRows(&table, &csv, "Changed", byTag.Changed)

	return table, csv
}

func appendTagGroupDeltaRows(table *export.Table, csv *export.CSVTable, kind string, deltas []history.TagGroupResourceDelta) {
	for _, d := range deltas {
		cause := displayCause(d.Cause)
		table.Rows = append(table.Rows, export.Row{Cells: []string{kind, d.Group, d.Path, d.Type, formatDeltaUSD(d.Delta), cause}})
		csv.Rows = append(csv.Rows, []string{kind, d.Group, d.Path, d.Type, money(d.Delta), cause})
	}
}

// BuildHistoryTrendDocument builds the export.Document for `history trend`.
// snapshots/limit follow the same convention as RenderHistoryTrend
// (newest-first input, limit <= 0 meaning "no limit").
func BuildHistoryTrendDocument(snapshots []history.Snapshot, limit int) export.Document {
	series := chronological(snapshots, limit)

	table := export.Table{Title: "Cost Trend", Headers: []string{"Name", "Saved At", "Monthly", "Cost Score"}}
	csvRows := make([][]string, 0, len(series))
	for _, s := range series {
		scoreCell := fmt.Sprintf("%d/%s", s.ScoreNumeric, s.ScoreGrade)
		table.Rows = append(table.Rows, export.Row{Cells: []string{s.Name, s.SavedAt.Format(time.RFC3339), formatMonthlyUSD(s.TotalMonthly), scoreCell}})
		csvRows = append(csvRows, []string{s.Name, s.SavedAt.Format(time.RFC3339), fmt.Sprintf("%.2f", s.TotalMonthly), scoreCell})
	}

	summary := []export.KV{{Key: "Snapshots", Value: fmt.Sprintf("%d", len(series))}}
	if len(series) >= 2 {
		first, last := series[0], series[len(series)-1]
		delta := last.TotalMonthly - first.TotalMonthly
		summary = append(summary,
			export.KV{Key: "First", Value: fmt.Sprintf("%s (%s)", first.Name, first.SavedAt.Format("2006-01-02"))},
			export.KV{Key: "Last", Value: fmt.Sprintf("%s (%s)", last.Name, last.SavedAt.Format("2006-01-02"))},
			export.KV{Key: "Delta", Value: fmt.Sprintf("%s/month (%s)", formatDeltaUSD(delta), formatDeltaPercent(first.TotalMonthly, delta))},
			export.KV{Key: "Sparkline", Value: sparkline(monthlyValues(series))},
		)
	}

	return export.Document{
		Title:       "Cost Trend",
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
		table.Rows = append(table.Rows, export.Row{Cells: []string{kind, d.Path, d.Type, formatDeltaUSD(d.Delta), displayCause(d.Cause)}})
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
	if cause == "config" || cause == "price" || cause == "usage" {
		return cause
	}
	return ""
}
