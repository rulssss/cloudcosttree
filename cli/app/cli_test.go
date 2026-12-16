package app

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Regression coverage for a bug where validateConfigPath rejected any
// directory that wasn't a Terragrunt root — including the ordinary layout
// of a plain Terraform root module split across main.tf/variables.tf/...,
// even though loadTerraformInfrastructure already runs "terraform plan"
// against the whole containing directory regardless of which single file
// within it you point at. See pkg/parser.LooksLikePlainTerraformDir.

func TestValidateConfigPathAcceptsPlainTerraformDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`provider "aws" {}`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "variables.tf"), []byte(`variable "x" {}`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := validateConfigPath(dir); err != nil {
		t.Errorf("validateConfigPath(%q) = %v, want nil (a plain multi-file Terraform root)", dir, err)
	}
}

func TestValidateConfigPathRejectsDirectoryWithNoTerraformOrTerragrunt(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("not infra"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := validateConfigPath(dir); err == nil {
		t.Errorf("validateConfigPath(%q) = nil, want an error (no .tf files, no terragrunt.hcl)", dir)
	}
}

func TestValidateConfigPathAcceptsSingleTerraformFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.tf")
	if err := os.WriteFile(path, []byte(`provider "aws" {}`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := validateConfigPath(path); err != nil {
		t.Errorf("validateConfigPath(%q) = %v, want nil", path, err)
	}
}

func TestValidateConfigPathRejectsMissingFile(t *testing.T) {
	err := validateConfigPath(filepath.Join(t.TempDir(), "nonexistent.tf"))
	if err == nil {
		t.Error("validateConfigPath on a missing path = nil, want an error")
	}
}

// writeAtmosRootFixture writes just enough of an Atmos root (an atmos.yaml
// at dir's top level) for parser.LooksLikeAtmosRoot to recognize it —
// validateConfigPath's Atmos branch only needs to be reached, so no
// stacks/components content is required for these gate-focused tests.
func writeAtmosRootFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "atmos.yaml"), []byte("base_path: \".\"\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return dir
}

func TestValidateConfigPathAtmosProAllowed(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, true)

	dir := writeAtmosRootFixture(t)
	if err := validateConfigPath(dir); err != nil {
		t.Errorf("validateConfigPath(%q) = %v, want nil under Roots", dir, err)
	}
}

// TestAtmosProEndToEndCostEstimate is the fullest available real-pipeline
// check for the Atmos feature: with a Roots license installed (the gate
// unlocked, exactly as a real paying user would experience it),
// examples/atmos/basic/ is loaded through the exact same parser.
// LoadInfrastructure + loadAndEstimate path "cloudcosttree examples/atmos/basic"
// runs in production, and the resulting cost breakdown is asserted to
// actually contain real dollar figures grouped under the expected stack
// headings. A separately-built binary can't be driven through this same
// path in this test environment (Roots requires a real signed license cert,
// and the production signing key isn't available here — see
// gates_test.go's withTempHome/setLicenseTier seam, which every
// other Roots gate test in this file already relies on for the same reason);
// this in-process test exercises the identical, unmodified production code
// instead.
func TestAtmosProEndToEndCostEstimate(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, true)

	fixture := filepath.Join("..", "..", "examples", "atmos", "basic")
	if err := validateConfigPath(fixture); err != nil {
		t.Fatalf("validateConfigPath(%s) under Roots = %v, want nil", fixture, err)
	}

	infra, breakdown, err := loadAndEstimate(fixture, "../../data/prices.json", "", "", "", nil)
	if err != nil {
		t.Fatalf("loadAndEstimate(%s): %v", fixture, err)
	}
	if breakdown.Monthly <= 0 {
		t.Errorf("breakdown.Monthly = %v, want > 0 (dev/staging/prod webapp+storage should all price out)", breakdown.Monthly)
	}

	stackPaths := map[string]bool{}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for _, r := range rs {
			stackPaths[r.StackPath] = true
			walk(r.Children)
		}
	}
	walk(infra.Resources)
	for _, want := range []string{"dev/webapp", "dev/storage", "staging/webapp", "staging/storage", "prod/webapp", "prod/storage"} {
		if !stackPaths[want] {
			t.Errorf("missing expected StackPath %q (got: %v)", want, stackPaths)
		}
	}
}

// TestAtmosProEndToEndCostEstimate_AdvancedFixture is the same real-pipeline
// check as TestAtmosProEndToEndCostEstimate above, but against
// examples/atmos/advanced/ — 7 components x 4 stacks (28 stack/
// component pairs) spanning 12 distinct billable AWS resource types, with a
// real multi-level catalog+mixin import hierarchy. This is the "not just a
// mini infra" check: it confirms the full parse+price pipeline scales to a
// realistically-sized multi-region Atmos repo, not just a 2-component toy.
func TestAtmosProEndToEndCostEstimate_AdvancedFixture(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, true)

	fixture := filepath.Join("..", "..", "examples", "atmos", "advanced")
	if err := validateConfigPath(fixture); err != nil {
		t.Fatalf("validateConfigPath(%s) under Roots = %v, want nil", fixture, err)
	}

	infra, breakdown, err := loadAndEstimate(fixture, "../../data/prices.json", "", "", "", nil)
	if err != nil {
		t.Fatalf("loadAndEstimate(%s): %v", fixture, err)
	}
	if breakdown.Monthly <= 0 {
		t.Errorf("breakdown.Monthly = %v, want > 0 (28 stack/component pairs across 12 resource types should all price out)", breakdown.Monthly)
	}

	stackPaths := map[string]bool{}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for _, r := range rs {
			stackPaths[r.StackPath] = true
			walk(r.Children)
		}
	}
	walk(infra.Resources)

	stacks := []string{"dev", "staging", "prod-us-east-1", "prod-eu-west-1"}
	components := []string{"web", "database", "cache", "storage", "api", "messaging", "edge"}
	for _, stack := range stacks {
		for _, component := range components {
			want := stack + "/" + component
			if !stackPaths[want] {
				t.Errorf("missing expected StackPath %q", want)
			}
		}
	}
	if t.Failed() {
		t.Logf("got stack paths: %v", stackPaths)
	}
}

func TestValidateConfigPathRejectsDirectoryMentionsAtmos(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("not infra"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	err := validateConfigPath(dir)
	if err == nil {
		t.Fatal("validateConfigPath(dir) = nil, want an error (no .tf/terragrunt.hcl/atmos.yaml)")
	}
	if !strings.Contains(err.Error(), "atmos.yaml") {
		t.Errorf("error = %q, want it to mention atmos.yaml in the rejected-format enumeration", err.Error())
	}
}

func TestParseTreeCLIDryParseFlag(t *testing.T) {
	cfg, ok := parseTreeCLI([]string{"-dry-parse", "infra.tf"})
	if !ok {
		t.Fatal("parseTreeCLI returned ok=false")
	}
	if !cfg.dryParse {
		t.Error("cfg.dryParse = false, want true")
	}
	if cfg.mode != modeTree || cfg.configPath != "infra.tf" {
		t.Errorf("cfg = %+v, want mode=tree configPath=infra.tf", cfg)
	}
}

func TestParseTreeCLIWithoutDryParseFlag(t *testing.T) {
	cfg, ok := parseTreeCLI([]string{"infra.tf"})
	if !ok {
		t.Fatal("parseTreeCLI returned ok=false")
	}
	if cfg.dryParse {
		t.Error("cfg.dryParse = true, want false (flag not passed)")
	}
}

func TestParseTreeCLIMaxMonthlyCostFlag(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want float64
		set  bool
	}{
		{"space form", []string{"-max-monthly-cost", "500", "infra.tf"}, 500, true},
		{"equals form", []string{"--max-monthly-cost=250.5", "infra.tf"}, 250.5, true},
		{"absent", []string{"infra.tf"}, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, ok := parseTreeCLI(tc.args)
			if !ok {
				t.Fatal("parseTreeCLI returned ok=false")
			}
			if cfg.maxMonthlyCostSet != tc.set {
				t.Errorf("maxMonthlyCostSet = %v, want %v", cfg.maxMonthlyCostSet, tc.set)
			}
			if tc.set && cfg.maxMonthlyCost != tc.want {
				t.Errorf("maxMonthlyCost = %v, want %v", cfg.maxMonthlyCost, tc.want)
			}
		})
	}
}

func TestParseTreeCLIMaxMonthlyCostInvalidValue(t *testing.T) {
	if _, ok := parseTreeCLI([]string{"-max-monthly-cost", "not-a-number", "infra.tf"}); ok {
		t.Error("parseTreeCLI returned ok=true for an invalid --max-monthly-cost value, want false")
	}
	if _, ok := parseTreeCLI([]string{"-max-monthly-cost", "-5", "infra.tf"}); ok {
		t.Error("parseTreeCLI returned ok=true for a negative --max-monthly-cost value, want false")
	}
}

func TestParseAnalyzeCLIMaxMonthlyCostFlag(t *testing.T) {
	cfg, ok := parseAnalyzeCLI([]string{"-max-monthly-cost", "1000", "infra.tf"})
	if !ok {
		t.Fatal("parseAnalyzeCLI returned ok=false")
	}
	if !cfg.maxMonthlyCostSet || cfg.maxMonthlyCost != 1000 {
		t.Errorf("maxMonthlyCost/Set = %v/%v, want 1000/true", cfg.maxMonthlyCost, cfg.maxMonthlyCostSet)
	}
}

func TestParseAnalyzeCLIReconcileFlags(t *testing.T) {
	cfg, ok := parseAnalyzeCLI([]string{"-reconcile", "--reconcile-days", "30", "--cost-allocation-tag", "Environment", "infra.tf"})
	if !ok {
		t.Fatal("parseAnalyzeCLI returned ok=false")
	}
	if !cfg.reconcile || cfg.reconcileDays != 30 || cfg.reconcileTag != "Environment" {
		t.Errorf("reconcile/days/tag = %v/%d/%q, want true/30/Environment", cfg.reconcile, cfg.reconcileDays, cfg.reconcileTag)
	}

	// --reconcile-days / --cost-allocation-tag imply --reconcile.
	cfg, ok = parseAnalyzeCLI([]string{"-cost-allocation-tag=Team", "infra.tf"})
	if !ok || !cfg.reconcile || cfg.reconcileTag != "Team" {
		t.Errorf("bare -cost-allocation-tag=Team: reconcile=%v tag=%q", cfg.reconcile, cfg.reconcileTag)
	}

	if _, ok := parseAnalyzeCLI([]string{"--reconcile-days", "0", "infra.tf"}); ok {
		t.Error("--reconcile-days 0 should be rejected")
	}
	if _, ok := parseAnalyzeCLI([]string{"--reconcile-days", "nope", "infra.tf"}); ok {
		t.Error("--reconcile-days nope should be rejected")
	}
}

func TestParseDiffCLIReconcileFlags(t *testing.T) {
	cfg, ok := parseDiffCLI([]string{"-reconcile", "--reconcile-days=7", "baseline.tf", "current.tf"})
	if !ok {
		t.Fatal("parseDiffCLI returned ok=false")
	}
	if !cfg.reconcile || cfg.reconcileDays != 7 {
		t.Errorf("diff reconcile/days = %v/%d, want true/7", cfg.reconcile, cfg.reconcileDays)
	}
}

func TestParseDiffCLIMaxMonthlyCostFlag(t *testing.T) {
	cfg, ok := parseDiffCLI([]string{"--max-monthly-cost", "42", "baseline.tf", "current.tf"})
	if !ok {
		t.Fatal("parseDiffCLI returned ok=false")
	}
	if !cfg.maxMonthlyCostSet || cfg.maxMonthlyCost != 42 {
		t.Errorf("maxMonthlyCost/Set = %v/%v, want 42/true", cfg.maxMonthlyCost, cfg.maxMonthlyCostSet)
	}
}

// TestParseDiffCLIWithUsageFlags covers the flags that used to fall through
// to parseDiffCLI's "unknown flag" case (-with-usage, -stack-name,
// -accounts): runDiff needs cfg.withUsage/stackName/accountsPath actually
// populated to thread withUsagePreEstimateHooks into both its
// loadAndEstimate calls, the same way parseAnalyzeCLI already does for
// "analyze".
func TestParseDiffCLIWithUsageFlags(t *testing.T) {
	cfg, ok := parseDiffCLI([]string{"-with-usage", "-stack-name", "my-stack", "-accounts", "accounts.yaml", "baseline.tf", "current.tf"})
	if !ok {
		t.Fatal("parseDiffCLI returned ok=false")
	}
	if !cfg.withUsage {
		t.Error("withUsage = false, want true")
	}
	if cfg.stackName != "my-stack" {
		t.Errorf("stackName = %q, want %q", cfg.stackName, "my-stack")
	}
	if cfg.accountsPath != "accounts.yaml" {
		t.Errorf("accountsPath = %q, want %q", cfg.accountsPath, "accounts.yaml")
	}
}

// TestParseDiffCLIWithUsageFlagsBaselineForm covers the same flags on the
// -baseline form of "diff" (single positional + -baseline, rather than two
// positionals) — a separate cliConfig{} literal in parseDiffCLI that's easy
// to update on one branch and miss on the other.
func TestParseDiffCLIWithUsageFlagsBaselineForm(t *testing.T) {
	cfg, ok := parseDiffCLI([]string{"-baseline", "baseline.tf", "-with-usage", "-stack-name", "my-stack", "-accounts", "accounts.yaml", "current.tf"})
	if !ok {
		t.Fatal("parseDiffCLI returned ok=false")
	}
	if !cfg.withUsage {
		t.Error("withUsage = false, want true")
	}
	if cfg.stackName != "my-stack" {
		t.Errorf("stackName = %q, want %q", cfg.stackName, "my-stack")
	}
	if cfg.accountsPath != "accounts.yaml" {
		t.Errorf("accountsPath = %q, want %q", cfg.accountsPath, "accounts.yaml")
	}
}

// captureStdout runs fn with os.Stdout redirected to a pipe and returns
// everything written to it.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	fn()

	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("io.ReadAll: %v", err)
	}
	return string(out)
}

func TestParseListInstanceTypesCLIDefaultsPricesPath(t *testing.T) {
	cfg, ok := parseListInstanceTypesCLI(nil)
	if !ok {
		t.Fatal("parseListInstanceTypesCLI returned ok=false")
	}
	if cfg.mode != modeListInstanceTypes {
		t.Errorf("mode = %q, want %q", cfg.mode, modeListInstanceTypes)
	}
	if cfg.pricesPath == "" {
		t.Error("pricesPath = \"\", want cost.DefaultPricesPath()'s resolved default")
	}
	if cfg.listRegion != "" {
		t.Errorf("listRegion = %q, want empty (not passed)", cfg.listRegion)
	}
}

func TestParseListInstanceTypesCLIPricesAndRegionFlags(t *testing.T) {
	cfg, ok := parseListInstanceTypesCLI([]string{"-prices", "custom-prices.json", "-region", "eu-west-1"})
	if !ok {
		t.Fatal("parseListInstanceTypesCLI returned ok=false")
	}
	if cfg.pricesPath != "custom-prices.json" {
		t.Errorf("pricesPath = %q, want custom-prices.json", cfg.pricesPath)
	}
	if cfg.listRegion != "eu-west-1" {
		t.Errorf("listRegion = %q, want eu-west-1", cfg.listRegion)
	}
}

func TestParseListInstanceTypesCLIEqualsSyntax(t *testing.T) {
	cfg, ok := parseListInstanceTypesCLI([]string{"-prices=custom-prices.json", "-region=eu-west-1"})
	if !ok {
		t.Fatal("parseListInstanceTypesCLI returned ok=false")
	}
	if cfg.pricesPath != "custom-prices.json" || cfg.listRegion != "eu-west-1" {
		t.Errorf("cfg = %+v, want pricesPath=custom-prices.json listRegion=eu-west-1", cfg)
	}
}

// TestRunListInstanceTypesDumpsEveryCatalogKeySorted is the end-to-end
// check: against a small fixture catalog, runListInstanceTypes' JSON output
// must contain every ec2_hourly/rds_instance_hourly key actually present in
// that region's price set, sorted — not just a curated seed list (see
// pkg/pricing.DefaultEC2InstanceTypes, which this command deliberately does
// not read from).
func TestRunListInstanceTypesDumpsEveryCatalogKeySorted(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.large": 0.096, "t3.micro": 0.0104, "c5.xlarge": 0.17},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.3},
      "resource_hourly": {"nat_gateway": 0.045},
      "rds_instance_hourly": {"db.r6g.large": 0.226, "db.t3.micro": 0.017}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture catalog: %v", err)
	}

	out := captureStdout(t, func() {
		runListInstanceTypes(cliConfig{pricesPath: path})
	})

	var got listInstanceTypesOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json.Unmarshal(%q): %v", out, err)
	}
	wantEC2 := []string{"c5.xlarge", "m5.large", "t3.micro"}
	if !reflect.DeepEqual(got.EC2InstanceTypes, wantEC2) {
		t.Errorf("EC2InstanceTypes = %v, want %v (sorted, every key present)", got.EC2InstanceTypes, wantEC2)
	}
	wantRDS := []string{"db.r6g.large", "db.t3.micro"}
	if !reflect.DeepEqual(got.RDSInstanceClasses, wantRDS) {
		t.Errorf("RDSInstanceClasses = %v, want %v (sorted, every key present)", got.RDSInstanceClasses, wantRDS)
	}
}

// TestParseCLISubcommandHelpFlagsShowTheirOwnUsage is a regression test: a
// bug (fixed alongside this test) had parseCLI's top-level hasHelpFlag
// check — which scans the WHOLE argument list, not just os.Args[1] — win
// before "policy"/"ci"/"history"/"license"/"usage" ever got a chance to
// dispatch, so e.g. "cloudcosttree ci --help" printed the generic
// top-level help instead of printCIUsage's richer, subcommand-specific
// text (whose own "-h"/"--help" case was unreachable dead code as a
// result). Covers all five subcommands with their own dedicated help.
func TestParseCLISubcommandHelpFlagsShowTheirOwnUsage(t *testing.T) {
	origArgs := os.Args
	defer func() { os.Args = origArgs }()

	cases := []struct {
		subcommand string
		wantSubstr string
	}{
		{"ci", "purpose-built commands for pipelines"},
		{"history", "save cost analysis results over time"},
		{"usage", "declare real expected monthly traffic"},
		{"demo", "run a small, bundled example infrastructure"},
		// The four "core" commands got their own Docker-style help pages too
		// (printTreeUsage/printAnalyzeUsage/printDiffUsage/
		// printUpdatePricesUsage) — before that they all fell through to the
		// generic top-level printUsage.
		{"analyze", "what-if simulation, FinOps recommendations"},
		{"diff", "compare the cost of two infrastructure states"},
		{"update-prices", "refresh the AWS price catalog"},
	}

	for _, tc := range cases {
		t.Run(tc.subcommand, func(t *testing.T) {
			os.Args = []string{"cloudcosttree", tc.subcommand, "--help"}
			out := captureStdout(t, func() { parseCLI() })
			if !strings.Contains(out, tc.wantSubstr) {
				t.Errorf("%q --help output = %q, want it to contain %q (the subcommand's own help, not the generic top-level one)", tc.subcommand, out, tc.wantSubstr)
			}
		})
	}

	// "policy"/"license"/"guard"/"org" come from the linked edition: their
	// --help must reach the edition's own parser too (their real help text
	// is tested with the edition that provides it).
	for _, name := range []string{"policy", "license", "guard", "org"} {
		t.Run(name, func(t *testing.T) {
			prev := edition.Swap(helpEdition{Edition: edition.Current()})
			defer edition.Swap(prev)
			os.Args = []string{"cloudcosttree", name, "--help"}
			var cfg cliConfig
			var ok bool
			out := captureStdout(t, func() { cfg, ok = parseCLI() })
			if want := name + " help from the edition"; !strings.Contains(out, want) || !ok || cfg.mode != modeHelp {
				t.Errorf("%q --help: output = %q, ok = %v, mode = %q; want %q, ok, modeHelp", name, out, ok, cfg.mode, want)
			}
		})
	}

	// The bare `cloudcosttree <file> --help` form gets printTreeUsage, not
	// the top-level overview.
	t.Run("bare tree form", func(t *testing.T) {
		os.Args = []string{"cloudcosttree", "examples/yaml/aws-basic.yaml", "--help"}
		out := captureStdout(t, func() { parseCLI() })
		if !strings.Contains(out, "a hierarchical cost estimate for one infrastructure file") {
			t.Errorf("bare-form --help output = %q, want printTreeUsage's text", out)
		}
	})

	// `cloudcosttree help <command>` is an alias for `<command> --help`.
	t.Run("help alias", func(t *testing.T) {
		os.Args = []string{"cloudcosttree", "help", "analyze"}
		out := captureStdout(t, func() { parseCLI() })
		if !strings.Contains(out, "what-if simulation, FinOps recommendations") {
			t.Errorf("`help analyze` output = %q, want analyze's own help", out)
		}
	})
}

// TestPrintUsageIsTheShortOverview guards the top-level help against
// regressing back into the ~580-line monolith it used to be: it must list
// every command by name and must NOT carry the per-command reference
// sections that now live in printAnalyzeUsage/printTreeUsage.
func TestPrintUsageIsTheShortOverview(t *testing.T) {
	out := captureStdout(t, func() { printUsage() })

	for _, cmd := range []string{
		"analyze", "diff", "demo", "update-prices", "policy",
		"usage", "ci", "history", "license", "guard", "org", "iam",
	} {
		if !strings.Contains(out, cmd) {
			t.Errorf("top-level help does not mention the %q command", cmd)
		}
	}
	if !strings.Contains(out, "Run 'cloudcosttree COMMAND --help'") {
		t.Error("top-level help is missing the Docker-style footer line")
	}
	for _, leaked := range []string{"What-If Flags by Resource Type", "Terragrunt Notes", "Atmos Notes"} {
		if strings.Contains(out, leaked) {
			t.Errorf("top-level help still contains the per-command section %q — it belongs in a command's own --help now", leaked)
		}
	}
}

// TestAnalyzeHelpDocumentsEveryWhatIfFlag makes sure no accepted what-if
// flag is missing from `analyze --help` — the gap this refactor found and
// fixed was --lambda-architecture (accepted since it was added to
// whatIfValueFlags, never documented).
func TestAnalyzeHelpDocumentsEveryWhatIfFlag(t *testing.T) {
	out := captureStdout(t, printAnalyzeUsage)
	for flag := range whatIfValueFlags {
		if !strings.Contains(out, "--"+flag) {
			t.Errorf("analyze --help does not document the accepted what-if flag --%s", flag)
		}
	}
	for flag := range whatIfBooleanFlags {
		if !strings.Contains(out, "--"+flag) {
			t.Errorf("analyze --help does not document the accepted what-if flag --%s", flag)
		}
	}
}

// TestParseAnalyzeCLIBooleanWhatIfFlagRejectsEqualsSyntaxWithClearMessage
// covers multi-az/no-multi-az's own error path when given "=value" syntax
// every OTHER what-if flag on this CLI supports. Before this, it fell
// through to the generic printUsage() with no flag-specific message —
// still an error, but a confusing dead end instead of pointing at the
// actual fix.
func TestParseAnalyzeCLIBooleanWhatIfFlagRejectsEqualsSyntaxWithClearMessage(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"multi-az=value", []string{"-t", "db", "--multi-az=true", "infra.tf"}},
		{"no-multi-az=value", []string{"-t", "db", "--no-multi-az=false", "infra.tf"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := captureStderr(t, func() {
				if _, ok := parseAnalyzeCLI(tc.args); ok {
					t.Error("parseAnalyzeCLI returned ok=true, want false for a boolean flag given '=value' syntax")
				}
			})
			if !strings.Contains(out, "takes no value") {
				t.Errorf("stderr = %q, want a specific message explaining the flag takes no value", out)
			}
		})
	}
}

func TestParseAnalyzeCLIMultiAZBareFlagStillWorks(t *testing.T) {
	cfg, ok := parseAnalyzeCLI([]string{"-t", "db", "--multi-az", "infra.tf"})
	if !ok {
		t.Fatal("parseAnalyzeCLI returned ok=false")
	}
	if cfg.whatIfFlags["multi-az"] != "true" {
		t.Errorf("whatIfFlags[multi-az] = %q, want %q", cfg.whatIfFlags["multi-az"], "true")
	}
}

func TestErrorLines_SingleLineWrapsAsBefore(t *testing.T) {
	msg := strings.Repeat("word ", 30)
	got := errorLines(msg, 40)
	want := wrapWithHangingIndent("Error: ", msg, 40)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("single-line message must wrap exactly as before\ngot:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestErrorLines_KeepsLineBreaksAndListIndent(t *testing.T) {
	msg := "headline.\n\n  data.aws_ami.ubuntu  main.tf:7\n    looks up an AMI ID\n\nTo fix it:\n  1. Replace the references to these data blocks with hardcoded values, then remove them."
	got := errorLines(msg, 50)
	joined := strings.Join(got, "\n")
	for _, want := range []string{
		"Error: headline.",
		"\n\n",
		"\n         data.aws_ami.ubuntu main.tf:7",
		"\n           looks up an AMI ID",
		"\n       To fix it:",
		"\n         1. Replace",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	// The wrapped continuation of item "1." lines up under its text, not
	// under the "1." marker.
	for i, line := range got {
		if strings.Contains(line, "1. Replace") && i+1 < len(got) {
			if !strings.HasPrefix(got[i+1], strings.Repeat(" ", 12)) || strings.HasPrefix(got[i+1], strings.Repeat(" ", 13)) {
				t.Errorf("list continuation %q should be indented 12 spaces", got[i+1])
			}
		}
	}
	for _, line := range got {
		if len([]rune(line)) > 50 {
			t.Errorf("line exceeds width: %q", line)
		}
	}
}

// helpEdition provides every edition command as one that only prints
// "<name> help from the edition" for --help.
type helpEdition struct{ edition.Edition }

func (helpEdition) Command(name string) (edition.Command, bool) { return helpCommand(name), true }

type helpCommand string

func (c helpCommand) Parse(args []string) (func() int, bool) {
	if len(args) > 0 && isHelpFlag(args[0]) {
		fmt.Println(string(c) + " help from the edition")
		return nil, true
	}
	return nil, false
}

// TestAtmosFreeEndToEndCostEstimate: Atmos roots are free. With no paid
// edition active, examples/atmos/basic/ passes validateConfigPath and prices
// out through the same pipeline "cloudcosttree examples/atmos/basic" runs.
func TestAtmosFreeEndToEndCostEstimate(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, false)

	fixture := filepath.Join("..", "..", "examples", "atmos", "basic")
	if err := validateConfigPath(fixture); err != nil {
		t.Fatalf("validateConfigPath(%s) without Roots = %v, want nil (Atmos is free)", fixture, err)
	}
	infra, breakdown, err := loadAndEstimate(fixture, "../../data/prices.json", "", "", "", nil)
	if err != nil {
		t.Fatalf("loadAndEstimate(%s): %v", fixture, err)
	}
	if breakdown.Monthly <= 0 {
		t.Errorf("breakdown.Monthly = %v, want > 0", breakdown.Monthly)
	}
	if len(infra.Resources) == 0 {
		t.Error("no resources loaded from the Atmos stacks")
	}
}

// TestVersionCommandPrintsVersionAndEdition: "version" / "--version" print
// the stamped version and the linked edition's name, and finish at parse
// time like help.
func TestVersionCommandPrintsVersionAndEdition(t *testing.T) {
	origArgs := os.Args
	defer func() { os.Args = origArgs }()
	for _, arg := range []string{"version", "--version"} {
		os.Args = []string{"cloudcosttree", arg}
		var cfg cliConfig
		var ok bool
		out := captureStdout(t, func() { cfg, ok = parseCLI() })
		if !ok || cfg.mode != modeHelp {
			t.Errorf("%s: ok = %v, mode = %q; want ok, modeHelp", arg, ok, cfg.mode)
		}
		if want := "cloudcosttree dev (open-source)\n"; out != want {
			t.Errorf("%s output = %q, want %q (unstamped test binary, default edition)", arg, out, want)
		}
	}
}

// "--region us-west-2" (space form) is the first example in analyze's help.
// normalizeLongFlags turns "--region" into "-region" for list-instance-types
// and iam, so analyze must accept the rewritten form as the what-if flag too.
func TestParseAnalyzeCLIRegionWhatIfBothForms(t *testing.T) {
	for _, args := range [][]string{
		{"infra.yaml", "--region", "us-west-2"},
		{"infra.yaml", "--region=us-west-2"},
	} {
		cfg, ok := parseAnalyzeCLI(normalizeLongFlags(args))
		if !ok {
			t.Fatalf("%v: parseAnalyzeCLI returned ok=false", args)
		}
		if cfg.whatIfFlags["region"] != "us-west-2" {
			t.Errorf("%v: whatIfFlags[region] = %q, want us-west-2", args, cfg.whatIfFlags["region"])
		}
	}
}
