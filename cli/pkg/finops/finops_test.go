package finops

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestSelectForDisplaySoleZeroSavingsCostRecStillDisplays is a regression
// test for a real bug found manually testing v0.1.11: a Free-tier account
// whose ONLY finding is a $0 recommendation (e.g. ruleEC2FleetWithoutASG's
// inherently-$0 elasticity nudge, or a tier-redacted figure in older
// releases) used to vanish
// entirely: SelectForDisplay gated on Total<=0 instead of "does any cost
// recommendation exist", so the FinOps section silently disappeared instead
// of showing the (unquantified but real) nudge.
func TestSelectForDisplaySoleZeroSavingsCostRecStillDisplays(t *testing.T) {
	recs := []Recommendation{
		{Resource: "web [EC2]", Message: "redacted nudge", EstimatedSavings: 0, Severity: "info", Category: CategoryCost, Topic: TopicGravitonCandidate},
	}

	sel := SelectForDisplay(recs, false)

	if sel.Fallback {
		t.Fatal("Fallback = true, want false: a $0 cost recommendation must still display, not vanish into the governance fallback")
	}
	if len(sel.Entries) != 1 {
		t.Fatalf("len(Entries) = %d, want 1", len(sel.Entries))
	}
	if sel.Total != 0 {
		t.Errorf("Total = %v, want 0 (the recommendation is genuinely unquantified)", sel.Total)
	}
}

func TestSelectForDisplayNoCostRecsFallsBackToGovernance(t *testing.T) {
	recs := []Recommendation{
		{Resource: "web [EC2]", Message: "missing tags", Category: CategoryGovernance, Topic: topicMissingTags},
	}

	sel := SelectForDisplay(recs, false)

	if !sel.Fallback {
		t.Fatal("Fallback = false, want true: no cost-category recommendation exists at all")
	}
	if len(sel.Entries) != 0 {
		t.Errorf("len(Entries) = %d, want 0 when Fallback is true", len(sel.Entries))
	}
	if len(sel.GovernanceNudge) == 0 {
		t.Error("expected a non-empty GovernanceNudge when falling back")
	}
}

func TestSelectForDisplayMixedZeroAndPositiveCostRecs(t *testing.T) {
	recs := []Recommendation{
		{Resource: "a [EC2]", Message: "real savings", EstimatedSavings: 20, Severity: "low", Category: CategoryCost},
		{Resource: "b [EC2]", Message: "redacted nudge", EstimatedSavings: 0, Severity: "info", Category: CategoryCost, Topic: TopicGravitonCandidate},
	}

	sel := SelectForDisplay(recs, false)

	if sel.Fallback {
		t.Fatal("Fallback = true, want false")
	}
	if len(sel.Entries) != 2 {
		t.Fatalf("len(Entries) = %d, want 2 (both the quantified and the redacted recommendation)", len(sel.Entries))
	}
	if sel.Total != 20 {
		t.Errorf("Total = %v, want 20 (only the quantified entry contributes)", sel.Total)
	}
}

// TestGenerateFinOpsRecommendationsWithCatalogSuppressesConflictingReservedCandidate
// is the mutually-exclusive-recommendations-inflate-Total regression, end to
// end: a resource that's both steady-state-high-cost (trips
// ruleReservedCapacityCandidate) AND non-prod-named (trips
// ruleNonProdAlwaysOn) used to get BOTH findings, even though buying a
// 1-year Reserved Instance commitment for a box about to be scheduled off
// nights and weekends is close to bad advice — and summing both dollar
// figures into Total overstated what's actually achievable.
func TestGenerateFinOpsRecommendationsWithCatalogSuppressesConflictingReservedCandidate(t *testing.T) {
	catalog := testCatalog(t)
	infra := model.Infrastructure{
		Name:      "conflict-test",
		Resources: []model.Resource{{Type: "ec2", Name: "dev-web", InstanceType: "m5.xlarge"}},
	}

	recs := GenerateFinOpsRecommendationsWithCatalog(infra, cost.NewCalculator(catalog))

	var sawNonProd, sawRICandidate bool
	for _, r := range recs {
		switch r.Topic {
		case TopicNonProdSchedule:
			sawNonProd = true
		case TopicReservedCandidate:
			sawRICandidate = true
		}
	}
	if !sawNonProd {
		t.Fatal("expected the non-prod-schedule recommendation to still fire")
	}
	if sawRICandidate {
		t.Error("expected the Reserved Instance candidate recommendation to be suppressed once the same resource is already flagged non-prod")
	}
}

func TestSuppressConflictingReservedCandidates(t *testing.T) {
	riCandidate := Recommendation{Resource: "dev-web [EC2]", Topic: TopicReservedCandidate, EstimatedSavings: 100}
	nonProd := Recommendation{Resource: "dev-web [EC2]", Topic: TopicNonProdSchedule, EstimatedSavings: 75}
	multiAZ := Recommendation{Resource: "prod-db [RDS]", Topic: TopicMultiAZCandidate, EstimatedSavings: 50}
	riCandidateForMultiAZResource := Recommendation{Resource: "prod-db [RDS]", Topic: TopicReservedCandidate, EstimatedSavings: 40}
	unrelatedRICandidate := Recommendation{Resource: "prod-api [EC2]", Topic: TopicReservedCandidate, EstimatedSavings: 60}

	t.Run("drops the RI candidate for a resource also flagged non-prod", func(t *testing.T) {
		got := suppressConflictingReservedCandidates([]Recommendation{riCandidate, nonProd})
		if len(got) != 1 || got[0].Topic != TopicNonProdSchedule {
			t.Fatalf("got %+v, want only the non-prod-schedule recommendation to survive", got)
		}
	})

	t.Run("drops the RI candidate for a resource also flagged Multi-AZ", func(t *testing.T) {
		got := suppressConflictingReservedCandidates([]Recommendation{riCandidateForMultiAZResource, multiAZ})
		if len(got) != 1 || got[0].Topic != TopicMultiAZCandidate {
			t.Fatalf("got %+v, want only the multi-az recommendation to survive", got)
		}
	})

	t.Run("leaves an RI candidate alone when no conflicting finding exists for that resource", func(t *testing.T) {
		got := suppressConflictingReservedCandidates([]Recommendation{unrelatedRICandidate})
		if len(got) != 1 {
			t.Fatalf("got %+v, want the lone RI candidate untouched", got)
		}
	})

	t.Run("does not cross-suppress an RI candidate on an unrelated resource", func(t *testing.T) {
		got := suppressConflictingReservedCandidates([]Recommendation{riCandidate, nonProd, unrelatedRICandidate})
		found := false
		for _, r := range got {
			if r.Resource == unrelatedRICandidate.Resource {
				found = true
			}
		}
		if !found {
			t.Error("an RI candidate on a resource with no conflicting finding of its own should never be dropped")
		}
	})
}
