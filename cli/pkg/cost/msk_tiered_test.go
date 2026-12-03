package cost

import (
	"math"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// aws.amazon.com/msk/pricing, Standard brokers Example 3 (three
// kafka.m5.large, us-east-1): "=5,062.5*0.06 = $303.75" of low-cost tier
// storage and "5,062*0.0015" of retrieval (the page prints $7.9; 5,062 x
// $0.0015 is $7.593).
func TestMSKTieredStorageAWSExample3(t *testing.T) {
	c := realCatalog(t)
	base := model.Resource{Type: "msk_cluster", Name: "k", InstanceType: "kafka.m5.large", Count: 3, MSKStorageMode: "TIERED"}
	without, err := c.HourlyRate(base)
	if err != nil {
		t.Fatal(err)
	}
	withTiered := base
	withTiered.MSKTieredStoredGB, withTiered.MSKTieredReadGB = 5062.5, 5062
	with, err := c.HourlyRate(withTiered)
	if err != nil {
		t.Fatal(err)
	}
	got := (with - without) * HoursPerMonth
	if want := 5062.5*0.06 + 5062*0.0015; math.Abs(got-want) > 0.001*want {
		t.Errorf("tiered storage adds %.4f/month, AWS gives %.4f", got, want)
	}
	if reason, ok := c.assumedSizeInfo(base); !ok || !strings.Contains(reason, "tiered storage") {
		t.Errorf("TIERED with nothing declared must be disclosed, got %q %v", reason, ok)
	}
	if _, ok := c.assumedSizeInfo(withTiered); ok {
		t.Error("declared tiered usage has nothing to disclose")
	}
	local := base
	local.MSKStorageMode = "LOCAL"
	if _, ok := c.assumedSizeInfo(local); ok {
		t.Error("LOCAL storage has nothing to disclose")
	}
}

func TestMSKProvisionedThroughputWithoutRateIsUnpriced(t *testing.T) {
	c := realCatalog(t)
	c.mskStorageThroughputPerMibpsMonthly = 0
	if _, err := c.HourlyRate(model.Resource{Type: "msk_cluster", Name: "k", InstanceType: "kafka.m5.large", Count: 3, MSKProvisionedThroughputMibps: 250}); err == nil {
		t.Fatal("declared provisioned throughput without its rate must be unpriced, not $0")
	}
}
