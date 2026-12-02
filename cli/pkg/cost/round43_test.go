package cost

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 43: an ecs_service on an EC2/external capacity pool (ECSEC2LaunchType)
// has no per-task charge — the cost is entirely in the EC2 instances, priced
// separately — so its service line is a real $0, not the flat Fargate-derived
// assumed baseline x desired_count.
func TestHourlyRateECSEC2LaunchTypeIsFree(t *testing.T) {
	catalog := &PriceCatalog{
		resourceHourly: map[string]float64{"ecs_service": 0.0123},
	}
	got, err := catalog.HourlyRate(model.Resource{Type: "ecs_service", Count: 20, ECSEC2LaunchType: true})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if got != 0 {
		t.Errorf("EC2-launch ecs_service (desired_count 20) = %v, want 0", got)
	}

	// A Fargate service (no ECSEC2LaunchType, no resolved cpu/memory) still
	// uses the flat baseline — unchanged.
	fg, err := catalog.HourlyRate(model.Resource{Type: "ecs_service", Count: 1})
	if err != nil {
		t.Fatalf("HourlyRate(fargate fallback): %v", err)
	}
	if fg != 0.0123 {
		t.Errorf("Fargate-fallback ecs_service = %v, want 0.0123 (unchanged)", fg)
	}
}
