package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 38: a non-Aurora "Multi-AZ DB cluster" is aws_rds_cluster /
// AWS::RDS::DBCluster / aws:rds/cluster:Cluster declaring
// db_cluster_instance_class (MySQL/PostgreSQL, 1 writer + 2 readable
// standbys). Its compute + storage cost sits on the cluster resource itself
// (unlike Aurora, where it's on the sibling rds_cluster_instance). The
// parsers previously read none of db_cluster_instance_class /
// allocated_storage / iops, so it priced at a silent $0.

func maz(rs []model.Resource, name string) (model.Resource, bool) {
	for _, r := range rs {
		if r.Name == name {
			return r, true
		}
	}
	return model.Resource{}, false
}

func TestTerraformMultiAZDBClusterReadsInstanceAndStorage(t *testing.T) {
	data := []byte(`{"planned_values": {"root_module": {"resources": [
		{"address": "aws_rds_cluster.mazdb", "type": "aws_rds_cluster", "name": "mazdb", "values": {
			"engine": "mysql", "db_cluster_instance_class": "db.r6gd.xlarge",
			"allocated_storage": 400, "storage_type": "io1", "iops": 12000}},
		{"address": "aws_rds_cluster.aurora", "type": "aws_rds_cluster", "name": "aurora", "values": {
			"engine": "aurora-mysql"}}
	]}}}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	m, ok := maz(infra.Resources, "mazdb")
	if !ok {
		t.Fatalf("mazdb not found: %+v", infra.Resources)
	}
	if m.InstanceType != "db.r6gd.xlarge" || m.SizeGB != 400 || m.VolumeType != "io1" || m.IOPS != 12000 || !m.MultiAZ {
		t.Errorf("mazdb = {type:%q size:%d vt:%q iops:%d multiAZ:%v}, want db.r6gd.xlarge/400/io1/12000/true",
			m.InstanceType, m.SizeGB, m.VolumeType, m.IOPS, m.MultiAZ)
	}
	// An Aurora cluster (no db_cluster_instance_class) must stay untouched.
	a, _ := maz(infra.Resources, "aurora")
	if a.InstanceType != "" || a.SizeGB != 0 || a.MultiAZ {
		t.Errorf("aurora cluster = {type:%q size:%d multiAZ:%v}, want all zero (cost is on rds_cluster_instance)", a.InstanceType, a.SizeGB, a.MultiAZ)
	}
}

func TestCloudFormationMultiAZDBClusterReadsInstanceAndStorage(t *testing.T) {
	const cfn = `{"Resources": {
		"MazDB": {"Type": "AWS::RDS::DBCluster", "Properties": {
			"Engine": "postgres", "DBClusterInstanceClass": "db.r6gd.large",
			"AllocatedStorage": "200", "StorageType": "gp3", "Iops": "3000"}}
	}}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	m, _ := maz(infra.Resources, "MazDB")
	if m.InstanceType != "db.r6gd.large" || m.SizeGB != 200 || m.VolumeType != "gp3" || !m.MultiAZ {
		t.Errorf("CFN MazDB = {type:%q size:%d vt:%q multiAZ:%v}, want db.r6gd.large/200/gp3/true", m.InstanceType, m.SizeGB, m.VolumeType, m.MultiAZ)
	}
}

func TestPulumiMultiAZDBClusterReadsInstanceAndStorage(t *testing.T) {
	const stack = `{"deployment": {"resources": [
		{"urn": "urn:pulumi:s::p::aws:rds/cluster:Cluster::mazdb", "type": "aws:rds/cluster:Cluster", "custom": true,
			"inputs": {"engine": "mysql", "dbClusterInstanceClass": "db.r6gd.2xlarge", "allocatedStorage": 500, "storageType": "io2", "iops": 20000}}
	]}}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	m, _ := maz(infra.Resources, "mazdb")
	if m.InstanceType != "db.r6gd.2xlarge" || m.SizeGB != 500 || m.VolumeType != "io2" || m.IOPS != 20000 || !m.MultiAZ {
		t.Errorf("Pulumi mazdb = {type:%q size:%d vt:%q iops:%d multiAZ:%v}", m.InstanceType, m.SizeGB, m.VolumeType, m.IOPS, m.MultiAZ)
	}
}
