// Package finops turns a parsed infrastructure into a short list of concrete
// cost-optimization suggestions ("FinOps recommendations").
//
// Design note: by default, CloudCostTree prices infrastructure from
// *declared* configuration (a Terraform plan/state or this tool's own
// YAML/JSON schema), not from runtime telemetry. That means every rule in
// rules.go's costRules/governanceRules can only reason about what's
// actually declared — instance types, provisioned IOPS, allocated storage,
// backup retention, declared NAT data transfer, etc. — never guessed from
// usage this tool doesn't have.
//
// Recommendations based on real CloudWatch/Spot telemetry from the user's
// own AWS account are an explicit opt-in (--with-usage) provided by the
// linked edition (see pkg/edition), built on this package's exported kit
// (kit.go). The *default* (no flag) analysis path never reads an account,
// so every rule above keeps behaving exactly as this doc comment already
// describes.
//
// Every recommendation that claims a dollar amount computes it by re-pricing
// the resource against the same PriceCatalog used for the real cost tree
// (see repriceMonthly in rules.go), so the numbers shown are as accurate as
// the catalog itself — never a flat guessed percentage.
//
// Recommendations are split into two categories (see SelectForDisplay): cost
// recommendations quantify real savings and are always shown first, ranked
// by impact; governance recommendations (naming, tags) carry no dollar
// figure and are noise when there's nothing real to save, so they're shown
// only when there IS no real saving (condensed into a short nudge) or when
// the caller opts in via includeGovernance (the CLI's --include-governance).
//
// Not implemented even with --with-usage (no usage telemetry this tool has
// any way to fetch, live or otherwise):
//   - EBS/RDS storage rightsizing from actual disk usage
//   - Default-named VPC/security-group flags beyond the generic-name check
//     already covered by ruleDefaultNamedResource
//
// Lambda memory over-provisioning IS implemented (ruleLambdaOverProvisionedMemory
// in rules.go) despite CloudWatch Metrics having no "MemoryUtilization"
// metric for Lambda: the real data source is CloudWatch Logs Insights
// against every invocation's own "REPORT" log line (see
// usage.FetchLambdaMemoryUsage/usage.MemoryStats), not GetMetricData.
package finops

import (
	"fmt"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/priceoverrides"
)

// Recommendation is a single actionable FinOps suggestion.
type Recommendation struct {
	Resource         string  // human-readable resource identifier, e.g. "database_extra [RDS io1]"
	Message          string  // what to change and why, phrased for a single resource
	EstimatedSavings float64 // USD/month; 0 for informational (non-costed) recommendations
	Severity         string  // "high", "medium", "low", or "info" for $0 recommendations
	Category         string  // CategoryCost or CategoryGovernance; set by generate(), never by the rule itself
	// Topic groups governance recommendations for condenseGovernance's
	// count-aware phrasing (see governanceGroupPhrasing) — for
	// CategoryCost recommendations (always shown individually, never
	// condensed) it's used only by ruleReservedCapacityCandidate (see
	// topicReservedCandidate).
	Topic string
	// Fix is the machine-actionable form of this recommendation, when one
	// exists: the exact what-if target/flags (or a deletion) that produces
	// the same EstimatedSavings this recommendation already quotes. nil
	// when the recommendation can't be expressed as a single what-if change
	// (e.g. a Reserved Instance purchase, or a resource-type swap) — those
	// stay prose-only, exactly as every recommendation behaved before Fix
	// existed. See cmd/cloudcosttree's --optimize and pkg/tree.
	// BuildOptimizeChanges, the only consumers.
	Fix *Fix
	// Parts are the findings this line stands for, one per resource, when
	// there is more than one: findings that read the same (count instances,
	// the same resource in two stacks) are listed once (see Dedup), with
	// EstimatedSavings their sum. nil for a line about a single resource.
	// Read them with Each.
	Parts []Recommendation
	// ReservedGroupKey is {lowercased resource type, lowercased instance
	// type}, set only by ruleReservedCapacityCandidate (rules.go) — the
	// same (type, instanceType) grouping key
	// GenerateReservedCoverageRecommendations (reserved_coverage.go) uses
	// internally to group resources sharing one RI pool. It exists purely
	// so cmd/cloudcosttree's computeFinOpsSelection can suppress a
	// ruleReservedCapacityCandidate finding once --with-usage's real RI
	// coverage data has already answered the same question more
	// accurately for that group — ruleReservedCapacityCandidate always
	// assumes zero RI coverage (it has no usage data to know better), so
	// without this the two would double-count the same resource's savings
	// whenever both fire. Zero value ([2]string{}) means "not an RI
	// candidate rec," never a real ("", "") group.
	ReservedGroupKey [2]string
	// BasisKey and BasisMonthly name the resource EstimatedSavings is a
	// share of and that resource's own monthly cost. Set by the generators
	// that work one resource at a time (generate, and --with-usage's
	// GenerateUsageRecommendations); empty/0 for findings not tied to one
	// resource's cost (e.g. an RI pool). TotalEstimatedSavings uses them so
	// two recommendations on the same resource (schedule it AND move it to
	// Graviton) don't each claim a share of the full price.
	BasisKey     string
	BasisMonthly float64
	// basisID tells apart two resources with the same BasisKey (the same
	// address in two stacks, the same name twice in a file). "" is BasisKey.
	basisID string
	// BasisGroup is {lowercased type, lowercased instance type} of the
	// resource (same shape as ReservedGroupKey), so a group-level Reserved
	// Instance finding can be shared across the resources it covers.
	BasisGroup [2]string
}

// Each is every finding r stands for, one per resource: r itself unless
// Dedup merged several.
func (r Recommendation) Each() []Recommendation {
	if len(r.Parts) == 0 {
		return []Recommendation{r}
	}
	return r.Parts
}

// ResourceCount is how many resources r stands for.
func (r Recommendation) ResourceCount() int { return max(1, len(r.Parts)) }

// Fixes is the fix of every resource r stands for.
func (r Recommendation) Fixes() []*Fix {
	var out []*Fix
	for _, p := range r.Each() {
		if p.Fix != nil {
			out = append(out, p.Fix)
		}
	}
	return out
}

// mergeParts is the one line that stands for parts, findings that read the
// same on different resources: their savings summed. The severity stays the
// one each has on its own, which is what the Cost Score counts.
func mergeParts(parts []Recommendation) Recommendation {
	r := parts[0]
	if len(parts) == 1 {
		return r
	}
	r.Parts = parts
	r.EstimatedSavings = 0
	for _, p := range parts {
		r.EstimatedSavings += p.EstimatedSavings
	}
	return r
}

// Dedup lists findings that read the same (Resource, Message) once, with
// the savings and the fix of each (see Recommendation.Parts). The
// --with-usage generator uses it too.
type Dedup struct {
	Recs  []Recommendation
	index map[string]int
}

// Add appends rec, or merges it into the finding already listed.
func (d *Dedup) Add(rec Recommendation) {
	key := strings.ToLower(rec.Resource) + "|" + rec.Message
	if i, ok := d.index[key]; ok {
		d.Recs[i] = mergeParts(append(d.Recs[i].Each(), rec))
		return
	}
	if d.index == nil {
		d.index = map[string]int{}
	}
	d.index[key] = len(d.Recs)
	d.Recs = append(d.Recs, rec)
}

// SetBasis records which resource rec's savings come out of (see
// Recommendation.BasisKey). Exported for the --with-usage generator.
func SetBasis(rec *Recommendation, rm ResourceMonthly) {
	r := rm.Resource
	rec.BasisKey = BasisKeyOf(r)
	rec.basisID = fmt.Sprintf("%s\x00%s\x00%d", r.StackPath, rec.BasisKey, rm.nth)
	rec.BasisMonthly = rm.Monthly
	rec.BasisGroup = [2]string{strings.ToLower(r.Type), strings.ToLower(r.InstanceType)}
}

// basis is the key of the one resource r's savings come out of.
func (r Recommendation) basis() string {
	if r.basisID != "" {
		return r.basisID
	}
	return r.BasisKey
}

// BasisKeyOf is the key Recommendation.BasisKey uses for r: its address
// when it has one, else its lowercased type and name.
func BasisKeyOf(r model.Resource) string {
	if r.Address != "" {
		return r.Address
	}
	return strings.ToLower(r.Type) + "/" + r.Name
}

// purchaseOptionTopics are different ways of paying for the same running
// capacity — stop it off-hours, run it on Spot, or commit to a Reserved
// Instance / Savings Plan. On one resource they are alternatives, never
// steps: the savings total keeps only the largest of them.
var purchaseOptionTopics = map[string]bool{
	TopicNonProdSchedule:     true,
	TopicSpotCandidate:       true,
	TopicReservedCandidate:   true,
	TopicReservedCoverageGap: true,
}

// Fix is a Recommendation's structured, machine-actionable change — the
// same target/attribute a human would type by hand as a --target/--scenario
// what-if flag, or a deletion for a confirmed-orphan finding.
type Fix struct {
	// Target is the what-if target string: the resource's Terraform
	// Address when one exists, falling back to its Name (see
	// scenarioTarget) — the same resolution order FindResourceByNameExact
	// already prefers.
	Target string
	// StackPath is the resource's Terragrunt unit / Atmos component, "" for
	// anything else: the same Address exists once per stack, so Target alone
	// doesn't say which one the fix is for.
	StackPath string
	// Flags are what-if flag -> new value pairs to apply to Target. Empty
	// when Remove is true.
	Flags map[string]string
	// Remove, when true, means the fix is "delete Target" (a confirmed
	// orphan under --with-usage), not a flag change.
	Remove bool
	// NeedsReview is true for a fix that changes something a human should
	// confirm first (CPU architecture, HA) even though the fix itself is
	// perfectly well-defined — --optimize never auto-applies these, but
	// still offers them (e.g. for the VS Code extension's checklist to
	// present unchecked).
	NeedsReview bool
}

// scenarioTarget is the what-if target string for r: its real Terraform
// Address when one exists (the same globally-unique, no-ambiguity target
// FindResourceByNameExact already prefers — see pkg/tree/whatif.go), falling
// back to its plain Name otherwise.
func scenarioTarget(r model.Resource) string {
	if addr := strings.TrimSpace(r.Address); addr != "" {
		return addr
	}
	return strings.TrimSpace(r.Name)
}

// Category buckets a Recommendation for the display policy in
// SelectForDisplay: CategoryCost recommendations quantify (or gesture at) a
// real dollar saving; CategoryGovernance ones are hygiene/ownership nudges
// (naming, tags) with no dollar figure attached.
const (
	CategoryCost       = "cost"
	CategoryGovernance = "governance"
)

// MaxDisplayed caps how many recommendations a report shows, per rule "top 15
// by impact" — the same ceiling on every plan (Free used to be trimmed
// further, to 3; it no longer is).
// SelectForDisplay applies this cap; GenerateFinOpsRecommendations itself
// returns the full, uncapped list so Total can still reflect every finding.
const MaxDisplayed = 15

// GenerateFinOpsRecommendations analyzes infra and returns every
// recommendation found (both categories, deduplicated), sorted by
// EstimatedSavings descending (ties broken by resource name for stable
// output). It loads its own price catalog the same way the rest of the tool
// does (region inferred from infra, falling back to the catalog's default
// region), so callers just need infra and the same pricesPath and
// priceOverridesPath ("" for list prices) they already pass to the estimate. Callers almost always want SelectForDisplay's
// output rather than this raw list directly — see its docs for the display
// policy (cost first, governance only conditionally).
func GenerateFinOpsRecommendations(infra model.Infrastructure, pricesPath, priceOverridesPath string) ([]Recommendation, error) {
	defaultRegion := inferRegion(infra)
	regionalCatalogs, err := cost.LoadPriceCatalogsForRegions(pricesPath, collectDistinctRegions(infra), defaultRegion)
	if err != nil {
		return nil, err
	}
	if err := priceoverrides.Apply(priceOverridesPath, regionalCatalogs); err != nil {
		return nil, err
	}
	calc := cost.NewCalculatorWithRegions(regionalCatalogs[defaultRegion], regionalCatalogs)
	return generate(infra, calc), nil
}

// GenerateFinOpsRecommendationsWithCatalog is the same analysis, for callers
// that already built a *cost.Calculator (avoids reading and parsing the
// price file a second time) — every resource is priced against its own
// declared Region via calc.CatalogFor, exactly as the real cost tree is
// (see cost.Calculator.Estimate), not a single catalog for the whole
// infrastructure regardless of where each resource actually runs.
func GenerateFinOpsRecommendationsWithCatalog(infra model.Infrastructure, calc *cost.Calculator) []Recommendation {
	return generate(infra, calc)
}

// collectDistinctRegions walks infra (including nested Children) and
// returns every distinct, non-empty declared Region — the same
// multi-region discovery cmd/cloudcosttree.collectDistinctResourceRegions
// does for the main cost tree, duplicated here since that helper is
// unexported in package main.
func collectDistinctRegions(infra model.Infrastructure) []string {
	seen := map[string]bool{}
	var regions []string
	var walk func(resource model.Resource)
	walk = func(resource model.Resource) {
		if region := strings.ToLower(strings.TrimSpace(resource.Region)); region != "" && !seen[region] {
			seen[region] = true
			regions = append(regions, region)
		}
		for _, child := range resource.Children {
			walk(child)
		}
	}
	for _, resource := range infra.Resources {
		walk(resource)
	}
	return regions
}

// generate runs every rule against every resource, tagging each result with
// the Category its registry (costRules vs governanceRules) belongs to —
// rules never set Category themselves, so a rule can't drift from its own
// bucket by mistake. Results are deduplicated by (Resource, Message): the
// same rule can otherwise fire more than once for what reads as the same
// finding (e.g. a Terraform count-expanded resource that also matches on a
// nested child), which showed up as literal duplicate lines in the report.
func generate(infra model.Infrastructure, calc *cost.Calculator) []Recommendation {
	resources := flattenWithCost(infra.Resources, calc)

	var found Dedup
	collect := func(rules []resourceRule, category string) {
		for _, rm := range resources {
			for _, rule := range rules {
				rec := rule(rm, rm.Catalog)
				if rec == nil {
					continue
				}
				rec.Category = category
				SetBasis(rec, rm)
				found.Add(*rec)
			}
		}
	}
	collect(costRules, CategoryCost)
	costFound := len(found.Recs)
	collect(governanceRules, CategoryGovernance)
	recs := append(suppressConflictingReservedCandidates(found.Recs[:costFound:costFound]), found.Recs[costFound:]...)

	SortByImpact(recs)

	return recs
}

// suppressConflictingReservedCandidates drops a ruleReservedCapacityCandidate
// finding (Topic == TopicReservedCandidate) for any resource that ALSO has a
// TopicNonProdSchedule or TopicMultiAZCandidate finding — three independent
// rules can otherwise fire on the very same resource with mutually
// incompatible premises: ruleReservedCapacityCandidate assumes a genuinely
// steady-state, 24/7 workload worth a 1-year commitment, while
// ruleNonProdAlwaysOn has just flagged that same resource as probably NOT
// meant to run 24/7 at all, and ruleRDSMultiAZ's Single-AZ suggestion would
// change the very rate the RI figure was priced against. Applying all of
// them together isn't just redundant, the RI one is close to bad advice —
// you don't buy a 1-year Reserved Instance for a box you're about to
// schedule off nights and weekends. Simply summing all three into Total (as
// used to happen) overstated what's actually achievable.
//
// Matches purely by the Resource label string: ruleReservedCapacityCandidate,
// ruleNonProdAlwaysOn, and ruleRDSMultiAZ all build it identically
// (fmt.Sprintf("%s [%s]", baseLabel(r), strings.ToUpper(t))), so the same
// underlying resource always produces the same label across all three.
// ruleNonProdAlwaysOn/ruleRDSMultiAZ's own findings are kept — only the RI
// suggestion is redundant/misleading here, not the other two.
func suppressConflictingReservedCandidates(recs []Recommendation) []Recommendation {
	conflicted := make(map[string]bool, len(recs))
	for _, r := range recs {
		if r.Topic == TopicNonProdSchedule || r.Topic == TopicMultiAZCandidate {
			conflicted[strings.ToLower(r.Resource)] = true
		}
	}
	if len(conflicted) == 0 {
		return recs
	}
	out := make([]Recommendation, 0, len(recs))
	for _, r := range recs {
		if r.Topic == TopicReservedCandidate && conflicted[strings.ToLower(r.Resource)] {
			continue
		}
		out = append(out, r)
	}
	return out
}

// TotalEstimatedSavings is what applying every recommendation passed in
// would save together, per month. Each recommendation's EstimatedSavings is
// figured against its resource's full current price, so on one resource
// they overlap: scheduling a box off-hours and moving it to Graviton each
// quote a share of the 24/7 x86 price, and adding them claims savings on
// hours the box no longer runs. So, per resource (BasisKey; a line that
// stands for several resources counts on each one):
//   - alternatives that set the same attribute (two different
//     instance_type swaps) can't both apply: only the largest counts;
//   - the rest compose as fractions of the resource's cost,
//     1 − Π(1 − savings_i / cost), never more than the cost itself.
//
// Recommendations with no basis (no resource cost to compose against) are
// added as they are. The per-recommendation figures are never changed.
func TotalEstimatedSavings(lines []Recommendation) float64 {
	var recs []Recommendation
	for _, l := range lines {
		recs = append(recs, l.Each()...)
	}
	total := 0.0
	groups := map[string][]Recommendation{}
	var order []string
	// Members of each instance group (type + instance type) that have a
	// basis: a group-level Reserved Instance finding is shared across them.
	members := map[[2]string][]Recommendation{}
	seenMember := map[string]bool{}
	for _, r := range recs {
		if r.BasisKey != "" && r.BasisMonthly > 0 && r.BasisGroup != ([2]string{}) && !seenMember[r.basis()] {
			seenMember[r.basis()] = true
			members[r.BasisGroup] = append(members[r.BasisGroup], r)
		}
	}
	var expanded []Recommendation
	for _, r := range recs {
		m := members[r.ReservedGroupKey]
		if r.BasisKey != "" || r.ReservedGroupKey == ([2]string{}) || len(m) == 0 || r.EstimatedSavings <= 0 {
			expanded = append(expanded, r)
			continue
		}
		share := r.EstimatedSavings / float64(len(m))
		for _, mem := range m {
			part := r
			part.BasisKey, part.basisID, part.BasisMonthly, part.BasisGroup = mem.BasisKey, mem.basisID, mem.BasisMonthly, mem.BasisGroup
			part.EstimatedSavings = share
			expanded = append(expanded, part)
		}
	}
	for _, r := range expanded {
		if r.BasisKey == "" || r.BasisMonthly <= 0 || r.EstimatedSavings <= 0 {
			total += r.EstimatedSavings
			continue
		}
		key := r.basis()
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], r)
	}
	for _, key := range order {
		total += combinedResourceSavings(groups[key])
	}
	return total
}

// SumEstimatedSavings is the plain sum of every recommendation's figure —
// what TotalEstimatedSavings would be if none of them overlapped.
func SumEstimatedSavings(recs []Recommendation) float64 {
	total := 0.0
	for _, r := range recs {
		total += r.EstimatedSavings
	}
	return total
}

// combinedResourceSavings combines the recommendations on ONE resource (all
// with the same BasisKey and a positive BasisMonthly) — see
// TotalEstimatedSavings.
func combinedResourceSavings(recs []Recommendation) float64 {
	base := recs[0].BasisMonthly
	// Keep only the largest of any recommendations that set the same
	// attribute: they are alternatives, not steps.
	kept := make([]Recommendation, 0, len(recs))
	bestByAttr := map[string]int{} // attribute -> index in kept
	for _, r := range recs {
		attrs := fixAttributes(r)
		clash := -1
		for _, a := range attrs {
			if i, ok := bestByAttr[a]; ok {
				clash = i
				break
			}
		}
		if clash < 0 {
			for _, a := range attrs {
				bestByAttr[a] = len(kept)
			}
			kept = append(kept, r)
			continue
		}
		if r.EstimatedSavings > kept[clash].EstimatedSavings {
			kept[clash] = r
			for _, a := range attrs {
				bestByAttr[a] = clash
			}
		}
	}
	remaining := 1.0
	for _, r := range kept {
		share := r.EstimatedSavings / base
		if share > 1 {
			share = 1
		}
		remaining *= 1 - share
	}
	return base * (1 - remaining)
}

// fixAttributes is the set of attributes r's Fix changes ("remove" for a
// deletion), plus "purchase-option" for the ways of paying for the same
// capacity (see purchaseOptionTopics); nil when neither applies.
func fixAttributes(r Recommendation) []string {
	var extra []string
	if purchaseOptionTopics[r.Topic] {
		extra = []string{"purchase-option"}
	}
	if r.Fix == nil {
		return extra
	}
	if extra != nil {
		return append(fixAttributesOf(r.Fix), extra...)
	}
	return fixAttributesOf(r.Fix)
}

func fixAttributesOf(f *Fix) []string {
	r := Recommendation{Fix: f}
	if r.Fix.Remove {
		return []string{"remove"}
	}
	attrs := make([]string, 0, len(r.Fix.Flags))
	for flag := range r.Fix.Flags {
		attrs = append(attrs, strings.ToLower(flag))
	}
	sort.Strings(attrs)
	return attrs
}

// Selection is the ready-to-render result of applying CloudCostTree's FinOps
// display policy to a raw recommendation list — see SelectForDisplay.
type Selection struct {
	// Entries is the display-ready list, already capped at MaxDisplayed, in
	// priority order. Empty when Fallback is true.
	Entries []Recommendation
	// Total is the header's dollar figure: the sum of every cost-category
	// recommendation found (not just the ones in Entries), so it can be
	// larger than the sum of the visible entries. Always the cost bucket
	// only — governance recommendations never contribute a number here.
	Total float64
	// Fallback is true when no cost-category recommendation exists at all
	// (not merely when their dollar total is $0 — see SelectForDisplay).
	// When true, Entries/Total are zero-valued and GovernanceNudge carries
	// the "nothing major, but here's a hygiene nudge" content instead.
	Fallback bool
	// GovernanceNudge is set only when Fallback is true: one condensed line
	// per distinct governance finding (see condenseGovernance), grouping
	// every resource that triggered the same rule instead of listing each
	// one — the whole point of the fallback path is to NOT drown a "nothing
	// to save" report in per-resource noise.
	GovernanceNudge []string
	// MonthlyTotal is the whole-infrastructure monthly estimate Total is a
	// share of — set by the caller (it's the same figure the cost tree's
	// own total shows), 0 when unknown. Lets the renderer/export say "the
	// $X of addressable savings is Y% of the $Z estimate" instead of a bare
	// dollar figure with no sense of scale.
	MonthlyTotal float64
	// Combined is true when Total is less than the plain sum of the cost
	// recommendations because some of them overlap on the same resource
	// (see TotalEstimatedSavings) — renderers say so, so the header doesn't
	// look like an arithmetic mistake next to the lines below it.
	Combined bool
	// All is every recommendation SelectForDisplay was given (cost and
	// governance, uncapped, in the order given), and IncludeGovernance the
	// flag it was called with: what SplitSelection needs to select each
	// part of the list again under the same display policy.
	All               []Recommendation
	IncludeGovernance bool
}

// SplitSelection splits sel's recommendations in two with inChange (in a
// diff: the ones on resources the change adds or modifies, and the rest of
// the infrastructure) and applies the display policy to each part on its
// own, so each part has its own cap, Total and overlap note. A line that
// stands for several resources is split too, when only some of them are in
// the change. MonthlyTotal
// is left at 0 on both: it is the whole infrastructure's estimate, not
// either part's.
func SplitSelection(sel Selection, inChange func(Recommendation) bool) (change, rest Selection) {
	var in, out []Recommendation
	split := false
	for _, r := range sel.All {
		var inParts, outParts []Recommendation
		for _, p := range r.Each() {
			if inChange(p) {
				inParts = append(inParts, p)
			} else {
				outParts = append(outParts, p)
			}
		}
		if len(inParts) > 0 {
			in = append(in, mergeParts(inParts))
		}
		if len(outParts) > 0 {
			out = append(out, mergeParts(outParts))
		}
		split = split || (len(inParts) > 0 && len(outParts) > 0)
	}
	if split { // each half saves less than the whole line it was ranked by
		SortByImpact(in)
		SortByImpact(out)
	}
	return SelectForDisplay(in, sel.IncludeGovernance), SelectForDisplay(out, sel.IncludeGovernance)
}

// Uncapped is the list Entries was cut from: every recommendation the
// display policy lets through, in the same order. --optimize applies from it,
// so a safe fix isn't lost for ranking below MaxDisplayed.
func (s Selection) Uncapped() []Recommendation {
	if s.Fallback {
		return nil
	}
	var costRecs, governanceRecs []Recommendation
	for _, r := range s.All {
		if r.Category != CategoryGovernance {
			costRecs = append(costRecs, r)
		} else if s.IncludeGovernance {
			governanceRecs = append(governanceRecs, r)
		}
	}
	return append(costRecs, governanceRecs...)
}

// CostCount is how many cost-category recommendations sel was selected
// from, before the MaxDisplayed cap.
func (s Selection) CostCount() int {
	n := 0
	for _, r := range s.All {
		if r.Category != CategoryGovernance {
			n++
		}
	}
	return n
}

// AddressableSharePercent is Total as a percentage of MonthlyTotal, clamped
// to [0, 100]. 0 when either figure is missing — callers treat that as
// "don't show a share".
func (s Selection) AddressableSharePercent() float64 {
	if s.MonthlyTotal <= 0 || s.Total <= 0 {
		return 0
	}
	pct := s.Total / s.MonthlyTotal * 100
	if pct > 100 {
		return 100
	}
	return pct
}

// SortByImpact orders recs by EstimatedSavings, highest first (ties broken
// by resource name), in place: the "ranked by impact" order every report
// shows. Callers that change a recommendation's EstimatedSavings after
// generation (a license tier redacting a figure, --with-usage appending
// live findings) must call it again before SelectForDisplay, which keeps
// the order it's given and caps at MaxDisplayed.
func SortByImpact(recs []Recommendation) {
	sort.SliceStable(recs, func(i, j int) bool {
		if recs[i].EstimatedSavings != recs[j].EstimatedSavings {
			return recs[i].EstimatedSavings > recs[j].EstimatedSavings
		}
		return strings.ToLower(recs[i].Resource) < strings.ToLower(recs[j].Resource)
	})
}

// SelectForDisplay applies CloudCostTree's FinOps priority policy to recs (as
// returned by GenerateFinOpsRecommendations):
//
//   - Cost-category recommendations always come first, ranked by impact.
//   - If there IS at least one cost-category recommendation — even a $0 one,
//     like ruleEC2FleetWithoutASG's elasticity nudge, or a Free-tier-redacted
//     Reserved Instance/Graviton candidate whose real dollar figure is
//     hidden but whose existence is still the actionable finding — those
//     recommendations are shown (capped at MaxDisplayed); governance-category
//     ones are appended after them — filling any remaining slots — only when
//     includeGovernance is true (the --include-governance flag). Otherwise
//     the report stays focused on what actually saves money. Total is the
//     dollar sum across every cost recommendation (0 when every one of them
//     is a $0/redacted finding), not a display gate — a $0 Total no longer
//     means "nothing to show", only "nothing quantified".
//   - Only when NO cost-category recommendation exists at all (every rule
//     found nothing) does the cost bucket fall back to GovernanceNudge, so
//     the report neither goes silent nor lists a dozen near-identical
//     low-value findings in place of a real (even if unquantified) one.
func SelectForDisplay(recs []Recommendation, includeGovernance bool) Selection {
	var costRecs, governanceRecs []Recommendation
	for _, r := range recs {
		if r.Category == CategoryGovernance {
			governanceRecs = append(governanceRecs, r)
			continue
		}
		costRecs = append(costRecs, r)
	}

	if len(costRecs) == 0 {
		return Selection{Fallback: true, GovernanceNudge: condenseGovernance(governanceRecs), All: recs, IncludeGovernance: includeGovernance}
	}
	total := TotalEstimatedSavings(costRecs)
	combined := SumEstimatedSavings(costRecs)-total >= 0.005

	entries := costRecs
	if includeGovernance {
		entries = append(append([]Recommendation{}, costRecs...), governanceRecs...)
	}
	if len(entries) > MaxDisplayed {
		entries = entries[:MaxDisplayed]
	}
	return Selection{Entries: entries, Total: total, Combined: combined, All: recs, IncludeGovernance: includeGovernance}
}

// governanceGroupPhrasing renders one condensed line per governance Topic,
// given how many resources triggered it — short by design, since this is the
// "nothing major to save, just a nudge" fallback and shouldn't read like a
// per-resource report. Falls back to a generic phrasing for any future
// governance rule that doesn't register its own entry here.
var governanceGroupPhrasing = map[string]func(count int) string{
	topicMissingTags: func(count int) string {
		if count == 1 {
			return i18n.N("Add tags to 1 resource (Environment, Owner, Team, CostCenter)")
		}
		return i18n.N("Add tags to %d resources (Environment, Owner, Team, CostCenter)", count)
	},
	topicDefaultNaming: func(count int) string {
		if count == 1 {
			return i18n.N("Rename 1 default-named resource (default_network_acl, default_security_group, etc.)")
		}
		return i18n.N("Rename %d default-named resources (default_network_acl, default_security_group, etc.)", count)
	},
	topicS3NoLifecycle: func(count int) string {
		if count == 1 {
			return i18n.N("Add a lifecycle/storage-class transition rule to 1 S3 bucket")
		}
		return i18n.N("Add a lifecycle/storage-class transition rule to %d S3 buckets", count)
	},
	topicLogsNoRetention: func(count int) string {
		if count == 1 {
			return i18n.N("Set retention_in_days on 1 CloudWatch log group (unbounded retention grows storage cost forever)")
		}
		return i18n.N("Set retention_in_days on %d CloudWatch log groups (unbounded retention grows storage cost forever)", count)
	},
}

// condenseGovernance groups recommendations by Topic into one short summary
// line per distinct issue (see governanceGroupPhrasing) — so a config with a
// dozen unnamed resources produces one nudge per issue instead of a dozen
// bullets.
func condenseGovernance(recs []Recommendation) []string {
	if len(recs) == 0 {
		return nil
	}

	order := make([]string, 0, len(recs))
	counts := make(map[string]int, len(recs))
	for _, r := range recs {
		if _, ok := counts[r.Topic]; !ok {
			order = append(order, r.Topic)
		}
		counts[r.Topic]++
	}

	lines := make([]string, 0, len(order))
	for _, topic := range order {
		count := counts[topic]
		phrase, ok := governanceGroupPhrasing[topic]
		if !ok {
			// Unregistered topic (a new governance rule that forgot to add
			// a phrasing entry above): fall back to its own per-resource
			// Message rather than dropping the finding silently.
			for _, r := range recs {
				if r.Topic == topic {
					if count == 1 {
						lines = append(lines, i18n.N("%s (1 resource)", r.Message))
					} else {
						lines = append(lines, i18n.N("%s (%d resources)", r.Message, count))
					}
					break
				}
			}
			continue
		}
		lines = append(lines, phrase(count))
	}
	return lines
}

// inferRegion mirrors tree.inferRegion/main.inferInfrastructureRegion: prefer
// the infra-level region, falling back to the first resource that declares
// one. Kept as its own small copy (rather than an exported dependency on
// pkg/tree or cmd/cloudcosttree) to avoid a package cycle — pkg/tree already
// imports pkg/finops to render its output.
func inferRegion(infra model.Infrastructure) string {
	if r := strings.TrimSpace(infra.Region); r != "" {
		return strings.ToLower(r)
	}
	for _, resource := range infra.Resources {
		if r := inferRegionFromResource(resource); r != "" {
			return r
		}
	}
	return ""
}

func inferRegionFromResource(resource model.Resource) string {
	if r := strings.TrimSpace(resource.Region); r != "" {
		return strings.ToLower(r)
	}
	for _, child := range resource.Children {
		if r := inferRegionFromResource(child); r != "" {
			return r
		}
	}
	return ""
}
