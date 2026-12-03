package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func findDBByType(rs []model.Resource, typ, name string) *model.Resource {
	for i := range rs {
		if rs[i].Type == typ && (name == "" || rs[i].Name == name) {
			return &rs[i]
		}
		if r := findDBByType(rs[i].Children, typ, name); r != nil {
			return r
		}
	}
	return nil
}

type dbVersionWant struct {
	typ, name, engine, version string
	disabled                   bool
}

func checkDBVersions(t *testing.T, format string, rs []model.Resource, wants []dbVersionWant) {
	t.Helper()
	for _, w := range wants {
		r := findDBByType(rs, w.typ, w.name)
		if r == nil {
			t.Errorf("%s: no %s %q", format, w.typ, w.name)
			continue
		}
		if r.Engine != w.engine || r.DBEngineVersion != w.version || r.DBExtendedSupportDisabled != w.disabled {
			t.Errorf("%s %s %q: engine %q version %q disabled %v; want %q %q %v",
				format, w.typ, w.name, r.Engine, r.DBEngineVersion, r.DBExtendedSupportDisabled, w.engine, w.version, w.disabled)
		}
	}
}

func TestDBEngineVersionTerraform(t *testing.T) {
	infra, err := buildTerraformInfrastructure([]byte(`{"planned_values":{"root_module":{"resources":[
		{"address":"aws_db_instance.src","type":"aws_db_instance","name":"src","values":{"identifier":"src","engine":"mysql","engine_version":"5.7.44","instance_class":"db.r5.large","allocated_storage":20}},
		{"address":"aws_db_instance.rep","type":"aws_db_instance","name":"rep","values":{"replicate_source_db":"src","instance_class":"db.r5.large"}},
		{"address":"aws_db_instance.off","type":"aws_db_instance","name":"off","values":{"engine":"postgres","engine_version":"13.9","engine_lifecycle_support":"open-source-rds-extended-support-disabled","instance_class":"db.r5.large","allocated_storage":20}},
		{"address":"aws_rds_cluster.aur","type":"aws_rds_cluster","name":"aur","values":{"cluster_identifier":"aur","engine":"aurora-postgresql","engine_version":"13.9"}},
		{"address":"aws_rds_cluster_instance.w","type":"aws_rds_cluster_instance","name":"w","values":{"cluster_identifier":"aur","engine":"aurora-postgresql","instance_class":"db.r6g.large"}},
		{"address":"aws_elasticache_replication_group.r","type":"aws_elasticache_replication_group","name":"r","values":{"engine":"redis","engine_version":"5.0.6","node_type":"cache.m5.large","num_cache_clusters":2}}
	]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	checkDBVersions(t, "terraform", infra.Resources, []dbVersionWant{
		{"rds", "src", "mysql", "5.7.44", false},
		{"rds", "rep", "mysql", "5.7.44", false},
		{"rds", "off", "postgres", "13.9", true},
		{"rds_cluster_instance", "w", "aurora-postgresql", "13.9", false},
		{"elasticache_cluster", "r", "redis", "5.0.6", false},
	})
}

func TestDBEngineVersionCloudFormation(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(`{"Resources":{
		"Src":{"Type":"AWS::RDS::DBInstance","Properties":{"Engine":"mysql","EngineVersion":"5.7.44","DBInstanceClass":"db.r5.large","AllocatedStorage":"20"}},
		"Rep":{"Type":"AWS::RDS::DBInstance","Properties":{"SourceDBInstanceIdentifier":{"Ref":"Src"},"DBInstanceClass":"db.r5.large"}},
		"Aur":{"Type":"AWS::RDS::DBCluster","Properties":{"Engine":"aurora-mysql","EngineVersion":"5.7.mysql_aurora.2.11.2","EngineLifecycleSupport":"open-source-rds-extended-support-disabled"}},
		"W":{"Type":"AWS::RDS::DBInstance","Properties":{"DBClusterIdentifier":{"Ref":"Aur"},"DBInstanceClass":"db.r5.large"}},
		"R":{"Type":"AWS::ElastiCache::ReplicationGroup","Properties":{"Engine":"redis","EngineVersion":"4.0.10","CacheNodeType":"cache.m5.large","NumCacheClusters":2}}
	}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkDBVersions(t, "cloudformation", infra.Resources, []dbVersionWant{
		{"rds", "Src", "mysql", "5.7.44", false},
		{"rds", "Rep", "mysql", "5.7.44", false},
		{"rds_cluster_instance", "W", "aurora-mysql", "5.7.mysql_aurora.2.11.2", true},
		{"elasticache_cluster", "R", "redis", "4.0.10", false},
	})
}

func TestDBEngineVersionPulumi(t *testing.T) {
	infra, err := loadPulumiBytes([]byte(`{"deployment":{"resources":[
		{"urn":"urn:pulumi:s::p::aws:rds/instance:Instance::src","type":"aws:rds/instance:Instance","custom":true,"inputs":{"identifier":"src","engine":"postgres","engineVersion":"12.20","instanceClass":"db.r5.large","allocatedStorage":20}},
		{"urn":"urn:pulumi:s::p::aws:rds/instance:Instance::rep","type":"aws:rds/instance:Instance","custom":true,"inputs":{"replicateSourceDb":"src","instanceClass":"db.r5.large"}},
		{"urn":"urn:pulumi:s::p::aws:rds/cluster:Cluster::aur","type":"aws:rds/cluster:Cluster","custom":true,"inputs":{"clusterIdentifier":"aur","engine":"aurora-postgresql","engineVersion":"11.21"}},
		{"urn":"urn:pulumi:s::p::aws:rds/clusterInstance:ClusterInstance::w","type":"aws:rds/clusterInstance:ClusterInstance","custom":true,"inputs":{"clusterIdentifier":"aur","instanceClass":"db.r6g.large"}},
		{"urn":"urn:pulumi:s::p::aws:elasticache/cluster:Cluster::c","type":"aws:elasticache/cluster:Cluster","custom":true,"inputs":{"engine":"redis","engineVersion":"6.2","nodeType":"cache.m5.large","numCacheNodes":1}}
	]}}`))
	if err != nil {
		t.Fatal(err)
	}
	checkDBVersions(t, "pulumi", infra.Resources, []dbVersionWant{
		{"rds", "src", "postgres", "12.20", false},
		{"rds", "rep", "postgres", "12.20", false},
		{"rds_cluster_instance", "w", "aurora-postgresql", "11.21", false},
		{"elasticache_cluster", "c", "redis", "6.2", false},
	})
}
