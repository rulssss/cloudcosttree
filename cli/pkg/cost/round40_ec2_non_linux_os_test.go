package cost

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 40: AWS's non-Linux OS premium is not a flat multiple of the Linux
// rate. osHourlyMultiplier is derived from m5.large alone (Windows 1.958x
// there), but the real Windows premium is a flat ~$0.046/vCPU-hr — so on a
// memory-heavy family like r5 the true Windows/Linux ratio is ~1.73x, and
// applying m5's 1.958x overcharges by ~13%. ec2NonLinuxHourly carries the
// real per-instance-type rate; osHourlyMultiplier stays the fallback for
// types absent from it (and for Dedicated tenancy).
func TestHourlyRateEC2NonLinuxUsesRealPerTypeRate(t *testing.T) {
	catalog := &PriceCatalog{
		ec2HourlyUSD:       map[string]float64{"r5.large": 0.126, "c5.large": 0.085},
		osHourlyMultiplier: map[string]float64{"linux": 1, "windows": 1.9583, "sles": 1.5833},
		ec2NonLinuxHourly: map[string]map[string]float64{
			"windows": {"r5.large": 0.218}, // real us-east-1 rate (linux 0.126 + 0.046*2)
			"sles":    {"r5.large": 0.182}, // real us-east-1 rate (linux 0.126 + 0.056 flat)
		},
	}

	// r5.large Windows: real per-type rate wins over 0.126*1.9583 = 0.2467.
	got, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "r5.large", OS: "windows"})
	if err != nil {
		t.Fatalf("HourlyRate(r5.large windows): %v", err)
	}
	if got != 0.218 {
		t.Errorf("r5.large windows = %v, want 0.218 (real per-type rate, not 0.126*1.9583=0.2467)", got)
	}

	// r5.large SUSE: capped flat fee, real rate wins over 0.126*1.5833.
	got, err = catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "r5.large", OS: "sles"})
	if err != nil {
		t.Fatalf("HourlyRate(r5.large sles): %v", err)
	}
	if got != 0.182 {
		t.Errorf("r5.large sles = %v, want 0.182 (real per-type rate)", got)
	}

	// c5.large Windows: absent from ec2NonLinuxHourly → falls back to the
	// multiplier, unchanged from before this table existed.
	got, err = catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "c5.large", OS: "windows"})
	if err != nil {
		t.Fatalf("HourlyRate(c5.large windows): %v", err)
	}
	if diff := got - 0.085*1.9583; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("c5.large windows = %v, want %v (multiplier fallback)", got, 0.085*1.9583)
	}

	// Linux is unaffected.
	got, err = catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "r5.large"})
	if err != nil {
		t.Fatalf("HourlyRate(r5.large linux): %v", err)
	}
	if got != 0.126 {
		t.Errorf("r5.large linux = %v, want 0.126", got)
	}

	// Dedicated tenancy keeps the multiplier (ec2NonLinuxHourly is a
	// Shared-tenancy table).
	catalog.ec2DedicatedHourlyUSD = map[string]float64{"r5.large": 0.1332}
	got, err = catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "r5.large", OS: "windows", Tenancy: "dedicated"})
	if err != nil {
		t.Fatalf("HourlyRate(r5.large windows dedicated): %v", err)
	}
	if diff := got - 0.1332*1.9583; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("r5.large windows dedicated = %v, want %v (dedicated rate x multiplier)", got, 0.1332*1.9583)
	}
}
