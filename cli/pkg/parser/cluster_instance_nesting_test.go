package parser

import "testing"

// TestBuildTerraformInfrastructureNestsRDSClusterInstancesUnderCluster
// covers a real gap: aws_rds_cluster_instance's cluster_identifier is an
// implicit reference (cluster_identifier = aws_rds_cluster.x.id), never
// exposed as an explicit Terraform depends_on -- so before
// buildClusterInstanceParentIndex existed, every instance of a multi-node
// Aurora cluster showed as a top-level sibling of its own cluster instead
// of nested under it, even though both are real, correctly-priced halves
// of the same deployment.
func TestBuildTerraformInfrastructureNestsRDSClusterInstancesUnderCluster(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_rds_cluster.main",
						"type": "aws_rds_cluster",
						"name": "main",
						"values": {"cluster_identifier": "my-cluster"}
					},
					{
						"address": "aws_rds_cluster_instance.writer",
						"type": "aws_rds_cluster_instance",
						"name": "writer",
						"values": {"cluster_identifier": "my-cluster", "instance_class": "db.r6g.large"}
					},
					{
						"address": "aws_rds_cluster_instance.reader",
						"type": "aws_rds_cluster_instance",
						"name": "reader",
						"values": {"cluster_identifier": "my-cluster", "instance_class": "db.r6g.large"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1 (only the cluster at top level): %+v", len(infra.Resources), infra.Resources)
	}
	cluster := infra.Resources[0]
	if cluster.Type != "rds_cluster" {
		t.Fatalf("top-level resource Type = %q, want rds_cluster", cluster.Type)
	}
	if len(cluster.Children) != 2 {
		t.Fatalf("len(cluster.Children) = %d, want 2 (writer + reader nested under the cluster)", len(cluster.Children))
	}
	names := map[string]bool{}
	for _, c := range cluster.Children {
		if c.Type != "rds_cluster_instance" {
			t.Errorf("child Type = %q, want rds_cluster_instance", c.Type)
		}
		names[c.Name] = true
	}
	if !names["writer"] || !names["reader"] {
		t.Errorf("children = %v, want writer and reader both present", names)
	}
}

// TestBuildTerraformInfrastructureRDSClusterInstanceExplicitDependsOnStillWorks
// confirms an explicit depends_on still takes priority over the
// cluster_identifier fallback (same node, same result either way here, but
// exercises the "already has a parent" skip in the fallback pass).
func TestBuildTerraformInfrastructureRDSClusterInstanceExplicitDependsOnStillWorks(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_rds_cluster.main",
						"type": "aws_rds_cluster",
						"name": "main",
						"values": {"cluster_identifier": "my-cluster"}
					},
					{
						"address": "aws_rds_cluster_instance.writer",
						"type": "aws_rds_cluster_instance",
						"name": "writer",
						"values": {"cluster_identifier": "my-cluster", "instance_class": "db.r6g.large"},
						"depends_on": ["aws_rds_cluster.main"]
					}
				]
			}
		},
		"configuration": {
			"root_module": {
				"resources": [
					{"address": "aws_rds_cluster.main", "type": "aws_rds_cluster"},
					{
						"address": "aws_rds_cluster_instance.writer",
						"type": "aws_rds_cluster_instance",
						"depends_on": ["aws_rds_cluster.main"]
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 || len(infra.Resources[0].Children) != 1 {
		t.Fatalf("infra.Resources = %+v, want 1 top-level cluster with 1 nested instance", infra.Resources)
	}
}

// TestBuildTerraformInfrastructureNestsDocDBClusterInstancesUnderCluster
// covers Round 9's DocumentDB gap: aws_docdb_cluster_instance uses the exact
// same implicit cluster_identifier reference pattern as RDS/Neptune above,
// but was left out of the v0.1.56 nesting fix.
func TestBuildTerraformInfrastructureNestsDocDBClusterInstancesUnderCluster(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_docdb_cluster.main",
						"type": "aws_docdb_cluster",
						"name": "main",
						"values": {"cluster_identifier": "my-docdb"}
					},
					{
						"address": "aws_docdb_cluster_instance.a",
						"type": "aws_docdb_cluster_instance",
						"name": "a",
						"values": {"cluster_identifier": "my-docdb", "instance_class": "db.r5.large"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1 (only the cluster at top level): %+v", len(infra.Resources), infra.Resources)
	}
	cluster := infra.Resources[0]
	if cluster.Type != "docdb_cluster" || len(cluster.Children) != 1 {
		t.Fatalf("cluster = %+v, want docdb_cluster with 1 nested instance", cluster)
	}
	if cluster.Children[0].Type != "docdb_cluster_instance" {
		t.Errorf("child Type = %q, want docdb_cluster_instance", cluster.Children[0].Type)
	}
}

// TestBuildTerraformInfrastructureNestsEKSNodeGroupUnderCluster covers Round
// 9's EKS gap: aws_eks_node_group references its cluster via cluster_name,
// not cluster_identifier -- a different attribute name on each side of the
// relationship (the cluster's own identity is "name", not
// "cluster_identifier"), exercising buildClusterInstanceParentIndexAttrs
// rather than the plain buildClusterInstanceParentIndex wrapper RDS/Neptune/
// DocDB use.
func TestBuildTerraformInfrastructureNestsEKSNodeGroupUnderCluster(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_eks_cluster.main",
						"type": "aws_eks_cluster",
						"name": "main",
						"values": {"name": "prod"}
					},
					{
						"address": "aws_eks_node_group.workers",
						"type": "aws_eks_node_group",
						"name": "workers",
						"values": {"cluster_name": "prod", "instance_types": ["m5.large"], "scaling_config": [{"desired_size": 2}]}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1 (only the cluster at top level): %+v", len(infra.Resources), infra.Resources)
	}
	cluster := infra.Resources[0]
	if cluster.Type != "eks_cluster" || len(cluster.Children) != 1 {
		t.Fatalf("cluster = %+v, want eks_cluster with 1 nested node group", cluster)
	}
	if cluster.Children[0].Name != "workers" {
		t.Errorf("child Name = %q, want workers", cluster.Children[0].Name)
	}
}
