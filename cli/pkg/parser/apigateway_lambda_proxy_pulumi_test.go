package parser

import "testing"

// pulumiHTTPAPIFixture is Pulumi's counterpart to httpAPIFixture/
// cfnHTTPAPIFixture — same real shape, but reflecting an already-deployed
// stack export where every cross-resource reference is a real, resolved
// value (see pulumiAPIGatewayLambdaProxyTargets' doc comment for why this
// is simpler than Terraform's pre-apply plan or CloudFormation's static
// template).
func pulumiHTTPAPIFixture(routeAuth, extraResources string) []byte {
	if routeAuth == "" {
		routeAuth = "NONE"
	}
	return []byte(`{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:stack::proj::aws:apigatewayv2/api:Api::httpApi", "type": "aws:apigatewayv2/api:Api", "custom": true,
      "inputs": {"name": "my-http-api", "protocolType": "HTTP"},
      "outputs": {"id": "abc123"}},
    {"urn": "urn:pulumi:stack::proj::aws:lambda/function:Function::handler", "type": "aws:lambda/function:Function", "custom": true,
      "inputs": {"memorySize": 512},
      "outputs": {"id": "my-simple-handler", "arn": "arn:aws:lambda:us-east-1:123456789012:function:my-simple-handler"}},
    {"urn": "urn:pulumi:stack::proj::aws:apigatewayv2/integration:Integration::lambda", "type": "aws:apigatewayv2/integration:Integration", "custom": true,
      "inputs": {"apiId": "abc123", "integrationType": "AWS_PROXY", "integrationUri": "arn:aws:apigateway:us-east-1:lambda:path/2015-03-31/functions/arn:aws:lambda:us-east-1:123456789012:function:my-simple-handler/invocations"},
      "outputs": {"id": "int123"}},
    {"urn": "urn:pulumi:stack::proj::aws:apigatewayv2/route:Route::default", "type": "aws:apigatewayv2/route:Route", "custom": true,
      "inputs": {"apiId": "abc123", "routeKey": "$default", "authorizationType": "` + routeAuth + `"},
      "outputs": {}},
    {"urn": "urn:pulumi:stack::proj::aws:lambda/permission:Permission::apigw", "type": "aws:lambda/permission:Permission", "custom": true,
      "inputs": {"action": "lambda:InvokeFunction", "function": "my-simple-handler", "principal": "apigateway.amazonaws.com", "sourceArn": "arn:aws:execute-api:us-east-1:123456789012:abc123/*/*"},
      "outputs": {}}
    ` + extraResources + `
  ]}
}`)
}

func TestPulumiAPIGatewayLambdaProxyTargetsSimpleProxyConfirmed(t *testing.T) {
	infra, err := loadPulumiBytes(pulumiHTTPAPIFixture("", ""))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "my-simple-handler" {
		t.Errorf("APIGatewayLambdaProxySimpleTarget = %q, want %q", api.APIGatewayLambdaProxySimpleTarget, "my-simple-handler")
	}
}

func TestPulumiAPIGatewayLambdaProxyTargetsDisqualifiedByNonNoneAuth(t *testing.T) {
	infra, err := loadPulumiBytes(pulumiHTTPAPIFixture("CUSTOM", ""))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target when route authorizationType is CUSTOM, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}

func TestPulumiAPIGatewayLambdaProxyTargetsDisqualifiedByAuthorizer(t *testing.T) {
	extra := `,
    {"urn": "urn:pulumi:stack::proj::aws:apigatewayv2/authorizer:Authorizer::custom", "type": "aws:apigatewayv2/authorizer:Authorizer", "custom": true,
      "inputs": {"apiId": "abc123"}, "outputs": {}}`
	infra, err := loadPulumiBytes(pulumiHTTPAPIFixture("", extra))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target when an authorizer references this API, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}

func TestPulumiAPIGatewayLambdaProxyTargetsDisqualifiedByUsagePlanInfraWide(t *testing.T) {
	extra := `,
    {"urn": "urn:pulumi:stack::proj::aws:apigateway/usagePlan:UsagePlan::plan", "type": "aws:apigateway/usagePlan:UsagePlan", "custom": true,
      "inputs": {}, "outputs": {}}`
	infra, err := loadPulumiBytes(pulumiHTTPAPIFixture("", extra))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target when a usage plan exists anywhere in the stack, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}
