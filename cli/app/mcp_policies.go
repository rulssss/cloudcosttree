package app

import (
	"fmt"

	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// checkPolicies evaluates policies_path against infra. base is the "before"
// side of a comparison (nil for a single estimate). It returns the lines for
// the summary and the violations for the report: the policies' first, then
// the ones it was given (the budget's), as the CLI orders them.
func (f mcpFiles) checkPolicies(infra model.Infrastructure, pricesPath string, base *model.Infrastructure, violations []policy.Violation) ([]string, []policy.Violation, error) {
	if f.PoliciesPath == "" {
		return nil, violations, nil
	}
	res, err := edition.Current().Governance().Check(infra, pricesPath, f.PriceOverridesPath, f.PoliciesPath, base)
	if err != nil {
		return nil, nil, fmt.Errorf("policies_path: %w", err)
	}
	if !res.Enforced {
		return []string{fmt.Sprintf("policies_path was not checked: cost and tag policies require CloudCostTree Roots (%s).", edition.RootsURL)}, violations, nil
	}
	return f.policyLines(res), append(append([]policy.Violation(nil), res.Violations...), violations...), nil
}

func (f mcpFiles) policyLines(res edition.PolicyCheck) []string {
	var lines []string
	checked := res.Policies - len(res.Skipped)
	broken, blocking := map[string]bool{}, 0
	for _, v := range res.Violations {
		broken[v.Policy.Name] = true
		if v.Blocking() {
			blocking++
		}
	}
	switch {
	case len(res.Violations) > 0:
		lines = append(lines, fmt.Sprintf("POLICY VIOLATIONS: %d, %d of them blocking (they fail the CI check). Policies broken: %d of the %d checked in %s:",
			len(res.Violations), blocking, len(broken), checked, f.PoliciesPath))
		for i, v := range res.Violations {
			if i == mcpMaxCaveats {
				lines = append(lines, fmt.Sprintf("- and %d more: policy_violations in the report", len(res.Violations)-i))
				break
			}
			lines = append(lines, policyViolationLine(v))
		}
	case checked > 0:
		lines = append(lines, fmt.Sprintf("Policies: the %d checked in %s all pass.", checked, f.PoliciesPath))
	}
	if len(res.Skipped) > 0 {
		lines = append(lines, fmt.Sprintf("Policies not checked (%d of %d):", len(res.Skipped), res.Policies))
		for _, s := range res.Skipped {
			lines = append(lines, "- "+s)
		}
	}
	return lines
}

func policyViolationLine(v policy.Violation) string {
	name := v.ResourceName
	if v.ModulePath != "" {
		name = v.ModulePath + "." + name
	}
	kind := "warning"
	if v.Blocking() {
		kind = "blocking"
	}
	line := fmt.Sprintf("- %s (%s, %s): %s", v.Policy.Name, kind, v.Policy.Severity, name)
	if v.Detail != "" {
		line += ": " + v.Detail
	}
	return line
}
