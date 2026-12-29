package tree

import (
	"fmt"

	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// BuildOptimizeChanges converts a FinOps recommendation list
// (finops.Selection's Uncapped) into the what-if scenario
// --optimize applies: every recommendation whose finops.Fix is both present
// and not NeedsReview. Multiple safe fixes targeting the same resource (e.g.
// an old-generation instance that's also tagged non-prod) are merged into
// one TargetChange with a unioned Flags map, rather than one entry per
// finding — matching how a human would hand-write a --scenario file. A
// resource that is to be removed takes no flag, whichever fix comes first
// (an unattached gp2 volume gets both a removal and a gp3 change).
//
// skipped carries every recommendation left out (no Fix, or NeedsReview) so
// the caller can print an honest "N applied, M need manual review" summary
// instead of silently dropping them.
//
// A target shared by several resources (the same address in two stacks, the
// same name in two modules) becomes the "#N" of the one the recommendation is
// for; unresolved carries the ones where that can't be told, so that one of
// them doesn't make the whole scenario fail or land on the wrong resource.
func BuildOptimizeChanges(infra model.Infrastructure, recs []finops.Recommendation) (applied []TargetChange, skipped []finops.Recommendation, unresolved []*finops.Fix) {
	order := make([]string, 0, len(recs))
	byTarget := make(map[string]*TargetChange)

	add := func(target string, fix *finops.Fix) {
		existing, ok := byTarget[target]
		if !ok {
			order = append(order, target)
			if fix.Remove {
				byTarget[target] = &TargetChange{Target: target, Remove: true}
			} else {
				byTarget[target] = &TargetChange{Target: target, Flags: cloneFlags(fix.Flags)}
			}
			return
		}
		if fix.Remove {
			*existing = TargetChange{Target: target, Remove: true}
		}
		if existing.Remove {
			return // a removal wins over any flag: see the doc comment above
		}
		for k, v := range fix.Flags {
			existing.Flags[k] = v
		}
	}
	for _, rec := range recs {
		if rec.Fix == nil || rec.Fix.NeedsReview {
			skipped = append(skipped, rec)
			continue
		}
		for _, fix := range rec.Fixes() {
			if target, ok := optimizeTarget(infra, fix); ok {
				add(target, fix)
			} else {
				unresolved = append(unresolved, fix)
			}
		}
	}

	applied = make([]TargetChange, 0, len(order))
	for _, target := range order {
		applied = append(applied, *byTarget[target])
	}
	return applied, skipped, unresolved
}

// optimizeTarget is the what-if target that names only the resource fix is
// for.
func optimizeTarget(infra model.Infrastructure, fix *finops.Fix) (string, bool) {
	matches := resourcesMatching(infra.Resources, fix.Target)
	if len(matches) == 1 {
		return fix.Target, true
	}
	if fix.Remove || fix.StackPath == "" {
		// A removal shifts the "#N" of the resources after it.
		return "", false
	}
	found := 0
	for i, r := range matches {
		if r.StackPath == fix.StackPath {
			if found != 0 {
				return "", false
			}
			found = i + 1
		}
	}
	return fmt.Sprintf("%s#%d", fix.Target, found), found != 0
}

func cloneFlags(flags map[string]string) map[string]string {
	out := make(map[string]string, len(flags))
	for k, v := range flags {
		out[k] = v
	}
	return out
}
