package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesDMSServerless covers
// aws_dms_replication_config (DMS's newer serverless replication mode) —
// previously had no case at all in any of the three input-format parsers,
// so a real declared resource resolved to "dms_replication_config" via the
// generic type normalizer but with MinCapacity/MultiAZ always left at their
// zero value, leaving it permanently unpriced regardless of what was
// really declared. compute_config.min_capacity_units/multi_az must resolve
// to MinCapacity/MultiAZ.
func TestBuildTerraformInfrastructureResolvesDMSServerless(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_dms_replication_config.explicit",
						"type": "aws_dms_replication_config",
						"name": "explicit",
						"values": {"compute_config": [{"min_capacity_units": 4, "max_capacity_units": 16, "multi_az": true}]}
					},
					{
						"address": "aws_dms_replication_config.default",
						"type": "aws_dms_replication_config",
						"name": "default",
						"values": {"compute_config": [{"max_capacity_units": 16}]}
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
		Type        string
		MinCapacity float64
		MultiAZ     bool
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type        string
			MinCapacity float64
			MultiAZ     bool
		}{r.Type, r.MinCapacity, r.MultiAZ}
	}
	if got := byName["explicit"]; got.Type != "dms_replication_config" || got.MinCapacity != 4 || !got.MultiAZ {
		t.Errorf("explicit = %+v, want Type=dms_replication_config MinCapacity=4 MultiAZ=true", got)
	}
	if got := byName["default"]; got.Type != "dms_replication_config" || got.MinCapacity != 0 || got.MultiAZ {
		t.Errorf("default = %+v, want Type=dms_replication_config MinCapacity=0 MultiAZ=false", got)
	}
}

const sampleCFNWithDMSReplicationConfig = `{
  "Resources": {
    "MyReplicationConfig": {
      "Type": "AWS::DMS::ReplicationConfig",
      "Properties": {
        "ComputeConfig": {"MinCapacityUnits": 4, "MaxCapacityUnits": 16, "MultiAZ": true}
      }
    }
  }
}`

func TestLoadCloudFormationMapsDMSReplicationConfig(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithDMSReplicationConfig), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "dms_replication_config" || r.MinCapacity != 4 || !r.MultiAZ {
		t.Errorf("MyReplicationConfig = %+v, want Type=dms_replication_config MinCapacity=4 MultiAZ=true", r)
	}
}

func TestLoadPulumiMapsDMSReplicationConfig(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:dms/replicationConfig:ReplicationConfig::cfg", "type": "aws:dms/replicationConfig:ReplicationConfig", "custom": true, "inputs": {"computeConfig": {"minCapacityUnits": 4, "maxCapacityUnits": 16, "multiAz": true}}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "dms_replication_config" || r.MinCapacity != 4 || !r.MultiAZ {
		t.Errorf("cfg = %+v, want Type=dms_replication_config MinCapacity=4 MultiAZ=true", r)
	}
}
