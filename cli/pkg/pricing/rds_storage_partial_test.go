package pricing

import (
	"context"
	"testing"
)

// A region that doesn't sell one storage type keeps the others. The rows
// are AmazonRDS ap-east-2's (2026-12-23): gp2/gp3/io1/io2, no magnetic
// "RDS:StorageUsage" pair. Before, the missing magnetic row dropped every
// type and RDS storage fell back to the EBS rate.
func TestRDSStoragePerGBMonthPricesRegionWithoutMagnetic(t *testing.T) {
	row := func(sku, usagetype, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{
			sku:        sku,
			attributes: map[string]string{"regionCode": "ap-east-2", "usagetype": usagetype, "databaseEngine": "Any"},
			onDemand:   []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: usd}},
		}
	}
	f := newBulkFileFixture(
		row("GP2_SAZ", "APE2-RDS:GP2-Storage", "0.124"),
		row("GP2_MAZ", "APE2-RDS:Multi-AZ-GP2-Storage", "0.248"),
		row("GP3_SAZ", "APE2-RDS:GP3-Storage", "0.124"),
		row("GP3_MAZ", "APE2-RDS:Multi-AZ-GP3-Storage", "0.248"),
		row("IO1_SAZ", "APE2-RDS:PIOPS-Storage", "0.135"),
		row("IO1_MAZ", "APE2-RDS:Multi-AZ-PIOPS-Storage", "0.27"),
		row("IO2_SAZ", "APE2-RDS:PIOPS-Storage-IO2", "0.135"),
		row("IO2_MAZ", "APE2-RDS:Multi-AZ-PIOPS-Storage-IO2", "0.27"),
	)
	bc := newTestBulkClient("AmazonRDS", "ap-east-2", f)

	singleAZ, multiAZ, err := rdsStoragePerGBMonthPrices(context.Background(), bc, "ap-east-2")
	if err != nil {
		t.Fatalf("rdsStoragePerGBMonthPrices: %v (a missing magnetic row must not drop the rest)", err)
	}
	wantSingle := map[string]float64{"gp2": 0.124, "gp3": 0.124, "io1": 0.135, "io2": 0.135}
	wantMulti := map[string]float64{"gp2": 0.248, "gp3": 0.248, "io1": 0.27, "io2": 0.27}
	if len(singleAZ) != len(wantSingle) || len(multiAZ) != len(wantMulti) {
		t.Fatalf("singleAZ = %v, multiAZ = %v; want exactly %v and %v (no magnetic)", singleAZ, multiAZ, wantSingle, wantMulti)
	}
	for k, want := range wantSingle {
		if singleAZ[k] != want {
			t.Errorf("singleAZ[%q] = %v, want %v", k, singleAZ[k], want)
		}
	}
	for k, want := range wantMulti {
		if multiAZ[k] != want {
			t.Errorf("multiAZ[%q] = %v, want %v", k, multiAZ[k], want)
		}
	}
}

func TestRDSStoragePerGBMonthPricesNoRowsIsAnError(t *testing.T) {
	bc := newTestBulkClient("AmazonRDS", "ap-east-2", newBulkFileFixture())
	if _, _, err := rdsStoragePerGBMonthPrices(context.Background(), bc, "ap-east-2"); err == nil {
		t.Fatal("a region with no RDS storage rows at all must be an error, not an empty map")
	}
}
