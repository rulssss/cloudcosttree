package pricing

import (
	"context"
	"testing"
)

func TestAmplifyHostingRatesFromRealRows(t *testing.T) {
	row := func(sku, usage, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{sku: sku, attributes: map[string]string{"usagetype": usage},
			onDemand: []fixtureDimension{{unit: "u", beginRange: "0", endRange: "Inf", usd: usd}}}
	}
	f := newBulkFileFixture(
		row("B", "USE1-BuildDuration", "0.0100000000"),
		row("BL", "USE1-BuildDuration-Large16GB", "0.0250000000"),
		row("BX", "USE1-BuildDuration-XLarge72GB", "0.1000000000"),
		row("C", "USE1-HostingComputeRequestDuration", "0.0000555556"),
		row("W", "USE1-AmplifyWAF", "15.0000000000"),
		row("S", "USE1-DataStorage", "0.0230000000"),
		row("D", "USE1-DataTransferOut", "0.1500000000"),
		row("R", "USE1-HostingComputeRequestCount", "0.0000003000"),
	)
	rates, err := amplifyHostingRates(context.Background(), newTestBulkClient("AWSAmplify", "us-east-1", f), "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"amplify_build_minute": 0.01, "amplify_storage_gb": 0.023, "amplify_served_gb": 0.15, "amplify_ssr_request": 0.0000003,
		"amplify_build_minute_large16gb": 0.025, "amplify_build_minute_xlarge72gb": 0.1,
		"amplify_ssr_compute_gb_second": 0.0000555556, "amplify_waf_month": 15}
	for k, v := range want {
		if rates[k] != v {
			t.Errorf("%s = %v, want %v (each build size its own row)", k, rates[k], v)
		}
	}
}
