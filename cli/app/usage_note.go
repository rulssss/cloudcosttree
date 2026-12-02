package app

import (
	"os"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

// usageBasedResourceTypes lists the resource types AWS bills purely by
// request/GB/event, no fixed capacity charge at all — mirroring
// cost.PriceCatalog.UsageBasedMonthly's own set. Kept as its own copy here
// rather than exporting pkg/cost's private one, since this file is a
// display-layer disclosure concern, not a pricing one.
var usageBasedResourceTypes = map[string]bool{
	"lambda_function": true, "sqs": true, "sqs_fifo": true, "sns": true, "api_gateway": true,
	"cloudfront": true, "cloudfront_distribution": true,
	"guardduty": true, "securityhub": true, "config": true,
	"cloudtrail": true, "kinesis_firehose": true,
}

// printUsageAssumptionNote prints a one-line, one-time-per-run disclosure
// to stderr when infra contains at least one usage-based resource whose
// monthly figure still rests on CloudCostTree's documented assumed volume
// (no --usage file entry, and — for every type but Lambda — no other real
// signal Terraform could have declared) — so a reader never mistakes a
// guessed number for a measured one. This is exactly the "comentarlo en
// algún lado para que sepan" ask: printed right next to the number itself,
// not just in the README. No-op when every usage-based resource in infra
// already has a real declared MonthlyUsageQuantity.
func printUsageAssumptionNote(infra model.Infrastructure) {
	if !hasUnoverriddenUsageBasedResource(infra.Resources) {
		return
	}
	printNotice(os.Stderr, "note", "this report assumes a default monthly volume (1,000,000 requests/invocations, etc.) for at least one resource AWS bills by request/GB/event (Lambda, SQS, SNS, API Gateway, CloudFront, ...), since nothing in the infrastructure file says how much traffic it'll get. Declare your own with a --usage file for a real number: cloudcosttree usage init")
}

// printSpotPriceNote fires when --with-usage priced at least one Spot-market
// resource from a live ec2:DescribeSpotPriceHistory quote (SpotHourlyRate >
// 0). That figure is a single point-in-time reading; the real Spot price
// moves continuously and per-AZ, so the disclosure sits right next to the
// number the same way printUsageAssumptionNote does for assumed volumes.
func printSpotPriceNote(infra model.Infrastructure) {
	if !hasLiveSpotPricedResource(infra.Resources) {
		return
	}
	printNotice(os.Stderr, "note", "at least one Spot-market resource is priced from a live ec2:DescribeSpotPriceHistory quote (--with-usage). Spot prices move continuously and vary by Availability Zone — treat that line as a point-in-time figure, not a stable monthly rate.")
}

func hasLiveSpotPricedResource(resources []model.Resource) bool {
	for _, r := range resources {
		if r.SpotHourlyRate > 0 {
			return true
		}
		if hasLiveSpotPricedResource(r.Children) {
			return true
		}
	}
	return false
}

func hasUnoverriddenUsageBasedResource(resources []model.Resource) bool {
	for _, r := range resources {
		if usageBasedResourceTypes[strings.ToLower(r.Type)] && r.MonthlyUsageQuantity <= 0 {
			return true
		}
		if hasUnoverriddenUsageBasedResource(r.Children) {
			return true
		}
	}
	return false
}

// usageOnlyNoFallbackResourceTypes lists resource types with NO flat/
// heuristic fallback at all — unlike usageBasedResourceTypes above, which
// all get an assumed-volume estimate regardless of real usage data, these
// show "[Not available]" entirely until --with-usage supplies a real
// number (see cost.usageOnlyNoFallbackTypes, this file's display-layer
// mirror of it, same reasoning as usageBasedResourceTypes above).
var usageOnlyNoFallbackResourceTypes = map[string]bool{
	"datasync_task":        true,
	"kinesis_video_stream": true,
	"aurora_dsql_cluster":  true,
}

// printUsageOnlyUnpricedNote prints a tier-aware, one-time-per-run
// disclosure when infra contains at least one resource of a usage-only,
// no-heuristic-fallback type with no real MonthlyUsageQuantity — these
// render as "[Not available]" in the tree (see cost.Breakdown.Unavailable)
// rather than a guessed number, and this note explains why and what to do
// about it, tailored to the caller's actual license/flag state so it
// never nags about activating something already active.
func printUsageOnlyUnpricedNote(infra model.Infrastructure, withUsage bool) {
	if !hasUnpricedUsageOnlyResource(infra.Resources) {
		return
	}
	switch {
	case !isPro():
		printNotice(os.Stderr, "note", "at least one resource in this infrastructure (e.g. AWS DataSync) is billed purely by real usage, with no assumed-volume fallback — it shows as [Not available] without CloudCostTree Roots + --with-usage. Upgrade: cloudcosttree license buy")
	case !withUsage:
		printNotice(os.Stderr, "note", "at least one resource in this infrastructure (e.g. AWS DataSync) is billed purely by real usage — pass --with-usage to see its real price instead of [Not available].")
	default:
		printNotice(os.Stderr, "note", "at least one resource in this infrastructure (e.g. AWS DataSync) is billed purely by real usage, and --with-usage found no CloudWatch data for it yet (a brand-new resource, or genuinely no activity in the lookback window) — it shows as [Not available] until there's real usage to measure.")
	}
}

// hasUnpricedUsageOnlyResource skips a datasync_task in Enhanced mode
// deliberately: Enhanced mode is unpriced unconditionally (see
// cost.HourlyRate's "datasync_task" case), not because --with-usage data
// is missing, so nudging the user to pass --with-usage for it would be
// misleading — nothing about license tier or the flag fixes it.
func hasUnpricedUsageOnlyResource(resources []model.Resource) bool {
	for _, r := range resources {
		if usageOnlyNoFallbackResourceTypes[strings.ToLower(r.Type)] && r.MonthlyUsageQuantity <= 0 {
			if strings.EqualFold(r.Type, "datasync_task") && strings.EqualFold(r.DataSyncTaskMode, "ENHANCED") {
				continue
			}
			return true
		}
		if hasUnpricedUsageOnlyResource(r.Children) {
			return true
		}
	}
	return false
}

// printUsageRangeNote prints a one-time-per-run disclosure to stderr when
// breakdown contains at least one resource with a real measured
// confidence range (cost.Breakdown.HasMonthlyRange, from
// cost.PriceCatalog.UsageBasedMonthlyRange) — the opposite problem from
// printUsageAssumptionNote/printUsageOnlyUnpricedNote above (a real
// measurement whose spread the console tree's single "$X/month" column
// doesn't show, not a guessed number), same "comentarlo en algún lado"
// disclosure precedent. No-op when nothing in breakdown has real measured
// variance (no --with-usage, or CloudWatch had too few daily datapoints
// for every usage-priced resource in this run).
func printUsageRangeNote(breakdown cost.Breakdown) {
	count := countResourcesWithMonthlyRange(breakdown.Children)
	if count == 0 {
		return
	}
	noun := "resource has"
	if count != 1 {
		noun = "resources have"
	}
	printNotice(os.Stderr, "note", "%d %s enough real, measured day-to-day usage variance (--with-usage) to carry a confidence range around its monthly figure. The headline total's combined range is shown in the Current Total block — see --export json's per-resource monthly_range_low_usd/monthly_range_high_usd fields for the individual spreads.", count, noun)
}

func countResourcesWithMonthlyRange(nodes []cost.Breakdown) int {
	count := 0
	for _, n := range nodes {
		if n.HasMonthlyRange {
			count++
		}
		count += countResourcesWithMonthlyRange(n.Children)
	}
	return count
}

// printDataTransferNote prints a one-time-per-run disclosure to stderr when
// --with-usage priced measured data transfer for at least one NAT Gateway
// or Transit Gateway in this run — so a reader knows exactly which transfer
// dimensions the number reflects (NAT/TGW data processing + NAT internet
// egress, all from real CloudWatch byte metrics) and which it deliberately
// does not (cross-AZ / inter-AZ transfer and direct-to-internet instance
// egress: no CloudWatch metric separates their billable portion from free
// same-AZ traffic, so estimating them would be a guess). No-op without
// --with-usage or when the infra has no NAT/Transit Gateway.
func printDataTransferNote(infra model.Infrastructure, withUsage, flowLogsMeasured bool) {
	if !withUsage || !hasDataTransferMeasurableResource(infra.Resources) {
		return
	}
	crossAZClause := "Cross-AZ / inter-AZ transfer and direct-to-internet instance egress are not included — no CloudWatch metric isolates their billable portion, and this tool never guesses one."
	if flowLogsMeasured {
		// --flow-logs measures these from VPC Flow Logs — see the
		// MEASURED DATA TRANSFER section and printFlowLogsNote.
		crossAZClause = "Cross-AZ / inter-AZ transfer and direct-to-internet egress from public-subnet instances are measured separately from VPC Flow Logs (--flow-logs) — see the MEASURED DATA TRANSFER section. Egress through a NAT Gateway is already counted above."
	}
	printNotice(os.Stderr, "note", "data transfer priced from measured CloudWatch bytes for this run's NAT / Transit Gateway resources (data processing + NAT internet egress, the latter against AWS's full tiered egress rate ladder). %s", crossAZClause)
}

// printFlowLogsNote discloses what a --flow-logs run actually measured (and
// couldn't): which flow logs were read, which were skipped and why, whether a
// query hit its row cap, and which dimensions stay unpriced. No-op without
// --flow-logs.
func printFlowLogsNote(flowLogs bool, v tree.MeasuredDataTransferView) {
	if !flowLogs || !isPro() {
		// Free already got the "requires Roots" upsell from the gate.
		return
	}
	if !v.HasData {
		printNotice(os.Stderr, "note", "--flow-logs: no usable VPC Flow Log (CloudWatch Logs destination, over a meaningful window) was found for this infrastructure's VPCs — or the read failed (see any warning above). Cross-AZ / inter-AZ, direct-to-internet and inter-region data transfer stay unpriced and disclosed, exactly as without the flag.")
		return
	}
	printNotice(os.Stderr, "note", "--flow-logs: cross-AZ / inter-AZ regional transfer, direct-to-internet egress (public-subnet instances, tiered rate) and inter-region egress (per destination-region rate) measured from %d VPC Flow Log(s) via CloudWatch Logs Insights and folded into the headline total (the \"cross_az_data_transfer\" / \"igw_internet_egress\" / \"inter_region_egress\" lines) and its ±1σ range. Same-AZ transfer is free and not counted; egress via NAT is already counted from CloudWatch; inter-region over peering / Transit Gateway / PrivateLink isn't visible to Flow Logs. See the MEASURED DATA TRANSFER section.", len(v.FlowLogsRead))
}

func hasDataTransferMeasurableResource(resources []model.Resource) bool {
	for _, r := range resources {
		switch strings.ToLower(r.Type) {
		case "nat_gateway", "transit_gateway":
			return true
		}
		if hasDataTransferMeasurableResource(r.Children) {
			return true
		}
	}
	return false
}
