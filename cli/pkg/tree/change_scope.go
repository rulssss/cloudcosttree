package tree

import (
	"math"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
)

// ChangeScope is the set of resources a diff adds or modifies, keyed the way
// FinOps recommendations name the resource their savings come from
// (finops.BasisKeyOf). A diff's report uses it to show the recommendations
// on what the change touches first and the rest of the infrastructure
// after: a reviewer reads a PR's cost comment to learn what THIS change
// does, not to re-read every finding the infrastructure already had.
type ChangeScope struct {
	keys   map[string]bool
	groups map[[2]string]bool
}

// NewChangeScope finds what a diff adds or modifies by the same rule the
// diff's change summary uses (buildComparison), so the two never disagree:
// a resource is in the change when the baseline has no resource with its
// key (added), or when the one it matches differs in type, name, instance
// type, size, volume type or region, or in its own monthly cost (which is
// how a Multi-AZ, IOPS or count change shows). It walks the uncollapsed
// breakdowns, where each node is one resource with its own cost, so every
// resource keeps the key its FinOps recommendations carry
// (finops.BasisKeyOf). Removed resources have no recommendations of their
// own, so they add nothing.
func NewChangeScope(baseline, current cost.Breakdown) ChangeScope {
	before := map[string][]cost.Breakdown{}
	walkBreakdowns(baseline.Children, func(b cost.Breakdown) {
		k := finops.BasisKeyOf(b.Resource)
		before[k] = append(before[k], b)
	})

	scope := ChangeScope{keys: map[string]bool{}, groups: map[[2]string]bool{}}
	walkBreakdowns(current.Children, func(c cost.Breakdown) {
		k := finops.BasisKeyOf(c.Resource)
		for _, b := range before[k] {
			if !resourceChanged(b.Resource, c.Resource) && math.Abs(c.Monthly-b.Monthly) <= 0.00001 {
				return
			}
		}
		r := c.Resource
		scope.keys[k] = true
		scope.groups[[2]string{strings.ToLower(r.Type), strings.ToLower(r.InstanceType)}] = true
	})
	return scope
}

// Contains reports whether rec is about a resource the change adds or
// modifies. A per-resource recommendation matches by its resource; a
// group-level Reserved Instance finding (no single resource, see
// finops.Recommendation.ReservedGroupKey) matches when the change adds or
// modifies a resource of that group. Anything else is not in the change.
//
// A line that stands for several resources is in the change when any of
// them is.
func (s ChangeScope) Contains(rec finops.Recommendation) bool {
	for _, p := range rec.Parts {
		if s.Contains(p) {
			return true
		}
	}
	if len(rec.Parts) > 0 {
		return false
	}
	if rec.BasisKey != "" {
		return s.keys[rec.BasisKey]
	}
	if rec.ReservedGroupKey != ([2]string{}) {
		return s.groups[rec.ReservedGroupKey]
	}
	return false
}

// Empty reports whether the change adds or modifies nothing.
func (s ChangeScope) Empty() bool {
	return len(s.keys) == 0
}

func walkBreakdowns(nodes []cost.Breakdown, fn func(cost.Breakdown)) {
	for _, n := range nodes {
		fn(n)
		walkBreakdowns(n.Children, fn)
	}
}
