package pricing

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

func TestMarkResourceUnavailableAddsKeyAndDeletesRate(t *testing.T) {
	out := &cost.RegionalPrices{
		ResourceHourly: map[string]float64{"managed_grafana": 0.1},
	}
	markResourceUnavailable(out, "managed_grafana")

	if _, ok := out.ResourceHourly["managed_grafana"]; ok {
		t.Error("ResourceHourly still has the key after marking it unavailable")
	}
	if len(out.UnavailableResourceTypes) != 1 || out.UnavailableResourceTypes[0] != "managed_grafana" {
		t.Errorf("UnavailableResourceTypes = %v, want [managed_grafana]", out.UnavailableResourceTypes)
	}
}

func TestMarkResourceUnavailableIsIdempotent(t *testing.T) {
	out := &cost.RegionalPrices{ResourceHourly: map[string]float64{}}
	markResourceUnavailable(out, "x")
	markResourceUnavailable(out, "x")

	if len(out.UnavailableResourceTypes) != 1 {
		t.Errorf("UnavailableResourceTypes = %v, want exactly one entry after marking the same key twice", out.UnavailableResourceTypes)
	}
}

func TestMarkResourceAvailableRemovesKey(t *testing.T) {
	out := &cost.RegionalPrices{UnavailableResourceTypes: []string{"a", "b", "c"}}
	markResourceAvailable(out, "b")

	want := []string{"a", "c"}
	if !reflect.DeepEqual(out.UnavailableResourceTypes, want) {
		t.Errorf("UnavailableResourceTypes = %v, want %v", out.UnavailableResourceTypes, want)
	}
}

func TestMarkResourceAvailableNoopWhenAbsent(t *testing.T) {
	out := &cost.RegionalPrices{UnavailableResourceTypes: []string{"a", "b"}}
	markResourceAvailable(out, "not-there")

	want := []string{"a", "b"}
	if !reflect.DeepEqual(out.UnavailableResourceTypes, want) {
		t.Errorf("UnavailableResourceTypes = %v, want unchanged %v", out.UnavailableResourceTypes, want)
	}
}

func TestHasRetriableWarning(t *testing.T) {
	if hasRetriableWarning([]string{"t3.micro: not found in us-east-1"}) {
		t.Error("a plain 'not found' warning should not be considered retriable")
	}
	if hasRetriableWarning(nil) {
		t.Error("no warnings at all should not be retriable")
	}
	if !hasRetriableWarning([]string{"us-east-1: throttled by AWS"}) {
		t.Error("a non-'not found' warning should be considered retriable")
	}
	if !hasRetriableWarning([]string{"t3.micro: not found in us-east-1", "connection reset"}) {
		t.Error("any non-'not found' warning in the slice should make the whole slice retriable")
	}
}

func TestCloneMapIsIndependentCopy(t *testing.T) {
	original := map[string]float64{"a": 1, "b": 2}
	clone := cloneMap(original)

	if !reflect.DeepEqual(clone, original) {
		t.Fatalf("clone = %v, want equal to original %v", clone, original)
	}
	clone["a"] = 999
	if original["a"] != 1 {
		t.Error("mutating the clone affected the original map")
	}
}

func TestCloneMapNil(t *testing.T) {
	clone := cloneMap(nil)
	if clone == nil {
		t.Error("cloneMap(nil) = nil, want a non-nil empty map")
	}
	if len(clone) != 0 {
		t.Errorf("cloneMap(nil) = %v, want empty", clone)
	}
}

func TestCloneRegionalPricesDeepCopiesMapsAndSlice(t *testing.T) {
	base := cost.RegionalPrices{
		EC2Hourly:                map[string]float64{"t3.micro": 0.0104},
		UnavailableResourceTypes: []string{"managed_grafana"},
	}
	clone := cloneRegionalPrices(base)

	clone.EC2Hourly["t3.micro"] = 999
	if base.EC2Hourly["t3.micro"] != 0.0104 {
		t.Error("mutating clone.EC2Hourly affected base.EC2Hourly -- not a real copy")
	}

	clone.UnavailableResourceTypes[0] = "changed"
	if base.UnavailableResourceTypes[0] != "managed_grafana" {
		t.Error("mutating clone.UnavailableResourceTypes affected base's slice -- not a real copy")
	}
}

func TestNewRegionDefaultsInitializesNilMaps(t *testing.T) {
	defaults := newRegionDefaults(cost.RegionalPrices{})

	if defaults.EC2Hourly == nil {
		t.Error("EC2Hourly is nil, want an initialized empty map")
	}
	if defaults.EBSMonthlyPerGB == nil {
		t.Error("EBSMonthlyPerGB is nil, want an initialized empty map")
	}
	if defaults.S3MonthlyPerGB == nil {
		t.Error("S3MonthlyPerGB is nil, want an initialized empty map")
	}
	if defaults.EFSMonthlyPerGB == nil {
		t.Error("EFSMonthlyPerGB is nil, want an initialized empty map")
	}
	if defaults.ResourceHourly == nil {
		t.Error("ResourceHourly is nil, want an initialized empty map")
	}
	if defaults.RDSInstanceHourly == nil {
		t.Error("RDSInstanceHourly is nil, want an initialized empty map")
	}
	if defaults.LightsailBundleMonthly == nil {
		t.Error("LightsailBundleMonthly is nil, want an initialized empty map")
	}
}

func TestNewRegionDefaultsPreservesExistingValues(t *testing.T) {
	existing := cost.RegionalPrices{EC2Hourly: map[string]float64{"t3.micro": 0.0104}}
	defaults := newRegionDefaults(existing)

	if defaults.EC2Hourly["t3.micro"] != 0.0104 {
		t.Error("newRegionDefaults discarded an already-populated map instead of preserving it")
	}
}

// TestDefaultEC2InstanceTypesIncludesPreviousGeneration guards against
// silently losing the previous-generation coverage (m4/c4/r4/t2) that
// pkg/finops.ruleOldGenerationInstance needs to compute a real dollar
// saving -- without these, an old-gen resource renders unpriced rather than
// just missing a FinOps tip (see pkg/cost.PriceCatalog.HourlyRate's "ec2"
// case).
func TestDefaultEC2InstanceTypesIncludesPreviousGeneration(t *testing.T) {
	want := []string{
		"t2.large", "m4.large", "c4.large", "r4.large",
	}
	got := make(map[string]bool, len(DefaultEC2InstanceTypes))
	for _, t := range DefaultEC2InstanceTypes {
		got[t] = true
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("DefaultEC2InstanceTypes is missing %q, needed for ruleOldGenerationInstance to price the old-gen side", w)
		}
	}
}

// TestDefaultEC2InstanceTypesKeepsFamilySwapChainConsistent confirms that
// every previous-generation size added also has a matching current-generation
// (and Graviton) size, so ruleOldGenerationInstance -> ruleGravitonMigration
// never dead-ends mid-chain at a size this catalog doesn't track for the
// target family.
func TestDefaultEC2InstanceTypesKeepsFamilySwapChainConsistent(t *testing.T) {
	got := make(map[string]bool, len(DefaultEC2InstanceTypes))
	for _, t := range DefaultEC2InstanceTypes {
		got[t] = true
	}

	chains := map[string][]string{
		"t2": {"t3", "t4g"},
		"m4": {"m5", "m6g"},
		"c4": {"c5", "c6g"},
		"r4": {"r5", "r6g"},
	}
	sizes := []string{"large", "xlarge", "2xlarge"}

	for oldFamily, newFamilies := range chains {
		for _, size := range sizes {
			oldType := oldFamily + "." + size
			if !got[oldType] {
				continue // this family/size combination isn't in the catalog at all
			}
			for _, newFamily := range newFamilies {
				newType := newFamily + "." + size
				if !got[newType] {
					t.Errorf("%s is priced but its repricing target %s is not -- ruleOldGenerationInstance/ruleGravitonMigration would dead-end", oldType, newType)
				}
			}
		}
	}
}

// TestDefaultRDSInstanceClassesIncludesPreviousGeneration mirrors the EC2
// guard above for RDS instance classes.
func TestDefaultRDSInstanceClassesIncludesPreviousGeneration(t *testing.T) {
	want := []string{"db.t2.large", "db.m4.large", "db.r4.large"}
	got := make(map[string]bool, len(DefaultRDSInstanceClasses))
	for _, c := range DefaultRDSInstanceClasses {
		got[c] = true
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("DefaultRDSInstanceClasses is missing %q, needed for ruleOldGenerationInstance to price the old-gen side", w)
		}
	}
}

// TestIsConfirmedUnavailable is regression coverage for a real incident: a
// generic fetch failure (throttling, a cancelled context, a dropped
// connection) was being treated identically to AWS actually confirming a
// rate doesn't exist, silently deleting previously-known-good
// resource_hourly entries on every transient hiccup. Every message here is
// copied verbatim from a real fetcher in this package (see
// cloudWatchMetricMonthly, natGatewayPrices, elbHourlyPrices, ...) or a
// real Go/AWS SDK error string, not a synthetic approximation.
func TestIsConfirmedUnavailable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil error", nil, false},
		{"confirmed: CloudWatch metric not found", fmt.Errorf("CloudWatch custom metric price not found in us-east-1"), true},
		{"confirmed: VPC endpoint not found", fmt.Errorf("VPC interface endpoint hourly price not found in us-east-1"), true},
		{"confirmed: NAT Gateway not found", fmt.Errorf("NAT Gateway hourly price not found in us-east-1"), true},
		{"confirmed: load balancer type not found", fmt.Errorf("load balancer type %q not found in %s", "alb", "us-east-1"), true},
		{"transient: context deadline exceeded", context.DeadlineExceeded, false},
		{"transient: context canceled", context.Canceled, false},
		{"transient: throttling", errors.New("operation error Pricing: GetProducts, https response error StatusCode: 400, RequestID: abc123, ThrottlingException: Rate exceeded"), false},
		{"transient: connection reset", errors.New("read tcp 10.0.0.1:443: connection reset by peer"), false},
		{"transient: generic simulated failure", errors.New("simulated transient failure"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isConfirmedUnavailable(tc.err); got != tc.want {
				t.Errorf("isConfirmedUnavailable(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// TestFetchMiscResourceHourlyPreservesDataOnTransientFailure is the
// integration-level regression test for the same incident: a persistent
// (all-retries-exhausted) but non-"not found" failure must leave an
// already-cached resource_hourly rate untouched and must NOT record the
// type as confirmed-unavailable — before the isConfirmedUnavailable fix,
// this exact scenario silently deleted the rate. A bulkClient backed by an
// empty fakeBulkHTTPClient (no URL ever registered) makes every bc.region
// call fail with "no response registered for ..." — a stand-in for any
// transient bulk-fetch failure (network error, 5xx, ...), the bulk-path
// equivalent of the Query API's persistent-throttling scenario this test
// originally simulated.
func TestFetchMiscResourceHourlyPreservesDataOnTransientFailure(t *testing.T) {
	bc := newBulkClient(&fakeBulkHTTPClient{responses: map[string]fakeBulkResponse{}}, newBulkIndexCache(), nil)
	l := &limiter{sem: make(chan struct{}, 1)}
	out := &cost.RegionalPrices{
		ResourceHourly: map[string]float64{"cloudwatch_metric_alarm": 0.0006849315068493151},
	}
	var warnings []string
	warn := func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) }

	fetchMiscResourceHourly(context.Background(), bc, l, "us-east-1", out, warn)

	if got, want := out.ResourceHourly["cloudwatch_metric_alarm"], 0.0006849315068493151; got != want {
		t.Errorf("cloudwatch_metric_alarm rate = %v, want %v (a transient failure must not delete a previously-cached rate)", got, want)
	}
	for _, k := range out.UnavailableResourceTypes {
		if k == "cloudwatch_metric_alarm" {
			t.Error("cloudwatch_metric_alarm was marked confirmed-unavailable on a transient failure, want it left unmarked")
		}
	}
	if len(warnings) == 0 {
		t.Error("expected at least one warning to be recorded even though the rate was preserved")
	}
}

// TestFetchMiscResourceHourlyMarksConfirmedUnavailable is
// TestFetchMiscResourceHourlyPreservesDataOnTransientFailure's counterpart:
// confirms the legitimate case (AWS's Price List API genuinely has no
// matching product) still deletes a stale cached rate and records the type
// as unavailable — the exact regression TestHourlyRateCloudWatchAlarmAndVPCEndpointAreNotFree
// (pkg/cost) guards against, exercised here one layer down where it's
// actually decided.
func TestFetchMiscResourceHourlyMarksConfirmedUnavailable(t *testing.T) {
	// Only the one service under test (AmazonCloudWatch, cloudWatchMetricMonthly's
	// service code) needs a real, successful-but-empty response — every
	// other fetcher in the table hitting bc.region for a service code with
	// no registered fake response just fails with a generic (non-"not
	// found") error, which the assertions below don't care about.
	bc := newBulkClient(&fakeBulkHTTPClient{responses: map[string]fakeBulkResponse{}}, newBulkIndexCache(), nil)
	bc.files["AmazonCloudWatch|us-east-1"] = newBulkFileFixture() // a successful fetch, zero matching products
	l := &limiter{sem: make(chan struct{}, 1)}
	out := &cost.RegionalPrices{
		ResourceHourly: map[string]float64{"cloudwatch_metric_alarm": 0.0006849315068493151},
	}
	var warnings []string
	warn := func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) }

	fetchMiscResourceHourly(context.Background(), bc, l, "us-east-1", out, warn)

	if _, ok := out.ResourceHourly["cloudwatch_metric_alarm"]; ok {
		t.Error("expected the stale cloudwatch_metric_alarm rate to be deleted once AWS confirms no matching product, but it's still present")
	}
	found := false
	for _, k := range out.UnavailableResourceTypes {
		if k == "cloudwatch_metric_alarm" {
			found = true
		}
	}
	if !found {
		t.Error("expected cloudwatch_metric_alarm to be recorded in UnavailableResourceTypes")
	}
}
