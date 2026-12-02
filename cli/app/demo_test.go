package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDemoCLIReturnsModeDemo(t *testing.T) {
	cfg, ok := parseDemoCLI(nil)
	if !ok {
		t.Fatal("parseDemoCLI(nil) returned ok=false")
	}
	if cfg.mode != modeDemo {
		t.Errorf("mode = %q, want %q", cfg.mode, modeDemo)
	}
}

func TestParseDemoCLIRejectsExtraArgs(t *testing.T) {
	_, ok := parseDemoCLI([]string{"unexpected"})
	if ok {
		t.Error("parseDemoCLI([\"unexpected\"]) returned ok=true, want false ('demo' takes no arguments)")
	}
}

func TestParseDemoCLIHelp(t *testing.T) {
	out := captureStdout(t, func() {
		cfg, ok := parseDemoCLI([]string{"--help"})
		if !ok {
			t.Error("parseDemoCLI([\"--help\"]) returned ok=false")
		}
		if cfg.mode != modeHelp {
			t.Errorf("mode = %q, want %q", cfg.mode, modeHelp)
		}
	})
	if !strings.Contains(out, "run a small, bundled example infrastructure") {
		t.Errorf("demo --help output = %q, want it to contain demo's own help text", out)
	}
}

// TestDemoInfraYAMLPricesWithRealFinOpsRecommendations is a regression guard
// for the curated example demo.go embeds: it runs the exact embedded bytes
// through the real parse+price+FinOps pipeline (loadAndEstimate/
// computeFinOpsSelection, the same functions runDemo/runTree call), so a
// future change to pkg/parser/pkg/finops/pkg/cost that silently breaks the
// bundled demo (e.g. a rule stops firing, a resource stops pricing) fails a
// test instead of only being discovered by a human running `cloudcosttree
// demo` by hand.
func TestDemoInfraYAMLPricesWithRealFinOpsRecommendations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.yaml")
	if err := os.WriteFile(path, demoInfraYAML, 0o644); err != nil {
		t.Fatalf("write embedded demo.yaml to temp file: %v", err)
	}

	infra, breakdown, err := loadAndEstimate(path, "../../data/prices.json", "", "", "", nil)
	if err != nil {
		t.Fatalf("loadAndEstimate(embedded demo.yaml): %v", err)
	}
	if breakdown.Monthly <= 0 {
		t.Errorf("breakdown.Monthly = %v, want > 0", breakdown.Monthly)
	}

	sel, _ := computeFinOpsSelection(infra, "../../data/prices.json", "", false, false, "")
	wantResources := []string{"orders-db", "staging-worker", "web-server"}
	for _, want := range wantResources {
		found := false
		for _, rec := range sel.Entries {
			if strings.Contains(rec.Resource, want) && rec.EstimatedSavings > 0 {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected a quantified FinOps recommendation for %q among %+v", want, sel.Entries)
		}
	}
}
