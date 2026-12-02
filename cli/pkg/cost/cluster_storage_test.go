package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// AmazonDocDB / AmazonNeptune / AmazonRedshift us-east-1 (verified
// 2026-12-01): $0.10/GB-month standard storage, $0.30 (DocumentDB) and
// $0.225 (Neptune) I/O-Optimized, $0.20 per million I/Os, Redshift Serverless
// managed storage $0.024/GB-month.
func TestClusterStorageFromDeclaredUsage(t *testing.T) {
	c := &PriceCatalog{usageBasedPerUnitRates: map[string]float64{
		"docdb_cluster_storage": 0.10, "docdb_cluster_storage_iopt1": 0.30, "docdb_cluster_io": 0.0000002,
		"neptune_cluster_storage": 0.10, "neptune_cluster_storage_iopt1": 0.225, "neptune_cluster_io": 0.0000002,
		"redshiftserverless_storage": 0.024,
	}}
	for _, tc := range []struct {
		name string
		r    model.Resource
		want float64
	}{
		{"docdb nothing declared", model.Resource{Type: "docdb_cluster"}, 0},
		{"docdb 100 GB + 10M I/Os", model.Resource{Type: "docdb_cluster", StoredGB: 100, MonthlyUsageQuantity: 10_000_000}, 10 + 2},
		{"docdb I/O-Optimized: no I/O charge", model.Resource{Type: "docdb_cluster", ClusterStorageType: "iopt1", StoredGB: 100, MonthlyUsageQuantity: 10_000_000}, 30},
		{"neptune 50 GB", model.Resource{Type: "neptune_cluster", StoredGB: 50}, 5},
		{"neptune I/O-Optimized 100 GB", model.Resource{Type: "neptune_cluster", ClusterStorageType: "iopt1", StoredGB: 100}, 22.5},
		{"redshift serverless 1,000 GB", model.Resource{Type: "redshiftserverless_namespace", StoredGB: 1000}, 24},
	} {
		h, err := c.HourlyRate(tc.r)
		if err != nil || math.Abs(h*HoursPerMonth-tc.want) > 1e-9 {
			t.Errorf("%s: monthly = %v, err = %v; want %v", tc.name, h*HoursPerMonth, err, tc.want)
		}
	}
}
