package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// A region-scoped discount applies, and isn't noted, when nothing says the
// region: the prices are the catalog's default region's.
func TestPriceOverridesWithoutRegion(t *testing.T) {
	const prices = "../../data/prices.json"
	infraPath := writeTestFile(t, "i.yaml", "version: \"1.0\"\nname: t\nprovider: aws\nresources:\n  - {type: ec2, name: web, instance_type: m5.4xlarge}\n")
	price := func(overrides string) (float64, string) {
		f := mcpFiles{}
		if overrides != "" {
			f.PriceOverridesPath = writeTestFile(t, "ov.yaml", overrides)
		}
		infra, b, err := loadAndEstimate(infraPath, prices, "", "", f.PriceOverridesPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		return b.Monthly, strings.Join(f.inputNotes(prices, infra), "\n")
	}
	list, _ := price("")
	entry := "overrides:\n  - {service: ec2, region: %s, discount_percent: 50}\n"
	if got, notes := price(strings.Replace(entry, "%s", "us-east-1", 1)); got != list/2 || notes != "" {
		t.Errorf("us-east-1: %v (list %v), notes %q", got, list, notes)
	}
	if got, notes := price(strings.Replace(entry, "%s", "us-esat-1", 1)); got != list || !strings.Contains(notes, "ec2 (us-esat-1)") {
		t.Errorf("us-esat-1: %v (list %v), notes %q", got, list, notes)
	}
}

func TestInputNotes(t *testing.T) {
	f := mcpFiles{
		UsagePath:          writeTestFile(t, "usage.yaml", "resources:\n  jobs:\n    monthly_request: 5\n  old:\n    monthly_requests: 5\n"),
		PriceOverridesPath: writeTestFile(t, "ov.yaml", "overrides:\n  - service: EC22\n    discount_percent: 10\n  - service: ec2\n    discount_percent: 10\n  - service: rds\n    region: eu-west-1\n    discount_percent: 10\n"),
		ParamsPath:         writeTestFile(t, "p.json", `[{"ParameterKey": "Size", "UsePreviousValue": true}]`),
	}
	before := model.Infrastructure{Resources: []model.Resource{{Type: "vpc", Name: "n", Children: []model.Resource{{Type: "ec2", Name: "web"}}}, {Type: "sqs", Name: "jobs"}}}
	got := strings.Join(f.inputNotes("", before), "\n")
	for _, want := range []string{"don't exist, so they changed nothing: jobs: monthly_request.", "match no resource, so they changed nothing: old.", "no resource here has, so they changed nothing: ec22, rds.", "deployed value of Size "} {
		if !strings.Contains(got, want) {
			t.Errorf("notes lack %q:\n%s", want, got)
		}
	}
	// What only one side of a comparison has did apply to that side.
	after := model.Infrastructure{Resources: []model.Resource{{Type: "rds", Name: "old"}}}
	got = strings.Join(f.inputNotes("", before, after), "\n")
	if strings.Contains(got, "match no resource") || !strings.Contains(got, "changed nothing: ec22.") {
		t.Errorf("two sides:\n%s", got)
	}
	if got := (mcpFiles{}).inputNotes("", before); got != nil {
		t.Errorf("no files: %q", got)
	}
}

// Evaluate records what a CLI report hands the policies.
type evaluateGovernance struct {
	edition.Governance
	overrides *string
	baseline  **model.Infrastructure
}

func (g evaluateGovernance) Evaluate(_ model.Infrastructure, _, priceOverridesPath, _ string, baseline *model.Infrastructure, _ bool) ([]policy.Violation, bool) {
	*g.overrides, *g.baseline = priceOverridesPath, baseline
	return nil, false
}

type evaluateEdition struct {
	edition.Edition
	g evaluateGovernance
}

func (e evaluateEdition) Governance() edition.Governance { return e.g }

func TestAnalyzeWhatIfGivesPoliciesTheBaselineAndDiscounts(t *testing.T) {
	var overrides string
	var baseline *model.Infrastructure
	cur := edition.Current()
	t.Cleanup(func() { edition.Swap(cur) })
	edition.Swap(evaluateEdition{Edition: cur, g: evaluateGovernance{Governance: cur.Governance(), overrides: &overrides, baseline: &baseline}})

	ov := writeTestFile(t, "ov.yaml", testOverridesFile)
	cfg := cliConfig{configPath: writeMCPInfra(t, mcpResWeb), pricesPath: "../../data/prices.json", priceOverridesPath: ov}
	captureStderr(t, func() { captureStdout(t, func() { runAnalyze(cfg, true) }) })
	if baseline != nil || overrides != ov {
		t.Errorf("plain analyze: baseline %v, overrides %q", baseline, overrides)
	}
	cfg.whatIfFlags, cfg.whatIfTarget = map[string]string{"instance-type": "m5.4xlarge"}, "web"
	captureStderr(t, func() { captureStdout(t, func() { runAnalyze(cfg, true) }) })
	if baseline == nil || len(baseline.Resources) != 1 || baseline.Resources[0].InstanceType != "t3.medium" || overrides != ov {
		t.Errorf("what-if: baseline %+v, overrides %q", baseline, overrides)
	}
}

// Every surface says how many resources a summed line stands for.
func TestMergedSavingsLineInTheReports(t *testing.T) {
	vol := "type: ebs, name: data, volume_type: gp2, size_gb: 100"
	path := writeMCPInfra(t, vol, vol, vol)
	cfg := cliConfig{configPath: path, pricesPath: "../../data/prices.json"}
	var out string
	captureStderr(t, func() { out = captureStdout(t, func() { runAnalyze(cfg, false) }) })
	if !strings.Contains(out, "/month (3 resources)") {
		t.Errorf("console:\n%s", out)
	}
	cfg.exportFormat = "json"
	captureStderr(t, func() { out = captureStdout(t, func() { runAnalyze(cfg, true) }) })
	var doc struct {
		FinOps struct {
			Potential       float64 `json:"potential_savings_usd"`
			Recommendations []struct {
				Savings float64  `json:"estimated_savings_usd"`
				Count   int      `json:"resource_count"`
				More    []string `json:"more_targets"`
			}
		} `json:"finops"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range doc.FinOps.Recommendations {
		if r.Savings > 0 && r.Count == 3 && len(r.More) == 2 && doc.FinOps.Potential >= r.Savings-0.01 {
			found = true
		}
	}
	if !found {
		t.Errorf("json: %+v", doc.FinOps)
	}
}
