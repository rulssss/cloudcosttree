package iam

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/rulssss/cloudcosttree/cli/pkg/cfntemplate"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
	"github.com/zclconf/go-cty/cty"
)

// DeclaredPolicy is an IAM policy the user's own IaC declares for their
// application (a role's inline policy, a managed policy, a policy document)
// — not the deployer policy this package generates. Extracted as-is, never
// judged here: the review of what it grants is a Roots feature
// (edition.IAMScoper.Review).
type DeclaredPolicy struct {
	// Owner names where the policy is declared: a Terraform address
	// ("aws_iam_role_policy.api", "data.aws_iam_policy_document.read"), a
	// CloudFormation logical ID or a Pulumi resource name.
	Owner      string
	Statements []DeclaredStatement
}

// DeclaredStatement is one statement of a DeclaredPolicy. Resources keeps
// what the IaC says: a literal ARN, "*", or for a reference the IaC can only
// resolve at deploy time its source text in ${...} (Terraform) or its
// JSON-encoded intrinsic (CloudFormation), so a reviewer can still tell
// which table it points at.
type DeclaredStatement struct {
	Effect    string
	Actions   []string
	Resources []string
	// FullTableScan is the statement's Bool condition on
	// dynamodb:FullTableScan ("true" or "false"), empty when it has none.
	// DynamoDB docs (ql-iam.html) use it to deny PartiQL SELECTs that scan
	// the whole table.
	FullTableScan string
}

// fullTableScanKey is the DynamoDB condition key for a PartiQL SELECT that
// reads the whole table.
const fullTableScanKey = "dynamodb:fulltablescan"

// conditionBoolValue reads Condition.Bool[key] (case-insensitive key) as
// "true"/"false"; anything else (several values, a reference) is "".
func conditionBoolValue(cond interface{}, key string) string {
	c, ok := cond.(map[string]interface{})
	if !ok {
		return ""
	}
	for op, v := range c {
		if !strings.EqualFold(op, "Bool") {
			continue
		}
		m, ok := v.(map[string]interface{})
		if !ok {
			continue
		}
		for k, val := range m {
			if strings.EqualFold(k, key) {
				return boolText(val)
			}
		}
	}
	return ""
}

func boolText(v interface{}) string {
	switch t := v.(type) {
	case bool:
		if t {
			return "true"
		}
		return "false"
	case string:
		if l := strings.ToLower(t); l == "true" || l == "false" {
			return l
		}
	case []interface{}:
		if len(t) == 1 {
			return boolText(t[0])
		}
	}
	return ""
}

// iamPolicyResourceTypes are the Terraform types whose "policy" attribute is
// a policy document.
var iamPolicyResourceTypes = map[string]bool{
	"aws_iam_role_policy":  true,
	"aws_iam_policy":       true,
	"aws_iam_user_policy":  true,
	"aws_iam_group_policy": true,
}

// ---- Terraform HCL ----

// DeclaredPoliciesTerraformHCL reads the policies declared in a Terraform
// module directory (and its local child modules) statically. A policy
// written with jsonencode({...}) or as a JSON string is read even when its
// Resource refers to another resource (kept as "${aws_dynamodb_table.x.arn}");
// a policy assembled some other way (templatefile, a variable) is skipped.
func DeclaredPoliciesTerraformHCL(dir string) ([]DeclaredPolicy, error) {
	var out []DeclaredPolicy
	visited := map[string]bool{}
	if err := declaredPoliciesHCLDir(dir, &out, visited); err != nil {
		return nil, err
	}
	sortDeclared(out)
	return out, nil
}

func declaredPoliciesHCLDir(dir string, out *[]DeclaredPolicy, visited map[string]bool) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if visited[abs] {
		return nil
	}
	visited[abs] = true

	entries, err := os.ReadDir(dir)
	if err != nil {
		return i18n.Errorf("reading %q: %w", dir, err)
	}
	parser := hclparse.NewParser()
	for _, e := range entries {
		if e.IsDir() || !tfsource.Read(filepath.Join(dir, e.Name())) {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		file, diags := parser.ParseHCL(src, e.Name())
		if diags.HasErrors() || file == nil {
			continue
		}
		body, ok := file.Body.(*hclsyntax.Body)
		if !ok {
			continue
		}
		for _, blk := range body.Blocks {
			if len(blk.Labels) != 2 {
				continue
			}
			typ, name := blk.Labels[0], blk.Labels[1]
			switch {
			case blk.Type == "resource" && iamPolicyResourceTypes[typ]:
				if attr, ok := blk.Body.Attributes["policy"]; ok {
					if p, ok := policyFromHCLExpr(typ+"."+name, attr.Expr, src); ok {
						*out = append(*out, p)
					}
				}
			case blk.Type == "resource" && typ == "aws_iam_role":
				for i, nb := range blk.Body.Blocks {
					if nb.Type != "inline_policy" {
						continue
					}
					if attr, ok := nb.Body.Attributes["policy"]; ok {
						owner := fmt.Sprintf("%s.%s inline_policy[%d]", typ, name, i)
						if p, ok := policyFromHCLExpr(owner, attr.Expr, src); ok {
							*out = append(*out, p)
						}
					}
				}
			case blk.Type == "data" && typ == "aws_iam_policy_document":
				if p, ok := policyFromHCLDocument("data."+typ+"."+name, blk.Body, src); ok {
					*out = append(*out, p)
				}
			}
		}
	}

	module, diags := tfsource.LoadModule(dir)
	if diags.HasErrors() {
		return nil // the policy review is best-effort; ScanTerraformHCL reports load errors
	}
	for _, mc := range module.ModuleCalls {
		if isLocalTerraformModuleSource(mc.Source) {
			if err := declaredPoliciesHCLDir(filepath.Join(dir, mc.Source), out, visited); err != nil {
				return err
			}
		}
	}
	return nil
}

// policyFromHCLExpr reads a "policy" attribute: jsonencode({...}) or a JSON
// string (heredoc or quoted).
func policyFromHCLExpr(owner string, expr hclsyntax.Expression, src []byte) (DeclaredPolicy, bool) {
	if call, ok := expr.(*hclsyntax.FunctionCallExpr); ok {
		if call.Name != "jsonencode" || len(call.Args) != 1 {
			return DeclaredPolicy{}, false
		}
		return policyFromValue(owner, hclExprValue(call.Args[0], src))
	}
	v, ok := hclExprValue(expr, src).(string)
	if !ok {
		return DeclaredPolicy{}, false
	}
	return policyFromJSON(owner, v)
}

// policyFromHCLDocument reads a data "aws_iam_policy_document" block's
// statement blocks.
func policyFromHCLDocument(owner string, body *hclsyntax.Body, src []byte) (DeclaredPolicy, bool) {
	p := DeclaredPolicy{Owner: owner}
	for _, st := range body.Blocks {
		if st.Type != "statement" {
			continue
		}
		s := DeclaredStatement{Effect: "Allow"}
		if a, ok := st.Body.Attributes["effect"]; ok {
			if e, ok := hclExprValue(a.Expr, src).(string); ok {
				s.Effect = e
			}
		}
		if a, ok := st.Body.Attributes["actions"]; ok {
			s.Actions = stringList(hclExprValue(a.Expr, src))
		}
		if a, ok := st.Body.Attributes["resources"]; ok {
			s.Resources = stringList(hclExprValue(a.Expr, src))
		}
		for _, c := range st.Body.Blocks {
			if c.Type != "condition" {
				continue
			}
			test, _ := attrValue(c.Body, "test", src).(string)
			variable, _ := attrValue(c.Body, "variable", src).(string)
			if strings.EqualFold(test, "Bool") && strings.EqualFold(variable, fullTableScanKey) {
				s.FullTableScan = boolText(attrValue(c.Body, "values", src))
			}
		}
		if len(s.Actions) > 0 {
			p.Statements = append(p.Statements, s)
		}
	}
	return p, len(p.Statements) > 0
}

func attrValue(body *hclsyntax.Body, name string, src []byte) interface{} {
	if a, ok := body.Attributes[name]; ok {
		return hclExprValue(a.Expr, src)
	}
	return nil
}

// hclExprValue turns a static HCL expression into plain Go values (string,
// float64, bool, []interface{}, map[string]interface{}). Anything that needs
// deploy-time values (a reference, an interpolation, a function call) becomes
// the string "${<its source text>}", so the policy's literal parts are still
// readable around it.
func hclExprValue(expr hclsyntax.Expression, src []byte) interface{} {
	switch e := expr.(type) {
	case *hclsyntax.ObjectConsExpr:
		m := map[string]interface{}{}
		for _, item := range e.Items {
			k, ok := hclObjectKey(item.KeyExpr, src)
			if !ok {
				continue
			}
			m[k] = hclExprValue(item.ValueExpr, src)
		}
		return m
	case *hclsyntax.TupleConsExpr:
		out := make([]interface{}, 0, len(e.Exprs))
		for _, x := range e.Exprs {
			out = append(out, hclExprValue(x, src))
		}
		return out
	}
	if v, diags := expr.Value(nil); !diags.HasErrors() && v.IsKnown() && !v.IsNull() {
		switch v.Type() {
		case cty.String:
			return v.AsString()
		case cty.Bool:
			return v.True()
		case cty.Number:
			f, _ := v.AsBigFloat().Float64()
			return f
		}
	}
	return "${" + strings.TrimSpace(string(expr.Range().SliceBytes(src))) + "}"
}

func hclObjectKey(expr hclsyntax.Expression, src []byte) (string, bool) {
	if k, ok := expr.(*hclsyntax.ObjectConsKeyExpr); ok {
		if name := hcl.ExprAsKeyword(k.Wrapped); name != "" {
			return name, true
		}
		expr = k.Wrapped
	}
	if s, ok := hclExprValue(expr, src).(string); ok && !strings.HasPrefix(s, "${") {
		return s, true
	}
	return "", false
}

// ---- JSON policy documents (Terraform plan/state, CloudFormation, Pulumi) ----

func policyFromJSON(owner, doc string) (DeclaredPolicy, bool) {
	var v interface{}
	if err := json.Unmarshal([]byte(doc), &v); err != nil {
		return DeclaredPolicy{}, false
	}
	return policyFromValue(owner, v)
}

// policyFromValue reads a decoded policy document. Statement may be one
// object or a list; Action/Resource a string or a list. A non-string
// Resource (a CloudFormation intrinsic) is kept as its JSON text.
func policyFromValue(owner string, v interface{}) (DeclaredPolicy, bool) {
	doc, ok := v.(map[string]interface{})
	if !ok {
		return DeclaredPolicy{}, false
	}
	var stmts []interface{}
	switch s := doc["Statement"].(type) {
	case []interface{}:
		stmts = s
	case map[string]interface{}:
		stmts = []interface{}{s}
	}
	p := DeclaredPolicy{Owner: owner}
	for _, raw := range stmts {
		st, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		s := DeclaredStatement{Effect: "Allow"}
		if e, ok := st["Effect"].(string); ok {
			s.Effect = e
		}
		s.Actions = stringList(st["Action"])
		s.Resources = stringList(st["Resource"])
		s.FullTableScan = conditionBoolValue(st["Condition"], fullTableScanKey)
		if len(s.Actions) > 0 {
			p.Statements = append(p.Statements, s)
		}
	}
	return p, len(p.Statements) > 0
}

func stringList(v interface{}) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []interface{}:
		var out []string
		for _, x := range t {
			out = append(out, stringList(x)...)
		}
		return out
	case nil:
		return nil
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return nil
		}
		return []string{string(b)}
	}
}

// DeclaredPoliciesFromAttrs reads the policies in one resolved resource's
// attributes (a Terraform plan's "after" values, a state's attributes, a
// Pulumi resource's outputs/inputs), keyed by Terraform type.
func DeclaredPoliciesFromAttrs(owner, tfType string, attrs map[string]interface{}) []DeclaredPolicy {
	var out []DeclaredPolicy
	switch {
	case iamPolicyResourceTypes[tfType]:
		if s, ok := attrs["policy"].(string); ok {
			if p, ok := policyFromJSON(owner, s); ok {
				out = append(out, p)
			}
		}
	case tfType == "aws_iam_role":
		blocks, _ := attrs["inline_policy"].([]interface{})
		if len(blocks) == 0 {
			blocks, _ = attrs["inlinePolicies"].([]interface{})
		}
		for i, b := range blocks {
			m, ok := b.(map[string]interface{})
			if !ok {
				continue
			}
			if s, ok := m["policy"].(string); ok {
				if p, ok := policyFromJSON(fmt.Sprintf("%s inline_policy[%d]", owner, i), s); ok {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

func sortDeclared(ps []DeclaredPolicy) {
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].Owner < ps[j].Owner })
}

// DeclaredPoliciesTerraformPlan reads the policies in a plan's planned
// values (`terraform show -json plan.out`), where references are resolved.
func DeclaredPoliciesTerraformPlan(path string) ([]DeclaredPolicy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var plan struct {
		ResourceChanges []struct {
			Address string `json:"address"`
			Mode    string `json:"mode"`
			Type    string `json:"type"`
			Change  struct {
				After map[string]interface{} `json:"after"`
			} `json:"change"`
		} `json:"resource_changes"`
	}
	if err := json.Unmarshal(data, &plan); err != nil {
		return nil, i18n.Errorf("parsing terraform plan JSON: %w", err)
	}
	var out []DeclaredPolicy
	for _, rc := range plan.ResourceChanges {
		if rc.Mode == "data" && rc.Type == "aws_iam_policy_document" {
			if s, ok := rc.Change.After["json"].(string); ok {
				if p, ok := policyFromJSON(rc.Address, s); ok {
					out = append(out, p)
				}
			}
			continue
		}
		out = append(out, DeclaredPoliciesFromAttrs(rc.Address, rc.Type, rc.Change.After)...)
	}
	sortDeclared(out)
	return out, nil
}

// DeclaredPoliciesTerraformState reads the policies in a raw terraform.tfstate
// or a `terraform show -json` state.
func DeclaredPoliciesTerraformState(path string) ([]DeclaredPolicy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []DeclaredPolicy
	add := func(mode, typ, name string, attrs map[string]interface{}) {
		owner := typ + "." + name
		if mode == "data" {
			if typ == "aws_iam_policy_document" {
				if s, ok := attrs["json"].(string); ok {
					if p, ok := policyFromJSON("data."+owner, s); ok {
						out = append(out, p)
					}
				}
			}
			return
		}
		out = append(out, DeclaredPoliciesFromAttrs(owner, typ, attrs)...)
	}

	var raw tfStateFile
	if err := json.Unmarshal(data, &raw); err == nil && len(raw.Resources) > 0 {
		for _, r := range raw.Resources {
			for _, inst := range r.Instances {
				var attrs map[string]interface{}
				if json.Unmarshal(inst.Attributes, &attrs) == nil {
					add(r.Mode, r.Type, r.Name, attrs)
				}
			}
		}
	} else {
		var show tfShowStateFile
		if err := json.Unmarshal(data, &show); err != nil {
			return nil, i18n.Errorf("parsing terraform state: %w", err)
		}
		var walk func(m tfShowStateModule)
		walk = func(m tfShowStateModule) {
			for _, r := range m.Resources {
				var attrs map[string]interface{}
				if json.Unmarshal(r.Values, &attrs) == nil {
					add(r.Mode, r.Type, r.Name, attrs)
				}
			}
			for _, c := range m.ChildModules {
				walk(c)
			}
		}
		walk(show.Values.RootModule)
	}
	sortDeclared(out)
	return out, nil
}

// DeclaredPoliciesCloudFormation reads AWS::IAM::Policy / ManagedPolicy
// PolicyDocument and AWS::IAM::Role Policies[].PolicyDocument.
func DeclaredPoliciesCloudFormation(path string) ([]DeclaredPolicy, error) {
	expanded, err := cfntemplate.ReadForPolicies(path)
	if err != nil {
		return nil, err
	}
	var tmpl struct {
		Resources map[string]struct {
			Type       string                 `json:"Type"`
			Properties map[string]interface{} `json:"Properties"`
		} `json:"Resources"`
	}
	if err := json.Unmarshal(expanded.JSON, &tmpl); err != nil {
		return nil, i18n.Errorf("parsing cloudformation template: %w", err)
	}
	var out []DeclaredPolicy
	for id, r := range tmpl.Resources {
		switch r.Type {
		case "AWS::IAM::Policy", "AWS::IAM::ManagedPolicy":
			if p, ok := policyFromValue(id, r.Properties["PolicyDocument"]); ok {
				out = append(out, p)
			}
		case "AWS::IAM::Role":
			for _, list := range cfnSides(r.Properties["Policies"]) {
				pols, _ := list.([]interface{})
				for i, raw := range pols {
					for _, side := range cfnSides(raw) {
						m, _ := side.(map[string]interface{})
						if p, ok := policyFromValue(fmt.Sprintf("%s Policies[%d]", id, i), m["PolicyDocument"]); ok {
							out = append(out, p)
						}
					}
				}
			}
		}
	}
	sortDeclared(out)
	return out, nil
}

// cfnSides returns the values v can have: both sides of a Fn::If, or v.
func cfnSides(v interface{}) []interface{} {
	m, _ := v.(map[string]interface{})
	parts, ok := m["Fn::If"].([]interface{})
	if !ok || len(parts) != 3 {
		return []interface{}{v}
	}
	return append(cfnSides(parts[1]), cfnSides(parts[2])...)
}

// DeclaredPoliciesPulumi reads the policies in a `pulumi stack export`
// (outputs first: they're resolved; inputs as the fallback).
func DeclaredPoliciesPulumi(path string) ([]DeclaredPolicy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var export pulumiStackExport
	if err := json.Unmarshal(data, &export); err != nil {
		return nil, i18n.Errorf("parsing pulumi stack export: %w", err)
	}
	var out []DeclaredPolicy
	for _, r := range export.Deployment.Resources {
		tfType, ok := pulumiTypeToTerraform[r.Type]
		if !ok {
			continue
		}
		name := pulumiResourceName(r.URN)
		attrs := r.Outputs
		if len(attrs) == 0 {
			attrs = r.Inputs
		}
		out = append(out, DeclaredPoliciesFromAttrs(name, tfType, attrs)...)
	}
	sortDeclared(out)
	return out, nil
}
