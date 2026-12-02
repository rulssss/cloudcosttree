package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateDAXNodeTypePrefixStripped is synthetic-fixture regression
// coverage for round 18's fix: every "dax_cluster" (aws_dax_cluster)
// resource was previously priced against daxNodeHourly using its real,
// "dax."-prefixed node_type value unstripped, but the bulk file's own
// "instanceType" attribute this catalog's map is keyed by never carries
// that prefix -- so the lookup key never matched any map key and every
// real DAX cluster was silently unpriced outright, the same class of bug
// round 17 found and fixed for mq_broker's "mq." prefix.
func TestHourlyRateDAXNodeTypePrefixStripped(t *testing.T) {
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
      "dax_node_hourly": {"r4.large": 0.269, "t3.small": 0.04}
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

	// Terraform/CloudFormation/Pulumi's real "dax."-prefixed node_type must
	// be stripped before lookup against the un-prefixed bulk-file map key.
	price, err := catalog.HourlyRate(model.Resource{Type: "dax_cluster", InstanceType: "dax.r4.large"})
	if err != nil {
		t.Fatalf("HourlyRate(dax.r4.large): %v", err)
	}
	if price != 0.269 {
		t.Errorf("HourlyRate(dax.r4.large) = %v, want 0.269", price)
	}

	price, err = catalog.HourlyRate(model.Resource{Type: "dax_cluster", InstanceType: "dax.t3.small"})
	if err != nil {
		t.Fatalf("HourlyRate(dax.t3.small): %v", err)
	}
	if price != 0.04 {
		t.Errorf("HourlyRate(dax.t3.small) = %v, want 0.04", price)
	}

	// An unknown node type must still error rather than silently match.
	if _, err := catalog.HourlyRate(model.Resource{Type: "dax_cluster", InstanceType: "dax.r5.24xlarge"}); err == nil {
		t.Errorf("HourlyRate(unknown node type) = nil error, want an error")
	}
}

// TestHourlyRateLightsailWindowsBundlePricing is synthetic-fixture
// regression coverage for round 18's fix: "lightsail_instance"
// (aws_lightsail_instance) was previously always priced at the Linux/Unix
// rate for its bundle_id regardless of its real declared blueprint_id --
// a Windows blueprint bills the identical bundle_id tier at a real,
// separate, materially pricier rate (confirmed against the real bulk
// offer file: ~90% pricier at the same memory size in us-east-1), and
// blueprint_id was never even read before this fix.
func TestHourlyRateLightsailWindowsBundlePricing(t *testing.T) {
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
      "lightsail_bundle_monthly": {"nano": 4.90, "micro": 8.03},
      "lightsail_windows_bundle_monthly": {"nano": 9.32, "micro": 13.73}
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

	// No OS set (a Linux blueprint, or blueprint_id not parsed) keeps the
	// existing Linux/Unix rate.
	linuxHourly, err := catalog.HourlyRate(model.Resource{Type: "lightsail_instance", InstanceType: "nano_3_0"})
	if err != nil {
		t.Fatalf("HourlyRate(nano, Linux): %v", err)
	}
	wantLinux := monthlyToHourly(4.90)
	if linuxHourly != wantLinux {
		t.Errorf("HourlyRate(nano, Linux) = %v, want %v", linuxHourly, wantLinux)
	}

	// OS="windows" (derived from a real "windows_server_2022"-style
	// blueprint_id at parse time) must use the separate, pricier Windows
	// rate for the same bundle tier, not silently reuse Linux's.
	windowsHourly, err := catalog.HourlyRate(model.Resource{Type: "lightsail_instance", InstanceType: "nano_3_0", OS: "windows"})
	if err != nil {
		t.Fatalf("HourlyRate(nano, Windows): %v", err)
	}
	wantWindows := monthlyToHourly(9.32)
	if windowsHourly != wantWindows {
		t.Errorf("HourlyRate(nano, Windows) = %v, want %v (must not cross-match Linux's %v)", windowsHourly, wantWindows, wantLinux)
	}
	if windowsHourly == linuxHourly {
		t.Errorf("HourlyRate(nano, Windows) == HourlyRate(nano, Linux) (%v) -- Windows bundle must be priced separately", linuxHourly)
	}
}
