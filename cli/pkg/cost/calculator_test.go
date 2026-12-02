package cost

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

// testCatalog builds a minimal valid PriceCatalog: t3.micro EC2 at
// $0.0104/hr and a flat "s3_bucket" resource_hourly rate, enough to price
// the fixtures below without depending on the repo's real bundled catalog.
func testCatalog(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"s3_bucket": 0.01},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

func TestEstimateEmptyInfrastructure(t *testing.T) {
	calc := NewCalculator(testCatalog(t))
	breakdown, err := calc.Estimate(model.Infrastructure{Name: "empty"})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if breakdown.Resource.Type != "infrastructure" || breakdown.Resource.Name != "empty" {
		t.Errorf("root resource = %+v, want type=infrastructure name=empty", breakdown.Resource)
	}
	if breakdown.Hourly != 0 || breakdown.Weekly != 0 || breakdown.Monthly != 0 {
		t.Errorf("empty infra totals = %+v, want all zero", breakdown)
	}
	if len(breakdown.Children) != 0 {
		t.Errorf("len(Children) = %d, want 0", len(breakdown.Children))
	}
}

func TestEstimateSingleResourceUsesDefaultMonthlyHours(t *testing.T) {
	calc := NewCalculator(testCatalog(t))
	infra := model.Infrastructure{
		Name: "demo",
		Resources: []model.Resource{
			{Type: "ec2", Name: "web", InstanceType: "t3.micro", OS: "linux"},
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	const wantHourly = 0.0104
	child := breakdown.Children[0]
	if child.Hourly != wantHourly {
		t.Errorf("child.Hourly = %v, want %v", child.Hourly, wantHourly)
	}
	if wantWeekly := wantHourly * HoursPerWeek; !almostEqual(child.Weekly, wantWeekly) {
		t.Errorf("child.Weekly = %v, want %v", child.Weekly, wantWeekly)
	}
	if child.Monthly != wantHourly*HoursPerMonth {
		t.Errorf("child.Monthly = %v, want %v", child.Monthly, wantHourly*HoursPerMonth)
	}
	if child.Merged != 1 {
		t.Errorf("child.Merged = %d, want 1", child.Merged)
	}

	// Root totals must equal the sum of its children.
	if breakdown.Hourly != child.Hourly || breakdown.Weekly != child.Weekly || breakdown.Monthly != child.Monthly {
		t.Errorf("root totals = %+v, want equal to sole child %+v", breakdown, child)
	}
}

func TestEstimateResourceHoursPerMonthOverride(t *testing.T) {
	calc := NewCalculator(testCatalog(t))
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{Type: "ec2", InstanceType: "t3.micro", OS: "linux", HoursPerMonth: 100},
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	child := breakdown.Children[0]
	want := 0.0104 * 100
	if child.Monthly != want {
		t.Errorf("child.Monthly = %v, want %v (custom HoursPerMonth should override the 730 default)", child.Monthly, want)
	}

	// Regression: Weekly used to stay a flat hourly*168 regardless of the
	// HoursPerMonth override, so a part-time resource's Weekly figure could
	// come out bigger than its own Monthly figure — self-contradictory.
	// Weekly must scale proportionally with the same override instead.
	wantWeekly := 0.0104 * 100 * HoursPerWeek / HoursPerMonth
	if diff := child.Weekly - wantWeekly; diff > 0.0001 || diff < -0.0001 {
		t.Errorf("child.Weekly = %v, want %v (proportional to the overridden HoursPerMonth, not a flat hourly*168)", child.Weekly, wantWeekly)
	}
	if child.Weekly >= child.Monthly {
		t.Errorf("child.Weekly (%v) should be less than child.Monthly (%v) for a part-time (100 hr/month) resource", child.Weekly, child.Monthly)
	}
}

func TestEstimateUnpricedResourceMarkedUnavailableNotError(t *testing.T) {
	calc := NewCalculator(testCatalog(t))
	infra := model.Infrastructure{
		Resources: []model.Resource{
			// An EC2 instance type the fixture catalog has no rate for at
			// all -- HourlyRate must return ErrUnpriced, which Estimate
			// should surface as Unavailable rather than aborting the run.
			{Type: "ec2", InstanceType: "m5.24xlarge", OS: "linux"},
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v, want nil error for an unpriced (not malformed) resource", err)
	}
	child := breakdown.Children[0]
	if !child.Unavailable {
		t.Error("child.Unavailable = false, want true for a resource with no matching catalog rate")
	}
	if child.UnavailableReason == "" {
		t.Error("child.UnavailableReason is empty, want the underlying ErrUnpriced message")
	}
	if child.Hourly != 0 || child.Weekly != 0 || child.Monthly != 0 {
		t.Errorf("unavailable child costs = %+v, want all zero (not a real $0 price)", child)
	}
	// The unavailable resource must not contribute to the root total.
	if breakdown.Hourly != 0 || breakdown.Monthly != 0 {
		t.Errorf("root totals = %+v, want zero when the only resource is unavailable", breakdown)
	}
}

func TestEstimateSetsMonthlyRangeOnlyWithRealVariance(t *testing.T) {
	calc := NewCalculator(&PriceCatalog{usageBasedPerUnitRates: map[string]float64{"sqs": 0.0000004}})
	infra := model.Infrastructure{
		Resources: []model.Resource{
			// A --usage-file-style value (no StdDev) — must price fine but
			// get no range at all, the same way an Unavailable resource
			// gets no Monthly figure at all rather than a fabricated $0.
			{Type: "sqs", MonthlyUsageQuantity: 2_000_000},
			// A --with-usage-style value (real measured StdDev) — must get
			// a real range around its point figure.
			{Type: "sqs", MonthlyUsageQuantity: 2_000_000, MonthlyUsageQuantityStdDev: 200_000},
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	noRange := breakdown.Children[0]
	if noRange.HasMonthlyRange {
		t.Errorf("no-StdDev resource: HasMonthlyRange = true, want false (range=[%v,%v])", noRange.MonthlyRangeLow, noRange.MonthlyRangeHigh)
	}

	withRange := breakdown.Children[1]
	if !withRange.HasMonthlyRange {
		t.Fatal("with-StdDev resource: HasMonthlyRange = false, want true")
	}
	wantSpread := withRange.Monthly * 0.10
	if diff := (withRange.Monthly - withRange.MonthlyRangeLow) - wantSpread; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("MonthlyRangeLow spread = %v, want %v", withRange.Monthly-withRange.MonthlyRangeLow, wantSpread)
	}
	if diff := (withRange.MonthlyRangeHigh - withRange.Monthly) - wantSpread; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("MonthlyRangeHigh spread = %v, want %v", withRange.MonthlyRangeHigh-withRange.Monthly, wantSpread)
	}
}

func TestEstimateCombinesPerResourceVarianceIntoTotalRange(t *testing.T) {
	// sqs point figure = quantity * 0.0000004. With StdDev q*0.10 the
	// default-branch coefficient of variation is 0.10, so each resource's
	// dollar sigma is 10% of its own point Monthly.
	calc := NewCalculator(&PriceCatalog{usageBasedPerUnitRates: map[string]float64{"sqs": 0.0000004}})
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{Type: "sqs", MonthlyUsageQuantity: 3_000_000, MonthlyUsageQuantityStdDev: 300_000}, // sigma = 0.10 * 1.20 = 0.12
			{Type: "sqs", MonthlyUsageQuantity: 4_000_000, MonthlyUsageQuantityStdDev: 400_000}, // sigma = 0.10 * 1.60 = 0.16
			{Type: "sqs", MonthlyUsageQuantity: 5_000_000},                                      // no variance -> point only
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if !breakdown.HasMonthlyRange {
		t.Fatal("root HasMonthlyRange = false, want true")
	}

	s0 := breakdown.Children[0].MonthlyStdDev
	s1 := breakdown.Children[1].MonthlyStdDev
	if breakdown.Children[2].MonthlyStdDev != 0 {
		t.Errorf("no-variance child MonthlyStdDev = %v, want 0", breakdown.Children[2].MonthlyStdDev)
	}
	wantSigma := math.Sqrt(s0*s0 + s1*s1) // root-sum-of-squares, NOT s0+s1
	if !almostEqual(breakdown.MonthlyStdDev, wantSigma) {
		t.Errorf("root MonthlyStdDev = %v, want %v (independent variances)", breakdown.MonthlyStdDev, wantSigma)
	}
	if linear := s0 + s1; almostEqual(breakdown.MonthlyStdDev, linear) {
		t.Errorf("root MonthlyStdDev == linear sum %v; variances must combine as sqrt of sum of squares", linear)
	}
	if !almostEqual(breakdown.MonthlyRangeLow, breakdown.Monthly-wantSigma) ||
		!almostEqual(breakdown.MonthlyRangeHigh, breakdown.Monthly+wantSigma) {
		t.Errorf("root range = [%v, %v], want [%v, %v]", breakdown.MonthlyRangeLow, breakdown.MonthlyRangeHigh,
			breakdown.Monthly-wantSigma, breakdown.Monthly+wantSigma)
	}
}

func TestEstimateNoRangeWhenNoResourceHasVariance(t *testing.T) {
	calc := NewCalculator(&PriceCatalog{usageBasedPerUnitRates: map[string]float64{"sqs": 0.0000004}})
	infra := model.Infrastructure{Resources: []model.Resource{
		{Type: "sqs", MonthlyUsageQuantity: 3_000_000},
		{Type: "sqs", MonthlyUsageQuantity: 5_000_000},
	}}
	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if breakdown.HasMonthlyRange || breakdown.MonthlyStdDev != 0 {
		t.Errorf("root HasMonthlyRange=%v MonthlyStdDev=%v, want false/0", breakdown.HasMonthlyRange, breakdown.MonthlyStdDev)
	}
}

func TestEstimateTotalRangeLowClampedAtZero(t *testing.T) {
	// A huge relative variance would push low below 0; it must clamp.
	calc := NewCalculator(&PriceCatalog{usageBasedPerUnitRates: map[string]float64{"sqs": 0.0000004}})
	infra := model.Infrastructure{Resources: []model.Resource{
		{Type: "sqs", MonthlyUsageQuantity: 1_000_000, MonthlyUsageQuantityStdDev: 5_000_000},
	}}
	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if breakdown.MonthlyRangeLow < 0 {
		t.Errorf("MonthlyRangeLow = %v, want >= 0", breakdown.MonthlyRangeLow)
	}
}

func TestDataTransferMonthlyStdDev(t *testing.T) {
	cat := &PriceCatalog{
		dataOutPricePerGB:            0.09,
		natDataPricePerGB:            0.045,
		transitGatewayDataPricePerGB: 0.02,
	}

	// NAT Gateway: processing + egress variance combine as independent
	// variances (sqrt of sum of squares), not a linear sum.
	nat := model.Resource{Type: "nat_gateway", NATDataGBStdDev: 100, DataOutGBStdDev: 40}
	got := cat.DataTransferMonthlyStdDev(nat)
	want := math.Sqrt(math.Pow(100*0.045, 2) + math.Pow(40*0.09, 2))
	if !almostEqual(got, want) {
		t.Errorf("NAT DataTransferMonthlyStdDev = %v, want %v", got, want)
	}

	// Type gating: NATDataGBStdDev only counts for nat_gateway; on an EC2
	// only the generic DataOutGBStdDev term applies.
	ec2 := model.Resource{Type: "ec2", NATDataGBStdDev: 100, DataOutGBStdDev: 40}
	if got, want := cat.DataTransferMonthlyStdDev(ec2), 40*0.09; !almostEqual(got, want) {
		t.Errorf("EC2 DataTransferMonthlyStdDev = %v, want %v (only data-out term)", got, want)
	}

	// TGW processing variance, gated to transit_gateway.
	tgw := model.Resource{Type: "transit_gateway", TGWDataGBStdDev: 500}
	if got, want := cat.DataTransferMonthlyStdDev(tgw), 500*0.02; !almostEqual(got, want) {
		t.Errorf("TGW DataTransferMonthlyStdDev = %v, want %v", got, want)
	}

	// No measured std-dev -> 0.
	if got := cat.DataTransferMonthlyStdDev(model.Resource{Type: "nat_gateway", NATDataGB: 1000}); got != 0 {
		t.Errorf("DataTransferMonthlyStdDev with only a point value = %v, want 0", got)
	}
}

func TestEstimateCombinesDataTransferVarianceIntoTotalRange(t *testing.T) {
	cat := &PriceCatalog{
		resourceHourly:    map[string]float64{"nat_gateway": 0.045},
		natDataPricePerGB: 0.045,
		dataOutPricePerGB: 0.09,
	}
	calc := NewCalculator(cat)
	infra := model.Infrastructure{Resources: []model.Resource{
		{Type: "nat_gateway", NATDataGB: 2000, NATDataGBStdDev: 200, DataOutGB: 800, DataOutGBStdDev: 80},
	}}
	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if !breakdown.HasMonthlyRange {
		t.Fatal("root HasMonthlyRange = false, want true (measured NAT data transfer variance)")
	}
	wantSigma := math.Sqrt(math.Pow(200*0.045, 2) + math.Pow(80*0.09, 2))
	if !almostEqual(breakdown.MonthlyStdDev, wantSigma) {
		t.Errorf("root MonthlyStdDev = %v, want %v", breakdown.MonthlyStdDev, wantSigma)
	}
	if !almostEqual(breakdown.MonthlyRangeHigh-breakdown.Monthly, wantSigma) {
		t.Errorf("range high spread = %v, want %v", breakdown.MonthlyRangeHigh-breakdown.Monthly, wantSigma)
	}
}

func TestEstimateNestedChildrenSummedIntoParentAndRoot(t *testing.T) {
	calc := NewCalculator(testCatalog(t))
	infra := model.Infrastructure{
		Resources: []model.Resource{
			{
				Type: "ec2", InstanceType: "t3.micro", OS: "linux",
				Children: []model.Resource{
					{Type: "s3_bucket"},
				},
			},
		},
	}

	breakdown, err := calc.Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	parent := breakdown.Children[0]
	if len(parent.Children) != 1 {
		t.Fatalf("len(parent.Children) = %d, want 1", len(parent.Children))
	}
	nestedChild := parent.Children[0]

	// Parent's own Hourly/Monthly fields reflect only its own resource, not
	// the nested child's -- sumBreakdown does the aggregating separately, at
	// the root level.
	wantParentHourly := 0.0104
	if parent.Hourly != wantParentHourly {
		t.Errorf("parent.Hourly = %v, want %v (own cost only)", parent.Hourly, wantParentHourly)
	}

	wantRootHourly := wantParentHourly + nestedChild.Hourly
	if breakdown.Hourly != wantRootHourly {
		t.Errorf("root.Hourly = %v, want %v (parent + nested child)", breakdown.Hourly, wantRootHourly)
	}
	wantRootMonthly := parent.Monthly + nestedChild.Monthly
	if breakdown.Monthly != wantRootMonthly {
		t.Errorf("root.Monthly = %v, want %v", breakdown.Monthly, wantRootMonthly)
	}
}

func TestEstimatePropagatesHardErrorFromMalformedResource(t *testing.T) {
	calc := NewCalculator(testCatalog(t))
	infra := model.Infrastructure{
		Resources: []model.Resource{
			// aws_instance with no InstanceType at all is a malformed spec
			// (distinct from a genuinely-unpriced but well-formed one),
			// which HourlyRate reports as a hard, non-ErrUnpriced error.
			{Type: "ec2", OS: "linux"},
		},
	}

	_, err := calc.Estimate(infra)
	if err == nil {
		t.Fatal("Estimate() = nil error, want a hard error for a resource missing its InstanceType")
	}
}

func TestSumBreakdownEmpty(t *testing.T) {
	hourly, weekly, monthly := sumBreakdown(nil)
	if hourly != 0 || weekly != 0 || monthly != 0 {
		t.Errorf("sumBreakdown(nil) = (%v, %v, %v), want all zero", hourly, weekly, monthly)
	}
}

func TestSumBreakdownRecursesIntoChildren(t *testing.T) {
	items := []Breakdown{
		{Hourly: 1, Weekly: 7, Monthly: 30, Children: []Breakdown{
			{Hourly: 2, Weekly: 14, Monthly: 60},
		}},
		{Hourly: 3, Weekly: 21, Monthly: 90},
	}
	hourly, weekly, monthly := sumBreakdown(items)
	if hourly != 6 {
		t.Errorf("hourly = %v, want 6 (1 + 2 + 3)", hourly)
	}
	if weekly != 42 {
		t.Errorf("weekly = %v, want 42", weekly)
	}
	if monthly != 180 {
		t.Errorf("monthly = %v, want 180", monthly)
	}
}
