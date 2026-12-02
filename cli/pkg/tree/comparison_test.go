package tree

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func bd(name, typ string, monthly float64) cost.Breakdown {
	return cost.Breakdown{Resource: model.Resource{Name: name, Type: typ}, Monthly: monthly}
}

func TestBuildComparisonClassifiesAddedRemovedModifiedUnchanged(t *testing.T) {
	baseline := []cost.Breakdown{
		bd("web", "ec2", 30),
		bd("db", "rds", 100),
		bd("cache", "elasticache", 20),
	}
	current := []cost.Breakdown{
		bd("web", "ec2", 30),  // unchanged
		bd("db", "rds", 140),  // modified (cost delta)
		bd("queue", "sqs", 5), // added
	}
	// "cache" is missing from current -> removed.

	result := buildComparison(baseline, current, 150, 175)

	if len(result.Added) != 1 || result.Added[0].SummaryLabel == "" {
		t.Fatalf("Added = %+v, want exactly 1 entry", result.Added)
	}
	if result.Added[0].DeltaMonthly != 5 {
		t.Errorf("Added[0].DeltaMonthly = %v, want 5 (the full cost of a brand-new resource)", result.Added[0].DeltaMonthly)
	}

	if len(result.Removed) != 1 {
		t.Fatalf("Removed = %+v, want exactly 1 entry", result.Removed)
	}
	if result.Removed[0].DeltaMonthly != -20 {
		t.Errorf("Removed[0].DeltaMonthly = %v, want -20 (negative of the removed resource's full cost)", result.Removed[0].DeltaMonthly)
	}

	if len(result.Modified) != 1 {
		t.Fatalf("Modified = %+v, want exactly 1 entry (db)", result.Modified)
	}
	if result.Modified[0].DeltaMonthly != 40 {
		t.Errorf("Modified[0].DeltaMonthly = %v, want 40 (140-100)", result.Modified[0].DeltaMonthly)
	}

	// "web" (unchanged) must not appear in any bucket.
	for _, c := range append(append(result.Added, result.Removed...), result.Modified...) {
		if c.SummaryLabel == "web" || (c.Current != nil && c.Current.Node.Resource.Name == "web") {
			t.Errorf("unchanged resource %q leaked into a change bucket", "web")
		}
	}

	if result.DeltaMonthly != 25 {
		t.Errorf("DeltaMonthly = %v, want 25 (175-150)", result.DeltaMonthly)
	}
	if result.BaselineMonthly != 150 || result.CurrentMonthly != 175 {
		t.Errorf("BaselineMonthly/CurrentMonthly = %v/%v, want 150/175", result.BaselineMonthly, result.CurrentMonthly)
	}
}

func TestBuildComparisonNoChanges(t *testing.T) {
	nodes := []cost.Breakdown{bd("web", "ec2", 30)}
	result := buildComparison(nodes, nodes, 30, 30)
	if len(result.Added) != 0 || len(result.Removed) != 0 || len(result.Modified) != 0 {
		t.Errorf("expected no changes for identical baseline/current, got Added=%d Removed=%d Modified=%d", len(result.Added), len(result.Removed), len(result.Modified))
	}
}

func TestBuildComparisonResourceChangedWithoutCostDeltaStillCountsAsModified(t *testing.T) {
	baseline := []cost.Breakdown{{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.medium", Region: "us-east-1"}, Monthly: 30}}
	current := []cost.Breakdown{{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.medium", Region: "us-west-2"}, Monthly: 30}}

	result := buildComparison(baseline, current, 30, 30)
	if len(result.Modified) != 1 {
		t.Fatalf("expected a region-only change (same cost) to still count as Modified, got %+v", result.Modified)
	}
}

func TestBuildComparisonSortsByAbsoluteDeltaDescending(t *testing.T) {
	baseline := []cost.Breakdown{
		bd("small-change", "ec2", 100),
		bd("big-change", "ec2", 100),
	}
	current := []cost.Breakdown{
		bd("small-change", "ec2", 105), // +5
		bd("big-change", "ec2", 200),   // +100
	}

	result := buildComparison(baseline, current, 200, 305)
	if len(result.Modified) != 2 {
		t.Fatalf("len(Modified) = %d, want 2", len(result.Modified))
	}
	if result.Modified[0].DeltaMonthly != 100 || result.Modified[1].DeltaMonthly != 5 {
		t.Errorf("Modified not sorted by |delta| descending: %+v", result.Modified)
	}
}

func TestBuildComparisonSortsRemovedByAbsoluteDeltaDescending(t *testing.T) {
	baseline := []cost.Breakdown{bd("small", "ec2", 10), bd("big", "ec2", 500)}
	result := buildComparison(baseline, nil, 510, 0)
	if len(result.Removed) != 2 {
		t.Fatalf("len(Removed) = %d, want 2", len(result.Removed))
	}
	if result.Removed[0].DeltaMonthly != -500 || result.Removed[1].DeltaMonthly != -10 {
		t.Errorf("Removed not sorted by |delta| descending: %+v", result.Removed)
	}
}

func TestComparisonNameScopesByModuleAndStack(t *testing.T) {
	prod := model.Resource{Name: "app", Type: "ec2", ModulePath: "module.compute", StackPath: "live/prod"}
	dev := model.Resource{Name: "app", Type: "ec2", ModulePath: "module.compute", StackPath: "live/dev"}

	if comparisonName(prod) == comparisonName(dev) {
		t.Error("resources with the same name/module but different stacks must not produce the same comparison key")
	}
}

func TestBuildComparisonDoesNotCrossMatchSameNameAcrossModules(t *testing.T) {
	// Two "app" resources that live in different modules in both baseline
	// and current — must be matched module-to-module, not cross-matched,
	// and a genuine cost change in one module's "app" must not appear as a
	// change in the other module's "app".
	baseline := []cost.Breakdown{
		{Resource: model.Resource{Name: "app", Type: "ec2", ModulePath: "module.a"}, Monthly: 30},
		{Resource: model.Resource{Name: "app", Type: "ec2", ModulePath: "module.b"}, Monthly: 30},
	}
	current := []cost.Breakdown{
		{Resource: model.Resource{Name: "app", Type: "ec2", ModulePath: "module.a"}, Monthly: 30}, // unchanged
		{Resource: model.Resource{Name: "app", Type: "ec2", ModulePath: "module.b"}, Monthly: 60}, // changed
	}

	result := buildComparison(baseline, current, 60, 90)
	if len(result.Modified) != 1 {
		t.Fatalf("len(Modified) = %d, want 1 (only module.b's app changed)", len(result.Modified))
	}
	if result.Modified[0].Current.Node.Resource.ModulePath != "module.b" {
		t.Errorf("the modified entry should be module.b's app, got %+v", result.Modified[0].Current.Node.Resource)
	}
}

func TestFlattenForComparisonDisambiguatesSameNameSiblingsByPosition(t *testing.T) {
	nodes := []cost.Breakdown{
		bd("worker", "ec2", 10),
		bd("worker", "ec2", 20),
	}
	flat := flattenForComparison(nodes)
	if len(flat) != 2 {
		t.Fatalf("len(flat) = %d, want 2", len(flat))
	}
	if flat[0].Key == flat[1].Key {
		t.Errorf("two same-named siblings must get distinct keys (position-disambiguated), got %q twice", flat[0].Key)
	}
}

func TestResourceChanged(t *testing.T) {
	base := model.Resource{Type: "ec2", Name: "web", InstanceType: "t3.medium", SizeGB: 50, VolumeType: "gp3", Region: "us-east-1"}

	cases := []struct {
		name   string
		mutate func(model.Resource) model.Resource
		want   bool
	}{
		{"identical", func(r model.Resource) model.Resource { return r }, false},
		{"type differs", func(r model.Resource) model.Resource { r.Type = "rds"; return r }, true},
		{"name differs", func(r model.Resource) model.Resource { r.Name = "other"; return r }, true},
		{"instance type differs", func(r model.Resource) model.Resource { r.InstanceType = "m5.xlarge"; return r }, true},
		{"size differs", func(r model.Resource) model.Resource { r.SizeGB = 100; return r }, true},
		{"volume type differs", func(r model.Resource) model.Resource { r.VolumeType = "gp2"; return r }, true},
		{"region differs", func(r model.Resource) model.Resource { r.Region = "us-west-2"; return r }, true},
		{"case-insensitive fields don't count as changed", func(r model.Resource) model.Resource { r.InstanceType = "T3.MEDIUM"; return r }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resourceChanged(base, tc.mutate(base)); got != tc.want {
				t.Errorf("resourceChanged = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestModifiedSummaryLabelHighlightsEC2InstanceTypeChange(t *testing.T) {
	old := model.Resource{Type: "ec2", Name: "web", InstanceType: "t3.medium"}
	current := model.Resource{Type: "ec2", Name: "web", InstanceType: "m5.xlarge"}

	got := modifiedSummaryLabel(old, current)
	want := "web [EC2 t3.medium → m5.xlarge]"
	if got != want {
		t.Errorf("modifiedSummaryLabel = %q, want %q", got, want)
	}
}

func TestModifiedSummaryLabelFallsBackWhenInstanceTypeUnchanged(t *testing.T) {
	old := model.Resource{Type: "ec2", Name: "web", InstanceType: "t3.medium", Region: "us-east-1"}
	current := model.Resource{Type: "ec2", Name: "web", InstanceType: "t3.medium", Region: "us-west-2"}

	got := modifiedSummaryLabel(old, current)
	if got == "" {
		t.Error("expected a non-empty fallback label")
	}
	// Should not contain the EC2-instance-type-change arrow format since
	// the instance type itself didn't change.
	if got == "web [EC2 t3.medium → t3.medium]" {
		t.Error("should not render an instance-type arrow when the type didn't actually change")
	}
}
