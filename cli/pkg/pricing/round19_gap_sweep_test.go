package pricing

import (
	"context"
	"testing"
)

// fargateFixtureProducts builds the same 7-SKU shape confirmed against the
// real AmazonECS bulk offer file (us-east-1, 2026-08-20) — Linux/x86,
// ARM64/Graviton, and Windows vCPU/GB rates plus Windows' separate OS
// license fee and the always-shared ephemeral storage rate — so a single
// fixture can back every fetcher test below without each one re-deriving
// the same shape.
func fargateFixtureProducts() []bulkFixtureProduct {
	return []bulkFixtureProduct{
		{sku: "LINUX_VCPU", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Fargate-vCPU-Hours:perCPU"},
			onDemand: []fixtureDimension{{unit: "vCPU-Hours", beginRange: "0", endRange: "Inf", usd: "0.040480"}}},
		{sku: "LINUX_GB", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Fargate-GB-Hours"},
			onDemand: []fixtureDimension{{unit: "GB-Hours", beginRange: "0", endRange: "Inf", usd: "0.004445"}}},
		{sku: "ARM_VCPU", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Fargate-ARM-vCPU-Hours:perCPU"},
			onDemand: []fixtureDimension{{unit: "vCPU-Hours", beginRange: "0", endRange: "Inf", usd: "0.032380"}}},
		{sku: "ARM_GB", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Fargate-ARM-GB-Hours"},
			onDemand: []fixtureDimension{{unit: "GB-Hours", beginRange: "0", endRange: "Inf", usd: "0.003560"}}},
		{sku: "WINDOWS_VCPU", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Fargate-Windows-vCPU-Hours:perCPU", "operatingSystem": "Windows"},
			onDemand: []fixtureDimension{{unit: "vCPU-Hours", beginRange: "0", endRange: "Inf", usd: "0.046552"}}},
		{sku: "WINDOWS_GB", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Fargate-Windows-GB-Hours", "operatingSystem": "Windows"},
			onDemand: []fixtureDimension{{unit: "GB-Hours", beginRange: "0", endRange: "Inf", usd: "0.0051118"}}},
		{sku: "WINDOWS_OS", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Fargate-Windows-OS-Hours:perCPU", "operatingSystem": "Windows", "cputype": "OS License Fee"},
			onDemand: []fixtureDimension{{unit: "vCPU-Hours", beginRange: "0", endRange: "Inf", usd: "0.046000"}}},
		{sku: "EPHEMERAL", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Fargate-EphemeralStorage-GB-Hours"},
			onDemand: []fixtureDimension{{unit: "GB-Hours", beginRange: "0", endRange: "Inf", usd: "0.000111"}}},
	}
}

// TestFargateARMWindowsFetchersReadDistinctRealRates confirms round 19's new
// fetchers each pick out their own real usagetype and don't cross-match the
// Linux/x86 baseline, each other, or the always-shared ephemeral storage
// rate — a real gap this catalog had before: every ARM/Windows Fargate task
// was silently priced at the Linux/x86 rate because these dimensions were
// never fetched at all.
func TestFargateARMWindowsFetchersReadDistinctRealRates(t *testing.T) {
	f := newBulkFileFixture(fargateFixtureProducts()...)
	bc := newTestBulkClient("AmazonECS", "us-east-1", f)
	ctx := context.Background()

	cases := []struct {
		name string
		fn   func(context.Context, *bulkClient, string) (float64, error)
		want float64
	}{
		{"fargateVCPUHourly (Linux/x86, unchanged)", fargateVCPUHourly, 0.040480},
		{"fargateGBHourly (Linux/x86, unchanged)", fargateGBHourly, 0.004445},
		{"fargateARMVCPUHourly", fargateARMVCPUHourly, 0.032380},
		{"fargateARMGBHourly", fargateARMGBHourly, 0.003560},
		{"fargateWindowsVCPUHourly", fargateWindowsVCPUHourly, 0.046552},
		{"fargateWindowsGBHourly", fargateWindowsGBHourly, 0.0051118},
		{"fargateWindowsOSHourly", fargateWindowsOSHourly, 0.046000},
		{"fargateEphemeralStorageGBHourly (shared, unchanged)", fargateEphemeralStorageGBHourly, 0.000111},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.fn(ctx, bc, "us-east-1")
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if got != tc.want {
				t.Errorf("%s = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

// TestLambdaProvisionedConcurrencyARMFetcherSeparateFromX86 confirms
// lambdaProvisionedConcurrencyARMGBSecondHourly reads its own real
// usagetype ("Lambda-Provisioned-Concurrency-ARM") and that
// hasUsageTypeSuffix's exact-suffix match on the existing x86 fetcher's
// "Lambda-Provisioned-Concurrency" filter does not accidentally pick up the
// ARM SKU (or vice versa) — same non-overlap property Fargate's ARM/Linux
// suffixes already rely on.
func TestLambdaProvisionedConcurrencyARMFetcherSeparateFromX86(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{sku: "X86", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Lambda-Provisioned-Concurrency"},
			onDemand: []fixtureDimension{{unit: "GB-Second", beginRange: "0", endRange: "Inf", usd: "0.0000041667"}}},
		bulkFixtureProduct{sku: "ARM", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-Lambda-Provisioned-Concurrency-ARM"},
			onDemand: []fixtureDimension{{unit: "GB-Second", beginRange: "0", endRange: "Inf", usd: "0.0000033334"}}},
	)
	bc := newTestBulkClient("AWSLambda", "us-east-1", f)
	ctx := context.Background()

	x86, err := lambdaProvisionedConcurrencyGBSecondHourly(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("lambdaProvisionedConcurrencyGBSecondHourly: %v", err)
	}
	if x86 != 0.0000041667 {
		t.Errorf("x86 rate = %v, want 0.0000041667 (must not pick up the ARM SKU)", x86)
	}

	arm, err := lambdaProvisionedConcurrencyARMGBSecondHourly(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("lambdaProvisionedConcurrencyARMGBSecondHourly: %v", err)
	}
	if arm != 0.0000033334 {
		t.Errorf("arm rate = %v, want 0.0000033334 (must not pick up the x86 SKU)", arm)
	}
}

// TestVPNConnectionLargeBandwidthFetcherSeparateFromStandard confirms
// vpnConnectionLargeBandwidthHourly reads its own real usagetype
// ("VPN-large-Usage-Hours:ipsec.1") and doesn't cross-match
// vpnConnectionHourly's standard-tier filter or vice versa -- a real,
// ~12x-pricier "large" (5 Gbps) tunnel_bandwidth SKU this catalog never
// fetched at all before this fix.
func TestVPNConnectionLargeBandwidthFetcherSeparateFromStandard(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{sku: "STANDARD", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "VPN-Usage-Hours:ipsec.1", "vpnType": "VPN Standard (1.25 Gbps)"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.05"}}},
		bulkFixtureProduct{sku: "LARGE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-VPN-large-Usage-Hours:ipsec.1", "vpnType": "VPN Large (5 Gbps)"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.60"}}},
	)
	bc := newTestBulkClient("AmazonVPC", "us-east-1", f)
	ctx := context.Background()

	standard, err := vpnConnectionHourly(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("vpnConnectionHourly: %v", err)
	}
	if standard != 0.05 {
		t.Errorf("standard rate = %v, want 0.05 (must not pick up the large SKU)", standard)
	}

	large, err := vpnConnectionLargeBandwidthHourly(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("vpnConnectionLargeBandwidthHourly: %v", err)
	}
	if large != 0.60 {
		t.Errorf("large rate = %v, want 0.60 (must not pick up the standard SKU)", large)
	}
}

// TestBackupVaultStorageGBMonthlyPricesKeyedByResourceTypeAndTier confirms
// backupVaultWarmStorageGBMonthlyPrices/backupVaultColdStorageGBMonthlyPrices
// each pick out only their own real storagetype (Warm vs Cold), key by
// backupVaultResourceTypeKey's normalized form, ignore products with no
// mapped backup_service (e.g. an unmapped/unsupported protected type), and
// exclude a secondary storage-tier variant (a real product with a
// "storagetier" attribute set, e.g. S3's "Tier Level 1" — a different,
// non-base rate this project doesn't model). This is the fixed replacement
// for the old backupVaultPerGBMonthly, whose "BackupUsage" usagetype filter
// no longer matches anything at all in the real current AWSBackup bulk
// offer file -- every one of these
// fixture SKU shapes mirrors what was actually confirmed live.
func TestBackupVaultStorageGBMonthlyPricesKeyedByResourceTypeAndTier(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{sku: "S3_WARM", attributes: map[string]string{
			"regionCode": "us-east-1", "vaulttype": "BackupVault", "operation": "Storage",
			"storagetype": "Warm", "backup_service": "S3",
		}, onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.05"}}},
		bulkFixtureProduct{sku: "S3_COLD", attributes: map[string]string{
			"regionCode": "us-east-1", "vaulttype": "BackupVault", "operation": "Storage",
			"storagetype": "Cold", "backup_service": "S3",
		}, onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.01"}}},
		bulkFixtureProduct{sku: "DDB_WARM", attributes: map[string]string{
			"regionCode": "us-east-1", "vaulttype": "BackupVault", "operation": "Storage",
			"storagetype": "Warm", "backup_service": "DDB",
		}, onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.10"}}},
		// A real secondary storage-tier variant (S3's "Tier Level 1") --
		// same backup_service/storagetype as S3_WARM but a distinct,
		// cheaper rate this project doesn't model. Must be excluded, not
		// silently overwrite S3_WARM's rate.
		bulkFixtureProduct{sku: "S3_WARM_TIER1", attributes: map[string]string{
			"regionCode": "us-east-1", "vaulttype": "BackupVault", "operation": "Storage",
			"storagetype": "Warm", "backup_service": "S3", "storagetier": "Tier Level 1",
		}, onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.035"}}},
		// A real LAGVault (Logically Air-Gapped Vault) SKU -- a genuinely
		// separate, newer vault type this project doesn't model
		// (aws_backup_vault maps to plain "BackupVault" only). Must be
		// excluded.
		bulkFixtureProduct{sku: "EBS_LAGV_WARM", attributes: map[string]string{
			"regionCode": "us-east-1", "vaulttype": "LAGVault", "operation": "Storage",
			"storagetype": "Warm", "backup_service": "EBS",
		}, onDemand: []fixtureDimension{{unit: "GB-Mo", beginRange: "0", endRange: "Inf", usd: "0.0575"}}},
	)
	bc := newTestBulkClient("AWSBackup", "us-east-1", f)
	ctx := context.Background()

	warm, err := backupVaultWarmStorageGBMonthlyPrices(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("backupVaultWarmStorageGBMonthlyPrices: %v", err)
	}
	if len(warm) != 2 {
		t.Fatalf("warm prices = %v, want exactly 2 entries (s3, dynamodb)", warm)
	}
	if warm["s3"] != 0.05 {
		t.Errorf(`warm["s3"] = %v, want 0.05 (must not pick up the Tier Level 1 variant)`, warm["s3"])
	}
	if warm["dynamodb"] != 0.10 {
		t.Errorf(`warm["dynamodb"] = %v, want 0.10`, warm["dynamodb"])
	}
	if _, ok := warm["ebs"]; ok {
		t.Error(`warm["ebs"] present -- LAGVault SKUs must not be picked up`)
	}

	cold, err := backupVaultColdStorageGBMonthlyPrices(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("backupVaultColdStorageGBMonthlyPrices: %v", err)
	}
	if len(cold) != 1 || cold["s3"] != 0.01 {
		t.Errorf("cold prices = %v, want exactly {s3: 0.01}", cold)
	}
}
