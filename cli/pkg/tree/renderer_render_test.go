package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestRenderEmptyTreeDoesNotPanic(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) {
		Render(w, model.Infrastructure{}, cost.Breakdown{}, false, false, false)
	})
	if !strings.Contains(out, "INFRASTRUCTURE SUMMARY") {
		t.Errorf("expected a summary header, got:\n%s", out)
	}
	if !strings.Contains(out, "production") {
		t.Errorf("expected the default environment name, got:\n%s", out)
	}
}

func TestRenderSingleResource(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	breakdown := cost.Breakdown{
		Monthly: 30,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.medium"}, Monthly: 30},
		},
	}

	out := captureRender(func(w *bytes.Buffer) { Render(w, infra, breakdown, false, false, false) })

	for _, want := range []string{"web", "$30", "AWS", "prod"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderShowsPricingBasisDisclosureAlways(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	breakdown := cost.Breakdown{
		Monthly:  30,
		Children: []cost.Breakdown{{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 30}},
	}
	out := captureRender(func(w *bytes.Buffer) { Render(w, infra, breakdown, false, false, false) })
	// The disclosure is word-wrapped to the tree width, so assert on
	// phrases that survive wrapping rather than the whole constant.
	for _, want := range []string{"List price", "AWS on-demand", "before Savings Plans", "credits / tax"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected the list-price disclosure to contain %q, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Range:") {
		t.Errorf("no measured range set, but a Range: line was printed:\n%s", out)
	}
}

func TestRenderShowsTotalRangeOnlyWhenMeasured(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	breakdown := cost.Breakdown{
		Monthly:          100,
		MonthlyRangeLow:  88,
		MonthlyRangeHigh: 112,
		HasMonthlyRange:  true,
		Children:         []cost.Breakdown{{Resource: model.Resource{Name: "q", Type: "sqs"}, Monthly: 100}},
	}
	out := captureRender(func(w *bytes.Buffer) { Render(w, infra, breakdown, false, false, false) })
	if !strings.Contains(out, "Range:") || !strings.Contains(out, "$88.00 – $112.00") {
		t.Errorf("expected a measured total range line, got:\n%s", out)
	}
}

func TestRenderDeeplyNestedModuleTree(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	breakdown := cost.Breakdown{
		Monthly: 130,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2", ModulePath: "module.compute"}, Monthly: 30},
			{Resource: model.Resource{Name: "db", Type: "rds", ModulePath: "module.data"}, Monthly: 100},
			{Resource: model.Resource{Name: "vpc", Type: "vpc"}, Monthly: 0},
		},
	}

	// Must not panic in either summary or detailed mode.
	out := captureRender(func(w *bytes.Buffer) { Render(w, infra, breakdown, true, false, false) })
	for _, want := range []string{"web", "db", "vpc", "module.compute", "module.data", "INFRASTRUCTURE TREE (Detailed)"} {
		if !strings.Contains(out, want) {
			t.Errorf("detailed render: expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderLegend(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) { RenderLegend(w, false, true) })
	if !strings.Contains(out, "Use -d or --detailed") {
		t.Errorf("non-detailed legend should mention the -d flag hint, got:\n%s", out)
	}

	detailedOut := captureRender(func(w *bytes.Buffer) { RenderLegend(w, true, true) })
	if strings.Contains(detailedOut, "Use -d or --detailed") {
		t.Errorf("detailed legend should not repeat the -d flag hint, got:\n%s", detailedOut)
	}
}

// Round 37: the "could not be priced" banner is followed by a list of each
// unpriced resource and the real ErrUnpriced reason (previously computed and
// dropped), with the ": no price available..." sentinel tail trimmed.
func TestRenderListsUnavailableReasons(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	breakdown := cost.Breakdown{
		Monthly: 30,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.medium"}, Monthly: 30},
			{
				Resource:          model.Resource{Name: "spotworker", Type: "ec2", InstanceType: "m5.large"},
				Unavailable:       true,
				UnavailableReason: `ec2 resource "spotworker" is Spot-market capacity — needs --with-usage: ` + cost.ErrUnpriced.Error(),
			},
		},
	}
	out := captureRender(func(w *bytes.Buffer) { Render(w, infra, breakdown, false, false, false) })

	if !strings.Contains(out, "could not be priced") {
		t.Fatalf("expected the unpriced banner, got:\n%s", out)
	}
	if !strings.Contains(out, "spotworker") || !strings.Contains(out, "Spot-market capacity") {
		t.Errorf("expected the unpriced resource + its reason listed, got:\n%s", out)
	}
	if strings.Contains(out, cost.ErrUnpriced.Error()) {
		t.Errorf("the ErrUnpriced sentinel tail should be trimmed from the printed reason, got:\n%s", out)
	}
}

func TestRenderNoUnavailableSectionWhenAllPriced(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	breakdown := cost.Breakdown{
		Monthly:  30,
		Children: []cost.Breakdown{{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 30}},
	}
	out := captureRender(func(w *bytes.Buffer) { Render(w, infra, breakdown, false, false, false) })
	if strings.Contains(out, "could not be priced") {
		t.Errorf("expected no unpriced banner when everything is priced, got:\n%s", out)
	}
}
