package ci

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// clearCIEnv unsets every environment variable Detected/DisableColor/
// StepSummaryPath/IsGitHubActions read, so each test starts from a clean
// "not in CI" slate regardless of what's actually set in the process running
// go test (which is itself frequently a CI system).
func clearCIEnv(t *testing.T) {
	t.Helper()
	for _, name := range append([]string{"CI", "NO_COLOR", "GITHUB_STEP_SUMMARY"}, vendorEnvVars...) {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
}

func TestDetectedFalseWithNoEnvSet(t *testing.T) {
	clearCIEnv(t)
	if Detected() {
		t.Error("Detected() = true, want false with no CI env vars set")
	}
}

func TestDetectedTrueViaGenericCIVar(t *testing.T) {
	clearCIEnv(t)
	t.Setenv("CI", "true")
	if !Detected() {
		t.Error("Detected() = false, want true with CI=true")
	}
}

func TestDetectedTrueViaVendorVar(t *testing.T) {
	for _, name := range vendorEnvVars {
		t.Run(name, func(t *testing.T) {
			clearCIEnv(t)
			t.Setenv(name, "anything")
			if !Detected() {
				t.Errorf("Detected() = false, want true with %s set", name)
			}
		})
	}
}

func TestTruthyVariants(t *testing.T) {
	truthyValues := []string{"1", "t", "true", "TRUE", " true ", "yes", "Yes"}
	for _, v := range truthyValues {
		if !truthy(v) {
			t.Errorf("truthy(%q) = false, want true", v)
		}
	}

	falsyValues := []string{"", "0", "f", "false", "no", "on", "garbage"}
	for _, v := range falsyValues {
		if truthy(v) {
			t.Errorf("truthy(%q) = true, want false", v)
		}
	}
}

func TestIsGitHubActions(t *testing.T) {
	clearCIEnv(t)
	if IsGitHubActions() {
		t.Error("IsGitHubActions() = true, want false with GITHUB_ACTIONS unset")
	}

	t.Setenv("GITHUB_ACTIONS", "true")
	if !IsGitHubActions() {
		t.Error("IsGitHubActions() = false, want true with GITHUB_ACTIONS=true")
	}
}

func TestDisableColorViaNoColor(t *testing.T) {
	clearCIEnv(t)
	// NO_COLOR disables regardless of its value, per https://no-color.org —
	// even an empty string, as long as the variable is set at all.
	t.Setenv("NO_COLOR", "")
	if !DisableColor() {
		t.Error("DisableColor() = false, want true with NO_COLOR set (even empty)")
	}
}

func TestDisableColorViaDetectedCI(t *testing.T) {
	clearCIEnv(t)
	t.Setenv("CI", "true")
	if !DisableColor() {
		t.Error("DisableColor() = false, want true when running in a detected CI system")
	}
}

func TestDisableColorFalseOutsideCIWithoutNoColor(t *testing.T) {
	clearCIEnv(t)
	if DisableColor() {
		t.Error("DisableColor() = true, want false outside CI with NO_COLOR unset")
	}
}

func TestStepSummaryPath(t *testing.T) {
	clearCIEnv(t)
	if got := StepSummaryPath(); got != "" {
		t.Errorf("StepSummaryPath() = %q, want empty with GITHUB_STEP_SUMMARY unset", got)
	}

	t.Setenv("GITHUB_STEP_SUMMARY", "/tmp/summary.md")
	if got := StepSummaryPath(); got != "/tmp/summary.md" {
		t.Errorf("StepSummaryPath() = %q, want /tmp/summary.md", got)
	}
}

func TestAppendStepSummaryNoopWithoutEnv(t *testing.T) {
	clearCIEnv(t)
	if err := AppendStepSummary("## hello"); err != nil {
		t.Fatalf("AppendStepSummary() = %v, want nil when GITHUB_STEP_SUMMARY is unset", err)
	}
}

func TestAppendStepSummaryWritesAndAppends(t *testing.T) {
	clearCIEnv(t)
	path := filepath.Join(t.TempDir(), "summary.md")
	t.Setenv("GITHUB_STEP_SUMMARY", path)

	if err := AppendStepSummary("first"); err != nil {
		t.Fatalf("AppendStepSummary(first): %v", err)
	}
	if err := AppendStepSummary("second\n"); err != nil {
		t.Fatalf("AppendStepSummary(second): %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read summary file: %v", err)
	}
	want := "first\nsecond\n"
	if string(got) != want {
		t.Errorf("summary file = %q, want %q", got, want)
	}
}

func TestAppendStepSummaryMissingDirErrors(t *testing.T) {
	clearCIEnv(t)
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(t.TempDir(), "no-such-dir", "summary.md"))
	if err := AppendStepSummary("x"); err == nil {
		t.Error("AppendStepSummary() = nil error, want an error when the parent directory doesn't exist")
	}
}

func warnPolicy() policy.Policy {
	return policy.Policy{Name: "tag check", Action: policy.ActionWarn, Severity: policy.SeverityLow}
}

func blockingPolicy() policy.Policy {
	return policy.Policy{Name: "cost cap", Action: policy.ActionError, Severity: policy.SeverityCritical}
}

func TestExitCodeNoViolations(t *testing.T) {
	if got := ExitCode(nil); got != ExitSuccess {
		t.Errorf("ExitCode(nil) = %d, want ExitSuccess", got)
	}
}

func TestExitCodeWarningOnly(t *testing.T) {
	violations := []policy.Violation{{Policy: warnPolicy()}}
	if got := ExitCode(violations); got != ExitWarning {
		t.Errorf("ExitCode(warn-only) = %d, want ExitWarning", got)
	}
}

func TestExitCodeBlocking(t *testing.T) {
	violations := []policy.Violation{{Policy: warnPolicy()}, {Policy: blockingPolicy()}}
	if got := ExitCode(violations); got != ExitBlocking {
		t.Errorf("ExitCode(mixed) = %d, want ExitBlocking when any violation is blocking", got)
	}
}

func TestStatus(t *testing.T) {
	cases := map[int]string{
		ExitSuccess:  "success",
		ExitWarning:  "warning",
		ExitBlocking: "failure",
		99:           "failure",
	}
	for code, want := range cases {
		if got := Status(code); got != want {
			t.Errorf("Status(%d) = %q, want %q", code, got, want)
		}
	}
}

func TestPrintAnnotationsWithFile(t *testing.T) {
	violations := []policy.Violation{
		{Policy: warnPolicy(), ResourceName: "aws_s3_bucket.data", Detail: "Missing: Owner tag"},
		{Policy: blockingPolicy(), ResourceName: "aws_instance.web", ModulePath: "module.app", Detail: "$500/month"},
	}

	var buf bytes.Buffer
	PrintAnnotations(&buf, violations, "main.tf")
	out := buf.String()

	wantLines := []string{
		"::warning file=main.tf,title=CloudCostTree%3A tag check::[LOW] aws_s3_bucket.data - Missing: Owner tag\n",
		"::error file=main.tf,title=CloudCostTree%3A cost cap::[CRITICAL] aws_instance.web (module.app) - $500/month\n",
	}
	for _, want := range wantLines {
		if !bytes.Contains(buf.Bytes(), []byte(want)) {
			t.Errorf("output %q does not contain expected line %q", out, want)
		}
	}
}

func TestPrintAnnotationsWithoutFile(t *testing.T) {
	violations := []policy.Violation{{Policy: warnPolicy(), ResourceName: "aws_instance.web", Detail: "generic name"}}

	var buf bytes.Buffer
	PrintAnnotations(&buf, violations, "")
	want := "::warning title=CloudCostTree%3A tag check::[LOW] aws_instance.web - generic name\n"
	if buf.String() != want {
		t.Errorf("PrintAnnotations output = %q, want %q", buf.String(), want)
	}
}

func TestPrintAnnotationsEscapesReservedCharacters(t *testing.T) {
	violations := []policy.Violation{{
		Policy:       policy.Policy{Name: "weird: name, here", Action: policy.ActionWarn, Severity: policy.SeverityLow},
		ResourceName: "aws_instance.web",
		Detail:       "line one\r\nline two: with, commas% percent",
	}}

	var buf bytes.Buffer
	PrintAnnotations(&buf, violations, "path:with,comma")
	out := buf.String()

	// Property segments (file=, title=) escape %, \r, \n, ':' and ','.
	if !bytes.Contains([]byte(out), []byte("file=path%3Awith%2Ccomma")) {
		t.Errorf("output %q missing escaped file property", out)
	}
	if !bytes.Contains([]byte(out), []byte("title=CloudCostTree%3A weird%3A name%2C here")) {
		t.Errorf("output %q missing escaped title property", out)
	}
	// The data segment (message) only escapes %, \r, \n — ':' and ',' pass through raw.
	if !bytes.Contains([]byte(out), []byte("line one%0D%0Aline two: with, commas%25 percent")) {
		t.Errorf("output %q missing escaped data segment", out)
	}
}
