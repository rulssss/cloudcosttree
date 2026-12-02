package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func round15CatalogFixture(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08, "gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "rds_instance_hourly": {"db.r5.large": 1.00},
      "resource_hourly": {"ec2": 0.0104},
      "multi_az_multiplier": 2.0,
      "rds_multi_az_multiplier_by_engine": {
        "sqlserver-ee|license-included": 1.317
      },
      "usage_based_per_unit_rates": {
        "step_functions": 0.000025,
        "step_functions_express": 0.000001,
        "cloudwatch_log_group": 0.50,
        "cloudwatch_log_group_storage": 0.03,
        "cloudwatch_log_group_ia": 0.25,
        "cloudwatch_log_group_ia_storage": 0.018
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
	return catalog
}

// TestHourlyRateRDSMultiAZUsesPerEngineMultiplierWhenPresent is synthetic-
// fixture regression coverage for round 15: an "rds" resource whose
// Engine+LicenseModel match a populated multiAZMultiplierByEngine entry
// uses that real per-engine ratio instead of the flat global multiplier
// every engine used to get regardless of its real SQL Server/Oracle
// edition.
func TestHourlyRateRDSMultiAZUsesPerEngineMultiplierWhenPresent(t *testing.T) {
	catalog := round15CatalogFixture(t)

	singleAZ, err := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.r5.large"})
	if err != nil {
		t.Fatalf("HourlyRate(Single-AZ): %v", err)
	}

	matched, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.r5.large", MultiAZ: true,
		Engine: "sqlserver-ee", LicenseModel: "license-included",
	})
	if err != nil {
		t.Fatalf("HourlyRate(SQL Server Enterprise Multi-AZ): %v", err)
	}
	want := singleAZ * 1.317
	if diff := matched - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("matched rate = %v, want %v (1.317x per-engine multiplier, not the flat 2.0x global one)", matched, want)
	}
}

// TestHourlyRateRDSMultiAZFallsBackToGlobalMultiplierWhenNoEngineMatch
// confirms an "rds" resource with no matching per-engine entry (e.g. plain
// MySQL, which round 15's research confirmed already matches the global
// benchmark) falls back to the existing flat multiAZMultiplier unchanged —
// and that "rds_cluster" (Aurora) always uses the flat fallback too, since
// it has no SQL Server/Oracle edition concept for the per-engine table to
// apply to.
func TestHourlyRateRDSMultiAZFallsBackToGlobalMultiplierWhenNoEngineMatch(t *testing.T) {
	catalog := round15CatalogFixture(t)

	singleAZ, err := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.r5.large"})
	if err != nil {
		t.Fatalf("HourlyRate(Single-AZ): %v", err)
	}

	mysql, err := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.r5.large", MultiAZ: true, Engine: "mysql"})
	if err != nil {
		t.Fatalf("HourlyRate(MySQL Multi-AZ): %v", err)
	}
	want := singleAZ * 2.0
	if diff := mysql - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("mysql rate = %v, want %v (falls back to the flat 2.0x global multiplier)", mysql, want)
	}

	// Same Engine/LicenseModel that matched a per-engine entry for "rds"
	// above must NOT apply to "rds_cluster" (Aurora has no SQL Server/
	// Oracle edition concept) -- exercised directly against the helper
	// method since rds_cluster's own HourlyRate compute path is always 0
	// regardless of any multiplier (Aurora's real per-node cost lives on
	// the sibling rds_cluster_instance resource, not this one), which would
	// make a HourlyRate-level assertion vacuous.
	if got := catalog.rdsMultiAZMultiplierFor(model.Resource{
		Type: "rds_cluster", Engine: "sqlserver-ee", LicenseModel: "license-included",
	}); got != 2.0 {
		t.Errorf("rds_cluster multiplier = %v, want 2.0 (flat fallback, must not consult the per-engine table)", got)
	}
}

// TestUsageBasedMonthlyStepFunctionsStandardVsExpress is synthetic-fixture
// regression coverage for round 15: aws_sfn_state_machine was previously
// completely unrecognized. Standard workflows price per state transition;
// Express workflows redirect to the separate, cheaper per-request rate.
func TestUsageBasedMonthlyStepFunctionsStandardVsExpress(t *testing.T) {
	catalog := round15CatalogFixture(t)

	standard := model.Resource{Type: "step_functions", MonthlyUsageQuantity: 1_000_000}
	monthly, ok := catalog.UsageBasedMonthly(standard)
	if !ok {
		t.Fatalf("UsageBasedMonthly(Standard) ok = false, want true")
	}
	if want := 1_000_000 * 0.000025; monthly != want {
		t.Errorf("Standard monthly = %v, want %v", monthly, want)
	}

	express := model.Resource{Type: "step_functions", StepFunctionsType: "EXPRESS", MonthlyUsageQuantity: 1_000_000}
	monthly, ok = catalog.UsageBasedMonthly(express)
	if !ok {
		t.Fatalf("UsageBasedMonthly(Express) ok = false, want true")
	}
	if want := 1_000_000 * 0.000001; monthly != want {
		t.Errorf("Express monthly = %v, want %v (must use the cheaper per-request rate, not Standard's per-transition rate)", monthly, want)
	}

	unpriced := model.Resource{Type: "step_functions"}
	if _, ok := catalog.UsageBasedMonthly(unpriced); ok {
		t.Errorf("UsageBasedMonthly(no usage quantity) ok = true, want false (100%% usage-metered, no flat-rate fallback)")
	}
}

// TestUsageBasedMonthlyCloudWatchLogGroupIngestAndStorage is synthetic-
// fixture regression coverage for round 15: aws_cloudwatch_log_group was
// previously completely unrecognized. Ingestion is required to price at
// all; storage is purely additive and optional (--with-usage only);
// CloudWatchLogGroupClass redirects both to the cheaper Infrequent Access
// rate pair.
func TestUsageBasedMonthlyCloudWatchLogGroupIngestAndStorage(t *testing.T) {
	catalog := round15CatalogFixture(t)

	ingestOnly := model.Resource{Type: "cloudwatch_log_group", MonthlyUsageQuantity: 100}
	monthly, ok := catalog.UsageBasedMonthly(ingestOnly)
	if !ok {
		t.Fatalf("UsageBasedMonthly(ingest only) ok = false, want true")
	}
	if want := 100 * 0.50; monthly != want {
		t.Errorf("ingest-only monthly = %v, want %v", monthly, want)
	}

	withStorage := model.Resource{Type: "cloudwatch_log_group", MonthlyUsageQuantity: 100, CloudWatchLogGroupStorageGB: 500}
	monthly, ok = catalog.UsageBasedMonthly(withStorage)
	if !ok {
		t.Fatalf("UsageBasedMonthly(ingest+storage) ok = false, want true")
	}
	if want := 100*0.50 + 500*0.03; monthly != want {
		t.Errorf("ingest+storage monthly = %v, want %v (storage purely additive)", monthly, want)
	}

	ia := model.Resource{Type: "cloudwatch_log_group", CloudWatchLogGroupClass: "INFREQUENT_ACCESS", MonthlyUsageQuantity: 100, CloudWatchLogGroupStorageGB: 500}
	monthly, ok = catalog.UsageBasedMonthly(ia)
	if !ok {
		t.Fatalf("UsageBasedMonthly(IA) ok = false, want true")
	}
	if want := 100*0.25 + 500*0.018; monthly != want {
		t.Errorf("IA monthly = %v, want %v (must use the cheaper Infrequent Access rate pair)", monthly, want)
	}

	unpriced := model.Resource{Type: "cloudwatch_log_group"}
	if _, ok := catalog.UsageBasedMonthly(unpriced); ok {
		t.Errorf("UsageBasedMonthly(no usage quantity) ok = true, want false (100%% usage-metered, no flat-rate fallback)")
	}
}
