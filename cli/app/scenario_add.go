package app

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// An "add" entry is a resource someone types by hand, so a field this tool
// doesn't have is an error there: ignored, the resource would be priced as
// if the line weren't in the file (10 Kinesis shards at the price of one).

// resourceFields are the field names of a resource in this tool's own schema.
var resourceFields = func() map[string]bool {
	out := map[string]bool{}
	t := reflect.TypeOf(model.Resource{})
	for i := range t.NumField() {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ","); name != "" && name != "-" {
			out[name] = true
		}
	}
	return out
}()

// checkResourceFields reports the first field of a declared resource (or of
// its children) that doesn't exist, with the names it may have meant.
func checkResourceFields(fields map[string]any) error {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if resourceFields[k] {
			continue
		}
		if similar := similarResourceFields(k); len(similar) > 0 {
			return i18n.Errorf("add: unknown field %q; did you mean %s?", k, strings.Join(similar, ", "))
		}
		return i18n.Errorf("add: unknown field %q; the names are the ones --export json shows on a resource of that type", k)
	}
	children, _ := fields["children"].([]any)
	for _, c := range children {
		if child, ok := c.(map[string]any); ok {
			if err := checkResourceFields(child); err != nil {
				return err
			}
		}
	}
	return nil
}

// similarResourceFields are the fields whose name contains key
// (kinesis_stream_shard_count for shard_count), up to 5.
func similarResourceFields(key string) []string {
	if len(key) < 3 {
		return nil
	}
	var out []string
	for f := range resourceFields {
		if strings.Contains(f, strings.ToLower(key)) {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out[:min(len(out), 5)]
}

// checkScenarioAddFields applies checkResourceFields to every add entry of a
// scenario file. It reads the raw YAML: once decoded, an unknown field is
// already gone.
func checkScenarioAddFields(data []byte) error {
	var raw struct {
		Changes []struct {
			Add map[string]any `yaml:"add"`
		} `yaml:"changes"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return err
	}
	for i, c := range raw.Changes {
		if err := checkResourceFields(c.Add); err != nil {
			return i18n.Errorf("entry %d: %w", i+1, err)
		}
	}
	return nil
}

// resourceFromFields decodes a resource an MCP client declared, with the
// same names and rules as a scenario file's add entry.
func resourceFromFields(fields map[string]any) (*model.Resource, error) {
	if err := checkResourceFields(fields); err != nil {
		return nil, err
	}
	// JSON is YAML: the decoder and field names are the file's.
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, i18n.Errorf("add: %w", err)
	}
	var r model.Resource
	if err := yaml.Unmarshal(raw, &r); err != nil {
		return nil, i18n.Errorf("add: a field has the wrong kind of value: %s", strings.TrimPrefix(err.Error(), "yaml: unmarshal errors:\n  line 1: "))
	}
	return &r, nil
}
