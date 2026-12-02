package cost

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// $0.10 per registered instance-month and $1.00 per million API calls
// (AWSCloudMap, us-east-1, verified 2026-12-01).
func TestCloudMapServiceBillsPerRegisteredInstance(t *testing.T) {
	c := &PriceCatalog{
		resourceHourly:         map[string]float64{"servicediscovery_service": 0.10 / HoursPerMonth},
		usageBasedPerUnitRates: map[string]float64{"servicediscovery_service": 0.000001},
	}
	for _, tc := range []struct {
		r    model.Resource
		want float64
	}{
		{model.Resource{Type: "servicediscovery_service", CloudMapRegisteredInstances: 1, CloudMapInstancesKnown: true}, 0.10},
		{model.Resource{Type: "service_discovery_service", CloudMapRegisteredInstances: 3, CloudMapInstancesKnown: true}, 0.30},
		{model.Resource{Type: "servicediscovery_service", CloudMapRegisteredInstances: 1, CloudMapInstancesKnown: true, MonthlyUsageQuantity: 2_000_000}, 2.10},
		{model.Resource{Type: "servicediscovery_service", CloudMapInstancesKnown: true}, 0}, // scaled to zero
	} {
		h, err := c.HourlyRate(tc.r)
		if err != nil || math.Abs(h*HoursPerMonth-tc.want) > 1e-9 {
			t.Errorf("%+v: monthly = %v, err = %v; want %v", tc.r, h*HoursPerMonth, err, tc.want)
		}
	}
}

func TestCloudMapServiceWithUnknownCountIsZeroAndLogged(t *testing.T) {
	logPath := t.TempDir() + "/dev.log"
	t.Setenv(devLogEnv, logPath)
	c := &PriceCatalog{resourceHourly: map[string]float64{"servicediscovery_service": 0.10 / HoursPerMonth}}
	h, err := c.HourlyRate(model.Resource{Type: "servicediscovery_service", Name: "orphan"})
	if err != nil || h != 0 {
		t.Fatalf("h = %v, err = %v; want $0", h, err)
	}
	if b, _ := os.ReadFile(logPath); !strings.Contains(string(b), "registered instance count not in the configuration") {
		t.Errorf("dev log: %q", b)
	}
}
