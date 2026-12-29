package writeback

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"gopkg.in/yaml.v3"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// tryPatchAtmosVars is the Atmos analogue of tryPatchTerragruntInputs: a
// component module attribute set to `var.<varName>`, with the real value
// supplied by the owning stack's YAML under
// `components.terraform.<component>.vars.<varName>`. stackPath is the
// "<stack>/<component>" label pkg/parser/atmos.go records as StackPath.
//
// Only a value declared *directly* in the stack file is patched — a var
// pulled in through Atmos's `import:` (a catalog or mixin file) is reported
// as a skip naming where to look, never chased across the import chain
// (same limit the static parser itself accepts). The value node is edited
// in place so the file's other keys, order and comments survive.
//
// A non-empty first return is the path (relative to the Atmos root) that
// was written; otherwise reason explains why nothing was.
func tryPatchAtmosVars(atmosRoot, stackPath, varName string, newValue cty.Value) (writtenRel string, reason string, err error) {
	slash := strings.LastIndex(stackPath, "/")
	if slash <= 0 {
		return "", i18n.N("StackPath %q isn't a <stack>/<component> pair", stackPath), nil
	}
	stack, component := stackPath[:slash], stackPath[slash+1:]

	stacksBase := atmosStacksBasePath(atmosRoot)
	var stackFile string
	for _, ext := range []string{".yaml", ".yml"} {
		candidate := filepath.Join(atmosRoot, stacksBase, filepath.FromSlash(stack)+ext)
		if _, statErr := os.Stat(candidate); statErr == nil {
			stackFile = candidate
			break
		}
	}
	if stackFile == "" {
		return "", i18n.N("no %s.yaml/.yml found under %s/", stack, stacksBase), nil
	}

	src, err := os.ReadFile(stackFile)
	if err != nil {
		return "", "", err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return "", "", i18n.Errorf("parse %s: %w", stackFile, err)
	}
	if len(doc.Content) == 0 {
		return "", i18n.N("%s is empty", filepath.Base(stackFile)), nil
	}
	root := doc.Content[0]

	varsNode := findYAMLMapValue(
		findYAMLMapValue(
			findYAMLMapValue(
				findYAMLMapValue(root, "components"),
				"terraform"),
			component),
		"vars")
	if varsNode == nil || varsNode.Kind != yaml.MappingNode {
		return "", i18n.N("no components.terraform.%s.vars block declared directly in %s — the value may come from an import: (a catalog/mixin file); edit that by hand", component, filepath.Base(stackFile)), nil
	}
	valNode := findYAMLMapValue(varsNode, varName)
	if valNode == nil {
		return "", i18n.N("components.terraform.%s.vars in %s has no %q key — it may be set via an import:; edit that by hand", component, filepath.Base(stackFile), varName), nil
	}
	if valNode.Kind != yaml.ScalarNode {
		return "", i18n.N("components.terraform.%s.vars.%s in %s isn't a plain scalar — apply this change by hand", component, varName, filepath.Base(stackFile)), nil
	}

	patched, spliceReason, err := spliceYAMLScalar(src, valNode, newValue)
	if err != nil {
		return "", "", err
	}
	if spliceReason != "" {
		return "", i18n.N("components.terraform.%s.vars.%s in %s: %s", component, varName, filepath.Base(stackFile), spliceReason), nil
	}
	if err := os.WriteFile(stackFile, patched, 0o644); err != nil {
		return "", "", err
	}

	rel, relErr := filepath.Rel(atmosRoot, stackFile)
	if relErr != nil {
		rel = stackFile
	}
	return rel, "", nil
}

// spliceYAMLScalar replaces just the scalar token at node.Line/node.Column
// with the YAML rendering of v, leaving the rest of src (indentation, key
// order, comments, blank lines) byte-for-byte — yaml.v3's own marshaller
// can't do that (it drops blank lines and normalises style). A block scalar
// (`|` / `>`, multi-line) is refused rather than mangled.
func spliceYAMLScalar(src []byte, node *yaml.Node, v cty.Value) (out []byte, reason string, err error) {
	if node.Style == yaml.LiteralStyle || node.Style == yaml.FoldedStyle {
		return nil, i18n.N("value is a block scalar (| or >) — apply this change by hand"), nil
	}
	lines := bytes.Split(src, []byte("\n"))
	li := node.Line - 1
	if li < 0 || li >= len(lines) {
		return nil, "", i18n.Errorf("value line %d out of range (%d lines)", node.Line, len(lines))
	}
	line := lines[li]
	col := node.Column - 1 // 0-based; points at the value token's first char (opening quote included)
	if col < 0 || col > len(line) {
		return nil, "", i18n.Errorf("value column %d out of range on line %d", node.Column, node.Line)
	}

	oldLen := len(node.Value)
	if node.Style == yaml.DoubleQuotedStyle || node.Style == yaml.SingleQuotedStyle {
		oldLen += 2 // the surrounding quote pair
	}
	if col+oldLen > len(line) {
		// The parsed value doesn't line up with the source (an escape,
		// a folded plain scalar wrapping to the next line) — don't guess.
		return nil, i18n.N("could not locate the value token in the source — apply this change by hand"), nil
	}

	newTok := yamlScalarToken(v, node.Style)
	var buf bytes.Buffer
	buf.Write(line[:col])
	buf.WriteString(newTok)
	buf.Write(line[col+oldLen:])
	lines[li] = buf.Bytes()
	return bytes.Join(lines, []byte("\n")), "", nil
}

// yamlScalarToken renders v as a YAML scalar token, keeping the original
// node's quoting style for strings when it had one (minimal diff); numbers
// and bools are always bare.
func yamlScalarToken(v cty.Value, origStyle yaml.Style) string {
	switch v.Type() {
	case cty.Bool:
		if v.True() {
			return "true"
		}
		return "false"
	case cty.Number:
		bf := v.AsBigFloat()
		if bf.IsInt() {
			return bf.Text('f', 0)
		}
		return bf.Text('f', -1)
	default: // cty.String
		s := v.AsString()
		quoted := strconv.Quote(s)
		switch {
		case origStyle == yaml.SingleQuotedStyle && !strings.ContainsAny(s, "'\n"):
			return "'" + s + "'"
		case origStyle == yaml.DoubleQuotedStyle:
			return quoted
		case yamlNeedsQuote(s):
			return quoted
		default:
			return s
		}
	}
}

// yamlNeedsQuote reports whether s can't be written as a bare YAML plain
// scalar — conservative: anything outside a simple identifier/version/path
// shape gets quoted.
func yamlNeedsQuote(s string) bool {
	if s == "" {
		return true
	}
	if strings.TrimSpace(s) != s {
		return true
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '_' || r == '/' || r == '+':
		default:
			return true
		}
	}
	// A leading char YAML would misread as an indicator.
	switch s[0] {
	case '-', '?', ':', '@', '`', '"', '\'', '#', '&', '*', '!', '|', '>', '%', '[', ']', '{', '}', ',':
		return true
	}
	return false
}

// atmosStacksBasePath reads stacks.base_path from the Atmos root's
// atmos.yaml/atmos.yml, falling back to Atmos's own default ("stacks").
func atmosStacksBasePath(atmosRoot string) string {
	for _, name := range []string{"atmos.yaml", "atmos.yml"} {
		data, err := os.ReadFile(filepath.Join(atmosRoot, name))
		if err != nil {
			continue
		}
		var f struct {
			Stacks struct {
				BasePath string `yaml:"base_path"`
			} `yaml:"stacks"`
		}
		if yaml.Unmarshal(data, &f) == nil && f.Stacks.BasePath != "" {
			return f.Stacks.BasePath
		}
		break
	}
	return "stacks"
}
