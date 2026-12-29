// Package ci provides the small set of primitives the "cloudcosttree ci"
// command group (see cmd/cloudcosttree/ci.go) and the rest of the CLI share
// to behave well inside a CI/CD pipeline: detecting that we're running in
// one, writing to GitHub's Step Summary, emitting GitHub Actions
// annotations, and mapping policy violations to the exit-code convention CI
// gates check (0 clean, 1 warning-only, 2 blocking).
package ci

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/policy"
)

// vendorEnvVars are set unconditionally (to any non-empty value, unlike the
// generic CI=true convention) by CI systems that don't set CI itself, or
// where relying on CI=true alone would be fragile.
var vendorEnvVars = []string{
	"GITHUB_ACTIONS", // GitHub Actions
	"GITLAB_CI",      // GitLab CI
	"TF_BUILD",       // Azure Pipelines
	"JENKINS_URL",    // Jenkins
	"CIRCLECI",       // CircleCI
	"BUILDKITE",      // Buildkite
}

// Detected reports whether the process looks like it's running inside a CI
// system: the generic CI=true convention (GitHub Actions, GitLab CI,
// Travis, and most others set this), or one of a handful of vendor-specific
// variables for systems that don't.
func Detected() bool {
	if truthy(os.Getenv("CI")) {
		return true
	}
	for _, name := range vendorEnvVars {
		if os.Getenv(name) != "" {
			return true
		}
	}
	return false
}

// IsGitHubActions reports whether we're specifically running as a GitHub
// Actions step — gates behavior (like printing workflow-command
// annotations) that only GitHub's runner logs know how to interpret.
func IsGitHubActions() bool {
	return truthy(os.Getenv("GITHUB_ACTIONS"))
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "t", "true", "yes":
		return true
	default:
		return false
	}
}

// DisableColor reports whether ANSI colors should be suppressed: either the
// NO_COLOR convention (https://no-color.org — any non-empty value disables,
// per spec) is set, or we're running in a detected CI system, where ANSI
// escape codes usually just show up as raw "\033[31m" noise in the logs
// instead of being rendered.
func DisableColor() bool {
	if _, set := os.LookupEnv("NO_COLOR"); set {
		return true
	}
	return Detected()
}

// StepSummaryPath returns the path GitHub Actions wants job-step markdown
// summaries appended to (empty outside GitHub Actions, or if the runner
// didn't set it).
func StepSummaryPath() string {
	return os.Getenv("GITHUB_STEP_SUMMARY")
}

// AppendStepSummary appends markdown to the GitHub Step Summary file
// (GITHUB_STEP_SUMMARY). It's a no-op, returning a nil error, when that
// variable isn't set — callers can call this unconditionally on every
// platform instead of checking IsGitHubActions() first.
func AppendStepSummary(markdown string) error {
	path := StepSummaryPath()
	if path == "" {
		return nil
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return i18n.Errorf("could not open GitHub step summary %s: %w", path, err)
	}
	defer f.Close()

	if _, err := io.WriteString(f, markdown); err != nil {
		return i18n.Errorf("could not write GitHub step summary: %w", err)
	}
	if !strings.HasSuffix(markdown, "\n") {
		if _, err := io.WriteString(f, "\n"); err != nil {
			return i18n.Errorf("could not write GitHub step summary: %w", err)
		}
	}
	return nil
}

// Exit codes shared by "ci check" and "ci diff": the convention a PR
// workflow gates on (a plain "warn" policy shouldn't block a merge the way
// an "error"/"deny" one should, but should still surface as a non-clean run
// rather than silently reporting green).
const (
	ExitSuccess  = 0
	ExitWarning  = 1
	ExitBlocking = 2
)

// ExitCode maps a policy evaluation result to the exit-code convention
// above: 0 when there are no violations at all, 2 when any violation is
// blocking (action "error"/"deny"), 1 when there are violations but all of
// them are the non-blocking "warn" action.
func ExitCode(violations []policy.Violation) int {
	if len(violations) == 0 {
		return ExitSuccess
	}
	for _, v := range violations {
		if v.Blocking() {
			return ExitBlocking
		}
	}
	return ExitWarning
}

// Status renders an ExitCode result as the short machine-readable string
// used in "ci check"/"ci diff" JSON output.
func Status(code int) string {
	switch code {
	case ExitSuccess:
		return "success"
	case ExitWarning:
		return "warning"
	default:
		return "failure"
	}
}

// PrintAnnotations writes one GitHub Actions workflow-command annotation
// (a "::warning ...::" or "::error ...::" line — see
// https://docs.github.com/actions/using-workflows/workflow-commands-for-github-actions)
// per violation to w: a blocking violation (action "error"/"deny") becomes
// an "error" annotation, a "warn" one becomes a "warning" annotation. Only
// meaningful when GitHub Actions is actually scanning the step's log for
// these (see IsGitHubActions) — on other systems they're inert text, so
// callers gate this on that check. GitHub recognizes workflow commands on
// either stream, so callers are free to pass os.Stderr to keep stdout
// reserved for a machine-parseable primary result (see cmd/cloudcosttree's
// "ci check"/"ci diff"). file, when non-empty (e.g. the infrastructure file
// analyzed), anchors the annotation to that file in the PR's "Files
// changed" tab; pass "" to omit it.
func PrintAnnotations(w io.Writer, violations []policy.Violation, file string) {
	for _, v := range violations {
		level := "warning"
		if v.Blocking() {
			level = "error"
		}

		title := fmt.Sprintf("CloudCostTree: %s", v.Policy.Name)
		message := violationMessage(v)

		if file != "" {
			fmt.Fprintf(w, "::%s file=%s,title=%s::%s\n", level, escapeProperty(file), escapeProperty(title), escapeData(message))
		} else {
			fmt.Fprintf(w, "::%s title=%s::%s\n", level, escapeProperty(title), escapeData(message))
		}
	}
}

func violationMessage(v policy.Violation) string {
	label := v.ResourceName
	if v.ModulePath != "" {
		label = fmt.Sprintf("%s (%s)", label, v.ModulePath)
	}
	return fmt.Sprintf("[%s] %s - %s", strings.ToUpper(v.Policy.Severity), label, forTeam(func() string { return i18n.Tr(v.Detail) }))
}

// escapeData/escapeProperty apply GitHub's documented workflow-command
// percent-escaping for a command's data segment vs. its property values
// (properties additionally escape ':' and ',', which delimit them) — an
// unescaped newline or ':' in a violation's Detail would otherwise corrupt
// or truncate the annotation.
func escapeData(s string) string {
	r := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	return r.Replace(s)
}

func escapeProperty(s string) string {
	r := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
	return r.Replace(s)
}
