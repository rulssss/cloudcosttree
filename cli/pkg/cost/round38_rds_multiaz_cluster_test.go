package cost

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 38: a non-Aurora Multi-AZ DB cluster (rds_cluster with InstanceType
// set) was priced at $0 — the switch's rds_cluster branch force-set
// hourly=0 (Aurora anti-double-count) and nothing put it back. Now it uses
// the bundled "Multi-AZ (readable standbys)" whole-cluster compute rate +
// 3x-Single-AZ storage/IOPS, and does NOT also apply the per-instance
// Multi-AZ multiplier.

func round38Catalog() *PriceCatalog {
	return &PriceCatalog{
		rdsMultiAZClusterInstanceHourly:     map[string]float64{"db.r6gd.xlarge": 1.445},
		rdsInstanceHourly:                   map[string]float64{"db.r6gd.xlarge": 0.514},
		rdsStorageSingleAZPerGBMonth:        map[string]float64{"io1": 0.125, "gp3": 0.115},
		rdsIO1IOPSPricePerUnitMonthly:       map[string]float64{"single-az": 0.10},
		rdsGP3IOPSPricePerUnitMonthly:       map[string]float64{"single-az": 0.02},
		rdsGP3ThroughputPricePerMBpsMonthly: map[string]float64{"single-az": 0.08},
		multiAZMultiplier:                   2.0,
		// Non-zero generic EBS IOPS/throughput rates so the round-45
		// regression (the generic post-switch block must NOT also charge a
		// Multi-AZ DB cluster's IOPS/throughput) is actually exercised —
		// against the real released catalog these fields are ~0.065/0.04,
		// and without the !multiAZDBCluster guard the assertions below fail.
		iopsPricePerUnitMonthly:       0.065,
		ebsGP3IOPSPricePerUnitMonthly: 0.005,
		throughputPricePerMBpsMonthly: 0.04,
	}
}

// Round 45: a Multi-AZ DB cluster's provisioned IOPS / gp3 throughput were
// double-charged — the multiAZDBCluster block adds them at the 3x RDS rate,
// then the generic `resource.Type != "rds"` block added them AGAIN at the
// generic EBS rate (~+$0.065/IOPS-month). Fixed by also guarding that block
// with !multiAZDBCluster.
func TestMultiAZDBClusterDoesNotDoubleChargeIOPS(t *testing.T) {
	catalog := round38Catalog()

	io1 := model.Resource{
		Type: "rds_cluster", Name: "c", InstanceType: "db.r6gd.xlarge", Engine: "mysql",
		VolumeType: "io1", SizeGB: 400, IOPS: 12000, MultiAZ: true,
	}
	got, err := catalog.HourlyRate(io1)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	// compute + 3x storage + 3x IOPS ONLY — no generic io1 add.
	want := 1.445 + monthlyToHourly(3*0.125*400) + monthlyToHourly(3*0.10*12000)
	if diff := got - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("io1 cluster hourly = %v, want %v (no phantom generic IOPS charge)", got, want)
	}

	gp3 := model.Resource{
		Type: "rds_cluster", Name: "c", InstanceType: "db.r6gd.xlarge", Engine: "mysql",
		VolumeType: "gp3", SizeGB: 400, IOPS: 24000, Throughput: 1000, MultiAZ: true, // MySQL >= 400 GiB: 12,000 / 500 free
	}
	got, err = catalog.HourlyRate(gp3)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want = 1.445 + monthlyToHourly(3*0.115*400) + monthlyToHourly(3*0.02*12000) + monthlyToHourly(3*0.08*500)
	if diff := got - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("gp3 cluster hourly = %v, want %v (no phantom generic IOPS/throughput charge)", got, want)
	}
}

func TestMultiAZDBClusterPricedAtBundledRateNotZero(t *testing.T) {
	catalog := round38Catalog()
	r := model.Resource{
		Type: "rds_cluster", Name: "c", InstanceType: "db.r6gd.xlarge", Engine: "mysql",
		VolumeType: "io1", SizeGB: 400, IOPS: 12000, MultiAZ: true,
	}
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	// compute 1.445 + storage 3*0.125*400/730 + iops 3*0.10*12000/730
	want := 1.445 + monthlyToHourly(3*0.125*400) + monthlyToHourly(3*0.10*12000)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (bundled compute + 3x storage/IOPS, no Multi-AZ multiplier)", hourly, want)
	}
	if hourly <= 0 {
		t.Fatal("hourly = 0 — the silent-$0 bug is back")
	}
}

func TestMultiAZDBClusterFallsBackTo3xSingleAZWhenCatalogLacksBundleRate(t *testing.T) {
	catalog := round38Catalog()
	catalog.rdsMultiAZClusterInstanceHourly = nil // pre-regen catalog
	r := model.Resource{
		Type: "rds_cluster", Name: "c", InstanceType: "db.r6gd.xlarge", Engine: "mysql",
		VolumeType: "io1", SizeGB: 400, IOPS: 12000, MultiAZ: true,
	}
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	want := 3*0.514 + monthlyToHourly(3*0.125*400) + monthlyToHourly(3*0.10*12000)
	if diff := hourly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want %v (3x Single-AZ fallback)", hourly, want)
	}
}

func TestMultiAZDBClusterDoesNotDoubleApplyMultiAZMultiplier(t *testing.T) {
	catalog := round38Catalog()
	r := model.Resource{
		Type: "rds_cluster", Name: "c", InstanceType: "db.r6gd.xlarge", Engine: "mysql", MultiAZ: true,
	}
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	// compute only (no storage declared): must be exactly the bundled rate,
	// NOT bundled * multiAZMultiplier.
	if diff := hourly - 1.445; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("hourly = %v, want 1.445 (bundle rate already includes the Multi-AZ premium)", hourly)
	}
}

func TestAuroraClusterStillPricesZeroOnClusterResource(t *testing.T) {
	catalog := round38Catalog()
	// Aurora provisioned cluster: no InstanceType on the cluster resource.
	r := model.Resource{Type: "rds_cluster", Name: "aurora", Engine: "aurora-mysql"}
	hourly, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if hourly != 0 {
		t.Errorf("Aurora cluster hourly = %v, want 0 (cost is on rds_cluster_instance)", hourly)
	}
}
