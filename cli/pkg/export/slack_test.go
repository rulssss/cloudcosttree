package export

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestParseFormatSlack(t *testing.T) {
	f, err := ParseFormat("slack")
	if err != nil {
		t.Fatalf("ParseFormat(\"slack\"): %v", err)
	}
	if f != FormatSlack {
		t.Errorf("ParseFormat(\"slack\") = %q, want %q", f, FormatSlack)
	}
}

func TestExtensionSlack(t *testing.T) {
	if got := Extension(FormatSlack); got != ".json" {
		t.Errorf("Extension(FormatSlack) = %q, want %q", got, ".json")
	}
}

// TestRenderSlackProducesValidBlockKit confirms the payload is valid JSON
// shaped like a Slack Incoming Webhook body (a "text" fallback plus a
// "blocks" array), and that the document's title/summary actually make it
// into the payload rather than being silently dropped.
func TestRenderSlackProducesValidBlockKit(t *testing.T) {
	doc := Document{
		Title:       "CloudCostTree Report",
		GeneratedAt: time.Date(2026, 7, 27, 10, 0, 0, 0, time.UTC),
		Summary:     []KV{{Key: "Total", Value: "$842.13/mo"}},
	}

	var buf strings.Builder
	if err := renderSlack(doc, &buf); err != nil {
		t.Fatalf("renderSlack: %v", err)
	}

	var payload struct {
		Text   string           `json:"text"`
		Blocks []map[string]any `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(buf.String()), &payload); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, buf.String())
	}

	if !strings.Contains(payload.Text, doc.Title) {
		t.Errorf("fallback text %q does not mention title %q", payload.Text, doc.Title)
	}
	if len(payload.Blocks) == 0 {
		t.Fatal("expected at least one block")
	}

	header := payload.Blocks[0]
	if header["type"] != "header" {
		t.Fatalf("first block type = %v, want %q", header["type"], "header")
	}
	headerText, _ := header["text"].(map[string]any)
	if headerText["text"] != doc.Title {
		t.Errorf("header text = %v, want %q", headerText["text"], doc.Title)
	}

	foundSummary := false
	for _, b := range payload.Blocks {
		fields, ok := b["fields"].([]any)
		if !ok {
			continue
		}
		for _, f := range fields {
			field, _ := f.(map[string]any)
			if text, _ := field["text"].(string); strings.Contains(text, "$842.13/mo") {
				foundSummary = true
			}
		}
	}
	if !foundSummary {
		t.Error("summary KV \"$842.13/mo\" not found in any fields block")
	}
}

// TestRenderSlackTruncatesLongTable confirms a table past slackTableRowCap
// rows gets capped rather than blowing past Slack's block/text limits, with
// a note saying how many rows were left out.
func TestRenderSlackTruncatesLongTable(t *testing.T) {
	rows := make([]Row, 0, slackTableRowCap+5)
	for i := 0; i < slackTableRowCap+5; i++ {
		rows = append(rows, Row{Cells: []string{fmt.Sprintf("resource-%d", i), "+$10.00/mo"}})
	}
	doc := Document{
		Title:       "Drift Report",
		GeneratedAt: time.Now(),
		Tables: []Table{
			{Title: "Changed", Headers: []string{"Resource", "Δ Monthly"}, Rows: rows},
		},
	}

	var buf strings.Builder
	if err := renderSlack(doc, &buf); err != nil {
		t.Fatalf("renderSlack: %v", err)
	}

	var payload struct {
		Blocks []map[string]any `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(buf.String()), &payload); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}

	joined := buf.String()
	wantNote := "…and 5 more row(s)"
	if !strings.Contains(joined, wantNote) {
		t.Errorf("expected truncation note %q in output, got:\n%s", wantNote, joined)
	}

	for _, b := range payload.Blocks {
		text, ok := b["text"].(map[string]any)
		if !ok {
			continue
		}
		s, _ := text["text"].(string)
		if strings.Count(s, "resource-") > slackTableRowCap {
			t.Errorf("section text lists more than %d rows: %s", slackTableRowCap, s)
		}
	}
}

func TestSlackDateIsLocalizedWithUTCFallback(t *testing.T) {
	got := slackDate(time.Date(2026, 12, 15, 14, 31, 0, 0, time.UTC))
	if got != "<!date^1797345060^{date_num} {time}|2026-12-15 2:31 PM UTC>" {
		t.Errorf("slackDate = %q", got)
	}
}
