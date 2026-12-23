package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestRenderComparisonOnlyAdditions(t *testing.T) {
	baseline := cost.Breakdown{Monthly: 0}
	current := cost.Breakdown{
		Monthly: 30,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 30},
		},
	}

	out := captureRender(func(w *bytes.Buffer) {
		RenderComparison(w, model.Infrastructure{}, baseline, model.Infrastructure{}, current, false, false)
	})
	for _, want := range []string{"web", "$30"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderComparisonOnlyRemovals(t *testing.T) {
	baseline := cost.Breakdown{
		Monthly: 30,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 30},
		},
	}
	current := cost.Breakdown{Monthly: 0}

	out := captureRender(func(w *bytes.Buffer) {
		RenderComparison(w, model.Infrastructure{}, baseline, model.Infrastructure{}, current, false, false)
	})
	if !strings.Contains(out, "web") {
		t.Errorf("expected the removed resource's name in output, got:\n%s", out)
	}
}

func TestRenderComparisonNoChanges(t *testing.T) {
	nodes := []cost.Breakdown{
		{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 30},
	}
	breakdown := cost.Breakdown{Monthly: 30, Children: nodes}

	// Must not panic when baseline == current.
	out := captureRender(func(w *bytes.Buffer) {
		RenderComparison(w, model.Infrastructure{}, breakdown, model.Infrastructure{}, breakdown, false, false)
	})
	if !strings.Contains(out, "INFRASTRUCTURE COST COMPARISON") {
		t.Errorf("expected a comparison header, got:\n%s", out)
	}
}

func TestRenderComparisonLegend(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) { RenderComparisonLegend(w, true) })
	if !strings.Contains(out, "Resource added, modified, or removed") {
		t.Errorf("expected the diff-mode legend content, got:\n%s", out)
	}
}
