package app

import (
	"context"
	"fmt"
	"math"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
	"github.com/rulssss/cloudcosttree/cli/pkg/usagefile"
)

// mcpFiles are the local files that make an estimate match the user's case,
// the same ones the CLI takes (--usage, --price-overrides, --params,
// --policies). Embedded in the input of every tool that returns a cost.
type mcpFiles struct {
	UsagePath          string `json:"usage_path,omitempty" jsonschema:"Optional usage file (YAML) with the real monthly traffic of the resources priced from an assumed volume. usage_template writes a starting one."`
	PriceOverridesPath string `json:"price_overrides_path,omitempty" jsonschema:"Optional price overrides file (YAML) with the user's negotiated discounts per service."`
	ParamsPath         string `json:"params_path,omitempty" jsonschema:"Optional CloudFormation parameters file, a JSON object of name to value, {\"Size\": \"m5.large\"}, or the AWS CLI's list of ParameterKey / ParameterValue. Only for a CloudFormation template."`
	PoliciesPath       string `json:"policies_path,omitempty" jsonschema:"Optional policies file (policies.yaml) with the team's cost and tag rules. The summary says which ones the result breaks. Only this file is read, never a default one. Requires CloudCostTree Roots."`
}

// check makes a missing file an error before a possibly slow terraform plan
// (and for params, which only a CloudFormation input would have opened).
func (f mcpFiles) check() error {
	for _, p := range []struct{ name, path string }{
		{"usage_path", f.UsagePath}, {"price_overrides_path", f.PriceOverridesPath}, {"params_path", f.ParamsPath}, {"policies_path", f.PoliciesPath},
	} {
		if p.path == "" {
			continue
		}
		if info, err := os.Stat(p.path); err != nil {
			return fmt.Errorf("%s: %w", p.name, err)
		} else if info.IsDir() {
			return fmt.Errorf("%s: %s is a directory, not a file", p.name, p.path)
		}
	}
	if f.PoliciesPath != "" {
		if err := edition.Current().Governance().CheckLoadable(f.PoliciesPath); err != nil {
			return fmt.Errorf("policies_path: %w", err)
		}
	}
	return nil
}

// priceBasis says in the summary what the prices are.
func (f mcpFiles) priceBasis() string {
	if f.PriceOverridesPath != "" {
		return "AWS on-demand list prices with the discounts in " + f.PriceOverridesPath
	}
	return "AWS on-demand list prices unless noted"
}

// discountNote is priceBasis for a comparison's one-line summary, "" at list
// prices.
func (f mcpFiles) discountNote() string {
	if f.PriceOverridesPath == "" {
		return ""
	}
	return " Prices include the discounts in " + f.PriceOverridesPath + "."
}

// mcpDiffSides loads compare_cost's two sides. Without a baseline, current
// has to be a plan JSON, compared with its own prior state as ci diff does.
func mcpDiffSides(in mcpCompareInput, pricesPath string) (base, cur diffSide, baseLabel string, notices []mcpStandIn, err error) {
	if in.BaselinePath == "" {
		// No notice to carry: a plan JSON never runs Terraform.
		base, cur, baseLabel, err = loadCIDiffSides(cliConfig{
			currentPath: in.CurrentPath, planBaseline: true, pricesPath: pricesPath,
			paramsPath: in.ParamsPath, usagePath: in.UsagePath, priceOverridesPath: in.PriceOverridesPath,
		})
		return base, cur, baseLabel, nil, err
	}
	var baseStandIn, curStandIn string
	base.infra, base.breakdown, baseStandIn, err = loadAndEstimateNoted(in.BaselinePath, pricesPath, in.mcpFiles)
	if err != nil {
		return base, cur, "", nil, fmt.Errorf("could not compute baseline: %w", err)
	}
	cur.infra, cur.breakdown, curStandIn, err = loadAndEstimateNoted(in.CurrentPath, pricesPath, in.mcpFiles)
	if err != nil {
		return base, cur, "", nil, fmt.Errorf("could not compute current: %w", err)
	}
	return base, cur, in.BaselinePath, []mcpStandIn{{label: "baseline", notice: baseStandIn}, {label: "current", notice: curStandIn}}, nil
}

// mcpChanges validates what_if's changes with the scenario file's own rules.
func mcpChanges(in []mcpWhatIfChange) ([]tree.TargetChange, error) {
	entries := make([]scenarioEntry, 0, len(in))
	for i, c := range in {
		e := scenarioEntry{Target: c.Target, Flags: c.Flags, Remove: c.Remove}
		if c.Add != nil {
			r, err := resourceFromFields(c.Add)
			if err != nil {
				return nil, fmt.Errorf("what_if: change %d: %w", i+1, err)
			}
			e.Add = r
		}
		entries = append(entries, e)
	}
	return scenarioEntriesToChanges("what_if", entries)
}

// withFreeAdds warns about added resources that cost $0: an unknown type has
// no rate and prices like a free one, which here usually means the type was
// written the Terraform way.
func withFreeAdds(summary string, changes []tree.WhatIfChange) string {
	for _, c := range changes {
		if c.Flag == "add" && math.Abs(c.DeltaMonthly) < 0.005 {
			summary += fmt.Sprintf("\nThe added %s (type %q) adds $0: it is free, has no price, or that isn't a type CloudCostTree knows. Types are the report's own (rds, not aws_db_instance).", c.Target, c.Value)
		}
	}
	return summary
}

func (s *mcpServer) usageTemplate(_ context.Context, _ *mcp.CallToolRequest, in mcpUsageTemplateInput) (*mcp.CallToolResult, any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	files := mcpFiles{ParamsPath: in.ParamsPath}
	if err := files.check(); err != nil {
		return nil, nil, err
	}
	if err := validateConfigPath(in.Path); err != nil {
		return nil, nil, err
	}
	_, breakdown, standIn, err := loadAndEstimateNoted(in.Path, s.pricesPath, files)
	if err != nil {
		return nil, nil, err
	}
	summary := "Usage file for " + in.Path + ", with the values assumed today (a commented entry is a resource with no price at all until its volume is declared). Ask the user for the real ones, replace them, save the file and pass its path as usage_path. Nothing was written."
	if !usagefile.HasEntries(breakdown) {
		summary = "A usage file has nothing to declare for " + in.Path + ": no resource is priced from an assumed volume it can replace, or left unpriced for lack of one it can give."
	}
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: withStandInNotes(summary, mcpStandIn{notice: standIn})},
		&mcp.TextContent{Text: usagefile.RenderForInfrastructure(in.Path, breakdown)},
	}}, nil, nil
}

type mcpUsageTemplateInput struct {
	Path       string `json:"path" jsonschema:"Infrastructure to write the usage file for (same kinds of input as estimate_cost's path)."`
	ParamsPath string `json:"params_path,omitempty" jsonschema:"Optional CloudFormation parameters file, as in estimate_cost."`
}

// optimizeChanges are the changes behind every recommendation
// (estimate_cost shows the first finops.MaxDisplayed) that is safe to
// apply as it is, as --optimize picks them. ok is false, with the reason to
// give, when there are none.
func (s *mcpServer) optimizeChanges(infra model.Infrastructure, priceOverridesPath string) (changes []tree.TargetChange, note string, ok bool, err error) {
	sel, _, err := selectFinOps(infra, s.pricesPath, priceOverridesPath, false, false, "")
	if err != nil {
		return nil, "", false, fmt.Errorf("could not compute the recommendations: %w", err)
	}
	recs := sel.Uncapped()
	applied, skipped, unresolved := tree.BuildOptimizeChanges(infra, recs)
	if len(applied) == 0 {
		if len(recs) == 0 {
			return nil, "Nothing to optimize: CloudCostTree has no savings recommendation for this infrastructure.", false, nil
		}
		if len(unresolved) > 0 {
			return nil, "Nothing to optimize automatically. " + unresolvedFixesNote(unresolved), false, nil
		}
		return nil, fmt.Sprintf("Nothing to optimize automatically: each of the %d recommendation(s) needs a decision from the user. estimate_cost lists them; price one with changes.", len(recs)), false, nil
	}
	note = fmt.Sprintf("Applied the safe recommendations on %d resource(s) (changes_applied in the report).", len(applied))
	if len(skipped) > 0 {
		note += fmt.Sprintf(" %d more need a decision from the user and were not applied.", len(skipped))
	}
	if len(unresolved) > 0 {
		note += " " + unresolvedFixesNote(unresolved)
	}
	return applied, note, true, nil
}
