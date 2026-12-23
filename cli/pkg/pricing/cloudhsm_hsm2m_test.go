package pricing

import (
	"context"
	"strings"
	"testing"
)

func cloudHSMRow(region, sku, operation, usagetype, unit, usd string) bulkFixtureProduct {
	return bulkFixtureProduct{
		sku:        sku,
		attributes: map[string]string{"regionCode": region, "operation": operation, "usagetype": usagetype},
		onDemand:   []fixtureDimension{{unit: unit, beginRange: "0", endRange: "Inf", usd: usd}},
	}
}

// eu-south-2's real CloudHSM offer file (checked 2026-12-23) has a single
// Hourly row, for hsm2m.medium. The old fetcher only looked for the
// hsm1.medium usagetype and so left the region with no CloudHSM rate.
func TestCloudHSMHourlyRegionSellingOnlyHSM2m(t *testing.T) {
	f := newBulkFileFixture(
		cloudHSMRow("eu-south-2", "HSM2M", "Hourly", "EUS2-CloudHSMv2Usage-hsm2m.m", "hours", "1.4700000000"),
	)
	got, err := cloudHSMHourly(context.Background(), newTestBulkClient("CloudHSM", "eu-south-2", f), "eu-south-2")
	if err != nil {
		t.Fatalf("cloudHSMHourly: %v", err)
	}
	if got != 1.47 {
		t.Errorf("rate = %v, want 1.47 (hsm2m.medium)", got)
	}
}

// us-east-1's real rows: hsm1.medium and hsm2m.medium both 1.60, plus the
// legacy v1 (1.88), free-trial and upfront SKUs that must not be picked.
func TestCloudHSMHourlyRegionSellingBothTypes(t *testing.T) {
	f := newBulkFileFixture(
		cloudHSMRow("us-east-1", "V1", "Hourly", "USE1-CloudHSMUsage", "hours", "1.8800000000"),
		cloudHSMRow("us-east-1", "HSM1", "Hourly", "USE1-CloudHSMv2Usage", "hours", "1.6000000000"),
		cloudHSMRow("us-east-1", "UPFRONT", "upfront", "USE1-CloudHSMUpfront", "HSM", "5000.0000000000"),
		cloudHSMRow("us-east-1", "TRIAL", "Hourly", "USE1-CloudHSMTrialUsage", "hours", "0.0000000000"),
		cloudHSMRow("us-east-1", "HSM2M", "Hourly", "USE1-CloudHSMv2Usage-hsm2m.m", "hours", "1.6000000000"),
	)
	got, err := cloudHSMHourly(context.Background(), newTestBulkClient("CloudHSM", "us-east-1", f), "us-east-1")
	if err != nil {
		t.Fatalf("cloudHSMHourly: %v", err)
	}
	if got != 1.60 {
		t.Errorf("rate = %v, want 1.60", got)
	}
}

// No region sells the two types at different rates today, so this pairs
// two real rates from different regions on purpose (us-east-1 hsm1.medium
// 1.60, us-east-2 hsm2m.medium 1.45) to check the guard: the HSM's real
// type isn't known, so the fetcher must not pick one.
func TestCloudHSMHourlyDifferingRatesIsAnError(t *testing.T) {
	f := newBulkFileFixture(
		cloudHSMRow("us-east-1", "HSM1", "Hourly", "USE1-CloudHSMv2Usage", "hours", "1.6000000000"),
		cloudHSMRow("us-east-1", "HSM2M", "Hourly", "USE1-CloudHSMv2Usage-hsm2m.m", "hours", "1.4500000000"),
	)
	_, err := cloudHSMHourly(context.Background(), newTestBulkClient("CloudHSM", "us-east-1", f), "us-east-1")
	if err == nil || !strings.Contains(err.Error(), "differ") {
		t.Fatalf("err = %v, want a rates-differ error", err)
	}

	if _, err := cloudHSMHourly(context.Background(), newTestBulkClient("CloudHSM", "us-east-1", newBulkFileFixture()), "us-east-1"); err == nil {
		t.Error("no CloudHSM rows at all must be an error")
	}
}
