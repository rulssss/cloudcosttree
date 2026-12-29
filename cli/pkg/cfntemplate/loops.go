package cfntemplate

import (
	"sort"
	"strings"
	"unicode"

	"github.com/rulssss/cloudcosttree/cli/pkg/cfnyaml"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// loops replaces every Fn::ForEach in v with what it gives, the outer ones
// first: an inner collection may use the outer variable.
func (e *expander) loops(v any) (any, error) {
	switch v := v.(type) {
	case []any:
		out := make([]any, len(v))
		for i := range v {
			var err error
			if out[i], err = e.loops(v[i]); err != nil {
				return nil, err
			}
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(v))
		for _, key := range sortedKeys(v) {
			if !strings.HasPrefix(key, cfnyaml.LoopPrefix) {
				value, err := e.loops(v[key])
				if err != nil {
					return nil, err
				}
				if err := add(out, key, value); err != nil {
					return nil, err
				}
				continue
			}
			if err := e.loop(out, key, v[key]); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return v, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func add(out map[string]any, key string, value any) error {
	if _, dup := out[key]; dup {
		return i18n.Errorf("the template's Fn::ForEach loops give %q more than once", key)
	}
	out[key] = value
	return nil
}

// loop adds to out what one Fn::ForEach gives.
func (e *expander) loop(out map[string]any, name string, arg any) error {
	parts, _ := arg.([]any)
	if len(parts) != 3 {
		return i18n.Errorf("%s needs a list of three: the variable, the collection and what to repeat", name)
	}
	variable, _ := parts[0].(string)
	body, ok := parts[2].(map[string]any)
	if !ok || variable == "" {
		return i18n.Errorf("%s needs a list of three: the variable, the collection and what to repeat", name)
	}
	var rounds []replacer
	if items, ok := e.collection(parts[1]); ok {
		for _, item := range items {
			rounds = append(rounds, replacer{variable: variable, item: item})
		}
	} else {
		e.unread[name] = true
		if e.keepUnread {
			rounds = []replacer{{variable: variable, unread: true}}
		}
	}
	for _, r := range rounds {
		r.left = &e.left
		one := r.replace(body)
		if e.left < 0 {
			return i18n.Errorf("the template's Fn::ForEach loops give more than CloudFormation accepts in a template")
		}
		expanded, err := e.loops(one)
		if err != nil {
			return err
		}
		m := expanded.(map[string]any)
		for _, key := range sortedKeys(m) {
			if err := add(out, key, m[key]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *expander) collection(v any) ([]any, bool) {
	known, ok := eval(v, e.mappings, e.loopValues)
	if !ok {
		return nil, false
	}
	items, ok := known.([]any)
	for _, item := range items {
		if _, isText := text(item); !isText {
			return nil, false
		}
	}
	return items, ok
}

// replacer puts one item of a collection in the place of the variable.
type replacer struct {
	variable string
	item     any
	// unread leaves the variable, as a function: a text that has it must
	// not pass for a literal one.
	unread bool
	left   *int
}

func (r replacer) replace(v any) any {
	*r.left -= 8
	if *r.left < 0 {
		return v
	}
	switch v := v.(type) {
	case string:
		s, has := r.text(v)
		if has && r.unread {
			return map[string]any{"Fn::Sub": v}
		}
		return s
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = r.replace(v[i])
		}
		return out
	case map[string]any:
		if len(v) == 1 && v["Ref"] == r.variable {
			if r.unread {
				return v
			}
			return r.item
		}
		out := make(map[string]any, len(v))
		for key, value := range v {
			name, _ := r.text(key)
			if s, ok := value.(string); ok && r.unread && key == "Fn::Sub" {
				out[name] = s
				continue
			}
			out[name] = r.replace(value)
		}
		return out
	}
	return v
}

// text replaces ${Variable} with the item and &{Variable} with its letters
// and digits, all a logical ID takes.
func (r replacer) text(s string) (out string, has bool) {
	whole, letters := "${"+r.variable+"}", "&{"+r.variable+"}"
	if has = strings.Contains(s, whole) || strings.Contains(s, letters); has && !r.unread {
		item, _ := text(r.item)
		if *r.left -= strings.Count(s, "{") * len(item); *r.left < 0 {
			return s, has
		}
		s = strings.NewReplacer(whole, item, letters, onlyLetters(item)).Replace(s)
	}
	*r.left -= len(s)
	return s, has
}

func onlyLetters(s string) string {
	return strings.Map(func(c rune) rune {
		if c < unicode.MaxASCII && (unicode.IsLetter(c) || unicode.IsDigit(c)) {
			return c
		}
		return -1
	}, s)
}
