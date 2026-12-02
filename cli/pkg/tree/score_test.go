package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/score"
)

func TestRenderCostScoreWithNoBreakdown(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) { RenderCostScore(w, score.Score{Numeric: 100, Grade: "A"}) })
	if !strings.Contains(out, "COST SCORE: A (100/100)") {
		t.Errorf("expected the score banner, got:\n%s", out)
	}
	if strings.Contains(out, "  -") || strings.Contains(out, "findings") {
		t.Errorf("expected no breakdown lines for an empty Breakdown, got:\n%s", out)
	}
}

func TestRenderCostScoreWithBreakdown(t *testing.T) {
	sc := score.Score{
		Numeric: 58,
		Grade:   "F",
		Breakdown: []score.BreakdownEntry{
			{Label: "FinOps cost findings", Points: 42, Count: 7},
			{Label: "Policy violations", Points: 8, Count: 1},
		},
	}
	out := captureRender(func(w *bytes.Buffer) { RenderCostScore(w, sc) })

	for _, want := range []string{
		"COST SCORE: F (58/100)",
		"-42  FinOps cost findings (7)",
		"-8  Policy violations (1)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}
