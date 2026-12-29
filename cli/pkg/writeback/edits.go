package writeback

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

// ErrNoSource: the input has no Terraform, Terragrunt or Atmos source to edit
// (a plan JSON, a state, a template, this tool's own schema).
var ErrNoSource = i18n.Errorf("the input isn't Terraform, Terragrunt or Atmos source")

// SourceEdit is one change as a replacement of consecutive lines in one
// source file.
type SourceEdit struct {
	Change int    // index in the changes given
	File   string // the original file, under the input's own path
	Line   int    // first line replaced, from 1
	Old    []string
	New    []string
}

// SourceEdits is what GenerateChangedFiles would write for each change on its
// own, as line replacements in the original files, which it only reads. A
// change is left out unless every one of its flags can be written, all in the
// same file: half of it (a new volume type without its IOPS) isn't the change.
func SourceEdits(inputPath string, changes []tree.TargetChange, original, simulated model.Infrastructure) ([]SourceEdit, error) {
	kind, rootDir, err := detectInputKind(inputPath)
	if err != nil {
		return nil, err
	}
	if kind != kindHCL {
		return nil, ErrNoSource
	}
	outDir, err := os.MkdirTemp("", "cloudcosttree-edits-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(outDir)
	if err := copyTree(rootDir, outDir); err != nil {
		return nil, err
	}
	sharedMods := sharedLocalModuleDirs(outDir)

	var edits []SourceEdit
	for i, change := range changes {
		result := Result{OutDir: outDir}
		result.apply(outDir, change, original, simulated, sharedMods)

		var files []string
		for _, w := range result.Written {
			if !slices.Contains(files, w.File) {
				files = append(files, w.File)
			}
		}
		if len(files) == 1 && len(result.Skipped) == 0 {
			before, err := os.ReadFile(filepath.Join(rootDir, files[0]))
			if err != nil {
				return nil, err
			}
			after, err := os.ReadFile(filepath.Join(outDir, files[0]))
			if err != nil {
				return nil, err
			}
			if edit, ok := lineEdit(string(before), string(after)); ok {
				edit.Change, edit.File = i, filepath.Join(rootDir, files[0])
				edits = append(edits, edit)
			}
		}
		// The next change starts from the original again.
		for _, f := range files {
			if err := copyFile(filepath.Join(rootDir, f), filepath.Join(outDir, f)); err != nil {
				return nil, err
			}
		}
	}
	return edits, nil
}

// lineEdit is the smallest run of whole lines that turns before into after.
// Lines that are only added take the line above along, so there is always
// one to replace.
func lineEdit(before, after string) (SourceEdit, bool) {
	if before == after {
		return SourceEdit{}, false
	}
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	if endA == start {
		if start == 0 {
			return SourceEdit{}, false
		}
		start--
	}
	return SourceEdit{Line: start + 1, Old: slices.Clone(a[start:endA]), New: slices.Clone(b[start:endB])}, true
}
