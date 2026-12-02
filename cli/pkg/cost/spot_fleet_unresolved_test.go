package cost

import (
	"errors"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// A weighted multi-type Spot/EC2 Fleet ("ec2_fleet_unresolved") renders as
// [Not available] (ErrUnpriced), never the silent $0 an unsupported type got.
func TestHourlyRateEC2FleetUnresolvedIsUnpriced(t *testing.T) {
	catalog := &PriceCatalog{}
	_, err := catalog.HourlyRate(model.Resource{
		Type: "ec2_fleet_unresolved", Name: "fleet", SpotMarket: true, Count: 10,
	})
	if !errors.Is(err, ErrUnpriced) {
		t.Errorf("ec2_fleet_unresolved err = %v, want ErrUnpriced (must not price at $0)", err)
	}
}
