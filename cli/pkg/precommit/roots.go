// Package precommit decides what a pre-commit run analyzes: which
// Terraform/OpenTofu root modules, Terragrunt trees, Atmos roots or plain
// infrastructure files a set of changed files belongs to (roots.go), and
// how to put the staged tree and the previous commit on disk to analyze
// them (git.go).
package precommit

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
)

// Kind is what a Root is analyzed as.
type Kind int

const (
	// KindTerraform is a plain Terraform/OpenTofu root module directory.
	KindTerraform Kind = iota
	// KindTerragrunt is a directory holding one or more Terragrunt units.
	KindTerragrunt
	// KindAtmos is an Atmos root (a directory with atmos.yaml).
	KindAtmos
	// KindFile is a single infrastructure file (CloudFormation, Pulumi,
	// a state file, this tool's own YAML/JSON); only with AnyFormat.
	KindFile
)

func (k Kind) String() string {
	switch k {
	case KindTerragrunt:
		return "terragrunt"
	case KindAtmos:
		return "atmos"
	case KindFile:
		return "file"
	default:
		return "terraform"
	}
}

// Root is one thing to analyze. Path is relative to the repository root,
// slash-separated ("." for the root itself).
type Root struct {
	Kind Kind
	Path string
}

// skippedDirs are never walked: tool caches and VCS metadata.
var skippedDirs = map[string]bool{
	".git":              true,
	".terraform":        true,
	".terragrunt-cache": true,
	"node_modules":      true,
}

// Index is what a tree looks like to the mapping: where the Terraform
// directories, local module calls, Terragrunt units and Atmos roots are.
// Every path in it is repository-relative and slash-separated.
type Index struct {
	tree       string
	tfDirs     map[string]bool     // directories with Terraform/OpenTofu source files
	usedBy     map[string][]string // module dir -> directories calling it
	tgUnits    map[string]string   // unit dir -> its local module dir ("" when none)
	atmosRoots []string
	base       *Index // the last commit's tree, see baseIndex
}

// Scan indexes the tree rooted at dir (a checkout of the repository).
func Scan(dir string) (*Index, error) {
	idx := &Index{
		tree:    dir,
		tfDirs:  map[string]bool{},
		usedBy:  map[string][]string{},
		tgUnits: map[string]string{},
	}
	hasTerragrunt := false
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries are just not indexed
		}
		if d.IsDir() {
			if p != dir && skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel := idx.rel(filepath.Dir(p))
		switch name := d.Name(); {
		case isTerraformSource(name):
			idx.tfDirs[rel] = true
		case name == "atmos.yaml" || name == "atmos.yml":
			idx.atmosRoots = append(idx.atmosRoots, rel)
		case strings.EqualFold(name, "terragrunt.hcl"):
			hasTerragrunt = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	localCalls := map[string][]string{} // dir -> the local module calls' targets
	for d := range idx.tfDirs {
		mod, _ := tfsource.LoadModule(filepath.Join(dir, filepath.FromSlash(d)))
		if mod == nil {
			continue
		}
		for _, call := range mod.ModuleCalls {
			if !isLocalSource(call.Source) {
				continue
			}
			target := path.Clean(path.Join(d, filepath.ToSlash(call.Source)))
			idx.usedBy[target] = append(idx.usedBy[target], d)
			localCalls[d] = append(localCalls[d], target)
		}
	}

	if hasTerragrunt {
		for unit, module := range parser.TerragruntUnitModules(dir, dir) {
			m := ""
			if module.Dir != "" {
				m = idx.rel(module.Dir)
			}
			idx.tgUnits[idx.rel(unit)] = m
		}
		idx.addUnitOverlayCalls(localCalls)
	}
	sort.Strings(idx.atmosRoots)
	return idx, nil
}

// addUnitOverlayCalls records the module folders a unit's own .tf reach.
// Terragrunt copies a unit's folder over the module its terraform.source
// names, so a local call "./x" in the unit's own .tf (or below them, still
// inside the unit) also reads the module's x: that folder is used by the
// unit, not a root of its own.
func (idx *Index) addUnitOverlayCalls(localCalls map[string][]string) {
	for d, targets := range localCalls {
		unit := idx.unitOf(d)
		if unit == "" {
			continue
		}
		module := idx.tgUnits[unit]
		if module == "" || module == unit {
			continue
		}
		for _, target := range targets {
			r, ok := relWithin(unit, target)
			if !ok {
				continue
			}
			mirror := path.Clean(path.Join(module, r))
			idx.usedBy[mirror] = append(idx.usedBy[mirror], d)
		}
	}
}

// relWithin is target relative to dir (slash paths), when target is dir
// or below it.
func relWithin(dir, target string) (string, bool) {
	if target == dir {
		return ".", true
	}
	if dir == "." {
		return target, !strings.HasPrefix(target, "../") && target != ".."
	}
	if strings.HasPrefix(target, dir+"/") {
		return strings.TrimPrefix(target, dir+"/"), true
	}
	return "", false
}

// isTerraformSource is a configuration file of a Terraform/OpenTofu
// module: .tf/.tofu and their JSON forms.
func isTerraformSource(name string) bool {
	lower := strings.ToLower(name)
	return tfsource.IsSourceFile(name) || strings.HasSuffix(lower, ".tf.json") || strings.HasSuffix(lower, ".tofu.json")
}

// isVarsFile is a variable-values file (.tfvars, .tfvars.json).
func isVarsFile(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".tfvars") || strings.HasSuffix(lower, ".tfvars.json")
}

// autoLoadedVars is a variables file Terraform/OpenTofu read without a
// -var-file: terraform.tfvars(.json) and *.auto.tfvars(.json).
func autoLoadedVars(name string) bool {
	lower := strings.ToLower(name)
	return lower == "terraform.tfvars" || lower == "terraform.tfvars.json" ||
		strings.HasSuffix(lower, ".auto.tfvars") || strings.HasSuffix(lower, ".auto.tfvars.json")
}

func isLocalSource(s string) bool {
	return strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../")
}

// rel is abs's slash-separated path relative to the tree.
func (idx *Index) rel(abs string) string {
	r, err := filepath.Rel(idx.tree, abs)
	if err != nil {
		return filepath.ToSlash(abs)
	}
	return filepath.ToSlash(r)
}

// Options changes which files count.
type Options struct {
	// AnyFormat analyzes a changed file that isn't part of a Terraform,
	// Terragrunt or Atmos tree as an infrastructure file of its own
	// (CloudFormation, Pulumi, state, this tool's YAML/JSON), when the
	// parser recognizes it.
	AnyFormat bool

	// BaseTree is the previous version of the tree, where a file the
	// commit deletes is recognized (AnyFormat); "" for none.
	BaseTree string
}

// Skipped is a changed file that maps to no root. Reason is set when the
// file looks like it should change a cost but can't be traced (a .tfvars
// only a -var-file reads); "" for a file that simply isn't
// infrastructure.
type Skipped struct {
	File   string
	Reason string
}

// RootsForFiles maps changed files (repository-relative, as pre-commit
// passes them) to the roots to analyze, sorted and without duplicates.
// skipped lists the files that map to nothing.
func (idx *Index) RootsForFiles(files []string, opts Options) (roots []Root, skipped []Skipped) {
	set := map[Root]bool{}
	for _, f := range files {
		f = path.Clean(filepath.ToSlash(f))
		found, reason := idx.rootsForFile(f, opts)
		if len(found) == 0 {
			skipped = append(skipped, Skipped{File: f, Reason: reason})
		}
		for _, r := range found {
			set[r] = true
		}
	}
	return sortedRoots(set), skipped
}

// AllRoots is every root in the tree (pre-commit run --all-files, or no
// files given).
func (idx *Index) AllRoots() []Root {
	set := map[Root]bool{}
	for _, a := range idx.atmosRoots {
		set[Root{KindAtmos, a}] = true
	}
	for unit := range idx.tgUnits {
		set[Root{KindTerragrunt, unit}] = true
	}
	for d := range idx.tfDirs {
		if idx.underAtmos(d) != "" || idx.terragruntOwned(d) {
			continue
		}
		if len(idx.usedBy[d]) == 0 {
			set[Root{KindTerraform, d}] = true
		}
	}
	return sortedRoots(set)
}

func (idx *Index) rootsForFile(f string, opts Options) (roots []Root, reason string) {
	dir := path.Dir(f)
	base := path.Base(f)
	ext := strings.ToLower(path.Ext(base))

	if base == ".terraform.lock.hcl" {
		// Provider versions only: no cost change.
		return nil, ""
	}

	isTF := isTerraformSource(base)
	isVars := isVarsFile(base)
	isYAML := ext == ".yaml" || ext == ".yml"
	if a := idx.underAtmos(dir); a != "" && (isTF || isVars || isYAML) {
		return []Root{{KindAtmos, a}}, ""
	}
	isUnitFile := strings.EqualFold(base, "terragrunt.hcl")

	switch {
	case ext == ".hcl":
		if len(idx.tgUnits) == 0 && !isUnitFile {
			return nil, ""
		}
		if u := idx.unitOf(dir); u != "" {
			return []Root{{KindTerragrunt, u}}, ""
		}
		if isUnitFile && !idx.exists(f) {
			// A unit the commit deletes: still reported, at $0.
			return []Root{{KindTerragrunt, dir}}, ""
		}
		if isUnitFile {
			// A parent configuration (live/terragrunt.hcl): every unit
			// below it, one root each. With none below, a unit the scan
			// couldn't read (it no longer parses): priced as itself, so
			// the error shows instead of the unit vanishing.
			if under := idx.unitsUnder(dir); len(under) > 0 {
				return under, ""
			}
			return []Root{{KindTerragrunt, dir}}, ""
		}
		// root.hcl, env.hcl, ...: shared by the units, so each of them is
		// priced (one root per unit, so a cap stays per unit whichever
		// file changed).
		return idx.unitsUnder(idx.terragruntTop()), ""

	case isTF:
		if u := idx.unitOf(dir); u != "" {
			return []Root{{KindTerragrunt, u}}, ""
		}
		if !idx.tfDirs[dir] && opts.BaseTree != "" {
			// A directory the commit deletes: who called it is in the
			// last commit (the call may be gone too). A deleted module is
			// then priced in the roots that used it, not as one more
			// root dropping to $0 (which would count the drop twice).
			if base := idx.baseIndex(opts.BaseTree); base != nil && base.tfDirs[dir] {
				return base.terraformRootsFor(dir), ""
			}
		}
		return idx.terraformRootsFor(dir), ""

	case isVars:
		if u := idx.unitOf(dir); u != "" {
			return []Root{{KindTerragrunt, u}}, ""
		}
		if !idx.tfDirs[dir] {
			return nil, "a variables file outside any root module (used with -var-file): the hook can't tell which root reads it"
		}
		if !autoLoadedVars(base) {
			return nil, "only terraform.tfvars and *.auto.tfvars are read without -var-file, so it doesn't change the offline price"
		}
		return idx.terraformRootsFor(dir), ""
	}

	if opts.AnyFormat {
		for _, tree := range []string{idx.tree, opts.BaseTree} {
			if tree == "" {
				continue
			}
			p := filepath.Join(tree, filepath.FromSlash(f))
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				if parser.RecognizedInfrastructureFile(p) {
					return []Root{{KindFile, f}}, ""
				}
				break
			}
		}
	}
	return nil, ""
}

// baseIndex is the Index of the last commit's tree, scanned once.
func (idx *Index) baseIndex(tree string) *Index {
	if idx.base == nil || idx.base.tree != tree {
		b, err := Scan(tree)
		if err != nil {
			return nil
		}
		idx.base = b
	}
	return idx.base
}

// exists reports whether f (repository-relative) is in the tree.
func (idx *Index) exists(f string) bool {
	_, err := os.Stat(filepath.Join(idx.tree, filepath.FromSlash(f)))
	return err == nil
}

// terraformRootsFor is dir itself when it's a root module, otherwise
// every root (plain Terraform or Terragrunt unit) that reaches dir
// through local module calls.
func (idx *Index) terraformRootsFor(dir string) []Root {
	var roots []Root
	seen := map[string]bool{}
	var visit func(d string)
	visit = func(d string) {
		if seen[d] {
			return
		}
		seen[d] = true
		callers := idx.usedBy[d]
		units := idx.unitsUsing(d)
		if len(callers) == 0 && len(units) == 0 {
			// A caller inside an Atmos root or a Terragrunt unit is
			// priced as that root, never as a plain root of its own.
			switch a, u := idx.underAtmos(d), idx.unitOf(d); {
			case a != "":
				roots = append(roots, Root{KindAtmos, a})
			case u != "":
				roots = append(roots, Root{KindTerragrunt, u})
			default:
				// Also when d no longer has any .tf file: a deleted root
				// module is still reported (its cost drops to $0).
				roots = append(roots, Root{KindTerraform, d})
			}
			return
		}
		for _, u := range units {
			roots = append(roots, Root{KindTerragrunt, u})
		}
		for _, c := range callers {
			visit(c)
		}
	}
	visit(dir)
	return roots
}

// unitOf is the Terragrunt unit dir is (or is inside), "" when none.
func (idx *Index) unitOf(dir string) string {
	for d := dir; ; d = path.Dir(d) {
		if _, ok := idx.tgUnits[d]; ok {
			return d
		}
		if d == "." || d == "/" {
			return ""
		}
	}
}

// unitsUsing lists the Terragrunt units whose terraform.source is dir.
func (idx *Index) unitsUsing(dir string) []string {
	var out []string
	for unit, module := range idx.tgUnits {
		if module == dir {
			out = append(out, unit)
		}
	}
	sort.Strings(out)
	return out
}

// unitsUnder is a root for every Terragrunt unit at or below dir.
func (idx *Index) unitsUnder(dir string) []Root {
	var out []Root
	for unit := range idx.tgUnits {
		if dir == "." || unit == dir || strings.HasPrefix(unit, dir+"/") {
			out = append(out, Root{KindTerragrunt, unit})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// terragruntOwned reports whether d is a unit or a unit's module.
func (idx *Index) terragruntOwned(d string) bool {
	if idx.unitOf(d) != "" {
		return true
	}
	return len(idx.unitsUsing(d)) > 0
}

// terragruntTop is the deepest directory holding every Terragrunt unit.
func (idx *Index) terragruntTop() string {
	var top string
	first := true
	for unit := range idx.tgUnits {
		if first {
			top, first = unit, false
			continue
		}
		top = commonDir(top, unit)
	}
	if top == "" {
		return "."
	}
	return top
}

func commonDir(a, b string) string {
	as, bs := strings.Split(a, "/"), strings.Split(b, "/")
	var out []string
	for i := 0; i < len(as) && i < len(bs) && as[i] == bs[i]; i++ {
		out = append(out, as[i])
	}
	if len(out) == 0 {
		return "."
	}
	return strings.Join(out, "/")
}

// underAtmos is the Atmos root dir is (or is inside), "" when none.
func (idx *Index) underAtmos(dir string) string {
	best := ""
	for _, a := range idx.atmosRoots {
		if a == "." || dir == a || strings.HasPrefix(dir, a+"/") {
			if len(a) > len(best) {
				best = a
			}
		}
	}
	return best
}

func sortedRoots(set map[Root]bool) []Root {
	out := make([]Root, 0, len(set))
	for r := range set {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

// HasTerraformSource reports whether dir holds a Terraform/OpenTofu
// configuration file (.tf, .tofu or their JSON forms).
func HasTerraformSource(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && isTerraformSource(e.Name()) {
			return true
		}
	}
	return false
}

// Candidate reports whether a changed file could matter to a price: what
// the hook's default files pattern matches, and with anyFormat any .json
// too. Used for the deleted files pre-commit never passes.
func Candidate(f string, anyFormat bool) bool {
	base := strings.ToLower(path.Base(filepath.ToSlash(f)))
	ext := path.Ext(base)
	switch {
	case isTerraformSource(base), isVarsFile(base), ext == ".hcl", ext == ".yaml", ext == ".yml":
		return true
	case ext == ".json":
		return anyFormat
	}
	return false
}
