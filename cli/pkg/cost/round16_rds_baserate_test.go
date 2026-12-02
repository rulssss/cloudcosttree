package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateRDSPerEngineBaseRate is synthetic-fixture regression
// coverage for round 16's fix to a bug found during round 15: every "rds"
// (aws_db_instance) resource's BASE compute rate, not just its Multi-AZ
// premium, was priced against MySQL's rate regardless of its real declared
// engine. PostgreSQL/SQL Server Enterprise now use their own real rate when
// Engine/LicenseModel match an entry in RDSInstanceHourlyByEngine; MySQL and
// any unmatched engine (or a resource missing the field entirely) still
// falls back to the flat MySQL-benchmarked table unchanged.
func TestHourlyRateRDSPerEngineBaseRate(t *testing.T) {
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
      "rds_instance_hourly": {"db.t3.medium": 0.068},
      "rds_reserved_1yr_no_upfront_hourly": {"db.t3.medium": 0.045},
      "rds_instance_hourly_by_engine": {
        "postgres|": {"db.t3.medium": 0.072},
        "sql server|license included": {"db.t3.medium": 0.166}
      },
      "rds_reserved_hourly_by_engine": {
        "postgres|": {"db.t3.medium": 0.048},
        "sql server|license included": {"db.t3.medium": 0.110}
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

	// "postgres" is Terraform's real aws_db_instance.engine value for
	// PostgreSQL (confirmed against the TF provider's schema in round 15) --
	// model.RDSEngineLicenseKey("postgres", "") normalizes to "postgres|",
	// matching the fixture key above.
	postgresHourly, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.t3.medium", Engine: "postgres", LicenseModel: "",
	})
	if err != nil {
		t.Fatalf("HourlyRate(postgres): %v", err)
	}
	if postgresHourly != 0.072 {
		t.Errorf("HourlyRate(postgres) = %v, want 0.072 (must use the per-engine rate, not MySQL's 0.068)", postgresHourly)
	}

	sqlServerHourly, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.t3.medium", Engine: "sql server", LicenseModel: "license included",
	})
	if err != nil {
		t.Fatalf("HourlyRate(sqlserver): %v", err)
	}
	if sqlServerHourly != 0.166 {
		t.Errorf("HourlyRate(sqlserver) = %v, want 0.166 (must use the per-engine rate, not MySQL's 0.068)", sqlServerHourly)
	}

	// MySQL itself (no entry in the by-engine table) must keep using the
	// flat table unchanged.
	mysqlHourly, err := catalog.HourlyRate(model.Resource{
		Type: "rds", InstanceType: "db.t3.medium", Engine: "mysql", LicenseModel: "",
	})
	if err != nil {
		t.Fatalf("HourlyRate(mysql): %v", err)
	}
	if mysqlHourly != 0.068 {
		t.Errorf("HourlyRate(mysql) = %v, want unchanged 0.068", mysqlHourly)
	}

	// An "rds" resource with no Engine set at all (e.g. CloudFormation/
	// Pulumi input that doesn't populate it) must fall back gracefully, not
	// error.
	noEngineHourly, err := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.t3.medium"})
	if err != nil {
		t.Fatalf("HourlyRate(no engine): %v", err)
	}
	if noEngineHourly != 0.068 {
		t.Errorf("HourlyRate(no engine) = %v, want fallback 0.068", noEngineHourly)
	}

	// rds_cluster_instance (Aurora) must NEVER consult the per-engine table
	// even if Engine happens to be set to something -- Aurora's real
	// databaseEngine values ("Aurora MySQL"/"Aurora PostgreSQL") are
	// deliberately absent from RDSInstanceHourlyByEngine.
	auroraHourly, err := catalog.HourlyRate(model.Resource{
		Type: "rds_cluster_instance", InstanceType: "db.t3.medium", Engine: "postgresql",
	})
	if err != nil {
		t.Fatalf("HourlyRate(aurora): %v", err)
	}
	if auroraHourly != 0.068 {
		t.Errorf("HourlyRate(aurora) = %v, want unchanged 0.068 (must never consult the per-engine RDS table)", auroraHourly)
	}
}

// TestReservedSavingsHourlyRDSPerEngineBaseRate confirms ReservedSavingsHourly
// compares a non-MySQL engine's own real on-demand and reserved rates
// against each other, not a mismatched MySQL baseline on one or both sides.
func TestReservedSavingsHourlyRDSPerEngineBaseRate(t *testing.T) {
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
      "rds_instance_hourly": {"db.t3.medium": 0.068},
      "rds_reserved_1yr_no_upfront_hourly": {"db.t3.medium": 0.045},
      "rds_instance_hourly_by_engine": {
        "sql server|license included": {"db.t3.medium": 0.166}
      },
      "rds_reserved_hourly_by_engine": {
        "sql server|license included": {"db.t3.medium": 0.110}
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

	savings, ok := catalog.ReservedSavingsHourly(model.Resource{
		Type: "rds", InstanceType: "db.t3.medium", Engine: "sql server", LicenseModel: "license included",
	})
	if !ok {
		t.Fatalf("ReservedSavingsHourly: ok = false, want true")
	}
	want := 0.166 - 0.110
	if diff := savings - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("savings = %v, want %v (0.166 on-demand - 0.110 reserved, both SQL Server's own real rates)", savings, want)
	}
}
