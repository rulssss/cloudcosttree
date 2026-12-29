package tree

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// The scheme decides whether AWS bills public addresses on a load balancer.
func TestWhatIfLoadBalancerSchemeMovesPublicIPv4(t *testing.T) {
	for _, tc := range []struct {
		kind   string
		before int
		scheme string
		want   int
	}{
		{"alb", 3, "internal", 0},
		{"alb", 3, "internet-facing", 3},
		{"alb", 0, "internet-facing", 2},
		{"nlb", 0, "internet-facing", 1},
	} {
		infra := model.Infrastructure{Resources: []model.Resource{{Type: tc.kind, Name: "lb", PublicIPv4Count: tc.before}}}
		if ok, _, _, err := applyFlag(&infra, "lb-scheme", tc.scheme, "lb"); err != nil || !ok {
			t.Fatalf("applyFlag: %v, %v", ok, err)
		}
		if got := infra.Resources[0].PublicIPv4Count; got != tc.want {
			t.Errorf("%s with %d addresses to %s: %d, want %d", tc.kind, tc.before, tc.scheme, got, tc.want)
		}
	}
}
