package usagefile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestApplyKinesisStreamFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.yaml")
	yaml := `version: "0.1"
resources:
  aws_kinesis_stream.od:
    monthly_gb: 100
    monthly_read_gb: 250
  aws_kinesis_stream.prov:
    monthly_put_payload_units: 5000000
  aws_lambda_function.f:
    monthly_read_gb: 9
`
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	out := Apply(model.Infrastructure{Resources: []model.Resource{
		{Type: "kinesis_stream", Address: "aws_kinesis_stream.od"},
		{Type: "kinesis_stream", Address: "aws_kinesis_stream.prov"},
		{Type: "lambda_function", Address: "aws_lambda_function.f"},
	}}, f)
	od, prov, fn := out.Resources[0], out.Resources[1], out.Resources[2]
	if od.MonthlyUsageQuantity != 100 || od.ReadGB != 250 {
		t.Errorf("on-demand: written %v, read %v", od.MonthlyUsageQuantity, od.ReadGB)
	}
	if prov.KinesisPutPayloadUnits != 5e6 {
		t.Errorf("provisioned: PUT payload units %v", prov.KinesisPutPayloadUnits)
	}
	if fn.ReadGB != 0 {
		t.Errorf("a Kinesis field on a non-Kinesis resource must be ignored, got %v", fn.ReadGB)
	}
}

func TestApplyMSKServerlessFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.yaml")
	if err := os.WriteFile(path, []byte("resources:\n  aws_msk_serverless_cluster.s:\n    partitions: 100\n    monthly_gb: 3100\n    monthly_read_gb: 6200\n    monthly_stored_gb: 100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r := Apply(model.Infrastructure{Resources: []model.Resource{{Type: "msk_serverless_cluster", Address: "aws_msk_serverless_cluster.s"}}}, f).Resources[0]
	if r.MSKPartitions != 100 || r.MonthlyUsageQuantity != 3100 || r.ReadGB != 6200 || r.StoredGB != 100 {
		t.Errorf("got partitions %v, in %v, out %v, stored %v", r.MSKPartitions, r.MonthlyUsageQuantity, r.ReadGB, r.StoredGB)
	}
}

func TestApplyRoute53HealthCheckEndpoint(t *testing.T) {
	f := File{Resources: map[string]ResourceUsage{"aws_route53_health_check.h": {Endpoint: "non_aws"}}}
	r := Apply(model.Infrastructure{Resources: []model.Resource{{Type: "route53_health_check", Address: "aws_route53_health_check.h"}}}, f).Resources[0]
	if r.Route53HealthCheckEndpoint != "non_aws" {
		t.Errorf("endpoint = %q, want non_aws", r.Route53HealthCheckEndpoint)
	}
}

func TestApplyKinesisRetentionAndEFOFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.yaml")
	if err := os.WriteFile(path, []byte(`version: "0.1"
resources:
  aws_kinesis_stream.s:
    monthly_retained_gb: 300
    monthly_long_term_read_gb: 40
    monthly_efo_read_gb: 70
  aws_kinesis_stream.zero:
    monthly_retained_gb: 0
`), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	out := Apply(model.Infrastructure{Resources: []model.Resource{
		{Type: "kinesis_stream", Address: "aws_kinesis_stream.s"},
		{Type: "kinesis_stream", Address: "aws_kinesis_stream.zero"},
	}}, f)
	s, zero := out.Resources[0], out.Resources[1]
	if s.KinesisRetainedGB != 300 || s.KinesisLongTermReadGB != 40 || s.KinesisEFOReadGB != 70 {
		t.Errorf("retained %v, long-term read %v, EFO read %v", s.KinesisRetainedGB, s.KinesisLongTermReadGB, s.KinesisEFOReadGB)
	}
	if !zero.DeclaredZeroUsage {
		t.Error("monthly_retained_gb: 0 must mean no retained data, not 'not declared'")
	}
}

func TestApplyMSKTieredStorageFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.yaml")
	if err := os.WriteFile(path, []byte(`version: "0.1"
resources:
  aws_msk_cluster.k:
    monthly_tiered_stored_gb: 5000
    monthly_tiered_read_gb: 200
`), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	k := Apply(model.Infrastructure{Resources: []model.Resource{{Type: "msk_cluster", Address: "aws_msk_cluster.k"}}}, f).Resources[0]
	if k.MSKTieredStoredGB != 5000 || k.MSKTieredReadGB != 200 {
		t.Errorf("tiered stored %v, read %v", k.MSKTieredStoredGB, k.MSKTieredReadGB)
	}
}
