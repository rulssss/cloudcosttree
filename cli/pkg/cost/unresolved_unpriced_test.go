package cost

import (
	"errors"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Resources that always run something billable but whose instance type or
// model isn't in the configuration are reported as not priced, never as
// "(free)" (2026-12-02). A group explicitly scaled to 0 runs nothing and
// stays a real $0.
func TestUnresolvedCapacityIsNotPricedNotFree(t *testing.T) {
	c := &PriceCatalog{}
	for _, r := range []model.Resource{
		{Type: "autoscaling_group_unresolved", Name: "asg", AutoScalingMin: 2, AutoScalingMax: 4},
		{Type: "autoscaling_group_unresolved", Name: "asg-desired", Count: 3},
		{Type: "elastic_beanstalk_environment_unresolved", Name: "eb", AutoScalingMin: 1, AutoScalingMax: 4},
		{Type: "bedrock_provisioned_throughput_unresolved", Name: "pt", Count: 1},
	} {
		if h, err := c.HourlyRate(r); h != 0 || !errors.Is(err, ErrUnpriced) {
			t.Errorf("%s %q: hourly = %v, err = %v; want not priced", r.Type, r.Name, h, err)
		}
	}
	for _, r := range []model.Resource{
		{Type: "autoscaling_group_unresolved", Name: "scaled-to-zero", DesiredZero: true},
		{Type: "autoscaling_group_unresolved", Name: "min-zero", AutoScalingMax: 4},
		{Type: "elastic_beanstalk_environment_unresolved", Name: "eb-zero", DesiredZero: true},
	} {
		if h, err := c.HourlyRate(r); h != 0 || err != nil {
			t.Errorf("%s %q: hourly = %v, err = %v; want a real $0 (runs no instances)", r.Type, r.Name, h, err)
		}
	}
}
