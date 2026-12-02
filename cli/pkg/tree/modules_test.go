package tree

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func moduleOfBreakdown(b cost.Breakdown) string { return b.Resource.ModulePath }
func stackOfBreakdown(b cost.Breakdown) string  { return b.Resource.StackPath }

func typesOfBreakdowns(bs []cost.Breakdown) []string {
	types := make([]string, len(bs))
	for i, b := range bs {
		types[i] = b.Resource.Type
	}
	return types
}

func breakdown(name, moduleType, modulePath string) cost.Breakdown {
	return cost.Breakdown{Resource: model.Resource{Name: name, Type: moduleType, ModulePath: modulePath}}
}

func TestGroupByModulePreservesFirstSeenOrder(t *testing.T) {
	nodes := []cost.Breakdown{
		breakdown("web", "ec2", "module.compute"),
		breakdown("vpc", "vpc", ""),
		breakdown("db", "rds", "module.data"),
		breakdown("api", "ec2", "module.compute"),
	}

	groups := groupByModule(nodes, moduleOfBreakdown)

	if len(groups) != 3 {
		t.Fatalf("len(groups) = %d, want 3", len(groups))
	}
	wantOrder := []string{"module.compute", "", "module.data"}
	for i, want := range wantOrder {
		if groups[i].Path != want {
			t.Errorf("groups[%d].Path = %q, want %q", i, groups[i].Path, want)
		}
	}
	if len(groups[0].Nodes) != 2 {
		t.Errorf("module.compute group has %d nodes, want 2 (web, api)", len(groups[0].Nodes))
	}
}

func TestGroupByModuleTrimsWhitespace(t *testing.T) {
	nodes := []cost.Breakdown{breakdown("web", "ec2", "  module.compute  ")}
	groups := groupByModule(nodes, moduleOfBreakdown)
	if groups[0].Path != "module.compute" {
		t.Errorf("Path = %q, want trimmed %q", groups[0].Path, "module.compute")
	}
}

func TestHasModules(t *testing.T) {
	if hasModules([]cost.Breakdown{breakdown("a", "ec2", "")}, moduleOfBreakdown) {
		t.Error("expected false when no node has a module path")
	}
	if !hasModules([]cost.Breakdown{breakdown("a", "ec2", ""), breakdown("b", "ec2", "module.x")}, moduleOfBreakdown) {
		t.Error("expected true when at least one node has a module path")
	}
}

func TestHasStacks(t *testing.T) {
	nodes := []cost.Breakdown{{Resource: model.Resource{StackPath: "live/prod"}}}
	if !hasStacks(nodes, stackOfBreakdown) {
		t.Error("expected true when a node has a stack path")
	}
	if hasStacks([]cost.Breakdown{{}}, stackOfBreakdown) {
		t.Error("expected false when no node has a stack path")
	}
}

func TestModuleCategory(t *testing.T) {
	cases := map[string]string{
		"vpc": "networking", "nat_gateway": "networking", "eip": "networking",
		"alb": "load-balancing", "nlb": "load-balancing",
		"ec2": "compute", "lambda_function": "compute", "eks_cluster": "compute",
		"ebs": "storage", "s3_bucket": "storage", "cloudfront_distribution": "storage",
		"rds": "database", "dynamodb_table": "database", "redshift": "database",
		"security_group": "security",
		"unknown_type":   "",
		"":               "",
	}
	for in, want := range cases {
		if got := moduleCategory(in); got != want {
			t.Errorf("moduleCategory(%q) = %q, want %q", in, got, want)
		}
	}
	// Case-insensitive, whitespace-tolerant.
	if got := moduleCategory("  EC2  "); got != "compute" {
		t.Errorf("moduleCategory(%q) = %q, want %q", "  EC2  ", got, "compute")
	}
}

func TestDominantModuleCategoryTieBreaksByPriority(t *testing.T) {
	// One networking resource (eip) and one compute resource (ec2): per
	// categoryPriority, networking outranks compute, but here compute has
	// no tie — this exercises the "most common wins" path.
	got := dominantModuleCategory([]string{"ec2", "ec2", "eip"})
	if got != "compute" {
		t.Errorf("dominantModuleCategory = %q, want %q (2 compute vs 1 networking)", got, "compute")
	}
}

func TestDominantModuleCategoryTrueTieUsesPriorityOrder(t *testing.T) {
	// One networking (eip) and one compute (ec2) resource — a genuine
	// 1-1 tie. categoryPriority lists networking before compute, so
	// networking must win.
	got := dominantModuleCategory([]string{"ec2", "eip"})
	if got != "networking" {
		t.Errorf("dominantModuleCategory = %q, want %q (tie broken by categoryPriority order)", got, "networking")
	}
}

func TestDominantModuleCategoryNoKnownType(t *testing.T) {
	if got := dominantModuleCategory([]string{"unknown_a", "unknown_b"}); got != "" {
		t.Errorf("dominantModuleCategory = %q, want empty", got)
	}
	if got := dominantModuleCategory(nil); got != "" {
		t.Errorf("dominantModuleCategory(nil) = %q, want empty", got)
	}
}

func TestModuleHeading(t *testing.T) {
	cases := []struct {
		name          string
		path          string
		resourceTypes []string
		want          string
	}{
		{"root, no recognized category", "", []string{"unknown"}, "root"},
		{"root, recognized category", "", []string{"rds"}, "database (root)"},
		{"module, recognized category", "module.vpc", []string{"vpc", "nat_gateway"}, "networking (module.vpc)"},
		{"module, no recognized category falls back to local name", "module.custom", []string{"unknown"}, "custom (module.custom)"},
		{"nested module, no recognized category uses innermost segment", "module.network.module.vpc", []string{"unknown"}, "vpc (module.network.module.vpc)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := moduleHeading(tc.path, tc.resourceTypes); got != tc.want {
				t.Errorf("moduleHeading(%q, %v) = %q, want %q", tc.path, tc.resourceTypes, got, tc.want)
			}
		})
	}
}

func TestCategoryOrderIndex(t *testing.T) {
	if categoryOrderIndex("networking") >= categoryOrderIndex("compute") {
		t.Error("networking should sort before compute")
	}
	if categoryOrderIndex("compute") >= categoryOrderIndex("security") {
		t.Error("compute should sort before security")
	}
	if categoryOrderIndex("nonexistent") != len(categoryPriority) {
		t.Errorf("categoryOrderIndex(unknown) = %d, want %d (sorts last)", categoryOrderIndex("nonexistent"), len(categoryPriority))
	}
}

func TestSortModuleGroupsByCategory(t *testing.T) {
	groups := []moduleGroup[cost.Breakdown]{
		{Path: "module.db", Nodes: []cost.Breakdown{breakdown("db", "rds", "module.db")}},
		{Path: "module.net", Nodes: []cost.Breakdown{breakdown("vpc", "vpc", "module.net")}},
		{Path: "module.compute", Nodes: []cost.Breakdown{breakdown("web", "ec2", "module.compute")}},
	}

	sortModuleGroupsByCategory(groups, typesOfBreakdowns)

	want := []string{"module.net", "module.compute", "module.db"}
	for i, w := range want {
		if groups[i].Path != w {
			t.Errorf("groups[%d].Path = %q, want %q (order: %v)", i, groups[i].Path, w, groups)
		}
	}
}

func TestSortModuleGroupsByCategoryStableForUnrecognized(t *testing.T) {
	// Two groups with no recognized category at all must keep their
	// original relative (first-seen) order.
	groups := []moduleGroup[cost.Breakdown]{
		{Path: "module.b", Nodes: []cost.Breakdown{breakdown("b", "unknown_type", "module.b")}},
		{Path: "module.a", Nodes: []cost.Breakdown{breakdown("a", "unknown_type", "module.a")}},
	}

	sortModuleGroupsByCategory(groups, typesOfBreakdowns)

	if groups[0].Path != "module.b" || groups[1].Path != "module.a" {
		t.Errorf("order changed for unrecognized-category groups: %v, want original order preserved", groups)
	}
}

func TestLastModuleSegment(t *testing.T) {
	cases := map[string]string{
		"module.vpc":                "vpc",
		"module.network.module.vpc": "vpc",
		"vpc":                       "vpc",
		"":                          "",
	}
	for in, want := range cases {
		if got := lastModuleSegment(in); got != want {
			t.Errorf("lastModuleSegment(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSortStackGroupsByPath(t *testing.T) {
	groups := []moduleGroup[cost.Breakdown]{
		{Path: "live/prod/us-east-1/mysql"},
		{Path: "live/dev/us-east-1/mysql"},
		{Path: "live/staging/us-east-1/mysql"},
	}

	sortStackGroupsByPath(groups)

	want := []string{"live/dev/us-east-1/mysql", "live/prod/us-east-1/mysql", "live/staging/us-east-1/mysql"}
	for i, w := range want {
		if groups[i].Path != w {
			t.Errorf("groups[%d].Path = %q, want %q", i, groups[i].Path, w)
		}
	}
}

func TestStackHeading(t *testing.T) {
	if got := stackHeading("live/prod/us-east-1/mysql"); got != "stack: live/prod/us-east-1/mysql" {
		t.Errorf("stackHeading = %q, want %q", got, "stack: live/prod/us-east-1/mysql")
	}
}

func TestPrefixSummaryRow(t *testing.T) {
	row := summaryTreeRow{left: "web [$30/mo]", showCost: true, costPrefix: "├── "}
	got := prefixSummaryRow(row, "  ")
	if got.left != "  web [$30/mo]" {
		t.Errorf("left = %q, want prefixed", got.left)
	}
	if got.costPrefix != "  ├── " {
		t.Errorf("costPrefix = %q, want prefixed (showCost was true)", got.costPrefix)
	}
}

func TestPrefixSummaryRowLeavesCostPrefixAloneWhenNotShowingCost(t *testing.T) {
	row := summaryTreeRow{left: "web", showCost: false, costPrefix: "├── "}
	got := prefixSummaryRow(row, "  ")
	if got.costPrefix != "├── " {
		t.Errorf("costPrefix = %q, want unchanged when showCost is false", got.costPrefix)
	}
}
