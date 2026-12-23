package cost

import (
	"errors"
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 46: FSx for Lustre's declared per_unit_storage_throughput (and
// storage_type) select a real, different per-GB storage rate outright —
// confirmed against the real bulk offer file (distinct
// "Storage.SSD.<throughput>"/"Storage.HDD.<throughput>[.RC20]" SKUs).
// Every Lustre file system was previously priced at the cheapest tier
// (50 MB/s/TiB SSD) regardless of its real declared throughput, silently
// undercharging any Persistent deployment provisioned above the baseline —
// up to 4.3x for a 1000 MB/s/TiB PERSISTENT_2 file system.
func TestHourlyRateFSxLustreUsesRealStorageTier(t *testing.T) {
	const mo = 730.0
	catalog := &PriceCatalog{
		fsxPerGBMonthly: map[string]float64{"fsx_lustre_file_system": 0.14}, // flat 50-tier fallback
		fsxLustreStorageTierPerGBMonthly: map[string]float64{
			"ssd|50":      0.14,
			"ssd|500":     0.34,
			"ssd|1000":    0.60,
			"hdd|12":      0.025,
			"hdd_read|12": 0.041,
		},
	}

	// PERSISTENT_2 SSD, 2400 GiB, 500 MB/s/TiB.
	got, err := catalog.HourlyRate(model.Resource{
		Type: "fsx_lustre_file_system", SizeGB: 2400, VolumeType: "ssd", FSxThroughputCapacity: 500,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 2400 * 0.34 / mo
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("ssd|500 = %v, want %v (real 500-tier rate, not the flat 50-tier $0.14)", got, want)
	}

	// PERSISTENT_2 SSD, 2400 GiB, 1000 MB/s/TiB -- the worst-case ratio.
	got, err = catalog.HourlyRate(model.Resource{
		Type: "fsx_lustre_file_system", SizeGB: 2400, VolumeType: "ssd", FSxThroughputCapacity: 1000,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want = 2400 * 0.60 / mo
	flatOldPrice := 2400 * 0.14 / mo
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("ssd|1000 = %v, want %v", got, want)
	}
	if ratio := want / flatOldPrice; ratio < 4.2 || ratio > 4.4 {
		t.Errorf("ratio = %v, want ~4.3x (the old flat-50-tier undercharge this round fixes)", ratio)
	}

	// PERSISTENT_1 HDD, 6000 GiB, 12 MB/s/TiB, no read cache -- real rate is
	// LOWER than the old flat SSD-50 rate this used to fall back to.
	got, err = catalog.HourlyRate(model.Resource{
		Type: "fsx_lustre_file_system", SizeGB: 6000, VolumeType: "hdd", FSxThroughputCapacity: 12,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want = 6000 * 0.025 / mo
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("hdd|12 = %v, want %v", got, want)
	}

	// Same HDD file system with a 20% SSD read cache (drive_cache_type =
	// READ) -- a real, separate, pricier SKU.
	got, err = catalog.HourlyRate(model.Resource{
		Type: "fsx_lustre_file_system", SizeGB: 6000, VolumeType: "hdd_read", FSxThroughputCapacity: 12,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want = 6000 * 0.041 / mo
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("hdd_read|12 = %v, want %v", got, want)
	}
}

// An unrecognized tier (INTELLIGENT_TIERING storage, or a throughput this
// catalog hasn't fetched) and a pre-regen catalog (no
// fsxLustreStorageTierPerGBMonthly at all) both fall back to the flat rate
// — never a regression, and never an error.
func TestHourlyRateFSxLustreFallsBackToFlatRate(t *testing.T) {
	const mo = 730.0
	catalog := &PriceCatalog{
		fsxPerGBMonthly: map[string]float64{"fsx_lustre_file_system": 0.14},
	}

	// Pre-regen: no tier map at all.
	got, err := catalog.HourlyRate(model.Resource{
		Type: "fsx_lustre_file_system", SizeGB: 1200, VolumeType: "ssd", FSxThroughputCapacity: 500,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 1200 * 0.14 / mo
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("pre-regen = %v, want %v (flat fallback)", got, want)
	}

	// Unrecognized storage type (e.g. intelligent_tiering) with a fetched
	// tier map that just doesn't have a matching key.
	catalog.fsxLustreStorageTierPerGBMonthly = map[string]float64{"ssd|500": 0.34}
	got, err = catalog.HourlyRate(model.Resource{
		Type: "fsx_lustre_file_system", SizeGB: 1200, VolumeType: "intelligent_tiering", FSxThroughputCapacity: 4000,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("unrecognized tier = %v, want %v (flat fallback)", got, want)
	}

	// FSxThroughputCapacity unset is a Scratch deployment (AWS's default,
	// and Scratch takes no per_unit_storage_throughput): it never falls
	// back to the Persistent flat rate. With no Scratch rate in the catalog
	// it is unpriced (see lustre_scratch_test.go for the priced case).
	if got, err := catalog.HourlyRate(model.Resource{
		Type: "fsx_lustre_file_system", SizeGB: 1200, VolumeType: "ssd",
	}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("scratch (no throughput) = %v, %v; want ErrUnpriced, not the Persistent flat rate", got, err)
	}
}

// Lustre's FSxThroughputCapacity must never also trigger the generic
// provisioned-throughput surcharge Windows/OpenZFS/ONTAP use (that block
// would double-charge, since Lustre's throughput already selected a
// different storage rate above rather than adding a surcharge).
func TestHourlyRateFSxLustreThroughputNeverAddsSurcharge(t *testing.T) {
	const mo = 730.0
	catalog := &PriceCatalog{
		fsxPerGBMonthly:                      map[string]float64{"fsx_lustre_file_system": 0.14},
		fsxLustreStorageTierPerGBMonthly:     map[string]float64{"ssd|500": 0.34},
		fsxThroughputCapacityPerMibpsMonthly: map[string]float64{"fsx_lustre_file_system": 999}, // must never be consulted
	}
	got, err := catalog.HourlyRate(model.Resource{
		Type: "fsx_lustre_file_system", SizeGB: 2400, VolumeType: "ssd", FSxThroughputCapacity: 500,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 2400 * 0.34 / mo
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("got = %v, want %v (no surcharge added on top of the tier-selected storage rate)", got, want)
	}
}
