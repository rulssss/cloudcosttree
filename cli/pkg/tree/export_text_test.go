package tree

import (
	"bytes"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func renderText(t *testing.T, j any) string {
	t.Helper()
	var buf bytes.Buffer
	if err := RenderCIText(export.Document{JSON: j}, &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestRenderCITextComparison(t *testing.T) {
	got := renderText(t, comparisonJSON{
		BaselineMonthlyUSD: 128.39,
		CurrentMonthlyUSD:  371.48,
		DeltaMonthlyUSD:    243.09,
		DeltaPct:           189.33,
		Added:              []comparisonChangeJSON{{Resource: "nat [NAT Gateway]", DeltaMonthlyUSD: 32.85}},
		Modified:           []comparisonChangeJSON{{Resource: "web [EC2 m5.large → m5.2xlarge]", DeltaMonthlyUSD: 210.24}},
		Removed:            []comparisonChangeJSON{{Resource: "old [EIP]", DeltaMonthlyUSD: -3.65}},
		CurrentTree: []resourceDiffNode{
			{Resource: model.Resource{Name: "web"}},
			{Resource: model.Resource{Name: "odd"}, NotAvailable: true, Children: []resourceDiffNode{
				{Resource: model.Resource{Name: "odd-child"}, NotAvailable: true},
			}},
		},
		PolicyViolations: []policyViolationJSON{
			{Policy: "max-monthly-cost", Action: "error", Detail: "Total monthly cost $371.48/month is over the $200.00/month limit (--max-monthly-cost)."},
			{Policy: "tags", Action: "warn", Detail: "missing tag owner"},
		},
	})
	want := `CloudCostTree: $128.39/month -> $371.48/month (+$243.09/month, +189.3%)
+ nat [NAT Gateway]                +$32.85/month
! web [EC2 m5.large → m5.2xlarge]  +$210.24/month
- old [EIP]                        -$3.65/month
Not priced (no rate in the catalog, counted as $0): 2 resources: odd, odd-child
BLOCKED (max-monthly-cost): Total monthly cost $371.48/month is over the $200.00/month limit (--max-monthly-cost).
WARNING (tags): missing tag owner
Prices: AWS on-demand list price, before discounts, credits and tax.
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderCITextComparisonNoChangesAndFromZero(t *testing.T) {
	got := renderText(t, comparisonJSON{BaselineMonthlyUSD: 10, CurrentMonthlyUSD: 10})
	want := `CloudCostTree: $10.00/month -> $10.00/month ($0.00/month, +0.0%)
  No resource changes the cost.
Prices: AWS on-demand list price, before discounts, credits and tax.
`
	if got != want {
		t.Fatalf("no changes, got:\n%s\nwant:\n%s", got, want)
	}

	got = renderText(t, comparisonJSON{CurrentMonthlyUSD: 70.08, DeltaMonthlyUSD: 70.08, DeltaPct: 100,
		Added: []comparisonChangeJSON{{Resource: "web [EC2 m5.large]", DeltaMonthlyUSD: 70.08}}})
	want = `CloudCostTree: $0.00/month -> $70.08/month (+$70.08/month)
+ web [EC2 m5.large]  +$70.08/month
Prices: AWS on-demand list price, before discounts, credits and tax.
`
	if got != want {
		t.Fatalf("from $0, got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderCITextTree(t *testing.T) {
	dist := []costDistributionEntry{
		{Resource: "web", PctOfTotal: 60, MonthlyUSD: 60},
		{Resource: "db", PctOfTotal: 20, MonthlyUSD: 20},
		{Resource: "a", PctOfTotal: 8, MonthlyUSD: 8},
		{Resource: "b", PctOfTotal: 6, MonthlyUSD: 6},
		{Resource: "c", PctOfTotal: 4, MonthlyUSD: 4},
		{Resource: "d", PctOfTotal: 2, MonthlyUSD: 2},
	}
	got := renderText(t, treeJSON{MonthlyUSD: 100, TotalResources: 7, BillableResources: 6, CostDistribution: dist,
		Resources: []resourceCostNode{{Resource: model.Resource{Name: "x"}, NotAvailable: true}}})
	want := `CloudCostTree: $100.00/month (7 resources, 6 billable)
  web  $60.00/month (60%)
  db   $20.00/month (20%)
  a    $8.00/month (8%)
  b    $6.00/month (6%)
  c    $4.00/month (4%)
  … and 1 more
Not priced (no rate in the catalog, counted as $0): 1 resource: x
Prices: AWS on-demand list price, before discounts, credits and tax.
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderCITextRejectsOtherReports(t *testing.T) {
	if err := RenderCIText(export.Document{JSON: whatIfJSON{}}, &bytes.Buffer{}); err == nil {
		t.Fatal("a what-if report was rendered as ci text")
	}
}
