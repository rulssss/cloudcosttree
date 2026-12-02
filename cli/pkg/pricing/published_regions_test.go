package pricing

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

// me-central-2 was in DefaultRegions with no AmazonEC2 price list (404 on
// 2026-12-01), so the catalog got a near-empty region full of $0 defaults.
func TestFilterPublishedRegionsDropsUnpublishedAndReportsNew(t *testing.T) {
	idx := newBulkIndexCache()
	var ri bulkRegionIndex
	ri.Regions = map[string]struct {
		RegionCode        string `json:"regionCode"`
		CurrentVersionURL string `json:"currentVersionUrl"`
	}{}
	for _, r := range []string{"us-east-1", "eu-west-1", "ap-east-9", "aws-other", "us-east-1-bos-1", "us-gov-west-1"} {
		ri.Regions[r] = ri.Regions[""]
	}
	idx.indexes["AmazonEC2"] = ri
	kept, dropped, warnings := filterPublishedRegions(context.Background(), idx, []string{"us-east-1", "eu-west-1", "me-central-2"})
	if !reflect.DeepEqual(kept, []string{"us-east-1", "eu-west-1"}) || !reflect.DeepEqual(dropped, []string{"me-central-2"}) {
		t.Fatalf("kept = %v, dropped = %v", kept, dropped)
	}
	all := strings.Join(warnings, "\n")
	if !strings.Contains(all, "me-central-2: AWS publishes no AmazonEC2 price list") {
		t.Errorf("missing drop warning:\n%s", all)
	}
	if !strings.Contains(all, "ap-east-9: AWS publishes prices for this region but it isn't in DefaultRegions") {
		t.Errorf("missing new-region warning:\n%s", all)
	}
	for _, noise := range []string{"aws-other", "us-east-1-bos-1", "us-gov-west-1"} {
		if strings.Contains(all, noise) {
			t.Errorf("%s isn't a commercial region and must not be reported:\n%s", noise, all)
		}
	}
}

func TestCloneMapDropsStaleZeroRates(t *testing.T) {
	got := cloneMap(map[string]float64{"m5.large": 0.096, "trn2.48xlarge": 0})
	if _, ok := got["trn2.48xlarge"]; ok || got["m5.large"] != 0.096 {
		t.Errorf("cloneMap = %v; a $0 must not be carried over, real rates must", got)
	}
}
