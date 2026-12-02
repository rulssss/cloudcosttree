package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 44: MSK provisioned storage throughput
// (broker_node_group_info.storage_info.ebs_storage_info.provisioned_throughput)
// is a real per-broker charge on the full declared volume_throughput at
// $0.08/MiBps-month — previously never priced (silent $0).
func TestHourlyRateMSKProvisionedStorageThroughput(t *testing.T) {
	const mo = 730.0
	catalog := &PriceCatalog{
		mskBrokerInstanceHourly:             map[string]float64{"kafka.m5.4xlarge": 1.68},
		mskStorageGBMonthly:                 0.10,
		mskStorageThroughputPerMibpsMonthly: 0.08,
	}

	// 3 brokers, 1000 GB each, 500 MiBps provisioned throughput each.
	// Per-broker: 1.68 + (1000*0.10 + 500*0.08)/730; x3 via resourceCount.
	got, err := catalog.HourlyRate(model.Resource{
		Type: "msk_cluster", InstanceType: "kafka.m5.4xlarge", Count: 3,
		SizeGB: 1000, MSKProvisionedThroughputMibps: 500,
	})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	perBroker := 1.68 + (1000*0.10+500*0.08)/mo
	if want := 3 * perBroker; math.Abs(got-want) > 1e-9 {
		t.Errorf("MSK w/ throughput = %v, want %v", got, want)
	}

	// No provisioned throughput → no throughput charge (unchanged).
	got, _ = catalog.HourlyRate(model.Resource{
		Type: "msk_cluster", InstanceType: "kafka.m5.4xlarge", Count: 3, SizeGB: 1000,
	})
	if want := 3 * (1.68 + 1000*0.10/mo); math.Abs(got-want) > 1e-9 {
		t.Errorf("MSK w/o throughput = %v, want %v", got, want)
	}
}
