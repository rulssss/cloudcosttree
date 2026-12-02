package parser

import "testing"

// TestBuildTerraformInfrastructureReadsCloudWANAttachments covers round 16's
// AWS Cloud WAN gap: aws_networkmanager_vpc_attachment/
// aws_networkmanager_connect_attachment/
// aws_networkmanager_site_to_site_vpn_attachment/
// aws_networkmanager_transit_gateway_peering were previously completely
// unmapped (no case at all), falling through to the generic fallback.
func TestBuildTerraformInfrastructureReadsCloudWANAttachments(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_networkmanager_vpc_attachment.vpc",
						"type": "aws_networkmanager_vpc_attachment",
						"name": "vpc",
						"values": {}
					},
					{
						"address": "aws_networkmanager_connect_attachment.connect",
						"type": "aws_networkmanager_connect_attachment",
						"name": "connect",
						"values": {}
					},
					{
						"address": "aws_networkmanager_site_to_site_vpn_attachment.vpn",
						"type": "aws_networkmanager_site_to_site_vpn_attachment",
						"name": "vpn",
						"values": {}
					},
					{
						"address": "aws_networkmanager_transit_gateway_peering.peering",
						"type": "aws_networkmanager_transit_gateway_peering",
						"name": "peering",
						"values": {}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]string{}
	for _, r := range infra.Resources {
		byName[r.Name] = r.Type
	}
	want := map[string]string{
		"vpc":     "cloudwan_vpc_attachment",
		"connect": "cloudwan_connect_attachment",
		"vpn":     "cloudwan_s2s_vpn_attachment",
		"peering": "cloudwan_tgw_peering",
	}
	for name, wantType := range want {
		if got := byName[name]; got != wantType {
			t.Errorf("%s: Type = %q, want %q", name, got, wantType)
		}
	}
}

// TestLoadCloudFormationAndPulumiReadCloudWANAttachments covers round 16's
// AWS Cloud WAN gap for CloudFormation and Pulumi input.
func TestLoadCloudFormationAndPulumiReadCloudWANAttachments(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Vpc": {"Type": "AWS::NetworkManager::VpcAttachment", "Properties": {"CoreNetworkId": "core-1", "VpcArn": "arn:aws:ec2:us-east-1:1:vpc/vpc-1", "SubnetArns": ["arn:aws:ec2:us-east-1:1:subnet/subnet-1"]}},
    "Connect": {"Type": "AWS::NetworkManager::ConnectAttachment", "Properties": {"CoreNetworkId": "core-1", "EdgeLocation": "us-east-1", "TransportAttachmentId": "attachment-1", "Options": {"Protocol": "GRE"}}},
    "Vpn": {"Type": "AWS::NetworkManager::SiteToSiteVpnAttachment", "Properties": {"CoreNetworkId": "core-1", "VpnConnectionArn": "arn:aws:ec2:us-east-1:1:vpn-connection/vpn-1"}},
    "Peering": {"Type": "AWS::NetworkManager::TransitGatewayPeering", "Properties": {"CoreNetworkId": "core-1", "TransitGatewayArn": "arn:aws:ec2:us-east-1:1:transit-gateway/tgw-1"}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	cfnByName := map[string]string{}
	for _, r := range cfnInfra.Resources {
		cfnByName[r.Name] = r.Type
	}
	cfnWant := map[string]string{
		"Vpc":     "cloudwan_vpc_attachment",
		"Connect": "cloudwan_connect_attachment",
		"Vpn":     "cloudwan_s2s_vpn_attachment",
		"Peering": "cloudwan_tgw_peering",
	}
	for name, wantType := range cfnWant {
		if got := cfnByName[name]; got != wantType {
			t.Errorf("CFN %s: Type = %q, want %q", name, got, wantType)
		}
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:networkmanager/vpcAttachment:VpcAttachment::vpc", "type": "aws:networkmanager/vpcAttachment:VpcAttachment", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:networkmanager/connectAttachment:ConnectAttachment::connect", "type": "aws:networkmanager/connectAttachment:ConnectAttachment", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:networkmanager/siteToSiteVpnAttachment:SiteToSiteVpnAttachment::vpn", "type": "aws:networkmanager/siteToSiteVpnAttachment:SiteToSiteVpnAttachment", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:networkmanager/transitGatewayPeering:TransitGatewayPeering::peering", "type": "aws:networkmanager/transitGatewayPeering:TransitGatewayPeering", "custom": true, "inputs": {}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	pulumiByName := map[string]string{}
	for _, r := range pulumiInfra.Resources {
		pulumiByName[r.Name] = r.Type
	}
	pulumiWant := map[string]string{
		"vpc":     "cloudwan_vpc_attachment",
		"connect": "cloudwan_connect_attachment",
		"vpn":     "cloudwan_s2s_vpn_attachment",
		"peering": "cloudwan_tgw_peering",
	}
	for name, wantType := range pulumiWant {
		if got := pulumiByName[name]; got != wantType {
			t.Errorf("Pulumi %s: Type = %q, want %q", name, got, wantType)
		}
	}
}
