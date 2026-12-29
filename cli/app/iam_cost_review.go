package app

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
	"github.com/rulssss/cloudcosttree/cli/pkg/usagefile"
)

// iamCostReview runs the Roots review of the IAM policies the configuration
// declares for its own application. Free: nothing (its Resource "*" policy
// is understood as such, no warnings). Best-effort: a policy or usage file
// it can't read only means fewer findings, never a failed `iam` run.
func iamCostReview(cfg cliConfig, result iam.Result) []iam.CostFinding {
	if !isPro() {
		return nil
	}
	policies, terraformInput := declaredIAMPolicies(cfg.configPath, cfg.iamPlanPath, cfg.iamStatePath)
	if len(policies) == 0 {
		return nil
	}

	var usage usagefile.File
	if cfg.usagePath != "" {
		u, err := usagefile.Load(cfg.usagePath)
		if err != nil {
			printError("reading --usage file: %v", err)
		} else {
			usage = u
			for _, n := range unknownUsageFieldsNote(u) {
				printNotice(os.Stderr, "note", "%s", n)
			}
		}
	}

	opts := iam.ReviewOptions{IntendedOwners: map[string]bool{}, Region: cfg.iamRegion}
	if opts.Region == "" {
		opts.Region = "us-east-1"
	}
	for key, u := range usage.Resources {
		if u.ScanIntended {
			opts.IntendedOwners[key] = true
		}
	}
	for _, ia := range result.PerInstance {
		inst := ia.Instance
		if inst.DataSource || inst.Type != "aws_dynamodb_table" {
			continue
		}
		t := iam.DynamoTable{
			Address:          inst.Type + "." + inst.Name,
			Name:             iam.AttrOf(inst, "name", "table_name"),
			OnDemand:         strings.EqualFold(iam.AttrOf(inst, "billing_mode"), "PAY_PER_REQUEST"),
			InfrequentAccess: strings.Contains(strings.ToUpper(iam.AttrOf(inst, "table_class")), "INFREQUENT"),
		}
		// A CloudFormation / Pulumi table is named by its logical ID: that's
		// its usage-file key and what its policies' intrinsics refer to.
		if !terraformInput {
			t.Address = inst.Name
		}
		u := usage.Resources[t.Address]
		t.StoredGB = u.MonthlyStoredGB
		t.ScanIntended = u.ScanIntended
		opts.Tables = append(opts.Tables, t)
	}

	if catalog, err := cost.LoadPriceCatalogForRegion(cfg.pricesPath, opts.Region); err == nil {
		opts.ReadRequestRate, _ = catalog.DynamoOnDemandReadRate("")
		opts.ReadRequestRateIA, _ = catalog.DynamoOnDemandReadRate("STANDARD_INFREQUENT_ACCESS")
	} else {
		printError("cost review: loading the price catalog %s: %v (the review gives no $ figures)", cfg.pricesPath, err)
	}
	return edition.Current().IAM().Review(policies, opts)
}

// declaredIAMPolicies extracts the policies from the same input `iam` scans
// (a --plan/--state overlay replaces the directory's copy of a policy with
// its resolved one).
func declaredIAMPolicies(path, planPath, statePath string) (policies []iam.DeclaredPolicy, terraform bool) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	dir := ""
	if info.IsDir() {
		dir = path
	} else if tfsource.IsSourceFile(path) {
		dir = filepath.Dir(path)
	}
	if dir != "" {
		base, _ := iam.DeclaredPoliciesTerraformHCL(dir)
		for _, overlay := range []struct {
			path string
			read func(string) ([]iam.DeclaredPolicy, error)
		}{{planPath, iam.DeclaredPoliciesTerraformPlan}, {statePath, iam.DeclaredPoliciesTerraformState}} {
			if overlay.path == "" {
				continue
			}
			if over, err := overlay.read(overlay.path); err == nil {
				base = mergeDeclared(base, over)
			}
		}
		return base, true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var out []iam.DeclaredPolicy
	switch sniffIAMInputFormat(data) {
	case iamInputPulumi:
		out, _ = iam.DeclaredPoliciesPulumi(path)
	case iamInputCloudFormation:
		out, _ = iam.DeclaredPoliciesCloudFormation(path)
	case iamInputTerraformPlan:
		out, _ = iam.DeclaredPoliciesTerraformPlan(path)
		return out, true
	case iamInputTerraformState:
		out, _ = iam.DeclaredPoliciesTerraformState(path)
		return out, true
	}
	return out, false
}

func mergeDeclared(base, overlay []iam.DeclaredPolicy) []iam.DeclaredPolicy {
	byOwner := map[string]int{}
	for i, p := range base {
		byOwner[p.Owner] = i
	}
	for _, p := range overlay {
		if i, ok := byOwner[p.Owner]; ok {
			base[i] = p
			continue
		}
		byOwner[p.Owner] = len(base)
		base = append(base, p)
	}
	return base
}

// writeCostReviewSidecar writes the cost review next to a policy written
// with -o (policy.json -> policy.cost-review.txt), like the
// privilege-escalation review.
func writeCostReviewSidecar(policyPath string, findings []iam.CostFinding) (string, error) {
	sidecar := strings.TrimSuffix(policyPath, filepath.Ext(policyPath)) + ".cost-review.txt"
	f, err := os.Create(sidecar)
	if err != nil {
		return "", err
	}
	defer f.Close()
	iam.RenderCostReview(f, findings)
	return sidecar, nil
}
