package pricing

import (
	"context"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestDirectoryServiceHourlyPricesCoversRealTypeVariance confirms
// directoryServiceHourlyPrices fetches every real declared type/size/edition
// combo's own distinct rate — the round 17 fix for the "every declared
// directory priced at one flat Microsoft AD/Standard benchmark rate" bug,
// which didn't even match aws_directory_service_directory's own real
// Terraform default (SimpleAD, not MicrosoftAD).
func TestDirectoryServiceHourlyPricesCoversRealTypeVariance(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "SIMPLEAD_SMALL", productFamily: "Directory",
			attributes: map[string]string{
				"regionCode": "us-east-1", "directoryType": "Simple AD", "directorySize": "Small",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.05"}},
		},
		bulkFixtureProduct{
			sku: "SIMPLEAD_LARGE", productFamily: "Directory",
			attributes: map[string]string{
				"regionCode": "us-east-1", "directoryType": "Simple AD", "directorySize": "Large",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.15"}},
		},
		bulkFixtureProduct{
			sku: "ADCONNECTOR_LARGE", productFamily: "Directory",
			attributes: map[string]string{
				"regionCode": "us-east-1", "directoryType": "AD Connector", "directorySize": "Large",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.15"}},
		},
		bulkFixtureProduct{
			sku: "SIMPLEAD_OR_ADCONNECTOR_SMALL", productFamily: "Directory",
			attributes: map[string]string{
				"regionCode": "us-east-1", "directoryType": "Simple AD or AD Connector", "directorySize": "Small",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.05"}},
		},
		bulkFixtureProduct{
			sku: "MICROSOFTAD_STANDARD", productFamily: "Directory",
			attributes: map[string]string{
				"regionCode": "us-east-1", "directoryType": "Microsoft AD", "directorySize": "Standard",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.06"}},
		},
		bulkFixtureProduct{
			sku: "MICROSOFTAD_ENTERPRISE", productFamily: "Directory",
			attributes: map[string]string{
				"regionCode": "us-east-1", "directoryType": "Microsoft AD", "directorySize": "Enterprise",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.20"}},
		},
		// A "Shared Microsoft AD" row (a different resource, not modeled by
		// this catalog) must never leak into a "microsoftad|..." key.
		bulkFixtureProduct{
			sku: "SHARED_MICROSOFTAD_ENTERPRISE", productFamily: "Directory",
			attributes: map[string]string{
				"regionCode": "us-east-1", "directoryType": "Shared Microsoft AD", "directorySize": "Enterprise",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.99"}},
		},
	)
	bc := newTestBulkClient("AWSDirectoryService", "us-east-1", f)
	ctx := context.Background()

	prices, err := directoryServiceHourlyPrices(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("directoryServiceHourlyPrices: %v", err)
	}

	cases := []struct {
		dsType, size, edition string
		want                  float64
	}{
		{"SimpleAD", "Small", "", 0.05},
		{"SimpleAD", "Large", "", 0.15},
		{"ADConnector", "Large", "", 0.15},
		// AD Connector Small has no distinct SKU -- must alias the combined
		// "Simple AD or AD Connector" Small rate.
		{"ADConnector", "Small", "", 0.05},
		{"MicrosoftAD", "", "Standard", 0.06},
		{"MicrosoftAD", "", "Enterprise", 0.20},
	}
	for _, c := range cases {
		key := model.DirectoryServiceKey(c.dsType, c.size, c.edition)
		got, ok := prices[key]
		if !ok {
			t.Errorf("missing price for key %q (%s/%s/%s)", key, c.dsType, c.size, c.edition)
			continue
		}
		if got != c.want {
			t.Errorf("%s/%s/%s = %v, want %v", c.dsType, c.size, c.edition, got, c.want)
		}
	}
}

// TestMQBrokerHourlyPricesCoversEngineAndDeploymentMode confirms
// mqBrokerHourlyPrices keys prices by real engine_type+deployment_mode, not
// just instance type -- the round 17 fix for "whichever matching product for
// a given instance type is seen first wins", which silently mixed 4 real,
// separately-priced combinations into one arbitrary number.
func TestMQBrokerHourlyPricesCoversEngineAndDeploymentMode(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "ACTIVEMQ_SINGLE", productFamily: "Broker Instances",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "m5.large",
				"brokerEngine": "ActiveMQ", "deploymentOption": "Single-AZ",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.288"}},
		},
		bulkFixtureProduct{
			sku: "ACTIVEMQ_MULTI", productFamily: "Broker Instances",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "m5.large",
				"brokerEngine": "ActiveMQ", "deploymentOption": "Multi-AZ",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.576"}},
		},
		bulkFixtureProduct{
			sku: "RABBITMQ_SINGLE", productFamily: "Broker Instances",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "m5.large",
				"brokerEngine": "RabbitMQ", "deploymentOption": "Single-AZ",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.288"}},
		},
		bulkFixtureProduct{
			sku: "RABBITMQ_MULTI", productFamily: "Broker Instances",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "m5.large",
				"brokerEngine": "RabbitMQ", "deploymentOption": "Multi-AZ",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.864"}},
		},
	)
	bc := newTestBulkClient("AmazonMQ", "us-east-1", f)
	ctx := context.Background()

	prices, err := mqBrokerHourlyPrices(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("mqBrokerHourlyPrices: %v", err)
	}

	cases := []struct {
		engine  string
		multiAZ bool
		want    float64
	}{
		{"ActiveMQ", false, 0.288},
		{"ActiveMQ", true, 0.576},
		{"RabbitMQ", false, 0.288},
		{"RabbitMQ", true, 0.864},
	}
	for _, c := range cases {
		key := model.MQBrokerKey(c.engine, c.multiAZ)
		inner, ok := prices[key]
		if !ok {
			t.Fatalf("missing engine/deployment key %q", key)
		}
		got, ok := inner["m5.large"]
		if !ok {
			t.Fatalf("key %q missing m5.large price", key)
		}
		if got != c.want {
			t.Errorf("%s multiAZ=%v = %v, want %v (must not cross-match another engine/deployment combo)", c.engine, c.multiAZ, got, c.want)
		}
	}
}

// TestDocumentDBInstanceIOOptimizedPricesExcludesStandardBasis confirms
// documentDBInstanceIOOptimizedPrices only picks up "I/O-Optimized" rows,
// not the "Standard" basis docdbInstanceClassesInRegion/
// documentDBInstancePrice already fetch -- the round 17 fix for every
// docdb_cluster_instance being priced at the Standard rate regardless of
// its owning cluster's real declared storage_type.
func TestDocumentDBInstanceIOOptimizedPricesExcludesStandardBasis(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STANDARD", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"storageType": "Standard", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.277"}},
		},
		bulkFixtureProduct{
			sku: "IOOPT", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"storageType": "I/O-Optimized", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.3047"}},
		},
	)
	bc := newTestBulkClient("AmazonDocDB", "us-east-1", f)
	ctx := context.Background()

	prices, err := documentDBInstanceIOOptimizedPrices(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("documentDBInstanceIOOptimizedPrices: %v", err)
	}
	if got := prices["db.r5.large"]; got != 0.3047 {
		t.Errorf("db.r5.large = %v, want 0.3047 (must not cross-match the Standard basis's 0.277)", got)
	}
}

// TestNeptuneInstanceIOOptimizedPricesExcludesStandardBasis mirrors
// TestDocumentDBInstanceIOOptimizedPricesExcludesStandardBasis for Neptune,
// which uses "volumeType"/"I/O Optimized" (space, not hyphen) instead of
// DocumentDB's "storageType"/"I/O-Optimized".
func TestNeptuneInstanceIOOptimizedPricesExcludesStandardBasis(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STANDARD", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"volumeType": "Standard", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.348"}},
		},
		bulkFixtureProduct{
			sku: "IOOPT", productFamily: "Database Instance",
			attributes: map[string]string{
				"regionCode": "us-east-1", "instanceType": "db.r5.large",
				"volumeType": "I/O Optimized", "currentGeneration": "Yes",
			},
			onDemand: []fixtureDimension{{unit: "Hrs", beginRange: "0", endRange: "Inf", usd: "0.3828"}},
		},
	)
	bc := newTestBulkClient("AmazonNeptune", "us-east-1", f)
	ctx := context.Background()

	prices, err := neptuneInstanceIOOptimizedPrices(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("neptuneInstanceIOOptimizedPrices: %v", err)
	}
	if got := prices["db.r5.large"]; got != 0.3828 {
		t.Errorf("db.r5.large = %v, want 0.3828 (must not cross-match the Standard basis's 0.348)", got)
	}
}
