package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestBuildTerraformInfrastructureReadsQuickSightUserRole covers round 25's
// new resource type: aws_quicksight_user's required user_role determines
// its real, per-role monthly rate (see model.Resource.QuickSightUserRole's
// doc comment) — previously not dispatched at all.
func TestBuildTerraformInfrastructureReadsQuickSightUserRole(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_quicksight_user.reader",
						"type": "aws_quicksight_user",
						"name": "reader",
						"values": {"user_role": "READER", "email": "reader@example.com"}
					}
				]
			}
		}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	reader, ok := byName["reader"]
	if !ok {
		t.Fatalf("reader not found among mapped resources: %+v", infra.Resources)
	}
	if reader.Type != "quicksight_user" || reader.QuickSightUserRole != "READER" {
		t.Errorf("reader = %+v, want Type=quicksight_user QuickSightUserRole=READER", reader)
	}
}

// TestLoadPulumiReadsQuickSightUserRole covers the same round 25 gap for
// Pulumi (no CloudFormation resource type exists for QuickSight users at
// all — confirmed against the CloudFormation registry, see
// model.Resource.QuickSightUserRole's doc comment).
func TestLoadPulumiReadsQuickSightUserRole(t *testing.T) {
	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:quicksight/user:User::authorPro", "type": "aws:quicksight/user:User", "custom": true, "inputs": {"userRole": "AUTHOR_PRO", "email": "author@example.com"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	authorPro, ok := byName["authorPro"]
	if !ok {
		t.Fatalf("authorPro not found among mapped resources: %+v", infra.Resources)
	}
	if authorPro.Type != "quicksight_user" || authorPro.QuickSightUserRole != "AUTHOR_PRO" {
		t.Errorf("authorPro = %+v, want Type=quicksight_user QuickSightUserRole=AUTHOR_PRO", authorPro)
	}
}
