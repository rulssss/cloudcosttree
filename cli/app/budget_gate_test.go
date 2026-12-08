package app

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// The open-source edition is the one linked into this package's tests.

func TestBudgetTotalCapEnforcedWithoutRoots(t *testing.T) {
	cfg := cliConfig{maxMonthlyCost: 100, maxMonthlyCostSet: true}
	v := budgetViolations(cfg, budget.Totals{Monthly: 150}, nil)
	if len(v) != 1 || v[0].Policy.Name != budget.TotalPolicyName || !v[0].Blocking() {
		t.Fatalf("violations = %+v, want one blocking max-monthly-cost (the total cap is free)", v)
	}
	if v := budgetViolations(cfg, budget.Totals{Monthly: 100}, nil); len(v) != 0 {
		t.Errorf("at the limit: %+v, want none", v)
	}
	if v := budgetViolations(cliConfig{}, budget.Totals{Monthly: 1e9}, nil); len(v) != 0 {
		t.Errorf("flag not set: %+v, want none", v)
	}
}

func TestBudgetIncreaseCapNotEnforcedWithoutRoots(t *testing.T) {
	cfg := cliConfig{maxMonthlyIncrease: budget.Increase{Value: 10}, maxMonthlyIncreaseSet: true}
	base := &diffBase{totals: budget.Totals{Monthly: 100}}
	if v := budgetViolations(cfg, budget.Totals{Monthly: 500}, base); len(v) != 0 {
		t.Errorf("open-source edition: %+v, want none (Roots enforces the per-change cap)", v)
	}
	if v := budgetViolations(cfg, budget.Totals{Monthly: 500}, nil); len(v) != 0 {
		t.Errorf("no baseline: %+v, want none", v)
	}
}

func TestReportGatesAddsTotalCapToPolicies(t *testing.T) {
	infra := model.Infrastructure{Name: "t", Region: "us-east-1"}
	cfg := cliConfig{maxMonthlyCost: 1, maxMonthlyCostSet: true, policiesPath: ""}
	t.Chdir(t.TempDir()) // no ./policies.yaml
	v, blocking := reportGates(cfg, infra, budget.Totals{Monthly: 2}, nil, true)
	if len(v) != 1 || !blocking {
		t.Errorf("reportGates = %+v, %v; want the cap violation, blocking", v, blocking)
	}
}

func TestBudgetTotalsSeesUnpricedChildren(t *testing.T) {
	b := cost.Breakdown{Monthly: 10, Children: []cost.Breakdown{
		{Resource: model.Resource{Name: "a"}, Monthly: 10, Children: []cost.Breakdown{{Resource: model.Resource{Name: "b"}, Unavailable: true}}},
	}}
	if got := budgetTotals(b); got.Monthly != 10 || !got.SomeUnpriced {
		t.Errorf("budgetTotals = %+v, want 10 and SomeUnpriced", got)
	}
}
