package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 32: a stopped/stopping EC2 instance bills AWS $0 for compute. Only
// its EBS volumes (and any explicit Elastic IP, its own separate resource)
// keep accruing; the auto-assigned public IPv4 address is released on stop.
// Pricing a stopped instance at the full running compute rate -- plus a
// phantom $3.65/mo public-IP charge -- is a confirmed overcharge, common in
// real dev/test tfstate scans.

func round32Catalog(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {"us-east-1": {
    "ec2_hourly": {"m5.xlarge": 0.192},
    "ebs_monthly_per_gb": {"gp3": 0.08, "gp2": 0.10},
    "s3_monthly_per_gb": {"standard": 0.023},
    "efs_monthly_per_gb": {"standard": 0.30},
    "os_hourly_multiplier": {"linux": 1},
    "elastic_ips_price_monthly": 3.65,
    "resource_hourly": {"nat_gateway": 0.045}
  }}
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

func TestStoppedEC2ChargesEBSOnlyNoComputeNoPublicIP(t *testing.T) {
	catalog := round32Catalog(t)

	running := model.Resource{
		Type: "ec2", Name: "box", InstanceType: "m5.xlarge", OS: "linux",
		SizeGB: 100, VolumeType: "gp3", PublicIPv4: true,
	}
	runHourly, err := catalog.HourlyRate(running)
	if err != nil {
		t.Fatalf("HourlyRate (running): %v", err)
	}

	stopped := running
	stopped.EC2Stopped = true
	stopHourly, err := catalog.HourlyRate(stopped)
	if err != nil {
		t.Fatalf("HourlyRate (stopped): %v", err)
	}

	wantStopped := monthlyToHourly(0.08 * 100) // EBS only
	if diff := stopHourly - wantStopped; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("stopped instance hourly = %v, want %v (EBS storage only, no compute, no public IP)", stopHourly, wantStopped)
	}

	// The compute + public-IP charge that a stopped instance must NOT carry.
	droppedCharge := 0.192 + monthlyToHourly(3.65)
	if diff := (runHourly - stopHourly) - droppedCharge; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("running-minus-stopped = %v, want %v (compute rate + released public IPv4)", runHourly-stopHourly, droppedCharge)
	}
}

// TestResourceCountMinSizeZeroFallbackPricesAtZeroNotMax: round 31 fixed the
// unresolved-desired-capacity fallback from max_size -> min_size but left the
// min_size == 0 corner still landing on max_size. min_size is Required in
// every real IaC schema, so `min_size = 0` is an explicit, valid
// scale-from-zero fleet that launches 0 instances on apply -- not one
// running at max_size.
func TestResourceCountMinSizeZeroFallbackPricesAtZeroNotMax(t *testing.T) {
	if got := resourceCount(model.Resource{AutoScalingMin: 0, AutoScalingMax: 20}); got != 0 {
		t.Errorf("resourceCount(min=0,max=20) = %d, want 0 (explicit min_size=0 launches 0, not 20 = a ~20x phantom overcharge)", got)
	}
	// DesiredZero and a real min both still win as before.
	if got := resourceCount(model.Resource{DesiredZero: true, AutoScalingMax: 20}); got != 0 {
		t.Errorf("resourceCount(DesiredZero,max=20) = %d, want 0", got)
	}
	if got := resourceCount(model.Resource{AutoScalingMin: 2, AutoScalingMax: 20}); got != 2 {
		t.Errorf("resourceCount(min=2,max=20) = %d, want 2", got)
	}
	// A bare resource with neither field set still defaults to 1.
	if got := resourceCount(model.Resource{}); got != 1 {
		t.Errorf("resourceCount(zero value) = %d, want 1", got)
	}
}

func TestEstimateASGMinSizeZeroFleetPricesAtZero(t *testing.T) {
	catalog := round32Catalog(t)
	calc := NewCalculator(catalog)

	infra := model.Infrastructure{
		Name: "test",
		Resources: []model.Resource{{
			Type: "ec2", Name: "burst", InstanceType: "m5.xlarge", OS: "linux",
			AutoScalingMin: 0, AutoScalingMax: 20,
			Children: []model.Resource{
				{Type: "ebs", Name: "burst-root", SizeGB: 100, VolumeType: "gp3", AutoScalingMin: 0, AutoScalingMax: 20},
			},
		}},
	}
	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if breakdown.Hourly != 0 {
		t.Errorf("min_size=0 fleet hourly = %v, want 0 (compute + per-node EBS both scale by the fleet count, which is 0 on apply)", breakdown.Hourly)
	}
}

func TestStoppedEC2StillChargesDataVolumeChildren(t *testing.T) {
	catalog := round32Catalog(t)
	calc := NewCalculator(catalog)

	infra := model.Infrastructure{
		Name: "test",
		Resources: []model.Resource{{
			Type: "ec2", Name: "box", InstanceType: "m5.xlarge", OS: "linux",
			SizeGB: 50, VolumeType: "gp3", EC2Stopped: true,
			Children: []model.Resource{
				{Type: "ebs", Name: "box (data)", SizeGB: 200, VolumeType: "gp2"},
			},
		}},
	}
	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	want := monthlyToHourly(0.08*50) + monthlyToHourly(0.10*200)
	if diff := breakdown.Hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("stopped instance + data volume hourly = %v, want %v (root + data EBS, no compute)", breakdown.Hourly, want)
	}
}
