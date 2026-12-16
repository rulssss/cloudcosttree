package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
)

// TestScanIAMTargetSingleTfFile confirms `cloudcosttree iam <file>.tf`
// behaves like the rest of the CLI's Terraform handling (see
// printTreeUsage's "Input Formats" note): the extension always hands over
// the one currently-open file, never its containing directory, so this is
// the actual shape the VS Code "Generate IAM Policy" button sends.
func TestScanIAMTargetSingleTfFile(t *testing.T) {
	dir := t.TempDir()
	tfFile := filepath.Join(dir, "main.tf")
	if err := os.WriteFile(tfFile, []byte(`
resource "aws_s3_bucket" "b" {
  bucket = "my-bucket"
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	scan, err := scanIAMTarget(tfFile, "", "")
	if err != nil {
		t.Fatalf("scanIAMTarget(%q): %v", tfFile, err)
	}
	if len(scan.Unmapped) != 0 {
		t.Errorf("expected no unmapped types, got %v", scan.Unmapped)
	}
	if !scan.HasType("aws_s3_bucket") {
		t.Errorf("expected aws_s3_bucket in result, got %v", scan.Instances)
	}
}

func TestParseIAMCLI(t *testing.T) {
	cfg, ok := parseIAMCLI([]string{"./infra", "--plan", "plan.json", "--state", "terraform.tfstate", "--output", "json", "-o", "out.json", "--account-id", "111122223333", "--region", "us-west-2"})
	if !ok {
		t.Fatal("parseIAMCLI returned ok=false")
	}
	if cfg.mode != modeIAM {
		t.Errorf("expected mode=modeIAM, got %v", cfg.mode)
	}
	if cfg.configPath != "./infra" || cfg.iamPlanPath != "plan.json" || cfg.iamStatePath != "terraform.tfstate" || cfg.iamOutputFormat != "json" || cfg.iamOutputFile != "out.json" {
		t.Errorf("unexpected cfg: %+v", cfg)
	}
	if cfg.iamAccountID != "111122223333" || cfg.iamRegion != "us-west-2" {
		t.Errorf("account-id/region not parsed: %+v", cfg)
	}
}

// TestScanIAMTargetStateOverlay confirms a directory scan overlaid with
// --state picks up the state's real, already-resolved attributes (a
// resolved arn here) for a resource whose identifier a static HCL scan
// alone can never know — the direct answer to the type-only fallback's own
// advice to use an already-deployed state.
func TestScanIAMTargetStateOverlay(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`
resource "aws_instance" "web" {
  instance_type = "t3.micro"
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dir, "terraform.tfstate")
	state := `{
		"version": 4,
		"resources": [
			{"mode": "managed", "type": "aws_instance", "name": "web", "instances": [
				{"attributes": {"arn": "arn:aws:ec2:us-east-1:111122223333:instance/i-0123456789abcdef0"}}
			]}
		]
	}`
	if err := os.WriteFile(statePath, []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}

	scan, err := scanIAMTarget(dir, "", statePath)
	if err != nil {
		t.Fatalf("scanIAMTarget: %v", err)
	}
	inst := mustInstanceCmd(t, scan, "aws_instance")
	if got := inst.Attrs["arn"]; got != "arn:aws:ec2:us-east-1:111122223333:instance/i-0123456789abcdef0" {
		t.Errorf("expected the --state overlay's resolved arn, got %q (attrs: %v)", got, inst.Attrs)
	}
}

func mustInstanceCmd(t *testing.T, scan iam.ScanResult, tfType string) iam.ResourceInstance {
	t.Helper()
	inst, ok := scan.Instance(tfType)
	if !ok {
		t.Fatalf("no instance of type %q in scan; have %v", tfType, scan.Instances)
	}
	return inst
}

// TestIAMScopingByTier walks the CLI seam: scan a fixture, then build the
// policy the way runIAM does for each tier — Free stays Resource:"*" with a
// nudge, Roots narrows it to the declared bucket ARN with the account/region
// flags filled in.
func TestIAMScopingByTier(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`
resource "aws_s3_bucket" "assets" {
  bucket = "cct-demo-assets"
}
resource "aws_iam_role" "deployer" {
  name = "cct-deployer"
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	scan, err := scanIAMTarget(dir, "", "")
	if err != nil {
		t.Fatalf("scanIAMTarget: %v", err)
	}
	result := iam.LookupInstances(scan.Instances)

	t.Run("free", func(t *testing.T) {
		withTempHome(t)
		setLicenseTier(t, false)
		doc := iam.Build(result.Actions)
		raw, _ := json.Marshal(doc)
		if !strings.Contains(string(raw), `"Resource":"*"`) || strings.Count(string(raw), `"Effect"`) != 1 {
			t.Fatalf("Free must stay a single Resource:\"*\" statement; got %s", raw)
		}
		var b bytes.Buffer
		renderScopeStatus(&b, nil, countScopableInstances(result))
		if !strings.Contains(b.String(), "Roots narrows it") {
			t.Errorf("expected Free upgrade nudge, got %q", b.String())
		}
	})

	t.Run("pro", func(t *testing.T) {
		// Active edition: buildIAMPolicy hands the scan result and the
		// --account-id / --region flags to the edition's scoper and uses
		// its document as is (the scoping itself is the edition's, and
		// tested there).
		scoper := &recordingScoper{}
		prev := edition.Swap(scopingEdition{Edition: edition.Current(), scoper: scoper})
		defer edition.Swap(prev)
		b, err := buildIAMPolicy(dir, "", "", "111122223333", "eu-west-1")
		if err != nil {
			t.Fatalf("buildIAMPolicy: %v", err)
		}
		if scoper.calls != 1 || scoper.opts.AccountID != "111122223333" || scoper.opts.Region != "eu-west-1" {
			t.Fatalf("scoper called %d time(s) with %+v, want once with the account/region flags", scoper.calls, scoper.opts)
		}
		if len(b.doc.Statements) != 1 || b.doc.Statements[0].Resource[0] != "arn:test:scoped" {
			t.Errorf("doc = %+v, want the scoper's document", b.doc)
		}
	})
}

func TestParseIAMCLIRejectsUnknownOutputFormat(t *testing.T) {
	_, ok := parseIAMCLI([]string{"./infra", "--output", "yaml"})
	if ok {
		t.Fatal("expected parseIAMCLI to reject an unknown --output format")
	}
}

// TestWritePrivescSidecar checks the companion-file naming and content: a
// policy at deployer-policy.json gets its review at deployer-policy.privesc.txt
// (extension swapped, not appended), and the block names the technique.
func TestWritePrivescSidecar(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "deployer-policy.json")

	findings := iam.DetectPrivesc(iam.Lookup(map[string]iam.Action{
		"aws_lambda_function": iam.ActionAll,
		"aws_iam_role":        iam.ActionAll,
	}))
	if len(findings) == 0 {
		t.Fatal("fixture produced no findings — test can't exercise the sidecar")
	}

	got, err := writePrivescSidecar(policyPath, findings)
	if err != nil {
		t.Fatalf("writePrivescSidecar: %v", err)
	}
	want := filepath.Join(dir, "deployer-policy.privesc.txt")
	if got != want {
		t.Errorf("sidecar path = %q, want %q", got, want)
	}

	body, err := os.ReadFile(got)
	if err != nil {
		t.Fatalf("reading sidecar: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, "deployer-policy.json") {
		t.Errorf("sidecar should reference the policy file it belongs to; got:\n%s", text)
	}
	if !strings.Contains(text, "Privilege-escalation review") {
		t.Errorf("sidecar missing the review block; got:\n%s", text)
	}
	if !strings.Contains(text, "PassExistingRoleToNewLambdaThenInvoke") {
		t.Errorf("sidecar missing the expected technique; got:\n%s", text)
	}
}

// scopingEdition is an Active edition whose IAM scoper is scoper.
type scopingEdition struct {
	edition.Edition
	scoper *recordingScoper
}

func (scopingEdition) Active() bool             { return true }
func (e scopingEdition) IAM() edition.IAMScoper { return e.scoper }

// recordingScoper records what it was asked to scope and returns a fixed
// one-statement document.
type recordingScoper struct {
	calls int
	opts  iam.ARNOptions
}

func (r *recordingScoper) Scope(_ iam.Result, opts iam.ARNOptions) (iam.Document, []iam.ScopeNote) {
	r.calls++
	r.opts = opts
	return iam.Document{Version: "2012-10-17", Statements: []iam.Statement{{Effect: "Allow", Action: []string{"s3:GetObject"}, Resource: []string{"arn:test:scoped"}}}}, nil
}

func (r *recordingScoper) Scopable(iam.Result) int { return 0 }

func (r *recordingScoper) Review([]iam.DeclaredPolicy, iam.ReviewOptions) []iam.CostFinding {
	return nil
}

// TestIAMRejectsCostFilesClearly: pointing iam at CloudCostTree's own cost
// YAML says what it is and what iam reads instead; any other unknown file
// lists the accepted inputs.
func TestIAMRejectsCostFilesClearly(t *testing.T) {
	dir := t.TempDir()
	own := filepath.Join(dir, "aws-basic.yaml")
	if err := os.WriteFile(own, []byte("name: x\nprovider: aws\nregion: us-east-1\nresources:\n  - type: ec2\n    name: web\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := scanIAMTarget(own, "", "")
	if err == nil || !strings.Contains(err.Error(), "is a CloudCostTree cost file, not infrastructure code") || !strings.Contains(err.Error(), "Terraform/OpenTofu directory") {
		t.Errorf("own cost file: err = %v, want the cost-file explanation and the accepted inputs", err)
	}
	other := filepath.Join(dir, "notes.json")
	if err := os.WriteFile(other, []byte(`{"hello": "world"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = scanIAMTarget(other, "", "")
	if err == nil || !strings.Contains(err.Error(), "isn't an input 'iam' can read") || strings.Contains(err.Error(), "cost file") {
		t.Errorf("unknown file: err = %v, want the accepted-inputs message", err)
	}
}

// --split writes one file per managed policy, so it needs --output json and
// a -o path to name them after.
func TestParseIAMCLISplit(t *testing.T) {
	cfg, ok := parseIAMCLI([]string{"./infra", "--output", "json", "-o", "p.json", "--split"})
	if !ok || !cfg.iamSplit {
		t.Fatalf("--split with json and -o: ok=%v iamSplit=%v", ok, cfg.iamSplit)
	}
	for _, args := range [][]string{
		{"./infra", "--split"},
		{"./infra", "--output", "json", "--split"},
		{"./infra", "-o", "p.txt", "--split"},
	} {
		if _, ok := parseIAMCLI(args); ok {
			t.Errorf("%v: accepted", args)
		}
	}
}
