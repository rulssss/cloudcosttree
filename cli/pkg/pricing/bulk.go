// Package pricing (this file): fetches AWS on-demand/Reserved prices from
// the AWS Price List Bulk API — the same underlying data pricing:GetProducts
// serves, published instead as static, public, unauthenticated JSON files
// with no per-account rate limit. update-prices uses this for every service
// except EC2 (see bulkExcludedServiceCodes): EC2's bulk file is 47-480MB per
// region (it also carries EBS/NAT Gateway/Dedicated Hosts/EIPs, since those
// bill under the same "AmazonEC2" service code AWS-side), multiple GB across
// this project's ~32 regions, and would need a streaming-JSON rewrite to
// parse without the memory spike a plain json.Unmarshal causes at that size
// — not worth it next to GetProducts' already-narrow, already-filtered
// per-instance-type calls (client.go). Every other service this project
// prices is well under a few MB per region even unfiltered, so downloading
// the whole regional catalog and filtering client-side (bulkFile.products)
// is the simpler, credential-free, rate-limit-free choice for those.
package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"time"
)

// bulkHost is where AWS serves the Price List Bulk API. Region-index and
// per-region-file URLs are both resolved relative to it — see bulkClient.region.
const bulkHost = "https://pricing.us-east-1.amazonaws.com"

// bulkHTTPClient is the interface bulk fetch functions depend on instead of
// the concrete *http.Client, so tests can substitute a fake that serves
// canned bulk-file JSON instead of making a real HTTP call — mirrors
// getProductsAPI's role for the GetProducts path (client.go).
type bulkHTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// bulkRegionIndex mirrors offers/v1.0/aws/<ServiceCode>/current/region_index.json:
// every region a service publishes bulk pricing for, and the (versioned,
// changes on every AWS publish) URL of that region's current price list.
type bulkRegionIndex struct {
	Regions map[string]struct {
		RegionCode        string `json:"regionCode"`
		CurrentVersionURL string `json:"currentVersionUrl"`
	} `json:"regions"`
}

// bulkFile is one service's full regional price catalog, as published by
// AWS's Price List Bulk API — every product (SKU) that exists for the
// service in one region, and every pricing term (OnDemand + Reserved) for
// every SKU. Unlike a GetProducts response (product+terms merged per item,
// pre-filtered server-side, see rawProduct in client.go), a bulk file keeps
// products and terms in two top-level maps joined by SKU, and carries the
// service's *entire* catalog for the region — filtering happens
// client-side, in products()/reservedProducts() below, instead of via an
// AWS-side []types.Filter.
type bulkFile struct {
	Products map[string]bulkProductEntry `json:"products"`
	Terms    struct {
		// Both maps are keyed by SKU first, then by "<sku>.<offerTermCode>"
		// — the same rawOnDemandTerm/rawReservedTerm shape a GetProducts
		// response's terms.OnDemand/terms.Reserved entry already has (see
		// client.go), just with an extra outer per-SKU layer, since this
		// file carries every SKU's terms at once instead of just one
		// product's.
		OnDemand map[string]map[string]rawOnDemandTerm `json:"OnDemand"`
		Reserved map[string]map[string]rawReservedTerm `json:"Reserved"`
	} `json:"terms"`
}

// bulkProductEntry is one SKU's entry in a bulk file's top-level "products"
// map — named (rather than anonymous) so test fixtures (bulk_fixtures_test.go)
// can construct one directly without duplicating an anonymous struct literal
// that has to match this one's fields/tags exactly to be assignable.
type bulkProductEntry struct {
	ProductFamily string            `json:"productFamily"`
	Attributes    map[string]string `json:"attributes"`
}

// injectProductFamilyAttribute copies every product's top-level
// ProductFamily into its own Attributes map under the "productFamily" key.
// AWS's GetProducts Filters treat "productFamily" as filterable exactly
// like any other attribute (termMatch("productFamily", "Storage") is valid
// and used by several fetchers this project already had, e.g.
// s3MonthlyPerGB), but a bulk file keeps ProductFamily as a sibling field of
// Attributes, not inside it (confirmed against the real ElastiCache
// download this session) — so a predicate written the same way
// (`a["productFamily"] == "Storage"`) would silently never match without
// this. Called once per file load (bulkClient.region), not once per query,
// since every products()/reservedProducts() predicate call for this file
// would otherwise need to special-case this one field.
func (f *bulkFile) injectProductFamilyAttribute() {
	for _, p := range f.Products {
		if p.Attributes == nil {
			continue
		}
		p.Attributes["productFamily"] = p.ProductFamily
	}
}

// rawProductFor reassembles sku's product+terms into the same rawProduct
// shape client.go's rawProductToProduct/rawProductToReservedProduct already
// know how to turn into a product — the join step a bulk file needs that a
// GetProducts response doesn't (its terms are already scoped to one SKU).
func (f *bulkFile) rawProductFor(sku string) (rawProduct, bool) {
	p, ok := f.Products[sku]
	if !ok {
		return rawProduct{}, false
	}
	var rp rawProduct
	rp.Product.ProductFamily = p.ProductFamily
	rp.Product.Attributes = p.Attributes
	rp.Terms.OnDemand = f.Terms.OnDemand[sku]
	rp.Terms.Reserved = f.Terms.Reserved[sku]
	return rp, true
}

// products returns every on-demand product in f whose attributes satisfy
// predicate, in the same []product shape client.go's getProducts (the
// GetProducts path) returns — so every downstream helper (firstPrice,
// cheapestTierDimension, findProduct, maxBeginRangeDimension,
// dimensionAtBeginRange, all in client.go) works identically regardless of
// which path produced the slice.
func (f *bulkFile) products(predicate func(attrs map[string]string) bool) []product {
	var out []product
	for sku, p := range f.Products {
		if !predicate(p.Attributes) {
			continue
		}
		rp, ok := f.rawProductFor(sku)
		if !ok {
			continue
		}
		if prod, ok := rawProductToProduct(rp); ok {
			out = append(out, prod)
		}
	}
	return out
}

// reservedProducts is products' Reserved-rate counterpart — the bulk-file
// equivalent of getReservedProducts (client.go).
func (f *bulkFile) reservedProducts(predicate func(attrs map[string]string) bool, leaseContractLength, offeringClass, purchaseOption string) []product {
	var out []product
	for sku, p := range f.Products {
		if !predicate(p.Attributes) {
			continue
		}
		rp, ok := f.rawProductFor(sku)
		if !ok {
			continue
		}
		if prod, ok := rawProductToReservedProduct(rp, leaseContractLength, offeringClass, purchaseOption); ok {
			out = append(out, prod)
		}
	}
	return out
}

// bulkGet issues one GET and returns its body, or an error for a
// non-200 response — the one place both index and region-file fetches
// funnel through.
func bulkGet(ctx context.Context, client bulkHTTPClient, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %s for %s", resp.Status, url)
	}
	return io.ReadAll(resp.Body)
}

// bulkIndexCache memoizes each service's region_index.json for the
// lifetime of one update-prices run: every region needs the same 62
// service indexes, so without this a 32-region run would refetch each
// index up to 32 times. Safe for concurrent use (fetchRegion's regions run
// as concurrent goroutines) — a race between two goroutines missing the
// cache for the same service just costs one duplicate ~KB-sized fetch, not
// a correctness bug, so this favors a simple mutex over a singleflight-style
// dedup.
type bulkIndexCache struct {
	mu      sync.Mutex
	indexes map[string]bulkRegionIndex
}

func newBulkIndexCache() *bulkIndexCache {
	return &bulkIndexCache{indexes: map[string]bulkRegionIndex{}}
}

func (c *bulkIndexCache) get(ctx context.Context, client bulkHTTPClient, serviceCode string) (bulkRegionIndex, error) {
	c.mu.Lock()
	idx, ok := c.indexes[serviceCode]
	c.mu.Unlock()
	if ok {
		return idx, nil
	}

	url := fmt.Sprintf("%s/offers/v1.0/aws/%s/current/region_index.json", bulkHost, serviceCode)
	body, err := bulkGet(ctx, client, url)
	if err != nil {
		return bulkRegionIndex{}, fmt.Errorf("%s: region index: %w", serviceCode, err)
	}
	if err := json.Unmarshal(body, &idx); err != nil {
		return bulkRegionIndex{}, fmt.Errorf("%s: region index: parse: %w", serviceCode, err)
	}

	c.mu.Lock()
	c.indexes[serviceCode] = idx
	c.mu.Unlock()
	return idx, nil
}

// ec2BulkGate serializes every region's AmazonEC2 bulk file download+parse
// across the whole update-prices run — the one exception to every other
// service's "just download it, it's small" treatment. Measured this
// session (real us-east-1 file, the largest region): a full products+terms
// decode is ~1.5GB peak heap and ~75s, entirely reasonable *one at a time*.
// fetchRegion normally runs DefaultConcurrency regions concurrently; without
// this gate, that many regions decoding their own ~50-480MB EC2 file at
// once would multiply peak memory by up to 6x (~9GB) for no benefit, since
// this is a one-time-per-run cost either way. Every other bulk service
// stays fully concurrent — only AmazonEC2 requests serialize through this.
type ec2BulkGate chan struct{}

func newEC2BulkGate() ec2BulkGate { return make(ec2BulkGate, 1) }
func (g ec2BulkGate) lock()       { g <- struct{}{} }
func (g ec2BulkGate) unlock()     { <-g }

// bulkClient is what every migrated service_*.go fetcher takes instead of
// getProductsAPI. One is created per region (see fetchRegion) — its files
// cache is therefore region-scoped and needs no locking, while its indexes
// cache is the run-wide *bulkIndexCache shared across every region's
// bulkClient. ec2Gate is likewise run-wide/shared — see its doc comment;
// nil is fine (region() simply skips gating) for tests and any caller that
// never requests "AmazonEC2".
type bulkClient struct {
	http    bulkHTTPClient
	indexes *bulkIndexCache
	files   map[string]*bulkFile // "serviceCode|region" -> that file
	ec2Gate ec2BulkGate
}

func newBulkClient(client bulkHTTPClient, indexes *bulkIndexCache, ec2Gate ec2BulkGate) *bulkClient {
	return &bulkClient{http: client, indexes: indexes, files: map[string]*bulkFile{}, ec2Gate: ec2Gate}
}

// region returns serviceCode's bulk price list for region, downloading and
// parsing it on first use and caching it for every subsequent call this
// bulkClient's owner makes for the same (serviceCode, region) pair (RDS
// alone needs the same file for ~19+ instance classes × on-demand +
// reserved + a Multi-AZ benchmark call — without this cache that's dozens
// of redundant downloads of the same ~27MB file). Keyed by serviceCode+
// region together, not serviceCode alone: a handful of fetchers
// (route53HostedZoneMonthly, route53HealthCheckMonthly, cloudFrontPerGBOut)
// always pass the synthetic pseudo-region "aws-other" regardless of the
// region this bulkClient otherwise represents, since their rate isn't
// AWS-region-scoped at all — caching by serviceCode alone caused a real bug
// this session: an earlier aws-other fetch for AmazonRoute53 got returned
// to route53ResolverEndpointHourly's later real-region request for the
// same service code, silently serving it the wrong file.
func (bc *bulkClient) region(ctx context.Context, serviceCode, region string) (*bulkFile, error) {
	cacheKey := serviceCode + "|" + region
	if f, ok := bc.files[cacheKey]; ok {
		return f, nil
	}

	if serviceCode == "AmazonEC2" && bc.ec2Gate != nil {
		// Diagnostic-only timing/memory logging around the single most
		// expensive fetch this package makes (see this file's top-of-file
		// doc comment: 47-480MB per region, unmarshaled whole, "the memory
		// spike a plain json.Unmarshal causes at that size") -- added after
		// two 2026-08-21 CI runs of update-prices.yml sat completely silent
		// (no per-region OnProgress output at all) for 18-20 minutes before
		// being killed, with no equivalent slowness in a local run,
		// consistent with this specific step either running much slower on
		// a shared CI runner or hitting a memory ceiling there. Always-on
		// (not env-gated): ec2Gate is only ever non-nil during
		// generate-prices/UpdateCatalog, never during a normal end-user
		// analyze/ci run, so this has zero effect on any other invocation.
		waitStart := time.Now()
		bc.ec2Gate.lock()
		defer bc.ec2Gate.unlock()
		// Confirmed the real cause of two 2026-08-21 CI runs getting killed
		// (SIGTERM) partway through a full 32-region run: Go's runtime
		// doesn't return freed heap memory to the OS on its own timeline --
		// runtime.MemStats.Sys climbed monotonically region over region
		// (36MB -> 10GB+ by the 5th/6th region) even though HeapAlloc itself
		// fluctuated normally (the GC WAS collecting each region's now-dead
		// ~1-1.5GB EC2 bulkFile, the OS just never got that memory back),
		// eventually exceeding the CI runner's real memory ceiling with no
		// error from this program at all -- a bare kill. debug.FreeOSMemory
		// forces both a GC pass and returning freed pages to the OS, run
		// right as each region acquires the gate (i.e. right before it adds
		// its own ~1-1.5GB) so the process's baseline resets instead of
		// ratcheting upward run-wide. A local run never showed this because
		// a dev machine's available RAM (tens of GB) never got close to
		// whatever ceiling the CI runner actually has.
		debug.FreeOSMemory()
		var mBefore runtime.MemStats
		runtime.ReadMemStats(&mBefore)
		fmt.Fprintf(os.Stderr, "  [ec2] %s: acquired gate after %s wait (heap=%dMB, sys=%dMB)\n",
			region, time.Since(waitStart).Round(time.Second), mBefore.HeapAlloc>>20, mBefore.Sys>>20)
		fetchStart := time.Now()
		defer func() {
			var mAfter runtime.MemStats
			runtime.ReadMemStats(&mAfter)
			fmt.Fprintf(os.Stderr, "  [ec2] %s: fetch+decode took %s (heap=%dMB, sys=%dMB)\n",
				region, time.Since(fetchStart).Round(time.Second), mAfter.HeapAlloc>>20, mAfter.Sys>>20)
		}()
		// Re-check: another call into this exact bulkClient could have
		// populated the cache while this call waited for the gate (not
		// possible across different regions' bulkClients today, since each
		// is only ever used by its own region's single-goroutine fetchRegion
		// call, but cheap to guard rather than assume).
		if f, ok := bc.files[cacheKey]; ok {
			return f, nil
		}
	}

	idx, err := bc.indexes.get(ctx, bc.http, serviceCode)
	if err != nil {
		return nil, err
	}
	entry, ok := idx.Regions[region]
	if !ok {
		// "not found" (not just "no bulk price list") deliberately matches
		// the phrase isConfirmedUnavailable/hasRetriableWarning (region.go)
		// already key off of everywhere else in this package: AWS's index
		// itself was fetched successfully and simply has no entry for this
		// region, the same "genuinely doesn't exist here" signal as an
		// empty GetProducts result — not a transient failure worth
		// retrying. Confirmed against real data this session: AmazonECRPublic
		// has no ap-southeast-1 entry in its region_index.json at all.
		return nil, fmt.Errorf("%s: no bulk price list found for region %s", serviceCode, region)
	}

	body, err := bulkGet(ctx, bc.http, bulkHost+entry.CurrentVersionURL)
	if err != nil {
		return nil, fmt.Errorf("%s/%s: %w", serviceCode, region, err)
	}
	var f bulkFile
	if err := json.Unmarshal(body, &f); err != nil {
		return nil, fmt.Errorf("%s/%s: parse: %w", serviceCode, region, err)
	}
	f.injectProductFamilyAttribute()

	bc.files[cacheKey] = &f
	return &f, nil
}
