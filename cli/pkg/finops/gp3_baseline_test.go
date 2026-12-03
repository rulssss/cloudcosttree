package finops

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// An io1 volume re-priced as gp3 keeps its declared IOPS, and gp3 includes
// 3,000 of them free: the savings must count that (before 2026-12-02 the
// re-priced gp3 was charged for every IOPS, understating the savings).
func TestIO1ToGP3SavingsCountGP3sFreeBaseline(t *testing.T) {
	catalog, err := cost.LoadPriceCatalogForRegion("../../../data/prices.json", "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	r := model.Resource{Type: "ebs", Name: "db", VolumeType: "io1", SizeGB: 2000, IOPS: 10000}
	h, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatal(err)
	}
	rec := ruleProvisionedIOPSToGP3(resourceMonthly{Resource: r, Monthly: h * cost.HoursPerMonth, Catalog: catalog}, catalog)
	if rec == nil {
		t.Fatal("no io1 -> gp3 recommendation")
	}
	// io1: 2,000 x $0.125 + 10,000 x $0.065 = $900. gp3: 2,000 x $0.08 +
	// (10,000 - 3,000 free) x $0.005 = $195.
	if want := 900.0 - 195.0; math.Abs(rec.EstimatedSavings-want) > 0.01 {
		t.Errorf("savings = %.2f, want %.2f", rec.EstimatedSavings, want)
	}
}
