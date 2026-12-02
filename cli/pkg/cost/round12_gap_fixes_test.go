package cost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func round12CatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045, "fsx_windows_file_system": 0.0009},
      "os_hourly_multiplier": {"linux": 1},
      "opensearch_instance_hourly": {"m5.large.search": 0.142, "ultrawarm1.large.search": 2.68},
      "opensearch_storage_gb_monthly": {"gp3": 0.122, "gp2": 0.135},
      "fsx_windows_per_gb_monthly": 0.13,
      "fargate_vcpu_hourly": 0.04048,
      "fargate_gb_hourly": 0.004445,
      "fargate_ephemeral_storage_gb_hourly": 0.000111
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
	return catalog
}

// TestHourlyRateOpenSearchAddsPerDataNodeStorage confirms declared
// ebs_options storage is priced per data node and scales with the same
// Count (cluster_config.instance_count) as compute, not left at $0.
func TestHourlyRateOpenSearchAddsPerDataNodeStorage(t *testing.T) {
	catalog := round12CatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{
		Type: "opensearch_domain", InstanceType: "m5.large.search", Count: 3,
		VolumeType: "gp3", SizeGB: 100,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	perNode := 0.142 + monthlyToHourly(100*0.122)
	want := perNode * 3
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v ((compute + storage) x 3)", rate, want)
	}
}

// TestHourlyRateOpenSearchNoVolumeTypeWithSizeIsUnpriced confirms a
// declared volume_size with no volume_type errors instead of guessing a
// default storage class.
func TestHourlyRateOpenSearchNoVolumeTypeWithSizeIsUnpriced(t *testing.T) {
	catalog := round12CatalogFixture(t)

	if _, err := catalog.HourlyRate(model.Resource{Type: "opensearch_domain", InstanceType: "m5.large.search", Count: 1, SizeGB: 100}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("err = %v, want ErrUnpriced for volume_size with no volume_type", err)
	}
}

// TestHourlyRateOpenSearchMasterAndWarmChildrenPriceIndependently confirms
// dedicated master/UltraWarm synthetic children price at their own real
// instance type x their own count, never multiplied by the parent domain's
// data-node count.
func TestHourlyRateOpenSearchMasterAndWarmChildrenPriceIndependently(t *testing.T) {
	catalog := round12CatalogFixture(t)

	masterRate, err := catalog.HourlyRate(model.Resource{Type: "opensearch_domain_master", InstanceType: "m5.large.search", Count: 3})
	if err != nil {
		t.Fatalf("HourlyRate(master): %v", err)
	}
	if want := 0.142 * 3; masterRate-want > 1e-9 || masterRate-want < -1e-9 {
		t.Errorf("master rate = %v, want %v", masterRate, want)
	}

	warmRate, err := catalog.HourlyRate(model.Resource{Type: "opensearch_domain_warm", InstanceType: "ultrawarm1.large.search", Count: 2})
	if err != nil {
		t.Fatalf("HourlyRate(warm): %v", err)
	}
	if want := 2.68 * 2; warmRate-want > 1e-9 || warmRate-want < -1e-9 {
		t.Errorf("warm rate = %v, want %v", warmRate, want)
	}
}

// TestHourlyRateFSxWindowsUsesRealStorageCapacity confirms a declared
// storage_capacity above the old assumed 32GB floor is priced at its real
// value, not silently capped at the floor.
func TestHourlyRateFSxWindowsUsesRealStorageCapacity(t *testing.T) {
	catalog := round12CatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "fsx_windows_file_system", SizeGB: 300})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(300 * 0.13)
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (real 300GB, not the 32GB assumed floor)", rate, want)
	}
}

// TestHourlyRateFSxWindowsNoStorageCapacityFallsBackToAssumedFloor confirms
// a resource with no declared storage_capacity (e.g. restore-from-backup,
// or CloudFormation/Pulumi input) keeps exactly the old flat
// resourceHourly fallback, not a regression to $0.
func TestHourlyRateFSxWindowsNoStorageCapacityFallsBackToAssumedFloor(t *testing.T) {
	catalog := round12CatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "fsx_windows_file_system"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if rate != 0.0009 {
		t.Errorf("rate = %v, want 0.0009 (the flat resourceHourly fallback)", rate)
	}
}

// TestHourlyRateECSFargateEphemeralStorageAboveFreeTier confirms declared
// ephemeral_storage.size_in_gib above the always-free 20GB is billed at
// the real per-GB-hour rate, and the free 20GB itself is never charged.
func TestHourlyRateECSFargateEphemeralStorageAboveFreeTier(t *testing.T) {
	catalog := round12CatalogFixture(t)

	rate, err := catalog.HourlyRate(model.Resource{Type: "ecs_task_definition", PodVCPU: 0.5, PodMemoryGB: 1, SizeGB: 50})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 0.5*0.04048 + 1*0.004445 + 30*0.000111
	if diff := rate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("rate = %v, want %v (vCPU + mem + 30GB billable ephemeral, not 50GB)", rate, want)
	}
}

// TestHourlyRateECSFargateEphemeralStorageWithinFreeTierAddsNothing
// confirms 20GB or less adds no ephemeral storage charge at all.
func TestHourlyRateECSFargateEphemeralStorageWithinFreeTierAddsNothing(t *testing.T) {
	catalog := round12CatalogFixture(t)

	withStorage, err := catalog.HourlyRate(model.Resource{Type: "ecs_task_definition", PodVCPU: 0.5, PodMemoryGB: 1, SizeGB: 20})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	withoutStorage, err := catalog.HourlyRate(model.Resource{Type: "ecs_task_definition", PodVCPU: 0.5, PodMemoryGB: 1})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if withStorage != withoutStorage {
		t.Errorf("rate with 20GB ephemeral storage = %v, want == rate with none (%v) -- the free tier)", withStorage, withoutStorage)
	}
}
