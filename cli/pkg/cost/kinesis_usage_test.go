package cost

import (
	"errors"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Declared Kinesis traffic with no rate for the region can't be priced:
// never a silent $0 for something the user said happens.
func TestKinesisDeclaredUsageWithoutRateIsUnpriced(t *testing.T) {
	c := &PriceCatalog{resourceHourly: map[string]float64{"kinesis_stream_ondemand": 0.04, "kinesis_stream": 0.015}}
	for _, r := range []model.Resource{
		{Type: "kinesis_stream", Name: "od", KinesisStreamMode: "ON_DEMAND", MonthlyUsageQuantity: 10},
		{Type: "kinesis_stream", Name: "od-read", KinesisStreamMode: "ON_DEMAND", ReadGB: 10},
		{Type: "kinesis_stream", Name: "prov", KinesisStreamShardCount: 1, KinesisPutPayloadUnits: 1e6},
	} {
		if _, err := c.HourlyRate(r); !errors.Is(err, ErrUnpriced) {
			t.Errorf("%s: err = %v, want ErrUnpriced", r.Name, err)
		}
	}
	// No traffic declared: the fixed part alone, priced.
	if h, err := c.HourlyRate(model.Resource{Type: "kinesis_stream", Name: "idle", KinesisStreamMode: "ON_DEMAND"}); err != nil || h != 0.04 {
		t.Errorf("idle on-demand: %v, %v", h, err)
	}
}
