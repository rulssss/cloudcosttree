package cost

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// defaultPathFixture isolates DefaultPricesPath: an empty cwd (no
// data/prices.json), a temp HOME, and an executable in its own temp dir.
// It returns the bundled and home catalog paths (neither written yet).
func defaultPathFixture(t *testing.T) (bundled, home string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	exeDir := t.TempDir()
	orig := executablePath
	executablePath = func() (string, error) { return filepath.Join(exeDir, "cloudcosttree"), nil }
	t.Cleanup(func() { executablePath = orig })
	return filepath.Join(exeDir, "data", "prices.json"), filepath.Join(homeDir, ".cloudcosttree", "prices.json")
}

// writeMetaCatalog writes a catalog whose metadata is first, the way
// WriteCatalogFile lays it out, followed by a price table.
func writeMetaCatalog(t *testing.T, path, metadata string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"metadata":%s,"ec2_hourly":{"t3.micro":0.0104}}`, metadata)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultPricesPathNewestOfBundledAndHome(t *testing.T) {
	const (
		dec20 = `{"last_updated":"2026-12-20T11:36:04Z"}`
		dec22 = `{"last_updated":"2026-12-22T04:05:14Z"}`
	)
	cases := []struct {
		name          string
		bundled, home string // metadata JSON, "" = file absent, "!" = not JSON
		want          string // "bundled" or "home"
	}{
		{"only bundled", dec20, "", "bundled"},
		{"only home", "", dec20, "home"},
		{"neither: home, for the first download", "", "", "home"},
		{"home newer (apt: refreshed into the home dir)", dec20, dec22, "home"},
		{"bundled newer (a package upgrade after an old home copy)", dec22, dec20, "bundled"},
		{"tie keeps bundled", dec22, dec22, "bundled"},
		{"home unreadable keeps bundled", dec20, "!", "bundled"},
		{"bundled unreadable, home readable", "!", dec20, "home"},
		{"legacy updated-only home, newer", dec20, `{"updated":"2026-12-21"}`, "home"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bundled, home := defaultPathFixture(t)
			for path, meta := range map[string]string{bundled: c.bundled, home: c.home} {
				switch meta {
				case "":
				case "!":
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
						t.Fatal(err)
					}
				default:
					writeMetaCatalog(t, path, meta)
				}
			}
			want := map[string]string{"bundled": bundled, "home": home}[c.want]
			if got := DefaultPricesPath(); got != want {
				t.Fatalf("DefaultPricesPath() = %q, want the %s catalog %q", got, c.want, want)
			}
		})
	}
}

// The cwd's data/prices.json still wins over both (dev checkouts, CI).
func TestDefaultPricesPathCwdBeatsNewerHome(t *testing.T) {
	bundled, home := defaultPathFixture(t)
	writeMetaCatalog(t, bundled, `{"last_updated":"2026-12-22T04:05:14Z"}`)
	writeMetaCatalog(t, home, `{"last_updated":"2026-12-30T00:00:00Z"}`)
	writeMetaCatalog(t, cwdPricesPath, `{"last_updated":"2026-12-01T00:00:00Z"}`)
	if got := DefaultPricesPath(); got != cwdPricesPath {
		t.Fatalf("DefaultPricesPath() = %q, want %q", got, cwdPricesPath)
	}
}

// catalogUpdatedAt reads the marker without decoding the price tables: a
// broken table after the metadata doesn't matter.
func TestCatalogUpdatedAtStopsAtMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(`{"metadata":{"last_updated":"2026-12-22T04:05:14Z"},"ec2_hourly":{BROKEN`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := catalogUpdatedAt(path)
	if err != nil {
		t.Fatalf("catalogUpdatedAt: %v", err)
	}
	if got.Format("2006-01-02T15:04:05Z07:00") != "2026-12-22T04:05:14Z" {
		t.Fatalf("catalogUpdatedAt = %v", got)
	}

	// Metadata after another key is still found.
	if err := os.WriteFile(path, []byte(`{"ec2_hourly":{"t3.micro":0.0104},"metadata":{"updated":"2026-12-20"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := catalogUpdatedAt(path); err != nil || got.Format("2006-01-02") != "2026-12-20" {
		t.Fatalf("catalogUpdatedAt (metadata second) = %v, %v", got, err)
	}

	if err := os.WriteFile(path, []byte(`{"ec2_hourly":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogUpdatedAt(path); err == nil || !strings.Contains(err.Error(), "no metadata") {
		t.Fatalf("catalogUpdatedAt (no metadata) err = %v", err)
	}
	if _, err := catalogUpdatedAt(filepath.Join(t.TempDir(), "missing.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("catalogUpdatedAt (missing) err = %v", err)
	}
}
