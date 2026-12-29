package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cfnyaml"
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
	"gopkg.in/yaml.v3"
)

// This file implements the "cloudcosttree iam <path>" command: generate the
// least-privilege IAM policy a Terraform/CloudFormation/Pulumi deployment
// needs, without ever contacting AWS. See pkg/iam for the underlying
// mapper/policy engine (originally forked from iamatic, MIT-licensed by
// Skyline Labs — see pkg/iam/mappings.go's package doc for provenance) and
// its three format-specific scanners.

func printIAMUsage() {
	writeHelp(os.Stdout, `{B}IAM Policy Generator{R} - the least-privilege IAM policy a deployment needs, no AWS account required.

{B}Usage:{R}
	cloudcosttree iam <path> [--plan <planfile>] [--state <statefile>]
	                         [--output text|json] [-o <file>]
	                         [--account-id <id>] [--region <region>]
	cloudcosttree iam <path> --used-by <role ARN> [--plan <planfile>]
	                         [--state <statefile>] [--output text|json] [-o <file>]

{B}Arguments:{R}
	path    A Terraform/OpenTofu module directory or .tf/.tofu file
	        (scanned statically -- no 'terraform init'/'plan', no
	        credentials needed), a CloudFormation template
	        (JSON or YAML), a
	        Pulumi stack export ('pulumi stack export > f.json'), a
	        Terraform plan ('terraform show -json planfile > f.json', or
	        the same with tofu), or an already-applied Terraform state (a
	        raw terraform.tfstate, or 'terraform show -json > f.json' run
	        with NO plan argument).
	        A Terragrunt/Atmos unit works the same as a plain directory --
	        point this at the real Terraform module it resolves to.

{B}Options:{R}
	--plan <planfile>    Only with a directory path: a Terraform plan JSON
	                     (see above) whose real per-resource create/update/
	                     delete actions take precedence over the directory
	                     scan's blanket grant for the same resource type.
	--state <statefile>  Only with a directory path: an already-applied
	                     Terraform state (see above) whose real, already-
	                     resolved attribute values (including a resolved arn
	                     where the provider exports one) take precedence over
	                     the directory scan's declared-or-nothing values --
	                     the exact ARN for a resource whose identifier a
	                     static scan alone can never know pre-apply.
	--output <format>    text (default) or json (a ready-to-attach IAM policy document)
	-o <file>            Write output to file instead of stdout
	--split              With --output json -o <file>: when the policy is over
	                     IAM's 6,144-character limit for a managed policy,
	                     write it as several that each fit (<file>-1.json,
	                     <file>-2.json, ...), granting exactly the same.
	--account-id <id>    (Roots) Fill the account-id segment of every scoped ARN
	                     instead of wildcarding it.
	--region <region>    (Roots) Fill the region segment of every scoped ARN
	                     instead of wildcarding it.
	--usage <file>       (Roots) A usage file: monthly_stored_gb of a DynamoDB
	                     table lets the cost review say what one full Scan
	                     costs; scan_intended: true on a table or a policy
	                     marks a Scan you want.
	--prices <file>      Price catalog for that figure (default: the bundled one).
	--used-by <role ARN> (Roots) Instead of the policy, compare it with a role
	                     of your AWS account: what the role has and doesn't
	                     need, never-used first, and what it used that the
	                     policy doesn't have. Changes nothing. Reads the role
	                     with your AWS credentials, which need iam:GetRole,
	                     iam:ListRolePolicies, iam:GetRolePolicy,
	                     iam:ListAttachedRolePolicies, iam:GetPolicy,
	                     iam:GetPolicyVersion,
	                     iam:GenerateServiceLastAccessedDetails and
	                     iam:GetServiceLastAccessedDetails.

	Terraform data sources (data blocks) are read on every plan and apply, so
	their read permissions are included. On Roots, the IAM policies the
	configuration declares for its application are also reviewed for
	cost-heavy permissions (a DynamoDB Scan over a whole table).

	On Roots, Resource is scoped to the exact ARNs the deployment declares; on
	Free it is "*". A resource whose real identifier AWS only assigns on
	create (and no --state/--plan was given to supply the real value) is
	scoped to its resource TYPE only, not "*" -- see --state above for how
	to get the exact ARN once it's deployed.

{B}Examples:{R}
	cloudcosttree iam ./infra/
	cloudcosttree iam ./infra/ --plan plan.json
	cloudcosttree iam ./infra/ --state terraform.tfstate
	cloudcosttree iam ./infra/ --output json -o deployer-policy.json
	cloudcosttree iam ./infra/ --output json -o deployer-policy.json --split
	cloudcosttree iam template.yaml
	cloudcosttree iam pulumi-export.json
	cloudcosttree iam terraform.tfstate
	cloudcosttree iam ./infra/ --usage usage.yaml
	cloudcosttree iam ./infra/ --used-by arn:aws:iam::111122223333:role/deployer
`)
}

func parseIAMCLI(args []string) (cfg cliConfig, ok bool) {
	if len(args) == 0 || isHelpFlag(args[0]) {
		printIAMUsage()
		return cliConfig{mode: modeHelp}, len(args) > 0
	}

	planPath := ""
	statePath := ""
	outputFormat := "text"
	outputFile := ""
	split := false
	accountID := ""
	region := ""
	usagePath := ""
	pricesPath := cost.DefaultPricesPath()
	usedBy := ""
	compareRole := false
	policyOnly := "" // a flag given that shapes the policy --used-by doesn't print
	positionals := make([]string, 0, 1)

	rest := normalizeLongFlags(args)
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if strings.HasPrefix(arg, "--") && strings.Contains(arg, "=") {
			arg = arg[1:] // --output=json is -output=json
		}
		switch name, _, _ := strings.Cut(arg, "="); name {
		case "-split", "-account-id", "-region", "-usage", "-prices":
			policyOnly = "-" + name
		}
		switch {
		case arg == "-used-by":
			i++
			if i >= len(rest) {
				printIAMUsage()
				return cliConfig{}, false
			}
			usedBy, compareRole = rest[i], true

		case strings.HasPrefix(arg, "-used-by="):
			usedBy, compareRole = strings.TrimPrefix(arg, "-used-by="), true

		case arg == "-plan":
			i++
			if i >= len(rest) {
				printIAMUsage()
				return cliConfig{}, false
			}
			planPath = rest[i]

		case strings.HasPrefix(arg, "-plan="):
			planPath = strings.TrimPrefix(arg, "-plan=")

		case arg == "-state":
			i++
			if i >= len(rest) {
				printIAMUsage()
				return cliConfig{}, false
			}
			statePath = rest[i]

		case strings.HasPrefix(arg, "-state="):
			statePath = strings.TrimPrefix(arg, "-state=")

		case arg == "-output":
			i++
			if i >= len(rest) {
				printIAMUsage()
				return cliConfig{}, false
			}
			outputFormat = rest[i]

		case strings.HasPrefix(arg, "-output="):
			outputFormat = strings.TrimPrefix(arg, "-output=")

		case arg == "-o":
			i++
			if i >= len(rest) {
				printIAMUsage()
				return cliConfig{}, false
			}
			outputFile = rest[i]

		case strings.HasPrefix(arg, "-o="):
			outputFile = strings.TrimPrefix(arg, "-o=")

		case arg == "-split":
			split = true

		case arg == "-account-id":
			i++
			if i >= len(rest) {
				printIAMUsage()
				return cliConfig{}, false
			}
			accountID = rest[i]

		case strings.HasPrefix(arg, "-account-id="):
			accountID = strings.TrimPrefix(arg, "-account-id=")

		case arg == "-region":
			i++
			if i >= len(rest) {
				printIAMUsage()
				return cliConfig{}, false
			}
			region = rest[i]

		case strings.HasPrefix(arg, "-region="):
			region = strings.TrimPrefix(arg, "-region=")

		case arg == "-usage":
			i++
			if i >= len(rest) {
				printIAMUsage()
				return cliConfig{}, false
			}
			usagePath = rest[i]

		case strings.HasPrefix(arg, "-usage="):
			usagePath = strings.TrimPrefix(arg, "-usage=")

		case arg == "-prices":
			i++
			if i >= len(rest) {
				printIAMUsage()
				return cliConfig{}, false
			}
			pricesPath = rest[i]

		case strings.HasPrefix(arg, "-prices="):
			pricesPath = strings.TrimPrefix(arg, "-prices=")

		case strings.HasPrefix(arg, "-"):
			printError("unknown flag for 'iam': %s", arg)
			printIAMUsage()
			return cliConfig{}, false

		default:
			positionals = append(positionals, arg)
		}
	}

	if len(positionals) != 1 {
		printIAMUsage()
		return cliConfig{}, false
	}
	if outputFormat != "text" && outputFormat != "json" {
		printError("unknown --output format %q (valid: text, json)", outputFormat)
		return cliConfig{}, false
	}
	if compareRole && usedBy == "" {
		printError("--used-by needs a role's ARN")
		return cliConfig{}, false
	}
	if compareRole && policyOnly != "" {
		printError("%s shapes the generated policy, and --used-by prints a comparison of actions instead: use one or the other", policyOnly)
		return cliConfig{}, false
	}
	if split && (outputFormat != "json" || outputFile == "") {
		printError("--split needs --output json and -o <file>: it writes one file per managed policy")
		return cliConfig{}, false
	}

	return cliConfig{
		mode:            modeIAM,
		configPath:      positionals[0],
		iamPlanPath:     planPath,
		iamStatePath:    statePath,
		iamOutputFormat: outputFormat,
		iamOutputFile:   outputFile,
		iamSplit:        split,
		iamAccountID:    accountID,
		iamRegion:       region,
		iamUsedBy:       usedBy,
		usagePath:       usagePath,
		pricesPath:      pricesPath,
	}, true
}

// iamPolicyBuild is everything one `iam` run computes before rendering it:
// shared by runIAM and the MCP server's iam_policy tool.
type iamPolicyBuild struct {
	result        iam.Result
	doc           iam.Document
	scopeNotes    []iam.ScopeNote
	privesc       []iam.PrivescFinding
	scopableCount int
}

// buildIAMPolicy scans path (plus the optional plan/state overlays) and
// builds its least-privilege policy for the current license tier.
func buildIAMPolicy(path, planPath, statePath, accountID, region string) (iamPolicyBuild, error) {
	scan, err := scanIAMTarget(path, planPath, statePath)
	if err != nil {
		return iamPolicyBuild{}, err
	}

	result := iam.LookupInstances(scan.Instances)
	result.Unmapped = append(result.Unmapped, scan.Unmapped...)

	b := iamPolicyBuild{
		result:        result,
		privesc:       iam.DetectPrivesc(result),
		scopableCount: countScopableInstances(result),
	}

	// ARN scoping is the Roots upgrade: Free gets the same real Action list
	// with Resource:"*" and a one-line nudge; Roots narrows Resource to the
	// ARNs the deployment declares.
	if isPro() {
		b.doc, b.scopeNotes = edition.Current().IAM().Scope(result, iam.ARNOptions{
			AccountID: accountID,
			Region:    region,
		})
	} else {
		b.doc = iam.Build(result.Actions)
	}
	return b, nil
}

// runIAMUsedBy is `iam --used-by`: the comparison instead of the policy.
func runIAMUsedBy(cfg cliConfig, w io.Writer) error {
	comparer, ok := edition.Current().(edition.RoleComparer)
	if !ok {
		return i18n.Errorf("--used-by reads a role of your own AWS account, which is part of CloudCostTree Roots (official build): %s", edition.RootsURL)
	}
	scan, err := scanIAMTarget(cfg.configPath, cfg.iamPlanPath, cfg.iamStatePath)
	if err != nil {
		return err
	}
	needed := iam.LookupInstances(scan.Instances)
	needed.Unmapped = append(needed.Unmapped, scan.Unmapped...)
	if len(needed.Actions) == 0 {
		return i18n.Errorf("no AWS resource 'iam' knows was found in %q, so there is nothing to compare the role with", cfg.configPath)
	}
	report, err := comparer.CompareRole(needed, cfg.iamUsedBy)
	if err != nil {
		return err
	}

	var out bytes.Buffer
	if cfg.iamOutputFormat == "json" {
		enc := json.NewEncoder(&out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return i18n.Errorf("encoding the comparison: %w", err)
		}
	} else {
		report.RenderText(&out)
	}
	if cfg.iamOutputFile != "" {
		if err := os.WriteFile(cfg.iamOutputFile, out.Bytes(), 0o644); err != nil {
			return i18n.Errorf("writing the comparison: %w", err)
		}
		return nil
	}
	_, err = w.Write(out.Bytes())
	return err
}

func runIAM(cfg cliConfig) {
	if cfg.iamUsedBy != "" {
		if err := runIAMUsedBy(cfg, os.Stdout); err != nil {
			printError("%v", err)
			os.Exit(1)
		}
		return
	}
	b, err := buildIAMPolicy(cfg.configPath, cfg.iamPlanPath, cfg.iamStatePath, cfg.iamAccountID, cfg.iamRegion)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	result, doc, scopeNotes, privesc, scopableCount := b.result, b.doc, b.scopeNotes, b.privesc, b.scopableCount
	costReview := iamCostReview(cfg, result)

	if cfg.iamSplit {
		parts, err := iam.SplitPolicy(doc, iam.ManagedPolicyMaxChars)
		if err != nil {
			printError("splitting the policy: %v", err)
			os.Exit(1)
		}
		if len(parts) > 1 {
			paths, err := writeSplitPolicies(cfg.iamOutputFile, parts)
			if err != nil {
				printError("%v", err)
				os.Exit(1)
			}
			fmt.Fprintln(os.Stderr, i18n.T("The policy is %d characters, over IAM's %d for one managed policy: written as %d managed policies, granting exactly the same:",
				iam.PolicySize(doc), iam.ManagedPolicyMaxChars, len(parts)))
			for i, p := range paths {
				fmt.Fprintln(os.Stderr, "  "+i18n.T("%s (%d characters)", p, iam.PolicySize(parts[i])))
			}
			if len(parts) > iam.RoleManagedPoliciesDefault {
				fmt.Fprintln(os.Stderr, i18n.T("A role takes %d managed policies by default; the quota can be raised to 25.", iam.RoleManagedPoliciesDefault))
			}
			renderIAMJSONReviews(cfg, privesc, costReview, scopeNotes, scopableCount)
			iam.RenderSetupNotes(os.Stderr, iam.SetupNotes(result))
			return
		}
		fmt.Fprintln(os.Stderr, i18n.T("The policy fits in one managed policy (%d of %d characters): not split.", iam.PolicySize(doc), iam.ManagedPolicyMaxChars))
	}

	w := os.Stdout
	if cfg.iamOutputFile != "" {
		f, err := os.Create(cfg.iamOutputFile)
		if err != nil {
			printError("creating output file: %v", err)
			os.Exit(1)
		}
		defer f.Close()
		w = f
	}

	switch cfg.iamOutputFormat {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(doc); err != nil {
			printError("encoding policy JSON: %v", err)
			os.Exit(1)
		}
		if !cfg.iamSplit {
			iam.RenderSizeNote(os.Stderr, doc)
		}
		renderIAMJSONReviews(cfg, privesc, costReview, scopeNotes, scopableCount)
		iam.RenderSetupNotes(os.Stderr, iam.SetupNotes(result))
	default:
		iam.RenderText(w, result, cfg.configPath)
		iam.RenderPrivesc(w, privesc)
		iam.RenderCostReview(w, costReview)
		renderScopeStatus(w, scopeNotes, scopableCount)
		iam.RenderSetupNotes(w, iam.SetupNotes(result))
		iam.RenderSizeNote(w, doc)
	}
}

// renderIAMJSONReviews prints the reviews that accompany a --output json
// policy on stderr, and writes each one next to the -o file.
func renderIAMJSONReviews(cfg cliConfig, privesc []iam.PrivescFinding, costReview []iam.CostFinding, scopeNotes []iam.ScopeNote, scopableCount int) {
	// The policy document stays a clean, attachable IAM policy (a
	// "Warnings" key would fail `aws iam create-policy` validation), so
	// the privilege-escalation review goes to stderr — visible in the
	// terminal, capturable with `2>` — without corrupting whatever `-o`
	// / a pipe receives on stdout.
	iam.RenderPrivesc(os.Stderr, privesc)
	// When the policy went to a file, also drop the review in a sibling
	// file next to it (policy.json -> policy.privesc.txt): stderr isn't
	// persisted, and a consumer that only keeps the .json — the VS Code
	// extension's "Generate IAM Policy", a CI step — would otherwise
	// lose the disclosure entirely.
	if cfg.iamOutputFile != "" && len(privesc) > 0 {
		if p, err := writePrivescSidecar(cfg.iamOutputFile, privesc); err != nil {
			printError("writing privilege-escalation review: %v", err)
		} else {
			fmt.Fprintln(os.Stderr, i18n.T("privilege-escalation review (%d finding(s)) written to %s", len(privesc), p))
		}
	}
	iam.RenderCostReview(os.Stderr, costReview)
	if cfg.iamOutputFile != "" && len(costReview) > 0 {
		if p, err := writeCostReviewSidecar(cfg.iamOutputFile, costReview); err != nil {
			printError("writing the cost review: %v", err)
		} else {
			fmt.Fprintln(os.Stderr, i18n.T("cost review (%d finding(s)) written to %s", len(costReview), p))
		}
	}
	renderScopeStatus(os.Stderr, scopeNotes, scopableCount)
	if cfg.iamOutputFile != "" && len(scopeNotes) > 0 {
		if p, err := writeScopeNotesSidecar(cfg.iamOutputFile, scopeNotes); err != nil {
			printError("writing ARN-scoping notes: %v", err)
		} else {
			fmt.Fprintln(os.Stderr, i18n.T("ARN-scoping notes (%d) written to %s", len(scopeNotes), p))
		}
	}
}

// writeSplitPolicies writes each part next to policyPath with a -N suffix
// (deployer-policy.json -> deployer-policy-1.json, -2.json, ...).
func writeSplitPolicies(policyPath string, parts []iam.Document) ([]string, error) {
	ext := filepath.Ext(policyPath)
	base := strings.TrimSuffix(policyPath, ext)
	if ext == "" {
		ext = ".json"
	}
	paths := make([]string, 0, len(parts))
	for i, part := range parts {
		data, err := json.MarshalIndent(part, "", "  ")
		if err != nil {
			return nil, i18n.Errorf("encoding policy part %d: %w", i+1, err)
		}
		p := fmt.Sprintf("%s-%d%s", base, i+1, ext)
		if err := os.WriteFile(p, append(data, '\n'), 0o644); err != nil {
			return nil, i18n.Errorf("writing %s: %w", p, err)
		}
		paths = append(paths, p)
	}
	return paths, nil
}

// countScopableInstances is how many mapped instances have at least one
// declared, statically-resolvable identifier — the population ARN scoping
// could narrow — or -1 when the linked edition can't tell. Used only to
// decide whether the Free nudge is worth printing (no point nudging a stack
// of auto-named resources).
func countScopableInstances(result iam.Result) int {
	return edition.Current().IAM().Scopable(result)
}

// renderScopeStatus writes the Free-tier upgrade nudge, or the Roots-tier
// list of resources that couldn't be fully scoped, to w.
func renderScopeStatus(w io.Writer, notes []iam.ScopeNote, scopable int) {
	if !isPro() {
		if scopable > 0 {
			fmt.Fprintf(w, "\n%s\n", i18n.T("note: Resource is \"*\" on Free. Roots narrows it to the %d resource(s) this deployment declares — https://cloudcosttree.com/roots", scopable))
		}
		if scopable < 0 {
			fmt.Fprintf(w, "\n%s\n", i18n.T("note: Resource is \"*\" in this build. CloudCostTree Roots narrows it to the resources this deployment declares (official build) — %s", edition.RootsURL))
		}
		return
	}
	if len(notes) == 0 {
		return
	}
	fmt.Fprintln(w)
	for _, line := range textwidth.Wrap(i18n.T("ARN scoping notes — these resources didn't get a full, specific ARN (see "+
		"each reason; some are scoped to the resource TYPE only, some stay \"*\"):"), 73) {
		fmt.Fprintln(w, line)
	}
	for _, n := range notes {
		fmt.Fprintf(w, "  %s\n", i18n.Tr(n.Text))
	}
}

// writeScopeNotesSidecar writes the ARN-scoping notes to a file beside
// policyPath (deployer-policy.json -> deployer-policy.scope-notes.txt), so
// a consumer that keeps only the .json still sees why some Resource
// elements stayed "*". Returns the path written.
func writeScopeNotesSidecar(policyPath string, notes []iam.ScopeNote) (string, error) {
	sidecar := strings.TrimSuffix(policyPath, filepath.Ext(policyPath)) + ".scope-notes.txt"
	f, err := os.Create(sidecar)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fmt.Fprintf(f, "%s\n\n", i18n.T("ARN-scoping notes for the IAM policy in %s", filepath.Base(policyPath)))
	for _, line := range textwidth.Wrap(i18n.T("These resources didn't get a full, instance-specific ARN — an identifier "+
		"AWS only assigns on create, a computed value, or a resource type whose ARN "+
		"format isn't confirmed. Some are scoped to the resource TYPE only (still "+
		"narrower than \"*\"); for the exact ARN on an already-deployed resource, "+
		"generate from its terraform.tfstate or a Pulumi stack export instead of "+
		"source. Detail per resource:"), 74) {
		fmt.Fprintln(f, line)
	}
	for _, n := range notes {
		fmt.Fprintf(f, "  %s\n", i18n.Tr(n.Text))
	}
	return sidecar, nil
}

// writePrivescSidecar writes the privilege-escalation review to a file
// beside policyPath, swapping the extension for ".privesc.txt"
// (deployer-policy.json -> deployer-policy.privesc.txt). Returns the path
// written.
func writePrivescSidecar(policyPath string, findings []iam.PrivescFinding) (string, error) {
	sidecar := strings.TrimSuffix(policyPath, filepath.Ext(policyPath)) + ".privesc.txt"
	f, err := os.Create(sidecar)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fmt.Fprintln(f, i18n.T("Privilege-escalation review for the IAM policy in %s", filepath.Base(policyPath)))
	iam.RenderPrivesc(f, findings)
	return sidecar, nil
}

// scanIAMTarget dispatches configPath to the right scanner: a directory is
// always Terraform (statically scanned, optionally overlaid with a --plan),
// a file is sniffed by its distinctive top-level JSON key -- the same
// signals pkg/parser's own detectFormat uses for pricing, kept independent
// here rather than imported so pkg/iam has no dependency on pkg/parser
// internals (see pkg/iam's scanners' own doc comments on why they don't
// reuse pkg/parser's cost-focused converters).
func scanIAMTarget(path, planPath, statePath string) (iam.ScanResult, error) {
	info, statErr := os.Stat(path)
	if statErr != nil {
		return iam.ScanResult{}, i18n.Errorf("reading %q: %w", path, statErr)
	}

	// A single .tf file means "this file's parent directory is the root
	// module" -- same convention the rest of the CLI already documents
	// (see printTreeUsage's "Input Formats" note and printIAMUsage's own
	// Arguments section) and the VS Code extension relies on: it always hands over the
	// one currently-open file, never the directory containing it.
	isDir := info.IsDir()
	scanDir := path
	if !isDir && tfsource.IsSourceFile(path) {
		isDir = true
		scanDir = filepath.Dir(path)
	}

	if isDir {
		scan, err := iam.ScanTerraformHCL(scanDir)
		if err != nil {
			return iam.ScanResult{}, err
		}
		// --plan overlays first (real per-resource create/update/delete
		// actions), then --state (real, already-resolved attribute values
		// including a resolved arn) -- state wins on conflict since it's
		// strictly more informative about identity than a plan's "known
		// after apply" placeholder for a not-yet-created resource.
		if planPath != "" {
			planScan, err := iam.ScanTerraformPlan(planPath)
			if err != nil {
				return iam.ScanResult{}, err
			}
			scan.Instances = mergeOverlayInstances(scan.Instances, planScan.Instances)
		}
		if statePath != "" {
			stateScan, err := iam.ScanTerraformState(statePath)
			if err != nil {
				return iam.ScanResult{}, err
			}
			scan.Instances = overlayState(scan.Instances, stateScan.Instances, scan.Moves...)
		}
		return scan, nil
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		return iam.ScanResult{}, i18n.Errorf("reading %q: %w", path, readErr)
	}

	switch sniffIAMInputFormat(data) {
	case iamInputPulumi:
		return iam.ScanPulumi(path)
	case iamInputCloudFormation:
		return iam.ScanCloudFormation(path)
	case iamInputTerraformPlan:
		return iam.ScanTerraformPlan(path)
	case iamInputTerraformState:
		return iam.ScanTerraformState(path)
	default:
		if looksLikeCloudCostTreeFile(data) {
			return iam.ScanResult{}, i18n.Errorf("%q is a CloudCostTree cost file, not infrastructure code. 'iam' needs the IaC itself: %s", path, i18n.N(iamAcceptedInputs))
		}
		return iam.ScanResult{}, i18n.Errorf("%q isn't an input 'iam' can read. It accepts %s", path, i18n.N(iamAcceptedInputs))
	}
}

// iamAcceptedInputs lists what 'iam' can scan, for its "wrong input" errors.
const iamAcceptedInputs = "a Terraform/OpenTofu directory or .tf/.tofu file, a Terraform or OpenTofu plan or state (terraform/tofu show -json), a CloudFormation/CDK template (JSON or YAML), or a Pulumi stack export"

// looksLikeCloudCostTreeFile reports whether data is this tool's own cost
// YAML/JSON (top-level "provider" and lowercase "resources", like
// examples/yaml/aws-basic.yaml) — a cost description, which carries none of
// the IaC detail an IAM policy is derived from.
func looksLikeCloudCostTreeFile(data []byte) bool {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return false
	}
	_, hasProvider := doc["provider"]
	_, hasResources := doc["resources"]
	return hasProvider && hasResources
}

// mergeOverlayInstances overlays a scan with real per-instance identity
// (a `terraform show -json` plan's precise action + resolved attributes) on
// top of a static HCL scan: for a resource the overlay also describes (matched on
// type + logical name), the overlay's data wins; a resource only the HCL
// scan saw (e.g. a plan's no-op, or a resource the state export predates)
// is kept as-is; a resource only the overlay saw is appended. Same
// precedence as iamatic's own `analyze --plan`. A state goes through
// overlayState instead.
func mergeOverlayInstances(base, overlay []iam.ResourceInstance) []iam.ResourceInstance {
	// Several per key with count/for_each: each may need its own actions.
	overlayByKey := make(map[string][]iam.ResourceInstance, len(overlay))
	for _, p := range overlay {
		overlayByKey[instanceKey(p)] = append(overlayByKey[instanceKey(p)], p)
	}

	out := make([]iam.ResourceInstance, 0, len(base)+len(overlay))
	usedFromOverlay := make(map[string]bool, len(overlay))
	for _, h := range base {
		key := instanceKey(h)
		if p, ok := overlayByKey[key]; ok {
			if !usedFromOverlay[key] {
				out = append(out, p...)
			}
			usedFromOverlay[key] = true
			continue
		}
		out = append(out, h)
	}
	for _, p := range overlay {
		if !usedFromOverlay[instanceKey(p)] {
			out = append(out, p)
		}
	}
	return out
}

// overlayState puts a state's deployed instances over the code's or the
// plan's: a deployed one wins, since only the state knows its ARN, and one
// the next apply creates keeps its own, not a deployed namesake's.
func overlayState(base, state []iam.ResourceInstance, moves ...iam.Move) []iam.ResourceInstance {
	baseByKey := make(map[string][]int, len(base))
	planByAddress := make(map[string]int)   // by the address the state has
	codeByAddress := make(map[string][]int) // without instance keys
	partlyPlanned := make(map[string]bool)  // keys a plan has an address for
	seenData := make(map[string]bool)
	for i, b := range base {
		if b.DataSource {
			seenData[instanceKey(b)] = true
			continue
		}
		baseByKey[instanceKey(b)] = append(baseByKey[instanceKey(b)], i)
		switch {
		case len(b.Addresses) == 0:
		case b.Planned == nil:
			for _, a := range b.Addresses {
				codeByAddress[a] = append(codeByAddress[a], i)
			}
		default:
			partlyPlanned[instanceKey(b)] = true
			// A moved resource is in the state at its previous address,
			// which a new one may be taking over.
			before := b.Addresses[len(b.Addresses)-1]
			if _, taken := planByAddress[before]; !taken || len(b.Addresses) > 1 {
				planByAddress[before] = i
			}
		}
	}
	matches := make([][]int, len(state))
	sameRoot := false                           // some address is in both, so all can be compared
	deployedAt := make(map[int]map[string]bool) // code addresses found in the state
	for i, s := range state {
		if s.DataSource || len(s.Addresses) == 0 {
			continue
		}
		address := s.Addresses[0]
		if b, ok := planByAddress[address]; ok {
			matches[i] = []int{b}
		} else {
			code := iam.CodeAddress(iam.MovedAddress(address, moves))
			for _, b := range codeByAddress[code] {
				matches[i] = append(matches[i], b)
				if deployedAt[b] == nil {
					deployedAt[b] = make(map[string]bool)
				}
				deployedAt[b][code] = true
			}
		}
		sameRoot = sameRoot || len(matches[i]) > 0
	}

	byBase := make(map[int][]iam.ResourceInstance)
	replaces := make(map[int]bool)
	var alone []iam.ResourceInstance
	for i, s := range state {
		if s.DataSource {
			if !seenData[instanceKey(s)] {
				seenData[instanceKey(s)] = true
				alone = append(alone, s)
			}
			continue
		}
		found := matches[i]
		if len(found) == 0 {
			// Without addresses, or when the scanned directory isn't the
			// state's root, go by type and name.
			for _, b := range baseByKey[instanceKey(s)] {
				if len(base[b].Addresses) == 0 || len(s.Addresses) == 0 || (!sameRoot && base[b].Planned == nil) {
					found = append(found, b)
				}
			}
		}
		if len(found) == 0 {
			if partlyPlanned[instanceKey(s)] && len(s.Addresses) > 0 {
				s.Action = iam.ActionRead // the plan changes others of the block, not this one
			}
			alone = append(alone, s)
			continue
		}
		sources := make([]iam.ResourceInstance, 0, len(found))
		for _, b := range found {
			sources = append(sources, base[b])
		}
		s = linkSources(s, sources)
		if len(found) == 1 && createsAnew(base[found[0]]) {
			// The state's ARN is the old one's: it's only deleted.
			s.Action = iam.ActionDelete
			replaces[found[0]] = true
		}
		byBase[found[0]] = append(byBase[found[0]], s)
		for _, b := range found[1:] {
			if _, ok := byBase[b]; !ok {
				byBase[b] = nil
			}
		}
	}

	out := make([]iam.ResourceInstance, 0, len(base)+len(state))
	for i, b := range base {
		deployed, ok := byBase[i]
		out = append(out, deployed...)
		if replaces[i] {
			b.Action = iam.ActionCreate
		}
		// A module called twice is scanned once: one call may be new.
		partly := deployedAt[i] != nil && len(deployedAt[i]) < len(b.Addresses)
		if !ok || replaces[i] || partly {
			out = append(out, b)
		}
	}
	return append(out, alone...)
}

// createsAnew reports whether a plan replaces the resource, or creates it
// although the state has one: either way the new one gets an ARN of its own.
func createsAnew(planned iam.ResourceInstance) bool {
	if planned.Planned == nil {
		return false
	}
	return planned.Action == iam.ActionCreate ||
		(planned.Action == iam.ActionAll && planned.Changed != nil && len(planned.Changed) == 0)
}

// linkSources links a state instance to the code's (or the plan's) versions
// of it, and counts what they declare as declared: the policy is for the
// next apply, which may add a setting the deployed resource doesn't have yet.
func linkSources(s iam.ResourceInstance, sources []iam.ResourceInstance) iam.ResourceInstance {
	s.Sources = sources
	for _, c := range sources {
		s.Declared = unionDeclared(s.Declared, c.Declared)
	}
	keepPlannedChange(&s)
	return s
}

// keepPlannedChange gives a state instance the action and the changes a plan
// found for it (--plan and --state together): the state only adds its ARN.
// Without a plan for every source there's nothing to carry.
func keepPlannedChange(s *iam.ResourceInstance) {
	if len(s.Sources) == 0 {
		return
	}
	planned, prior, changed := map[string]bool{}, map[string]bool{}, map[string]bool{}
	action := s.Sources[0].Action
	for _, c := range s.Sources {
		if c.Planned == nil {
			return
		}
		if c.Action != action {
			action = iam.ActionAll
		}
		planned = unionDeclared(planned, c.Planned)
		prior = unionDeclared(prior, c.Prior)
		if c.Changed == nil && (c.Action == iam.ActionCreate || c.Action == iam.ActionDelete) {
			continue // changes nothing in place
		}
		if changed != nil && c.Changed != nil {
			changed = unionDeclared(changed, c.Changed)
		} else {
			changed = nil
		}
	}
	s.Action, s.Planned, s.Prior, s.Changed = action, planned, prior, changed
}

// unionDeclared joins a state's Declared set and the code's. Code this scan
// can't read (nil, a .tf.json file) leaves the state's set as it is.
func unionDeclared(a, b map[string]bool) map[string]bool {
	if a == nil || b == nil {
		return a
	}
	union := make(map[string]bool, len(a)+len(b))
	for _, m := range []map[string]bool{a, b} {
		for k := range m {
			union[k] = true
		}
	}
	return union
}

// instanceKey identifies a scanned instance across scans; a `data` block is
// kept apart from the managed resource of the same type and name.
func instanceKey(i iam.ResourceInstance) string {
	if i.DataSource {
		return "data." + i.Type + "." + i.Name
	}
	return i.Type + "." + i.Name
}

type iamInputFormat int

const (
	iamInputUnknown iamInputFormat = iota
	iamInputCloudFormation
	iamInputPulumi
	iamInputTerraformPlan
	iamInputTerraformState
)

func sniffIAMInputFormat(data []byte) iamInputFormat {
	var probe struct {
		Resources       json.RawMessage `json:"Resources"` // capital R: CloudFormation
		Deployment      json.RawMessage `json:"deployment"`
		ResourceChanges json.RawMessage `json:"resource_changes"` // a plan
		StateResources  json.RawMessage `json:"resources"`        // lowercase r: raw terraform.tfstate
		Values          json.RawMessage `json:"values"`           // `terraform show -json`, no plan arg: current state
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		if cfnyaml.Is(data) {
			return iamInputCloudFormation
		}
		return iamInputUnknown
	}
	switch {
	case probe.Deployment != nil:
		return iamInputPulumi
	case probe.Resources != nil:
		return iamInputCloudFormation
	case probe.ResourceChanges != nil:
		// Checked before StateResources/Values: a `terraform show -json`
		// PLAN also carries a top-level "values" (prior/planned state) —
		// resource_changes is what makes it a plan, not a bare state.
		return iamInputTerraformPlan
	case probe.StateResources != nil, probe.Values != nil:
		return iamInputTerraformState
	default:
		return iamInputUnknown
	}
}
