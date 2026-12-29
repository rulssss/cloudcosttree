package cfntemplate

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// functions replaces every function in v whose result is known, and takes
// out what is set to AWS::NoValue. args says v is a function's argument,
// where AWS::NoValue has to stay (Fn::If has three places).
func (e *expander) functions(v any, args bool) any {
	switch v := v.(type) {
	case []any:
		out := make([]any, 0, len(v))
		for _, item := range v {
			if item = e.functions(item, args); args || !isNoValue(item) {
				out = append(out, item)
			}
		}
		return out
	case map[string]any:
		if name, arg, ok := function(v); ok {
			if name == "Fn::If" {
				arg = e.branches(arg)
			} else {
				arg = e.functions(arg, true)
			}
			if result, ok := call(name, arg, e.mappings, e.values); ok {
				return result
			}
			return map[string]any{name: arg}
		}
		out := make(map[string]any, len(v))
		for key, value := range v {
			if value = e.functions(value, false); args || !isNoValue(value) {
				out[key] = value
			}
		}
		return out
	}
	return v
}

func (e *expander) branches(arg any) any {
	list, ok := arg.([]any)
	if !ok {
		return arg
	}
	out := make([]any, len(list))
	for i := range list {
		out[i] = e.functions(list[i], false)
	}
	return out
}

func function(m map[string]any) (name string, arg any, ok bool) {
	if len(m) != 1 {
		return "", nil, false
	}
	for name, arg = range m {
	}
	return name, arg, name == "Ref" || strings.HasPrefix(name, "Fn::")
}

// eval returns the value of v when nothing in it depends on the deploy.
func eval(v any, mappings, values map[string]any) (any, bool) {
	switch v := v.(type) {
	case []any:
		out := make([]any, len(v))
		for i := range v {
			var ok bool
			if out[i], ok = eval(v[i], mappings, values); !ok {
				return nil, false
			}
		}
		return out, true
	case map[string]any:
		name, arg, ok := function(v)
		if !ok {
			return nil, false
		}
		if name == "Ref" {
			id, _ := arg.(string)
			value, ok := values[id]
			return value, ok
		}
		result, ok := call(name, arg, mappings, values)
		if !ok {
			return nil, false
		}
		return literal(result, mappings, values)
	}
	_, ok := text(v)
	return v, ok
}

// literal is eval for a function's result, which can be another expression
// (the DefaultValue of a FindInMap, the item a Select picks).
func literal(v any, mappings, values map[string]any) (any, bool) {
	if isNoValue(v) {
		return nil, false
	}
	return eval(v, mappings, values)
}

func evalText(v any, mappings, values map[string]any) (string, bool) {
	known, ok := eval(v, mappings, values)
	if !ok {
		return "", false
	}
	return text(known)
}

// call returns what a function gives, or false when that isn't known or it
// is one that isn't worked out here.
func call(name string, arg any, mappings, values map[string]any) (any, bool) {
	args, _ := arg.([]any)
	switch {
	case name == "Fn::FindInMap" && (len(args) == 3 || len(args) == 4):
		return findInMap(args, mappings, values)
	case name == "Fn::Sub":
		return sub(arg, mappings, values)
	case name == "Fn::Join" && len(args) == 2:
		sep, isText := args[0].(string)
		known, ok := eval(args[1], mappings, values)
		items, isList := known.([]any)
		if !ok || !isText || !isList {
			return nil, false
		}
		parts := make([]string, len(items))
		for i := range items {
			if parts[i], ok = text(items[i]); !ok {
				return nil, false
			}
		}
		return strings.Join(parts, sep), true
	case name == "Fn::Split" && len(args) == 2:
		sep, _ := args[0].(string)
		s, ok := evalText(args[1], mappings, values)
		if !ok || sep == "" {
			return nil, false
		}
		parts := strings.Split(s, sep)
		out := make([]any, len(parts))
		for i := range parts {
			out[i] = parts[i]
		}
		return out, true
	case name == "Fn::Select" && len(args) == 2:
		index, ok := evalText(args[0], mappings, values)
		i, err := strconv.Atoi(index)
		items, isList := items(args[1], mappings, values)
		if !ok || err != nil || !isList || i < 0 || i >= len(items) {
			return nil, false
		}
		return items[i], true
	case name == "Fn::Length":
		items, ok := items(arg, mappings, values)
		if !ok {
			return nil, false
		}
		return json.Number(strconv.Itoa(len(items))), true
	}
	return nil, false
}

// items returns a list whose items may not be known themselves.
func items(v any, mappings, values map[string]any) ([]any, bool) {
	if list, ok := v.([]any); ok {
		for _, item := range list {
			if isNoValue(item) {
				return nil, false
			}
		}
		return list, true
	}
	known, ok := eval(v, mappings, values)
	list, isList := known.([]any)
	return list, ok && isList
}

func findInMap(args []any, mappings, values map[string]any) (any, bool) {
	var keys [3]string
	for i := range keys {
		var ok bool
		if keys[i], ok = evalText(args[i], mappings, values); !ok {
			return nil, false
		}
	}
	if m, ok := mappings[keys[0]].(map[string]any); ok {
		top, _ := m[keys[1]].(map[string]any)
		if value, ok := top[keys[2]]; ok {
			return value, true
		}
	}
	if len(args) == 4 {
		options, _ := args[3].(map[string]any)
		value, ok := options["DefaultValue"]
		return value, ok
	}
	return nil, false
}

var variable = regexp.MustCompile(`\$\{([^}]*)\}`)

// sub is Fn::Sub: ${Name} is one of its own variables or a parameter, and
// ${!Name} is the text ${Name}.
func sub(arg any, mappings, values map[string]any) (any, bool) {
	format, ok := arg.(string)
	var own map[string]any
	if args, isList := arg.([]any); isList && len(args) == 2 {
		format, ok = args[0].(string)
		own, _ = args[1].(map[string]any)
	}
	if !ok {
		return nil, false
	}
	known := true
	out := variable.ReplaceAllStringFunc(format, func(match string) string {
		name := match[2 : len(match)-1]
		if strings.HasPrefix(name, "!") {
			return "${" + name[1:] + "}"
		}
		var v any = map[string]any{"Ref": name}
		if o, ok := own[name]; ok {
			v = o
		}
		s, ok := evalText(v, mappings, values)
		known = known && ok
		return s
	})
	return out, known
}
