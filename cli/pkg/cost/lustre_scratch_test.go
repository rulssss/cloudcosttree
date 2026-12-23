package cost

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// sa-east-1's real AmazonFSx rows (checked 2026-12-23): Scratch SSD
// (SAE1-Storage, deploymentOption Single-AZ) 0.223/GB-mo, PERSISTENT_1 SSD
// 50 MB/s/TiB (SAE1-Storage.SSD.50) 0.248. Before, a Lustre file system
// with no deployment_type (AWS's SCRATCH_1 default) billed the Persistent
// 0.248.
func saEast1LustreCatalog() *PriceCatalog {
	return &PriceCatalog{
		fsxPerGBMonthly:                  map[string]float64{"fsx_lustre_file_system": 0.248},
		fsxLustreStorageTierPerGBMonthly: map[string]float64{"ssd|50": 0.248},
		fsxLustreScratchPerGBMonthly:     0.223,
	}
}

func TestHourlyRateFSxLustreScratchUsesItsOwnRate(t *testing.T) {
	catalog := saEast1LustreCatalog()
	for _, dt := range []string{"", "SCRATCH_1", "SCRATCH_2", "scratch_2"} {
		got, err := catalog.HourlyRate(model.Resource{Type: "fsx_lustre_file_system", SizeGB: 2400, VolumeType: "ssd", FSxDeploymentType: dt})
		if err != nil {
			t.Fatalf("deployment %q: %v", dt, err)
		}
		if want := monthlyToHourly(2400 * 0.223); math.Abs(got-want) > 1e-9 {
			t.Errorf("deployment %q = %v, want %v (Scratch 0.223, not Persistent 0.248)", dt, got, want)
		}
	}

	// No declared storage_capacity: AWS's 1200 GiB minimum.
	got, err := catalog.HourlyRate(model.Resource{Type: "fsx_lustre_file_system", VolumeType: "ssd"})
	if err != nil {
		t.Fatalf("no capacity: %v", err)
	}
	if want := monthlyToHourly(1200 * 0.223); math.Abs(got-want) > 1e-9 {
		t.Errorf("no capacity = %v, want %v", got, want)
	}
}

func TestHourlyRateFSxLustrePersistentKeepsItsTier(t *testing.T) {
	catalog := saEast1LustreCatalog()
	// Explicit PERSISTENT_1, and an unset deployment type with a declared
	// throughput (only Persistent accepts one).
	for _, dt := range []string{"PERSISTENT_1", ""} {
		got, err := catalog.HourlyRate(model.Resource{Type: "fsx_lustre_file_system", SizeGB: 1200, VolumeType: "ssd", FSxThroughputCapacity: 50, FSxDeploymentType: dt})
		if err != nil {
			t.Fatalf("deployment %q: %v", dt, err)
		}
		if want := monthlyToHourly(1200 * 0.248); math.Abs(got-want) > 1e-9 {
			t.Errorf("deployment %q = %v, want %v (PERSISTENT_1 SSD.50)", dt, got, want)
		}
	}
}

// ap-east-2's real AmazonFSx file has no Scratch row and only PERSISTENT_2
// SSD tiers (APE2-Storage.SSD.125 0.169, .250 0.254, .500 0.424, .1000
// 0.763). A default (Scratch) file system there was shown "(free)".
func TestHourlyRateFSxLustreUnsoldIsUnpricedNotFree(t *testing.T) {
	catalog := &PriceCatalog{
		fsxLustreStorageTierPerGBMonthly: map[string]float64{"ssd|125": 0.169, "ssd|250": 0.254, "ssd|500": 0.424, "ssd|1000": 0.763},
	}
	if got, err := catalog.HourlyRate(model.Resource{Type: "fsx_lustre_file_system", SizeGB: 1200, VolumeType: "ssd"}); !errors.Is(err, ErrUnpriced) || !strings.Contains(err.Error(), "Scratch") {
		t.Errorf("scratch = %v, %v; want a Scratch ErrUnpriced", got, err)
	}
	if got, err := catalog.HourlyRate(model.Resource{Type: "fsx_lustre_file_system", SizeGB: 1200, VolumeType: "ssd", FSxThroughputCapacity: 50, FSxDeploymentType: "PERSISTENT_1"}); !errors.Is(err, ErrUnpriced) || !strings.Contains(err.Error(), "Persistent") {
		t.Errorf("persistent_1 = %v, %v; want a Persistent ErrUnpriced", got, err)
	}
	got, err := catalog.HourlyRate(model.Resource{Type: "fsx_lustre_file_system", SizeGB: 1200, VolumeType: "ssd", FSxThroughputCapacity: 125, FSxDeploymentType: "PERSISTENT_2"})
	if err != nil {
		t.Fatalf("persistent_2: %v", err)
	}
	if want := monthlyToHourly(1200 * 0.169); math.Abs(got-want) > 1e-9 {
		t.Errorf("persistent_2 = %v, want %v", got, want)
	}
}

func TestLustreIsScratch(t *testing.T) {
	for _, c := range []struct {
		dt         string
		throughput int
		want       bool
	}{
		{"", 0, true},
		{"SCRATCH_1", 0, true},
		{"SCRATCH_2", 0, true},
		{"PERSISTENT_1", 50, false},
		{"PERSISTENT_2", 0, false},
		{"", 125, false},
		{"${VAR.DEPLOYMENT}", 0, true},
	} {
		if got := lustreIsScratch(c.dt, c.throughput); got != c.want {
			t.Errorf("lustreIsScratch(%q, %d) = %v, want %v", c.dt, c.throughput, got, c.want)
		}
	}
}
