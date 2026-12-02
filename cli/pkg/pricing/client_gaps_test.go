package pricing

import (
	"math"
	"testing"
)

var posInf = math.Inf(1)

func TestParseRange(t *testing.T) {
	cases := map[string]float64{
		"Inf":  posInf,
		"":     posInf,
		"0":    0,
		"1024": 1024,
	}
	for input, want := range cases {
		if got := parseRange(input); got != want {
			t.Errorf("parseRange(%q) = %v, want %v", input, got, want)
		}
	}
	// A malformed (non-numeric, non-"Inf"/"") value falls back to +Inf
	// rather than erroring -- callers only ever compare BeginRange/EndRange
	// against other ranges, so "unbounded" is a safe, silent default.
	if got := parseRange("not-a-number"); got != posInf {
		t.Errorf("parseRange(garbage) = %v, want +Inf", got)
	}
}

func sampleProducts() []product {
	return []product{
		{
			Family:     "Storage",
			Attributes: map[string]string{"usagetype": "EU-NatGateway-Hours"},
			Dimensions: []dimension{
				{Unit: "GB", BeginRange: 0, EndRange: 1024, USD: 0.09},
				{Unit: "GB", BeginRange: 1024, EndRange: posInf, USD: 0.07},
			},
		},
		{
			Family:     "Compute",
			Attributes: map[string]string{"usagetype": "BoxUsage:t3.micro"},
			Dimensions: []dimension{
				{Unit: "Hrs", BeginRange: 0, EndRange: posInf, USD: 0.0104},
			},
		},
	}
}

func TestFirstPriceEmpty(t *testing.T) {
	if _, ok := firstPrice(nil); ok {
		t.Error("firstPrice(nil) ok = true, want false")
	}
}

func TestFirstPricePicksCheapestTierOfFirstProduct(t *testing.T) {
	price, ok := firstPrice(sampleProducts())
	if !ok {
		t.Fatal("firstPrice ok = false, want true")
	}
	if price != 0.09 {
		t.Errorf("price = %v, want 0.09 (the lowest-BeginRange dimension of products[0])", price)
	}
}

func TestCheapestTierDimensionNoDimensions(t *testing.T) {
	if _, ok := cheapestTierDimension(product{}); ok {
		t.Error("cheapestTierDimension(no dimensions) ok = true, want false")
	}
}

func TestDimensionAtBeginRange(t *testing.T) {
	price, ok := dimensionAtBeginRange(sampleProducts(), 1024)
	if !ok {
		t.Fatal("expected a dimension at BeginRange=1024")
	}
	if price != 0.07 {
		t.Errorf("price = %v, want 0.07", price)
	}

	if _, ok := dimensionAtBeginRange(sampleProducts(), 999); ok {
		t.Error("dimensionAtBeginRange found a match at a BeginRange no dimension has, want false")
	}
}

func TestMaxBeginRangeDimension(t *testing.T) {
	price, ok := maxBeginRangeDimension(sampleProducts())
	if !ok {
		t.Fatal("expected a dimension")
	}
	// The highest BeginRange across every product/dimension is the second
	// EU-NatGateway-Hours tier (1024), not the Compute product's own tier.
	if price != 0.07 {
		t.Errorf("price = %v, want 0.07 (highest BeginRange overall)", price)
	}
}

func TestMaxBeginRangeDimensionEmpty(t *testing.T) {
	if _, ok := maxBeginRangeDimension(nil); ok {
		t.Error("maxBeginRangeDimension(nil) ok = true, want false")
	}
}

func TestFindProductMatchAndNoMatch(t *testing.T) {
	products := sampleProducts()

	price, ok := findProduct(products, func(p product) bool {
		return p.Family == "Compute"
	})
	if !ok || price != 0.0104 {
		t.Errorf("findProduct(Compute) = (%v, %v), want (0.0104, true)", price, ok)
	}

	if _, ok := findProduct(products, func(p product) bool { return p.Family == "Nonexistent" }); ok {
		t.Error("findProduct matched a predicate no product satisfies, want false")
	}
}

func TestFindProductSkipsMatchWithNoDimensions(t *testing.T) {
	products := []product{{Family: "Empty"}}
	if _, ok := findProduct(products, func(p product) bool { return p.Family == "Empty" }); ok {
		t.Error("findProduct returned ok=true for a matching product with no priced dimensions")
	}
}

func TestHasUsageTypeSuffix(t *testing.T) {
	cases := []struct {
		usageType string
		canonical string
		want      bool
	}{
		{"NatGateway-Hours", "NatGateway-Hours", true},
		{"EU-NatGateway-Hours", "NatGateway-Hours", true},
		{"USE2-NatGateway-Hours", "NatGateway-Hours", true},
		{"RegionalNatGateway-Hours", "NatGateway-Hours", false},
		{"NatGateway-Bytes", "NatGateway-Hours", false},
	}
	for _, tc := range cases {
		if got := hasUsageTypeSuffix(tc.usageType, tc.canonical); got != tc.want {
			t.Errorf("hasUsageTypeSuffix(%q, %q) = %v, want %v", tc.usageType, tc.canonical, got, tc.want)
		}
	}
}

func TestMatchesUsageTypeExact(t *testing.T) {
	cases := []struct {
		usageType string
		canonical string
		exclude   []string
		want      bool
	}{
		{"LoadBalancerUsage", "LoadBalancerUsage", nil, true},
		{"USE2-LoadBalancerUsage", "LoadBalancerUsage", nil, true},
		{"TS-LoadBalancerUsage", "LoadBalancerUsage", []string{"TS"}, false},
		{"TS-LoadBalancerUsage", "LoadBalancerUsage", nil, true},
		{"LoadBalancerUsage-Extra", "LoadBalancerUsage", nil, false},
		{"NoHyphenHere", "LoadBalancerUsage", nil, false},
	}
	for _, tc := range cases {
		if got := matchesUsageTypeExact(tc.usageType, tc.canonical, tc.exclude...); got != tc.want {
			t.Errorf("matchesUsageTypeExact(%q, %q, %v) = %v, want %v", tc.usageType, tc.canonical, tc.exclude, got, tc.want)
		}
	}
}
