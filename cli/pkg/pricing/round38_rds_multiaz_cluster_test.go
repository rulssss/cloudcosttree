package pricing

import (
	"context"
	"testing"
)

// Round 38: rdsMultiAZClusterInstancePrices fetches the non-Aurora "Multi-AZ
// DB cluster" bundled whole-cluster rate — deploymentOption
// "Multi-AZ (readable standbys)". Confirmed against the real AmazonRDS
// us-east-1 bulk file (db.r6gd.xlarge MySQL = $1.445 vs Single-AZ $0.514).
func TestRDSMultiAZClusterInstancePrices(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "SINGLE", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r6gd.xlarge",
				"databaseEngine": "MySQL", "licenseModel": "No license required",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.514"}},
		},
		bulkFixtureProduct{
			sku: "CLUSTER", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r6gd.xlarge",
				"databaseEngine": "MySQL", "licenseModel": "No license required",
				"deploymentOption": "Multi-AZ (readable standbys)", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "1.445"}},
		},
		// A plain Multi-AZ (2-node) SKU must not be picked.
		bulkFixtureProduct{
			sku: "MULTIAZ", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r6gd.xlarge",
				"databaseEngine": "MySQL", "licenseModel": "No license required",
				"deploymentOption": "Multi-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "1.029"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	prices, err := rdsMultiAZClusterInstancePrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("rdsMultiAZClusterInstancePrices: %v", err)
	}
	if prices["db.r6gd.xlarge"] != 1.445 {
		t.Errorf("db.r6gd.xlarge = %v, want 1.445 (must pick the readable-standbys SKU, not Single-AZ or plain Multi-AZ)", prices["db.r6gd.xlarge"])
	}
}
