package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// aws.amazon.com/route53/pricing: a health check of an AWS endpoint is
// $0.50 a month plus $1.00 per optional feature; outside AWS, $0.75 plus
// $2.00. A hand-written endpoint is priced as AWS and disclosed.
func TestRoute53HealthCheckEndpointRates(t *testing.T) {
	c := realCatalog(t)
	for _, tc := range []struct {
		r       model.Resource
		monthly float64
		assumed bool
	}{
		{model.Resource{Type: "route53_health_check", Name: "aws", Route53HealthCheckEndpoint: "aws", Route53HealthCheckOptionalFeatures: 2}, 0.50 + 2*1.00, false},
		{model.Resource{Type: "route53_health_check", Name: "ext", Route53HealthCheckEndpoint: "non_aws", Route53HealthCheckOptionalFeatures: 2}, 0.75 + 2*2.00, false},
		{model.Resource{Type: "route53_health_check", Name: "hand", Route53HealthCheckOptionalFeatures: 1}, 0.50 + 1.00, true},
	} {
		h, err := c.HourlyRate(tc.r)
		if err != nil || math.Abs(h*HoursPerMonth-tc.monthly) > 1e-6 {
			t.Errorf("%s: monthly = %v, err %v; want %v", tc.r.Name, h*HoursPerMonth, err, tc.monthly)
		}
		if _, assumed := c.assumedSizeInfo(tc.r); assumed != tc.assumed {
			t.Errorf("%s: assumed = %v, want %v", tc.r.Name, assumed, tc.assumed)
		}
	}
}
