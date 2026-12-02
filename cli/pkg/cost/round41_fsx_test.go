package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 41: FSx provisioned throughput is deployment-generation/HA-aware
// (ONTAP Gen-2 Single-AZ $1.60/MBps-mo vs Gen-1 $0.72), and user-provisioned
// SSD IOPS above the free 3-IOPS-per-GiB baseline is a billed dimension that
// was previously priced at $0.
func TestRound41FSxThroughputGenerationAndProvisionedIOPS(t *testing.T) {
	const mo = 730.0
	catalog := &PriceCatalog{
		fsxPerGBMonthly:                      map[string]float64{"fsx_ontap_file_system": 0.125},
		fsxThroughputCapacityPerMibpsMonthly: map[string]float64{"fsx_ontap_file_system": 0.72}, // Gen-1 scalar fallback
		fsxProvisionedThroughputPerMibpsMonthly: map[string]float64{
			"ontap|single-az_2n-2": 1.60, // Gen-2 Single-AZ
			"ontap|multi-az":       1.20,
		},
		fsxProvisionedIOPSPerMonthly: map[string]float64{
			"ontap|single-az_2n-2": 0.017,
		},
	}

	// Gen-2 Single-AZ ONTAP, 4096 GiB, 3072 MBps total throughput,
	// 40000 user-provisioned IOPS.
	got, err := catalog.HourlyRate(model.Resource{
		Type: "fsx_ontap_file_system", SizeGB: 4096,
		FSxDeploymentType: "SINGLE_AZ_2", FSxThroughputCapacity: 3072, FSxProvisionedIOPS: 40000,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	storage := 4096 * 0.125 / mo
	throughput := 3072 * 1.60 / mo          // Gen-2 rate, NOT the 0.72 scalar
	iops := (40000.0 - 3*4096) * 0.017 / mo // billable = 27712 IOPS
	wantHourly := storage + throughput + iops
	if math.Abs(got-wantHourly) > 1e-9 {
		t.Errorf("Gen-2 ONTAP hourly = %v, want %v (storage %v + throughput %v + iops %v)",
			got, wantHourly, storage, throughput, iops)
	}

	// Pre-regen fallback: a deployment option absent from the keyed map
	// falls back to the coarse Single-AZ scalar for throughput; IOPS
	// (no scalar predecessor) simply isn't added.
	got, err = catalog.HourlyRate(model.Resource{
		Type: "fsx_ontap_file_system", SizeGB: 1024,
		FSxDeploymentType: "SINGLE_AZ_1", FSxThroughputCapacity: 512, FSxProvisionedIOPS: 20000,
	})
	if err != nil {
		t.Fatalf("HourlyRate (fallback): %v", err)
	}
	wantFallback := 1024*0.125/mo + 512*0.72/mo // scalar throughput, no IOPS surcharge
	if math.Abs(got-wantFallback) > 1e-9 {
		t.Errorf("Gen-1 fallback hourly = %v, want %v", got, wantFallback)
	}

	// IOPS at or below the free baseline adds nothing.
	got, err = catalog.HourlyRate(model.Resource{
		Type: "fsx_ontap_file_system", SizeGB: 4096,
		FSxDeploymentType: "SINGLE_AZ_2", FSxThroughputCapacity: 3072, FSxProvisionedIOPS: 12288,
	})
	if err != nil {
		t.Fatalf("HourlyRate (baseline IOPS): %v", err)
	}
	wantNoIOPS := 4096*0.125/mo + 3072*1.60/mo
	if math.Abs(got-wantNoIOPS) > 1e-9 {
		t.Errorf("baseline-IOPS hourly = %v, want %v (no IOPS surcharge)", got, wantNoIOPS)
	}
}
