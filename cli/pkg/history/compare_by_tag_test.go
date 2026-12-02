package history

import (
	"reflect"
	"strings"
	"testing"
)

func TestResolveTagGroup(t *testing.T) {
	cases := []struct {
		name string
		r    ResourceCost
		key  string
		want string
	}{
		{"key present with real value", ResourceCost{Tags: map[string]string{"team": "payments"}}, "team", "payments"},
		{"key present with empty string value -> empty group, not MissingTagLabel", ResourceCost{Tags: map[string]string{"team": ""}}, "team", ""},
		{"key absent from a non-nil Tags map -> MissingTagLabel", ResourceCost{Tags: map[string]string{"env": "prod"}}, "team", MissingTagLabel},
		{"nil Tags map (pre-field snapshot) -> MissingTagLabel", ResourceCost{Tags: nil}, "team", MissingTagLabel},
		{"tag key differs only by case -> MissingTagLabel (case-sensitive)", ResourceCost{Tags: map[string]string{"Team": "payments"}}, "team", MissingTagLabel},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveTagGroup(tc.r, tc.key)
			if got != tc.want {
				t.Errorf("resolveTagGroup() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAvailableTagKeys(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{{Tags: map[string]string{"team": "payments", "env": "prod"}}}}
	b := Snapshot{Resources: []ResourceCost{{Tags: map[string]string{"team": "platform", "owner": "alice"}}}}

	got := AvailableTagKeys(a, b)
	want := []string{"env", "owner", "team"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("AvailableTagKeys() = %v, want %v", got, want)
	}
}

func TestCompareByTag(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 60, Tags: map[string]string{"team": "payments"}},
		{Path: "db", Type: "rds", Monthly: 40, Tags: map[string]string{"team": "platform"}},
	}}
	b := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 90, Tags: map[string]string{"team": "payments"}},
		{Path: "db", Type: "rds", Monthly: 40, Tags: map[string]string{"team": "platform"}},
	}}

	result, err := CompareByTag(a, b, "team")
	if err != nil {
		t.Fatalf("CompareByTag() error = %v", err)
	}
	if len(result.Moved) != 0 || len(result.Added) != 0 || len(result.Removed) != 0 {
		t.Errorf("Moved/Added/Removed = %+v/%+v/%+v, want none", result.Moved, result.Added, result.Removed)
	}
	if len(result.Changed) != 1 || result.Changed[0].Path != "web" || result.Changed[0].Delta != 30 {
		t.Errorf("Changed = %+v, want one entry for %q with delta 30", result.Changed, "web")
	}
}

func TestCompareByTagGroupTotals(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{
		{Path: "p1", Type: "ec2", Monthly: 50, Tags: map[string]string{"team": "payments"}},
		{Path: "p2", Type: "ec2", Monthly: 30, Tags: map[string]string{"team": "payments"}},
		{Path: "pl1", Type: "rds", Monthly: 20, Tags: map[string]string{"team": "platform"}},
		{Path: "c1", Type: "s3", Monthly: 10, Tags: map[string]string{"team": "core"}},
	}}
	b := Snapshot{Resources: []ResourceCost{
		{Path: "p1", Type: "ec2", Monthly: 50, Tags: map[string]string{"team": "payments"}},
		{Path: "p2", Type: "ec2", Monthly: 30, Tags: map[string]string{"team": "payments"}},
		{Path: "pl1", Type: "rds", Monthly: 100, Tags: map[string]string{"team": "platform"}},
		{Path: "c1", Type: "s3", Monthly: 5, Tags: map[string]string{"team": "core"}},
	}}

	result, err := CompareByTag(a, b, "team")
	if err != nil {
		t.Fatalf("CompareByTag() error = %v", err)
	}
	if len(result.Groups) != 3 {
		t.Fatalf("len(Groups) = %d, want 3", len(result.Groups))
	}
	// Sorted by |Delta| descending: platform(80), core(-5), payments(0).
	wantOrder := []struct {
		group  string
		before float64
		after  float64
		delta  float64
	}{
		{"platform", 20, 100, 80},
		{"core", 10, 5, -5},
		{"payments", 80, 80, 0},
	}
	for i, want := range wantOrder {
		got := result.Groups[i]
		if got.Group != want.group || got.Before != want.before || got.After != want.after || got.Delta != want.delta {
			t.Errorf("Groups[%d] = %+v, want %+v", i, got, want)
		}
	}
}

func TestCompareByTagReallocation(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 60, Tags: map[string]string{"team": "payments"}},
	}}
	b := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 60, Tags: map[string]string{"team": "platform"}},
	}}

	result, err := CompareByTag(a, b, "team")
	if err != nil {
		t.Fatalf("CompareByTag() error = %v", err)
	}
	if len(result.Changed) != 0 || len(result.Added) != 0 || len(result.Removed) != 0 {
		t.Errorf("Changed/Added/Removed = %+v/%+v/%+v, want none", result.Changed, result.Added, result.Removed)
	}
	if len(result.Moved) != 1 {
		t.Fatalf("len(Moved) = %d, want 1", len(result.Moved))
	}
	m := result.Moved[0]
	if m.Path != "web" || m.FromGroup != "payments" || m.ToGroup != "platform" || m.BeforeMonthly != 60 || m.AfterMonthly != 60 {
		t.Errorf("Moved[0] = %+v, want web payments->platform 60->60", m)
	}
}

func TestCompareByTagReallocatedAndCostChangedSameWindow(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 60, Tags: map[string]string{"team": "payments"}},
	}}
	b := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 90, Tags: map[string]string{"team": "platform"}},
	}}

	result, err := CompareByTag(a, b, "team")
	if err != nil {
		t.Fatalf("CompareByTag() error = %v", err)
	}
	if len(result.Changed) != 0 {
		t.Errorf("Changed = %+v, want none — a moved resource must never also appear in Changed", result.Changed)
	}
	if len(result.Moved) != 1 {
		t.Fatalf("len(Moved) = %d, want 1", len(result.Moved))
	}
	m := result.Moved[0]
	if m.BeforeMonthly != 60 || m.AfterMonthly != 90 {
		t.Errorf("Moved[0] BeforeMonthly/AfterMonthly = %v/%v, want 60/90", m.BeforeMonthly, m.AfterMonthly)
	}
}

func TestCompareByTagGenuineAddVsMove(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{}}
	b := Snapshot{Resources: []ResourceCost{
		{Path: "new-svc", Type: "lambda_function", Monthly: 100, Tags: map[string]string{"team": "payments"}},
	}}

	result, err := CompareByTag(a, b, "team")
	if err != nil {
		t.Fatalf("CompareByTag() error = %v", err)
	}
	if len(result.Moved) != 0 {
		t.Errorf("Moved = %+v, want none — a brand new resource is an Add, not a Move", result.Moved)
	}
	if len(result.Added) != 1 || result.Added[0].Path != "new-svc" || result.Added[0].Group != "payments" || result.Added[0].Delta != 100 {
		t.Errorf("Added = %+v, want one entry for new-svc in group payments with delta 100", result.Added)
	}
}

func TestCompareByTagGenuineRemove(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{
		{Path: "old-svc", Type: "ec2", Monthly: 50, Tags: map[string]string{"team": "platform"}},
	}}
	b := Snapshot{Resources: []ResourceCost{}}

	result, err := CompareByTag(a, b, "team")
	if err != nil {
		t.Fatalf("CompareByTag() error = %v", err)
	}
	if len(result.Moved) != 0 {
		t.Errorf("Moved = %+v, want none — a fully removed resource is a Remove, not a Move", result.Moved)
	}
	if len(result.Removed) != 1 || result.Removed[0].Path != "old-svc" || result.Removed[0].Group != "platform" || result.Removed[0].Delta != -50 {
		t.Errorf("Removed = %+v, want one entry for old-svc in group platform with delta -50", result.Removed)
	}
}

func TestCompareByTagChangedInPlace(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 60, InstanceType: "m5.large", Tags: map[string]string{"team": "payments"}},
	}}
	b := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 90, InstanceType: "m5.xlarge", Tags: map[string]string{"team": "payments"}},
	}}

	result, err := CompareByTag(a, b, "team")
	if err != nil {
		t.Fatalf("CompareByTag() error = %v", err)
	}
	if len(result.Changed) != 1 {
		t.Fatalf("len(Changed) = %d, want 1", len(result.Changed))
	}
	c := result.Changed[0]
	if c.Group != "payments" || c.Delta != 30 || c.Cause != "config" {
		t.Errorf("Changed[0] = %+v, want group payments, delta 30, cause config", c)
	}
}

func TestCompareByTagMissingKeyOnOneSnapshot(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 60, Tags: map[string]string{"team": "payments"}},
	}}
	b := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 60, Tags: map[string]string{"env": "prod"}},
	}}

	result, err := CompareByTag(a, b, "team")
	if err != nil {
		t.Fatalf("CompareByTag() error = %v, want success — at least one side has real data for this key", err)
	}
	if len(result.Moved) != 1 || result.Moved[0].ToGroup != MissingTagLabel {
		t.Errorf("Moved = %+v, want one entry moving into %q", result.Moved, MissingTagLabel)
	}
}

func TestCompareByTagMissingKeyOnBothSnapshots(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 60, Tags: map[string]string{"env": "prod"}},
	}}
	b := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 90, Tags: map[string]string{"env": "staging"}},
	}}

	_, err := CompareByTag(a, b, "team")
	if err == nil {
		t.Fatal("CompareByTag() error = nil, want a zero-match error")
	}
	if !strings.Contains(err.Error(), "team") {
		t.Errorf("error %q does not mention the offending key %q", err.Error(), "team")
	}
}

func TestCompareByTagUntaggedIsExplicitBucket(t *testing.T) {
	a := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 60, Tags: map[string]string{"team": "payments"}},
		{Path: "orphan", Type: "s3", Monthly: 20, Tags: nil},
	}}
	b := Snapshot{Resources: []ResourceCost{
		{Path: "web", Type: "ec2", Monthly: 60, Tags: map[string]string{"team": "payments"}},
		{Path: "orphan", Type: "s3", Monthly: 20, Tags: nil},
	}}

	result, err := CompareByTag(a, b, "team")
	if err != nil {
		t.Fatalf("CompareByTag() error = %v", err)
	}
	var found bool
	for _, g := range result.Groups {
		if g.Group == MissingTagLabel {
			found = true
			if g.Before != 20 || g.After != 20 {
				t.Errorf("MissingTagLabel group = %+v, want before/after 20", g)
			}
		}
	}
	if !found {
		t.Error("Groups has no MissingTagLabel entry — untagged resources must not be silently dropped from the totals")
	}
}
