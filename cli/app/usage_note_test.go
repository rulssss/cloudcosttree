package app

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestHasUnoverriddenUsageBasedResource(t *testing.T) {
	cases := []struct {
		name      string
		resources []model.Resource
		want      bool
	}{
		{
			name:      "no usage-based resource at all",
			resources: []model.Resource{{Type: "ec2", InstanceType: "t3.medium"}},
			want:      false,
		},
		{
			name:      "lambda with no override",
			resources: []model.Resource{{Type: "lambda_function"}},
			want:      true,
		},
		{
			name:      "lambda with a real override",
			resources: []model.Resource{{Type: "lambda_function", MonthlyUsageQuantity: 5_000_000}},
			want:      false,
		},
		{
			name: "unoverridden resource nested in Children",
			resources: []model.Resource{
				{Type: "ec2", Children: []model.Resource{{Type: "sqs"}}},
			},
			want: true,
		},
		{
			name: "every usage-based resource overridden",
			resources: []model.Resource{
				{Type: "lambda_function", MonthlyUsageQuantity: 1},
				{Type: "sqs", MonthlyUsageQuantity: 1},
			},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasUnoverriddenUsageBasedResource(tc.resources); got != tc.want {
				t.Errorf("hasUnoverriddenUsageBasedResource() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHasUnpricedUsageOnlyResourceSkipsEnhancedDataSync(t *testing.T) {
	cases := []struct {
		name      string
		resources []model.Resource
		want      bool
	}{
		{"no usage-only resource at all", []model.Resource{{Type: "ec2"}}, false},
		{"basic datasync task, no usage", []model.Resource{{Type: "datasync_task"}}, true},
		{"basic datasync task, real usage set", []model.Resource{{Type: "datasync_task", MonthlyUsageQuantity: 500}}, false},
		{"enhanced datasync task, no usage -- deliberately excluded, --with-usage wouldn't fix it", []model.Resource{{Type: "datasync_task", DataSyncTaskMode: "ENHANCED"}}, false},
		{"nested in Children", []model.Resource{{Type: "ec2", Children: []model.Resource{{Type: "datasync_task"}}}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasUnpricedUsageOnlyResource(tc.resources); got != tc.want {
				t.Errorf("hasUnpricedUsageOnlyResource() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPrintDataTransferNote(t *testing.T) {
	natInfra := model.Infrastructure{Resources: []model.Resource{
		{Type: "vpc", Children: []model.Resource{{Type: "nat_gateway", Name: "nat"}}},
	}}
	noNatInfra := model.Infrastructure{Resources: []model.Resource{{Type: "ec2", Name: "web"}}}

	if out := captureStderr(t, func() { printDataTransferNote(natInfra, false, false) }); out != "" {
		t.Errorf("without --with-usage, stderr = %q, want empty", out)
	}
	if out := captureStderr(t, func() { printDataTransferNote(noNatInfra, true, false) }); out != "" {
		t.Errorf("no NAT/TGW resource, stderr = %q, want empty", out)
	}
	out := captureStderr(t, func() { printDataTransferNote(natInfra, true, false) })
	for _, want := range []string{"measured CloudWatch bytes", "Cross-AZ", "never guesses"} {
		if !strings.Contains(out, want) {
			t.Errorf("stderr = %q, want it to contain %q", out, want)
		}
	}
	// With --flow-logs the cross-AZ clause changes: it points at the section
	// instead of saying the dimension is unpriced.
	flowOut := captureStderr(t, func() { printDataTransferNote(natInfra, true, true) })
	flowFlat := strings.Join(strings.Fields(flowOut), " ")
	if !strings.Contains(flowFlat, "measured separately from VPC Flow Logs") {
		t.Errorf("with --flow-logs, stderr = %q, want it to say cross-AZ is measured separately", flowOut)
	}
}

func TestPrintUsageOnlyUnpricedNoteFreeTier(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, false)

	infra := model.Infrastructure{Resources: []model.Resource{{Type: "datasync_task", Name: "sync"}}}
	out := captureStderr(t, func() { printUsageOnlyUnpricedNote(infra, false) })

	if !strings.Contains(out, "CloudCostTree Roots") {
		t.Errorf("stderr = %q, want a Roots upsell", out)
	}
}

func TestPrintUsageOnlyUnpricedNoteProWithoutFlag(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, true)

	infra := model.Infrastructure{Resources: []model.Resource{{Type: "datasync_task", Name: "sync"}}}
	out := captureStderr(t, func() { printUsageOnlyUnpricedNote(infra, false) })

	if !strings.Contains(out, "--with-usage") {
		t.Errorf("stderr = %q, want a nudge to pass --with-usage", out)
	}
	if strings.Contains(out, "CloudCostTree Roots") {
		t.Errorf("stderr = %q, want no Roots upsell (already Roots)", out)
	}
}

func TestPrintUsageOnlyUnpricedNoteProWithFlagActiveNoDataYet(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, true)

	infra := model.Infrastructure{Resources: []model.Resource{{Type: "datasync_task", Name: "sync"}}}
	out := captureStderr(t, func() { printUsageOnlyUnpricedNote(infra, true) })

	if !strings.Contains(out, "no CloudWatch data") {
		t.Errorf("stderr = %q, want the no-data-yet message, not a nudge to activate something already active", out)
	}
	if strings.Contains(out, "pass --with-usage") {
		t.Errorf("stderr = %q, want no nag to pass --with-usage (already active)", out)
	}
}

func TestPrintUsageOnlyUnpricedNoteNoOpWhenPriced(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, false)

	infra := model.Infrastructure{Resources: []model.Resource{{Type: "datasync_task", Name: "sync", MonthlyUsageQuantity: 500}}}
	out := captureStderr(t, func() { printUsageOnlyUnpricedNote(infra, false) })

	if out != "" {
		t.Errorf("stderr = %q, want no notice once real usage data is already set", out)
	}
}
