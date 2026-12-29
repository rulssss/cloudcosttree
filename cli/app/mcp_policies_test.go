package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// policyEdition is an edition whose Check answers with res and records
// whether it got a baseline.
type policyEdition struct {
	edition.Edition
	res         edition.PolicyCheck
	loadErr     error
	checkErr    error
	calls       *int
	hadBaseline *bool
}

func (e policyEdition) Governance() edition.Governance {
	return policyGovernance{Governance: e.Edition.Governance(), e: e}
}

type policyGovernance struct {
	edition.Governance
	e policyEdition
}

func (g policyGovernance) CheckLoadable(string) error { return g.e.loadErr }

func (g policyGovernance) Check(_ model.Infrastructure, _, _, _ string, baseline *model.Infrastructure) (edition.PolicyCheck, error) {
	*g.e.calls++
	*g.e.hadBaseline = baseline != nil
	return g.e.res, g.e.checkErr
}

func usePolicyEdition(t *testing.T, e policyEdition) (calls *int, hadBaseline *bool) {
	t.Helper()
	calls, hadBaseline = new(int), new(bool)
	e.Edition, e.calls, e.hadBaseline = edition.Current(), calls, hadBaseline
	prev := edition.Swap(e)
	t.Cleanup(func() { edition.Swap(prev) })
	return calls, hadBaseline
}

func testViolation(name, action string) policy.Violation {
	return policy.Violation{Policy: policy.Policy{Name: name, Action: action, Severity: policy.SeverityHigh},
		ResourceName: "web", ResourceType: "ec2", ModulePath: "module.app", Detail: "Missing: Owner tag"}
}

func TestMCPPoliciesOnTheThreeCostTools(t *testing.T) {
	calls, hadBaseline := usePolicyEdition(t, policyEdition{res: edition.PolicyCheck{Enforced: true, Policies: 3,
		Violations: []policy.Violation{testViolation("owner-tag", policy.ActionError), testViolation("size", policy.ActionWarn)},
		Skipped:    []string{"policy \"x\" was skipped here"}}})
	infra, policies := writeMCPInfra(t, mcpResWeb), writeTestFile(t, "policies.yaml", "x")
	for _, tc := range []struct {
		tool     string
		args     map[string]any
		baseline bool
	}{
		{"estimate_cost", map[string]any{"path": infra}, false},
		{"compare_cost", map[string]any{"baseline_path": infra, "current_path": infra}, true},
		{"what_if", map[string]any{"path": infra, "changes": []any{map[string]any{"target": "web", "flags": map[string]any{"instance-type": "t3.small"}}}}, true},
	} {
		if out := mustCallMCP(t, tc.tool, tc.args); strings.Contains(strings.ReplaceAll(out[0], infra, ""), "olic") || *calls != 0 {
			t.Errorf("%s without policies_path: %d checks, %q", tc.tool, *calls, out[0])
		}
		tc.args["policies_path"], tc.args["max_monthly_cost"] = policies, 0.01
		out := mustCallMCP(t, tc.tool, tc.args)
		for _, want := range []string{
			"OVER BUDGET",
			"POLICY VIOLATIONS: 2, 1 of them blocking (they fail the CI check). Policies broken: 2 of the 2 checked in " + policies,
			"\n- owner-tag (blocking, high): module.app.web: Missing: Owner tag",
			"\n- size (warning, high)",
			"Policies not checked (1 of 3):\n- policy \"x\" was skipped here",
		} {
			if !strings.Contains(out[0], want) {
				t.Errorf("%s: no %q in %q", tc.tool, want, out[0])
			}
		}
		if i, j := strings.Index(out[1], `"owner-tag"`), strings.Index(out[1], "max-monthly-cost"); i < 0 || j < i {
			t.Errorf("%s: the report should list the policy (%d) and then the budget (%d)", tc.tool, i, j)
		}
		if *calls != 1 || *hadBaseline != tc.baseline {
			t.Errorf("%s: %d checks, baseline %v", tc.tool, *calls, *hadBaseline)
		}
		*calls = 0
	}
}

func TestMCPPolicyVerdictNeverLooksLikeAPassWhenItIsNot(t *testing.T) {
	infra, policies := writeMCPInfra(t, mcpResWeb), writeTestFile(t, "policies.yaml", "x")
	args := map[string]any{"path": infra, "policies_path": policies}

	// The open-source edition.
	if out := mustCallMCP(t, "estimate_cost", args); !strings.Contains(out[0], "policies_path was not checked: cost and tag policies require CloudCostTree Roots") {
		t.Errorf("not enforced: %q", out[0])
	}
	if msg := mcpError(t, "estimate_cost", map[string]any{"path": infra, "policies_path": "nope.yaml"}); !strings.Contains(msg, "policies_path") {
		t.Errorf("missing file: %q", msg)
	}

	calls, _ := usePolicyEdition(t, policyEdition{loadErr: errors.New("bad condition")})
	if msg := mcpError(t, "estimate_cost", args); !strings.Contains(msg, "policies_path: bad condition") || *calls != 0 {
		t.Errorf("unloadable file: %q", msg)
	}
	usePolicyEdition(t, policyEdition{checkErr: errors.New("no catalog")})
	if msg := mcpError(t, "estimate_cost", args); !strings.Contains(msg, "policies_path: no catalog") {
		t.Errorf("failed check: %q", msg)
	}
}

func TestPolicyLines(t *testing.T) {
	f := mcpFiles{PoliciesPath: "p.yaml"}
	if got := f.policyLines(edition.PolicyCheck{Enforced: true, Policies: 4}); len(got) != 1 || got[0] != "Policies: the 4 checked in p.yaml all pass." {
		t.Errorf("pass = %q", got)
	}
	// Every policy skipped is not a pass.
	if got := strings.Join(f.policyLines(edition.PolicyCheck{Enforced: true, Policies: 1, Skipped: []string{"s"}}), "\n"); got != "Policies not checked (1 of 1):\n- s" {
		t.Errorf("all skipped = %q", got)
	}
	var many []policy.Violation
	for i := range mcpMaxCaveats + 5 {
		many = append(many, testViolation(fmt.Sprint("p", i), policy.ActionWarn))
	}
	got := f.policyLines(edition.PolicyCheck{Enforced: true, Policies: 20, Violations: many})
	if len(got) != mcpMaxCaveats+2 || !strings.HasPrefix(got[mcpMaxCaveats+1], "- and 5 more") {
		t.Errorf("capped = %q", got)
	}
}
