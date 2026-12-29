package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
	"github.com/rulssss/cloudcosttree/cli/pkg/ci"
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

// This file implements "cloudcosttree ci comment <platform> ...": the same
// report+policy computation as "ci check"/"ci diff", followed by actually
// posting (or updating in place) the result as a PR/MR comment on GitHub,
// GitLab, Azure Repos, or Bitbucket — the logic CI.md's GitLab/Azure
// Pipelines/Bitbucket Pipelines sections used to ask every pipeline to
// hand-roll as a curl+jq script. See pkg/ci/comment.go for the per-platform
// HTTP clients and CI.md for the field-by-field environment variable
// defaults each platform's CI system sets automatically.

func printCICommentUsage() {
	writeHelp(os.Stdout, `{B}ci comment{R} - compute a cost/policy report and post it as a PR/MR comment.

Every flag below falls back to the environment variable a real pipeline run
of that platform already sets automatically — inside GitHub Actions, GitLab
CI, Azure Pipelines, or Bitbucket Pipelines, only -token (and, on Azure,
enabling "Allow scripts to access the OAuth token") ever needs wiring by
hand. See CI.md's per-platform sections for exactly which secret to supply.

{B}Usage:{R}
	cloudcosttree ci comment github     <infrastructure_file> [options]
	cloudcosttree ci comment gitlab     <infrastructure_file> [options]
	cloudcosttree ci comment azure      <infrastructure_file> [options]
	cloudcosttree ci comment bitbucket  <infrastructure_file> [options]
	cloudcosttree ci comment <platform> <baseline_file> <current_file> [options]
	cloudcosttree ci comment <platform> <current_file> -baseline <baseline_file> [options]
	cloudcosttree ci comment <platform> <plan.json> [options]

	A plan JSON alone ("terraform show -json <planfile>") is compared with
	the state it was planned against (its prior_state): the comment shows
	the plan's change.

{B}Options (shared with "ci check"/"ci diff"):{R}
	-prices <path>          AWS price catalog in JSON (default: ./data/prices.json,
	                        else the newer of data/prices.json next to the
	                        binary and ~/.cloudcosttree/prices.json)
	-params <path>          CloudFormation parameter overrides in JSON
	-policies <path>        Policies file (falls back to ./policies.yaml, then ~/.cloudcosttree/policies.yaml)
	-baseline <path>        Baseline file (alternative to two positionals — switches to diff mode)
	-max-monthly-cost <n>   Fail the run if total monthly cost exceeds <n> (every plan)
	-max-monthly-increase <n|n%>
	                        Fail the run if the change adds more than $<n>/month, or <n>% of the
	                        baseline (diff mode only; CloudCostTree Roots)
	-format json|md|text    Stdout format for the primary result (default: json) — separate from the
	                        posted comment, which is always the same Markdown either way
	-export <format>[:<path>]
	                        Additionally write the report in another format — same as "ci check"

{B}Comment options:{R}
	-behavior update|new|delete-and-new
	                        update (default): edit CloudCostTree's previous comment on this PR/MR
	                        in place, or create one if none exists yet.
	                        new: always post a fresh comment, leaving any previous one untouched.
	                        delete-and-new: remove every previous CloudCostTree comment first, then
	                        post a new one.
	-token <token>          Auth token. Default: $GITHUB_TOKEN / $GITLAB_TOKEN / $SYSTEM_ACCESSTOKEN /
	                        $BITBUCKET_STEP_OAUTH_TOKEN, matching the platform in use.
	-pull-request <n>       PR number / MR IID / PR ID to comment on. Default: parsed from the
	                        platform's own CI environment (GitHub Actions' event payload,
	                        $CI_MERGE_REQUEST_IID, $SYSTEM_PULLREQUEST_PULLREQUESTID, $BITBUCKET_PR_ID).

	-suggest                           GitHub only. Also leave each saving that is safe to apply as a
	                                   suggested change on its line (see "cloudcosttree ci -h").
	-github-repo <owner/repo>          GitHub only. Default: $GITHUB_REPOSITORY
	-gitlab-project <id or path>       GitLab only. Default: $CI_PROJECT_ID
	-gitlab-url <api base>             GitLab only. Default: $CI_API_V4_URL, else https://gitlab.com/api/v4
	-azure-org-url <collection URI>    Azure only. Default: $SYSTEM_COLLECTIONURI
	-azure-project <team project>      Azure only. Default: $SYSTEM_TEAMPROJECT
	-azure-repo <repo name>            Azure only. Default: $BUILD_REPOSITORY_NAME
	-bitbucket-workspace <workspace>   Bitbucket only. Default: $BITBUCKET_WORKSPACE
	-bitbucket-repo <repo slug>        Bitbucket only. Default: $BITBUCKET_REPO_SLUG

{B}Examples:{R}
	cloudcosttree ci comment github ./main.tf
	cloudcosttree ci comment gitlab base.tfstate current.tfstate
	cloudcosttree ci comment azure current.tfstate -baseline base.tfstate
	cloudcosttree ci comment bitbucket ./infra -behavior new
	cloudcosttree ci comment github plan.json -max-monthly-cost 5000
`)
}

func parseCICommentCLI(args []string) (cfg cliConfig, ok bool) {
	if len(args) == 0 {
		printCICommentUsage()
		return cliConfig{}, false
	}
	if args[0] == "-h" || args[0] == "--help" || args[0] == "-help" {
		printCICommentUsage()
		return cliConfig{mode: modeHelp}, true
	}

	platform := ci.Platform(strings.ToLower(strings.TrimSpace(args[0])))
	switch platform {
	case ci.PlatformGitHub, ci.PlatformGitLab, ci.PlatformAzure, ci.PlatformBitbucket:
	default:
		printError("unknown ci comment platform: %s (use: github, gitlab, azure, bitbucket)", args[0])
		printCICommentUsage()
		return cliConfig{}, false
	}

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

	behavior := ""
	token := ""
	pullRequest := ""
	githubRepo := ""
	gitlabProject := ""
	gitlabURL := ""
	azureOrgURL := ""
	azureProject := ""
	azureRepo := ""
	bitbucketWorkspace := ""
	bitbucketRepo := ""

	// The comment-specific flags are all plain "one value" strings, unlike
	// -format/-max-monthly-cost/-export below (which need their own
	// validation), so a small lookup table handles both "-flag value" and
	// "-flag=value" forms for all of them in one place instead of a
	// switch-case per flag.
	stringFlags := map[string]*string{
		"-behavior":            &behavior,
		"-token":               &token,
		"-pull-request":        &pullRequest,
		"--pull-request":       &pullRequest,
		"-github-repo":         &githubRepo,
		"-gitlab-project":      &gitlabProject,
		"-gitlab-url":          &gitlabURL,
		"-azure-org-url":       &azureOrgURL,
		"-azure-project":       &azureProject,
		"-azure-repo":          &azureRepo,
		"-bitbucket-workspace": &bitbucketWorkspace,
		"-bitbucket-repo":      &bitbucketRepo,
	}

	rest := normalizeLongFlags(args[1:])
	positionals := make([]string, 0, 2)

	for i := 0; i < len(rest); i++ {
		arg := rest[i]

		if ptr, known := stringFlags[arg]; known {
			i++
			if i >= len(rest) {
				printCICommentUsage()
				return cliConfig{}, false
			}
			*ptr = rest[i]
			continue
		}
		if name, value, hasEq := strings.Cut(arg, "="); hasEq {
			if ptr, known := stringFlags[name]; known {
				*ptr = value
				continue
			}
		}

		switch {
		case arg == "-max-monthly-cost", arg == "--max-monthly-cost":
			i++
			if i >= len(rest) {
				printCICommentUsage()
				return cliConfig{}, false
			}
			v, valid := parseMaxMonthlyCostValue(rest[i])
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
			if i >= len(rest) {
				printCICommentUsage()
				return cliConfig{}, false
			}
			v, valid := parseMaxMonthlyIncreaseValue(rest[i])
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
			if i >= len(rest) {
				printCICommentUsage()
				return cliConfig{}, false
			}
			format = rest[i]

		case strings.HasPrefix(arg, "-format="):
			format = strings.TrimPrefix(arg, "-format=")

		case arg == "-prices":
			i++
			if i >= len(rest) {
				printCICommentUsage()
				return cliConfig{}, false
			}
			pricesPath = rest[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case arg == "-params", arg == "--params":
			i++
			if i >= len(rest) {
				printCICommentUsage()
				return cliConfig{}, false
			}
			paramsPath = rest[i]

		case strings.HasPrefix(arg, "-params="), strings.HasPrefix(arg, "--params="):
			_, paramsPath, _ = strings.Cut(arg, "=")

		case arg == "-policies":
			i++
			if i >= len(rest) {
				printCICommentUsage()
				return cliConfig{}, false
			}
			policiesPath = rest[i]

		case strings.HasPrefix(arg, "-policies="):
			policiesPath = strings.TrimPrefix(arg, "-policies=")

		case arg == "-baseline":
			i++
			if i >= len(rest) {
				printCICommentUsage()
				return cliConfig{}, false
			}
			baselinePath = rest[i]

		case strings.HasPrefix(arg, "-baseline="):
			baselinePath = strings.TrimPrefix(arg, "-baseline=")

		case arg == "-export", arg == "--export":
			i++
			if i >= len(rest) {
				printCICommentUsage()
				return cliConfig{}, false
			}
			f, p, err := parseExportSpec(rest[i])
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
			printCICommentUsage()
			return cliConfig{}, false

		default:
			positionals = append(positionals, arg)
		}
	}

	if err := validateCIFormat(format); err != nil {
		printError("%v", err)
		return cliConfig{}, false
	}
	parsedBehavior, err := ci.ParseBehavior(behavior)
	if err != nil {
		printError("%v", err)
		return cliConfig{}, false
	}

	target := ci.CommentTarget{Platform: platform}
	if token != "" {
		target.Token = token
	} else {
		target.Token = defaultCommentToken(platform)
	}
	if pullRequest != "" {
		target.PullRequest = pullRequest
	} else {
		target.PullRequest = defaultCommentPullRequest(platform)
	}
	switch platform {
	case ci.PlatformGitHub:
		target.APIBase = "https://api.github.com"
		target.Repo = githubRepo
		if target.Repo == "" {
			target.Repo = os.Getenv("GITHUB_REPOSITORY")
		}
	case ci.PlatformGitLab:
		target.APIBase = gitlabURL
		if target.APIBase == "" {
			target.APIBase = defaultGitLabAPIBase()
		}
		target.ProjectID = gitlabProject
		if target.ProjectID == "" {
			target.ProjectID = os.Getenv("CI_PROJECT_ID")
		}
	case ci.PlatformAzure:
		target.APIBase = azureOrgURL
		if target.APIBase == "" {
			target.APIBase = os.Getenv("SYSTEM_COLLECTIONURI")
		}
		target.AzureProject = azureProject
		if target.AzureProject == "" {
			target.AzureProject = os.Getenv("SYSTEM_TEAMPROJECT")
		}
		target.AzureRepo = azureRepo
		if target.AzureRepo == "" {
			target.AzureRepo = os.Getenv("BUILD_REPOSITORY_NAME")
		}
	case ci.PlatformBitbucket:
		target.APIBase = "https://api.bitbucket.org/2.0"
		target.Workspace = bitbucketWorkspace
		if target.Workspace == "" {
			target.Workspace = os.Getenv("BITBUCKET_WORKSPACE")
		}
		target.RepoSlug = bitbucketRepo
		if target.RepoSlug == "" {
			target.RepoSlug = os.Getenv("BITBUCKET_REPO_SLUG")
		}
	}

	cfg = cliConfig{
		mode:                  modeCI,
		ciSubcommand:          "comment",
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
		ciCommentTarget:       target,
		ciCommentBehavior:     string(parsedBehavior),
	}

	if baselinePath != "" {
		if len(positionals) != 1 {
			printCICommentUsage()
			return cliConfig{}, false
		}
		cfg.baselinePath = baselinePath
		cfg.currentPath = positionals[0]
		return cfg, true
	}

	switch len(positionals) {
	case 1:
		cfg.configPath = positionals[0]
	case 2:
		cfg.baselinePath = positionals[0]
		cfg.currentPath = positionals[1]
	default:
		printCICommentUsage()
		return cliConfig{}, false
	}
	return cfg, true
}

func defaultGitLabAPIBase() string {
	if v := os.Getenv("CI_API_V4_URL"); v != "" {
		return v
	}
	return "https://gitlab.com/api/v4"
}

func defaultCommentToken(platform ci.Platform) string {
	switch platform {
	case ci.PlatformGitHub:
		return os.Getenv("GITHUB_TOKEN")
	case ci.PlatformGitLab:
		return os.Getenv("GITLAB_TOKEN")
	case ci.PlatformAzure:
		return os.Getenv("SYSTEM_ACCESSTOKEN")
	case ci.PlatformBitbucket:
		return os.Getenv("BITBUCKET_STEP_OAUTH_TOKEN")
	default:
		return ""
	}
}

func defaultCommentPullRequest(platform ci.Platform) string {
	switch platform {
	case ci.PlatformGitHub:
		return defaultGitHubPullRequest()
	case ci.PlatformGitLab:
		return os.Getenv("CI_MERGE_REQUEST_IID")
	case ci.PlatformAzure:
		return os.Getenv("SYSTEM_PULLREQUEST_PULLREQUESTID")
	case ci.PlatformBitbucket:
		return os.Getenv("BITBUCKET_PR_ID")
	default:
		return ""
	}
}

// defaultGitHubPullRequest reads the PR number out of the pull_request
// event payload GitHub Actions points GITHUB_EVENT_PATH at — the
// documented way to get it without parsing GITHUB_REF's "refs/pull/N/merge"
// shape by hand. Returns "" (not an error) on anything but a clean
// pull_request-event payload; parseCICommentCLI leaves that to
// ci.PostComment's own "missing pull request" validation instead of
// duplicating it here.
func defaultGitHubPullRequest() string {
	eventPath := os.Getenv("GITHUB_EVENT_PATH")
	if eventPath == "" {
		return ""
	}
	data, err := os.ReadFile(eventPath)
	if err != nil {
		return ""
	}
	var event struct {
		PullRequest struct {
			Number int `json:"number"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(data, &event); err != nil || event.PullRequest.Number == 0 {
		return ""
	}
	return strconv.Itoa(event.PullRequest.Number)
}

// runCIComment computes the same report+policy result "ci check"/"ci diff"
// would (single file, or a baseline/current pair once -baseline or two
// positionals are given), then posts it as a PR/MR comment via
// ci.PostComment instead of relying on the caller to wire up
// gh/curl/jq itself.
func runCIComment(cfg cliConfig) {
	// One plan JSON: its change, against its own prior state (ci_plan.go).
	if cfg.baselinePath == "" && cfg.configPath != "" && parser.IsTerraformPlanJSON(cfg.configPath) {
		cfg.currentPath, cfg.configPath, cfg.planBaseline = cfg.configPath, "", true
	}
	diffMode := cfg.baselinePath != "" || cfg.planBaseline

	if diffMode && !cfg.planBaseline {
		if err := validateConfigPath(cfg.baselinePath); err != nil {
			printError("invalid baseline: %v", err)
			os.Exit(1)
		}
		if err := validateConfigPath(cfg.currentPath); err != nil {
			printError("invalid current: %v", err)
			os.Exit(1)
		}
	} else if diffMode {
		if err := validateConfigPath(cfg.currentPath); err != nil {
			printError("invalid current: %v", err)
			os.Exit(1)
		}
	} else if err := validateConfigPath(cfg.configPath); err != nil {
		printError("%v", err)
		os.Exit(1)
	}

	cfg.pricesPath = autoRefreshPriceCatalogIfStale(cfg.pricesPath)

	var doc export.Document
	var violations []policy.Violation
	var reportPath string
	var reportInfra model.Infrastructure
	var finopsSel finops.Selection
	var finopsRecs []finops.Recommendation

	if diffMode {
		base, cur, baseLabel, err := loadCIDiffSides(cfg)
		if err != nil {
			printError("%v", err)
			os.Exit(1)
		}
		baselineInfra, baselineBreakdown := base.infra, base.breakdown
		currentInfra, currentBreakdown := cur.infra, cur.breakdown
		violations, _ = reportGates(cfg, currentInfra, budgetTotals(currentBreakdown), &diffBase{infra: baselineInfra, totals: budgetTotals(baselineBreakdown)}, true)
		printInputNotes(cfg, baselineInfra, currentInfra)
		finopsSel, finopsRecs = computeFinOpsSelection(currentInfra, cfg.pricesPath, cfg.priceOverridesPath, cfg.includeGovernance, cfg.withUsage, cfg.accountsPath)
		doc = tree.BuildComparisonDocument(baselineInfra, baselineBreakdown, currentInfra, currentBreakdown, baseLabel, cfg.currentPath, finopsSel, finopsRecs, violations, isPro(), cfg.withUsage)
		reportPath, reportInfra = cfg.currentPath, currentInfra
	} else {
		infra, breakdown, err := loadAndEstimate(cfg.configPath, cfg.pricesPath, cfg.paramsPath, cfg.usagePath, cfg.priceOverridesPath, nil)
		if err != nil {
			printError("%v", err)
			os.Exit(1)
		}
		violations, _ = reportGates(cfg, infra, budgetTotals(breakdown), nil, true)
		printInputNotes(cfg, infra)
		finopsSel, finopsRecs = computeFinOpsSelection(infra, cfg.pricesPath, cfg.priceOverridesPath, cfg.includeGovernance, cfg.withUsage, cfg.accountsPath)
		doc = tree.BuildTreeDocument(infra, breakdown, false, cfg.configPath, finopsSel, finopsRecs, violations, isPro(), cfg.withUsage)
		reportPath, reportInfra = cfg.configPath, infra
	}

	exitCode := ci.ExitCode(violations)

	writeCIStepSummary(doc)
	if ci.IsGitHubActions() {
		ci.PrintAnnotations(os.Stderr, violations, reportPath)
	}

	var buf strings.Builder
	if err := export.Render(doc, export.FormatPRComment, &buf); err != nil {
		printError("could not render the comment: %v", err)
		os.Exit(1)
	}

	summary, err := ci.PostComment(context.Background(), cfg.ciCommentTarget, ci.Behavior(cfg.ciCommentBehavior), export.PRCommentMarker, buf.String())
	if err != nil {
		printError("could not post the comment to %s: %v", cfg.ciCommentTarget.Platform, err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "✓ %s (%s)\n", i18n.Tr(summary), cfg.ciCommentTarget.Platform)

	printCIResultStdout(cfg.ciFormat, doc, exitCode)
	writeCIExport(cfg, doc)
	postCISuggestions(cfg, reportPath, reportInfra, finopsSel)

	os.Exit(exitCode)
}
