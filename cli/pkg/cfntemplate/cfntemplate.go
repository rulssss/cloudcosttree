// Package cfntemplate works out the parts of a CloudFormation template that
// are known before a deploy, so every reader gets plain resources: the
// Fn::ForEach loops, the values that come from Mappings or from putting text
// together, the parameters that are lists, and the real resources that the
// SAM ones (AWS::Serverless::*) become.
package cfntemplate

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cfnyaml"
)

// Template is an expanded template.
type Template struct {
	JSON []byte
	// Params has the value of each parameter that has one. A list is a
	// []any, the way a Ref to it gives it.
	Params map[string]any
	// UnreadLoops names, sorted, the loops whose collection isn't known
	// before the deploy.
	UnreadLoops []string
}

// maxExpanded limits what the loops of a template may add, in bytes, more
// or less. CloudFormation takes templates of up to 1 MB and 500 resources;
// a few nested loops can ask for more than any computer has.
const maxExpanded = 16 << 20

// ForPrices expands a template (JSON) with its parameters' values: those of
// overrides first, then the defaults. A loop that can't be read is left out.
func ForPrices(data []byte, overrides map[string]any) (Template, error) {
	return expand(data, overrides, false)
}

// ReadForPolicies reads a template file, JSON or YAML, for the IAM side.
// There a parameter's default is no reason to narrow a policy, since the
// deploy may use another value: it only gives the collection of a loop. And
// a loop that can't be read stays once, with its variable, because the
// permissions it needs don't depend on how many times it repeats.
func ReadForPolicies(path string) (Template, error) {
	data, err := cfnyaml.ReadFile(path)
	if err != nil {
		return Template{}, err
	}
	return expand(data, nil, true)
}

// IsUnreadKey reports whether a property's name still has the variable of a
// loop that couldn't be read.
func IsUnreadKey(name string) bool {
	return strings.Contains(name, "${") || strings.Contains(name, "&{")
}

type expander struct {
	mappings   map[string]any
	loopValues map[string]any // what a Ref gives in a loop's collection
	values     map[string]any // what a Ref gives anywhere else
	keepUnread bool
	unread     map[string]bool
	left       int
}

func expand(data []byte, overrides map[string]any, policies bool) (Template, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return Template{}, err
	}
	declared, _ := doc["Parameters"].(map[string]any)
	params, known := parameters(declared, overrides)
	resources, ok := doc["Resources"].(map[string]any)
	if !ok {
		return Template{JSON: data, Params: params}, nil
	}
	e := &expander{loopValues: known, values: known, keepUnread: policies, unread: map[string]bool{}, left: maxExpanded}
	e.mappings, _ = doc["Mappings"].(map[string]any)
	if policies {
		e.values = nil
	}
	expanded, err := e.loops(resources)
	if err != nil {
		return Template{}, err
	}
	samGlobals(doc["Globals"], expanded)
	stages := computedStageNames(expanded)
	plain := e.functions(expanded, false).(map[string]any)
	globals, _ := e.functions(doc["Globals"], false).(map[string]any)
	doc["Resources"] = sam(plain, globals, e.values, stages, policies)
	out, err := json.Marshal(doc)
	if err != nil {
		return Template{}, err
	}
	t := Template{JSON: out, Params: params}
	for name := range e.unread {
		t.UnreadLoops = append(t.UnreadLoops, name)
	}
	sort.Strings(t.UnreadLoops)
	return t, nil
}

// parameters returns each parameter's value, and apart those that are the
// value a Ref gives: an AWS::SSM::Parameter::Value parameter holds the name
// of the parameter where the value is.
func parameters(declared, overrides map[string]any) (all, known map[string]any) {
	all, known = map[string]any{}, map[string]any{}
	set := func(name string, v any) {
		p, _ := declared[name].(map[string]any)
		kind, _ := p["Type"].(string)
		if kind == "CommaDelimitedList" || strings.HasPrefix(kind, "List<") {
			v = list(v)
		}
		all[name] = plainNumbers(v)
		if !strings.HasPrefix(kind, "AWS::SSM::Parameter::Value<") {
			known[name] = all[name]
		}
	}
	for name, p := range declared {
		if p, ok := p.(map[string]any); ok && p["Default"] != nil {
			set(name, p["Default"])
		}
	}
	for name, v := range overrides {
		set(name, v)
	}
	return all, known
}

// list turns the text of a list parameter ("a, b") into the list a Ref to it
// gives. Blank text is left as it is: AWS makes it a list with
// one empty text, which no resource can use.
func list(v any) any {
	s, ok := text(v)
	if !ok || strings.TrimSpace(s) == "" {
		return v
	}
	parts := strings.Split(s, ",")
	out := make([]any, len(parts))
	for i, p := range parts {
		out[i] = strings.TrimSpace(p)
	}
	return out
}

// plainNumbers undoes UseNumber: the template's readers expect a float64.
func plainNumbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f
		}
		return v.String()
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = plainNumbers(v[i])
		}
		return out
	}
	return v
}

func text(v any) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(v), true
	}
	return "", false
}

// isNoValue recognizes {"Ref": "AWS::NoValue"}, which stands for "as if this
// weren't here".
func isNoValue(v any) bool {
	m, ok := v.(map[string]any)
	return ok && len(m) == 1 && m["Ref"] == "AWS::NoValue"
}
