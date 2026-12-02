package pricing

import (
	"context"
	"testing"
)

// TestRDSMultiAZMultiplierForEditionDoesNotCrossMatchAdjacentEditions
// confirms the edition-aware fetcher only matches the exact
// (databaseEngine, databaseEdition, licenseModel) triple requested -- a SQL
// Server Standard row must never satisfy an Enterprise query, and vice
// versa, even though a plain databaseEngine=="SQL Server" match alone would
// wrongly pick either one depending on map iteration order.
func TestRDSMultiAZMultiplierForEditionDoesNotCrossMatchAdjacentEditions(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STD_SINGLE", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"databaseEngine": "SQL Server", "databaseEdition": "Standard", "licenseModel": "License included",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "1.00"}},
		},
		bulkFixtureProduct{
			sku: "STD_MULTI", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"databaseEngine": "SQL Server", "databaseEdition": "Standard", "licenseModel": "License included",
				"deploymentOption": "Multi-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "2.00"}},
		},
		bulkFixtureProduct{
			sku: "ENT_SINGLE", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"databaseEngine": "SQL Server", "databaseEdition": "Enterprise", "licenseModel": "License included",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "4.00"}},
		},
		bulkFixtureProduct{
			sku: "ENT_MULTI", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"databaseEngine": "SQL Server", "databaseEdition": "Enterprise", "licenseModel": "License included",
				"deploymentOption": "Multi-AZ", "currentGeneration": "Yes",
			},
			// Deliberately NOT 2x -- if this fetcher accidentally picked
			// Standard's 2.00/1.00=2.0x ratio instead, the test would still
			// pass on a coincidence; 5.268/4.00=1.317x (round 15's real
			// confirmed SQL Server Enterprise worst-case ratio) makes a
			// cross-match failure visible.
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "5.268"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	std, err := rdsMultiAZMultiplierForEdition(context.Background(), bc, "us-east-1", "SQL Server", "Standard", "License included")
	if err != nil {
		t.Fatalf("Standard: %v", err)
	}
	if std != 2.0 {
		t.Errorf("Standard multiplier = %v, want 2.0", std)
	}

	ent, err := rdsMultiAZMultiplierForEdition(context.Background(), bc, "us-east-1", "SQL Server", "Enterprise", "License included")
	if err != nil {
		t.Fatalf("Enterprise: %v", err)
	}
	if ent != 1.317 {
		t.Errorf("Enterprise multiplier = %v, want 1.317 (must not cross-match Standard's 2.0x)", ent)
	}
}

// TestStepFunctionsStateTransitionPriceIgnoresGlobalFreeTierSKU confirms
// the fetcher picks the real, regionally-scoped per-transition rate and
// not the separate "Global-StateTransition" free-tier SKU (empty
// regionCode) AWS also publishes under the same suffix-matching usagetype.
func TestStepFunctionsStateTransitionPriceIgnoresGlobalFreeTierSKU(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "REAL", productFamily: "Serverless Application Orchestration",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-StateTransition"},
			onDemand:   []fixtureDimension{{unit: "StateTransitions", beginRange: "0", endRange: "Inf", usd: "0.000025"}},
		},
		bulkFixtureProduct{
			sku: "GLOBAL_FREE_TIER", productFamily: "Serverless Application Orchestration",
			attributes: map[string]string{"regionCode": "", "usagetype": "Global-StateTransition"},
			onDemand:   []fixtureDimension{{unit: "StateTransitions", beginRange: "0", endRange: "4000", usd: "0"}},
		},
	)
	bc := newTestBulkClient("AmazonStates", "us-east-1", f)

	price, err := stepFunctionsStateTransitionPrice(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("stepFunctionsStateTransitionPrice: %v", err)
	}
	if price != 0.000025 {
		t.Errorf("price = %v, want 0.000025 (must not pick the Global- free-tier SKU's 0)", price)
	}
}

// TestCloudWatchLogsIngestPerGBPicksCurrentVersionOverLegacyDuplicate
// confirms the fetcher picks the "Current"-version row when a real
// us-east-1-only "Legacy"-version duplicate of the same usagetype also
// exists -- otherwise the choice between them would depend on Go's
// non-deterministic map iteration order.
func TestCloudWatchLogsIngestPerGBPicksCurrentVersionOverLegacyDuplicate(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "LEGACY", productFamily: "Data Payload",
			attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "DataProcessing-Bytes",
				"operation": "PutLogEvents", "version": "Legacy",
			},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.99"}},
		},
		bulkFixtureProduct{
			sku: "CURRENT", productFamily: "Data Payload",
			attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-DataProcessing-Bytes",
				"operation": "PutLogEvents", "version": "Current",
			},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.50"}},
		},
	)
	bc := newTestBulkClient("AmazonCloudWatch", "us-east-1", f)

	price, err := cloudWatchLogsIngestPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWatchLogsIngestPerGB: %v", err)
	}
	if price != 0.50 {
		t.Errorf("price = %v, want 0.50 (must pick the Current-version row, not Legacy's 0.99)", price)
	}
}

// TestCloudWatchLogsStoragePerGBMonthPicksCurrentVersionOverLegacyDuplicate
// mirrors the ingest test above for the storage rate.
func TestCloudWatchLogsStoragePerGBMonthPicksCurrentVersionOverLegacyDuplicate(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "LEGACY", productFamily: "Storage Snapshot",
			attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "TimedStorage-ByteHrs", "version": "Legacy",
			},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.99"}},
		},
		bulkFixtureProduct{
			sku: "CURRENT", productFamily: "Storage Snapshot",
			attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-TimedStorage-ByteHrs", "version": "Current",
			},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.03"}},
		},
	)
	bc := newTestBulkClient("AmazonCloudWatch", "us-east-1", f)

	price, err := cloudWatchLogsStoragePerGBMonth(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWatchLogsStoragePerGBMonth: %v", err)
	}
	if price != 0.03 {
		t.Errorf("price = %v, want 0.03 (must pick the Current-version row, not Legacy's 0.99)", price)
	}
}

// TestCloudWatchLogsIAFetchersDoNotCrossMatchStandardClassRows confirms the
// Infrequent Access ingest/storage fetchers don't accidentally match the
// Standard log class's rows, and vice versa -- both usagetype suffixes
// ("DataProcessing-Bytes"/"DataProcessingIA-Bytes",
// "TimedStorage-ByteHrs"/"TimedStorage-IA-ByteHrs") share a long common
// tail that a naive substring check (rather than hasUsageTypeSuffix's
// hyphen-boundary rule) could conflate.
func TestCloudWatchLogsIAFetchersDoNotCrossMatchStandardClassRows(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STD_INGEST", productFamily: "Data Payload",
			attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-DataProcessing-Bytes",
				"operation": "PutLogEvents", "version": "Current",
			},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.50"}},
		},
		bulkFixtureProduct{
			sku: "IA_INGEST", productFamily: "Data Payload",
			attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-DataProcessingIA-Bytes",
				"operation": "PutLogEvents",
			},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.25"}},
		},
		bulkFixtureProduct{
			sku: "STD_STORAGE", productFamily: "Storage Snapshot",
			attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-TimedStorage-ByteHrs", "version": "Current",
			},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.03"}},
		},
		bulkFixtureProduct{
			sku: "IA_STORAGE", productFamily: "Storage Snapshot",
			attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-TimedStorage-IA-ByteHrs",
			},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.018"}},
		},
	)
	bc := newTestBulkClient("AmazonCloudWatch", "us-east-1", f)

	iaIngest, err := cloudWatchLogsIAIngestPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWatchLogsIAIngestPerGB: %v", err)
	}
	if iaIngest != 0.25 {
		t.Errorf("IA ingest = %v, want 0.25 (must not cross-match Standard's 0.50)", iaIngest)
	}

	iaStorage, err := cloudWatchLogsIAStoragePerGBMonth(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWatchLogsIAStoragePerGBMonth: %v", err)
	}
	if iaStorage != 0.018 {
		t.Errorf("IA storage = %v, want 0.018 (must not cross-match Standard's 0.03)", iaStorage)
	}

	stdIngest, err := cloudWatchLogsIngestPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWatchLogsIngestPerGB: %v", err)
	}
	if stdIngest != 0.50 {
		t.Errorf("Standard ingest = %v, want 0.50 (must not cross-match IA's 0.25)", stdIngest)
	}
}
