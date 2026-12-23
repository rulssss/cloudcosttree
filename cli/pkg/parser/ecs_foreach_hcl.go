package parser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	ctyjson "github.com/zclconf/go-cty/cty/json"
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
//   - the same with a renamed key, a template of fixed text around k:
//     { for k, td in aws_ecs_task_definition.app : "svc-${k}" => td.arn }
//     (svc["svc-api"] runs app["api"])
//   - merge() of these, the later argument winning a key as in Terraform;
//     the resource itself only as the first argument (its keys aren't in
//     the source, so a later one couldn't be told apart)
//   - a condition on root module variables, whose values the plan holds
//     (var.env == "prod" ? { ... } : { ... }); any other reference in the
//     condition maps nothing
//   - a local of the same module whose value is one of these (one hop:
//     for_each = local.task_definitions).
//
// The value must name the task definition (arn, arn_without_revision or
// family, on the map value or on each.value; the whole object only when
// task_definition picks one of those attributes from it). Anything else
// (a variable, a function other than merge, a remote module's source when
// it isn't installed) maps nothing and the plan-only rules in
// readECSServicePlan apply.

// ecsTaskDefIdentityAttrs are the task definition attributes that name it.
var ecsTaskDefIdentityAttrs = map[string]bool{"arn": true, "arn_without_revision": true, "family": true}

// ecsForEachMapping is what a service's for_each says: byKey maps each
// literal key to the task definition it names (relative to the module,
// "aws_ecs_task_definition.api" or with a literal index); identity marks
// the forms where an instance key keyPrefix+k+keySuffix runs identRel[k]
// (no prefix or suffix: the key itself). When both are set (merge), byKey
// wins. attr is the attribute the map values take from the task
// definition ("" when they are the whole object).
type ecsForEachMapping struct {
	identity             bool
	identRel             string
	keyPrefix, keySuffix string
	attr                 string
	byKey                map[string]string // instance key -> task definition rel
	// viaLocal: a local's value was read, which a plan JSON doesn't
	// carry, so the mapping can't be checked against one.
	viaLocal bool
}

// ecsForEachMappings reads the for_each of every aws_ecs_service whose
// task_definition is each.value[.attr], from the .tf files of its module.
// Keyed by the service's config address (module-qualified).
//
// A plan JSON passed as a file has no source directory of its own; its
// planSourceDirs (the file's folder, then the current one) are read only
// for a service whose .tf agrees with the plan (planAgrees), the first
// folder that agrees winning.
func ecsForEachMappings(show terraformShow) map[string]ecsForEachMapping {
	out := map[string]ecsForEachMapping{}
	if show.sourceDir != "" {
		ecsForEachMappingsFrom(show, show.sourceDir, show.dataDir, nil, out)
		return out
	}
	if len(show.planSourceDirs) == 0 {
		return out
	}
	planned := plannedInstanceKeys(show)
	for _, dir := range show.planSourceDirs {
		ecsForEachMappingsFrom(show, dir, terraformDataDir(dir, os.Environ()), planned, out)
	}
	return out
}

// ecsForEachMappingsFrom adds to out the mappings read from the .tf in dir
// (dataDir's modules.json for module calls). With planned set (a plan
// JSON read without planning), a mapping is kept only when planAgrees,
// and never over one already in out.
func ecsForEachMappingsFrom(show terraformShow, sourceDir, dataDir string, planned map[string]map[string]bool, out map[string]ecsForEachMapping) {
	files := map[string]*moduleHCL{}
	rootVars := planVariableValues(show.Variables)
	installed := installedModuleDirs(sourceDir, dataDir)
	var walk func(mod terraformConfigModule, prefix, key, dir string)
	walk = func(mod terraformConfigModule, prefix, key, dir string) {
		for _, r := range mod.Resources {
			if r.Type != "aws_ecs_service" || r.ForEachExpression == nil {
				continue
			}
			if planned != nil && !sourceNotNewerThan(dir, show.planWrittenAt) {
				continue // changed after the plan: not what it was made from
			}
			m := files[dir]
			if m == nil {
				m = readModuleHCL(dir)
				files[dir] = m
			}
			name := strings.TrimPrefix(r.Address, "aws_ecs_service.")
			var vars map[string]cty.Value
			if prefix == "" {
				vars = rootVars
			}
			mapping, ok := m.serviceMapping(name, vars)
			if !ok {
				continue
			}
			if planned != nil {
				if _, done := out[prefix+r.Address]; done || !m.planAgrees(name, r, mapping, planned[prefix+r.Address]) {
					continue
				}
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
			childKey := n
			if key != "" {
				childKey = key + "." + n
			}
			// Where Terraform installed the call (remote sources too),
			// else a local path next to its parent's source.
			childDir, ok := installed[childKey]
			if !ok {
				if !strings.HasPrefix(call.Source, "./") && !strings.HasPrefix(call.Source, "../") {
					continue
				}
				childDir = filepath.Join(dir, call.Source)
			}
			walk(call.Module, prefix+"module."+n+".", childKey, childDir)
		}
	}
	walk(show.Configuration.RootModule, "", "", sourceDir)
}

// planAgrees reports whether a service's .tf is what a plan JSON was made
// from: its for_each and task_definition reference exactly the objects the
// plan's configuration lists, no local was read (the plan doesn't carry
// locals), and the mapping's keys are the plan's instances (every one of
// them resolves; a literal map names no other).
func (m *moduleHCL) planAgrees(name string, cr terraformConfigResource, mapping ecsForEachMapping, keys map[string]bool) bool {
	body := m.services[name]
	if body == nil || mapping.viaLocal || cr.ForEachExpression == nil || len(keys) == 0 {
		return false
	}
	fe, td := body.Attributes["for_each"], body.Attributes["task_definition"]
	planTD, ok := cr.Expressions["task_definition"]
	if fe == nil || td == nil || !ok {
		return false
	}
	if !sameRefObjects(hclRefObjects(fe.Expr), planRefObjects(cr.ForEachExpression.References)) ||
		!sameRefObjects(hclRefObjects(td.Expr), planRefObjects(planTD.References)) {
		return false
	}
	resolve := mapping.resolver()
	for k := range keys {
		if _, ok := resolve(k); !ok {
			return false
		}
	}
	if !mapping.identity {
		for k := range mapping.byKey {
			if !keys[k] {
				return false
			}
		}
	}
	return true
}

// plannedInstanceKeys maps each planned aws_ecs_service's configuration
// address (module-qualified, no indexes) to its instance keys.
func plannedInstanceKeys(show terraformShow) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, r := range flattenTerraformResources(show.PlannedValues.RootModule) {
		if r.Type != "aws_ecs_service" || r.Mode == "data" {
			continue
		}
		key, ok := ecsInstanceKey(r.Address)
		if !ok {
			continue
		}
		addr := stripAllIndexes(r.Address)
		if out[addr] == nil {
			out[addr] = map[string]bool{}
		}
		out[addr][key] = true
	}
	return out
}

// refObject names the object a reference is to: var.X, local.X, each.X,
// module.X, data.TYPE.NAME, or TYPE.NAME for a resource (indexes and
// attributes dropped), from the reference's attribute names.
func refObject(names []string) string {
	if len(names) == 0 {
		return ""
	}
	switch names[0] {
	case "data":
		if len(names) >= 3 {
			return strings.Join(names[:3], ".")
		}
		return strings.Join(names, ".")
	case "count", "path", "terraform", "self":
		return names[0]
	}
	if len(names) >= 2 {
		return names[0] + "." + names[1]
	}
	return names[0]
}

var bracketPart = regexp.MustCompile(`\[[^\]]*\]`)

// planRefObjects is refObject of each reference a plan's configuration lists.
func planRefObjects(refs []string) map[string]bool {
	out := map[string]bool{}
	for _, ref := range refs {
		if o := refObject(strings.Split(bracketPart.ReplaceAllString(ref, ""), ".")); o != "" {
			out[o] = true
		}
	}
	return out
}

// hclRefObjects is refObject of every variable an expression references
// (a for expression's own symbols excluded).
func hclRefObjects(e hclsyntax.Expression) map[string]bool {
	out := map[string]bool{}
	for _, t := range hclsyntax.Variables(e) {
		names := []string{t.RootName()}
		for _, step := range t[1:] {
			if a, ok := step.(hcl.TraverseAttr); ok {
				names = append(names, a.Name)
			}
		}
		if o := refObject(names); o != "" {
			out[o] = true
		}
	}
	return out
}

func sameRefObjects(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// installedModuleDirs maps each module call key Terraform recorded in
// dataDir's modules/modules.json ("svc", "svc.inner") to the directory it
// installed it in. Empty when there is no manifest or it can't be read.
func installedModuleDirs(dir, dataDir string) map[string]string {
	out := map[string]string{}
	if dir == "" || dataDir == "" {
		return out
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "modules", "modules.json"))
	if err != nil {
		return out
	}
	var manifest struct {
		Modules []struct {
			Key string `json:"Key"`
			Dir string `json:"Dir"`
		} `json:"Modules"`
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return out
	}
	for _, m := range manifest.Modules {
		if m.Key == "" || m.Dir == "" {
			continue
		}
		d := m.Dir
		if !filepath.IsAbs(d) {
			d = filepath.Join(dir, d)
		}
		out[m.Key] = d
	}
	return out
}

// resolver maps an instance key to the task definition it runs, relative
// to the service's module instance.
func (m ecsForEachMapping) resolver() func(string) (string, bool) {
	return func(key string) (string, bool) {
		if rel, ok := m.byKey[key]; ok {
			return rel, true
		}
		if !m.identity || len(key) < len(m.keyPrefix)+len(m.keySuffix) ||
			!strings.HasPrefix(key, m.keyPrefix) || !strings.HasSuffix(key, m.keySuffix) {
			return "", false
		}
		inner := key[len(m.keyPrefix) : len(key)-len(m.keySuffix)]
		return m.identRel + "[" + strconv.Quote(inner) + "]", true
	}
}

// rels lists every task definition the mapping can name (relative; an
// identity mapping names every instance of its resource).
func (m ecsForEachMapping) rels() []string {
	seen := map[string]bool{}
	var out []string
	if m.identity {
		seen[m.identRel] = true
		out = append(out, m.identRel)
	}
	for _, rel := range m.byKey {
		if !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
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

// serviceMapping reads one service's for_each. vars holds the root
// module's variable values from the plan (nil in a child module, whose
// variables the plan doesn't give): only a condition on them resolves.
func (m *moduleHCL) serviceMapping(name string, vars map[string]cty.Value) (ecsForEachMapping, bool) {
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
	r := shapeReader{locals: m.locals, vars: vars}
	mapping, ok := r.shape(fe.Expr, false)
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

// shapeReader recognises the for_each forms in the comment above, with the
// module's locals (one hop) and the root module's variable values.
type shapeReader struct {
	locals map[string]hclsyntax.Expression
	vars   map[string]cty.Value
}

func (r shapeReader) shape(e hclsyntax.Expression, viaLocal bool) (ecsForEachMapping, bool) {
	switch x := e.(type) {
	case *hclsyntax.ParenthesesExpr:
		return r.shape(x.Expression, viaLocal)
	case *hclsyntax.ScopeTraversalExpr:
		if root, attr, ok := traversalParts(x); ok && root == "local" && len(attr) == 1 {
			local, ok := r.locals[attr[0]]
			if !ok || viaLocal {
				return ecsForEachMapping{}, false
			}
			m, ok := r.shape(local, true)
			m.viaLocal = true
			return m, ok
		}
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
		// { for k, td in aws_ecs_task_definition.app : <key of k> => td[.attr] }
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
		prefix, suffix, ok := keyTemplate(x.KeyExpr, x.KeyVar)
		if !ok {
			return ecsForEachMapping{}, false
		}
		root, parts, ok := traversalParts(x.ValExpr)
		if !ok || root != x.ValVar || len(parts) > 1 {
			return ecsForEachMapping{}, false
		}
		m := ecsForEachMapping{identity: true, identRel: rel, keyPrefix: prefix, keySuffix: suffix}
		if len(parts) == 1 {
			if !ecsTaskDefIdentityAttrs[parts[0]] {
				return ecsForEachMapping{}, false
			}
			m.attr = parts[0]
		}
		return m, true
	case *hclsyntax.FunctionCallExpr:
		if x.Name != "merge" || x.ExpandFinal || len(x.Args) == 0 {
			return ecsForEachMapping{}, false
		}
		var out ecsForEachMapping
		for i, arg := range x.Args {
			m, ok := r.shape(arg, viaLocal)
			if !ok || (i > 0 && m.attr != out.attr) {
				return ecsForEachMapping{}, false
			}
			if i == 0 {
				out = ecsForEachMapping{identity: m.identity, identRel: m.identRel, keyPrefix: m.keyPrefix, keySuffix: m.keySuffix, attr: m.attr, byKey: map[string]string{}}
			} else if m.identity {
				return ecsForEachMapping{}, false
			}
			out.viaLocal = out.viaLocal || m.viaLocal
			for k, rel := range m.byKey {
				out.byKey[k] = rel // the later argument wins
			}
		}
		return out, true
	case *hclsyntax.ConditionalExpr:
		if r.vars == nil {
			return ecsForEachMapping{}, false
		}
		ctx := &hcl.EvalContext{Variables: map[string]cty.Value{"var": cty.ObjectVal(r.vars)}}
		v, diags := x.Condition.Value(ctx)
		if diags.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.Bool {
			return ecsForEachMapping{}, false
		}
		if v.True() {
			return r.shape(x.TrueResult, viaLocal)
		}
		return r.shape(x.FalseResult, viaLocal)
	}
	return ecsForEachMapping{}, false
}

// keyTemplate reads a for expression's key: the key variable itself, or a
// template of fixed text with the key variable exactly once ("svc-${k}").
func keyTemplate(e hclsyntax.Expression, keyVar string) (prefix, suffix string, ok bool) {
	isKey := func(e hclsyntax.Expression) bool {
		root, parts, ok := traversalParts(e)
		return ok && root == keyVar && len(parts) == 0
	}
	switch x := e.(type) {
	case *hclsyntax.TemplateWrapExpr:
		return "", "", isKey(x.Wrapped)
	case *hclsyntax.TemplateExpr:
		seen := false
		for _, part := range x.Parts {
			if isKey(part) {
				if seen {
					return "", "", false
				}
				seen = true
				continue
			}
			lit, isLit := part.(*hclsyntax.LiteralValueExpr)
			if !isLit || lit.Val.Type() != cty.String || lit.Val.IsNull() {
				return "", "", false
			}
			if seen {
				suffix += lit.Val.AsString()
			} else {
				prefix += lit.Val.AsString()
			}
		}
		return prefix, suffix, seen
	}
	return "", "", isKey(e)
}

// planVariableValues turns the plan's root variable values into cty
// values; one that doesn't convert is left out (a condition on it then
// fails to evaluate, and maps nothing).
func planVariableValues(vars map[string]terraformVariable) map[string]cty.Value {
	out := map[string]cty.Value{}
	for name, v := range vars {
		raw, err := json.Marshal(v.Value)
		if err != nil {
			continue
		}
		ty, err := ctyjson.ImpliedType(raw)
		if err != nil {
			continue
		}
		val, err := ctyjson.Unmarshal(raw, ty)
		if err != nil {
			continue
		}
		out[name] = val
	}
	return out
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
