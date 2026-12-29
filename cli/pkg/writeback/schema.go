package writeback

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
	"gopkg.in/yaml.v3"
)

// ownSchemaFieldName maps a what-if flag to the exact key this tool's own
// YAML/JSON schema uses for it (see the yaml/json tags on model.Resource,
// pkg/model/infra.go) — the same flags resolvedValue (attrmap.go) already
// knows how to read a resolved value for, just naming this schema's own
// field instead of an HCL attribute path.
var ownSchemaFieldName = map[string]string{
	"instance-type":        "instance_type",
	"instance-class":       "instance_type",
	"os":                   "os",
	"volume-size":          "size_gb",
	"root-volume-size":     "size_gb",
	"allocated-storage":    "size_gb",
	"volume-type":          "volume_type",
	"root-volume-type":     "volume_type",
	"storage-type":         "volume_type",
	"iops":                 "iops",
	"throughput":           "throughput_mbps",
	"snapshot-size":        "snapshot_size_gb",
	"data-out":             "data_out_gb",
	"data-in":              "data_in_gb",
	"nat-data":             "nat_data_gb",
	"elastic-ips":          "elastic_ips",
	"multi-az":             "multi_az",
	"no-multi-az":          "multi_az",
	"rds-backup-retention": "rds_backup_retention_days",
	"backup-storage":       "backup_storage_gb",
	"dynamo-rcu":           "dynamo_rcu",
	"dynamo-wcu":           "dynamo_wcu",
	"dynamo-mode":          "dynamo_mode",
	"table-class":          "table_class",
	"nat-type":             "nat_type",
	"lb-type":              "lb_type",
	"lb-scheme":            "lb_scheme",
	"count":                "count",
	"desired-capacity":     "count",
	"auto-scaling-min":     "auto_scaling_min",
	"auto-scaling-max":     "auto_scaling_max",
	"retention-days":       "retention_days",
	"hours-per-month":      "hours_per_month",
	"lambda-memory":        "lambda_memory_mb",
	"shards":               "kinesis_stream_shard_count",
}

// ownSchemaField is ownSchemaFieldName for one resource type: a few keep a
// flag's value in a field of their own (resolvedValue reads the same one).
func ownSchemaField(flag, resourceType string) (string, bool) {
	fsx := strings.HasPrefix(resourceType, "fsx_")
	switch {
	case flag == "instance-type" && resourceType == "sagemaker_app":
		return "sagemaker_app_instance_type", true // instance_type holds its app_type
	case flag == "iops" && resourceType == "opensearch_domain":
		return "opensearch_iops", true
	case flag == "iops" && fsx:
		return "fsx_provisioned_iops", true
	case flag == "throughput" && resourceType == "msk_cluster":
		return "msk_provisioned_throughput_mibps", true
	case flag == "throughput" && fsx:
		return "fsx_throughput_capacity", true
	}
	field, ok := ownSchemaFieldName[flag]
	return field, ok
}

// cctSuffixedName turns "infra.json" into "infra_cct.json" — the "_cct"
// marks the file as CloudCostTree's own output, distinct enough from the
// original name that it's safe to write alongside it in the same
// directory (see GenerateChangedFiles' kindOwnSchema branch, which skips
// the empty-directory requirement the Terraform/Terragrunt path needs) —
// there is no risk of it colliding with a file the user actually authored.
func cctSuffixedName(inputPath string) string {
	base := filepath.Base(inputPath)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	return name + "_cct" + ext
}

// patchOwnSchemaFile writes simulated's already-resolved values for
// changes back into a copy of inputPath's own bytes — named
// "<original>_cct.<ext>" — patching only the exact field(s) that changed
// rather than re-marshaling the whole resolved model.Infrastructure. That
// distinction matters: RunWhatIf's estimation pipeline backfills fields
// like a per-resource Region (from the top-level one) purely for pricing
// lookups, and those aren't things the user ever declared — re-marshaling
// the whole struct would silently add them to the file. Patching only the
// requested key(s) in place, on the original parsed document, means a
// field that was never in the source stays exactly that way, and (for
// YAML) comments/ordering survive untouched too.
func patchOwnSchemaFile(inputPath, outDir string, changes []tree.TargetChange, simulated model.Infrastructure) ([]WrittenChange, []SkippedChange, error) {
	src, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, nil, err
	}

	outName := cctSuffixedName(inputPath)
	var out []byte
	var written []WrittenChange
	var skipped []SkippedChange

	if strings.EqualFold(filepath.Ext(inputPath), ".json") {
		out, written, skipped, err = patchOwnSchemaJSON(src, changes, simulated, outName)
	} else {
		out, written, skipped, err = patchOwnSchemaYAML(src, changes, simulated, outName)
	}
	if err != nil {
		return nil, nil, err
	}

	if err := os.WriteFile(filepath.Join(outDir, outName), out, 0o644); err != nil {
		return nil, nil, err
	}
	return written, skipped, nil
}

// applyOwnSchemaChanges is the format-agnostic half of the patch: for each
// change/flag, resolve the field name and value, and hand it to set (which
// knows how to locate the matching resource and mutate one field for its
// own document representation — map[string]interface{} for JSON, a
// *yaml.Node for YAML). removeResource is the same idea for a change.Remove
// entry: splice the matching resource out of the document entirely (walking
// nested "children" the same way findResourceDoc/setField's own doc-specific
// helpers do) rather than mutating one field on it. Unlike a Terraform/
// Terragrunt HCL source (see GenerateChangedFiles' own structuralChangeSkip
// call, which still treats add:/remove: as unsupported there — deleting a
// whole `resource` block out of arbitrary HCL, across possibly several
// files/modules, is a genuinely bigger job), this tool's own YAML/JSON
// schema is just structured data: removing one list entry needs no HCL
// parsing at all, so there's no reason to leave it unsupported here too.
// change.Add stays unsupported in both places — synthesizing a brand-new
// resource from scratch raises the same "what would a human have written"
// ambiguity regardless of source format, and --optimize itself never
// produces an Add entry (only existing-resource Flags/Remove fixes), so
// there's no real caller waiting on it the way orphan-deletion's Remove
// entries were.
func applyOwnSchemaChanges(changes []tree.TargetChange, simulated model.Infrastructure, findResourceDoc func(target string) bool, setField func(target, field string, val interface{}) bool, removeResource func(target string) bool, outName string) ([]WrittenChange, []SkippedChange) {
	var written []WrittenChange
	var skipped []SkippedChange
	for _, change := range changes {
		if change.Add != nil {
			skipped = append(skipped, SkippedChange{Target: change.Add.Name, Flag: "add", Reason: i18n.N("structural what-if changes (add:) aren't supported by --write-changes yet")})
			continue
		}
		if change.Remove {
			if removeResource(change.Target) {
				written = append(written, WrittenChange{Target: change.Target, Flag: "remove", File: outName})
			} else {
				skipped = append(skipped, SkippedChange{Target: change.Target, Flag: "remove", Reason: i18n.N("resource not found in the source file")})
			}
			continue
		}
		res, ok := findResource(simulated, change.Target)
		if !ok {
			for flag := range change.Flags {
				skipped = append(skipped, SkippedChange{Target: change.Target, Flag: flag, Reason: i18n.N("resource not found in the simulated infrastructure")})
			}
			continue
		}
		resourceExists := findResourceDoc(change.Target)

		for flag := range change.Flags {
			field, ok := ownSchemaField(flag, res.Type)
			if !ok {
				skipped = append(skipped, SkippedChange{Target: change.Target, Flag: flag, Reason: i18n.N("--%s isn't mapped for --write-changes yet", flag)})
				continue
			}
			if !resourceExists {
				skipped = append(skipped, SkippedChange{Target: change.Target, Flag: flag, Reason: i18n.N("resource not found in the source file")})
				continue
			}
			val, ok := resolvedValue(flag, res)
			if !ok {
				skipped = append(skipped, SkippedChange{Target: change.Target, Flag: flag, Reason: i18n.N("no resolved value to write for this flag")})
				continue
			}
			if !setField(change.Target, field, val) {
				skipped = append(skipped, SkippedChange{Target: change.Target, Flag: flag, Reason: i18n.N("resource not found in the source file")})
				continue
			}
			written = append(written, WrittenChange{Target: change.Target, Flag: flag, File: outName})
		}
	}
	return written, skipped
}

func patchOwnSchemaJSON(src []byte, changes []tree.TargetChange, simulated model.Infrastructure, outName string) ([]byte, []WrittenChange, []SkippedChange, error) {
	var doc map[string]interface{}
	if err := json.Unmarshal(src, &doc); err != nil {
		return nil, nil, nil, err
	}
	resources, _ := doc["resources"].([]interface{})

	written, skipped := applyOwnSchemaChanges(changes, simulated,
		func(target string) bool { return findJSONResourceMap(resources, target) != nil },
		func(target, field string, val interface{}) bool {
			m := findJSONResourceMap(resources, target)
			if m == nil {
				return false
			}
			m[field] = val
			return true
		},
		func(target string) bool {
			newResources, removed := removeJSONResource(resources, target)
			if removed {
				resources = newResources
				doc["resources"] = resources
			}
			return removed
		},
		outName,
	)

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, nil, nil, err
	}
	return out, written, skipped, nil
}

// collectJSONResourceMaps walks resources (and each entry's own "children",
// recursively, self before children, siblings in slice order — the exact
// preorder tree.FindResourceByNameExact's own walk uses over the in-memory
// model.Resource tree parsed from this same document) collecting every map
// whose "name" equals baseName.
func collectJSONResourceMaps(resources []interface{}, baseName string) []map[string]interface{} {
	var matches []map[string]interface{}
	for _, r := range resources {
		m, ok := r.(map[string]interface{})
		if !ok {
			continue
		}
		if name, _ := m["name"].(string); name == baseName {
			matches = append(matches, m)
		}
		if children, ok := m["children"].([]interface{}); ok {
			matches = append(matches, collectJSONResourceMaps(children, baseName)...)
		}
	}
	return matches
}

// findJSONResourceMap looks up target — a plain name, or a "name#N"
// disambiguator exactly like a what-if -t/--target's own "#N" syntax and
// tree.FindResourceByNameExact's own 1-based match-order convention (see
// tree.ParseTargetIndex) — against resources. This schema has no
// Terraform-style address, so name (plus the same #N disambiguation any
// other target already supports) is the only identifier.
//
// Without the #N handling, a target like "web#2" (produced whenever two
// resources share a bare name, e.g. two count-like entries with the same
// declared name) never matched here at all — findResource(simulated, ...)
// resolves it fine against the in-memory tree, but this on-disk lookup only
// ever compared against the literal "name" field, so own-schema writeback
// for a duplicate-named target silently skipped with "resource not found in
// the source file" even though the identical target works for Terraform/
// Terragrunt sources.
func findJSONResourceMap(resources []interface{}, target string) map[string]interface{} {
	baseName, index, hasIndex := tree.ParseTargetIndex(target)
	matches := collectJSONResourceMaps(resources, baseName)
	if hasIndex {
		if index < 1 || index > len(matches) {
			return nil
		}
		return matches[index-1]
	}
	if len(matches) != 1 {
		return nil
	}
	return matches[0]
}

// removeJSONResource splices the target'th (see findJSONResourceMap) match
// out of resources (searching nested "children" the same preorder
// collectJSONResourceMaps walks), returning the (possibly unmodified) slice
// and whether anything was removed. A removal nested inside some ancestor's
// "children" mutates that ancestor's map in place (map values share the
// same underlying map, unlike a slice); only a top-level removal needs its
// caller to store the returned slice back into doc["resources"] itself.
func removeJSONResource(resources []interface{}, target string) ([]interface{}, bool) {
	baseName, index, hasIndex := tree.ParseTargetIndex(target)
	if !hasIndex {
		if len(collectJSONResourceMaps(resources, baseName)) != 1 {
			return resources, false
		}
		index = 1
	}
	out, _, removed := removeJSONResourceAtIndex(resources, baseName, index, 0)
	return out, removed
}

// removeJSONResourceAtIndex is removeJSONResource's recursive worker: seen
// is the running count of baseName matches encountered so far, threaded
// through nested "children" so the index numbering spans the whole tree,
// matching collectJSONResourceMaps' own preorder walk exactly.
func removeJSONResourceAtIndex(resources []interface{}, baseName string, wantIndex, seen int) ([]interface{}, int, bool) {
	for i, r := range resources {
		m, ok := r.(map[string]interface{})
		if !ok {
			continue
		}
		if name, _ := m["name"].(string); name == baseName {
			seen++
			if seen == wantIndex {
				out := make([]interface{}, 0, len(resources)-1)
				out = append(out, resources[:i]...)
				out = append(out, resources[i+1:]...)
				return out, seen, true
			}
		}
		if children, ok := m["children"].([]interface{}); ok {
			newChildren, newSeen, removed := removeJSONResourceAtIndex(children, baseName, wantIndex, seen)
			seen = newSeen
			if removed {
				m["children"] = newChildren
				return resources, seen, true
			}
		}
	}
	return resources, seen, false
}

func patchOwnSchemaYAML(src []byte, changes []tree.TargetChange, simulated model.Infrastructure, outName string) ([]byte, []WrittenChange, []SkippedChange, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, nil, nil, err
	}
	if len(doc.Content) == 0 {
		return nil, nil, nil, i18n.Errorf("empty YAML document")
	}
	root := doc.Content[0]
	resources := findYAMLMapValue(root, "resources")

	written, skipped := applyOwnSchemaChanges(changes, simulated,
		func(target string) bool { return findYAMLResourceNode(resources, target) != nil },
		func(target, field string, val interface{}) bool {
			node := findYAMLResourceNode(resources, target)
			if node == nil {
				return false
			}
			setYAMLMapValue(node, field, val)
			return true
		},
		func(target string) bool { return removeYAMLResource(resources, target) },
		outName,
	)

	out, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, nil, nil, err
	}
	return out, written, skipped, nil
}

// findYAMLMapValue returns key's value node within a MappingNode, or nil if
// mapNode isn't a mapping or has no such key.
func findYAMLMapValue(mapNode *yaml.Node, key string) *yaml.Node {
	if mapNode == nil || mapNode.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(mapNode.Content); i += 2 {
		if mapNode.Content[i].Value == key {
			return mapNode.Content[i+1]
		}
	}
	return nil
}

// collectYAMLResourceNodes walks seqNode (and each item's own "children"
// sequence, recursively, self before children, siblings in Content order —
// the same preorder collectJSONResourceMaps uses) collecting every mapping
// node whose "name" equals baseName.
func collectYAMLResourceNodes(seqNode *yaml.Node, baseName string) []*yaml.Node {
	if seqNode == nil || seqNode.Kind != yaml.SequenceNode {
		return nil
	}
	var matches []*yaml.Node
	for _, item := range seqNode.Content {
		if nameNode := findYAMLMapValue(item, "name"); nameNode != nil && nameNode.Value == baseName {
			matches = append(matches, item)
		}
		if children := findYAMLMapValue(item, "children"); children != nil {
			matches = append(matches, collectYAMLResourceNodes(children, baseName)...)
		}
	}
	return matches
}

// findYAMLResourceNode looks up target — see findJSONResourceMap's doc
// comment for the "name#N" disambiguation this and its JSON counterpart
// both need, and why: without it, a duplicate-named target resolved fine
// against the in-memory simulated tree but never matched here.
func findYAMLResourceNode(seqNode *yaml.Node, target string) *yaml.Node {
	baseName, index, hasIndex := tree.ParseTargetIndex(target)
	matches := collectYAMLResourceNodes(seqNode, baseName)
	if hasIndex {
		if index < 1 || index > len(matches) {
			return nil
		}
		return matches[index-1]
	}
	if len(matches) != 1 {
		return nil
	}
	return matches[0]
}

// removeYAMLResource splices the target'th (see findYAMLResourceNode) match
// out of seqNode's own Content (searching nested "children" sequences the
// same preorder collectYAMLResourceNodes walks), returning whether anything
// was removed. Unlike removeJSONResource, no caller-side reassignment is
// needed even for a top-level removal: seqNode is a pointer already
// referenced by its parent mapping node's value slot, so mutating its
// Content field in place is visible everywhere that pointer is held.
func removeYAMLResource(seqNode *yaml.Node, target string) bool {
	baseName, index, hasIndex := tree.ParseTargetIndex(target)
	if !hasIndex {
		if len(collectYAMLResourceNodes(seqNode, baseName)) != 1 {
			return false
		}
		index = 1
	}
	_, removed := removeYAMLResourceAtIndex(seqNode, baseName, index, 0)
	return removed
}

// removeYAMLResourceAtIndex is removeYAMLResource's recursive worker,
// mirroring removeJSONResourceAtIndex's running-count threading exactly.
func removeYAMLResourceAtIndex(seqNode *yaml.Node, baseName string, wantIndex, seen int) (int, bool) {
	if seqNode == nil || seqNode.Kind != yaml.SequenceNode {
		return seen, false
	}
	for i, item := range seqNode.Content {
		if nameNode := findYAMLMapValue(item, "name"); nameNode != nil && nameNode.Value == baseName {
			seen++
			if seen == wantIndex {
				seqNode.Content = append(seqNode.Content[:i], seqNode.Content[i+1:]...)
				return seen, true
			}
		}
		if children := findYAMLMapValue(item, "children"); children != nil {
			newSeen, removed := removeYAMLResourceAtIndex(children, baseName, wantIndex, seen)
			seen = newSeen
			if removed {
				return seen, true
			}
		}
	}
	return seen, false
}

// setYAMLMapValue overwrites key's existing value node in place (preserving
// its position and any comments attached elsewhere in the document), or
// appends a new key/value pair when key isn't already present.
func setYAMLMapValue(mapNode *yaml.Node, key string, val interface{}) {
	if mapNode == nil || mapNode.Kind != yaml.MappingNode {
		return
	}
	newVal := &yaml.Node{}
	_ = newVal.Encode(val)

	for i := 0; i+1 < len(mapNode.Content); i += 2 {
		if mapNode.Content[i].Value == key {
			mapNode.Content[i+1] = newVal
			return
		}
	}
	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Value: key}
	mapNode.Content = append(mapNode.Content, keyNode, newVal)
}
