package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// An API that declares a request limit is not a plain pass-through to its
// Lambda: a Function URL has no limit to put in its place.
func TestAPIGatewayRequestLimitIsNotASimpleProxy(t *testing.T) {
	const simple = "my-simple-handler"
	tfStage := func(values string) model.Infrastructure {
		infra, err := buildTerraformInfrastructure(httpAPIFixture("", `,
    {"address": "aws_apigatewayv2_stage.s", "type": "aws_apigatewayv2_stage", "expressions": {
      "api_id": {"references": ["aws_apigatewayv2_api.http_api.id", "aws_apigatewayv2_api.http_api"]}}}`, `,
    {"address": "aws_apigatewayv2_stage.s", "type": "aws_apigatewayv2_stage", "name": "s", "values": `+values+`}`))
		if err != nil {
			t.Fatal(err)
		}
		return infra
	}
	cfn := func(extra string) model.Infrastructure {
		infra, err := loadCloudFormationBytes(cfnHTTPAPIFixture("", extra), nil)
		if err != nil {
			t.Fatal(err)
		}
		return infra
	}
	pulumi := func(settings string) model.Infrastructure {
		infra, err := loadPulumiBytes(pulumiHTTPAPIFixture("", `,
    {"urn": "urn:pulumi:stack::proj::aws:apigatewayv2/stage:Stage::s", "type": "aws:apigatewayv2/stage:Stage", "custom": true,
      "inputs": {"apiId": "abc123", `+settings+`}, "outputs": {}}`))
		if err != nil {
			t.Fatal(err)
		}
		return infra
	}
	for name, tc := range map[string]struct {
		infra model.Infrastructure
		want  string
	}{
		"terraform, no limit":      {tfStage(`{"default_route_settings":[{"throttling_rate_limit":0,"throttling_burst_limit":null}]}`), simple},
		"terraform, default":       {tfStage(`{"default_route_settings":[{"throttling_rate_limit":50}]}`), ""},
		"terraform, one route":     {tfStage(`{"route_settings":[{"route_key":"GET /a"},{"route_key":"GET /b","throttling_burst_limit":10}]}`), ""},
		"cloudformation, no limit": {cfn(`, "S": {"Type": "AWS::ApiGatewayV2::Stage", "Properties": {"ApiId": {"Ref": "MyApi"}, "DefaultRouteSettings": {"DetailedMetricsEnabled": true}}}`), simple},
		"cloudformation, default":  {cfn(`, "S": {"Type": "AWS::ApiGatewayV2::Stage", "Properties": {"ApiId": {"Ref": "MyApi"}, "DefaultRouteSettings": {"ThrottlingRateLimit": 50}}}`), ""},
		"cloudformation, route":    {cfn(`, "S": {"Type": "AWS::ApiGatewayV2::Stage", "Properties": {"ApiId": {"Ref": "MyApi"}, "RouteSettings": {"GET /a": {"ThrottlingBurstLimit": 5}}}}`), ""},
		"pulumi, no limit":         {pulumi(`"defaultRouteSettings": {"detailedMetricsEnabled": true}`), simple},
		"pulumi, default":          {pulumi(`"defaultRouteSettings": {"throttlingRateLimit": 50}`), ""},
		"pulumi, route":            {pulumi(`"routeSettings": [{"routeKey": "GET /a", "throttlingBurstLimit": 5}]`), ""},
	} {
		if got := findResourceByType(t, tc.infra.Resources, "api_gateway").APIGatewayLambdaProxySimpleTarget; got != tc.want {
			t.Errorf("%s: target = %q, want %q", name, got, tc.want)
		}
	}
}

func TestRESTAPIRequestLimitIsNotASimpleProxy(t *testing.T) {
	cfn := func(extra string) string {
		infra, err := loadCloudFormationBytes([]byte(`{"Resources": {
    "Api": {"Type": "AWS::ApiGateway::RestApi", "Properties": {"Name": "rest"}},
    "Fn": {"Type": "AWS::Lambda::Function", "Properties": {"FunctionName": "h", "MemorySize": 512}},
    "Method": {"Type": "AWS::ApiGateway::Method", "Properties": {"RestApiId": {"Ref": "Api"}, "HttpMethod": "ANY", "AuthorizationType": "NONE",
      "Integration": {"Type": "AWS_PROXY", "Uri": {"Ref": "Fn"}}}},
    "Permission": {"Type": "AWS::Lambda::Permission", "Properties": {"FunctionName": {"Ref": "Fn"}, "Principal": "apigateway.amazonaws.com", "SourceArn": {"Ref": "Api"}}}`+extra+`}}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		return findResourceByType(t, infra.Resources, "api_gateway").APIGatewayLambdaProxySimpleTarget
	}
	for _, tc := range []struct{ extra, want string }{
		{``, "h"},
		{`, "S": {"Type": "AWS::ApiGateway::Stage", "Properties": {"RestApiId": {"Ref": "Api"}, "MethodSettings": [{"HttpMethod": "*", "LoggingLevel": "INFO"}]}}`, "h"},
		{`, "S": {"Type": "AWS::ApiGateway::Stage", "Properties": {"RestApiId": {"Ref": "Api"}, "MethodSettings": [{"HttpMethod": "*", "ThrottlingRateLimit": 5}]}}`, ""},
		{`, "D": {"Type": "AWS::ApiGateway::Deployment", "Properties": {"RestApiId": {"Ref": "Api"}, "StageDescription": {"ThrottlingBurstLimit": 5}}}`, ""},
	} {
		if got := cfn(tc.extra); got != tc.want {
			t.Errorf("CloudFormation %s: target = %q, want %q", tc.extra, got, tc.want)
		}
	}

	tf := func(limit string) string {
		got := infraFromShowJSON(t, `{"planned_values": {"root_module": {"resources": [
 {"address":"aws_api_gateway_rest_api.a","type":"aws_api_gateway_rest_api","name":"a","values":{"name":"a"}},
 {"address":"aws_api_gateway_method.m","type":"aws_api_gateway_method","name":"m","values":{"authorization":"NONE"}},
 {"address":"aws_api_gateway_integration.i","type":"aws_api_gateway_integration","name":"i","values":{"type":"AWS_PROXY"}},
 {"address":"aws_lambda_function.f","type":"aws_lambda_function","name":"f","values":{"function_name":"h","memory_size":512}},
 {"address":"aws_lambda_permission.p","type":"aws_lambda_permission","name":"p","values":{"principal":"apigateway.amazonaws.com","function_name":"h"}},
 {"address":"aws_api_gateway_method_settings.s","type":"aws_api_gateway_method_settings","name":"s","values":{"settings":[{"throttling_rate_limit":`+limit+`,"throttling_burst_limit":-1}]}}
]}}, "configuration": {"root_module": {"resources": [
 {"address":"aws_api_gateway_method.m","type":"aws_api_gateway_method","expressions":{"rest_api_id":{"references":["aws_api_gateway_rest_api.a.id","aws_api_gateway_rest_api.a"]}}},
 {"address":"aws_api_gateway_integration.i","type":"aws_api_gateway_integration","expressions":{"type":{"constant_value":"AWS_PROXY"},"rest_api_id":{"references":["aws_api_gateway_rest_api.a.id","aws_api_gateway_rest_api.a"]},"uri":{"references":["aws_lambda_function.f.invoke_arn","aws_lambda_function.f"]}}},
 {"address":"aws_lambda_permission.p","type":"aws_lambda_permission","expressions":{"principal":{"constant_value":"apigateway.amazonaws.com"},"function_name":{"references":["aws_lambda_function.f.function_name","aws_lambda_function.f"]},"source_arn":{"references":["aws_api_gateway_rest_api.a.execution_arn","aws_api_gateway_rest_api.a"]}}},
 {"address":"aws_api_gateway_method_settings.s","type":"aws_api_gateway_method_settings","expressions":{"rest_api_id":{"references":["aws_api_gateway_rest_api.a.id","aws_api_gateway_rest_api.a"]}}}
]}}}`)
		return got["aws_api_gateway_rest_api.a"].APIGatewayLambdaProxySimpleTarget
	}
	if got := tf("-1"); got != "h" {
		t.Errorf("Terraform without a limit: target = %q, want h", got)
	}
	if got := tf("100"); got != "" {
		t.Errorf("Terraform with a limit: target = %q, want none", got)
	}

	pulumi := func(settings string) string {
		infra, err := loadPulumiBytes([]byte(`{"deployment": {"resources": [
 {"urn":"urn:pulumi:s::p::aws:apigateway/restApi:RestApi::a","type":"aws:apigateway/restApi:RestApi","custom":true,"inputs":{"name":"a"},"outputs":{"id":"api1"}},
 {"urn":"urn:pulumi:s::p::aws:lambda/function:Function::f","type":"aws:lambda/function:Function","custom":true,"inputs":{"memorySize":512},"outputs":{"id":"h","arn":"arn:aws:lambda:us-east-1:123456789012:function:h"}},
 {"urn":"urn:pulumi:s::p::aws:apigateway/integration:Integration::i","type":"aws:apigateway/integration:Integration","custom":true,"inputs":{"restApi":"api1","type":"AWS_PROXY","uri":"arn:aws:apigateway:us-east-1:lambda:path/2015-03-31/functions/arn:aws:lambda:us-east-1:123456789012:function:h/invocations"},"outputs":{}},
 {"urn":"urn:pulumi:s::p::aws:lambda/permission:Permission::p","type":"aws:lambda/permission:Permission","custom":true,"inputs":{"function":"h","principal":"apigateway.amazonaws.com","sourceArn":"arn:aws:execute-api:us-east-1:123456789012:api1/*/*"},"outputs":{}},
 {"urn":"urn:pulumi:s::p::aws:apigateway/methodSettings:MethodSettings::s","type":"aws:apigateway/methodSettings:MethodSettings","custom":true,"inputs":{"restApi":"api1","settings":` + settings + `},"outputs":{}}
]}}`))
		if err != nil {
			t.Fatal(err)
		}
		return findResourceByType(t, infra.Resources, "api_gateway").APIGatewayLambdaProxySimpleTarget
	}
	if got := pulumi(`{"loggingLevel":"INFO"}`); got != "h" {
		t.Errorf("Pulumi without a limit: target = %q, want h", got)
	}
	if got := pulumi(`{"throttlingBurstLimit":5}`); got != "" {
		t.Errorf("Pulumi with a limit: target = %q, want none", got)
	}
}
