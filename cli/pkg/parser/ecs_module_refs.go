package parser

import "strings"

// Following a reference across module boundaries.
//
// Inside a module, a task definition passed in arrives as var.NAME, and one
// created in another module arrives as module.NAME.OUTPUT. On a first plan
// the ARN is "known after apply", so the service can only be matched to
// its task definition through the configuration's references
// (ecs_taskdef_resolve.go); without following these two forms the service
// fell back to the smallest size and its task definition was priced again
// on its own line. The plan JSON carries what's needed: each module call's
// arguments (module_calls.NAME.expressions) and each module's outputs.

// configModuleEntry is one module of the configuration, by its address
// prefix ("" for the root, "module.a.module.b." for a nested call).
type configModuleEntry struct {
	mod terraformConfigModule
	// call is how the parent calls it (zero for the root); parent is the
	// parent's prefix.
	call   terraformConfigModuleCall
	parent string
}

func buildConfigModuleIndex(root terraformConfigModule) map[string]configModuleEntry {
	out := map[string]configModuleEntry{}
	var walk func(mod terraformConfigModule, prefix, parent string, call terraformConfigModuleCall)
	walk = func(mod terraformConfigModule, prefix, parent string, call terraformConfigModuleCall) {
		out[prefix] = configModuleEntry{mod: mod, call: call, parent: parent}
		for name, c := range mod.ModuleCalls {
			walk(c.Module, prefix+"module."+name+".", prefix, c)
		}
	}
	walk(root, "", "", terraformConfigModuleCall{})
	return out
}

// expandedRefs is a reference list with var./module. references replaced
// by what they name. refs are module-qualified resource references (and
// whatever could not be followed, left as is, so the caller treats it as
// an unknown value). dynamic reports that some step picks per module
// instance (each./count. in a module call argument): the size can't be
// read from one target then, but every task definition the call's
// for_each/count names is added to refs, so none is priced twice.
type expandedRefs struct {
	refs    []string
	dynamic bool
}

// crossModuleUnknown marks a reference that came from another module and
// can't be matched from the service's: the caller sees an unknown value.
const crossModuleUnknown = "<other module>:"

// maxModuleRefDepth bounds how many module boundaries one reference is
// followed across; real configurations nest a few levels.
const maxModuleRefDepth = 16

// expandModuleRefs follows each var.NAME / module.NAME.OUTPUT reference in
// refs (written in the module at prefix) to the references it stands for.
func expandModuleRefs(refs []string, prefix string, modules map[string]configModuleEntry) expandedRefs {
	var out expandedRefs
	seen := map[string]bool{}
	var expand func(refs []string, prefix string, depth int)
	add := func(r string) {
		if !seen[r] {
			seen[r] = true
			out.refs = append(out.refs, r)
		}
	}
	expand = func(refs []string, prefix string, depth int) {
		hasModuleAttr := map[string]bool{}
		for _, r := range refs {
			if parts := splitAddressOutsideBrackets(r); len(parts) >= 3 && parts[0] == "module" {
				hasModuleAttr[stripIndexSuffix(parts[1])] = true
			}
		}
		for _, r := range refs {
			parts := splitAddressOutsideBrackets(r)
			switch {
			case depth >= maxModuleRefDepth:
				add(r)

			case len(parts) >= 2 && parts[0] == "var" && prefix != "":
				entry, ok := modules[prefix]
				arg, has := entry.call.Expressions[parts[1]]
				if !ok || !has {
					add(r)
					continue
				}
				next := qualifyModuleRefs(arg.References, entry.parent)
				if refsPickPerInstance(arg.References) {
					out.dynamic = true
					for _, e := range []*terraformExpression{entry.call.ForEachExpression, entry.call.CountExpression} {
						if e != nil {
							next = append(next, qualifyModuleRefs(e.References, entry.parent)...)
						}
					}
				}
				expand(next, entry.parent, depth+1)

			case len(parts) >= 2 && parts[0] == "module":
				name := stripIndexSuffix(parts[1])
				if len(parts) == 2 {
					// Terraform lists the bare module next to
					// module.NAME.OUTPUT; alone, the output is unknown.
					if !hasModuleAttr[name] {
						add(r)
					}
					continue
				}
				child := prefix + "module." + name + "."
				entry, ok := modules[child]
				output, has := entry.mod.Outputs[parts[2]]
				if !ok || !has {
					add(r)
					continue
				}
				expand(qualifyModuleRefs(output.Expression.References, child), child, depth+1)

			case depth > 0 && len(parts) >= 1 && parts[0] == "data":
				// A data source reference stays relative to its own
				// module, which isn't the service's here: not followed.
				add(crossModuleUnknown + r)

			default:
				add(r)
			}
		}
	}
	expand(refs, prefix, 0)
	return out
}

// qualifyModuleRefs prefixes the resource references among refs (written
// in the module at prefix) the way flattenConfigResources qualifies a
// resource's own expressions; every other kind keeps its relative form.
func qualifyModuleRefs(refs []string, prefix string) []string {
	if prefix == "" {
		return append([]string(nil), refs...)
	}
	return qualifyExpressions(map[string]terraformExpression{"x": {References: refs}}, prefix)["x"].References
}

// refsPickPerInstance: the references use each./count., so each module
// instance may get a different value.
func refsPickPerInstance(refs []string) bool {
	for _, r := range refs {
		if r == "count.index" || r == "each.key" || r == "each.value" || strings.HasPrefix(r, "each.value.") {
			return true
		}
	}
	return false
}
