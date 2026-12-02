// Package reconcile holds the result types of an estimate-vs-actual-bill
// reconciliation (--reconcile): what the core renders and exports. Reading
// the actual bill is done by the linked edition (see pkg/edition).
package reconcile

// DriftMinAbsUSD and DriftMinPct define the noise floor for a drift line: a
// service (or resource) delta counts as real drift only if it clears BOTH an
// absolute floor and a fraction of the larger of its estimate/actual. Below
// that it is folded into the "N services on track" summary instead of being
// listed. Exported so the renderer can label the threshold.
const (
	DriftMinAbsUSD = 1.0
	DriftMinPct    = 0.03
)

// Drift classification labels. These describe the arithmetic relationship
// between estimate and actual — never a diagnosed root cause.
const (
	DriftClassUnmodeled     = "unmodeled-service" // billed, nothing in the IaC maps to it
	DriftClassUnderEstimate = "under-estimate"    // in IaC, billed more than list price
	DriftClassOverEstimate  = "over-estimate"     // in IaC, billed less than list price
	DriftClassOnTrack       = "on-track"          // within the noise floor
)

// NodeRecon is one IaC resource lined up against its real bill. Populated
// only for resources Cost Explorer reports at resource granularity — EC2
// instances plus the other things billed under the EC2-Compute service
// (EBS volumes, NAT gateways, EIPs), matched by resource id.
type NodeRecon struct {
	Label           string
	ResourceID      string
	Service         string // Cost Explorer SERVICE this resource bills under
	EstimateMonthly float64
	ActualMonthly   float64
	DeltaMonthly    float64
}

// ServiceRecon rolls the IaC estimate and the real bill up to one AWS
// service — the resolution available for everything Cost Explorer doesn't
// break out per resource. EstimateMonthly is a best-effort sum of the tree's
// own resources mapped to this service by type; it is labelled as an
// estimate roll-up, never presented as authoritative.
type ServiceRecon struct {
	Service         string
	EstimateMonthly float64
	ActualMonthly   float64
	DeltaMonthly    float64
	InIaC           bool
}

// TagRecon rolls the IaC estimate and the real bill up to one value of a
// cost-allocation tag key (from --cost-allocation-tag). Value "" is spend
// with no value for that key on either side.
type TagRecon struct {
	Value           string
	EstimateMonthly float64
	ActualMonthly   float64
	DeltaMonthly    float64
	InIaC           bool
}

// ReconcileResult is the estimate-vs-actual delta report — the product of
// --reconcile.
type ReconcileResult struct {
	TotalEstimateMonthly   float64
	TotalActualMonthly     float64
	PerResource            []NodeRecon
	Services               []ServiceRecon
	BilledNotInIaC         []ServiceRecon
	TagKey                 string
	ByTag                  []TagRecon
	Start                  string
	End                    string
	Days                   int
	ResourceLevelAvailable bool
	ResourceLevelSkipped   bool
	FromCache              bool
	HasData                bool

	// Drift is the delta-first drill-down: the total estimate/actual gap
	// decomposed into signed per-service contributions (each classified by
	// the arithmetic relationship, not a guessed root cause) plus the
	// resources contributing most to it. nil when there is no data.
	Drift *DriftResult
}

// ServiceDrift is one service's signed contribution to the total estimate-vs-
// actual gap, plus its classification and its share of the net drift.
type ServiceDrift struct {
	ServiceRecon
	Class           string
	ShareOfDriftPct float64 // signed; 0 (omitted) when net drift is below the floor
}

// DriftResult decomposes the reconciliation's headline delta into where it
// comes from: per-service contributions ranked by absolute size, and the
// individual resources moving the number most.
type DriftResult struct {
	TotalDriftMonthly  float64
	DriftPctOfEstimate float64
	Direction          string // "over" | "under" | "on_track"
	ByService          []ServiceDrift
	OnTrackCount       int
	OnTrackNetMonthly  float64
	TopResources       []NodeRecon
}
