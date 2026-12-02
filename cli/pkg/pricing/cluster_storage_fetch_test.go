package pricing

import (
	"context"
	"testing"
)

func TestClusterStorageRatesFromRealRows(t *testing.T) {
	row := func(sku, usage, usd string) bulkFixtureProduct {
		return bulkFixtureProduct{sku: sku, attributes: map[string]string{"regionCode": "us-east-1", "usagetype": usage},
			onDemand: []fixtureDimension{{unit: "u", beginRange: "0", endRange: "Inf", usd: usd}}}
	}
	f := newBulkFileFixture(
		row("S", "StorageUsage", "0.1000000000"),
		row("O", "IO-OptimizedStorageUsage", "0.3000000000"),
		row("I", "StorageIOUsage", "0.0000002000"),
		row("E", "USE1-ElasticStorageUsage", "0.3000000000"),
		row("R", "ReplicatedWriteIOUsage", "0.0000009000"),
	)
	rates, err := clusterStorageRates(context.Background(), newTestBulkClient("AmazonDocDB", "us-east-1", f), "us-east-1", "AmazonDocDB", "docdb_cluster")
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]float64{"docdb_cluster_storage": 0.10, "docdb_cluster_storage_iopt1": 0.30, "docdb_cluster_io": 0.0000002} {
		if rates[k] != v {
			t.Errorf("%s = %v, want %v (not the Elastic/replicated decoys)", k, rates[k], v)
		}
	}
	rf := newBulkFileFixture(row("RMS", "USE1-RMS:Serverless", "0.0240000000"), row("RA3", "RMS:ra3.4xlarge", "0.0240000000"))
	if got, err := redshiftServerlessStorageRate(context.Background(), newTestBulkClient("AmazonRedshift", "us-east-1", rf), "us-east-1"); err != nil || got != 0.024 {
		t.Errorf("redshift serverless storage = %v, err = %v", got, err)
	}
}
