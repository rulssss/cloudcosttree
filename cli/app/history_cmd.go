package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/history"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

func printHistoryUsage() {
	writeHelp(os.Stdout, `{B}History{R} - save cost analysis results over time and compare trends.

{B}Usage:{R}
	cloudcosttree history save <name> <infrastructure_file> [options]
	cloudcosttree history list [--export <format>[:<path>]]
	cloudcosttree history trend [-last <n>] [--export <format>[:<path>]]
	cloudcosttree history compare <name1> <name2> [--export <format>[:<path>]] [drift options] [--group-by-tag <key>]
	cloudcosttree history delete <name>
	cloudcosttree history export <name> <path>
	cloudcosttree history import <path> [-force]

{B}Options:{R}
	-prices <path>       AWS price catalog in JSON (default: ./data/prices.json,
	                     else the newer of data/prices.json next to the
	                     binary and ~/.cloudcosttree/prices.json)
	-params <path>        CloudFormation parameter overrides in JSON
	--usage <path>         (save only) real per-resource usage overlay — see "--usage"
	                        on "cloudcosttree usage --help". Populates the usage fingerprint
	                        "compare" needs to attribute a delta to "usage change"
	                        instead of leaving it unlabeled.
	--with-usage           (save only, CloudCostTree Roots) Same live CloudWatch-based
	                        correction as "analyze --with-usage" — see "cloudcosttree
	                        analyze --help". Also populates the usage fingerprint; Free prints
	                        one upsell note per run and the run continues unaffected.
	--stack-name <name>    (save only, with --with-usage, CloudFormation input only)
	                        The deployed stack name, needed to resolve real resource IDs.
	--accounts <path>      (save only, with --with-usage) Multi-account role mapping —
	                        see "--accounts" on "cloudcosttree analyze --help".
	--policies <path>      Check governance/cost policies when saving (see "cloudcosttree policy --help")
	--include-governance   (save only) also count governance-only FinOps recommendations
	--force                (save/import only) overwrite an existing snapshot with the same name
	-last <n>              (trend only) only show the n most recently saved snapshots
	                        (default: all of them)
	--export <format>[:<path>]
	                        Export list/trend/compare as md, csv, json, html, pr-comment, or
	                        slack; omit the path to print to stdout. With
	                        slack:<https://...> (a Slack Incoming Webhook URL), POSTs
	                        the report there instead of writing a file. Not the same as
	                        the "history export" subcommand below, which copies a raw
	                        snapshot file instead of rendering a report.
	--fail-on-drift-pct <n>
	                        (compare only) exit 1 if total cost INCREASED by more
	                        than n percent from name1 to name2. Never trips on a
	                        decrease.
	--fail-on-drift-abs <n>
	                        (compare only) exit 1 if total cost INCREASED by more
	                        than $n from name1 to name2. Combine with
	                        --fail-on-drift-pct to also catch a brand-new stack
	                        (0 -> nonzero is a 0% delta, not a percentage).
	--group-by-tag <key>
	                        (compare only) also report cost movement grouped by
	                        this tag value — e.g. --group-by-tag team answers
	                        "why did team=payments' total change," separating
	                        resources that moved between tag values from ones
	                        genuinely added/removed or whose own cost changed
	                        while staying in the same group. Case-sensitive,
	                        exact match against each resource's tag keys — no
	                        default, and never guessed. Resources missing the
	                        tag entirely are grouped under "(untagged)".
	                        Included in every --export format.

	<name1>/<name2> also accept the reserved references "@latest" and
	"@previous" (the most, and second-most, recently saved snapshot) instead of
	an exact name — handy in CI, where every run saves a new snapshot and wants
	to diff against whichever one ran right before it.

	"compare" labels each changed resource's delta with a cause, where it can
	tell: config change (instance type/size itself changed), price change
	(the price catalog was refreshed between the two "history save" runs, the
	resource didn't change), or usage change (real consumption moved, for
	usage-billed resources like Lambda/SQS/CloudFront — requires both
	snapshots to have been saved with "history save --usage <path>" or
	"--with-usage"). No label at all means the cause can't be determined;
	never guessed.

{B}Examples:{R}
	cloudcosttree history save before-migration infra.tf
	cloudcosttree history list
	cloudcosttree history trend
	cloudcosttree history trend -last 10
	cloudcosttree history compare before-migration after-migration
	cloudcosttree history compare @previous @latest --fail-on-drift-pct 20
	cloudcosttree history compare @previous @latest --fail-on-drift-pct 20 --export slack:$SLACK_WEBHOOK_URL
	cloudcosttree history compare before-migration after-migration --group-by-tag team
	cloudcosttree history delete before-migration
	cloudcosttree history export before-migration ./before-migration.json
	cloudcosttree history import ./before-migration.json

Snapshots are stored as JSON files under ~/.cloudcosttree/history — no database
required. Snapshots older than 180 days are pruned automatically on every
"history save" (same on Free and Roots — history has no plan limit otherwise).
"history export"/"history import" copy that same JSON file to/from an
arbitrary path, so a snapshot can be shared via git, S3, or any storage a
team already uses, with no hosted backend required.
`)
}

func parseHistoryCLI(args []string) (cfg cliConfig, ok bool) {
	if len(args) == 0 {
		printHistoryUsage()
		return cliConfig{}, false
	}

	sub := args[0]
	rest := normalizeLongFlags(args[1:])

	switch sub {
	case "save":
		return parseHistorySaveCLI(rest)
	case "list":
		return parseHistoryListCLI(rest)
	case "trend":
		return parseHistoryTrendCLI(rest)
	case "compare":
		return parseHistoryCompareCLI(rest)
	case "delete", "rm":
		return parseHistoryDeleteCLI(rest)
	case "export":
		return parseHistoryExportCLI(rest)
	case "import":
		return parseHistoryImportCLI(rest)
	case "-h", "--help", "-help":
		printHistoryUsage()
		return cliConfig{mode: modeHelp}, true
	default:
		printError("unknown history subcommand: %s", sub)
		printHistoryUsage()
		return cliConfig{}, false
	}
}

func parseHistorySaveCLI(args []string) (cfg cliConfig, ok bool) {
	pricesPath := cost.DefaultPricesPath()
	paramsPath := ""
	policiesPath := ""
	usagePath := ""
	withUsage := false
	stackName := ""
	accountsPath := ""
	includeGovernance := false
	force := false
	exportFormat := ""
	exportPath := ""
	positionals := make([]string, 0, 2)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-prices":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			pricesPath = args[i]
		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-params", arg == "--params":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			paramsPath = args[i]
		case strings.HasPrefix(arg, "-params="):
			paramsPath = strings.TrimPrefix(arg, "-params=")

		case arg == "-usage":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			usagePath = args[i]
		case strings.HasPrefix(arg, "-usage="):
			usagePath = strings.TrimPrefix(arg, "-usage=")

		case arg == "-with-usage":
			withUsage = true

		case arg == "-stack-name", arg == "--stack-name":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			stackName = args[i]
		case strings.HasPrefix(arg, "-stack-name="), strings.HasPrefix(arg, "--stack-name="):
			_, stackName, _ = strings.Cut(arg, "=")

		case arg == "-accounts":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			accountsPath = args[i]
		case strings.HasPrefix(arg, "-accounts="):
			accountsPath = strings.TrimPrefix(arg, "-accounts=")

		case arg == "-policies":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			policiesPath = args[i]
		case strings.HasPrefix(arg, "-policies="):
			policiesPath = strings.TrimPrefix(arg, "-policies=")

		case arg == "-include-governance":
			includeGovernance = true

		case arg == "-force":
			force = true

		case arg == "-export", arg == "--export":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			format, path, err := parseExportSpec(args[i])
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path
		case strings.HasPrefix(arg, "-export="), strings.HasPrefix(arg, "--export="):
			_, spec, _ := strings.Cut(arg, "=")
			format, path, err := parseExportSpec(spec)
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path

		case strings.HasPrefix(arg, "-"):
			printHistoryUsage()
			return cliConfig{}, false

		default:
			positionals = append(positionals, arg)
		}
	}

	if len(positionals) != 2 {
		printHistoryUsage()
		return cliConfig{}, false
	}

	return cliConfig{
		mode:              modeHistory,
		historySubcommand: "save",
		historyName:       positionals[0],
		configPath:        positionals[1],
		pricesPath:        pricesPath,
		paramsPath:        paramsPath,
		policiesPath:      policiesPath,
		usagePath:         usagePath,
		withUsage:         withUsage,
		stackName:         stackName,
		accountsPath:      accountsPath,
		includeGovernance: includeGovernance,
		historyForce:      force,
		exportFormat:      exportFormat,
		exportPath:        exportPath,
	}, true
}

func parseHistoryListCLI(args []string) (cfg cliConfig, ok bool) {
	exportFormat := ""
	exportPath := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-export", arg == "--export":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			format, path, err := parseExportSpec(args[i])
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path
		case strings.HasPrefix(arg, "-export="), strings.HasPrefix(arg, "--export="):
			_, spec, _ := strings.Cut(arg, "=")
			format, path, err := parseExportSpec(spec)
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path
		default:
			printHistoryUsage()
			return cliConfig{}, false
		}
	}
	return cliConfig{mode: modeHistory, historySubcommand: "list", exportFormat: exportFormat, exportPath: exportPath}, true
}

func parseHistoryTrendCLI(args []string) (cfg cliConfig, ok bool) {
	exportFormat := ""
	exportPath := ""
	limit := 0
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-last", arg == "--last":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			v, err := strconv.Atoi(args[i])
			if err != nil || v < 0 {
				printError("-last must be a non-negative integer, got %q", args[i])
				return cliConfig{}, false
			}
			limit = v
		case strings.HasPrefix(arg, "-last="), strings.HasPrefix(arg, "--last="):
			_, raw, _ := strings.Cut(arg, "=")
			v, err := strconv.Atoi(raw)
			if err != nil || v < 0 {
				printError("-last must be a non-negative integer, got %q", raw)
				return cliConfig{}, false
			}
			limit = v

		case arg == "-export", arg == "--export":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			format, path, err := parseExportSpec(args[i])
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path
		case strings.HasPrefix(arg, "-export="), strings.HasPrefix(arg, "--export="):
			_, spec, _ := strings.Cut(arg, "=")
			format, path, err := parseExportSpec(spec)
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path
		default:
			printHistoryUsage()
			return cliConfig{}, false
		}
	}
	return cliConfig{mode: modeHistory, historySubcommand: "trend", historyTrendLimit: limit, exportFormat: exportFormat, exportPath: exportPath}, true
}

func parseHistoryCompareCLI(args []string) (cfg cliConfig, ok bool) {
	exportFormat := ""
	exportPath := ""
	failOnDriftPct := 0.0
	failOnDriftAbs := 0.0
	groupByTag := ""
	positionals := make([]string, 0, 2)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-fail-on-drift-pct", arg == "--fail-on-drift-pct":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			v, err := strconv.ParseFloat(args[i], 64)
			if err != nil || v < 0 {
				printError("--fail-on-drift-pct must be a non-negative number, got %q", args[i])
				return cliConfig{}, false
			}
			failOnDriftPct = v

		case strings.HasPrefix(arg, "-fail-on-drift-pct="), strings.HasPrefix(arg, "--fail-on-drift-pct="):
			_, raw, _ := strings.Cut(arg, "=")
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || v < 0 {
				printError("--fail-on-drift-pct must be a non-negative number, got %q", raw)
				return cliConfig{}, false
			}
			failOnDriftPct = v

		case arg == "-fail-on-drift-abs", arg == "--fail-on-drift-abs":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			v, err := strconv.ParseFloat(args[i], 64)
			if err != nil || v < 0 {
				printError("--fail-on-drift-abs must be a non-negative number, got %q", args[i])
				return cliConfig{}, false
			}
			failOnDriftAbs = v

		case strings.HasPrefix(arg, "-fail-on-drift-abs="), strings.HasPrefix(arg, "--fail-on-drift-abs="):
			_, raw, _ := strings.Cut(arg, "=")
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || v < 0 {
				printError("--fail-on-drift-abs must be a non-negative number, got %q", raw)
				return cliConfig{}, false
			}
			failOnDriftAbs = v

		case arg == "-group-by-tag", arg == "--group-by-tag":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			groupByTag = args[i]

		case strings.HasPrefix(arg, "-group-by-tag="), strings.HasPrefix(arg, "--group-by-tag="):
			_, groupByTag, _ = strings.Cut(arg, "=")

		case arg == "-export", arg == "--export":
			i++
			if i >= len(args) {
				printHistoryUsage()
				return cliConfig{}, false
			}
			format, path, err := parseExportSpec(args[i])
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path
		case strings.HasPrefix(arg, "-export="), strings.HasPrefix(arg, "--export="):
			_, spec, _ := strings.Cut(arg, "=")
			format, path, err := parseExportSpec(spec)
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = format, path
		case strings.HasPrefix(arg, "-"):
			printHistoryUsage()
			return cliConfig{}, false
		default:
			positionals = append(positionals, arg)
		}
	}

	if len(positionals) != 2 {
		printHistoryUsage()
		return cliConfig{}, false
	}

	return cliConfig{
		mode:                  modeHistory,
		historySubcommand:     "compare",
		historyName:           positionals[0],
		historyName2:          positionals[1],
		exportFormat:          exportFormat,
		exportPath:            exportPath,
		historyFailOnDriftPct: failOnDriftPct,
		historyFailOnDriftAbs: failOnDriftAbs,
		historyGroupByTag:     groupByTag,
	}, true
}

func parseHistoryDeleteCLI(args []string) (cfg cliConfig, ok bool) {
	positionals := make([]string, 0, 1)
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			printHistoryUsage()
			return cliConfig{}, false
		}
		positionals = append(positionals, arg)
	}
	if len(positionals) != 1 {
		printHistoryUsage()
		return cliConfig{}, false
	}
	return cliConfig{mode: modeHistory, historySubcommand: "delete", historyName: positionals[0]}, true
}

func parseHistoryExportCLI(args []string) (cfg cliConfig, ok bool) {
	positionals := make([]string, 0, 2)
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			printHistoryUsage()
			return cliConfig{}, false
		}
		positionals = append(positionals, arg)
	}
	if len(positionals) != 2 {
		printHistoryUsage()
		return cliConfig{}, false
	}
	return cliConfig{
		mode:              modeHistory,
		historySubcommand: "export",
		historyName:       positionals[0],
		historyFilePath:   positionals[1],
	}, true
}

func parseHistoryImportCLI(args []string) (cfg cliConfig, ok bool) {
	force := false
	positionals := make([]string, 0, 1)
	for _, arg := range args {
		switch {
		case arg == "-force", arg == "--force":
			force = true
		case strings.HasPrefix(arg, "-"):
			printHistoryUsage()
			return cliConfig{}, false
		default:
			positionals = append(positionals, arg)
		}
	}
	if len(positionals) != 1 {
		printHistoryUsage()
		return cliConfig{}, false
	}
	return cliConfig{
		mode:              modeHistory,
		historySubcommand: "import",
		historyFilePath:   positionals[0],
		historyForce:      force,
	}, true
}

// ---- execution ----

func runHistory(cfg cliConfig) {
	switch cfg.historySubcommand {
	case "save":
		runHistorySave(cfg)
	case "list":
		runHistoryList(cfg)
	case "trend":
		runHistoryTrend(cfg)
	case "compare":
		runHistoryCompare(cfg)
	case "delete":
		runHistoryDelete(cfg)
	case "export":
		runHistoryExport(cfg)
	case "import":
		runHistoryImport(cfg)
	}
}

func runHistorySave(cfg cliConfig) {
	if err := validateConfigPath(cfg.configPath); err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	var usageOverride func(model.Infrastructure, string) (model.Infrastructure, error)
	if cfg.withUsage {
		usageOverride = withUsagePreEstimateHooks(cfg.stackName, cfg.accountsPath, nil)
	}
	infra, breakdown, err := loadAndEstimate(cfg.configPath, cfg.pricesPath, cfg.paramsPath, cfg.usagePath, cfg.priceOverridesPath, usageOverride)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	recs, err := finops.GenerateFinOpsRecommendations(infra, cfg.pricesPath, cfg.priceOverridesPath)
	if err != nil {
		printError("could not compute FinOps recommendations: %v", err)
		os.Exit(1)
	}
	violations, _ := reportGates(cfg, infra, budgetTotals(breakdown), nil, true)
	printInputNotes(cfg, infra)

	// A missing/unreadable catalog metadata file just means the new
	// cost-delta-attribution fields stay empty on this snapshot ("unknown"
	// when later compared) — never a reason to fail "history save" itself.
	catalogMetadata, _ := cost.LoadMetadata(cfg.pricesPath)

	snap := history.BuildSnapshot(cfg.historyName, cfg.configPath, infra, breakdown, recs, violations, catalogMetadata.LastUpdated)

	path, err := history.Save(snap, cfg.historyForce)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	quiet := cfg.exportFormat != "" && exportsToStdout(cfg.exportPath)
	if !quiet {
		tree.RenderHistorySaved(os.Stdout, snap, path)
	}
	exportReport(cfg, tree.BuildHistoryListDocument([]history.Snapshot{snap}))
}

func runHistoryList(cfg cliConfig) {
	snapshots, err := history.List()
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	quiet := cfg.exportFormat != "" && exportsToStdout(cfg.exportPath)
	if !quiet {
		tree.RenderHistoryList(os.Stdout, snapshots)
	}
	exportReport(cfg, tree.BuildHistoryListDocument(snapshots))
}

func runHistoryTrend(cfg cliConfig) {
	snapshots, err := history.List()
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	quiet := cfg.exportFormat != "" && exportsToStdout(cfg.exportPath)
	if !quiet {
		tree.RenderHistoryTrend(os.Stdout, snapshots, cfg.historyTrendLimit)
	}
	exportReport(cfg, tree.BuildHistoryTrendDocument(snapshots, cfg.historyTrendLimit))
}

func runHistoryCompare(cfg cliConfig) {
	a, err := resolveHistoryRef(cfg.historyName)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	b, err := resolveHistoryRef(cfg.historyName2)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	// Compare oldest-to-newest regardless of argument order, so "Delta"
	// always reads as "how did cost change over time" rather than being
	// sign-flipped by whichever name the user typed first.
	if b.SavedAt.Before(a.SavedAt) {
		a, b = b, a
	}

	result := history.Compare(a, b)

	var tagResult *history.TagGroupCompareResult
	if cfg.historyGroupByTag != "" {
		r, err := history.CompareByTag(a, b, cfg.historyGroupByTag)
		if err != nil {
			if keys := history.AvailableTagKeys(a, b); len(keys) > 0 {
				printError("%v (tag keys found on these resources: %s)", err, strings.Join(keys, ", "))
			} else {
				printError("%v", err)
			}
			os.Exit(1)
		}
		tagResult = &r
	}

	quiet := cfg.exportFormat != "" && exportsToStdout(cfg.exportPath)
	if !quiet {
		tree.RenderHistoryCompare(os.Stdout, a, b, result)
		if tagResult != nil {
			tree.RenderHistoryCompareByTag(os.Stdout, a, b, *tagResult)
		}
	}
	exportReport(cfg, tree.BuildHistoryCompareDocument(a, b, result, tagResult))

	if blocking, reason := driftExceedsThreshold(result, cfg.historyFailOnDriftPct, cfg.historyFailOnDriftAbs); blocking {
		printError("cost drift exceeded threshold: %s", reason)
		os.Exit(1)
	}
}

// resolveHistoryRef resolves a "history compare" positional argument to a
// saved snapshot: a literal name via history.Load, or one of the two
// reserved references below — a save-nothing-extra convenience for a CI job
// that runs "history save <run-id> ..." on every invocation and wants to
// diff against whatever ran immediately before it, without tracking two
// names itself. "@latest"/"@previous" (not "latest"/"previous") are used
// specifically because sanitizeName's unsafeNameChars (pkg/history/store.go)
// already strips "@" from any real snapshot name, so these references can
// never collide with an actual saved snapshot.
func resolveHistoryRef(ref string) (history.Snapshot, error) {
	switch strings.ToLower(strings.TrimSpace(ref)) {
	case "@latest":
		return nthMostRecentSnapshot(0)
	case "@previous":
		return nthMostRecentSnapshot(1)
	default:
		return history.Load(ref)
	}
}

// nthMostRecentSnapshot returns the (n+1)-th most recently saved snapshot
// (0 = most recent) — history.List already sorts newest-first.
func nthMostRecentSnapshot(n int) (history.Snapshot, error) {
	snaps, err := history.List()
	if err != nil {
		return history.Snapshot{}, err
	}
	if n >= len(snaps) {
		ref := "@latest"
		if n > 0 {
			ref = "@previous"
		}
		return history.Snapshot{}, i18n.Errorf("not enough saved snapshots (%d) to resolve %q", len(snaps), ref)
	}
	return snaps[n], nil
}

// driftExceedsThreshold reports whether result's cost movement trips either
// configured threshold (0 disables a given check). Deliberately signed, not
// absolute: only an INCREASE beyond the threshold blocks — this is a
// regression gate ("did cost creep up"), not a general "did anything change
// a lot" check, so a big cost decrease never fails a run. Both a percent and
// a dollar threshold are supported, independently: TotalDeltaPct is 0
// whenever TotalBefore was itself 0 (see history.Compare), so a brand-new
// stack with a real dollar cost would otherwise silently pass a
// percent-only check.
func driftExceedsThreshold(result history.CompareResult, maxPct, maxAbs float64) (bool, string) {
	if maxPct > 0 && result.TotalDeltaPct > maxPct {
		return true, i18n.N("%.1f%% increase exceeds %.1f%% threshold ($%.2f -> $%.2f)", result.TotalDeltaPct, maxPct, result.TotalBefore, result.TotalAfter)
	}
	if maxAbs > 0 && result.TotalDelta > maxAbs {
		return true, i18n.N("$%.2f increase exceeds $%.2f threshold ($%.2f -> $%.2f)", result.TotalDelta, maxAbs, result.TotalBefore, result.TotalAfter)
	}
	return false, ""
}

func runHistoryDelete(cfg cliConfig) {
	if err := history.Delete(cfg.historyName); err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	fmt.Println(i18n.T("✓ Deleted snapshot %q", cfg.historyName))
}

func runHistoryExport(cfg cliConfig) {
	path, err := history.ExportTo(cfg.historyName, cfg.historyFilePath)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	fmt.Println(i18n.T("✓ Exported snapshot %q to %s", cfg.historyName, path))
}

func runHistoryImport(cfg cliConfig) {
	name, err := history.ImportFrom(cfg.historyFilePath, cfg.historyForce)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	fmt.Println(i18n.T("✓ Imported snapshot %q from %s", name, cfg.historyFilePath))
}
