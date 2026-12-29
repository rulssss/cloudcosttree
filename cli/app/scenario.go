package app

import (
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

// scenarioFile is the --scenario YAML shape: a list of entries, one per
// resource being changed — the multi-resource counterpart to a single
// --target run's flags. Each entry is exactly one of: a {target, flags}
// re-flag of an existing resource, an {add} of a brand-new one (declared
// with the same fields this tool's own YAML/JSON schema uses — type, name,
// instance_type, ...), or a {remove: true, target} deletion. See
// printAnalyzeUsage (help.go) for the documented example and
// pkg/tree.RunWhatIfScenario for
// how entries are applied (in file order, against the same evolving
// infrastructure).
type scenarioFile struct {
	Version string          `yaml:"version"`
	Changes []scenarioEntry `yaml:"changes"`
}

type scenarioEntry struct {
	Target string            `yaml:"target"`
	Flags  map[string]string `yaml:"flags"`
	Add    *model.Resource   `yaml:"add"`
	Remove bool              `yaml:"remove"`
}

// loadScenarioFile reads and validates a --scenario file into
// tree.TargetChanges, checking everything ValidateWhatIfFlagsSyntax checks
// for a single --target run (unknown flag key, malformed value, a
// --target-required flag on an entry with no target) for every entry —
// same fail-fast-before-a-possibly-slow-terraform-plan reasoning
// ValidateWhatIfFlagsSyntax's own doc comment explains, just looped across
// every entry instead of one flag set.
func loadScenarioFile(path string) ([]tree.TargetChange, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, i18n.Errorf("could not read scenario file %s: %w", path, err)
	}

	var file scenarioFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, i18n.Errorf("could not parse scenario file %s: %w", path, err)
	}
	if err := checkScenarioAddFields(data); err != nil {
		return nil, i18n.Errorf("scenario file %s: %w", path, err)
	}
	if len(file.Changes) == 0 {
		return nil, i18n.Errorf("scenario file %s declares no changes", path)
	}
	return scenarioEntriesToChanges(i18n.N("scenario file %s", path), file.Changes)
}

// scenarioEntriesToChanges validates scenario entries and converts them to
// tree.TargetChanges. source prefixes every error ("scenario file x.yaml",
// or the MCP what_if tool's own name), so the --scenario file and the MCP
// server validate changes with exactly the same rules.
func scenarioEntriesToChanges(source string, entries []scenarioEntry) ([]tree.TargetChange, error) {
	changes := make([]tree.TargetChange, 0, len(entries))
	for i, entry := range entries {
		label := entry.Target
		if label == "" {
			label = i18n.N("entry %d", i+1)
		}

		// add:/remove: are structural — mutually exclusive with each
		// other and with flags: (which re-flags a resource that already
		// exists), not just another kind of flag.
		modeCount := len(entry.Flags) + boolToInt(entry.Add != nil) + boolToInt(entry.Remove)
		if entry.Add != nil && entry.Remove {
			return nil, i18n.Errorf("%s: %s: add and remove are mutually exclusive", source, label)
		}

		switch {
		case entry.Remove:
			if len(entry.Flags) > 0 {
				return nil, i18n.Errorf("%s: %s: remove cannot be combined with flags", source, label)
			}
			if strings.TrimSpace(entry.Target) == "" {
				return nil, i18n.Errorf("%s: %s: remove requires a target", source, label)
			}
			changes = append(changes, tree.TargetChange{Target: entry.Target, Remove: true})

		case entry.Add != nil:
			if len(entry.Flags) > 0 {
				return nil, i18n.Errorf("%s: %s: add cannot be combined with flags", source, label)
			}
			if strings.TrimSpace(entry.Target) != "" {
				return nil, i18n.Errorf("%s: %s: add does not accept a target — the new resource's own name identifies it", source, label)
			}
			if strings.TrimSpace(entry.Add.Type) == "" {
				return nil, i18n.Errorf("%s: %s: add requires a resource type", source, label)
			}
			if strings.TrimSpace(entry.Add.Name) == "" {
				return nil, i18n.Errorf("%s: %s: add requires a resource name", source, label)
			}
			changes = append(changes, tree.TargetChange{Add: entry.Add})

		default:
			if modeCount == 0 {
				return nil, i18n.Errorf("%s: %s declares no flags", source, label)
			}
			for key := range entry.Flags {
				if !whatIfBooleanFlags[key] && !whatIfValueFlags[key] {
					return nil, i18n.Errorf("%s: %s: unknown what-if flag %q", source, label, key)
				}
			}
			if err := tree.ValidateWhatIfFlagsSyntax(entry.Flags, entry.Target); err != nil {
				return nil, i18n.Errorf("%s: %s: %w", source, label, err)
			}
			changes = append(changes, tree.TargetChange{Target: entry.Target, Flags: entry.Flags})
		}
	}
	return changes, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
