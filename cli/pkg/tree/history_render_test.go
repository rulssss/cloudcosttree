package tree

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/history"
)

func TestRenderHistoryListEmpty(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) { RenderHistoryList(w, nil) })
	if !strings.Contains(out, "No snapshots saved yet") {
		t.Errorf("expected the empty-state message, got:\n%s", out)
	}
}

func TestRenderHistoryListWithSnapshots(t *testing.T) {
	snapshots := []history.Snapshot{
		{Name: "baseline", SavedAt: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), TotalMonthly: 150, ResourceCount: 3},
	}
	out := captureRender(func(w *bytes.Buffer) { RenderHistoryList(w, snapshots) })
	for _, want := range []string{"baseline", "2026-01-01 12:00", "$150.00", "3 resources"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestSparklineFlatSeriesIsMiddleHeight(t *testing.T) {
	out := sparkline([]float64{100, 100, 100})
	want := string(sparklineBlocks[len(sparklineBlocks)/2])
	for _, r := range out {
		if string(r) != want {
			t.Errorf("sparkline(flat) = %q, want every glyph to be %q", out, want)
		}
	}
}

func TestSparklineRisingSeriesEndsHighest(t *testing.T) {
	out := []rune(sparkline([]float64{100, 150, 200}))
	if len(out) != 3 {
		t.Fatalf("sparkline returned %d glyphs, want 3", len(out))
	}
	if out[0] != sparklineBlocks[0] {
		t.Errorf("first glyph = %q, want the lowest block %q", string(out[0]), string(sparklineBlocks[0]))
	}
	if out[2] != sparklineBlocks[len(sparklineBlocks)-1] {
		t.Errorf("last glyph = %q, want the highest block %q", string(out[2]), string(sparklineBlocks[len(sparklineBlocks)-1]))
	}
}

func TestRenderHistoryTrendEmpty(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) { RenderHistoryTrend(w, nil, 0) })
	if !strings.Contains(out, "No snapshots saved yet") {
		t.Errorf("expected the empty-state message, got:\n%s", out)
	}
}

func TestRenderHistoryTrendSingleSnapshot(t *testing.T) {
	snapshots := []history.Snapshot{
		{Name: "only", SavedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), TotalMonthly: 100},
	}
	out := captureRender(func(w *bytes.Buffer) { RenderHistoryTrend(w, snapshots, 0) })
	if !strings.Contains(out, "need at least 2") {
		t.Errorf("expected a need-at-least-2-snapshots note, got:\n%s", out)
	}
}

func TestRenderHistoryTrendWithSnapshots(t *testing.T) {
	// history.List() returns newest-first; RenderHistoryTrend must read
	// this chronologically (oldest -> newest) rather than as-given.
	snapshots := []history.Snapshot{
		{Name: "newest", SavedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), TotalMonthly: 200, ScoreNumeric: 60, ScoreGrade: "C"},
		{Name: "oldest", SavedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), TotalMonthly: 100, ScoreNumeric: 90, ScoreGrade: "A"},
	}
	out := captureRender(func(w *bytes.Buffer) { RenderHistoryTrend(w, snapshots, 0) })
	for _, want := range []string{"$100.00/month -> $200.00/month", "+$100.00", "+100.0%", "90/A -> 60/C"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderHistoryTrendRespectsLimit(t *testing.T) {
	snapshots := []history.Snapshot{
		{Name: "third", SavedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), TotalMonthly: 300},
		{Name: "second", SavedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), TotalMonthly: 200},
		{Name: "first", SavedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), TotalMonthly: 100},
	}
	out := captureRender(func(w *bytes.Buffer) { RenderHistoryTrend(w, snapshots, 2) })
	if !strings.Contains(out, "last 2 of 3 snapshots") {
		t.Errorf("expected the header to note the applied limit, got:\n%s", out)
	}
	// With -last 2, only "second" and "third" should be considered — the
	// trend line should read $200 -> $300, not $100 -> $300.
	if !strings.Contains(out, "$200.00/month -> $300.00/month") {
		t.Errorf("expected the trend to only cover the last 2 snapshots, got:\n%s", out)
	}
}

func TestRenderHistoryCompare(t *testing.T) {
	a := history.Snapshot{Name: "before", SavedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	b := history.Snapshot{Name: "after", SavedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)}
	result := history.CompareResult{
		TotalBefore: 100,
		TotalAfter:  150,
		TotalDelta:  50,
		Added:       []history.ResourceDelta{{Path: "web", Type: "ec2", Delta: 30}},
		Removed:     []history.ResourceDelta{{Path: "cache", Type: "elasticache", Delta: -20}},
		Changed:     []history.ResourceDelta{{Path: "db", Type: "rds", Delta: 40}},
	}

	out := captureRender(func(w *bytes.Buffer) { RenderHistoryCompare(w, a, b, result) })
	for _, want := range []string{"before", "after", "web", "cache", "db"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderHistoryCompareByTag(t *testing.T) {
	a := history.Snapshot{Name: "before", SavedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	b := history.Snapshot{Name: "after", SavedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)}
	result := history.TagGroupCompareResult{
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

	out := captureRender(func(w *bytes.Buffer) { RenderHistoryCompareByTag(w, a, b, result) })
	for _, want := range []string{"team", "payments", "platform", "web", "new-svc", "old-svc", "db"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderHistoryCompareByTagUntaggedGroup(t *testing.T) {
	a := history.Snapshot{Name: "before"}
	b := history.Snapshot{Name: "after"}
	result := history.TagGroupCompareResult{
		TagKey: "team",
		Groups: []history.TagGroupTotal{{Group: history.MissingTagLabel, Before: 20, After: 20, Delta: 0}},
	}

	out := captureRender(func(w *bytes.Buffer) { RenderHistoryCompareByTag(w, a, b, result) })
	if !strings.Contains(out, "(untagged)") {
		t.Errorf("expected output to render the literal untagged label, got:\n%s", out)
	}
}
