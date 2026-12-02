package parser

import (
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func normalizeInfrastructure(infra model.Infrastructure) model.Infrastructure {
	infra.Name = strings.TrimSpace(infra.Name)
	infra.Provider = strings.TrimSpace(strings.ToLower(infra.Provider))
	infra.Region = strings.TrimSpace(strings.ToLower(infra.Region))

	normalized := make([]model.Resource, 0, len(infra.Resources))
	for _, resource := range infra.Resources {
		if strings.TrimSpace(resource.Region) == "" {
			resource.Region = infra.Region
		}
		normalized = append(normalized, normalizeResource(resource))
	}
	infra.Resources = normalized

	return infra
}

func normalizeResource(resource model.Resource) model.Resource {
	resource.Type = strings.TrimSpace(strings.ToLower(resource.Type))
	resource.Name = strings.TrimSpace(resource.Name)
	resource.InstanceType = strings.TrimSpace(strings.ToLower(resource.InstanceType))
	resource.OS = strings.TrimSpace(strings.ToLower(resource.OS))
	resource.VolumeType = strings.TrimSpace(strings.ToLower(resource.VolumeType))
	resource.Region = strings.TrimSpace(strings.ToLower(resource.Region))
	resource.ModulePath = normalizeModulePath(resource.ModulePath)
	if resource.ModulePath == "" {
		resource.ModulePath = normalizeModulePath(resource.Module)
	}
	resource.Module = ""
	resource.StackPath = strings.TrimSpace(resource.StackPath)
	resource.Tags = normalizeTags(resource.Tags)
	// ResourceID/ARN are only trimmed, never case-changed — like tag
	// keys/values (normalizeTags above), AWS resource IDs and ARNs are
	// case-sensitive.
	resource.ResourceID = strings.TrimSpace(resource.ResourceID)
	resource.ARN = strings.TrimSpace(resource.ARN)

	if len(resource.Children) > 0 {
		children := make([]model.Resource, 0, len(resource.Children))
		for _, child := range resource.Children {
			// Only backfill: a child nested here can already carry its own
			// correctly-resolved region (its own AZ/region attribute, or its
			// own provider alias via regionForProviderKey — see
			// convertTerraformResource) whenever buildResourceTree nested it
			// via an explicit depends_on rather than genuine VPC-scoped
			// furniture (which is always physically same-region as its
			// parent). Overwriting that unconditionally silently discarded a
			// real cross-region resource's own region, re-introducing the
			// single-region pricing bug this tool's provider-alias
			// resolution exists to fix.
			if strings.TrimSpace(child.Region) == "" {
				child.Region = resource.Region
			}
			if strings.TrimSpace(child.ModulePath) == "" && strings.TrimSpace(child.Module) == "" {
				child.ModulePath = resource.ModulePath
			}
			if strings.TrimSpace(child.StackPath) == "" {
				child.StackPath = resource.StackPath
			}
			children = append(children, normalizeResource(child))
		}
		resource.Children = children
	}

	return resource
}

// normalizeTags trims tag keys/values and drops empty-key entries. Tag
// keys/values are intentionally left case-as-declared (unlike most other
// string fields in this file): real AWS tags are case-sensitive, and the
// policy engine's "tags.Environment exists" conditions match keys exactly.
func normalizeTags(tags map[string]string) map[string]string {
	if len(tags) == 0 {
		return nil
	}
	normalized := make(map[string]string, len(tags))
	for k, v := range tags {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		normalized[key] = strings.TrimSpace(v)
	}
	if len(normalized) == 0 {
		return nil
	}
	return normalized
}

// normalizeModulePath accepts either a full Terraform module address
// ("module.vpc") or the bare local module name ("vpc") in this tool's own
// YAML/JSON schema, and canonicalizes both to the "module.<name>" form
// Terraform itself uses — so tree.moduleHeading (and its "module.x" display
// suffix) work the same regardless of which shorthand a hand-written config
// used.
func normalizeModulePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "module.") {
		return trimmed
	}
	return "module." + trimmed
}
