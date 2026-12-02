package pricing

import (
	"context"
	"testing"
)

// Round 41: fsxProvisionedRates bins the AmazonFSx "Provisioned Throughput"
// and "Provisioned IOPS" product families by
// "<windows|openzfs|ontap>|<deploymentOption>", capturing the
// generation/HA rate spread the coarse single-vs-multi scalar fetchers
// collapse (and picking up the SSD-IOPS SKU, previously never fetched).
func TestFSxProvisionedRatesBinsByTypeAndDeploymentOption(t *testing.T) {
	prod := func(fam, fsType, dep, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{
			productFamily: fam,
			attributes: map[string]string{
				"regionCode": "us-east-1", "fileSystemType": fsType, "deploymentOption": dep,
			},
			onDemand: []fixtureDimension{{unit: "MBps-Mo", beginRange: "0", endRange: "Inf", usd: usd}},
		}
	}
	f := newBulkFileFixture(
		prod("Provisioned Throughput", "ONTAP", "Single-AZ_2N", "0.72"),
		prod("Provisioned Throughput", "ONTAP", "Single-AZ_2N-2", "1.60"),
		prod("Provisioned Throughput", "ONTAP", "Multi-AZ", "1.20"),
		prod("Provisioned Throughput", "OpenZFS", "Single-AZ_HA", "0.52"),
		prod("Provisioned IOPS", "ONTAP", "Single-AZ_2N", "0.017"),
		prod("Provisioned IOPS", "ONTAP", "Multi-AZ", "0.034"),
		prod("Provisioned IOPS", "Windows", "Single-AZ", "0.012"),
		// Lustre must be excluded.
		prod("Provisioned Throughput", "Lustre", "Persistent", "0.52"),
		prod("Provisioned IOPS", "Lustre", "Persistent", "0.055"),
	)
	bc := newTestBulkClient("AmazonFSx", "us-east-1", f)

	throughput, iops, err := fsxProvisionedRates(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("fsxProvisionedRates: %v", err)
	}
	for key, want := range map[string]float64{
		"ontap|single-az_2n":   0.72,
		"ontap|single-az_2n-2": 1.60,
		"ontap|multi-az":       1.20,
		"openzfs|single-az_ha": 0.52,
	} {
		if throughput[key] != want {
			t.Errorf("throughput[%q] = %v, want %v", key, throughput[key], want)
		}
	}
	for key, want := range map[string]float64{
		"ontap|single-az_2n": 0.017,
		"ontap|multi-az":     0.034,
		"windows|single-az":  0.012,
	} {
		if iops[key] != want {
			t.Errorf("iops[%q] = %v, want %v", key, iops[key], want)
		}
	}
	for _, m := range []map[string]float64{throughput, iops} {
		for k := range m {
			if len(k) >= 6 && k[:6] == "lustre" {
				t.Errorf("lustre leaked into the map: %q", k)
			}
		}
	}
}
