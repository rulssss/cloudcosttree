package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/resourcespec"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

func writeMCPInfra(t *testing.T, resources ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "infra.yaml")
	body := "name: mcp-test\nprovider: aws\nregion: us-east-1\nresources:\n"
	for _, r := range resources {
		body += "  - {" + r + "}\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const (
	mcpResWeb    = "type: ec2, name: web, instance_type: t3.medium"
	mcpResLambda = "type: lambda_function, name: api-fn"
	mcpResSync   = "type: datasync_task, name: sync"
	mcpResOrders = "type: ecs_service, name: orders"
)

func TestMCPEstimateCostNamesCaveatsInSummary(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, isError := callMCPTool(t, session, "estimate_cost", map[string]any{
		"path": writeMCPInfra(t, mcpResWeb, mcpResLambda, mcpResSync, mcpResOrders), "max_monthly_cost": 1000,
	})
	if isError {
		t.Fatal(texts)
	}
	for _, want := range []string{
		"left out of the total", "- sync [DATASYNC_TASK]: datasync_task is billed by real usage",
		"assumed value", "- api-fn [Lambda function]: 1M invocations/month",
		"- orders [ECS service]: the smallest Fargate task size",
		"--with-usage is a flag of the cloudcosttree command",
	} {
		if !strings.Contains(texts[0], want) {
			t.Errorf("summary lacks %q:\n%s", want, texts[0])
		}
	}
	if strings.Contains(texts[0], "- web") {
		t.Errorf("a plainly priced resource is not a caveat:\n%s", texts[0])
	}
	if b, c := strings.Index(texts[0], "Within budget"), strings.Index(texts[0], "Not priced"); b < 0 || b > c {
		t.Errorf("the budget verdict should come before the caveats:\n%s", texts[0])
	}
}

func TestMCPNoCaveatsNoNotes(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, _ := callMCPTool(t, session, "estimate_cost", map[string]any{"path": writeMCPInfra(t, mcpResWeb)})
	if strings.Contains(texts[0], "\n") {
		t.Errorf("nothing to caveat, want a one-line summary, got:\n%s", texts[0])
	}
}

func TestMCPCompareCostCaveatsOfEachSide(t *testing.T) {
	session := connectMCPTestClient(t)
	base := writeMCPInfra(t, mcpResWeb, mcpResLambda, mcpResSync)
	cur := writeMCPInfra(t, mcpResWeb, mcpResLambda)
	texts, isError := callMCPTool(t, session, "compare_cost", map[string]any{"baseline_path": base, "current_path": cur})
	if isError {
		t.Fatal(texts)
	}
	if !strings.Contains(texts[0], "- sync [DATASYNC_TASK] (before): ") {
		t.Errorf("a resource only the baseline has, unpriced, should be named:\n%s", texts[0])
	}
	if strings.Count(texts[0], "api-fn") != 1 {
		t.Errorf("a caveat both sides share should appear once:\n%s", texts[0])
	}

	texts, _ = callMCPTool(t, session, "compare_cost", map[string]any{"baseline_path": cur, "current_path": base})
	if !strings.Contains(texts[1], `"not_available_reason":"datasync_task is billed`) {
		t.Errorf("the comparison report should say why a resource has no price:\n%s", texts[1])
	}
}

func TestMCPWhatIfCaveats(t *testing.T) {
	session := connectMCPTestClient(t)
	path := writeMCPInfra(t, mcpResWeb, mcpResOrders)
	call := func(target string, flags map[string]string) []string {
		texts, isError := callMCPTool(t, session, "what_if", map[string]any{"path": path, "changes": []map[string]any{{"target": target, "flags": flags}}})
		if isError {
			t.Fatal(texts)
		}
		return texts
	}
	// An instance type the catalog doesn't have.
	texts := call("web", map[string]string{"instance-type": "zz9.large"})
	if !strings.Contains(texts[0], "Not priced") || !strings.Contains(texts[0], "zz9.large") || !strings.Contains(texts[1], `"not_available_reason":"`) {
		t.Errorf("the unpriced type should be named with its reason:\n%s\n%s", texts[0], texts[1])
	}
	// Declaring the size leaves the assumption only on the "before" side.
	texts = call("orders", map[string]string{"ecs-vcpu": "1", "ecs-memory": "2"})
	if !strings.Contains(texts[0], "- orders [ECS service] (before): the smallest Fargate") || strings.Count(texts[0], "- orders") != 1 {
		t.Errorf("only the original size was assumed:\n%s", texts[0])
	}
}

func TestCaveatLinesAreCapped(t *testing.T) {
	var list []tree.Caveat
	for i := range mcpMaxCaveats + 3 {
		list = append(list, tree.Caveat{Resource: fmt.Sprintf("r%d", i), Count: 1, Reason: "x"})
	}
	lines := caveatLines(list, "", "not_available")
	if len(lines) != mcpMaxCaveats+1 || lines[mcpMaxCaveats] != `- and 3 more: the resources with "not_available" in the report` {
		t.Errorf("got %d lines, last %q", len(lines), lines[len(lines)-1])
	}
	if lines := caveatLines(list[:mcpMaxCaveats], "", "not_available"); len(lines) != mcpMaxCaveats {
		t.Errorf("exactly the cap should show them all, got %d", len(lines))
	}
}

func TestMCPReportIsCompactJSON(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, _ := callMCPTool(t, session, "estimate_cost", map[string]any{"path": mcpTestFixture})
	if strings.Contains(texts[1], "\n") || !json.Valid([]byte(texts[1])) {
		t.Errorf("want one-line JSON, got:\n%s", texts[1])
	}
}

func TestWhatIfFlagGuideCoversEveryFlagAndType(t *testing.T) {
	guide := whatIfFlagGuide()
	lines := strings.Split(guide, "\n")
	for _, flag := range sortedWhatIfFlags() {
		value := whatIfFlagValues[flag]
		if value == "" {
			t.Errorf("flag %q has no entry in whatIfFlagValues", flag)
		}
		if !strings.Contains(guide, flag+" ("+value+")") {
			t.Errorf("guide lacks the values of %q", flag)
		}
		for _, typ := range resourcespec.TypesFor(flag) {
			found := false
			for _, l := range lines {
				types, flags, ok := strings.Cut(strings.TrimPrefix(l, "- "), ": ")
				if ok && hasListItem(types, typ) && hasListItem(flags, flag) {
					found = true
				}
			}
			if !found {
				t.Errorf("guide doesn't say %q takes %q", typ, flag)
			}
		}
	}
	if n := len(whatIfFlagValues); n != len(sortedWhatIfFlags()) {
		t.Errorf("whatIfFlagValues has %d entries for %d flags", n, len(sortedWhatIfFlags()))
	}
	if guide != whatIfFlagGuide() {
		t.Error("the guide must be the same on every run")
	}
}

func hasListItem(list, item string) bool {
	for _, s := range strings.Split(list, ", ") {
		if s == item {
			return true
		}
	}
	return false
}

// The allowed values in the guide are exactly the ones the simulator's own
// validation lists.
func TestWhatIfFlagValuesMatchValidation(t *testing.T) {
	allowed := regexp.MustCompile(`allowed: ([^)]+)`)
	for flag, value := range whatIfFlagValues {
		err := tree.ValidateWhatIfFlagsSyntax(map[string]string{flag: "no-such-value"}, "x")
		if whatIfBooleanFlags[flag] || flag == "region" || flag == "instance-type" || flag == "instance-class" {
			continue
		}
		if err == nil {
			t.Errorf("--%s accepted nonsense", flag)
			continue
		}
		if m := allowed.FindStringSubmatch(err.Error()); m != nil {
			if got := strings.ReplaceAll(strings.ReplaceAll(m[1], ", ", "|"), " ", ""); got != value {
				t.Errorf("--%s: guide says %q, validation says %q", flag, value, got)
			}
		} else if strings.Contains(value, "|") {
			t.Errorf("--%s: guide lists values but validation says %q", flag, err)
		}
	}
}

func TestMCPWhatIfRegionNeedsNoTarget(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, isError := callMCPTool(t, session, "what_if", map[string]any{
		"path": mcpTestFixture, "changes": []map[string]any{{"flags": map[string]string{"region": "sa-east-1"}}},
	})
	if isError || !strings.Contains(texts[0], "+$") {
		t.Errorf("moving to sa-east-1 without a target should price higher, isError=%v %v", isError, texts)
	}
}
