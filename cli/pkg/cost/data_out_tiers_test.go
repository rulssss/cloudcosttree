package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestDataOutMonthlyTieredAndFlat(t *testing.T) {
	tiered := &PriceCatalog{
		dataOutPricePerGB: 0.09,
		dataOutTiersPerGB: []DataTransferTier{
			{UpToGB: 10240, PricePerGB: 0.09},
			{UpToGB: 51200, PricePerGB: 0.085},
			{UpToGB: 153600, PricePerGB: 0.07},
			{UpToGB: 0, PricePerGB: 0.05},
		},
	}
	flat := &PriceCatalog{dataOutPricePerGB: 0.09}

	cases := []struct {
		gb   float64
		want float64
	}{
		{0, 0},
		{100, 9},                     // 100 * 0.09
		{10240, 921.6},               // whole first tier
		{20480, 921.6 + 10240*0.085}, // first tier + 10 TB of second
		{200000, 10240*0.09 + 40960*0.085 + 102400*0.07 + 46400*0.05},
	}
	for _, c := range cases {
		if got := tiered.dataOutMonthly(c.gb); math.Abs(got-c.want) > 0.01 {
			t.Errorf("tiered.dataOutMonthly(%v) = %v, want %v", c.gb, got, c.want)
		}
		// Flat catalog (pre-tiers) must reduce to gb * first-tier rate.
		if got := flat.dataOutMonthly(c.gb); math.Abs(got-c.gb*0.09) > 1e-9 {
			t.Errorf("flat.dataOutMonthly(%v) = %v, want %v", c.gb, got, c.gb*0.09)
		}
	}

	// Marginal rate follows the tier the last GB falls in.
	for gb, want := range map[float64]float64{500: 0.09, 20000: 0.085, 100000: 0.07, 500000: 0.05} {
		if got := tiered.dataOutMarginalRate(gb); got != want {
			t.Errorf("dataOutMarginalRate(%v) = %v, want %v", gb, got, want)
		}
	}
}

func TestHourlyRateUsesTieredDataOut(t *testing.T) {
	cat := &PriceCatalog{
		resourceHourly:    map[string]float64{"nat_gateway": 0.045},
		dataOutPricePerGB: 0.09,
		dataOutTiersPerGB: []DataTransferTier{
			{UpToGB: 10240, PricePerGB: 0.09},
			{UpToGB: 0, PricePerGB: 0.05},
		},
	}
	// 20480 GB egress: 10240 @ 0.09 + 10240 @ 0.05 = $1433.6/month.
	r := model.Resource{Type: "nat_gateway", DataOutGB: 20480}
	hourly, err := cat.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	monthly := hourly * HoursPerMonth
	wantEgress := 10240*0.09 + 10240*0.05
	// monthly also includes the nat_gateway hourly rate.
	gotEgress := monthly - 0.045*HoursPerMonth
	if math.Abs(gotEgress-wantEgress) > 0.5 {
		t.Errorf("tiered egress in HourlyRate = %v, want ~%v", gotEgress, wantEgress)
	}
}
