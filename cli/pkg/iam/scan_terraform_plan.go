package iam

import (
	"encoding/json"
	"fmt"
	"os"

	tfjson "github.com/hashicorp/terraform-json"
)

// ScanTerraformPlan reads a `terraform show -json <planfile>` output file
// and returns one ResourceInstance per planned resource change, using the
// plan's real per-resource create/update/delete signal — more precise than
// ScanTerraformHCL's blanket ActionAll, same as iamatic's own ParsePlan
// (see mappings.go's package doc for provenance) this was ported from. When
// both a directory and a plan are available, the caller merges with the
// plan's entries taking precedence for the same resource address, exactly
// like iamatic's own `analyze --plan` precedence.
//
// A plan's `change.after` (or `change.before`, for a delete) carries the
// declared attribute values — often an already-resolved `arn` — which land
// in ResourceInstance.Attrs for arn.go to scope against.
func ScanTerraformPlan(planPath string) (ScanResult, error) {
	data, err := os.ReadFile(planPath)
	if err != nil {
		return ScanResult{}, fmt.Errorf("reading terraform plan: %w", err)
	}

	var plan tfjson.Plan
	if err := json.Unmarshal(data, &plan); err != nil {
		return ScanResult{}, fmt.Errorf("parsing terraform plan JSON: %w", err)
	}

	byAddr := make(map[string]int) // address -> index into out.Instances
	var out ScanResult

	for _, rc := range plan.ResourceChanges {
		if rc.Change == nil {
			continue
		}
		action, ok := resolveTerraformPlanAction(rc.Change.Actions)
		if !ok {
			continue // no-op / read-only
		}

		if idx, seen := byAddr[rc.Address]; seen {
			out.Instances[idx].Action = mergeTerraformPlanActions(out.Instances[idx].Action, action)
			continue
		}

		attrs := planChangeAttrs(rc.Change.After)
		if len(attrs) == 0 {
			attrs = planChangeAttrs(rc.Change.Before)
		}
		declared := declaredKeys(rc.Change.After, rc.Change.Before)
		addUnknownKeys(declared, rc.Change.AfterUnknown)
		byAddr[rc.Address] = len(out.Instances)
		out.Instances = append(out.Instances, ResourceInstance{
			Type:     rc.Type,
			Name:     rc.Name,
			Action:   action,
			Attrs:    attrs,
			Declared: declared,
		})
	}

	if plan.Config != nil {
		collectPlanDataSources(plan.Config.RootModule, &out)
	}

	return out, nil
}

// collectPlanDataSources adds one DataSource instance per `data` block in the
// plan's configuration (root and every child module). The configuration is
// used, not resource_changes: data sources Terraform could read at plan time
// never appear as changes, yet they're read again on every plan and apply,
// so the deployer needs their read permissions all the same.
func collectPlanDataSources(m *tfjson.ConfigModule, out *ScanResult) {
	if m == nil {
		return
	}
	for _, r := range m.Resources {
		if r == nil || r.Mode != tfjson.DataResourceMode {
			continue
		}
		out.Instances = append(out.Instances, ResourceInstance{Type: r.Type, Name: r.Name, Action: ActionAll, DataSource: true})
	}
	for _, mc := range m.ModuleCalls {
		if mc != nil {
			collectPlanDataSources(mc.Module, out)
		}
	}
}

// planChangeAttrs flattens the top-level scalar attributes of a plan
// change's before/after object into the normalized Attrs map. A nested
// single config block (an object, or a single-element list — Terraform's
// plan JSON represents both NestingSingle and a MaxItems:1 NestingList the
// same way a real HCL block would be written) has its own scalar children
// flattened in one level too, since a handful of resources' real
// identifying attribute lives there (e.g. aws_s3control_multi_region_
// access_point_policy's "details.name") rather than at the top level —
// never overwriting a key the top level already set. A list with more
// than one element (multiple declared blocks) is genuinely ambiguous and
// stays dropped, same as before.
func planChangeAttrs(v interface{}) map[string]string {
	obj, ok := v.(map[string]interface{})
	if !ok {
		return nil
	}
	m := make(map[string]string)
	for k, raw := range obj {
		if s, ok := scalarString(raw); ok {
			putAttr(m, k, s)
			continue
		}
		flattenSingleNestedBlock(m, raw)
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

// flattenSingleNestedBlock adds the scalar children of a nested config
// block's resolved value — an object, or a single-element list holding one
// — into m, without overwriting a key already present. See planChangeAttrs.
func flattenSingleNestedBlock(m map[string]string, v interface{}) {
	obj, ok := v.(map[string]interface{})
	if !ok {
		if arr, isArr := v.([]interface{}); isArr && len(arr) == 1 {
			obj, ok = arr[0].(map[string]interface{})
		}
	}
	if !ok {
		return
	}
	for k, raw := range obj {
		if _, exists := m[normAttrKey(k)]; exists {
			continue
		}
		if s, ok := scalarString(raw); ok {
			putAttr(m, k, s)
		}
	}
}

func resolveTerraformPlanAction(actions tfjson.Actions) (Action, bool) {
	switch {
	case actions.DestroyBeforeCreate(), actions.CreateBeforeDestroy():
		return ActionAll, true
	case actions.Create():
		return ActionCreate, true
	case actions.Delete():
		return ActionDelete, true
	case actions.Update():
		return ActionUpdate, true
	default:
		return 0, false
	}
}

// mergeTerraformPlanActions keeps the most permissive action when the same
// resource address appears more than once in a plan with differing actions,
// so the generated policy covers every operation seen. Priority: All >
// Create > Update > Delete.
func mergeTerraformPlanActions(a, b Action) Action {
	priority := map[Action]int{ActionAll: 3, ActionCreate: 2, ActionUpdate: 1, ActionDelete: 0}
	if priority[b] > priority[a] {
		return b
	}
	return a
}
