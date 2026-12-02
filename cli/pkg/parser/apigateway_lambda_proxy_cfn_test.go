package parser

import "testing"

// cfnHTTPAPIFixture is CloudFormation's counterpart to httpAPIFixture
// (parser.go's Terraform equivalent) — same real shape (one
// AWS::ApiGatewayV2::Api fronting one Lambda via a single AWS_PROXY
// integration and a matching AWS::Lambda::Permission), Ref-only (see
// cfnAPIGatewayLambdaProxyTargets' doc comment for why Fn::GetAtt/Fn::Sub
// are deliberately not used here). extraResources lets callers splice in
// an authorizer/usage plan/etc. to exercise the disqualifying checks.
func cfnHTTPAPIFixture(routeAuth, extraResources string) []byte {
	if routeAuth == "" {
		routeAuth = "NONE"
	}
	return []byte(`{
  "Resources": {
    "MyApi": {"Type": "AWS::ApiGatewayV2::Api", "Properties": {"Name": "my-http-api", "ProtocolType": "HTTP"}},
    "MyFunction": {"Type": "AWS::Lambda::Function", "Properties": {"FunctionName": "my-simple-handler", "MemorySize": 512}},
    "MyIntegration": {"Type": "AWS::ApiGatewayV2::Integration", "Properties": {
      "ApiId": {"Ref": "MyApi"}, "IntegrationType": "AWS_PROXY", "IntegrationUri": {"Ref": "MyFunction"}
    }},
    "MyRoute": {"Type": "AWS::ApiGatewayV2::Route", "Properties": {
      "ApiId": {"Ref": "MyApi"}, "RouteKey": "$default", "AuthorizationType": "` + routeAuth + `"
    }},
    "MyPermission": {"Type": "AWS::Lambda::Permission", "Properties": {
      "Action": "lambda:InvokeFunction", "FunctionName": {"Ref": "MyFunction"},
      "Principal": "apigateway.amazonaws.com", "SourceArn": {"Ref": "MyApi"}
    }}
    ` + extraResources + `
  }
}`)
}

func TestCFNAPIGatewayLambdaProxyTargetsSimpleProxyConfirmed(t *testing.T) {
	infra, err := loadCloudFormationBytes(cfnHTTPAPIFixture("", ""), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "my-simple-handler" {
		t.Errorf("APIGatewayLambdaProxySimpleTarget = %q, want %q", api.APIGatewayLambdaProxySimpleTarget, "my-simple-handler")
	}
}

func TestCFNAPIGatewayLambdaProxyTargetsDisqualifiedByNonNoneAuth(t *testing.T) {
	infra, err := loadCloudFormationBytes(cfnHTTPAPIFixture("CUSTOM", ""), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target when route AuthorizationType is CUSTOM, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}

func TestCFNAPIGatewayLambdaProxyTargetsDisqualifiedByAuthorizer(t *testing.T) {
	extra := `,
    "MyAuthorizer": {"Type": "AWS::ApiGatewayV2::Authorizer", "Properties": {"ApiId": {"Ref": "MyApi"}}}`
	infra, err := loadCloudFormationBytes(cfnHTTPAPIFixture("", extra), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target when an authorizer references this API, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}

func TestCFNAPIGatewayLambdaProxyTargetsDisqualifiedByUsagePlanInfraWide(t *testing.T) {
	extra := `,
    "MyUsagePlan": {"Type": "AWS::ApiGateway::UsagePlan", "Properties": {}}`
	infra, err := loadCloudFormationBytes(cfnHTTPAPIFixture("", extra), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target when an AWS::ApiGateway::UsagePlan exists anywhere in the template, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}

// TestCFNAPIGatewayLambdaProxyTargetsRESTEmbeddedIntegration confirms the
// REST API case, whose Integration is a property block embedded directly
// on AWS::ApiGateway::Method (not a separate resource type, unlike HTTP
// API's AWS::ApiGatewayV2::Integration above — a real CloudFormation
// schema difference from Terraform's aws_api_gateway_integration).
func TestCFNAPIGatewayLambdaProxyTargetsRESTEmbeddedIntegration(t *testing.T) {
	data := []byte(`{
  "Resources": {
    "MyRestApi": {"Type": "AWS::ApiGateway::RestApi", "Properties": {"Name": "my-rest-api"}},
    "MyFunction": {"Type": "AWS::Lambda::Function", "Properties": {"FunctionName": "my-rest-handler", "MemorySize": 512}},
    "MyMethod": {"Type": "AWS::ApiGateway::Method", "Properties": {
      "RestApiId": {"Ref": "MyRestApi"}, "HttpMethod": "ANY", "AuthorizationType": "NONE",
      "Integration": {"Type": "AWS_PROXY", "IntegrationHttpMethod": "POST", "Uri": {"Ref": "MyFunction"}}
    }},
    "MyPermission": {"Type": "AWS::Lambda::Permission", "Properties": {
      "Action": "lambda:InvokeFunction", "FunctionName": {"Ref": "MyFunction"},
      "Principal": "apigateway.amazonaws.com", "SourceArn": {"Ref": "MyRestApi"}
    }}
  }
}`)
	infra, err := loadCloudFormationBytes(data, nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "my-rest-handler" {
		t.Errorf("APIGatewayLambdaProxySimpleTarget = %q, want %q", api.APIGatewayLambdaProxySimpleTarget, "my-rest-handler")
	}
}
