package finops

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func approx(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.005 {
		t.Fatalf("%s = %.4f, want %.4f", label, got, want)
	}
}

func rec(key string, base, savings float64, fix *Fix) Recommendation {
	return Recommendation{BasisKey: key, BasisMonthly: base, EstimatedSavings: savings, Category: CategoryCost, Fix: fix}
}

func flagFix(flag, value string) *Fix {
	return &Fix{Target: "x", Flags: map[string]string{flag: value}}
}

// The real report that found the bug: a staging box scheduled off-hours
// (75%) AND moved to Graviton (~20%). Applied together the box costs
// 25% × 80% of today's price, so it saves 80%, not 95%.
func TestTotalComposesOverlapsOnOneResource(t *testing.T) {
	recs := []Recommendation{
		rec("aws_instance.staging_box", 400, 300, nil),                            // schedule: 75%
		rec("aws_instance.staging_box", 400, 80, flagFix("instance_type", "m6g")), // Graviton: 20%
	}
	approx(t, "TotalEstimatedSavings", TotalEstimatedSavings(recs), 400*(1-0.25*0.80))
	approx(t, "SumEstimatedSavings", SumEstimatedSavings(recs), 380)
}

// Two different swaps of the same attribute are alternatives: only one can
// be applied, so only the larger counts.
func TestTotalTakesLargestOfAlternatives(t *testing.T) {
	recs := []Recommendation{
		rec("db", 200, 50, flagFix("instance_class", "db.m6g.large")),
		rec("db", 200, 70, flagFix("instance_class", "db.t4g.large")),
	}
	approx(t, "TotalEstimatedSavings", TotalEstimatedSavings(recs), 70)
}

// Different resources never interact, recommendations with no basis are
// added as they are, and a resource never saves more than it costs.
func TestTotalSeparateResourcesNoBasisAndCap(t *testing.T) {
	recs := []Recommendation{
		rec("a", 100, 30, nil),
		rec("b", 100, 40, nil),
		{EstimatedSavings: 25, Category: CategoryCost}, // e.g. an RI pool finding
		rec("c", 50, 60, nil),                          // figure larger than the cost: capped
		rec("c", 50, 10, flagFix("size_gb", "20")),
	}
	approx(t, "TotalEstimatedSavings", TotalEstimatedSavings(recs), 30+40+25+50)
}

func TestTotalWithoutOverlapEqualsSum(t *testing.T) {
	recs := []Recommendation{rec("a", 100, 30, nil), rec("b", 80, 20, nil), {EstimatedSavings: 5}}
	approx(t, "TotalEstimatedSavings", TotalEstimatedSavings(recs), SumEstimatedSavings(recs))
	sel := SelectForDisplay(recs, false)
	if sel.Combined {
		t.Fatal("Selection.Combined = true with no overlapping recommendations")
	}
}

func TestSelectionFlagsCombinedTotal(t *testing.T) {
	recs := []Recommendation{rec("a", 100, 50, nil), rec("a", 100, 50, flagFix("instance_type", "t4g"))}
	sel := SelectForDisplay(recs, false)
	if !sel.Combined {
		t.Fatal("Selection.Combined = false for two overlapping recommendations")
	}
	approx(t, "Selection.Total", sel.Total, 75)
}

// End to end through the real rules: a staging EC2 that triggers both the
// off-hours schedule and the Graviton recommendation is not counted twice.
func TestGenerateSetsBasisAndTotalDoesNotDoubleCount(t *testing.T) {
	catalog, err := cost.LoadPriceCatalogForRegion("../../../data/prices.json", "us-east-1")
	if err != nil {
		t.Fatalf("price catalog: %v", err)
	}
	calc := cost.NewCalculator(catalog)
	infra := model.Infrastructure{Provider: "aws", Region: "us-east-1", Resources: []model.Resource{{
		Type: "ec2", Name: "staging_box", InstanceType: "m5.4xlarge",
		Tags: map[string]string{"Environment": "staging", "Owner": "o", "Team": "t", "CostCenter": "c"},
	}}}
	recs := GenerateFinOpsRecommendationsWithCatalog(infra, calc)
	var costRecs []Recommendation
	for _, r := range recs {
		if r.Category != CategoryCost {
			continue
		}
		if r.EstimatedSavings > 0 && (r.BasisKey == "" || r.BasisMonthly <= 0) {
			t.Fatalf("recommendation %q has no basis", r.Message)
		}
		costRecs = append(costRecs, r)
	}
	if len(costRecs) < 2 {
		t.Fatalf("expected the schedule and Graviton recommendations, got %d cost recs", len(costRecs))
	}
	total, sum := TotalEstimatedSavings(costRecs), SumEstimatedSavings(costRecs)
	if !(total < sum) {
		t.Fatalf("total %.2f should be below the plain sum %.2f", total, sum)
	}
	if total > costRecs[0].BasisMonthly {
		t.Fatalf("total %.2f exceeds the resource's own cost %.2f", total, costRecs[0].BasisMonthly)
	}
}

// The live --flow-logs test (2 x t3.micro, $11.88/month each) showed a
// $27.34 savings total on a $23.81 bill: per instance, off-hours schedule +
// Spot were composed as if both could apply, and the group Reserved Instance
// finding was added on top. Those are ways of paying for the same instance —
// only the best one counts — and the group finding is shared by its members.
func TestTotalTreatsPurchaseOptionsAsAlternatives(t *testing.T) {
	group := [2]string{"ec2", "t3.micro"}
	inst := func(key string, savings float64, topic string, fix *Fix) Recommendation {
		r := rec(key, 11.88, savings, fix)
		r.Topic = topic
		r.BasisGroup = group
		return r
	}
	var recs []Recommendation
	for _, k := range []string{"aws_instance.client", "aws_instance.server"} {
		recs = append(recs,
			inst(k, 9.07, TopicNonProdSchedule, nil),
			inst(k, 5.33, TopicSpotCandidate, nil),
			inst(k, 3.80, "", flagFix("instance_type", "t3.nano")),
			inst(k, 1.46, TopicGravitonCandidate, flagFix("instance_type", "t4g.micro")),
		)
	}
	recs = append(recs, Recommendation{EstimatedSavings: 5.69, Category: CategoryCost, Topic: TopicReservedCoverageGap, ReservedGroupKey: group})

	// Per instance: the best purchase option (schedule, 9.07) composed with
	// the best resize (3.80); the shared RI finding (2.845 each) loses to it.
	perInstance := 11.88 * (1 - (1-9.07/11.88)*(1-3.80/11.88))
	got := TotalEstimatedSavings(recs)
	approx(t, "TotalEstimatedSavings", got, 2*perInstance)
	if got > 2*11.88 {
		t.Fatalf("total %.2f exceeds what the instances cost (%.2f)", got, 2*11.88)
	}
}

func TestGroupFindingWithNoMatchingResourceIsAddedAsIs(t *testing.T) {
	recs := []Recommendation{
		rec("a", 100, 10, nil),
		{EstimatedSavings: 7, Category: CategoryCost, Topic: TopicReservedCoverageGap, ReservedGroupKey: [2]string{"rds", "db.r6g.large"}},
	}
	approx(t, "TotalEstimatedSavings", TotalEstimatedSavings(recs), 17)
}
