package cost

import (
	"errors"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// When --with-usage fetched a live Spot quote onto SpotHourlyRate, HourlyRate
// prices the compute line there (not the on-demand rate, not [Not available]),
// and still adds the on-demand-priced EBS root volume on top.
func TestHourlyRateSpotMarketUsesLiveRate(t *testing.T) {
	catalog := &PriceCatalog{
		ec2HourlyUSD:       map[string]float64{"m5.large": 0.096},
		osHourlyMultiplier: map[string]float64{"linux": 1},
		ebsMonthlyPerGB:    map[string]float64{"gp3": 0.08},
	}

	rate, err := catalog.HourlyRate(model.Resource{
		Type: "ec2", Name: "worker", InstanceType: "m5.large",
		SpotMarket: true, SpotHourlyRate: 0.035,
	})
	if err != nil {
		t.Fatalf("HourlyRate (spot w/ live rate): %v", err)
	}
	if rate != 0.035 {
		t.Errorf("spot compute rate = %v, want 0.035 (the live quote, not on-demand 0.096)", rate)
	}

	// EBS root volume still bills at its on-demand per-GB rate on top.
	withVol, err := catalog.HourlyRate(model.Resource{
		Type: "ec2", Name: "worker", InstanceType: "m5.large",
		SpotMarket: true, SpotHourlyRate: 0.035,
		SizeGB: 100, VolumeType: "gp3",
	})
	if err != nil {
		t.Fatalf("HourlyRate (spot + volume): %v", err)
	}
	wantVol := 0.035 + monthlyToHourly(0.08*100)
	if diff := withVol - wantVol; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("spot + EBS rate = %v, want %v", withVol, wantVol)
	}
}

// resourceCount still scales a live-priced Spot node group.
func TestHourlyRateSpotMarketLiveRateScaledByCount(t *testing.T) {
	catalog := &PriceCatalog{
		ec2HourlyUSD:       map[string]float64{"m5.large": 0.096},
		osHourlyMultiplier: map[string]float64{"linux": 1},
	}
	rate, err := catalog.HourlyRate(model.Resource{
		Type: "ec2", Name: "ng", InstanceType: "m5.large",
		SpotMarket: true, SpotHourlyRate: 0.04, Count: 3,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if rate != 0.12 {
		t.Errorf("3-node spot group rate = %v, want 0.12", rate)
	}
}

// A non-Linux Spot resource stays unpriced even with a rate set — FetchSpotPrices
// only quotes Linux/UNIX.
func TestHourlyRateNonLinuxSpotMarketStillUnpriced(t *testing.T) {
	catalog := &PriceCatalog{
		ec2HourlyUSD:       map[string]float64{"m5.large": 0.096},
		osHourlyMultiplier: map[string]float64{"linux": 1, "windows": 2},
	}
	_, err := catalog.HourlyRate(model.Resource{
		Type: "ec2", Name: "win", InstanceType: "m5.large", OS: "windows",
		SpotMarket: true, SpotHourlyRate: 0.05,
	})
	if !errors.Is(err, ErrUnpriced) {
		t.Errorf("non-Linux spot err = %v, want ErrUnpriced", err)
	}
}

// No live rate (Free, no credentials, or AWS had no recent history) → still
// unpriced, never guessed from on-demand.
func TestHourlyRateSpotMarketNoRateStillUnpriced(t *testing.T) {
	catalog := &PriceCatalog{
		ec2HourlyUSD:       map[string]float64{"m5.large": 0.096},
		osHourlyMultiplier: map[string]float64{"linux": 1},
	}
	_, err := catalog.HourlyRate(model.Resource{
		Type: "ec2", Name: "worker", InstanceType: "m5.large", SpotMarket: true,
	})
	if !errors.Is(err, ErrUnpriced) {
		t.Errorf("spot w/o rate err = %v, want ErrUnpriced", err)
	}
}
