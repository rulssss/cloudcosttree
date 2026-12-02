package tree

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/history"
)

func sampleCompareInputs() (history.Snapshot, history.Snapshot, history.CompareResult) {
	a := history.Snapshot{Name: "before", SavedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	b := history.Snapshot{Name: "after", SavedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)}
	result := history.CompareResult{
		TotalBefore: 100, TotalAfter: 150, TotalDelta: 50,
		ByType:  []history.TypeDelta{{Type: "ec2", Before: 60, After: 90, Delta: 30}},
		Added:   []history.ResourceDelta{{Path: "web", Type: "ec2", Delta: 30}},
		Removed: []history.ResourceDelta{{Path: "cache", Type: "elasticache", Delta: -20}},
		Changed: []history.ResourceDelta{{Path: "db", Type: "rds", Delta: 40, Cause: "config"}},
	}
	return a, b, result
}

// TestBuildHistoryCompareDocumentHasCSV guards the regression fixed alongside
// the by-tag work: `history compare` used to build a Document with no CSV
// block at all, so `--export csv` errored with "no structured CSV
// representation".
func TestBuildHistoryCompareDocumentHasCSV(t *testing.T) {
	a, b, result := sampleCompareInputs()
	doc := BuildHistoryCompareDocument(a, b, result, nil)

	if len(doc.CSV) == 0 {
		t.Fatal("BuildHistoryCompareDocument produced no CSV tables")
	}

	var buf bytes.Buffer
	if err := export.Render(doc, export.FormatCSV, &buf); err != nil {
		t.Fatalf("Render(csv): %v", err)
	}
	out := buf.String()
	for _, want := range []string{"Cost by Type", "ec2", "Resource Changes", "web", "db", "config"} {
		if !strings.Contains(out, want) {
			t.Errorf("csv export missing %q, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "$") {
		t.Errorf("csv export should carry plain numeric cells, not $-formatted, got:\n%s", out)
	}
}

func sampleByTag() *history.TagGroupCompareResult {
	return &history.TagGroupCompareResult{
		TagKey: "team",
		Groups: []history.TagGroupTotal{
			{Group: "payments", Before: 600, After: 420, Delta: -180},
			{Group: "platform", Before: 300, After: 480, Delta: 180},
		},
		Moved:   []history.TagGroupMove{{Path: "web", Type: "ec2", FromGroup: "payments", ToGroup: "platform", BeforeMonthly: 60, AfterMonthly: 60}},
		Added:   []history.TagGroupResourceDelta{{Path: "new-svc", Type: "lambda_function", Group: "platform", Delta: 100}},
		Removed: []history.TagGroupResourceDelta{{Path: "old-svc", Type: "s3", Group: "payments", Delta: -40}},
		Changed: []history.TagGroupResourceDelta{{Path: "db", Type: "rds", Group: "payments", Delta: 30, Cause: "config"}},
	}
}

func TestBuildHistoryCompareDocumentByTagTables(t *testing.T) {
	a, b, result := sampleCompareInputs()
	doc := BuildHistoryCompareDocument(a, b, result, sampleByTag())

	var titles []string
	for _, tbl := range doc.Tables {
		titles = append(titles, tbl.Title)
	}
	joined := strings.Join(titles, "|")
	if !strings.Contains(joined, "Cost Allocation by Tag: team") {
		t.Errorf("expected a tag-allocation table, got tables: %v", titles)
	}
	if !strings.Contains(joined, "Tag Group Changes") {
		t.Errorf("expected a tag-group-changes table, got tables: %v", titles)
	}

	var csvTitles []string
	for _, tbl := range doc.CSV {
		csvTitles = append(csvTitles, tbl.Title)
	}
	csvJoined := strings.Join(csvTitles, "|")
	if !strings.Contains(csvJoined, "Cost Allocation by Tag: team") || !strings.Contains(csvJoined, "Tag Group Changes") {
		t.Errorf("expected by-tag CSV tables, got: %v", csvTitles)
	}
}

func TestBuildHistoryCompareDocumentByTagRendersEveryFormat(t *testing.T) {
	a, b, result := sampleCompareInputs()
	doc := BuildHistoryCompareDocument(a, b, result, sampleByTag())

	cases := map[export.Format][]string{
		export.FormatMarkdown:  {"Cost Allocation by Tag: team", "payments", "platform", "Tag Group Changes", "Moved", "new-svc"},
		export.FormatHTML:      {"Cost Allocation by Tag: team", "payments", "platform", "new-svc"},
		export.FormatPRComment: {"Cost Allocation by Tag: team", "payments", "new-svc"},
		export.FormatCSV:       {"Cost Allocation by Tag: team", "payments", "420.00", "Tag Group Changes", "payments -> platform", "new-svc"},
		export.FormatJSON:      {"by_tag", "team", "payments"},
	}
	for format, wants := range cases {
		t.Run(string(format), func(t *testing.T) {
			var buf bytes.Buffer
			if err := export.Render(doc, format, &buf); err != nil {
				t.Fatalf("Render(%s): %v", format, err)
			}
			out := buf.String()
			for _, want := range wants {
				if !strings.Contains(out, want) {
					t.Errorf("Render(%s) missing %q, got:\n%s", format, want, out)
				}
			}
		})
	}
}

// A --group-by-tag result with only group totals (no moves/adds/removes/
// changes) should not emit an empty "Tag Group Changes" section.
func TestBuildHistoryCompareDocumentByTagNoChangesOmitsChangeTable(t *testing.T) {
	a, b, result := sampleCompareInputs()
	byTag := &history.TagGroupCompareResult{
		TagKey: "team",
		Groups: []history.TagGroupTotal{{Group: "payments", Before: 100, After: 100, Delta: 0}},
	}
	doc := BuildHistoryCompareDocument(a, b, result, byTag)

	for _, tbl := range doc.Tables {
		if tbl.Title == "Tag Group Changes" {
			t.Errorf("did not expect a Tag Group Changes table when nothing moved/changed")
		}
	}
	for _, tbl := range doc.CSV {
		if tbl.Title == "Tag Group Changes" {
			t.Errorf("did not expect a Tag Group Changes CSV table when nothing moved/changed")
		}
	}
}
