package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestCrossAZSyntheticResourcePricedAndRanged(t *testing.T) {
	cat := &PriceCatalog{crossAZDataPricePerGB: 0.01}

	r := model.Resource{
		Type:                "cross_az_data_transfer",
		Name:                "cross-az",
		CrossAZDataGB:       2000, // both directions already summed
		CrossAZDataGBStdDev: 300,
	}

	hourly, err := cat.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	wantMonthly := 2000 * 0.01 // $20/month
	if got := hourly * float64(HoursPerMonth); math.Abs(got-wantMonthly) > 1e-6 {
		t.Errorf("monthly = %v, want %v", got, wantMonthly)
	}

	sd := cat.DataTransferMonthlyStdDev(r)
	if math.Abs(sd-300*0.01) > 1e-9 {
		t.Errorf("DataTransferMonthlyStdDev = %v, want %v", sd, 3.0)
	}

	// A non-synthetic resource carrying the field is intentionally NOT priced
	// for cross-AZ (no such resource exists today, but the guard is real).
	other := model.Resource{Type: "ec2", InstanceType: "t3.micro", OS: "linux", CrossAZDataGB: 2000}
	other2 := other
	other2.CrossAZDataGB = 0
	h1, _ := (&PriceCatalog{ec2HourlyUSD: map[string]float64{"t3.micro": 0.01}, osHourlyMultiplier: map[string]float64{"linux": 1}, crossAZDataPricePerGB: 0.01}).HourlyRate(other)
	h2, _ := (&PriceCatalog{ec2HourlyUSD: map[string]float64{"t3.micro": 0.01}, osHourlyMultiplier: map[string]float64{"linux": 1}, crossAZDataPricePerGB: 0.01}).HourlyRate(other2)
	if h1 != h2 {
		t.Errorf("cross-AZ GB on a non-synthetic resource changed its price (%v vs %v)", h1, h2)
	}
}

func TestCrossAZSyntheticResourceReachesHeadlineTotalAndRange(t *testing.T) {
	cat := &PriceCatalog{
		ec2HourlyUSD:          map[string]float64{"t3.micro": 0.0104},
		osHourlyMultiplier:    map[string]float64{"linux": 1},
		crossAZDataPricePerGB: 0.01,
	}
	calc := NewCalculator(cat)

	infra := model.Infrastructure{Resources: []model.Resource{
		{Type: "ec2", Name: "web", InstanceType: "t3.micro", OS: "linux"},
		{Type: "cross_az_data_transfer", Name: "cross-az", CrossAZDataGB: 5000, CrossAZDataGBStdDev: 500},
	}}

	root, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	ec2Monthly := 0.0104 * float64(HoursPerMonth)
	crossAZMonthly := 5000 * 0.01
	if math.Abs(root.Monthly-(ec2Monthly+crossAZMonthly)) > 1e-3 {
		t.Fatalf("root.Monthly = %v, want %v", root.Monthly, ec2Monthly+crossAZMonthly)
	}
	if !root.HasMonthlyRange {
		t.Fatal("headline total should carry a range once cross-AZ variance is present")
	}
	wantSigma := 500 * 0.01 // $5/month, the only variance term
	if math.Abs((root.MonthlyRangeHigh-root.Monthly)-wantSigma) > 1e-6 {
		t.Errorf("range half-width = %v, want %v", root.MonthlyRangeHigh-root.Monthly, wantSigma)
	}
}
