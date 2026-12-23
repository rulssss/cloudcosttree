package parser

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// ECS services with for_each and task_definition = each.value.
//
// The plan JSON lists only the references of a for_each expression, not
// which instance key goes with which task definition: for
// for_each = { a = aws_ecs_task_definition.small.arn, b = aws_ecs_task_definition.big.arn }
// it says "small and big", never "a runs small". When this run planned a
// directory itself, the .tf source is at hand, and these forms say it
// exactly, so they are read from it (nothing else is guessed):
//
//   - a map literal whose values are task definitions:
//     { api = aws_ecs_task_definition.api.arn, worker = aws_ecs_task_definition.worker.arn }
//   - the task definition resource itself, with task_definition = each.value.arn:
//     for_each = aws_ecs_task_definition.app            (svc["k"] runs app["k"])
//   - a for expression that keeps the key:
//     { for k, td in aws_ecs_task_definition.app : k => td.arn }
//   - a local of the same module whose value is one of the three (one hop:
//     for_each = local.task_definitions).
//
// The value must name the task definition (arn, arn_without_revision or
// family, on the map value or on each.value; the whole object only when
// task_definition picks one of those attributes from it). Anything else
// (merge(), a condition, a variable, a remote module) maps nothing and the
// plan-only rules in readECSServicePlan apply.

// ecsTaskDefIdentityAttrs are the task definition attributes that name it.
var ecsTaskDefIdentityAttrs = map[string]bool{"arn": true, "arn_without_revision": true, "family": true}

// ecsForEachMapping is what a service's for_each says: byKey maps each
// literal key to the task definition it names (relative to the module,
// "aws_ecs_task_definition.api" or with a literal index); identity marks
// the forms where every instance key k runs identRel[k]. attr is the
// attribute the map values take from the task definition ("" when they
// are the whole object).
type ecsForEachMapping struct {
	identity bool
	identRel string
	attr     string
	byKey    map[string]string // instance key -> task definition rel
}

// ecsForEachMappings reads the for_each of every aws_ecs_service whose
// task_definition is each.value[.attr], from the .tf files of its module.
// Keyed by the service's config address (module-qualified).
func ecsForEachMappings(show terraformShow) map[string]ecsForEachMapping {
	out := map[string]ecsForEachMapping{}
	if show.sourceDir == "" {
		return out
	}
	files := map[string]*moduleHCL{}
	var walk func(mod terraformConfigModule, prefix, dir string)
	walk = func(mod terraformConfigModule, prefix, dir string) {
		for _, r := range mod.Resources {
			if r.Type != "aws_ecs_service" || r.ForEachExpression == nil {
				continue
			}
			m := files[dir]
			if m == nil {
				m = readModuleHCL(dir)
				files[dir] = m
			}
			name := strings.TrimPrefix(r.Address, "aws_ecs_service.")
			mapping, ok := m.serviceMapping(name)
			if !ok {
				continue
			}
			out[prefix+r.Address] = mapping
		}
		names := make([]string, 0, len(mod.ModuleCalls))
		for n := range mod.ModuleCalls {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			call := mod.ModuleCalls[n]
			if !strings.HasPrefix(call.Source, "./") && !strings.HasPrefix(call.Source, "../") {
				continue
			}
			walk(call.Module, prefix+"module."+n+".", filepath.Join(dir, call.Source))
		}
	}
	walk(show.Configuration.RootModule, "", show.sourceDir)
	return out
}

// resolver maps an instance key to the task definition it runs, relative
// to the service's module instance.
func (m ecsForEachMapping) resolver() func(string) (string, bool) {
	return func(key string) (string, bool) {
		if m.identity {
			return m.identRel + "[" + strconv.Quote(key) + "]", true
		}
		rel, ok := m.byKey[key]
		return rel, ok
	}
}

// rels lists every task definition the mapping can name (relative; an
// identity mapping names every instance of its resource).
func (m ecsForEachMapping) rels() []string {
	if m.identity {
		return []string{m.identRel}
	}
	out := make([]string, 0, len(m.byKey))
	for _, rel := range m.byKey {
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

// moduleHCL holds one module directory's resource and locals blocks.
type moduleHCL struct {
	services map[string]*hclsyntax.Body
	locals   map[string]hclsyntax.Expression
}

func readModuleHCL(dir string) *moduleHCL {
	m := &moduleHCL{services: map[string]*hclsyntax.Body{}, locals: map[string]hclsyntax.Expression{}}
	paths, _ := filepath.Glob(filepath.Join(dir, "*.tf"))
	p := hclparse.NewParser()
	dup, dupSvc := map[string]bool{}, map[string]bool{}
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		f, diags := p.ParseHCL(src, path)
		if diags.HasErrors() || f == nil {
			continue
		}
		body, ok := f.Body.(*hclsyntax.Body)
		if !ok {
			continue
		}
		for _, b := range body.Blocks {
			switch {
			case b.Type == "resource" && len(b.Labels) == 2 && b.Labels[0] == "aws_ecs_service":
				// Declared twice means an override file (*_override.tf)
				// merges into it: what Terraform ends up with isn't read
				// here, so the service maps nothing.
				if _, seen := m.services[b.Labels[1]]; seen {
					dupSvc[b.Labels[1]] = true
				}
				m.services[b.Labels[1]] = b.Body
			case b.Type == "locals":
				for name, a := range b.Body.Attributes {
					if _, seen := m.locals[name]; seen {
						dup[name] = true
					}
					m.locals[name] = a.Expr
				}
			}
		}
	}
	for name := range dup {
		delete(m.locals, name) // Terraform rejects it; never pick one
	}
	for name := range dupSvc {
		delete(m.services, name)
	}
	return m
}

func (m *moduleHCL) serviceMapping(name string) (ecsForEachMapping, bool) {
	body := m.services[name]
	if body == nil {
		return ecsForEachMapping{}, false
	}
	fe, td := body.Attributes["for_each"], body.Attributes["task_definition"]
	if fe == nil || td == nil {
		return ecsForEachMapping{}, false
	}
	// task_definition: each.value or each.value.<identity attr>.
	tdAttr, ok := eachValueAttr(td.Expr)
	if !ok {
		return ecsForEachMapping{}, false
	}
	expr := fe.Expr
	if root, attr, ok := traversalParts(expr); ok && root == "local" && len(attr) == 1 {
		if expr, ok = m.locals[attr[0]]; !ok {
			return ecsForEachMapping{}, false
		}
	}
	mapping, ok := forEachShape(expr)
	if !ok {
		return ecsForEachMapping{}, false
	}
	// Exactly one side names the attribute.
	switch {
	case mapping.attr == "" && ecsTaskDefIdentityAttrs[tdAttr]:
	case mapping.attr != "" && tdAttr == "":
	default:
		return ecsForEachMapping{}, false
	}
	return mapping, true
}

// eachValueAttr accepts each.value ("") and each.value.<identity attr>.
func eachValueAttr(e hclsyntax.Expression) (string, bool) {
	root, parts, ok := traversalParts(e)
	if !ok || root != "each" || len(parts) == 0 || parts[0] != "value" {
		return "", false
	}
	switch len(parts) {
	case 1:
		return "", true
	case 2:
		if ecsTaskDefIdentityAttrs[parts[1]] {
			return parts[1], true
		}
	}
	return "", false
}

// forEachShape recognises the three for_each forms in the comment above.
func forEachShape(e hclsyntax.Expression) (ecsForEachMapping, bool) {
	switch x := e.(type) {
	case *hclsyntax.ScopeTraversalExpr:
		// for_each = aws_ecs_task_definition.app (no index, no attribute).
		if rel, attr, ok := taskDefRef(x.Traversal); ok && attr == "" && rel == stripIndexSuffix(rel) {
			return ecsForEachMapping{identity: true, identRel: rel}, true
		}
	case *hclsyntax.ObjectConsExpr:
		m := ecsForEachMapping{byKey: map[string]string{}}
		first := true
		for _, item := range x.Items {
			key, ok := literalObjectKey(item.KeyExpr)
			if !ok {
				return ecsForEachMapping{}, false
			}
			st, ok := item.ValueExpr.(*hclsyntax.ScopeTraversalExpr)
			if !ok {
				return ecsForEachMapping{}, false
			}
			rel, attr, ok := taskDefRef(st.Traversal)
			if !ok || (attr != "" && !ecsTaskDefIdentityAttrs[attr]) || (!first && attr != m.attr) {
				return ecsForEachMapping{}, false
			}
			if _, dup := m.byKey[key]; dup {
				return ecsForEachMapping{}, false
			}
			m.attr, first = attr, false
			m.byKey[key] = rel
		}
		if len(m.byKey) == 0 {
			return ecsForEachMapping{}, false
		}
		return m, true
	case *hclsyntax.ForExpr:
		// { for k, td in aws_ecs_task_definition.app : k => td[.attr] }
		if x.KeyExpr == nil || x.CondExpr != nil || x.Group || x.KeyVar == "" {
			return ecsForEachMapping{}, false
		}
		coll, ok := x.CollExpr.(*hclsyntax.ScopeTraversalExpr)
		if !ok {
			return ecsForEachMapping{}, false
		}
		rel, attr, ok := taskDefRef(coll.Traversal)
		if !ok || attr != "" || rel != stripIndexSuffix(rel) {
			return ecsForEachMapping{}, false
		}
		if root, parts, ok := traversalParts(x.KeyExpr); !ok || root != x.KeyVar || len(parts) != 0 {
			return ecsForEachMapping{}, false
		}
		root, parts, ok := traversalParts(x.ValExpr)
		if !ok || root != x.ValVar || len(parts) > 1 {
			return ecsForEachMapping{}, false
		}
		m := ecsForEachMapping{identity: true, identRel: rel}
		if len(parts) == 1 {
			if !ecsTaskDefIdentityAttrs[parts[0]] {
				return ecsForEachMapping{}, false
			}
			m.attr = parts[0]
		}
		return m, true
	}
	return ecsForEachMapping{}, false
}

// taskDefRef reads aws_ecs_task_definition.NAME[<literal index>][.attr].
func taskDefRef(t hcl.Traversal) (rel, attr string, ok bool) {
	if len(t) < 2 || t.RootName() != "aws_ecs_task_definition" {
		return "", "", false
	}
	name, ok := t[1].(hcl.TraverseAttr)
	if !ok {
		return "", "", false
	}
	rel = "aws_ecs_task_definition." + name.Name
	rest := t[2:]
	if len(rest) > 0 {
		if idx, isIdx := rest[0].(hcl.TraverseIndex); isIdx {
			switch {
			case idx.Key.Type() == cty.String:
				rel += "[" + strconv.Quote(idx.Key.AsString()) + "]"
			case idx.Key.Type() == cty.Number:
				bf := idx.Key.AsBigFloat()
				if !bf.IsInt() {
					return "", "", false
				}
				i, _ := bf.Int64()
				rel += "[" + strconv.FormatInt(i, 10) + "]"
			default:
				return "", "", false
			}
			rest = rest[1:]
		}
	}
	switch len(rest) {
	case 0:
		return rel, "", true
	case 1:
		if a, isAttr := rest[0].(hcl.TraverseAttr); isAttr {
			return rel, a.Name, true
		}
	}
	return "", "", false
}

// traversalParts splits a plain traversal (root plus attribute steps only).
func traversalParts(e hclsyntax.Expression) (root string, attrs []string, ok bool) {
	st, isST := e.(*hclsyntax.ScopeTraversalExpr)
	if !isST || len(st.Traversal) == 0 {
		return "", nil, false
	}
	for _, step := range st.Traversal[1:] {
		a, isAttr := step.(hcl.TraverseAttr)
		if !isAttr {
			return "", nil, false
		}
		attrs = append(attrs, a.Name)
	}
	return st.Traversal.RootName(), attrs, true
}

// literalObjectKey reads a map key written as a bare word or a string
// literal ("api", api); anything computed is refused.
func literalObjectKey(e hclsyntax.Expression) (string, bool) {
	k, ok := e.(*hclsyntax.ObjectConsKeyExpr)
	if !ok {
		return "", false
	}
	if !k.ForceNonLiteral {
		if w := hcl.ExprAsKeyword(k.Wrapped); w != "" {
			return w, true
		}
	}
	tmpl, ok := k.Wrapped.(*hclsyntax.TemplateExpr)
	if !ok || !tmpl.IsStringLiteral() {
		return "", false
	}
	v, diags := tmpl.Value(nil)
	if diags.HasErrors() || v.Type() != cty.String || v.IsNull() {
		return "", false
	}
	return v.AsString(), true
}
