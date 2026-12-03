package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// A declared stored size (usage file monthly_stored_gb) replaces the
// assumed 10 GB for S3 buckets, ECR repositories and EFS file systems, and
// the "assumed" disclosure goes away; 0 declared is empty.
func TestDeclaredStoredSizeReplacesAssumption(t *testing.T) {
	c := realCatalog(t)
	for _, tc := range []struct {
		r       model.Resource
		monthly float64
	}{
		// aws.amazon.com/ecr/pricing, Example 1: 40 GB x $0.10.
		{model.Resource{Type: "ecr_repository", Name: "ecr", StoredGB: 40}, 40 * 0.10},
		{model.Resource{Type: "ecr_public_repository", Name: "pub", StoredGB: 60}, 60 * 0.10},
		// S3 Standard, us-east-1 first tier $0.023/GB-month.
		{model.Resource{Type: "s3_bucket", Name: "b", StoredGB: 500}, 500 * 0.023},
		{model.Resource{Type: "s3_bucket", Name: "empty", DeclaredZeroUsage: true}, 0},
		// EFS Standard $0.30/GB-month.
		{model.Resource{Type: "efs_file_system", Name: "fs", StoredGB: 100}, 100 * 0.30},
	} {
		h, err := c.HourlyRate(tc.r)
		if err != nil || math.Abs(h*HoursPerMonth-tc.monthly) > 1e-6 {
			t.Errorf("%s: monthly = %v, err %v; want %v", tc.r.Name, h*HoursPerMonth, err, tc.monthly)
		}
		if reason, assumed := c.assumedSizeInfo(tc.r); assumed {
			t.Errorf("%s: still disclosed as assumed: %q", tc.r.Name, reason)
		}
	}
	// Nothing declared: the assumption, disclosed.
	if _, assumed := c.assumedSizeInfo(model.Resource{Type: "ecr_repository", Name: "x"}); !assumed {
		t.Error("an undeclared ECR repository must still be disclosed as assumed")
	}
}
