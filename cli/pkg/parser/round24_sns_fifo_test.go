package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestSNSFifoTopicDispatch covers a round-24 finding: aws_sns_topic's real
// declared fifo_topic was never read in any of the 3 formats, so every FIFO
// topic silently priced at Standard's pricier per-request rate (confirmed
// against the real bulk offer file: FIFO is a real, separate, cheaper,
// no-free-tier SKU) — same shape as round 23's SQS fifo_queue gap.
func TestSNSFifoTopicDispatch(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_sns_topic.fifo",
						"type": "aws_sns_topic",
						"name": "fifo",
						"values": {"name": "alerts.fifo", "fifo_topic": true}
					},
					{
						"address": "aws_sns_topic.standard",
						"type": "aws_sns_topic",
						"name": "standard",
						"values": {"name": "alerts"}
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
	if got := byName["fifo"].Type; got != "sns_fifo" {
		t.Errorf("fifo: Type = %q, want sns_fifo", got)
	}
	if got := byName["standard"].Type; got != "sns" {
		t.Errorf("standard: Type = %q, want sns (undeclared fifo_topic defaults to Standard)", got)
	}

	const cfnSample = `{
  "Resources": {
    "Fifo": {"Type": "AWS::SNS::Topic", "Properties": {"TopicName": "alerts.fifo", "FifoTopic": true}}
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
	if cfnFifo.Type != "sns_fifo" {
		t.Errorf("CFN Fifo: Type = %q, want sns_fifo", cfnFifo.Type)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:sns/topic:Topic::fifo", "type": "aws:sns/topic:Topic", "custom": true, "inputs": {"name": "alerts.fifo", "fifoTopic": true}}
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
	if pulumiFifo.Type != "sns_fifo" {
		t.Errorf("Pulumi fifo: Type = %q, want sns_fifo", pulumiFifo.Type)
	}
}
