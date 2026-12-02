package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
)

func TestRenderMeasuredDataTransferEmpty(t *testing.T) {
	var b bytes.Buffer
	if RenderMeasuredDataTransfer(&b, MeasuredDataTransferView{}) {
		t.Fatal("empty view should render nothing")
	}
	if b.Len() != 0 {
		t.Fatalf("wrote %q for an empty view", b.String())
	}
}

func sampleMDTView() MeasuredDataTransferView {
	return MeasuredDataTransferView{
		HasData:      true,
		WindowDays:   14,
		FlowLogsRead: []string{"fl-1"},
		CrossAZ: DTBucket{
			HasData: true, TotalGB: 1300, TotalMonthlyUSD: 13, MonthlyStdDevUSD: 1,
			RateNote: "Rate: $0.010/GB, billed each direction",
			PerResource: []DTLine{
				{Label: "web [ec2]", ResourceID: "i-1", GB: 900, MonthlyUSD: 9},
				{Label: "api [ec2]", ResourceID: "i-2", GB: 400, MonthlyUSD: 4},
			},
			UnattributedGB: 0,
		},
		IGWEgress: DTBucket{
			HasData: true, TotalGB: 500, TotalMonthlyUSD: 45,
			RateNote:    "Rate: AWS tiered egress ladder, billed one direction",
			PerResource: []DTLine{{Label: "web [ec2]", ResourceID: "i-1", GB: 500, MonthlyUSD: 45}},
		},
		InterRegion: DTBucket{
			HasData: true, TotalGB: 60, TotalMonthlyUSD: 1.2,
			RateNote: "Rate: per destination-region AWS InterRegion rates, billed one direction",
			ByDestination: []DTDestLine{
				{Region: "eu-west-1", GB: 40, MonthlyUSD: 0.8},
				{Region: "us-east-2", GB: 20, MonthlyUSD: 0.2},
			},
		},
		Caveats: []string{"flow log fl-2: s3 destination not supported yet"},
	}
}

func TestRenderMeasuredDataTransfer(t *testing.T) {
	var b bytes.Buffer
	if !RenderMeasuredDataTransfer(&b, sampleMDTView()) {
		t.Fatal("view with data should render")
	}
	out := b.String()
	for _, want := range []string{
		"MEASURED DATA TRANSFER",
		"Cross-AZ / inter-AZ",
		"Direct-to-internet via Internet Gateway",
		"Inter-region egress",
		"→ eu-west-1",
		"web [ec2]",
		"billed each direction",
		"tiered egress ladder",
		"Total measured data transfer: $59.20/month",
		"s3 destination not supported",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderMeasuredDataTransferOnlyRendersBucketsWithData(t *testing.T) {
	v := sampleMDTView()
	v.IGWEgress = DTBucket{} // no data
	var b bytes.Buffer
	RenderMeasuredDataTransfer(&b, v)
	if strings.Contains(b.String(), "Direct-to-internet") {
		t.Errorf("empty IGW bucket should not render:\n%s", b.String())
	}
}

func TestWithMeasuredDataTransferAttachesJSON(t *testing.T) {
	doc := export.Document{JSON: treeJSON{}}
	got := WithMeasuredDataTransfer(doc, sampleMDTView())
	j, ok := got.JSON.(treeJSON)
	if !ok || j.MeasuredDataTransfer == nil {
		t.Fatalf("measured_data_transfer not attached: %+v", got.JSON)
	}
	if j.MeasuredDataTransfer.CrossAZ == nil || j.MeasuredDataTransfer.IGWEgress == nil || j.MeasuredDataTransfer.InterRegion == nil {
		t.Fatalf("all three buckets should be present: %+v", j.MeasuredDataTransfer)
	}
	if j.MeasuredDataTransfer.IGWEgress.TotalMonthlyUSD != 45 || len(j.MeasuredDataTransfer.CrossAZ.PerResource) != 2 {
		t.Errorf("unexpected payload: %+v", j.MeasuredDataTransfer)
	}
	if len(j.MeasuredDataTransfer.InterRegion.ByDestination) != 2 || j.MeasuredDataTransfer.InterRegion.ByDestination[0].Region != "eu-west-1" {
		t.Errorf("inter-region by_destination wrong: %+v", j.MeasuredDataTransfer.InterRegion)
	}

	// A bucket with no data is omitted from the JSON.
	noIR := sampleMDTView()
	noIR.InterRegion = DTBucket{}
	if WithMeasuredDataTransfer(export.Document{JSON: treeJSON{}}, noIR).JSON.(treeJSON).MeasuredDataTransfer.InterRegion != nil {
		t.Error("empty inter-region bucket should be omitted")
	}

	// A no-data view leaves the document untouched.
	if WithMeasuredDataTransfer(doc, MeasuredDataTransferView{}).JSON.(treeJSON).MeasuredDataTransfer != nil {
		t.Error("no-data view should not attach anything")
	}
}
