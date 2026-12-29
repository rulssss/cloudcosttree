package tree

import (
	"fmt"
	"io"
	"math"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// MeasuredDataTransferView is the priced, render-ready form of a --flow-logs
// run's measured data transfer — the dimensions no CloudWatch metric can
// isolate: cross-AZ / inter-AZ regional transfer, direct-to-internet egress
// via an Internet Gateway, and inter-region egress. The cmd layer builds it
// from usage.CrossAZReport plus the region's rate catalog; this package only
// renders it (text section + JSON), so pkg/tree needn't import the AWS SDK.
type MeasuredDataTransferView struct {
	HasData    bool
	WindowDays float64
	// DataDays is the real age of the data when it is shorter than WindowDays
	// (a Flow Log under an hour old, scaled from a one-hour floor); 0 = none.
	DataDays     float64
	FlowLogsRead []string
	// Caveats: flow logs skipped and why, a row-cap-hit floor warning,
	// dimensions left unpriced — everything the disclosure line needs.
	Caveats []string

	CrossAZ     DTBucket
	IGWEgress   DTBucket
	InterRegion DTBucket
}

// DTBucket is one measured data-transfer dimension.
type DTBucket struct {
	HasData          bool
	TotalGB          float64
	TotalMonthlyUSD  float64
	MonthlyStdDevUSD float64
	// RateNote describes how the bucket is priced (a flat per-GB rate, the
	// tiered ladder, per-destination rates).
	RateNote string
	// PerResource is the transfer attributed to a specific tree resource by
	// matching its ENI's private IP, sorted most-GB first (cross-AZ + IGW).
	PerResource []DTLine
	// ByDestination is the inter-region transfer split by destination region.
	ByDestination []DTDestLine
	// Unattributed* is transfer whose sending ENI mapped to no resource in the
	// parsed IaC — still real, still billed.
	UnattributedGB         float64
	UnattributedMonthlyUSD float64
}

// DTLine is one attributed source resource's measured transfer.
type DTLine struct {
	Label      string
	ResourceID string
	GB         float64
	MonthlyUSD float64
}

// DTDestLine is one destination region's measured inter-region egress.
type DTDestLine struct {
	Region     string
	GB         float64
	MonthlyUSD float64
}

// RenderMeasuredDataTransfer prints the "MEASURED DATA TRANSFER" section: the
// cross-AZ, direct-to-internet and inter-region transfer recovered from VPC
// Flow Logs, each broken down by source resource (or destination region),
// with an explicit "unattributed" line for the rest. Every bucket total is
// already folded into the headline monthly figure and the ±1σ range (as a
// synthetic tree node) — this section is the transparency behind those lines.
func RenderMeasuredDataTransfer(w io.Writer, v MeasuredDataTransferView) bool {
	if !v.HasData {
		return false
	}
	printSectionHeader(w, i18n.T("MEASURED DATA TRANSFER (from VPC Flow Logs)"))
	fmt.Fprintln(w, measurementWindowLine(v.WindowDays, v.DataDays))
	fmt.Fprintln(w)

	renderDTBucket(w, i18n.T("Cross-AZ / inter-AZ (regional)"), v.CrossAZ)
	renderDTBucket(w, i18n.T("Direct-to-internet via Internet Gateway"), v.IGWEgress)
	renderDTBucket(w, i18n.T("Inter-region egress"), v.InterRegion)

	grand := v.CrossAZ.TotalMonthlyUSD + v.IGWEgress.TotalMonthlyUSD + v.InterRegion.TotalMonthlyUSD
	fmt.Fprintln(w, i18n.T("Total measured data transfer: %s/month", formatMonthlyUSD(grand)))
	fmt.Fprintln(w)

	for _, c := range v.Caveats {
		for _, line := range wrapWords(i18n.Tr(c), maxTreeLineWidth) {
			fmt.Fprintln(w, line)
		}
	}
	return true
}

func renderDTBucket(w io.Writer, title string, b DTBucket) {
	if !b.HasData {
		return
	}
	fmt.Fprintf(w, "%s\n", title)
	if b.RateNote != "" {
		fmt.Fprintf(w, "  %s\n", i18n.Tr(b.RateNote))
	}
	rows := make([]summaryTreeRow, 0, len(b.PerResource)+len(b.ByDestination)+1)
	for _, l := range b.PerResource {
		rows = append(rows, summaryTreeRow{
			left:  "  " + l.Label,
			right: i18n.T("%s → %s/month", formatGB(l.GB), formatMonthlyUSD(l.MonthlyUSD)),
		})
	}
	for _, d := range b.ByDestination {
		rows = append(rows, summaryTreeRow{
			left:  "  → " + d.Region,
			right: i18n.T("%s → %s/month", formatGB(d.GB), formatMonthlyUSD(d.MonthlyUSD)),
		})
	}
	if b.UnattributedGB > 0 {
		rows = append(rows, summaryTreeRow{
			left:  "  " + i18n.T("(unattributed — sending ENI not in this IaC)"),
			right: i18n.T("%s → %s/month", formatGB(b.UnattributedGB), formatMonthlyUSD(b.UnattributedMonthlyUSD)),
		})
	}
	if len(rows) > 0 {
		printSummaryRows(w, rows)
	}
	fmt.Fprintf(w, "  %s\n\n", i18n.T("Subtotal: %s → %s/month", formatGB(b.TotalGB), formatMonthlyUSD(b.TotalMonthlyUSD)))
}

func formatGB(gb float64) string {
	if gb >= 1024 {
		return fmt.Sprintf("%.2f TB", gb/1024)
	}
	return fmt.Sprintf("%.1f GB", gb)
}

// measuredDataTransferJSON is the --export json shape when --flow-logs is on.
type measuredDataTransferJSON struct {
	WindowDays   float64       `json:"window_days"`
	DataDays     float64       `json:"data_days,omitempty"`
	FlowLogsRead []string      `json:"flow_logs_read,omitempty"`
	Caveats      []string      `json:"caveats,omitempty"`
	CrossAZ      *dtBucketJSON `json:"cross_az,omitempty"`
	IGWEgress    *dtBucketJSON `json:"igw_egress,omitempty"`
	InterRegion  *dtBucketJSON `json:"inter_region,omitempty"`
}

type dtBucketJSON struct {
	TotalGB                float64      `json:"total_gb"`
	TotalMonthlyUSD        float64      `json:"total_monthly_usd"`
	MonthlyStdDevUSD       float64      `json:"monthly_stddev_usd,omitempty"`
	PerResource            []dtNodeJSON `json:"per_resource,omitempty"`
	ByDestination          []dtDestJSON `json:"by_destination,omitempty"`
	UnattributedGB         float64      `json:"unattributed_gb,omitempty"`
	UnattributedMonthlyUSD float64      `json:"unattributed_monthly_usd,omitempty"`
}

type dtNodeJSON struct {
	Resource   string  `json:"resource"`
	ResourceID string  `json:"resource_id,omitempty"`
	GB         float64 `json:"gb"`
	MonthlyUSD float64 `json:"monthly_usd"`
}

type dtDestJSON struct {
	Region     string  `json:"region"`
	GB         float64 `json:"gb"`
	MonthlyUSD float64 `json:"monthly_usd"`
}

func buildDTBucketJSON(b DTBucket) *dtBucketJSON {
	if !b.HasData {
		return nil
	}
	j := &dtBucketJSON{
		TotalGB:                round2(b.TotalGB),
		TotalMonthlyUSD:        round2(b.TotalMonthlyUSD),
		MonthlyStdDevUSD:       round2(b.MonthlyStdDevUSD),
		UnattributedGB:         round2(b.UnattributedGB),
		UnattributedMonthlyUSD: round2(b.UnattributedMonthlyUSD),
	}
	for _, l := range b.PerResource {
		j.PerResource = append(j.PerResource, dtNodeJSON{
			Resource: l.Label, ResourceID: l.ResourceID,
			GB: round2(l.GB), MonthlyUSD: round2(l.MonthlyUSD),
		})
	}
	for _, d := range b.ByDestination {
		j.ByDestination = append(j.ByDestination, dtDestJSON{
			Region: d.Region, GB: round2(d.GB), MonthlyUSD: round2(d.MonthlyUSD),
		})
	}
	return j
}

// WithMeasuredDataTransfer attaches a --flow-logs result to a tree-mode
// export.Document's JSON payload.
func WithMeasuredDataTransfer(doc export.Document, v MeasuredDataTransferView) export.Document {
	if !v.HasData {
		return doc
	}
	mj := &measuredDataTransferJSON{
		WindowDays:   v.WindowDays,
		DataDays:     v.DataDays,
		FlowLogsRead: v.FlowLogsRead,
		Caveats:      v.Caveats,
		CrossAZ:      buildDTBucketJSON(v.CrossAZ),
		IGWEgress:    buildDTBucketJSON(v.IGWEgress),
		InterRegion:  buildDTBucketJSON(v.InterRegion),
	}
	if j, ok := doc.JSON.(treeJSON); ok {
		j.MeasuredDataTransfer = mj
		doc.JSON = j
	}
	return doc
}

// measurementWindowLine says how much real traffic the monthly figures were
// scaled from. The normal case is the full 14-day window; a Flow Log enabled
// more recently only covers the time since then, and a short window makes the
// monthly run-rate an early estimate, which the report says plainly. A Flow
// Log under an hour old (dataDays > 0) is scaled from a one-hour floor, so the
// line states the real minutes of data and that the figures are understated.
func measurementWindowLine(windowDays, dataDays float64) string {
	switch {
	case dataDays > 0:
		mins := int(math.Round(dataDays * 24 * 60))
		return i18n.T("Window: only %d minutes of data (the Flow Log was enabled %d minutes ago), scaled as if it were 1 hour — the monthly figures below are understated until the Flow Log is at least an hour old; re-run later for a real run-rate", mins, mins)
	case windowDays >= 13.95:
		return i18n.T("Window: last %.0f days, scaled to a monthly run-rate", windowDays)
	case windowDays >= 1:
		return i18n.T("Window: %.1f days (since the Flow Log was enabled), scaled to a monthly run-rate — an early estimate until it has 14 days of data", windowDays)
	default:
		return i18n.T("Window: %.1f hours (since the Flow Log was enabled), scaled to a monthly run-rate — an early estimate until it has 14 days of data", windowDays*24)
	}
}
