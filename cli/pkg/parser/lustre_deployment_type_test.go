package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// FSx for Lustre's deployment type reaches pkg/cost (FSxDeploymentType),
// where Scratch bills its own storage rate. Unset stays empty: pkg/cost
// applies AWS's SCRATCH_1 default (see cost.lustreIsScratch).

func TestTerraformFSxLustreReadsDeploymentType(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_fsx_lustre_file_system", "name": "s2", "instances": [{"attributes": {
      "storage_capacity": 1200, "deployment_type": "scratch_2"
    }}]},
    {"mode": "managed", "type": "aws_fsx_lustre_file_system", "name": "p2", "instances": [{"attributes": {
      "storage_capacity": 1200, "deployment_type": "PERSISTENT_2", "per_unit_storage_throughput": 125
    }}]},
    {"mode": "managed", "type": "aws_fsx_lustre_file_system", "name": "unset", "instances": [{"attributes": {
      "storage_capacity": 1200
    }}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	got := map[string]string{}
	for _, r := range flattenResources(infra.Resources) {
		got[r.Name] = r.FSxDeploymentType
	}
	want := map[string]string{"s2": "SCRATCH_2", "p2": "PERSISTENT_2", "unset": ""}
	for name, dt := range want {
		if got[name] != dt {
			t.Errorf("%s FSxDeploymentType = %q, want %q", name, got[name], dt)
		}
	}
}

func TestCloudFormationFSxLustreReadsDeploymentType(t *testing.T) {
	const cfn = `{
  "Resources": {
    "S2": {"Type": "AWS::FSx::FileSystem", "Properties": {
      "FileSystemType": "LUSTRE", "StorageCapacity": 1200,
      "LustreConfiguration": {"DeploymentType": "SCRATCH_2"}
    }},
    "Unset": {"Type": "AWS::FSx::FileSystem", "Properties": {
      "FileSystemType": "LUSTRE", "StorageCapacity": 1200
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
	if dt := byName["S2"].FSxDeploymentType; dt != "SCRATCH_2" {
		t.Errorf("S2 FSxDeploymentType = %q, want SCRATCH_2", dt)
	}
	if dt := byName["Unset"].FSxDeploymentType; dt != "" {
		t.Errorf("Unset FSxDeploymentType = %q, want empty", dt)
	}
}

func TestPulumiFSxLustreReadsDeploymentType(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:fsx/lustreFileSystem:LustreFileSystem::s1", "type": "aws:fsx/lustreFileSystem:LustreFileSystem", "custom": true,
      "inputs": {"storageCapacity": 1200, "deploymentType": "SCRATCH_1"}}
  ]}
}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 || infra.Resources[0].FSxDeploymentType != "SCRATCH_1" {
		t.Fatalf("resources = %+v, want one with FSxDeploymentType SCRATCH_1", infra.Resources)
	}
}
