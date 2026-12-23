package pricing

import (
	"context"
	"testing"
)

func lustreRow(region, sku, deployment, storageType, throughput, usagetype, usd string) bulkFixtureProduct {
	return bulkFixtureProduct{
		sku: sku,
		attributes: map[string]string{
			"regionCode": region, "fileSystemType": "Lustre", "deploymentOption": deployment,
			"storageType": storageType, "throughputCapacity": throughput, "usagetype": usagetype,
		},
		onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: usd}},
	}
}

// il-central-1's real AmazonFSx Lustre storage rows (checked 2026-12-23):
// Scratch (ILC1-Storage, Single-AZ) 0.163, PERSISTENT_2 SSD tiers, HDD
// tiers, and no PERSISTENT_1 SSD.50 row.
func TestFSxLustreScratchPerGBMonthly(t *testing.T) {
	f := newBulkFileFixture(
		lustreRow("il-central-1", "SCRATCH", "Single-AZ", "SSD", "N/A", "ILC1-Storage", "0.1630000000"),
		lustreRow("il-central-1", "P125", "Persistent", "SSD", "125", "ILC1-Storage.SSD.125", "0.1850000000"),
		lustreRow("il-central-1", "P1000", "Persistent", "SSD", "1000", "ILC1-Storage.SSD.1000", "0.7270000000"),
		lustreRow("il-central-1", "HDD12", "Persistent", "HDD", "12", "ILC1-Storage.HDD.12", "0.0270000000"),
	)
	bc := newTestBulkClient("AmazonFSx", "il-central-1", f)

	got, err := fsxLustreScratchPerGBMonthly(context.Background(), bc, "il-central-1")
	if err != nil {
		t.Fatalf("fsxLustreScratchPerGBMonthly: %v", err)
	}
	if got != 0.163 {
		t.Errorf("scratch = %v, want 0.163", got)
	}
	if _, err := fsxLustrePerGBMonthly(context.Background(), bc, "il-central-1"); err == nil {
		t.Error("il-central-1 has no PERSISTENT_1 SSD.50 row: the flat Persistent fetcher must error")
	}
}

// ap-east-2's real file has only PERSISTENT_2 SSD tiers: no Scratch.
func TestFSxLustreScratchPerGBMonthlyNotSold(t *testing.T) {
	f := newBulkFileFixture(
		lustreRow("ap-east-2", "P125", "Persistent", "SSD", "125", "APE2-Storage.SSD.125", "0.1690000000"),
		lustreRow("ap-east-2", "P250", "Persistent", "SSD", "250", "APE2-Storage.SSD.250", "0.2540000000"),
	)
	if _, err := fsxLustreScratchPerGBMonthly(context.Background(), newTestBulkClient("AmazonFSx", "ap-east-2", f), "ap-east-2"); err == nil {
		t.Error("no Scratch row must be an error")
	}
}
