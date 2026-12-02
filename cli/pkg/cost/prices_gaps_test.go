package cost

import (
	"reflect"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestSupportedEC2InstanceTypesSortedAndComplete(t *testing.T) {
	catalog := testCatalog(t)
	got := catalog.SupportedEC2InstanceTypes()
	want := []string{"t3.micro"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("SupportedEC2InstanceTypes() = %v, want %v", got, want)
	}
}

func TestSupportedEC2InstanceTypesSortsMultipleEntries(t *testing.T) {
	catalog, err := buildCatalog("test.json", RegionalPrices{
		EC2Hourly:       map[string]float64{"t3.micro": 1, "m5.large": 1, "c5.xlarge": 1},
		EBSMonthlyPerGB: m(), S3MonthlyPerGB: m(), EFSMonthlyPerGB: m(), ResourceHourly: m(),
	})
	if err != nil {
		t.Fatalf("buildCatalog: %v", err)
	}
	got := catalog.SupportedEC2InstanceTypes()
	want := []string{"c5.xlarge", "m5.large", "t3.micro"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("SupportedEC2InstanceTypes() = %v, want %v (sorted)", got, want)
	}
}

func TestSupportedRDSInstanceClassesSortsMultipleEntries(t *testing.T) {
	catalog, err := buildCatalog("test.json", RegionalPrices{
		EC2Hourly: m(), EBSMonthlyPerGB: m(), S3MonthlyPerGB: m(), EFSMonthlyPerGB: m(), ResourceHourly: m(),
		RDSInstanceHourly: map[string]float64{"db.t3.micro": 1, "db.r6g.large": 1, "db.m5.xlarge": 1},
	})
	if err != nil {
		t.Fatalf("buildCatalog: %v", err)
	}
	got := catalog.SupportedRDSInstanceClasses()
	want := []string{"db.m5.xlarge", "db.r6g.large", "db.t3.micro"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("SupportedRDSInstanceClasses() = %v, want %v (sorted)", got, want)
	}
}

func TestDirectConnectBandwidthKey(t *testing.T) {
	cases := map[string]string{
		"1Gbps":    "1g",
		"10Gbps":   "10g",
		"100Gbps":  "100g",
		"400Gbps":  "400g",
		"  1Gbps ": "1g",
		"1G":       "1g",
	}
	for input, want := range cases {
		if got := directConnectBandwidthKey(input); got != want {
			t.Errorf("directConnectBandwidthKey(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestIsAllDigits(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", false},
		{"123", true},
		{"12a", false},
		{"0", true},
		{"-1", false},
	}
	for _, tc := range cases {
		if got := isAllDigits(tc.in); got != tc.want {
			t.Errorf("isAllDigits(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestIsLoadBalancerType(t *testing.T) {
	for _, typ := range []string{"alb", "nlb", "gwlb", "elb"} {
		if !IsLoadBalancerType(typ) {
			t.Errorf("IsLoadBalancerType(%q) = false, want true", typ)
		}
	}
	for _, typ := range []string{"ec2", "s3_bucket", "", "ALB"} {
		if IsLoadBalancerType(typ) {
			t.Errorf("IsLoadBalancerType(%q) = true, want false", typ)
		}
	}
}

func TestResourceCountPrecedence(t *testing.T) {
	cases := []struct {
		name     string
		resource model.Resource
		want     int
	}{
		{"default", model.Resource{}, 1},
		{"count wins", model.Resource{Count: 5, AutoScalingMax: 10, AutoScalingMin: 2}, 5},
		{"desired unset falls back to min_size, not max_size (AWS launches min)", model.Resource{AutoScalingMax: 10, AutoScalingMin: 2}, 2},
		{"min_size alone", model.Resource{AutoScalingMin: 2}, 2},
		// Round 32: explicit min_size=0 (Required in every real IaC schema, so
		// never truly "malformed") is a scale-from-zero fleet that launches 0
		// on apply -- pricing at max_size was a phantom overcharge.
		{"min_size=0 fallback prices at zero, not max_size", model.Resource{AutoScalingMax: 10}, 0},
		{"desired_capacity=0 scale-to-zero wins over bounds", model.Resource{DesiredZero: true, AutoScalingMax: 10, AutoScalingMin: 2}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resourceCount(tc.resource); got != tc.want {
				t.Errorf("resourceCount(%+v) = %d, want %d", tc.resource, got, tc.want)
			}
		})
	}
}
