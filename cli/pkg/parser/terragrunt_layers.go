package parser

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
)

// moduleLayers is one module directory as the static scan reads it. For
// a Terragrunt unit with a terraform.source, Terragrunt copies the source
// module into .terragrunt-cache and then copies the unit's own folder over
// it: a unit file replaces the module file with the same name, and the
// subfolders merge the same way. roots is that stack, lowest first (the
// module, then the unit); rel is the folder below the roots this layer is
// (a local module call "./sub" from the top is rel "sub"). Everything else
// is a single root.
type moduleLayers struct {
	roots []string
	rel   string
}

// singleLayer is a plain module directory.
func singleLayer(dir string) moduleLayers {
	return moduleLayers{roots: []string{dir}, rel: "."}
}

// dirs lists the directories of the layer that exist, lowest first. The
// lowest root itself (the module a terraform.source names) is always
// listed, so a missing module reports its read error, as Terragrunt fails
// on it; below it, a folder only some roots have is read from those. When
// none has it, it is the lowest alone, so reading it reports the error.
func (l moduleLayers) dirs() []string {
	var out []string
	for i, root := range l.roots {
		d := filepath.Join(root, l.rel)
		if i == 0 && l.rel == "." {
			out = append(out, d)
			continue
		}
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return []string{filepath.Join(l.roots[0], l.rel)}
	}
	return out
}

// child is the layer a local module call with source (a "./" or "../"
// path) reaches. A path that stays inside the roots keeps every root (the
// copy merged that folder too); one that climbs out of them ("../x" from
// the top) is outside the copy, so it is read from the lowest root's
// side, as a single directory.
func (l moduleLayers) child(source string) moduleLayers {
	rel := filepath.Clean(filepath.Join(l.rel, filepath.FromSlash(source)))
	if len(l.roots) > 1 && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return moduleLayers{roots: l.roots, rel: rel}
	}
	return singleLayer(filepath.Clean(filepath.Join(l.roots[0], rel)))
}

// sourceFiles lists the configuration files the layer reads, sorted by
// name: every .tf/.tofu file of each directory, an upper directory's file
// replacing a lower one's with the same name, and a .tf whose .tofu twin
// is in the merged set left out (tfsource.Read, over the merged set).
func (l moduleLayers) sourceFiles() ([]string, error) {
	byName := map[string]string{}
	for _, d := range l.dirs() {
		entries, err := os.ReadDir(d)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() || !tfsource.IsSourceFile(e.Name()) {
				continue
			}
			byName[e.Name()] = filepath.Join(d, e.Name())
		}
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		if strings.EqualFold(filepath.Ext(name), ".tf") {
			if _, twin := byName[strings.TrimSuffix(name, filepath.Ext(name))+tfsource.TofuExt]; twin {
				continue
			}
		}
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = byName[name]
	}
	return out, nil
}
