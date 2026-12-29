package tree

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestBuildOptimizeChangesFiltersToSafeFixesOnly(t *testing.T) {
	recs := []finops.Recommendation{
		{Resource: "a", Fix: &finops.Fix{Target: "a", Flags: map[string]string{"volume-type": "gp3"}}},
		{Resource: "b", Fix: nil},
		{Resource: "c", Fix: &finops.Fix{Target: "c", Flags: map[string]string{"instance-type": "m6g.large"}, NeedsReview: true}},
		{Resource: "d", Fix: &finops.Fix{Target: "d", Remove: true}},
	}

	applied, skipped, _ := BuildOptimizeChanges(infraNaming(recs), recs)

	if len(applied) != 2 {
		t.Fatalf("len(applied) = %d, want 2 (a and d)", len(applied))
	}
	if len(skipped) != 2 {
		t.Fatalf("len(skipped) = %d, want 2 (b: no Fix, c: NeedsReview)", len(skipped))
	}
	if skipped[0].Resource != "b" || skipped[1].Resource != "c" {
		t.Errorf("skipped = %+v, want [b, c] in original order", skipped)
	}

	if applied[0].Target != "a" || applied[0].Flags["volume-type"] != "gp3" {
		t.Errorf("applied[0] = %+v, want target=a volume-type=gp3", applied[0])
	}
	if !applied[1].Remove || applied[1].Target != "d" {
		t.Errorf("applied[1] = %+v, want a Remove change for target=d", applied[1])
	}
}

func TestBuildOptimizeChangesMergesSameTargetFlagFixes(t *testing.T) {
	recs := []finops.Recommendation{
		{Resource: "web (old-gen)", Fix: &finops.Fix{Target: "web", Flags: map[string]string{"instance-type": "t3.large"}}},
		{Resource: "web (non-prod)", Fix: &finops.Fix{Target: "web", Flags: map[string]string{"hours-per-month": "173"}}},
	}

	applied, skipped, _ := BuildOptimizeChanges(infraNaming(recs), recs)

	if len(skipped) != 0 {
		t.Fatalf("skipped = %+v, want none", skipped)
	}
	if len(applied) != 1 {
		t.Fatalf("len(applied) = %d, want 1 (both fixes merged into one TargetChange for 'web')", len(applied))
	}
	if applied[0].Flags["instance-type"] != "t3.large" || applied[0].Flags["hours-per-month"] != "173" {
		t.Errorf("applied[0].Flags = %+v, want both instance-type and hours-per-month present", applied[0].Flags)
	}
}

func TestBuildOptimizeChangesFirstRemoveWinsOnConflict(t *testing.T) {
	recs := []finops.Recommendation{
		{Resource: "vol (orphaned)", Fix: &finops.Fix{Target: "vol", Remove: true}},
		{Resource: "vol (gp2)", Fix: &finops.Fix{Target: "vol", Flags: map[string]string{"volume-type": "gp3"}}},
	}

	applied, _, _ := BuildOptimizeChanges(infraNaming(recs), recs)

	if len(applied) != 1 || !applied[0].Remove {
		t.Fatalf("applied = %+v, want a single Remove change (first-Remove-wins)", applied)
	}
}

func TestBuildOptimizeChangesEmptyInputReturnsNoApplied(t *testing.T) {
	applied, skipped, _ := BuildOptimizeChanges(model.Infrastructure{}, nil)
	if len(applied) != 0 || len(skipped) != 0 {
		t.Errorf("applied=%+v skipped=%+v, want both empty for nil input", applied, skipped)
	}
}

// infraNaming has one resource per distinct target of recs.
func infraNaming(recs []finops.Recommendation) model.Infrastructure {
	var infra model.Infrastructure
	seen := map[string]bool{}
	for _, r := range recs {
		if r.Fix != nil && !seen[r.Fix.Target] {
			seen[r.Fix.Target] = true
			infra.Resources = append(infra.Resources, model.Resource{Name: r.Fix.Target})
		}
	}
	return infra
}

// The same address in two stacks gets its fix in each one; a name two
// resources share, with no stack to tell them apart, is left out instead of
// failing the rest.
func TestOptimizeTargetsSharedByResources(t *testing.T) {
	vol := func(stack string) model.Resource {
		return model.Resource{Type: "ebs", Name: "data", Address: "aws_ebs_volume.data", StackPath: stack, VolumeType: "gp2", SizeGB: 500}
	}
	infra := model.Infrastructure{Provider: "aws", Region: "us-east-1", Resources: []model.Resource{
		vol("live/dev"), vol("live/prod"),
		{Type: "ebs", Name: "vol", ModulePath: "module.a", VolumeType: "gp2", SizeGB: 100},
		{Type: "ebs", Name: "vol", ModulePath: "module.b", VolumeType: "gp2", SizeGB: 100},
	}}
	fix := func(target, stack string) finops.Recommendation {
		return finops.Recommendation{Fix: &finops.Fix{Target: target, StackPath: stack, Flags: map[string]string{"volume-type": "gp3"}}}
	}
	applied, _, unresolved := BuildOptimizeChanges(infra, []finops.Recommendation{
		fix("aws_ebs_volume.data", "live/prod"), fix("aws_ebs_volume.data", "live/dev"), fix("vol", ""), fix("vol", ""),
	})
	if len(applied) != 2 || len(unresolved) != 2 {
		t.Fatalf("applied %+v, %d unresolved; want both stacks and the two vol left out", applied, len(unresolved))
	}
	rep, err := RunWhatIfScenario(infra, applied, "../../../data/prices.json", "")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"gp3", "gp3", "gp2", "gp2"} {
		if got := rep.SimulatedInfra.Resources[i].VolumeType; got != want {
			t.Errorf("resource %d is %s, want %s", i, got, want)
		}
	}
	// The JSON names the same ones, for whoever builds the scenario from it.
	line := fix("aws_ebs_volume.data", "live/prod")
	line.Parts = []finops.Recommendation{fix("aws_ebs_volume.data", "live/prod"), fix("vol", ""), fix("aws_ebs_volume.data", "live/dev"), fix("vol", "")}
	_, _, _, payload, _ := buildFinOpsSection(infra, finops.Selection{Entries: []finops.Recommendation{line}})
	got := payload.Recommendations[0]
	if got.Target != "aws_ebs_volume.data#2" || strings.Join(got.MoreTargets, " ") != "vol aws_ebs_volume.data#1 vol" || strings.Join(got.UnresolvedTargets, " ") != "vol vol" {
		t.Errorf("JSON targets = %+v", got)
	}
	remove := []finops.Recommendation{{Fix: &finops.Fix{Target: "aws_ebs_volume.data", StackPath: "live/dev", Remove: true}}}
	if applied, _, unresolved := BuildOptimizeChanges(infra, remove); len(applied) != 0 || len(unresolved) != 1 {
		t.Errorf("a shared removal must be left out: %+v", applied)
	}
}

// A line ranked by one volume's saving can bring another volume's gp3 change
// before that volume's own removal: the removal still wins. What can't be
// told apart is reported by its own name, not the line's.
func TestOptimizeRemovalWinsAndUnresolvedAreNamed(t *testing.T) {
	infra := model.Infrastructure{Resources: []model.Resource{
		{Name: "data", Address: "data[0]"}, {Name: "data", Address: "data[1]"}, {Name: "x", Address: "dup"}, {Name: "x", Address: "dup"},
	}}
	gp3 := func(target string) *finops.Fix {
		return &finops.Fix{Target: target, Flags: map[string]string{"volume-type": "gp3"}}
	}
	applied, _, unresolved := BuildOptimizeChanges(infra, []finops.Recommendation{
		{Fix: gp3("data[0]"), Parts: []finops.Recommendation{{Fix: gp3("data[0]")}, {Fix: gp3("data[1]")}, {Fix: gp3("dup")}}},
		{Fix: &finops.Fix{Target: "data[1]", Remove: true}},
	})
	if len(applied) != 2 || applied[0].Remove || !applied[1].Remove || applied[1].Target != "data[1]" || len(applied[1].Flags) != 0 {
		t.Errorf("applied = %+v, want gp3 on data[0] and data[1] removed", applied)
	}
	if len(unresolved) != 1 || unresolved[0].Target != "dup" {
		t.Errorf("unresolved = %+v, want dup alone", unresolved)
	}
}
