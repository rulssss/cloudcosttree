package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// skillFiles reads every skill of the plugin, by path. A copy of cli/ alone
// (scripts/check-core-purity.sh) has no plugin to check.
func skillFiles(t *testing.T) map[string]string {
	t.Helper()
	const dir = "../../plugins/cloudcosttree/skills"
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		t.Skip("no plugins/ beside cli/")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*", "SKILL.md"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("skills = %v, %v; want at least one", paths, err)
	}
	out := map[string]string{}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out[p] = string(raw)
	}
	return out
}

// The skills name the server's tools and parameters in prose, where a rename
// would go unnoticed until an assistant calls something that isn't there.
func TestSkillsNameRealToolsAndParameters(t *testing.T) {
	skills := skillFiles(t)
	list, err := connectMCPTestClient(t).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, tool := range list.Tools {
		known[tool.Name] = true
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Properties map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		for name := range schema.Properties {
			known[name] = true
		}
	}
	identifier := regexp.MustCompile("`([a-z]+(?:_[a-z]+)+)`")
	for path, body := range skills {
		found := identifier.FindAllStringSubmatch(body, -1)
		if len(found) == 0 {
			t.Errorf("%s names no tool", path)
		}
		for _, m := range found {
			if !known[m[1]] {
				t.Errorf("%s names %q, which is no tool or parameter of the MCP server", path, m[1])
			}
		}
	}
}

// The frontmatter keeps to the Agent Skills standard (agentskills.io), so
// the skills load in any assistant that follows it, not only Claude Code.
func TestSkillsFollowTheOpenStandard(t *testing.T) {
	for path, body := range skillFiles(t) {
		parts := strings.SplitN(body, "---\n", 3)
		if len(parts) != 3 || parts[0] != "" {
			t.Fatalf("%s has no frontmatter", path)
		}
		var front struct {
			Name          string `yaml:"name"`
			Description   string `yaml:"description"`
			License       string `yaml:"license"`
			Compatibility string `yaml:"compatibility"`
		}
		dec := yaml.NewDecoder(strings.NewReader(parts[1]))
		dec.KnownFields(true)
		if err := dec.Decode(&front); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		if front.Name != filepath.Base(filepath.Dir(path)) || len(front.Name) > 64 {
			t.Errorf("%s: name %q must be its folder's", path, front.Name)
		}
		if n := len(front.Description); n == 0 || n > 1024 {
			t.Errorf("%s: description has %d characters, the limit is 1024", path, n)
		}
		if n := len(front.Compatibility); n > 500 {
			t.Errorf("%s: compatibility has %d characters, the limit is 500", path, n)
		}
	}
}

// Claude Code (and Codex, which reads the same files) and Cursor each have
// their own copy of the plugin's manifests: they say the same and point to the
// one folder with the skills.
func TestPluginManifestsAgree(t *testing.T) {
	skillFiles(t) // skips without plugins/
	const root = "../.."
	type marketplace struct {
		Name    string `json:"name"`
		Plugins []struct {
			Name        string `json:"name"`
			Source      string `json:"source"`
			Description string `json:"description"`
		} `json:"plugins"`
	}
	read := func(path string, into any) {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	manifests := map[string]map[string]any{}
	markets := map[string]marketplace{}
	for _, dir := range []string{".claude-plugin", ".cursor-plugin"} {
		var m marketplace
		read(filepath.Join(root, dir, "marketplace.json"), &m)
		if len(m.Plugins) != 1 {
			t.Fatalf("%s lists %d plugins, want 1", dir, len(m.Plugins))
		}
		p := m.Plugins[0]
		var manifest map[string]any
		read(filepath.Join(root, p.Source, dir, "plugin.json"), &manifest)
		if manifest["name"] != p.Name || manifest["description"] != p.Description {
			t.Errorf("%s: the marketplace and plugin.json differ in name or description", dir)
		}
		// Only Claude's format takes a url in the author.
		if author, ok := manifest["author"].(map[string]any); ok {
			delete(author, "url")
		}
		// Codex wants the leading "./"; Cursor's own files have none.
		m.Plugins[0].Source = filepath.Clean(p.Source)
		manifests[dir], markets[dir] = manifest, m
	}
	if a, b := manifests[".claude-plugin"], manifests[".cursor-plugin"]; !reflect.DeepEqual(a, b) {
		t.Errorf("plugin.json differs:\nclaude %v\ncursor %v", a, b)
	}
	if a, b := markets[".claude-plugin"], markets[".cursor-plugin"]; !reflect.DeepEqual(a, b) {
		t.Errorf("marketplace.json differs:\nclaude %v\ncursor %v", a, b)
	}
}
