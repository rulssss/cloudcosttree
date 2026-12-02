package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesEC2Tenancy covers aws_instance's
// real tenancy attribute, previously never read even though Dedicated
// Instance tenancy is a real, separate SKU (confirmed against the real
// AmazonEC2 bulk offer file: usagetype "DedicatedUsage:<type>", a genuine
// premium over Shared's "BoxUsage"-equivalent rate).
func TestBuildTerraformInfrastructureResolvesEC2Tenancy(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_instance.dedicated",
						"type": "aws_instance",
						"name": "dedicated",
						"values": {"instance_type": "m5.large", "tenancy": "dedicated"}
					},
					{
						"address": "aws_instance.plain",
						"type": "aws_instance",
						"name": "plain",
						"values": {"instance_type": "m5.large"}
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
		byName[r.Name] = r.Tenancy
	}
	if byName["dedicated"] != "dedicated" {
		t.Errorf("dedicated Tenancy = %q, want %q", byName["dedicated"], "dedicated")
	}
	if byName["plain"] != "" {
		t.Errorf("plain Tenancy = %q, want empty (not declared)", byName["plain"])
	}
}
