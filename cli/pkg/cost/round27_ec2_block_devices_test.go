package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateEC2RootVolumeAndDataVolumeChildren is pricing-side coverage
// for round 27's fix: pkg/parser's aws_instance/AWS::EC2::Instance/
// aws:ec2/instance:Instance converters now populate an "ec2" resource's
// SizeGB/VolumeType/IOPS/Throughput from the real declared root_block_device
// (previously always left unset, so HourlyRate's own already-correct root
// volume math below never actually ran for a real parsed instance), and
// spawn a separate "ebs" Children resource per declared ebs_block_device/
// extra BlockDeviceMapping/ebsBlockDevices entry. This confirms both halves
// price correctly once fed real parser output shapes: the combined
// instance + root volume (with gp3's real IOPS/throughput surcharge above
// its free baseline) and the additional data volume as its own independent
// "ebs" charge — plus region variance (gp3's real per-GB rate genuinely
// differs by region) and the pre-fix regression (no root_block_device
// declared at all must still price as compute-only, not a guess).
func TestHourlyRateEC2RootVolumeAndDataVolumeChildren(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10, "gp3": 0.08, "io2": 0.125},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "iops_price_per_unit_monthly": 0.005,
      "throughput_price_per_mbps_monthly": 0.04,
      "resource_hourly": {"nat_gateway": 0.045}
    },
    "eu-west-1": {
      "ec2_hourly": {"t3.micro": 0.0114},
      "ebs_monthly_per_gb": {"gp2": 0.11, "gp3": 0.088, "io2": 0.138},
      "s3_monthly_per_gb": {"standard": 0.025},
      "efs_monthly_per_gb": {"standard": 0.33},
      "os_hourly_multiplier": {"linux": 1},
      "iops_price_per_unit_monthly": 0.0055,
      "throughput_price_per_mbps_monthly": 0.044,
      "resource_hourly": {"nat_gateway": 0.05}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	// Basic + secondary dimensions: instance rate + root volume storage +
	// billable IOPS/throughput above gp3's free baseline, exactly the
	// shape parser.go's "aws_instance" case now produces for
	// `root_block_device { volume_size = 100, volume_type = "gp3",
	// iops = 4000, throughput = 200 }`.
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	instance := model.Resource{
		Type: "ec2", InstanceType: "t3.micro", OS: "linux",
		SizeGB: 100, VolumeType: "gp3", IOPS: 4000, Throughput: 200, // 1,000 / 75 billed
	}
	got, err := catalog.HourlyRate(instance)
	if err != nil {
		t.Fatalf("HourlyRate(instance): %v", err)
	}
	wantInstance := 0.0104 + monthlyToHourly(0.08*100) + monthlyToHourly(1000*0.005) + monthlyToHourly(75*0.04)
	if diff := got - wantInstance; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("instance hourly = %v, want %v", got, wantInstance)
	}

	// The regression this fix actually targets: an "ec2" resource with no
	// root_block_device declared at all (AWS's own root volume size then
	// comes from the AMI's snapshot, unknowable without a real AWS lookup)
	// must stay compute-only — not silently guess a size, and not simply
	// "happen to be $0 by omission" the way it used to be for every
	// instance regardless of what was really declared.
	bare := model.Resource{Type: "ec2", InstanceType: "t3.micro", OS: "linux"}
	gotBare, err := catalog.HourlyRate(bare)
	if err != nil {
		t.Fatalf("HourlyRate(bare): %v", err)
	}
	if gotBare != 0.0104 {
		t.Errorf("bare instance hourly = %v, want 0.0104 (compute only, no guessed storage)", gotBare)
	}

	// An ebs_block_device/BlockDeviceMappings/ebsBlockDevices entry prices
	// as its own independent "ebs" resource — the real AWS billing model
	// (each additional volume is its own SKU instance, not folded into the
	// root volume's rate).
	dataVolume := model.Resource{Type: "ebs", SizeGB: 20, VolumeType: "io2", IOPS: 500}
	gotData, err := catalog.HourlyRate(dataVolume)
	if err != nil {
		t.Fatalf("HourlyRate(dataVolume): %v", err)
	}
	wantData := monthlyToHourly(0.125*20) + monthlyToHourly(500*0.005)
	if diff := gotData - wantData; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("data volume hourly = %v, want %v", gotData, wantData)
	}

	// Region variance: the identical declared instance/root volume prices
	// differently in a region with genuinely different gp3/IOPS rates —
	// confirms this isn't a hardcoded/single-region figure.
	euCatalog, err := LoadPriceCatalogForRegion(path, "eu-west-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion(eu-west-1): %v", err)
	}
	gotEU, err := euCatalog.HourlyRate(instance)
	if err != nil {
		t.Fatalf("HourlyRate(instance, eu-west-1): %v", err)
	}
	if gotEU == got {
		t.Errorf("eu-west-1 hourly = %v, want different from us-east-1's %v (regional rates differ in the fixture)", gotEU, got)
	}
	wantEU := 0.0114 + monthlyToHourly(0.088*100) + monthlyToHourly(1000*0.0055) + monthlyToHourly(75*0.044)
	if diff := gotEU - wantEU; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("eu-west-1 instance hourly = %v, want %v", gotEU, wantEU)
	}
}
