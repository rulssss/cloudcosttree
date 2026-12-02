package iam

import (
	"strings"
	"testing"
)

// TestExpandedCoverage spot-checks a representative sample of the resource
// types added to close the common-path gaps found while dogfooding
// examples/terraform/full-stack (aws_ebs_volume, aws_efs_file_system) — not
// exhaustive over all ~47 new entries, just enough to catch a broken
// ActionSet (empty Create, wrong action prefix, ...) or a translate.go
// entry pointing at a Mappings key that doesn't actually exist.
func TestExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_ebs_volume", "ec2:CreateVolume", "AWS::EC2::Volume", "aws:ebs/volume:Volume"},
		{"aws_efs_file_system", "elasticfilesystem:CreateFileSystem", "AWS::EFS::FileSystem", "aws:efs/fileSystem:FileSystem"},
		{"aws_eks_cluster", "eks:CreateCluster", "AWS::EKS::Cluster", "aws:eks/cluster:Cluster"},
		{"aws_msk_cluster", "kafka:CreateCluster", "AWS::MSK::Cluster", "aws:msk/cluster:Cluster"},
		{"aws_opensearch_domain", "es:CreateDomain", "AWS::OpenSearchService::Domain", "aws:opensearch/domain:Domain"},
		{"aws_docdb_cluster", "rds:CreateDBCluster", "AWS::DocDB::DBCluster", "aws:docdb/cluster:Cluster"},
		{"aws_backup_vault", "backup:CreateBackupVault", "AWS::Backup::BackupVault", "aws:backup/vault:Vault"},
		{"aws_fsx_windows_file_system", "fsx:CreateFileSystem", "", "aws:fsx/windowsFileSystem:WindowsFileSystem"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}
}

// TestRound2ExpandedCoverage spot-checks a representative sample of the ~30
// resource types added in the round-2 gap sweep (SageMaker, MediaConvert/
// MediaLive, Lightsail, Directory Service, Shield, Config, SSM, Network
// Firewall, Client VPN, Cognito Identity Pool, AppSync, Amplify, IoT,
// Timestream, OpenSearch Serverless) — not exhaustive, just enough to catch
// a broken ActionSet or a translate.go entry pointing at a nonexistent
// Mappings key.
func TestRound2ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_sagemaker_endpoint", "sagemaker:CreateEndpoint", "AWS::SageMaker::Endpoint", "aws:sagemaker/endpoint:Endpoint"},
		{"aws_sagemaker_model", "sagemaker:CreateModel", "AWS::SageMaker::Model", "aws:sagemaker/model:Model"},
		{"aws_media_convert_queue", "mediaconvert:CreateQueue", "AWS::MediaConvert::Queue", "aws:mediaconvert/queue:Queue"},
		{"aws_medialive_channel", "medialive:CreateChannel", "AWS::MediaLive::Channel", "aws:medialive/channel:Channel"},
		{"aws_athena_workgroup", "athena:CreateWorkGroup", "AWS::Athena::WorkGroup", "aws:athena/workgroup:Workgroup"},
		{"aws_appstream_fleet", "appstream:CreateFleet", "AWS::AppStream::Fleet", "aws:appstream/fleet:Fleet"},
		{"aws_lightsail_instance", "lightsail:CreateInstances", "AWS::Lightsail::Instance", "aws:lightsail/instance:Instance"},
		{"aws_lightsail_container_service", "lightsail:CreateContainerService", "", "aws:lightsail/containerService:ContainerService"},
		{"aws_directory_service_directory", "ds:CreateDirectory", "AWS::DirectoryService::MicrosoftAD", "aws:directoryservice/directory:Directory"},
		{"aws_shield_protection", "shield:CreateProtection", "AWS::Shield::Protection", "aws:shield/protection:Protection"},
		{"aws_config_config_rule", "config:PutConfigRule", "AWS::Config::ConfigRule", "aws:cfg/rule:Rule"},
		{"aws_ssm_document", "ssm:CreateDocument", "AWS::SSM::Document", "aws:ssm/document:Document"},
		{"aws_networkfirewall_rule_group", "network-firewall:CreateRuleGroup", "AWS::NetworkFirewall::RuleGroup", "aws:networkfirewall/ruleGroup:RuleGroup"},
		{"aws_ec2_client_vpn_route", "ec2:CreateClientVpnRoute", "AWS::EC2::ClientVpnRoute", "aws:ec2clientvpn/route:Route"},
		{"aws_cognito_identity_pool", "cognito-identity:CreateIdentityPool", "AWS::Cognito::IdentityPool", "aws:cognito/identityPool:IdentityPool"},
		{"aws_appsync_graphql_api", "appsync:CreateGraphqlApi", "AWS::AppSync::GraphQLApi", "aws:appsync/graphQLApi:GraphQLApi"},
		{"aws_amplify_app", "amplify:CreateApp", "AWS::Amplify::App", "aws:amplify/app:App"},
		{"aws_iot_thing", "iot:CreateThing", "AWS::IoT::Thing", "aws:iot/thing:Thing"},
		{"aws_iot_topic_rule", "iot:CreateTopicRule", "AWS::IoT::TopicRule", "aws:iot/topicRule:TopicRule"},
		{"aws_timestreamwrite_database", "timestream:CreateDatabase", "AWS::Timestream::Database", "aws:timestreamwrite/database:Database"},
		{"aws_opensearchserverless_collection", "aoss:CreateCollection", "AWS::OpenSearchServerless::Collection", "aws:opensearchserverless/collection:Collection"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}
}

// TestRound3ExpandedCoverage spot-checks the ~29 resource types added in
// the round-3 gap sweep -- mostly extremely common core resources
// (aws_autoscaling_group, aws_launch_template, aws_vpc_peering_connection,
// aws_flow_log) that turned out to be missing entirely from the original
// 119/153-type coverage, plus a batch of RDS/ElastiCache/IAM/networking
// support resources found alongside them.
func TestRound3ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_autoscaling_group", "autoscaling:CreateAutoScalingGroup", "AWS::AutoScaling::AutoScalingGroup", "aws:autoscaling/group:Group"},
		{"aws_launch_template", "ec2:CreateLaunchTemplate", "AWS::EC2::LaunchTemplate", "aws:ec2/launchTemplate:LaunchTemplate"},
		{"aws_launch_configuration", "autoscaling:CreateLaunchConfiguration", "AWS::AutoScaling::LaunchConfiguration", "aws:ec2/launchConfiguration:LaunchConfiguration"},
		{"aws_vpc_peering_connection", "ec2:CreateVpcPeeringConnection", "AWS::EC2::VPCPeeringConnection", "aws:ec2/vpcPeeringConnection:VpcPeeringConnection"},
		{"aws_flow_log", "ec2:CreateFlowLogs", "AWS::EC2::FlowLog", "aws:ec2/flowLog:FlowLog"},
		{"aws_ec2_capacity_reservation", "ec2:CreateCapacityReservation", "AWS::EC2::CapacityReservation", "aws:ec2/capacityReservation:CapacityReservation"},
		{"aws_iam_openid_connect_provider", "iam:CreateOpenIDConnectProvider", "AWS::IAM::OIDCProvider", "aws:iam/openIdConnectProvider:OpenIdConnectProvider"},
		{"aws_iam_group", "iam:CreateGroup", "AWS::IAM::Group", "aws:iam/group:Group"},
		{"aws_lambda_function_url", "lambda:CreateFunctionUrlConfig", "AWS::Lambda::Url", "aws:lambda/functionUrl:FunctionUrl"},
		{"aws_lambda_alias", "lambda:CreateAlias", "AWS::Lambda::Alias", "aws:lambda/alias:Alias"},
		{"aws_network_acl", "ec2:CreateNetworkAcl", "AWS::EC2::NetworkAcl", "aws:ec2/networkAcl:NetworkAcl"},
		{"aws_vpn_gateway", "ec2:CreateVpnGateway", "AWS::EC2::VPNGateway", "aws:ec2/vpnGateway:VpnGateway"},
		{"aws_db_parameter_group", "rds:CreateDBParameterGroup", "AWS::RDS::DBParameterGroup", "aws:rds/parameterGroup:ParameterGroup"},
		{"aws_db_option_group", "rds:CreateOptionGroup", "AWS::RDS::OptionGroup", "aws:rds/optionGroup:OptionGroup"},
		{"aws_elasticache_subnet_group", "elasticache:CreateCacheSubnetGroup", "AWS::ElastiCache::SubnetGroup", "aws:elasticache/subnetGroup:SubnetGroup"},
		{"aws_ecs_capacity_provider", "ecs:CreateCapacityProvider", "AWS::ECS::CapacityProvider", "aws:ecs/capacityProvider:CapacityProvider"},
		{"aws_ram_resource_share", "ram:CreateResourceShare", "AWS::RAM::ResourceShare", "aws:ram/resourceShare:ResourceShare"},
		{"aws_transfer_server", "transfer:CreateServer", "AWS::Transfer::Server", "aws:transfer/server:Server"},
		{"aws_budgets_budget", "budgets:CreateBudget", "AWS::Budgets::Budget", "aws:budgets/budget:Budget"},
		{"aws_cloudwatch_dashboard", "cloudwatch:PutDashboard", "AWS::CloudWatch::Dashboard", "aws:cloudwatch/dashboard:Dashboard"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}
}

// TestRound4ExpandedCoverage spot-checks the ~13 resource types added in
// the round-4 gap sweep: ALB listener rule/certificate (path-based routing
// is ubiquitous on any ALB), Route53 health checks, S3 public access
// block, IAM account password policy/server certificate, and the API
// Gateway v1/v2 sub-resources that all share the parent API's generic
// apigateway:POST/GET/PATCH/DELETE IAM model.
func TestRound4ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_lb_listener_rule", "elasticloadbalancing:CreateRule", "AWS::ElasticLoadBalancingV2::ListenerRule", "aws:lb/listenerRule:ListenerRule"},
		{"aws_lb_listener_certificate", "elasticloadbalancing:AddListenerCertificates", "AWS::ElasticLoadBalancingV2::ListenerCertificate", "aws:lb/listenerCertificate:ListenerCertificate"},
		{"aws_route53_health_check", "route53:CreateHealthCheck", "AWS::Route53::HealthCheck", "aws:route53/healthCheck:HealthCheck"},
		{"aws_s3_bucket_public_access_block", "s3:PutBucketPublicAccessBlock", "", "aws:s3/bucketPublicAccessBlock:BucketPublicAccessBlock"},
		{"aws_iam_account_password_policy", "iam:UpdateAccountPasswordPolicy", "", "aws:iam/accountPasswordPolicy:AccountPasswordPolicy"},
		{"aws_iam_server_certificate", "iam:UploadServerCertificate", "AWS::IAM::ServerCertificate", "aws:iam/serverCertificate:ServerCertificate"},
		{"aws_api_gateway_resource", "apigateway:POST", "AWS::ApiGateway::Resource", "aws:apigateway/resource:Resource"},
		{"aws_api_gateway_method", "apigateway:PUT", "AWS::ApiGateway::Method", "aws:apigateway/method:Method"},
		{"aws_apigatewayv2_route", "apigateway:POST", "AWS::ApiGatewayV2::Route", "aws:apigatewayv2/route:Route"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}
}

// TestRound5ExpandedCoverage spot-checks the ~18 resource types added in
// the round-5 gap sweep: CloudFront Function/Origin Access Control, WAFv2
// Rule Group, Glue Crawler/Catalog Database/Table, legacy Elasticsearch
// Domain, Elastic Beanstalk, CodeDeploy, CloudWatch Composite Alarm, VPC
// DHCP Options, Transit Gateway Route/Route Table, ACM Private CA, and
// CodeStar Connections.
func TestRound5ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_cloudfront_function", "cloudfront:CreateFunction", "AWS::CloudFront::Function", "aws:cloudfront/function:Function"},
		{"aws_wafv2_rule_group", "wafv2:CreateRuleGroup", "AWS::WAFv2::RuleGroup", "aws:wafv2/ruleGroup:RuleGroup"},
		{"aws_glue_crawler", "glue:CreateCrawler", "AWS::Glue::Crawler", "aws:glue/crawler:Crawler"},
		{"aws_elasticsearch_domain", "es:CreateElasticsearchDomain", "AWS::Elasticsearch::Domain", "aws:elasticsearch/domain:Domain"},
		{"aws_elastic_beanstalk_environment", "elasticbeanstalk:CreateEnvironment", "AWS::ElasticBeanstalk::Environment", "aws:elasticbeanstalk/environment:Environment"},
		{"aws_codedeploy_app", "codedeploy:CreateApplication", "AWS::CodeDeploy::Application", "aws:codedeploy/application:Application"},
		{"aws_cloudwatch_composite_alarm", "cloudwatch:PutCompositeAlarm", "AWS::CloudWatch::CompositeAlarm", "aws:cloudwatch/compositeAlarm:CompositeAlarm"},
		{"aws_vpc_dhcp_options", "ec2:CreateDhcpOptions", "AWS::EC2::DHCPOptions", "aws:ec2/vpcDhcpOptions:VpcDhcpOptions"},
		{"aws_ec2_transit_gateway_route", "ec2:CreateTransitGatewayRoute", "AWS::EC2::TransitGatewayRoute", "aws:ec2transitgateway/route:Route"},
		{"aws_acmpca_certificate_authority", "acm-pca:CreateCertificateAuthority", "AWS::ACMPCA::CertificateAuthority", "aws:acmpca/certificateAuthority:CertificateAuthority"},
		{"aws_codestarconnections_connection", "codestar-connections:CreateConnection", "AWS::CodeStarConnections::Connection", "aws:codestarconnections/connection:Connection"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}
}

// TestRound6ExpandedCoverage spot-checks the ~23 resource types added in
// the round-6 gap sweep: KMS Grant, CloudFront Cache/Origin Request/
// Response Headers Policies, Route53 Resolver Rule, DMS, ECR Registry
// Policy, Backup Selection, DLM Lifecycle Policy, EBS Snapshot, VPC
// Lattice, Verified Access (modeled on the ec2: API, not its own
// namespace), Managed Prometheus, Managed Grafana, EMR Serverless, and
// Network Manager (Cloud WAN).
func TestRound6ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_kms_grant", "kms:CreateGrant", "", "aws:kms/grant:Grant"},
		{"aws_cloudfront_cache_policy", "cloudfront:CreateCachePolicy", "AWS::CloudFront::CachePolicy", "aws:cloudfront/cachePolicy:CachePolicy"},
		{"aws_route53_resolver_rule", "route53resolver:CreateResolverRule", "AWS::Route53Resolver::ResolverRule", "aws:route53/resolverRule:ResolverRule"},
		{"aws_dms_replication_instance", "dms:CreateReplicationInstance", "AWS::DMS::ReplicationInstance", "aws:dms/replicationInstance:ReplicationInstance"},
		{"aws_ecr_registry_policy", "ecr:PutRegistryPolicy", "AWS::ECR::RegistryPolicy", "aws:ecr/registryPolicy:RegistryPolicy"},
		{"aws_backup_selection", "backup:CreateBackupSelection", "AWS::Backup::BackupSelection", "aws:backup/selection:Selection"},
		{"aws_dlm_lifecycle_policy", "dlm:CreateLifecyclePolicy", "AWS::DLM::LifecyclePolicy", "aws:dlm/lifecyclePolicy:LifecyclePolicy"},
		{"aws_ebs_snapshot", "ec2:CreateSnapshot", "", "aws:ebs/snapshot:Snapshot"},
		{"aws_vpclattice_service", "vpc-lattice:CreateService", "AWS::VpcLattice::Service", "aws:vpclattice/service:Service"},
		{"aws_verifiedaccess_instance", "ec2:CreateVerifiedAccessInstance", "AWS::EC2::VerifiedAccessInstance", "aws:verifiedaccess/instance:Instance"},
		{"aws_prometheus_workspace", "aps:CreateWorkspace", "AWS::APS::Workspace", "aws:amp/workspace:Workspace"},
		{"aws_grafana_workspace", "grafana:CreateWorkspace", "AWS::Grafana::Workspace", "aws:grafana/workspace:Workspace"},
		{"aws_emrserverless_application", "emr-serverless:CreateApplication", "AWS::EMRServerless::Application", "aws:emrserverless/application:Application"},
		{"aws_networkmanager_core_network", "networkmanager:CreateCoreNetwork", "AWS::NetworkManager::CoreNetwork", "aws:networkmanager/coreNetwork:CoreNetwork"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}
}

// TestRound7ExpandedCoverage spot-checks the ~24 resource types added in
// the round-7 gap sweep: SNS/Secrets Manager policy resources, Lambda
// Provisioned Concurrency/Code Signing Config, SageMaker Domain/User
// Profile, EFS Access Point/Backup Policy, FSx Backup, RDS Cluster
// Parameter Group/Global Cluster, ElastiCache User(Group), MSK
// Configuration, DocDB Subnet Group, AppConfig, EventBridge Pipes,
// CloudWatch Synthetics, Cloud Map, and Lake Formation.
func TestRound7ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_sns_topic_policy", "sns:SetTopicAttributes", "AWS::SNS::TopicPolicy", "aws:sns/topicPolicy:TopicPolicy"},
		{"aws_secretsmanager_secret_policy", "secretsmanager:PutResourcePolicy", "AWS::SecretsManager::ResourcePolicy", "aws:secretsmanager/secretPolicy:SecretPolicy"},
		{"aws_lambda_provisioned_concurrency_config", "lambda:PutProvisionedConcurrencyConfig", "", "aws:lambda/provisionedConcurrencyConfig:ProvisionedConcurrencyConfig"},
		{"aws_lambda_code_signing_config", "lambda:CreateCodeSigningConfig", "AWS::Lambda::CodeSigningConfig", "aws:lambda/codeSigningConfig:CodeSigningConfig"},
		{"aws_sagemaker_domain", "sagemaker:CreateDomain", "AWS::SageMaker::Domain", "aws:sagemaker/domain:Domain"},
		{"aws_efs_access_point", "elasticfilesystem:CreateAccessPoint", "AWS::EFS::AccessPoint", "aws:efs/accessPoint:AccessPoint"},
		{"aws_fsx_backup", "fsx:CreateBackup", "AWS::FSx::Backup", "aws:fsx/backup:Backup"},
		{"aws_rds_global_cluster", "rds:CreateGlobalCluster", "AWS::RDS::GlobalCluster", "aws:rds/globalCluster:GlobalCluster"},
		{"aws_elasticache_user", "elasticache:CreateUser", "AWS::ElastiCache::User", "aws:elasticache/user:User"},
		{"aws_msk_configuration", "kafka:CreateConfiguration", "", "aws:msk/configuration:Configuration"},
		{"aws_appconfig_application", "appconfig:CreateApplication", "AWS::AppConfig::Application", "aws:appconfig/application:Application"},
		{"aws_pipes_pipe", "pipes:CreatePipe", "AWS::Pipes::Pipe", "aws:pipes/pipe:Pipe"},
		{"aws_synthetics_canary", "synthetics:CreateCanary", "AWS::Synthetics::Canary", "aws:synthetics/canary:Canary"},
		{"aws_service_discovery_service", "servicediscovery:CreateService", "AWS::ServiceDiscovery::Service", "aws:servicediscovery/service:Service"},
		{"aws_lakeformation_permissions", "lakeformation:GrantPermissions", "AWS::LakeFormation::Permissions", "aws:lakeformation/permissions:Permissions"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}
}

// TestFullStackDemoNowFullyCovered locks in the dogfooding result: the two
// gaps found in examples/terraform/full-stack (aws_ebs_volume,
// aws_efs_file_system) are now mapped, so a scan of that exact resource set
// produces zero unmapped types.
func TestFullStackDemoNowFullyCovered(t *testing.T) {
	resources := map[string]Action{
		"aws_vpc":                     ActionAll,
		"aws_subnet":                  ActionAll,
		"aws_security_group":          ActionAll,
		"aws_instance":                ActionAll,
		"aws_ebs_volume":              ActionAll,
		"aws_s3_bucket":               ActionAll,
		"aws_db_instance":             ActionAll,
		"aws_dynamodb_table":          ActionAll,
		"aws_iam_role":                ActionAll,
		"aws_lambda_function":         ActionAll,
		"aws_lb":                      ActionAll,
		"aws_nat_gateway":             ActionAll,
		"aws_elasticache_cluster":     ActionAll,
		"aws_efs_file_system":         ActionAll,
		"aws_cloudfront_distribution": ActionAll,
	}

	result := Lookup(resources)
	if len(result.Unmapped) != 0 {
		t.Errorf("expected zero unmapped types for full-stack-demo's resource set, got %v", result.Unmapped)
	}
}

// TestRound8ExpandedCoverage spot-checks a representative sample of the ~45
// resource types added in round 8 (IoT, Route53 traffic policy/query
// logging, CodeArtifact, Config, Macie, WorkSpaces Directory, API Gateway
// v1/v2 extras, Service Catalog, IAM Identity Center permission sets,
// License Manager, EC2 Image Builder, CloudFormation, SES/SESv2,
// Organizations, Batch job definitions, Glue triggers, Transfer users,
// Pinpoint, Chatbot). Also locks in a handful of the deliberate
// cfnType == "" gaps (no real CloudFormation resource type exists) so a
// future change can't silently add a wrong guess.
func TestRound8ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_iot_certificate", "iot:CreateKeysAndCertificate", "AWS::IoT::Certificate", "aws:iot/certificate:Certificate"},
		{"aws_iot_policy_attachment", "iot:AttachPrincipalPolicy", "AWS::IoT::PolicyPrincipalAttachment", "aws:iot/policyAttachment:PolicyAttachment"},
		{"aws_iot_thing_type", "iot:CreateThingType", "AWS::IoT::ThingType", "aws:iot/thingType:ThingType"},
		{"aws_route53_traffic_policy", "route53:CreateTrafficPolicy", "", "aws:route53/trafficPolicy:TrafficPolicy"},
		{"aws_route53_query_log", "route53:CreateQueryLoggingConfig", "", "aws:route53/queryLog:QueryLog"},
		{"aws_codeartifact_repository", "codeartifact:CreateRepository", "AWS::CodeArtifact::Repository", "aws:codeartifact/repository:Repository"},
		{"aws_config_conformance_pack", "config:PutConformancePack", "AWS::Config::ConformancePack", "aws:cfg/conformancePack:ConformancePack"},
		{"aws_config_configuration_recorder", "config:PutConfigurationRecorder", "AWS::Config::ConfigurationRecorder", "aws:cfg/recorder:Recorder"},
		{"aws_macie2_account", "macie2:EnableMacie", "AWS::Macie::Session", "aws:macie2/account:Account"},
		{"aws_macie2_classification_job", "macie2:CreateClassificationJob", "", "aws:macie2/classificationJob:ClassificationJob"},
		{"aws_workspaces_directory", "workspaces:RegisterWorkspaceDirectory", "", "aws:workspaces/directory:Directory"},
		{"aws_api_gateway_usage_plan_key", "apigateway:POST", "AWS::ApiGateway::UsagePlanKey", "aws:apigateway/usagePlanKey:UsagePlanKey"},
		{"aws_apigatewayv2_authorizer", "apigateway:POST", "AWS::ApiGatewayV2::Authorizer", "aws:apigatewayv2/authorizer:Authorizer"},
		{"aws_servicecatalog_product", "servicecatalog:CreateProduct", "AWS::ServiceCatalog::CloudFormationProduct", "aws:servicecatalog/product:Product"},
		{"aws_ssoadmin_permission_set", "sso:CreatePermissionSet", "AWS::SSO::PermissionSet", "aws:ssoadmin/permissionSet:PermissionSet"},
		{"aws_licensemanager_license_configuration", "license-manager:CreateLicenseConfiguration", "", "aws:licensemanager/licenseConfiguration:LicenseConfiguration"},
		{"aws_imagebuilder_image_recipe", "imagebuilder:CreateImageRecipe", "AWS::ImageBuilder::ImageRecipe", "aws:imagebuilder/imageRecipe:ImageRecipe"},
		{"aws_cloudformation_stack_set", "cloudformation:CreateStackSet", "AWS::CloudFormation::StackSet", "aws:cloudformation/stackSet:StackSet"},
		{"aws_ses_domain_identity", "ses:VerifyDomainIdentity", "", "aws:ses/domainIdentity:DomainIdentity"},
		{"aws_sesv2_configuration_set", "ses:CreateConfigurationSet", "AWS::SES::ConfigurationSet", "aws:sesv2/configurationSet:ConfigurationSet"},
		{"aws_organizations_account", "organizations:CreateAccount", "AWS::Organizations::Account", "aws:organizations/account:Account"},
		{"aws_batch_job_definition", "batch:RegisterJobDefinition", "AWS::Batch::JobDefinition", "aws:batch/jobDefinition:JobDefinition"},
		{"aws_glue_trigger", "glue:CreateTrigger", "AWS::Glue::Trigger", "aws:glue/trigger:Trigger"},
		{"aws_transfer_user", "transfer:CreateUser", "AWS::Transfer::User", "aws:transfer/user:User"},
		{"aws_pinpoint_app", "mobiletargeting:CreateApp", "AWS::Pinpoint::App", "aws:pinpoint/app:App"},
		{"aws_chatbot_slack_channel_configuration", "chatbot:CreateSlackChannelConfiguration", "AWS::Chatbot::SlackChannelConfiguration", "aws:chatbot/slackChannelConfiguration:SlackChannelConfiguration"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Lock in the deliberate "no real CFN resource type" gaps -- if one of
	// these ever gets a wrong-guess entry added, this catches it.
	noCfnEquivalent := []string{
		"AWS::Macie::ClassificationJob",
		"AWS::WorkSpaces::Directory",
		"AWS::LicenseManager::LicenseConfiguration",
		"AWS::Route53::TrafficPolicy",
	}
	for _, cfnType := range noCfnEquivalent {
		if got, ok := cfnTypeToTerraform[cfnType]; ok {
			t.Errorf("cfnTypeToTerraform[%q] = %q, want no entry (no real CFN resource type exists)", cfnType, got)
		}
	}
}

// TestRound9ExpandedCoverage spot-checks a representative sample of the 29
// resource types added in round 9 (AppSync, MSK Connect, MWAA, Amazon
// Connect, QuickSight, SSM Patch Baseline, VPC IPAM, FIS, Global
// Accelerator, X-Ray, S3/S3 Object Lambda Access Points, Route53
// Profiles/CIDR Collection, Network Manager, Verified Permissions, DevOps
// Guru, AppStream Directory Config). Also locks in the deliberate "no
// Update action" and "no Pulumi resource" gaps so a future change can't
// silently add a wrong guess.
func TestRound9ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_appsync_resolver", "appsync:CreateResolver", "AWS::AppSync::Resolver", "aws:appsync/resolver:Resolver"},
		{"aws_appsync_datasource", "appsync:CreateDataSource", "AWS::AppSync::DataSource", "aws:appsync/dataSource:DataSource"},
		{"aws_appsync_function", "appsync:CreateFunction", "AWS::AppSync::FunctionConfiguration", "aws:appsync/function:Function"},
		{"aws_mskconnect_connector", "kafkaconnect:CreateConnector", "AWS::KafkaConnect::Connector", "aws:mskconnect/connector:Connector"},
		{"aws_mwaa_environment", "airflow:CreateEnvironment", "AWS::MWAA::Environment", "aws:mwaa/environment:Environment"},
		{"aws_connect_instance", "connect:CreateInstance", "AWS::Connect::Instance", "aws:connect/instance:Instance"},
		{"aws_connect_contact_flow", "connect:CreateContactFlow", "AWS::Connect::ContactFlow", "aws:connect/contactFlow:ContactFlow"},
		{"aws_quicksight_data_source", "quicksight:CreateDataSource", "AWS::QuickSight::DataSource", "aws:quicksight/dataSource:DataSource"},
		{"aws_quicksight_data_set", "quicksight:CreateDataSet", "AWS::QuickSight::DataSet", "aws:quicksight/dataSet:DataSet"},
		{"aws_quicksight_dashboard", "quicksight:CreateDashboard", "AWS::QuickSight::Dashboard", "aws:quicksight/dashboard:Dashboard"},
		{"aws_ssm_patch_baseline", "ssm:CreatePatchBaseline", "AWS::SSM::PatchBaseline", "aws:ssm/patchBaseline:PatchBaseline"},
		{"aws_vpc_ipam", "ec2:CreateIpam", "AWS::EC2::IPAM", "aws:ec2/vpcIpam:VpcIpam"},
		{"aws_vpc_ipam_pool", "ec2:CreateIpamPool", "AWS::EC2::IPAMPool", "aws:ec2/vpcIpamPool:VpcIpamPool"},
		{"aws_vpc_ipam_scope", "ec2:CreateIpamScope", "AWS::EC2::IPAMScope", "aws:ec2/vpcIpamScope:VpcIpamScope"},
		{"aws_fis_experiment_template", "fis:CreateExperimentTemplate", "AWS::FIS::ExperimentTemplate", "aws:fis/experimentTemplate:ExperimentTemplate"},
		{"aws_globalaccelerator_listener", "globalaccelerator:CreateListener", "AWS::GlobalAccelerator::Listener", "aws:globalaccelerator/listener:Listener"},
		{"aws_globalaccelerator_endpoint_group", "globalaccelerator:CreateEndpointGroup", "AWS::GlobalAccelerator::EndpointGroup", "aws:globalaccelerator/endpointGroup:EndpointGroup"},
		{"aws_xray_group", "xray:CreateGroup", "AWS::XRay::Group", "aws:xray/group:Group"},
		{"aws_xray_sampling_rule", "xray:CreateSamplingRule", "AWS::XRay::SamplingRule", "aws:xray/samplingRule:SamplingRule"},
		{"aws_s3_access_point", "s3:CreateAccessPoint", "AWS::S3::AccessPoint", "aws:s3/accessPoint:AccessPoint"},
		{"aws_s3control_object_lambda_access_point", "s3:CreateAccessPointForObjectLambda", "AWS::S3ObjectLambda::AccessPoint", "aws:s3control/objectLambdaAccessPoint:ObjectLambdaAccessPoint"},
		{"aws_route53profiles_profile", "route53profiles:CreateProfile", "AWS::Route53Profiles::Profile", ""},
		{"aws_route53_cidr_collection", "route53:CreateCidrCollection", "AWS::Route53::CidrCollection", "aws:route53/cidrCollection:CidrCollection"},
		{"aws_networkmanager_site", "networkmanager:CreateSite", "AWS::NetworkManager::Site", "aws:networkmanager/site:Site"},
		{"aws_networkmanager_link", "networkmanager:CreateLink", "AWS::NetworkManager::Link", "aws:networkmanager/link:Link"},
		{"aws_networkmanager_device", "networkmanager:CreateDevice", "AWS::NetworkManager::Device", "aws:networkmanager/device:Device"},
		{"aws_verifiedpermissions_policy_store", "verifiedpermissions:CreatePolicyStore", "AWS::VerifiedPermissions::PolicyStore", "aws:verifiedpermissions/policyStore:PolicyStore"},
		{"aws_devopsguru_resource_collection", "devops-guru:UpdateResourceCollection", "AWS::DevOpsGuru::ResourceCollection", "aws:devopsguru/resourceCollection:ResourceCollection"},
		{"aws_appstream_directory_config", "appstream:CreateDirectoryConfig", "AWS::AppStream::DirectoryConfig", "aws:appstream/directoryConfig:DirectoryConfig"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if c.pulumiType != "" {
				if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
					t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
				}
			}
		})
	}

	// Lock in the deliberate "no Update action exists" gaps -- immutable /
	// managed-elsewhere resources where a future change shouldn't invent one.
	noUpdateAction := []string{
		"aws_s3_access_point",
		"aws_route53profiles_profile",
	}
	for _, tfType := range noUpdateAction {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%q: no Mappings entry", tfType)
		}
		if len(entry.Update) != 0 {
			t.Errorf("%q: Update = %v, want empty (no real Update action exists)", tfType, entry.Update)
		}
	}

	// Route53 Profiles has no Pulumi classic-provider resource at all --
	// lock in the gap so a future change can't silently invent a token.
	probeTokens := []string{
		"aws:route53profiles/profile:Profile",
		"aws:route53profile/profile:Profile",
	}
	for _, tok := range probeTokens {
		if got, ok := pulumiTypeToTerraform[tok]; ok {
			t.Errorf("pulumiTypeToTerraform[%q] = %q, want no entry (no real Pulumi resource exists for Route53 Profiles)", tok, got)
		}
	}
}

// TestRound10ExpandedCoverage spot-checks the 12 resource types added in
// round 10 (Glue Workflow/Registry/Schema, SageMaker Pipeline/Model Package
// Group/Project, CloudWatch RUM App Monitor, MediaPackage v1 Channel /
// MediaPackage v2 Channel Group, IoT Authorizer/Role Alias, DMS Serverless
// Replication Config). Also locks in the deliberate "no
// UpdateModelPackageGroup action" gap so a future change can't silently
// invent one.
func TestRound10ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_glue_workflow", "glue:CreateWorkflow", "AWS::Glue::Workflow", "aws:glue/workflow:Workflow"},
		{"aws_glue_registry", "glue:CreateRegistry", "AWS::Glue::Registry", "aws:glue/registry:Registry"},
		{"aws_glue_schema", "glue:CreateSchema", "AWS::Glue::Schema", "aws:glue/schema:Schema"},
		{"aws_sagemaker_pipeline", "sagemaker:CreatePipeline", "AWS::SageMaker::Pipeline", "aws:sagemaker/pipeline:Pipeline"},
		{"aws_sagemaker_model_package_group", "sagemaker:CreateModelPackageGroup", "AWS::SageMaker::ModelPackageGroup", "aws:sagemaker/modelPackageGroup:ModelPackageGroup"},
		{"aws_sagemaker_project", "sagemaker:CreateProject", "AWS::SageMaker::Project", "aws:sagemaker/project:Project"},
		{"aws_rum_app_monitor", "rum:CreateAppMonitor", "AWS::RUM::AppMonitor", "aws:rum/appMonitor:AppMonitor"},
		{"aws_media_package_channel", "mediapackage:CreateChannel", "AWS::MediaPackage::Channel", "aws:mediapackage/channel:Channel"},
		{"aws_media_packagev2_channel_group", "mediapackagev2:CreateChannelGroup", "AWS::MediaPackageV2::ChannelGroup", "aws:mediapackagev2/channelGroup:ChannelGroup"},
		{"aws_iot_authorizer", "iot:CreateAuthorizer", "AWS::IoT::Authorizer", "aws:iot/authorizer:Authorizer"},
		{"aws_iot_role_alias", "iot:CreateRoleAlias", "AWS::IoT::RoleAlias", "aws:iot/roleAlias:RoleAlias"},
		{"aws_dms_replication_config", "dms:CreateReplicationConfig", "AWS::DMS::ReplicationConfig", "aws:dms/replicationConfig:ReplicationConfig"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// SageMaker Model Package Groups have no UpdateModelPackageGroup action
	// -- lock in the gap so a future change can't silently invent one.
	entry, ok := Mappings["aws_sagemaker_model_package_group"]
	if !ok {
		t.Fatalf("aws_sagemaker_model_package_group: no Mappings entry")
	}
	for _, a := range entry.Update {
		if a == "sagemaker:UpdateModelPackageGroup" {
			t.Errorf("aws_sagemaker_model_package_group: Update contains fabricated action sagemaker:UpdateModelPackageGroup, which does not exist in the SageMaker API")
		}
	}
}

func TestRound11ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		{"aws_amplify_branch", "amplify:CreateBranch", "AWS::Amplify::Branch", "aws:amplify/branch:Branch"},
		{"aws_budgets_budget_action", "budgets:CreateBudgetAction", "AWS::Budgets::BudgetsAction", "aws:budgets/budgetAction:BudgetAction"},
		{"aws_codepipeline_webhook", "codepipeline:PutWebhook", "AWS::CodePipeline::Webhook", "aws:codepipeline/webhook:Webhook"},
		{"aws_cur_report_definition", "cur:PutReportDefinition", "AWS::CUR::ReportDefinition", "aws:cur/reportDefinition:ReportDefinition"},
		{"aws_elastic_beanstalk_application_version", "elasticbeanstalk:CreateApplicationVersion", "AWS::ElasticBeanstalk::ApplicationVersion", "aws:elasticbeanstalk/applicationVersion:ApplicationVersion"},
		{"aws_elastic_beanstalk_configuration_template", "elasticbeanstalk:CreateConfigurationTemplate", "AWS::ElasticBeanstalk::ConfigurationTemplate", "aws:elasticbeanstalk/configurationTemplate:ConfigurationTemplate"},
		{"aws_globalaccelerator_cross_account_attachment", "globalaccelerator:CreateCrossAccountAttachment", "AWS::GlobalAccelerator::CrossAccountAttachment", "aws:globalaccelerator/crossAccountAttachment:CrossAccountAttachment"},
		{"aws_bedrockagent_agent", "bedrock:CreateAgent", "AWS::Bedrock::Agent", "aws:bedrock/agentAgent:AgentAgent"},
		{"aws_bedrockagent_knowledge_base", "bedrock:CreateKnowledgeBase", "AWS::Bedrock::KnowledgeBase", "aws:bedrock/agentKnowledgeBase:AgentKnowledgeBase"},
		{"aws_bedrock_guardrail", "bedrock:CreateGuardrail", "AWS::Bedrock::Guardrail", "aws:bedrock/guardrail:Guardrail"},
		{"aws_bedrock_custom_model", "bedrock:CreateModelCustomizationJob", "", "aws:bedrock/customModel:CustomModel"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Bedrock Custom Model has no CFN resource type at all -- lock in the gap
	// so nobody adds a fabricated "AWS::Bedrock::CustomModel" entry later.
	if got, ok := cfnTypeToTerraform["AWS::Bedrock::CustomModel"]; ok {
		t.Errorf("AWS::Bedrock::CustomModel should not be mapped (no such CFN resource type exists), got %q", got)
	}

	// Custom Model has no CreateCustomModel/UpdateCustomModel action -- lock
	// in the gap so a future change can't silently invent one.
	entry, ok := Mappings["aws_bedrock_custom_model"]
	if !ok {
		t.Fatalf("aws_bedrock_custom_model: no Mappings entry")
	}
	for _, a := range append(append([]string{}, entry.Create...), entry.Update...) {
		if a == "bedrock:CreateCustomModel" || a == "bedrock:UpdateCustomModel" {
			t.Errorf("aws_bedrock_custom_model: contains fabricated action %q, which does not exist in the Bedrock API", a)
		}
	}

	// CodePipeline Webhook has no single-webhook Get action, only ListWebhooks
	// -- lock in the gap so a future change can't silently invent
	// "codepipeline:GetWebhook".
	entry, ok = Mappings["aws_codepipeline_webhook"]
	if !ok {
		t.Fatalf("aws_codepipeline_webhook: no Mappings entry")
	}
	for _, a := range entry.Read {
		if a == "codepipeline:GetWebhook" {
			t.Errorf("aws_codepipeline_webhook: Read contains fabricated action codepipeline:GetWebhook, which does not exist in the CodePipeline API")
		}
	}
}

func TestRound12ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		{"aws_bedrockagent_agent_alias", "bedrock:CreateAgentAlias", "AWS::Bedrock::AgentAlias", "aws:bedrock/agentAgentAlias:AgentAgentAlias"},
		{"aws_bedrockagent_agent_action_group", "bedrock:CreateAgentActionGroup", "", "aws:bedrock/agentAgentActionGroup:AgentAgentActionGroup"},
		{"aws_bedrockagent_data_source", "bedrock:CreateDataSource", "AWS::Bedrock::DataSource", "aws:bedrock/agentDataSource:AgentDataSource"},
		{"aws_bedrockagent_flow", "bedrock:CreateFlow", "AWS::Bedrock::Flow", "aws:bedrock/agentFlow:AgentFlow"},
		{"aws_bedrockagent_prompt", "bedrock:CreatePrompt", "AWS::Bedrock::Prompt", "aws:bedrock/agentPrompt:AgentPrompt"},
		{"aws_bedrock_guardrail_version", "bedrock:CreateGuardrailVersion", "AWS::Bedrock::GuardrailVersion", "aws:bedrock/guardrailVersion:GuardrailVersion"},
		{"aws_apprunner_connection", "apprunner:CreateConnection", "", "aws:apprunner/connection:Connection"},
		{"aws_backup_report_plan", "backup:CreateReportPlan", "AWS::Backup::ReportPlan", "aws:backup/reportPlan:ReportPlan"},
		{"aws_lakeformation_data_cells_filter", "lakeformation:CreateDataCellsFilter", "AWS::LakeFormation::DataCellsFilter", "aws:lakeformation/dataCellsFilter:DataCellsFilter"},
		{"aws_vpclattice_target_group", "vpc-lattice:CreateTargetGroup", "AWS::VpcLattice::TargetGroup", "aws:vpclattice/targetGroup:TargetGroup"},
		{"aws_inspector2_filter", "inspector2:CreateFilter", "", "aws:inspector2/filter:Filter"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Bedrock Agent Action Group, App Runner Connection, and Inspector2
	// Filter all have no CloudFormation resource type at all -- lock in the
	// gaps so nobody adds a fabricated CFN entry later.
	noCfnTypes := []string{
		"AWS::Bedrock::AgentActionGroup",
		"AWS::AppRunner::Connection",
		"AWS::InspectorV2::Filter",
	}
	for _, ct := range noCfnTypes {
		if got, ok := cfnTypeToTerraform[ct]; ok {
			t.Errorf("%s should not be mapped (no such CFN resource type exists), got %q", ct, got)
		}
	}

	// Bedrock Guardrail Version is an immutable version snapshot -- there is
	// no UpdateGuardrailVersion action. Lock in the gap so a future change
	// can't silently invent one.
	entry, ok := Mappings["aws_bedrock_guardrail_version"]
	if !ok {
		t.Fatalf("aws_bedrock_guardrail_version: no Mappings entry")
	}
	if len(entry.Update) != 0 {
		t.Errorf("aws_bedrock_guardrail_version: expected empty Update (immutable version), got %v", entry.Update)
	}

	// App Runner Connection has no DescribeConnection/UpdateConnection
	// action -- lock in the gap so a future change can't silently invent
	// "apprunner:DescribeConnection" or "apprunner:UpdateConnection".
	entry, ok = Mappings["aws_apprunner_connection"]
	if !ok {
		t.Fatalf("aws_apprunner_connection: no Mappings entry")
	}
	for _, a := range append(append([]string{}, entry.Read...), entry.Update...) {
		if a == "apprunner:DescribeConnection" || a == "apprunner:UpdateConnection" {
			t.Errorf("aws_apprunner_connection: contains fabricated action %q, which does not exist in the App Runner API", a)
		}
	}

	// Inspector2 Filter has no GetFilter/DescribeFilter action, only
	// ListFilters -- lock in the gap.
	entry, ok = Mappings["aws_inspector2_filter"]
	if !ok {
		t.Fatalf("aws_inspector2_filter: no Mappings entry")
	}
	for _, a := range entry.Read {
		if a == "inspector2:GetFilter" || a == "inspector2:DescribeFilter" {
			t.Errorf("aws_inspector2_filter: Read contains fabricated action %q, which does not exist in the Inspector2 API", a)
		}
	}
}

func TestRound13ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		{"aws_vpclattice_listener", "vpc-lattice:CreateListener", "AWS::VpcLattice::Listener", "aws:vpclattice/listener:Listener"},
		{"aws_vpclattice_listener_rule", "vpc-lattice:CreateRule", "AWS::VpcLattice::Rule", "aws:vpclattice/listenerRule:ListenerRule"},
		{"aws_vpclattice_target_group_attachment", "vpc-lattice:RegisterTargets", "", "aws:vpclattice/targetGroupAttachment:TargetGroupAttachment"},
		{"aws_fsx_ontap_storage_virtual_machine", "fsx:CreateStorageVirtualMachine", "AWS::FSx::StorageVirtualMachine", "aws:fsx/ontapStorageVirtualMachine:OntapStorageVirtualMachine"},
		{"aws_fsx_ontap_volume", "fsx:CreateVolume", "AWS::FSx::Volume", "aws:fsx/ontapVolume:OntapVolume"},
		{"aws_fsx_openzfs_volume", "fsx:CreateVolume", "", "aws:fsx/openZfsVolume:OpenZfsVolume"},
		{"aws_backup_vault_policy", "backup:PutBackupVaultAccessPolicy", "", "aws:backup/vaultPolicy:VaultPolicy"},
		{"aws_apprunner_vpc_connector", "apprunner:CreateVpcConnector", "AWS::AppRunner::VpcConnector", "aws:apprunner/vpcConnector:VpcConnector"},
		{"aws_redshiftserverless_snapshot", "redshift-serverless:CreateSnapshot", "AWS::RedshiftServerless::Snapshot", "aws:redshiftserverless/snapshot:Snapshot"},
		{"aws_redshiftserverless_usage_limit", "redshift-serverless:CreateUsageLimit", "", "aws:redshiftserverless/usageLimit:UsageLimit"},
		{"aws_route53_resolver_firewall_rule_group", "route53resolver:CreateFirewallRuleGroup", "AWS::Route53Resolver::FirewallRuleGroup", "aws:route53/resolverFirewallRuleGroup:ResolverFirewallRuleGroup"},
		{"aws_route53_resolver_firewall_rule_group_association", "route53resolver:AssociateFirewallRuleGroup", "AWS::Route53Resolver::FirewallRuleGroupAssociation", "aws:route53/resolverFirewallRuleGroupAssociation:ResolverFirewallRuleGroupAssociation"},
		{"aws_route53_resolver_firewall_domain_list", "route53resolver:CreateFirewallDomainList", "AWS::Route53Resolver::FirewallDomainList", "aws:route53/resolverFirewallDomainList:ResolverFirewallDomainList"},
		{"aws_route53_resolver_firewall_rule", "route53resolver:CreateFirewallRule", "", "aws:route53/resolverFirewallRule:ResolverFirewallRule"},
		{"aws_route53_resolver_query_log_config", "route53resolver:CreateResolverQueryLogConfig", "AWS::Route53Resolver::ResolverQueryLoggingConfig", "aws:route53/resolverQueryLogConfig:ResolverQueryLogConfig"},
		{"aws_route53_resolver_query_log_config_association", "route53resolver:AssociateResolverQueryLogConfig", "AWS::Route53Resolver::ResolverQueryLoggingConfigAssociation", "aws:route53/resolverQueryLogConfigAssociation:ResolverQueryLogConfigAssociation"},
		{"aws_cloudfront_vpc_origin", "cloudfront:CreateVpcOrigin", "AWS::CloudFront::VpcOrigin", "aws:cloudfront/vpcOrigin:VpcOrigin"},
		{"aws_s3tables_table_bucket", "s3tables:CreateTableBucket", "AWS::S3Tables::TableBucket", "aws:s3tables/tableBucket:TableBucket"},
		{"aws_s3tables_namespace", "s3tables:CreateNamespace", "AWS::S3Tables::Namespace", "aws:s3tables/namespace:Namespace"},
		{"aws_s3tables_table", "s3tables:CreateTable", "AWS::S3Tables::Table", "aws:s3tables/table:Table"},
		{"aws_datazone_domain", "datazone:CreateDomain", "AWS::DataZone::Domain", "aws:datazone/domain:Domain"},
		{"aws_datazone_project", "datazone:CreateProject", "AWS::DataZone::Project", "aws:datazone/project:Project"},
		{"aws_resourceexplorer2_index", "resource-explorer-2:CreateIndex", "AWS::ResourceExplorer2::Index", "aws:resourceexplorer/index:Index"},
		{"aws_resourceexplorer2_view", "resource-explorer-2:CreateView", "AWS::ResourceExplorer2::View", "aws:resourceexplorer/view:View"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// aws_fsx_ontap_volume and aws_fsx_openzfs_volume go through the exact
	// same generic fsx:*Volume API -- lock in that both ActionSets are
	// identical so nobody "fixes" one into a fabricated per-engine action.
	ontapVol, ok := Mappings["aws_fsx_ontap_volume"]
	if !ok {
		t.Fatalf("aws_fsx_ontap_volume: no Mappings entry")
	}
	openzfsVol, ok := Mappings["aws_fsx_openzfs_volume"]
	if !ok {
		t.Fatalf("aws_fsx_openzfs_volume: no Mappings entry")
	}
	if strings.Join(ontapVol.Create, ",") != strings.Join(openzfsVol.Create, ",") ||
		strings.Join(ontapVol.Delete, ",") != strings.Join(openzfsVol.Delete, ",") {
		t.Errorf("aws_fsx_ontap_volume and aws_fsx_openzfs_volume should share identical Create/Delete actions (same underlying fsx: API), got %v vs %v", ontapVol, openzfsVol)
	}

	// Route53 Resolver's individual DNS Firewall rule has no CloudFormation
	// resource type at all -- lock in the gap so nobody adds a fabricated
	// CFN entry later.
	noCfnTypes := []string{
		"AWS::Route53Resolver::FirewallRule",
		"AWS::VpcLattice::TargetGroupAttachment",
		"AWS::Backup::VaultPolicy",
		"AWS::RedshiftServerless::UsageLimit",
	}
	for _, ct := range noCfnTypes {
		if got, ok := cfnTypeToTerraform[ct]; ok {
			t.Errorf("%s should not be mapped (no such CFN resource type exists), got %q", ct, got)
		}
	}

	// App Runner VPC Connector has no UpdateVpcConnector/DescribeVpcConnector
	// mutation action -- it's immutable once created, only tags can change.
	// Lock in the gap so a future change can't silently invent
	// "apprunner:UpdateVpcConnector".
	vpcConnector, ok := Mappings["aws_apprunner_vpc_connector"]
	if !ok {
		t.Fatalf("aws_apprunner_vpc_connector: no Mappings entry")
	}
	for _, a := range vpcConnector.Update {
		if a == "apprunner:UpdateVpcConnector" {
			t.Errorf("aws_apprunner_vpc_connector: Update contains fabricated action %q, which does not exist in the App Runner API", a)
		}
	}
}

func TestRound14ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		{"aws_cognito_user_pool_client", "cognito-idp:CreateUserPoolClient", "AWS::Cognito::UserPoolClient", "aws:cognito/userPoolClient:UserPoolClient"},
		{"aws_cognito_user_pool_domain", "cognito-idp:CreateUserPoolDomain", "AWS::Cognito::UserPoolDomain", "aws:cognito/userPoolDomain:UserPoolDomain"},
		{"aws_cognito_identity_provider", "cognito-idp:CreateIdentityProvider", "AWS::Cognito::UserPoolIdentityProvider", "aws:cognito/identityProvider:IdentityProvider"},
		{"aws_cognito_resource_server", "cognito-idp:CreateResourceServer", "AWS::Cognito::UserPoolResourceServer", "aws:cognito/resourceServer:ResourceServer"},
		{"aws_cognito_user_group", "cognito-idp:CreateGroup", "AWS::Cognito::UserPoolGroup", "aws:cognito/userGroup:UserGroup"},
		{"aws_cognito_identity_pool_roles_attachment", "cognito-identity:SetIdentityPoolRoles", "AWS::Cognito::IdentityPoolRoleAttachment", "aws:cognito/identityPoolRoleAttachment:IdentityPoolRoleAttachment"},
		{"aws_glue_connection", "glue:CreateConnection", "AWS::Glue::Connection", "aws:glue/connection:Connection"},
		{"aws_glue_classifier", "glue:CreateClassifier", "AWS::Glue::Classifier", "aws:glue/classifier:Classifier"},
		{"aws_glue_security_configuration", "glue:CreateSecurityConfiguration", "AWS::Glue::SecurityConfiguration", "aws:glue/securityConfiguration:SecurityConfiguration"},
		{"aws_glue_data_catalog_encryption_settings", "glue:PutDataCatalogEncryptionSettings", "AWS::Glue::DataCatalogEncryptionSettings", "aws:glue/dataCatalogEncryptionSettings:DataCatalogEncryptionSettings"},
		{"aws_glue_dev_endpoint", "glue:CreateDevEndpoint", "AWS::Glue::DevEndpoint", "aws:glue/devEndpoint:DevEndpoint"},
		{"aws_securityhub_member", "securityhub:CreateMembers", "", "aws:securityhub/member:Member"},
		{"aws_securityhub_standards_subscription", "securityhub:BatchEnableStandards", "AWS::SecurityHub::Standard", "aws:securityhub/standardsSubscription:StandardsSubscription"},
		{"aws_securityhub_action_target", "securityhub:CreateActionTarget", "", "aws:securityhub/actionTarget:ActionTarget"},
		{"aws_securityhub_insight", "securityhub:CreateInsight", "AWS::SecurityHub::Insight", "aws:securityhub/insight:Insight"},
		{"aws_securityhub_organization_admin_account", "securityhub:EnableOrganizationAdminAccount", "", "aws:securityhub/organizationAdminAccount:OrganizationAdminAccount"},
		{"aws_securityhub_finding_aggregator", "securityhub:CreateFindingAggregator", "AWS::SecurityHub::FindingAggregator", "aws:securityhub/findingAggregator:FindingAggregator"},
		{"aws_securityhub_product_subscription", "securityhub:EnableImportFindingsForProduct", "AWS::SecurityHub::ProductSubscription", "aws:securityhub/productSubscription:ProductSubscription"},
		{"aws_sagemaker_notebook_instance_lifecycle_configuration", "sagemaker:CreateNotebookInstanceLifecycleConfig", "AWS::SageMaker::NotebookInstanceLifecycleConfig", "aws:sagemaker/notebookInstanceLifecycleConfiguration:NotebookInstanceLifecycleConfiguration"},
		{"aws_sagemaker_code_repository", "sagemaker:CreateCodeRepository", "AWS::SageMaker::CodeRepository", "aws:sagemaker/codeRepository:CodeRepository"},
		{"aws_sagemaker_feature_group", "sagemaker:CreateFeatureGroup", "AWS::SageMaker::FeatureGroup", "aws:sagemaker/featureGroup:FeatureGroup"},
		{"aws_sagemaker_app", "sagemaker:CreateApp", "AWS::SageMaker::App", "aws:sagemaker/app:App"},
		{"aws_sagemaker_app_image_config", "sagemaker:CreateAppImageConfig", "AWS::SageMaker::AppImageConfig", "aws:sagemaker/appImageConfig:AppImageConfig"},
		{"aws_sagemaker_image", "sagemaker:CreateImage", "AWS::SageMaker::Image", "aws:sagemaker/image:Image"},
		{"aws_sagemaker_image_version", "sagemaker:CreateImageVersion", "AWS::SageMaker::ImageVersion", "aws:sagemaker/imageVersion:ImageVersion"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// aws_securityhub_member, aws_securityhub_action_target, and
	// aws_securityhub_organization_admin_account have NO CloudFormation
	// resource type -- lock in the gap so nobody adds a fabricated CFN
	// entry later.
	noCfnTypes := []string{
		"AWS::SecurityHub::Member",
		"AWS::SecurityHub::ActionTarget",
		"AWS::SecurityHub::OrganizationAdminAccount",
	}
	for _, ct := range noCfnTypes {
		if got, ok := cfnTypeToTerraform[ct]; ok {
			t.Errorf("%s should not be mapped (no such CFN resource type exists), got %q", ct, got)
		}
	}

	// Several of these resources are immutable or update-free by design --
	// lock in the empty Update sets so nobody "fixes" them into a
	// fabricated action later.
	noUpdateTypes := []string{
		"aws_glue_security_configuration",
		"aws_securityhub_standards_subscription",
		"aws_securityhub_organization_admin_account",
		"aws_securityhub_product_subscription",
		"aws_sagemaker_app",
	}
	for _, tfType := range noUpdateTypes {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		if len(entry.Update) != 0 {
			t.Errorf("%s: expected empty Update (no real update API), got %v", tfType, entry.Update)
		}
	}

	// aws_cognito_user_group's real IAM actions are the generic
	// "Group" ones, not "UserGroup" -- lock in the gap so nobody
	// "fixes" this into fabricated aws_cognito_user_group-named actions.
	userGroup, ok := Mappings["aws_cognito_user_group"]
	if !ok {
		t.Fatalf("aws_cognito_user_group: no Mappings entry")
	}
	for _, a := range userGroup.Create {
		if strings.Contains(a, "UserGroup") {
			t.Errorf("aws_cognito_user_group: Create contains fabricated action %q (real action is cognito-idp:CreateGroup)", a)
		}
	}
}

func TestRound15ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		{"aws_securityhub_automation_rule", "securityhub:CreateAutomationRule", "AWS::SecurityHub::AutomationRule", "aws:securityhub/automationRule:AutomationRule"},
		{"aws_securityhub_configuration_policy", "securityhub:CreateConfigurationPolicy", "AWS::SecurityHub::ConfigurationPolicy", "aws:securityhub/configurationPolicy:ConfigurationPolicy"},
		{"aws_securityhub_configuration_policy_association", "securityhub:StartConfigurationPolicyAssociation", "AWS::SecurityHub::PolicyAssociation", "aws:securityhub/configurationPolicyAssociation:ConfigurationPolicyAssociation"},
		{"aws_securityhub_invite_accepter", "securityhub:AcceptInvitation", "", "aws:securityhub/inviteAccepter:InviteAccepter"},
		{"aws_securityhub_organization_configuration", "securityhub:UpdateOrganizationConfiguration", "AWS::SecurityHub::OrganizationConfiguration", "aws:securityhub/organizationConfiguration:OrganizationConfiguration"},
		{"aws_securityhub_standards_control", "securityhub:UpdateStandardsControl", "AWS::SecurityHub::SecurityControl", "aws:securityhub/standardsControl:StandardsControl"},
		{"aws_securityhub_standards_control_association", "securityhub:BatchUpdateStandardsControlAssociations", "", "aws:securityhub/standardsControlAssociation:StandardsControlAssociation"},
		{"aws_securityhub_account_v2", "securityhub:EnableSecurityHubV2", "AWS::SecurityHub::HubV2", "aws:securityhub/accountV2:AccountV2"},
		{"aws_securityhub_aggregator_v2", "securityhub:CreateAggregatorV2", "AWS::SecurityHub::AggregatorV2", "aws:securityhub/aggregatorV2:AggregatorV2"},
		{"aws_securityhub_automation_rule_v2", "securityhub:CreateAutomationRuleV2", "AWS::SecurityHub::AutomationRuleV2", "aws:securityhub/automationRuleV2:AutomationRuleV2"},
		{"aws_securityhub_connector_v2", "securityhub:CreateConnectorV2", "AWS::SecurityHub::ConnectorV2", "aws:securityhub/connectorV2:ConnectorV2"},
		{"aws_securityhub_feature_v2", "securityhub:EnableSecurityHubFeatureV2", "", "aws:securityhub/featureV2:FeatureV2"},
		{"aws_kms_key_policy", "kms:PutKeyPolicy", "", "aws:kms/keyPolicy:KeyPolicy"},
		{"aws_kms_external_key", "kms:CreateKey", "", "aws:kms/externalKey:ExternalKey"},
		{"aws_kms_replica_key", "kms:ReplicateKey", "", "aws:kms/replicaKey:ReplicaKey"},
		{"aws_kms_replica_external_key", "kms:ReplicateKey", "", "aws:kms/replicaExternalKey:ReplicaExternalKey"},
		{"aws_ecrpublic_repository", "ecr-public:CreateRepository", "AWS::ECR::PublicRepository", "aws:ecrpublic/repository:Repository"},
		{"aws_ecrpublic_repository_policy", "ecr-public:SetRepositoryPolicy", "", "aws:ecrpublic/repositoryPolicy:RepositoryPolicy"},
		{"aws_ecr_repository_policy", "ecr:SetRepositoryPolicy", "", "aws:ecr/repositoryPolicy:RepositoryPolicy"},
		{"aws_ecr_pull_through_cache_rule", "ecr:CreatePullThroughCacheRule", "AWS::ECR::PullThroughCacheRule", "aws:ecr/pullThroughCacheRule:PullThroughCacheRule"},
		{"aws_ecr_registry_scanning_configuration", "ecr:PutRegistryScanningConfiguration", "AWS::ECR::RegistryScanningConfiguration", "aws:ecr/registryScanningConfiguration:RegistryScanningConfiguration"},
		{"aws_ecr_replication_configuration", "ecr:PutReplicationConfiguration", "AWS::ECR::ReplicationConfiguration", "aws:ecr/replicationConfiguration:ReplicationConfiguration"},
		{"aws_efs_file_system_policy", "elasticfilesystem:PutFileSystemPolicy", "", "aws:efs/fileSystemPolicy:FileSystemPolicy"},
		{"aws_efs_replication_configuration", "elasticfilesystem:CreateReplicationConfiguration", "", "aws:efs/replicationConfiguration:ReplicationConfiguration"},
		{"aws_cloudwatch_log_resource_policy", "logs:PutResourcePolicy", "AWS::Logs::ResourcePolicy", "aws:cloudwatch/logResourcePolicy:LogResourcePolicy"},
		{"aws_cloudwatch_log_destination", "logs:PutDestination", "AWS::Logs::Destination", "aws:cloudwatch/logDestination:LogDestination"},
		{"aws_cloudwatch_log_destination_policy", "logs:PutDestinationPolicy", "", "aws:cloudwatch/logDestinationPolicy:LogDestinationPolicy"},
		{"aws_cloudwatch_event_bus_policy", "events:PutPermission", "AWS::Events::EventBusPolicy", "aws:cloudwatch/eventBusPolicy:EventBusPolicy"},
		{"aws_cloudwatch_event_archive", "events:CreateArchive", "AWS::Events::Archive", "aws:cloudwatch/eventArchive:EventArchive"},
		{"aws_cloudwatch_event_connection", "events:CreateConnection", "AWS::Events::Connection", "aws:cloudwatch/eventConnection:EventConnection"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Round 15 bug fix: the old key "aws_ecr_public_repository" (extra
	// underscore) never matched the real Terraform resource type and must
	// not silently come back.
	if _, ok := Mappings["aws_ecr_public_repository"]; ok {
		t.Errorf(`Mappings still has the typo'd key "aws_ecr_public_repository" -- the real Terraform type is "aws_ecrpublic_repository"`)
	}

	// Several of these resources are immutable, no-op-delete, or
	// update-free by design -- lock in the empty sets so nobody "fixes"
	// them into a fabricated action later.
	noUpdateTypes := []string{
		"aws_securityhub_invite_accepter",
		"aws_securityhub_organization_admin_account", // pre-existing, unrelated to this round
		"aws_securityhub_account_v2",
		"aws_efs_replication_configuration",
	}
	for _, tfType := range noUpdateTypes {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		if len(entry.Update) != 0 {
			t.Errorf("%s: expected empty Update (no real update API), got %v", tfType, entry.Update)
		}
	}

	noDeleteTypes := []string{
		"aws_securityhub_standards_control",
		"aws_securityhub_standards_control_association",
		"aws_cloudwatch_log_destination_policy",
	}
	for _, tfType := range noDeleteTypes {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		if len(entry.Delete) != 0 {
			t.Errorf("%s: expected empty Delete (real API has no delete/reset action, Terraform delete is a no-op), got %v", tfType, entry.Delete)
		}
	}

	// aws_securityhub_organization_configuration is a singleton: Create,
	// Update, and Delete all resolve to the same UpdateOrganizationConfiguration
	// action -- lock this in so nobody "fixes" Delete into a fabricated
	// dedicated delete action.
	orgConfig, ok := Mappings["aws_securityhub_organization_configuration"]
	if !ok {
		t.Fatalf("aws_securityhub_organization_configuration: no Mappings entry")
	}
	if len(orgConfig.Delete) != 1 || orgConfig.Delete[0] != "securityhub:UpdateOrganizationConfiguration" {
		t.Errorf("aws_securityhub_organization_configuration: expected Delete to be exactly [securityhub:UpdateOrganizationConfiguration], got %v", orgConfig.Delete)
	}

	// aws_cloudwatch_event_connection must NOT carry iam:PassRole -- unlike
	// many other AWS resources that assume a role, EventBridge Connections
	// hold their own auth parameters (API key/basic/OAuth), not an IAM role.
	// Lock in the gap so nobody adds a fabricated PassRole grant later.
	conn, ok := Mappings["aws_cloudwatch_event_connection"]
	if !ok {
		t.Fatalf("aws_cloudwatch_event_connection: no Mappings entry")
	}
	for _, a := range conn.Create {
		if a == "iam:PassRole" {
			t.Errorf("aws_cloudwatch_event_connection: Create should not include iam:PassRole (Connections hold their own auth parameters, not an IAM role)")
		}
	}
}

func TestRound16ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		{"aws_config_configuration_aggregator", "config:PutConfigurationAggregator", "AWS::Config::ConfigurationAggregator", "aws:cfg/configurationAggregator:ConfigurationAggregator"},
		{"aws_config_aggregate_authorization", "config:PutAggregationAuthorization", "AWS::Config::AggregationAuthorization", "aws:cfg/aggregateAuthorization:AggregateAuthorization"},
		{"aws_config_remediation_configuration", "config:PutRemediationConfigurations", "AWS::Config::RemediationConfiguration", "aws:cfg/remediationConfiguration:RemediationConfiguration"},
		{"aws_config_organization_managed_rule", "config:PutOrganizationConfigRule", "AWS::Config::OrganizationConfigRule", "aws:cfg/organizationManagedRule:OrganizationManagedRule"},
		{"aws_config_organization_custom_rule", "config:PutOrganizationConfigRule", "", "aws:cfg/organizationCustomRule:OrganizationCustomRule"},
		{"aws_config_organization_custom_policy_rule", "config:PutOrganizationConfigRule", "", "aws:cfg/organizationCustomPolicyRule:OrganizationCustomPolicyRule"},
		{"aws_config_retention_configuration", "config:PutRetentionConfiguration", "", "aws:cfg/retentionConfiguration:RetentionConfiguration"},
		{"aws_sfn_alias", "states:CreateStateMachineAlias", "AWS::StepFunctions::StateMachineAlias", "aws:sfn/alias:Alias"},
		{"aws_wafv2_api_key", "wafv2:CreateAPIKey", "", "aws:wafv2/apiKey:ApiKey"},
		{"aws_wafv2_ip_set", "wafv2:CreateIPSet", "AWS::WAFv2::IPSet", "aws:wafv2/ipSet:IpSet"},
		{"aws_wafv2_regex_pattern_set", "wafv2:CreateRegexPatternSet", "AWS::WAFv2::RegexPatternSet", "aws:wafv2/regexPatternSet:RegexPatternSet"},
		{"aws_wafv2_web_acl_association", "wafv2:AssociateWebACL", "AWS::WAFv2::WebACLAssociation", "aws:wafv2/webAclAssociation:WebAclAssociation"},
		{"aws_wafv2_web_acl_logging_configuration", "wafv2:PutLoggingConfiguration", "AWS::WAFv2::LoggingConfiguration", "aws:wafv2/webAclLoggingConfiguration:WebAclLoggingConfiguration"},
		{"aws_wafv2_web_acl_rule", "wafv2:UpdateWebACL", "", "aws:wafv2/webAclRule:WebAclRule"},
		{"aws_wafv2_web_acl_rule_group_association", "wafv2:UpdateWebACL", "", "aws:wafv2/webAclRuleGroupAssociation:WebAclRuleGroupAssociation"},
		{"aws_ec2_transit_gateway_peering_attachment", "ec2:CreateTransitGatewayPeeringAttachment", "AWS::EC2::TransitGatewayPeeringAttachment", "aws:ec2transitgateway/peeringAttachment:PeeringAttachment"},
		{"aws_ec2_transit_gateway_peering_attachment_accepter", "ec2:AcceptTransitGatewayPeeringAttachment", "", "aws:ec2transitgateway/peeringAttachmentAccepter:PeeringAttachmentAccepter"},
		{"aws_ec2_transit_gateway_vpc_attachment_accepter", "ec2:AcceptTransitGatewayVpcAttachment", "", "aws:ec2transitgateway/vpcAttachmentAccepter:VpcAttachmentAccepter"},
		{"aws_ec2_transit_gateway_route_table_association", "ec2:AssociateTransitGatewayRouteTable", "AWS::EC2::TransitGatewayRouteTableAssociation", "aws:ec2transitgateway/routeTableAssociation:RouteTableAssociation"},
		{"aws_ec2_transit_gateway_route_table_propagation", "ec2:EnableTransitGatewayRouteTablePropagation", "AWS::EC2::TransitGatewayRouteTablePropagation", "aws:ec2transitgateway/routeTablePropagation:RouteTablePropagation"},
		{"aws_ec2_transit_gateway_multicast_domain", "ec2:CreateTransitGatewayMulticastDomain", "AWS::EC2::TransitGatewayMulticastDomain", "aws:ec2transitgateway/multicastDomain:MulticastDomain"},
		{"aws_ec2_transit_gateway_multicast_domain_association", "ec2:AssociateTransitGatewayMulticastDomain", "AWS::EC2::TransitGatewayMulticastDomainAssociation", "aws:ec2transitgateway/multicastDomainAssociation:MulticastDomainAssociation"},
		{"aws_ec2_transit_gateway_connect", "ec2:CreateTransitGatewayConnect", "AWS::EC2::TransitGatewayConnect", "aws:ec2transitgateway/connect:Connect"},
		{"aws_ec2_transit_gateway_connect_peer", "ec2:CreateTransitGatewayConnectPeer", "AWS::EC2::TransitGatewayConnectPeer", "aws:ec2transitgateway/connectPeer:ConnectPeer"},
		{"aws_dx_gateway", "directconnect:CreateDirectConnectGateway", "AWS::DirectConnect::DirectConnectGateway", "aws:directconnect/gateway:Gateway"},
		{"aws_dx_gateway_association", "directconnect:CreateDirectConnectGatewayAssociation", "AWS::DirectConnect::DirectConnectGatewayAssociation", "aws:directconnect/gatewayAssociation:GatewayAssociation"},
		{"aws_dx_gateway_association_proposal", "directconnect:CreateDirectConnectGatewayAssociationProposal", "", "aws:directconnect/gatewayAssociationProposal:GatewayAssociationProposal"},
		{"aws_dx_private_virtual_interface", "directconnect:CreatePrivateVirtualInterface", "AWS::DirectConnect::PrivateVirtualInterface", "aws:directconnect/privateVirtualInterface:PrivateVirtualInterface"},
		{"aws_dx_public_virtual_interface", "directconnect:CreatePublicVirtualInterface", "AWS::DirectConnect::PublicVirtualInterface", "aws:directconnect/publicVirtualInterface:PublicVirtualInterface"},
		{"aws_dx_transit_virtual_interface", "directconnect:CreateTransitVirtualInterface", "AWS::DirectConnect::TransitVirtualInterface", "aws:directconnect/transitVirtualInterface:TransitVirtualInterface"},
		{"aws_dx_lag", "directconnect:CreateLag", "AWS::DirectConnect::Lag", "aws:directconnect/linkAggregationGroup:LinkAggregationGroup"},
		{"aws_dx_bgp_peer", "directconnect:CreateBGPPeer", "", "aws:directconnect/bgpPeer:BgpPeer"},
		{"aws_dx_connection_association", "directconnect:AssociateConnectionWithLag", "", "aws:directconnect/connectionAssociation:ConnectionAssociation"},
		{"aws_dx_connection_confirmation", "directconnect:ConfirmConnection", "", "aws:directconnect/connectionConfirmation:ConnectionConfirmation"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// The three organization-rule variants all resolve to the SAME
	// underlying config:PutOrganizationConfigRule/DeleteOrganizationConfigRule
	// actions -- lock this in so nobody "fixes" one of them into a
	// fabricated distinct action later.
	for _, tfType := range []string{"aws_config_organization_managed_rule", "aws_config_organization_custom_rule", "aws_config_organization_custom_policy_rule"} {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		if len(entry.Delete) != 1 || entry.Delete[0] != "config:DeleteOrganizationConfigRule" {
			t.Errorf("%s: expected Delete to be exactly [config:DeleteOrganizationConfigRule], got %v", tfType, entry.Delete)
		}
	}

	// Several of these resources are immutable, no-op-delete, or
	// update-free by design -- lock in the empty sets so nobody "fixes"
	// them into a fabricated action later.
	noUpdateTypes := []string{
		"aws_wafv2_api_key",
		"aws_wafv2_web_acl_association",
		"aws_ec2_transit_gateway_route_table_association",
		"aws_ec2_transit_gateway_route_table_propagation",
		"aws_ec2_transit_gateway_multicast_domain_association",
		"aws_dx_gateway_association_proposal",
		"aws_dx_bgp_peer",
		"aws_dx_connection_association",
		"aws_dx_connection_confirmation",
	}
	for _, tfType := range noUpdateTypes {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		if len(entry.Update) != 0 {
			t.Errorf("%s: expected empty Update (no real update API), got %v", tfType, entry.Update)
		}
	}

	// aws_dx_connection_confirmation's Delete is a deliberate Terraform-side
	// no-op (schema.NoopContext) -- a confirmed hosted connection cannot be
	// un-confirmed. Lock in the gap so nobody adds a fabricated delete
	// action later.
	confirmation, ok := Mappings["aws_dx_connection_confirmation"]
	if !ok {
		t.Fatalf("aws_dx_connection_confirmation: no Mappings entry")
	}
	if len(confirmation.Delete) != 0 {
		t.Errorf("aws_dx_connection_confirmation: expected empty Delete (Terraform-side no-op, cannot un-confirm a connection), got %v", confirmation.Delete)
	}
}

func TestRound17ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		{"aws_db_proxy", "rds:CreateDBProxy", "AWS::RDS::DBProxy", "aws:rds/proxy:Proxy"},
		{"aws_db_proxy_endpoint", "rds:CreateDBProxyEndpoint", "AWS::RDS::DBProxyEndpoint", "aws:rds/proxyEndpoint:ProxyEndpoint"},
		{"aws_db_proxy_default_target_group", "rds:ModifyDBProxyTargetGroup", "AWS::RDS::DBProxyTargetGroup", "aws:rds/proxyDefaultTargetGroup:ProxyDefaultTargetGroup"},
		{"aws_db_proxy_target", "rds:RegisterDBProxyTargets", "", "aws:rds/proxyTarget:ProxyTarget"},
		{"aws_rds_cluster_instance", "rds:CreateDBInstance", "", "aws:rds/clusterInstance:ClusterInstance"},
		{"aws_rds_cluster_endpoint", "rds:CreateDBClusterEndpoint", "", "aws:rds/clusterEndpoint:ClusterEndpoint"},
		{"aws_rds_cluster_role_association", "rds:AddRoleToDBCluster", "", "aws:rds/clusterRoleAssociation:ClusterRoleAssociation"},
		{"aws_db_instance_role_association", "rds:AddRoleToDBInstance", "", "aws:rds/roleAssociation:RoleAssociation"},
		{"aws_rds_reserved_instance", "rds:PurchaseReservedDBInstancesOffering", "", "aws:rds/reservedInstance:ReservedInstance"},
		{"aws_lambda_layer_version_permission", "lambda:AddLayerVersionPermission", "AWS::Lambda::LayerVersionPermission", "aws:lambda/layerVersionPermission:LayerVersionPermission"},
		{"aws_lambda_function_event_invoke_config", "lambda:PutFunctionEventInvokeConfig", "AWS::Lambda::EventInvokeConfig", "aws:lambda/functionEventInvokeConfig:FunctionEventInvokeConfig"},
		{"aws_lambda_function_recursion_config", "lambda:PutFunctionRecursionConfig", "", "aws:lambda/functionRecursionConfig:FunctionRecursionConfig"},
		{"aws_lambda_runtime_management_config", "lambda:PutRuntimeManagementConfig", "", "aws:lambda/runtimeManagementConfig:RuntimeManagementConfig"},
		{"aws_lambda_function_scaling_config", "lambda:PutFunctionScalingConfig", "", "aws:lambda/functionScalingConfig:FunctionScalingConfig"},
		{"aws_lambda_capacity_provider", "lambda:CreateCapacityProvider", "AWS::Lambda::CapacityProvider", "aws:lambda/capacityProvider:CapacityProvider"},
		{"aws_lambda_invocation", "lambda:InvokeFunction", "", "aws:lambda/invocation:Invocation"},
		{"aws_apigatewayv2_api_mapping", "apigateway:POST", "AWS::ApiGatewayV2::ApiMapping", "aws:apigatewayv2/apiMapping:ApiMapping"},
		{"aws_apigatewayv2_deployment", "apigateway:POST", "AWS::ApiGatewayV2::Deployment", "aws:apigatewayv2/deployment:Deployment"},
		{"aws_apigatewayv2_model", "apigateway:POST", "AWS::ApiGatewayV2::Model", "aws:apigatewayv2/model:Model"},
		{"aws_apigatewayv2_integration_response", "apigateway:POST", "AWS::ApiGatewayV2::IntegrationResponse", "aws:apigatewayv2/integrationResponse:IntegrationResponse"},
		{"aws_apigatewayv2_route_response", "apigateway:POST", "AWS::ApiGatewayV2::RouteResponse", "aws:apigatewayv2/routeResponse:RouteResponse"},
		{"aws_apigatewayv2_routing_rule", "apigateway:CreateRoutingRule", "AWS::ApiGatewayV2::RoutingRule", "aws:apigatewayv2/routingRule:RoutingRule"},
		{"aws_elasticache_global_replication_group", "elasticache:CreateGlobalReplicationGroup", "AWS::ElastiCache::GlobalReplicationGroup", "aws:elasticache/globalReplicationGroup:GlobalReplicationGroup"},
		{"aws_elasticache_reserved_cache_node", "elasticache:PurchaseReservedCacheNodesOffering", "", "aws:elasticache/reservedCacheNode:ReservedCacheNode"},
		{"aws_elasticache_user_group_association", "elasticache:ModifyUserGroup", "", "aws:elasticache/userGroupAssociation:UserGroupAssociation"},
		{"aws_memorydb_acl", "memorydb:CreateACL", "AWS::MemoryDB::ACL", "aws:memorydb/acl:Acl"},
		{"aws_memorydb_parameter_group", "memorydb:CreateParameterGroup", "AWS::MemoryDB::ParameterGroup", "aws:memorydb/parameterGroup:ParameterGroup"},
		{"aws_memorydb_subnet_group", "memorydb:CreateSubnetGroup", "AWS::MemoryDB::SubnetGroup", "aws:memorydb/subnetGroup:SubnetGroup"},
		{"aws_memorydb_user", "memorydb:CreateUser", "AWS::MemoryDB::User", "aws:memorydb/user:User"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// aws_apigatewayv2_routing_rule's provider-side Update call is
	// PutRoutingRule, but the real IAM action for it is UpdateRoutingRule --
	// confirmed via the IAM Service Authorization Reference for API Gateway
	// (CreateRoutingRule/GetRoutingRule/UpdateRoutingRule/DeleteRoutingRule
	// are the five real actions; "PutRoutingRule" is not an IAM action name
	// even though it's the SDK operation name). Lock this in so nobody
	// "fixes" it back to the more obvious-looking PutRoutingRule later.
	routingRule, ok := Mappings["aws_apigatewayv2_routing_rule"]
	if !ok {
		t.Fatalf("aws_apigatewayv2_routing_rule: no Mappings entry")
	}
	if len(routingRule.Update) != 1 || routingRule.Update[0] != "apigateway:UpdateRoutingRule" {
		t.Errorf("aws_apigatewayv2_routing_rule: expected Update to be exactly [apigateway:UpdateRoutingRule], got %v", routingRule.Update)
	}

	// Several of these resources are immutable, no-op-delete, register/
	// deregister-style, or config-reset-only by design -- lock in the exact
	// sets so nobody "fixes" them into a fabricated action later.
	noUpdateTypes := []string{
		"aws_db_proxy_target",
		"aws_rds_cluster_role_association",
		"aws_db_instance_role_association",
		"aws_elasticache_reserved_cache_node",
		"aws_elasticache_user_group_association",
	}
	for _, tfType := range noUpdateTypes {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		if len(entry.Update) != 0 {
			t.Errorf("%s: expected empty Update (no real update API), got %v", tfType, entry.Update)
		}
	}

	noDeleteTypes := []string{
		"aws_db_proxy_default_target_group",
		"aws_rds_reserved_instance",
		"aws_elasticache_reserved_cache_node",
	}
	for _, tfType := range noDeleteTypes {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		if len(entry.Delete) != 0 {
			t.Errorf("%s: expected empty Delete (no real delete API -- reserved purchases can't be cancelled, the default target group is destroyed implicitly with its proxy), got %v", tfType, entry.Delete)
		}
	}

	// aws_lambda_function_recursion_config, aws_lambda_runtime_management_config,
	// and aws_lambda_function_scaling_config all share the same shape: a
	// single Put*/Get* API pair with NO dedicated delete action -- destroy
	// just calls Put* again to reset to the default. Lock in that Create,
	// Update, and Delete all resolve to the same Put* action for each.
	putOnlyConfigs := map[string]string{
		"aws_lambda_function_recursion_config": "lambda:PutFunctionRecursionConfig",
		"aws_lambda_runtime_management_config": "lambda:PutRuntimeManagementConfig",
		"aws_lambda_function_scaling_config":   "lambda:PutFunctionScalingConfig",
	}
	for tfType, putAction := range putOnlyConfigs {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		if len(entry.Create) != 1 || entry.Create[0] != putAction {
			t.Errorf("%s: expected Create to be exactly [%s], got %v", tfType, putAction, entry.Create)
		}
		if len(entry.Update) != 1 || entry.Update[0] != putAction {
			t.Errorf("%s: expected Update to be exactly [%s], got %v", tfType, putAction, entry.Update)
		}
		if len(entry.Delete) != 1 || entry.Delete[0] != putAction {
			t.Errorf("%s: expected Delete to be exactly [%s] (config reset, not a real delete), got %v", tfType, putAction, entry.Delete)
		}
	}

	// aws_lambda_invocation's Create/Update/Delete all route through the
	// same lambda:InvokeFunction call (confirmed in invocation.go's shared
	// invoke() helper) -- lock this in.
	invocation, ok := Mappings["aws_lambda_invocation"]
	if !ok {
		t.Fatalf("aws_lambda_invocation: no Mappings entry")
	}
	for name, actions := range map[string][]string{"Create": invocation.Create, "Update": invocation.Update, "Delete": invocation.Delete} {
		if len(actions) != 1 || actions[0] != "lambda:InvokeFunction" {
			t.Errorf("aws_lambda_invocation: expected %s to be exactly [lambda:InvokeFunction], got %v", name, actions)
		}
	}
}

func TestRound18ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		{"aws_db_snapshot", "rds:CreateDBSnapshot", "AWS::RDS::DBSnapshot", "aws:rds/snapshot:Snapshot"},
		{"aws_db_snapshot_copy", "rds:CopyDBSnapshot", "", "aws:rds/snapshotCopy:SnapshotCopy"},
		{"aws_db_cluster_snapshot", "rds:CreateDBClusterSnapshot", "", "aws:rds/clusterSnapshot:ClusterSnapshot"},
		{"aws_rds_cluster_snapshot_copy", "rds:CopyDBClusterSnapshot", "", "aws:rds/clusterSnapshotCopy:ClusterSnapshotCopy"},
		{"aws_rds_export_task", "rds:StartExportTask", "", "aws:rds/exportTask:ExportTask"},
		{"aws_rds_shard_group", "rds:CreateDBShardGroup", "AWS::RDS::DBShardGroup", "aws:rds/shardGroup:ShardGroup"},
		{"aws_rds_cluster_activity_stream", "rds:StartActivityStream", "", "aws:rds/clusterActivityStream:ClusterActivityStream"},
		{"aws_docdb_cluster_parameter_group", "rds:CreateDBClusterParameterGroup", "AWS::DocDB::DBClusterParameterGroup", "aws:docdb/clusterParameterGroup:ClusterParameterGroup"},
		{"aws_docdb_cluster_snapshot", "rds:CreateDBClusterSnapshot", "", "aws:docdb/clusterSnapshot:ClusterSnapshot"},
		{"aws_docdb_event_subscription", "rds:CreateEventSubscription", "AWS::DocDB::EventSubscription", "aws:docdb/eventSubscription:EventSubscription"},
		{"aws_docdb_global_cluster", "rds:CreateGlobalCluster", "AWS::DocDB::GlobalCluster", "aws:docdb/globalCluster:GlobalCluster"},
		{"aws_docdbelastic_cluster", "docdb-elastic:CreateCluster", "AWS::DocDBElastic::Cluster", "aws:docdb/elasticCluster:ElasticCluster"},
		{"aws_neptune_cluster_endpoint", "rds:CreateDBClusterEndpoint", "", "aws:neptune/clusterEndpoint:ClusterEndpoint"},
		{"aws_neptune_cluster_parameter_group", "rds:CreateDBClusterParameterGroup", "AWS::Neptune::DBClusterParameterGroup", "aws:neptune/clusterParameterGroup:ClusterParameterGroup"},
		{"aws_neptune_cluster_snapshot", "rds:CreateDBClusterSnapshot", "", "aws:neptune/clusterSnapshot:ClusterSnapshot"},
		{"aws_neptune_event_subscription", "rds:CreateEventSubscription", "AWS::Neptune::EventSubscription", "aws:neptune/eventSubscription:EventSubscription"},
		{"aws_neptune_global_cluster", "rds:CreateGlobalCluster", "AWS::Neptune::GlobalCluster", "aws:neptune/globalCluster:GlobalCluster"},
		{"aws_neptune_parameter_group", "rds:CreateDBParameterGroup", "AWS::Neptune::DBParameterGroup", "aws:neptune/parameterGroup:ParameterGroup"},
		{"aws_neptune_subnet_group", "rds:CreateDBSubnetGroup", "AWS::Neptune::DBSubnetGroup", "aws:neptune/subnetGroup:SubnetGroup"},
		{"aws_cloudfront_origin_access_identity", "cloudfront:CreateCloudFrontOriginAccessIdentity", "AWS::CloudFront::CloudFrontOriginAccessIdentity", "aws:cloudfront/originAccessIdentity:OriginAccessIdentity"},
		{"aws_cloudfront_key_group", "cloudfront:CreateKeyGroup", "AWS::CloudFront::KeyGroup", "aws:cloudfront/keyGroup:KeyGroup"},
		{"aws_cloudfront_public_key", "cloudfront:CreatePublicKey", "AWS::CloudFront::PublicKey", "aws:cloudfront/publicKey:PublicKey"},
		{"aws_cloudfront_field_level_encryption_config", "cloudfront:CreateFieldLevelEncryptionConfig", "", "aws:cloudfront/fieldLevelEncryptionConfig:FieldLevelEncryptionConfig"},
		{"aws_cloudfront_field_level_encryption_profile", "cloudfront:CreateFieldLevelEncryptionProfile", "", "aws:cloudfront/fieldLevelEncryptionProfile:FieldLevelEncryptionProfile"},
		{"aws_cloudfront_realtime_log_config", "cloudfront:CreateRealtimeLogConfig", "AWS::CloudFront::RealtimeLogConfig", "aws:cloudfront/realtimeLogConfig:RealtimeLogConfig"},
		{"aws_cloudfront_monitoring_subscription", "cloudfront:CreateMonitoringSubscription", "AWS::CloudFront::MonitoringSubscription", "aws:cloudfront/monitoringSubscription:MonitoringSubscription"},
		{"aws_cloudfront_key_value_store", "cloudfront:CreateKeyValueStore", "AWS::CloudFront::KeyValueStore", "aws:cloudfront/keyValueStore:KeyValueStore"},
		{"aws_cloudfront_continuous_deployment_policy", "cloudfront:CreateContinuousDeploymentPolicy", "AWS::CloudFront::ContinuousDeploymentPolicy", "aws:cloudfront/continuousDeploymentPolicy:ContinuousDeploymentPolicy"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// aws_rds_export_task and aws_rds_cluster_activity_stream both have no
	// real Update API -- exports run to completion/get cancelled, and
	// activity streams are ForceNew with no Modify* call in the provider
	// source. Lock in empty Update sets so nobody "fixes" them into a
	// fabricated action later.
	noUpdateTypes := []string{"aws_rds_export_task", "aws_rds_cluster_activity_stream"}
	for _, tfType := range noUpdateTypes {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		if len(entry.Update) != 0 {
			t.Errorf("%s: expected empty Update (no real update API), got %v", tfType, entry.Update)
		}
	}

	// aws_rds_cluster_activity_stream's Delete is StopActivityStream, not a
	// generic Delete* call -- there is no DeleteActivityStream action in
	// RDS's API at all. Lock this in.
	activityStream, ok := Mappings["aws_rds_cluster_activity_stream"]
	if !ok {
		t.Fatalf("aws_rds_cluster_activity_stream: no Mappings entry")
	}
	if len(activityStream.Delete) != 1 || activityStream.Delete[0] != "rds:StopActivityStream" {
		t.Errorf("aws_rds_cluster_activity_stream: expected Delete to be exactly [rds:StopActivityStream], got %v", activityStream.Delete)
	}

	// DocumentDB and Neptune both ride on the RDS API under the hood
	// (confirmed via their botocore service-2.json endpointPrefix/
	// signingName both being "rds") -- every new sub-resource in this round
	// except aws_docdbelastic_cluster (a genuinely separate docdb-elastic
	// service) must use the "rds:" IAM action prefix, never "docdb:" or
	// "neptune:". Lock this in so nobody "fixes" it to the more
	// obvious-looking service-matched prefix later.
	rdsBackedTypes := []string{
		"aws_docdb_cluster_parameter_group",
		"aws_docdb_cluster_snapshot",
		"aws_docdb_event_subscription",
		"aws_docdb_global_cluster",
		"aws_neptune_cluster_endpoint",
		"aws_neptune_cluster_parameter_group",
		"aws_neptune_cluster_snapshot",
		"aws_neptune_event_subscription",
		"aws_neptune_global_cluster",
		"aws_neptune_parameter_group",
		"aws_neptune_subnet_group",
	}
	for _, tfType := range rdsBackedTypes {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		for _, actions := range [][]string{entry.Create, entry.Read, entry.Update, entry.Delete} {
			for _, a := range actions {
				if !strings.HasPrefix(a, "rds:") {
					t.Errorf("%s: expected all actions to use the rds: prefix, found %q", tfType, a)
				}
			}
		}
	}

	// aws_cloudfront_monitoring_subscription's Update is wired to the same
	// CreateMonitoringSubscription call as Create in the provider source
	// (there is no UpdateMonitoringSubscription action in CloudFront's API
	// at all) -- lock this in.
	monitoringSub, ok := Mappings["aws_cloudfront_monitoring_subscription"]
	if !ok {
		t.Fatalf("aws_cloudfront_monitoring_subscription: no Mappings entry")
	}
	if len(monitoringSub.Update) != 1 || monitoringSub.Update[0] != "cloudfront:CreateMonitoringSubscription" {
		t.Errorf("aws_cloudfront_monitoring_subscription: expected Update to be exactly [cloudfront:CreateMonitoringSubscription], got %v", monitoringSub.Update)
	}
}

func TestRound19ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		{"aws_route53_delegation_set", "route53:CreateReusableDelegationSet", "", "aws:route53/delegationSet:DelegationSet"},
		{"aws_route53_vpc_association_authorization", "route53:CreateVPCAssociationAuthorization", "", "aws:route53/vpcAssociationAuthorization:VpcAssociationAuthorization"},
		{"aws_route53_zone_association", "route53:AssociateVPCWithHostedZone", "", "aws:route53/zoneAssociation:ZoneAssociation"},
		{"aws_route53_hosted_zone_dnssec", "route53:EnableHostedZoneDNSSEC", "AWS::Route53::DNSSEC", "aws:route53/hostedZoneDnsSec:HostedZoneDnsSec"},
		{"aws_route53_key_signing_key", "route53:CreateKeySigningKey", "AWS::Route53::KeySigningKey", "aws:route53/keySigningKey:KeySigningKey"},
		{"aws_route53_cidr_location", "route53:ChangeCidrCollection", "", "aws:route53/cidrLocation:CidrLocation"},
		{"aws_route53_records_exclusive", "route53:ChangeResourceRecordSets", "", "aws:route53/recordsExclusive:RecordsExclusive"},
		{"aws_route53_resolver_config", "route53resolver:UpdateResolverConfig", "AWS::Route53Resolver::ResolverConfig", "aws:route53/resolverConfig:ResolverConfig"},
		{"aws_route53_resolver_dnssec_config", "route53resolver:UpdateResolverDnssecConfig", "AWS::Route53Resolver::ResolverDNSSECConfig", "aws:route53/resolverDnsSecConfig:ResolverDnsSecConfig"},
		{"aws_route53_resolver_firewall_config", "route53resolver:UpdateFirewallConfig", "AWS::Route53Resolver::FirewallConfig", "aws:route53/resolverFirewallConfig:ResolverFirewallConfig"},
		{"aws_sns_platform_application", "sns:CreatePlatformApplication", "", "aws:sns/platformApplication:PlatformApplication"},
		{"aws_sns_sms_preferences", "sns:SetSMSAttributes", "", "aws:sns/smsPreferences:SmsPreferences"},
		{"aws_sns_topic_data_protection_policy", "sns:PutDataProtectionPolicy", "", "aws:sns/dataProtectionPolicy:DataProtectionPolicy"},
		{"aws_sqs_queue_redrive_allow_policy", "sqs:SetQueueAttributes", "", "aws:sqs/redriveAllowPolicy:RedriveAllowPolicy"},
		{"aws_sqs_queue_redrive_policy", "sqs:SetQueueAttributes", "", "aws:sqs/redrivePolicy:RedrivePolicy"},
		{"aws_iot_billing_group", "iot:CreateBillingGroup", "AWS::IoT::BillingGroup", "aws:iot/billingGroup:BillingGroup"},
		{"aws_iot_ca_certificate", "iot:RegisterCACertificate", "AWS::IoT::CACertificate", "aws:iot/caCertificate:CaCertificate"},
		{"aws_iot_thing_group", "iot:CreateThingGroup", "AWS::IoT::ThingGroup", "aws:iot/thingGroup:ThingGroup"},
		{"aws_iot_thing_group_membership", "iot:AddThingToThingGroup", "", "aws:iot/thingGroupMembership:ThingGroupMembership"},
		{"aws_iot_topic_rule_destination", "iot:CreateTopicRuleDestination", "AWS::IoT::TopicRuleDestination", "aws:iot/topicRuleDestination:TopicRuleDestination"},
		{"aws_athena_data_catalog", "athena:CreateDataCatalog", "AWS::Athena::DataCatalog", "aws:athena/dataCatalog:DataCatalog"},
		{"aws_athena_named_query", "athena:CreateNamedQuery", "AWS::Athena::NamedQuery", "aws:athena/namedQuery:NamedQuery"},
		{"aws_athena_prepared_statement", "athena:CreatePreparedStatement", "AWS::Athena::PreparedStatement", "aws:athena/preparedStatement:PreparedStatement"},
		{"aws_athena_capacity_reservation", "athena:CreateCapacityReservation", "AWS::Athena::CapacityReservation", "aws:athena/capacityReservation:CapacityReservation"},
		{"aws_glue_resource_policy", "glue:PutResourcePolicy", "", "aws:glue/resourcePolicy:ResourcePolicy"},
		{"aws_glue_user_defined_function", "glue:CreateUserDefinedFunction", "AWS::Glue::UserDefinedFunction", "aws:glue/userDefinedFunction:UserDefinedFunction"},
		{"aws_glue_ml_transform", "glue:CreateMLTransform", "AWS::Glue::MLTransform", "aws:glue/mLTransform:MLTransform"},
		{"aws_glue_data_quality_ruleset", "glue:CreateDataQualityRuleset", "AWS::Glue::DataQualityRuleset", "aws:glue/dataQualityRuleset:DataQualityRuleset"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Several Round 19 resources are per-account/per-zone/per-VPC singleton
	// configs or immutable pairings with NO real update API -- lock in the
	// exact empty sets so nobody "fixes" them into a fabricated action later.
	noUpdateTypes := []string{
		"aws_route53_delegation_set",
		"aws_route53_vpc_association_authorization",
		"aws_route53_zone_association",
		"aws_iot_thing_group_membership",
		"aws_athena_named_query",
	}
	for _, tfType := range noUpdateTypes {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		if len(entry.Update) != 0 {
			t.Errorf("%s: expected empty Update (no real update API), got %v", tfType, entry.Update)
		}
	}

	// aws_route53_resolver_config, aws_route53_resolver_dnssec_config, and
	// aws_route53_resolver_firewall_config are per-VPC/per-owner singletons
	// with only a single Update* action for Create AND Update AND Delete --
	// there is no Create or Delete API at all. Lock this in.
	singletonUpdateOnly := map[string]string{
		"aws_route53_resolver_config":          "route53resolver:UpdateResolverConfig",
		"aws_route53_resolver_dnssec_config":   "route53resolver:UpdateResolverDnssecConfig",
		"aws_route53_resolver_firewall_config": "route53resolver:UpdateFirewallConfig",
	}
	for tfType, action := range singletonUpdateOnly {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		for name, actions := range map[string][]string{"Create": entry.Create, "Update": entry.Update, "Delete": entry.Delete} {
			if len(actions) != 1 || actions[0] != action {
				t.Errorf("%s: expected %s to be exactly [%s], got %v", tfType, name, action, actions)
			}
		}
	}

	// aws_route53_key_signing_key's Delete must deactivate the key before
	// deleting it -- the provider calls DeactivateKeySigningKey immediately
	// before DeleteKeySigningKey. Lock this in so nobody trims it down to
	// just the Delete action.
	ksk, ok := Mappings["aws_route53_key_signing_key"]
	if !ok {
		t.Fatalf("aws_route53_key_signing_key: no Mappings entry")
	}
	if len(ksk.Delete) != 2 || ksk.Delete[0] != "route53:DeactivateKeySigningKey" || ksk.Delete[1] != "route53:DeleteKeySigningKey" {
		t.Errorf("aws_route53_key_signing_key: expected Delete to be exactly [route53:DeactivateKeySigningKey, route53:DeleteKeySigningKey], got %v", ksk.Delete)
	}

	// aws_athena_capacity_reservation's Delete must cancel the reservation
	// before deleting it.
	acr, ok := Mappings["aws_athena_capacity_reservation"]
	if !ok {
		t.Fatalf("aws_athena_capacity_reservation: no Mappings entry")
	}
	if len(acr.Delete) != 2 || acr.Delete[0] != "athena:CancelCapacityReservation" || acr.Delete[1] != "athena:DeleteCapacityReservation" {
		t.Errorf("aws_athena_capacity_reservation: expected Delete to be exactly [athena:CancelCapacityReservation, athena:DeleteCapacityReservation], got %v", acr.Delete)
	}

	// The two SQS redrive policy resources are thin wrappers around the same
	// generic SetQueueAttributes/GetQueueAttributes pair as
	// aws_sqs_queue_policy -- lock in that all four CRUD verbs resolve to
	// just those two actions for both.
	for _, tfType := range []string{"aws_sqs_queue_redrive_allow_policy", "aws_sqs_queue_redrive_policy"} {
		entry, ok := Mappings[tfType]
		if !ok {
			t.Fatalf("%s: no Mappings entry", tfType)
		}
		for name, actions := range map[string][]string{"Create": entry.Create, "Update": entry.Update, "Delete": entry.Delete} {
			if len(actions) != 1 || actions[0] != "sqs:SetQueueAttributes" {
				t.Errorf("%s: expected %s to be exactly [sqs:SetQueueAttributes], got %v", tfType, name, actions)
			}
		}
		if len(entry.Read) != 1 || entry.Read[0] != "sqs:GetQueueAttributes" {
			t.Errorf("%s: expected Read to be exactly [sqs:GetQueueAttributes], got %v", tfType, entry.Read)
		}
	}
}

func TestRound20ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		// S3 bucket configuration sub-resources -- none have a CFN type.
		{"aws_s3_bucket_acl", "s3:PutBucketAcl", "", "aws:s3/bucketAclV2:BucketAclV2"},
		{"aws_s3_bucket_lifecycle_configuration", "s3:PutLifecycleConfiguration", "", "aws:s3/bucketLifecycleConfigurationV2:BucketLifecycleConfigurationV2"},
		{"aws_s3_bucket_logging", "s3:PutBucketLogging", "", "aws:s3/bucketLoggingV2:BucketLoggingV2"},
		{"aws_s3_bucket_notification", "s3:PutBucketNotification", "", "aws:s3/bucketNotification:BucketNotification"},
		{"aws_s3_bucket_cors_configuration", "s3:PutBucketCORS", "", "aws:s3/bucketCorsConfigurationV2:BucketCorsConfigurationV2"},
		{"aws_s3_bucket_website_configuration", "s3:PutBucketWebsite", "", "aws:s3/bucketWebsiteConfigurationV2:BucketWebsiteConfigurationV2"},
		{"aws_s3_bucket_server_side_encryption_configuration", "s3:PutEncryptionConfiguration", "", "aws:s3/bucketServerSideEncryptionConfigurationV2:BucketServerSideEncryptionConfigurationV2"},
		{"aws_s3_bucket_ownership_controls", "s3:PutBucketOwnershipControls", "", "aws:s3/bucketOwnershipControls:BucketOwnershipControls"},
		{"aws_s3_bucket_replication_configuration", "s3:PutReplicationConfiguration", "", "aws:s3/bucketReplicationConfig:BucketReplicationConfig"},
		{"aws_s3_bucket_accelerate_configuration", "s3:PutAccelerateConfiguration", "", "aws:s3/bucketAccelerateConfigurationV2:BucketAccelerateConfigurationV2"},
		{"aws_s3_bucket_request_payment_configuration", "s3:PutBucketRequestPayment", "", "aws:s3/bucketRequestPaymentConfigurationV2:BucketRequestPaymentConfigurationV2"},
		{"aws_s3_bucket_object_lock_configuration", "s3:PutBucketObjectLockConfiguration", "", "aws:s3/bucketObjectLockConfigurationV2:BucketObjectLockConfigurationV2"},
		{"aws_s3_bucket_intelligent_tiering_configuration", "s3:PutIntelligentTieringConfiguration", "", "aws:s3/bucketIntelligentTieringConfiguration:BucketIntelligentTieringConfiguration"},
		{"aws_s3_bucket_analytics_configuration", "s3:PutAnalyticsConfiguration", "", "aws:s3/analyticsConfiguration:AnalyticsConfiguration"},
		{"aws_s3_bucket_metric", "s3:PutMetricsConfiguration", "", "aws:s3/bucketMetric:BucketMetric"},
		{"aws_s3_bucket_inventory", "s3:PutInventoryConfiguration", "", "aws:s3/inventory:Inventory"},
		{"aws_s3_account_public_access_block", "s3:PutAccountPublicAccessBlock", "", "aws:s3/accountPublicAccessBlock:AccountPublicAccessBlock"},
		{"aws_s3_object_copy", "s3:PutObject", "", "aws:s3/objectCopy:ObjectCopy"},
		// DynamoDB sub-resources -- none have a CFN type.
		{"aws_dynamodb_resource_policy", "dynamodb:PutResourcePolicy", "", "aws:dynamodb/resourcePolicy:ResourcePolicy"},
		{"aws_dynamodb_table_item", "dynamodb:PutItem", "", "aws:dynamodb/tableItem:TableItem"},
		{"aws_dynamodb_kinesis_streaming_destination", "dynamodb:EnableKinesisStreamingDestination", "", "aws:dynamodb/kinesisStreamingDestination:KinesisStreamingDestination"},
		{"aws_dynamodb_contributor_insights", "dynamodb:UpdateContributorInsights", "", "aws:dynamodb/contributorInsights:ContributorInsights"},
		{"aws_dynamodb_table_replica", "dynamodb:UpdateTable", "", "aws:dynamodb/tableReplica:TableReplica"},
		{"aws_dynamodb_global_table", "dynamodb:CreateGlobalTable", "", "aws:dynamodb/globalTable:GlobalTable"},
		{"aws_dynamodb_global_secondary_index", "dynamodb:UpdateTable", "", "aws:dynamodb/globalSecondaryIndex:GlobalSecondaryIndex"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// The classic (pre-V2) Pulumi tokens must resolve to the same Terraform
	// key as their V2 counterparts, mirroring the existing bucketVersioningV2
	// handling.
	classicPulumi := map[string]string{
		"aws:s3/bucketAcl:BucketAcl":                                                             "aws_s3_bucket_acl",
		"aws:s3/bucketLifecycleConfiguration:BucketLifecycleConfiguration":                       "aws_s3_bucket_lifecycle_configuration",
		"aws:s3/bucketLogging:BucketLogging":                                                     "aws_s3_bucket_logging",
		"aws:s3/bucketCorsConfiguration:BucketCorsConfiguration":                                 "aws_s3_bucket_cors_configuration",
		"aws:s3/bucketWebsiteConfiguration:BucketWebsiteConfiguration":                           "aws_s3_bucket_website_configuration",
		"aws:s3/bucketServerSideEncryptionConfiguration:BucketServerSideEncryptionConfiguration": "aws_s3_bucket_server_side_encryption_configuration",
		"aws:s3/bucketAccelerateConfiguration:BucketAccelerateConfiguration":                     "aws_s3_bucket_accelerate_configuration",
		"aws:s3/bucketRequestPaymentConfiguration:BucketRequestPaymentConfiguration":             "aws_s3_bucket_request_payment_configuration",
		"aws:s3/bucketObjectLockConfiguration:BucketObjectLockConfiguration":                     "aws_s3_bucket_object_lock_configuration",
	}
	for token, want := range classicPulumi {
		if got := pulumiTypeToTerraform[token]; got != want {
			t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", token, got, want)
		}
	}

	// S3's SAR collapses most Delete*/Put* API pairs onto a single s3:Put*
	// action. Lock in that the config sub-resources whose provider DOES call
	// a Delete* API still map Delete to the corresponding s3:Put* action
	// (there is no s3:DeleteBucketCors / s3:DeleteLifecycle / etc.), and that
	// aws_s3_bucket_website_configuration is the sole exception with its own
	// s3:DeleteBucketWebsite.
	putAsDelete := map[string]string{
		"aws_s3_bucket_lifecycle_configuration":              "s3:PutLifecycleConfiguration",
		"aws_s3_bucket_cors_configuration":                   "s3:PutBucketCORS",
		"aws_s3_bucket_server_side_encryption_configuration": "s3:PutEncryptionConfiguration",
		"aws_s3_bucket_ownership_controls":                   "s3:PutBucketOwnershipControls",
		"aws_s3_bucket_replication_configuration":            "s3:PutReplicationConfiguration",
		"aws_s3_bucket_intelligent_tiering_configuration":    "s3:PutIntelligentTieringConfiguration",
		"aws_s3_bucket_analytics_configuration":              "s3:PutAnalyticsConfiguration",
		"aws_s3_bucket_metric":                               "s3:PutMetricsConfiguration",
		"aws_s3_bucket_inventory":                            "s3:PutInventoryConfiguration",
	}
	for tfType, want := range putAsDelete {
		entry := Mappings[tfType]
		if len(entry.Delete) != 1 || entry.Delete[0] != want {
			t.Errorf("%s: expected Delete to be exactly [%s], got %v", tfType, want, entry.Delete)
		}
	}
	if d := Mappings["aws_s3_bucket_website_configuration"].Delete; len(d) != 1 || d[0] != "s3:DeleteBucketWebsite" {
		t.Errorf("aws_s3_bucket_website_configuration: expected Delete [s3:DeleteBucketWebsite], got %v", d)
	}

	// S3 config sub-resources that cannot be removed at all: the provider
	// makes no API call on destroy, so Delete must be empty.
	for _, tfType := range []string{
		"aws_s3_bucket_acl",
		"aws_s3_bucket_accelerate_configuration",
		"aws_s3_bucket_request_payment_configuration",
		"aws_s3_bucket_object_lock_configuration",
	} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete (no destroy API call), got %v", tfType, d)
		}
	}

	// aws_dynamodb_contributor_insights toggles via a single
	// UpdateContributorInsights action for Create, Update AND Delete.
	ci := Mappings["aws_dynamodb_contributor_insights"]
	for name, actions := range map[string][]string{"Create": ci.Create, "Update": ci.Update, "Delete": ci.Delete} {
		if len(actions) != 1 || actions[0] != "dynamodb:UpdateContributorInsights" {
			t.Errorf("aws_dynamodb_contributor_insights: expected %s [dynamodb:UpdateContributorInsights], got %v", name, actions)
		}
	}

	// aws_dynamodb_table_replica, aws_dynamodb_global_secondary_index: every
	// mutating verb is dynamodb:UpdateTable (managed via ReplicaUpdates /
	// GlobalSecondaryIndexUpdates), never a dedicated create/delete call.
	for _, tfType := range []string{"aws_dynamodb_table_replica", "aws_dynamodb_global_secondary_index"} {
		entry := Mappings[tfType]
		for name, actions := range map[string][]string{"Create": entry.Create, "Update": entry.Update, "Delete": entry.Delete} {
			if len(actions) != 1 || actions[0] != "dynamodb:UpdateTable" {
				t.Errorf("%s: expected %s [dynamodb:UpdateTable], got %v", tfType, name, actions)
			}
		}
	}

	// aws_dynamodb_kinesis_streaming_destination is ForceNew -- no Update.
	if u := Mappings["aws_dynamodb_kinesis_streaming_destination"].Update; len(u) != 0 {
		t.Errorf("aws_dynamodb_kinesis_streaming_destination: expected empty Update, got %v", u)
	}
}

func TestRound21ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		// CloudWatch Logs (signingName "logs").
		{"aws_cloudwatch_log_stream", "logs:CreateLogStream", "AWS::Logs::LogStream", "aws:cloudwatch/logStream:LogStream"},
		{"aws_cloudwatch_log_data_protection_policy", "logs:PutDataProtectionPolicy", "", "aws:cloudwatch/logDataProtectionPolicy:LogDataProtectionPolicy"},
		{"aws_cloudwatch_log_account_policy", "logs:PutAccountPolicy", "AWS::Logs::AccountPolicy", "aws:cloudwatch/logAccountPolicy:LogAccountPolicy"},
		{"aws_cloudwatch_log_anomaly_detector", "logs:CreateLogAnomalyDetector", "", "aws:cloudwatch/logAnomalyDetector:LogAnomalyDetector"},
		{"aws_cloudwatch_log_delivery", "logs:CreateDelivery", "AWS::Logs::Delivery", "aws:cloudwatch/logDelivery:LogDelivery"},
		{"aws_cloudwatch_log_delivery_source", "logs:PutDeliverySource", "AWS::Logs::DeliverySource", "aws:cloudwatch/logDeliverySource:LogDeliverySource"},
		{"aws_cloudwatch_log_delivery_destination", "logs:PutDeliveryDestination", "AWS::Logs::DeliveryDestination", "aws:cloudwatch/logDeliveryDestination:LogDeliveryDestination"},
		{"aws_cloudwatch_log_delivery_destination_policy", "logs:PutDeliveryDestinationPolicy", "", "aws:cloudwatch/logDeliveryDestinationPolicy:LogDeliveryDestinationPolicy"},
		{"aws_cloudwatch_log_index_policy", "logs:PutIndexPolicy", "", "aws:cloudwatch/logIndexPolicy:LogIndexPolicy"},
		{"aws_cloudwatch_log_transformer", "logs:PutTransformer", "AWS::Logs::Transformer", "aws:cloudwatch/logTransformer:LogTransformer"},
		{"aws_cloudwatch_log_storage_tier_policy", "logs:PutStorageTierPolicy", "", ""},
		{"aws_cloudwatch_query_definition", "logs:PutQueryDefinition", "", "aws:cloudwatch/queryDefinition:QueryDefinition"},
		// CloudWatch metrics (signingName "monitoring" -> "cloudwatch").
		{"aws_cloudwatch_metric_stream", "cloudwatch:PutMetricStream", "AWS::CloudWatch::MetricStream", "aws:cloudwatch/metricStream:MetricStream"},
		// EventBridge (signingName "events").
		{"aws_cloudwatch_event_api_destination", "events:CreateApiDestination", "AWS::Events::ApiDestination", "aws:cloudwatch/eventApiDestination:EventApiDestination"},
		{"aws_cloudwatch_event_permission", "events:PutPermission", "", "aws:cloudwatch/eventPermission:EventPermission"},
		{"aws_cloudwatch_event_endpoint", "events:CreateEndpoint", "AWS::Events::Endpoint", "aws:cloudwatch/eventEndpoint:EventEndpoint"},
		// ECS (signingName "ecs").
		{"aws_ecs_cluster_capacity_providers", "ecs:PutClusterCapacityProviders", "AWS::ECS::ClusterCapacityProviderAssociations", "aws:ecs/clusterCapacityProviders:ClusterCapacityProviders"},
		{"aws_ecs_account_setting_default", "ecs:PutAccountSettingDefault", "", "aws:ecs/accountSettingDefault:AccountSettingDefault"},
		{"aws_ecs_task_set", "ecs:CreateTaskSet", "AWS::ECS::TaskSet", "aws:ecs/taskSet:TaskSet"},
		// EC2 (signingName "ec2").
		{"aws_ec2_managed_prefix_list", "ec2:CreateManagedPrefixList", "AWS::EC2::PrefixList", "aws:ec2/managedPrefixList:ManagedPrefixList"},
		{"aws_ec2_managed_prefix_list_entry", "ec2:ModifyManagedPrefixList", "", "aws:ec2/managedPrefixListEntry:ManagedPrefixListEntry"},
		{"aws_ec2_host", "ec2:AllocateHosts", "AWS::EC2::Host", "aws:ec2/dedicatedHost:DedicatedHost"},
		{"aws_ec2_serial_console_access", "ec2:EnableSerialConsoleAccess", "", "aws:ec2/serialConsoleAccess:SerialConsoleAccess"},
		{"aws_ec2_instance_metadata_defaults", "ec2:ModifyInstanceMetadataDefaults", "", "aws:ec2/instanceMetadataDefaults:InstanceMetadataDefaults"},
		{"aws_ec2_image_block_public_access", "ec2:EnableImageBlockPublicAccess", "", "aws:ec2/imageBlockPublicAccess:ImageBlockPublicAccess"},
		{"aws_ec2_instance_connect_endpoint", "ec2:CreateInstanceConnectEndpoint", "AWS::EC2::InstanceConnectEndpoint", "aws:ec2transitgateway/instanceConnectEndpoint:InstanceConnectEndpoint"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}

			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if c.pulumiType != "" {
				if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
					t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
				}
			}
		})
	}

	// ForceNew resources (no Update handler in the provider).
	for _, tfType := range []string{"aws_cloudwatch_log_stream", "aws_ec2_instance_connect_endpoint"} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update (ForceNew), got %v", tfType, u)
		}
	}

	// Single-action lifecycle singletons: create == update == delete.
	singleAction := map[string]string{
		"aws_ecs_cluster_capacity_providers":     "ecs:PutClusterCapacityProviders",
		"aws_ecs_account_setting_default":        "ecs:PutAccountSettingDefault",
		"aws_ec2_instance_metadata_defaults":     "ec2:ModifyInstanceMetadataDefaults",
		"aws_cloudwatch_log_storage_tier_policy": "logs:PutStorageTierPolicy",
	}
	for tfType, action := range singleAction {
		entry := Mappings[tfType]
		for name, actions := range map[string][]string{"Create": entry.Create, "Update": entry.Update, "Delete": entry.Delete} {
			if len(actions) != 1 || actions[0] != action {
				t.Errorf("%s: expected %s to be exactly [%s], got %v", tfType, name, action, actions)
			}
		}
	}

	// Account/region singletons toggled via Enable*/Disable* -- delete is the
	// Disable action only.
	for _, tc := range []struct{ tfType, disable string }{
		{"aws_ec2_serial_console_access", "ec2:DisableSerialConsoleAccess"},
		{"aws_ec2_image_block_public_access", "ec2:DisableImageBlockPublicAccess"},
	} {
		d := Mappings[tc.tfType].Delete
		if len(d) != 1 || d[0] != tc.disable {
			t.Errorf("%s: expected Delete [%s], got %v", tc.tfType, tc.disable, d)
		}
	}

	// aws_cloudwatch_log_delivery: create is CreateDelivery but update is
	// UpdateDeliveryConfiguration (no "UpdateDelivery" action exists).
	del := Mappings["aws_cloudwatch_log_delivery"]
	if len(del.Update) != 1 || del.Update[0] != "logs:UpdateDeliveryConfiguration" {
		t.Errorf("aws_cloudwatch_log_delivery: expected Update [logs:UpdateDeliveryConfiguration], got %v", del.Update)
	}

	// aws_cloudwatch_event_permission reads its state back off the event bus.
	perm := Mappings["aws_cloudwatch_event_permission"]
	if len(perm.Read) != 1 || perm.Read[0] != "events:DescribeEventBus" {
		t.Errorf("aws_cloudwatch_event_permission: expected Read [events:DescribeEventBus], got %v", perm.Read)
	}
	if len(perm.Delete) != 1 || perm.Delete[0] != "events:RemovePermission" {
		t.Errorf("aws_cloudwatch_event_permission: expected Delete [events:RemovePermission], got %v", perm.Delete)
	}
}

func TestRound22ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string // empty if no CFN equivalent exists
		pulumiType string
	}{
		// Redshift (signingName "redshift").
		{"aws_redshift_parameter_group", "redshift:CreateClusterParameterGroup", "AWS::Redshift::ClusterParameterGroup", "aws:redshift/parameterGroup:ParameterGroup"},
		{"aws_redshift_subnet_group", "redshift:CreateClusterSubnetGroup", "AWS::Redshift::ClusterSubnetGroup", "aws:redshift/subnetGroup:SubnetGroup"},
		{"aws_redshift_snapshot_schedule", "redshift:CreateSnapshotSchedule", "AWS::Redshift::SnapshotSchedule", "aws:redshift/snapshotSchedule:SnapshotSchedule"},
		{"aws_redshift_snapshot_schedule_association", "redshift:ModifyClusterSnapshotSchedule", "", "aws:redshift/snapshotScheduleAssociation:SnapshotScheduleAssociation"},
		{"aws_redshift_usage_limit", "redshift:CreateUsageLimit", "", "aws:redshift/usageLimit:UsageLimit"},
		{"aws_redshift_scheduled_action", "redshift:CreateScheduledAction", "AWS::Redshift::ScheduledAction", "aws:redshift/scheduledAction:ScheduledAction"},
		{"aws_redshift_event_subscription", "redshift:CreateEventSubscription", "AWS::Redshift::EventSubscription", "aws:redshift/eventSubscription:EventSubscription"},
		{"aws_redshift_snapshot_copy_grant", "redshift:CreateSnapshotCopyGrant", "", "aws:redshift/snapshotCopyGrant:SnapshotCopyGrant"},
		{"aws_redshift_authentication_profile", "redshift:CreateAuthenticationProfile", "", "aws:redshift/authenticationProfile:AuthenticationProfile"},
		{"aws_redshift_hsm_client_certificate", "redshift:CreateHsmClientCertificate", "", "aws:redshift/hsmClientCertificate:HsmClientCertificate"},
		{"aws_redshift_hsm_configuration", "redshift:CreateHsmConfiguration", "", "aws:redshift/hsmConfiguration:HsmConfiguration"},
		{"aws_redshift_resource_policy", "redshift:PutResourcePolicy", "", "aws:redshift/resourcePolicy:ResourcePolicy"},
		{"aws_redshift_endpoint_access", "redshift:CreateEndpointAccess", "AWS::Redshift::EndpointAccess", "aws:redshift/endpointAccess:EndpointAccess"},
		{"aws_redshift_endpoint_authorization", "redshift:AuthorizeEndpointAccess", "AWS::Redshift::EndpointAuthorization", "aws:redshift/endpointAuthorization:EndpointAuthorization"},
		{"aws_redshift_cluster_iam_roles", "redshift:ModifyClusterIamRoles", "", "aws:redshift/clusterIamRoles:ClusterIamRoles"},
		{"aws_redshift_cluster_snapshot", "redshift:CreateClusterSnapshot", "", "aws:redshift/clusterSnapshot:ClusterSnapshot"},
		{"aws_redshift_logging", "redshift:EnableLogging", "", "aws:redshift/logging:Logging"},
		{"aws_redshift_snapshot_copy", "redshift:EnableSnapshotCopy", "", "aws:redshift/snapshotCopy:SnapshotCopy"},
		{"aws_redshift_data_share_authorization", "redshift:AuthorizeDataShare", "", "aws:redshift/dataShareAuthorization:DataShareAuthorization"},
		{"aws_redshift_data_share_consumer_association", "redshift:AssociateDataShareConsumer", "", "aws:redshift/dataShareConsumerAssociation:DataShareConsumerAssociation"},
		{"aws_redshift_partner", "redshift:AddPartner", "", "aws:redshift/partner:Partner"},
		{"aws_redshift_integration", "redshift:CreateIntegration", "AWS::Redshift::Integration", "aws:redshift/integration:Integration"},
		{"aws_redshift_idc_application", "redshift:CreateRedshiftIdcApplication", "", "aws:redshift/idcApplication:IdcApplication"},
		// Redshift Serverless (IAM prefix "redshift-serverless").
		{"aws_redshiftserverless_endpoint_access", "redshift-serverless:CreateEndpointAccess", "", "aws:redshiftserverless/endpointAccess:EndpointAccess"},
		{"aws_redshiftserverless_resource_policy", "redshift-serverless:PutResourcePolicy", "", "aws:redshiftserverless/resourcePolicy:ResourcePolicy"},
		{"aws_redshiftserverless_custom_domain_association", "redshift-serverless:CreateCustomDomainAssociation", "", "aws:redshiftserverless/customDomainAssociation:CustomDomainAssociation"},
		// Redshift Data API (IAM prefix "redshift-data").
		{"aws_redshiftdata_statement", "redshift-data:ExecuteStatement", "", "aws:redshiftdata/statement:Statement"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Immutable Redshift resources (no modify API): Update must be empty.
	for _, tfType := range []string{
		"aws_redshift_snapshot_copy_grant",
		"aws_redshift_hsm_client_certificate",
		"aws_redshift_hsm_configuration",
		"aws_redshift_partner",
		"aws_redshift_data_share_authorization",
		"aws_redshift_data_share_consumer_association",
	} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update (no modify API), got %v", tfType, u)
		}
	}

	// aws_redshift_cluster_iam_roles: one ModifyClusterIamRoles action for
	// create, update AND delete.
	cir := Mappings["aws_redshift_cluster_iam_roles"]
	for name, actions := range map[string][]string{"Create": cir.Create, "Update": cir.Update, "Delete": cir.Delete} {
		if len(actions) != 1 || actions[0] != "redshift:ModifyClusterIamRoles" {
			t.Errorf("aws_redshift_cluster_iam_roles: expected %s [redshift:ModifyClusterIamRoles], got %v", name, actions)
		}
	}

	// aws_redshift_snapshot_schedule_association: one ModifyClusterSnapshotSchedule
	// action for the whole lifecycle.
	ssa := Mappings["aws_redshift_snapshot_schedule_association"]
	for name, actions := range map[string][]string{"Create": ssa.Create, "Update": ssa.Update, "Delete": ssa.Delete} {
		if len(actions) != 1 || actions[0] != "redshift:ModifyClusterSnapshotSchedule" {
			t.Errorf("aws_redshift_snapshot_schedule_association: expected %s [redshift:ModifyClusterSnapshotSchedule], got %v", name, actions)
		}
	}

	// aws_redshift_endpoint_authorization: destroy revokes, update needs both.
	ea := Mappings["aws_redshift_endpoint_authorization"]
	if len(ea.Delete) != 1 || ea.Delete[0] != "redshift:RevokeEndpointAccess" {
		t.Errorf("aws_redshift_endpoint_authorization: expected Delete [redshift:RevokeEndpointAccess], got %v", ea.Delete)
	}
	if len(ea.Update) != 2 {
		t.Errorf("aws_redshift_endpoint_authorization: expected Update to have Authorize+Revoke, got %v", ea.Update)
	}

	// aws_redshiftdata_statement: fire-and-forget -- no update, no delete.
	stmt := Mappings["aws_redshiftdata_statement"]
	if len(stmt.Update) != 0 || len(stmt.Delete) != 0 {
		t.Errorf("aws_redshiftdata_statement: expected empty Update and Delete, got Update=%v Delete=%v", stmt.Update, stmt.Delete)
	}

	// The redshift-serverless prefix must carry the hyphen (distinct IAM
	// service from "redshift").
	for _, tfType := range []string{
		"aws_redshiftserverless_endpoint_access",
		"aws_redshiftserverless_resource_policy",
		"aws_redshiftserverless_custom_domain_association",
	} {
		entry := Mappings[tfType]
		for _, a := range entry.Create {
			if !strings.HasPrefix(a, "redshift-serverless:") {
				t.Errorf("%s: Create action %q missing redshift-serverless: prefix", tfType, a)
			}
		}
	}
}

func TestRound23ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		// Lightsail (signingName "lightsail").
		{"aws_lightsail_bucket", "lightsail:CreateBucket", "AWS::Lightsail::Bucket", "aws:lightsail/bucket:Bucket"},
		{"aws_lightsail_bucket_access_key", "lightsail:CreateBucketAccessKey", "", "aws:lightsail/bucketAccessKey:BucketAccessKey"},
		{"aws_lightsail_bucket_resource_access", "lightsail:SetResourceAccessForBucket", "", "aws:lightsail/bucketResourceAccess:BucketResourceAccess"},
		{"aws_lightsail_certificate", "lightsail:CreateCertificate", "AWS::Lightsail::Certificate", "aws:lightsail/certificate:Certificate"},
		{"aws_lightsail_container_service_deployment_version", "lightsail:CreateContainerServiceDeployment", "", "aws:lightsail/containerServiceDeploymentVersion:ContainerServiceDeploymentVersion"},
		{"aws_lightsail_disk", "lightsail:CreateDisk", "AWS::Lightsail::Disk", "aws:lightsail/disk:Disk"},
		{"aws_lightsail_disk_attachment", "lightsail:AttachDisk", "", "aws:lightsail/disk_attachment:Disk_attachment"},
		{"aws_lightsail_distribution", "lightsail:CreateDistribution", "AWS::Lightsail::Distribution", "aws:lightsail/distribution:Distribution"},
		{"aws_lightsail_domain", "lightsail:CreateDomain", "AWS::Lightsail::Domain", "aws:lightsail/domain:Domain"},
		{"aws_lightsail_domain_entry", "lightsail:CreateDomainEntry", "", "aws:lightsail/domainEntry:DomainEntry"},
		{"aws_lightsail_instance_public_ports", "lightsail:PutInstancePublicPorts", "", "aws:lightsail/instancePublicPorts:InstancePublicPorts"},
		{"aws_lightsail_key_pair", "lightsail:CreateKeyPair", "", "aws:lightsail/keyPair:KeyPair"},
		{"aws_lightsail_lb", "lightsail:CreateLoadBalancer", "AWS::Lightsail::LoadBalancer", "aws:lightsail/lb:Lb"},
		{"aws_lightsail_lb_attachment", "lightsail:AttachInstancesToLoadBalancer", "", "aws:lightsail/lbAttachment:LbAttachment"},
		{"aws_lightsail_lb_certificate", "lightsail:CreateLoadBalancerTlsCertificate", "AWS::Lightsail::LoadBalancerTlsCertificate", "aws:lightsail/lbCertificate:LbCertificate"},
		{"aws_lightsail_lb_certificate_attachment", "lightsail:AttachLoadBalancerTlsCertificate", "", "aws:lightsail/lbCertificateAttachment:LbCertificateAttachment"},
		{"aws_lightsail_lb_https_redirection_policy", "lightsail:UpdateLoadBalancerAttribute", "", "aws:lightsail/lbHttpsRedirectionPolicy:LbHttpsRedirectionPolicy"},
		{"aws_lightsail_lb_stickiness_policy", "lightsail:UpdateLoadBalancerAttribute", "", "aws:lightsail/lbStickinessPolicy:LbStickinessPolicy"},
		{"aws_lightsail_static_ip", "lightsail:AllocateStaticIp", "AWS::Lightsail::StaticIp", "aws:lightsail/staticIp:StaticIp"},
		{"aws_lightsail_static_ip_attachment", "lightsail:AttachStaticIp", "", "aws:lightsail/staticIpAttachment:StaticIpAttachment"},
		// SageMaker (signingName "sagemaker").
		{"aws_sagemaker_workteam", "sagemaker:CreateWorkteam", "AWS::SageMaker::Workteam", "aws:sagemaker/workteam:Workteam"},
		{"aws_sagemaker_workforce", "sagemaker:CreateWorkforce", "AWS::SageMaker::Workforce", "aws:sagemaker/workforce:Workforce"},
		{"aws_sagemaker_human_task_ui", "sagemaker:CreateHumanTaskUi", "AWS::SageMaker::HumanTaskUi", "aws:sagemaker/humanTaskUI:HumanTaskUI"},
		{"aws_sagemaker_flow_definition", "sagemaker:CreateFlowDefinition", "", "aws:sagemaker/flowDefinition:FlowDefinition"},
		{"aws_sagemaker_model_package_group_policy", "sagemaker:PutModelPackageGroupPolicy", "", "aws:sagemaker/modelPackageGroupPolicy:ModelPackageGroupPolicy"},
		{"aws_sagemaker_monitoring_schedule", "sagemaker:CreateMonitoringSchedule", "AWS::SageMaker::MonitoringSchedule", "aws:sagemaker/monitoringSchedule:MonitoringSchedule"},
		{"aws_sagemaker_studio_lifecycle_config", "sagemaker:CreateStudioLifecycleConfig", "AWS::SageMaker::StudioLifecycleConfig", "aws:sagemaker/studioLifecycleConfig:StudioLifecycleConfig"},
		{"aws_sagemaker_space", "sagemaker:CreateSpace", "AWS::SageMaker::Space", "aws:sagemaker/space:Space"},
		{"aws_sagemaker_mlflow_tracking_server", "sagemaker:CreateMlflowTrackingServer", "AWS::SageMaker::MlflowTrackingServer", "aws:sagemaker/mlflowTrackingServer:MlflowTrackingServer"},
		{"aws_sagemaker_hub", "sagemaker:CreateHub", "AWS::SageMaker::Hub", "aws:sagemaker/hub:Hub"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// The Lightsail LB policy resources drive their whole lifecycle through a
	// single lightsail:UpdateLoadBalancerAttribute call.
	for _, tfType := range []string{
		"aws_lightsail_lb_https_redirection_policy",
		"aws_lightsail_lb_stickiness_policy",
	} {
		entry := Mappings[tfType]
		for name, actions := range map[string][]string{"Create": entry.Create, "Update": entry.Update, "Delete": entry.Delete} {
			if len(actions) != 1 || actions[0] != "lightsail:UpdateLoadBalancerAttribute" {
				t.Errorf("%s: expected %s [lightsail:UpdateLoadBalancerAttribute], got %v", tfType, name, actions)
			}
		}
	}

	// Provider-cannot-destroy resources: Delete must be empty.
	for _, tfType := range []string{
		"aws_lightsail_container_service_deployment_version",
		"aws_lightsail_lb_certificate_attachment",
	} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete (provider cannot destroy), got %v", tfType, d)
		}
	}

	// aws_lightsail_key_pair Create must allow both fresh-generate and import.
	kp := Mappings["aws_lightsail_key_pair"].Create
	hasCreate, hasImport := false, false
	for _, a := range kp {
		if a == "lightsail:CreateKeyPair" {
			hasCreate = true
		}
		if a == "lightsail:ImportKeyPair" {
			hasImport = true
		}
	}
	if !hasCreate || !hasImport {
		t.Errorf("aws_lightsail_key_pair: Create should include both CreateKeyPair and ImportKeyPair, got %v", kp)
	}

	// Immutable SageMaker resources (no Update API): Update must be empty.
	for _, tfType := range []string{
		"aws_sagemaker_human_task_ui",
		"aws_sagemaker_flow_definition",
		"aws_sagemaker_studio_lifecycle_config",
	} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update (immutable), got %v", tfType, u)
		}
	}
}

func TestRound24ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_quicksight_account_settings", "quicksight:UpdateAccountSettings", "", "aws:quicksight/accountSettings:AccountSettings"},
		{"aws_quicksight_account_subscription", "quicksight:CreateAccountSubscription", "", "aws:quicksight/accountSubscription:AccountSubscription"},
		{"aws_quicksight_analysis", "quicksight:CreateAnalysis", "AWS::QuickSight::Analysis", "aws:quicksight/analysis:Analysis"},
		{"aws_quicksight_custom_permissions", "quicksight:CreateCustomPermissions", "AWS::QuickSight::CustomPermissions", "aws:quicksight/customPermissions:CustomPermissions"},
		{"aws_quicksight_folder", "quicksight:CreateFolder", "AWS::QuickSight::Folder", "aws:quicksight/folder:Folder"},
		{"aws_quicksight_folder_membership", "quicksight:CreateFolderMembership", "", "aws:quicksight/folderMembership:FolderMembership"},
		{"aws_quicksight_group", "quicksight:CreateGroup", "", "aws:quicksight/group:Group"},
		{"aws_quicksight_group_membership", "quicksight:CreateGroupMembership", "", "aws:quicksight/groupMembership:GroupMembership"},
		{"aws_quicksight_iam_policy_assignment", "quicksight:CreateIAMPolicyAssignment", "", "aws:quicksight/iamPolicyAssignment:IamPolicyAssignment"},
		{"aws_quicksight_ingestion", "quicksight:CreateIngestion", "", "aws:quicksight/ingestion:Ingestion"},
		{"aws_quicksight_ip_restriction", "quicksight:UpdateIpRestriction", "", "aws:quicksight/ipRestriction:IpRestriction"},
		{"aws_quicksight_key_registration", "quicksight:UpdateKeyRegistration", "", "aws:quicksight/keyRegistration:KeyRegistration"},
		{"aws_quicksight_namespace", "quicksight:CreateNamespace", "", "aws:quicksight/namespace:Namespace"},
		{"aws_quicksight_refresh_schedule", "quicksight:CreateRefreshSchedule", "AWS::QuickSight::RefreshSchedule", "aws:quicksight/refreshSchedule:RefreshSchedule"},
		{"aws_quicksight_role_custom_permission", "quicksight:UpdateRoleCustomPermission", "", "aws:quicksight/roleCustomPermission:RoleCustomPermission"},
		{"aws_quicksight_role_membership", "quicksight:CreateRoleMembership", "", "aws:quicksight/roleMembership:RoleMembership"},
		{"aws_quicksight_template", "quicksight:CreateTemplate", "AWS::QuickSight::Template", "aws:quicksight/template:Template"},
		{"aws_quicksight_template_alias", "quicksight:CreateTemplateAlias", "", "aws:quicksight/templateAlias:TemplateAlias"},
		{"aws_quicksight_theme", "quicksight:CreateTheme", "AWS::QuickSight::Theme", "aws:quicksight/theme:Theme"},
		{"aws_quicksight_user", "quicksight:RegisterUser", "", "aws:quicksight/user:User"},
		{"aws_quicksight_user_custom_permission", "quicksight:UpdateUserCustomPermission", "", "aws:quicksight/userCustomPermission:UserCustomPermission"},
		{"aws_quicksight_vpc_connection", "quicksight:CreateVPCConnection", "AWS::QuickSight::VPCConnection", "aws:quicksight/vpcConnection:VpcConnection"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Singletons where one Update* action drives create == update == delete.
	for tfType, action := range map[string]string{
		"aws_quicksight_ip_restriction":   "quicksight:UpdateIpRestriction",
		"aws_quicksight_key_registration": "quicksight:UpdateKeyRegistration",
	} {
		entry := Mappings[tfType]
		for name, actions := range map[string][]string{"Create": entry.Create, "Update": entry.Update, "Delete": entry.Delete} {
			if len(actions) != 1 || actions[0] != action {
				t.Errorf("%s: expected %s [%s], got %v", tfType, name, action, actions)
			}
		}
	}

	// Resources whose Create really is an Update* action (no dedicated
	// Create* API).
	for tfType, action := range map[string]string{
		"aws_quicksight_role_custom_permission": "quicksight:UpdateRoleCustomPermission",
		"aws_quicksight_user_custom_permission": "quicksight:UpdateUserCustomPermission",
		"aws_quicksight_account_settings":       "quicksight:UpdateAccountSettings",
	} {
		if c := Mappings[tfType].Create; len(c) != 1 || c[0] != action {
			t.Errorf("%s: expected Create [%s], got %v", tfType, action, c)
		}
	}

	// aws_quicksight_ingestion is a one-shot job: no update, destroy cancels.
	ing := Mappings["aws_quicksight_ingestion"]
	if len(ing.Update) != 0 {
		t.Errorf("aws_quicksight_ingestion: expected empty Update, got %v", ing.Update)
	}
	if len(ing.Delete) != 1 || ing.Delete[0] != "quicksight:CancelIngestion" {
		t.Errorf("aws_quicksight_ingestion: expected Delete [quicksight:CancelIngestion], got %v", ing.Delete)
	}

	// Membership resources read back via a List* call, not a Describe*.
	for tfType, action := range map[string]string{
		"aws_quicksight_folder_membership": "quicksight:ListFolderMembers",
		"aws_quicksight_group_membership":  "quicksight:ListGroupMemberships",
		"aws_quicksight_role_membership":   "quicksight:ListRoleMemberships",
	} {
		if r := Mappings[tfType].Read; len(r) != 1 || r[0] != action {
			t.Errorf("%s: expected Read [%s], got %v", tfType, action, r)
		}
	}
}

func TestRound25ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		// App Mesh (signingName "appmesh" -- IAM actions == API ops).
		{"aws_appmesh_mesh", "appmesh:CreateMesh", "AWS::AppMesh::Mesh", "aws:appmesh/mesh:Mesh"},
		{"aws_appmesh_gateway_route", "appmesh:CreateGatewayRoute", "AWS::AppMesh::GatewayRoute", "aws:appmesh/gatewayRoute:GatewayRoute"},
		{"aws_appmesh_route", "appmesh:CreateRoute", "AWS::AppMesh::Route", "aws:appmesh/route:Route"},
		{"aws_appmesh_virtual_gateway", "appmesh:CreateVirtualGateway", "AWS::AppMesh::VirtualGateway", "aws:appmesh/virtualGateway:VirtualGateway"},
		{"aws_appmesh_virtual_node", "appmesh:CreateVirtualNode", "AWS::AppMesh::VirtualNode", "aws:appmesh/virtualNode:VirtualNode"},
		{"aws_appmesh_virtual_router", "appmesh:CreateVirtualRouter", "AWS::AppMesh::VirtualRouter", "aws:appmesh/virtualRouter:VirtualRouter"},
		{"aws_appmesh_virtual_service", "appmesh:CreateVirtualService", "AWS::AppMesh::VirtualService", "aws:appmesh/virtualService:VirtualService"},
		// VPC Lattice (IAM prefix "vpc-lattice", hyphenated).
		{"aws_vpclattice_access_log_subscription", "vpc-lattice:CreateAccessLogSubscription", "AWS::VpcLattice::AccessLogSubscription", "aws:vpclattice/accessLogSubscription:AccessLogSubscription"},
		{"aws_vpclattice_auth_policy", "vpc-lattice:PutAuthPolicy", "AWS::VpcLattice::AuthPolicy", "aws:vpclattice/authPolicy:AuthPolicy"},
		{"aws_vpclattice_resource_policy", "vpc-lattice:PutResourcePolicy", "AWS::VpcLattice::ResourcePolicy", "aws:vpclattice/resourcePolicy:ResourcePolicy"},
		{"aws_vpclattice_resource_configuration", "vpc-lattice:CreateResourceConfiguration", "AWS::VpcLattice::ResourceConfiguration", "aws:vpclattice/resourceConfiguration:ResourceConfiguration"},
		{"aws_vpclattice_resource_gateway", "vpc-lattice:CreateResourceGateway", "AWS::VpcLattice::ResourceGateway", "aws:vpclattice/resourceGateway:ResourceGateway"},
		{"aws_vpclattice_service_network_resource_association", "vpc-lattice:CreateServiceNetworkResourceAssociation", "AWS::VpcLattice::ServiceNetworkResourceAssociation", "aws:vpclattice/serviceNetworkResourceAssociation:ServiceNetworkResourceAssociation"},
		{"aws_vpclattice_service_network_service_association", "vpc-lattice:CreateServiceNetworkServiceAssociation", "AWS::VpcLattice::ServiceNetworkServiceAssociation", "aws:vpclattice/serviceNetworkServiceAssociation:ServiceNetworkServiceAssociation"},
		{"aws_vpclattice_service_network_vpc_association", "vpc-lattice:CreateServiceNetworkVpcAssociation", "AWS::VpcLattice::ServiceNetworkVpcAssociation", "aws:vpclattice/serviceNetworkVpcAssociation:ServiceNetworkVpcAssociation"},
		{"aws_vpclattice_domain_verification", "vpc-lattice:StartDomainVerification", "", "aws:vpclattice/domainVerification:DomainVerification"},
		// EC2 traffic mirroring (signingName "ec2").
		{"aws_ec2_traffic_mirror_filter", "ec2:CreateTrafficMirrorFilter", "AWS::EC2::TrafficMirrorFilter", "aws:ec2/trafficMirrorFilter:TrafficMirrorFilter"},
		{"aws_ec2_traffic_mirror_filter_rule", "ec2:CreateTrafficMirrorFilterRule", "AWS::EC2::TrafficMirrorFilterRule", "aws:ec2/trafficMirrorFilterRule:TrafficMirrorFilterRule"},
		{"aws_ec2_traffic_mirror_session", "ec2:CreateTrafficMirrorSession", "AWS::EC2::TrafficMirrorSession", "aws:ec2/trafficMirrorSession:TrafficMirrorSession"},
		{"aws_ec2_traffic_mirror_target", "ec2:CreateTrafficMirrorTarget", "AWS::EC2::TrafficMirrorTarget", "aws:ec2/trafficMirrorTarget:TrafficMirrorTarget"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Immutable pairings / one-shots (no update API): Update must be empty.
	for _, tfType := range []string{
		"aws_vpclattice_service_network_resource_association",
		"aws_vpclattice_service_network_service_association",
		"aws_vpclattice_domain_verification",
		"aws_ec2_traffic_mirror_target",
	} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}

	// The auth/resource policy resources are Put-for-create-and-update.
	for _, tfType := range []string{"aws_vpclattice_auth_policy", "aws_vpclattice_resource_policy"} {
		entry := Mappings[tfType]
		if len(entry.Create) != 1 || entry.Create[0] != entry.Update[0] {
			t.Errorf("%s: expected Create == Update (Put*), got Create=%v Update=%v", tfType, entry.Create, entry.Update)
		}
	}

	// aws_ec2_traffic_mirror_filter's only update path is toggling mirrored
	// AWS network services.
	tmf := Mappings["aws_ec2_traffic_mirror_filter"]
	if len(tmf.Update) != 1 || tmf.Update[0] != "ec2:ModifyTrafficMirrorFilterNetworkServices" {
		t.Errorf("aws_ec2_traffic_mirror_filter: expected Update [ec2:ModifyTrafficMirrorFilterNetworkServices], got %v", tmf.Update)
	}
}

func TestRound26ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		// Network Manager (signingName "networkmanager").
		{"aws_networkmanager_attachment_accepter", "networkmanager:AcceptAttachment", "", "aws:networkmanager/attachmentAccepter:AttachmentAccepter"},
		{"aws_networkmanager_attachment_routing_policy_label", "networkmanager:PutAttachmentRoutingPolicyLabel", "", "aws:networkmanager/attachmentRoutingPolicyLabel:AttachmentRoutingPolicyLabel"},
		{"aws_networkmanager_connect_attachment", "networkmanager:CreateConnectAttachment", "AWS::NetworkManager::ConnectAttachment", "aws:networkmanager/connectAttachment:ConnectAttachment"},
		{"aws_networkmanager_connect_peer", "networkmanager:CreateConnectPeer", "AWS::NetworkManager::ConnectPeer", "aws:networkmanager/connectPeer:ConnectPeer"},
		{"aws_networkmanager_connection", "networkmanager:CreateConnection", "", "aws:networkmanager/connection:Connection"},
		{"aws_networkmanager_core_network_policy_attachment", "networkmanager:PutCoreNetworkPolicy", "", "aws:networkmanager/coreNetworkPolicyAttachment:CoreNetworkPolicyAttachment"},
		{"aws_networkmanager_customer_gateway_association", "networkmanager:AssociateCustomerGateway", "AWS::NetworkManager::CustomerGatewayAssociation", "aws:networkmanager/customerGatewayAssociation:CustomerGatewayAssociation"},
		{"aws_networkmanager_dx_gateway_attachment", "networkmanager:CreateDirectConnectGatewayAttachment", "AWS::NetworkManager::DirectConnectGatewayAttachment", "aws:networkmanager/dxGatewayAttachment:DxGatewayAttachment"},
		{"aws_networkmanager_link_association", "networkmanager:AssociateLink", "AWS::NetworkManager::LinkAssociation", "aws:networkmanager/linkAssociation:LinkAssociation"},
		{"aws_networkmanager_prefix_list_association", "networkmanager:CreateCoreNetworkPrefixListAssociation", "", "aws:networkmanager/prefixListAssociation:PrefixListAssociation"},
		{"aws_networkmanager_site_to_site_vpn_attachment", "networkmanager:CreateSiteToSiteVpnAttachment", "AWS::NetworkManager::SiteToSiteVpnAttachment", "aws:networkmanager/siteToSiteVpnAttachment:SiteToSiteVpnAttachment"},
		{"aws_networkmanager_transit_gateway_connect_peer_association", "networkmanager:AssociateTransitGatewayConnectPeer", "", "aws:networkmanager/transitGatewayConnectPeerAssociation:TransitGatewayConnectPeerAssociation"},
		{"aws_networkmanager_transit_gateway_peering", "networkmanager:CreateTransitGatewayPeering", "AWS::NetworkManager::TransitGatewayPeering", "aws:networkmanager/transitGatewayPeering:TransitGatewayPeering"},
		{"aws_networkmanager_transit_gateway_registration", "networkmanager:RegisterTransitGateway", "AWS::NetworkManager::TransitGatewayRegistration", "aws:networkmanager/transitGatewayRegistration:TransitGatewayRegistration"},
		{"aws_networkmanager_transit_gateway_route_table_attachment", "networkmanager:CreateTransitGatewayRouteTableAttachment", "AWS::NetworkManager::TransitGatewayRouteTableAttachment", "aws:networkmanager/transitGatewayRouteTableAttachment:TransitGatewayRouteTableAttachment"},
		{"aws_networkmanager_vpc_attachment", "networkmanager:CreateVpcAttachment", "AWS::NetworkManager::VpcAttachment", "aws:networkmanager/vpcAttachment:VpcAttachment"},
		// EC2 Transit Gateway remaining (signingName "ec2").
		{"aws_ec2_transit_gateway_default_route_table_association", "ec2:ModifyTransitGateway", "", "aws:ec2transitgateway/defaultRouteTableAssociation:DefaultRouteTableAssociation"},
		{"aws_ec2_transit_gateway_default_route_table_propagation", "ec2:ModifyTransitGateway", "", "aws:ec2transitgateway/defaultRouteTablePropagation:DefaultRouteTablePropagation"},
		{"aws_ec2_transit_gateway_metering_policy", "ec2:CreateTransitGatewayMeteringPolicy", "", "aws:ec2transitgateway/meteringPolicy:MeteringPolicy"},
		{"aws_ec2_transit_gateway_metering_policy_entry", "ec2:CreateTransitGatewayMeteringPolicyEntry", "", "aws:ec2transitgateway/meteringPolicyEntry:MeteringPolicyEntry"},
		{"aws_ec2_transit_gateway_multicast_group_member", "ec2:RegisterTransitGatewayMulticastGroupMembers", "AWS::EC2::TransitGatewayMulticastGroupMember", "aws:ec2transitgateway/multicastGroupMember:MulticastGroupMember"},
		{"aws_ec2_transit_gateway_multicast_group_source", "ec2:RegisterTransitGatewayMulticastGroupSources", "AWS::EC2::TransitGatewayMulticastGroupSource", "aws:ec2transitgateway/multicastGroupSource:MulticastGroupSource"},
		{"aws_ec2_transit_gateway_policy_table", "ec2:CreateTransitGatewayPolicyTable", "AWS::EC2::TransitGatewayPolicyTable", "aws:ec2transitgateway/policyTable:PolicyTable"},
		{"aws_ec2_transit_gateway_policy_table_association", "ec2:AssociateTransitGatewayPolicyTable", "", "aws:ec2transitgateway/policyTableAssociation:PolicyTableAssociation"},
		{"aws_ec2_transit_gateway_prefix_list_reference", "ec2:CreateTransitGatewayPrefixListReference", "", "aws:ec2transitgateway/prefixListReference:PrefixListReference"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// The TGW default-route-table association/propagation toggles are a
	// single ec2:ModifyTransitGateway call for the whole lifecycle.
	for _, tfType := range []string{
		"aws_ec2_transit_gateway_default_route_table_association",
		"aws_ec2_transit_gateway_default_route_table_propagation",
	} {
		entry := Mappings[tfType]
		for name, actions := range map[string][]string{"Create": entry.Create, "Update": entry.Update, "Delete": entry.Delete} {
			if len(actions) != 1 || actions[0] != "ec2:ModifyTransitGateway" {
				t.Errorf("%s: expected %s [ec2:ModifyTransitGateway], got %v", tfType, name, actions)
			}
		}
	}

	// aws_networkmanager_core_network_policy_attachment has no delete API.
	if d := Mappings["aws_networkmanager_core_network_policy_attachment"].Delete; len(d) != 0 {
		t.Errorf("aws_networkmanager_core_network_policy_attachment: expected empty Delete, got %v", d)
	}

	// The generic-attachment types destroy via networkmanager:DeleteAttachment.
	for _, tfType := range []string{
		"aws_networkmanager_connect_attachment",
		"aws_networkmanager_site_to_site_vpn_attachment",
		"aws_networkmanager_transit_gateway_route_table_attachment",
		"aws_networkmanager_attachment_accepter",
	} {
		d := Mappings[tfType].Delete
		if len(d) == 0 || d[0] != "networkmanager:DeleteAttachment" {
			t.Errorf("%s: expected Delete to start with networkmanager:DeleteAttachment, got %v", tfType, d)
		}
	}
}

func TestRound27ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_sagemaker_algorithm", "sagemaker:CreateAlgorithm", "", "aws:sagemaker/algorithm:Algorithm"},
		{"aws_sagemaker_data_quality_job_definition", "sagemaker:CreateDataQualityJobDefinition", "AWS::SageMaker::DataQualityJobDefinition", "aws:sagemaker/dataQualityJobDefinition:DataQualityJobDefinition"},
		{"aws_sagemaker_device", "sagemaker:RegisterDevices", "AWS::SageMaker::Device", "aws:sagemaker/device:Device"},
		{"aws_sagemaker_device_fleet", "sagemaker:CreateDeviceFleet", "AWS::SageMaker::DeviceFleet", "aws:sagemaker/deviceFleet:DeviceFleet"},
		{"aws_sagemaker_hub_content_reference", "sagemaker:CreateHubContentReference", "", "aws:sagemaker/hubContentReference:HubContentReference"},
		{"aws_sagemaker_hyper_parameter_tuning_job", "sagemaker:CreateHyperParameterTuningJob", "", "aws:sagemaker/hyperParameterTuningJob:HyperParameterTuningJob"},
		{"aws_sagemaker_labeling_job", "sagemaker:CreateLabelingJob", "", "aws:sagemaker/labelingJob:LabelingJob"},
		{"aws_sagemaker_mlflow_app", "sagemaker:CreateMlflowApp", "", "aws:sagemaker/mlflowApp:MlflowApp"},
		{"aws_sagemaker_model_card", "sagemaker:CreateModelCard", "AWS::SageMaker::ModelCard", "aws:sagemaker/modelCard:ModelCard"},
		{"aws_sagemaker_model_card_export_job", "sagemaker:CreateModelCardExportJob", "", "aws:sagemaker/modelCardExportJob:ModelCardExportJob"},
		{"aws_sagemaker_servicecatalog_portfolio_status", "sagemaker:EnableSagemakerServicecatalogPortfolio", "", "aws:sagemaker/servicecatalogPortfolioStatus:ServicecatalogPortfolioStatus"},
		{"aws_sagemaker_training_job", "sagemaker:CreateTrainingJob", "", "aws:sagemaker/trainingJob:TrainingJob"},
		{"aws_bedrock_evaluation_job", "bedrock:CreateEvaluationJob", "", "aws:bedrock/evaluationJob:EvaluationJob"},
		{"aws_bedrock_foundation_model_agreement", "bedrock:CreateFoundationModelAgreement", "", ""},
		{"aws_bedrock_inference_profile", "bedrock:CreateInferenceProfile", "", "aws:bedrock/inferenceProfile:InferenceProfile"},
		{"aws_bedrock_model_invocation_logging_configuration", "bedrock:PutModelInvocationLoggingConfiguration", "", ""},
		{"aws_bedrock_provisioned_model_throughput", "bedrock:CreateProvisionedModelThroughput", "", "aws:bedrock/provisionedModelThroughput:ProvisionedModelThroughput"},
		{"aws_bedrock_use_case_for_model_access", "bedrock:PutUseCaseForModelAccess", "", "aws:bedrock/useCaseForModelAccess:UseCaseForModelAccess"},
		{"aws_glue_catalog", "glue:CreateCatalog", "AWS::Glue::Catalog", "aws:glue/catalog:Catalog"},
		{"aws_glue_catalog_table_optimizer", "glue:CreateTableOptimizer", "", "aws:glue/catalogTableOptimizer:CatalogTableOptimizer"},
		{"aws_glue_partition", "glue:CreatePartition", "AWS::Glue::Partition", "aws:glue/partition:Partition"},
		{"aws_glue_partition_index", "glue:CreatePartitionIndex", "", "aws:glue/partitionIndex:PartitionIndex"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if c.pulumiType != "" {
				if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
					t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
				}
			}
		})
	}

	if d := Mappings["aws_sagemaker_labeling_job"].Delete; len(d) != 1 || d[0] != "sagemaker:StopLabelingJob" {
		t.Errorf("aws_sagemaker_labeling_job: expected Delete [sagemaker:StopLabelingJob], got %v", d)
	}
	for _, tfType := range []string{"aws_sagemaker_model_card_export_job", "aws_bedrock_use_case_for_model_access"} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}
	for _, tc := range []struct{ tfType, stop, del string }{
		{"aws_sagemaker_hyper_parameter_tuning_job", "sagemaker:StopHyperParameterTuningJob", "sagemaker:DeleteHyperParameterTuningJob"},
		{"aws_sagemaker_training_job", "sagemaker:StopTrainingJob", "sagemaker:DeleteTrainingJob"},
	} {
		d := Mappings[tc.tfType].Delete
		if len(d) != 2 || d[0] != tc.stop || d[1] != tc.del {
			t.Errorf("%s: expected Delete [%s, %s], got %v", tc.tfType, tc.stop, tc.del, d)
		}
	}
	for _, tfType := range []string{
		"aws_sagemaker_algorithm",
		"aws_sagemaker_data_quality_job_definition",
		"aws_bedrock_inference_profile",
		"aws_bedrock_provisioned_model_throughput",
		"aws_glue_partition_index",
	} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}
}

func TestRound28ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_ssm_activation", "ssm:CreateActivation", "", "aws:ssm/activation:Activation"},
		{"aws_ssm_default_patch_baseline", "ssm:RegisterDefaultPatchBaseline", "", "aws:ssm/defaultPatchBaseline:DefaultPatchBaseline"},
		{"aws_ssm_maintenance_window_target", "ssm:RegisterTargetWithMaintenanceWindow", "AWS::SSM::MaintenanceWindowTarget", "aws:ssm/maintenanceWindowTarget:MaintenanceWindowTarget"},
		{"aws_ssm_maintenance_window_task", "ssm:RegisterTaskWithMaintenanceWindow", "AWS::SSM::MaintenanceWindowTask", "aws:ssm/maintenanceWindowTask:MaintenanceWindowTask"},
		{"aws_ssm_patch_group", "ssm:RegisterPatchBaselineForPatchGroup", "", "aws:ssm/patchGroup:PatchGroup"},
		{"aws_ssm_resource_data_sync", "ssm:CreateResourceDataSync", "AWS::SSM::ResourceDataSync", "aws:ssm/resourceDataSync:ResourceDataSync"},
		{"aws_ssm_service_setting", "ssm:UpdateServiceSetting", "", "aws:ssm/serviceSetting:ServiceSetting"},
		{"aws_ssmcontacts_contact", "ssm-contacts:CreateContact", "AWS::SSMContacts::Contact", "aws:ssmcontacts/contact:Contact"},
		{"aws_ssmcontacts_contact_channel", "ssm-contacts:CreateContactChannel", "AWS::SSMContacts::ContactChannel", "aws:ssmcontacts/contactChannel:ContactChannel"},
		{"aws_ssmcontacts_plan", "ssm-contacts:UpdateContact", "AWS::SSMContacts::Plan", "aws:ssmcontacts/plan:Plan"},
		{"aws_ssmcontacts_rotation", "ssm-contacts:CreateRotation", "AWS::SSMContacts::Rotation", ""},
		{"aws_ssmincidents_replication_set", "ssm-incidents:CreateReplicationSet", "AWS::SSMIncidents::ReplicationSet", "aws:ssmincidents/replicationSet:ReplicationSet"},
		{"aws_ssmincidents_response_plan", "ssm-incidents:CreateResponsePlan", "AWS::SSMIncidents::ResponsePlan", "aws:ssmincidents/responsePlan:ResponsePlan"},
		{"aws_ssmquicksetup_configuration_manager", "ssm-quicksetup:CreateConfigurationManager", "AWS::SSMQuickSetup::ConfigurationManager", ""},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if c.pulumiType != "" {
				if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
					t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
				}
			}
		})
	}

	// aws_ssm_default_patch_baseline: RegisterDefaultPatchBaseline drives the
	// entire lifecycle (destroy re-registers the AWS-managed default).
	dpb := Mappings["aws_ssm_default_patch_baseline"]
	for name, actions := range map[string][]string{"Create": dpb.Create, "Update": dpb.Update, "Delete": dpb.Delete} {
		if len(actions) != 1 || actions[0] != "ssm:RegisterDefaultPatchBaseline" {
			t.Errorf("aws_ssm_default_patch_baseline: expected %s [ssm:RegisterDefaultPatchBaseline], got %v", name, actions)
		}
	}

	// aws_ssmcontacts_plan: every verb is ssm-contacts:UpdateContact.
	plan := Mappings["aws_ssmcontacts_plan"]
	for name, actions := range map[string][]string{"Create": plan.Create, "Update": plan.Update, "Delete": plan.Delete} {
		if len(actions) != 1 || actions[0] != "ssm-contacts:UpdateContact" {
			t.Errorf("aws_ssmcontacts_plan: expected %s [ssm-contacts:UpdateContact], got %v", name, actions)
		}
	}

	// aws_ssm_service_setting: destroy is ResetServiceSetting, not a delete.
	if d := Mappings["aws_ssm_service_setting"].Delete; len(d) != 1 || d[0] != "ssm:ResetServiceSetting" {
		t.Errorf("aws_ssm_service_setting: expected Delete [ssm:ResetServiceSetting], got %v", d)
	}

	// The hyphenated SSM sub-services must carry the hyphen in every action.
	for _, tc := range []struct{ tfType, prefix string }{
		{"aws_ssmcontacts_rotation", "ssm-contacts:"},
		{"aws_ssmincidents_response_plan", "ssm-incidents:"},
		{"aws_ssmquicksetup_configuration_manager", "ssm-quicksetup:"},
	} {
		entry := Mappings[tc.tfType]
		for _, a := range append(append([]string{}, entry.Create...), entry.Delete...) {
			if !strings.HasPrefix(a, tc.prefix) {
				t.Errorf("%s: action %q missing %s prefix", tc.tfType, a, tc.prefix)
			}
		}
	}
}

func TestRound29ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_connect_bot_association", "connect:AssociateBot", "", "aws:connect/botAssociation:BotAssociation"},
		{"aws_connect_contact_flow_module", "connect:CreateContactFlowModule", "AWS::Connect::ContactFlowModule", "aws:connect/contactFlowModule:ContactFlowModule"},
		{"aws_connect_hours_of_operation", "connect:CreateHoursOfOperation", "AWS::Connect::HoursOfOperation", "aws:connect/hoursOfOperation:HoursOfOperation"},
		{"aws_connect_instance_storage_config", "connect:AssociateInstanceStorageConfig", "AWS::Connect::InstanceStorageConfig", "aws:connect/instanceStorageConfig:InstanceStorageConfig"},
		{"aws_connect_lambda_function_association", "connect:AssociateLambdaFunction", "", "aws:connect/lambdaFunctionAssociation:LambdaFunctionAssociation"},
		{"aws_connect_phone_number", "connect:ClaimPhoneNumber", "AWS::Connect::PhoneNumber", "aws:connect/phoneNumber:PhoneNumber"},
		{"aws_connect_phone_number_contact_flow_association", "connect:AssociatePhoneNumberContactFlow", "", "aws:connect/phoneNumberContactFlowAssociation:PhoneNumberContactFlowAssociation"},
		{"aws_connect_queue", "connect:CreateQueue", "AWS::Connect::Queue", "aws:connect/queue:Queue"},
		{"aws_connect_quick_connect", "connect:CreateQuickConnect", "AWS::Connect::QuickConnect", "aws:connect/quickConnect:QuickConnect"},
		{"aws_connect_routing_profile", "connect:CreateRoutingProfile", "AWS::Connect::RoutingProfile", "aws:connect/routingProfile:RoutingProfile"},
		{"aws_connect_security_profile", "connect:CreateSecurityProfile", "AWS::Connect::SecurityProfile", "aws:connect/securityProfile:SecurityProfile"},
		{"aws_connect_user", "connect:CreateUser", "AWS::Connect::User", "aws:connect/user:User"},
		{"aws_connect_user_hierarchy_group", "connect:CreateUserHierarchyGroup", "AWS::Connect::UserHierarchyGroup", "aws:connect/userHierarchyGroup:UserHierarchyGroup"},
		{"aws_connect_user_hierarchy_structure", "connect:UpdateUserHierarchyStructure", "", "aws:connect/userHierarchyStructure:UserHierarchyStructure"},
		{"aws_connect_vocabulary", "connect:CreateVocabulary", "", "aws:connect/vocabulary:Vocabulary"},
		{"aws_appconfig_configuration_profile", "appconfig:CreateConfigurationProfile", "AWS::AppConfig::ConfigurationProfile", "aws:appconfig/configurationProfile:ConfigurationProfile"},
		{"aws_appconfig_deployment", "appconfig:StartDeployment", "AWS::AppConfig::Deployment", "aws:appconfig/deployment:Deployment"},
		{"aws_appconfig_deployment_strategy", "appconfig:CreateDeploymentStrategy", "AWS::AppConfig::DeploymentStrategy", "aws:appconfig/deploymentStrategy:DeploymentStrategy"},
		{"aws_appconfig_extension", "appconfig:CreateExtension", "AWS::AppConfig::Extension", "aws:appconfig/extension:Extension"},
		{"aws_appconfig_extension_association", "appconfig:CreateExtensionAssociation", "AWS::AppConfig::ExtensionAssociation", "aws:appconfig/extensionAssociation:ExtensionAssociation"},
		{"aws_appconfig_hosted_configuration_version", "appconfig:CreateHostedConfigurationVersion", "AWS::AppConfig::HostedConfigurationVersion", "aws:appconfig/hostedConfigurationVersion:HostedConfigurationVersion"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Associate*/Disassociate* create-delete idiom (no update API).
	for _, tc := range []struct{ tfType, assoc, disassoc string }{
		{"aws_connect_bot_association", "connect:AssociateBot", "connect:DisassociateBot"},
		{"aws_connect_lambda_function_association", "connect:AssociateLambdaFunction", "connect:DisassociateLambdaFunction"},
		{"aws_connect_phone_number_contact_flow_association", "connect:AssociatePhoneNumberContactFlow", "connect:DisassociatePhoneNumberContactFlow"},
	} {
		entry := Mappings[tc.tfType]
		if len(entry.Create) != 1 || entry.Create[0] != tc.assoc {
			t.Errorf("%s: expected Create [%s], got %v", tc.tfType, tc.assoc, entry.Create)
		}
		if len(entry.Update) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tc.tfType, entry.Update)
		}
		if len(entry.Delete) != 1 || entry.Delete[0] != tc.disassoc {
			t.Errorf("%s: expected Delete [%s], got %v", tc.tfType, tc.disassoc, entry.Delete)
		}
	}

	// aws_connect_user_hierarchy_structure is a per-instance singleton: one
	// UpdateUserHierarchyStructure call for create == update == delete.
	uhs := Mappings["aws_connect_user_hierarchy_structure"]
	for name, actions := range map[string][]string{"Create": uhs.Create, "Update": uhs.Update, "Delete": uhs.Delete} {
		if len(actions) != 1 || actions[0] != "connect:UpdateUserHierarchyStructure" {
			t.Errorf("aws_connect_user_hierarchy_structure: expected %s [connect:UpdateUserHierarchyStructure], got %v", name, actions)
		}
	}

	// aws_appconfig_deployment cannot be updated or deleted.
	dep := Mappings["aws_appconfig_deployment"]
	if len(dep.Update) != 0 || len(dep.Delete) != 0 {
		t.Errorf("aws_appconfig_deployment: expected empty Update and Delete, got Update=%v Delete=%v", dep.Update, dep.Delete)
	}

	// Immutable: empty Update.
	for _, tfType := range []string{"aws_connect_vocabulary", "aws_appconfig_hosted_configuration_version"} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}
}

func TestRound30ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_grafana_license_association", "grafana:AssociateLicense", "", "aws:grafana/licenseAssociation:LicenseAssociation"},
		{"aws_grafana_role_association", "grafana:UpdatePermissions", "", "aws:grafana/roleAssociation:RoleAssociation"},
		{"aws_grafana_workspace_api_key", "grafana:CreateWorkspaceApiKey", "", "aws:grafana/workspaceApiKey:WorkspaceApiKey"},
		{"aws_grafana_workspace_saml_configuration", "grafana:UpdateWorkspaceAuthentication", "", "aws:grafana/workspaceSamlConfiguration:WorkspaceSamlConfiguration"},
		{"aws_grafana_workspace_service_account", "grafana:CreateWorkspaceServiceAccount", "", "aws:grafana/workspaceServiceAccount:WorkspaceServiceAccount"},
		{"aws_grafana_workspace_service_account_token", "grafana:CreateWorkspaceServiceAccountToken", "", "aws:grafana/workspaceServiceAccountToken:WorkspaceServiceAccountToken"},
		{"aws_cognito_user", "cognito-idp:AdminCreateUser", "AWS::Cognito::UserPoolUser", "aws:cognito/user:User"},
		{"aws_cognito_user_in_group", "cognito-idp:AdminAddUserToGroup", "AWS::Cognito::UserPoolUserToGroupAttachment", "aws:cognito/userInGroup:UserInGroup"},
		{"aws_cognito_user_pool_ui_customization", "cognito-idp:SetUICustomization", "AWS::Cognito::UserPoolUICustomizationAttachment", "aws:cognito/userPoolUICustomization:UserPoolUICustomization"},
		{"aws_cognito_risk_configuration", "cognito-idp:SetRiskConfiguration", "AWS::Cognito::UserPoolRiskConfigurationAttachment", "aws:cognito/riskConfiguration:RiskConfiguration"},
		{"aws_cognito_managed_user_pool_client", "cognito-idp:UpdateUserPoolClient", "", "aws:cognito/managedUserPoolClient:ManagedUserPoolClient"},
		{"aws_cognito_managed_login_branding", "cognito-idp:CreateManagedLoginBranding", "AWS::Cognito::ManagedLoginBranding", "aws:cognito/managedLoginBranding:ManagedLoginBranding"},
		{"aws_cognito_log_delivery_configuration", "cognito-idp:SetLogDeliveryConfiguration", "AWS::Cognito::LogDeliveryConfiguration", "aws:cognito/logDeliveryConfiguration:LogDeliveryConfiguration"},
		{"aws_cognito_identity_pool_provider_principal_tag", "cognito-identity:SetPrincipalTagAttributeMap", "", "aws:cognito/identityPoolProviderPrincipalTag:IdentityPoolProviderPrincipalTag"},
		{"aws_datazone_asset_type", "datazone:CreateAssetType", "", "aws:datazone/assetType:AssetType"},
		{"aws_datazone_environment", "datazone:CreateEnvironment", "AWS::DataZone::Environment", "aws:datazone/environment:Environment"},
		{"aws_datazone_environment_blueprint_configuration", "datazone:PutEnvironmentBlueprintConfiguration", "AWS::DataZone::EnvironmentBlueprintConfiguration", "aws:datazone/environmentBlueprintConfiguration:EnvironmentBlueprintConfiguration"},
		{"aws_datazone_environment_profile", "datazone:CreateEnvironmentProfile", "AWS::DataZone::EnvironmentProfile", "aws:datazone/environmentProfile:EnvironmentProfile"},
		{"aws_datazone_form_type", "datazone:CreateFormType", "", "aws:datazone/formType:FormType"},
		{"aws_datazone_glossary", "datazone:CreateGlossary", "", "aws:datazone/glossary:Glossary"},
		{"aws_datazone_glossary_term", "datazone:CreateGlossaryTerm", "", "aws:datazone/glossaryTerm:GlossaryTerm"},
		{"aws_datazone_user_profile", "datazone:CreateUserProfile", "AWS::DataZone::UserProfile", "aws:datazone/userProfile:UserProfile"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Single-action singletons: create == update == delete.
	singletons := map[string]string{
		"aws_grafana_role_association":                     "grafana:UpdatePermissions",
		"aws_grafana_workspace_saml_configuration":         "grafana:UpdateWorkspaceAuthentication",
		"aws_cognito_user_pool_ui_customization":           "cognito-idp:SetUICustomization",
		"aws_cognito_risk_configuration":                   "cognito-idp:SetRiskConfiguration",
		"aws_cognito_log_delivery_configuration":           "cognito-idp:SetLogDeliveryConfiguration",
		"aws_cognito_identity_pool_provider_principal_tag": "cognito-identity:SetPrincipalTagAttributeMap",
		"aws_datazone_environment_blueprint_configuration": "datazone:PutEnvironmentBlueprintConfiguration",
	}
	for tfType, action := range singletons {
		entry := Mappings[tfType]
		if action == "datazone:PutEnvironmentBlueprintConfiguration" {
			// This one has a real DeleteEnvironmentBlueprintConfiguration.
			if len(entry.Create) != 1 || entry.Create[0] != action || len(entry.Update) != 1 || entry.Update[0] != action {
				t.Errorf("%s: expected Create/Update [%s], got C=%v U=%v", tfType, action, entry.Create, entry.Update)
			}
			continue
		}
		for name, actions := range map[string][]string{"Create": entry.Create, "Update": entry.Update, "Delete": entry.Delete} {
			if len(actions) != 1 || actions[0] != action {
				t.Errorf("%s: expected %s [%s], got %v", tfType, name, action, actions)
			}
		}
	}

	// Resources the provider never deletes.
	for _, tfType := range []string{"aws_cognito_managed_user_pool_client", "aws_datazone_user_profile"} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}

	// aws_grafana_workspace_api_key: write-only, no read.
	if r := Mappings["aws_grafana_workspace_api_key"].Read; len(r) != 0 {
		t.Errorf("aws_grafana_workspace_api_key: expected empty Read, got %v", r)
	}

	// The two Cognito Identity-service actions carry the "cognito-identity:"
	// prefix, not "cognito-idp:".
	for _, a := range Mappings["aws_cognito_identity_pool_provider_principal_tag"].Create {
		if !strings.HasPrefix(a, "cognito-identity:") {
			t.Errorf("aws_cognito_identity_pool_provider_principal_tag: action %q missing cognito-identity: prefix", a)
		}
	}
}

func TestRound31ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_media_store_container", "mediastore:CreateContainer", "AWS::MediaStore::Container", "aws:mediastore/container:Container"},
		{"aws_media_store_container_policy", "mediastore:PutContainerPolicy", "", "aws:mediastore/containerPolicy:ContainerPolicy"},
		{"aws_medialive_input_security_group", "medialive:CreateInputSecurityGroup", "AWS::MediaLive::InputSecurityGroup", "aws:medialive/inputSecurityGroup:InputSecurityGroup"},
		{"aws_medialive_multiplex", "medialive:CreateMultiplex", "AWS::MediaLive::Multiplex", "aws:medialive/multiplex:Multiplex"},
		{"aws_medialive_multiplex_program", "medialive:CreateMultiplexProgram", "AWS::MediaLive::Multiplexprogram", "aws:medialive/multiplexProgram:MultiplexProgram"},
		{"aws_iot_domain_configuration", "iot:CreateDomainConfiguration", "AWS::IoT::DomainConfiguration", "aws:iot/domainConfiguration:DomainConfiguration"},
		{"aws_iot_event_configurations", "iot:UpdateEventConfigurations", "", "aws:iot/eventConfigurations:EventConfigurations"},
		{"aws_iot_indexing_configuration", "iot:UpdateIndexingConfiguration", "", "aws:iot/indexingConfiguration:IndexingConfiguration"},
		{"aws_iot_logging_options", "iot:SetV2LoggingOptions", "AWS::IoT::Logging", "aws:iot/loggingOptions:LoggingOptions"},
		{"aws_iot_thing_principal_attachment", "iot:AttachThingPrincipal", "AWS::IoT::ThingPrincipalAttachment", "aws:iot/thingPrincipalAttachment:ThingPrincipalAttachment"},
		{"aws_verifiedpermissions_identity_source", "verifiedpermissions:CreateIdentitySource", "AWS::VerifiedPermissions::IdentitySource", "aws:verifiedpermissions/identitySource:IdentitySource"},
		{"aws_verifiedpermissions_policy", "verifiedpermissions:CreatePolicy", "AWS::VerifiedPermissions::Policy", "aws:verifiedpermissions/policy:Policy"},
		{"aws_verifiedpermissions_policy_template", "verifiedpermissions:CreatePolicyTemplate", "AWS::VerifiedPermissions::PolicyTemplate", "aws:verifiedpermissions/policyTemplate:PolicyTemplate"},
		{"aws_verifiedpermissions_schema", "verifiedpermissions:PutSchema", "", "aws:verifiedpermissions/schema:Schema"},
		{"aws_verifiedaccess_trust_provider", "ec2:CreateVerifiedAccessTrustProvider", "AWS::EC2::VerifiedAccessTrustProvider", "aws:verifiedaccess/trustProvider:TrustProvider"},
		{"aws_verifiedaccess_instance_logging_configuration", "ec2:ModifyVerifiedAccessInstanceLoggingConfiguration", "", "aws:verifiedaccess/instanceLoggingConfiguration:InstanceLoggingConfiguration"},
		{"aws_verifiedaccess_instance_trust_provider_attachment", "ec2:AttachVerifiedAccessTrustProvider", "", "aws:verifiedaccess/instanceTrustProviderAttachment:InstanceTrustProviderAttachment"},
		{"aws_oam_link", "oam:CreateLink", "AWS::Oam::Link", "aws:oam/link:Link"},
		{"aws_oam_sink", "oam:CreateSink", "AWS::Oam::Sink", "aws:oam/sink:Sink"},
		{"aws_oam_sink_policy", "oam:PutSinkPolicy", "", "aws:oam/sinkPolicy:SinkPolicy"},
		{"aws_schemas_discoverer", "schemas:CreateDiscoverer", "AWS::EventSchemas::Discoverer", "aws:schemas/discoverer:Discoverer"},
		{"aws_schemas_registry", "schemas:CreateRegistry", "AWS::EventSchemas::Registry", "aws:schemas/registry:Registry"},
		{"aws_schemas_registry_policy", "schemas:PutResourcePolicy", "AWS::EventSchemas::RegistryPolicy", "aws:schemas/registryPolicy:RegistryPolicy"},
		{"aws_schemas_schema", "schemas:CreateSchema", "AWS::EventSchemas::Schema", "aws:schemas/schema:Schema"},
		{"aws_osis_pipeline", "osis:CreatePipeline", "AWS::OSIS::Pipeline", "aws:opensearchingest/pipeline:Pipeline"},
		{"aws_osis_pipeline_endpoint", "osis:CreatePipelineEndpoint", "", "aws:opensearchingest/pipelineEndpoint:PipelineEndpoint"},
		{"aws_osis_resource_policy", "osis:PutResourcePolicy", "", "aws:opensearchingest/resourcePolicy:ResourcePolicy"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			found := false
			for _, a := range entry.Create {
				if a == c.wantAction {
					found = true
				}
			}
			if !found {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Account-level / instance singletons: create == update, delete is empty
	// (state-only no-op) except the logging config which resets via Modify.
	emptyDelete := []string{
		"aws_iot_event_configurations",
		"aws_iot_indexing_configuration",
		"aws_iot_logging_options",
		"aws_verifiedpermissions_schema",
		"aws_oam_sink_policy",
	}
	for _, tfType := range emptyDelete {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}

	// Verified Access logging config: one Modify call for C == U == D.
	{
		e := Mappings["aws_verifiedaccess_instance_logging_configuration"]
		const a = "ec2:ModifyVerifiedAccessInstanceLoggingConfiguration"
		for name, acts := range map[string][]string{"Create": e.Create, "Update": e.Update, "Delete": e.Delete} {
			if len(acts) != 1 || acts[0] != a {
				t.Errorf("aws_verifiedaccess_instance_logging_configuration: %s = %v, want [%s]", name, acts, a)
			}
		}
	}

	// Immutable attach/detach pairs: no Update.
	for _, tfType := range []string{"aws_iot_thing_principal_attachment", "aws_verifiedaccess_instance_trust_provider_attachment", "aws_osis_pipeline_endpoint"} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}

	// Verified Access resources carry the "ec2:" IAM prefix, not "verifiedaccess:".
	for _, tfType := range []string{"aws_verifiedaccess_trust_provider", "aws_verifiedaccess_instance_logging_configuration", "aws_verifiedaccess_instance_trust_provider_attachment"} {
		for _, a := range Mappings[tfType].Create {
			if !strings.HasPrefix(a, "ec2:") {
				t.Errorf("%s: action %q missing ec2: prefix", tfType, a)
			}
		}
	}

	// medialive_multiplex: provider starts on create, stops before delete.
	{
		e := Mappings["aws_medialive_multiplex"]
		if !contains(e.Create, "medialive:StartMultiplex") {
			t.Errorf("aws_medialive_multiplex: Create missing medialive:StartMultiplex, got %v", e.Create)
		}
		if !contains(e.Delete, "medialive:StopMultiplex") {
			t.Errorf("aws_medialive_multiplex: Delete missing medialive:StopMultiplex, got %v", e.Delete)
		}
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestRound32ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_transfer_access", "transfer:CreateAccess", "", "aws:transfer/access:Access"},
		{"aws_transfer_agreement", "transfer:CreateAgreement", "AWS::Transfer::Agreement", "aws:transfer/agreement:Agreement"},
		{"aws_transfer_certificate", "transfer:ImportCertificate", "AWS::Transfer::Certificate", "aws:transfer/certificate:Certificate"},
		{"aws_transfer_connector", "transfer:CreateConnector", "AWS::Transfer::Connector", "aws:transfer/connector:Connector"},
		{"aws_transfer_host_key", "transfer:ImportHostKey", "", "aws:transfer/hostKey:HostKey"},
		{"aws_transfer_profile", "transfer:CreateProfile", "AWS::Transfer::Profile", "aws:transfer/profile:Profile"},
		{"aws_transfer_ssh_key", "transfer:ImportSshPublicKey", "", "aws:transfer/sshKey:SshKey"},
		{"aws_transfer_tag", "transfer:TagResource", "", "aws:transfer/tag:Tag"},
		{"aws_transfer_web_app", "transfer:CreateWebApp", "AWS::Transfer::WebApp", "aws:transfer/webApp:WebApp"},
		{"aws_transfer_web_app_customization", "transfer:UpdateWebAppCustomization", "", "aws:transfer/webAppCustomization:WebAppCustomization"},
		{"aws_transfer_workflow", "transfer:CreateWorkflow", "AWS::Transfer::Workflow", "aws:transfer/workflow:Workflow"},
		{"aws_networkfirewall_container_association", "network-firewall:CreateContainerAssociation", "", "aws:networkfirewall/containerAssociation:ContainerAssociation"},
		{"aws_networkfirewall_firewall_transit_gateway_attachment_accepter", "network-firewall:AcceptNetworkFirewallTransitGatewayAttachment", "", "aws:networkfirewall/firewallTransitGatewayAttachmentAccepter:FirewallTransitGatewayAttachmentAccepter"},
		{"aws_networkfirewall_logging_configuration", "network-firewall:UpdateLoggingConfiguration", "AWS::NetworkFirewall::LoggingConfiguration", "aws:networkfirewall/loggingConfiguration:LoggingConfiguration"},
		{"aws_networkfirewall_resource_policy", "network-firewall:PutResourcePolicy", "", "aws:networkfirewall/resourcePolicy:ResourcePolicy"},
		{"aws_networkfirewall_tls_inspection_configuration", "network-firewall:CreateTLSInspectionConfiguration", "AWS::NetworkFirewall::TLSInspectionConfiguration", "aws:networkfirewall/tlsInspectionConfiguration:TlsInspectionConfiguration"},
		{"aws_networkfirewall_vpc_endpoint_association", "network-firewall:CreateVpcEndpointAssociation", "AWS::NetworkFirewall::VpcEndpointAssociation", "aws:networkfirewall/vpcEndpointAssociation:VpcEndpointAssociation"},
		{"aws_networkmonitor_monitor", "networkmonitor:CreateMonitor", "", "aws:networkmonitor/monitor:Monitor"},
		{"aws_networkmonitor_probe", "networkmonitor:CreateProbe", "", "aws:networkmonitor/probe:Probe"},
		{"aws_dx_hosted_private_virtual_interface", "directconnect:AllocatePrivateVirtualInterface", "", "aws:directconnect/hostedPrivateVirtualInterface:HostedPrivateVirtualInterface"},
		{"aws_dx_hosted_private_virtual_interface_accepter", "directconnect:ConfirmPrivateVirtualInterface", "", "aws:directconnect/hostedPrivateVirtualInterfaceAccepter:HostedPrivateVirtualInterfaceAccepter"},
		{"aws_dx_hosted_public_virtual_interface", "directconnect:AllocatePublicVirtualInterface", "", "aws:directconnect/hostedPublicVirtualInterface:HostedPublicVirtualInterface"},
		{"aws_dx_hosted_public_virtual_interface_accepter", "directconnect:ConfirmPublicVirtualInterface", "", "aws:directconnect/hostedPublicVirtualInterfaceAccepter:HostedPublicVirtualInterfaceAccepter"},
		{"aws_dx_hosted_transit_virtual_interface", "directconnect:AllocateTransitVirtualInterface", "", "aws:directconnect/hostedTransitVirtualInterface:HostedTransitVirtualInterface"},
		{"aws_dx_hosted_transit_virtual_interface_accepter", "directconnect:ConfirmTransitVirtualInterface", "", "aws:directconnect/hostedTransitVirtualInterfaceAcceptor:HostedTransitVirtualInterfaceAcceptor"},
		{"aws_dx_hosted_connection", "directconnect:AllocateHostedConnection", "", "aws:directconnect/hostedConnection:HostedConnection"},
		{"aws_dx_macsec_key_association", "directconnect:AssociateMacSecKey", "", "aws:directconnect/macsecKeyAssociation:MacsecKeyAssociation"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Immutable resources: no Update action.
	for _, tfType := range []string{
		"aws_transfer_ssh_key", "aws_transfer_workflow",
		"aws_networkfirewall_firewall_transit_gateway_attachment_accepter",
		"aws_networkfirewall_vpc_endpoint_association",
		"aws_dx_hosted_private_virtual_interface", "aws_dx_hosted_public_virtual_interface",
		"aws_dx_hosted_transit_virtual_interface", "aws_dx_hosted_connection",
		"aws_dx_macsec_key_association",
	} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}

	// aws_transfer_ssh_key: import/delete only, no read.
	if r := Mappings["aws_transfer_ssh_key"].Read; len(r) != 0 {
		t.Errorf("aws_transfer_ssh_key: expected empty Read, got %v", r)
	}

	// Network Firewall carries the hyphenated "network-firewall:" IAM prefix.
	for _, tfType := range []string{"aws_networkfirewall_container_association", "aws_networkfirewall_logging_configuration", "aws_networkfirewall_resource_policy"} {
		for _, a := range Mappings[tfType].Create {
			if !strings.HasPrefix(a, "network-firewall:") {
				t.Errorf("%s: action %q missing network-firewall: prefix", tfType, a)
			}
		}
	}

	// networkfirewall_logging_configuration: one Update call for C == U == D.
	{
		e := Mappings["aws_networkfirewall_logging_configuration"]
		const a = "network-firewall:UpdateLoggingConfiguration"
		for name, acts := range map[string][]string{"Create": e.Create, "Update": e.Update, "Delete": e.Delete} {
			if len(acts) != 1 || acts[0] != a {
				t.Errorf("aws_networkfirewall_logging_configuration: %s = %v, want [%s]", name, acts, a)
			}
		}
	}

	// The Direct Connect hosted VIFs all read via DescribeVirtualInterfaces and
	// destroy via DeleteVirtualInterface.
	for _, tfType := range []string{
		"aws_dx_hosted_private_virtual_interface", "aws_dx_hosted_private_virtual_interface_accepter",
		"aws_dx_hosted_public_virtual_interface", "aws_dx_hosted_public_virtual_interface_accepter",
		"aws_dx_hosted_transit_virtual_interface", "aws_dx_hosted_transit_virtual_interface_accepter",
	} {
		e := Mappings[tfType]
		if !contains(e.Read, "directconnect:DescribeVirtualInterfaces") {
			t.Errorf("%s: Read missing directconnect:DescribeVirtualInterfaces, got %v", tfType, e.Read)
		}
		if !contains(e.Delete, "directconnect:DeleteVirtualInterface") {
			t.Errorf("%s: Delete missing directconnect:DeleteVirtualInterface, got %v", tfType, e.Delete)
		}
	}
}

func TestRound33ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_guardduty_detector_feature", "guardduty:UpdateDetector", "", "aws:guardduty/detectorFeature:DetectorFeature"},
		{"aws_guardduty_filter", "guardduty:CreateFilter", "AWS::GuardDuty::Filter", "aws:guardduty/filter:Filter"},
		{"aws_guardduty_invite_accepter", "guardduty:AcceptInvitation", "", "aws:guardduty/inviteAccepter:InviteAccepter"},
		{"aws_guardduty_ipset", "guardduty:CreateIPSet", "AWS::GuardDuty::IPSet", "aws:guardduty/iPSet:IPSet"},
		{"aws_guardduty_malware_protection_plan", "guardduty:CreateMalwareProtectionPlan", "AWS::GuardDuty::MalwareProtectionPlan", "aws:guardduty/malwareProtectionPlan:MalwareProtectionPlan"},
		{"aws_guardduty_member", "guardduty:CreateMembers", "AWS::GuardDuty::Member", "aws:guardduty/member:Member"},
		{"aws_guardduty_member_detector_feature", "guardduty:UpdateMemberDetectors", "", "aws:guardduty/memberDetectorFeature:MemberDetectorFeature"},
		{"aws_guardduty_organization_admin_account", "guardduty:EnableOrganizationAdminAccount", "", "aws:guardduty/organizationAdminAccount:OrganizationAdminAccount"},
		{"aws_guardduty_organization_configuration", "guardduty:UpdateOrganizationConfiguration", "", "aws:guardduty/organizationConfiguration:OrganizationConfiguration"},
		{"aws_guardduty_organization_configuration_feature", "guardduty:UpdateOrganizationConfiguration", "", "aws:guardduty/organizationConfigurationFeature:OrganizationConfigurationFeature"},
		{"aws_guardduty_publishing_destination", "guardduty:CreatePublishingDestination", "AWS::GuardDuty::PublishingDestination", "aws:guardduty/publishingDestination:PublishingDestination"},
		{"aws_guardduty_threatintelset", "guardduty:CreateThreatIntelSet", "AWS::GuardDuty::ThreatIntelSet", "aws:guardduty/threatIntelSet:ThreatIntelSet"},
		{"aws_macie2_classification_export_configuration", "macie2:PutClassificationExportConfiguration", "", "aws:macie2/classificationExportConfiguration:ClassificationExportConfiguration"},
		{"aws_macie2_custom_data_identifier", "macie2:CreateCustomDataIdentifier", "AWS::Macie::CustomDataIdentifier", "aws:macie/customDataIdentifier:CustomDataIdentifier"},
		{"aws_macie2_findings_filter", "macie2:CreateFindingsFilter", "AWS::Macie::FindingsFilter", "aws:macie/findingsFilter:FindingsFilter"},
		{"aws_macie2_invitation_accepter", "macie2:AcceptInvitation", "", "aws:macie2/invitationAccepter:InvitationAccepter"},
		{"aws_macie2_member", "macie2:CreateMember", "", "aws:macie2/member:Member"},
		{"aws_macie2_organization_admin_account", "macie2:EnableOrganizationAdminAccount", "", "aws:macie2/organizationAdminAccount:OrganizationAdminAccount"},
		{"aws_macie2_organization_configuration", "macie2:UpdateOrganizationConfiguration", "", "aws:macie2/organizationConfiguration:OrganizationConfiguration"},
		{"aws_detective_graph", "detective:CreateGraph", "AWS::Detective::Graph", "aws:detective/graph:Graph"},
		{"aws_detective_invitation_accepter", "detective:AcceptInvitation", "", "aws:detective/invitationAccepter:InvitationAccepter"},
		{"aws_detective_member", "detective:CreateMembers", "AWS::Detective::MemberInvitation", "aws:detective/member:Member"},
		{"aws_detective_organization_admin_account", "detective:EnableOrganizationAdminAccount", "AWS::Detective::OrganizationAdmin", "aws:detective/organizationAdminAccount:OrganizationAdminAccount"},
		{"aws_detective_organization_configuration", "detective:UpdateOrganizationConfiguration", "", "aws:detective/organizationConfiguration:OrganizationConfiguration"},
		{"aws_securitylake_aws_log_source", "securitylake:CreateAwsLogSource", "AWS::SecurityLake::AwsLogSource", "aws:securitylake/awsLogSource:AwsLogSource"},
		{"aws_securitylake_custom_log_source", "securitylake:CreateCustomLogSource", "", "aws:securitylake/customLogSource:CustomLogSource"},
		{"aws_securitylake_data_lake", "securitylake:CreateDataLake", "AWS::SecurityLake::DataLake", "aws:securitylake/dataLake:DataLake"},
		{"aws_securitylake_subscriber", "securitylake:CreateSubscriber", "AWS::SecurityLake::Subscriber", "aws:securitylake/subscriber:Subscriber"},
		{"aws_securitylake_subscriber_notification", "securitylake:CreateSubscriberNotification", "AWS::SecurityLake::SubscriberNotification", "aws:securitylake/subscriberNotification:SubscriberNotification"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Feature toggles: one action for C == U == D.
	for tfType, action := range map[string]string{
		"aws_guardduty_detector_feature":                   "guardduty:UpdateDetector",
		"aws_guardduty_member_detector_feature":            "guardduty:UpdateMemberDetectors",
		"aws_guardduty_organization_configuration_feature": "guardduty:UpdateOrganizationConfiguration",
	} {
		e := Mappings[tfType]
		for name, acts := range map[string][]string{"Create": e.Create, "Update": e.Update, "Delete": e.Delete} {
			if len(acts) != 1 || acts[0] != action {
				t.Errorf("%s: %s = %v, want [%s]", tfType, name, acts, action)
			}
		}
	}

	// Persistent org-level configs: no destroy.
	for _, tfType := range []string{
		"aws_guardduty_organization_configuration",
		"aws_macie2_organization_configuration",
		"aws_detective_organization_configuration",
	} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}

	// Immutable resources: no Update.
	for _, tfType := range []string{
		"aws_guardduty_invite_accepter", "aws_guardduty_organization_admin_account",
		"aws_macie2_custom_data_identifier", "aws_macie2_invitation_accepter",
		"aws_macie2_organization_admin_account",
		"aws_detective_graph", "aws_detective_invitation_accepter", "aws_detective_member",
		"aws_detective_organization_admin_account",
		"aws_securitylake_aws_log_source", "aws_securitylake_custom_log_source",
	} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}

	// aws_detective_organization_admin_account read action is singular.
	if r := Mappings["aws_detective_organization_admin_account"].Read; len(r) != 1 || r[0] != "detective:ListOrganizationAdminAccount" {
		t.Errorf("aws_detective_organization_admin_account: Read = %v, want [detective:ListOrganizationAdminAccount]", r)
	}

	// aws_securitylake_subscriber_notification: no read action.
	if r := Mappings["aws_securitylake_subscriber_notification"].Read; len(r) != 0 {
		t.Errorf("aws_securitylake_subscriber_notification: expected empty Read, got %v", r)
	}
}

func TestRound34ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_datasync_agent", "datasync:CreateAgent", "AWS::DataSync::Agent", "aws:datasync/agent:Agent"},
		{"aws_datasync_task", "datasync:CreateTask", "AWS::DataSync::Task", "aws:datasync/task:Task"},
		{"aws_datasync_location_azure_blob", "datasync:CreateLocationAzureBlob", "AWS::DataSync::LocationAzureBlob", "aws:datasync/locationAzureBlob:LocationAzureBlob"},
		{"aws_datasync_location_efs", "datasync:CreateLocationEfs", "AWS::DataSync::LocationEFS", "aws:datasync/efsLocation:EfsLocation"},
		{"aws_datasync_location_fsx_lustre_file_system", "datasync:CreateLocationFsxLustre", "AWS::DataSync::LocationFSxLustre", "aws:datasync/locationFsxLustre:LocationFsxLustre"},
		{"aws_datasync_location_fsx_ontap_file_system", "datasync:CreateLocationFsxOntap", "AWS::DataSync::LocationFSxONTAP", "aws:datasync/locationFsxOntapFileSystem:LocationFsxOntapFileSystem"},
		{"aws_datasync_location_fsx_openzfs_file_system", "datasync:CreateLocationFsxOpenZfs", "AWS::DataSync::LocationFSxOpenZFS", "aws:datasync/fsxOpenZfsFileSystem:FsxOpenZfsFileSystem"},
		{"aws_datasync_location_fsx_windows_file_system", "datasync:CreateLocationFsxWindows", "AWS::DataSync::LocationFSxWindows", "aws:datasync/locationFsxWindows:LocationFsxWindows"},
		{"aws_datasync_location_hdfs", "datasync:CreateLocationHdfs", "AWS::DataSync::LocationHDFS", "aws:datasync/locationHdfs:LocationHdfs"},
		{"aws_datasync_location_nfs", "datasync:CreateLocationNfs", "AWS::DataSync::LocationNFS", "aws:datasync/nfsLocation:NfsLocation"},
		{"aws_datasync_location_object_storage", "datasync:CreateLocationObjectStorage", "AWS::DataSync::LocationObjectStorage", "aws:datasync/locationObjectStorage:LocationObjectStorage"},
		{"aws_datasync_location_s3", "datasync:CreateLocationS3", "AWS::DataSync::LocationS3", "aws:datasync/s3Location:S3Location"},
		{"aws_datasync_location_smb", "datasync:CreateLocationSmb", "AWS::DataSync::LocationSMB", "aws:datasync/locationSmb:LocationSmb"},
		{"aws_storagegateway_cache", "storagegateway:AddCache", "", "aws:storagegateway/cache:Cache"},
		{"aws_storagegateway_cached_iscsi_volume", "storagegateway:CreateCachediSCSIVolume", "", "aws:storagegateway/cachesIscsiVolume:CachesIscsiVolume"},
		{"aws_storagegateway_file_system_association", "storagegateway:AssociateFileSystem", "", "aws:storagegateway/fileSystemAssociation:FileSystemAssociation"},
		{"aws_storagegateway_gateway", "storagegateway:ActivateGateway", "", "aws:storagegateway/gateway:Gateway"},
		{"aws_storagegateway_nfs_file_share", "storagegateway:CreateNFSFileShare", "", "aws:storagegateway/nfsFileShare:NfsFileShare"},
		{"aws_storagegateway_smb_file_share", "storagegateway:CreateSMBFileShare", "", "aws:storagegateway/smbFileShare:SmbFileShare"},
		{"aws_storagegateway_stored_iscsi_volume", "storagegateway:CreateStorediSCSIVolume", "", "aws:storagegateway/storedIscsiVolume:StoredIscsiVolume"},
		{"aws_storagegateway_tape_pool", "storagegateway:CreateTapePool", "", "aws:storagegateway/tapePool:TapePool"},
		{"aws_storagegateway_upload_buffer", "storagegateway:AddUploadBuffer", "", "aws:storagegateway/uploadBuffer:UploadBuffer"},
		{"aws_storagegateway_working_storage", "storagegateway:AddWorkingStorage", "", "aws:storagegateway/workingStorage:WorkingStorage"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Every DataSync location destroys via the generic datasync:DeleteLocation.
	for _, tfType := range []string{
		"aws_datasync_location_azure_blob", "aws_datasync_location_efs",
		"aws_datasync_location_fsx_lustre_file_system", "aws_datasync_location_fsx_ontap_file_system",
		"aws_datasync_location_fsx_openzfs_file_system", "aws_datasync_location_fsx_windows_file_system",
		"aws_datasync_location_hdfs", "aws_datasync_location_nfs",
		"aws_datasync_location_object_storage", "aws_datasync_location_s3", "aws_datasync_location_smb",
	} {
		if d := Mappings[tfType].Delete; len(d) != 1 || d[0] != "datasync:DeleteLocation" {
			t.Errorf("%s: Delete = %v, want [datasync:DeleteLocation]", tfType, d)
		}
	}

	// The EFS / FSx / S3 DataSync locations are immutable (no Update).
	for _, tfType := range []string{
		"aws_datasync_location_efs", "aws_datasync_location_fsx_lustre_file_system",
		"aws_datasync_location_fsx_ontap_file_system", "aws_datasync_location_fsx_openzfs_file_system",
		"aws_datasync_location_fsx_windows_file_system", "aws_datasync_location_s3",
	} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}

	// Storage Gateway capacity resources have no delete API.
	for _, tfType := range []string{"aws_storagegateway_cache", "aws_storagegateway_upload_buffer", "aws_storagegateway_working_storage"} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}
}

func TestRound35ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_imagebuilder_component", "imagebuilder:CreateComponent", "AWS::ImageBuilder::Component", "aws:imagebuilder/component:Component"},
		{"aws_imagebuilder_container_recipe", "imagebuilder:CreateContainerRecipe", "AWS::ImageBuilder::ContainerRecipe", "aws:imagebuilder/containerRecipe:ContainerRecipe"},
		{"aws_imagebuilder_distribution_configuration", "imagebuilder:CreateDistributionConfiguration", "AWS::ImageBuilder::DistributionConfiguration", "aws:imagebuilder/distributionConfiguration:DistributionConfiguration"},
		{"aws_imagebuilder_infrastructure_configuration", "imagebuilder:CreateInfrastructureConfiguration", "AWS::ImageBuilder::InfrastructureConfiguration", "aws:imagebuilder/infrastructureConfiguration:InfrastructureConfiguration"},
		{"aws_imagebuilder_lifecycle_policy", "imagebuilder:CreateLifecyclePolicy", "AWS::ImageBuilder::LifecyclePolicy", "aws:imagebuilder/lifecyclePolicy:LifecyclePolicy"},
		{"aws_imagebuilder_workflow", "imagebuilder:CreateWorkflow", "AWS::ImageBuilder::Workflow", "aws:imagebuilder/workflow:Workflow"},
		{"aws_servicecatalog_budget_resource_association", "servicecatalog:AssociateBudgetWithResource", "", "aws:servicecatalog/budgetResourceAssociation:BudgetResourceAssociation"},
		{"aws_servicecatalog_constraint", "servicecatalog:CreateConstraint", "", "aws:servicecatalog/constraint:Constraint"},
		{"aws_servicecatalog_organizations_access", "servicecatalog:EnableAWSOrganizationsAccess", "", "aws:servicecatalog/organizationsAccess:OrganizationsAccess"},
		{"aws_servicecatalog_portfolio_share", "servicecatalog:CreatePortfolioShare", "AWS::ServiceCatalog::PortfolioShare", "aws:servicecatalog/portfolioShare:PortfolioShare"},
		{"aws_servicecatalog_principal_portfolio_association", "servicecatalog:AssociatePrincipalWithPortfolio", "AWS::ServiceCatalog::PortfolioPrincipalAssociation", "aws:servicecatalog/principalPortfolioAssociation:PrincipalPortfolioAssociation"},
		{"aws_servicecatalog_product_portfolio_association", "servicecatalog:AssociateProductWithPortfolio", "AWS::ServiceCatalog::PortfolioProductAssociation", "aws:servicecatalog/productPortfolioAssociation:ProductPortfolioAssociation"},
		{"aws_servicecatalog_provisioned_product", "servicecatalog:ProvisionProduct", "AWS::ServiceCatalog::CloudFormationProvisionedProduct", "aws:servicecatalog/provisionedProduct:ProvisionedProduct"},
		{"aws_servicecatalog_provisioning_artifact", "servicecatalog:CreateProvisioningArtifact", "", "aws:servicecatalog/provisioningArtifact:ProvisioningArtifact"},
		{"aws_servicecatalog_service_action", "servicecatalog:CreateServiceAction", "AWS::ServiceCatalog::ServiceAction", "aws:servicecatalog/serviceAction:ServiceAction"},
		{"aws_servicecatalog_tag_option", "servicecatalog:CreateTagOption", "AWS::ServiceCatalog::TagOption", "aws:servicecatalog/tagOption:TagOption"},
		{"aws_servicecatalog_tag_option_resource_association", "servicecatalog:AssociateTagOptionWithResource", "AWS::ServiceCatalog::TagOptionAssociation", "aws:servicecatalog/tagOptionResourceAssociation:TagOptionResourceAssociation"},
		{"aws_appstream_fleet_stack_association", "appstream:AssociateFleet", "AWS::AppStream::StackFleetAssociation", "aws:appstream/fleetStackAssociation:FleetStackAssociation"},
		{"aws_appstream_image_builder", "appstream:CreateImageBuilder", "AWS::AppStream::ImageBuilder", "aws:appstream/imageBuilder:ImageBuilder"},
		{"aws_appstream_user", "appstream:CreateUser", "AWS::AppStream::User", "aws:appstream/user:User"},
		{"aws_appstream_user_stack_association", "appstream:BatchAssociateUserStack", "AWS::AppStream::StackUserAssociation", "aws:appstream/userStackAssociation:UserStackAssociation"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Immutable Image Builder resources (versioned): no Update.
	for _, tfType := range []string{"aws_imagebuilder_component", "aws_imagebuilder_container_recipe", "aws_imagebuilder_workflow"} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}

	// Service Catalog association resources: Associate on create, Disassociate
	// on delete, no update.
	assoc := map[string][2]string{
		"aws_servicecatalog_budget_resource_association":     {"servicecatalog:AssociateBudgetWithResource", "servicecatalog:DisassociateBudgetFromResource"},
		"aws_servicecatalog_principal_portfolio_association": {"servicecatalog:AssociatePrincipalWithPortfolio", "servicecatalog:DisassociatePrincipalFromPortfolio"},
		"aws_servicecatalog_product_portfolio_association":   {"servicecatalog:AssociateProductWithPortfolio", "servicecatalog:DisassociateProductFromPortfolio"},
		"aws_servicecatalog_tag_option_resource_association": {"servicecatalog:AssociateTagOptionWithResource", "servicecatalog:DisassociateTagOptionFromResource"},
	}
	for tfType, pair := range assoc {
		e := Mappings[tfType]
		if len(e.Create) != 1 || e.Create[0] != pair[0] {
			t.Errorf("%s: Create = %v, want [%s]", tfType, e.Create, pair[0])
		}
		if len(e.Delete) != 1 || e.Delete[0] != pair[1] {
			t.Errorf("%s: Delete = %v, want [%s]", tfType, e.Delete, pair[1])
		}
		if len(e.Update) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, e.Update)
		}
	}

	// aws_servicecatalog_provisioned_product: ProvisionProduct / TerminateProvisionedProduct.
	{
		e := Mappings["aws_servicecatalog_provisioned_product"]
		if !contains(e.Delete, "servicecatalog:TerminateProvisionedProduct") {
			t.Errorf("aws_servicecatalog_provisioned_product: Delete missing TerminateProvisionedProduct, got %v", e.Delete)
		}
	}

	// aws_appstream_user: enable/disable on both create and update.
	{
		e := Mappings["aws_appstream_user"]
		if !contains(e.Update, "appstream:EnableUser") || !contains(e.Update, "appstream:DisableUser") {
			t.Errorf("aws_appstream_user: Update = %v, want Enable+Disable", e.Update)
		}
	}
}

func TestRound36ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_workspacesweb_browser_settings", "workspaces-web:CreateBrowserSettings", "AWS::WorkSpacesWeb::BrowserSettings", "aws:workspacesweb/browserSettings:BrowserSettings"},
		{"aws_workspacesweb_browser_settings_association", "workspaces-web:AssociateBrowserSettings", "", "aws:workspacesweb/browserSettingsAssociation:BrowserSettingsAssociation"},
		{"aws_workspacesweb_data_protection_settings", "workspaces-web:CreateDataProtectionSettings", "AWS::WorkSpacesWeb::DataProtectionSettings", "aws:workspacesweb/dataProtectionSettings:DataProtectionSettings"},
		{"aws_workspacesweb_data_protection_settings_association", "workspaces-web:AssociateDataProtectionSettings", "", "aws:workspacesweb/dataProtectionSettingsAssociation:DataProtectionSettingsAssociation"},
		{"aws_workspacesweb_identity_provider", "workspaces-web:CreateIdentityProvider", "AWS::WorkSpacesWeb::IdentityProvider", "aws:workspacesweb/identityProvider:IdentityProvider"},
		{"aws_workspacesweb_ip_access_settings", "workspaces-web:CreateIpAccessSettings", "AWS::WorkSpacesWeb::IpAccessSettings", "aws:workspacesweb/ipAccessSettings:IpAccessSettings"},
		{"aws_workspacesweb_ip_access_settings_association", "workspaces-web:AssociateIpAccessSettings", "", "aws:workspacesweb/ipAccessSettingsAssociation:IpAccessSettingsAssociation"},
		{"aws_workspacesweb_network_settings", "workspaces-web:CreateNetworkSettings", "AWS::WorkSpacesWeb::NetworkSettings", "aws:workspacesweb/networkSettings:NetworkSettings"},
		{"aws_workspacesweb_network_settings_association", "workspaces-web:AssociateNetworkSettings", "", "aws:workspacesweb/networkSettingsAssociation:NetworkSettingsAssociation"},
		{"aws_workspacesweb_portal", "workspaces-web:CreatePortal", "AWS::WorkSpacesWeb::Portal", "aws:workspacesweb/portal:Portal"},
		{"aws_workspacesweb_session_logger", "workspaces-web:CreateSessionLogger", "AWS::WorkSpacesWeb::SessionLogger", "aws:workspacesweb/sessionLogger:SessionLogger"},
		{"aws_workspacesweb_session_logger_association", "workspaces-web:AssociateSessionLogger", "", "aws:workspacesweb/sessionLoggerAssociation:SessionLoggerAssociation"},
		{"aws_workspacesweb_trust_store", "workspaces-web:CreateTrustStore", "AWS::WorkSpacesWeb::TrustStore", "aws:workspacesweb/trustStore:TrustStore"},
		{"aws_workspacesweb_trust_store_association", "workspaces-web:AssociateTrustStore", "", "aws:workspacesweb/trustStoreAssociation:TrustStoreAssociation"},
		{"aws_workspacesweb_user_access_logging_settings", "workspaces-web:CreateUserAccessLoggingSettings", "AWS::WorkSpacesWeb::UserAccessLoggingSettings", "aws:workspacesweb/userAccessLoggingSettings:UserAccessLoggingSettings"},
		{"aws_workspacesweb_user_access_logging_settings_association", "workspaces-web:AssociateUserAccessLoggingSettings", "", "aws:workspacesweb/userAccessLoggingSettingsAssociation:UserAccessLoggingSettingsAssociation"},
		{"aws_workspacesweb_user_settings", "workspaces-web:CreateUserSettings", "AWS::WorkSpacesWeb::UserSettings", "aws:workspacesweb/userSettings:UserSettings"},
		{"aws_workspacesweb_user_settings_association", "workspaces-web:AssociateUserSettings", "", "aws:workspacesweb/userSettingsAssociation:UserSettingsAssociation"},
		{"aws_prometheus_alert_manager_definition", "aps:CreateAlertManagerDefinition", "", "aws:amp/alertManagerDefinition:AlertManagerDefinition"},
		{"aws_prometheus_anomaly_detector", "aps:CreateAnomalyDetector", "", "aws:amp/anomalyDetector:AnomalyDetector"},
		{"aws_prometheus_query_logging_configuration", "aps:CreateQueryLoggingConfiguration", "", "aws:amp/queryLoggingConfiguration:QueryLoggingConfiguration"},
		{"aws_prometheus_resource_policy", "aps:PutResourcePolicy", "AWS::APS::ResourcePolicy", "aws:amp/resourcePolicy:ResourcePolicy"},
		{"aws_prometheus_rule_group_namespace", "aps:CreateRuleGroupsNamespace", "AWS::APS::RuleGroupsNamespace", "aws:amp/ruleGroupNamespace:RuleGroupNamespace"},
		{"aws_prometheus_scraper", "aps:CreateScraper", "AWS::APS::Scraper", "aws:amp/scraper:Scraper"},
		{"aws_prometheus_scraper_logging_configuration", "aps:UpdateScraperLoggingConfiguration", "", "aws:amp/scraperLoggingConfiguration:ScraperLoggingConfiguration"},
		{"aws_prometheus_workspace_configuration", "aps:UpdateWorkspaceConfiguration", "", "aws:amp/workspaceConfiguration:WorkspaceConfiguration"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Every WorkSpaces Web action carries the hyphenated "workspaces-web:" prefix.
	for tfType, entry := range Mappings {
		if !strings.HasPrefix(tfType, "aws_workspacesweb_") {
			continue
		}
		for _, group := range [][]string{entry.Create, entry.Read, entry.Update, entry.Delete} {
			for _, a := range group {
				if !strings.HasPrefix(a, "workspaces-web:") {
					t.Errorf("%s: action %q missing workspaces-web: prefix", tfType, a)
				}
			}
		}
	}

	// The 8 "..._association" WorkSpaces Web resources are immutable and
	// Disassociate on delete.
	for _, x := range []string{"browser_settings", "data_protection_settings", "ip_access_settings", "network_settings", "session_logger", "trust_store", "user_access_logging_settings", "user_settings"} {
		tfType := "aws_workspacesweb_" + x + "_association"
		e := Mappings[tfType]
		if len(e.Update) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, e.Update)
		}
		if len(e.Delete) != 1 || !strings.HasPrefix(e.Delete[0], "workspaces-web:Disassociate") {
			t.Errorf("%s: Delete = %v, want a single Disassociate* action", tfType, e.Delete)
		}
	}

	// aws_prometheus_workspace_configuration: persistent, no destroy.
	if d := Mappings["aws_prometheus_workspace_configuration"].Delete; len(d) != 0 {
		t.Errorf("aws_prometheus_workspace_configuration: expected empty Delete, got %v", d)
	}

	// aws_prometheus_resource_policy: Put for create + update.
	{
		e := Mappings["aws_prometheus_resource_policy"]
		if len(e.Create) != 1 || e.Create[0] != "aps:PutResourcePolicy" || len(e.Update) != 1 || e.Update[0] != "aps:PutResourcePolicy" {
			t.Errorf("aws_prometheus_resource_policy: C=%v U=%v, want both [aps:PutResourcePolicy]", e.Create, e.Update)
		}
	}
}

func TestRound37ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_sesv2_account_suppression_attributes", "ses:PutAccountSuppressionAttributes", "", "aws:sesv2/accountSuppressionAttributes:AccountSuppressionAttributes"},
		{"aws_sesv2_account_vdm_attributes", "ses:PutAccountVdmAttributes", "", "aws:sesv2/accountVdmAttributes:AccountVdmAttributes"},
		{"aws_sesv2_configuration_set_event_destination", "ses:CreateConfigurationSetEventDestination", "", "aws:sesv2/configurationSetEventDestination:ConfigurationSetEventDestination"},
		{"aws_sesv2_contact_list", "ses:CreateContactList", "AWS::SES::ContactList", "aws:sesv2/contactList:ContactList"},
		{"aws_sesv2_dedicated_ip_assignment", "ses:PutDedicatedIpInPool", "", "aws:sesv2/dedicatedIpAssignment:DedicatedIpAssignment"},
		{"aws_sesv2_dedicated_ip_pool", "ses:CreateDedicatedIpPool", "AWS::SES::DedicatedIpPool", "aws:sesv2/dedicatedIpPool:DedicatedIpPool"},
		{"aws_sesv2_email_identity", "ses:CreateEmailIdentity", "AWS::SES::EmailIdentity", "aws:sesv2/emailIdentity:EmailIdentity"},
		{"aws_sesv2_email_identity_feedback_attributes", "ses:PutEmailIdentityFeedbackAttributes", "", "aws:sesv2/emailIdentityFeedbackAttributes:EmailIdentityFeedbackAttributes"},
		{"aws_sesv2_email_identity_mail_from_attributes", "ses:PutEmailIdentityMailFromAttributes", "", "aws:sesv2/emailIdentityMailFromAttributes:EmailIdentityMailFromAttributes"},
		{"aws_sesv2_email_identity_policy", "ses:CreateEmailIdentityPolicy", "", "aws:sesv2/emailIdentityPolicy:EmailIdentityPolicy"},
		{"aws_sesv2_multi_region_endpoint", "ses:CreateMultiRegionEndpoint", "AWS::SES::MultiRegionEndpoint", "aws:sesv2/multiRegionEndpoint:MultiRegionEndpoint"},
		{"aws_sesv2_tenant", "ses:CreateTenant", "AWS::SES::Tenant", "aws:sesv2/tenant:Tenant"},
		{"aws_sesv2_tenant_resource_association", "ses:CreateTenantResourceAssociation", "", "aws:sesv2/tenantResourceAssociation:TenantResourceAssociation"},
		{"aws_ses_active_receipt_rule_set", "ses:SetActiveReceiptRuleSet", "", "aws:ses/activeReceiptRuleSet:ActiveReceiptRuleSet"},
		{"aws_ses_configuration_set", "ses:CreateConfigurationSet", "", "aws:ses/configurationSet:ConfigurationSet"},
		{"aws_ses_domain_dkim", "ses:VerifyDomainDkim", "", "aws:ses/domainDkim:DomainDkim"},
		{"aws_ses_domain_mail_from", "ses:SetIdentityMailFromDomain", "", "aws:ses/mailFrom:MailFrom"},
		{"aws_ses_event_destination", "ses:CreateConfigurationSetEventDestination", "", "aws:ses/eventDestination:EventDestination"},
		{"aws_ses_identity_notification_topic", "ses:SetIdentityNotificationTopic", "", "aws:ses/identityNotificationTopic:IdentityNotificationTopic"},
		{"aws_ses_identity_policy", "ses:PutIdentityPolicy", "", "aws:ses/identityPolicy:IdentityPolicy"},
		{"aws_ses_receipt_filter", "ses:CreateReceiptFilter", "AWS::SES::ReceiptFilter", "aws:ses/receiptFilter:ReceiptFilter"},
		{"aws_ses_receipt_rule", "ses:CreateReceiptRule", "AWS::SES::ReceiptRule", "aws:ses/receiptRule:ReceiptRule"},
		{"aws_ses_receipt_rule_set", "ses:CreateReceiptRuleSet", "AWS::SES::ReceiptRuleSet", "aws:ses/receiptRuleSet:ReceiptRuleSet"},
		{"aws_ses_template", "ses:CreateTemplate", "AWS::SES::Template", "aws:ses/template:Template"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// aws_ses_domain_identity_verification is read-only (makes no changes).
	{
		e := Mappings["aws_ses_domain_identity_verification"]
		if len(e.Create) != 0 || len(e.Update) != 0 || len(e.Delete) != 0 {
			t.Errorf("aws_ses_domain_identity_verification: expected only Read, got C=%v U=%v D=%v", e.Create, e.Update, e.Delete)
		}
		if len(e.Read) != 1 || e.Read[0] != "ses:GetIdentityVerificationAttributes" {
			t.Errorf("aws_ses_domain_identity_verification: Read = %v", e.Read)
		}
	}

	// aws_ses_domain_dkim: no update or delete API.
	{
		e := Mappings["aws_ses_domain_dkim"]
		if len(e.Update) != 0 || len(e.Delete) != 0 {
			t.Errorf("aws_ses_domain_dkim: expected empty Update+Delete, got U=%v D=%v", e.Update, e.Delete)
		}
	}

	// The SESv2 account / sub-attribute singletons Put for every write.
	for _, tfType := range []string{
		"aws_sesv2_account_suppression_attributes", "aws_sesv2_account_vdm_attributes",
		"aws_sesv2_email_identity_feedback_attributes", "aws_sesv2_email_identity_mail_from_attributes",
	} {
		e := Mappings[tfType]
		if len(e.Create) != 1 || len(e.Update) != 1 || len(e.Delete) != 1 || e.Create[0] != e.Update[0] || e.Create[0] != e.Delete[0] {
			t.Errorf("%s: expected identical single-action C/U/D, got C=%v U=%v D=%v", tfType, e.Create, e.Update, e.Delete)
		}
	}

	// Immutable SES resources: no Update.
	for _, tfType := range []string{
		"aws_sesv2_dedicated_ip_pool", "aws_sesv2_multi_region_endpoint", "aws_sesv2_tenant",
		"aws_sesv2_tenant_resource_association", "aws_ses_event_destination",
		"aws_ses_receipt_filter", "aws_ses_receipt_rule_set",
	} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}

	// AWS::SES::ConfigurationSetEventDestination is deliberately unmapped.
	if got := cfnTypeToTerraform["AWS::SES::ConfigurationSetEventDestination"]; got != "" {
		t.Errorf("AWS::SES::ConfigurationSetEventDestination should be unmapped, got %q", got)
	}
}

func TestRound38ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_backup_framework", "backup:CreateFramework", "AWS::Backup::Framework", "aws:backup/framework:Framework"},
		{"aws_backup_global_settings", "backup:UpdateGlobalSettings", "", "aws:backup/globalSettings:GlobalSettings"},
		{"aws_backup_logically_air_gapped_vault", "backup:CreateLogicallyAirGappedBackupVault", "AWS::Backup::LogicallyAirGappedBackupVault", "aws:backup/logicallyAirGappedVault:LogicallyAirGappedVault"},
		{"aws_backup_region_settings", "backup:UpdateRegionSettings", "", "aws:backup/regionSettings:RegionSettings"},
		{"aws_backup_restore_testing_plan", "backup:CreateRestoreTestingPlan", "AWS::Backup::RestoreTestingPlan", "aws:backup/restoreTestingPlan:RestoreTestingPlan"},
		{"aws_backup_restore_testing_selection", "backup:CreateRestoreTestingSelection", "AWS::Backup::RestoreTestingSelection", "aws:backup/restoreTestingSelection:RestoreTestingSelection"},
		{"aws_backup_vault_lock_configuration", "backup:PutBackupVaultLockConfiguration", "", "aws:backup/vaultLockConfiguration:VaultLockConfiguration"},
		{"aws_backup_vault_notifications", "backup:PutBackupVaultNotifications", "", "aws:backup/vaultNotifications:VaultNotifications"},
		{"aws_location_geofence_collection", "geo:CreateGeofenceCollection", "AWS::Location::GeofenceCollection", "aws:location/geofenceCollection:GeofenceCollection"},
		{"aws_location_map", "geo:CreateMap", "AWS::Location::Map", "aws:location/map:Map"},
		{"aws_location_place_index", "geo:CreatePlaceIndex", "AWS::Location::PlaceIndex", "aws:location/placeIndex:PlaceIndex"},
		{"aws_location_route_calculator", "geo:CreateRouteCalculator", "AWS::Location::RouteCalculator", "aws:location/routeCalculation:RouteCalculation"},
		{"aws_location_tracker", "geo:CreateTracker", "AWS::Location::Tracker", "aws:location/tracker:Tracker"},
		{"aws_location_tracker_association", "geo:AssociateTrackerConsumer", "AWS::Location::TrackerConsumer", "aws:location/trackerAssociation:TrackerAssociation"},
		{"aws_msk_cluster_policy", "kafka:PutClusterPolicy", "AWS::MSK::ClusterPolicy", "aws:msk/clusterPolicy:ClusterPolicy"},
		{"aws_msk_replicator", "kafka:CreateReplicator", "AWS::MSK::Replicator", "aws:msk/replicator:Replicator"},
		{"aws_msk_scram_secret_association", "kafka:BatchAssociateScramSecret", "AWS::MSK::BatchScramSecret", "aws:msk/scramSecretAssociation:ScramSecretAssociation"},
		{"aws_msk_single_scram_secret_association", "kafka:BatchAssociateScramSecret", "", "aws:msk/singleScramSecretAssociation:SingleScramSecretAssociation"},
		{"aws_msk_topic", "kafka-cluster:CreateTopic", "", "aws:msk/topic:Topic"},
		{"aws_msk_vpc_connection", "kafka:CreateVpcConnection", "AWS::MSK::VpcConnection", "aws:msk/vpcConnection:VpcConnection"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Backup account/region settings singletons: no destroy.
	for _, tfType := range []string{"aws_backup_global_settings", "aws_backup_region_settings"} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}

	// aws_msk_topic is a data-plane resource: every group carries "kafka-cluster:".
	{
		e := Mappings["aws_msk_topic"]
		for name, group := range map[string][]string{"Create": e.Create, "Read": e.Read, "Update": e.Update, "Delete": e.Delete} {
			for _, a := range group {
				if !strings.HasPrefix(a, "kafka-cluster:") {
					t.Errorf("aws_msk_topic %s: action %q missing kafka-cluster: prefix", name, a)
				}
			}
		}
	}

	// Both SCRAM secret association resources are immutable and use the batch APIs.
	for _, tfType := range []string{"aws_msk_scram_secret_association", "aws_msk_single_scram_secret_association"} {
		e := Mappings[tfType]
		if len(e.Update) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, e.Update)
		}
		if len(e.Delete) != 1 || e.Delete[0] != "kafka:BatchDisassociateScramSecret" {
			t.Errorf("%s: Delete = %v, want [kafka:BatchDisassociateScramSecret]", tfType, e.Delete)
		}
	}

	// Location Service carries the "geo:" prefix, not "location:".
	for tfType, entry := range Mappings {
		if !strings.HasPrefix(tfType, "aws_location_") {
			continue
		}
		for _, a := range entry.Create {
			if !strings.HasPrefix(a, "geo:") {
				t.Errorf("%s: action %q missing geo: prefix", tfType, a)
			}
		}
	}
}

func TestRound39ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_appsync_api", "appsync:CreateApi", "AWS::AppSync::Api", "aws:appsync/api:Api"},
		{"aws_appsync_api_cache", "appsync:CreateApiCache", "AWS::AppSync::ApiCache", "aws:appsync/apiCache:ApiCache"},
		{"aws_appsync_api_key", "appsync:CreateApiKey", "AWS::AppSync::ApiKey", "aws:appsync/apiKey:ApiKey"},
		{"aws_appsync_channel_namespace", "appsync:CreateChannelNamespace", "AWS::AppSync::ChannelNamespace", "aws:appsync/channelNamespace:ChannelNamespace"},
		{"aws_appsync_domain_name", "appsync:CreateDomainName", "AWS::AppSync::DomainName", "aws:appsync/domainName:DomainName"},
		{"aws_appsync_domain_name_api_association", "appsync:AssociateApi", "AWS::AppSync::DomainNameApiAssociation", "aws:appsync/domainNameApiAssociation:DomainNameApiAssociation"},
		{"aws_appsync_source_api_association", "appsync:AssociateSourceGraphqlApi", "AWS::AppSync::SourceApiAssociation", "aws:appsync/sourceApiAssociation:SourceApiAssociation"},
		{"aws_appsync_type", "appsync:CreateType", "", "aws:appsync/type:Type"},
		{"aws_directory_service_conditional_forwarder", "ds:CreateConditionalForwarder", "", "aws:directoryservice/conditionalForwarder:ConditionalForwarder"},
		{"aws_directory_service_log_subscription", "ds:CreateLogSubscription", "", "aws:directoryservice/logSubscription:LogSubscription"},
		{"aws_directory_service_radius_settings", "ds:EnableRadius", "", "aws:directoryservice/radiusSettings:RadiusSettings"},
		{"aws_directory_service_region", "ds:AddRegion", "", "aws:directoryservice/serviceRegion:ServiceRegion"},
		{"aws_directory_service_shared_directory", "ds:ShareDirectory", "", "aws:directoryservice/sharedDirectory:SharedDirectory"},
		{"aws_directory_service_shared_directory_accepter", "ds:AcceptSharedDirectory", "", "aws:directoryservice/sharedDirectoryAccepter:SharedDirectoryAccepter"},
		{"aws_directory_service_trust", "ds:CreateTrust", "", "aws:directoryservice/trust:Trust"},
		{"aws_chime_voice_connector", "chime:CreateVoiceConnector", "", "aws:chime/voiceConnector:VoiceConnector"},
		{"aws_chime_voice_connector_group", "chime:CreateVoiceConnectorGroup", "", "aws:chime/voiceConnectorGroup:VoiceConnectorGroup"},
		{"aws_chime_voice_connector_logging", "chime:PutVoiceConnectorLoggingConfiguration", "", "aws:chime/voiceConnectorLogging:VoiceConnectorLogging"},
		{"aws_chime_voice_connector_origination", "chime:PutVoiceConnectorOrigination", "", "aws:chime/voiceConnectorOrigination:VoiceConnectorOrigination"},
		{"aws_chime_voice_connector_streaming", "chime:PutVoiceConnectorStreamingConfiguration", "", "aws:chime/voiceConnectorStreaming:VoiceConnectorStreaming"},
		{"aws_chime_voice_connector_termination", "chime:PutVoiceConnectorTermination", "", "aws:chime/voiceConnectorTermination:VoiceConnectorTermination"},
		{"aws_chime_voice_connector_termination_credentials", "chime:PutVoiceConnectorTerminationCredentials", "", "aws:chime/voiceConnectorTerminationCredentials:VoiceConnectorTerminationCredentials"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Directory Service carries the "ds:" prefix.
	for tfType, entry := range Mappings {
		if !strings.HasPrefix(tfType, "aws_directory_service_") {
			continue
		}
		for _, group := range [][]string{entry.Create, entry.Read, entry.Update, entry.Delete} {
			for _, a := range group {
				if !strings.HasPrefix(a, "ds:") {
					t.Errorf("%s: action %q missing ds: prefix", tfType, a)
				}
			}
		}
	}

	// Immutable Directory Service resources: no Update.
	for _, tfType := range []string{
		"aws_directory_service_log_subscription", "aws_directory_service_region",
		"aws_directory_service_shared_directory", "aws_directory_service_shared_directory_accepter",
	} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}

	// aws_directory_service_radius_settings: Enable to create, Disable to destroy.
	{
		e := Mappings["aws_directory_service_radius_settings"]
		if len(e.Create) != 1 || e.Create[0] != "ds:EnableRadius" || len(e.Delete) != 1 || e.Delete[0] != "ds:DisableRadius" {
			t.Errorf("aws_directory_service_radius_settings: C=%v D=%v", e.Create, e.Delete)
		}
	}

	// The Chime voice-connector config sub-resources with a Put-only lifecycle
	// (logging) use Put for delete too.
	{
		e := Mappings["aws_chime_voice_connector_logging"]
		if len(e.Delete) != 1 || e.Delete[0] != "chime:PutVoiceConnectorLoggingConfiguration" {
			t.Errorf("aws_chime_voice_connector_logging: Delete = %v", e.Delete)
		}
	}
}

func TestRound40ExpandedCoverage(t *testing.T) {
	cases := []struct {
		tfType     string
		wantAction string
		cfnType    string
		pulumiType string
	}{
		{"aws_auditmanager_account_registration", "auditmanager:RegisterAccount", "", "aws:auditmanager/accountRegistration:AccountRegistration"},
		{"aws_auditmanager_assessment", "auditmanager:CreateAssessment", "AWS::AuditManager::Assessment", "aws:auditmanager/assessment:Assessment"},
		{"aws_auditmanager_assessment_delegation", "auditmanager:BatchCreateDelegationByAssessment", "", "aws:auditmanager/assessmentDelegation:AssessmentDelegation"},
		{"aws_auditmanager_assessment_report", "auditmanager:CreateAssessmentReport", "", "aws:auditmanager/assessmentReport:AssessmentReport"},
		{"aws_auditmanager_control", "auditmanager:CreateControl", "", "aws:auditmanager/control:Control"},
		{"aws_auditmanager_framework", "auditmanager:CreateAssessmentFramework", "", "aws:auditmanager/framework:Framework"},
		{"aws_auditmanager_framework_share", "auditmanager:StartAssessmentFrameworkShare", "", "aws:auditmanager/frameworkShare:FrameworkShare"},
		{"aws_auditmanager_organization_admin_account_registration", "auditmanager:RegisterOrganizationAdminAccount", "", "aws:auditmanager/organizationAdminAccountRegistration:OrganizationAdminAccountRegistration"},
		{"aws_lakeformation_data_lake_settings", "lakeformation:PutDataLakeSettings", "AWS::LakeFormation::DataLakeSettings", "aws:lakeformation/dataLakeSettings:DataLakeSettings"},
		{"aws_lakeformation_identity_center_configuration", "lakeformation:CreateLakeFormationIdentityCenterConfiguration", "", "aws:lakeformation/identityCenterConfiguration:IdentityCenterConfiguration"},
		{"aws_lakeformation_lf_tag", "lakeformation:CreateLFTag", "AWS::LakeFormation::Tag", "aws:lakeformation/lfTag:LfTag"},
		{"aws_lakeformation_lf_tag_expression", "lakeformation:CreateLFTagExpression", "", "aws:lakeformation/lfTagExpression:LfTagExpression"},
		{"aws_lakeformation_opt_in", "lakeformation:CreateLakeFormationOptIn", "", "aws:lakeformation/optIn:OptIn"},
		{"aws_lakeformation_resource_lf_tag", "lakeformation:AddLFTagsToResource", "", "aws:lakeformation/resourceLfTag:ResourceLfTag"},
		{"aws_lakeformation_resource_lf_tags", "lakeformation:AddLFTagsToResource", "AWS::LakeFormation::TagAssociation", "aws:lakeformation/resourceLfTags:ResourceLfTags"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: expected Create to include %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" {
				if got := cfnTypeToTerraform[c.cfnType]; got != c.tfType {
					t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, got, c.tfType)
				}
			}
			if got := pulumiTypeToTerraform[c.pulumiType]; got != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, got, c.tfType)
			}
		})
	}

	// Registration singletons: Register/Deregister, no update.
	for _, tfType := range []string{"aws_auditmanager_account_registration", "aws_auditmanager_organization_admin_account_registration"} {
		e := Mappings[tfType]
		if len(e.Update) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, e.Update)
		}
	}

	// aws_lakeformation_data_lake_settings: Put for every write.
	{
		e := Mappings["aws_lakeformation_data_lake_settings"]
		const a = "lakeformation:PutDataLakeSettings"
		for name, acts := range map[string][]string{"Create": e.Create, "Update": e.Update, "Delete": e.Delete} {
			if len(acts) != 1 || acts[0] != a {
				t.Errorf("aws_lakeformation_data_lake_settings: %s = %v, want [%s]", name, acts, a)
			}
		}
	}

	// resource_lf_tag / resource_lf_tags are identical (singular/plural forms).
	if a, b := Mappings["aws_lakeformation_resource_lf_tag"], Mappings["aws_lakeformation_resource_lf_tags"]; a.Create[0] != b.Create[0] || a.Delete[0] != b.Delete[0] {
		t.Errorf("resource_lf_tag vs resource_lf_tags mismatch: %+v vs %+v", a, b)
	}
}

func TestRound41ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_waf_byte_match_set", "waf:CreateByteMatchSet", "AWS::WAF::ByteMatchSet", "aws:waf/byteMatchSet:ByteMatchSet"},
		{"aws_waf_geo_match_set", "waf:CreateGeoMatchSet", "", "aws:waf/geoMatchSet:GeoMatchSet"},
		{"aws_waf_ipset", "waf:CreateIPSet", "AWS::WAF::IPSet", "aws:waf/ipSet:IpSet"},
		{"aws_waf_rate_based_rule", "waf:CreateRateBasedRule", "", "aws:waf/rateBasedRule:RateBasedRule"},
		{"aws_waf_regex_match_set", "waf:CreateRegexMatchSet", "", "aws:waf/regexMatchSet:RegexMatchSet"},
		{"aws_waf_regex_pattern_set", "waf:CreateRegexPatternSet", "", "aws:waf/regexPatternSet:RegexPatternSet"},
		{"aws_waf_rule", "waf:CreateRule", "AWS::WAF::Rule", "aws:waf/rule:Rule"},
		{"aws_waf_rule_group", "waf:CreateRuleGroup", "", "aws:waf/ruleGroup:RuleGroup"},
		{"aws_waf_size_constraint_set", "waf:CreateSizeConstraintSet", "AWS::WAF::SizeConstraintSet", "aws:waf/sizeConstraintSet:SizeConstraintSet"},
		{"aws_waf_sql_injection_match_set", "waf:CreateSqlInjectionMatchSet", "AWS::WAF::SqlInjectionMatchSet", "aws:waf/sqlInjectionMatchSet:SqlInjectionMatchSet"},
		{"aws_waf_web_acl", "waf:CreateWebACL", "AWS::WAF::WebACL", "aws:waf/webAcl:WebAcl"},
		{"aws_waf_xss_match_set", "waf:CreateXssMatchSet", "AWS::WAF::XssMatchSet", "aws:waf/xssMatchSet:XssMatchSet"},
		{"aws_wafregional_byte_match_set", "waf-regional:CreateByteMatchSet", "AWS::WAFRegional::ByteMatchSet", "aws:wafregional/byteMatchSet:ByteMatchSet"},
		{"aws_wafregional_geo_match_set", "waf-regional:CreateGeoMatchSet", "AWS::WAFRegional::GeoMatchSet", "aws:wafregional/geoMatchSet:GeoMatchSet"},
		{"aws_wafregional_ipset", "waf-regional:CreateIPSet", "AWS::WAFRegional::IPSet", "aws:wafregional/ipSet:IpSet"},
		{"aws_wafregional_rate_based_rule", "waf-regional:CreateRateBasedRule", "AWS::WAFRegional::RateBasedRule", "aws:wafregional/rateBasedRule:RateBasedRule"},
		{"aws_wafregional_regex_match_set", "waf-regional:CreateRegexMatchSet", "", "aws:wafregional/regexMatchSet:RegexMatchSet"},
		{"aws_wafregional_regex_pattern_set", "waf-regional:CreateRegexPatternSet", "AWS::WAFRegional::RegexPatternSet", "aws:wafregional/regexPatternSet:RegexPatternSet"},
		{"aws_wafregional_rule", "waf-regional:CreateRule", "AWS::WAFRegional::Rule", "aws:wafregional/rule:Rule"},
		{"aws_wafregional_rule_group", "waf-regional:CreateRuleGroup", "", "aws:wafregional/ruleGroup:RuleGroup"},
		{"aws_wafregional_size_constraint_set", "waf-regional:CreateSizeConstraintSet", "AWS::WAFRegional::SizeConstraintSet", "aws:wafregional/sizeConstraintSet:SizeConstraintSet"},
		{"aws_wafregional_sql_injection_match_set", "waf-regional:CreateSqlInjectionMatchSet", "AWS::WAFRegional::SqlInjectionMatchSet", "aws:wafregional/sqlInjectionMatchSet:SqlInjectionMatchSet"},
		{"aws_wafregional_web_acl", "waf-regional:CreateWebACL", "AWS::WAFRegional::WebACL", "aws:wafregional/webAcl:WebAcl"},
		{"aws_wafregional_xss_match_set", "waf-regional:CreateXssMatchSet", "AWS::WAFRegional::XssMatchSet", "aws:wafregional/xssMatchSet:XssMatchSet"},
		{"aws_wafregional_web_acl_association", "waf-regional:AssociateWebACL", "AWS::WAFRegional::WebACLAssociation", "aws:wafregional/webAclAssociation:WebAclAssociation"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}

	// Every WAF classic mutation carries waf:GetChangeToken.
	for tfType, e := range Mappings {
		if !strings.HasPrefix(tfType, "aws_waf_") {
			continue
		}
		for name, group := range map[string][]string{"Create": e.Create, "Update": e.Update, "Delete": e.Delete} {
			if !contains(group, "waf:GetChangeToken") {
				t.Errorf("%s %s: missing waf:GetChangeToken, got %v", tfType, name, group)
			}
		}
	}

	// aws_wafregional_web_acl_association: Associate/Disassociate, no update.
	if u := Mappings["aws_wafregional_web_acl_association"].Update; len(u) != 0 {
		t.Errorf("aws_wafregional_web_acl_association: expected empty Update, got %v", u)
	}
}

func TestRound42ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_s3control_access_grant", "s3:CreateAccessGrant", "AWS::S3::AccessGrant", "aws:s3control/accessGrant:AccessGrant"},
		{"aws_s3control_access_grants_instance", "s3:CreateAccessGrantsInstance", "AWS::S3::AccessGrantsInstance", "aws:s3control/accessGrantsInstance:AccessGrantsInstance"},
		{"aws_s3control_access_grants_instance_resource_policy", "s3:PutAccessGrantsInstanceResourcePolicy", "", "aws:s3control/accessGrantsInstanceResourcePolicy:AccessGrantsInstanceResourcePolicy"},
		{"aws_s3control_access_grants_location", "s3:CreateAccessGrantsLocation", "AWS::S3::AccessGrantsLocation", "aws:s3control/accessGrantsLocation:AccessGrantsLocation"},
		{"aws_s3control_access_point_policy", "s3:PutAccessPointPolicy", "", "aws:s3control/accessPointPolicy:AccessPointPolicy"},
		{"aws_s3control_bucket", "s3-outposts:CreateBucket", "AWS::S3Outposts::Bucket", "aws:s3control/bucket:Bucket"},
		{"aws_s3control_bucket_lifecycle_configuration", "s3-outposts:PutLifecycleConfiguration", "", "aws:s3control/bucketLifecycleConfiguration:BucketLifecycleConfiguration"},
		{"aws_s3control_bucket_policy", "s3-outposts:PutBucketPolicy", "AWS::S3Outposts::BucketPolicy", "aws:s3control/bucketPolicy:BucketPolicy"},
		{"aws_s3control_directory_bucket_access_point_scope", "s3express:PutAccessPointScope", "", "aws:s3control/directoryBucketAccessPointScope:DirectoryBucketAccessPointScope"},
		{"aws_s3control_multi_region_access_point", "s3:CreateMultiRegionAccessPoint", "AWS::S3::MultiRegionAccessPoint", "aws:s3control/multiRegionAccessPoint:MultiRegionAccessPoint"},
		{"aws_s3control_multi_region_access_point_policy", "s3:PutMultiRegionAccessPointPolicy", "AWS::S3::MultiRegionAccessPointPolicy", "aws:s3control/multiRegionAccessPointPolicy:MultiRegionAccessPointPolicy"},
		{"aws_s3control_multi_region_access_point_routes", "s3:SubmitMultiRegionAccessPointRoutes", "", "aws:s3control/multiRegionAccessPointRoutes:MultiRegionAccessPointRoutes"},
		{"aws_s3control_object_lambda_access_point_policy", "s3:PutAccessPointPolicyForObjectLambda", "AWS::S3ObjectLambda::AccessPointPolicy", "aws:s3control/objectLambdaAccessPointPolicy:ObjectLambdaAccessPointPolicy"},
		{"aws_s3control_storage_lens_configuration", "s3:PutStorageLensConfiguration", "AWS::S3::StorageLens", "aws:s3control/storageLensConfiguration:StorageLensConfiguration"},
		{"aws_ssoadmin_account_assignment", "sso:CreateAccountAssignment", "AWS::SSO::Assignment", "aws:ssoadmin/accountAssignment:AccountAssignment"},
		{"aws_ssoadmin_application", "sso:CreateApplication", "AWS::SSO::Application", "aws:ssoadmin/application:Application"},
		{"aws_ssoadmin_application_access_scope", "sso:PutApplicationAccessScope", "", "aws:ssoadmin/applicationAccessScope:ApplicationAccessScope"},
		{"aws_ssoadmin_application_assignment", "sso:CreateApplicationAssignment", "AWS::SSO::ApplicationAssignment", "aws:ssoadmin/applicationAssignment:ApplicationAssignment"},
		{"aws_ssoadmin_application_assignment_configuration", "sso:PutApplicationAssignmentConfiguration", "", "aws:ssoadmin/applicationAssignmentConfiguration:ApplicationAssignmentConfiguration"},
		{"aws_ssoadmin_customer_managed_policy_attachment", "sso:AttachCustomerManagedPolicyReferenceToPermissionSet", "", "aws:ssoadmin/customerManagedPolicyAttachment:CustomerManagedPolicyAttachment"},
		{"aws_ssoadmin_customer_managed_policy_attachments_exclusive", "sso:AttachCustomerManagedPolicyReferenceToPermissionSet", "", "aws:ssoadmin/customerManagedPolicyAttachmentsExclusive:CustomerManagedPolicyAttachmentsExclusive"},
		{"aws_ssoadmin_instance_access_control_attributes", "sso:CreateInstanceAccessControlAttributeConfiguration", "AWS::SSO::InstanceAccessControlAttributeConfiguration", "aws:ssoadmin/instanceAccessControlAttributes:InstanceAccessControlAttributes"},
		{"aws_ssoadmin_managed_policy_attachment", "sso:AttachManagedPolicyToPermissionSet", "", "aws:ssoadmin/managedPolicyAttachment:ManagedPolicyAttachment"},
		{"aws_ssoadmin_managed_policy_attachments_exclusive", "sso:AttachManagedPolicyToPermissionSet", "", "aws:ssoadmin/managedPolicyAttachmentsExclusive:ManagedPolicyAttachmentsExclusive"},
		{"aws_ssoadmin_permission_set_inline_policy", "sso:PutInlinePolicyToPermissionSet", "", "aws:ssoadmin/permissionSetInlinePolicy:PermissionSetInlinePolicy"},
		{"aws_ssoadmin_permissions_boundary_attachment", "sso:PutPermissionsBoundaryToPermissionSet", "", "aws:ssoadmin/permissionsBoundaryAttachment:PermissionsBoundaryAttachment"},
		{"aws_ssoadmin_region", "sso:AddRegion", "", "aws:ssoadmin/region:Region"},
		{"aws_ssoadmin_trusted_token_issuer", "sso:CreateTrustedTokenIssuer", "", "aws:ssoadmin/trustedTokenIssuer:TrustedTokenIssuer"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}

	// aws_s3control_bucket* carry the "s3-outposts:" prefix.
	for _, tfType := range []string{"aws_s3control_bucket", "aws_s3control_bucket_lifecycle_configuration", "aws_s3control_bucket_policy"} {
		for _, a := range Mappings[tfType].Create {
			if !strings.HasPrefix(a, "s3-outposts:") {
				t.Errorf("%s: action %q missing s3-outposts: prefix", tfType, a)
			}
		}
	}

	// aws_s3control_directory_bucket_access_point_scope carries "s3express:".
	for _, a := range Mappings["aws_s3control_directory_bucket_access_point_scope"].Create {
		if !strings.HasPrefix(a, "s3express:") {
			t.Errorf("directory_bucket_access_point_scope: action %q missing s3express: prefix", a)
		}
	}

	// aws_s3control_multi_region_access_point_policy has no delete API.
	if d := Mappings["aws_s3control_multi_region_access_point_policy"].Delete; len(d) != 0 {
		t.Errorf("multi_region_access_point_policy: expected empty Delete, got %v", d)
	}

	// SSO Admin carries the "sso:" prefix, not "sso-admin:".
	for tfType, entry := range Mappings {
		if !strings.HasPrefix(tfType, "aws_ssoadmin_") {
			continue
		}
		for _, a := range entry.Create {
			if !strings.HasPrefix(a, "sso:") {
				t.Errorf("%s: action %q missing sso: prefix", tfType, a)
			}
		}
	}

	// The "..._exclusive" SSO attachment resources reconcile via Attach+Detach.
	for _, tfType := range []string{"aws_ssoadmin_managed_policy_attachments_exclusive", "aws_ssoadmin_customer_managed_policy_attachments_exclusive"} {
		u := Mappings[tfType].Update
		if len(u) != 2 {
			t.Errorf("%s: expected Attach+Detach in Update, got %v", tfType, u)
		}
	}
}

func TestRound43ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_vpc_endpoint_connection_accepter", "ec2:AcceptVpcEndpointConnections", "", "aws:ec2/vpcEndpointConnectionAccepter:VpcEndpointConnectionAccepter"},
		{"aws_vpc_endpoint_connection_notification", "ec2:CreateVpcEndpointConnectionNotification", "AWS::EC2::VPCEndpointConnectionNotification", "aws:ec2/vpcEndpointConnectionNotification:VpcEndpointConnectionNotification"},
		{"aws_vpc_endpoint_policy", "ec2:ModifyVpcEndpoint", "", "aws:ec2/vpcEndpointPolicy:VpcEndpointPolicy"},
		{"aws_vpc_endpoint_private_dns", "ec2:ModifyVpcEndpoint", "", "aws:vpc/endpointPrivateDns:EndpointPrivateDns"},
		{"aws_vpc_endpoint_route_table_association", "ec2:ModifyVpcEndpoint", "", "aws:ec2/vpcEndpointRouteTableAssociation:VpcEndpointRouteTableAssociation"},
		{"aws_vpc_endpoint_security_group_association", "ec2:ModifyVpcEndpoint", "", ""},
		{"aws_vpc_endpoint_service", "ec2:CreateVpcEndpointServiceConfiguration", "AWS::EC2::VPCEndpointService", "aws:ec2/vpcEndpointService:VpcEndpointService"},
		{"aws_vpc_endpoint_service_allowed_principal", "ec2:ModifyVpcEndpointServicePermissions", "", "aws:ec2/vpcEndpointServiceAllowedPrinciple:VpcEndpointServiceAllowedPrinciple"},
		{"aws_vpc_endpoint_service_private_dns_verification", "ec2:StartVpcEndpointServicePrivateDnsVerification", "", "aws:vpc/endpointServicePrivateDnsVerification:EndpointServicePrivateDnsVerification"},
		{"aws_vpc_endpoint_subnet_association", "ec2:ModifyVpcEndpoint", "", "aws:ec2/vpcEndpointSubnetAssociation:VpcEndpointSubnetAssociation"},
		{"aws_vpc_ipv4_cidr_block_association", "ec2:AssociateVpcCidrBlock", "", "aws:ec2/vpcIpv4CidrBlockAssociation:VpcIpv4CidrBlockAssociation"},
		{"aws_vpc_ipv6_cidr_block_association", "ec2:AssociateVpcCidrBlock", "", "aws:ec2/vpcIpv6CidrBlockAssociation:VpcIpv6CidrBlockAssociation"},
		{"aws_vpc_peering_connection_accepter", "ec2:AcceptVpcPeeringConnection", "", "aws:ec2/vpcPeeringConnectionAccepter:VpcPeeringConnectionAccepter"},
		{"aws_vpc_peering_connection_options", "ec2:ModifyVpcPeeringConnectionOptions", "", "aws:ec2/peeringConnectionOptions:PeeringConnectionOptions"},
		{"aws_vpc_security_group_egress_rule", "ec2:AuthorizeSecurityGroupEgress", "", "aws:vpc/securityGroupEgressRule:SecurityGroupEgressRule"},
		{"aws_vpc_security_group_ingress_rule", "ec2:AuthorizeSecurityGroupIngress", "", "aws:vpc/securityGroupIngressRule:SecurityGroupIngressRule"},
		{"aws_vpc_security_group_rules_exclusive", "ec2:AuthorizeSecurityGroupIngress", "", "aws:ec2/vpcSecurityGroupRulesExclusive:VpcSecurityGroupRulesExclusive"},
		{"aws_vpc_security_group_vpc_association", "ec2:AssociateSecurityGroupVpc", "", "aws:vpc/securityGroupVpcAssociation:SecurityGroupVpcAssociation"},
		{"aws_vpc_block_public_access_options", "ec2:ModifyVpcBlockPublicAccessOptions", "", "aws:ec2/vpcBlockPublicAccessOptions:VpcBlockPublicAccessOptions"},
		{"aws_vpc_block_public_access_exclusion", "ec2:CreateVpcBlockPublicAccessExclusion", "", "aws:ec2/vpcBlockPublicAccessExclusion:VpcBlockPublicAccessExclusion"},
		{"aws_vpc_network_performance_metric_subscription", "ec2:EnableAwsNetworkPerformanceMetricSubscription", "", "aws:ec2/vpcNetworkPerformanceMetricSubscription:VpcNetworkPerformanceMetricSubscription"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			for _, a := range append(append(append([]string{}, entry.Create...), entry.Update...), entry.Delete...) {
				if !strings.HasPrefix(a, "ec2:") {
					t.Errorf("%s: action %q missing ec2: prefix", c.tfType, a)
				}
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}

	// The ModifyVpcEndpoint wrappers share Create == Delete.
	for _, tfType := range []string{
		"aws_vpc_endpoint_policy", "aws_vpc_endpoint_private_dns",
		"aws_vpc_endpoint_route_table_association", "aws_vpc_endpoint_security_group_association",
		"aws_vpc_endpoint_subnet_association",
	} {
		e := Mappings[tfType]
		if len(e.Create) != 1 || e.Create[0] != "ec2:ModifyVpcEndpoint" || len(e.Delete) != 1 || e.Delete[0] != "ec2:ModifyVpcEndpoint" {
			t.Errorf("%s: expected Create+Delete [ec2:ModifyVpcEndpoint], got C=%v D=%v", tfType, e.Create, e.Delete)
		}
	}

	// aws_vpc_endpoint_service_private_dns_verification is one-shot.
	{
		e := Mappings["aws_vpc_endpoint_service_private_dns_verification"]
		if len(e.Update) != 0 || len(e.Delete) != 0 {
			t.Errorf("private_dns_verification: expected empty Update+Delete, got U=%v D=%v", e.Update, e.Delete)
		}
	}
}

func TestRound44ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_ec2_allowed_images_settings", "ec2:EnableAllowedImagesSettings", "", "aws:ec2/allowedImagesSettings:AllowedImagesSettings"},
		{"aws_ec2_availability_zone_group", "ec2:ModifyAvailabilityZoneGroup", "", "aws:ec2/availabilityZoneGroup:AvailabilityZoneGroup"},
		{"aws_ec2_capacity_block_reservation", "ec2:PurchaseCapacityBlock", "", "aws:ec2/capacityBlockReservation:CapacityBlockReservation"},
		{"aws_ec2_carrier_gateway", "ec2:CreateCarrierGateway", "AWS::EC2::CarrierGateway", "aws:ec2/carrierGateway:CarrierGateway"},
		{"aws_ec2_default_credit_specification", "ec2:ModifyDefaultCreditSpecification", "", "aws:ec2/defaultCreditSpecification:DefaultCreditSpecification"},
		{"aws_ec2_fleet", "ec2:CreateFleet", "AWS::EC2::EC2Fleet", "aws:ec2/fleet:Fleet"},
		{"aws_ec2_instance_state", "ec2:StartInstances", "", ""},
		{"aws_ec2_local_gateway_route", "ec2:CreateLocalGatewayRoute", "AWS::EC2::LocalGatewayRoute", "aws:ec2/localGatewayRoute:LocalGatewayRoute"},
		{"aws_ec2_local_gateway_route_table", "ec2:CreateLocalGatewayRouteTable", "AWS::EC2::LocalGatewayRouteTable", "aws:ec2/localGatewayRouteTable:LocalGatewayRouteTable"},
		{"aws_ec2_local_gateway_route_table_virtual_interface_group_association", "ec2:CreateLocalGatewayRouteTableVirtualInterfaceGroupAssociation", "AWS::EC2::LocalGatewayRouteTableVirtualInterfaceGroupAssociation", "aws:ec2/localGatewayRouteTableVirtualInterfaceGroupAssociation:LocalGatewayRouteTableVirtualInterfaceGroupAssociation"},
		{"aws_ec2_local_gateway_route_table_vpc_association", "ec2:CreateLocalGatewayRouteTableVpcAssociation", "AWS::EC2::LocalGatewayRouteTableVPCAssociation", "aws:ec2/localGatewayRouteTableVpcAssociation:LocalGatewayRouteTableVpcAssociation"},
		{"aws_ec2_network_insights_access_scope", "ec2:CreateNetworkInsightsAccessScope", "AWS::EC2::NetworkInsightsAccessScope", "aws:ec2/networkInsightsAccessScope:NetworkInsightsAccessScope"},
		{"aws_ec2_network_insights_analysis", "ec2:StartNetworkInsightsAnalysis", "AWS::EC2::NetworkInsightsAnalysis", "aws:ec2/networkInsightsAnalysis:NetworkInsightsAnalysis"},
		{"aws_ec2_network_insights_path", "ec2:CreateNetworkInsightsPath", "AWS::EC2::NetworkInsightsPath", "aws:ec2/networkInsightsPath:NetworkInsightsPath"},
		{"aws_ec2_secondary_network", "ec2:CreateSecondaryNetwork", "", "aws:ec2/secondaryNetwork:SecondaryNetwork"},
		{"aws_ec2_secondary_subnet", "ec2:CreateSecondarySubnet", "", "aws:ec2/secondarySubnet:SecondarySubnet"},
		{"aws_ec2_subnet_cidr_reservation", "ec2:CreateSubnetCidrReservation", "", "aws:ec2/subnetCidrReservation:SubnetCidrReservation"},
		{"aws_ec2_tag", "ec2:CreateTags", "", "aws:ec2/tag:Tag"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}

	// One-shot / stateless resources: no delete.
	for _, tfType := range []string{"aws_ec2_capacity_block_reservation", "aws_ec2_instance_state"} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}

	// Modify-for-every-write singletons.
	for tfType, a := range map[string]string{
		"aws_ec2_availability_zone_group":      "ec2:ModifyAvailabilityZoneGroup",
		"aws_ec2_default_credit_specification": "ec2:ModifyDefaultCreditSpecification",
	} {
		e := Mappings[tfType]
		for name, acts := range map[string][]string{"Create": e.Create, "Update": e.Update, "Delete": e.Delete} {
			if len(acts) != 1 || acts[0] != a {
				t.Errorf("%s: %s = %v, want [%s]", tfType, name, acts, a)
			}
		}
	}
}

func TestRound45ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_iam_account_alias", "iam:CreateAccountAlias", "", "aws:iam/accountAlias:AccountAlias"},
		{"aws_iam_group_membership", "iam:AddUserToGroup", "AWS::IAM::UserToGroupAddition", "aws:iam/groupMembership:GroupMembership"},
		{"aws_iam_group_policy", "iam:PutGroupPolicy", "AWS::IAM::GroupPolicy", "aws:iam/groupPolicy:GroupPolicy"},
		{"aws_iam_group_policies_exclusive", "iam:PutGroupPolicy", "", "aws:iam/groupPoliciesExclusive:GroupPoliciesExclusive"},
		{"aws_iam_group_policy_attachments_exclusive", "iam:AttachGroupPolicy", "", "aws:iam/groupPolicyAttachmentsExclusive:GroupPolicyAttachmentsExclusive"},
		{"aws_iam_organizations_features", "iam:EnableOrganizationsRootCredentialsManagement", "", "aws:iam/organizationsFeatures:OrganizationsFeatures"},
		{"aws_iam_outbound_web_identity_federation", "iam:EnableOutboundWebIdentityFederation", "", "aws:iam/outboundWebIdentityFederation:OutboundWebIdentityFederation"},
		{"aws_iam_role_policies_exclusive", "iam:PutRolePolicy", "", "aws:iam/rolePoliciesExclusive:RolePoliciesExclusive"},
		{"aws_iam_role_policy_attachments_exclusive", "iam:AttachRolePolicy", "", "aws:iam/rolePolicyAttachmentsExclusive:RolePolicyAttachmentsExclusive"},
		{"aws_iam_security_token_service_preferences", "iam:SetSecurityTokenServicePreferences", "", "aws:iam/securityTokenServicePreferences:SecurityTokenServicePreferences"},
		{"aws_iam_service_linked_role", "iam:CreateServiceLinkedRole", "AWS::IAM::ServiceLinkedRole", "aws:iam/serviceLinkedRole:ServiceLinkedRole"},
		{"aws_iam_service_specific_credential", "iam:CreateServiceSpecificCredential", "", "aws:iam/serviceSpecificCredential:ServiceSpecificCredential"},
		{"aws_iam_signing_certificate", "iam:UploadSigningCertificate", "", "aws:iam/signingCertificate:SigningCertificate"},
		{"aws_iam_user_group_membership", "iam:AddUserToGroup", "", "aws:iam/userGroupMembership:UserGroupMembership"},
		{"aws_iam_user_login_profile", "iam:CreateLoginProfile", "", "aws:iam/userLoginProfile:UserLoginProfile"},
		{"aws_iam_user_policies_exclusive", "iam:PutUserPolicy", "", "aws:iam/userPoliciesExclusive:UserPoliciesExclusive"},
		{"aws_iam_user_policy_attachments_exclusive", "iam:AttachUserPolicy", "", "aws:iam/userPolicyAttachmentsExclusive:UserPolicyAttachmentsExclusive"},
		{"aws_iam_user_ssh_key", "iam:UploadSSHPublicKey", "", "aws:iam/sshKey:SshKey"},
		{"aws_iam_virtual_mfa_device", "iam:CreateVirtualMFADevice", "AWS::IAM::VirtualMFADevice", "aws:iam/virtualMfaDevice:VirtualMfaDevice"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			for _, a := range append(append([]string{}, entry.Create...), entry.Delete...) {
				if !strings.HasPrefix(a, "iam:") {
					t.Errorf("%s: action %q missing iam: prefix", c.tfType, a)
				}
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}

	// The "..._exclusive" reconcilers have no destroy action.
	for _, tfType := range []string{
		"aws_iam_group_policies_exclusive", "aws_iam_group_policy_attachments_exclusive",
		"aws_iam_role_policies_exclusive", "aws_iam_role_policy_attachments_exclusive",
		"aws_iam_user_policies_exclusive", "aws_iam_user_policy_attachments_exclusive",
	} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}

	// Account singletons with no destroy.
	for _, tfType := range []string{"aws_iam_security_token_service_preferences"} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}
}

func TestRound46ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_opensearch_application", "es:CreateApplication", "AWS::OpenSearchService::Application", "aws:opensearch/application:Application"},
		{"aws_opensearch_authorize_vpc_endpoint_access", "es:AuthorizeVpcEndpointAccess", "", "aws:opensearch/authorizeVpcEndpointAccess:AuthorizeVpcEndpointAccess"},
		{"aws_opensearch_domain_policy", "es:UpdateDomainConfig", "", "aws:opensearch/domainPolicy:DomainPolicy"},
		{"aws_opensearch_domain_saml_options", "es:UpdateDomainConfig", "", "aws:opensearch/domainSamlOptions:DomainSamlOptions"},
		{"aws_opensearch_inbound_connection_accepter", "es:AcceptInboundConnection", "", "aws:opensearch/inboundConnectionAccepter:InboundConnectionAccepter"},
		{"aws_opensearch_outbound_connection", "es:CreateOutboundConnection", "", "aws:opensearch/outboundConnection:OutboundConnection"},
		{"aws_opensearch_package", "es:CreatePackage", "", "aws:opensearch/package:Package"},
		{"aws_opensearch_package_association", "es:AssociatePackage", "", "aws:opensearch/packageAssociation:PackageAssociation"},
		{"aws_opensearch_vpc_endpoint", "es:CreateVpcEndpoint", "", "aws:opensearch/vpcEndpoint:VpcEndpoint"},
		{"aws_opensearchserverless_access_policy", "aoss:CreateAccessPolicy", "AWS::OpenSearchServerless::AccessPolicy", "aws:opensearch/serverlessAccessPolicy:ServerlessAccessPolicy"},
		{"aws_opensearchserverless_collection_group", "aoss:CreateCollectionGroup", "", "aws:opensearch/serverlessCollectionGroup:ServerlessCollectionGroup"},
		{"aws_opensearchserverless_lifecycle_policy", "aoss:CreateLifecyclePolicy", "AWS::OpenSearchServerless::LifecyclePolicy", "aws:opensearch/serverlessLifecyclePolicy:ServerlessLifecyclePolicy"},
		{"aws_opensearchserverless_security_config", "aoss:CreateSecurityConfig", "AWS::OpenSearchServerless::SecurityConfig", "aws:opensearch/serverlessSecurityConfig:ServerlessSecurityConfig"},
		{"aws_opensearchserverless_security_policy", "aoss:CreateSecurityPolicy", "AWS::OpenSearchServerless::SecurityPolicy", "aws:opensearch/serverlessSecurityPolicy:ServerlessSecurityPolicy"},
		{"aws_opensearchserverless_vpc_endpoint", "aoss:CreateVpcEndpoint", "AWS::OpenSearchServerless::VpcEndpoint", "aws:opensearch/serverlessVpcEndpoint:ServerlessVpcEndpoint"},
		{"aws_apprunner_auto_scaling_configuration_version", "apprunner:CreateAutoScalingConfiguration", "AWS::AppRunner::AutoScalingConfiguration", "aws:apprunner/autoScalingConfigurationVersion:AutoScalingConfigurationVersion"},
		{"aws_apprunner_custom_domain_association", "apprunner:AssociateCustomDomain", "", "aws:apprunner/customDomainAssociation:CustomDomainAssociation"},
		{"aws_apprunner_default_auto_scaling_configuration_version", "apprunner:UpdateDefaultAutoScalingConfiguration", "", "aws:apprunner/defaultAutoScalingConfigurationVersion:DefaultAutoScalingConfigurationVersion"},
		{"aws_apprunner_deployment", "apprunner:StartDeployment", "", "aws:apprunner/deployment:Deployment"},
		{"aws_apprunner_observability_configuration", "apprunner:CreateObservabilityConfiguration", "AWS::AppRunner::ObservabilityConfiguration", "aws:apprunner/observabilityConfiguration:ObservabilityConfiguration"},
		{"aws_apprunner_vpc_ingress_connection", "apprunner:CreateVpcIngressConnection", "", "aws:apprunner/vpcIngressConnection:VpcIngressConnection"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}

	// OpenSearch domain_policy / domain_saml_options: UpdateDomainConfig for C==U==D.
	for _, tfType := range []string{"aws_opensearch_domain_policy", "aws_opensearch_domain_saml_options"} {
		e := Mappings[tfType]
		for name, acts := range map[string][]string{"Create": e.Create, "Update": e.Update, "Delete": e.Delete} {
			if len(acts) != 1 || acts[0] != "es:UpdateDomainConfig" {
				t.Errorf("%s: %s = %v, want [es:UpdateDomainConfig]", tfType, name, acts)
			}
		}
	}

	// App Runner versioned configs and the deployment are not updatable / not deletable.
	for _, tfType := range []string{"aws_apprunner_auto_scaling_configuration_version", "aws_apprunner_observability_configuration"} {
		if u := Mappings[tfType].Update; len(u) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, u)
		}
	}
	if d := Mappings["aws_apprunner_deployment"].Delete; len(d) != 0 {
		t.Errorf("aws_apprunner_deployment: expected empty Delete, got %v", d)
	}

	// OpenSearch Serverless carries the "aoss:" prefix.
	for tfType, entry := range Mappings {
		if !strings.HasPrefix(tfType, "aws_opensearchserverless_") {
			continue
		}
		for _, a := range entry.Create {
			if !strings.HasPrefix(a, "aoss:") {
				t.Errorf("%s: action %q missing aoss: prefix", tfType, a)
			}
		}
	}
}

func TestRound47ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_ram_permission", "ram:CreatePermission", "AWS::RAM::Permission", "aws:ram/permission:Permission"},
		{"aws_ram_principal_association", "ram:AssociateResourceShare", "", "aws:ram/principalAssociation:PrincipalAssociation"},
		{"aws_ram_resource_association", "ram:AssociateResourceShare", "", "aws:ram/resourceAssociation:ResourceAssociation"},
		{"aws_ram_resource_share_accepter", "ram:AcceptResourceShareInvitation", "", "aws:ram/resourceShareAccepter:ResourceShareAccepter"},
		{"aws_ram_resource_share_associations_exclusive", "ram:AssociateResourceShare", "", "aws:ram/resourceShareAssociationsExclusive:ResourceShareAssociationsExclusive"},
		{"aws_ram_sharing_with_organization", "ram:EnableSharingWithAwsOrganization", "", "aws:ram/sharingWithOrganization:SharingWithOrganization"},
		{"aws_organizations_aws_service_access", "organizations:EnableAWSServiceAccess", "", "aws:organizations/awsServiceAccess:AwsServiceAccess"},
		{"aws_organizations_delegated_administrator", "organizations:RegisterDelegatedAdministrator", "", "aws:organizations/delegatedAdministrator:DelegatedAdministrator"},
		{"aws_organizations_organization", "organizations:CreateOrganization", "", "aws:organizations/organization:Organization"},
		{"aws_organizations_policy_attachment", "organizations:AttachPolicy", "", "aws:organizations/policyAttachment:PolicyAttachment"},
		{"aws_organizations_resource_policy", "organizations:PutResourcePolicy", "AWS::Organizations::ResourcePolicy", "aws:organizations/resourcePolicy:ResourcePolicy"},
		{"aws_organizations_tag", "organizations:TagResource", "", "aws:organizations/tag:Tag"},
		{"aws_notifications_channel_association", "notifications:AssociateChannel", "AWS::Notifications::ChannelAssociation", "aws:notifications/channelAssociation:ChannelAssociation"},
		{"aws_notifications_event_rule", "notifications:CreateEventRule", "AWS::Notifications::EventRule", "aws:notifications/eventRule:EventRule"},
		{"aws_notifications_managed_notification_account_contact_association", "notifications:AssociateManagedNotificationAccountContact", "AWS::Notifications::ManagedNotificationAccountContactAssociation", "aws:notifications/managedNotificationAccountContactAssociation:ManagedNotificationAccountContactAssociation"},
		{"aws_notifications_managed_notification_additional_channel_association", "notifications:AssociateManagedNotificationAdditionalChannel", "AWS::Notifications::ManagedNotificationAdditionalChannelAssociation", "aws:notifications/managedNotificationAdditionalChannelAssociation:ManagedNotificationAdditionalChannelAssociation"},
		{"aws_notifications_notification_configuration", "notifications:CreateNotificationConfiguration", "AWS::Notifications::NotificationConfiguration", "aws:notifications/notificationConfiguration:NotificationConfiguration"},
		{"aws_notifications_notification_hub", "notifications:RegisterNotificationHub", "AWS::Notifications::NotificationHub", "aws:notifications/notificationHub:NotificationHub"},
		{"aws_notifications_organizational_unit_association", "notifications:AssociateOrganizationalUnit", "AWS::Notifications::OrganizationalUnitAssociation", "aws:notifications/organizationalUnitAssociation:OrganizationalUnitAssociation"},
		{"aws_notifications_organizations_access", "notifications:EnableNotificationsAccessForOrganization", "", "aws:notifications/organizationsAccess:OrganizationsAccess"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}

	// One-shot / reconciler resources: no destroy.
	for _, tfType := range []string{"aws_ram_sharing_with_organization", "aws_ram_resource_share_associations_exclusive"} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}
	if r := Mappings["aws_ram_sharing_with_organization"].Read; len(r) != 0 {
		t.Errorf("aws_ram_sharing_with_organization: expected empty Read, got %v", r)
	}

	// aws_ram_permission: update creates a new version.
	if u := Mappings["aws_ram_permission"].Update; len(u) != 1 || u[0] != "ram:CreatePermissionVersion" {
		t.Errorf("aws_ram_permission: Update = %v, want [ram:CreatePermissionVersion]", u)
	}
}

func TestRound48ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_shield_application_layer_automatic_response", "shield:EnableApplicationLayerAutomaticResponse", "", "aws:shield/applicationLayerAutomaticResponse:ApplicationLayerAutomaticResponse"},
		{"aws_shield_drt_access_log_bucket_association", "shield:AssociateDRTLogBucket", "", "aws:shield/drtAccessLogBucketAssociation:DrtAccessLogBucketAssociation"},
		{"aws_shield_drt_access_role_arn_association", "shield:AssociateDRTRole", "", "aws:shield/drtAccessRoleArnAssociation:DrtAccessRoleArnAssociation"},
		{"aws_shield_proactive_engagement", "shield:EnableProactiveEngagement", "AWS::Shield::ProactiveEngagement", "aws:shield/proactiveEngagement:ProactiveEngagement"},
		{"aws_shield_protection_health_check_association", "shield:AssociateHealthCheck", "", "aws:shield/protectionHealthCheckAssociation:ProtectionHealthCheckAssociation"},
		{"aws_shield_subscription", "shield:CreateSubscription", "", "aws:shield/subscription:Subscription"},
		{"aws_ce_anomaly_monitor", "ce:CreateAnomalyMonitor", "AWS::CE::AnomalyMonitor", "aws:costexplorer/anomalyMonitor:AnomalyMonitor"},
		{"aws_ce_anomaly_subscription", "ce:CreateAnomalySubscription", "AWS::CE::AnomalySubscription", "aws:costexplorer/anomalySubscription:AnomalySubscription"},
		{"aws_ce_cost_allocation_tag", "ce:UpdateCostAllocationTagsStatus", "", "aws:costexplorer/costAllocationTag:CostAllocationTag"},
		{"aws_ce_cost_category", "ce:CreateCostCategoryDefinition", "AWS::CE::CostCategory", "aws:costexplorer/costCategory:CostCategory"},
		{"aws_servicequotas_service_quota", "servicequotas:RequestServiceQuotaIncrease", "", "aws:servicequotas/serviceQuota:ServiceQuota"},
		{"aws_servicequotas_template", "servicequotas:PutServiceQuotaIncreaseRequestIntoTemplate", "", "aws:servicequotas/template:Template"},
		{"aws_servicequotas_template_association", "servicequotas:AssociateServiceQuotaTemplate", "", "aws:servicequotas/templateAssociation:TemplateAssociation"},
		{"aws_servicequotas_auto_management", "servicequotas:StartAutoManagement", "", "aws:servicequotas/autoManagement:AutoManagement"},
		{"aws_kinesis_account_settings", "kinesis:UpdateAccountSettings", "", "aws:kinesis/accountSettings:AccountSettings"},
		{"aws_kinesis_resource_policy", "kinesis:PutResourcePolicy", "AWS::Kinesis::ResourcePolicy", "aws:kinesis/resourcePolicy:ResourcePolicy"},
		{"aws_kinesis_stream_consumer", "kinesis:RegisterStreamConsumer", "", "aws:kinesis/streamConsumer:StreamConsumer"},
		{"aws_kinesis_video_stream", "kinesisvideo:CreateStream", "AWS::KinesisVideo::Stream", "aws:kinesis/videoStream:VideoStream"},
		{"aws_kinesis_analytics_application", "kinesisanalytics:CreateApplication", "", "aws:kinesis/analyticsApplication:AnalyticsApplication"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}

	// Resources with no delete API.
	for _, tfType := range []string{"aws_shield_subscription", "aws_servicequotas_service_quota", "aws_kinesis_account_settings"} {
		if d := Mappings[tfType].Delete; len(d) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, d)
		}
	}

	// aws_kinesis_video_stream / _analytics_application carry their own IAM prefixes.
	for _, a := range Mappings["aws_kinesis_video_stream"].Create {
		if !strings.HasPrefix(a, "kinesisvideo:") {
			t.Errorf("aws_kinesis_video_stream: %q missing kinesisvideo: prefix", a)
		}
	}
	for _, a := range Mappings["aws_kinesis_analytics_application"].Create {
		if !strings.HasPrefix(a, "kinesisanalytics:") {
			t.Errorf("aws_kinesis_analytics_application: %q missing kinesisanalytics: prefix", a)
		}
	}
}

func TestRound49ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_ebs_default_kms_key", "ec2:ModifyEbsDefaultKmsKeyId", "", "aws:ebs/defaultKmsKey:DefaultKmsKey"},
		{"aws_ebs_encryption_by_default", "ec2:EnableEbsEncryptionByDefault", "", "aws:ebs/encryptionByDefault:EncryptionByDefault"},
		{"aws_ebs_fast_snapshot_restore", "ec2:EnableFastSnapshotRestores", "", "aws:ebs/fastSnapshotRestore:FastSnapshotRestore"},
		{"aws_ebs_snapshot_block_public_access", "ec2:EnableSnapshotBlockPublicAccess", "", "aws:ebs/snapshotBlockPublicAccess:SnapshotBlockPublicAccess"},
		{"aws_ebs_snapshot_copy", "ec2:CopySnapshot", "", "aws:ebs/snapshotCopy:SnapshotCopy"},
		{"aws_ebs_snapshot_import", "ec2:ImportSnapshot", "", "aws:ebs/snapshotImport:SnapshotImport"},
		{"aws_ebs_volume_copy", "ec2:CopyVolumes", "", "aws:ebs/volumeCopy:VolumeCopy"},
		{"aws_emr_block_public_access_configuration", "elasticmapreduce:PutBlockPublicAccessConfiguration", "", "aws:emr/blockPublicAccessConfiguration:BlockPublicAccessConfiguration"},
		{"aws_emr_instance_fleet", "elasticmapreduce:AddInstanceFleet", "", "aws:emr/instanceFleet:InstanceFleet"},
		{"aws_emr_instance_group", "elasticmapreduce:AddInstanceGroups", "", "aws:emr/instanceGroup:InstanceGroup"},
		{"aws_emr_managed_scaling_policy", "elasticmapreduce:PutManagedScalingPolicy", "", "aws:emr/managedScalingPolicy:ManagedScalingPolicy"},
		{"aws_emr_security_configuration", "elasticmapreduce:CreateSecurityConfiguration", "AWS::EMR::SecurityConfiguration", "aws:emr/securityConfiguration:SecurityConfiguration"},
		{"aws_emr_studio", "elasticmapreduce:CreateStudio", "AWS::EMR::Studio", "aws:emr/studio:Studio"},
		{"aws_emr_studio_session_mapping", "elasticmapreduce:CreateStudioSessionMapping", "AWS::EMR::StudioSessionMapping", "aws:emr/studioSessionMapping:StudioSessionMapping"},
		{"aws_eks_access_entry", "eks:CreateAccessEntry", "AWS::EKS::AccessEntry", "aws:eks/accessEntry:AccessEntry"},
		{"aws_eks_access_policy_association", "eks:AssociateAccessPolicy", "", "aws:eks/accessPolicyAssociation:AccessPolicyAssociation"},
		{"aws_eks_addon", "eks:CreateAddon", "AWS::EKS::Addon", "aws:eks/addon:Addon"},
		{"aws_eks_identity_provider_config", "eks:AssociateIdentityProviderConfig", "AWS::EKS::IdentityProviderConfig", "aws:eks/identityProviderConfig:IdentityProviderConfig"},
		{"aws_eks_pod_identity_association", "eks:CreatePodIdentityAssociation", "AWS::EKS::PodIdentityAssociation", "aws:eks/podIdentityAssociation:PodIdentityAssociation"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}

	// This round's EMR resources carry the "elasticmapreduce:" prefix.
	for _, tfType := range []string{
		"aws_emr_block_public_access_configuration", "aws_emr_instance_fleet",
		"aws_emr_instance_group", "aws_emr_managed_scaling_policy",
		"aws_emr_security_configuration", "aws_emr_studio", "aws_emr_studio_session_mapping",
	} {
		for _, a := range Mappings[tfType].Create {
			if !strings.HasPrefix(a, "elasticmapreduce:") {
				t.Errorf("%s: action %q missing elasticmapreduce: prefix", tfType, a)
			}
		}
	}

	// EBS singletons Reset/Disable on destroy.
	{
		e := Mappings["aws_ebs_default_kms_key"]
		if len(e.Delete) != 1 || e.Delete[0] != "ec2:ResetEbsDefaultKmsKeyId" {
			t.Errorf("aws_ebs_default_kms_key: Delete = %v, want [ec2:ResetEbsDefaultKmsKeyId]", e.Delete)
		}
	}
}

func TestRound50ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_autoscaling_attachment", "autoscaling:AttachLoadBalancers", "", "aws:autoscaling/attachment:Attachment"},
		{"aws_autoscaling_group_tag", "autoscaling:CreateOrUpdateTags", "", "aws:autoscaling/tag:Tag"},
		{"aws_autoscaling_lifecycle_hook", "autoscaling:PutLifecycleHook", "AWS::AutoScaling::LifecycleHook", "aws:autoscaling/lifecycleHook:LifecycleHook"},
		{"aws_autoscaling_notification", "autoscaling:PutNotificationConfiguration", "", "aws:autoscaling/notification:Notification"},
		{"aws_autoscaling_schedule", "autoscaling:PutScheduledUpdateGroupAction", "AWS::AutoScaling::ScheduledAction", "aws:autoscaling/schedule:Schedule"},
		{"aws_autoscaling_traffic_source_attachment", "autoscaling:AttachTrafficSources", "", "aws:autoscaling/trafficSourceAttachment:TrafficSourceAttachment"},
		{"aws_dms_certificate", "dms:ImportCertificate", "AWS::DMS::Certificate", "aws:dms/certificate:Certificate"},
		{"aws_dms_event_subscription", "dms:CreateEventSubscription", "AWS::DMS::EventSubscription", "aws:dms/eventSubscription:EventSubscription"},
		{"aws_dms_replication_subnet_group", "dms:CreateReplicationSubnetGroup", "AWS::DMS::ReplicationSubnetGroup", "aws:dms/replicationSubnetGroup:ReplicationSubnetGroup"},
		{"aws_dms_s3_endpoint", "dms:CreateEndpoint", "", "aws:dms/s3Endpoint:S3Endpoint"},
		{"aws_transcribe_language_model", "transcribe:CreateLanguageModel", "", "aws:transcribe/languageModel:LanguageModel"},
		{"aws_transcribe_medical_vocabulary", "transcribe:CreateMedicalVocabulary", "", "aws:transcribe/medicalVocabulary:MedicalVocabulary"},
		{"aws_transcribe_vocabulary", "transcribe:CreateVocabulary", "", "aws:transcribe/vocabulary:Vocabulary"},
		{"aws_transcribe_vocabulary_filter", "transcribe:CreateVocabularyFilter", "", "aws:transcribe/vocabularyFilter:VocabularyFilter"},
		{"aws_xray_encryption_config", "xray:PutEncryptionConfig", "", "aws:xray/encryptionConfig:EncryptionConfig"},
		{"aws_xray_indexing_rule", "xray:UpdateIndexingRule", "", "aws:xray/indexingRule:IndexingRule"},
		{"aws_xray_resource_policy", "xray:PutResourcePolicy", "AWS::XRay::ResourcePolicy", "aws:xray/resourcePolicy:ResourcePolicy"},
		{"aws_xray_trace_segment_destination", "xray:UpdateTraceSegmentDestination", "", "aws:xray/traceSegmentDestination:TraceSegmentDestination"},
	}

	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}

	// X-Ray singletons: Put/Update for every write.
	for tfType, a := range map[string]string{
		"aws_xray_encryption_config":         "xray:PutEncryptionConfig",
		"aws_xray_indexing_rule":             "xray:UpdateIndexingRule",
		"aws_xray_trace_segment_destination": "xray:UpdateTraceSegmentDestination",
	} {
		e := Mappings[tfType]
		for name, acts := range map[string][]string{"Create": e.Create, "Update": e.Update, "Delete": e.Delete} {
			if len(acts) != 1 || acts[0] != a {
				t.Errorf("%s: %s = %v, want [%s]", tfType, name, acts, a)
			}
		}
	}
}

func TestRound51ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_api_gateway_account", "apigateway:PATCH", "AWS::ApiGateway::Account", "aws:apigateway/account:Account"},
		{"aws_api_gateway_client_certificate", "apigateway:POST", "AWS::ApiGateway::ClientCertificate", "aws:apigateway/clientCertificate:ClientCertificate"},
		{"aws_api_gateway_documentation_part", "apigateway:POST", "AWS::ApiGateway::DocumentationPart", "aws:apigateway/documentationPart:DocumentationPart"},
		{"aws_api_gateway_documentation_version", "apigateway:POST", "AWS::ApiGateway::DocumentationVersion", "aws:apigateway/documentationVersion:DocumentationVersion"},
		{"aws_api_gateway_domain_name_access_association", "apigateway:POST", "", "aws:apigateway/domainNameAccessAssociation:DomainNameAccessAssociation"},
		{"aws_api_gateway_gateway_response", "apigateway:PUT", "AWS::ApiGateway::GatewayResponse", "aws:apigateway/response:Response"},
		{"aws_api_gateway_integration", "apigateway:PUT", "", "aws:apigateway/integration:Integration"},
		{"aws_api_gateway_integration_response", "apigateway:PUT", "", "aws:apigateway/integrationResponse:IntegrationResponse"},
		{"aws_api_gateway_method_response", "apigateway:PUT", "", "aws:apigateway/methodResponse:MethodResponse"},
		{"aws_api_gateway_method_settings", "apigateway:PATCH", "", "aws:apigateway/methodSettings:MethodSettings"},
		{"aws_api_gateway_model", "apigateway:POST", "AWS::ApiGateway::Model", "aws:apigateway/model:Model"},
		{"aws_api_gateway_request_validator", "apigateway:POST", "AWS::ApiGateway::RequestValidator", "aws:apigateway/requestValidator:RequestValidator"},
		{"aws_api_gateway_rest_api_policy", "apigateway:PATCH", "", "aws:apigateway/restApiPolicy:RestApiPolicy"},
		{"aws_api_gateway_rest_api_put", "apigateway:PUT", "", "aws:apigateway/restApiPut:RestApiPut"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	verbs := map[string]bool{"apigateway:GET": true, "apigateway:POST": true, "apigateway:PUT": true, "apigateway:PATCH": true, "apigateway:DELETE": true}
	for _, c := range cases {
		e := Mappings[c.tfType]
		for _, set := range [][]string{e.Create, e.Read, e.Update, e.Delete} {
			for _, a := range set {
				if !verbs[a] {
					t.Errorf("%s: %q is not a generic apigateway HTTP verb", c.tfType, a)
				}
			}
		}
	}
}

func TestRound52ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_elb", "elasticloadbalancing:CreateLoadBalancer", "AWS::ElasticLoadBalancing::LoadBalancer", "aws:elb/loadBalancer:LoadBalancer"},
		{"aws_elb_attachment", "elasticloadbalancing:RegisterInstancesWithLoadBalancer", "", "aws:elb/attachment:Attachment"},
		{"aws_app_cookie_stickiness_policy", "elasticloadbalancing:CreateAppCookieStickinessPolicy", "", "aws:elb/appCookieStickinessPolicy:AppCookieStickinessPolicy"},
		{"aws_lb_cookie_stickiness_policy", "elasticloadbalancing:CreateLBCookieStickinessPolicy", "", "aws:elb/loadBalancerCookieStickinessPolicy:LoadBalancerCookieStickinessPolicy"},
		{"aws_lb_ssl_negotiation_policy", "elasticloadbalancing:CreateLoadBalancerPolicy", "", "aws:elb/sslNegotiationPolicy:SslNegotiationPolicy"},
		{"aws_load_balancer_policy", "elasticloadbalancing:CreateLoadBalancerPolicy", "", "aws:elb/loadBalancerPolicy:LoadBalancerPolicy"},
		{"aws_load_balancer_backend_server_policy", "elasticloadbalancing:SetLoadBalancerPoliciesForBackendServer", "", "aws:elb/loadBalancerBackendServerPolicy:LoadBalancerBackendServerPolicy"},
		{"aws_load_balancer_listener_policy", "elasticloadbalancing:SetLoadBalancerPoliciesOfListener", "", "aws:elb/listenerPolicy:ListenerPolicy"},
		{"aws_proxy_protocol_policy", "elasticloadbalancing:CreateLoadBalancerPolicy", "", "aws:ec2/proxyProtocolPolicy:ProxyProtocolPolicy"},
		{"aws_lb_trust_store", "elasticloadbalancing:CreateTrustStore", "AWS::ElasticLoadBalancingV2::TrustStore", "aws:lb/trustStore:TrustStore"},
		{"aws_lb_trust_store_revocation", "elasticloadbalancing:AddTrustStoreRevocations", "AWS::ElasticLoadBalancingV2::TrustStoreRevocation", "aws:lb/trustStoreRevocation:TrustStoreRevocation"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	for _, tfType := range []string{"aws_load_balancer_backend_server_policy", "aws_load_balancer_listener_policy"} {
		e := Mappings[tfType]
		for _, set := range [][]string{e.Create, e.Update, e.Delete} {
			if len(set) != 1 || !strings.HasPrefix(set[0], "elasticloadbalancing:SetLoadBalancerPolicies") {
				t.Errorf("%s: expected single SetLoadBalancerPolicies* call, got %v", tfType, set)
			}
		}
	}
}

func TestRound53ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_acmpca_certificate", "acm-pca:IssueCertificate", "AWS::ACMPCA::Certificate", "aws:acmpca/certificate:Certificate"},
		{"aws_acmpca_certificate_authority_certificate", "acm-pca:ImportCertificateAuthorityCertificate", "AWS::ACMPCA::CertificateAuthorityActivation", "aws:acmpca/certificateAuthorityCertificate:CertificateAuthorityCertificate"},
		{"aws_acmpca_permission", "acm-pca:CreatePermission", "AWS::ACMPCA::Permission", "aws:acmpca/permission:Permission"},
		{"aws_acmpca_policy", "acm-pca:PutPolicy", "", "aws:acmpca/policy:Policy"},
		{"aws_acm_certificate_validation", "acm:DescribeCertificate", "", "aws:acm/certificateValidation:CertificateValidation"},
		{"aws_rds_certificate", "rds:ModifyCertificates", "", "aws:rds/certificate:Certificate"},
		{"aws_rds_custom_db_engine_version", "rds:CreateCustomDBEngineVersion", "", "aws:rds/customDbEngineVersion:CustomDbEngineVersion"},
		{"aws_rds_instance_state", "rds:StartDBInstance", "", "aws:rds/instanceDesiredState:InstanceDesiredState"},
		{"aws_rds_integration", "rds:CreateIntegration", "AWS::RDS::Integration", "aws:rds/integration:Integration"},
		{"aws_db_instance_automated_backups_replication", "rds:StartDBInstanceAutomatedBackupsReplication", "", "aws:rds/instanceAutomatedBackupsReplication:InstanceAutomatedBackupsReplication"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	{
		e := Mappings["aws_rds_certificate"]
		for _, set := range [][]string{e.Create, e.Update, e.Delete} {
			if len(set) != 1 || set[0] != "rds:ModifyCertificates" {
				t.Errorf("aws_rds_certificate: expected [rds:ModifyCertificates], got %v", set)
			}
		}
	}
	{
		e := Mappings["aws_acmpca_certificate"]
		if len(e.Update) != 0 || len(e.Delete) != 0 {
			t.Errorf("aws_acmpca_certificate: expected empty Update/Delete, got %v / %v", e.Update, e.Delete)
		}
	}
}

func TestRound54ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_fsx_data_repository_association", "fsx:CreateDataRepositoryAssociation", "AWS::FSx::DataRepositoryAssociation", "aws:fsx/dataRepositoryAssociation:DataRepositoryAssociation"},
		{"aws_fsx_file_cache", "fsx:CreateFileCache", "", "aws:fsx/fileCache:FileCache"},
		{"aws_fsx_openzfs_snapshot", "fsx:CreateSnapshot", "", "aws:fsx/openZfsSnapshot:OpenZfsSnapshot"},
		{"aws_fsx_s3_access_point_attachment", "fsx:CreateAndAttachS3AccessPoint", "", "aws:fsx/s3AccessPointAttachment:S3AccessPointAttachment"},
		{"aws_vpn_connection_route", "ec2:CreateVpnConnectionRoute", "", "aws:ec2/vpnConnectionRoute:VpnConnectionRoute"},
		{"aws_vpn_gateway_attachment", "ec2:AttachVpnGateway", "", "aws:ec2/vpnGatewayAttachment:VpnGatewayAttachment"},
		{"aws_vpn_gateway_route_propagation", "ec2:EnableVgwRoutePropagation", "", "aws:ec2/vpnGatewayRoutePropagation:VpnGatewayRoutePropagation"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	for _, tfType := range []string{"aws_vpn_connection_route", "aws_vpn_gateway_attachment", "aws_vpn_gateway_route_propagation"} {
		e := Mappings[tfType]
		if len(e.Update) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, e.Update)
		}
		for _, a := range e.Delete {
			if !strings.HasPrefix(a, "ec2:") {
				t.Errorf("%s: Delete action %q missing ec2: prefix", tfType, a)
			}
		}
	}
}

func TestRound55ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_codebuild_fleet", "codebuild:CreateFleet", "AWS::CodeBuild::Fleet", "aws:codebuild/fleet:Fleet"},
		{"aws_codebuild_report_group", "codebuild:CreateReportGroup", "AWS::CodeBuild::ReportGroup", "aws:codebuild/reportGroup:ReportGroup"},
		{"aws_codebuild_resource_policy", "codebuild:PutResourcePolicy", "", "aws:codebuild/resourcePolicy:ResourcePolicy"},
		{"aws_codebuild_source_credential", "codebuild:ImportSourceCredentials", "AWS::CodeBuild::SourceCredential", "aws:codebuild/sourceCredential:SourceCredential"},
		{"aws_codebuild_webhook", "codebuild:CreateWebhook", "", "aws:codebuild/webhook:Webhook"},
		{"aws_codecommit_approval_rule_template", "codecommit:CreateApprovalRuleTemplate", "", "aws:codecommit/approvalRuleTemplate:ApprovalRuleTemplate"},
		{"aws_codecommit_approval_rule_template_association", "codecommit:AssociateApprovalRuleTemplateWithRepository", "", "aws:codecommit/approvalRuleTemplateAssociation:ApprovalRuleTemplateAssociation"},
		{"aws_codecommit_repository", "codecommit:CreateRepository", "AWS::CodeCommit::Repository", "aws:codecommit/repository:Repository"},
		{"aws_codecommit_trigger", "codecommit:PutRepositoryTriggers", "", "aws:codecommit/trigger:Trigger"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	{
		e := Mappings["aws_codecommit_trigger"]
		for _, set := range [][]string{e.Create, e.Update, e.Delete} {
			if len(set) != 1 || set[0] != "codecommit:PutRepositoryTriggers" {
				t.Errorf("aws_codecommit_trigger: expected [codecommit:PutRepositoryTriggers], got %v", set)
			}
		}
	}
}

func TestRound56ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_evidently_project", "evidently:CreateProject", "AWS::Evidently::Project", "aws:evidently/project:Project"},
		{"aws_evidently_feature", "evidently:CreateFeature", "AWS::Evidently::Feature", "aws:evidently/feature:Feature"},
		{"aws_evidently_launch", "evidently:CreateLaunch", "AWS::Evidently::Launch", "aws:evidently/launch:Launch"},
		{"aws_evidently_segment", "evidently:CreateSegment", "AWS::Evidently::Segment", "aws:evidently/segment:Segment"},
		{"aws_ivs_channel", "ivs:CreateChannel", "AWS::IVS::Channel", "aws:ivs/channel:Channel"},
		{"aws_ivs_playback_key_pair", "ivs:ImportPlaybackKeyPair", "AWS::IVS::PlaybackKeyPair", "aws:ivs/playbackKeyPair:PlaybackKeyPair"},
		{"aws_ivs_recording_configuration", "ivs:CreateRecordingConfiguration", "AWS::IVS::RecordingConfiguration", "aws:ivs/recordingConfiguration:RecordingConfiguration"},
		{"aws_ivschat_room", "ivschat:CreateRoom", "AWS::IVSChat::Room", "aws:ivschat/room:Room"},
		{"aws_ivschat_logging_configuration", "ivschat:CreateLoggingConfiguration", "AWS::IVSChat::LoggingConfiguration", "aws:ivschat/loggingConfiguration:LoggingConfiguration"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The two immutable IVS resources have no Update action.
	for _, tfType := range []string{"aws_ivs_playback_key_pair", "aws_ivs_recording_configuration", "aws_evidently_segment"} {
		if len(Mappings[tfType].Update) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, Mappings[tfType].Update)
		}
	}
}

func TestRound57ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_route53recoverycontrolconfig_cluster", "route53-recovery-control-config:CreateCluster", "AWS::Route53RecoveryControl::Cluster", "aws:route53recoverycontrol/cluster:Cluster"},
		{"aws_route53recoverycontrolconfig_control_panel", "route53-recovery-control-config:CreateControlPanel", "AWS::Route53RecoveryControl::ControlPanel", "aws:route53recoverycontrol/controlPanel:ControlPanel"},
		{"aws_route53recoverycontrolconfig_routing_control", "route53-recovery-control-config:CreateRoutingControl", "AWS::Route53RecoveryControl::RoutingControl", "aws:route53recoverycontrol/routingControl:RoutingControl"},
		{"aws_route53recoverycontrolconfig_safety_rule", "route53-recovery-control-config:CreateSafetyRule", "AWS::Route53RecoveryControl::SafetyRule", "aws:route53recoverycontrol/safetyRule:SafetyRule"},
		{"aws_route53recoveryreadiness_cell", "route53-recovery-readiness:CreateCell", "AWS::Route53RecoveryReadiness::Cell", "aws:route53recoveryreadiness/cell:Cell"},
		{"aws_route53recoveryreadiness_readiness_check", "route53-recovery-readiness:CreateReadinessCheck", "AWS::Route53RecoveryReadiness::ReadinessCheck", "aws:route53recoveryreadiness/readinessCheck:ReadinessCheck"},
		{"aws_route53recoveryreadiness_recovery_group", "route53-recovery-readiness:CreateRecoveryGroup", "AWS::Route53RecoveryReadiness::RecoveryGroup", "aws:route53recoveryreadiness/recoveryGroup:RecoveryGroup"},
		{"aws_route53recoveryreadiness_resource_set", "route53-recovery-readiness:CreateResourceSet", "AWS::Route53RecoveryReadiness::ResourceSet", "aws:route53recoveryreadiness/resourceSet:ResourceSet"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Every action carries a hyphenated route53-recovery-* prefix.
	for _, c := range cases {
		for _, set := range [][]string{Mappings[c.tfType].Create, Mappings[c.tfType].Read, Mappings[c.tfType].Update, Mappings[c.tfType].Delete} {
			for _, a := range set {
				if !strings.HasPrefix(a, "route53-recovery-") {
					t.Errorf("%s: action %q missing route53-recovery- prefix", c.tfType, a)
				}
			}
		}
	}
}

func TestRound58ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_inspector2_enabler", "inspector2:Enable", "", "aws:inspector2/enabler:Enabler"},
		{"aws_inspector2_delegated_admin_account", "inspector2:EnableDelegatedAdminAccount", "", "aws:inspector2/delegatedAdminAccount:DelegatedAdminAccount"},
		{"aws_inspector2_member_association", "inspector2:AssociateMember", "", "aws:inspector2/memberAssociation:MemberAssociation"},
		{"aws_inspector2_organization_configuration", "inspector2:UpdateOrganizationConfiguration", "", "aws:inspector2/organizationConfiguration:OrganizationConfiguration"},
		{"aws_inspector_assessment_target", "inspector:CreateAssessmentTarget", "AWS::Inspector::AssessmentTarget", "aws:inspector/assessmentTarget:AssessmentTarget"},
		{"aws_inspector_assessment_template", "inspector:CreateAssessmentTemplate", "AWS::Inspector::AssessmentTemplate", "aws:inspector/assessmentTemplate:AssessmentTemplate"},
		{"aws_inspector_resource_group", "inspector:CreateResourceGroup", "AWS::Inspector::ResourceGroup", "aws:inspector/resourceGroup:ResourceGroup"},
		{"aws_fms_admin_account", "fms:AssociateAdminAccount", "", "aws:fms/adminAccount:AdminAccount"},
		{"aws_fms_policy", "fms:PutPolicy", "AWS::FMS::Policy", "aws:fms/policy:Policy"},
		{"aws_fms_resource_set", "fms:PutResourceSet", "AWS::FMS::ResourceSet", "aws:fms/resourceSet:ResourceSet"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// fms_policy / fms_resource_set are Put-for-write singletons.
	for _, tfType := range []string{"aws_fms_policy", "aws_fms_resource_set"} {
		e := Mappings[tfType]
		if !contains(e.Update, e.Create[0]) {
			t.Errorf("%s: Update should reuse the Put* create action", tfType)
		}
	}
}

func TestRound59ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_pinpoint_adm_channel", "mobiletargeting:UpdateAdmChannel", "AWS::Pinpoint::ADMChannel", "aws:pinpoint/admChannel:AdmChannel"},
		{"aws_pinpoint_apns_channel", "mobiletargeting:UpdateApnsChannel", "AWS::Pinpoint::APNSChannel", "aws:pinpoint/apnsChannel:ApnsChannel"},
		{"aws_pinpoint_apns_sandbox_channel", "mobiletargeting:UpdateApnsSandboxChannel", "AWS::Pinpoint::APNSSandboxChannel", "aws:pinpoint/apnsSandboxChannel:ApnsSandboxChannel"},
		{"aws_pinpoint_apns_voip_channel", "mobiletargeting:UpdateApnsVoipChannel", "AWS::Pinpoint::APNSVoipChannel", "aws:pinpoint/apnsVoipChannel:ApnsVoipChannel"},
		{"aws_pinpoint_apns_voip_sandbox_channel", "mobiletargeting:UpdateApnsVoipSandboxChannel", "AWS::Pinpoint::APNSVoipSandboxChannel", "aws:pinpoint/apnsVoipSandboxChannel:ApnsVoipSandboxChannel"},
		{"aws_pinpoint_baidu_channel", "mobiletargeting:UpdateBaiduChannel", "AWS::Pinpoint::BaiduChannel", "aws:pinpoint/baiduChannel:BaiduChannel"},
		{"aws_pinpoint_email_channel", "mobiletargeting:UpdateEmailChannel", "AWS::Pinpoint::EmailChannel", "aws:pinpoint/emailChannel:EmailChannel"},
		{"aws_pinpoint_gcm_channel", "mobiletargeting:UpdateGcmChannel", "AWS::Pinpoint::GCMChannel", "aws:pinpoint/gcmChannel:GcmChannel"},
		{"aws_pinpoint_sms_channel", "mobiletargeting:UpdateSmsChannel", "AWS::Pinpoint::SMSChannel", "aws:pinpoint/smsChannel:SmsChannel"},
		{"aws_pinpoint_email_template", "mobiletargeting:CreateEmailTemplate", "AWS::Pinpoint::EmailTemplate", "aws:pinpoint/emailTemplate:EmailTemplate"},
		{"aws_pinpoint_event_stream", "mobiletargeting:PutEventStream", "AWS::Pinpoint::EventStream", "aws:pinpoint/eventStream:EventStream"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Channels are Update-to-create singletons -> Create == Update.
	for tf := range map[string]bool{"aws_pinpoint_adm_channel": true, "aws_pinpoint_gcm_channel": true, "aws_pinpoint_sms_channel": true} {
		e := Mappings[tf]
		if len(e.Create) != 1 || e.Create[0] != e.Update[0] {
			t.Errorf("%s: expected Create == Update singleton, got %v / %v", tf, e.Create, e.Update)
		}
	}
}

func TestRound60ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_dataexchange_data_set", "dataexchange:CreateDataSet", "AWS::DataExchange::DataSet", "aws:dataexchange/dataSet:DataSet"},
		{"aws_dataexchange_revision", "dataexchange:CreateRevision", "", "aws:dataexchange/revision:Revision"},
		{"aws_dataexchange_revision_assets", "dataexchange:CreateRevision", "", "aws:dataexchange/revisionAssets:RevisionAssets"},
		{"aws_dataexchange_event_action", "dataexchange:CreateEventAction", "", "aws:dataexchange/eventAction:EventAction"},
		{"aws_glacier_vault", "glacier:CreateVault", "AWS::Glacier::Vault", "aws:glacier/vault:Vault"},
		{"aws_glacier_vault_lock", "glacier:InitiateVaultLock", "", "aws:glacier/vaultLock:VaultLock"},
		{"aws_globalaccelerator_custom_routing_accelerator", "globalaccelerator:CreateCustomRoutingAccelerator", "", "aws:globalaccelerator/customRoutingAccelerator:CustomRoutingAccelerator"},
		{"aws_globalaccelerator_custom_routing_listener", "globalaccelerator:CreateCustomRoutingListener", "", "aws:globalaccelerator/customRoutingListener:CustomRoutingListener"},
		{"aws_globalaccelerator_custom_routing_endpoint_group", "globalaccelerator:CreateCustomRoutingEndpointGroup", "", "aws:globalaccelerator/customRoutingEndpointGroup:CustomRoutingEndpointGroup"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// glacier_vault_lock is immutable once sealed.
	if len(Mappings["aws_glacier_vault_lock"].Update) != 0 {
		t.Errorf("aws_glacier_vault_lock: expected empty Update, got %v", Mappings["aws_glacier_vault_lock"].Update)
	}
}

func TestRound61ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_route", "ec2:CreateRoute", "", "aws:ec2/route:Route"},
		{"aws_network_interface", "ec2:CreateNetworkInterface", "AWS::EC2::NetworkInterface", "aws:ec2/networkInterface:NetworkInterface"},
		{"aws_network_interface_attachment", "ec2:AttachNetworkInterface", "AWS::EC2::NetworkInterfaceAttachment", "aws:ec2/networkInterfaceAttachment:NetworkInterfaceAttachment"},
		{"aws_network_interface_permission", "ec2:CreateNetworkInterfacePermission", "", "aws:ec2/networkInterfacePermission:NetworkInterfacePermission"},
		{"aws_network_interface_sg_attachment", "ec2:ModifyNetworkInterfaceAttribute", "", "aws:ec2/networkInterfaceSecurityGroupAttachment:NetworkInterfaceSecurityGroupAttachment"},
		{"aws_egress_only_internet_gateway", "ec2:CreateEgressOnlyInternetGateway", "AWS::EC2::EgressOnlyInternetGateway", "aws:ec2/egressOnlyInternetGateway:EgressOnlyInternetGateway"},
		{"aws_internet_gateway_attachment", "ec2:AttachInternetGateway", "", "aws:ec2/internetGatewayAttachment:InternetGatewayAttachment"},
		{"aws_network_acl_rule", "ec2:CreateNetworkAclEntry", "", "aws:ec2/networkAclRule:NetworkAclRule"},
		{"aws_network_acl_association", "ec2:ReplaceNetworkAclAssociation", "", "aws:ec2/networkAclAssociation:NetworkAclAssociation"},
		{"aws_main_route_table_association", "ec2:ReplaceRouteTableAssociation", "", "aws:ec2/mainRouteTableAssociation:MainRouteTableAssociation"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Every action is ec2:.
	for _, c := range cases {
		for _, set := range [][]string{Mappings[c.tfType].Create, Mappings[c.tfType].Read, Mappings[c.tfType].Update, Mappings[c.tfType].Delete} {
			for _, a := range set {
				if !strings.HasPrefix(a, "ec2:") {
					t.Errorf("%s: action %q missing ec2: prefix", c.tfType, a)
				}
			}
		}
	}
}

func TestRound62ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_eip_association", "ec2:AssociateAddress", "AWS::EC2::EIPAssociation", "aws:ec2/eipAssociation:EipAssociation"},
		{"aws_eip_domain_name", "ec2:ModifyAddressAttribute", "", "aws:ec2/eipDomainName:EipDomainName"},
		{"aws_nat_gateway_eip_association", "ec2:AssociateNatGatewayAddress", "", "aws:ec2/natGatewayEipAssociation:NatGatewayEipAssociation"},
		{"aws_vpc_ipam_pool_cidr", "ec2:ProvisionIpamPoolCidr", "", "aws:ec2/vpcIpamPoolCidr:VpcIpamPoolCidr"},
		{"aws_vpc_ipam_pool_cidr_allocation", "ec2:AllocateIpamPoolCidr", "", "aws:ec2/vpcIpamPoolCidrAllocation:VpcIpamPoolCidrAllocation"},
		{"aws_vpc_ipam_resource_discovery", "ec2:CreateIpamResourceDiscovery", "AWS::EC2::IPAMResourceDiscovery", "aws:ec2/vpcIpamResourceDiscovery:VpcIpamResourceDiscovery"},
		{"aws_vpc_ipam_resource_discovery_association", "ec2:AssociateIpamResourceDiscovery", "AWS::EC2::IPAMResourceDiscoveryAssociation", "aws:ec2/vpcIpamResourceDiscoveryAssociation:VpcIpamResourceDiscoveryAssociation"},
		{"aws_vpc_ipam_organization_admin_account", "ec2:EnableIpamOrganizationAdminAccount", "", "aws:ec2/vpcIpamOrganizationAdminAccount:VpcIpamOrganizationAdminAccount"},
		{"aws_vpc_ipam_preview_next_cidr", "ec2:GetIpamPoolCidrs", "", "aws:ec2/vpcIpamPreviewNextCidr:VpcIpamPreviewNextCidr"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The immutable associations carry no Update action.
	for _, tfType := range []string{"aws_eip_association", "aws_nat_gateway_eip_association", "aws_vpc_ipam_pool_cidr", "aws_vpc_ipam_pool_cidr_allocation"} {
		if len(Mappings[tfType].Update) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, Mappings[tfType].Update)
		}
	}
}

func TestRound63ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_default_vpc", "ec2:CreateDefaultVpc", "", "aws:ec2/defaultVpc:DefaultVpc"},
		{"aws_default_subnet", "ec2:CreateDefaultSubnet", "", "aws:ec2/defaultSubnet:DefaultSubnet"},
		{"aws_default_route_table", "ec2:CreateRoute", "", "aws:ec2/defaultRouteTable:DefaultRouteTable"},
		{"aws_default_network_acl", "ec2:CreateNetworkAclEntry", "", "aws:ec2/defaultNetworkAcl:DefaultNetworkAcl"},
		{"aws_default_security_group", "ec2:AuthorizeSecurityGroupIngress", "", "aws:ec2/defaultSecurityGroup:DefaultSecurityGroup"},
		{"aws_default_vpc_dhcp_options", "ec2:DescribeDhcpOptions", "", "aws:ec2/defaultVpcDhcpOptions:DefaultVpcDhcpOptions"},
		{"aws_spot_fleet_request", "ec2:RequestSpotFleet", "AWS::EC2::SpotFleet", "aws:ec2/spotFleetRequest:SpotFleetRequest"},
		{"aws_spot_instance_request", "ec2:RequestSpotInstances", "", "aws:ec2/spotInstanceRequest:SpotInstanceRequest"},
		{"aws_spot_datafeed_subscription", "ec2:CreateSpotDatafeedSubscription", "", "aws:ec2/spotDatafeedSubscription:SpotDatafeedSubscription"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The two adopt-only resources have no delete API.
	for _, tfType := range []string{"aws_default_network_acl", "aws_default_vpc_dhcp_options"} {
		if len(Mappings[tfType].Delete) != 0 {
			t.Errorf("%s: expected empty Delete, got %v", tfType, Mappings[tfType].Delete)
		}
	}
}

func TestRound64ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_identitystore_user", "identitystore:CreateUser", "", "aws:identitystore/user:User"},
		{"aws_identitystore_group", "identitystore:CreateGroup", "", "aws:identitystore/group:Group"},
		{"aws_identitystore_group_membership", "identitystore:CreateGroupMembership", "", "aws:identitystore/groupMembership:GroupMembership"},
		{"aws_rolesanywhere_profile", "rolesanywhere:CreateProfile", "AWS::RolesAnywhere::Profile", "aws:rolesanywhere/profile:Profile"},
		{"aws_rolesanywhere_trust_anchor", "rolesanywhere:CreateTrustAnchor", "AWS::RolesAnywhere::TrustAnchor", "aws:rolesanywhere/trustAnchor:TrustAnchor"},
		{"aws_signer_signing_job", "signer:StartSigningJob", "", "aws:signer/signingJob:SigningJob"},
		{"aws_signer_signing_profile", "signer:PutSigningProfile", "AWS::Signer::SigningProfile", "aws:signer/signingProfile:SigningProfile"},
		{"aws_signer_signing_profile_permission", "signer:AddProfilePermission", "AWS::Signer::ProfilePermission", "aws:signer/signingProfilePermission:SigningProfilePermission"},
		{"aws_rbin_rule", "rbin:CreateRule", "AWS::Rbin::Rule", "aws:rbin/rule:Rule"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// signing_job never updates or deletes.
	{
		e := Mappings["aws_signer_signing_job"]
		if len(e.Update) != 0 || len(e.Delete) != 0 {
			t.Errorf("aws_signer_signing_job: expected empty Update/Delete, got %v / %v", e.Update, e.Delete)
		}
	}
}

func TestRound65ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_service_discovery_http_namespace", "servicediscovery:CreateHttpNamespace", "AWS::ServiceDiscovery::HttpNamespace", "aws:servicediscovery/httpNamespace:HttpNamespace"},
		{"aws_service_discovery_public_dns_namespace", "servicediscovery:CreatePublicDnsNamespace", "AWS::ServiceDiscovery::PublicDnsNamespace", "aws:servicediscovery/publicDnsNamespace:PublicDnsNamespace"},
		{"aws_service_discovery_instance", "servicediscovery:RegisterInstance", "AWS::ServiceDiscovery::Instance", "aws:servicediscovery/instance:Instance"},
		{"aws_resourcegroups_group", "resource-groups:CreateGroup", "AWS::ResourceGroups::Group", "aws:resourcegroups/group:Group"},
		{"aws_resourcegroups_resource", "resource-groups:GroupResources", "", "aws:resourcegroups/resource:Resource"},
		{"aws_servicecatalogappregistry_application", "servicecatalog:CreateApplication", "AWS::ServiceCatalogAppRegistry::Application", "aws:servicecatalog/appregistryApplication:AppregistryApplication"},
		{"aws_servicecatalogappregistry_attribute_group", "servicecatalog:CreateAttributeGroup", "AWS::ServiceCatalogAppRegistry::AttributeGroup", "aws:servicecatalog/appregistryAttributeGroup:AppregistryAttributeGroup"},
		{"aws_servicecatalogappregistry_attribute_group_association", "servicecatalog:AssociateAttributeGroup", "AWS::ServiceCatalogAppRegistry::AttributeGroupAssociation", "aws:servicecatalog/appregistryAttributeGroupAssociation:AppregistryAttributeGroupAssociation"},
		{"aws_licensemanager_association", "license-manager:UpdateLicenseSpecificationsForResource", "", "aws:licensemanager/association:Association"},
		{"aws_licensemanager_grant", "license-manager:CreateGrant", "AWS::LicenseManager::Grant", "aws:licensemanager/licenseGrant:LicenseGrant"},
		{"aws_licensemanager_grant_accepter", "license-manager:AcceptGrant", "", "aws:licensemanager/licenseGrantAccepter:LicenseGrantAccepter"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// license-manager: prefix is hyphenated, unlike the licensemanager TF name.
	for _, tfType := range []string{"aws_licensemanager_association", "aws_licensemanager_grant", "aws_licensemanager_grant_accepter"} {
		for _, a := range Mappings[tfType].Create {
			if !strings.HasPrefix(a, "license-manager:") {
				t.Errorf("%s: %q missing license-manager: prefix", tfType, a)
			}
		}
	}
}

func TestRound66ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_amplify_backend_environment", "amplify:CreateBackendEnvironment", "", "aws:amplify/backendEnvironment:BackendEnvironment"},
		{"aws_amplify_domain_association", "amplify:CreateDomainAssociation", "AWS::Amplify::Domain", "aws:amplify/domainAssociation:DomainAssociation"},
		{"aws_amplify_webhook", "amplify:CreateWebHook", "", "aws:amplify/webhook:Webhook"},
		{"aws_appflow_flow", "appflow:CreateFlow", "AWS::AppFlow::Flow", "aws:appflow/flow:Flow"},
		{"aws_appflow_connector_profile", "appflow:CreateConnectorProfile", "AWS::AppFlow::ConnectorProfile", "aws:appflow/connectorProfile:ConnectorProfile"},
		{"aws_appintegrations_data_integration", "app-integrations:CreateDataIntegration", "AWS::AppIntegrations::DataIntegration", "aws:appintegrations/dataIntegration:DataIntegration"},
		{"aws_appintegrations_event_integration", "app-integrations:CreateEventIntegration", "AWS::AppIntegrations::EventIntegration", "aws:appconfig/eventIntegration:EventIntegration"},
		{"aws_comprehend_document_classifier", "comprehend:CreateDocumentClassifier", "", "aws:comprehend/documentClassifier:DocumentClassifier"},
		{"aws_comprehend_entity_recognizer", "comprehend:CreateEntityRecognizer", "", "aws:comprehend/entityRecognizer:EntityRecognizer"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// AppIntegrations prefix is hyphenated.
	for _, tfType := range []string{"aws_appintegrations_data_integration", "aws_appintegrations_event_integration"} {
		for _, a := range Mappings[tfType].Create {
			if !strings.HasPrefix(a, "app-integrations:") {
				t.Errorf("%s: %q missing app-integrations: prefix", tfType, a)
			}
		}
	}
}

func TestRound67ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_rekognition_collection", "rekognition:CreateCollection", "AWS::Rekognition::Collection", "aws:rekognition/collection:Collection"},
		{"aws_rekognition_project", "rekognition:CreateProject", "AWS::Rekognition::Project", "aws:rekognition/project:Project"},
		{"aws_rekognition_stream_processor", "rekognition:CreateStreamProcessor", "AWS::Rekognition::StreamProcessor", "aws:rekognition/streamProcessor:StreamProcessor"},
		{"aws_customerprofiles_domain", "profile:CreateDomain", "AWS::CustomerProfiles::Domain", "aws:customerprofiles/domain:Domain"},
		{"aws_customerprofiles_profile", "profile:CreateProfile", "", "aws:customerprofiles/profile:Profile"},
		{"aws_elastictranscoder_pipeline", "elastictranscoder:CreatePipeline", "", "aws:elastictranscoder/pipeline:Pipeline"},
		{"aws_elastictranscoder_preset", "elastictranscoder:CreatePreset", "", "aws:elastictranscoder/preset:Preset"},
		{"aws_cloud9_environment_ec2", "cloud9:CreateEnvironmentEC2", "AWS::Cloud9::EnvironmentEC2", "aws:cloud9/environmentEC2:EnvironmentEC2"},
		{"aws_cloud9_environment_membership", "cloud9:CreateEnvironmentMembership", "", "aws:cloud9/environmentMembership:EnvironmentMembership"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
}

func TestRound68ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_codeconnections_connection", "codeconnections:CreateConnection", "AWS::CodeConnections::Connection", "aws:codeconnections/connection:Connection"},
		{"aws_codeconnections_host", "codeconnections:CreateHost", "", "aws:codeconnections/host:Host"},
		{"aws_codestarconnections_host", "codestar-connections:CreateHost", "", "aws:codestarconnections/host:Host"},
		{"aws_codestarnotifications_notification_rule", "codestar-notifications:CreateNotificationRule", "AWS::CodeStarNotifications::NotificationRule", "aws:codestarnotifications/notificationRule:NotificationRule"},
		{"aws_codeartifact_domain_permissions_policy", "codeartifact:PutDomainPermissionsPolicy", "", "aws:codeartifact/domainPermissions:DomainPermissions"},
		{"aws_codeartifact_repository_permissions_policy", "codeartifact:PutRepositoryPermissionsPolicy", "", "aws:codeartifact/repositoryPermissionsPolicy:RepositoryPermissionsPolicy"},
		{"aws_keyspaces_keyspace", "cassandra:Create", "AWS::Cassandra::Keyspace", "aws:keyspaces/keyspace:Keyspace"},
		{"aws_keyspaces_table", "cassandra:Create", "AWS::Cassandra::Table", "aws:keyspaces/table:Table"},
		{"aws_dax_parameter_group", "dax:CreateParameterGroup", "AWS::DAX::ParameterGroup", "aws:dax/parameterGroup:ParameterGroup"},
		{"aws_dax_subnet_group", "dax:CreateSubnetGroup", "AWS::DAX::SubnetGroup", "aws:dax/subnetGroup:SubnetGroup"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Keyspaces uses the generic cassandra: verbs, never a named op.
	for _, tfType := range []string{"aws_keyspaces_keyspace", "aws_keyspaces_table"} {
		for _, set := range [][]string{Mappings[tfType].Create, Mappings[tfType].Read, Mappings[tfType].Update, Mappings[tfType].Delete} {
			for _, a := range set {
				if !strings.HasPrefix(a, "cassandra:") {
					t.Errorf("%s: %q missing cassandra: prefix", tfType, a)
				}
			}
		}
	}
}

func TestRound69ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_accessanalyzer_analyzer", "access-analyzer:CreateAnalyzer", "AWS::AccessAnalyzer::Analyzer", "aws:accessanalyzer/analyzer:Analyzer"},
		{"aws_accessanalyzer_archive_rule", "access-analyzer:CreateArchiveRule", "", "aws:accessanalyzer/archiveRule:ArchiveRule"},
		{"aws_athena_database", "athena:StartQueryExecution", "", "aws:athena/database:Database"},
		{"aws_swf_domain", "swf:RegisterDomain", "", "aws:swf/domain:Domain"},
		{"aws_batch_scheduling_policy", "batch:CreateSchedulingPolicy", "AWS::Batch::SchedulingPolicy", "aws:batch/schedulingPolicy:SchedulingPolicy"},
		{"aws_codedeploy_deployment_config", "codedeploy:CreateDeploymentConfig", "AWS::CodeDeploy::DeploymentConfig", "aws:codedeploy/deploymentConfig:DeploymentConfig"},
		{"aws_codepipeline_custom_action_type", "codepipeline:CreateCustomActionType", "AWS::CodePipeline::CustomActionType", "aws:codepipeline/customActionType:CustomActionType"},
		{"aws_codeguruprofiler_profiling_group", "codeguru-profiler:CreateProfilingGroup", "AWS::CodeGuruProfiler::ProfilingGroup", "aws:codeguruprofiler/profilingGroup:ProfilingGroup"},
		{"aws_codegurureviewer_repository_association", "codeguru-reviewer:AssociateRepository", "AWS::CodeGuruReviewer::RepositoryAssociation", "aws:codegurureviewer/repositoryAssociation:RepositoryAssociation"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// aws_athena_database needs both athena: and glue: permissions.
	{
		e := Mappings["aws_athena_database"]
		var hasAthena, hasGlue bool
		for _, a := range e.Create {
			if strings.HasPrefix(a, "athena:") {
				hasAthena = true
			}
			if strings.HasPrefix(a, "glue:") {
				hasGlue = true
			}
		}
		if !hasAthena || !hasGlue {
			t.Errorf("aws_athena_database: Create must span athena: and glue:, got %v", e.Create)
		}
	}
}

func TestRound70ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_cleanrooms_collaboration", "cleanrooms:CreateCollaboration", "AWS::CleanRooms::Collaboration", "aws:cleanrooms/collaboration:Collaboration"},
		{"aws_cleanrooms_configured_table", "cleanrooms:CreateConfiguredTable", "AWS::CleanRooms::ConfiguredTable", "aws:cleanrooms/configuredTable:ConfiguredTable"},
		{"aws_cleanrooms_membership", "cleanrooms:CreateMembership", "AWS::CleanRooms::Membership", "aws:cleanrooms/membership:Membership"},
		{"aws_m2_application", "m2:CreateApplication", "AWS::M2::Application", "aws:m2/application:Application"},
		{"aws_m2_environment", "m2:CreateEnvironment", "AWS::M2::Environment", "aws:m2/environment:Environment"},
		{"aws_m2_deployment", "m2:CreateDeployment", "", "aws:m2/deployment:Deployment"},
		{"aws_mq_configuration", "mq:CreateConfiguration", "AWS::AmazonMQ::Configuration", "aws:mq/configuration:Configuration"},
		{"aws_mskconnect_custom_plugin", "kafkaconnect:CreateCustomPlugin", "AWS::KafkaConnect::CustomPlugin", "aws:mskconnect/customPlugin:CustomPlugin"},
		{"aws_mskconnect_worker_configuration", "kafkaconnect:CreateWorkerConfiguration", "AWS::KafkaConnect::WorkerConfiguration", "aws:mskconnect/workerConfiguration:WorkerConfiguration"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// mq_configuration + mskconnect plugins/configs have no delete API.
	for _, tfType := range []string{"aws_mq_configuration", "aws_mskconnect_custom_plugin", "aws_mskconnect_worker_configuration"} {
		e := Mappings[tfType]
		_ = e
	}
	if len(Mappings["aws_mq_configuration"].Delete) != 0 {
		t.Errorf("aws_mq_configuration: expected empty Delete, got %v", Mappings["aws_mq_configuration"].Delete)
	}
}

func TestRound71ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_appautoscaling_target", "application-autoscaling:RegisterScalableTarget", "AWS::ApplicationAutoScaling::ScalableTarget", "aws:appautoscaling/target:Target"},
		{"aws_appautoscaling_policy", "application-autoscaling:PutScalingPolicy", "AWS::ApplicationAutoScaling::ScalingPolicy", "aws:appautoscaling/policy:Policy"},
		{"aws_appautoscaling_scheduled_action", "application-autoscaling:PutScheduledAction", "", "aws:appautoscaling/scheduledAction:ScheduledAction"},
		{"aws_autoscalingplans_scaling_plan", "autoscaling-plans:CreateScalingPlan", "AWS::AutoScalingPlans::ScalingPlan", "aws:autoscalingplans/scalingPlan:ScalingPlan"},
		{"aws_ami_copy", "ec2:CopyImage", "", "aws:ec2/amiCopy:AmiCopy"},
		{"aws_ami_from_instance", "ec2:CreateImage", "", "aws:ec2/amiFromInstance:AmiFromInstance"},
		{"aws_ami_launch_permission", "ec2:ModifyImageAttribute", "", "aws:ec2/amiLaunchPermission:AmiLaunchPermission"},
		{"aws_snapshot_create_volume_permission", "ec2:ModifySnapshotAttribute", "", "aws:ec2/snapshotCreateVolumePermission:SnapshotCreateVolumePermission"},
		{"aws_cloudfrontkeyvaluestore_key", "cloudfront-keyvaluestore:PutKey", "", "aws:cloudfront/keyvaluestoreKey:KeyvaluestoreKey"},
		{"aws_cloudfrontkeyvaluestore_keys_exclusive", "cloudfront-keyvaluestore:UpdateKeys", "", "aws:cloudfront/keyvaluestoreKeysExclusive:KeyvaluestoreKeysExclusive"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Application Auto Scaling prefix is hyphenated.
	for _, tfType := range []string{"aws_appautoscaling_target", "aws_appautoscaling_policy", "aws_appautoscaling_scheduled_action"} {
		for _, a := range Mappings[tfType].Create {
			if !strings.HasPrefix(a, "application-autoscaling:") {
				t.Errorf("%s: %q missing application-autoscaling: prefix", tfType, a)
			}
		}
	}
}

func TestRound72ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_elasticsearch_domain_policy", "es:UpdateElasticsearchDomainConfig", "", "aws:elasticsearch/domainPolicy:DomainPolicy"},
		{"aws_elasticsearch_domain_saml_options", "es:UpdateElasticsearchDomainConfig", "", "aws:elasticsearch/domainSamlOptions:DomainSamlOptions"},
		{"aws_elasticsearch_vpc_endpoint", "es:CreateVpcEndpoint", "", "aws:elasticsearch/vpcEndpoint:VpcEndpoint"},
		{"aws_cloudsearch_domain", "cloudsearch:CreateDomain", "", "aws:cloudsearch/domain:Domain"},
		{"aws_cloudsearch_domain_service_access_policy", "cloudsearch:UpdateServiceAccessPolicies", "", "aws:cloudsearch/domainServiceAccessPolicy:DomainServiceAccessPolicy"},
		{"aws_cloudtrail_event_data_store", "cloudtrail:CreateEventDataStore", "AWS::CloudTrail::EventDataStore", "aws:cloudtrail/eventDataStore:EventDataStore"},
		{"aws_cloudtrail_organization_delegated_admin_account", "cloudtrail:RegisterOrganizationDelegatedAdmin", "", "aws:cloudtrail/organizationDelegatedAdminAccount:OrganizationDelegatedAdminAccount"},
		{"aws_account_alternate_contact", "account:PutAlternateContact", "", "aws:account/alternativeContact:AlternativeContact"},
		{"aws_account_primary_contact", "account:PutContactInformation", "", "aws:account/primaryContact:PrimaryContact"},
		{"aws_account_region", "account:EnableRegion", "", "aws:account/region:Region"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The Elasticsearch policy/SAML sub-resources reconcile through the domain
	// config call for every C/U/D.
	for _, tfType := range []string{"aws_elasticsearch_domain_policy", "aws_elasticsearch_domain_saml_options"} {
		e := Mappings[tfType]
		for _, set := range [][]string{e.Create, e.Update, e.Delete} {
			if len(set) != 1 || set[0] != "es:UpdateElasticsearchDomainConfig" {
				t.Errorf("%s: expected [es:UpdateElasticsearchDomainConfig], got %v", tfType, set)
			}
		}
	}
}

func TestRound73ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_controltower_landing_zone", "controltower:CreateLandingZone", "AWS::ControlTower::LandingZone", "aws:controltower/landingZone:LandingZone"},
		{"aws_controltower_baseline", "controltower:EnableBaseline", "AWS::ControlTower::EnabledBaseline", "aws:controltower/baseline:Baseline"},
		{"aws_controltower_control", "controltower:EnableControl", "AWS::ControlTower::EnabledControl", "aws:controltower/controlTowerControl:ControlTowerControl"},
		{"aws_chimesdkvoice_global_settings", "chime:UpdateGlobalSettings", "", "aws:chime/sdkvoiceGlobalSettings:SdkvoiceGlobalSettings"},
		{"aws_chimesdkvoice_sip_media_application", "chime:CreateSipMediaApplication", "", "aws:chime/sdkvoiceSipMediaApplication:SdkvoiceSipMediaApplication"},
		{"aws_chimesdkvoice_sip_rule", "chime:CreateSipRule", "", "aws:chime/sdkvoiceSipRule:SdkvoiceSipRule"},
		{"aws_chimesdkvoice_voice_profile_domain", "chime:CreateVoiceProfileDomain", "", "aws:chime/sdkvoiceVoiceProfileDomain:SdkvoiceVoiceProfileDomain"},
		{"aws_config_configuration_recorder_status", "config:StartConfigurationRecorder", "", "aws:cfg/recorderStatus:RecorderStatus"},
		{"aws_applicationinsights_application", "applicationinsights:CreateApplication", "AWS::ApplicationInsights::Application", "aws:applicationinsights/application:Application"},
		{"aws_cloudcontrolapi_resource", "cloudformation:CreateResource", "", "aws:cloudcontrol/resource:Resource"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// chimesdkvoice_global_settings is a singleton with no delete API.
	if len(Mappings["aws_chimesdkvoice_global_settings"].Delete) != 0 {
		t.Errorf("aws_chimesdkvoice_global_settings: expected empty Delete, got %v", Mappings["aws_chimesdkvoice_global_settings"].Delete)
	}
}

func TestRound74ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_cloudfront_anycast_ip_list", "cloudfront:CreateAnycastIpList", "AWS::CloudFront::AnycastIpList", "aws:cloudfront/anycastIpList:AnycastIpList"},
		{"aws_cloudfront_connection_group", "cloudfront:CreateConnectionGroup", "AWS::CloudFront::ConnectionGroup", "aws:cloudfront/connectionGroup:ConnectionGroup"},
		{"aws_cloudfront_connection_function", "cloudfront:CreateConnectionFunction", "AWS::CloudFront::ConnectionFunction", "aws:cloudfront/connectionFunction:ConnectionFunction"},
		{"aws_cloudfront_distribution_tenant", "cloudfront:CreateDistributionTenant", "AWS::CloudFront::DistributionTenant", "aws:cloudfront/distributionTenant:DistributionTenant"},
		{"aws_cloudfront_multitenant_distribution", "cloudfront:CreateDistribution", "", "aws:cloudfront/multitenantDistribution:MultitenantDistribution"},
		{"aws_cloudfront_trust_store", "cloudfront:CreateTrustStore", "AWS::CloudFront::TrustStore", "aws:cloudfront/trustStore:TrustStore"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	for _, c := range cases {
		for _, set := range [][]string{Mappings[c.tfType].Create, Mappings[c.tfType].Read, Mappings[c.tfType].Update, Mappings[c.tfType].Delete} {
			for _, a := range set {
				if !strings.HasPrefix(a, "cloudfront:") {
					t.Errorf("%s: action %q missing cloudfront: prefix", c.tfType, a)
				}
			}
		}
	}
}

func TestRound75ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_cloudformation_stack_instances", "cloudformation:CreateStackInstances", "", "aws:cloudformation/stackInstances:StackInstances"},
		{"aws_cloudformation_stack_set_instance", "cloudformation:CreateStackInstances", "", "aws:cloudformation/stackSetInstance:StackSetInstance"},
		{"aws_cloudformation_type", "cloudformation:RegisterType", "", "aws:cloudformation/cloudFormationType:CloudFormationType"},
		{"aws_serverlessapplicationrepository_cloudformation_stack", "serverlessrepo:CreateCloudFormationChangeSet", "", "aws:serverlessrepository/cloudFormationStack:CloudFormationStack"},
		{"aws_s3tables_table_bucket_policy", "s3tables:PutTableBucketPolicy", "AWS::S3Tables::TableBucketPolicy", "aws:s3tables/tableBucketPolicy:TableBucketPolicy"},
		{"aws_s3tables_table_policy", "s3tables:PutTablePolicy", "AWS::S3Tables::TablePolicy", "aws:s3tables/tablePolicy:TablePolicy"},
		{"aws_s3tables_table_bucket_replication", "s3tables:PutTableBucketReplication", "", "aws:s3tables/tableBucketReplication:TableBucketReplication"},
		{"aws_s3tables_table_replication", "s3tables:PutTableReplication", "", "aws:s3tables/tableReplication:TableReplication"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The four s3tables policy/replication resources are all Put-for-write.
	for _, tfType := range []string{"aws_s3tables_table_bucket_policy", "aws_s3tables_table_policy", "aws_s3tables_table_bucket_replication", "aws_s3tables_table_replication"} {
		e := Mappings[tfType]
		if len(e.Create) != 1 || !contains(e.Update, e.Create[0]) {
			t.Errorf("%s: expected single Put* reused for Update, got C=%v U=%v", tfType, e.Create, e.Update)
		}
	}
}

func TestRound76ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_pinpointsmsvoicev2_configuration_set", "sms-voice:CreateConfigurationSet", "AWS::SMSVOICE::ConfigurationSet", "aws:pinpoint/smsvoicev2ConfigurationSet:Smsvoicev2ConfigurationSet"},
		{"aws_pinpointsmsvoicev2_event_destination", "sms-voice:CreateEventDestination", "", "aws:pinpoint/smsvoicev2EventDestination:Smsvoicev2EventDestination"},
		{"aws_pinpointsmsvoicev2_keyword", "sms-voice:PutKeyword", "", "aws:pinpoint/smsvoicev2Keyword:Smsvoicev2Keyword"},
		{"aws_pinpointsmsvoicev2_opt_out_list", "sms-voice:CreateOptOutList", "AWS::SMSVOICE::OptOutList", "aws:pinpoint/smsvoicev2OptOutList:Smsvoicev2OptOutList"},
		{"aws_pinpointsmsvoicev2_phone_number", "sms-voice:RequestPhoneNumber", "AWS::SMSVOICE::PhoneNumber", "aws:pinpoint/smsvoicev2PhoneNumber:Smsvoicev2PhoneNumber"},
		{"aws_pinpointsmsvoicev2_pool", "sms-voice:CreatePool", "AWS::SMSVOICE::Pool", "aws:pinpoint/smsvoicev2Pool:Smsvoicev2Pool"},
		{"aws_pinpointsmsvoicev2_resource_policy", "sms-voice:PutResourcePolicy", "AWS::SMSVOICE::ResourcePolicy", "aws:pinpoint/smsvoicev2ResourcePolicy:Smsvoicev2ResourcePolicy"},
		{"aws_pinpointsmsvoicev2_sender_id", "sms-voice:RequestSenderId", "AWS::SMSVOICE::SenderId", "aws:pinpoint/smsvoicev2SenderId:Smsvoicev2SenderId"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	for _, c := range cases {
		for _, a := range Mappings[c.tfType].Create {
			if !strings.HasPrefix(a, "sms-voice:") {
				t.Errorf("%s: %q missing sms-voice: prefix", c.tfType, a)
			}
		}
	}
}

func TestRound77ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_workspaces_connection_alias", "workspaces:CreateConnectionAlias", "AWS::WorkSpaces::ConnectionAlias", "aws:workspaces/connectionAlias:ConnectionAlias"},
		{"aws_workspaces_ip_group", "workspaces:CreateIpGroup", "", "aws:workspaces/ipGroup:IpGroup"},
		{"aws_workspaces_pool", "workspaces:CreateWorkspacesPool", "AWS::WorkSpaces::WorkspacesPool", "aws:workspaces/pool:Pool"},
		{"aws_vpc_route_server", "ec2:CreateRouteServer", "AWS::EC2::RouteServer", "aws:vpc/routeServer:RouteServer"},
		{"aws_vpc_route_server_endpoint", "ec2:CreateRouteServerEndpoint", "AWS::EC2::RouteServerEndpoint", "aws:vpc/routeServerEndpoint:RouteServerEndpoint"},
		{"aws_vpc_route_server_peer", "ec2:CreateRouteServerPeer", "AWS::EC2::RouteServerPeer", "aws:vpc/routeServerPeer:RouteServerPeer"},
		{"aws_vpc_route_server_propagation", "ec2:EnableRouteServerPropagation", "AWS::EC2::RouteServerPropagation", "aws:vpc/routeServerPropagation:RouteServerPropagation"},
		{"aws_vpc_route_server_vpc_association", "ec2:AssociateRouteServer", "", "aws:vpc/routeServerVpcAssociation:RouteServerVpcAssociation"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The four immutable route-server sub-resources carry no Update action.
	for _, tfType := range []string{"aws_vpc_route_server_endpoint", "aws_vpc_route_server_peer", "aws_vpc_route_server_propagation", "aws_vpc_route_server_vpc_association"} {
		if len(Mappings[tfType].Update) != 0 {
			t.Errorf("%s: expected empty Update, got %v", tfType, Mappings[tfType].Update)
		}
	}
}

func TestRound78ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_devopsguru_event_sources_config", "devops-guru:UpdateEventSourcesConfig", "", "aws:devopsguru/eventSourcesConfig:EventSourcesConfig"},
		{"aws_devopsguru_notification_channel", "devops-guru:AddNotificationChannel", "AWS::DevOpsGuru::NotificationChannel", "aws:devopsguru/notificationChannel:NotificationChannel"},
		{"aws_devopsguru_service_integration", "devops-guru:UpdateServiceIntegration", "", "aws:devopsguru/serviceIntegration:ServiceIntegration"},
		{"aws_datapipeline_pipeline", "datapipeline:CreatePipeline", "AWS::DataPipeline::Pipeline", "aws:datapipeline/pipeline:Pipeline"},
		{"aws_datapipeline_pipeline_definition", "datapipeline:PutPipelineDefinition", "", "aws:datapipeline/pipelineDefinition:PipelineDefinition"},
		{"aws_paymentcryptography_key", "payment-cryptography:CreateKey", "AWS::PaymentCryptography::Key", "aws:paymentcryptography/key:Key"},
		{"aws_paymentcryptography_key_alias", "payment-cryptography:CreateAlias", "AWS::PaymentCryptography::Alias", "aws:paymentcryptography/keyAlias:KeyAlias"},
		{"aws_timestreaminfluxdb_db_instance", "timestream-influxdb:CreateDbInstance", "AWS::Timestream::InfluxDBInstance", "aws:timestreaminfluxdb/dbInstance:DbInstance"},
		{"aws_timestreaminfluxdb_db_cluster", "timestream-influxdb:CreateDbCluster", "AWS::Timestream::InfluxDBCluster", "aws:timestreaminfluxdb/dbCluster:DbCluster"},
		{"aws_arczonalshift_zonal_autoshift_configuration", "arc-zonal-shift:UpdateZonalAutoshiftConfiguration", "AWS::ARCZonalShift::ZonalAutoshiftConfiguration", "aws:arczonalshift/zonalAutoshiftConfiguration:ZonalAutoshiftConfiguration"},
		{"aws_arczonalshift_autoshift_observer_notification_status", "arc-zonal-shift:UpdateAutoshiftObserverNotificationStatus", "AWS::ARCZonalShift::AutoshiftObserverNotificationStatus", "aws:arczonalshift/autoshiftObserverNotificationStatus:AutoshiftObserverNotificationStatus"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The four singletons reconcile with one Update* call for C/U/D.
	for tfType, act := range map[string]string{
		"aws_devopsguru_event_sources_config":                      "devops-guru:UpdateEventSourcesConfig",
		"aws_devopsguru_service_integration":                       "devops-guru:UpdateServiceIntegration",
		"aws_arczonalshift_zonal_autoshift_configuration":          "arc-zonal-shift:UpdateZonalAutoshiftConfiguration",
		"aws_arczonalshift_autoshift_observer_notification_status": "arc-zonal-shift:UpdateAutoshiftObserverNotificationStatus",
	} {
		e := Mappings[tfType]
		for _, set := range [][]string{e.Create, e.Update, e.Delete} {
			if len(set) != 1 || set[0] != act {
				t.Errorf("%s: expected [%s], got %v", tfType, act, set)
			}
		}
	}
}

func TestRound79ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_route53domains_domain", "route53domains:RegisterDomain", "", "aws:route53domains/domain:Domain"},
		{"aws_route53domains_registered_domain", "route53domains:UpdateDomainContact", "", "aws:route53domains/registeredDomain:RegisteredDomain"},
		{"aws_route53domains_delegation_signer_record", "route53domains:AssociateDelegationSignerToDomain", "", "aws:route53domains/delegationSignerRecord:DelegationSignerRecord"},
		{"aws_route53profiles_association", "route53profiles:AssociateProfile", "AWS::Route53Profiles::ProfileAssociation", "aws:route53/profilesAssociation:ProfilesAssociation"},
		{"aws_route53profiles_resource_association", "route53profiles:AssociateResourceToProfile", "AWS::Route53Profiles::ProfileResourceAssociation", "aws:route53/profilesResourceAssociation:ProfilesResourceAssociation"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// registered_domain manages an existing domain -- no delete API.
	if len(Mappings["aws_route53domains_registered_domain"].Delete) != 0 {
		t.Errorf("aws_route53domains_registered_domain: expected empty Delete, got %v", Mappings["aws_route53domains_registered_domain"].Delete)
	}
}

func TestRound80ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_cloudwatch_alarm_mute_rule", "cloudwatch:PutAlarmMuteRule", "", "aws:cloudwatch/alarmMuteRule:AlarmMuteRule"},
		{"aws_cloudwatch_contributor_insight_rule", "cloudwatch:PutInsightRule", "AWS::CloudWatch::InsightRule", "aws:cloudwatch/contributorInsightRule:ContributorInsightRule"},
		{"aws_cloudwatch_contributor_managed_insight_rule", "cloudwatch:PutManagedInsightRules", "", "aws:cloudwatch/contributorManagedInsightRule:ContributorManagedInsightRule"},
		{"aws_rum_metrics_destination", "rum:PutRumMetricsDestination", "", "aws:rum/metricsDestination:MetricsDestination"},
		{"aws_internetmonitor_monitor", "internetmonitor:CreateMonitor", "AWS::InternetMonitor::Monitor", "aws:cloudwatch/internetMonitor:InternetMonitor"},
		{"aws_networkflowmonitor_monitor", "networkflowmonitor:CreateMonitor", "AWS::NetworkFlowMonitor::Monitor", "aws:networkflowmonitor/monitor:Monitor"},
		{"aws_networkflowmonitor_scope", "networkflowmonitor:CreateScope", "", "aws:networkflowmonitor/scope:Scope"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// alarm_mute_rule + rum_metrics_destination are Put-for-write singletons.
	for _, tfType := range []string{"aws_cloudwatch_alarm_mute_rule", "aws_rum_metrics_destination"} {
		e := Mappings[tfType]
		if e.Create[0] != e.Update[0] {
			t.Errorf("%s: expected Create == Update, got %v / %v", tfType, e.Create, e.Update)
		}
	}
}

func TestRound81ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_s3vectors_vector_bucket", "s3vectors:CreateVectorBucket", "AWS::S3Vectors::VectorBucket", "aws:s3/vectorsVectorBucket:VectorsVectorBucket"},
		{"aws_s3vectors_index", "s3vectors:CreateIndex", "AWS::S3Vectors::Index", "aws:s3/vectorsIndex:VectorsIndex"},
		{"aws_s3vectors_vector_bucket_policy", "s3vectors:PutVectorBucketPolicy", "AWS::S3Vectors::VectorBucketPolicy", "aws:s3/vectorsVectorBucketPolicy:VectorsVectorBucketPolicy"},
		{"aws_s3_directory_bucket", "s3express:CreateBucket", "AWS::S3Express::DirectoryBucket", "aws:s3/directoryBucket:DirectoryBucket"},
		{"aws_s3_bucket_object", "s3:PutObject", "", ""},
		{"aws_s3outposts_endpoint", "s3-outposts:CreateEndpoint", "AWS::S3Outposts::Endpoint", "aws:s3outposts/endpoint:Endpoint"},
		{"aws_dynamodb_table_export", "dynamodb:ExportTableToPointInTime", "", "aws:dynamodb/tableExport:TableExport"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// dynamodb_table_export is start-only.
	{
		e := Mappings["aws_dynamodb_table_export"]
		if len(e.Update) != 0 || len(e.Delete) != 0 {
			t.Errorf("aws_dynamodb_table_export: expected empty Update/Delete, got %v / %v", e.Update, e.Delete)
		}
	}
}

func TestRound82ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_ecr_account_setting", "ecr:PutAccountSetting", "", "aws:ecr/accountSetting:AccountSetting"},
		{"aws_ecr_pull_time_update_exclusion", "ecr:RegisterPullTimeUpdateExclusion", "", "aws:ecr/pullTimeUpdateExclusion:PullTimeUpdateExclusion"},
		{"aws_ecr_repository_creation_template", "ecr:CreateRepositoryCreationTemplate", "AWS::ECR::RepositoryCreationTemplate", "aws:ecr/repositoryCreationTemplate:RepositoryCreationTemplate"},
		{"aws_synthetics_group", "synthetics:CreateGroup", "AWS::Synthetics::Group", "aws:synthetics/group:Group"},
		{"aws_synthetics_group_association", "synthetics:AssociateResource", "", "aws:synthetics/groupAssociation:GroupAssociation"},
		{"aws_scheduler_schedule_group", "scheduler:CreateScheduleGroup", "AWS::Scheduler::ScheduleGroup", "aws:scheduler/scheduleGroup:ScheduleGroup"},
		{"aws_ecs_tag", "ecs:TagResource", "", "aws:ecs/tag:Tag"},
		{"aws_dynamodb_tag", "dynamodb:TagResource", "", "aws:dynamodb/tag:Tag"},
		{"aws_secretsmanager_tag", "secretsmanager:TagResource", "", "aws:secretsmanager/tag:Tag"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The three tag helpers reconcile with Tag/Untag pairs.
	for _, tfType := range []string{"aws_ecs_tag", "aws_dynamodb_tag", "aws_secretsmanager_tag"} {
		e := Mappings[tfType]
		if !contains(e.Delete, e.Create[0][:len(e.Create[0])-len("TagResource")]+"UntagResource") {
			t.Errorf("%s: Delete should be the Untag* counterpart, got %v", tfType, e.Delete)
		}
	}
}

func TestRound83ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_mailmanager_archive", "ses:CreateArchive", "AWS::SES::MailManagerArchive", ""},
		{"aws_mailmanager_ingress_point", "ses:CreateIngressPoint", "AWS::SES::MailManagerIngressPoint", "aws:mailmanager/ingressPoint:IngressPoint"},
		{"aws_mailmanager_relay", "ses:CreateRelay", "AWS::SES::MailManagerRelay", "aws:mailmanager/relay:Relay"},
		{"aws_mailmanager_rule_set", "ses:CreateRuleSet", "AWS::SES::MailManagerRuleSet", "aws:mailmanager/ruleSet:RuleSet"},
		{"aws_mailmanager_traffic_policy", "ses:CreateTrafficPolicy", "AWS::SES::MailManagerTrafficPolicy", "aws:mailmanager/trafficPolicy:TrafficPolicy"},
		{"aws_kinesisanalyticsv2_application", "kinesisanalytics:CreateApplication", "AWS::KinesisAnalyticsV2::Application", "aws:kinesisanalyticsv2/application:Application"},
		{"aws_kinesisanalyticsv2_application_snapshot", "kinesisanalytics:CreateApplicationSnapshot", "", "aws:kinesisanalyticsv2/applicationSnapshot:ApplicationSnapshot"},
		{"aws_memorydb_multi_region_cluster", "memorydb:CreateMultiRegionCluster", "AWS::MemoryDB::MultiRegionCluster", "aws:memorydb/multiRegionCluster:MultiRegionCluster"},
		{"aws_memorydb_snapshot", "memorydb:CreateSnapshot", "", "aws:memorydb/snapshot:Snapshot"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Mail Manager resources all carry the ses: prefix (not a "mailmanager:" prefix).
	for _, tfType := range []string{"aws_mailmanager_archive", "aws_mailmanager_relay", "aws_mailmanager_rule_set"} {
		for _, a := range Mappings[tfType].Create {
			if !strings.HasPrefix(a, "ses:") {
				t.Errorf("%s: %q missing ses: prefix", tfType, a)
			}
		}
	}
}

func TestRound84ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_appfabric_app_authorization", "appfabric:CreateAppAuthorization", "", "aws:appfabric/appAuthorization:AppAuthorization"},
		{"aws_appfabric_app_authorization_connection", "appfabric:ConnectAppAuthorization", "", "aws:appfabric/appAuthorizationConnection:AppAuthorizationConnection"},
		{"aws_appfabric_app_bundle", "appfabric:CreateAppBundle", "", "aws:appfabric/appBundle:AppBundle"},
		{"aws_appfabric_ingestion", "appfabric:CreateIngestion", "", "aws:appfabric/ingestion:Ingestion"},
		{"aws_appfabric_ingestion_destination", "appfabric:UpdateIngestionDestination", "", "aws:appfabric/ingestionDestination:IngestionDestination"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) && !contains(entry.Update, c.wantAction) {
				t.Errorf("%q: missing %q, got C=%v U=%v", c.tfType, c.wantAction, entry.Create, entry.Update)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Every AppFabric action carries the appfabric: prefix.
	for _, tfType := range []string{"aws_appfabric_app_authorization", "aws_appfabric_ingestion_destination"} {
		e := Mappings[tfType]
		for _, set := range [][]string{e.Create, e.Read, e.Update, e.Delete} {
			for _, a := range set {
				if !strings.HasPrefix(a, "appfabric:") {
					t.Errorf("%s: %q missing appfabric: prefix", tfType, a)
				}
			}
		}
	}
}

func TestRound85ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_dsql_cluster", "dsql:CreateCluster", "AWS::DSQL::Cluster", "aws:dsql/cluster:Cluster"},
		{"aws_dsql_cluster_peering", "dsql:UpdateCluster", "", "aws:dsql/clusterPeering:ClusterPeering"},
		{"aws_dsql_cluster_policy", "dsql:PutClusterPolicy", "", "aws:dsql/clusterPolicy:ClusterPolicy"},
		{"aws_emrcontainers_job_template", "emr-containers:CreateJobTemplate", "", "aws:emrcontainers/jobTemplate:JobTemplate"},
		{"aws_emrcontainers_virtual_cluster", "emr-containers:CreateVirtualCluster", "AWS::EMRContainers::VirtualCluster", "aws:emrcontainers/virtualCluster:VirtualCluster"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// EMR on EKS uses the hyphenated "emr-containers:" prefix, not "emr:".
	for _, a := range Mappings["aws_emrcontainers_virtual_cluster"].Create {
		if !strings.HasPrefix(a, "emr-containers:") {
			t.Errorf("aws_emrcontainers_virtual_cluster: %q missing emr-containers: prefix", a)
		}
	}
}

func TestRound86ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_bcmdataexports_export", "bcm-data-exports:CreateExport", "AWS::BCMDataExports::Export", "aws:bcmdata/export:Export"},
		{"aws_billing_view", "billing:CreateBillingView", "AWS::Billing::BillingView", "aws:billing/view:View"},
		{"aws_invoicing_invoice_unit", "invoicing:CreateInvoiceUnit", "AWS::Invoicing::InvoiceUnit", "aws:invoicing/invoiceUnit:InvoiceUnit"},
		{"aws_savingsplans_savings_plan", "savingsplans:CreateSavingsPlan", "AWS::SavingsPlans::SavingsPlan", "aws:savingsplans/savingsPlan:SavingsPlan"},
		{"aws_computeoptimizer_enrollment_status", "compute-optimizer:UpdateEnrollmentStatus", "", "aws:computeoptimizer/enrollmentStatus:EnrollmentStatus"},
		{"aws_computeoptimizer_recommendation_preferences", "compute-optimizer:PutRecommendationPreferences", "", "aws:computeoptimizer/recommendationPreferences:RecommendationPreferences"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Savings Plans has no direct update API -- Update holds only tag actions.
	for _, a := range Mappings["aws_savingsplans_savings_plan"].Update {
		if a != "savingsplans:TagResource" && a != "savingsplans:UntagResource" {
			t.Errorf("aws_savingsplans_savings_plan: unexpected Update action %q", a)
		}
	}
}

func TestRound87ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_costoptimizationhub_enrollment_status", "cost-optimization-hub:UpdateEnrollmentStatus", "", "aws:costoptimizationhub/enrollmentStatus:EnrollmentStatus"},
		{"aws_costoptimizationhub_preferences", "cost-optimization-hub:UpdatePreferences", "", "aws:costoptimizationhub/preferences:Preferences"},
		{"aws_kms_custom_key_store", "kms:CreateCustomKeyStore", "", "aws:kms/customKeyStore:CustomKeyStore"},
		{"aws_kms_ciphertext", "kms:Encrypt", "", "aws:kms/ciphertext:Ciphertext"},
		{"aws_chatbot_teams_channel_configuration", "chatbot:CreateMicrosoftTeamsChannelConfiguration", "AWS::Chatbot::MicrosoftTeamsChannelConfiguration", "aws:chatbot/teamsChannelConfiguration:TeamsChannelConfiguration"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// aws_kms_ciphertext is data-ish: only Create (kms:Encrypt) is populated.
	e := Mappings["aws_kms_ciphertext"]
	if len(e.Read) != 0 || len(e.Update) != 0 || len(e.Delete) != 0 {
		t.Errorf("aws_kms_ciphertext: expected only Create populated, got %+v", e)
	}
}

func TestRound88ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_neptunegraph_graph", "neptune-graph:CreateGraph", "AWS::NeptuneGraph::Graph", "aws:neptunegraph/graph:Graph"},
		{"aws_neptunegraph_private_graph_endpoint", "neptune-graph:CreatePrivateGraphEndpoint", "AWS::NeptuneGraph::PrivateGraphEndpoint", "aws:neptunegraph/privateGraphEndpoint:PrivateGraphEndpoint"},
		{"aws_drs_replication_configuration_template", "drs:CreateReplicationConfigurationTemplate", "", "aws:drs/replicationConfigurationTemplate:ReplicationConfigurationTemplate"},
		{"aws_fis_target_account_configuration", "fis:CreateTargetAccountConfiguration", "AWS::FIS::TargetAccountConfiguration", "aws:fis/targetAccountConfiguration:TargetAccountConfiguration"},
		{"aws_notificationscontacts_email_contact", "notifications-contacts:CreateEmailContact", "AWS::NotificationsContacts::EmailContact", "aws:notifications/contactsEmailContact:ContactsEmailContact"},
		{"aws_outposts_capacity_task", "outposts:StartCapacityTask", "", "aws:outposts/capacityTask:CapacityTask"},
		{"aws_timestreamquery_scheduled_query", "timestream:CreateScheduledQuery", "AWS::Timestream::ScheduledQuery", "aws:timestreamquery/scheduledQuery:ScheduledQuery"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// timestreamquery scheduled query rides the shared "timestream:" prefix.
	for _, a := range Mappings["aws_timestreamquery_scheduled_query"].Create {
		if !strings.HasPrefix(a, "timestream:") {
			t.Errorf("aws_timestreamquery_scheduled_query: %q missing timestream: prefix", a)
		}
	}
	// Neptune Analytics uses the hyphenated "neptune-graph:" prefix.
	for _, a := range Mappings["aws_neptunegraph_graph"].Create {
		if !strings.HasPrefix(a, "neptune-graph:") {
			t.Errorf("aws_neptunegraph_graph: %q missing neptune-graph: prefix", a)
		}
	}
}

func TestRound89ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_s3files_file_system", "s3files:CreateFileSystem", "AWS::S3Files::FileSystem", "aws:s3/filesFileSystem:FilesFileSystem"},
		{"aws_s3files_access_point", "s3files:CreateAccessPoint", "AWS::S3Files::AccessPoint", "aws:s3/filesAccessPoint:FilesAccessPoint"},
		{"aws_s3files_mount_target", "s3files:CreateMountTarget", "AWS::S3Files::MountTarget", "aws:s3/filesMountTarget:FilesMountTarget"},
		{"aws_s3files_file_system_policy", "s3files:PutFileSystemPolicy", "AWS::S3Files::FileSystemPolicy", "aws:s3/filesFileSystemPolicy:FilesFileSystemPolicy"},
		{"aws_s3files_synchronization_configuration", "s3files:PutSynchronizationConfiguration", "", "aws:s3/filesSynchronizationConfiguration:FilesSynchronizationConfiguration"},
		{"aws_s3_bucket_abac", "s3:PutBucketAbac", "", "aws:s3/bucketAbac:BucketAbac"},
		{"aws_s3_bucket_metadata_configuration", "s3:CreateBucketMetadataTableConfiguration", "", "aws:s3/bucketMetadataConfiguration:BucketMetadataConfiguration"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// S3 Files has its own "s3files:" IAM prefix, distinct from "s3:".
	for _, a := range Mappings["aws_s3files_file_system"].Create {
		if !strings.HasPrefix(a, "s3files:") {
			t.Errorf("aws_s3files_file_system: %q missing s3files: prefix", a)
		}
	}
	// No delete API for the sync configuration.
	if len(Mappings["aws_s3files_synchronization_configuration"].Delete) != 0 {
		t.Errorf("aws_s3files_synchronization_configuration: expected empty Delete, got %v", Mappings["aws_s3files_synchronization_configuration"].Delete)
	}
}

func TestRound90ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_ecs_daemon", "ecs:CreateDaemon", "AWS::ECS::Daemon", "aws:ecs/daemon:Daemon"},
		{"aws_ecs_daemon_task_definition", "ecs:RegisterDaemonTaskDefinition", "AWS::ECS::DaemonTaskDefinition", "aws:ecs/daemonTaskDefinition:DaemonTaskDefinition"},
		{"aws_ecs_express_gateway_service", "ecs:CreateExpressGatewayService", "AWS::ECS::ExpressGatewayService", "aws:ecs/expressGatewayService:ExpressGatewayService"},
		{"aws_eks_capability", "eks:CreateCapability", "AWS::EKS::Capability", "aws:eks/capability:Capability"},
		{"aws_vpc_encryption_control", "ec2:CreateVpcEncryptionControl", "AWS::EC2::VPCEncryptionControl", "aws:ec2/vpcEncryptionControl:VpcEncryptionControl"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Daemon task definitions are immutable — an update re-registers a revision.
	if !contains(Mappings["aws_ecs_daemon_task_definition"].Update, "ecs:RegisterDaemonTaskDefinition") {
		t.Errorf("aws_ecs_daemon_task_definition: Update should re-register, got %v", Mappings["aws_ecs_daemon_task_definition"].Update)
	}
	// VPC encryption control tags through ec2:CreateTags/DeleteTags, not TagResource.
	if !contains(Mappings["aws_vpc_encryption_control"].Update, "ec2:DeleteTags") {
		t.Errorf("aws_vpc_encryption_control: Update missing ec2:DeleteTags, got %v", Mappings["aws_vpc_encryption_control"].Update)
	}
}

func TestRound91ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_bedrockagent_agent_collaborator", "bedrock:AssociateAgentCollaborator", "", "aws:bedrock/agentAgentCollaborator:AgentAgentCollaborator"},
		{"aws_bedrockagent_agent_knowledge_base_association", "bedrock:AssociateAgentKnowledgeBase", "", "aws:bedrock/agentAgentKnowledgeBaseAssociation:AgentAgentKnowledgeBaseAssociation"},
		{"aws_cloudwatch_log_s3_table_integration_source", "logs:AssociateSourceToS3TableIntegration", "", "aws:cloudwatch/logS3TableIntegrationSource:LogS3TableIntegrationSource"},
		{"aws_cloudwatch_otel_enrichment", "cloudwatch:StartOTelEnrichment", "AWS::CloudWatch::OTelEnrichment", "aws:cloudwatch/otelEnrichment:OtelEnrichment"},
		{"aws_redshift_namespace_registration", "redshift:RegisterNamespace", "", "aws:redshift/namespaceRegistration:NamespaceRegistration"},
		{"aws_arcregionswitch_plan", "arc-region-switch:CreatePlan", "AWS::ARCRegionSwitch::Plan", "aws:arcregionswitch/plan:Plan"},
		{"aws_chimesdkmediapipelines_media_insights_pipeline_configuration", "chime:CreateMediaInsightsPipelineConfiguration", "", "aws:chimesdkmediapipelines/mediaInsightsPipelineConfiguration:MediaInsightsPipelineConfiguration"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Bedrock Agent associations use the Associate/Disassociate lifecycle.
	if !contains(Mappings["aws_bedrockagent_agent_collaborator"].Delete, "bedrock:DisassociateAgentCollaborator") {
		t.Errorf("aws_bedrockagent_agent_collaborator: Delete should disassociate, got %v", Mappings["aws_bedrockagent_agent_collaborator"].Delete)
	}
	// Redshift namespace registration has no read/update API.
	e := Mappings["aws_redshift_namespace_registration"]
	if len(e.Read) != 0 || len(e.Update) != 0 {
		t.Errorf("aws_redshift_namespace_registration: expected only Create/Delete populated, got %+v", e)
	}
	// ARC Region Switch uses the hyphenated "arc-region-switch:" prefix.
	for _, a := range Mappings["aws_arcregionswitch_plan"].Create {
		if !strings.HasPrefix(a, "arc-region-switch:") {
			t.Errorf("aws_arcregionswitch_plan: %q missing arc-region-switch: prefix", a)
		}
	}
}

func TestRound92ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_gamelift_alias", "gamelift:CreateAlias", "AWS::GameLift::Alias", "aws:gamelift/alias:Alias"},
		{"aws_gamelift_build", "gamelift:CreateBuild", "AWS::GameLift::Build", "aws:gamelift/build:Build"},
		{"aws_gamelift_fleet", "gamelift:CreateFleet", "AWS::GameLift::Fleet", "aws:gamelift/fleet:Fleet"},
		{"aws_gamelift_game_server_group", "gamelift:CreateGameServerGroup", "AWS::GameLift::GameServerGroup", "aws:gamelift/gameServerGroup:GameServerGroup"},
		{"aws_gamelift_game_session_queue", "gamelift:CreateGameSessionQueue", "AWS::GameLift::GameSessionQueue", "aws:gamelift/gameSessionQueue:GameSessionQueue"},
		{"aws_gamelift_script", "gamelift:CreateScript", "AWS::GameLift::Script", "aws:gamelift/script:Script"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The game server group provisions an EC2 Auto Scaling group.
	if !contains(Mappings["aws_gamelift_game_server_group"].Create, "autoscaling:CreateAutoScalingGroup") {
		t.Errorf("aws_gamelift_game_server_group: Create missing autoscaling:CreateAutoScalingGroup, got %v", Mappings["aws_gamelift_game_server_group"].Create)
	}
}

func TestRound93ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_kendra_index", "kendra:CreateIndex", "AWS::Kendra::Index", "aws:kendra/index:Index"},
		{"aws_kendra_data_source", "kendra:CreateDataSource", "AWS::Kendra::DataSource", "aws:kendra/dataSource:DataSource"},
		{"aws_kendra_faq", "kendra:CreateFaq", "AWS::Kendra::Faq", "aws:kendra/faq:Faq"},
		{"aws_kendra_experience", "kendra:CreateExperience", "", "aws:kendra/experience:Experience"},
		{"aws_kendra_thesaurus", "kendra:CreateThesaurus", "AWS::Kendra::Thesaurus", "aws:kendra/thesaurus:Thesaurus"},
		{"aws_kendra_query_suggestions_block_list", "kendra:CreateQuerySuggestionsBlockList", "AWS::Kendra::QuerySuggestionsBlockList", "aws:kendra/querySuggestionsBlockList:QuerySuggestionsBlockList"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Every Kendra resource passes a service role.
	if !contains(Mappings["aws_kendra_index"].Create, "iam:PassRole") {
		t.Errorf("aws_kendra_index: Create missing iam:PassRole, got %v", Mappings["aws_kendra_index"].Create)
	}
	// FAQs are immutable — Update holds only tag actions.
	for _, a := range Mappings["aws_kendra_faq"].Update {
		if a != "kendra:TagResource" && a != "kendra:UntagResource" {
			t.Errorf("aws_kendra_faq: unexpected Update action %q", a)
		}
	}
}

func TestRound94ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_workmail_organization", "workmail:CreateOrganization", "", "aws:workmail/organization:Organization"},
		{"aws_workmail_user", "workmail:CreateUser", "", "aws:workmail/user:User"},
		{"aws_workmail_group", "workmail:CreateGroup", "", "aws:workmail/group:Group"},
		{"aws_workmail_domain", "workmail:RegisterMailDomain", "", "aws:workmail/domain:Domain"},
		{"aws_workmail_default_domain", "workmail:UpdateDefaultMailDomain", "", "aws:workmail/defaultDomain:DefaultDomain"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Users are enabled in WorkMail via RegisterToWorkMail on create.
	if !contains(Mappings["aws_workmail_user"].Create, "workmail:RegisterToWorkMail") {
		t.Errorf("aws_workmail_user: Create missing workmail:RegisterToWorkMail, got %v", Mappings["aws_workmail_user"].Create)
	}
	// No CloudFormation type for any WorkMail resource.
	for k, v := range cfnTypeToTerraform {
		if strings.HasPrefix(v, "aws_workmail_") {
			t.Errorf("unexpected CFN mapping %q -> %q", k, v)
		}
	}
}

func TestRound95ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_devicefarm_project", "devicefarm:CreateProject", "", "aws:devicefarm/project:Project"},
		{"aws_devicefarm_device_pool", "devicefarm:CreateDevicePool", "", "aws:devicefarm/devicePool:DevicePool"},
		{"aws_devicefarm_instance_profile", "devicefarm:CreateInstanceProfile", "", "aws:devicefarm/instanceProfile:InstanceProfile"},
		{"aws_devicefarm_network_profile", "devicefarm:CreateNetworkProfile", "", "aws:devicefarm/networkProfile:NetworkProfile"},
		{"aws_devicefarm_test_grid_project", "devicefarm:CreateTestGridProject", "", "aws:devicefarm/testGridProject:TestGridProject"},
		{"aws_devicefarm_upload", "devicefarm:CreateUpload", "", "aws:devicefarm/upload:Upload"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The upload is the only Device Farm resource without tag actions.
	if len(Mappings["aws_devicefarm_upload"].Read) != 1 {
		t.Errorf("aws_devicefarm_upload: expected only devicefarm:GetUpload in Read, got %v", Mappings["aws_devicefarm_upload"].Read)
	}
}

func TestRound96ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_lex_bot", "lex:PutBot", "", "aws:lex/bot:Bot"},
		{"aws_lex_bot_alias", "lex:PutBotAlias", "", "aws:lex/botAlias:BotAlias"},
		{"aws_lex_intent", "lex:PutIntent", "", "aws:lex/intent:Intent"},
		{"aws_lex_slot_type", "lex:PutSlotType", "", "aws:lex/slotType:SlotType"},
		{"aws_lexv2models_bot", "lex:CreateBot", "AWS::Lex::Bot", "aws:lex/v2modelsBot:V2modelsBot"},
		{"aws_lexv2models_bot_locale", "lex:CreateBotLocale", "", "aws:lex/v2modelsBotLocale:V2modelsBotLocale"},
		{"aws_lexv2models_bot_version", "lex:CreateBotVersion", "AWS::Lex::BotVersion", "aws:lex/v2modelsBotVersion:V2modelsBotVersion"},
		{"aws_lexv2models_intent", "lex:CreateIntent", "", "aws:lex/v2modelsIntent:V2modelsIntent"},
		{"aws_lexv2models_slot", "lex:CreateSlot", "", "aws:lex/v2modelsSlot:V2modelsSlot"},
		{"aws_lexv2models_slot_type", "lex:CreateSlotType", "", "aws:lex/v2modelsSlotType:V2modelsSlotType"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Both the V1 and V2 Lex resources share the single "lex:" IAM prefix.
	for _, tf := range []string{"aws_lex_bot", "aws_lexv2models_bot"} {
		for _, a := range Mappings[tf].Create {
			if !strings.HasPrefix(a, "lex:") && a != "iam:PassRole" {
				t.Errorf("%s: unexpected Create action %q", tf, a)
			}
		}
	}
	// Bot versions are immutable snapshots.
	if len(Mappings["aws_lexv2models_bot_version"].Update) != 0 {
		t.Errorf("aws_lexv2models_bot_version: expected empty Update, got %v", Mappings["aws_lexv2models_bot_version"].Update)
	}
}

func TestRound97ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_finspace_kx_environment", "finspace:CreateKxEnvironment", "", "aws:finspace/kxEnvironment:KxEnvironment"},
		{"aws_finspace_kx_cluster", "finspace:CreateKxCluster", "", "aws:finspace/kxCluster:KxCluster"},
		{"aws_finspace_kx_database", "finspace:CreateKxDatabase", "", "aws:finspace/kxDatabase:KxDatabase"},
		{"aws_finspace_kx_dataview", "finspace:CreateKxDataview", "", "aws:finspace/kxDataview:KxDataview"},
		{"aws_finspace_kx_scaling_group", "finspace:CreateKxScalingGroup", "", "aws:finspace/kxScalingGroup:KxScalingGroup"},
		{"aws_finspace_kx_user", "finspace:CreateKxUser", "", "aws:finspace/kxUser:KxUser"},
		{"aws_finspace_kx_volume", "finspace:CreateKxVolume", "", "aws:finspace/kxVolume:KxVolume"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The kdb user passes its assumed IAM role.
	if !contains(Mappings["aws_finspace_kx_user"].Create, "iam:PassRole") {
		t.Errorf("aws_finspace_kx_user: Create missing iam:PassRole, got %v", Mappings["aws_finspace_kx_user"].Create)
	}
	// No CloudFormation type for any FinSpace kx resource.
	for k, v := range cfnTypeToTerraform {
		if strings.HasPrefix(v, "aws_finspace_kx_") {
			t.Errorf("unexpected CFN mapping %q -> %q", k, v)
		}
	}
}

func TestRound98ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_qldb_ledger", "qldb:CreateLedger", "AWS::QLDB::Ledger", "aws:qldb/ledger:Ledger"},
		{"aws_qldb_stream", "qldb:StreamJournalToKinesis", "AWS::QLDB::Stream", "aws:qldb/stream:Stream"},
		{"aws_cloudhsm_v2_cluster", "cloudhsm:CreateCluster", "", "aws:cloudhsmv2/cluster:Cluster"},
		{"aws_cloudhsm_v2_hsm", "cloudhsm:CreateHsm", "", "aws:cloudhsmv2/hsm:Hsm"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The QLDB journal stream is Start/Cancel only -- no Update API beyond tags.
	for _, a := range Mappings["aws_qldb_stream"].Update {
		if a != "qldb:TagResource" && a != "qldb:UntagResource" {
			t.Errorf("aws_qldb_stream: unexpected Update action %q", a)
		}
	}
	// CloudHSM v2 uses the shared "cloudhsm:" IAM prefix, not "cloudhsmv2:".
	for _, a := range Mappings["aws_cloudhsm_v2_cluster"].Create {
		if !strings.HasPrefix(a, "cloudhsm:") {
			t.Errorf("aws_cloudhsm_v2_cluster: %q missing cloudhsm: prefix", a)
		}
	}
}

func TestRound99ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_odb_network", "odb:CreateOdbNetwork", "AWS::ODB::OdbNetwork", "aws:odb/network:Network"},
		{"aws_odb_cloud_vm_cluster", "odb:CreateCloudVmCluster", "AWS::ODB::CloudVmCluster", "aws:odb/cloudVmCluster:CloudVmCluster"},
		{"aws_odb_cloud_exadata_infrastructure", "odb:CreateCloudExadataInfrastructure", "AWS::ODB::CloudExadataInfrastructure", "aws:odb/cloudExadataInfrastructure:CloudExadataInfrastructure"},
		{"aws_odb_cloud_autonomous_vm_cluster", "odb:CreateCloudAutonomousVmCluster", "AWS::ODB::CloudAutonomousVmCluster", "aws:odb/cloudAutonomousVmCluster:CloudAutonomousVmCluster"},
		{"aws_odb_network_peering_connection", "odb:CreateOdbPeeringConnection", "AWS::ODB::OdbPeeringConnection", "aws:odb/networkPeeringConnection:NetworkPeeringConnection"},
		{"aws_odb_iam_role_association", "odb:AssociateIamRoleToResource", "", "aws:odb/iamRoleAssociation:IamRoleAssociation"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// VM clusters have no update API -- Update holds only tag actions.
	for _, tf := range []string{"aws_odb_cloud_vm_cluster", "aws_odb_cloud_autonomous_vm_cluster"} {
		for _, a := range Mappings[tf].Update {
			if a != "odb:TagResource" && a != "odb:UntagResource" {
				t.Errorf("%s: unexpected Update action %q", tf, a)
			}
		}
	}
	// The IAM-role association uses the Associate/Disassociate lifecycle.
	if !contains(Mappings["aws_odb_iam_role_association"].Delete, "odb:DisassociateIamRoleFromResource") {
		t.Errorf("aws_odb_iam_role_association: Delete should disassociate, got %v", Mappings["aws_odb_iam_role_association"].Delete)
	}
}

func TestRound100ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_observabilityadmin_telemetry_rule", "observabilityadmin:CreateTelemetryRule", "AWS::ObservabilityAdmin::TelemetryRule", "aws:observabilityadmin/telemetryRule:TelemetryRule"},
		{"aws_observabilityadmin_telemetry_rule_for_organization", "observabilityadmin:CreateTelemetryRuleForOrganization", "", "aws:observabilityadmin/telemetryRuleForOrganization:TelemetryRuleForOrganization"},
		{"aws_observabilityadmin_centralization_rule_for_organization", "observabilityadmin:CreateCentralizationRuleForOrganization", "", "aws:observabilityadmin/centralizationRuleForOrganization:CentralizationRuleForOrganization"},
		{"aws_observabilityadmin_telemetry_pipeline", "observabilityadmin:CreateTelemetryPipeline", "", "aws:observabilityadmin/telemetryPipeline:TelemetryPipeline"},
		{"aws_observabilityadmin_s3_table_integration", "observabilityadmin:CreateS3TableIntegration", "AWS::ObservabilityAdmin::S3TableIntegration", "aws:observabilityadmin/s3TableIntegration:S3TableIntegration"},
		{"aws_observabilityadmin_telemetry_enrichment", "observabilityadmin:StartTelemetryEnrichment", "", "aws:observabilityadmin/telemetryEnrichment:TelemetryEnrichment"},
		{"aws_observabilityadmin_telemetry_evaluation", "observabilityadmin:StartTelemetryEvaluation", "", "aws:observabilityadmin/telemetryEvaluation:TelemetryEvaluation"},
		{"aws_observabilityadmin_telemetry_evaluation_for_organization", "observabilityadmin:StartTelemetryEvaluationForOrganization", "", "aws:observabilityadmin/telemetryEvaluationForOrganization:TelemetryEvaluationForOrganization"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The enrichment/evaluation toggles Stop on destroy.
	if !contains(Mappings["aws_observabilityadmin_telemetry_enrichment"].Delete, "observabilityadmin:StopTelemetryEnrichment") {
		t.Errorf("aws_observabilityadmin_telemetry_enrichment: Delete should Stop, got %v", Mappings["aws_observabilityadmin_telemetry_enrichment"].Delete)
	}
}

func TestRound101ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_resiliencehub_resiliency_policy", "resiliencehub:CreateResiliencyPolicy", "AWS::ResilienceHub::ResiliencyPolicy", "aws:resiliencehub/resiliencyPolicy:ResiliencyPolicy"},
		{"aws_resiliencehubv2_assertion", "resiliencehub:CreateAssertion", "", "aws:resiliencehub/v2Assertion:V2Assertion"},
		{"aws_resiliencehubv2_input_source", "resiliencehub:CreateInputSource", "", "aws:resiliencehub/v2InputSource:V2InputSource"},
		{"aws_resiliencehubv2_policy", "resiliencehub:CreatePolicy", "", "aws:resiliencehub/v2Policy:V2Policy"},
		{"aws_resiliencehubv2_service", "resiliencehub:CreateService", "", "aws:resiliencehub/v2Service:V2Service"},
		{"aws_resiliencehubv2_service_function", "resiliencehub:CreateServiceFunction", "", "aws:resiliencehub/v2ServiceFunction:V2ServiceFunction"},
		{"aws_resiliencehubv2_system", "resiliencehub:CreateSystem", "", "aws:resiliencehub/v2System:V2System"},
		{"aws_resiliencehubv2_user_journey", "resiliencehub:CreateUserJourney", "", "aws:resiliencehub/v2UserJourney:V2UserJourney"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Both the v1 policy and the v2 resources share the single "resiliencehub:" prefix.
	for _, a := range Mappings["aws_resiliencehubv2_system"].Create {
		if !strings.HasPrefix(a, "resiliencehub:") {
			t.Errorf("aws_resiliencehubv2_system: %q missing resiliencehub: prefix", a)
		}
	}
	// Input sources have no update API.
	if len(Mappings["aws_resiliencehubv2_input_source"].Update) != 0 {
		t.Errorf("aws_resiliencehubv2_input_source: expected empty Update, got %v", Mappings["aws_resiliencehubv2_input_source"].Update)
	}
}

func TestRound102ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_bedrockagentcore_agent_runtime", "bedrock-agentcore:CreateAgentRuntime", "", "aws:bedrock/agentcoreAgentRuntime:AgentcoreAgentRuntime"},
		{"aws_bedrockagentcore_agent_runtime_endpoint", "bedrock-agentcore:CreateAgentRuntimeEndpoint", "", "aws:bedrock/agentcoreAgentRuntimeEndpoint:AgentcoreAgentRuntimeEndpoint"},
		{"aws_bedrockagentcore_gateway", "bedrock-agentcore:CreateGateway", "", "aws:bedrock/agentcoreGateway:AgentcoreGateway"},
		{"aws_bedrockagentcore_gateway_rule", "bedrock-agentcore:CreateGatewayRule", "", "aws:bedrock/agentcoreGatewayRule:AgentcoreGatewayRule"},
		{"aws_bedrockagentcore_gateway_target", "bedrock-agentcore:CreateGatewayTarget", "", "aws:bedrock/agentcoreGatewayTarget:AgentcoreGatewayTarget"},
		{"aws_bedrockagentcore_browser", "bedrock-agentcore:CreateBrowser", "", "aws:bedrock/agentcoreBrowser:AgentcoreBrowser"},
		{"aws_bedrockagentcore_browser_profile", "bedrock-agentcore:CreateBrowserProfile", "", "aws:bedrock/agentcoreBrowserProfile:AgentcoreBrowserProfile"},
		{"aws_bedrockagentcore_code_interpreter", "bedrock-agentcore:CreateCodeInterpreter", "", "aws:bedrock/agentcoreCodeInterpreter:AgentcoreCodeInterpreter"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// AgentCore uses the hyphenated "bedrock-agentcore:" prefix.
	for _, a := range Mappings["aws_bedrockagentcore_gateway"].Create {
		if !strings.HasPrefix(a, "bedrock-agentcore:") && a != "iam:PassRole" {
			t.Errorf("aws_bedrockagentcore_gateway: unexpected Create action %q", a)
		}
	}
	if !contains(Mappings["aws_bedrockagentcore_agent_runtime"].Create, "iam:PassRole") {
		t.Errorf("aws_bedrockagentcore_agent_runtime: Create missing iam:PassRole, got %v", Mappings["aws_bedrockagentcore_agent_runtime"].Create)
	}
	// No CloudFormation type for any AgentCore resource.
	for k, v := range cfnTypeToTerraform {
		if strings.HasPrefix(v, "aws_bedrockagentcore_") {
			t.Errorf("unexpected CFN mapping %q -> %q", k, v)
		}
	}
}
func TestRound103ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, pulumiType string }{
		{"aws_bedrockagentcore_api_key_credential_provider", "bedrock-agentcore:CreateApiKeyCredentialProvider", "aws:bedrock/agentcoreApiKeyCredentialProvider:AgentcoreApiKeyCredentialProvider"},
		{"aws_bedrockagentcore_oauth2_credential_provider", "bedrock-agentcore:CreateOauth2CredentialProvider", "aws:bedrock/agentcoreOauth2CredentialProvider:AgentcoreOauth2CredentialProvider"},
		{"aws_bedrockagentcore_workload_identity", "bedrock-agentcore:CreateWorkloadIdentity", "aws:bedrock/agentcoreWorkloadIdentity:AgentcoreWorkloadIdentity"},
		{"aws_bedrockagentcore_memory", "bedrock-agentcore:CreateMemory", "aws:bedrock/agentcoreMemory:AgentcoreMemory"},
		{"aws_bedrockagentcore_memory_strategy", "bedrock-agentcore:UpdateMemory", "aws:bedrock/agentcoreMemoryStrategy:AgentcoreMemoryStrategy"},
		{"aws_bedrockagentcore_token_vault_cmk", "bedrock-agentcore:SetTokenVaultCMK", "aws:bedrock/agentcoreTokenVaultCmk:AgentcoreTokenVaultCmk"},
		{"aws_bedrockagentcore_resource_policy", "bedrock-agentcore:PutResourcePolicy", "aws:bedrock/agentcoreResourcePolicy:AgentcoreResourcePolicy"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// The memory strategy is driven entirely through UpdateMemory.
	e := Mappings["aws_bedrockagentcore_memory_strategy"]
	for _, set := range [][]string{e.Create, e.Update, e.Delete} {
		if !contains(set, "bedrock-agentcore:UpdateMemory") {
			t.Errorf("aws_bedrockagentcore_memory_strategy: every op should use UpdateMemory, got %+v", e)
		}
	}
	// The token vault CMK is a singleton -- no delete API.
	if len(Mappings["aws_bedrockagentcore_token_vault_cmk"].Delete) != 0 {
		t.Errorf("aws_bedrockagentcore_token_vault_cmk: expected empty Delete, got %v", Mappings["aws_bedrockagentcore_token_vault_cmk"].Delete)
	}
}

func TestRound104ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_bedrockagentcore_policy", "bedrock-agentcore:CreatePolicy", "", "aws:bedrock/agentcorePolicy:AgentcorePolicy"},
		{"aws_bedrockagentcore_policy_engine", "bedrock-agentcore:CreatePolicyEngine", "", "aws:bedrock/agentcorePolicyEngine:AgentcorePolicyEngine"},
		{"aws_bedrockagentcore_registry", "bedrock-agentcore:CreateRegistry", "", "aws:bedrock/agentcoreRegistry:AgentcoreRegistry"},
		{"aws_bedrockagentcore_evaluator", "bedrock-agentcore:CreateEvaluator", "", "aws:bedrock/agentcoreEvaluator:AgentcoreEvaluator"},
		{"aws_bedrockagentcore_harness", "bedrock-agentcore:CreateHarness", "", "aws:bedrock/agentcoreHarness:AgentcoreHarness"},
		{"aws_bedrockagentcore_online_evaluation_config", "bedrock-agentcore:CreateOnlineEvaluationConfig", "", "aws:bedrock/agentcoreOnlineEvaluationConfig:AgentcoreOnlineEvaluationConfig"},
		{"aws_qbusiness_application", "qbusiness:CreateApplication", "AWS::QBusiness::Application", "aws:qbusiness/application:Application"},
		{"aws_vpn_concentrator", "ec2:CreateVpnConcentrator", "AWS::EC2::VPNConcentrator", "aws:ec2/vpnConcentrator:VpnConcentrator"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Q Business applications pass a service role.
	if !contains(Mappings["aws_qbusiness_application"].Create, "iam:PassRole") {
		t.Errorf("aws_qbusiness_application: Create missing iam:PassRole, got %v", Mappings["aws_qbusiness_application"].Create)
	}
	// The VPN concentrator is immutable apart from tags.
	for _, a := range Mappings["aws_vpn_concentrator"].Update {
		if a != "ec2:CreateTags" && a != "ec2:DeleteTags" {
			t.Errorf("aws_vpn_concentrator: unexpected Update action %q", a)
		}
	}
}

func TestRound105ExpandedCoverage(t *testing.T) {
	cases := []struct{ tfType, wantAction, cfnType, pulumiType string }{
		{"aws_accountaccess_application", "account-access:CreateApplication", "AWS::AccountAccess::Application", ""},
		{"aws_datazone_policy_grant", "datazone:AddPolicyGrant", "AWS::DataZone::PolicyGrant", ""},
		{"aws_lambdacore_network_connector", "lambda:CreateNetworkConnector", "AWS::Lambda::NetworkConnector", "aws:lambda/coreNetworkConnector:CoreNetworkConnector"},
		{"aws_lambdamicrovms_image", "lambda:CreateMicrovmImage", "AWS::Lambda::MicrovmImage", "aws:lambda/microvmsImage:MicrovmsImage"},
		{"aws_lambdamicrovms_microvm", "lambda:RunMicrovm", "", ""},
		{"aws_uxc_account_customizations", "uxc:UpdateAccountCustomizations", "", "aws:uxc/accountCustomizations:AccountCustomizations"},
	}
	for _, c := range cases {
		t.Run(c.tfType, func(t *testing.T) {
			entry, ok := Mappings[c.tfType]
			if !ok {
				t.Fatalf("%q: no Mappings entry", c.tfType)
			}
			if !contains(entry.Create, c.wantAction) {
				t.Errorf("%q: Create missing %q, got %v", c.tfType, c.wantAction, entry.Create)
			}
			if c.cfnType != "" && cfnTypeToTerraform[c.cfnType] != c.tfType {
				t.Errorf("cfnTypeToTerraform[%q] = %q, want %q", c.cfnType, cfnTypeToTerraform[c.cfnType], c.tfType)
			}
			if c.pulumiType != "" && pulumiTypeToTerraform[c.pulumiType] != c.tfType {
				t.Errorf("pulumiTypeToTerraform[%q] = %q, want %q", c.pulumiType, pulumiTypeToTerraform[c.pulumiType], c.tfType)
			}
		})
	}
	// Lambda Core network connectors and MicroVMs pass an IAM role.
	for _, tf := range []string{"aws_lambdacore_network_connector", "aws_lambdamicrovms_image", "aws_lambdamicrovms_microvm"} {
		if !contains(Mappings[tf].Create, "iam:PassRole") {
			t.Errorf("%q: Create missing iam:PassRole, got %v", tf, Mappings[tf].Create)
		}
	}
	// MicroVMs and DataZone policy grants have no update API.
	for _, tf := range []string{"aws_lambdamicrovms_microvm", "aws_datazone_policy_grant"} {
		if len(Mappings[tf].Update) != 0 {
			t.Errorf("%q: expected empty Update, got %v", tf, Mappings[tf].Update)
		}
	}
	// UXC account customizations is a singleton driven entirely by
	// uxc:UpdateAccountCustomizations — no create/delete API.
	if contains(Mappings["aws_uxc_account_customizations"].Delete, "uxc:DeleteAccountCustomizations") {
		t.Errorf("aws_uxc_account_customizations: Delete should not reference a delete API")
	}
}
