package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Asia Pacific (Tokyo), AWSDirectConnect bulk file 2026-12-02: the Taipei
// facilities CHT51/CFT52 charge more than the Japanese ones.
func TestDirectConnectPricedByFacility(t *testing.T) {
	c := &PriceCatalog{directConnectPortHourly: normalizePriceMap(map[string]float64{
		"1g": 0.285, "10g": 2.142, "cht51:1g": 0.3, "cht51:10g": 2.25,
	})}
	for _, tc := range []struct {
		name string
		r    model.Resource
		want float64
	}{
		{"no location: the region's price", model.Resource{Type: "direct_connect_connection", InstanceType: "1Gbps"}, 0.285},
		{"Japanese facility", model.Resource{Type: "direct_connect_connection", InstanceType: "1Gbps", DirectConnectLocation: "EqTY2"}, 0.285},
		{"Taipei facility 1G", model.Resource{Type: "direct_connect_connection", InstanceType: "1Gbps", DirectConnectLocation: "CHT51"}, 0.3},
		{"Taipei facility 10G", model.Resource{Type: "direct_connect_connection", InstanceType: "10Gbps", DirectConnectLocation: "CHT51"}, 2.25},
	} {
		h, err := c.HourlyRate(tc.r)
		if err != nil || math.Abs(h-tc.want) > 1e-9 {
			t.Errorf("%s: hourly = %v, err = %v; want %v", tc.name, h, err, tc.want)
		}
	}
}
