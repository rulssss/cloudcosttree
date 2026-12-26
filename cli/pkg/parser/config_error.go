package parser

import (
	"fmt"
	"path/filepath"
	"strings"
)

// TerraformConfigError is returned by runTerraformPlan when the AWS
// provider had no usable credentials, the credential-free fallback got past
// authentication, and Terraform still could not plan because the
// configuration itself is invalid (e.g. a module output that is a list fed
// into a string variable, a failed `validation` block, a missing required
// argument). Nothing about credentials or `data` sources is involved:
// terraform plan fails the same way with valid credentials, so Error()
// shows Terraform's own diagnostic (with its file and line) and says so.
type TerraformConfigError struct {
	AuthFailure string // the original credentials failure, one line
	Dir         string // the directory that was planned
	Err         error  // the fallback plan's raw error
	// Binary is the command that planned: "terraform" (also when empty)
	// or "tofu", so the message names the tool the user actually runs.
	Binary string
}

// toolWords are the product name, command and config-file wording for
// e.Binary.
func (e *TerraformConfigError) toolWords() (product, command, files string) {
	if e.Binary == "tofu" {
		return "OpenTofu", "tofu", ".tf/.tofu files"
	}
	return "Terraform", "terraform", ".tf files"
}

func (e *TerraformConfigError) Unwrap() error { return e.Err }

// maxConfigDiagnosticLines bounds the Terraform diagnostic quoted in
// Error(), so a config with dozens of errors doesn't print a wall.
const maxConfigDiagnosticLines = 30

func (e *TerraformConfigError) Error() string {
	product, command, files := e.toolWords()
	var b strings.Builder
	fmt.Fprintf(&b, "%s can't plan this configuration: it has an error in its %s. This is not an AWS credentials problem; %s plan fails the same way with valid credentials.\n\n", product, files, command)
	fmt.Fprintf(&b, "%s reports:\n\n", product)
	diag := terraformDiagnostics(e.Err.Error())
	lines := strings.Split(diag, "\n")
	if len(lines) > maxConfigDiagnosticLines {
		hidden := len(lines) - maxConfigDiagnosticLines
		lines = append(lines[:maxConfigDiagnosticLines], fmt.Sprintf("... (%d more lines)", hidden))
	}
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString("  " + l + "\n")
	}
	fmt.Fprintf(&b, "\nFix that in your %s and run again", files)
	if e.Dir != "" {
		dir := e.Dir
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		fmt.Fprintf(&b, " (%s validate in %s shows the same error)", command, dir)
	}
	b.WriteString(".")
	if e.AuthFailure != "" {
		fmt.Fprintf(&b, "\n\nSeparately, %s. CloudCostTree works around that with a credential-free preview, so it is not what blocks this file.", authFailureReason(e.AuthFailure))
	}
	return b.String()
}

// terraformDiagnostics returns Terraform's error blocks from a failed
// command's combined output: everything from the first "Error: " line on
// (the plan listing printed before it is dropped). Falls back to the whole
// message when no such line exists.
func terraformDiagnostics(msg string) string {
	start := -1
	if strings.HasPrefix(msg, "Error: ") {
		start = 0
	} else if i := strings.Index(msg, "\nError: "); i != -1 {
		start = i + 1
	}
	if start == -1 {
		return strings.TrimSpace(msg)
	}
	return strings.TrimSpace(msg[start:])
}

// isAWSAPICallFailure reports whether a failed plan's output contains an
// AWS API call that failed (the AWS SDK's "operation error ..." /
// "api error ..." text, or the auth error codes a throwaway key gets
// back). A failure without any of these never reached AWS, so it comes
// from the configuration itself.
func isAWSAPICallFailure(msg string) bool {
	for _, marker := range []string{
		"operation error ",
		"api error ",
		"https response error",
		"AuthFailure",
		"InvalidClientTokenId",
		"UnrecognizedClientException",
		"SignatureDoesNotMatch",
		"No valid credential sources found",
		"Cannot assume IAM Role",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// isTerraformConfigFailure reports whether a failed plan's output is
// Terraform rejecting the configuration itself: it carries Terraform
// diagnostics ("Error: ...") and no AWS API call failed.
func isTerraformConfigFailure(msg string) bool {
	hasDiag := strings.HasPrefix(msg, "Error: ") || strings.Contains(msg, "\nError: ")
	return hasDiag && !isAWSAPICallFailure(msg)
}
