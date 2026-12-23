package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/reconcile"
)

func sampleReconResult() reconcile.ReconcileResult {
	r := reconcile.ReconcileResult{
		HasData: true, Days: 14, Start: "2026-08-17", End: "2026-08-31",
		ResourceLevelAvailable: true,
		TotalEstimateMonthly:   300, TotalActualMonthly: 332,
		PerResource: []reconcile.NodeRecon{
			{Label: "web", ResourceID: "i-web", Service: "Amazon Elastic Compute Cloud - Compute", EstimateMonthly: 100, ActualMonthly: 130, DeltaMonthly: 30},
		},
		Services: []reconcile.ServiceRecon{
			{Service: "Amazon Elastic Compute Cloud - Compute", InIaC: true, EstimateMonthly: 100, ActualMonthly: 130, DeltaMonthly: 30},
			{Service: "Amazon Route 53", ActualMonthly: 12, DeltaMonthly: 12},
		},
		BilledNotInIaC: []reconcile.ServiceRecon{
			{Service: "Amazon Route 53", ActualMonthly: 12, DeltaMonthly: 12},
		},
	}
	r.Drift = &reconcile.DriftResult{
		TotalDriftMonthly: 32, DriftPctOfEstimate: 10.7, Direction: "over",
		ByService: []reconcile.ServiceDrift{
			{ServiceRecon: reconcile.ServiceRecon{Service: "Amazon Elastic Compute Cloud - Compute", InIaC: true, EstimateMonthly: 100, ActualMonthly: 130, DeltaMonthly: 30}, Class: reconcile.DriftClassUnderEstimate, ShareOfDriftPct: 93.8},
			{ServiceRecon: reconcile.ServiceRecon{Service: "Amazon Route 53", ActualMonthly: 12, DeltaMonthly: 12}, Class: reconcile.DriftClassUnmodeled, ShareOfDriftPct: 37.5},
		},
		TopResources: []reconcile.NodeRecon{
			{Label: "web", ResourceID: "i-web", Service: "Amazon Elastic Compute Cloud - Compute", EstimateMonthly: 100, ActualMonthly: 130, DeltaMonthly: 30},
		},
	}
	return r
}

func TestRenderReconcileNoDataPrintsNothing(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) {
		if RenderReconcile(w, reconcile.ReconcileResult{}) {
			t.Error("RenderReconcile returned true for an empty result")
		}
	})
	if out != "" {
		t.Errorf("expected no output, got:\n%s", out)
	}
}

func TestRenderReconcileShowsEstimateActualDelta(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) { RenderReconcile(w, sampleReconResult()) })
	for _, want := range []string{
		"RECONCILIATION", "IaC estimate (list price):", "$300.00", "AWS actually billed:", "$332.00",
		"Per EC2 instance:", "web", "est $100.00 → actual $130.00",
		"Billed, but not in your IaC:", "Amazon Route 53",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderReconcileTagRollupAndLongWindow(t *testing.T) {
	r := sampleReconResult()
	r.TagKey = "Environment"
	r.ByTag = []reconcile.TagRecon{
		{Value: "prod", InIaC: true, EstimateMonthly: 250, ActualMonthly: 280, DeltaMonthly: 30},
		{Value: "", InIaC: true, EstimateMonthly: 50, ActualMonthly: 52, DeltaMonthly: 2},
	}
	r.ResourceLevelAvailable = false
	r.ResourceLevelSkipped = true
	r.Days = 30

	out := captureRender(func(w *bytes.Buffer) { RenderReconcile(w, r) })
	for _, want := range []string{
		"By cost-allocation tag (Environment):", "prod", "(untagged)",
		"est $250.00 → actual $280.00", "longer than 14 days",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderReconcileShowsDriftBreakdown(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) { RenderReconcile(w, sampleReconResult()) })
	for _, want := range []string{
		"Drift breakdown — where the delta comes from:",
		"Total drift: +$32.00/month",
		"actual is 11% above the estimate",
		"Largest contributors:",
		"under-estimate", "unmodeled-service",
		"Top resources by drift:", "web / i-web",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderReconcileNoDriftWhenNil(t *testing.T) {
	r := sampleReconResult()
	r.Drift = nil
	out := captureRender(func(w *bytes.Buffer) { RenderReconcile(w, r) })
	if strings.Contains(out, "Drift breakdown") {
		t.Errorf("drift block rendered with nil Drift:\n%s", out)
	}
}

func TestReconcileJSONIncludesDrift(t *testing.T) {
	base := BuildTreeDocument(model.Infrastructure{Name: "p", Provider: "aws"},
		cost.Breakdown{Monthly: 300, Children: []cost.Breakdown{{Resource: model.Resource{Name: "w", Type: "ec2"}, Monthly: 300}}},
		false, "main.tf", finops.Selection{}, nil, nil, true, false)

	got := WithReconciliation(base, sampleReconResult()).JSON.(treeJSON)
	d := got.Reconciliation.Drift
	if d == nil {
		t.Fatal("Drift JSON is nil")
	}
	if d.TotalDriftMonthlyUSD != 32 || d.Direction != "over" {
		t.Errorf("drift JSON header = %+v", d)
	}
	if len(d.ByService) != 2 || d.ByService[0].Class == "" || d.ByService[0].AbsDeltaMonthlyUSD != 30 {
		t.Errorf("drift by_service JSON = %+v", d.ByService)
	}
	if len(d.TopResources) != 1 || d.TopResources[0].Service == "" {
		t.Errorf("drift top_resources JSON = %+v", d.TopResources)
	}
}

func TestWithReconciliationAttachesToComparisonDoc(t *testing.T) {
	base := BuildComparisonDocument(
		model.Infrastructure{Name: "p", Provider: "aws"}, cost.Breakdown{Monthly: 100},
		model.Infrastructure{Name: "p", Provider: "aws"}, cost.Breakdown{Monthly: 300},
		"base.tf", "cur.tf", finops.Selection{}, nil, nil, true, false)

	r := sampleReconResult()
	r.TagKey = "Environment"
	r.ByTag = []reconcile.TagRecon{{Value: "prod", InIaC: true, EstimateMonthly: 300, ActualMonthly: 332, DeltaMonthly: 32}}

	got := WithReconciliation(base, r).JSON.(comparisonJSON)
	if got.Reconciliation == nil || got.Reconciliation.TagKey != "Environment" || len(got.Reconciliation.ByTag) != 1 {
		t.Fatalf("comparison doc reconciliation = %+v", got.Reconciliation)
	}
}

func TestWithReconciliationAttachesJSON(t *testing.T) {
	base := BuildTreeDocument(model.Infrastructure{Name: "p", Provider: "aws"},
		cost.Breakdown{Monthly: 300, Children: []cost.Breakdown{{Resource: model.Resource{Name: "w", Type: "ec2"}, Monthly: 300}}},
		false, "main.tf", finops.Selection{}, nil, nil, true, false)

	got := WithReconciliation(base, sampleReconResult()).JSON.(treeJSON)
	if got.Reconciliation == nil {
		t.Fatal("Reconciliation is nil")
	}
	if got.Reconciliation.DeltaMonthlyUSD != 32 {
		t.Errorf("delta = %v, want 32", got.Reconciliation.DeltaMonthlyUSD)
	}
	if len(got.Reconciliation.PerResource) != 1 || got.Reconciliation.PerResource[0].ActualMonthlyUSD != 130 {
		t.Errorf("per-resource JSON = %+v", got.Reconciliation.PerResource)
	}
	if len(got.Reconciliation.BilledNotInIaC) != 1 {
		t.Errorf("billed-not-in-iac JSON = %+v", got.Reconciliation.BilledNotInIaC)
	}
	if got.MonthlyUSD != 300 {
		t.Errorf("top-level MonthlyUSD = %v, want 300 (estimate, never replaced by actual)", got.MonthlyUSD)
	}
}
