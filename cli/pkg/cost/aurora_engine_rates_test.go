package cost

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// af-south-1, 2026-12-02: AWS prices db.t3.large at $0.208 for Aurora MySQL
// and $0.210 for Aurora PostgreSQL. Each instance gets its engine's rate;
// with no engine known, the class isn't guessed.
func TestAuroraInstanceRatePerEngine(t *testing.T) {
	c := realCatalog(t)
	c.auroraInstanceHourly = map[string]float64{"db.t3.large": 0.208, "db.r6g.large": 0.26}
	c.auroraPGInstanceHourly = map[string]float64{"db.t3.large": 0.21, "db.r6g.large": 0.26, "db.t4g.medium": 0.073}
	c.auroraInstanceHourlyIOOptimized = map[string]float64{}
	c.auroraPGInstanceHourlyIOOptimized = map[string]float64{}
	inst := func(engine, class string) model.Resource {
		return model.Resource{Type: "rds_cluster_instance", Name: "i", InstanceType: class, Engine: engine}
	}
	cases := []struct {
		r    model.Resource
		want float64
	}{
		{inst("aurora-mysql", "db.t3.large"), 0.208},
		{inst("aurora-postgresql", "db.t3.large"), 0.21},
		{inst("aurora", "db.t3.large"), 0.208},
		{inst("", "db.r6g.large"), 0.26},   // both engines agree
		{inst("", "db.t4g.medium"), 0.073}, // only one engine sells it
	}
	for _, tc := range cases {
		h, err := c.HourlyRate(tc.r)
		if err != nil || !near(h, tc.want) {
			t.Errorf("%s %s: %v, %v; want %v", tc.r.Engine, tc.r.InstanceType, h, err, tc.want)
		}
	}
	_, err := c.HourlyRate(inst("", "db.t3.large"))
	if err == nil || !strings.Contains(err.Error(), "Aurora MySQL or Aurora PostgreSQL") {
		t.Errorf("unknown engine, different prices: err = %v, want unpriced", err)
	}
	if _, err := c.HourlyRate(inst("aurora-mysql", "db.t4g.medium")); err == nil {
		t.Errorf("a class AWS doesn't sell for Aurora MySQL must not fall back to another table")
	}
}

// us-east-1 db.r6g.large: Aurora $0.26 on demand, $0.17 reserved (1yr no
// upfront). The RI saving is $0.09/h, not $0.26 minus the RDS for MySQL
// reserved rate ($0.124) it used to subtract.
func TestAuroraReservedSavingsUseAuroraRate(t *testing.T) {
	c := realCatalog(t)
	c.auroraInstanceHourly = map[string]float64{"db.r6g.large": 0.26}
	c.auroraPGInstanceHourly = map[string]float64{"db.r6g.large": 0.26}
	c.auroraInstanceReservedHourly = map[string]float64{"db.r6g.large": 0.17}
	c.auroraPGInstanceReservedHourly = map[string]float64{"db.r6g.large": 0.17}
	r := model.Resource{Type: "rds_cluster_instance", Name: "w", InstanceType: "db.r6g.large", Engine: "aurora-postgresql", Count: 1}
	s, ok := c.ReservedSavingsHourly(r)
	if !ok || !near(s, 0.09) {
		t.Errorf("Aurora RI savings = %v, %v; want 0.09", s, ok)
	}
	r.ClusterStorageType = "aurora-iopt1"
	if s, ok := c.ReservedSavingsHourly(r); ok {
		t.Errorf("I/O-Optimized has no published reserved rate; got savings %v", s)
	}
	c.auroraInstanceReservedHourly, c.auroraPGInstanceReservedHourly = nil, nil
	r.ClusterStorageType = ""
	if s, ok := c.ReservedSavingsHourly(r); ok {
		t.Errorf("without Aurora reserved rates no saving may be shown (never the RDS MySQL rate); got %v", s)
	}
}
