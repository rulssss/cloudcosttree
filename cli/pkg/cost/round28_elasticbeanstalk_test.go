package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestEstimateElasticBeanstalkLoadBalancedFleetPlusLB is end-to-end,
// dollar-level coverage for round 28's aws_elastic_beanstalk_environment fix
// (pkg/parser): a load-balanced environment prices as a real "ec2" fleet
// (using AutoScalingMin, the real declared MinSize — what the environment's
// hidden ASG actually launches, the same fallback aws_autoscaling_group uses
// when no fixed desired count is known, corrected in round 31) PLUS a
// real, separate "nlb" load balancer Children entry — before this round,
// aws_elastic_beanstalk_environment had no case at all anywhere in this
// package, so an environment like this reported as a flat, silent $0
// (missing from the tree entirely, not even a visible unpriced node).
func TestEstimateElasticBeanstalkLoadBalancedFleetPlusLB(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.medium": 0.0416},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"nat_gateway": 0.045, "nlb": 0.0225}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	calc := NewCalculator(catalog)

	const fleetMin = 3
	infra := model.Infrastructure{
		Name: "test",
		Resources: []model.Resource{
			{
				Type:           "ec2",
				Name:           "beanstalk-env",
				InstanceType:   "t3.medium",
				OS:             "linux",
				AutoScalingMin: fleetMin,
				AutoScalingMax: fleetMin * 4,
				Children: []model.Resource{
					{Type: "nlb", Name: "beanstalk-env (load balancer)"},
				},
			},
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	perInstanceCompute := 0.0416
	nlbHourly := 0.0225
	wantHourly := float64(fleetMin)*perInstanceCompute + nlbHourly
	if diff := breakdown.Hourly - wantHourly; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("total hourly = %v, want %v (%dx compute + 1x load balancer)", breakdown.Hourly, wantHourly, fleetMin)
	}

	// Guard against the specific regression this round fixes: before it,
	// this resource simply didn't exist in the tree, so the total would be
	// exactly 0.
	if breakdown.Hourly <= 0 {
		t.Fatalf("total hourly = %v, want > 0 (silent-$0 regression: Elastic Beanstalk environment priced as nothing)", breakdown.Hourly)
	}

	if len(breakdown.Children) != 1 || len(breakdown.Children[0].Children) != 1 {
		t.Fatalf("breakdown shape = %+v, want one ec2 resource with one lb child", breakdown)
	}
	lbChild := breakdown.Children[0].Children[0]
	wantLBMonthly := nlbHourly * HoursPerMonth
	if diff := lbChild.Monthly - wantLBMonthly; diff > 1e-6 || diff < -1e-6 {
		t.Errorf("lb child Monthly = %v, want %v", lbChild.Monthly, wantLBMonthly)
	}
}

// TestEstimateElasticBeanstalkSingleInstanceNoLoadBalancer covers the
// SingleInstance shape pkg/parser now produces: Count fixed at exactly 1
// (never a fleet range), and no load balancer child at all -- pricing a
// phantom LB here would be a fabricated charge AWS never actually bills for
// a single-instance environment.
func TestEstimateElasticBeanstalkSingleInstanceNoLoadBalancer(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"nat_gateway": 0.045}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	calc := NewCalculator(catalog)

	infra := model.Infrastructure{
		Name: "test",
		Resources: []model.Resource{
			{
				Type:         "ec2",
				Name:         "beanstalk-dev",
				InstanceType: "t3.micro",
				OS:           "linux",
				Count:        1,
			},
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	want := 0.0104
	if diff := breakdown.Hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("total hourly = %v, want %v (exactly 1x compute, no load balancer)", breakdown.Hourly, want)
	}
	if len(breakdown.Children) != 1 || len(breakdown.Children[0].Children) != 0 {
		t.Fatalf("breakdown shape = %+v, want one ec2 resource with no children", breakdown)
	}
}

// TestEstimateElasticBeanstalkUnresolvedInstanceTypeStaysZero covers the
// "elastic_beanstalk_environment_unresolved" fallback pkg/parser produces
// when no real instance-type option is declared at all (no citable AWS
// default exists to guess from) -- the resource must still appear in the
// breakdown, marked not priced (since 2026-12-02; it used to read as
// "(free)"), rather than erroring out or being silently dropped, mirroring
// aws_autoscaling_group's identical "autoscaling_group_unresolved" handling.
func TestEstimateElasticBeanstalkUnresolvedInstanceTypeStaysZero(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"nat_gateway": 0.045, "elb": 0.025}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	calc := NewCalculator(catalog)

	infra := model.Infrastructure{
		Name: "test",
		Resources: []model.Resource{
			{
				Type:           "elastic_beanstalk_environment_unresolved",
				Name:           "beanstalk-bare",
				AutoScalingMax: 4,
				AutoScalingMin: 1,
				Children: []model.Resource{
					{Type: "elb", Name: "beanstalk-bare (load balancer)"},
				},
			},
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	if len(breakdown.Children) != 1 {
		t.Fatalf("breakdown children = %d, want 1 (resource stays visible even fully unresolved)", len(breakdown.Children))
	}
	if breakdown.Children[0].Hourly != 0 || !breakdown.Children[0].Unavailable {
		t.Errorf("unresolved compute Hourly = %v, Unavailable = %v; want 0 and not priced (it runs instances, just of an unknown type)", breakdown.Children[0].Hourly, breakdown.Children[0].Unavailable)
	}
	// The load balancer's own real, independently-derivable cost still
	// applies even though the compute side is unresolved -- these are two
	// genuinely separate real dimensions.
	wantLBMonthly := 0.025 * HoursPerMonth
	if len(breakdown.Children[0].Children) != 1 || breakdown.Children[0].Children[0].Monthly != wantLBMonthly {
		t.Fatalf("lb child = %+v, want Monthly=%v", breakdown.Children[0].Children, wantLBMonthly)
	}
}
