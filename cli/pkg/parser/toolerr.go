package parser

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// debugEnabled reports whether CLOUDCOSTTREE_DEBUG is set: then a failed
// external tool's error carries its full log instead of a summary.
func debugEnabled() bool { return strings.TrimSpace(os.Getenv("CLOUDCOSTTREE_DEBUG")) != "" }

// toolError is a failed terragrunt/atmos/terraform invocation. Error() is
// short — the command and the lines that say what went wrong — so the real
// cause isn't buried in hundreds of lines of progress output; the full log
// stays available to the failure classifiers (isAWSAuthFailure, ...) and is
// printed with CLOUDCOSTTREE_DEBUG set.
type toolError struct {
	cmd    string // e.g. "terragrunt run --all plan ..."
	err    error  // the exec error (exit status)
	output string // full combined output, trimmed
}

func (e *toolError) Error() string     { return e.text(i18n.Source) }
func (e *toolError) Localized() string { return e.text(i18n.Here) }

func (e *toolError) text(p i18n.Printer) string {
	if e.output == "" {
		return p.Say("%s failed: %v", e.cmd, e.err)
	}
	if debugEnabled() {
		return p.Say("%s failed: %v: %s", e.cmd, e.err, e.output)
	}
	return p.Say("%s failed (%v):\n%s\n(set CLOUDCOSTTREE_DEBUG=1 to see the full log)", e.cmd, e.err, summarizeToolOutput(e.output))
}

func (e *toolError) Unwrap() error { return e.err }

// fullErrorText is err's complete text, including a wrapped toolError's
// full log — what the failure classifiers must search, since the summary
// Error() shows may have dropped the line they look for.
func fullErrorText(err error) string {
	text := err.Error()
	var te *toolError
	if errors.As(err, &te) && te.output != "" && !strings.Contains(text, te.output) {
		text += "\n" + te.output
	}
	return text
}

var (
	ansiEscape = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	// a leading log clock: "13:07:26.389 " (Terragrunt) or an ISO time.
	logClock = regexp.MustCompile(`^(\d{2}:\d{2}:\d{2}(\.\d+)?|\d{4}-\d{2}-\d{2}T[0-9:.]+Z?)\s+`)
	// what to keep: Terragrunt/Atmos ERROR records, their "* cause" bullet
	// lines, and Terraform's "Error: ..." headlines (boxed or not).
	errorLine = regexp.MustCompile(`^(ERROR\b|\* |(│\s*)?Error:)`)
	// runs of spaces left where color codes were stripped ("ERROR  Run").
	spaceRun = regexp.MustCompile(`\s{2,}`)
)

// maxSummaryLines caps a tool failure summary.
const maxSummaryLines = 8

// summarizeToolOutput reduces a failed tool's log to the lines that say what
// went wrong: color codes and log clocks stripped, ERROR records / "* "
// cause bullets / "Error:" headlines kept, exact repeats dropped (Terragrunt
// prints its error list twice), capped at maxSummaryLines. With no such
// line, the last few lines of the log.
func summarizeToolOutput(output string) string {
	var all, kept []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(logClock.ReplaceAllString(strings.TrimSpace(ansiEscape.ReplaceAllString(raw, "")), ""))
		line = spaceRun.ReplaceAllString(line, " ")
		if line == "" {
			continue
		}
		all = append(all, line)
		if !errorLine.MatchString(line) || seen[line] {
			continue
		}
		seen[line] = true
		kept = append(kept, line)
	}
	if len(kept) == 0 {
		kept = all
		if len(kept) > maxSummaryLines {
			kept = kept[len(kept)-maxSummaryLines:]
		}
	}
	if len(kept) > maxSummaryLines {
		more := len(kept) - maxSummaryLines
		kept = append(kept[:maxSummaryLines], fmt.Sprintf("... and %d more", more))
	}
	for i := range kept {
		kept[i] = "  " + kept[i]
	}
	return strings.Join(kept, "\n")
}

// debugDetail is ": <err>" with CLOUDCOSTTREE_DEBUG set, "" otherwise — for
// warnings whose one-line text already says what happened.
func debugDetail(err error) string {
	if !debugEnabled() || err == nil {
		return ""
	}
	return ": " + fullErrorText(err)
}
