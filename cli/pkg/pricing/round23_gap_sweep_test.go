package pricing

import (
	"context"
	"testing"
)

// TestRDSStoragePerGBMonthPricesSingleAndMultiAZ covers a round-23 finding:
// RDS storage (SizeGB/VolumeType) was reusing plain EC2 EBS's per-GB rate
// instead of RDS's own real, separate storage SKU. Confirms the fetcher
// picks the right Single-AZ/Multi-AZ pair per storage_type and that a
// same-suffix Multi-AZ (SQL Server Mirror) decoy doesn't collide with the
// plain Multi-AZ rate.
func TestRDSStoragePerGBMonthPricesSingleAndMultiAZ(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "GP3_SAZ", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:GP3-Storage", "databaseEngine": "Any"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.115"}},
		},
		bulkFixtureProduct{
			sku: "GP3_MAZ", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:Multi-AZ-GP3-Storage", "databaseEngine": "Any"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.23"}},
		},
		bulkFixtureProduct{
			sku: "STD_SAZ", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:StorageUsage", "databaseEngine": "Any"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.10"}},
		},
		bulkFixtureProduct{
			sku: "STD_MAZ", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:Multi-AZ-StorageUsage", "databaseEngine": "Any"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.20"}},
		},
		bulkFixtureProduct{
			sku: "PIOPS_SAZ", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:PIOPS-Storage", "databaseEngine": "Any"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.125"}},
		},
		bulkFixtureProduct{
			sku: "PIOPS_MAZ", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:Multi-AZ-PIOPS-Storage", "databaseEngine": "Any"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.25"}},
		},
		bulkFixtureProduct{
			sku: "IO2_SAZ", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:PIOPS-Storage-IO2", "databaseEngine": "Any"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.125"}},
		},
		bulkFixtureProduct{
			sku: "IO2_MAZ", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:Multi-AZ-PIOPS-Storage-IO2", "databaseEngine": "Any"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.25"}},
		},
		bulkFixtureProduct{
			sku: "GP2_SAZ", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:GP2-Storage", "databaseEngine": "Any"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.115"}},
		},
		bulkFixtureProduct{
			sku: "GP2_MAZ", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:Multi-AZ-GP2-Storage", "databaseEngine": "Any"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.23"}},
		},
		// Real, confirmed-existing decoy: SQL Server Mirror deployment's
		// own separate Multi-AZ variant shares the "GP3-Storage" substring
		// but under a genuinely different usagetype prefix ("Mirror-" not
		// plain) -- must not be picked as the plain Multi-AZ rate.
		bulkFixtureProduct{
			sku: "MIRROR_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:Mirror-GP3-Storage", "databaseEngine": "SQL Server"},
			onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.99"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	singleAZ, multiAZ, err := rdsStoragePerGBMonthPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("rdsStoragePerGBMonthPrices: %v", err)
	}
	wantSingleAZ := map[string]float64{"gp2": 0.115, "gp3": 0.115, "io1": 0.125, "io2": 0.125, "standard": 0.10}
	for storageType, want := range wantSingleAZ {
		if got := singleAZ[storageType]; got != want {
			t.Errorf("singleAZ[%q] = %v, want %v", storageType, got, want)
		}
	}
	wantMultiAZ := map[string]float64{"gp2": 0.23, "gp3": 0.23, "io1": 0.25, "io2": 0.25, "standard": 0.20}
	for storageType, want := range wantMultiAZ {
		if got := multiAZ[storageType]; got != want {
			t.Errorf("multiAZ[%q] = %v, want %v (must not pick the Mirror decoy's 0.99)", storageType, got, want)
		}
	}
}

// TestCloudTrailPerEventUsesDataEventsRecordedNotPaidEventsRecorded covers a
// round-23 finding: cloudTrailPerEvent fetched "PaidEventsRecorded" (a
// different, ~20x-pricier real dimension -- a 2nd+ trail's duplicated
// management events) when its own doc comment's stated intent, and the
// dominant real-world CloudTrail cost driver, is data events
// (S3 object-level/Lambda invocation logging), whose real SKU is
// "DataEventsRecorded".
func TestCloudTrailPerEventUsesDataEventsRecordedNotPaidEventsRecorded(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "DATA", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-DataEventsRecorded"},
			onDemand: []fixtureDimension{{unit: "Events", beginRange: "0", endRange: "Inf", usd: "0.000001"}},
		},
		// Real, confirmed-existing decoy: a genuinely different, ~20x
		// pricier dimension (2nd+ trail's duplicated management events) --
		// must not be picked.
		bulkFixtureProduct{
			sku: "PAID_DECOY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-PaidEventsRecorded"},
			onDemand: []fixtureDimension{{unit: "Events", beginRange: "0", endRange: "Inf", usd: "0.00002"}},
		},
	)
	bc := newTestBulkClient("AWSCloudTrail", "us-east-1", f)

	price, err := cloudTrailPerEvent(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudTrailPerEvent: %v", err)
	}
	if price != 0.000001 {
		t.Errorf("price = %v, want 0.000001 (DataEventsRecorded, not the 20x-pricier PaidEventsRecorded decoy)", price)
	}
}

// TestSQSFifoPerRequestUsesFIFORateNotStandard covers a round-23 finding:
// aws_sqs_queue's real declared fifo_queue was never read, so every FIFO
// queue priced at Standard's cheaper per-request rate. Confirms the new
// fetcher picks the real, separate FIFO queueType rate.
func TestSQSFifoPerRequestUsesFIFORateNotStandard(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STANDARD", attributes: map[string]string{"regionCode": "us-east-1", "queueType": "Standard", "usagetype": "Requests-RBP"},
			onDemand: []fixtureDimension{{unit: "Requests", beginRange: "0", endRange: "Inf", usd: "0.00000024"}},
		},
		bulkFixtureProduct{
			sku: "FIFO", attributes: map[string]string{"regionCode": "us-east-1", "queueType": "FIFO (first-in, first-out)", "usagetype": "Requests-FIFO-RBP"},
			onDemand: []fixtureDimension{{unit: "Requests", beginRange: "0", endRange: "Inf", usd: "0.00000035"}},
		},
	)
	bc := newTestBulkClient("AWSQueueService", "us-east-1", f)

	price, err := sqsFifoPerRequest(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("sqsFifoPerRequest: %v", err)
	}
	if price != 0.00000035 {
		t.Errorf("price = %v, want 0.00000035 (FIFO rate, not Standard's cheaper 0.00000024)", price)
	}
}
