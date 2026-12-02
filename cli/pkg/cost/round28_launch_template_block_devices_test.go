package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestEstimateASGBlockDeviceChildrenScaleByFleetCount is end-to-end,
// dollar-level coverage for round 28's fix: pkg/parser's
// aws_autoscaling_group/AWS::AutoScaling::AutoScalingGroup/
// aws:autoscaling/group:Group (and the EKS node group equivalents)
// converters now spawn "ebs" Children resources from the referenced launch
// template's/launch configuration's real declared block_device_mappings,
// with each child's own Count/DesiredZero/AutoScalingMax/AutoScalingMin
// copied from the fleet resource's own already-resolved fields (see
// pkg/parser's ebsChildrenFromBlockDevices doc comment).
//
// This is the part of the fix most likely to have a subtle bug:
// pkg/cost/calculator.go's sumBreakdown prices every Children entry
// independently of its parent (each gets its own resourceCount(child) call
// inside HourlyRate, not a multiply-by-parent-Count step) -- so a plain,
// uncounted "ebs" child would price as if only ONE instance in the whole
// fleet carried that volume. This test builds the exact shape the parser
// now produces (a fleet "ec2" resource with Count=3 and an "ebs" child also
// carrying Count=3) and confirms via Calculator.Estimate — the real
// end-to-end path a report actually uses, not just HourlyRate in isolation
// — that the total is genuinely 3x the compute rate PLUS 3x the volume
// rate, not 1x either one and not a double-count either.
func TestEstimateASGBlockDeviceChildrenScaleByFleetCount(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.medium": 0.0416},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "iops_price_per_unit_monthly": 0.005,
      "throughput_price_per_mbps_monthly": 0.04,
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

	const fleetSize = 3
	infra := model.Infrastructure{
		Name: "test",
		Resources: []model.Resource{
			{
				Type:         "ec2",
				Name:         "asg",
				InstanceType: "t3.medium",
				OS:           "linux",
				Count:        fleetSize,
				Children: []model.Resource{
					{
						Type:       "ebs",
						Name:       "asg-ebs-0",
						SizeGB:     50,
						VolumeType: "gp3",
						Count:      fleetSize,
					},
				},
			},
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	perInstanceCompute := 0.0416
	perInstanceStorage := monthlyToHourly(0.08 * 50)
	wantHourly := float64(fleetSize) * (perInstanceCompute + perInstanceStorage)
	if diff := breakdown.Hourly - wantHourly; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("total hourly = %v, want %v (%dx compute + %dx storage)", breakdown.Hourly, wantHourly, fleetSize, fleetSize)
	}

	// Guard against the specific regression this test targets: a child
	// left at the default Count=1 would total only 1x storage instead of
	// 3x, silently undercounting a real 3-instance fleet's storage cost by
	// a factor of 3 while still reporting the right compute cost -- a
	// confidently-wrong-looking total, not an honestly-partial one.
	wrongHourlyIfChildUncounted := float64(fleetSize)*perInstanceCompute + perInstanceStorage
	if diff := breakdown.Hourly - wrongHourlyIfChildUncounted; diff > -1e-9 && diff < 1e-9 {
		t.Fatalf("total hourly (%v) matches the under-counted (child Count=1) total (%v) -- fleet multiplication regressed", breakdown.Hourly, wrongHourlyIfChildUncounted)
	}

	if len(breakdown.Children) != 1 || len(breakdown.Children[0].Children) != 1 {
		t.Fatalf("breakdown shape = %+v, want one ec2 resource with one ebs child", breakdown)
	}
	ebsChild := breakdown.Children[0].Children[0]
	wantChildMonthly := float64(fleetSize) * perInstanceStorage * HoursPerMonth
	if diff := ebsChild.Monthly - wantChildMonthly; diff > 1e-6 || diff < -1e-6 {
		t.Errorf("ebs child Monthly = %v, want %v (%dx the single-volume monthly rate)", ebsChild.Monthly, wantChildMonthly, fleetSize)
	}
}

// TestEstimateASGBlockDeviceChildrenScaleByAutoScalingMinFallback covers
// the same multiplication, but through the AutoScalingMin fallback
// (resourceCount's min_size branch) rather than a plain Count -- the shape
// pkg/parser's ASG/node group cases produce when no desired_capacity/
// desired_size is declared at all (round 31: AWS launches min_size, not
// max_size, when desired_capacity is unset -- see resourceCount's doc
// comment in prices.go). Confirms a child carrying AutoScalingMin/
// AutoScalingMax (rather than Count) scales identically, since
// ebsChildrenFromBlockDevices copies whichever of the fleet's own fields
// actually ended up set.
func TestEstimateASGBlockDeviceChildrenScaleByAutoScalingMinFallback(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.small": 0.0208},
      "ebs_monthly_per_gb": {"gp2": 0.10},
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

	const fleetMin = 3
	infra := model.Infrastructure{
		Name: "test",
		Resources: []model.Resource{
			{
				Type:           "ec2",
				Name:           "asg",
				InstanceType:   "t3.small",
				OS:             "linux",
				AutoScalingMin: fleetMin,
				AutoScalingMax: fleetMin * 4,
				Children: []model.Resource{
					{
						Type:           "ebs",
						Name:           "asg-ebs-0",
						SizeGB:         20,
						VolumeType:     "gp2",
						AutoScalingMin: fleetMin,
						AutoScalingMax: fleetMin * 4,
					},
				},
			},
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	perInstanceCompute := 0.0208
	perInstanceStorage := monthlyToHourly(0.10 * 20)
	wantHourly := float64(fleetMin) * (perInstanceCompute + perInstanceStorage)
	if diff := breakdown.Hourly - wantHourly; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("total hourly = %v, want %v (%dx compute + %dx storage via AutoScalingMin fallback)", breakdown.Hourly, wantHourly, fleetMin, fleetMin)
	}
}
