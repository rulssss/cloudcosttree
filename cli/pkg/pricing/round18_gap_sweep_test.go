package pricing

import (
	"context"
	"testing"
)

// TestDaxNodeHourlyPricesKeyedWithoutDaxPrefix confirms daxNodeHourlyPrices
// keys its map by the bulk file's own "instanceType" attribute value, which
// carries no "dax." prefix — unlike aws_dax_cluster's real node_type
// (e.g. "dax.r4.large"). Round 18's fix strips that prefix at lookup time
// in pkg/cost (see prices.go's "dax_cluster" case); this test guards the
// fetcher side of that contract so a future change to either side can't
// silently reintroduce the mismatch.
func TestDaxNodeHourlyPricesKeyedWithoutDaxPrefix(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "R4LARGE", attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "r4.large",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.269"}},
		},
		bulkFixtureProduct{
			sku: "T3SMALL", attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "t3.small",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.04"}},
		},
	)
	bc := newTestBulkClient("AmazonDAX", "us-east-1", f)

	prices, err := daxNodeHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("daxNodeHourlyPrices: %v", err)
	}
	if got := prices["r4.large"]; got != 0.269 {
		t.Errorf(`prices["r4.large"] = %v, want 0.269 (bulk file's real un-prefixed instanceType)`, got)
	}
	if _, ok := prices["dax.r4.large"]; ok {
		t.Errorf(`prices["dax.r4.large"] present -- fetcher must not fabricate a "dax."-prefixed key`)
	}
}

// TestLightsailWindowsBundleMonthlyPricesSeparateFromLinux confirms
// lightsailWindowsBundleMonthlyPrices fetches Windows bundles as a real,
// separate SKU family from lightsailBundleMonthlyPrices' Linux/Unix rates
// at the same memory size — round 18's fix for aws_lightsail_instance
// always pricing at the Linux rate regardless of its real declared
// blueprint_id.
func TestLightsailWindowsBundleMonthlyPricesSeparateFromLinux(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "NANO_LINUX", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "Bundle:0.5GB", "operatingSystem": "Linux",
				"usagetype": "USE1-BundleUsage:0.5GB",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.00672"}},
		},
		bulkFixtureProduct{
			sku: "NANO_WINDOWS", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "Bundle:0.5GB", "operatingSystem": "Windows",
				"usagetype": "USE1-BundleUsage:0.5GB",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.01276"}},
		},
		// The dual-stack IPv6 variant must still be excluded on the Windows
		// side too, same as the Linux fetcher already does.
		bulkFixtureProduct{
			sku: "NANO_WINDOWS_IPV6", attributes: map[string]string{
				"regionCode": "us-east-1", "operation": "Bundle:0.5GB_IPv6", "operatingSystem": "Windows",
				"usagetype": "USE1-BundleUsage:0.5GB_IPv6",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.01276"}},
		},
	)
	bc := newTestBulkClient("AmazonLightsail", "us-east-1", f)
	ctx := context.Background()

	linuxPrices, err := lightsailBundleMonthlyPrices(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("lightsailBundleMonthlyPrices: %v", err)
	}
	windowsPrices, err := lightsailWindowsBundleMonthlyPrices(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("lightsailWindowsBundleMonthlyPrices: %v", err)
	}

	const wantLinux = 4.9056   // 0.00672 * 730
	const wantWindows = 9.3148 // 0.01276 * 730
	if diff := linuxPrices["nano"] - wantLinux; diff > 1e-4 || diff < -1e-4 {
		t.Errorf("linux nano = %v, want %v", linuxPrices["nano"], wantLinux)
	}
	if diff := windowsPrices["nano"] - wantWindows; diff > 1e-4 || diff < -1e-4 {
		t.Errorf("windows nano = %v, want %v (must not cross-match Linux's %v)", windowsPrices["nano"], wantWindows, wantLinux)
	}
	if len(windowsPrices) != 1 {
		t.Errorf("windowsPrices has %d entries, want 1 (the _IPv6 variant must be excluded)", len(windowsPrices))
	}
}
