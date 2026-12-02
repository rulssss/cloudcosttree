package parser

import "testing"

// TestBuildTerraformInfrastructureReadsAuroraStorageTypeAndEngine covers
// round 14's Aurora storage gap: aws_rds_cluster's real "storage_type" and
// "engine" attributes previously weren't read at all, so
// cost.PriceCatalog.HourlyRate's real per-GB Aurora storage rate (see
// AuroraStorageGB's doc comment) could never be applied or correctly gated
// to standard vs I/O-Optimized.
func TestBuildTerraformInfrastructureReadsAuroraStorageTypeAndEngine(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_rds_cluster.iopt",
						"type": "aws_rds_cluster",
						"name": "iopt",
						"values": {"engine": "aurora-postgresql", "storage_type": "aurora-iopt1"}
					},
					{
						"address": "aws_rds_cluster.standard",
						"type": "aws_rds_cluster",
						"name": "standard",
						"values": {"engine": "aurora-mysql"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]struct {
		Engine     string
		VolumeType string
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Engine     string
			VolumeType string
		}{r.Engine, r.VolumeType}
	}
	if got := byName["iopt"]; got.Engine != "aurora-postgresql" || got.VolumeType != "aurora-iopt1" {
		t.Errorf("iopt = %+v, want Engine=aurora-postgresql VolumeType=aurora-iopt1", got)
	}
	if got := byName["standard"]; got.Engine != "aurora-mysql" || got.VolumeType != "" {
		t.Errorf("standard = %+v, want Engine=aurora-mysql VolumeType=empty", got)
	}
}

// TestBuildTerraformInfrastructureReadsEC2PublicIPv4 covers round 14's EC2
// public-IPv4 gap: aws_instance's real "associate_public_ip_address"
// attribute previously wasn't read at all, so AWS's real $0.005/hr charge
// for any public IPv4 (in effect since Feb 2024) was silently missing for
// every instance with an auto-assigned public IP.
func TestBuildTerraformInfrastructureReadsEC2PublicIPv4(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_instance.public",
						"type": "aws_instance",
						"name": "public",
						"values": {"instance_type": "t3.micro", "associate_public_ip_address": true}
					},
					{
						"address": "aws_instance.private",
						"type": "aws_instance",
						"name": "private",
						"values": {"instance_type": "t3.micro"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]bool{}
	for _, r := range infra.Resources {
		byName[r.Name] = r.PublicIPv4
	}
	if !byName["public"] {
		t.Errorf("public instance PublicIPv4 = false, want true")
	}
	if byName["private"] {
		t.Errorf("private instance PublicIPv4 = true, want false")
	}
}

// TestBuildTerraformInfrastructureCountsWAFRules covers round 14's WAF
// per-rule fee gap: aws_wafv2_web_acl's real repeated "rule" block
// previously wasn't counted at all, so AWS's real $1/mo-per-rule surcharge
// was always missing on top of the flat per-Web-ACL fee.
func TestBuildTerraformInfrastructureCountsWAFRules(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_wafv2_web_acl.main",
						"type": "aws_wafv2_web_acl",
						"name": "main",
						"values": {
							"rule": [
								{"name": "rate-limit"},
								{"name": "geo-block"},
								{"name": "managed-common"}
							]
						}
					},
					{
						"address": "aws_wafv2_web_acl.norules",
						"type": "aws_wafv2_web_acl",
						"name": "norules",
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
	byName := map[string]int{}
	for _, r := range infra.Resources {
		byName[r.Name] = r.WAFRuleCount
	}
	if byName["main"] != 3 {
		t.Errorf("main WAFRuleCount = %d, want 3", byName["main"])
	}
	if byName["norules"] != 0 {
		t.Errorf("norules WAFRuleCount = %d, want 0", byName["norules"])
	}
}

// TestBuildTerraformInfrastructureMapsTransitGatewayConnectAndPeering
// covers round 14's gap: aws_ec2_transit_gateway_connect and
// aws_ec2_transit_gateway_peering_attachment were previously completely
// unmapped (no case at all), so both fell through to the generic fallback
// and priced at $0 rather than their real, separate $0.05/hr SKUs.
func TestBuildTerraformInfrastructureMapsTransitGatewayConnectAndPeering(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_ec2_transit_gateway_connect.main",
						"type": "aws_ec2_transit_gateway_connect",
						"name": "main",
						"values": {}
					},
					{
						"address": "aws_ec2_transit_gateway_peering_attachment.main",
						"type": "aws_ec2_transit_gateway_peering_attachment",
						"name": "main",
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
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}
	types := map[string]bool{}
	for _, r := range infra.Resources {
		types[r.Type] = true
	}
	if !types["transit_gateway_connect"] {
		t.Errorf("missing transit_gateway_connect resource, got types %v", types)
	}
	if !types["transit_gateway_peering"] {
		t.Errorf("missing transit_gateway_peering resource, got types %v", types)
	}
}

// TestLoadCloudFormationCountsWAFRules covers round 14's WAF per-rule gap
// for CloudFormation input: AWS::WAFv2::WebACL's real "Rules" property was
// previously never counted.
func TestLoadCloudFormationCountsWAFRules(t *testing.T) {
	const sample = `{
  "Resources": {
    "MyWebACL": {
      "Type": "AWS::WAFv2::WebACL",
      "Properties": {
        "Rules": [
          {"Name": "rate-limit"},
          {"Name": "geo-block"}
        ]
      }
    },
    "MyEmptyWebACL": {"Type": "AWS::WAFv2::WebACL", "Properties": {}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]int{}
	for _, r := range infra.Resources {
		byName[r.Name] = r.WAFRuleCount
	}
	if byName["MyWebACL"] != 2 {
		t.Errorf("MyWebACL WAFRuleCount = %d, want 2", byName["MyWebACL"])
	}
	if byName["MyEmptyWebACL"] != 0 {
		t.Errorf("MyEmptyWebACL WAFRuleCount = %d, want 0", byName["MyEmptyWebACL"])
	}
}

// TestLoadPulumiReadsEC2PublicIPv4AndWAFRules covers round 14's EC2
// public-IPv4 and WAF per-rule gaps for Pulumi input: aws:ec2/instance:Instance's
// real "associatePublicIpAddress" input, and aws:wafv2/webAcl:WebAcl's real
// (plural, unlike Terraform's singular "rule" block) "rules" input, were
// previously never read.
func TestLoadPulumiReadsEC2PublicIPv4AndWAFRules(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/instance:Instance::web", "type": "aws:ec2/instance:Instance", "custom": true, "inputs": {"instanceType": "t3.micro", "associatePublicIpAddress": true}},
      {"urn": "urn:pulumi:stack::proj::aws:ec2/instance:Instance::internal", "type": "aws:ec2/instance:Instance", "custom": true, "inputs": {"instanceType": "t3.micro"}},
      {"urn": "urn:pulumi:stack::proj::aws:wafv2/webAcl:WebAcl::acl", "type": "aws:wafv2/webAcl:WebAcl", "custom": true, "inputs": {"rules": [{"name": "rate-limit"}, {"name": "geo-block"}, {"name": "managed"}]}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]struct {
		PublicIPv4   bool
		WAFRuleCount int
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			PublicIPv4   bool
			WAFRuleCount int
		}{r.PublicIPv4, r.WAFRuleCount}
	}
	if !byName["web"].PublicIPv4 {
		t.Errorf("web PublicIPv4 = false, want true")
	}
	if byName["internal"].PublicIPv4 {
		t.Errorf("internal PublicIPv4 = true, want false")
	}
	if byName["acl"].WAFRuleCount != 3 {
		t.Errorf("acl WAFRuleCount = %d, want 3", byName["acl"].WAFRuleCount)
	}
}
