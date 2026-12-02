package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 46: FSx for Lustre's storage_type/per_unit_storage_throughput
// (drive_cache_type for HDD) are now read into VolumeType/
// FSxThroughputCapacity so pkg/cost can look up the real per-GB storage
// tier rate instead of always assuming the cheapest (50 MB/s/TiB SSD, no
// read cache) tier. storage_type defaults to "ssd" when unset, matching
// Terraform's/CloudFormation's/Pulumi's own real default.

func TestTerraformFSxLustreReadsStorageTierFields(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_fsx_lustre_file_system", "name": "p2", "instances": [{"attributes": {
      "storage_capacity": 2400, "deployment_type": "PERSISTENT_2", "per_unit_storage_throughput": 500
    }}]},
    {"mode": "managed", "type": "aws_fsx_lustre_file_system", "name": "hdd_rc", "instances": [{"attributes": {
      "storage_capacity": 6000, "deployment_type": "PERSISTENT_1", "storage_type": "HDD",
      "per_unit_storage_throughput": 12, "drive_cache_type": "READ"
    }}]},
    {"mode": "managed", "type": "aws_fsx_lustre_file_system", "name": "scratch", "instances": [{"attributes": {
      "storage_capacity": 1200
    }}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range flattenResources(infra.Resources) {
		byName[r.Name] = r
	}

	p2 := byName["p2"]
	if p2.VolumeType != "ssd" || p2.FSxThroughputCapacity != 500 {
		t.Errorf("p2 = %+v, want VolumeType=ssd FSxThroughputCapacity=500", p2)
	}

	hddRC := byName["hdd_rc"]
	if hddRC.VolumeType != "hdd_read" || hddRC.FSxThroughputCapacity != 12 {
		t.Errorf("hdd_rc = %+v, want VolumeType=hdd_read FSxThroughputCapacity=12", hddRC)
	}

	// storage_type unset -> defaults to "ssd" (Terraform's own real
	// default); per_unit_storage_throughput unset (Scratch has none) -> 0.
	scratch := byName["scratch"]
	if scratch.VolumeType != "ssd" || scratch.FSxThroughputCapacity != 0 {
		t.Errorf("scratch = %+v, want VolumeType=ssd FSxThroughputCapacity=0", scratch)
	}
}

func TestCloudFormationFSxLustreReadsStorageTierFields(t *testing.T) {
	const cfn = `{
  "Resources": {
    "P2": {"Type": "AWS::FSx::FileSystem", "Properties": {
      "FileSystemType": "LUSTRE", "StorageCapacity": 2400,
      "LustreConfiguration": {"DeploymentType": "PERSISTENT_2", "PerUnitStorageThroughput": 500}
    }},
    "HddRC": {"Type": "AWS::FSx::FileSystem", "Properties": {
      "FileSystemType": "LUSTRE", "StorageCapacity": 6000, "StorageType": "HDD",
      "LustreConfiguration": {"DeploymentType": "PERSISTENT_1", "PerUnitStorageThroughput": 12, "DriveCacheType": "READ"}
    }}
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

	p2 := byName["P2"]
	if p2.VolumeType != "ssd" || p2.FSxThroughputCapacity != 500 {
		t.Errorf("P2 = %+v, want VolumeType=ssd FSxThroughputCapacity=500", p2)
	}
	hddRC := byName["HddRC"]
	if hddRC.VolumeType != "hdd_read" || hddRC.FSxThroughputCapacity != 12 {
		t.Errorf("HddRC = %+v, want VolumeType=hdd_read FSxThroughputCapacity=12", hddRC)
	}
}

func TestPulumiFSxLustreReadsStorageTierFields(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:fsx/lustreFileSystem:LustreFileSystem::p2", "type": "aws:fsx/lustreFileSystem:LustreFileSystem", "custom": true,
      "inputs": {"storageCapacity": 2400, "deploymentType": "PERSISTENT_2", "perUnitStorageThroughput": 500}},
    {"urn": "urn:pulumi:s::p::aws:fsx/lustreFileSystem:LustreFileSystem::hddrc", "type": "aws:fsx/lustreFileSystem:LustreFileSystem", "custom": true,
      "inputs": {"storageCapacity": 6000, "deploymentType": "PERSISTENT_1", "storageType": "HDD", "perUnitStorageThroughput": 12, "driveCacheType": "READ"}}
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

	p2 := byName["p2"]
	if p2.VolumeType != "ssd" || p2.FSxThroughputCapacity != 500 {
		t.Errorf("p2 = %+v, want VolumeType=ssd FSxThroughputCapacity=500", p2)
	}
	hddRC := byName["hddrc"]
	if hddRC.VolumeType != "hdd_read" || hddRC.FSxThroughputCapacity != 12 {
		t.Errorf("hddrc = %+v, want VolumeType=hdd_read FSxThroughputCapacity=12", hddRC)
	}
}
