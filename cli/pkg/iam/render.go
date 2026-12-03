package iam

import (
	"fmt"
	"io"
	"strings"
)

// RenderText writes result as a human-readable report grouped by AWS
// service, with a warning section for resource types no mapping was found
// for (either no Mappings entry at all, or — for CloudFormation/Pulumi
// input — no translation table entry; both surface identically to the
// caller as Result.Unmapped and are rendered the same way here).
func RenderText(w io.Writer, result Result, source string) {
	fmt.Fprintf(w, "IAM permissions required for: %s\n\n", source)

	if len(result.Actions) == 0 {
		fmt.Fprintln(w, "No mapped resource types found — nothing to report.")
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
		fmt.Fprintln(w, "Unmapped resource and data source types (no known IAM actions — review manually):")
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
	fmt.Fprintln(w, "⚠  Privilege-escalation review")
	fmt.Fprintln(w, strings.Repeat("─", 72))
	fmt.Fprintln(w, "The Action list below includes combinations that let whoever holds this")
	fmt.Fprintln(w, "policy escalate privilege. This is about the actions themselves, not the")
	fmt.Fprintln(w, "Resource scoping, and it is expected for a deployer that manages IAM or")
	fmt.Fprintln(w, "passes roles to compute. Before attaching this policy, restrict who/what")
	fmt.Fprintln(w, "can assume the deployer identity. On Roots, Resource is already scoped to")
	fmt.Fprintln(w, "the ARNs this deployment declares; on Free it is \"*\", so narrow it too.")
	fmt.Fprintln(w)

	for _, f := range findings {
		fmt.Fprintf(w, "  [%s] %s\n", strings.ToUpper(string(f.Severity)), f.Method)
		fmt.Fprintf(w, "        %s\n", f.Summary)
		fmt.Fprintf(w, "        actions:   %s\n", strings.Join(f.Actions, ", "))
		if len(f.Resources) > 0 {
			fmt.Fprintf(w, "        from:      %s\n", strings.Join(f.Resources, ", "))
		}
		fmt.Fprintf(w, "        reference: %s\n", f.Reference)
		fmt.Fprintln(w)
	}
}
