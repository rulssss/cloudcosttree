package cost

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateEMRServerlessWorkerGroup is synthetic-fixture regression
// coverage for round 26's fix: aws_emrserverless_application had zero
// dispatch at all — the resource resolved to "emrserverless_application"
// via the generic type normalizer with no initial_capacity worker groups,
// so it was always priced at a silent $0. Fixture rates below are the
// real, curl'd bulk offer file values confirmed this session (us-east-1,
// service ElasticMapReduce): USE1-EMR-SERVERLESS-vCPUHours =
// $0.052624/vCPU-hr, USE1-EMR-SERVERLESS-MemoryGBHours =
// $0.0057785/GB-hr, USE1-EMR-SERVERLESS-StorageGBHours = $0.000111/GB-hr,
// USE1-EMR-SERVERLESS-ARM-vCPUHours = $0.042094/vCPU-hr,
// USE1-EMR-SERVERLESS-ARM-MemoryGBHours = $0.004628/GB-hr. There is no
// separate ARM storage rate (confirmed: only one real StorageGBHours SKU
// exists at all) -- both architectures share the one storage rate below.
func TestHourlyRateEMRServerlessWorkerGroup(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {
        "emrserverless_vcpu": 0.052624,
        "emrserverless_memory_gb": 0.0057785,
        "emrserverless_storage_gb": 0.000111,
        "emrserverless_arm_vcpu": 0.042094,
        "emrserverless_arm_memory_gb": 0.004628
      }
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

	// Basic pricing: 2 x86_64 workers, 4 vCPU / 8 GB memory / 50 GB disk
	// each -- worker_count * (cpu*vcpu_rate + memory*memory_rate +
	// (disk - 20 GB free)*storage_rate). AWS includes the first 20 GB of
	// standard ephemeral storage per worker for free (round 43).
	x86, err := catalog.HourlyRate(model.Resource{
		Type: "emrserverless_application_worker_group", Count: 2,
		EMRServerlessWorkerVCPU: 4, EMRServerlessWorkerMemoryGB: 8, EMRServerlessWorkerDiskGB: 50,
	})
	if err != nil {
		t.Fatalf("HourlyRate(x86): %v", err)
	}
	wantX86 := 2 * (4*0.052624 + 8*0.0057785 + (50-20)*0.000111)
	if diff := x86 - wantX86; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("HourlyRate(x86) = %v, want %v", x86, wantX86)
	}
	// Pre-fix silent-$0 regression: before this round, this resource type
	// had no case in HourlyRate's switch at all.
	if x86 <= 0 {
		t.Errorf("HourlyRate(x86) = %v, want > 0 (was silently 0 before this round's fix)", x86)
	}

	// A worker with only the default 20 GB of ephemeral storage bills
	// nothing for disk (round 43): compute cost only.
	defaultDisk, err := catalog.HourlyRate(model.Resource{
		Type: "emrserverless_application_worker_group", Count: 2,
		EMRServerlessWorkerVCPU: 4, EMRServerlessWorkerMemoryGB: 8, EMRServerlessWorkerDiskGB: 20,
	})
	if err != nil {
		t.Fatalf("HourlyRate(default disk): %v", err)
	}
	if want := 2 * (4*0.052624 + 8*0.0057785); math.Abs(defaultDisk-want) > 1e-9 {
		t.Errorf("HourlyRate(20 GB disk) = %v, want %v (no disk charge under the 20 GB free baseline)", defaultDisk, want)
	}

	// ARM-vs-x86 dimension: the exact same worker spec on arm64 must use
	// the real, separate (cheaper) ARM vCPU/memory rates, while storage
	// stays the same shared rate.
	arm, err := catalog.HourlyRate(model.Resource{
		Type: "emrserverless_application_worker_group", Count: 2,
		EMRServerlessArchitecture:   "arm64",
		EMRServerlessWorkerVCPU:     4,
		EMRServerlessWorkerMemoryGB: 8,
		EMRServerlessWorkerDiskGB:   50,
	})
	if err != nil {
		t.Fatalf("HourlyRate(arm): %v", err)
	}
	wantARM := 2 * (4*0.042094 + 8*0.004628 + (50-20)*0.000111)
	if diff := arm - wantARM; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("HourlyRate(arm) = %v, want %v", arm, wantARM)
	}
	if arm >= x86 {
		t.Errorf("HourlyRate(arm) = %v, want strictly less than x86_64's %v (ARM vCPU/memory rates are both cheaper)", arm, x86)
	}
	// Case-insensitivity: "ARM64" (Terraform/CloudFormation/Pulumi's real
	// enum casing) must select the same ARM rates as lowercase "arm64".
	armUpper, err := catalog.HourlyRate(model.Resource{
		Type: "emrserverless_application_worker_group", Count: 2,
		EMRServerlessArchitecture:   "ARM64",
		EMRServerlessWorkerVCPU:     4,
		EMRServerlessWorkerMemoryGB: 8,
		EMRServerlessWorkerDiskGB:   50,
	})
	if err != nil {
		t.Fatalf("HourlyRate(ARM64): %v", err)
	}
	if diff := armUpper - arm; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("HourlyRate(ARM64) = %v, want exactly HourlyRate(arm64)'s %v", armUpper, arm)
	}

	// emrserverless_application (the parent) has no per-application SKU of
	// its own -- must price at exactly 0, not an error, since a real
	// application with no initial_capacity at all (fully on-demand)
	// genuinely has $0 guaranteed continuous spend.
	parent, err := catalog.HourlyRate(model.Resource{Type: "emrserverless_application"})
	if err != nil {
		t.Fatalf("HourlyRate(parent): %v", err)
	}
	if parent != 0 {
		t.Errorf("HourlyRate(parent) = %v, want exactly 0", parent)
	}
}

// TestHourlyRateEMRServerlessWorkerGroupUnpriced confirms a missing catalog
// rate still reports as genuinely unpriced (an error), not a fabricated $0
// or a panic.
func TestHourlyRateEMRServerlessWorkerGroupUnpriced(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"ec2": 0.0104}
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
	if _, err := catalog.HourlyRate(model.Resource{
		Type: "emrserverless_application_worker_group", Count: 1, EMRServerlessWorkerVCPU: 2, EMRServerlessWorkerMemoryGB: 4,
	}); err == nil {
		t.Error("HourlyRate with no EMR Serverless worker capacity price in catalog: want an error, got nil")
	}
}
