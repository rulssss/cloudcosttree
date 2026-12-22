package cost

import (
	"errors"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func amiOSTestCatalog() *PriceCatalog {
	// Real us-east-1 rates (data/prices.json, 2026-12-22 catalog).
	return &PriceCatalog{
		ec2HourlyUSD:       map[string]float64{"m5.large": 0.096, "m6g.large": 0.077},
		osHourlyMultiplier: map[string]float64{"linux": 1, "windows": 1.9583333333333333, "rhel": 1.3020833333333333, "sles": 1.5833333333333333},
		ec2NonLinuxHourly: map[string]map[string]float64{
			"windows": {"m5.large": 0.188},
			"rhel":    {"m5.large": 0.125, "m6g.large": 0.1058},
			"sles":    {"m5.large": 0.152},
		},
	}
}

func TestHourlyRateEC2UnsupportedAMILicenseIsUnpriced(t *testing.T) {
	c := amiOSTestCatalog()
	r := model.Resource{Type: "ec2", Name: "sql", InstanceType: "m5.large", OSUnsupported: "Windows with SQL Server Standard"}
	_, err := c.HourlyRate(r)
	if !errors.Is(err, ErrUnpriced) || !strings.Contains(err.Error(), "Windows with SQL Server Standard") {
		t.Fatalf("HourlyRate = %v, want ErrUnpriced naming the license", err)
	}
	// A stopped instance bills no compute line: nothing is missing.
	r.EC2Stopped = true
	if _, err := c.HourlyRate(r); err != nil {
		t.Errorf("stopped: HourlyRate error %v, want priced (no compute line)", err)
	}
}

func TestAssumedSizeInfoEC2AssumedOS(t *testing.T) {
	c := amiOSTestCatalog()
	reason, ok := c.assumedSizeInfo(model.Resource{Type: "ec2", InstanceType: "m5.large", OSAssumed: true})
	if !ok || !strings.Contains(reason, "Linux rates") || !strings.Contains(reason, "--os") {
		t.Errorf("assumed OS: (%q, %v), want a Linux-rates reason pointing to --os", reason, ok)
	}
	for _, r := range []model.Resource{
		{Type: "ec2", InstanceType: "m5.large"},                                    // OS read from the AMI (Linux)
		{Type: "ec2", InstanceType: "m5.large", OSAssumed: true, OS: "windows"},    // declared later
		{Type: "ec2", InstanceType: "m5.large", OSAssumed: true, EC2Stopped: true}, // no compute line
		{Type: "ec2", InstanceType: "m5.large", OSAssumed: true, Tenancy: "host"},  // billed on the host
	} {
		if reason, ok := c.assumedSizeInfo(r); ok {
			t.Errorf("%+v: assumed (%q), want no note", r, reason)
		}
	}
}

func TestGravitonOSPriced(t *testing.T) {
	c := amiOSTestCatalog()
	cases := []struct {
		r    model.Resource
		want bool
	}{
		{model.Resource{}, true},
		{model.Resource{OS: "linux"}, true},
		{model.Resource{OS: "windows"}, false},
		{model.Resource{OS: "rhel"}, true},  // real rhel m6g.large rate
		{model.Resource{OS: "sles"}, false}, // no sles m6g.large rate in this catalog
		{model.Resource{OSUnsupported: "Ubuntu Pro Linux"}, false},
	}
	for _, tc := range cases {
		if got := c.GravitonOSPriced(tc.r, "m6g.large"); got != tc.want {
			t.Errorf("GravitonOSPriced(%+v) = %v, want %v", tc.r, got, tc.want)
		}
	}
}
