package cost

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

var esToday = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

// The calendar copied from AWS's RDS, Aurora and ElastiCache docs.
func TestDBExtendedSupportCalendar(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 12, 0, 0, 0, time.UTC) }
	cases := []struct {
		family string
		at     time.Time
		want   esPhase
	}{
		{"MySQL5.7", d(2024, 2, 29), esNone},
		{"MySQL5.7", d(2024, 3, 1), esYear12},
		{"MySQL5.7", d(2026, 2, 28), esYear12},
		{"MySQL5.7", d(2026, 3, 1), esYear3},
		{"MySQL5.7", d(2029, 6, 30), esYear3},
		{"MySQL5.7", d(2029, 7, 1), esEnded},
		{"MySQL8.0", esToday, esYear12},
		{"MySQL8.0", d(2026, 7, 31), esNone},
		{"MySQL8.4", esToday, esNone},
		{"PostgreSQL11", d(2024, 3, 15), esNone}, // charges start 1 April 2024
		{"PostgreSQL11", d(2024, 4, 30), esYear12},
		{"PostgreSQL11", esToday, esYear3},
		{"PostgreSQL11", d(2027, 4, 1), esEnded},
		{"PostgreSQL12", esToday, esYear12},
		{"PostgreSQL12", d(2027, 3, 1), esYear3},
		{"PostgreSQL13", esToday, esYear12},
		{"PostgreSQL14", esToday, esNone},
		{"PostgreSQL14", d(2027, 3, 1), esYear12},
		{"AuroraMySQL2", d(2026, 11, 30), esYear12},
		{"AuroraMySQL2", esToday, esYear3},
		{"AuroraMySQL3", d(2030, 1, 1), esEnded},
		{"AuroraMySQL3", d(2029, 1, 1), esYear12}, // no year-3 pricing published
		{"AuroraPostgreSQL13", esToday, esYear12},
		{"AuroraPostgreSQL11", esToday, esYear3},
		{"Redis5", d(2026, 1, 31), esNone},
		{"Redis5", esToday, esYear12},
		{"Redis4", d(2028, 2, 1), esYear3},
		{"Redis6", esToday, esNone},
		{"Redis6", d(2027, 2, 1), esYear12},
		{"Redis7", esToday, esNone},
		{"MariaDB10.6", esToday, esNone},
	}
	for _, c := range cases {
		if got := dbExtendedSupportPhase(c.family, c.at); got != c.want {
			t.Errorf("%s at %s: phase = %d, want %d", c.family, c.at.Format("2006-01-02"), got, c.want)
		}
	}
}

func TestDBExtendedSupportFamily(t *testing.T) {
	cases := []struct{ engine, version, want string }{
		{"mysql", "5.7.44", "MySQL5.7"},
		{"mysql", "5.7", "MySQL5.7"},
		{"mysql", "8.0.35", "MySQL8.0"},
		{"mysql", "8", ""},
		{"postgres", "13.9", "PostgreSQL13"},
		{"postgres", "11", "PostgreSQL11"},
		{"aurora-mysql", "5.7.mysql_aurora.2.11.2", "AuroraMySQL2"},
		{"aurora-mysql", "5.7", "AuroraMySQL2"},
		{"aurora-mysql", "8.0.mysql_aurora.3.04.0", "AuroraMySQL3"},
		{"aurora", "5.6.10a", ""},
		{"aurora-postgresql", "13.9", "AuroraPostgreSQL13"},
		{"redis", "5.0.6", "Redis5"},
		{"redis", "6.x", "Redis6"},
		{"valkey", "7.2", ""},
		{"memcached", "1.6.6", ""},
		{"mariadb", "10.6", ""},
		{"mysql", "", ""},
	}
	for _, c := range cases {
		if got := dbExtendedSupportFamily(c.engine, c.version); got != c.want {
			t.Errorf("%s %q = %q, want %q", c.engine, c.version, got, c.want)
		}
	}
}

func esSurcharge(t *testing.T, c *PriceCatalog, r model.Resource, version string) float64 {
	t.Helper()
	base, err := c.HourlyRate(r)
	if err != nil {
		t.Fatalf("%s without a version: %v", r.Name, err)
	}
	r.DBEngineVersion = version
	withES, err := c.HourlyRate(r)
	if err != nil {
		t.Fatalf("%s on %s: %v", r.Name, version, err)
	}
	return withES - base
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// RDS pricing pages: "#vCPUs x year 1 and 2 pricing per hour"; "a RDS for
// PostgreSQL 11 db.r5.large instance in US East (N. Virginia) on April 30
// 2024 ... you will be charged $0.200 per hour, or 2 vCPUs x $0.100 per
// vCPU-hr"; every instance of a Multi-AZ deployment is charged.
func TestRDSExtendedSupportAWSExample(t *testing.T) {
	c := realCatalog(t)
	pg := model.Resource{Type: "rds", Name: "pg11", InstanceType: "db.r5.large", Engine: "postgres", SizeGB: 20}

	pinNow(t, time.Date(2024, 4, 30, 0, 0, 0, 0, time.UTC))
	if got := esSurcharge(t, c, pg, "11.22"); !near(got, 0.20) {
		t.Errorf("PostgreSQL 11 db.r5.large, year 1: +%.4f/h, AWS example gives +0.200", got)
	}
	maz := pg
	maz.MultiAZ = true
	if got := esSurcharge(t, c, maz, "11.22"); !near(got, 0.40) {
		t.Errorf("Multi-AZ (primary + standby): +%.4f/h, want +0.400", got)
	}

	pinNow(t, esToday)
	if got := esSurcharge(t, c, pg, "11.22"); !near(got, 0.40) {
		t.Errorf("PostgreSQL 11 today (year 3, $0.20/vCPU): +%.4f/h, want +0.400", got)
	}
	my := model.Resource{Type: "rds", Name: "my57", InstanceType: "db.r5.large", Engine: "mysql", SizeGB: 20}
	if got := esSurcharge(t, c, my, "5.7.44"); !near(got, 0.40) {
		t.Errorf("MySQL 5.7 today (year 3): +%.4f/h, want +0.400", got)
	}
	if got := esSurcharge(t, c, my, "8.0.40"); !near(got, 0.20) {
		t.Errorf("MySQL 8.0 today (year 1): +%.4f/h, want +0.200", got)
	}
	if got := esSurcharge(t, c, my, "8.4.3"); got != 0 {
		t.Errorf("MySQL 8.4 is in standard support: +%.4f/h", got)
	}
	off := my
	off.DBExtendedSupportDisabled = true
	if got := esSurcharge(t, c, off, "5.7.44"); got != 0 {
		t.Errorf("Extended Support disabled: +%.4f/h, want 0", got)
	}

	// Non-Aurora Multi-AZ DB cluster: three instances.
	mazc := model.Resource{Type: "rds_cluster", Name: "mazc", InstanceType: "db.r6gd.large", Engine: "postgres", MultiAZ: true, SizeGB: 100, VolumeType: "gp3"}
	vcpu := c.rdsInstanceVCPU["db.r6gd.large"]
	if got := esSurcharge(t, c, mazc, "13.9"); vcpu != 2 || !near(got, 3*vcpu*0.10) {
		t.Errorf("Multi-AZ DB cluster on PostgreSQL 13: +%.4f/h (vCPU %v), want 3 x 2 x $0.10", got, vcpu)
	}
}

func TestAuroraExtendedSupport(t *testing.T) {
	pinNow(t, esToday)
	c := realCatalog(t)
	inst := model.Resource{Type: "rds_cluster_instance", Name: "w", InstanceType: "db.r6g.large", Engine: "aurora-postgresql"}
	if got := esSurcharge(t, c, inst, "13.9"); !near(got, 0.20) {
		t.Errorf("Aurora PostgreSQL 13 db.r6g.large: +%.4f/h, want 2 vCPU x $0.10", got)
	}
	sv2 := model.Resource{Type: "rds_cluster_instance", Name: "s", InstanceType: "db.serverless", Engine: "aurora-postgresql", MinCapacity: 2}
	if got := esSurcharge(t, c, sv2, "13.9"); !near(got, 2*0.085) {
		t.Errorf("Aurora Serverless v2 PostgreSQL 13 at 2 ACU: +%.4f/h, want 2 x $0.085", got)
	}
	// Aurora MySQL 2 is in year 3 since 2026-12-01; the AWS Price List API
	// lists $0.10/vCPU-hour for it (user decision 2026-12-02: use it and
	// disclose it).
	am2 := model.Resource{Type: "rds_cluster_instance", Name: "m", InstanceType: "db.r5.large", Engine: "aurora-mysql"}
	if got := esSurcharge(t, c, am2, "5.7.mysql_aurora.2.11.2"); !near(got, 0.20) {
		t.Errorf("Aurora MySQL 2 year 3: +%.4f/h, want 2 x $0.10", got)
	}
	am2.DBEngineVersion = "5.7.mysql_aurora.2.11.2"
	if reason, ok := c.assumedSizeInfo(am2); !ok || !strings.Contains(reason, "Aurora MySQL 2") {
		t.Errorf("Aurora MySQL 2 year-3 note = %q, %v", reason, ok)
	}
	// The cluster resource of a provisioned Aurora cluster bills nothing.
	cl := model.Resource{Type: "rds_cluster", Name: "c", Engine: "aurora-postgresql", DBEngineVersion: "13.9"}
	if h, err := c.HourlyRate(cl); err != nil || h != 0 {
		t.Errorf("Aurora cluster resource: %v, %v; want 0", h, err)
	}
}

// ElastiCache Extended Support is per node: cache.m5.large Redis OSS 5 in
// year 1 is $0.125/node-hour in us-east-1 (the docs' example: 80% of the
// $0.156 on-demand rate).
func TestElastiCacheExtendedSupport(t *testing.T) {
	pinNow(t, esToday)
	c := realCatalog(t)
	r := model.Resource{Type: "elasticache_cluster", Name: "r5", InstanceType: "cache.m5.large_redis", Engine: "redis", Count: 3}
	if got := esSurcharge(t, c, r, "5.0.6"); !near(got, 3*0.125) {
		t.Errorf("Redis 5 cache.m5.large x3 nodes: +%.4f/h, want 3 x $0.125", got)
	}
	if got := esSurcharge(t, c, r, "7.1"); got != 0 {
		t.Errorf("Redis 7.1: +%.4f/h, want 0", got)
	}
	v := model.Resource{Type: "elasticache_cluster", Name: "v", InstanceType: "cache.m5.large_valkey", Engine: "valkey", Count: 1}
	if got := esSurcharge(t, c, v, "7.2"); got != 0 {
		t.Errorf("Valkey: +%.4f/h, want 0", got)
	}
}

func TestDBExtendedSupportMissingDataIsUnpriced(t *testing.T) {
	pinNow(t, esToday)
	c := realCatalog(t)
	delete(c.rdsExtendedSupportHourly, "yr3:mysql5.7")
	_, err := c.HourlyRate(model.Resource{Type: "rds", Name: "a", InstanceType: "db.r5.large", Engine: "mysql", DBEngineVersion: "5.7.44"})
	if err == nil || !strings.Contains(err.Error(), "Extended Support") {
		t.Errorf("missing rate: err = %v, want unpriced", err)
	}
	c = realCatalog(t)
	delete(c.rdsInstanceVCPU, "db.r5.large")
	_, err = c.HourlyRate(model.Resource{Type: "rds", Name: "b", InstanceType: "db.r5.large", Engine: "mysql", DBEngineVersion: "8.0.40"})
	if err == nil || !strings.Contains(err.Error(), "vCPU") {
		t.Errorf("missing vCPU count: err = %v, want unpriced", err)
	}
	c = realCatalog(t)
	delete(c.elastiCacheExtendedSupportHourly, "yr1_yr2:cache.m5.large")
	_, err = c.HourlyRate(model.Resource{Type: "elasticache_cluster", Name: "e", InstanceType: "cache.m5.large_redis", Engine: "redis", DBEngineVersion: "4.0.10", Count: 1})
	if err == nil || !strings.Contains(err.Error(), "Extended Support") {
		t.Errorf("missing node rate: err = %v, want unpriced", err)
	}
}

func TestDBExtendedSupportNotes(t *testing.T) {
	c := realCatalog(t)
	pinNow(t, time.Date(2029, 8, 1, 0, 0, 0, 0, time.UTC))
	ended := model.Resource{Type: "rds", Name: "x", InstanceType: "db.r5.large", Engine: "mysql", DBEngineVersion: "5.7.44"}
	if reason, ok := c.assumedSizeInfo(ended); !ok || !strings.Contains(reason, "ended") {
		t.Errorf("ended note = %q, %v", reason, ok)
	}
	pinNow(t, esToday)
	plain := model.Resource{Type: "rds", Name: "y", InstanceType: "db.r5.large", Engine: "mysql", DBEngineVersion: "8.4.3"}
	if reason, ok := c.assumedSizeInfo(plain); ok {
		t.Errorf("standard support must not add a note: %q", reason)
	}
	off := model.Resource{Type: "rds", Name: "z", InstanceType: "db.r5.large", Engine: "mysql", DBEngineVersion: "5.7.44", DBExtendedSupportDisabled: true}
	if reason, ok := c.assumedSizeInfo(off); !ok || !strings.Contains(reason, "disabled") {
		t.Errorf("disabled note = %q, %v", reason, ok)
	}
}
