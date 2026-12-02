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
