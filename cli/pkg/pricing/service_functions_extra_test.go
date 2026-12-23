package pricing

import (
	"context"
	"testing"
)

func TestAuroraServerlessV1ACUHourlyDoesNotMatchV2(t *testing.T) {
	// Regression fixture for the exact ambiguity confirmed against real AWS
	// data: "Aurora:ServerlessV2Usage" must never satisfy a
	// "Aurora:ServerlessUsage" (v1, no "V2") suffix match.
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "V1", productFamily: "Database Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "Aurora:ServerlessUsage"},
			onDemand:   []fixtureDimension{{unit: "ACU-Hr", beginRange: "0", endRange: "Inf", usd: "0.06"}},
		},
		bulkFixtureProduct{
			sku: "V2_DECOY", productFamily: "Database Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "Aurora:ServerlessV2Usage"},
			onDemand:   []fixtureDimension{{unit: "ACU-Hr", beginRange: "0", endRange: "Inf", usd: "0.12"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	price, err := auroraServerlessV1ACUHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("auroraServerlessV1ACUHourly: %v", err)
	}
	if price != 0.06 {
		t.Errorf("price = %v, want 0.06 (must not pick the V2 decoy's 0.12)", price)
	}
}

func TestAuroraServerlessV2ACUHourlyDoesNotMatchV1(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "V1_DECOY", productFamily: "Database Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "Aurora:ServerlessUsage"},
			onDemand:   []fixtureDimension{{unit: "ACU-Hr", beginRange: "0", endRange: "Inf", usd: "0.06"}},
		},
		bulkFixtureProduct{
			sku: "V2", productFamily: "Database Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "Aurora:ServerlessV2Usage"},
			onDemand:   []fixtureDimension{{unit: "ACU-Hr", beginRange: "0", endRange: "Inf", usd: "0.12"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	price, err := auroraServerlessV2ACUHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("auroraServerlessV2ACUHourly: %v", err)
	}
	if price != 0.12 {
		t.Errorf("price = %v, want 0.12 (must not pick the V1 decoy's 0.06)", price)
	}
}

// TestMSKBrokerInstanceHourlyPricesReturnsDistinctRatesPerType confirms the
// per-broker-type map is built correctly from usagetype string parsing
// (MSK has no "instanceType" product attribute at all) and that a same-
// operation decoy doesn't collide with the wrong type.
func TestMSKBrokerInstanceHourlyPricesReturnsDistinctRatesPerType(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "M5_LARGE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Kafka.m5.large", "operation": "RunBroker"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.21"}},
		},
		bulkFixtureProduct{
			sku: "M5_XLARGE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Kafka.m5.xlarge", "operation": "RunBroker"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.42"}},
		},
		bulkFixtureProduct{
			sku: "T3_SMALL", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Kafka.t3.small", "operation": "RunBroker"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.0418"}},
		},
		// Real, confirmed-existing decoy: same "Kafka." substring, but a
		// storage SKU (operation RunVolume), not a broker-hour rate —
		// mskBrokerInstanceHourlyPrices must filter this out entirely.
		bulkFixtureProduct{
			sku: "STORAGE_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Kafka.Storage.GP2", "operation": "RunVolume"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.10"}},
		},
	)
	bc := newTestBulkClient("AmazonMSK", "us-east-1", f)

	prices, err := mskBrokerInstanceHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("mskBrokerInstanceHourlyPrices: %v", err)
	}
	want := map[string]float64{"kafka.m5.large": 0.21, "kafka.m5.xlarge": 0.42, "kafka.t3.small": 0.0418}
	for brokerType, wantPrice := range want {
		if got := prices[brokerType]; got != wantPrice {
			t.Errorf("prices[%q] = %v, want %v", brokerType, got, wantPrice)
		}
	}
	if _, ok := prices["kafka.storage.gp2"]; ok {
		t.Error("prices contains a storage SKU — RunVolume must be excluded from the broker-hour map")
	}
	if len(prices) != len(want) {
		t.Errorf("len(prices) = %d, want %d: %v", len(prices), len(want), prices)
	}
}

// TestMSKStorageGBMonthlyIsolatedFromBrokerRate confirms the storage fetch
// picks the real Kafka.Storage.GP2 SKU and ignores broker-hour SKUs that
// also contain "Kafka." in their usagetype.
func TestMSKStorageGBMonthlyIsolatedFromBrokerRate(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STORAGE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Kafka.Storage.GP2", "operation": "RunVolume"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.10"}},
		},
		bulkFixtureProduct{
			sku: "BROKER_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Kafka.m5.large", "operation": "RunBroker"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.21"}},
		},
	)
	bc := newTestBulkClient("AmazonMSK", "us-east-1", f)

	price, err := mskStorageGBMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("mskStorageGBMonthly: %v", err)
	}
	if price != 0.10 {
		t.Errorf("price = %v, want 0.10 (must not pick the broker-hour decoy's 0.21)", price)
	}
}

// TestElastiCacheServerlessRatesDoesNotCrossMatchEngines confirms all 3
// real engines (Redis, Memcached, Valkey) get their own distinct ECPU/
// storage rates, and that BackupUsage SKUs (also present under
// operation=="CreateServerlessCache") are excluded — backup isn't modeled.
func TestElastiCacheServerlessRatesDoesNotCrossMatchEngines(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "REDIS_ECPU", attributes: map[string]string{"regionCode": "us-east-1", "cacheEngine": "Redis", "usagetype": "USE1-ElastiCacheProcessingUnits:Redis", "operation": "CreateServerlessCache"},
			onDemand: []fixtureDimension{{unit: "ElastiCacheProcessingUnit", beginRange: "0", endRange: "Inf", usd: "0.0000000034"}},
		},
		bulkFixtureProduct{
			sku: "REDIS_STORAGE", attributes: map[string]string{"regionCode": "us-east-1", "cacheEngine": "Redis", "usagetype": "USE1-CachedData:Redis", "operation": "CreateServerlessCache"},
			onDemand: []fixtureDimension{{unit: "GB-Hours", beginRange: "0", endRange: "Inf", usd: "0.125"}},
		},
		bulkFixtureProduct{
			sku: "VALKEY_ECPU", attributes: map[string]string{"regionCode": "us-east-1", "cacheEngine": "Valkey", "usagetype": "USE1-ElastiCacheProcessingUnits:Valkey", "operation": "CreateServerlessCache"},
			onDemand: []fixtureDimension{{unit: "ElastiCacheProcessingUnit", beginRange: "0", endRange: "Inf", usd: "0.0000000023"}},
		},
		bulkFixtureProduct{
			sku: "VALKEY_STORAGE", attributes: map[string]string{"regionCode": "us-east-1", "cacheEngine": "Valkey", "usagetype": "USE1-CachedData:Valkey", "operation": "CreateServerlessCache"},
			onDemand: []fixtureDimension{{unit: "GB-Hours", beginRange: "0", endRange: "Inf", usd: "0.084"}},
		},
		bulkFixtureProduct{
			sku: "REDIS_BACKUP_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "cacheEngine": "Redis", "usagetype": "USE1-BackupUsage:Redis", "operation": "CreateServerlessCache"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.085"}},
		},
	)
	bc := newTestBulkClient("AmazonElastiCache", "us-east-1", f)

	ecpuHourly, storageGBHourly, err := elastiCacheServerlessRates(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("elastiCacheServerlessRates: %v", err)
	}
	if ecpuHourly["redis"] != 0.0000000034 {
		t.Errorf("ecpuHourly[redis] = %v, want 0.0000000034", ecpuHourly["redis"])
	}
	if ecpuHourly["valkey"] != 0.0000000023 {
		t.Errorf("ecpuHourly[valkey] = %v, want 0.0000000023 (must not pick Redis's rate)", ecpuHourly["valkey"])
	}
	if storageGBHourly["redis"] != 0.125 {
		t.Errorf("storageGBHourly[redis] = %v, want 0.125", storageGBHourly["redis"])
	}
	if storageGBHourly["valkey"] != 0.084 {
		t.Errorf("storageGBHourly[valkey] = %v, want 0.084 (must not pick Redis's rate)", storageGBHourly["valkey"])
	}
	if _, ok := ecpuHourly["memcached"]; ok {
		t.Error("ecpuHourly must not contain memcached — no fixture SKU for it, would mean a wrong wildcard match")
	}
}

func TestGlueDPUHourlyRatesStandardAndMemoryOptimizedDoNotCrossMatch(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STD", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-ETL-DPU-Hour"},
			onDemand: []fixtureDimension{{unit: "DPU-Hour", beginRange: "0", endRange: "Inf", usd: "0.44"}},
		},
		bulkFixtureProduct{
			sku: "MEMOPT", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-ETL-M-DPU-Hour"},
			onDemand: []fixtureDimension{{unit: "DPU-Hour", beginRange: "0", endRange: "Inf", usd: "0.52"}},
		},
		// Decoys confirmed to exist in the real bulk file, sharing "ETL" and
		// "DPU-Hour" but neither of the two exact canonical suffixes.
		bulkFixtureProduct{
			sku: "FLEX_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-ETL-Flex-DPU-Hour"},
			onDemand: []fixtureDimension{{unit: "DPU-Hour", beginRange: "0", endRange: "Inf", usd: "0.29"}},
		},
		bulkFixtureProduct{
			sku: "RAY_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-ETL-MemOptimized-DPU-Hour"},
			onDemand: []fixtureDimension{{unit: "DPU-Hour", beginRange: "0", endRange: "Inf", usd: "0.44"}},
		},
	)
	bc := newTestBulkClient("AWSGlue", "us-east-1", f)

	standard, memOpt, err := glueDPUHourlyRates(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("glueDPUHourlyRates: %v", err)
	}
	if standard != 0.44 {
		t.Errorf("standard = %v, want 0.44", standard)
	}
	if memOpt != 0.52 {
		t.Errorf("memOpt = %v, want 0.52 (must not pick the Flex or Ray decoys)", memOpt)
	}
}

func TestRDSInstancePriceExtractsPrice(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{
		productFamily: "Database Instance",
		attributes: map[string]string{
			"regionCode": "us-east-1", "instanceType": "db.t3.micro", "databaseEngine": "MySQL", "deploymentOption": "Single-AZ",
		},
		onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.017"}},
	})
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	price, err := rdsInstancePrice(context.Background(), bc, "us-east-1", "db.t3.micro", "MySQL", "Single-AZ")
	if err != nil {
		t.Fatalf("rdsInstancePrice: %v", err)
	}
	if price != 0.017 {
		t.Errorf("price = %v, want 0.017", price)
	}
}

func TestRDSInstancePriceIgnoresWrongDeploymentOption(t *testing.T) {
	// Same instance class + engine, but Multi-AZ -- must not be picked when
	// Single-AZ is requested.
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "SINGLE", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.t3.micro", "databaseEngine": "MySQL", "deploymentOption": "Single-AZ",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.017"}},
		},
		bulkFixtureProduct{
			sku: "MULTI", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.t3.micro", "databaseEngine": "MySQL", "deploymentOption": "Multi-AZ",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.034"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	price, err := rdsInstancePrice(context.Background(), bc, "us-east-1", "db.t3.micro", "MySQL", "Single-AZ")
	if err != nil {
		t.Fatalf("rdsInstancePrice: %v", err)
	}
	if price != 0.017 {
		t.Errorf("price = %v, want 0.017 (the Single-AZ product, not Multi-AZ's 0.034)", price)
	}
}

func TestRDSMultiAZMultiplierDerivesRatio(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{
		productFamily: "Database Instance",
		attributes: map[string]string{
			"regionCode": "us-east-1", "instanceType": rdsMultiAZBenchmarkClass, "databaseEngine": rdsMultiAZBenchmarkEngine, "deploymentOption": "Multi-AZ",
		},
		onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.20"}},
	})
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	multiplier, err := rdsMultiAZMultiplier(context.Background(), bc, "us-east-1", 0.10)
	if err != nil {
		t.Fatalf("rdsMultiAZMultiplier: %v", err)
	}
	if multiplier != 2.0 {
		t.Errorf("multiplier = %v, want 2.0 (0.20 Multi-AZ / 0.10 Single-AZ benchmark)", multiplier)
	}
}

func TestEffectiveRDSInstanceClassesMergesAndDedupes(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "CURATED_AND_DISCOVERED", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.t3.micro", "databaseEngine": "MySQL",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
		},
		bulkFixtureProduct{
			sku: "NEW_DISCOVERED", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r6g.2xlarge", "databaseEngine": "MySQL",
				"deploymentOption": "Single-AZ", "currentGeneration": "Yes",
			},
		},
		bulkFixtureProduct{
			sku: "PREVIOUS_GEN_EXCLUDED", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.m4.large", "databaseEngine": "MySQL",
				"deploymentOption": "Single-AZ", "currentGeneration": "No",
			},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)
	curated := []string{"db.t3.micro", "db.t3.small"} // db.t3.small isn't in the bulk fixture at all

	classes := effectiveRDSInstanceClasses(context.Background(), bc, "us-east-1", curated, "MySQL", "Single-AZ")

	got := map[string]bool{}
	for _, c := range classes {
		got[c] = true
	}
	if !got["db.t3.micro"] || !got["db.t3.small"] {
		t.Errorf("classes = %v, want both curated classes present even though db.t3.small has no bulk match", classes)
	}
	if !got["db.r6g.2xlarge"] {
		t.Errorf("classes = %v, want the newly-discovered db.r6g.2xlarge included", classes)
	}
	if got["db.m4.large"] {
		t.Errorf("classes = %v, want the previous-generation db.m4.large excluded from discovery", classes)
	}
	count := 0
	for _, c := range classes {
		if c == "db.t3.micro" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("db.t3.micro appears %d times in classes = %v, want exactly 1 (curated and discovered must dedupe)", count, classes)
	}
}

func TestEffectiveRDSInstanceClassesFallsBackToCuratedOnDiscoveryFailure(t *testing.T) {
	bc := newBulkClient(&fakeBulkHTTPClient{responses: map[string]fakeBulkResponse{}}, newBulkIndexCache(), nil)
	curated := []string{"db.t3.micro", "db.t3.small"}

	classes := effectiveRDSInstanceClasses(context.Background(), bc, "us-east-1", curated, "MySQL", "Single-AZ")

	if len(classes) != len(curated) {
		t.Errorf("classes = %v, want exactly curated (%v) when discovery fails", classes, curated)
	}
}

func TestRDSMultiAZMultiplierRejectsNonPositiveBenchmark(t *testing.T) {
	bc := newTestBulkClient("AmazonRDS", "us-east-1", newBulkFileFixture())
	if _, err := rdsMultiAZMultiplier(context.Background(), bc, "us-east-1", 0); err == nil {
		t.Fatal("rdsMultiAZMultiplier() = nil error, want an error for a non-positive Single-AZ benchmark price")
	}
}

func TestS3MonthlyPerGBRequiresEveryStorageClass(t *testing.T) {
	var products []bulkFixtureProduct
	for _, class := range s3ClassToCatalogKey {
		products = append(products, bulkFixtureProduct{
			productFamily: "Storage",
			attributes:    map[string]string{"regionCode": "us-east-1", "storageClass": class.storageClass, "volumeType": class.volumeType},
			onDemand:      []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.023"}},
		})
	}
	bc := newTestBulkClient("AmazonS3", "us-east-1", newBulkFileFixture(products...))

	prices, err := s3MonthlyPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("s3MonthlyPerGB: %v", err)
	}
	for key := range s3ClassToCatalogKey {
		if prices[key] != 0.023 {
			t.Errorf("prices[%q] = %v, want 0.023", key, prices[key])
		}
	}
}

func TestS3MonthlyPerGBErrorsWhenAStorageClassIsMissing(t *testing.T) {
	// Only "standard" present.
	f := newBulkFileFixture(bulkFixtureProduct{
		productFamily: "Storage",
		attributes:    map[string]string{"regionCode": "us-east-1", "storageClass": "General Purpose", "volumeType": "Standard"},
		onDemand:      []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.023"}},
	})
	bc := newTestBulkClient("AmazonS3", "us-east-1", f)

	if _, err := s3MonthlyPerGB(context.Background(), bc, "us-east-1"); err == nil {
		t.Fatal("s3MonthlyPerGB() = nil error, want an error when a storage class has no matching product")
	}
}

func TestS3MonthlyPerGBIgnoresOtherProductFamilies(t *testing.T) {
	// A same-attributes product but productFamily != "Storage" (e.g. a
	// request/data-transfer line item) must not be picked -- this is the
	// productFamily filter bulkFile.injectProductFamilyAttribute exists for.
	// Every real storage class still needs a "Storage"-family fixture too,
	// since s3MonthlyPerGB requires all of them to succeed.
	products := []bulkFixtureProduct{
		{
			sku: "WRONG_FAMILY", productFamily: "Fee",
			attributes: map[string]string{"regionCode": "us-east-1", "storageClass": "General Purpose", "volumeType": "Standard"},
			onDemand:   []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	}
	for _, class := range s3ClassToCatalogKey {
		products = append(products, bulkFixtureProduct{
			productFamily: "Storage",
			attributes:    map[string]string{"regionCode": "us-east-1", "storageClass": class.storageClass, "volumeType": class.volumeType},
			onDemand:      []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.023"}},
		})
	}
	bc := newTestBulkClient("AmazonS3", "us-east-1", newBulkFileFixture(products...))

	prices, err := s3MonthlyPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("s3MonthlyPerGB: %v", err)
	}
	if prices["standard"] != 0.023 {
		t.Errorf("prices[standard] = %v, want 0.023 (must skip the Fee-family decoy)", prices["standard"])
	}
}

func TestEFSMonthlyPerGBBothTiers(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STD", productFamily: "Storage",
			attributes: map[string]string{"regionCode": "us-east-1", "storageClass": "General Purpose", "usagetype": "TimedStorage-ByteHrs"},
			onDemand:   []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.30"}},
		},
		bulkFixtureProduct{
			sku: "IA", productFamily: "Storage",
			attributes: map[string]string{"regionCode": "us-east-1", "storageClass": "Infrequent Access", "usagetype": "IATimedStorage-ByteHrs"},
			onDemand:   []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.025"}},
		},
		bulkFixtureProduct{
			sku: "OZ", productFamily: "Storage",
			attributes: map[string]string{"regionCode": "us-east-1", "storageClass": "One Zone-General Purpose", "usagetype": "TimedStorage-Z-ByteHrs"},
			onDemand:   []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.16"}},
		},
		bulkFixtureProduct{
			sku: "OZIA", productFamily: "Storage",
			attributes: map[string]string{"regionCode": "us-east-1", "storageClass": "One Zone-Infrequent Access", "usagetype": "IATimedStorage-Z-ByteHrs"},
			onDemand:   []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.0133"}},
		},
	)
	bc := newTestBulkClient("AmazonEFS", "us-east-1", f)

	prices, err := efsMonthlyPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("efsMonthlyPerGB: %v", err)
	}
	if prices["standard"] != 0.30 {
		t.Errorf("prices[standard] = %v, want 0.30", prices["standard"])
	}
	if prices["infrequent_access"] != 0.025 {
		t.Errorf("prices[infrequent_access] = %v, want 0.025", prices["infrequent_access"])
	}
	if prices["onezone"] != 0.16 {
		t.Errorf("prices[onezone] = %v, want 0.16", prices["onezone"])
	}
	if prices["onezone_infrequent_access"] != 0.0133 {
		t.Errorf("prices[onezone_infrequent_access] = %v, want 0.0133", prices["onezone_infrequent_access"])
	}
}

func TestELBHourlyPricesAllFourTypes(t *testing.T) {
	var products []bulkFixtureProduct
	for family := range elbFamilyToCatalogKey {
		products = append(products, bulkFixtureProduct{
			sku: family, productFamily: family,
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-LoadBalancerUsage"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.025"}},
		})
	}
	bc := newTestBulkClient("AWSELB", "us-east-1", newBulkFileFixture(products...))

	prices, err := elbHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("elbHourlyPrices: %v", err)
	}
	for _, catalogKey := range elbFamilyToCatalogKey {
		if prices[catalogKey] != 0.025 {
			t.Errorf("prices[%q] = %v, want 0.025", catalogKey, prices[catalogKey])
		}
	}
}

func TestELBHourlyPricesExcludesTrustStoreUsageType(t *testing.T) {
	// "TS-LoadBalancerUsage" is a Trust Store line item AWS reports
	// alongside real usage -- matchesUsageTypeExact's exclude list must
	// keep it from being mistaken for the real per-hour rate.
	products := []bulkFixtureProduct{
		{
			sku: "TRUST_STORE", productFamily: "Load Balancer-Application",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "TS-LoadBalancerUsage"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
		{
			sku: "REAL_ALB", productFamily: "Load Balancer-Application",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-LoadBalancerUsage"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.025"}},
		},
	}
	for family := range elbFamilyToCatalogKey {
		if family == "Load Balancer-Application" {
			continue
		}
		products = append(products, bulkFixtureProduct{
			sku: family, productFamily: family,
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-LoadBalancerUsage"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.01"}},
		})
	}
	bc := newTestBulkClient("AWSELB", "us-east-1", newBulkFileFixture(products...))

	prices, err := elbHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("elbHourlyPrices: %v", err)
	}
	if prices["alb"] != 0.025 {
		t.Errorf("prices[alb] = %v, want 0.025 (must skip the Trust Store line item, not just take the first match)", prices["alb"])
	}
}

func TestNatGatewayPricesHourlyAndPerGB(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "HOURLY", productFamily: "NAT Gateway",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-NatGateway-Hours"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.045"}},
		},
		bulkFixtureProduct{
			sku: "PERGB", productFamily: "NAT Gateway",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-NatGateway-Bytes"},
			onDemand:   []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.045"}},
		},
	)
	bc := newTestBulkClient("AmazonEC2", "us-east-1", f)

	gotHourly, gotPerGB, err := natGatewayPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("natGatewayPrices: %v", err)
	}
	if gotHourly != 0.045 || gotPerGB != 0.045 {
		t.Errorf("(hourly, perGB) = (%v, %v), want (0.045, 0.045)", gotHourly, gotPerGB)
	}
}

func TestEC2DedicatedHostFamilyHourlyPricesIgnoresNonHostTenancy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "HOST", productFamily: "Dedicated Host",
			attributes: map[string]string{"regionCode": "us-east-1", "tenancy": "Host", "instanceType": "m5"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "4.032"}},
		},
		bulkFixtureProduct{
			sku: "SHARED_DECOY", productFamily: "Dedicated Host",
			attributes: map[string]string{"regionCode": "us-east-1", "tenancy": "Shared", "instanceType": "m5"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonEC2", "us-east-1", f)

	prices, err := ec2DedicatedHostFamilyHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("ec2DedicatedHostFamilyHourlyPrices: %v", err)
	}
	if prices["m5"] != 4.032 {
		t.Errorf("prices[m5] = %v, want 4.032 (must skip the Shared-tenancy decoy)", prices["m5"])
	}
}

func TestElasticIPHourly(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{
		productFamily: "IP Address",
		attributes:    map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-PublicIPv4:InUseAddress"},
		onDemand:      []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.005"}},
	})
	bc := newTestBulkClient("AmazonVPC", "us-east-1", f)

	price, err := elasticIPHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("elasticIPHourly: %v", err)
	}
	if price != 0.005 {
		t.Errorf("price = %v, want 0.005", price)
	}
}

func TestDataOutPricePerGBPicksFirstTier(t *testing.T) {
	tier1 := bulkFixtureProduct{
		sku: "TIER1", productFamily: "Data Transfer",
		attributes: map[string]string{"fromRegionCode": "us-east-1", "transferType": "AWS Outbound"},
		onDemand:   []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "10240", usd: "0.09"}},
	}
	tier2 := bulkFixtureProduct{
		sku: "TIER2", productFamily: "Data Transfer",
		attributes: map[string]string{"fromRegionCode": "us-east-1", "transferType": "AWS Outbound"},
		onDemand:   []fixtureDimension{{unit: "GB", beginRange: "10240", endRange: "Inf", usd: "0.085"}},
	}
	bc := newTestBulkClient("AWSDataTransfer", "us-east-1", newBulkFileFixture(tier1, tier2))

	price, err := dataOutPricePerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("dataOutPricePerGB: %v", err)
	}
	if price != 0.09 {
		t.Errorf("price = %v, want 0.09 (the BeginRange=0 tier, not the higher tier)", price)
	}
}

func TestDataOutPricePerGBIgnoresOtherRegions(t *testing.T) {
	// The critical regression this test guards against: AWSDataTransfer's
	// bulk file (confirmed against the real AWS download this session) is
	// NOT region-scoped the way most other services' are -- one file
	// contains every region's "fromRegionCode" products. Without the
	// explicit fromRegionCode check in dataOutPricePerGB's predicate, this
	// would nondeterministically return whichever region Go's map iteration
	// happened to visit first.
	usEast := bulkFixtureProduct{
		sku: "US_EAST", productFamily: "Data Transfer",
		attributes: map[string]string{"fromRegionCode": "us-east-1", "transferType": "AWS Outbound"},
		onDemand:   []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.09"}},
	}
	apSouth := bulkFixtureProduct{
		sku: "AP_SOUTH", productFamily: "Data Transfer",
		attributes: map[string]string{"fromRegionCode": "ap-south-1", "transferType": "AWS Outbound"},
		onDemand:   []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.1093"}},
	}
	bc := newTestBulkClient("AWSDataTransfer", "us-east-1", newBulkFileFixture(usEast, apSouth))

	price, err := dataOutPricePerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("dataOutPricePerGB: %v", err)
	}
	if price != 0.09 {
		t.Errorf("price = %v, want 0.09 (us-east-1's rate, not ap-south-1's 0.1093)", price)
	}
}

// TestRedshiftNodeInstanceHourlyPricesReturnsDistinctRatesPerType confirms
// the per-node-type map is built directly from the real "instanceType"
// attribute (unlike MSK, no usagetype string parsing needed) and doesn't
// cross-match types.
func TestRedshiftNodeInstanceHourlyPricesReturnsDistinctRatesPerType(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "DC2_LARGE", productFamily: "Compute Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "dc2.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.25"}},
		},
		bulkFixtureProduct{
			sku: "RA3_XLPLUS", productFamily: "Compute Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "ra3.xlplus"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "1.086"}},
		},
	)
	bc := newTestBulkClient("AmazonRedshift", "us-east-1", f)

	prices, err := redshiftNodeInstanceHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("redshiftNodeInstanceHourlyPrices: %v", err)
	}
	if prices["dc2.large"] != 0.25 {
		t.Errorf("prices[dc2.large] = %v, want 0.25", prices["dc2.large"])
	}
	if prices["ra3.xlplus"] != 1.086 {
		t.Errorf("prices[ra3.xlplus] = %v, want 1.086 (must not pick dc2.large's rate)", prices["ra3.xlplus"])
	}
}

// TestOpenSearchInstanceHourlyPricesReturnsDistinctRatesPerType confirms
// the per-instance-type map filters strictly on the real "Amazon
// OpenSearch Service Instance" productFamily, excluding a same-region
// decoy from a different OpenSearch product family (e.g. Volume/
// Ingestion/Serverless) that might otherwise carry a similar-looking
// attribute set.
func TestOpenSearchInstanceHourlyPricesReturnsDistinctRatesPerType(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "M5_LARGE", productFamily: "Amazon OpenSearch Service Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "m5.large.search", "usagetype": "ESInstance:m5.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.142"}},
		},
		bulkFixtureProduct{
			sku: "R6G_LARGE", productFamily: "Amazon OpenSearch Service Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "r6g.large.search", "usagetype": "ESInstance:r6g.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.167"}},
		},
		// Same family and instanceType: the Extended Support surcharge row
		// (real usagetype shape), given a different price so picking it
		// would show.
		bulkFixtureProduct{
			sku: "R6G_LARGE_EXT", productFamily: "Amazon OpenSearch Service Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "r6g.large.search", "usagetype": "EnhancedOSExtendedSupport:r6g.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.99"}},
		},
		bulkFixtureProduct{
			sku: "VOLUME_DECOY", productFamily: "Amazon OpenSearch Service Volume",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "m5.large.search"},
			onDemand:   []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.135"}},
		},
	)
	bc := newTestBulkClient("AmazonES", "us-east-1", f)

	prices, err := openSearchInstanceHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("openSearchInstanceHourlyPrices: %v", err)
	}
	if prices["m5.large.search"] != 0.142 {
		t.Errorf("prices[m5.large.search] = %v, want 0.142 (must not pick the Volume decoy's 0.135)", prices["m5.large.search"])
	}
	if prices["r6g.large.search"] != 0.167 {
		t.Errorf("prices[r6g.large.search] = %v, want 0.167 (not the Extended Support row's 0.99)", prices["r6g.large.search"])
	}
	ext, err := openSearchExtendedSupportHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("openSearchExtendedSupportHourlyPrices: %v", err)
	}
	if len(ext) != 1 || ext["r6g.large.search"] != 0.99 {
		t.Errorf("extended support = %v, want only r6g.large.search 0.99", ext)
	}
}

// TestElastiCacheNodeEngineHourlyPricesDoesNotCrossMatchEngines confirms
// the same node type resolves to different prices for different engines
// (Redis/Memcached share a rate class, Valkey is cheaper), and that
// ExtendedSupport surcharge SKUs are excluded the same way
// elastiCacheNodeHourly already excludes them for its single-type fetch.
func TestElastiCacheNodeEngineHourlyPricesDoesNotCrossMatchEngines(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "R6G_REDIS", productFamily: "Cache Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "cache.r6g.large", "cacheEngine": "Redis", "usagetype": "USE1-NodeUsage:cache.r6g.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.226"}},
		},
		bulkFixtureProduct{
			sku: "R6G_VALKEY", productFamily: "Cache Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "cache.r6g.large", "cacheEngine": "Valkey", "usagetype": "USE1-NodeUsage:cache.r6g.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.163"}},
		},
		bulkFixtureProduct{
			sku: "EXT_SUPPORT_DECOY", productFamily: "Cache Instance",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "cache.r6g.large", "cacheEngine": "Redis", "usagetype": "USE1-ExtendedSupportYr1_Yr2-NodeUsage:cache.r6g.large"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.339"}},
		},
	)
	bc := newTestBulkClient("AmazonElastiCache", "us-east-1", f)

	prices, err := elastiCacheNodeEngineHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("elastiCacheNodeEngineHourlyPrices: %v", err)
	}
	if prices["cache.r6g.large_redis"] != 0.226 {
		t.Errorf("prices[cache.r6g.large_redis] = %v, want 0.226 (must not pick the ExtendedSupport decoy's 0.339)", prices["cache.r6g.large_redis"])
	}
	if prices["cache.r6g.large_valkey"] != 0.163 {
		t.Errorf("prices[cache.r6g.large_valkey] = %v, want 0.163 (must not pick Redis's rate)", prices["cache.r6g.large_valkey"])
	}
}

// TestM2InstanceEngineHourlyPricesDoesNotCrossMatchEngines confirms the
// same instance type resolves to different prices for the two real
// aws_m2_environment engines (Enterprise Server/microfocus is real-world
// ~18x pricier per vCPU than Blu Age Runtime/bluage), that a same-priced
// "Blu Age Runtime on EC2" decoy (a different, self-managed deployment
// mode, not aws_m2_environment) doesn't get matched in under the bluage
// key, and that a Free-tier SKU doesn't zero out the real paid rate.
func TestM2InstanceEngineHourlyPricesDoesNotCrossMatchEngines(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "ENTERPRISE_SERVER_LARGE", productFamily: "AWS Managed Services",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "m5.large", "productName": "Enterprise Server", "usagetype": "USE1-m5.largeEnterpriseServer", "freetier": "Paid"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "5.55"}},
		},
		bulkFixtureProduct{
			sku: "BLUAGE_RUNTIME_LARGE", productFamily: "AWS Managed Services",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "m5.large", "productName": "Blu Age Runtime", "usagetype": "USE1-m5.largeBluAgeRuntime", "freetier": "Paid"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.31"}},
		},
		bulkFixtureProduct{
			sku: "BLUAGE_RUNTIME_EC2_DECOY", productFamily: "AWS Managed Services",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "m5.large", "productName": "Blu Age Runtime on EC2", "usagetype": "USE1-m5.largeBluAgeRuntime-EC2Deployed", "freetier": "Paid"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.28"}},
		},
		bulkFixtureProduct{
			sku: "ENTERPRISE_SERVER_FREE_DECOY", productFamily: "AWS Managed Services",
			attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "m5.large", "productName": "Enterprise Server", "usagetype": "USE1-m5.largeEnterpriseServer-Free", "freetier": "Free"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0"}},
		},
	)
	bc := newTestBulkClient("AWSM2", "us-east-1", f)

	prices, err := m2InstanceEngineHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("m2InstanceEngineHourlyPrices: %v", err)
	}
	if prices["m5.large_microfocus"] != 5.55 {
		t.Errorf("prices[m5.large_microfocus] = %v, want 5.55 (must not be zeroed by the Free-tier decoy)", prices["m5.large_microfocus"])
	}
	if prices["m5.large_bluage"] != 0.31 {
		t.Errorf("prices[m5.large_bluage] = %v, want 0.31 (must not pick the 'Blu Age Runtime on EC2' decoy's 0.28)", prices["m5.large_bluage"])
	}
	if len(prices) != 2 {
		t.Errorf("len(prices) = %d, want 2 (Free-tier and 'on EC2' decoys must not leak in as extra keys)", len(prices))
	}
}

// TestVpcGatewayEndpointHourlyIsAlwaysZero confirms the Gateway VPC
// endpoint rate is a hardcoded, confirmed real $0 — no bulk fetch, no
// possibility of ever accidentally matching another endpointType's SKU.
func TestVpcGatewayEndpointHourlyIsAlwaysZero(t *testing.T) {
	price, err := vpcGatewayEndpointHourly(context.Background(), nil, "us-east-1")
	if err != nil {
		t.Fatalf("vpcGatewayEndpointHourly: %v", err)
	}
	if price != 0 {
		t.Errorf("price = %v, want 0", price)
	}
}

// TestVpcGatewayLoadBalancerEndpointHourlyDoesNotCrossMatchOtherTypes
// confirms Gateway Load Balancer Endpoint hours resolve to their own real
// rate, not Interface/PrivateLink's or Resource's decoy SKUs that happen to
// share the same "VpcEndpoint" usagetype prefix.
func TestVpcGatewayLoadBalancerEndpointHourlyDoesNotCrossMatchOtherTypes(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "GWLBE_HOURS", productFamily: "VpcEndpoint",
			attributes: map[string]string{"regionCode": "us-east-1", "endpointType": "Gateway Load Balancer Endpoint", "usagetype": "USE1-VpcEndpoint-GWLBE-Hours"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.01"}},
		},
		bulkFixtureProduct{
			sku: "INTERFACE_DECOY", productFamily: "VpcEndpoint",
			attributes: map[string]string{"regionCode": "us-east-1", "endpointType": "PrivateLink", "usagetype": "USE1-VpcEndpoint-Hours"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.01"}},
		},
		bulkFixtureProduct{
			sku: "RESOURCE_DECOY", productFamily: "VpcEndpoint",
			attributes: map[string]string{"regionCode": "us-east-1", "endpointType": "Resource", "usagetype": "USE1-VpcEndpoint-Resource-Hours"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.02"}},
		},
	)
	bc := newTestBulkClient("AmazonVPC", "us-east-1", f)

	price, err := vpcGatewayLoadBalancerEndpointHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("vpcGatewayLoadBalancerEndpointHourly: %v", err)
	}
	if price != 0.01 {
		t.Errorf("price = %v, want 0.01", price)
	}
}

// TestVpcResourceEndpointHourlyDoesNotCrossMatchODBVariant confirms the
// plain Resource endpoint rate is picked, not the separate, higher-priced
// "VpcEndpoint-ODB-Resource-Hours" SKU (Oracle Database@AWS's own Resource-
// endpoint variant) that shares the same "-Resource-Hours" tail.
func TestVpcResourceEndpointHourlyDoesNotCrossMatchODBVariant(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "RESOURCE_HOURS", productFamily: "VpcEndpoint",
			attributes: map[string]string{"regionCode": "us-east-1", "endpointType": "Resource", "usagetype": "USE1-VpcEndpoint-Resource-Hours"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.02"}},
		},
		bulkFixtureProduct{
			sku: "ODB_RESOURCE_DECOY", productFamily: "VpcEndpoint",
			attributes: map[string]string{"regionCode": "us-east-1", "endpointType": "Resource", "usagetype": "USE1-VpcEndpoint-ODB-Resource-Hours"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.10"}},
		},
	)
	bc := newTestBulkClient("AmazonVPC", "us-east-1", f)

	price, err := vpcResourceEndpointHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("vpcResourceEndpointHourly: %v", err)
	}
	if price != 0.02 {
		t.Errorf("price = %v, want 0.02 (must not pick the ODB Resource decoy's 0.10)", price)
	}
}

// TestFmsPolicyMonthlyPicksAnyProtectionType confirms the fetch works off
// a single matched product regardless of which protection type's SKU it
// happens to be — real bulk data confirms all 13 Firewall Manager policy
// SKUs (Security Group, WAF, Network ACL, Network Firewall, DNS Firewall,
// PaloAlto, Fortinet, Shield) are priced identically at $100/mo, so no
// per-type matching is needed.
func TestFmsPolicyMonthlyPicksAnyProtectionType(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "SECURITY_GROUP", productFamily: "Firewall Manager Policy",
			attributes: map[string]string{"regionCode": "us-east-1", "platoprotectionpolicytype": "Policy-Security-Group"},
			onDemand:   []fixtureDimension{{unit: "Months", beginRange: "0", endRange: "Inf", usd: "100"}},
		},
		bulkFixtureProduct{
			sku: "SHIELD", productFamily: "Firewall Manager Policy",
			attributes: map[string]string{"regionCode": "us-east-1", "platoprotectionpolicytype": "Policy-Shield"},
			onDemand:   []fixtureDimension{{unit: "Months", beginRange: "0", endRange: "Inf", usd: "100"}},
		},
	)
	bc := newTestBulkClient("AWSFMS", "us-east-1", f)

	price, err := fmsPolicyMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("fmsPolicyMonthly: %v", err)
	}
	if price != 100 {
		t.Errorf("price = %v, want 100", price)
	}
}

// TestRoute53RecoveryControlClusterHourlyDoesNotCrossMatchOtherSKUs
// confirms the real per-cluster hourly rate is picked, not the separate
// per-readiness-check-hour or per-region-switch-plan SKUs that live in the
// same real AWSR53AppRecoveryController bulk file.
func TestRoute53RecoveryControlClusterHourlyDoesNotCrossMatchOtherSKUs(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "CLUSTER_HOURS", productFamily: "ARC",
			attributes: map[string]string{"usagetype": "Global-Cluster-Hours"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "2.5"}},
		},
		bulkFixtureProduct{
			sku: "READINESS_CHECK_DECOY", productFamily: "ARC",
			attributes: map[string]string{"usagetype": "Global-ReadinessCheck-Hours"},
			onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.045"}},
		},
		bulkFixtureProduct{
			sku: "REGION_SWITCH_DECOY", productFamily: "ARC",
			attributes: map[string]string{"usagetype": "Global-AmazonARCRegionSwitchPlan"},
			onDemand:   []fixtureDimension{{unit: "Months", beginRange: "0", endRange: "Inf", usd: "70"}},
		},
	)
	bc := newTestBulkClient("AWSR53AppRecoveryController", "aws-other", f)

	price, err := route53RecoveryControlClusterHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("route53RecoveryControlClusterHourly: %v", err)
	}
	if price != 2.5 {
		t.Errorf("price = %v, want 2.5 (must not pick the readiness-check or region-switch decoys)", price)
	}
}

// TestRoute53HealthCheckOptionMonthlyDoesNotCrossMatchNonAWSTier confirms
// the AWS-endpoint Option surcharge rate is picked, not the pricier
// non-AWS-endpoint Option rate that lives in the same real bulk file.
func TestRoute53HealthCheckOptionMonthlyDoesNotCrossMatchNonAWSTier(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "OPTION_AWS", productFamily: "DNS Health Check",
			attributes: map[string]string{"usagetype": "Health-Check-Option-AWS"},
			onDemand:   []fixtureDimension{{unit: "Feature-Mo", beginRange: "0", endRange: "Inf", usd: "1.00"}},
		},
		bulkFixtureProduct{
			sku: "OPTION_NON_AWS_DECOY", productFamily: "DNS Health Check",
			attributes: map[string]string{"usagetype": "Health-Check-Option-Non-AWS"},
			onDemand:   []fixtureDimension{{unit: "Feature-Mo", beginRange: "0", endRange: "Inf", usd: "2.00"}},
		},
	)
	bc := newTestBulkClient("AmazonRoute53", "aws-other", f)

	price, err := route53HealthCheckOptionMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("route53HealthCheckOptionMonthly: %v", err)
	}
	if price != 1.00 {
		t.Errorf("price = %v, want 1.00 (must not pick the non-AWS decoy's 2.00)", price)
	}
}

// TestRDSBackupStoragePricePerGBMonthPicksGenericEngineNotDecoy is a
// regression test: RDS:ChargedBackupUsage exists as many near-duplicate
// engine-specific SKUs (MySQL, Oracle, SQL Server, ...) plus one generic
// databaseEngine="Any" SKU that's the one this catalog actually wants (a
// single flat rate regardless of engine, matching HourlyRate's own
// engine-agnostic backup formula) — this confirms the "Any" one is picked
// even when an engine-specific decoy with a different price is present,
// and that the region-code-prefixed usagetype variant (every region but
// us-east-1) still resolves.
func TestRDSBackupStoragePricePerGBMonthPicksGenericEngineNotDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "MYSQL_DECOY", productFamily: "Storage Snapshot",
			attributes: map[string]string{
				"regionCode": "ap-southeast-1", "usagetype": "APS1-RDS:ChargedBackupUsage",
				"databaseEngine": "MySQL", "deploymentOption": "Single-AZ", "storageMedia": "AmazonS3",
			},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.999"}},
		},
		bulkFixtureProduct{
			sku: "GENERIC", productFamily: "Storage Snapshot",
			attributes: map[string]string{
				"regionCode": "ap-southeast-1", "usagetype": "APS1-RDS:ChargedBackupUsage",
				"databaseEngine": "Any", "deploymentOption": "Single-AZ", "storageMedia": "AmazonS3",
			},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.095"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "ap-southeast-1", f)

	price, err := rdsBackupStoragePricePerGBMonth(context.Background(), bc, "ap-southeast-1")
	if err != nil {
		t.Fatalf("rdsBackupStoragePricePerGBMonth: %v", err)
	}
	if price != 0.095 {
		t.Errorf("price = %v, want 0.095 (the generic databaseEngine=Any rate, not the MySQL-specific decoy's 0.999)", price)
	}
}

// A per-unit usagetype must match only itself or itself behind a region
// code: Kinesis "ReadBytes" (enhanced fan-out) must not pick
// "LongTermRetention-ReadBytes", nor "LongTermRetention-ByteHrs" pick
// "OnDemand-LongTermRetention-ByteHrs" (found 2026-12-02).
func TestRegionPrefixedUsageType(t *testing.T) {
	for _, c := range []struct {
		ut, canonical string
		want          bool
	}{
		{"ReadBytes", "ReadBytes", true},
		{"EU-ReadBytes", "ReadBytes", true},
		{"USW2-ReadBytes", "ReadBytes", true},
		{"LongTermRetention-ReadBytes", "ReadBytes", false},
		{"EU-LongTermRetention-ReadBytes", "ReadBytes", false},
		{"OnDemand-LongTermRetention-ByteHrs", "LongTermRetention-ByteHrs", false},
		{"EU-OnDemand-LongTermRetention-ByteHrs", "LongTermRetention-ByteHrs", false},
		{"APN1-KafkaServerless-PartitionHours", "KafkaServerless-PartitionHours", true},
		{"-ReadBytes", "ReadBytes", false},
	} {
		if got := regionPrefixedUsageType(c.ut, c.canonical); got != c.want {
			t.Errorf("regionPrefixedUsageType(%q, %q) = %v, want %v", c.ut, c.canonical, got, c.want)
		}
	}
}

// AWSGlue il-central-1's rows (2026-12-23): the standard DPU and its Gen2
// and Graviton variants, no memory-optimized "ETL-M-DPU-Hour". The
// standard rate must survive; memory-optimized stays 0 (not sold there).
func TestGlueDPUHourlyRatesWithoutMemoryOptimized(t *testing.T) {
	row := func(sku, usagetype, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{
			sku: sku, attributes: map[string]string{"regionCode": "il-central-1", "usagetype": usagetype},
			onDemand: []fixtureDimension{{unit: "DPU-Hour", beginRange: "0", endRange: "Inf", usd: usd}},
		}
	}
	f := newBulkFileFixture(
		row("STD", "ILC1-ETL-DPU-Hour", "0.44"),
		row("GEN2", "ILC1-ETL-DPU-Hour-Gen2", "0.308"),
		row("GRAV", "ILC1-ETL-DPU-Hour-Graviton-Gen2", "0.277"),
	)
	bc := newTestBulkClient("AWSGlue", "il-central-1", f)

	standard, memOpt, err := glueDPUHourlyRates(context.Background(), bc, "il-central-1")
	if err != nil {
		t.Fatalf("glueDPUHourlyRates: %v (a missing memory-optimized row must not drop the standard rate)", err)
	}
	if standard != 0.44 {
		t.Errorf("standard = %v, want 0.44 (not the Gen2 0.308 or Graviton 0.277 rows)", standard)
	}
	if memOpt != 0 {
		t.Errorf("memOpt = %v, want 0 (not sold in il-central-1)", memOpt)
	}

	if _, _, err := glueDPUHourlyRates(context.Background(), newTestBulkClient("AWSGlue", "il-central-1", newBulkFileFixture()), "il-central-1"); err == nil {
		t.Error("no Glue DPU rows at all must be an error")
	}
}
