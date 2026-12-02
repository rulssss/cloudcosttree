package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// bulkFileToJSON round-trips f through JSON the way a real bulk download
// would arrive over the wire, so tests exercise the actual Unmarshal path
// (bulkClient.region), not just in-memory struct construction.
func bulkFileToJSON(t *testing.T, f *bulkFile) string {
	t.Helper()
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("marshal bulkFile fixture: %v", err)
	}
	return string(data)
}

// fakeBulkHTTPClient serves canned responses keyed by exact URL, so
// bulk.go's fetch/parse/cache logic can be exercised without a real network
// call — the bulkHTTPClient equivalent of fakeGetProductsClient.
type fakeBulkHTTPClient struct {
	responses map[string]fakeBulkResponse
	calls     []string // every URL requested, in order — lets tests assert on caching (no duplicate fetch)
}

type fakeBulkResponse struct {
	status int
	body   string
}

func (f *fakeBulkHTTPClient) Do(req *http.Request) (*http.Response, error) {
	f.calls = append(f.calls, req.URL.String())
	resp, ok := f.responses[req.URL.String()]
	if !ok {
		return nil, fmt.Errorf("fakeBulkHTTPClient: no response registered for %s", req.URL.String())
	}
	return &http.Response{
		StatusCode: resp.status,
		Status:     http.StatusText(resp.status),
		Body:       io.NopCloser(strings.NewReader(resp.body)),
	}, nil
}

func regionIndexJSON(regions map[string]string) string {
	var b strings.Builder
	b.WriteString(`{"regions":{`)
	first := true
	for region, url := range regions {
		if !first {
			b.WriteString(",")
		}
		first = false
		fmt.Fprintf(&b, `%q:{"regionCode":%q,"currentVersionUrl":%q}`, region, region, url)
	}
	b.WriteString("}}")
	return b.String()
}

func TestBulkClientRegionFetchesAndParses(t *testing.T) {
	indexURL := bulkHost + "/offers/v1.0/aws/AmazonRDS/current/region_index.json"
	fileURL := bulkHost + "/offers/v1.0/aws/AmazonRDS/20260101000000/us-east-1/index.json"

	fixture := newBulkFileFixture(bulkFixtureProduct{
		productFamily: "Database Instance",
		attributes:    map[string]string{"regionCode": "us-east-1", "instanceType": "db.t3.micro"},
		onDemand:      []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.017"}},
	})
	fileBody := bulkFileToJSON(t, fixture)

	fake := &fakeBulkHTTPClient{responses: map[string]fakeBulkResponse{
		indexURL: {status: 200, body: regionIndexJSON(map[string]string{"us-east-1": "/offers/v1.0/aws/AmazonRDS/20260101000000/us-east-1/index.json"})},
		fileURL:  {status: 200, body: fileBody},
	}}

	bc := newBulkClient(fake, newBulkIndexCache(), nil)
	f, err := bc.region(context.Background(), "AmazonRDS", "us-east-1")
	if err != nil {
		t.Fatalf("region: %v", err)
	}
	products := f.products(func(a map[string]string) bool { return a["instanceType"] == "db.t3.micro" })
	price, ok := firstPrice(products)
	if !ok || price != 0.017 {
		t.Errorf("price = %v, ok = %v, want 0.017, true", price, ok)
	}
}

func TestBulkClientCachesFileWithinRegion(t *testing.T) {
	indexURL := bulkHost + "/offers/v1.0/aws/AmazonRDS/current/region_index.json"
	fileURL := bulkHost + "/offers/v1.0/aws/AmazonRDS/20260101000000/us-east-1/index.json"

	fixture := newBulkFileFixture(bulkFixtureProduct{attributes: map[string]string{"instanceType": "db.t3.micro"}})
	fake := &fakeBulkHTTPClient{responses: map[string]fakeBulkResponse{
		indexURL: {status: 200, body: regionIndexJSON(map[string]string{"us-east-1": "/offers/v1.0/aws/AmazonRDS/20260101000000/us-east-1/index.json"})},
		fileURL:  {status: 200, body: bulkFileToJSON(t, fixture)},
	}}

	bc := newBulkClient(fake, newBulkIndexCache(), nil)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if _, err := bc.region(ctx, "AmazonRDS", "us-east-1"); err != nil {
			t.Fatalf("region call %d: %v", i, err)
		}
	}

	if len(fake.calls) != 2 {
		t.Errorf("HTTP calls = %d (%v), want exactly 2 (one region_index.json + one region file), repeated region() calls for the same service should hit the cache", len(fake.calls), fake.calls)
	}
}

func TestBulkIndexCacheSharedAcrossRegions(t *testing.T) {
	indexURL := bulkHost + "/offers/v1.0/aws/AmazonRDS/current/region_index.json"
	fileURLEast := bulkHost + "/offers/v1.0/aws/AmazonRDS/20260101000000/us-east-1/index.json"
	fileURLWest := bulkHost + "/offers/v1.0/aws/AmazonRDS/20260101000000/eu-west-1/index.json"

	fixture := newBulkFileFixture(bulkFixtureProduct{attributes: map[string]string{"instanceType": "db.t3.micro"}})
	fake := &fakeBulkHTTPClient{responses: map[string]fakeBulkResponse{
		indexURL: {status: 200, body: regionIndexJSON(map[string]string{
			"us-east-1": "/offers/v1.0/aws/AmazonRDS/20260101000000/us-east-1/index.json",
			"eu-west-1": "/offers/v1.0/aws/AmazonRDS/20260101000000/eu-west-1/index.json",
		})},
		fileURLEast: {status: 200, body: bulkFileToJSON(t, fixture)},
		fileURLWest: {status: 200, body: bulkFileToJSON(t, fixture)},
	}}

	shared := newBulkIndexCache()
	ctx := context.Background()
	// Two different bulkClients (as fetchRegion creates one per region),
	// sharing the same *bulkIndexCache — the index should be fetched once,
	// not once per region.
	bc1 := newBulkClient(fake, shared, nil)
	bc2 := newBulkClient(fake, shared, nil)
	if _, err := bc1.region(ctx, "AmazonRDS", "us-east-1"); err != nil {
		t.Fatalf("bc1.region: %v", err)
	}
	if _, err := bc2.region(ctx, "AmazonRDS", "eu-west-1"); err != nil {
		t.Fatalf("bc2.region: %v", err)
	}

	indexCalls := 0
	for _, u := range fake.calls {
		if u == indexURL {
			indexCalls++
		}
	}
	if indexCalls != 1 {
		t.Errorf("region_index.json fetched %d times across two bulkClients sharing one *bulkIndexCache, want exactly 1", indexCalls)
	}
}

func TestBulkClientRegionErrorsForUnknownRegion(t *testing.T) {
	indexURL := bulkHost + "/offers/v1.0/aws/AmazonRDS/current/region_index.json"
	fake := &fakeBulkHTTPClient{responses: map[string]fakeBulkResponse{
		indexURL: {status: 200, body: regionIndexJSON(map[string]string{"us-east-1": "/offers/v1.0/aws/AmazonRDS/x/us-east-1/index.json"})},
	}}

	bc := newBulkClient(fake, newBulkIndexCache(), nil)
	if _, err := bc.region(context.Background(), "AmazonRDS", "ap-south-2"); err == nil {
		t.Fatal("region() = nil error, want an error for a region absent from the index")
	}
}

func TestBulkClientRegionErrorsOnNon200(t *testing.T) {
	indexURL := bulkHost + "/offers/v1.0/aws/AmazonRDS/current/region_index.json"
	fake := &fakeBulkHTTPClient{responses: map[string]fakeBulkResponse{
		indexURL: {status: 500, body: "internal error"},
	}}

	bc := newBulkClient(fake, newBulkIndexCache(), nil)
	if _, err := bc.region(context.Background(), "AmazonRDS", "us-east-1"); err == nil {
		t.Fatal("region() = nil error, want an error for a non-200 region_index.json response")
	}
}

// TestBulkClientRegionCachesPerServiceAndRegion is a regression test for a
// real bug found this session: bc.files used to be keyed by serviceCode
// alone, so a fetcher requesting the synthetic pseudo-region "aws-other"
// for a service (e.g. route53HostedZoneMonthly) poisoned the cache for a
// later fetcher requesting the same service's real-region file (e.g.
// route53ResolverEndpointHourly) within the same bulkClient — the second
// call silently got served the first call's aws-other data instead of
// fetching its own region's file.
func TestBulkClientRegionCachesPerServiceAndRegion(t *testing.T) {
	indexURL := bulkHost + "/offers/v1.0/aws/AmazonRoute53/current/region_index.json"
	awsOtherURL := bulkHost + "/offers/v1.0/aws/AmazonRoute53/x/aws-other/index.json"
	usEastURL := bulkHost + "/offers/v1.0/aws/AmazonRoute53/x/us-east-1/index.json"

	awsOtherFixture := newBulkFileFixture(bulkFixtureProduct{
		attributes: map[string]string{"usagetype": "HostedZone"},
		onDemand:   []fixtureDimension{{unit: "Count", beginRange: "0", endRange: "Inf", usd: "0.50"}},
	})
	usEastFixture := newBulkFileFixture(bulkFixtureProduct{
		attributes: map[string]string{"usagetype": "ResolverNetworkInterface", "regionCode": "us-east-1"},
		onDemand:   []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.125"}},
	})

	fake := &fakeBulkHTTPClient{responses: map[string]fakeBulkResponse{
		indexURL: {status: 200, body: regionIndexJSON(map[string]string{
			"aws-other": "/offers/v1.0/aws/AmazonRoute53/x/aws-other/index.json",
			"us-east-1": "/offers/v1.0/aws/AmazonRoute53/x/us-east-1/index.json",
		})},
		awsOtherURL: {status: 200, body: bulkFileToJSON(t, awsOtherFixture)},
		usEastURL:   {status: 200, body: bulkFileToJSON(t, usEastFixture)},
	}}

	bc := newBulkClient(fake, newBulkIndexCache(), nil)
	ctx := context.Background()

	// aws-other first (as route53HostedZoneMonthly would do)...
	globalFile, err := bc.region(ctx, "AmazonRoute53", "aws-other")
	if err != nil {
		t.Fatalf("region(aws-other): %v", err)
	}
	if _, ok := globalFile.Products["SKU0"]; !ok {
		t.Fatalf("aws-other file missing its own product")
	}

	// ...then the real region (as route53ResolverEndpointHourly would do)
	// within the same bulkClient. Before the fix, this returned the
	// aws-other file instead of fetching us-east-1's.
	regionalFile, err := bc.region(ctx, "AmazonRoute53", "us-east-1")
	if err != nil {
		t.Fatalf("region(us-east-1): %v", err)
	}
	products := regionalFile.products(func(a map[string]string) bool {
		return a["regionCode"] == "us-east-1" && a["usagetype"] == "ResolverNetworkInterface"
	})
	if len(products) != 1 {
		t.Errorf("region(us-east-1) returned %d matching products, want 1 -- got the wrong (aws-other) file if 0", len(products))
	}
}

// blockingBulkHTTPClient wraps fakeBulkHTTPClient but, for one designated
// URL, signals on started when a request for it arrives and then blocks
// until release is closed before actually responding — lets a test
// deterministically prove two goroutines' fetches don't overlap, instead of
// inferring it from wall-clock timing.
type blockingBulkHTTPClient struct {
	*fakeBulkHTTPClient
	blockURL string
	started  chan string
	release  chan struct{}
}

func (f *blockingBulkHTTPClient) Do(req *http.Request) (*http.Response, error) {
	if req.URL.String() == f.blockURL {
		f.started <- req.URL.String()
		<-f.release
	}
	return f.fakeBulkHTTPClient.Do(req)
}

// TestEC2BulkGateSerializesAcrossBulkClients confirms ec2Gate actually
// blocks a second region's AmazonEC2 fetch until the first's completes —
// the mechanism the whole EC2 migration's memory-safety argument depends
// on (see ec2BulkGate's doc comment: ~1.5GB peak decoding one region's
// file; DefaultConcurrency regions decoding concurrently would multiply
// that unless something stops them).
func TestEC2BulkGateSerializesAcrossBulkClients(t *testing.T) {
	indexURL := bulkHost + "/offers/v1.0/aws/AmazonEC2/current/region_index.json"
	fileURLA := bulkHost + "/offers/v1.0/aws/AmazonEC2/x/region-a/index.json"
	fileURLB := bulkHost + "/offers/v1.0/aws/AmazonEC2/x/region-b/index.json"

	fixture := newBulkFileFixture(bulkFixtureProduct{attributes: map[string]string{"instanceType": "m5.large"}})
	base := &fakeBulkHTTPClient{responses: map[string]fakeBulkResponse{
		indexURL: {status: 200, body: regionIndexJSON(map[string]string{
			"region-a": "/offers/v1.0/aws/AmazonEC2/x/region-a/index.json",
			"region-b": "/offers/v1.0/aws/AmazonEC2/x/region-b/index.json",
		})},
		fileURLA: {status: 200, body: bulkFileToJSON(t, fixture)},
		fileURLB: {status: 200, body: bulkFileToJSON(t, fixture)},
	}}
	fake := &blockingBulkHTTPClient{
		fakeBulkHTTPClient: base,
		blockURL:           fileURLA,
		started:            make(chan string, 1),
		release:            make(chan struct{}),
	}

	indexes := newBulkIndexCache()
	gate := newEC2BulkGate()
	ctx := context.Background()

	doneA := make(chan struct{})
	doneB := make(chan struct{})

	go func() {
		bc := newBulkClient(fake, indexes, gate)
		if _, err := bc.region(ctx, "AmazonEC2", "region-a"); err != nil {
			t.Errorf("region-a: %v", err)
		}
		close(doneA)
	}()

	<-fake.started // region-a is now inside its (blocked) file fetch, holding the gate

	go func() {
		bc := newBulkClient(fake, indexes, gate)
		if _, err := bc.region(ctx, "AmazonEC2", "region-b"); err != nil {
			t.Errorf("region-b: %v", err)
		}
		close(doneB)
	}()

	select {
	case <-doneB:
		t.Fatal("region-b's fetch completed while region-a was still holding ec2Gate -- not serialized")
	case <-time.After(50 * time.Millisecond):
		// expected: region-b is still blocked waiting for the gate
	}

	close(fake.release) // let region-a finish, releasing the gate
	<-doneA
	<-doneB
}

func TestBulkFileReservedProductsMatchesExactTerm(t *testing.T) {
	fixture := newBulkFileFixture(bulkFixtureProduct{
		attributes: map[string]string{"instanceType": "db.t3.micro"},
		reserved: &bulkFixtureReservedTerm{
			leaseContractLength: "1yr", offeringClass: "standard", purchaseOption: "No Upfront", hourlyUSD: "0.012",
		},
	}, bulkFixtureProduct{
		sku:        "SKU_WRONG_TERM",
		attributes: map[string]string{"instanceType": "db.t3.micro"},
		reserved: &bulkFixtureReservedTerm{
			leaseContractLength: "3yr", offeringClass: "standard", purchaseOption: "All Upfront", hourlyUSD: "999",
		},
	})

	products := fixture.reservedProducts(func(a map[string]string) bool {
		return a["instanceType"] == "db.t3.micro"
	}, "1yr", "standard", "No Upfront")

	price, ok := firstPrice(products)
	if !ok || price != 0.012 {
		t.Errorf("price = %v, ok = %v, want 0.012, true (must pick the matching term, not the 3yr/All Upfront one)", price, ok)
	}
}
