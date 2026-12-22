package finops

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestGravitonSkipsOSWithoutAGravitonRate: once the OS is read from the
// AMI, a Windows instance must not get a Graviton recommendation (Windows
// doesn't run on ARM; the saving came from the flat OS multiplier). RHEL
// keeps it when the catalog has the real RHEL rate for the Graviton type.
func TestGravitonSkipsOSWithoutAGravitonRate(t *testing.T) {
	// Real us-east-1 rates (data/prices.json, 2026-12-22 catalog).
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.large": 0.096, "m6g.large": 0.077},
      "ec2_non_linux_hourly": {"windows": {"m5.large": 0.188}, "rhel": {"m5.large": 0.125, "m6g.large": 0.1058}},
      "resource_hourly": {"nat_gateway": 0.045},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1, "windows": 1.9583333333333333, "rhel": 1.3020833333333333}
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
	rec := func(r model.Resource) *Recommendation {
		hourly, err := catalog.HourlyRate(r)
		if err != nil {
			t.Fatalf("HourlyRate(%+v): %v", r, err)
		}
		return ruleGravitonMigration(resourceMonthly{Resource: r, Monthly: hourly * cost.HoursPerMonth, Catalog: catalog}, catalog)
	}
	if got := rec(model.Resource{Type: "ec2", Name: "win", InstanceType: "m5.large", OS: "windows"}); got != nil {
		t.Errorf("windows: got a Graviton recommendation (%q), want none", got.Message)
	}
	if got := rec(model.Resource{Type: "ec2", Name: "linux", InstanceType: "m5.large"}); got == nil {
		t.Error("linux: want a Graviton recommendation")
	}
	got := rec(model.Resource{Type: "ec2", Name: "rhel", InstanceType: "m5.large", OS: "rhel"})
	if got == nil {
		t.Fatal("rhel: want a Graviton recommendation (real rhel m6g.large rate)")
	}
	if want := (0.125 - 0.1058) * cost.HoursPerMonth; got.EstimatedSavings < want-1e-6 || got.EstimatedSavings > want+1e-6 {
		t.Errorf("rhel savings = %v, want %v (real RHEL rates on both types)", got.EstimatedSavings, want)
	}
}
