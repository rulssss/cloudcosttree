package tree

import (
	"fmt"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// This file converts a []policy.Violation — the same data
// RenderPolicyViolations prints to the console — into the shapes every
// other Build*Document table needs, so md/html/pr-comment/json/csv exports
// carry the POLICY VIOLATIONS section too, not just the console report.

// policyViolationJSON is one entry in a FormatJSON "policy_violations" array.
type policyViolationJSON struct {
	Policy     string `json:"policy"`
	Severity   string `json:"severity"`
	Action     string `json:"action"`
	Resource   string `json:"resource"`
	ModulePath string `json:"module_path,omitempty"`
	Detail     string `json:"detail"`
}

var policyCSVHeaders = []string{"policy", "severity", "action", "resource", "module_path", "detail"}

// buildPolicySection builds the policy violations section shared by every
// export format: a Summary KV ("Policy Violations"), a display Table
// (md/html/pr-comment), flat CSV rows, and a JSON payload. ok is false when
// there are nothing to report — mirrors RenderPolicyViolations' own "prints
// nothing" case — so callers skip adding an empty section.
func buildPolicySection(violations []policy.Violation) (summary export.KV, table export.Table, csvRows [][]string, payload []policyViolationJSON, ok bool) {
	if len(violations) == 0 {
		return export.KV{}, export.Table{}, nil, nil, false
	}

	summary = export.KV{Key: i18n.Mark("Policy Violations"), Value: fmt.Sprintf("%d", len(violations))}
	table = export.Table{Title: i18n.Mark("Policy Violations"), Headers: []string{i18n.Mark("Severity"), i18n.Mark("Policy"), i18n.Mark("Resource"), i18n.Mark("Detail")}}

	for _, v := range violations {
		label := v.ResourceName
		if v.ModulePath != "" {
			label = fmt.Sprintf("%s (%s)", label, v.ModulePath)
		}

		table.Rows = append(table.Rows, export.Row{Severity: v.Policy.Severity, Cells: []string{strings.ToUpper(v.Policy.Severity), v.Policy.Name, label, v.Detail}, Names: []int{1, 2}})
		csvRows = append(csvRows, []string{v.Policy.Name, v.Policy.Severity, v.Policy.Action, label, v.ModulePath, v.Detail})
		payload = append(payload, policyViolationJSON{
			Policy:     v.Policy.Name,
			Severity:   v.Policy.Severity,
			Action:     v.Policy.Action,
			Resource:   label,
			ModulePath: v.ModulePath,
			Detail:     v.Detail,
		})
	}

	return summary, table, csvRows, payload, true
}
