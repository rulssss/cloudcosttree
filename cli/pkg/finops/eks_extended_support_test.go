package finops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func eksCatalog(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.large": 0.096},
      "resource_hourly": {"eks_cluster": 0.10, "eks_extended_support": 0.60},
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

func TestRuleEKSExtendedSupport(t *testing.T) {
	catalog := eksCatalog(t)

	t.Run("EXTENDED is flagged with the surcharge as the saving", func(t *testing.T) {
		r := model.Resource{Type: "eks_cluster", Name: "prod", EKSUpgradePolicySupportType: "EXTENDED"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog), Catalog: catalog}
		rec := ruleEKSExtendedSupport(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation for an EXTENDED cluster, got nil")
		}
		want := 0.60 * float64(cost.HoursPerMonth)
		if diff := rec.EstimatedSavings - want; diff > 0.01 || diff < -0.01 {
			t.Errorf("EstimatedSavings = %v, want ~%v (the extended-support surcharge)", rec.EstimatedSavings, want)
		}
		if !strings.Contains(rec.Message, "standard support") {
			t.Errorf("message should mention upgrading to standard support: %q", rec.Message)
		}
	})

	t.Run("STANDARD (or unset) is not flagged", func(t *testing.T) {
		for _, st := range []string{"", "STANDARD"} {
			r := model.Resource{Type: "eks_cluster", Name: "prod", EKSUpgradePolicySupportType: st}
			rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog), Catalog: catalog}
			if rec := ruleEKSExtendedSupport(rm, catalog); rec != nil {
				t.Errorf("support_type=%q: expected no recommendation, got %+v", st, rec)
			}
		}
	})
}
