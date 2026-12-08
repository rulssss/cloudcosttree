package iam

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// A generated policy over IAM's 6,144-character managed-policy quota was
// written without a word (examples/terraform/complex-full-stack: 19,584
// characters on Free, about 50 KB on Roots), and AWS rejects it. Found
// running IAM Access Analyzer on the example policies.
func TestSplitPolicyGrantsTheSameWithinQuota(t *testing.T) {
	var doc Document
	doc.Version = "2012-10-17"
	// Many scoped statements plus one huge wildcard statement and one
	// statement with a single action on very many resources.
	for i := 0; i < 60; i++ {
		doc.Statements = append(doc.Statements, Statement{
			Effect:   "Allow",
			Action:   []string{fmt.Sprintf("s3:GetObject%d", i), fmt.Sprintf("s3:PutObject%d", i)},
			Resource: resourceField{fmt.Sprintf("arn:aws:s3:::bucket-number-%03d/*", i)},
		})
	}
	var many []string
	for i := 0; i < 400; i++ {
		many = append(many, fmt.Sprintf("ec2:DescribeSomething%03d", i))
	}
	doc.Statements = append(doc.Statements, Statement{Effect: "Allow", Action: many, Resource: resourceField{"*"}})
	var arns resourceField
	for i := 0; i < 300; i++ {
		arns = append(arns, fmt.Sprintf("arn:aws:dynamodb:us-east-1:123456789012:table/table-%03d", i))
	}
	doc.Statements = append(doc.Statements, Statement{Effect: "Allow", Action: []string{"dynamodb:GetItem"}, Resource: arns})

	if PolicySize(doc) <= ManagedPolicyMaxChars {
		t.Fatalf("test policy is only %d characters", PolicySize(doc))
	}
	parts, err := SplitPolicy(doc, ManagedPolicyMaxChars)
	if err != nil {
		t.Fatalf("SplitPolicy: %v", err)
	}
	if len(parts) < 2 {
		t.Fatalf("got %d part(s)", len(parts))
	}
	grants := func(docs ...Document) []string {
		var out []string
		for _, d := range docs {
			for _, s := range d.Statements {
				for _, a := range s.Action {
					for _, r := range s.Resource {
						out = append(out, s.Effect+" "+a+" "+r)
					}
				}
			}
		}
		sort.Strings(out)
		return out
	}
	want, got := grants(doc), grants(parts...)
	if strings.Join(want, "\n") != strings.Join(got, "\n") {
		t.Fatalf("split grants differ: %d pairs before, %d after", len(want), len(got))
	}
	for i, p := range parts {
		if n := PolicySize(p); n > ManagedPolicyMaxChars {
			t.Errorf("part %d is %d characters, over %d", i+1, n, ManagedPolicyMaxChars)
		}
		if p.Version != doc.Version {
			t.Errorf("part %d Version = %q", i+1, p.Version)
		}
	}

	// A policy that fits stays one document, untouched.
	small := Document{Version: "2012-10-17", Statements: doc.Statements[:1]}
	if parts, _ := SplitPolicy(small, ManagedPolicyMaxChars); len(parts) != 1 {
		t.Errorf("a small policy was split into %d", len(parts))
	}

	// The note only appears over the quota, and names the part count.
	var b strings.Builder
	RenderSizeNote(&b, small)
	if b.Len() != 0 {
		t.Errorf("note for a policy that fits: %q", b.String())
	}
	RenderSizeNote(&b, doc)
	if !strings.Contains(b.String(), fmt.Sprintf("%d managed policies", len(parts))) {
		t.Errorf("note doesn't name the part count: %q", b.String())
	}
}

// PolicySize counts like IAM: the JSON without whitespace.
func TestPolicySizeIgnoresWhitespace(t *testing.T) {
	doc := Build([]string{"s3:GetObject"})
	// {"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:GetObject"],"Resource":"*"}]}
	if got, want := PolicySize(doc), len(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:GetObject"],"Resource":"*"}]}`); got != want {
		t.Errorf("PolicySize = %d, want %d", got, want)
	}
}
