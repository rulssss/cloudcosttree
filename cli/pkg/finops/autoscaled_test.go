package finops

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestAutoScaledGroupIsNotTreatedAsFixedInstances covers a real false
// positive: an Auto Scaling group declared with desired_capacity is parsed
// into Count (not AutoScalingMin/Max), so the steady-state gates read it as
// fixed, always-on instances and told users to "add an Auto Scaling Group"
// to instances that were already in one, plus "runs 24/7 with no
// autoscaling" Reserved Instance and non-prod schedule nudges.
func TestAutoScaledGroupIsNotTreatedAsFixedInstances(t *testing.T) {
	catalog := testCatalog(t)
	group := model.Resource{
		Type: "ec2", Name: "web-staging", InstanceType: "m5.large", Count: 2, AutoScaled: true,
		Tags: map[string]string{"Environment": "staging"},
	}
	rm := resourceMonthly{Resource: group, Monthly: monthlyCost(group, catalog)}

	if rec := ruleEC2FleetWithoutASG(rm, catalog); rec != nil {
		t.Errorf("ASG member flagged as having no Auto Scaling Group: %q", rec.Message)
	}
	if rec := ruleReservedCapacityCandidate(rm, catalog); rec != nil {
		t.Errorf("ASG member flagged as steady-state 24/7: %q", rec.Message)
	}
	if rec := ruleNonProdAlwaysOn(rm, catalog); rec != nil {
		t.Errorf("ASG member flagged as always-on: %q", rec.Message)
	}

	// Control: the same fleet without the flag (count = 2 on a plain
	// aws_instance) still gets the elasticity nudge.
	fixed := group
	fixed.AutoScaled = false
	if rec := ruleEC2FleetWithoutASG(resourceMonthly{Resource: fixed, Monthly: rm.Monthly}, catalog); rec == nil {
		t.Error("fixed 2-instance fleet should still get the Auto Scaling Group nudge")
	}
}
