package tree

import (
	"fmt"
	"io"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
	"github.com/rulssss/cloudcosttree/cli/pkg/score"
)

// RenderCostScore prints the "COST SCORE" console section — a Cost Score
// (see pkg/score) always has a value (unlike FinOps/policy sections, which
// can be empty), so unlike RenderFinOpsRecommendations/RenderPolicyViolations
// this never returns "did it print" — callers can assume it always did.
// sc.Breakdown (empty for a clean infrastructure) prints beneath the
// banner so the grade is never just an opaque number — each line is a
// real subtotal of the same penalty math that produced it, never an
// invented category (see score.Compute's own doc comment).
func RenderCostScore(w io.Writer, sc score.Score) {
	line := strings.Repeat("─", sectionWidth)
	fmt.Fprintln(w, line)
	fmt.Fprintln(w, i18n.T("COST SCORE: %s (%d/100)", sc.Grade, sc.Numeric))
	for _, entry := range sc.Breakdown {
		if entry.Points > 0 {
			fmt.Fprintf(w, "  -%d  %s (%d)\n", entry.Points, i18n.Tr(entry.Label), entry.Count)
		} else {
			fmt.Fprintf(w, "   %d  %s (%d)\n", entry.Points, i18n.Tr(entry.Label), entry.Count)
		}
	}
	fmt.Fprintln(w, line)
}

// ComputeCostScore computes the Cost Score for a plain cost tree (tree/
// analyze/diff's non-what-if path) — resourceCount is the same collapsed/
// flattened node count BuildTreeDocument's "Cost Score" summary row uses,
// so the console and export figures always agree.
func ComputeCostScore(breakdown cost.Breakdown, recs []finops.Recommendation, violations []policy.Violation) score.Score {
	children, _ := collapseBreakdowns(breakdown.Children, "")
	allNodes := flattenBreakdowns(children)
	return score.Compute(recs, violations, len(allNodes))
}

// ComputeWhatIfCostScore is ComputeCostScore's what-if-report counterpart,
// matching BuildWhatIfDocument's resourceCount derivation (the collapsed
// what-if display tree, flattened the same way its CSV export already
// does).
func ComputeWhatIfCostScore(report WhatIfReport, recs []finops.Recommendation, violations []policy.Violation) score.Score {
	displayNodes := buildWhatIfDisplayTree(report.NewTree.Children, nil, report.DeltaByKey)
	collapsed, _ := collapseWhatIfDisplay(displayNodes, "")
	resourceNodes := buildResourceWhatIfNodes(collapsed)
	return score.Compute(recs, violations, len(flattenResourceWhatIfNodesCSV(resourceNodes, 0)))
}
