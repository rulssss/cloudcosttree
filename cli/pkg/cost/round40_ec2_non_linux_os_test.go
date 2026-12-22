package cost

import (
	"errors"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 40: AWS's non-Linux OS premium is not a flat multiple of the Linux
// rate. osHourlyMultiplier is derived from m5.large alone (Windows 1.958x
// there), but the real Windows premium is a flat ~$0.046/vCPU-hr — so on a
// memory-heavy family like r5 the true Windows/Linux ratio is ~1.73x, and
// applying m5's 1.958x overcharges by ~13%. ec2NonLinuxHourly carries the
// real per-instance-type rate. A type absent from it is one AWS doesn't sell
// with that OS: it's left unpriced, never scaled by the multiplier.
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

	// c5.large Windows: absent from ec2NonLinuxHourly → unpriced, not
	// 0.085*1.9583 (the multiplier would price a SKU the table says AWS
	// doesn't sell).
	if _, err = catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "c5.large", OS: "windows"}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("c5.large windows: err = %v, want unpriced (no per-type rate)", err)
	}

	// Linux is unaffected.
	got, err = catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "r5.large"})
	if err != nil {
		t.Fatalf("HourlyRate(r5.large linux): %v", err)
	}
	if got != 0.126 {
		t.Errorf("r5.large linux = %v, want 0.126", got)
	}

	// Dedicated tenancy has its own table; with none in the catalog, a
	// Dedicated Windows instance is unpriced rather than scaled.
	catalog.ec2DedicatedHourlyUSD = map[string]float64{"r5.large": 0.1332}
	if _, err = catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "r5.large", OS: "windows", Tenancy: "dedicated"}); !errors.Is(err, ErrUnpriced) {
		t.Errorf("r5.large windows dedicated without a dedicated table: err = %v, want unpriced", err)
	}
}
