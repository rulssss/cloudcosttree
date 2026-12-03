package cost

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func pinNow(t *testing.T, at time.Time) {
	t.Helper()
	old := nowFunc
	nowFunc = func() time.Time { return at }
	t.Cleanup(func() { nowFunc = old })
}

// The calendar copied from the OpenSearch pricing page (read 2026-12-02).
func TestOpenSearchSupportKindCalendar(t *testing.T) {
	before := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	late2027 := time.Date(2027, 11, 8, 0, 0, 0, 0, time.UTC)
	late2028 := time.Date(2028, 11, 8, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		version string
		at      time.Time
		want    osSupportKind
	}{
		{"Elasticsearch_7.4", before, osSupportStandard},
		{"Elasticsearch_7.4", today, osSupportInstance},
		{"Elasticsearch_1.5", today, osSupportInstance},
		{"Elasticsearch_2.3", today, osSupportInstance},
		{"Elasticsearch_5.1", today, osSupportInstance},
		{"Elasticsearch_5.5", today, osSupportInstance},
		{"Elasticsearch_6.7", today, osSupportInstance},
		{"OpenSearch_1.2", today, osSupportInstance},
		{"OpenSearch_2.9", today, osSupportInstance},
		{"opensearch_2.5", today, osSupportInstance},
		{"Elasticsearch_7.4", late2027, osSupportEnded},
		{"Elasticsearch_5.6", today, osSupportNIH},
		{"Elasticsearch_5.6", late2028, osSupportEnded},
		{"Elasticsearch_7.10", today, osSupportStandard},
		{"Elasticsearch_7.10", late2027, osSupportNIH},
		{"OpenSearch_1.3", late2027, osSupportNIH},
		{"OpenSearch_2.11", today, osSupportStandard},
		{"OpenSearch_2.17", late2027, osSupportNIH},
		{"OpenSearch_2.19", late2027, osSupportNIH},
		{"OpenSearch_2.18", late2027, osSupportStandard},
		{"OpenSearch_2.10", today, osSupportStandard},
		{"OpenSearch_3.1", today, osSupportStandard},
		{"", today, osSupportStandard},
		{"garbage", today, osSupportStandard},
	}
	for _, c := range cases {
		if got := openSearchSupportKind(c.version, c.at); got != c.want {
			t.Errorf("%q at %s: kind = %d, want %d", c.version, c.at.Format("2006-01-02"), got, c.want)
		}
	}
}

// OpenSearch pricing page: Extended Support "charges are equal to your
// instance pricing for the extension period" — every node (data, master,
// UltraWarm) pays its instance rate twice; storage is not affected.
func TestOpenSearchExtendedSupportDoublesInstanceRate(t *testing.T) {
	pinNow(t, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	c := realCatalog(t)
	for _, r := range []model.Resource{
		{Type: "opensearch_domain", Name: "old", InstanceType: "r6g.xlarge.search", Count: 3, VolumeType: "gp2", SizeGB: 500},
		{Type: "opensearch_domain_master", Name: "old-master", InstanceType: "c6g.large.search", Count: 3},
		{Type: "opensearch_domain_warm", Name: "old-warm", InstanceType: "ultrawarm1.medium.search", Count: 2},
	} {
		current, err := c.HourlyRate(r)
		if err != nil {
			t.Fatal(err)
		}
		r.OpenSearchEngineVersion = "Elasticsearch_7.4"
		extended, err := c.HourlyRate(r)
		if err != nil {
			t.Fatal(err)
		}
		inst := c.openSearchInstanceHourly[r.InstanceType] * float64(r.Count)
		if math.Abs((extended-current)-inst) > 1e-6*inst {
			t.Errorf("%s: Extended Support adds %.6f/h, want the instance rate x count %.6f/h", r.Name, extended-current, inst)
		}
	}
	// AWS's pricing-page Example 1 data nodes on a version in Extended
	// Support: 3 x r6g.xlarge.search ($0.335/h) twice, plus 1,500 GB gp2.
	checkAWSExamples(t, []awsExample{{"example 1 data nodes on Elasticsearch 7.4",
		model.Resource{Type: "opensearch_domain", Name: "logs", InstanceType: "r6g.xlarge.search", Count: 3,
			VolumeType: "gp2", SizeGB: 500, OpenSearchEngineVersion: "Elasticsearch_7.4"},
		2*3*HoursPerMonth*0.335 + 1500*0.135}})
}

func TestOpenSearchExtendedSupportUnpricedTypeIsNotFree(t *testing.T) {
	pinNow(t, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	c := realCatalog(t)
	delete(c.openSearchExtendedSupportHourly, "r6g.large.search")
	_, err := c.HourlyRate(model.Resource{Type: "opensearch_domain", Name: "d", InstanceType: "r6g.large.search", Count: 1,
		OpenSearchEngineVersion: "OpenSearch_2.5"})
	if err == nil || !strings.Contains(err.Error(), "Extended Support") {
		t.Fatalf("missing Extended Support rate must be unpriced, err = %v", err)
	}
}

// User decision 2026-12-02: the per-NIH fee and gp3's extra IOPS/throughput
// are not priced (AWS publishes neither the normalization factors nor
// OpenSearch's gp3 baseline) and are disclosed instead.
func TestOpenSearchUnpricedPartsAreDisclosed(t *testing.T) {
	pinNow(t, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	c := realCatalog(t)
	nih := model.Resource{Type: "opensearch_domain", Name: "es56", InstanceType: "r6g.large.search", Count: 1, OpenSearchEngineVersion: "Elasticsearch_5.6"}
	if reason, ok := c.assumedSizeInfo(nih); !ok || !strings.Contains(reason, "Normalized Instance Hour") {
		t.Errorf("ES 5.6 note = %q, %v", reason, ok)
	}
	gp3 := model.Resource{Type: "opensearch_domain", Name: "g", InstanceType: "r6g.large.search", Count: 1, VolumeType: "gp3", SizeGB: 100, OpenSearchThroughput: 500}
	if reason, ok := c.assumedSizeInfo(gp3); !ok || !strings.Contains(reason, "gp3 IOPS/throughput") {
		t.Errorf("gp3 note = %q, %v", reason, ok)
	}
	plain := model.Resource{Type: "opensearch_domain", Name: "p", InstanceType: "r6g.large.search", Count: 1, VolumeType: "gp3", SizeGB: 100}
	if reason, ok := c.assumedSizeInfo(plain); ok {
		t.Errorf("a gp3 domain with nothing declared has nothing to disclose, got %q", reason)
	}
	master := model.Resource{Type: "opensearch_domain_master", Name: "m", InstanceType: "c6g.large.search", Count: 3, OpenSearchEngineVersion: "Elasticsearch_5.6"}
	if _, ok := c.assumedSizeInfo(master); !ok {
		t.Error("master nodes on ES 5.6 must carry the NIH note too")
	}
}
