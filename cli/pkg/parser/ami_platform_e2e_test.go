package parser

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// TestAMIPlatformRealPlanPrices runs the real plan end to end (parser +
// calculator) on the real us-east-1 m5.large rates of the 2026-12-22
// catalog (data/prices.json): Linux 0.096, Windows 0.188, RHEL 0.125,
// SUSE 0.152 USD/h. Before the fix every instance was 0.096 and the total
// $1,051.20.
func TestAMIPlatformRealPlanPrices(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.large": 0.096},
      "ec2_non_linux_hourly": {"windows": {"m5.large": 0.188}, "rhel": {"m5.large": 0.125}, "sles": {"m5.large": 0.152}},
      "os_hourly_multiplier": {"linux": 1, "windows": 1.9583333333333333, "rhel": 1.3020833333333333, "sles": 1.5833333333333333},
      "resource_hourly": {"nat_gateway": 0.045},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/planjson/ami_platform_plan.json")
	if err != nil {
		t.Fatal(err)
	}
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	bd, err := cost.NewCalculator(catalog).Estimate(infra)
	if err != nil {
		t.Fatal(err)
	}

	const hours = 730.0
	want := map[string]float64{
		"al2023": 0.096 * hours, "ssm_al": 0.096 * hours, "hardcoded": 0.096 * hours,
		"rhel": 0.125 * hours, "suse": 0.152 * hours,
		"windows": 0.188 * hours, "ssm_win": 0.188 * hours,
		"win_data": 2 * 0.188 * hours, "win_resolve": 2 * 0.188 * hours, "win": 2 * 0.188 * hours,
	}
	got := map[string]cost.Breakdown{}
	for _, b := range bd.Children {
		if b.Resource.Type == "ec2" { // the launch templates share names with their ASGs
			got[b.Resource.Name] = b
		}
	}
	for name, w := range want {
		b, ok := got[name]
		if !ok {
			t.Errorf("%s: missing from the breakdown", name)
			continue
		}
		if math.Abs(b.Monthly-w) > 0.005 || b.Unavailable {
			t.Errorf("%s: Monthly=%.2f Unavailable=%v, want %.2f", name, b.Monthly, b.Unavailable, w)
		}
	}
	for _, name := range []string{"sql", "ubuntu_pro"} {
		if b := got[name]; !b.Unavailable || b.Monthly != 0 {
			t.Errorf("%s: Monthly=%.2f Unavailable=%v, want unpriced (license not in the catalog)", name, b.Monthly, b.Unavailable)
		}
	}
	if b := got["hardcoded"]; !b.AssumedVolume || !strings.Contains(b.AssumedVolumeReason, "Linux rates") {
		t.Errorf("hardcoded: AssumedVolume=%v reason=%q, want the assumed-Linux note", b.AssumedVolume, b.AssumedVolumeReason)
	}
	for name := range want {
		if name != "hardcoded" && got[name].AssumedVolume {
			t.Errorf("%s: carries an assumed note (%q), want none (OS read from the AMI)", name, got[name].AssumedVolumeReason)
		}
	}
	if math.Abs(bd.Monthly-1510.37) > 0.01 {
		t.Errorf("total = %.2f, want 1510.37", bd.Monthly)
	}
}
