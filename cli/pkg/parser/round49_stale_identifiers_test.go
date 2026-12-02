package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 49: several pricing-parser resource identifiers had never matched a
// real provider resource, so the resources they were meant to price fell
// through to $0 in Terraform and/or Pulumi:
//
//   - Terraform "aws_timestreaminfluxdb_instance"      -> real: "aws_timestreaminfluxdb_db_instance"
//   - Pulumi   "aws:timestreaminfluxdb/instance:Instance"        -> "aws:timestreaminfluxdb/dbInstance:DbInstance"
//   - Pulumi   "aws:ec2/verifiedAccessEndpoint:VerifiedAccessEndpoint" -> "aws:verifiedaccess/endpoint:Endpoint"
//   - Pulumi   "aws:osis/pipeline:Pipeline"           -> "aws:opensearchingest/pipeline:Pipeline"
//   - Pulumi   "aws:docdbelastic/cluster:Cluster"     -> "aws:docdb/elasticCluster:ElasticCluster"
//   - Pulumi   "aws:kinesisvideo/stream:Stream"       -> "aws:kinesis/videoStream:VideoStream"
//
// These tests pin the corrected identifiers to the model type they must
// resolve to.

func TestTerraformTimestreamInfluxDBRealResourceName(t *testing.T) {
	const sample = `{
  "version": 4,
  "resources": [
    {"mode": "managed", "type": "aws_timestreaminfluxdb_db_instance", "name": "influx", "instances": [{"attributes": {"id": "influx", "db_instance_type": "db.influx.large", "deployment_type": "WITH_MULTIAZ_STANDBY"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	r := infra.Resources[0]
	if r.Type != "timestream_influxdb_instance" || r.InstanceType != "db.influx.large" || !r.MultiAZ {
		t.Errorf("r = %+v, want timestream_influxdb_instance db.influx.large MultiAZ=true", r)
	}
}

func TestPulumiCorrectedResourceTokens(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:timestreaminfluxdb/dbInstance:DbInstance::influx", "type": "aws:timestreaminfluxdb/dbInstance:DbInstance", "custom": true,
      "inputs": {"dbInstanceType": "db.influx.large", "deploymentType": "SINGLE_AZ"}},
    {"urn": "urn:pulumi:s::p::aws:verifiedaccess/endpoint:Endpoint::va", "type": "aws:verifiedaccess/endpoint:Endpoint", "custom": true,
      "inputs": {"endpointType": "load-balancer"}},
    {"urn": "urn:pulumi:s::p::aws:opensearchingest/pipeline:Pipeline::osis", "type": "aws:opensearchingest/pipeline:Pipeline", "custom": true,
      "inputs": {"minUnits": 3}},
    {"urn": "urn:pulumi:s::p::aws:docdb/elasticCluster:ElasticCluster::de", "type": "aws:docdb/elasticCluster:ElasticCluster", "custom": true,
      "inputs": {"shardCapacity": 4, "shardCount": 2}},
    {"urn": "urn:pulumi:s::p::aws:kinesis/videoStream:VideoStream::kvs", "type": "aws:kinesis/videoStream:VideoStream", "custom": true,
      "inputs": {"name": "cams", "dataRetentionInHours": 24}}
  ]}
}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	checks := map[string]struct {
		wantType string
		wantMin  int // minimum Count (0 = don't care)
	}{
		"influx": {"timestream_influxdb_instance", 0},
		"va":     {"verifiedaccess_endpoint", 0},
		"osis":   {"osis_pipeline", 3},
		"de":     {"docdb_elastic_cluster", 8},
		"kvs":    {"kinesis_video_stream", 0},
	}
	for name, want := range checks {
		r, ok := byName[name]
		if !ok {
			t.Errorf("%s: not parsed (token not recognized)", name)
			continue
		}
		if r.Type != want.wantType {
			t.Errorf("%s: Type = %q, want %q", name, r.Type, want.wantType)
		}
		if want.wantMin > 0 && r.Count != want.wantMin {
			t.Errorf("%s: Count = %d, want %d", name, r.Count, want.wantMin)
		}
	}
}
