package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestSQSFifoQueueDispatch covers a round-23 finding: aws_sqs_queue's real
// declared fifo_queue was never read in any of the 3 formats, so every FIFO
// queue silently priced at the cheaper Standard per-request rate (confirmed
// against the real bulk offer file: FIFO is a real, separate, ~46% pricier
// SKU).
func TestSQSFifoQueueDispatch(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_sqs_queue.fifo",
						"type": "aws_sqs_queue",
						"name": "fifo",
						"values": {"name": "orders.fifo", "fifo_queue": true}
					},
					{
						"address": "aws_sqs_queue.standard",
						"type": "aws_sqs_queue",
						"name": "standard",
						"values": {"name": "orders"}
					}
				]
			}
		}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if got := byName["fifo"].Type; got != "sqs_fifo" {
		t.Errorf("fifo: Type = %q, want sqs_fifo", got)
	}
	if got := byName["standard"].Type; got != "sqs" {
		t.Errorf("standard: Type = %q, want sqs (undeclared fifo_queue defaults to Standard)", got)
	}

	const cfnSample = `{
  "Resources": {
    "Fifo": {"Type": "AWS::SQS::Queue", "Properties": {"QueueName": "orders.fifo", "FifoQueue": true}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnFifo model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "Fifo" {
			cfnFifo = r
		}
	}
	if cfnFifo.Type != "sqs_fifo" {
		t.Errorf("CFN Fifo: Type = %q, want sqs_fifo", cfnFifo.Type)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:sqs/queue:Queue::fifo", "type": "aws:sqs/queue:Queue", "custom": true, "inputs": {"name": "orders.fifo", "fifoQueue": true}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiFifo model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "fifo" {
			pulumiFifo = r
		}
	}
	if pulumiFifo.Type != "sqs_fifo" {
		t.Errorf("Pulumi fifo: Type = %q, want sqs_fifo", pulumiFifo.Type)
	}
}

// TestInferTerraformRegionIgnoresNonRegionLocationAttribute is a regression
// test for a real, previously untested bug: inferTerraformRegion treated any
// resource's "location" attribute as a region candidate, the same way it
// treats availability_zone. Every real AWS resource type that actually has
// an attribute by that name uses it for something else entirely --
// aws_dx_connection/aws_dx_hosted_connection/aws_dx_lag's `location` is a
// Direct Connect physical colocation facility code ("EqDC2", "CoreSite NY1",
// ...), and aws_guardduty_ipset/aws_guardduty_threatintelset's `location` is
// an S3 object URI -- so treating either as a region either silently
// mispriced the resource under a nonexistent region or, worse, hard-failed
// the entire run when the price catalog had no data for that bogus region at
// all (observed with a real aws_dx_connection declaring
// location = "EqDC2": the whole `analyze` run aborted with "no prices found
// for region \"eqdc2\"" instead of just pricing the connection under the
// provider's real region).
func TestInferTerraformRegionIgnoresNonRegionLocationAttribute(t *testing.T) {
	values := map[string]interface{}{
		"location": "EqDC2",
	}
	if got := inferTerraformRegion(values); got != "" {
		t.Errorf("inferTerraformRegion(%+v) = %q, want \"\" (location must not be read as a region)", values, got)
	}
}

// TestInferTerraformRegionStillResolvesRealSignals confirms the fix above
// didn't collaterally break the real, still-supported region signals:
// region, aws_region, and an availability_zone suffix.
func TestInferTerraformRegionStillResolvesRealSignals(t *testing.T) {
	cases := []struct {
		name   string
		values map[string]interface{}
		want   string
	}{
		{"region", map[string]interface{}{"region": "eu-west-1"}, "eu-west-1"},
		{"aws_region", map[string]interface{}{"aws_region": "ap-southeast-2"}, "ap-southeast-2"},
		{"availability_zone", map[string]interface{}{"availability_zone": "us-east-1a"}, "us-east-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := inferTerraformRegion(tc.values); got != tc.want {
				t.Errorf("inferTerraformRegion(%+v) = %q, want %q", tc.values, got, tc.want)
			}
		})
	}
}
