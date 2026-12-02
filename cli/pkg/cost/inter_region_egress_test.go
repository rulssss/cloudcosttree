package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestInterRegionEgressPricedPerDestination(t *testing.T) {
	cat := &PriceCatalog{
		interRegionDataOutPerGB: map[string]float64{
			"us-east-2": 0.01,
			"eu-west-1": 0.02,
		},
	}
	r := model.Resource{
		Type: "inter_region_egress",
		InterRegionEgressByRegionGB: map[string]float64{
			"us-east-2": 100,
			"eu-west-1": 50,
			"ap-east-2": 25, // no rate in the catalog -> not charged, not guessed
		},
		InterRegionEgressGBStdDev: 20,
	}
	hourly, err := cat.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 100*0.01 + 50*0.02 // 2.00, ap-east-2 excluded
	if got := hourly * float64(HoursPerMonth); math.Abs(got-want) > 1e-6 {
		t.Errorf("monthly = %v, want %v (unknown-pair GB must not be charged)", got, want)
	}

	// σ valued at the GB-weighted average of the matched rates:
	// (100*.01 + 50*.02) / 150 = 0.01333...
	sd := cat.DataTransferMonthlyStdDev(r)
	wantSD := 20 * ((100*0.01 + 50*0.02) / 150)
	if math.Abs(sd-wantSD) > 1e-9 {
		t.Errorf("stddev = %v, want %v", sd, wantSD)
	}

	if rate, ok := cat.InterRegionDataOutRate("eu-west-1"); !ok || rate != 0.02 {
		t.Errorf("InterRegionDataOutRate(eu-west-1) = (%v,%v)", rate, ok)
	}
	if _, ok := cat.InterRegionDataOutRate("ap-east-2"); ok {
		t.Error("InterRegionDataOutRate should report a missing pair as absent")
	}
}

func TestInterRegionEgressGBOnANonSyntheticResourceIsNotPriced(t *testing.T) {
	cat := &PriceCatalog{
		ec2HourlyUSD:            map[string]float64{"t3.micro": 0.01},
		osHourlyMultiplier:      map[string]float64{"linux": 1},
		interRegionDataOutPerGB: map[string]float64{"eu-west-1": 0.02},
	}
	base := model.Resource{Type: "ec2", InstanceType: "t3.micro", OS: "linux"}
	withGB := base
	withGB.InterRegionEgressByRegionGB = map[string]float64{"eu-west-1": 5000}
	h1, _ := cat.HourlyRate(base)
	h2, _ := cat.HourlyRate(withGB)
	if h1 != h2 {
		t.Errorf("InterRegionEgressByRegionGB on a non-synthetic resource changed its price (%v vs %v)", h1, h2)
	}
}
