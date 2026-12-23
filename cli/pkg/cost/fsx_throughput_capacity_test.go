package cost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateFSxThroughputCapacity is synthetic-fixture regression
// coverage for a real gap: aws_fsx_windows_file_system/
// aws_fsx_openzfs_file_system/aws_fsx_ontap_file_system's real, required-in-
// practice declared throughput_capacity was never read at all, so every
// real FSx Windows/OpenZFS/ONTAP deployment was undercharged by its entire
// provisioned-throughput SKU — confirmed against the real AmazonFSx bulk
// offer file (a real, separate $/MiBps-month charge, e.g. $2.20/MiBps-mo
// Single-AZ / $4.50/MiBps-mo Multi-AZ for Windows in us-east-1). Storage
// pricing (SizeGB) is unaffected -- this surcharge adds on top.
func TestHourlyRateFSxThroughputCapacity(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"kms_key": 1.0},
      "fsx_windows_per_gb_monthly": 0.13,
      "fsx_windows_multiaz_per_gb_monthly": 0.23,
      "fsx_openzfs_per_gb_monthly": 0.09,
      "fsx_ontap_per_gb_monthly": 0.125,
      "fsx_windows_throughput_capacity_per_mibps_monthly": 2.20,
      "fsx_windows_multiaz_throughput_capacity_per_mibps_monthly": 4.50,
      "fsx_openzfs_throughput_capacity_per_mibps_monthly": 2.20,
      "fsx_ontap_throughput_capacity_per_mibps_monthly": 2.66
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	// Single-AZ Windows: storage (300GB * 0.13) + throughput (32 MBps * 2.20).
	windows, err := catalog.HourlyRate(model.Resource{Type: "fsx_windows_file_system", SizeGB: 300, FSxThroughputCapacity: 32})
	if err != nil {
		t.Fatalf("HourlyRate(windows): %v", err)
	}
	wantWindows := monthlyToHourly(300*0.13 + 32*2.20)
	if !almostEqual(windows, wantWindows) {
		t.Errorf("HourlyRate(windows) = %v, want %v (storage + throughput surcharge)", windows, wantWindows)
	}

	// Multi-AZ Windows selects the pricier Multi-AZ throughput rate too, not
	// just the Multi-AZ storage rate.
	windowsMultiAZ, err := catalog.HourlyRate(model.Resource{Type: "fsx_windows_file_system", SizeGB: 300, FSxThroughputCapacity: 32, MultiAZ: true})
	if err != nil {
		t.Fatalf("HourlyRate(windows multi-az): %v", err)
	}
	wantWindowsMultiAZ := monthlyToHourly(300*0.23 + 32*4.50)
	if !almostEqual(windowsMultiAZ, wantWindowsMultiAZ) {
		t.Errorf("HourlyRate(windows multi-az) = %v, want %v", windowsMultiAZ, wantWindowsMultiAZ)
	}

	// A FSx resource with throughput_capacity unset (e.g. a restore-from-
	// backup where it's legitimately absent) must be unaffected -- storage-
	// only pricing exactly as before this fix.
	noThroughput, err := catalog.HourlyRate(model.Resource{Type: "fsx_windows_file_system", SizeGB: 300})
	if err != nil {
		t.Fatalf("HourlyRate(no throughput declared): %v", err)
	}
	wantNoThroughput := monthlyToHourly(300 * 0.13)
	if !almostEqual(noThroughput, wantNoThroughput) {
		t.Errorf("HourlyRate(no throughput declared) = %v, want %v (storage only)", noThroughput, wantNoThroughput)
	}

	// FSx for Lustre has no separate throughput SKU at all -- a declared
	// FSxThroughputCapacity must never become a guessed charge. With no
	// Lustre storage rate in the fixture it is unpriced, not $0 (a Lustre
	// file system is never free).
	if lustre, err := catalog.HourlyRate(model.Resource{Type: "fsx_lustre_file_system", SizeGB: 1200, FSxThroughputCapacity: 50}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("HourlyRate(lustre) = %v, %v; want ErrUnpriced (no fsx_lustre_per_gb_monthly in fixture, and throughput has no Lustre SKU)", lustre, err)
	}

	// OpenZFS/ONTAP get the same surcharge treatment.
	openzfs, err := catalog.HourlyRate(model.Resource{Type: "fsx_openzfs_file_system", SizeGB: 200, FSxThroughputCapacity: 64})
	if err != nil {
		t.Fatalf("HourlyRate(openzfs): %v", err)
	}
	wantOpenZFS := monthlyToHourly(200*0.09 + 64*2.20)
	if !almostEqual(openzfs, wantOpenZFS) {
		t.Errorf("HourlyRate(openzfs) = %v, want %v", openzfs, wantOpenZFS)
	}

	ontap, err := catalog.HourlyRate(model.Resource{Type: "fsx_ontap_file_system", SizeGB: 1024, FSxThroughputCapacity: 128})
	if err != nil {
		t.Fatalf("HourlyRate(ontap): %v", err)
	}
	wantOntap := monthlyToHourly(1024*0.125 + 128*2.66)
	if !almostEqual(ontap, wantOntap) {
		t.Errorf("HourlyRate(ontap) = %v, want %v", ontap, wantOntap)
	}
}
