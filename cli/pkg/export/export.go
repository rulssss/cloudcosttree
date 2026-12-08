// Package export renders a format-agnostic report Document into
// Markdown, CSV, JSON, HTML, or a GitHub PR-comment flavored Markdown.
// Callers (pkg/tree) build a Document from their own data (cost tree,
// diff, what-if) once; this package only knows how to print it.
package export

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"strings"
	"time"
)

// Format identifies one of the supported export targets.
type Format string

const (
	FormatMarkdown  Format = "md"
	FormatCSV       Format = "csv"
	FormatJSON      Format = "json"
	FormatHTML      Format = "html"
	FormatPRComment Format = "pr-comment"
	FormatSlack     Format = "slack"
)

// PRCommentMarker is a hidden HTML comment renderPRComment always emits as
// the very first line of its output — invisible once the Markdown renders,
// but greppable in the raw comment/note/thread body. GitHub's own `gh pr
// comment --edit-last` already finds "our" previous comment without this
// (it just means "the last comment this token posted"), but GitLab's and
// Azure DevOps's plain REST APIs for notes/threads have no such built-in
// concept — a caller has to list existing notes/threads itself and decide
// which one (if any) to update instead of piling up a fresh one every
// pipeline run. This marker is what CI.md's GitLab/Azure Pipelines/
// Bitbucket examples grep for to make that update-in-place possible there
// too, the same idempotent-comment behavior the GitHub Action already has.
const PRCommentMarker = "<!-- cloudcosttree-report -->"

// ParseFormat normalizes a user-supplied format name, accepting a couple of
// common aliases (e.g. "markdown" for "md").
func ParseFormat(raw string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "md", "markdown":
		return FormatMarkdown, nil
	case "csv":
		return FormatCSV, nil
	case "json":
		return FormatJSON, nil
	case "html":
		return FormatHTML, nil
	case "pr-comment", "prcomment", "pr":
		return FormatPRComment, nil
	case "slack":
		return FormatSlack, nil
	default:
		return "", fmt.Errorf("unknown export format: %q (use: md, csv, json, html, pr-comment, slack)", raw)
	}
}

// Extension returns the conventional file extension for a format.
func Extension(f Format) string {
	switch f {
	case FormatMarkdown, FormatPRComment:
		return ".md"
	case FormatCSV:
		return ".csv"
	case FormatJSON:
		return ".json"
	case FormatHTML:
		return ".html"
	case FormatSlack:
		return ".json"
	default:
		return ""
	}
}

// KV is a single label/value pair shown in a document's summary block.
type KV struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Row is one row of a Table. Depth indicates hierarchy nesting (0 = root)
// so renderers can indent the first cell to convey the resource tree shape.
type Row struct {
	Depth int      `json:"depth,omitempty"`
	Cells []string `json:"cells"`
}

// Table is a titled, headered block of rows (e.g. "Changes Applied",
// "Cost Distribution").
type Table struct {
	Title   string   `json:"title"`
	Headers []string `json:"headers"`
	Rows    []Row    `json:"rows"`
	// Open renders the table expanded where a format folds tables away
	// (the PR comment's <details> blocks): for the one section a reader
	// came for, such as a diff's FinOps findings on what the change touches.
	Open bool `json:"open,omitempty"`
}

// CSVTable is a titled, headered block of already-clean cells for FormatCSV:
// plain numbers as text ("109.50", never "$109.50" or "(free)"), the
// resource's own lowercase type, and hierarchy as an explicit leading
// "depth" column instead of indentation text — so a spreadsheet/pandas
// column is actually usable for sum/filter/group-by, not display text.
type CSVTable struct {
	Title   string
	Headers []string
	Rows    [][]string
}

// Document is the format-agnostic report produced by pkg/tree's builders.
// Title/GeneratedAt/Summary/Tables/Notes back the human-readable renderers
// (Markdown, HTML, PR-comment), which all display the same formatted
// strings (e.g. "$109.50", "(free)"). JSON and CSV are different: both are
// meant for programmatic consumption, so each carries its own purpose-built
// value (JSON: a nested, typed value; CSV: a flat table with clean numeric
// cells) set by the same Build*Document call, instead of reusing display text
// meant for a table cell.
type Document struct {
	Title       string     `json:"title"`
	GeneratedAt time.Time  `json:"generated_at"`
	Summary     []KV       `json:"summary,omitempty"`
	Tables      []Table    `json:"tables,omitempty"`
	Notes       []string   `json:"notes,omitempty"`
	JSON        any        `json:"-"`
	CSV         []CSVTable `json:"-"`
}

// Render writes doc to w in the given format.
func Render(doc Document, format Format, w io.Writer) error {
	switch format {
	case FormatMarkdown:
		return renderMarkdown(doc, w)
	case FormatCSV:
		return renderCSV(doc, w)
	case FormatJSON:
		return renderJSON(doc, w)
	case FormatHTML:
		return renderHTML(doc, w)
	case FormatPRComment:
		return renderPRComment(doc, w)
	case FormatSlack:
		return renderSlack(doc, w)
	default:
		return fmt.Errorf("unsupported export format: %q", format)
	}
}

// renderJSON writes doc.JSON directly: it's the typed, numbers-and-lowercase
// value each Build*Document constructs for this exact purpose (see
// pkg/tree/export.go), not something derived from the display-formatted
// Summary/Tables.
func renderJSON(doc Document, w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if doc.JSON == nil {
		return fmt.Errorf("this document has no structured JSON representation")
	}
	return enc.Encode(doc.JSON)
}

func renderMarkdown(doc Document, w io.Writer) error {
	bw := bufio.NewWriter(w)

	fmt.Fprintf(bw, "# %s\n\n", doc.Title)
	fmt.Fprintf(bw, "_Generated: %s_\n\n", doc.GeneratedAt.Format("2006-01-02 3:04 PM"))

	writeMarkdownSummary(bw, doc.Summary)

	for _, t := range doc.Tables {
		if t.Title != "" {
			fmt.Fprintf(bw, "## %s\n\n", t.Title)
		}
		writeMarkdownTableBody(bw, t)
	}

	writeMarkdownNotes(bw, doc.Notes)

	return bw.Flush()
}

func renderPRComment(doc Document, w io.Writer) error {
	bw := bufio.NewWriter(w)

	fmt.Fprintf(bw, "%s\n", PRCommentMarker)
	fmt.Fprintf(bw, "### %s\n\n", doc.Title)
	fmt.Fprintf(bw, "<sub>Generated: %s</sub>\n\n", doc.GeneratedAt.Format("2006-01-02 3:04 PM"))

	for _, kv := range doc.Summary {
		fmt.Fprintf(bw, "**%s:** %s  \n", escapeMD(kv.Key), escapeMD(kv.Value))
	}
	if len(doc.Summary) > 0 {
		fmt.Fprintln(bw)
	}

	for _, t := range doc.Tables {
		if len(t.Rows) == 0 {
			continue
		}
		openAttr := ""
		if t.Open {
			openAttr = " open"
		}
		fmt.Fprintf(bw, "<details%s>\n<summary>%s</summary>\n\n", openAttr, escapeMD(t.Title))
		writeMarkdownTableBody(bw, t)
		fmt.Fprintln(bw, "</details>")
		fmt.Fprintln(bw)
	}

	writeMarkdownNotes(bw, doc.Notes)
	fmt.Fprintln(bw, "<sub>Generated by CloudCostTree</sub>")

	return bw.Flush()
}

func writeMarkdownSummary(bw *bufio.Writer, summary []KV) {
	if len(summary) == 0 {
		return
	}
	fmt.Fprintln(bw, "| | |")
	fmt.Fprintln(bw, "|---|---|")
	for _, kv := range summary {
		fmt.Fprintf(bw, "| **%s** | %s |\n", escapeMD(kv.Key), escapeMD(kv.Value))
	}
	fmt.Fprintln(bw)
}

// writeMarkdownTableBody renders t as a GFM table, except when its rows carry
// hierarchy (Depth > 0, e.g. a resource tree): Markdown table cells can't
// show real indentation (GFM collapses runs of plain whitespace, and HTML
// entities like &nbsp; just show up as literal text when the file is read
// as source rather than rendered), so those render as a nested bullet list
// instead, which reads cleanly both raw and rendered.
func writeMarkdownTableBody(bw *bufio.Writer, t Table) {
	if len(t.Headers) == 0 {
		return
	}
	if isHierarchical(t.Rows) {
		writeMarkdownTree(bw, t)
		return
	}

	fmt.Fprintf(bw, "| %s |\n", strings.Join(escapeAll(t.Headers), " | "))
	fmt.Fprintf(bw, "|%s\n", strings.Repeat("---|", len(t.Headers)))
	for _, row := range t.Rows {
		fmt.Fprintf(bw, "| %s |\n", strings.Join(escapeAll(row.Cells), " | "))
	}
	fmt.Fprintln(bw)
}

func isHierarchical(rows []Row) bool {
	for _, row := range rows {
		if row.Depth > 0 {
			return true
		}
	}
	return false
}

// writeMarkdownTree renders each row as "- **<first cell>** — Header: value
// · Header: value", indented two spaces per Depth level, skipping empty
// cells (e.g. a blank "Δ Monthly" on an unchanged resource) instead of
// printing a dangling "Header: ".
func writeMarkdownTree(bw *bufio.Writer, t Table) {
	for _, row := range t.Rows {
		if len(row.Cells) == 0 {
			continue
		}

		fmt.Fprintf(bw, "%s- **%s**", strings.Repeat("  ", row.Depth), escapeMD(row.Cells[0]))

		parts := make([]string, 0, len(row.Cells)-1)
		for i := 1; i < len(row.Cells) && i < len(t.Headers); i++ {
			value := strings.TrimSpace(row.Cells[i])
			if value == "" {
				continue
			}
			parts = append(parts, fmt.Sprintf("%s: %s", t.Headers[i], escapeMD(value)))
		}
		if len(parts) > 0 {
			fmt.Fprintf(bw, " — %s", strings.Join(parts, " · "))
		}
		fmt.Fprintln(bw)
	}
	fmt.Fprintln(bw)
}

func writeMarkdownNotes(bw *bufio.Writer, notes []string) {
	if len(notes) == 0 {
		return
	}
	fmt.Fprintln(bw, "---")
	for _, n := range notes {
		fmt.Fprintf(bw, "> %s\n", escapeMD(n))
	}
	fmt.Fprintln(bw)
}

func escapeMD(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ")
}

func escapeAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = escapeMD(s)
	}
	return out
}

// renderCSV writes doc.CSV directly: each block is already a clean, flat
// table (see CSVTable), so this just serializes it — title row, header row,
// data rows, blank line between blocks.
func renderCSV(doc Document, w io.Writer) error {
	if len(doc.CSV) == 0 {
		return fmt.Errorf("this document has no structured CSV representation")
	}

	cw := csv.NewWriter(w)

	for _, t := range doc.CSV {
		if t.Title != "" {
			_ = cw.Write([]string{t.Title})
		}
		if len(t.Headers) > 0 {
			_ = cw.Write(t.Headers)
		}
		for _, row := range t.Rows {
			_ = cw.Write(row)
		}
		_ = cw.Write(nil)
	}

	cw.Flush()
	return cw.Error()
}

func renderHTML(doc Document, w io.Writer) error {
	bw := bufio.NewWriter(w)

	fmt.Fprintf(bw, "<!doctype html>\n<html><head><meta charset=\"utf-8\">\n<title>%s</title>\n<style>%s</style>\n</head><body>\n", html.EscapeString(doc.Title), htmlCSS)

	fmt.Fprintln(bw, "<div class=\"toolbar\">")
	fmt.Fprintln(bw, "<button onclick=\"window.print()\">🖨 Print</button>")
	fmt.Fprintln(bw, "</div>")

	fmt.Fprintf(bw, "<h1>%s</h1>\n<p class=\"muted\">Generated: %s</p>\n", html.EscapeString(doc.Title), doc.GeneratedAt.Format("2006-01-02 3:04 PM"))

	if len(doc.Summary) > 0 {
		fmt.Fprintln(bw, "<table class=\"summary\">")
		for _, kv := range doc.Summary {
			fmt.Fprintf(bw, "<tr><th>%s</th><td>%s</td></tr>\n", html.EscapeString(kv.Key), html.EscapeString(kv.Value))
		}
		fmt.Fprintln(bw, "</table>")
	}

	for _, t := range doc.Tables {
		writeHTMLTable(bw, t)
	}

	if len(doc.Notes) > 0 {
		fmt.Fprintln(bw, "<hr>")
		for _, n := range doc.Notes {
			fmt.Fprintf(bw, "<p class=\"note\">%s</p>\n", html.EscapeString(n))
		}
	}

	fmt.Fprintln(bw, "</body></html>")

	return bw.Flush()
}

// longCellTextThreshold is the cell length past which writeHTMLTable
// applies the "wrap" CSS class — long enough that short cells (prices,
// resource names, instance types) never trigger it, but a FinOps
// recommendation's full sentence always does.
const longCellTextThreshold = 40

func writeHTMLTable(bw *bufio.Writer, t Table) {
	if len(t.Rows) == 0 {
		return
	}
	if t.Title != "" {
		fmt.Fprintf(bw, "<h2>%s</h2>\n", html.EscapeString(t.Title))
	}
	if len(t.Headers) == 0 {
		return
	}

	fmt.Fprintln(bw, "<table>")
	fmt.Fprint(bw, "<tr>")
	for _, h := range t.Headers {
		fmt.Fprintf(bw, "<th>%s</th>", html.EscapeString(h))
	}
	fmt.Fprintln(bw, "</tr>")

	for _, row := range t.Rows {
		if class := severityRowClass(t, row); class != "" {
			fmt.Fprintf(bw, "<tr class=\"%s\">", class)
		} else {
			fmt.Fprint(bw, "<tr>")
		}
		if len(row.Cells) == 1 && len(t.Headers) > 1 {
			// A single-cell row is a section heading (e.g. a Terraform
			// module name, see pkg/tree's buildResourceTreeExportRows) —
			// span it across every column instead of leaving the row
			// visually truncated.
			fmt.Fprintf(bw, "<td colspan=\"%d\" class=\"row-heading\">%s</td>", len(t.Headers), html.EscapeString(row.Cells[0]))
			fmt.Fprintln(bw, "</tr>")
			continue
		}
		for i, c := range row.Cells {
			var attrs strings.Builder
			if i == 0 && row.Depth > 0 {
				fmt.Fprintf(&attrs, " style=\"padding-left:%dpx\"", 16*row.Depth+8)
			}

			var classes []string
			if class := deltaCellClass(c); class != "" {
				classes = append(classes, class)
			}
			// Long free-text cells (e.g. a FinOps recommendation's full
			// sentence) need to wrap instead of forcing the table — and the
			// whole page — wider than the viewport, which is what the
			// default "white-space: nowrap" (kept for short cells like
			// prices and resource names, where it reads better) would
			// otherwise do.
			if len(c) > longCellTextThreshold {
				classes = append(classes, "wrap")
			}
			if len(classes) > 0 {
				fmt.Fprintf(&attrs, " class=\"%s\"", strings.Join(classes, " "))
			}

			fmt.Fprintf(bw, "<td%s>%s</td>", attrs.String(), html.EscapeString(c))
		}
		fmt.Fprintln(bw, "</tr>")
	}
	fmt.Fprintln(bw, "</table>")
}

// deltaCellClass flags cells that look like a signed cost delta (from
// formatSignedCurrency/formatDeltaUSD/whatIfDeltaColumn in pkg/tree) so the
// HTML renderer can color cost increases/decreases without knowing anything
// about the caller's domain types.
func deltaCellClass(cell string) string {
	trimmed := strings.TrimSpace(cell)
	switch {
	case strings.HasPrefix(trimmed, "+$"), strings.Contains(trimmed, "▲"):
		return "delta-up"
	case strings.HasPrefix(trimmed, "-$"), strings.Contains(trimmed, "▼"):
		return "delta-down"
	default:
		return ""
	}
}

// severityRowClass flags a Policy Violations row (see
// pkg/tree.buildPolicySection, whose table always leads with a "Severity"
// column) with a CSS class based on that row's own severity, so critical/
// high violations stand out in the HTML export the same way the console
// renderer's severity icons (❌/⚠️/🔶/ℹ️) do — instead of rendering as plain
// text indistinguishable from a clean report. Returns "" for any other
// table (identified generically by its header shape, like deltaCellClass
// above, so this package still doesn't need to import pkg/policy).
func severityRowClass(t Table, row Row) string {
	if len(t.Headers) == 0 || t.Headers[0] != "Severity" || len(row.Cells) == 0 {
		return ""
	}
	switch strings.ToUpper(strings.TrimSpace(row.Cells[0])) {
	case "CRITICAL":
		return "sev-critical"
	case "HIGH":
		return "sev-high"
	case "MEDIUM":
		return "sev-medium"
	case "LOW":
		return "sev-low"
	default:
		return ""
	}
}

const htmlCSS = `
:root { color-scheme: light dark; }
body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; max-width: 960px; margin: 2rem auto; padding: 0 1rem; line-height: 1.4; }
h1 { margin-bottom: 0.2rem; }
h2 { margin-top: 2rem; border-bottom: 1px solid rgba(128,128,128,0.3); padding-bottom: 0.3rem; }
.muted { color: rgba(128,128,128,0.9); margin-top: 0; }
table { border-collapse: collapse; width: 100%; margin: 0.5rem 0 1.5rem; font-size: 0.92rem; }
th, td { text-align: left; padding: 0.35rem 0.6rem; border-bottom: 1px solid rgba(128,128,128,0.2); white-space: nowrap; }
td.wrap { white-space: normal; overflow-wrap: break-word; max-width: 480px; }
th { font-weight: 600; }
table.summary td, table.summary th { border-bottom: none; }
tr:hover td { background: rgba(128,128,128,0.08); }
.row-heading { font-weight: 600; background: rgba(128,128,128,0.08); }
.delta-up { color: #d1453b; }
.delta-down { color: #2a9d5c; }
tr.sev-critical { background: rgba(209,69,59,0.12); }
tr.sev-critical td:first-child { color: #d1453b; font-weight: 700; }
tr.sev-high { background: rgba(217,146,32,0.12); }
tr.sev-high td:first-child { color: #b8790f; font-weight: 700; }
tr.sev-medium td:first-child { color: #9a7b12; font-weight: 600; }
tr.sev-low td:first-child { color: rgba(128,128,128,0.9); }
.note, .footer { color: rgba(128,128,128,0.9); font-size: 0.85rem; }
.toolbar { display: flex; gap: 0.5rem; justify-content: flex-end; margin-bottom: 1rem; }
.toolbar button { font: inherit; padding: 0.4rem 0.8rem; border-radius: 6px; border: 1px solid rgba(128,128,128,0.4); background: rgba(128,128,128,0.08); cursor: pointer; }
.toolbar button:hover { background: rgba(128,128,128,0.18); }
@media print { .toolbar { display: none; } }
`
