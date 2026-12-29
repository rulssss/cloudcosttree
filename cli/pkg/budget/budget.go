// Package budget holds CloudCostTree's two budget caps, checked against the
// cost report's own totals (the numbers the report shows, so the cap and
// the report can never disagree):
//
//   - the total cap (--max-monthly-cost): the whole infrastructure's monthly
//     cost must not exceed a limit. Enforced on every plan.
//   - the increase cap (--max-monthly-increase): a change (a diff against a
//     baseline, e.g. a pull request) must not add more than a dollar amount
//     or a percentage of the baseline per month. Whether it is enforced is
//     up to the linked edition (see pkg/edition).
//
// A cap that fails produces a blocking policy.Violation, so it reaches the
// same exit codes, PR comment, annotations and Cost Score as any policy.
package budget

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// Names of the synthetic policies a failed cap reports as.
const (
	TotalPolicyName    = "max-monthly-cost"
	IncreasePolicyName = "max-monthly-increase"
)

// Totals are the figures a cap is checked against: the report's monthly
// total, and whether some resource couldn't be priced (so the total leaves
// it out, and the message says so).
type Totals struct {
	Monthly      float64
	SomeUnpriced bool
}

// Increase is a --max-monthly-increase limit: dollars per month, or a
// percentage of the baseline's monthly cost.
type Increase struct {
	Value   float64
	Percent bool
}

// ParseIncrease reads "200", "200.50", "$200" or "15%".
func ParseIncrease(raw string) (Increase, error) {
	s := strings.TrimSpace(raw)
	percent := strings.HasSuffix(s, "%")
	s = strings.TrimSuffix(s, "%")
	if !percent {
		s = strings.TrimPrefix(s, "$")
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return Increase{}, i18n.Errorf("--max-monthly-increase must be a non-negative dollar amount (e.g. 200) or percentage (e.g. 15%%), got %q", raw)
	}
	return Increase{Value: v, Percent: percent}, nil
}

// String is the limit as a user wrote it: "$200.00/month" or "15%".
func (i Increase) String() string {
	if i.Percent {
		return strconv.FormatFloat(i.Value, 'f', -1, 64) + "%"
	}
	return i18n.N("%s/month", usd(i.Value))
}

// CheckTotal returns the violation when current's monthly total is over
// limit, nil otherwise.
func CheckTotal(limit float64, current Totals) *policy.Violation {
	if current.Monthly <= limit+0.005 {
		return nil
	}
	detail := i18n.N("Total monthly cost %s/month is over the %s/month limit (--max-monthly-cost).", usd(current.Monthly), usd(limit))
	return violation(policy.Policy{
		Name:        TotalPolicyName,
		Description: fmt.Sprintf("Total monthly cost must not exceed %s", usd(limit)),
		Condition:   fmt.Sprintf("total_monthly_cost <= %v", limit),
	}, withUnpricedNote(detail, current.SomeUnpriced))
}

// CheckIncrease returns the violation when the change from baseline to
// current adds more than limit per month, nil otherwise. A change that
// lowers the cost or keeps it never fails. note is set, and nothing is
// checked, when a percentage limit meets a $0 baseline (a brand-new
// infrastructure has no "15% of" to compare with).
func CheckIncrease(limit Increase, baseline, current Totals) (v *policy.Violation, note string) {
	added := current.Monthly - baseline.Monthly
	if limit.Percent && baseline.Monthly <= 0 {
		if added <= 0 {
			return nil, ""
		}
		return nil, i18n.N("--max-monthly-increase %s can't be checked: the baseline costs $0/month, so there is nothing to take a percentage of. Use a dollar limit (e.g. --max-monthly-increase 200) for a new infrastructure.", limit.String())
	}
	allowed := limit.Value
	if limit.Percent {
		allowed = baseline.Monthly * limit.Value / 100
	}
	if added <= allowed+0.005 {
		return nil, ""
	}

	var detail, desc, cond string
	if limit.Percent {
		pct := added / baseline.Monthly * 100
		detail = i18n.N("This change adds %s/month (+%.1f%%), over the %s limit for a single change (%s/month on a %s/month baseline).", usd(added), pct, limit.String(), usd(allowed), usd(baseline.Monthly))
		desc = fmt.Sprintf("A change must not add more than %s to the monthly cost", limit)
		cond = fmt.Sprintf("monthly_cost_increase_percent <= %v", limit.Value)
	} else {
		detail = i18n.N("This change adds %s/month, over the %s limit for a single change.", usd(added), limit.String())
		desc = fmt.Sprintf("A change must not add more than %s", limit)
		cond = fmt.Sprintf("monthly_cost_increase <= %v", limit.Value)
	}
	detail = withUnpricedNote(detail, baseline.SomeUnpriced || current.SomeUnpriced)
	return violation(policy.Policy{Name: IncreasePolicyName, Description: desc, Condition: cond}, detail), ""
}

func violation(p policy.Policy, detail string) *policy.Violation {
	p.Action = policy.ActionError
	p.Severity = policy.SeverityCritical
	p.Scope = policy.ScopeAggregate
	return &policy.Violation{
		Policy:       p,
		ResourceName: "infrastructure",
		ResourceType: "infrastructure",
		Detail:       detail,
	}
}

func withUnpricedNote(detail string, unpriced bool) string {
	if !unpriced {
		return detail
	}
	return i18n.N("%s Resources that couldn't be priced aren't included.", detail)
}

func usd(v float64) string {
	return fmt.Sprintf("$%.2f", v)
}
