package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateDirectoryServicePerTypeSizeEdition is synthetic-fixture
// regression coverage for round 17's fix: every "directory_service"
// (aws_directory_service_directory) resource was previously priced at one
// flat "Microsoft AD"/"Standard" benchmark rate regardless of its real
// declared type/size/edition -- a benchmark that didn't even match
// Terraform's own real schema default (SimpleAD, not MicrosoftAD).
func TestHourlyRateDirectoryServicePerTypeSizeEdition(t *testing.T) {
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
      "directory_service_hourly": {
        "simplead|small": 0.05,
        "simplead|large": 0.15,
        "adconnector|large": 0.15,
        "microsoftad|standard": 0.06,
        "microsoftad|enterprise": 0.20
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

	// Real declared SimpleAD/Small must use its own real rate, not the old
	// flat "Microsoft AD"/"Standard" 0.06 benchmark.
	small, err := catalog.HourlyRate(model.Resource{
		Type: "directory_service", DirectoryServiceType: "SimpleAD", DirectoryServiceSize: "Small",
	})
	if err != nil {
		t.Fatalf("HourlyRate(SimpleAD/Small): %v", err)
	}
	if small != 0.05 {
		t.Errorf("HourlyRate(SimpleAD/Small) = %v, want 0.05", small)
	}

	// MicrosoftAD/Enterprise must use its own real rate, not Standard's.
	msEnterprise, err := catalog.HourlyRate(model.Resource{
		Type: "directory_service", DirectoryServiceType: "MicrosoftAD", DirectoryServiceEdition: "Enterprise",
	})
	if err != nil {
		t.Fatalf("HourlyRate(MicrosoftAD/Enterprise): %v", err)
	}
	if msEnterprise != 0.20 {
		t.Errorf("HourlyRate(MicrosoftAD/Enterprise) = %v, want 0.20 (must not cross-match Standard's 0.06)", msEnterprise)
	}

	// No type/size/edition declared at all -- must default to Terraform's
	// own real documented default (SimpleAD/Large), not error and not
	// silently pick Microsoft AD.
	defaulted, err := catalog.HourlyRate(model.Resource{Type: "directory_service"})
	if err != nil {
		t.Fatalf("HourlyRate(no attributes): %v", err)
	}
	if defaulted != 0.15 {
		t.Errorf("HourlyRate(no attributes) = %v, want 0.15 (Terraform's own real default: SimpleAD/Large)", defaulted)
	}

	// type=MicrosoftAD declared with no edition -- must default to
	// Terraform's own real documented default (Enterprise), not Standard.
	msDefaulted, err := catalog.HourlyRate(model.Resource{
		Type: "directory_service", DirectoryServiceType: "MicrosoftAD",
	})
	if err != nil {
		t.Fatalf("HourlyRate(MicrosoftAD, no edition): %v", err)
	}
	if msDefaulted != 0.20 {
		t.Errorf("HourlyRate(MicrosoftAD, no edition) = %v, want 0.20 (Terraform's own real default edition: Enterprise)", msDefaulted)
	}
}

// TestHourlyRateMQBrokerPerEngineAndDeploymentMode is synthetic-fixture
// regression coverage for round 17's fix: every "mq_broker" (aws_mq_broker)
// resource previously picked "whichever matching product for a given
// instance type was seen first" during catalog generation, an arbitrary
// choice between up to 4 real, separately-priced engine/deployment-mode
// combinations -- and the un-stripped "mq." prefix on Terraform's real
// host_instance_type values meant every broker was actually unpriced
// outright before this fix.
func TestHourlyRateMQBrokerPerEngineAndDeploymentMode(t *testing.T) {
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
      "mq_broker_hourly_by_engine": {
        "activemq|single-az": {"m5.large": 0.288},
        "activemq|multi-az": {"m5.large": 0.576},
        "rabbitmq|single-az": {"m5.large": 0.288},
        "rabbitmq|multi-az": {"m5.large": 0.864}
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

	// Terraform's real "mq." prefix must be stripped before lookup.
	rabbitMulti, err := catalog.HourlyRate(model.Resource{
		Type: "mq_broker", InstanceType: "mq.m5.large", MQEngineType: "RabbitMQ", MultiAZ: true,
	})
	if err != nil {
		t.Fatalf("HourlyRate(RabbitMQ Multi-AZ): %v", err)
	}
	if rabbitMulti != 0.864 {
		t.Errorf("HourlyRate(RabbitMQ Multi-AZ) = %v, want 0.864 (must not cross-match ActiveMQ's 0.576)", rabbitMulti)
	}

	activeSingle, err := catalog.HourlyRate(model.Resource{
		Type: "mq_broker", InstanceType: "mq.m5.large", MQEngineType: "ActiveMQ", MultiAZ: false,
	})
	if err != nil {
		t.Fatalf("HourlyRate(ActiveMQ Single-AZ): %v", err)
	}
	if activeSingle != 0.288 {
		t.Errorf("HourlyRate(ActiveMQ Single-AZ) = %v, want 0.288", activeSingle)
	}

	// A missing engine_type (should never happen for a valid plan -- it's a
	// required Terraform argument -- but defends against partial/raw state
	// input) must error rather than silently guess an engine.
	if _, err := catalog.HourlyRate(model.Resource{Type: "mq_broker", InstanceType: "mq.m5.large"}); err == nil {
		t.Errorf("HourlyRate(no engine_type) = nil error, want an error rather than a guessed engine")
	}
}

// TestHourlyRateDocDBNeptuneClusterStorageType is synthetic-fixture
// regression coverage for round 17's fix: docdb_cluster_instance/
// neptune_cluster_instance were previously priced at the Standard storage
// basis regardless of their owning cluster's real declared storage_type.
// ClusterStorageType == "iopt1" (cross-referenced by pkg/parser) must now
// pick the real, separate I/O-Optimized rate.
func TestHourlyRateDocDBNeptuneClusterStorageType(t *testing.T) {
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
      "docdb_instance_hourly": {"db.r5.large": 0.277},
      "docdb_instance_hourly_io_optimized": {"db.r5.large": 0.3047},
      "neptune_instance_hourly": {"db.r5.large": 0.348},
      "neptune_instance_hourly_io_optimized": {"db.r5.large": 0.3828}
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

	docdbStandard, err := catalog.HourlyRate(model.Resource{Type: "docdb_cluster_instance", InstanceType: "db.r5.large"})
	if err != nil {
		t.Fatalf("HourlyRate(docdb standard): %v", err)
	}
	if docdbStandard != 0.277 {
		t.Errorf("HourlyRate(docdb standard) = %v, want 0.277 (no ClusterStorageType set -- must stay on the Standard basis)", docdbStandard)
	}

	docdbIOOpt, err := catalog.HourlyRate(model.Resource{Type: "docdb_cluster_instance", InstanceType: "db.r5.large", ClusterStorageType: "iopt1"})
	if err != nil {
		t.Fatalf("HourlyRate(docdb iopt1): %v", err)
	}
	if docdbIOOpt != 0.3047 {
		t.Errorf("HourlyRate(docdb iopt1) = %v, want 0.3047 (must not cross-match the Standard basis's 0.277)", docdbIOOpt)
	}

	neptuneIOOpt, err := catalog.HourlyRate(model.Resource{Type: "neptune_cluster_instance", InstanceType: "db.r5.large", ClusterStorageType: "iopt1"})
	if err != nil {
		t.Fatalf("HourlyRate(neptune iopt1): %v", err)
	}
	if neptuneIOOpt != 0.3828 {
		t.Errorf("HourlyRate(neptune iopt1) = %v, want 0.3828 (must not cross-match the Standard basis's 0.348)", neptuneIOOpt)
	}
}
