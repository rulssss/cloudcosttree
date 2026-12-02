package parser

import "testing"

// TestBuildTerraformInfrastructureReadsCloudWANCoreNetworkEdges covers round
// 24's Cloud WAN Core Network Edge gap: aws_networkmanager_core_network was
// previously completely undispatched (silent $0 regardless of real edge
// count). Real edge count is resolved from whichever of the "edges"
// computed attribute (post-apply, authoritative) or "base_policy_regions"
// (pre-apply) is actually present; neither present leaves
// CloudWANCoreNetworkEdges at its zero value (pkg/cost.HourlyRate treats
// that as AWS's own single-region default of 1 edge).
func TestBuildTerraformInfrastructureReadsCloudWANCoreNetworkEdges(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_networkmanager_core_network.applied",
						"type": "aws_networkmanager_core_network",
						"name": "applied",
						"values": {
							"edges": [
								{"edge_location": "us-east-1"},
								{"edge_location": "eu-west-1"}
							],
							"base_policy_regions": ["us-east-1"]
						}
					},
					{
						"address": "aws_networkmanager_core_network.bootstrapping",
						"type": "aws_networkmanager_core_network",
						"name": "bootstrapping",
						"values": {
							"base_policy_regions": ["us-east-1", "eu-west-1", "ap-southeast-1"]
						}
					},
					{
						"address": "aws_networkmanager_core_network.custom_policy",
						"type": "aws_networkmanager_core_network",
						"name": "custom_policy",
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
	types := map[string]string{}
	for _, r := range infra.Resources {
		byName[r.Name] = r.CloudWANCoreNetworkEdges
		types[r.Name] = r.Type
	}
	if types["applied"] != "cloudwan_core_network" {
		t.Errorf("applied: Type = %q, want cloudwan_core_network", types["applied"])
	}
	// The real, resolved "edges" attribute (2 entries) must win over the
	// pre-apply "base_policy_regions" (1 entry) when both are present.
	if got := byName["applied"]; got != 2 {
		t.Errorf("applied: CloudWANCoreNetworkEdges = %d, want 2 (from resolved edges, not base_policy_regions)", got)
	}
	if got := byName["bootstrapping"]; got != 3 {
		t.Errorf("bootstrapping: CloudWANCoreNetworkEdges = %d, want 3 (from base_policy_regions, no edges resolved yet)", got)
	}
	if got := byName["custom_policy"]; got != 0 {
		t.Errorf("custom_policy: CloudWANCoreNetworkEdges = %d, want 0 (unresolvable, no edges or base_policy_regions)", got)
	}
}

// TestLoadCloudFormationReadsCloudWANCoreNetworkEdges covers the same round
// 24 gap for CloudFormation, whose real PolicyDocument schema type is a
// native JSON object (not an opaque string like Terraform's
// policy_document), so "core-network-configuration"/"edge-locations" is
// walkable directly.
func TestLoadCloudFormationReadsCloudWANCoreNetworkEdges(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "FromPolicyDocument": {
      "Type": "AWS::NetworkManager::CoreNetwork",
      "Properties": {
        "GlobalNetworkId": "global-1",
        "PolicyDocument": {
          "version": "2021.12",
          "core-network-configuration": {
            "asn-ranges": ["64512-64555"],
            "edge-locations": [
              {"location": "us-east-1", "asn": 64512},
              {"location": "eu-central-1", "asn": 64513}
            ]
          }
        }
      }
    },
    "Unresolvable": {
      "Type": "AWS::NetworkManager::CoreNetwork",
      "Properties": {"GlobalNetworkId": "global-1"}
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]int{}
	types := map[string]string{}
	for _, r := range infra.Resources {
		byName[r.Name] = r.CloudWANCoreNetworkEdges
		types[r.Name] = r.Type
	}
	if types["FromPolicyDocument"] != "cloudwan_core_network" {
		t.Errorf("FromPolicyDocument: Type = %q, want cloudwan_core_network", types["FromPolicyDocument"])
	}
	if got := byName["FromPolicyDocument"]; got != 2 {
		t.Errorf("FromPolicyDocument: CloudWANCoreNetworkEdges = %d, want 2 (from native PolicyDocument object)", got)
	}
	if got := byName["Unresolvable"]; got != 0 {
		t.Errorf("Unresolvable: CloudWANCoreNetworkEdges = %d, want 0 (no PolicyDocument declared)", got)
	}
}

// TestLoadPulumiReadsCloudWANCoreNetworkEdges covers the same round 24 gap
// for Pulumi, whose CoreNetwork resource exports a real "edges" output
// (post-apply, mirrors Terraform's) and accepts a real "basePolicyRegions"
// input list (pre-apply) — both confirmed against the @pulumi/aws SDK
// source, not guessed from the bridged Terraform provider.
func TestLoadPulumiReadsCloudWANCoreNetworkEdges(t *testing.T) {
	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:networkmanager/coreNetwork:CoreNetwork::applied", "type": "aws:networkmanager/coreNetwork:CoreNetwork", "custom": true, "inputs": {"basePolicyRegions": ["us-east-1"]}, "outputs": {"edges": [{"edgeLocation": "us-east-1"}, {"edgeLocation": "eu-west-1"}]}},
      {"urn": "urn:pulumi:stack::proj::aws:networkmanager/coreNetwork:CoreNetwork::bootstrapping", "type": "aws:networkmanager/coreNetwork:CoreNetwork", "custom": true, "inputs": {"basePolicyRegions": ["us-east-1", "eu-west-1", "ap-southeast-1"]}},
      {"urn": "urn:pulumi:stack::proj::aws:networkmanager/coreNetwork:CoreNetwork::custom_policy", "type": "aws:networkmanager/coreNetwork:CoreNetwork", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]int{}
	types := map[string]string{}
	for _, r := range infra.Resources {
		byName[r.Name] = r.CloudWANCoreNetworkEdges
		types[r.Name] = r.Type
	}
	if types["applied"] != "cloudwan_core_network" {
		t.Errorf("applied: Type = %q, want cloudwan_core_network", types["applied"])
	}
	if got := byName["applied"]; got != 2 {
		t.Errorf("applied: CloudWANCoreNetworkEdges = %d, want 2 (from resolved edges output, not basePolicyRegions input)", got)
	}
	if got := byName["bootstrapping"]; got != 3 {
		t.Errorf("bootstrapping: CloudWANCoreNetworkEdges = %d, want 3 (from basePolicyRegions, no edges output yet)", got)
	}
	if got := byName["custom_policy"]; got != 0 {
		t.Errorf("custom_policy: CloudWANCoreNetworkEdges = %d, want 0 (unresolvable)", got)
	}
}
