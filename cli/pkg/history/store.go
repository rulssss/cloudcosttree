package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// RetentionPeriod is how long a saved snapshot is kept before Save's
// automatic pruning (see pruneExpired) removes it. This is plain disk
// hygiene — the file store otherwise has no eviction (see List/Delete) and
// every "history save" call adds one more file forever — not a Free/Roots
// distinction: it applies the same regardless of license tier, since
// history itself isn't a metered/tiered feature. 180 days
// comfortably covers month-over-month cost comparisons while keeping the
// directory from growing without bound for a long-running project.
const RetentionPeriod = 180 * 24 * time.Hour

// baseDir mirrors pkg/policy's GlobalDir (~/.cloudcosttree) — duplicated
// here rather than imported to avoid a cross-package dependency for four
// lines, the same precedent pkg/finops already sets for inferRegion.
func baseDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".cloudcosttree")
}

// Dir is where snapshots are stored: ~/.cloudcosttree/history.
func Dir() string {
	base := baseDir()
	if base == "" {
		return ""
	}
	return filepath.Join(base, "history")
}

// unsafeNameChars matches anything that isn't safe to use verbatim in a
// file name, most importantly path separators and "..": Name comes straight
// from a CLI argument and becomes part of a file path, so it must not be
// usable for path traversal (e.g. "../../etc/passwd").
var unsafeNameChars = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sanitizeName(name string) string {
	name = strings.TrimSpace(name)
	name = unsafeNameChars.ReplaceAllString(name, "-")
	name = strings.Trim(name, ".")
	return name
}

func snapshotPath(name string) (string, error) {
	dir := Dir()
	if dir == "" {
		return "", i18n.Errorf("could not resolve the home directory for the history store")
	}
	safe := sanitizeName(name)
	if safe == "" {
		return "", i18n.Errorf("invalid snapshot name %q", name)
	}
	return filepath.Join(dir, safe+".json"), nil
}

// Save writes snap to disk under its own Name, refusing to overwrite an
// existing snapshot unless force is set (mirrors pkg/policy's Init force
// flag). Returns the path written.
//
// Two concurrent Save calls under the same name (two CI jobs, a script run
// twice) used to both pass a plain os.Stat "does it exist" check before
// either had written anything, then both proceed to os.WriteFile — the
// second silently clobbering the first's snapshot with no error to either
// caller. The !force path below instead opens with O_EXCL, making "check
// and create" one atomic filesystem operation: only one of two racing
// callers can ever win the create, and the loser gets the same clear
// "already exists" error a sequential caller would.
func Save(snap Snapshot, force bool) (string, error) {
	path, err := snapshotPath(snap.Name)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", i18n.Errorf("could not create the history directory: %w", err)
	}

	// sanitizeName collapses every run of unsafe characters to a single "-",
	// so distinct human-given names can alias the same file — "prod/report"
	// and "prod report" both sanitize to "prod-report.json". Whatever is
	// already at path might therefore be a DIFFERENT snapshot the caller
	// has never heard of, not an earlier save of this same one. -force's
	// contract is "yes, overwrite my own earlier save under this name," not
	// "clobber whatever unrelated snapshot happens to occupy this file
	// slot" — so this check runs regardless of force, and force alone never
	// bypasses it.
	if existing, err := os.ReadFile(path); err == nil {
		var existingSnap Snapshot
		if json.Unmarshal(existing, &existingSnap) == nil && strings.TrimSpace(existingSnap.Name) != strings.TrimSpace(snap.Name) {
			return "", i18n.Errorf("snapshot name %q sanitizes to the same file as the existing snapshot %q — rename one so they don't alias each other", snap.Name, existingSnap.Name)
		}
	}

	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return "", i18n.Errorf("could not encode the snapshot: %w", err)
	}

	if !force {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if os.IsExist(err) {
				return "", i18n.Errorf("a snapshot named %q already exists; use -force to overwrite", snap.Name)
			}
			return "", i18n.Errorf("could not write the snapshot: %w", err)
		}
		_, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr != nil {
			os.Remove(path) // don't leave a truncated/partial file behind
			return "", i18n.Errorf("could not write the snapshot: %w", writeErr)
		}
		if closeErr != nil {
			return "", i18n.Errorf("could not write the snapshot: %w", closeErr)
		}
		pruneExpired()
		return path, nil
	}

	// force=true intentionally overwrites, so there's no existence race to
	// close here — but a plain os.WriteFile truncates the destination
	// before writing the new content, which a concurrent Load/List reading
	// that same file mid-write would see as truncated/corrupt JSON. Write
	// to a same-directory temp file first and rename it into place, since
	// rename is atomic on the same filesystem: a concurrent reader either
	// sees the old complete file or the new complete file, never a partial
	// one.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", i18n.Errorf("could not write the snapshot: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", i18n.Errorf("could not write the snapshot: %w", err)
	}
	pruneExpired()
	return path, nil
}

// pruneExpired best-effort deletes every snapshot older than RetentionPeriod,
// called after each successful Save. Failures here (a directory that can't
// be listed, a snapshot that can't be parsed or removed) are swallowed
// rather than surfaced: the save the caller actually asked for already
// succeeded, and a stale snapshot lingering one more run is harmless.
func pruneExpired() {
	dir := Dir()
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	cutoff := time.Now().Add(-RetentionPeriod)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".json")
		snap, err := Load(name)
		if err != nil {
			continue
		}
		if snap.SavedAt.Before(cutoff) {
			_ = Delete(name)
		}
	}
}

// Load reads back a previously saved snapshot by name.
func Load(name string) (Snapshot, error) {
	path, err := snapshotPath(name)
	if err != nil {
		return Snapshot{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Snapshot{}, i18n.Errorf("no snapshot named %q (looked for %s)", name, path)
		}
		return Snapshot{}, i18n.Errorf("could not read snapshot %q: %w", name, err)
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, i18n.Errorf("could not parse snapshot %q: %w", name, err)
	}
	return snap, nil
}

// List returns every saved snapshot, most recently saved first.
func List() ([]Snapshot, error) {
	dir := Dir()
	if dir == "" {
		return nil, i18n.Errorf("could not resolve the home directory for the history store")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, i18n.Errorf("could not read the history directory: %w", err)
	}

	var snaps []Snapshot
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".json")
		snap, err := Load(name)
		if err != nil {
			continue
		}
		snaps = append(snaps, snap)
	}

	sort.Slice(snaps, func(i, j int) bool { return snaps[i].SavedAt.After(snaps[j].SavedAt) })
	return snaps, nil
}

// ExportTo copies a previously saved snapshot to destPath, so it can be
// shared (git, S3, a Slack upload, ...) without a hosted backend. The file
// written is the same JSON shape Save/Load already use, so ImportFrom can
// read it straight back on another machine.
func ExportTo(name, destPath string) (string, error) {
	snap, err := Load(name)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return "", i18n.Errorf("could not encode the snapshot: %w", err)
	}
	if err := os.WriteFile(destPath, data, 0o644); err != nil {
		return "", i18n.Errorf("could not write %s: %w", destPath, err)
	}
	return destPath, nil
}

// ImportFrom reads a snapshot previously written by ExportTo (or copied
// directly from another machine's ~/.cloudcosttree/history) and saves it
// into the local store under its own Name, subject to the same
// force-to-overwrite rule as Save. Returns the name it was saved under.
func ImportFrom(srcPath string, force bool) (string, error) {
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return "", i18n.Errorf("could not read %s: %w", srcPath, err)
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return "", i18n.Errorf("could not parse %s as a snapshot: %w", srcPath, err)
	}
	if strings.TrimSpace(snap.Name) == "" {
		return "", i18n.Errorf("%s has no snapshot name", srcPath)
	}
	if _, err := Save(snap, force); err != nil {
		return "", err
	}
	return snap.Name, nil
}

// Delete removes a saved snapshot by name.
func Delete(name string) error {
	path, err := snapshotPath(name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			return i18n.Errorf("no snapshot named %q", name)
		}
		return i18n.Errorf("could not delete snapshot %q: %w", name, err)
	}
	return nil
}
