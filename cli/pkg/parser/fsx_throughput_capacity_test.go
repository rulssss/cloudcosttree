package parser

import "testing"

// TestFSxThroughputCapacityReadAcrossAllThreeFormats covers a real gap:
// throughput_capacity/ThroughputCapacity/throughputCapacity (a real,
// required-in-practice, genuinely separate billed dimension from storage --
// see model.Resource.FSxThroughputCapacity's doc comment) was never read at
// all in any of Terraform, CloudFormation, or Pulumi, so every real FSx
// Windows/OpenZFS/ONTAP deployment silently priced storage only, undercharging
// by the entire provisioned-throughput SKU (e.g. ~64% for a typical Windows
// Single-AZ deployment). FSx for Lustre has no such attribute read anywhere
// (it has no separate throughput SKU -- see the field's doc comment), so
// isn't covered here.
func TestFSxThroughputCapacityReadAcrossAllThreeFormats(t *testing.T) {
	t.Run("terraform", func(t *testing.T) {
		data := []byte(`{
			"planned_values": {
				"root_module": {
					"resources": [
						{
							"address": "aws_fsx_windows_file_system.fsx",
							"type": "aws_fsx_windows_file_system",
							"name": "fsx",
							"values": {"storage_capacity": 300, "throughput_capacity": 32}
						},
						{
							"address": "aws_fsx_openzfs_file_system.zfs",
							"type": "aws_fsx_openzfs_file_system",
							"name": "zfs",
							"values": {"storage_capacity": 200, "throughput_capacity": 64}
						},
						{
							"address": "aws_fsx_ontap_file_system.ontap",
							"type": "aws_fsx_ontap_file_system",
							"name": "ontap",
							"values": {"storage_capacity": 1024, "throughput_capacity": 128}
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
			byName[r.Name] = r.FSxThroughputCapacity
		}
		if byName["fsx"] != 32 {
			t.Errorf("fsx (Windows) FSxThroughputCapacity = %d, want 32", byName["fsx"])
		}
		if byName["zfs"] != 64 {
			t.Errorf("zfs (OpenZFS) FSxThroughputCapacity = %d, want 64", byName["zfs"])
		}
		if byName["ontap"] != 128 {
			t.Errorf("ontap (ONTAP) FSxThroughputCapacity = %d, want 128", byName["ontap"])
		}
	})

	t.Run("cloudformation", func(t *testing.T) {
		const cfnSample = `{
  "Resources": {
    "WinFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "WINDOWS", "StorageCapacity": 300, "WindowsConfiguration": {"ThroughputCapacity": 32}}},
    "ZfsFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "OPENZFS", "StorageCapacity": 200, "OpenZFSConfiguration": {"ThroughputCapacity": 64}}},
    "OntapFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "ONTAP", "StorageCapacity": 1024, "OntapConfiguration": {"ThroughputCapacity": 128}}}
  }
}`
		infra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
		if err != nil {
			t.Fatalf("loadCloudFormationBytes: %v", err)
		}
		byName := map[string]int{}
		for _, r := range infra.Resources {
			byName[r.Name] = r.FSxThroughputCapacity
		}
		if byName["WinFS"] != 32 {
			t.Errorf("WinFS FSxThroughputCapacity = %d, want 32", byName["WinFS"])
		}
		if byName["ZfsFS"] != 64 {
			t.Errorf("ZfsFS FSxThroughputCapacity = %d, want 64", byName["ZfsFS"])
		}
		if byName["OntapFS"] != 128 {
			t.Errorf("OntapFS FSxThroughputCapacity = %d, want 128", byName["OntapFS"])
		}
	})

	t.Run("pulumi", func(t *testing.T) {
		const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:fsx/windowsFileSystem:WindowsFileSystem::winfs", "type": "aws:fsx/windowsFileSystem:WindowsFileSystem", "custom": true, "inputs": {"storageCapacity": 300, "throughputCapacity": 32}},
      {"urn": "urn:pulumi:stack::proj::aws:fsx/openZfsFileSystem:OpenZfsFileSystem::zfs", "type": "aws:fsx/openZfsFileSystem:OpenZfsFileSystem", "custom": true, "inputs": {"storageCapacity": 200, "throughputCapacity": 64}},
      {"urn": "urn:pulumi:stack::proj::aws:fsx/ontapFileSystem:OntapFileSystem::ontapfs", "type": "aws:fsx/ontapFileSystem:OntapFileSystem", "custom": true, "inputs": {"storageCapacity": 1024, "throughputCapacity": 128}}
    ]
  }
}`
		infra, err := loadPulumiBytes([]byte(pulumiSample))
		if err != nil {
			t.Fatalf("loadPulumiBytes: %v", err)
		}
		byName := map[string]int{}
		for _, r := range infra.Resources {
			byName[r.Name] = r.FSxThroughputCapacity
		}
		if byName["winfs"] != 32 {
			t.Errorf("winfs FSxThroughputCapacity = %d, want 32", byName["winfs"])
		}
		if byName["zfs"] != 64 {
			t.Errorf("zfs FSxThroughputCapacity = %d, want 64", byName["zfs"])
		}
		if byName["ontapfs"] != 128 {
			t.Errorf("ontapfs FSxThroughputCapacity = %d, want 128", byName["ontapfs"])
		}
	})
}
