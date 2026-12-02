package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// httpAPIFixture builds a minimal but real-shaped `terraform show -json`
// plan (planned_values + configuration.root_module) for one HTTP API
// (aws_apigatewayv2_api) fronting one Lambda via a single AWS_PROXY
// integration and a matching aws_lambda_permission — the exact shape
// confirmed against a real `terraform plan` in this session. routeAuth lets
// callers override the route's authorization_type ("NONE" by default);
// extraConfigResources/extraPlannedResources let callers splice in
// additional resources (an authorizer, a second integration, ...) to
// exercise apiGatewayLambdaProxyTargets' disqualifying checks.
func httpAPIFixture(routeAuth, extraConfigResources, extraPlannedResources string) []byte {
	if routeAuth == "" {
		routeAuth = "NONE"
	}
	return []byte(`{
  "planned_values": {"root_module": {"resources": [
    {"address": "aws_apigatewayv2_api.http_api", "type": "aws_apigatewayv2_api", "name": "http_api",
      "values": {"name": "my-http-api", "protocol_type": "HTTP"}},
    {"address": "aws_apigatewayv2_integration.lambda", "type": "aws_apigatewayv2_integration", "name": "lambda",
      "values": {"integration_type": "AWS_PROXY"}},
    {"address": "aws_apigatewayv2_route.default", "type": "aws_apigatewayv2_route", "name": "default",
      "values": {"authorization_type": "` + routeAuth + `", "route_key": "$default"}},
    {"address": "aws_lambda_function.handler", "type": "aws_lambda_function", "name": "handler",
      "values": {"function_name": "my-simple-handler", "memory_size": 512}},
    {"address": "aws_lambda_permission.apigw", "type": "aws_lambda_permission", "name": "apigw",
      "values": {"principal": "apigateway.amazonaws.com", "function_name": "my-simple-handler"}}
    ` + extraPlannedResources + `
  ]}},
  "configuration": {"root_module": {"resources": [
    {"address": "aws_apigatewayv2_integration.lambda", "type": "aws_apigatewayv2_integration", "expressions": {
      "api_id": {"references": ["aws_apigatewayv2_api.http_api.id", "aws_apigatewayv2_api.http_api"]},
      "integration_type": {"constant_value": "AWS_PROXY"},
      "integration_uri": {"references": ["aws_lambda_function.handler.invoke_arn", "aws_lambda_function.handler"]}
    }},
    {"address": "aws_apigatewayv2_route.default", "type": "aws_apigatewayv2_route", "expressions": {
      "api_id": {"references": ["aws_apigatewayv2_api.http_api.id", "aws_apigatewayv2_api.http_api"]},
      "target": {"references": ["aws_apigatewayv2_integration.lambda.id", "aws_apigatewayv2_integration.lambda"]}
    }},
    {"address": "aws_lambda_permission.apigw", "type": "aws_lambda_permission", "expressions": {
      "principal": {"constant_value": "apigateway.amazonaws.com"},
      "function_name": {"references": ["aws_lambda_function.handler.function_name", "aws_lambda_function.handler"]},
      "source_arn": {"references": ["aws_apigatewayv2_api.http_api.execution_arn", "aws_apigatewayv2_api.http_api"]}
    }}
    ` + extraConfigResources + `
  ]}}
}`)
}

func TestAPIGatewayLambdaProxyTargetsHTTPSimpleProxyConfirmed(t *testing.T) {
	infra, err := buildTerraformInfrastructure(httpAPIFixture("", "", ""))
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "my-simple-handler" {
		t.Errorf("APIGatewayLambdaProxySimpleTarget = %q, want %q", api.APIGatewayLambdaProxySimpleTarget, "my-simple-handler")
	}
}

func TestAPIGatewayLambdaProxyTargetsDisqualifiedByNonNoneAuth(t *testing.T) {
	infra, err := buildTerraformInfrastructure(httpAPIFixture("CUSTOM", "", ""))
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target when route authorization is CUSTOM, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}

func TestAPIGatewayLambdaProxyTargetsDisqualifiedByAuthorizer(t *testing.T) {
	extraConfig := `,
    {"address": "aws_apigatewayv2_authorizer.custom", "type": "aws_apigatewayv2_authorizer", "expressions": {
      "api_id": {"references": ["aws_apigatewayv2_api.http_api.id", "aws_apigatewayv2_api.http_api"]}
    }}`
	extraPlanned := `,
    {"address": "aws_apigatewayv2_authorizer.custom", "type": "aws_apigatewayv2_authorizer", "name": "custom", "values": {}}`
	infra, err := buildTerraformInfrastructure(httpAPIFixture("", extraConfig, extraPlanned))
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target when an authorizer references this API, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}

func TestAPIGatewayLambdaProxyTargetsDisqualifiedByNonProxyIntegration(t *testing.T) {
	data := []byte(`{
  "planned_values": {"root_module": {"resources": [
    {"address": "aws_apigatewayv2_api.http_api", "type": "aws_apigatewayv2_api", "name": "http_api",
      "values": {"name": "my-http-api", "protocol_type": "HTTP"}},
    {"address": "aws_apigatewayv2_integration.lambda", "type": "aws_apigatewayv2_integration", "name": "lambda",
      "values": {"integration_type": "HTTP_PROXY"}},
    {"address": "aws_lambda_function.handler", "type": "aws_lambda_function", "name": "handler",
      "values": {"function_name": "my-simple-handler", "memory_size": 512}},
    {"address": "aws_lambda_permission.apigw", "type": "aws_lambda_permission", "name": "apigw",
      "values": {"principal": "apigateway.amazonaws.com", "function_name": "my-simple-handler"}}
  ]}},
  "configuration": {"root_module": {"resources": [
    {"address": "aws_apigatewayv2_integration.lambda", "type": "aws_apigatewayv2_integration", "expressions": {
      "api_id": {"references": ["aws_apigatewayv2_api.http_api.id", "aws_apigatewayv2_api.http_api"]},
      "integration_type": {"constant_value": "HTTP_PROXY"},
      "integration_uri": {"references": ["aws_lambda_function.handler.invoke_arn", "aws_lambda_function.handler"]}
    }},
    {"address": "aws_lambda_permission.apigw", "type": "aws_lambda_permission", "expressions": {
      "principal": {"constant_value": "apigateway.amazonaws.com"},
      "function_name": {"references": ["aws_lambda_function.handler.function_name", "aws_lambda_function.handler"]},
      "source_arn": {"references": ["aws_apigatewayv2_api.http_api.execution_arn", "aws_apigatewayv2_api.http_api"]}
    }}
  ]}}
}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target for a non-AWS_PROXY (HTTP_PROXY) integration, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}

func TestAPIGatewayLambdaProxyTargetsDisqualifiedByMissingPermission(t *testing.T) {
	data := []byte(`{
  "planned_values": {"root_module": {"resources": [
    {"address": "aws_apigatewayv2_api.http_api", "type": "aws_apigatewayv2_api", "name": "http_api",
      "values": {"name": "my-http-api", "protocol_type": "HTTP"}},
    {"address": "aws_apigatewayv2_integration.lambda", "type": "aws_apigatewayv2_integration", "name": "lambda",
      "values": {"integration_type": "AWS_PROXY"}},
    {"address": "aws_lambda_function.handler", "type": "aws_lambda_function", "name": "handler",
      "values": {"function_name": "my-simple-handler", "memory_size": 512}}
  ]}},
  "configuration": {"root_module": {"resources": [
    {"address": "aws_apigatewayv2_integration.lambda", "type": "aws_apigatewayv2_integration", "expressions": {
      "api_id": {"references": ["aws_apigatewayv2_api.http_api.id", "aws_apigatewayv2_api.http_api"]},
      "integration_type": {"constant_value": "AWS_PROXY"},
      "integration_uri": {"references": ["aws_lambda_function.handler.invoke_arn", "aws_lambda_function.handler"]}
    }}
  ]}}
}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target with no aws_lambda_permission wiring the invocation up, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}

func TestAPIGatewayLambdaProxyTargetsDisqualifiedByUsagePlanInfraWide(t *testing.T) {
	extraPlanned := `,
    {"address": "aws_api_gateway_usage_plan.plan", "type": "aws_api_gateway_usage_plan", "name": "plan", "values": {}}`
	extraConfig := `,
    {"address": "aws_api_gateway_usage_plan.plan", "type": "aws_api_gateway_usage_plan", "expressions": {}}`
	infra, err := buildTerraformInfrastructure(httpAPIFixture("", extraConfig, extraPlanned))
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	api := findResourceByType(t, infra.Resources, "api_gateway")
	if api.APIGatewayLambdaProxySimpleTarget != "" {
		t.Errorf("expected no confirmed target when an aws_api_gateway_usage_plan exists anywhere in the infra, got %q", api.APIGatewayLambdaProxySimpleTarget)
	}
}

func findResourceByType(t *testing.T, resources []model.Resource, resourceType string) model.Resource {
	t.Helper()
	for _, r := range resources {
		if r.Type == resourceType {
			return r
		}
	}
	t.Fatalf("no resource of type %q found among %d resources", resourceType, len(resources))
	return model.Resource{}
}
