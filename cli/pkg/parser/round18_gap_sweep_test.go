package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestBuildTerraformInfrastructureDerivesLightsailWindowsOS covers round
// 18's Lightsail gap: aws_lightsail_instance's real, required blueprint_id
// was never read at all, so every instance silently priced at the Linux/
// Unix rate for its bundle_id regardless of a real declared Windows
// blueprint -- a genuinely separate, materially pricier real SKU (see
// lightsailBlueprintOS's doc comment).
func TestBuildTerraformInfrastructureDerivesLightsailWindowsOS(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_lightsail_instance.windows_box",
						"type": "aws_lightsail_instance",
						"name": "windows_box",
						"values": {"bundle_id": "nano_3_0", "blueprint_id": "windows_server_2022"}
					},
					{
						"address": "aws_lightsail_instance.linux_box",
						"type": "aws_lightsail_instance",
						"name": "linux_box",
						"values": {"bundle_id": "nano_3_0", "blueprint_id": "amazon_linux_2"}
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

	windowsBox := byName["windows_box"]
	if windowsBox.OS != "windows" {
		t.Errorf("windows_box: OS = %q, want windows (blueprint_id windows_server_2022)", windowsBox.OS)
	}
	linuxBox := byName["linux_box"]
	if linuxBox.OS != "" {
		t.Errorf("linux_box: OS = %q, want empty (blueprint_id amazon_linux_2 is not Windows)", linuxBox.OS)
	}
}

// TestLoadCloudFormationAndPulumiDeriveLightsailWindowsOS covers round 18's
// Lightsail Windows gap for CloudFormation and Pulumi input.
func TestLoadCloudFormationAndPulumiDeriveLightsailWindowsOS(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "WinInstance": {"Type": "AWS::Lightsail::Instance", "Properties": {"BundleId": "nano_3_0", "BlueprintId": "windows_server_2019", "AvailabilityZone": "us-east-1a", "InstanceName": "win"}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnInstance model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "WinInstance" {
			cfnInstance = r
		}
	}
	if cfnInstance.OS != "windows" {
		t.Errorf("CFN WinInstance: OS = %q, want windows", cfnInstance.OS)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:lightsail/instance:Instance::winbox", "type": "aws:lightsail/instance:Instance", "custom": true, "inputs": {"bundleId": "nano_3_0", "blueprintId": "windows_server_2022"}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiInstance model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "winbox" {
			pulumiInstance = r
		}
	}
	if pulumiInstance.OS != "windows" {
		t.Errorf("Pulumi winbox: OS = %q, want windows", pulumiInstance.OS)
	}
}

// TestLoadCloudFormationAndPulumiReadEKSUpgradePolicyAndComputeConfig covers
// a second round-18 finding: AWS::EKS::Cluster / aws:eks/cluster:Cluster's
// UpgradePolicy.SupportType/ComputeConfig.Enabled (CFN) and
// upgradePolicy.supportType/computeConfig.enabled (Pulumi) were never read
// at all -- only Terraform's aws_eks_cluster case captured them (shipped in
// round 13). A CloudFormation- or Pulumi-declared EKS cluster with Extended
// Support enabled silently missed that real per-cluster-hour surcharge
// entirely, with no error -- confirmed both properties are real and present
// in the live CFN registry schema and the published @pulumi/aws SDK, same
// shape as Terraform's.
func TestLoadCloudFormationAndPulumiReadEKSUpgradePolicyAndComputeConfig(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Extended": {"Type": "AWS::EKS::Cluster", "Properties": {"UpgradePolicy": {"SupportType": "EXTENDED"}, "ComputeConfig": {"Enabled": true}}},
    "Standard": {"Type": "AWS::EKS::Cluster", "Properties": {}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	cfnByName := map[string]model.Resource{}
	for _, r := range cfnInfra.Resources {
		cfnByName[r.Name] = r
	}
	extended := cfnByName["Extended"]
	if extended.EKSUpgradePolicySupportType != "EXTENDED" || !extended.EKSAutoModeEnabled {
		t.Errorf("CFN Extended: supportType=%q autoMode=%v, want EXTENDED/true", extended.EKSUpgradePolicySupportType, extended.EKSAutoModeEnabled)
	}
	standard := cfnByName["Standard"]
	if standard.EKSUpgradePolicySupportType != "" || standard.EKSAutoModeEnabled {
		t.Errorf("CFN Standard: supportType=%q autoMode=%v, want empty/false (nothing declared)", standard.EKSUpgradePolicySupportType, standard.EKSAutoModeEnabled)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:eks/cluster:Cluster::extended", "type": "aws:eks/cluster:Cluster", "custom": true, "inputs": {"upgradePolicy": {"supportType": "EXTENDED"}, "computeConfig": {"enabled": true}}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiExtended model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "extended" {
			pulumiExtended = r
		}
	}
	if pulumiExtended.EKSUpgradePolicySupportType != "EXTENDED" || !pulumiExtended.EKSAutoModeEnabled {
		t.Errorf("Pulumi extended: supportType=%q autoMode=%v, want EXTENDED/true", pulumiExtended.EKSUpgradePolicySupportType, pulumiExtended.EKSAutoModeEnabled)
	}
}

// TestLightsailBlueprintOS is unit coverage for the classification helper
// itself: Windows is the only Lightsail OS family whose blueprint_id
// contains "windows"; no real Linux distribution or app blueprint does.
func TestLightsailBlueprintOS(t *testing.T) {
	cases := map[string]string{
		"windows_server_2022": "windows",
		"windows_server_2019": "windows",
		"WINDOWS_SERVER_2016": "windows",
		"amazon_linux_2":      "",
		"ubuntu_22_04":        "",
		"debian_12":           "",
		"wordpress":           "",
		"":                    "",
	}
	for blueprintID, want := range cases {
		if got := lightsailBlueprintOS(blueprintID); got != want {
			t.Errorf("lightsailBlueprintOS(%q) = %q, want %q", blueprintID, got, want)
		}
	}
}

// TestLoadCloudFormationAndPulumiReadKinesisRetentionCloudFrontOriginShieldLambdaSnapStartEKSCapability
// covers four more round-18 findings, all the same "Terraform reads this
// real field, CloudFormation/Pulumi never did" shape as the EKS
// UpgradePolicy finding above:
//   - aws_kinesis_stream's retention_period (RetentionPeriodHours/
//     retentionPeriod) — a real per-shard-hour extended-retention surcharge
//     silently missed above 24h.
//   - aws_cloudfront_distribution's origin[].origin_shield.enabled
//     (Origins[].OriginShield.Enabled/origins[].originShield.enabled) — a
//     real per-request surcharge silently missed.
//   - aws_lambda_function's snap_start.apply_on (SnapStart.ApplyOn/
//     snapStart.applyOn) — a real GB-second surcharge silently missed.
//   - aws_eks_capability had no CloudFormation/Pulumi case AT ALL
//     (AWS::EKS::Capability / aws:eks/capability:Capability) — a real
//     capability resource was invisible to this tool entirely in those two
//     formats, not even flagged unpriced.
func TestLoadCloudFormationAndPulumiReadKinesisRetentionCloudFrontOriginShieldLambdaSnapStartEKSCapability(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Stream": {"Type": "AWS::Kinesis::Stream", "Properties": {"ShardCount": 2, "RetentionPeriodHours": 168}},
    "Dist": {"Type": "AWS::CloudFront::Distribution", "Properties": {"DistributionConfig": {"Origins": [{"Id": "o1", "DomainName": "example.com", "OriginShield": {"Enabled": true, "OriginShieldRegion": "us-east-1"}}]}}},
    "Fn": {"Type": "AWS::Lambda::Function", "Properties": {"MemorySize": 512, "SnapStart": {"ApplyOn": "PublishedVersions"}}},
    "Cap": {"Type": "AWS::EKS::Capability", "Properties": {"ClusterName": "my-cluster", "CapabilityName": "argocd", "Type": "ARGOCD", "RoleArn": "arn:aws:iam::123456789012:role/x", "DeletePropagationPolicy": "RETAIN"}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	cfnByName := map[string]model.Resource{}
	for _, r := range cfnInfra.Resources {
		cfnByName[r.Name] = r
	}
	if got := cfnByName["Stream"].KinesisRetentionHours; got != 168 {
		t.Errorf("CFN Stream: KinesisRetentionHours = %d, want 168", got)
	}
	if !cfnByName["Dist"].CloudFrontOriginShieldEnabled {
		t.Errorf("CFN Dist: CloudFrontOriginShieldEnabled = false, want true")
	}
	if got := cfnByName["Fn"].LambdaSnapStartApplyOn; got != "PublishedVersions" {
		t.Errorf("CFN Fn: LambdaSnapStartApplyOn = %q, want PublishedVersions", got)
	}
	cap := cfnByName["Cap"]
	if cap.Type != "eks_capability" || cap.CapabilityType != "ARGOCD" {
		t.Errorf("CFN Cap: Type=%q CapabilityType=%q, want eks_capability/ARGOCD", cap.Type, cap.CapabilityType)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:kinesis/stream:Stream::stream", "type": "aws:kinesis/stream:Stream", "custom": true, "inputs": {"shardCount": 2, "retentionPeriod": 168}},
      {"urn": "urn:pulumi:stack::proj::aws:cloudfront/distribution:Distribution::dist", "type": "aws:cloudfront/distribution:Distribution", "custom": true, "inputs": {"origins": [{"originId": "o1", "domainName": "example.com", "originShield": {"enabled": true}}]}},
      {"urn": "urn:pulumi:stack::proj::aws:lambda/function:Function::fn", "type": "aws:lambda/function:Function", "custom": true, "inputs": {"memorySize": 512, "snapStart": {"applyOn": "PublishedVersions"}}},
      {"urn": "urn:pulumi:stack::proj::aws:eks/capability:Capability::cap", "type": "aws:eks/capability:Capability", "custom": true, "inputs": {"clusterName": "my-cluster", "capabilityName": "argocd", "type": "ARGOCD"}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	pulumiByName := map[string]model.Resource{}
	for _, r := range pulumiInfra.Resources {
		pulumiByName[r.Name] = r
	}
	if got := pulumiByName["stream"].KinesisRetentionHours; got != 168 {
		t.Errorf("Pulumi stream: KinesisRetentionHours = %d, want 168", got)
	}
	if !pulumiByName["dist"].CloudFrontOriginShieldEnabled {
		t.Errorf("Pulumi dist: CloudFrontOriginShieldEnabled = false, want true")
	}
	if got := pulumiByName["fn"].LambdaSnapStartApplyOn; got != "PublishedVersions" {
		t.Errorf("Pulumi fn: LambdaSnapStartApplyOn = %q, want PublishedVersions", got)
	}
	pCap := pulumiByName["cap"]
	if pCap.Type != "eks_capability" || pCap.CapabilityType != "ARGOCD" {
		t.Errorf("Pulumi cap: Type=%q CapabilityType=%q, want eks_capability/ARGOCD", pCap.Type, pCap.CapabilityType)
	}
}

// TestLoadCloudFormationAndPulumiReadEC2PublicIPv4AndDynamoDBStreams covers
// two more round-18 findings:
//   - AWS::EC2::Instance's NetworkInterfaces[0].AssociatePublicIpAddress
//     (CFN has no top-level equivalent of Terraform's flat
//     associate_public_ip_address, only nested inside NetworkInterfaces) —
//     a real per-address surcharge silently missed.
//   - AWS::DynamoDB::Table's StreamSpecification (whose mere presence is
//     CFN's enable flag, unlike Terraform's separate stream_enabled
//     boolean) and aws:dynamodb/table:Table's streamEnabled/streamViewType
//     — a real per-read-request-unit Streams surcharge silently missed in
//     both formats.
func TestLoadCloudFormationAndPulumiReadEC2PublicIPv4AndDynamoDBStreams(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "PublicBox": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "t3.micro", "NetworkInterfaces": [{"DeviceIndex": "0", "AssociatePublicIpAddress": true}]}},
    "PrivateBox": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "t3.micro"}},
    "StreamedTable": {"Type": "AWS::DynamoDB::Table", "Properties": {"BillingMode": "PAY_PER_REQUEST", "StreamSpecification": {"StreamViewType": "NEW_AND_OLD_IMAGES"}}},
    "PlainTable": {"Type": "AWS::DynamoDB::Table", "Properties": {"BillingMode": "PAY_PER_REQUEST"}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	cfnByName := map[string]model.Resource{}
	for _, r := range cfnInfra.Resources {
		cfnByName[r.Name] = r
	}
	if !cfnByName["PublicBox"].PublicIPv4 {
		t.Errorf("CFN PublicBox: PublicIPv4 = false, want true")
	}
	if cfnByName["PrivateBox"].PublicIPv4 {
		t.Errorf("CFN PrivateBox: PublicIPv4 = true, want false (no NetworkInterfaces declared)")
	}
	streamed := cfnByName["StreamedTable"]
	if !streamed.DynamoDBStreamEnabled || streamed.DynamoDBStreamViewType != "NEW_AND_OLD_IMAGES" {
		t.Errorf("CFN StreamedTable: enabled=%v viewType=%q, want true/NEW_AND_OLD_IMAGES", streamed.DynamoDBStreamEnabled, streamed.DynamoDBStreamViewType)
	}
	plain := cfnByName["PlainTable"]
	if plain.DynamoDBStreamEnabled {
		t.Errorf("CFN PlainTable: DynamoDBStreamEnabled = true, want false (no StreamSpecification declared)")
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/instance:Instance::publicbox", "type": "aws:ec2/instance:Instance", "custom": true, "inputs": {"instanceType": "t3.micro", "associatePublicIpAddress": true}},
      {"urn": "urn:pulumi:stack::proj::aws:dynamodb/table:Table::streamedtable", "type": "aws:dynamodb/table:Table", "custom": true, "inputs": {"billingMode": "PAY_PER_REQUEST", "streamEnabled": true, "streamViewType": "NEW_AND_OLD_IMAGES"}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	pulumiByName := map[string]model.Resource{}
	for _, r := range pulumiInfra.Resources {
		pulumiByName[r.Name] = r
	}
	if !pulumiByName["publicbox"].PublicIPv4 {
		t.Errorf("Pulumi publicbox: PublicIPv4 = false, want true")
	}
	pStreamed := pulumiByName["streamedtable"]
	if !pStreamed.DynamoDBStreamEnabled || pStreamed.DynamoDBStreamViewType != "NEW_AND_OLD_IMAGES" {
		t.Errorf("Pulumi streamedtable: enabled=%v viewType=%q, want true/NEW_AND_OLD_IMAGES", pStreamed.DynamoDBStreamEnabled, pStreamed.DynamoDBStreamViewType)
	}
}

// TestLoadCloudFormationAndPulumiReadS3BucketReplication covers a round-18
// finding: aws_s3_bucket_replication_configuration had no CloudFormation or
// Pulumi equivalent at all. CFN declares replication inline on
// AWS::S3::Bucket (ReplicationConfiguration.Rules), modeled here as a
// synthetic s3_bucket_replication child resource the same way MediaLive's
// channel outputs are; Pulumi has a wholly separate
// aws:s3/bucketReplicationConfig:BucketReplicationConfig resource type,
// which previously had no case at all.
func TestLoadCloudFormationAndPulumiReadS3BucketReplication(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "SrcBucket": {"Type": "AWS::S3::Bucket", "Properties": {"ReplicationConfiguration": {"Role": "arn:aws:iam::123456789012:role/x", "Rules": [{"Id": "r1", "Status": "Enabled", "Destination": {"Bucket": "arn:aws:s3:::dst", "ReplicationTime": {"Status": "Enabled", "Time": {"Minutes": 15}}}}]}}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var replChild model.Resource
	found := false
	for _, r := range cfnInfra.Resources {
		if r.Name == "SrcBucket" {
			for _, c := range r.Children {
				if c.Type == "s3_bucket_replication" {
					replChild = c
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("CFN SrcBucket: no s3_bucket_replication child resource found")
	}
	if !replChild.S3ReplicationEnabled || !replChild.S3ReplicationTimeControlEnabled {
		t.Errorf("CFN SrcBucket replication child: enabled=%v rtc=%v, want true/true", replChild.S3ReplicationEnabled, replChild.S3ReplicationTimeControlEnabled)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:s3/bucketReplicationConfig:BucketReplicationConfig::repl", "type": "aws:s3/bucketReplicationConfig:BucketReplicationConfig", "custom": true, "inputs": {"role": "arn:aws:iam::123456789012:role/x", "bucket": "src", "rules": [{"id": "r1", "status": "Enabled", "destination": {"bucket": "arn:aws:s3:::dst", "replicationTime": {"status": "Enabled"}}}]}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pRepl model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "repl" {
			pRepl = r
		}
	}
	if pRepl.Type != "s3_bucket_replication" || !pRepl.S3ReplicationEnabled || !pRepl.S3ReplicationTimeControlEnabled {
		t.Errorf("Pulumi repl: type=%q enabled=%v rtc=%v, want s3_bucket_replication/true/true", pRepl.Type, pRepl.S3ReplicationEnabled, pRepl.S3ReplicationTimeControlEnabled)
	}
}

// TestLoadCloudFormationAndPulumiReadBatchComputeEnvironment covers a
// round-18 finding: AWS::Batch::ComputeEnvironment and
// aws:batch/computeEnvironment:ComputeEnvironment had no case at all
// (unlike Terraform's aws_batch_compute_environment) — a real EC2 Batch
// compute environment was invisible to this tool entirely in both formats,
// not just unpriced. ComputeResources.InstanceTypes (CFN)/
// computeResources.instanceTypes (Pulumi) are plural/array-typed, unlike
// Terraform's confusingly-singular-named but also list-typed instance_type
// -- the first declared type is taken in all three, same as Terraform's.
func TestLoadCloudFormationAndPulumiReadBatchComputeEnvironment(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Env": {"Type": "AWS::Batch::ComputeEnvironment", "Properties": {"Type": "MANAGED", "ComputeResources": {"Type": "EC2", "InstanceTypes": ["c4.large"], "DesiredvCpus": 8, "MinvCpus": 0, "MaxvCpus": 16}}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnEnv model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "Env" {
			cfnEnv = r
		}
	}
	if cfnEnv.Type != "batch_compute_environment" || cfnEnv.BatchComputeEnvironmentType != "EC2" || cfnEnv.InstanceType != "c4.large" || cfnEnv.BatchDesiredVCPU != 8 {
		t.Errorf("CFN Env: type=%q envType=%q instanceType=%q desiredVCPU=%v, want batch_compute_environment/EC2/c4.large/8",
			cfnEnv.Type, cfnEnv.BatchComputeEnvironmentType, cfnEnv.InstanceType, cfnEnv.BatchDesiredVCPU)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:batch/computeEnvironment:ComputeEnvironment::env", "type": "aws:batch/computeEnvironment:ComputeEnvironment", "custom": true, "inputs": {"computeResources": {"type": "EC2", "instanceTypes": ["c4.large"], "desiredVcpus": 8, "minVcpus": 0, "maxVcpus": 16}}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiEnv model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "env" {
			pulumiEnv = r
		}
	}
	if pulumiEnv.Type != "batch_compute_environment" || pulumiEnv.BatchComputeEnvironmentType != "EC2" || pulumiEnv.InstanceType != "c4.large" || pulumiEnv.BatchDesiredVCPU != 8 {
		t.Errorf("Pulumi env: type=%q envType=%q instanceType=%q desiredVCPU=%v, want batch_compute_environment/EC2/c4.large/8",
			pulumiEnv.Type, pulumiEnv.BatchComputeEnvironmentType, pulumiEnv.InstanceType, pulumiEnv.BatchDesiredVCPU)
	}
}
