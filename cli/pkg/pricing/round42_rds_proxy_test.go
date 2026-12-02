package pricing

import (
	"context"
	"testing"
)

// Round 42: rdsInstanceVCPU bins every RDS DB instance class → vCPU count
// from the AmazonRDS bulk file (one row per engine/deployment combo, all
// the same vcpu), and rdsProxyPerVCPUHourly reads the flat $0.015/vCPU-hr
// RDS Proxy rate.
func TestRDSInstanceVCPUAndProxyRate(t *testing.T) {
	dbInst := func(class, engine, vcpu string) bulkFixtureProduct {
		return bulkFixtureProduct{
			productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": class, "databaseEngine": engine, "vcpu": vcpu,
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "1.0"}},
		}
	}
	f := newBulkFileFixture(
		dbInst("db.r5.4xlarge", "PostgreSQL", "16"),
		dbInst("db.r5.4xlarge", "MySQL", "16"), // dup class, different engine → same vcpu
		dbInst("db.t3.micro", "MySQL", "2"),
		bulkFixtureProduct{
			productFamily: "RDSProxy",
			attributes:    map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:ProxyUsage"},
			onDemand:      []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.015"}},
		},
		bulkFixtureProduct{
			productFamily: "RDSProxy",
			attributes:    map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-RDS:Proxy-ASv2-Usage"},
			onDemand:      []fixtureDimension{{unit: "ACU-Hr", beginRange: "0", endRange: "Inf", usd: "0.015"}},
		},
	)
	bc := newTestBulkClient("AmazonRDS", "us-east-1", f)

	vcpu, err := rdsInstanceVCPU(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("rdsInstanceVCPU: %v", err)
	}
	if vcpu["db.r5.4xlarge"] != 16 || vcpu["db.t3.micro"] != 2 {
		t.Errorf("vcpu map = %v, want db.r5.4xlarge=16 db.t3.micro=2", vcpu)
	}

	rate, err := rdsProxyPerVCPUHourly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("rdsProxyPerVCPUHourly: %v", err)
	}
	if rate != 0.015 {
		t.Errorf("rds proxy per-vCPU rate = %v, want 0.015", rate)
	}
}
