package tree

import (
	"strconv"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// This file converts a finops.Selection — the same data
// RenderFinOpsRecommendations prints to the console — into the shapes every
// other Build*Document table needs, so md/html/pr-comment/json/csv exports
// carry the FinOps section too, not just the console report.

// finopsRecommendationJSON is one entry in a FormatJSON
// "finops.recommendations" array.
type finopsRecommendationJSON struct {
	Resource            string  `json:"resource,omitempty"`
	Recommendation      string  `json:"recommendation"`
	EstimatedSavingsUSD float64 `json:"estimated_savings_usd"`
	// ResourceCount is how many resources the entry stands for, when more
	// than one: estimated_savings_usd is the sum of all of them, and
	// MoreTargets the fix's target on each one after the first.
	ResourceCount int      `json:"resource_count,omitempty"`
	MoreTargets   []string `json:"more_targets,omitempty"`
	Category      string   `json:"category"`
	// Severity is "high"/"medium"/"low"/"info" (see finops.severityFor) —
	// the High/Medium/Low prioritization consumers like the VS Code
	// extension badge each recommendation with.
	Severity string `json:"severity"`
	// Target/Flags/Remove/NeedsReview mirror finops.Fix, omitted entirely
	// when the recommendation has none (most of them still don't — see
	// finops.Recommendation.Fix's doc comment for which rules populate it).
	// This is what lets --export json and the VS Code extension's "Optimize"
	// checklist build a what-if scenario from a recommendation without
	// re-parsing Recommendation text — see cmd/cloudcosttree's --optimize
	// and tree.BuildOptimizeChanges, the CLI's own consumer of the same
	// finops.Fix data.
	Target string            `json:"target,omitempty"`
	Flags  map[string]string `json:"flags,omitempty"`
	Remove bool              `json:"remove,omitempty"`
	// UnresolvedTargets are the ones above a what-if can't aim: several
	// resources have that name and nothing says which one it is. The rest
	// name a single resource, with "#N" when the name alone doesn't.
	UnresolvedTargets []string `json:"unresolved_targets,omitempty"`
	NeedsReview       bool     `json:"needs_review,omitempty"`
	// InChange is set only in a diff's report: whether the recommendation
	// is on a resource the change adds or modifies (see ChangeScope).
	InChange *bool `json:"in_change,omitempty"`
}

// finopsJSON is the FormatJSON shape for the FinOps recommendations section.
// It's embedded in treeJSON/comparisonJSON/whatIfJSON as an omitempty
// pointer — nil (and therefore absent from the JSON) when there's nothing to
// report, mirroring RenderFinOpsRecommendations' own "prints nothing" case.
type finopsJSON struct {
	PotentialSavingsUSD float64 `json:"potential_savings_usd"`
	// OverlapsCombined is true when potential_savings_usd is less than the
	// sum of the recommendations' own figures because some overlap on the
	// same resource (see finops.TotalEstimatedSavings).
	OverlapsCombined bool `json:"overlaps_combined,omitempty"`
	// MonthlyTotalUSD / AddressableSharePercent mirror the console report's
	// "~Y% of the ~$Z/month estimate is addressable" line — omitted when the
	// whole-infrastructure total wasn't available (see finops.Selection).
	MonthlyTotalUSD         float64                    `json:"monthly_total_usd,omitempty"`
	AddressableSharePercent float64                    `json:"addressable_share_percent,omitempty"`
	Recommendations         []finopsRecommendationJSON `json:"recommendations"`
}

var finopsCSVHeaders = []string{"resource", "recommendation", "estimated_savings_usd", "category", "severity", "resource_count"}

// buildFinOpsSection builds the FinOps recommendations section shared by
// every export format: a Summary KV ("FinOps Potential Savings"), a display
// Table (md/html/pr-comment), flat CSV rows, and a JSON payload. ok is false
// when there's nothing to report at all — mirrors
// RenderFinOpsRecommendations' own "prints nothing" case — so callers skip
// adding an empty section instead of exporting a table with a header and no
// rows.
//
// In the fallback case (no real economic savings — see finops.Selection),
// this exports the same condensed governance nudge the console shows, as
// rows with an empty "resource" cell and category "governance"/"info": there
// is no single resource to attribute a grouped finding to.
func buildFinOpsSection(infra model.Infrastructure, sel finops.Selection) (summary export.KV, table export.Table, csvRows [][]string, payload *finopsJSON, ok bool) {
	return buildFinOpsSectionFor(infra, sel, i18n.N("No significant cost-saving opportunities were detected in this infrastructure."))
}

// buildFinOpsSectionFor is buildFinOpsSection with the fallback's "nothing
// to save" line given by the caller, for a section about part of the
// infrastructure (a diff's change) rather than all of it.
func buildFinOpsSectionFor(infra model.Infrastructure, sel finops.Selection, noSavingsMessage string) (summary export.KV, table export.Table, csvRows [][]string, payload *finopsJSON, ok bool) {
	hasContent := (sel.Fallback && len(sel.GovernanceNudge) > 0) || (!sel.Fallback && len(sel.Entries) > 0)
	if !hasContent {
		return export.KV{}, export.Table{}, nil, nil, false
	}

	summary = export.KV{Key: i18n.Mark("FinOps Potential Savings"), Value: i18n.N("%s/month", formatMonthlyUSD(sel.Total))}
	table = export.Table{Title: i18n.Mark("FinOps Recommendations"), Headers: []string{i18n.Mark("Resource"), i18n.Mark("Recommendation"), i18n.Mark("Est. Savings/mo")}}
	payload = &finopsJSON{PotentialSavingsUSD: round2(sel.Total), OverlapsCombined: sel.Combined}
	if pct := sel.AddressableSharePercent(); pct >= 0.5 {
		payload.MonthlyTotalUSD = round2(sel.MonthlyTotal)
		payload.AddressableSharePercent = round2(pct)
	}

	addRow := func(resource, message string, savings float64, category, severity string, count int, fixes []*finops.Fix) {
		savingsCell := ""
		if savings > 0 {
			savingsCell = formatMonthlyUSD(savings)
			if count > 1 {
				savingsCell = i18n.N("%s (%d resources)", savingsCell, count)
			}
		}
		table.Rows = append(table.Rows, export.Row{Cells: []string{resource, message, savingsCell}})
		csvRows = append(csvRows, []string{resource, message, csvFloat(savings), category, severity, strconv.Itoa(count)})
		row := finopsRecommendationJSON{
			Resource:            resource,
			Recommendation:      message,
			EstimatedSavingsUSD: round2(savings),
			Category:            category,
			Severity:            severity,
		}
		if count > 1 {
			row.ResourceCount = count
		}
		if len(fixes) > 0 {
			fix := fixes[0]
			for i, f := range fixes {
				target, ok := optimizeTarget(infra, f)
				if !ok {
					target = f.Target
					row.UnresolvedTargets = append(row.UnresolvedTargets, target)
				}
				if i == 0 {
					row.Target = target
				} else {
					row.MoreTargets = append(row.MoreTargets, target)
				}
			}
			row.Flags = fix.Flags
			row.Remove = fix.Remove
			row.NeedsReview = fix.NeedsReview
		}
		payload.Recommendations = append(payload.Recommendations, row)
	}

	if sel.Fallback {
		addRow("", noSavingsMessage, 0, "info", "info", 1, nil)
		for _, nudge := range sel.GovernanceNudge {
			addRow("", nudge, 0, finops.CategoryGovernance, "info", 1, nil)
		}
		return summary, table, csvRows, payload, true
	}

	for _, r := range sel.Entries {
		addRow(r.Resource, r.Message, r.EstimatedSavings, r.Category, r.Severity, r.ResourceCount(), r.Fixes())
	}
	return summary, table, csvRows, payload, true
}

// Diff report FinOps text. A diff's FinOps findings are split in two (see
// ChangeScope): the resources the change adds or modifies, shown first and
// expanded, and the rest of the infrastructure, folded away.
const (
	finopsChangeTitle      = "FinOps — In this change"
	finopsRestTitle        = "FinOps — Rest of the infrastructure"
	finopsChangeNoSavings  = "No cost-saving opportunities on the resources this change adds or modifies."
	finopsChangeNoneFound  = "No FinOps recommendations on the resources this change adds or modifies."
	finopsChangeNothing    = "This change doesn't add or modify any resource."
	finopsRestNoSavings    = "No significant cost-saving opportunities were detected in the rest of the infrastructure."
	finopsChangeSummaryKey = "FinOps savings in this change"
	finopsRestSummaryKey   = "FinOps savings, rest of the infrastructure"
	finopsChangeCSVTitle   = "FinOps Recommendations (this change)"
)

// diffFinOps is a diff report's FinOps section, split by ChangeScope.
type diffFinOps struct {
	summary       []export.KV
	changeTable   export.Table // goes right after the change summary
	restTable     export.Table // goes where the FinOps table always went
	hasRest       bool
	csvTables     []export.CSVTable
	payload       *finopsJSON // whole infrastructure, entries marked in_change
	changePayload *finopsJSON
}

// buildDiffFinOps splits sel (the whole current infrastructure's FinOps
// selection) with scope. ok is false when the whole infrastructure has
// nothing to report, the same case in which buildFinOpsSection adds no
// section.
func buildDiffFinOps(infra model.Infrastructure, sel finops.Selection, scope ChangeScope) (d diffFinOps, ok bool) {
	_, _, wholeCSV, wholePayload, hasWhole := buildFinOpsSection(infra, sel)
	if !hasWhole {
		return d, false
	}
	d.payload = wholePayload
	if !sel.Fallback && len(wholePayload.Recommendations) == len(sel.Entries) {
		for i, r := range sel.Entries {
			in := scope.Contains(r)
			wholePayload.Recommendations[i].InChange = &in
		}
	}
	d.csvTables = append(d.csvTables, export.CSVTable{Title: "FinOps Recommendations", Headers: finopsCSVHeaders, Rows: wholeCSV})

	change, rest := finops.SplitSelection(sel, scope.Contains)

	_, changeTable, changeCSV, changePayload, hasChange := buildFinOpsSectionFor(infra, change, i18n.N(finopsChangeNoSavings))
	if hasChange {
		d.changeTable = changeTable
		d.changePayload = changePayload
		d.csvTables = append(d.csvTables, export.CSVTable{Title: finopsChangeCSVTitle, Headers: finopsCSVHeaders, Rows: changeCSV})
	} else {
		d.changeTable = export.Table{
			Headers: []string{i18n.Mark("Resource"), i18n.Mark("Recommendation"), i18n.Mark("Est. Savings/mo")},
			Rows:    []export.Row{{Cells: []string{"", noneFoundMessage(scope), ""}}},
		}
	}
	d.changeTable.Title = i18n.Mark(finopsChangeTitle)
	d.changeTable.Open = true

	if change.Fallback || !hasChange {
		d.summary = append(d.summary, export.KV{Key: i18n.Mark(finopsChangeSummaryKey), Value: i18n.N("none found")})
	} else {
		d.summary = append(d.summary, export.KV{Key: i18n.Mark(finopsChangeSummaryKey), Value: i18n.N("%s/month", formatMonthlyUSD(change.Total))})
	}

	_, restTable, _, _, hasRest := buildFinOpsSectionFor(infra, rest, i18n.N(finopsRestNoSavings))
	if hasRest {
		d.hasRest = true
		d.restTable = restTable
		d.restTable.Title = i18n.Mark(finopsRestTitle)
		if !rest.Fallback {
			d.summary = append(d.summary, export.KV{Key: i18n.Mark(finopsRestSummaryKey), Value: i18n.N("%s/month (%s)", formatMonthlyUSD(rest.Total), i18n.NPlural(rest.CostCount(), "%d recommendation", "%d recommendations", rest.CostCount()))})
		}
	}
	return d, true
}

// noneFoundMessage is the change section's text when nothing in it has a
// recommendation: a change that touches no resource at all (a removal, or no
// change) says so rather than "nothing on what it touches".
func noneFoundMessage(scope ChangeScope) string {
	if scope.Empty() {
		return i18n.N(finopsChangeNothing)
	}
	return i18n.N(finopsChangeNoneFound)
}
