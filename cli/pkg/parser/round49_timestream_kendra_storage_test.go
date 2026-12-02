package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 49 follow-ups: Timestream for InfluxDB's allocated_storage /
// db_storage_type and Kendra's capacity_units block were declared but no
// parser read them.

func TestTerraformTimestreamInfluxDBReadsStorage(t *testing.T) {
	const sample = `{
  "version": 4,
  "resources": [
    {"mode": "managed", "type": "aws_timestreaminfluxdb_db_instance", "name": "influx", "instances": [{"attributes": {"id": "x", "db_instance_type": "db.influx.large", "allocated_storage": 400, "db_storage_type": "InfluxIOIncludedT2"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	r := infra.Resources[0]
	if r.SizeGB != 400 || r.VolumeType != "influxioincludedt2" {
		t.Errorf("r = %+v, want SizeGB=400 VolumeType=influxioincludedt2", r)
	}
}

func TestCloudFormationTimestreamInfluxDBReadsStorage(t *testing.T) {
	const cfn = `{"Resources": {"Influx": {"Type": "AWS::Timestream::InfluxDBInstance", "Properties": {
    "DbInstanceType": "db.influx.large", "AllocatedStorage": 200, "DbStorageType": "InfluxIOIncludedT3"}}}}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if r := infra.Resources[0]; r.SizeGB != 200 || r.VolumeType != "influxioincludedt3" {
		t.Errorf("r = %+v, want SizeGB=200 VolumeType=influxioincludedt3", r)
	}
}

func TestTerraformKendraIndexReadsCapacityUnits(t *testing.T) {
	const sample = `{
  "version": 4,
  "resources": [
    {"mode": "managed", "type": "aws_kendra_index", "name": "idx", "instances": [{"attributes": {"id": "x", "edition": "ENTERPRISE_EDITION", "capacity_units": [{"query_capacity_units": 3, "storage_capacity_units": 5}]}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	r := infra.Resources[0]
	if r.Type != "kendra_index" || r.InstanceType != "enterprise" || r.KendraQueryCapacityUnits != 3 || r.KendraStorageCapacityUnits != 5 {
		t.Errorf("r = %+v, want kendra_index enterprise query=3 storage=5", r)
	}
}

func TestCloudFormationKendraIndexReadsCapacityUnits(t *testing.T) {
	const cfn = `{"Resources": {"Idx": {"Type": "AWS::Kendra::Index", "Properties": {
    "Edition": "ENTERPRISE_EDITION", "CapacityUnits": {"QueryCapacityUnits": 2, "StorageCapacityUnits": 4}}}}}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if r := infra.Resources[0]; r.KendraQueryCapacityUnits != 2 || r.KendraStorageCapacityUnits != 4 {
		t.Errorf("r = %+v, want query=2 storage=4", r)
	}
}

func TestPulumiKendraAndTimestreamExtraReads(t *testing.T) {
	const stack = `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:kendra/index:Index::idx", "type": "aws:kendra/index:Index", "custom": true,
      "inputs": {"edition": "ENTERPRISE_EDITION", "capacityUnits": {"queryCapacityUnits": 6, "storageCapacityUnits": 1}}},
    {"urn": "urn:pulumi:s::p::aws:timestreaminfluxdb/dbInstance:DbInstance::influx", "type": "aws:timestreaminfluxdb/dbInstance:DbInstance", "custom": true,
      "inputs": {"dbInstanceType": "db.influx.large", "allocatedStorage": 500, "dbStorageType": "InfluxIOIncludedT1"}}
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
	if r := byName["idx"]; r.KendraQueryCapacityUnits != 6 || r.KendraStorageCapacityUnits != 1 {
		t.Errorf("idx = %+v, want query=6 storage=1", r)
	}
	if r := byName["influx"]; r.SizeGB != 500 || r.VolumeType != "influxioincludedt1" {
		t.Errorf("influx = %+v, want SizeGB=500 VolumeType=influxioincludedt1", r)
	}
}
