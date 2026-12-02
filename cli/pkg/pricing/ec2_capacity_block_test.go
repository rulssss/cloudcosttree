package pricing

import (
	"context"
	"testing"
)

// AWS lists p5.4xlarge twice in us-east-1 (verified against the AmazonEC2
// bulk file, 2026-12-01): marketoption OnDemand at $6.88/h and
// marketoption CapacityBlock at a $0.00 placeholder. Only the first is
// what an instance bills.
func TestEC2PriceIgnoresCapacityBlockPlaceholder(t *testing.T) {
	attrs := func(market, op string) map[string]string {
		return map[string]string{
			"regionCode": "us-east-1", "instanceType": "p5.4xlarge", "operatingSystem": "Linux",
			"tenancy": "Shared", "preInstalledSw": "NA", "capacitystatus": "Used", "licenseModel": "No License required",
			"marketoption": market, "operation": op,
		}
	}
	for _, order := range [][2]string{{"CB", "OD"}, {"OD", "CB"}} {
		var products []bulkFixtureProduct
		for _, which := range order {
			if which == "CB" {
				products = append(products, bulkFixtureProduct{sku: "CB", productFamily: "Compute Instance", attributes: attrs("CapacityBlock", "RunInstances:CB"),
					onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.0000000000"}}})
			} else {
				products = append(products, bulkFixtureProduct{sku: "OD", productFamily: "Compute Instance", attributes: attrs("OnDemand", "RunInstances"),
					onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "6.8800000000"}}})
			}
		}
		bc := newTestBulkClient("AmazonEC2", "us-east-1", newBulkFileFixture(products...))
		price, err := ec2LinuxPrice(context.Background(), bc, "us-east-1", "p5.4xlarge")
		if err != nil || price != 6.88 {
			t.Errorf("order %v: price = %v, err = %v; want 6.88", order, price, err)
		}
	}
}

// AWS lists p4d.24xlarge as a CodeBuild custom fleet in us-east-2 at $0.00
// per minute, its only row (verified 2026-12-01): not a usable rate.
func TestCodebuildFleetCustomSkipsZeroPlaceholder(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{sku: "P4D", attributes: map[string]string{
			"regionCode": "us-east-2", "computeFamily": "Reserved-EC2-Custom", "operatingSystem": "Linux", "instanceType": "p4d.24xlarge",
		}, onDemand: []fixtureDimension{{unit: "minutes", beginRange: "0", endRange: "Inf", usd: "0.0000000000"}}},
		bulkFixtureProduct{sku: "R7A", attributes: map[string]string{
			"regionCode": "us-east-2", "computeFamily": "Reserved-EC2-Custom", "operatingSystem": "Linux", "instanceType": "r7a.48xlarge",
		}, onDemand: []fixtureDimension{{unit: "minutes", beginRange: "0", endRange: "Inf", usd: "0.50"}}},
	)
	prices, err := codebuildFleetCustomInstanceHourlyPrices(context.Background(), newTestBulkClient("CodeBuild", "us-east-2", f), "us-east-2")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := prices["linux:p4d.24xlarge"]; ok {
		t.Errorf("a $0 placeholder must not be stored: %v", prices)
	}
	if prices["linux:r7a.48xlarge"] != 30 {
		t.Errorf("r7a = %v, want 30", prices["linux:r7a.48xlarge"])
	}
}
