package finops

import (
	"fmt"
	"math"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/resourcespec"
)

// Thresholds used by the rules below. Kept as named constants (rather than
// inline literals) so tuning a rule doesn't require re-reading its logic.
const (
	// gp3BaselineIOPS is the IOPS gp3 includes at no extra charge; io1/io2
	// volumes provisioned above this are candidates for a gp3 switch.
	gp3BaselineIOPS = 3000
	// natLowTrafficGB is the low-traffic threshold: a NAT Gateway moving
	// less than this per month rarely justifies its fixed hourly cost over
	// a NAT instance.
	natLowTrafficGB = 15
	// rdsBackupRetentionDaysCap is the retention this rule suggests falling
	// back to when a resource declares a longer one.
	rdsBackupRetentionDaysCap = 30
	// dynamoHighCapacityUnits is the combined RCU+WCU (table plus every
	// GSI's own provisioned capacity) above which a provisioned table is
	// flagged as an on-demand candidate.
	dynamoHighCapacityUnits = 50
	// natInstanceType is the cheapest general-purpose instance used as the
	// NAT-instance cost comparison point.
	natInstanceType = "t3.micro"
	// reservedCandidateMonthlyThreshold is the monthly cost above which a
	// steady-state (no autoscaling, default 24/7 hours) EC2/RDS resource is
	// flagged as a Savings Plan / Reserved Instance candidate.
	reservedCandidateMonthlyThreshold = 100.0
	// nonProdBusinessHoursPerMonth is the reduced-hours assumption
	// ruleNonProdAlwaysOn reprices against: ~40hr/week x ~4.33 weeks/month,
	// i.e. stopped nights and weekends. A documented default, same posture
	// as this project's other assumed-volume defaults (--usage's documented
	// 1,000,000 requests/month, etc.) — a real scheduler's actual uptime
	// will differ, this is just the baseline the $ estimate is anchored to.
	nonProdBusinessHoursPerMonth = 173.0
)

// Governance recommendation topics — see Recommendation.Topic and
// governanceGroupPhrasing in finops.go.
const (
	topicMissingTags     = "missing_tags"
	topicDefaultNaming   = "default_naming"
	topicS3NoLifecycle   = "s3_no_lifecycle"
	topicLogsNoRetention = "logs_no_retention"
)

// TopicReservedCandidate tags ruleReservedCapacityCandidate's output — cost
// category (unlike the two governance topics above), exported so callers
// can recognize it (e.g. the CLI's suppressRedundantReservedCandidates).
const TopicReservedCandidate = "reserved_capacity_candidate"

// TopicGravitonCandidate tags ruleGravitonMigration's output. Unlike
// TopicReservedCandidate it isn't license-gated: the real $/mo figure shows
// on every plan (it's a same-pricing-model on-demand comparison).
const TopicGravitonCandidate = "graviton_candidate"

// TopicLambdaGravitonCandidate tags ruleLambdaGravitonMigration's output —
// ungated like TopicGravitonCandidate, kept as its own constant (not reusing TopicGravitonCandidate) since it's a
// distinct resource kind (Lambda's arm64 vs. EC2/RDS/RDS Cluster's Graviton
// instance families) with its own license-gate entry if one is ever added.
const TopicLambdaGravitonCandidate = "lambda_graviton_candidate"

// TopicNonProdSchedule tags ruleNonProdAlwaysOn's output, and
// TopicMultiAZCandidate tags ruleRDSMultiAZ's — both exported purely so
// generate() (finops.go) can find and suppress a same-resource
// TopicReservedCandidate finding: a 1-year Reserved Instance commitment is
// bad advice for a resource ANOTHER rule has already flagged as probably
// not steady-state 24/7 (non-prod, likely to get scheduled off) or whose
// base rate the RI figure was priced against is itself about to change
// (Multi-AZ toggled off) — see generate()'s suppressConflictingReservedCandidates.
const TopicNonProdSchedule = "non_prod_schedule"

// TopicSpotCandidate marks --with-usage's "run this on Spot" finding. Like
// the schedule and the Reserved Instance / Savings Plan findings, it is a way
// of PAYING for the same instance (see purchaseOptionTopics), so the savings
// total never stacks it with those.
const TopicSpotCandidate = "spot_candidate"
const TopicMultiAZCandidate = "multi_az_candidate"

// TopicLambdaFunctionURLCandidate tags
// ruleLambdaFunctionURLInsteadOfAPIGateway's output.
const TopicLambdaFunctionURLCandidate = "lambda_function_url_candidate"

// resourceMonthly pairs a resource with its current monthly cost, computed
// once via monthlyCost so every rule reuses the same number instead of
// re-deriving it. Catalog is that same resource's own region's catalog (see
// flattenWithCost) — rules must reprice off Catalog, not some other shared
// catalog, or a multi-region infrastructure gets every recommendation's
// dollar figure priced against the wrong region for any resource outside
// the default one (the exact bug class pkg/cost.Calculator.catalogFor
// exists to prevent for the main cost tree).
type resourceMonthly struct {
	Resource model.Resource
	Monthly  float64
	Catalog  *cost.PriceCatalog
	// nth is how many resources with the same stack and BasisKeyOf come
	// before this one: 0 unless a name repeats.
	nth int
}

// resourceRule inspects one resource (with its current monthly cost) and
// optionally returns a recommendation. Adding a new rule is just adding a
// function with this signature to costRules or governanceRules below —
// nothing else in the package needs to change. Rules never set
// Recommendation.Category themselves; generate() stamps it based on which
// registry the rule belongs to, so a rule can't drift from its own bucket.
type resourceRule func(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation

// costRules are the "does this actually save money" rules: every one either
// computes a real dollar delta via repriceMonthly, or (ruleEC2FleetWithoutASG)
// is a $0 elasticity nudge that's still cost-relevant enough to rank
// alongside them rather than with pure governance hygiene.
var costRules = []resourceRule{
	ruleProvisionedIOPSToGP3,
	ruleGP2ToGP3,
	ruleOldGenerationInstance,
	ruleGravitonMigration,
	ruleLambdaGravitonMigration,
	ruleLambdaFunctionURLInsteadOfAPIGateway,
	ruleRDSMultiAZ,
	ruleRDSBackupRetention,
	ruleNATGatewayLowTraffic,
	ruleDynamoProvisionedHighCapacity,
	ruleEC2FleetWithoutASG,
	ruleReservedCapacityCandidate,
	ruleNonProdAlwaysOn,
	ruleEKSAutoModeUncostedCompute,
	ruleEKSExtendedSupport,
	ruleGuardDutyProtectionPlanUncosted,
}

// governanceRules flag hygiene/ownership gaps with no dollar figure attached
// (naming, the tags this tool can't directly see). See SelectForDisplay in
// finops.go for when these are actually shown.
var governanceRules = []resourceRule{
	ruleDefaultNamedResource,
	ruleMissingTags,
	ruleS3NoLifecyclePolicy,
	ruleCloudWatchLogsNoRetention,
}

// flattenWithCost walks the resource tree (including nested Children) and
// computes each node's own monthly cost, independent of any parent/child
// rollup — the same math cost.Calculator uses, just without building a full
// Breakdown tree, since rules only need each resource in isolation.
func flattenWithCost(resources []model.Resource, calc *cost.Calculator) []resourceMonthly {
	var out []resourceMonthly
	seen := map[[2]string]int{}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for _, r := range rs {
			catalog := calc.CatalogFor(r)
			key := [2]string{r.StackPath, BasisKeyOf(r)}
			out = append(out, resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog), Catalog: catalog, nth: seen[key]})
			seen[key]++
			walk(r.Children)
		}
	}
	walk(resources)
	return out
}

func monthlyCost(r model.Resource, catalog *cost.PriceCatalog) float64 {
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		return 0
	}
	return catalog.MonthlyFromHourly(r, hourly)
}

func monthlyHours(r model.Resource) float64 {
	if r.HoursPerMonth > 0 {
		return r.HoursPerMonth
	}
	return float64(cost.HoursPerMonth)
}

// repriceMonthly re-prices a copy of r after applying mutate, returning the
// new monthly cost. Used to turn "switch X to Y" recommendations into a real
// dollar delta instead of a guessed percentage: every savings figure in this
// package is (current monthly) - (repriceMonthly result).
func repriceMonthly(r model.Resource, mutate func(*model.Resource), catalog *cost.PriceCatalog) (float64, bool) {
	modified := r
	mutate(&modified)
	hourly, err := catalog.HourlyRate(modified)
	if err != nil {
		return 0, false
	}
	return catalog.MonthlyFromHourly(modified, hourly), true
}

// singleFlagFix builds a *Fix for a one-attribute repriced change, validated
// against resourcespec the same way pkg/tree/whatif.go's own
// checkFlagCompatibility validates an explicit --target: a flag absent from
// resourcespec.Registry entirely (TypesFor returns nil, e.g.
// "hours-per-month", which applies to any resource type) is unrestricted;
// a flag that IS registered but doesn't list this resource type (e.g.
// "instance-class" for "ebs") means this resource genuinely can't take this
// fix, so Fix stays nil — same as any other not-representable recommendation.
func singleFlagFix(r model.Resource, flag, value string) *Fix {
	if types := resourcespec.TypesFor(flag); types != nil && !resourcespec.HasType(flag, strings.ToLower(r.Type)) {
		return nil
	}
	return &Fix{Target: scenarioTarget(r), StackPath: r.StackPath, Flags: map[string]string{flag: value}}
}

// volumeTypeFlagFor picks the what-if flag key for a VolumeType change,
// which differs by resource kind even though ruleGP2ToGP3/
// ruleProvisionedIOPSToGP3 mutate the same model.Resource field across all of
// them.
func volumeTypeFlagFor(resourceType string) string {
	if resourceType == "ebs" {
		return "volume-type"
	}
	return "storage-type"
}

// instanceFlagFor picks the what-if flag key for an InstanceType change,
// which differs by resource kind even though ruleOldGenerationInstance/
// ruleGravitonMigration mutate the same model.Resource field across all of
// them: the one whose resourcespec entry lists the type ("instance-type"
// for EC2 and the node/broker types of OpenSearch, Redshift, MSK, ...),
// else "instance-class". singleFlagFix's resourcespec.HasType check is what
// actually rejects a type neither applies to.
func instanceFlagFor(resourceType string) string {
	if resourcespec.HasType("instance-type", resourceType) {
		return "instance-type"
	}
	return "instance-class"
}

func severityFor(savings float64) string {
	switch {
	case savings <= 0:
		return "info"
	case savings >= 50:
		return "high"
	case savings >= 15:
		return "medium"
	default:
		return "low"
	}
}

// baseLabel is the resource's own name, falling back to a type-derived name
// when Name is empty (mirrors the tree package's own fallback so labels look
// consistent across the report).
func baseLabel(r model.Resource) string {
	name := strings.TrimSpace(r.Name)
	if name == "" {
		name = strings.ReplaceAll(strings.ToLower(r.Type), "_", " ")
	}
	if r.Count > 1 {
		name = fmt.Sprintf("%s ×%d", name, r.Count)
	}
	return name
}

// IsGenericName reports whether a resource was left with no meaningful name
// (empty, or equal to its own type) — the only "was this resource properly
// identified" signal available without a Tags field. Exported so
// pkg/policy's condition language can expose it as the "is_generic_name"
// fact (see facts.go), letting a Roots guardrail block on it instead of it
// only ever being this package's own informational nudge
// (ruleDefaultNamedResource below).
func IsGenericName(r model.Resource) bool {
	name := strings.TrimSpace(r.Name)
	if name == "" {
		return true
	}
	t := strings.TrimPrefix(strings.ToLower(r.Type), "aws_")
	return strings.EqualFold(name, r.Type) || strings.EqualFold(name, t) || strings.HasPrefix(name, "this[")
}

// isDefaultResourceType reports whether resourceType is one of Terraform's
// implicit "default_*" resources (aws_default_security_group,
// aws_default_vpc, aws_default_route_table, aws_default_network_acl, ...).
// AWS creates these automatically per-VPC; leaving them unmanaged is the
// "default naming" governance gap, and the resource TYPE itself is the
// signal — no name heuristic needed.
func isDefaultResourceType(resourceType string) bool {
	t := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(resourceType)), "aws_")
	return strings.HasPrefix(t, "default_")
}

// What gp3 can be provisioned to on EBS, from AWS's EBS User Guide ("General
// Purpose SSD volumes").
const (
	ebsGP3MaxIOPS           = 80000
	ebsGP3MaxThroughput     = 2000 // MiB/s
	gp3MaxIOPSPerGiB        = 500  // on RDS too
	gp3MaxThroughputPerIOPS = 0.25 // MiB/s
)

// provisionedIOPSThroughput is the most an io1/io2 EBS volume with these IOPS
// delivers, in MiB/s, from AWS's EBS User Guide ("Provisioned IOPS SSD
// volumes"). io1: 500 from 2,000 to 32,000 IOPS, then 16 KiB per IOPS. io2
// Block Express: 0.256 MiB/s per IOPS up to 4,000. Only for more than
// gp3BaselineIOPS.
func provisionedIOPSThroughput(volumeType string, iops int) float64 {
	if volumeType == "io2" {
		return min(0.256*float64(iops), 4000)
	}
	return min(max(500, math.Ceil(float64(iops)*16/1024)), 1000)
}

// ruleProvisionedIOPSToGP3 re-prices io1/io2 storage with more IOPS than gp3
// includes as gp3 with the same IOPS, and offers it only where gp3 can be
// provisioned to them. On EBS the throughput is provisioned and paid for too.
//
// Only io1 on EBS is safe to apply on its own: gp3 matches its IOPS,
// throughput and durability. io2 is more durable, has lower latency and can
// exceed gp3's throughput. On RDS the throughput isn't in the saving, because
// how much an io1/io2 database reaches depends on how RDS stripes it.
func ruleProvisionedIOPSToGP3(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	t := strings.ToLower(r.Type)
	if t != "ebs" && t != "rds" && t != "rds_cluster" {
		return nil
	}
	volType := strings.ToLower(strings.TrimSpace(r.VolumeType))
	if volType != "io1" && volType != "io2" {
		return nil
	}
	if r.IOPS <= gp3BaselineIOPS {
		return nil
	}
	if r.SizeGB > 0 && r.IOPS > gp3MaxIOPSPerGiB*r.SizeGB {
		return nil
	}

	kind := "EBS"
	fix := singleFlagFix(r, volumeTypeFlagFor(t), "gp3")
	var throughput float64
	var message []string
	if t == "ebs" {
		if r.IOPS > ebsGP3MaxIOPS {
			return nil
		}
		reaches := provisionedIOPSThroughput(volType, r.IOPS)
		throughput = min(reaches, math.Floor(gp3MaxThroughputPerIOPS*float64(r.IOPS)), ebsGP3MaxThroughput)
		message = append(message, i18n.N("Switch to gp3 with the same %d IOPS and %g MiB/s.", r.IOPS, throughput))
		if volType == "io1" {
			message = append(message, i18n.N("That's what io1 reaches with these IOPS, and gp3 charges less for it."))
		} else {
			if reaches > ebsGP3MaxThroughput {
				message = append(message, i18n.N("gp3 charges less, but io2 is more durable (99.999%% against 99.8-99.9%%) and has lower latency, and reaches %.0f MiB/s with these IOPS.", reaches))
			} else {
				message = append(message, i18n.N("gp3 charges less, but io2 is more durable (99.999%% against 99.8-99.9%%) and has lower latency."))
			}
			message = append(message, i18n.N("Confirm the volume doesn't need that first."))
		}
		if fix != nil {
			fix.Flags["throughput"] = fmt.Sprintf("%g", throughput)
			fix.NeedsReview = volType == "io2"
		}
	} else {
		kind = strings.ToUpper(t)
		included, includedThroughput, maxIOPS := cost.RDSGP3Limits(r.Engine, r.SizeGB)
		if r.IOPS > maxIOPS {
			return nil
		}
		message = append(message, i18n.N("Switch to gp3, which includes %d IOPS and %g MiB/s here and charges less for more IOPS.", included, includedThroughput))
		if r.IOPS < included {
			message = append(message, i18n.N("Drop the %d IOPS setting: gp3 doesn't accept less than it includes.", r.IOPS))
		}
		if volType == "io2" {
			message = append(message, i18n.N("io2 can reach more throughput, and provisioning it on gp3 isn't in this saving; io2 also has lower latency."))
		} else {
			message = append(message, i18n.N("io1 can reach more throughput, and provisioning it on gp3 isn't in this saving."))
		}
		message = append(message, i18n.N("Confirm what the database needs first."))
		if fix != nil {
			fix.NeedsReview = true
		}
	}

	gp3Monthly, ok := repriceMonthly(r, func(m *model.Resource) {
		m.VolumeType = "gp3"
		if throughput > 0 {
			m.Throughput = throughput
		}
	}, catalog)
	if !ok {
		return nil
	}
	savings := rm.Monthly - gp3Monthly
	if savings <= 0 {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [%s %s]", baseLabel(r), kind, strings.ToUpper(volType)),
		Message:          i18n.Join(message, " "),
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
		Fix:              fix,
	}
}

// gp2Performance is the most a gp2 volume of this size delivers, as far as it
// exceeds what gp3 includes (3000 IOPS, 125 MiB/s): 0 where gp3 already
// matches it. From AWS's EBS User Guide ("General Purpose SSD volumes"): 3
// IOPS per GiB up to 16,000, with bursts to 3000 below that; 128 MiB/s up to
// 170 GiB and 250 above, as a burst until 334 GiB. The 3 MiB/s between 128 and
// 125 don't count.
func gp2Performance(sizeGB int) (iops int, throughput float64) {
	if n := min(3*sizeGB, 16000); n > gp3BaselineIOPS {
		iops = n
	}
	if sizeGB > 170 {
		throughput = 250
	}
	return iops, throughput
}

// ruleGP2ToGP3 flags plain gp2 EBS/RDS storage volumes and re-prices them as
// gp3, the single most common real-world AWS FinOps win for EC2 EBS: gp3 is
// billed at a lower per-GB rate than gp2 there. A larger gp2 volume is faster
// than what gp3 includes, so an EBS fix provisions the difference and the
// saving is what is left after paying for it. Where that leaves none, the
// plain switch is offered for review instead: it is cheaper, and slower.
// RDS's own real per-GB storage rate (see
// pkg/pricing.rdsStoragePerGBMonthPrices' doc comment) genuinely prices gp2
// and gp3 identically, confirmed against the real bulk offer file -- so this
// naturally produces no recommendation for "rds"/"rds_cluster" (savings <= 0
// below), even though the function still checks those types for the rare
// case AWS ever prices them apart again.
func ruleGP2ToGP3(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	t := strings.ToLower(r.Type)
	if t != "ebs" && t != "rds" && t != "rds_cluster" {
		return nil
	}
	if strings.ToLower(strings.TrimSpace(r.VolumeType)) != "gp2" {
		return nil
	}

	savingsWith := func(iops int, throughput float64) float64 {
		monthly, ok := repriceMonthly(r, func(m *model.Resource) {
			m.VolumeType = "gp3"
			if iops > 0 {
				m.IOPS = iops
			}
			if throughput > 0 {
				m.Throughput = throughput
			}
		}, catalog)
		if !ok {
			return 0
		}
		return rm.Monthly - monthly
	}

	message := i18n.N("Switch to gp3. It's cheaper per GB than gp2 and already includes 3000 IOPS / 125MB/s throughput at no extra cost.")
	fix := singleFlagFix(r, volumeTypeFlagFor(t), "gp3")
	var iops int
	var throughput float64
	if t == "ebs" {
		iops, throughput = gp2Performance(r.SizeGB)
	}
	savings := savingsWith(iops, throughput)
	if throughput > 0 { // every size with more IOPS has more throughput too
		faster := fmt.Sprintf("%g MiB/s", throughput)
		if iops > 0 {
			faster = i18n.N("%d IOPS and %s", iops, faster)
		}
		if savings > 0 {
			message = i18n.N("Switch to gp3 with %s, what gp2 reaches at this size. gp3 is cheaper per GB but includes only 3000 IOPS and 125 MiB/s; the saving already counts paying for the rest.", faster)
			if fix != nil {
				fix.Flags["throughput"] = fmt.Sprintf("%g", throughput)
				if iops > 0 {
					fix.Flags["iops"] = fmt.Sprintf("%d", iops)
				}
			}
		} else {
			savings = savingsWith(0, 0)
			message = i18n.N("gp3 is cheaper per GB but includes only 3000 IOPS and 125 MiB/s, and gp2 reaches %s at this size: keeping that costs more than the switch saves. Confirm the volume doesn't need it first.", faster)
			if fix != nil {
				fix.NeedsReview = true
			}
		}
	}
	if savings <= 0 {
		return nil
	}

	kind := "EBS"
	if t != "ebs" {
		kind = strings.ToUpper(t)
	}
	return &Recommendation{
		Resource:         fmt.Sprintf("%s [%s GP2]", baseLabel(r), kind),
		Message:          message,
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
		Fix:              fix,
	}
}

// oldGenToNewGen maps a previous-generation instance family to its current
// generation, same size class, general-purpose/compute/memory-optimized
// line for line (t2->t3, m4->m5, c4->c5, r4->r5, and the once-more-removed
// m3/c3/r3). Current-gen instances are both cheaper and faster per vCPU, so
// this is a pure win re-priced exactly via repriceMonthly — no usage data
// needed since it's a straight family swap at the same declared size.
var oldGenToNewGen = map[string]string{
	"t2": "t3",
	"m4": "m5",
	"c4": "c5",
	"r4": "r5",
	"m3": "m5",
	"c3": "c5",
	"r3": "r5",
}

// ruleOldGenerationInstance flags previous-generation instance types/classes
// across every resource kind that shares model.Resource.InstanceType (ec2,
// rds, rds_cluster, elasticache, ...). The family is parsed generically by
// splitting on "." and taking the second-to-last segment, so it matches
// "t2.micro" (EC2), "db.t2.medium" (RDS) and "cache.t2.micro" (ElastiCache)
// alike without needing a resource-type-specific prefix table.
func ruleOldGenerationInstance(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	newType, _, newFamily, ok := mapInstanceGenerationForType(r.Type, r.InstanceType)
	if !ok {
		return nil
	}

	newMonthly, priced := repriceMonthly(r, func(m *model.Resource) { m.InstanceType = newType }, catalog)
	if !priced {
		return nil
	}
	savings := rm.Monthly - newMonthly
	if savings <= 0 {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [%s]", baseLabel(r), strings.ToUpper(r.Type)),
		Message:          i18n.N("%s is an older instance family. Switching to the newer %s (%s) is cheaper at the same size.", r.InstanceType, newType, newFamily),
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
		Fix:              singleFlagFix(r, instanceFlagFor(strings.ToLower(r.Type)), newType),
	}
}

// mapInstanceFamily parses an instance type/class string (optionally
// prefixed, e.g. "db." or "cache.") and looks its family up in table,
// returning the replacement instance type/class when found. Shared by
// mapInstanceGeneration (oldGenToNewGen) and ruleGravitonMigration
// (x86ToGraviton) so both family-swap rules parse "t2.micro"/
// "db.t2.medium"/"cache.t2.micro" the same way.
func mapInstanceFamily(instanceType string, table map[string]string) (newType, oldFamily, newFamily string, ok bool) {
	parts := strings.Split(strings.TrimSpace(instanceType), ".")
	if len(parts) < 2 {
		return "", "", "", false
	}
	familyIdx := len(parts) - 2
	family := strings.ToLower(parts[familyIdx])
	newFam, known := table[family]
	if !known {
		return "", "", "", false
	}
	parts[familyIdx] = newFam
	return strings.Join(parts, "."), family, newFam, true
}

// mapInstanceGeneration parses an instance type/class string (optionally
// prefixed, e.g. "db." or "cache.") and returns the current-generation
// equivalent when the family is a known previous-generation one.
func mapInstanceGeneration(instanceType string) (newType, oldFamily, newFamily string, ok bool) {
	return mapInstanceFamily(instanceType, oldGenToNewGen)
}

// openSearchInstanceSuffix is the trailing segment every OpenSearch/
// Elasticsearch instance type carries ("m5.large.search"). mapInstanceFamily
// splits on "." and treats the second-to-last segment as the family, which
// for OpenSearch is the *size* ("large") — so the suffix has to come off
// before the family swap and go back on after.
const openSearchInstanceSuffix = ".search"

// mapInstanceGenerationForType is mapInstanceGeneration with the OpenSearch
// ".search"-suffix handling folded in, keyed off the resource type so a
// stray ".search" on some other type is never special-cased. Every prefixed
// class ("db."/"cache.") and plain "family.size" type (EC2, Redshift
// node_type) already parses correctly through the plain path.
func mapInstanceGenerationForType(resourceType, instanceType string) (newType, oldFamily, newFamily string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(resourceType)) {
	case "opensearch_domain", "opensearch_domain_master", "opensearch_domain_warm":
		if !strings.HasSuffix(strings.ToLower(instanceType), openSearchInstanceSuffix) {
			return "", "", "", false
		}
		core := instanceType[:len(instanceType)-len(openSearchInstanceSuffix)]
		nt, of, nf, k := mapInstanceGeneration(core)
		if !k {
			return "", "", "", false
		}
		return nt + openSearchInstanceSuffix, of, nf, true
	default:
		return mapInstanceGeneration(instanceType)
	}
}

// x86ToGraviton maps a current-generation x86 EC2/RDS instance family to its
// Graviton (ARM64) equivalent. Deliberately scoped to the "clean" Intel
// families with confirmed catalog coverage at every size (not the *a/AMD or
// *n/network-optimized variants, and not newer families like m7g/c7g that
// aren't verified present across data/prices.json's full size ladder yet).
var x86ToGraviton = map[string]string{
	"t3": "t4g",
	"m5": "m6g",
	"c5": "c6g",
	"r5": "r6g",
}

// ruleGravitonMigration flags EC2/RDS/RDS Cluster resources on a
// current-generation x86 family with a known Graviton (ARM64) equivalent,
// re-priced via repriceMonthly for an exact dollar delta — the same
// mechanics as ruleOldGenerationInstance. Unlike that rule, this is NOT
// unconditionally a pure win: Graviton is a different CPU architecture, so
// the message discloses the real tradeoff (AMI/container base image,
// compiled dependencies, some third-party binaries/kernel modules don't
// support ARM64) instead of framing it as a free repricing, the same
// "confirm X before switching" posture ruleRDSMultiAZ/
// ruleNATGatewayLowTraffic already use for their own tradeoffs.
//
// elasticache_cluster is included too (real-per-node-type priced, see
// pkg/pricing/service_misc.go's elastiCacheNodeEngineHourlyPrices): its
// InstanceType is a composed "cache.<family>.<size>_<engine>" string, but
// mapInstanceFamily splits on "." and swaps the second-to-last segment, so
// the "_<engine>" suffix rides along on the last segment untouched and the
// re-priced lookup still hits. The ElastiCache branch gets a softer
// message (managed engine, brief failover — not an architecture port); its
// Fix carries the BARE node type (the "_<engine>" suffix stripped), which
// is what the "instance-class" what-if flag / the aws_elasticache_cluster /
// aws_elasticache_replication_group "node_type" HCL attribute expects.
//
// Previous-generation x86 families (t2, m4, c4, ...) aren't chained
// directly to Graviton here — ruleOldGenerationInstance already flags them
// for a same-architecture swap; a user who applies that recommendation and
// re-runs analyze then sees this rule fire on the resulting current-gen
// type, one recommendation at a time.
func ruleGravitonMigration(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	t := strings.ToLower(r.Type)
	if t != "ec2" && t != "rds" && t != "rds_cluster" && t != "elasticache_cluster" {
		return nil
	}

	// elasticache_cluster's InstanceType is the composed
	// "cache.<family>.<size>_<engine>" key (see HourlyRate's
	// "elasticache_cluster" case). mapInstanceFamily splits on "." and
	// swaps parts[len-2], so the "_<engine>" suffix rides along on the
	// last segment untouched ("cache.r5.large_redis" -> "cache.r6g.large_redis")
	// and the re-priced lookup in elastiCacheNodeEngineHourly still hits.
	newType, _, newFamily, ok := mapInstanceFamily(r.InstanceType, x86ToGraviton)
	if !ok {
		return nil
	}
	if t == "ec2" && !catalog.GravitonOSPriced(r, newType) {
		// Windows doesn't run on Graviton, and an OS the catalog has no
		// real rate for on the new type would be repriced from a flat
		// multiplier: no recommendation rather than a made-up saving.
		return nil
	}

	newMonthly, priced := repriceMonthly(r, func(m *model.Resource) { m.InstanceType = newType }, catalog)
	if !priced {
		return nil
	}
	savings := rm.Monthly - newMonthly
	if savings <= 0 {
		return nil
	}

	var message string
	fixValue := newType
	if t == "elasticache_cluster" {
		// ElastiCache runs the engine binary itself (Redis/Valkey/Memcached),
		// so a node_type change to a Graviton family is a managed migration
		// with only a brief failover — much lower risk than EC2/RDS Graviton
		// (no AMI, no customer-compiled code). The what-if flag / HCL
		// attribute (node_type) is the BARE node type, not the composed
		// "cache.<fam>.<size>_<engine>" key the model carries.
		nodeType := strings.SplitN(r.InstanceType, "_", 2)[0]
		newNodeType := strings.SplitN(newType, "_", 2)[0]
		fixValue = newNodeType
		message = i18n.N("%s is an x86 node type. %s (AWS Graviton/ARM64) is cheaper for the same size and memory — ElastiCache manages the engine, so this is a node_type change with a brief failover, not an architecture port.", nodeType, newNodeType)
	} else {
		message = i18n.N("%s runs on x86. %s (%s, AWS Graviton/ARM64) is cheaper at the same size — confirm your AMI/container images and any compiled dependencies actually support ARM64 before switching; this is an architecture change, not just a family swap.", r.InstanceType, newType, newFamily)
	}

	fix := singleFlagFix(r, instanceFlagFor(t), fixValue)
	if fix != nil {
		// Graviton is a CPU architecture change, not just a cheaper family
		// swap (unlike ruleOldGenerationInstance above) — never auto-applied
		// by --optimize, only offered for explicit review.
		fix.NeedsReview = true
	}
	return &Recommendation{
		Resource:         fmt.Sprintf("%s [%s]", baseLabel(r), strings.ToUpper(t)),
		Message:          message,
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
		Topic:            TopicGravitonCandidate,
		Fix:              fix,
	}
}

// ruleLambdaGravitonMigration flags an x86_64 lambda_function for a switch
// to arm64 (Graviton), re-priced via repriceMonthly for an exact dollar
// delta — the Lambda-specific sibling of ruleGravitonMigration above, using
// the same "confirm before switching" posture rather than framing this as a
// free repricing: arm64 is a real CPU architecture change, and while AWS
// natively supports arm64 for every packaged/container/zip runtime, a
// function's own compiled dependencies (native npm/pip extensions, custom
// runtime layers) may not have an arm64 build. Distinct from
// ruleLambdaOverProvisionedMemory (which resizes memory_size within the
// same architecture): this rule only fires on architecture, independent of
// whatever memory_size is configured.
//
// Silent when the catalog has no confirmed real arm64 rate for this region
// yet (repriceMonthly falls back to the x86_64 rate, producing savings <=
// 0) — same never-guess posture as every other rule in this file.
func ruleLambdaGravitonMigration(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.ToLower(r.Type) != "lambda_function" {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(r.LambdaArchitecture), "arm64") {
		return nil
	}

	newMonthly, priced := repriceMonthly(r, func(m *model.Resource) { m.LambdaArchitecture = "arm64" }, catalog)
	if !priced {
		return nil
	}
	savings := rm.Monthly - newMonthly
	if savings <= 0 {
		return nil
	}

	fix := singleFlagFix(r, "lambda-architecture", "arm64")
	if fix != nil {
		// Architecture change, not a free repricing — never auto-applied by
		// --optimize, only offered for explicit review, same posture as
		// ruleGravitonMigration's fix.NeedsReview above.
		fix.NeedsReview = true
	}
	return &Recommendation{
		Resource:         fmt.Sprintf("%s [Lambda]", baseLabel(r)),
		Message:          i18n.N("Runs on x86_64. arm64 (AWS Graviton) is cheaper at the same memory_size — confirm the runtime and any compiled/native dependencies (custom layers, native npm/pip extensions) actually support arm64 before switching; this is an architecture change, not just a cheaper setting."),
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
		Topic:            TopicLambdaGravitonCandidate,
		Fix:              fix,
	}
}

// ruleLambdaFunctionURLInsteadOfAPIGateway flags an "api_gateway" resource
// whose entire real API Gateway per-request charge could be eliminated by
// switching to a Lambda Function URL (aws_lambda_function_url — AWS's own
// direct, unauthenticated-or-IAM HTTPS invoke endpoint for a single Lambda,
// with no charge of its own) instead of routing through API Gateway.
//
// Only fires when Resource.APIGatewayLambdaProxySimpleTarget is set — a
// per-input-format (Terraform/CloudFormation/Pulumi — see
// pkg/parser's apiGatewayLambdaProxyTargets/cfnAPIGatewayLambdaProxyTargets/
// pulumiAPIGatewayLambdaProxyTargets), positively-confirmed-only signal
// that this API is a pure, single-purpose Lambda pass-through: exactly one
// Lambda backend, wired up with a real aws_lambda_permission, using only
// simple AWS_PROXY integrations, with no custom authorizer/non-NONE method
// auth found on it and no usage plan/custom domain/WAF found anywhere in
// the infrastructure (see that field's doc comment on model.Resource for
// the full, disclosed list of what's checked and what's coarser than
// per-API-precise). This rule itself does no cross-resource work at all —
// by the time a rule runs, that correlation already happened once at parse
// time, the same "confirm positively, never guess" discipline every other
// rule in this file follows, just computed earlier in the pipeline because
// it genuinely needs to see the whole declared infrastructure at once
// instead of one resource in isolation.
//
// The full rm.Monthly figure is the real savings: Function URL has no
// AWS charge of its own, so eliminating this API Gateway removes its per-
// request cost entirely rather than reducing it. No Fix is offered —
// "replace an API Gateway with a Function URL" isn't a single what-if flag
// this tool's scenario model can represent (it's removing one resource and
// adding an unrelated one, not repricing an existing attribute), so this
// stays a manual recommendation like ruleEC2FleetWithoutASG's elasticity
// nudge.
func ruleLambdaFunctionURLInsteadOfAPIGateway(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.ToLower(r.Type) != "api_gateway" || r.APIGatewayLambdaProxySimpleTarget == "" {
		return nil
	}
	if rm.Monthly <= 0 {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [API Gateway]", baseLabel(r)),
		Message:          i18n.N("Fronts exactly one Lambda function (%s) as a simple pass-through, with no custom authorizer, non-default method/route authorization, usage plan, custom domain, or WAF association found — a Lambda Function URL gives that same function a direct HTTPS endpoint at no charge, eliminating this API Gateway's real per-request cost entirely. Only replace it if you don't actually need API Gateway's request transformation, custom domain, or throttling features; a Function URL supports IAM or no auth, not a custom/Cognito authorizer.", r.APIGatewayLambdaProxySimpleTarget),
		EstimatedSavings: rm.Monthly,
		Severity:         severityFor(rm.Monthly),
		Topic:            TopicLambdaFunctionURLCandidate,
	}
}

// ruleReservedCapacityCandidate flags steady-state, high-cost EC2/RDS
// resources (no Auto Scaling, running the default 24/7 hours) as Reserved
// Instance candidates. When the catalog has a real 1yr-no-upfront reserved
// rate for this resource's instance type/class (see
// cost.PriceCatalog.ReservedSavingsHourly), this reports the actual dollar delta. Otherwise
// (a rare/new instance type the catalog hasn't priced yet) it falls back to
// the original unquantified nudge rather than guessing — the package's rule
// is to never fake a dollar figure. Savings Plans aren't priced here: AWS
// has no public per-instance-type Savings Plan rate list to query —
// verified against the live Price List API (DescribeServices/GetProducts
// return no Savings-Plans service code) and the public bulk offer index,
// not just assumed. Savings Plan rates are only ever exposed per-account
// via Cost Explorer's usage-derived recommendations, a different data
// source this no-AWS-account-needed pricing model can't incorporate. So
// the message mentions both but only Reserved Instance is ever quantified.
// reservedCandidateTypes are the resource types ruleReservedCapacityCandidate
// evaluates — the same set GenerateReservedCoverageRecommendations groups by
// and cost.PriceCatalog.ReservedSavingsHourly can price, so the
// declared-side candidate nudge and the --with-usage coverage-gap figure
// stay symmetric. rds_cluster_instance (Aurora's real per-node resource --
// its sibling rds_cluster carries no compute cost of its own, see
// pkg/cost/prices.go) is included so Aurora isn't silently skipped;
// elasticache_cluster / redshift / opensearch_domain* were EC2/RDS-only
// before — a $3k/mo Redshift cluster running 24/7 never even got the
// nudge, let alone the real Reserved Node figure ReservedSavingsHourly
// already knew how to compute.
var reservedCandidateTypes = map[string]bool{
	"ec2":                      true,
	"rds":                      true,
	"rds_cluster":              true,
	"rds_cluster_instance":     true,
	"elasticache_cluster":      true,
	"redshift":                 true,
	"opensearch_domain":        true,
	"opensearch_domain_master": true,
	"opensearch_domain_warm":   true,
	"memorydb_cluster":         true,
}

// reservationNounFor is the AWS purchase term for resource type t, matching
// GenerateReservedCoverageRecommendations' own wording.
func reservationNounFor(t string) string {
	switch t {
	case "elasticache_cluster":
		return i18n.N("Reserved Cache Node")
	case "redshift", "memorydb_cluster":
		return i18n.N("Reserved Node")
	default:
		return i18n.N("Reserved Instance")
	}
}

// isAutoScaled reports whether r's capacity is elastic (an Auto Scaling
// group or node group), which is what every steady-state gate in this
// package means by "no autoscaling". AutoScalingMin/Max alone miss a group
// declared with an explicit desired capacity: the parser records that as
// Count, so r.AutoScaled is checked too.
func isAutoScaled(r model.Resource) bool {
	return r.AutoScaled || r.AutoScalingMin > 0 || r.AutoScalingMax > 0
}

func ruleReservedCapacityCandidate(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	t := strings.ToLower(r.Type)
	if !reservedCandidateTypes[t] {
		return nil
	}
	if isAutoScaled(r) {
		return nil
	}
	if r.HoursPerMonth > 0 && r.HoursPerMonth != float64(cost.HoursPerMonth) {
		return nil
	}
	if rm.Monthly < reservedCandidateMonthlyThreshold {
		return nil
	}

	label := fmt.Sprintf("%s [%s]", baseLabel(r), strings.ToUpper(t))
	noun := reservationNounFor(t)
	groupKey := [2]string{t, strings.ToLower(r.InstanceType)}
	if savingsHourly, ok := catalog.ReservedSavingsHourly(r); ok && savingsHourly > 0 {
		savings := savingsHourly * monthlyHours(r)
		return &Recommendation{
			Resource:         label,
			Message:          i18n.N("Runs 24/7 with no autoscaling. A 1-year, no-upfront %s covers the same capacity at a lower rate; confirm the workload is genuinely steady-state before committing to a term.", noun),
			EstimatedSavings: savings,
			Severity:         severityFor(savings),
			Topic:            TopicReservedCandidate,
			ReservedGroupKey: groupKey,
		}
	}

	return &Recommendation{
		Resource:         label,
		Message:          i18n.N("Runs 24/7 with no autoscaling and a significant monthly cost. A Savings Plan or %s likely reduces this if the workload is genuinely steady-state.", noun),
		EstimatedSavings: 0,
		Severity:         "info",
		Topic:            TopicReservedCandidate,
		ReservedGroupKey: groupKey,
	}
}

// nonProdEnvironmentKeywords are the environment names ruleNonProdAlwaysOn
// treats as "not production" — checked against a tag value exactly, or
// against a whole token of the resource's Name (see isNonProdEnvironment).
var nonProdEnvironmentKeywords = map[string]bool{
	"dev":         true,
	"development": true,
	"staging":     true,
	"stage":       true,
	"test":        true,
	"qa":          true,
	"sandbox":     true,
	"sbx":         true,
	"nonprod":     true,
	"non-prod":    true,
}

// isNonProdEnvironment reports whether r looks like a non-production
// resource, checked two ways: an Environment-ish tag (checked as a whole
// value, since tag values are already discrete strings, not free text), or
// a whole token of the resource's Name split on "-"/"_"/"." — deliberately
// not a raw substring match, so a name like "latest-app" (contains "test"
// as a substring, not as a token) or "underdevelopment-svc" doesn't false-
// positive. There's no dedicated environment field on model.Resource, so
// this is the best signal available from declared config alone.
func isNonProdEnvironment(r model.Resource) bool {
	for _, key := range []string{"Environment", "environment", "Env", "env"} {
		if v, ok := r.Tags[key]; ok && nonProdEnvironmentKeywords[strings.ToLower(strings.TrimSpace(v))] {
			return true
		}
	}

	name := strings.ToLower(strings.TrimSpace(r.Name))
	for _, token := range strings.FieldsFunc(name, func(c rune) bool {
		return c == '-' || c == '_' || c == '.'
	}) {
		if nonProdEnvironmentKeywords[token] {
			return true
		}
	}
	return false
}

// ruleNonProdAlwaysOn flags a non-production EC2/RDS/RDS Cluster resource
// that's priced as if it runs 24/7 with no autoscaling — the classic "dev
// box left running nights and weekends" waste. Unlike the governance-only
// nudges below, this is a real dollar figure: repriceMonthly at
// nonProdBusinessHoursPerMonth reuses the exact same HoursPerMonth-aware
// math the --hours-per-month what-if flag already exercises, so this needs
// no new pricing plumbing. Reuses ruleReservedCapacityCandidate's
// steady-state gate (no autoscaling, still at the full default hours) —
// which also means a resource that's already had its hours reduced (already
// scheduled) is never re-flagged, for free. Shipped Free-tier: unlike the
// Reserved/Graviton rules, this depends on no new pricing data asset, just
// logic over data already in the catalog and the resource's own
// declaration.
func ruleNonProdAlwaysOn(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	t := strings.ToLower(r.Type)
	if t != "ec2" && t != "rds" && t != "rds_cluster" {
		return nil
	}
	if isAutoScaled(r) {
		return nil
	}
	if r.HoursPerMonth > 0 && r.HoursPerMonth != float64(cost.HoursPerMonth) {
		return nil // already scheduled to run reduced hours
	}
	if !isNonProdEnvironment(r) {
		return nil
	}

	newMonthly, priced := repriceMonthly(r, func(m *model.Resource) { m.HoursPerMonth = nonProdBusinessHoursPerMonth }, catalog)
	if !priced {
		return nil
	}
	savings := rm.Monthly - newMonthly
	if savings <= 0 {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [%s]", baseLabel(r), strings.ToUpper(t)),
		Message:          i18n.N("Tagged/named as a non-production environment but priced as if it runs 24/7. If it only needs to run business hours (~40hr/week), scheduling it to stop nights and weekends (EventBridge + Lambda, AWS Instance Scheduler, or your CI/CD pipeline) can cut its compute cost by roughly 75%% (the storage is still billed). Verify no batch job or on-call workload actually needs continuous uptime first."),
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
		Fix:              singleFlagFix(r, "hours-per-month", fmt.Sprintf("%.0f", nonProdBusinessHoursPerMonth)),
		Topic:            TopicNonProdSchedule,
	}
}

// ruleRDSMultiAZ flags Multi-AZ RDS/RDS Cluster instances. Since this tool
// has no traffic/availability telemetry, the message asks the reader to
// confirm HA is actually required rather than asserting usage is low.
func ruleRDSMultiAZ(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	t := strings.ToLower(r.Type)
	if (t != "rds" && t != "rds_cluster") || !r.MultiAZ {
		return nil
	}

	singleAZMonthly, ok := repriceMonthly(r, func(m *model.Resource) { m.MultiAZ = false }, catalog)
	if !ok {
		return nil
	}
	savings := rm.Monthly - singleAZMonthly
	if savings <= 0 {
		return nil
	}

	fix := singleFlagFix(r, "no-multi-az", "true")
	if fix != nil {
		// Removing Multi-AZ trades away high availability — never
		// auto-applied by --optimize, only offered for explicit review.
		fix.NeedsReview = true
	}
	return &Recommendation{
		Resource:         fmt.Sprintf("%s [%s]", baseLabel(r), strings.ToUpper(t)),
		Message:          i18n.N("Multi-AZ is enabled and doubles the compute cost. Confirm this workload genuinely needs multi-AZ high availability; if not, Single-AZ reduces the cost."),
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
		Fix:              fix,
		Topic:            TopicMultiAZCandidate,
	}
}

// ruleRDSBackupRetention flags backup retention above 30 days. AWS bills
// automated-backup storage only for the portion above 100% of the DB's own
// storage (see pkg/cost.HourlyRate's rds backup block), so this only has a
// real delta to offer when a measured BackupStorage figure exceeds that free
// allocation — the retained incremental snapshots then scale roughly with the
// retention window, so capping the window scales that billable excess down
// proportionally. Without usage data there is no fabricated saving to claim.
func ruleRDSBackupRetention(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	t := strings.ToLower(r.Type)
	if (t != "rds" && t != "rds_cluster") || r.BackupDays <= rdsBackupRetentionDaysCap {
		return nil
	}

	freeGB := float64(r.SizeGB)
	if r.AuroraStorageGB > freeGB {
		freeGB = r.AuroraStorageGB
	}
	if r.BackupStorage <= freeGB {
		return nil
	}

	cappedMonthly, ok := repriceMonthly(r, func(m *model.Resource) {
		m.BackupStorage = freeGB + (r.BackupStorage-freeGB)*float64(rdsBackupRetentionDaysCap)/float64(r.BackupDays)
		m.BackupDays = rdsBackupRetentionDaysCap
	}, catalog)
	if !ok {
		return nil
	}
	savings := rm.Monthly - cappedMonthly
	if savings <= 0 {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [%s]", baseLabel(r), strings.ToUpper(t)),
		Message:          i18n.N("%d-day backup retention. Check whether that compliance/DR requirement is real; lowering it to %d days reduces backup storage.", r.BackupDays, rdsBackupRetentionDaysCap),
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
		Fix:              singleFlagFix(r, "rds-backup-retention", fmt.Sprintf("%d", rdsBackupRetentionDaysCap)),
	}
}

// ruleNATGatewayLowTraffic flags a NAT Gateway whose declared monthly data
// transfer is low, comparing its fixed hourly rate against a small EC2
// instance acting as a NAT instance (both priced from the same catalog, so
// the comparison is region-accurate). This only compares the fixed
// infrastructure cost — a NAT instance still incurs its own data-transfer and
// operational overhead (patching, no managed HA), which the message calls
// out instead of folding into the estimate.
func ruleNATGatewayLowTraffic(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.ToLower(r.Type) != "nat_gateway" {
		return nil
	}
	if r.NATDataGB <= 0 || r.NATDataGB >= natLowTrafficGB {
		return nil
	}

	natHourly, err := catalog.HourlyRate(model.Resource{Type: "nat_gateway"})
	if err != nil {
		return nil
	}
	instanceHourly, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: natInstanceType})
	if err != nil {
		return nil
	}
	// monthlyHours(r), not a hardcoded cost.HoursPerMonth: a NAT Gateway
	// with a real HoursPerMonth override (e.g. a dev environment scheduled
	// off nights/weekends) must have its savings scaled the same way its
	// own displayed monthly cost already is (rm.Monthly, via the identical
	// monthlyHours call in this file's monthlyCost) -- otherwise the
	// claimed savings can exceed the resource's own total monthly cost, a
	// real, confirmed bug: a NAT Gateway priced at $9/mo (200 scheduled
	// hours) could show a "$25.26/mo savings" recommendation, nearly 3x its
	// own displayed cost.
	savings := (natHourly - instanceHourly) * monthlyHours(r) * float64(maxInt(r.Count, 1))
	if savings <= 0 {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [NAT Gateway]", baseLabel(r)),
		Message:          i18n.N("Low monthly traffic (%.1fGB). Consider replacing this with a NAT instance (%s); note that you lose the managed high availability and take on your own maintenance/data cost.", r.NATDataGB, natInstanceType),
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
	}
}

// ruleDynamoProvisionedHighCapacity flags provisioned-mode DynamoDB tables
// with a high combined RCU+WCU — table plus every GSI's own provisioned
// capacity, which is billed on top of the table's, not instead of it — by
// re-pricing as on-demand for an exact delta (on-demand mode carries no
// RCU/WCU charge in this tool's pricing model).
func ruleDynamoProvisionedHighCapacity(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.ToLower(r.Type) != "dynamodb_table" {
		return nil
	}
	mode := strings.ToLower(strings.TrimSpace(r.DynamoMode))
	if mode == "" {
		mode = "provisioned"
	}
	totalRCU := r.DynamoRCU + r.DynamoGSIRCU
	totalWCU := r.DynamoWCU + r.DynamoGSIWCU
	if mode != "provisioned" || totalRCU+totalWCU < dynamoHighCapacityUnits {
		return nil
	}

	onDemandMonthly, ok := repriceMonthly(r, func(m *model.Resource) { m.DynamoMode = "on-demand" }, catalog)
	if !ok {
		return nil
	}
	savings := rm.Monthly - onDemandMonthly
	if savings <= 0 {
		return nil
	}

	// hasRealUsage is true once r already carries real observed traffic (a
	// --usage file, or --with-usage's live CloudWatch
	// ConsumedReadCapacityUnits/ConsumedWriteCapacityUnits — fetched for a
	// table in *either* billing mode, see
	// model.Resource.DynamoDBOnDemandReadRequestUnits' doc comment): the
	// repriceMonthly call above inherits those same fields onto its
	// hypothetical on-demand copy, so UsageBasedMonthly prices onDemandMonthly
	// from this table's own real traffic instead of the flat assumed-baseline
	// heuristic every other case still falls back to.
	hasRealUsage := r.DynamoDBOnDemandReadRequestUnits > 0 || r.DynamoDBOnDemandWriteRequestUnits > 0

	caveat := i18n.N("but this tool doesn't have this table's real per-request traffic, so this estimate assumes a small baseline capacity instead. A busy table running near its provisioned RCU/WCU can end up *more* expensive on-demand; confirm your real utilization (or pass --with-usage for a real number) before switching.")
	if hasRealUsage {
		caveat = i18n.N("based on this table's own real observed traffic (--with-usage/--usage file), not an assumed baseline.")
	}
	message := i18n.N("Provisioned mode with %d RCU + %d WCU. If actual traffic is variable or lower than provisioned, on-demand avoids paying for idle capacity — %s", r.DynamoRCU, r.DynamoWCU, caveat)
	if r.DynamoGSIRCU+r.DynamoGSIWCU > 0 {
		message = i18n.N("Provisioned mode with %d RCU + %d WCU on the table, plus %d RCU + %d WCU across its GSIs — every GSI carries its own provisioned throughput on top of the table's. If actual traffic is variable or lower than provisioned, on-demand avoids paying for idle capacity on all of it — %s", r.DynamoRCU, r.DynamoWCU, r.DynamoGSIRCU, r.DynamoGSIWCU, caveat)
	}

	fix := singleFlagFix(r, "dynamo-mode", "on-demand")
	if fix != nil {
		// Switching billing mode is a real operational change beyond price
		// (on-demand has its own burst-capacity/throttling behavior) even
		// when the estimate itself is confirmed real (hasRealUsage) — so
		// this is never safe to auto-apply either way, same posture as
		// ruleRDSMultiAZ/Graviton/Lambda memory above.
		fix.NeedsReview = true
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [DynamoDB]", baseLabel(r)),
		Message:          message,
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
		Fix:              fix,
	}
}

// ruleEC2FleetWithoutASG flags a single EC2 resource declared with count > 1
// (Terraform's count/for_each pattern) and no Auto Scaling settings. This is
// an elasticity/resilience recommendation, not a measured cost saving — this
// tool has no utilization data to say how much an ASG would actually save —
// so it's reported as informational ($0) rather than guessing a percentage.
func ruleEC2FleetWithoutASG(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.ToLower(r.Type) != "ec2" {
		return nil
	}
	if r.Count <= 1 || isAutoScaled(r) {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [EC2 %s]", baseLabel(r), r.InstanceType),
		Message:          i18n.N("%d identical instances with no Auto Scaling Group. An ASG scales with demand instead of paying for %d fixed instances all month.", r.Count, r.Count),
		EstimatedSavings: 0,
		Severity:         "info",
	}
}

// ruleEKSAutoModeUncostedCompute flags an eks_cluster with real declared
// compute_config.enabled (EKS Auto Mode) — same $0/info posture as
// ruleEC2FleetWithoutASG above, not a repriced dollar figure: Auto Mode's
// EC2 Managed Instances are provisioned dynamically by AWS at runtime, not
// declared anywhere in this (or any) static Terraform config, so their real
// cost (the base EC2 rate for whichever instance type AWS picks, plus a
// separate real per-instance-type management surcharge — e.g. confirmed
// $0.0102/hr for c5.large in the real AmazonEKS bulk offer file) can't be
// computed from this config alone.
func ruleEKSAutoModeUncostedCompute(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.ToLower(r.Type) != "eks_cluster" || !r.EKSAutoModeEnabled {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [EKS Auto Mode]", baseLabel(r)),
		Message:          i18n.N("EKS Auto Mode is enabled: AWS provisions and manages EC2 Managed Instances for this cluster dynamically at runtime, outside this Terraform config. Their compute cost (base EC2 rate + a per-instance-type management surcharge, e.g. ~$0.0102/hr for c5.large) is NOT included in this estimate."),
		EstimatedSavings: 0,
		Severity:         "info",
	}
}

// ruleEKSExtendedSupport flags an eks_cluster explicitly opted into EKS
// Extended Support (upgrade_policy.support_type = "EXTENDED") — a real flat
// per-cluster-hour surcharge (~$0.60/hr in us-east-1, roughly 6x the $0.10/hr
// standard control-plane fee). Re-priced with support_type reset to
// "STANDARD" for the exact delta; the message is clear that removing it
// means upgrading the cluster to a Kubernetes version still in standard
// support, which is real operational work, not a config toggle — so this
// carries no auto-apply Fix.
func ruleEKSExtendedSupport(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.ToLower(r.Type) != "eks_cluster" || !strings.EqualFold(strings.TrimSpace(r.EKSUpgradePolicySupportType), "EXTENDED") {
		return nil
	}

	standardMonthly, priced := repriceMonthly(r, func(m *model.Resource) { m.EKSUpgradePolicySupportType = "STANDARD" }, catalog)
	if !priced {
		return nil
	}
	savings := rm.Monthly - standardMonthly
	if savings <= 0 {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [EKS]", baseLabel(r)),
		Message:          i18n.N("Opted into EKS Extended Support (upgrade_policy.support_type = \"EXTENDED\") — a flat per-cluster surcharge on top of the standard control-plane fee (roughly 6x it). Upgrading this cluster to a Kubernetes version still in standard support and dropping the opt-in removes the surcharge; the upgrade itself is real work (workload compatibility, node rotation), not a config change."),
		EstimatedSavings: savings,
		Severity:         severityFor(savings),
	}
}

// ruleGuardDutyProtectionPlanUncosted flags an enabled GuardDuty protection
// plan (a "guardduty_detector_feature" resource — Terraform's
// aws_guardduty_detector_feature) — same $0/info posture as
// ruleEC2FleetWithoutASG/ruleEKSAutoModeUncostedCompute above: each plan's
// real AWS bill is driven by usage this tool has no static or bulk-API-
// derivable volume for (vCPU-hours monitored, GB scanned, events analyzed —
// genuinely varies by workload, not a fixed rate the bulk offer file
// exposes as a flat per-resource SKU), so it's surfaced as a visibility
// nudge, never a dollar figure.
func ruleGuardDutyProtectionPlanUncosted(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.ToLower(r.Type) != "guardduty_detector_feature" || !strings.EqualFold(r.GuardDutyFeatureStatus, "ENABLED") {
		return nil
	}
	if r.GuardDutyFeatureName == "" {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [GuardDuty %s]", baseLabel(r), r.GuardDutyFeatureName),
		Message:          i18n.N("GuardDuty protection plan %s is enabled. Its usage-based cost (vCPU-hours monitored / GB scanned / events analyzed, depending on the plan) is NOT included in this estimate.", r.GuardDutyFeatureName),
		EstimatedSavings: 0,
		Severity:         "info",
	}
}

// ruleMissingTags is the closest proxy this tool can offer for "resources
// without tags": there's no Tags field in the resource model yet, but a
// resource left with its default/generic name is the same governance gap —
// nobody can tell at a glance who owns it or what it's for. Skips
// default_* resource types, which ruleDefaultNamedResource already flags
// with a more specific message — otherwise both rules would fire on the same
// resource.
func ruleMissingTags(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.EqualFold(r.Type, "infrastructure") || isDefaultResourceType(r.Type) || !IsGenericName(r) {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [%s]", baseLabel(r), strings.ToUpper(r.Type)),
		Message:          i18n.N("Add tags (Environment, Owner, Team, CostCenter) and an explicit name."),
		EstimatedSavings: 0,
		Severity:         "info",
		Topic:            topicMissingTags,
	}
}

// ruleDefaultNamedResource flags Terraform's implicit "default_*" resources
// (default security group, default VPC, default route table/network ACL):
// AWS creates these automatically per-VPC, and leaving them as-is is the
// "uso de nombres por defecto" governance gap called out separately from
// the generic missing-tags nudge above.
func ruleDefaultNamedResource(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if !isDefaultResourceType(r.Type) {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [%s]", baseLabel(r), strings.ToUpper(r.Type)),
		Message:          i18n.N("Default AWS-named resource. Rename it following explicit naming rules."),
		EstimatedSavings: 0,
		Severity:         "info",
		Topic:            topicDefaultNaming,
	}
}

// ruleS3NoLifecyclePolicy flags an S3 bucket with no lifecycle/storage-class
// transition rule declared (r.LifecycleConfigured — see its doc comment on
// model.Resource for how this is populated for Terraform input). No dollar
// figure: this tool has no way to know a bucket's real object count, size
// distribution, or access pattern, so it can't estimate what a
// Standard-IA/Glacier transition would actually save — it's an elasticity/
// hygiene nudge, same "informational, not quantified" posture as
// ruleEC2FleetWithoutASG, grouped with the governance rules rather than
// costRules since it never computes a repriced delta.
func ruleS3NoLifecyclePolicy(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.ToLower(r.Type) != "s3_bucket" || r.LifecycleConfigured {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [S3]", baseLabel(r)),
		Message:          i18n.N("No lifecycle/storage-class transition rule declared. If this bucket holds objects that age out of frequent access, a lifecycle rule (Standard -> Standard-IA -> Glacier, or an expiration) can cut storage cost with no application change."),
		EstimatedSavings: 0,
		Severity:         "info",
		Topic:            topicS3NoLifecycle,
	}
}

// ruleCloudWatchLogsNoRetention flags a cloudwatch_log_group with no
// retention_in_days set — AWS then keeps every log event forever, so the
// group's stored-bytes storage charge grows without bound. A governance
// nudge, not a quantified saving: retention doesn't correlate with ingest
// volume, so there's no honest $ figure to attach from declared config
// alone (the same reason cost.PriceCatalog's cloudwatch_log_group case
// prices only real --with-usage stored bytes). Same shape as
// ruleS3NoLifecyclePolicy. INFREQUENT_ACCESS / DELIVERY classes are still
// flagged — they're cheaper per GB but unbounded retention still compounds.
func ruleCloudWatchLogsNoRetention(rm resourceMonthly, catalog *cost.PriceCatalog) *Recommendation {
	r := rm.Resource
	if strings.ToLower(r.Type) != "cloudwatch_log_group" || r.CloudWatchLogGroupRetentionDays > 0 {
		return nil
	}

	return &Recommendation{
		Resource:         fmt.Sprintf("%s [CLOUDWATCH_LOG_GROUP]", baseLabel(r)),
		Message:          i18n.N("No retention_in_days set — CloudWatch keeps these log events forever, so storage cost grows without bound. Set it to your real operational/compliance window (30, 90, 365, ...); expired events are deleted automatically at no charge."),
		EstimatedSavings: 0,
		Severity:         "info",
		Topic:            topicLogsNoRetention,
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
