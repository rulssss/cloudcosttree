package cost

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 33: the DynamoDB Standard-IA table class multiplier was 0.6, making
// an IA table look ~40% cheaper. Standard-IA actually trades cheaper storage
// for *pricier* throughput — real bulk rates: IA write $0.00081 vs $0.00065
// (1.246x), IA read $0.00016 vs $0.00013 (1.231x). Since 2026-12-02 the
// catalog carries those real IA rates per region (it used a fixed 1.25), so
// an IA provisioned table costs more than the same Standard table, not less.

func TestDynamoDBStandardIACostsMoreThanStandard(t *testing.T) {
	catalog := &PriceCatalog{
		dynamoRCUPricePerUnitMonthly:   0.0949, // $0.00013/h x 730
		dynamoWCUPricePerUnitMonthly:   0.4745, // $0.00065/h x 730
		dynamoIARCUPricePerUnitMonthly: 0.1168, // $0.00016/h x 730
		dynamoIAWCUPricePerUnitMonthly: 0.5913, // $0.00081/h x 730
	}
	base := model.Resource{Type: "dynamodb_table", DynamoMode: "provisioned", DynamoRCU: 100, DynamoWCU: 100}

	std, err := catalog.HourlyRate(base)
	if err != nil {
		t.Fatalf("HourlyRate(standard): %v", err)
	}
	ia := base
	ia.TableClass = "STANDARD_INFREQUENT_ACCESS"
	iaRate, err := catalog.HourlyRate(ia)
	if err != nil {
		t.Fatalf("HourlyRate(IA): %v", err)
	}

	if iaRate <= std {
		t.Errorf("Standard-IA rate %v <= Standard rate %v — IA throughput must cost more, not less", iaRate, std)
	}
	want := monthlyToHourly(100*0.1168 + 100*0.5913)
	if diff := iaRate - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("IA rate = %v, want %v (the real Standard-IA rates)", iaRate, want)
	}
}
