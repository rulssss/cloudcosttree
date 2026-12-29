package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
	"github.com/rulssss/cloudcosttree/cli/pkg/priceoverrides"
	"github.com/rulssss/cloudcosttree/cli/pkg/pricing"
	"github.com/rulssss/cloudcosttree/cli/pkg/reconcile"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
	"github.com/rulssss/cloudcosttree/cli/pkg/usagefile"
)

// priceCatalogStaleAfter is how old data/prices.json's last_updated can get
// before checkPriceFreshness prints its soft notice.
const priceCatalogStaleAfter = 15 * 24 * time.Hour

// publishedCatalogUpdater is pricing.UpdatePublished; tests replace it.
var publishedCatalogUpdater = pricing.UpdatePublished

func Main() {
	if err := chooseLanguage(); err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	cfg, ok := parseCLI()
	if !ok {
		os.Exit(1)
	}
	if cfg.mode == modeHelp {
		return
	}

	// Runs for every mode below (including license/policy/ci/history, not
	// just tree/analyze/diff) — otherwise a Roots account used only through
	// e.g. `cloudcosttree ci` in a pipeline would never get re-checked
	// against the license API or hit the offline-grace downgrade in
	// RevalidateIfStale. Cheap no-op when not yet stale (see
	// revalidateAfter).
	edition.Current().Startup()

	if cfg.mode == modeUpdatePrices {
		runUpdatePrices(cfg)
		return
	}
	if cfg.mode == modeGeneratePrices {
		runGeneratePrices(cfg)
		return
	}
	if cfg.mode == modeListInstanceTypes {
		runListInstanceTypes(cfg)
		return
	}
	if cfg.mode == modeEditionCommand {
		os.Exit(cfg.editionRun())
	}
	if cfg.mode == modeIAM {
		runIAM(cfg)
		return
	}
	if cfg.mode == modeMCP {
		runMCP(cfg)
		return
	}
	if cfg.mode == modePrecommit {
		runPrecommit(cfg)
		return
	}
	if cfg.mode == modeCI {
		runCI(cfg)
		return
	}
	if cfg.mode == modeHistory {
		runHistory(cfg)
		return
	}
	if cfg.mode == modeUsageFile {
		runUsageFile(cfg)
		return
	}
	if cfg.mode == modeDemo {
		runDemo(cfg)
		return
	}

	cfg.pricesPath = autoRefreshPriceCatalogIfStale(cfg.pricesPath)

	// Without an export path, the export goes to stdout and replaces the
	// console report entirely (so `--export json | jq` / `--export
	// pr-comment | gh pr comment --body-file -` get clean output to pipe).
	quiet := cfg.exportFormat != "" && exportsToStdout(cfg.exportPath)

	if !quiet {
		fmt.Println(i18n.T("Please wait..."))
		fmt.Println()
	}

	switch cfg.mode {
	case modeDiff:
		runDiff(cfg, quiet)
	case modeAnalyze:
		runAnalyze(cfg, quiet)
	default:
		runTree(cfg, quiet)
	}
}

// autoRefreshPriceCatalogIfStale silently refreshes pricesPath (via the same
// no-AWS-account HTTPS download "update-prices" uses) when its last_updated
// is more than priceCatalogStaleAfter old, *or* when nothing exists at
// pricesPath at all yet — a real installed binary/VS Code extension run
// against a user's own project has no repo-root "data/prices.json" to find
// (see cost.DefaultPricesPath), so this is what actually downloads the
// catalog to its resolved ~/.cloudcosttree/prices.json home on a genuinely
// first run, rather than surfacing a hard "no such file" error later. It
// never blocks or fails the command in progress: a short timeout bounds how
// long a slow or unreachable network can add to startup, and any error
// (offline, DNS hiccup, GitHub unreachable, missing/corrupt local metadata)
// is swallowed — offline-first means a missing/stale/unreachable catalog
// never stops the run by itself; a genuinely missing catalog still surfaces
// its own clear error later, from the normal LoadPriceCatalog call site.
//
// It returns the catalog path the command should use from here on:
// pricesPath, except when pricesPath is the catalog bundled next to the
// binary (cost.BundledPricesPath) and its directory can't be written (the
// apt package's root-owned /usr/bin/data): the refreshed catalog is then
// saved to cost.HomePricesPath instead, which is returned, and which
// cost.DefaultPricesPath picks on later runs because it's newer. Any other
// read-only path (an explicit -prices file) is left as it is: the refresh
// fails silently and is retried next run.
func autoRefreshPriceCatalogIfStale(pricesPath string) string {
	firstDownload := !fileExistsForCatalog(pricesPath)
	if !firstDownload {
		metadata, err := cost.LoadMetadata(pricesPath)
		if err != nil {
			return pricesPath
		}
		age, err := cost.CatalogAge(metadata)
		if err != nil {
			return pricesPath
		}
		if age <= priceCatalogStaleAfter {
			return pricesPath
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	usePath := pricesPath
	if home := cost.HomePricesPath(); home != "" && home != pricesPath &&
		pricesPath == cost.BundledPricesPath() && !dirWritable(filepath.Dir(pricesPath)) {
		usePath = home
	}
	if _, err := publishedCatalogUpdater(ctx, "", usePath); err != nil {
		return pricesPath
	}
	switch {
	case firstDownload:
		fmt.Fprintln(os.Stderr, i18n.T("✓ Downloaded the AWS price catalog to %s (first run, no AWS account needed).", usePath))
	default:
		fmt.Fprintln(os.Stderr, i18n.T("✓ Prices refreshed automatically (it had been more than 15 days since the last update)."))
	}
	if usePath != pricesPath {
		fmt.Fprintln(os.Stderr, i18n.T("  Saved to %s: %s can't be written by this user.", usePath, pricesPath))
	}
	fmt.Fprintln(os.Stderr)
	return usePath
}

// dirWritable reports whether a file can be created in dir, the way
// cost.WriteCatalogFile writes the catalog (a temp file renamed over it).
func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".prices-write-check-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	_ = os.Remove(name)
	return true
}

func fileExistsForCatalog(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// runUpdatePrices is the public, no-AWS-account command: it just downloads
// the catalog this project's own automation keeps current (see
// runGeneratePrices) from a plain public URL.
func runUpdatePrices(cfg cliConfig) {
	fmt.Println(i18n.T("Updating price catalog (no AWS account required)..."))
	fmt.Println()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	metadata, err := pricing.UpdatePublished(ctx, cfg.catalogURL, cfg.pricesPath)
	if err != nil {
		printError("could not update the price catalog: %v", err)
		fmt.Fprintln(os.Stderr, i18n.T("The existing price file was not modified (offline-first mode)."))
		os.Exit(1)
	}

	fmt.Println(i18n.T("✓ Prices updated successfully in %s", cfg.pricesPath))
	fmt.Println(i18n.T("  Last updated (source): %s", metadata.LastUpdated))
}

// runGeneratePrices is the internal command that (re)builds the price
// catalog from AWS's Price List Bulk API and is what this project's
// scheduled GitHub Action runs to keep the published catalog (runUpdatePrices'
// source) current. No AWS account/credentials needed for any service,
// including EC2, as of this session. Not meant for end users — see
// parseGeneratePricesCLI.
func runGeneratePrices(cfg cliConfig) {
	fmt.Println("Generating price catalog from AWS's Price List Bulk API...")
	if len(cfg.updateRegions) > 0 {
		fmt.Printf("Regions: %s\n", strings.Join(cfg.updateRegions, ", "))
	} else {
		fmt.Printf("Regions: all supported (%d)\n", len(pricing.DefaultRegions))
	}
	fmt.Println()

	// 150 minutes: UpdateCatalog fetches ~60 resource dimensions per region
	// across every DefaultRegions entry, with up to 3 retry passes (20s/40s
	// backoff) for regions still failing after a pass. EC2's own bulk file
	// (47-480MB per region) is the dominant cost — its fetches serialize
	// across regions (ec2BulkGate, pkg/pricing/bulk.go) to bound peak
	// memory (see debug.FreeOSMemory's doc comment there for the real
	// 2026-08-21 CI memory-growth bug this serialization alone didn't
	// prevent). The original 90-minute estimate here ("up to ~80s for the
	// largest single region's decode... can approach 30-40 minutes")
	// undershot a real CI run once memory was no longer the blocker: a full
	// 32-region run on a real GitHub Actions runner hit the *previous*
	// 90-minute ceiling (both this context's and update-prices.yml's own
	// timeout-minutes, which must stay above this one) still mid-retry on
	// one region, confirming CI is measurably slower than a dev machine for
	// this step (network path to AWS's bulk endpoint, CPU for JSON decode,
	// or both) well beyond what the original estimate assumed. 150 minutes
	// leaves real headroom over that observed run; update-prices.yml's own
	// timeout-minutes must be raised to match whenever this changes.
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Minute)
	defer cancel()

	result, err := pricing.UpdateCatalog(ctx, pricing.UpdateOptions{
		OutputPath: cfg.pricesPath,
		Regions:    cfg.updateRegions,
		OnProgress: func(line string) {
			fmt.Println("  " + line)
		},
	})
	if err != nil {
		printError("could not generate the price catalog: %v", err)
		fmt.Fprintln(os.Stderr, "The existing price file was not modified (offline-first mode).")
		// A failed run can still say what was failing (the time limit
		// case: update-prices.yml uploads this log as an artifact).
		if len(result.Warnings) > 0 {
			printGenerateWarnings(cfg.pricesPath, result.Warnings)
		}
		os.Exit(1)
	}

	fmt.Println()
	if len(result.Warnings) > 0 {
		printGenerateWarnings(cfg.pricesPath, result.Warnings)
	}

	fmt.Printf("✓ Prices generated successfully in %s\n", cfg.pricesPath)
	fmt.Printf("  Regions updated: %d\n", result.RegionCount)
	fmt.Printf("  EC2 instance types: %d\n", result.EC2InstanceTypeCount)
	fmt.Printf("  Last updated: %s\n", result.LastUpdated.Format(time.RFC3339))
}

// printGenerateWarnings shows the first 10 warnings and writes all of them
// to the sidecar log next to the catalog.
func printGenerateWarnings(pricesPath string, warnings []string) {
	fmt.Printf("%s⚠ %d warnings during the update (some prices were left unchanged):%s\n", colorYellow, len(warnings), colorReset)
	limit := len(warnings)
	if limit > 10 {
		limit = 10
	}
	for _, w := range warnings[:limit] {
		fmt.Println("  - " + w)
	}
	if len(warnings) > limit {
		fmt.Printf("  ... and %d more\n", len(warnings)-limit)
	}

	// The console output above only ever shows the first 10 — every
	// warning (however many thousand) still goes to a full sidecar log,
	// so a run with unusually heavy fetch failures (e.g. AWS Price List
	// API throttling under a large region/instance-type fan-out) is
	// actually diagnosable afterward instead of only ever visible as a
	// truncated, unsearchable console sample. This is what let this
	// project find and fix a real incident where widening
	// pkg/pricing.DefaultEC2InstanceTypes triggered enough sustained
	// throttling to silently drop ~48 unrelated resource types' rates —
	// undiscoverable from the console output alone.
	warningsLogPath := pricesPath + ".warnings.log"
	if err := os.WriteFile(warningsLogPath, []byte(strings.Join(warnings, "\n")+"\n"), 0o644); err != nil {
		fmt.Printf("  (could not write the full warning log to %s: %v)\n", warningsLogPath, err)
	} else {
		fmt.Printf("  Full list (%d warnings): %s\n", len(warnings), warningsLogPath)
	}
	fmt.Println()
}

// listInstanceTypesOutput is "list-instance-types"'s JSON stdout shape.
type listInstanceTypesOutput struct {
	EC2InstanceTypes   []string `json:"ec2_instance_types"`
	RDSInstanceClasses []string `json:"rds_instance_classes"`
}

// runListInstanceTypes prints the resolved catalog's real, fully-discovered
// EC2 instance types and RDS instance classes as JSON — the same catalog
// (cfg.pricesPath, cfg.listRegion) every other command reads prices from,
// not the small curated Go constants generate-prices seeds discovery from
// (see pkg/pricing.DefaultEC2InstanceTypes). Kept separate from the "tree"
// output path: this needs no infrastructure file at all.
func runListInstanceTypes(cfg cliConfig) {
	catalog, err := cost.LoadPriceCatalogForRegion(cfg.pricesPath, cfg.listRegion)
	if err != nil {
		printError("could not load the price catalog: %v", err)
		os.Exit(1)
	}

	out := listInstanceTypesOutput{
		EC2InstanceTypes:   catalog.SupportedEC2InstanceTypes(),
		RDSInstanceClasses: catalog.SupportedRDSInstanceClasses(),
	}
	encoded, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		printError("could not encode instance type list: %v", err)
		os.Exit(1)
	}
	fmt.Println(string(encoded))
}

func runAnalyze(cfg cliConfig, quiet bool) {
	if err := validateConfigPath(cfg.configPath); err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	// Catch what-if flag mistakes that don't need the infra loaded yet
	// (missing --target, --region+--target conflict, a malformed flag
	// value) before paying for LoadInfrastructure — for a .tf file that's a
	// live `terraform plan` against whatever backend the config uses
	// (often a remote one), which can take a while.
	if len(cfg.whatIfFlags) > 0 {
		if err := tree.ValidateWhatIfFlagsSyntax(cfg.whatIfFlags, cfg.whatIfTarget); err != nil {
			printError("could not run what-if: %v", err)
			os.Exit(1)
		}
	}

	// --scenario is validated the same way, and for the same reason: every
	// entry's flags are checked before LoadInfrastructure, not after.
	var scenario []tree.TargetChange
	if cfg.scenarioPath != "" {
		var err error
		scenario, err = loadScenarioFile(cfg.scenarioPath)
		if err != nil {
			printError("could not run what-if: %v", err)
			os.Exit(1)
		}
	}

	// The no-whatif/no-scenario path below (the common case) never touches
	// this function's own `infra` -- loadAndEstimate does its own
	// LoadInfrastructure + --usage application internally, so parsing here
	// first was pure waste (double the real work: two live `terraform
	// plan`s for a .tf input, previously invisible since a hard failure on
	// the first parse would os.Exit(1) before ever reaching the second --
	// harder to miss now that a credential-free fallback can make both
	// succeed and both print their own notice). Only the whatIf/scenario
	// path actually needs infra loaded here, to hand to
	// RunWhatIf/RunWhatIfScenario below.
	if len(cfg.whatIfFlags) == 0 && len(scenario) == 0 && !cfg.optimize {
		var usageOverride func(model.Infrastructure, string) (model.Infrastructure, error)
		var crossAZ tree.MeasuredDataTransferView
		if cfg.withUsage {
			var flowLogs *flowLogsHook
			if cfg.flowLogs {
				flowLogs = &flowLogsHook{pricesPath: cfg.pricesPath, view: &crossAZ}
			}
			usageOverride = withUsagePreEstimateHooks(cfg.stackName, cfg.accountsPath, flowLogs)
		}
		infra, breakdown, err := loadAndEstimate(cfg.configPath, cfg.pricesPath, cfg.paramsPath, cfg.usagePath, cfg.priceOverridesPath, usageOverride)
		if err != nil {
			printError("%v", err)
			os.Exit(1)
		}
		finopsSel, finopsRecs := computeFinOpsSelection(infra, cfg.pricesPath, cfg.priceOverridesPath, cfg.includeGovernance, cfg.withUsage, cfg.accountsPath)
		var coverage finops.CoverageResult
		if cfg.withUsage {
			coverage = fetchDiscountCoverage(infra, cfg.pricesPath, cfg.priceOverridesPath, cfg.accountsPath, breakdown.Monthly)
		}
		var reconciliation reconcile.ReconcileResult
		if cfg.reconcile {
			reconciliation = fetchReconciliation(infra, breakdown, reconcileOptions{
				days:         cfg.reconcileDays,
				tagKey:       cfg.reconcileTag,
				forceRefresh: cfg.reconcileRefresh,
				accountsPath: cfg.accountsPath,
			})
		}
		violations, blocking := reportGates(cfg, infra, budgetTotals(breakdown), nil, quiet)
		printInputNotes(cfg, infra)
		printUsageAssumptionNote(infra)
		printUsageOnlyUnpricedNote(infra, cfg.withUsage)
		printSpotPriceNote(infra)
		printUsageRangeNote(breakdown)
		printDataTransferNote(infra, cfg.withUsage, crossAZ.HasData)
		printFlowLogsNote(cfg.flowLogs, crossAZ)
		if !quiet {
			tree.Render(os.Stdout, infra, breakdown, cfg.detailed, isPro(), cfg.withUsage)
			tree.RenderCommitmentCoverage(os.Stdout, coverage)
			tree.RenderReconcile(os.Stdout, reconciliation)
			tree.RenderMeasuredDataTransfer(os.Stdout, crossAZ)
			tree.RenderCostScore(os.Stdout, tree.ComputeCostScore(breakdown, finopsRecs, violations))
			tree.RenderFinOpsRecommendations(os.Stdout, finopsSel)
			tree.RenderPolicyViolations(os.Stdout, violations)
			tree.RenderLegend(os.Stdout, cfg.detailed, false)
		}
		exportReport(cfg, tree.WithMeasuredDataTransfer(
			tree.WithReconciliation(
				tree.WithCommitmentCoverage(
					tree.BuildTreeDocument(infra, breakdown, cfg.detailed, cfg.configPath, finopsSel, finopsRecs, violations, isPro(), cfg.withUsage),
					coverage),
				reconciliation),
			crossAZ))
		if blocking {
			os.Exit(1)
		}
		return
	}

	infra, err := parser.LoadInfrastructure(cfg.configPath, cfg.paramsPath)
	if err != nil {
		printError("could not read the configuration: %v", err)
		os.Exit(1)
	}
	printCredentialFallbackNotices()
	if cfg.usagePath != "" {
		infra, err = applyUsageFile(infra, cfg.usagePath)
		if err != nil {
			printError("%v", err)
			os.Exit(1)
		}
	}

	if cfg.optimize {
		var ok bool
		scenario, ok = resolveOptimizeScenario(cfg, infra)
		if !ok {
			os.Exit(1)
		}
	}

	var report tree.WhatIfReport
	if len(scenario) > 0 {
		report, err = tree.RunWhatIfScenario(infra, scenario, cfg.pricesPath, cfg.priceOverridesPath)
	} else {
		report, err = tree.RunWhatIf(infra, cfg.whatIfFlags, cfg.whatIfTarget, cfg.pricesPath, cfg.priceOverridesPath)
	}
	if err != nil {
		printError("could not run what-if: %v", err)
		os.Exit(1)
	}

	// withUsage is deliberately not threaded into a what-if run: real
	// CloudWatch utilization belongs to the resource as it exists today,
	// not to report.SimulatedInfra's hypothetically-resized version of it —
	// attaching "5% CPU" to a simulated instance type it was never actually
	// measured at would be misleading, not enriching.
	finopsSel, finopsRecs := computeFinOpsSelection(report.SimulatedInfra, cfg.pricesPath, cfg.priceOverridesPath, cfg.includeGovernance, false, cfg.accountsPath)
	// The infrastructure before the change is the baseline of the policies
	// that judge one (monthly_cost_increase), as in the MCP's what_if.
	base := &diffBase{infra: report.OriginalInfra, totals: budget.Totals{Monthly: report.OriginalTotal, SomeUnpriced: report.OriginalHasUnpriced()}}
	violations, blocking := reportGates(cfg, report.SimulatedInfra, budget.Totals{Monthly: report.NewTotal, SomeUnpriced: report.SomeNotAvailable}, base, quiet)
	printInputNotes(cfg, report.OriginalInfra, report.SimulatedInfra)
	printUsageAssumptionNote(report.SimulatedInfra)
	if !quiet {
		tree.RenderWhatIf(os.Stdout, report, isPro())
		tree.RenderCostScore(os.Stdout, tree.ComputeWhatIfCostScore(report, finopsRecs, violations))
		tree.RenderFinOpsRecommendations(os.Stdout, finopsSel)
		tree.RenderPolicyViolations(os.Stdout, violations)
		tree.RenderWhatIfLegend(os.Stdout, false)
	}
	if cfg.writeChangesPath != "" {
		changes := scenario
		if len(changes) == 0 {
			changes = []tree.TargetChange{{Target: cfg.whatIfTarget, Flags: cfg.whatIfFlags}}
		}
		writeWhatIfChanges(cfg, changes, report.OriginalInfra, report.SimulatedInfra)
	}

	exportReport(cfg, tree.BuildWhatIfDocument(report, cfg.configPath, finopsSel, finopsRecs, violations, isPro()))
	if blocking {
		os.Exit(1)
	}
}

func runTree(cfg cliConfig, quiet bool) {
	if err := validateConfigPath(cfg.configPath); err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	if cfg.dryParse {
		runDryParse(cfg)
		return
	}
	infra, breakdown, err := loadAndEstimate(cfg.configPath, cfg.pricesPath, cfg.paramsPath, cfg.usagePath, cfg.priceOverridesPath, nil)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	finopsSel, finopsRecs := computeFinOpsSelection(infra, cfg.pricesPath, cfg.priceOverridesPath, cfg.includeGovernance, cfg.withUsage, cfg.accountsPath)
	violations, blocking := reportGates(cfg, infra, budgetTotals(breakdown), nil, quiet)
	printInputNotes(cfg, infra)
	printUsageAssumptionNote(infra)
	printSpotPriceNote(infra)
	if !quiet {
		tree.Render(os.Stdout, infra, breakdown, cfg.detailed, isPro(), cfg.withUsage)
		tree.RenderCostScore(os.Stdout, tree.ComputeCostScore(breakdown, finopsRecs, violations))
		tree.RenderFinOpsRecommendations(os.Stdout, finopsSel)
		tree.RenderPolicyViolations(os.Stdout, violations)
		tree.RenderLegend(os.Stdout, cfg.detailed, false)
	}
	exportReport(cfg, tree.BuildTreeDocument(infra, breakdown, cfg.detailed, cfg.configPath, finopsSel, finopsRecs, violations, isPro(), cfg.withUsage))
	if blocking {
		os.Exit(1)
	}
}

// runDryParse is "-dry-parse"'s implementation: calls parser.LoadInfrastructure
// (the same entry point runTree/runAnalyze/runDiff all use) and reports what
// it found — resource count, a per-type breakdown, and the inferred
// provider/region — without ever touching a price catalog. A fast "does this
// tool even understand this file" check, useful in CI before paying for a
// live `terraform plan` (or any other slower step) just to learn the
// input's format wasn't recognized at all, or that a resource silently fell
// through to the generic "unmapped, priced $0" fallback (see
// pkg/parser/parser.go's default case) with a type name this tool has never
// heard of.
func runDryParse(cfg cliConfig) {
	infra, err := parser.LoadInfrastructure(cfg.configPath, cfg.paramsPath)
	if err != nil {
		printError("could not read the configuration: %v", err)
		os.Exit(1)
	}
	printCredentialFallbackNotices()

	byType := map[string]int{}
	var count int
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for _, r := range rs {
			count++
			byType[strings.ToLower(r.Type)]++
			walk(r.Children)
		}
	}
	walk(infra.Resources)

	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	sort.Strings(types)

	fmt.Println(i18n.T("✓ Parsed %s", cfg.configPath))
	provider, region := i18n.T("Provider:"), i18n.T("Region:")
	col := max(textwidth.Of(provider), textwidth.Of(region))
	if infra.Provider != "" {
		fmt.Println("  " + textwidth.PadRight(provider, col) + " " + infra.Provider)
	}
	if infra.Region != "" {
		fmt.Println("  " + textwidth.PadRight(region, col) + " " + infra.Region)
	}
	fmt.Println("  " + i18n.T("Resources: %d", count))
	for _, t := range types {
		fmt.Printf("    %-30s %d\n", t, byType[t])
	}
}

func runDiff(cfg cliConfig, quiet bool) {
	if err := validateConfigPath(cfg.baselinePath); err != nil {
		printError("invalid baseline: %v", err)
		os.Exit(1)
	}
	if err := validateConfigPath(cfg.currentPath); err != nil {
		printError("invalid current: %v", err)
		os.Exit(1)
	}
	// usageOverride is built once and reused for both loadAndEstimate calls
	// below: baseline and current each get their own live CloudWatch
	// enrichment (real day-to-day usage variance, spot/orphan-resource
	// detection resolved per file), the same withUsagePreEstimateHooks
	// runAnalyze uses for a single file — see that function's own call for
	// why this is nil rather than the hook itself when cfg.withUsage is
	// false.
	var usageOverride func(model.Infrastructure, string) (model.Infrastructure, error)
	if cfg.withUsage {
		usageOverride = withUsagePreEstimateHooks(cfg.stackName, cfg.accountsPath, nil)
	}

	baselineInfra, baselineBreakdown, err := loadAndEstimate(cfg.baselinePath, cfg.pricesPath, cfg.paramsPath, cfg.usagePath, cfg.priceOverridesPath, usageOverride)
	if err != nil {
		printError("could not compute baseline: %v", err)
		os.Exit(1)
	}

	currentInfra, currentBreakdown, err := loadAndEstimate(cfg.currentPath, cfg.pricesPath, cfg.paramsPath, cfg.usagePath, cfg.priceOverridesPath, usageOverride)
	if err != nil {
		printError("could not compute current: %v", err)
		os.Exit(1)
	}

	// Recommendations/policies run against currentInfra: it's the state the
	// diff is moving *to*, so that's what's actionable going forward.
	finopsSel, finopsRecs := computeFinOpsSelection(currentInfra, cfg.pricesPath, cfg.priceOverridesPath, cfg.includeGovernance, cfg.withUsage, cfg.accountsPath)
	violations, blocking := reportGates(cfg, currentInfra, budgetTotals(currentBreakdown), &diffBase{infra: baselineInfra, totals: budgetTotals(baselineBreakdown)}, quiet)
	printInputNotes(cfg, baselineInfra, currentInfra)
	printUsageAssumptionNote(currentInfra)
	printSpotPriceNote(currentInfra)
	printUsageRangeNote(currentBreakdown)

	// --reconcile on diff lines the real bill up against the *current* (target)
	// state — the estimate the diff is moving toward.
	var reconciliation reconcile.ReconcileResult
	if cfg.reconcile {
		reconciliation = fetchReconciliation(currentInfra, currentBreakdown, reconcileOptions{
			days:         cfg.reconcileDays,
			tagKey:       cfg.reconcileTag,
			forceRefresh: cfg.reconcileRefresh,
			accountsPath: cfg.accountsPath,
		})
	}

	if !quiet {
		tree.RenderComparison(os.Stdout, baselineInfra, baselineBreakdown, currentInfra, currentBreakdown, isPro(), cfg.withUsage)
		tree.RenderReconcile(os.Stdout, reconciliation)
		tree.RenderCostScore(os.Stdout, tree.ComputeCostScore(currentBreakdown, finopsRecs, violations))
		tree.RenderFinOpsForChange(os.Stdout, finopsSel, tree.NewChangeScope(baselineBreakdown, currentBreakdown), cfg.currentPath)
		tree.RenderPolicyViolations(os.Stdout, violations)
		tree.RenderComparisonLegend(os.Stdout, false)
	}
	exportReport(cfg, tree.WithReconciliation(
		tree.BuildComparisonDocument(baselineInfra, baselineBreakdown, currentInfra, currentBreakdown, cfg.baselinePath, cfg.currentPath, finopsSel, finopsRecs, violations, isPro(), cfg.withUsage),
		reconciliation))
	if blocking {
		os.Exit(1)
	}
}

// computeFinOpsSelection runs the FinOps analysis for infra and applies the
// display policy (finops.SelectForDisplay), once per run — the result feeds
// both the console report (tree.RenderFinOpsRecommendations, when not quiet)
// and the export Document (tree.Build*Document), so an export-only run still
// gets the FinOps section without a console render, and a run with both
// doesn't load the price catalog twice. Failures loading the price catalog
// are swallowed (as a warning) rather than aborting the run: recommendations
// are an addition to the cost report, not a prerequisite for it, and
// loadAndEstimate already validated the same catalog path earlier in this
// run.
//
// The second return value is the full, uncapped recommendation list (same
// findings as sel, before finops.SelectForDisplay's display cap)
// — callers pass it to tree.Build*Document alongside sel so the Cost Score
// (see pkg/score) is computed from every real finding, not just the ones a
// Free-tier report happens to display.
//
// It is a separate copy because --with-usage's coverage data suppresses
// redundant reserved-capacity findings in both lists independently.
//
// A price file that doesn't load is printed and leaves the selection empty:
// the recommendations are an addition to a report. selectFinOps returns the
// error, for a caller whose answer is the recommendations themselves.
func computeFinOpsSelection(infra model.Infrastructure, pricesPath, priceOverridesPath string, includeGovernance, withUsage bool, accountsPath string) (finops.Selection, []finops.Recommendation) {
	sel, recs, err := selectFinOps(infra, pricesPath, priceOverridesPath, includeGovernance, withUsage, accountsPath)
	if err != nil {
		printError("could not compute FinOps recommendations: %v", err)
	}
	return sel, recs
}

func selectFinOps(infra model.Infrastructure, pricesPath, priceOverridesPath string, includeGovernance, withUsage bool, accountsPath string) (finops.Selection, []finops.Recommendation, error) {
	// Built here (rather than calling finops.GenerateFinOpsRecommendations,
	// which would load its own undiscounted catalog) so --price-overrides
	// keeps applying to FinOps savings figures too — otherwise a discounted
	// account would see recommendations sized off list price, same bug
	// class as loadAndEstimate's own override step exists to prevent.
	// Loaded per-region (not just the one inferred default) so a real
	// multi-region infrastructure prices every FinOps recommendation's
	// dollar figure against its own resource's actual region, the same
	// discipline loadAndEstimate already uses for the cost tree itself —
	// otherwise a single default-region catalog silently priced every
	// recommendation for every resource outside that region, regardless of
	// where it actually runs.
	pricingRegion := inferInfrastructureRegion(infra)
	regionalCatalogs, err := cost.LoadPriceCatalogsForRegions(pricesPath, collectDistinctResourceRegions(infra), pricingRegion)
	if err != nil {
		return finops.Selection{}, nil, err
	}
	if priceOverridesPath != "" {
		overrides, err := priceoverrides.Load(priceOverridesPath)
		if err != nil {
			return finops.Selection{}, nil, err
		}
		for region, regionalCatalog := range regionalCatalogs {
			regionalCatalog.ApplyPriceOverrides(overrides.ResolveForRegion(region))
		}
	}
	calc := cost.NewCalculatorWithRegions(regionalCatalogs[pricingRegion], regionalCatalogs)
	recs := finops.GenerateFinOpsRecommendationsWithCatalog(infra, calc)
	scoringRecs := append([]finops.Recommendation(nil), recs...)

	if withUsage {
		usageRecs, queriedReservedGroups := fetchUsageRecommendations(infra, pricesPath, accountsPath)
		// ruleReservedCapacityCandidate always assumes zero RI coverage (it
		// has no usage data to know better) — once real coverage data
		// exists for a group, GenerateReservedCoverageRecommendations'
		// figure is strictly more accurate for it (fully covered: silence
		// is correct; partially covered: it already nets out the held
		// count), so the base rule's finding for that same group would
		// otherwise double-count its savings and, when fully covered,
		// suggest buying an RI that's already held.
		recs = suppressRedundantReservedCandidates(recs, queriedReservedGroups)
		scoringRecs = suppressRedundantReservedCandidates(scoringRecs, queriedReservedGroups)
		recs = append(recs, usageRecs...)
		scoringRecs = append(scoringRecs, usageRecs...)
	}
	// Re-rank: --with-usage findings are appended unsorted, and must compete
	// for the MaxDisplayed cap on their real savings like everything else.
	finops.SortByImpact(recs)
	sel := finops.SelectForDisplay(recs, includeGovernance)
	// The whole-infrastructure monthly estimate the addressable-savings
	// figure is a share of — same catalog/overrides calc used for the
	// recommendations themselves, so it lines up with the cost tree's own
	// total. A non-ErrUnpriced estimate error just leaves it at 0 (no share
	// line), same posture as any other best-effort report enrichment.
	if est, err := calc.Estimate(infra); err == nil {
		sel.MonthlyTotal = est.Monthly
	}
	return sel, scoringRecs, nil
}

// suppressRedundantReservedCandidates drops every ruleReservedCapacityCandidate
// finding (Topic == finops.TopicReservedCandidate) whose ReservedGroupKey is
// in queried — see GenerateReservedCoverageRecommendations' doc comment for
// why: real --with-usage RI coverage data already answered the same
// question more accurately for that group. A zero-value ReservedGroupKey
// (every recommendation that isn't from ruleReservedCapacityCandidate at
// all) never matches, so this only ever touches that one rule's output.
func suppressRedundantReservedCandidates(recs []finops.Recommendation, queried map[[2]string]bool) []finops.Recommendation {
	if len(queried) == 0 {
		return recs
	}
	out := make([]finops.Recommendation, 0, len(recs))
	for _, r := range recs {
		if r.Topic == finops.TopicReservedCandidate && queried[r.ReservedGroupKey] {
			continue
		}
		out = append(out, r)
	}
	return out
}

// resolveOptimizeScenario builds --optimize's what-if scenario from exactly
// the same FinOps recommendations the report itself would show
// (computeFinOpsSelection, --with-usage folded in when cfg.withUsage is
// set), without its finops.MaxDisplayed cap, against infra as it exists today, before any
// what-if change. tree.BuildOptimizeChanges then keeps only the
// recommendations whose Fix is safe to apply mechanically. ok is false (and
// the caller should exit 1, mirroring RunWhatIfScenario's own "nothing could
// be applied" error) when nothing qualifies — --optimize never silently
// no-ops. Prints a one-line summary either way so a partial apply (some
// recommendations need manual review) is never mistaken for a full one.
func resolveOptimizeScenario(cfg cliConfig, infra model.Infrastructure) (changes []tree.TargetChange, ok bool) {
	sel, _ := computeFinOpsSelection(infra, cfg.pricesPath, cfg.priceOverridesPath, cfg.includeGovernance, cfg.withUsage, cfg.accountsPath)
	recs := sel.Uncapped()
	applied, skipped, unresolved := tree.BuildOptimizeChanges(infra, recs)
	if len(applied) == 0 {
		// Still exit 1 (--optimize never silently no-ops), but this is an
		// outcome, not a failure: say what happened and where to look — the
		// report isn't printed on this path, so there's no section "below".
		if len(recs) == 0 {
			printNotice(os.Stderr, "note", "Nothing to optimize: CloudCostTree found no FinOps recommendations for this infrastructure.")
		} else {
			printNotice(os.Stderr, "note", "Nothing to optimize: none of this infrastructure's %d FinOps recommendation(s) can be applied automatically (each needs a human decision, or is on a resource whose name another one has). See them with: cloudcosttree analyze %s", len(recs), cfg.configPath)
		}
		return nil, false
	}

	line := i18n.T("Optimize: applying %d safe recommendation(s)", len(applied))
	if len(skipped) > 0 {
		line = i18n.T("Optimize: applying %d safe recommendation(s) — %d more need manual review or aren't applicable as a what-if change (see FinOps section below)", len(applied), len(skipped))
	}
	fmt.Fprintln(os.Stderr, "\n"+line)
	if len(unresolved) > 0 {
		printNotice(os.Stderr, "note", "%s", unresolvedFixesNote(unresolved))
	}

	return applied, true
}

// unresolvedFixesNote names the safe fixes that weren't applied because
// their resource can't be told from another one.
func unresolvedFixesNote(fixes []*finops.Fix) string {
	seen := map[string]bool{}
	var names []string
	for _, f := range fixes {
		if t := f.Target; !seen[t] {
			seen[t] = true
			names = append(names, t)
		}
	}
	shown := strings.Join(names[:min(len(names), 5)], ", ")
	if more := len(names) - 5; more > 0 {
		shown = i18n.N("%s and %d more", shown, more)
	}
	return i18n.N("%d safe change(s) not applied: several resources share the name (%s). Target each as name#1, name#2... in a what-if.", len(fixes), shown)
}

// exportReport writes doc per cfg.exportFormat/cfg.exportPath, if an export
// was requested. With no path, it writes to stdout (the caller has already
// skipped the console report in that case, via quiet). With a path, it
// writes the file and prints a one-line confirmation. Every export format is
// unlimited on both plans (see the root README's "Free vs Roots" table) — no
// license check needed here.
func exportReport(cfg cliConfig, doc export.Document) {
	if cfg.exportFormat == "" {
		return
	}
	format := export.Format(cfg.exportFormat)

	if format == export.FormatSlack && isWebhookURL(cfg.exportPath) {
		var buf bytes.Buffer
		if err := export.Render(doc, format, &buf); err != nil {
			printError("could not generate the export: %v", err)
			os.Exit(1)
		}
		if err := postWebhook(context.Background(), cfg.exportPath, buf.Bytes()); err != nil {
			printError("could not post to Slack: %v", err)
			os.Exit(1)
		}
		fmt.Println("\n" + i18n.T("✓ Posted to Slack webhook"))
		return
	}

	if exportsToStdout(cfg.exportPath) {
		if err := renderToStdout(doc, format); err != nil {
			printError("could not generate the export: %v", err)
			os.Exit(1)
		}
		return
	}

	path := ensureExtension(cfg.exportPath, format)

	file, err := os.Create(path)
	if err != nil {
		printError("could not create export file %s: %v", path, err)
		os.Exit(1)
	}
	defer file.Close()

	if err := export.Render(doc, format, file); err != nil {
		printError("could not generate the export: %v", err)
		os.Exit(1)
	}
	fmt.Println("\n" + i18n.T("✓ Exported (%s) to %s", cfg.exportFormat, path))

	if format == export.FormatHTML {
		if err := openInBrowser(path); err != nil {
			printError("could not open the browser automatically: %v", err)
			return
		}
		fmt.Println(i18n.T("→ Opening in browser..."))
	}
}

// renderToStdout prints doc, with its translations when a program asked for
// them (see i18n.WriteData).
func renderToStdout(doc export.Document, format export.Format) error {
	render := func(w io.Writer) error { return export.Render(doc, format, w) }
	if format != export.FormatJSON {
		return render(os.Stdout)
	}
	return i18n.WriteData(os.Stdout, render)
}

// ensureExtension appends format's conventional extension to path when
// missing (e.g. "--export html:report" without the ".html"), which otherwise
// leaves the file without a type association: the OS then opens it with
// whatever handles extension-less files (often a plain text viewer), showing
// the raw HTML source instead of rendering it.
func ensureExtension(path string, format export.Format) string {
	ext := export.Extension(format)
	if ext == "" || strings.HasSuffix(strings.ToLower(path), ext) {
		return path
	}
	return path + ext
}

// macBrowserCandidates lists common macOS browser app names, tried in order
// with `open -a`. windowsBrowserCandidates/linuxBrowserCandidates do the same
// for their OSes. Asking for a specific browser (instead of just handing the
// file to the OS's default *file-type* handler, which some machines route to
// a text/notes editor instead of a browser) also means an already-running
// browser just opens the report in a new tab, rather than launching a
// separate program — so this covers "whichever browser you already have
// open" for free, without needing to detect running processes.
var (
	macBrowserCandidates     = []string{"Google Chrome", "Safari", "Firefox", "Microsoft Edge", "Brave Browser"}
	windowsBrowserCandidates = []string{"chrome", "msedge", "firefox"}
	linuxBrowserCandidates   = []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "firefox", "microsoft-edge"}
)

// openInBrowser opens path (an HTML file) in an actual web browser. Non-fatal
// by design: failing to auto-open the report shouldn't fail the export, since
// the file was already written successfully.
func openInBrowser(path string) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		absPath = path
	}
	return openTarget(absPath)
}

// openURL opens rawURL (e.g. a checkout page) in an actual
// web browser — same OS-specific approach as openInBrowser, but skips the
// filepath.Abs resolution that function needs for local files: applying that
// to a "https://..." URL would treat it as a relative file path and mangle
// it (prepending the current directory).
func openURL(rawURL string) error {
	return openTarget(rawURL)
}

// openTarget is openInBrowser/openURL's shared OS-specific "hand this to a
// browser" logic; target is already whatever form the caller wants passed to
// the OS (an absolute file path or a URL).
func openTarget(target string) error {
	switch runtime.GOOS {
	case "darwin":
		for _, browser := range macBrowserCandidates {
			if exec.Command("open", "-a", browser, target).Run() == nil {
				return nil
			}
		}
		return exec.Command("open", target).Start()

	case "windows":
		for _, browser := range windowsBrowserCandidates {
			if lookPath, err := exec.LookPath(browser); err == nil {
				return exec.Command(lookPath, target).Start()
			}
		}
		for _, browser := range windowsBrowserCandidates {
			// "start" also resolves browsers registered under the Windows
			// App Paths registry key even when they're not on PATH; the
			// empty "" argument is the window title `start` expects before
			// the program name.
			if exec.Command("cmd", "/c", "start", "", browser, target).Run() == nil {
				return nil
			}
		}
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()

	default:
		for _, browser := range linuxBrowserCandidates {
			if lookPath, err := exec.LookPath(browser); err == nil {
				return exec.Command(lookPath, target).Start()
			}
		}
		return exec.Command("xdg-open", target).Start()
	}
}

// applyUsageFile loads a --usage file and overlays it onto infra (see
// pkg/usagefile.Apply) — a real, resource-specific volume replacing the
// documented assumed-volume guess for request/GB/event-billed resources
// (Lambda, SQS, SNS, ...). Available on every plan, no AWS credentials
// needed. A missing or malformed file is a hard error (same treatment as a
// bad --policies file, since the user explicitly asked for it), not a
// silent skip.
func applyUsageFile(infra model.Infrastructure, usagePath string) (model.Infrastructure, error) {
	file, err := usagefile.Load(usagePath)
	if err != nil {
		return model.Infrastructure{}, i18n.Errorf("could not load usage file: %w", err)
	}
	return usagefile.Apply(infra, file), nil
}

// loadAndEstimate loads configPath, prices it, and returns the resulting
// cost tree. usageOverride, if non-nil, is called with the fully loaded
// (and --usage-file-applied) infra and its inferred pricing region, right
// before catalog resolution/estimation — the one hook point real
// CloudWatch data (--with-usage's usage-based-types pre-estimate
// correction, done by the linked edition, see pkg/edition)
// uses to override a resource's MonthlyUsageQuantity/LambdaAvgDurationMs
// with what actually
// happened, so the cost tree itself reflects reality instead of a guess —
// unlike EC2/RDS's CloudWatch data, which only ever informs a FinOps
// recommendation (fetchUsageRecommendations, called well after this
// function returns), never the resource's own priced rate. nil for every
// caller except runAnalyze's plain-analyze branch.
func loadAndEstimate(configPath, pricesPath, paramsPath, usagePath, priceOverridesPath string, usageOverride func(model.Infrastructure, string) (model.Infrastructure, error)) (model.Infrastructure, cost.Breakdown, error) {
	infra, err := parser.LoadInfrastructure(configPath, paramsPath)
	if err != nil {
		return model.Infrastructure{}, cost.Breakdown{}, i18n.Errorf("could not read the configuration: %w", err)
	}
	printCredentialFallbackNotices()
	return estimateLoaded(infra, pricesPath, usagePath, priceOverridesPath, usageOverride)
}

// loadAndEstimateNoted is loadAndEstimate returning the stand-in `data`
// notice (takeStandInNoticeForReply) instead of printing it: the MCP tools
// put it in their reply, and org report on the stack's row. The notices are popped even when the load fails:
// the MCP server outlives a failed call, and a notice left behind would show
// up in the next tool's reply.
func loadAndEstimateNoted(configPath, pricesPath string, files mcpFiles) (model.Infrastructure, cost.Breakdown, string, error) {
	infra, err := parser.LoadInfrastructure(configPath, files.ParamsPath)
	standIn := takeStandInNoticeForReply()
	if err != nil {
		return model.Infrastructure{}, cost.Breakdown{}, "", i18n.Errorf("could not read the configuration: %w", err)
	}
	infra, breakdown, err := estimateLoaded(infra, pricesPath, files.UsagePath, files.PriceOverridesPath, nil)
	return infra, breakdown, standIn, err
}

// estimateLoaded is loadAndEstimate after the load: the --usage file, the
// pricing region, usageOverride, the price catalogs and the estimate. The
// pre-commit check loads with its own options (offline) and prices here.
func estimateLoaded(infra model.Infrastructure, pricesPath, usagePath, priceOverridesPath string, usageOverride func(model.Infrastructure, string) (model.Infrastructure, error)) (model.Infrastructure, cost.Breakdown, error) {
	var err error
	if usagePath != "" {
		infra, err = applyUsageFile(infra, usagePath)
		if err != nil {
			return model.Infrastructure{}, cost.Breakdown{}, err
		}
	}

	pricingRegion := inferInfrastructureRegion(infra)
	if infra.Region == "" && pricingRegion != "" {
		infra.Region = pricingRegion
	}

	if usageOverride != nil {
		infra, err = usageOverride(infra, pricingRegion)
		if err != nil {
			return model.Infrastructure{}, cost.Breakdown{}, err
		}
	}

	// Loads one *PriceCatalog per distinct region actually declared across
	// infra's resources, not just pricingRegion's -- a real multi-region
	// infrastructure (a resource with its own Region set to something other
	// than the inferred default) must be priced against its own region's
	// real rates, not silently collapsed onto pricingRegion's catalog for
	// every resource. regionalCatalogs[pricingRegion] is always present
	// (LoadPriceCatalogsForRegions guarantees defaultRegion is included).
	regionalCatalogs, err := cost.LoadPriceCatalogsForRegions(pricesPath, collectDistinctResourceRegions(infra), pricingRegion)
	if err != nil {
		return model.Infrastructure{}, cost.Breakdown{}, i18n.Errorf("could not load the price catalog: %w", err)
	}
	catalog := regionalCatalogs[strings.ToLower(strings.TrimSpace(pricingRegion))]

	if priceOverridesPath != "" {
		overrides, err := priceoverrides.Load(priceOverridesPath)
		if err != nil {
			return model.Infrastructure{}, cost.Breakdown{}, err
		}
		for region, regionalCatalog := range regionalCatalogs {
			regionalCatalog.ApplyPriceOverrides(overrides.ResolveForRegion(region))
		}
	}

	infra, err = parser.ResolveInfrastructure(infra, catalog)
	if err != nil {
		return model.Infrastructure{}, cost.Breakdown{}, i18n.Errorf("could not resolve resource prices: %w", err)
	}

	calculator := cost.NewCalculatorWithRegions(catalog, regionalCatalogs)
	breakdown, err := calculator.Estimate(infra)
	if err != nil {
		return model.Infrastructure{}, cost.Breakdown{}, i18n.Errorf("could not compute the cost tree: %w", err)
	}

	return infra, breakdown, nil
}

func inferInfrastructureRegion(infra model.Infrastructure) string {
	if strings.TrimSpace(infra.Region) != "" {
		return strings.ToLower(strings.TrimSpace(infra.Region))
	}

	for _, resource := range infra.Resources {
		if region := inferResourceRegion(resource); region != "" {
			return region
		}
	}

	return ""
}

func inferResourceRegion(resource model.Resource) string {
	if strings.TrimSpace(resource.Region) != "" {
		return strings.ToLower(strings.TrimSpace(resource.Region))
	}

	for _, child := range resource.Children {
		if region := inferResourceRegion(child); region != "" {
			return region
		}
	}

	return ""
}

// collectDistinctResourceRegions walks every resource (and its children)
// in infra and returns the distinct, non-empty, lowercase regions declared
// across them -- the set loadAndEstimate needs a real per-region catalog
// for, since resource.Region can genuinely differ from infra's own inferred
// default region in a real multi-region infrastructure (e.g. resources
// under an aliased `provider "aws" { alias = "eu" ... }` block, or a
// CloudFormation/Pulumi/native-YAML resource with its own declared region).
// Before this, every resource in the tree was silently priced against the
// single default-region catalog regardless of its own Region -- a confirmed
// bug, not a hypothetical one.
func collectDistinctResourceRegions(infra model.Infrastructure) []string {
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
