package parser

import (
	"errors"
	"strings"
	"testing"
)

// A trimmed Terragrunt failure log, as captured from a real run: progress
// lines with color codes and clocks, and the error list printed twice.
const sampleTerragruntLog = "\x1b[90m13:07:26.389\x1b[m \x1b[32mINFO  \x1b[m The following units will be run\n" +
	"\x1b[90m13:07:26.392\x1b[m \x1b[32mINFO  \x1b[m [live/dev/storage] Downloading Terraform configurations\n" +
	"\x1b[90m13:07:27.001\x1b[m \x1b[31mERROR \x1b[m Run failed: 2 errors occurred:\n" +
	"* Found remote_state settings in live/dev/storage/terragrunt.hcl but no backend block\n" +
	"* Found remote_state settings in live/prod/storage/terragrunt.hcl but no backend block\n" +
	"\x1b[90m13:07:27.002\x1b[m \x1b[32mINFO  \x1b[m TIP (debugging-docs): see the docs\n" +
	"\x1b[90m13:07:27.003\x1b[m \x1b[31mERROR \x1b[m 2 errors occurred:\n" +
	"* Found remote_state settings in live/dev/storage/terragrunt.hcl but no backend block\n" +
	"* Found remote_state settings in live/prod/storage/terragrunt.hcl but no backend block\n"

// TestToolErrorSummarizesTheLog: a failed tool shows its ERROR lines and
// causes once each, without color codes, clocks or progress noise; the full
// log only with CLOUDCOSTTREE_DEBUG.
func TestToolErrorSummarizesTheLog(t *testing.T) {
	t.Setenv("CLOUDCOSTTREE_DEBUG", "")
	err := &toolError{cmd: "terragrunt run --all plan", err: errors.New("exit status 1"), output: sampleTerragruntLog}
	msg := err.Error()
	for _, want := range []string{"terragrunt run --all plan failed (exit status 1)", "ERROR Run failed: 2 errors occurred:", "* Found remote_state settings in live/prod/storage/terragrunt.hcl", "CLOUDCOSTTREE_DEBUG=1"} {
		if !strings.Contains(msg, want) {
			t.Errorf("summary missing %q:\n%s", want, msg)
		}
	}
	for _, noise := range []string{"\x1b[", "13:07:", "Downloading Terraform configurations", "TIP (debugging-docs)"} {
		if strings.Contains(msg, noise) {
			t.Errorf("summary still contains %q:\n%s", noise, msg)
		}
	}
	if n := strings.Count(msg, "live/dev/storage/terragrunt.hcl"); n != 1 {
		t.Errorf("repeated cause shown %d times, want once:\n%s", n, msg)
	}
	t.Setenv("CLOUDCOSTTREE_DEBUG", "1")
	if !strings.Contains(err.Error(), "Downloading Terraform configurations") {
		t.Error("with CLOUDCOSTTREE_DEBUG the full log must be shown")
	}
}

// TestFailureClassifiersSeeTheFullLog: summarizing the message must not
// hide the line isAWSAuthFailure / isTerragruntSyntaxRejection look for.
func TestFailureClassifiersSeeTheFullLog(t *testing.T) {
	t.Setenv("CLOUDCOSTTREE_DEBUG", "")
	auth := &toolError{cmd: "terragrunt run --all plan", err: errors.New("exit status 1"),
		output: "INFO lots of progress\n│ Error: No valid credential sources found\nINFO more progress"}
	if !isAWSAuthFailure(auth) {
		t.Error("isAWSAuthFailure missed a credential failure inside the tool log")
	}
	syntax := &toolError{cmd: "terragrunt run-all plan", err: errors.New("exit status 1"),
		output: "INFO starting\nunknown command \"run-all\" for terragrunt\nINFO done"}
	if !isTerragruntSyntaxRejection(syntax) {
		t.Error("isTerragruntSyntaxRejection missed a rejection inside the tool log")
	}
}
