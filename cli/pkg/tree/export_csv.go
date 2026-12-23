package tree

import "strconv"

// This file flattens the same typed resource trees built for FormatJSON
// (resourceCostNode/resourceDiffNode/resourceWhatIfNode, see export_json.go)
// into CSVTable rows: plain numeric text ("109.50", never "$109.50" or
// "(free)"), the resource's own lowercase type, and hierarchy as a leading
// "depth" column instead of "  - "-indentation baked into the label.

// csvFloat formats a USD amount as plain decimal text, so a spreadsheet or
// pandas.read_csv sees a number it can sum/average, not currency text it
// first has to strip a "$" from.
func csvFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}

// csvInt renders 0 as "" (most rows don't have a size/merged-count at all,
// and an empty cell reads cleaner in a spreadsheet than a meaningless "0").
func csvInt(v int) string {
	if v == 0 {
		return ""
	}
	return strconv.Itoa(v)
}

func csvBool(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// stack_path/module_path are included on every resource row (not just as
// heading rows, unlike the console/Markdown/HTML tree) since a flat CSV has
// no nesting to hang a "stack: live/prod/mysql" heading row on — a
// spreadsheet consumer needs each row to carry its own stack/module context
// directly to be able to group or filter by it. Both are "" for input with
// no Terragrunt stack / Terraform module at all, matching every other
// unaffected column's existing behavior for non-modular input.
var resourceCostCSVHeaders = []string{
	"depth", "name", "type", "stack_path", "module_path", "instance_type", "volume_type", "size_gb", "region",
	"hourly_usd", "weekly_usd", "monthly_usd", "merged_count", "not_available", "assumed_volume", "assumed_volume_reason",
}

func flattenResourceCostNodesCSV(nodes []resourceCostNode, depth int) [][]string {
	rows := make([][]string, 0, len(nodes))
	for _, n := range nodes {
		rows = append(rows, []string{
			strconv.Itoa(depth),
			n.Name,
			n.Type,
			n.StackPath,
			n.ModulePath,
			n.InstanceType,
			n.VolumeType,
			csvInt(n.SizeGB),
			n.Region,
			csvFloat(n.HourlyUSD),
			csvFloat(n.WeeklyUSD),
			csvFloat(n.MonthlyUSD),
			csvInt(n.Merged),
			csvBool(n.NotAvailable),
			csvBool(n.AssumedVolume),
			n.AssumedVolumeReason,
		})
		rows = append(rows, flattenResourceCostNodesCSV(n.Children, depth+1)...)
	}
	return rows
}

var resourceDiffCSVHeaders = []string{
	"depth", "name", "type", "stack_path", "module_path", "instance_type", "volume_type", "size_gb", "region",
	"monthly_usd", "changed", "delta_monthly_usd", "assumed_volume", "assumed_volume_reason",
}

func flattenResourceDiffNodesCSV(nodes []resourceDiffNode, depth int) [][]string {
	rows := make([][]string, 0, len(nodes))
	for _, n := range nodes {
		rows = append(rows, []string{
			strconv.Itoa(depth),
			n.Name,
			n.Type,
			n.StackPath,
			n.ModulePath,
			n.InstanceType,
			n.VolumeType,
			csvInt(n.SizeGB),
			n.Region,
			csvFloat(n.MonthlyUSD),
			csvBool(n.Changed),
			csvFloat(n.DeltaMonthlyUSD),
			csvBool(n.AssumedVolume),
			n.AssumedVolumeReason,
		})
		rows = append(rows, flattenResourceDiffNodesCSV(n.Children, depth+1)...)
	}
	return rows
}

var resourceWhatIfCSVHeaders = []string{
	"depth", "name", "type", "stack_path", "module_path", "instance_type", "volume_type", "size_gb", "region",
	"monthly_usd", "delta_monthly_usd", "not_available", "merged_count", "assumed_volume", "assumed_volume_reason",
}

func flattenResourceWhatIfNodesCSV(nodes []resourceWhatIfNode, depth int) [][]string {
	rows := make([][]string, 0, len(nodes))
	for _, n := range nodes {
		rows = append(rows, []string{
			strconv.Itoa(depth),
			n.Name,
			n.Type,
			n.StackPath,
			n.ModulePath,
			n.InstanceType,
			n.VolumeType,
			csvInt(n.SizeGB),
			n.Region,
			csvFloat(n.MonthlyUSD),
			csvFloat(n.DeltaMonthlyUSD),
			csvBool(n.NotAvailable),
			csvInt(n.Merged),
			csvBool(n.AssumedVolume),
			n.AssumedVolumeReason,
		})
		rows = append(rows, flattenResourceWhatIfNodesCSV(n.Children, depth+1)...)
	}
	return rows
}

var costDistributionCSVHeaders = []string{"rank", "resource", "pct_of_total", "monthly_usd"}

func costDistributionCSVRows(entries []costDistributionEntry) [][]string {
	rows := make([][]string, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, []string{
			strconv.Itoa(e.Rank),
			e.Resource,
			csvFloat(e.PctOfTotal),
			csvFloat(e.MonthlyUSD),
		})
	}
	return rows
}
