package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Regression coverage for a bug where CloudFormation resource types this
// tool documents as supported (SQS, SNS) had no case in
// convertCloudFormationResource at all, so the "default: return nil"
// fallback dropped them from the model entirely — not priced at $0, just
// invisible: a template declaring 3 resources produced a report with
// total_resources: 1 before this existed.
const sampleCFNWithUnmappedServiceTypes = `{
  "Resources": {
    "MyQueue": {"Type": "AWS::SQS::Queue", "Properties": {}},
    "MyTopic": {"Type": "AWS::SNS::Topic", "Properties": {}},
    "MyBucket": {"Type": "AWS::S3::Bucket", "Properties": {}}
  }
}`

// TestLoadCloudFormationMapsTags is a regression test for a bug where
// convertCFNResource never read a resource's "Tags" property at all, so
// every CloudFormation-parsed resource had an empty Tags map regardless of
// what the template declared — every tag-based policy/governance rule
// (see pkg/policy) false-positived as "missing" for CloudFormation input
// specifically, since Terraform/.tfstate and this tool's own YAML/JSON
// schema populate Tags correctly. Also covers a Tags entry with an
// unresolved intrinsic Value (reads as an empty string, same as any other
// unresolved CFN property) and a resource with no Tags property at all
// (stays nil, not an empty map).
const sampleCFNWithTags = `{
  "Resources": {
    "TaggedBucket": {
      "Type": "AWS::S3::Bucket",
      "Properties": {
        "Tags": [
          {"Key": "Environment", "Value": "production"},
          {"Key": "Owner", "Value": "platform-team"}
        ]
      }
    },
    "UnresolvedTagBucket": {
      "Type": "AWS::S3::Bucket",
      "Properties": {
        "Tags": [
          {"Key": "Environment", "Value": {"Fn::Sub": "${AWS::StackName}-env"}}
        ]
      }
    },
    "UntaggedBucket": {
      "Type": "AWS::S3::Bucket",
      "Properties": {}
    }
  }
}`

func TestLoadCloudFormationMapsTags(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithTags), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}

	byName := map[string]int{}
	for i, r := range infra.Resources {
		byName[r.Name] = i
	}

	tagged := infra.Resources[byName["TaggedBucket"]]
	if tagged.Tags["Environment"] != "production" || tagged.Tags["Owner"] != "platform-team" {
		t.Errorf("TaggedBucket.Tags = %v, want Environment=production, Owner=platform-team", tagged.Tags)
	}

	unresolved := infra.Resources[byName["UnresolvedTagBucket"]]
	if _, ok := unresolved.Tags["Environment"]; !ok || unresolved.Tags["Environment"] != "" {
		t.Errorf("UnresolvedTagBucket.Tags[Environment] = %q, want empty string (unresolved intrinsic), key present", unresolved.Tags["Environment"])
	}

	untagged := infra.Resources[byName["UntaggedBucket"]]
	if untagged.Tags != nil {
		t.Errorf("UntaggedBucket.Tags = %v, want nil (no Tags property declared)", untagged.Tags)
	}
}

func TestLoadCloudFormationMapsDocumentedServiceTypesToCatalogKeys(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithUnmappedServiceTypes), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}

	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3 (all three declared resources, none silently dropped)", len(infra.Resources))
	}

	want := map[string]string{"MyQueue": "sqs", "MyTopic": "sns", "MyBucket": "s3_bucket"}
	got := map[string]string{}
	for _, r := range infra.Resources {
		got[r.Name] = r.Type
	}
	for name, wantType := range want {
		if got[name] != wantType {
			t.Errorf("resource %q Type = %q, want %q", name, got[name], wantType)
		}
	}
}

// TestLoadCloudFormationMapsNewlySupportedServiceTypes covers the batch of
// services added after the SQS/SNS pass above: MSK, OpenSearch, DocumentDB
// (cluster + instance), Neptune (cluster + instance), Global Accelerator,
// and ElastiCache ReplicationGroup (Redis in replication/cluster mode,
// distinct from the single-node CacheCluster already covered elsewhere).
const sampleCFNWithNewlySupportedServiceTypes = `{
  "Resources": {
    "MyKafka": {"Type": "AWS::MSK::Cluster", "Properties": {}},
    "MySearch": {"Type": "AWS::OpenSearchService::Domain", "Properties": {}},
    "MyDocDBCluster": {"Type": "AWS::DocDB::DBCluster", "Properties": {}},
    "MyDocDBInstance": {"Type": "AWS::DocDB::DBInstance", "Properties": {"DBInstanceClass": "db.r5.large"}},
    "MyNeptuneCluster": {"Type": "AWS::Neptune::DBCluster", "Properties": {}},
    "MyNeptuneInstance": {"Type": "AWS::Neptune::DBInstance", "Properties": {"DBInstanceClass": "db.r5.large"}},
    "MyAccelerator": {"Type": "AWS::GlobalAccelerator::Accelerator", "Properties": {}},
    "MyRedisReplGroup": {"Type": "AWS::ElastiCache::ReplicationGroup", "Properties": {}}
  }
}`

func TestLoadCloudFormationMapsNewlySupportedServiceTypes(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithNewlySupportedServiceTypes), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 8 {
		t.Fatalf("len(infra.Resources) = %d, want 8 (none silently dropped)", len(infra.Resources))
	}

	wantType := map[string]string{
		"MyKafka":           "msk_cluster",
		"MySearch":          "opensearch_domain",
		"MyDocDBCluster":    "docdb_cluster",
		"MyDocDBInstance":   "docdb_cluster_instance",
		"MyNeptuneCluster":  "neptune_cluster",
		"MyNeptuneInstance": "neptune_cluster_instance",
		"MyAccelerator":     "global_accelerator",
		"MyRedisReplGroup":  "elasticache_cluster",
	}
	byName := map[string]struct {
		Type         string
		InstanceType string
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type         string
			InstanceType string
		}{r.Type, r.InstanceType}
	}
	for name, want := range wantType {
		if byName[name].Type != want {
			t.Errorf("resource %q Type = %q, want %q", name, byName[name].Type, want)
		}
	}
	if byName["MyDocDBInstance"].InstanceType != "db.r5.large" {
		t.Errorf("MyDocDBInstance InstanceType = %q, want db.r5.large", byName["MyDocDBInstance"].InstanceType)
	}
	if byName["MyNeptuneInstance"].InstanceType != "db.r5.large" {
		t.Errorf("MyNeptuneInstance InstanceType = %q, want db.r5.large", byName["MyNeptuneInstance"].InstanceType)
	}
}

// TestLoadCloudFormationMapsSecondBatchOfNewlySupportedServiceTypes covers
// Network Firewall, WAFv2 Web ACL, and FSx for Windows File Server and
// Lustre (an AWS::FSx::FileSystem with FileSystemType "Windows" or
// "Lustre" — OpenZFS/ONTAP are covered by
// TestLoadCloudFormationMapsFSxOpenZFSAndONTAP; a genuinely unrecognized
// FileSystemType is still dropped).
const sampleCFNWithSecondBatchOfNewlySupportedServiceTypes = `{
  "Resources": {
    "MyFirewall": {"Type": "AWS::NetworkFirewall::Firewall", "Properties": {}},
    "MyWebACL": {"Type": "AWS::WAFv2::WebACL", "Properties": {}},
    "MyWindowsFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "Windows"}},
    "MyLustreFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "Lustre"}},
    "MyUnknownFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "SomeFutureType"}}
  }
}`

func TestLoadCloudFormationMapsSecondBatchOfNewlySupportedServiceTypes(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithSecondBatchOfNewlySupportedServiceTypes), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	// MyUnknownFS is dropped (an unrecognized FileSystemType), so 4 of the 5
	// declared resources should come through.
	if len(infra.Resources) != 4 {
		t.Fatalf("len(infra.Resources) = %d, want 4 (MyUnknownFS unrecognized FileSystemType)", len(infra.Resources))
	}

	want := map[string]string{
		"MyFirewall":  "network_firewall",
		"MyWebACL":    "waf_web_acl",
		"MyWindowsFS": "fsx_windows_file_system",
		"MyLustreFS":  "fsx_lustre_file_system",
	}
	got := map[string]string{}
	for _, r := range infra.Resources {
		got[r.Name] = r.Type
	}
	for name, wantType := range want {
		if got[name] != wantType {
			t.Errorf("resource %q Type = %q, want %q", name, got[name], wantType)
		}
	}
}

// TestLoadCloudFormationMapsLightsailInstanceBundleID mirrors the Terraform
// equivalent: AWS::Lightsail::Instance's BundleId selects a fixed flat
// monthly price, captured into InstanceType.
const sampleCFNWithLightsailInstance = `{
  "Resources": {
    "MyBlog": {"Type": "AWS::Lightsail::Instance", "Properties": {"BundleId": "nano_2_0"}}
  }
}`

func TestLoadCloudFormationMapsLightsailInstanceBundleID(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithLightsailInstance), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "lightsail_instance" {
		t.Errorf("Type = %q, want lightsail_instance", infra.Resources[0].Type)
	}
	if infra.Resources[0].InstanceType != "nano_2_0" {
		t.Errorf("InstanceType = %q, want nano_2_0", infra.Resources[0].InstanceType)
	}
}

// TestLoadCloudFormationMapsLightsailDatabaseBundleID mirrors
// TestLoadCloudFormationMapsLightsailInstanceBundleID for
// AWS::Lightsail::Database, whose bundle_id property is named
// RelationalDatabaseBundleId (not BundleId).
const sampleCFNWithLightsailDatabase = `{
  "Resources": {
    "MyDB": {"Type": "AWS::Lightsail::Database", "Properties": {"RelationalDatabaseBundleId": "large_ha_2_0"}}
  }
}`

func TestLoadCloudFormationMapsLightsailDatabaseBundleID(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithLightsailDatabase), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "lightsail_database" {
		t.Errorf("Type = %q, want lightsail_database", infra.Resources[0].Type)
	}
	if infra.Resources[0].InstanceType != "large_ha_2_0" {
		t.Errorf("InstanceType = %q, want large_ha_2_0", infra.Resources[0].InstanceType)
	}
}

// TestLoadCloudFormationMapsWorkspacesWorkspaceComputeTypeAndRunningMode
// mirrors the Terraform equivalent for AWS::WorkSpaces::Workspace.
const sampleCFNWithWorkspacesWorkspace = `{
  "Resources": {
    "MyWorkspace": {"Type": "AWS::WorkSpaces::Workspace", "Properties": {
      "BundleId": "wsb-bh8rsxt14",
      "WorkspaceProperties": {"ComputeTypeName": "PERFORMANCE", "RunningMode": "AUTO_STOP"}
    }}
  }
}`

func TestLoadCloudFormationMapsWorkspacesWorkspaceComputeTypeAndRunningMode(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithWorkspacesWorkspace), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "workspaces_workspace" {
		t.Errorf("Type = %q, want workspaces_workspace", infra.Resources[0].Type)
	}
	if infra.Resources[0].InstanceType != "performance" {
		t.Errorf("InstanceType = %q, want performance", infra.Resources[0].InstanceType)
	}
	if infra.Resources[0].WorkspacesRunningMode != "AUTO_STOP" {
		t.Errorf("WorkspacesRunningMode = %q, want AUTO_STOP", infra.Resources[0].WorkspacesRunningMode)
	}
}

// TestLoadCloudFormationMapsCodebuildFleetAttributes mirrors the Terraform
// equivalent for AWS::CodeBuild::Fleet — including ComputeConfiguration's
// lowerCamelCase nested property names, unlike this template's own
// top-level PascalCase properties.
const sampleCFNWithCodebuildFleet = `{
  "Resources": {
    "MyFleet": {"Type": "AWS::CodeBuild::Fleet", "Properties": {
      "ComputeType": "CUSTOM_INSTANCE_TYPE",
      "EnvironmentType": "LINUX_EC2",
      "BaseCapacity": 3,
      "ComputeConfiguration": {"instanceType": "r7a.48xlarge", "vCpu": 192, "memory": 1536, "machineType": "GENERAL"}
    }}
  }
}`

func TestLoadCloudFormationMapsCodebuildFleetAttributes(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithCodebuildFleet), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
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

// TestLoadCloudFormationMapsSagemakerAppAttributes mirrors the Terraform
// equivalent for AWS::SageMaker::App.
const sampleCFNWithSagemakerApp = `{
  "Resources": {
    "MyApp": {"Type": "AWS::SageMaker::App", "Properties": {
      "AppType": "KernelGateway",
      "ResourceSpec": {"InstanceType": "ml.t3.medium"}
    }}
  }
}`

func TestLoadCloudFormationMapsSagemakerAppAttributes(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithSagemakerApp), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "sagemaker_app" {
		t.Errorf("Type = %q, want sagemaker_app", infra.Resources[0].Type)
	}
	if infra.Resources[0].InstanceType != "kernelgateway" {
		t.Errorf("InstanceType = %q, want kernelgateway", infra.Resources[0].InstanceType)
	}
	if infra.Resources[0].SageMakerAppInstanceType != "ml.t3.medium" {
		t.Errorf("SageMakerAppInstanceType = %q, want ml.t3.medium", infra.Resources[0].SageMakerAppInstanceType)
	}
}

// TestLoadCloudFormationMapsMediaConvertQueuePricingPlan mirrors the
// Terraform equivalent for AWS::MediaConvert::Queue — CFN can only ever
// declare ON_DEMAND queues (confirmed from AWS's own docs: no
// ReservationPlanSettings property exists in CFN at all), so this only
// asserts PricingPlan is read, not any reserved_slots equivalent.
const sampleCFNWithMediaConvertQueue = `{
  "Resources": {
    "MyQueue": {"Type": "AWS::MediaConvert::Queue", "Properties": {
      "PricingPlan": "ON_DEMAND"
    }}
  }
}`

func TestLoadCloudFormationMapsMediaConvertQueuePricingPlan(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithMediaConvertQueue), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "media_convert_queue" {
		t.Errorf("Type = %q, want media_convert_queue", infra.Resources[0].Type)
	}
	if infra.Resources[0].MediaConvertPricingPlan != "ON_DEMAND" {
		t.Errorf("MediaConvertPricingPlan = %q, want ON_DEMAND", infra.Resources[0].MediaConvertPricingPlan)
	}
}

// TestLoadCloudFormationMapsMedialiveChannelAndOutputs mirrors the
// Terraform equivalent for AWS::MediaLive::Channel, including
// ComputeConfiguration-shaped joins via VideoDescriptionName.
const sampleCFNWithMedialiveChannel = `{
  "Resources": {
    "MyChannel": {"Type": "AWS::MediaLive::Channel", "Properties": {
      "ChannelClass": "STANDARD",
      "InputSpecification": {"Codec": "AVC", "Resolution": "HD", "MaximumBitrate": "MAX_10_MBPS"},
      "EncoderSettings": {
        "VideoDescriptions": [{
          "Name": "example-video",
          "Width": 1920,
          "Height": 1080,
          "CodecSettings": {
            "H264Settings": {"Bitrate": 5000000, "FramerateNumerator": 30, "FramerateDenominator": 1, "QualityLevel": "STANDARD_QUALITY"}
          }
        }],
        "OutputGroups": [{
          "Outputs": [
            {"OutputName": "example-name", "VideoDescriptionName": "example-video"},
            {"OutputName": "orphan", "VideoDescriptionName": "does-not-exist"}
          ]
        }]
      }
    }}
  }
}`

func TestLoadCloudFormationMapsMedialiveChannelAndOutputs(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithMedialiveChannel), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "medialive_channel" {
		t.Errorf("Type = %q, want medialive_channel", r.Type)
	}
	if r.MediaLiveChannelClass != "STANDARD" {
		t.Errorf("MediaLiveChannelClass = %q, want STANDARD", r.MediaLiveChannelClass)
	}
	if r.MediaLiveInputCodec != "AVC" || r.MediaLiveInputResolution != "HD" || r.MediaLiveInputMaxBitrate != "MAX_10_MBPS" {
		t.Errorf("input spec = %q/%q/%q, want AVC/HD/MAX_10_MBPS", r.MediaLiveInputCodec, r.MediaLiveInputResolution, r.MediaLiveInputMaxBitrate)
	}
	if len(r.Children) != 1 {
		t.Fatalf("len(Children) = %d, want 1 (the orphan output must be skipped)", len(r.Children))
	}
	child := r.Children[0]
	if child.Type != "medialive_channel_output" || child.InstanceType != "avc" {
		t.Errorf("child Type/InstanceType = %q/%q, want medialive_channel_output/avc", child.Type, child.InstanceType)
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
}

// TestLoadCloudFormationGenericFallbackKeepsUnmappedTypesVisible is
// regression coverage for a bug where any AWS::* resource type with no
// explicit case in convertCFNResource vanished entirely (a bare
// "return nil"), not even counted in total_resources — worse than pricing
// at $0, since $0 at least shows the resource exists. Mirrors Terraform's
// existing normalizeTerraformResourceType fallback.
const sampleCFNWithGenericFallback = `{
  "Resources": {
    "MyThing": {"Type": "AWS::IoT::Thing", "Properties": {}},
    "MyRealBucket": {"Type": "AWS::S3::Bucket", "Properties": {}},
    "MyCustomThing": {"Type": "Custom::NotAWS", "Properties": {}}
  }
}`

func TestLoadCloudFormationGenericFallbackKeepsUnmappedTypesVisible(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithGenericFallback), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	// MyCustomThing (not "AWS::"-prefixed) is still deliberately dropped.
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2 (MyCustomThing deliberately dropped)", len(infra.Resources))
	}

	got := map[string]string{}
	for _, r := range infra.Resources {
		got[r.Name] = r.Type
	}
	if got["MyThing"] != "iot_thing" {
		t.Errorf("MyThing Type = %q, want iot_thing", got["MyThing"])
	}
	if got["MyRealBucket"] != "s3_bucket" {
		t.Errorf("MyRealBucket Type = %q, want s3_bucket (explicit mapping still takes priority)", got["MyRealBucket"])
	}
}

// TestLoadCloudFormationParsesRealCDKSynthesizedTemplate proves (not just
// argues from reading convertCFNResource/cfnTemplate) that a real `cdk
// synth` output parses through this same CloudFormation converter with no
// CDK-specific code at all: examples/cloudformation/cdk/cdk.out/CdkDemoStack.template.json
// is the actual, unmodified output of synthesizing examples/cloudformation/cdk's CDK
// app (see that directory's README for the exact commands used to produce
// it) — not a hand-written template shaped like what CDK "should" produce.
// It covers an L2 ec2.Instance, rds.DatabaseInstance and s3.Bucket, an L1
// ec2.CfnVolume, the synthetic AWS::CDK::Metadata resource CDK always
// injects, and one Fn::GetAtt cross-resource reference (the RDS instance's
// security group) — the one documented, pre-existing CDK-relevant
// limitation (unresolved intrinsics read as empty, not an error).
func TestLoadCloudFormationParsesRealCDKSynthesizedTemplate(t *testing.T) {
	path := filepath.Join("..", "..", "..", "examples", "cloudformation", "cdk", "cdk.out", "CdkDemoStack.template.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}

	infra, err := loadCloudFormationBytes(data, nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}

	// flattenResources (terraform_state_test.go) walks Children too: CDK
	// synthesizes real DependsOn edges between these resources (e.g. the
	// RDS instance's security group), which this project's CloudFormation
	// converter now nests exactly like Terraform's depends_on already did
	// -- a flat top-level-only search would miss a resource CDK happened
	// to nest under another, even though it's still fully present and
	// priced.
	all := flattenResources(infra.Resources)

	byType := map[string]int{}
	for _, r := range all {
		byType[r.Type]++
	}

	// The synthetic AWS::CDK::Metadata resource CDK always injects falls to
	// the generic fallback rather than breaking parsing or being dropped.
	if byType["cdk_metadata"] != 1 {
		t.Errorf("cdk_metadata count = %d, want 1 (AWS::CDK::Metadata via the generic fallback)", byType["cdk_metadata"])
	}

	priced := map[string]float64{}
	for _, r := range all {
		switch r.Type {
		case "ec2":
			priced["ec2"] = 1
			if r.InstanceType != "m5.large" {
				t.Errorf("ec2 InstanceType = %q, want m5.large (a literal-valued L2 construct property)", r.InstanceType)
			}
		case "rds":
			priced["rds"] = 1
			if r.InstanceType != "db.m5.large" {
				t.Errorf("rds InstanceType = %q, want db.m5.large", r.InstanceType)
			}
			if r.SizeGB != 100 {
				t.Errorf("rds SizeGB = %v, want 100", r.SizeGB)
			}
		case "s3_bucket":
			priced["s3_bucket"] = 1
		case "ebs":
			priced["ebs"] = 1
			if r.SizeGB != 100 || r.VolumeType != "gp3" {
				t.Errorf("ebs SizeGB/VolumeType = %v/%q, want 100/gp3 (an L1 ec2.CfnVolume construct)", r.SizeGB, r.VolumeType)
			}
		}
	}
	for _, want := range []string{"ec2", "rds", "s3_bucket", "ebs"} {
		if priced[want] == 0 {
			t.Errorf("no %s resource found in the parsed CDK template", want)
		}
	}
}

// TestLoadCloudFormationMapsDirectoryServiceAndDAX covers AWS Managed
// Microsoft AD and DAX cluster.
const sampleCFNWithDirectoryServiceAndDAX = `{
  "Resources": {
    "MyAD": {"Type": "AWS::DirectoryService::MicrosoftAD", "Properties": {}},
    "MyDAX": {"Type": "AWS::DAX::Cluster", "Properties": {"NodeType": "dax.r4.large"}}
  }
}`

func TestLoadCloudFormationMapsDirectoryServiceAndDAX(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithDirectoryServiceAndDAX), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}

	got := map[string]struct {
		Type         string
		InstanceType string
	}{}
	for _, r := range infra.Resources {
		got[r.Name] = struct {
			Type         string
			InstanceType string
		}{r.Type, r.InstanceType}
	}
	if got["MyAD"].Type != "directory_service" {
		t.Errorf("MyAD Type = %q, want directory_service", got["MyAD"].Type)
	}
	if got["MyDAX"].Type != "dax_cluster" {
		t.Errorf("MyDAX Type = %q, want dax_cluster", got["MyDAX"].Type)
	}
	if got["MyDAX"].InstanceType != "dax.r4.large" {
		t.Errorf("MyDAX InstanceType = %q, want dax.r4.large", got["MyDAX"].InstanceType)
	}
}

// TestLoadCloudFormationMapsMQBackupCloudHSMAndResolverEndpoint covers
// Amazon MQ, AWS Backup vault, CloudHSM, and Route 53 Resolver Endpoint.
const sampleCFNWithMQBackupCloudHSMAndResolverEndpoint = `{
  "Resources": {
    "MyBroker": {"Type": "AWS::AmazonMQ::Broker", "Properties": {"HostInstanceType": "mq.t3.micro"}},
    "MyVault": {"Type": "AWS::Backup::BackupVault", "Properties": {}},
    "MyHSM": {"Type": "AWS::CloudHSM::Hsm", "Properties": {}},
    "MyResolver": {"Type": "AWS::Route53Resolver::ResolverEndpoint", "Properties": {}}
  }
}`

func TestLoadCloudFormationMapsMQBackupCloudHSMAndResolverEndpoint(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithMQBackupCloudHSMAndResolverEndpoint), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 4 {
		t.Fatalf("len(infra.Resources) = %d, want 4", len(infra.Resources))
	}

	got := map[string]struct {
		Type         string
		InstanceType string
	}{}
	for _, r := range infra.Resources {
		got[r.Name] = struct {
			Type         string
			InstanceType string
		}{r.Type, r.InstanceType}
	}
	wantType := map[string]string{
		"MyBroker":   "mq_broker",
		"MyVault":    "backup_vault",
		"MyHSM":      "cloudhsm",
		"MyResolver": "route53_resolver_endpoint",
	}
	for name, want := range wantType {
		if got[name].Type != want {
			t.Errorf("resource %q Type = %q, want %q", name, got[name].Type, want)
		}
	}
	if got["MyBroker"].InstanceType != "mq.t3.micro" {
		t.Errorf("MyBroker InstanceType = %q, want mq.t3.micro", got["MyBroker"].InstanceType)
	}
}

// TestLoadCloudFormationMapsSageMakerTransferDirectConnectECRMWAAAndACMPCA
// mirrors the Terraform equivalent for CloudFormation.
const sampleCFNWithSageMakerTransferDirectConnectECRMWAAAndACMPCA = `{
  "Resources": {
    "MyNotebook": {"Type": "AWS::SageMaker::NotebookInstance", "Properties": {"InstanceType": "ml.t3.medium"}},
    "MyServer": {"Type": "AWS::Transfer::Server", "Properties": {}},
    "MyDX": {"Type": "AWS::DirectConnect::Connection", "Properties": {"Bandwidth": "1Gbps", "Location": "CHT51"}},
    "MyRepo": {"Type": "AWS::ECR::Repository", "Properties": {}},
    "MyAirflow": {"Type": "AWS::MWAA::Environment", "Properties": {"EnvironmentClass": "mw1.small"}},
    "MyCA": {"Type": "AWS::ACMPCA::CertificateAuthority", "Properties": {}}
  }
}`

func TestLoadCloudFormationMapsSageMakerTransferDirectConnectECRMWAAAndACMPCA(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithSageMakerTransferDirectConnectECRMWAAAndACMPCA), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 6 {
		t.Fatalf("len(infra.Resources) = %d, want 6", len(infra.Resources))
	}

	got := map[string]model.Resource{}
	for _, r := range infra.Resources {
		got[r.Name] = r
	}
	wantType := map[string]string{
		"MyNotebook": "sagemaker_notebook",
		"MyServer":   "transfer_server",
		"MyDX":       "direct_connect_connection",
		"MyRepo":     "ecr_repository",
		"MyAirflow":  "mwaa_environment",
		"MyCA":       "acm_pca_general_purpose",
	}
	for name, want := range wantType {
		if got[name].Type != want {
			t.Errorf("resource %q Type = %q, want %q", name, got[name].Type, want)
		}
	}
	if got["MyDX"].DirectConnectLocation != "CHT51" {
		t.Errorf("MyDX DirectConnectLocation = %q, want CHT51", got["MyDX"].DirectConnectLocation)
	}
	if got["MyNotebook"].InstanceType != "ml.t3.medium" {
		t.Errorf("MyNotebook InstanceType = %q, want ml.t3.medium", got["MyNotebook"].InstanceType)
	}
}

// TestLoadCloudFormationMapsAppRunnerAndECRPublic mirrors the Terraform
// equivalent for CloudFormation.
const sampleCFNWithAppRunnerAndECRPublic = `{
  "Resources": {
    "MyService": {"Type": "AWS::AppRunner::Service", "Properties": {}},
    "MyPublicRepo": {"Type": "AWS::ECR::PublicRepository", "Properties": {}}
  }
}`

func TestLoadCloudFormationMapsAppRunnerAndECRPublic(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithAppRunnerAndECRPublic), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}

	got := map[string]string{}
	for _, r := range infra.Resources {
		got[r.Name] = r.Type
	}
	if got["MyService"] != "apprunner_service" {
		t.Errorf("MyService Type = %q, want apprunner_service", got["MyService"])
	}
	if got["MyPublicRepo"] != "ecr_public_repository" {
		t.Errorf("MyPublicRepo Type = %q, want ecr_public_repository", got["MyPublicRepo"])
	}
}

// TestLoadCloudFormationMapsFSxOpenZFSAndONTAP mirrors the Terraform
// equivalent for CloudFormation.
const sampleCFNWithFSxOpenZFSAndONTAP = `{
  "Resources": {
    "MyZfsFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "OpenZFS"}},
    "MyOntapFS2": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "ONTAP"}}
  }
}`

func TestLoadCloudFormationMapsFSxOpenZFSAndONTAP(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithFSxOpenZFSAndONTAP), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}

	got := map[string]string{}
	for _, r := range infra.Resources {
		got[r.Name] = r.Type
	}
	if got["MyZfsFS"] != "fsx_openzfs_file_system" {
		t.Errorf("MyZfsFS Type = %q, want fsx_openzfs_file_system", got["MyZfsFS"])
	}
	if got["MyOntapFS2"] != "fsx_ontap_file_system" {
		t.Errorf("MyOntapFS2 Type = %q, want fsx_ontap_file_system", got["MyOntapFS2"])
	}
}

const sampleCFNWithSSMAdvancedParameterAndTimestreamInfluxDB = `{
  "Resources": {
    "MyAdvancedParam": {"Type": "AWS::SSM::Parameter", "Properties": {"Tier": "Advanced", "Type": "String", "Value": "x"}},
    "MyStandardParam": {"Type": "AWS::SSM::Parameter", "Properties": {"Type": "String", "Value": "x"}},
    "MyInflux": {"Type": "AWS::Timestream::InfluxDBInstance", "Properties": {"DbInstanceType": "db.influx.medium"}}
  }
}`

func TestLoadCloudFormationMapsSSMAdvancedParameterAndTimestreamInfluxDB(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithSSMAdvancedParameterAndTimestreamInfluxDB), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2 (standard-tier SSM parameter is unpriced)", len(infra.Resources))
	}

	gotType := map[string]string{}
	gotInstanceType := map[string]string{}
	for _, r := range infra.Resources {
		gotType[r.Name] = r.Type
		gotInstanceType[r.Name] = r.InstanceType
	}
	if gotType["MyAdvancedParam"] != "ssm_parameter_advanced" {
		t.Errorf("MyAdvancedParam Type = %q, want ssm_parameter_advanced", gotType["MyAdvancedParam"])
	}
	if _, ok := gotType["MyStandardParam"]; ok {
		t.Errorf("standard-tier SSM parameter should not be mapped, got %+v", gotType["MyStandardParam"])
	}
	if gotType["MyInflux"] != "timestream_influxdb_instance" {
		t.Errorf("MyInflux Type = %q, want timestream_influxdb_instance", gotType["MyInflux"])
	}
	if gotInstanceType["MyInflux"] != "db.influx.medium" {
		t.Errorf("MyInflux InstanceType = %q, want db.influx.medium", gotInstanceType["MyInflux"])
	}
}

const sampleCFNWithEMRCluster = `{
  "Resources": {
    "MyCluster": {"Type": "AWS::EMR::Cluster", "Properties": {
      "Instances": {
        "MasterInstanceGroup": {"InstanceType": "m5.xlarge"},
        "CoreInstanceGroup": {"InstanceType": "r5.2xlarge", "InstanceCount": 4}
      }
    }},
    "MasterOnly": {"Type": "AWS::EMR::Cluster", "Properties": {
      "Instances": {"MasterInstanceGroup": {"InstanceType": "m5.xlarge"}}
    }}
  }
}`

func TestLoadCloudFormationMapsEMRCluster(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithEMRCluster), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}

	byName := map[string]struct {
		Type                 string
		InstanceType         string
		EMRCoreInstanceType  string
		EMRCoreInstanceCount int
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type                 string
			InstanceType         string
			EMRCoreInstanceType  string
			EMRCoreInstanceCount int
		}{r.Type, r.InstanceType, r.EMRCoreInstanceType, r.EMRCoreInstanceCount}
	}
	if byName["MyCluster"].Type != "emr_cluster" {
		t.Errorf("MyCluster Type = %q, want emr_cluster", byName["MyCluster"].Type)
	}
	if byName["MyCluster"].InstanceType != "m5.xlarge" {
		t.Errorf("MyCluster InstanceType = %q, want m5.xlarge", byName["MyCluster"].InstanceType)
	}
	if byName["MyCluster"].EMRCoreInstanceType != "r5.2xlarge" {
		t.Errorf("MyCluster EMRCoreInstanceType = %q, want r5.2xlarge", byName["MyCluster"].EMRCoreInstanceType)
	}
	if byName["MyCluster"].EMRCoreInstanceCount != 4 {
		t.Errorf("MyCluster EMRCoreInstanceCount = %d, want 4", byName["MyCluster"].EMRCoreInstanceCount)
	}
	if byName["MasterOnly"].EMRCoreInstanceType != "" {
		t.Errorf("MasterOnly EMRCoreInstanceType = %q, want empty (no CoreInstanceGroup)", byName["MasterOnly"].EMRCoreInstanceType)
	}
}

const sampleCFNWithKendraIndexEdition = `{
  "Resources": {
    "MyDevIndex": {"Type": "AWS::Kendra::Index", "Properties": {"Edition": "DEVELOPER_EDITION"}},
    "MyEntIndex": {"Type": "AWS::Kendra::Index", "Properties": {"Edition": "ENTERPRISE_EDITION"}},
    "MyUnsetIndex": {"Type": "AWS::Kendra::Index", "Properties": {}}
  }
}`

func TestLoadCloudFormationMapsKendraIndexEdition(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithKendraIndexEdition), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3", len(infra.Resources))
	}

	gotType := map[string]string{}
	gotInstanceType := map[string]string{}
	for _, r := range infra.Resources {
		gotType[r.Name] = r.Type
		gotInstanceType[r.Name] = r.InstanceType
	}
	for _, r := range []struct{ name, edition string }{
		{"MyDevIndex", "developer"},
		{"MyEntIndex", "enterprise"},
		{"MyUnsetIndex", "enterprise"},
	} {
		if gotType[r.name] != "kendra_index" {
			t.Errorf("%s Type = %q, want kendra_index", r.name, gotType[r.name])
		}
		if gotInstanceType[r.name] != r.edition {
			t.Errorf("%s InstanceType = %q, want %q", r.name, gotInstanceType[r.name], r.edition)
		}
	}
}

const sampleCFNWithMemoryDBGameLiftMSKConnectAndDocDBElastic = `{
  "Resources": {
    "MyRedis": {"Type": "AWS::MemoryDB::Cluster", "Properties": {"NodeType": "db.r6g.large"}},
    "MyValkey": {"Type": "AWS::MemoryDB::Cluster", "Properties": {"NodeType": "db.r6g.large", "Engine": "valkey"}},
    "MyFleet": {"Type": "AWS::GameLift::Fleet", "Properties": {"EC2InstanceType": "c5.large"}},
    "MyConnector": {"Type": "AWS::KafkaConnect::Connector", "Properties": {
      "Capacity": {"ProvisionedCapacity": {"McuCount": 2, "WorkerCount": 3}}
    }},
    "MyAutoscaled": {"Type": "AWS::KafkaConnect::Connector", "Properties": {
      "Capacity": {"AutoScaling": {"McuCount": 1}}
    }},
    "MyDocDB": {"Type": "AWS::DocDBElastic::Cluster", "Properties": {"ShardCapacity": 4, "ShardCount": 2}},
    "MyCollection": {"Type": "AWS::OpenSearchServerless::Collection", "Properties": {}}
  }
}`

func TestLoadCloudFormationMapsMemoryDBGameLiftMSKConnectAndDocDBElastic(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithMemoryDBGameLiftMSKConnectAndDocDBElastic), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 6 {
		t.Fatalf("len(infra.Resources) = %d, want 6 (autoscaling-capacity connector is unmapped)", len(infra.Resources))
	}

	byName := map[string]struct {
		Type         string
		InstanceType string
		Count        int
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type         string
			InstanceType string
			Count        int
		}{r.Type, r.InstanceType, r.Count}
	}
	if byName["MyRedis"].Type != "memorydb_cluster" || byName["MyRedis"].InstanceType != "db.r6g.large_redis" {
		t.Errorf("MyRedis = %+v, want Type=memorydb_cluster InstanceType=db.r6g.large_redis", byName["MyRedis"])
	}
	if byName["MyValkey"].InstanceType != "db.r6g.large_valkey" {
		t.Errorf("MyValkey InstanceType = %q, want db.r6g.large_valkey", byName["MyValkey"].InstanceType)
	}
	if byName["MyFleet"].Type != "gamelift_fleet" || byName["MyFleet"].InstanceType != "c5.large" {
		t.Errorf("MyFleet = %+v, want Type=gamelift_fleet InstanceType=c5.large", byName["MyFleet"])
	}
	if byName["MyConnector"].Type != "mskconnect_connector" || byName["MyConnector"].Count != 6 {
		t.Errorf("MyConnector = %+v, want Type=mskconnect_connector Count=6", byName["MyConnector"])
	}
	if _, ok := byName["MyAutoscaled"]; ok {
		t.Errorf("autoscaling-capacity connector should not be mapped, got %+v", byName["MyAutoscaled"])
	}
	if byName["MyDocDB"].Type != "docdb_elastic_cluster" || byName["MyDocDB"].Count != 8 {
		t.Errorf("MyDocDB = %+v, want Type=docdb_elastic_cluster Count=8", byName["MyDocDB"])
	}
	if byName["MyCollection"].Type != "opensearchserverless_collection" {
		t.Errorf("MyCollection Type = %q, want opensearchserverless_collection", byName["MyCollection"].Type)
	}
}

const sampleCFNWithDMSCapacityReservationCodePipelineAndRedshiftServerless = `{
  "Resources": {
    "MyDMS": {"Type": "AWS::DMS::ReplicationInstance", "Properties": {"ReplicationInstanceClass": "dms.t3.medium"}},
    "MyReservation": {"Type": "AWS::EC2::CapacityReservation", "Properties": {"InstanceType": "m5.xlarge", "InstanceCount": 3}},
    "MyPipeline": {"Type": "AWS::CodePipeline::Pipeline", "Properties": {}},
    "MyWorkgroup": {"Type": "AWS::RedshiftServerless::Workgroup", "Properties": {"BaseCapacity": 32}},
    "MyWorkgroupDefault": {"Type": "AWS::RedshiftServerless::Workgroup", "Properties": {}}
  }
}`

func TestLoadCloudFormationMapsDMSCapacityReservationCodePipelineAndRedshiftServerless(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithDMSCapacityReservationCodePipelineAndRedshiftServerless), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 5 {
		t.Fatalf("len(infra.Resources) = %d, want 5", len(infra.Resources))
	}

	byName := map[string]struct {
		Type         string
		InstanceType string
		Count        int
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type         string
			InstanceType string
			Count        int
		}{r.Type, r.InstanceType, r.Count}
	}
	if byName["MyDMS"].Type != "dms_replication_instance" || byName["MyDMS"].InstanceType != "dms.t3.medium" {
		t.Errorf("MyDMS = %+v, want Type=dms_replication_instance InstanceType=dms.t3.medium", byName["MyDMS"])
	}
	if byName["MyReservation"].Type != "ec2_capacity_reservation" || byName["MyReservation"].InstanceType != "m5.xlarge" || byName["MyReservation"].Count != 3 {
		t.Errorf("MyReservation = %+v, want Type=ec2_capacity_reservation InstanceType=m5.xlarge Count=3", byName["MyReservation"])
	}
	if byName["MyPipeline"].Type != "codepipeline" {
		t.Errorf("MyPipeline Type = %q, want codepipeline", byName["MyPipeline"].Type)
	}
	if byName["MyWorkgroup"].Type != "redshiftserverless_workgroup" || byName["MyWorkgroup"].Count != 32 {
		t.Errorf("MyWorkgroup = %+v, want Type=redshiftserverless_workgroup Count=32", byName["MyWorkgroup"])
	}
	if byName["MyWorkgroupDefault"].Count != 128 {
		t.Errorf("MyWorkgroupDefault Count = %d, want 128 (AWS default when BaseCapacity unset)", byName["MyWorkgroupDefault"].Count)
	}
}

const sampleCFNWithOSISPipeline = `{
  "Resources": {
    "MyPipeline": {"Type": "AWS::OSIS::Pipeline", "Properties": {"MinUnits": 2}}
  }
}`

func TestLoadCloudFormationMapsOSISPipeline(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithOSISPipeline), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "osis_pipeline" || infra.Resources[0].Count != 2 {
		t.Errorf("MyPipeline = %+v, want Type=osis_pipeline Count=2", infra.Resources[0])
	}
}

const sampleCFNWithAppStreamFleet = `{
  "Resources": {
    "MyFleet": {"Type": "AWS::AppStream::Fleet", "Properties": {
      "InstanceType": "stream.standard.large",
      "ComputeCapacity": {"DesiredInstances": 5}
    }}
  }
}`

func TestLoadCloudFormationMapsAppStreamFleet(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithAppStreamFleet), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "appstream_fleet" || r.InstanceType != "stream.standard.large" || r.Count != 5 {
		t.Errorf("MyFleet = %+v, want Type=appstream_fleet InstanceType=stream.standard.large Count=5", r)
	}
}

const sampleCFNWithStorageGatewayFSxSMBOnly = `{
  "Resources": {
    "MyFSxGW": {"Type": "AWS::StorageGateway::Gateway", "Properties": {"GatewayType": "FILE_FSX_SMB"}},
    "MyS3GW": {"Type": "AWS::StorageGateway::Gateway", "Properties": {"GatewayType": "FILE_S3"}}
  }
}`

func TestLoadCloudFormationMapsStorageGatewayFSxSMBOnly(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithStorageGatewayFSxSMBOnly), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1 (FILE_S3 gateway has no fixed fee, unmapped)", len(infra.Resources))
	}
	if infra.Resources[0].Name != "MyFSxGW" || infra.Resources[0].Type != "storagegateway_fsx_smb" {
		t.Errorf("resource = %+v, want MyFSxGW/storagegateway_fsx_smb", infra.Resources[0])
	}
}

const sampleCFNWithEC2DedicatedHostFamilyOnly = `{
  "Resources": {
    "MyFamilyHost": {"Type": "AWS::EC2::Host", "Properties": {"InstanceFamily": "m5"}},
    "MySizedHost": {"Type": "AWS::EC2::Host", "Properties": {"InstanceType": "m5.2xlarge"}}
  }
}`

// TestLoadCloudFormationMapsEC2DedicatedHostFamilyOnly confirms both an
// InstanceFamily-declared host and an InstanceType-declared host (e.g.
// "m5.2xlarge") price against the same real per-family rate — a Dedicated
// Host is billed by whole host/family regardless of which property named it.
func TestLoadCloudFormationMapsEC2DedicatedHostFamilyOnly(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithEC2DedicatedHostFamilyOnly), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if r := byName["MyFamilyHost"]; r.Type != "ec2_dedicated_host" || r.InstanceType != "m5" {
		t.Errorf("MyFamilyHost = %+v, want ec2_dedicated_host/m5", r)
	}
	if r := byName["MySizedHost"]; r.Type != "ec2_dedicated_host" || r.InstanceType != "m5" {
		t.Errorf("MySizedHost = %+v, want ec2_dedicated_host/m5 (family derived from InstanceType)", r)
	}
}

const sampleCFNWithNeptuneAnalyticsGraph = `{
  "Resources": {
    "MyGraph": {"Type": "AWS::NeptuneGraph::Graph", "Properties": {"ProvisionedMemory": 128}},
    "MyGraphDefault": {"Type": "AWS::NeptuneGraph::Graph", "Properties": {}}
  }
}`

func TestLoadCloudFormationMapsNeptuneAnalyticsGraph(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithNeptuneAnalyticsGraph), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}
	byName := map[string]struct {
		Type  string
		Count int
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type  string
			Count int
		}{r.Type, r.Count}
	}
	if byName["MyGraph"].Type != "neptune_analytics_graph" || byName["MyGraph"].Count != 128 {
		t.Errorf("MyGraph = %+v, want Type=neptune_analytics_graph Count=128", byName["MyGraph"])
	}
	if byName["MyGraphDefault"].Count != 16 {
		t.Errorf("MyGraphDefault Count = %d, want 16 (AWS minimum when ProvisionedMemory unset)", byName["MyGraphDefault"].Count)
	}
}

const sampleCFNWithMSKServerlessAndQBusinessIndex = `{
  "Resources": {
    "MyCluster": {"Type": "AWS::MSK::ServerlessCluster", "Properties": {}},
    "MyIndex": {"Type": "AWS::QBusiness::Index", "Properties": {"Type": "ENTERPRISE", "CapacityConfiguration": {"Units": 3}}},
    "MyIndexDefault": {"Type": "AWS::QBusiness::Index", "Properties": {}}
  }
}`

func TestLoadCloudFormationMapsMSKServerlessAndQBusinessIndex(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithMSKServerlessAndQBusinessIndex), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3", len(infra.Resources))
	}
	byName := map[string]struct {
		Type         string
		InstanceType string
		Count        int
	}{}
	for _, r := range infra.Resources {
		byName[r.Name] = struct {
			Type         string
			InstanceType string
			Count        int
		}{r.Type, r.InstanceType, r.Count}
	}
	if byName["MyCluster"].Type != "msk_serverless_cluster" {
		t.Errorf("MyCluster Type = %q, want msk_serverless_cluster", byName["MyCluster"].Type)
	}
	if byName["MyIndex"].Type != "qbusiness_index" || byName["MyIndex"].InstanceType != "enterprise" || byName["MyIndex"].Count != 3 {
		t.Errorf("MyIndex = %+v, want Type=qbusiness_index InstanceType=enterprise Count=3", byName["MyIndex"])
	}
	if byName["MyIndexDefault"].InstanceType != "starter" || byName["MyIndexDefault"].Count != 1 {
		t.Errorf("MyIndexDefault = %+v, want InstanceType=starter Count=1", byName["MyIndexDefault"])
	}
}

const sampleCFNWithClientVPNEndpoint = `{
  "Resources": {
    "MyVPN": {"Type": "AWS::EC2::ClientVpnEndpoint", "Properties": {}}
  }
}`

func TestLoadCloudFormationMapsClientVPNEndpoint(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithClientVPNEndpoint), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "ec2_client_vpn_endpoint" {
		t.Errorf("MyVPN Type = %q, want ec2_client_vpn_endpoint", infra.Resources[0].Type)
	}
}

// sampleCFNWithDynamoDB is a regression fixture for a real gap: CFN's
// AWS::DynamoDB::Table/::GlobalTable cases previously returned a bare
// Type/Name, reading none of BillingMode/ProvisionedThroughput/GSI/
// TableClass/Replicas at all — silently pricing every CFN-declared
// provisioned DynamoDB table at $0 even though the README already claimed
// RCU/WCU support (which only ever worked for Terraform input).
const sampleCFNWithDynamoDB = `{
  "Resources": {
    "MyTable": {"Type": "AWS::DynamoDB::Table", "Properties": {
      "BillingMode": "PROVISIONED",
      "ProvisionedThroughput": {"ReadCapacityUnits": 10, "WriteCapacityUnits": 5},
      "TableClass": "STANDARD_INFREQUENT_ACCESS",
      "GlobalSecondaryIndexes": [
        {"IndexName": "gsi1", "ProvisionedThroughput": {"ReadCapacityUnits": 10, "WriteCapacityUnits": 5}},
        {"IndexName": "gsi2", "ProvisionedThroughput": {"ReadCapacityUnits": 8, "WriteCapacityUnits": 4}}
      ]
    }},
    "MyGlobalTable": {"Type": "AWS::DynamoDB::GlobalTable", "Properties": {
      "BillingMode": "PROVISIONED",
      "WriteProvisionedThroughputSettings": {"WriteCapacityAutoScalingSettings": {"MinCapacity": 5, "MaxCapacity": 50}},
      "Replicas": [
        {"Region": "us-east-1", "ReadProvisionedThroughputSettings": {"ReadCapacityUnits": 10}},
        {"Region": "us-east-2"},
        {"Region": "us-west-2"}
      ]
    }}
  }
}`

func TestLoadCloudFormationMapsDynamoDBTableAndGlobalTable(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithDynamoDB), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	table, ok := byName["MyTable"]
	if !ok {
		t.Fatal("expected a MyTable resource")
	}
	if table.Type != "dynamodb_table" {
		t.Errorf("MyTable Type = %q, want dynamodb_table", table.Type)
	}
	if table.DynamoMode != "provisioned" {
		t.Errorf("DynamoMode = %q, want provisioned", table.DynamoMode)
	}
	if table.DynamoRCU != 10 || table.DynamoWCU != 5 {
		t.Errorf("DynamoRCU/WCU = %d/%d, want 10/5 (from ProvisionedThroughput)", table.DynamoRCU, table.DynamoWCU)
	}
	if table.TableClass != "STANDARD_INFREQUENT_ACCESS" {
		t.Errorf("TableClass = %q, want STANDARD_INFREQUENT_ACCESS", table.TableClass)
	}
	if table.DynamoGSIRCU != 18 || table.DynamoGSIWCU != 9 {
		t.Errorf("DynamoGSIRCU/WCU = %d/%d, want 18/9 (10+8, 5+4 summed across both GSIs)", table.DynamoGSIRCU, table.DynamoGSIWCU)
	}

	globalTable, ok := byName["MyGlobalTable"]
	if !ok {
		t.Fatal("expected a MyGlobalTable resource")
	}
	if globalTable.Type != "dynamodb_table" {
		t.Errorf("MyGlobalTable Type = %q, want dynamodb_table", globalTable.Type)
	}
	if globalTable.DynamoWCU != 5 {
		t.Errorf("DynamoWCU = %d, want 5 (from WriteProvisionedThroughputSettings.WriteCapacityAutoScalingSettings.MinCapacity)", globalTable.DynamoWCU)
	}
	if globalTable.DynamoRCU != 10 {
		t.Errorf("DynamoRCU = %d, want 10 (from the first Replicas entry's ReadProvisionedThroughputSettings.ReadCapacityUnits)", globalTable.DynamoRCU)
	}
	// 3 Replicas entries including the origin region -- only 2 extra
	// regions actually bill replicated write capacity.
	if globalTable.DynamoReplicaCount != 2 {
		t.Errorf("DynamoReplicaCount = %d, want 2 (3 Replicas entries minus the origin region)", globalTable.DynamoReplicaCount)
	}
}

const sampleCFNWithVerifiedAccessAndLattice = `{
  "Resources": {
    "MyHTTPEndpoint": {"Type": "AWS::EC2::VerifiedAccessEndpoint", "Properties": {
      "EndpointType": "load-balancer"
    }},
    "MyLatticeService": {"Type": "AWS::VpcLattice::Service", "Properties": {
      "Name": "example"
    }}
  }
}`

func TestLoadCloudFormationMapsVerifiedAccessEndpointAndVpcLatticeService(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithVerifiedAccessAndLattice), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	if got := byName["MyHTTPEndpoint"].Type; got != "verifiedaccess_endpoint" {
		t.Errorf("MyHTTPEndpoint Type = %q, want verifiedaccess_endpoint", got)
	}
	if got := byName["MyLatticeService"].Type; got != "vpclattice_service" {
		t.Errorf("MyLatticeService Type = %q, want vpclattice_service", got)
	}
}

const sampleCFNWithPrometheusScraper = `{
  "Resources": {
    "MyScraper": {"Type": "AWS::APS::Scraper", "Properties": {
      "Destination": {"AmpConfiguration": {"WorkspaceArn": "arn:aws:aps:us-east-1:111122223333:workspace/ws-example"}}
    }}
  }
}`

func TestLoadCloudFormationMapsPrometheusScraper(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithPrometheusScraper), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if got := infra.Resources[0].Type; got != "prometheus_scraper" {
		t.Errorf("MyScraper Type = %q, want prometheus_scraper", got)
	}
}

const sampleCFNWithDataSyncTask = `{
  "Resources": {
    "MyTask": {"Type": "AWS::DataSync::Task", "Properties": {
      "SourceLocationArn": "arn:aws:datasync:us-east-1:111122223333:location/loc-1",
      "DestinationLocationArn": "arn:aws:datasync:us-east-1:111122223333:location/loc-2"
    }}
  }
}`

func TestLoadCloudFormationMapsDataSyncTask(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithDataSyncTask), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "datasync_task" {
		t.Errorf("MyTask Type = %q, want datasync_task", r.Type)
	}
	if r.DataSyncTaskMode != "" {
		t.Errorf("DataSyncTaskMode = %q, want empty (CFN has no TaskMode property, always Basic)", r.DataSyncTaskMode)
	}
}

const sampleCFNWithAPIGatewayRESTAndHTTP = `{
  "Resources": {
    "MyRestApi": {"Type": "AWS::ApiGateway::RestApi", "Properties": {"Name": "production-rest-api"}},
    "MyHttpApi": {"Type": "AWS::ApiGatewayV2::Api", "Properties": {"Name": "production-http-api", "ProtocolType": "HTTP"}}
  }
}`

func TestLoadCloudFormationMapsAPIGatewayRESTAndHTTPTypes(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithAPIGatewayRESTAndHTTP), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	rest := byName["MyRestApi"]
	if rest.Type != "api_gateway" || rest.APIGatewayType != "REST" || rest.APIGatewayName != "production-rest-api" {
		t.Errorf("MyRestApi = %+v, want Type=api_gateway APIGatewayType=REST APIGatewayName=production-rest-api", rest)
	}
	http := byName["MyHttpApi"]
	if http.Type != "api_gateway" || http.APIGatewayType != "HTTP" || http.APIGatewayName != "" {
		t.Errorf("MyHttpApi = %+v, want Type=api_gateway APIGatewayType=HTTP APIGatewayName empty", http)
	}
}

const sampleCFNWithKinesisVideoStream = `{
  "Resources": {
    "MyStream": {"Type": "AWS::KinesisVideo::Stream", "Properties": {
      "Name": "prod-cams",
      "DataRetentionInHours": 24
    }}
  }
}`

func TestLoadCloudFormationMapsKinesisVideoStream(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithKinesisVideoStream), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "kinesis_video_stream" || r.KinesisVideoStreamName != "prod-cams" || r.KinesisVideoRetentionHours != 24 {
		t.Errorf("MyStream = %+v, want Type=kinesis_video_stream KinesisVideoStreamName=prod-cams KinesisVideoRetentionHours=24", r)
	}
}

const sampleCFNWithAuroraDSQLCluster = `{
  "Resources": {
    "MyCluster": {"Type": "AWS::DSQL::Cluster", "Properties": {"DeletionProtectionEnabled": true}}
  }
}`

func TestLoadCloudFormationMapsAuroraDSQLCluster(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithAuroraDSQLCluster), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if got := infra.Resources[0].Type; got != "aurora_dsql_cluster" {
		t.Errorf("MyCluster Type = %q, want aurora_dsql_cluster", got)
	}
}

const sampleCFNWithKinesisFirehoseSources = `{
  "Resources": {
    "DirectPut": {"Type": "AWS::KinesisFirehose::DeliveryStream", "Properties": {
      "DeliveryStreamName": "direct-put-stream"
    }},
    "KdsSourced": {"Type": "AWS::KinesisFirehose::DeliveryStream", "Properties": {
      "DeliveryStreamName": "kds-stream",
      "KinesisStreamSourceConfiguration": {
        "KinesisStreamARN": "arn:aws:kinesis:us-east-1:111122223333:stream/source",
        "RoleARN": "arn:aws:iam::111122223333:role/firehose"
      }
    }}
  }
}`

func TestLoadCloudFormationMapsKinesisFirehoseSourceType(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithKinesisFirehoseSources), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	direct := byName["DirectPut"]
	if direct.KinesisFirehoseSourceType != "" || direct.KinesisFirehoseStreamName != "direct-put-stream" {
		t.Errorf("DirectPut = %+v, want KinesisFirehoseSourceType=\"\" KinesisFirehoseStreamName=direct-put-stream", direct)
	}
	kds := byName["KdsSourced"]
	if kds.KinesisFirehoseSourceType != "KDS" {
		t.Errorf("KdsSourced KinesisFirehoseSourceType = %q, want KDS", kds.KinesisFirehoseSourceType)
	}
}

const sampleCFNWithSQSQueue = `{
  "Resources": {
    "MyQueue": {"Type": "AWS::SQS::Queue", "Properties": {"QueueName": "jobs-queue"}}
  }
}`

func TestLoadCloudFormationMapsSQSQueueName(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithSQSQueue), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "sqs" || r.SQSQueueName != "jobs-queue" {
		t.Errorf("MyQueue = %+v, want Type=sqs SQSQueueName=jobs-queue", r)
	}
}

const sampleCFNWithEKSNodeGroup = `{
  "Resources": {
    "MyNodeGroup": {"Type": "AWS::EKS::Nodegroup", "Properties": {
      "InstanceTypes": ["m5.large"],
      "ScalingConfig": {"DesiredSize": 3, "MinSize": 1, "MaxSize": 5}
    }}
  }
}`

func TestLoadCloudFormationMapsEKSNodeGroup(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithEKSNodeGroup), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "ec2" || r.InstanceType != "m5.large" || r.Count != 3 {
		t.Errorf("MyNodeGroup = %+v, want Type=ec2 InstanceType=m5.large Count=3", r)
	}
}

// TestLoadCloudFormationResolvesASGLaunchTemplate is a regression test for
// the ASG/launch-template cross-reference this parser previously had no
// join for at all (see cfnCrossRefIndex's doc comment in
// cloudformation.go): AWS::AutoScaling::AutoScalingGroup referencing an
// AWS::EC2::LaunchTemplate via LaunchTemplateId's Ref should resolve to
// that template's InstanceType.
const sampleCFNWithASGLaunchTemplate = `{
  "Resources": {
    "MyLaunchTemplate": {
      "Type": "AWS::EC2::LaunchTemplate",
      "Properties": {"LaunchTemplateData": {"InstanceType": "m5.large"}}
    },
    "MyASG": {
      "Type": "AWS::AutoScaling::AutoScalingGroup",
      "Properties": {
        "LaunchTemplate": {"LaunchTemplateId": {"Ref": "MyLaunchTemplate"}, "Version": "1"},
        "DesiredCapacity": "3",
        "MinSize": "1",
        "MaxSize": "5"
      }
    }
  }
}`

func TestLoadCloudFormationResolvesASGLaunchTemplate(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithASGLaunchTemplate), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]int{}
	for i, r := range infra.Resources {
		byName[r.Name] = i
	}
	asg := infra.Resources[byName["MyASG"]]
	if asg.Type != "ec2" || asg.InstanceType != "m5.large" || asg.Count != 3 {
		t.Errorf("MyASG = %+v, want Type=ec2 InstanceType=m5.large Count=3", asg)
	}
}

// TestLoadCloudFormationResolvesASGLaunchConfiguration covers the older
// LaunchConfigurationName join, and confirms an ASG with an unresolvable
// reference (pointing at a name that isn't a Ref to any declared resource)
// stays visible, unpriced ("autoscaling_group_unresolved"), rather than
// vanishing from the report.
const sampleCFNWithASGLaunchConfigAndUnresolved = `{
  "Resources": {
    "MyLaunchConfig": {
      "Type": "AWS::AutoScaling::LaunchConfiguration",
      "Properties": {"InstanceType": "t3.medium"}
    },
    "MyASG": {
      "Type": "AWS::AutoScaling::AutoScalingGroup",
      "Properties": {
        "LaunchConfigurationName": {"Ref": "MyLaunchConfig"},
        "MinSize": "2",
        "MaxSize": "4"
      }
    },
    "OrphanASG": {
      "Type": "AWS::AutoScaling::AutoScalingGroup",
      "Properties": {"LaunchConfigurationName": "hand-authored-name", "MinSize": "1", "MaxSize": "2"}
    }
  }
}`

func TestLoadCloudFormationResolvesASGLaunchConfiguration(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithASGLaunchConfigAndUnresolved), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]int{}
	for i, r := range infra.Resources {
		byName[r.Name] = i
	}
	asg := infra.Resources[byName["MyASG"]]
	if asg.Type != "ec2" || asg.InstanceType != "t3.medium" || asg.AutoScalingMin != 2 || asg.AutoScalingMax != 4 {
		t.Errorf("MyASG = %+v, want Type=ec2 InstanceType=t3.medium AutoScalingMin=2 AutoScalingMax=4", asg)
	}
	orphan := infra.Resources[byName["OrphanASG"]]
	if orphan.Type != "autoscaling_group_unresolved" || orphan.InstanceType != "" {
		t.Errorf("OrphanASG = %+v, want Type=autoscaling_group_unresolved, empty InstanceType", orphan)
	}
}

// TestLoadCloudFormationResolvesSageMakerEndpoint covers the
// Endpoint/EndpointConfig cross-reference.
const sampleCFNWithSageMakerEndpoint = `{
  "Resources": {
    "MyEndpointConfig": {
      "Type": "AWS::SageMaker::EndpointConfig",
      "Properties": {"ProductionVariants": [{"InstanceType": "ml.m5.xlarge", "InitialInstanceCount": 2, "VariantName": "AllTraffic"}]}
    },
    "MyEndpoint": {
      "Type": "AWS::SageMaker::Endpoint",
      "Properties": {"EndpointConfigName": {"Ref": "MyEndpointConfig"}}
    }
  }
}`

func TestLoadCloudFormationResolvesSageMakerEndpoint(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithSageMakerEndpoint), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]int{}
	for i, r := range infra.Resources {
		byName[r.Name] = i
	}
	endpoint := infra.Resources[byName["MyEndpoint"]]
	if endpoint.Type != "sagemaker_endpoint" || endpoint.InstanceType != "ml.m5.xlarge" || endpoint.Count != 2 {
		t.Errorf("MyEndpoint = %+v, want Type=sagemaker_endpoint InstanceType=ml.m5.xlarge Count=2 (InitialInstanceCount, AWS bills every instance)", endpoint)
	}
}

// TestLoadCloudFormationMapsEKSFargateProfile is the CloudFormation
// counterpart to TestLoadTerraformStateMapsEKSFargateProfile.
const sampleCFNWithEKSFargateProfile = `{
  "Resources": {
    "MyFargateProfile": {"Type": "AWS::EKS::FargateProfile", "Properties": {"ClusterName": "demo"}}
  }
}`

func TestLoadCloudFormationMapsEKSFargateProfile(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithEKSFargateProfile), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "eks_fargate_profile" {
		t.Errorf("MyFargateProfile Type = %q, want eks_fargate_profile", infra.Resources[0].Type)
	}
}

// TestLoadCloudFormationMapsRound7FlatFeeAndCloudSearchTypes covers the
// same batch as TestLoadTerraformStateMapsRound7FlatFeeAndCloudSearchTypes
// for CloudFormation — kms_key/route53_zone/route53_health_check already
// had a case but no test coverage at all; cloudsearch_domain and
// kinesis_stream's ShardCount/StreamModeDetails are new. workmail_user and
// shield_subscription have no CloudFormation equivalent (confirmed absent
// from AWS's own CFN resource-provider registries) so aren't covered here.
const sampleCFNWithRound7Types = `{
  "Resources": {
    "MyKey": {"Type": "AWS::KMS::Key", "Properties": {}},
    "MyZone": {"Type": "AWS::Route53::HostedZone", "Properties": {"Name": "example.com"}},
    "MyHealthCheck": {"Type": "AWS::Route53::HealthCheck", "Properties": {}},
    "MySearchDomain": {"Type": "AWS::CloudSearch::Domain", "Properties": {
      "ScalingParameters": {"DesiredInstanceType": "search.m3.medium"}
    }},
    "MyProvisionedStream": {"Type": "AWS::Kinesis::Stream", "Properties": {"ShardCount": 5}},
    "MyOnDemandStream": {"Type": "AWS::Kinesis::Stream", "Properties": {
      "StreamModeDetails": {"StreamMode": "ON_DEMAND"}
    }}
  }
}`

func TestLoadCloudFormationMapsRound7FlatFeeAndCloudSearchTypes(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithRound7Types), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 6 {
		t.Fatalf("len(infra.Resources) = %d, want 6", len(infra.Resources))
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	wantType := map[string]string{
		"MyKey": "kms_key", "MyZone": "route53_zone", "MyHealthCheck": "route53_health_check",
		"MySearchDomain": "cloudsearch_domain", "MyProvisionedStream": "kinesis_stream", "MyOnDemandStream": "kinesis_stream",
	}
	for name, want := range wantType {
		if byName[name].Type != want {
			t.Errorf("%s Type = %q, want %q", name, byName[name].Type, want)
		}
	}
	if got := byName["MySearchDomain"].InstanceType; got != "search.m3.medium" {
		t.Errorf("MySearchDomain InstanceType = %q, want search.m3.medium", got)
	}
	if got := byName["MyProvisionedStream"].KinesisStreamShardCount; got != 5 {
		t.Errorf("MyProvisionedStream KinesisStreamShardCount = %d, want 5", got)
	}
	if got := byName["MyOnDemandStream"].KinesisStreamMode; got != "ON_DEMAND" {
		t.Errorf("MyOnDemandStream KinesisStreamMode = %q, want ON_DEMAND", got)
	}
}

// TestLoadCloudFormationMapsGroup1SimpleFixedCapacityTypes is the
// CloudFormation counterpart to
// TestLoadTerraformStateMapsGroup1SimpleFixedCapacityTypes. FinSpace Kx
// Cluster has no CloudFormation equivalent (confirmed: only
// AWS::FinSpace::Environment exists in AWS's own CFN resource
// specification) so isn't covered here.
const sampleCFNWithGroup1Types = `{
  "Resources": {
    "MyReservation": {"Type": "AWS::Athena::CapacityReservation", "Properties": {"TargetDpus": 24}},
    "MyContainerService": {"Type": "AWS::Lightsail::Container", "Properties": {"Power": "micro", "Scale": 2}},
    "MyImageBuilder": {"Type": "AWS::AppStream::ImageBuilder", "Properties": {"InstanceType": "stream.standard.large"}},
    "MyCachedStage": {"Type": "AWS::ApiGateway::Stage", "Properties": {"CacheClusterEnabled": true, "CacheClusterSize": "1.6"}},
    "MyUncachedStage": {"Type": "AWS::ApiGateway::Stage", "Properties": {"CacheClusterEnabled": false}}
  }
}`

func TestLoadCloudFormationMapsGroup1SimpleFixedCapacityTypes(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithGroup1Types), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 5 {
		t.Fatalf("len(infra.Resources) = %d, want 5", len(infra.Resources))
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	wantType := map[string]string{
		"MyReservation": "athena_capacity_reservation", "MyContainerService": "lightsail_container_service",
		"MyImageBuilder": "appstream_image_builder", "MyCachedStage": "api_gateway_stage_cache",
		"MyUncachedStage": "api_gateway_stage_cache",
	}
	for name, want := range wantType {
		if byName[name].Type != want {
			t.Errorf("%s Type = %q, want %q", name, byName[name].Type, want)
		}
	}
	if byName["MyReservation"].Count != 24 {
		t.Errorf("MyReservation Count = %d, want 24", byName["MyReservation"].Count)
	}
	if byName["MyContainerService"].InstanceType != "micro" || byName["MyContainerService"].Count != 2 {
		t.Errorf("MyContainerService = %+v, want InstanceType=micro Count=2", byName["MyContainerService"])
	}
	if byName["MyImageBuilder"].InstanceType != "stream.standard.large" {
		t.Errorf("MyImageBuilder InstanceType = %q, want stream.standard.large", byName["MyImageBuilder"].InstanceType)
	}
	if byName["MyCachedStage"].InstanceType != "1.6" {
		t.Errorf("MyCachedStage InstanceType = %q, want 1.6", byName["MyCachedStage"].InstanceType)
	}
	if byName["MyUncachedStage"].InstanceType != "" {
		t.Errorf("MyUncachedStage InstanceType = %q, want empty", byName["MyUncachedStage"].InstanceType)
	}
}

// TestLoadCloudFormationMapsRDSBackupRetentionAndLambdaMemorySize is a
// regression test for a bug where convertCFNResource read
// InstanceType/SizeGB/VolumeType/MultiAZ for AWS::RDS::DBInstance (and
// EngineMode/MinCapacity for AWS::RDS::DBCluster) but never
// BackupRetentionPeriod, and read nothing at all for AWS::Lambda::Function's
// MemorySize — even though the Terraform parser's aws_db_instance/
// aws_rds_cluster (backup_retention_period) and aws_lambda_function
// (memory_size) cases in parser.go already read the equivalent fields. This
// silently dropped RDS backup-storage cost and always priced --with-usage
// Lambda GB-seconds as if MemorySize were 0 for CFN input.
const sampleCFNWithRDSBackupAndLambdaMemory = `{
  "Resources": {
    "MyDB": {"Type": "AWS::RDS::DBInstance", "Properties": {
      "DBInstanceClass": "db.t3.medium",
      "AllocatedStorage": "100",
      "StorageType": "gp3",
      "MultiAZ": true,
      "BackupRetentionPeriod": 35
    }},
    "MyCluster": {"Type": "AWS::RDS::DBCluster", "Properties": {
      "BackupRetentionPeriod": 14
    }},
    "MyFunction": {"Type": "AWS::Lambda::Function", "Properties": {
      "MemorySize": 512,
      "Architectures": ["arm64"]
    }}
  }
}`

func TestLoadCloudFormationMapsRDSBackupRetentionAndLambdaMemorySize(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithRDSBackupAndLambdaMemory), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3", len(infra.Resources))
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	db := byName["MyDB"]
	if db.Type != "rds" {
		t.Errorf("MyDB Type = %q, want rds", db.Type)
	}
	if db.BackupDays != 35 {
		t.Errorf("MyDB BackupDays = %d, want 35", db.BackupDays)
	}
	// Existing fields on the same struct literal must still be read
	// correctly — this isn't a net-new case, just a missing field on one
	// already covered elsewhere.
	if db.InstanceType != "db.t3.medium" || db.SizeGB != 100 || db.VolumeType != "gp3" || !db.MultiAZ {
		t.Errorf("MyDB = %+v, want InstanceType=db.t3.medium SizeGB=100 VolumeType=gp3 MultiAZ=true", db)
	}

	cluster := byName["MyCluster"]
	if cluster.Type != "rds_cluster" {
		t.Errorf("MyCluster Type = %q, want rds_cluster", cluster.Type)
	}
	if cluster.BackupDays != 14 {
		t.Errorf("MyCluster BackupDays = %d, want 14", cluster.BackupDays)
	}

	fn := byName["MyFunction"]
	if fn.Type != "lambda_function" {
		t.Errorf("MyFunction Type = %q, want lambda_function", fn.Type)
	}
	if fn.LambdaMemoryMB != 512 {
		t.Errorf("MyFunction LambdaMemoryMB = %d, want 512", fn.LambdaMemoryMB)
	}
	if fn.LambdaArchitecture != "arm64" {
		t.Errorf("MyFunction LambdaArchitecture = %q, want arm64", fn.LambdaArchitecture)
	}
}

// sampleCFNAuroraClusterMember is a real CloudFormation shape: an Aurora
// cluster member declared as AWS::RDS::DBInstance with DBClusterIdentifier
// pointing at its cluster (the only real signal distinguishing an Aurora
// member from a standalone RDS instance in CFN — see convertCFNResource's
// AWS::RDS::DBInstance case). AllocatedStorage/MultiAZ/BackupRetentionPeriod
// are deliberately set even though real Aurora templates rarely need them,
// to prove they no longer leak into rds-only pricing surcharges.
const sampleCFNAuroraClusterMember = `{
  "Resources": {
    "MyCluster": {"Type": "AWS::RDS::DBCluster", "Properties": {
      "Engine": "aurora-mysql"
    }},
    "MyClusterInstance": {"Type": "AWS::RDS::DBInstance", "Properties": {
      "DBInstanceClass": "db.r5.large",
      "DBClusterIdentifier": {"Ref": "MyCluster"},
      "AllocatedStorage": "100",
      "MultiAZ": true,
      "BackupRetentionPeriod": 7
    }},
    "MyStandaloneDB": {"Type": "AWS::RDS::DBInstance", "Properties": {
      "DBInstanceClass": "db.t3.medium",
      "AllocatedStorage": "50"
    }}
  }
}`

// TestLoadCloudFormationMapsAuroraClusterMemberToClusterInstanceType is a
// regression test: convertCFNResource used to map every
// AWS::RDS::DBInstance to "rds" regardless of whether it was actually an
// Aurora cluster member (identified by DBClusterIdentifier) — unlike
// Terraform, which has a structurally separate aws_rds_cluster_instance
// resource type for this. Since pkg/cost/prices.go only applies its
// storage/MultiAZ/backup-retention surcharges to "rds"/"rds_cluster" (Aurora
// bills those at the cluster level, not per-instance), a real Aurora member
// with these CFN properties set got spuriously overcharged relative to the
// same infrastructure declared in Terraform.
func TestLoadCloudFormationMapsAuroraClusterMemberToClusterInstanceType(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNAuroraClusterMember), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	member := byName["MyClusterInstance"]
	if member.Type != "rds_cluster_instance" {
		t.Errorf("MyClusterInstance Type = %q, want rds_cluster_instance", member.Type)
	}
	if member.InstanceType != "db.r5.large" {
		t.Errorf("MyClusterInstance InstanceType = %q, want db.r5.large", member.InstanceType)
	}
	if member.SizeGB != 0 || member.MultiAZ != false || member.BackupDays != 0 {
		t.Errorf("MyClusterInstance carried rds-only fields (SizeGB=%d MultiAZ=%v BackupDays=%d), want all zero — rds_cluster_instance doesn't price them", member.SizeGB, member.MultiAZ, member.BackupDays)
	}

	standalone := byName["MyStandaloneDB"]
	if standalone.Type != "rds" {
		t.Errorf("MyStandaloneDB Type = %q, want rds (no DBClusterIdentifier)", standalone.Type)
	}
	if standalone.SizeGB != 50 {
		t.Errorf("MyStandaloneDB SizeGB = %d, want 50", standalone.SizeGB)
	}
}
