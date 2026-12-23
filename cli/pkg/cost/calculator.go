package cost

import (
	"errors"
	"math"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Breakdown holds cost estimates for a resource at different time windows.
type Breakdown struct {
	Resource model.Resource
	Hourly   float64
	Weekly   float64
	Monthly  float64
	// Merged counts how many originally-distinct resources this node
	// represents after same-label siblings were summed together during tree
	// collapsing (see collapseBreakdowns). Starts at 1 per resource.
	Merged   int
	Children []Breakdown

	// Unavailable is true when this resource couldn't be priced because the
	// catalog has no rate for its exact configuration in its pricing region
	// (see ErrUnpriced) — e.g. an instance type AWS doesn't sell there.
	// Hourly/Weekly/Monthly are 0 in that case, not a real price; renderers
	// should show "Not available" rather than "$0.00". This is distinct
	// from a hard error (a malformed resource spec), which still aborts
	// Estimate entirely.
	Unavailable bool
	// UnavailableReason is the underlying ErrUnpriced message, set only
	// when Unavailable is true.
	UnavailableReason string

	// AssumedVolume is true when Hourly/Weekly/Monthly came from a flat,
	// assumed-usage-volume catalog fallback (see
	// PriceCatalog.assumedVolumeInfo and usage_assumptions.go) rather than
	// this resource's own real declared/measured usage — e.g. an SQS queue
	// with no --usage file and no --with-usage CloudWatch data priced at
	// AssumedMonthlyRequests. Distinct from Unavailable: the resource IS
	// priced, just not from real usage, so renderers should show a nudge
	// alongside the real dollar figure rather than "Not available".
	AssumedVolume bool
	// AssumedVolumeReason is a short human description of the assumed
	// baseline (e.g. "1M requests/month"), set only when AssumedVolume is
	// true. Deliberately doesn't mention --with-usage or license tier —
	// that trailing nudge is tier/flag-dependent and composed by each
	// renderer (see renderer.go's assumedVolumeTrailer).
	AssumedVolumeReason string
	// AssumedNotMeasurable marks an AssumedVolume baseline that --with-usage
	// can't replace (a stored size no IaC attribute declares, e.g. an S3
	// bucket's GB), so renderers don't suggest it.
	AssumedNotMeasurable bool

	// MonthlyRangeLow/MonthlyRangeHigh are a confidence range around
	// Monthly, present only when PriceCatalog.UsageBasedMonthlyRange found
	// real measured variance for this resource (see its own doc comment —
	// --with-usage's real CloudWatch data only, never a --usage file value
	// or the assumed default). HasMonthlyRange is false whenever there's
	// nothing to show, the same "false means don't render this, not zero
	// width" discipline Unavailable already uses above — a resource with
	// no range at all must never render as "$X - $X/month."
	//
	// On a leaf, MonthlyRangeLow/High span exactly ±MonthlyStdDev around
	// Monthly (low clamped at 0). On the synthetic root that Estimate
	// returns, they instead span ±the whole tree's combined standard
	// deviation (see sumBreakdownStdDev) so the headline total carries the
	// real measured spread, not a false-precision point.
	MonthlyRangeLow  float64
	MonthlyRangeHigh float64
	HasMonthlyRange  bool

	// MonthlyStdDev is this node's OWN one-sigma dollar standard deviation
	// (0 unless this leaf had real measured usage variance) — kept per-node
	// with the same "store only your own, aggregate on demand" discipline
	// Monthly itself uses. sumBreakdownStdDev combines these across a
	// subtree as independent variances (root sum of squares), never a
	// linear sum of the individual ranges. On the root returned by
	// Estimate it is overwritten with that combined figure.
	MonthlyStdDev float64
}

// Calculator estimates infrastructure costs using a local price catalog.
type Calculator struct {
	prices *PriceCatalog
	// regional, when non-nil, holds one *PriceCatalog per lowercase AWS
	// region -- see NewCalculatorWithRegions. Left nil by NewCalculator, in
	// which case every resource always prices against prices regardless of
	// its own declared Region, exactly as before this field existed.
	regional map[string]*PriceCatalog
}

// NewCalculator creates a calculator backed by the given price catalog. That
// one catalog prices every resource, regardless of each resource's own
// Region -- see NewCalculatorWithRegions for a calculator that instead picks
// the right region's catalog per resource.
func NewCalculator(prices *PriceCatalog) *Calculator {
	return &Calculator{prices: prices}
}

// NewCalculatorWithRegions creates a calculator that prices each resource
// against its own declared Region's catalog when regional has one loaded for
// it, falling back to defaultCatalog otherwise (an unset resource.Region, or
// a region regional has no catalog for -- e.g. a Terraform resource whose
// region is only knowable from which aliased provider block it uses, a case
// this project's parser doesn't resolve per-resource yet). Without this,
// pkg/cost.HourlyRate never read resource.Region at all: a single inferred
// "default" region's catalog priced every resource in the tree, so a real
// multi-region infrastructure (e.g. resources under an aliased `provider
// "aws" { alias = "eu" ... }` block) was silently priced with the wrong
// region's rates for every resource outside that one default region -- a
// confirmed bug, not a hypothetical one.
func NewCalculatorWithRegions(defaultCatalog *PriceCatalog, regional map[string]*PriceCatalog) *Calculator {
	return &Calculator{prices: defaultCatalog, regional: regional}
}

// catalogFor returns the *PriceCatalog resource should be priced against:
// its own Region's catalog when one was loaded for it, otherwise the
// calculator's default catalog.
func (c *Calculator) catalogFor(resource model.Resource) *PriceCatalog {
	if len(c.regional) == 0 {
		return c.prices
	}
	region := strings.TrimSpace(strings.ToLower(resource.Region))
	if region == "" {
		return c.prices
	}
	if catalog, ok := c.regional[region]; ok {
		return catalog
	}
	return c.prices
}

// CatalogFor is catalogFor, exported for callers outside this package (e.g.
// pkg/finops) that need to price an individual resource against its own
// region's catalog the same way Estimate does, rather than a single
// default-region catalog for every resource regardless of where it actually
// runs.
func (c *Calculator) CatalogFor(resource model.Resource) *PriceCatalog {
	return c.catalogFor(resource)
}

// Estimate builds a hierarchical cost breakdown for the entire infrastructure.
func (c *Calculator) Estimate(infra model.Infrastructure) (Breakdown, error) {
	root := Breakdown{
		Resource: model.Resource{
			Type: "infrastructure",
			Name: infra.Name,
		},
	}

	for _, resource := range infra.Resources {
		breakdown, err := c.estimateResource(resource)
		if err != nil {
			return Breakdown{}, err
		}
		root.Children = append(root.Children, breakdown)
	}

	root.Hourly, root.Weekly, root.Monthly = sumBreakdown(root.Children)

	// Propagate the real measured usage variance up to the headline total.
	// Per-resource ranges come from PriceCatalog.UsageBasedMonthlyRange
	// (--with-usage's CloudWatch daily measurements only); combined here as
	// independent variances so the total reads "$480 - $540/month" instead
	// of a false-precision point. Resources with no variance signal
	// contribute 0 and enter the total as a point. sigma == 0 (no
	// --with-usage, or too few datapoints for every usage-priced resource)
	// leaves HasMonthlyRange false and the headline stays a plain point.
	if sigma := sumBreakdownStdDev(root.Children); sigma > 0 {
		root.MonthlyStdDev = sigma
		root.MonthlyRangeLow = math.Max(0, root.Monthly-sigma)
		root.MonthlyRangeHigh = root.Monthly + sigma
		root.HasMonthlyRange = true
	}
	return root, nil
}

func (c *Calculator) estimateResource(resource model.Resource) (Breakdown, error) {
	hourly, err := c.catalogFor(resource).HourlyRate(resource)
	if err != nil && !errors.Is(err, ErrUnpriced) {
		return Breakdown{}, err
	}

	monthlyHours := float64(HoursPerMonth)
	if resource.HoursPerMonth > 0 {
		monthlyHours = resource.HoursPerMonth
	}

	breakdown := Breakdown{
		Resource: resource,
		Merged:   1,
	}
	if err != nil {
		breakdown.Unavailable = true
		breakdown.UnavailableReason = err.Error()
	} else {
		breakdown.Hourly = hourly
		// Weekly is Monthly's proportional weekly share, not a flat
		// hourly*168 — a resource.HoursPerMonth override (a declared
		// part-time schedule, e.g. --what-if hours-per-month) must scale
		// Weekly the same way it already scales Monthly, or the two
		// figures contradict each other: hourly*HoursPerWeek unconditionally
		// assumed the resource runs the full week regardless of the
		// override, which could make Weekly bigger than the Monthly figure
		// it's supposed to be a fraction of. Reduces to the previous
		// hourly*HoursPerWeek exactly when there's no override, since
		// monthlyHours == HoursPerMonth in that case.
		breakdown.Weekly = hourly * monthlyHours * HoursPerWeek / HoursPerMonth
		breakdown.Monthly = hourly * monthlyHours

		// A resource's own one-sigma dollar spread has up to two independent
		// sources: usage-priced volume (UsageBasedMonthlyRange) and measured
		// data transfer (DataTransferMonthlyStdDev, --with-usage's CloudWatch
		// byte metrics). Combine them as independent variances, then set one
		// range from the total.
		catalog := c.catalogFor(resource)
		breakdown.AssumedVolumeReason, breakdown.AssumedVolume, breakdown.AssumedNotMeasurable = catalog.AssumedInfo(resource)
		usageStdDev := 0.0
		if _, high, ok := catalog.UsageBasedMonthlyRange(resource, breakdown.Monthly); ok {
			// high is always pointMonthly + dollarStdDev (only low is
			// clamped at 0), so high - Monthly recovers the one-sigma figure.
			usageStdDev = high - breakdown.Monthly
		}
		if combined := math.Hypot(usageStdDev, catalog.DataTransferMonthlyStdDev(resource)); combined > 0 {
			breakdown.MonthlyStdDev = combined
			breakdown.MonthlyRangeLow = math.Max(0, breakdown.Monthly-combined)
			breakdown.MonthlyRangeHigh = breakdown.Monthly + combined
			breakdown.HasMonthlyRange = true
		}
	}

	for _, child := range resource.Children {
		childBreakdown, err := c.estimateResource(child)
		if err != nil {
			return Breakdown{}, err
		}
		breakdown.Children = append(breakdown.Children, childBreakdown)
	}

	return breakdown, nil
}

func sumBreakdown(items []Breakdown) (hourly, weekly, monthly float64) {
	for _, item := range items {
		hourly += item.Hourly
		weekly += item.Weekly
		monthly += item.Monthly

		childHourly, childWeekly, childMonthly := sumBreakdown(item.Children)
		hourly += childHourly
		weekly += childWeekly
		monthly += childMonthly
	}
	return hourly, weekly, monthly
}

// sumBreakdownStdDev combines every node's own MonthlyStdDev across the
// subtree into a single one-sigma dollar figure, treating each as an
// independent variance: total variance is the sum of the individual
// variances, so the combined standard deviation is the square root of the
// sum of squares — never the linear sum of the per-resource ranges, which
// would overstate the spread (independent CloudWatch series on different
// services don't all swing the same way at once). Returns 0 when nothing
// in the subtree carries a measured variance.
func sumBreakdownStdDev(items []Breakdown) float64 {
	var variance float64
	for _, item := range items {
		variance += item.MonthlyStdDev * item.MonthlyStdDev
		if childSigma := sumBreakdownStdDev(item.Children); childSigma > 0 {
			variance += childSigma * childSigma
		}
	}
	return math.Sqrt(variance)
}

// AssumedInfo reports whether resource's rate comes from an assumed value
// (a usage volume, or a size/OS the configuration doesn't give) rather
// than its own, with a short description of it; notMeasurable marks one
// --with-usage can't replace. Call it on the resource as priced, after
// HourlyRate succeeded (see Breakdown.AssumedVolume).
func (p *PriceCatalog) AssumedInfo(resource model.Resource) (reason string, assumed, notMeasurable bool) {
	if reason, ok := p.assumedVolumeInfo(resource); ok {
		return reason, true, false
	}
	if reason, ok := p.assumedSizeInfo(resource); ok {
		return reason, true, true
	}
	return "", false, false
}
