package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 50: AWS::ManagedBlockchain::Node is the only IaC-creatable form of
// an Amazon Managed Blockchain node (the Terraform provider has no
// managedblockchain resources and pulumi-aws has no managedblockchain
// module), and its NodeConfiguration.InstanceType is a real billed
// "Blockchain Instance" — but the CloudFormation parser explicitly skipped
// it, so every CFN-declared node rendered $0. Also: the pre-rename Pulumi
// token for an OpenSearch Serverless collection is now recognized.

func TestCloudFormationManagedBlockchainNode(t *testing.T) {
	const cfn = `{
  "Resources": {
    "Node": {"Type": "AWS::ManagedBlockchain::Node", "Properties": {
      "NetworkId": "n-ABC", "MemberId": "m-ABC",
      "NodeConfiguration": {"InstanceType": "bc.m5.xlarge", "AvailabilityZone": "us-east-1a"}
    }}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	r := infra.Resources[0]
	if r.Type != "managedblockchain_node" || r.InstanceType != "bc.m5.xlarge" {
		t.Errorf("r = %+v, want managedblockchain_node bc.m5.xlarge", r)
	}
}

func TestPulumiOpenSearchServerlessCollectionPreRenameToken(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:opensearchserverless/collection:Collection::c", "type": "aws:opensearchserverless/collection:Collection", "custom": true, "inputs": {}}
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
	if r := byName["c"]; r.Type != "opensearchserverless_collection" {
		t.Errorf("c = %+v, want opensearchserverless_collection", r)
	}
}
