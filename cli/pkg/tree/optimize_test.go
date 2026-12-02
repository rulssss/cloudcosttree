package tree

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
)

func TestBuildOptimizeChangesFiltersToSafeFixesOnly(t *testing.T) {
	recs := []finops.Recommendation{
		{Resource: "a", Fix: &finops.Fix{Target: "a", Flags: map[string]string{"volume-type": "gp3"}}},
		{Resource: "b", Fix: nil},
		{Resource: "c", Fix: &finops.Fix{Target: "c", Flags: map[string]string{"instance-type": "m6g.large"}, NeedsReview: true}},
		{Resource: "d", Fix: &finops.Fix{Target: "d", Remove: true}},
	}

	applied, skipped := BuildOptimizeChanges(recs)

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

	applied, skipped := BuildOptimizeChanges(recs)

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

	applied, _ := BuildOptimizeChanges(recs)

	if len(applied) != 1 || !applied[0].Remove {
		t.Fatalf("applied = %+v, want a single Remove change (first-Remove-wins)", applied)
	}
}

func TestBuildOptimizeChangesEmptyInputReturnsNoApplied(t *testing.T) {
	applied, skipped := BuildOptimizeChanges(nil)
	if len(applied) != 0 || len(skipped) != 0 {
		t.Errorf("applied=%+v skipped=%+v, want both empty for nil input", applied, skipped)
	}
}
