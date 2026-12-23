package parser

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The folder whose plan file this run wrote is the one Terragrunt planned
// in: the unit itself, or one .terragrunt-cache folder next to older ones
// that still hold an earlier plan. Zero or two fresh ones read nothing.
func TestTerragruntPlannedDir(t *testing.T) {
	since := time.Now()
	old := since.Add(-time.Hour)
	write := func(t *testing.T, dir string, mtime time.Time) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, terragruntPlanFile)
		if err := os.WriteFile(p, []byte("plan"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	cache := func(unit string, parts ...string) string {
		return filepath.Join(append([]string{unit, terragruntCacheDir}, parts...)...)
	}

	t.Run("in place", func(t *testing.T) {
		u := t.TempDir()
		write(t, u, since)
		if got := terragruntPlannedDir(terragruntUnit{Dir: u}, since); got != u {
			t.Errorf("got %q, want the unit %q", got, u)
		}
	})
	t.Run("fresh cache folder next to a stale one", func(t *testing.T) {
		u := t.TempDir()
		write(t, cache(u, "aaa", "bbb", "modules", "svc"), old)
		fresh := cache(u, "ccc", "ddd", "modules", "svc")
		write(t, fresh, since.Add(time.Second))
		write(t, filepath.Join(fresh, ".terraform", "x"), since) // never looked into
		if got := terragruntPlannedDir(terragruntUnit{Dir: u}, since); got != fresh {
			t.Errorf("got %q, want %q", got, fresh)
		}
	})
	t.Run("two fresh", func(t *testing.T) {
		u := t.TempDir()
		write(t, cache(u, "aaa", "bbb"), since)
		write(t, cache(u, "ccc", "ddd"), since)
		if got := terragruntPlannedDir(terragruntUnit{Dir: u}, since); got != "" {
			t.Errorf("got %q, want nothing (ambiguous)", got)
		}
	})
	t.Run("only stale", func(t *testing.T) {
		u := t.TempDir()
		write(t, u, old)
		write(t, cache(u, "aaa", "bbb"), old)
		if got := terragruntPlannedDir(terragruntUnit{Dir: u}, since); got != "" {
			t.Errorf("got %q, want nothing", got)
		}
	})
}
