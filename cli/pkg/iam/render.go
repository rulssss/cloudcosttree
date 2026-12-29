package iam

import (
	"fmt"
	"io"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
)

// RenderText writes result as a human-readable report grouped by AWS
// service, with a warning section for resource types no mapping was found
// for (either no Mappings entry at all, or — for CloudFormation/Pulumi
// input — no translation table entry; both surface identically to the
// caller as Result.Unmapped and are rendered the same way here).
func RenderText(w io.Writer, result Result, source string) {
	fmt.Fprintf(w, "%s\n\n", i18n.T("IAM permissions required for: %s", source))

	if len(result.Actions) == 0 {
		fmt.Fprintln(w, i18n.T("No mapped resource types found — nothing to report."))
	} else {
		grouped := GroupByService(result.Actions)
		for _, svc := range SortedServices(grouped) {
			fmt.Fprintf(w, "%s:\n", svc)
			for _, action := range grouped[svc] {
				fmt.Fprintf(w, "  %s\n", action)
			}
			fmt.Fprintln(w)
		}
	}

	if len(result.Unmapped) > 0 {
		fmt.Fprintln(w, i18n.T("Unmapped resource and data source types (no known IAM actions — review manually):"))
		for _, t := range result.Unmapped {
			fmt.Fprintf(w, "  - %s\n", t)
		}
	}
}

// RenderPrivesc writes the privilege-escalation review block: the
// techniques the generated policy's action set enables, each naming the
// exact actions and the input resource types that pulled them in. Writes
// nothing when findings is empty. Used for both output modes — appended to
// the text report, and sent to stderr for JSON mode (a "Warnings" key
// inside the policy document itself makes it fail `aws iam create-policy`
// validation, so the policy JSON stays a clean, attachable document).
func RenderPrivesc(w io.Writer, findings []PrivescFinding) {
	if len(findings) == 0 {
		return
	}

	fmt.Fprintln(w)
	fmt.Fprintln(w, strings.Repeat("─", 72))
	fmt.Fprintln(w, "⚠  "+i18n.T("Privilege-escalation review"))
	fmt.Fprintln(w, strings.Repeat("─", 72))
	for _, line := range textwidth.Wrap(i18n.T("The Action list below includes combinations that let whoever holds this "+
		"policy escalate privilege. This is about the actions themselves, not the "+
		"Resource scoping, and it is expected for a deployer that manages IAM or "+
		"passes roles to compute. Before attaching this policy, restrict who/what "+
		"can assume the deployer identity. On Roots, Resource is already scoped to "+
		"the ARNs this deployment declares; on Free it is \"*\", so narrow it too."), 73) {
		fmt.Fprintln(w, line)
	}
	fmt.Fprintln(w)

	actions, from, reference := i18n.T("actions:"), i18n.T("from:"), i18n.T("reference:")
	col := max(textwidth.Of(actions), textwidth.Of(from), textwidth.Of(reference)) + 1
	severity := map[PrivescSeverity]string{PrivescHigh: i18n.T("HIGH"), PrivescNotable: i18n.T("NOTABLE")}
	for _, f := range findings {
		fmt.Fprintf(w, "  [%s] %s\n", severity[f.Severity], f.Method)
		fmt.Fprintf(w, "        %s\n", i18n.Text(f.Summary))
		fmt.Fprintf(w, "        %s%s\n", textwidth.PadRight(actions, col), strings.Join(f.Actions, ", "))
		if len(f.Resources) > 0 {
			fmt.Fprintf(w, "        %s%s\n", textwidth.PadRight(from, col), strings.Join(f.Resources, ", "))
		}
		fmt.Fprintf(w, "        %s%s\n", textwidth.PadRight(reference, col), f.Reference)
		fmt.Fprintln(w)
	}
}
