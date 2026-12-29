package iam

import (
	"fmt"
	"io"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// SetupNotes lists what the account needs before the deploy that the policy
// doesn't grant.
func SetupNotes(result Result) []string {
	return append(openSearchNotes(result), replicaNotes(result)...)
}

// replicaNotes covers the role DynamoDB copies a table to other regions with,
// which it makes itself for the account's first global table
// (docs.aws.amazon.com/amazondynamodb/latest/developerguide/globaltables-security.html).
func replicaNotes(result Result) []string {
	for _, ia := range result.PerInstance {
		if ia.Instance.Type == "aws_iam_service_linked_role" && attrOf(ia.Instance, "aws_service_name") == "replication.dynamodb.amazonaws.com" {
			return nil
		}
	}
	for _, ia := range result.PerInstance {
		inst := ia.Instance
		n := inst.next()
		replicated := inst.Type == "aws_dynamodb_table_replica" || (inst.Type == "aws_dynamodb_table" && (n["replica"] || n["replicas"]))
		if replicated && !inst.DataSource && len(inst.Sources) == 0 && (inst.Action == ActionCreate || inst.Action == ActionAll) {
			return []string{i18n.N("%s is copied to other regions, so the account needs the role AWSServiceRoleForDynamoDBReplication (once per account). DynamoDB makes it with the first global table, and this policy doesn't grant the iam:CreateServiceLinkedRole that takes. If the role isn't there, allow that action for the first deploy.", inst.Type+"."+inst.Name)}
		}
	}
	return nil
}

func openSearchNotes(result Result) []string {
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
