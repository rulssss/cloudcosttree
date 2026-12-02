package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 47: a multi-variant SageMaker real-time inference endpoint (A/B
// test, or a shadow variant) was priced against production_variants[0]
// only. AWS provisions and bills the instances of *every* production
// variant — initial_variant_weight only routes request traffic — so the
// tool undercharged a two-variant endpoint by ~2x. Every instance-based
// variant is now priced: the first on the endpoint resource itself, the
// rest as synthetic "sagemaker_endpoint" children.

func sagemakerVariantChildInstanceTypes(r model.Resource) []string {
	var out []string
	for _, c := range r.Children {
		if c.Type == "sagemaker_endpoint" {
			out = append(out, c.InstanceType)
		}
	}
	return out
}

func TestTerraformSageMakerEndpointPricesEveryVariant(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_sagemaker_endpoint_configuration", "name": "cfg", "instances": [{"attributes": {"name": "ab-config", "production_variants": [
      {"instance_type": "ml.m5.xlarge", "initial_instance_count": 1, "variant_name": "Variant1"},
      {"instance_type": "ml.c5.2xlarge", "initial_instance_count": 2, "variant_name": "Variant2"},
      {"serverless_config": [{"max_concurrency": 10, "memory_size_in_mb": 2048}], "variant_name": "ServerlessVariant"}
    ]}}]},
    {"mode": "managed", "type": "aws_sagemaker_endpoint", "name": "ep", "instances": [{"attributes": {"id": "ep", "endpoint_config_name": "ab-config"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	var ep model.Resource
	for _, r := range infra.Resources {
		if r.Type == "sagemaker_endpoint" {
			ep = r
		}
	}
	if ep.InstanceType != "ml.m5.xlarge" || ep.Count != 1 {
		t.Errorf("endpoint = %+v, want first variant ml.m5.xlarge x1 on the resource itself", ep)
	}
	got := sagemakerVariantChildInstanceTypes(ep)
	if len(got) != 1 || got[0] != "ml.c5.2xlarge" {
		t.Fatalf("variant children = %v, want exactly [ml.c5.2xlarge] (serverless variant skipped)", got)
	}
	if ep.Children[0].Count != 2 {
		t.Errorf("second variant child Count = %d, want 2", ep.Children[0].Count)
	}
}

func TestTerraformSageMakerEndpointSingleVariantUnchanged(t *testing.T) {
	const sample = `{
  "version": 4,
  "resources": [
    {"mode": "managed", "type": "aws_sagemaker_endpoint_configuration", "name": "cfg", "instances": [{"attributes": {"name": "solo", "production_variants": [{"instance_type": "ml.m5.xlarge", "initial_instance_count": 3, "variant_name": "AllTraffic"}]}}]},
    {"mode": "managed", "type": "aws_sagemaker_endpoint", "name": "ep", "instances": [{"attributes": {"id": "ep", "endpoint_config_name": "solo"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	for _, r := range infra.Resources {
		if r.Type == "sagemaker_endpoint" {
			if r.InstanceType != "ml.m5.xlarge" || r.Count != 3 || len(r.Children) != 0 {
				t.Errorf("endpoint = %+v, want ml.m5.xlarge x3 with no children", r)
			}
		}
	}
}

func TestCloudFormationSageMakerEndpointPricesEveryVariant(t *testing.T) {
	const cfn = `{
  "Resources": {
    "Cfg": {"Type": "AWS::SageMaker::EndpointConfig", "Properties": {"ProductionVariants": [
      {"InstanceType": "ml.m5.xlarge", "InitialInstanceCount": 1, "VariantName": "V1"},
      {"InstanceType": "ml.c5.2xlarge", "InitialInstanceCount": 2, "VariantName": "V2"}
    ]}},
    "Ep": {"Type": "AWS::SageMaker::Endpoint", "Properties": {"EndpointConfigName": {"Ref": "Cfg"}}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var ep model.Resource
	for _, r := range infra.Resources {
		if r.Type == "sagemaker_endpoint" {
			ep = r
		}
	}
	if ep.InstanceType != "ml.m5.xlarge" || ep.Count != 1 {
		t.Errorf("endpoint = %+v, want first variant on the resource", ep)
	}
	got := sagemakerVariantChildInstanceTypes(ep)
	if len(got) != 1 || got[0] != "ml.c5.2xlarge" || ep.Children[0].Count != 2 {
		t.Errorf("variant children = %v (counts: %+v), want [ml.c5.2xlarge] x2", got, ep.Children)
	}
}

func TestPulumiSageMakerEndpointPricesEveryVariant(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:sagemaker/endpointConfiguration:EndpointConfiguration::cfg", "type": "aws:sagemaker/endpointConfiguration:EndpointConfiguration", "custom": true,
      "inputs": {"productionVariants": [
        {"instanceType": "ml.m5.xlarge", "initialInstanceCount": 1, "variantName": "V1"},
        {"instanceType": "ml.c5.2xlarge", "initialInstanceCount": 2, "variantName": "V2"}
      ]}, "outputs": {"name": "ab-config"}},
    {"urn": "urn:pulumi:s::p::aws:sagemaker/endpoint:Endpoint::ep", "type": "aws:sagemaker/endpoint:Endpoint", "custom": true,
      "inputs": {"endpointConfigName": "ab-config"}}
  ]}
}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var ep model.Resource
	for _, r := range infra.Resources {
		if r.Type == "sagemaker_endpoint" {
			ep = r
		}
	}
	if ep.InstanceType != "ml.m5.xlarge" || ep.Count != 1 {
		t.Errorf("endpoint = %+v, want first variant on the resource", ep)
	}
	got := sagemakerVariantChildInstanceTypes(ep)
	if len(got) != 1 || got[0] != "ml.c5.2xlarge" || ep.Children[0].Count != 2 {
		t.Errorf("variant children = %v (children: %+v), want [ml.c5.2xlarge] x2", got, ep.Children)
	}
}
