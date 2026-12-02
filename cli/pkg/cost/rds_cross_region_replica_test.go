package cost

import (
	"errors"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// A cross-region read replica with no resolvable storage/engine is left
// [Not available] (ErrUnpriced), not billed at $0 storage + a generic rate.
func TestHourlyRateCrossRegionReplicaUnpriced(t *testing.T) {
	catalog := &PriceCatalog{
		rdsInstanceHourly: map[string]float64{"db.t3.medium": 0.068},
		resourceHourly:    map[string]float64{"rds": 0.068},
	}
	_, err := catalog.HourlyRate(model.Resource{
		Type: "rds", Name: "replica", InstanceType: "db.t3.medium",
		RDSCrossRegionReplicaUnpriced: true,
	})
	if !errors.Is(err, ErrUnpriced) {
		t.Errorf("cross-region replica err = %v, want ErrUnpriced", err)
	}

	// Same instance class, flag clear → prices normally.
	rate, err := catalog.HourlyRate(model.Resource{
		Type: "rds", Name: "normal", InstanceType: "db.t3.medium",
	})
	if err != nil || rate <= 0 {
		t.Errorf("unflagged rds: rate=%v err=%v, want a positive rate", rate, err)
	}
}
