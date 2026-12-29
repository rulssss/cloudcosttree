package tree

import (
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Caveat is one resource whose figure in a report isn't a plain catalog
// price, and why.
type Caveat struct {
	Resource string // as the report labels it, e.g. "api [Lambda function]"
	Count    int    // same-label resources this one row stands for, at least 1
	Reason   string // "" when the catalog gave none
	// id is the resource whatever its label shows: a what-if that resizes
	// an instance changes its label, not which one it is.
	id string
}

// Label is the resource as the report's own rows show it, "×N" included.
func (c Caveat) Label() string { return c.Resource + mergedSuffix(c.Count) }

// Caveats are what a reader must know before quoting a total: the resources
// left out of it, and the ones priced from an assumed volume, size or OS.
type Caveats struct {
	Unpriced []Caveat
	Assumed  []Caveat
}

// EstimateCaveats lists breakdown's caveats, in the report's order. It walks
// the resources, not the report's merged rows: of two same-named functions,
// the one with a declared volume isn't a caveat.
func EstimateCaveats(breakdown cost.Breakdown) Caveats {
	var b caveatBuilder
	var walk func([]cost.Breakdown)
	walk = func(nodes []cost.Breakdown) {
		for _, n := range nodes {
			b.add(n.Resource, max(n.Merged, 1), n.Unavailable, n.UnavailableReason, n.AssumedVolume, n.AssumedVolumeReason)
			walk(n.Children)
		}
	}
	walk(breakdown.Children)
	return b.out
}

// WhatIfCaveats lists the caveats of a what-if's two sides: the
// infrastructure as it is and as simulated.
func WhatIfCaveats(report WhatIfReport) (original, simulated Caveats) {
	of := func(root whatIfNode) Caveats {
		var b caveatBuilder
		var walk func([]whatIfNode)
		walk = func(nodes []whatIfNode) {
			for _, n := range nodes {
				b.add(n.Resource, 1, n.NotAvailable, n.NotAvailableReason, n.AssumedVolume, n.AssumedVolumeReason)
				walk(n.Children)
			}
		}
		walk(root.Children)
		return b.out
	}
	return of(report.OriginalTree), of(report.NewTree)
}

// NotIn returns the caveats of c that other doesn't have (same resource and
// reason), so a comparison can name the "before" side's own ones without
// repeating what both sides share.
func (c Caveats) NotIn(other Caveats) Caveats {
	return Caveats{Unpriced: caveatsNotIn(c.Unpriced, other.Unpriced), Assumed: caveatsNotIn(c.Assumed, other.Assumed)}
}

func caveatsNotIn(list, other []Caveat) []Caveat {
	type key struct{ id, reason string }
	seen := make(map[key]bool, len(other))
	for _, c := range other {
		seen[key{c.id, c.Reason}] = true
	}
	var out []Caveat
	for _, c := range list {
		if !seen[key{c.id, c.Reason}] {
			out = append(out, c)
		}
	}
	return out
}

type caveatBuilder struct{ out Caveats }

func (b *caveatBuilder) add(r model.Resource, count int, unpriced bool, unpricedReason string, assumed bool, assumedReason string) {
	id := strings.ToLower(r.Type) + "\x00" + r.Name
	if unpriced {
		b.out.Unpriced = appendCaveat(b.out.Unpriced, Caveat{Resource: resourceLabel(r), Count: count, Reason: trimUnpricedSentinel(unpricedReason), id: id})
	}
	if assumed && assumedReason != "" {
		b.out.Assumed = appendCaveat(b.out.Assumed, Caveat{Resource: resourceLabel(r), Count: count, Reason: assumedReason, id: id})
	}
}

// appendCaveat adds c, or counts it into the row that already says the same
// (e.g. the same function name in two modules).
func appendCaveat(list []Caveat, c Caveat) []Caveat {
	for i := range list {
		if list[i].Resource == c.Resource && list[i].Reason == c.Reason {
			list[i].Count += c.Count
			return list
		}
	}
	return append(list, c)
}
