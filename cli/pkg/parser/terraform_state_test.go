package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// sampleStateWithID mirrors a real terraform.tfstate: one aws_instance that
// already exists (a real "id"/"arn" Terraform recorded from its last apply)
// and one aws_db_instance with no "id" at all — standing in for a resource
// a plan would show mid-create, before Terraform knows its real identifier.
const sampleStateWithID = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "mode": "managed",
      "type": "aws_instance",
      "name": "web",
      "instances": [
        {
          "attributes": {
            "id": "i-0123456789abcdef0",
            "arn": "arn:aws:ec2:us-east-1:123456789012:instance/i-0123456789abcdef0",
            "instance_type": "t3.medium",
            "ami": "ami-0123456789"
          }
        }
      ]
    },
    {
      "mode": "managed",
      "type": "aws_db_instance",
      "name": "not_yet_applied",
      "instances": [
        {
          "attributes": {
            "instance_class": "db.t3.micro",
            "engine": "mysql"
          }
        }
      ]
    },
    {
      "mode": "data",
      "type": "aws_availability_zones",
      "name": "available",
      "instances": [
        {"attributes": {"id": "us-east-1"}}
      ]
    }
  ]
}`

// flattenResources walks resources and their Children — buildResourceTree's
// module-grouping heuristic can nest an unrelated root-level resource under
// another one when neither is a vpc/subnet (see findModuleRootNode), so a
// resource-ID assertion needs to search the whole tree, not just the
// top-level slice, same as pkg/finops.flattenWithCost does in production.
func flattenResources(resources []model.Resource) []model.Resource {
	var out []model.Resource
	for _, r := range resources {
		out = append(out, r)
		out = append(out, flattenResources(r.Children)...)
	}
	return out
}

func TestLoadTerraformStateCapturesResourceID(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithID))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}

	var instance, db *struct {
		ResourceID, ARN string
	}
	for _, r := range flattenResources(infra.Resources) {
		switch r.Type {
		case "ec2":
			instance = &struct{ ResourceID, ARN string }{r.ResourceID, r.ARN}
		case "rds":
			db = &struct{ ResourceID, ARN string }{r.ResourceID, r.ARN}
		}
	}

	if instance == nil {
		t.Fatal("expected an ec2 resource in the parsed infrastructure")
	}
	if instance.ResourceID != "i-0123456789abcdef0" {
		t.Errorf("ec2 ResourceID = %q, want %q", instance.ResourceID, "i-0123456789abcdef0")
	}
	if instance.ARN != "arn:aws:ec2:us-east-1:123456789012:instance/i-0123456789abcdef0" {
		t.Errorf("ec2 ARN = %q, want the fixture's arn", instance.ARN)
	}

	if db == nil {
		t.Fatal("expected an rds resource in the parsed infrastructure")
	}
	if db.ResourceID != "" {
		t.Errorf("rds ResourceID = %q, want empty (no \"id\" attribute in the fixture, mirroring a not-yet-applied resource)", db.ResourceID)
	}

	// Data sources aren't billable resources and are dropped before
	// buildResourceTree ever runs (flattenTerraformStateResources skips
	// mode != "managed") — confirm no ResourceID leaked in from one.
	for _, r := range infra.Resources {
		if r.Name == "available" {
			t.Errorf("data source %q should have been skipped entirely, not turned into a resource", r.Name)
		}
	}
}

// sampleStateWithLambda mirrors a real terraform.tfstate with a Lambda
// function inside a module, to confirm both Address (used to match a
// --usage file entry) and the real, always-declared memory_size attribute
// get extracted.
const sampleStateWithLambda = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "module": "module.api",
      "mode": "managed",
      "type": "aws_lambda_function",
      "name": "handler",
      "instances": [
        {
          "attributes": {
            "id": "my-handler-function",
            "memory_size": 1024
          }
        }
      ]
    },
    {
      "module": "module.api",
      "mode": "managed",
      "type": "aws_lambda_function",
      "name": "graviton_handler",
      "instances": [
        {
          "attributes": {
            "id": "my-graviton-function",
            "memory_size": 512,
            "architectures": ["arm64"]
          }
        }
      ]
    }
  ]
}`

func TestLoadTerraformStateCapturesAddressAndLambdaMemory(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithLambda))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}

	all := flattenResources(infra.Resources)
	if len(all) != 2 {
		t.Fatalf("len(all) = %d, want 2", len(all))
	}
	r := all[0]

	if r.Type != "lambda_function" {
		t.Fatalf("Type = %q, want %q", r.Type, "lambda_function")
	}
	if r.LambdaMemoryMB != 1024 {
		t.Errorf("LambdaMemoryMB = %d, want 1024 (a real, always-declared Terraform attribute)", r.LambdaMemoryMB)
	}
	if r.LambdaArchitecture != "" {
		t.Errorf("LambdaArchitecture = %q, want %q (no architectures declared defaults to x86_64)", r.LambdaArchitecture, "")
	}
	wantAddress := "module.api.aws_lambda_function.handler"
	if r.Address != wantAddress {
		t.Errorf("Address = %q, want %q", r.Address, wantAddress)
	}
	if r.ResourceID != "my-handler-function" {
		t.Errorf("ResourceID = %q, want %q (aws_lambda_function's id is the function name)", r.ResourceID, "my-handler-function")
	}

	arm := all[1]
	if arm.LambdaArchitecture != "arm64" {
		t.Errorf("LambdaArchitecture = %q, want %q", arm.LambdaArchitecture, "arm64")
	}
}

// sampleStateWithFullRDSAndDynamo mirrors a real terraform.tfstate for an
// applied aws_db_instance and aws_dynamodb_table with their common
// capacity/pricing-relevant attributes set — regression coverage for a bug
// where convertTerraformResource only carried over Type/Name/Region for
// these two resource types, silently discarding instance_class,
// allocated_storage, storage_type, multi_az, backup_retention_period,
// billing_mode, read_capacity, write_capacity, and table_class. That made
// every Terraform-sourced RDS/DynamoDB estimate fall back to a flat,
// generic default regardless of what was actually declared — on a real
// example (db.t3.medium, 50GB gp3, Multi-AZ, 7-day backups), the total
// monthly estimate for that one resource was wrong by roughly 10x
// ($11.68 vs the correct $107.56).
const sampleStateWithFullRDSAndDynamo = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "mode": "managed",
      "type": "aws_db_instance",
      "name": "primary",
      "instances": [
        {
          "attributes": {
            "instance_class": "db.t3.medium",
            "engine": "postgres",
            "allocated_storage": 50,
            "storage_type": "gp3",
            "multi_az": true,
            "backup_retention_period": 7
          }
        }
      ]
    },
    {
      "mode": "managed",
      "type": "aws_dynamodb_table",
      "name": "provisioned_table",
      "instances": [
        {
          "attributes": {
            "billing_mode": "PROVISIONED",
            "read_capacity": 10,
            "write_capacity": 5,
            "table_class": "STANDARD_INFREQUENT_ACCESS",
            "global_secondary_index": [
              {"name": "gsi1", "read_capacity": 10, "write_capacity": 5},
              {"name": "gsi2", "read_capacity": 8, "write_capacity": 4}
            ],
            "replica": [
              {"region_name": "us-east-2"},
              {"region_name": "us-west-2"}
            ]
          }
        }
      ]
    },
    {
      "mode": "managed",
      "type": "aws_dynamodb_table",
      "name": "on_demand_table",
      "instances": [
        {
          "attributes": {
            "billing_mode": "PAY_PER_REQUEST"
          }
        }
      ]
    }
  ]
}`

func TestLoadTerraformStateCapturesRDSInstanceAttributes(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithFullRDSAndDynamo))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}

	var db *model.Resource
	for _, r := range flattenResources(infra.Resources) {
		if r.Type == "rds" {
			db = &r
		}
	}
	if db == nil {
		t.Fatal("expected an rds resource in the parsed infrastructure")
	}
	if db.InstanceType != "db.t3.medium" {
		t.Errorf("InstanceType = %q, want %q (from instance_class)", db.InstanceType, "db.t3.medium")
	}
	if db.SizeGB != 50 {
		t.Errorf("SizeGB = %d, want 50 (from allocated_storage)", db.SizeGB)
	}
	if db.VolumeType != "gp3" {
		t.Errorf("VolumeType = %q, want %q (from storage_type)", db.VolumeType, "gp3")
	}
	if !db.MultiAZ {
		t.Error("MultiAZ = false, want true (from multi_az)")
	}
	if db.BackupDays != 7 {
		t.Errorf("BackupDays = %d, want 7 (from backup_retention_period)", db.BackupDays)
	}
}

func TestLoadTerraformStateCapturesDynamoDBAttributes(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithFullRDSAndDynamo))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}

	var provisioned, onDemand *model.Resource
	for _, r := range flattenResources(infra.Resources) {
		if r.Type != "dynamodb_table" {
			continue
		}
		switch r.Name {
		case "provisioned_table":
			provisioned = &r
		case "on_demand_table":
			onDemand = &r
		}
	}

	if provisioned == nil {
		t.Fatal("expected a dynamodb_table resource named provisioned_table")
	}
	if provisioned.DynamoMode != "provisioned" {
		t.Errorf("DynamoMode = %q, want %q (from billing_mode=PROVISIONED)", provisioned.DynamoMode, "provisioned")
	}
	if provisioned.DynamoRCU != 10 {
		t.Errorf("DynamoRCU = %d, want 10 (from read_capacity)", provisioned.DynamoRCU)
	}
	if provisioned.DynamoWCU != 5 {
		t.Errorf("DynamoWCU = %d, want 5 (from write_capacity)", provisioned.DynamoWCU)
	}
	if provisioned.TableClass != "STANDARD_INFREQUENT_ACCESS" {
		t.Errorf("TableClass = %q, want %q (from table_class)", provisioned.TableClass, "STANDARD_INFREQUENT_ACCESS")
	}
	if provisioned.DynamoGSIRCU != 18 {
		t.Errorf("DynamoGSIRCU = %d, want 18 (10+8 summed across both global_secondary_index blocks)", provisioned.DynamoGSIRCU)
	}
	if provisioned.DynamoGSIWCU != 9 {
		t.Errorf("DynamoGSIWCU = %d, want 9 (5+4 summed across both global_secondary_index blocks)", provisioned.DynamoGSIWCU)
	}
	if provisioned.DynamoReplicaCount != 2 {
		t.Errorf("DynamoReplicaCount = %d, want 2 (from the two replica blocks)", provisioned.DynamoReplicaCount)
	}

	if onDemand == nil {
		t.Fatal("expected a dynamodb_table resource named on_demand_table")
	}
	if onDemand.DynamoMode != "on-demand" {
		t.Errorf("DynamoMode = %q, want %q (from billing_mode=PAY_PER_REQUEST)", onDemand.DynamoMode, "on-demand")
	}
}

const sampleStateWithVerifiedAccessAndLattice = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "mode": "managed",
      "type": "aws_verifiedaccess_endpoint",
      "name": "http_endpoint",
      "instances": [
        {"attributes": {"endpoint_type": "load-balancer"}}
      ]
    },
    {
      "mode": "managed",
      "type": "aws_verifiedaccess_endpoint",
      "name": "cidr_endpoint",
      "instances": [
        {"attributes": {"endpoint_type": "cidr"}}
      ]
    },
    {
      "mode": "managed",
      "type": "aws_vpclattice_service",
      "name": "example",
      "instances": [
        {"attributes": {"name": "example"}}
      ]
    },
    {
      "mode": "managed",
      "type": "aws_prometheus_scraper",
      "name": "example_scraper",
      "instances": [
        {"attributes": {"id": "s-01234567-abcd-1234-abcd-012345678901"}}
      ]
    }
  ]
}`

func TestLoadTerraformStateVerifiedAccessEndpointTypePicksRightRate(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithVerifiedAccessAndLattice))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}

	types := map[string]string{}
	for _, r := range flattenResources(infra.Resources) {
		types[r.Name] = r.Type
	}

	if types["http_endpoint"] != "verifiedaccess_endpoint" {
		t.Errorf("http_endpoint Type = %q, want %q (endpoint_type=load-balancer is HTTP)", types["http_endpoint"], "verifiedaccess_endpoint")
	}
	if types["cidr_endpoint"] != "verifiedaccess_endpoint_non_http" {
		t.Errorf("cidr_endpoint Type = %q, want %q (endpoint_type=cidr is non-HTTP)", types["cidr_endpoint"], "verifiedaccess_endpoint_non_http")
	}
	if types["example"] != "vpclattice_service" {
		t.Errorf("example Type = %q, want %q", types["example"], "vpclattice_service")
	}
	if types["example_scraper"] != "prometheus_scraper" {
		t.Errorf("example_scraper Type = %q, want %q", types["example_scraper"], "prometheus_scraper")
	}
}

const sampleStateWithDataSyncTask = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "mode": "managed",
      "type": "aws_datasync_task",
      "name": "basic_task",
      "instances": [
        {"attributes": {"id": "arn:aws:datasync:us-east-1:111122223333:task/task-0123456789abcdef0"}}
      ]
    },
    {
      "mode": "managed",
      "type": "aws_datasync_task",
      "name": "enhanced_task",
      "instances": [
        {"attributes": {"task_mode": "ENHANCED", "id": "arn:aws:datasync:us-east-1:111122223333:task/task-abcdef0123456789"}}
      ]
    }
  ]
}`

func TestLoadTerraformStateDataSyncTaskMode(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithDataSyncTask))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}

	byName := map[string]model.Resource{}
	for _, r := range flattenResources(infra.Resources) {
		byName[r.Name] = r
	}

	basic, ok := byName["basic_task"]
	if !ok {
		t.Fatal("expected a basic_task resource")
	}
	if basic.Type != "datasync_task" {
		t.Errorf("basic_task Type = %q, want datasync_task", basic.Type)
	}
	if basic.DataSyncTaskMode != "" {
		t.Errorf("basic_task DataSyncTaskMode = %q, want empty (Terraform's own default)", basic.DataSyncTaskMode)
	}
	if basic.ResourceID != "arn:aws:datasync:us-east-1:111122223333:task/task-0123456789abcdef0" {
		t.Errorf("basic_task ResourceID = %q, want the real ARN", basic.ResourceID)
	}

	enhanced, ok := byName["enhanced_task"]
	if !ok {
		t.Fatal("expected an enhanced_task resource")
	}
	if enhanced.DataSyncTaskMode != "ENHANCED" {
		t.Errorf("enhanced_task DataSyncTaskMode = %q, want ENHANCED", enhanced.DataSyncTaskMode)
	}
}

const sampleStateWithAPIGatewayRESTAndHTTP = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "mode": "managed",
      "type": "aws_api_gateway_rest_api",
      "name": "rest",
      "instances": [
        {"attributes": {"id": "abc123", "name": "production-rest-api"}}
      ]
    },
    {
      "mode": "managed",
      "type": "aws_apigatewayv2_api",
      "name": "http",
      "instances": [
        {"attributes": {"id": "xyz789", "name": "production-http-api"}}
      ]
    }
  ]
}`

func TestLoadTerraformStateAPIGatewayRESTAndHTTPTypes(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithAPIGatewayRESTAndHTTP))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}

	byName := map[string]model.Resource{}
	for _, r := range flattenResources(infra.Resources) {
		byName[r.Name] = r
	}

	rest, ok := byName["rest"]
	if !ok {
		t.Fatal("expected a rest resource")
	}
	if rest.Type != "api_gateway" || rest.APIGatewayType != "REST" {
		t.Errorf("rest = %+v, want Type=api_gateway APIGatewayType=REST", rest)
	}
	if rest.APIGatewayName != "production-rest-api" {
		t.Errorf("rest.APIGatewayName = %q, want the declared name, not the id", rest.APIGatewayName)
	}

	http, ok := byName["http"]
	if !ok {
		t.Fatal("expected an http resource")
	}
	if http.Type != "api_gateway" || http.APIGatewayType != "HTTP" {
		t.Errorf("http = %+v, want Type=api_gateway APIGatewayType=HTTP", http)
	}
	if http.APIGatewayName != "" {
		t.Errorf("http.APIGatewayName = %q, want empty (HTTP APIs use ResourceID/ApiId directly)", http.APIGatewayName)
	}
}

const sampleStateWithKinesisVideoStream = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "mode": "managed",
      "type": "aws_kinesis_video_stream",
      "name": "cams",
      "instances": [
        {"attributes": {
          "id": "arn:aws:kinesisvideo:us-east-1:111122223333:stream/prod-cams/1554978910975",
          "name": "prod-cams",
          "data_retention_in_hours": 24
        }}
      ]
    }
  ]
}`

func TestLoadTerraformStateKinesisVideoStream(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithKinesisVideoStream))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	var r *model.Resource
	for _, res := range flattenResources(infra.Resources) {
		if res.Type == "kinesis_video_stream" {
			res := res
			r = &res
		}
	}
	if r == nil {
		t.Fatal("expected a kinesis_video_stream resource")
	}
	if r.KinesisVideoStreamName != "prod-cams" {
		t.Errorf("KinesisVideoStreamName = %q, want prod-cams (the declared name, not the ARN id)", r.KinesisVideoStreamName)
	}
	if r.KinesisVideoRetentionHours != 24 {
		t.Errorf("KinesisVideoRetentionHours = %d, want 24", r.KinesisVideoRetentionHours)
	}
}

const sampleStateWithAuroraDSQLCluster = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "mode": "managed",
      "type": "aws_dsql_cluster",
      "name": "primary",
      "instances": [
        {"attributes": {"identifier": "abcde1f234ghijklmnop5qr6st", "id": "abcde1f234ghijklmnop5qr6st"}}
      ]
    }
  ]
}`

func TestLoadTerraformStateAuroraDSQLCluster(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithAuroraDSQLCluster))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	var r *model.Resource
	for _, res := range flattenResources(infra.Resources) {
		if res.Type == "aurora_dsql_cluster" {
			res := res
			r = &res
		}
	}
	if r == nil {
		t.Fatal("expected an aurora_dsql_cluster resource")
	}
	if r.ResourceID != "abcde1f234ghijklmnop5qr6st" {
		t.Errorf("ResourceID = %q, want the plain cluster identifier", r.ResourceID)
	}
}

const sampleStateWithKinesisFirehoseSources = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "mode": "managed",
      "type": "aws_kinesis_firehose_delivery_stream",
      "name": "direct_put",
      "instances": [
        {"attributes": {"name": "direct-put-stream"}}
      ]
    },
    {
      "mode": "managed",
      "type": "aws_kinesis_firehose_delivery_stream",
      "name": "kds_sourced",
      "instances": [
        {"attributes": {
          "name": "kds-stream",
          "kinesis_source_configuration": [{"kinesis_stream_arn": "arn:aws:kinesis:us-east-1:111122223333:stream/source", "role_arn": "arn:aws:iam::111122223333:role/firehose"}]
        }}
      ]
    }
  ]
}`

func TestLoadTerraformStateKinesisFirehoseSourceType(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithKinesisFirehoseSources))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range flattenResources(infra.Resources) {
		byName[r.Name] = r
	}

	direct, ok := byName["direct_put"]
	if !ok {
		t.Fatal("expected a direct_put resource")
	}
	if direct.KinesisFirehoseSourceType != "" {
		t.Errorf("direct_put KinesisFirehoseSourceType = %q, want empty (Direct PUT)", direct.KinesisFirehoseSourceType)
	}
	if direct.KinesisFirehoseStreamName != "direct-put-stream" {
		t.Errorf("direct_put KinesisFirehoseStreamName = %q, want direct-put-stream", direct.KinesisFirehoseStreamName)
	}

	kds, ok := byName["kds_sourced"]
	if !ok {
		t.Fatal("expected a kds_sourced resource")
	}
	if kds.KinesisFirehoseSourceType != "KDS" {
		t.Errorf("kds_sourced KinesisFirehoseSourceType = %q, want KDS", kds.KinesisFirehoseSourceType)
	}
}

const sampleStateWithSQSQueue = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "mode": "managed",
      "type": "aws_sqs_queue",
      "name": "jobs",
      "instances": [
        {"attributes": {"id": "https://sqs.us-east-1.amazonaws.com/111122223333/jobs-queue", "name": "jobs-queue"}}
      ]
    }
  ]
}`

func TestLoadTerraformStateSQSQueueName(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithSQSQueue))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	var r *model.Resource
	for _, res := range flattenResources(infra.Resources) {
		if res.Type == "sqs" {
			res := res
			r = &res
		}
	}
	if r == nil {
		t.Fatal("expected an sqs resource")
	}
	if r.SQSQueueName != "jobs-queue" {
		t.Errorf("SQSQueueName = %q, want jobs-queue (the declared name, not the queue URL)", r.SQSQueueName)
	}
	if r.ResourceID != "https://sqs.us-east-1.amazonaws.com/111122223333/jobs-queue" {
		t.Errorf("ResourceID = %q, want the queue URL", r.ResourceID)
	}
}

func TestLooksLikePlainTerraformDir(t *testing.T) {
	t.Run("directory with a top-level .tf file", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`provider "aws" {}`), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if !LooksLikePlainTerraformDir(dir) {
			t.Error("LooksLikePlainTerraformDir = false, want true (has a .tf file)")
		}
	})

	t.Run("empty directory", func(t *testing.T) {
		dir := t.TempDir()
		if LooksLikePlainTerraformDir(dir) {
			t.Error("LooksLikePlainTerraformDir = true, want false (no .tf files)")
		}
	})

	t.Run("only a .tf file in a subdirectory doesn't count", func(t *testing.T) {
		dir := t.TempDir()
		sub := filepath.Join(dir, "modules", "vpc")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(filepath.Join(sub, "main.tf"), []byte(`resource "aws_vpc" "x" {}`), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if LooksLikePlainTerraformDir(dir) {
			t.Error("LooksLikePlainTerraformDir = true, want false (.tf file is only in a subdirectory)")
		}
	})

	t.Run("nonexistent directory", func(t *testing.T) {
		if LooksLikePlainTerraformDir(filepath.Join(t.TempDir(), "does-not-exist")) {
			t.Error("LooksLikePlainTerraformDir = true, want false (directory doesn't exist)")
		}
	})
}

// sampleStateWithUnmappedServiceTypes mirrors a real terraform.tfstate
// declaring several AWS services this tool documents as supported (SQS,
// SNS, GuardDuty, Security Hub) whose actual Terraform resource type names
// don't match this catalog's abbreviated pricing keys — regression coverage
// for a bug where the generic "strip the aws_ prefix" fallback produced
// "sqs_queue"/"sns_topic"/"guardduty_detector"/"securityhub_account", none
// of which matched any resourceHourly/usageBasedPerUnitRates key, so every
// one of these silently priced at $0 — indistinguishable from a resource
// this tool intentionally treats as free (a subnet, a security group).
const sampleStateWithUnmappedServiceTypes = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_sqs_queue", "name": "jobs", "instances": [{"attributes": {"id": "jobs"}}]},
    {"mode": "managed", "type": "aws_sns_topic", "name": "alerts", "instances": [{"attributes": {"id": "alerts"}}]},
    {"mode": "managed", "type": "aws_guardduty_detector", "name": "d", "instances": [{"attributes": {"id": "d1"}}]},
    {"mode": "managed", "type": "aws_securityhub_account", "name": "h", "instances": [{"attributes": {"id": "h1"}}]}
  ]
}`

// TestLoadTerraformStateMapsElasticIPWithResourceID confirms an aws_eip
// resource — handled only by the generic "strip the aws_ prefix" fallback,
// since it has no dedicated case in convertTerraformResource — still gets
// its real post-apply "id" attribute copied onto ResourceID by
// buildResourceTree (that assignment happens unconditionally for every
// resource, regardless of which switch branch produced it). This is what
// lets a future pkg/usage unassociated-EIP check key its
// ec2:DescribeAddresses results back to the resource, the same way
// ruleOrphanedEBSVolume already does for standalone EBS volumes.
func TestLoadTerraformStateMapsElasticIPWithResourceID(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_eip", "name": "nat", "instances": [{"attributes": {"id": "eipalloc-0123abcd", "domain": "vpc"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("len(flat) = %d, want 1", len(flat))
	}
	eip := flat[0]
	if eip.Type != "eip" || eip.ResourceID != "eipalloc-0123abcd" {
		t.Errorf("eip = %+v, want Type=eip ResourceID=eipalloc-0123abcd", eip)
	}
}

// TestLoadTerraformStateMapsS3LifecycleConfigured covers both ways the AWS
// provider expresses an S3 bucket's lifecycle configuration: the modern,
// separate aws_s3_bucket_lifecycle_configuration resource (cross-referenced
// by bucket name), and the older deprecated lifecycle_rule block declared
// directly on aws_s3_bucket. A bucket with neither must report
// LifecycleConfigured == false, not a false positive.
func TestLoadTerraformStateMapsS3LifecycleConfigured(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_s3_bucket", "name": "modern", "instances": [{"attributes": {"id": "modern-bucket", "bucket": "modern-bucket"}}]},
    {"mode": "managed", "type": "aws_s3_bucket_lifecycle_configuration", "name": "modern_lc", "instances": [{"attributes": {"bucket": "modern-bucket"}}]},
    {"mode": "managed", "type": "aws_s3_bucket", "name": "legacy", "instances": [{"attributes": {"id": "legacy-bucket", "bucket": "legacy-bucket", "lifecycle_rule": [{"enabled": true}]}}]},
    {"mode": "managed", "type": "aws_s3_bucket", "name": "unconfigured", "instances": [{"attributes": {"id": "plain-bucket", "bucket": "plain-bucket"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range flattenResources(infra.Resources) {
		byName[r.Name] = r
	}

	if got := byName["modern"]; !got.LifecycleConfigured {
		t.Errorf("modern.LifecycleConfigured = false, want true (separate lifecycle_configuration resource)")
	}
	if got := byName["legacy"]; !got.LifecycleConfigured {
		t.Errorf("legacy.LifecycleConfigured = false, want true (deprecated lifecycle_rule block)")
	}
	if got := byName["unconfigured"]; got.LifecycleConfigured {
		t.Errorf("unconfigured.LifecycleConfigured = true, want false (no lifecycle declared either way)")
	}
}

func TestLoadTerraformStateMapsDocumentedServiceTypesToCatalogKeys(t *testing.T) {
	infra, err := loadTerraformStateBytes([]byte(sampleStateWithUnmappedServiceTypes))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}

	want := map[string]string{
		"jobs":   "sqs",
		"alerts": "sns",
		"d":      "guardduty",
		"h":      "securityhub",
	}
	got := map[string]string{}
	for _, r := range flattenResources(infra.Resources) {
		got[r.Name] = r.Type
	}
	for name, wantType := range want {
		if got[name] != wantType {
			t.Errorf("resource %q Type = %q, want %q", name, got[name], wantType)
		}
	}
}

// TestLoadTerraformStateMapsAuroraClusterInstanceToRDSInstanceClass is
// regression coverage for a bug where aws_rds_cluster_instance — the
// resource holding Aurora's actual per-node instance_class, as opposed to
// aws_rds_cluster's storage/backup-only metadata — fell through the generic
// "strip aws_" fallback into a type ("rds_cluster_instance") with no
// instance_class read and no matching catalog entry, silently pricing every
// Aurora writer/reader instance at $0 (and, since the renderer folds
// zero-cost children into their parent's row, making them disappear from
// the tree entirely instead of just showing $0).
func TestLoadTerraformStateMapsAuroraClusterInstanceToRDSInstanceClass(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_rds_cluster_instance", "name": "writer", "instances": [{"attributes": {"id": "writer", "instance_class": "db.r5.large"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Type != "rds_cluster_instance" {
		t.Errorf("Type = %q, want rds_cluster_instance", flat[0].Type)
	}
	if flat[0].InstanceType != "db.r5.large" {
		t.Errorf("InstanceType = %q, want db.r5.large", flat[0].InstanceType)
	}
}

// TestLoadTerraformStateResolvesAuroraServerlessV2MinCapacity covers the
// third cross-reference this parser makes (see clusterServerlessACUIndex):
// a db.serverless aws_rds_cluster_instance's real min ACU floor lives on the
// separate aws_rds_cluster it belongs to, joined by cluster_identifier.
func TestLoadTerraformStateResolvesAuroraServerlessV2MinCapacity(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_rds_cluster", "name": "main", "instances": [{"attributes": {"id": "prod-cluster", "cluster_identifier": "prod-cluster", "serverlessv2_scaling_configuration": [{"min_capacity": 2, "max_capacity": 8}]}}]},
    {"mode": "managed", "type": "aws_rds_cluster_instance", "name": "writer", "instances": [{"attributes": {"id": "writer", "instance_class": "db.serverless", "cluster_identifier": "prod-cluster"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	writer, ok := byName["writer"]
	if !ok {
		t.Fatalf("writer not found among mapped resources: %+v", flat)
	}
	if writer.InstanceType != "db.serverless" {
		t.Errorf("InstanceType = %q, want db.serverless", writer.InstanceType)
	}
	if writer.MinCapacity != 2 {
		t.Errorf("MinCapacity = %v, want 2 (real min_capacity from the owning aws_rds_cluster)", writer.MinCapacity)
	}
}

// TestLoadTerraformStateAuroraServerlessV2UnresolvedClusterLeavesMinCapacityZero
// confirms a db.serverless instance whose cluster_identifier can't be
// resolved to a declared aws_rds_cluster (e.g. a brand-new plan where the
// cluster's own id is still unknown) is left with MinCapacity 0 rather than
// a wrong guess — pkg/cost falls back to its assumed 0.5 ACU floor for this
// case, exactly as it did before this cross-reference existed.
func TestLoadTerraformStateAuroraServerlessV2UnresolvedClusterLeavesMinCapacityZero(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_rds_cluster_instance", "name": "writer", "instances": [{"attributes": {"id": "writer", "instance_class": "db.serverless", "cluster_identifier": "does-not-exist"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].MinCapacity != 0 {
		t.Errorf("MinCapacity = %v, want 0 (unresolvable cross-reference)", flat[0].MinCapacity)
	}
}

// TestLoadTerraformStateResolvesNeptuneServerlessMinCapacity covers the
// fourth cross-reference this parser makes (see clusterServerlessACUIndex):
// a db.serverless aws_neptune_cluster_instance's real min NCU floor lives on
// the separate aws_neptune_cluster it belongs to, joined by
// cluster_identifier — same pattern as Aurora Serverless v2 above.
func TestLoadTerraformStateResolvesNeptuneServerlessMinCapacity(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_neptune_cluster", "name": "main", "instances": [{"attributes": {"id": "graph-cluster", "cluster_identifier": "graph-cluster", "serverlessv2_scaling_configuration": [{"min_capacity": 3, "max_capacity": 10}]}}]},
    {"mode": "managed", "type": "aws_neptune_cluster_instance", "name": "writer", "instances": [{"attributes": {"id": "writer", "instance_class": "db.serverless", "cluster_identifier": "graph-cluster"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	writer, ok := byName["writer"]
	if !ok {
		t.Fatalf("writer not found among mapped resources: %+v", flat)
	}
	if writer.InstanceType != "db.serverless" {
		t.Errorf("InstanceType = %q, want db.serverless", writer.InstanceType)
	}
	if writer.MinCapacity != 3 {
		t.Errorf("MinCapacity = %v, want 3 (real min_capacity from the owning aws_neptune_cluster)", writer.MinCapacity)
	}
}

// TestLoadTerraformStateNeptuneServerlessUnresolvedClusterLeavesMinCapacityZero
// confirms a db.serverless Neptune instance whose cluster_identifier can't
// be resolved is left with MinCapacity 0 rather than a wrong guess —
// pkg/cost falls back to its assumed 1 NCU floor for this case.
func TestLoadTerraformStateNeptuneServerlessUnresolvedClusterLeavesMinCapacityZero(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_neptune_cluster_instance", "name": "writer", "instances": [{"attributes": {"id": "writer", "instance_class": "db.serverless", "cluster_identifier": "does-not-exist"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].MinCapacity != 0 {
		t.Errorf("MinCapacity = %v, want 0 (unresolvable cross-reference)", flat[0].MinCapacity)
	}
}

// TestLoadTerraformStateMapsNewlySupportedServiceTypes mirrors the
// CloudFormation/Pulumi equivalents for Terraform: MSK, OpenSearch,
// DocumentDB (cluster + instance), Neptune (cluster + instance), Global
// Accelerator, and ElastiCache ReplicationGroup.
func TestLoadTerraformStateMapsNewlySupportedServiceTypes(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_msk_cluster", "name": "kafka", "instances": [{"attributes": {"id": "kafka"}}]},
    {"mode": "managed", "type": "aws_opensearch_domain", "name": "search", "instances": [{"attributes": {"id": "search"}}]},
    {"mode": "managed", "type": "aws_docdb_cluster", "name": "docdbcluster", "instances": [{"attributes": {"id": "docdbcluster"}}]},
    {"mode": "managed", "type": "aws_docdb_cluster_instance", "name": "docdbinstance", "instances": [{"attributes": {"id": "docdbinstance", "instance_class": "db.r5.large"}}]},
    {"mode": "managed", "type": "aws_neptune_cluster", "name": "neptunecluster", "instances": [{"attributes": {"id": "neptunecluster"}}]},
    {"mode": "managed", "type": "aws_neptune_cluster_instance", "name": "neptuneinstance", "instances": [{"attributes": {"id": "neptuneinstance", "instance_class": "db.r5.large"}}]},
    {"mode": "managed", "type": "aws_globalaccelerator_accelerator", "name": "ga", "instances": [{"attributes": {"id": "ga"}}]},
    {"mode": "managed", "type": "aws_elasticache_replication_group", "name": "redis", "instances": [{"attributes": {"id": "redis"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 8 {
		t.Fatalf("got %d resources, want 8", len(flat))
	}

	wantType := map[string]string{
		"kafka":           "msk_cluster",
		"search":          "opensearch_domain",
		"docdbcluster":    "docdb_cluster",
		"docdbinstance":   "docdb_cluster_instance",
		"neptunecluster":  "neptune_cluster",
		"neptuneinstance": "neptune_cluster_instance",
		"ga":              "global_accelerator",
		"redis":           "elasticache_cluster",
	}
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	for name, want := range wantType {
		if byName[name].Type != want {
			t.Errorf("resource %q Type = %q, want %q", name, byName[name].Type, want)
		}
	}
	if byName["docdbinstance"].InstanceType != "db.r5.large" {
		t.Errorf("docdbinstance InstanceType = %q, want db.r5.large", byName["docdbinstance"].InstanceType)
	}
	if byName["neptuneinstance"].InstanceType != "db.r5.large" {
		t.Errorf("neptuneinstance InstanceType = %q, want db.r5.large", byName["neptuneinstance"].InstanceType)
	}
}

// TestLoadTerraformStateMapsSecondBatchOfNewlySupportedServiceTypes covers
// Network Firewall, WAFv2 Web ACL, and FSx for Windows File Server.
func TestLoadTerraformStateMapsSecondBatchOfNewlySupportedServiceTypes(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_networkfirewall_firewall", "name": "fw", "instances": [{"attributes": {"id": "fw"}}]},
    {"mode": "managed", "type": "aws_wafv2_web_acl", "name": "acl", "instances": [{"attributes": {"id": "acl"}}]},
    {"mode": "managed", "type": "aws_fsx_windows_file_system", "name": "winfs", "instances": [{"attributes": {"id": "winfs"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 3 {
		t.Fatalf("got %d resources, want 3", len(flat))
	}

	want := map[string]string{"fw": "network_firewall", "acl": "waf_web_acl", "winfs": "fsx_windows_file_system"}
	got := map[string]string{}
	for _, r := range flat {
		got[r.Name] = r.Type
	}
	for name, wantType := range want {
		if got[name] != wantType {
			t.Errorf("resource %q Type = %q, want %q", name, got[name], wantType)
		}
	}
}

// TestLoadTerraformStateMapsLightsailInstanceBundleID confirms
// aws_lightsail_instance's bundle_id (which selects a fixed flat monthly
// price, not a compute instance type in the EC2 sense) is captured into
// InstanceType, the field HourlyRate's "lightsail_instance" case reads.
func TestLoadTerraformStateMapsLightsailInstanceBundleID(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_lightsail_instance", "name": "blog", "instances": [{"attributes": {"id": "blog", "bundle_id": "nano_2_0"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Type != "lightsail_instance" {
		t.Errorf("Type = %q, want lightsail_instance", flat[0].Type)
	}
	if flat[0].InstanceType != "nano_2_0" {
		t.Errorf("InstanceType = %q, want nano_2_0", flat[0].InstanceType)
	}
}

// TestLoadTerraformStateMapsLightsailDatabaseBundleID mirrors
// TestLoadTerraformStateMapsLightsailInstanceBundleID for
// aws_lightsail_database — the "_ha" infix in a real bundle_id like
// "large_ha_2_0" fully encodes the High Availability variant.
func TestLoadTerraformStateMapsLightsailDatabaseBundleID(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_lightsail_database", "name": "db", "instances": [{"attributes": {"id": "db", "bundle_id": "large_ha_2_0"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Type != "lightsail_database" {
		t.Errorf("Type = %q, want lightsail_database", flat[0].Type)
	}
	if flat[0].InstanceType != "large_ha_2_0" {
		t.Errorf("InstanceType = %q, want large_ha_2_0", flat[0].InstanceType)
	}
}

// TestLoadTerraformStateMapsWorkspacesWorkspaceComputeTypeAndRunningMode
// confirms aws_workspaces_workspace's nested workspace_properties block is
// read into InstanceType (compute_type_name) and WorkspacesRunningMode
// (running_mode) — bundle_id itself isn't captured, since it's an opaque
// reference this tool can't resolve without a live AWS lookup.
func TestLoadTerraformStateMapsWorkspacesWorkspaceComputeTypeAndRunningMode(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_workspaces_workspace", "name": "dev", "instances": [{"attributes": {
      "id": "ws-abc123",
      "bundle_id": "wsb-bh8rsxt14",
      "workspace_properties": [{"compute_type_name": "PERFORMANCE", "running_mode": "AUTO_STOP"}]
    }}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Type != "workspaces_workspace" {
		t.Errorf("Type = %q, want workspaces_workspace", flat[0].Type)
	}
	if flat[0].InstanceType != "performance" {
		t.Errorf("InstanceType = %q, want performance", flat[0].InstanceType)
	}
	if flat[0].WorkspacesRunningMode != "AUTO_STOP" {
		t.Errorf("WorkspacesRunningMode = %q, want AUTO_STOP", flat[0].WorkspacesRunningMode)
	}
}

// TestLoadTerraformStateMapsCodebuildFleetAttributes confirms
// aws_codebuild_fleet's compute_type/environment_type/base_capacity and
// the nested compute_configuration block (instance_type/vcpu/memory/
// machine_type) are all captured — the real 3-branch shape this resource's
// pricing needs.
func TestLoadTerraformStateMapsCodebuildFleetAttributes(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_codebuild_fleet", "name": "custom", "instances": [{"attributes": {
      "id": "fleet-custom",
      "compute_type": "CUSTOM_INSTANCE_TYPE",
      "environment_type": "LINUX_EC2",
      "base_capacity": 3,
      "compute_configuration": [{"instance_type": "r7a.48xlarge", "vcpu": 192, "memory": 1536, "machine_type": "GENERAL"}]
    }}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	r := flat[0]
	if r.Type != "codebuild_fleet" {
		t.Errorf("Type = %q, want codebuild_fleet", r.Type)
	}
	if r.InstanceType != "custom_instance_type" {
		t.Errorf("InstanceType = %q, want custom_instance_type", r.InstanceType)
	}
	if r.CodeBuildFleetEnvironmentType != "LINUX_EC2" {
		t.Errorf("CodeBuildFleetEnvironmentType = %q, want LINUX_EC2", r.CodeBuildFleetEnvironmentType)
	}
	if r.CodeBuildFleetInstanceType != "r7a.48xlarge" {
		t.Errorf("CodeBuildFleetInstanceType = %q, want r7a.48xlarge", r.CodeBuildFleetInstanceType)
	}
	if r.CodeBuildFleetVCPU != 192 {
		t.Errorf("CodeBuildFleetVCPU = %d, want 192", r.CodeBuildFleetVCPU)
	}
	if r.CodeBuildFleetMemoryGiB != 1536 {
		t.Errorf("CodeBuildFleetMemoryGiB = %d, want 1536", r.CodeBuildFleetMemoryGiB)
	}
	if r.CodeBuildFleetMachineType != "GENERAL" {
		t.Errorf("CodeBuildFleetMachineType = %q, want GENERAL", r.CodeBuildFleetMachineType)
	}
	if r.Count != 3 {
		t.Errorf("Count = %d, want 3", r.Count)
	}
}

// TestLoadTerraformStateMapsSagemakerAppAttributes confirms
// aws_sagemaker_app's app_type and nested resource_spec.instance_type are
// both captured.
func TestLoadTerraformStateMapsSagemakerAppAttributes(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_sagemaker_app", "name": "kg", "instances": [{"attributes": {
      "id": "app-kg",
      "app_type": "KernelGateway",
      "resource_spec": [{"instance_type": "ml.t3.medium"}]
    }}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Type != "sagemaker_app" {
		t.Errorf("Type = %q, want sagemaker_app", flat[0].Type)
	}
	if flat[0].InstanceType != "kernelgateway" {
		t.Errorf("InstanceType = %q, want kernelgateway", flat[0].InstanceType)
	}
	if flat[0].SageMakerAppInstanceType != "ml.t3.medium" {
		t.Errorf("SageMakerAppInstanceType = %q, want ml.t3.medium", flat[0].SageMakerAppInstanceType)
	}
}

// TestLoadTerraformStateMapsMediaConvertQueueAttributes confirms
// aws_media_convert_queue's pricing_plan and nested
// reservation_plan_settings.reserved_slots are both captured.
func TestLoadTerraformStateMapsMediaConvertQueueAttributes(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_media_convert_queue", "name": "reserved", "instances": [{"attributes": {
      "id": "reserved-queue",
      "pricing_plan": "RESERVED",
      "reservation_plan_settings": [{"commitment": "ONE_YEAR", "renewal_type": "AUTO_RENEW", "reserved_slots": 3}]
    }}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Type != "media_convert_queue" {
		t.Errorf("Type = %q, want media_convert_queue", flat[0].Type)
	}
	if flat[0].MediaConvertPricingPlan != "RESERVED" {
		t.Errorf("MediaConvertPricingPlan = %q, want RESERVED", flat[0].MediaConvertPricingPlan)
	}
	if flat[0].Count != 3 {
		t.Errorf("Count = %d, want 3", flat[0].Count)
	}
}

// TestLoadTerraformStateMapsMedialiveChannelAndOutputs confirms
// aws_medialive_channel's channel_class/input_specification are captured
// on the parent resource, and that one real output (joined by
// video_description_name back to its video_descriptions entry) becomes a
// synthetic medialive_channel_output child. A second output group output
// whose video_description_name doesn't resolve to any declared
// video_descriptions entry must be silently skipped, not error out the
// whole channel.
func TestLoadTerraformStateMapsMedialiveChannelAndOutputs(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_medialive_channel", "name": "example", "instances": [{"attributes": {
      "id": "channel-1",
      "channel_class": "STANDARD",
      "input_specification": [{"codec": "AVC", "input_resolution": "HD", "maximum_bitrate": "MAX_10_MBPS"}],
      "encoder_settings": [{
        "video_descriptions": [{
          "name": "example-video",
          "width": 1920,
          "height": 1080,
          "codec_settings": [{
            "h264_settings": [{"bitrate": 5000000, "framerate_numerator": 30, "framerate_denominator": 1, "quality_level": "STANDARD_QUALITY"}]
          }]
        }],
        "output_groups": [{
          "outputs": [
            {"output_name": "example-name", "video_description_name": "example-video"},
            {"output_name": "orphan", "video_description_name": "does-not-exist"}
          ]
        }]
      }]
    }}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 2 {
		t.Fatalf("got %d resources (flattened, parent + children), want 2", len(flat))
	}
	r := flat[0]
	if r.Type != "medialive_channel" {
		t.Errorf("Type = %q, want medialive_channel", r.Type)
	}
	if r.MediaLiveChannelClass != "STANDARD" {
		t.Errorf("MediaLiveChannelClass = %q, want STANDARD", r.MediaLiveChannelClass)
	}
	if r.MediaLiveInputCodec != "AVC" {
		t.Errorf("MediaLiveInputCodec = %q, want AVC", r.MediaLiveInputCodec)
	}
	if r.MediaLiveInputResolution != "HD" {
		t.Errorf("MediaLiveInputResolution = %q, want HD", r.MediaLiveInputResolution)
	}
	if r.MediaLiveInputMaxBitrate != "MAX_10_MBPS" {
		t.Errorf("MediaLiveInputMaxBitrate = %q, want MAX_10_MBPS", r.MediaLiveInputMaxBitrate)
	}
	if len(r.Children) != 1 {
		t.Fatalf("len(Children) = %d, want 1 (the orphan output must be skipped, not errored)", len(r.Children))
	}
	child := r.Children[0]
	if child.Type != "medialive_channel_output" {
		t.Errorf("child Type = %q, want medialive_channel_output", child.Type)
	}
	if child.InstanceType != "avc" {
		t.Errorf("child InstanceType = %q, want avc", child.InstanceType)
	}
	if child.MediaLiveOutputWidth != 1920 || child.MediaLiveOutputHeight != 1080 {
		t.Errorf("child width/height = %d/%d, want 1920/1080", child.MediaLiveOutputWidth, child.MediaLiveOutputHeight)
	}
	if child.MediaLiveOutputBitrateBps != 5000000 {
		t.Errorf("child MediaLiveOutputBitrateBps = %d, want 5000000", child.MediaLiveOutputBitrateBps)
	}
	if child.MediaLiveOutputFramerate != 30 {
		t.Errorf("child MediaLiveOutputFramerate = %v, want 30", child.MediaLiveOutputFramerate)
	}
	if child.MediaLiveOutputQualityLevel != "STANDARD_QUALITY" {
		t.Errorf("child MediaLiveOutputQualityLevel = %q, want STANDARD_QUALITY", child.MediaLiveOutputQualityLevel)
	}
	if child.MediaLiveChannelClass != "STANDARD" {
		t.Errorf("child MediaLiveChannelClass = %q, want STANDARD (copied down from the parent)", child.MediaLiveChannelClass)
	}
}

func TestGetStringAttrIgnoresNonStringValues(t *testing.T) {
	values := map[string]interface{}{
		"id":    "i-abc",
		"count": float64(3),
		"tags":  map[string]interface{}{"Name": "x"},
	}
	if got := getStringAttr(values, "id"); got != "i-abc" {
		t.Errorf("getStringAttr(id) = %q, want %q", got, "i-abc")
	}
	if got := getStringAttr(values, "count"); got != "" {
		t.Errorf("getStringAttr(count) = %q, want empty (non-string value)", got)
	}
	if got := getStringAttr(values, "tags"); got != "" {
		t.Errorf("getStringAttr(tags) = %q, want empty (non-string value)", got)
	}
	if got := getStringAttr(values, "missing"); got != "" {
		t.Errorf("getStringAttr(missing) = %q, want empty", got)
	}
}

// TestLoadTerraformStateMapsDirectoryServiceAndDAX covers AWS Managed
// Microsoft AD and DAX cluster (which, like Lightsail, reuses InstanceType
// to carry its node_type since DAX node prices range too widely for a flat
// rate).
func TestLoadTerraformStateMapsDirectoryServiceAndDAX(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_directory_service_directory", "name": "ad", "instances": [{"attributes": {"id": "ad"}}]},
    {"mode": "managed", "type": "aws_dax_cluster", "name": "dax", "instances": [{"attributes": {"id": "dax", "node_type": "dax.r4.large"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 2 {
		t.Fatalf("got %d resources, want 2", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["ad"].Type != "directory_service" {
		t.Errorf("ad Type = %q, want directory_service", byName["ad"].Type)
	}
	if byName["dax"].Type != "dax_cluster" {
		t.Errorf("dax Type = %q, want dax_cluster", byName["dax"].Type)
	}
	if byName["dax"].InstanceType != "dax.r4.large" {
		t.Errorf("dax InstanceType = %q, want dax.r4.large", byName["dax"].InstanceType)
	}
}

// TestLoadTerraformStateMapsMQBackupCloudHSMAndResolverEndpoint covers
// Amazon MQ (node-type-keyed like DAX/Lightsail), AWS Backup vault,
// CloudHSM, and Route 53 Resolver Endpoint.
func TestLoadTerraformStateMapsMQBackupCloudHSMAndResolverEndpoint(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_mq_broker", "name": "broker", "instances": [{"attributes": {"id": "broker", "host_instance_type": "mq.t3.micro"}}]},
    {"mode": "managed", "type": "aws_backup_vault", "name": "vault", "instances": [{"attributes": {"id": "vault"}}]},
    {"mode": "managed", "type": "aws_cloudhsm_v2_hsm", "name": "hsm", "instances": [{"attributes": {"id": "hsm"}}]},
    {"mode": "managed", "type": "aws_route53_resolver_endpoint", "name": "resolver", "instances": [{"attributes": {"id": "resolver"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 4 {
		t.Fatalf("got %d resources, want 4", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	wantType := map[string]string{
		"broker":   "mq_broker",
		"vault":    "backup_vault",
		"hsm":      "cloudhsm",
		"resolver": "route53_resolver_endpoint",
	}
	for name, want := range wantType {
		if byName[name].Type != want {
			t.Errorf("resource %q Type = %q, want %q", name, byName[name].Type, want)
		}
	}
	if byName["broker"].InstanceType != "mq.t3.micro" {
		t.Errorf("broker InstanceType = %q, want mq.t3.micro", byName["broker"].InstanceType)
	}
}

// TestLoadTerraformStateMapsSageMakerTransferDirectConnectECRMWAAAndACMPCA
// covers the batch added after Amazon MQ/Backup/CloudHSM/Resolver Endpoint:
// SageMaker notebook instance, Transfer Family server, Direct Connect
// connection (bandwidth-keyed like DAX/Lightsail), ECR repository, MWAA
// environment (environment_class-keyed), and ACM Private CA.
func TestLoadTerraformStateMapsSageMakerTransferDirectConnectECRMWAAAndACMPCA(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_sagemaker_notebook_instance", "name": "nb", "instances": [{"attributes": {"id": "nb", "instance_type": "ml.t3.medium"}}]},
    {"mode": "managed", "type": "aws_transfer_server", "name": "sftp", "instances": [{"attributes": {"id": "sftp"}}]},
    {"mode": "managed", "type": "aws_dx_connection", "name": "dx", "instances": [{"attributes": {"id": "dx", "bandwidth": "1Gbps", "location": "CHT51"}}]},
    {"mode": "managed", "type": "aws_ecr_repository", "name": "repo", "instances": [{"attributes": {"id": "repo"}}]},
    {"mode": "managed", "type": "aws_mwaa_environment", "name": "airflow", "instances": [{"attributes": {"id": "airflow", "environment_class": "mw1.small"}}]},
    {"mode": "managed", "type": "aws_acmpca_certificate_authority", "name": "ca", "instances": [{"attributes": {"id": "ca"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 6 {
		t.Fatalf("got %d resources, want 6", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	wantType := map[string]string{
		"nb":      "sagemaker_notebook",
		"sftp":    "transfer_server",
		"dx":      "direct_connect_connection",
		"repo":    "ecr_repository",
		"airflow": "mwaa_environment",
		"ca":      "acm_pca_general_purpose",
	}
	for name, want := range wantType {
		if byName[name].Type != want {
			t.Errorf("resource %q Type = %q, want %q", name, byName[name].Type, want)
		}
	}
	if byName["dx"].DirectConnectLocation != "CHT51" {
		t.Errorf("dx DirectConnectLocation = %q, want CHT51", byName["dx"].DirectConnectLocation)
	}
	if byName["nb"].InstanceType != "ml.t3.medium" {
		t.Errorf("nb InstanceType = %q, want ml.t3.medium", byName["nb"].InstanceType)
	}
	// normalizeResource lowercases InstanceType for every resource type
	// (originally for EC2/RDS's already-lowercase naming convention) —
	// directConnectBandwidthKey's own ToLower+TrimSuffix("bps") handles
	// "1gbps" the same as "1Gbps" either way, so this is harmless.
	if byName["dx"].InstanceType != "1gbps" {
		t.Errorf("dx InstanceType = %q, want 1gbps", byName["dx"].InstanceType)
	}
	if byName["airflow"].InstanceType != "mw1.small" {
		t.Errorf("airflow InstanceType = %q, want mw1.small", byName["airflow"].InstanceType)
	}
}

// TestLoadTerraformStateMapsFSxLustreAndKinesisAnalytics covers the batch
// added after SageMaker/Transfer/Direct Connect/ECR/MWAA/ACM PCA: FSx for
// Lustre and Kinesis Data Analytics v2.
func TestLoadTerraformStateMapsFSxLustreAndKinesisAnalytics(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_fsx_lustre_file_system", "name": "lustre", "instances": [{"attributes": {"id": "lustre"}}]},
    {"mode": "managed", "type": "aws_kinesisanalyticsv2_application", "name": "app", "instances": [{"attributes": {"id": "app"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 2 {
		t.Fatalf("got %d resources, want 2", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["lustre"].Type != "fsx_lustre_file_system" {
		t.Errorf("lustre Type = %q, want fsx_lustre_file_system", byName["lustre"].Type)
	}
	if byName["app"].Type != "kinesis_analytics_application" {
		t.Errorf("app Type = %q, want kinesis_analytics_application", byName["app"].Type)
	}
}

// TestLoadTerraformStateMapsAppRunnerAndECRPublic covers the batch added
// after FSx Lustre/Kinesis Data Analytics: App Runner service and ECR
// Public repository.
func TestLoadTerraformStateMapsAppRunnerAndECRPublic(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_apprunner_service", "name": "svc", "instances": [{"attributes": {"id": "svc"}}]},
    {"mode": "managed", "type": "aws_ecrpublic_repository", "name": "repo", "instances": [{"attributes": {"id": "repo"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 2 {
		t.Fatalf("got %d resources, want 2", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["svc"].Type != "apprunner_service" {
		t.Errorf("svc Type = %q, want apprunner_service", byName["svc"].Type)
	}
	if byName["repo"].Type != "ecr_public_repository" {
		t.Errorf("repo Type = %q, want ecr_public_repository", byName["repo"].Type)
	}
}

// TestLoadTerraformStateMapsFSxOpenZFSAndONTAP covers the batch added
// after App Runner/ECR Public: FSx for OpenZFS and NetApp ONTAP.
func TestLoadTerraformStateMapsFSxOpenZFSAndONTAP(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_fsx_openzfs_file_system", "name": "zfs", "instances": [{"attributes": {"id": "zfs"}}]},
    {"mode": "managed", "type": "aws_fsx_ontap_file_system", "name": "ontap", "instances": [{"attributes": {"id": "ontap"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 2 {
		t.Fatalf("got %d resources, want 2", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["zfs"].Type != "fsx_openzfs_file_system" {
		t.Errorf("zfs Type = %q, want fsx_openzfs_file_system", byName["zfs"].Type)
	}
	if byName["ontap"].Type != "fsx_ontap_file_system" {
		t.Errorf("ontap Type = %q, want fsx_ontap_file_system", byName["ontap"].Type)
	}
}

// TestLoadTerraformStateMapsSSMAdvancedParameterAndTimestreamInfluxDB covers
// the batch added after FSx OpenZFS/ONTAP/Aurora Serverless v2: SSM Parameter
// Store Advanced tier (Standard/Intelligent-Tiering are unmapped since
// they're free) and Timestream for InfluxDB.
func TestLoadTerraformStateMapsSSMAdvancedParameterAndTimestreamInfluxDB(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_ssm_parameter", "name": "advanced", "instances": [{"attributes": {"id": "advanced", "tier": "Advanced"}}]},
    {"mode": "managed", "type": "aws_ssm_parameter", "name": "standard", "instances": [{"attributes": {"id": "standard", "tier": "Standard"}}]},
    {"mode": "managed", "type": "aws_timestreaminfluxdb_db_instance", "name": "influx", "instances": [{"attributes": {"id": "influx", "db_instance_type": "db.influx.medium"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 2 {
		t.Fatalf("got %d resources, want 2 (standard-tier SSM parameter is unpriced)", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["advanced"].Type != "ssm_parameter_advanced" {
		t.Errorf("advanced Type = %q, want ssm_parameter_advanced", byName["advanced"].Type)
	}
	if _, ok := byName["standard"]; ok {
		t.Errorf("standard-tier SSM parameter should not be mapped, got %+v", byName["standard"])
	}
	if byName["influx"].Type != "timestream_influxdb_instance" {
		t.Errorf("influx Type = %q, want timestream_influxdb_instance", byName["influx"].Type)
	}
	if byName["influx"].InstanceType != "db.influx.medium" {
		t.Errorf("influx InstanceType = %q, want db.influx.medium", byName["influx"].InstanceType)
	}
}

// TestLoadTerraformStateMapsEMRCluster covers the batch added after SSM
// Advanced Parameter/Timestream InfluxDB: an EMR cluster's master and core
// instance groups.
func TestLoadTerraformStateMapsEMRCluster(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_emr_cluster", "name": "cluster", "instances": [{"attributes": {
      "id": "cluster",
      "master_instance_group": [{"instance_type": "m5.xlarge", "instance_count": 1}],
      "core_instance_group": [{"instance_type": "r5.2xlarge", "instance_count": 4}]
    }}]},
    {"mode": "managed", "type": "aws_emr_cluster", "name": "master_only", "instances": [{"attributes": {
      "id": "master_only",
      "master_instance_group": [{"instance_type": "m5.xlarge"}]
    }}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 2 {
		t.Fatalf("got %d resources, want 2", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["cluster"].Type != "emr_cluster" {
		t.Errorf("cluster Type = %q, want emr_cluster", byName["cluster"].Type)
	}
	if byName["cluster"].InstanceType != "m5.xlarge" {
		t.Errorf("cluster InstanceType = %q, want m5.xlarge", byName["cluster"].InstanceType)
	}
	if byName["cluster"].EMRCoreInstanceType != "r5.2xlarge" {
		t.Errorf("cluster EMRCoreInstanceType = %q, want r5.2xlarge", byName["cluster"].EMRCoreInstanceType)
	}
	if byName["cluster"].EMRCoreInstanceCount != 4 {
		t.Errorf("cluster EMRCoreInstanceCount = %d, want 4", byName["cluster"].EMRCoreInstanceCount)
	}
	if byName["master_only"].EMRCoreInstanceType != "" {
		t.Errorf("master_only EMRCoreInstanceType = %q, want empty (no core_instance_group)", byName["master_only"].EMRCoreInstanceType)
	}
}

// TestLoadTerraformStateMapsKendraIndexEdition covers the batch added after
// SSM Advanced Parameter/Timestream InfluxDB: Amazon Kendra index, dispatched
// on edition (developer vs. the enterprise default when unset).
func TestLoadTerraformStateMapsKendraIndexEdition(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_kendra_index", "name": "dev", "instances": [{"attributes": {"id": "dev", "edition": "DEVELOPER_EDITION"}}]},
    {"mode": "managed", "type": "aws_kendra_index", "name": "ent", "instances": [{"attributes": {"id": "ent", "edition": "ENTERPRISE_EDITION"}}]},
    {"mode": "managed", "type": "aws_kendra_index", "name": "unset", "instances": [{"attributes": {"id": "unset"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 3 {
		t.Fatalf("got %d resources, want 3", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	for _, r := range []struct{ name, edition string }{
		{"dev", "developer"},
		{"ent", "enterprise"},
		{"unset", "enterprise"},
	} {
		if byName[r.name].Type != "kendra_index" {
			t.Errorf("%s Type = %q, want kendra_index", r.name, byName[r.name].Type)
		}
		if byName[r.name].InstanceType != r.edition {
			t.Errorf("%s InstanceType = %q, want %q", r.name, byName[r.name].InstanceType, r.edition)
		}
	}
}

// TestLoadTerraformStateMapsMemoryDBBlockchainGameLiftMSKConnectDocDBElasticAndOpenSearchServerless
// covers the batch added after EMR/Kendra: MemoryDB, Managed Blockchain,
// GameLift, MSK Connect, DocumentDB Elastic Clusters, and OpenSearch
// Serverless.
func TestLoadTerraformStateMapsMemoryDBBlockchainGameLiftMSKConnectDocDBElasticAndOpenSearchServerless(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_memorydb_cluster", "name": "redis", "instances": [{"attributes": {"id": "redis", "node_type": "db.r6g.large"}}]},
    {"mode": "managed", "type": "aws_memorydb_cluster", "name": "valkey", "instances": [{"attributes": {"id": "valkey", "node_type": "db.r6g.large", "engine": "valkey"}}]},
    {"mode": "managed", "type": "aws_managedblockchain_node", "name": "node", "instances": [{"attributes": {"id": "node", "node_configuration": [{"instance_type": "bc.t3.small"}]}}]},
    {"mode": "managed", "type": "aws_gamelift_fleet", "name": "fleet", "instances": [{"attributes": {"id": "fleet", "ec2_instance_type": "c5.large"}}]},
    {"mode": "managed", "type": "aws_mskconnect_connector", "name": "connector", "instances": [{"attributes": {"id": "connector", "capacity": [{"provisioned_capacity": [{"mcu_count": 2, "worker_count": 3}]}]}}]},
    {"mode": "managed", "type": "aws_mskconnect_connector", "name": "autoscaled", "instances": [{"attributes": {"id": "autoscaled", "capacity": [{"autoscaling": [{"mcu_count": 1}]}]}}]},
    {"mode": "managed", "type": "aws_docdbelastic_cluster", "name": "docdb", "instances": [{"attributes": {"id": "docdb", "shard_capacity": 4, "shard_count": 2}}]},
    {"mode": "managed", "type": "aws_opensearchserverless_collection", "name": "collection", "instances": [{"attributes": {"id": "collection"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 7 {
		t.Fatalf("got %d resources, want 7 (autoscaled mskconnect connector is unmapped)", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}

	if byName["redis"].Type != "memorydb_cluster" || byName["redis"].InstanceType != "db.r6g.large_redis" {
		t.Errorf("redis = %+v, want Type=memorydb_cluster InstanceType=db.r6g.large_redis", byName["redis"])
	}
	if byName["valkey"].InstanceType != "db.r6g.large_valkey" {
		t.Errorf("valkey InstanceType = %q, want db.r6g.large_valkey", byName["valkey"].InstanceType)
	}
	if byName["node"].Type != "managedblockchain_node" || byName["node"].InstanceType != "bc.t3.small" {
		t.Errorf("node = %+v, want Type=managedblockchain_node InstanceType=bc.t3.small", byName["node"])
	}
	if byName["fleet"].Type != "gamelift_fleet" || byName["fleet"].InstanceType != "c5.large" {
		t.Errorf("fleet = %+v, want Type=gamelift_fleet InstanceType=c5.large", byName["fleet"])
	}
	if byName["connector"].Type != "mskconnect_connector" || byName["connector"].Count != 6 {
		t.Errorf("connector = %+v, want Type=mskconnect_connector Count=6 (2 mcu x 3 workers)", byName["connector"])
	}
	if _, ok := byName["autoscaled"]; ok {
		t.Errorf("autoscaling-capacity mskconnect connector should not be mapped, got %+v", byName["autoscaled"])
	}
	if byName["docdb"].Type != "docdb_elastic_cluster" || byName["docdb"].Count != 8 {
		t.Errorf("docdb = %+v, want Type=docdb_elastic_cluster Count=8 (4 vCPU x 2 shards)", byName["docdb"])
	}
	if byName["collection"].Type != "opensearchserverless_collection" {
		t.Errorf("collection Type = %q, want opensearchserverless_collection", byName["collection"].Type)
	}
}

// TestLoadTerraformStateMapsDMSCapacityReservationCodePipelineAndRedshiftServerless
// covers the batch added after MemoryDB/Blockchain/GameLift/etc: a DMS
// replication instance, an EC2 Capacity Reservation, a CodePipeline
// pipeline, and a Redshift Serverless workgroup (including its
// base_capacity default when unset).
func TestLoadTerraformStateMapsDMSCapacityReservationCodePipelineAndRedshiftServerless(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_dms_replication_instance", "name": "dms", "instances": [{"attributes": {"id": "dms", "replication_instance_class": "dms.t3.medium"}}]},
    {"mode": "managed", "type": "aws_ec2_capacity_reservation", "name": "reservation", "instances": [{"attributes": {"id": "reservation", "instance_type": "m5.xlarge", "instance_count": 3}}]},
    {"mode": "managed", "type": "aws_codepipeline", "name": "pipeline", "instances": [{"attributes": {"id": "pipeline"}}]},
    {"mode": "managed", "type": "aws_redshiftserverless_workgroup", "name": "wg", "instances": [{"attributes": {"id": "wg", "base_capacity": 32}}]},
    {"mode": "managed", "type": "aws_redshiftserverless_workgroup", "name": "wg_default", "instances": [{"attributes": {"id": "wg_default"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 5 {
		t.Fatalf("got %d resources, want 5", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["dms"].Type != "dms_replication_instance" || byName["dms"].InstanceType != "dms.t3.medium" {
		t.Errorf("dms = %+v, want Type=dms_replication_instance InstanceType=dms.t3.medium", byName["dms"])
	}
	if byName["reservation"].Type != "ec2_capacity_reservation" || byName["reservation"].InstanceType != "m5.xlarge" || byName["reservation"].Count != 3 {
		t.Errorf("reservation = %+v, want Type=ec2_capacity_reservation InstanceType=m5.xlarge Count=3", byName["reservation"])
	}
	if byName["pipeline"].Type != "codepipeline" {
		t.Errorf("pipeline Type = %q, want codepipeline", byName["pipeline"].Type)
	}
	if byName["wg"].Type != "redshiftserverless_workgroup" || byName["wg"].Count != 32 {
		t.Errorf("wg = %+v, want Type=redshiftserverless_workgroup Count=32", byName["wg"])
	}
	if byName["wg_default"].Count != 128 {
		t.Errorf("wg_default Count = %d, want 128 (AWS default when base_capacity unset)", byName["wg_default"].Count)
	}
}

func TestLoadTerraformStateMapsOSISPipeline(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_osis_pipeline", "name": "pipeline", "instances": [{"attributes": {"id": "pipeline", "min_units": 2}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Type != "osis_pipeline" || flat[0].Count != 2 {
		t.Errorf("pipeline = %+v, want Type=osis_pipeline Count=2", flat[0])
	}
}

func TestLoadTerraformStateMapsBedrockProvisionedThroughput(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_bedrock_provisioned_model_throughput", "name": "onemonth", "instances": [{"attributes": {"id": "onemonth", "model_arn": "arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-lite-v1:0", "model_units": 2, "commitment_duration": "OneMonth"}}]},
    {"mode": "managed", "type": "aws_bedrock_provisioned_model_throughput", "name": "nocommit", "instances": [{"attributes": {"id": "nocommit", "model_arn": "arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-micro-v1:0:128k", "model_units": 1}}]},
    {"mode": "managed", "type": "aws_bedrock_provisioned_model_throughput", "name": "custom", "instances": [{"attributes": {"id": "custom", "model_arn": "arn:aws:bedrock:us-east-1:123456789012:custom-model/amazon.titan-text-express-v1:0/abc123", "model_units": 1}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 3 {
		t.Fatalf("got %d resources, want 3", len(flat))
	}

	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["onemonth"].Type != "bedrock_provisioned_throughput" || byName["onemonth"].InstanceType != "novalite_1month" || byName["onemonth"].Count != 2 {
		t.Errorf("onemonth = %+v, want Type=bedrock_provisioned_throughput InstanceType=novalite_1month Count=2", byName["onemonth"])
	}
	// nocommit's model_arn carries a context-window variant suffix
	// (":128k") that must be stripped before the model-ID lookup, and its
	// missing commitment_duration must default to the "nocommit" tier.
	if byName["nocommit"].Type != "bedrock_provisioned_throughput" || byName["nocommit"].InstanceType != "novamicro_nocommit" || byName["nocommit"].Count != 1 {
		t.Errorf("nocommit = %+v, want Type=bedrock_provisioned_throughput InstanceType=novamicro_nocommit Count=1", byName["nocommit"])
	}
	// custom's model_arn references a custom/fine-tuned model, which this
	// tool deliberately doesn't resolve (see bedrockModelCatalogKey) — it
	// should still show up in the tree (Count preserved), just unpriced.
	if byName["custom"].Type != "bedrock_provisioned_throughput_unresolved" || byName["custom"].Count != 1 {
		t.Errorf("custom = %+v, want Type=bedrock_provisioned_throughput_unresolved Count=1", byName["custom"])
	}
}

func TestBedrockModelCatalogKey(t *testing.T) {
	cases := []struct {
		name               string
		modelArn           string
		commitmentDuration string
		wantKey            string
		wantOK             bool
	}{
		{
			name:               "full foundation model ARN, one month",
			modelArn:           "arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-lite-v1:0",
			commitmentDuration: "OneMonth",
			wantKey:            "novalite_1month",
			wantOK:             true,
		},
		{
			name:               "bare model ID, six months",
			modelArn:           "amazon.titan-text-express-v1",
			commitmentDuration: "SixMonths",
			wantKey:            "titantextg1express_6months",
			wantOK:             true,
		},
		{
			name:               "context-window variant suffix stripped, no commitment",
			modelArn:           "arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-micro-v1:0:128k",
			commitmentDuration: "",
			wantKey:            "novamicro_nocommit",
			wantOK:             true,
		},
		{
			name:               "Meta Llama, context-window suffix stripped",
			modelArn:           "arn:aws:bedrock:us-west-2::foundation-model/meta.llama3-1-70b-instruct-v1:0:128k",
			commitmentDuration: "OneMonth",
			wantKey:            "llama3.170b_1month",
			wantOK:             true,
		},
		{
			name:               "Nova 2 Lite, context-window suffix stripped",
			modelArn:           "arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-2-lite-v1:0:256k",
			commitmentDuration: "SixMonths",
			wantKey:            "nova2.0lite_6months",
			wantOK:             true,
		},
		{
			name:               "custom model ARN is out of scope",
			modelArn:           "arn:aws:bedrock:us-east-1:123456789012:custom-model/amazon.titan-text-express-v1:0/abc123",
			commitmentDuration: "OneMonth",
			wantOK:             false,
		},
		{
			name:               "unmapped foundation model",
			modelArn:           "arn:aws:bedrock:us-east-1::foundation-model/anthropic.claude-3-sonnet-20240229-v1:0",
			commitmentDuration: "OneMonth",
			wantOK:             false,
		},
		{
			name:               "unrecognized commitment duration",
			modelArn:           "amazon.nova-lite-v1:0",
			commitmentDuration: "ThreeMonths",
			wantOK:             false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key, ok := bedrockModelCatalogKey(tc.modelArn, tc.commitmentDuration)
			if ok != tc.wantOK || key != tc.wantKey {
				t.Errorf("bedrockModelCatalogKey(%q, %q) = (%q, %v), want (%q, %v)",
					tc.modelArn, tc.commitmentDuration, key, ok, tc.wantKey, tc.wantOK)
			}
		})
	}
}

func TestLoadTerraformStateMapsAppStreamFleet(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_appstream_fleet", "name": "fleet", "instances": [{"attributes": {"id": "fleet", "instance_type": "stream.standard.large", "compute_capacity": [{"desired_instances": 5}]}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Type != "appstream_fleet" || flat[0].InstanceType != "stream.standard.large" || flat[0].Count != 5 {
		t.Errorf("fleet = %+v, want Type=appstream_fleet InstanceType=stream.standard.large Count=5", flat[0])
	}
}

func TestLoadTerraformStateMapsStorageGatewayFSxSMBOnly(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_storagegateway_gateway", "name": "fsx", "instances": [{"attributes": {"id": "fsx", "gateway_type": "FILE_FSX_SMB"}}]},
    {"mode": "managed", "type": "aws_storagegateway_gateway", "name": "s3", "instances": [{"attributes": {"id": "s3", "gateway_type": "FILE_S3"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1 (FILE_S3 gateway has no fixed fee, unmapped)", len(flat))
	}
	if flat[0].Name != "fsx" || flat[0].Type != "storagegateway_fsx_smb" {
		t.Errorf("resource = %+v, want fsx/storagegateway_fsx_smb", flat[0])
	}
}

// TestLoadTerraformStateMapsEC2DedicatedHostFamilyOnly confirms a host
// declared with the plain instance_family attribute prices directly off it.
func TestLoadTerraformStateMapsEC2DedicatedHostFamilyOnly(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_ec2_host", "name": "family", "instances": [{"attributes": {"id": "family", "instance_family": "m5"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Name != "family" || flat[0].Type != "ec2_dedicated_host" || flat[0].InstanceType != "m5" {
		t.Errorf("resource = %+v, want family/ec2_dedicated_host/m5", flat[0])
	}
}

// TestLoadTerraformStateMapsEC2DedicatedHostViaInstanceType confirms a host
// declared via the mutually exclusive instance_type attribute (e.g.
// "m5.2xlarge") is priced too, by deriving the real billing dimension (the
// family prefix before the first ".") instead of being left unmapped — a
// Dedicated Host is billed by whole host/family regardless of which
// attribute named it.
func TestLoadTerraformStateMapsEC2DedicatedHostViaInstanceType(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_ec2_host", "name": "sizedonly", "instances": [{"attributes": {"id": "sizedonly", "instance_type": "m5.2xlarge"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Name != "sizedonly" || flat[0].Type != "ec2_dedicated_host" || flat[0].InstanceType != "m5" {
		t.Errorf("resource = %+v, want sizedonly/ec2_dedicated_host/m5 (family derived from instance_type)", flat[0])
	}
}

func TestLoadTerraformStateMapsNeptuneAnalyticsGraph(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_neptunegraph_graph", "name": "graph", "instances": [{"attributes": {"id": "graph", "provisioned_memory": 128}}]},
    {"mode": "managed", "type": "aws_neptunegraph_graph", "name": "graph_default", "instances": [{"attributes": {"id": "graph_default"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 2 {
		t.Fatalf("got %d resources, want 2", len(flat))
	}
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["graph"].Type != "neptune_analytics_graph" || byName["graph"].Count != 128 {
		t.Errorf("graph = %+v, want Type=neptune_analytics_graph Count=128", byName["graph"])
	}
	if byName["graph_default"].Count != 16 {
		t.Errorf("graph_default Count = %d, want 16 (AWS minimum when provisioned_memory unset)", byName["graph_default"].Count)
	}
}

func TestLoadTerraformStateMapsMSKServerlessAndQBusinessIndex(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_msk_serverless_cluster", "name": "cluster", "instances": [{"attributes": {"id": "cluster"}}]},
    {"mode": "managed", "type": "aws_qbusiness_index", "name": "idx", "instances": [{"attributes": {"id": "idx", "type": "ENTERPRISE", "capacity_configuration": [{"units": 3}]}}]},
    {"mode": "managed", "type": "aws_qbusiness_index", "name": "idx_default", "instances": [{"attributes": {"id": "idx_default"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 3 {
		t.Fatalf("got %d resources, want 3", len(flat))
	}
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["cluster"].Type != "msk_serverless_cluster" {
		t.Errorf("cluster Type = %q, want msk_serverless_cluster", byName["cluster"].Type)
	}
	if byName["idx"].Type != "qbusiness_index" || byName["idx"].InstanceType != "enterprise" || byName["idx"].Count != 3 {
		t.Errorf("idx = %+v, want Type=qbusiness_index InstanceType=enterprise Count=3", byName["idx"])
	}
	if byName["idx_default"].InstanceType != "starter" || byName["idx_default"].Count != 1 {
		t.Errorf("idx_default = %+v, want InstanceType=starter Count=1", byName["idx_default"])
	}
}

func TestLoadTerraformStateMapsEBSSnapshotClientVPNAndLambdaProvisionedConcurrency(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_ebs_snapshot", "name": "snap", "instances": [{"attributes": {"id": "snap", "volume_size": 100}}]},
    {"mode": "managed", "type": "aws_ec2_client_vpn_endpoint", "name": "vpn", "instances": [{"attributes": {"id": "vpn"}}]},
    {"mode": "managed", "type": "aws_lambda_provisioned_concurrency_config", "name": "pc", "instances": [{"attributes": {"id": "pc", "provisioned_concurrent_executions": 5}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 3 {
		t.Fatalf("got %d resources, want 3", len(flat))
	}
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	if byName["snap"].Type != "ebs_snapshot" || byName["snap"].SnapshotSize != 100 {
		t.Errorf("snap = %+v, want Type=ebs_snapshot SnapshotSize=100", byName["snap"])
	}
	if byName["vpn"].Type != "ec2_client_vpn_endpoint" {
		t.Errorf("vpn Type = %q, want ec2_client_vpn_endpoint", byName["vpn"].Type)
	}
	if byName["pc"].Type != "lambda_provisioned_concurrency_config" || byName["pc"].Count != 5 {
		t.Errorf("pc = %+v, want Type=lambda_provisioned_concurrency_config Count=5", byName["pc"])
	}
}

// TestLoadTerraformStateMapsAutoScalingGroupViaLaunchTemplate covers the one
// cross-resource reference this parser makes: an ASG's own attributes never
// carry an instance_type, so it must be resolved from the separate
// aws_launch_template resource it references by real (post-apply) ID.
func TestLoadTerraformStateMapsAutoScalingGroupViaLaunchTemplate(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_launch_template", "name": "lt", "instances": [{"attributes": {"id": "lt-0123abcd", "instance_type": "m5.large"}}]},
    {"mode": "managed", "type": "aws_autoscaling_group", "name": "asg", "instances": [{"attributes": {"id": "asg", "desired_capacity": 4, "min_size": 2, "max_size": 6, "launch_template": [{"id": "lt-0123abcd", "name": "lt", "version": "$Latest"}]}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	asg, ok := byName["asg"]
	if !ok {
		t.Fatalf("asg not found among mapped resources: %+v", flat)
	}
	if asg.Type != "ec2" || asg.InstanceType != "m5.large" {
		t.Errorf("asg = %+v, want Type=ec2 InstanceType=m5.large", asg)
	}
	if asg.Count != 4 {
		t.Errorf("asg.Count = %d, want 4 (desired_capacity takes priority over min/max)", asg.Count)
	}
}

// TestLoadTerraformStateMapsAutoScalingGroupViaLaunchConfiguration covers
// the older launch_configuration reference (by name, not ID) and the
// max_size/min_size fallback when desired_capacity isn't set.
func TestLoadTerraformStateMapsAutoScalingGroupViaLaunchConfiguration(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_launch_configuration", "name": "lc", "instances": [{"attributes": {"name": "my-lc", "instance_type": "t3.small"}}]},
    {"mode": "managed", "type": "aws_autoscaling_group", "name": "asg", "instances": [{"attributes": {"id": "asg", "min_size": 1, "max_size": 3, "launch_configuration": "my-lc"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	asg, ok := byName["asg"]
	if !ok {
		t.Fatalf("asg not found among mapped resources: %+v", flat)
	}
	if asg.Type != "ec2" || asg.InstanceType != "t3.small" {
		t.Errorf("asg = %+v, want Type=ec2 InstanceType=t3.small", asg)
	}
	if asg.Count != 0 || asg.AutoScalingMax != 3 || asg.AutoScalingMin != 1 {
		t.Errorf("asg = %+v, want Count=0 AutoScalingMax=3 AutoScalingMin=1 (no desired_capacity set)", asg)
	}
}

// TestLoadTerraformStateAutoScalingGroupResolvesLaunchTemplateByName covers
// launch_template referenced by name (mutually exclusive with id in the real
// AWS provider schema) -- a real bug fixed this session: only .id was ever
// checked, so a launch_template block using .name alone always missed the
// join and stayed unpriced even though the launch template's real
// instance_type was declared in the same state.
func TestLoadTerraformStateAutoScalingGroupResolvesLaunchTemplateByName(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_launch_template", "name": "lt", "instances": [{"attributes": {"id": "lt-0123abcd", "name": "my-lt", "instance_type": "m5.large"}}]},
    {"mode": "managed", "type": "aws_autoscaling_group", "name": "asg", "instances": [{"attributes": {"id": "asg", "desired_capacity": 4, "min_size": 2, "max_size": 6, "launch_template": [{"name": "my-lt", "version": "$Latest"}]}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	asg, ok := byName["asg"]
	if !ok {
		t.Fatalf("asg not found among mapped resources: %+v", flat)
	}
	if asg.Type != "ec2" || asg.InstanceType != "m5.large" {
		t.Errorf("asg = %+v, want Type=ec2 InstanceType=m5.large (resolved via launch_template.name)", asg)
	}
}

// TestLoadTerraformStateAutoScalingGroupDesiredCapacityZeroPricesAtZero is a
// regression test for a bug where an explicit desired_capacity=0 (a real,
// deliberate scale-to-zero) was indistinguishable from "not set" and fell
// back to pricing at max_size -- a silent overcharge (5x here) for a fleet
// that isn't actually running any instances.
func TestLoadTerraformStateAutoScalingGroupDesiredCapacityZeroPricesAtZero(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_launch_template", "name": "lt", "instances": [{"attributes": {"id": "lt-0123abcd", "instance_type": "m5.large"}}]},
    {"mode": "managed", "type": "aws_autoscaling_group", "name": "asg", "instances": [{"attributes": {"id": "asg", "desired_capacity": 0, "min_size": 0, "max_size": 5, "launch_template": [{"id": "lt-0123abcd", "version": "$Latest"}]}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	asg, ok := byName["asg"]
	if !ok {
		t.Fatalf("asg not found among mapped resources: %+v", flat)
	}
	if !asg.DesiredZero {
		t.Fatalf("asg.DesiredZero = false, want true (desired_capacity explicitly 0)")
	}
	if asg.Count != 0 || asg.AutoScalingMax != 0 || asg.AutoScalingMin != 0 {
		t.Errorf("asg = %+v, want Count=0 AutoScalingMax=0 AutoScalingMin=0 (DesiredZero must win over the max_size=5 fallback in pkg/cost.resourceCount)", asg)
	}
}

// TestLoadTerraformStateAutoScalingGroupUnresolvableStaysUnpriced is a
// regression test for a bug where an ASG whose launch_template/
// launch_configuration reference couldn't be resolved (missing, the
// referenced resource isn't in this same infrastructure, or — the most
// common real case — a brand-new plan where the launch_template's real
// "id" is still unknown) vanished from the report entirely: not shown, not
// counted in total_resources, not even priced $0. Confirmed live against
// terraform-webapp/main.tf: a fresh `terraform plan` of a new ASG+launch
// template pair showed 24 resources including the ASG; CloudCostTree
// reported only 23 with no aws_autoscaling_group in the breakdown at all.
// This contradicted the tool's own stated design (every other resource
// type "never silently disappears from the report", see
// convertCFNResource's default case) and its own doc comments elsewhere
// ("stays unpriced, same as any other missing-required-field gap" —
// launchTemplateIndex.byID's doc comment). The correct behavior: the ASG
// still shows up, priced $0 (empty InstanceType), same as any other
// resource missing a required pricing field.
func TestLoadTerraformStateAutoScalingGroupUnresolvableStaysUnpriced(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_autoscaling_group", "name": "orphan", "instances": [{"attributes": {"id": "orphan", "min_size": 1, "max_size": 3, "launch_template": [{"id": "lt-doesnotexist"}]}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v (want the unresolvable ASG to still be included, unpriced)", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1 (the ASG should still be visible, not dropped)", len(infra.Resources))
	}
	asg := infra.Resources[0]
	if asg.Type != "autoscaling_group_unresolved" || asg.InstanceType != "" {
		t.Errorf("asg = %+v, want Type=autoscaling_group_unresolved InstanceType=\"\" (unresolved, priced $0 rather than dropped, and not Type=ec2 since that would fail validateResource's required-field check)", asg)
	}
	if asg.AutoScalingMax != 3 || asg.AutoScalingMin != 1 {
		t.Errorf("asg = %+v, want AutoScalingMax=3 AutoScalingMin=1 (still resolved from the ASG's own attributes)", asg)
	}
}

// TestLoadTerraformStateMapsSageMakerEndpointViaEndpointConfig covers the
// second (and only other) cross-resource reference this parser makes: an
// aws_sagemaker_endpoint's own attributes never carry an instance_type, so
// it must be resolved from the separate aws_sagemaker_endpoint_configuration
// resource it references by name.
func TestLoadTerraformStateMapsSageMakerEndpointViaEndpointConfig(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_sagemaker_endpoint_configuration", "name": "cfg", "instances": [{"attributes": {"name": "my-endpoint-config", "production_variants": [{"instance_type": "ml.m5.xlarge", "variant_name": "AllTraffic"}]}}]},
    {"mode": "managed", "type": "aws_sagemaker_endpoint", "name": "ep", "instances": [{"attributes": {"id": "ep", "endpoint_config_name": "my-endpoint-config"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	byName := map[string]model.Resource{}
	for _, r := range flat {
		byName[r.Name] = r
	}
	ep, ok := byName["ep"]
	if !ok {
		t.Fatalf("ep not found among mapped resources: %+v", flat)
	}
	if ep.Type != "sagemaker_endpoint" || ep.InstanceType != "ml.m5.xlarge" {
		t.Errorf("ep = %+v, want Type=sagemaker_endpoint InstanceType=ml.m5.xlarge", ep)
	}
}

// TestLoadTerraformStateSageMakerEndpointInstanceCount checks that an
// endpoint config's production_variants[0].initial_instance_count is carried
// onto the endpoint as Count — AWS bills every instance behind an instance-
// based real-time endpoint, so a 2-instance HA endpoint (the minimum for an
// SLA-backed deployment) must cost twice a single-instance one, not the
// same. Previously the parser read only instance_type and always priced one.
func TestLoadTerraformStateSageMakerEndpointInstanceCount(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_sagemaker_endpoint_configuration", "name": "cfg", "instances": [{"attributes": {"name": "ha-config", "production_variants": [{"instance_type": "ml.m5.xlarge", "initial_instance_count": 3, "variant_name": "AllTraffic"}]}}]},
    {"mode": "managed", "type": "aws_sagemaker_endpoint", "name": "ep", "instances": [{"attributes": {"id": "ep", "endpoint_config_name": "ha-config"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	var ep model.Resource
	for _, r := range flattenResources(infra.Resources) {
		if r.Name == "ep" {
			ep = r
		}
	}
	if ep.Type != "sagemaker_endpoint" || ep.InstanceType != "ml.m5.xlarge" || ep.Count != 3 {
		t.Errorf("ep = %+v, want Type=sagemaker_endpoint InstanceType=ml.m5.xlarge Count=3", ep)
	}
}

// TestLoadTerraformStateSageMakerEndpointUnresolvableStaysUnpriced is a
// regression test for the same class of bug as
// TestLoadTerraformStateAutoScalingGroupUnresolvableStaysUnpriced: an
// endpoint whose endpoint_config_name reference can't be resolved (missing,
// or the referenced resource isn't in this same infrastructure) used to
// vanish from the report entirely via "return nil, nil" instead of staying
// visible and unpriced. Unlike the ASG case, no distinct type is needed
// here — validateResource has no required-field check for
// "sagemaker_endpoint", so an empty InstanceType doesn't fail the whole
// load.
func TestLoadTerraformStateSageMakerEndpointUnresolvableStaysUnpriced(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_sagemaker_endpoint", "name": "orphan", "instances": [{"attributes": {"id": "orphan", "endpoint_config_name": "does-not-exist"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v (want the unresolvable endpoint to still be included, unpriced)", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1 (the endpoint should still be visible, not dropped)", len(infra.Resources))
	}
	ep := infra.Resources[0]
	if ep.Type != "sagemaker_endpoint" || ep.InstanceType != "" {
		t.Errorf("ep = %+v, want Type=sagemaker_endpoint InstanceType=\"\" (unresolved, priced $0 rather than dropped)", ep)
	}
}

func TestLoadTerraformStateMapsEKSNodeGroup(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_eks_node_group", "name": "ng", "instances": [{"attributes": {"id": "ng", "instance_types": ["m5.large"], "scaling_config": [{"desired_size": 3, "min_size": 1, "max_size": 5}]}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Type != "ec2" || flat[0].InstanceType != "m5.large" || flat[0].Count != 3 {
		t.Errorf("ng = %+v, want Type=ec2 InstanceType=m5.large Count=3", flat[0])
	}
}

// TestLoadTerraformStateMapsEKSFargateProfile is a regression test for the
// EKS Fargate profile gap: aws_eks_fargate_profile has no
// per-pod cpu/memory to read (that lives in the Kubernetes pod spec, a data
// source no format this tool parses), so it's priced via the assumed
// Fargate baseline (resourceHourly["eks_fargate_profile"]) rather than left
// unmapped/invisible.
func TestLoadTerraformStateMapsEKSFargateProfile(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_eks_fargate_profile", "name": "fp", "instances": [{"attributes": {"fargate_profile_name": "fp"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	flat := flattenResources(infra.Resources)
	if len(flat) != 1 {
		t.Fatalf("got %d resources, want 1", len(flat))
	}
	if flat[0].Type != "eks_fargate_profile" {
		t.Errorf("fp = %+v, want Type=eks_fargate_profile", flat[0])
	}
}

// TestLoadTerraformStateMapsRound7FlatFeeAndCloudSearchTypes covers the
// Round 5-research candidates that turned out to already be fully wired
// for pricing/CloudFormation/Pulumi (kms_key, route53_zone,
// route53_health_check, cloudsearch_domain) but had no Terraform case at
// all, plus the genuinely-new workmail_user/shield_subscription additions
// and kinesis_stream's shard-count/stream-mode upgrade.
func TestLoadTerraformStateMapsRound7FlatFeeAndCloudSearchTypes(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_kms_key", "name": "k", "instances": [{"attributes": {}}]},
    {"mode": "managed", "type": "aws_route53_zone", "name": "z", "instances": [{"attributes": {"name": "example.com"}}]},
    {"mode": "managed", "type": "aws_route53_health_check", "name": "hc", "instances": [{"attributes": {}}]},
    {"mode": "managed", "type": "aws_workmail_user", "name": "u", "instances": [{"attributes": {}}]},
    {"mode": "managed", "type": "aws_shield_subscription", "name": "s", "instances": [{"attributes": {}}]},
    {"mode": "managed", "type": "aws_cloudsearch_domain", "name": "cs", "instances": [{"attributes": {"scaling_parameters": [{"desired_instance_type": "search.medium"}]}}]},
    {"mode": "managed", "type": "aws_kinesis_stream", "name": "provisioned", "instances": [{"attributes": {"shard_count": 5}}]},
    {"mode": "managed", "type": "aws_kinesis_stream", "name": "ondemand", "instances": [{"attributes": {"stream_mode_details": [{"stream_mode": "ON_DEMAND"}]}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range flattenResources(infra.Resources) {
		byName[r.Name] = r
	}

	wantType := map[string]string{
		"k": "kms_key", "z": "route53_zone", "hc": "route53_health_check",
		"u": "workmail_user", "s": "shield_subscription", "cs": "cloudsearch_domain",
		"provisioned": "kinesis_stream", "ondemand": "kinesis_stream",
	}
	for name, want := range wantType {
		if byName[name].Type != want {
			t.Errorf("%s Type = %q, want %q", name, byName[name].Type, want)
		}
	}
	if byName["cs"].InstanceType != "search.medium" {
		t.Errorf("cs InstanceType = %q, want search.medium", byName["cs"].InstanceType)
	}
	if byName["provisioned"].KinesisStreamShardCount != 5 {
		t.Errorf("provisioned KinesisStreamShardCount = %d, want 5", byName["provisioned"].KinesisStreamShardCount)
	}
	if byName["provisioned"].KinesisStreamMode != "" {
		t.Errorf("provisioned KinesisStreamMode = %q, want empty (defaults to PROVISIONED)", byName["provisioned"].KinesisStreamMode)
	}
	if byName["ondemand"].KinesisStreamMode != "ON_DEMAND" {
		t.Errorf("ondemand KinesisStreamMode = %q, want ON_DEMAND", byName["ondemand"].KinesisStreamMode)
	}
}

// TestLoadTerraformStateMapsGroup1SimpleFixedCapacityTypes covers Athena
// Capacity Reservation, FinSpace Kx Cluster, Lightsail Container Service,
// AppStream Image Builder, and API Gateway Stage cache — the 5 "clean,
// single-attribute-lookup" Round 5 candidates confirmed against real bulk
// data and picked first, ahead of the more complex WorkSpaces/CodeBuild
// Fleet/MediaConvert/MediaLive candidates deferred to a later round.
func TestLoadTerraformStateMapsGroup1SimpleFixedCapacityTypes(t *testing.T) {
	const sample = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_athena_capacity_reservation", "name": "res", "instances": [{"attributes": {"target_dpus": 24}}]},
    {"mode": "managed", "type": "aws_finspace_kx_cluster", "name": "kx", "instances": [{"attributes": {"capacity_configuration": [{"node_type": "kx.s.2xlarge", "node_count": 2}]}}]},
    {"mode": "managed", "type": "aws_lightsail_container_service", "name": "cs", "instances": [{"attributes": {"power": "micro", "scale": 2}}]},
    {"mode": "managed", "type": "aws_appstream_image_builder", "name": "ib", "instances": [{"attributes": {"instance_type": "stream.standard.large"}}]},
    {"mode": "managed", "type": "aws_api_gateway_stage", "name": "cached", "instances": [{"attributes": {"cache_cluster_enabled": true, "cache_cluster_size": "1.6"}}]},
    {"mode": "managed", "type": "aws_api_gateway_stage", "name": "uncached", "instances": [{"attributes": {"cache_cluster_enabled": false}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadTerraformStateBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range flattenResources(infra.Resources) {
		byName[r.Name] = r
	}

	wantType := map[string]string{
		"res": "athena_capacity_reservation", "kx": "finspace_kx_cluster",
		"cs": "lightsail_container_service", "ib": "appstream_image_builder",
		"cached": "api_gateway_stage_cache", "uncached": "api_gateway_stage_cache",
	}
	for name, want := range wantType {
		if byName[name].Type != want {
			t.Errorf("%s Type = %q, want %q", name, byName[name].Type, want)
		}
	}
	if byName["res"].Count != 24 {
		t.Errorf("res Count = %d, want 24", byName["res"].Count)
	}
	if byName["kx"].InstanceType != "kx.s.2xlarge" || byName["kx"].Count != 2 {
		t.Errorf("kx = %+v, want InstanceType=kx.s.2xlarge Count=2", byName["kx"])
	}
	if byName["cs"].InstanceType != "micro" || byName["cs"].Count != 2 {
		t.Errorf("cs = %+v, want InstanceType=micro Count=2", byName["cs"])
	}
	if byName["ib"].InstanceType != "stream.standard.large" {
		t.Errorf("ib InstanceType = %q, want stream.standard.large", byName["ib"].InstanceType)
	}
	if byName["cached"].InstanceType != "1.6" {
		t.Errorf("cached InstanceType = %q, want 1.6", byName["cached"].InstanceType)
	}
	if byName["uncached"].InstanceType != "" {
		t.Errorf("uncached InstanceType = %q, want empty (cache_cluster_enabled=false)", byName["uncached"].InstanceType)
	}
}
