package cfntemplate

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
)

// samPolicyTemplates are SAM's policy templates by name, each with its
// policy document: the Definitions of aws-sam-translator 1.118.0's
// policy_templates.json (Apache License 2.0, see NOTICE), unchanged.
//
//go:embed sam_policy_templates.json
var samPolicyTemplates []byte

var policyTemplates = sync.OnceValue(func() map[string]any {
	var out map[string]any
	if err := json.Unmarshal(samPolicyTemplates, &out); err != nil {
		panic(err)
	}
	return out
})

const (
	awsManaged    = "arn:aws:iam::aws:policy/"
	awsManagedFor = awsManaged + "service-role/"
)

// samRole is the role SAM makes for a function or a state machine that has
// none. It is filled in along the way: the events need permissions too.
type samRole struct {
	managed, inline []any
}

func (r *samRole) attach(policy any) {
	if !slices.ContainsFunc(r.managed, func(p any) bool { return p == policy }) {
		r.managed = append(r.managed, policy)
	}
}

func (r *samRole) allow(name string, statements ...any) {
	if len(statements) > 0 {
		r.inline = append(r.inline, inlinePolicy(name, map[string]any{"Version": "2012-10-17", "Statement": statements}))
	}
}

func inlinePolicy(name string, document any) map[string]any {
	return map[string]any{"PolicyName": name, "PolicyDocument": document}
}

func statement(resource any, actions ...string) map[string]any {
	list := make([]any, len(actions))
	for i, a := range actions {
		list[i] = a
	}
	return map[string]any{"Effect": "Allow", "Action": list, "Resource": resource}
}

// policies adds a resource's Policies: names or ARNs of managed policies,
// policy documents and SAM's policy templates, or one of them alone. AWS
// also turns the names into ARNs, which nothing here needs.
func (r *samRole) policies(id string, policies any) {
	list, ok := policies.([]any)
	if !ok && policies != nil {
		list = []any{policies}
	}
	for i, entry := range list {
		name := fmt.Sprintf("%sPolicy%d", id, i)
		if doc := policyDocument(entry); doc != nil {
			r.inline = append(r.inline, inlinePolicy(name, doc))
			continue
		}
		m, isMap := entry.(map[string]any)
		if !isMap {
			if s, ok := entry.(string); ok {
				r.attach(s)
			}
			continue
		}
		if sides, ok := m["Fn::If"].([]any); ok && len(sides) == 3 {
			yes, no := policyDocument(sides[1]), policyDocument(sides[2])
			if yes != nil || no != nil {
				side := func(doc, was any) any {
					if doc == nil {
						return was
					}
					return inlinePolicy(name, doc)
				}
				r.inline = append(r.inline, map[string]any{"Fn::If": []any{sides[0], side(yes, sides[1]), side(no, sides[2])}})
				continue
			}
		}
		if _, _, ok := function(m); ok {
			r.managed = append(r.managed, m)
		}
	}
}

// policyDocument returns the document of an entry of Policies, or nil when
// it has none.
func policyDocument(entry any) any {
	m, _ := entry.(map[string]any)
	if m["Statement"] != nil {
		return m
	}
	if len(m) != 1 {
		return nil
	}
	for name, values := range m {
		if template := policyTemplates()[name]; template != nil {
			values, _ := values.(map[string]any)
			return fillTemplate(template, values)
		}
	}
	return nil
}

func fillTemplate(v any, values map[string]any) any {
	switch v := v.(type) {
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = fillTemplate(v[i], values)
		}
		return out
	case map[string]any:
		if name, ok := v["Ref"].(string); ok && values[name] != nil {
			return values[name]
		}
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = fillTemplate(item, values)
		}
		return out
	}
	return v
}

// give makes the role and returns what goes in the resource's role
// property, unless the template already says which role it is: was, whose
// Fn::If may leave one side out.
func (s *samExpander) give(id string, was any, service string, r *samRole, props map[string]any, tags []any) any {
	if !missing(was) {
		return was
	}
	p := pick(props, "PermissionsBoundary", "AssumeRolePolicyDocument")
	rename(p, props, "RolePath", "Path")
	s.generateRole(id+"Role", service, r, p, tags)
	return fill(was, getAtt(id+"Role"))
}

func (s *samExpander) generateRole(id, service string, r *samRole, props map[string]any, tags []any) {
	if props["AssumeRolePolicyDocument"] == nil {
		props["AssumeRolePolicyDocument"] = map[string]any{"Version": "2012-10-17", "Statement": []any{map[string]any{
			"Effect": "Allow", "Action": []any{"sts:AssumeRole"}, "Principal": map[string]any{"Service": []any{service + ".amazonaws.com"}},
		}}}
	}
	if len(r.managed) > 0 {
		props["ManagedPolicyArns"] = r.managed
	}
	if len(r.inline) > 0 {
		props["Policies"] = r.inline
	}
	s.generate(id, "AWS::IAM::Role", props, tags)
}
