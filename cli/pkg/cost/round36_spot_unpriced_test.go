package cost

import (
	"errors"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 36: a Spot-market EC2 resource must be left unpriced (ErrUnpriced),
// not billed at the on-demand rate — Spot is always <= on-demand and its
// real price isn't in the catalog.
func TestHourlyRateSpotMarketIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{
		ec2HourlyUSD:       map[string]float64{"m5.large": 0.096},
		osHourlyMultiplier: map[string]float64{"linux": 1},
	}

	onDemand, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "m5.large"})
	if err != nil {
		t.Fatalf("HourlyRate (on-demand): %v", err)
	}
	if onDemand <= 0 {
		t.Fatalf("on-demand rate = %v, want > 0", onDemand)
	}

	_, err = catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "m5.large", SpotMarket: true})
	if !errors.Is(err, ErrUnpriced) {
		t.Errorf("HourlyRate (spot) err = %v, want ErrUnpriced (must not fall back to the on-demand rate)", err)
	}
}

// A stopped Spot instance is $0 compute like any stopped instance — the
// stopped check wins over the spot-unpriced check.
func TestHourlyRateStoppedSpotInstanceIsZeroNotUnpriced(t *testing.T) {
	catalog := &PriceCatalog{
		ec2HourlyUSD:       map[string]float64{"m5.large": 0.096},
		osHourlyMultiplier: map[string]float64{"linux": 1},
	}
	rate, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "m5.large", SpotMarket: true, EC2Stopped: true})
	if err != nil {
		t.Fatalf("HourlyRate (stopped spot): %v", err)
	}
	if rate != 0 {
		t.Errorf("stopped spot rate = %v, want 0", rate)
	}
}
