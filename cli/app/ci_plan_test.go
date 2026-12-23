package app

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
	"github.com/rulssss/cloudcosttree/cli/pkg/ci"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

// planFixture is an absolute path to a plan fixture (see
// pkg/parser/terraform_plan_test.go for what each one is), so a test can
// t.Chdir away from any ./policies.yaml.
func planFixture(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "pkg", "parser", "testdata", "planjson", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func testPrices(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "data", "prices.json"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseCIDiffOnePlanFile(t *testing.T) {
	cfg, ok := parseCIDiffCLI([]string{"plan.json", "-format", "text"})
	if !ok {
		t.Fatal("ci diff with one file was rejected")
	}
	if !cfg.planBaseline || cfg.currentPath != "plan.json" || cfg.baselinePath != "" || cfg.ciFormat != "text" {
		t.Fatalf("cfg = %+v, want planBaseline on plan.json, format text", cfg)
	}
	cfg, ok = parseCIDiffCLI([]string{"base.tfstate", "current.tfstate"})
	if !ok || cfg.planBaseline || cfg.baselinePath != "base.tfstate" {
		t.Fatalf("two files: cfg = %+v, ok = %v", cfg, ok)
	}
	if _, ok := parseCIDiffCLI([]string{}); ok {
		t.Error("ci diff with no file was accepted")
	}
}

func TestValidateCIFormatText(t *testing.T) {
	for _, f := range []string{"json", "md", "markdown", "text", " TEXT "} {
		if err := validateCIFormat(f); err != nil {
			t.Errorf("%q: %v", f, err)
		}
	}
	if err := validateCIFormat("html"); err == nil {
		t.Error("html accepted as a ci stdout format")
	}
}

// diffText runs a ci diff the way runCIDiff does, up to the text report
// and the exit code, without exiting.
func diffText(t *testing.T, cfg cliConfig) (string, int) {
	t.Helper()
	base, cur, baseLabel, err := loadCIDiffSides(cfg)
	if err != nil {
		t.Fatal(err)
	}
	violations, _ := reportGates(cfg, cur.infra, budgetTotals(cur.breakdown), &diffBase{infra: base.infra, totals: budgetTotals(base.breakdown)}, true)
	doc := tree.BuildComparisonDocument(base.infra, base.breakdown, cur.infra, cur.breakdown, baseLabel, cfg.currentPath, finops.Selection{}, nil, violations, false, false)
	var buf bytes.Buffer
	if err := tree.RenderCIText(doc, &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String(), ci.ExitCode(violations)
}

func singlePlanCfg(t *testing.T, name string) cliConfig {
	return cliConfig{currentPath: planFixture(t, name), planBaseline: true, pricesPath: testPrices(t)}
}

// TestSinglePlanDiffMatchesStateBaseline pins that comparing a plan with
// its own prior state gives the same report as comparing it with the state
// file it was planned against, for Terraform and OpenTofu.
func TestSinglePlanDiffMatchesStateBaseline(t *testing.T) {
	stateCfg := cliConfig{
		baselinePath: planFixture(t, "module-count.tfstate"),
		currentPath:  planFixture(t, "terraform-1.15.6-module-count.json"),
		pricesPath:   testPrices(t),
	}
	cfgs := map[string]cliConfig{
		"terraform": singlePlanCfg(t, "terraform-1.15.6-module-count.json"),
		"tofu":      singlePlanCfg(t, "tofu-1.13.11-module-count.json"),
	}
	t.Chdir(t.TempDir()) // no ./policies.yaml

	want, _ := diffText(t, stateCfg)
	for name, cfg := range cfgs {
		got, code := diffText(t, cfg)
		if got != want {
			t.Errorf("%s:\n%s\nstate-file baseline:\n%s", name, got, want)
		}
		if code != 0 {
			t.Errorf("%s: exit %d with no cap, want 0", name, code)
		}
	}
	for _, marker := range []string{"+ nat ", "! web ", "- old "} {
		if !strings.Contains(want, "\n"+marker) {
			t.Errorf("report has no %q line:\n%s", marker, want)
		}
	}
}

func TestSinglePlanDiffBudgetCaps(t *testing.T) {
	plain := singlePlanCfg(t, "atlantis-showfile-with-warnings.json")
	t.Chdir(t.TempDir())

	cfg := plain
	out, code := diffText(t, cfg)
	if code != 0 || strings.Contains(out, "BLOCKED") {
		t.Fatalf("no cap: exit %d\n%s", code, out)
	}

	cfg.maxMonthlyCost, cfg.maxMonthlyCostSet = 1, true
	out, code = diffText(t, cfg)
	if code != 2 || !strings.Contains(out, "BLOCKED ("+budget.TotalPolicyName+")") {
		t.Fatalf("total cap: exit %d, want 2\n%s", code, out)
	}

	// The per-change cap is Roots: the open-source edition linked into
	// these tests shows the increase and doesn't enforce it.
	cfg = plain
	cfg.maxMonthlyIncrease, cfg.maxMonthlyIncreaseSet = budget.Increase{Value: 1}, true
	if _, code := diffText(t, cfg); code != 0 {
		t.Errorf("increase cap without Roots: exit %d, want 0", code)
	}
}

func TestSinglePlanDiffFirstApplyStartsAtZero(t *testing.T) {
	cfg := singlePlanCfg(t, "terraform-1.15.6-first-apply.json")
	t.Chdir(t.TempDir())
	base, cur, _, err := loadCIDiffSides(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if base.breakdown.Monthly != 0 || cur.breakdown.Monthly <= 0 {
		t.Fatalf("baseline %v, current %v: want $0 -> more", base.breakdown.Monthly, cur.breakdown.Monthly)
	}
	if base.infra.Provider != cur.infra.Provider {
		t.Errorf("empty baseline provider %q, current %q", base.infra.Provider, cur.infra.Provider)
	}
	out, _ := diffText(t, cfg)
	if first := strings.SplitN(out, "\n", 2)[0]; strings.Contains(first, "%") {
		t.Errorf("headline from $0 has a percentage: %q", first)
	}
}

func TestSinglePlanDiffNeedsAPlan(t *testing.T) {
	cfg := singlePlanCfg(t, "module-count.tfstate")
	_, _, _, err := loadCIDiffSides(cfg)
	if err == nil || !strings.Contains(err.Error(), "not a Terraform/OpenTofu plan JSON") {
		t.Fatalf("err = %v, want a not-a-plan error", err)
	}
}

// A plan with nothing priced on either side (here only random_id) is
// $0 -> $0 with exit 0: an Atlantis workflow run on every project must not
// fail the plans that have no cost.
func TestSinglePlanDiffNothingPricedIsZero(t *testing.T) {
	cfg := singlePlanCfg(t, "terraform-1.15.6-no-priced-resources.json")
	cfg.maxMonthlyCost, cfg.maxMonthlyCostSet = 1, true
	t.Chdir(t.TempDir())
	out, code := diffText(t, cfg)
	if code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if !strings.HasPrefix(out, "CloudCostTree: $0.00/month -> $0.00/month") {
		t.Errorf("report:\n%s", out)
	}
}

// A forgotten resource (removed block, destroy = false) is still deployed
// and billed: no "- old" saving.
func TestSinglePlanDiffForgetIsNoSaving(t *testing.T) {
	for _, name := range []string{"terraform-1.15.6-forget.json", "tofu-1.13.11-forget.json"} {
		cfg := singlePlanCfg(t, name)
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			out, _ := diffText(t, cfg)
			if strings.Contains(out, "\n- old ") {
				t.Errorf("forgotten resource shown as a saving:\n%s", out)
			}
			if !strings.Contains(out, "\n! web ") {
				t.Errorf("report lost the real change:\n%s", out)
			}
		})
	}
}

// A PR that only re-points an ECS service to another (already deployed)
// task definition: the deployed side is sized by the task definition it
// runs today (same total as with the state file as the baseline), not by
// the new reference; and the service is one modified line, not removed
// and added again (prior_state's depends_on would nest it elsewhere).
func TestSinglePlanDiffRepointedReference(t *testing.T) {
	stateCfg := cliConfig{
		baselinePath: planFixture(t, "ecs-taskdef.tfstate"),
		currentPath:  planFixture(t, "terraform-1.15.6-ecs-taskdef-repointed.json"),
		pricesPath:   testPrices(t),
	}
	cfg := singlePlanCfg(t, "terraform-1.15.6-ecs-taskdef-repointed.json")
	t.Chdir(t.TempDir())
	want, _ := diffText(t, stateCfg)
	got, _ := diffText(t, cfg)
	if head := strings.SplitN(want, "\n", 2)[0]; !strings.HasPrefix(got, head+"\n") {
		t.Errorf("single plan:\n%s\nstate-file baseline headline: %s", got, head)
	}
	if !strings.Contains(got, "\n! svc ") || strings.Contains(got, "\n- svc ") || strings.Contains(got, "\n+ svc ") {
		t.Errorf("service not one modified line:\n%s", got)
	}
}

// The service replaced with the same task definition (cost unchanged): no
// line at all, where prior_state's depends_on used to show it removed and
// added again.
func TestSinglePlanDiffSameCostECSHasNoLines(t *testing.T) {
	cfg := singlePlanCfg(t, "terraform-1.15.6-ecs-replaced-same.json")
	t.Chdir(t.TempDir())
	if out, _ := diffText(t, cfg); !strings.Contains(out, "No resource changes the cost.") {
		t.Errorf("same-cost plan shows changes:\n%s", out)
	}
}

// A resource renamed with a moved block is the same resource: no change.
func TestSinglePlanDiffMovedIsNoChange(t *testing.T) {
	cfg := singlePlanCfg(t, "terraform-1.15.6-moved-rename.json")
	t.Chdir(t.TempDir())
	out, _ := diffText(t, cfg)
	if !strings.Contains(out, "No resource changes the cost.") {
		t.Errorf("moved resource shows a change:\n%s", out)
	}
}

// A plan made with -target holds only the targeted resources in its
// planned values; every other deployed resource stays as it is, not
// removed. Terraform marks it "complete": false, OpenTofu 1.13 doesn't.
func TestSinglePlanDiffTargetedPlanKeepsTheRest(t *testing.T) {
	for _, name := range []string{"terraform-1.15.6-target-module.json", "tofu-1.13.11-target-module.json", "terraform-1.15.6-ecs-target-noop.json"} {
		cfg := singlePlanCfg(t, name)
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			out, _ := diffText(t, cfg)
			for _, line := range strings.Split(out, "\n") {
				if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "+ ") {
					t.Errorf("untargeted resource shown as removed or added: %q\n%s", line, out)
				}
			}
			if strings.Contains(name, "module") && !strings.Contains(out, "\n! web ") {
				t.Errorf("report lost the targeted change:\n%s", out)
			}
			if strings.Contains(name, "noop") && !strings.Contains(out, "No resource changes the cost.") {
				t.Errorf("no-op targeted plan shows a change:\n%s", out)
			}
		})
	}
}

// A PR that moves the provider to another region: the deployed side is
// priced in the old region (from each resource's ARN and availability
// zone), as with the state file as the baseline.
func TestSinglePlanDiffRegionChangeMatchesState(t *testing.T) {
	stateCfg := cliConfig{
		baselinePath: planFixture(t, "region-change.tfstate"),
		currentPath:  planFixture(t, "terraform-1.15.6-region-change.json"),
		pricesPath:   testPrices(t),
	}
	cfg := singlePlanCfg(t, "terraform-1.15.6-region-change.json")
	t.Chdir(t.TempDir())
	want, _ := diffText(t, stateCfg)
	got, _ := diffText(t, cfg)
	if got != want {
		t.Errorf("single plan:\n%s\nstate-file baseline:\n%s", got, want)
	}
	if strings.Contains(got, "$0.00/month (") {
		t.Errorf("region change priced as no change:\n%s", got)
	}
}

// -target on one count instance: the untouched sibling is paired with
// itself, so the report is one line for the instance that changes.
func TestSinglePlanDiffTargetedCountInstance(t *testing.T) {
	cfg := singlePlanCfg(t, "terraform-1.15.6-target-count-instance.json")
	t.Chdir(t.TempDir())
	out, _ := diffText(t, cfg)
	if !strings.Contains(out, "\n! web [EC2 t3.micro → m5.large]") || strings.Count(out, "\n! ") != 1 {
		t.Errorf("want one t3.micro → m5.large line:\n%s", out)
	}
}

// A for_each service gets a new instance: with or without -target on the
// new one, the same report, and the deployed instance is one line, not
// removed and added again.
func TestSinglePlanDiffForEachAddTargetedMatchesFull(t *testing.T) {
	full := singlePlanCfg(t, "terraform-1.15.6-ecs-foreach-add.json")
	targeted := singlePlanCfg(t, "terraform-1.15.6-ecs-foreach-add-target.json")
	t.Chdir(t.TempDir())
	want, _ := diffText(t, full)
	got, _ := diffText(t, targeted)
	if got != want {
		t.Errorf("targeted:\n%s\nfull:\n%s", got, want)
	}
	if strings.Contains(want, "\n- svc ") {
		t.Errorf("deployed instance shown as removed:\n%s", want)
	}
}
