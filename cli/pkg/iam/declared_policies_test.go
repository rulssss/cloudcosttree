package iam

import (
	"path/filepath"
	"slices"
	"testing"
)

func byOwner(t *testing.T, ps []DeclaredPolicy, owner string) DeclaredPolicy {
	t.Helper()
	for _, p := range ps {
		if p.Owner == owner {
			return p
		}
	}
	t.Fatalf("no policy %q among %v", owner, ps)
	return DeclaredPolicy{}
}

func TestDeclaredPoliciesTerraformHCL(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "main.tf"), `
resource "aws_dynamodb_table" "orders" {
  name         = "orders"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "id"
}
resource "aws_iam_role_policy" "api" {
  role = "api"
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["dynamodb:Scan", "dynamodb:GetItem"]
      Resource = aws_dynamodb_table.orders.arn
    }]
  })
}
resource "aws_iam_policy" "reports" {
  policy = <<EOT
{"Version": "2012-10-17", "Statement": {"Effect": "Allow", "Action": "dynamodb:*", "Resource": "*"}}
EOT
}
resource "aws_iam_role" "worker" {
  name = "worker"
  assume_role_policy = "{}"
  inline_policy {
    name   = "read"
    policy = jsonencode({Statement = [{Effect = "Allow", Action = "dynamodb:Query", Resource = "arn:aws:dynamodb:us-east-1:111122223333:table/orders"}]})
  }
}
data "aws_iam_policy_document" "batch" {
  statement {
    actions   = ["dynamodb:Scan"]
    resources = ["${aws_dynamodb_table.orders.arn}/index/*"]
  }
}
`)
	ps, err := DeclaredPoliciesTerraformHCL(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 4 {
		t.Fatalf("got %d policies: %+v", len(ps), ps)
	}
	api := byOwner(t, ps, "aws_iam_role_policy.api")
	st := api.Statements[0]
	if !slices.Equal(st.Actions, []string{"dynamodb:Scan", "dynamodb:GetItem"}) || st.Effect != "Allow" {
		t.Errorf("api statement = %+v", st)
	}
	if !slices.Equal(st.Resources, []string{"${aws_dynamodb_table.orders.arn}"}) {
		t.Errorf("api resources = %v (the reference must stay readable)", st.Resources)
	}
	if got := byOwner(t, ps, "aws_iam_policy.reports").Statements[0].Actions; !slices.Equal(got, []string{"dynamodb:*"}) {
		t.Errorf("heredoc JSON policy actions = %v", got)
	}
	if got := byOwner(t, ps, "aws_iam_role.worker inline_policy[0]").Statements[0].Actions; !slices.Equal(got, []string{"dynamodb:Query"}) {
		t.Errorf("inline policy actions = %v", got)
	}
	doc := byOwner(t, ps, "data.aws_iam_policy_document.batch").Statements[0]
	if !slices.Equal(doc.Actions, []string{"dynamodb:Scan"}) || len(doc.Resources) != 1 {
		t.Errorf("policy document statement = %+v", doc)
	}
}

func TestDeclaredPoliciesResolvedFormats(t *testing.T) {
	dir := t.TempDir()
	policy := `{\"Statement\":[{\"Effect\":\"Allow\",\"Action\":\"dynamodb:Scan\",\"Resource\":\"arn:aws:dynamodb:us-east-1:111122223333:table/orders\"}]}`

	plan := filepath.Join(dir, "plan.json")
	writeFile(t, plan, `{"resource_changes": [
  {"address": "aws_iam_role_policy.api", "mode": "managed", "type": "aws_iam_role_policy", "change": {"after": {"policy": "`+policy+`"}}}
]}`)
	ps, err := DeclaredPoliciesTerraformPlan(plan)
	if err != nil || len(ps) != 1 || ps[0].Owner != "aws_iam_role_policy.api" {
		t.Fatalf("plan: %+v %v", ps, err)
	}

	state := filepath.Join(dir, "terraform.tfstate")
	writeFile(t, state, `{"version": 4, "resources": [
  {"mode": "managed", "type": "aws_iam_policy", "name": "reports", "instances": [{"attributes": {"policy": "`+policy+`"}}]},
  {"mode": "data", "type": "aws_iam_policy_document", "name": "batch", "instances": [{"attributes": {"json": "`+policy+`"}}]}
]}`)
	ps, err = DeclaredPoliciesTerraformState(state)
	if err != nil || len(ps) != 2 {
		t.Fatalf("state: %+v %v", ps, err)
	}
	byOwner(t, ps, "data.aws_iam_policy_document.batch")

	cfn := filepath.Join(dir, "template.json")
	writeFile(t, cfn, `{"Resources": {
  "Orders": {"Type": "AWS::DynamoDB::Table", "Properties": {}},
  "ApiRole": {"Type": "AWS::IAM::Role", "Properties": {"Policies": [{"PolicyName": "p", "PolicyDocument": {"Statement": [{"Effect": "Allow", "Action": ["dynamodb:Scan"], "Resource": {"Fn::GetAtt": ["Orders", "Arn"]}}]}}]}}
}}`)
	ps, err = DeclaredPoliciesCloudFormation(cfn)
	if err != nil || len(ps) != 1 {
		t.Fatalf("cloudformation: %+v %v", ps, err)
	}
	if r := ps[0].Statements[0].Resources; len(r) != 1 || r[0] != `{"Fn::GetAtt":["Orders","Arn"]}` {
		t.Errorf("intrinsic kept as %v", r)
	}

	pulumi := filepath.Join(dir, "stack.json")
	writeFile(t, pulumi, `{"deployment": {"resources": [
  {"urn": "urn:pulumi:dev::app::aws:iam/rolePolicy:RolePolicy::api", "type": "aws:iam/rolePolicy:RolePolicy", "custom": true, "outputs": {"policy": "`+policy+`"}}
]}}`)
	ps, err = DeclaredPoliciesPulumi(pulumi)
	if err != nil || len(ps) != 1 || ps[0].Owner != "api" {
		t.Fatalf("pulumi: %+v %v", ps, err)
	}
}

func TestDeclaredPoliciesFullTableScanCondition(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "main.tf"), `
resource "aws_iam_role_policy" "json" {
  role = "api"
  policy = jsonencode({
    Statement = [{
      Effect    = "Deny"
      Action    = "dynamodb:PartiQLSelect"
      Resource  = "*"
      Condition = { Bool = { "dynamodb:FullTableScan" = ["true"] } }
    }]
  })
}
data "aws_iam_policy_document" "doc" {
  statement {
    actions   = ["dynamodb:PartiQLSelect"]
    resources = ["*"]
    condition {
      test     = "Bool"
      variable = "dynamodb:FullTableScan"
      values   = ["false"]
    }
  }
}
`)
	ps, err := DeclaredPoliciesTerraformHCL(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := byOwner(t, ps, "aws_iam_role_policy.json").Statements[0].FullTableScan; got != "true" {
		t.Errorf("jsonencode condition = %q", got)
	}
	if got := byOwner(t, ps, "data.aws_iam_policy_document.doc").Statements[0].FullTableScan; got != "false" {
		t.Errorf("policy document condition = %q", got)
	}
	p, ok := policyFromJSON("cfn", `{"Statement":[{"Effect":"Deny","Action":"dynamodb:PartiQLSelect","Resource":"*","Condition":{"Bool":{"dynamodb:FullTableScan":"true"}}}]}`)
	if !ok || p.Statements[0].FullTableScan != "true" {
		t.Errorf("JSON condition = %+v", p)
	}
}
