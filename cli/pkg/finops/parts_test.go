package finops

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func gp2Volumes(addresses ...string) model.Infrastructure {
	infra := model.Infrastructure{Provider: "aws", Region: "us-east-1"}
	for _, a := range addresses {
		infra.Resources = append(infra.Resources, model.Resource{Type: "ebs", Name: "data", Address: a, VolumeType: "gp2", SizeGB: 100, Region: "us-east-1"})
	}
	return infra
}

func gp3Line(t *testing.T, infra model.Infrastructure) (Recommendation, []Recommendation) {
	t.Helper()
	recs, err := GenerateFinOpsRecommendations(infra, "../../../data/prices.json", "")
	if err != nil {
		t.Fatal(err)
	}
	var found []Recommendation
	for _, r := range recs {
		if r.Fix != nil && r.Fix.Flags["volume-type"] == "gp3" {
			found = append(found, r)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d gp3 lines, want 1: %+v", len(found), recs)
	}
	return found[0], recs
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Identical findings are one line with everyone's savings, whichever way
// the resources come to read the same.
func TestIdenticalFindingsSumTheirSavings(t *testing.T) {
	one, oneRecs := gp3Line(t, gp2Volumes("aws_ebs_volume.data[0]"))
	if one.ResourceCount() != 1 || one.Parts != nil || one.EstimatedSavings <= 0 {
		t.Fatalf("single line = %+v", one)
	}
	oneTotal := TotalEstimatedSavings(oneRecs)

	stacks := gp2Volumes("aws_ebs_volume.data", "aws_ebs_volume.data", "aws_ebs_volume.data")
	for i, s := range []string{"dev", "stage", "prod"} {
		stacks.Resources[i].StackPath = s
	}
	for name, infra := range map[string]model.Infrastructure{
		"count":              gp2Volumes("aws_ebs_volume.data[0]", "aws_ebs_volume.data[1]", "aws_ebs_volume.data[2]"),
		"same address":       stacks,
		"no address at all":  gp2Volumes("", "", ""),
		"nested in the tree": nested(gp2Volumes("aws_ebs_volume.data[0]", "aws_ebs_volume.data[1]", "aws_ebs_volume.data[2]")),
	} {
		line, recs := gp3Line(t, infra)
		if line.ResourceCount() != 3 || len(line.Fixes()) != 3 || !near(line.EstimatedSavings, 3*one.EstimatedSavings) {
			t.Errorf("%s: %d resources, %d fixes, $%v; want 3, 3, $%v", name, line.ResourceCount(), len(line.Fixes()), line.EstimatedSavings, 3*one.EstimatedSavings)
		}
		if got := TotalEstimatedSavings(recs); !near(got, 3*oneTotal) {
			t.Errorf("%s: total $%v, want $%v", name, got, 3*oneTotal)
		}
	}
}

func nested(infra model.Infrastructure) model.Infrastructure {
	infra.Resources[0].Children = infra.Resources[1:]
	infra.Resources = infra.Resources[:1]
	return infra
}

// The overlap cap still works resource by resource under a merged line.
func TestMergedLinesOverlapPerResource(t *testing.T) {
	var schedule, graviton Dedup
	for _, addr := range []string{"a[0]", "a[1]"} {
		rm := ResourceMonthly{Resource: model.Resource{Type: "ec2", Address: addr}, Monthly: 100}
		s := Recommendation{Resource: "a", Message: "schedule", EstimatedSavings: 60, Fix: &Fix{Flags: map[string]string{"hours-per-month": "1"}}}
		g := Recommendation{Resource: "a", Message: "graviton", EstimatedSavings: 20, Fix: &Fix{Flags: map[string]string{"instance-type": "x"}}}
		SetBasis(&s, rm)
		SetBasis(&g, rm)
		schedule.Add(s)
		graviton.Add(g)
	}
	recs := append(schedule.Recs, graviton.Recs...)
	if len(recs) != 2 || !near(SumEstimatedSavings(recs), 160) {
		t.Fatalf("recs = %+v", recs)
	}
	if got := TotalEstimatedSavings(recs); !near(got, 2*(100-40*0.8)) {
		t.Errorf("total = %v, want 136", got)
	}
}

// Severity stays the one of each finding, so the Cost Score doesn't move.
func TestMergedLineSeverity(t *testing.T) {
	var d Dedup
	for range 100 {
		d.Add(Recommendation{Resource: "a", Message: "m", EstimatedSavings: 10, Severity: severityFor(10)})
	}
	if len(d.Recs) != 1 || d.Recs[0].EstimatedSavings != 1000 || d.Recs[0].Severity != "low" {
		t.Errorf("merged = %+v", d.Recs)
	}
}

// A diff that adds one of three identical volumes counts one in the change
// and two in the rest.
func TestSplitSelectionSplitsAMergedLine(t *testing.T) {
	line, recs := gp3Line(t, gp2Volumes("v[0]", "v[1]", "v[2]"))
	each := line.EstimatedSavings / 3
	change, rest := SplitSelection(SelectForDisplay(recs, false), func(r Recommendation) bool { return r.BasisKey == "v[2]" })
	if !near(change.Total, each) || !near(rest.Total, 2*each) {
		t.Errorf("change $%v, rest $%v; want $%v and $%v", change.Total, rest.Total, each, 2*each)
	}
	if c, r := change.Entries[0], rest.Entries[0]; c.ResourceCount() != 1 || c.Fix.Target != "v[2]" || r.ResourceCount() != 2 {
		t.Errorf("change = %+v, rest = %+v", c, r)
	}
}
