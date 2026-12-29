package app

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	mcpTestPrices  = "../../data/prices.json"
	mcpTestFixture = "../../examples/yaml/aws-basic.yaml"
)

// connectMCPTestClient runs newMCPServer over in-memory transports and
// returns a connected client session, the same way a real assistant talks
// to `cloudcosttree mcp` over stdio.
func connectMCPTestClient(t *testing.T) *mcp.ClientSession {
	t.Helper()
	withTempHome(t)
	setLicenseTier(t, false)

	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := newMCPServer(mcpTestPrices).Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func callMCPTool(t *testing.T, session *mcp.ClientSession, name string, args any) (texts []string, isError bool) {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	for _, c := range res.Content {
		tc, ok := c.(*mcp.TextContent)
		if !ok {
			t.Fatalf("CallTool(%s): unexpected content type %T", name, c)
		}
		texts = append(texts, tc.Text)
	}
	return texts, res.IsError
}

// mcpReportMonthly decodes the JSON report (the second content part) and
// returns its top-level monthly_usd.
func mcpReportMonthly(t *testing.T, texts []string) float64 {
	t.Helper()
	if len(texts) < 2 {
		t.Fatalf("expected summary + JSON report, got %d part(s): %v", len(texts), texts)
	}
	var report struct {
		MonthlyUSD float64 `json:"monthly_usd"`
	}
	if err := json.Unmarshal([]byte(texts[1]), &report); err != nil {
		t.Fatalf("report is not JSON: %v\n%s", err, texts[1])
	}
	return report.MonthlyUSD
}

func writeMCPTestYAML(t *testing.T, instanceType string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "infra.yaml")
	body := "name: mcp-test\nprovider: aws\nregion: us-east-1\nresources:\n  - type: ec2\n    name: web\n    instance_type: " + instanceType + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMCPListsReadOnlyTools(t *testing.T) {
	session := connectMCPTestClient(t)
	res, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	want := map[string]bool{"estimate_cost": false, "compare_cost": false, "what_if": false, "iam_policy": false, "org_report": false, "usage_template": false}
	for _, tool := range res.Tools {
		if _, ok := want[tool.Name]; !ok {
			t.Errorf("unexpected tool %q", tool.Name)
			continue
		}
		want[tool.Name] = true
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %q must be annotated read-only", tool.Name)
		}
		if strings.TrimSpace(tool.Description) == "" {
			t.Errorf("tool %q has no description", tool.Name)
		}
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("tool %q not listed", name)
		}
	}
}

func TestMCPEstimateCostMatchesEngine(t *testing.T) {
	session := connectMCPTestClient(t)
	_, breakdown, err := loadAndEstimate(mcpTestFixture, mcpTestPrices, "", "", "", nil)
	if err != nil {
		t.Fatalf("loadAndEstimate: %v", err)
	}

	texts, isError := callMCPTool(t, session, "estimate_cost", map[string]any{"path": mcpTestFixture})
	if isError {
		t.Fatalf("estimate_cost returned an error: %v", texts)
	}
	// The JSON export rounds to cents.
	if got, want := mcpReportMonthly(t, texts), math.Round(breakdown.Monthly*100)/100; got != want {
		t.Errorf("monthly_usd = %v, engine says %v", got, want)
	}
	if !strings.Contains(texts[0], "$") {
		t.Errorf("summary should carry the total, got %q", texts[0])
	}
}

func TestMCPWhatIfSmallerInstanceSaves(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, isError := callMCPTool(t, session, "what_if", map[string]any{
		"path":    mcpTestFixture,
		"changes": []map[string]any{{"target": "web-server", "flags": map[string]string{"instance-type": "t3.small"}}},
	})
	if isError {
		t.Fatalf("what_if returned an error: %v", texts)
	}
	if !strings.Contains(texts[0], "-$") {
		t.Errorf("t3.medium -> t3.small should be a saving, summary: %q", texts[0])
	}
}

func TestMCPWhatIfRejectsUnknownFlag(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, isError := callMCPTool(t, session, "what_if", map[string]any{
		"path":    mcpTestFixture,
		"changes": []map[string]any{{"target": "web-server", "flags": map[string]string{"bogus": "1"}}},
	})
	if !isError || !strings.Contains(strings.Join(texts, " "), `unknown what-if flag "bogus"`) {
		t.Fatalf("expected an unknown-flag tool error, got isError=%v %v", isError, texts)
	}
}

func TestMCPCompareCostDelta(t *testing.T) {
	session := connectMCPTestClient(t)
	base := writeMCPTestYAML(t, "t3.medium")
	cur := writeMCPTestYAML(t, "t3.large")
	_, baseBreakdown, err := loadAndEstimate(base, mcpTestPrices, "", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, curBreakdown, err := loadAndEstimate(cur, mcpTestPrices, "", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	texts, isError := callMCPTool(t, session, "compare_cost", map[string]any{"baseline_path": base, "current_path": cur})
	if isError {
		t.Fatalf("compare_cost returned an error: %v", texts)
	}
	want := formatSignedDollars(curBreakdown.Monthly - baseBreakdown.Monthly)
	if !strings.HasPrefix(want, "+$") || !strings.Contains(texts[0], want) {
		t.Errorf("summary %q should contain the delta %s", texts[0], want)
	}
}

func TestMCPIAMPolicyFreeIsWildcard(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, isError := callMCPTool(t, session, "iam_policy", map[string]any{"path": "../../examples/iam/serverless"})
	if isError {
		t.Fatalf("iam_policy returned an error: %v", texts)
	}
	if len(texts) < 2 {
		t.Fatalf("expected summary + policy, got %v", texts)
	}
	var policy struct {
		Version   string
		Statement []struct {
			Resource any
		}
	}
	if err := json.Unmarshal([]byte(texts[1]), &policy); err != nil {
		t.Fatalf("policy is not JSON: %v\n%s", err, texts[1])
	}
	if policy.Version != "2012-10-17" || len(policy.Statement) != 1 || policy.Statement[0].Resource != "*" {
		t.Errorf("Free policy should be one Resource:\"*\" statement, got %+v", policy)
	}
}

func TestMCPMissingPathIsToolError(t *testing.T) {
	session := connectMCPTestClient(t)
	for _, name := range []string{"estimate_cost", "what_if", "iam_policy"} {
		args := map[string]any{"path": "does/not/exist.yaml"}
		if name == "what_if" {
			args["changes"] = []map[string]any{{"target": "web", "flags": map[string]string{"instance-type": "t3.small"}}}
		}
		texts, isError := callMCPTool(t, session, name, args)
		if !isError {
			t.Errorf("%s on a missing path should be a tool error, got %v", name, texts)
		}
	}
	texts, isError := callMCPTool(t, session, "compare_cost", map[string]any{"baseline_path": "nope.yaml", "current_path": mcpTestFixture})
	if !isError || !strings.Contains(strings.Join(texts, " "), "baseline_path") {
		t.Errorf("compare_cost with a missing baseline should name it, got isError=%v %v", isError, texts)
	}
}

func TestParseMCPCLI(t *testing.T) {
	cfg, ok := parseMCPCLI([]string{"-prices", "x.json"})
	if !ok || cfg.mode != modeMCP || cfg.pricesPath != "x.json" {
		t.Fatalf("got %+v ok=%v", cfg, ok)
	}
	cfg, ok = parseMCPCLI([]string{"--prices=y.json"})
	if !ok || cfg.pricesPath != "y.json" {
		t.Fatalf("got %+v ok=%v", cfg, ok)
	}
	if _, ok := parseMCPCLI([]string{"extra"}); ok {
		t.Fatal("an unknown argument must be rejected")
	}
}

// The cost review is Roots-only: Free's iam_policy shows none even for a
// policy that grants Scan, and a bad usage_path is a tool error.
func TestMCPIAMPolicyFreeHasNoCostReview(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`
resource "aws_dynamodb_table" "orders" {
  name         = "orders"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "id"
  attribute {
    name = "id"
    type = "S"
  }
}
resource "aws_iam_role_policy" "api" {
  role   = "api"
  policy = jsonencode({Statement = [{Effect = "Allow", Action = ["dynamodb:Scan", "dynamodb:PartiQLSelect"], Resource = aws_dynamodb_table.orders.arn}]})
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	usage := filepath.Join(dir, "usage.yaml")
	if err := os.WriteFile(usage, []byte("version: \"1\"\nresources:\n  aws_dynamodb_table.orders:\n    monthly_stored_gb: 50\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	session := connectMCPTestClient(t)
	texts, isError := callMCPTool(t, session, "iam_policy", map[string]any{"path": dir, "usage_path": usage})
	if isError {
		t.Fatalf("iam_policy returned an error: %v", texts)
	}
	if strings.Contains(strings.Join(texts, "\n"), "Cost review") {
		t.Errorf("Free must not show the cost review: %v", texts)
	}
	if _, isError := callMCPTool(t, session, "iam_policy", map[string]any{"path": dir, "usage_path": filepath.Join(dir, "missing.yaml")}); !isError {
		t.Error("a missing usage_path should be a tool error")
	}
}

// The open-source build has no organization report: the tool is listed
// (an assistant learns it exists) and says where to get it.
func TestMCPOrgReportOpenSourceSaysOfficialBuild(t *testing.T) {
	session := connectMCPTestClient(t)
	texts, isError := callMCPTool(t, session, "org_report", map[string]any{"org_file": "cloudcosttree-org.yaml"})
	if !isError || !strings.Contains(strings.Join(texts, " "), "official CloudCostTree build") {
		t.Errorf("org_report in the open-source build: isError=%v %v", isError, texts)
	}
}

// fakeStandInNotices makes each infrastructure load report the next notice
// in order ("" = the mock answered nothing), as a credential-free plan with
// `data` lookups would, without running Terraform.
func fakeStandInNotices(t *testing.T, notices ...string) {
	t.Helper()
	orig := takeStandInNotice
	t.Cleanup(func() { takeStandInNotice = orig })
	takeStandInNotice = func() string {
		if len(notices) == 0 {
			return ""
		}
		n := notices[0]
		notices = notices[1:]
		return n
	}
}

const testStandInNotice = "no AWS credentials, so these data lookups were answered locally with values that don't change the estimate: the Availability Zones of us-east-1. Run with your AWS credentials to use your account's real values."

// wantStandInLine is the summary line for testStandInNotice.
func wantStandInLine(label string) string {
	if label != "" {
		label = " (" + label + ")"
	}
	return "\nNote" + label + ": N" + testStandInNotice[1:]
}

func TestMCPEstimateCostCarriesStandInNotice(t *testing.T) {
	session := connectMCPTestClient(t)
	plain, _ := callMCPTool(t, session, "estimate_cost", map[string]any{"path": mcpTestFixture})
	fakeStandInNotices(t, testStandInNotice)

	texts, isError := callMCPTool(t, session, "estimate_cost", map[string]any{"path": mcpTestFixture})
	if isError {
		t.Fatalf("estimate_cost returned an error: %v", texts)
	}
	if want := plain[0] + wantStandInLine(""); texts[0] != want {
		t.Errorf("summary = %q, want %q", texts[0], want)
	}
	if mcpReportMonthly(t, texts) != mcpReportMonthly(t, plain) {
		t.Errorf("the notice must not change the report")
	}
}

func TestMCPEstimateCostWithoutStandInsUnchanged(t *testing.T) {
	session := connectMCPTestClient(t)
	fakeStandInNotices(t)
	texts, _ := callMCPTool(t, session, "estimate_cost", map[string]any{"path": mcpTestFixture})
	if strings.Contains(texts[0], "Note") || strings.Contains(texts[0], "stand-in") {
		t.Errorf("no stand-ins answered, yet the summary mentions them: %q", texts[0])
	}
}

func TestMCPCompareCostLabelsStandInNotices(t *testing.T) {
	session := connectMCPTestClient(t)
	base := writeMCPTestYAML(t, "t3.medium")
	cur := writeMCPTestYAML(t, "t3.large")

	// Only the current side's plan used the mock.
	fakeStandInNotices(t, "", testStandInNotice)
	texts, isError := callMCPTool(t, session, "compare_cost", map[string]any{"baseline_path": base, "current_path": cur})
	if isError {
		t.Fatalf("compare_cost returned an error: %v", texts)
	}
	if !strings.HasSuffix(texts[0], wantStandInLine("current")) || strings.Contains(texts[0], "Note (baseline)") {
		t.Errorf("summary should carry only the current side's note, got %q", texts[0])
	}

	fakeStandInNotices(t, testStandInNotice, testStandInNotice)
	texts, _ = callMCPTool(t, session, "compare_cost", map[string]any{"baseline_path": base, "current_path": cur})
	if !strings.HasSuffix(texts[0], wantStandInLine("baseline")+wantStandInLine("current")) {
		t.Errorf("both sides should be noted, baseline first, got %q", texts[0])
	}
}

func TestMCPWhatIfCarriesStandInNotice(t *testing.T) {
	session := connectMCPTestClient(t)
	fakeStandInNotices(t, testStandInNotice)
	texts, isError := callMCPTool(t, session, "what_if", map[string]any{
		"path":    mcpTestFixture,
		"changes": []map[string]any{{"target": "web-server", "flags": map[string]string{"instance-type": "t3.small"}}},
	})
	if isError {
		t.Fatalf("what_if returned an error: %v", texts)
	}
	if !strings.Contains(texts[0], "-$") || !strings.HasSuffix(texts[0], wantStandInLine("")) {
		t.Errorf("summary should keep the saving and end with the stand-in note, got %q", texts[0])
	}
}

// A load that fails after its plan answered stand-ins must not leave the
// notice for the next call: the MCP server outlives the failed call.
func TestMCPFailedLoadDoesNotLeakStandInNotice(t *testing.T) {
	session := connectMCPTestClient(t)
	calls := 0
	orig := takeStandInNotice
	t.Cleanup(func() { takeStandInNotice = orig })
	pending := ""
	takeStandInNotice = func() string { calls++; n := pending; pending = ""; return n }

	pending = testStandInNotice
	bad := filepath.Join(t.TempDir(), "broken.yaml")
	if err := os.WriteFile(bad, []byte("resources: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, isError := callMCPTool(t, session, "estimate_cost", map[string]any{"path": bad}); !isError {
		t.Fatal("a broken file should be a tool error")
	}
	if calls != 1 || pending != "" {
		t.Fatalf("the failed load should have popped the notice (calls=%d, pending=%q)", calls, pending)
	}
	texts, _ := callMCPTool(t, session, "estimate_cost", map[string]any{"path": mcpTestFixture})
	if strings.Contains(texts[0], "Note") {
		t.Errorf("a notice leaked into the next call: %q", texts[0])
	}
}

// The assistant is told what the total leaves out of a template.
func TestMCPEstimateCostNamesSAMResources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "template.yaml")
	body := "Transform: AWS::Serverless-2016-10-31\nResources:\n  Api:\n    Type: AWS::Serverless::Application\n  Web:\n    Type: AWS::EC2::Instance\n    Properties: {InstanceType: m5.large}\n  Fn::ForEach::Queues: [N, !Ref Names, {'Q${N}': {Type: AWS::SQS::Queue}}]\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	texts, isError := callMCPTool(t, connectMCPTestClient(t), "estimate_cost", map[string]any{"path": path})
	if isError || !strings.Contains(texts[0], "Note: These SAM resources") || !strings.Contains(texts[0], "Api (Application)") || !strings.Contains(texts[0], "Fn::ForEach::Queues") {
		t.Errorf("isError=%v %q", isError, texts)
	}
}
