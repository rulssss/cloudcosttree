package writeback

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// excludedDirNames are directories copyTree never descends into: build
// caches and VCS metadata, never source this feature has any business
// reading or patching.
var excludedDirNames = map[string]bool{
	".terraform":        true,
	".git":              true,
	".terragrunt-cache": true,
}

func excludedDir(name string) bool {
	return excludedDirNames[name]
}

// excludedFile reports whether name is a generated/deployment artifact
// (state, lock file, plan output) rather than source — copyTree skips these
// even though it copies everything else in the directory tree.
func excludedFile(name string) bool {
	if name == ".terraform.lock.hcl" || name == "tfplan" {
		return true
	}
	return strings.Contains(name, ".tfstate")
}

// prepareOutDir creates outDir if it doesn't exist yet, or refuses if it
// already exists and is non-empty — --write-changes never reuses or
// overwrites directory contents it didn't create itself.
func prepareOutDir(outDir string) error {
	entries, err := os.ReadDir(outDir)
	if err != nil {
		if os.IsNotExist(err) {
			return os.MkdirAll(outDir, 0o755)
		}
		return err
	}
	if len(entries) > 0 {
		return i18n.Errorf("--write-changes output directory %q already exists and is not empty", outDir)
	}
	return nil
}

// copyTree recursively copies src into dst, skipping excludedDir/excludedFile
// entries.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		if d.IsDir() {
			if rel == "." {
				return nil
			}
			if excludedDir(d.Name()) {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if excludedFile(d.Name()) {
			return nil
		}
		return copyFile(path, filepath.Join(dst, rel))
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode())
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}
