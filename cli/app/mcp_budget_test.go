package app

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
)

func mcpTestCaps(t *testing.T, total *float64, increase string, roots bool) mcpBudgetCaps {
	t.Helper()
	caps, err := parseMCPBudgetCaps(total, increase)
	if err != nil {
		t.Fatalf("parseMCPBudgetCaps: %v", err)
	}
	caps.increaseEnforced = func() bool { return roots }
	return caps
}

func ptr(v float64) *float64 { return &v }

func TestMCPBudgetTotalWithinShowsRoomLeft(t *testing.T) {
	lines, vs := mcpTestCaps(t, ptr(3000), "", false).check(nil, budget.Totals{Monthly: 2850})
	if len(vs) != 0 {
		t.Fatalf("2850 under a 3000 cap must not violate: %v", vs)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "Within budget") || !strings.Contains(lines[0], "$150.00/month left") {
		t.Fatalf("lines = %q", lines)
	}
}

func TestMCPBudgetTotalOverSaysByHowMuch(t *testing.T) {
	lines, vs := mcpTestCaps(t, ptr(3000), "", false).check(nil, budget.Totals{Monthly: 3410, SomeUnpriced: true})
	if len(vs) != 1 || vs[0].Policy.Name != budget.TotalPolicyName || !vs[0].Blocking() {
		t.Fatalf("want one blocking total violation, got %v", vs)
	}
	if !strings.Contains(lines[0], "OVER BUDGET") || !strings.Contains(lines[0], "by $410.00/month") || !strings.Contains(lines[0], "couldn't be priced") {
		t.Fatalf("lines = %q", lines)
	}
}

func TestMCPBudgetIncreaseIsRootsOnly(t *testing.T) {
	base := budget.Totals{Monthly: 1000}
	lines, vs := mcpTestCaps(t, nil, "100", false).check(&base, budget.Totals{Monthly: 1500})
	if len(vs) != 0 {
		t.Fatalf("Free must not enforce the per-change cap: %v", vs)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "requires CloudCostTree Roots") {
		t.Fatalf("lines = %q", lines)
	}
}

func TestMCPBudgetIncreaseRoots(t *testing.T) {
	base := budget.Totals{Monthly: 1000}
	cases := []struct {
		name, limit string
		current     float64
		violates    bool
		want        string
	}{
		{"dollars within", "200", 1150, false, "$50.00/month left"},
		{"dollars over", "200", 1500, true, "$300.00/month over the $200.00/month allowed"},
		{"percent within", "15%", 1100, false, "of the $150.00/month allowed (15% of the $1000.00/month baseline), $50.00/month left"},
		{"percent over", "15%", 1200, true, "$50.00/month over the $150.00/month allowed"},
		{"decrease never fails", "0", 800, false, "adds nothing (-$200.00/month)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines, vs := mcpTestCaps(t, nil, tc.limit, true).check(&base, budget.Totals{Monthly: tc.current})
			if (len(vs) == 1) != tc.violates || len(vs) > 1 {
				t.Fatalf("violations = %v, want violates=%v", vs, tc.violates)
			}
			if len(lines) != 1 || !strings.Contains(lines[0], tc.want) {
				t.Fatalf("lines = %q, want it to contain %q", lines, tc.want)
			}
		})
	}
}

func TestMCPBudgetPercentOnZeroBaselineIsSkipped(t *testing.T) {
	base := budget.Totals{Monthly: 0}
	lines, vs := mcpTestCaps(t, nil, "15%", true).check(&base, budget.Totals{Monthly: 300})
	if len(vs) != 0 || len(lines) != 1 || !strings.Contains(lines[0], "baseline costs $0/month") {
		t.Fatalf("lines = %q, violations = %v", lines, vs)
	}
}

func TestMCPBudgetBothCaps(t *testing.T) {
	base := budget.Totals{Monthly: 1000}
	lines, vs := mcpTestCaps(t, ptr(1200), "10%", true).check(&base, budget.Totals{Monthly: 1300})
	if len(vs) != 2 || len(lines) != 2 {
		t.Fatalf("want both caps to fail, lines = %q, violations = %v", lines, vs)
	}
}

func TestParseMCPBudgetCapsRejectsBadValues(t *testing.T) {
	if _, err := parseMCPBudgetCaps(ptr(-1), ""); err == nil || !strings.Contains(err.Error(), "max_monthly_cost") {
		t.Errorf("negative max_monthly_cost: err = %v", err)
	}
	if _, err := parseMCPBudgetCaps(nil, "lots"); err == nil || !strings.Contains(err.Error(), "max_monthly_increase") {
		t.Errorf("bad max_monthly_increase: err = %v", err)
	}
	if _, err := parseMCPBudgetCaps(ptr(0), "$200"); err != nil {
		t.Errorf("a $0 cap and \"$200\" are valid: %v", err)
	}
}

// Through the server, the way an assistant calls it.

func TestMCPEstimateCostBudgetOver(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, isError := callMCPTool(t, session, "estimate_cost", map[string]any{"path": mcpTestFixture, "max_monthly_cost": 1})
	if isError {
		t.Fatalf("estimate_cost returned an error: %v", texts)
	}
	if !strings.Contains(texts[0], "OVER BUDGET") {
		t.Errorf("summary should flag the budget, got %q", texts[0])
	}
	if !strings.Contains(texts[1], budget.TotalPolicyName) {
		t.Errorf("the JSON report should list the cap's violation")
	}
}

func TestMCPEstimateCostWithoutBudgetUnchanged(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, _ := callMCPTool(t, session, "estimate_cost", map[string]any{"path": mcpTestFixture})
	if strings.Contains(texts[0], "budget") {
		t.Errorf("no cap asked, no budget line expected: %q", texts[0])
	}
}

func TestMCPCompareCostBudgetFree(t *testing.T) {
	session := connectMCPTestClient(t)
	base := writeMCPTestYAML(t, "t3.medium")
	cur := writeMCPTestYAML(t, "t3.large")
	texts, isError := callMCPTool(t, session, "compare_cost", map[string]any{
		"baseline_path": base, "current_path": cur, "max_monthly_cost": 10000, "max_monthly_increase": "1",
	})
	if isError {
		t.Fatalf("compare_cost returned an error: %v", texts)
	}
	if !strings.Contains(texts[0], "Within budget") || !strings.Contains(texts[0], "requires CloudCostTree Roots") {
		t.Errorf("summary = %q", texts[0])
	}
}

func TestMCPWhatIfBudgetBadValueIsToolError(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, isError := callMCPTool(t, session, "what_if", map[string]any{
		"path":                 mcpTestFixture,
		"changes":              []map[string]any{{"target": "web-server", "flags": map[string]string{"instance-type": "t3.small"}}},
		"max_monthly_increase": "ten",
	})
	if !isError || !strings.Contains(strings.Join(texts, " "), "max_monthly_increase") {
		t.Fatalf("expected a max_monthly_increase tool error, got isError=%v %v", isError, texts)
	}
}
