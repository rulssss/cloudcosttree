package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestParseAnalyzeCLIOptimizeFlag(t *testing.T) {
	cfg, ok := parseAnalyzeCLI([]string{"--optimize", "infra.tf"})
	if !ok {
		t.Fatal("parseAnalyzeCLI returned ok=false")
	}
	if !cfg.optimize {
		t.Error("cfg.optimize = false, want true")
	}
}

func TestParseAnalyzeCLIOptimizeRejectsTarget(t *testing.T) {
	out := captureStderr(t, func() {
		if _, ok := parseAnalyzeCLI([]string{"--optimize", "-t", "web", "--instance-type", "m5.large", "infra.tf"}); ok {
			t.Error("parseAnalyzeCLI returned ok=true for --optimize combined with --target, want false")
		}
	})
	if !strings.Contains(out, "--optimize") {
		t.Errorf("stderr = %q, want it to name --optimize as the conflicting flag", out)
	}
}

func TestParseAnalyzeCLIOptimizeRejectsScenario(t *testing.T) {
	if _, ok := parseAnalyzeCLI([]string{"--optimize", "--scenario", "changes.yaml", "infra.tf"}); ok {
		t.Error("parseAnalyzeCLI returned ok=true for --optimize combined with --scenario, want false")
	}
}

func TestParseAnalyzeCLIWriteChangesAcceptsOptimizeAlone(t *testing.T) {
	cfg, ok := parseAnalyzeCLI([]string{"--optimize", "--write-changes", "/tmp/out", "infra.tf"})
	if !ok {
		t.Fatal("parseAnalyzeCLI returned ok=false for --optimize + --write-changes with no target/scenario")
	}
	if !cfg.optimize || cfg.writeChangesPath != "/tmp/out" {
		t.Errorf("optimize/writeChangesPath = %v/%q, want true//tmp/out", cfg.optimize, cfg.writeChangesPath)
	}
}

func TestParseAnalyzeCLIWriteChangesStillRejectsBareFlag(t *testing.T) {
	if _, ok := parseAnalyzeCLI([]string{"--write-changes", "/tmp/out", "infra.tf"}); ok {
		t.Error("parseAnalyzeCLI returned ok=true for --write-changes with no target/scenario/optimize, want false")
	}
}

func TestResolveOptimizeScenarioAppliesSafeFixesOnly(t *testing.T) {
	withTempHome(t)
	// Roots, not Free: this fixture's RDS resource also triggers needs-review
	// Graviton/Reserved-Instance-candidate recommendations that outrank the
	// EC2 fix by $/mo — on Free's top-3 display cap those could crowd the
	// one safe fix out entirely (a real, correct behavior — --optimize never
	// exceeds what the report discloses — but not what this test is
	// exercising), so Roots's top-15 cap keeps this deterministic.
	setLicenseTier(t, true)
	infra := model.Infrastructure{
		Name:     "test",
		Provider: "aws",
		Region:   "us-east-1",
		Resources: []model.Resource{
			{Type: "ec2", Name: "web", InstanceType: "t2.large"},                  // old-gen: safe fix
			{Type: "rds", Name: "db", InstanceType: "db.m5.large", MultiAZ: true}, // needs-review: excluded
		},
	}
	cfg := cliConfig{pricesPath: "../../data/prices.json"}

	changes, ok := resolveOptimizeScenario(cfg, infra)
	if !ok {
		t.Fatal("resolveOptimizeScenario returned ok=false, want true (one safe fix available)")
	}
	if len(changes) != 1 {
		t.Fatalf("len(changes) = %d, want 1 (only the old-gen instance fix, not Multi-AZ)", len(changes))
	}
	if changes[0].Target != "web" || changes[0].Flags["instance-type"] != "t3.large" {
		t.Errorf("changes[0] = %+v, want target=web instance-type=t3.large", changes[0])
	}
}

func TestResolveOptimizeScenarioNothingSafeReturnsNotOK(t *testing.T) {
	withTempHome(t)
	infra := model.Infrastructure{
		Name:     "test",
		Provider: "aws",
		Region:   "us-east-1",
		Resources: []model.Resource{
			{Type: "rds", Name: "db", InstanceType: "db.m5.large", MultiAZ: true}, // needs-review only
		},
	}
	cfg := cliConfig{pricesPath: "../../data/prices.json"}

	out := captureStderr(t, func() {
		_, ok := resolveOptimizeScenario(cfg, infra)
		if ok {
			t.Error("resolveOptimizeScenario returned ok=true, want false (nothing mechanically safe)")
		}
	})
	if !strings.Contains(strings.ToLower(out), "nothing to optimize") {
		t.Errorf("stderr = %q, want a clear \"nothing to optimize\" message", out)
	}
}

// TestOptimizeWriteChangesProEndToEnd exercises the whole chain this
// feature adds: a FinOps Fix -> BuildOptimizeChanges -> resolveOptimizeScenario
// -> writeWhatIfChanges -> a real patched file on disk, against this tool's
// own YAML/JSON schema (the cheapest writeback target, no terraform binary
// needed). The HCL/own-schema patching logic itself is already covered by
// pkg/writeback's own tests; this only proves --optimize's new glue code
// feeds that pipeline correctly.
func TestOptimizeWriteChangesProEndToEnd(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, true)

	srcDir := t.TempDir()
	configPath := filepath.Join(srcDir, "infra.yaml")
	const src = `name: optimize-e2e
provider: aws
region: us-east-1
resources:
  - type: ebs
    name: data
    volume_type: gp2
    size_gb: 100
`
	if err := os.WriteFile(configPath, []byte(src), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	infra := model.Infrastructure{
		Name:     "optimize-e2e",
		Provider: "aws",
		Region:   "us-east-1",
		Resources: []model.Resource{
			{Type: "ebs", Name: "data", VolumeType: "gp2", SizeGB: 100},
		},
	}
	cfg := cliConfig{configPath: configPath, pricesPath: "../../data/prices.json"}

	changes, ok := resolveOptimizeScenario(cfg, infra)
	if !ok || len(changes) != 1 {
		t.Fatalf("resolveOptimizeScenario: changes=%+v ok=%v, want one gp2->gp3 change", changes, ok)
	}

	outDir := filepath.Join(srcDir, "out")
	cfg.writeChangesPath = outDir
	writeWhatIfChanges(cfg, changes, model.Infrastructure{
		Name: "optimize-e2e", Provider: "aws", Region: "us-east-1",
		Resources: []model.Resource{{Type: "ebs", Name: "data", VolumeType: "gp3", SizeGB: 100}},
	}, model.Infrastructure{
		Name: "optimize-e2e", Provider: "aws", Region: "us-east-1",
		Resources: []model.Resource{{Type: "ebs", Name: "data", VolumeType: "gp3", SizeGB: 100}},
	})

	written := filepath.Join(outDir, "infra_cct.yaml")
	data, err := os.ReadFile(written)
	if err != nil {
		t.Fatalf("expected a written file at %s: %v", written, err)
	}
	if !strings.Contains(string(data), "gp3") {
		t.Errorf("written file = %q, want it to contain the patched gp3 value", data)
	}
}

func TestComputeFinOpsSelectionAppliesPriceOverrides(t *testing.T) {
	// Regression: computeFinOpsSelection called finops.GenerateFinOpsRecommendations,
	// which loads its own fresh, undiscounted catalog — so --price-overrides
	// never reached FinOps savings figures at all (not on a plain `analyze
	// --price-overrides` run, and not on --optimize's applied-savings
	// summary either), even though the report's top-line Monthly total was
	// correctly discounted.
	overridesPath := filepath.Join(t.TempDir(), "overrides.yaml")
	if err := os.WriteFile(overridesPath, []byte("version: \"1.0\"\noverrides:\n  - service: ec2\n    discount_percent: 50\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t2.large"}},
	}

	selWithout, _ := computeFinOpsSelection(infra, "../../data/prices.json", "", false, false, "")
	selWith, _ := computeFinOpsSelection(infra, "../../data/prices.json", overridesPath, false, false, "")

	if selWithout.Total <= 0 {
		t.Fatalf("selWithout.Total = %v, want a real old-gen-instance recommendation to fire on t2.large", selWithout.Total)
	}
	wantTotal := selWithout.Total / 2
	if diff := selWith.Total - wantTotal; diff > 0.01 || diff < -0.01 {
		t.Errorf("FinOps Total with a 50%% EC2 override = %v, want ~%v (half of undiscounted %v) — --price-overrides isn't reaching computeFinOpsSelection's catalog", selWith.Total, wantTotal, selWithout.Total)
	}
}

// TestSuppressRedundantReservedCandidates is the RI-savings-double-counted
// regression: ruleReservedCapacityCandidate (a declared-config-only rule
// that always assumes zero RI coverage) and
// finops.GenerateReservedCoverageRecommendations (--with-usage's real RI
// holdings-based figure) used to both fire, independently, for the same
// resource — computeFinOpsSelection concatenated both lists with no
// cross-list dedup, so the report's Total/Cost Score double-counted that
// resource's savings.
func TestSuppressRedundantReservedCandidates(t *testing.T) {
	riCandidate := finops.Recommendation{
		Resource:         "web [EC2]",
		Topic:            finops.TopicReservedCandidate,
		ReservedGroupKey: [2]string{"ec2", "m5.large"},
		EstimatedSavings: 100,
	}
	unrelated := finops.Recommendation{
		Resource:         "root-volume [EBS]",
		Topic:            "some_other_topic",
		EstimatedSavings: 50,
	}
	riCandidateOtherType := finops.Recommendation{
		Resource:         "db [RDS]",
		Topic:            finops.TopicReservedCandidate,
		ReservedGroupKey: [2]string{"rds", "db.t3.micro"},
		EstimatedSavings: 30,
	}

	recs := []finops.Recommendation{riCandidate, unrelated, riCandidateOtherType}

	t.Run("drops only the RI-candidate rec whose group has real coverage data", func(t *testing.T) {
		queried := map[[2]string]bool{{"ec2", "m5.large"}: true}
		got := suppressRedundantReservedCandidates(recs, queried)
		if len(got) != 2 {
			t.Fatalf("len(got) = %d, want 2 (unrelated + the other type's RI candidate survive), got %+v", len(got), got)
		}
		for _, r := range got {
			if r.Topic == finops.TopicReservedCandidate && r.ReservedGroupKey == riCandidate.ReservedGroupKey {
				t.Errorf("the m5.large RI candidate should have been dropped, still present: %+v", r)
			}
		}
	})

	t.Run("no-op when nothing was queried (no --with-usage RI data at all)", func(t *testing.T) {
		got := suppressRedundantReservedCandidates(recs, nil)
		if len(got) != len(recs) {
			t.Errorf("len(got) = %d, want %d (unchanged) when queried is empty", len(got), len(recs))
		}
	})

	t.Run("never touches a non-RI-candidate recommendation, regardless of what's queried", func(t *testing.T) {
		queried := map[[2]string]bool{{"ec2", "m5.large"}: true, {"rds", "db.t3.micro"}: true}
		got := suppressRedundantReservedCandidates(recs, queried)
		found := false
		for _, r := range got {
			if r.Resource == unrelated.Resource {
				found = true
			}
		}
		if !found {
			t.Error("the unrelated (non-RI-candidate) recommendation was incorrectly dropped")
		}
	})
}
