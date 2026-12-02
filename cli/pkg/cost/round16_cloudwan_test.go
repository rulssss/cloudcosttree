package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestHourlyRateCloudWANAttachments is synthetic-fixture regression
// coverage for round 16's AWS Cloud WAN gap: all 4 attachment types were
// previously completely unrecognized. VPC and Site-to-Site VPN attachments
// combine their flat per-hour rate with a real per-GB data-processing
// charge (CloudWANDataGB, own-schema-only field, same shape as the existing
// transit_gateway/TGWDataGB pair); Connect and TGW-Peering attachments have
// no such SKU at all and must ignore CloudWANDataGB even if it's set.
func TestHourlyRateCloudWANAttachments(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "os_hourly_multiplier": {"linux": 1},
      "cloudwan_vpc_data_price_per_gb": 0.02,
      "cloudwan_s2s_vpn_data_price_per_gb": 0.02,
      "resource_hourly": {
        "cloudwan_vpc_attachment": 0.065,
        "cloudwan_connect_attachment": 0.065,
        "cloudwan_s2s_vpn_attachment": 0.065,
        "cloudwan_tgw_peering": 0.08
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

	// Flat hourly rate for all 4 types, no data GB declared.
	for _, tc := range []struct {
		resourceType string
		want         float64
	}{
		{"cloudwan_vpc_attachment", 0.065},
		{"cloudwan_connect_attachment", 0.065},
		{"cloudwan_s2s_vpn_attachment", 0.065},
		{"cloudwan_tgw_peering", 0.08},
	} {
		got, err := catalog.HourlyRate(model.Resource{Type: tc.resourceType})
		if err != nil {
			t.Fatalf("HourlyRate(%s): %v", tc.resourceType, err)
		}
		if got != tc.want {
			t.Errorf("HourlyRate(%s) = %v, want %v", tc.resourceType, got, tc.want)
		}
	}

	// VPC attachment: flat rate + real per-GB data charge, declared via the
	// own-schema CloudWANDataGB field (100 GB/month).
	vpcWithData, err := catalog.HourlyRate(model.Resource{Type: "cloudwan_vpc_attachment", CloudWANDataGB: 100})
	if err != nil {
		t.Fatalf("HourlyRate(vpc, +data): %v", err)
	}
	wantVPCWithData := 0.065 + monthlyToHourly(100*0.02)
	if diff := vpcWithData - wantVPCWithData; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("HourlyRate(vpc, +data) = %v, want %v", vpcWithData, wantVPCWithData)
	}

	// Site-to-Site VPN attachment: same shape, genuinely separate rate
	// field from the VPC one (both happen to be 0.02/GB in this fixture,
	// but confirmed as separate SKUs -- see cloudWANS2SVPNDataPerGB's doc
	// comment).
	s2sWithData, err := catalog.HourlyRate(model.Resource{Type: "cloudwan_s2s_vpn_attachment", CloudWANDataGB: 100})
	if err != nil {
		t.Fatalf("HourlyRate(s2s, +data): %v", err)
	}
	wantS2SWithData := 0.065 + monthlyToHourly(100*0.02)
	if diff := s2sWithData - wantS2SWithData; diff > 1e-12 || diff < -1e-12 {
		t.Errorf("HourlyRate(s2s, +data) = %v, want %v", s2sWithData, wantS2SWithData)
	}

	// Connect and TGW-Peering have no real per-GB SKU -- CloudWANDataGB
	// must be silently ignored (not double-counted against the wrong
	// rate), same posture as transit_gateway_connect/transit_gateway_peering
	// ignoring TGWDataGB.
	connectWithData, err := catalog.HourlyRate(model.Resource{Type: "cloudwan_connect_attachment", CloudWANDataGB: 100})
	if err != nil {
		t.Fatalf("HourlyRate(connect, +data): %v", err)
	}
	if connectWithData != 0.065 {
		t.Errorf("HourlyRate(connect, +data) = %v, want unchanged 0.065 (Connect has no per-GB SKU)", connectWithData)
	}

	peeringWithData, err := catalog.HourlyRate(model.Resource{Type: "cloudwan_tgw_peering", CloudWANDataGB: 100})
	if err != nil {
		t.Fatalf("HourlyRate(peering, +data): %v", err)
	}
	if peeringWithData != 0.08 {
		t.Errorf("HourlyRate(peering, +data) = %v, want unchanged 0.08 (TGW-Peering has no per-GB SKU)", peeringWithData)
	}
}
