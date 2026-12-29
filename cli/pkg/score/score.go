// Package score rolls up FinOps recommendation severity and policy
// violation severity into a single Cost Score (0-100, plus a letter grade)
// — a quick "is this stack healthy" signal a team can track over time via
// pkg/history, independent of reading every individual finding.
//
// The score is deliberately available on every plan (not gated like real
// Reserved Instance/Spot savings): it's meant to be a shareable, low-effort
// health signal, not a monetized number.
package score

import (
	"sort"

	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// Per-finding penalty weights, in points. Deliberately asymmetric with
// policy weights below: a FinOps recommendation is a suggestion (nothing is
// broken), while a policy violation is a declared rule the infrastructure
// failed, so violations weigh more heavily per severity step.
const (
	finopsWeightHigh   = 8
	finopsWeightMedium = 4
	finopsWeightLow    = 2
	finopsWeightInfo   = 1
)

const (
	policyWeightCritical = 15
	policyWeightHigh     = 8
	policyWeightMedium   = 4
	policyWeightLow      = 2
)

// scale converts the per-resource-normalized penalty into score points.
// Tuned (see score_test.go and the example-fixture check in Phase 1's
// manual verification) so a handful of real findings on a small stack lands
// solidly mid-grade rather than immediately bottoming out at 0, while a
// stack with many high/critical findings per resource still reaches F.
const scale = 12.0

// Score is one run's Cost Score: a 0-100 number plus its letter grade.
type Score struct {
	Numeric int
	Grade   string
	// Breakdown decomposes the same penalty math that produced Numeric
	// into real, already-computed subtotals (see Compute) — never an
	// invented category on top of it. Empty when there are no findings at
	// all (the "empty infra scores 100/A" case).
	Breakdown []BreakdownEntry
}

// BreakdownEntry is one real subtotal behind the score: how many points a
// given, already-existing dimension (FinOps cost findings, FinOps
// governance findings, or policy violations) cost, and how many findings
// contributed to it.
type BreakdownEntry struct {
	Label  string
	Points int
	Count  int
}

// Compute rolls up recs and violations into a Score, normalized by
// resourceCount so a large infrastructure with a handful of low-severity
// findings doesn't score worse than a tiny one with the same absolute
// count. resourceCount is floored at 1 to avoid dividing by zero on an
// empty infrastructure (which also has no findings, so it scores 100/A
// regardless). recs should be the full, uncapped recommendation list (as
// from finops.GenerateFinOpsRecommendations), not a display-capped
// Selection — capping is a rendering concern and must not skew the score.
func Compute(recs []finops.Recommendation, violations []policy.Violation, resourceCount int) Score {
	if resourceCount < 1 {
		resourceCount = 1
	}

	var costPenalty, governancePenalty, policyPenaltyTotal float64
	var costCount, governanceCount, policyCount int
	for _, r := range recs {
		p := finopsPenalty(r.Severity)
		if r.Category == finops.CategoryGovernance {
			governancePenalty += p
			governanceCount++
		} else {
			costPenalty += p
			costCount++
		}
	}
	for _, v := range violations {
		policyPenaltyTotal += policyPenalty(v.Policy.Severity)
		policyCount++
	}

	penalty := costPenalty + governancePenalty + policyPenaltyTotal
	normalized := penalty / float64(resourceCount)
	deducted := normalized * scale
	numeric := 100 - deducted
	if numeric < 0 {
		numeric = 0
	}
	if numeric > 100 {
		numeric = 100
	}
	// Round once, up front, and derive both Numeric and Grade from the same
	// rounded value — otherwise Numeric and Grade can round across a grade
	// boundary differently (e.g. numeric=89.6 would round Numeric to 90 but
	// gradeFor(89.6) still returns "B", showing "90 (B)" instead of "90 (A)").
	numericRounded := int(numeric + 0.5)

	type bucket struct {
		label string
		exact float64 // unrounded points, before largest-remainder allocation
		count int
	}
	var buckets []bucket
	if costCount > 0 {
		buckets = append(buckets, bucket{i18n.N("FinOps cost findings"), costPenalty / float64(resourceCount) * scale, costCount})
	}
	if governanceCount > 0 {
		buckets = append(buckets, bucket{i18n.N("FinOps governance findings"), governancePenalty / float64(resourceCount) * scale, governanceCount})
	}
	if policyCount > 0 {
		buckets = append(buckets, bucket{i18n.N("Policy violations"), policyPenaltyTotal / float64(resourceCount) * scale, policyCount})
	}

	// Round each bucket down, then hand out the leftover points (the
	// largest-remainder method) so the buckets sum to exactly the same
	// rounded total the deduction from 100 uses — rounding each bucket
	// independently (the old behavior) could make them sum to something
	// other than what Numeric actually deducted.
	target := int(deducted + 0.5)
	points := make([]int, len(buckets))
	assigned := 0
	for i, b := range buckets {
		points[i] = int(b.exact)
		assigned += points[i]
	}
	remaining := target - assigned
	order := make([]int, len(buckets))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool {
		return buckets[order[a]].exact-float64(points[order[a]]) > buckets[order[b]].exact-float64(points[order[b]])
	})
	for i := 0; i < remaining && i < len(order); i++ {
		points[order[i]]++
	}

	var breakdown []BreakdownEntry
	for i, b := range buckets {
		breakdown = append(breakdown, BreakdownEntry{Label: b.label, Points: points[i], Count: b.count})
	}

	return Score{
		Numeric:   numericRounded,
		Grade:     gradeFor(float64(numericRounded)),
		Breakdown: breakdown,
	}
}

func finopsPenalty(severity string) float64 {
	switch severity {
	case "high":
		return finopsWeightHigh
	case "medium":
		return finopsWeightMedium
	case "low":
		return finopsWeightLow
	default: // "info", or any future/unrecognized value
		return finopsWeightInfo
	}
}

func policyPenalty(severity string) float64 {
	switch severity {
	case policy.SeverityCritical:
		return policyWeightCritical
	case policy.SeverityHigh:
		return policyWeightHigh
	case policy.SeverityMedium:
		return policyWeightMedium
	default: // SeverityLow, or any future/unrecognized value
		return policyWeightLow
	}
}

func gradeFor(numeric float64) string {
	switch {
	case numeric >= 90:
		return "A"
	case numeric >= 80:
		return "B"
	case numeric >= 70:
		return "C"
	case numeric >= 60:
		return "D"
	default:
		return "F"
	}
}
