package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func round24CatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08, "gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {
        "cloudwan_core_network": 0.50
      }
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
	return catalog
}

// TestHourlyRateCloudWANCoreNetworkEdgeMultiplier is synthetic-fixture
// regression coverage for round 24: a "cloudwan_core_network" resource bills
// its flat $0.50/hr rate once per real regional edge, not a single flat fee
// regardless of edge count — and an unresolved edge count (0, no IaC parser
// could determine it) falls back to AWS's own single-region default of 1
// edge rather than pricing $0.
func TestHourlyRateCloudWANCoreNetworkEdgeMultiplier(t *testing.T) {
	catalog := round24CatalogFixture(t)

	unresolved, err := catalog.HourlyRate(model.Resource{Type: "cloudwan_core_network"})
	if err != nil {
		t.Fatalf("HourlyRate(unresolved edges): %v", err)
	}
	if diff := unresolved - 0.50; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("unresolved rate = %v, want 0.50 (falls back to 1 edge)", unresolved)
	}

	oneEdge, err := catalog.HourlyRate(model.Resource{Type: "cloudwan_core_network", CloudWANCoreNetworkEdges: 1})
	if err != nil {
		t.Fatalf("HourlyRate(1 edge): %v", err)
	}
	if diff := oneEdge - 0.50; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("1-edge rate = %v, want 0.50", oneEdge)
	}

	threeEdges, err := catalog.HourlyRate(model.Resource{Type: "cloudwan_core_network", CloudWANCoreNetworkEdges: 3})
	if err != nil {
		t.Fatalf("HourlyRate(3 edges): %v", err)
	}
	if diff := threeEdges - 1.50; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("3-edge rate = %v, want 1.50 (3x the single-edge rate)", threeEdges)
	}
}
