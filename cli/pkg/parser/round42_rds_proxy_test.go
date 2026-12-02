package parser

import "testing"

// Round 42: an aws_db_proxy priced at a flat 2-vCPU $0.03/hr regardless of
// the DB instances it fronts. AWS bills $0.015/vCPU-hour of the summed vCPU
// of the proxy's targets (min 2). The parser now cross-references
// aws_db_proxy_target → aws_db_instance / aws_rds_cluster(+_instance) to
// resolve the target instance classes.
func TestTerraformRDSProxyResolvesTargetInstanceClasses(t *testing.T) {
	t.Run("db_instance via config reference graph", func(t *testing.T) {
		data := []byte(`{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_db_instance.db", "type": "aws_db_instance", "name": "db",
					"values": {"instance_class": "db.r5.4xlarge", "engine": "postgres", "allocated_storage": 100}},
				{"address": "aws_db_proxy.p", "type": "aws_db_proxy", "name": "p", "values": {"name": "app-proxy"}},
				{"address": "aws_db_proxy_target.t", "type": "aws_db_proxy_target", "name": "t",
					"values": {"target_group_name": "default"}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_db_proxy.p", "type": "aws_db_proxy", "expressions": {"name": {"constant_value": "app-proxy"}}},
				{"address": "aws_db_proxy_target.t", "type": "aws_db_proxy_target", "expressions": {
					"db_proxy_name": {"references": ["aws_db_proxy.p.name", "aws_db_proxy.p"]},
					"db_instance_identifier": {"references": ["aws_db_instance.db.identifier", "aws_db_instance.db"]}}}
			]}}
		}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatalf("buildTerraformInfrastructure: %v", err)
		}
		got := rdsByName(infra.Resources)["p"].RDSProxyTargetInstanceClasses
		if len(got) != 1 || got[0] != "db.r5.4xlarge" {
			t.Errorf("proxy target classes = %v, want [db.r5.4xlarge]", got)
		}
	})

	t.Run("db_instance via literal identifier (state file)", func(t *testing.T) {
		data := []byte(`{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_db_instance.db", "type": "aws_db_instance", "name": "db",
					"values": {"identifier": "prod-db", "instance_class": "db.m5.2xlarge", "engine": "mysql", "allocated_storage": 50}},
				{"address": "aws_db_proxy.p", "type": "aws_db_proxy", "name": "p", "values": {"name": "prod-proxy"}},
				{"address": "aws_db_proxy_target.t", "type": "aws_db_proxy_target", "name": "t",
					"values": {"db_proxy_name": "prod-proxy", "db_instance_identifier": "prod-db", "target_group_name": "default"}}
			]}},
			"configuration": {"root_module": {"resources": []}}
		}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatalf("buildTerraformInfrastructure: %v", err)
		}
		got := rdsByName(infra.Resources)["p"].RDSProxyTargetInstanceClasses
		if len(got) != 1 || got[0] != "db.m5.2xlarge" {
			t.Errorf("proxy target classes = %v, want [db.m5.2xlarge]", got)
		}
	})

	t.Run("aurora cluster target → every member instance", func(t *testing.T) {
		data := []byte(`{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_rds_cluster.c", "type": "aws_rds_cluster", "name": "c",
					"values": {"cluster_identifier": "aur", "engine": "aurora-postgresql"}},
				{"address": "aws_rds_cluster_instance.w", "type": "aws_rds_cluster_instance", "name": "w",
					"values": {"cluster_identifier": "aur", "instance_class": "db.r6g.2xlarge"}},
				{"address": "aws_rds_cluster_instance.r", "type": "aws_rds_cluster_instance", "name": "r",
					"values": {"cluster_identifier": "aur", "instance_class": "db.r6g.2xlarge"}},
				{"address": "aws_db_proxy.p", "type": "aws_db_proxy", "name": "p", "values": {"name": "aur-proxy"}},
				{"address": "aws_db_proxy_target.t", "type": "aws_db_proxy_target", "name": "t",
					"values": {"db_proxy_name": "aur-proxy", "db_cluster_identifier": "aur", "target_group_name": "default"}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_rds_cluster_instance.w", "type": "aws_rds_cluster_instance", "expressions": {
					"cluster_identifier": {"references": ["aws_rds_cluster.c.id", "aws_rds_cluster.c"]}}},
				{"address": "aws_rds_cluster_instance.r", "type": "aws_rds_cluster_instance", "expressions": {
					"cluster_identifier": {"references": ["aws_rds_cluster.c.id", "aws_rds_cluster.c"]}}},
				{"address": "aws_db_proxy_target.t", "type": "aws_db_proxy_target", "expressions": {
					"db_proxy_name": {"references": ["aws_db_proxy.p.name", "aws_db_proxy.p"]},
					"db_cluster_identifier": {"references": ["aws_rds_cluster.c.id", "aws_rds_cluster.c"]}}}
			]}}
		}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatalf("buildTerraformInfrastructure: %v", err)
		}
		got := rdsByName(infra.Resources)["p"].RDSProxyTargetInstanceClasses
		if len(got) != 2 {
			t.Fatalf("proxy target classes = %v, want 2 (both cluster members)", got)
		}
		for _, c := range got {
			if c != "db.r6g.2xlarge" {
				t.Errorf("cluster member class = %q, want db.r6g.2xlarge", c)
			}
		}
	})
}
