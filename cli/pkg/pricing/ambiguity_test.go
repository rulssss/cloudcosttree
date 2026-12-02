package pricing

import (
	"context"
	"strings"
	"testing"
)

func TestAmbiguousRowsAreReported(t *testing.T) {
	takeAmbiguityWarnings()
	rows := []product{
		{Attributes: map[string]string{"usagetype": "APN1-Endpoint-Hour"}, Dimensions: []dimension{{USD: 0.395}}},
		{Attributes: map[string]string{"usagetype": "APN1-IgwFirewall-Endpoint-Hour"}, Dimensions: []dimension{{USD: 0.138}}},
	}
	findProduct(rows, func(product) bool { return true })
	w := takeAmbiguityWarnings()
	if len(w) != 1 || !strings.Contains(w[0], "2 matching rows with different prices") {
		t.Fatalf("warnings = %v", w)
	}
	// Same price twice is not ambiguous.
	findProduct([]product{rows[0], rows[0]}, func(product) bool { return true })
	if w := takeAmbiguityWarnings(); len(w) != 0 {
		t.Errorf("identical prices reported: %v", w)
	}
}

// AmazonGameLift us-east-1 c5.large (verified 2026-12-01).
func TestGameLiftTakesTheManagedFleetRows(t *testing.T) {
	row := func(sku, os, op, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{sku: sku, attributes: map[string]string{"regionCode": "us-east-1", "instanceType": "c5.large", "operatingSystem": os, "operation": op},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: usd}}}
	}
	f := newBulkFileFixture(
		row("A", "Linux", "ConsumeLinuxFleetIQOnDemand", "0.017"),
		row("B", "Linux", "ConsumeLinuxGameLiftInstance", "0.109"),
		row("C", "Windows", "ConsumeWindowsFleetIQOnDemand", "0.035"),
		row("D", "Windows", "ConsumeWindowsGameLiftInstance", "0.219"),
	)
	got, err := gameliftInstanceHourlyPrices(context.Background(), newTestBulkClient("AmazonGameLift", "us-east-1", f), "us-east-1")
	if err != nil || got["c5.large"] != 0.109 || got["windows:c5.large"] != 0.219 {
		t.Errorf("got %v, err %v; want Linux 0.109, Windows 0.219", got, err)
	}
}
