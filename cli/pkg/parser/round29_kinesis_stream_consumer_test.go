package parser

import (
	"encoding/json"
	"testing"
)

// TestLoadCloudFormationRecognizesKinesisStreamConsumer covers round 29's
// AWS::Kinesis::StreamConsumer fix. Before this round, cloudformation.go had
// no case for this real CloudFormation resource type at all (confirmed:
// schema.cloudformation.us-east-1.amazonaws.com/aws-kinesis-streamconsumer.json)
// — the generic fallback's normalizeCFNResourceType turned
// "Kinesis::StreamConsumer" into "kinesis_streamconsumer" (no separating
// underscore), which never matched pkg/cost.HourlyRate's
// "kinesis_stream_consumer" case, so a real CloudFormation-declared Enhanced
// Fan-Out consumer silently priced $0 with no unpriced note at all. Its
// StreamARN is only reachable via Fn::GetAtt in a real template (Ref on
// AWS::Kinesis::Stream returns the Name, not the Arn), and this codebase
// leaves Fn::GetAtt unresolved project-wide, so KinesisConsumerShardCount
// deliberately stays 0 here -- see pkg/cost.HourlyRate's
// "kinesis_stream_consumer" case for how that surfaces as an explicit
// unpriced note rather than a silent $0.
func TestLoadCloudFormationRecognizesKinesisStreamConsumer(t *testing.T) {
	const sample = `{
  "Resources": {
    "MyConsumer": {
      "Type": "AWS::Kinesis::StreamConsumer",
      "Properties": {
        "ConsumerName": "my-consumer",
        "StreamARN": {"Fn::GetAtt": ["MyStream", "Arn"]}
      }
    }
  }
}`
	infra, err := loadCloudFormationBytes([]byte(sample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "kinesis_stream_consumer" {
		t.Errorf("MyConsumer.Type = %q, want \"kinesis_stream_consumer\" (was silently \"kinesis_streamconsumer\"/priced $0 before round 29)", r.Type)
	}
	if r.KinesisConsumerShardCount != 0 {
		t.Errorf("MyConsumer.KinesisConsumerShardCount = %d, want 0 (Fn::GetAtt-only StreamARN stays deliberately unresolved for CFN)", r.KinesisConsumerShardCount)
	}
}

// TestLoadPulumiResolvesKinesisStreamConsumerShardCount covers round 29's
// aws:kinesis/streamConsumer:StreamConsumer fix. Before this round, pulumi.go
// had no case for this real pulumi-aws resource type at all (confirmed:
// unpkg.com/@pulumi/aws@7.43.0/kinesis/streamConsumer.d.ts) — the generic
// fallback's normalizePulumiResourceType turned "kinesis/streamConsumer"
// into "kinesis_streamconsumer" (no separating underscore), same silent-$0
// mismatch as CloudFormation's. Unlike CloudFormation, a Pulumi stack
// export's Inputs carry the real resolved streamArn value (not an
// unresolved Fn::GetAtt), so this cross-references the owning stream's own
// resolved shardCount via crossRefs.kinesisStreamShardCount.
func TestLoadPulumiResolvesKinesisStreamConsumerShardCount(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:kinesis/stream:Stream::s", "type": "aws:kinesis/stream:Stream", "custom": true,
       "inputs": {"shardCount": 4},
       "outputs": {"arn": "arn:aws:kinesis:us-east-1:123456789012:stream/s"}},
      {"urn": "urn:pulumi:stack::proj::aws:kinesis/streamConsumer:StreamConsumer::c", "type": "aws:kinesis/streamConsumer:StreamConsumer", "custom": true,
       "inputs": {"streamArn": "arn:aws:kinesis:us-east-1:123456789012:stream/s"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}
	found := false
	for _, r := range infra.Resources {
		if r.Type == "kinesis_stream_consumer" {
			found = true
			if r.KinesisConsumerShardCount != 4 {
				t.Errorf("c.KinesisConsumerShardCount = %d, want 4 (cross-referenced from owning stream's shardCount)", r.KinesisConsumerShardCount)
			}
			if r.KinesisConsumerStream != "s" {
				t.Errorf("c.KinesisConsumerStream = %q, want s", r.KinesisConsumerStream)
			}
		}
	}
	if !found {
		t.Fatalf("no kinesis_stream_consumer resource found in %+v", infra.Resources)
	}
}

// A consumer inside a module names its stream by the full address, the one
// the stream's own resource carries: a what-if on the shards matches on it.
func TestKinesisConsumerStreamAddress(t *testing.T) {
	const plan = `{
  "planned_values": {"root_module": {"child_modules": [{"address": "module.svc", "resources": [
    {"address": "module.svc.aws_kinesis_stream.s", "mode": "managed", "type": "aws_kinesis_stream", "name": "s", "values": {"shard_count": 4}},
    {"address": "module.svc.aws_kinesis_stream_consumer.c", "mode": "managed", "type": "aws_kinesis_stream_consumer", "name": "c", "values": {}}
  ]}]}},
  "configuration": {"root_module": {"module_calls": {"svc": {"module": {"resources": [
    {"address": "aws_kinesis_stream.s", "type": "aws_kinesis_stream", "name": "s"},
    {"address": "aws_kinesis_stream_consumer.c", "type": "aws_kinesis_stream_consumer", "name": "c", "expressions": {
      "stream_arn": {"references": ["aws_kinesis_stream.s.arn", "aws_kinesis_stream.s"]}}}
  ]}}}}}
}`
	var show terraformShow
	if err := json.Unmarshal([]byte(plan), &show); err != nil {
		t.Fatal(err)
	}
	got := kinesisConsumerShardCounts(show)["module.svc.aws_kinesis_stream_consumer.c"]
	if want := (kinesisConsumerRef{stream: "module.svc.aws_kinesis_stream.s", shards: 4}); got != want {
		t.Errorf("ref = %+v, want %+v", got, want)
	}
}
