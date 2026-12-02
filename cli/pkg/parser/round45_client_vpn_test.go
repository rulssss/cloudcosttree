package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 45: an AWS Client VPN endpoint's real bulk pricing SKU
// ("ClientVPN-EndpointHours", $0.10/hr in us-east-1) is described as "per
// Client VPN Endpoint Association Hour" — AWS bills it per associated
// subnet (aws_ec2_client_vpn_network_association), not per endpoint. A
// typical HA Client VPN associates one subnet per AZ (2-3), so the tool's
// previous flat one-endpoint-hour price undercharged the fixed cost by 1/N.
// The parser now carries the real association count onto the endpoint's
// Resource.Count; an endpoint with no resolvable associations falls back to
// one endpoint-hour (Count 0 → resourceCount defaults to 1), same
// conservative posture as every other unresolved cross-reference in this
// package.

func TestTerraformClientVPNAssociationCount_ConfigGraph(t *testing.T) {
	// Fresh plan: client_vpn_endpoint_id = aws_ec2_client_vpn_endpoint.cvpn.id
	// is "known after apply", so the association's real endpoint id is
	// absent from planned_values and must be resolved from the config
	// reference graph.
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ec2_client_vpn_endpoint.cvpn", "type": "aws_ec2_client_vpn_endpoint", "name": "cvpn", "values": {}},
			{"address": "aws_ec2_client_vpn_network_association.a", "type": "aws_ec2_client_vpn_network_association", "name": "a", "values": {}},
			{"address": "aws_ec2_client_vpn_network_association.b", "type": "aws_ec2_client_vpn_network_association", "name": "b", "values": {}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_ec2_client_vpn_endpoint.cvpn", "type": "aws_ec2_client_vpn_endpoint", "expressions": {}},
			{"address": "aws_ec2_client_vpn_network_association.a", "type": "aws_ec2_client_vpn_network_association", "expressions": {
				"client_vpn_endpoint_id": {"references": ["aws_ec2_client_vpn_endpoint.cvpn.id", "aws_ec2_client_vpn_endpoint.cvpn"]}}},
			{"address": "aws_ec2_client_vpn_network_association.b", "type": "aws_ec2_client_vpn_network_association", "expressions": {
				"client_vpn_endpoint_id": {"references": ["aws_ec2_client_vpn_endpoint.cvpn.id", "aws_ec2_client_vpn_endpoint.cvpn"]}}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	ep, ok := eipByName(infra.Resources)["cvpn"]
	if !ok {
		t.Fatalf("endpoint not found among mapped resources: %+v", infra.Resources)
	}
	if ep.Type != "ec2_client_vpn_endpoint" || ep.Count != 2 {
		t.Errorf("endpoint = %+v, want Type=ec2_client_vpn_endpoint Count=2 (2 subnet associations)", ep)
	}
}

func TestTerraformClientVPNAssociationCount_StateFile(t *testing.T) {
	// Applied state: no configuration graph, but the association carries the
	// real endpoint id directly.
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ec2_client_vpn_endpoint.cvpn", "type": "aws_ec2_client_vpn_endpoint", "name": "cvpn", "values": {"id": "cvpn-endpoint-0abc"}},
			{"address": "aws_ec2_client_vpn_network_association.a", "type": "aws_ec2_client_vpn_network_association", "name": "a", "values": {"client_vpn_endpoint_id": "cvpn-endpoint-0abc"}},
			{"address": "aws_ec2_client_vpn_network_association.b", "type": "aws_ec2_client_vpn_network_association", "name": "b", "values": {"client_vpn_endpoint_id": "cvpn-endpoint-0abc"}},
			{"address": "aws_ec2_client_vpn_network_association.c", "type": "aws_ec2_client_vpn_network_association", "name": "c", "values": {"client_vpn_endpoint_id": "cvpn-endpoint-0abc"}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	ep, ok := eipByName(infra.Resources)["cvpn"]
	if !ok {
		t.Fatalf("endpoint not found among mapped resources: %+v", infra.Resources)
	}
	if ep.Type != "ec2_client_vpn_endpoint" || ep.Count != 3 {
		t.Errorf("endpoint = %+v, want Type=ec2_client_vpn_endpoint Count=3 (3 subnet associations)", ep)
	}
}

func TestLoadTerraformStateClientVPNAssociationCount(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_ec2_client_vpn_endpoint", "name": "cvpn", "instances": [{"attributes": {"id": "cvpn-endpoint-0abc"}}]},
    {"mode": "managed", "type": "aws_ec2_client_vpn_network_association", "name": "a", "instances": [{"attributes": {"client_vpn_endpoint_id": "cvpn-endpoint-0abc"}}]},
    {"mode": "managed", "type": "aws_ec2_client_vpn_network_association", "name": "b", "instances": [{"attributes": {"client_vpn_endpoint_id": "cvpn-endpoint-0abc"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	var ep model.Resource
	for _, r := range flattenResources(infra.Resources) {
		if r.Name == "cvpn" {
			ep = r
		}
	}
	if ep.Type != "ec2_client_vpn_endpoint" || ep.Count != 2 {
		t.Errorf("ep = %+v, want Type=ec2_client_vpn_endpoint Count=2", ep)
	}
}

// No associations resolvable → falls back to one endpoint-hour (Count 0,
// resourceCount defaults to 1), not $0 — same conservative "unresolved
// cross-reference keeps the old estimate" posture as every other
// cross-reference in this package.
func TestTerraformClientVPNEndpointWithNoAssociationsFallsBackToOne(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ec2_client_vpn_endpoint.lonely", "type": "aws_ec2_client_vpn_endpoint", "name": "lonely", "values": {}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	ep, ok := eipByName(infra.Resources)["lonely"]
	if !ok {
		t.Fatalf("endpoint not found among mapped resources: %+v", infra.Resources)
	}
	if ep.Type != "ec2_client_vpn_endpoint" || ep.Count != 0 {
		t.Errorf("endpoint = %+v, want Type=ec2_client_vpn_endpoint Count=0 (defaults to 1 via resourceCount)", ep)
	}
}

func TestCloudFormationClientVPNAssociationCount(t *testing.T) {
	const cfn = `{
  "Resources": {
    "MyEndpoint": {"Type": "AWS::EC2::ClientVpnEndpoint", "Properties": {}},
    "AssocA": {"Type": "AWS::EC2::ClientVpnTargetNetworkAssociation", "Properties": {"ClientVpnEndpointId": {"Ref": "MyEndpoint"}, "SubnetId": "subnet-a"}},
    "AssocB": {"Type": "AWS::EC2::ClientVpnTargetNetworkAssociation", "Properties": {"ClientVpnEndpointId": {"Ref": "MyEndpoint"}, "SubnetId": "subnet-b"}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	ep := byName["MyEndpoint"]
	if ep.Type != "ec2_client_vpn_endpoint" || ep.Count != 2 {
		t.Errorf("MyEndpoint = %+v, want Type=ec2_client_vpn_endpoint Count=2", ep)
	}
}

func TestPulumiClientVPNAssociationCount(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:ec2clientvpn/endpoint:Endpoint::cvpn", "type": "aws:ec2clientvpn/endpoint:Endpoint", "custom": true,
      "inputs": {}, "outputs": {"id": "cvpn-endpoint-0abc"}},
    {"urn": "urn:pulumi:s::p::aws:ec2clientvpn/networkAssociation:NetworkAssociation::a", "type": "aws:ec2clientvpn/networkAssociation:NetworkAssociation", "custom": true,
      "inputs": {"clientVpnEndpointId": "cvpn-endpoint-0abc", "subnetId": "subnet-a"}},
    {"urn": "urn:pulumi:s::p::aws:ec2clientvpn/networkAssociation:NetworkAssociation::b", "type": "aws:ec2clientvpn/networkAssociation:NetworkAssociation", "custom": true,
      "inputs": {"clientVpnEndpointId": "cvpn-endpoint-0abc", "subnetId": "subnet-b"}}
  ]}
}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	ep := byName["cvpn"]
	if ep.Type != "ec2_client_vpn_endpoint" || ep.Count != 2 {
		t.Errorf("cvpn = %+v, want Type=ec2_client_vpn_endpoint Count=2", ep)
	}
}
