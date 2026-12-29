package writeback

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
	"github.com/zclconf/go-cty/cty"
)

// findResourceBlocks walks every *.tf file under root (skipping
// excludedDir directories) looking for a `resource "<tfType>" "<tfName>"`
// block, returning every file it appears in. More than one match means the
// caller treats the change as ambiguous and refuses to guess which block to
// patch — deliberately not resolving module-source references to
// disambiguate, since the whole tree is already copied and a wrong guess
// here would silently edit the wrong resource.
func findResourceBlocks(root, tfType, tfName string) ([]string, error) {
	var matches []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && excludedDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !tfsource.Read(path) {
			return nil
		}

		body, err := parseSyntaxBody(path)
		if err != nil {
			// A file this tool's own parser couldn't have handled either —
			// skip it rather than failing the whole scan.
			return nil
		}
		if findSyntaxBlock(body, "resource", tfType, tfName) != nil {
			matches = append(matches, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return matches, nil
}

// sharedLocalModuleDirs scans every *.tf file under root for `module`
// blocks with a *local* source (starts with "./" or "../"), and returns the
// set of module directories that end up instantiated more than once — either
// referenced by two or more `module` blocks, or by a single `module` block
// that itself uses count/for_each. Patching a `resource` block inside such a
// directory would silently change every instance of that module, not just
// the one target a --target/--scenario/--optimize change names — the same
// footgun the count/for_each guard in patchAttribute already covers for a
// single resource block, one level up. Registry/git/HTTP module sources are
// ignored: this tool never copies those into outDir, so there's nothing it
// could patch there anyway.
//
// Keys are cleaned absolute paths, matching canonicalDir; a directory
// referenced exactly once is deliberately absent (patching it is safe — it
// backs a single instance).
func sharedLocalModuleDirs(root string) map[string]bool {
	counts := map[string]int{}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && excludedDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !tfsource.Read(path) {
			return nil
		}
		body, err := parseSyntaxBody(path)
		if err != nil {
			return nil
		}
		for _, b := range body.Blocks {
			if b.Type != "module" || len(b.Labels) != 1 {
				continue
			}
			srcAttr, ok := b.Body.Attributes["source"]
			if !ok {
				continue
			}
			v, diags := srcAttr.Expr.Value(nil)
			if diags.HasErrors() || v.Type() != cty.String || v.IsNull() {
				continue
			}
			src := v.AsString()
			if !strings.HasPrefix(src, "./") && !strings.HasPrefix(src, "../") {
				continue
			}
			modDir := canonicalDir(filepath.Join(filepath.Dir(path), filepath.FromSlash(src)))
			weight := 1
			if _, multi := b.Body.Attributes["count"]; multi {
				weight = 2
			}
			if _, multi := b.Body.Attributes["for_each"]; multi {
				weight = 2
			}
			counts[modDir] += weight
		}
		return nil
	})

	shared := map[string]bool{}
	for dir, n := range counts {
		if n >= 2 {
			shared[dir] = true
		}
	}
	return shared
}

// canonicalDir returns a stable absolute form of p for map-key comparison —
// symlinks are deliberately not resolved (findResourceBlocks and
// sharedLocalModuleDirs both walk the same outDir string, so their paths
// share a prefix already) so a not-yet-existing dir still canonicalizes.
func canonicalDir(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

func parseSyntaxBody(path string) (*hclsyntax.Body, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, diags := hclsyntax.ParseConfig(src, path, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, diags
	}
	body, ok := f.Body.(*hclsyntax.Body)
	if !ok {
		return nil, i18n.Errorf("%s: unexpected body type", path)
	}
	return body, nil
}

// findSyntaxBlock finds the first direct child block of body matching
// blockType and labels exactly (order and count both matter, same as HCL's
// own block-label semantics).
func findSyntaxBlock(body *hclsyntax.Body, blockType string, labels ...string) *hclsyntax.Block {
	if body == nil {
		return nil
	}
	for _, b := range body.Blocks {
		if b.Type != blockType || len(b.Labels) != len(labels) {
			continue
		}
		match := true
		for i, l := range labels {
			if b.Labels[i] != l {
				match = false
				break
			}
		}
		if match {
			return b
		}
	}
	return nil
}

// attrPatchResult is patchAttribute's outcome for one attribute path. A
// zero value (SkipReason == "" && err == nil) means it was written.
// VarRef is set only when SkipReason is a non-literal-expression skip AND
// that expression was recognizable as exactly `var.<name>` — the caller
// uses it to attempt the Terragrunt-inputs / Atmos-vars fallback (see
// tryPatchTerragruntInputs / tryPatchAtmosVars) before giving up.
// IsLiteral is set (and nothing is written) when patchAttribute was called
// with classifyOnly=true and the target attribute is a plain literal — the
// caller then decides whether writing it is safe (it isn't, for a resource
// that came from a module shared across Terragrunt units / Atmos stacks).
type attrPatchResult struct {
	SkipReason string
	VarRef     string
	IsLiteral  bool
}

// patchAttribute overwrites the attribute at path (e.g. []string{"instance_type"}
// or []string{"root_block_device","volume_size"}) on the `resource
// "<tfType>" "<tfName>"` block inside file, but only when that attribute is
// currently a plain literal — mirroring literalGoValue's "expr.Value(nil)
// succeeds" test (pkg/parser/terragrunt.go), applied here to decide whether
// it's SAFE TO OVERWRITE rather than just safe to read. Returns a non-empty
// skip reason (and no error) for every case this refuses to guess at:
// missing block/attribute/nested block, or a non-literal expression. With
// insertMissing, an attribute missing from the block is added instead.
func patchAttribute(file, tfType, tfName string, path []string, newValue cty.Value, classifyOnly, insertMissing bool) (attrPatchResult, error) {
	if len(path) == 0 {
		return attrPatchResult{SkipReason: i18n.N("no attribute path configured for this flag")}, nil
	}

	src, err := os.ReadFile(file)
	if err != nil {
		return attrPatchResult{}, i18n.Errorf("read %s: %w", file, err)
	}

	synFile, diags := hclsyntax.ParseConfig(src, file, hcl.InitialPos)
	if diags.HasErrors() {
		return attrPatchResult{}, i18n.Errorf("parse %s: %w", file, diags)
	}
	synBody, ok := synFile.Body.(*hclsyntax.Body)
	if !ok {
		return attrPatchResult{}, i18n.Errorf("%s: unexpected body type", file)
	}
	synBlock := findSyntaxBlock(synBody, "resource", tfType, tfName)
	if synBlock == nil {
		return attrPatchResult{SkipReason: i18n.N("resource %q %q not found in %s", tfType, tfName, file)}, nil
	}

	// count/for_each: one `resource` block backs every instance
	// (aws_instance.web[0], aws_instance.web[1], ...) — the same reasoning
	// removeResourceBlock below already applies to a whole-block delete
	// applies just as much to patching one attribute on it. Without this
	// guard, a `--target web#2 --instance-type ...` change silently
	// overwrote the literal shared by every instance in the block, not just
	// #2 — confirmed empirically: a 3-instance `count` block patched via
	// `#3` also bumped instances #1 and #2 to the same new value on disk.
	if _, ok := synBlock.Body.Attributes["count"]; ok {
		return attrPatchResult{SkipReason: i18n.N("%s.%s uses count — this attribute is shared by every instance, changing it here would silently change all of them, not just this target; edit it by hand", tfType, tfName)}, nil
	}
	if _, ok := synBlock.Body.Attributes["for_each"]; ok {
		return attrPatchResult{SkipReason: i18n.N("%s.%s uses for_each — this attribute is shared by every instance, changing it here would silently change all of them, not just this target; edit it by hand", tfType, tfName)}, nil
	}

	body := synBlock.Body
	for i, seg := range path {
		if i < len(path)-1 {
			nested := findSyntaxBlock(body, seg)
			if nested == nil {
				return attrPatchResult{SkipReason: i18n.N("%s has no %q block declared — add it by hand", tfName, seg)}, nil
			}
			body = nested.Body
			continue
		}

		attr, ok := body.Attributes[seg]
		if !ok && insertMissing {
			continue
		}
		if !ok {
			return attrPatchResult{SkipReason: i18n.N("%s has no %q attribute declared — add it by hand", strings.Join(append([]string{tfName}, path[:len(path)-1]...), "."), seg)}, nil
		}
		v, diags := attr.Expr.Value(nil)
		if diags.HasErrors() || v.IsNull() || !v.IsKnown() {
			reason := i18n.N("%s is not a plain literal (references a variable, resource, or uses an expression) — edit it by hand", strings.Join(path, "."))
			if varName, ok := scopeTraversalVarName(attr.Expr); ok {
				return attrPatchResult{SkipReason: reason, VarRef: varName}, nil
			}
			return attrPatchResult{SkipReason: reason}, nil
		}
	}

	// Classification passed — every attribute/nested block along path
	// exists and the final attribute is a literal.
	if classifyOnly {
		return attrPatchResult{IsLiteral: true}, nil
	}

	// Now mutate via hclwrite, which preserves formatting/comments
	// token-for-token (hclsyntax, used above, is read-only).
	wf, diags := hclwrite.ParseConfig(src, file, hcl.InitialPos)
	if diags.HasErrors() {
		return attrPatchResult{}, i18n.Errorf("parse %s: %w", file, diags)
	}
	wBlock := wf.Body().FirstMatchingBlock("resource", []string{tfType, tfName})
	if wBlock == nil {
		return attrPatchResult{SkipReason: i18n.N("resource %q %q disappeared while patching %s", tfType, tfName, file)}, nil
	}

	wBody := wBlock.Body()
	for i, seg := range path {
		if i < len(path)-1 {
			nested := wBody.FirstMatchingBlock(seg, nil)
			if nested == nil {
				return attrPatchResult{SkipReason: i18n.N("%s block disappeared while patching %s", seg, file)}, nil
			}
			wBody = nested.Body()
			continue
		}
		wBody.SetAttributeValue(seg, newValue)
	}

	if err := os.WriteFile(file, wf.Bytes(), 0o644); err != nil {
		return attrPatchResult{}, err
	}
	return attrPatchResult{}, nil
}

// removeAttrResult is removeResourceBlock's outcome — a zero value means the
// block was actually removed, mirroring attrPatchResult's own convention.
type removeAttrResult struct {
	SkipReason string
}

// removeResourceBlock deletes the whole `resource "tfType" "tfName"` block
// from file. Two-phase, same reasoning as patchAttribute: hclsyntax
// classifies first (does the block exist, does it use count/for_each) since
// it's read-only and gives real diagnostics, then hclwrite does the actual
// mutation since it preserves every other block's formatting/comments
// token-for-token.
//
// Known cosmetic quirk: hclwrite.Body.RemoveBlock deletes the block's own
// tokens but not a blank-line spacer token immediately around it, so the
// result can have two blank lines where the removed block used to sit
// instead of one. Deliberately not "fixed" with a token- or byte-level
// blank-line collapse: hclwrite's Body has no public API to rewrite the
// token stream surgically, and a byte-level regex risks corrupting a
// heredoc's own blank lines (rare for this package's real callers — the
// AWS-confirmed-orphan types --optimize's Remove fixes actually target are
// EBS volumes/snapshots, Elastic IPs, empty-target-group load balancers,
// none of which carry heredoc attributes — but not a risk worth taking for
// a purely cosmetic fix). Still valid, `terraform fmt`-able HCL either way.
//
// count/for_each is the one case this refuses outright: with either present,
// one `resource` block backs every instance (aws_instance.web[0],
// aws_instance.web[1], ...) — deleting the block would delete all of them,
// not just the one instance a Remove fix (an --optimize confirmed-orphan
// deletion, or a hand-written scenario entry) actually names. There's no
// safe partial-delete of a count/for_each block short of rewriting it to
// exclude one index, which silently changes every other instance's index
// too (Terraform's own resize-in-place semantics) — a correctness risk this
// tool's "never guess" posture rules out, so it's surfaced as a clear skip
// reason instead.
func removeResourceBlock(file, tfType, tfName string) (removeAttrResult, error) {
	src, err := os.ReadFile(file)
	if err != nil {
		return removeAttrResult{}, i18n.Errorf("read %s: %w", file, err)
	}

	synFile, diags := hclsyntax.ParseConfig(src, file, hcl.InitialPos)
	if diags.HasErrors() {
		return removeAttrResult{}, i18n.Errorf("parse %s: %w", file, diags)
	}
	synBody, ok := synFile.Body.(*hclsyntax.Body)
	if !ok {
		return removeAttrResult{}, i18n.Errorf("%s: unexpected body type", file)
	}
	synBlock := findSyntaxBlock(synBody, "resource", tfType, tfName)
	if synBlock == nil {
		return removeAttrResult{SkipReason: i18n.N("resource %q %q not found in %s", tfType, tfName, file)}, nil
	}
	if _, ok := synBlock.Body.Attributes["count"]; ok {
		return removeAttrResult{SkipReason: i18n.N("%s.%s uses count — deleting the whole block would remove every instance, not just this one; remove it by hand", tfType, tfName)}, nil
	}
	if _, ok := synBlock.Body.Attributes["for_each"]; ok {
		return removeAttrResult{SkipReason: i18n.N("%s.%s uses for_each — deleting the whole block would remove every instance, not just this one; remove it by hand", tfType, tfName)}, nil
	}

	wf, diags := hclwrite.ParseConfig(src, file, hcl.InitialPos)
	if diags.HasErrors() {
		return removeAttrResult{}, i18n.Errorf("parse %s: %w", file, diags)
	}
	wBlock := wf.Body().FirstMatchingBlock("resource", []string{tfType, tfName})
	if wBlock == nil {
		return removeAttrResult{SkipReason: i18n.N("resource %q %q disappeared while removing it from %s", tfType, tfName, file)}, nil
	}
	if !wf.Body().RemoveBlock(wBlock) {
		return removeAttrResult{SkipReason: i18n.N("could not remove resource %q %q from %s", tfType, tfName, file)}, nil
	}

	if err := os.WriteFile(file, wf.Bytes(), 0o644); err != nil {
		return removeAttrResult{}, err
	}
	return removeAttrResult{}, nil
}

// scopeTraversalVarName reports the referenced name when expr is exactly a
// `var.<name>` reference — mirrors resolveAttrValue's own root-traversal
// check (pkg/parser/terragrunt.go) for the same "var.X" pattern, just
// reporting the name instead of resolving it against a known vars map.
func scopeTraversalVarName(expr hclsyntax.Expression) (string, bool) {
	trav, ok := expr.(*hclsyntax.ScopeTraversalExpr)
	if !ok || len(trav.Traversal) != 2 {
		return "", false
	}
	root, ok := trav.Traversal[0].(hcl.TraverseRoot)
	if !ok || root.Name != "var" {
		return "", false
	}
	attr, ok := trav.Traversal[1].(hcl.TraverseAttr)
	if !ok {
		return "", false
	}
	return attr.Name, true
}

// tryPatchTerragruntInputs is the fallback for Terragrunt's idiomatic
// pattern: a module attribute set to `var.<varName>`, with the real value
// supplied externally by the owning unit's terragrunt.hcl `inputs = {...}`
// block rather than declared in the module itself. Only attempted when
// patchAttribute's classification pass recognized the unwritten attribute
// as exactly that pattern (see VarRef above).
//
// It edits only the one changed value, in place, by splicing the new
// literal over exactly the byte range of the old value expression — every
// other key, its order, the block's comments and alignment are left
// untouched. The classification pass still re-reads every key as a literal
// first (mirroring literalObjectValues in pkg/parser/terragrunt.go) and
// refuses the whole thing if any key or value isn't a plain literal, rather
// than guess. ok=true means varName was found, literal, and overwritten.
func tryPatchTerragruntInputs(outDir, stackPath, varName string, newValue cty.Value) (ok bool, reason string, err error) {
	tgPath := filepath.Join(outDir, stackPath, "terragrunt.hcl")

	src, err := os.ReadFile(tgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, i18n.N("no terragrunt.hcl found for this unit"), nil
		}
		return false, "", err
	}

	synFile, diags := hclsyntax.ParseConfig(src, tgPath, hcl.InitialPos)
	if diags.HasErrors() {
		return false, "", i18n.Errorf("parse %s: %w", tgPath, diags)
	}
	synBody, ok2 := synFile.Body.(*hclsyntax.Body)
	if !ok2 {
		return false, "", i18n.Errorf("%s: unexpected body type", tgPath)
	}
	inputsAttr, ok2 := synBody.Attributes["inputs"]
	if !ok2 {
		return false, i18n.N("terragrunt.hcl has no inputs block to set %q in", varName), nil
	}
	obj, ok2 := inputsAttr.Expr.(*hclsyntax.ObjectConsExpr)
	if !ok2 {
		return false, i18n.N("terragrunt.hcl's inputs isn't a plain object literal"), nil
	}

	var target *hclsyntax.ObjectConsItem
	for i := range obj.Items {
		item := &obj.Items[i]
		keyVal, diags := item.KeyExpr.Value(nil)
		if diags.HasErrors() || keyVal.Type() != cty.String {
			return false, i18n.N("terragrunt.hcl's inputs has a non-literal key — apply this change by hand"), nil
		}
		key := keyVal.AsString()
		v, diags := item.ValueExpr.Value(nil)
		if diags.HasErrors() || v.IsNull() || !v.IsKnown() {
			return false, i18n.N("terragrunt.hcl's inputs.%s is not a plain literal — apply this change by hand", key), nil
		}
		if key == varName {
			target = item
		}
	}
	if target == nil {
		return false, i18n.N("terragrunt.hcl's inputs has no %q key declared", varName), nil
	}

	patched, err := spliceExprValue(src, target.ValueExpr.Range(), newValue)
	if err != nil {
		return false, "", err
	}
	if err := os.WriteFile(tgPath, patched, 0o644); err != nil {
		return false, "", err
	}
	return true, "", nil
}

// spliceExprValue replaces the bytes of src in [rng.Start.Byte, rng.End.Byte)
// with the canonical HCL literal for v (`"foo"`, `5`, `true`) — a surgical
// value edit that leaves the rest of the file, including comments and
// alignment, exactly as it was. hclwrite has no accessor for a single value
// inside an object-constructor, so this is done at the byte level.
func spliceExprValue(src []byte, rng hcl.Range, v cty.Value) ([]byte, error) {
	start, end := rng.Start.Byte, rng.End.Byte
	if start < 0 || end > len(src) || start > end {
		return nil, i18n.Errorf("value range %d-%d out of bounds for a %d-byte file", start, end, len(src))
	}
	lit := hclwrite.TokensForValue(v).Bytes()
	out := make([]byte, 0, len(src)-(end-start)+len(lit))
	out = append(out, src[:start]...)
	out = append(out, lit...)
	out = append(out, src[end:]...)
	return out, nil
}

// toCtyValue converts a Go value read off a model.Resource field (always
// string/int/float64/bool, per resolvedValue in attrmap.go) into the cty
// value hclwrite.Body.SetAttributeValue needs.
func toCtyValue(v interface{}) (cty.Value, error) {
	switch x := v.(type) {
	case string:
		return cty.StringVal(x), nil
	case bool:
		return cty.BoolVal(x), nil
	case int:
		return cty.NumberIntVal(int64(x)), nil
	case int64:
		return cty.NumberIntVal(x), nil
	case float64:
		return cty.NumberFloatVal(x), nil
	default:
		return cty.NilVal, i18n.Errorf("unsupported value type %T for --write-changes", v)
	}
}
