package history

import (
	"math"
	"sort"
)

// TypeDelta is one resource-type's cost movement between two snapshots.
type TypeDelta struct {
	Type   string  `json:"type"`
	Before float64 `json:"before"`
	After  float64 `json:"after"`
	Delta  float64 `json:"delta"`
}

// ResourceDelta is one resource's cost movement (or its addition/removal)
// between two snapshots, matched by ResourceCost.Path.
//
// Cause is only ever set on a Changed entry (Added/Removed are
// unambiguously a config change already, by definition of appearing in
// those sections) — one of "config" (the resource's InstanceType/SizeGB
// fingerprint differs between snapshots), "price" (InstanceType is
// identical, but the price catalog itself changed between snapshots — see
// CompareResult.CatalogChanged), "usage" (real consumption moved —
// MonthlyUsageQuantity/LambdaAvgDurationMs differ by more than noise, for
// the usage-billed resource types InstanceType doesn't cover at all), or
// "unknown" (can't tell: either snapshot predates these fields, or the
// cost moved for some other, undiffed reason — e.g. an iops change this
// MVP doesn't fingerprint). See causeForChange.
type ResourceDelta struct {
	Path   string  `json:"path"`
	Type   string  `json:"type"`
	Before float64 `json:"before"`
	After  float64 `json:"after"`
	Delta  float64 `json:"delta"`
	Cause  string  `json:"cause,omitempty"`
}

// CompareResult is the outcome of comparing two snapshots, Before (a) to
// After (b).
type CompareResult struct {
	TotalBefore   float64         `json:"total_before"`
	TotalAfter    float64         `json:"total_after"`
	TotalDelta    float64         `json:"total_delta"`
	TotalDeltaPct float64         `json:"total_delta_pct"`
	ByType        []TypeDelta     `json:"by_type"`
	Added         []ResourceDelta `json:"added"`
	Removed       []ResourceDelta `json:"removed"`
	Changed       []ResourceDelta `json:"changed"`

	// ScoreBefore/ScoreAfter/ScoreDelta/GradeBefore/GradeAfter track the
	// Cost Score (see pkg/score) trend between the two snapshots — a
	// positive ScoreDelta means the stack got healthier, mirroring
	// TotalDelta's sign convention (after minus before) even though a
	// "good" direction is inverted between the two (lower cost is good,
	// higher score is good).
	ScoreBefore int    `json:"score_before"`
	ScoreAfter  int    `json:"score_after"`
	ScoreDelta  int    `json:"score_delta"`
	GradeBefore string `json:"grade_before"`
	GradeAfter  string `json:"grade_after"`

	// CatalogChanged is a whole-comparison-level caveat: true only when
	// BOTH snapshots recorded a CatalogLastUpdated and they differ — i.e.
	// the AWS price catalog was genuinely refreshed between them, so some
	// of the Changed deltas below may partly reflect a rate change rather
	// than a pure infrastructure change. False covers both "confirmed no
	// catalog change" and "can't tell, at least one snapshot predates this
	// field" — see each ResourceDelta's own Cause for the per-resource
	// answer, which does distinguish those two cases.
	CatalogChanged bool `json:"catalog_changed"`
}

// Compare diffs two snapshots. a is treated as the "before" state, b as
// "after" — callers decide the order (typically oldest-to-newest).
func Compare(a, b Snapshot) CompareResult {
	result := CompareResult{
		TotalBefore: a.TotalMonthly,
		TotalAfter:  b.TotalMonthly,
		TotalDelta:  b.TotalMonthly - a.TotalMonthly,
		ScoreBefore: a.ScoreNumeric,
		ScoreAfter:  b.ScoreNumeric,
		ScoreDelta:  b.ScoreNumeric - a.ScoreNumeric,
		GradeBefore: a.ScoreGrade,
		GradeAfter:  b.ScoreGrade,
	}
	if a.TotalMonthly != 0 {
		result.TotalDeltaPct = (result.TotalDelta / a.TotalMonthly) * 100
	}

	result.CatalogChanged = a.CatalogLastUpdated != "" && b.CatalogLastUpdated != "" && a.CatalogLastUpdated != b.CatalogLastUpdated

	result.ByType = diffByType(a.ByType, b.ByType)
	result.Added, result.Removed, result.Changed = diffResources(a.Resources, b.Resources, result.CatalogChanged)
	return result
}

func diffByType(before, after map[string]float64) []TypeDelta {
	seen := make(map[string]bool, len(before)+len(after))
	// make(..., 0, ...), not "var out []TypeDelta": the latter stays nil
	// (serializing as JSON `null`, not `[]`) whenever before/after share no
	// resource type at all — a real case (two from-scratch snapshots that
	// happen to have nothing priced yet) a JSON consumer shouldn't have to
	// special-case, the same way ComparisonResult's equivalent diff fields
	// already never do (see export_json.go's buildComparisonChangeJSON).
	out := make([]TypeDelta, 0, len(before)+len(after))
	for t := range before {
		seen[t] = true
	}
	for t := range after {
		seen[t] = true
	}
	for t := range seen {
		b, a := before[t], after[t]
		out = append(out, TypeDelta{Type: t, Before: b, After: a, Delta: a - b})
	}
	sort.Slice(out, func(i, j int) bool {
		return math.Abs(out[i].Delta) > math.Abs(out[j].Delta)
	})
	return out
}

func diffResources(before, after []ResourceCost, catalogChanged bool) (added, removed, changed []ResourceDelta) {
	// make(..., 0, ...) up front, not left as the named returns' nil zero
	// value: same "never null, always []" reasoning as diffByType above —
	// two identical snapshots (a real, common Compare input) would
	// otherwise report all three as JSON `null`.
	added = make([]ResourceDelta, 0, len(after))
	removed = make([]ResourceDelta, 0, len(before))
	changed = make([]ResourceDelta, 0)

	beforeByPath := make(map[string]ResourceCost, len(before))
	for _, r := range before {
		beforeByPath[r.Path] = r
	}
	afterByPath := make(map[string]ResourceCost, len(after))
	for _, r := range after {
		afterByPath[r.Path] = r
	}

	for path, a := range afterByPath {
		b, existed := beforeByPath[path]
		if !existed {
			added = append(added, ResourceDelta{Path: path, Type: a.Type, After: a.Monthly, Delta: a.Monthly})
			continue
		}
		if a.Monthly != b.Monthly {
			changed = append(changed, ResourceDelta{
				Path:   path,
				Type:   a.Type,
				Before: b.Monthly,
				After:  a.Monthly,
				Delta:  a.Monthly - b.Monthly,
				Cause:  causeForChange(a, b, catalogChanged),
			})
		}
	}
	for path, b := range beforeByPath {
		if _, stillExists := afterByPath[path]; !stillExists {
			removed = append(removed, ResourceDelta{Path: path, Type: b.Type, Before: b.Monthly, Delta: -b.Monthly})
		}
	}

	sortByAbsDelta := func(deltas []ResourceDelta) {
		sort.Slice(deltas, func(i, j int) bool { return math.Abs(deltas[i].Delta) > math.Abs(deltas[j].Delta) })
	}
	sortByAbsDelta(added)
	sortByAbsDelta(removed)
	sortByAbsDelta(changed)
	return added, removed, changed
}

// causeForChange attributes one changed resource's cost delta to "config",
// "price", "usage", or "unknown" — see ResourceDelta.Cause's doc comment.
// after/before are the SAME resource's ResourceCost in the after/before
// snapshot.
//
// Deliberately conservative: an empty InstanceType on either side normally
// means that snapshot predates the field (or this resource type has no
// instance type at all) — indistinguishable cases — so this never guesses
// "config" or "price" from InstanceType/SizeGB alone in that situation.
// Two empty strings must never be treated as "confirmed unchanged." SizeGB
// is checked too (when both sides have a non-zero value) so the single
// most common cost-relevant change InstanceType alone misses — an EBS/RDS
// resource resized without changing type/class — gets caught as "config"
// instead of falling through to a confidently wrong "price" whenever the
// catalog also happened to refresh in the same window.
//
// The one case where an empty InstanceType doesn't mean "give up" is when
// a usage fingerprint (MonthlyUsageQuantity/LambdaAvgDurationMs) is present
// on either side — that only happens for the usage-billed resource types
// that never carry InstanceType in the first place (lambda_function, sqs,
// ...), so it's real signal, not missing data, and gets to fall through to
// the price/usage checks below like any other resource. Priority is
// config, then price, then usage: a real usage-quantity move is only
// reported once InstanceType/SizeGB and CatalogChanged have both failed to
// explain the delta, mirroring how "price" itself is already a best-effort
// attribution, not a proof — this still can't rule out every other
// untracked attribute (IOPS, backup retention, ...).
func causeForChange(after, before ResourceCost, catalogChanged bool) string {
	hasInstanceType := after.InstanceType != "" && before.InstanceType != ""
	hasUsageSignal := after.MonthlyUsageQuantity > 0 || before.MonthlyUsageQuantity > 0 ||
		after.LambdaAvgDurationMs > 0 || before.LambdaAvgDurationMs > 0

	if !hasInstanceType && !hasUsageSignal {
		return "unknown"
	}

	if hasInstanceType {
		if after.InstanceType != before.InstanceType {
			return "config"
		}
		if after.SizeGB != 0 && before.SizeGB != 0 && after.SizeGB != before.SizeGB {
			return "config"
		}
	}
	if catalogChanged {
		return "price"
	}
	if usageQuantityChanged(after.MonthlyUsageQuantity, before.MonthlyUsageQuantity, after.MonthlyUsageQuantityStdDev, before.MonthlyUsageQuantityStdDev) ||
		// LambdaAvgDurationMs never carries a measured stddev (pkg/usage
		// only computes real variance for Sum-statistic metrics — see
		// usage.dailyPeriodSeconds' doc comment; Duration stays an
		// "Average" over the whole window) — 0, 0 always takes
		// usageQuantityChanged's flat-threshold fallback path for it.
		usageQuantityChanged(after.LambdaAvgDurationMs, before.LambdaAvgDurationMs, 0, 0) {
		return "usage"
	}
	return "unknown"
}

// usageChangeThreshold is the minimum relative difference between two
// usage-fingerprint readings (MonthlyUsageQuantity or LambdaAvgDurationMs)
// for causeForChange to call it a real consumption change rather than
// noise — floating-point drift from unit conversion, or the ordinary
// jitter between two --with-usage CloudWatch pulls of an otherwise
// unchanged workload. A relative threshold, not this package's usual fixed
// dollar epsilon (see diffResources' 0.00001), because usage quantities
// span units as different as "requests," "GB," and "milliseconds," where a
// single absolute cutoff wouldn't mean the same thing across types. This
// is the FALLBACK path only, used whenever real measured variance isn't
// available on both sides being compared — see usageQuantityChanged.
const usageChangeThreshold = 0.005

// usageQuantityChanged reports whether a usage-fingerprint value moved
// enough to explain a cost delta. Requires BOTH sides to be a real
// recorded quantity (> 0) before comparing at all: 0 means "no --usage
// override for this resource," a legitimate steady state, not a confirmed
// zero reading — treating a 0-to-nonzero transition as a proven usage
// change would risk exactly the false-positive causeForChange's
// InstanceType/SizeGB checks are already careful to avoid, so that
// transition falls through to "unknown" instead of "usage" here.
//
// afterStdDev/beforeStdDev are each snapshot's own real measured variance
// for this quantity at save time (ResourceCost.MonthlyUsageQuantityStdDev
// — 0 means unmeasured, e.g. a --usage-file value, the assumed default, or
// a snapshot saved before this field existed). When BOTH sides have real
// variance data, a change is only reported once it exceeds the two
// snapshots' own combined measured spread (population variances of
// independent samples add: combined stddev is the square root of the sum
// of squares) — a real, evidence-based threshold instead of the flat
// usageChangeThreshold guess. Falls back to usageChangeThreshold whenever
// either side lacks real variance data, preserving this function's exact
// original behavior for every snapshot pair that predates --with-usage's
// daily-granularity CloudWatch queries.
func usageQuantityChanged(after, before, afterStdDev, beforeStdDev float64) bool {
	if after <= 0 || before <= 0 {
		return false
	}
	diff := math.Abs(after - before)
	if afterStdDev > 0 && beforeStdDev > 0 {
		combinedStdDev := math.Sqrt(afterStdDev*afterStdDev + beforeStdDev*beforeStdDev)
		return diff > combinedStdDev
	}
	larger := math.Max(after, before)
	return diff/larger > usageChangeThreshold
}
