package tree

import (
	"fmt"
	"io"
	"math"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/reconcile"
)

// RenderReconcile prints the "RECONCILIATION (estimate vs. actual)" section:
// the IaC list-price estimate next to what AWS actually billed over the
// lookback window (scaled to a monthly run-rate), per EC2 instance where
// Cost Explorer reports resource granularity, per service everywhere else,
// plus an explicit list of services AWS billed that no IaC resource maps to.
func RenderReconcile(w io.Writer, r reconcile.ReconcileResult) bool {
	if !r.HasData {
		return false
	}
	printSectionHeader(w, "RECONCILIATION (estimate vs. actual)")

	fmt.Fprintf(w, "Window: last %d days (%s to %s), scaled to a monthly run-rate\n", r.Days, r.Start, r.End)
	if r.FromCache {
		fmt.Fprintln(w, "(cached — pass --reconcile-refresh to re-query Cost Explorer)")
	}
	if r.ResourceLevelSkipped {
		for _, line := range wrapWords(fmt.Sprintf("Window is longer than %d days — per-instance detail isn't retained that far back, so this reconciliation is at service resolution only.", 14), maxTreeLineWidth) {
			fmt.Fprintln(w, line)
		}
	} else if !r.ResourceLevelAvailable {
		for _, line := range wrapWords("Cost Explorer resource-level data isn't enabled for this account — reconciliation is at service resolution only. Enable it in the Cost Explorer settings page for per-instance detail.", maxTreeLineWidth) {
			fmt.Fprintln(w, line)
		}
	}
	fmt.Fprintln(w)

	fmt.Fprintf(w, "IaC estimate (list price):  %s/month\n", formatMonthlyUSD(r.TotalEstimateMonthly))
	fmt.Fprintf(w, "AWS actually billed:        %s/month\n", formatMonthlyUSD(r.TotalActualMonthly))
	fmt.Fprintf(w, "Delta:                      %s/month\n", formatDeltaUSD(r.TotalActualMonthly-r.TotalEstimateMonthly))
	fmt.Fprintln(w)

	if len(r.PerResource) > 0 {
		fmt.Fprintln(w, "Per EC2 instance:")
		rows := make([]summaryTreeRow, 0, len(r.PerResource))
		for _, n := range r.PerResource {
			rows = append(rows, summaryTreeRow{
				left:  "  " + n.Label,
				right: fmt.Sprintf("est %s → actual %s  (Δ %s)", formatMonthlyUSD(n.EstimateMonthly), formatMonthlyUSD(n.ActualMonthly), formatDeltaUSD(n.DeltaMonthly)),
			})
		}
		printSummaryRows(w, rows)
		fmt.Fprintln(w)
	}

	if len(r.Services) > 0 {
		fmt.Fprintln(w, "By service:")
		rows := make([]summaryTreeRow, 0, len(r.Services))
		for _, s := range r.Services {
			est := formatMonthlyUSD(s.EstimateMonthly)
			if !s.InIaC {
				est = "—"
			}
			rows = append(rows, summaryTreeRow{
				left:  "  " + s.Service,
				right: fmt.Sprintf("est %s → actual %s  (Δ %s)", est, formatMonthlyUSD(s.ActualMonthly), formatDeltaUSD(s.DeltaMonthly)),
			})
		}
		printSummaryRows(w, rows)
		fmt.Fprintln(w)
	}

	if len(r.BilledNotInIaC) > 0 {
		fmt.Fprintln(w, "Billed, but not in your IaC:")
		for _, s := range r.BilledNotInIaC {
			fmt.Fprintf(w, "  %s — %s/month\n", s.Service, formatMonthlyUSD(s.ActualMonthly))
		}
		fmt.Fprintln(w)
	}

	renderDrift(w, r)

	if r.TagKey != "" {
		fmt.Fprintf(w, "By cost-allocation tag (%s):\n", r.TagKey)
		if len(r.ByTag) == 0 {
			for _, line := range wrapWords(fmt.Sprintf("Cost Explorer returned nothing grouped by %q — activate it as a cost-allocation tag in the AWS billing console (it can take ~24h to backfill).", r.TagKey), maxTreeLineWidth) {
				fmt.Fprintln(w, "  "+line)
			}
		} else {
			rows := make([]summaryTreeRow, 0, len(r.ByTag))
			for _, tg := range r.ByTag {
				label := tg.Value
				if label == "" {
					label = "(untagged)"
				}
				est := formatMonthlyUSD(tg.EstimateMonthly)
				if !tg.InIaC {
					est = "—"
				}
				rows = append(rows, summaryTreeRow{
					left:  "  " + label,
					right: fmt.Sprintf("est %s → actual %s  (Δ %s)", est, formatMonthlyUSD(tg.ActualMonthly), formatDeltaUSD(tg.DeltaMonthly)),
				})
			}
			printSummaryRows(w, rows)
		}
		fmt.Fprintln(w)
	}

	return true
}

// renderDrift prints the "Drift breakdown" block: the headline delta
// decomposed into the services and resources that produce it, biggest first,
// each service line labelled by the estimate/actual relationship.
func renderDrift(w io.Writer, r reconcile.ReconcileResult) {
	d := r.Drift
	if d == nil || (len(d.ByService) == 0 && len(d.TopResources) == 0) {
		return
	}

	fmt.Fprintln(w, "Drift breakdown — where the delta comes from:")
	line := fmt.Sprintf("  Total drift: %s/month", formatDeltaUSD(d.TotalDriftMonthly))
	if r.TotalEstimateMonthly > 0 && d.Direction != "on_track" {
		side := "above"
		if d.TotalDriftMonthly < 0 {
			side = "below"
		}
		line += fmt.Sprintf("  (actual is %.0f%% %s the estimate)", math.Abs(d.DriftPctOfEstimate), side)
	}
	fmt.Fprintln(w, line)
	fmt.Fprintln(w)

	if len(d.ByService) > 0 {
		fmt.Fprintln(w, "  Largest contributors:")
		rows := make([]summaryTreeRow, 0, len(d.ByService))
		for _, s := range d.ByService {
			est := formatMonthlyUSD(s.EstimateMonthly)
			if !s.InIaC {
				est = "—"
			}
			rows = append(rows, summaryTreeRow{
				left: "    " + s.Service,
				right: fmt.Sprintf("est %s → actual %s  (Δ %s)  %s",
					est, formatMonthlyUSD(s.ActualMonthly), formatDeltaUSD(s.DeltaMonthly), s.Class),
			})
		}
		printSummaryRows(w, rows)
		if d.OnTrackCount > 0 {
			fmt.Fprintf(w, "    %s within ±%.0f%% (net %s)\n",
				pluralServices(d.OnTrackCount), reconcile.DriftMinPct*100, formatDeltaUSD(d.OnTrackNetMonthly))
		}
		fmt.Fprintln(w)
	}

	if len(d.TopResources) > 0 {
		fmt.Fprintln(w, "  Top resources by drift:")
		rows := make([]summaryTreeRow, 0, len(d.TopResources))
		for _, n := range d.TopResources {
			label := n.Label
			if n.ResourceID != "" && n.ResourceID != n.Label {
				label += " / " + n.ResourceID
			}
			rows = append(rows, summaryTreeRow{
				left: "    " + label,
				right: fmt.Sprintf("est %s → actual %s  (Δ %s)",
					formatMonthlyUSD(n.EstimateMonthly), formatMonthlyUSD(n.ActualMonthly), formatDeltaUSD(n.DeltaMonthly)),
			})
		}
		printSummaryRows(w, rows)
		fmt.Fprintln(w)
	}

	for _, ln := range wrapWords("unmodeled-service = real charges your IaC doesn't describe (data transfer, DNS, metrics). under-estimate = usage dimensions list price doesn't cover. over-estimate = usually Savings Plans / RIs / credits, or a resource not running full-time.", maxTreeLineWidth) {
		fmt.Fprintln(w, ln)
	}
	fmt.Fprintln(w)
}

func pluralServices(n int) string {
	if n == 1 {
		return "1 more service"
	}
	return fmt.Sprintf("%d more services", n)
}

// reconcileJSON is the --export json shape when --reconcile is on.
type reconcileJSON struct {
	WindowDays             int                `json:"window_days"`
	WindowStart            string             `json:"window_start"`
	WindowEnd              string             `json:"window_end"`
	FromCache              bool               `json:"from_cache"`
	ResourceLevelAvailable bool               `json:"resource_level_available"`
	ResourceLevelSkipped   bool               `json:"resource_level_skipped,omitempty"`
	IaCEstimateMonthlyUSD  float64            `json:"iac_estimate_monthly_usd"`
	ActualMonthlyUSD       float64            `json:"actual_monthly_usd"`
	DeltaMonthlyUSD        float64            `json:"delta_monthly_usd"`
	PerResource            []reconNodeJSON    `json:"per_resource,omitempty"`
	ByService              []reconServiceJSON `json:"by_service,omitempty"`
	BilledNotInIaC         []reconServiceJSON `json:"billed_not_in_iac,omitempty"`
	TagKey                 string             `json:"tag_key,omitempty"`
	ByTag                  []reconTagJSON     `json:"by_tag,omitempty"`
	Drift                  *driftJSON         `json:"drift,omitempty"`
}

type reconNodeJSON struct {
	Resource           string  `json:"resource"`
	ResourceID         string  `json:"resource_id"`
	Service            string  `json:"service,omitempty"`
	EstimateMonthlyUSD float64 `json:"estimate_monthly_usd"`
	ActualMonthlyUSD   float64 `json:"actual_monthly_usd"`
	DeltaMonthlyUSD    float64 `json:"delta_monthly_usd"`
}

type driftJSON struct {
	TotalDriftMonthlyUSD float64            `json:"total_drift_monthly_usd"`
	DriftPctOfEstimate   float64            `json:"drift_pct_of_estimate"`
	Direction            string             `json:"direction"`
	ByService            []serviceDriftJSON `json:"by_service,omitempty"`
	OnTrackServiceCount  int                `json:"on_track_service_count"`
	OnTrackNetMonthlyUSD float64            `json:"on_track_net_monthly_usd"`
	TopResources         []reconNodeJSON    `json:"top_resources,omitempty"`
}

type serviceDriftJSON struct {
	Service            string  `json:"service"`
	InIaC              bool    `json:"in_iac"`
	EstimateMonthlyUSD float64 `json:"estimate_monthly_usd"`
	ActualMonthlyUSD   float64 `json:"actual_monthly_usd"`
	DeltaMonthlyUSD    float64 `json:"delta_monthly_usd"`
	AbsDeltaMonthlyUSD float64 `json:"abs_delta_monthly_usd"`
	Class              string  `json:"class"`
	ShareOfDriftPct    float64 `json:"share_of_drift_pct,omitempty"`
}

type reconServiceJSON struct {
	Service            string  `json:"service"`
	InIaC              bool    `json:"in_iac"`
	EstimateMonthlyUSD float64 `json:"estimate_monthly_usd"`
	ActualMonthlyUSD   float64 `json:"actual_monthly_usd"`
	DeltaMonthlyUSD    float64 `json:"delta_monthly_usd"`
}

type reconTagJSON struct {
	Value              string  `json:"value"`
	InIaC              bool    `json:"in_iac"`
	EstimateMonthlyUSD float64 `json:"estimate_monthly_usd"`
	ActualMonthlyUSD   float64 `json:"actual_monthly_usd"`
	DeltaMonthlyUSD    float64 `json:"delta_monthly_usd"`
}

// buildReconcileJSON turns a ReconcileResult into its export shape, shared by
// the tree-mode and diff-mode attach helpers.
func buildReconcileJSON(r reconcile.ReconcileResult) *reconcileJSON {
	rj := &reconcileJSON{
		WindowDays:             r.Days,
		WindowStart:            r.Start,
		WindowEnd:              r.End,
		FromCache:              r.FromCache,
		ResourceLevelAvailable: r.ResourceLevelAvailable,
		ResourceLevelSkipped:   r.ResourceLevelSkipped,
		IaCEstimateMonthlyUSD:  round2(r.TotalEstimateMonthly),
		ActualMonthlyUSD:       round2(r.TotalActualMonthly),
		DeltaMonthlyUSD:        round2(r.TotalActualMonthly - r.TotalEstimateMonthly),
		TagKey:                 r.TagKey,
	}
	for _, n := range r.PerResource {
		rj.PerResource = append(rj.PerResource, reconNodeJSON{
			Resource: n.Label, ResourceID: n.ResourceID, Service: n.Service,
			EstimateMonthlyUSD: round2(n.EstimateMonthly), ActualMonthlyUSD: round2(n.ActualMonthly),
			DeltaMonthlyUSD: round2(n.DeltaMonthly),
		})
	}
	if d := r.Drift; d != nil {
		dj := &driftJSON{
			TotalDriftMonthlyUSD: round2(d.TotalDriftMonthly),
			DriftPctOfEstimate:   round1(d.DriftPctOfEstimate),
			Direction:            d.Direction,
			OnTrackServiceCount:  d.OnTrackCount,
			OnTrackNetMonthlyUSD: round2(d.OnTrackNetMonthly),
		}
		for _, s := range d.ByService {
			dj.ByService = append(dj.ByService, serviceDriftJSON{
				Service: s.Service, InIaC: s.InIaC,
				EstimateMonthlyUSD: round2(s.EstimateMonthly), ActualMonthlyUSD: round2(s.ActualMonthly),
				DeltaMonthlyUSD:    round2(s.DeltaMonthly),
				AbsDeltaMonthlyUSD: round2(math.Abs(s.DeltaMonthly)),
				Class:              s.Class,
				ShareOfDriftPct:    round1(s.ShareOfDriftPct),
			})
		}
		for _, n := range d.TopResources {
			dj.TopResources = append(dj.TopResources, reconNodeJSON{
				Resource: n.Label, ResourceID: n.ResourceID, Service: n.Service,
				EstimateMonthlyUSD: round2(n.EstimateMonthly), ActualMonthlyUSD: round2(n.ActualMonthly),
				DeltaMonthlyUSD: round2(n.DeltaMonthly),
			})
		}
		rj.Drift = dj
	}
	for _, s := range r.Services {
		rj.ByService = append(rj.ByService, reconServiceJSON{
			Service: s.Service, InIaC: s.InIaC,
			EstimateMonthlyUSD: round2(s.EstimateMonthly), ActualMonthlyUSD: round2(s.ActualMonthly),
			DeltaMonthlyUSD: round2(s.DeltaMonthly),
		})
	}
	for _, s := range r.BilledNotInIaC {
		rj.BilledNotInIaC = append(rj.BilledNotInIaC, reconServiceJSON{
			Service: s.Service, ActualMonthlyUSD: round2(s.ActualMonthly), DeltaMonthlyUSD: round2(s.DeltaMonthly),
		})
	}
	for _, tg := range r.ByTag {
		rj.ByTag = append(rj.ByTag, reconTagJSON{
			Value: tg.Value, InIaC: tg.InIaC,
			EstimateMonthlyUSD: round2(tg.EstimateMonthly), ActualMonthlyUSD: round2(tg.ActualMonthly),
			DeltaMonthlyUSD: round2(tg.DeltaMonthly),
		})
	}
	return rj
}

// WithReconciliation attaches a --reconcile result to a tree-mode or
// diff-mode export.Document's JSON payload.
func WithReconciliation(doc export.Document, r reconcile.ReconcileResult) export.Document {
	if !r.HasData {
		return doc
	}
	rj := buildReconcileJSON(r)
	switch j := doc.JSON.(type) {
	case treeJSON:
		j.Reconciliation = rj
		doc.JSON = j
	case comparisonJSON:
		j.Reconciliation = rj
		doc.JSON = j
	}
	return doc
}
