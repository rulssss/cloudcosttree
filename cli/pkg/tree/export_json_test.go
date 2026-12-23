package tree

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// These tests decode Build*Document's JSON export back into the concrete
// typed structs export_json.go already defines (treeJSON/comparisonJSON/
// whatIfJSON have real `json:"..."` tags, not a loose map) and assert on
// fields directly — export.Document.JSON is `any` but always holds one of
// these three value types (see the JSON: treeJSON{...}/... literals in
// export.go), so a type assertion here is exact, not a guess.

func TestBuildTreeDocumentJSON(t *testing.T) {
	breakdown := cost.Breakdown{
		Monthly: 130,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.medium"}, Monthly: 30},
			{Resource: model.Resource{Name: "db", Type: "rds", InstanceType: "db.t3.medium"}, Monthly: 100},
			{Resource: model.Resource{Name: "vpc", Type: "vpc"}, Monthly: 0},
		},
	}
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}

	doc := BuildTreeDocument(infra, breakdown, false, "main.tf", finops.Selection{}, nil, nil, false, false)

	got, ok := doc.JSON.(treeJSON)
	if !ok {
		t.Fatalf("doc.JSON is %T, want treeJSON", doc.JSON)
	}

	if got.Environment != "prod" || got.Provider != "aws" {
		t.Errorf("Environment/Provider = %q/%q, want prod/aws (JSON export lowercases the provider, unlike Markdown/CSV)", got.Environment, got.Provider)
	}
	if got.MonthlyUSD != 130 {
		t.Errorf("MonthlyUSD = %v, want 130", got.MonthlyUSD)
	}
	if got.TotalResources != 3 {
		t.Errorf("TotalResources = %d, want 3", got.TotalResources)
	}
	if got.BillableResources != 2 {
		t.Errorf("BillableResources = %d, want 2 (vpc has $0 monthly)", got.BillableResources)
	}
	if len(got.Resources) != 3 {
		t.Fatalf("len(Resources) = %d, want 3", len(got.Resources))
	}
	if len(got.CostDistribution) != 2 {
		t.Errorf("len(CostDistribution) = %d, want 2 (zero-cost vpc excluded, unlike Resources)", len(got.CostDistribution))
	}
	// Cost distribution must be ranked by monthly cost descending.
	if got.CostDistribution[0].MonthlyUSD < got.CostDistribution[1].MonthlyUSD {
		t.Errorf("CostDistribution not sorted descending: %+v", got.CostDistribution)
	}
	// Each entry carries its resource type, so a consumer can tell apart
	// two resources sharing one label (the VS Code legend does).
	if got.CostDistribution[0].Type != "rds" || got.CostDistribution[1].Type != "ec2" {
		t.Errorf("CostDistribution types = %q/%q, want rds/ec2", got.CostDistribution[0].Type, got.CostDistribution[1].Type)
	}
}

func TestBuildTreeDocumentJSONIncludesMonthlyRangeOnlyWithRealVariance(t *testing.T) {
	breakdown := cost.Breakdown{
		Monthly: 130,
		Children: []cost.Breakdown{
			// A --usage-file-style resource (no HasMonthlyRange) — must
			// omit the range fields entirely, not emit 0/0.
			{Resource: model.Resource{Name: "queue-a", Type: "sqs"}, Monthly: 30},
			// A --with-usage-style resource with real measured variance.
			{Resource: model.Resource{Name: "queue-b", Type: "sqs"}, Monthly: 100, HasMonthlyRange: true, MonthlyRangeLow: 90, MonthlyRangeHigh: 110},
		},
	}
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}

	doc := BuildTreeDocument(infra, breakdown, false, "main.tf", finops.Selection{}, nil, nil, false, false)
	got, ok := doc.JSON.(treeJSON)
	if !ok {
		t.Fatalf("doc.JSON is %T, want treeJSON", doc.JSON)
	}
	if len(got.Resources) != 2 {
		t.Fatalf("len(Resources) = %d, want 2", len(got.Resources))
	}

	noRange := got.Resources[0]
	if noRange.MonthlyRangeLowUSD != 0 || noRange.MonthlyRangeHighUSD != 0 {
		t.Errorf("no-variance resource range = [%v, %v], want [0, 0] (omitted, no range measured)", noRange.MonthlyRangeLowUSD, noRange.MonthlyRangeHighUSD)
	}

	withRange := got.Resources[1]
	if withRange.MonthlyRangeLowUSD != 90 || withRange.MonthlyRangeHighUSD != 110 {
		t.Errorf("with-variance resource range = [%v, %v], want [90, 110]", withRange.MonthlyRangeLowUSD, withRange.MonthlyRangeHighUSD)
	}
}

func TestBuildTreeDocumentJSONPricingBasisAndTotalRange(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}

	// No measured variance -> pricing_basis present, total range omitted.
	plain := BuildTreeDocument(infra, cost.Breakdown{Monthly: 50,
		Children: []cost.Breakdown{{Resource: model.Resource{Name: "q", Type: "sqs"}, Monthly: 50}}},
		false, "main.tf", finops.Selection{}, nil, nil, false, false).JSON.(treeJSON)
	if plain.PricingBasis != "list_on_demand" {
		t.Errorf("PricingBasis = %q, want \"list_on_demand\"", plain.PricingBasis)
	}
	if plain.TotalMonthlyRangeLowUSD != 0 || plain.TotalMonthlyRangeHighUSD != 0 {
		t.Errorf("total range = [%v, %v], want [0, 0] omitted", plain.TotalMonthlyRangeLowUSD, plain.TotalMonthlyRangeHighUSD)
	}

	// Measured variance on the root -> total range populated.
	ranged := BuildTreeDocument(infra, cost.Breakdown{Monthly: 100, MonthlyRangeLow: 80, MonthlyRangeHigh: 120, HasMonthlyRange: true,
		Children: []cost.Breakdown{{Resource: model.Resource{Name: "q", Type: "sqs"}, Monthly: 100}}},
		false, "main.tf", finops.Selection{}, nil, nil, false, false).JSON.(treeJSON)
	if ranged.TotalMonthlyRangeLowUSD != 80 || ranged.TotalMonthlyRangeHighUSD != 120 {
		t.Errorf("total range = [%v, %v], want [80, 120]", ranged.TotalMonthlyRangeLowUSD, ranged.TotalMonthlyRangeHighUSD)
	}
}

func TestBuildTreeDocumentJSONEnvironmentDefaultsToProduction(t *testing.T) {
	doc := BuildTreeDocument(model.Infrastructure{}, cost.Breakdown{}, false, "x.tf", finops.Selection{}, nil, nil, false, false)
	got := doc.JSON.(treeJSON)
	if got.Environment != "production" {
		t.Errorf("Environment = %q, want default %q for an unnamed infra", got.Environment, "production")
	}
	if got.Provider != "aws" {
		t.Errorf("Provider = %q, want default %q (lowercased for JSON)", got.Provider, "aws")
	}
}

func TestBuildComparisonDocumentJSON(t *testing.T) {
	baseline := cost.Breakdown{Monthly: 100, Children: []cost.Breakdown{
		{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 100},
	}}
	current := cost.Breakdown{Monthly: 150, Children: []cost.Breakdown{
		{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 150},
	}}

	doc := BuildComparisonDocument(model.Infrastructure{}, baseline, model.Infrastructure{Name: "prod"}, current, "before.tf", "after.tf", finops.Selection{}, nil, nil, false, false)

	got, ok := doc.JSON.(comparisonJSON)
	if !ok {
		t.Fatalf("doc.JSON is %T, want comparisonJSON", doc.JSON)
	}
	if got.BaselineMonthlyUSD != 100 || got.CurrentMonthlyUSD != 150 {
		t.Errorf("Baseline/CurrentMonthlyUSD = %v/%v, want 100/150", got.BaselineMonthlyUSD, got.CurrentMonthlyUSD)
	}
	if got.DeltaMonthlyUSD != 50 {
		t.Errorf("DeltaMonthlyUSD = %v, want 50", got.DeltaMonthlyUSD)
	}
	if len(got.Modified) != 1 {
		t.Fatalf("len(Modified) = %d, want 1 (the web resource's cost changed)", len(got.Modified))
	}
	if len(got.CurrentTree) != 1 || !got.CurrentTree[0].Changed {
		t.Errorf("CurrentTree = %+v, want one changed node", got.CurrentTree)
	}
}

// TestBuildComparisonDocumentJSONNodeMonthlyIsOwnCostNotAggregate confirms
// each diff-mode JSON/CSV node reports its own cost, not self+every-
// descendant's subtree total -- a VPC node (own cost 0) with a NAT Gateway
// child (own cost 32.85) must report 0, not 32.85, or a consumer summing
// monthly_usd down the tree (the natural use of this export's depth column)
// double-counts the NAT Gateway's cost. Found and fixed this session: both
// nodes previously reported the same aggregated 32.85 figure.
func TestBuildComparisonDocumentJSONNodeMonthlyIsOwnCostNotAggregate(t *testing.T) {
	natGateway := cost.Breakdown{Resource: model.Resource{Name: "nat", Type: "nat_gateway"}, Monthly: 32.85}
	vpc := cost.Breakdown{Resource: model.Resource{Name: "vpc", Type: "vpc"}, Monthly: 0, Children: []cost.Breakdown{natGateway}}
	baseline := cost.Breakdown{Monthly: 0, Children: []cost.Breakdown{vpc}}
	current := cost.Breakdown{Monthly: 32.85, Children: []cost.Breakdown{vpc}}

	doc := BuildComparisonDocument(model.Infrastructure{}, baseline, model.Infrastructure{Name: "prod"}, current, "before.tf", "after.tf", finops.Selection{}, nil, nil, false, false)

	got, ok := doc.JSON.(comparisonJSON)
	if !ok {
		t.Fatalf("doc.JSON is %T, want comparisonJSON", doc.JSON)
	}
	if len(got.CurrentTree) != 1 {
		t.Fatalf("len(CurrentTree) = %d, want 1 (the vpc node)", len(got.CurrentTree))
	}
	vpcNode := got.CurrentTree[0]
	if vpcNode.MonthlyUSD != 0 {
		t.Errorf("vpc MonthlyUSD = %v, want 0 (own cost only, not its NAT Gateway child's aggregated in)", vpcNode.MonthlyUSD)
	}
	if len(vpcNode.Children) != 1 {
		t.Fatalf("len(vpc.Children) = %d, want 1 (the nat gateway)", len(vpcNode.Children))
	}
	if natNode := vpcNode.Children[0]; natNode.MonthlyUSD != 32.85 {
		t.Errorf("nat gateway MonthlyUSD = %v, want 32.85", natNode.MonthlyUSD)
	}
}

func TestBuildWhatIfDocumentJSON(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}},
	}
	report, err := RunWhatIf(infra, map[string]string{"instance-type": "m5.xlarge"}, "web", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}

	doc := BuildWhatIfDocument(report, "main.tf", finops.Selection{}, nil, nil, false)

	got, ok := doc.JSON.(whatIfJSON)
	if !ok {
		t.Fatalf("doc.JSON is %T, want whatIfJSON", doc.JSON)
	}
	if got.OriginalTotalUSD != round2(report.OriginalTotal) {
		t.Errorf("OriginalTotalUSD = %v, want %v", got.OriginalTotalUSD, round2(report.OriginalTotal))
	}
	if got.DeltaTotalUSD != round2(report.DeltaTotal) {
		t.Errorf("DeltaTotalUSD = %v, want %v", got.DeltaTotalUSD, round2(report.DeltaTotal))
	}
	if len(got.ChangesApplied) != 1 || got.ChangesApplied[0].Flag != "instance-type" {
		t.Errorf("ChangesApplied = %+v, want one entry for the instance-type flag", got.ChangesApplied)
	}
}

func TestBuildWhatIfDocumentJSONSurfacesNotAvailable(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}},
	}
	// An instance type the bundled catalog has no rate for -> NotAvailable.
	report, err := RunWhatIf(infra, map[string]string{"instance-type": "totally.bogus.type"}, "web", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	if !report.SomeNotAvailable {
		t.Fatal("expected SomeNotAvailable = true for an unpriceable instance type")
	}

	doc := BuildWhatIfDocument(report, "main.tf", finops.Selection{}, nil, nil, false)
	got := doc.JSON.(whatIfJSON)
	if !got.SomeNotAvailable {
		t.Error("expected the JSON export to surface SomeNotAvailable = true")
	}
}

func TestBuildTreeDocumentJSONIncludesPolicyViolations(t *testing.T) {
	violations := []policy.Violation{
		{Policy: policy.Policy{Name: "Required tags", Severity: "critical", Action: "error"}, ResourceName: "web"},
	}
	doc := BuildTreeDocument(model.Infrastructure{}, cost.Breakdown{}, false, "x.tf", finops.Selection{}, nil, violations, false, false)
	got := doc.JSON.(treeJSON)
	if len(got.PolicyViolations) != 1 {
		t.Errorf("len(PolicyViolations) = %d, want 1", len(got.PolicyViolations))
	}
}

// The "tier" field must reflect the real isPro argument the caller passed in
// (from pkg/license), not something a JSON consumer has to infer from
// finding/notice text — see the VS Code extension's media/main.ts
// looksLikeFreeTier, which used to do exactly that guesswork and could show
// "Roots" for a Free account with no Free-tier signal in its findings.
func TestBuildDocumentJSONTierReflectsIsPro(t *testing.T) {
	treeFree := BuildTreeDocument(model.Infrastructure{}, cost.Breakdown{}, false, "x.tf", finops.Selection{}, nil, nil, false, false)
	if got := treeFree.JSON.(treeJSON).Tier; got != "free" {
		t.Errorf("BuildTreeDocument(isPro=false).Tier = %q, want %q", got, "free")
	}
	treePro := BuildTreeDocument(model.Infrastructure{}, cost.Breakdown{}, false, "x.tf", finops.Selection{}, nil, nil, true, false)
	if got := treePro.JSON.(treeJSON).Tier; got != "pro" {
		t.Errorf("BuildTreeDocument(isPro=true).Tier = %q, want %q", got, "pro")
	}

	comparisonPro := BuildComparisonDocument(model.Infrastructure{}, cost.Breakdown{}, model.Infrastructure{}, cost.Breakdown{}, "before.tf", "after.tf", finops.Selection{}, nil, nil, true, false)
	if got := comparisonPro.JSON.(comparisonJSON).Tier; got != "pro" {
		t.Errorf("BuildComparisonDocument(isPro=true).Tier = %q, want %q", got, "pro")
	}

	whatIfPro := BuildWhatIfDocument(WhatIfReport{}, "main.tf", finops.Selection{}, nil, nil, true)
	if got := whatIfPro.JSON.(whatIfJSON).Tier; got != "pro" {
		t.Errorf("BuildWhatIfDocument(isPro=true).Tier = %q, want %q", got, "pro")
	}
}

// Round 37: a not_available resource carries not_available_reason (the
// ErrUnpriced text with its sentinel tail trimmed).
func TestBuildTreeDocumentJSONIncludesNotAvailableReason(t *testing.T) {
	breakdown := cost.Breakdown{
		Monthly: 30,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.medium"}, Monthly: 30},
			{
				Resource:          model.Resource{Name: "spotworker", Type: "ec2", InstanceType: "m5.large"},
				Unavailable:       true,
				UnavailableReason: "ec2 resource is Spot-market capacity: " + cost.ErrUnpriced.Error(),
			},
		},
	}
	doc := BuildTreeDocument(model.Infrastructure{Name: "prod", Provider: "aws"}, breakdown, false, "main.tf", finops.Selection{}, nil, nil, false, false)
	got := doc.JSON.(treeJSON)

	byName := map[string]resourceCostNode{}
	for _, r := range got.Resources {
		byName[r.Name] = r
	}
	spot, ok := byName["spotworker"]
	if !ok {
		t.Fatalf("spotworker not in Resources: %+v", got.Resources)
	}
	if !spot.NotAvailable {
		t.Errorf("NotAvailable = false, want true")
	}
	if spot.NotAvailableReason != "ec2 resource is Spot-market capacity" {
		t.Errorf("NotAvailableReason = %q, want the reason with the sentinel tail trimmed", spot.NotAvailableReason)
	}
	if byName["web"].NotAvailableReason != "" {
		t.Errorf("a priced resource must not carry a NotAvailableReason, got %q", byName["web"].NotAvailableReason)
	}
}
