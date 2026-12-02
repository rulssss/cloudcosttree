package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesDMSMultiAZ covers
// aws_dms_replication_instance's real multi_az attribute, previously never
// read by any parser even though DMS has its own real, separate Multi-AZ
// SKU (confirmed against the real bulk offer file: exactly 2x the
// Single-AZ rate) that pkg/cost.HourlyRate's "dms_replication_instance"
// case now consults.
func TestBuildTerraformInfrastructureResolvesDMSMultiAZ(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_dms_replication_instance.multi",
						"type": "aws_dms_replication_instance",
						"name": "multi",
						"values": {"replication_instance_class": "dms.t3.medium", "multi_az": true}
					},
					{
						"address": "aws_dms_replication_instance.single",
						"type": "aws_dms_replication_instance",
						"name": "single",
						"values": {"replication_instance_class": "dms.t3.medium"}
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
		byName[r.Name] = r.MultiAZ
	}
	if !byName["multi"] {
		t.Error("multi's MultiAZ = false, want true")
	}
	if byName["single"] {
		t.Error("single's MultiAZ = true, want false")
	}
}
