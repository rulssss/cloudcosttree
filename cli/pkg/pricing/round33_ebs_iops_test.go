package pricing

import (
	"context"
	"testing"
)

// Round 33: gp3 and io2 provisioned-IOPS each have their own SKUs distinct
// from io1's flat "EBS:VolumeP-IOPS.piops" rate — gp3 is ~13x cheaper, io2
// bills in three graduated brackets. Confirmed against the real AmazonEC2
// us-east-1 bulk offer file (usagetypes EBS:VolumeP-IOPS.gp3,
// EBS:VolumeP-IOPS.io2 / .io2.tier2 / .io2.tier3).

func TestEBSGP3IOPSPricePerUnitMonthly(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			productFamily: "System Operation",
			attributes:    map[string]string{"regionCode": "us-east-1", "volumeApiName": "gp3", "usagetype": "EBS:VolumeP-IOPS.gp3"},
			onDemand:      []fixtureDimension{{unit: "IOPS-Mo", beginRange: "0", endRange: "Inf", usd: "0.005"}},
		},
		// A decoy io1 row at the flat rate must not be picked.
		bulkFixtureProduct{
			productFamily: "System Operation",
			attributes:    map[string]string{"regionCode": "us-east-1", "volumeApiName": "io1", "usagetype": "EBS:VolumeP-IOPS.piops"},
			onDemand:      []fixtureDimension{{unit: "IOPS-Mo", beginRange: "0", endRange: "Inf", usd: "0.065"}},
		},
	)
	bc := newTestBulkClient("AmazonEC2", "us-east-1", f)

	price, err := ebsGP3IOPSPricePerUnitMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("ebsGP3IOPSPricePerUnitMonthly: %v", err)
	}
	if price != 0.005 {
		t.Errorf("price = %v, want 0.005", price)
	}
}

func TestEBSIO2IOPSTieredPricePerUnitMonthly(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			productFamily: "System Operation",
			attributes:    map[string]string{"regionCode": "us-east-1", "volumeApiName": "io2", "usagetype": "EBS:VolumeP-IOPS.io2"},
			onDemand:      []fixtureDimension{{unit: "IOPS-Mo", beginRange: "0", endRange: "Inf", usd: "0.065"}},
		},
		bulkFixtureProduct{
			productFamily: "System Operation",
			attributes:    map[string]string{"regionCode": "us-east-1", "volumeApiName": "io2", "usagetype": "EBS:VolumeP-IOPS.io2.tier2"},
			onDemand:      []fixtureDimension{{unit: "IOPS-Mo", beginRange: "0", endRange: "Inf", usd: "0.0455"}},
		},
		bulkFixtureProduct{
			productFamily: "System Operation",
			attributes:    map[string]string{"regionCode": "us-east-1", "volumeApiName": "io2", "usagetype": "EBS:VolumeP-IOPS.io2.tier3"},
			onDemand:      []fixtureDimension{{unit: "IOPS-Mo", beginRange: "0", endRange: "Inf", usd: "0.03185"}},
		},
	)
	bc := newTestBulkClient("AmazonEC2", "us-east-1", f)

	tiers, err := ebsIO2IOPSTieredPricePerUnitMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("ebsIO2IOPSTieredPricePerUnitMonthly: %v", err)
	}
	for tier, want := range map[string]float64{"tier1": 0.065, "tier2": 0.0455, "tier3": 0.03185} {
		if tiers[tier] != want {
			t.Errorf("tiers[%q] = %v, want %v", tier, tiers[tier], want)
		}
	}
	// tier1's suffix must not greedily match the .tier2 / .tier3 rows.
	if tiers["tier1"] != 0.065 {
		t.Errorf("tier1 = %v, want 0.065 (must not match .tier2/.tier3 usagetypes)", tiers["tier1"])
	}
}

func TestEBSIO2IOPSTieredErrorsWhenATierIsMissing(t *testing.T) {
	f := newBulkFileFixture(bulkFixtureProduct{
		productFamily: "System Operation",
		attributes:    map[string]string{"regionCode": "us-east-1", "volumeApiName": "io2", "usagetype": "EBS:VolumeP-IOPS.io2"},
		onDemand:      []fixtureDimension{{unit: "IOPS-Mo", beginRange: "0", endRange: "Inf", usd: "0.065"}},
	})
	bc := newTestBulkClient("AmazonEC2", "us-east-1", f)

	if _, err := ebsIO2IOPSTieredPricePerUnitMonthly(context.Background(), bc, "us-east-1"); err == nil {
		t.Fatal("ebsIO2IOPSTieredPricePerUnitMonthly() = nil error, want an error when tier2/tier3 are absent")
	}
}
