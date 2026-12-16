// Package tfsource knows which files in a directory are Terraform/OpenTofu
// configuration source, so every scanner (plan routing, the static
// Terragrunt/IAM/writeback scans, the org report) agrees.
//
// OpenTofu (1.8+) also reads "*.tofu" files, and when "x.tofu" and "x.tf"
// sit in the same directory it reads only "x.tofu": the ".tf" twin is
// there for Terraform, not for OpenTofu. Terraform itself ignores ".tofu"
// files. The same rule applies to the JSON forms ("x.tofu.json" over
// "x.tf.json"), but no scanner here reads the JSON forms, so they are left
// out.
package tfsource

import (
	"os"
	"path/filepath"
	"strings"
)

// TofuExt is OpenTofu's own configuration file extension.
const TofuExt = ".tofu"

// IsSourceFile reports whether name (a base name or a path) is a ".tf"
// (any case, as this CLI always matched it) or ".tofu" configuration file.
func IsSourceFile(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".tf") || IsTofuFile(name)
}

// IsTofuFile reports whether name is a ".tofu" file. The match is exact,
// as in OpenTofu itself: "main.TOFU" is not configuration, and counting it
// would pick tofu (or demand it) for a folder tofu reads no differently.
func IsTofuFile(name string) bool {
	return filepath.Ext(name) == TofuExt
}

// Shadowed reports whether path is a ".tf" file that OpenTofu ignores
// because a ".tofu" file with the same base name sits next to it.
func Shadowed(path string) bool {
	if !strings.EqualFold(filepath.Ext(path), ".tf") {
		return false
	}
	return fileExactlyExists(strings.TrimSuffix(path, filepath.Ext(path)) + TofuExt)
}

// fileExactlyExists reports whether path is a regular file under exactly
// that name. os.Stat alone would also match "Main.tofu" for "main.tofu" on
// a case-insensitive disk (macOS, Windows), but OpenTofu pairs twins by
// their exact names.
func fileExactlyExists(path string) bool {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return false
	}
	base := filepath.Base(path)
	for _, e := range entries {
		if e.Name() == base {
			return !e.IsDir()
		}
	}
	return false
}

// Read reports whether a scanner should read path as configuration: it is
// a ".tf" or ".tofu" file and no ".tofu" twin shadows it.
func Read(path string) bool {
	return IsSourceFile(path) && !Shadowed(path)
}

// DirHasSource reports whether dir directly holds at least one ".tf" or
// ".tofu" file (subdirectories are not checked).
func DirHasSource(dir string) bool {
	return dirHas(dir, IsSourceFile)
}

// DirHasTofu reports whether dir directly holds at least one ".tofu" file.
func DirHasTofu(dir string) bool {
	return dirHas(dir, IsTofuFile)
}

func dirHas(dir string, match func(string) bool) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && match(e.Name()) {
			return true
		}
	}
	return false
}
