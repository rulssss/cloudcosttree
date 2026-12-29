package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

func writeTestFile(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustCallMCP(t *testing.T, tool string, args map[string]any) []string {
	t.Helper()
	texts, isError := callMCPTool(t, connectMCPTestClient(t), tool, args)
	if isError {
		t.Fatalf("%s returned an error: %v", tool, texts)
	}
	return texts
}

func mcpError(t *testing.T, tool string, args map[string]any) string {
	t.Helper()
	texts, isError := callMCPTool(t, connectMCPTestClient(t), tool, args)
	if !isError {
		t.Fatalf("%s should be a tool error, got %v", tool, texts)
	}
	return strings.Join(texts, " ")
}

const (
	testUsageFile     = "version: \"1.0\"\nresources:\n  api-fn:\n    monthly_invocations: 50000000\n    avg_duration_ms: 100\n  typo-fn:\n    monthly_invocations: 1\n"
	testOverridesFile = "version: \"1\"\noverrides:\n  - service: ec2\n    discount_percent: 20\n"
	testParamTemplate = `{"AWSTemplateFormatVersion":"2010-09-09","Parameters":{"Size":{"Type":"String","Default":"t3.micro"}},
"Resources":{"Web":{"Type":"AWS::EC2::Instance","Properties":{"InstanceType":{"Ref":"Size"},"ImageId":"ami-1"}}}}`
	testParams = `{"Size":"m5.large"}`
)

// Each file changes the estimate exactly as its CLI flag does.
func TestMCPFilesMatchTheCLIFlags(t *testing.T) {
	infra := writeMCPInfra(t, mcpResWeb, mcpResLambda)
	usage, overrides := writeTestFile(t, "usage.yaml", testUsageFile), writeTestFile(t, "overrides.yaml", testOverridesFile)
	cfn, params := writeTestFile(t, "template.json", testParamTemplate), writeTestFile(t, "params.json", testParams)
	for _, tc := range []struct {
		name  string
		path  string
		files mcpFiles
		args  map[string]any
	}{
		{"usage", infra, mcpFiles{UsagePath: usage}, map[string]any{"usage_path": usage}},
		{"overrides", infra, mcpFiles{PriceOverridesPath: overrides}, map[string]any{"price_overrides_path": overrides}},
		{"both", infra, mcpFiles{UsagePath: usage, PriceOverridesPath: overrides}, map[string]any{"usage_path": usage, "price_overrides_path": overrides}},
		{"params", cfn, mcpFiles{ParamsPath: params}, map[string]any{"params_path": params}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, plain, err := loadAndEstimate(tc.path, mcpTestPrices, "", "", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			_, cli, err := loadAndEstimate(tc.path, mcpTestPrices, tc.files.ParamsPath, tc.files.UsagePath, tc.files.PriceOverridesPath, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := mcpCents(cli.Monthly)
			if want == mcpCents(plain.Monthly) {
				t.Fatalf("the fixture should change the total, still %v", want)
			}
			with := func(extra map[string]any) map[string]any {
				args := map[string]any{}
				for k, v := range tc.args {
					args[k] = v
				}
				for k, v := range extra {
					args[k] = v
				}
				return args
			}
			if got := mcpReportMonthly(t, mustCallMCP(t, "estimate_cost", with(map[string]any{"path": tc.path}))); got != want {
				t.Errorf("estimate_cost = %v, CLI %v", got, want)
			}
			dollars := "$" + strings.TrimPrefix(formatSignedDollars(want), "+$")
			cmp := mustCallMCP(t, "compare_cost", with(map[string]any{"baseline_path": tc.path, "current_path": tc.path}))
			if !strings.Contains(cmp[0], dollars+" (baseline) -> "+dollars+" (current)") {
				t.Errorf("compare_cost should price both sides at %s: %s", dollars, cmp[0])
			}
			// Region stays put: only the starting total matters here.
			wi := mustCallMCP(t, "what_if", with(map[string]any{"path": tc.path, "changes": []map[string]any{{"flags": map[string]string{"region": "us-east-1"}}}}))
			if !strings.Contains(wi[0], dollars+" now") {
				t.Errorf("what_if should start at %s: %s", dollars, wi[0])
			}
		})
	}
}

func TestMCPFilesNotes(t *testing.T) {
	infra := writeMCPInfra(t, mcpResWeb, mcpResLambda)
	usage, overrides := writeTestFile(t, "usage.yaml", testUsageFile), writeTestFile(t, "overrides.yaml", testOverridesFile)
	got := mustCallMCP(t, "estimate_cost", map[string]any{"path": infra, "usage_path": usage, "price_overrides_path": overrides})[0]
	for _, want := range []string{"match no resource, so they changed nothing: typo-fn.", "with the discounts in " + overrides} {
		if !strings.Contains(got, want) {
			t.Errorf("summary lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "1M invocations") {
		t.Errorf("the declared volume is no longer an assumption:\n%s", got)
	}
	cmp := mustCallMCP(t, "compare_cost", map[string]any{"baseline_path": writeMCPInfra(t, mcpResWeb), "current_path": infra, "usage_path": usage, "price_overrides_path": overrides})[0]
	if !strings.Contains(cmp, "changed nothing: typo-fn.") || !strings.Contains(cmp, "Prices include the discounts in") {
		t.Errorf("an entry one side has is matched; the discounts are said:\n%s", cmp)
	}
}

func TestMCPBadFilesAreToolErrors(t *testing.T) {
	broken := writeTestFile(t, "broken.yaml", "resources: [\n")
	for _, field := range []string{"usage_path", "price_overrides_path", "params_path"} {
		for tool, args := range map[string]map[string]any{
			"estimate_cost": {"path": mcpTestFixture},
			"compare_cost":  {"baseline_path": mcpTestFixture, "current_path": mcpTestFixture},
			"what_if":       {"path": mcpTestFixture, "changes": []map[string]any{{"target": "web-server", "remove": true}}},
		} {
			args[field] = "nope.yaml"
			if msg := mcpError(t, tool, args); !strings.Contains(msg, field) {
				t.Errorf("%s with a missing %s should name it: %s", tool, field, msg)
			}
			if field != "params_path" { // read only for CloudFormation
				args[field] = broken
				mcpError(t, tool, args)
			}
		}
	}
}

func TestMCPUsageTemplateRoundTrip(t *testing.T) {
	infra := writeMCPInfra(t, mcpResWeb, mcpResLambda)
	texts := mustCallMCP(t, "usage_template", map[string]any{"path": infra})
	if len(texts) != 2 || !strings.Contains(texts[1], "api-fn:\n    monthly_invocations: 1000000") {
		t.Fatalf("template = %v", texts)
	}
	before := mcpReportMonthly(t, mustCallMCP(t, "estimate_cost", map[string]any{"path": infra}))
	usage := writeTestFile(t, "usage.yaml", texts[1])
	if got := mcpReportMonthly(t, mustCallMCP(t, "estimate_cost", map[string]any{"path": infra, "usage_path": usage})); got != before {
		t.Errorf("an unedited template must not change the total: %v, want %v", got, before)
	}
	if entries, _ := os.ReadDir(filepath.Dir(infra)); len(entries) != 1 {
		t.Errorf("usage_template must write nothing, folder has %d files", len(entries))
	}
	texts = mustCallMCP(t, "usage_template", map[string]any{"path": writeMCPInfra(t, mcpResWeb)})
	if !strings.Contains(texts[0], "nothing to declare") {
		t.Errorf("nothing assumed: %v", texts)
	}
}

func TestMCPWhatIfAdd(t *testing.T) {
	infra := writeMCPInfra(t, mcpResWeb)
	call := func(add map[string]any) map[string]any {
		return map[string]any{"path": infra, "changes": []map[string]any{{"add": add}}}
	}
	got := mustCallMCP(t, "what_if", call(map[string]any{"type": "kinesis_stream", "name": "s", "kinesis_stream_shard_count": 10}))[0]
	scenario := writeTestFile(t, "s.yaml", "changes:\n  - add: {type: kinesis_stream, name: s, kinesis_stream_shard_count: 10}\n")
	changes, err := loadScenarioFile(scenario)
	if err != nil {
		t.Fatal(err)
	}
	in, _, err := loadAndEstimate(infra, mcpTestPrices, "", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	report, err := tree.RunWhatIfScenario(in, changes, mcpTestPrices, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := formatSignedDollars(report.DeltaTotal); math.Abs(report.DeltaTotal) < 1 || !strings.Contains(got, want) {
		t.Errorf("add = %s, the scenario file says %s", got, want)
	}

	msg := mcpError(t, "what_if", call(map[string]any{"type": "kinesis_stream", "name": "s", "shard_count": 10}))
	if !strings.Contains(msg, `unknown field "shard_count"`) || !strings.Contains(msg, "kinesis_stream_shard_count") {
		t.Errorf("the error should suggest the real name: %s", msg)
	}
	if msg := mcpError(t, "what_if", call(map[string]any{"type": "rds", "name": "r", "size_gb": "a lot"})); !strings.Contains(msg, "wrong kind of value") || strings.Contains(msg, "yaml") {
		t.Errorf("wrong type: %s", msg)
	}
	mcpError(t, "what_if", call(map[string]any{"type": "rds"})) // no name

	got = mustCallMCP(t, "what_if", call(map[string]any{"type": "aws_db_instance", "name": "r", "instance_type": "db.r6g.large"}))[0]
	if !strings.Contains(got, "adds $0") || !strings.Contains(got, "rds, not aws_db_instance") {
		t.Errorf("a Terraform type prices $0 and must be flagged: %s", got)
	}
}

func TestScenarioFileRejectsUnknownAddField(t *testing.T) {
	for name, body := range map[string]string{
		"top":   "changes:\n  - target: x\n    remove: true\n  - add: {type: kinesis_stream, name: s, shard_count: 10}\n",
		"child": "changes:\n  - target: x\n    remove: true\n  - add: {type: vpc, name: v, children: [{type: kinesis_stream, name: s, shard_count: 10}]}\n",
	} {
		_, err := loadScenarioFile(writeTestFile(t, "s.yaml", body))
		if err == nil || !strings.Contains(err.Error(), `entry 2: add: unknown field "shard_count"`) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// The report's JSON is where an assistant learns the field names, so they
// have to be the ones a declared resource uses.
func TestResourceFieldNamesAreTheReportsOwn(t *testing.T) {
	typ := reflect.TypeOf(model.Resource{})
	for i := range typ.NumField() {
		f := typ.Field(i)
		y, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		j, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if y != j && y != "-" && j != "-" {
			t.Errorf("%s is %q in YAML and %q in JSON", f.Name, y, j)
		}
	}
}

func TestMCPWhatIfOptimize(t *testing.T) {
	// A previous-generation instance and a gp2 volume have safe fixes.
	infra := writeMCPInfra(t, "type: ec2, name: old, instance_type: m4.large", "type: ebs, name: vol, volume_type: gp2, size_gb: 500")
	got := mustCallMCP(t, "what_if", map[string]any{"path": infra, "optimize": true})
	in, _, err := loadAndEstimate(infra, mcpTestPrices, "", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	changes, ok := resolveOptimizeScenario(cliConfig{pricesPath: mcpTestPrices, configPath: infra}, in)
	if !ok {
		t.Fatal("the fixture should have something to optimize")
	}
	report, err := tree.RunWhatIfScenario(in, changes, mcpTestPrices, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := formatSignedDollars(report.DeltaTotal); !strings.HasPrefix(want, "-$") || !strings.Contains(got[0], want) || !strings.Contains(got[0], "Applied the safe recommendations") {
		t.Errorf("optimize = %s, --optimize says %s", got[0], want)
	}

	got = mustCallMCP(t, "what_if", map[string]any{"path": writeMCPInfra(t, "type: eip, name: ip"), "optimize": true})
	if len(got) != 1 || !strings.Contains(got[0], "Nothing to optimize") {
		t.Errorf("nothing to apply is an answer, not an error: %v", got)
	}
	if msg := mcpError(t, "what_if", map[string]any{"path": infra, "optimize": true, "changes": []map[string]any{{"target": "old", "remove": true}}}); !strings.Contains(msg, "not both") {
		t.Error(msg)
	}
	if msg := mcpError(t, "what_if", map[string]any{"path": infra}); !strings.Contains(msg, "at least one change") {
		t.Error(msg)
	}
}

func TestMCPCompareCostSinglePlan(t *testing.T) {
	cfg := singlePlanCfg(t, "terraform-1.15.6-module-count.json")
	base, cur, _, err := loadCIDiffSides(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got := mustCallMCP(t, "compare_cost", map[string]any{"current_path": cfg.currentPath})
	if want := formatSignedDollars(cur.breakdown.Monthly - base.breakdown.Monthly); want == "+$0.00" || !strings.Contains(got[0], want) {
		t.Errorf("compare_cost = %s, ci diff says %s", got[0], want)
	}
	if !strings.Contains(got[1], "(prior state)") {
		t.Error("the report should say what the baseline is")
	}
	if msg := mcpError(t, "compare_cost", map[string]any{"current_path": mcpTestFixture}); !strings.Contains(msg, "baseline_path is required") {
		t.Error(msg)
	}
}

func TestMCPInputSchemasListTheFiles(t *testing.T) {
	res, err := connectMCPTestClient(t).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		props, _ := tool.InputSchema.(map[string]any)["properties"].(map[string]any)
		_, has := props["usage_path"].(map[string]any)
		if want := tool.Name != "org_report" && tool.Name != "usage_template"; has != want {
			t.Errorf("%s: usage_path in the schema = %v, want %v", tool.Name, has, want)
		}
	}
}

// With optimize the recommendations are the answer, so a price file that
// doesn't load is an error, not "nothing to optimize".
func TestMCPOptimizeReportsABrokenOverridesFile(t *testing.T) {
	infra := writeMCPInfra(t, "type: ec2, name: old, instance_type: m4.large")
	broken := writeTestFile(t, "overrides.yaml", "resources: [\n")
	if msg := mcpError(t, "what_if", map[string]any{"path": infra, "optimize": true, "price_overrides_path": broken}); !strings.Contains(msg, "overrides") {
		t.Errorf("error = %s", msg)
	}
}

// Safe fixes that rank below the 15 recommendations a report shows are
// applied too, by the tool and by --optimize.
func TestOptimizeAppliesBelowTheDisplayCap(t *testing.T) {
	var resources []string
	for i := range finops.MaxDisplayed + 3 {
		resources = append(resources, fmt.Sprintf("type: ec2, name: big%d, instance_type: m5.4xlarge", i))
	}
	infra := writeMCPInfra(t, append(resources, "type: ebs, name: vol, volume_type: gp2, size_gb: 100")...)
	in, _, err := loadAndEstimate(infra, mcpTestPrices, "", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	sel, _ := computeFinOpsSelection(in, mcpTestPrices, "", false, false, "")
	for _, r := range sel.Entries {
		if r.Fix != nil && r.Fix.Target == "vol" {
			t.Fatal("the fixture's gp2 fix must rank below the cap")
		}
	}
	got := mustCallMCP(t, "what_if", map[string]any{"path": infra, "optimize": true})
	if !strings.Contains(got[0], "Applied the safe recommendations") {
		t.Errorf("what_if = %s", got[0])
	}
	changes, ok := resolveOptimizeScenario(cliConfig{pricesPath: mcpTestPrices, configPath: infra}, in)
	if !ok || !slices.ContainsFunc(changes, func(c tree.TargetChange) bool { return c.Target == "vol" }) {
		t.Errorf("--optimize = %+v, %v; want vol's fix", changes, ok)
	}
}

// A resource with no price until its volume is declared is the one that
// needs the file most.
func TestMCPUsageTemplateListsUnpricedResources(t *testing.T) {
	infra := writeMCPInfra(t, "type: step_functions, name: flow")
	texts := mustCallMCP(t, "usage_template", map[string]any{"path": infra})
	if strings.Contains(texts[0], "nothing to declare") || !strings.Contains(texts[1], "# flow:\n  #   monthly_requests:") {
		t.Fatalf("template = %v", texts)
	}
	filled := strings.NewReplacer("  # flow:", "  flow:", "  #   monthly_requests:", "    monthly_requests: 1000000").Replace(texts[1])
	for _, tc := range []struct {
		body   string
		priced bool
	}{{texts[1], false}, {filled, true}} {
		got := mcpReportMonthly(t, mustCallMCP(t, "estimate_cost", map[string]any{"path": infra, "usage_path": writeTestFile(t, "usage.yaml", tc.body)}))
		if (got > 0) != tc.priced {
			t.Errorf("monthly = %v, want priced %v with\n%s", got, tc.priced, tc.body)
		}
	}
}

// Two resources with the same key get one entry: a repeated YAML key would
// make the file fail to load.
func TestMCPUsageTemplateSharedKey(t *testing.T) {
	infra := writeMCPInfra(t, mcpResLambda, mcpResLambda, "type: step_functions, name: both", "type: sqs, name: both")
	texts := mustCallMCP(t, "usage_template", map[string]any{"path": infra})
	if strings.Count(texts[1], "\n  api-fn:\n") != 1 || !strings.Contains(texts[1], "2 resources have this key") || !strings.Contains(texts[1], "rename one") || strings.Contains(texts[1], "\n  both:") {
		t.Fatalf("template = %s", texts[1])
	}
	before := mcpReportMonthly(t, mustCallMCP(t, "estimate_cost", map[string]any{"path": infra}))
	if got := mcpReportMonthly(t, mustCallMCP(t, "estimate_cost", map[string]any{"path": infra, "usage_path": writeTestFile(t, "usage.yaml", texts[1])})); got != before {
		t.Errorf("an unedited template must not change the total: %v, want %v", got, before)
	}
}

// Of two instances shown as one row, only the one with no declared volume is
// a caveat.
func TestMCPCaveatsCountOnlyTheAssumedInstances(t *testing.T) {
	assumed := cost.Breakdown{Resource: model.Resource{Type: "lambda_function", Name: "fn"}, AssumedVolume: true, AssumedVolumeReason: "1M invocations/month"}
	declared := cost.Breakdown{Resource: assumed.Resource}
	got := tree.EstimateCaveats(cost.Breakdown{Children: []cost.Breakdown{declared, assumed, declared}})
	if len(got.Assumed) != 1 || got.Assumed[0].Count != 1 {
		t.Errorf("caveats = %+v, want one instance", got)
	}
}

// From the infrastructure to the changes: every resource behind one
// recommendation line gets its fix, in both stacks and every count instance.
func TestOptimizeReachesEveryResourceBehindALine(t *testing.T) {
	vol := func(address, stack string) model.Resource {
		return model.Resource{Type: "ebs", Name: "data", Address: address, StackPath: stack, VolumeType: "gp2", SizeGB: 500}
	}
	infra := model.Infrastructure{Provider: "aws", Region: "us-east-1", Resources: []model.Resource{
		vol("aws_ebs_volume.data[0]", "live/dev"), vol("aws_ebs_volume.data[1]", "live/dev"), vol("aws_ebs_volume.data[0]", "live/prod"),
	}}
	changes, ok := resolveOptimizeScenario(cliConfig{pricesPath: mcpTestPrices}, infra)
	if !ok || len(changes) != 3 {
		t.Fatalf("changes = %+v, want the 3 volumes", changes)
	}
	report, err := tree.RunWhatIfScenario(infra, changes, mcpTestPrices, "")
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range report.SimulatedInfra.Resources {
		if r.VolumeType != "gp3" {
			t.Errorf("volume %d is still %s", i, r.VolumeType)
		}
	}
}

// A vault that declares its size still needs to say what it protects.
func TestMCPUsageTemplateListsAVaultWithoutItsType(t *testing.T) {
	texts := mustCallMCP(t, "usage_template", map[string]any{"path": writeMCPInfra(t, "type: backup_vault, name: v, monthly_usage_quantity: 500")})
	if !strings.Contains(texts[1], "declares 500, write it here too") {
		t.Fatalf("template = %v", texts)
	}
	filled := strings.NewReplacer("  # v:", "  v:", "  #   monthly_gb:", "    monthly_gb: 500", "  #   backup_resource_type:", "    backup_resource_type: s3", "  #   backup_storage_tier:", "    backup_storage_tier: warm").Replace(texts[1])
	infra := writeMCPInfra(t, "type: backup_vault, name: v, monthly_usage_quantity: 500")
	if got := mcpReportMonthly(t, mustCallMCP(t, "estimate_cost", map[string]any{"path": infra, "usage_path": writeTestFile(t, "usage.yaml", filled)})); got <= 0 {
		t.Errorf("the filled template must price the vault, got %v with\n%s", got, filled)
	}
}

// A mode with no rate stays unpriced whatever volume the file declares.
func TestMCPUsageTemplateSkipsWhatAVolumeCannotPrice(t *testing.T) {
	texts := mustCallMCP(t, "usage_template", map[string]any{"path": writeMCPInfra(t, "type: datasync_task, name: sync, datasync_task_mode: ENHANCED")})
	if !strings.Contains(texts[0], "nothing to declare") || strings.Contains(texts[1], "sync:") {
		t.Errorf("template = %v", texts)
	}
}
