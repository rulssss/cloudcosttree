package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

func testCatalog(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	path := filepath.Join("..", "..", "..", "data", "prices.json")
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

func testInfra() model.Infrastructure {
	return model.Infrastructure{
		Name:     "prod",
		Provider: "aws",
		Region:   "us-east-1",
		Resources: []model.Resource{
			{Type: "ec2", Name: "web", InstanceType: "t3.micro", ModulePath: "module.web"},
			{Type: "ebs", Name: "data", VolumeType: "gp3", SizeGB: 100},
		},
	}
}

func TestBuildSnapshot(t *testing.T) {
	catalog := testCatalog(t)
	infra := testInfra()
	breakdown, err := cost.NewCalculator(catalog).Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}

	recs := []finops.Recommendation{{EstimatedSavings: 12.5}, {EstimatedSavings: 0}, {EstimatedSavings: 0}}
	violations := []policy.Violation{{Policy: policy.Policy{Severity: policy.SeverityLow}}}
	snap := BuildSnapshot("v1", "infra.tf", infra, breakdown, recs, violations, "")

	if snap.Name != "v1" {
		t.Errorf("Name = %q, want %q", snap.Name, "v1")
	}
	if snap.TotalMonthly != breakdown.Monthly {
		t.Errorf("TotalMonthly = %v, want %v", snap.TotalMonthly, breakdown.Monthly)
	}
	if snap.ResourceCount != 2 {
		t.Errorf("ResourceCount = %d, want 2", snap.ResourceCount)
	}
	if snap.ByType["ec2"] <= 0 {
		t.Errorf("ByType[ec2] = %v, want > 0", snap.ByType["ec2"])
	}
	if snap.ByModule["module.web"] <= 0 {
		t.Errorf("ByModule[module.web] = %v, want > 0", snap.ByModule["module.web"])
	}
	if snap.PotentialSavings != 12.5 || snap.RecommendationCount != 3 || snap.PolicyViolations != 1 {
		t.Errorf("finops/policy fields not passed through: %+v", snap)
	}
	if snap.ScoreNumeric <= 0 || snap.ScoreNumeric >= 100 || snap.ScoreGrade == "" {
		t.Errorf("expected a computed score reflecting the recs/violations above, got %d/%s", snap.ScoreNumeric, snap.ScoreGrade)
	}
	if len(snap.Resources) != 2 {
		t.Fatalf("len(Resources) = %d, want 2", len(snap.Resources))
	}
}

// TestBuildSnapshotDisambiguatesDuplicateNamedResources is
// disambiguateDuplicatePaths' own regression. A Terraform count/for_each
// block backs several resources with the identical declared Name (the
// "[N]" index is already stripped before it reaches model.Resource — see
// resourcePath's doc comment), so without disambiguation both instances
// below would produce the exact same "module.web/web" Path and Compare's
// Path-keyed map (diffResources) would silently keep only the last one,
// losing the other's own before/after cost movement entirely.
func TestBuildSnapshotDisambiguatesDuplicateNamedResources(t *testing.T) {
	catalog := testCatalog(t)
	infra := model.Infrastructure{
		Name: "prod", Provider: "aws", Region: "us-east-1",
		Resources: []model.Resource{
			{Type: "ec2", Name: "web", InstanceType: "t3.micro", ModulePath: "module.web"},
			{Type: "ec2", Name: "web", InstanceType: "m5.large", ModulePath: "module.web"},
		},
	}
	breakdown, err := cost.NewCalculator(catalog).Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	snap := BuildSnapshot("v1", "infra.tf", infra, breakdown, nil, nil, "")

	if len(snap.Resources) != 2 {
		t.Fatalf("len(Resources) = %d, want 2", len(snap.Resources))
	}
	paths := map[string]ResourceCost{}
	for _, r := range snap.Resources {
		paths[r.Path] = r
	}
	if len(paths) != 2 {
		t.Fatalf("expected 2 distinct Paths, got %d: %+v", len(paths), snap.Resources)
	}
	first, ok := paths["module.web/web#1"]
	if !ok {
		t.Fatalf("expected a %q entry, got Paths: %v", "module.web/web#1", pathKeys(snap.Resources))
	}
	second, ok := paths["module.web/web#2"]
	if !ok {
		t.Fatalf("expected a %q entry, got Paths: %v", "module.web/web#2", pathKeys(snap.Resources))
	}
	if first.InstanceType != "t3.micro" || second.InstanceType != "m5.large" {
		t.Errorf("expected #1/#2 in encounter order, got #1=%s #2=%s", first.InstanceType, second.InstanceType)
	}
	if first.Monthly == second.Monthly {
		t.Fatalf("test fixture invalid: t3.micro and m5.large must price differently for this test to be meaningful")
	}
}

// TestBuildSnapshotLeavesNonDuplicatePathsUnchanged confirms
// disambiguateDuplicatePaths only touches genuinely colliding resources —
// a snapshot with no duplicate-named resources must produce byte-identical
// Paths to what resourcePath alone would, so old saved snapshots stay
// comparable against freshly-built ones in the (overwhelmingly common)
// no-collision case.
func TestBuildSnapshotLeavesNonDuplicatePathsUnchanged(t *testing.T) {
	catalog := testCatalog(t)
	infra := testInfra()
	breakdown, err := cost.NewCalculator(catalog).Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	snap := BuildSnapshot("v1", "infra.tf", infra, breakdown, nil, nil, "")

	for _, r := range snap.Resources {
		if strings.Contains(r.Path, "#") {
			t.Errorf("Path %q should be untouched (no duplicates in this fixture), but contains a disambiguation suffix", r.Path)
		}
	}
}

func pathKeys(resources []ResourceCost) []string {
	out := make([]string, len(resources))
	for i, r := range resources {
		out[i] = r.Path
	}
	return out
}

func TestStoreSaveLoadListDelete(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	catalog := testCatalog(t)
	infra := testInfra()
	breakdown, err := cost.NewCalculator(catalog).Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	snap := BuildSnapshot("baseline", "infra.tf", infra, breakdown, nil, nil, "")

	path, err := Save(snap, false)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if path == "" {
		t.Fatal("Save returned an empty path")
	}

	if _, err := Save(snap, false); err == nil {
		t.Error("expected Save without -force to reject an existing snapshot")
	}
	if _, err := Save(snap, true); err != nil {
		t.Errorf("Save with force = %v, want nil", err)
	}

	loaded, err := Load("baseline")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.TotalMonthly != snap.TotalMonthly {
		t.Errorf("Load round-trip TotalMonthly = %v, want %v", loaded.TotalMonthly, snap.TotalMonthly)
	}

	snap2 := BuildSnapshot("second", "infra.tf", infra, breakdown, nil, nil, "")
	if _, err := Save(snap2, false); err != nil {
		t.Fatalf("Save second: %v", err)
	}

	list, err := List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("len(List()) = %d, want 2", len(list))
	}

	if err := Delete("second"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	list, err = List()
	if err != nil {
		t.Fatalf("List after delete: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("len(List()) after delete = %d, want 1", len(list))
	}

	if err := Delete("does-not-exist"); err == nil {
		t.Error("expected Delete of a missing snapshot to error")
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	catalog := testCatalog(t)
	infra := testInfra()
	breakdown, err := cost.NewCalculator(catalog).Estimate(infra)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	snap := BuildSnapshot("baseline", "infra.tf", infra, breakdown, nil, nil, "")
	if _, err := Save(snap, false); err != nil {
		t.Fatalf("Save: %v", err)
	}

	destPath := filepath.Join(t.TempDir(), "baseline-export.json")
	if _, err := ExportTo("baseline", destPath); err != nil {
		t.Fatalf("ExportTo: %v", err)
	}
	if _, err := os.Stat(destPath); err != nil {
		t.Fatalf("exported file not written: %v", err)
	}

	// Importing into the same store without -force must fail — it's the
	// same name collision Save already guards against.
	if _, err := ImportFrom(destPath, false); err == nil {
		t.Error("expected ImportFrom without -force to reject an existing snapshot name")
	}
	if _, err := ImportFrom(destPath, true); err != nil {
		t.Fatalf("ImportFrom with force: %v", err)
	}

	// A fresh store (different HOME) should accept the exported file with
	// no -force needed, since there's nothing to collide with there.
	t.Setenv("HOME", t.TempDir())
	name, err := ImportFrom(destPath, false)
	if err != nil {
		t.Fatalf("ImportFrom into fresh store: %v", err)
	}
	if name != "baseline" {
		t.Errorf("ImportFrom name = %q, want %q", name, "baseline")
	}
	loaded, err := Load("baseline")
	if err != nil {
		t.Fatalf("Load after import: %v", err)
	}
	if loaded.TotalMonthly != snap.TotalMonthly {
		t.Errorf("imported TotalMonthly = %v, want %v", loaded.TotalMonthly, snap.TotalMonthly)
	}

	if _, err := ImportFrom(filepath.Join(t.TempDir(), "does-not-exist.json"), false); err == nil {
		t.Error("expected ImportFrom of a missing file to error")
	}
}

func TestSaveObeysRetentionPeriod(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	old := Snapshot{Name: "old", SavedAt: time.Now().Add(-RetentionPeriod - 24*time.Hour)}
	if _, err := Save(old, false); err != nil {
		t.Fatalf("Save(old): %v", err)
	}
	fresh := Snapshot{Name: "fresh", SavedAt: time.Now()}
	if _, err := Save(fresh, false); err != nil {
		t.Fatalf("Save(fresh): %v", err)
	}

	list, err := List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].Name != "fresh" {
		t.Fatalf("List() = %+v, want only %q (older-than-RetentionPeriod snapshot should be auto-pruned)", list, "fresh")
	}
}

// TestSaveRefusesToAliasADifferentlyNamedSnapshot is the sanitizeName
// collision regression: distinct human-given names ("prod/report" and
// "prod report") both sanitize to the same "prod-report.json" file. Saving
// the second used to silently overwrite the first's entire snapshot — even
// with -force, whose contract should be "overwrite MY earlier save under
// this name," not "clobber whatever unrelated snapshot happens to occupy
// this file slot."
func TestSaveRefusesToAliasADifferentlyNamedSnapshot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	first := Snapshot{Name: "prod/report", TotalMonthly: 100, SavedAt: time.Now()}
	if _, err := Save(first, false); err != nil {
		t.Fatalf("Save(first): %v", err)
	}

	second := Snapshot{Name: "prod report", TotalMonthly: 200, SavedAt: time.Now()}
	if _, err := Save(second, false); err == nil {
		t.Error("expected Save to refuse a name that sanitizes to an existing, differently-named snapshot's file")
	}
	// The whole point: -force must NOT bypass this, unlike a normal
	// same-name overwrite.
	if _, err := Save(second, true); err == nil {
		t.Error("expected Save(force=true) to still refuse aliasing a different snapshot's file")
	}

	// The original snapshot must survive untouched.
	loaded, err := Load("prod/report")
	if err != nil {
		t.Fatalf("Load(prod/report): %v", err)
	}
	if loaded.TotalMonthly != 100 {
		t.Errorf("original snapshot was overwritten: TotalMonthly = %v, want 100", loaded.TotalMonthly)
	}
}

// TestSaveAtomicUnderConcurrentWrites is Save's O_EXCL regression: two
// concurrent non-force Saves under the same name used to race a plain
// os.Stat-then-os.WriteFile check, letting the second silently clobber the
// first with no error to either caller. Exactly one of N concurrent callers
// must win; every other must get the "already exists" error — deterministic
// regardless of goroutine scheduling, since O_CREATE|O_EXCL is one atomic
// filesystem operation.
func TestSaveAtomicUnderConcurrentWrites(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	snap := Snapshot{Name: "race-test", TotalMonthly: 10, SavedAt: time.Now()}
	const n = 20
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = Save(snap, false)
		}(i)
	}
	wg.Wait()

	succeeded := 0
	for _, err := range errs {
		if err == nil {
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Errorf("expected exactly 1 of %d concurrent non-force Saves under the same name to succeed, got %d", n, succeeded)
	}
}

func TestSanitizeNameRejectsPathTraversal(t *testing.T) {
	// The security property that matters: the sanitized name can never
	// contain a path separator, so it can never be interpreted as more than
	// one path component (i.e. it can't escape the history directory).
	cases := []string{"../../etc/passwd", "a/b", "a\\b", "../secret"}
	for _, in := range cases {
		got := sanitizeName(in)
		if strings.ContainsAny(got, `/\`) {
			t.Errorf("sanitizeName(%q) = %q, contains a path separator", in, got)
		}
	}

	// A name that's nothing but "." characters (e.g. "..") must sanitize to
	// empty, which snapshotPath rejects outright rather than silently
	// writing to some unintended location.
	if _, err := snapshotPath(".."); err == nil {
		t.Error("expected snapshotPath(\"..\") to error")
	}
}

func TestCompare(t *testing.T) {
	a := Snapshot{
		TotalMonthly: 100,
		ByType:       map[string]float64{"ec2": 60, "ebs": 40},
		Resources: []ResourceCost{
			{Path: "web", Type: "ec2", Monthly: 60},
			{Path: "data", Type: "ebs", Monthly: 40},
		},
	}
	b := Snapshot{
		TotalMonthly: 150,
		ByType:       map[string]float64{"ec2": 90, "ebs": 40, "rds": 20},
		Resources: []ResourceCost{
			{Path: "web", Type: "ec2", Monthly: 90},
			{Path: "data", Type: "ebs", Monthly: 40},
			{Path: "db", Type: "rds", Monthly: 20},
		},
	}

	result := Compare(a, b)
	if result.TotalDelta != 50 {
		t.Errorf("TotalDelta = %v, want 50", result.TotalDelta)
	}
	if result.TotalDeltaPct != 50 {
		t.Errorf("TotalDeltaPct = %v, want 50", result.TotalDeltaPct)
	}
	if len(result.Added) != 1 || result.Added[0].Path != "db" {
		t.Errorf("Added = %+v, want one entry for %q", result.Added, "db")
	}
	if len(result.Changed) != 1 || result.Changed[0].Path != "web" || result.Changed[0].Delta != 30 {
		t.Errorf("Changed = %+v, want one entry for %q with delta 30", result.Changed, "web")
	}
	if len(result.Removed) != 0 {
		t.Errorf("Removed = %+v, want none", result.Removed)
	}
}

func TestCauseForChange(t *testing.T) {
	cases := []struct {
		name           string
		after, before  ResourceCost
		catalogChanged bool
		want           string
	}{
		{
			name:           "instance type differs -> config",
			after:          ResourceCost{InstanceType: "m5.xlarge"},
			before:         ResourceCost{InstanceType: "m5.large"},
			catalogChanged: false,
			want:           "config",
		},
		{
			name:           "same instance type, catalog changed -> price",
			after:          ResourceCost{InstanceType: "m5.large"},
			before:         ResourceCost{InstanceType: "m5.large"},
			catalogChanged: true,
			want:           "price",
		},
		{
			name:           "same instance type, catalog unchanged -> unknown (undiffed cause, e.g. size_gb)",
			after:          ResourceCost{InstanceType: "m5.large"},
			before:         ResourceCost{InstanceType: "m5.large"},
			catalogChanged: false,
			want:           "unknown",
		},
		{
			name:           "after InstanceType empty (predates the field) -> unknown, never config",
			after:          ResourceCost{InstanceType: ""},
			before:         ResourceCost{InstanceType: "m5.large"},
			catalogChanged: true,
			want:           "unknown",
		},
		{
			name:           "before InstanceType empty (predates the field) -> unknown, never config",
			after:          ResourceCost{InstanceType: "m5.large"},
			before:         ResourceCost{InstanceType: ""},
			catalogChanged: true,
			want:           "unknown",
		},
		{
			name:           "both InstanceType empty -> unknown, not a false 'same type' match",
			after:          ResourceCost{InstanceType: ""},
			before:         ResourceCost{InstanceType: ""},
			catalogChanged: true,
			want:           "unknown",
		},
		{
			// Regression: an RDS/EBS resource resized without changing
			// InstanceType/class, with the catalog also refreshed in the
			// same window, used to be confidently (and wrongly) attributed
			// to "price" — the size change was the real cause, and
			// InstanceType alone couldn't see it.
			name:           "same instance type, size_gb differs, catalog changed -> config, not price",
			after:          ResourceCost{InstanceType: "db.m5.large", SizeGB: 200},
			before:         ResourceCost{InstanceType: "db.m5.large", SizeGB: 100},
			catalogChanged: true,
			want:           "config",
		},
		{
			name:           "same instance type and size_gb, catalog changed -> price",
			after:          ResourceCost{InstanceType: "db.m5.large", SizeGB: 100},
			before:         ResourceCost{InstanceType: "db.m5.large", SizeGB: 100},
			catalogChanged: true,
			want:           "price",
		},
		{
			// A zero SizeGB on either side means "not tracked" (predates
			// this field, or this resource type has none) — must not be
			// treated as a false "0 == 0 unchanged" match the way InstanceType's
			// own empty-string guard already avoids.
			name:           "zero size_gb on one side (untracked) -> falls back to price, not a false config match",
			after:          ResourceCost{InstanceType: "db.m5.large", SizeGB: 0},
			before:         ResourceCost{InstanceType: "db.m5.large", SizeGB: 100},
			catalogChanged: true,
			want:           "price",
		},
		{
			// lambda_function/sqs/etc. never carry InstanceType, so this is
			// the normal shape for a usage-billed resource: no config
			// fingerprint at all, real consumption moved well past the
			// noise threshold.
			name:           "no instance type, monthly usage quantity doubles, catalog unchanged -> usage",
			after:          ResourceCost{MonthlyUsageQuantity: 200000},
			before:         ResourceCost{MonthlyUsageQuantity: 100000},
			catalogChanged: false,
			want:           "usage",
		},
		{
			name:           "no instance type, lambda avg duration jumps, catalog unchanged -> usage",
			after:          ResourceCost{LambdaAvgDurationMs: 800},
			before:         ResourceCost{LambdaAvgDurationMs: 200},
			catalogChanged: false,
			want:           "usage",
		},
		{
			// Config and price still take priority over usage even when a
			// usage fingerprint is present and genuinely moved.
			name:           "usage signal present but catalog also changed -> price wins over usage",
			after:          ResourceCost{MonthlyUsageQuantity: 200000},
			before:         ResourceCost{MonthlyUsageQuantity: 100000},
			catalogChanged: true,
			want:           "price",
		},
		{
			// A sub-threshold wobble (CloudWatch jitter, unit-conversion
			// float noise) must not be confidently mislabeled "usage" —
			// falls back to unknown like any other undiffed cause.
			name:           "monthly usage quantity moves under the noise threshold -> unknown",
			after:          ResourceCost{MonthlyUsageQuantity: 100100},
			before:         ResourceCost{MonthlyUsageQuantity: 100000},
			catalogChanged: false,
			want:           "unknown",
		},
		{
			// Zero means "no --usage override," a legitimate steady state —
			// not a confirmed-zero reading. A 0-to-nonzero transition must
			// not be treated as a proven usage change, mirroring how
			// InstanceType/SizeGB's own zero/empty guards already refuse to
			// guess from partial data.
			name:           "monthly usage quantity zero on one side (no override) -> unknown, not a false usage match",
			after:          ResourceCost{MonthlyUsageQuantity: 100000},
			before:         ResourceCost{MonthlyUsageQuantity: 0},
			catalogChanged: false,
			want:           "unknown",
		},
		{
			// Same resource type as the "both InstanceType empty" case
			// above, but now with no usage signal either (both fields
			// zero) — still nothing to go on, still unknown.
			name:           "no instance type, no usage signal, catalog unchanged -> unknown",
			after:          ResourceCost{},
			before:         ResourceCost{},
			catalogChanged: false,
			want:           "unknown",
		},
		{
			// Real measured variance on both sides makes this MORE
			// sensitive than the flat 0.5% fallback, not less: a 0.3%
			// relative move (300/100000) would fall under the flat
			// threshold and read as "unknown," but this resource's own
			// measured day-to-day spread is tight (StdDev=50 on each
			// side, combined ~70.7) — a 300-unit move is genuinely
			// outside that, so it's correctly called "usage" instead of
			// silently missed.
			name: "small relative move but outside real measured variance -> usage (measured threshold catches it)",
			after: ResourceCost{
				MonthlyUsageQuantity: 100000, MonthlyUsageQuantityStdDev: 50,
			},
			before: ResourceCost{
				MonthlyUsageQuantity: 99700, MonthlyUsageQuantityStdDev: 50,
			},
			catalogChanged: false,
			want:           "usage",
		},
		{
			// The flip side: a 1% relative move (1000/100000) would clear
			// the flat 0.5% fallback threshold and read as "usage," but
			// this resource's own measured variance is genuinely wide
			// (StdDev=2000 on each side, combined ~2828.4) — a 1000-unit
			// move is well within that normal spread, so the measured
			// threshold correctly suppresses the false positive the flat
			// one would have produced.
			name: "large relative move but within real measured variance -> unknown (measured threshold suppresses false positive)",
			after: ResourceCost{
				MonthlyUsageQuantity: 100000, MonthlyUsageQuantityStdDev: 2000,
			},
			before: ResourceCost{
				MonthlyUsageQuantity: 99000, MonthlyUsageQuantityStdDev: 2000,
			},
			catalogChanged: false,
			want:           "unknown",
		},
		{
			// Only one side has real measured variance (e.g. comparing an
			// older snapshot, saved before --with-usage's daily-period
			// change, against a newer one) — must fall back to the flat
			// threshold rather than silently using just one side's
			// number, or crashing. 1% move clears the flat threshold.
			name: "stddev present on only one side -> falls back to the flat threshold",
			after: ResourceCost{
				MonthlyUsageQuantity: 100000, MonthlyUsageQuantityStdDev: 2000,
			},
			before: ResourceCost{
				MonthlyUsageQuantity: 99000, MonthlyUsageQuantityStdDev: 0,
			},
			catalogChanged: false,
			want:           "usage",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := causeForChange(tc.after, tc.before, tc.catalogChanged); got != tc.want {
				t.Errorf("causeForChange(%+v, %+v, %v) = %q, want %q", tc.after, tc.before, tc.catalogChanged, got, tc.want)
			}
		})
	}
}

func TestCompareResultCatalogChanged(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{"both set and different -> true", "2026-07-01T00:00:00Z", "2026-07-31T00:00:00Z", true},
		{"both set and identical -> false", "2026-07-01T00:00:00Z", "2026-07-01T00:00:00Z", false},
		{"a empty (predates the field) -> false, not a false positive", "", "2026-07-31T00:00:00Z", false},
		{"b empty (predates the field) -> false, not a false positive", "2026-07-01T00:00:00Z", "", false},
		{"both empty -> false", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := Snapshot{CatalogLastUpdated: tc.a, TotalMonthly: 100}
			b := Snapshot{CatalogLastUpdated: tc.b, TotalMonthly: 100}
			result := Compare(a, b)
			if result.CatalogChanged != tc.want {
				t.Errorf("CatalogChanged = %v, want %v", result.CatalogChanged, tc.want)
			}
		})
	}
}

// TestCompareOldSnapshotDegradesToUnknown is the critical backward-
// compatibility case: a snapshot saved before InstanceType/
// CatalogLastUpdated existed unmarshals those fields to "" (Go's JSON zero
// value), and Compare must never mistake that for "confirmed unchanged" —
// every Changed resource's Cause must come back "unknown", not a guessed
// "price" or "config".
func TestCompareOldSnapshotDegradesToUnknown(t *testing.T) {
	oldSnapshotJSON := `{
		"name": "old",
		"total_monthly": 100,
		"resources": [{"path": "web", "type": "ec2", "monthly": 60}]
	}`
	var oldSnap Snapshot
	if err := json.Unmarshal([]byte(oldSnapshotJSON), &oldSnap); err != nil {
		t.Fatalf("Unmarshal old-shape snapshot: %v", err)
	}
	if oldSnap.CatalogLastUpdated != "" {
		t.Fatalf("expected CatalogLastUpdated to unmarshal empty, got %q", oldSnap.CatalogLastUpdated)
	}
	if len(oldSnap.Resources) != 1 || oldSnap.Resources[0].InstanceType != "" {
		t.Fatalf("expected Resources[0].InstanceType to unmarshal empty, got %+v", oldSnap.Resources)
	}

	newSnap := Snapshot{
		CatalogLastUpdated: "2026-07-31T00:00:00Z",
		TotalMonthly:       150,
		Resources: []ResourceCost{
			{Path: "web", Type: "ec2", Monthly: 90, InstanceType: "m5.large"},
		},
	}

	result := Compare(oldSnap, newSnap)
	if result.CatalogChanged {
		t.Error("CatalogChanged = true, want false (old snapshot has no CatalogLastUpdated to compare against)")
	}
	if len(result.Changed) != 1 {
		t.Fatalf("len(Changed) = %d, want 1", len(result.Changed))
	}
	if got := result.Changed[0].Cause; got != "unknown" {
		t.Errorf("Cause = %q, want %q (must never guess against an old snapshot missing InstanceType)", got, "unknown")
	}
}
