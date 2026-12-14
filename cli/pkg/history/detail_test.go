package history

import (
	"encoding/json"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestBuildSnapshotRecordsDetail(t *testing.T) {
	breakdown := cost.Breakdown{
		Monthly: 30,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.micro"}, Monthly: 30},
			{Resource: model.Resource{Name: "odd", Type: "ec2", InstanceType: "x9.huge"}, Unavailable: true, UnavailableReason: "no rate"},
		},
	}
	recs := []finops.Recommendation{
		{Resource: "web", Message: "downsize", EstimatedSavings: 12.5, Severity: "medium", Category: finops.CategoryCost},
	}
	snap := BuildSnapshot("s", "infra.tf", model.Infrastructure{}, breakdown, recs, nil, "")

	if !snap.HasDetail() {
		t.Fatalf("a new snapshot must record detail (schema %d)", snap.SchemaVersion)
	}
	if snap.UnpricedCount != 1 {
		t.Errorf("UnpricedCount = %d, want 1", snap.UnpricedCount)
	}
	if len(snap.Recommendations) != 1 || snap.Recommendations[0].EstimatedSavings != 12.5 || snap.Recommendations[0].Category != finops.CategoryCost {
		t.Errorf("Recommendations = %+v", snap.Recommendations)
	}

	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var back Snapshot
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !back.HasDetail() || back.UnpricedCount != 1 || len(back.Recommendations) != 1 {
		t.Errorf("round trip lost detail: %+v", back)
	}
}

// A snapshot saved before schema_version existed must still load, and must
// read as "detail unknown", never as "fully priced, no recommendations".
func TestOldSnapshotHasNoDetail(t *testing.T) {
	old := `{"name":"old","saved_at":"2026-10-01T00:00:00Z","source_path":"infra.tf","total_monthly":42,"resource_count":3,"potential_savings":7,"recommendation_count":2,"policy_violations":0,"score_numeric":80,"score_grade":"B"}`
	var snap Snapshot
	if err := json.Unmarshal([]byte(old), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.HasDetail() {
		t.Error("an old snapshot must not claim to have detail")
	}
	if snap.PotentialSavings != 7 || snap.TotalMonthly != 42 {
		t.Errorf("old totals not kept: %+v", snap)
	}
}
