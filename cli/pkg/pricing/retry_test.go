package pricing

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

const transientWarning = "us-east-1: ec2 vcpu: fetch https://pricing.us-east-1.amazonaws.com/x: read tcp 10.0.0.1:443: connection reset by peer"

// stubFetcher behaves like fetchRegion (clone the base, rebuild the
// per-key tables) and returns, on the n-th call for a region, the EC2 rows
// and warnings scripted for that call.
type stubFetcher struct {
	mu    sync.Mutex
	calls map[string]int
	plan  map[string][]stubPass
	// onCall runs before the n-th call returns (e.g. to expire the ctx).
	onCall func(region string, n int)
}

type stubPass struct {
	ec2      map[string]float64
	reserved map[string]float64
	rds      map[string]float64
	rdsByEng map[string]map[string]float64
	warnings []string
}

func (s *stubFetcher) fetch(ctx context.Context, region string, base cost.RegionalPrices) (cost.RegionalPrices, []string, []string) {
	s.mu.Lock()
	s.calls[region]++
	n := s.calls[region]
	s.mu.Unlock()
	out := cloneRegionalPrices(base)
	resetPerKeyMaps(&out)
	p := s.plan[region][n-1]
	for k, v := range p.ec2 {
		out.EC2Hourly[k] = v
	}
	for k, v := range p.reserved {
		out.EC2ReservedHourly[k] = v
	}
	for k, v := range p.rds {
		out.RDSInstanceHourly[k] = v
	}
	for eng, m := range p.rdsByEng {
		out.RDSInstanceHourlyByEngine[eng] = map[string]float64{}
		for k, v := range m {
			out.RDSInstanceHourlyByEngine[eng][k] = v
		}
	}
	restored := restoreEmptyMaps(&out, base)
	fetchFallbackResourceHourly(&out) // same order as fetchRegion
	if s.onCall != nil {
		s.onCall(region, n)
	}
	return out, p.warnings, restored
}

func newStub(t *testing.T, plan map[string][]stubPass) *stubFetcher {
	old := retryBackoffUnit
	retryBackoffUnit = time.Millisecond
	t.Cleanup(func() { retryBackoffUnit = old })
	return &stubFetcher{calls: map[string]int{}, plan: plan}
}

// The 2026-12-20 incident: passes 1 and 2 fetched us-east-1 completely,
// pass 3 got only part of it before failing, and pass 3's partial tables
// replaced the complete ones.
func TestRetryPassKeepsWhatEarlierPassesFetched(t *testing.T) {
	full := map[string]float64{"c7i.large": 0.08925, "m5.large": 0.096, "t3.micro": 0.0104}
	stub := newStub(t, map[string][]stubPass{"us-east-1": {
		{ec2: full, rdsByEng: map[string]map[string]float64{"mysql": {"db.t3.micro": 0.017, "db.m5.large": 0.171}}, warnings: []string{transientWarning}},
		{ec2: full, rdsByEng: map[string]map[string]float64{"mysql": {"db.t3.micro": 0.017, "db.m5.large": 0.171}}, warnings: []string{transientWarning}},
		{ec2: map[string]float64{"t3.micro": 0.0104}, rdsByEng: map[string]map[string]float64{"mysql": {"db.t3.micro": 0.017}}, warnings: []string{transientWarning}},
	}})
	catalog := map[string]cost.RegionalPrices{}

	if _, err := fetchRegionsWithRetry(context.Background(), []string{"us-east-1"}, catalog, stub.fetch, nil); err != nil {
		t.Fatal(err)
	}
	if stub.calls["us-east-1"] != 3 {
		t.Fatalf("calls = %d, want 3 passes", stub.calls["us-east-1"])
	}
	got := catalog["us-east-1"]
	for k, v := range full {
		if got.EC2Hourly[k] != v {
			t.Errorf("EC2Hourly[%s] = %v, want %v (fetched by passes 1-2, lost by pass 3)", k, got.EC2Hourly[k], v)
		}
	}
	if got.RDSInstanceHourlyByEngine["mysql"]["db.m5.large"] != 0.171 {
		t.Errorf("nested table lost an earlier-pass key: %v", got.RDSInstanceHourlyByEngine)
	}
}

// Keeping earlier passes must not bring back what the OLD catalog had and
// AWS no longer publishes (the reason tables are rebuilt, 2026-12-02).
func TestRetryDoesNotResurrectOldCatalogRows(t *testing.T) {
	stub := newStub(t, map[string][]stubPass{"us-east-1": {
		{ec2: map[string]float64{"m5.large": 0.096, "t3.micro": 0.0104}, warnings: []string{transientWarning}},
		{ec2: map[string]float64{"m5.large": 0.096}},
	}})
	catalog := map[string]cost.RegionalPrices{"us-east-1": {EC2Hourly: map[string]float64{"g4ad.2xlarge": 0.54, "m5.large": 0.09}}}

	if _, err := fetchRegionsWithRetry(context.Background(), []string{"us-east-1"}, catalog, stub.fetch, nil); err != nil {
		t.Fatal(err)
	}
	got := catalog["us-east-1"].EC2Hourly
	if _, stale := got["g4ad.2xlarge"]; stale {
		t.Errorf("g4ad.2xlarge came back from the old catalog: %v", got)
	}
	if got["m5.large"] != 0.096 || got["t3.micro"] != 0.0104 {
		t.Errorf("EC2Hourly = %v, want this run's m5.large 0.096 and pass 1's t3.micro", got)
	}
}

// A region whose only warnings are "not sold here" is fetched once; only
// regions with a transient-looking warning get another pass.
func TestOnlyTransientRegionsAreRetried(t *testing.T) {
	stub := newStub(t, map[string][]stubPass{
		"me-south-1": {{ec2: map[string]float64{"m5.large": 0.11}, warnings: []string{
			"me-south-1: ec2 t3a.medium: no on-demand price found for t3a.medium/Linux in me-south-1",
			"me-south-1: ec2 dedicated m4.large: no dedicated-tenancy on-demand price found for m4.large in me-south-1",
			"me-south-1: rds multi-az: no Single-AZ reference price for db.t3.micro/mysql in me-south-1",
		}}},
		"us-east-1": {
			{ec2: map[string]float64{"m5.large": 0.096}, warnings: []string{transientWarning}},
			{ec2: map[string]float64{"m5.large": 0.096}},
		},
	})
	warnings, err := fetchRegionsWithRetry(context.Background(), []string{"me-south-1", "us-east-1"}, map[string]cost.RegionalPrices{}, stub.fetch, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stub.calls["me-south-1"] != 1 || stub.calls["us-east-1"] != 2 {
		t.Errorf("calls = %v, want me-south-1 once and us-east-1 twice", stub.calls)
	}
	if len(warnings) != 3 {
		t.Errorf("final warnings = %v, want me-south-1's 3 permanent ones", warnings)
	}
}

// Out of time during the first pass: some region never finished once, so
// the run fails and nothing is written.
func TestTimeLimitInFirstPassIsAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stub := newStub(t, map[string][]stubPass{"us-east-1": {{ec2: map[string]float64{"t3.micro": 0.0104}, warnings: []string{"us-east-1: ec2 m5.large: context deadline exceeded"}}}})
	stub.onCall = func(string, int) { cancel() }

	_, err := fetchRegionsWithRetry(ctx, []string{"us-east-1"}, map[string]cost.RegionalPrices{}, stub.fetch, nil)
	if err == nil || !strings.Contains(err.Error(), "ran out of time") {
		t.Fatalf("err = %v, want a time-limit error", err)
	}
}

// Out of time during a retry is an error too: a region may still have the
// gap the retry was meant to fill, and a partial catalog is never written.
func TestTimeLimitInRetryPassIsAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stub := newStub(t, map[string][]stubPass{"us-east-1": {
		{ec2: map[string]float64{"m5.large": 0.096}, warnings: []string{transientWarning}},
		{ec2: map[string]float64{"m5.large": 0.096}, warnings: []string{"us-east-1: ec2 c7i.large: context deadline exceeded"}},
	}})
	stub.onCall = func(_ string, n int) {
		if n == 2 {
			cancel()
		}
	}
	warnings, err := fetchRegionsWithRetry(ctx, []string{"us-east-1"}, map[string]cost.RegionalPrices{}, stub.fetch, nil)
	if err == nil || !strings.Contains(err.Error(), "ran out of time during pass 2") {
		t.Fatalf("err = %v, want a time-limit error in pass 2", err)
	}
	// Returned with the error, so generate-prices can still write its log.
	if !strings.Contains(strings.Join(warnings, "\n"), "c7i.large: context deadline exceeded") {
		t.Errorf("warnings = %v, want the latest pass's warnings returned with the error", warnings)
	}
}

// The fallback rates fetchRegion derives from the tables (resource_hourly
// "rds" = the smallest RDS class) must agree with the merged tables, not
// with the partial ones of the retry pass alone.
func TestRetryRecomputesFallbacksAfterMerge(t *testing.T) {
	stub := newStub(t, map[string][]stubPass{"us-east-1": {
		{rds: map[string]float64{"db.t4g.micro": 0.016, "db.t3.micro": 0.017}, warnings: []string{transientWarning}},
		{rds: map[string]float64{"db.t3.micro": 0.017}},
	}})
	catalog := map[string]cost.RegionalPrices{}

	if _, err := fetchRegionsWithRetry(context.Background(), []string{"us-east-1"}, catalog, stub.fetch, nil); err != nil {
		t.Fatal(err)
	}
	got := catalog["us-east-1"]
	if got.RDSInstanceHourly["db.t4g.micro"] != 0.016 {
		t.Fatalf("RDSInstanceHourly = %v, want pass 1's db.t4g.micro kept", got.RDSInstanceHourly)
	}
	if got.ResourceHourly["rds"] != 0.016 || got.ResourceHourly["rds_cluster"] != 0.016 {
		t.Errorf("ResourceHourly rds/rds_cluster = %v/%v, want db.t4g.micro's 0.016 (derived from the merged table)", got.ResourceHourly["rds"], got.ResourceHourly["rds_cluster"])
	}
}

// A table whose download failed in pass 1 is refilled from the OLD catalog
// (restoreEmptyMaps); when pass 2 fetches it, the old rows must not be
// merged back: g4ad Reserved rates AWS withdrew stay out (review of this
// fix, 2026-12-21).
func TestRetryDoesNotMergeTablesRestoredFromOldCatalog(t *testing.T) {
	stub := newStub(t, map[string][]stubPass{"us-east-1": {
		{ec2: map[string]float64{"m5.large": 0.096}, warnings: []string{transientWarning}}, // reserved file failed: empty → restored
		{ec2: map[string]float64{"m5.large": 0.096}, reserved: map[string]float64{"m5.large": 0.061}},
	}})
	catalog := map[string]cost.RegionalPrices{"us-east-1": {
		EC2Hourly:         map[string]float64{"m5.large": 0.09},
		EC2ReservedHourly: map[string]float64{"g4ad.2xlarge": 0.34094, "m5.large": 0.06},
	}}

	if _, err := fetchRegionsWithRetry(context.Background(), []string{"us-east-1"}, catalog, stub.fetch, nil); err != nil {
		t.Fatal(err)
	}
	got := catalog["us-east-1"].EC2ReservedHourly
	if _, stale := got["g4ad.2xlarge"]; stale {
		t.Errorf("g4ad.2xlarge reserved came back from the old catalog via the retry merge: %v", got)
	}
	if got["m5.large"] != 0.061 {
		t.Errorf("EC2ReservedHourly = %v, want pass 2's fresh m5.large 0.061", got)
	}
}

// Restored in pass 1 (old), restored again in pass 2 (still old), fetched
// in pass 3: the merge must still skip it.
func TestRestoredTableStaysOldAcrossPasses(t *testing.T) {
	stub := newStub(t, map[string][]stubPass{"us-east-1": {
		{ec2: map[string]float64{"m5.large": 0.096}, warnings: []string{transientWarning}},
		{ec2: map[string]float64{"m5.large": 0.096}, warnings: []string{transientWarning}},
		{ec2: map[string]float64{"m5.large": 0.096}, reserved: map[string]float64{"m5.large": 0.061}},
	}})
	catalog := map[string]cost.RegionalPrices{"us-east-1": {EC2ReservedHourly: map[string]float64{"g4ad.2xlarge": 0.34094}}}

	if _, err := fetchRegionsWithRetry(context.Background(), []string{"us-east-1"}, catalog, stub.fetch, nil); err != nil {
		t.Fatal(err)
	}
	if _, stale := catalog["us-east-1"].EC2ReservedHourly["g4ad.2xlarge"]; stale {
		t.Errorf("old row survived three passes: %v", catalog["us-east-1"].EC2ReservedHourly)
	}
}

func TestPermanentWarningClassification(t *testing.T) {
	permanent := []string{
		"me-south-1: ec2 t3a.medium: no on-demand price found for t3a.medium/Linux in me-south-1",
		"eu-west-1: rds: no on-demand price found for RDS db.x2g.large/aurora-mysql/Multi-AZ in eu-west-1",
		"ap-east-2: sagemaker: no SageMaker endpoint instance prices found in ap-east-2",
		"ca-west-1: rds multi-az: no Single-AZ reference price for db.t3.micro/postgres in ca-west-1",
		"us-east-1: lb: lcu price tiers: 2 matching AWS products with different prices in us-east-1 (ambiguous filter)",
		"t3.micro: not found in us-east-1",
		"eu-south-2: dax_node_hourly: nothing fetched this run, previous prices kept",
	}
	for _, w := range permanent {
		if hasRetriableWarning([]string{w}) {
			t.Errorf("retriable: %q, want permanent", w)
		}
	}
	transient := []string{
		transientWarning,
		"us-east-1: ec2 m5.large: context deadline exceeded",
		"us-west-2: AmazonEC2/us-west-2: fetch https://pricing.us-east-1.amazonaws.com/x: unexpected status Service Unavailable",
		"eu-west-1: s3: read response from https://x: unexpected EOF",
		"us-east-1: ec2 vcpu: fetch https://x: dial tcp: lookup pricing.us-east-1.amazonaws.com: no such host",
	}
	for _, w := range transient {
		if !hasRetriableWarning([]string{w}) {
			t.Errorf("permanent: %q, want retriable", w)
		}
	}
}
