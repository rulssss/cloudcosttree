package cost

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 33: plain EC2 EBS provisioned-IOPS was priced off a single flat
// scalar (io1's ~$0.065/IOPS-month) for every volume type. That overcharged
// two real cases:
//
//   - gp3 has its own SKU ~13x cheaper (~$0.005/IOPS-month), billed only on
//     the IOPS above the free 3,000 baseline. A gp3 volume with 6,000 IOPS
//     (3,000 billable) showed ~$195/mo instead of ~$15/mo.
//   - io2 bills in three graduated brackets — $0.065 (0–32k), $0.0455
//     (32k–64k), $0.03185 (>64k) — not a flat $0.065. A 100,000-IOPS io2
//     volume showed $6,500/mo instead of ~$4,683/mo.
//
// io1 stays flat and is unaffected.

func round33IOPSCatalog() *PriceCatalog {
	return &PriceCatalog{
		ebsMonthlyPerGB:               map[string]float64{"gp3": 0.08, "io1": 0.125, "io2": 0.125},
		iopsPricePerUnitMonthly:       0.065,
		throughputPricePerMBpsMonthly: 0.04,
		ebsGP3IOPSPricePerUnitMonthly: 0.005,
		ebsIO2IOPSTieredPricePerUnitMonthly: map[string]float64{
			"tier1": 0.065,
			"tier2": 0.0455,
			"tier3": 0.03185,
		},
	}
}

func TestEBSGP3IOPSUsesCheapGP3Rate(t *testing.T) {
	catalog := round33IOPSCatalog()
	// Parser already subtracted the 3,000 free baseline: 6,000 declared -> 3,000 billed.
	r := model.Resource{Type: "ebs", SizeGB: 100, VolumeType: "gp3", IOPS: 6000} // 3,000 above the free baseline
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(100*0.08 + 3000*0.005)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (gp3 IOPS must use gp3's own ~$0.005 rate, not io1's $0.065)", hourly, want)
	}
}

func TestEBSGP3IOPSFallsBackToFlatRateWhenCatalogLacksGP3SKU(t *testing.T) {
	catalog := round33IOPSCatalog()
	catalog.ebsGP3IOPSPricePerUnitMonthly = 0                                    // pre-regen catalog
	r := model.Resource{Type: "ebs", SizeGB: 100, VolumeType: "gp3", IOPS: 6000} // 3,000 above the free baseline
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(100*0.08 + 3000*0.065)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (fallback to flat rate when gp3 SKU absent)", hourly, want)
	}
}

func TestEBSIO2IOPSGraduatedBrackets(t *testing.T) {
	catalog := round33IOPSCatalog()
	cases := []struct {
		iops int
		want float64 // monthly IOPS cost
	}{
		{20000, 20000 * 0.065},
		{32000, 32000 * 0.065},
		{50000, 32000*0.065 + 18000*0.0455},
		{64000, 32000*0.065 + 32000*0.0455},
		{100000, 32000*0.065 + 32000*0.0455 + 36000*0.03185},
	}
	for _, tc := range cases {
		r := model.Resource{Type: "ebs", SizeGB: 100, VolumeType: "io2", IOPS: tc.iops}
		hourly, err := catalog.HourlyRate(r)
		if err != nil {
			t.Fatalf("HourlyRate(%d): %v", tc.iops, err)
		}
		want := monthlyToHourly(100*0.125 + tc.want)
		if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
			t.Errorf("io2 iops=%d: hourly = %v, want %v", tc.iops, hourly, want)
		}
	}
}

func TestEBSIO2IOPSFallsBackToFlatRateWhenCatalogLacksTiers(t *testing.T) {
	catalog := round33IOPSCatalog()
	catalog.ebsIO2IOPSTieredPricePerUnitMonthly = nil // pre-regen catalog
	r := model.Resource{Type: "ebs", SizeGB: 100, VolumeType: "io2", IOPS: 100000}
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(100*0.125 + 100000*0.065)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (fallback to flat io1 rate when io2 tiers absent)", hourly, want)
	}
}

func TestEBSIO1IOPSStaysFlat(t *testing.T) {
	catalog := round33IOPSCatalog()
	r := model.Resource{Type: "ebs", SizeGB: 100, VolumeType: "io1", IOPS: 100000}
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(100*0.125 + 100000*0.065)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (io1 is a single flat rate, no brackets)", hourly, want)
	}
}
