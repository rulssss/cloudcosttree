package export

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// Slack Block Kit limits this renderer stays under: a header's plain_text
// caps at 150 chars, a section's fields array caps at 10 entries, a text
// object caps at ~3000 chars, and a message caps at 50 blocks total. Rather
// than error out on a large report, every cap here degrades gracefully —
// truncate/drop the excess and say how much was cut, the same tone as this
// package's other renderers (see writeHTMLTable's long-cell wrapping).
const (
	slackHeaderMaxChars = 150
	slackFieldsMaxCount = 10
	slackTableRowCap    = 10
	slackBlockCap       = 50
	slackTextMaxChars   = 3000
)

type slackPayload struct {
	Text   string           `json:"text"`
	Blocks []map[string]any `json:"blocks"`
}

// renderSlack builds a Slack Incoming Webhook payload (Block Kit) purely
// from doc's format-agnostic fields — the same Title/GeneratedAt/Summary/
// Tables/Notes every other human-readable renderer in this file consumes —
// so every existing Build*Document caller gets Slack support for free.
func renderSlack(doc Document, w io.Writer) error {
	blocks := make([]map[string]any, 0, len(doc.Tables)*2+4)

	blocks = append(blocks, slackHeaderBlock(truncateSlackRunes(doc.Title, slackHeaderMaxChars)))
	blocks = append(blocks, slackContextBlock("Generated: "+slackDate(doc.GeneratedAt)))

	if len(doc.Summary) > 0 {
		blocks = append(blocks, slackSummaryFieldsBlock(doc.Summary))
	}

	omittedTables := 0
	for _, t := range doc.Tables {
		if len(t.Rows) == 0 {
			continue
		}
		if len(blocks) >= slackBlockCap-1 {
			omittedTables++
			continue
		}

		blocks = append(blocks, slackDividerBlock())
		text, omittedRows := slackTableText(t)
		blocks = append(blocks, slackSectionBlock(text))
		if omittedRows > 0 && len(blocks) < slackBlockCap {
			blocks = append(blocks, slackContextBlock(fmt.Sprintf("…and %d more row(s)", omittedRows)))
		}
	}
	if omittedTables > 0 && len(blocks) < slackBlockCap {
		blocks = append(blocks, slackContextBlock(fmt.Sprintf("…and %d more section(s)", omittedTables)))
	}

	if len(doc.Notes) > 0 && len(blocks) < slackBlockCap {
		blocks = append(blocks, slackContextBlock(truncateSlackRunes(strings.Join(doc.Notes, " · "), slackTextMaxChars)))
	}

	if len(blocks) > slackBlockCap {
		blocks = blocks[:slackBlockCap]
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(slackPayload{
		Text:   slackFallbackText(doc),
		Blocks: blocks,
	})
}

// slackFallbackText is Block Kit's required plain-text fallback, shown in
// notifications and to screen readers.
func slackFallbackText(doc Document) string {
	if len(doc.Summary) > 0 {
		return fmt.Sprintf("%s — %s: %s", doc.Title, doc.Summary[0].Key, doc.Summary[0].Value)
	}
	return doc.Title
}

func slackHeaderBlock(text string) map[string]any {
	return map[string]any{
		"type": "header",
		"text": map[string]any{"type": "plain_text", "text": text, "emoji": true},
	}
}

func slackContextBlock(text string) map[string]any {
	return map[string]any{
		"type":     "context",
		"elements": []map[string]any{{"type": "mrkdwn", "text": text}},
	}
}

func slackSectionBlock(text string) map[string]any {
	return map[string]any{
		"type": "section",
		"text": map[string]any{"type": "mrkdwn", "text": text},
	}
}

func slackDividerBlock() map[string]any {
	return map[string]any{"type": "divider"}
}

func slackSummaryFieldsBlock(summary []KV) map[string]any {
	fields := make([]map[string]any, 0, slackFieldsMaxCount)
	for _, kv := range summary {
		if len(fields) >= slackFieldsMaxCount {
			break
		}
		fields = append(fields, map[string]any{
			"type": "mrkdwn",
			"text": fmt.Sprintf("*%s*\n%s", kv.Key, kv.Value),
		})
	}
	return map[string]any{"type": "section", "fields": fields}
}

// slackTableText renders t as a bulleted mrkdwn block, capped at
// slackTableRowCap rows, returning the text and how many rows were left out.
func slackTableText(t Table) (string, int) {
	var b strings.Builder
	if t.Title != "" {
		fmt.Fprintf(&b, "*%s*\n", t.Title)
	}

	shown := 0
	for _, row := range t.Rows {
		if shown >= slackTableRowCap {
			break
		}
		line := slackTableRowText(t, row)
		if line == "" {
			continue
		}
		b.WriteString(line)
		b.WriteString("\n")
		shown++
	}

	omitted := 0
	if len(t.Rows) > slackTableRowCap {
		omitted = len(t.Rows) - slackTableRowCap
	}
	return truncateSlackRunes(strings.TrimRight(b.String(), "\n"), slackTextMaxChars), omitted
}

// slackTableRowText renders one row as "• cell0 — Header: value · Header:
// value", the same generic Cells/Headers walk as writeMarkdownTree, except a
// single-cell row (a section heading, e.g. a Terraform module name) renders
// bold instead of bulleted — mirroring writeHTMLTable's row-heading case.
func slackTableRowText(t Table, row Row) string {
	if len(row.Cells) == 0 {
		return ""
	}
	if len(row.Cells) == 1 && len(t.Headers) > 1 {
		return fmt.Sprintf("*%s*", row.Cells[0])
	}

	line := "• " + slackSeverityEmoji(t, row) + row.Cells[0]

	parts := make([]string, 0, len(row.Cells)-1)
	for i := 1; i < len(row.Cells) && i < len(t.Headers); i++ {
		value := strings.TrimSpace(row.Cells[i])
		if value == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %s%s", t.Headers[i], slackDeltaEmoji(value), value))
	}
	if len(parts) > 0 {
		line += " — " + strings.Join(parts, " · ")
	}
	return line
}

// slackDeltaEmoji flags a cell that looks like a signed cost delta — same
// string-shape sniffing as deltaCellClass, just an emoji instead of a CSS
// class, so this file doesn't need to know about pkg/tree's delta types.
func slackDeltaEmoji(cell string) string {
	trimmed := strings.TrimSpace(cell)
	switch {
	case strings.HasPrefix(trimmed, "+$"), strings.Contains(trimmed, "▲"):
		return "🔺 "
	case strings.HasPrefix(trimmed, "-$"), strings.Contains(trimmed, "▼"):
		return "🟢 "
	default:
		return ""
	}
}

// slackSeverityEmoji flags a Policy Violations row the same way
// severityRowClass does for HTML — identified generically by the table's
// first header being "Severity", so this file still doesn't need to import
// pkg/policy.
func slackSeverityEmoji(t Table, row Row) string {
	if len(t.Headers) == 0 || t.Headers[0] != "Severity" || len(row.Cells) == 0 {
		return ""
	}
	switch strings.ToUpper(strings.TrimSpace(row.Cells[0])) {
	case "CRITICAL":
		return "🔴 "
	case "HIGH":
		return "🟠 "
	case "MEDIUM":
		return "🟡 "
	case "LOW":
		return "⚪ "
	default:
		return ""
	}
}

func truncateSlackRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return "…"
	}
	return string(r[:max-1]) + "…"
}

// slackDate renders t with Slack's date token, so each reader sees it in
// their own time zone; the fallback text (older clients, notifications)
// is the UTC time, labeled as such.
func slackDate(t time.Time) string {
	return fmt.Sprintf("<!date^%d^{date_num} {time}|%s UTC>", t.Unix(), t.UTC().Format("2006-01-02 3:04 PM"))
}
