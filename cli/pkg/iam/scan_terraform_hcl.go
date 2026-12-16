package iam

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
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
	visited := make(map[string]bool)
	if err := scanTerraformHCLRecursive(dir, &out, visited); err != nil {
		return ScanResult{}, err
	}
	return out, nil
}

func scanTerraformHCLRecursive(dir string, out *ScanResult, visited map[string]bool) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolving path %q: %w", dir, err)
	}
	if visited[absDir] {
		return nil
	}
	visited[absDir] = true

	module, diags := tfsource.LoadModule(dir)
	if diags.HasErrors() {
		return fmt.Errorf("loading terraform module at %q: %s", dir, tfsource.DiagnosticsError(diags))
	}

	attrs, declared := harvestLiteralAttrs(dir)

	for _, resource := range module.ManagedResources {
		key := resource.Type + "." + resource.Name
		out.Instances = append(out.Instances, ResourceInstance{
			Type:     resource.Type,
			Name:     resource.Name,
			Action:   ActionAll,
			Attrs:    attrs[key],
			Declared: declared[key],
		})
	}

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
		if err := scanTerraformHCLRecursive(childDir, out, visited); err != nil {
			return fmt.Errorf("scanning child module %q: %w", mc.Name, err)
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
// entry in either map.
func harvestLiteralAttrs(dir string) (map[string]map[string]string, map[string]map[string]bool) {
	out := make(map[string]map[string]string)
	declared := make(map[string]map[string]bool)

	entries, err := os.ReadDir(dir)
	if err != nil {
		return out, declared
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
			if blk.Type != "resource" || len(blk.Labels) != 2 {
				continue
			}
			key := blk.Labels[0] + "." + blk.Labels[1]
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
				d[normAttrKey(name)] = true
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
	return out, declared
}
