package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestBuildTerraformInfrastructureReadsECSRuntimePlatform covers round 19's
// Fargate ARM/Windows gap: aws_ecs_task_definition's real declared
// runtime_platform.cpu_architecture/operating_system_family was never read
// at all, so every Fargate task silently priced at the Linux/x86 rate
// regardless of its real declared architecture/OS. Also confirms Terraform's
// aws_ecs_service inherits both from its resolved task definition via the
// existing PodVCPU/PodMemoryGB cross-reference (buildTaskDefinitionFargateIndex).
func TestBuildTerraformInfrastructureReadsECSRuntimePlatform(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_ecs_task_definition.arm_task",
						"type": "aws_ecs_task_definition",
						"name": "arm_task",
						"values": {"family": "arm-task", "cpu": "256", "memory": "512", "requires_compatibilities": ["FARGATE"], "runtime_platform": {"cpu_architecture": "ARM64", "operating_system_family": "LINUX"}}
					},
					{
						"address": "aws_ecs_task_definition.win_task",
						"type": "aws_ecs_task_definition",
						"name": "win_task",
						"values": {"family": "win-task", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"], "runtime_platform": {"cpu_architecture": "X86_64", "operating_system_family": "WINDOWS_SERVER_2019_CORE"}}
					},
					{
						"address": "aws_ecs_task_definition.default_task",
						"type": "aws_ecs_task_definition",
						"name": "default_task",
						"values": {"family": "default-task", "cpu": "256", "memory": "512", "requires_compatibilities": ["FARGATE"]}
					},
					{
						"address": "aws_ecs_service.arm_service",
						"type": "aws_ecs_service",
						"name": "arm_service",
						"values": {"task_definition": "arm-task", "desired_count": 2}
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

	armTask := byName["arm_task"]
	if armTask.ECSCPUArchitecture != "ARM64" || armTask.ECSOperatingSystemFamily != "LINUX" {
		t.Errorf("arm_task: cpuArch=%q osFamily=%q, want ARM64/LINUX", armTask.ECSCPUArchitecture, armTask.ECSOperatingSystemFamily)
	}
	winTask := byName["win_task"]
	if winTask.ECSCPUArchitecture != "X86_64" || winTask.ECSOperatingSystemFamily != "WINDOWS_SERVER_2019_CORE" {
		t.Errorf("win_task: cpuArch=%q osFamily=%q, want X86_64/WINDOWS_SERVER_2019_CORE", winTask.ECSCPUArchitecture, winTask.ECSOperatingSystemFamily)
	}
	defaultTask := byName["default_task"]
	if defaultTask.ECSCPUArchitecture != "" || defaultTask.ECSOperatingSystemFamily != "" {
		t.Errorf("default_task: cpuArch=%q osFamily=%q, want empty (no runtime_platform declared)", defaultTask.ECSCPUArchitecture, defaultTask.ECSOperatingSystemFamily)
	}

	armService := byName["arm_service"]
	if armService.ECSCPUArchitecture != "ARM64" || armService.ECSOperatingSystemFamily != "LINUX" {
		t.Errorf("arm_service: cpuArch=%q osFamily=%q, want ARM64/LINUX (inherited via task_definition cross-reference)", armService.ECSCPUArchitecture, armService.ECSOperatingSystemFamily)
	}
	if armService.PodVCPU != 0.25 || armService.PodMemoryGB != 0.5 {
		t.Errorf("arm_service: PodVCPU=%v PodMemoryGB=%v, want 0.25/0.5 (unaffected by this fix)", armService.PodVCPU, armService.PodMemoryGB)
	}
}

// TestLoadCloudFormationAndPulumiReadECSRuntimePlatform covers the same
// round-19 gap for CloudFormation and Pulumi input.
func TestLoadCloudFormationAndPulumiReadECSRuntimePlatform(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "ArmTask": {"Type": "AWS::ECS::TaskDefinition", "Properties": {"Family": "arm-task", "Cpu": "256", "Memory": "512", "RequiresCompatibilities": ["FARGATE"], "RuntimePlatform": {"CpuArchitecture": "ARM64", "OperatingSystemFamily": "LINUX"}}},
    "WinTask": {"Type": "AWS::ECS::TaskDefinition", "Properties": {"Family": "win-task", "Cpu": "1024", "Memory": "2048", "RequiresCompatibilities": ["FARGATE"], "RuntimePlatform": {"CpuArchitecture": "X86_64", "OperatingSystemFamily": "WINDOWS_SERVER_2019_CORE"}}}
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
	if got := cfnByName["ArmTask"]; got.ECSCPUArchitecture != "ARM64" || got.ECSOperatingSystemFamily != "LINUX" {
		t.Errorf("CFN ArmTask: cpuArch=%q osFamily=%q, want ARM64/LINUX", got.ECSCPUArchitecture, got.ECSOperatingSystemFamily)
	}
	if got := cfnByName["WinTask"]; got.ECSCPUArchitecture != "X86_64" || got.ECSOperatingSystemFamily != "WINDOWS_SERVER_2019_CORE" {
		t.Errorf("CFN WinTask: cpuArch=%q osFamily=%q, want X86_64/WINDOWS_SERVER_2019_CORE", got.ECSCPUArchitecture, got.ECSOperatingSystemFamily)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ecs/taskDefinition:TaskDefinition::armtask", "type": "aws:ecs/taskDefinition:TaskDefinition", "custom": true, "inputs": {"family": "arm-task", "cpu": "256", "memory": "512", "requiresCompatibilities": ["FARGATE"], "runtimePlatform": {"cpuArchitecture": "ARM64", "operatingSystemFamily": "LINUX"}}},
      {"urn": "urn:pulumi:stack::proj::aws:ecs/taskDefinition:TaskDefinition::wintask", "type": "aws:ecs/taskDefinition:TaskDefinition", "custom": true, "inputs": {"family": "win-task", "cpu": "1024", "memory": "2048", "requiresCompatibilities": ["FARGATE"], "runtimePlatform": {"cpuArchitecture": "X86_64", "operatingSystemFamily": "WINDOWS_SERVER_2019_CORE"}}}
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
	if got := pulumiByName["armtask"]; got.ECSCPUArchitecture != "ARM64" || got.ECSOperatingSystemFamily != "LINUX" {
		t.Errorf("Pulumi armtask: cpuArch=%q osFamily=%q, want ARM64/LINUX", got.ECSCPUArchitecture, got.ECSOperatingSystemFamily)
	}
	if got := pulumiByName["wintask"]; got.ECSCPUArchitecture != "X86_64" || got.ECSOperatingSystemFamily != "WINDOWS_SERVER_2019_CORE" {
		t.Errorf("Pulumi wintask: cpuArch=%q osFamily=%q, want X86_64/WINDOWS_SERVER_2019_CORE", got.ECSCPUArchitecture, got.ECSOperatingSystemFamily)
	}
}

// TestBuildTerraformInfrastructureCrossReferencesLambdaProvisionedConcurrencyArchitecture
// covers round 19's smaller, related gap: aws_lambda_provisioned_concurrency_config
// had no cross-reference to its target function's real declared
// architecture at all, so an ARM/Graviton function's provisioned
// concurrency always priced at the x86 standby rate. function_name may
// reference the function by its plain name or its arn.
func TestBuildTerraformInfrastructureCrossReferencesLambdaProvisionedConcurrencyArchitecture(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_lambda_function.arm_fn",
						"type": "aws_lambda_function",
						"name": "arm_fn",
						"values": {"function_name": "arm-fn", "memory_size": 256, "architectures": ["arm64"], "arn": "arn:aws:lambda:us-east-1:123456789012:function:arm-fn"}
					},
					{
						"address": "aws_lambda_function.x86_fn",
						"type": "aws_lambda_function",
						"name": "x86_fn",
						"values": {"function_name": "x86-fn", "memory_size": 256, "arn": "arn:aws:lambda:us-east-1:123456789012:function:x86-fn"}
					},
					{
						"address": "aws_lambda_provisioned_concurrency_config.by_name",
						"type": "aws_lambda_provisioned_concurrency_config",
						"name": "by_name",
						"values": {"function_name": "arm-fn", "provisioned_concurrent_executions": 5}
					},
					{
						"address": "aws_lambda_provisioned_concurrency_config.by_arn",
						"type": "aws_lambda_provisioned_concurrency_config",
						"name": "by_arn",
						"values": {"function_name": "arn:aws:lambda:us-east-1:123456789012:function:arm-fn", "provisioned_concurrent_executions": 3}
					},
					{
						"address": "aws_lambda_provisioned_concurrency_config.x86",
						"type": "aws_lambda_provisioned_concurrency_config",
						"name": "x86",
						"values": {"function_name": "x86-fn", "provisioned_concurrent_executions": 2}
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

	if got := byName["by_name"].LambdaArchitecture; got != "arm64" {
		t.Errorf("by_name: LambdaArchitecture = %q, want arm64 (resolved via function_name)", got)
	}
	if got := byName["by_arn"].LambdaArchitecture; got != "arm64" {
		t.Errorf("by_arn: LambdaArchitecture = %q, want arm64 (resolved via arn)", got)
	}
	for _, name := range []string{"by_name", "by_arn"} {
		if got := byName[name].LambdaMemoryMB; got != 256 {
			t.Errorf("%s: LambdaMemoryMB = %d, want its function's 256", name, got)
		}
	}
	if got := byName["x86"].LambdaArchitecture; got != "" {
		t.Errorf("x86: LambdaArchitecture = %q, want empty (x86_64 default, never a guess)", got)
	}
}

// TestLoadPulumiCrossReferencesLambdaProvisionedConcurrencyArchitecture is
// the Pulumi counterpart — functionName resolves against the referenced
// aws:lambda/function:Function's declared name.
func TestLoadPulumiCrossReferencesLambdaProvisionedConcurrencyArchitecture(t *testing.T) {
	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:lambda/function:Function::armfn", "type": "aws:lambda/function:Function", "custom": true, "inputs": {"name": "arm-fn", "memorySize": 256, "architectures": ["arm64"]}},
      {"urn": "urn:pulumi:stack::proj::aws:lambda/provisionedConcurrencyConfig:ProvisionedConcurrencyConfig::pcc", "type": "aws:lambda/provisionedConcurrencyConfig:ProvisionedConcurrencyConfig", "custom": true, "inputs": {"functionName": "arm-fn", "provisionedConcurrentExecutions": 5}}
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
	if got := pulumiByName["pcc"].LambdaMemoryMB; got != 256 {
		t.Errorf("pcc: LambdaMemoryMB = %d, want its function's 256", got)
	}
	if got := pulumiByName["pcc"].LambdaArchitecture; got != "arm64" {
		t.Errorf("Pulumi pcc: LambdaArchitecture = %q, want arm64 (resolved via functionName)", got)
	}
}

// TestTransferServerProtocolCount covers a new round-19 finding: AWS
// Transfer Family bills per-protocol-hour (confirmed against the real
// AWSTransfer bulk offer file: SFTP/FTP/FTPS/AS2 all bill the identical
// $0.30/hr rate), so a server with N protocols declared should cost N
// protocol-hours -- but aws_transfer_server's real declared protocols list
// was never read at all in any of the 3 formats, silently underpricing any
// server with more than one protocol enabled (a real, common configuration
// for legacy client compatibility). Two declared protocols must resolve to
// Count=2; an undeclared list must resolve to Count=0, which
// resourceCount's default-1 fallback then treats as AWS's own real
// single-SFTP default -- not a regression from before this field existed.
func TestTransferServerProtocolCount(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_transfer_server.multi_protocol",
						"type": "aws_transfer_server",
						"name": "multi_protocol",
						"values": {"protocols": ["SFTP", "FTPS"]}
					},
					{
						"address": "aws_transfer_server.default_protocol",
						"type": "aws_transfer_server",
						"name": "default_protocol",
						"values": {}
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
	if got := byName["multi_protocol"].Count; got != 2 {
		t.Errorf("multi_protocol: Count = %d, want 2 (SFTP+FTPS declared)", got)
	}
	if got := byName["default_protocol"].Count; got != 0 {
		t.Errorf("default_protocol: Count = %d, want 0 (undeclared, defaults to 1 protocol via resourceCount)", got)
	}

	const cfnSample = `{
  "Resources": {
    "MultiProtocol": {"Type": "AWS::Transfer::Server", "Properties": {"Protocols": ["SFTP", "FTPS", "FTP"]}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnServer model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "MultiProtocol" {
			cfnServer = r
		}
	}
	if cfnServer.Count != 3 {
		t.Errorf("CFN MultiProtocol: Count = %d, want 3 (SFTP+FTPS+FTP declared)", cfnServer.Count)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:transfer/server:Server::multiprotocol", "type": "aws:transfer/server:Server", "custom": true, "inputs": {"protocols": ["SFTP", "FTPS"]}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiServer model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "multiprotocol" {
			pulumiServer = r
		}
	}
	if pulumiServer.Count != 2 {
		t.Errorf("Pulumi multiprotocol: Count = %d, want 2 (SFTP+FTPS declared)", pulumiServer.Count)
	}
}

// TestVPNConnectionTunnelBandwidth covers a new round-19 finding:
// aws_vpn_connection's real declared tunnel_bandwidth ("standard" or
// "large") was never read at all in any of the 3 formats, silently pricing
// every "large" (5 Gbps) VPN connection at the ~12x cheaper "standard"
// (1.25 Gbps) rate.
func TestVPNConnectionTunnelBandwidth(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_vpn_connection.large_conn",
						"type": "aws_vpn_connection",
						"name": "large_conn",
						"values": {"tunnel_bandwidth": "large"}
					},
					{
						"address": "aws_vpn_connection.default_conn",
						"type": "aws_vpn_connection",
						"name": "default_conn",
						"values": {}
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
	if got := byName["large_conn"].VPNTunnelBandwidth; got != "large" {
		t.Errorf("large_conn: VPNTunnelBandwidth = %q, want large", got)
	}
	if got := byName["default_conn"].VPNTunnelBandwidth; got != "" {
		t.Errorf("default_conn: VPNTunnelBandwidth = %q, want empty (undeclared, defaults to standard)", got)
	}

	const cfnSample = `{
  "Resources": {
    "LargeConn": {"Type": "AWS::EC2::VPNConnection", "Properties": {"TunnelBandwidth": "large", "Type": "ipsec.1", "CustomerGatewayId": "cgw-1", "StaticRoutesOnly": true}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnConn model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "LargeConn" {
			cfnConn = r
		}
	}
	if cfnConn.VPNTunnelBandwidth != "large" {
		t.Errorf("CFN LargeConn: VPNTunnelBandwidth = %q, want large", cfnConn.VPNTunnelBandwidth)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/vpnConnection:VpnConnection::largeconn", "type": "aws:ec2/vpnConnection:VpnConnection", "custom": true, "inputs": {"tunnelBandwidth": "large"}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiConn model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "largeconn" {
			pulumiConn = r
		}
	}
	if pulumiConn.VPNTunnelBandwidth != "large" {
		t.Errorf("Pulumi largeconn: VPNTunnelBandwidth = %q, want large", pulumiConn.VPNTunnelBandwidth)
	}
}

// TestLoadCloudFormationAndPulumiReadElastiCacheClusterModeSharding covers a
// new round-19 finding: AWS::ElastiCache::ReplicationGroup/
// aws:elasticache/replicationGroup:ReplicationGroup never read
// NumNodeGroups/ReplicasPerNodeGroup/NodeGroupConfiguration
// (numNodeGroups/replicasPerNodeGroup/nodeGroupConfigurations) at all --
// only NumCacheClusters -- so a cluster-mode-enabled (sharded) Redis
// replication group declared via CFN/Pulumi always fell back to the unset
// NumCacheClusters (0, defaulting to 1 via the generic count fallback),
// silently under-pricing a multi-shard cluster as a single node. Terraform's
// aws_elasticache_replication_group already read this correctly.
func TestLoadCloudFormationAndPulumiReadElastiCacheClusterModeSharding(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Uniform": {"Type": "AWS::ElastiCache::ReplicationGroup", "Properties": {"ReplicationGroupDescription": "d", "CacheNodeType": "cache.r6g.large", "Engine": "redis", "NumNodeGroups": 3, "ReplicasPerNodeGroup": 2}},
    "PerShard": {"Type": "AWS::ElastiCache::ReplicationGroup", "Properties": {"ReplicationGroupDescription": "d", "CacheNodeType": "cache.r6g.large", "Engine": "redis", "NumNodeGroups": 2, "NodeGroupConfiguration": [{"ReplicaCount": 1}, {"ReplicaCount": 3}]}}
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
	if got := cfnByName["Uniform"].Count; got != 9 {
		t.Errorf("CFN Uniform: Count = %d, want 9 (3 node groups * (1+2 replicas))", got)
	}
	if got := cfnByName["PerShard"].Count; got != 6 {
		t.Errorf("CFN PerShard: Count = %d, want 6 ((1+1)+(1+3) per-shard replica_count)", got)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:elasticache/replicationGroup:ReplicationGroup::uniform", "type": "aws:elasticache/replicationGroup:ReplicationGroup", "custom": true, "inputs": {"nodeType": "cache.r6g.large", "engine": "redis", "numNodeGroups": 3, "replicasPerNodeGroup": 2}},
      {"urn": "urn:pulumi:stack::proj::aws:elasticache/replicationGroup:ReplicationGroup::pershard", "type": "aws:elasticache/replicationGroup:ReplicationGroup", "custom": true, "inputs": {"nodeType": "cache.r6g.large", "engine": "redis", "numNodeGroups": 2, "nodeGroupConfigurations": [{"replicaCount": 1}, {"replicaCount": 3}]}}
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
	if got := pulumiByName["uniform"].Count; got != 9 {
		t.Errorf("Pulumi uniform: Count = %d, want 9 (3 node groups * (1+2 replicas))", got)
	}
	if got := pulumiByName["pershard"].Count; got != 6 {
		t.Errorf("Pulumi pershard: Count = %d, want 6 ((1+1)+(1+3) per-shard replicaCount)", got)
	}
}

// TestLoadCloudFormationAndPulumiReadOpenSearchEBSAndDedicatedNodes covers a
// new round-19 finding: AWS::OpenSearchService::Domain/
// aws:opensearch/domain:Domain never read EBSOptions/ebsOptions or
// ClusterConfig's dedicated master/UltraWarm settings at all -- only
// InstanceType/InstanceCount -- so a real CFN/Pulumi-declared domain with
// EBS-backed storage or dedicated master/warm nodes silently dropped that
// entire cost. Terraform's aws_opensearch_domain already read this
// correctly.
func TestLoadCloudFormationAndPulumiReadOpenSearchEBSAndDedicatedNodes(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Domain": {"Type": "AWS::OpenSearchService::Domain", "Properties": {
      "ClusterConfig": {"InstanceType": "r6g.large.search", "InstanceCount": 3, "DedicatedMasterEnabled": true, "DedicatedMasterType": "m6g.large.search", "DedicatedMasterCount": 3, "WarmEnabled": true, "WarmType": "ultrawarm1.medium.search", "WarmCount": 2},
      "EBSOptions": {"EBSEnabled": true, "VolumeType": "gp3", "VolumeSize": 100}
    }}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnDomain model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "Domain" {
			cfnDomain = r
		}
	}
	if cfnDomain.VolumeType != "gp3" || cfnDomain.SizeGB != 100 {
		t.Errorf("CFN Domain: VolumeType=%q SizeGB=%d, want gp3/100", cfnDomain.VolumeType, cfnDomain.SizeGB)
	}
	if len(cfnDomain.Children) != 2 {
		t.Fatalf("CFN Domain: %d children, want 2 (master+warm)", len(cfnDomain.Children))
	}
	var master, warm model.Resource
	for _, c := range cfnDomain.Children {
		switch c.Type {
		case "opensearch_domain_master":
			master = c
		case "opensearch_domain_warm":
			warm = c
		}
	}
	if master.InstanceType != "m6g.large.search" || master.Count != 3 {
		t.Errorf("CFN Domain master child: InstanceType=%q Count=%d, want m6g.large.search/3", master.InstanceType, master.Count)
	}
	if warm.InstanceType != "ultrawarm1.medium.search" || warm.Count != 2 {
		t.Errorf("CFN Domain warm child: InstanceType=%q Count=%d, want ultrawarm1.medium.search/2", warm.InstanceType, warm.Count)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:opensearch/domain:Domain::domain", "type": "aws:opensearch/domain:Domain", "custom": true, "inputs": {
        "clusterConfig": {"instanceType": "r6g.large.search", "instanceCount": 3, "dedicatedMasterEnabled": true, "dedicatedMasterType": "m6g.large.search", "dedicatedMasterCount": 3, "warmEnabled": true, "warmType": "ultrawarm1.medium.search", "warmCount": 2},
        "ebsOptions": {"ebsEnabled": true, "volumeType": "gp3", "volumeSize": 100}
      }}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiDomain model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "domain" {
			pulumiDomain = r
		}
	}
	if pulumiDomain.VolumeType != "gp3" || pulumiDomain.SizeGB != 100 {
		t.Errorf("Pulumi domain: VolumeType=%q SizeGB=%d, want gp3/100", pulumiDomain.VolumeType, pulumiDomain.SizeGB)
	}
	if len(pulumiDomain.Children) != 2 {
		t.Fatalf("Pulumi domain: %d children, want 2 (master+warm)", len(pulumiDomain.Children))
	}
}

// TestLoadCloudFormationAndPulumiReadGlueJob covers a new round-19 finding:
// AWS::Glue::Job/aws:glue/job:Job had no case at all -- unlike Terraform's
// aws_glue_job. The generic type normalizer happened to still resolve the
// resource.Type string to "glue_job", but with InstanceType/Count always
// empty/zero, so a real CFN/Pulumi-declared Glue Job was always unpriced
// (HourlyRate's "glue_job" case errors on a missing worker_type/
// number_of_workers) regardless of what was really declared.
func TestLoadCloudFormationAndPulumiReadGlueJob(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Job": {"Type": "AWS::Glue::Job", "Properties": {"Command": {"Name": "glueetl"}, "Role": "arn:aws:iam::123456789012:role/x", "WorkerType": "G.2X", "NumberOfWorkers": 10}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnJob model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "Job" {
			cfnJob = r
		}
	}
	if cfnJob.Type != "glue_job" || cfnJob.InstanceType != "g.2x" || cfnJob.Count != 10 {
		t.Errorf("CFN Job: Type=%q InstanceType=%q Count=%d, want glue_job/g.2x/10 (InstanceType is lowercased uniformly, see pkg/parser/normalize.go)", cfnJob.Type, cfnJob.InstanceType, cfnJob.Count)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:glue/job:Job::job", "type": "aws:glue/job:Job", "custom": true, "inputs": {"command": {"name": "glueetl"}, "roleArn": "arn:aws:iam::123456789012:role/x", "workerType": "G.2X", "numberOfWorkers": 10}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiJob model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "job" {
			pulumiJob = r
		}
	}
	if pulumiJob.Type != "glue_job" || pulumiJob.InstanceType != "g.2x" || pulumiJob.Count != 10 {
		t.Errorf("Pulumi job: Type=%q InstanceType=%q Count=%d, want glue_job/g.2x/10 (InstanceType is lowercased uniformly, see pkg/parser/normalize.go)", pulumiJob.Type, pulumiJob.InstanceType, pulumiJob.Count)
	}
}

// TestLoadCloudFormationAndPulumiReadEC2CapacityReservationOSAndTenancy
// covers a new round-19 finding: AWS::EC2::CapacityReservation/
// aws:ec2/capacityReservation:CapacityReservation never read
// InstancePlatform/Tenancy (instancePlatform/tenancy) at all -- only
// InstanceType/InstanceCount -- so a real CFN/Pulumi-declared
// Windows/RHEL/SUSE or dedicated-tenancy reservation silently priced as a
// cheaper Linux/shared-tenancy one. Terraform's
// aws_ec2_capacity_reservation already read this correctly.
func TestLoadCloudFormationAndPulumiReadEC2CapacityReservationOSAndTenancy(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Res": {"Type": "AWS::EC2::CapacityReservation", "Properties": {"InstanceType": "m5.large", "InstancePlatform": "Windows", "Tenancy": "dedicated", "InstanceCount": 2, "AvailabilityZone": "us-east-1a"}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnRes model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "Res" {
			cfnRes = r
		}
	}
	if cfnRes.OS != "windows" || cfnRes.Tenancy != "dedicated" {
		t.Errorf("CFN Res: OS=%q Tenancy=%q, want windows/dedicated", cfnRes.OS, cfnRes.Tenancy)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/capacityReservation:CapacityReservation::res", "type": "aws:ec2/capacityReservation:CapacityReservation", "custom": true, "inputs": {"instanceType": "m5.large", "instancePlatform": "Windows", "tenancy": "dedicated", "instanceCount": 2, "availabilityZone": "us-east-1a"}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiRes model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "res" {
			pulumiRes = r
		}
	}
	if pulumiRes.OS != "windows" || pulumiRes.Tenancy != "dedicated" {
		t.Errorf("Pulumi res: OS=%q Tenancy=%q, want windows/dedicated", pulumiRes.OS, pulumiRes.Tenancy)
	}
}
