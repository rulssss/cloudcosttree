package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// What a recommendation says it saves has the discount of the cost it is
// taken from.
func TestPriceOverridesDiscountSavings(t *testing.T) {
	near := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	list, err := LoadPriceCatalogForRegion("../../../data/prices.json", "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	half, _ := LoadPriceCatalogForRegion("../../../data/prices.json", "us-east-1")
	half.ApplyPriceOverrides(map[string]float64{"ec2": 0.5, "nat_gateway": 0.5, "dynamodb_table": 0.5, "cross_az_data_transfer": 0.5})

	r := model.Resource{Type: "ec2", InstanceType: "m5.large", Count: 2}
	atList, ok := list.ReservedSavingsHourly(r)
	got, _ := half.ReservedSavingsHourly(r)
	if !ok || atList <= 0 {
		t.Fatalf("ReservedSavingsHourly = %v, %v", atList, ok)
	}
	near("reserved", got, atList/2)

	onDemand, _ := list.HourlyRate(r)
	got, _ = half.SpotSavingsHourly(r, 0.02)
	near("spot", got, onDemand/2-0.04)

	// A live Spot quote is what AWS charges: only the volume is discounted.
	r.SpotMarket, r.SpotHourlyRate = true, 0.03
	bare, _ := half.HourlyRate(r)
	near("spot instance", bare, 0.06)
	r.SizeGB, r.VolumeType = 100, "gp3"
	full, _ := list.HourlyRate(r)
	got, _ = half.HourlyRate(r)
	near("spot instance with a volume", got, 0.06+(full-0.06)/2)

	// The range around the estimate is as wide as the discounted cost.
	nat := model.Resource{Type: "nat_gateway", NATDataGB: 100, NATDataGBStdDev: 10}
	near("nat range", half.DataTransferMonthlyStdDev(nat), list.DataTransferMonthlyStdDev(nat)/2)
	table := model.Resource{Type: "dynamodb_table", DynamoMode: "on-demand", DynamoDBOnDemandReadRequestUnitsStdDev: 1e6}
	_, high, _ := list.UsageBasedMonthlyRange(table, 0)
	_, halfHigh, _ := half.UsageBasedMonthlyRange(table, 0)
	near("dynamodb range", halfHigh, high/2)
	near("cross-AZ", half.CrossAZDataPricePerGB(), list.CrossAZDataPricePerGB()/2)
}
