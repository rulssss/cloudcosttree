package cost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateECSFargateARMWindowsRuntimePlatform is synthetic-fixture
// regression coverage for round 19's fix: ecs_service/ecs_task_definition
// previously always priced Fargate tasks at the Linux/x86 rate regardless
// of the task's real declared runtime_platform.cpu_architecture/
// operating_system_family, which this catalog never even read before this
// fix. ARM64 selects the cheaper ARM rate pair, Windows selects the pricier
// rate pair plus a separate real per-vCPU OS license fee, and the
// unsupported ARM64+Windows combination is left unpriced rather than
// guessed.
func TestHourlyRateECSFargateARMWindowsRuntimePlatform(t *testing.T) {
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
      "fargate_vcpu_hourly": 0.040480,
      "fargate_gb_hourly": 0.004445,
      "fargate_arm_vcpu_hourly": 0.032380,
      "fargate_arm_gb_hourly": 0.003560,
      "fargate_windows_vcpu_hourly": 0.046552,
      "fargate_windows_gb_hourly": 0.0051118,
      "fargate_windows_os_hourly": 0.046000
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

	const vcpu, memGB = 0.25, 0.5

	linux, err := catalog.HourlyRate(model.Resource{Type: "ecs_task_definition", PodVCPU: vcpu, PodMemoryGB: memGB})
	if err != nil {
		t.Fatalf("HourlyRate(default/Linux x86): %v", err)
	}
	wantLinux := vcpu*0.040480 + memGB*0.004445
	if !almostEqual(linux, wantLinux) {
		t.Errorf("HourlyRate(default) = %v, want %v (Linux/x86 baseline, unchanged)", linux, wantLinux)
	}

	arm, err := catalog.HourlyRate(model.Resource{Type: "ecs_task_definition", PodVCPU: vcpu, PodMemoryGB: memGB, ECSCPUArchitecture: "ARM64"})
	if err != nil {
		t.Fatalf("HourlyRate(ARM64): %v", err)
	}
	wantARM := vcpu*0.032380 + memGB*0.003560
	if !almostEqual(arm, wantARM) {
		t.Errorf("HourlyRate(ARM64) = %v, want %v (cheaper ARM rate pair)", arm, wantARM)
	}
	if arm >= linux {
		t.Errorf("HourlyRate(ARM64) = %v should be cheaper than Linux/x86 = %v", arm, linux)
	}

	windows, err := catalog.HourlyRate(model.Resource{Type: "ecs_service", PodVCPU: vcpu, PodMemoryGB: memGB, ECSOperatingSystemFamily: "WINDOWS_SERVER_2019_CORE"})
	if err != nil {
		t.Fatalf("HourlyRate(Windows): %v", err)
	}
	wantWindows := vcpu*0.046552 + memGB*0.0051118 + vcpu*0.046000
	if !almostEqual(windows, wantWindows) {
		t.Errorf("HourlyRate(Windows) = %v, want %v (Windows vCPU/GB rate + separate OS license fee)", windows, wantWindows)
	}
	if windows <= linux {
		t.Errorf("HourlyRate(Windows) = %v should be pricier than Linux/x86 = %v", windows, linux)
	}

	_, err = catalog.HourlyRate(model.Resource{Type: "ecs_task_definition", PodVCPU: vcpu, PodMemoryGB: memGB, ECSCPUArchitecture: "ARM64", ECSOperatingSystemFamily: "WINDOWS_SERVER_2019_CORE"})
	if err == nil {
		t.Errorf("HourlyRate(ARM64+Windows) should be unpriced -- AWS does not offer this Fargate combination")
	}
}

// TestHourlyRateLambdaProvisionedConcurrencyARM is synthetic-fixture
// regression coverage for round 19's related fix: an ARM/Graviton
// function's provisioned concurrency previously always priced at the x86
// standby rate because the ARM rate wasn't fetched and there was no
// cross-reference to the target function's architecture.
func TestHourlyRateLambdaProvisionedConcurrencyARM(t *testing.T) {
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
      "lambda_provisioned_concurrency_gb_second_hourly": 0.0000041667,
      "lambda_provisioned_concurrency_arm_gb_second_hourly": 0.0000033334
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

	x86, err := catalog.HourlyRate(model.Resource{Type: "lambda_provisioned_concurrency_config", Count: 1})
	if err != nil {
		t.Fatalf("HourlyRate(x86 default): %v", err)
	}
	arm, err := catalog.HourlyRate(model.Resource{Type: "lambda_provisioned_concurrency_config", Count: 1, LambdaArchitecture: "arm64"})
	if err != nil {
		t.Fatalf("HourlyRate(arm64): %v", err)
	}
	if arm >= x86 {
		t.Errorf("HourlyRate(arm64) = %v should be cheaper than x86 default = %v", arm, x86)
	}
	const assumedMemoryGB, secondsPerHour = 128.0 / 1024.0, 3600.0
	wantARM := assumedMemoryGB * secondsPerHour * 0.0000033334
	if !almostEqual(arm, wantARM) {
		t.Errorf("HourlyRate(arm64) = %v, want %v", arm, wantARM)
	}

	// Billed by the memory of its function, when it is known.
	big := model.Resource{Type: "lambda_provisioned_concurrency_config", Count: 1, LambdaMemoryMB: 1024}
	if got, err := catalog.HourlyRate(big); err != nil || !almostEqual(got, 8*x86) {
		t.Errorf("1024 MB = %v, %v, want 8 times the 128 MB of %v", got, err, x86)
	}
	if _, assumed := catalog.assumedSizeInfo(big); assumed {
		t.Error("a known memory is reported as assumed")
	}
	big.LambdaMemoryMB = 0
	if reason, assumed := catalog.assumedSizeInfo(big); !assumed || !strings.Contains(reason, "128 MB") {
		t.Errorf("an unknown memory isn't disclosed: %q", reason)
	}
}

// TestHourlyRateVPNConnectionTunnelBandwidth is synthetic-fixture regression
// coverage for round 19's fix: aws_vpn_connection's real declared
// tunnel_bandwidth was never read at all, so every "large" (5 Gbps)
// connection silently priced at the ~12x cheaper "standard" (1.25 Gbps)
// rate.
func TestHourlyRateVPNConnectionTunnelBandwidth(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"vpn_connection": 0.05, "vpn_connection_large": 0.60}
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

	standard, err := catalog.HourlyRate(model.Resource{Type: "vpn_connection"})
	if err != nil {
		t.Fatalf("HourlyRate(standard/default): %v", err)
	}
	if standard != 0.05 {
		t.Errorf("HourlyRate(default) = %v, want 0.05", standard)
	}

	large, err := catalog.HourlyRate(model.Resource{Type: "vpn_connection", VPNTunnelBandwidth: "large"})
	if err != nil {
		t.Fatalf("HourlyRate(large): %v", err)
	}
	if large != 0.60 {
		t.Errorf("HourlyRate(large) = %v, want 0.60", large)
	}
}

// TestHourlyRateVPNGatewayIsFreeNotDoubleBilled is synthetic-fixture
// regression coverage for a real overcharge bug: aws_vpn_gateway (the
// Virtual Private Gateway) used to reuse aws_vpn_connection's own real rate
// "to stay consistent" -- but AWS never bills the gateway separately, only
// the connection attached to it, so a real deployment (which always
// declares both together) was billed exactly 2x its real VPN cost. The
// fixture's "vpn_gateway" catalog entry deliberately still has the old,
// wrong nonzero value (simulating a stale, not-yet-regenerated
// data/prices.json) to confirm HourlyRate's explicit "vpn_gateway" case
// overrides it rather than falling through to the generic resourceHourly
// lookup.
func TestHourlyRateVPNGatewayIsFreeNotDoubleBilled(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"vpn_connection": 0.05, "vpn_gateway": 0.05}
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

	gateway, err := catalog.HourlyRate(model.Resource{Type: "vpn_gateway"})
	if err != nil {
		t.Fatalf("HourlyRate(vpn_gateway): %v", err)
	}
	if gateway != 0 {
		t.Errorf("HourlyRate(vpn_gateway) = %v, want 0 (AWS never bills the gateway separately from its vpn_connection)", gateway)
	}

	connection, err := catalog.HourlyRate(model.Resource{Type: "vpn_connection"})
	if err != nil {
		t.Fatalf("HourlyRate(vpn_connection): %v", err)
	}
	if connection != 0.05 {
		t.Errorf("HourlyRate(vpn_connection) = %v, want 0.05 (unaffected by this fix)", connection)
	}
}

// TestHourlyRateBackupVaultUsageOnlyNoSilentZero is synthetic-fixture
// regression coverage for round 19's fix: aws_backup_vault used to be
// silently priced at $0/month with no error (the old flat "assumed GB"
// heuristic pointed at a usagetype AWS no longer publishes, and a missing
// resourceHourly key falls through to hourly=0 with no error). Now it's
// usage-only with no fallback:
// unpriced (a real error, not a silent $0) without both a declared
// protected-resource-type and a real stored-GB figure, and a real monthly
// figure once both are supplied, selecting the Warm or Cold rate for the
// declared resource type.
func TestHourlyRateBackupVaultUsageOnlyNoSilentZero(t *testing.T) {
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
      "backup_vault_warm_storage_gb_monthly": {"s3": 0.05, "dynamodb": 0.10},
      "backup_vault_cold_storage_gb_monthly": {"s3": 0.01}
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

	// Neither MonthlyUsageQuantity nor BackupVaultProtectedResourceType
	// declared -- must be a real unpriced error, never a silent $0 (the
	// exact bug this fix addresses).
	if _, err := catalog.HourlyRate(model.Resource{Type: "backup_vault"}); err == nil {
		t.Error("HourlyRate(backup_vault, no usage override) = no error, want unpriced -- must never silently price at $0")
	}

	// GB declared but no resource type -- still unpriced (can't pick a rate
	// without knowing which resource type's rate applies).
	if _, err := catalog.HourlyRate(model.Resource{Type: "backup_vault", MonthlyUsageQuantity: 500}); err == nil {
		t.Error("HourlyRate(backup_vault, GB but no resource type) = no error, want unpriced")
	}

	warm, err := catalog.HourlyRate(model.Resource{Type: "backup_vault", MonthlyUsageQuantity: 500, BackupVaultProtectedResourceType: "s3"})
	if err != nil {
		t.Fatalf("HourlyRate(backup_vault, s3 warm): %v", err)
	}
	wantWarm := monthlyToHourly(500 * 0.05)
	if !almostEqual(warm, wantWarm) {
		t.Errorf("HourlyRate(s3 warm) = %v, want %v", warm, wantWarm)
	}

	cold, err := catalog.HourlyRate(model.Resource{Type: "backup_vault", MonthlyUsageQuantity: 500, BackupVaultProtectedResourceType: "s3", BackupVaultStorageTier: "cold"})
	if err != nil {
		t.Fatalf("HourlyRate(backup_vault, s3 cold): %v", err)
	}
	wantCold := monthlyToHourly(500 * 0.01)
	if !almostEqual(cold, wantCold) {
		t.Errorf("HourlyRate(s3 cold) = %v, want %v", cold, wantCold)
	}
	if cold >= warm {
		t.Errorf("cold rate = %v should be cheaper than warm rate = %v", cold, warm)
	}

	// A declared resource type with no matching rate in the catalog (not
	// one of the 8 real AWS-Backup-billed types) must stay unpriced, not
	// silently fall back to $0 or another type's rate.
	if _, err := catalog.HourlyRate(model.Resource{Type: "backup_vault", MonthlyUsageQuantity: 500, BackupVaultProtectedResourceType: "ebs"}); err == nil {
		t.Error("HourlyRate(backup_vault, ebs) = no error, want unpriced -- EBS has no AWS Backup-specific per-GB rate")
	}
}
