package parser

import (
	"encoding/json"
	"fmt"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// terraformStateFile is the raw Terraform state format (schema version 4,
// current since Terraform 0.12). Unlike a plan's `terraform show -json`
// output (nested root_module/child_modules, see terraformShow), a state
// file is already a flat list of resources, each with one entry per
// count/for_each instance.
type terraformStateFile struct {
	Version          int                      `json:"version"`
	TerraformVersion string                   `json:"terraform_version"`
	Resources        []terraformStateResource `json:"resources"`
}

type terraformStateResource struct {
	Module    string                   `json:"module"`
	Mode      string                   `json:"mode"`
	Type      string                   `json:"type"`
	Name      string                   `json:"name"`
	Instances []terraformStateInstance `json:"instances"`
}

type terraformStateInstance struct {
	IndexKey     interface{}            `json:"index_key"`
	Attributes   map[string]interface{} `json:"attributes"`
	Dependencies []string               `json:"dependencies"`
}

// loadTerraformStateBytes reads a raw terraform.tfstate file directly — no
// `terraform` binary, no live plan, no cloud credentials needed, since a
// state file is already a snapshot of the deployed values. It reuses the
// same resource-type mapping (convertTerraformResource) and tree-building
// (buildResourceTree) as the .tf/plan path, since state attributes use the
// same names as a plan's `values`.
func loadTerraformStateBytes(data []byte) (model.Infrastructure, error) {
	var state terraformStateFile
	if err := json.Unmarshal(data, &state); err != nil {
		return model.Infrastructure{}, i18n.Errorf("parse terraform state: %w", err)
	}

	flat := flattenTerraformStateResources(state)
	resources := buildResourceTree(flat, nil, nil)
	if len(resources) == 0 {
		return model.Infrastructure{}, i18n.Errorf("terraform state contains %w", ErrNoSupportedResources)
	}
	applyScheduledHours(resources, scheduledHours(flat, nil))
	applyEC2AMIPlatforms(resources, buildAMIPlatformIndex(terraformStateDataSources(state)))

	infra := model.Infrastructure{
		Name:      "terraform",
		Provider:  inferTerraformProvider(resources),
		Resources: resources,
	}

	return finalizeInfrastructure(infra)
}

// flattenTerraformStateResources expands each state resource's Instances
// (one per count/for_each element) into its own terraformResource, with a
// synthetic address built the same way a plan's resource address looks
// ("module.x.aws_instance.name[0]"), so buildResourceTree's dependency and
// module-path grouping (which parses that address) works unchanged.
func flattenTerraformStateResources(state terraformStateFile) []terraformResource {
	all := make([]terraformResource, 0, len(state.Resources))

	for _, r := range state.Resources {
		if r.Mode != "" && r.Mode != "managed" {
			continue // skip data sources: they cost nothing and aren't billable resources
		}

		for _, instance := range r.Instances {
			address := r.Type + "." + r.Name
			if r.Module != "" {
				address = r.Module + "." + address
			}
			address += terraformStateIndexSuffix(instance.IndexKey)

			all = append(all, terraformResource{
				Address:   address,
				Type:      r.Type,
				Name:      r.Name,
				DependsOn: instance.Dependencies,
				Values:    instance.Attributes,
			})
		}
	}

	return all
}

// terraformStateIndexSuffix renders a count/for_each instance's index_key
// (an int for `count`, a string for `for_each`) as the "[N]"/["key"] suffix
// terraform itself uses in resource addresses; absent for non-indexed
// (singleton) resources.
func terraformStateIndexSuffix(indexKey interface{}) string {
	switch v := indexKey.(type) {
	case float64:
		return fmt.Sprintf("[%d]", int(v))
	case string:
		return fmt.Sprintf("[%q]", v)
	default:
		return ""
	}
}

// terraformStateDataSources returns the data sources a state file keeps
// (flattenTerraformStateResources skips them: they bill nothing), with
// their attributes, for the AMI platform index (ami_platform.go): a
// deployed data "aws_ami" still carries usage_operation/platform_details.
func terraformStateDataSources(state terraformStateFile) []terraformResource {
	var out []terraformResource
	for _, r := range state.Resources {
		if r.Mode != "data" {
			continue
		}
		for _, instance := range r.Instances {
			out = append(out, terraformResource{Mode: "data", Type: r.Type, Name: r.Name, Values: instance.Attributes})
		}
	}
	return out
}
