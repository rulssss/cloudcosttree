package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func igwLadderCatalog() *PriceCatalog {
	// 0-10 TB $0.09, 10-50 TB $0.085, then $0.05 (0 = no upper bound).
	return &PriceCatalog{
		dataOutPricePerGB: 0.09,
		dataOutTiersPerGB: []DataTransferTier{
			{UpToGB: 10240, PricePerGB: 0.09},
			{UpToGB: 51200, PricePerGB: 0.085},
			{UpToGB: 0, PricePerGB: 0.05},
		},
	}
}

func TestIGWEgressSyntheticPricedOnTheTieredLadder(t *testing.T) {
	cat := igwLadderCatalog()
	r := model.Resource{
		Type:              "igw_internet_egress",
		Name:              "internet-egress",
		IGWEgressGB:       20480, // 10 TB @ .09 + 10 TB @ .085
		IGWEgressGBStdDev: 1000,
	}
	hourly, err := cat.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	wantMonthly := 10240*0.09 + 10240*0.085
	if got := hourly * float64(HoursPerMonth); math.Abs(got-wantMonthly) > 1e-6 {
		t.Errorf("monthly = %v, want %v", got, wantMonthly)
	}

	// ±σ is valued at the marginal rate for the current volume (2nd tier).
	sd := cat.DataTransferMonthlyStdDev(r)
	if math.Abs(sd-1000*0.085) > 1e-9 {
		t.Errorf("stddev = %v, want %v", sd, 1000*0.085)
	}
}

func TestIGWEgressGBOnANonSyntheticResourceIsNotPriced(t *testing.T) {
	cat := igwLadderCatalog()
	cat.ec2HourlyUSD = map[string]float64{"t3.micro": 0.01}
	cat.osHourlyMultiplier = map[string]float64{"linux": 1}
	base := model.Resource{Type: "ec2", InstanceType: "t3.micro", OS: "linux"}
	withGB := base
	withGB.IGWEgressGB = 5000
	h1, _ := cat.HourlyRate(base)
	h2, _ := cat.HourlyRate(withGB)
	if h1 != h2 {
		t.Errorf("IGWEgressGB on a non-synthetic resource changed its price (%v vs %v)", h1, h2)
	}
}
