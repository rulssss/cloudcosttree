package app

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// withTempHome redirects license.Path() (via os.UserHomeDir) to a temporary
// directory for the duration of the test, so tests never touch the real
// ~/.cloudcosttree/license.json. Mirrors pkg/license's own (unexported,
// package-private) withTempHome helper.
func withTempHome(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir) // Windows
}

// setLicenseTier makes the linked edition report Active() == pro for the
// rest of the test (every other edition behavior stays the default
// open-source stub's). The core only ever asks the edition whether it is
// Active; the license itself belongs to the official edition's tests.
func setLicenseTier(t *testing.T, pro bool) {
	t.Helper()
	prev := edition.Swap(tierEdition{Edition: edition.Current(), active: pro})
	t.Cleanup(func() { edition.Swap(prev) })
}

type tierEdition struct {
	edition.Edition
	active bool
}

func (e tierEdition) Active() bool { return e.active }

func TestExtraPoliciesForMaxMonthlyCostNotSetReturnsNil(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, false)

	got := extraPoliciesForMaxMonthlyCost(cliConfig{maxMonthlyCostSet: false})
	if got != nil {
		t.Errorf("got %v, want nil when the flag wasn't passed", got)
	}
}

// TestComputeFinOpsSelectionGravitonEndToEnd exercises the exact real
// pipeline runAnalyze/runTree/runDiff call (GenerateFinOpsRecommendations ->
// SelectForDisplay) end to end for both license
// tiers, against a resource whose ONLY FinOps finding is the Graviton
// candidate. Graviton's real $/mo figure used to be Roots-only (a Free report
// showed an unquantified upsell nudge); it now displays on every plan, so
// both tiers must see the same quantified recommendation. Asserts on
// computeFinOpsSelection's real output, not a hand-built Selection.
func TestComputeFinOpsSelectionGravitonEndToEnd(t *testing.T) {
	infra := model.Infrastructure{
		Name:     "test",
		Provider: "aws",
		Region:   "us-east-1",
		Resources: []model.Resource{
			{Type: "ec2", Name: "web", InstanceType: "m5.large"},
		},
	}

	t.Run("Free: the real dollar figure displays too", func(t *testing.T) {
		withTempHome(t)
		setLicenseTier(t, false)

		sel, _ := computeFinOpsSelection(infra, "../../data/prices.json", "", false, false, "")
		if sel.Fallback {
			t.Fatal("Fallback = true, want false")
		}
		if len(sel.Entries) != 1 {
			t.Fatalf("len(Entries) = %d, want 1", len(sel.Entries))
		}
		if sel.Entries[0].EstimatedSavings <= 0 {
			t.Errorf("EstimatedSavings = %v, want > 0 on Free (Graviton is no longer gated)", sel.Entries[0].EstimatedSavings)
		}
		if strings.Contains(sel.Entries[0].Message, "license buy") {
			t.Errorf("Message = %q, want no Roots upsell on a Graviton recommendation", sel.Entries[0].Message)
		}
	})

	t.Run("Roots: the real dollar figure displays", func(t *testing.T) {
		withTempHome(t)
		setLicenseTier(t, true)

		sel, _ := computeFinOpsSelection(infra, "../../data/prices.json", "", false, false, "")
		if sel.Fallback {
			t.Fatal("Fallback = true, want false")
		}
		if len(sel.Entries) != 1 {
			t.Fatalf("len(Entries) = %d, want 1", len(sel.Entries))
		}
		if sel.Entries[0].EstimatedSavings <= 0 {
			t.Errorf("EstimatedSavings = %v, want > 0 on Roots (real figure)", sel.Entries[0].EstimatedSavings)
		}
		if sel.Total != sel.Entries[0].EstimatedSavings {
			t.Errorf("Total = %v, want it to equal the single entry's savings (%v)", sel.Total, sel.Entries[0].EstimatedSavings)
		}
	})
}

// TestComputeFinOpsSelectionFreeShowsFullList pins the removal of Free's old
// top-3 display cap: a Free account must see every recommendation up to
// finops.MaxDisplayed, exactly like Roots, with no "N more hidden" notice.
func TestComputeFinOpsSelectionFreeShowsFullList(t *testing.T) {
	var resources []model.Resource
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		resources = append(resources, model.Resource{Type: "ec2", Name: name, InstanceType: "m5.large"})
	}
	infra := model.Infrastructure{Name: "test", Provider: "aws", Region: "us-east-1", Resources: resources}

	counts := map[bool]int{}
	for _, tier := range []bool{false, true} {
		withTempHome(t)
		setLicenseTier(t, tier)
		var sel finops.Selection
		out := captureStderr(t, func() {
			sel, _ = computeFinOpsSelection(infra, "../../data/prices.json", "", false, false, "")
		})
		if strings.Contains(out, "more hidden") {
			t.Errorf("pro=%v: stderr = %q, want no hidden-recommendations notice", tier, out)
		}
		counts[tier] = len(sel.Entries)
	}
	if counts[false] <= 3 {
		t.Errorf("Free entries = %d, want more than the old cap of 3", counts[false])
	}
	if counts[false] != counts[true] {
		t.Errorf("Free entries = %d, Roots entries = %d, want the same list on both tiers", counts[false], counts[true])
	}
}

// TestComputeFinOpsSelectionReservedDollarFigureOnFree: the Reserved
// Instance candidate's real $/mo figure is free — shown, ranked on it and
// never pointing at an upgrade, with no paid edition active.
func TestComputeFinOpsSelectionReservedDollarFigureOnFree(t *testing.T) {
	infra := model.Infrastructure{
		Name:      "test",
		Provider:  "aws",
		Region:    "us-east-1",
		Resources: []model.Resource{{Type: "ec2", Name: "big", InstanceType: "m6i.4xlarge"}},
	}
	withTempHome(t)
	setLicenseTier(t, false)

	sel, _ := computeFinOpsSelection(infra, "../../data/prices.json", "", false, false, "")
	var found bool
	for _, e := range sel.Entries {
		if e.Topic != finops.TopicReservedCandidate {
			continue
		}
		found = true
		if e.EstimatedSavings <= 0 {
			t.Errorf("reserved candidate savings = %v, want the real $/mo figure (> 0)", e.EstimatedSavings)
		}
		if strings.Contains(e.Message, "license buy") || strings.Contains(e.Message, "on Roots") {
			t.Errorf("reserved candidate message = %q, want no upgrade pointer", e.Message)
		}
	}
	if !found {
		t.Fatalf("no reserved-capacity candidate for a 24/7 m6i.4xlarge; entries = %+v", sel.Entries)
	}
}
