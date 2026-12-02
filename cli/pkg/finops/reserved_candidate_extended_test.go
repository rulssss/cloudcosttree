package finops

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// ruleReservedCapacityCandidate now also evaluates ElastiCache, Redshift and
// OpenSearch — cost.PriceCatalog.ReservedSavingsHourly already priced them,
// only the rule's type gate was EC2/RDS-only, so a $3k/mo Redshift cluster
// running 24/7 never even surfaced the nudge.

func nodeReservedCatalog(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.large": 0.096},
      "memorydb_node_engine_hourly": {"db.r6g.xlarge_redis": 0.4996},
      "memorydb_node_engine_reserved_1yr_no_upfront_hourly": {"db.r6g.xlarge_redis": 0.3148},
      "elasticache_node_engine_hourly": {"cache.r6g.xlarge_redis": 0.548},
      "elasticache_node_engine_reserved_1yr_no_upfront_hourly": {"cache.r6g.xlarge_redis": 0.347},
      "redshift_node_instance_hourly": {"ra3.4xlarge": 3.26},
      "redshift_node_instance_reserved_1yr_no_upfront_hourly": {"ra3.4xlarge": 2.09},
      "opensearch_instance_hourly": {"r6g.large.search": 0.167},
      "opensearch_instance_reserved_1yr_no_upfront_hourly": {"r6g.large.search": 0.104},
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
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

func TestRuleReservedCapacityCandidateNodePricedServices(t *testing.T) {
	catalog := nodeReservedCatalog(t)

	cases := []struct {
		name       string
		r          model.Resource
		wantHourly float64 // per-unit on-demand minus reserved, × Count
		wantNoun   string
	}{
		{
			"elasticache replication group",
			model.Resource{Type: "elasticache_cluster", Name: "sessions", InstanceType: "cache.r6g.xlarge_redis", Count: 3},
			(0.548 - 0.347) * 3, "Reserved Cache Node",
		},
		{
			"memorydb cluster",
			model.Resource{Type: "memorydb_cluster", Name: "cache", InstanceType: "db.r6g.xlarge_redis", Count: 6},
			(0.4996 - 0.3148) * 6, "Reserved Node",
		},
		{
			"redshift cluster",
			model.Resource{Type: "redshift", Name: "warehouse", InstanceType: "ra3.4xlarge", Count: 4},
			(3.26 - 2.09) * 4, "Reserved Node",
		},
		{
			"opensearch domain",
			model.Resource{Type: "opensearch_domain", Name: "logs", InstanceType: "r6g.large.search", Count: 6},
			(0.167 - 0.104) * 6, "Reserved Instance",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rm := resourceMonthly{Resource: tc.r, Monthly: monthlyCost(tc.r, catalog), Catalog: catalog}
			if rm.Monthly < reservedCandidateMonthlyThreshold {
				t.Fatalf("fixture monthly %.2f below threshold", rm.Monthly)
			}
			rec := ruleReservedCapacityCandidate(rm, catalog)
			if rec == nil {
				t.Fatal("expected a recommendation, got nil")
			}
			want := tc.wantHourly * cost.HoursPerMonth
			if diff := rec.EstimatedSavings - want; diff > 0.02 || diff < -0.02 {
				t.Errorf("EstimatedSavings = %v, want ~%v", rec.EstimatedSavings, want)
			}
			if rec.Severity == "info" {
				t.Errorf("Severity = info, want a real severity (savings quantified)")
			}
			if rec.Topic != TopicReservedCandidate {
				t.Errorf("Topic = %q, want %q", rec.Topic, TopicReservedCandidate)
			}
			if got := reservationNounFor(tc.r.Type); got != tc.wantNoun {
				t.Errorf("reservationNounFor(%q) = %q, want %q", tc.r.Type, got, tc.wantNoun)
			}
		})
	}
}
