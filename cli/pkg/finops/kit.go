package finops

import (
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// The exported kit below is what an edition's own FinOps rules (the
// usage-based ones, which read the user's AWS account) build on, so they
// price, label, rank and phrase their findings exactly like the static
// rules in this package.

// ResourceMonthly is one resource with its current monthly cost and the
// catalog of its own region.
type ResourceMonthly = resourceMonthly

// GP3BaselineIOPS is the IOPS gp3 includes at no extra charge.
const GP3BaselineIOPS = gp3BaselineIOPS

// MonthlyHours is how many hours a month r runs (fewer for a resource on a
// non-prod schedule).
func MonthlyHours(r model.Resource) float64 { return monthlyHours(r) }

// FlattenWithCost walks resources (children included) with their monthly
// cost under calc.
func FlattenWithCost(resources []model.Resource, calc *cost.Calculator) []ResourceMonthly {
	return flattenWithCost(resources, calc)
}

// MonthlyCost is r's monthly cost under catalog (0 when unpriced).
func MonthlyCost(r model.Resource, catalog *cost.PriceCatalog) float64 {
	return monthlyCost(r, catalog)
}

// RepriceMonthly is r's monthly cost after mutate, and whether it priced.
func RepriceMonthly(r model.Resource, mutate func(*model.Resource), catalog *cost.PriceCatalog) (float64, bool) {
	return repriceMonthly(r, mutate, catalog)
}

// SingleFlagFix is the what-if Fix that sets one flag on r.
func SingleFlagFix(r model.Resource, flag, value string) *Fix { return singleFlagFix(r, flag, value) }

// InstanceFlagFor is the what-if flag that changes resourceType's instance
// type/class.
func InstanceFlagFor(resourceType string) string { return instanceFlagFor(resourceType) }

// SeverityFor maps a monthly saving to a recommendation severity.
func SeverityFor(savings float64) string { return severityFor(savings) }

// BaseLabel is the "name [Type]" label recommendations use for r.
func BaseLabel(r model.Resource) string { return baseLabel(r) }

// ScenarioTarget is r's what-if target ("name#N" when needed).
func ScenarioTarget(r model.Resource) string { return scenarioTarget(r) }

// IsAutoScaled reports whether r is part of an autoscaled group.
func IsAutoScaled(r model.Resource) bool { return isAutoScaled(r) }
