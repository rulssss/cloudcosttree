package tree

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// what-if --iops sets the declared IOPS; pricing subtracts gp3's free 3,000
// (before 2026-12-02 the value was taken as already billable, so a gp3
// volume simulated at 10,000 IOPS was charged for all 10,000).
func TestWhatIfIOPSOnGP3ChargesOnlyAboveTheFreeBaseline(t *testing.T) {
	catalog, err := cost.LoadPriceCatalogForRegion("../../../data/prices.json", "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	infra := &model.Infrastructure{Resources: []model.Resource{
		{Type: "ebs", Name: "data", VolumeType: "gp3", SizeGB: 2000, IOPS: 3000},
	}}
	if _, _, _, err := applyFlag(infra, "iops", "10000", "data"); err != nil {
		t.Fatal(err)
	}
	h, err := catalog.HourlyRate(infra.Resources[0])
	if err != nil {
		t.Fatal(err)
	}
	// 2,000 GB x $0.08 + (10,000 - 3,000) x $0.005.
	if got, want := h*cost.HoursPerMonth, 2000*0.08+7000*0.005; math.Abs(got-want) > 0.01 {
		t.Errorf("monthly = %.2f, want %.2f", got, want)
	}
}
