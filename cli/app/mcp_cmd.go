package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rulssss/cloudcosttree/cli/internal/buildinfo"
	"github.com/rulssss/cloudcosttree/cli/pkg/budget"
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
	"github.com/rulssss/cloudcosttree/cli/pkg/usagefile"
)

// This file implements "cloudcosttree mcp": a Model Context Protocol server
// over stdio, so AI assistants (Claude Code/Desktop, Cursor, Copilot agent
// mode, ...) can ask this tool what a piece of infrastructure-as-code costs
// instead of guessing. Every number comes from the same engine and price
// catalog the CLI uses; the assistant only relays it. Every tool is
// read-only: none writes a file, applies a change, or reads the user's AWS
// account (no --with-usage / --reconcile / --flow-logs here).

func printMCPHelp() {
	writeHelp(os.Stdout, `{B}MCP server{R} - let AI assistants price your infrastructure with CloudCostTree.
Speaks the Model Context Protocol over stdio. Your assistant starts it; you
don't run it by hand. Tools: estimate_cost, compare_cost, what_if,
usage_template, iam_policy, org_report (Roots). All read-only: nothing is
written or applied. For a .tf/.tofu input, the terraform/tofu plan it runs
uses your active AWS credentials only to read data blocks and remote state.
estimate_cost, compare_cost and what_if also take a usage file, price
overrides, CloudFormation parameters and a budget
(max_monthly_cost, every plan; max_monthly_increase, Roots) and say whether
the result fits and how much room is left, and a policies file
(policies_path, Roots) and say which rules the result breaks.

{B}Usage:{R}
	cloudcosttree mcp [-prices <path>]

{B}Setup:{R}
{=}	Claude Code:     claude mcp add cloudcosttree -- cloudcosttree mcp
{=}	Cursor:          .cursor/mcp.json
{=}	VS Code/Copilot: .vscode/mcp.json
{=}	Claude Desktop:  claude_desktop_config.json

	The JSON configs all take the same entry:
{=}	  "cloudcosttree": { "command": "cloudcosttree", "args": ["mcp"] }
	(VS Code nests it under "servers", the others under "mcpServers".)
`)
}

func parseMCPCLI(args []string) (cfg cliConfig, ok bool) {
	pricesPath := cost.DefaultPricesPath()
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printMCPHelp()
			return cliConfig{mode: modeHelp}, true
		case arg == "-prices" || arg == "--prices":
			if i+1 >= len(args) {
				printError("%s requires a path", arg)
				return cliConfig{}, false
			}
			i++
			pricesPath = args[i]
		case strings.HasPrefix(arg, "-prices=") || strings.HasPrefix(arg, "--prices="):
			pricesPath = arg[strings.Index(arg, "=")+1:]
		default:
			printError("unknown argument %q for 'mcp'", arg)
			printMCPHelp()
			return cliConfig{}, false
		}
	}
	return cliConfig{mode: modeMCP, pricesPath: pricesPath}, true
}

// runMCP serves MCP over stdin/stdout until the client disconnects.
//
// stdout is the protocol channel: a single stray line on it corrupts the
// JSON-RPC stream. The real stdout is kept for the transport, and os.Stdout
// is pointed at stderr for the rest of the process, so every notice the
// engine's callers print (usage notes, catalog refresh, upgrade nudges)
// lands on stderr, which MCP clients treat as a log.
func runMCP(cfg cliConfig) {
	protocolOut := os.Stdout
	os.Stdout = os.Stderr
	// An assistant reads the answers and tells them in the user's language.
	i18n.Set(i18n.English)

	cfg.pricesPath = autoRefreshPriceCatalogIfStale(cfg.pricesPath)

	server := newMCPServer(cfg.pricesPath)
	transport := &mcp.IOTransport{Reader: os.Stdin, Writer: protocolOut}
	if err := server.Run(context.Background(), transport); err != nil {
		printError("mcp server: %v", err)
		os.Exit(1)
	}
}

const mcpServerInstructions = `CloudCostTree prices AWS infrastructure-as-code (Terraform, Terragrunt, CloudFormation, CDK output, Pulumi stack exports, Terraform state) from its own AWS price catalog, without deploying anything.

Use estimate_cost after writing or editing infrastructure code, compare_cost to show what a change adds or saves (two versions, or one Terraform plan JSON against what is deployed), what_if to price a hypothetical change (instance type, count, storage, region, a new resource, all the safe savings at once...) without editing files, iam_policy for the least-privilege IAM policy needed to deploy it, and org_report for the whole organization's cost by team, account and environment from its cloudcosttree-org.yaml.

When the user has a monthly budget, pass it as max_monthly_cost (and, to cap what one change may add, max_monthly_increase on compare_cost or what_if). The summary then says whether it fits and how much room is left; if it is over budget, say so and use what_if to look for a version that fits instead of presenting it as done. When the project has a policies file (policies.yaml), pass it as policies_path: a policy violation marked as blocking would fail the CI check, so fix it or tell the user.

Never estimate AWS prices yourself. Report the totals these tools return, and pass along their notes (resources that couldn't be priced, assumed usage volumes, sizes or operating systems, on-demand list prices) instead of presenting the numbers as more exact than they are. When a figure rests on an assumed volume, ask the user for the real one: usage_template returns a usage file to fill in, and the cost tools read it as usage_path. Data transfer (NAT Gateway processing, internet egress, cross-AZ) is not in an EC2, VPC or NAT Gateway figure unless the configuration declares it: what_if's nat-data and data-out price it.`

type mcpServer struct {
	pricesPath string
	// mu serializes tool calls: a .tf input runs `terraform plan` in the
	// user's directory, and two plans of the same root at once would fight
	// over its lock and .terraform directory.
	mu sync.Mutex
}

func newMCPServer(pricesPath string) *mcp.Server {
	version := buildinfo.Resolved()
	server := mcp.NewServer(&mcp.Implementation{
		Name:       "cloudcosttree",
		Title:      "CloudCostTree",
		Version:    version,
		WebsiteURL: "https://cloudcosttree.com",
	}, &mcp.ServerOptions{Instructions: mcpServerInstructions})

	s := &mcpServer{pricesPath: pricesPath}
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "estimate_cost",
		Title:       "Estimate infrastructure cost",
		Description: "Monthly AWS cost of an infrastructure-as-code input, per resource, with FinOps savings recommendations and a Cost Score. Use it after writing or editing Terraform/CloudFormation/Pulumi. A .tf directory runs a read-only `terraform plan` (or `tofu plan` for OpenTofu). Report the returned total and its notes as-is. Optional max_monthly_cost checks the total against the user's budget.",
		Annotations: readOnly,
	}, s.estimateCost)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "compare_cost",
		Title:       "Compare cost of two versions",
		Description: "Cost difference between two versions of the same infrastructure (e.g. a copy of the original vs. the edited one), per resource. With only current_path, a Terraform/OpenTofu plan JSON (terraform show -json <planfile>), it compares what is deployed with what the plan leaves. Use it to show what a change adds or saves per month. Optional max_monthly_cost / max_monthly_increase check the change against the user's budget.",
		Annotations: readOnly,
	}, s.compareCost)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "what_if",
		Title:       "Price a hypothetical change",
		Description: "Prices a hypothetical change without editing any file: resize, re-count, change storage, move region, add or remove resources, and get the before/after monthly cost. Each change is {target, flags}, {target, remove: true} or {add: {type, name, ...}}. optimize: true, instead of changes, applies every savings recommendation that is safe without a decision. target is the resource's address or exact name as the report shows it (e.g. aws_instance.web). " + whatIfFlagGuide() + "Optional max_monthly_cost / max_monthly_increase check the result against the user's budget, to find a version that fits.",
		Annotations: readOnly,
	}, s.whatIf)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "usage_template",
		Title:       "Usage file to fill in",
		Description: "Returns a usage file (YAML) for an infrastructure: one entry per resource priced from an assumed volume (Lambda invocations, SQS requests, S3 GB...), with the value assumed today, and a commented one per resource that has no price until its volume is declared (Step Functions, Backup vaults...). Use it when a cost rests on assumed volumes or leaves such a resource out: ask the user for the real numbers, edit them in, save the file and pass it as usage_path to the cost tools. It writes nothing itself.",
		Annotations: readOnly,
	}, s.usageTemplate)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "iam_policy",
		Title:       "Least-privilege IAM deploy policy",
		Description: "Least-privilege IAM policy (JSON) with the actions needed to deploy an infrastructure-as-code input, plus a privilege-escalation review. On Free the Resource is \"*\"; Roots scopes it to the declared ARNs and adds a cost review of the policies the configuration declares (DynamoDB Scan / PartiQL SELECT that can read a whole table).",
		Annotations: readOnly,
	}, s.iamPolicy)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "org_report",
		Title:       "Organization cost report",
		Description: "Cost of many stacks at once, from an org file (cloudcosttree-org.yaml) that lists each stack with its team, AWS account and environment: totals by team, account, environment and stack, team and stack budgets (who is over), stacks that could not be estimated (left out of the totals, never counted as $0) and the biggest savings across the organization. Use it for questions about the whole organization or a team's spend. It estimates every stack in turn, so it can take a minute or more with many stacks. Requires CloudCostTree Roots.",
		Annotations: readOnly,
	}, s.orgReport)

	return server
}

type mcpPathInput struct {
	Path           string   `json:"path" jsonschema:"Infrastructure to analyze: a Terraform or OpenTofu directory (or a single .tf file), a Terragrunt or Atmos root directory, a .tfstate, a CloudFormation or CDK-synthesized template (JSON or YAML), a Pulumi stack export, a rendered Kubernetes manifest (helm template / kustomize build output), or a CloudCostTree YAML/JSON file. Relative to the directory the assistant started the server in."`
	MaxMonthlyCost *float64 `json:"max_monthly_cost,omitempty" jsonschema:"Optional monthly budget for the whole infrastructure, in dollars. Pass it whenever the user has stated a budget: the result says whether the total fits and how much room is left. Free on every plan."`
	mcpFiles
}

type mcpCompareInput struct {
	BaselinePath       string   `json:"baseline_path,omitempty" jsonschema:"The original version (same kinds of input as estimate_cost's path). Omit it only when current_path is a Terraform/OpenTofu plan JSON: the plan's own prior state is the baseline."`
	CurrentPath        string   `json:"current_path" jsonschema:"The changed version."`
	MaxMonthlyCost     *float64 `json:"max_monthly_cost,omitempty" jsonschema:"Optional monthly budget for the whole infrastructure, in dollars. Pass it whenever the user has stated a budget: the result says whether the total fits and how much room is left. Free on every plan."`
	MaxMonthlyIncrease string   `json:"max_monthly_increase,omitempty" jsonschema:"Optional budget for this change alone: dollars (\"200\") or a percentage of the baseline (\"15%\"). The result says whether the change fits and how much room is left. Requires CloudCostTree Roots."`
	mcpFiles
}

type mcpWhatIfChange struct {
	Target string            `json:"target,omitempty" jsonschema:"Resource address or exact name as the cost report shows it. When several share a name, name#2 picks the second. Omit it only for region, which moves the whole infrastructure."`
	Flags  map[string]string `json:"flags,omitempty" jsonschema:"What-if flags to apply to target, without dashes, e.g. {\"instance-type\": \"t3.small\"}."`
	Remove bool              `json:"remove,omitempty" jsonschema:"Simulate deleting target instead of changing it."`
	Add    map[string]any    `json:"add,omitempty" jsonschema:"Simulate a new resource, without target or flags: type and name, plus the fields that price it, named as the report shows them on a resource of that type, e.g. {\"type\": \"rds\", \"name\": \"replica\", \"instance_type\": \"db.r6g.large\", \"size_gb\": 100}. A field that doesn't exist is an error."`
}

type mcpWhatIfInput struct {
	Path               string            `json:"path" jsonschema:"Infrastructure to simulate on (same kinds of input as estimate_cost's path)."`
	Changes            []mcpWhatIfChange `json:"changes,omitempty" jsonschema:"Changes applied in order against the same evolving infrastructure. Required unless optimize is true."`
	Optimize           bool              `json:"optimize,omitempty" jsonschema:"Apply every savings recommendation that is safe without a decision (never a Graviton, Multi-AZ or Reserved Instance one), instead of changes."`
	MaxMonthlyCost     *float64          `json:"max_monthly_cost,omitempty" jsonschema:"Optional monthly budget for the whole infrastructure, in dollars. Pass it whenever the user has stated a budget: the result says whether the total fits and how much room is left. Free on every plan."`
	MaxMonthlyIncrease string            `json:"max_monthly_increase,omitempty" jsonschema:"Optional budget for this change alone: dollars (\"200\") or a percentage of the baseline (\"15%\"). The result says whether the change fits and how much room is left. Requires CloudCostTree Roots."`
	mcpFiles
}

type mcpOrgInput struct {
	OrgFile string `json:"org_file" jsonschema:"Path to the org file (cloudcosttree-org.yaml) that lists the stacks."`
}

type mcpIAMInput struct {
	Path      string `json:"path" jsonschema:"Infrastructure to generate the deploy policy for."`
	PlanPath  string `json:"plan_path,omitempty" jsonschema:"Optional terraform show -json plan file for real resolved values. A resource the plan changes gets only the actions of that change (not enough for a pipeline that keeps deploying) and one it leaves unchanged keeps all of them. For a policy of only what a plan changes, pass the plan as path instead."`
	StatePath string `json:"state_path,omitempty" jsonschema:"Optional .tfstate overlay for real identifiers (more precise ARNs on Roots)."`
	UsagePath string `json:"usage_path,omitempty" jsonschema:"Optional usage file (YAML). On Roots, monthly_stored_gb per DynamoDB table prices one full Scan in the cost review, and scan_intended: true silences a Scan the app really needs."`
}

func (s *mcpServer) estimateCost(_ context.Context, _ *mcp.CallToolRequest, in mcpPathInput) (*mcp.CallToolResult, any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	caps, err := parseMCPBudgetCaps(in.MaxMonthlyCost, "")
	if err != nil {
		return nil, nil, err
	}
	if err := in.mcpFiles.check(); err != nil {
		return nil, nil, err
	}
	if err := validateConfigPath(in.Path); err != nil {
		return nil, nil, err
	}
	infra, breakdown, standIn, err := loadAndEstimateNoted(in.Path, s.pricesPath, in.mcpFiles)
	if err != nil {
		return nil, nil, err
	}
	budgetLines, violations := caps.check(nil, budgetTotals(breakdown))
	policyLines, violations, err := in.checkPolicies(infra, s.pricesPath, nil, violations)
	if err != nil {
		return nil, nil, err
	}
	verdicts := append(budgetLines, policyLines...)
	sel, recs := computeFinOpsSelection(infra, s.pricesPath, in.PriceOverridesPath, false, false, "")
	doc := tree.BuildTreeDocument(infra, breakdown, false, in.Path, sel, recs, violations, isPro(), false)
	summary := fmt.Sprintf("Estimated monthly cost of %s: $%.2f (CloudCostTree engine, %s).", in.Path, mcpCents(breakdown.Monthly), in.priceBasis())
	summary = withCaveats(withVerdicts(summary, verdicts), tree.EstimateCaveats(breakdown), nil)
	summary = in.withInputNotes(summary, s.pricesPath, infra)
	return mcpDocumentResult(withStandInNotes(summary, mcpStandIn{notice: standIn}), doc)
}

func (s *mcpServer) orgReport(_ context.Context, _ *mcp.CallToolRequest, in mcpOrgInput) (*mcp.CallToolResult, any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, ok := edition.Current().(edition.OrgReporter)
	if !ok {
		return nil, nil, fmt.Errorf("org_report is available in the official CloudCostTree build: %s", edition.RootsURL)
	}
	if strings.TrimSpace(in.OrgFile) == "" {
		return nil, nil, fmt.Errorf("org_file is required: the path to cloudcosttree-org.yaml")
	}
	summary, doc, err := r.OrgReport(in.OrgFile, s.pricesPath)
	if err != nil {
		return nil, nil, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, nil, fmt.Errorf("rendering the report: %w", err)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: summary},
		&mcp.TextContent{Text: string(raw)},
	}}, nil, nil
}

func (s *mcpServer) compareCost(_ context.Context, _ *mcp.CallToolRequest, in mcpCompareInput) (*mcp.CallToolResult, any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	caps, err := parseMCPBudgetCaps(in.MaxMonthlyCost, in.MaxMonthlyIncrease)
	if err != nil {
		return nil, nil, err
	}
	if err := in.mcpFiles.check(); err != nil {
		return nil, nil, err
	}
	if in.BaselinePath != "" {
		if err := validateConfigPath(in.BaselinePath); err != nil {
			return nil, nil, fmt.Errorf("invalid baseline_path: %w", err)
		}
	}
	if err := validateConfigPath(in.CurrentPath); err != nil {
		return nil, nil, fmt.Errorf("invalid current_path: %w", err)
	}
	if in.BaselinePath == "" && !parser.IsTerraformPlanJSON(in.CurrentPath) {
		return nil, nil, fmt.Errorf("baseline_path is required: only a Terraform/OpenTofu plan JSON (terraform show -json <planfile>) carries its own baseline, and %s isn't one", in.CurrentPath)
	}
	base, cur, baseLabel, standIns, err := mcpDiffSides(in, s.pricesPath)
	if err != nil {
		return nil, nil, err
	}
	baseTotals := budgetTotals(base.breakdown)
	budgetLines, violations := caps.check(&baseTotals, budgetTotals(cur.breakdown))
	policyLines, violations, err := in.checkPolicies(cur.infra, s.pricesPath, &base.infra, violations)
	if err != nil {
		return nil, nil, err
	}
	verdicts := append(budgetLines, policyLines...)
	sel, recs := computeFinOpsSelection(cur.infra, s.pricesPath, in.PriceOverridesPath, false, false, "")
	doc := tree.BuildComparisonDocument(base.infra, base.breakdown, cur.infra, cur.breakdown, baseLabel, in.CurrentPath, sel, recs, violations, isPro(), false)
	delta := cur.breakdown.Monthly - base.breakdown.Monthly
	summary := fmt.Sprintf("Monthly cost: $%.2f (baseline) -> $%.2f (current), %s/month.", mcpCents(base.breakdown.Monthly), mcpCents(cur.breakdown.Monthly), formatSignedDollars(delta)) + in.discountNote()
	baseCaveats := tree.EstimateCaveats(base.breakdown)
	summary = withCaveats(withVerdicts(summary, verdicts), tree.EstimateCaveats(cur.breakdown), &baseCaveats)
	summary = in.withInputNotes(summary, s.pricesPath, base.infra, cur.infra)
	return mcpDocumentResult(withStandInNotes(summary, standIns...), doc)
}

func (s *mcpServer) whatIf(_ context.Context, _ *mcp.CallToolRequest, in mcpWhatIfInput) (*mcp.CallToolResult, any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch {
	case in.Optimize && len(in.Changes) > 0:
		return nil, nil, fmt.Errorf("what_if takes changes or optimize, not both")
	case !in.Optimize && len(in.Changes) == 0:
		return nil, nil, fmt.Errorf("what_if needs at least one change, or optimize: true")
	}
	// Validated before loading the infrastructure, same as --scenario: a
	// bad flag fails fast instead of after a possibly slow terraform plan.
	changes, err := mcpChanges(in.Changes)
	if err != nil {
		return nil, nil, err
	}
	caps, err := parseMCPBudgetCaps(in.MaxMonthlyCost, in.MaxMonthlyIncrease)
	if err != nil {
		return nil, nil, err
	}
	if err := in.mcpFiles.check(); err != nil {
		return nil, nil, err
	}
	if err := validateConfigPath(in.Path); err != nil {
		return nil, nil, err
	}
	infra, err := parser.LoadInfrastructure(in.Path, in.ParamsPath)
	standIn := takeStandInNoticeForReply() // popped even on error, see loadAndEstimateNoted
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the configuration: %w", err)
	}
	if in.UsagePath != "" {
		if infra, err = applyUsageFile(infra, in.UsagePath); err != nil {
			return nil, nil, err
		}
	}
	optimized := ""
	if in.Optimize {
		var ok bool
		if changes, optimized, ok, err = s.optimizeChanges(infra, in.PriceOverridesPath); err != nil {
			return nil, nil, err
		} else if !ok {
			if in.MaxMonthlyCost != nil || in.MaxMonthlyIncrease != "" || in.PoliciesPath != "" {
				optimized += " So the budget and policies were not checked here: estimate_cost checks them on the infrastructure as it is."
			}
			return &mcp.CallToolResult{Content: []mcp.Content{
				&mcp.TextContent{Text: withStandInNotes(optimized, mcpStandIn{notice: standIn})},
			}}, nil, nil
		}
	}
	report, err := tree.RunWhatIfScenario(infra, changes, s.pricesPath, in.PriceOverridesPath)
	if err != nil {
		return nil, nil, fmt.Errorf("could not run what-if: %w", err)
	}
	baseTotals := budget.Totals{Monthly: report.OriginalTotal, SomeUnpriced: report.OriginalHasUnpriced()}
	budgetLines, violations := caps.check(&baseTotals, budget.Totals{Monthly: report.NewTotal, SomeUnpriced: report.SomeNotAvailable})
	policyLines, violations, err := in.checkPolicies(report.SimulatedInfra, s.pricesPath, &infra, violations)
	if err != nil {
		return nil, nil, err
	}
	verdicts := append(budgetLines, policyLines...)
	sel, recs := computeFinOpsSelection(report.SimulatedInfra, s.pricesPath, in.PriceOverridesPath, false, false, "")
	doc := tree.BuildWhatIfDocument(report, in.Path, sel, recs, violations, isPro())
	summary := fmt.Sprintf("Monthly cost: $%.2f now -> $%.2f with these changes, %s/month.", mcpCents(report.OriginalTotal), mcpCents(report.NewTotal), formatSignedDollars(report.DeltaTotal)) + in.discountNote()
	if report.SomeNotAvailable {
		summary += " Some resources couldn't be priced after the change, so the new total is incomplete."
	}
	if optimized != "" {
		summary += "\n" + optimized
	}
	before, after := tree.WhatIfCaveats(report)
	summary = withCaveats(withVerdicts(summary, verdicts), after, &before)
	summary = in.withInputNotes(withFreeAdds(summary, report.Changes), s.pricesPath, infra, report.SimulatedInfra)
	return mcpDocumentResult(withStandInNotes(summary, mcpStandIn{notice: standIn}), doc)
}

func (s *mcpServer) iamPolicy(_ context.Context, _ *mcp.CallToolRequest, in mcpIAMInput) (*mcp.CallToolResult, any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var usageNotes []string
	if in.UsagePath != "" {
		file, err := usagefile.Load(in.UsagePath)
		if err != nil {
			return nil, nil, fmt.Errorf("reading usage_path: %w", err)
		}
		usageNotes = unknownUsageFieldsNote(file)
	}
	b, err := buildIAMPolicy(in.Path, in.PlanPath, in.StatePath, "", "")
	if err != nil {
		return nil, nil, err
	}
	policy, err := json.MarshalIndent(b.doc, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("encoding policy JSON: %w", err)
	}

	var review bytes.Buffer
	iam.RenderPrivesc(&review, b.privesc)
	renderScopeStatus(&review, b.scopeNotes, b.scopableCount)
	iam.RenderSetupNotes(&review, iam.SetupNotes(b.result))
	iam.RenderSizeNote(&review, b.doc)
	if len(b.result.Unmapped) > 0 {
		fmt.Fprintf(&review, "\nnote: no IAM mapping for these resource types, so their actions are not in the policy: %s\n", strings.Join(b.result.Unmapped, ", "))
	}
	// Roots only (the open-source edition returns no findings). No region
	// input: the review prices at us-east-1 and says so.
	iam.RenderCostReview(&review, iamCostReview(cliConfig{
		configPath:   in.Path,
		iamPlanPath:  in.PlanPath,
		iamStatePath: in.StatePath,
		usagePath:    in.UsagePath,
		pricesPath:   s.pricesPath,
	}, b.result))

	summary := fmt.Sprintf("Least-privilege deploy policy for %s: %d action(s).", in.Path, len(b.result.Actions))
	for _, n := range usageNotes {
		summary += "\n" + n
	}
	content := []mcp.Content{
		&mcp.TextContent{Text: summary},
		&mcp.TextContent{Text: string(policy)},
	}
	if text := strings.TrimSpace(review.String()); text != "" {
		content = append(content, &mcp.TextContent{Text: text})
	}
	return &mcp.CallToolResult{Content: content}, nil, nil
}

// mcpDocumentResult returns summary plus the JSON `--export json` renders,
// so an assistant sees the same per-resource breakdown and recommendations
// the CLI exports. Without the indentation: it only spends the assistant's
// context (about a quarter of the reply).
func mcpDocumentResult(summary string, doc export.Document) (*mcp.CallToolResult, any, error) {
	var buf, compact bytes.Buffer
	if err := export.Render(doc, export.FormatJSON, io.Writer(&buf)); err != nil {
		return nil, nil, fmt.Errorf("rendering the report: %w", err)
	}
	if err := json.Compact(&compact, buf.Bytes()); err != nil {
		return nil, nil, fmt.Errorf("rendering the report: %w", err)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: summary},
		&mcp.TextContent{Text: strings.TrimSpace(compact.String())},
	}}, nil, nil
}

// withVerdicts appends the budget and policy verdicts to a tool's summary
// line, the part an assistant reads first.
func withVerdicts(summary string, lines []string) string {
	if len(lines) == 0 {
		return summary
	}
	return summary + "\n" + strings.Join(lines, "\n")
}

// mcpStandIn is one load's stand-in `data` notice (takeStandInNoticeForReply)
// and, when a tool loads more than one input, which one it came from.
type mcpStandIn struct {
	label  string
	notice string
}

// withStandInNotes adds each non-empty stand-in notice to the summary, one
// "Note:" line per input: the CLI prints it to stderr, which an assistant
// never sees, so without this it couldn't tell stand-in values from real
// ones. The summary, not the JSON report: the report is `--export json`'s,
// which has no notes.
func withStandInNotes(summary string, standIns ...mcpStandIn) string {
	for _, s := range standIns {
		if s.notice == "" {
			continue
		}
		label := ""
		if s.label != "" {
			label = " (" + s.label + ")"
		}
		summary += "\nNote" + label + ": " + strings.ToUpper(s.notice[:1]) + s.notice[1:]
	}
	return summary
}

// mcpCents rounds a dollar amount exactly the way the JSON export does
// (pkg/tree round2), so a tool's summary line and the report beside it can
// never disagree by a cent.
func mcpCents(v float64) float64 {
	return math.Round(v*100) / 100
}

func formatSignedDollars(v float64) string {
	v = mcpCents(v)
	if v < 0 {
		return fmt.Sprintf("-$%.2f", -v)
	}
	return fmt.Sprintf("+$%.2f", v)
}
