package history

import (
	"math"
	"sort"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// MissingTagLabel is the group value used for a resource whose Tags map
// either has no entry at all for the requested key, or was recorded before
// ResourceCost.Tags existed. Deliberately distinguished from a real
// empty-string tag value (Tags[key] == "" with the map's ok-bool true) —
// see resolveTagGroup — because "not tagged at all" and "tagged with an
// empty string" are different real-world states a user re-tagging their
// infrastructure would want told apart, not silently merged.
const MissingTagLabel = "(untagged)"

// TagGroupTotal is one tag-value group's total monthly cost in each
// snapshot, computed independently per snapshot (no cross-snapshot
// resource matching involved) — the same shape/sorting convention as
// TypeDelta in compare.go, just grouped by a resolved tag value instead of
// resource Type.
type TagGroupTotal struct {
	Group  string  `json:"group"`
	Before float64 `json:"before"`
	After  float64 `json:"after"`
	Delta  float64 `json:"delta"`
}

// TagGroupMove is a resource that existed in both snapshots (same Path,
// per resourcePath's matching key — same identity rule as Compare uses)
// but whose resolved tag-group value differs between before and after: a
// reallocation, not an infrastructure add/remove. BeforeMonthly/
// AfterMonthly are the resource's own Monthly on each side — its cost may
// or may not have also changed independently of the move; both are
// reported side by side rather than folded into one Delta, since "which
// group it's in" and "what it costs" are separate facts here. A resource
// that moved is NEVER also reported in TagGroupCompareResult.Changed, even
// when its Monthly also changed in the same window — see CompareByTag.
type TagGroupMove struct {
	Path          string  `json:"path"`
	Type          string  `json:"type"`
	FromGroup     string  `json:"from_group"`
	ToGroup       string  `json:"to_group"`
	BeforeMonthly float64 `json:"before_monthly"`
	AfterMonthly  float64 `json:"after_monthly"`
}

// TagGroupResourceDelta is one resource's contribution to the Added/
// Removed/Changed buckets of a TagGroupCompareResult. Group is the tag
// value the resource belongs to on whichever snapshot side is relevant
// (the After-side group for Added/Changed, the Before-side group for
// Removed — for Changed this is unambiguous by construction, since Changed
// only ever holds resources whose group did NOT move between snapshots).
// Cause is only set on Changed entries, produced by calling this package's
// own causeForChange as a pure subroutine — same "config"/"price"/"usage"/
// "unknown" vocabulary as ResourceDelta.Cause, describing why THIS
// resource's own cost moved while it stayed in the same group.
type TagGroupResourceDelta struct {
	Path   string  `json:"path"`
	Type   string  `json:"type"`
	Group  string  `json:"group"`
	Before float64 `json:"before,omitempty"`
	After  float64 `json:"after,omitempty"`
	Delta  float64 `json:"delta"`
	Cause  string  `json:"cause,omitempty"`
}

// TagGroupCompareResult is the outcome of CompareByTag(a, b, tagKey) — a
// report that answers "why did the total cost attributed to tag value X
// change," which is a materially different question from Compare's "why
// did resource X's own cost change" (see this file's and compare.go's doc
// comments). Deliberately independent of CompareResult: nothing here
// reads from or writes back into Compare's types.
type TagGroupCompareResult struct {
	TagKey  string                  `json:"tag_key"`
	Groups  []TagGroupTotal         `json:"groups"`
	Moved   []TagGroupMove          `json:"moved"`
	Added   []TagGroupResourceDelta `json:"added"`
	Removed []TagGroupResourceDelta `json:"removed"`
	Changed []TagGroupResourceDelta `json:"changed"`
}

// resolveTagGroup resolves one resource's group value for tagKey. Uses the
// map's ok-bool, not just presence-with-nonzero-value, to distinguish "key
// absent entirely" (including a nil Tags map, e.g. a pre-Tags-field
// snapshot) from "key present with a real empty-string value" — both look
// identical if you only check Tags[tagKey] == "", but they're different
// states worth reporting separately. Lookup is case-sensitive, matching
// pkg/policy/eval.go's existing tags.X lookup: real cloud tag keys are
// case-sensitive, so normalizing case here would misrepresent how tagging
// actually works.
func resolveTagGroup(r ResourceCost, tagKey string) string {
	v, ok := r.Tags[tagKey]
	if !ok {
		return MissingTagLabel
	}
	return v
}

// AvailableTagKeys returns the sorted, de-duplicated set of tag keys
// actually present across both snapshots' resources — used to build a
// "did you mean" hint when --group-by-tag matches nothing.
func AvailableTagKeys(a, b Snapshot) []string {
	seen := make(map[string]bool)
	collect := func(resources []ResourceCost) {
		for _, r := range resources {
			for k := range r.Tags {
				seen[k] = true
			}
		}
	}
	collect(a.Resources)
	collect(b.Resources)

	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// CompareByTag computes the tag-value allocation view between two
// snapshots for tagKey — a separate, additive report alongside Compare's
// resource-cause attribution. a is "before", b is "after," same convention
// as Compare. Unlike Compare, a resource's own cost delta is NOT the
// question here: retagging never changes what a resource itself costs, so
// this never competes with causeForChange's config/price/usage
// attribution — it explains a *group's* total instead (see each type's
// doc comment above for how the four outcomes — a group's raw totals, a
// resource moving between groups, and genuine adds/removes/in-place
// changes scoped to a group — are kept distinct rather than conflated).
//
// Returns an error if tagKey resolves to MissingTagLabel for every
// resource in BOTH snapshots — almost certainly a typo'd key — rather than
// silently returning an all-"(untagged)" result. Callers wanting a
// friendlier message can pair this with AvailableTagKeys.
func CompareByTag(a, b Snapshot, tagKey string) (TagGroupCompareResult, error) {
	result := TagGroupCompareResult{TagKey: tagKey}
	// make(..., 0) up front, not left as TagGroupCompareResult's nil zero
	// value: Moved/Added/Removed/Changed are only ever assigned via append
	// below, so a genuinely empty one (confirmed live: comparing two real
	// snapshots came back with Changed nil — no resource both kept its tag
	// group AND moved cost independently) would otherwise serialize as JSON
	// `null` instead of `[]`, breaking any consumer that assumes an array.
	// Groups can't hit this in practice (the length check just below always
	// returns an error first when it would be empty) but gets the same
	// treatment for consistency.
	result.Groups = make([]TagGroupTotal, 0)
	result.Moved = make([]TagGroupMove, 0)
	result.Added = make([]TagGroupResourceDelta, 0)
	result.Removed = make([]TagGroupResourceDelta, 0)
	result.Changed = make([]TagGroupResourceDelta, 0)

	// Group totals: independent per-snapshot aggregation, no cross-
	// snapshot matching needed — same union/sort pattern as diffByType.
	beforeTotals := make(map[string]float64)
	for _, r := range a.Resources {
		beforeTotals[resolveTagGroup(r, tagKey)] += r.Monthly
	}
	afterTotals := make(map[string]float64)
	for _, r := range b.Resources {
		afterTotals[resolveTagGroup(r, tagKey)] += r.Monthly
	}
	seenGroups := make(map[string]bool, len(beforeTotals)+len(afterTotals))
	for g := range beforeTotals {
		seenGroups[g] = true
	}
	for g := range afterTotals {
		seenGroups[g] = true
	}
	if len(seenGroups) == 0 || (len(seenGroups) == 1 && seenGroups[MissingTagLabel]) {
		return TagGroupCompareResult{}, i18n.Errorf("tag key %q was not found on any resource in either snapshot", tagKey)
	}
	for g := range seenGroups {
		before, after := beforeTotals[g], afterTotals[g]
		result.Groups = append(result.Groups, TagGroupTotal{Group: g, Before: before, After: after, Delta: after - before})
	}
	sort.Slice(result.Groups, func(i, j int) bool {
		return math.Abs(result.Groups[i].Delta) > math.Abs(result.Groups[j].Delta)
	})

	// Per-resource classification, same Path-keyed matching as diffResources.
	beforeByPath := make(map[string]ResourceCost, len(a.Resources))
	for _, r := range a.Resources {
		beforeByPath[r.Path] = r
	}
	afterByPath := make(map[string]ResourceCost, len(b.Resources))
	for _, r := range b.Resources {
		afterByPath[r.Path] = r
	}

	catalogChanged := a.CatalogLastUpdated != "" && b.CatalogLastUpdated != "" && a.CatalogLastUpdated != b.CatalogLastUpdated

	for path, after := range afterByPath {
		before, existed := beforeByPath[path]
		if !existed {
			group := resolveTagGroup(after, tagKey)
			result.Added = append(result.Added, TagGroupResourceDelta{
				Path: path, Type: after.Type, Group: group, After: after.Monthly, Delta: after.Monthly,
			})
			continue
		}

		beforeGroup := resolveTagGroup(before, tagKey)
		afterGroup := resolveTagGroup(after, tagKey)
		if beforeGroup != afterGroup {
			result.Moved = append(result.Moved, TagGroupMove{
				Path: path, Type: after.Type,
				FromGroup: beforeGroup, ToGroup: afterGroup,
				BeforeMonthly: before.Monthly, AfterMonthly: after.Monthly,
			})
			continue
		}

		if after.Monthly != before.Monthly {
			result.Changed = append(result.Changed, TagGroupResourceDelta{
				Path: path, Type: after.Type, Group: afterGroup,
				Before: before.Monthly, After: after.Monthly, Delta: after.Monthly - before.Monthly,
				Cause: causeForChange(after, before, catalogChanged),
			})
		}
	}
	for path, before := range beforeByPath {
		if _, stillExists := afterByPath[path]; stillExists {
			continue
		}
		group := resolveTagGroup(before, tagKey)
		result.Removed = append(result.Removed, TagGroupResourceDelta{
			Path: path, Type: before.Type, Group: group, Before: before.Monthly, Delta: -before.Monthly,
		})
	}

	sortByAbsDelta := func(deltas []TagGroupResourceDelta) {
		sort.Slice(deltas, func(i, j int) bool { return math.Abs(deltas[i].Delta) > math.Abs(deltas[j].Delta) })
	}
	sortByAbsDelta(result.Added)
	sortByAbsDelta(result.Removed)
	sortByAbsDelta(result.Changed)
	sort.Slice(result.Moved, func(i, j int) bool {
		return math.Abs(result.Moved[i].AfterMonthly-result.Moved[i].BeforeMonthly) > math.Abs(result.Moved[j].AfterMonthly-result.Moved[j].BeforeMonthly)
	})

	return result, nil
}
