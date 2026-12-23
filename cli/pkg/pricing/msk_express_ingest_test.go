package pricing

import (
	"context"
	"testing"
)

// MSK Express data written: one usagetype, two AWS rows by operation.
// Rates are mx-central-1's from the AmazonMSK offer file published
// 2026-12-07: Data-In (m7g brokers) $0.0105/GB, Data-In-Bundled and
// Data-In-Bundled:m8g (m8g brokers) $0.01/GB. Each key must read its own
// row every time, not whichever the map order puts first.
func TestMSKExpressIngestPicksRowByOperation(t *testing.T) {
	row := func(sku, op, usd string) bulkFixtureProduct {
		attrs := map[string]string{"regionCode": "mx-central-1", "usagetype": "MXC1-Express.In-Bytes", "operation": op}
		if op != "Data-In" {
			attrs["brokerfamily"] = "m8g"
		}
		return bulkFixtureProduct{sku: sku, attributes: attrs, onDemand: []fixtureDimension{{unit: "GB", usd: usd, beginRange: "0", endRange: "Inf"}}}
	}
	f := newBulkFileFixture(
		row("98D7RC4JDPVXEMTS", "Data-In", "0.0105000000"),
		row("89VHZCWCXR7UHWZ3", "Data-In-Bundled", "0.0100000000"),
		row("P2W98HMMQMK2NRUS", "Data-In-Bundled:m8g", "0.0100000000"),
	)
	want := map[string]float64{"msk_express_ingest": 0.0105, "msk_express_ingest_m8g": 0.01}
	for i := 0; i < 20; i++ { // map order varies run to run
		for _, spec := range usagePerUnitRateSpecs {
			w, ok := want[spec.key]
			if !ok {
				continue
			}
			got, err := usagePerUnitRate(context.Background(), newTestBulkClient("AmazonMSK", "mx-central-1", f), "mx-central-1", spec.service, spec.usageType, spec.operation)
			if err != nil {
				t.Fatalf("%s: %v", spec.key, err)
			}
			if got != w {
				t.Fatalf("%s = %v, want %v", spec.key, got, w)
			}
		}
	}
}
