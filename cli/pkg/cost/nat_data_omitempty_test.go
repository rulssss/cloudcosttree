package cost

import (
	"encoding/json"
	"strings"
	"testing"
)

// sa-west-1 publishes no NAT Gateway rows (checked 2026-12-23): its catalog
// must carry no nat_data_price_per_gb at all, not a $0 rate that no AWS row
// backs (scripts/catalog-verify.py --strict rejects one).
func TestNATDataPriceOmittedWhenNotPublished(t *testing.T) {
	b, err := json.Marshal(RegionalPrices{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "nat_data_price_per_gb") {
		t.Errorf("an unset NAT data rate was written: %s", b)
	}
	b, _ = json.Marshal(RegionalPrices{NATDataPricePerGB: 0.045})
	if !strings.Contains(string(b), `"nat_data_price_per_gb":0.045`) {
		t.Errorf("a real NAT data rate must be written: %s", b)
	}
}
