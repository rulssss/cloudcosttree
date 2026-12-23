package cost

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// MSK Express data written is billed per broker family: m7g at the
// region's rate, m8g at its own. Real catalog rates (AmazonMSK offer files
// published 2026-12-07): mx-central-1 m7g $0.0105/GB, m8g $0.01/GB;
// eu-west-3 m7g $0.02/GB, m8g $0.01/GB.
func TestMSKExpressIngestByBrokerFamily(t *testing.T) {
	const writtenGB = 1000.0
	cases := []struct {
		region, broker string
		perGB          float64
	}{
		{"mx-central-1", "express.m7g.large", 0.0105},
		{"mx-central-1", "express.m8g.large", 0.01},
		{"eu-west-3", "express.m7g.large", 0.02},
		{"eu-west-3", "express.m8g.large", 0.01},
	}
	for _, c := range cases {
		catalog, err := LoadPriceCatalogForRegion(filepath.Join("..", "..", "..", "data", "prices.json"), c.region)
		if err != nil {
			t.Fatal(err)
		}
		cluster := model.Resource{Type: "msk_cluster", Name: "events", Region: c.region, InstanceType: c.broker, Count: 3}
		base, err := catalog.HourlyRate(cluster)
		if err != nil {
			t.Fatalf("%s %s: %v", c.region, c.broker, err)
		}
		cluster.MonthlyUsageQuantity = writtenGB
		withData, err := catalog.HourlyRate(cluster)
		if err != nil {
			t.Fatalf("%s %s with data: %v", c.region, c.broker, err)
		}
		got := (withData - base) * HoursPerMonth
		if want := writtenGB * c.perGB; math.Abs(got-want) > 1e-6 {
			t.Errorf("%s %s: data written = $%.4f/month, want $%.4f (%v/GB)", c.region, c.broker, got, want, c.perGB)
		}
	}
}
