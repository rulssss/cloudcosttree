package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
)

func TestRenderFinOpsRecommendationsWithEntries(t *testing.T) {
	sel := finops.Selection{
		Entries: []finops.Recommendation{
			{Resource: "web [EC2 t3.medium]", Message: "Switch to a Reserved Instance.", EstimatedSavings: 12.5, Category: finops.CategoryCost},
		},
		Total: 12.5,
	}

	var out string
	var printed bool
	out = captureRender(func(w *bytes.Buffer) { printed = RenderFinOpsRecommendations(w, sel) })
	if !printed {
		t.Fatal("expected RenderFinOpsRecommendations to return true when there are entries")
	}
	for _, want := range []string{"web", "Reserved Instance", "$12.50"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderFinOpsRecommendationsShowsAddressableShare(t *testing.T) {
	sel := finops.Selection{
		Entries:      []finops.Recommendation{{Resource: "web [EC2]", Message: "x", EstimatedSavings: 40, Category: finops.CategoryCost}},
		Total:        40,
		MonthlyTotal: 200,
	}
	out := captureRender(func(w *bytes.Buffer) { RenderFinOpsRecommendations(w, sel) })
	if !strings.Contains(out, "~20% of the ~$200.00/month estimate is addressable") {
		t.Errorf("expected the addressable-share line, got:\n%s", out)
	}

	sel.MonthlyTotal = 0
	out = captureRender(func(w *bytes.Buffer) { RenderFinOpsRecommendations(w, sel) })
	if strings.Contains(out, "is addressable") {
		t.Errorf("expected no share line when MonthlyTotal is 0, got:\n%s", out)
	}
}

func TestSelectionAddressableSharePercent(t *testing.T) {
	cases := []struct {
		total, monthlyTotal, want float64
	}{
		{50, 200, 25},
		{0, 200, 0},
		{50, 0, 0},
		{300, 200, 100},
	}
	for _, c := range cases {
		got := finops.Selection{Total: c.total, MonthlyTotal: c.monthlyTotal}.AddressableSharePercent()
		if got != c.want {
			t.Errorf("AddressableSharePercent(total=%v, monthlyTotal=%v) = %v, want %v", c.total, c.monthlyTotal, got, c.want)
		}
	}
}

func TestRenderFinOpsRecommendationsFallback(t *testing.T) {
	sel := finops.Selection{Fallback: true, GovernanceNudge: []string{"Tag every resource with an owner."}}

	var printed bool
	out := captureRender(func(w *bytes.Buffer) { printed = RenderFinOpsRecommendations(w, sel) })
	if !printed {
		t.Fatal("expected RenderFinOpsRecommendations to return true for a fallback with a governance nudge")
	}
	if !strings.Contains(out, "Tag every resource with an owner.") {
		t.Errorf("expected the governance nudge in output, got:\n%s", out)
	}
}

func TestRenderFinOpsRecommendationsEmptyPrintsNothing(t *testing.T) {
	var printed bool
	out := captureRender(func(w *bytes.Buffer) { printed = RenderFinOpsRecommendations(w, finops.Selection{}) })
	if printed {
		t.Error("expected false for a totally empty selection")
	}
	if out != "" {
		t.Errorf("expected no output for a totally empty selection, got:\n%s", out)
	}
}
