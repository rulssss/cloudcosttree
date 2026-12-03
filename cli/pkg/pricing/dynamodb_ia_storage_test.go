package pricing

import (
	"context"
	"testing"
)

// AmazonDynamoDB eu-west-1 rows (verified 2026-12-02). Each IA group holds
// both its capacity row and its on-demand request row, both starting at 0:
// the capacity fetchers must take the capacity one.
func dynamoFixture() *bulkFile {
	row := func(group, family, volume, usage, begin, end, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{productFamily: family, attributes: map[string]string{
			"regionCode": "eu-west-1", "group": group, "productFamily": family, "volumeType": volume, "usagetype": usage},
			onDemand: []fixtureDimension{{unit: "x", beginRange: begin, endRange: end, usd: usd}}}
	}
	return newBulkFileFixture(
		row("DDB-ReadUnitsIA", "Provisioned IOPS", "", "EU-IA-ReadCapacityUnit-Hrs", "0", "Inf", "0.000184"),
		row("DDB-WriteUnitsIA", "Provisioned IOPS", "", "EU-IA-WriteCapacityUnit-Hrs", "0", "Inf", "0.000919"),
		row("DDB-ReplicatedWriteUnitsIA", "Provisioned IOPS", "", "EU-IA-ReplWriteCapacityUnit-Hrs", "0", "Inf", "0.000919"),
		row("DDB-ReadUnitsIA", "Amazon DynamoDB PayPerRequest Throughput", "", "EU-IA-ReadRequestUnits", "0", "Inf", "0.000000177"),
		row("DDB-ReplicatedWriteUnitsIA", "Amazon DynamoDB PayPerRequest Throughput", "", "EU-IA-ReplWriteRequestUnits", "0", "Inf", "0.000000885"),
		row("DDB-WriteUnitsIA", "Amazon DynamoDB PayPerRequest Throughput", "", "EU-IA-WriteRequestUnits", "0", "Inf", "0.000000885"),
		row("", "Database Storage", "Amazon DynamoDB - Indexed DataStore - IA", "EU-IA-TimedStorage-ByteHrs", "0", "Inf", "0.1132"),
		row("", "Database Storage", "Amazon DynamoDB - Indexed DataStore", "EU-TimedStorage-ByteHrs", "0", "25", "0"),
		row("", "Database Storage", "Amazon DynamoDB - Indexed DataStore", "EU-TimedStorage-ByteHrs", "25", "Inf", "0.283"),
	)
}

func TestDynamoDBStandardIAAndStorageRates(t *testing.T) {
	ctx := context.Background()
	bc := newTestBulkClient("AmazonDynamoDB", "eu-west-1", dynamoFixture())
	for name, tc := range map[string]struct {
		fetch func(context.Context, *bulkClient, string) (float64, error)
		want  float64
	}{
		"ia rcu monthly":   {dynamoIARCUPriceMonthly, 0.000184 * 730},
		"ia wcu monthly":   {dynamoIAWCUPriceMonthly, 0.000919 * 730},
		"ia rwcu monthly":  {dynamoIARWCUPriceMonthly, 0.000919 * 730},
		"ia read request":  {dynamoIAOnDemandReadRequestUnitPrice, 0.000000177},
		"ia write request": {dynamoIAOnDemandWriteRequestUnitPrice, 0.000000885},
	} {
		got, err := tc.fetch(ctx, bc, "eu-west-1")
		if err != nil || !samePrice(got, tc.want) {
			t.Errorf("%s = %v, err %v; want %v", name, got, err, tc.want)
		}
	}
	tiers, err := dynamoStorageTiers(ctx, bc, "eu-west-1")
	if err != nil {
		t.Fatal(err)
	}
	std, ia := tiers["standard"], tiers["standard-infrequent-access"]
	if len(std) != 2 || std[0].UpToGB != 25 || std[0].PricePerGB != 0 || std[1].PricePerGB != 0.283 {
		t.Errorf("standard ladder = %+v, want first 25 GB at $0 then $0.283", std)
	}
	// The IA usagetype also ends in "-TimedStorage-ByteHrs": it must not
	// leak into the Standard ladder, nor the other way round.
	if len(ia) != 1 || ia[0].PricePerGB != 0.1132 {
		t.Errorf("IA ladder = %+v, want one flat $0.1132 rung", ia)
	}
}
