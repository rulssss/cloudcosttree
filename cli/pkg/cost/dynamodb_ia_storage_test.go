package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// us-east-1 rates (AmazonDynamoDB, verified 2026-12-02).
func dynamoCatalog() *PriceCatalog {
	return &PriceCatalog{
		usageBasedPerUnitRates: map[string]float64{
			"dynamodb_table": 0.000000125, "dynamodb_table_write": 0.000000625,
			"dynamodb_table_ia": 0.000000155, "dynamodb_table_ia_write": 0.00000078,
		},
		dynamoStorageTiers: map[string][]DataTransferTier{
			"standard":                   {{UpToGB: 25, PricePerGB: 0}, {UpToGB: 0, PricePerGB: 0.25}},
			"standard-infrequent-access": {{UpToGB: 0, PricePerGB: 0.10}},
		},
	}
}

func TestDynamoDBOnDemandUsesTheTableClassRates(t *testing.T) {
	c := dynamoCatalog()
	for _, tc := range []struct {
		class string
		want  float64
	}{
		{"", 10e6*0.000000125 + 2e6*0.000000625},
		{"STANDARD_INFREQUENT_ACCESS", 10e6*0.000000155 + 2e6*0.00000078},
	} {
		r := model.Resource{Type: "dynamodb_table", DynamoMode: "on-demand", TableClass: tc.class,
			DynamoDBOnDemandReadRequestUnits: 10e6, DynamoDBOnDemandWriteRequestUnits: 2e6}
		h, err := c.HourlyRate(r)
		if err != nil || math.Abs(h*HoursPerMonth-tc.want) > 1e-9 {
			t.Errorf("class %q: monthly = %v, err %v; want %v", tc.class, h*HoursPerMonth, err, tc.want)
		}
	}
}

func TestDynamoDBStorageFromDeclaredGB(t *testing.T) {
	c := dynamoCatalog()
	for _, tc := range []struct {
		class string
		gb    float64
		want  float64
	}{
		// List price (2026-12-02): Standard's first 25 GB-month at $0 is
		// the per-account free tier and isn't subtracted.
		{"", 20, 20 * 0.25},
		{"", 125, 125 * 0.25},
		{"STANDARD_INFREQUENT_ACCESS", 125, 125 * 0.10},
	} {
		r := model.Resource{Type: "dynamodb_table", DynamoMode: "on-demand", TableClass: tc.class, StoredGB: tc.gb,
			DynamoDBOnDemandReadRequestUnits: 1, DynamoDBOnDemandWriteRequestUnits: 0}
		h, err := c.HourlyRate(r)
		read := 0.000000125
		if tc.class != "" {
			read = 0.000000155
		}
		if got := h*HoursPerMonth - read; err != nil || math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("class %q, %v GB: storage = %v, err %v; want %v", tc.class, tc.gb, got, err, tc.want)
		}
	}
}
