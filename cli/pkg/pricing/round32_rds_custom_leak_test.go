package pricing

import (
	"context"
	"testing"
)

// Round 32 overcharge fix: RDS Custom for Oracle publishes its own,
// ~20%-pricier SKUs under the identical databaseEngine/databaseEdition/
// licenseModel ("Bring your own license") tuple as a plain aws_db_instance,
// distinguished only by deploymentModel "Custom" (no currentGeneration key).
// The non-Custom RDS price fetchers didn't exclude it, so firstPrice's
// randomized map-order read nondeterministically returned the Custom rate --
// the shipped catalog's oracle-ee|byol Multi-AZ multiplier came out 2.400
// (= CustomMultiAZ / standardSingleAZ) instead of the real uniform 2.000.
func TestRDSMultiAZMultiplierForEditionExcludesRDSCustomSKUs(t *testing.T) {
	f := newBulkFileFixture(
		// Standard Oracle EE BYOL -- the real rates (us-east-1, db.m5.12xlarge).
		bulkFixtureProduct{
			sku: "STD_SINGLE", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.m5.12xlarge",
				"databaseEngine": "Oracle", "databaseEdition": "Enterprise",
				"licenseModel":     "Bring your own license",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "4.104"}},
		},
		bulkFixtureProduct{
			sku: "STD_MULTI", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.m5.12xlarge",
				"databaseEngine": "Oracle", "databaseEdition": "Enterprise",
				"licenseModel":     "Bring your own license",
				"deploymentOption": "Multi-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "8.208"}},
		},
		// RDS Custom for Oracle -- same tuple, only deploymentModel differs.
		bulkFixtureProduct{
			sku: "CUSTOM_SINGLE", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.m5.12xlarge",
				"databaseEngine": "Oracle", "databaseEdition": "Enterprise",
				"licenseModel":     "Bring your own license",
				"deploymentOption": "Single-AZ", "deploymentModel": "Custom",
				"engineMediaType": "Customer-provided",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "4.925"}},
		},
		bulkFixtureProduct{
			sku: "CUSTOM_MULTI", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.m5.12xlarge",
				"databaseEngine": "Oracle", "databaseEdition": "Enterprise",
				"licenseModel":     "Bring your own license",
				"deploymentOption": "Multi-AZ", "deploymentModel": "Custom",
				"engineMediaType": "Customer-provided",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "9.85"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	got, err := rdsMultiAZMultiplierForEdition(context.Background(), bc, "us-east-1", "Oracle", "Enterprise", "Bring your own license")
	if err != nil {
		t.Fatalf("rdsMultiAZMultiplierForEdition: %v", err)
	}
	if got != 2.0 {
		t.Errorf("Oracle EE BYOL Multi-AZ multiplier = %v, want 2.0 (8.208/4.104; RDS Custom's 9.85/4.925 must not leak in)", got)
	}
}

func TestRDSInstancePriceForEditionExcludesRDSCustom(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STD", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"databaseEngine": "Oracle", "databaseEdition": "Standard Two",
				"licenseModel":     "Bring your own license",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.311"}},
		},
		bulkFixtureProduct{
			sku: "CUSTOM", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"databaseEngine": "Oracle", "databaseEdition": "Standard Two",
				"licenseModel":     "Bring your own license",
				"deploymentOption": "Single-AZ", "deploymentModel": "Custom",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.373"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	got, err := rdsInstancePriceForEdition(context.Background(), bc, "us-east-1", "db.r5.large", "Oracle", "Standard Two", "Bring your own license", "Single-AZ")
	if err != nil {
		t.Fatalf("rdsInstancePriceForEdition: %v", err)
	}
	if got != 0.311 {
		t.Errorf("price = %v, want 0.311 (the standard SKU; RDS Custom's 0.373 must be filtered out)", got)
	}
}
