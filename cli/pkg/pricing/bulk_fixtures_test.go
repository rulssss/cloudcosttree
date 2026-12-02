package pricing

import "fmt"

// bulkFixtureProduct describes one SKU to seed into a *bulkFile fixture,
// letting a test build the two-map (products/terms) shape a real AWS bulk
// file has without any network call or JSON round-trip.
type bulkFixtureProduct struct {
	sku           string // defaults to "SKU<index>" if empty
	productFamily string
	attributes    map[string]string
	onDemand      []fixtureDimension // reuses fixtureDimension from fixtures_test.go
	reserved      *bulkFixtureReservedTerm
}

// bulkFixtureReservedTerm is one Reserved term to attach to a
// bulkFixtureProduct — mirrors the (leaseContractLength, offeringClass,
// purchaseOption) triple rawProductToReservedProduct matches on.
type bulkFixtureReservedTerm struct {
	leaseContractLength string
	offeringClass       string
	purchaseOption      string
	hourlyUSD           string
}

// newBulkFileFixture builds a *bulkFile from a list of fixture products,
// joining each one's product entry with its OnDemand/Reserved terms under
// the same SKU the way a real bulk file does (see bulkFile's doc comment).
func newBulkFileFixture(products ...bulkFixtureProduct) *bulkFile {
	f := &bulkFile{Products: map[string]bulkProductEntry{}}
	f.Terms.OnDemand = map[string]map[string]rawOnDemandTerm{}
	f.Terms.Reserved = map[string]map[string]rawReservedTerm{}

	for i, p := range products {
		sku := p.sku
		if sku == "" {
			sku = fmt.Sprintf("SKU%d", i)
		}
		attrs := p.attributes
		if attrs == nil {
			attrs = map[string]string{}
		}
		f.Products[sku] = bulkProductEntry{ProductFamily: p.productFamily, Attributes: attrs}

		if len(p.onDemand) > 0 {
			dims := make(map[string]rawOnDemandDimension, len(p.onDemand))
			for j, d := range p.onDemand {
				dims[fmt.Sprintf("%s.TERM1.DIM%d", sku, j)] = rawOnDemandDimension{
					Unit: d.unit, BeginRange: d.beginRange, EndRange: d.endRange,
					PricePerUnit: map[string]string{"USD": d.usd},
				}
			}
			f.Terms.OnDemand[sku] = map[string]rawOnDemandTerm{
				sku + ".TERM1": {PriceDimensions: dims},
			}
		}

		if p.reserved != nil {
			rt := rawReservedTerm{
				PriceDimensions: map[string]rawReservedDimension{
					sku + ".RTERM1.DIM": {Unit: "Hrs", PricePerUnit: map[string]string{"USD": p.reserved.hourlyUSD}},
				},
			}
			rt.TermAttributes.LeaseContractLength = p.reserved.leaseContractLength
			rt.TermAttributes.OfferingClass = p.reserved.offeringClass
			rt.TermAttributes.PurchaseOption = p.reserved.purchaseOption
			f.Terms.Reserved[sku] = map[string]rawReservedTerm{sku + ".RTERM1": rt}
		}
	}
	f.injectProductFamilyAttribute()
	return f
}

// newTestBulkClient returns a *bulkClient pre-seeded with f as
// serviceCode+region's file — bulkClient.region returns it directly from
// cache, no HTTP call — the bulk-path equivalent of fakeGetProductsClient.
// region must match whatever region the test then passes to the function
// under test (bulkClient.region's cache is keyed by both together — see
// its doc comment for why serviceCode alone isn't enough).
func newTestBulkClient(serviceCode, region string, f *bulkFile) *bulkClient {
	return &bulkClient{files: map[string]*bulkFile{serviceCode + "|" + region: f}}
}
