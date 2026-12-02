package cost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func round13CatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {
        "eks_cluster": 0.10,
        "eks_extended_support": 0.50,
        "eks_capability_ack": 0.005,
        "eks_capability_kro": 0.005,
        "eks_capability_argocd": 0.03
      },
      "os_hourly_multiplier": {"linux": 1},
      "usage_based_per_unit_rates": {
        "lambda_snapstart_cached": 0.0000015046,
        "dynamodb_table_streams": 0.0000002,
        "cloudfront_origin_shield": 0.00000075,
        "s3_replication_rtc": 0.015
      },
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

// TestHourlyRateEKSCapabilityRatesByType confirms eks_capability's
// CapabilityType (ACK/KRO/ARGOCD) selects the right one of three distinct
// real flat per-capability-hour rates.
func TestHourlyRateEKSCapabilityRatesByType(t *testing.T) {
	catalog := round13CatalogFixture(t)

	cases := []struct {
		capType string
		want    float64
	}{
		{"ACK", 0.005},
		{"KRO", 0.005},
		{"ARGOCD", 0.03},
	}
	for _, tc := range cases {
		rate, err := catalog.HourlyRate(model.Resource{Type: "eks_capability", CapabilityType: tc.capType})
		if err != nil {
			t.Fatalf("HourlyRate(%s): %v", tc.capType, err)
		}
		if rate != tc.want {
			t.Errorf("HourlyRate(%s) = %v, want %v", tc.capType, rate, tc.want)
		}
	}
}

// TestHourlyRateEKSCapabilityUnknownTypeIsUnpriced confirms an unresolved
// capability type errors instead of silently pricing at $0 or guessing one
// of the three real rates.
func TestHourlyRateEKSCapabilityUnknownTypeIsUnpriced(t *testing.T) {
	catalog := round13CatalogFixture(t)
	if _, err := catalog.HourlyRate(model.Resource{Type: "eks_capability", CapabilityType: ""}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("HourlyRate error = %v, want ErrUnpriced", err)
	}
}

// TestHourlyRateEKSExtendedSupportOnlyWhenExplicitlyDeclared confirms the
// Extended Support surcharge is additive on top of the base eks_cluster
// rate only when upgrade_policy.support_type is explicitly "EXTENDED", and
// absent for "STANDARD" or unset.
func TestHourlyRateEKSExtendedSupportOnlyWhenExplicitlyDeclared(t *testing.T) {
	catalog := round13CatalogFixture(t)

	extended, err := catalog.HourlyRate(model.Resource{Type: "eks_cluster", EKSUpgradePolicySupportType: "EXTENDED"})
	if err != nil {
		t.Fatalf("HourlyRate(EXTENDED): %v", err)
	}
	if want := 0.10 + 0.50; extended != want {
		t.Errorf("HourlyRate(EXTENDED) = %v, want %v (base + surcharge)", extended, want)
	}

	standard, err := catalog.HourlyRate(model.Resource{Type: "eks_cluster", EKSUpgradePolicySupportType: "STANDARD"})
	if err != nil {
		t.Fatalf("HourlyRate(STANDARD): %v", err)
	}
	if standard != 0.10 {
		t.Errorf("HourlyRate(STANDARD) = %v, want 0.10 (no surcharge)", standard)
	}

	unset, err := catalog.HourlyRate(model.Resource{Type: "eks_cluster"})
	if err != nil {
		t.Fatalf("HourlyRate(unset): %v", err)
	}
	if unset != 0.10 {
		t.Errorf("HourlyRate(unset) = %v, want 0.10 (no surcharge)", unset)
	}
}

// TestHourlyRateLambdaSnapStartCachedUsesRealMemory confirms the SnapStart
// Cached-tier GB-second surcharge only applies when apply_on is
// "PublishedVersions", and scales with the function's own real
// LambdaMemoryMB rather than an assumed baseline.
func TestHourlyRateLambdaSnapStartCachedUsesRealMemory(t *testing.T) {
	catalog := round13CatalogFixture(t)

	withSnapStart, err := catalog.HourlyRate(model.Resource{
		Type: "lambda_function", LambdaMemoryMB: 2048, LambdaSnapStartApplyOn: "PublishedVersions",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	memoryGB := 2048.0 / 1024.0
	want := memoryGB * 3600.0 * 0.0000015046
	if diff := withSnapStart - want; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("HourlyRate(SnapStart) = %v, want %v", withSnapStart, want)
	}

	withoutSnapStart, err := catalog.HourlyRate(model.Resource{Type: "lambda_function", LambdaMemoryMB: 2048})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if withoutSnapStart != 0 {
		t.Errorf("HourlyRate(no SnapStart) = %v, want 0", withoutSnapStart)
	}
}

// TestHourlyRateDynamoDBStreamsAppliesFreeTier confirms the Streams
// read-request-unit surcharge only bills the amount above the real
// 2.5M/month free tier, and only when stream_enabled is true.
func TestHourlyRateDynamoDBStreamsAppliesFreeTier(t *testing.T) {
	catalog := round13CatalogFixture(t)

	underFreeTier, err := catalog.HourlyRate(model.Resource{
		Type: "dynamodb_table", DynamoDBStreamEnabled: true, DynamoDBStreamReadRequestUnits: 1_000_000,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if underFreeTier != 0 {
		t.Errorf("HourlyRate(under free tier) = %v, want 0", underFreeTier)
	}

	overFreeTier, err := catalog.HourlyRate(model.Resource{
		Type: "dynamodb_table", DynamoDBStreamEnabled: true, DynamoDBStreamReadRequestUnits: 3_500_000,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(1_000_000 * 0.0000002)
	if diff := overFreeTier - want; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("HourlyRate(over free tier) = %v, want %v", overFreeTier, want)
	}

	notEnabled, err := catalog.HourlyRate(model.Resource{
		Type: "dynamodb_table", DynamoDBStreamReadRequestUnits: 3_500_000,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if notEnabled != 0 {
		t.Errorf("HourlyRate(stream_enabled=false) = %v, want 0 (no surcharge even with usage set)", notEnabled)
	}
}

// TestHourlyRateCloudFrontOriginShieldRequiresEnabledAndUsage confirms the
// Origin Shield per-request surcharge only applies with both the real
// declared origin_shield.enabled AND a --usage-file request-count override.
func TestHourlyRateCloudFrontOriginShieldRequiresEnabledAndUsage(t *testing.T) {
	catalog := round13CatalogFixture(t)

	priced, err := catalog.HourlyRate(model.Resource{
		Type: "cloudfront_distribution", CloudFrontOriginShieldEnabled: true, CloudFrontOriginShieldRequests: 1_000_000,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(1_000_000 * 0.00000075)
	if diff := priced - want; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("HourlyRate(enabled+usage) = %v, want %v", priced, want)
	}

	noUsage, err := catalog.HourlyRate(model.Resource{Type: "cloudfront_distribution", CloudFrontOriginShieldEnabled: true})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if noUsage != 0 {
		t.Errorf("HourlyRate(enabled, no usage) = %v, want 0", noUsage)
	}

	notEnabled, err := catalog.HourlyRate(model.Resource{Type: "cloudfront_distribution", CloudFrontOriginShieldRequests: 1_000_000})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if notEnabled != 0 {
		t.Errorf("HourlyRate(usage, not enabled) = %v, want 0", notEnabled)
	}
}

// TestHourlyRateS3ReplicationRTCRequiresEnabledAndUsage confirms the RTC
// $/GB surcharge only applies with both real declared RTC enablement AND a
// --usage-file replicated-GB override, and that plain (non-RTC)
// replication stays unpriced (deliberate scope-down, see
// model.Resource.S3ReplicationEnabled's doc comment).
func TestHourlyRateS3ReplicationRTCRequiresEnabledAndUsage(t *testing.T) {
	catalog := round13CatalogFixture(t)

	priced, err := catalog.HourlyRate(model.Resource{
		Type: "s3_bucket_replication", S3ReplicationEnabled: true, S3ReplicationTimeControlEnabled: true, S3ReplicatedGB: 500,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := monthlyToHourly(500 * 0.015)
	if diff := priced - want; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("HourlyRate(RTC+usage) = %v, want %v", priced, want)
	}

	plainReplicationOnly, err := catalog.HourlyRate(model.Resource{
		Type: "s3_bucket_replication", S3ReplicationEnabled: true, S3ReplicatedGB: 500,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if plainReplicationOnly != 0 {
		t.Errorf("HourlyRate(plain replication, no RTC) = %v, want 0 (deliberately unpriced)", plainReplicationOnly)
	}
}

// TestHourlyRateGuardDutyDetectorFeatureIsFree confirms the new
// informational-only guardduty_detector_feature resource type prices at a
// real $0 (never guessed) -- its cost signal is the separate
// pkg/finops.ruleGuardDutyProtectionPlanUncosted informational finding, not
// a dollar figure here.
func TestHourlyRateGuardDutyDetectorFeatureIsFree(t *testing.T) {
	catalog := round13CatalogFixture(t)
	rate, err := catalog.HourlyRate(model.Resource{
		Type: "guardduty_detector_feature", GuardDutyFeatureName: "EKS_RUNTIME_MONITORING", GuardDutyFeatureStatus: "ENABLED",
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if rate != 0 {
		t.Errorf("HourlyRate = %v, want 0", rate)
	}
}
