package finops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func natConsolidationCatalog(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.large": 0.096},
      "resource_hourly": {"nat_gateway": 0.045},
      "cross_az_data_price_per_gb": 0.01,
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

func natConsolidationRecs(t *testing.T, resources []model.Resource) []Recommendation {
	t.Helper()
	calc := cost.NewCalculator(natConsolidationCatalog(t))
	return GenerateNATGatewayConsolidationRecommendations(model.Infrastructure{Resources: resources}, calc)
}

func TestNATConsolidationFiresForLowTrafficMultiAZ(t *testing.T) {
	recs := natConsolidationRecs(t, []model.Resource{
		{Type: "nat_gateway", Name: "nat-a", NATDataGB: 20},
		{Type: "nat_gateway", Name: "nat-b", NATDataGB: 15},
		{Type: "nat_gateway", Name: "nat-c", NATDataGB: 10},
	})
	if len(recs) != 1 {
		t.Fatalf("got %d recs, want 1", len(recs))
	}
	r := recs[0]
	if r.Topic != TopicNATGatewayConsolidation {
		t.Errorf("Topic = %q, want %q", r.Topic, TopicNATGatewayConsolidation)
	}
	// Fixed saving: 2 removed × $0.045 × 730 = $65.70.
	// Crossing: 45 GB × 2/3 = 30 GB × $0.01 × 2 = $0.60. Net ≈ $65.10.
	if r.EstimatedSavings < 60 || r.EstimatedSavings > 66 {
		t.Errorf("EstimatedSavings = %v, want ~$65 net", r.EstimatedSavings)
	}
	if !strings.Contains(r.Message, "one AZ outage") {
		t.Errorf("message should carry the availability caveat: %q", r.Message)
	}
}

func TestNATConsolidationSilentForHighTraffic(t *testing.T) {
	recs := natConsolidationRecs(t, []model.Resource{
		{Type: "nat_gateway", Name: "nat-a", NATDataGB: 5000},
		{Type: "nat_gateway", Name: "nat-b", NATDataGB: 4000},
	})
	if len(recs) != 0 {
		t.Errorf("expected no rec for high-traffic NATs, got %+v", recs)
	}
}

func TestNATConsolidationSilentForSingleNAT(t *testing.T) {
	recs := natConsolidationRecs(t, []model.Resource{
		{Type: "nat_gateway", Name: "nat-a", NATDataGB: 20},
	})
	if len(recs) != 0 {
		t.Errorf("expected no rec for a single NAT, got %+v", recs)
	}
}

func TestNATConsolidationSilentWithoutMeasuredTraffic(t *testing.T) {
	// No NATDataGB → not run under --with-usage, nothing to weigh against.
	recs := natConsolidationRecs(t, []model.Resource{
		{Type: "nat_gateway", Name: "nat-a"},
		{Type: "nat_gateway", Name: "nat-b"},
	})
	if len(recs) != 0 {
		t.Errorf("expected no rec without measured traffic, got %+v", recs)
	}
}
