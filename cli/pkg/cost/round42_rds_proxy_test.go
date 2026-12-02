package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 42: RDS Proxy bills $0.015/vCPU-hour of the summed vCPU of its
// target DB instances (minimum 2 vCPU), not a flat 2-vCPU $0.03/hr.
func TestHourlyRateRDSProxySumsTargetVCPU(t *testing.T) {
	catalog := &PriceCatalog{
		rdsProxyPerVCPUHourly: 0.015,
		rdsInstanceVCPU: map[string]float64{
			"db.r5.4xlarge": 16, "db.r6g.2xlarge": 8, "db.t3.micro": 2,
		},
		resourceHourly: map[string]float64{"rds_proxy": 0.03},
	}

	// Single 16-vCPU target: 16 * 0.015 = 0.24/hr (was 0.03).
	got, err := catalog.HourlyRate(model.Resource{Type: "rds_proxy", RDSProxyTargetInstanceClasses: []string{"db.r5.4xlarge"}})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if math.Abs(got-0.24) > 1e-9 {
		t.Errorf("single r5.4xlarge target = %v, want 0.24", got)
	}

	// 3-node cluster of db.r6g.2xlarge (8 vCPU each = 24): 24 * 0.015 = 0.36.
	got, _ = catalog.HourlyRate(model.Resource{Type: "rds_proxy", RDSProxyTargetInstanceClasses: []string{"db.r6g.2xlarge", "db.r6g.2xlarge", "db.r6g.2xlarge"}})
	if math.Abs(got-0.36) > 1e-9 {
		t.Errorf("3x r6g.2xlarge cluster target = %v, want 0.36", got)
	}

	// Single 2-vCPU target hits the floor exactly: 2 * 0.015 = 0.03.
	got, _ = catalog.HourlyRate(model.Resource{Type: "rds_proxy", RDSProxyTargetInstanceClasses: []string{"db.t3.micro"}})
	if math.Abs(got-0.03) > 1e-9 {
		t.Errorf("db.t3.micro target = %v, want 0.03 (2-vCPU minimum)", got)
	}

	// No resolved targets → flat 2-vCPU baseline (unchanged from before).
	got, _ = catalog.HourlyRate(model.Resource{Type: "rds_proxy"})
	if math.Abs(got-0.03) > 1e-9 {
		t.Errorf("no targets = %v, want 0.03 (flat baseline)", got)
	}

	// Unknown class (e.g. db.serverless) contributes 0 → floor applies.
	got, _ = catalog.HourlyRate(model.Resource{Type: "rds_proxy", RDSProxyTargetInstanceClasses: []string{"db.serverless"}})
	if math.Abs(got-0.03) > 1e-9 {
		t.Errorf("db.serverless target = %v, want 0.03 (2-vCPU minimum)", got)
	}
}

// Pre-regen: with no rdsProxyPerVCPUHourly, the per-vCPU rate is recovered
// by halving the flat 2-vCPU ResourceHourly baseline, so resolved targets
// still price correctly.
func TestHourlyRateRDSProxyPreRegenDerivesRate(t *testing.T) {
	catalog := &PriceCatalog{
		rdsInstanceVCPU: map[string]float64{"db.r5.4xlarge": 16},
		resourceHourly:  map[string]float64{"rds_proxy": 0.03},
	}
	got, err := catalog.HourlyRate(model.Resource{Type: "rds_proxy", RDSProxyTargetInstanceClasses: []string{"db.r5.4xlarge"}})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if math.Abs(got-0.24) > 1e-9 {
		t.Errorf("pre-regen r5.4xlarge target = %v, want 0.24 (16 * 0.03/2)", got)
	}
}
