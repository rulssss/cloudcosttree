package iam

import (
	"fmt"
	"io"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// SetupNotes lists what the account needs before the deploy that the policy
// doesn't grant.
func SetupNotes(result Result) []string {
	for _, ia := range result.PerInstance {
		if ia.Instance.Type != "aws_iam_service_linked_role" {
			continue
		}
		switch attrOf(ia.Instance, "aws_service_name") {
		case "", "opensearchservice.amazonaws.com", "es.amazonaws.com": // "" is a reference
			return nil
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, ia := range result.PerInstance {
		inst := ia.Instance
		if inst.Type != "aws_opensearch_domain" && inst.Type != "aws_elasticsearch_domain" {
			continue
		}
		// Already deployed (a state, an update, a delete): the role exists.
		if len(inst.Sources) > 0 || (inst.Action != ActionCreate && inst.Action != ActionAll) || !inst.next()["vpcoptions"] {
			continue
		}
		label := inst.Type + "." + inst.Name
		if seen[label] {
			continue
		}
		seen[label] = true
		// AWS says OpenSearch creates the role with the domain, given
		// iam:CreateServiceLinkedRole, but for a VPC domain only from the
		// console (OpenSearch Developer Guide, "Creating the service-linked
		// role"), so the permission alone may not be enough.
		out = append(out, i18n.N("%s is in a VPC, so the account needs the role AWSServiceRoleForAmazonOpenSearchService (once per account). This policy doesn't grant iam:CreateServiceLinkedRole. If the role isn't there: aws iam create-service-linked-role --aws-service-name opensearchservice.amazonaws.com", label))
	}
	return out
}

// RenderSetupNotes writes notes to w, or nothing when there are none.
func RenderSetupNotes(w io.Writer, notes []string) {
	if len(notes) == 0 {
		return
	}
	fmt.Fprintf(w, "\n%s\n", i18n.T("Before the first deploy:"))
	for _, n := range notes {
		fmt.Fprintf(w, "  %s\n", i18n.Tr(n))
	}
}
