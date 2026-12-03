package pricing

import (
	"context"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

func TestEC2LinuxPriceExtractsPriceAndIgnoresOtherOS(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "LINUX", productFamily: "Compute Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "t3.micro", "operatingSystem": "Linux",
				"tenancy": "Shared", "preInstalledSw": "NA", "capacitystatus": "Used", "licenseModel": "No License required",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.0104"}},
		},
		bulkFixtureProduct{
			sku: "WINDOWS_DECOY", productFamily: "Compute Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "t3.micro", "operatingSystem": "Windows",
				"tenancy": "Shared", "preInstalledSw": "NA", "capacitystatus": "Used", "licenseModel": "No License required",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonEC2", "us-east-1", f)

	price, err := ec2LinuxPrice(context.Background(), bc, "us-east-1", "t3.micro")
	if err != nil {
		t.Fatalf("ec2LinuxPrice: %v", err)
	}
	if price != 0.0104 {
		t.Errorf("price = %v, want 0.0104 (must skip the Windows decoy)", price)
	}
}

func TestEC2LinuxPriceNoMatchingProduct(t *testing.T) {
	bc := newTestBulkClient("AmazonEC2", "us-east-1", newBulkFileFixture())
	_, err := ec2LinuxPrice(context.Background(), bc, "us-east-1", "m5.24xlarge")
	if err == nil {
		t.Fatal("ec2LinuxPrice() = nil error, want an error when AWS returns no matching product")
	}
}

func TestEC2LinuxReservedPriceUsesReservedTerm(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{
		productFamily: "Compute Instance",
		attributes: map[string]string{
			"regionCode": "us-east-1", "instanceType": "t3.medium", "operatingSystem": "Linux",
			"tenancy": "Shared", "preInstalledSw": "NA", "capacitystatus": "Used", "licenseModel": "No License required",
		},
		reserved: &bulkFixtureReservedTerm{leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "0.029"},
	})
	bc := newTestBulkClient("AmazonEC2", "us-east-1", f)

	price, err := ec2LinuxReservedPrice(context.Background(), bc, "us-east-1", "t3.medium")
	if err != nil {
		t.Fatalf("ec2LinuxReservedPrice: %v", err)
	}
	if price != 0.029 {
		t.Errorf("price = %v, want 0.029", price)
	}
}

func TestEBSMonthlyPerGBRequiresEveryVolumeType(t *testing.T) {
	var products []bulkFixtureProduct
	for _, vt := range ebsVolumeTypes {
		products = append(products, bulkFixtureProduct{
			productFamily: "Storage",
			attributes:    map[string]string{"regionCode": "us-east-1", "volumeApiName": vt},
			onDemand:      []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.08"}},
		})
	}
	bc := newTestBulkClient("AmazonEC2", "us-east-1", newBulkFileFixture(products...))

	prices, err := ebsMonthlyPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("ebsMonthlyPerGB: %v", err)
	}
	for _, vt := range ebsVolumeTypes {
		if prices[vt] != 0.08 {
			t.Errorf("prices[%q] = %v, want 0.08", vt, prices[vt])
		}
	}
}

func TestEBSMonthlyPerGBErrorsWhenAVolumeTypeIsMissing(t *testing.T) {
	// Only gp3 present -- gp2/io1/io2/st1/sc1 all missing from the fixture.
	f := newBulkFileFixture(bulkFixtureProduct{
		productFamily: "Storage",
		attributes:    map[string]string{"regionCode": "us-east-1", "volumeApiName": "gp3"},
		onDemand:      []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.08"}},
	})
	bc := newTestBulkClient("AmazonEC2", "us-east-1", f)

	if _, err := ebsMonthlyPerGB(context.Background(), bc, "us-east-1"); err == nil {
		t.Fatal("ebsMonthlyPerGB() = nil error, want an error when a volume type has no matching product")
	}
}

func TestDynamoRCUPriceMonthlyPicksPostFreeTierRate(t *testing.T) {
	// AWS bills the first 25 units/month free (BeginRange 0) and a real
	// rate beyond that (BeginRange 25) -- dynamoCapacityPriceMonthly must pick
	// the latter via maxBeginRangeDimension, not the free-tier dimension.
	// A decoy DDB-WriteUnits product (same region) is included too, so the
	// "group" predicate is exercised, not just the tier logic.
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "RCU", productFamily: "Provisioned IOPS",
			attributes: map[string]string{"regionCode": "us-east-1", "group": "DDB-ReadUnits", "usagetype": "ReadCapacityUnit-Hrs"},
			onDemand: []fixtureDimension{
				{unit: "ReadCapacityUnit-Hrs", beginRange: "0", endRange: "25", usd: "0"},
				{unit: "ReadCapacityUnit-Hrs", beginRange: "25", endRange: "Inf", usd: "0.00013"},
			},
		},
		bulkFixtureProduct{
			sku: "WCU_DECOY", productFamily: "Provisioned IOPS",
			attributes: map[string]string{"regionCode": "us-east-1", "group": "DDB-WriteUnits", "usagetype": "WriteCapacityUnit-Hrs"},
			onDemand:   []fixtureDimension{{unit: "WriteCapacityUnit-Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonDynamoDB", "us-east-1", f)

	monthly, err := dynamoRCUPriceMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("dynamoRCUPriceMonthly: %v", err)
	}
	want := 0.00013 * cost.HoursPerMonth
	if monthly != want {
		t.Errorf("monthly = %v, want %v (post-free-tier hourly rate x hours/month, must not pick the DDB-WriteUnits decoy)", monthly, want)
	}
}

func TestDynamoWCUPriceMonthlyUsesWriteUnitsGroup(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{
		productFamily: "Provisioned IOPS",
		attributes:    map[string]string{"regionCode": "us-east-1", "group": "DDB-WriteUnits", "usagetype": "WriteCapacityUnit-Hrs"},
		onDemand:      []fixtureDimension{{unit: "WriteCapacityUnit-Hrs", beginRange: "0", endRange: "Inf", usd: "0.00065"}},
	})
	bc := newTestBulkClient("AmazonDynamoDB", "us-east-1", f)

	monthly, err := dynamoWCUPriceMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("dynamoWCUPriceMonthly: %v", err)
	}
	want := 0.00065 * cost.HoursPerMonth
	if monthly != want {
		t.Errorf("monthly = %v, want %v", monthly, want)
	}
}

func TestDynamoRWCUPriceMonthlyUsesReplicatedWriteUnitsGroup(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "RWCU", productFamily: "DDB-Operation-ReplicatedWrite",
			attributes: map[string]string{"regionCode": "us-east-1", "group": "DDB-ReplicatedWriteUnits", "usagetype": "ReplWriteCapacityUnit-Hrs"},
			onDemand: []fixtureDimension{
				{unit: "ReplWriteCapacityUnit-Hrs", beginRange: "0", endRange: "25", usd: "0"},
				{unit: "ReplWriteCapacityUnit-Hrs", beginRange: "25", endRange: "Inf", usd: "0.00065"},
			},
		},
		bulkFixtureProduct{
			sku: "WCU_DECOY", productFamily: "Provisioned IOPS",
			attributes: map[string]string{"regionCode": "us-east-1", "group": "DDB-WriteUnits", "usagetype": "WriteCapacityUnit-Hrs"},
			onDemand:   []fixtureDimension{{unit: "WriteCapacityUnit-Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonDynamoDB", "us-east-1", f)

	monthly, err := dynamoRWCUPriceMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("dynamoRWCUPriceMonthly: %v", err)
	}
	want := 0.00065 * cost.HoursPerMonth
	if monthly != want {
		t.Errorf("monthly = %v, want %v (post-free-tier rate, must not pick the DDB-WriteUnits decoy)", monthly, want)
	}
}

func TestVerifiedAccessHTTPEndpointHourlyPicksEntryTier(t *testing.T) {
	// AWS bills a volume-discounted rate past 148,800 Application-hours/
	// month (BeginRange 148800) -- verifiedAccessHTTPEndpointHourly must
	// pick the entry tier (BeginRange 0) every real deployment sees, not
	// the cheaper high-volume one.
	f := newBulkFileFixture(bulkFixtureProduct{
		sku: "VA_APP", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-VerifiedAccess-App-Hours"},
		onDemand: []fixtureDimension{
			{unit: "hours", beginRange: "0", endRange: "148800", usd: "0.27"},
			{unit: "hours", beginRange: "148800", endRange: "Inf", usd: "0.20"},
		},
	})
	bc := newTestBulkClient("AmazonVPC", "us-east-1", f)

	price, err := verifiedAccessHTTPEndpointHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("verifiedAccessHTTPEndpointHourly: %v", err)
	}
	if price != 0.27 {
		t.Errorf("price = %v, want 0.27 (entry tier, not the high-volume-discount tier)", price)
	}
}

func TestVerifiedAccessNonHTTPEndpointHourlyExtractsPrice(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{
		attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-VerifiedAccess-non-HTTP-App-Hours"},
		onDemand:   []fixtureDimension{{unit: "hours", beginRange: "0", endRange: "Inf", usd: "0.20"}},
	})
	bc := newTestBulkClient("AmazonVPC", "us-east-1", f)

	price, err := verifiedAccessNonHTTPEndpointHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("verifiedAccessNonHTTPEndpointHourly: %v", err)
	}
	if price != 0.20 {
		t.Errorf("price = %v, want 0.20", price)
	}
}

func TestVpcLatticeServiceHourlyExtractsPrice(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{
		attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-VPCLattice-Service-Hourly"},
		onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.025"}},
	})
	bc := newTestBulkClient("AmazonVPC", "us-east-1", f)

	price, err := vpcLatticeServiceHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("vpcLatticeServiceHourly: %v", err)
	}
	if price != 0.025 {
		t.Errorf("price = %v, want 0.025", price)
	}
}

func TestDataSyncPerGBPriceExcludesEnhancedMode(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "BASIC", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Transferred-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.0125"}},
		},
		bulkFixtureProduct{
			sku: "ENHANCED_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Transferred-Bytes-Enhanced", "taskMode": "Enhanced"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.015"}},
		},
	)
	bc := newTestBulkClient("AWSDataSync", "us-east-1", f)

	price, err := dataSyncPerGBPrice(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("dataSyncPerGBPrice: %v", err)
	}
	if price != 0.0125 {
		t.Errorf("price = %v, want 0.0125 (Basic mode, must not pick the Enhanced-mode decoy)", price)
	}
}

func TestKinesisVideoIngestPerGBExcludesWarmTier(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STANDARD_IN", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-BytesIn", "operation": "PutMedia"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "0.0085"}},
		},
		bulkFixtureProduct{
			sku: "WARM_OUT_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-BytesOutWarm", "operation": "GetMedia"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonKinesisVideo", "us-east-1", f)

	price, err := kinesisVideoIngestPerGB(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("kinesisVideoIngestPerGB: %v", err)
	}
	if price != 0.0085 {
		t.Errorf("price = %v, want 0.0085", price)
	}
}

func TestKinesisVideoStoragePerGBMonthExcludesWarmTier(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STANDARD_STORAGE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-BytesHr", "operation": "PutMedia"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.023"}},
		},
		bulkFixtureProduct{
			sku: "WARM_STORAGE_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-BytesHrWarm", "operation": "PutMedia"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.0125"}},
		},
	)
	bc := newTestBulkClient("AmazonKinesisVideo", "us-east-1", f)

	price, err := kinesisVideoStoragePerGBMonth(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("kinesisVideoStoragePerGBMonth: %v", err)
	}
	if price != 0.023 {
		t.Errorf("price = %v, want 0.023 (standard tier, must not pick the cheaper Warm-tier decoy)", price)
	}
}

func TestAuroraDSQLPerDPUExcludesGlobalDuplicate(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "REGIONAL_DPU", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-DSQL-DistributedProcessingUnits"},
			onDemand: []fixtureDimension{{unit: "DPU", beginRange: "0", endRange: "Inf", usd: "0.000008"}},
		},
		bulkFixtureProduct{
			sku: "GLOBAL_DPU_DECOY", attributes: map[string]string{"regionCode": "", "usagetype": "Global-DSQL-DistributedProcessingUnits"},
			onDemand: []fixtureDimension{{unit: "DPU", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AuroraDSQL", "us-east-1", f)

	price, err := auroraDSQLPerDPU(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("auroraDSQLPerDPU: %v", err)
	}
	if price != 0.000008 {
		t.Errorf("price = %v, want 0.000008 (region-scoped, must not pick the empty-regionCode Global decoy)", price)
	}
}

func TestAuroraDSQLStoragePerGBMonthExcludesGlobalDuplicate(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "REGIONAL_STORAGE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-DSQL-Storage-ByteHrs"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.33"}},
		},
		bulkFixtureProduct{
			sku: "GLOBAL_STORAGE_DECOY", attributes: map[string]string{"regionCode": "", "usagetype": "Global-DSQL-Storage-ByteHrs"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AuroraDSQL", "us-east-1", f)

	price, err := auroraDSQLStoragePerGBMonth(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("auroraDSQLStoragePerGBMonth: %v", err)
	}
	if price != 0.33 {
		t.Errorf("price = %v, want 0.33", price)
	}
}

func TestAthenaCapacityReservationPerDPUHourlyExcludesOnDemandDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "RESERVED", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-ReservedCapacityInDPUHours"},
			onDemand: []fixtureDimension{{unit: "DPU-Hour", beginRange: "0", endRange: "Inf", usd: "0.30"}},
		},
		bulkFixtureProduct{
			sku: "ONDEMAND_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-CodeExecutionInDPUHours"},
			onDemand: []fixtureDimension{{unit: "DPU-Hour", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonAthena", "us-east-1", f)

	price, err := athenaCapacityReservationPerDPUHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("athenaCapacityReservationPerDPUHourly: %v", err)
	}
	if price != 0.30 {
		t.Errorf("price = %v, want 0.30 (must not pick the per-query on-demand decoy)", price)
	}
}

func TestFinSpaceKxNodeHourlyPricesExcludesStorageDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "NODE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-KdbNode:kx.s.2xlarge"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "1.26"}},
		},
		bulkFixtureProduct{
			sku: "STORAGE_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-KdbNode:savedownstorage"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.33"}},
		},
	)
	bc := newTestBulkClient("AmazonFinSpace", "us-east-1", f)

	prices, err := finSpaceKxNodeHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("finSpaceKxNodeHourlyPrices: %v", err)
	}
	if prices["kx.s.2xlarge"] != 1.26 {
		t.Errorf("kx.s.2xlarge price = %v, want 1.26", prices["kx.s.2xlarge"])
	}
	if _, ok := prices["savedownstorage"]; ok {
		t.Error("savedownstorage decoy must be excluded, it's a storage rate not a node type")
	}
}

func TestLightsailContainerServicePowerHourlyPricesExcludesFreeTierDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "MICRO", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-ContainerSvcUsage:Micro-0.25CPU-1GB"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.01344086"}},
		},
		bulkFixtureProduct{
			sku: "MICRO_FREE_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-ContainerSvcUsage:Micro-0.25CPU-1GB-Free"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0"}},
		},
	)
	bc := newTestBulkClient("AmazonLightsail", "us-east-1", f)

	prices, err := lightsailContainerServicePowerHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("lightsailContainerServicePowerHourlyPrices: %v", err)
	}
	if prices["micro"] != 0.01344086 {
		t.Errorf("micro price = %v, want 0.01344086 (must not be overwritten by the $0 -Free decoy)", prices["micro"])
	}
}

// TestLightsailBundleMonthlyPricesConvertsHourlyToMonthly is a regression
// test for a real bug: this fetcher used to store the raw Price List "Hrs"
// rate directly, which pkg/cost then divided by HoursPerMonth *again*
// (treating an hourly figure as if it were already monthly), silently
// underpricing every Lightsail instance by ~730x — a nano instance showed
// $0.01/mo instead of the real ~$4.90/mo. Caught via an end-to-end CLI run,
// not a unit test (there wasn't one for this fetcher before).
func TestLightsailBundleMonthlyPricesConvertsHourlyToMonthly(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "NANO", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "Bundle:0.5GB", "operatingSystem": "Linux",
				"usagetype": "USE1-BundleUsage:0.5GB",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.00672"}},
		},
	)
	bc := newTestBulkClient("AmazonLightsail", "us-east-1", f)

	prices, err := lightsailBundleMonthlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("lightsailBundleMonthlyPrices: %v", err)
	}
	const want = 4.9056 // 0.00672 * 730
	if diff := prices["nano"] - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("nano price = %v, want %v (raw Hrs rate x HoursPerMonth, not the raw rate itself)", prices["nano"], want)
	}
}

func TestLightsailDatabaseBundleMonthlyPricesExcludesUnconfirmedTierAndWrongOperation(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "MICRO", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "RelationalDatabase",
				"usagetype": "USE1-DatabaseUsage:1GB",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.02016"}},
		},
		bulkFixtureProduct{
			sku: "LARGE_HA", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "RelationalDatabase",
				"usagetype": "USE1-DatabaseUsage:8GB_ha",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.30914"}},
		},
		bulkFixtureProduct{
			sku: "UNCONFIRMED_32GB", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "RelationalDatabase",
				"usagetype": "USE1-DatabaseUsage:32GB",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.6586"}},
		},
		bulkFixtureProduct{
			sku: "INSTANCE_BUNDLE_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "Bundle:1GB", "operatingSystem": "Linux",
				"usagetype": "USE1-BundleUsage:1GB",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonLightsail", "us-east-1", f)

	prices, err := lightsailDatabaseBundleMonthlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("lightsailDatabaseBundleMonthlyPrices: %v", err)
	}
	if want := 14.7168; prices["micro"]-want > 1e-9 || prices["micro"]-want < -1e-9 { // 0.02016 * 730
		t.Errorf("micro price = %v, want %v", prices["micro"], want)
	}
	if want := 225.6722; prices["large_ha"]-want > 1e-9 || prices["large_ha"]-want < -1e-9 { // 0.30914 * 730
		t.Errorf("large_ha price = %v, want %v", prices["large_ha"], want)
	}
	if _, ok := prices["2xlarge"]; ok {
		t.Error("32GB tier must be excluded — no confirmed real bundle_id string for it, see lightsailDatabaseGBToTier's doc comment")
	}
	if len(prices) != 2 {
		t.Errorf("len(prices) = %d, want 2 (micro, large_ha only — instance bundle decoy must not leak in)", len(prices))
	}
}

func TestWorkspacesMonthlyPricesAlwaysOnExcludesWSCAndBYOLDecoys(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "VALUE_AW", attributes: map[string]string{
				"regionCode": "us-east-1", "resourceType": "Hardware", "operatingSystem": "Windows",
				"license": "Included", "group": "User", "runningMode": "AlwaysOn", "bundle": "Value",
				"usagetype": "USE1-AW-HW-5",
			},
			onDemand: []fixtureDimension{{unit: "Month", beginRange: "0", endRange: "Inf", usd: "25"}},
		},
		bulkFixtureProduct{
			sku: "VALUE_WSC_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "resourceType": "Hardware", "operatingSystem": "Any",
				"license": "Bring Your Own License", "group": "User", "runningMode": "AlwaysOn", "bundle": "Value",
				"usagetype": "USE1-WH-HW-5",
			},
			onDemand: []fixtureDimension{{unit: "Month", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
		bulkFixtureProduct{
			sku: "VALUE_BYOL_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "resourceType": "Hardware", "operatingSystem": "Windows",
				"license": "Bring Your Own License", "group": "User", "runningMode": "AlwaysOn", "bundle": "Value",
				"usagetype": "USE1-AW-HWB1",
			},
			onDemand: []fixtureDimension{{unit: "Month", beginRange: "0", endRange: "Inf", usd: "998"}},
		},
		bulkFixtureProduct{
			sku: "VALUE_PLUS_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "resourceType": "Hardware", "operatingSystem": "Windows",
				"license": "Included", "group": "User", "runningMode": "AlwaysOn", "bundle": "Value Plus",
				"usagetype": "USE1-AW-HW-5-Plus",
			},
			onDemand: []fixtureDimension{{unit: "Month", beginRange: "0", endRange: "Inf", usd: "997"}},
		},
	)
	bc := newTestBulkClient("AmazonWorkSpaces", "us-east-1", f)

	prices, err := workspacesMonthlyPrices(context.Background(), bc, "us-east-1", "AlwaysOn")
	if err != nil {
		t.Fatalf("workspacesMonthlyPrices: %v", err)
	}
	if prices["value"] != 25 {
		t.Errorf("value price = %v, want 25", prices["value"])
	}
	if len(prices) != 1 {
		t.Errorf("len(prices) = %d, want 1 (WSC/BYOL/Plus decoys must all be excluded)", len(prices))
	}
}

func TestWorkspacesMonthlyPricesAutoStopExcludesStandbyDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "VALUE_AUTOSTOP_USER", attributes: map[string]string{
				"regionCode": "us-east-1", "resourceType": "Hardware", "operatingSystem": "Windows",
				"license": "Included", "group": "User", "runningMode": "AutoStop", "bundle": "Value",
				"usagetype": "USE1-AW-HW-5-AutoStop-User",
			},
			onDemand: []fixtureDimension{{unit: "Month", beginRange: "0", endRange: "Inf", usd: "7.25"}},
		},
		bulkFixtureProduct{
			sku: "VALUE_AUTOSTOP_USER_STANDBY_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "resourceType": "Hardware", "operatingSystem": "Windows",
				"license": "Included", "group": "User", "runningMode": "AutoStop", "bundle": "Value",
				"usagetype": "USE1-AW-HW-5-AutoStop-User-Standby",
			},
			onDemand: []fixtureDimension{{unit: "Month", beginRange: "0", endRange: "Inf", usd: "3.25"}},
		},
		bulkFixtureProduct{
			sku: "VALUE_AUTOSTOP_USAGE_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "resourceType": "Hardware", "operatingSystem": "Windows",
				"license": "Included", "group": "Usage", "runningMode": "AutoStop", "bundle": "Value",
				"usagetype": "USE1-AW-HW-5-AutoStop-Usage",
			},
			onDemand: []fixtureDimension{{unit: "Hour", beginRange: "0", endRange: "Inf", usd: "0.22"}},
		},
	)
	bc := newTestBulkClient("AmazonWorkSpaces", "us-east-1", f)

	prices, err := workspacesMonthlyPrices(context.Background(), bc, "us-east-1", "AutoStop")
	if err != nil {
		t.Fatalf("workspacesMonthlyPrices: %v", err)
	}
	if prices["value"] != 7.25 {
		t.Errorf("value price = %v, want 7.25 (the non-Standby User base fee, not the Standby decoy or the hourly Usage component)", prices["value"])
	}
	if len(prices) != 1 {
		t.Errorf("len(prices) = %d, want 1 (Standby and Usage-group decoys must both be excluded)", len(prices))
	}
}

func TestAppStreamImageBuilderInstanceHourlyPricesExcludesFleetDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "IMAGEBUILDER", attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-stream.standard.large-ib",
				"instanceType": "stream.standard.large", "instanceFunction": "ImageBuilder",
				"operatingSystem": "Windows", "multiSession": "false",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.10"}},
		},
		bulkFixtureProduct{
			sku: "FLEET_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-stream.standard.large-fl",
				"instanceType": "stream.standard.large", "instanceFunction": "Fleet",
				"operatingSystem": "Windows", "multiSession": "false",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonAppStream", "us-east-1", f)

	prices, err := appStreamImageBuilderInstanceHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("appStreamImageBuilderInstanceHourlyPrices: %v", err)
	}
	if prices["stream.standard.large"] != 0.10 {
		t.Errorf("price = %v, want 0.10 (must not pick the Fleet instance-function decoy)", prices["stream.standard.large"])
	}
}

func TestAPIGatewayStageCacheHourlyPricesKeyedByCacheMemorySizeGb(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "CACHE16", attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-ApiGatewayCacheUsage:1.55GB", "cacheMemorySizeGb": "1.6",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.038"}},
		},
	)
	bc := newTestBulkClient("AmazonApiGateway", "us-east-1", f)

	prices, err := apiGatewayStageCacheHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("apiGatewayStageCacheHourlyPrices: %v", err)
	}
	if prices["1.6"] != 0.038 {
		t.Errorf(`prices["1.6"] = %v, want 0.038 (keyed by the real cacheMemorySizeGb attribute, not the usagetype's own rounded "1.55GB" label)`, prices["1.6"])
	}
}

func TestKinesisStreamOnDemandHourlyExcludesProvisionedDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "ONDEMAND_STREAM", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-OnDemand-StreamHour"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.04"}},
		},
		bulkFixtureProduct{
			sku: "PROVISIONED_SHARD_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Storage-ShardHour"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonKinesis", "us-east-1", f)

	price, err := kinesisStreamOnDemandHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("kinesisStreamOnDemandHourly: %v", err)
	}
	if price != 0.04 {
		t.Errorf("price = %v, want 0.04 (must not pick the PROVISIONED per-shard decoy)", price)
	}
}

func TestWorkMailUserMonthlyExcludesFreeTierDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "NORMAL_TIER", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-WorkMail-NormalTier-UserHrs"},
			onDemand: []fixtureDimension{{unit: "User-Mo", beginRange: "0", endRange: "Inf", usd: "4"}},
		},
		bulkFixtureProduct{
			sku: "FREE_TIER_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-WorkMail-FreeTier-UserHrs"},
			onDemand: []fixtureDimension{{unit: "User-Mo", beginRange: "0", endRange: "Inf", usd: "0"}},
		},
	)
	bc := newTestBulkClient("AmazonWorkMail", "us-east-1", f)

	price, err := workMailUserMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("workMailUserMonthly: %v", err)
	}
	if price != 4 {
		t.Errorf("price = %v, want 4 (must not pick the promotional FreeTier decoy)", price)
	}
}

func TestShieldSubscriptionMonthlyPicksFirstSubscriptionTier(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "SHIELD_FEE", attributes: map[string]string{"regionCode": "", "usagetype": "Shield-Monthly-Fee"},
			onDemand: []fixtureDimension{
				{unit: "month", beginRange: "0", endRange: "1", usd: "3000"},
				{unit: "month", beginRange: "1", endRange: "Inf", usd: "0"},
			},
		},
	)
	bc := newTestBulkClient("AWSShield", "aws-other", f)

	price, err := shieldSubscriptionMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("shieldSubscriptionMonthly: %v", err)
	}
	if price != 3000 {
		t.Errorf("price = %v, want 3000 (first-subscription tier, not the $0 additional-subscription tier)", price)
	}
}

func TestPrometheusScraperHourlyExcludesCloudWatchDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "AMP_COLLECTOR", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-AMP:CollectorHours"},
			onDemand: []fixtureDimension{{unit: "Collector Hours", beginRange: "0", endRange: "Inf", usd: "0.04"}},
		},
		bulkFixtureProduct{
			sku: "CLOUDWATCH_COLLECTOR_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-CloudWatch:CollectorHours"},
			onDemand: []fixtureDimension{{unit: "Collector Hours", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonPrometheus", "us-east-1", f)

	price, err := prometheusScraperHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("prometheusScraperHourly: %v", err)
	}
	if price != 0.04 {
		t.Errorf("price = %v, want 0.04 (must not pick the CloudWatch:CollectorHours sibling SKU)", price)
	}
}

func TestCodebuildFleetGeneralHourlyPricesConvertsPerMinuteToHourly(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "LINUX_MEDIUM", attributes: map[string]string{
				"regionCode": "us-east-1", "computeFamily": "Reserved-EC2",
				"usagetype": "USE1-Build-Min:Linux:Reserved:x86-64.g1.medium",
			},
			onDemand: []fixtureDimension{{unit: "minutes", beginRange: "0", endRange: "Inf", usd: "0.0060"}},
		},
		bulkFixtureProduct{
			sku: "WINDOWS_MEDIUM", attributes: map[string]string{
				"regionCode": "us-east-1", "computeFamily": "Reserved-EC2",
				"usagetype": "USE1-Build-Min:Windows:Reserved:x86-64.g1.medium",
			},
			onDemand: []fixtureDimension{{unit: "minutes", beginRange: "0", endRange: "Inf", usd: "0.0108"}},
		},
		bulkFixtureProduct{
			sku: "CUSTOM_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "computeFamily": "Reserved-EC2-Custom",
				"usagetype": "USE1-Build-Min:Linux:Reserved:r7a.48xlarge", "instanceType": "r7a.48xlarge",
			},
			onDemand: []fixtureDimension{{unit: "minutes", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("CodeBuild", "us-east-1", f)

	prices, err := codebuildFleetGeneralHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("codebuildFleetGeneralHourlyPrices: %v", err)
	}
	if want := 0.36; prices["linux:x86-64.g1.medium"] != want { // 0.0060 * 60
		t.Errorf("linux medium price = %v, want %v", prices["linux:x86-64.g1.medium"], want)
	}
	if want := 0.648; prices["windows:x86-64.g1.medium"] != want { // 0.0108 * 60
		t.Errorf("windows medium price = %v, want %v", prices["windows:x86-64.g1.medium"], want)
	}
	if len(prices) != 2 {
		t.Errorf("len(prices) = %d, want 2 (Reserved-EC2-Custom decoy must be excluded by computeFamily)", len(prices))
	}
}

func TestCodebuildFleetCustomInstanceHourlyPricesUsesRealInstanceType(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "R7A", attributes: map[string]string{
				"regionCode": "us-east-1", "computeFamily": "Reserved-EC2-Custom",
				"operatingSystem": "Linux", "instanceType": "r7a.48xlarge",
				"usagetype": "USE1-Build-Min:Linux:Reserved:r7a.48xlarge",
			},
			onDemand: []fixtureDimension{{unit: "minutes", beginRange: "0", endRange: "Inf", usd: "0.50"}},
		},
		bulkFixtureProduct{
			sku: "GENERAL_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "computeFamily": "Reserved-EC2",
				"usagetype": "USE1-Build-Min:Linux:Reserved:x86-64.g1.medium",
			},
			onDemand: []fixtureDimension{{unit: "minutes", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("CodeBuild", "us-east-1", f)

	prices, err := codebuildFleetCustomInstanceHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("codebuildFleetCustomInstanceHourlyPrices: %v", err)
	}
	if want := 30.0; prices["linux:r7a.48xlarge"] != want { // 0.50 * 60
		t.Errorf("r7a.48xlarge price = %v, want %v", prices["linux:r7a.48xlarge"], want)
	}
	if len(prices) != 1 {
		t.Errorf("len(prices) = %d, want 1 (Reserved-EC2 general decoy must be excluded by computeFamily)", len(prices))
	}
}

func TestCodebuildFleetAttributeBasedHourlyPricesKeepsNVMESuffix(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "X86_GENERAL", attributes: map[string]string{
				"regionCode": "us-east-1", "computeFamily": "Reserved-EC2-Attributes",
				"usagetype": "USE1-Build-Min:Linux:Reserved:x86-64.2cpu.4gib",
			},
			onDemand: []fixtureDimension{{unit: "minutes", beginRange: "0", endRange: "Inf", usd: "0.0030"}},
		},
		bulkFixtureProduct{
			sku: "GPU_NVME", attributes: map[string]string{
				"regionCode": "us-east-1", "computeFamily": "Reserved-EC2-Attributes",
				"usagetype": "USE1-Build-Min:Linux:Reserved:gpu.4cpu.16gib.NVME",
			},
			onDemand: []fixtureDimension{{unit: "minutes", beginRange: "0", endRange: "Inf", usd: "0.0300"}},
		},
	)
	bc := newTestBulkClient("CodeBuild", "us-east-1", f)

	prices, err := codebuildFleetAttributeBasedHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("codebuildFleetAttributeBasedHourlyPrices: %v", err)
	}
	if want := 0.18; prices["linux:x86-64.2cpu.4gib"] != want { // 0.0030 * 60
		t.Errorf("x86-64.2cpu.4gib price = %v, want %v", prices["linux:x86-64.2cpu.4gib"], want)
	}
	if want := 1.80; prices["linux:gpu.4cpu.16gib.nvme"]-want > 1e-9 || prices["linux:gpu.4cpu.16gib.nvme"]-want < -1e-9 { // 0.0300 * 60
		t.Errorf("gpu.4cpu.16gib.nvme price = %v, want %v", prices["linux:gpu.4cpu.16gib.nvme"], want)
	}
}

func TestEksClusterHourlyExtractsPrice(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{
		productFamily: "Compute",
		attributes:    map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-AmazonEKS-Hours:perCluster"},
		onDemand:      []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.10"}},
	})
	bc := newTestBulkClient("AmazonEKS", "us-east-1", f)

	price, err := eksClusterHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("eksClusterHourly: %v", err)
	}
	if price != 0.10 {
		t.Errorf("price = %v, want 0.10", price)
	}
}

func TestSagemakerAppInstanceHourlyPricesMapsRealBucketsToAppTypes(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "KG", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "RunInstance",
				"usagetype": "USE1-Studio:KernelGateway-ml.t3.medium",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.05"}},
		},
		bulkFixtureProduct{
			sku: "RSERVER", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "RunInstance",
				"usagetype": "USE1-RStudio:RServer-ml.c5.9xlarge",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "1.836"}},
		},
		bulkFixtureProduct{
			sku: "RSESSIONGW", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "RunInstance",
				"usagetype": "USE1-RStudio:RSessionGateway-ml.m5.large",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.115"}},
		},
		bulkFixtureProduct{
			sku: "LABELING_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "CreateLabelingJob",
				"usagetype": "USE1-Ground-Truth-Labeling",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AmazonSageMaker", "us-east-1", f)

	prices, err := sagemakerAppInstanceHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("sagemakerAppInstanceHourlyPrices: %v", err)
	}
	if prices["kernelgateway:ml.t3.medium"] != 0.05 {
		t.Errorf("kernelgateway price = %v, want 0.05", prices["kernelgateway:ml.t3.medium"])
	}
	if prices["rstudioserverpro:ml.c5.9xlarge"] != 1.836 {
		t.Errorf("rstudioserverpro price = %v, want 1.836 (RServer bucket must map to app_type RStudioServerPro)", prices["rstudioserverpro:ml.c5.9xlarge"])
	}
	if prices["rsessiongateway:ml.m5.large"] != 0.115 {
		t.Errorf("rsessiongateway price = %v, want 0.115", prices["rsessiongateway:ml.m5.large"])
	}
	if len(prices) != 3 {
		t.Errorf("len(prices) = %d, want 3 (non-RunInstance decoy must be excluded)", len(prices))
	}
}

func TestSagemakerAppTensorBoardHourlyFixedShape(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "TB", attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-TensorBoard:TensorBoard-ml.r5.large",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.126"}},
		},
	)
	bc := newTestBulkClient("AmazonSageMaker", "us-east-1", f)

	price, err := sagemakerAppTensorBoardHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("sagemakerAppTensorBoardHourly: %v", err)
	}
	if price != 0.126 {
		t.Errorf("price = %v, want 0.126", price)
	}
}

func TestSagemakerAppCanvasSessionHourlyExtractsPrice(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "CANVAS", attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "USE1-Canvas:Session-Hrs",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "1.9"}},
		},
	)
	bc := newTestBulkClient("AmazonSageMaker", "us-east-1", f)

	price, err := sagemakerAppCanvasSessionHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("sagemakerAppCanvasSessionHourly: %v", err)
	}
	if price != 1.9 {
		t.Errorf("price = %v, want 1.9", price)
	}
}

func TestMediaConvertReservedSlotMonthlyExcludesOnDemandDecoy(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "RTS", attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "IAD-RTS-Y", "tier": "Reserved",
			},
			onDemand: []fixtureDimension{{unit: "Reserved Slots", beginRange: "0", endRange: "Inf", usd: "400"}},
		},
		bulkFixtureProduct{
			sku: "ONDEMAND_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "usagetype": "IAD-B-AVC-4K-S-120",
			},
			onDemand: []fixtureDimension{{unit: "Minutes", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AWSElementalMediaConvert", "us-east-1", f)

	price, err := mediaConvertReservedSlotMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("mediaConvertReservedSlotMonthly: %v", err)
	}
	if price != 400 {
		t.Errorf("price = %v, want 400 (must not pick the on-demand per-minute decoy)", price)
	}
}

func TestMediaLiveInputHourlyPricesExcludesReservedAndFHD(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STD_AVC_HD_L10", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "CHANNEL_INPUT", "reserveType": "On Demand",
				"pipeline": "Standard", "input": "AVC", "resolution": "HD", "bitRate": "<10mbps",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.234"}},
		},
		bulkFixtureProduct{
			sku: "RESERVED_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "CHANNEL_INPUT", "reserveType": "1 Year",
				"pipeline": "Standard", "input": "AVC", "resolution": "HD", "bitRate": "<10mbps",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
		bulkFixtureProduct{
			sku: "FHD_CDI_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "CHANNEL_INPUT", "reserveType": "On Demand",
				"pipeline": "Standard", "input": "CDI", "resolution": "FHD", "bitRate": "NA",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AWSElementalMediaLive", "us-east-1", f)

	prices, err := mediaLiveInputHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("mediaLiveInputHourlyPrices: %v", err)
	}
	if prices["standard:avc:hd:<10mbps"] != 0.234 {
		t.Errorf("price = %v, want 0.234", prices["standard:avc:hd:<10mbps"])
	}
	if len(prices) != 1 {
		t.Errorf("len(prices) = %d, want 1 (Reserved and FHD/CDI decoys must be excluded)", len(prices))
	}
}

func TestMediaLiveOutputHourlyPricesExcludesUnreachableCodecsAndFHD(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "AVC_SD_STD", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "CHANNEL_OUTPUT", "reserveType": "On Demand",
				"pipeline": "Single", "output": "AVC", "resolution": "SD", "videoQuality": "Standard",
				"frameRate": "<=30fps", "bitRate": "10-20mbps",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.0649"}},
		},
		bulkFixtureProduct{
			sku: "HEVC_HD_STD", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "CHANNEL_OUTPUT", "reserveType": "On Demand",
				"pipeline": "Single", "output": "HEVC", "resolution": "HD", "videoQuality": "Standard",
				"frameRate": "30-60fps", "bitRate": "NA",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "2.1168"}},
		},
		bulkFixtureProduct{
			sku: "MPEG2_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "CHANNEL_OUTPUT", "reserveType": "On Demand",
				"pipeline": "Standard", "output": "MPEG-2", "resolution": "SD", "videoQuality": "NA",
				"frameRate": "NA", "bitRate": "NA",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
		bulkFixtureProduct{
			sku: "FHD_MUX_DECOY", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "CHANNEL_OUTPUT", "reserveType": "On Demand",
				"pipeline": "Standard", "output": "HEVC", "resolution": "FHD", "videoQuality": "NA",
				"frameRate": "NA", "bitRate": "NA",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "999"}},
		},
	)
	bc := newTestBulkClient("AWSElementalMediaLive", "us-east-1", f)

	prices, err := mediaLiveOutputHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("mediaLiveOutputHourlyPrices: %v", err)
	}
	if prices["single:avc:sd:standard:<=30fps:10-20mbps"] != 0.0649 {
		t.Errorf("avc price = %v, want 0.0649", prices["single:avc:sd:standard:<=30fps:10-20mbps"])
	}
	if prices["single:hevc:hd:standard:30-60fps:na"] != 2.1168 {
		t.Errorf("hevc price = %v, want 2.1168", prices["single:hevc:hd:standard:30-60fps:na"])
	}
	if len(prices) != 2 {
		t.Errorf("len(prices) = %d, want 2 (MPEG-2 and FHD decoys must be excluded, unreachable via Terraform's real schema)", len(prices))
	}
}
