package cfntemplate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// readSAM returns the resources as iam sees them.
func readSAM(t *testing.T, template string) map[string]resource {
	t.Helper()
	path := filepath.Join(t.TempDir(), "template.yaml")
	if err := os.WriteFile(path, []byte(template), 0o600); err != nil {
		t.Fatal(err)
	}
	expanded, err := ReadForPolicies(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct{ Resources map[string]resource }
	if err := json.Unmarshal(expanded.JSON, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Resources
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// What a function can do is in the role SAM makes for it.
func TestSAMRoles(t *testing.T) {
	const function = "Conditions: {C: !Equals [a, b]}\nResources:\n  F:\n    Type: AWS::Serverless::Function\n    Properties: "
	for name, c := range map[string]struct {
		properties string
		has, not   []string
	}{
		"nothing asked": {"{}", []string{"service-role/AWSLambdaBasicExecutionRole", "lambda.amazonaws.com"}, []string{`"Policies"`, "VPC", "XRay"}},
		"network and tracing": {"{Tracing: Active, VpcConfig: {SubnetIds: [s]}, PermissionsBoundary: b, RolePath: /p/}",
			[]string{"AWSLambdaVPCAccessExecutionRole", "AWSXrayWriteOnlyAccess", `"PermissionsBoundary":"b"`, `"Path":"/p/"`}, nil},
		"a template, a document and a managed policy": {
			"{Policies: [{DynamoDBReadPolicy: {TableName: !Ref T}}, {Version: '2012-10-17', Statement: [{Effect: Allow, Action: 's3:*', Resource: '*'}]}, AmazonS3ReadOnlyAccess]}",
			[]string{"dynamodb:GetItem", `{"Ref":"T"}`, `"Action":"s3:*"`, "AmazonS3ReadOnlyAccess", "FRolePolicy0", "FRolePolicy1"}, []string{`"Ref":"TableName"`, "FRolePolicy2"}},
		"one alone": {"{Policies: {SQSPollerPolicy: {QueueName: q}}}", []string{"sqs:ReceiveMessage"}, nil},
		"either": {"{Policies: [!If [C, {SQSPollerPolicy: {QueueName: q}}, !Ref AWS::NoValue]]}",
			[]string{`{"Fn::If":["C",{"PolicyDocument"`, "sqs:ReceiveMessage"}, nil},
		"queues it reads and writes": {
			"{DeadLetterQueue: {Type: SQS, TargetArn: d}, Events: {Q: {Type: SQS, Properties: {Queue: q}}, K: {Type: Kinesis, Properties: {Stream: k, DestinationConfig: {OnFailure: {Type: SNS, Destination: n}}}}}}",
			[]string{"AWSLambdaSQSQueueExecutionRole", "AWSLambdaKinesisExecutionRole", "sqs:SendMessage", "sns:Publish"}, nil},
		"a broker with its password": {
			"{Events: {M: {Type: MQ, Properties: {Broker: b, SourceAccessConfigurations: [{Type: BASIC_AUTH, URI: u}]}}}}",
			[]string{"secretsmanager:GetSecretValue", "mq:DescribeBroker"}, nil},
	} {
		role := readSAM(t, function+c.properties+"\n")["FRole"]
		got := asJSON(role.Properties)
		if role.Type != "AWS::IAM::Role" {
			t.Errorf("%s: no role", name)
		}
		for _, want := range c.has {
			if !strings.Contains(got, want) {
				t.Errorf("%s: missing %s in %s", name, want, got)
			}
		}
		for _, not := range c.not {
			if strings.Contains(got, not) {
				t.Errorf("%s: %s in %s", name, not, got)
			}
		}
	}

	got := readSAM(t, function+"{Role: an-arn}\n")
	if _, made := got["FRole"]; made || got["F"].Properties["Role"] != "an-arn" {
		t.Errorf("a function with its role: %v", got)
	}
	got = readSAM(t, function+"{Role: !If [C, an-arn, !Ref AWS::NoValue]}\n")
	if want := `{"Fn::If":["C","an-arn",{"Fn::GetAtt":["FRole","Arn"]}]}`; asJSON(got["F"].Properties["Role"]) != want || got["FRole"].Type == "" {
		t.Errorf("a function with a role on one side: %s", asJSON(got["F"].Properties["Role"]))
	}
}

func TestSAMForPolicies(t *testing.T) {
	for name, c := range map[string]struct {
		template string
		want     map[string]string
	}{
		// The deploy may turn it on: its permissions count.
		"a switch nobody knows": {`
Parameters: {On: {Type: String, Default: "false"}}
Resources:
  F:
    Type: AWS::Serverless::Function
    Properties: {Role: r, AutoPublishAlias: live, DeploymentPreference: {Enabled: !Ref On, Type: AllAtOnce}}
`, map[string]string{
			"F": "AWS::Lambda::Function", "FVersion": "AWS::Lambda::Version", "FAliaslive": "AWS::Lambda::Alias",
			"FDeploymentGroup": "AWS::CodeDeploy::DeploymentGroup", "ServerlessDeploymentApplication": "AWS::CodeDeploy::Application", "CodeDeployServiceRole": "AWS::IAM::Role",
		}},
		"a custom domain and a usage plan": {`
Resources:
  A:
    Type: AWS::Serverless::Api
    Properties:
      StageName: v1
      Domain: {DomainName: api.example.com, CertificateArn: c, BasePath: [/one, /two], Route53: {HostedZoneId: Z1}}
      Auth: {UsagePlan: {CreateUsagePlan: PER_API}, Authorizers: {L: {FunctionArn: f}}}
`, map[string]string{
			"A": "AWS::ApiGateway::RestApi", "ADeployment": "AWS::ApiGateway::Deployment", "Av1Stage": "AWS::ApiGateway::Stage",
			"ApiGatewayDomainName" + samHash("api.example.com"): "AWS::ApiGateway::DomainName",
			"AoneBasePathMapping":                               "AWS::ApiGateway::BasePathMapping", "AtwoBasePathMapping": "AWS::ApiGateway::BasePathMapping",
			"RecordSetGroup" + samHash("Z1"): "AWS::Route53::RecordSetGroup",
			"AUsagePlan":                     "AWS::ApiGateway::UsagePlan", "AApiKey": "AWS::ApiGateway::ApiKey", "AUsagePlanKey": "AWS::ApiGateway::UsagePlanKey",
			"ALAuthorizerPermission": "AWS::Lambda::Permission",
		}},
		// Left as written, for the notice of the types nobody reads.
		"a connector inside a resource": {`
Resources:
  F: {Type: AWS::Serverless::Function, Properties: {Role: r}, Connectors: {T: {Properties: {Destination: {Id: T}, Permissions: [Read]}}}}
  T: {Type: AWS::DynamoDB::Table}
`, map[string]string{"F": "AWS::Lambda::Function", "T": "AWS::DynamoDB::Table", "FT": "AWS::Serverless::Connector"}},
	} {
		if got := types(readSAM(t, c.template)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", name, got, c.want)
		}
	}
}

// The function's loop is over something the deploy gives.
func TestSAMInALoopNobodyKnows(t *testing.T) {
	got := readSAM(t, `
Transform: [AWS::LanguageExtensions, AWS::Serverless-2016-10-31]
Parameters: {Names: {Type: CommaDelimitedList}}
Resources:
  Fn::ForEach::Each:
    - Name
    - !Ref Names
    - F${Name}: {Type: AWS::Serverless::Function, Properties: {Policies: [AmazonS3ReadOnlyAccess]}}
`)
	n := 0
	for id, r := range got {
		if !IsUnreadKey(id) {
			t.Errorf("%s isn't marked as one of several", id)
		}
		if r.Type == "AWS::Lambda::Function" || r.Type == "AWS::IAM::Role" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("got %v", got)
	}
}
