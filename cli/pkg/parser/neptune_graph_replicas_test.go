package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// replica_count is read when declared; absent stays nil (AWS's default 1
// applies at pricing time).
func TestNeptuneGraphReplicasInAllFormats(t *testing.T) {
	tf, err := buildTerraformInfrastructure([]byte(`{"planned_values":{"root_module":{"resources":[
		{"address":"aws_neptunegraph_graph.a","type":"aws_neptunegraph_graph","name":"a","values":{"provisioned_memory":32,"replica_count":0}},
		{"address":"aws_neptunegraph_graph.b","type":"aws_neptunegraph_graph","name":"b","values":{"provisioned_memory":16}}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfn, err := loadCloudFormationBytes([]byte(`{"Resources":{
		"A":{"Type":"AWS::NeptuneGraph::Graph","Properties":{"ProvisionedMemory":32,"ReplicaCount":2}},
		"B":{"Type":"AWS::NeptuneGraph::Graph","Properties":{"ProvisionedMemory":16}}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := loadPulumiBytes([]byte(`{"deployment":{"resources":[
		{"urn":"urn:pulumi:s::p::aws:neptunegraph/graph:Graph::a","type":"aws:neptunegraph/graph:Graph","custom":true,"inputs":{"provisionedMemory":32,"replicaCount":0}},
		{"urn":"urn:pulumi:s::p::aws:neptunegraph/graph:Graph::b","type":"aws:neptunegraph/graph:Graph","custom":true,"inputs":{"provisionedMemory":16}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		format     string
		declared   *int
		undeclared *int
		want       int
		ncu        int
	}{
		{"terraform", tf.Resources[0].NeptuneGraphReplicas, tf.Resources[1].NeptuneGraphReplicas, 0, tf.Resources[0].Count},
		{"cloudformation", findByName(cfn.Resources, "A").NeptuneGraphReplicas, findByName(cfn.Resources, "B").NeptuneGraphReplicas, 2, findByName(cfn.Resources, "A").Count},
		{"pulumi", findByName(pl.Resources, "a").NeptuneGraphReplicas, findByName(pl.Resources, "b").NeptuneGraphReplicas, 0, findByName(pl.Resources, "a").Count},
	} {
		if c.declared == nil || *c.declared != c.want || c.ncu != 32 {
			t.Errorf("%s: declared replicas = %v (want %d), NCU %d", c.format, c.declared, c.want, c.ncu)
		}
		if c.undeclared != nil {
			t.Errorf("%s: undeclared replicas = %d, want nil", c.format, *c.undeclared)
		}
	}
}

func findByName(rs []model.Resource, name string) model.Resource {
	for _, r := range rs {
		if r.Name == name {
			return r
		}
	}
	return model.Resource{}
}
