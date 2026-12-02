package pricing

import (
	"context"
	"testing"
)

// Round 39: mqBrokerHourlyPrices grouped AmazonMQ products by
// model.MQBrokerKey(engine, multiAZ) -> instanceType with last-write-wins.
// The bulk file carries, under the same brokerEngine ("ActiveMQ"),
// deploymentOption ("Multi-AZ"), instanceType and usagetype as the real
// active-standby broker product, a separate "Cross-region data replication
// for ActiveMQ broker" add-on product — attribute
// cross-regionDataReplication == "Yes", operation "ActiveMQ-CRDR", a flat
// $0.10/hr. Because f.products ranges a Go map, whichever product the range
// visited last silently overwrote the broker rate with $0.10, a random
// ~5-50x undercharge that moved from regen to regen. Confirmed against the
// real AmazonMQ us-east-1 bulk file (SKU 4PT2KSU5E8ZZAF73 vs
// Y56QQ54RZZ8F3QZ3 for mq.m5.large: $0.10 vs $0.576).
func TestMQBrokerHourlyExcludesCrossRegionDataReplicationAddOn(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku:           "ACTIVEMQ_M5_2XL_MULTIAZ",
			productFamily: "Broker Instances",
			attributes: map[string]string{
				"regionCode":                  "us-east-1",
				"brokerEngine":                "ActiveMQ",
				"deploymentOption":            "Multi-AZ",
				"instanceType":                "m5.2xlarge",
				"usagetype":                   "USE1-Multi-AZUsage:mq.m5.2xl",
				"operation":                   "CreateBroker:0001",
				"cross-regionDataReplication": "No",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "2.304"}},
		},
		bulkFixtureProduct{
			sku:           "ACTIVEMQ_M5_2XL_CRDR",
			productFamily: "Broker Instances",
			attributes: map[string]string{
				"regionCode":                  "us-east-1",
				"brokerEngine":                "ActiveMQ",
				"deploymentOption":            "Multi-AZ",
				"instanceType":                "m5.2xlarge",
				"usagetype":                   "USE1-Multi-AZUsage:mq.m5.2xl",
				"operation":                   "ActiveMQ-CRDR",
				"cross-regionDataReplication": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.10"}},
		},
		bulkFixtureProduct{
			sku:           "ACTIVEMQ_M5_2XL_SINGLEAZ",
			productFamily: "Broker Instances",
			attributes: map[string]string{
				"regionCode":                  "us-east-1",
				"brokerEngine":                "ActiveMQ",
				"deploymentOption":            "Single-AZ",
				"instanceType":                "m5.2xlarge",
				"usagetype":                   "USE1-BrokerUsage:mq.m5.2xl",
				"operation":                   "CreateBroker:0002",
				"cross-regionDataReplication": "No",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "1.152"}},
		},
	)
	bc := newTestBulkClient("AmazonMQ", "us-east-1", f)

	// Map iteration order is randomised per range, so without the fix this
	// would be ~50% flaky. Run it enough times that a regression is caught
	// on essentially every invocation.
	for i := 0; i < 50; i++ {
		prices, err := mqBrokerHourlyPrices(context.Background(), bc, "us-east-1")
		if err != nil {
			t.Fatalf("mqBrokerHourlyPrices: %v", err)
		}
		if got := prices["activemq|multi-az"]["m5.2xlarge"]; got != 2.304 {
			t.Fatalf("activemq|multi-az m5.2xlarge = %v, want 2.304 (must not pick the CRDR add-on rate 0.10)", got)
		}
		if got := prices["activemq|single-az"]["m5.2xlarge"]; got != 1.152 {
			t.Fatalf("activemq|single-az m5.2xlarge = %v, want 1.152", got)
		}
	}
}
