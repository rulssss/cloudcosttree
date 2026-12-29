package iam

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cfnyaml"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// cfnTemplate is the subset of a CloudFormation template this scanner
// reads: the Resources section's logical-id -> {Type, Properties} mapping.
// Mirrors pkg/parser/cloudformation.go's cfnTemplate/cfnResource shape. A
// YAML template is converted to its JSON form first (pkg/cfnyaml), the same
// as in the pricing path.
type cfnTemplate struct {
	Resources map[string]struct {
		Type       string                     `json:"Type"`
		Properties map[string]json.RawMessage `json:"Properties"`
	} `json:"Resources"`
}

// ScanCloudFormation reads a CloudFormation template (JSON or YAML) and returns one
// ResourceInstance per recognized (via cfnTypeToTerraform) resource, with
// Action ActionAll — a template alone carries no create/update/delete
// signal the way a change set would, so every resource is treated as
// needing its full CRUD action set, same as an HCL-only Terraform scan.
//
// Each resource's literal-scalar Properties land in ResourceInstance.Attrs
// (normalized keys, so `BucketName` is reachable as "bucketname"), giving
// arn.go a declared identifier to scope against. A property whose value is
// an intrinsic-function object ({"Ref": …}, {"Fn::GetAtt": …}) is skipped —
// not resolvable statically.
//
// ScanResult.Unmapped holds each CFN "Type" string this scanner found no
// Terraform equivalent for — either because Mappings genuinely has no entry
// for that AWS resource at all, or because CloudFormation models it as a
// property of another resource rather than its own Type (see
// cfnTypeToTerraform's doc comment for which of these are the latter,
// expected case).
func ScanCloudFormation(path string) (ScanResult, error) {
	data, err := cfnyaml.ReadFile(path)
	if err != nil {
		return ScanResult{}, i18n.Errorf("reading cloudformation template: %w", err)
	}

	var tmpl cfnTemplate
	if err := json.Unmarshal(data, &tmpl); err != nil {
		return ScanResult{}, i18n.Errorf("parsing cloudformation template: %w", err)
	}

	logicalIDs := make([]string, 0, len(tmpl.Resources))
	for id := range tmpl.Resources {
		logicalIDs = append(logicalIDs, id)
	}
	sort.Strings(logicalIDs)

	var out ScanResult
	seenUnmapped := make(map[string]struct{})
	for _, id := range logicalIDs {
		res := tmpl.Resources[id]
		if res.Type == "" {
			continue
		}
		tfType, ok := cfnTypeToTerraform[res.Type]
		if !ok {
			if _, dup := seenUnmapped[res.Type]; !dup {
				seenUnmapped[res.Type] = struct{}{}
				out.Unmapped = append(out.Unmapped, res.Type)
			}
			continue
		}
		out.Instances = append(out.Instances, ResourceInstance{
			Type:     tfType,
			Name:     id,
			Action:   ActionAll,
			Attrs:    cfnLiteralProps(res.Properties),
			Declared: cfnDeclaredProps(res.Properties),
			Roles:    cfnRoles(tmpl, res.Type, res.Properties),
		})
	}

	sort.Strings(out.Unmapped)
	return out, nil
}

// cfnDeclaredProps returns the normalized names of the Properties set to a
// non-empty value. An intrinsic ({"Ref": ...}, {"Fn::If": ...}) counts as
// set. A property that doesn't decode is still counted: absence is what
// gets inferred from, so a doubt never removes a name.
func cfnDeclaredProps(props map[string]json.RawMessage) map[string]bool {
	obj := make(map[string]interface{}, len(props))
	for k, raw := range props {
		var v interface{}
		if err := json.Unmarshal(raw, &v); err != nil {
			v = true
		}
		obj[k] = v
	}
	return declaredKeys(obj)
}

// cfnLiteralProps decodes the top-level Properties whose value is a JSON
// string (or number/bool) into the normalized Attrs map. An object or array
// value is otherwise dropped, EXCEPT: a nested object that's a genuine
// literal sub-block (not an intrinsic function like {"Ref": …} or
// {"Fn::GetAtt": …} — those have exactly one key spelled "Ref"/"Fn::*") has
// its own scalar children flattened in one level (e.g.
// AWS::Budgets::Budget's "Budget": {"BudgetName": "...", ...}), and a
// single-element array of such an object is treated the same way (a
// repeatable block declared just once, unambiguous). Never overwrites a
// key the top level already set. Only one level deep — a nested block
// inside a nested block is still dropped, same as before.
func cfnLiteralProps(props map[string]json.RawMessage) map[string]string {
	if len(props) == 0 {
		return nil
	}
	m := make(map[string]string)
	for k, raw := range props {
		var v interface{}
		if err := json.Unmarshal(raw, &v); err != nil {
			continue
		}
		if s, ok := scalarString(v); ok {
			putAttr(m, k, s)
			continue
		}
		if list, ok := v.([]interface{}); ok && normAttrKey(k) == "associatedroles" {
			roles := make([]interface{}, 0, len(list))
			for _, e := range list {
				obj, _ := e.(map[string]interface{})
				roles = append(roles, obj["RoleArn"])
			}
			putRoles(m, roles)
			continue
		}
		flattenCfnNestedBlock(m, v)
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

// flattenCfnNestedBlock adds the scalar children of a genuine nested
// literal block (an object, or a single-element array of one) into m,
// without overwriting a key already present. See cfnLiteralProps.
func flattenCfnNestedBlock(m map[string]string, v interface{}) {
	obj, ok := v.(map[string]interface{})
	if !ok {
		if arr, isArr := v.([]interface{}); isArr && len(arr) == 1 {
			obj, ok = arr[0].(map[string]interface{})
		}
	}
	if !ok || isCfnIntrinsic(obj) {
		return
	}
	for k, raw := range obj {
		if _, exists := m[normAttrKey(k)]; exists {
			continue
		}
		if s, ok := scalarString(raw); ok {
			putAttr(m, k, s)
		}
	}
}

// isCfnIntrinsic reports whether obj is an intrinsic-function call
// ({"Ref": …}, {"Fn::GetAtt": […]}, …) rather than a literal nested block —
// exactly one key, spelled "Ref" or prefixed "Fn::".
func isCfnIntrinsic(obj map[string]interface{}) bool {
	if len(obj) != 1 {
		return false
	}
	for k := range obj {
		return k == "Ref" || strings.HasPrefix(k, "Fn::")
	}
	return false
}

// cfnRoles returns the roles a resource is given. A reference to a role of
// the same template is known; any other intrinsic isn't.
func cfnRoles(tmpl cfnTemplate, cfnType string, props map[string]json.RawMessage) []string {
	spec, ok := cfnRoleArguments[cfnType]
	if !ok {
		return nil
	}
	obj := make(map[string]interface{}, len(props))
	for k, raw := range props {
		var v interface{}
		if json.Unmarshal(raw, &v) == nil {
			obj[k] = v
		}
	}
	reference := func(id string) interface{} {
		switch {
		case id == "AWS::NoValue":
			return nil
		case tmpl.Resources[id].Type == "AWS::IAM::Role":
			return DeclaredRole + id
		}
		return unreadValue{}
	}
	f := roleFinder{value: func(obj map[string]interface{}, walk func(interface{})) bool {
		if !isCfnIntrinsic(obj) {
			return false
		}
		for fn, arg := range obj {
			list, _ := arg.([]interface{})
			id, _ := arg.(string)
			if fn == "Fn::GetAtt" && len(list) == 2 {
				id, _ = list[0].(string)
			}
			switch {
			case fn == "Fn::If" && len(list) == 3:
				walk(list[1])
				walk(list[2])
			case fn == "Ref":
				walk(reference(id))
			case fn == "Fn::GetAtt":
				walk(reference(strings.TrimSuffix(id, ".Arn")))
			case fn == "Fn::Sub" && strings.HasPrefix(id, "${") && strings.Index(id, "}") == len(id)-1:
				walk(reference(strings.TrimSuffix(id[2:len(id)-1], ".Arn")))
			default:
				walk(unreadValue{})
			}
		}
		return true
	}}
	return f.find(spec, obj, nil)
}
