package tree

import "github.com/rulssss/cloudcosttree/cli/pkg/finops"

// BuildOptimizeChanges converts a display-ready FinOps recommendation list
// (as returned by computeFinOpsSelection/finops.SelectForDisplay — the same
// tier-capped set a report already shows) into the what-if scenario
// --optimize applies: every recommendation whose finops.Fix is both present
// and not NeedsReview. Multiple safe fixes targeting the same resource (e.g.
// an old-generation instance that's also tagged non-prod) are merged into
// one TargetChange with a unioned Flags map, rather than one entry per
// finding — matching how a human would hand-write a --scenario file. A
// target already carrying a Remove fix is left alone if a second Flags fix
// also names it (Remove wins, first one seen) — deleting and re-flagging the
// same resource in one scenario doesn't happen in practice today (the
// orphan-deletion rules only ever fire on resources no declared-config rule
// also touches), so this is a defensive fallback, not an expected case.
//
// skipped carries every recommendation left out (no Fix, or NeedsReview) so
// the caller can print an honest "N applied, M need manual review" summary
// instead of silently dropping them.
func BuildOptimizeChanges(recs []finops.Recommendation) (applied []TargetChange, skipped []finops.Recommendation) {
	order := make([]string, 0, len(recs))
	byTarget := make(map[string]*TargetChange)

	for _, rec := range recs {
		if rec.Fix == nil || rec.Fix.NeedsReview {
			skipped = append(skipped, rec)
			continue
		}

		target := rec.Fix.Target
		existing, ok := byTarget[target]
		if !ok {
			order = append(order, target)
			if rec.Fix.Remove {
				byTarget[target] = &TargetChange{Target: target, Remove: true}
			} else {
				byTarget[target] = &TargetChange{Target: target, Flags: cloneFlags(rec.Fix.Flags)}
			}
			continue
		}

		if existing.Remove || rec.Fix.Remove {
			// First-Remove-wins: see doc comment above.
			continue
		}
		for k, v := range rec.Fix.Flags {
			existing.Flags[k] = v
		}
	}

	applied = make([]TargetChange, 0, len(order))
	for _, target := range order {
		applied = append(applied, *byTarget[target])
	}
	return applied, skipped
}

func cloneFlags(flags map[string]string) map[string]string {
	out := make(map[string]string, len(flags))
	for k, v := range flags {
		out[k] = v
	}
	return out
}
