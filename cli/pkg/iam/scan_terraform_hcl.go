package iam

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
	"github.com/zclconf/go-cty/cty"
)

// ScanTerraformHCL walks a Terraform module directory (statically — no
// `terraform init`/`plan`, no provider credentials, no network access) and
// returns every declared resource as a ResourceInstance with Action
// ActionAll. ActionAll because static HCL alone carries no create/update/
// delete signal the way a plan does — same posture as ScanCloudFormation/
// ScanPulumi.
//
// Resource enumeration and local child-module recursion go through
// terraform-config-inspect (tfconfig), exactly as before. On top of that, a
// second lightweight hclsyntax pass over the same *.tf files harvests each
// resource block's *literal* string attributes into ResourceInstance.Attrs,
// so arn.go can resolve a scoped ARN for the Roots `Resource` narrowing when
// the identifier (bucket name, function_name, …) is declared as a plain
// string. Interpolated / computed attributes are skipped, never guessed.
//
// Ported from iamatic's ParseHCL (see mappings.go's package doc for
// provenance): recurses into local child modules (module blocks whose
// source is "./..." or "../...") the same way, since a module call's
// resources need the exact same IAM permissions as if they were declared
// inline. Terragrunt/Atmos aren't scanned directly here — both resolve to
// a real Terraform module directory (see pkg/parser/terragrunt.go and
// pkg/parser/atmos.go's own doc comments), so pointing this scanner at
// that resolved directory is enough; no separate scanner needed for them.
func ScanTerraformHCL(dir string) (ScanResult, error) {
	var out ScanResult
	modules := make(map[string]*hclModule)
	if err := scanTerraformHCLRecursive(dir, &out, modules); err != nil {
		return ScanResult{}, err
	}
	if root, err := filepath.Abs(dir); err == nil {
		addCodeAddresses(&out, modules, root, "", map[string]bool{})
	}
	return out, nil
}

// hclModule is one scanned module directory: which instances it declares and
// which local modules it calls. A directory called twice is scanned once.
type hclModule struct {
	first, last int // instances [first, last) of the scan
	calls       []hclModuleCall
	moves       []Move // relative to the module
}

type hclModuleCall struct{ name, dir string }

// addCodeAddresses walks the module calls from dir and gives each resource
// its address on every path that reaches it.
func addCodeAddresses(out *ScanResult, modules map[string]*hclModule, dir, prefix string, open map[string]bool) {
	mod := modules[dir]
	if mod == nil || open[dir] {
		return
	}
	open[dir] = true
	for i := mod.first; i < mod.last; i++ {
		inst := &out.Instances[i]
		inst.Addresses = append(inst.Addresses, prefix+inst.Type+"."+inst.Name)
	}
	for _, m := range mod.moves {
		out.Moves = append(out.Moves, Move{Module: prefix, From: m.From, To: m.To})
	}
	for _, c := range mod.calls {
		addCodeAddresses(out, modules, c.dir, prefix+"module."+c.name+".", open)
	}
	delete(open, dir)
}

func scanTerraformHCLRecursive(dir string, out *ScanResult, modules map[string]*hclModule) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return i18n.Errorf("resolving path %q: %w", dir, err)
	}
	if modules[absDir] != nil {
		return nil
	}
	mod := &hclModule{first: len(out.Instances)}
	modules[absDir] = mod

	module, diags := tfsource.LoadModule(dir)
	if diags.HasErrors() {
		return i18n.Errorf("loading terraform module at %q: %s", dir, tfsource.DiagnosticsError(diags))
	}

	attrs, declared, roles, moves := harvestLiteralAttrs(dir)
	mod.moves = moves

	for _, resource := range module.ManagedResources {
		key := resource.Type + "." + resource.Name
		out.Instances = append(out.Instances, ResourceInstance{
			Type:     resource.Type,
			Name:     resource.Name,
			Action:   ActionAll,
			Attrs:    attrs[key],
			Declared: declared[key],
			Roles:    roles[key],
		})
	}
	mod.last = len(out.Instances)

	for _, ds := range module.DataResources {
		out.Instances = append(out.Instances, ResourceInstance{
			Type:       ds.Type,
			Name:       ds.Name,
			Action:     ActionAll,
			DataSource: true,
		})
	}

	for _, mc := range module.ModuleCalls {
		if !isLocalTerraformModuleSource(mc.Source) {
			continue
		}
		childDir := filepath.Join(dir, mc.Source)
		if err := scanTerraformHCLRecursive(childDir, out, modules); err != nil {
			return i18n.Errorf("scanning child module %q: %w", mc.Name, err)
		}
		if absChild, err := filepath.Abs(childDir); err == nil {
			mod.calls = append(mod.calls, hclModuleCall{name: mc.Name, dir: absChild})
		}
	}

	return nil
}

func isLocalTerraformModuleSource(source string) bool {
	return strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../")
}

// harvestLiteralAttrs parses every *.tf file directly in dir (not
// recursively — the caller already recurses per module directory) and
// returns, keyed by "<type>.<name>", the literal string attributes of each
// `resource` block. A file hclsyntax can't parse, a non-string attribute, or
// an expression that needs an evaluation context (an interpolation, a
// reference to another resource, a variable) is silently skipped — the
// corresponding ARN then falls back to "*".
//
// The second map holds, for the same keys, the normalized name of every
// attribute and nested block the resource declares, literal or not (see
// ResourceInstance.Declared). A resource whose file didn't parse has no
// entry in either map. The third holds the roles it's given (see
// ResourceInstance.Roles), and the moved blocks come last.
func harvestLiteralAttrs(dir string) (map[string]map[string]string, map[string]map[string]bool, map[string][]string, []Move) {
	var moves []Move
	out := make(map[string]map[string]string)
	declared := make(map[string]map[string]bool)
	roles := make(map[string][]string)

	entries, err := os.ReadDir(dir)
	if err != nil {
		return out, declared, roles, nil
	}

	parser := hclparse.NewParser()
	for _, e := range entries {
		if e.IsDir() || !tfsource.Read(filepath.Join(dir, e.Name())) {
			continue
		}
		file, fdiags := parser.ParseHCLFile(filepath.Join(dir, e.Name()))
		if fdiags.HasErrors() || file == nil {
			continue
		}
		body, ok := file.Body.(*hclsyntax.Body)
		if !ok {
			continue
		}
		for _, blk := range body.Blocks {
			if from, to := blk.Body.Attributes["from"], blk.Body.Attributes["to"]; blk.Type == "moved" && from != nil && to != nil {
				if m := (Move{From: addressOf(from.Expr), To: addressOf(to.Expr)}); m.From != "" && m.To != "" {
					moves = append(moves, m)
				}
			}
			if blk.Type != "resource" || len(blk.Labels) != 2 {
				continue
			}
			key := blk.Labels[0] + "." + blk.Labels[1]
			if spec, ok := roleArguments[blk.Labels[0]]; ok {
				roles[key] = append(roles[key], roleFinder{}.find(spec, hclObject(blk.Body), nil)...)
			}
			m := out[key]
			if m == nil {
				m = make(map[string]string)
				out[key] = m
			}
			d := declared[key]
			if d == nil {
				d = make(map[string]bool)
				declared[key] = d
			}
			for name, attr := range blk.Body.Attributes {
				if v, vd := attr.Expr.Value(nil); !vd.HasErrors() && v.IsNull() {
					continue // a literal null is the same as leaving it out
				}
				d[normAttrKey(name)] = true
			}
			for _, nested := range blk.Body.Blocks {
				name := nested.Type
				if name == "dynamic" && len(nested.Labels) == 1 {
					name = nested.Labels[0]
				}
				if attr, ok := nested.Body.Attributes["enabled"]; ok {
					if v, vd := attr.Expr.Value(nil); !vd.HasErrors() && v.RawEquals(cty.False) {
						continue
					}
				}
				d[normAttrKey(name)] = true
				// The one nested argument that names another resource
				// (aws_db_instance's and aws_rds_cluster's s3_import).
				if attr, ok := nested.Body.Attributes["ingestion_role"]; ok {
					if role, ok := literalString(attr.Expr).(string); ok {
						putAttr(m, "ingestion_role", role)
					}
				}
			}
			// count / for_each mean the block expands to more than one real
			// resource — record their presence so arn.go can decline to
			// pin a single ARN.
			for _, marker := range []string{"count", "for_each"} {
				if _, present := blk.Body.Attributes[marker]; present {
					m[marker] = "set"
				}
			}
			for name, attr := range blk.Body.Attributes {
				if tuple, ok := attr.Expr.(*hclsyntax.TupleConsExpr); ok && normAttrKey(name) == roleListAttr {
					list := make([]interface{}, 0, len(tuple.Exprs))
					for _, e := range tuple.Exprs {
						list = append(list, literalString(e))
					}
					putRoles(m, list)
					continue
				}
				v, vdiags := attr.Expr.Value(nil)
				if vdiags.HasErrors() || v.IsNull() || !v.IsKnown() {
					continue
				}
				if v.Type() == cty.String {
					putAttr(m, name, v.AsString())
				}
			}
		}
	}
	return out, declared, roles, moves
}

// literalString returns an expression's value when it's a literal string,
// nil otherwise.
func literalString(e hclsyntax.Expression) interface{} {
	v, diags := e.Value(nil)
	if diags.HasErrors() || v.IsNull() || !v.IsKnown() || v.Type() != cty.String {
		return nil
	}
	return v.AsString()
}

// hclObject turns a block into the shape a plan gives it: nested blocks as
// lists, and what needs evaluating as an unreadValue.
func hclObject(body *hclsyntax.Body) map[string]interface{} {
	out := make(map[string]interface{}, len(body.Attributes)+len(body.Blocks))
	for name, attr := range body.Attributes {
		out[name] = hclValue(attr.Expr)
	}
	add := func(name string, b *hclsyntax.Body) {
		list, _ := out[name].([]interface{})
		out[name] = append(list, hclObject(b))
	}
	for _, b := range body.Blocks {
		if b.Type != "dynamic" || len(b.Labels) != 1 {
			add(b.Type, b.Body)
			continue
		}
		for _, content := range b.Body.Blocks {
			if content.Type == "content" {
				add(b.Labels[0], content.Body)
			}
		}
	}
	return out
}

// hclValue returns an expression's value. One that may give any of several
// is a list of them, and a role declared in the module is a DeclaredRole.
func hclValue(e hclsyntax.Expression) interface{} {
	if v, diags := e.Value(nil); !diags.HasErrors() && v.IsWhollyKnown() {
		return ctyValue(v)
	}
	if role := declaredRole(e); role != "" {
		return DeclaredRole + role
	}
	var several []hclsyntax.Expression
	switch t := e.(type) {
	case *hclsyntax.ParenthesesExpr:
		return hclValue(t.Expression)
	case *hclsyntax.TemplateWrapExpr:
		return hclValue(t.Wrapped)
	case *hclsyntax.ObjectConsExpr:
		out := make(map[string]interface{}, len(t.Items))
		for i, item := range t.Items {
			key, ok := literalString(item.KeyExpr).(string)
			if !ok {
				key = "?" + strconv.Itoa(i) // a map's own keys: its values still count
			}
			out[key] = hclValue(item.ValueExpr)
		}
		return out
	case *hclsyntax.ConditionalExpr:
		several = []hclsyntax.Expression{t.TrueResult, t.FalseResult}
	case *hclsyntax.TupleConsExpr:
		several = t.Exprs
	case *hclsyntax.FunctionCallExpr:
		switch t.Name {
		case "try", "one", "coalesce", "compact", "concat", "toset", "tolist", "tostring":
			several = t.Args
		}
	}
	if several == nil {
		return unreadValue{}
	}
	out := make([]interface{}, 0, len(several))
	for _, s := range several {
		out = append(out, hclValue(s))
	}
	return out
}

// declaredRole returns the name of the aws_iam_role an expression reads the
// ARN or name of (aws_iam_role.x.arn, .x[0].arn, .x[each.key].arn,
// .x[*].arn), or "".
func declaredRole(e hclsyntax.Expression) string {
	var rest hcl.Traversal
	switch t := e.(type) {
	case *hclsyntax.ScopeTraversalExpr:
		if len(t.Traversal) < 3 {
			return ""
		}
		rest = t.Traversal
	case *hclsyntax.RelativeTraversalExpr:
		rest, e = t.Traversal, t.Source
	case *hclsyntax.SplatExpr:
		each, ok := t.Each.(*hclsyntax.RelativeTraversalExpr)
		if !ok {
			return ""
		}
		rest, e = each.Traversal, t.Source
	default:
		return ""
	}
	if last, ok := rest[len(rest)-1].(hcl.TraverseAttr); !ok || (last.Name != "arn" && last.Name != "name" && last.Name != "id") {
		return ""
	}
	if index, ok := e.(*hclsyntax.IndexExpr); ok {
		e = index.Collection
	}
	source, ok := e.(*hclsyntax.ScopeTraversalExpr)
	if !ok || source.Traversal.RootName() != "aws_iam_role" || len(source.Traversal) < 2 {
		return ""
	}
	name, _ := source.Traversal[1].(hcl.TraverseAttr)
	return name.Name
}

// ctyValue is a known value in the shape JSON gives it. Only strings matter
// here: any other scalar is just not null.
func ctyValue(v cty.Value) interface{} {
	switch {
	case v.IsNull():
		return nil
	case v.Type() == cty.String:
		return v.AsString()
	case v.Type().IsObjectType() || v.Type().IsMapType():
		out := make(map[string]interface{}, v.LengthInt())
		for k, e := range v.AsValueMap() {
			out[k] = ctyValue(e)
		}
		return out
	case v.CanIterateElements():
		out := make([]interface{}, 0, v.LengthInt())
		for _, e := range v.AsValueSlice() {
			out = append(out, ctyValue(e))
		}
		return out
	}
	return true
}
