package cost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// testFargateCatalog builds a self-contained catalog fixture with known
// FargateVCPUHourly/FargateGBHourly rates, independent of whatever
// data/prices.json happens to currently hold — same reasoning
// testCatalogWithReservedRates (pkg/finops) documents for its own fixture.
func testFargateCatalog(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1},
      "fargate_vcpu_hourly": 0.04048,
      "fargate_gb_hourly": 0.004445
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture catalog: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

func TestHourlyRateK8sWorkloadPricesRealDeclaredSize(t *testing.T) {
	catalog := testFargateCatalog(t)

	// Declared exactly at a valid Fargate tier (0.5 vCPU, 1GB) -- no
	// snapping needed, so the math is directly checkable by hand.
	r := model.Resource{Type: "k8s_workload", PodVCPU: 0.5, PodMemoryGB: 1}
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 0.5*0.04048 + 1*0.004445
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v", hourly, want)
	}
}

func TestHourlyRateK8sWorkloadMultipliesByCount(t *testing.T) {
	catalog := testFargateCatalog(t)

	r := model.Resource{Type: "k8s_workload", PodVCPU: 0.25, PodMemoryGB: 0.5, Count: 3}
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	perPod := 0.25*0.04048 + 0.5*0.004445
	want := perPod * 3
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (3 replicas)", hourly, want)
	}
}

func TestHourlyRateK8sWorkloadUnpricedWithoutFargateRates(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1}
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

	_, err = catalog.HourlyRate(model.Resource{Type: "k8s_workload", PodVCPU: 0.5, PodMemoryGB: 1})
	if !errors.Is(err, ErrUnpriced) {
		t.Errorf("expected ErrUnpriced when the catalog has no Fargate rate, got %v", err)
	}
}
