package iam

import (
	"fmt"
	"io"
	"strings"
)

// DynamoTable is a DynamoDB table this configuration declares, as the cost
// review (a Roots feature, edition.IAMScoper.Review) needs to know it.
type DynamoTable struct {
	// Address is the Terraform address ("aws_dynamodb_table.orders"), or the
	// CloudFormation logical ID / Pulumi name.
	Address string
	// Name is the table's declared TableName/name, when literal.
	Name string
	// OnDemand is PAY_PER_REQUEST billing (PROVISIONED is the default in
	// Terraform and CloudFormation alike).
	OnDemand bool
	// InfrequentAccess is the Standard-IA table class.
	InfrequentAccess bool
	// StoredGB is the table size declared in a --usage file
	// (monthly_stored_gb); 0 = unknown.
	StoredGB float64
	// ScanIntended is the usage file's scan_intended: true for this table.
	ScanIntended bool
}

// ReviewOptions carries what the cost review needs beyond the policies.
type ReviewOptions struct {
	Tables []DynamoTable
	// IntendedOwners are policy owners the usage file marks scan_intended.
	IntendedOwners map[string]bool
	// ReadRequestRate / ReadRequestRateIA are the on-demand $ per read
	// request unit for Standard / Standard-IA tables, from the price
	// catalog (AWS's price API); 0 = not in the catalog.
	ReadRequestRate   float64
	ReadRequestRateIA float64
	// Region the rates are for.
	Region string
}

// CostFinding is one cost-heavy permission found in a declared policy.
type CostFinding struct {
	// Owner is the DeclaredPolicy.Owner that grants it.
	Owner string
	// Table is the table's address, or the policy's own Resource text when
	// it matches no declared table ("*" included).
	Table string
	// Actions are the policy's actions that allow the costly call.
	Actions []string
	// Message is the human-readable finding.
	Message string
}

// RenderCostReview writes the cost review block; nothing when empty.
func RenderCostReview(w io.Writer, findings []CostFinding) {
	if len(findings) == 0 {
		return
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Cost review of the IAM policies this configuration declares (CloudCostTree Roots):")
	for _, f := range findings {
		fmt.Fprintf(w, "  • %s → %s (%s)\n", f.Owner, f.Table, strings.Join(f.Actions, ", "))
		for _, line := range wrapWords(f.Message, 72) {
			fmt.Fprintf(w, "    %s\n", line)
		}
	}
	fmt.Fprintln(w, "  Mark a full-table read the app really needs with scan_intended: true on the table or the policy in the usage file.")
}

func wrapWords(s string, width int) []string {
	var lines []string
	var cur strings.Builder
	for _, word := range strings.Fields(s) {
		if cur.Len() > 0 && cur.Len()+1+len(word) > width {
			lines = append(lines, cur.String())
			cur.Reset()
		}
		if cur.Len() > 0 {
			cur.WriteByte(' ')
		}
		cur.WriteString(word)
	}
	if cur.Len() > 0 {
		lines = append(lines, cur.String())
	}
	return lines
}
