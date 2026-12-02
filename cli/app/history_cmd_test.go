package app

import (
	"testing"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/history"
)

func TestDriftExceedsThresholdPct(t *testing.T) {
	result := history.CompareResult{TotalBefore: 100, TotalAfter: 130, TotalDelta: 30, TotalDeltaPct: 30}

	if blocking, _ := driftExceedsThreshold(result, 20, 0); !blocking {
		t.Error("expected a 30% increase to exceed a 20% threshold")
	}
	if blocking, _ := driftExceedsThreshold(result, 50, 0); blocking {
		t.Error("expected a 30% increase to stay under a 50% threshold")
	}
	if blocking, _ := driftExceedsThreshold(result, 0, 0); blocking {
		t.Error("expected a 0 (disabled) threshold to never block")
	}
}

func TestDriftExceedsThresholdAbs(t *testing.T) {
	result := history.CompareResult{TotalBefore: 100, TotalAfter: 250, TotalDelta: 150, TotalDeltaPct: 150}

	if blocking, reason := driftExceedsThreshold(result, 0, 100); !blocking {
		t.Error("expected a $150 increase to exceed a $100 threshold")
	} else if reason == "" {
		t.Error("expected a non-empty reason string")
	}
	if blocking, _ := driftExceedsThreshold(result, 0, 200); blocking {
		t.Error("expected a $150 increase to stay under a $200 threshold")
	}
}

func TestDriftExceedsThresholdIgnoresDecrease(t *testing.T) {
	result := history.CompareResult{TotalBefore: 100, TotalAfter: 40, TotalDelta: -60, TotalDeltaPct: -60}

	if blocking, _ := driftExceedsThreshold(result, 10, 0); blocking {
		t.Error("a cost DECREASE must never trip the (increase-only) drift gate")
	}
	if blocking, _ := driftExceedsThreshold(result, 0, 10); blocking {
		t.Error("a cost DECREASE must never trip the (increase-only) drift gate")
	}
}

func TestDriftExceedsThresholdNewStackWithNoBeforeTotal(t *testing.T) {
	// TotalBefore == 0 means TotalDeltaPct is always 0 (see
	// history.Compare) — a brand-new stack showing up with a real dollar
	// cost must still be catchable via the absolute threshold.
	result := history.CompareResult{TotalBefore: 0, TotalAfter: 500, TotalDelta: 500, TotalDeltaPct: 0}

	if blocking, _ := driftExceedsThreshold(result, 10, 0); blocking {
		t.Error("a percent-only threshold can't see a 0-before delta, expected no block")
	}
	if blocking, _ := driftExceedsThreshold(result, 0, 100); !blocking {
		t.Error("expected the absolute threshold to catch the new $500 stack")
	}
}

func TestParseHistoryCompareCLIDriftFlags(t *testing.T) {
	cfg, ok := parseHistoryCompareCLI([]string{"a", "b", "--fail-on-drift-pct", "20", "--fail-on-drift-abs=500"})
	if !ok {
		t.Fatal("parseHistoryCompareCLI returned ok=false")
	}
	if cfg.historyFailOnDriftPct != 20 {
		t.Errorf("historyFailOnDriftPct = %v, want 20", cfg.historyFailOnDriftPct)
	}
	if cfg.historyFailOnDriftAbs != 500 {
		t.Errorf("historyFailOnDriftAbs = %v, want 500", cfg.historyFailOnDriftAbs)
	}
}

func TestParseHistoryCompareCLIWithoutDriftFlags(t *testing.T) {
	cfg, ok := parseHistoryCompareCLI([]string{"a", "b"})
	if !ok {
		t.Fatal("parseHistoryCompareCLI returned ok=false")
	}
	if cfg.historyFailOnDriftPct != 0 || cfg.historyFailOnDriftAbs != 0 {
		t.Errorf("drift thresholds = %v/%v, want 0/0 when not passed", cfg.historyFailOnDriftPct, cfg.historyFailOnDriftAbs)
	}
}

func TestParseHistoryCompareCLIGroupByTagFlag(t *testing.T) {
	cfg, ok := parseHistoryCompareCLI([]string{"a", "b", "--group-by-tag", "team"})
	if !ok {
		t.Fatal("parseHistoryCompareCLI returned ok=false")
	}
	if cfg.historyGroupByTag != "team" {
		t.Errorf("historyGroupByTag = %q, want %q", cfg.historyGroupByTag, "team")
	}

	cfg, ok = parseHistoryCompareCLI([]string{"a", "b", "--group-by-tag=cost-center"})
	if !ok {
		t.Fatal("parseHistoryCompareCLI returned ok=false")
	}
	if cfg.historyGroupByTag != "cost-center" {
		t.Errorf("historyGroupByTag = %q, want %q", cfg.historyGroupByTag, "cost-center")
	}
}

func TestParseHistoryCompareCLIWithoutGroupByTagFlag(t *testing.T) {
	cfg, ok := parseHistoryCompareCLI([]string{"a", "b"})
	if !ok {
		t.Fatal("parseHistoryCompareCLI returned ok=false")
	}
	if cfg.historyGroupByTag != "" {
		t.Errorf("historyGroupByTag = %q, want empty when not passed", cfg.historyGroupByTag)
	}
}

func TestParseHistoryCompareCLIGroupByTagMissingValue(t *testing.T) {
	_, ok := parseHistoryCompareCLI([]string{"a", "b", "--group-by-tag"})
	if ok {
		t.Fatal("parseHistoryCompareCLI returned ok=true, want false for --group-by-tag with no value")
	}
}

func TestParseHistoryTrendCLI(t *testing.T) {
	cfg, ok := parseHistoryTrendCLI([]string{"-last", "5"})
	if !ok {
		t.Fatal("parseHistoryTrendCLI returned ok=false")
	}
	if cfg.historySubcommand != "trend" {
		t.Errorf("historySubcommand = %q, want %q", cfg.historySubcommand, "trend")
	}
	if cfg.historyTrendLimit != 5 {
		t.Errorf("historyTrendLimit = %d, want 5", cfg.historyTrendLimit)
	}
}

func TestParseHistoryTrendCLINoLimit(t *testing.T) {
	cfg, ok := parseHistoryTrendCLI(nil)
	if !ok {
		t.Fatal("parseHistoryTrendCLI returned ok=false")
	}
	if cfg.historyTrendLimit != 0 {
		t.Errorf("historyTrendLimit = %d, want 0 (no limit)", cfg.historyTrendLimit)
	}
}

func TestParseHistoryTrendCLIRejectsNegativeLimit(t *testing.T) {
	if _, ok := parseHistoryTrendCLI([]string{"-last=-1"}); ok {
		t.Error("expected a negative -last to be rejected")
	}
}

func saveTestSnapshot(t *testing.T, name string, savedAt time.Time, total float64) {
	t.Helper()
	snap := history.Snapshot{Name: name, SavedAt: savedAt, TotalMonthly: total}
	if _, err := history.Save(snap, false); err != nil {
		t.Fatalf("history.Save(%q): %v", name, err)
	}
}

func TestResolveHistoryRefLatestAndPrevious(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	now := time.Now().UTC()
	saveTestSnapshot(t, "oldest", now.Add(-2*time.Hour), 100)
	saveTestSnapshot(t, "middle", now.Add(-1*time.Hour), 150)
	saveTestSnapshot(t, "newest", now, 200)

	latest, err := resolveHistoryRef("@latest")
	if err != nil {
		t.Fatalf("resolveHistoryRef(@latest): %v", err)
	}
	if latest.Name != "newest" {
		t.Errorf("@latest resolved to %q, want %q", latest.Name, "newest")
	}

	previous, err := resolveHistoryRef("@previous")
	if err != nil {
		t.Fatalf("resolveHistoryRef(@previous): %v", err)
	}
	if previous.Name != "middle" {
		t.Errorf("@previous resolved to %q, want %q", previous.Name, "middle")
	}

	// A literal name is unaffected by the alias handling.
	byName, err := resolveHistoryRef("oldest")
	if err != nil {
		t.Fatalf("resolveHistoryRef(oldest): %v", err)
	}
	if byName.Name != "oldest" {
		t.Errorf("resolveHistoryRef(oldest) = %q, want %q", byName.Name, "oldest")
	}
}

func TestResolveHistoryRefNotEnoughSnapshots(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if _, err := resolveHistoryRef("@latest"); err == nil {
		t.Error("expected an error resolving @latest with zero saved snapshots")
	}

	saveTestSnapshot(t, "only-one", time.Now().UTC(), 100)

	if _, err := resolveHistoryRef("@previous"); err == nil {
		t.Error("expected an error resolving @previous with only one saved snapshot")
	}
	if _, err := resolveHistoryRef("@latest"); err != nil {
		t.Errorf("resolveHistoryRef(@latest) with one snapshot = %v, want nil", err)
	}
}
