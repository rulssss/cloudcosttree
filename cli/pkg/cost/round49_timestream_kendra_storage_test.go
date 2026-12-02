package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 49 follow-ups: Timestream for InfluxDB storage (allocated_storage ×
// per-GB-month tier rate) and Kendra additional capacity units. Both are
// no-ops until the catalog carries the new rates.

func TestHourlyRateTimestreamInfluxDBStorage(t *testing.T) {
	base := &PriceCatalog{timestreamInfluxDBInstanceHourly: map[string]float64{"db.influx.large": 0.239}}
	withStorage := &PriceCatalog{
		timestreamInfluxDBInstanceHourly: map[string]float64{"db.influx.large": 0.239},
		timestreamInfluxDBStorageGBMonthly: map[string]float64{
			"t2|single-az": 0.35,
		},
	}
	r := model.Resource{Type: "timestream_influxdb_instance", InstanceType: "db.influx.large", SizeGB: 400, VolumeType: "InfluxIOIncludedT2"}

	got, err := base.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate (no storage map): %v", err)
	}
	if math.Abs(got-0.239) > 1e-9 {
		t.Errorf("no storage map: %v, want 0.239 (compute only)", got)
	}

	got, err = withStorage.HourlyRate(r)
	if err != nil {
		t.Fatalf("HourlyRate (with storage map): %v", err)
	}
	want := 0.239 + (0.35*400)/float64(HoursPerMonth)
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("with storage map: %v, want %v (compute + 400GB × $0.35 T2 Single-AZ)", got, want)
	}
}

func TestHourlyRateKendraCapacityUnits(t *testing.T) {
	base := &PriceCatalog{kendraIndexEditionHourly: map[string]float64{"enterprise": 1.40}}
	withUnits := &PriceCatalog{
		kendraIndexEditionHourly: map[string]float64{"enterprise": 1.40},
		kendraCapacityUnitHourly: map[string]float64{"query": 0.70, "storage": 0.70},
	}
	idx := model.Resource{Type: "kendra_index", InstanceType: "enterprise", KendraQueryCapacityUnits: 3, KendraStorageCapacityUnits: 3}

	got, err := base.HourlyRate(idx)
	if err != nil {
		t.Fatalf("HourlyRate (no unit rates): %v", err)
	}
	if math.Abs(got-1.40) > 1e-9 {
		t.Errorf("no unit rates: %v, want 1.40 (base only)", got)
	}

	got, err = withUnits.HourlyRate(idx)
	if err != nil {
		t.Fatalf("HourlyRate (with unit rates): %v", err)
	}
	want := 1.40 + 3*0.70 + 3*0.70
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("with unit rates: %v, want %v (base + 3 query + 3 storage units)", got, want)
	}
}
