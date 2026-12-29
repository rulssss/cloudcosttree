package iam

import (
	"encoding/json"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// pulumiStackExport is the subset of `pulumi stack export`'s output this
// scanner reads — mirrors pkg/parser/pulumi.go's pulumiStackExport/
// pulumiResource shape (same input file a user already produces for
// CloudCostTree's own Pulumi cost path: `pulumi stack export >
// export.json`), so no new input format is introduced for Pulumi users.
// `outputs` (and `inputs`) are read here — unlike the pricing path — because
// a stack export's `outputs.arn` is usually the real, already-deployed ARN,
// the best possible input for scoping.
type pulumiStackExport struct {
	Deployment struct {
		Resources []struct {
			URN     string                 `json:"urn"`
			Type    string                 `json:"type"`
			Custom  bool                   `json:"custom"`
			ID      string                 `json:"id"`
			Inputs  map[string]interface{} `json:"inputs"`
			Outputs map[string]interface{} `json:"outputs"`
		} `json:"resources"`
	} `json:"deployment"`
}

// ScanPulumi reads a `pulumi stack export` JSON file and returns one
// ResourceInstance per recognized (via pulumiTypeToTerraform) custom
// resource, with Action ActionAll. Like ScanCloudFormation, a stack export
// alone carries no create/update/delete signal the way `pulumi preview
// --json` would, so every resource is treated as needing its full CRUD
// action set.
//
// Component resources (Custom: false — ComponentResource groupings, not
// real cloud resources) are skipped, same as pkg/parser/pulumi.go's own
// loadPulumiBytes does for pricing.
//
// ScanResult.Unmapped holds each Pulumi type token this scanner found no
// Terraform equivalent for in pulumiTypeToTerraform.
func ScanPulumi(path string) (ScanResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ScanResult{}, i18n.Errorf("reading pulumi stack export: %w", err)
	}

	var export pulumiStackExport
	if err := json.Unmarshal(data, &export); err != nil {
		return ScanResult{}, i18n.Errorf("parsing pulumi stack export: %w", err)
	}

	var out ScanResult
	seenUnmapped := make(map[string]struct{})
	for _, res := range export.Deployment.Resources {
		if !res.Custom || res.Type == "" {
			continue
		}
		tfType, ok := pulumiTypeToTerraform[res.Type]
		if !ok {
			if _, dup := seenUnmapped[res.Type]; !dup {
				seenUnmapped[res.Type] = struct{}{}
				out.Unmapped = append(out.Unmapped, res.Type)
			}
			continue
		}
		out.Instances = append(out.Instances, ResourceInstance{
			Type:     tfType,
			Name:     pulumiResourceName(res.URN),
			Action:   ActionAll,
			Attrs:    pulumiLiteralAttrs(res.ID, res.Inputs, res.Outputs),
			Declared: unionKeys(declaredKeys(res.Inputs), deployedKeys(res.Outputs)),
			Roles:    pulumiRoles(tfType, res.Inputs, res.Outputs),
		})
	}

	sort.Strings(out.Unmapped)
	return out, nil
}

// pulumiResourceName is the last "::"-delimited segment of a Pulumi URN
// (urn:pulumi:stack::project::type::NAME), or the whole string if it has no
// separator.
func pulumiResourceName(urn string) string {
	if i := strings.LastIndex(urn, "::"); i >= 0 {
		return urn[i+2:]
	}
	return urn
}

// pulumiLiteralAttrs merges a resource's inputs and outputs (outputs win —
// they hold post-deploy resolved values like the real `arn`) into the
// normalized Attrs map, keeping only scalar values. The state's own `id` is
// stored under "id" when non-empty.
func pulumiLiteralAttrs(id string, inputs, outputs map[string]interface{}) map[string]string {
	m := make(map[string]string)
	for _, src := range []map[string]interface{}{inputs, outputs} {
		for k, raw := range src {
			if s, ok := scalarString(raw); ok {
				putAttr(m, k, s)
			} else if normAttrKey(k) == roleListAttr {
				putRoles(m, raw)
			} else if block, ok := raw.(map[string]interface{}); ok && normAttrKey(k) == "s3import" {
				if role, ok := block["ingestionRole"].(string); ok {
					putAttr(m, "ingestionRole", role)
				}
			}
		}
	}
	putAttr(m, "id", id)
	if len(m) == 0 {
		return nil
	}
	return m
}

// pulumiSecretKey marks a secret value in a stack export.
const pulumiSecretKey = "4dabf18193072939515e22adb298388d"

// pulumiRoles returns the roles a resource is given: what the program sets,
// and the outputs, where a reference is already resolved.
func pulumiRoles(tfType string, inputs, outputs map[string]interface{}) []string {
	f := roleFinder{plural: true, value: func(obj map[string]interface{}, walk func(interface{})) bool {
		if obj[pulumiSecretKey] == nil {
			return false
		}
		walk(unreadValue{})
		return true
	}}
	roles := f.find(roleArguments[tfType], inputs, nil)
	f.filledIn = true
	roles = append(roles, f.find(roleArguments[tfType], outputs, nil)...)
	sort.Strings(roles)
	return slices.Compact(roles)
}
