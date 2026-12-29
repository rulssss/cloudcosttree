package tree

import (
	"fmt"
	"io"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// WithCommitmentCoverage attaches a --with-usage run's Savings Plan / RI
// coverage to a tree-mode export.Document's JSON payload, so --export json
// carries the same list-vs-effective figures the console COMMITMENT
// COVERAGE section shows. A no-op for any other document shape or when no
// inventory was fetched.
func WithCommitmentCoverage(doc export.Document, result finops.CoverageResult) export.Document {
	tj, ok := doc.JSON.(treeJSON)
	if !ok || !result.HasData {
		return doc
	}
	cc := &commitmentCoverageJSON{
		SteadyStateListMonthlyUSD:      round2(result.SteadyStateListMonthly),
		SteadyStateEffectiveMonthlyUSD: round2(result.SteadyStateEffectiveMonthly),
		CommitmentSavingsMonthlyUSD:    round2(result.CommitmentSavingsMonthly()),
	}
	if result.WholeStackListMonthly > 0 {
		cc.WholeStackListMonthlyUSD = round2(result.WholeStackListMonthly)
		cc.WholeStackEffectiveMonthlyUSD = round2(result.WholeStackEffectiveMonthly())
	}
	for _, c := range result.Covered {
		cc.Covered = append(cc.Covered, coveredResourceJSON{
			Resource:            c.Label,
			UnitsCovered:        c.Units,
			UnitsDeclared:       c.Declared,
			ListMonthlyUSD:      round2(c.ListMonthly),
			EffectiveMonthlyUSD: round2(c.EffectiveMonthly),
			Source:              c.Source,
		})
	}
	for _, sp := range result.SavingsPlans {
		cc.SavingsPlans = append(cc.SavingsPlans, savingsPlanJSON{
			Type:                 sp.Type,
			CommitmentMonthlyUSD: round2(sp.CommitmentMonthly),
			EC2InstanceFamily:    sp.EC2InstanceFamily,
			Expires:              sp.Expires,
		})
	}
	tj.CommitmentCoverage = cc
	if result.HasCoverage {
		tj.PricingBasis = "list_and_effective"
	}
	doc.JSON = tj
	return doc
}

// RenderCommitmentCoverage prints the "COMMITMENT COVERAGE" section: the
// steady-state EC2/RDS subtotal at list price vs. what the account's held
// Savings Plans / Reserved Instances actually bill it, shown as separate
// figures (never blended into the headline), plus the per-resource detail
// and the active Savings Plan inventory. Returns false and prints nothing
// when --with-usage found no commitment inventory or nothing is covered —
// the caller uses the return to decide whether a separator bar is still
// owed below.
func RenderCommitmentCoverage(w io.Writer, result finops.CoverageResult) bool {
	if !result.HasData || (!result.HasCoverage && len(result.SavingsPlans) == 0) {
		return false
	}

	printSectionHeader(w, i18n.T("COMMITMENT COVERAGE"))

	if result.HasCoverage {
		save := result.CommitmentSavingsMonthly()
		printMonthlyAmounts(w, 3,
			labelAmount{i18n.T("Steady-state EC2/RDS, list price:"), formatMonthlyUSD(result.SteadyStateListMonthly)},
			labelAmount{i18n.T("With your commitments applied:"), formatMonthlyUSD(result.SteadyStateEffectiveMonthly)},
			labelAmount{i18n.T("Your Savings Plans / RIs save:"), formatMonthlyUSD(save)})
		if result.WholeStackListMonthly > 0 {
			fmt.Fprintln(w)
			fmt.Fprintln(w, i18n.T("Whole-stack effective total:       %s/month   (list %s − %s commitments)",
				formatMonthlyUSD(result.WholeStackEffectiveMonthly()),
				formatMonthlyUSD(result.WholeStackListMonthly), formatMonthlyUSD(save)))
			for _, line := range wrapWords(i18n.T("Everything outside the covered EC2/RDS units (Lambda, S3, data transfer, autoscaled or uncovered capacity) stays at list price — this figure is the list total minus only the real commitment savings, not a full effective bill."), maxTreeLineWidth) {
				fmt.Fprintln(w, "  "+line)
			}
		}
		fmt.Fprintln(w)
		fmt.Fprintln(w, i18n.T("Covered:"))
		rows := make([]summaryTreeRow, 0, len(result.Covered))
		for _, c := range result.Covered {
			left := "  " + i18n.T("%s  ×%d of %d", c.Label, c.Units, c.Declared)
			right := i18n.T("list %s → you pay %s  (%s)",
				formatMonthlyUSD(c.ListMonthly), formatMonthlyUSD(c.EffectiveMonthly), i18n.Text(c.Source))
			rows = append(rows, summaryTreeRow{left: left, right: right})
		}
		printSummaryRows(w, rows)
		fmt.Fprintln(w)
	}

	if len(result.SavingsPlans) > 0 {
		fmt.Fprintln(w, i18n.T("Active Savings Plans:"))
		for _, sp := range result.SavingsPlans {
			line := "  " + i18n.T("%s Savings Plan — %s/month committed", sp.Type, formatMonthlyUSD(sp.CommitmentMonthly))
			if sp.EC2InstanceFamily != "" {
				line += i18n.T(", %s family", sp.EC2InstanceFamily)
			}
			if sp.Expires != "" {
				line += i18n.T(", expires %s", sp.Expires)
			}
			fmt.Fprintln(w, line)
		}
		fmt.Fprintln(w)
	}

	if !result.HasCoverage {
		for _, line := range wrapWords(i18n.T("The list prices in this report don't reflect the Savings Plan commitment above — no declared resource matched a Savings Plan rate AWS returned, so nothing could be repriced with confidence."), maxTreeLineWidth) {
			fmt.Fprintln(w, line)
		}
		fmt.Fprintln(w)
	}

	return true
}
