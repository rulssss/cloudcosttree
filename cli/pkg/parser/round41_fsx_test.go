package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 41: FSx parsers now read deployment_type (into FSxDeploymentType,
// for the generation/HA-aware throughput + IOPS rates), the ONTAP
// throughput_capacity_per_ha_pair x ha_pairs form (previously unread → the
// whole throughput SKU silently $0 on scale-out / Gen-2 file systems), and
// disk_iops_configuration { mode = "USER_PROVISIONED", iops }.
func TestRound41FSxDeploymentTypeHAPairsAndProvisionedIOPS(t *testing.T) {
	want := func(t *testing.T, r fsxTriple, dt string, tp, iops int) {
		t.Helper()
		if r.dt != dt || r.tp != tp || r.iops != iops {
			t.Errorf("got %+v, want deploymentType=%q throughput=%d iops=%d", r, dt, tp, iops)
		}
	}

	t.Run("terraform", func(t *testing.T) {
		data := []byte(`{"planned_values": {"root_module": {"resources": [
			{"address": "aws_fsx_ontap_file_system.ha", "type": "aws_fsx_ontap_file_system", "name": "ha",
				"values": {"storage_capacity": 4096, "deployment_type": "SINGLE_AZ_2",
					"throughput_capacity_per_ha_pair": 1536, "ha_pairs": 2,
					"disk_iops_configuration": [{"mode": "USER_PROVISIONED", "iops": 40000}]}},
			{"address": "aws_fsx_ontap_file_system.gen1", "type": "aws_fsx_ontap_file_system", "name": "gen1",
				"values": {"storage_capacity": 1024, "deployment_type": "MULTI_AZ_1", "throughput_capacity": 512}},
			{"address": "aws_fsx_openzfs_file_system.zfs", "type": "aws_fsx_openzfs_file_system", "name": "zfs",
				"values": {"storage_capacity": 200, "deployment_type": "SINGLE_AZ_HA_2", "throughput_capacity": 640,
					"disk_iops_configuration": [{"mode": "AUTOMATIC"}]}}
		]}}}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatalf("buildTerraformInfrastructure: %v", err)
		}
		by := fsxByName(infra)
		want(t, by["ha"], "SINGLE_AZ_2", 3072, 40000) // 1536 * 2 ha_pairs
		want(t, by["gen1"], "MULTI_AZ_1", 512, 0)
		want(t, by["zfs"], "SINGLE_AZ_HA_2", 640, 0) // AUTOMATIC mode → no user-provisioned IOPS
	})

	t.Run("cloudformation", func(t *testing.T) {
		const cfn = `{"Resources": {
			"HA": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "ONTAP", "StorageCapacity": 4096,
				"OntapConfiguration": {"DeploymentType": "SINGLE_AZ_2", "ThroughputCapacityPerHAPair": 1536, "HAPairs": 2,
					"DiskIopsConfiguration": {"Mode": "USER_PROVISIONED", "Iops": 40000}}}}
		}}`
		infra, err := loadCloudFormationBytes([]byte(cfn), nil)
		if err != nil {
			t.Fatalf("loadCloudFormationBytes: %v", err)
		}
		want(t, fsxByName(infra)["HA"], "SINGLE_AZ_2", 3072, 40000)
	})

	t.Run("pulumi", func(t *testing.T) {
		const pul = `{"deployment": {"resources": [
			{"urn": "urn:pulumi:s::p::aws:fsx/ontapFileSystem:OntapFileSystem::ha", "type": "aws:fsx/ontapFileSystem:OntapFileSystem", "custom": true,
				"inputs": {"storageCapacity": 4096, "deploymentType": "SINGLE_AZ_2", "throughputCapacityPerHaPair": 1536, "haPairs": 2,
					"diskIopsConfiguration": {"mode": "USER_PROVISIONED", "iops": 40000}}}
		]}}`
		infra, err := loadPulumiBytes([]byte(pul))
		if err != nil {
			t.Fatalf("loadPulumiBytes: %v", err)
		}
		want(t, fsxByName(infra)["ha"], "SINGLE_AZ_2", 3072, 40000)
	})
}

type fsxTriple struct {
	dt   string
	tp   int
	iops int
}

func fsxByName(infra model.Infrastructure) map[string]fsxTriple {
	by := map[string]fsxTriple{}
	for _, r := range infra.Resources {
		by[r.Name] = fsxTriple{r.FSxDeploymentType, r.FSxThroughputCapacity, r.FSxProvisionedIOPS}
	}
	return by
}
