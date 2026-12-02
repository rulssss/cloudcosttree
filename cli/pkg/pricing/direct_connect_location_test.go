package pricing

import (
	"context"
	"strings"
	"testing"
)

// AWSDirectConnect ap-northeast-1, dedicated 1G ports (verified 2026-12-02).
func TestDirectConnectFacilityPrices(t *testing.T) {
	row := func(loc, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{attributes: map[string]string{"regionCode": "ap-northeast-1", "connectionType": "Dedicated", "usagetype": "APN1-" + loc + "-PortUsage:1G"},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: usd}}}
	}
	f := newBulkFileFixture(row("EqTY2", "0.285"), row("ATTC1", "0.285"), row("EqOS1", "0.285"), row("CHT51", "0.3"), row("CFT52", "0.3"))
	takeAmbiguityWarnings()
	got, err := directConnectPortHourlyPrices(context.Background(), newTestBulkClient("AWSDirectConnect", "ap-northeast-1", f), "ap-northeast-1")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"1g": 0.285, "cht51:1g": 0.3, "cft52:1g": 0.3}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v (all: %v)", k, got[k], v, got)
		}
	}
	if w := takeAmbiguityWarnings(); len(w) != 0 {
		t.Errorf("facility prices reported as ambiguous: %v", w)
	}
}

// AmazonS3 ap-south-2 (verified 2026-12-02): Hyderabad's same-region RTC
// row is $0, every cross-region one $0.015.
func TestS3RTCReadsCrossRegionRows(t *testing.T) {
	row := func(to, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{attributes: map[string]string{"fromRegionCode": "ap-south-2", "toRegionCode": to, "usagetype": "APS5-X-S3RTC-Out-Bytes"},
			onDemand: []fixtureDimension{{unit: "GB", beginRange: "0", endRange: "Inf", usd: usd}}}
	}
	for i := 0; i < 20; i++ { // row order is random
		f := newBulkFileFixture(row("ap-south-2", "0.0"), row("us-east-1", "0.015"), row("ap-east-2", "0.015"))
		got, err := s3ReplicationRTCPerGB(context.Background(), newTestBulkClient("AmazonS3", "ap-south-2", f), "ap-south-2")
		if err != nil || got != 0.015 {
			t.Fatalf("got %v, err %v; want 0.015", got, err)
		}
	}
}

// AmazonES us-west-1 om2.4xlarge.search is published as 1.424192 and
// 1.42419: rounding, not a real ambiguity.
func TestRoundingDifferenceIsNotAmbiguous(t *testing.T) {
	takeAmbiguityWarnings()
	for _, order := range [][2]float64{{1.424192, 1.42419}, {1.42419, 1.424192}} {
		m := map[string]float64{}
		setPrice(m, "om2.4xlarge.search", order[0])
		setPrice(m, "om2.4xlarge.search", order[1])
		if m["om2.4xlarge.search"] != 1.424192 {
			t.Errorf("order %v kept %v, want the higher 1.424192", order, m["om2.4xlarge.search"])
		}
	}
	findProduct([]product{
		{Attributes: map[string]string{"usagetype": "a"}, Dimensions: []dimension{{USD: 1.424192}}},
		{Attributes: map[string]string{"usagetype": "b"}, Dimensions: []dimension{{USD: 1.42419}}},
	}, func(product) bool { return true })
	if w := takeAmbiguityWarnings(); len(w) != 0 {
		t.Errorf("rounding reported as ambiguity: %v", w)
	}
	// A real difference is still reported.
	m := map[string]float64{"k": 1.0}
	setPrice(m, "k", 1.01)
	if w := takeAmbiguityWarnings(); len(w) != 1 || !strings.Contains(w[0], "different prices") {
		t.Errorf("real difference not reported: %v", w)
	}
}
