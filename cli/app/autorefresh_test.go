package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/pricing"
)

const staleRefreshMsg = "✓ Prices refreshed automatically (it had been more than 15 days since the last update)."

// staleAge is past the 15-day rule, so autoRefreshPriceCatalogIfStale
// refreshes a catalog this old.
const staleAge = 16 * 24 * time.Hour

// writeCatalogMeta writes a catalog file that has only the metadata
// autoRefreshPriceCatalogIfStale reads.
func writeCatalogMeta(t *testing.T, path string, lastUpdated time.Time) {
	t.Helper()
	body := fmt.Sprintf(`{"metadata":{"last_updated":%q},"ec2_hourly":{"t3.micro":0.0104}}`, lastUpdated.UTC().Format(time.RFC3339))
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeUpdater replaces publishedCatalogUpdater for one test and counts calls.
func fakeUpdater(t *testing.T, err error) *int {
	t.Helper()
	calls := 0
	orig := publishedCatalogUpdater
	publishedCatalogUpdater = func(context.Context, string, string) (cost.PriceCatalogMetadata, error) {
		calls++
		return cost.PriceCatalogMetadata{}, err
	}
	t.Cleanup(func() { publishedCatalogUpdater = orig })
	return &calls
}

func TestAutoRefreshFifteenDayRule(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name        string
		lastUpdated time.Time
		wantCalls   int
		wantMsg     string
	}{
		{"36h old", now.Add(-36 * time.Hour), 0, ""},
		{"14 days old", now.Add(-14 * 24 * time.Hour), 0, ""},
		{"16 days old", now.Add(-staleAge), 1, staleRefreshMsg},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "prices.json")
			writeCatalogMeta(t, path, c.lastUpdated)
			calls := fakeUpdater(t, nil)
			out := captureStderr(t, func() { autoRefreshPriceCatalogIfStale(path) })
			if *calls != c.wantCalls {
				t.Fatalf("updater calls = %d, want %d", *calls, c.wantCalls)
			}
			if c.wantMsg == "" {
				if out != "" {
					t.Fatalf("stderr = %q, want nothing", out)
				}
				return
			}
			if strings.TrimSpace(out) != c.wantMsg {
				t.Fatalf("stderr = %q, want %q", out, c.wantMsg)
			}
		})
	}
}

// The truncated 2026-12-20 catalog (last_updated 2026-12-20T11:36:04Z) no
// longer gets a refresh of its own: like any other catalog, it's refreshed
// only once it's past the 15-day rule. Before 2027-01-04T11:36:04Z this
// checks it's left alone; from then on, that it's refreshed as stale.
func TestAutoRefreshDec20CatalogOnlyByAge(t *testing.T) {
	dec20 := time.Date(2026, 12, 20, 11, 36, 4, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "prices.json")
	writeCatalogMeta(t, path, dec20)
	calls := fakeUpdater(t, nil)
	out := captureStderr(t, func() { autoRefreshPriceCatalogIfStale(path) })
	wantCalls := 0
	if time.Since(dec20) > priceCatalogStaleAfter {
		wantCalls = 1
	}
	if *calls != wantCalls {
		t.Fatalf("updater calls = %d, want %d", *calls, wantCalls)
	}
	if wantCalls == 1 && strings.TrimSpace(out) != staleRefreshMsg {
		t.Fatalf("stderr = %q, want %q", out, staleRefreshMsg)
	}
	if wantCalls == 0 && out != "" {
		t.Fatalf("stderr = %q, want nothing", out)
	}
}

func TestAutoRefreshFirstDownloadUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prices.json")
	calls := fakeUpdater(t, nil)
	out := captureStderr(t, func() { autoRefreshPriceCatalogIfStale(path) })
	if *calls != 1 || !strings.Contains(out, "Downloaded the AWS price catalog") {
		t.Fatalf("calls = %d, stderr = %q; want one first-run download", *calls, out)
	}
}

// A failed refresh of a stale catalog says nothing, leaves the file as it
// was, and is tried again on the next run.
func TestAutoRefreshStaleCatalogNetworkFailure(t *testing.T) {
	now := time.Now()
	path := filepath.Join(t.TempDir(), "prices.json")
	writeCatalogMeta(t, path, now.Add(-staleAge))
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	calls := fakeUpdater(t, errors.New("dial tcp: no route to host"))
	for run := 1; run <= 2; run++ {
		out := captureStderr(t, func() { autoRefreshPriceCatalogIfStale(path) })
		if out != "" {
			t.Fatalf("run %d: stderr = %q, want nothing", run, out)
		}
		if *calls != run {
			t.Fatalf("run %d: updater calls = %d, want %d", run, *calls, run)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("the local catalog changed after a failed refresh")
	}
}

// The real download path end to end: the stale catalog is replaced by the
// served one, and the next run finds nothing to do.
func TestAutoRefreshStaleCatalogRealDownload(t *testing.T) {
	now := time.Now()
	fresh := now.Add(-1 * time.Hour).UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"metadata":{"last_updated":%q},"ec2_hourly":{"t3.micro":0.0104}}`, fresh)
	}))
	defer srv.Close()
	orig := publishedCatalogUpdater
	downloads := 0
	publishedCatalogUpdater = func(ctx context.Context, _ string, out string) (cost.PriceCatalogMetadata, error) {
		downloads++
		return pricing.UpdatePublished(ctx, srv.URL, out)
	}
	t.Cleanup(func() { publishedCatalogUpdater = orig })

	path := filepath.Join(t.TempDir(), "prices.json")
	writeCatalogMeta(t, path, now.Add(-staleAge))
	out := captureStderr(t, func() { autoRefreshPriceCatalogIfStale(path) })
	if strings.TrimSpace(out) != staleRefreshMsg {
		t.Fatalf("stderr = %q, want %q", out, staleRefreshMsg)
	}
	meta, err := cost.LoadMetadata(path)
	if err != nil {
		t.Fatal(err)
	}
	if meta.LastUpdated != fresh {
		t.Fatalf("local last_updated = %q, want %q", meta.LastUpdated, fresh)
	}
	out = captureStderr(t, func() { autoRefreshPriceCatalogIfStale(path) })
	if out != "" || downloads != 1 {
		t.Fatalf("second run: stderr = %q, downloads = %d; want nothing and 1", out, downloads)
	}
}

// servePublished replaces publishedCatalogUpdater with the real
// pricing.UpdatePublished against a local server serving a catalog with
// lastUpdated, and counts the downloads.
func servePublished(t *testing.T, lastUpdated string) *int {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"metadata":{"last_updated":%q},"ec2_hourly":{"t3.micro":0.0104}}`, lastUpdated)
	}))
	t.Cleanup(srv.Close)
	orig := publishedCatalogUpdater
	downloads := 0
	publishedCatalogUpdater = func(ctx context.Context, _ string, out string) (cost.PriceCatalogMetadata, error) {
		downloads++
		return pricing.UpdatePublished(ctx, srv.URL, out)
	}
	t.Cleanup(func() { publishedCatalogUpdater = orig })
	return &downloads
}

func skipIfCantMakeReadOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a directory the test user can't write to")
	}
}

// An explicit -prices file in a directory the user can't write is left as
// it is (a silent failure, retried next run), never redirected.
func TestAutoRefreshReadOnlyExplicitPathNotRedirected(t *testing.T) {
	skipIfCantMakeReadOnly(t)
	now := time.Now()
	t.Setenv("HOME", t.TempDir())
	servePublished(t, now.Add(-1*time.Hour).UTC().Format(time.RFC3339))

	dir := t.TempDir()
	path := filepath.Join(dir, "prices.json")
	writeCatalogMeta(t, path, now.Add(-staleAge))
	before, _ := os.ReadFile(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	var got string
	out := captureStderr(t, func() { got = autoRefreshPriceCatalogIfStale(path) })
	if out != "" || got != path {
		t.Fatalf("stderr = %q, path = %q; want nothing and %q", out, got, path)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("a read-only catalog directory was written to")
	}
	if _, err := os.Stat(cost.HomePricesPath()); err == nil {
		t.Fatal("an explicit path was redirected to the home catalog")
	}
}

// The apt case: the catalog bundled next to the binary sits in a
// root-owned directory (/usr/bin/data). The refresh is saved to
// ~/.cloudcosttree/prices.json, this run uses it, and DefaultPricesPath
// picks it from then on because it's newer. Uses the test binary's own
// directory as the "bundled" location.
func TestAutoRefreshReadOnlyBundledCatalogMovesToHome(t *testing.T) {
	skipIfCantMakeReadOnly(t)
	now := time.Now()
	t.Setenv("HOME", t.TempDir())
	wd, _ := os.Getwd()
	if err := os.Chdir(t.TempDir()); err != nil { // no cwd data/prices.json
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	fresh := now.Add(-1 * time.Hour).UTC().Format(time.RFC3339)
	downloads := servePublished(t, fresh)

	bundled := cost.BundledPricesPath()
	if bundled == "" {
		t.Skip("os.Executable unavailable")
	}
	dataDir := filepath.Dir(bundled)
	if _, err := os.Stat(dataDir); err == nil {
		t.Skipf("%s already exists next to the test binary", dataDir)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Skipf("can't create %s: %v", dataDir, err)
	}
	t.Cleanup(func() { _ = os.Chmod(dataDir, 0o755); _ = os.RemoveAll(dataDir) })
	writeCatalogMeta(t, bundled, now.Add(-staleAge))
	if err := os.Chmod(dataDir, 0o555); err != nil {
		t.Fatal(err)
	}

	if got := cost.DefaultPricesPath(); got != bundled {
		t.Fatalf("before the refresh, DefaultPricesPath() = %q, want the bundled %q", got, bundled)
	}
	var got string
	out := captureStderr(t, func() { got = autoRefreshPriceCatalogIfStale(bundled) })
	home := cost.HomePricesPath()
	if got != home {
		t.Fatalf("returned path = %q, want the home catalog %q", got, home)
	}
	if !strings.Contains(out, staleRefreshMsg) || !strings.Contains(out, "Saved to "+home) {
		t.Fatalf("stderr = %q, want the refresh line and where it was saved", out)
	}
	meta, err := cost.LoadMetadata(home)
	if err != nil || meta.LastUpdated != fresh {
		t.Fatalf("home catalog last_updated = %q (%v), want %q", meta.LastUpdated, err, fresh)
	}
	if *downloads != 1 {
		t.Fatalf("downloads = %d, want 1 (straight to the home catalog)", *downloads)
	}
	// Next run: DefaultPricesPath picks the newer home copy, and nothing
	// is refreshed again.
	if got := cost.DefaultPricesPath(); got != home {
		t.Fatalf("after the refresh, DefaultPricesPath() = %q, want %q", got, home)
	}
	out = captureStderr(t, func() { got = autoRefreshPriceCatalogIfStale(home) })
	if out != "" || got != home || *downloads != 1 {
		t.Fatalf("second run: stderr = %q, path = %q, downloads = %d", out, got, *downloads)
	}
}
