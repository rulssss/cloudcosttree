package finops

import "github.com/rulssss/cloudcosttree/cli/pkg/i18n"

// This file answers a different question from reserved_coverage.go. That one
// asks "should you buy MORE Reserved Instances" (a forward-looking gap).
// This one asks "given the Savings Plans and Reserved Instances you ALREADY
// hold, what do you actually pay" — so the report can show list price and
// your effective rate as separate figures instead of a single list number a
// reader with commitments would misread as their bill.
//
// Nothing here is inferred: Reserved rates come from the price catalog's own
// 1-year no-upfront band (cost.PriceCatalog.ReservedSavingsHourly, the same
// real bulk-API rate reserved_coverage.go uses) and Savings Plan rates come
// straight from savingsplans:DescribeSavingsPlanRates (AWS's own per-usage-
// type discounted number). A resource with no confirmable commitment match
// stays at list price — never a guessed discount.

// SavingsPlanInfo is one active Savings Plan, flattened for display.
type SavingsPlanInfo struct {
	Type              string // "Compute" | "EC2Instance" | "SageMaker"
	CommitmentMonthly float64
	Region            string // "" for Compute (applies everywhere)
	EC2InstanceFamily string // set only for EC2Instance plans
	Expires           string // RFC3339, as returned by AWS
}

// CoveredResource is one (type, instanceType) group with a confirmed
// commitment covering some or all of its steady-state units.
type CoveredResource struct {
	Label            string
	Units            int // units actually covered
	Declared         int // units declared in the IaC
	ListMonthly      float64
	EffectiveMonthly float64
	Source           string // SourceReserved or SourceSavingsPlan
}

// CoverageResult is what commitment-coverage matching produces: the steady-state EC2/RDS
// subtotal at list price vs. what the account's held commitments actually
// bill it, plus the per-group detail and the Savings Plan inventory.
type CoverageResult struct {
	SteadyStateListMonthly      float64
	SteadyStateEffectiveMonthly float64
	Covered                     []CoveredResource
	SavingsPlans                []SavingsPlanInfo
	HasData                     bool // inventory was fetched
	HasCoverage                 bool // something is actually covered
	// WholeStackListMonthly is the whole cost tree's list-price total, set
	// by the caller (not the matching) — the base for WholeStackEffectiveMonthly.
	WholeStackListMonthly float64
}

// CommitmentSavingsMonthly is list minus effective for the covered subtree —
// the real dollars the account's held Savings Plans / Reserved Instances
// take off the bill (list rate minus the AWS-returned effective rate on the
// covered units).
func (c CoverageResult) CommitmentSavingsMonthly() float64 {
	return c.SteadyStateListMonthly - c.SteadyStateEffectiveMonthly
}

// WholeStackEffectiveMonthly is the whole tree's list total minus the
// commitment savings: covered EC2/RDS units bill at their effective rate,
// everything else (Lambda, S3, data transfer, autoscaled or uncovered
// capacity) stays at list. Not a blended headline — the caller shows it as
// its own clearly-labelled figure next to the list total.
func (c CoverageResult) WholeStackEffectiveMonthly() float64 {
	return c.WholeStackListMonthly - c.CommitmentSavingsMonthly()
}

// What covers a resource. Its other languages are found with i18n.Text.
var (
	SourceReserved    = i18n.Mark("Reserved Instance")
	SourceSavingsPlan = i18n.Mark("Savings Plan")
)
