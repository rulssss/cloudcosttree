package pricing

import (
	"context"
	"fmt"
)

// emrInstanceTypeHourly fetches EMR's per-instance-hour markup fee for
// instanceType in region — an additional charge on top of that instance
// type's plain EC2Hourly rate, billed under EMR's own ElasticMapReduce
// service code with a single unambiguous BoxUsage:<type> product per
// region/instance type (confirmed against the real bulk offer file: no
// software/tenancy/OS dimensions to disambiguate, unlike AmazonEC2's).
func emrInstanceTypeHourly(ctx context.Context, bc *bulkClient, region, instanceType string) (float64, error) {
	f, err := bc.region(ctx, "ElasticMapReduce", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		// softwareType "EMR": the same instance type also has a "Hunk"
		// (third-party software) row, 8x the price, that used to win at
		// random.
		return a["regionCode"] == region && a["instanceType"] == instanceType && a["softwareType"] == "EMR"
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("no EMR price found for %s in %s", instanceType, region)
	}
	return price, nil
}
