package pricing

import (
	"context"
	"testing"
)

// Round 40: ec2NonLinuxHourlyPrices bins the AmazonEC2 region file's
// per-instance-type Windows/RHEL/SUSE on-demand rates (Shared tenancy,
// AWS-provided license, no pre-installed software, used capacity) into
// os -> instanceType -> USD/hr, so HourlyRate can price the real rate
// instead of the coarse m5.large-derived multiplier.
func TestEC2NonLinuxHourlyPricesBinsByOSAndType(t *testing.T) {
	std := func(it, os, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{
			productFamily: "Compute Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": it, "operatingSystem": os,
				"tenancy": "Shared", "preInstalledSw": "NA", "capacitystatus": "Used",
				"licenseModel": "No License required",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: usd}},
		}
	}
	f := newBulkFileFixture(
		std("r5.large", "Linux", "0.126"),
		std("r5.large", "Windows", "0.218"),
		std("r5.large", "RHEL", "0.155"),
		std("r5.large", "SUSE", "0.182"),
		std("m5.large", "Windows", "0.188"),
		// A SQL-Server Windows product must not leak in (preInstalledSw != NA).
		func() bulkFixtureProduct {
			p := std("r5.large", "Windows", "1.20")
			p.attributes["preInstalledSw"] = "SQL Std"
			return p
		}(),
		// BYOL Windows must not leak in (licenseModel != No License required).
		func() bulkFixtureProduct {
			p := std("r5.large", "Windows", "0.126")
			p.attributes["licenseModel"] = "Bring your own license"
			return p
		}(),
	)
	bc := newTestBulkClient("AmazonEC2", "us-east-1", f)

	got, err := ec2NonLinuxHourlyPrices(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("ec2NonLinuxHourlyPrices: %v", err)
	}
	if got["windows"]["r5.large"] != 0.218 {
		t.Errorf("windows r5.large = %v, want 0.218 (must ignore the SQL-Server and BYOL products)", got["windows"]["r5.large"])
	}
	if got["rhel"]["r5.large"] != 0.155 {
		t.Errorf("rhel r5.large = %v, want 0.155", got["rhel"]["r5.large"])
	}
	if got["sles"]["r5.large"] != 0.182 {
		t.Errorf("sles r5.large = %v, want 0.182", got["sles"]["r5.large"])
	}
	if got["windows"]["m5.large"] != 0.188 {
		t.Errorf("windows m5.large = %v, want 0.188", got["windows"]["m5.large"])
	}
	if _, ok := got["linux"]; ok {
		t.Errorf("linux must not appear in the non-Linux table, got %v", got["linux"])
	}
}

// ec2DedicatedNonLinuxHourlyPrices keeps only the "DedicatedUsage" rows
// (capacitystatus "Used") for Dedicated tenancy. Rows and rates are the
// real m7i.large ones from the mx-central-1 bulk file (2026-12-22),
// including the $0 "DedicatedRes" and the "UnusedDed" rows that share the
// same tenancy/OS/license attributes and must not be picked.
func TestEC2DedicatedNonLinuxHourlyPricesKeepsDedicatedUsageOnly(t *testing.T) {
	row := func(os, capacity, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{
			productFamily: "Compute Instance",
			attributes: map[string]string{
				"regionCode": "mx-central-1", "instanceType": "m7i.large", "operatingSystem": os,
				"tenancy": "Dedicated", "preInstalledSw": "NA", "capacitystatus": capacity,
				"licenseModel": "No License required",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: usd}},
		}
	}
	shared := row("Windows", "Used", "0.1978400000")
	shared.attributes["tenancy"] = "Shared"
	f := newBulkFileFixture(
		row("Linux", "Used", "0.1164200000"),
		row("Windows", "AllocatedCapacityReservation", "0.0000000000"),
		row("Windows", "UnusedCapacityReservation", "0.2084200000"),
		row("Windows", "Used", "0.2084200000"),
		row("RHEL", "AllocatedCapacityReservation", "0.0000000000"),
		row("RHEL", "Used", "0.1452200000"),
		row("SUSE", "Used", "0.1727200000"),
		shared,
	)
	bc := newTestBulkClient("AmazonEC2", "mx-central-1", f)

	got, err := ec2DedicatedNonLinuxHourlyPrices(context.Background(), bc, "mx-central-1")
	if err != nil {
		t.Fatalf("ec2DedicatedNonLinuxHourlyPrices: %v", err)
	}
	want := map[string]float64{"windows": 0.20842, "rhel": 0.14522, "sles": 0.17272}
	for os, rate := range want {
		if got[os]["m7i.large"] != rate {
			t.Errorf("%s m7i.large dedicated = %v, want %v", os, got[os]["m7i.large"], rate)
		}
	}
	if _, ok := got["linux"]; ok {
		t.Error("Linux leaked into the non-Linux table")
	}

	// The Shared table from the same file has only the Shared row.
	sharedGot, err := ec2NonLinuxHourlyPrices(context.Background(), bc, "mx-central-1")
	if err != nil {
		t.Fatalf("ec2NonLinuxHourlyPrices: %v", err)
	}
	if sharedGot["windows"]["m7i.large"] != 0.19784 || len(sharedGot) != 1 {
		t.Errorf("shared table = %v, want only windows m7i.large 0.19784", sharedGot)
	}
}
