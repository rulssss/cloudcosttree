package iam

import (
	"encoding/json"
	"os"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// ScanTerraformState reads an already-applied Terraform state and returns
// one ResourceInstance per resource, with its REAL, already-resolved
// attribute values — including, for most providers, a resolved `arn`.
// This is the direct answer to the type-scoping fallback's own advice
// ("run `iam` against an already-deployed terraform.tfstate or a Pulumi
// stack export instead of source"): a resource like aws_instance has no
// knowable id pre-apply, but once it's deployed, the id is just sitting in
// the state file, no longer a mystery.
//
// Two input shapes are both accepted, auto-detected:
//  1. The raw `terraform.tfstate` file Terraform itself writes (or
//     `terraform state pull > file.json` for a remote backend) — top-level
//     "resources": [{type, name, mode, instances: [{attributes}]}].
//  2. `terraform show -json` run with NO plan argument (the CURRENT state,
//     as opposed to a planned change) — top-level "values": {"root_module":
//     {resources: [...], child_modules: [...]}}, the same per-resource
//     "values" shape ScanTerraformPlan already reads from a plan's
//     change.after.
//
// Every resource is emitted with ActionAll: a state file (like an HCL
// scan) carries no create/update/delete signal of its own — it just says
// what currently exists. Only "managed" resources are read; data sources
// are skipped (nothing for a deployer policy to act on).
func ScanTerraformState(path string) (ScanResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ScanResult{}, i18n.Errorf("reading terraform state: %w", err)
	}

	var rawProbe struct {
		Resources json.RawMessage `json:"resources"`
		Values    json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal(data, &rawProbe); err != nil {
		return ScanResult{}, i18n.Errorf("parsing terraform state JSON: %w", err)
	}

	switch {
	case rawProbe.Values != nil:
		return scanTerraformShowState(data)
	case rawProbe.Resources != nil:
		return scanRawTFState(data)
	default:
		return ScanResult{}, i18n.Errorf("doesn't look like a terraform.tfstate file or a `terraform show -json` state (no plan argument)")
	}
}

// ---- raw terraform.tfstate ----

type tfStateFile struct {
	Resources []struct {
		Module    string `json:"module"`
		Mode      string `json:"mode"`
		Type      string `json:"type"`
		Name      string `json:"name"`
		Instances []struct {
			IndexKey   interface{}     `json:"index_key"`
			Attributes json.RawMessage `json:"attributes"`
		} `json:"instances"`
	} `json:"resources"`
}

func scanRawTFState(data []byte) (ScanResult, error) {
	var state tfStateFile
	if err := json.Unmarshal(data, &state); err != nil {
		return ScanResult{}, i18n.Errorf("parsing terraform.tfstate: %w", err)
	}

	var out ScanResult
	for _, r := range state.Resources {
		if r.Mode == "data" {
			// Read again on every plan/apply: the deployer needs its read
			// permissions (see ResourceInstance.DataSource).
			out.Instances = append(out.Instances, ResourceInstance{Type: r.Type, Name: r.Name, Action: ActionAll, DataSource: true})
			continue
		}
		if r.Mode != "managed" {
			continue
		}
		for _, inst := range r.Instances {
			var attrs map[string]interface{}
			if err := json.Unmarshal(inst.Attributes, &attrs); err != nil {
				continue
			}
			out.Instances = append(out.Instances, ResourceInstance{
				Type:     r.Type,
				Name:     r.Name,
				Action:   ActionAll,
				Attrs:    planChangeAttrs(attrs),
				Declared: deployedKeys(attrs),
				Roles:    roleFinder{filledIn: true}.find(roleArguments[r.Type], attrs, nil),

				Addresses: []string{instanceAddress(r.Module, r.Type, r.Name, inst.IndexKey)},
			})
		}
	}
	linkProfiles(out.Instances, nil, "tagspecifications")
	markLingeringInterfaces(out.Instances, nil)
	return out, nil
}

// ---- `terraform show -json` current-state (no plan argument) ----

type tfShowStateFile struct {
	Values struct {
		RootModule tfShowStateModule `json:"root_module"`
	} `json:"values"`
}

type tfShowStateModule struct {
	Resources []struct {
		Address string          `json:"address"`
		Type    string          `json:"type"`
		Name    string          `json:"name"`
		Mode    string          `json:"mode"`
		Values  json.RawMessage `json:"values"`
	} `json:"resources"`
	ChildModules []tfShowStateModule `json:"child_modules"`
}

func scanTerraformShowState(data []byte) (ScanResult, error) {
	var state tfShowStateFile
	if err := json.Unmarshal(data, &state); err != nil {
		return ScanResult{}, i18n.Errorf("parsing terraform show -json state: %w", err)
	}

	var out ScanResult
	collectShowStateModule(state.Values.RootModule, &out)
	linkProfiles(out.Instances, nil, "tagspecifications")
	markLingeringInterfaces(out.Instances, nil)
	return out, nil
}

func collectShowStateModule(m tfShowStateModule, out *ScanResult) {
	for _, r := range m.Resources {
		if r.Mode == "data" {
			out.Instances = append(out.Instances, ResourceInstance{Type: r.Type, Name: r.Name, Action: ActionAll, DataSource: true})
			continue
		}
		if r.Mode != "managed" {
			continue
		}
		var values map[string]interface{}
		if err := json.Unmarshal(r.Values, &values); err != nil {
			continue
		}
		out.Instances = append(out.Instances, ResourceInstance{
			Type:     r.Type,
			Name:     r.Name,
			Action:   ActionAll,
			Attrs:    planChangeAttrs(values),
			Declared: deployedKeys(values),
			Roles:    roleFinder{filledIn: true}.find(roleArguments[r.Type], values, nil),

			Addresses: nonEmpty(r.Address),
		})
	}
	for _, child := range m.ChildModules {
		collectShowStateModule(child, out)
	}
}
