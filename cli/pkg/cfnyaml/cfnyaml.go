// Package cfnyaml turns a CloudFormation template written in YAML into the
// JSON form of the same template, which is what every reader here parses.
package cfnyaml

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// brokenTemplate recognizes a template whose YAML doesn't parse, so its
// error is about the template and not about some other format.
var (
	brokenResources = regexp.MustCompile(`(?m)^["']?Resources["']?\s*:`)
	brokenType      = regexp.MustCompile(`(?m)^\s+["']?Type["']?\s*:\s*["']?AWS::`)
)

// LoopPrefix starts the key of a Fn::ForEach loop, which takes the place of
// a resource or a property.
const LoopPrefix = "Fn::ForEach::"

// Is reports whether data is a CloudFormation or SAM template in YAML: not
// JSON, with a top-level "Resources" map (capital R, never this tool's own
// "resources") that has an "AWS::..." type or a loop in it.
func Is(data []byte) bool {
	if !bytes.Contains(data, []byte("Resources")) || !bytes.Contains(data, []byte("AWS::")) || json.Valid(data) {
		return false
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return brokenResources.Match(data) && brokenType.Match(data)
	}
	if len(doc.Content) == 0 {
		return false
	}
	resources := child(doc.Content[0], "Resources")
	if resources == nil || resources.Kind != yaml.MappingNode {
		return false
	}
	for i := 1; i < len(resources.Content); i += 2 {
		if strings.HasPrefix(resources.Content[i-1].Value, LoopPrefix) {
			return true
		}
		if t := child(resources.Content[i], "Type"); t != nil && strings.HasPrefix(t.Value, "AWS::") {
			return true
		}
	}
	return false
}

func child(n *yaml.Node, key string) *yaml.Node {
	if n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// ReadFile reads a template in either form and returns its JSON.
func ReadFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil || !Is(data) {
		return data, err
	}
	return ToJSON(data)
}

// ToJSON converts a YAML template to JSON. The short tags become the
// functions they stand for (!Ref x is {"Ref": "x"}, !GetAtt a.b is
// {"Fn::GetAtt": ["a", "b"]}). What CloudFormation doesn't take in a
// template (aliases, merge keys, repeated keys) is an error with its line.
func ToJSON(data []byte) ([]byte, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, invalid(err)
	}
	var next yaml.Node
	switch err := dec.Decode(&next); {
	case errors.Is(err, io.EOF):
	case err != nil:
		return nil, invalid(err)
	case len(next.Content) > 0 && next.Content[0].ShortTag() != "!!null":
		return nil, errAt(next.Content[0], "a second YAML document starts here, and a CloudFormation template is only one")
	}
	if len(doc.Content) == 0 {
		return nil, i18n.Errorf("the CloudFormation template is empty")
	}
	v, err := convert(doc.Content[0])
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

func invalid(err error) error {
	return i18n.Errorf("the CloudFormation template isn't valid YAML: %s", strings.TrimPrefix(err.Error(), "yaml: "))
}

func errAt(n *yaml.Node, format string, args ...any) error {
	return i18n.Errorf("CloudFormation template, line %d: %s", n.Line, i18n.N(format, args...))
}

func convert(n *yaml.Node) (any, error) {
	if n.Kind == yaml.AliasNode {
		return nil, errAt(n, "CloudFormation doesn't support YAML aliases (*%s)", n.Value)
	}
	// "!" alone is YAML's own way to say "a string".
	if tag := n.Tag; len(tag) > 1 && tag[0] == '!' && tag[1] != '!' {
		return function(n, tag[1:])
	}
	switch n.ShortTag() {
	case "!!binary", "!!omap", "!!pairs", "!!set":
		return nil, errAt(n, "CloudFormation doesn't support the YAML tag %s", n.ShortTag())
	}
	return plain(n)
}

// function converts a short tag. Any name is accepted, so a function AWS
// adds later reads like the ones that aren't resolved today.
func function(n *yaml.Node, name string) (any, error) {
	key := "Fn::" + name
	if name == "Ref" || name == "Condition" {
		key = name
	}
	var arg any = n.Value // a short tag's scalar is always a string
	if n.Kind != yaml.ScalarNode {
		var err error
		if arg, err = plain(n); err != nil {
			return nil, err
		}
	}
	return call(key, arg), nil
}

func call(key string, arg any) map[string]any {
	// JSON templates only have the list form of GetAtt. The attribute may
	// have dots of its own (Nested.Outputs.Url).
	if s, ok := arg.(string); ok && key == "Fn::GetAtt" {
		if id, attribute, ok := strings.Cut(s, "."); ok {
			arg = []any{id, attribute}
		}
	}
	return map[string]any{key: arg}
}

func plain(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			v, err := convert(c)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.MappingNode:
		out := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			switch {
			case k.Kind != yaml.ScalarNode:
				return nil, errAt(k, "a key has to be plain text")
			case k.ShortTag() == "!!merge":
				return nil, errAt(k, "CloudFormation doesn't support YAML merge keys (<<)")
			}
			if _, dup := out[k.Value]; dup {
				return nil, errAt(k, "%q is repeated in the same block", k.Value)
			}
			v, err := convert(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			out[k.Value] = v
		}
		if arg, ok := out["Fn::GetAtt"]; ok && len(out) == 1 {
			return call("Fn::GetAtt", arg), nil
		}
		return out, nil
	}
	return scalar(n)
}

var (
	jsonNumber  = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][-+]?[0-9]+)?$`)
	leadingZero = regexp.MustCompile(`^[-+]?0[0-9_]`)
)

// scalar keeps a value as written whenever reading it as a number would
// change it: an account ID that starts with 0, or version 1.30, which as a
// number is 1.3. A date (2012-10-17) stays text too.
func scalar(n *yaml.Node) (any, error) {
	switch n.ShortTag() {
	case "!!null":
		return nil, nil
	case "!!bool":
		return strings.EqualFold(n.Value, "true"), nil
	case "!!int", "!!float":
		if leadingZero.MatchString(n.Value) {
			return n.Value, nil
		}
		if jsonNumber.MatchString(n.Value) {
			if strings.Contains(n.Value, ".") && strings.HasSuffix(n.Value, "0") {
				return n.Value, nil
			}
			return json.Number(n.Value), nil
		}
		var f float64
		if err := n.Decode(&f); err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return n.Value, nil
		}
		return json.Number(strconv.FormatFloat(f, 'f', -1, 64)), nil
	}
	if n.Style == 0 {
		// YAML 1.1 booleans, which this YAML 1.2 library reads as text.
		switch n.Value {
		case "yes", "Yes", "YES", "on", "On", "ON":
			return true, nil
		case "no", "No", "NO", "off", "Off", "OFF":
			return false, nil
		}
	}
	return n.Value, nil
}
