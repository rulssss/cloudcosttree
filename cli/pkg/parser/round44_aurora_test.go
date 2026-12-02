package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 44: an rds_cluster_instance inherits its owning aws_rds_cluster's
// storage_type ("aurora-iopt1") as ClusterStorageType, so pkg/cost can pick
// Aurora's +30% I/O-Optimized per-instance compute rate.
func TestRound44AuroraClusterInstanceStorageTypeAcrossFormats(t *testing.T) {
	assertIOpt := func(t *testing.T, rs map[string]model.Resource, names ...string) {
		t.Helper()
		for _, n := range names {
			r, ok := rs[n]
			if !ok {
				t.Fatalf("resource %q not found", n)
			}
			if r.Type != "rds_cluster_instance" {
				t.Errorf("%q Type = %q, want rds_cluster_instance", n, r.Type)
			}
			if r.ClusterStorageType != "aurora-iopt1" {
				t.Errorf("%q ClusterStorageType = %q, want aurora-iopt1", n, r.ClusterStorageType)
			}
		}
	}

	t.Run("terraform config graph", func(t *testing.T) {
		data := []byte(`{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_rds_cluster.c", "type": "aws_rds_cluster", "name": "c",
					"values": {"engine": "aurora-postgresql", "storage_type": "aurora-iopt1"}},
				{"address": "aws_rds_cluster_instance.w", "type": "aws_rds_cluster_instance", "name": "w",
					"values": {"instance_class": "db.r6g.large"}},
				{"address": "aws_rds_cluster_instance.r", "type": "aws_rds_cluster_instance", "name": "r",
					"values": {"instance_class": "db.r6g.large"}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_rds_cluster_instance.w", "type": "aws_rds_cluster_instance", "expressions": {
					"cluster_identifier": {"references": ["aws_rds_cluster.c.id", "aws_rds_cluster.c"]}}},
				{"address": "aws_rds_cluster_instance.r", "type": "aws_rds_cluster_instance", "expressions": {
					"cluster_identifier": {"references": ["aws_rds_cluster.c.id", "aws_rds_cluster.c"]}}}
			]}}
		}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatalf("buildTerraformInfrastructure: %v", err)
		}
		assertIOpt(t, rdsByName(infra.Resources), "w", "r")
	})

	t.Run("terraform literal cluster_identifier", func(t *testing.T) {
		data := []byte(`{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_rds_cluster.c", "type": "aws_rds_cluster", "name": "c",
					"values": {"cluster_identifier": "prod-aur", "storage_type": "aurora-iopt1"}},
				{"address": "aws_rds_cluster_instance.w", "type": "aws_rds_cluster_instance", "name": "w",
					"values": {"instance_class": "db.r6g.large", "cluster_identifier": "prod-aur"}}
			]}},
			"configuration": {"root_module": {"resources": []}}
		}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatalf("buildTerraformInfrastructure: %v", err)
		}
		assertIOpt(t, rdsByName(infra.Resources), "w")
	})

	t.Run("cloudformation", func(t *testing.T) {
		const cfn = `{"Resources": {
			"Aur": {"Type": "AWS::RDS::DBCluster", "Properties": {"Engine": "aurora-postgresql", "StorageType": "aurora-iopt1"}},
			"Writer": {"Type": "AWS::RDS::DBInstance", "Properties": {"DBInstanceClass": "db.r6g.large", "DBClusterIdentifier": {"Ref": "Aur"}}}
		}}`
		infra, err := loadCloudFormationBytes([]byte(cfn), nil)
		if err != nil {
			t.Fatalf("loadCloudFormationBytes: %v", err)
		}
		assertIOpt(t, rdsByName(infra.Resources), "Writer")
	})

	t.Run("pulumi", func(t *testing.T) {
		const pul = `{"deployment": {"resources": [
			{"urn": "urn:pulumi:s::p::aws:rds/cluster:Cluster::c", "type": "aws:rds/cluster:Cluster", "custom": true,
				"inputs": {"clusterIdentifier": "aur", "engine": "aurora-postgresql", "storageType": "aurora-iopt1"},
				"outputs": {"clusterIdentifier": "aur", "id": "aur"}},
			{"urn": "urn:pulumi:s::p::aws:rds/clusterInstance:ClusterInstance::w", "type": "aws:rds/clusterInstance:ClusterInstance", "custom": true,
				"inputs": {"instanceClass": "db.r6g.large", "clusterIdentifier": "aur"}}
		]}}`
		infra, err := loadPulumiBytes([]byte(pul))
		if err != nil {
			t.Fatalf("loadPulumiBytes: %v", err)
		}
		assertIOpt(t, rdsByName(infra.Resources), "w")
	})
}
