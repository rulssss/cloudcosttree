package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Regression coverage matching the same gap found in the Terraform/
// CloudFormation parsers: documented-as-supported AWS service types
// (SQS, SNS) missing a case in convertPulumiResource, silently dropped by
// "default: return nil". Type tokens follow the Pulumi AWS provider's
// standard convention but haven't been checked against a real
// `pulumi stack export` — see convertPulumiResource's doc comment.
const samplePulumiWithUnmappedServiceTypes = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:sqs/queue:Queue::jobs", "type": "aws:sqs/queue:Queue", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:sns/topic:Topic::alerts", "type": "aws:sns/topic:Topic", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:s3/bucket:Bucket::assets", "type": "aws:s3/bucket:Bucket", "custom": true, "inputs": {}}
    ]
  }
}`

// TestLoadPulumiMapsTags is a regression test for a bug where
// convertPulumiResource never read a resource's "tags" input at all, so
// every Pulumi-parsed resource had an empty Tags map regardless of what
// the stack declared — every tag-based policy/governance rule (see
// pkg/policy) false-positived as "missing" for Pulumi input specifically,
// the same gap found in the CloudFormation parser (see
// TestLoadCloudFormationMapsTags). Pulumi's AWS provider represents tags
// as a plain string-keyed object, unlike CloudFormation's "[{Key,Value}]"
// list.
const samplePulumiWithTags = `{
  "deployment": {
    "resources": [
      {
        "urn": "urn:pulumi:stack::proj::aws:s3/bucket:Bucket::tagged",
        "type": "aws:s3/bucket:Bucket",
        "custom": true,
        "inputs": {"tags": {"Environment": "production", "Owner": "platform-team"}}
      },
      {
        "urn": "urn:pulumi:stack::proj::aws:s3/bucket:Bucket::untagged",
        "type": "aws:s3/bucket:Bucket",
        "custom": true,
        "inputs": {}
      }
    ]
  }
}`

func TestLoadPulumiMapsTags(t *testing.T) {
	infra, err := loadPulumiBytes([]byte(samplePulumiWithTags))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	tagged := byName["tagged"]
	if tagged.Tags["Environment"] != "production" || tagged.Tags["Owner"] != "platform-team" {
		t.Errorf("tagged.Tags = %v, want Environment=production, Owner=platform-team", tagged.Tags)
	}

	untagged := byName["untagged"]
	if untagged.Tags != nil {
		t.Errorf("untagged.Tags = %v, want nil (no tags input declared)", untagged.Tags)
	}
}

func TestLoadPulumiMapsDocumentedServiceTypesToCatalogKeys(t *testing.T) {
	infra, err := loadPulumiBytes([]byte(samplePulumiWithUnmappedServiceTypes))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}

	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3 (all three declared resources, none silently dropped)", len(infra.Resources))
	}

	want := map[string]string{"jobs": "sqs", "alerts": "sns", "assets": "s3_bucket"}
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

// TestLoadPulumiPopulatesResourceIDFromOutputs covers a deployed stack
// export's per-resource "outputs" carrying the real AWS id/arn, the same
// role Terraform's post-apply "id"/"arn" attributes play — used by
// pkg/usage's --with-usage to correlate a resource with its real
// CloudWatch metrics. A resource with no "outputs.id" (not yet created)
// must leave ResourceID empty rather than erroring.
func TestLoadPulumiPopulatesResourceIDFromOutputs(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/eip:Eip::nat", "type": "aws:ec2/eip:Eip", "custom": true, "inputs": {}, "outputs": {"id": "eipalloc-0123abcd", "publicIp": "1.2.3.4"}},
      {"urn": "urn:pulumi:stack::proj::aws:ec2/instance:Instance::web", "type": "aws:ec2/instance:Instance", "custom": true, "inputs": {"instanceType": "t3.medium"}, "outputs": {"id": "i-0123abcd", "arn": "arn:aws:ec2:us-east-1:111111111111:instance/i-0123abcd"}},
      {"urn": "urn:pulumi:stack::proj::aws:ec2/eip:Eip::pending", "type": "aws:ec2/eip:Eip", "custom": true, "inputs": {}, "outputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	if got := byName["nat"]; got.Type != "eip" || got.ResourceID != "eipalloc-0123abcd" {
		t.Errorf("nat = %+v, want Type=eip ResourceID=eipalloc-0123abcd", got)
	}
	if got := byName["web"]; got.ResourceID != "i-0123abcd" || got.ARN != "arn:aws:ec2:us-east-1:111111111111:instance/i-0123abcd" {
		t.Errorf("web = %+v, want ResourceID=i-0123abcd and matching ARN", got)
	}
	if got := byName["pending"]; got.ResourceID != "" {
		t.Errorf("pending.ResourceID = %q, want empty (no outputs.id yet)", got.ResourceID)
	}
}

// TestLoadPulumiMapsAuroraClusterInstanceToRDSInstanceClass is regression
// coverage for the same Aurora gap the Terraform parser had: an
// aws:rds/clusterInstance:ClusterInstance was previously unrecognized
// ("default: return nil"), dropping every Aurora writer/reader node from
// the model entirely instead of just mispricing it.
func TestLoadPulumiMapsAuroraClusterInstanceToRDSInstanceClass(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:rds/clusterInstance:ClusterInstance::writer", "type": "aws:rds/clusterInstance:ClusterInstance", "custom": true, "inputs": {"instanceClass": "db.r5.large"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "rds_cluster_instance" {
		t.Errorf("Type = %q, want rds_cluster_instance", infra.Resources[0].Type)
	}
	if infra.Resources[0].InstanceType != "db.r5.large" {
		t.Errorf("InstanceType = %q, want db.r5.large", infra.Resources[0].InstanceType)
	}
}

// TestLoadPulumiMapsNewlySupportedServiceTypes mirrors
// TestLoadCloudFormationMapsNewlySupportedServiceTypes for Pulumi: MSK,
// OpenSearch, DocumentDB (cluster + instance), Neptune (cluster + instance),
// Global Accelerator, and ElastiCache ReplicationGroup.
func TestLoadPulumiMapsNewlySupportedServiceTypes(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:msk/cluster:Cluster::kafka", "type": "aws:msk/cluster:Cluster", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:opensearch/domain:Domain::search", "type": "aws:opensearch/domain:Domain", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:docdb/cluster:Cluster::docdbcluster", "type": "aws:docdb/cluster:Cluster", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:docdb/clusterInstance:ClusterInstance::docdbinstance", "type": "aws:docdb/clusterInstance:ClusterInstance", "custom": true, "inputs": {"instanceClass": "db.r5.large"}},
      {"urn": "urn:pulumi:stack::proj::aws:neptune/cluster:Cluster::neptunecluster", "type": "aws:neptune/cluster:Cluster", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:neptune/clusterInstance:ClusterInstance::neptuneinstance", "type": "aws:neptune/clusterInstance:ClusterInstance", "custom": true, "inputs": {"instanceClass": "db.r5.large"}},
      {"urn": "urn:pulumi:stack::proj::aws:globalaccelerator/accelerator:Accelerator::ga", "type": "aws:globalaccelerator/accelerator:Accelerator", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:elasticache/replicationGroup:ReplicationGroup::redis", "type": "aws:elasticache/replicationGroup:ReplicationGroup", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 8 {
		t.Fatalf("len(infra.Resources) = %d, want 8", len(infra.Resources))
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
	for _, r := range infra.Resources {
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

// TestLoadPulumiMapsSecondBatchOfNewlySupportedServiceTypes covers Network
// Firewall, WAFv2 Web ACL, and FSx for Windows File Server.
func TestLoadPulumiMapsSecondBatchOfNewlySupportedServiceTypes(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:networkfirewall/firewall:Firewall::fw", "type": "aws:networkfirewall/firewall:Firewall", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:wafv2/webAcl:WebAcl::acl", "type": "aws:wafv2/webAcl:WebAcl", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:fsx/windowsFileSystem:WindowsFileSystem::winfs", "type": "aws:fsx/windowsFileSystem:WindowsFileSystem", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3", len(infra.Resources))
	}

	want := map[string]string{"fw": "network_firewall", "acl": "waf_web_acl", "winfs": "fsx_windows_file_system"}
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

// TestLoadPulumiMapsLightsailInstanceBundleID mirrors the Terraform/
// CloudFormation equivalent: bundleId selects a fixed flat monthly price,
// captured into InstanceType.
func TestLoadPulumiMapsLightsailInstanceBundleID(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:lightsail/instance:Instance::blog", "type": "aws:lightsail/instance:Instance", "custom": true, "inputs": {"bundleId": "nano_2_0"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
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

// TestLoadPulumiMapsLightsailDatabaseBundleID mirrors
// TestLoadPulumiMapsLightsailInstanceBundleID for
// aws:lightsail/database:Database.
func TestLoadPulumiMapsLightsailDatabaseBundleID(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:lightsail/database:Database::db", "type": "aws:lightsail/database:Database", "custom": true, "inputs": {"bundleId": "large_ha_2_0"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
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

// TestLoadPulumiMapsWorkspacesWorkspaceComputeTypeAndRunningMode mirrors
// the Terraform/CloudFormation equivalent for
// aws:workspaces/workspace:Workspace.
func TestLoadPulumiMapsWorkspacesWorkspaceComputeTypeAndRunningMode(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:workspaces/workspace:Workspace::dev", "type": "aws:workspaces/workspace:Workspace", "custom": true, "inputs": {
        "bundleId": "wsb-bh8rsxt14",
        "workspaceProperties": {"computeTypeName": "PERFORMANCE", "runningMode": "AUTO_STOP"}
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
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

// TestLoadPulumiMapsCodebuildFleetAttributes mirrors the Terraform/
// CloudFormation equivalent for aws:codebuild/fleet:Fleet.
func TestLoadPulumiMapsCodebuildFleetAttributes(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:codebuild/fleet:Fleet::custom", "type": "aws:codebuild/fleet:Fleet", "custom": true, "inputs": {
        "computeType": "CUSTOM_INSTANCE_TYPE",
        "environmentType": "LINUX_EC2",
        "baseCapacity": 3,
        "computeConfiguration": {"instanceType": "r7a.48xlarge", "vcpu": 192, "memory": 1536, "machineType": "GENERAL"}
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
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

// TestLoadPulumiMapsSagemakerAppAttributes mirrors the Terraform/
// CloudFormation equivalent for aws:sagemaker/app:App.
func TestLoadPulumiMapsSagemakerAppAttributes(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:sagemaker/app:App::kg", "type": "aws:sagemaker/app:App", "custom": true, "inputs": {
        "appType": "KernelGateway",
        "resourceSpec": {"instanceType": "ml.t3.medium"}
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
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

// TestLoadPulumiMapsMediaConvertQueueAttributes mirrors the Terraform
// equivalent for aws:mediaconvert/queue:Queue.
func TestLoadPulumiMapsMediaConvertQueueAttributes(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:mediaconvert/queue:Queue::reserved", "type": "aws:mediaconvert/queue:Queue", "custom": true, "inputs": {
        "pricingPlan": "RESERVED",
        "reservationPlanSettings": {"commitment": "ONE_YEAR", "renewalType": "AUTO_RENEW", "reservedSlots": 3}
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "media_convert_queue" {
		t.Errorf("Type = %q, want media_convert_queue", infra.Resources[0].Type)
	}
	if infra.Resources[0].MediaConvertPricingPlan != "RESERVED" {
		t.Errorf("MediaConvertPricingPlan = %q, want RESERVED", infra.Resources[0].MediaConvertPricingPlan)
	}
	if infra.Resources[0].Count != 3 {
		t.Errorf("Count = %d, want 3", infra.Resources[0].Count)
	}
}

// TestLoadPulumiMapsMedialiveChannelAndOutputs mirrors the Terraform/
// CloudFormation equivalent for aws:medialive/channel:Channel.
func TestLoadPulumiMapsMedialiveChannelAndOutputs(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:medialive/channel:Channel::example", "type": "aws:medialive/channel:Channel", "custom": true, "inputs": {
        "channelClass": "STANDARD",
        "inputSpecification": {"codec": "AVC", "inputResolution": "HD", "maximumBitrate": "MAX_10_MBPS"},
        "encoderSettings": {
          "videoDescriptions": [{
            "name": "example-video",
            "width": 1920,
            "height": 1080,
            "codecSettings": {
              "h264Settings": {"bitrate": 5000000, "framerateNumerator": 30, "framerateDenominator": 1, "qualityLevel": "STANDARD_QUALITY"}
            }
          }],
          "outputGroups": [{
            "outputs": [
              {"outputName": "example-name", "videoDescriptionName": "example-video"},
              {"outputName": "orphan", "videoDescriptionName": "does-not-exist"}
            ]
          }]
        }
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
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

// TestLoadPulumiGenericFallbackKeepsUnmappedTypesVisible mirrors the
// CloudFormation equivalent for Pulumi.
func TestLoadPulumiGenericFallbackKeepsUnmappedTypesVisible(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:iot/thing:Thing::mything", "type": "aws:iot/thing:Thing", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:s3/bucket:Bucket::assets", "type": "aws:s3/bucket:Bucket", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::random:index/id:Id::notaws", "type": "random:index/id:Id", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	// notaws (not "aws:"-prefixed) is still deliberately dropped.
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2 (notaws deliberately dropped)", len(infra.Resources))
	}

	got := map[string]string{}
	for _, r := range infra.Resources {
		got[r.Name] = r.Type
	}
	if got["mything"] != "iot_thing" {
		t.Errorf("mything Type = %q, want iot_thing", got["mything"])
	}
	if got["assets"] != "s3_bucket" {
		t.Errorf("assets Type = %q, want s3_bucket (explicit mapping still takes priority)", got["assets"])
	}
}

// TestLoadPulumiMapsDirectoryServiceAndDAX mirrors the CloudFormation
// equivalent for Pulumi.
func TestLoadPulumiMapsDirectoryServiceAndDAX(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:directoryservice/directory:Directory::ad", "type": "aws:directoryservice/directory:Directory", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:dax/cluster:Cluster::dax", "type": "aws:dax/cluster:Cluster", "custom": true, "inputs": {"nodeType": "dax.r4.large"}}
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

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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

// TestLoadPulumiMapsMQBackupCloudHSMAndResolverEndpoint mirrors the
// CloudFormation equivalent for Pulumi.
func TestLoadPulumiMapsMQBackupCloudHSMAndResolverEndpoint(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:mq/broker:Broker::broker", "type": "aws:mq/broker:Broker", "custom": true, "inputs": {"hostInstanceType": "mq.t3.micro"}},
      {"urn": "urn:pulumi:stack::proj::aws:backup/vault:Vault::vault", "type": "aws:backup/vault:Vault", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:cloudhsmv2/hsm:Hsm::hsm", "type": "aws:cloudhsmv2/hsm:Hsm", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:route53/resolverEndpoint:ResolverEndpoint::resolver", "type": "aws:route53/resolverEndpoint:ResolverEndpoint", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 4 {
		t.Fatalf("len(infra.Resources) = %d, want 4", len(infra.Resources))
	}

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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

// TestLoadPulumiMapsSageMakerTransferDirectConnectECRMWAAAndACMPCA mirrors
// the CloudFormation equivalent for Pulumi.
func TestLoadPulumiMapsSageMakerTransferDirectConnectECRMWAAAndACMPCA(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:sagemaker/notebookInstance:NotebookInstance::nb", "type": "aws:sagemaker/notebookInstance:NotebookInstance", "custom": true, "inputs": {"instanceType": "ml.t3.medium"}},
      {"urn": "urn:pulumi:stack::proj::aws:transfer/server:Server::sftp", "type": "aws:transfer/server:Server", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:directconnect/connection:Connection::dx", "type": "aws:directconnect/connection:Connection", "custom": true, "inputs": {"bandwidth": "1Gbps", "location": "CHT51"}},
      {"urn": "urn:pulumi:stack::proj::aws:ecr/repository:Repository::repo", "type": "aws:ecr/repository:Repository", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:mwaa/environment:Environment::airflow", "type": "aws:mwaa/environment:Environment", "custom": true, "inputs": {"environmentClass": "mw1.small"}},
      {"urn": "urn:pulumi:stack::proj::aws:acmpca/certificateAuthority:CertificateAuthority::ca", "type": "aws:acmpca/certificateAuthority:CertificateAuthority", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 6 {
		t.Fatalf("len(infra.Resources) = %d, want 6", len(infra.Resources))
	}

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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
}

// TestLoadPulumiMapsFSxLustreAndKinesisAnalytics mirrors the CloudFormation
// equivalent for Pulumi.
func TestLoadPulumiMapsFSxLustreAndKinesisAnalytics(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:fsx/lustreFileSystem:LustreFileSystem::lustre", "type": "aws:fsx/lustreFileSystem:LustreFileSystem", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:kinesisanalyticsv2/application:Application::app", "type": "aws:kinesisanalyticsv2/application:Application", "custom": true, "inputs": {}}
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

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if byName["lustre"].Type != "fsx_lustre_file_system" {
		t.Errorf("lustre Type = %q, want fsx_lustre_file_system", byName["lustre"].Type)
	}
	if byName["app"].Type != "kinesis_analytics_application" {
		t.Errorf("app Type = %q, want kinesis_analytics_application", byName["app"].Type)
	}
}

// TestLoadPulumiMapsAppRunnerAndECRPublic mirrors the CloudFormation
// equivalent for Pulumi.
func TestLoadPulumiMapsAppRunnerAndECRPublic(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:apprunner/service:Service::svc", "type": "aws:apprunner/service:Service", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:ecr/publicRepository:PublicRepository::repo", "type": "aws:ecr/publicRepository:PublicRepository", "custom": true, "inputs": {}}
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

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if byName["svc"].Type != "apprunner_service" {
		t.Errorf("svc Type = %q, want apprunner_service", byName["svc"].Type)
	}
	if byName["repo"].Type != "ecr_public_repository" {
		t.Errorf("repo Type = %q, want ecr_public_repository", byName["repo"].Type)
	}
}

// TestLoadPulumiMapsFSxOpenZFSAndONTAP mirrors the CloudFormation
// equivalent for Pulumi.
func TestLoadPulumiMapsFSxOpenZFSAndONTAP(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:fsx/openZfsFileSystem:OpenZfsFileSystem::zfs", "type": "aws:fsx/openZfsFileSystem:OpenZfsFileSystem", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:fsx/ontapFileSystem:OntapFileSystem::ontap", "type": "aws:fsx/ontapFileSystem:OntapFileSystem", "custom": true, "inputs": {}}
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

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if byName["zfs"].Type != "fsx_openzfs_file_system" {
		t.Errorf("zfs Type = %q, want fsx_openzfs_file_system", byName["zfs"].Type)
	}
	if byName["ontap"].Type != "fsx_ontap_file_system" {
		t.Errorf("ontap Type = %q, want fsx_ontap_file_system", byName["ontap"].Type)
	}
}

func TestLoadPulumiMapsSSMAdvancedParameterAndTimestreamInfluxDB(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ssm/parameter:Parameter::advanced", "type": "aws:ssm/parameter:Parameter", "custom": true, "inputs": {"tier": "Advanced"}},
      {"urn": "urn:pulumi:stack::proj::aws:ssm/parameter:Parameter::standard", "type": "aws:ssm/parameter:Parameter", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:timestreaminfluxdb/dbInstance:DbInstance::influx", "type": "aws:timestreaminfluxdb/dbInstance:DbInstance", "custom": true, "inputs": {"dbInstanceType": "db.influx.medium"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2 (standard-tier SSM parameter is unpriced)", len(infra.Resources))
	}

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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

func TestLoadPulumiMapsEMRCluster(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:emr/cluster:Cluster::cluster", "type": "aws:emr/cluster:Cluster", "custom": true, "inputs": {
        "masterInstanceGroup": {"instanceType": "m5.xlarge"},
        "coreInstanceGroup": {"instanceType": "r5.2xlarge", "instanceCount": 4}
      }},
      {"urn": "urn:pulumi:stack::proj::aws:emr/cluster:Cluster::masterOnly", "type": "aws:emr/cluster:Cluster", "custom": true, "inputs": {
        "masterInstanceGroup": {"instanceType": "m5.xlarge"}
      }}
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

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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
	if byName["masterOnly"].EMRCoreInstanceType != "" {
		t.Errorf("masterOnly EMRCoreInstanceType = %q, want empty (no coreInstanceGroup)", byName["masterOnly"].EMRCoreInstanceType)
	}
}

func TestLoadPulumiMapsKendraIndexEdition(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:kendra/index:Index::dev", "type": "aws:kendra/index:Index", "custom": true, "inputs": {"edition": "DEVELOPER_EDITION"}},
      {"urn": "urn:pulumi:stack::proj::aws:kendra/index:Index::ent", "type": "aws:kendra/index:Index", "custom": true, "inputs": {"edition": "ENTERPRISE_EDITION"}},
      {"urn": "urn:pulumi:stack::proj::aws:kendra/index:Index::unset", "type": "aws:kendra/index:Index", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3", len(infra.Resources))
	}

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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

func TestLoadPulumiMapsMemoryDBBlockchainGameLiftMSKConnectDocDBElasticAndOpenSearchServerless(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:memorydb/cluster:Cluster::redis", "type": "aws:memorydb/cluster:Cluster", "custom": true, "inputs": {"nodeType": "db.r6g.large"}},
      {"urn": "urn:pulumi:stack::proj::aws:memorydb/cluster:Cluster::valkey", "type": "aws:memorydb/cluster:Cluster", "custom": true, "inputs": {"nodeType": "db.r6g.large", "engine": "valkey"}},
      {"urn": "urn:pulumi:stack::proj::aws:managedblockchain/node:Node::node", "type": "aws:managedblockchain/node:Node", "custom": true, "inputs": {"nodeConfiguration": {"instanceType": "bc.t3.small"}}},
      {"urn": "urn:pulumi:stack::proj::aws:gamelift/fleet:Fleet::fleet", "type": "aws:gamelift/fleet:Fleet", "custom": true, "inputs": {"ec2InstanceType": "c5.large"}},
      {"urn": "urn:pulumi:stack::proj::aws:mskconnect/connector:Connector::connector", "type": "aws:mskconnect/connector:Connector", "custom": true, "inputs": {"capacity": {"provisionedCapacity": {"mcuCount": 2, "workerCount": 3}}}},
      {"urn": "urn:pulumi:stack::proj::aws:mskconnect/connector:Connector::autoscaled", "type": "aws:mskconnect/connector:Connector", "custom": true, "inputs": {"capacity": {"autoscaling": {"mcuCount": 1}}}},
      {"urn": "urn:pulumi:stack::proj::aws:docdb/elasticCluster:ElasticCluster::docdb", "type": "aws:docdb/elasticCluster:ElasticCluster", "custom": true, "inputs": {"shardCapacity": 4, "shardCount": 2}},
      {"urn": "urn:pulumi:stack::proj::aws:opensearch/serverlessCollection:ServerlessCollection::collection", "type": "aws:opensearch/serverlessCollection:ServerlessCollection", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 7 {
		t.Fatalf("len(infra.Resources) = %d, want 7 (autoscaling-capacity connector is unmapped)", len(infra.Resources))
	}

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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
		t.Errorf("connector = %+v, want Type=mskconnect_connector Count=6", byName["connector"])
	}
	if _, ok := byName["autoscaled"]; ok {
		t.Errorf("autoscaling-capacity connector should not be mapped, got %+v", byName["autoscaled"])
	}
	if byName["docdb"].Type != "docdb_elastic_cluster" || byName["docdb"].Count != 8 {
		t.Errorf("docdb = %+v, want Type=docdb_elastic_cluster Count=8", byName["docdb"])
	}
	if byName["collection"].Type != "opensearchserverless_collection" {
		t.Errorf("collection Type = %q, want opensearchserverless_collection", byName["collection"].Type)
	}
}

func TestLoadPulumiMapsDMSCapacityReservationCodePipelineAndRedshiftServerless(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:dms/replicationInstance:ReplicationInstance::dms", "type": "aws:dms/replicationInstance:ReplicationInstance", "custom": true, "inputs": {"replicationInstanceClass": "dms.t3.medium"}},
      {"urn": "urn:pulumi:stack::proj::aws:ec2/capacityReservation:CapacityReservation::reservation", "type": "aws:ec2/capacityReservation:CapacityReservation", "custom": true, "inputs": {"instanceType": "m5.xlarge", "instanceCount": 3}},
      {"urn": "urn:pulumi:stack::proj::aws:codepipeline/pipeline:Pipeline::pipeline", "type": "aws:codepipeline/pipeline:Pipeline", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:redshiftserverless/workgroup:Workgroup::wg", "type": "aws:redshiftserverless/workgroup:Workgroup", "custom": true, "inputs": {"baseCapacity": 32}},
      {"urn": "urn:pulumi:stack::proj::aws:redshiftserverless/workgroup:Workgroup::wgDefault", "type": "aws:redshiftserverless/workgroup:Workgroup", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 5 {
		t.Fatalf("len(infra.Resources) = %d, want 5", len(infra.Resources))
	}

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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
	if byName["wgDefault"].Count != 128 {
		t.Errorf("wgDefault Count = %d, want 128 (AWS default when baseCapacity unset)", byName["wgDefault"].Count)
	}
}

func TestLoadPulumiMapsOSISPipeline(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:opensearchingest/pipeline:Pipeline::pipeline", "type": "aws:opensearchingest/pipeline:Pipeline", "custom": true, "inputs": {"minUnits": 2}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "osis_pipeline" || infra.Resources[0].Count != 2 {
		t.Errorf("pipeline = %+v, want Type=osis_pipeline Count=2", infra.Resources[0])
	}
}

func TestLoadPulumiMapsBedrockProvisionedThroughput(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:bedrock/provisionedModelThroughput:ProvisionedModelThroughput::onemonth", "type": "aws:bedrock/provisionedModelThroughput:ProvisionedModelThroughput", "custom": true, "inputs": {"modelArn": "arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-lite-v1:0", "modelUnits": 2, "commitmentDuration": "OneMonth"}},
      {"urn": "urn:pulumi:stack::proj::aws:bedrock/provisionedModelThroughput:ProvisionedModelThroughput::nocommit", "type": "aws:bedrock/provisionedModelThroughput:ProvisionedModelThroughput", "custom": true, "inputs": {"modelArn": "arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-micro-v1:0:128k", "modelUnits": 1}},
      {"urn": "urn:pulumi:stack::proj::aws:bedrock/provisionedModelThroughput:ProvisionedModelThroughput::custom", "type": "aws:bedrock/provisionedModelThroughput:ProvisionedModelThroughput", "custom": true, "inputs": {"modelArn": "arn:aws:bedrock:us-east-1:123456789012:custom-model/amazon.titan-text-express-v1:0/abc123", "modelUnits": 1}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3", len(infra.Resources))
	}

	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if byName["onemonth"].Type != "bedrock_provisioned_throughput" || byName["onemonth"].InstanceType != "novalite_1month" || byName["onemonth"].Count != 2 {
		t.Errorf("onemonth = %+v, want Type=bedrock_provisioned_throughput InstanceType=novalite_1month Count=2", byName["onemonth"])
	}
	if byName["nocommit"].Type != "bedrock_provisioned_throughput" || byName["nocommit"].InstanceType != "novamicro_nocommit" || byName["nocommit"].Count != 1 {
		t.Errorf("nocommit = %+v, want Type=bedrock_provisioned_throughput InstanceType=novamicro_nocommit Count=1", byName["nocommit"])
	}
	if byName["custom"].Type != "bedrock_provisioned_throughput_unresolved" || byName["custom"].Count != 1 {
		t.Errorf("custom = %+v, want Type=bedrock_provisioned_throughput_unresolved Count=1", byName["custom"])
	}
}

func TestLoadPulumiMapsAppStreamFleet(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:appstream/fleet:Fleet::fleet", "type": "aws:appstream/fleet:Fleet", "custom": true, "inputs": {"instanceType": "stream.standard.large", "computeCapacity": {"desiredInstances": 5}}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "appstream_fleet" || r.InstanceType != "stream.standard.large" || r.Count != 5 {
		t.Errorf("fleet = %+v, want Type=appstream_fleet InstanceType=stream.standard.large Count=5", r)
	}
}

func TestLoadPulumiMapsStorageGatewayFSxSMBOnly(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:storagegateway/gateway:Gateway::fsx", "type": "aws:storagegateway/gateway:Gateway", "custom": true, "inputs": {"gatewayType": "FILE_FSX_SMB"}},
      {"urn": "urn:pulumi:stack::proj::aws:storagegateway/gateway:Gateway::s3", "type": "aws:storagegateway/gateway:Gateway", "custom": true, "inputs": {"gatewayType": "FILE_S3"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1 (FILE_S3 gateway has no fixed fee, unmapped)", len(infra.Resources))
	}
	if infra.Resources[0].Name != "fsx" || infra.Resources[0].Type != "storagegateway_fsx_smb" {
		t.Errorf("resource = %+v, want fsx/storagegateway_fsx_smb", infra.Resources[0])
	}
}

func TestLoadPulumiMapsEC2DedicatedHostFamilyOnly(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/dedicatedHost:DedicatedHost::family", "type": "aws:ec2/dedicatedHost:DedicatedHost", "custom": true, "inputs": {"instanceFamily": "m5"}},
      {"urn": "urn:pulumi:stack::proj::aws:ec2/dedicatedHost:DedicatedHost::sized", "type": "aws:ec2/dedicatedHost:DedicatedHost", "custom": true, "inputs": {"instanceType": "m5.2xlarge"}}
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
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if r := byName["family"]; r.Type != "ec2_dedicated_host" || r.InstanceType != "m5" {
		t.Errorf("family = %+v, want ec2_dedicated_host/m5", r)
	}
	if r := byName["sized"]; r.Type != "ec2_dedicated_host" || r.InstanceType != "m5" {
		t.Errorf("sized = %+v, want ec2_dedicated_host/m5 (family derived from instanceType)", r)
	}
}

func TestLoadPulumiMapsNeptuneAnalyticsGraph(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:neptunegraph/graph:Graph::graph", "type": "aws:neptunegraph/graph:Graph", "custom": true, "inputs": {"provisionedMemory": 128}},
      {"urn": "urn:pulumi:stack::proj::aws:neptunegraph/graph:Graph::graphDefault", "type": "aws:neptunegraph/graph:Graph", "custom": true, "inputs": {}}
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
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if byName["graph"].Type != "neptune_analytics_graph" || byName["graph"].Count != 128 {
		t.Errorf("graph = %+v, want Type=neptune_analytics_graph Count=128", byName["graph"])
	}
	if byName["graphDefault"].Count != 16 {
		t.Errorf("graphDefault Count = %d, want 16 (AWS minimum when provisionedMemory unset)", byName["graphDefault"].Count)
	}
}

func TestLoadPulumiMapsMSKServerlessAndQBusinessIndex(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:msk/serverlessCluster:ServerlessCluster::cluster", "type": "aws:msk/serverlessCluster:ServerlessCluster", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:qbusiness/index:Index::idx", "type": "aws:qbusiness/index:Index", "custom": true, "inputs": {"type": "ENTERPRISE", "capacityConfiguration": {"units": 3}}},
      {"urn": "urn:pulumi:stack::proj::aws:qbusiness/index:Index::idxDefault", "type": "aws:qbusiness/index:Index", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3", len(infra.Resources))
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if byName["cluster"].Type != "msk_serverless_cluster" {
		t.Errorf("cluster Type = %q, want msk_serverless_cluster", byName["cluster"].Type)
	}
	if byName["idx"].Type != "qbusiness_index" || byName["idx"].InstanceType != "enterprise" || byName["idx"].Count != 3 {
		t.Errorf("idx = %+v, want Type=qbusiness_index InstanceType=enterprise Count=3", byName["idx"])
	}
	if byName["idxDefault"].InstanceType != "starter" || byName["idxDefault"].Count != 1 {
		t.Errorf("idxDefault = %+v, want InstanceType=starter Count=1", byName["idxDefault"])
	}
}

// TestLoadPulumiMapsDynamoDBTableAttributes is a regression test for a real
// gap: aws:dynamodb/table:Table previously returned a bare Type/Name,
// reading none of billingMode/readCapacity/writeCapacity/
// globalSecondaryIndexes/tableClass/replicas at all — silently pricing
// every Pulumi-declared provisioned DynamoDB table at $0, the same gap
// CloudFormation's equivalent case had (see cloudformation_test.go's
// TestLoadCloudFormationMapsDynamoDBTableAndGlobalTable).
func TestLoadPulumiMapsDynamoDBTableAttributes(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:dynamodb/table:Table::mytable", "type": "aws:dynamodb/table:Table", "custom": true, "inputs": {
        "billingMode": "PROVISIONED",
        "readCapacity": 10,
        "writeCapacity": 5,
        "tableClass": "STANDARD_INFREQUENT_ACCESS",
        "globalSecondaryIndexes": [
          {"name": "gsi1", "readCapacity": 10, "writeCapacity": 5},
          {"name": "gsi2", "readCapacity": 8, "writeCapacity": 4}
        ],
        "replicas": [
          {"regionName": "us-east-2"},
          {"regionName": "us-west-2"}
        ]
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "dynamodb_table" {
		t.Errorf("Type = %q, want dynamodb_table", r.Type)
	}
	if r.DynamoMode != "provisioned" {
		t.Errorf("DynamoMode = %q, want provisioned", r.DynamoMode)
	}
	if r.DynamoRCU != 10 || r.DynamoWCU != 5 {
		t.Errorf("DynamoRCU/WCU = %d/%d, want 10/5", r.DynamoRCU, r.DynamoWCU)
	}
	if r.TableClass != "STANDARD_INFREQUENT_ACCESS" {
		t.Errorf("TableClass = %q, want STANDARD_INFREQUENT_ACCESS", r.TableClass)
	}
	if r.DynamoGSIRCU != 18 || r.DynamoGSIWCU != 9 {
		t.Errorf("DynamoGSIRCU/WCU = %d/%d, want 18/9", r.DynamoGSIRCU, r.DynamoGSIWCU)
	}
	if r.DynamoReplicaCount != 2 {
		t.Errorf("DynamoReplicaCount = %d, want 2", r.DynamoReplicaCount)
	}
}

func TestLoadPulumiMapsVerifiedAccessEndpointAndVpcLatticeService(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:verifiedaccess/endpoint:Endpoint::http", "type": "aws:verifiedaccess/endpoint:Endpoint", "custom": true, "inputs": {"endpointType": "load-balancer"}},
      {"urn": "urn:pulumi:stack::proj::aws:verifiedaccess/endpoint:Endpoint::cidr", "type": "aws:verifiedaccess/endpoint:Endpoint", "custom": true, "inputs": {"endpointType": "cidr"}},
      {"urn": "urn:pulumi:stack::proj::aws:vpclattice/service:Service::svc", "type": "aws:vpclattice/service:Service", "custom": true, "inputs": {"name": "example"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if got := byName["http"].Type; got != "verifiedaccess_endpoint" {
		t.Errorf("http Type = %q, want verifiedaccess_endpoint", got)
	}
	if got := byName["cidr"].Type; got != "verifiedaccess_endpoint_non_http" {
		t.Errorf("cidr Type = %q, want verifiedaccess_endpoint_non_http", got)
	}
	if got := byName["svc"].Type; got != "vpclattice_service" {
		t.Errorf("svc Type = %q, want vpclattice_service", got)
	}
}

func TestLoadPulumiMapsPrometheusScraper(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:amp/scraper:Scraper::example_scraper", "type": "aws:amp/scraper:Scraper", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if got := infra.Resources[0].Type; got != "prometheus_scraper" {
		t.Errorf("example_scraper Type = %q, want prometheus_scraper", got)
	}
}

func TestLoadPulumiMapsAPIGatewayRESTAndHTTPTypes(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:apigateway/restApi:RestApi::rest", "type": "aws:apigateway/restApi:RestApi", "custom": true, "inputs": {"name": "production-rest-api"}},
      {"urn": "urn:pulumi:stack::proj::aws:apigatewayv2/api:Api::http", "type": "aws:apigatewayv2/api:Api", "custom": true, "inputs": {"name": "production-http-api"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	rest := byName["rest"]
	if rest.Type != "api_gateway" || rest.APIGatewayType != "REST" || rest.APIGatewayName != "production-rest-api" {
		t.Errorf("rest = %+v, want Type=api_gateway APIGatewayType=REST APIGatewayName=production-rest-api", rest)
	}
	http := byName["http"]
	if http.Type != "api_gateway" || http.APIGatewayType != "HTTP" || http.APIGatewayName != "" {
		t.Errorf("http = %+v, want Type=api_gateway APIGatewayType=HTTP APIGatewayName empty", http)
	}
}

func TestLoadPulumiMapsKinesisVideoStream(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:kinesis/videoStream:VideoStream::cams", "type": "aws:kinesis/videoStream:VideoStream", "custom": true, "inputs": {"name": "prod-cams", "dataRetentionInHours": 24}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "kinesis_video_stream" || r.KinesisVideoStreamName != "prod-cams" || r.KinesisVideoRetentionHours != 24 {
		t.Errorf("cams = %+v, want Type=kinesis_video_stream KinesisVideoStreamName=prod-cams KinesisVideoRetentionHours=24", r)
	}
}

func TestLoadPulumiMapsAuroraDSQLCluster(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:dsql/cluster:Cluster::primary", "type": "aws:dsql/cluster:Cluster", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if got := infra.Resources[0].Type; got != "aurora_dsql_cluster" {
		t.Errorf("primary Type = %q, want aurora_dsql_cluster", got)
	}
}

func TestLoadPulumiMapsKinesisFirehoseSourceType(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:kinesis/firehoseDeliveryStream:FirehoseDeliveryStream::direct_put", "type": "aws:kinesis/firehoseDeliveryStream:FirehoseDeliveryStream", "custom": true, "inputs": {"name": "direct-put-stream"}},
      {"urn": "urn:pulumi:stack::proj::aws:kinesis/firehoseDeliveryStream:FirehoseDeliveryStream::kds_sourced", "type": "aws:kinesis/firehoseDeliveryStream:FirehoseDeliveryStream", "custom": true, "inputs": {
        "name": "kds-stream",
        "kinesisSourceConfiguration": {"kinesisStreamArn": "arn:aws:kinesis:us-east-1:111122223333:stream/source", "roleArn": "arn:aws:iam::111122223333:role/firehose"}
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	direct := byName["direct_put"]
	if direct.KinesisFirehoseSourceType != "" || direct.KinesisFirehoseStreamName != "direct-put-stream" {
		t.Errorf("direct_put = %+v, want KinesisFirehoseSourceType=\"\" KinesisFirehoseStreamName=direct-put-stream", direct)
	}
	kds := byName["kds_sourced"]
	if kds.KinesisFirehoseSourceType != "KDS" {
		t.Errorf("kds_sourced KinesisFirehoseSourceType = %q, want KDS", kds.KinesisFirehoseSourceType)
	}
}

func TestLoadPulumiMapsSQSQueueName(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:sqs/queue:Queue::jobs", "type": "aws:sqs/queue:Queue", "custom": true, "inputs": {"name": "jobs-queue"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "sqs" || r.SQSQueueName != "jobs-queue" {
		t.Errorf("jobs = %+v, want Type=sqs SQSQueueName=jobs-queue", r)
	}
}

func TestLoadPulumiMapsDataSyncTask(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:datasync/task:Task::enhanced", "type": "aws:datasync/task:Task", "custom": true, "inputs": {"taskMode": "ENHANCED"}},
      {"urn": "urn:pulumi:stack::proj::aws:datasync/task:Task::basic", "type": "aws:datasync/task:Task", "custom": true, "inputs": {}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if got := byName["enhanced"]; got.Type != "datasync_task" || got.DataSyncTaskMode != "ENHANCED" {
		t.Errorf("enhanced = %+v, want Type=datasync_task DataSyncTaskMode=ENHANCED", got)
	}
	if got := byName["basic"]; got.Type != "datasync_task" || got.DataSyncTaskMode != "" {
		t.Errorf("basic = %+v, want Type=datasync_task DataSyncTaskMode=\"\"", got)
	}
}

func TestLoadPulumiMapsEBSSnapshotClientVPNAndLambdaProvisionedConcurrency(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ebs/snapshot:Snapshot::snap", "type": "aws:ebs/snapshot:Snapshot", "custom": true, "inputs": {"volumeSize": 100}},
      {"urn": "urn:pulumi:stack::proj::aws:ec2clientvpn/endpoint:Endpoint::vpn", "type": "aws:ec2clientvpn/endpoint:Endpoint", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:lambda/provisionedConcurrencyConfig:ProvisionedConcurrencyConfig::pc", "type": "aws:lambda/provisionedConcurrencyConfig:ProvisionedConcurrencyConfig", "custom": true, "inputs": {"provisionedConcurrentExecutions": 5}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3", len(infra.Resources))
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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

func TestLoadPulumiMapsEKSNodeGroup(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:eks/nodeGroup:NodeGroup::ng", "type": "aws:eks/nodeGroup:NodeGroup", "custom": true, "inputs": {"instanceTypes": ["m5.large"], "scalingConfig": {"desiredSize": 3, "minSize": 1, "maxSize": 5}}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "ec2" || r.InstanceType != "m5.large" || r.Count != 3 {
		t.Errorf("ng = %+v, want Type=ec2 InstanceType=m5.large Count=3", r)
	}
}

// TestLoadPulumiResolvesASGLaunchTemplate is a regression test for the ASG/
// launch-template cross-reference this parser previously had no join for at
// all (see pulumiCrossRefIndex's doc comment in pulumi.go): the launch
// template's real "id" (from its own Outputs, once deployed) is the join
// key aws:autoscaling/group:Group's Inputs.launchTemplate.id resolves to.
func TestLoadPulumiResolvesASGLaunchTemplate(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/launchTemplate:LaunchTemplate::lt", "type": "aws:ec2/launchTemplate:LaunchTemplate", "custom": true, "inputs": {"instanceType": "m5.large"}, "outputs": {"id": "lt-0123abcd"}},
      {"urn": "urn:pulumi:stack::proj::aws:autoscaling/group:Group::asg", "type": "aws:autoscaling/group:Group", "custom": true, "inputs": {"launchTemplate": {"id": "lt-0123abcd", "version": "1"}, "desiredCapacity": 3, "minSize": 1, "maxSize": 5}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	asg := byName["asg"]
	if asg.Type != "ec2" || asg.InstanceType != "m5.large" || asg.Count != 3 {
		t.Errorf("asg = %+v, want Type=ec2 InstanceType=m5.large Count=3", asg)
	}
}

// TestLoadPulumiResolvesASGLaunchConfiguration covers the older
// launchConfiguration name join, and confirms an ASG with an unresolvable
// reference stays visible, unpriced ("autoscaling_group_unresolved"),
// rather than vanishing from the report.
func TestLoadPulumiResolvesASGLaunchConfiguration(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/launchConfiguration:LaunchConfiguration::lc", "type": "aws:ec2/launchConfiguration:LaunchConfiguration", "custom": true, "inputs": {"instanceType": "t3.medium"}, "outputs": {"name": "my-launch-config"}},
      {"urn": "urn:pulumi:stack::proj::aws:autoscaling/group:Group::asg", "type": "aws:autoscaling/group:Group", "custom": true, "inputs": {"launchConfiguration": "my-launch-config", "minSize": 2, "maxSize": 4}},
      {"urn": "urn:pulumi:stack::proj::aws:autoscaling/group:Group::orphan", "type": "aws:autoscaling/group:Group", "custom": true, "inputs": {"launchConfiguration": "some-other-name", "minSize": 1, "maxSize": 2}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	asg := byName["asg"]
	if asg.Type != "ec2" || asg.InstanceType != "t3.medium" || asg.AutoScalingMin != 2 || asg.AutoScalingMax != 4 {
		t.Errorf("asg = %+v, want Type=ec2 InstanceType=t3.medium AutoScalingMin=2 AutoScalingMax=4", asg)
	}
	orphan := byName["orphan"]
	if orphan.Type != "autoscaling_group_unresolved" || orphan.InstanceType != "" {
		t.Errorf("orphan = %+v, want Type=autoscaling_group_unresolved, empty InstanceType", orphan)
	}
}

// TestLoadPulumiResolvesSageMakerEndpoint covers the Endpoint/
// EndpointConfiguration cross-reference.
func TestLoadPulumiResolvesSageMakerEndpoint(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:sagemaker/endpointConfiguration:EndpointConfiguration::cfg", "type": "aws:sagemaker/endpointConfiguration:EndpointConfiguration", "custom": true, "inputs": {"productionVariants": [{"instanceType": "ml.m5.xlarge", "initialInstanceCount": 2, "variantName": "AllTraffic"}]}, "outputs": {"name": "my-endpoint-config"}},
      {"urn": "urn:pulumi:stack::proj::aws:sagemaker/endpoint:Endpoint::ep", "type": "aws:sagemaker/endpoint:Endpoint", "custom": true, "inputs": {"endpointConfigName": "my-endpoint-config"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	ep := byName["ep"]
	if ep.Type != "sagemaker_endpoint" || ep.InstanceType != "ml.m5.xlarge" || ep.Count != 2 {
		t.Errorf("ep = %+v, want Type=sagemaker_endpoint InstanceType=ml.m5.xlarge Count=2 (initialInstanceCount, AWS bills every instance)", ep)
	}
}

// TestLoadPulumiResolvesS3BucketLifecycleConfigurationV2 covers the split
// BucketLifecycleConfigurationV2 cross-reference (round 24) — a bucket using
// this AWS-recommended pattern previously read LifecycleConfigured as false
// regardless of its real declared policy, since only the deprecated inline
// lifecycleRules form was checked.
func TestLoadPulumiResolvesS3BucketLifecycleConfigurationV2(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:s3/bucketV2:BucketV2::configured", "type": "aws:s3/bucketV2:BucketV2", "custom": true, "inputs": {}, "outputs": {"id": "configured-bucket", "bucket": "configured-bucket"}},
      {"urn": "urn:pulumi:stack::proj::aws:s3/bucketLifecycleConfigurationV2:BucketLifecycleConfigurationV2::lc", "type": "aws:s3/bucketLifecycleConfigurationV2:BucketLifecycleConfigurationV2", "custom": true, "inputs": {"bucket": "configured-bucket", "rules": [{"id": "expire", "status": "Enabled"}]}},
      {"urn": "urn:pulumi:stack::proj::aws:s3/bucketV2:BucketV2::unconfigured", "type": "aws:s3/bucketV2:BucketV2", "custom": true, "inputs": {}, "outputs": {"id": "unconfigured-bucket", "bucket": "unconfigured-bucket"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}
	if got := byName["configured"]; !got.LifecycleConfigured {
		t.Errorf("configured.LifecycleConfigured = false, want true (split BucketLifecycleConfigurationV2 resource)")
	}
	if got := byName["unconfigured"]; got.LifecycleConfigured {
		t.Errorf("unconfigured.LifecycleConfigured = true, want false (no lifecycle declared)")
	}
}

// TestLoadPulumiMapsEKSFargateProfile is the Pulumi counterpart to
// TestLoadTerraformStateMapsEKSFargateProfile.
func TestLoadPulumiMapsEKSFargateProfile(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:eks/fargateProfile:FargateProfile::fp", "type": "aws:eks/fargateProfile:FargateProfile", "custom": true, "inputs": {"clusterName": "demo"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if infra.Resources[0].Type != "eks_fargate_profile" {
		t.Errorf("fp Type = %q, want eks_fargate_profile", infra.Resources[0].Type)
	}
}

// TestLoadPulumiMapsRound7FlatFeeAndCloudSearchTypes covers the same batch
// as TestLoadTerraformStateMapsRound7FlatFeeAndCloudSearchTypes for Pulumi.
func TestLoadPulumiMapsRound7FlatFeeAndCloudSearchTypes(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:kms/key:Key::k", "type": "aws:kms/key:Key", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:route53/zone:Zone::z", "type": "aws:route53/zone:Zone", "custom": true, "inputs": {"name": "example.com"}},
      {"urn": "urn:pulumi:stack::proj::aws:route53/healthCheck:HealthCheck::hc", "type": "aws:route53/healthCheck:HealthCheck", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:workmail/user:User::u", "type": "aws:workmail/user:User", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:shield/subscription:Subscription::s", "type": "aws:shield/subscription:Subscription", "custom": true, "inputs": {}},
      {"urn": "urn:pulumi:stack::proj::aws:cloudsearch/domain:Domain::cs", "type": "aws:cloudsearch/domain:Domain", "custom": true, "inputs": {"scalingParameters": {"desiredInstanceType": "search.medium"}}},
      {"urn": "urn:pulumi:stack::proj::aws:kinesis/stream:Stream::provisioned", "type": "aws:kinesis/stream:Stream", "custom": true, "inputs": {"shardCount": 5}},
      {"urn": "urn:pulumi:stack::proj::aws:kinesis/stream:Stream::ondemand", "type": "aws:kinesis/stream:Stream", "custom": true, "inputs": {"streamModeDetails": {"streamMode": "ON_DEMAND"}}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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
	if got := byName["cs"].InstanceType; got != "search.medium" {
		t.Errorf("cs InstanceType = %q, want search.medium", got)
	}
	if got := byName["provisioned"].KinesisStreamShardCount; got != 5 {
		t.Errorf("provisioned KinesisStreamShardCount = %d, want 5", got)
	}
	if got := byName["ondemand"].KinesisStreamMode; got != "ON_DEMAND" {
		t.Errorf("ondemand KinesisStreamMode = %q, want ON_DEMAND", got)
	}
}

// TestLoadPulumiMapsGroup1SimpleFixedCapacityTypes is the Pulumi
// counterpart to TestLoadTerraformStateMapsGroup1SimpleFixedCapacityTypes.
func TestLoadPulumiMapsGroup1SimpleFixedCapacityTypes(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:athena/capacityReservation:CapacityReservation::res", "type": "aws:athena/capacityReservation:CapacityReservation", "custom": true, "inputs": {"targetDpus": 24}},
      {"urn": "urn:pulumi:stack::proj::aws:finspace/kxCluster:KxCluster::kx", "type": "aws:finspace/kxCluster:KxCluster", "custom": true, "inputs": {"capacityConfiguration": {"nodeType": "kx.s.2xlarge", "nodeCount": 2}}},
      {"urn": "urn:pulumi:stack::proj::aws:lightsail/containerService:ContainerService::cs", "type": "aws:lightsail/containerService:ContainerService", "custom": true, "inputs": {"power": "micro", "scale": 2}},
      {"urn": "urn:pulumi:stack::proj::aws:appstream/imageBuilder:ImageBuilder::ib", "type": "aws:appstream/imageBuilder:ImageBuilder", "custom": true, "inputs": {"instanceType": "stream.standard.large"}},
      {"urn": "urn:pulumi:stack::proj::aws:apigateway/stage:Stage::cached", "type": "aws:apigateway/stage:Stage", "custom": true, "inputs": {"cacheClusterEnabled": true, "cacheClusterSize": "1.6"}},
      {"urn": "urn:pulumi:stack::proj::aws:apigateway/stage:Stage::uncached", "type": "aws:apigateway/stage:Stage", "custom": true, "inputs": {"cacheClusterEnabled": false}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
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
		t.Errorf("uncached InstanceType = %q, want empty", byName["uncached"].InstanceType)
	}
}

// TestLoadPulumiMapsRDSBackupRetentionAndLambdaMemorySize is the Pulumi
// counterpart to
// TestLoadCloudFormationMapsRDSBackupRetentionAndLambdaMemorySize: a
// regression test for the same underlying bug, where convertPulumiResource
// read instanceClass/allocatedStorage/storageType/multiAz for
// aws:rds/instance:Instance (and engineMode/minCapacity for
// aws:rds/cluster:Cluster) but never backupRetentionPeriod, and read
// nothing at all for aws:lambda/function:Function's memorySize — even
// though the Terraform parser's aws_db_instance/aws_rds_cluster
// (backup_retention_period) and aws_lambda_function (memory_size) cases in
// parser.go already read the equivalent fields.
func TestLoadPulumiMapsRDSBackupRetentionAndLambdaMemorySize(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:rds/instance:Instance::db", "type": "aws:rds/instance:Instance", "custom": true, "inputs": {
        "instanceClass": "db.t3.medium",
        "allocatedStorage": 100,
        "storageType": "gp3",
        "multiAz": true,
        "backupRetentionPeriod": 35
      }},
      {"urn": "urn:pulumi:stack::proj::aws:rds/cluster:Cluster::cluster", "type": "aws:rds/cluster:Cluster", "custom": true, "inputs": {
        "backupRetentionPeriod": 14
      }},
      {"urn": "urn:pulumi:stack::proj::aws:lambda/function:Function::fn", "type": "aws:lambda/function:Function", "custom": true, "inputs": {
        "memorySize": 512,
        "architectures": ["arm64"]
      }}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 3 {
		t.Fatalf("len(infra.Resources) = %d, want 3", len(infra.Resources))
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	db := byName["db"]
	if db.Type != "rds" {
		t.Errorf("db Type = %q, want rds", db.Type)
	}
	if db.BackupDays != 35 {
		t.Errorf("db BackupDays = %d, want 35", db.BackupDays)
	}
	// Existing fields on the same struct literal must still be read
	// correctly — this isn't a net-new case, just a missing field on one
	// already covered elsewhere.
	if db.InstanceType != "db.t3.medium" || db.SizeGB != 100 || db.VolumeType != "gp3" || !db.MultiAZ {
		t.Errorf("db = %+v, want InstanceType=db.t3.medium SizeGB=100 VolumeType=gp3 MultiAZ=true", db)
	}

	cluster := byName["cluster"]
	if cluster.Type != "rds_cluster" {
		t.Errorf("cluster Type = %q, want rds_cluster", cluster.Type)
	}
	if cluster.BackupDays != 14 {
		t.Errorf("cluster BackupDays = %d, want 14", cluster.BackupDays)
	}

	fn := byName["fn"]
	if fn.Type != "lambda_function" {
		t.Errorf("fn Type = %q, want lambda_function", fn.Type)
	}
	if fn.LambdaMemoryMB != 512 {
		t.Errorf("fn LambdaMemoryMB = %d, want 512", fn.LambdaMemoryMB)
	}
	if fn.LambdaArchitecture != "arm64" {
		t.Errorf("fn LambdaArchitecture = %q, want arm64", fn.LambdaArchitecture)
	}
}
