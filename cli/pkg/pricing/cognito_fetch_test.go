package pricing

import (
	"context"
	"testing"
)

// AmazonCognito us-east-1 rows (verified 2026-12-01).
func TestCognitoMAUTiersFromRealRows(t *testing.T) {
	dim := func(b, e, usd string) fixtureDimension {
		return fixtureDimension{unit: "MAU", beginRange: b, endRange: e, usd: usd}
	}
	f := newBulkFileFixture(
		bulkFixtureProduct{sku: "LITE", attributes: map[string]string{"usagetype": "USE1-CognitoLiteMAU"}, onDemand: []fixtureDimension{
			dim("90000", "990000", "0.0046"), dim("0", "90000", "0.0055"), dim("9990000", "Inf", "0.0025"), dim("990000", "9990000", "0.00325")}},
		bulkFixtureProduct{sku: "ESS", attributes: map[string]string{"usagetype": "USE1-CognitoEssentialsMAU"}, onDemand: []fixtureDimension{dim("0", "Inf", "0.015")}},
		bulkFixtureProduct{sku: "PLUS", attributes: map[string]string{"usagetype": "USE1-CognitoPlusMAU"}, onDemand: []fixtureDimension{dim("0", "Inf", "0.02")}},
		bulkFixtureProduct{sku: "MRR", attributes: map[string]string{"usagetype": "USE1-CognitoEssentialsMRRMAU"}, onDemand: []fixtureDimension{dim("0", "Inf", "0.0045")}},
		bulkFixtureProduct{sku: "FREE", attributes: map[string]string{"usagetype": "Global-CognitoFreeTierMAU"}, onDemand: []fixtureDimension{dim("0", "10000", "0")}},
		bulkFixtureProduct{sku: "OLDFREE", attributes: map[string]string{"usagetype": "Global-CognitoUserPoolMAU"}, onDemand: []fixtureDimension{dim("0", "50000", "0")}},
	)
	tiers, free, err := cognitoMAUTiers(context.Background(), newTestBulkClient("AmazonCognito", "us-east-1", f), "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	if free != 10000 {
		t.Errorf("free MAU = %v, want 10000 (not the legacy 50,000 row)", free)
	}
	lite := tiers["lite"]
	if len(lite) != 4 || lite[0].UpToGB != 90000 || lite[0].PricePerGB != 0.0055 || lite[3].UpToGB != 0 || lite[3].PricePerGB != 0.0025 {
		t.Errorf("lite ladder = %+v", lite)
	}
	if e := tiers["essentials"]; len(e) != 1 || e[0].PricePerGB != 0.015 {
		t.Errorf("essentials = %+v (must not include the multi-region add-on)", e)
	}
	if p := tiers["plus"]; len(p) != 1 || p[0].PricePerGB != 0.02 {
		t.Errorf("plus = %+v", p)
	}
}
