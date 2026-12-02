package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestRenderCommitmentCoverageNoDataPrintsNothing(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) {
		if RenderCommitmentCoverage(w, finops.CoverageResult{}) {
			t.Error("RenderCommitmentCoverage returned true for an empty result")
		}
	})
	if out != "" {
		t.Errorf("expected no output, got:\n%s", out)
	}
}

func TestRenderCommitmentCoverageShowsListVsEffective(t *testing.T) {
	result := finops.CoverageResult{
		HasData:                     true,
		HasCoverage:                 true,
		SteadyStateListMonthly:      500,
		SteadyStateEffectiveMonthly: 380,
		Covered: []finops.CoveredResource{
			{Label: "m5.large [EC2]", Units: 4, Declared: 6, ListMonthly: 300, EffectiveMonthly: 200, Source: "Savings Plan"},
		},
		SavingsPlans: []finops.SavingsPlanInfo{
			{Type: "Compute", CommitmentMonthly: 200, Expires: "2027-03-01"},
		},
	}
	out := captureRender(func(w *bytes.Buffer) { RenderCommitmentCoverage(w, result) })

	for _, want := range []string{
		"COMMITMENT COVERAGE", "$500.00", "$380.00", "$120.00", // list / effective / saved
		"m5.large [EC2]", "list $300.00 → you pay $200.00", "Savings Plan",
		"Compute Savings Plan", "$200.00/month committed", "2027-03-01",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderCommitmentCoverageWholeStackEffectiveLine(t *testing.T) {
	result := finops.CoverageResult{
		HasData: true, HasCoverage: true,
		SteadyStateListMonthly: 300, SteadyStateEffectiveMonthly: 220, // saves 80
		WholeStackListMonthly: 500,
		Covered:               []finops.CoveredResource{{Label: "m5.large [EC2]", Units: 2, Declared: 3, ListMonthly: 300, EffectiveMonthly: 220, Source: "Reserved Instance"}},
	}
	out := captureRender(func(w *bytes.Buffer) { RenderCommitmentCoverage(w, result) })
	if !strings.Contains(out, "Whole-stack effective total:") || !strings.Contains(out, "$420.00") {
		t.Errorf("expected the whole-stack effective line ($420.00 = 500 - 80), got:\n%s", out)
	}
	if !strings.Contains(out, "list $500.00 − $80.00 commitments") {
		t.Errorf("expected the list − savings breakdown, got:\n%s", out)
	}
	if !strings.Contains(out, "stays at list price") {
		t.Errorf("expected the uncovered-stays-at-list caveat, got:\n%s", out)
	}

	result.WholeStackListMonthly = 0
	out = captureRender(func(w *bytes.Buffer) { RenderCommitmentCoverage(w, result) })
	if strings.Contains(out, "Whole-stack effective total:") {
		t.Errorf("whole-stack line printed without a tree total set:\n%s", out)
	}
}

func TestWithCommitmentCoverageAttachesJSON(t *testing.T) {
	base := BuildTreeDocument(model.Infrastructure{Name: "p", Provider: "aws"},
		cost.Breakdown{Monthly: 500, Children: []cost.Breakdown{{Resource: model.Resource{Name: "w", Type: "ec2"}, Monthly: 500}}},
		false, "main.tf", finops.Selection{}, nil, nil, true, false)

	result := finops.CoverageResult{
		HasData: true, HasCoverage: true,
		SteadyStateListMonthly: 500, SteadyStateEffectiveMonthly: 380,
		Covered:      []finops.CoveredResource{{Label: "m5.large [EC2]", Units: 4, Declared: 6, ListMonthly: 300, EffectiveMonthly: 200, Source: "Savings Plan"}},
		SavingsPlans: []finops.SavingsPlanInfo{{Type: "Compute", CommitmentMonthly: 200}},
	}
	got := WithCommitmentCoverage(base, result).JSON.(treeJSON)

	if got.PricingBasis != "list_and_effective" {
		t.Errorf("PricingBasis = %q, want list_and_effective", got.PricingBasis)
	}
	if got.CommitmentCoverage == nil {
		t.Fatal("CommitmentCoverage is nil")
	}
	if got.CommitmentCoverage.CommitmentSavingsMonthlyUSD != 120 {
		t.Errorf("savings = %v, want 120", got.CommitmentCoverage.CommitmentSavingsMonthlyUSD)
	}
	if len(got.CommitmentCoverage.Covered) != 1 || got.CommitmentCoverage.Covered[0].EffectiveMonthlyUSD != 200 {
		t.Errorf("covered JSON = %+v", got.CommitmentCoverage.Covered)
	}
	if got.MonthlyUSD != 500 {
		t.Errorf("top-level MonthlyUSD = %v, want 500 (list price, never blended)", got.MonthlyUSD)
	}
}
