package cfntemplate

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cfnyaml"
)

type resource struct {
	Type       string
	Properties map[string]any
	DependsOn  any
}

func expandSAM(t *testing.T, template string, params map[string]any) map[string]resource {
	t.Helper()
	data, err := cfnyaml.ToJSON([]byte(template))
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := ForPrices(data, params)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct{ Resources map[string]resource }
	if err := json.Unmarshal(expanded.JSON, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Resources
}

func types(resources map[string]resource) map[string]string {
	out := map[string]string{}
	for id, r := range resources {
		out[id] = r.Type
	}
	return out
}

// Every case and its names come from AWS's translator (aws-sam-translator
// 1.118.0), except a version's, which ends in a hash of the code; compared
// with its 580 example templates when this was written.
func TestSAMResources(t *testing.T) {
	const alias = "\n    Type: AWS::Serverless::Function\n    Properties: {AutoPublishAlias: "
	for name, c := range map[string]struct {
		template string
		want     map[string]string
	}{
		"function with an alias": {
			"Parameters: {Name: {Type: String, Default: live}}\nResources:\n  F:" + alias + "blue-green_1}\n  G:" + alias + "!Ref Name}\n",
			map[string]string{
				"F": "AWS::Lambda::Function", "FAliasblueDgreenU1": "AWS::Lambda::Alias", "FVersion": "AWS::Lambda::Version", "FRole": "AWS::IAM::Role",
				"G": "AWS::Lambda::Function", "GAliaslive": "AWS::Lambda::Alias", "GVersion": "AWS::Lambda::Version", "GRole": "AWS::IAM::Role",
			},
		},
		"implicit APIs": {
			`
Resources:
  F:
    Type: AWS::Serverless::Function
    Properties:
      Events:
        A: {Type: Api, Properties: {Path: /, Method: get}}
        B: {Type: HttpApi}
`,
			map[string]string{
				"F": "AWS::Lambda::Function", "FRole": "AWS::IAM::Role",
				"FAPermissionProd": "AWS::Lambda::Permission", "FBPermission": "AWS::Lambda::Permission",
				"ServerlessRestApi": "AWS::ApiGateway::RestApi", "ServerlessRestApiProdStage": "AWS::ApiGateway::Stage",
				"ServerlessRestApiDeployment": "AWS::ApiGateway::Deployment",
				"ServerlessHttpApi":           "AWS::ApiGatewayV2::Api", "ServerlessHttpApiApiGatewayDefaultStage": "AWS::ApiGatewayV2::Stage",
			},
		},
		"declared APIs": {
			`
Parameters: {Env: {Type: String, Default: dev}}
Resources:
  A: {Type: AWS::Serverless::Api, Properties: {StageName: v1}}
  B: {Type: AWS::Serverless::Api, Properties: {StageName: my-stage}}
  C: {Type: AWS::Serverless::Api, Properties: {StageName: !Sub "${Env}"}}
  D: {Type: AWS::Serverless::HttpApi}
  F:
    Type: AWS::Serverless::Function
    Properties:
      Events:
        A: {Type: Api, Properties: {Path: /, Method: get, RestApiId: !Ref A}}
        D: {Type: HttpApi, Properties: {ApiId: !Ref D}}
`,
			map[string]string{
				"A": "AWS::ApiGateway::RestApi", "Av1Stage": "AWS::ApiGateway::Stage",
				"B": "AWS::ApiGateway::RestApi", "BStagea9d64949ee": "AWS::ApiGateway::Stage",
				"C": "AWS::ApiGateway::RestApi", "CStage": "AWS::ApiGateway::Stage",
				"D": "AWS::ApiGatewayV2::Api", "DApiGatewayDefaultStage": "AWS::ApiGatewayV2::Stage",
				"ADeployment": "AWS::ApiGateway::Deployment", "BDeployment": "AWS::ApiGateway::Deployment", "CDeployment": "AWS::ApiGateway::Deployment",
				"F": "AWS::Lambda::Function", "FRole": "AWS::IAM::Role",
				"FAPermissionv1": "AWS::Lambda::Permission", "FDPermission": "AWS::Lambda::Permission",
			},
		},
		"queues and topics nobody declared": {
			`
Resources:
  F:
    Type: AWS::Serverless::Function
    Properties:
      EventInvokeConfig:
        DestinationConfig:
          OnSuccess: {Type: SNS}
          OnFailure: {Type: SQS, Destination: !If [Own, !Ref Q, !Ref AWS::NoValue]}
      Events:
        A: {Type: Schedule, Properties: {Schedule: rate(1 day), DeadLetterConfig: {Type: SQS}}}
        B: {Type: EventBridgeRule, Properties: {DeadLetterConfig: {Type: SQS, QueueLogicalId: Failed}}}
        C: {Type: ScheduleV2, Properties: {DeadLetterConfig: {Arn: an-arn}}}
        D: {Type: SNS, Properties: {Topic: !Ref T, SqsSubscription: true}}
        E: {Type: SNS, Properties: {Topic: !Ref T, SqsSubscription: {QueueArn: an-arn, QueueUrl: a-url}}}
  S:
    Type: AWS::Serverless::StateMachine
    Properties:
      Events:
        A: {Type: CloudWatchEvent, Properties: {DeadLetterConfig: {Type: SQS}}}
  T: {Type: AWS::SNS::Topic, Properties: {FifoTopic: true}}
`,
			map[string]string{
				"F": "AWS::Lambda::Function", "S": "AWS::StepFunctions::StateMachine", "T": "AWS::SNS::Topic",
				"FEventInvokeConfigOnSuccessTopic": "AWS::SNS::Topic", "FEventInvokeConfigOnFailureQueue": "AWS::SQS::Queue",
				"FAQueue": "AWS::SQS::Queue", "Failed": "AWS::SQS::Queue", "FDQueue": "AWS::SQS::Queue", "SAQueue": "AWS::SQS::Queue",
				"FAQueuePolicy": "AWS::SQS::QueuePolicy", "FBQueuePolicy": "AWS::SQS::QueuePolicy", "FDQueuePolicy": "AWS::SQS::QueuePolicy", "FEQueuePolicy": "AWS::SQS::QueuePolicy", "SAQueuePolicy": "AWS::SQS::QueuePolicy",
				"FA": "AWS::Events::Rule", "FB": "AWS::Events::Rule", "SA": "AWS::Events::Rule", "FC": "AWS::Scheduler::Schedule",
				"FAPermission": "AWS::Lambda::Permission", "FBPermission": "AWS::Lambda::Permission",
				"FD": "AWS::SNS::Subscription", "FE": "AWS::SNS::Subscription",
				"FDEventSourceMapping": "AWS::Lambda::EventSourceMapping", "FEEventSourceMapping": "AWS::Lambda::EventSourceMapping",
				"FEventInvokeConfig": "AWS::Lambda::EventInvokeConfig",
				"FRole":              "AWS::IAM::Role", "FCRole": "AWS::IAM::Role", "SRole": "AWS::IAM::Role", "SARole": "AWS::IAM::Role",
			},
		},
		"others": {
			`
Resources:
  L: {Type: AWS::Serverless::LayerVersion, Properties: {ContentUri: layer/}}
  N: {Type: AWS::Serverless::Application, Properties: {Location: nested.yaml}}
  W: {Type: AWS::Serverless::WebSocketApi}
  Q: {Type: AWS::SQS::Queue}
`,
			map[string]string{
				"L": "AWS::Lambda::LayerVersion", "N": "AWS::Serverless::Application",
				"W": "AWS::Serverless::WebSocketApi", "Q": "AWS::SQS::Queue",
			},
		},
	} {
		if got := types(expandSAM(t, c.template, nil)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", name, got, c.want)
		}
	}
}

func TestSAMProperties(t *testing.T) {
	got := expandSAM(t, `
Parameters: {Units: {Type: Number, Default: 3}}
Globals:
  Function:
    MemorySize: 512
    Architectures: [x86_64]
    Layers: [one]
    Environment: {Variables: {A: 1, B: 2}}
    VpcConfig: {SubnetIds: [a]}
    Tags: {team: core}
    PropagateTags: true
  Api: {CacheClusterEnabled: true, CacheClusterSize: "1.6"}
  HttpApi: {Tags: {team: web}}
Resources:
  F:
    Type: AWS::Serverless::Function
    DependsOn: T
    Properties:
      MemorySize: 2048
      Architectures: [arm64]
      Layers: [two]
      Environment: {Variables: {B: 3}}
      VpcConfig: !If [Private, {SubnetIds: [b]}, !Ref AWS::NoValue]
      AutoPublishAlias: live
      ProvisionedConcurrencyConfig: {ProvisionedConcurrentExecutions: !Ref Units}
      Events:
        A: {Type: Api, Properties: {Path: /, Method: get}}
        S: {Type: SNS, Properties: {Topic: !Ref Fifo, SqsSubscription: true}}
  G: {Type: AWS::Serverless::Function, IgnoreGlobals: "*"}
  H: {Type: AWS::Serverless::Function, IgnoreGlobals: [MemorySize, Tags]}
  T: {Type: AWS::Serverless::SimpleTable, Properties: {PrimaryKey: {Name: pk, Type: Number}}}
  P: {Type: AWS::Serverless::SimpleTable, Properties: {ProvisionedThroughput: {ReadCapacityUnits: 5}}}
  S: {Type: AWS::Serverless::StateMachine, Properties: {Type: EXPRESS, Name: ship}}
  W: {Type: AWS::Serverless::HttpApi}
  Fifo: {Type: AWS::SNS::Topic, Properties: {FifoTopic: true}}
`, nil)
	team := []any{map[string]any{"Key": "team", "Value": "core"}}
	for _, c := range []struct {
		id, property string
		want         any
	}{
		{"F", "MemorySize", 2048.0},
		{"F", "Architectures", []any{"arm64"}},
		{"F", "Layers", []any{"one", "two"}},
		{"F", "Environment", map[string]any{"Variables": map[string]any{"A": 1.0, "B": 3.0}}},
		{"F", "VpcConfig", map[string]any{"Fn::If": []any{"Private", map[string]any{"SubnetIds": []any{"b"}}, map[string]any{"Ref": "AWS::NoValue"}}}},
		{"F", "Tags", team},
		{"FAliaslive", "ProvisionedConcurrencyConfig", map[string]any{"ProvisionedConcurrentExecutions": map[string]any{"Ref": "Units"}}},
		{"FAliaslive", "FunctionName", map[string]any{"Ref": "F"}},
		{"FSQueue", "FifoQueue", true},
		{"FSQueue", "Tags", team},
		{"G", "MemorySize", nil},
		{"H", "MemorySize", nil},
		{"H", "Layers", []any{"one"}},
		{"H", "Tags", []any{map[string]any{"Key": "lambda:createdBy", "Value": "SAM"}}},
		{"ServerlessRestApiProdStage", "CacheClusterSize", "1.6"},
		{"ServerlessRestApiProdStage", "Tags", team},
		{"T", "BillingMode", "PAY_PER_REQUEST"},
		{"T", "AttributeDefinitions", []any{map[string]any{"AttributeName": "pk", "AttributeType": "N"}}},
		{"P", "BillingMode", nil},
		{"P", "ProvisionedThroughput", map[string]any{"ReadCapacityUnits": 5.0}},
		{"S", "StateMachineType", "EXPRESS"},
		{"S", "StateMachineName", "ship"},
		{"W", "Tags", map[string]any{"team": "web"}},
		{"WApiGatewayDefaultStage", "StageName", "$default"},
	} {
		if v := got[c.id].Properties[c.property]; !reflect.DeepEqual(v, c.want) {
			t.Errorf("%s.%s = %v, want %v", c.id, c.property, v, c.want)
		}
	}
	if got["F"].DependsOn != "T" {
		t.Errorf("DependsOn = %v", got["F"].DependsOn)
	}
}

// A template AWS would refuse is still no reason to crash.
func TestSAMOddTemplates(t *testing.T) {
	for _, template := range []string{
		"Globals: [a]\nResources: {F: {Type: AWS::Serverless::Function}}",
		"Globals: {Function: [a]}\nResources: {F: {Type: AWS::Serverless::Function, Properties: [a]}}",
		"Resources: {F: {Type: AWS::Serverless::Function, Properties: {Events: [a], Tags: [a], AutoPublishAlias: {a: b}, EventInvokeConfig: {DestinationConfig: {OnFailure: a}}}}}",
		"Resources: {F: {Type: AWS::Serverless::Function, Properties: {Events: {A: a, B: {Type: [a]}, C: {Type: HttpApi, Properties: {ApiId: [a]}}, D: {Type: SNS, Properties: {Topic: a, SqsSubscription: [a]}}}}}}",
		"Resources: {T: {Type: AWS::Serverless::SimpleTable, Properties: {PrimaryKey: {Name: [a], Type: {a: b}}}}, U: {Type: AWS::Serverless::SimpleTable, Properties: {PrimaryKey: {}}}}",
		"Resources: {F: {Type: AWS::Serverless::Function, Properties: {Policies: [a, [b], {c: d}, {'Fn::If': [a]}, {SQSPollerPolicy: a}], Role: [a], DeploymentPreference: a, AutoPublishAlias: live, FunctionUrlConfig: {AuthType: [a]}, CodeUri: [a], Connectors: a}, Connectors: [a]}}",
		"Resources: {F: {Type: AWS::Serverless::Function, Properties: {Events: {A: {Type: S3, Properties: {Bucket: [a]}}, B: {Type: Cognito, Properties: {UserPool: !Ref F, Trigger: {a: b}}}, C: {Type: MSK, Properties: {SourceAccessConfigurations: [a], SchemaRegistryConfig: {AccessConfigs: [a]}}}, D: {Type: Schedule, Properties: {DeadLetterConfig: [a]}}}}}}",
		"Resources: {A: {Type: AWS::Serverless::Api, Properties: {Domain: {BasePath: {a: b}, Route53: {IpV6: [a]}, AccessAssociation: a}, Auth: {UsagePlan: {CreateUsagePlan: [a]}, Authorizers: {a: b}}}}, M: {Type: AWS::Serverless::StateMachine, Properties: {Policies: {a: b}, Tracing: a, DeploymentPreference: a, AutoPublishAlias: [a]}}}",
		"Resources: {A: {Type: AWS::Serverless::Api}, B: {Type: AWS::Serverless::HttpApi, IgnoreGlobals: {a: b}, Properties: {StageName: [a], Tags: a}}}",
	} {
		expandSAM(t, template, nil)
		readSAM(t, template)
	}
}
