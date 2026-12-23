package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// node is one resource's own cost in an uncollapsed breakdown.
func node(r model.Resource, monthly float64, children ...cost.Breakdown) cost.Breakdown {
	return cost.Breakdown{Resource: r, Monthly: monthly, Children: children}
}

func scopeBreakdown(nodes ...cost.Breakdown) cost.Breakdown {
	return cost.Breakdown{Children: nodes}
}

func costRec(r model.Resource, msg string, savings, basisMonthly float64) finops.Recommendation {
	rec := finops.Recommendation{Resource: r.Name, Message: msg, EstimatedSavings: savings, Category: finops.CategoryCost, Severity: "medium"}
	finops.SetBasis(&rec, finops.ResourceMonthly{Resource: r, Monthly: basisMonthly})
	return rec
}

func TestChangeScopeAddedModifiedUnchanged(t *testing.T) {
	keep := model.Resource{Type: "ec2", Name: "keep", InstanceType: "m5.large"}
	grow := model.Resource{Type: "ec2", Name: "grow", InstanceType: "m5.large"}
	db := model.Resource{Type: "rds", Name: "db", InstanceType: "db.m5.large"}
	tagged := model.Resource{Type: "ec2", Name: "tagged", InstanceType: "t3.small"}
	grown := grow
	grown.InstanceType = "m5.4xlarge"
	dbMultiAZ := db
	dbMultiAZ.MultiAZ = true // no labelled field changes, its cost does
	retagged := tagged
	retagged.Tags = map[string]string{"Owner": "team-x"} // no cost effect
	added := model.Resource{Type: "rds", Name: "new-db", InstanceType: "db.r5.large"}

	scope := NewChangeScope(
		scopeBreakdown(node(keep, 70), node(grow, 70), node(db, 100), node(tagged, 15)),
		scopeBreakdown(node(keep, 70), node(grown, 560), node(dbMultiAZ, 200), node(retagged, 15), node(added, 180)),
	)
	cases := []struct {
		r    model.Resource
		want bool
	}{{keep, false}, {grown, true}, {dbMultiAZ, true}, {retagged, false}, {added, true}}
	for _, c := range cases {
		if got := scope.Contains(costRec(c.r, "x", 1, 10)); got != c.want {
			t.Errorf("Contains(%s) = %v, want %v (same rule as the change summary)", c.r.Name, got, c.want)
		}
	}
	if scope.Empty() {
		t.Error("Empty() = true, want false")
	}
}

func TestChangeScopeChildrenAndAddresses(t *testing.T) {
	vol := model.Resource{Type: "ebs", Name: "data", VolumeType: "gp2", SizeGB: 100, Address: "aws_ebs_volume.data"}
	vm := model.Resource{Type: "ec2", Name: "vm", InstanceType: "m5.large", Address: "aws_instance.vm"}
	vol2 := vol
	vol2.VolumeType = "io1"

	scope := NewChangeScope(scopeBreakdown(node(vm, 70, node(vol, 10))), scopeBreakdown(node(vm, 70, node(vol2, 65))))
	if scope.Contains(costRec(vm, "x", 1, 10)) {
		t.Error("parent whose only change is in a child must not be in the change")
	}
	if !scope.Contains(costRec(vol2, "x", 1, 10)) {
		t.Error("modified child must be in the change")
	}

	// Same type/name under two module addresses: only the changed one counts.
	a := model.Resource{Type: "ec2", Name: "app", InstanceType: "t3.small", Address: "module.a.aws_instance.app"}
	b := model.Resource{Type: "ec2", Name: "app", InstanceType: "t3.small", Address: "module.b.aws_instance.app"}
	b2 := b
	b2.InstanceType = "t3.large"
	scope = NewChangeScope(scopeBreakdown(node(a, 15), node(b, 15)), scopeBreakdown(node(a, 15), node(b2, 60)))
	if scope.Contains(costRec(a, "x", 1, 10)) || !scope.Contains(costRec(b2, "x", 1, 10)) {
		t.Error("module-addressed resources must be matched by address")
	}
}

func TestChangeScopeNoChangeAndRemovalOnly(t *testing.T) {
	r := model.Resource{Type: "ec2", Name: "web", InstanceType: "m5.large"}
	gone := model.Resource{Type: "ec2", Name: "old", InstanceType: "m4.large"}
	if s := NewChangeScope(scopeBreakdown(node(r, 70)), scopeBreakdown(node(r, 70))); !s.Empty() {
		t.Error("identical infra: scope must be empty")
	}
	s := NewChangeScope(scopeBreakdown(node(r, 70), node(gone, 73)), scopeBreakdown(node(r, 70)))
	if !s.Empty() || s.Contains(costRec(r, "x", 1, 10)) {
		t.Error("removal-only diff: nothing in the current infra is in the change")
	}
}

func TestChangeScopeReservedGroupAndNoBasis(t *testing.T) {
	old := model.Resource{Type: "ec2", Name: "a", InstanceType: "m5.large"}
	added := model.Resource{Type: "ec2", Name: "b", InstanceType: "m5.large"}
	scope := NewChangeScope(scopeBreakdown(node(old, 70)), scopeBreakdown(node(old, 70), node(added, 70)))

	group := finops.Recommendation{Category: finops.CategoryCost, ReservedGroupKey: [2]string{"ec2", "m5.large"}, EstimatedSavings: 5}
	if !scope.Contains(group) {
		t.Error("RI group finding must be in the change when the change adds a resource of that group")
	}
	other := finops.Recommendation{Category: finops.CategoryCost, ReservedGroupKey: [2]string{"ec2", "c5.large"}, EstimatedSavings: 5}
	if scope.Contains(other) {
		t.Error("RI group finding for an untouched group must not be in the change")
	}
	if scope.Contains(finops.Recommendation{Category: finops.CategoryCost, EstimatedSavings: 5}) {
		t.Error("a finding with no resource and no group must not be in the change")
	}
}

// diffFixture: api grows (in change), legacy untouched (rest).
func diffFixture() (cost.Breakdown, cost.Breakdown, finops.Selection) {
	api := model.Resource{Type: "ec2", Name: "api", InstanceType: "m5.large"}
	legacy := model.Resource{Type: "ec2", Name: "legacy", InstanceType: "m4.large"}
	api2 := api
	api2.InstanceType = "m5.4xlarge"
	recs := []finops.Recommendation{
		costRec(api2, "Graviton", 100, 560),
		costRec(legacy, "Previous generation", 6, 80),
		costRec(legacy, "Reserved", 20, 80),
	}
	finops.SortByImpact(recs)
	base := scopeBreakdown(node(api, 70), node(legacy, 80))
	base.Monthly = 150
	cur := scopeBreakdown(node(api2, 560), node(legacy, 80))
	cur.Monthly = 640
	return base, cur, finops.SelectForDisplay(recs, false)
}

func TestSplitSelectionTotalsAddUp(t *testing.T) {
	base, cur, sel := diffFixture()
	change, rest := finops.SplitSelection(sel, NewChangeScope(base, cur).Contains)
	if len(change.Entries) != 1 || change.Entries[0].Resource != "api" {
		t.Fatalf("change entries = %+v, want only api", change.Entries)
	}
	if rest.CostCount() != 2 || change.CostCount() != 1 {
		t.Errorf("CostCount change/rest = %d/%d, want 1/2", change.CostCount(), rest.CostCount())
	}
	if diff := change.Total + rest.Total - sel.Total; diff > 0.001 || diff < -0.001 {
		t.Errorf("change %.2f + rest %.2f != whole %.2f (different resources never overlap)", change.Total, rest.Total, sel.Total)
	}
}

func comparisonDoc(base, cur cost.Breakdown, sel finops.Selection) export.Document {
	infra := model.Infrastructure{Name: "staging", Provider: "aws"}
	return BuildComparisonDocument(infra, base, infra, cur, "base.tf", "pr.tf", sel, sel.All, nil, false, false)
}

func TestBuildComparisonDocumentSplitsFinOps(t *testing.T) {
	base, cur, sel := diffFixture()
	doc := comparisonDoc(base, cur, sel)

	if doc.Tables[0].Title != "Changes Summary" || doc.Tables[1].Title != finopsChangeTitle || !doc.Tables[1].Open {
		t.Fatalf("tables[0..1] = %q/%q open=%v, want Changes Summary then the open change section", doc.Tables[0].Title, doc.Tables[1].Title, doc.Tables[1].Open)
	}
	if len(doc.Tables[1].Rows) != 1 || doc.Tables[1].Rows[0].Cells[0] != "api" {
		t.Errorf("change table rows = %+v, want only api", doc.Tables[1].Rows)
	}
	last := doc.Tables[len(doc.Tables)-1]
	if last.Title != finopsRestTitle || last.Open || len(last.Rows) != 2 {
		t.Errorf("last table = %q open=%v rows=%d, want folded rest section with 2 rows", last.Title, last.Open, len(last.Rows))
	}

	kv := map[string]string{}
	for _, s := range doc.Summary {
		kv[s.Key] = s.Value
	}
	if kv[finopsChangeSummaryKey] != "$100.00/month" {
		t.Errorf("%s = %q, want $100.00/month", finopsChangeSummaryKey, kv[finopsChangeSummaryKey])
	}
	if !strings.Contains(kv[finopsRestSummaryKey], "(2 recommendations)") {
		t.Errorf("%s = %q, want the rest's count", finopsRestSummaryKey, kv[finopsRestSummaryKey])
	}
	if _, old := kv["FinOps Potential Savings"]; old {
		t.Error("diff summary must not also show the whole-infrastructure headline")
	}

	j := doc.JSON.(comparisonJSON)
	if j.FinOpsChange == nil || len(j.FinOpsChange.Recommendations) != 1 || j.FinOpsChange.PotentialSavingsUSD != 100 {
		t.Fatalf("finops_change = %+v, want api only, $100", j.FinOpsChange)
	}
	if j.FinOps == nil || len(j.FinOps.Recommendations) != 3 {
		t.Fatalf("finops (whole) = %+v, want all 3 kept", j.FinOps)
	}
	for _, r := range j.FinOps.Recommendations {
		if r.InChange == nil || *r.InChange != (r.Resource == "api") {
			t.Errorf("%s in_change = %v, want %v", r.Resource, r.InChange, r.Resource == "api")
		}
	}

	var csvTitles []string
	for _, c := range doc.CSV {
		csvTitles = append(csvTitles, c.Title)
	}
	got := strings.Join(csvTitles, "|")
	if !strings.Contains(got, "FinOps Recommendations|"+finopsChangeCSVTitle) {
		t.Errorf("CSV tables = %s, want the whole FinOps table kept plus the change one", got)
	}
}

func TestBuildComparisonDocumentNothingInChange(t *testing.T) {
	_, cur, sel := diffFixture()
	doc := comparisonDoc(cur, cur, sel) // identical: nothing changed
	if doc.Tables[1].Title != finopsChangeTitle || doc.Tables[1].Rows[0].Cells[1] != finopsChangeNothing {
		t.Errorf("change table = %+v, want the 'none found' row", doc.Tables[1])
	}
	for _, s := range doc.Summary {
		if s.Key == finopsChangeSummaryKey && s.Value != "none found" {
			t.Errorf("%s = %q, want none found", s.Key, s.Value)
		}
	}
	if j := doc.JSON.(comparisonJSON); j.FinOpsChange != nil {
		t.Errorf("finops_change = %+v, want omitted", j.FinOpsChange)
	}
}

func TestBuildComparisonDocumentNoFinOpsAtAll(t *testing.T) {
	r := model.Resource{Type: "sqs", Name: "q"}
	doc := comparisonDoc(scopeBreakdown(node(r, 1)), scopeBreakdown(node(r, 1)), finops.SelectForDisplay(nil, false))
	for _, tb := range doc.Tables {
		if strings.HasPrefix(tb.Title, "FinOps") {
			t.Errorf("unexpected FinOps table %q with no recommendations", tb.Title)
		}
	}
}

func TestRenderPRCommentChangeSectionOpen(t *testing.T) {
	base, cur, sel := diffFixture()
	var buf bytes.Buffer
	if err := export.Render(comparisonDoc(base, cur, sel), export.FormatPRComment, &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "<details open>\n<summary>"+finopsChangeTitle) {
		t.Error("change section must render expanded")
	}
	if !strings.Contains(out, "<details>\n<summary>"+finopsRestTitle) {
		t.Error("rest section must render folded")
	}
	if strings.Index(out, finopsChangeTitle) > strings.Index(out, "Current Tree") {
		t.Error("change section must come before the tree")
	}
}

func TestRenderFinOpsForChangeConsole(t *testing.T) {
	base, cur, sel := diffFixture()
	var buf bytes.Buffer
	if !RenderFinOpsForChange(&buf, sel, NewChangeScope(base, cur), "pr.tf") {
		t.Fatal("printed nothing")
	}
	out := buf.String()
	for _, want := range []string{"FINOPS — IN THIS CHANGE (Potential savings: ~$100.00/month)", "• api", "Rest of the infrastructure: 2 more recommendations", "cloudcosttree analyze pr.tf"} {
		if !strings.Contains(out, want) {
			t.Errorf("console output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "• legacy") {
		t.Error("rest recommendations must be summed up, not listed")
	}

	buf.Reset()
	RenderFinOpsForChange(&buf, sel, NewChangeScope(cur, cur), "pr.tf")
	if !strings.Contains(buf.String(), finopsChangeNothing) {
		t.Errorf("no-change diff must say nothing was found on the change:\n%s", buf.String())
	}

	buf.Reset()
	if RenderFinOpsForChange(&buf, finops.SelectForDisplay(nil, false), NewChangeScope(base, cur), "pr.tf") || buf.Len() != 0 {
		t.Error("nothing to report: must print nothing")
	}
}

func TestRenderFinOpsForChangeRestGovernanceOnly(t *testing.T) {
	bucket := model.Resource{Type: "s3", Name: "assets"}
	svc := model.Resource{Type: "ecs_service", Name: "api"}
	gov := finops.Recommendation{Resource: "assets [S3]", Message: "Add a lifecycle rule", Category: finops.CategoryGovernance, Topic: "s3-lifecycle", Severity: "info"}
	finops.SetBasis(&gov, finops.ResourceMonthly{Resource: bucket})
	sel := finops.SelectForDisplay([]finops.Recommendation{gov}, false)
	svc2 := svc
	var buf bytes.Buffer
	RenderFinOpsForChange(&buf, sel, NewChangeScope(scopeBreakdown(node(svc, 9), node(bucket, 1)), scopeBreakdown(node(svc2, 36), node(bucket, 1))), "pr.json")
	out := strings.Join(strings.Fields(buf.String()), " ") // undo console wrapping
	if !strings.Contains(out, "no cost savings found, 1 governance improvement. Details: cloudcosttree analyze pr.json") {
		t.Errorf("rest's governance findings must still be pointed to:\n%s", out)
	}
}
