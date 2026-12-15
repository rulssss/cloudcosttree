package tree

import (
	"strconv"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestAggregateMonthlyHourlyWeekly(t *testing.T) {
	node := cost.Breakdown{
		Monthly: 10, Hourly: 1, Weekly: 2,
		Children: []cost.Breakdown{
			{Monthly: 20, Hourly: 2, Weekly: 4},
			{Monthly: 5, Hourly: 0.5, Weekly: 1, Children: []cost.Breakdown{
				{Monthly: 5, Hourly: 0.5, Weekly: 1},
			}},
		},
	}

	if got := aggregateMonthly(node); got != 40 {
		t.Errorf("aggregateMonthly = %v, want 40 (10+20+5+5)", got)
	}
	if got := aggregateHourly(node); got != 4 {
		t.Errorf("aggregateHourly = %v, want 4", got)
	}
	if got := aggregateWeekly(node); got != 8 {
		t.Errorf("aggregateWeekly = %v, want 8", got)
	}
}

func TestCollapseBreakdownsMergesSameLabelSiblings(t *testing.T) {
	nodes := []cost.Breakdown{
		{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.medium"}, Monthly: 30, Merged: 1},
		{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.medium"}, Monthly: 30, Merged: 1},
	}
	collapsed, _ := collapseBreakdowns(nodes, "")
	if len(collapsed) != 1 {
		t.Fatalf("len(collapsed) = %d, want 1 (two identical-label siblings merged)", len(collapsed))
	}
	if collapsed[0].Monthly != 60 || collapsed[0].Merged != 2 {
		t.Errorf("collapsed[0] = %+v, want Monthly=60 Merged=2", collapsed[0])
	}
}

func TestCollapseBreakdownsScopesByModuleAndStack(t *testing.T) {
	// Same label ("bucket") but different modules — must NOT merge,
	// mirroring comparisonName's identical module/stack scoping fix.
	nodes := []cost.Breakdown{
		{Resource: model.Resource{Name: "bucket", Type: "s3_bucket", ModulePath: "module.a"}, Monthly: 10},
		{Resource: model.Resource{Name: "bucket", Type: "s3_bucket", ModulePath: "module.b"}, Monthly: 10},
	}
	collapsed, _ := collapseBreakdowns(nodes, "")
	if len(collapsed) != 2 {
		t.Errorf("len(collapsed) = %d, want 2 (different modules must not merge)", len(collapsed))
	}
}

func TestCollapseBreakdownsDoesNotMergeDifferentLabels(t *testing.T) {
	nodes := []cost.Breakdown{
		{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 30},
		{Resource: model.Resource{Name: "db", Type: "rds"}, Monthly: 100},
	}
	collapsed, _ := collapseBreakdowns(nodes, "")
	if len(collapsed) != 2 {
		t.Errorf("len(collapsed) = %d, want 2 (distinct labels)", len(collapsed))
	}
}

func TestResourceOrderKeyOrdersByCategory(t *testing.T) {
	if resourceOrderKey("vpc") >= resourceOrderKey("ec2") {
		t.Error("vpc should sort before ec2")
	}
	if resourceOrderKey("ec2") >= resourceOrderKey("rds") {
		t.Error("ec2 should sort before rds")
	}
	if resourceOrderKey("totally-unknown") != 9 {
		t.Errorf("resourceOrderKey(unknown) = %d, want 9 (sorts last)", resourceOrderKey("totally-unknown"))
	}
}

func TestComputeTopCostDriversZeroTotalReturnsNil(t *testing.T) {
	if got := computeTopCostDrivers(cost.Breakdown{Monthly: 0}, false); got != nil {
		t.Errorf("expected nil for a zero-total breakdown, got %v", got)
	}
}

func TestComputeTopCostDriversFiltersOutNonPositiveDrivers(t *testing.T) {
	breakdown := cost.Breakdown{
		Monthly: 30,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 30},
			{Resource: model.Resource{Name: "free-thing", Type: "vpc"}, Monthly: 0},
		},
	}
	rows := computeTopCostDrivers(breakdown, false)
	if len(rows) != 1 {
		t.Fatalf("len(rows) = %d, want 1 (the $0 resource must be filtered out)", len(rows))
	}
}

func TestComputeTopCostDriversPercentagesSumTo100(t *testing.T) {
	// Percentages that individually round down (33%, 33%, 33%) must still
	// sum to 100 (largest-remainder rounding hands out the leftover points).
	breakdown := cost.Breakdown{
		Monthly: 90,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "a", Type: "ec2"}, Monthly: 30},
			{Resource: model.Resource{Name: "b", Type: "ec2"}, Monthly: 30},
			{Resource: model.Resource{Name: "c", Type: "ec2"}, Monthly: 30},
		},
	}
	rows := computeTopCostDrivers(breakdown, false)
	if len(rows) != 3 {
		t.Fatalf("len(rows) = %d, want 3", len(rows))
	}
	total := 0
	for _, r := range rows {
		pct, err := strconv.Atoi(strings.TrimSuffix(r.pct, "%"))
		if err != nil {
			t.Fatalf("could not parse percent %q: %v", r.pct, err)
		}
		total += pct
	}
	if total != 100 {
		t.Errorf("percentages summed to %d, want 100 (remainder-distributed rounding)", total)
	}
}

// The amplify-waf example: $176.12 / $9.00 / $7.52 of $192.64 are 91.4%,
// 4.7% and 3.9%. Truncating every share and handing the leftover to the
// last row printed 91% / 4% / 5%: a cheaper resource with a bigger share.
// Largest-remainder rounding gives 91% / 5% / 4% and still sums to 100.
func TestComputeTopCostDriversRoundsToNearestNotLastRow(t *testing.T) {
	breakdown := cost.Breakdown{
		Monthly: 192.64,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "storefront", Type: "amplify_app"}, Monthly: 176.12},
			{Resource: model.Resource{Name: "acl", Type: "waf_web_acl"}, Monthly: 9.00},
			{Resource: model.Resource{Name: "docs", Type: "amplify_app"}, Monthly: 7.52},
		},
	}
	rows := computeTopCostDrivers(breakdown, false)
	var got []string
	for _, r := range rows {
		got = append(got, r.pct)
	}
	if strings.Join(got, " ") != "91% 5% 4%" {
		t.Errorf("percentages = %v, want [91%% 5%% 4%%]", got)
	}
}

// Shares are never printed out of order: a row never shows a bigger
// percentage than a costlier row above it, and the rollup still sums to 100.
func TestComputeTopCostDriversPercentagesNeverInverted(t *testing.T) {
	costs := []float64{50.4, 20.6, 10.5, 9.7, 4.4, 2.2, 1.1, 0.6, 0.5}
	total := 0.0
	var children []cost.Breakdown
	for i, c := range costs {
		total += c
		children = append(children, cost.Breakdown{Resource: model.Resource{Name: string(rune('a' + i)), Type: "ec2"}, Monthly: c})
	}
	rows := computeTopCostDrivers(cost.Breakdown{Monthly: total, Children: children}, false)
	sum, prev := 0, 101
	for i, r := range rows {
		pct, err := strconv.Atoi(strings.TrimSuffix(r.pct, "%"))
		if err != nil {
			t.Fatal(err)
		}
		sum += pct
		if r.label != "others" && pct > prev {
			t.Errorf("row %d (%s) = %d%%, above the costlier row before it (%d%%)", i, r.label, pct, prev)
		}
		prev = pct
	}
	if sum != 100 {
		t.Errorf("percentages summed to %d, want 100", sum)
	}
}

func TestComputeTopCostDriversTop3PlusOthersRollup(t *testing.T) {
	breakdown := cost.Breakdown{
		Monthly: 500,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "a", Type: "ec2"}, Monthly: 200},
			{Resource: model.Resource{Name: "b", Type: "ec2"}, Monthly: 150},
			{Resource: model.Resource{Name: "c", Type: "ec2"}, Monthly: 100},
			{Resource: model.Resource{Name: "d", Type: "ec2"}, Monthly: 30},
			{Resource: model.Resource{Name: "e", Type: "ec2"}, Monthly: 20},
		},
	}
	rows := computeTopCostDrivers(breakdown, false)
	if len(rows) != 4 {
		t.Fatalf("len(rows) = %d, want 4 (top 3 + 1 \"others\" row)", len(rows))
	}
	last := rows[3]
	if last.label != "others" {
		t.Errorf("rows[3].label = %q, want %q", last.label, "others")
	}
	if last.cost != formatMonthlyUSD(50) { // d(30) + e(20)
		t.Errorf("others cost = %q, want %q", last.cost, formatMonthlyUSD(50))
	}
}

func TestComputeTopCostDriversDetailedShowsEveryDriverNoRollup(t *testing.T) {
	breakdown := cost.Breakdown{
		Monthly: 500,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "a", Type: "ec2"}, Monthly: 200},
			{Resource: model.Resource{Name: "b", Type: "ec2"}, Monthly: 150},
			{Resource: model.Resource{Name: "c", Type: "ec2"}, Monthly: 100},
			{Resource: model.Resource{Name: "d", Type: "ec2"}, Monthly: 30},
			{Resource: model.Resource{Name: "e", Type: "ec2"}, Monthly: 20},
		},
	}
	rows := computeTopCostDrivers(breakdown, true)
	if len(rows) != 5 {
		t.Errorf("len(rows) = %d, want 5 (detailed mode shows every driver, no \"others\" rollup)", len(rows))
	}
}

func TestComputeTopCostDriversSortsDescending(t *testing.T) {
	breakdown := cost.Breakdown{
		Monthly: 100,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "small", Type: "ec2"}, Monthly: 10},
			{Resource: model.Resource{Name: "big", Type: "ec2"}, Monthly: 90},
		},
	}
	rows := computeTopCostDrivers(breakdown, false)
	if rows[0].cost != formatMonthlyUSD(90) {
		t.Errorf("rows[0] should be the larger driver, got %+v", rows[0])
	}
}

func TestFlattenBreakdownsIncludesAllDescendants(t *testing.T) {
	nodes := []cost.Breakdown{
		{Resource: model.Resource{Name: "parent"}, Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "child"}},
		}},
	}
	flat := flattenBreakdowns(nodes)
	if len(flat) != 2 {
		t.Errorf("len(flat) = %d, want 2 (parent + child)", len(flat))
	}
}

func TestCountBillableResourcesOnlyCountsPositiveMonthly(t *testing.T) {
	nodes := []cost.Breakdown{
		{Monthly: 10},
		{Monthly: 0},
		{Monthly: 5, Children: []cost.Breakdown{{Monthly: 20}, {Monthly: 0}}},
	}
	if got := countBillableResources(nodes); got != 3 {
		t.Errorf("countBillableResources = %d, want 3", got)
	}
}

func TestFormatMonthlyUSD(t *testing.T) {
	if got := formatMonthlyUSD(12.5); got != "$12.50" {
		t.Errorf("formatMonthlyUSD(12.5) = %q, want %q", got, "$12.50")
	}
}

func TestFormatCompactUSDUsesMorePrecisionUnderADollar(t *testing.T) {
	if got := formatCompactUSD(0.5); got != "$0.500" {
		t.Errorf("formatCompactUSD(0.5) = %q, want %q", got, "$0.500")
	}
	if got := formatCompactUSD(5); got != "$5.00" {
		t.Errorf("formatCompactUSD(5) = %q, want %q", got, "$5.00")
	}
}

func TestDisplayWidthCountsRunesNotBytes(t *testing.T) {
	if got := displayWidth("café"); got != 4 {
		t.Errorf("displayWidth(%q) = %d, want 4 (rune count, not byte count)", "café", got)
	}
}

func TestPadRightDisplay(t *testing.T) {
	if got := padRightDisplay("ab", 5); got != "ab   " {
		t.Errorf("padRightDisplay = %q, want %q", got, "ab   ")
	}
	if got := padRightDisplay("abcdef", 3); got != "abcdef" {
		t.Errorf("padRightDisplay should not truncate when value exceeds width, got %q", got)
	}
}

func TestPadLeftDisplay(t *testing.T) {
	if got := padLeftDisplay("ab", 5); got != "   ab" {
		t.Errorf("padLeftDisplay = %q, want %q", got, "   ab")
	}
}

func TestTruncateDisplay(t *testing.T) {
	if got := truncateDisplay("short", 10); got != "short" {
		t.Errorf("truncateDisplay should not touch a value already within maxWidth, got %q", got)
	}
	if got := truncateDisplay("a-very-long-value", 10); displayWidth(got) != 10 {
		t.Errorf("truncateDisplay(...) width = %d, want 10", displayWidth(got))
	}
	if got := truncateDisplay("abc", 2); got != ".." {
		t.Errorf("truncateDisplay with maxWidth<=3 = %q, want dots only", got)
	}
}

func TestResourceLabelUsesShortFormForGenericNames(t *testing.T) {
	// isGenericResourceName only fires when Name explicitly equals Type
	// (or the Terraform "this[...]" placeholder) — an empty Name derives
	// "nat gateway" (space, not underscore), which doesn't case-fold-equal
	// "nat_gateway", so it does NOT count as generic on its own.
	if got := resourceLabel(model.Resource{Name: "nat_gateway", Type: "nat_gateway"}); got != "NAT Gateway" {
		t.Errorf("resourceLabel(Name==Type) = %q, want the short form %q", got, "NAT Gateway")
	}
	if got := resourceLabel(model.Resource{Name: "this[0]", Type: "alb"}); got != "ALB" {
		t.Errorf("resourceLabel(this[N] placeholder name) = %q, want the short form %q", got, "ALB")
	}
}

func TestResourceLabelIncludesTypeDetailForANamedResource(t *testing.T) {
	got := resourceLabel(model.Resource{Name: "my-custom-name", Type: "ec2", InstanceType: "t3.medium"})
	want := "my-custom-name [EC2 t3.medium]"
	if got != want {
		t.Errorf("resourceLabel = %q, want %q", got, want)
	}
}

func TestResourceLabelDerivesNameFromTypeWhenEmpty(t *testing.T) {
	got := resourceLabel(model.Resource{Type: "nat_gateway"})
	want := "nat gateway [NAT Gateway]"
	if got != want {
		t.Errorf("resourceLabel(no name) = %q, want %q (type-derived name, still gets the bracket suffix)", got, want)
	}
}
