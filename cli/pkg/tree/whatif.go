package tree

import (
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/priceoverrides"
	"github.com/rulssss/cloudcosttree/cli/pkg/resourcespec"
)

type whatIfNode struct {
	Resource     model.Resource
	Monthly      float64
	Children     []whatIfNode
	NotAvailable bool
	// NotAvailableReason: cost.Breakdown's UnavailableReason.
	NotAvailableReason string
	// Assumed*: priced from an assumed value, as cost.Breakdown's
	// AssumedVolume/AssumedVolumeReason/AssumedNotMeasurable.
	AssumedVolume        bool
	AssumedVolumeReason  string
	AssumedNotMeasurable bool
}

// WhatIfChange describes a single simulated flag application and its monthly cost impact.
type WhatIfChange struct {
	Flag         string
	Value        string
	Target       string
	DeltaMonthly float64
	Global       bool
}

// WhatIfReport is the full output model produced by RunWhatIf.
type WhatIfReport struct {
	OriginalInfra  model.Infrastructure
	SimulatedInfra model.Infrastructure
	OriginalTree   whatIfNode
	NewTree        whatIfNode
	OriginalTotal  float64
	NewTotal       float64
	DeltaTotal     float64
	Changes        []WhatIfChange
	DeltaByKey     map[string]float64
	// SomeNotAvailable is true when at least one resource in NewTree
	// couldn't be priced (e.g. an --instance-type/--instance-class not in
	// the price catalog) — estimateWhatIfResource treats that resource's
	// own cost as 0 rather than failing the whole run (so the rest of the
	// simulation still renders), but that also means NewTotal/DeltaTotal
	// silently exclude its real cost instead of reflecting "unknown".
	// RenderWhatIf/BuildWhatIfDocument surface this flag as an explicit
	// caveat next to the total, instead of presenting a confident-looking
	// dollar figure that's actually incomplete.
	SomeNotAvailable bool
}

// OriginalHasUnpriced reports whether some resource in the original
// infrastructure couldn't be priced, so OriginalTotal leaves it out.
func (r WhatIfReport) OriginalHasUnpriced() bool {
	return whatIfTreeHasNotAvailable(r.OriginalTree)
}

// whatIfTreeHasNotAvailable reports whether node or any of its descendants
// is NotAvailable.
func whatIfTreeHasNotAvailable(node whatIfNode) bool {
	if node.NotAvailable {
		return true
	}
	for _, child := range node.Children {
		if whatIfTreeHasNotAvailable(child) {
			return true
		}
	}
	return false
}

// ValidateWhatIfFlagsSyntax checks everything about a what-if flag set that
// does NOT require the target infrastructure to be loaded yet: whether a
// --target-required flag actually got one, the --region/--target conflict,
// and each flag's own value syntax (a non-numeric --iops, an invalid
// --volume-type enum, ...). Callers should run this before
// parser.LoadInfrastructure, so a doomed-to-fail flag set is rejected
// immediately — for a Terraform .tf input that's a live `terraform plan`
// against whatever backend the config uses (often a remote one like HCP
// Terraform), which can take a while, and there's no reason to pay that
// cost only to learn the flags were wrong all along.
//
// What this can't catch: whether a flag actually applies to --target's
// resolved resource TYPE (e.g. --iops on an elb) — that requires knowing
// what --target resolves to, which only exists once the infra is loaded.
// RunWhatIf (via applyFlag/checkFlagCompatibility) still catches that, just
// necessarily after the load.
func ValidateWhatIfFlagsSyntax(flags map[string]string, target string) error {
	target = strings.TrimSpace(target)

	// --multi-az and --no-multi-az are opposites, but nothing stopped both
	// from being present in one flag set (the CLI parser just overwrites
	// map[string]string by key, and a hand-written --scenario file's one
	// entry can name both keys under the same "flags:" block) — applyFlagGroup
	// would then silently apply both in orderedWhatIfFlags' fixed order,
	// with whichever comes later always winning with no error or warning.
	if _, hasOn := flags["multi-az"]; hasOn {
		if _, hasOff := flags["no-multi-az"]; hasOff {
			return i18n.Errorf("--multi-az and --no-multi-az are opposites and can't both be set — pick one")
		}
	}

	for key, raw := range flags {
		if requiredTargetFlags[key] && target == "" {
			return i18n.Errorf("--%s requires --target/-t: this flag applies to a specific resource", key)
		}
		if key == "region" && target != "" {
			return i18n.Errorf("--region is a global flag and does not accept --target")
		}
		if err := validateWhatIfFlagValue(key, raw); err != nil {
			return err
		}
	}

	return nil
}

// validateWhatIfFlagValue parses raw the same way applyFlag would for key —
// reusing the exact same parseNumericOperand/validateEnum/parseSizeGBOrTB
// helpers applyFlag itself calls — but discards the parsed result instead
// of resolving/applying it to a resource. Keep this switch's cases in sync
// with applyFlag's: it mirrors which parser each flag key uses, without the
// target-resolution half that requires an already-loaded infra.
func validateWhatIfFlagValue(key, raw string) error {
	switch key {
	case "iops", "throughput", "snapshot-size", "nat-data", "elastic-ips",
		"rds-backup-retention", "dynamo-rcu", "dynamo-wcu", "root-volume-size",
		"volume-size", "allocated-storage", "backup-storage", "retention-days",
		"hours-per-month", "count", "desired-capacity", "auto-scaling-min", "auto-scaling-max",
		"lambda-memory", "ecs-vcpu", "ecs-memory", "shards":
		_, err := parseNumericOperand(raw, key)
		return err

	case "data-out", "data-in":
		_, err := parseSizeOperand(raw, key)
		return err

	case "root-volume-type", "volume-type":
		_, err := validateEnum(raw, key, "gp2", "gp3", "io1", "io2", "st1", "sc1")
		return err

	case "storage-type":
		_, err := validateEnum(raw, key, "gp2", "gp3", "io1", "io2")
		return err

	case "dynamo-mode":
		_, err := validateEnum(raw, key, "provisioned", "on-demand")
		return err

	case "table-class":
		_, err := validateEnum(raw, key, "standard", "standard-infrequent-access")
		return err

	case "lambda-architecture":
		_, err := validateEnum(raw, key, "x86_64", "arm64")
		return err

	case "nat-type":
		_, err := validateEnum(raw, key, "public", "private")
		return err

	case "lb-type":
		_, err := validateEnum(raw, key, "application", "network", "gateway")
		return err

	case "lb-scheme":
		_, err := validateEnum(raw, key, "internet-facing", "internal")
		return err

	case "os":
		switch strings.TrimSpace(strings.ToLower(raw)) {
		case "linux", "windows", "rhel", "sles":
			return nil
		default:
			return i18n.Errorf("invalid value for --os: %q (allowed: linux|windows|rhel|sles)", raw)
		}

	case "instance-type", "instance-class":
		if strings.TrimSpace(raw) == "" {
			return i18n.Errorf("--%s requires a value", key)
		}
		return nil

	case "region":
		if strings.TrimSpace(raw) == "" {
			return i18n.Errorf("--region requires a valid region code")
		}
		return nil

	default:
		// Boolean flags (multi-az, no-multi-az) and anything unrecognized
		// have no value syntax to check here.
		return nil
	}
}

// orderedWhatIfFlags is the fixed application order every flag set (single-
// target RunWhatIf, or one target's flags within a RunWhatIfScenario) is
// applied in — kept as one list so a scenario's per-target flag groups
// apply their own flags in the exact same order a standalone --target run
// would.
var orderedWhatIfFlags = []string{
	"instance-type",
	"count",
	"desired-capacity",
	"auto-scaling-min",
	"auto-scaling-max",
	"root-volume-size",
	"root-volume-type",
	"instance-class",
	"storage-type",
	"allocated-storage",
	"backup-storage",
	"volume-type", // before the flags that depend on the type
	"volume-size",
	"iops",
	"throughput",
	"shards",
	"snapshot-size",
	"data-out",
	"data-in",
	"nat-data",
	"nat-type",
	"elastic-ips",
	"lb-type",
	"lb-scheme",
	"multi-az",
	"no-multi-az",
	"rds-backup-retention",
	"dynamo-rcu",
	"dynamo-wcu",
	"dynamo-mode",
	"table-class",
	"retention-days",
	"hours-per-month",
	"lambda-memory",
	"lambda-architecture",
	"ecs-vcpu",
	"ecs-memory",
	"os",
	"region",
}

// applyFlagGroup applies one target's flags (in orderedWhatIfFlags order) to
// working in place, re-estimating the tree after each applied flag exactly
// the way RunWhatIf's own loop always has — factored out so
// RunWhatIfScenario can call it once per {target, flags} entry against the
// same evolving working infra, threading previousTree/previousTotal through
// each call the way RunWhatIf threads them through each flag.
func applyFlagGroup(working *model.Infrastructure, flags map[string]string, target string, prices *whatIfPricer, previousTree whatIfNode, previousTotal float64) (whatIfNode, float64, []WhatIfChange, error) {
	target = strings.TrimSpace(target)
	changes := make([]WhatIfChange, 0)

	for _, key := range orderedWhatIfFlags {
		rawValue, ok := flags[key]
		if !ok {
			continue
		}

		if requiredTargetFlags[key] && target == "" {
			return whatIfNode{}, 0, nil, i18n.Errorf("--%s requires --target/-t: this flag applies to a specific resource", key)
		}
		if key == "region" && target != "" {
			return whatIfNode{}, 0, nil, i18n.Errorf("--region is a global flag and does not accept --target")
		}

		applied, changeTarget, globalChange, err := applyFlag(working, key, rawValue, target)
		if err != nil {
			return whatIfNode{}, 0, nil, err
		}
		if !applied {
			continue
		}

		currentTree, err := prices.estimate(*working)
		if err != nil {
			return whatIfNode{}, 0, nil, err
		}

		delta := currentTree.Monthly - previousTotal
		if changeTarget == "" {
			changeTarget = detectPrimaryImpactedResource(previousTree, currentTree)
		}
		if changeTarget == "" {
			changeTarget = "global"
		}

		changes = append(changes, WhatIfChange{
			Flag:         key,
			Value:        strings.TrimSpace(rawValue),
			Target:       changeTarget,
			DeltaMonthly: delta,
			Global:       globalChange,
		})

		previousTree = currentTree
		previousTotal = currentTree.Monthly
	}

	return previousTree, previousTotal, changes, nil
}

// RunWhatIf applies simulation flags to a copy of the input infrastructure,
// recalculates costs after each change, and returns a full what-if report.
// target selects the exact resource (by name) that per-resource flags apply to;
// it is required for flags in requiredTargetFlags and rejected for --region.
func RunWhatIf(originalData model.Infrastructure, flags map[string]string, target, pricesPath, priceOverridesPath string) (WhatIfReport, error) {
	if len(flags) == 0 {
		return WhatIfReport{}, i18n.Errorf("no what-if flags provided")
	}

	prices := &whatIfPricer{pricesPath: pricesPath, priceOverridesPath: priceOverridesPath}
	working := cloneInfrastructure(originalData)
	baseTree, err := prices.estimate(working)
	if err != nil {
		return WhatIfReport{}, err
	}
	baselineTotal := baseTree.Monthly

	newTree, newTotal, changes, err := applyFlagGroup(&working, flags, target, prices, baseTree, baselineTotal)
	if err != nil {
		return WhatIfReport{}, err
	}

	if len(changes) == 0 {
		return WhatIfReport{}, i18n.Errorf("none of the provided what-if flags could be applied to this infrastructure")
	}

	deltaMap := buildDeltaByKey(baseTree, newTree)
	return WhatIfReport{
		OriginalInfra:    originalData,
		SimulatedInfra:   working,
		OriginalTree:     baseTree,
		NewTree:          newTree,
		OriginalTotal:    baselineTotal,
		NewTotal:         newTotal,
		DeltaTotal:       newTotal - baselineTotal,
		Changes:          changes,
		DeltaByKey:       deltaMap,
		SomeNotAvailable: whatIfTreeHasNotAvailable(newTree),
	}, nil
}

// TargetChange is one entry in a --scenario file: normally the flags to
// apply to one resource (target may be "" for global-only flags like
// --region, the same rule RunWhatIf's own target enforces via
// requiredTargetFlags) — or, structurally, a resource to synthesize (Add)
// or remove (Remove) instead of re-flagging one that already exists. Add
// and Remove are mutually exclusive with Flags and with each other; a
// caller (loadScenarioFile) enforces that before this ever reaches
// RunWhatIfScenario.
type TargetChange struct {
	Target string
	Flags  map[string]string

	// Add, when non-nil, is a whole new resource to append to the
	// simulated infrastructure — declared with the exact same fields
	// (type, name, instance_type, size_gb, ...) this tool's own YAML/JSON
	// schema uses, rather than a bespoke attribute syntax, so there's
	// nothing new to learn and every existing field just works. See
	// prepareScenarioAddResource for what gets defaulted.
	Add *model.Resource
	// Remove, when true, deletes Target from the simulated infrastructure
	// instead of changing it.
	Remove bool
}

// RunWhatIfScenario is RunWhatIf's multi-resource counterpart: applies each
// TargetChange in scenario, in order, against the same evolving working
// infrastructure — so a later entry's re-estimated baseline already
// reflects every earlier entry's change, and the returned report's
// NewTotal/NewTree/Changes reflect the combined effect of the whole
// scenario, not just the last entry. Each entry reuses applyFlagGroup, the
// exact same per-flag application/re-estimation RunWhatIf itself uses for a
// single target — a scenario with exactly one entry produces the same
// report RunWhatIf(originalData, entry.Flags, entry.Target, pricesPath)
// would.
func RunWhatIfScenario(originalData model.Infrastructure, scenario []TargetChange, pricesPath, priceOverridesPath string) (WhatIfReport, error) {
	if len(scenario) == 0 {
		return WhatIfReport{}, i18n.Errorf("no what-if scenario changes provided")
	}

	prices := &whatIfPricer{pricesPath: pricesPath, priceOverridesPath: priceOverridesPath}
	working := cloneInfrastructure(originalData)
	baseTree, err := prices.estimate(working)
	if err != nil {
		return WhatIfReport{}, err
	}
	baselineTotal := baseTree.Monthly

	previousTree := baseTree
	previousTotal := baselineTotal
	var allChanges []WhatIfChange

	for _, entry := range scenario {
		switch {
		case entry.Add != nil:
			change, newTree, newTotal, err := applyScenarioAdd(&working, *entry.Add, prices, previousTotal)
			if err != nil {
				return WhatIfReport{}, err
			}
			allChanges = append(allChanges, change)
			previousTree = newTree
			previousTotal = newTotal

		case entry.Remove:
			change, newTree, newTotal, err := applyScenarioRemove(&working, entry.Target, prices, previousTotal)
			if err != nil {
				return WhatIfReport{}, i18n.Errorf("target %q: %w", entry.Target, err)
			}
			allChanges = append(allChanges, change)
			previousTree = newTree
			previousTotal = newTotal

		default:
			if len(entry.Flags) == 0 {
				continue
			}
			newTree, newTotal, changes, err := applyFlagGroup(&working, entry.Flags, entry.Target, prices, previousTree, previousTotal)
			if err != nil {
				if strings.TrimSpace(entry.Target) != "" {
					return WhatIfReport{}, i18n.Errorf("target %q: %w", entry.Target, err)
				}
				return WhatIfReport{}, err
			}
			allChanges = append(allChanges, changes...)
			previousTree = newTree
			previousTotal = newTotal
		}
	}

	if len(allChanges) == 0 {
		return WhatIfReport{}, i18n.Errorf("none of the provided what-if scenario changes could be applied to this infrastructure")
	}

	deltaMap := buildDeltaByKey(baseTree, previousTree)
	return WhatIfReport{
		OriginalInfra:    originalData,
		SimulatedInfra:   working,
		OriginalTree:     baseTree,
		NewTree:          previousTree,
		OriginalTotal:    baselineTotal,
		NewTotal:         previousTotal,
		DeltaTotal:       previousTotal - baselineTotal,
		Changes:          allChanges,
		DeltaByKey:       deltaMap,
		SomeNotAvailable: whatIfTreeHasNotAvailable(previousTree),
	}, nil
}

// prepareScenarioAddResource fills in the same defaults normalizeResource
// backfills at parse time for a resource this tool actually parsed from an
// input file — Type lowercased/trimmed, Name trimmed, Region falling back
// to the infrastructure's own inferred region — since a synthesized "add:"
// resource skips that parse-time pass entirely. Everything else (ResourceID/
// ARN, ModulePath/StackPath, Tags) is left however the scenario file
// declared it: empty means "doesn't exist yet"/"renders ungrouped", exactly
// the semantics those fields already carry for a real resource with no
// value (see model.Resource's own doc comments) — acceptable for a v1
// synthesized resource, which has no real deployed identity to inherit one
// from anyway.
func prepareScenarioAddResource(res model.Resource, infra model.Infrastructure) model.Resource {
	res.Type = strings.ToLower(strings.TrimSpace(res.Type))
	res.Name = strings.TrimSpace(res.Name)
	if strings.TrimSpace(res.Region) == "" {
		res.Region = inferRegion(infra)
	} else {
		res.Region = strings.ToLower(strings.TrimSpace(res.Region))
	}
	return res
}

// applyScenarioAdd appends a synthesized resource to working and
// re-estimates the tree, the "add:" counterpart to applyFlagGroup's
// per-flag application. Pricing/validation errors (e.g. an "ec2" add with
// no instance_type) surface exactly the same way they would for a resource
// this tool actually parsed from an input file — cost.EstimateResource
// doesn't know or care whether a resource came from a real file or a
// scenario's add: block.
func applyScenarioAdd(working *model.Infrastructure, res model.Resource, prices *whatIfPricer, previousTotal float64) (WhatIfChange, whatIfNode, float64, error) {
	if strings.TrimSpace(res.Type) == "" {
		return WhatIfChange{}, whatIfNode{}, 0, i18n.Errorf("scenario add: requires a resource type")
	}
	if strings.TrimSpace(res.Name) == "" {
		return WhatIfChange{}, whatIfNode{}, 0, i18n.Errorf("scenario add: requires a resource name")
	}

	prepared := prepareScenarioAddResource(res, *working)
	working.Resources = append(working.Resources, prepared)

	newTree, err := prices.estimate(*working)
	if err != nil {
		return WhatIfChange{}, whatIfNode{}, 0, i18n.Errorf("add %q: %w", prepared.Name, err)
	}

	change := WhatIfChange{
		Flag:         "add",
		Value:        prepared.Type,
		Target:       prepared.Name,
		DeltaMonthly: newTree.Monthly - previousTotal,
	}
	return change, newTree, newTree.Monthly, nil
}

// applyScenarioRemove deletes the resource named target from working and
// re-estimates the tree, the "remove:" counterpart to applyScenarioAdd.
// Reuses FindResourceByNameExact for the exact same name/"#N"/address
// resolution --target already gets (ambiguous or missing names error out
// the same way), then splices it out of whichever slice actually holds it
// — top-level or nested under a module's Children — by pointer identity,
// since FindResourceByNameExact hands back a pointer straight into
// working.Resources.
func applyScenarioRemove(working *model.Infrastructure, target string, prices *whatIfPricer, previousTotal float64) (WhatIfChange, whatIfNode, float64, error) {
	if strings.TrimSpace(target) == "" {
		return WhatIfChange{}, whatIfNode{}, 0, i18n.Errorf("scenario remove: requires a target")
	}

	found, err := FindResourceByNameExact(working.Resources, target)
	if err != nil {
		return WhatIfChange{}, whatIfNode{}, 0, err
	}
	removedName := found.Name

	if !removeResourceByPointer(&working.Resources, found) {
		return WhatIfChange{}, whatIfNode{}, 0, i18n.Errorf("target %q: resource could not be removed", target)
	}

	newTree, err := prices.estimate(*working)
	if err != nil {
		return WhatIfChange{}, whatIfNode{}, 0, i18n.Errorf("remove %q: %w", removedName, err)
	}

	change := WhatIfChange{
		Flag:         "remove",
		Target:       removedName,
		DeltaMonthly: newTree.Monthly - previousTotal,
	}
	return change, newTree, newTree.Monthly, nil
}

// removeResourceByPointer walks items (and every level of Children)
// looking for the exact resource target points at — identity, not
// value/name equality, since two distinct resources can share a name — and
// splices it out of whichever slice holds it. Returns false if target
// isn't found in this subtree at all (never expected when called right
// after FindResourceByNameExact resolved that same pointer from the same,
// not-yet-mutated slice).
func removeResourceByPointer(items *[]model.Resource, target *model.Resource) bool {
	for i := range *items {
		if &(*items)[i] == target {
			*items = append((*items)[:i], (*items)[i+1:]...)
			return true
		}
		if len((*items)[i].Children) > 0 {
			if removeResourceByPointer(&(*items)[i].Children, target) {
				return true
			}
		}
	}
	return false
}

// RenderWhatIf prints the what-if analysis in CLI-friendly format.
func RenderWhatIf(w io.Writer, report WhatIfReport, isPro bool) {
	line := strings.Repeat("─", sectionWidth)

	fmt.Fprintln(w, line)
	fmt.Fprintln(w, centerText(i18n.T("WHAT-IF ANALYSIS - Simulated Changes"), sectionWidth))
	fmt.Fprintln(w, line)
	fmt.Fprintln(w)

	printValuesAt(w, 20, []labeledValue{
		{i18n.T("Original Total:"), i18n.T("%s /month", formatMonthlyUSD(report.OriginalTotal))},
		{i18n.T("New Total:"), i18n.T("%s /month", formatMonthlyUSD(report.NewTotal))},
		{i18n.T("Δ Cost:"), i18n.T("%s /month", formatSignedCurrency(report.DeltaTotal)) + " (" + formatSignedPercent(report.OriginalTotal, report.DeltaTotal) + ")"},
	})
	if report.SomeNotAvailable {
		printWarning(w,
			i18n.T("One or more resources could not be priced (see \"[Not available]\" in the tree) —"),
			i18n.T("New Total/Δ Cost don't include their real cost, don't assume they're now free."))
	}
	printPricingBasisDisclosure(w)
	// A what-if run never reads --with-usage (see cmd main's runWhatIf).
	printAssumedVolumeBlock(w, i18n.N("New Total"), collectWhatIfAssumedReasons(report.NewTree.Children), isPro, false)
	fmt.Fprintln(w)
	fmt.Fprintln(w, i18n.T("Changes Applied:"))
	for _, change := range report.Changes {
		flagText := "--" + change.Flag
		if strings.TrimSpace(change.Value) != "" && !strings.EqualFold(strings.TrimSpace(change.Value), "true") {
			flagText += " " + strings.TrimSpace(change.Value)
		}
		left := fmt.Sprintf("  • %-20s → %-17s", flagText, whatIfTarget(change.Target))
		right := formatSignedCurrency(change.DeltaMonthly)
		fmt.Fprintln(w, alignBoxedColumns(left, right, sectionWidth))
	}
	fmt.Fprintln(w)

	fmt.Fprintln(w, line)
	fmt.Fprintln(w, centerText(i18n.T("INFRASTRUCTURE TREE (What-If)"), sectionWidth))
	fmt.Fprintln(w, line)
	fmt.Fprintln(w)

	rootName := strings.TrimSpace(report.SimulatedInfra.Name)
	if rootName == "" {
		rootName = "terraform"
	}
	provider := strings.ToUpper(strings.TrimSpace(report.SimulatedInfra.Provider))
	if provider == "" {
		provider = "AWS"
	}
	fmt.Fprintf(w, "%s (%s) [%s]\n", rootName, provider, perMonth(formatMonthlyUSD(report.NewTotal)))
	fmt.Fprintln(w, "│")

	displayNodes := buildWhatIfDisplayTree(report.NewTree.Children, nil, report.DeltaByKey)
	collapsed, _ := collapseWhatIfDisplay(displayNodes, "")
	renderWhatIfSummaryTree(w, collapsed)
	fmt.Fprintln(w)

}

// whatIfTarget is a change's target as printed: a resource's name, or
// "global" for a flag that applies to everything.
func whatIfTarget(target string) string {
	if target == "global" {
		return i18n.T("global")
	}
	return target
}

// RenderWhatIfLegend prints the what-if-mode Legend footer. Call it last —
// after RenderFinOpsRecommendations — passing precededByBar as whatever that
// call returned; see RenderLegend for why.
func RenderWhatIfLegend(w io.Writer, precededByBar bool) {
	printLegend(w, precededByBar,
		legendLine(9, i18n.T("(free)"), i18n.T("Resource with no direct cost")),
		legendLine(9, "▲ / ▼", i18n.T("Price increased / decreased in this What-If")),
		i18n.T("Flags: --help to see all available flags"),
	)
}

// whatIfDisplayNode mirrors cost.Breakdown but carries the monthly delta for
// each resource, so the what-if tree can be summarized the same way as the
// plain tree (collapseBreakdowns / renderSummaryTree) while still showing
// cost deltas per row.
type whatIfDisplayNode struct {
	Resource     model.Resource
	Monthly      float64
	Delta        float64
	NotAvailable bool
	// NotAvailableReason: see whatIfNode; the first one wins when
	// collapseWhatIfDisplay merges several.
	NotAvailableReason string
	// Merged counts how many originally-distinct resources this node
	// represents after same-label siblings were summed by
	// collapseWhatIfDisplay (e.g. several ec2 instances that ended up with
	// the same simulated instance type). Starts at 1 per resource.
	Merged   int
	Children []whatIfDisplayNode
	// Assumed*: see whatIfNode; carried through collapseWhatIfDisplay the
	// way collapseBreakdowns carries cost.Breakdown's.
	AssumedVolume        bool
	AssumedVolumeReason  string
	AssumedNotMeasurable bool
}

// carryNotAvailable marks dst unpriced from src when dst isn't already.
func (dst *whatIfDisplayNode) carryNotAvailable(src whatIfDisplayNode) {
	if src.NotAvailable && !dst.NotAvailable {
		dst.NotAvailable = true
		dst.NotAvailableReason = src.NotAvailableReason
	}
}

// carryAssumed marks dst assumed from src when dst isn't already.
func (dst *whatIfDisplayNode) carryAssumed(src whatIfDisplayNode) {
	if src.AssumedVolume && !dst.AssumedVolume {
		dst.AssumedVolume = true
		dst.AssumedVolumeReason = src.AssumedVolumeReason
		dst.AssumedNotMeasurable = src.AssumedNotMeasurable
	}
}

// buildWhatIfDisplayTree walks the simulated tree and attaches each node's
// own (non-cumulative) monthly cost and delta, looked up via the same
// hierarchical path key used to build deltaByKey (see
// buildDeltaByKey/flattenWhatIfMonthly). whatIfNode.Monthly and deltaByKey
// values are cumulative (a parent's includes every descendant's), whereas
// whatIfDisplayNode mirrors cost.Breakdown, which stores each node's own
// contribution only and relies on aggregateWhatIfMonthly/aggregateWhatIfDelta
// to roll subtrees back up at render time — so both are converted here by
// subtracting the (already-converted) children's rolled-up totals.
func buildWhatIfDisplayTree(nodes []whatIfNode, path []string, deltaByKey map[string]float64) []whatIfDisplayNode {
	nameCounter := map[string]int{}
	result := make([]whatIfDisplayNode, 0, len(nodes))

	for _, node := range nodes {
		keyPart := nodePathName(node.Resource)
		nameCounter[keyPart]++
		currentPath := append(append([]string{}, path...), fmt.Sprintf("%s#%d", keyPart, nameCounter[keyPart]))
		key := strings.ToLower(strings.Join(currentPath, "/"))

		childrenDisplay := buildWhatIfDisplayTree(node.Children, currentPath, deltaByKey)

		childrenMonthly := 0.0
		childrenDelta := 0.0
		for _, child := range childrenDisplay {
			childrenMonthly += aggregateWhatIfMonthly(child)
			childrenDelta += aggregateWhatIfDelta(child)
		}

		result = append(result, whatIfDisplayNode{
			Resource:     node.Resource,
			Monthly:      node.Monthly - childrenMonthly,
			Delta:        deltaByKey[key] - childrenDelta,
			NotAvailable: node.NotAvailable,
			Merged:       1,
			Children:     childrenDisplay,

			NotAvailableReason:   node.NotAvailableReason,
			AssumedVolume:        node.AssumedVolume,
			AssumedVolumeReason:  node.AssumedVolumeReason,
			AssumedNotMeasurable: node.AssumedNotMeasurable,
		})
	}

	return result
}

// collapseWhatIfDisplay merges sibling nodes that render to the same label
// (e.g. several EC2 instances of the same type), summing their cost and
// delta. It's the what-if equivalent of collapseBreakdowns.
func collapseWhatIfDisplay(nodes []whatIfDisplayNode, parentKey string) ([]whatIfDisplayNode, whatIfDisplayNode) {
	if len(nodes) == 0 {
		return nil, whatIfDisplayNode{}
	}

	merged := make(map[string]*whatIfDisplayNode, len(nodes))
	order := make([]string, 0, len(nodes))
	carry := whatIfDisplayNode{}

	for _, node := range nodes {
		children, childCarry := collapseWhatIfDisplay(node.Children, collapseKey(node.Resource))
		node.Children = children
		node.Monthly += childCarry.Monthly
		node.Delta += childCarry.Delta
		node.carryNotAvailable(childCarry)
		node.Merged += childCarry.Merged
		node.carryAssumed(childCarry)

		key := collapseKey(node.Resource)
		if parentKey != "" && key == parentKey {
			carry.Monthly += node.Monthly
			carry.Delta += node.Delta
			carry.carryNotAvailable(node)
			carry.Merged += node.Merged
			carry.carryAssumed(node)
			carry.Children = append(carry.Children, node.Children...)
			continue
		}
		if existing, ok := merged[key]; ok {
			existing.Monthly += node.Monthly
			existing.Delta += node.Delta
			existing.carryNotAvailable(node)
			existing.Merged += node.Merged
			existing.carryAssumed(node)
			existing.Children = append(existing.Children, node.Children...)
			continue
		}

		copyNode := node
		merged[key] = &copyNode
		order = append(order, key)
	}

	result := make([]whatIfDisplayNode, 0, len(order))
	for _, key := range order {
		result = append(result, *merged[key])
	}

	return result, carry
}

// renderWhatIfSummaryTree mirrors renderSummaryTree: top-level rows only,
// each showing the aggregated monthly cost (and delta) of its whole subtree,
// with the same vpc/"database" curated child summaries and the
// security_group+attachments rollup as the plain tree. When the
// infrastructure came from a Terragrunt root, top-level nodes are grouped
// into named stack sections first (each further grouped by module inside
// it); with Terraform modules but no stacks, top-level nodes are grouped
// into named module sections directly, exactly like the non-what-if tree.
func renderWhatIfSummaryTree(w io.Writer, nodes []whatIfDisplayNode) {
	moduleOf := func(n whatIfDisplayNode) string { return n.Resource.ModulePath }
	stackOf := func(n whatIfDisplayNode) string { return n.Resource.StackPath }

	switch {
	case hasStacks(nodes, stackOf):
		renderStackGroupedWhatIfSummaryTree(w, nodes, stackOf, moduleOf)
	case hasModules(nodes, moduleOf):
		renderModuleGroupedWhatIfSummaryTree(w, nodes, moduleOf)
	default:
		renderFlatWhatIfSummaryTree(w, nodes)
	}
}

func renderFlatWhatIfSummaryTree(w io.Writer, nodes []whatIfDisplayNode) {
	rows := buildCompactWhatIfBlockRows(nodes, true)
	printSummaryRows(w, rows)
}

// renderModuleGroupedWhatIfSummaryTree groups top-level nodes by Terraform
// module and prints one section per module (heading line, then that
// module's rows indented one level deeper), with a blank separator between
// modules — mirroring renderModuleGroupedSummaryTree.
func renderModuleGroupedWhatIfSummaryTree(w io.Writer, nodes []whatIfDisplayNode, moduleOf func(whatIfDisplayNode) string) {
	printSummaryRows(w, buildModuleGroupedWhatIfRows(nodes, moduleOf))
}

// buildModuleGroupedWhatIfRows is the row-building half of
// renderModuleGroupedWhatIfSummaryTree, split out so
// renderStackGroupedWhatIfSummaryTree can reuse the identical module-grouped
// section layout nested one level deeper inside each stack.
func buildModuleGroupedWhatIfRows(nodes []whatIfDisplayNode, moduleOf func(whatIfDisplayNode) string) []summaryTreeRow {
	groups := groupByModule(nodes, moduleOf)
	sortModuleGroupsByCategory(groups, whatIfResourceTypes)

	rows := make([]summaryTreeRow, 0, len(nodes)*3)
	for i, group := range groups {
		isLast := i == len(groups)-1
		branch := "├── "
		childPrefix := "│   "
		if isLast {
			branch = "└── "
			childPrefix = "    "
		}

		heading := moduleHeading(group.Path, whatIfResourceTypes(group.Nodes))
		rows = append(rows, summaryTreeRow{left: branch + heading})

		for _, row := range buildCompactWhatIfBlockRows(group.Nodes, false) {
			rows = append(rows, prefixSummaryRow(row, childPrefix))
		}

		if !isLast {
			rows = append(rows, summaryTreeRow{blankAfter: true})
		}
	}

	return rows
}

// renderStackGroupedWhatIfSummaryTree mirrors renderStackGroupedSummaryTree:
// groups top-level nodes by Terragrunt stack (unit), each section rendered
// one level deeper as either a module-grouped sub-section (when that
// stack's unit declares Terraform modules) or a plain compact block.
func renderStackGroupedWhatIfSummaryTree(w io.Writer, nodes []whatIfDisplayNode, stackOf, moduleOf func(whatIfDisplayNode) string) {
	groups := groupByModule(nodes, stackOf)
	sortStackGroupsByPath(groups)

	rows := make([]summaryTreeRow, 0, len(nodes)*3)
	for i, group := range groups {
		isLast := i == len(groups)-1
		branch := "├── "
		childPrefix := "│   "
		if isLast {
			branch = "└── "
			childPrefix = "    "
		}

		rows = append(rows, summaryTreeRow{left: branch + stackHeading(group.Path)})

		innerRows := buildCompactWhatIfBlockRows(group.Nodes, false)
		if hasModules(group.Nodes, moduleOf) {
			innerRows = buildModuleGroupedWhatIfRows(group.Nodes, moduleOf)
		}
		for _, row := range innerRows {
			rows = append(rows, prefixSummaryRow(row, childPrefix))
		}

		if !isLast {
			rows = append(rows, summaryTreeRow{blankAfter: true})
		}
	}

	printSummaryRows(w, rows)
}

// compactWhatIfNodes sorts top-level nodes into their display order and
// folds security_group / *_attachment resources into a single free
// "security_group + attachments" line, mirroring compactBreakdownNodes.
func compactWhatIfNodes(nodes []whatIfDisplayNode) []whatIfDisplayNode {
	ordered := append([]whatIfDisplayNode(nil), nodes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		li := resourceOrderKey(ordered[i].Resource.Type)
		lj := resourceOrderKey(ordered[j].Resource.Type)
		if li != lj {
			return li < lj
		}
		return strings.ToLower(ordered[i].Resource.Name) < strings.ToLower(ordered[j].Resource.Name)
	})

	compact := make([]whatIfDisplayNode, 0, len(ordered))
	hasSecurityGroup := false
	hasAttachment := false
	for _, node := range ordered {
		t := strings.ToLower(strings.TrimSpace(node.Resource.Type))
		if t == "security_group" {
			hasSecurityGroup = true
			continue
		}
		if strings.HasSuffix(t, "attachment") {
			hasAttachment = true
			continue
		}
		compact = append(compact, node)
	}
	if hasSecurityGroup || hasAttachment {
		compact = append(compact, whatIfDisplayNode{Resource: model.Resource{Type: "summary_free", Name: "security_group + attachments"}})
	}
	return compact
}

// buildWhatIfNodeRows returns one top-level node's row(s), the what-if
// counterpart of buildSummaryNodeRows.
func buildWhatIfNodeRows(branch, childPrefix string, node whatIfDisplayNode) []summaryTreeRow {
	t := strings.ToLower(strings.TrimSpace(node.Resource.Type))
	switch {
	case t == "vpc":
		return whatIfSummaryNodeWithChildrenRows(branch, childPrefix, node, summarizeWhatIfContributors(node))
	case t == "rds" && strings.EqualFold(strings.TrimSpace(node.Resource.Name), "database"):
		return whatIfSummaryNodeWithChildrenRows(branch, childPrefix, node, summarizeWhatIfContributors(node))
	case t == "summary_free":
		return []summaryTreeRow{{left: branch + i18n.T("security_group + attachments"), right: i18n.T("(free)")}}
	case hasCostedWhatIfChildren(node):
		// Any other resource type whose children carry their own cost or
		// delta (e.g. Terraform grouped several count-expanded siblings
		// under one of their own as a parent) gets expanded the same way
		// vpc/database do, instead of silently folding that cost into one
		// aggregated row.
		return whatIfSummaryNodeWithChildrenRows(branch, childPrefix, node, summarizeWhatIfContributors(node))
	default:
		right := whatIfDeltaColumn(aggregateWhatIfMonthly(node), aggregateWhatIfDelta(node), node.NotAvailable)
		return []summaryTreeRow{{left: branch + i18n.Tr(mergedLabel(node.Resource, node.Merged)), right: right}}
	}
}

// buildCompactWhatIfBlockRows builds the row list for one flat list of
// top-level nodes. withSeparators inserts a blank line between entries (the
// flat top-level tree's historical behavior); a module's own block passes
// false, rendering as one tight section instead.
func buildCompactWhatIfBlockRows(nodes []whatIfDisplayNode, withSeparators bool) []summaryTreeRow {
	compact := compactWhatIfNodes(nodes)

	rows := make([]summaryTreeRow, 0, len(compact)*3)
	for i, node := range compact {
		isLast := i == len(compact)-1
		branch := "├── "
		childPrefix := "│   "
		if isLast {
			branch = "└── "
			childPrefix = "    "
		}

		rows = append(rows, buildWhatIfNodeRows(branch, childPrefix, node)...)

		if withSeparators && !isLast {
			rows = append(rows, summaryTreeRow{blankAfter: true})
		}
	}
	return rows
}

// whatIfResourceTypes flattens a module's top-level nodes (and every
// descendant) into their resource types, feeding moduleHeading's category
// guess.
func whatIfResourceTypes(nodes []whatIfDisplayNode) []string {
	flat := flattenWhatIfDisplay(nodes)
	types := make([]string, 0, len(flat))
	for _, n := range flat {
		types = append(types, n.Resource.Type)
	}
	return types
}

func whatIfSummaryNodeWithChildrenRows(branch, childPrefix string, node whatIfDisplayNode, children []summaryChild) []summaryTreeRow {
	rows := make([]summaryTreeRow, 0, 1+len(children))
	// The header row's own delta is intentionally omitted: it's already shown
	// in the "Δ Cost" summary at the top of the report, and the children rows
	// below pinpoint exactly which resource changed. Showing an arrow here too
	// would blend changed and unchanged children into one misleading signal.
	rows = append(rows, summaryTreeRow{
		left:  branch + resourceLabel(node.Resource),
		right: whatIfDeltaColumn(aggregateWhatIfMonthly(node), 0, node.NotAvailable),
	})

	for i, child := range children {
		isLast := i == len(children)-1
		cBranch := "├── "
		if isLast {
			cBranch = "└── "
		}

		right := i18n.T("(free)")
		if child.notAvailable {
			right = i18n.T("[Not available]")
		} else if !child.free {
			right = whatIfDeltaColumn(child.monthly, child.delta, false)
		}

		rows = append(rows, summaryTreeRow{
			left:  childPrefix + cBranch + child.label,
			right: right,
		})
	}

	return rows
}

// summarizeWhatIfContributors builds the breakdown shown under a curated
// parent row (vpc, or the rds named "database"). Unlike the plain tree's
// fixed-shape summaries (summarizeVPCChildren/summarizeDatabaseChildren), it
// doesn't hardcode which resource types to surface: the parent row itself
// only shows an aggregated total, so anything with its own cost or a
// what-if delta needs its own line below or the total is unexplained by what
// you see under it. Free, unchanged descendants are rolled into one line.
func summarizeWhatIfContributors(node whatIfDisplayNode) []summaryChild {
	children := make([]summaryChild, 0, 4)

	if node.NotAvailable || node.Monthly > 0 || math.Abs(node.Delta) > 0.00001 {
		children = append(children, summaryChild{
			label:        i18n.T("%s (own)", mergedLabel(node.Resource, node.Merged)),
			monthly:      node.Monthly,
			delta:        node.Delta,
			notAvailable: node.NotAvailable,
		})
	}

	hasFree := false
	for _, child := range flattenWhatIfDisplay(node.Children) {
		if child.NotAvailable || child.Monthly > 0 || math.Abs(child.Delta) > 0.00001 {
			children = append(children, summaryChild{
				label:        i18n.Tr(mergedLabel(child.Resource, child.Merged)),
				monthly:      child.Monthly,
				delta:        child.Delta,
				notAvailable: child.NotAvailable,
			})
			continue
		}
		hasFree = true
	}

	if hasFree || len(children) == 0 {
		children = append(children, summaryChild{label: i18n.T("other resources"), free: true})
	}

	return children
}

func aggregateWhatIfMonthly(node whatIfDisplayNode) float64 {
	total := node.Monthly
	for _, child := range node.Children {
		total += aggregateWhatIfMonthly(child)
	}
	return total
}

func aggregateWhatIfDelta(node whatIfDisplayNode) float64 {
	total := node.Delta
	for _, child := range node.Children {
		total += aggregateWhatIfDelta(child)
	}
	return total
}

// hasCostedWhatIfChildren reports whether any descendant of node (at any
// depth) carries its own nonzero monthly cost, nonzero delta, or a pricing
// error (NotAvailable) that would otherwise go unmentioned. Used to decide
// whether a node's children deserve their own rows instead of being
// silently folded into the parent's aggregated total.
func hasCostedWhatIfChildren(node whatIfDisplayNode) bool {
	for _, child := range flattenWhatIfDisplay(node.Children) {
		if child.NotAvailable || child.Monthly > 0 || math.Abs(child.Delta) > 0.00001 {
			return true
		}
	}
	return false
}

func flattenWhatIfDisplay(nodes []whatIfDisplayNode) []whatIfDisplayNode {
	result := make([]whatIfDisplayNode, 0, len(nodes))
	for _, node := range nodes {
		result = append(result, node)
		result = append(result, flattenWhatIfDisplay(node.Children)...)
	}
	return result
}

// alignBoxedColumns pads left/right onto one line that fits exactly within
// width, truncating left (never right, which is always a short currency
// value) if needed. Unlike alignMonthlyColumns, which sizes to the terminal
// for the free-form tree view, this always targets a fixed width so rows
// stay inside the "Changes Applied" box drawn with sectionWidth-wide rules.
func alignBoxedColumns(left, right string, width int) string {
	maxLeft := width - 2 - displayWidth(right)
	if maxLeft < 8 {
		maxLeft = 8
	}
	if displayWidth(left) > maxLeft {
		left = truncateDisplay(left, maxLeft)
	}

	gap := width - displayWidth(left) - displayWidth(right)
	if gap < 2 {
		gap = 2
	}
	return left + strings.Repeat(" ", gap) + right
}

func whatIfDeltaColumn(monthly, delta float64, notAvailable bool) string {
	if notAvailable {
		return i18n.T("[Not available]")
	}

	base := i18n.T("(free)")
	if monthly > 0 {
		base = perMonth(formatMonthlyUSD(monthly))
	}

	if math.Abs(delta) < 0.00001 {
		return base
	}

	arrow := "▲"
	if delta < 0 {
		arrow = "▼"
	}

	return fmt.Sprintf("%s %s (%s)", base, arrow, formatSignedCurrency(delta))
}

// whatIfPricer re-estimates an infrastructure after each change of a run,
// reading every region's catalog only once.
type whatIfPricer struct {
	pricesPath, priceOverridesPath string
	catalogs                       map[string]*cost.PriceCatalog
}

// load makes sure the catalogs of regions and defaultRegion are there.
func (p *whatIfPricer) load(regions []string, defaultRegion string) error {
	missing := false
	for _, r := range append(regions, defaultRegion) {
		if _, ok := p.catalogs[strings.ToLower(strings.TrimSpace(r))]; !ok {
			missing = true
		}
	}
	if !missing {
		return nil
	}
	loaded, err := cost.LoadPriceCatalogsForRegions(p.pricesPath, regions, defaultRegion)
	if err != nil {
		return i18n.Errorf("load price catalog: %w", err)
	}
	// Mirrors cmd/cloudcosttree/main.go's loadAndEstimate: --price-overrides
	// must keep applying inside a what-if/scenario/optimize run too, not
	// just the base `analyze`. Without this, a --target/--scenario/
	// --optimize run silently priced every simulated change at list price,
	// even with --price-overrides on the command line.
	if p.priceOverridesPath != "" {
		overrides, err := priceoverrides.Load(p.priceOverridesPath)
		if err != nil {
			return err
		}
		for r, catalog := range loaded {
			catalog.ApplyPriceOverrides(overrides.ResolveForRegion(r))
		}
	}
	if p.catalogs == nil {
		p.catalogs = map[string]*cost.PriceCatalog{}
	}
	for r, catalog := range loaded {
		p.catalogs[r] = catalog
	}
	return nil
}

func (p *whatIfPricer) estimate(infra model.Infrastructure) (whatIfNode, error) {
	region := inferRegion(infra)
	// Loads one *PriceCatalog per distinct region actually declared across
	// infra's resources -- see collectWhatIfResourceRegions' doc comment.
	// Without this, every resource in a what-if/scenario/--optimize run was
	// priced against region's single catalog regardless of its own
	// declared Region, the same confirmed multi-region pricing bug
	// loadAndEstimate had for the plain (non-what-if) tree.
	if err := p.load(collectWhatIfResourceRegions(infra), region); err != nil {
		return whatIfNode{}, err
	}
	regionalCatalogs := p.catalogs
	catalog := regionalCatalogs[strings.ToLower(strings.TrimSpace(region))]

	root := whatIfNode{
		Resource: model.Resource{Type: "infrastructure", Name: infra.Name},
		Monthly:  0,
	}

	for _, resource := range infra.Resources {
		node := estimateWhatIfResource(resource, catalog, regionalCatalogs)
		root.Children = append(root.Children, node)
		root.Monthly += node.Monthly
	}

	return root, nil
}

// catalogForWhatIfResource returns resource's own region's catalog when
// regionalCatalogs has one loaded for it, otherwise defaultCatalog -- the
// same fallback rule as cost.Calculator.catalogFor, reimplemented here since
// this function builds a whatIfNode tree directly rather than routing
// through cost.Calculator.
func catalogForWhatIfResource(resource model.Resource, defaultCatalog *cost.PriceCatalog, regionalCatalogs map[string]*cost.PriceCatalog) *cost.PriceCatalog {
	region := strings.ToLower(strings.TrimSpace(resource.Region))
	if region == "" {
		return defaultCatalog
	}
	if regional, ok := regionalCatalogs[region]; ok {
		return regional
	}
	return defaultCatalog
}

func estimateWhatIfResource(resource model.Resource, defaultCatalog *cost.PriceCatalog, regionalCatalogs map[string]*cost.PriceCatalog) whatIfNode {
	node := whatIfNode{Resource: resource}

	catalog := catalogForWhatIfResource(resource, defaultCatalog, regionalCatalogs)
	hourly, err := catalog.HourlyRate(resource)
	if err != nil {
		node.NotAvailable = true
		node.NotAvailableReason = err.Error()
	} else {
		node.Monthly = catalog.MonthlyFromHourly(resource, hourly)
		node.AssumedVolumeReason, node.AssumedVolume, node.AssumedNotMeasurable = catalog.AssumedInfo(resource)
	}

	for _, child := range resource.Children {
		childNode := estimateWhatIfResource(child, defaultCatalog, regionalCatalogs)
		node.Children = append(node.Children, childNode)
		node.Monthly += childNode.Monthly
	}

	return node
}

// requiredTargetFlags lists per-resource what-if flags that must be paired with
// --target/-t. Without an explicit target, applying these blindly to "whichever
// matching resource is found" produces surprising results in trees with more
// than one candidate (e.g. two ebs volumes), so it is a hard error instead of
// a silent heuristic pick.
var requiredTargetFlags = map[string]bool{
	"iops":                 true,
	"throughput":           true,
	"shards":               true,
	"snapshot-size":        true,
	"nat-data":             true,
	"multi-az":             true,
	"rds-backup-retention": true,
	"dynamo-rcu":           true,
	"dynamo-wcu":           true,
	"root-volume-size":     true,
	"root-volume-type":     true,
	"volume-size":          true,
	"volume-type":          true,
	"instance-class":       true,
	"storage-type":         true,
	"allocated-storage":    true,
	"backup-storage":       true,
	"no-multi-az":          true,
	"dynamo-mode":          true,
	"table-class":          true,
	"nat-type":             true,
	"lb-type":              true,
	"lb-scheme":            true,
	"retention-days":       true,
	"hours-per-month":      true,
	"lambda-memory":        true,
	"lambda-architecture":  true,
	"ecs-vcpu":             true,
	"ecs-memory":           true,
}

func applyFlag(infra *model.Infrastructure, key, raw, target string) (bool, string, bool, error) {
	switch key {
	case "iops":
		op, err := parseNumericOperand(raw, "iops")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "iops", target, true, func(r model.Resource) bool {
			return r.Type == "rds" || r.Type == "rds_cluster" || r.Type == "ebs"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		switch {
		case ref.Type == "opensearch_domain":
			if !strings.EqualFold(ref.VolumeType, "io1") {
				return false, "", false, i18n.Errorf("--iops on an OpenSearch domain is only priced for io1 volumes (%q is %s)", ref.Name, volumeTypeLabel(ref.VolumeType))
			}
			ref.OpenSearchIOPS = int(op.applyTo(float64(ref.OpenSearchIOPS)))
		case strings.HasPrefix(ref.Type, "fsx_"):
			ref.FSxProvisionedIOPS = int(op.applyTo(float64(ref.FSxProvisionedIOPS)))
		default:
			ref.IOPS = int(op.applyTo(float64(ref.IOPS)))
		}
		return true, targetName(*ref), false, nil

	case "throughput":
		op, err := parseNumericOperand(raw, "throughput")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "throughput", target, true, func(r model.Resource) bool {
			return r.Type == "rds" || r.Type == "rds_cluster" || r.Type == "ebs"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		switch {
		case ref.Type == "msk_cluster":
			if err := checkMSKStorage(*ref, "throughput"); err != nil {
				return false, "", false, err
			}
			ref.MSKProvisionedThroughputMibps = int(op.applyTo(float64(ref.MSKProvisionedThroughputMibps)))
		case strings.HasPrefix(ref.Type, "fsx_"):
			v := int(op.applyTo(float64(ref.FSxThroughputCapacity)))
			if ref.Type == "fsx_lustre_file_system" {
				if err := checkLustreThroughput(*ref, v); err != nil {
					return false, "", false, err
				}
			}
			ref.FSxThroughputCapacity = v
		default:
			ref.Throughput = op.applyTo(ref.Throughput)
		}
		return true, targetName(*ref), false, nil

	case "shards":
		op, err := parseNumericOperand(raw, "shards")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveExplicitTarget(infra, "shards", target)
		if err != nil {
			return false, "", false, err
		}
		if ref.KinesisStreamMode == "ON_DEMAND" {
			return false, "", false, i18n.Errorf("--shards does not apply to %q: an on-demand stream is billed by traffic, not by shard", ref.Name)
		}
		// An undeclared count is priced as 1 shard.
		shards := int(op.applyTo(float64(max(ref.KinesisStreamShardCount, 1))))
		if shards < 1 {
			return false, "", false, i18n.Errorf("--shards must leave the stream with at least 1 shard")
		}
		ref.KinesisStreamShardCount = shards
		setConsumerShards(infra.Resources, *ref)
		return true, targetName(*ref), false, nil

	case "snapshot-size":
		op, err := parseNumericOperand(raw, "snapshot-size")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "snapshot-size", target, true, func(r model.Resource) bool {
			return r.Type == "rds" || r.Type == "rds_cluster" || r.Type == "ebs"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.SnapshotSize = int(op.applyTo(float64(ref.SnapshotSize)))
		return true, targetName(*ref), false, nil

	case "data-out":
		op, err := parseSizeOperand(raw, "data-out")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "data-out", target, false, func(r model.Resource) bool {
			return r.Type == "vpc" || r.Type == "ec2" || r.Type == "nat_gateway"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.DataOutGB = op.applyTo(ref.DataOutGB)
		return true, targetName(*ref), false, nil

	case "nat-data":
		op, err := parseNumericOperand(raw, "nat-data")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "nat-data", target, false, func(r model.Resource) bool {
			return r.Type == "nat_gateway"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.NATDataGB = op.applyTo(ref.NATDataGB)
		return true, targetName(*ref), false, nil

	case "elastic-ips":
		op, err := parseNumericOperand(raw, "elastic-ips")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "elastic-ips", target, false, func(r model.Resource) bool {
			return r.Type == "vpc" || r.Type == "eip"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.ElasticIPs = int(op.applyTo(float64(ref.ElasticIPs)))
		return true, targetName(*ref), false, nil

	case "multi-az":
		ref, err := resolveTargetOrFallback(infra, "multi-az", target, false, func(r model.Resource) bool {
			return r.Type == "rds" || r.Type == "rds_cluster"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.MultiAZ = true
		return true, targetName(*ref), false, nil

	case "no-multi-az":
		ref, err := resolveTargetOrFallback(infra, "no-multi-az", target, false, func(r model.Resource) bool {
			return r.Type == "rds" || r.Type == "rds_cluster"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.MultiAZ = false
		return true, targetName(*ref), false, nil

	case "rds-backup-retention":
		op, err := parseNumericOperand(raw, "rds-backup-retention")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "rds-backup-retention", target, false, func(r model.Resource) bool {
			return r.Type == "rds" || r.Type == "rds_cluster"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.BackupDays = int(op.applyTo(float64(ref.BackupDays)))
		return true, targetName(*ref), false, nil

	case "dynamo-rcu":
		op, err := parseNumericOperand(raw, "dynamo-rcu")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "dynamo-rcu", target, false, func(r model.Resource) bool {
			return r.Type == "dynamodb_table"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.DynamoRCU = int(op.applyTo(float64(ref.DynamoRCU)))
		return true, targetName(*ref), false, nil

	case "dynamo-wcu":
		op, err := parseNumericOperand(raw, "dynamo-wcu")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "dynamo-wcu", target, false, func(r model.Resource) bool {
			return r.Type == "dynamodb_table"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.DynamoWCU = int(op.applyTo(float64(ref.DynamoWCU)))
		return true, targetName(*ref), false, nil

	case "dynamo-mode":
		mode, err := validateEnum(raw, "dynamo-mode", "provisioned", "on-demand")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "dynamo-mode", target, false, func(r model.Resource) bool {
			return r.Type == "dynamodb_table"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.DynamoMode = mode
		return true, targetName(*ref), false, nil

	case "table-class":
		class, err := validateEnum(raw, "table-class", "standard", "standard-infrequent-access")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "table-class", target, false, func(r model.Resource) bool {
			return r.Type == "dynamodb_table"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.TableClass = class
		return true, targetName(*ref), false, nil

	case "instance-type":
		instanceType := strings.ToLower(strings.TrimSpace(raw))
		if instanceType == "" {
			return false, "", false, i18n.Errorf("--instance-type requires a value")
		}

		if target != "" {
			// An Auto Scaling group whose instance type isn't in the
			// configuration (a mixed_instances_policy, or a launch template
			// from elsewhere) is reported as not priced, with a tip to try
			// one of its types here: the simulated type resolves it into
			// the same fleet the parser builds when the type is known.
			if ref, err := FindResourceByNameExact(infra.Resources, target); err == nil && ref.Type == "autoscaling_group_unresolved" {
				ref.Type = "ec2"
				ref.InstanceType = instanceType
				return true, targetName(*ref), false, nil
			}
			ref, err := resolveExplicitTarget(infra, "instance-type", target)
			if err != nil {
				return false, "", false, err
			}
			if err := setInstanceType(ref, instanceType); err != nil {
				return false, "", false, err
			}
			return true, targetName(*ref), false, nil
		}

		count := applyToAll(&infra.Resources, func(r *model.Resource) bool {
			if r.Type != "ec2" {
				return false
			}
			r.InstanceType = instanceType
			return true
		})
		if count == 0 {
			return false, "", false, nil
		}
		resultTarget := "ec2"
		global := false
		if count > 1 {
			resultTarget = "all_ec2"
			global = true
		}
		return true, resultTarget, global, nil

	case "count", "desired-capacity":
		// Setting Count alone isn't enough when v is 0: resourceCount
		// (pkg/cost/prices.go) only treats a resource as genuinely running 0
		// instances when DesiredZero is also true -- otherwise Count==0 reads
		// as "no explicit count declared" and falls through to pricing the
		// resource at its AutoScalingMax/Min instead, the same "confirmed
		// scale-to-zero looked like an overcharge" bug the parser's own
		// DesiredZero handling exists to prevent (see model.Resource.DesiredZero's
		// doc comment). Must also clear DesiredZero back to false on a
		// what-if that scales back up off of an originally-zero declaration.
		// A +N/-N starts from the count the price uses: an undeclared count
		// is 1 (or the group's min_size), not 0.
		return applyIntFlagToEC2(infra, key, raw, target,
			cost.EffectiveCount,
			func(r *model.Resource, v int) {
				r.Count = v
				r.DesiredZero = v == 0
			})

	case "auto-scaling-min":
		return applyIntFlagToEC2(infra, key, raw, target,
			func(r model.Resource) int { return r.AutoScalingMin },
			func(r *model.Resource, v int) { r.AutoScalingMin = v })

	case "auto-scaling-max":
		return applyIntFlagToEC2(infra, key, raw, target,
			func(r model.Resource) int { return r.AutoScalingMax },
			func(r *model.Resource, v int) { r.AutoScalingMax = v })

	case "root-volume-size":
		op, err := parseNumericOperand(raw, "root-volume-size")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "root-volume-size", target, true, func(r model.Resource) bool {
			return r.Type == "ec2"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.SizeGB = int(op.applyTo(float64(ref.SizeGB)))
		return true, targetName(*ref), false, nil

	case "root-volume-type":
		volumeType, err := validateEnum(raw, "root-volume-type", "gp2", "gp3", "io1", "io2", "st1", "sc1")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "root-volume-type", target, true, func(r model.Resource) bool {
			return r.Type == "ec2"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.VolumeType = volumeType
		return true, targetName(*ref), false, nil

	case "volume-size":
		op, err := parseNumericOperand(raw, "volume-size")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "volume-size", target, true, func(r model.Resource) bool {
			return r.Type == "ebs"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		if ref.Type == "opensearch_domain" && strings.TrimSpace(ref.VolumeType) == "" {
			return false, "", false, i18n.Errorf("%q declares no EBS volume type, which sets the price per GB: add --volume-type", ref.Name)
		}
		if ref.Type == "msk_cluster" {
			if err := checkMSKStorage(*ref, "volume-size"); err != nil {
				return false, "", false, err
			}
		}
		ref.SizeGB = int(op.applyTo(float64(ref.SizeGB)))
		return true, targetName(*ref), false, nil

	case "volume-type":
		volumeType, err := validateEnum(raw, "volume-type", "gp2", "gp3", "io1", "io2", "st1", "sc1")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "volume-type", target, true, func(r model.Resource) bool {
			return r.Type == "ebs"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.VolumeType = volumeType
		return true, targetName(*ref), false, nil

	case "instance-class":
		instanceClass := strings.ToLower(strings.TrimSpace(raw))
		if instanceClass == "" {
			return false, "", false, i18n.Errorf("--instance-class requires a value")
		}
		ref, err := resolveTargetOrFallback(infra, "instance-class", target, true, func(r model.Resource) bool {
			return r.Type == "rds" || r.Type == "rds_cluster" || r.Type == "elasticache_cluster"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		// ElastiCache's and MemoryDB's model InstanceType is the composed
		// "<node type>_<engine>" key (see pkg/parser's
		// aws_elasticache_cluster and aws_memorydb_cluster cases). The flag
		// value is the bare node type ("cache.r6g.large") — carry the
		// current engine suffix over so pricing still resolves. An explicit
		// "_<engine>" in the flag value is left as given.
		if (ref.Type == "elasticache_cluster" || ref.Type == "memorydb_cluster") && !strings.Contains(instanceClass, "_") {
			if _, engine, found := strings.Cut(ref.InstanceType, "_"); found {
				instanceClass = instanceClass + "_" + engine
			}
		}
		ref.InstanceType = instanceClass
		return true, targetName(*ref), false, nil

	case "storage-type":
		storageType, err := validateEnum(raw, "storage-type", "gp2", "gp3", "io1", "io2")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "storage-type", target, true, func(r model.Resource) bool {
			return r.Type == "rds" || r.Type == "rds_cluster"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.VolumeType = storageType
		return true, targetName(*ref), false, nil

	case "allocated-storage":
		op, err := parseNumericOperand(raw, "allocated-storage")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "allocated-storage", target, true, func(r model.Resource) bool {
			return r.Type == "rds" || r.Type == "rds_cluster"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.SizeGB = int(op.applyTo(float64(ref.SizeGB)))
		return true, targetName(*ref), false, nil

	case "backup-storage":
		op, err := parseNumericOperand(raw, "backup-storage")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "backup-storage", target, true, func(r model.Resource) bool {
			return r.Type == "rds" || r.Type == "rds_cluster"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.BackupStorage = op.applyTo(ref.BackupStorage)
		return true, targetName(*ref), false, nil

	case "data-in":
		op, err := parseSizeOperand(raw, "data-in")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "data-in", target, false, func(r model.Resource) bool {
			return r.Type == "vpc" || r.Type == "ec2" || r.Type == "nat_gateway"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.DataInGB = op.applyTo(ref.DataInGB)
		return true, targetName(*ref), false, nil

	case "nat-type":
		natType, err := validateEnum(raw, "nat-type", "public", "private")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "nat-type", target, false, func(r model.Resource) bool {
			return r.Type == "nat_gateway"
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.NATType = natType
		return true, targetName(*ref), false, nil

	case "lb-type":
		lbType, err := validateEnum(raw, "lb-type", "application", "network", "gateway")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "lb-type", target, false, func(r model.Resource) bool {
			return cost.IsLoadBalancerType(strings.ToLower(r.Type))
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.LBType = lbType
		if lbType == "gateway" {
			ref.PublicIPv4Count = 0 // always private
		}
		return true, targetName(*ref), false, nil

	case "lb-scheme":
		lbScheme, err := validateEnum(raw, "lb-scheme", "internet-facing", "internal")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "lb-scheme", target, false, func(r model.Resource) bool {
			return cost.IsLoadBalancerType(strings.ToLower(r.Type))
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.LBScheme = lbScheme
		if lbScheme == "internal" {
			ref.PublicIPv4Count = 0
		} else if ref.PublicIPv4Count == 0 {
			kind := strings.ToLower(ref.Type)
			switch ref.LBType {
			case "application":
				kind = "alb"
			case "network":
				kind = "nlb"
			case "gateway":
				kind = "gwlb"
			}
			ref.PublicIPv4Count = cost.MinLoadBalancerIPv4s(kind)
		}
		return true, targetName(*ref), false, nil

	case "retention-days":
		op, err := parseNumericOperand(raw, "retention-days")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveTargetOrFallback(infra, "retention-days", target, false, func(r model.Resource) bool {
			switch strings.ToLower(r.Type) {
			case "cloudwatch_log_group", "s3_bucket", "ebs", "dynamodb_table":
				return true
			default:
				return false
			}
		})
		if err != nil || ref == nil {
			return false, "", false, err
		}
		ref.RetentionDays = int(op.applyTo(float64(ref.RetentionDays)))
		return true, targetName(*ref), false, nil

	case "hours-per-month":
		op, err := parseNumericOperand(raw, "hours-per-month")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveExplicitTarget(infra, "hours-per-month", target)
		if err != nil {
			return false, "", false, err
		}
		// Not declared means always on, which is where a signed change starts.
		current := ref.HoursPerMonth
		if current <= 0 {
			current = float64(cost.HoursPerMonth)
		}
		hours := op.applyTo(current)
		if hours <= 0 {
			// 0 is how a resource says "not declared": it would be priced
			// as always on.
			return false, "", false, i18n.Errorf("--hours-per-month: needs more than 0 hours (got %s from %g); remove the resource to price it off", raw, current)
		}
		if op.mode == numericAdd && hours > float64(cost.HoursPerMonth) {
			return false, "", false, i18n.Errorf("--hours-per-month: %s from %g is more than the %d hours of a month", raw, current, cost.HoursPerMonth)
		}
		ref.HoursPerMonth = hours
		ref.ScheduledHours = false
		return true, targetName(*ref), false, nil

	case "lambda-memory":
		op, err := parseNumericOperand(raw, "lambda-memory")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveExplicitTarget(infra, "lambda-memory", target)
		if err != nil {
			return false, "", false, err
		}
		ref.LambdaMemoryMB = int(op.applyTo(float64(ref.LambdaMemoryMB)))
		return true, targetName(*ref), false, nil

	case "lambda-architecture":
		arch, err := validateEnum(raw, "lambda-architecture", "x86_64", "arm64")
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveExplicitTarget(infra, "lambda-architecture", target)
		if err != nil {
			return false, "", false, err
		}
		if arch == "x86_64" {
			arch = ""
		}
		ref.LambdaArchitecture = arch
		return true, targetName(*ref), false, nil

	case "ecs-vcpu", "ecs-memory":
		op, err := parseNumericOperand(raw, key)
		if err != nil {
			return false, "", false, err
		}
		ref, err := resolveExplicitTarget(infra, key, target)
		if err != nil {
			return false, "", false, err
		}
		if ref.ECSEC2LaunchType {
			what := i18n.N("runs on the EC2 launch type")
			if ref.Type == "ecs_task_definition" {
				what = i18n.N("is declared only for EC2/EXTERNAL")
			}
			return false, "", false, i18n.Errorf("--%s: %s %s; its cost is the EC2 instances', not a Fargate task size", key, targetName(*ref), what)
		}
		if err := applyECSTaskSize(ref, key, op); err != nil {
			return false, "", false, err
		}
		return true, targetName(*ref), false, nil

	case "os":
		osName := strings.TrimSpace(strings.ToLower(raw))
		switch osName {
		case "linux", "windows", "rhel", "sles":
		default:
			return false, "", false, i18n.Errorf("invalid value for --os: %q (allowed: linux|windows|rhel|sles)", raw)
		}

		if target != "" {
			ref, err := resolveExplicitTarget(infra, "os", target)
			if err != nil {
				return false, "", false, err
			}
			setDeclaredOS(ref, osName)
			return true, targetName(*ref), false, nil
		}

		count := applyToAll(&infra.Resources, func(r *model.Resource) bool {
			if r.Type != "ec2" {
				return false
			}
			setDeclaredOS(r, osName)
			return true
		})
		if count == 0 {
			return false, "", false, nil
		}
		resultTarget := "ec2"
		global := false
		if count > 1 {
			resultTarget = "all_ec2"
			global = true
		}
		return true, resultTarget, global, nil

	case "region":
		region := strings.TrimSpace(strings.ToLower(raw))
		if region == "" {
			return false, "", false, i18n.Errorf("--region requires a valid region code")
		}
		infra.Region = region
		applyToAll(&infra.Resources, func(r *model.Resource) bool {
			r.Region = region
			return false
		})
		return true, "global", true, nil
	}

	return false, "", false, nil
}

// numericMode selects how a numeric what-if operand combines with the resource's
// current value: absolute set, or a signed delta (clamped at 0).
type numericMode int

const (
	numericSet numericMode = iota
	numericAdd
	numericSub
)

type numericOperand struct {
	mode  numericMode
	value float64
}

// applyTo combines the operand with a resource's current value and clamps the
// result at 0, since none of the numeric what-if fields (IOPS, throughput, etc.)
// are meaningful negative.
func (op numericOperand) applyTo(current float64) float64 {
	var result float64
	switch op.mode {
	case numericAdd:
		result = current + op.value
	case numericSub:
		result = current - op.value
	default:
		result = op.value
	}
	if result < 0 {
		return 0
	}
	return result
}

// parseNumericOperand parses "3000" as an absolute set, "+3000" as a positive
// delta, and "-3000" as a negative delta.
func parseNumericOperand(raw, flagName string) (numericOperand, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return numericOperand{}, i18n.Errorf("--%s requires a numeric value (e.g. 3000, +3000, -3000)", flagName)
	}

	mode := numericSet
	numPart := trimmed
	switch trimmed[0] {
	case '+':
		mode = numericAdd
		numPart = trimmed[1:]
	case '-':
		mode = numericSub
		numPart = trimmed[1:]
	}

	value, err := strconv.ParseFloat(strings.TrimSpace(numPart), 64)
	if err != nil || value < 0 {
		return numericOperand{}, i18n.Errorf("--%s requires a numeric value (e.g. 3000, +3000, -3000)", flagName)
	}
	return numericOperand{mode: mode, value: value}, nil
}

// resolveTargetOrFallback resolves an explicit --target if given (hard-erroring
// on not-found, ambiguity, or an incompatible resource type), or falls back to
// the old depth-based heuristic when no target was provided for flags that don't
// require one.
func resolveTargetOrFallback(infra *model.Infrastructure, flagKey, target string, deepest bool, match func(model.Resource) bool) (*model.Resource, error) {
	if target != "" {
		return resolveExplicitTarget(infra, flagKey, target)
	}
	return selectResource(infra.Resources, deepest, match), nil
}

// resolveExplicitTarget finds the exact resource named by target and checks
// it supports flagKey, per resourcespec.Registry.
func resolveExplicitTarget(infra *model.Infrastructure, flagKey, target string) (*model.Resource, error) {
	ref, err := FindResourceByNameExact(infra.Resources, target)
	if err != nil {
		return nil, err
	}
	if err := checkFlagCompatibility(flagKey, ref.Type); err != nil {
		return nil, err
	}
	return ref, nil
}

func checkFlagCompatibility(flagKey, resourceType string) error {
	types := resourcespec.TypesFor(flagKey)
	if types == nil {
		return nil
	}
	rt := strings.ToLower(strings.TrimSpace(resourceType))
	if resourcespec.HasType(flagKey, rt) {
		return nil
	}
	return i18n.Errorf("--%s does not apply to resource type %q; supported types: %s", flagKey, resourceType, strings.Join(types, ", "))
}

// FindResourceByNameExact walks the whole tree looking for a case-insensitive
// exact name match. It errors instead of silently picking one when the name is
// missing or ambiguous, since what-if targeting must be precise. A target of
// "name#N" (e.g. "app#3") disambiguates between several resources sharing the
// same name by picking the Nth match (1-based) in tree-walk order — the same
// order Terraform's own count/for_each expansion produces the resources in,
// and the same "#N" counter the tool already uses internally for path keys.
// Exported so pkg/writeback's own target resolution (see its findResource)
// stays in exact sync with what the what-if simulator itself accepted —
// see FindResourceByNameExact's own regression history for why a second,
// simpler implementation there previously drifted out of sync and silently
// rejected every "#N"-disambiguated target.
func FindResourceByNameExact(resources []model.Resource, target string) (*model.Resource, error) {
	// A Terraform address (e.g. "aws_instance.web") is always globally
	// unique, unlike a bare display name — so a match here short-circuits
	// name resolution entirely, with no ambiguity check needed. This is
	// what lets the VS Code extension (which reads each resource's address
	// straight from the JSON export — see pkg/tree/export_json.go) target
	// precisely even when two resources share the same display name, a
	// case a bare name never disambiguates on its own.
	// The same address in several Terragrunt/Atmos stacks is the exception:
	// "address#N" picks the Nth, and without an index the first one wins.
	if matches := resourcesByAddress(resources, target); len(matches) > 0 {
		return matches[0], nil
	}
	baseName, index, hasIndex := parseTargetIndex(target)
	matches := resourcesMatching(resources, baseName)

	if len(matches) == 0 {
		return nil, i18n.Errorf("target %q not found in infrastructure", target)
	}

	if hasIndex {
		if index < 1 || index > len(matches) {
			return nil, i18n.Errorf("target %q: index %d out of range (%d resources named %q, valid range 1-%d)", target, index, len(matches), baseName, len(matches))
		}
		return matches[index-1], nil
	}

	if len(matches) > 1 {
		return nil, i18n.Errorf("target %q is ambiguous: %d resources share this name; disambiguate with %s#1 through %s#%d (in tree order), or rename resources to make it unique", target, len(matches), baseName, baseName, len(matches))
	}
	return matches[0], nil
}

// resourcesMatching are the resources a target without "#N" names, in tree
// order: the ones with that address or, when there are none, that name.
func resourcesMatching(resources []model.Resource, target string) []*model.Resource {
	if matches := resourcesByAddress(resources, target); len(matches) > 0 {
		return matches
	}
	return resourcesBy(resources, target, func(r *model.Resource) string { return r.Name })
}

func resourcesByAddress(resources []model.Resource, target string) []*model.Resource {
	if strings.TrimSpace(target) == "" {
		return nil // most inputs have no addresses at all
	}
	return resourcesBy(resources, target, func(r *model.Resource) string { return r.Address })
}

func resourcesBy(resources []model.Resource, value string, field func(*model.Resource) string) []*model.Resource {
	want := strings.ToLower(strings.TrimSpace(value))
	var matches []*model.Resource
	var walk func(items []model.Resource)
	walk = func(items []model.Resource) {
		for i := range items {
			if strings.ToLower(strings.TrimSpace(field(&items[i]))) == want {
				matches = append(matches, &items[i])
			}
			walk(items[i].Children)
		}
	}
	walk(resources)
	return matches
}

// ParseTargetIndex is parseTargetIndex, exported so pkg/writeback's own-schema
// (YAML/JSON) resource lookup can parse a "name#N" target with the exact
// same base-name/1-based-index rules FindResourceByNameExact uses for the
// in-memory simulated infrastructure — the two need to agree on what "#2"
// means, since a Terraform-style HCL target never reaches this parsing at
// all (findResourceBlocks locates its one shared block by type+name only).
func ParseTargetIndex(target string) (base string, index int, hasIndex bool) {
	return parseTargetIndex(target)
}

// parseTargetIndex splits a "name#N" target into its base name and 1-based
// index. Returns hasIndex=false (and the target unchanged) when there's no
// "#N" suffix, so plain names keep working exactly as before.
func parseTargetIndex(target string) (base string, index int, hasIndex bool) {
	trimmed := strings.TrimSpace(target)
	i := strings.LastIndex(trimmed, "#")
	if i < 0 || i == len(trimmed)-1 {
		return trimmed, 0, false
	}
	n, err := strconv.Atoi(trimmed[i+1:])
	if err != nil || n < 1 {
		return trimmed, 0, false
	}
	return trimmed[:i], n, true
}

// parseSizeGBOrTB parses a data-size flag value ("100", "100gb", or "2tb")
// into a GB float64. Shared by --data-out and --data-in, which only differ in
// the flag name used for the error message.
func parseSizeGBOrTB(raw, flagName string) (float64, error) {
	clean := strings.TrimSpace(strings.ToLower(raw))
	multiplier := 1.0

	switch {
	case strings.HasSuffix(clean, "tb"):
		multiplier = 1024
		clean = strings.TrimSuffix(clean, "tb")
	case strings.HasSuffix(clean, "gb"):
		clean = strings.TrimSuffix(clean, "gb")
	}

	value, err := strconv.ParseFloat(strings.TrimSpace(clean), 64)
	if err != nil || value < 0 {
		return 0, i18n.Errorf("--%s requires a size in GB or TB (e.g. 500, 2TB, +100, -100)", flagName)
	}
	return value * multiplier, nil
}

// parseSizeOperand is parseNumericOperand for a size: "500", "2TB", and
// "+100" / "-1TB" to change the current value.
func parseSizeOperand(raw, flagName string) (numericOperand, error) {
	op, size := numericOperand{mode: numericSet}, strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(size, "+"):
		op.mode, size = numericAdd, size[1:]
	case strings.HasPrefix(size, "-"):
		op.mode, size = numericSub, size[1:]
	}
	value, err := parseSizeGBOrTB(size, flagName)
	if err != nil {
		return numericOperand{}, err
	}
	op.value = value
	return op, nil
}

// validateEnum lowercases/trims raw and checks it against an allowed set,
// returning a formatted error listing the allowed values otherwise.
func validateEnum(raw, flagName string, allowed ...string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	for _, candidate := range allowed {
		if value == candidate {
			return value, nil
		}
	}
	return "", i18n.Errorf("invalid value for --%s: %q (allowed: %s)", flagName, raw, strings.Join(allowed, "|"))
}

// applyIntFlagToEC2 applies a numeric operand to an int field on ec2
// resources, either the single --target given or every ec2 resource when no
// target is given (mirroring --os). Used by --count, --desired-capacity,
// --auto-scaling-min, and --auto-scaling-max, which only differ in which
// field they read/write.
func applyIntFlagToEC2(infra *model.Infrastructure, key, raw, target string, get func(model.Resource) int, set func(*model.Resource, int)) (bool, string, bool, error) {
	op, err := parseNumericOperand(raw, key)
	if err != nil {
		return false, "", false, err
	}

	if target != "" {
		ref, err := resolveExplicitTarget(infra, key, target)
		if err != nil {
			return false, "", false, err
		}
		set(ref, int(op.applyTo(float64(get(*ref)))))
		return true, targetName(*ref), false, nil
	}

	count := applyToAll(&infra.Resources, func(r *model.Resource) bool {
		if r.Type != "ec2" {
			return false
		}
		set(r, int(op.applyTo(float64(get(*r)))))
		return true
	})
	if count == 0 {
		return false, "", false, nil
	}
	resultTarget := "ec2"
	global := false
	if count > 1 {
		resultTarget = "all_ec2"
		global = true
	}
	return true, resultTarget, global, nil
}

// setInstanceType applies --instance-type to a targeted resource, whose
// model doesn't always hold the bare type in InstanceType: a SageMaker app
// keeps its app_type there, a Dedicated Host its family (what it is billed
// by), and an M2 environment the composed "<type>_<engine>" key.
func setInstanceType(r *model.Resource, instanceType string) error {
	switch r.Type {
	case "sagemaker_app":
		if r.InstanceType == "tensorboard" || r.InstanceType == "canvas" {
			return i18n.Errorf("--instance-type does not apply to a %s app: AWS bills it at one rate, whatever the instance type", r.InstanceType)
		}
		r.SageMakerAppInstanceType = instanceType
		return nil
	case "ec2_dedicated_host":
		instanceType, _, _ = strings.Cut(instanceType, ".")
	case "m2_environment":
		if _, engine, found := strings.Cut(r.InstanceType, "_"); found && !strings.Contains(instanceType, "_") {
			instanceType += "_" + engine
		}
	}
	r.InstanceType = instanceType
	return nil
}

// checkMSKStorage refuses an EBS storage flag on Express brokers, which
// have no volumes to size: their storage is billed by the GB stored.
func checkMSKStorage(r model.Resource, flag string) error {
	if strings.HasPrefix(strings.ToLower(r.InstanceType), "express.") {
		return i18n.Errorf("--%s does not apply to %q: Express brokers have no volumes, AWS bills the data stored", flag, r.Name)
	}
	return nil
}

// checkLustreThroughput refuses a per_unit_storage_throughput AWS doesn't
// sell for r's deployment and storage type: the value picks the storage
// rate, so an invalid one has no price.
func checkLustreThroughput(r model.Resource, v int) error {
	dt := strings.ToUpper(strings.TrimSpace(r.FSxDeploymentType))
	if dt == "" || strings.HasPrefix(dt, "SCRATCH") {
		return i18n.Errorf("--throughput does not apply to %q: a Scratch file system has a fixed throughput, included in its storage price", r.Name)
	}
	var allowed []int
	switch storage := strings.ToLower(r.VolumeType); {
	case strings.HasPrefix(storage, "hdd"):
		allowed = []int{12, 40}
	case storage != "" && storage != "ssd":
		return i18n.Errorf("--throughput has no price per TiB for %q's storage type %s", r.Name, storage)
	case dt == "PERSISTENT_1":
		allowed = []int{50, 100, 200}
	default:
		allowed = []int{125, 250, 500, 1000}
	}
	if slices.Contains(allowed, v) {
		return nil
	}
	return i18n.Errorf("--throughput %d isn't sold for %q (MB/s per TiB; allowed: %s)", v, r.Name, strings.Trim(strings.ReplaceAll(fmt.Sprint(allowed), " ", ", "), "[]"))
}

// volumeTypeLabel names a volume type in a message.
func volumeTypeLabel(volumeType string) string {
	if v := strings.TrimSpace(volumeType); v != "" {
		return v
	}
	return i18n.N("not declared")
}

// setConsumerShards gives stream's enhanced fan-out consumers its new shard
// count: each one is billed per shard of the stream it reads.
func setConsumerShards(resources []model.Resource, stream model.Resource) {
	key := stream.Address
	if key == "" {
		key = stream.Name
	}
	for i := range resources {
		r := &resources[i]
		if r.Type == "kinesis_stream_consumer" && r.KinesisConsumerStream == key && r.StackPath == stream.StackPath {
			r.KinesisConsumerShardCount = stream.KinesisStreamShardCount
		}
		setConsumerShards(r.Children, stream)
	}
}

func selectResource(resources []model.Resource, deepest bool, match func(model.Resource) bool) *model.Resource {
	var selected *model.Resource
	selectedDepth := -1
	if !deepest {
		selectedDepth = 1<<31 - 1
	}

	var walk func(items []model.Resource, depth int)
	walk = func(items []model.Resource, depth int) {
		for i := range items {
			candidate := &items[i]
			if match(*candidate) {
				if deepest {
					if depth > selectedDepth {
						selected = candidate
						selectedDepth = depth
					}
				} else {
					if depth < selectedDepth {
						selected = candidate
						selectedDepth = depth
					}
				}
			}
			if len(candidate.Children) > 0 {
				walk(candidate.Children, depth+1)
			}
		}
	}

	walk(resources, 0)
	return selected
}

func applyToAll(resources *[]model.Resource, update func(*model.Resource) bool) int {
	count := 0
	var walk func(items []model.Resource)
	walk = func(items []model.Resource) {
		for i := range items {
			if update(&items[i]) {
				count++
			}
			if len(items[i].Children) > 0 {
				walk(items[i].Children)
			}
		}
	}
	walk(*resources)
	return count
}

func targetName(resource model.Resource) string {
	name := strings.TrimSpace(resource.Name)
	if name != "" {
		return name
	}
	return strings.TrimSpace(resource.Type)
}

func detectPrimaryImpactedResource(previous, current whatIfNode) string {
	prevMap := flattenWhatIfMonthly(previous)
	currMap := flattenWhatIfMonthly(current)
	bestKey := ""
	bestDelta := 0.0

	for key, curr := range currMap {
		if key == "" {
			continue
		}
		prev := prevMap[key]
		delta := curr.monthly - prev.monthly
		if math.Abs(delta) > math.Abs(bestDelta) {
			bestDelta = delta
			bestKey = key
		}
	}

	if bestKey == "" {
		return ""
	}
	return currMap[bestKey].name
}

type flatWhatIfMonthly struct {
	monthly float64
	name    string
}

func flattenWhatIfMonthly(root whatIfNode) map[string]flatWhatIfMonthly {
	result := map[string]flatWhatIfMonthly{}
	var walk func(node whatIfNode, path []string)
	walk = func(node whatIfNode, path []string) {
		if len(path) > 0 {
			key := strings.ToLower(strings.Join(path, "/"))
			result[key] = flatWhatIfMonthly{monthly: node.Monthly, name: targetName(node.Resource)}
		}

		nameCount := map[string]int{}
		for _, child := range node.Children {
			segment := nodePathName(child.Resource)
			nameCount[segment]++
			next := append(append([]string{}, path...), fmt.Sprintf("%s#%d", segment, nameCount[segment]))
			walk(child, next)
		}
	}
	walk(root, nil)
	return result
}

func buildDeltaByKey(oldRoot, newRoot whatIfNode) map[string]float64 {
	oldMap := flattenWhatIfMonthly(oldRoot)
	newMap := flattenWhatIfMonthly(newRoot)
	result := map[string]float64{}

	for key, current := range newMap {
		old := oldMap[key]
		result[key] = current.monthly - old.monthly
	}
	return result
}

func nodePathName(resource model.Resource) string {
	name := strings.TrimSpace(strings.ToLower(resource.Name))
	if name != "" {
		return name
	}
	return strings.TrimSpace(strings.ToLower(resource.Type))
}

func cloneInfrastructure(infra model.Infrastructure) model.Infrastructure {
	cloned := infra
	cloned.Resources = cloneResources(infra.Resources)
	return cloned
}

func cloneResources(resources []model.Resource) []model.Resource {
	if len(resources) == 0 {
		return nil
	}
	cloned := make([]model.Resource, len(resources))
	for i := range resources {
		cloned[i] = resources[i]
		cloned[i].Children = cloneResources(resources[i].Children)
	}
	return cloned
}

func inferRegion(infra model.Infrastructure) string {
	if strings.TrimSpace(infra.Region) != "" {
		return strings.TrimSpace(strings.ToLower(infra.Region))
	}
	for _, resource := range infra.Resources {
		if region := inferRegionFromResource(resource); region != "" {
			return region
		}
	}
	return ""
}

func inferRegionFromResource(resource model.Resource) string {
	if strings.TrimSpace(resource.Region) != "" {
		return strings.TrimSpace(strings.ToLower(resource.Region))
	}
	for _, child := range resource.Children {
		if region := inferRegionFromResource(child); region != "" {
			return region
		}
	}
	return ""
}

// collectWhatIfResourceRegions is whatIfPricer.estimate's counterpart to
// cmd/cloudcosttree/main.go's collectDistinctResourceRegions -- the distinct,
// non-empty, lowercase regions actually declared across infra's resources,
// needed so a what-if/scenario/--optimize run prices a resource against its
// own region's real catalog instead of collapsing every resource onto
// inferRegion's single inferred default, the same confirmed bug
// whatIfPricer.estimate's normal (non-what-if) sibling in main.go had.
func collectWhatIfResourceRegions(infra model.Infrastructure) []string {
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

func formatSignedCurrency(value float64) string {
	sign := "+"
	if value < 0 {
		sign = "-"
	}
	return fmt.Sprintf("%s$%.2f", sign, math.Abs(value))
}

func formatSignedPercent(base, delta float64) string {
	if base == 0 {
		if delta == 0 {
			return "+0.0%"
		}
		if delta > 0 {
			return "+100.0%"
		}
		return "-100.0%"
	}
	pct := (delta / base) * 100
	sign := "+"
	if pct < 0 {
		sign = "-"
	}
	return fmt.Sprintf("%s%.1f%%", sign, math.Abs(pct))
}

// assumedFargateVCPU/assumedFargateMemoryGB are the smallest Fargate task
// size, the flat fallback an ecs_service/ecs_task_definition is priced at
// when its real size is unknown (pkg/cost's assumedSizeInfo discloses it).
const (
	assumedFargateVCPU     = 0.25
	assumedFargateMemoryGB = 0.5
)

// applyECSTaskSize sets --ecs-vcpu/--ecs-memory on a Fargate service or task
// definition. A resource still at the assumed size starts from that size,
// so a relative value ("+1") means "one more than what was priced" and the
// dimension not being changed stays where it was. The result is snapped to
// a real Fargate size at pricing time (pkg/cost snapToValidFargateSize).
func applyECSTaskSize(ref *model.Resource, key string, op numericOperand) error {
	// A dimension that isn't declared starts from the size it's priced at
	// (the smallest Fargate task), each on its own: a task definition with
	// cpu but no memory still takes --ecs-vcpu.
	vcpu, memGB := ref.PodVCPU, ref.PodMemoryGB
	if vcpu == 0 {
		vcpu = assumedFargateVCPU
	}
	if memGB == 0 {
		memGB = assumedFargateMemoryGB
	}
	if key == "ecs-vcpu" {
		vcpu = op.applyTo(vcpu)
	} else {
		memGB = op.applyTo(memGB)
	}
	if vcpu <= 0 || memGB <= 0 {
		return i18n.Errorf("--%s: a Fargate task needs more than 0 vCPU and 0 GB (got %g vCPU / %g GB)", key, vcpu, memGB)
	}
	ref.PodVCPU, ref.PodMemoryGB = vcpu, memGB
	return nil
}

// setDeclaredOS applies a What-If --os value. The user is declaring the
// real OS, so it replaces what the AMI said: the assumed-Linux note and an
// unsupported-license gap (model.Resource.OSAssumed / OSUnsupported) no
// longer apply.
func setDeclaredOS(r *model.Resource, osName string) {
	r.OS = osName
	r.OSAssumed = false
	r.OSUnsupported = ""
}

// collectWhatIfAssumedReasons is collectAssumedVolumeReasons for a what-if
// tree: every simulated resource still priced from an assumed value, in
// tree order, exact (label, reason) duplicates removed. A flag that sets
// the real value (--ecs-vcpu, --lambda-memory, ...) takes the resource off
// the list, since this reads the resource as simulated.
func collectWhatIfAssumedReasons(nodes []whatIfNode) []assumedVolumeRow {
	var out []assumedVolumeRow
	seen := map[string]bool{}
	var walk func([]whatIfNode)
	walk = func(ns []whatIfNode) {
		for _, n := range ns {
			if n.AssumedVolume && n.AssumedVolumeReason != "" && !n.NotAvailable {
				label := mergedLabel(n.Resource, 1)
				if key := label + "\x00" + n.AssumedVolumeReason; !seen[key] {
					seen[key] = true
					out = append(out, assumedVolumeRow{label: label, reason: n.AssumedVolumeReason, notMeasurable: n.AssumedNotMeasurable})
				}
			}
			walk(n.Children)
		}
	}
	walk(nodes)
	return out
}
