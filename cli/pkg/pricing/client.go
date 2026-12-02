// Package pricing turns AWS's published price data into the pkg/cost
// catalog shape (data/prices.json). Every service — including EC2 — is
// fetched from AWS's public, unauthenticated Price List Bulk API (bulk.go);
// this file holds the shared parsing types/helpers bulk.go's product
// extraction builds on. It's the implementation behind the "update-prices"
// CLI command (via remote.go's credential-free download of the published
// catalog) and "generate-prices" (this package's own fetch/rebuild).
package pricing

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// product is a flattened, parsed view of one AWS Price List product entry:
// its filterable attributes plus every OnDemand price dimension (a product
// has more than one dimension when its price is tiered, e.g. data transfer).
type product struct {
	Family     string
	Attributes map[string]string
	Dimensions []dimension
}

type dimension struct {
	Unit       string
	BeginRange float64
	EndRange   float64
	USD        float64
}

// rawOnDemandTerm/rawReservedTerm mirror the JSON shape of one entry of a
// bulk file's terms.OnDemand/terms.Reserved (see bulk.go's bulkFile) once
// joined to its product via bulkFile.rawProductFor.
type rawOnDemandTerm struct {
	PriceDimensions map[string]rawOnDemandDimension `json:"priceDimensions"`
}

// rawOnDemandDimension/rawReservedDimension are named (rather than
// anonymous) so bulk_fixtures_test.go can construct one directly instead of
// duplicating an anonymous struct literal that has to match field-for-field,
// tag-for-tag to be assignable.
type rawOnDemandDimension struct {
	Unit         string            `json:"unit"`
	BeginRange   string            `json:"beginRange"`
	EndRange     string            `json:"endRange"`
	PricePerUnit map[string]string `json:"pricePerUnit"`
}

// rawReservedTerm is rawOnDemandTerm's Reserved-term counterpart — see
// rawProductToReservedProduct's doc comment for what TermAttributes' three
// fields select.
type rawReservedTerm struct {
	TermAttributes struct {
		LeaseContractLength string `json:"LeaseContractLength"`
		OfferingClass       string `json:"OfferingClass"`
		PurchaseOption      string `json:"PurchaseOption"`
	} `json:"termAttributes"`
	PriceDimensions map[string]rawReservedDimension `json:"priceDimensions"`
}

type rawReservedDimension struct {
	Unit         string            `json:"unit"`
	PricePerUnit map[string]string `json:"pricePerUnit"`
}

// rawProduct is one SKU's product+terms joined together — the shape
// bulkFile.rawProductFor (bulk.go) assembles from a bulk file's separate
// "products" and "terms" maps, so rawProductToProduct/
// rawProductToReservedProduct below have one common input shape to work
// from regardless of which top-level maps it came from.
type rawProduct struct {
	Product struct {
		ProductFamily string            `json:"productFamily"`
		Attributes    map[string]string `json:"attributes"`
	} `json:"product"`
	Terms struct {
		OnDemand map[string]rawOnDemandTerm `json:"OnDemand"`
		Reserved map[string]rawReservedTerm `json:"Reserved"`
	} `json:"terms"`
}

func parseRange(s string) float64 {
	if s == "Inf" || s == "" {
		return math.Inf(1)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.Inf(1)
	}
	return v
}

// rawProductToProduct converts rp into a product using its OnDemand terms,
// or (false) if it has no OnDemand USD price attached (Reserved/
// Savings-Plan-only entries, or a missing "terms" section) — the shared
// dimension/tier logic every bulkFile.products call (bulk.go) reads through.
func rawProductToProduct(rp rawProduct) (product, bool) {
	var dims []dimension
	for _, term := range rp.Terms.OnDemand {
		for _, pd := range term.PriceDimensions {
			usd, ok := pd.PricePerUnit["USD"]
			if !ok {
				continue
			}
			price, err := strconv.ParseFloat(usd, 64)
			if err != nil {
				continue
			}
			dims = append(dims, dimension{
				Unit:       pd.Unit,
				BeginRange: parseRange(pd.BeginRange),
				EndRange:   parseRange(pd.EndRange),
				USD:        price,
			})
		}
	}
	if len(dims) == 0 {
		return product{}, false
	}
	return product{
		Family:     rp.Product.ProductFamily,
		Attributes: rp.Product.Attributes,
		Dimensions: dims,
	}, true
}

// rawProductToReservedProduct is rawProductToProduct's Reserved-term
// counterpart: keeps only the term matching
// leaseContractLength/offeringClass/purchaseOption exactly (e.g.
// "1yr"/"standard"/"No Upfront") and its "Hrs" recurring price dimension. A
// "No Upfront" term has exactly one such dimension and no upfront lump sum
// to amortize, so the result is a plain hourly rate, directly comparable to
// rawProductToProduct's on-demand output — see
// pkg/cost.PriceCatalog.ReservedSavingsHourly, the only consumer that
// compares the two. rp with no matching Reserved term (most products, since
// Reserved Instances only exist for EC2/RDS/a few other compute services)
// returns (product{}, false), same as rawProductToProduct for an
// OnDemand-less entry.
func rawProductToReservedProduct(rp rawProduct, leaseContractLength, offeringClass, purchaseOption string) (product, bool) {
	var dims []dimension
	for _, term := range rp.Terms.Reserved {
		ta := term.TermAttributes
		if ta.LeaseContractLength != leaseContractLength || ta.OfferingClass != offeringClass || ta.PurchaseOption != purchaseOption {
			continue
		}
		for _, pd := range term.PriceDimensions {
			if pd.Unit != "Hrs" {
				continue
			}
			usd, ok := pd.PricePerUnit["USD"]
			if !ok {
				continue
			}
			price, err := strconv.ParseFloat(usd, 64)
			if err != nil {
				continue
			}
			dims = append(dims, dimension{Unit: pd.Unit, USD: price})
		}
	}
	if len(dims) == 0 {
		return product{}, false
	}
	return product{
		Family:     rp.Product.ProductFamily,
		Attributes: rp.Product.Attributes,
		Dimensions: dims,
	}, true
}

// firstPrice returns the price of products[0]'s cheapest-tier dimension —
// the right helper for queries whose filters are already an exact match for
// a single SKU (flat-rate products have exactly one dimension anyway; for a
// tiered one, such as S3 storage, this deterministically picks the entry
// tier rather than whichever dimension happened to come first).
func firstPrice(products []product) (float64, bool) {
	if len(products) == 0 {
		return 0, false
	}
	noteAmbiguity(products)
	return cheapestTierDimension(products[0])
}

// cheapestTierDimension returns the USD price of p's dimension with the
// lowest BeginRange. Price dimensions are decoded from a JSON object (keyed
// by rateCode), so Go map iteration order — not tier order — is what
// determines Dimensions' slice order; picking by BeginRange keeps tier
// selection deterministic regardless.
func cheapestTierDimension(p product) (float64, bool) {
	found := false
	var bestBegin, bestPrice float64
	for _, d := range p.Dimensions {
		if !found || d.BeginRange < bestBegin {
			bestBegin, bestPrice, found = d.BeginRange, d.USD, true
		}
	}
	return bestPrice, found
}

// dimensionAtBeginRange scans every dimension of every product for one whose
// tier starts at begin (e.g. 0 for "the first GB/TB of usage"), the pattern
// tiered rates like internet data transfer use.
func dimensionAtBeginRange(products []product, begin float64) (float64, bool) {
	for _, p := range products {
		for _, d := range p.Dimensions {
			if d.BeginRange == begin {
				return d.USD, true
			}
		}
	}
	return 0, false
}

// maxBeginRangeDimension returns the price of the dimension with the
// largest BeginRange across all of products' dimensions — DynamoDB
// provisioned capacity prices are split into a zero-cost free-tier
// dimension (the lowest range) and the real per-unit rate beyond it (the
// highest range), and this picks the latter.
func maxBeginRangeDimension(products []product) (float64, bool) {
	found := false
	var bestBegin, bestPrice float64
	for _, p := range products {
		for _, d := range p.Dimensions {
			if !found || d.BeginRange > bestBegin {
				bestBegin, bestPrice, found = d.BeginRange, d.USD, true
			}
		}
	}
	return bestPrice, found
}

// findProduct returns the first product matching predicate, along with its
// cheapest-tier dimension's price (see cheapestTierDimension).
func findProduct(products []product, predicate func(product) bool) (float64, bool) {
	var matched []product
	for _, p := range products {
		if predicate(p) {
			matched = append(matched, p)
		}
	}
	noteAmbiguity(matched)
	for _, p := range matched {
		price, ok := cheapestTierDimension(p)
		if !ok {
			continue
		}
		return price, true
	}
	return 0, false
}

// Ambiguity tracking. A fetcher that matches several AWS rows with
// different prices returns whichever the (random) map order puts first, so
// two regenerations can disagree: found 2026-12-01 in EBS (Multi-AZ rows),
// Network Firewall, Lambda, EMR (Hunk), GameLift (Windows), Backup
// (Optimized). Every such call is recorded with its caller and reported as
// a generator warning, so a new one is visible on the next run.
var (
	ambiguityMu   sync.Mutex
	ambiguityByFn = map[string]string{}
)

func noteAmbiguity(matched []product) {
	if len(matched) < 2 {
		return
	}
	var prices []float64
	var example []string
	for _, p := range matched {
		price, ok := cheapestTierDimension(p)
		if !ok || containsSamePrice(prices, price) {
			continue
		}
		prices = append(prices, price)
		if len(example) < 3 {
			example = append(example, fmt.Sprintf("%s=%g", p.Attributes["usagetype"], price))
		}
	}
	if len(prices) < 2 {
		return
	}
	caller := "unknown"
	if pc, _, _, ok := runtime.Caller(2); ok {
		if fn := runtime.FuncForPC(pc); fn != nil {
			caller = fn.Name()[strings.LastIndex(fn.Name(), ".")+1:]
		}
	}
	ambiguityMu.Lock()
	defer ambiguityMu.Unlock()
	if _, seen := ambiguityByFn[caller]; !seen {
		ambiguityByFn[caller] = fmt.Sprintf("%d matching rows with different prices (e.g. %s)", len(matched), strings.Join(example, ", "))
	}
}

// samePrice reports whether two AWS prices differ only by rounding (less
// than 0.001%), which is not a real ambiguity.
func samePrice(a, b float64) bool {
	diff := math.Abs(a - b)
	return diff == 0 || diff <= 1e-5*math.Max(math.Abs(a), math.Abs(b))
}

func containsSamePrice(prices []float64, price float64) bool {
	for _, p := range prices {
		if samePrice(p, price) {
			return true
		}
	}
	return false
}

// takeAmbiguityWarnings returns and clears the recorded ambiguities.
func takeAmbiguityWarnings() []string {
	ambiguityMu.Lock()
	defer ambiguityMu.Unlock()
	var out []string
	for fn, msg := range ambiguityByFn {
		out = append(out, fmt.Sprintf("ambiguous AWS rows in %s: %s", fn, msg))
	}
	sort.Strings(out)
	ambiguityByFn = map[string]string{}
	return out
}

// hasUsageTypeSuffix reports whether usageType is exactly canonical, or
// canonical prefixed by "<REGION-CODE>-" (e.g. "EU-NatGateway-Hours" for
// canonical "NatGateway-Hours"). AWS prefixes most usageType values with an
// internal per-region code (its length and letters vary by region and
// aren't derivable from the region's normal "us-east-1"-style code), except
// in us-east-1 itself, which historically carries no prefix at all.
//
// A plain strings.HasSuffix would also match unwanted variants that happen
// to end in the same tail without a real region-code boundary in front of
// it (e.g. "RegionalNatGateway-Hours" ends in "NatGateway-Hours" too, but
// "Regional" isn't a region-code prefix) — requiring the hyphen immediately
// before canonical rules those out.
func hasUsageTypeSuffix(usageType, canonical string) bool {
	return usageType == canonical || strings.HasSuffix(usageType, "-"+canonical)
}

// matchesUsageTypeExact reports whether usageType is exactly canonical, or
// "<prefix>-"+canonical where prefix is not one of excludePrefixes. Unlike
// hasUsageTypeSuffix, it requires the part before the (single) separating
// hyphen to equal one whole prefix token — needed for cases like AWSELB's
// "TS-LoadBalancerUsage" (a Trust Store line item, not a region-code
// prefix) where a plain hyphen-boundary suffix check would wrongly match.
func matchesUsageTypeExact(usageType, canonical string, excludePrefixes ...string) bool {
	if usageType == canonical {
		return true
	}
	prefix, rest, ok := strings.Cut(usageType, "-")
	if !ok || rest != canonical {
		return false
	}
	for _, excluded := range excludePrefixes {
		if prefix == excluded {
			return false
		}
	}
	return true
}

// setPrice stores price under key, recording an ambiguity (see
// noteAmbiguity) when the key already holds a different price: a fetcher
// looping over AWS rows and overwriting the same key keeps whichever row
// came last, which is how GameLift's FleetIQ rows replaced the managed
// fleet rate. The stored value is unchanged from a plain assignment.
func setPrice(m map[string]float64, key string, price float64) {
	if old, ok := m[key]; ok && samePrice(old, price) {
		// AWS sometimes publishes one price twice with different rounding
		// (OpenSearch om2.4xlarge.search in us-west-1: 1.424192 and
		// 1.42419). Keep the higher one so the result doesn't depend on
		// row order.
		m[key] = max(old, price)
		return
	}
	if old, ok := m[key]; ok && old != price {
		caller := "unknown"
		if pc, _, _, ok := runtime.Caller(1); ok {
			if fn := runtime.FuncForPC(pc); fn != nil {
				caller = fn.Name()[strings.LastIndex(fn.Name(), ".")+1:]
			}
		}
		ambiguityMu.Lock()
		if _, seen := ambiguityByFn[caller]; !seen {
			ambiguityByFn[caller] = fmt.Sprintf("several rows for key %q with different prices (%g, %g)", key, old, price)
		}
		ambiguityMu.Unlock()
	}
	m[key] = price
}
