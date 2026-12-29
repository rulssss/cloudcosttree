package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
	"github.com/rulssss/cloudcosttree/cli/pkg/ci"
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

// This file implements the "cloudcosttree ci <subcommand>" command group:
// report/check/diff. Unlike the plain tree/analyze/diff commands (built for
// a human reading a terminal), these are built for a pipeline: stdout is
// JSON by default (so a workflow step can pipe/parse it), a Markdown
// summary is appended to $GITHUB_STEP_SUMMARY whenever that's set (no flag
// needed — GitHub Actions sets it automatically), "check"/"diff" print
// GitHub Actions annotations for policy violations, and their exit code
// follows the ci.ExitCode 0/1/2 convention instead of the plain 0/1 the
// rest of the CLI uses. See CI.md for end-to-end pipeline examples.
//
// Every ci command is unlimited for everyone. Policy evaluation itself (the
// input to "check"/"diff"'s exit code and to the PR comment/Step Summary)
// is provided by the linked edition (see runPolicyChecksForReport and
// pkg/edition): without it, ci report/check/diff still run but report zero
// violations, since nothing evaluates policies.yaml.

func printCIUsage() {
	writeHelp(os.Stdout, `{B}CI/CD{R} - purpose-built commands for pipelines.

Stdout is JSON by default (pipe/parse-friendly); a rich Markdown summary is
appended to $GITHUB_STEP_SUMMARY whenever that's set (GitHub Actions sets it
automatically, nothing to configure); "check"/"diff" also print GitHub
Actions annotations for policy violations. See CI.md for GitHub Actions,
GitLab CI, and Azure Pipelines examples.

{B}Usage:{R}
	cloudcosttree ci report <infrastructure_file> [options]
	cloudcosttree ci check <infrastructure_file> [options]
	cloudcosttree ci diff <baseline_file> <current_file> [options]
	cloudcosttree ci diff <current_file> -baseline <baseline_file> [options]
	cloudcosttree ci diff <plan.json> [options]
	cloudcosttree ci comment <github|gitlab|azure|bitbucket> <infrastructure_file> [options]

{B}Commands:{R}
	report   Cost report only. Never fails the build over content — exit 0 unless the input itself
	         is invalid (bad file, unparseable config, etc).
	check    Cost report + policy checks against a single file. Fails the build on violations.
	         Policy evaluation (policies.yaml: cost guardrails, tag/FinOps rules) is CloudCostTree
	         Roots only; the total budget cap (-max-monthly-cost) is enforced on every plan.
	diff     Cost report + policy checks comparing a baseline (e.g. base branch) against a current
	         file (e.g. PR branch). Policies are evaluated against the current file. Same policy
	         evaluation as "check", plus the per-change cap (-max-monthly-increase, Roots).
	         Given one plan JSON ("terraform show -json <planfile>", or tofu), compares it with
	         the state it was planned against (its prior_state): the change the plan makes,
	         from one file. That is the file Atlantis ($SHOWFILE) and Spacelift already have.
	comment  Same report as "check"/"diff" (single file, or -baseline/two positionals for diff mode),
	         posted directly as a PR/MR comment on GitHub, GitLab, Azure Repos, or Bitbucket — updated
	         in place on later runs by default. Run "cloudcosttree ci comment -h" for its own flags.

{B}Options:{R}
	-prices <path>         AWS price catalog in JSON (default: ./data/prices.json,
	                       else the newer of data/prices.json next to the
	                       binary and ~/.cloudcosttree/prices.json)
	-params <path>         CloudFormation parameter overrides in JSON
	-policies <path>       Policies file (falls back to ./policies.yaml, then ~/.cloudcosttree/policies.yaml;
	                       if neither exists, "check"/"diff" report no violations rather than erroring)
	-baseline <path>       Baseline file for "ci diff" (alternative to two positionals)
	-include-governance    (report only) also show governance-only FinOps recommendations
	-max-monthly-cost <n>  Fail the run if total monthly cost exceeds <n>: a blocking budget cap,
	                       reported like a policy violation. Enforced on every plan by
	                       check/diff/comment; "report" only shows it and never fails.
	-max-monthly-increase <n|n%>
	                       ("diff" only) Fail the run if the change adds more than $<n>/month, or
	                       <n>% of the baseline's monthly cost. CloudCostTree Roots; on Free the
	                       increase is shown but not enforced, with a note.
	-format json|md|text   Stdout format (default: json). "md" prints a human-readable report instead —
	                       useful when running the command locally rather than in a pipeline.
	                       "text" prints a few plain lines (totals, "+"/"!"/"-" per changed resource,
	                       caps and violations), for output shown as preformatted text, like the
	                       plan output in an Atlantis PR comment.
	-export <format>[:<path>]
	                       Additionally write the report in another format (md, csv, json, html,
	                       pr-comment, slack) — same syntax as "cloudcosttree analyze --help"'s Export
	                       section. With slack:<https://...> (a Slack Incoming Webhook URL), POSTs
	                       the report there instead of writing a file.
	                       Always pass a <path>: stdout is already used for the primary result, so a
	                       path-less "-export <format>" (which the plain tree/diff commands treat as
	                       "print instead of the console report") has no effect here.
	-suggest               GitHub pull requests: also leave each saving that is safe to apply (what
	                       "analyze --optimize" applies) as a suggested change on its line of the
	                       diff, to accept with one click. Needs Terraform, Terragrunt or Atmos
	                       source, a checkout of the pull request, and a token that can write to
	                       pull requests ($CLOUDCOSTTREE_GITHUB_TOKEN, else $GITHUB_TOKEN). Never
	                       changes the exit code.

{B}Exit Codes (check, diff):{R}
	0   No policy violations.
	1   Only non-blocking ("warn" action) violations, or the run itself failed
	    (bad input file, plan or estimate error, unloadable -policies file).
	2   At least one blocking ("error"/"deny" action) violation.

{B}Free plan:{R} every ci command is unlimited; policy evaluation itself requires Roots
	(see "check" above).

{B}Examples:{R}
	cloudcosttree ci report ./main.tf
	cloudcosttree ci report ./main.tf -format md
	cloudcosttree ci check ./my-infra.json -policies policies.yaml
	cloudcosttree ci check ./my-infra.json -max-monthly-cost 5000
	cloudcosttree ci check ./my-infra.json -export slack:$SLACK_WEBHOOK_URL
	cloudcosttree ci diff base.tfstate current.tfstate
	cloudcosttree ci diff current.tfstate -baseline base.tfstate
	cloudcosttree ci diff plan.json -format text -max-monthly-cost 5000
`)
}

// ---- CLI parsing ----

func parseCICLI(args []string) (cfg cliConfig, ok bool) {
	if len(args) == 0 {
		printCIUsage()
		return cliConfig{}, false
	}

	sub := args[0]
	rest, suggest := cutSuggestFlag(normalizeLongFlags(args[1:]))
	if suggest {
		defer func() {
			if ok && cfg.mode == modeCI {
				ok = resolveSuggestTarget(&cfg)
			}
		}()
	}

	switch sub {
	case "report":
		return parseCIReportCLI(rest)
	case "check":
		return parseCICheckCLI(rest)
	case "diff":
		return parseCIDiffCLI(rest)
	case "comment":
		return parseCICommentCLI(rest)
	case "-h", "--help", "-help":
		printCIUsage()
		return cliConfig{mode: modeHelp}, true
	default:
		printError("unknown ci subcommand: %s", sub)
		printCIUsage()
		return cliConfig{}, false
	}
}

func validateCIFormat(format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json", "md", "markdown", "text":
		return nil
	default:
		return i18n.Errorf("unknown -format %q for ci commands (use: json, md, text)", format)
	}
}

func parseCIReportCLI(args []string) (cfg cliConfig, ok bool) {
	pricesPath := cost.DefaultPricesPath()
	paramsPath := ""
	policiesPath := ""
	includeGovernance := false
	format := "json"
	exportFormat := ""
	exportPath := ""
	maxMonthlyCost := 0.0
	maxMonthlyCostSet := false
	positionals := make([]string, 0, 1)

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-include-governance":
			includeGovernance = true

		case arg == "-max-monthly-cost", arg == "--max-monthly-cost":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			v, valid := parseMaxMonthlyCostValue(args[i])
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case strings.HasPrefix(arg, "-max-monthly-cost="), strings.HasPrefix(arg, "--max-monthly-cost="):
			_, raw, _ := strings.Cut(arg, "=")
			v, valid := parseMaxMonthlyCostValue(raw)
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case arg == "-format":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			format = args[i]

		case strings.HasPrefix(arg, "-format="):
			format = strings.TrimPrefix(arg, "-format=")

		case arg == "-prices":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			pricesPath = args[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-params", arg == "--params":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			paramsPath = args[i]

		case strings.HasPrefix(arg, "-params="), strings.HasPrefix(arg, "--params="):
			_, paramsPath, _ = strings.Cut(arg, "=")

		case arg == "-policies":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			policiesPath = args[i]

		case strings.HasPrefix(arg, "-policies="):
			policiesPath = strings.TrimPrefix(arg, "-policies=")

		case arg == "-export", arg == "--export":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			f, p, err := parseExportSpec(args[i])
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = f, p

		case strings.HasPrefix(arg, "--export="), strings.HasPrefix(arg, "-export="):
			_, spec, _ := strings.Cut(arg, "=")
			f, p, err := parseExportSpec(spec)
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = f, p

		case strings.HasPrefix(arg, "-"):
			printCIUsage()
			return cliConfig{}, false

		default:
			positionals = append(positionals, arg)
		}
	}

	if err := validateCIFormat(format); err != nil {
		printError("%v", err)
		return cliConfig{}, false
	}

	if len(positionals) != 1 {
		printCIUsage()
		return cliConfig{}, false
	}

	return cliConfig{
		mode:              modeCI,
		ciSubcommand:      "report",
		ciFormat:          format,
		configPath:        positionals[0],
		pricesPath:        pricesPath,
		paramsPath:        paramsPath,
		policiesPath:      policiesPath,
		includeGovernance: includeGovernance,
		exportFormat:      exportFormat,
		exportPath:        exportPath,
		maxMonthlyCost:    maxMonthlyCost,
		maxMonthlyCostSet: maxMonthlyCostSet,
	}, true
}

func parseCICheckCLI(args []string) (cfg cliConfig, ok bool) {
	pricesPath := cost.DefaultPricesPath()
	paramsPath := ""
	policiesPath := ""
	format := "json"
	exportFormat := ""
	exportPath := ""
	maxMonthlyCost := 0.0
	maxMonthlyCostSet := false
	positionals := make([]string, 0, 1)

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-max-monthly-cost", arg == "--max-monthly-cost":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			v, valid := parseMaxMonthlyCostValue(args[i])
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case strings.HasPrefix(arg, "-max-monthly-cost="), strings.HasPrefix(arg, "--max-monthly-cost="):
			_, raw, _ := strings.Cut(arg, "=")
			v, valid := parseMaxMonthlyCostValue(raw)
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case arg == "-format":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			format = args[i]

		case strings.HasPrefix(arg, "-format="):
			format = strings.TrimPrefix(arg, "-format=")

		case arg == "-prices":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			pricesPath = args[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-params", arg == "--params":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			paramsPath = args[i]

		case strings.HasPrefix(arg, "-params="), strings.HasPrefix(arg, "--params="):
			_, paramsPath, _ = strings.Cut(arg, "=")

		case arg == "-policies":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			policiesPath = args[i]

		case strings.HasPrefix(arg, "-policies="):
			policiesPath = strings.TrimPrefix(arg, "-policies=")

		case arg == "-export", arg == "--export":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			f, p, err := parseExportSpec(args[i])
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = f, p

		case strings.HasPrefix(arg, "--export="), strings.HasPrefix(arg, "-export="):
			_, spec, _ := strings.Cut(arg, "=")
			f, p, err := parseExportSpec(spec)
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = f, p

		case strings.HasPrefix(arg, "-"):
			printCIUsage()
			return cliConfig{}, false

		default:
			positionals = append(positionals, arg)
		}
	}

	if err := validateCIFormat(format); err != nil {
		printError("%v", err)
		return cliConfig{}, false
	}

	if len(positionals) != 1 {
		printCIUsage()
		return cliConfig{}, false
	}

	return cliConfig{
		mode:              modeCI,
		ciSubcommand:      "check",
		ciFormat:          format,
		configPath:        positionals[0],
		pricesPath:        pricesPath,
		paramsPath:        paramsPath,
		policiesPath:      policiesPath,
		exportFormat:      exportFormat,
		exportPath:        exportPath,
		maxMonthlyCost:    maxMonthlyCost,
		maxMonthlyCostSet: maxMonthlyCostSet,
	}, true
}

func parseCIDiffCLI(args []string) (cfg cliConfig, ok bool) {
	pricesPath := cost.DefaultPricesPath()
	paramsPath := ""
	policiesPath := ""
	baselinePath := ""
	format := "json"
	exportFormat := ""
	exportPath := ""
	maxMonthlyCost := 0.0
	maxMonthlyCostSet := false
	maxMonthlyIncrease := budget.Increase{}
	maxMonthlyIncreaseSet := false
	positionals := make([]string, 0, 2)

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-max-monthly-cost", arg == "--max-monthly-cost":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			v, valid := parseMaxMonthlyCostValue(args[i])
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case strings.HasPrefix(arg, "-max-monthly-cost="), strings.HasPrefix(arg, "--max-monthly-cost="):
			_, raw, _ := strings.Cut(arg, "=")
			v, valid := parseMaxMonthlyCostValue(raw)
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyCost, maxMonthlyCostSet = v, true

		case arg == "-max-monthly-increase", arg == "--max-monthly-increase":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			v, valid := parseMaxMonthlyIncreaseValue(args[i])
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyIncrease, maxMonthlyIncreaseSet = v, true

		case strings.HasPrefix(arg, "-max-monthly-increase="), strings.HasPrefix(arg, "--max-monthly-increase="):
			_, raw, _ := strings.Cut(arg, "=")
			v, valid := parseMaxMonthlyIncreaseValue(raw)
			if !valid {
				return cliConfig{}, false
			}
			maxMonthlyIncrease, maxMonthlyIncreaseSet = v, true

		case arg == "-format":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			format = args[i]

		case strings.HasPrefix(arg, "-format="):
			format = strings.TrimPrefix(arg, "-format=")

		case arg == "-baseline":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			baselinePath = args[i]

		case strings.HasPrefix(arg, "-baseline="):
			baselinePath = strings.TrimPrefix(arg, "-baseline=")

		case arg == "-prices":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			pricesPath = args[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-params", arg == "--params":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			paramsPath = args[i]

		case strings.HasPrefix(arg, "-params="), strings.HasPrefix(arg, "--params="):
			_, paramsPath, _ = strings.Cut(arg, "=")

		case arg == "-policies":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			policiesPath = args[i]

		case strings.HasPrefix(arg, "-policies="):
			policiesPath = strings.TrimPrefix(arg, "-policies=")

		case arg == "-export", arg == "--export":
			i++
			if i >= len(args) {
				printCIUsage()
				return cliConfig{}, false
			}
			f, p, err := parseExportSpec(args[i])
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = f, p

		case strings.HasPrefix(arg, "--export="), strings.HasPrefix(arg, "-export="):
			_, spec, _ := strings.Cut(arg, "=")
			f, p, err := parseExportSpec(spec)
			if err != nil {
				printError("%v", err)
				return cliConfig{}, false
			}
			exportFormat, exportPath = f, p

		case strings.HasPrefix(arg, "-"):
			printCIUsage()
			return cliConfig{}, false

		default:
			positionals = append(positionals, arg)
		}
	}

	if err := validateCIFormat(format); err != nil {
		printError("%v", err)
		return cliConfig{}, false
	}

	base := cliConfig{
		mode:                  modeCI,
		ciSubcommand:          "diff",
		ciFormat:              format,
		pricesPath:            pricesPath,
		paramsPath:            paramsPath,
		policiesPath:          policiesPath,
		exportFormat:          exportFormat,
		exportPath:            exportPath,
		maxMonthlyCost:        maxMonthlyCost,
		maxMonthlyCostSet:     maxMonthlyCostSet,
		maxMonthlyIncrease:    maxMonthlyIncrease,
		maxMonthlyIncreaseSet: maxMonthlyIncreaseSet,
	}

	if baselinePath != "" {
		if len(positionals) != 1 {
			printCIUsage()
			return cliConfig{}, false
		}
		base.baselinePath = baselinePath
		base.currentPath = positionals[0]
		return base, true
	}

	switch len(positionals) {
	case 1:
		// One plan JSON: compared with its own prior state (checked when
		// it runs, see loadCIDiffSides).
		base.currentPath = positionals[0]
		base.planBaseline = true
	case 2:
		base.baselinePath = positionals[0]
		base.currentPath = positionals[1]
	default:
		printCIUsage()
		return cliConfig{}, false
	}
	return base, true
}

// ---- execution ----

func runCI(cfg cliConfig) {
	switch cfg.ciSubcommand {
	case "report":
		runCIReport(cfg)
	case "check":
		runCICheck(cfg)
	case "diff":
		runCIDiff(cfg)
	case "comment":
		runCIComment(cfg)
	}
}

func runCIReport(cfg cliConfig) {
	if err := validateConfigPath(cfg.configPath); err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	cfg.pricesPath = autoRefreshPriceCatalogIfStale(cfg.pricesPath)

	infra, breakdown, err := loadAndEstimate(cfg.configPath, cfg.pricesPath, cfg.paramsPath, cfg.usagePath, cfg.priceOverridesPath, nil)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	finopsSel, finopsRecs := computeFinOpsSelection(infra, cfg.pricesPath, cfg.priceOverridesPath, cfg.includeGovernance, cfg.withUsage, cfg.accountsPath)
	violations, _ := reportGates(cfg, infra, budgetTotals(breakdown), nil, true)
	printInputNotes(cfg, infra)

	doc := tree.BuildTreeDocument(infra, breakdown, false, cfg.configPath, finopsSel, finopsRecs, violations, isPro(), cfg.withUsage)

	writeCIStepSummary(doc)
	printCIReportStdout(cfg.ciFormat, doc)
	writeCIExport(cfg, doc)
	postCISuggestions(cfg, cfg.configPath, infra, finopsSel)
}

func runCICheck(cfg cliConfig) {
	if err := validateConfigPath(cfg.configPath); err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	requireExplicitPoliciesLoadable(cfg.policiesPath)
	cfg.pricesPath = autoRefreshPriceCatalogIfStale(cfg.pricesPath)

	infra, breakdown, err := loadAndEstimate(cfg.configPath, cfg.pricesPath, cfg.paramsPath, cfg.usagePath, cfg.priceOverridesPath, nil)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	violations, _ := reportGates(cfg, infra, budgetTotals(breakdown), nil, true)
	printInputNotes(cfg, infra)
	exitCode := ci.ExitCode(violations)

	// FinOps is computed here too (not just in `ci report`): the Cost Score
	// is derived from the recommendations, so an empty selection scored
	// every check/diff a perfect 100/A. It never affects the exit code,
	// which still comes from policy violations alone.
	finopsSel, finopsRecs := computeFinOpsSelection(infra, cfg.pricesPath, cfg.priceOverridesPath, cfg.includeGovernance, cfg.withUsage, cfg.accountsPath)
	doc := tree.BuildTreeDocument(infra, breakdown, false, cfg.configPath, finopsSel, finopsRecs, violations, isPro(), cfg.withUsage)

	writeCIStepSummary(doc)
	if ci.IsGitHubActions() {
		// violations is already empty for Free (see limitPoliciesForTier —
		// policy evaluation itself is Roots-only), so there's nothing left to
		// filter by tier here.
		ci.PrintAnnotations(os.Stderr, violations, cfg.configPath)
	}
	printCIResultStdout(cfg.ciFormat, doc, exitCode)
	writeCIExport(cfg, doc)
	postCISuggestions(cfg, cfg.configPath, infra, finopsSel)

	os.Exit(exitCode)
}

func runCIDiff(cfg cliConfig) {
	if !cfg.planBaseline {
		if err := validateConfigPath(cfg.baselinePath); err != nil {
			printError("invalid baseline: %v", err)
			os.Exit(1)
		}
	}
	if err := validateConfigPath(cfg.currentPath); err != nil {
		printError("invalid current: %v", err)
		os.Exit(1)
	}
	requireExplicitPoliciesLoadable(cfg.policiesPath)
	cfg.pricesPath = autoRefreshPriceCatalogIfStale(cfg.pricesPath)

	base, cur, baseLabel, err := loadCIDiffSides(cfg)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	baselineInfra, baselineBreakdown := base.infra, base.breakdown
	currentInfra, currentBreakdown := cur.infra, cur.breakdown

	// Policies are evaluated against currentInfra only — same rule runDiff
	// follows: it's the state the pipeline is proposing to move to.
	violations, _ := reportGates(cfg, currentInfra, budgetTotals(currentBreakdown), &diffBase{infra: baselineInfra, totals: budgetTotals(baselineBreakdown)}, true)
	printInputNotes(cfg, baselineInfra, currentInfra)
	exitCode := ci.ExitCode(violations)

	finopsSel, finopsRecs := computeFinOpsSelection(currentInfra, cfg.pricesPath, cfg.priceOverridesPath, cfg.includeGovernance, cfg.withUsage, cfg.accountsPath)
	doc := tree.BuildComparisonDocument(baselineInfra, baselineBreakdown, currentInfra, currentBreakdown, baseLabel, cfg.currentPath, finopsSel, finopsRecs, violations, isPro(), cfg.withUsage)

	writeCIStepSummary(doc)
	if ci.IsGitHubActions() {
		ci.PrintAnnotations(os.Stderr, violations, cfg.currentPath)
	}
	printCIResultStdout(cfg.ciFormat, doc, exitCode)
	writeCIExport(cfg, doc)
	postCISuggestions(cfg, cfg.currentPath, currentInfra, finopsSel)

	os.Exit(exitCode)
}

// requireExplicitPoliciesLoadable stops `ci check`/`ci diff` when -policies
// names a file that can't be loaded. Those two commands are the build gate:
// runPolicyChecksForReport only warns on a load failure (right for a cost
// report), which here meant a typo'd or missing policies file evaluated
// nothing and still exited 0, so the gate silently passed. The implicit
// ./policies.yaml fallback (no -policies flag) is unaffected: an absent
// default file still just means "no policies".
func requireExplicitPoliciesLoadable(path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	if err := edition.Current().Governance().CheckLoadable(path); err != nil {
		printError("could not load policies from %s: %v", path, err)
		os.Exit(1)
	}
}

// writeCIExport additionally writes doc per cfg.exportFormat/exportPath (the
// "-export <format>:<path>" flag), like the plain tree/analyze/diff
// commands' exportReport — except the confirmation line goes to stderr, and
// a missing path or a write failure is a warning rather than fatal. Both
// differences matter for ci commands specifically: their stdout is already
// claimed by the primary JSON/Markdown result (see printCIReportStdout/
// printCIResultStdout), so a second message there would corrupt a naive
// `| jq` pipe, and check/diff's exit code is reserved for the policy
// verdict (ci.ExitCode) rather than an unrelated export mishap. Every export
// format is unlimited on both plans, so no license check is needed here.
func writeCIExport(cfg cliConfig, doc export.Document) {
	if cfg.exportFormat == "" {
		return
	}
	format := export.Format(cfg.exportFormat)

	if format == export.FormatSlack && isWebhookURL(cfg.exportPath) {
		var buf bytes.Buffer
		if err := export.Render(doc, format, &buf); err != nil {
			printNotice(os.Stderr, "warning", "could not generate the export: %v", err)
			return
		}
		if err := postWebhook(context.Background(), cfg.exportPath, buf.Bytes()); err != nil {
			printNotice(os.Stderr, "warning", "could not post to Slack: %v", err)
			return
		}
		fmt.Fprintln(os.Stderr, i18n.T("✓ Posted to Slack webhook"))
		return
	}

	if cfg.exportPath == "" {
		printNotice(os.Stderr, "warning", "-export without a path has no effect for ci commands (stdout is already the primary result) — pass -export %s:<path>", cfg.exportFormat)
		return
	}

	path := ensureExtension(cfg.exportPath, format)

	file, err := os.Create(path)
	if err != nil {
		printNotice(os.Stderr, "warning", "could not create export file %s: %v", path, err)
		return
	}
	defer file.Close()

	if err := export.Render(doc, format, file); err != nil {
		printNotice(os.Stderr, "warning", "could not generate the export: %v", err)
		return
	}
	fmt.Fprintln(os.Stderr, i18n.T("✓ Exported (%s) to %s", cfg.exportFormat, path))
}

// writeCIStepSummary appends doc, rendered PR-comment style (collapsible
// <details> tables read well in GitHub's Step Summary UI too), to
// $GITHUB_STEP_SUMMARY. Silently does nothing outside GitHub Actions (see
// ci.AppendStepSummary); a write failure is a warning, not a fatal error —
// the report itself was already computed successfully.
func writeCIStepSummary(doc export.Document) {
	var buf strings.Builder
	if err := export.Render(doc, export.FormatPRComment, &buf); err != nil {
		return
	}
	if err := ci.AppendStepSummary(buf.String()); err != nil {
		printNotice(os.Stderr, "warning", "%v", err)
	}
}

// printCIReportStdout prints "ci report"'s stdout output: doc.JSON by
// default (a program parsing this shouldn't have to guess the shape based
// on which ci subcommand produced it — it's the identical treeJSON a plain
// "--export json" would give), or a plain Markdown report with -format md.
func printCIReportStdout(format string, doc export.Document) {
	if isTextFormat(format) {
		_ = tree.RenderCIText(doc, os.Stdout)
		return
	}
	if isMarkdownFormat(format) {
		_ = export.Render(doc, export.FormatMarkdown, os.Stdout)
		return
	}
	_ = export.Render(doc, export.FormatJSON, os.Stdout)
}

// ciResult is "ci check"/"ci diff"'s JSON envelope: status/exit_code carry
// the pass/fail verdict a workflow step wants to branch on without
// re-deriving it from the report body, and report is the same treeJSON/
// comparisonJSON a plain "--export json" would produce (see
// printCIReportStdout) for anything that needs the full detail.
type ciResult struct {
	Status   string `json:"status"`
	ExitCode int    `json:"exit_code"`
	Report   any    `json:"report"`
}

func printCIResultStdout(format string, doc export.Document, exitCode int) {
	if isTextFormat(format) {
		_ = tree.RenderCIText(doc, os.Stdout)
		return
	}
	if isMarkdownFormat(format) {
		_ = export.Render(doc, export.FormatMarkdown, os.Stdout)
		return
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(ciResult{
		Status:   ci.Status(exitCode),
		ExitCode: exitCode,
		Report:   doc.JSON,
	})
}

// isTextFormat: "-format text", plain lines for a tool that shows the
// output as preformatted text (Atlantis' PR comment), see tree.RenderCIText.
func isTextFormat(format string) bool {
	return strings.ToLower(strings.TrimSpace(format)) == "text"
}

func isMarkdownFormat(format string) bool {
	f := strings.ToLower(strings.TrimSpace(format))
	return f == "md" || f == "markdown"
}
