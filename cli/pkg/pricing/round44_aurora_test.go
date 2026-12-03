package pricing

import (
	"context"
	"testing"
)

// Round 44: auroraInstancePrices bins the AmazonRDS "Database Instance"
// products for Aurora MySQL/PostgreSQL (deploymentOption Single-AZ) into a
// Standard-basis map and an I/O-Optimized map, keyed by lower-cased class,
// so rds_cluster_instance is priced from Aurora's real per-node rate
// instead of the RDS-MySQL table it used to fall through to.
func TestAuroraInstancePricesBinsStandardAndIOOptimized(t *testing.T) {
	inst := func(class, engine, ut, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{
			productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": class, "databaseEngine": engine,
				"deploymentOption": "Single-AZ", "usagetype": ut,
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: usd}},
		}
	}
	f := newBulkFileFixture(
		inst("db.r6g.large", "Aurora MySQL", "InstanceUsage:db.r6g.large", "0.26"),
		inst("db.r6g.large", "Aurora MySQL", "InstanceUsageIOOptimized:db.r6g.large", "0.338"),
		inst("db.r6g.large", "Aurora PostgreSQL", "InstanceUsage:db.r6g.large", "0.26"), // dup class, other engine
		inst("db.t4g.medium", "Aurora PostgreSQL", "USE1-InstanceUsage:db.t4g.medium", "0.073"),
		// af-south-1 2026-12-02: the engines differ for db.t3.large.
		inst("db.t3.large", "Aurora PostgreSQL", "InstanceUsage:db.t3.large", "0.21"),
		inst("db.t3.large", "Aurora MySQL", "InstanceUsage:db.t3.large", "0.208"),
		inst("db.t4g.medium", "Aurora PostgreSQL", "USE1-InstanceUsageIOOptimized:db.t4g.medium", "0.095"),
		// A non-Aurora RDS row must not leak in.
		inst("db.m5.large", "MySQL", "InstanceUsage:db.m5.large", "0.171"),
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	std, iopt, pgStd, pgIopt, err := auroraInstancePrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("auroraInstancePrices: %v", err)
	}
	// Each engine keeps its own rates (Aurora MySQL in std/iopt, Aurora
	// PostgreSQL in pgStd/pgIopt); db.t3.large is priced differently.
	if std["db.r6g.large"] != 0.26 || std["db.t3.large"] != 0.208 || pgStd["db.t4g.medium"] != 0.073 || pgStd["db.r6g.large"] != 0.26 || pgStd["db.t3.large"] != 0.21 {
		t.Errorf("standard maps = mysql %v / postgresql %v", std, pgStd)
	}
	if _, ok := std["db.t4g.medium"]; ok {
		t.Errorf("a PostgreSQL-only row leaked into the Aurora MySQL map")
	}
	if iopt["db.r6g.large"] != 0.338 || pgIopt["db.t4g.medium"] != 0.095 {
		t.Errorf("io-optimized maps = mysql %v / postgresql %v", iopt, pgIopt)
	}
	if _, leaked := std["db.m5.large"]; leaked {
		t.Errorf("non-Aurora db.m5.large leaked into the Aurora map")
	}
	// I/O-Optimized is a uniform ~+30% over Standard.
	if r := iopt["db.r6g.large"] / std["db.r6g.large"]; r < 1.29 || r > 1.31 {
		t.Errorf("iopt/std ratio = %v, want ~1.30", r)
	}
}
