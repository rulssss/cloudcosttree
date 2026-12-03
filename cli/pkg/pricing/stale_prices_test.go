package pricing

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// A price AWS no longer publishes must not survive a regeneration (found
// 2026-12-02: Reserved rates for g4ad, which AWS stopped selling as RIs,
// had been carried forward from the previous catalog). Per-key tables are
// rebuilt; one that comes back empty keeps its previous values, since that
// means the AWS file couldn't be read, not that everything was withdrawn.
func TestPerKeyTablesAreRebuiltNotPatched(t *testing.T) {
	base := cost.RegionalPrices{
		EC2ReservedHourly:          map[string]float64{"g4ad.2xlarge": 0.34094, "m5.large": 0.06},
		EC2Hourly:                  map[string]float64{"m5.large": 0.096},
		CognitoMAUTiers:            map[string][]cost.DataTransferTier{"essentials": {{UpToGB: 0, PricePerGB: 0.015}}},
		ResourceHourly:             map[string]float64{"kms_key": 0.00137},
		DynamoTableClassMultiplier: map[string]float64{"standard": 1},
	}
	out := cloneRegionalPrices(base)
	resetPerKeyMaps(&out)
	if len(out.EC2ReservedHourly) != 0 || len(out.EC2Hourly) != 0 {
		t.Fatalf("per-key tables not emptied: %v %v", out.EC2ReservedHourly, out.EC2Hourly)
	}
	if out.ResourceHourly["kms_key"] != 0.00137 || out.DynamoTableClassMultiplier["standard"] != 1 {
		t.Fatalf("shared/carried tables must be kept: %v %v", out.ResourceHourly, out.DynamoTableClassMultiplier)
	}

	// This run: AWS sells m5.large reserved but no longer g4ad; the EC2
	// on-demand file couldn't be read; Cognito wasn't fetched.
	out.EC2ReservedHourly["m5.large"] = 0.061
	restored := restoreEmptyMaps(&out, base)

	if _, stale := out.EC2ReservedHourly["g4ad.2xlarge"]; stale {
		t.Error("g4ad.2xlarge reserved rate survived although AWS no longer publishes it")
	}
	if out.EC2ReservedHourly["m5.large"] != 0.061 {
		t.Errorf("fresh value lost: %v", out.EC2ReservedHourly)
	}
	if out.EC2Hourly["m5.large"] != 0.096 || out.CognitoMAUTiers["essentials"][0].PricePerGB != 0.015 {
		t.Errorf("empty tables must keep previous values: %v %v", out.EC2Hourly, out.CognitoMAUTiers)
	}
	want := map[string]bool{"ec2_hourly": true, "cognito_mau_tiers": true}
	if len(restored) != len(want) {
		t.Errorf("restored = %v, want %v", restored, want)
	}
	for _, r := range restored {
		if !want[r] {
			t.Errorf("unexpected restored table %q", r)
		}
	}
	// The restored table is a copy, never base's own map.
	out.EC2Hourly["m5.large"] = 1
	if base.EC2Hourly["m5.large"] != 0.096 {
		t.Error("restored table shares memory with base")
	}
}
