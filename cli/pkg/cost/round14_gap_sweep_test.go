package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func round14CatalogFixture(t *testing.T) *PriceCatalog {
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
      "elastic_ips_price_monthly": 3.65,
      "resource_hourly": {
        "waf_web_acl": 0.006849315068493151,
        "waf_web_acl_rule": 0.0013698630136986301,
        "transit_gateway_connect": 0.05,
        "transit_gateway_peering": 0.05
      },
      "usage_based_per_unit_rates": {
        "rds_cluster_storage": 0.10,
        "rds_cluster_storage_iopt1": 0.225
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

// TestHourlyRateEC2PublicIPv4Surcharge is synthetic-fixture regression
// coverage for round 14: an EC2 instance with a real declared
// associate_public_ip_address adds the same real per-hour public-IPv4
// charge AWS has billed since Feb 2024 (already applied to "eip"
// resources) — previously never applied to "ec2" at all.
func TestHourlyRateEC2PublicIPv4Surcharge(t *testing.T) {
	catalog := round14CatalogFixture(t)

	base, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "t3.micro"})
	if err != nil {
		t.Fatalf("HourlyRate(no public IP): %v", err)
	}

	withIP, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "t3.micro", PublicIPv4: true})
	if err != nil {
		t.Fatalf("HourlyRate(public IP): %v", err)
	}

	want := base + monthlyToHourly(3.65)
	if diff := withIP - want; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("withIP rate = %v, want %v (base + public IPv4 surcharge)", withIP, want)
	}
	if withIP <= base {
		t.Errorf("withIP rate = %v, want strictly greater than base rate %v", withIP, base)
	}
}

// TestHourlyRateWAFWebACLRuleSurcharge is synthetic-fixture regression
// coverage for round 14: each real declared WAF rule adds its own separate
// $1/mo AWS surcharge on top of the flat per-Web-ACL fee, same "stack
// per-unit surcharges on a flat base" mechanism as
// TestHourlyRateRoute53HealthCheckOptionalFeaturesStack above.
func TestHourlyRateWAFWebACLRuleSurcharge(t *testing.T) {
	catalog := round14CatalogFixture(t)

	baseRate, err := catalog.HourlyRate(model.Resource{Type: "waf_web_acl"})
	if err != nil {
		t.Fatalf("HourlyRate(no rules): %v", err)
	}
	if diff := baseRate - 0.006849315068493151; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("base rate = %v, want 0.006849315068493151 (no rule surcharge)", baseRate)
	}

	threeRuleRate, err := catalog.HourlyRate(model.Resource{Type: "waf_web_acl", WAFRuleCount: 3})
	if err != nil {
		t.Fatalf("HourlyRate(3 rules): %v", err)
	}
	want := 0.006849315068493151 + 3*0.0013698630136986301
	if diff := threeRuleRate - want; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("3-rule rate = %v, want %v (base + 3x rule surcharge)", threeRuleRate, want)
	}
}

// TestHourlyRateAuroraStorageAdditive is synthetic-fixture regression
// coverage for round 14's Aurora storage gap: a real AuroraStorageGB
// figure (--with-usage only) adds a purely additive per-GB storage charge
// on top of the cluster's existing compute pricing, switching between the
// standard and I/O-Optimized rate based on VolumeType (reused from
// storage_type), and only applying to real Aurora engines.
func TestHourlyRateAuroraStorageAdditive(t *testing.T) {
	catalog := round14CatalogFixture(t)

	noUsage, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster", Engine: "aurora-mysql"})
	if err != nil {
		t.Fatalf("HourlyRate(no usage data): %v", err)
	}
	if noUsage != 0 {
		t.Errorf("noUsage rate = %v, want 0 (compute-only Aurora cluster resource carries no separate charge)", noUsage)
	}

	standard, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster", Engine: "aurora-mysql", AuroraStorageGB: 500})
	if err != nil {
		t.Fatalf("HourlyRate(standard storage): %v", err)
	}
	wantStandard := monthlyToHourly(500 * 0.10)
	if diff := standard - wantStandard; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("standard storage rate = %v, want %v (500GB @ $0.10/GB-mo)", standard, wantStandard)
	}

	ioOptimized, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster", Engine: "aurora-postgresql", VolumeType: "aurora-iopt1", AuroraStorageGB: 500})
	if err != nil {
		t.Fatalf("HourlyRate(I/O-Optimized storage): %v", err)
	}
	wantIOOpt := monthlyToHourly(500 * 0.225)
	if diff := ioOptimized - wantIOOpt; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("I/O-Optimized storage rate = %v, want %v (500GB @ $0.225/GB-mo)", ioOptimized, wantIOOpt)
	}

	// A non-Aurora "Multi-AZ DB cluster" (engine mysql/postgres) must NOT
	// get Aurora's storage rate applied — that variant bills storage under
	// ordinary EBS-style rates, a genuinely different SKU this fixture
	// doesn't even provide, so a wrong application here would show up as a
	// nonzero rate instead of the correct 0.
	nonAurora, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster", Engine: "mysql", AuroraStorageGB: 500})
	if err != nil {
		t.Fatalf("HourlyRate(non-Aurora Multi-AZ DB cluster): %v", err)
	}
	if nonAurora != 0 {
		t.Errorf("nonAurora rate = %v, want 0 (Aurora storage rate must not apply to a plain mysql/postgres cluster)", nonAurora)
	}
}

// TestHourlyRateTransitGatewayConnectAndPeering is synthetic-fixture
// regression coverage for round 14: aws_ec2_transit_gateway_connect/
// aws_ec2_transit_gateway_peering_attachment now map to their own resource
// types with their own real, separate hourly rates (previously completely
// unmapped and unpriced).
func TestHourlyRateTransitGatewayConnectAndPeering(t *testing.T) {
	catalog := round14CatalogFixture(t)

	connect, err := catalog.HourlyRate(model.Resource{Type: "transit_gateway_connect"})
	if err != nil {
		t.Fatalf("HourlyRate(transit_gateway_connect): %v", err)
	}
	if connect != 0.05 {
		t.Errorf("connect rate = %v, want 0.05", connect)
	}

	peering, err := catalog.HourlyRate(model.Resource{Type: "transit_gateway_peering"})
	if err != nil {
		t.Fatalf("HourlyRate(transit_gateway_peering): %v", err)
	}
	if peering != 0.05 {
		t.Errorf("peering rate = %v, want 0.05", peering)
	}
}
