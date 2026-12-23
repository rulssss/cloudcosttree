package parser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser/awsmock"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
	"github.com/zclconf/go-cty/cty"
)

// The KMS, ACM, IAM, Route 53 and Secrets Manager lookups the mock may
// answer (see awsmock/lookups.go), decided from the configuration.

// lookupSource is one data source the mock answers outside EC2/STS/SSM.
type lookupSource struct {
	// kinds are the lookup kinds a reference to any attribute outside
	// safe blocks.
	kinds []string
	// safe are the attributes whose stand-in prices the same wherever
	// they're used: identifiers the request names or echoes (an ARN, an
	// ID, a name). Anything else (a flag, a policy document, a list of
	// name servers, a certificate body, the whole object) could steer a
	// count or a condition.
	safe map[string]bool
}

func attrs(names ...string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}

var lookupSources = map[string]lookupSource{
	"aws_kms_key":               {[]string{awsmock.KindKMSKey}, attrs("id", "arn", "key_id")},
	"aws_kms_alias":             {[]string{awsmock.KindKMSAlias}, attrs("id", "arn", "name", "target_key_id", "target_key_arn")},
	"aws_acm_certificate":       {[]string{awsmock.KindACMCertificate}, attrs("id", "arn", "domain")},
	"aws_iam_role":              {[]string{awsmock.KindIAMRole}, attrs("id", "arn", "name")},
	"aws_iam_policy":            {[]string{awsmock.KindIAMPolicy}, attrs("id", "arn", "name")},
	"aws_iam_instance_profile":  {[]string{awsmock.KindIAMInstanceProfile}, attrs("id", "arn", "name", "role_name", "role_arn", "role_id")},
	"aws_route53_zone":          {[]string{awsmock.KindRoute53Zone, awsmock.KindRoute53ZoneByName, awsmock.KindRoute53PrivateNS}, attrs("id", "zone_id", "arn", "name")},
	"aws_secretsmanager_secret": {[]string{awsmock.KindSecret}, attrs("id", "arn", "name")},
}

// sharedRequestSources are data sources the mock doesn't answer that send
// a request it answers for another one, reading more from it (a
// rotation flag, the session's issuer) or counting the result: while one
// is in the configuration, that kind isn't answered.
var sharedRequestSources = map[string]string{
	"aws_iam_session_context":            awsmock.KindIAMRole,           // GetRole
	"aws_route53_zones":                  awsmock.KindRoute53ZoneByName, // ListHostedZones
	"aws_route53_records":                awsmock.KindRoute53PrivateNS,  // ListResourceRecordSets
	"aws_secretsmanager_secret_rotation": awsmock.KindSecret,            // DescribeSecret
}

// configModuleDirs is the root module dir plus every module Terraform
// installed (modules.json under dataDir); ok is false when the manifest
// can't be read.
func configModuleDirs(dir, dataDir string) (dirs []string, ok bool) {
	dirs = []string{dir}
	raw, err := os.ReadFile(filepath.Join(dataDir, "modules", "modules.json"))
	if err != nil {
		return dirs, true
	}
	var manifest struct {
		Modules []struct {
			Dir string `json:"Dir"`
		} `json:"Modules"`
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return nil, false
	}
	for _, m := range manifest.Modules {
		if m.Dir == "" || m.Dir == "." {
			continue
		}
		d := m.Dir
		if !filepath.IsAbs(d) {
			d = filepath.Join(dir, d)
		}
		dirs = append(dirs, d)
	}
	return dirs, true
}

// configModuleBodies parses every Terraform file of dirs; ok is false when
// one can't be read (a .tf.json file, a parse error): unseen code could
// hold anything.
func configModuleBodies(dirs []string) (bodies []*hclsyntax.Body, ok bool) {
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			return nil, false
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if strings.HasSuffix(e.Name(), ".tf.json") || strings.HasSuffix(e.Name(), ".tofu.json") {
				return nil, false
			}
			if !tfsource.IsSourceFile(e.Name()) {
				continue
			}
			body, err := parseHCLBody(filepath.Join(d, e.Name()))
			if err != nil {
				return nil, false
			}
			bodies = append(bodies, body)
		}
	}
	return bodies, true
}

// blockAllLookups is a LookupPolicy that answers nothing.
func blockAllLookups() awsmock.LookupPolicy {
	p := awsmock.LookupPolicy{Blocked: map[string]bool{}}
	for _, k := range awsmock.LookupKinds {
		p.Blocked[k] = true
	}
	return p
}

// lookupPolicyFor reads the configuration of every root (and the modules
// each installed) and returns what the mock may answer. No root, or one
// that can't be read, answers nothing.
func lookupPolicyFor(roots []mockRoot) awsmock.LookupPolicy {
	if len(roots) == 0 {
		return blockAllLookups()
	}
	var bodies []*hclsyntax.Body
	for _, r := range roots {
		dirs, ok := configModuleDirs(r.dir, r.dataDir)
		if !ok {
			return blockAllLookups()
		}
		b, ok := configModuleBodies(dirs)
		if !ok {
			return blockAllLookups()
		}
		bodies = append(bodies, b...)
	}
	return lookupPolicyFromBodies(bodies)
}

func lookupPolicyFromBodies(bodies []*hclsyntax.Body) awsmock.LookupPolicy {
	p := awsmock.LookupPolicy{Blocked: map[string]bool{}}
	block := func(kinds ...string) {
		for _, k := range kinds {
			p.Blocked[k] = true
		}
	}
	acmTypes := map[string]string{}
	for _, body := range bodies {
		for _, b := range body.Blocks {
			if b.Type != "data" || len(b.Labels) < 2 {
				continue
			}
			typ := b.Labels[0]
			if kind, ok := sharedRequestSources[typ]; ok {
				block(kind)
			}
			switch typ {
			case "aws_kms_alias":
				if name, ok := literalString(b.Body, "name"); ok {
					p.KMSAliases = appendUnique(p.KMSAliases, name)
				} else {
					block(awsmock.KindKMSAlias)
				}
			case "aws_acm_certificate":
				domain, ok := literalString(b.Body, "domain")
				_, hasTags := b.Body.Attributes["tags"]
				types, typesOK := literalStrings(b.Body, "types")
				if !ok || hasTags || !typesOK {
					block(awsmock.KindACMCertificate)
					continue
				}
				t := ""
				if len(types) > 0 {
					t = types[0]
				}
				if prev, seen := acmTypes[domain]; seen && prev != t {
					// One stand-in per domain: two lookups of the same
					// domain with different types can't both match it.
					block(awsmock.KindACMCertificate)
					continue
				}
				acmTypes[domain] = t
			case "aws_iam_policy":
				if _, hasARN := b.Body.Attributes["arn"]; hasARN {
					continue
				}
				if name, ok := literalString(b.Body, "name"); ok {
					p.IAMPolicyNames = appendUnique(p.IAMPolicyNames, name)
				} else {
					block(awsmock.KindIAMPolicy)
				}
			case "aws_route53_zone":
				if _, byID := b.Body.Attributes["zone_id"]; byID {
					continue
				}
				_, hasVPC := b.Body.Attributes["vpc_id"]
				_, hasTags := b.Body.Attributes["tags"]
				name, ok := literalString(b.Body, "name")
				private, privOK := literalBool(b.Body, "private_zone")
				if !ok || !privOK || hasVPC || hasTags {
					block(awsmock.KindRoute53ZoneByName)
					continue
				}
				p.Route53Zones = append(p.Route53Zones, awsmock.Route53Zone{Name: strings.TrimSuffix(strings.ToLower(name), "."), Private: private})
			}
		}
		walkBodyDataRefs(body, func(typ, attr string) {
			src, known := lookupSources[typ]
			if known && !src.safe[attr] {
				block(src.kinds...)
			}
		})
	}
	for domain, t := range acmTypes {
		p.ACMCertificates = append(p.ACMCertificates, awsmock.ACMCertificate{Domain: domain, Type: t})
	}
	sortACM(p.ACMCertificates)
	return p
}

func sortACM(list []awsmock.ACMCertificate) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j].Domain < list[j-1].Domain; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// dataReference reads data.TYPE.NAME[index].ATTR from a traversal: attr
// is "" for a reference to the whole object (or past a splat, which the
// traversal no longer carries).
func dataReference(t hcl.Traversal) (typ, attr string, ok bool) {
	if len(t) < 3 || t.RootName() != "data" {
		return "", "", false
	}
	a, isAttr := t[1].(hcl.TraverseAttr)
	if !isAttr {
		return "", "", false
	}
	rest := t[3:]
	if len(rest) > 0 {
		if _, isIndex := rest[0].(hcl.TraverseIndex); isIndex {
			rest = rest[1:]
		}
	}
	if len(rest) > 0 {
		if next, isAttr := rest[0].(hcl.TraverseAttr); isAttr {
			return a.Name, next.Name, true
		}
	}
	return a.Name, "", true
}

// walkBodyDataRefs calls fn for every data.TYPE.NAME reference in every
// expression of body, nested blocks included, with the attribute it reads
// ("" for the whole object). depends_on is skipped: it orders, it reads
// nothing.
func walkBodyDataRefs(body *hclsyntax.Body, fn func(typ, attr string)) {
	for name, attr := range body.Attributes {
		if name == "depends_on" {
			continue
		}
		walkExprDataRefs(attr.Expr, fn)
	}
	for _, b := range body.Blocks {
		walkBodyDataRefs(b.Body, fn)
	}
}

// walkExprDataRefs is walkBodyDataRefs for one expression. A reference
// through a computed index (data.T.N[count.index].arn) parses as an index
// expression followed by a relative traversal, so the attribute is read
// from there.
func walkExprDataRefs(expr hclsyntax.Expression, fn func(typ, attr string)) {
	handled := map[*hclsyntax.ScopeTraversalExpr]bool{}
	_ = hclsyntax.VisitAll(expr, func(n hclsyntax.Node) hcl.Diagnostics {
		rel, ok := n.(*hclsyntax.RelativeTraversalExpr)
		if !ok || len(rel.Traversal) == 0 {
			return nil
		}
		idx, ok := rel.Source.(*hclsyntax.IndexExpr)
		if !ok {
			return nil
		}
		st, ok := idx.Collection.(*hclsyntax.ScopeTraversalExpr)
		if !ok || len(st.Traversal) != 3 {
			return nil
		}
		typ, _, ok := dataReference(st.Traversal)
		if !ok {
			return nil
		}
		attr := ""
		if a, isAttr := rel.Traversal[0].(hcl.TraverseAttr); isAttr {
			attr = a.Name
		}
		handled[st] = true
		fn(typ, attr)
		return nil
	})
	_ = hclsyntax.VisitAll(expr, func(n hclsyntax.Node) hcl.Diagnostics {
		st, ok := n.(*hclsyntax.ScopeTraversalExpr)
		if !ok || handled[st] {
			return nil
		}
		if typ, attr, ok := dataReference(st.Traversal); ok {
			fn(typ, attr)
		}
		return nil
	})
}

// literalString is attribute name's value when it's a constant string.
func literalString(body *hclsyntax.Body, name string) (string, bool) {
	attr, ok := body.Attributes[name]
	if !ok || len(attr.Expr.Variables()) > 0 {
		return "", false
	}
	v, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || v.IsNull() || !v.IsKnown() || v.Type() != cty.String {
		return "", false
	}
	return v.AsString(), true
}

// literalStrings is attribute name's value when it's a constant list of
// strings; an absent attribute is an empty list.
func literalStrings(body *hclsyntax.Body, name string) ([]string, bool) {
	attr, ok := body.Attributes[name]
	if !ok {
		return nil, true
	}
	if len(attr.Expr.Variables()) > 0 {
		return nil, false
	}
	v, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || v.IsNull() || !v.IsKnown() || !(v.Type().IsTupleType() || v.Type().IsListType()) {
		return nil, false
	}
	var out []string
	for it := v.ElementIterator(); it.Next(); {
		_, e := it.Element()
		if e.IsNull() || e.Type() != cty.String {
			return nil, false
		}
		out = append(out, e.AsString())
	}
	return out, true
}

// literalBool is attribute name's value when it's a constant bool; an
// absent attribute is false.
func literalBool(body *hclsyntax.Body, name string) (bool, bool) {
	attr, ok := body.Attributes[name]
	if !ok {
		return false, true
	}
	if len(attr.Expr.Variables()) > 0 {
		return false, false
	}
	v, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || v.IsNull() || !v.IsKnown() || v.Type() != cty.Bool {
		return false, false
	}
	return v.True(), true
}
