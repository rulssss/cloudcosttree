package finops

import (
	"fmt"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TopicNATGatewayVPCEndpoint tags GenerateNATGatewayVPCEndpointRecommendations'
// output. Like TopicReservedCoverageGap / TopicOrphanedOnDestroy it needs no
// Free/Roots quantification split — the whole check only ever runs under
// --with-usage (Roots-gated one level up in cmd/cloudcosttree), since it
// depends on measured NAT data processing.
const TopicNATGatewayVPCEndpoint = "nat_gateway_vpc_endpoint"

// natVPCEndpointMinProcessedGB is the measured monthly NAT data-processing
// volume above which a Gateway VPC endpoint is worth flagging. Below this the
// per-GB processing charge is too small to bother re-routing traffic for.
const natVPCEndpointMinProcessedGB = 100.0

// GenerateNATGatewayVPCEndpointRecommendations flags a NAT Gateway that
// processed a meaningful amount of data (measured, --with-usage) when the
// infrastructure also has S3 and/or DynamoDB resources — traffic to those two
// can go through a **Gateway VPC endpoint** instead, which AWS does not charge
// for (no hourly fee, no per-GB processing), removing that share of the NAT
// Gateway's $/GB data-processing charge.
//
// Deliberately a standalone generator, not a resourceRule: it needs a
// whole-infrastructure view (does any S3/DynamoDB resource exist, is a Gateway
// endpoint already declared) that the one-resource-at-a-time rule signature
// can't provide — same reasoning as GenerateReservedCoverageRecommendations.
//
// EstimatedSavings is deliberately 0 (an informational finding). CloudWatch's
// NAT metrics do not break processed bytes down by destination, so the exact
// S3/DynamoDB share — the part a Gateway endpoint actually eliminates — is not
// measurable without VPC Flow Logs. The message states the full measured
// data-processing charge as the ceiling and is explicit that the real
// eliminable amount is a fraction of it. No fabricated number.
//
// Wired into fetchUsageRecommendations (cmd/cloudcosttree), so it only runs
// under --with-usage — r.NATDataGB is a measured value there
// (applyMeasuredDataTransfer), never a declared-config guess.
func GenerateNATGatewayVPCEndpointRecommendations(infra model.Infrastructure, calc *cost.Calculator) []Recommendation {
	leaves := flattenWithCost(infra.Resources, calc)

	hasS3, hasDynamo, hasGatewayEndpoint := false, false, false
	for _, rm := range leaves {
		switch strings.ToLower(rm.Resource.Type) {
		case "s3", "s3_bucket":
			hasS3 = true
		case "dynamodb_table":
			hasDynamo = true
		case "vpc_endpoint":
			switch strings.ToLower(strings.TrimSpace(rm.Resource.VpcEndpointType)) {
			case "", "gateway":
				hasGatewayEndpoint = true
			}
		}
	}
	if (!hasS3 && !hasDynamo) || hasGatewayEndpoint {
		return nil
	}

	targets := make([]string, 0, 2)
	switch {
	case hasS3 && hasDynamo:
		targets = append(targets, "S3", "DynamoDB")
	case hasS3:
		targets = append(targets, "S3")
	default:
		targets = append(targets, "DynamoDB")
	}
	targetList := targets[0]
	if len(targets) == 2 {
		targetList = i18n.N("%s and %s", targets[0], targets[1])
	}

	var recs []Recommendation
	for _, rm := range leaves {
		r := rm.Resource
		if !strings.EqualFold(r.Type, "nat_gateway") || r.NATDataGB < natVPCEndpointMinProcessedGB {
			continue
		}

		// The data-processing component of this NAT Gateway's monthly cost:
		// re-price it with NATDataGB zeroed and take the difference, the same
		// repriceMonthly technique the rules use. This is the ceiling on what
		// a Gateway endpoint could remove, not a confirmed saving.
		zeroed, ok := repriceMonthly(r, func(m *model.Resource) { m.NATDataGB = 0 }, rm.Catalog)
		if !ok {
			continue
		}
		processingMonthly := rm.Monthly - zeroed
		if processingMonthly <= 0 {
			continue
		}

		// When --flow-logs measured the S3/DynamoDB share of this NAT's
		// traffic (r.NATServiceGB, from the pkt-dst-aws-service field), the
		// eliminable amount is a real number, not a ceiling: NAT data
		// processing is linear in GB, so the per-GB rate is
		// processingMonthly / NATDataGB.
		var msg string
		var savings float64
		severity := "info"
		if r.NATServiceGB > 0 && r.NATDataGB > 0 {
			perGB := processingMonthly / r.NATDataGB
			savings = r.NATServiceGB * perGB
			severity = severityFor(savings)
			msg = i18n.N(
				"Measured from VPC Flow Logs: %.0f GB of last month's %.0f GB NAT data processing went to %s — %s of data-processing charges a Gateway VPC endpoint would eliminate (no hourly fee, no per-GB processing). Gateway endpoints are same-region only and need a route-table entry; they don't affect internet-bound traffic.",
				r.NATServiceGB, r.NATDataGB, targetList, formatMoney(savings),
			)
		} else {
			msg = i18n.N(
				"Processed %.0f GB last month (measured, --with-usage) — about %s of data-processing charges. Traffic to %s can route through a Gateway VPC endpoint instead, which AWS doesn't charge for (no hourly fee, no per-GB processing). CloudWatch doesn't split NAT traffic by destination, so the eliminable portion is the %s share of that %s (add --flow-logs to measure it exactly). Gateway endpoints are same-region only and need a route-table entry; they don't affect internet-bound traffic.",
				r.NATDataGB, formatMoney(processingMonthly), targetList, targetList, formatMoney(processingMonthly),
			)
		}

		recs = append(recs, Recommendation{
			Resource:         fmt.Sprintf("%s [NAT Gateway]", baseLabel(r)),
			Message:          msg,
			EstimatedSavings: savings,
			Severity:         severity,
			Topic:            TopicNATGatewayVPCEndpoint,
			// What-if only: models the best case (all NAT processing gone).
			// NeedsReview keeps --optimize from auto-applying it.
			Fix: &Fix{Target: scenarioTarget(r), Flags: map[string]string{"nat-data": "0"}, NeedsReview: true},
		})
	}

	sort.SliceStable(recs, func(i, j int) bool { return recs[i].Resource < recs[j].Resource })
	return recs
}

// formatMoney renders a monthly USD figure the same "$X.XX" way the rest of
// the FinOps messages do.
func formatMoney(v float64) string { return i18n.N("$%.2f/month", v) }
