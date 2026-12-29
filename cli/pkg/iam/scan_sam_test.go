package iam

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func scanCFN(t *testing.T, template string) (ScanResult, string) {
	t.Helper()
	scan, err := ScanCloudFormation(writeScanInput(t, "template.yaml", template))
	if err != nil {
		t.Fatal(err)
	}
	return scan, " " + strings.Join(LookupInstances(scan.Instances).Actions, " ") + " "
}

func wantActions(t *testing.T, name, got string, want, not []string) {
	t.Helper()
	for _, a := range want {
		if !strings.Contains(got, " "+a+" ") {
			t.Errorf("%s: missing %s in%s", name, a, got)
		}
	}
	for _, a := range not {
		if strings.Contains(got, " "+a+" ") {
			t.Errorf("%s: %s isn't needed", name, a)
		}
	}
}

func TestScanSAM(t *testing.T) {
	const template = `
Transform: AWS::Serverless-2016-10-31
Resources:
  Orders:
    Type: AWS::Serverless::Function
    Properties:
      CodeUri: src/
      Layers: [a-layer]
      AutoPublishAlias: live
      DeploymentPreference: {Type: Canary10Percent5Minutes}
      Policies: [{DynamoDBCrudPolicy: {TableName: orders}}, !If [Admin, {Statement: {Effect: Allow, Action: "*", Resource: "*"}}, !Ref AWS::NoValue]]
      Events:
        Get: {Type: Api, Properties: {Path: /, Method: get}}
        Daily: {Type: Schedule, Properties: {Schedule: rate(1 day)}}
        Upload: {Type: S3, Properties: {Bucket: !Ref Files, Events: "s3:ObjectCreated:*"}}
  Files: {Type: AWS::S3::Bucket}
  Nested: {Type: AWS::Serverless::Application, Properties: {Location: nested.yaml}}
`
	scan, got := scanCFN(t, template)
	if !slices.Equal(scan.Unmapped, []string{"AWS::Serverless::Application"}) {
		t.Errorf("unmapped: %v", scan.Unmapped)
	}
	wantActions(t, "SAM", got, []string{
		"lambda:CreateFunction", "s3:GetObject", "lambda:GetLayerVersion", "lambda:PublishVersion", "lambda:CreateAlias", "lambda:AddPermission",
		"iam:CreateRole", "iam:AttachRolePolicy", "iam:PutRolePolicy", "iam:PassRole",
		"events:PutRule", "events:PutTargets", "events:RemoveTargets", "s3:PutBucketNotification",
		"codedeploy:CreateDeploymentGroup", "codedeploy:CreateDeployment", "apigateway:POST",
	}, []string{"ecr:BatchGetImage", "ec2:DescribeVpcs", "s3:GetObjectVersion"})

	policies, err := DeclaredPoliciesCloudFormation(writeScanInput(t, "template.yaml", template))
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, p := range policies {
		if p.Owner == "OrdersRole Policies[0]" || p.Owner == "OrdersRole Policies[1]" {
			for _, s := range p.Statements {
				actions = append(actions, s.Actions...)
			}
		}
	}
	if !slices.Contains(actions, "dynamodb:PutItem") || !slices.Contains(actions, "*") {
		t.Errorf("declared: %+v", policies)
	}
}

func TestVersionsAreTheirResources(t *testing.T) {
	scan, got := scanCFN(t, `
Resources:
  F: {Type: AWS::Lambda::Function, Properties: {Role: arn:aws:iam::111122223333:role/r, Code: {ImageUri: x}, VpcConfig: {SubnetIds: [s]}}}
  V: {Type: AWS::Lambda::Version, Properties: {FunctionName: !GetAtt F.Arn}}
  M: {Type: AWS::StepFunctions::StateMachine, Properties: {RoleArn: arn:aws:iam::111122223333:role/r, DefinitionS3Location: {Bucket: b, Key: k}}}
  W: {Type: AWS::StepFunctions::StateMachineVersion, Properties: {StateMachineArn: !Ref M}}
`)
	if len(scan.Unmapped) != 0 || len(scan.Instances) != 2 {
		t.Errorf("got %d resources, unmapped %v", len(scan.Instances), scan.Unmapped)
	}
	wantActions(t, "versions", got, []string{"lambda:PublishVersion", "states:PublishStateMachineVersion", "states:DeleteStateMachineVersion",
		"ecr:BatchGetImage", "ec2:DescribeVpcs", "s3:GetObject"}, []string{"codedeploy:CreateDeployment"})

	scan, got = scanCFN(t, "Resources:\n  V: {Type: AWS::Lambda::Version, Properties: {FunctionName: elsewhere}}\n  F: {Type: AWS::Lambda::Function}\n")
	if !slices.Equal(scan.Unmapped, []string{"AWS::Lambda::Version"}) {
		t.Errorf("a version of a function from elsewhere: unmapped %v", scan.Unmapped)
	}
	wantActions(t, "no version", got, []string{"lambda:CreateFunction"}, []string{"lambda:PublishVersion", "lambda:GetFunctionConfiguration"})
}

func TestRoleSettingsOnUpdateAndDelete(t *testing.T) {
	for _, c := range []struct {
		on        Action
		attrs     map[string]string
		declared  []string
		want, not []string
	}{
		{ActionUpdate, nil, nil, nil, []string{"iam:AttachRolePolicy", "iam:PutRolePolicy", "iam:PutRolePermissionsBoundary", "iam:UpdateRoleDescription"}},
		{ActionUpdate, nil, []string{"managed_policy_arns", "inline_policy", "permissions_boundary", "description"},
			[]string{"iam:AttachRolePolicy", "iam:DetachRolePolicy", "iam:PutRolePolicy", "iam:DeleteRolePolicy", "iam:PutRolePermissionsBoundary", "iam:UpdateRoleDescription"}, nil},
		{ActionDelete, nil, []string{"ManagedPolicyArns", "Policies"}, []string{"iam:DetachRolePolicy", "iam:DeleteRolePolicy"}, nil},
		{ActionDelete, map[string]string{"force_detach_policies": "false"}, nil, nil, []string{"iam:DetachRolePolicy", "iam:DeleteRolePolicy"}},
	} {
		wantActions(t, fmt.Sprint(c.on, c.declared), actionsFor("aws_iam_role", c.on, c.attrs, c.declared...), c.want, c.not)
	}
}

// With a plan, only s3_key changes in most deploys.
func TestLambdaCodeUpdateFromAPlan(t *testing.T) {
	update := func(changed string, attrs map[string]string, planned ...string) string {
		set := map[string]bool{}
		for _, k := range planned {
			set[k] = true
		}
		inst := ResourceInstance{Type: "aws_lambda_function", Name: "f", Action: ActionUpdate, Attrs: attrs, Declared: set, Planned: set, Changed: map[string]bool{changed: true}}
		return " " + strings.Join(LookupInstances([]ResourceInstance{inst}).Actions, " ") + " "
	}
	wantActions(t, "a new key", update("s3key", map[string]string{"publish": "true"}, "s3bucket", "s3key", "publish"),
		[]string{"s3:GetObject", "lambda:PublishVersion", "lambda:GetFunctionConfiguration"}, []string{"s3:GetObjectVersion", "ecr:BatchGetImage"})
	wantActions(t, "a new file", update("sourcecodehash", map[string]string{"publish": "false"}, "filename", "sourcecodehash", "publish"),
		nil, []string{"s3:GetObject", "lambda:PublishVersion"})
	wantActions(t, "more memory", update("memorysize", nil, "s3bucket", "s3key", "memorysize"), nil, []string{"s3:GetObject", "lambda:PublishVersion"})
	wantActions(t, "an image", update("architectures", nil, "imageuri", "architectures"), []string{"ecr:BatchGetImage"}, []string{"s3:GetObject"})
}
