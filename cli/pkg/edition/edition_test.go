package edition

import (
	"reflect"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestOpenSourceEditionSoftDegrades pins the plain build's contract: never
// Active, no edition commands, and every edition feature leaves the report
// untouched instead of failing the run.
func TestOpenSourceEditionSoftDegrades(t *testing.T) {
	e := Current()
	if e.Name() != "open-source" || e.Active() {
		t.Fatalf("default edition = %q (active %v), want the inactive open-source stub", e.Name(), e.Active())
	}
	for _, name := range []string{"license", "policy", "guard"} {
		if _, ok := e.Command(name); ok {
			t.Errorf("open-source edition provides %q, want none", name)
		}
	}

	infra := model.Infrastructure{Name: "t", Region: "us-east-1", Resources: []model.Resource{{Type: "ec2", Name: "web", InstanceType: "t3.micro"}}}
	got, err := e.Usage().PreEstimateHook(PreEstimateOptions{FlowLogs: true})(infra, "us-east-1")
	if err != nil || len(got.Resources) != 1 || !reflect.DeepEqual(got, infra) {
		t.Errorf("PreEstimateHook changed the infrastructure (err %v): %+v", err, got)
	}
	if recs, groups := e.Usage().Recommendations(infra, "", ""); recs != nil || groups != nil {
		t.Errorf("Recommendations = %v, %v; want nil", recs, groups)
	}
	if cov := e.Usage().Coverage(infra, "", "", "", 0); cov.HasData {
		t.Errorf("Coverage = %+v, want no data", cov)
	}
	if rec := e.Usage().Reconcile(infra, cost.Breakdown{}, ReconcileOptions{}); rec.HasData {
		t.Errorf("Reconcile = %+v, want no data", rec)
	}
	if extra := e.Governance().CostCap(100); extra != nil {
		t.Errorf("CostCap = %v, want nil (not enforced)", extra)
	}
	if v, blocking := e.Governance().Evaluate(infra, "", "explicit.yaml", nil, true); v != nil || blocking {
		t.Errorf("Evaluate = %v, %v; want nothing evaluated", v, blocking)
	}
	if n := e.IAM().Scopable(iam.Result{}); n != -1 {
		t.Errorf("Scopable = %d, want -1 (unknown)", n)
	}
	doc, notes := e.IAM().Scope(iam.Result{Actions: []string{"s3:GetObject"}}, iam.ARNOptions{})
	if notes != nil || len(doc.Statements) != 1 || len(doc.Statements[0].Resource) != 1 || doc.Statements[0].Resource[0] != "*" {
		t.Errorf("Scope = %+v, %v; want the Resource \"*\" policy", doc, notes)
	}
}
