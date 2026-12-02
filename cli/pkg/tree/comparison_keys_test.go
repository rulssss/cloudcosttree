package tree

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestKeyComparisonNodesMatchesFlattenForSameNamedSiblings covers the diff
// tree putting one resource's cost change on another: an Auto Scaling group
// and an ALB both named "web" got each other's "web#n" key, because the
// display order (by type) was numbered after sorting while
// flattenForComparison numbers in the original order. Every node must get
// the same key from both.
func TestKeyComparisonNodesMatchesFlattenForSameNamedSiblings(t *testing.T) {
	nodes := []cost.Breakdown{
		{Resource: model.Resource{Type: "ec2", Name: "web", InstanceType: "m5.large"}, Monthly: 140},
		{Resource: model.Resource{Type: "alb", Name: "web"}, Monthly: 16},
		{Resource: model.Resource{Type: "launch_template", Name: "web"}},
	}

	want := map[string]string{}
	for _, snap := range flattenForComparison(nodes) {
		want[snap.Node.Resource.Type] = snap.Key
	}
	for _, k := range keyComparisonNodes(nodes, nil) {
		if got := k.key; got != want[k.node.Resource.Type] {
			t.Errorf("%s key = %q, flattenForComparison says %q", k.node.Resource.Type, got, want[k.node.Resource.Type])
		}
	}
	for _, e := range buildComparisonEntries(nodes, nil, 0) {
		if e.key != want[e.node.Resource.Type] {
			t.Errorf("display entry %s key = %q, want %q", e.node.Resource.Type, e.key, want[e.node.Resource.Type])
		}
	}
}
