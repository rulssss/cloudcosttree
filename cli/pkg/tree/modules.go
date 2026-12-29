package tree

import (
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// moduleGroup bundles the top-level nodes belonging to one Terraform module
// (or the implicit root/"no module" bucket) purely for display: grouping
// never touches cost math, only how the tree's top-level nodes are bucketed
// into sections when rendering. T is instantiated with whatever per-renderer
// node type carries a model.Resource (cost.Breakdown, whatIfDisplayNode,
// comparisonEntry, ...), since Go can't express "has a Resource field" as a
// constraint.
type moduleGroup[T any] struct {
	// Path is the raw Terraform module address, e.g. "module.vpc"; "" for
	// the root bucket (resources with no module_path at all).
	Path  string
	Nodes []T
}

// groupByModule buckets nodes by moduleOf(node) — each renderer supplies its
// own accessor since node types differ — preserving first-seen order within
// each bucket (and across buckets: the root bucket, Path == "", gets no
// special placement here — see sortModuleGroupsByCategory, which every
// caller runs right after this to get the tree's actual display order).
func groupByModule[T any](nodes []T, moduleOf func(T) string) []moduleGroup[T] {
	order := make([]string, 0, len(nodes))
	byPath := make(map[string]*moduleGroup[T], len(nodes))

	for _, node := range nodes {
		path := strings.TrimSpace(moduleOf(node))
		g, ok := byPath[path]
		if !ok {
			g = &moduleGroup[T]{Path: path}
			byPath[path] = g
			order = append(order, path)
		}
		g.Nodes = append(g.Nodes, node)
	}

	groups := make([]moduleGroup[T], 0, len(order))
	for _, path := range order {
		groups = append(groups, *byPath[path])
	}
	return groups
}

// hasModules reports whether any node carries a non-empty module path —
// i.e. whether this infrastructure actually uses Terraform modules at all.
// When false, module-grouped rendering has nothing to add over the plain
// tree, so callers fall back to the identical pre-existing flat rendering.
func hasModules[T any](nodes []T, moduleOf func(T) string) bool {
	for _, node := range nodes {
		if strings.TrimSpace(moduleOf(node)) != "" {
			return true
		}
	}
	return false
}

// categoryPriority breaks a module's category-count ties deterministically
// (e.g. a module with one eip and one ec2 favors "networking"), following
// the same rough priority resourceOrderKey already sorts the plain tree by.
var categoryPriority = []string{"networking", "load-balancing", "compute", "database", "storage", "security"}

// moduleCategory buckets a resource type into a coarse display category.
// Deriving the module heading from what's actually inside it (rather than a
// hardcoded per-module-name table) means it works for any module naming
// convention a user's Terraform code happens to use.
func moduleCategory(resourceType string) string {
	switch strings.ToLower(strings.TrimSpace(resourceType)) {
	case "vpc", "subnet", "internet_gateway", "route_table", "route", "route_table_association",
		"default_route_table", "default_network_acl", "vpc_endpoint", "vpn_connection", "vpn_gateway",
		"transit_gateway", "nat_gateway", "eip", "db_subnet_group":
		return "networking"
	case "alb", "nlb", "elb", "gwlb":
		return "load-balancing"
	case "ec2", "eks_cluster", "ecs_service", "ecs_task_definition", "lambda_function":
		return "compute"
	case "ebs", "efs", "efs_file_system", "s3", "s3_bucket", "cloudfront_distribution":
		return "storage"
	case "rds", "rds_cluster", "dynamodb_table", "elasticache_cluster", "redshift":
		return "database"
	case "security_group", "security_group_rule", "default_security_group":
		return "security"
	default:
		return ""
	}
}

// dominantModuleCategory picks the most common moduleCategory found among
// resourceTypes, ties broken by categoryPriority order, or "" when no
// resource type maps to a known category. Shared by moduleHeading (to pick
// the module's display prefix) and sortModuleGroupsByCategory (so a
// module's position in the tree always matches the same category its own
// heading names).
func dominantModuleCategory(resourceTypes []string) string {
	counts := map[string]int{}
	for _, t := range resourceTypes {
		if cat := moduleCategory(t); cat != "" {
			counts[cat]++
		}
	}

	best := ""
	bestCount := 0
	for _, cat := range categoryPriority {
		if counts[cat] > bestCount {
			best = cat
			bestCount = counts[cat]
		}
	}
	return best
}

// moduleHeading renders a module group's header label, e.g.
// "networking (module.vpc)": the prefix is dominantModuleCategory(resourceTypes),
// and the parenthesized part says where that category came from — falling
// back to the module's own local name when nothing matches a known
// category, and to a bare "root" when the group isn't a module at all
// (path == "") and its contents don't lean toward any recognized category
// either.
//
// The root bucket's category is computed the same way a real module's is
// (see sortModuleGroupsByCategory, which positions groups by this same
// value): a root full of database-shaped resources renders as
// "database (root)", not a bare "root" that would hide why it landed next
// to the other database-ish groups. "(root)" instead of a module address
// still makes clear these resources aren't actually inside any Terraform
// module.
func moduleHeading(path string, resourceTypes []string) string {
	best := dominantModuleCategory(resourceTypes)

	if path == "" {
		if best == "" {
			return i18n.N("root")
		}
		return i18n.N("%s (root)", categoryName(best))
	}

	if best == "" {
		return i18n.N("%s (%s)", lastModuleSegment(path), path)
	}
	return i18n.N("%s (%s)", categoryName(best), path)
}

// categoryName is a moduleCategory as a heading shows it.
func categoryName(category string) i18n.Word {
	switch category {
	case "networking":
		return i18n.Word(i18n.Mark("networking"))
	case "load-balancing":
		return i18n.Word(i18n.Mark("load-balancing"))
	case "compute":
		return i18n.Word(i18n.Mark("compute"))
	case "database":
		return i18n.Word(i18n.Mark("database"))
	case "storage":
		return i18n.Word(i18n.Mark("storage"))
	case "security":
		return i18n.Word(i18n.Mark("security"))
	}
	return i18n.Word(category)
}

// categoryOrderIndex returns category's position in categoryPriority, or
// len(categoryPriority) for an unrecognized/empty category — sorting it
// after every recognized one.
func categoryOrderIndex(category string) int {
	for i, cat := range categoryPriority {
		if cat == category {
			return i
		}
	}
	return len(categoryPriority)
}

// sortModuleGroupsByCategory reorders module groups by the same coarse
// category priority the flat tree already sorts individual resources by —
// networking, load-balancing, compute, database, storage, security (see
// resourceOrderKey) — so e.g. a networking module heads the tree the way a
// bare vpc resource always has, regardless of where Terraform happened to
// place that module's resources in the plan/state's own list (which
// reflects evaluation order, not the infrastructure's logical layering).
//
// The root bucket (ungrouped resources, heading "root") gets no special
// placement: it competes on the same footing as any named module, sorted by
// whatever category its own contents happen to fall into (e.g. root
// resources that are mostly database-shaped sort alongside where a
// "database" module would). This matches how the pre-module flat tree
// always worked — a resource's own type decided its position, never
// whether it happened to live in a module.
//
// Groups with no recognized category at all (moduleHeading falls back to
// their bare module name) sort last, keeping their original first-seen
// relative order.
func sortModuleGroupsByCategory[T any](groups []moduleGroup[T], typesOf func([]T) []string) {
	sort.SliceStable(groups, func(i, j int) bool {
		return categoryOrderIndex(dominantModuleCategory(typesOf(groups[i].Nodes))) <
			categoryOrderIndex(dominantModuleCategory(typesOf(groups[j].Nodes)))
	})
}

// lastModuleSegment extracts a module address's local (innermost) name,
// e.g. "module.vpc" -> "vpc", "module.network.module.vpc" -> "vpc".
func lastModuleSegment(path string) string {
	parts := strings.Split(path, ".")
	if len(parts) == 0 {
		return path
	}
	return parts[len(parts)-1]
}

// hasStacks mirrors hasModules exactly, one level up: true if any node
// carries a non-empty StackPath — i.e. this infrastructure came from a
// Terragrunt root directory (see pkg/parser/terragrunt.go). When false,
// every call site falls back to today's single-level (module-only, or
// flat) rendering, completely unchanged — Terragrunt support is additive,
// never altering output for non-Terragrunt input.
func hasStacks[T any](nodes []T, stackOf func(T) string) bool {
	for _, node := range nodes {
		if strings.TrimSpace(stackOf(node)) != "" {
			return true
		}
	}
	return false
}

// sortStackGroupsByPath orders stack groups alphabetically by their raw
// RelPath (e.g. "live/dev/..." sorts before "live/prod/..."). Unlike
// sortModuleGroupsByCategory, a stack's position isn't about which resource
// categories happen to live inside it — it's about environment/component
// identity — so plain lexicographic order (which also happens to put dev
// before prod, staging before prod, for typical naming) is the natural,
// deterministic order, and doesn't need moduleCategory's heuristics at all.
func sortStackGroupsByPath[T any](groups []moduleGroup[T]) {
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].Path < groups[j].Path })
}

// stackHeading renders a Terragrunt stack group's header, e.g.
// "stack: live/prod/us-east-1/mysql".
func stackHeading(path string) string {
	return i18n.N("stack: %s", path)
}

// prefixSummaryRow indents an already-built summaryTreeRow one level deeper
// — used to nest a module's own rows (built the same way top-level rows
// always have been) under that module's heading line.
func prefixSummaryRow(row summaryTreeRow, prefix string) summaryTreeRow {
	row.left = prefix + row.left
	if row.showCost {
		row.costPrefix = prefix + row.costPrefix
	}
	return row
}
