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
		row("S", "USE1-DataStorage", "0.0230000000"),
		row("D", "USE1-DataTransferOut", "0.1500000000"),
		row("R", "USE1-HostingComputeRequestCount", "0.0000003000"),
	)
	rates, err := amplifyHostingRates(context.Background(), newTestBulkClient("AWSAmplify", "us-east-1", f), "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"amplify_build_minute": 0.01, "amplify_storage_gb": 0.023, "amplify_served_gb": 0.15, "amplify_ssr_request": 0.0000003}
	for k, v := range want {
		if rates[k] != v {
			t.Errorf("%s = %v, want %v (standard build, not Large16GB)", k, rates[k], v)
		}
	}
}
