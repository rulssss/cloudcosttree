package finops

import (
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TopicNATGatewayConsolidation tags GenerateNATGatewayConsolidationRecommendations'
// output. Like TopicNATGatewayVPCEndpoint it only runs under --with-usage
// (the combined-traffic figure it weighs the fixed-fee saving against is a
// measured value).
const TopicNATGatewayConsolidation = "nat_gateway_consolidation"

// natConsolidationMaxCombinedGB is the combined measured monthly NAT data
// volume above which consolidating to one gateway stops being worth it: the
// cross-AZ data-transfer charge on the traffic that would then route across
// AZ boundaries, plus the value of per-AZ fault isolation, outweigh the
// fixed per-gateway hourly fee removed.
const natConsolidationMaxCombinedGB = 200.0

// natConsolidationMinNetSaving is the minimum estimated net monthly saving
// (fixed-fee removed minus the added cross-AZ transfer) below which this
// isn't worth the availability trade-off it asks for.
const natConsolidationMinNetSaving = 15.0

// GenerateNATGatewayConsolidationRecommendations flags a VPC running one NAT
// Gateway per Availability Zone (the standard resilient layout) whose
// combined measured egress is low enough that collapsing to a single
// gateway saves more in fixed hourly fees than it costs in the new cross-AZ
// data-transfer charge — a real trade-off, so the message is explicit that
// it removes per-AZ fault isolation (one AZ outage then takes internet
// egress down for the whole VPC).
//
// A standalone generator, not a resourceRule: it needs the whole-infra
// count of NAT Gateways and the sum of their measured traffic, which the
// one-resource rule signature can't provide — same reasoning as
// GenerateNATGatewayVPCEndpointRecommendations. Wired into
// fetchUsageRecommendations, so NATDataGB is always a measured value here.
func GenerateNATGatewayConsolidationRecommendations(infra model.Infrastructure, calc *cost.Calculator) []Recommendation {
	leaves := flattenWithCost(infra.Resources, calc)

	var nats []resourceMonthly
	var combinedGB float64
	for _, rm := range leaves {
		r := rm.Resource
		if r.Type != "nat_gateway" {
			continue
		}
		// A NAT Gateway with a reduced HoursPerMonth (scheduled down) or an
		// explicit count > 1 isn't the plain one-per-AZ layout this targets.
		if r.HoursPerMonth > 0 && r.HoursPerMonth != float64(cost.HoursPerMonth) {
			return nil
		}
		nats = append(nats, rm)
		combinedGB += r.NATDataGB
	}
	n := len(nats)
	if n < 2 || combinedGB <= 0 || combinedGB > natConsolidationMaxCombinedGB {
		return nil
	}

	catalog := nats[0].Catalog
	natHourly, err := catalog.HourlyRate(model.Resource{Type: "nat_gateway"})
	if err != nil {
		return nil
	}
	// Removing (n-1) gateways removes (n-1) × the flat hourly fee.
	fixedSaving := natHourly * float64(cost.HoursPerMonth) * float64(n-1)

	// The traffic that would then cross an AZ boundary: assume an even split
	// across the n AZs, so (n-1)/n of the combined egress now originates in
	// an AZ other than the surviving gateway's. It crosses twice (request
	// out, response in), each leg at the one-way cross-AZ rate.
	crossAZRate := catalog.CrossAZDataPricePerGB()
	crossingGB := combinedGB * float64(n-1) / float64(n)
	crossAZCost := crossingGB * crossAZRate * 2

	net := fixedSaving - crossAZCost
	if net < natConsolidationMinNetSaving {
		return nil
	}

	label := i18n.N("%d NAT Gateways [NAT Gateway]", n)
	msg := i18n.N(
		"One NAT Gateway per AZ, but combined egress last month was only %.0f GB (measured, --with-usage). Collapsing to a single gateway removes %s in fixed hourly fees; the ~%.0f GB that would then cross an AZ boundary adds about %s in cross-AZ transfer, for a net ~%s. The real cost is availability: a single gateway means one AZ outage takes internet egress down for the whole VPC — only do this for dev / non-critical VPCs, or where you accept that risk.",
		combinedGB, formatMoney(fixedSaving), crossingGB, formatMoney(crossAZCost), formatMoney(net),
	)

	return []Recommendation{{
		Resource:         label,
		Message:          msg,
		EstimatedSavings: net,
		Severity:         "info",
		Topic:            TopicNATGatewayConsolidation,
	}}
}
