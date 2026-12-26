package iam

import (
	"strings"
	"testing"
)

// TestPrivescActionsAreReachable guards against two failure modes at once:
// a hallucinated / misspelled action name in privescTechniques, and a
// technique that can never fire because the generator has no mapping that
// produces its actions. Every required action must appear verbatim in at
// least one ActionSet in mappings.go or rule in attribute_actions.go.
func TestPrivescActionsAreReachable(t *testing.T) {
	known := make(map[string]struct{})
	for _, entry := range Mappings {
		for _, group := range [][]string{entry.Create, entry.Read, entry.Update, entry.Delete} {
			for _, a := range group {
				known[a] = struct{}{}
			}
		}
	}

	for _, rules := range attributeActions {
		for _, r := range rules {
			for _, a := range r.actions {
				known[a] = struct{}{}
			}
		}
	}
	for _, tech := range privescTechniques {
		if len(tech.required) == 0 {
			t.Errorf("%s: no required actions", tech.method)
		}
		for _, a := range tech.required {
			if !strings.Contains(a, ":") {
				t.Errorf("%s: %q is not a service:Action string", tech.method, a)
			}
			if _, ok := known[a]; !ok {
				t.Errorf("%s: required action %q is in no Mappings ActionSet — "+
					"either it is wrong, or the technique is unreachable", tech.method, a)
			}
		}
		if tech.reference == "" {
			t.Errorf("%s: no reference", tech.method)
		}
		if tech.severity != PrivescHigh && tech.severity != PrivescNotable {
			t.Errorf("%s: bad severity %q", tech.method, tech.severity)
		}
	}
}

// TestDetectPrivescLambdaRole runs the real pipeline: a Lambda function and
// its role produce a policy that both creates a function with a passed role
// and can overwrite existing function code.
func TestDetectPrivescLambdaRole(t *testing.T) {
	result := Lookup(map[string]Action{
		"aws_lambda_function": ActionAll,
		"aws_iam_role":        ActionAll,
	})

	findings := DetectPrivesc(result)
	got := methodSet(findings)

	for _, want := range []string{
		"PassExistingRoleToNewLambdaThenInvoke",
		"EditExistingLambdaFunctionWithRole",
	} {
		if _, ok := got[want]; !ok {
			t.Errorf("expected finding %q, got %v", want, keys(got))
		}
	}

	// The PassRole finding must name the resources that pulled the actions in.
	for _, f := range findings {
		if f.Method != "PassExistingRoleToNewLambdaThenInvoke" {
			continue
		}
		if !contains(f.Resources, "aws_lambda_function") {
			t.Errorf("expected aws_lambda_function in finding.Resources, got %v", f.Resources)
		}
		if f.Severity != PrivescHigh {
			t.Errorf("expected high severity, got %q", f.Severity)
		}
	}
}

// TestDetectPrivescCrossResource covers the case that prompted the feature:
// one resource contributes iam:PassRole, a different resource contributes
// the compute action, and the union still trips the check with both
// resources attributed.
func TestDetectPrivescCrossResource(t *testing.T) {
	result := Result{
		Actions: []string{"ec2:RunInstances", "iam:PassRole"},
		PerResource: map[string][]string{
			"aws_iam_role_policy":       {"iam:PassRole"},
			"aws_spot_instance_request": {"ec2:RunInstances"},
		},
	}

	findings := DetectPrivesc(result)
	if _, ok := methodSet(findings)["CreateEC2WithExistingIP"]; !ok {
		t.Fatalf("expected CreateEC2WithExistingIP, got %v", findings)
	}
	for _, f := range findings {
		if f.Method != "CreateEC2WithExistingIP" {
			continue
		}
		if !contains(f.Resources, "aws_iam_role_policy") || !contains(f.Resources, "aws_spot_instance_request") {
			t.Errorf("expected both contributing resources attributed, got %v", f.Resources)
		}
	}
}

// TestDetectPrivescNotable checks a single-action IAM vector fires.
func TestDetectPrivescNotable(t *testing.T) {
	result := Lookup(map[string]Action{
		"aws_iam_user_policy_attachment": ActionAll,
	})
	got := methodSet(DetectPrivesc(result))
	if _, ok := got["AttachUserPolicy"]; !ok {
		t.Fatalf("expected AttachUserPolicy finding, got %v", keys(got))
	}
}

// TestDetectPrivescClean confirms a policy with no dangerous actions
// produces no findings — the check has to stay quiet on the common case or
// it is just noise.
func TestDetectPrivescClean(t *testing.T) {
	result := Lookup(map[string]Action{
		"aws_s3_bucket":      ActionAll,
		"aws_dynamodb_table": ActionAll,
		"aws_sns_topic":      ActionAll,
	})
	if findings := DetectPrivesc(result); len(findings) != 0 {
		t.Fatalf("expected no findings for a plain S3/DynamoDB/SNS stack, got %v", findings)
	}
}

// TestDetectPrivescOrdering checks high findings sort ahead of notable.
func TestDetectPrivescOrdering(t *testing.T) {
	result := Result{
		Actions: []string{"iam:AttachUserPolicy", "iam:PassRole", "lambda:CreateFunction"},
		PerResource: map[string][]string{
			"aws_lambda_function":            {"iam:PassRole", "lambda:CreateFunction"},
			"aws_iam_user_policy_attachment": {"iam:AttachUserPolicy"},
		},
	}
	findings := DetectPrivesc(result)
	if len(findings) < 2 {
		t.Fatalf("expected at least 2 findings, got %v", findings)
	}
	if findings[0].Severity != PrivescHigh {
		t.Errorf("expected a high finding first, got %q (%s)", findings[0].Severity, findings[0].Method)
	}
}

func methodSet(findings []PrivescFinding) map[string]struct{} {
	out := make(map[string]struct{}, len(findings))
	for _, f := range findings {
		out[f.Method] = struct{}{}
	}
	return out
}

func keys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
