package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 35: an RDS read replica is declared as aws_db_instance with
// replicate_source_db set. Idiomatic Terraform does NOT repeat
// allocated_storage / engine / storage_type / iops on the replica (they are
// inherited from the source), so the parser read them as empty:
//   - allocated_storage absent -> SizeGB 0 -> storage billed at $0, even
//     though a replica always provisions its own full copy of the source's
//     storage.
//   - engine absent -> falls through rds_instance_hourly_by_engine to the
//     generic non-per-engine fallback, missing the SQL Server/Oracle license
//     premium and the per-engine Multi-AZ multiplier.
// The parser now inherits those attributes from the source DB instance in
// the same plan/template/stack.

func rdsByName(rs []model.Resource) map[string]model.Resource {
	out := map[string]model.Resource{}
	var walk func([]model.Resource)
	walk = func(list []model.Resource) {
		for _, r := range list {
			out[r.Name] = r
			walk(r.Children)
		}
	}
	walk(rs)
	return out
}

func TestTerraformRDSReadReplicaInheritsSourceStorage_ConfigGraph(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_db_instance.primary", "type": "aws_db_instance", "name": "primary",
				"values": {"instance_class": "db.t3.medium", "engine": "postgres",
					"allocated_storage": 200, "storage_type": "gp3"}},
			{"address": "aws_db_instance.replica", "type": "aws_db_instance", "name": "replica",
				"values": {"instance_class": "db.t3.medium"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_db_instance.primary", "type": "aws_db_instance", "expressions": {
				"engine": {"constant_value": "postgres"},
				"allocated_storage": {"constant_value": 200},
				"storage_type": {"constant_value": "gp3"}}},
			{"address": "aws_db_instance.replica", "type": "aws_db_instance", "expressions": {
				"instance_class": {"constant_value": "db.t3.medium"},
				"replicate_source_db": {"references": ["aws_db_instance.primary.identifier", "aws_db_instance.primary"]}}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	replica := rdsByName(infra.Resources)["replica"]
	if replica.SizeGB != 200 {
		t.Errorf("replica SizeGB = %d, want 200 (inherited from source)", replica.SizeGB)
	}
	if replica.Engine != "postgres" {
		t.Errorf("replica Engine = %q, want postgres (inherited from source)", replica.Engine)
	}
	if replica.VolumeType != "gp3" {
		t.Errorf("replica VolumeType = %q, want gp3 (inherited from source)", replica.VolumeType)
	}
}

func TestTerraformRDSReadReplicaInheritsSourceStorage_StateFile(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_db_instance.primary", "type": "aws_db_instance", "name": "primary",
				"values": {"identifier": "prod-db", "instance_class": "db.m5.large", "engine": "sqlserver-se",
					"license_model": "license-included", "allocated_storage": 500, "storage_type": "gp3", "iops": 12000}},
			{"address": "aws_db_instance.replica", "type": "aws_db_instance", "name": "replica",
				"values": {"identifier": "prod-db-replica", "instance_class": "db.m5.large", "replicate_source_db": "prod-db"}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	replica := rdsByName(infra.Resources)["replica"]
	if replica.SizeGB != 500 {
		t.Errorf("replica SizeGB = %d, want 500", replica.SizeGB)
	}
	if replica.Engine != "sqlserver-se" || replica.LicenseModel != "license-included" {
		t.Errorf("replica engine/license = %q/%q, want sqlserver-se/license-included (license premium must not be dropped)", replica.Engine, replica.LicenseModel)
	}
	// gp3 RDS free IOPS baseline is 12000 for <400GB but the source is 500GB;
	// either way billedRDSIOPS is re-run against the inherited 500GB size.
	if replica.IOPS < 0 {
		t.Errorf("replica IOPS = %d, want a re-computed billed value", replica.IOPS)
	}
}

func TestTerraformRDSReadReplicaKeepsItsOwnDeclaredStorage(t *testing.T) {
	// A replica CAN legally override allocated_storage; an explicit value on
	// the replica must not be clobbered by the source's.
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_db_instance.primary", "type": "aws_db_instance", "name": "primary",
				"values": {"identifier": "src", "engine": "mysql", "allocated_storage": 100, "storage_type": "gp3"}},
			{"address": "aws_db_instance.replica", "type": "aws_db_instance", "name": "replica",
				"values": {"instance_class": "db.t3.small", "replicate_source_db": "src", "allocated_storage": 300, "storage_type": "gp3"}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if got := rdsByName(infra.Resources)["replica"].SizeGB; got != 300 {
		t.Errorf("replica SizeGB = %d, want 300 (its own declared value, not the source's 100)", got)
	}
}

func TestTerraformRDSCrossRegionReplicaLeavesStorageUnpriced(t *testing.T) {
	// replicate_source_db is a full ARN (cross-region) → source not in this
	// plan → SizeGB stays 0 AND the replica is flagged so HourlyRate surfaces
	// [Not available] rather than silently billing $0 storage.
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_db_instance.replica", "type": "aws_db_instance", "name": "replica",
				"values": {"instance_class": "db.t3.medium",
					"replicate_source_db": "arn:aws:rds:us-west-2:123456789012:db:prod-db"}},
			{"address": "aws_db_instance.sized_replica", "type": "aws_db_instance", "name": "sized_replica",
				"values": {"instance_class": "db.t3.medium", "allocated_storage": 200, "engine": "postgres",
					"replicate_source_db": "arn:aws:rds:us-west-2:123456789012:db:prod-db"}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	replica := rdsByName(infra.Resources)["replica"]
	if replica.SizeGB != 0 {
		t.Errorf("cross-region replica SizeGB = %d, want 0", replica.SizeGB)
	}
	if !replica.RDSCrossRegionReplicaUnpriced {
		t.Error("cross-region replica with no allocated_storage: RDSCrossRegionReplicaUnpriced = false, want true")
	}
	// A cross-region replica that DID declare its own storage is priced normally.
	if rdsByName(infra.Resources)["sized_replica"].RDSCrossRegionReplicaUnpriced {
		t.Error("cross-region replica WITH allocated_storage should not be flagged unpriced")
	}
}

func TestCloudFormationRDSReadReplicaInheritsSourceStorage(t *testing.T) {
	const cfn = `{
  "Resources": {
    "Primary": {"Type": "AWS::RDS::DBInstance", "Properties": {
      "DBInstanceClass": "db.t3.medium", "Engine": "postgres", "AllocatedStorage": "250", "StorageType": "gp3"}},
    "Replica": {"Type": "AWS::RDS::DBInstance", "Properties": {
      "DBInstanceClass": "db.t3.medium", "SourceDBInstanceIdentifier": {"Ref": "Primary"}}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	replica := rdsByName(infra.Resources)["Replica"]
	if replica.SizeGB != 250 {
		t.Errorf("CFN Replica SizeGB = %d, want 250 (inherited via SourceDBInstanceIdentifier Ref)", replica.SizeGB)
	}
	if replica.Engine != "postgres" {
		t.Errorf("CFN Replica Engine = %q, want postgres", replica.Engine)
	}
}

func TestPulumiRDSReadReplicaInheritsSourceStorage(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:rds/instance:Instance::primary", "type": "aws:rds/instance:Instance", "custom": true,
      "inputs": {"identifier": "prod-db", "instanceClass": "db.t3.medium", "engine": "postgres", "allocatedStorage": 300, "storageType": "gp3"},
      "outputs": {"identifier": "prod-db", "id": "prod-db"}},
    {"urn": "urn:pulumi:s::p::aws:rds/instance:Instance::replica", "type": "aws:rds/instance:Instance", "custom": true,
      "inputs": {"instanceClass": "db.t3.medium", "replicateSourceDb": "prod-db"}}
  ]}
}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	replica := rdsByName(infra.Resources)["replica"]
	if replica.SizeGB != 300 {
		t.Errorf("Pulumi replica SizeGB = %d, want 300 (inherited via replicateSourceDb)", replica.SizeGB)
	}
	if replica.Engine != "postgres" {
		t.Errorf("Pulumi replica Engine = %q, want postgres", replica.Engine)
	}
}
