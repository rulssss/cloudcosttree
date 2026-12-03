package cost

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestKinesisRetentionNotes(t *testing.T) {
	cases := []struct {
		name string
		r    model.Resource
		want string // "" = no note
	}{
		{"on-demand 24h", model.Resource{KinesisStreamMode: "ON_DEMAND", KinesisRetentionHours: 24}, ""},
		{"on-demand 48h, nothing declared", model.Resource{KinesisStreamMode: "ON_DEMAND", KinesisRetentionHours: 48}, "no charge for data kept past 24 hours"},
		{"on-demand 48h, derived", model.Resource{KinesisStreamMode: "ON_DEMAND", KinesisRetentionHours: 48, MonthlyUsageQuantity: 10}, "steady write rate"},
		{"on-demand 48h, declared", model.Resource{KinesisStreamMode: "ON_DEMAND", KinesisRetentionHours: 48, KinesisRetainedGB: 5}, ""},
		{"on-demand 48h, declared zero", model.Resource{KinesisStreamMode: "ON_DEMAND", KinesisRetentionHours: 48, DeclaredZeroUsage: true}, ""},
		{"provisioned 7 days (shard-hour addon)", model.Resource{KinesisRetentionHours: 168}, ""},
		{"provisioned 30 days, nothing declared", model.Resource{KinesisRetentionHours: 720}, "no charge for data kept past 168 hours"},
	}
	for _, c := range cases {
		c.r.Type, c.r.Name = "kinesis_stream", "s"
		got := kinesisRetentionNote(c.r)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: note = %q, want containing %q", c.name, got, c.want)
		}
	}
}

func TestKinesisProvisionedExtendedRetentionWithoutRateIsUnpriced(t *testing.T) {
	c := realCatalog(t)
	delete(c.resourceHourly, "kinesis_stream_extended_retention")
	_, err := c.HourlyRate(model.Resource{Type: "kinesis_stream", Name: "s", KinesisStreamShardCount: 1, KinesisRetentionHours: 72})
	if err == nil {
		t.Fatal("extended retention without its rate must be unpriced, not $0")
	}
}
