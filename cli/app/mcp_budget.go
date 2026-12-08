package app

import (
	"fmt"
	"math"

	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// The MCP tools take the same two budget caps as the CLI (pkg/budget), so
// an assistant writing infrastructure code learns whether it fits the
// user's budget, and how much room is left, before a pull request's CI
// gate does. Same plan split as the CLI: the total cap on every plan, the
// per-change cap on Roots.

// mcpBudgetCaps are the caps one tool call asked for.
type mcpBudgetCaps struct {
	total       *float64
	increase    budget.Increase
	increaseSet bool
	// increaseEnforced reports whether the linked edition enforces the
	// per-change cap (Roots); a field so tests can stand in for it.
	increaseEnforced func() bool
}

// parseMCPBudgetCaps validates the caps before any infrastructure is
// loaded, so a bad value fails fast instead of after a terraform plan.
func parseMCPBudgetCaps(maxMonthlyCost *float64, maxMonthlyIncrease string) (mcpBudgetCaps, error) {
	caps := mcpBudgetCaps{increaseEnforced: edition.Current().Governance().IncreaseCap}
	if maxMonthlyCost != nil {
		v := *maxMonthlyCost
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return caps, fmt.Errorf("max_monthly_cost must be a non-negative dollar amount, got %v", v)
		}
		caps.total = &v
	}
	if maxMonthlyIncrease != "" {
		inc, err := budget.ParseIncrease(maxMonthlyIncrease)
		if err != nil {
			return caps, fmt.Errorf("max_monthly_increase must be a non-negative dollar amount (e.g. \"200\") or percentage (e.g. \"15%%\"), got %q", maxMonthlyIncrease)
		}
		caps.increase, caps.increaseSet = inc, true
	}
	return caps, nil
}

// check returns the lines to add to the tool's summary (whether each cap
// holds and the room left) and the violations for the report. base is the
// "before" side of a comparison, nil for a single estimate.
func (c mcpBudgetCaps) check(base *budget.Totals, current budget.Totals) (lines []string, violations []policy.Violation) {
	if c.total != nil {
		limit := *c.total
		v := budget.CheckTotal(limit, current)
		if v != nil {
			violations = append(violations, *v)
			lines = append(lines, fmt.Sprintf("OVER BUDGET: the total $%.2f/month is over the $%.2f/month budget by $%.2f/month.%s",
				mcpCents(current.Monthly), mcpCents(limit), mcpCents(current.Monthly-limit), mcpUnpricedNote(current.SomeUnpriced)))
		} else {
			lines = append(lines, fmt.Sprintf("Within budget: the total $%.2f/month fits the $%.2f/month budget, $%.2f/month left.%s",
				mcpCents(current.Monthly), mcpCents(limit), mcpCents(math.Max(0, limit-current.Monthly)), mcpUnpricedNote(current.SomeUnpriced)))
		}
	}
	if c.increaseSet && base != nil {
		lines, violations = c.checkIncrease(*base, current, lines, violations)
	}
	return lines, violations
}

func (c mcpBudgetCaps) checkIncrease(base, current budget.Totals, lines []string, violations []policy.Violation) ([]string, []policy.Violation) {
	if !c.increaseEnforced() {
		return append(lines, fmt.Sprintf("max_monthly_increase was not checked: a budget per change requires CloudCostTree Roots (%s).", edition.RootsURL)), violations
	}
	added := current.Monthly - base.Monthly
	unpriced := mcpUnpricedNote(base.SomeUnpriced || current.SomeUnpriced)
	if added <= 0.005 {
		return append(lines, fmt.Sprintf("Within the budget per change: this change adds nothing (%s/month).", formatSignedDollars(added))), violations
	}
	v, note := budget.CheckIncrease(c.increase, base, current)
	if note != "" {
		return append(lines, "max_monthly_increase was not checked: the baseline costs $0/month, so there is nothing to take a percentage of. Pass a dollar amount (e.g. \"200\") for a new infrastructure."), violations
	}
	allowed := c.increase.Value
	limit := fmt.Sprintf("the $%.2f/month allowed", mcpCents(allowed))
	if c.increase.Percent {
		allowed = base.Monthly * c.increase.Value / 100
		limit = fmt.Sprintf("the $%.2f/month allowed (%s of the $%.2f/month baseline)", mcpCents(allowed), c.increase, mcpCents(base.Monthly))
	}
	if v != nil {
		violations = append(violations, *v)
		return append(lines, fmt.Sprintf("OVER BUDGET for this change: it adds $%.2f/month, $%.2f/month over %s.%s",
			mcpCents(added), mcpCents(added-allowed), limit, unpriced)), violations
	}
	return append(lines, fmt.Sprintf("Within the budget per change: this change adds $%.2f/month of %s, $%.2f/month left.%s",
		mcpCents(added), limit, mcpCents(math.Max(0, allowed-added)), unpriced)), violations
}

func mcpUnpricedNote(someUnpriced bool) string {
	if someUnpriced {
		return " Resources that couldn't be priced aren't included in this total."
	}
	return ""
}
