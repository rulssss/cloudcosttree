package score

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

func TestCompute_EmptyInfraScoresPerfect(t *testing.T) {
	got := Compute(nil, nil, 0)
	if got.Numeric != 100 || got.Grade != "A" {
		t.Fatalf("empty infra: got %+v, want {100 A}", got)
	}
}

func TestCompute_ResourceCountFlooredAtOne(t *testing.T) {
	// resourceCount 0 and 1 must behave identically (both floored to 1),
	// not panic or divide by zero.
	recs := []finops.Recommendation{{Severity: "high"}}
	zero := Compute(recs, nil, 0)
	one := Compute(recs, nil, 1)
	if zero.Numeric != one.Numeric || zero.Grade != one.Grade {
		t.Fatalf("resourceCount 0 vs 1: got %+v vs %+v, want equal Numeric/Grade", zero, one)
	}
}

func TestCompute_ViolationStrictlyLowersScore(t *testing.T) {
	base := Compute(nil, nil, 10)
	withViolation := Compute(nil, []policy.Violation{
		{Policy: policy.Policy{Severity: policy.SeverityCritical}},
	}, 10)

	if withViolation.Numeric >= base.Numeric {
		t.Fatalf("adding a critical violation didn't lower the score: base=%d, withViolation=%d", base.Numeric, withViolation.Numeric)
	}
}

func TestCompute_RecommendationStrictlyLowersScore(t *testing.T) {
	base := Compute(nil, nil, 10)
	withRec := Compute([]finops.Recommendation{{Severity: "high"}}, nil, 10)

	if withRec.Numeric >= base.Numeric {
		t.Fatalf("adding a high-severity recommendation didn't lower the score: base=%d, withRec=%d", base.Numeric, withRec.Numeric)
	}
}

func TestCompute_NormalizesByResourceCount(t *testing.T) {
	// The same absolute finding count spread over more resources should
	// score at least as well — normalization must actually normalize.
	violations := []policy.Violation{
		{Policy: policy.Policy{Severity: policy.SeverityHigh}},
		{Policy: policy.Policy{Severity: policy.SeverityHigh}},
	}
	small := Compute(nil, violations, 2)
	large := Compute(nil, violations, 200)

	if large.Numeric < small.Numeric {
		t.Fatalf("larger stack scored worse for the same absolute findings: small(2 resources)=%d, large(200 resources)=%d", small.Numeric, large.Numeric)
	}
}

func TestCompute_SeverityOrdering(t *testing.T) {
	// Higher severity should never score better than lower severity, all
	// else equal.
	severities := []string{policy.SeverityLow, policy.SeverityMedium, policy.SeverityHigh, policy.SeverityCritical}
	prev := 101
	for _, sev := range severities {
		got := Compute(nil, []policy.Violation{{Policy: policy.Policy{Severity: sev}}}, 5)
		if got.Numeric > prev {
			t.Fatalf("severity %q scored %d, which is higher than a lower severity's %d", sev, got.Numeric, prev)
		}
		prev = got.Numeric
	}
}

func TestCompute_NeverNegativeOrOverHundred(t *testing.T) {
	var many []policy.Violation
	for i := 0; i < 100; i++ {
		many = append(many, policy.Violation{Policy: policy.Policy{Severity: policy.SeverityCritical}})
	}
	got := Compute(nil, many, 1)
	if got.Numeric < 0 || got.Numeric > 100 {
		t.Fatalf("score out of bounds: %d", got.Numeric)
	}
	if got.Grade != "F" {
		t.Fatalf("heavily-violated single-resource stack should grade F, got %s", got.Grade)
	}
}

func TestGradeFor_Bands(t *testing.T) {
	cases := []struct {
		numeric float64
		want    string
	}{
		{100, "A"}, {90, "A"}, {89.9, "B"},
		{80, "B"}, {79.9, "C"},
		{70, "C"}, {69.9, "D"},
		{60, "D"}, {59.9, "F"},
		{0, "F"},
	}
	for _, c := range cases {
		if got := gradeFor(c.numeric); got != c.want {
			t.Errorf("gradeFor(%v) = %q, want %q", c.numeric, got, c.want)
		}
	}
}

func TestCompute_BreakdownCostOnly(t *testing.T) {
	recs := []finops.Recommendation{
		{Severity: "high", Category: finops.CategoryCost},
		{Severity: "medium", Category: finops.CategoryCost},
	}
	got := Compute(recs, nil, 10)

	if len(got.Breakdown) != 1 {
		t.Fatalf("Breakdown = %+v, want exactly 1 entry", got.Breakdown)
	}
	entry := got.Breakdown[0]
	if entry.Label != "FinOps cost findings" || entry.Count != 2 || entry.Points <= 0 {
		t.Fatalf("Breakdown[0] = %+v, want label %q, count 2, positive points", entry, "FinOps cost findings")
	}
}

func TestCompute_BreakdownGovernanceOnly(t *testing.T) {
	recs := []finops.Recommendation{{Severity: "low", Category: finops.CategoryGovernance}}
	got := Compute(recs, nil, 10)

	if len(got.Breakdown) != 1 {
		t.Fatalf("Breakdown = %+v, want exactly 1 entry", got.Breakdown)
	}
	entry := got.Breakdown[0]
	if entry.Label != "FinOps governance findings" || entry.Count != 1 {
		t.Fatalf("Breakdown[0] = %+v, want label %q, count 1", entry, "FinOps governance findings")
	}
}

func TestCompute_BreakdownPolicyOnly(t *testing.T) {
	violations := []policy.Violation{{Policy: policy.Policy{Severity: policy.SeverityCritical}}}
	got := Compute(nil, violations, 10)

	if len(got.Breakdown) != 1 {
		t.Fatalf("Breakdown = %+v, want exactly 1 entry", got.Breakdown)
	}
	entry := got.Breakdown[0]
	if entry.Label != "Policy violations" || entry.Count != 1 {
		t.Fatalf("Breakdown[0] = %+v, want label %q, count 1", entry, "Policy violations")
	}
}

func TestCompute_BreakdownMixSumsCloseToTotalDeduction(t *testing.T) {
	recs := []finops.Recommendation{
		{Severity: "high", Category: finops.CategoryCost},
		{Severity: "low", Category: finops.CategoryGovernance},
	}
	violations := []policy.Violation{{Policy: policy.Policy{Severity: policy.SeverityMedium}}}
	got := Compute(recs, violations, 10)

	if len(got.Breakdown) != 3 {
		t.Fatalf("Breakdown = %+v, want 3 entries (cost, governance, policy)", got.Breakdown)
	}

	var summedPoints int
	for _, e := range got.Breakdown {
		summedPoints += e.Points
	}
	totalDeduction := 100 - got.Numeric
	diff := summedPoints - totalDeduction
	if diff < -1 || diff > 1 {
		t.Fatalf("breakdown points sum to %d, total deduction is %d, want within ±1 (independent per-bucket rounding)", summedPoints, totalDeduction)
	}
}

func TestCompute_BreakdownEmptyWhenNoFindings(t *testing.T) {
	got := Compute(nil, nil, 10)
	if len(got.Breakdown) != 0 {
		t.Fatalf("Breakdown = %+v, want empty for a clean infrastructure", got.Breakdown)
	}
}
