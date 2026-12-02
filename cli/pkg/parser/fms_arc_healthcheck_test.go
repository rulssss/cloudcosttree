package parser

import "testing"

// TestRoute53HealthCheckOptionalFeatureCount confirms each real, distinct
// optional feature (HTTPS, string matching, fast request_interval,
// latency measurement) is counted independently and stacks — Round 7
// sweep coverage for the real per-feature AWS surcharge.
func TestRoute53HealthCheckOptionalFeatureCount(t *testing.T) {
	cases := []struct {
		name            string
		checkType       string
		measureLatency  bool
		requestInterval int
		want            int
	}{
		{"plain HTTP, no features", "HTTP", false, 0, 0},
		{"HTTPS alone", "HTTPS", false, 0, 1},
		{"HTTP_STR_MATCH alone", "HTTP_STR_MATCH", false, 0, 1},
		{"HTTPS_STR_MATCH stacks HTTPS+string match", "HTTPS_STR_MATCH", false, 0, 2},
		{"fast interval alone", "HTTP", false, 10, 1},
		{"default 30s interval doesn't count", "HTTP", false, 30, 0},
		{"unset interval doesn't count", "HTTP", false, 0, 0},
		{"measure_latency alone", "TCP", true, 0, 1},
		{"all four stack", "HTTPS_STR_MATCH", true, 10, 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := route53HealthCheckOptionalFeatureCount(tc.checkType, tc.measureLatency, tc.requestInterval)
			if got != tc.want {
				t.Errorf("route53HealthCheckOptionalFeatureCount(%q, %v, %d) = %d, want %d", tc.checkType, tc.measureLatency, tc.requestInterval, got, tc.want)
			}
		})
	}
}

// TestBuildTerraformInfrastructureResolvesRoute53HealthCheckOptionalFeatures
// covers the Terraform aws_route53_health_check case's real
// type/measure_latency/request_interval read.
func TestBuildTerraformInfrastructureResolvesRoute53HealthCheckOptionalFeatures(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_route53_health_check.api",
						"type": "aws_route53_health_check",
						"name": "api",
						"values": {
							"type": "HTTPS_STR_MATCH",
							"measure_latency": true,
							"request_interval": 10
						}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "route53_health_check" {
		t.Errorf("Type = %q, want route53_health_check", r.Type)
	}
	if r.Route53HealthCheckOptionalFeatures != 4 {
		t.Errorf("Route53HealthCheckOptionalFeatures = %d, want 4 (HTTPS+STR_MATCH+fast interval+latency)", r.Route53HealthCheckOptionalFeatures)
	}
}

// TestBuildTerraformInfrastructureResolvesFmsPolicy covers the Terraform
// aws_fms_policy case.
func TestBuildTerraformInfrastructureResolvesFmsPolicy(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{"address": "aws_fms_policy.waf", "type": "aws_fms_policy", "name": "waf", "values": {}}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 || infra.Resources[0].Type != "fms_policy" {
		t.Fatalf("infra.Resources = %+v, want 1 resource of type fms_policy", infra.Resources)
	}
}

// TestBuildTerraformInfrastructureResolvesRoute53RecoveryControlCluster
// covers the Terraform aws_route53recoverycontrolconfig_cluster case.
func TestBuildTerraformInfrastructureResolvesRoute53RecoveryControlCluster(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{"address": "aws_route53recoverycontrolconfig_cluster.main", "type": "aws_route53recoverycontrolconfig_cluster", "name": "main", "values": {}}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 || infra.Resources[0].Type != "route53recoverycontrolconfig_cluster" {
		t.Fatalf("infra.Resources = %+v, want 1 resource of type route53recoverycontrolconfig_cluster", infra.Resources)
	}
}

// TestLoadCloudFormationResolvesRoute53HealthCheckOptionalFeatures mirrors
// the Terraform coverage above for AWS::Route53::HealthCheck.
func TestLoadCloudFormationResolvesRoute53HealthCheckOptionalFeatures(t *testing.T) {
	const sample = `{
  "Resources": {
    "ApiCheck": {
      "Type": "AWS::Route53::HealthCheck",
      "Properties": {
        "HealthCheckConfig": {
          "Type": "HTTPS_STR_MATCH",
          "MeasureLatency": true,
          "RequestInterval": 10
        }
      }
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "route53_health_check" {
		t.Errorf("Type = %q, want route53_health_check", r.Type)
	}
	if r.Route53HealthCheckOptionalFeatures != 4 {
		t.Errorf("Route53HealthCheckOptionalFeatures = %d, want 4", r.Route53HealthCheckOptionalFeatures)
	}
}

// TestLoadCloudFormationResolvesFmsPolicyAndArcCluster mirrors the
// Terraform coverage above for AWS::FMS::Policy and
// AWS::Route53RecoveryControl::Cluster (note the real CFN type name drops
// Terraform's "Config" suffix).
func TestLoadCloudFormationResolvesFmsPolicyAndArcCluster(t *testing.T) {
	const sample = `{
  "Resources": {
    "WafPolicy": {"Type": "AWS::FMS::Policy", "Properties": {}},
    "ArcCluster": {"Type": "AWS::Route53RecoveryControl::Cluster", "Properties": {}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2: %+v", len(infra.Resources), infra.Resources)
	}
	types := map[string]bool{}
	for _, r := range infra.Resources {
		types[r.Type] = true
	}
	if !types["fms_policy"] {
		t.Errorf("missing fms_policy resource: %+v", infra.Resources)
	}
	if !types["route53recoverycontrolconfig_cluster"] {
		t.Errorf("missing route53recoverycontrolconfig_cluster resource: %+v", infra.Resources)
	}
}

// TestLoadPulumiResolvesRoute53HealthCheckOptionalFeatures mirrors the
// Terraform coverage above for aws:route53/healthCheck:HealthCheck.
func TestLoadPulumiResolvesRoute53HealthCheckOptionalFeatures(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:route53/healthCheck:HealthCheck::api", "type": "aws:route53/healthCheck:HealthCheck", "custom": true, "inputs": {
        "type": "HTTPS_STR_MATCH",
        "measureLatency": true,
        "requestInterval": 10
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1: %+v", len(infra.Resources), infra.Resources)
	}
	r := infra.Resources[0]
	if r.Type != "route53_health_check" {
		t.Errorf("Type = %q, want route53_health_check", r.Type)
	}
	if r.Route53HealthCheckOptionalFeatures != 4 {
		t.Errorf("Route53HealthCheckOptionalFeatures = %d, want 4", r.Route53HealthCheckOptionalFeatures)
	}
}

// TestLoadPulumiResolvesFmsPolicyAndArcCluster mirrors the Terraform
// coverage above for aws:fms/policy:Policy and
// aws:route53recoverycontrol/cluster:Cluster (note the real Pulumi module
// name drops Terraform's "config" suffix).
func TestLoadPulumiResolvesFmsPolicyAndArcCluster(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:fms/policy:Policy::waf", "type": "aws:fms/policy:Policy", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:route53recoverycontrol/cluster:Cluster::main", "type": "aws:route53recoverycontrol/cluster:Cluster", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2: %+v", len(infra.Resources), infra.Resources)
	}
	types := map[string]bool{}
	for _, r := range infra.Resources {
		types[r.Type] = true
	}
	if !types["fms_policy"] {
		t.Errorf("missing fms_policy resource: %+v", infra.Resources)
	}
	if !types["route53recoverycontrolconfig_cluster"] {
		t.Errorf("missing route53recoverycontrolconfig_cluster resource: %+v", infra.Resources)
	}
}
