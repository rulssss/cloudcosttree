// Package history saves point-in-time cost analysis results ("snapshots")
// to local disk and compares them over time, so a user can answer "how has
// this changed since last month" without re-running Terraform against an
// old commit. Snapshots are self-contained JSON files under
// ~/.cloudcosttree/history (see store.go) — no database, consistent with
// the rest of the tool's offline-first, zero-infra design. Save
// auto-prunes anything older than RetentionPeriod (see store.go) so the
// directory doesn't grow forever; this applies equally on Free and Roots,
// since history itself isn't a tiered feature.
package history

import (
	"fmt"
	"strings"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
	"github.com/rulssss/cloudcosttree/cli/pkg/score"
)

// ResourceCost is one resource's monthly cost at the time a snapshot was
// saved, flattened out of the cost tree for Compare's drill-down (see
// compare.go). Path is a best-effort stable identifier across snapshots —
// module/stack path plus the resource's own label — so the same resource
// can be matched up between two snapshots taken at different times even
// though nothing in model.Resource is a guaranteed-stable ID.
//
// InstanceType and SizeGB are a minimal config fingerprint — not a full
// attribute diff — used only to distinguish "this resource's declared
// config changed" from "the price catalog moved under an unchanged config"
// when Compare attributes a cost delta (see compare.go's causeForChange).
// SizeGB exists specifically to catch the most common cost-relevant change
// InstanceType alone misses (an EBS/RDS resource resized without changing
// type/class): without it, an identical InstanceType plus a price catalog
// that also happened to refresh in the same window got confidently
// mislabeled "price" even when the real cause was the size change. An
// empty/zero value
// (a resource type with no InstanceType/SizeGB at all, or a snapshot saved
// before these fields existed) means "unknown," never "unchanged" —
// Compare must never treat two empty/zero values as confirming a match.
//
// MonthlyUsageQuantity/LambdaAvgDurationMs are a companion usage
// fingerprint for the resource types InstanceType/SizeGB don't cover at
// all — the usage-billed types with no InstanceType (lambda_function, sqs,
// sns, api_gateway, cloudfront, ...) whose Monthly is driven by real
// consumption (see model.Resource's own doc comment and
// cost.PriceCatalog.UsageBasedMonthly). Copied straight from the resource,
// same zero-means-no-override semantics as the source fields: 0 is a
// legitimate "no --usage override, assumed volume used" state, not a
// missing-data marker, so Compare never needs to special-case an old
// snapshot here the way it does for InstanceType/SizeGB.
//
// Tags is raw per-resource data, copied straight from model.Resource.Tags
// — unlike ByType/ByModule below, it's deliberately NOT reduced to a
// precomputed aggregate here, because the dimension to group by (which tag
// key counts as "owner") is chosen by the user at compare time
// (`history compare --group-by-tag <key>`), not at save time. See
// pkg/history/compare_by_tag.go's CompareByTag, which resolves grouping
// lazily from this field. A nil map (a snapshot saved before this field
// existed, or a resource with no tags at all) is handled the same way as
// an absent key within a non-nil map — see resolveTagGroup.
type ResourceCost struct {
	Path                 string  `json:"path"`
	Type                 string  `json:"type"`
	Monthly              float64 `json:"monthly"`
	InstanceType         string  `json:"instance_type,omitempty"`
	SizeGB               int     `json:"size_gb,omitempty"`
	MonthlyUsageQuantity float64 `json:"monthly_usage_quantity,omitempty"`
	LambdaAvgDurationMs  float64 `json:"lambda_avg_duration_ms,omitempty"`
	// MonthlyUsageQuantityStdDev is MonthlyUsageQuantity's real measured
	// day-to-day variance at save time — see model.Resource.
	// MonthlyUsageQuantityStdDev's doc comment for where it comes from
	// (--with-usage only) and why 0 means "unmeasured," not "confirmed
	// steady." Compare's causeForChange uses this (on both sides) to tell
	// a genuine consumption change apart from ordinary day-to-day noise
	// with a real measured threshold instead of a flat guessed one,
	// whenever both snapshots being compared actually have it.
	MonthlyUsageQuantityStdDev float64           `json:"monthly_usage_quantity_stddev,omitempty"`
	Tags                       map[string]string `json:"tags,omitempty"`
}

// Snapshot is one saved analysis result.
type Snapshot struct {
	Name       string    `json:"name"`
	SavedAt    time.Time `json:"saved_at"`
	SourcePath string    `json:"source_path"`
	Region     string    `json:"region,omitempty"`
	Provider   string    `json:"provider,omitempty"`

	TotalMonthly  float64 `json:"total_monthly"`
	ResourceCount int     `json:"resource_count"`

	// ByType aggregates monthly cost per resource Type ("ec2", "rds", ...)
	// — the closest thing to "cost by service" this tool's flat resource
	// model offers. ByModule aggregates by ModulePath/StackPath.
	ByType    map[string]float64 `json:"by_type,omitempty"`
	ByModule  map[string]float64 `json:"by_module,omitempty"`
	Resources []ResourceCost     `json:"resources,omitempty"`

	// PotentialSavings/RecommendationCount reflect the *full* FinOps
	// recommendation list (finops.GenerateFinOpsRecommendations), not the
	// display-capped Selection — a snapshot is a record for later
	// comparison, not a rendered report, so it shouldn't lose information
	// to the CLI's top-6 display policy.
	PotentialSavings    float64 `json:"potential_savings"`
	RecommendationCount int     `json:"recommendation_count"`
	PolicyViolations    int     `json:"policy_violations"`

	// ScoreNumeric/ScoreGrade are score.Compute's output for this run (see
	// pkg/score) — a 0-100 health signal plus letter grade, rolling up
	// every FinOps recommendation and policy violation above, normalized by
	// ResourceCount. Free-tier, unlike PotentialSavings' Roots-gated
	// real-dollar variants elsewhere in the tool.
	ScoreNumeric int    `json:"score_numeric"`
	ScoreGrade   string `json:"score_grade"`

	// CatalogLastUpdated is the price catalog's own PriceCatalogMetadata.
	// LastUpdated (RFC3339) at save time — the closest thing this project
	// has to a catalog "version." Compare uses it to flag when two
	// snapshots' cost deltas might partly reflect a price refresh rather
	// than a pure infrastructure change (see compare.go). Empty on a
	// snapshot saved before this field existed, or if the catalog's own
	// metadata was unavailable at save time — Compare treats that as
	// "unknown," never as "the catalog didn't change."
	CatalogLastUpdated string `json:"catalog_last_updated,omitempty"`

	// SchemaVersion is SchemaVersionDetail (2) for a snapshot that carries
	// UnpricedCount and Recommendations; 0 (absent) on one saved before
	// they existed. Only that tells "no recommendations / fully priced"
	// apart from "not recorded": readers check HasDetail, never the two
	// fields' zero values.
	SchemaVersion int `json:"schema_version,omitempty"`

	// UnpricedCount is how many resources in this run had no rate for their
	// exact configuration (cost.Breakdown.Unavailable): TotalMonthly leaves
	// them out, so it is a lower bound when this is above 0.
	UnpricedCount int `json:"unpriced_count,omitempty"`

	// Recommendations is the full, uncapped FinOps recommendation list of
	// this run (the same list PotentialSavings is totalled from), so a
	// reader such as the organization report can list the biggest savings
	// across stacks without re-running them.
	Recommendations []SavedRecommendation `json:"recommendations,omitempty"`
}

// SchemaVersionDetail is the first snapshot schema that records
// UnpricedCount and Recommendations.
const SchemaVersionDetail = 2

// HasDetail reports whether s recorded UnpricedCount and Recommendations
// (an older snapshot leaves both unknown, not zero).
func (s Snapshot) HasDetail() bool { return s.SchemaVersion >= SchemaVersionDetail }

// SavedRecommendation is one finops.Recommendation as stored in a snapshot:
// the human-facing fields only (the machine-actionable Fix and the internal
// grouping keys are not needed to read a saved run back).
type SavedRecommendation struct {
	Resource         string  `json:"resource"`
	Message          string  `json:"message"`
	EstimatedSavings float64 `json:"estimated_savings"`
	// ResourceCount is how many resources EstimatedSavings is the sum of,
	// when more than one (see finops.Recommendation.Parts).
	ResourceCount int    `json:"resource_count,omitempty"`
	Severity      string `json:"severity,omitempty"`
	Category      string `json:"category,omitempty"`
}

// BuildSnapshot assembles a Snapshot from one analysis run's results. recs
// should be the full, uncapped recommendation list (as returned by
// finops.GenerateFinOpsRecommendations), not a display Selection — both the
// stored counts/savings and the computed Score would otherwise be skewed by
// the CLI's display cap. catalogLastUpdated is the price catalog's own
// metadata.LastUpdated at save time (see cost.LoadMetadata) — pass "" if
// unavailable, which Compare treats as "unknown" rather than guessing.
func BuildSnapshot(name, sourcePath string, infra model.Infrastructure, breakdown cost.Breakdown, recs []finops.Recommendation, violations []policy.Violation, catalogLastUpdated string) Snapshot {
	snap := Snapshot{
		Name:                strings.TrimSpace(name),
		SavedAt:             time.Now(),
		SourcePath:          sourcePath,
		Region:              infra.Region,
		Provider:            infra.Provider,
		TotalMonthly:        breakdown.Monthly,
		ByType:              map[string]float64{},
		ByModule:            map[string]float64{},
		PotentialSavings:    finops.TotalEstimatedSavings(recs),
		RecommendationCount: len(recs),
		PolicyViolations:    len(violations),
		CatalogLastUpdated:  strings.TrimSpace(catalogLastUpdated),
		SchemaVersion:       SchemaVersionDetail,
	}

	walkBreakdown(breakdown.Children, &snap)
	disambiguateDuplicatePaths(snap.Resources)

	for _, r := range recs {
		count := 0
		if n := r.ResourceCount(); n > 1 {
			count = n
		}
		snap.Recommendations = append(snap.Recommendations, SavedRecommendation{
			Resource:         r.Resource,
			Message:          r.Message,
			EstimatedSavings: r.EstimatedSavings,
			ResourceCount:    count,
			Severity:         r.Severity,
			Category:         r.Category,
		})
	}

	sc := score.Compute(recs, violations, snap.ResourceCount)
	snap.ScoreNumeric = sc.Numeric
	snap.ScoreGrade = sc.Grade

	return snap
}

// walkBreakdown flattens every node of the cost tree into the snapshot.
// Each Breakdown node's own Monthly is independent of its children's (see
// cost.Calculator.estimateResource/sumBreakdown: a node's Monthly is just
// its own resource's cost, children are summed separately at the root), so
// every node — branch or leaf — contributes its own line here with no
// double counting.
func walkBreakdown(nodes []cost.Breakdown, snap *Snapshot) {
	for _, node := range nodes {
		r := node.Resource
		t := strings.ToLower(r.Type)

		snap.ResourceCount++
		if node.Unavailable {
			snap.UnpricedCount++
		}
		snap.ByType[t] += node.Monthly

		moduleKey := modulePathOf(r)
		if moduleKey != "" {
			snap.ByModule[moduleKey] += node.Monthly
		}

		snap.Resources = append(snap.Resources, ResourceCost{
			Path:                       resourcePath(r),
			Type:                       t,
			Monthly:                    node.Monthly,
			InstanceType:               r.InstanceType,
			SizeGB:                     r.SizeGB,
			MonthlyUsageQuantity:       r.MonthlyUsageQuantity,
			LambdaAvgDurationMs:        r.LambdaAvgDurationMs,
			MonthlyUsageQuantityStdDev: r.MonthlyUsageQuantityStdDev,
			Tags:                       r.Tags,
		})

		walkBreakdown(node.Children, snap)
	}
}

func modulePathOf(r model.Resource) string {
	switch {
	case r.StackPath != "" && r.ModulePath != "":
		return r.StackPath + "/" + r.ModulePath
	case r.StackPath != "":
		return r.StackPath
	default:
		return r.ModulePath
	}
}

// resourcePath builds a best-effort stable identifier for matching the same
// resource across two snapshots: module/stack path plus its own label
// (falling back to its type when unnamed, mirroring the label fallback used
// elsewhere in the tool, e.g. pkg/finops's baseLabel).
//
// Deliberately doesn't account for count/for_each here: a Terraform
// count/for_each resource's model.Resource.Name has already had its
// "[0]"/"[1]" index suffix stripped by the time it reaches this tool's own
// model (see pkg/parser's stripTerraformIndex), so every instance in the
// same block produces the SAME label and therefore the same Path from this
// function alone — see disambiguateDuplicatePaths, which fixes that up
// afterward across a whole snapshot rather than here per-resource (this
// function has no visibility into siblings, which disambiguation needs).
func resourcePath(r model.Resource) string {
	label := strings.TrimSpace(r.Name)
	if label == "" {
		label = strings.ToLower(r.Type)
	}
	prefix := modulePathOf(r)
	if prefix == "" {
		return label
	}
	return prefix + "/" + label
}

// disambiguateDuplicatePaths appends "#N" (1-based, in the same tree-walk
// encounter order BuildSnapshot's walkBreakdown already produced) to every
// ResourceCost sharing a Path with at least one sibling — the count/
// for_each case resourcePath's own doc comment describes. Deliberately only
// touches paths that actually collide: a snapshot with no duplicate-named
// resources produces byte-identical Paths to before this existed, so
// existing saved snapshots stay comparable against freshly-built ones in
// the overwhelmingly common case.
//
// Before this existed, diffResources' Path-keyed map silently kept only the
// LAST resource in each colliding group (Go's plain "last write wins" map
// assignment) — so a two-instance count block where only instance #1
// changed cost could report nothing changed at all, or misattribute the
// change to the wrong instance, while the snapshot's aggregate ByType/
// ByModule totals (computed with +=, unaffected by Path collisions) stayed
// correct. That silent mismatch between "the totals looked right" and "the
// per-resource breakdown was wrong" is exactly why this was easy to miss.
//
// One-time transition note: comparing a snapshot saved before this fix
// against one saved after it will show every previously-colliding resource
// as both Removed (the old, undisambiguated Path) and Added (the new
// "#N" Path) — an unavoidable consequence of the old format genuinely not
// recording which specific instance was which. Only affects resources that
// shared a name within the same snapshot; everything else compares exactly
// as before.
func disambiguateDuplicatePaths(resources []ResourceCost) {
	counts := make(map[string]int, len(resources))
	for _, r := range resources {
		counts[r.Path]++
	}
	seen := make(map[string]int, len(resources))
	for i, r := range resources {
		if counts[r.Path] < 2 {
			continue
		}
		seen[r.Path]++
		resources[i].Path = fmt.Sprintf("%s#%d", r.Path, seen[r.Path])
	}
}
