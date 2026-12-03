package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func cognitoCatalog() *PriceCatalog {
	return &PriceCatalog{
		cognitoFreeMAU: 10000,
		cognitoMAUTiers: map[string][]DataTransferTier{
			"lite":       {{UpToGB: 90000, PricePerGB: 0.0055}, {UpToGB: 990000, PricePerGB: 0.0046}, {UpToGB: 9990000, PricePerGB: 0.00325}, {UpToGB: 0, PricePerGB: 0.0025}},
			"essentials": {{UpToGB: 0, PricePerGB: 0.015}},
			"plus":       {{UpToGB: 0, PricePerGB: 0.02}},
		},
	}
}

func TestCognitoUserPoolPricedPerMAU(t *testing.T) {
	c := cognitoCatalog()
	for _, tc := range []struct {
		name string
		r    model.Resource
		want float64
	}{
		// List price (2026-12-02): the 10,000 free MAUs are per account and
		// aren't subtracted; Lite's rungs are AWS's own total-MAU bounds.
		{"no MAU declared", model.Resource{Type: "cognito_userpool"}, 0},
		{"8,000 MAUs at the essentials rate", model.Resource{Type: "cognito_userpool", MonthlyUsageQuantity: 8000}, 120},
		{"essentials by default: 15,000 x $0.015", model.Resource{Type: "cognito_user_pool", MonthlyUsageQuantity: 15000}, 225},
		{"lite: 100,000 x $0.0055 + 100,000 x $0.0046", model.Resource{Type: "cognito_userpool", CognitoUserPoolTier: "LITE", MonthlyUsageQuantity: 200000}, 550 + 460},
		{"plus: 1,000 x $0.02", model.Resource{Type: "cognito_userpool", CognitoUserPoolTier: "PLUS", MonthlyUsageQuantity: 1000}, 20},
	} {
		h, err := c.HourlyRate(tc.r)
		if err != nil || math.Abs(h*HoursPerMonth-tc.want) > 1e-6 {
			t.Errorf("%s: monthly = %v, err = %v; want %v", tc.name, h*HoursPerMonth, err, tc.want)
		}
	}
}
