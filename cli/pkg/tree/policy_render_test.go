package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

func TestRenderPolicyViolationsWithEntries(t *testing.T) {
	violations := []policy.Violation{
		{Policy: policy.Policy{Name: "Required tags", Severity: policy.SeverityCritical, Action: "error"}, ResourceName: "web", ModulePath: "module.compute", Detail: "missing tag: owner"},
	}

	var printed bool
	out := captureRender(func(w *bytes.Buffer) { printed = RenderPolicyViolations(w, violations) })
	if !printed {
		t.Fatal("expected true when there are violations")
	}
	for _, want := range []string{"POLICY VIOLATIONS", "Required tags", "web", "module.compute", "missing tag: owner"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderPolicyViolationsEmptyPrintsNothing(t *testing.T) {
	var printed bool
	out := captureRender(func(w *bytes.Buffer) { printed = RenderPolicyViolations(w, nil) })
	if printed {
		t.Error("expected false for no violations")
	}
	if out != "" {
		t.Errorf("expected no output for no violations, got:\n%s", out)
	}
}
