package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateRDSCustom is synthetic-fixture regression coverage for
// round 26's fix: aws_db_instance's "custom-*" engine family (RDS Custom,
// e.g. "custom-oracle-ee") never matched rds_instance_hourly_by_engine's
// keys (all model.RDSEngineLicenseKey(engine, licenseModel), none starting
// with "custom-"), so it silently fell all the way through to the flat,
// MySQL-only rds_instance_hourly table — a confident wrong price, not
// merely unpriced. Fixture rates below are the real, curl'd bulk offer file
// values confirmed this session (us-east-1, service AmazonRDS,
// deploymentModel=="Custom"): db.r5.16xlarge Oracle EE (BYOL) Custom =
// $8.947/hr vs the identical standard (non-Custom) instance's $7.456/hr —
// db.r5.large Oracle EE (BYOL) Custom = $0.280/hr vs standard $0.233/hr.
func TestHourlyRateRDSCustom(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp2": 0.10},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "resource_hourly": {"rds": 0.068},
      "rds_instance_hourly": {"db.r5.large": 0.068, "db.r5.16xlarge": 0.068, "db.m6i.metal": 0.068},
      "rds_instance_hourly_by_engine": {
        "oracle-ee|bring-your-own-license": {"db.r5.large": 0.233, "db.r5.16xlarge": 7.456}
      },
      "rds_custom_instance_hourly": {
        "custom-oracle-ee": {"db.r5.large": 0.280, "db.r5.16xlarge": 8.947},
        "custom-oracle-ee-cdb": {"db.r5.large": 0.280, "db.r5.16xlarge": 8.947},
        "custom-sqlserver-se": {"db.r5.xlarge": 1.7632}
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

	// Basic pricing: a real "custom-oracle-ee" engine must use RDS Custom's
	// own real rate, not the standard Oracle EE BYOL rate and not MySQL's
	// flat fallback.
	customHourly, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.r5.16xlarge", Engine: "custom-oracle-ee", LicenseModel: "bring-your-own-license",
	})
	if err != nil {
		t.Fatalf("HourlyRate(custom-oracle-ee): %v", err)
	}
	if customHourly != 8.947 {
		t.Errorf("HourlyRate(custom-oracle-ee) = %v, want 8.947 (RDS Custom's own real rate)", customHourly)
	}

	// "-cdb" (CDB/multitenant) variant must price identically -- confirmed
	// no separate CDB SKU exists in the real bulk data.
	cdbHourly, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.r5.16xlarge", Engine: "custom-oracle-ee-cdb", LicenseModel: "bring-your-own-license",
	})
	if err != nil {
		t.Fatalf("HourlyRate(custom-oracle-ee-cdb): %v", err)
	}
	if cdbHourly != 8.947 {
		t.Errorf("HourlyRate(custom-oracle-ee-cdb) = %v, want 8.947 (same real rate as non-CDB)", cdbHourly)
	}

	// A second instance class + a second engine (SQL Server Custom) to
	// confirm this isn't a one-off match.
	sqlServerCustom, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.r5.xlarge", Engine: "custom-sqlserver-se", LicenseModel: "license-included",
	})
	if err != nil {
		t.Fatalf("HourlyRate(custom-sqlserver-se): %v", err)
	}
	if sqlServerCustom != 1.7632 {
		t.Errorf("HourlyRate(custom-sqlserver-se) = %v, want 1.7632", sqlServerCustom)
	}

	// Reliability under Terraform's real Optional+Computed license_model
	// attribute: a "custom-*" engine must resolve to its real Custom rate
	// even when license_model is left empty (unresolved pre-apply) --
	// custom engines are keyed by engine string alone specifically so this
	// doesn't depend on license_model matching.
	noLicense, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.r5.16xlarge", Engine: "custom-oracle-ee", LicenseModel: "",
	})
	if err != nil {
		t.Fatalf("HourlyRate(custom-oracle-ee, no license_model): %v", err)
	}
	if noLicense != 8.947 {
		t.Errorf("HourlyRate(custom-oracle-ee, no license_model) = %v, want 8.947 (must not depend on license_model)", noLicense)
	}

	// Pre-fix silent-wrong-price regression: before this round, "custom-*"
	// never matched rds_instance_hourly_by_engine at all, so it silently
	// fell through to the flat MySQL-only rds_instance_hourly table
	// (0.068 in this fixture) -- a confident wrong price. Confirm the fixed
	// price is neither that flat fallback nor the plain (non-Custom) Oracle
	// EE BYOL rate (0.233/7.456), but RDS Custom's own real, higher rate.
	regressionLarge, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.r5.large", Engine: "custom-oracle-ee", LicenseModel: "bring-your-own-license",
	})
	if err != nil {
		t.Fatalf("HourlyRate(custom-oracle-ee, db.r5.large): %v", err)
	}
	const flatMySQLFallback = 0.068
	const standardNonCustomRate = 0.233
	if regressionLarge == flatMySQLFallback {
		t.Errorf("HourlyRate(custom-oracle-ee, db.r5.large) = %v, silently fell back to the flat MySQL-only rate (the bug this round fixes)", regressionLarge)
	}
	if regressionLarge == standardNonCustomRate {
		t.Errorf("HourlyRate(custom-oracle-ee, db.r5.large) = %v, matched the standard non-Custom Oracle EE rate instead of RDS Custom's own real, higher rate", regressionLarge)
	}
	if regressionLarge != 0.280 {
		t.Errorf("HourlyRate(custom-oracle-ee, db.r5.large) = %v, want 0.280 (RDS Custom's own real rate)", regressionLarge)
	}

	// An RDS Custom instance class this round's curated combo table doesn't
	// cover must still fall back to the flat rds_instance_hourly table
	// (same non-regression posture every other combo already has), not
	// error.
	uncovered, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.m6i.metal", Engine: "custom-oracle-ee", LicenseModel: "bring-your-own-license",
	})
	if err != nil {
		t.Fatalf("HourlyRate(custom-oracle-ee, uncovered class): %v", err)
	}
	if uncovered != flatMySQLFallback {
		t.Errorf("HourlyRate(custom-oracle-ee, uncovered class) = %v, want fallback %v", uncovered, flatMySQLFallback)
	}

	// A plain, non-Custom Oracle EE engine must be completely unaffected --
	// still resolves to its own real per-engine rate, not RDS Custom's.
	standard, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.r5.16xlarge", Engine: "oracle-ee", LicenseModel: "bring-your-own-license",
	})
	if err != nil {
		t.Fatalf("HourlyRate(oracle-ee): %v", err)
	}
	if standard != 7.456 {
		t.Errorf("HourlyRate(oracle-ee) = %v, want unchanged 7.456 (must not be affected by the Custom fix)", standard)
	}
}
