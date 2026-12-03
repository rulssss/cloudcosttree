package tree

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// The not-priced warning for an Auto Scaling group whose instance type
// isn't in the configuration tips the user to try one of its types in
// what-if; that has to actually work (it used to answer "--instance-type
// does not apply to resource type autoscaling_group_unresolved").
func TestWhatIfInstanceTypeResolvesAnUnresolvedASG(t *testing.T) {
	infra := &model.Infrastructure{Resources: []model.Resource{
		{Type: "autoscaling_group_unresolved", Name: "mixed_fleet", Count: 3, AutoScaled: true},
	}}
	changed, _, _, err := applyFlag(infra, "instance-type", "m6i.large", "mixed_fleet")
	if err != nil || !changed {
		t.Fatalf("applyFlag: changed=%v err=%v", changed, err)
	}
	r := infra.Resources[0]
	if r.Type != "ec2" || r.InstanceType != "m6i.large" || r.Count != 3 {
		t.Errorf("resource = %+v, want ec2 m6i.large with its count of 3", r)
	}
	// Any other non-ec2 type still gets the clear error.
	other := &model.Infrastructure{Resources: []model.Resource{{Type: "rds", Name: "db"}}}
	if _, _, _, err := applyFlag(other, "instance-type", "m6i.large", "db"); err == nil {
		t.Error("--instance-type on rds: want an error")
	}
}
