package finops

import (
	"maps"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// An io1 volume re-priced as gp3 keeps its declared IOPS, and gp3 includes
// 3,000 of them free: the savings must count that (before 2026-12-02 the
// re-priced gp3 was charged for every IOPS, understating the savings).
func TestIO1ToGP3SavingsCountGP3sFreeBaseline(t *testing.T) {
	catalog, err := cost.LoadPriceCatalogForRegion("../../../data/prices.json", "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	r := model.Resource{Type: "ebs", Name: "db", VolumeType: "io1", SizeGB: 2000, IOPS: 10000}
	h, err := catalog.HourlyRate(r)
	if err != nil {
		t.Fatal(err)
	}
	rec := ruleProvisionedIOPSToGP3(resourceMonthly{Resource: r, Monthly: h * cost.HoursPerMonth, Catalog: catalog}, catalog)
	if rec == nil {
		t.Fatal("no io1 -> gp3 recommendation")
	}
	// io1: 2,000 x $0.125 + 10,000 x $0.065 = $900. gp3: 2,000 x $0.08 +
	// (10,000 - 3,000 free) x $0.005 + (500 - 125 free) MiB/s x $0.04 = $210.
	if want := 900.0 - 210.0; math.Abs(rec.EstimatedSavings-want) > 0.01 {
		t.Errorf("savings = %.2f, want %.2f", rec.EstimatedSavings, want)
	}
}

// The switch keeps the IOPS and throughput the volume has, and is held for
// review wherever gp3 isn't a match. Limits from AWS's EBS and RDS guides.
func TestProvisionedIOPSToGP3KeepsPerformance(t *testing.T) {
	catalog := testCatalog(t)
	ebs := func(volumeType string, size, iops int) model.Resource {
		return model.Resource{Type: "ebs", Name: "data", VolumeType: volumeType, SizeGB: size, IOPS: iops}
	}
	rds := func(engine, volumeType string, size, iops int) model.Resource {
		return model.Resource{Type: "rds", Name: "db", InstanceType: "db.m5.large", Engine: engine, VolumeType: volumeType, SizeGB: size, IOPS: iops}
	}
	for _, c := range []struct {
		name       string
		r          model.Resource
		throughput string // "" with none: no recommendation
		none       bool
		review     bool
		message    string
	}{
		{name: "io1 at the included IOPS", r: ebs("io1", 500, 3000), none: true},
		{name: "io1", r: ebs("io1", 500, 4000), throughput: "500", message: "4000 IOPS and 500 MiB/s"},
		{name: "io1 32,000", r: ebs("io1", 1000, 32000), throughput: "500"},
		{name: "io1 48,000", r: ebs("io1", 1000, 48000), throughput: "750"},
		{name: "io1 64,000", r: ebs("io1", 2000, 64000), throughput: "1000"},
		{name: "io2", r: ebs("io2", 500, 4000), throughput: "1000", review: true, message: "more durable"},
		{name: "io2 faster than gp3", r: ebs("io2", 500, 16000), throughput: "2000", review: true, message: "reaches 4000 MiB/s"},
		{name: "io2 over gp3's IOPS", r: ebs("io2", 1000, 90000), none: true},
		{name: "io2 over gp3's IOPS per GiB", r: ebs("io2", 10, 6000), none: true},
		{name: "small mysql can't provision gp3", r: rds("mysql", "io1", 200, 5000), none: true},
		{name: "mysql under the included IOPS", r: rds("mysql", "io1", 500, 5000), review: true, message: "Drop the 5000 IOPS setting"},
		{name: "postgres", r: rds("postgres", "io2", 500, 20000), review: true, message: "includes 12000 IOPS and 500 MiB/s"},
		{name: "postgres over gp3's IOPS", r: rds("postgres", "io1", 2000, 70000), none: true},
		{name: "oracle", r: rds("oracle-ee", "io1", 200, 5000), review: true},
		{name: "sqlserver", r: rds("sqlserver-se", "io1", 200, 5000), review: true, message: "includes 3000 IOPS and 125 MiB/s"},
		{name: "unknown engine", r: rds("", "io1", 200, 5000), none: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := monthlyCost(c.r, catalog)
			rec := ruleProvisionedIOPSToGP3(resourceMonthly{Resource: c.r, Monthly: before}, catalog)
			if c.none {
				if rec != nil {
					t.Fatalf("got %+v, want no recommendation", rec)
				}
				return
			}
			if rec == nil || rec.Fix == nil {
				t.Fatalf("got %+v, want a recommendation with a fix", rec)
			}
			want := map[string]string{volumeTypeFlagFor(c.r.Type): "gp3"}
			after := c.r
			after.VolumeType = "gp3"
			if c.throughput != "" {
				want["throughput"] = c.throughput
				after.Throughput, _ = strconv.ParseFloat(c.throughput, 64)
			}
			if !maps.Equal(rec.Fix.Flags, want) || rec.Fix.NeedsReview != c.review {
				t.Errorf("fix = %+v, want flags %v, review %v", rec.Fix, want, c.review)
			}
			if saving := before - monthlyCost(after, catalog); saving <= 0 || math.Abs(saving-rec.EstimatedSavings) > 0.001 {
				t.Errorf("saving = %.2f, want %.2f", rec.EstimatedSavings, saving)
			}
			if !strings.Contains(rec.Message, c.message) {
				t.Errorf("message %q doesn't say %q", rec.Message, c.message)
			}
		})
	}
}
