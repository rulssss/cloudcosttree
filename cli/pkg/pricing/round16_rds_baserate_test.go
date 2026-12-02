package pricing

import (
	"context"
	"testing"
)

// TestRDSInstancePriceForEditionCoversNonMySQLEngines confirms
// rdsInstancePriceForEdition/rdsEditionInstanceClasses correctly fetch
// PostgreSQL's own real rate (no databaseEdition at all -- an empty-string
// match, same shape MySQL/PostgreSQL/MariaDB share) without cross-matching
// MySQL's or SQL Server's rows at the same instance class -- this is the
// round 16 fix for the "every non-MySQL engine priced as MySQL" bug found
// in round 15.
func TestRDSInstancePriceForEditionCoversNonMySQLEngines(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "MYSQL", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.t3.medium",
				"databaseEngine": "MySQL", "licenseModel": "No license required",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.068"}},
		},
		bulkFixtureProduct{
			sku: "POSTGRES", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.t3.medium",
				"databaseEngine": "PostgreSQL", "licenseModel": "No license required",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.072"}},
		},
		bulkFixtureProduct{
			sku: "SQLSERVER_WEB", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.t3.medium",
				"databaseEngine": "SQL Server", "databaseEdition": "Web", "licenseModel": "License included",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.166"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)
	ctx := context.Background()

	// PostgreSQL's real rate (databaseEdition == "") must not pick up
	// MySQL's or SQL Server Web's rate.
	pg, err := rdsInstancePriceForEdition(ctx, bc, "us-east-1", "db.t3.medium", "PostgreSQL", "", "No license required", "Single-AZ")
	if err != nil {
		t.Fatalf("PostgreSQL: %v", err)
	}
	if pg != 0.072 {
		t.Errorf("PostgreSQL price = %v, want 0.072 (must not cross-match MySQL's 0.068)", pg)
	}

	classes, err := rdsEditionInstanceClasses(ctx, bc, "us-east-1", "PostgreSQL", "", "No license required", "Single-AZ")
	if err != nil {
		t.Fatalf("rdsEditionInstanceClasses(PostgreSQL): %v", err)
	}
	if len(classes) != 1 || classes[0] != "db.t3.medium" {
		t.Errorf("rdsEditionInstanceClasses(PostgreSQL) = %v, want [db.t3.medium] only (must not include SQL Server's or MySQL's row)", classes)
	}

	web, err := rdsInstancePriceForEdition(ctx, bc, "us-east-1", "db.t3.medium", "SQL Server", "Web", "License included", "Single-AZ")
	if err != nil {
		t.Fatalf("SQL Server Web: %v", err)
	}
	if web != 0.166 {
		t.Errorf("SQL Server Web price = %v, want 0.166", web)
	}
}

// TestRDSInstanceReservedPriceForEditionDoesNotCrossMatchAdjacentEditions
// mirrors round 15's TestRDSMultiAZMultiplierForEditionDoesNotCrossMatch
// AdjacentEditions for the new Reserved-Instance-by-edition fetcher: a SQL
// Server Standard Reserved row must never satisfy an Enterprise query.
func TestRDSInstanceReservedPriceForEditionDoesNotCrossMatchAdjacentEditions(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STD_ONDEMAND", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"databaseEngine": "SQL Server", "databaseEdition": "Standard", "licenseModel": "License included",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "1.00"}},
			reserved: &bulkFixtureReservedTerm{leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "0.70"},
		},
		bulkFixtureProduct{
			sku: "ENT_ONDEMAND", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"databaseEngine": "SQL Server", "databaseEdition": "Enterprise", "licenseModel": "License included",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "4.00"}},
			// Deliberately not the same 0.70/1.00=0.7x ratio as Standard, so a
			// cross-match would be visible.
			reserved: &bulkFixtureReservedTerm{leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "3.20"},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)
	ctx := context.Background()

	std, err := rdsInstanceReservedPriceForEdition(ctx, bc, "us-east-1", "db.r5.large", "SQL Server", "Standard", "License included")
	if err != nil {
		t.Fatalf("Standard: %v", err)
	}
	if std != 0.70 {
		t.Errorf("Standard reserved price = %v, want 0.70", std)
	}

	ent, err := rdsInstanceReservedPriceForEdition(ctx, bc, "us-east-1", "db.r5.large", "SQL Server", "Enterprise", "License included")
	if err != nil {
		t.Fatalf("Enterprise: %v", err)
	}
	if ent != 3.20 {
		t.Errorf("Enterprise reserved price = %v, want 3.20 (must not cross-match Standard's 0.70)", ent)
	}
}
