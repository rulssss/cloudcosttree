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
		inst("db.t4g.medium", "Aurora PostgreSQL", "USE1-InstanceUsageIOOptimized:db.t4g.medium", "0.095"),
		// A non-Aurora RDS row must not leak in.
		inst("db.m5.large", "MySQL", "InstanceUsage:db.m5.large", "0.171"),
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	std, iopt, err := auroraInstancePrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("auroraInstancePrices: %v", err)
	}
	if std["db.r6g.large"] != 0.26 || std["db.t4g.medium"] != 0.073 {
		t.Errorf("standard map = %v, want r6g.large=0.26 t4g.medium=0.073", std)
	}
	if iopt["db.r6g.large"] != 0.338 || iopt["db.t4g.medium"] != 0.095 {
		t.Errorf("io-optimized map = %v, want r6g.large=0.338 t4g.medium=0.095", iopt)
	}
	if _, leaked := std["db.m5.large"]; leaked {
		t.Errorf("non-Aurora db.m5.large leaked into the Aurora map")
	}
	// I/O-Optimized is a uniform ~+30% over Standard.
	if r := iopt["db.r6g.large"] / std["db.r6g.large"]; r < 1.29 || r > 1.31 {
		t.Errorf("iopt/std ratio = %v, want ~1.30", r)
	}
}
