package iam

// cfnTypeToTerraform maps a CloudFormation resource "Type" string to the
// Terraform resource type key Mappings is keyed by. Deliberately NOT
// exhaustive over every CFN type that exists — only over the ones with a
// real, direct Terraform-resource equivalent among Mappings' keys.
//
// Several Mappings entries have no CFN equivalent here on purpose, not by
// oversight: CloudFormation models them as a *property* of a parent
// resource rather than as their own resource type, so there is no distinct
// "Type" string to ever see in a template — aws_iam_role_policy/
// aws_iam_role_policy_attachment/aws_iam_user_policy/
// aws_iam_user_policy_attachment/aws_iam_policy_attachment (CFN: inline
// "Policies"/"ManagedPolicyArns" on AWS::IAM::Role|User), aws_ami (no
// standard CFN resource creates one), aws_lb_target_group_attachment (CFN:
// inline "Targets" on the TargetGroup), aws_ecr_lifecycle_policy (CFN:
// inline "LifecyclePolicy" on the Repository), aws_secretsmanager_secret_version
// (CFN: "SecretString" set directly on the Secret), aws_cloudwatch_event_target
// (CFN: inline "Targets" on the Rule). Their IAM actions are still granted by
// the parent resource's own ActionSet in Mappings (e.g. aws_iam_role's Update
// already covers what a role_policy_attachment would need), so nothing is
// silently lost — there's just no separate resource block to scan for.
var cfnTypeToTerraform = map[string]string{
	"AWS::S3::Bucket":       "aws_s3_bucket",
	"AWS::S3::BucketPolicy": "aws_s3_bucket_policy",

	"AWS::IAM::Role":            "aws_iam_role",
	"AWS::IAM::ManagedPolicy":   "aws_iam_policy",
	"AWS::IAM::User":            "aws_iam_user",
	"AWS::IAM::AccessKey":       "aws_iam_access_key",
	"AWS::IAM::InstanceProfile": "aws_iam_instance_profile",

	"AWS::Lambda::Function":           "aws_lambda_function",
	"AWS::Lambda::Permission":         "aws_lambda_permission",
	"AWS::Lambda::LayerVersion":       "aws_lambda_layer_version",
	"AWS::Lambda::EventSourceMapping": "aws_lambda_event_source_mapping",

	"AWS::EC2::Instance":                    "aws_instance",
	"AWS::EC2::SecurityGroup":               "aws_security_group",
	"AWS::EC2::SecurityGroupIngress":        "aws_security_group_rule",
	"AWS::EC2::SecurityGroupEgress":         "aws_security_group_rule",
	"AWS::EC2::VPC":                         "aws_vpc",
	"AWS::EC2::Subnet":                      "aws_subnet",
	"AWS::EC2::RouteTable":                  "aws_route_table",
	"AWS::EC2::SubnetRouteTableAssociation": "aws_route_table_association",
	"AWS::EC2::InternetGateway":             "aws_internet_gateway",
	"AWS::EC2::NatGateway":                  "aws_nat_gateway",
	"AWS::EC2::EIP":                         "aws_eip",
	"AWS::EC2::KeyPair":                     "aws_key_pair",

	"AWS::ElasticLoadBalancingV2::LoadBalancer": "aws_lb",
	"AWS::ElasticLoadBalancingV2::Listener":     "aws_lb_listener",
	"AWS::ElasticLoadBalancingV2::TargetGroup":  "aws_lb_target_group",

	"AWS::DynamoDB::Table": "aws_dynamodb_table",
	// A table with replicas.
	"AWS::DynamoDB::GlobalTable": "aws_dynamodb_table",

	"AWS::RDS::DBInstance":    "aws_db_instance",
	"AWS::RDS::DBCluster":     "aws_rds_cluster",
	"AWS::RDS::DBSubnetGroup": "aws_db_subnet_group",

	"AWS::ElastiCache::CacheCluster":     "aws_elasticache_cluster",
	"AWS::ElastiCache::ReplicationGroup": "aws_elasticache_replication_group",

	"AWS::SNS::Topic":        "aws_sns_topic",
	"AWS::SNS::Subscription": "aws_sns_topic_subscription",
	"AWS::SQS::Queue":        "aws_sqs_queue",
	"AWS::SQS::QueuePolicy":  "aws_sqs_queue_policy",

	"AWS::Logs::LogGroup":     "aws_cloudwatch_log_group",
	"AWS::CloudWatch::Alarm":  "aws_cloudwatch_metric_alarm",
	"AWS::Logs::MetricFilter": "aws_cloudwatch_log_metric_filter",

	"AWS::ECR::Repository": "aws_ecr_repository",

	"AWS::ECS::Cluster":        "aws_ecs_cluster",
	"AWS::ECS::Service":        "aws_ecs_service",
	"AWS::ECS::TaskDefinition": "aws_ecs_task_definition",

	"AWS::Kinesis::Stream": "aws_kinesis_stream",

	"AWS::KMS::Key":   "aws_kms_key",
	"AWS::KMS::Alias": "aws_kms_alias",

	"AWS::SecretsManager::Secret": "aws_secretsmanager_secret",

	"AWS::SSM::Parameter": "aws_ssm_parameter",

	"AWS::ApiGateway::RestApi": "aws_api_gateway_rest_api",
	"AWS::ApiGatewayV2::Api":   "aws_apigatewayv2_api",

	"AWS::Route53::HostedZone": "aws_route53_zone",
	"AWS::Route53::RecordSet":  "aws_route53_record",
	// Several records in one resource: the same calls.
	"AWS::Route53::RecordSetGroup": "aws_route53_record",

	"AWS::CloudFront::Distribution": "aws_cloudfront_distribution",

	"AWS::Cognito::UserPool": "aws_cognito_user_pool",

	"AWS::StepFunctions::StateMachine": "aws_sfn_state_machine",

	"AWS::Events::Rule":     "aws_cloudwatch_event_rule",
	"AWS::Events::EventBus": "aws_cloudwatch_event_bus",

	"AWS::Scheduler::Schedule": "aws_scheduler_schedule",

	"AWS::EC2::Volume":           "aws_ebs_volume",
	"AWS::EC2::VolumeAttachment": "aws_volume_attachment",
	"AWS::EFS::FileSystem":       "aws_efs_file_system",
	"AWS::EFS::MountTarget":      "aws_efs_mount_target",

	"AWS::EKS::Cluster":        "aws_eks_cluster",
	"AWS::EKS::Nodegroup":      "aws_eks_node_group",
	"AWS::EKS::FargateProfile": "aws_eks_fargate_profile",

	"AWS::MSK::Cluster":           "aws_msk_cluster",
	"AWS::MSK::ServerlessCluster": "aws_msk_serverless_cluster",

	"AWS::OpenSearchService::Domain": "aws_opensearch_domain",

	"AWS::Redshift::Cluster":             "aws_redshift_cluster",
	"AWS::RedshiftServerless::Workgroup": "aws_redshiftserverless_workgroup",
	"AWS::RedshiftServerless::Namespace": "aws_redshiftserverless_namespace",

	"AWS::DocDB::DBCluster":  "aws_docdb_cluster",
	"AWS::DocDB::DBInstance": "aws_docdb_cluster_instance",

	"AWS::Neptune::DBCluster":  "aws_neptune_cluster",
	"AWS::Neptune::DBInstance": "aws_neptune_cluster_instance",

	"AWS::AmazonMQ::Broker": "aws_mq_broker",

	"AWS::Backup::BackupVault": "aws_backup_vault",
	"AWS::Backup::BackupPlan":  "aws_backup_plan",

	"AWS::CloudTrail::Trail": "aws_cloudtrail",

	"AWS::WAFv2::WebACL": "aws_wafv2_web_acl",

	"AWS::GlobalAccelerator::Accelerator": "aws_globalaccelerator_accelerator",

	"AWS::EC2::TransitGateway":           "aws_ec2_transit_gateway",
	"AWS::EC2::TransitGatewayAttachment": "aws_ec2_transit_gateway_vpc_attachment",
	"AWS::EC2::VPCEndpoint":              "aws_vpc_endpoint",

	"AWS::ECR::PublicRepository": "aws_ecrpublic_repository", // Round 15 fix: value was "aws_ecr_public_repository" (extra underscore), which never matched the real Terraform type.

	"AWS::CodeBuild::Project":     "aws_codebuild_project",
	"AWS::CodePipeline::Pipeline": "aws_codepipeline",

	"AWS::Glue::Job":    "aws_glue_job",
	"AWS::EMR::Cluster": "aws_emr_cluster",

	"AWS::DirectConnect::Connection":         "aws_dx_connection",
	"AWS::EC2::ClientVpnEndpoint":            "aws_ec2_client_vpn_endpoint",
	"AWS::NetworkFirewall::Firewall":         "aws_networkfirewall_firewall",
	"AWS::Route53Resolver::ResolverEndpoint": "aws_route53_resolver_endpoint",

	"AWS::GuardDuty::Detector": "aws_guardduty_detector",
	"AWS::SecurityHub::Hub":    "aws_securityhub_account",

	"AWS::CertificateManager::Certificate": "aws_acm_certificate",

	"AWS::Batch::ComputeEnvironment": "aws_batch_compute_environment",
	"AWS::Batch::JobQueue":           "aws_batch_job_queue",

	"AWS::ElastiCache::ServerlessCache": "aws_elasticache_serverless_cache",
	"AWS::MemoryDB::Cluster":            "aws_memorydb_cluster",

	// FSx: CFN uses ONE resource type ("AWS::FSx::FileSystem") for every FSx
	// variant, distinguished only by a "FileSystemType" property value --
	// not by a distinct CFN Type string the way Terraform/Pulumi have 4
	// separate resource types. This scanner only reads "Type", so there's no
	// reliable way to pick the right one of the 4 aws_fsx_*_file_system
	// Mappings entries from the type string alone; deliberately left
	// unmapped here rather than guessing (see Terraform/Pulumi input for
	// FSx, which don't have this ambiguity).

	"AWS::DAX::Cluster":                    "aws_dax_cluster",
	"AWS::KinesisFirehose::DeliveryStream": "aws_kinesis_firehose_delivery_stream",

	"AWS::AppRunner::Service":    "aws_apprunner_service",
	"AWS::WorkSpaces::Workspace": "aws_workspaces_workspace",

	"AWS::StepFunctions::Activity": "aws_sfn_activity",

	"AWS::SageMaker::Endpoint":         "aws_sagemaker_endpoint",
	"AWS::SageMaker::EndpointConfig":   "aws_sagemaker_endpoint_configuration",
	"AWS::SageMaker::NotebookInstance": "aws_sagemaker_notebook_instance",
	"AWS::SageMaker::Model":            "aws_sagemaker_model",

	"AWS::MediaConvert::Queue": "aws_media_convert_queue",
	"AWS::MediaLive::Channel":  "aws_medialive_channel",
	"AWS::MediaLive::Input":    "aws_medialive_input",

	"AWS::Athena::WorkGroup": "aws_athena_workgroup",

	"AWS::AppStream::Fleet": "aws_appstream_fleet",
	"AWS::AppStream::Stack": "aws_appstream_stack",

	"AWS::Lightsail::Instance": "aws_lightsail_instance",
	"AWS::Lightsail::Database": "aws_lightsail_database",

	// Lightsail Container Service has no CloudFormation resource type at
	// all -- CFN's Lightsail coverage stops at Instance/Database/Disk/
	// StaticIp/Bucket/Certificate/Distribution/LoadBalancer/Alarm, so
	// there's no "AWS::Lightsail::Container..." type to map (see Pulumi
	// input for this one instead, which does have a token).

	// Directory Service: CFN only exposes a distinct resource type for the
	// MicrosoftAD variant. SimpleAD/ADConnector (also covered by the same
	// aws_directory_service_directory Terraform resource, see Mappings)
	// have no separate CFN "Type" string, so only this one is mappable.
	"AWS::DirectoryService::MicrosoftAD": "aws_directory_service_directory",

	"AWS::Shield::Protection":      "aws_shield_protection",
	"AWS::Shield::ProtectionGroup": "aws_shield_protection_group",

	"AWS::Config::ConfigRule": "aws_config_config_rule",

	"AWS::SSM::Document":          "aws_ssm_document",
	"AWS::SSM::Association":       "aws_ssm_association",
	"AWS::SSM::MaintenanceWindow": "aws_ssm_maintenance_window",

	"AWS::NetworkFirewall::RuleGroup":      "aws_networkfirewall_rule_group",
	"AWS::NetworkFirewall::FirewallPolicy": "aws_networkfirewall_firewall_policy",

	"AWS::EC2::ClientVpnTargetNetworkAssociation": "aws_ec2_client_vpn_network_association",
	"AWS::EC2::ClientVpnAuthorizationRule":        "aws_ec2_client_vpn_authorization_rule",
	"AWS::EC2::ClientVpnRoute":                    "aws_ec2_client_vpn_route",

	"AWS::Cognito::IdentityPool": "aws_cognito_identity_pool",

	"AWS::AppSync::GraphQLApi": "aws_appsync_graphql_api",

	"AWS::Amplify::App": "aws_amplify_app",

	"AWS::IoT::Thing":     "aws_iot_thing",
	"AWS::IoT::TopicRule": "aws_iot_topic_rule",

	"AWS::Timestream::Database": "aws_timestreamwrite_database",
	"AWS::Timestream::Table":    "aws_timestreamwrite_table",

	"AWS::OpenSearchServerless::Collection": "aws_opensearchserverless_collection",

	"AWS::AutoScaling::AutoScalingGroup":    "aws_autoscaling_group",
	"AWS::AutoScaling::ScalingPolicy":       "aws_autoscaling_policy",
	"AWS::EC2::LaunchTemplate":              "aws_launch_template",
	"AWS::AutoScaling::LaunchConfiguration": "aws_launch_configuration",

	"AWS::EC2::VPCPeeringConnection": "aws_vpc_peering_connection",
	"AWS::EC2::FlowLog":              "aws_flow_log",
	"AWS::EC2::PlacementGroup":       "aws_placement_group",
	"AWS::EC2::CapacityReservation":  "aws_ec2_capacity_reservation",

	"AWS::IAM::OIDCProvider": "aws_iam_openid_connect_provider",
	"AWS::IAM::SAMLProvider": "aws_iam_saml_provider",
	"AWS::IAM::Group":        "aws_iam_group",
	// aws_iam_group_policy_attachment has no CFN equivalent -- like the
	// other *_policy_attachment Mappings entries above, CFN models this as
	// inline "ManagedPolicyArns" on AWS::IAM::Group rather than its own
	// resource type.

	"AWS::Lambda::Url":   "aws_lambda_function_url",
	"AWS::Lambda::Alias": "aws_lambda_alias",

	"AWS::EC2::NetworkAcl":      "aws_network_acl",
	"AWS::EC2::VPNGateway":      "aws_vpn_gateway",
	"AWS::EC2::VPNConnection":   "aws_vpn_connection",
	"AWS::EC2::CustomerGateway": "aws_customer_gateway",

	"AWS::RDS::DBParameterGroup":  "aws_db_parameter_group",
	"AWS::RDS::OptionGroup":       "aws_db_option_group",
	"AWS::RDS::EventSubscription": "aws_db_event_subscription",

	"AWS::ElastiCache::SubnetGroup":    "aws_elasticache_subnet_group",
	"AWS::ElastiCache::ParameterGroup": "aws_elasticache_parameter_group",

	"AWS::ECS::CapacityProvider": "aws_ecs_capacity_provider",

	"AWS::RAM::ResourceShare": "aws_ram_resource_share",
	"AWS::Transfer::Server":   "aws_transfer_server",
	"AWS::Budgets::Budget":    "aws_budgets_budget",

	"AWS::CloudWatch::Dashboard":    "aws_cloudwatch_dashboard",
	"AWS::Logs::SubscriptionFilter": "aws_cloudwatch_log_subscription_filter",

	"AWS::ElasticLoadBalancingV2::ListenerRule":        "aws_lb_listener_rule",
	"AWS::ElasticLoadBalancingV2::ListenerCertificate": "aws_lb_listener_certificate",

	"AWS::Route53::HealthCheck": "aws_route53_health_check",

	// aws_s3_bucket_public_access_block has no CFN equivalent -- CFN models
	// it as an inline "PublicAccessBlockConfiguration" property on
	// AWS::S3::Bucket itself, not its own resource type.

	// aws_iam_account_password_policy has no CFN equivalent at all -- CFN's
	// IAM coverage doesn't include the account password policy (needs a
	// custom resource in CFN), a real gap, not an oversight here.
	"AWS::IAM::ServerCertificate": "aws_iam_server_certificate",

	"AWS::ApiGateway::Resource":   "aws_api_gateway_resource",
	"AWS::ApiGateway::Method":     "aws_api_gateway_method",
	"AWS::ApiGateway::Deployment": "aws_api_gateway_deployment",
	"AWS::ApiGateway::Stage":      "aws_api_gateway_stage",

	"AWS::ApiGatewayV2::Stage":       "aws_apigatewayv2_stage",
	"AWS::ApiGatewayV2::Route":       "aws_apigatewayv2_route",
	"AWS::ApiGatewayV2::Integration": "aws_apigatewayv2_integration",

	"AWS::CloudFront::Function":            "aws_cloudfront_function",
	"AWS::CloudFront::OriginAccessControl": "aws_cloudfront_origin_access_control",

	"AWS::WAFv2::RuleGroup": "aws_wafv2_rule_group",

	"AWS::Glue::Crawler":  "aws_glue_crawler",
	"AWS::Glue::Database": "aws_glue_catalog_database",
	"AWS::Glue::Table":    "aws_glue_catalog_table",

	"AWS::Elasticsearch::Domain": "aws_elasticsearch_domain",

	"AWS::ElasticBeanstalk::Application": "aws_elastic_beanstalk_application",
	"AWS::ElasticBeanstalk::Environment": "aws_elastic_beanstalk_environment",

	"AWS::CodeDeploy::Application":     "aws_codedeploy_app",
	"AWS::CodeDeploy::DeploymentGroup": "aws_codedeploy_deployment_group",

	"AWS::CloudWatch::CompositeAlarm": "aws_cloudwatch_composite_alarm",

	"AWS::EC2::DHCPOptions":               "aws_vpc_dhcp_options",
	"AWS::EC2::VPCDHCPOptionsAssociation": "aws_vpc_dhcp_options_association",

	"AWS::EC2::TransitGatewayRoute":      "aws_ec2_transit_gateway_route",
	"AWS::EC2::TransitGatewayRouteTable": "aws_ec2_transit_gateway_route_table",

	"AWS::ACMPCA::CertificateAuthority": "aws_acmpca_certificate_authority",

	"AWS::CodeStarConnections::Connection": "aws_codestarconnections_connection",

	// aws_kms_grant has no CFN equivalent -- KMS grants are almost always
	// created programmatically at runtime by a consuming service rather
	// than declared in a template, and CFN has no resource type for them.

	"AWS::CloudFront::CachePolicy":           "aws_cloudfront_cache_policy",
	"AWS::CloudFront::OriginRequestPolicy":   "aws_cloudfront_origin_request_policy",
	"AWS::CloudFront::ResponseHeadersPolicy": "aws_cloudfront_response_headers_policy",

	"AWS::Route53Resolver::ResolverRule":            "aws_route53_resolver_rule",
	"AWS::Route53Resolver::ResolverRuleAssociation": "aws_route53_resolver_rule_association",

	"AWS::DMS::ReplicationInstance": "aws_dms_replication_instance",
	"AWS::DMS::ReplicationTask":     "aws_dms_replication_task",
	"AWS::DMS::Endpoint":            "aws_dms_endpoint",

	"AWS::ECR::RegistryPolicy": "aws_ecr_registry_policy",

	"AWS::Backup::BackupSelection": "aws_backup_selection",
	"AWS::DLM::LifecyclePolicy":    "aws_dlm_lifecycle_policy",

	// aws_ebs_snapshot has no CFN equivalent -- CFN doesn't model an
	// ad-hoc, declarative "create a snapshot now" resource the way
	// Terraform's aws_ebs_snapshot does.

	"AWS::VpcLattice::Service":        "aws_vpclattice_service",
	"AWS::VpcLattice::ServiceNetwork": "aws_vpclattice_service_network",

	"AWS::EC2::VerifiedAccessInstance": "aws_verifiedaccess_instance",
	"AWS::EC2::VerifiedAccessGroup":    "aws_verifiedaccess_group",
	"AWS::EC2::VerifiedAccessEndpoint": "aws_verifiedaccess_endpoint",

	"AWS::APS::Workspace":     "aws_prometheus_workspace",
	"AWS::Grafana::Workspace": "aws_grafana_workspace",

	"AWS::EMRServerless::Application": "aws_emrserverless_application",

	"AWS::NetworkManager::GlobalNetwork": "aws_networkmanager_global_network",
	"AWS::NetworkManager::CoreNetwork":   "aws_networkmanager_core_network",

	"AWS::SNS::TopicPolicy": "aws_sns_topic_policy",

	"AWS::SecretsManager::ResourcePolicy":   "aws_secretsmanager_secret_policy",
	"AWS::SecretsManager::RotationSchedule": "aws_secretsmanager_secret_rotation",

	// aws_lambda_provisioned_concurrency_config has no CFN equivalent -- CFN
	// models it as an inline "ProvisionedConcurrencyConfig" property on
	// AWS::Lambda::Alias/Version, not its own resource type.
	"AWS::Lambda::CodeSigningConfig": "aws_lambda_code_signing_config",

	"AWS::SageMaker::Domain":      "aws_sagemaker_domain",
	"AWS::SageMaker::UserProfile": "aws_sagemaker_user_profile",

	"AWS::EFS::AccessPoint": "aws_efs_access_point",
	// aws_efs_backup_policy has no CFN equivalent -- CFN models it as an
	// inline "BackupPolicy" property on AWS::EFS::FileSystem.

	"AWS::FSx::Backup": "aws_fsx_backup",

	"AWS::RDS::DBClusterParameterGroup": "aws_rds_cluster_parameter_group",
	"AWS::RDS::GlobalCluster":           "aws_rds_global_cluster",

	"AWS::ElastiCache::User":      "aws_elasticache_user",
	"AWS::ElastiCache::UserGroup": "aws_elasticache_user_group",

	// aws_msk_configuration has no CFN equivalent -- CFN's MSK coverage
	// doesn't include a separate Configuration resource type, a real gap.

	"AWS::DocDB::DBSubnetGroup": "aws_docdb_subnet_group",

	"AWS::AppConfig::Application": "aws_appconfig_application",
	"AWS::AppConfig::Environment": "aws_appconfig_environment",

	"AWS::Pipes::Pipe": "aws_pipes_pipe",

	"AWS::Synthetics::Canary": "aws_synthetics_canary",

	"AWS::ServiceDiscovery::Service":             "aws_service_discovery_service",
	"AWS::ServiceDiscovery::PrivateDnsNamespace": "aws_service_discovery_private_dns_namespace",

	"AWS::LakeFormation::Permissions": "aws_lakeformation_permissions",
	"AWS::LakeFormation::Resource":    "aws_lakeformation_resource",

	// ── Round 8 ──────────────────────────────────────────────────────────────

	"AWS::IoT::Certificate":               "aws_iot_certificate",
	"AWS::IoT::Policy":                    "aws_iot_policy",
	"AWS::IoT::PolicyPrincipalAttachment": "aws_iot_policy_attachment",
	"AWS::IoT::ThingType":                 "aws_iot_thing_type",
	"AWS::IoT::ProvisioningTemplate":      "aws_iot_provisioning_template",

	// aws_route53_traffic_policy / aws_route53_traffic_policy_instance have
	// no CFN equivalent -- Route53 traffic policies were never given a
	// CloudFormation resource type at all, a real, confirmed AWS gap (not
	// modeled as a property of another resource, just absent).
	//
	// aws_route53_query_log has no CFN equivalent either, but for a
	// different reason: CFN models it as the inline QueryLoggingConfig
	// property on AWS::Route53::HostedZone, not a standalone resource type.

	"AWS::CodeArtifact::Domain":     "aws_codeartifact_domain",
	"AWS::CodeArtifact::Repository": "aws_codeartifact_repository",

	"AWS::Config::ConformancePack":             "aws_config_conformance_pack",
	"AWS::Config::OrganizationConformancePack": "aws_config_organization_conformance_pack",
	"AWS::Config::DeliveryChannel":             "aws_config_delivery_channel",
	"AWS::Config::ConfigurationRecorder":       "aws_config_configuration_recorder",

	// AWS::Macie::Session is CFN's name for what Terraform calls
	// aws_macie2_account -- both represent enabling Macie for the account.
	"AWS::Macie::Session": "aws_macie2_account",
	// aws_macie2_classification_job has no CFN equivalent -- Macie's CFN
	// coverage is limited to AllowList/CustomDataIdentifier/FindingsFilter/
	// Session, no ClassificationJob type exists.

	// aws_workspaces_directory has no CFN equivalent -- CloudFormation never
	// got a dedicated WorkSpaces Directory resource type; directories are
	// only referenced by DirectoryId from AWS::WorkSpaces::Workspace.

	"AWS::ApiGateway::Authorizer":      "aws_api_gateway_authorizer",
	"AWS::ApiGateway::DomainName":      "aws_api_gateway_domain_name",
	"AWS::ApiGateway::ApiKey":          "aws_api_gateway_api_key",
	"AWS::ApiGateway::UsagePlan":       "aws_api_gateway_usage_plan",
	"AWS::ApiGateway::UsagePlanKey":    "aws_api_gateway_usage_plan_key",
	"AWS::ApiGateway::VpcLink":         "aws_api_gateway_vpc_link",
	"AWS::ApiGateway::BasePathMapping": "aws_api_gateway_base_path_mapping",
	// The same two for a private custom domain, which in Terraform are the
	// same resources.
	"AWS::ApiGateway::DomainNameV2":                "aws_api_gateway_domain_name",
	"AWS::ApiGateway::BasePathMappingV2":           "aws_api_gateway_base_path_mapping",
	"AWS::ApiGateway::DomainNameAccessAssociation": "aws_api_gateway_domain_name_access_association",

	"AWS::ApiGatewayV2::DomainName": "aws_apigatewayv2_domain_name",
	"AWS::ApiGatewayV2::Authorizer": "aws_apigatewayv2_authorizer",
	"AWS::ApiGatewayV2::VpcLink":    "aws_apigatewayv2_vpc_link",

	"AWS::ServiceCatalog::Portfolio":             "aws_servicecatalog_portfolio",
	"AWS::ServiceCatalog::CloudFormationProduct": "aws_servicecatalog_product",

	"AWS::SSO::PermissionSet": "aws_ssoadmin_permission_set",

	// aws_licensemanager_license_configuration has no CFN equivalent -- CFN's
	// License Manager coverage is limited to License and Grant, a different
	// resource model (a license record / a grant of one) than a
	// LicenseConfiguration (a usage-tracking and enforcement rule set).

	"AWS::ImageBuilder::Image":         "aws_imagebuilder_image",
	"AWS::ImageBuilder::ImagePipeline": "aws_imagebuilder_image_pipeline",
	"AWS::ImageBuilder::ImageRecipe":   "aws_imagebuilder_image_recipe",

	"AWS::CloudFormation::Stack":    "aws_cloudformation_stack",
	"AWS::CloudFormation::StackSet": "aws_cloudformation_stack_set",

	// aws_ses_domain_identity / aws_ses_email_identity (classic V1) have no CFN
	// mapping on purpose: CFN's AWS::SES::EmailIdentity is backed by the SESv2
	// API and is mapped below (round 37) to aws_sesv2_email_identity, which
	// uses those same V2 action names. The V1 resources use the classic API
	// (VerifyDomainIdentity/VerifyEmailIdentity/...) -- mapping the CFN type
	// to them would hand out the wrong API's actions.
	"AWS::SES::ConfigurationSet": "aws_sesv2_configuration_set",

	"AWS::Organizations::Account":            "aws_organizations_account",
	"AWS::Organizations::OrganizationalUnit": "aws_organizations_organizational_unit",
	"AWS::Organizations::Policy":             "aws_organizations_policy",

	"AWS::Batch::JobDefinition": "aws_batch_job_definition",

	"AWS::Glue::Trigger": "aws_glue_trigger",

	"AWS::Transfer::User": "aws_transfer_user",

	"AWS::Pinpoint::App": "aws_pinpoint_app",

	"AWS::Chatbot::SlackChannelConfiguration": "aws_chatbot_slack_channel_configuration",

	// ── Round 9 ──────────────────────────────────────────────────────────────

	"AWS::AppSync::Resolver":              "aws_appsync_resolver",
	"AWS::AppSync::DataSource":            "aws_appsync_datasource",
	"AWS::AppSync::FunctionConfiguration": "aws_appsync_function",

	"AWS::KafkaConnect::Connector": "aws_mskconnect_connector",

	"AWS::MWAA::Environment": "aws_mwaa_environment",

	"AWS::Connect::Instance":    "aws_connect_instance",
	"AWS::Connect::ContactFlow": "aws_connect_contact_flow",

	"AWS::QuickSight::DataSource": "aws_quicksight_data_source",
	"AWS::QuickSight::DataSet":    "aws_quicksight_data_set",
	"AWS::QuickSight::Dashboard":  "aws_quicksight_dashboard",

	"AWS::SSM::PatchBaseline": "aws_ssm_patch_baseline",

	"AWS::EC2::IPAM":      "aws_vpc_ipam",
	"AWS::EC2::IPAMPool":  "aws_vpc_ipam_pool",
	"AWS::EC2::IPAMScope": "aws_vpc_ipam_scope",

	"AWS::FIS::ExperimentTemplate": "aws_fis_experiment_template",

	"AWS::GlobalAccelerator::Listener":      "aws_globalaccelerator_listener",
	"AWS::GlobalAccelerator::EndpointGroup": "aws_globalaccelerator_endpoint_group",

	"AWS::XRay::Group":        "aws_xray_group",
	"AWS::XRay::SamplingRule": "aws_xray_sampling_rule",

	"AWS::S3::AccessPoint":             "aws_s3_access_point",
	"AWS::S3ObjectLambda::AccessPoint": "aws_s3control_object_lambda_access_point",

	"AWS::Route53Profiles::Profile": "aws_route53profiles_profile",
	"AWS::Route53::CidrCollection":  "aws_route53_cidr_collection",

	"AWS::NetworkManager::Site":   "aws_networkmanager_site",
	"AWS::NetworkManager::Link":   "aws_networkmanager_link",
	"AWS::NetworkManager::Device": "aws_networkmanager_device",

	"AWS::VerifiedPermissions::PolicyStore": "aws_verifiedpermissions_policy_store",

	"AWS::DevOpsGuru::ResourceCollection": "aws_devopsguru_resource_collection",

	"AWS::AppStream::DirectoryConfig": "aws_appstream_directory_config",

	// ── Round 10 ─────────────────────────────────────────────────────────────

	"AWS::Glue::Workflow": "aws_glue_workflow",
	"AWS::Glue::Registry": "aws_glue_registry",
	"AWS::Glue::Schema":   "aws_glue_schema",

	"AWS::SageMaker::Pipeline":          "aws_sagemaker_pipeline",
	"AWS::SageMaker::ModelPackageGroup": "aws_sagemaker_model_package_group",
	"AWS::SageMaker::Project":           "aws_sagemaker_project",

	"AWS::RUM::AppMonitor": "aws_rum_app_monitor",

	"AWS::MediaPackage::Channel":        "aws_media_package_channel",
	"AWS::MediaPackageV2::ChannelGroup": "aws_media_packagev2_channel_group",

	"AWS::IoT::Authorizer": "aws_iot_authorizer",
	"AWS::IoT::RoleAlias":  "aws_iot_role_alias",

	"AWS::DMS::ReplicationConfig": "aws_dms_replication_config",

	// ── Round 11 ─────────────────────────────────────────────────────────────

	"AWS::Amplify::Branch": "aws_amplify_branch",

	// Real CFN type name is "BudgetsAction", not "BudgetAction" -- a naming
	// quirk of the CFN resource itself (verified against the CloudFormation
	// registry schema endpoint and the AWS::Budgets doc index, both agree).
	"AWS::Budgets::BudgetsAction": "aws_budgets_budget_action",

	"AWS::CodePipeline::Webhook": "aws_codepipeline_webhook",
	"AWS::CUR::ReportDefinition": "aws_cur_report_definition",

	"AWS::ElasticBeanstalk::ApplicationVersion":      "aws_elastic_beanstalk_application_version",
	"AWS::ElasticBeanstalk::ConfigurationTemplate":   "aws_elastic_beanstalk_configuration_template",
	"AWS::GlobalAccelerator::CrossAccountAttachment": "aws_globalaccelerator_cross_account_attachment",

	"AWS::Bedrock::Agent":         "aws_bedrockagent_agent",
	"AWS::Bedrock::KnowledgeBase": "aws_bedrockagent_knowledge_base",
	"AWS::Bedrock::Guardrail":     "aws_bedrock_guardrail",
	// Bedrock Custom Model has NO CloudFormation resource type at all --
	// verified 403 (nonexistent) against the CloudFormation registry schema
	// endpoint for "aws-bedrock-custommodel.json", and it's absent from the
	// AWS::Bedrock doc index. Consistent with the model-customization-job
	// nature of the underlying API (see the Mappings comment on
	// aws_bedrock_custom_model) -- there's no stable resource for CFN to
	// manage a lifecycle on. Terraform/Pulumi only; documented gap, not a
	// missed mapping.

	// Round 12: Bedrock Agent sub-resources + a few other services.
	"AWS::Bedrock::AgentAlias":       "aws_bedrockagent_agent_alias",
	"AWS::Bedrock::DataSource":       "aws_bedrockagent_data_source",
	"AWS::Bedrock::Flow":             "aws_bedrockagent_flow",
	"AWS::Bedrock::Prompt":           "aws_bedrockagent_prompt",
	"AWS::Bedrock::GuardrailVersion": "aws_bedrock_guardrail_version",
	// Bedrock Agent Action Group has NO CloudFormation resource type at all
	// (verified 403 against the schema registry for
	// "aws-bedrock-agentactiongroup.json") -- Terraform/Pulumi only.
	// App Runner Connection also has NO CloudFormation resource type
	// (verified 403 for "aws-apprunner-connection.json") -- consistent with
	// it being a console-completed OAuth handshake, not a fully API-managed
	// resource. Terraform/Pulumi only.
	// Inspector2 Filter also has NO CloudFormation resource type (verified
	// 403 for "aws-inspector2-filter.json"). Terraform/Pulumi only.

	"AWS::Backup::ReportPlan":             "aws_backup_report_plan",
	"AWS::LakeFormation::DataCellsFilter": "aws_lakeformation_data_cells_filter",
	"AWS::VpcLattice::TargetGroup":        "aws_vpclattice_target_group",

	// Round 13.
	"AWS::VpcLattice::Listener": "aws_vpclattice_listener",
	// VPC Lattice's CFN/API type name for a listener rule is "Rule", not
	// "ListenerRule" -- verified via the CFN registry schema
	// ("aws-vpclattice-rule.json" is 200, "aws-vpclattice-listenerrule.json"
	// is 403) and the vpc-lattice service-2.json operation names
	// (CreateRule/GetRule/UpdateRule/DeleteRule).
	"AWS::VpcLattice::Rule": "aws_vpclattice_listener_rule",
	// aws_vpclattice_target_group_attachment has NO CloudFormation
	// resource type -- CFN models a target group's members as the inline
	// "Targets" property on AWS::VpcLattice::TargetGroup itself (verified
	// against the schema registry), the same pattern already documented
	// for aws_lb_target_group_attachment above. Terraform/Pulumi only.

	"AWS::FSx::StorageVirtualMachine": "aws_fsx_ontap_storage_virtual_machine",
	// AWS::FSx::Volume is ONE CloudFormation type that covers both
	// Terraform resources aws_fsx_ontap_volume and aws_fsx_openzfs_volume
	// (discriminated internally by an OntapConfiguration/OpenZFSConfiguration
	// property, not by resource Type) -- verified via the schema registry.
	// It's mapped to the ONTAP key here somewhat arbitrarily, but this is
	// safe: both Mappings entries carry the exact same fsx: ActionSet
	// (confirmed identical in fsx service-2.json), so whichever key a scan
	// resolves to, the granted IAM actions are correct either way.
	"AWS::FSx::Volume": "aws_fsx_ontap_volume",

	// aws_backup_vault_policy has NO separate CloudFormation resource type
	// -- AccessPolicy is an inline property of AWS::Backup::BackupVault
	// itself (verified against the schema registry: BackupVault's
	// properties include AccessPolicy/Notifications/LockConfiguration all
	// inline, with no matching standalone "BackupVaultPolicy" CFN type at
	// all -- 403). Terraform/Pulumi only.

	"AWS::AppRunner::VpcConnector":      "aws_apprunner_vpc_connector",
	"AWS::RedshiftServerless::Snapshot": "aws_redshiftserverless_snapshot",
	// RedshiftServerless UsageLimit has no CloudFormation resource type
	// (verified 403 for "aws-redshiftserverless-usagelimit.json").
	// Terraform/Pulumi only.

	"AWS::Route53Resolver::FirewallRuleGroup":            "aws_route53_resolver_firewall_rule_group",
	"AWS::Route53Resolver::FirewallRuleGroupAssociation": "aws_route53_resolver_firewall_rule_group_association",
	"AWS::Route53Resolver::FirewallDomainList":           "aws_route53_resolver_firewall_domain_list",
	// Route53 Resolver's individual DNS Firewall rule
	// (aws_route53_resolver_firewall_rule) has NO CloudFormation resource
	// type at all -- verified 403 for "aws-route53resolver-firewallrule.json"
	// -- and unlike the VPC Lattice target case above, it's not modeled as
	// an inline property of FirewallRuleGroup either (that schema has no
	// "Rules" property). A real CFN capability gap: CloudFormation cannot
	// author DNS Firewall rules at all, only the rule group container and
	// the domain lists. Terraform/Pulumi only.
	"AWS::Route53Resolver::ResolverQueryLoggingConfig":            "aws_route53_resolver_query_log_config",
	"AWS::Route53Resolver::ResolverQueryLoggingConfigAssociation": "aws_route53_resolver_query_log_config_association",

	"AWS::CloudFront::VpcOrigin": "aws_cloudfront_vpc_origin",

	"AWS::S3Tables::TableBucket": "aws_s3tables_table_bucket",
	"AWS::S3Tables::Namespace":   "aws_s3tables_namespace",
	"AWS::S3Tables::Table":       "aws_s3tables_table",

	"AWS::DataZone::Domain":  "aws_datazone_domain",
	"AWS::DataZone::Project": "aws_datazone_project",

	"AWS::ResourceExplorer2::Index": "aws_resourceexplorer2_index",
	"AWS::ResourceExplorer2::View":  "aws_resourceexplorer2_view",

	// Round 14.
	"AWS::Cognito::UserPoolClient":             "aws_cognito_user_pool_client",
	"AWS::Cognito::UserPoolDomain":             "aws_cognito_user_pool_domain",
	"AWS::Cognito::UserPoolIdentityProvider":   "aws_cognito_identity_provider",
	"AWS::Cognito::UserPoolResourceServer":     "aws_cognito_resource_server",
	"AWS::Cognito::UserPoolGroup":              "aws_cognito_user_group",
	"AWS::Cognito::IdentityPoolRoleAttachment": "aws_cognito_identity_pool_roles_attachment",

	"AWS::Glue::Connection":                    "aws_glue_connection",
	"AWS::Glue::Classifier":                    "aws_glue_classifier",
	"AWS::Glue::SecurityConfiguration":         "aws_glue_security_configuration",
	"AWS::Glue::DataCatalogEncryptionSettings": "aws_glue_data_catalog_encryption_settings",
	"AWS::Glue::DevEndpoint":                   "aws_glue_dev_endpoint",

	// aws_securityhub_member, aws_securityhub_action_target, and
	// aws_securityhub_organization_admin_account have NO CloudFormation
	// resource type at all (verified 403 for "aws-securityhub-member.json",
	// "aws-securityhub-actiontarget.json", and
	// "aws-securityhub-organizationadminaccount.json" against the schema
	// registry) -- CloudFormation simply cannot author these. Terraform/
	// Pulumi only.
	"AWS::SecurityHub::Standard":            "aws_securityhub_standards_subscription",
	"AWS::SecurityHub::Insight":             "aws_securityhub_insight",
	"AWS::SecurityHub::FindingAggregator":   "aws_securityhub_finding_aggregator",
	"AWS::SecurityHub::ProductSubscription": "aws_securityhub_product_subscription",

	"AWS::SageMaker::NotebookInstanceLifecycleConfig": "aws_sagemaker_notebook_instance_lifecycle_configuration",
	"AWS::SageMaker::CodeRepository":                  "aws_sagemaker_code_repository",
	"AWS::SageMaker::FeatureGroup":                    "aws_sagemaker_feature_group",
	"AWS::SageMaker::App":                             "aws_sagemaker_app",
	"AWS::SageMaker::AppImageConfig":                  "aws_sagemaker_app_image_config",
	"AWS::SageMaker::Image":                           "aws_sagemaker_image",
	"AWS::SageMaker::ImageVersion":                    "aws_sagemaker_image_version",

	// ── Round 15 ──────────────────────────────────────────────────────────────
	// SecurityHub central-configuration and V2/OCSF resources. Verified 200
	// against the schema registry for each; typeName read back from the
	// schema JSON itself, not assumed from the resource name.
	// aws_securityhub_invite_accepter, aws_securityhub_standards_control_association
	// have NO CloudFormation resource type (verified 403 for
	// "aws-securityhub-standardscontrolassociation.json"; there is no
	// invite-accepter equivalent schema file at all) -- CloudFormation
	// cannot author cross-account invitation acceptance or the newer
	// per-control association resource. Terraform/Pulumi only.
	"AWS::SecurityHub::AutomationRule":            "aws_securityhub_automation_rule",
	"AWS::SecurityHub::ConfigurationPolicy":       "aws_securityhub_configuration_policy",
	"AWS::SecurityHub::PolicyAssociation":         "aws_securityhub_configuration_policy_association",
	"AWS::SecurityHub::OrganizationConfiguration": "aws_securityhub_organization_configuration",
	"AWS::SecurityHub::SecurityControl":           "aws_securityhub_standards_control",
	"AWS::SecurityHub::HubV2":                     "aws_securityhub_account_v2",
	"AWS::SecurityHub::AggregatorV2":              "aws_securityhub_aggregator_v2",
	"AWS::SecurityHub::AutomationRuleV2":          "aws_securityhub_automation_rule_v2",
	"AWS::SecurityHub::ConnectorV2":               "aws_securityhub_connector_v2",
	// aws_securityhub_feature_v2 has NO distinct CloudFormation resource type
	// either (verified 403 for "aws-securityhub-featurev2.json") --
	// CloudFormation manages feature toggles only as a property, if at all.

	// KMS sub-resources. aws_kms_key_policy, aws_kms_external_key,
	// aws_kms_replica_key, and aws_kms_replica_external_key all model
	// something CloudFormation folds into AWS::KMS::Key's own properties
	// (KeyPolicy inline; Origin=EXTERNAL for external keys;
	// MultiRegionConfiguration/PrimaryKeyArn for replicas) -- there is no
	// separate CFN resource type for any of them, and "AWS::KMS::Key" is
	// already taken by aws_kms_key above. Terraform/Pulumi only.

	// ECR/ECR Public sub-resources. aws_ecr_repository_policy is inline
	// "RepositoryPolicyText" on AWS::ECR::Repository (already taken);
	// aws_ecrpublic_repository_policy is likewise folded into
	// AWS::ECR::PublicRepository (already taken, see above) -- verified 403
	// for both "aws-ecr-publicrepositorypolicy.json" and
	// "aws-ecrpublic-repositorypolicy.json". Terraform/Pulumi only for both.
	"AWS::ECR::PullThroughCacheRule":          "aws_ecr_pull_through_cache_rule",
	"AWS::ECR::RegistryScanningConfiguration": "aws_ecr_registry_scanning_configuration",
	"AWS::ECR::ReplicationConfiguration":      "aws_ecr_replication_configuration",

	// EFS sub-resources. Verified 403 for both
	// "aws-efs-filesystempolicy.json" and "aws-efs-replicationconfiguration.json"
	// -- CloudFormation has no distinct resource type for either; a file
	// system's policy and replication configuration are both out of CFN's
	// reach here. Terraform/Pulumi only.

	// CloudWatch Logs / EventBridge sub-resources.
	"AWS::Logs::ResourcePolicy": "aws_cloudwatch_log_resource_policy",
	"AWS::Logs::Destination":    "aws_cloudwatch_log_destination",
	// aws_cloudwatch_log_destination_policy is inline "DestinationPolicy" on
	// AWS::Logs::Destination (already taken above) -- verified 403 for
	// "aws-logs-destinationpolicy.json". Terraform/Pulumi only.
	"AWS::Events::EventBusPolicy": "aws_cloudwatch_event_bus_policy",
	"AWS::Events::Archive":        "aws_cloudwatch_event_archive",
	"AWS::Events::Connection":     "aws_cloudwatch_event_connection",

	// ── Round 16 ──────────────────────────────────────────────────────────────
	// AWS Config aggregation/organization/remediation. All verified 200
	// against the schema registry except the three organization-rule
	// variants and retention configuration.
	"AWS::Config::ConfigurationAggregator":  "aws_config_configuration_aggregator",
	"AWS::Config::AggregationAuthorization": "aws_config_aggregate_authorization",
	"AWS::Config::RemediationConfiguration": "aws_config_remediation_configuration",
	// CloudFormation has exactly ONE resource type,
	// AWS::Config::OrganizationConfigRule, covering all three Terraform
	// resources below (managed/custom/custom-policy) -- verified 200 with
	// typeName "AWS::Config::OrganizationConfigRule" and no separate schema
	// file per variant. Mapped to the managed-rule Terraform type as the
	// canonical choice; this is safe because all three call the identical
	// underlying config:PutOrganizationConfigRule/
	// DeleteOrganizationConfigRule actions (see Mappings comment), so the
	// generated policy is correct regardless of which Terraform resource a
	// given CFN template's rule would have been authored as.
	"AWS::Config::OrganizationConfigRule": "aws_config_organization_managed_rule",
	// aws_config_retention_configuration has NO CloudFormation resource
	// type (verified 403 for "aws-config-retentionconfiguration.json") --
	// CloudFormation cannot manage the account-wide config-history
	// retention period. Terraform/Pulumi only.

	// Step Functions alias.
	"AWS::StepFunctions::StateMachineAlias": "aws_sfn_alias",

	// WAFv2 sub-resources. aws_wafv2_api_key has NO CloudFormation resource
	// type (verified 403 for "aws-wafv2-apikey.json") -- CloudFormation
	// cannot mint CAPTCHA/Challenge API keys. Terraform/Pulumi only.
	"AWS::WAFv2::IPSet":             "aws_wafv2_ip_set",
	"AWS::WAFv2::RegexPatternSet":   "aws_wafv2_regex_pattern_set",
	"AWS::WAFv2::WebACLAssociation": "aws_wafv2_web_acl_association",
	// The real CFN typeName is "AWS::WAFv2::LoggingConfiguration", not
	// "...WebACLLoggingConfiguration" -- confirmed by reading the typeName
	// field back from the schema JSON itself rather than assuming it from
	// the Terraform resource name.
	"AWS::WAFv2::LoggingConfiguration": "aws_wafv2_web_acl_logging_configuration",
	// aws_wafv2_web_acl_rule and aws_wafv2_web_acl_rule_group_association
	// have NO CloudFormation resource type either (verified 403 for both
	// "aws-wafv2-webaclrule.json" and
	// "aws-wafv2-webaclrulegroupassociation.json") -- CloudFormation
	// authors a Web ACL's rules as an inline "Rules" property on
	// AWS::WAFv2::WebACL (already taken), it has no way to manage a single
	// rule in place. Terraform/Pulumi only for both.

	// Transit Gateway sub-resources. aws_ec2_transit_gateway_
	// peering_attachment_accepter and aws_ec2_transit_gateway_
	// vpc_attachment_accepter have NO CloudFormation resource type (verified
	// 403 for "aws-ec2-transitgatewaypeeringattachmentaccepter.json" and
	// "aws-ec2-transitgatewayvpcattachmentaccepter.json") -- CloudFormation
	// has no separate "accept a pending attachment" resource; it relies on
	// AutoAcceptSharedAttachments on the Transit Gateway itself instead.
	// Terraform/Pulumi only for both.
	"AWS::EC2::TransitGatewayPeeringAttachment":          "aws_ec2_transit_gateway_peering_attachment",
	"AWS::EC2::TransitGatewayRouteTableAssociation":      "aws_ec2_transit_gateway_route_table_association",
	"AWS::EC2::TransitGatewayRouteTablePropagation":      "aws_ec2_transit_gateway_route_table_propagation",
	"AWS::EC2::TransitGatewayMulticastDomain":            "aws_ec2_transit_gateway_multicast_domain",
	"AWS::EC2::TransitGatewayMulticastDomainAssociation": "aws_ec2_transit_gateway_multicast_domain_association",
	"AWS::EC2::TransitGatewayConnect":                    "aws_ec2_transit_gateway_connect",
	"AWS::EC2::TransitGatewayConnectPeer":                "aws_ec2_transit_gateway_connect_peer",

	// Direct Connect. aws_dx_gateway_association_proposal, aws_dx_bgp_peer,
	// aws_dx_connection_association, and aws_dx_connection_confirmation all
	// have NO CloudFormation resource type (verified 403 for
	// "aws-directconnect-directconnectgatewayassociationproposal.json",
	// "aws-directconnect-bgppeer.json", and no schema file exists for a
	// connection/LAG association or hosted-connection confirmation either)
	// -- these are manual cross-account/console-driven workflows
	// CloudFormation does not model. Terraform/Pulumi only for all four.
	"AWS::DirectConnect::DirectConnectGateway":            "aws_dx_gateway",
	"AWS::DirectConnect::DirectConnectGatewayAssociation": "aws_dx_gateway_association",
	"AWS::DirectConnect::PrivateVirtualInterface":         "aws_dx_private_virtual_interface",
	"AWS::DirectConnect::PublicVirtualInterface":          "aws_dx_public_virtual_interface",
	"AWS::DirectConnect::TransitVirtualInterface":         "aws_dx_transit_virtual_interface",
	"AWS::DirectConnect::Lag":                             "aws_dx_lag",

	// Round 17: RDS Proxy. aws_db_proxy_target has NO CloudFormation
	// resource type (verified 403 for "aws-rds-dbproxytarget.json") --
	// targets are registered inline via the "TargetGroupName" +
	// "DBInstanceIdentifiers"/"DBClusterIdentifiers" properties of
	// AWS::RDS::DBProxyTargetGroup itself, not a standalone resource.
	// aws_rds_cluster_instance, aws_rds_cluster_endpoint, and
	// aws_rds_cluster_role_association/aws_db_instance_role_association
	// also have no CFN equivalent: cluster member instances use the SAME
	// AWS::RDS::DBInstance type already mapped to aws_db_instance above (no
	// distinct CFN type to key on), cluster endpoints have no CFN resource
	// (verified 403 for "aws-rds-dbclusterendpoint.json"), and role
	// associations are modeled inline via DBCluster/DBInstance's
	// "AssociatedRoles" property, not a standalone resource. Terraform/
	// Pulumi only for all of these. aws_rds_reserved_instance also has no
	// CFN equivalent -- reserved-instance purchases aren't modeled in CFN.
	"AWS::RDS::DBProxy":            "aws_db_proxy",
	"AWS::RDS::DBProxyEndpoint":    "aws_db_proxy_endpoint",
	"AWS::RDS::DBProxyTargetGroup": "aws_db_proxy_default_target_group",

	// Round 17: Lambda sub-resources. aws_lambda_function_recursion_config,
	// aws_lambda_runtime_management_config, aws_lambda_function_scaling_config,
	// and aws_lambda_invocation all have NO CloudFormation resource type
	// (verified 403 for "aws-lambda-functionrecursionconfig.json",
	// "aws-lambda-runtimemanagementconfig.json", and
	// "aws-lambda-functionscalingconfig.json"; aws_lambda_invocation is a
	// Terraform/Pulumi-only meta-resource that just calls the Invoke API,
	// it has no underlying AWS resource to model). The first two are set
	// inline via AWS::Lambda::Function properties instead of standalone
	// resources. Terraform/Pulumi only for all four.
	"AWS::Lambda::LayerVersionPermission": "aws_lambda_layer_version_permission",
	"AWS::Lambda::EventInvokeConfig":      "aws_lambda_function_event_invoke_config",
	"AWS::Lambda::CapacityProvider":       "aws_lambda_capacity_provider",

	// Round 17: API Gateway v2 sub-resources.
	"AWS::ApiGatewayV2::ApiMapping":          "aws_apigatewayv2_api_mapping",
	"AWS::ApiGatewayV2::Deployment":          "aws_apigatewayv2_deployment",
	"AWS::ApiGatewayV2::Model":               "aws_apigatewayv2_model",
	"AWS::ApiGatewayV2::IntegrationResponse": "aws_apigatewayv2_integration_response",
	"AWS::ApiGatewayV2::RouteResponse":       "aws_apigatewayv2_route_response",
	"AWS::ApiGatewayV2::RoutingRule":         "aws_apigatewayv2_routing_rule",

	// Round 17: ElastiCache / MemoryDB sub-resources.
	// aws_elasticache_reserved_cache_node (a reserved-node purchase) and
	// aws_elasticache_user_group_association (modeled inline via UserGroup's
	// "UserIds" property) have NO CloudFormation resource type. Terraform/
	// Pulumi only for both.
	"AWS::ElastiCache::GlobalReplicationGroup": "aws_elasticache_global_replication_group",
	"AWS::MemoryDB::ACL":                       "aws_memorydb_acl",
	"AWS::MemoryDB::ParameterGroup":            "aws_memorydb_parameter_group",
	"AWS::MemoryDB::SubnetGroup":               "aws_memorydb_subnet_group",
	"AWS::MemoryDB::User":                      "aws_memorydb_user",

	// Round 18: RDS/DocumentDB/Neptune sub-resources. Snapshot and
	// snapshot-copy resources (aws_db_snapshot, aws_db_snapshot_copy,
	// aws_db_cluster_snapshot, aws_rds_cluster_snapshot_copy) all have NO
	// CloudFormation resource type EXCEPT the plain instance snapshot
	// (verified 200 for "aws-rds-dbsnapshot.json" but 403 for
	// "aws-rds-dbclustersnapshot.json", "aws-rds-dbsnapshotcopy.json", and
	// "aws-rds-dbclustersnapshotcopy.json") -- CFN simply doesn't model
	// cluster snapshots or copy-a-snapshot as standalone resources.
	// aws_rds_export_task (verified 403 for "aws-rds-exporttask.json") and
	// aws_rds_cluster_activity_stream also have no CFN equivalent -- both
	// are start/stop action resources with no persistent CFN-managed state.
	// aws_neptune_cluster_endpoint and aws_neptune_cluster_snapshot also
	// have no CFN equivalent (verified 403 for
	// "aws-neptune-dbclusterendpoint.json" and
	// "aws-neptune-dbclustersnapshot.json"); aws_docdb_cluster_snapshot is
	// the same story (403 for "aws-docdb-dbclustersnapshot.json").
	// Terraform/Pulumi only for all of the above.
	"AWS::RDS::DBSnapshot":   "aws_db_snapshot",
	"AWS::RDS::DBShardGroup": "aws_rds_shard_group",

	"AWS::DocDB::DBClusterParameterGroup": "aws_docdb_cluster_parameter_group",
	"AWS::DocDB::EventSubscription":       "aws_docdb_event_subscription",
	"AWS::DocDB::GlobalCluster":           "aws_docdb_global_cluster",
	"AWS::DocDBElastic::Cluster":          "aws_docdbelastic_cluster",

	"AWS::Neptune::DBClusterParameterGroup": "aws_neptune_cluster_parameter_group",
	"AWS::Neptune::DBParameterGroup":        "aws_neptune_parameter_group",
	"AWS::Neptune::DBSubnetGroup":           "aws_neptune_subnet_group",
	"AWS::Neptune::EventSubscription":       "aws_neptune_event_subscription",
	"AWS::Neptune::GlobalCluster":           "aws_neptune_global_cluster",

	// Round 18: CloudFront sub-resources. aws_cloudfront_field_level_encryption_config
	// and aws_cloudfront_field_level_encryption_profile have NO CloudFormation
	// resource type (verified 403 for
	// "aws-cloudfront-fieldlevelencryptionconfig.json",
	// "aws-cloudfront-fieldlevelencryptionprofile.json", and
	// "aws-cloudfront-fieldlevelencryption.json") -- field-level encryption
	// is Terraform/Pulumi only, not CFN-manageable.
	"AWS::CloudFront::CloudFrontOriginAccessIdentity": "aws_cloudfront_origin_access_identity",
	"AWS::CloudFront::KeyGroup":                       "aws_cloudfront_key_group",
	"AWS::CloudFront::PublicKey":                      "aws_cloudfront_public_key",
	"AWS::CloudFront::RealtimeLogConfig":              "aws_cloudfront_realtime_log_config",
	"AWS::CloudFront::MonitoringSubscription":         "aws_cloudfront_monitoring_subscription",
	"AWS::CloudFront::KeyValueStore":                  "aws_cloudfront_key_value_store",
	"AWS::CloudFront::ContinuousDeploymentPolicy":     "aws_cloudfront_continuous_deployment_policy",

	// Round 19: Route53 core + Resolver singleton configs.
	// aws_route53_delegation_set, aws_route53_vpc_association_authorization,
	// aws_route53_zone_association, aws_route53_cidr_location, and
	// aws_route53_records_exclusive have NO CloudFormation resource type at
	// all (verified 403 for "aws-route53-delegationset.json",
	// "aws-route53-vpcassociationauthorization.json",
	// "aws-route53-hostedzonevpcassociation.json" -- VPC association is only
	// exposed via the HostedZoneConfig's VPCs property on
	// AWS::Route53::HostedZone -- and there's no per-CIDR-location or
	// "exclusive records" resource type either). Terraform/Pulumi only for
	// all five.
	"AWS::Route53::DNSSEC":                       "aws_route53_hosted_zone_dnssec",
	"AWS::Route53::KeySigningKey":                "aws_route53_key_signing_key",
	"AWS::Route53Resolver::ResolverConfig":       "aws_route53_resolver_config",
	"AWS::Route53Resolver::ResolverDNSSECConfig": "aws_route53_resolver_dnssec_config",
	"AWS::Route53Resolver::FirewallConfig":       "aws_route53_resolver_firewall_config",

	// Round 19: SNS / SQS sub-resources.
	// aws_sns_platform_application, aws_sns_sms_preferences, and
	// aws_sns_topic_data_protection_policy have NO CloudFormation resource
	// type (verified 403 for "aws-sns-platformapplication.json",
	// "aws-sns-smspreferences.json", "aws-sns-topicdataprotectionpolicy.json").
	// The SQS redrive policy/redrive-allow-policy resources are likewise
	// Terraform/Pulumi-only -- CloudFormation only exposes RedrivePolicy and
	// RedriveAllowPolicy as properties on AWS::SQS::Queue itself, never as
	// standalone resource types. Terraform/Pulumi only for all five.

	// Round 19: IoT Core sub-resources.
	// aws_iot_thing_group_membership has NO CloudFormation resource type
	// (verified 403 for "aws-iot-thinggroupmembership.json") -- membership is
	// Terraform/Pulumi only.
	"AWS::IoT::BillingGroup":         "aws_iot_billing_group",
	"AWS::IoT::CACertificate":        "aws_iot_ca_certificate",
	"AWS::IoT::ThingGroup":           "aws_iot_thing_group",
	"AWS::IoT::TopicRuleDestination": "aws_iot_topic_rule_destination",

	// Round 19: Athena sub-resources.
	"AWS::Athena::DataCatalog":         "aws_athena_data_catalog",
	"AWS::Athena::NamedQuery":          "aws_athena_named_query",
	"AWS::Athena::PreparedStatement":   "aws_athena_prepared_statement",
	"AWS::Athena::CapacityReservation": "aws_athena_capacity_reservation",

	// Round 19: Glue sub-resources.
	// aws_glue_resource_policy (catalog-wide singleton) has NO CloudFormation
	// resource type (verified 403 for "aws-glue-resourcepolicy.json").
	// Terraform/Pulumi only.
	"AWS::Glue::UserDefinedFunction": "aws_glue_user_defined_function",
	"AWS::Glue::MLTransform":         "aws_glue_ml_transform",
	"AWS::Glue::DataQualityRuleset":  "aws_glue_data_quality_ruleset",

	// Round 20: S3 bucket configuration sub-resources and DynamoDB
	// sub-resources have NO dedicated CloudFormation resource types.
	// - Every S3 knob (ACL, lifecycle, logging, notification, CORS, website,
	//   SSE, ownership controls, replication, acceleration, request payment,
	//   object lock, intelligent tiering, analytics, metrics, inventory) is
	//   still an inline property of AWS::S3::Bucket in CloudFormation, never
	//   its own type. aws_s3_account_public_access_block and aws_s3_object_copy
	//   have no CFN equivalent either.
	// - DynamoDB: AWS::DynamoDB::GlobalTable is the v2-style global table,
	//   which corresponds to aws_dynamodb_table's replica blocks (already
	//   mapped), NOT the legacy aws_dynamodb_global_table. Resource policy,
	//   table items, Kinesis streaming destination, contributor insights,
	//   table replica and standalone GSI are all inline properties of
	//   AWS::DynamoDB::Table/GlobalTable or have no CFN model at all.
	// Terraform/Pulumi only for the entire Round 20 batch.

	// Round 21: CloudWatch Logs / EventBridge / CloudWatch metrics / ECS /
	// EC2 sub-resources. typeName strings verified against the live
	// CloudFormation schema registry.
	"AWS::Logs::LogStream":           "aws_cloudwatch_log_stream",
	"AWS::Logs::AccountPolicy":       "aws_cloudwatch_log_account_policy",
	"AWS::Logs::Delivery":            "aws_cloudwatch_log_delivery",
	"AWS::Logs::DeliverySource":      "aws_cloudwatch_log_delivery_source",
	"AWS::Logs::DeliveryDestination": "aws_cloudwatch_log_delivery_destination",
	"AWS::Logs::Transformer":         "aws_cloudwatch_log_transformer",
	// No CFN resource type for aws_cloudwatch_log_data_protection_policy
	// (inline DataProtectionPolicy on AWS::Logs::LogGroup),
	// aws_cloudwatch_log_delivery_destination_policy (inline on
	// AWS::Logs::DeliveryDestination), aws_cloudwatch_log_index_policy,
	// aws_cloudwatch_log_storage_tier_policy, aws_cloudwatch_log_anomaly_detector
	// or aws_cloudwatch_query_definition -- Terraform/Pulumi only.

	"AWS::CloudWatch::MetricStream": "aws_cloudwatch_metric_stream",

	"AWS::Events::ApiDestination": "aws_cloudwatch_event_api_destination",
	"AWS::Events::Endpoint":       "aws_cloudwatch_event_endpoint",
	// aws_cloudwatch_event_permission has no CFN type of its own:
	// AWS::Events::EventBusPolicy is already mapped to the newer
	// aws_cloudwatch_event_bus_policy above; the two overlap.

	"AWS::ECS::ClusterCapacityProviderAssociations": "aws_ecs_cluster_capacity_providers",
	"AWS::ECS::TaskSet":                             "aws_ecs_task_set",
	// aws_ecs_account_setting_default (account-wide singleton) has no CFN type.

	"AWS::EC2::PrefixList":              "aws_ec2_managed_prefix_list",
	"AWS::EC2::Host":                    "aws_ec2_host",
	"AWS::EC2::InstanceConnectEndpoint": "aws_ec2_instance_connect_endpoint",
	// aws_ec2_managed_prefix_list_entry (inline Entries on AWS::EC2::PrefixList),
	// aws_ec2_serial_console_access, aws_ec2_instance_metadata_defaults and
	// aws_ec2_image_block_public_access (account/region singletons) have no
	// CFN resource type.

	// Round 22: Redshift sub-resources. typeName strings verified against
	// the live CloudFormation schema registry -- only these 8 of the round's
	// 27 types have a CFN resource type.
	"AWS::Redshift::ClusterParameterGroup": "aws_redshift_parameter_group",
	"AWS::Redshift::ClusterSubnetGroup":    "aws_redshift_subnet_group",
	"AWS::Redshift::SnapshotSchedule":      "aws_redshift_snapshot_schedule",
	"AWS::Redshift::ScheduledAction":       "aws_redshift_scheduled_action",
	"AWS::Redshift::EventSubscription":     "aws_redshift_event_subscription",
	"AWS::Redshift::EndpointAccess":        "aws_redshift_endpoint_access",
	"AWS::Redshift::EndpointAuthorization": "aws_redshift_endpoint_authorization",
	"AWS::Redshift::Integration":           "aws_redshift_integration",
	// The other Redshift round-22 types (usage limit, snapshot copy grant,
	// authentication profile, HSM cert/config, resource policy, cluster IAM
	// roles, cluster snapshot, logging, snapshot copy, data-share
	// authorization/consumer association, partner, IDC application) and the
	// entire Redshift-Serverless / Redshift-Data set have no CloudFormation
	// resource type -- verified 403 for the ones with a plausible schema
	// name. Terraform/Pulumi only.

	// Round 23: Lightsail sub-resources. typeName strings verified against
	// the live CloudFormation schema registry -- 8 of the round's 20
	// Lightsail types have a CFN resource type.
	"AWS::Lightsail::Bucket":                     "aws_lightsail_bucket",
	"AWS::Lightsail::Certificate":                "aws_lightsail_certificate",
	"AWS::Lightsail::Disk":                       "aws_lightsail_disk",
	"AWS::Lightsail::Distribution":               "aws_lightsail_distribution",
	"AWS::Lightsail::Domain":                     "aws_lightsail_domain",
	"AWS::Lightsail::LoadBalancer":               "aws_lightsail_lb",
	"AWS::Lightsail::LoadBalancerTlsCertificate": "aws_lightsail_lb_certificate",
	"AWS::Lightsail::StaticIp":                   "aws_lightsail_static_ip",
	// aws_lightsail_bucket_access_key, _bucket_resource_access,
	// _container_service_deployment_version, _disk_attachment, _domain_entry,
	// _instance_public_ports, _key_pair, _lb_attachment,
	// _lb_certificate_attachment, _lb_https_redirection_policy and
	// _lb_stickiness_policy have no CFN resource type (403-verified for the
	// plausible names). Terraform/Pulumi only.

	// Round 23: SageMaker sub-resources.
	"AWS::SageMaker::Workteam":              "aws_sagemaker_workteam",
	"AWS::SageMaker::Workforce":             "aws_sagemaker_workforce",
	"AWS::SageMaker::HumanTaskUi":           "aws_sagemaker_human_task_ui",
	"AWS::SageMaker::MonitoringSchedule":    "aws_sagemaker_monitoring_schedule",
	"AWS::SageMaker::StudioLifecycleConfig": "aws_sagemaker_studio_lifecycle_config",
	"AWS::SageMaker::Space":                 "aws_sagemaker_space",
	"AWS::SageMaker::MlflowTrackingServer":  "aws_sagemaker_mlflow_tracking_server",
	"AWS::SageMaker::Hub":                   "aws_sagemaker_hub",
	// aws_sagemaker_flow_definition (403) and
	// aws_sagemaker_model_package_group_policy (inline on
	// AWS::SageMaker::ModelPackageGroup) have no CFN resource type.

	// Round 24: QuickSight sub-resources. typeName strings verified against
	// the live CloudFormation schema registry -- 7 of the round's 22
	// QuickSight types have a CFN resource type.
	"AWS::QuickSight::Analysis":          "aws_quicksight_analysis",
	"AWS::QuickSight::Folder":            "aws_quicksight_folder",
	"AWS::QuickSight::Template":          "aws_quicksight_template",
	"AWS::QuickSight::Theme":             "aws_quicksight_theme",
	"AWS::QuickSight::VPCConnection":     "aws_quicksight_vpc_connection",
	"AWS::QuickSight::RefreshSchedule":   "aws_quicksight_refresh_schedule",
	"AWS::QuickSight::CustomPermissions": "aws_quicksight_custom_permissions",
	// account_settings, account_subscription, folder_membership, group,
	// group_membership, iam_policy_assignment, ingestion, ip_restriction,
	// key_registration, namespace, role_custom_permission, role_membership,
	// template_alias, user and user_custom_permission have no CFN resource
	// type (403-verified for the plausible names). Terraform/Pulumi only.

	// Round 25: App Mesh (all 7 core types have a CFN resource type).
	"AWS::AppMesh::Mesh":           "aws_appmesh_mesh",
	"AWS::AppMesh::GatewayRoute":   "aws_appmesh_gateway_route",
	"AWS::AppMesh::Route":          "aws_appmesh_route",
	"AWS::AppMesh::VirtualGateway": "aws_appmesh_virtual_gateway",
	"AWS::AppMesh::VirtualNode":    "aws_appmesh_virtual_node",
	"AWS::AppMesh::VirtualRouter":  "aws_appmesh_virtual_router",
	"AWS::AppMesh::VirtualService": "aws_appmesh_virtual_service",

	// Round 25: VPC Lattice sub-resources. Note the CFN namespace is
	// "AWS::VpcLattice::*" (mixed case), not "VPCLattice".
	"AWS::VpcLattice::AccessLogSubscription":             "aws_vpclattice_access_log_subscription",
	"AWS::VpcLattice::AuthPolicy":                        "aws_vpclattice_auth_policy",
	"AWS::VpcLattice::ResourcePolicy":                    "aws_vpclattice_resource_policy",
	"AWS::VpcLattice::ResourceConfiguration":             "aws_vpclattice_resource_configuration",
	"AWS::VpcLattice::ResourceGateway":                   "aws_vpclattice_resource_gateway",
	"AWS::VpcLattice::ServiceNetworkResourceAssociation": "aws_vpclattice_service_network_resource_association",
	"AWS::VpcLattice::ServiceNetworkServiceAssociation":  "aws_vpclattice_service_network_service_association",
	"AWS::VpcLattice::ServiceNetworkVpcAssociation":      "aws_vpclattice_service_network_vpc_association",
	// aws_vpclattice_domain_verification has no CFN resource type (403).

	// Round 25: EC2 traffic mirroring (all 4 types have a CFN resource type).
	"AWS::EC2::TrafficMirrorFilter":     "aws_ec2_traffic_mirror_filter",
	"AWS::EC2::TrafficMirrorFilterRule": "aws_ec2_traffic_mirror_filter_rule",
	"AWS::EC2::TrafficMirrorSession":    "aws_ec2_traffic_mirror_session",
	"AWS::EC2::TrafficMirrorTarget":     "aws_ec2_traffic_mirror_target",

	// Round 26: Cloud WAN / Network Manager. 10 of the round's 16
	// NetworkManager types have a CFN resource type.
	"AWS::NetworkManager::ConnectAttachment":                  "aws_networkmanager_connect_attachment",
	"AWS::NetworkManager::ConnectPeer":                        "aws_networkmanager_connect_peer",
	"AWS::NetworkManager::LinkAssociation":                    "aws_networkmanager_link_association",
	"AWS::NetworkManager::SiteToSiteVpnAttachment":            "aws_networkmanager_site_to_site_vpn_attachment",
	"AWS::NetworkManager::TransitGatewayPeering":              "aws_networkmanager_transit_gateway_peering",
	"AWS::NetworkManager::TransitGatewayRegistration":         "aws_networkmanager_transit_gateway_registration",
	"AWS::NetworkManager::TransitGatewayRouteTableAttachment": "aws_networkmanager_transit_gateway_route_table_attachment",
	"AWS::NetworkManager::VpcAttachment":                      "aws_networkmanager_vpc_attachment",
	"AWS::NetworkManager::CustomerGatewayAssociation":         "aws_networkmanager_customer_gateway_association",
	"AWS::NetworkManager::DirectConnectGatewayAttachment":     "aws_networkmanager_dx_gateway_attachment",
	// attachment_accepter, attachment_routing_policy_label, connection,
	// core_network_policy_attachment (inline on AWS::NetworkManager::CoreNetwork),
	// prefix_list_association and transit_gateway_connect_peer_association
	// have no CFN resource type. Terraform/Pulumi only.

	// Round 26: EC2 Transit Gateway (remaining sub-resources). 3 of the
	// round's 9 have a CFN resource type.
	"AWS::EC2::TransitGatewayMulticastGroupMember": "aws_ec2_transit_gateway_multicast_group_member",
	"AWS::EC2::TransitGatewayMulticastGroupSource": "aws_ec2_transit_gateway_multicast_group_source",
	"AWS::EC2::TransitGatewayPolicyTable":          "aws_ec2_transit_gateway_policy_table",
	// The default-route-table association/propagation are inline options on
	// AWS::EC2::TransitGateway; metering policy (+ entry), policy-table
	// association and prefix-list reference have no CFN type. TF/Pulumi only.

	// Round 27: SageMaker (remaining) -- 4 of 12 have a CFN resource type.
	"AWS::SageMaker::Device":                   "aws_sagemaker_device",
	"AWS::SageMaker::DeviceFleet":              "aws_sagemaker_device_fleet",
	"AWS::SageMaker::ModelCard":                "aws_sagemaker_model_card",
	"AWS::SageMaker::DataQualityJobDefinition": "aws_sagemaker_data_quality_job_definition",
	// algorithm, hub_content_reference, hyper_parameter_tuning_job,
	// labeling_job, mlflow_app, model_card_export_job,
	// servicecatalog_portfolio_status and training_job have no CFN type.

	// Round 27: Amazon Bedrock -- NONE of the round's 6 Bedrock types have a
	// CloudFormation resource type (403-verified). Terraform/Pulumi only.

	// Round 27: Glue -- 2 of 4 have a CFN resource type.
	"AWS::Glue::Partition": "aws_glue_partition",
	"AWS::Glue::Catalog":   "aws_glue_catalog",
	// catalog_table_optimizer and partition_index have no CFN type.

	// Round 28: SSM family. 10 of the round's 14 types have a CFN resource
	// type.
	"AWS::SSM::MaintenanceWindowTarget":        "aws_ssm_maintenance_window_target",
	"AWS::SSM::MaintenanceWindowTask":          "aws_ssm_maintenance_window_task",
	"AWS::SSM::ResourceDataSync":               "aws_ssm_resource_data_sync",
	"AWS::SSMContacts::Contact":                "aws_ssmcontacts_contact",
	"AWS::SSMContacts::ContactChannel":         "aws_ssmcontacts_contact_channel",
	"AWS::SSMContacts::Plan":                   "aws_ssmcontacts_plan",
	"AWS::SSMContacts::Rotation":               "aws_ssmcontacts_rotation",
	"AWS::SSMIncidents::ReplicationSet":        "aws_ssmincidents_replication_set",
	"AWS::SSMIncidents::ResponsePlan":          "aws_ssmincidents_response_plan",
	"AWS::SSMQuickSetup::ConfigurationManager": "aws_ssmquicksetup_configuration_manager",
	// aws_ssm_activation, aws_ssm_default_patch_baseline (AWS::SSM::PatchBaseline
	// maps to the existing aws_ssm_patch_baseline, a different resource) and
	// aws_ssm_patch_group have no CFN resource type. Terraform/Pulumi only.

	// Round 29: Amazon Connect -- 10 of the round's 15 types have a CFN
	// resource type.
	"AWS::Connect::ContactFlowModule":     "aws_connect_contact_flow_module",
	"AWS::Connect::HoursOfOperation":      "aws_connect_hours_of_operation",
	"AWS::Connect::InstanceStorageConfig": "aws_connect_instance_storage_config",
	"AWS::Connect::PhoneNumber":           "aws_connect_phone_number",
	"AWS::Connect::Queue":                 "aws_connect_queue",
	"AWS::Connect::QuickConnect":          "aws_connect_quick_connect",
	"AWS::Connect::RoutingProfile":        "aws_connect_routing_profile",
	"AWS::Connect::SecurityProfile":       "aws_connect_security_profile",
	"AWS::Connect::User":                  "aws_connect_user",
	"AWS::Connect::UserHierarchyGroup":    "aws_connect_user_hierarchy_group",
	// bot_association, lambda_function_association,
	// phone_number_contact_flow_association, user_hierarchy_structure and
	// vocabulary have no CFN resource type. Terraform/Pulumi only.

	// Round 29: AWS AppConfig -- all 6 have a CFN resource type.
	"AWS::AppConfig::ConfigurationProfile":       "aws_appconfig_configuration_profile",
	"AWS::AppConfig::Deployment":                 "aws_appconfig_deployment",
	"AWS::AppConfig::DeploymentStrategy":         "aws_appconfig_deployment_strategy",
	"AWS::AppConfig::Extension":                  "aws_appconfig_extension",
	"AWS::AppConfig::ExtensionAssociation":       "aws_appconfig_extension_association",
	"AWS::AppConfig::HostedConfigurationVersion": "aws_appconfig_hosted_configuration_version",

	// Round 30: Cognito -- 6 of the round's 7 Cognito types have a CFN
	// resource type (all named "...Attachment" for the singleton ones).
	"AWS::Cognito::UserPoolUser":                        "aws_cognito_user",
	"AWS::Cognito::UserPoolUserToGroupAttachment":       "aws_cognito_user_in_group",
	"AWS::Cognito::UserPoolUICustomizationAttachment":   "aws_cognito_user_pool_ui_customization",
	"AWS::Cognito::UserPoolRiskConfigurationAttachment": "aws_cognito_risk_configuration",
	"AWS::Cognito::ManagedLoginBranding":                "aws_cognito_managed_login_branding",
	"AWS::Cognito::LogDeliveryConfiguration":            "aws_cognito_log_delivery_configuration",
	// aws_cognito_managed_user_pool_client and
	// aws_cognito_identity_pool_provider_principal_tag have no CFN type.

	// Round 30: DataZone -- 4 of the round's 8 types have a CFN resource
	// type.
	"AWS::DataZone::Environment":                       "aws_datazone_environment",
	"AWS::DataZone::EnvironmentProfile":                "aws_datazone_environment_profile",
	"AWS::DataZone::EnvironmentBlueprintConfiguration": "aws_datazone_environment_blueprint_configuration",
	"AWS::DataZone::UserProfile":                       "aws_datazone_user_profile",
	// asset_type, form_type, glossary and glossary_term have no CFN type.

	// Round 30: Amazon Managed Grafana -- NONE of the round's 6 Grafana
	// sub-resources have a CloudFormation resource type (only
	// AWS::Grafana::Workspace exists). Terraform/Pulumi only.

	// Round 31: MediaStore / MediaLive / IoT / Verified Permissions /
	// Verified Access / OAM / EventBridge Schemas / OpenSearch Ingestion.
	// 18 of the round's 27 types have a CloudFormation resource type.
	"AWS::MediaStore::Container":               "aws_media_store_container",
	"AWS::MediaLive::InputSecurityGroup":       "aws_medialive_input_security_group",
	"AWS::MediaLive::Multiplex":                "aws_medialive_multiplex",
	"AWS::MediaLive::Multiplexprogram":         "aws_medialive_multiplex_program", // note lower-case "program"
	"AWS::IoT::DomainConfiguration":            "aws_iot_domain_configuration",
	"AWS::IoT::Logging":                        "aws_iot_logging_options",
	"AWS::IoT::ThingPrincipalAttachment":       "aws_iot_thing_principal_attachment",
	"AWS::VerifiedPermissions::IdentitySource": "aws_verifiedpermissions_identity_source",
	"AWS::VerifiedPermissions::Policy":         "aws_verifiedpermissions_policy",
	"AWS::VerifiedPermissions::PolicyTemplate": "aws_verifiedpermissions_policy_template",
	"AWS::EC2::VerifiedAccessTrustProvider":    "aws_verifiedaccess_trust_provider",
	"AWS::Oam::Link":                           "aws_oam_link",
	"AWS::Oam::Sink":                           "aws_oam_sink",
	"AWS::EventSchemas::Discoverer":            "aws_schemas_discoverer",
	"AWS::EventSchemas::Registry":              "aws_schemas_registry",
	"AWS::EventSchemas::RegistryPolicy":        "aws_schemas_registry_policy",
	"AWS::EventSchemas::Schema":                "aws_schemas_schema",
	"AWS::OSIS::Pipeline":                      "aws_osis_pipeline",
	// No CFN type: aws_media_store_container_policy, aws_iot_event_configurations,
	// aws_iot_indexing_configuration, aws_verifiedpermissions_schema,
	// aws_verifiedaccess_instance_logging_configuration,
	// aws_verifiedaccess_instance_trust_provider_attachment, aws_oam_sink_policy,
	// aws_osis_pipeline_endpoint, aws_osis_resource_policy.

	// Round 32: Transfer Family / Network Firewall / Network Monitor /
	// Direct Connect hosted VIFs. 9 of the round's 27 types have a CFN type;
	// none of the Direct Connect hosted resources or Network Monitor do.
	"AWS::Transfer::Agreement":                         "aws_transfer_agreement",
	"AWS::Transfer::Certificate":                       "aws_transfer_certificate",
	"AWS::Transfer::Connector":                         "aws_transfer_connector",
	"AWS::Transfer::Profile":                           "aws_transfer_profile",
	"AWS::Transfer::WebApp":                            "aws_transfer_web_app",
	"AWS::Transfer::Workflow":                          "aws_transfer_workflow",
	"AWS::NetworkFirewall::LoggingConfiguration":       "aws_networkfirewall_logging_configuration",
	"AWS::NetworkFirewall::TLSInspectionConfiguration": "aws_networkfirewall_tls_inspection_configuration",
	"AWS::NetworkFirewall::VpcEndpointAssociation":     "aws_networkfirewall_vpc_endpoint_association",
	// No CFN type: aws_transfer_access, aws_transfer_host_key, aws_transfer_ssh_key,
	// aws_transfer_tag, aws_transfer_web_app_customization,
	// aws_networkfirewall_container_association,
	// aws_networkfirewall_firewall_transit_gateway_attachment_accepter,
	// aws_networkfirewall_resource_policy, and every Direct Connect hosted
	// VIF / connection / MACsec resource (CFN only has
	// AWS::DirectConnect::Connection for the non-hosted variant).

	// Round 33: GuardDuty / Macie / Detective / Security Lake. 15 of the
	// round's 29 types have a CFN type. Note the CFN prefix is "AWS::Macie::"
	// (no "2"), and AWS::Detective::MemberInvitation is the CFN spelling of
	// aws_detective_member.
	"AWS::GuardDuty::Filter":                    "aws_guardduty_filter",
	"AWS::GuardDuty::IPSet":                     "aws_guardduty_ipset",
	"AWS::GuardDuty::ThreatIntelSet":            "aws_guardduty_threatintelset",
	"AWS::GuardDuty::Member":                    "aws_guardduty_member",
	"AWS::GuardDuty::MalwareProtectionPlan":     "aws_guardduty_malware_protection_plan",
	"AWS::GuardDuty::PublishingDestination":     "aws_guardduty_publishing_destination",
	"AWS::Macie::CustomDataIdentifier":          "aws_macie2_custom_data_identifier",
	"AWS::Macie::FindingsFilter":                "aws_macie2_findings_filter",
	"AWS::Detective::Graph":                     "aws_detective_graph",
	"AWS::Detective::MemberInvitation":          "aws_detective_member",
	"AWS::Detective::OrganizationAdmin":         "aws_detective_organization_admin_account",
	"AWS::SecurityLake::DataLake":               "aws_securitylake_data_lake",
	"AWS::SecurityLake::Subscriber":             "aws_securitylake_subscriber",
	"AWS::SecurityLake::SubscriberNotification": "aws_securitylake_subscriber_notification",
	"AWS::SecurityLake::AwsLogSource":           "aws_securitylake_aws_log_source",
	// No CFN type: the GuardDuty feature toggles / invite_accepter / org
	// admin & config, the Macie singletons / invitation_accepter / member /
	// org admin & config, aws_detective_invitation_accepter,
	// aws_detective_organization_configuration, aws_securitylake_custom_log_source.

	// Round 34: DataSync / Storage Gateway. All 13 DataSync types have a CFN
	// type; none of the Storage Gateway resources do.
	"AWS::DataSync::Agent":                 "aws_datasync_agent",
	"AWS::DataSync::Task":                  "aws_datasync_task",
	"AWS::DataSync::LocationAzureBlob":     "aws_datasync_location_azure_blob",
	"AWS::DataSync::LocationEFS":           "aws_datasync_location_efs",
	"AWS::DataSync::LocationFSxLustre":     "aws_datasync_location_fsx_lustre_file_system",
	"AWS::DataSync::LocationFSxONTAP":      "aws_datasync_location_fsx_ontap_file_system",
	"AWS::DataSync::LocationFSxOpenZFS":    "aws_datasync_location_fsx_openzfs_file_system",
	"AWS::DataSync::LocationFSxWindows":    "aws_datasync_location_fsx_windows_file_system",
	"AWS::DataSync::LocationHDFS":          "aws_datasync_location_hdfs",
	"AWS::DataSync::LocationNFS":           "aws_datasync_location_nfs",
	"AWS::DataSync::LocationObjectStorage": "aws_datasync_location_object_storage",
	"AWS::DataSync::LocationS3":            "aws_datasync_location_s3",
	"AWS::DataSync::LocationSMB":           "aws_datasync_location_smb",

	// Round 35: Image Builder / Service Catalog / AppStream. 17 of the
	// round's 21 types have a CFN type. aws_servicecatalog_constraint has no
	// single CFN type (CFN splits it into Launch{Role,Notification,Template}
	// / ResourceUpdate / StackSet constraints).
	"AWS::ImageBuilder::Component":                          "aws_imagebuilder_component",
	"AWS::ImageBuilder::ContainerRecipe":                    "aws_imagebuilder_container_recipe",
	"AWS::ImageBuilder::DistributionConfiguration":          "aws_imagebuilder_distribution_configuration",
	"AWS::ImageBuilder::InfrastructureConfiguration":        "aws_imagebuilder_infrastructure_configuration",
	"AWS::ImageBuilder::LifecyclePolicy":                    "aws_imagebuilder_lifecycle_policy",
	"AWS::ImageBuilder::Workflow":                           "aws_imagebuilder_workflow",
	"AWS::ServiceCatalog::PortfolioShare":                   "aws_servicecatalog_portfolio_share",
	"AWS::ServiceCatalog::PortfolioPrincipalAssociation":    "aws_servicecatalog_principal_portfolio_association",
	"AWS::ServiceCatalog::PortfolioProductAssociation":      "aws_servicecatalog_product_portfolio_association",
	"AWS::ServiceCatalog::CloudFormationProvisionedProduct": "aws_servicecatalog_provisioned_product",
	"AWS::ServiceCatalog::ServiceAction":                    "aws_servicecatalog_service_action",
	"AWS::ServiceCatalog::TagOption":                        "aws_servicecatalog_tag_option",
	"AWS::ServiceCatalog::TagOptionAssociation":             "aws_servicecatalog_tag_option_resource_association",
	"AWS::AppStream::ImageBuilder":                          "aws_appstream_image_builder",
	"AWS::AppStream::User":                                  "aws_appstream_user",
	"AWS::AppStream::StackFleetAssociation":                 "aws_appstream_fleet_stack_association",
	"AWS::AppStream::StackUserAssociation":                  "aws_appstream_user_stack_association",
	// No CFN type: aws_servicecatalog_constraint, aws_servicecatalog_budget_resource_association,
	// aws_servicecatalog_organizations_access, aws_servicecatalog_provisioning_artifact.

	// Round 36: WorkSpaces Web / Amazon Managed Prometheus. The 10
	// WorkSpaces Web settings/portal resources have a CFN type; the 8
	// "..._association" resources do not. 3 of the 8 Prometheus types do.
	"AWS::WorkSpacesWeb::BrowserSettings":           "aws_workspacesweb_browser_settings",
	"AWS::WorkSpacesWeb::DataProtectionSettings":    "aws_workspacesweb_data_protection_settings",
	"AWS::WorkSpacesWeb::IdentityProvider":          "aws_workspacesweb_identity_provider",
	"AWS::WorkSpacesWeb::IpAccessSettings":          "aws_workspacesweb_ip_access_settings",
	"AWS::WorkSpacesWeb::NetworkSettings":           "aws_workspacesweb_network_settings",
	"AWS::WorkSpacesWeb::Portal":                    "aws_workspacesweb_portal",
	"AWS::WorkSpacesWeb::SessionLogger":             "aws_workspacesweb_session_logger",
	"AWS::WorkSpacesWeb::TrustStore":                "aws_workspacesweb_trust_store",
	"AWS::WorkSpacesWeb::UserAccessLoggingSettings": "aws_workspacesweb_user_access_logging_settings",
	"AWS::WorkSpacesWeb::UserSettings":              "aws_workspacesweb_user_settings",
	"AWS::APS::RuleGroupsNamespace":                 "aws_prometheus_rule_group_namespace",
	"AWS::APS::Scraper":                             "aws_prometheus_scraper",
	"AWS::APS::ResourcePolicy":                      "aws_prometheus_resource_policy",

	// Round 37: Amazon SES (v1 + v2). CFN uses one "AWS::SES::" namespace for
	// both generations. AWS::SES::ConfigurationSet is already mapped above (to
	// aws_sesv2_configuration_set). AWS::SES::ConfigurationSetEventDestination
	// is deliberately not mapped -- ambiguous between aws_ses_event_destination
	// and aws_sesv2_configuration_set_event_destination.
	"AWS::SES::ContactList":         "aws_sesv2_contact_list",
	"AWS::SES::DedicatedIpPool":     "aws_sesv2_dedicated_ip_pool",
	"AWS::SES::EmailIdentity":       "aws_sesv2_email_identity",
	"AWS::SES::ReceiptFilter":       "aws_ses_receipt_filter",
	"AWS::SES::ReceiptRule":         "aws_ses_receipt_rule",
	"AWS::SES::ReceiptRuleSet":      "aws_ses_receipt_rule_set",
	"AWS::SES::Template":            "aws_ses_template",
	"AWS::SES::Tenant":              "aws_sesv2_tenant",
	"AWS::SES::MultiRegionEndpoint": "aws_sesv2_multi_region_endpoint",

	// Round 38: AWS Backup / Amazon Location Service / Amazon MSK. 14 of the
	// round's 20 types have a CFN type. AWS::MSK::BatchScramSecret is the CFN
	// spelling of aws_msk_scram_secret_association, and AWS::Location::TrackerConsumer
	// is aws_location_tracker_association.
	"AWS::Backup::Framework":                     "aws_backup_framework",
	"AWS::Backup::LogicallyAirGappedBackupVault": "aws_backup_logically_air_gapped_vault",
	"AWS::Backup::RestoreTestingPlan":            "aws_backup_restore_testing_plan",
	"AWS::Backup::RestoreTestingSelection":       "aws_backup_restore_testing_selection",
	"AWS::Location::GeofenceCollection":          "aws_location_geofence_collection",
	"AWS::Location::Map":                         "aws_location_map",
	"AWS::Location::PlaceIndex":                  "aws_location_place_index",
	"AWS::Location::RouteCalculator":             "aws_location_route_calculator",
	"AWS::Location::Tracker":                     "aws_location_tracker",
	"AWS::Location::TrackerConsumer":             "aws_location_tracker_association",
	"AWS::MSK::ClusterPolicy":                    "aws_msk_cluster_policy",
	"AWS::MSK::Replicator":                       "aws_msk_replicator",
	"AWS::MSK::VpcConnection":                    "aws_msk_vpc_connection",
	"AWS::MSK::BatchScramSecret":                 "aws_msk_scram_secret_association",

	// Round 39: AppSync (Event APIs + shared sub-resources) / Directory
	// Service / Chime Voice Connector. Only the 7 AppSync types have a CFN
	// type -- Directory Service and Chime Voice Connector have none.
	"AWS::AppSync::Api":                      "aws_appsync_api",
	"AWS::AppSync::ApiCache":                 "aws_appsync_api_cache",
	"AWS::AppSync::ApiKey":                   "aws_appsync_api_key",
	"AWS::AppSync::ChannelNamespace":         "aws_appsync_channel_namespace",
	"AWS::AppSync::DomainName":               "aws_appsync_domain_name",
	"AWS::AppSync::DomainNameApiAssociation": "aws_appsync_domain_name_api_association",
	"AWS::AppSync::SourceApiAssociation":     "aws_appsync_source_api_association",

	// Round 40: AWS Audit Manager / AWS Lake Formation. 4 of the round's 15
	// types have a CFN type. AWS::LakeFormation::TagAssociation is mapped to
	// the plural aws_lakeformation_resource_lf_tags (the current form).
	"AWS::AuditManager::Assessment":        "aws_auditmanager_assessment",
	"AWS::LakeFormation::Tag":              "aws_lakeformation_lf_tag",
	"AWS::LakeFormation::TagAssociation":   "aws_lakeformation_resource_lf_tags",
	"AWS::LakeFormation::DataLakeSettings": "aws_lakeformation_data_lake_settings",

	// Round 41: WAF classic + WAF Regional. 7 of the 12 classic set/rule
	// types have a CFN type; WAF Regional has 11 (incl. WebACLAssociation).
	// regex_match_set and rule_group have no CFN type in either.
	"AWS::WAF::ByteMatchSet":                 "aws_waf_byte_match_set",
	"AWS::WAF::IPSet":                        "aws_waf_ipset",
	"AWS::WAF::Rule":                         "aws_waf_rule",
	"AWS::WAF::SizeConstraintSet":            "aws_waf_size_constraint_set",
	"AWS::WAF::SqlInjectionMatchSet":         "aws_waf_sql_injection_match_set",
	"AWS::WAF::WebACL":                       "aws_waf_web_acl",
	"AWS::WAF::XssMatchSet":                  "aws_waf_xss_match_set",
	"AWS::WAFRegional::ByteMatchSet":         "aws_wafregional_byte_match_set",
	"AWS::WAFRegional::GeoMatchSet":          "aws_wafregional_geo_match_set",
	"AWS::WAFRegional::IPSet":                "aws_wafregional_ipset",
	"AWS::WAFRegional::RateBasedRule":        "aws_wafregional_rate_based_rule",
	"AWS::WAFRegional::RegexPatternSet":      "aws_wafregional_regex_pattern_set",
	"AWS::WAFRegional::Rule":                 "aws_wafregional_rule",
	"AWS::WAFRegional::SizeConstraintSet":    "aws_wafregional_size_constraint_set",
	"AWS::WAFRegional::SqlInjectionMatchSet": "aws_wafregional_sql_injection_match_set",
	"AWS::WAFRegional::WebACL":               "aws_wafregional_web_acl",
	"AWS::WAFRegional::XssMatchSet":          "aws_wafregional_xss_match_set",
	"AWS::WAFRegional::WebACLAssociation":    "aws_wafregional_web_acl_association",

	// Round 42: S3 Control + SSO Admin. 9 of the 14 S3 Control types have a CFN
	// type (under AWS::S3::, AWS::S3ObjectLambda:: and AWS::S3Outposts::), and
	// 4 of the 14 SSO Admin types do (AWS::SSO::).
	"AWS::S3::AccessGrant":                                  "aws_s3control_access_grant",
	"AWS::S3::AccessGrantsInstance":                         "aws_s3control_access_grants_instance",
	"AWS::S3::AccessGrantsLocation":                         "aws_s3control_access_grants_location",
	"AWS::S3::MultiRegionAccessPoint":                       "aws_s3control_multi_region_access_point",
	"AWS::S3::MultiRegionAccessPointPolicy":                 "aws_s3control_multi_region_access_point_policy",
	"AWS::S3::StorageLens":                                  "aws_s3control_storage_lens_configuration",
	"AWS::S3ObjectLambda::AccessPointPolicy":                "aws_s3control_object_lambda_access_point_policy",
	"AWS::S3Outposts::Bucket":                               "aws_s3control_bucket",
	"AWS::S3Outposts::BucketPolicy":                         "aws_s3control_bucket_policy",
	"AWS::SSO::Assignment":                                  "aws_ssoadmin_account_assignment",
	"AWS::SSO::Application":                                 "aws_ssoadmin_application",
	"AWS::SSO::ApplicationAssignment":                       "aws_ssoadmin_application_assignment",
	"AWS::SSO::InstanceAccessControlAttributeConfiguration": "aws_ssoadmin_instance_access_control_attributes",

	// Round 43: VPC endpoint / peering / security-group sub-resources. Only
	// 2 have a CFN type -- the rest are thin modifications of an existing
	// EC2 resource that CFN models inline.
	"AWS::EC2::VPCEndpointService":                "aws_vpc_endpoint_service",
	"AWS::EC2::VPCEndpointConnectionNotification": "aws_vpc_endpoint_connection_notification",

	// Round 44: EC2 leftovers. 9 of the round's 18 types have a CFN type.
	"AWS::EC2::CarrierGateway":                                         "aws_ec2_carrier_gateway",
	"AWS::EC2::EC2Fleet":                                               "aws_ec2_fleet",
	"AWS::EC2::LocalGatewayRoute":                                      "aws_ec2_local_gateway_route",
	"AWS::EC2::LocalGatewayRouteTable":                                 "aws_ec2_local_gateway_route_table",
	"AWS::EC2::LocalGatewayRouteTableVirtualInterfaceGroupAssociation": "aws_ec2_local_gateway_route_table_virtual_interface_group_association",
	"AWS::EC2::LocalGatewayRouteTableVPCAssociation":                   "aws_ec2_local_gateway_route_table_vpc_association",
	"AWS::EC2::NetworkInsightsAccessScope":                             "aws_ec2_network_insights_access_scope",
	"AWS::EC2::NetworkInsightsAnalysis":                                "aws_ec2_network_insights_analysis",
	"AWS::EC2::NetworkInsightsPath":                                    "aws_ec2_network_insights_path",

	// Round 45: IAM sub-resources. 4 of the 19 have a CFN type.
	"AWS::IAM::VirtualMFADevice":    "aws_iam_virtual_mfa_device",
	"AWS::IAM::ServiceLinkedRole":   "aws_iam_service_linked_role",
	"AWS::IAM::UserToGroupAddition": "aws_iam_group_membership",
	"AWS::IAM::GroupPolicy":         "aws_iam_group_policy",

	// Round 46: OpenSearch / OpenSearch Serverless / App Runner. 8 of the
	// round's 21 types have a CFN type.
	"AWS::OpenSearchService::Application":        "aws_opensearch_application",
	"AWS::OpenSearchServerless::AccessPolicy":    "aws_opensearchserverless_access_policy",
	"AWS::OpenSearchServerless::LifecyclePolicy": "aws_opensearchserverless_lifecycle_policy",
	"AWS::OpenSearchServerless::SecurityConfig":  "aws_opensearchserverless_security_config",
	"AWS::OpenSearchServerless::SecurityPolicy":  "aws_opensearchserverless_security_policy",
	"AWS::OpenSearchServerless::VpcEndpoint":     "aws_opensearchserverless_vpc_endpoint",
	"AWS::AppRunner::AutoScalingConfiguration":   "aws_apprunner_auto_scaling_configuration_version",
	"AWS::AppRunner::ObservabilityConfiguration": "aws_apprunner_observability_configuration",

	// Round 47: RAM / Organizations / User Notifications. 9 of the 20 types
	// have a CFN type (7 of them under AWS::Notifications::).
	"AWS::RAM::Permission":                                                "aws_ram_permission",
	"AWS::Organizations::ResourcePolicy":                                  "aws_organizations_resource_policy",
	"AWS::Notifications::EventRule":                                       "aws_notifications_event_rule",
	"AWS::Notifications::NotificationConfiguration":                       "aws_notifications_notification_configuration",
	"AWS::Notifications::NotificationHub":                                 "aws_notifications_notification_hub",
	"AWS::Notifications::ChannelAssociation":                              "aws_notifications_channel_association",
	"AWS::Notifications::ManagedNotificationAccountContactAssociation":    "aws_notifications_managed_notification_account_contact_association",
	"AWS::Notifications::ManagedNotificationAdditionalChannelAssociation": "aws_notifications_managed_notification_additional_channel_association",
	"AWS::Notifications::OrganizationalUnitAssociation":                   "aws_notifications_organizational_unit_association",

	// Round 48: Shield / Cost Explorer / Service Quotas / Kinesis. 6 of the
	// round's 19 types have a CFN type. AWS::Shield::DRTAccess is not mapped
	// (it is one CFN resource covering both the log-bucket and role-ARN
	// associations that Terraform splits in two).
	"AWS::Shield::ProactiveEngagement": "aws_shield_proactive_engagement",
	"AWS::CE::AnomalyMonitor":          "aws_ce_anomaly_monitor",
	"AWS::CE::AnomalySubscription":     "aws_ce_anomaly_subscription",
	"AWS::CE::CostCategory":            "aws_ce_cost_category",
	"AWS::KinesisVideo::Stream":        "aws_kinesis_video_stream",
	"AWS::Kinesis::ResourcePolicy":     "aws_kinesis_resource_policy",

	// Round 49: EBS account settings / EMR / EKS. 7 of the round's 19 types
	// have a CFN type (EMR SecurityConfiguration/Studio/StudioSessionMapping,
	// EKS AccessEntry/Addon/IdentityProviderConfig/PodIdentityAssociation).
	"AWS::EMR::SecurityConfiguration":  "aws_emr_security_configuration",
	"AWS::EMR::Studio":                 "aws_emr_studio",
	"AWS::EMR::StudioSessionMapping":   "aws_emr_studio_session_mapping",
	"AWS::EKS::AccessEntry":            "aws_eks_access_entry",
	"AWS::EKS::Addon":                  "aws_eks_addon",
	"AWS::EKS::IdentityProviderConfig": "aws_eks_identity_provider_config",
	"AWS::EKS::PodIdentityAssociation": "aws_eks_pod_identity_association",

	// Round 50: Auto Scaling / DMS / Transcribe / X-Ray. 6 of the round's 18
	// types have a CFN type.
	"AWS::AutoScaling::LifecycleHook":   "aws_autoscaling_lifecycle_hook",
	"AWS::AutoScaling::ScheduledAction": "aws_autoscaling_schedule",
	"AWS::DMS::Certificate":             "aws_dms_certificate",
	"AWS::DMS::EventSubscription":       "aws_dms_event_subscription",
	"AWS::DMS::ReplicationSubnetGroup":  "aws_dms_replication_subnet_group",
	"AWS::XRay::ResourcePolicy":         "aws_xray_resource_policy",

	// Round 51: API Gateway v1 sub-resources. 7 of the 14 have a CFN type; the
	// rest (integration/integration_response/method_response, method_settings,
	// domain_name_access_association, rest_api_policy, rest_api_put) are modelled
	// by CloudFormation as properties of AWS::ApiGateway::Method / ::Stage / ::RestApi.
	"AWS::ApiGateway::Account":              "aws_api_gateway_account",
	"AWS::ApiGateway::ClientCertificate":    "aws_api_gateway_client_certificate",
	"AWS::ApiGateway::DocumentationPart":    "aws_api_gateway_documentation_part",
	"AWS::ApiGateway::DocumentationVersion": "aws_api_gateway_documentation_version",
	"AWS::ApiGateway::GatewayResponse":      "aws_api_gateway_gateway_response",
	"AWS::ApiGateway::Model":                "aws_api_gateway_model",
	"AWS::ApiGateway::RequestValidator":     "aws_api_gateway_request_validator",

	// Round 52: Classic ELB + ELBv2 trust store. Classic LoadBalancer keeps the
	// legacy AWS::ElasticLoadBalancing::LoadBalancer type; its stickiness /
	// backend / listener policies are inline "Policies" on it, no standalone type.
	"AWS::ElasticLoadBalancing::LoadBalancer":           "aws_elb",
	"AWS::ElasticLoadBalancingV2::TrustStore":           "aws_lb_trust_store",
	"AWS::ElasticLoadBalancingV2::TrustStoreRevocation": "aws_lb_trust_store_revocation",

	// Round 53: ACM PCA + RDS. ACMPCA::CertificateAuthorityActivation is the CFN
	// modelling of importing the CA cert (== aws_acmpca_certificate_authority_certificate).
	// acm_certificate_validation is a Terraform-only waiter; ACMPCA::Policy has no
	// public CFN schema; RDS certificate / instance_state / automated_backups are
	// account-level operations with no CFN type.
	"AWS::ACMPCA::Certificate":                    "aws_acmpca_certificate",
	"AWS::ACMPCA::CertificateAuthorityActivation": "aws_acmpca_certificate_authority_certificate",
	"AWS::ACMPCA::Permission":                     "aws_acmpca_permission",
	"AWS::RDS::Integration":                       "aws_rds_integration",

	// Round 54: FSx + VPN. FSx::FileCache has no public CFN schema; the VPN
	// route/attachment/propagation resources are inline properties of
	// AWS::EC2::VPNConnection / ::VPNGateway / route-table entries.
	"AWS::FSx::DataRepositoryAssociation": "aws_fsx_data_repository_association",

	// Round 55: CodeBuild + CodeCommit. Webhook is inline on AWS::CodeBuild::Project;
	// CodeCommit approval-rule-template + trigger have no standalone CFN type
	// (trigger is inline "Triggers" on AWS::CodeCommit::Repository).
	"AWS::CodeBuild::Fleet":            "aws_codebuild_fleet",
	"AWS::CodeBuild::ReportGroup":      "aws_codebuild_report_group",
	"AWS::CodeBuild::SourceCredential": "aws_codebuild_source_credential",
	"AWS::CodeCommit::Repository":      "aws_codecommit_repository",

	// Round 56: IVS / IVS Chat. All 5 have a CFN type.
	"AWS::IVS::Channel":                  "aws_ivs_channel",
	"AWS::IVS::PlaybackKeyPair":          "aws_ivs_playback_key_pair",
	"AWS::IVS::RecordingConfiguration":   "aws_ivs_recording_configuration",
	"AWS::IVSChat::Room":                 "aws_ivschat_room",
	"AWS::IVSChat::LoggingConfiguration": "aws_ivschat_logging_configuration",

	// Round 57: Route 53 ARC. All 8 have a CFN type under the (non-hyphenated)
	// AWS::Route53RecoveryControl / AWS::Route53RecoveryReadiness namespaces.
	"AWS::Route53RecoveryControl::Cluster":          "aws_route53recoverycontrolconfig_cluster",
	"AWS::Route53RecoveryControl::ControlPanel":     "aws_route53recoverycontrolconfig_control_panel",
	"AWS::Route53RecoveryControl::RoutingControl":   "aws_route53recoverycontrolconfig_routing_control",
	"AWS::Route53RecoveryControl::SafetyRule":       "aws_route53recoverycontrolconfig_safety_rule",
	"AWS::Route53RecoveryReadiness::Cell":           "aws_route53recoveryreadiness_cell",
	"AWS::Route53RecoveryReadiness::ReadinessCheck": "aws_route53recoveryreadiness_readiness_check",
	"AWS::Route53RecoveryReadiness::RecoveryGroup":  "aws_route53recoveryreadiness_recovery_group",
	"AWS::Route53RecoveryReadiness::ResourceSet":    "aws_route53recoveryreadiness_resource_set",

	// Round 58: Inspector v2 / classic Inspector / FMS. Inspector v2 account
	// enablement + org config have no standalone CFN type (they are account
	// operations); the classic Inspector + FMS resources do.
	"AWS::Inspector::AssessmentTarget":   "aws_inspector_assessment_target",
	"AWS::Inspector::AssessmentTemplate": "aws_inspector_assessment_template",
	"AWS::Inspector::ResourceGroup":      "aws_inspector_resource_group",
	"AWS::FMS::Policy":                   "aws_fms_policy",
	"AWS::FMS::ResourceSet":              "aws_fms_resource_set",

	// Round 59: Pinpoint channels + template + event stream. All 11 have a CFN
	// type (channel casing is ADM/APNS/GCM/SMS uppercase).
	"AWS::Pinpoint::ADMChannel":             "aws_pinpoint_adm_channel",
	"AWS::Pinpoint::APNSChannel":            "aws_pinpoint_apns_channel",
	"AWS::Pinpoint::APNSSandboxChannel":     "aws_pinpoint_apns_sandbox_channel",
	"AWS::Pinpoint::APNSVoipChannel":        "aws_pinpoint_apns_voip_channel",
	"AWS::Pinpoint::APNSVoipSandboxChannel": "aws_pinpoint_apns_voip_sandbox_channel",
	"AWS::Pinpoint::BaiduChannel":           "aws_pinpoint_baidu_channel",
	"AWS::Pinpoint::EmailChannel":           "aws_pinpoint_email_channel",
	"AWS::Pinpoint::GCMChannel":             "aws_pinpoint_gcm_channel",
	"AWS::Pinpoint::SMSChannel":             "aws_pinpoint_sms_channel",
	"AWS::Pinpoint::EmailTemplate":          "aws_pinpoint_email_template",
	"AWS::Pinpoint::EventStream":            "aws_pinpoint_event_stream",

	// Round 60: Data Exchange + Glacier + Global Accelerator custom routing.
	// DataExchange::Revision has no CFN schema (inline on the job); Glacier vault
	// lock is inline "LockPolicy" on AWS::Glacier::Vault; GA custom-routing
	// resources have no CFN schema yet.
	"AWS::DataExchange::DataSet": "aws_dataexchange_data_set",
	"AWS::Glacier::Vault":        "aws_glacier_vault",

	// Round 61: EC2 VPC networking sub-resources. CloudFormation models routes,
	// NACL entries and IGW attachments as properties of AWS::EC2::RouteTable /
	// ::NetworkAcl / ::VPCGatewayAttachment; only the ENI has its own type.
	"AWS::EC2::NetworkInterface":           "aws_network_interface",
	"AWS::EC2::NetworkInterfaceAttachment": "aws_network_interface_attachment",
	"AWS::EC2::EgressOnlyInternetGateway":  "aws_egress_only_internet_gateway",

	// Round 62: EIP associations + IPAM sub-resources. IPAM pool CIDR is inline
	// "ProvisionedCidrs" on AWS::EC2::IPAMPool; the association / admin-account
	// resources have no standalone CFN type.
	"AWS::EC2::EIPAssociation":                   "aws_eip_association",
	"AWS::EC2::IPAMResourceDiscovery":            "aws_vpc_ipam_resource_discovery",
	"AWS::EC2::IPAMResourceDiscoveryAssociation": "aws_vpc_ipam_resource_discovery_association",

	// Round 63: EC2 default adopt-existing + Spot. The default_* resources adopt
	// what AWS pre-creates, so they have no CFN type; Spot fleet/instance are
	// modelled as inline properties of AWS::EC2::SpotFleet / launch specs.
	"AWS::EC2::SpotFleet": "aws_spot_fleet_request",

	// Round 64: Identity Store / Roles Anywhere / Signer / Recycle Bin.
	// Identity Store users/groups have no CFN type (they are managed through
	// IAM Identity Center); the rest do.
	"AWS::RolesAnywhere::Profile":     "aws_rolesanywhere_profile",
	"AWS::RolesAnywhere::TrustAnchor": "aws_rolesanywhere_trust_anchor",
	"AWS::Signer::SigningProfile":     "aws_signer_signing_profile",
	"AWS::Signer::ProfilePermission":  "aws_signer_signing_profile_permission",
	"AWS::Rbin::Rule":                 "aws_rbin_rule",

	// Round 65: Cloud Map / Resource Groups / AppRegistry / License Manager.
	"AWS::ServiceDiscovery::HttpNamespace":                      "aws_service_discovery_http_namespace",
	"AWS::ServiceDiscovery::PublicDnsNamespace":                 "aws_service_discovery_public_dns_namespace",
	"AWS::ServiceDiscovery::Instance":                           "aws_service_discovery_instance",
	"AWS::ResourceGroups::Group":                                "aws_resourcegroups_group",
	"AWS::ServiceCatalogAppRegistry::Application":               "aws_servicecatalogappregistry_application",
	"AWS::ServiceCatalogAppRegistry::AttributeGroup":            "aws_servicecatalogappregistry_attribute_group",
	"AWS::ServiceCatalogAppRegistry::AttributeGroupAssociation": "aws_servicecatalogappregistry_attribute_group_association",
	"AWS::LicenseManager::Grant":                                "aws_licensemanager_grant",

	// Round 66: Amplify / AppFlow / AppIntegrations / Comprehend. Amplify domain
	// association's CFN type is AWS::Amplify::Domain; backend_environment has no
	// CFN type; Comprehend models are trained via jobs, no CFN type.
	"AWS::Amplify::Domain":                   "aws_amplify_domain_association",
	"AWS::AppFlow::Flow":                     "aws_appflow_flow",
	"AWS::AppFlow::ConnectorProfile":         "aws_appflow_connector_profile",
	"AWS::AppIntegrations::DataIntegration":  "aws_appintegrations_data_integration",
	"AWS::AppIntegrations::EventIntegration": "aws_appintegrations_event_integration",

	// Round 67: Rekognition / Customer Profiles / Elastic Transcoder / Cloud9.
	// Elastic Transcoder has no CFN schema; customerprofiles_profile is a data
	// record, not a CFN resource.
	"AWS::Rekognition::Collection":      "aws_rekognition_collection",
	"AWS::Rekognition::Project":         "aws_rekognition_project",
	"AWS::Rekognition::StreamProcessor": "aws_rekognition_stream_processor",
	"AWS::CustomerProfiles::Domain":     "aws_customerprofiles_domain",
	"AWS::Cloud9::EnvironmentEC2":       "aws_cloud9_environment_ec2",

	// Round 68: CodeConnections / CodeStar / CodeArtifact / Keyspaces / DAX.
	// CodeArtifact permission policies are inline on the Domain/Repository CFN
	// types; codeconnections_host / codestarconnections_host have no CFN type.
	"AWS::CodeConnections::Connection":             "aws_codeconnections_connection",
	"AWS::CodeStarNotifications::NotificationRule": "aws_codestarnotifications_notification_rule",
	"AWS::Cassandra::Keyspace":                     "aws_keyspaces_keyspace",
	"AWS::Cassandra::Table":                        "aws_keyspaces_table",
	"AWS::DAX::ParameterGroup":                     "aws_dax_parameter_group",
	"AWS::DAX::SubnetGroup":                        "aws_dax_subnet_group",

	// Round 69: Access Analyzer / Athena / SWF / Batch / CodeDeploy / CodePipeline
	// / CodeGuru. Athena database + SWF domain have no CFN type; CodePipeline
	// custom action type is modelled but rarely used from CFN.
	"AWS::AccessAnalyzer::Analyzer":                "aws_accessanalyzer_analyzer",
	"AWS::Batch::SchedulingPolicy":                 "aws_batch_scheduling_policy",
	"AWS::CodeDeploy::DeploymentConfig":            "aws_codedeploy_deployment_config",
	"AWS::CodePipeline::CustomActionType":          "aws_codepipeline_custom_action_type",
	"AWS::CodeGuruProfiler::ProfilingGroup":        "aws_codeguruprofiler_profiling_group",
	"AWS::CodeGuruReviewer::RepositoryAssociation": "aws_codegurureviewer_repository_association",

	// Round 70: Clean Rooms / M2 / Amazon MQ / MSK Connect.
	"AWS::CleanRooms::Collaboration":         "aws_cleanrooms_collaboration",
	"AWS::CleanRooms::ConfiguredTable":       "aws_cleanrooms_configured_table",
	"AWS::CleanRooms::Membership":            "aws_cleanrooms_membership",
	"AWS::M2::Application":                   "aws_m2_application",
	"AWS::M2::Environment":                   "aws_m2_environment",
	"AWS::AmazonMQ::Configuration":           "aws_mq_configuration",
	"AWS::KafkaConnect::CustomPlugin":        "aws_mskconnect_custom_plugin",
	"AWS::KafkaConnect::WorkerConfiguration": "aws_mskconnect_worker_configuration",

	// Round 71: Application Auto Scaling / AMI / Auto Scaling Plans / CFKVS.
	// AMIs have no CFN resource that creates them; scheduled_action is inline on
	// the ScalableTarget; CloudFrontKeyValueStore keys have no CFN schema.
	"AWS::ApplicationAutoScaling::ScalableTarget": "aws_appautoscaling_target",
	"AWS::ApplicationAutoScaling::ScalingPolicy":  "aws_appautoscaling_policy",
	"AWS::AutoScalingPlans::ScalingPlan":          "aws_autoscalingplans_scaling_plan",

	// Round 72: legacy Elasticsearch / CloudSearch / CloudTrail / Account.
	// AWS::Elasticsearch::Domain maps to aws_elasticsearch_domain (already
	// present) not to these sub-resources; CloudSearch + Account settings have
	// no CFN type.
	"AWS::CloudTrail::EventDataStore": "aws_cloudtrail_event_data_store",

	// Round 73: Control Tower / Chime SDK Voice / Config / Application Insights.
	// Chime SDK Voice + Config recorder status + Cloud Control API have no
	// standalone CFN type.
	"AWS::ControlTower::LandingZone":        "aws_controltower_landing_zone",
	"AWS::ControlTower::EnabledBaseline":    "aws_controltower_baseline",
	"AWS::ControlTower::EnabledControl":     "aws_controltower_control",
	"AWS::ApplicationInsights::Application": "aws_applicationinsights_application",

	// Round 74: CloudFront edge / multi-tenant sub-resources. multitenant_distribution
	// has no CFN type (it is AWS::CloudFront::Distribution with a tenant-only
	// connection mode).
	"AWS::CloudFront::AnycastIpList":      "aws_cloudfront_anycast_ip_list",
	"AWS::CloudFront::ConnectionGroup":    "aws_cloudfront_connection_group",
	"AWS::CloudFront::ConnectionFunction": "aws_cloudfront_connection_function",
	"AWS::CloudFront::DistributionTenant": "aws_cloudfront_distribution_tenant",
	"AWS::CloudFront::TrustStore":         "aws_cloudfront_trust_store",

	// Round 75: CloudFormation StackSet instances / types + SAR + S3 Tables.
	// Stack instances are inline on AWS::CloudFormation::StackSet; cloudformation_type
	// maps ambiguously to TypeActivation vs the type itself, so it is left out;
	// SAR consumer stack + s3tables replication have no CFN type.
	"AWS::S3Tables::TableBucketPolicy": "aws_s3tables_table_bucket_policy",
	"AWS::S3Tables::TablePolicy":       "aws_s3tables_table_policy",

	// Round 76: End User Messaging SMS (AWS::SMSVOICE::* namespace). Event
	// destination + keyword are inline on the configuration set / pool.
	"AWS::SMSVOICE::ConfigurationSet": "aws_pinpointsmsvoicev2_configuration_set",
	"AWS::SMSVOICE::OptOutList":       "aws_pinpointsmsvoicev2_opt_out_list",
	"AWS::SMSVOICE::PhoneNumber":      "aws_pinpointsmsvoicev2_phone_number",
	"AWS::SMSVOICE::Pool":             "aws_pinpointsmsvoicev2_pool",
	"AWS::SMSVOICE::ResourcePolicy":   "aws_pinpointsmsvoicev2_resource_policy",
	"AWS::SMSVOICE::SenderId":         "aws_pinpointsmsvoicev2_sender_id",

	// Round 77: WorkSpaces sub-resources + VPC Route Server family.
	// route_server_vpc_association has no CFN schema.
	"AWS::WorkSpaces::ConnectionAlias": "aws_workspaces_connection_alias",
	"AWS::WorkSpaces::WorkspacesPool":  "aws_workspaces_pool",
	"AWS::EC2::RouteServer":            "aws_vpc_route_server",
	"AWS::EC2::RouteServerEndpoint":    "aws_vpc_route_server_endpoint",
	"AWS::EC2::RouteServerPeer":        "aws_vpc_route_server_peer",
	"AWS::EC2::RouteServerPropagation": "aws_vpc_route_server_propagation",
	"AWS::EC2::RouteServerAssociation": "aws_vpc_route_server_vpc_association",

	// Round 78: DevOps Guru / Data Pipeline / Payment Cryptography / Timestream
	// InfluxDB / ARC zonal shift.
	"AWS::DevOpsGuru::NotificationChannel":                    "aws_devopsguru_notification_channel",
	"AWS::DataPipeline::Pipeline":                             "aws_datapipeline_pipeline",
	"AWS::PaymentCryptography::Key":                           "aws_paymentcryptography_key",
	"AWS::PaymentCryptography::Alias":                         "aws_paymentcryptography_key_alias",
	"AWS::Timestream::InfluxDBInstance":                       "aws_timestreaminfluxdb_db_instance",
	"AWS::Timestream::InfluxDBCluster":                        "aws_timestreaminfluxdb_db_cluster",
	"AWS::ARCZonalShift::ZonalAutoshiftConfiguration":         "aws_arczonalshift_zonal_autoshift_configuration",
	"AWS::ARCZonalShift::AutoshiftObserverNotificationStatus": "aws_arczonalshift_autoshift_observer_notification_status",

	// Round 79: Route 53 Domains + Route 53 Profiles. Domain registration is
	// not a CloudFormation resource; the profile associations are.
	"AWS::Route53Profiles::ProfileAssociation":         "aws_route53profiles_association",
	"AWS::Route53Profiles::ProfileResourceAssociation": "aws_route53profiles_resource_association",

	// Round 80: CloudWatch Contributor Insights / RUM / Internet Monitor /
	// Network Flow Monitor. RUM metrics destination + NFM scope have no CFN
	// type; AWS::CloudWatch::InsightRule is the standard contributor-insight rule.
	"AWS::CloudWatch::InsightRule":     "aws_cloudwatch_contributor_insight_rule",
	"AWS::InternetMonitor::Monitor":    "aws_internetmonitor_monitor",
	"AWS::NetworkFlowMonitor::Monitor": "aws_networkflowmonitor_monitor",

	// Round 81: S3 Vectors / S3 Express / S3 Outposts / DynamoDB export.
	// aws_s3_bucket_object has no CFN type (CFN sets object content inline);
	// DynamoDB export is not a CFN resource.
	"AWS::S3Vectors::VectorBucket":       "aws_s3vectors_vector_bucket",
	"AWS::S3Vectors::Index":              "aws_s3vectors_index",
	"AWS::S3Vectors::VectorBucketPolicy": "aws_s3vectors_vector_bucket_policy",
	"AWS::S3Express::DirectoryBucket":    "aws_s3_directory_bucket",
	"AWS::S3Outposts::Endpoint":          "aws_s3outposts_endpoint",

	// Round 82: ECR settings / Synthetics groups / Scheduler group / tag helpers.
	// account_setting + pull_time_update_exclusion are account operations; the
	// tag resources have no CFN type (tags are inline everywhere).
	"AWS::ECR::RepositoryCreationTemplate": "aws_ecr_repository_creation_template",
	"AWS::Synthetics::Group":               "aws_synthetics_group",
	"AWS::Scheduler::ScheduleGroup":        "aws_scheduler_schedule_group",

	// Round 83: SES Mail Manager / Kinesis Analytics v2 / MemoryDB extras.
	// KinesisAnalyticsV2 snapshot has no CFN type.
	"AWS::SES::MailManagerArchive":         "aws_mailmanager_archive",
	"AWS::SES::MailManagerIngressPoint":    "aws_mailmanager_ingress_point",
	"AWS::SES::MailManagerRelay":           "aws_mailmanager_relay",
	"AWS::SES::MailManagerRuleSet":         "aws_mailmanager_rule_set",
	"AWS::SES::MailManagerTrafficPolicy":   "aws_mailmanager_traffic_policy",
	"AWS::KinesisAnalyticsV2::Application": "aws_kinesisanalyticsv2_application",
	"AWS::MemoryDB::MultiRegionCluster":    "aws_memorydb_multi_region_cluster",

	// Round 84: AWS AppFabric has no CloudFormation resource types yet -- no
	// CFN entries.

	// Round 85: Aurora DSQL + EMR on EKS. Only the cluster / virtual-cluster
	// resources are surfaced in CloudFormation; DSQL peering and policy and the
	// EMR job template have no CFN type.
	"AWS::DSQL::Cluster":                 "aws_dsql_cluster",
	"AWS::EMRContainers::VirtualCluster": "aws_emrcontainers_virtual_cluster",

	// Round 86: Billing & Cost Management family. Compute Optimizer enrollment /
	// recommendation-preferences are account singletons with no CFN type.
	"AWS::BCMDataExports::Export":    "aws_bcmdataexports_export",
	"AWS::Billing::BillingView":      "aws_billing_view",
	"AWS::Invoicing::InvoiceUnit":    "aws_invoicing_invoice_unit",
	"AWS::SavingsPlans::SavingsPlan": "aws_savingsplans_savings_plan",

	// Round 87: Cost Optimization Hub / KMS extras / Chatbot Teams. Cost
	// Optimization Hub resources plus aws_kms_custom_key_store and
	// aws_kms_ciphertext have no CloudFormation type.
	"AWS::Chatbot::MicrosoftTeamsChannelConfiguration": "aws_chatbot_teams_channel_configuration",

	// Round 88: Neptune Analytics + singletons.
	// aws_drs_replication_configuration_template and aws_outposts_capacity_task
	// have no CloudFormation type.
	"AWS::NeptuneGraph::Graph":                 "aws_neptunegraph_graph",
	"AWS::NeptuneGraph::PrivateGraphEndpoint":  "aws_neptunegraph_private_graph_endpoint",
	"AWS::FIS::TargetAccountConfiguration":     "aws_fis_target_account_configuration",
	"AWS::NotificationsContacts::EmailContact": "aws_notificationscontacts_email_contact",
	"AWS::Timestream::ScheduledQuery":          "aws_timestreamquery_scheduled_query",

	// Round 89: S3 Files (File Gateway). aws_s3files_synchronization_configuration,
	// aws_s3_bucket_abac and aws_s3_bucket_metadata_configuration have no
	// CloudFormation type.
	"AWS::S3Files::FileSystem":       "aws_s3files_file_system",
	"AWS::S3Files::AccessPoint":      "aws_s3files_access_point",
	"AWS::S3Files::MountTarget":      "aws_s3files_mount_target",
	"AWS::S3Files::FileSystemPolicy": "aws_s3files_file_system_policy",

	// Round 90: ECS daemons / Express gateway, EKS capability, EC2 VPC encryption.
	"AWS::ECS::Daemon":                "aws_ecs_daemon",
	"AWS::ECS::DaemonTaskDefinition":  "aws_ecs_daemon_task_definition",
	"AWS::ECS::ExpressGatewayService": "aws_ecs_express_gateway_service",
	"AWS::EKS::Capability":            "aws_eks_capability",
	"AWS::EC2::VPCEncryptionControl":  "aws_vpc_encryption_control",

	// Round 91: Bedrock Agent associations, CloudWatch S3-table integration /
	// OTel enrichment, Redshift namespace registration, ARC Region Switch, Chime
	// media pipelines. Only AWS::CloudWatch::OTelEnrichment and
	// AWS::ARCRegionSwitch::Plan have CloudFormation types.
	"AWS::CloudWatch::OTelEnrichment": "aws_cloudwatch_otel_enrichment",
	"AWS::ARCRegionSwitch::Plan":      "aws_arcregionswitch_plan",

	// Round 92: Amazon GameLift.
	"AWS::GameLift::Alias":            "aws_gamelift_alias",
	"AWS::GameLift::Build":            "aws_gamelift_build",
	"AWS::GameLift::Fleet":            "aws_gamelift_fleet",
	"AWS::GameLift::GameServerGroup":  "aws_gamelift_game_server_group",
	"AWS::GameLift::GameSessionQueue": "aws_gamelift_game_session_queue",
	"AWS::GameLift::Script":           "aws_gamelift_script",

	// Round 93: Amazon Kendra. aws_kendra_experience has no CloudFormation type.
	"AWS::Kendra::Index":                     "aws_kendra_index",
	"AWS::Kendra::DataSource":                "aws_kendra_data_source",
	"AWS::Kendra::Faq":                       "aws_kendra_faq",
	"AWS::Kendra::Thesaurus":                 "aws_kendra_thesaurus",
	"AWS::Kendra::QuerySuggestionsBlockList": "aws_kendra_query_suggestions_block_list",

	// Round 96: Amazon Lex. AWS::Lex::Bot / BotVersion are the Lex V2 resources
	// (Terraform aws_lexv2models_*); the legacy V1 aws_lex_* resources and the
	// V2 locale/intent/slot resources have no CloudFormation type.
	"AWS::Lex::Bot":        "aws_lexv2models_bot",
	"AWS::Lex::BotVersion": "aws_lexv2models_bot_version",

	// Round 98: Amazon QLDB. CloudHSM v2 resources have no CloudFormation type.
	"AWS::QLDB::Ledger": "aws_qldb_ledger",
	"AWS::QLDB::Stream": "aws_qldb_stream",

	// Round 99: Oracle Database@AWS / ODB. aws_odb_iam_role_association has no
	// CloudFormation type.
	"AWS::ODB::OdbNetwork":                 "aws_odb_network",
	"AWS::ODB::CloudVmCluster":             "aws_odb_cloud_vm_cluster",
	"AWS::ODB::CloudExadataInfrastructure": "aws_odb_cloud_exadata_infrastructure",
	"AWS::ODB::CloudAutonomousVmCluster":   "aws_odb_cloud_autonomous_vm_cluster",
	"AWS::ODB::OdbPeeringConnection":       "aws_odb_network_peering_connection",

	// Round 100: AWS CloudWatch Observability Admin. Only TelemetryRule and
	// S3TableIntegration have CloudFormation types.
	"AWS::ObservabilityAdmin::TelemetryRule":      "aws_observabilityadmin_telemetry_rule",
	"AWS::ObservabilityAdmin::S3TableIntegration": "aws_observabilityadmin_s3_table_integration",

	// Round 101: AWS Resilience Hub. Only the v1 resiliency policy has a
	// CloudFormation type.
	"AWS::ResilienceHub::ResiliencyPolicy": "aws_resiliencehub_resiliency_policy",

	// Round 104: Amazon Q Business + EC2 VPN concentrator. The remaining Bedrock
	// AgentCore resources (policy / policy engine / registry / evaluator /
	// harness / online evaluation config) have no CloudFormation type.
	"AWS::QBusiness::Application": "aws_qbusiness_application",
	"AWS::EC2::VPNConcentrator":   "aws_vpn_concentrator",

	// Round 105: preview services newly in the Service Authorization Reference.
	// aws_lambdamicrovms_microvm and aws_uxc_account_customizations have no
	// CloudFormation type.
	"AWS::AccountAccess::Application": "aws_accountaccess_application",
	"AWS::DataZone::PolicyGrant":      "aws_datazone_policy_grant",
	"AWS::Lambda::NetworkConnector":   "aws_lambdacore_network_connector",
	"AWS::Lambda::MicrovmImage":       "aws_lambdamicrovms_image",
}

// pulumiTypeToTerraform maps a Pulumi AWS classic-provider resource type
// token (the "type" field in `pulumi stack export`, e.g.
// "aws:s3/bucket:Bucket") to the Terraform resource type key Mappings is
// keyed by. Pulumi's classic AWS provider deliberately mirrors the
// Terraform AWS provider's resource schema close to 1:1, so this mapping is
// far more complete than cfnTypeToTerraform — nearly every Mappings entry
// has a direct Pulumi equivalent. Where Pulumi split an old resource into a
// newer "V2" form (mirroring the same split Terraform itself did, e.g. S3
// bucket vs. bucket versioning/lifecycle as their own resources — see
// pkg/parser/pulumi.go's own handling of the same split), both the classic
// and V2 tokens are listed.
// TerraformTypeForPulumi returns the Terraform resource type a Pulumi
// classic-provider token maps to, from the same table the IAM scan uses.
func TerraformTypeForPulumi(token string) (string, bool) {
	t, ok := pulumiTypeToTerraform[token]
	return t, ok
}

var pulumiTypeToTerraform = map[string]string{
	"aws:s3/bucket:Bucket":                         "aws_s3_bucket",
	"aws:s3/bucketV2:BucketV2":                     "aws_s3_bucket",
	"aws:s3/bucketPolicy:BucketPolicy":             "aws_s3_bucket_policy",
	"aws:s3/bucketVersioningV2:BucketVersioningV2": "aws_s3_bucket_versioning",
	"aws:s3/bucketObject:BucketObject":             "aws_s3_object",
	"aws:s3/object:Object":                         "aws_s3_object",

	"aws:iam/role:Role":                                 "aws_iam_role",
	"aws:iam/rolePolicy:RolePolicy":                     "aws_iam_role_policy",
	"aws:iam/rolePolicyAttachment:RolePolicyAttachment": "aws_iam_role_policy_attachment",
	"aws:iam/policy:Policy":                             "aws_iam_policy",
	"aws:iam/policyAttachment:PolicyAttachment":         "aws_iam_policy_attachment",
	"aws:iam/user:User":                                 "aws_iam_user",
	"aws:iam/userPolicy:UserPolicy":                     "aws_iam_user_policy",
	"aws:iam/userPolicyAttachment:UserPolicyAttachment": "aws_iam_user_policy_attachment",
	"aws:iam/accessKey:AccessKey":                       "aws_iam_access_key",
	"aws:iam/instanceProfile:InstanceProfile":           "aws_iam_instance_profile",

	"aws:lambda/function:Function":                     "aws_lambda_function",
	"aws:lambda/permission:Permission":                 "aws_lambda_permission",
	"aws:lambda/layerVersion:LayerVersion":             "aws_lambda_layer_version",
	"aws:lambda/eventSourceMapping:EventSourceMapping": "aws_lambda_event_source_mapping",

	"aws:ec2/instance:Instance":                           "aws_instance",
	"aws:ec2/securityGroup:SecurityGroup":                 "aws_security_group",
	"aws:ec2/securityGroupRule:SecurityGroupRule":         "aws_security_group_rule",
	"aws:ec2/vpc:Vpc":                                     "aws_vpc",
	"aws:ec2/subnet:Subnet":                               "aws_subnet",
	"aws:ec2/routeTable:RouteTable":                       "aws_route_table",
	"aws:ec2/routeTableAssociation:RouteTableAssociation": "aws_route_table_association",
	"aws:ec2/internetGateway:InternetGateway":             "aws_internet_gateway",
	"aws:ec2/natGateway:NatGateway":                       "aws_nat_gateway",
	"aws:ec2/eip:Eip":                                     "aws_eip",
	"aws:ec2/keyPair:KeyPair":                             "aws_key_pair",
	"aws:ec2/ami:Ami":                                     "aws_ami",

	"aws:lb/loadBalancer:LoadBalancer":                   "aws_lb",
	"aws:alb/loadBalancer:LoadBalancer":                  "aws_lb",
	"aws:lb/listener:Listener":                           "aws_lb_listener",
	"aws:lb/targetGroup:TargetGroup":                     "aws_lb_target_group",
	"aws:lb/targetGroupAttachment:TargetGroupAttachment": "aws_lb_target_group_attachment",

	"aws:dynamodb/table:Table": "aws_dynamodb_table",

	"aws:rds/instance:Instance":       "aws_db_instance",
	"aws:rds/cluster:Cluster":         "aws_rds_cluster",
	"aws:rds/subnetGroup:SubnetGroup": "aws_db_subnet_group",

	"aws:elasticache/cluster:Cluster":                   "aws_elasticache_cluster",
	"aws:elasticache/replicationGroup:ReplicationGroup": "aws_elasticache_replication_group",

	"aws:sns/topic:Topic":                         "aws_sns_topic",
	"aws:sns/topicSubscription:TopicSubscription": "aws_sns_topic_subscription",
	"aws:sqs/queue:Queue":                         "aws_sqs_queue",
	"aws:sqs/queuePolicy:QueuePolicy":             "aws_sqs_queue_policy",

	"aws:cloudwatch/logGroup:LogGroup":               "aws_cloudwatch_log_group",
	"aws:cloudwatch/metricAlarm:MetricAlarm":         "aws_cloudwatch_metric_alarm",
	"aws:cloudwatch/logMetricFilter:LogMetricFilter": "aws_cloudwatch_log_metric_filter",
	"aws:cloudwatch/eventRule:EventRule":             "aws_cloudwatch_event_rule",
	"aws:cloudwatch/eventTarget:EventTarget":         "aws_cloudwatch_event_target",
	"aws:cloudwatch/eventBus:EventBus":               "aws_cloudwatch_event_bus",

	"aws:ecr/repository:Repository":           "aws_ecr_repository",
	"aws:ecr/lifecyclePolicy:LifecyclePolicy": "aws_ecr_lifecycle_policy",

	"aws:ecs/cluster:Cluster":               "aws_ecs_cluster",
	"aws:ecs/service:Service":               "aws_ecs_service",
	"aws:ecs/taskDefinition:TaskDefinition": "aws_ecs_task_definition",

	"aws:kinesis/stream:Stream": "aws_kinesis_stream",

	"aws:kms/key:Key":     "aws_kms_key",
	"aws:kms/alias:Alias": "aws_kms_alias",

	"aws:secretsmanager/secret:Secret":               "aws_secretsmanager_secret",
	"aws:secretsmanager/secretVersion:SecretVersion": "aws_secretsmanager_secret_version",

	"aws:ssm/parameter:Parameter": "aws_ssm_parameter",

	"aws:apigateway/restApi:RestApi": "aws_api_gateway_rest_api",
	"aws:apigatewayv2/api:Api":       "aws_apigatewayv2_api",

	"aws:route53/zone:Zone":     "aws_route53_zone",
	"aws:route53/record:Record": "aws_route53_record",

	"aws:cloudfront/distribution:Distribution": "aws_cloudfront_distribution",

	"aws:cognito/userPool:UserPool": "aws_cognito_user_pool",

	"aws:sfn/stateMachine:StateMachine": "aws_sfn_state_machine",

	"aws:scheduler/schedule:Schedule": "aws_scheduler_schedule",

	"aws:ebs/volume:Volume":                     "aws_ebs_volume",
	"aws:ec2/volumeAttachment:VolumeAttachment": "aws_volume_attachment",
	"aws:efs/fileSystem:FileSystem":             "aws_efs_file_system",
	"aws:efs/mountTarget:MountTarget":           "aws_efs_mount_target",

	"aws:eks/cluster:Cluster":               "aws_eks_cluster",
	"aws:eks/nodeGroup:NodeGroup":           "aws_eks_node_group",
	"aws:eks/fargateProfile:FargateProfile": "aws_eks_fargate_profile",

	"aws:msk/cluster:Cluster":                     "aws_msk_cluster",
	"aws:msk/serverlessCluster:ServerlessCluster": "aws_msk_serverless_cluster",

	"aws:opensearch/domain:Domain": "aws_opensearch_domain",

	"aws:redshift/cluster:Cluster":               "aws_redshift_cluster",
	"aws:redshiftserverless/workgroup:Workgroup": "aws_redshiftserverless_workgroup",
	"aws:redshiftserverless/namespace:Namespace": "aws_redshiftserverless_namespace",

	"aws:docdb/cluster:Cluster":                 "aws_docdb_cluster",
	"aws:docdb/clusterInstance:ClusterInstance": "aws_docdb_cluster_instance",

	"aws:neptune/cluster:Cluster":                 "aws_neptune_cluster",
	"aws:neptune/clusterInstance:ClusterInstance": "aws_neptune_cluster_instance",

	"aws:mq/broker:Broker": "aws_mq_broker",

	"aws:backup/vault:Vault": "aws_backup_vault",
	"aws:backup/plan:Plan":   "aws_backup_plan",

	"aws:cloudtrail/trail:Trail": "aws_cloudtrail",

	"aws:wafv2/webAcl:WebAcl": "aws_wafv2_web_acl",

	"aws:globalaccelerator/accelerator:Accelerator": "aws_globalaccelerator_accelerator",

	"aws:ec2transitgateway/transitGateway:TransitGateway": "aws_ec2_transit_gateway",
	"aws:ec2transitgateway/vpcAttachment:VpcAttachment":   "aws_ec2_transit_gateway_vpc_attachment",
	"aws:ec2/vpcEndpoint:VpcEndpoint":                     "aws_vpc_endpoint",

	"aws:ecrpublic/repository:Repository": "aws_ecrpublic_repository", // Round 15 fix: same key typo as the CFN entry above.

	"aws:codebuild/project:Project":      "aws_codebuild_project",
	"aws:codepipeline/pipeline:Pipeline": "aws_codepipeline",

	"aws:glue/job:Job":        "aws_glue_job",
	"aws:emr/cluster:Cluster": "aws_emr_cluster",

	"aws:directconnect/connection:Connection":       "aws_dx_connection",
	"aws:ec2clientvpn/endpoint:Endpoint":            "aws_ec2_client_vpn_endpoint",
	"aws:networkfirewall/firewall:Firewall":         "aws_networkfirewall_firewall",
	"aws:route53/resolverEndpoint:ResolverEndpoint": "aws_route53_resolver_endpoint",

	"aws:guardduty/detector:Detector": "aws_guardduty_detector",
	"aws:securityhub/account:Account": "aws_securityhub_account",

	"aws:acm/certificate:Certificate": "aws_acm_certificate",

	"aws:batch/computeEnvironment:ComputeEnvironment": "aws_batch_compute_environment",
	"aws:batch/jobQueue:JobQueue":                     "aws_batch_job_queue",

	"aws:elasticache/serverlessCache:ServerlessCache": "aws_elasticache_serverless_cache",
	"aws:memorydb/cluster:Cluster":                    "aws_memorydb_cluster",

	// Unlike CFN, Pulumi DOES have 4 distinct resource types matching
	// Terraform's own FSx split (see cfnTypeToTerraform's FSx comment for
	// why CFN can't be mapped the same way).
	"aws:fsx/windowsFileSystem:WindowsFileSystem": "aws_fsx_windows_file_system",
	"aws:fsx/lustreFileSystem:LustreFileSystem":   "aws_fsx_lustre_file_system",
	"aws:fsx/openZfsFileSystem:OpenZfsFileSystem": "aws_fsx_openzfs_file_system",
	"aws:fsx/ontapFileSystem:OntapFileSystem":     "aws_fsx_ontap_file_system",

	"aws:dax/cluster:Cluster":                                   "aws_dax_cluster",
	"aws:kinesis/firehoseDeliveryStream:FirehoseDeliveryStream": "aws_kinesis_firehose_delivery_stream",

	"aws:apprunner/service:Service":      "aws_apprunner_service",
	"aws:workspaces/workspace:Workspace": "aws_workspaces_workspace",

	"aws:sfn/activity:Activity": "aws_sfn_activity",

	"aws:sagemaker/endpoint:Endpoint":                           "aws_sagemaker_endpoint",
	"aws:sagemaker/endpointConfiguration:EndpointConfiguration": "aws_sagemaker_endpoint_configuration",
	"aws:sagemaker/notebookInstance:NotebookInstance":           "aws_sagemaker_notebook_instance",
	"aws:sagemaker/model:Model":                                 "aws_sagemaker_model",

	"aws:mediaconvert/queue:Queue":  "aws_media_convert_queue",
	"aws:medialive/channel:Channel": "aws_medialive_channel",
	"aws:medialive/input:Input":     "aws_medialive_input",

	"aws:athena/workgroup:Workgroup": "aws_athena_workgroup",

	"aws:appstream/fleet:Fleet": "aws_appstream_fleet",
	"aws:appstream/stack:Stack": "aws_appstream_stack",

	"aws:lightsail/instance:Instance":                 "aws_lightsail_instance",
	"aws:lightsail/database:Database":                 "aws_lightsail_database",
	"aws:lightsail/containerService:ContainerService": "aws_lightsail_container_service",

	"aws:directoryservice/directory:Directory": "aws_directory_service_directory",

	"aws:shield/protection:Protection":           "aws_shield_protection",
	"aws:shield/protectionGroup:ProtectionGroup": "aws_shield_protection_group",

	// Pulumi's AWS Config module is named "cfg", not "config" -- it avoids
	// colliding with Pulumi's own built-in "config" concept, a real,
	// documented naming choice in the classic AWS provider.
	"aws:cfg/rule:Rule": "aws_config_config_rule",

	"aws:ssm/document:Document":                   "aws_ssm_document",
	"aws:ssm/association:Association":             "aws_ssm_association",
	"aws:ssm/maintenanceWindow:MaintenanceWindow": "aws_ssm_maintenance_window",

	"aws:networkfirewall/ruleGroup:RuleGroup":           "aws_networkfirewall_rule_group",
	"aws:networkfirewall/firewallPolicy:FirewallPolicy": "aws_networkfirewall_firewall_policy",

	"aws:ec2clientvpn/networkAssociation:NetworkAssociation": "aws_ec2_client_vpn_network_association",
	"aws:ec2clientvpn/authorizationRule:AuthorizationRule":   "aws_ec2_client_vpn_authorization_rule",
	"aws:ec2clientvpn/route:Route":                           "aws_ec2_client_vpn_route",

	"aws:cognito/identityPool:IdentityPool": "aws_cognito_identity_pool",

	"aws:appsync/graphQLApi:GraphQLApi": "aws_appsync_graphql_api",

	"aws:amplify/app:App": "aws_amplify_app",

	"aws:iot/thing:Thing":         "aws_iot_thing",
	"aws:iot/topicRule:TopicRule": "aws_iot_topic_rule",

	"aws:timestreamwrite/database:Database": "aws_timestreamwrite_database",
	"aws:timestreamwrite/table:Table":       "aws_timestreamwrite_table",

	"aws:opensearchserverless/collection:Collection": "aws_opensearchserverless_collection",

	"aws:autoscaling/group:Group":                     "aws_autoscaling_group",
	"aws:autoscaling/policy:Policy":                   "aws_autoscaling_policy",
	"aws:ec2/launchTemplate:LaunchTemplate":           "aws_launch_template",
	"aws:ec2/launchConfiguration:LaunchConfiguration": "aws_launch_configuration",

	"aws:ec2/vpcPeeringConnection:VpcPeeringConnection": "aws_vpc_peering_connection",
	"aws:ec2/flowLog:FlowLog":                           "aws_flow_log",
	"aws:ec2/placementGroup:PlacementGroup":             "aws_placement_group",
	"aws:ec2/capacityReservation:CapacityReservation":   "aws_ec2_capacity_reservation",

	"aws:iam/openIdConnectProvider:OpenIdConnectProvider": "aws_iam_openid_connect_provider",
	"aws:iam/samlProvider:SamlProvider":                   "aws_iam_saml_provider",
	"aws:iam/group:Group":                                 "aws_iam_group",
	"aws:iam/groupPolicyAttachment:GroupPolicyAttachment": "aws_iam_group_policy_attachment",

	"aws:lambda/functionUrl:FunctionUrl": "aws_lambda_function_url",
	"aws:lambda/alias:Alias":             "aws_lambda_alias",

	"aws:ec2/networkAcl:NetworkAcl":           "aws_network_acl",
	"aws:ec2/vpnGateway:VpnGateway":           "aws_vpn_gateway",
	"aws:ec2/vpnConnection:VpnConnection":     "aws_vpn_connection",
	"aws:ec2/customerGateway:CustomerGateway": "aws_customer_gateway",

	"aws:rds/parameterGroup:ParameterGroup":       "aws_db_parameter_group",
	"aws:rds/optionGroup:OptionGroup":             "aws_db_option_group",
	"aws:rds/eventSubscription:EventSubscription": "aws_db_event_subscription",

	"aws:elasticache/subnetGroup:SubnetGroup":       "aws_elasticache_subnet_group",
	"aws:elasticache/parameterGroup:ParameterGroup": "aws_elasticache_parameter_group",

	"aws:ecs/capacityProvider:CapacityProvider": "aws_ecs_capacity_provider",

	"aws:ram/resourceShare:ResourceShare": "aws_ram_resource_share",
	"aws:transfer/server:Server":          "aws_transfer_server",
	"aws:budgets/budget:Budget":           "aws_budgets_budget",

	"aws:cloudwatch/dashboard:Dashboard":                         "aws_cloudwatch_dashboard",
	"aws:cloudwatch/logSubscriptionFilter:LogSubscriptionFilter": "aws_cloudwatch_log_subscription_filter",

	"aws:lb/listenerRule:ListenerRule":               "aws_lb_listener_rule",
	"aws:lb/listenerCertificate:ListenerCertificate": "aws_lb_listener_certificate",

	"aws:route53/healthCheck:HealthCheck": "aws_route53_health_check",

	"aws:s3/bucketPublicAccessBlock:BucketPublicAccessBlock": "aws_s3_bucket_public_access_block",

	"aws:iam/accountPasswordPolicy:AccountPasswordPolicy": "aws_iam_account_password_policy",
	"aws:iam/serverCertificate:ServerCertificate":         "aws_iam_server_certificate",

	"aws:apigateway/resource:Resource":     "aws_api_gateway_resource",
	"aws:apigateway/method:Method":         "aws_api_gateway_method",
	"aws:apigateway/deployment:Deployment": "aws_api_gateway_deployment",
	"aws:apigateway/stage:Stage":           "aws_api_gateway_stage",

	"aws:apigatewayv2/stage:Stage":             "aws_apigatewayv2_stage",
	"aws:apigatewayv2/route:Route":             "aws_apigatewayv2_route",
	"aws:apigatewayv2/integration:Integration": "aws_apigatewayv2_integration",

	"aws:cloudfront/function:Function":                       "aws_cloudfront_function",
	"aws:cloudfront/originAccessControl:OriginAccessControl": "aws_cloudfront_origin_access_control",

	"aws:wafv2/ruleGroup:RuleGroup": "aws_wafv2_rule_group",

	"aws:glue/crawler:Crawler":                 "aws_glue_crawler",
	"aws:glue/catalogDatabase:CatalogDatabase": "aws_glue_catalog_database",
	"aws:glue/catalogTable:CatalogTable":       "aws_glue_catalog_table",

	"aws:elasticsearch/domain:Domain": "aws_elasticsearch_domain",

	"aws:elasticbeanstalk/application:Application": "aws_elastic_beanstalk_application",
	"aws:elasticbeanstalk/environment:Environment": "aws_elastic_beanstalk_environment",

	"aws:codedeploy/application:Application":         "aws_codedeploy_app",
	"aws:codedeploy/deploymentGroup:DeploymentGroup": "aws_codedeploy_deployment_group",

	"aws:cloudwatch/compositeAlarm:CompositeAlarm": "aws_cloudwatch_composite_alarm",

	"aws:ec2/vpcDhcpOptions:VpcDhcpOptions":                       "aws_vpc_dhcp_options",
	"aws:ec2/vpcDhcpOptionsAssociation:VpcDhcpOptionsAssociation": "aws_vpc_dhcp_options_association",

	"aws:ec2transitgateway/route:Route":           "aws_ec2_transit_gateway_route",
	"aws:ec2transitgateway/routeTable:RouteTable": "aws_ec2_transit_gateway_route_table",

	"aws:acmpca/certificateAuthority:CertificateAuthority": "aws_acmpca_certificate_authority",

	"aws:codestarconnections/connection:Connection": "aws_codestarconnections_connection",

	"aws:kms/grant:Grant": "aws_kms_grant",

	"aws:cloudfront/cachePolicy:CachePolicy":                     "aws_cloudfront_cache_policy",
	"aws:cloudfront/originRequestPolicy:OriginRequestPolicy":     "aws_cloudfront_origin_request_policy",
	"aws:cloudfront/responseHeadersPolicy:ResponseHeadersPolicy": "aws_cloudfront_response_headers_policy",

	"aws:route53/resolverRule:ResolverRule":                       "aws_route53_resolver_rule",
	"aws:route53/resolverRuleAssociation:ResolverRuleAssociation": "aws_route53_resolver_rule_association",

	"aws:dms/replicationInstance:ReplicationInstance": "aws_dms_replication_instance",
	"aws:dms/replicationTask:ReplicationTask":         "aws_dms_replication_task",
	"aws:dms/endpoint:Endpoint":                       "aws_dms_endpoint",

	"aws:ecr/registryPolicy:RegistryPolicy": "aws_ecr_registry_policy",

	"aws:backup/selection:Selection":          "aws_backup_selection",
	"aws:dlm/lifecyclePolicy:LifecyclePolicy": "aws_dlm_lifecycle_policy",

	"aws:ebs/snapshot:Snapshot": "aws_ebs_snapshot",

	"aws:vpclattice/service:Service":               "aws_vpclattice_service",
	"aws:vpclattice/serviceNetwork:ServiceNetwork": "aws_vpclattice_service_network",

	// Verified Access instance/group/endpoint live in the pulumi-aws
	// "verifiedaccess" module (like trustProvider and the attachment
	// resources further below), not "ec2" — the earlier
	// "aws:ec2/verifiedAccess*" spellings never matched a real pulumi-aws
	// token.
	"aws:verifiedaccess/instance:Instance": "aws_verifiedaccess_instance",
	"aws:verifiedaccess/group:Group":       "aws_verifiedaccess_group",
	"aws:verifiedaccess/endpoint:Endpoint": "aws_verifiedaccess_endpoint",

	"aws:amp/workspace:Workspace":     "aws_prometheus_workspace",
	"aws:grafana/workspace:Workspace": "aws_grafana_workspace",

	"aws:emrserverless/application:Application": "aws_emrserverless_application",

	"aws:networkmanager/globalNetwork:GlobalNetwork": "aws_networkmanager_global_network",
	"aws:networkmanager/coreNetwork:CoreNetwork":     "aws_networkmanager_core_network",

	"aws:sns/topicPolicy:TopicPolicy": "aws_sns_topic_policy",

	"aws:secretsmanager/secretPolicy:SecretPolicy":     "aws_secretsmanager_secret_policy",
	"aws:secretsmanager/secretRotation:SecretRotation": "aws_secretsmanager_secret_rotation",

	"aws:lambda/provisionedConcurrencyConfig:ProvisionedConcurrencyConfig": "aws_lambda_provisioned_concurrency_config",
	"aws:lambda/codeSigningConfig:CodeSigningConfig":                       "aws_lambda_code_signing_config",

	"aws:sagemaker/domain:Domain":           "aws_sagemaker_domain",
	"aws:sagemaker/userProfile:UserProfile": "aws_sagemaker_user_profile",

	"aws:efs/accessPoint:AccessPoint":   "aws_efs_access_point",
	"aws:efs/backupPolicy:BackupPolicy": "aws_efs_backup_policy",

	"aws:fsx/backup:Backup": "aws_fsx_backup",

	"aws:rds/clusterParameterGroup:ClusterParameterGroup": "aws_rds_cluster_parameter_group",
	"aws:rds/globalCluster:GlobalCluster":                 "aws_rds_global_cluster",

	"aws:elasticache/user:User":           "aws_elasticache_user",
	"aws:elasticache/userGroup:UserGroup": "aws_elasticache_user_group",

	"aws:msk/configuration:Configuration": "aws_msk_configuration",

	"aws:docdb/subnetGroup:SubnetGroup": "aws_docdb_subnet_group",

	"aws:appconfig/application:Application": "aws_appconfig_application",
	"aws:appconfig/environment:Environment": "aws_appconfig_environment",

	"aws:pipes/pipe:Pipe": "aws_pipes_pipe",

	"aws:synthetics/canary:Canary": "aws_synthetics_canary",

	"aws:servicediscovery/service:Service":                         "aws_service_discovery_service",
	"aws:servicediscovery/privateDnsNamespace:PrivateDnsNamespace": "aws_service_discovery_private_dns_namespace",

	"aws:lakeformation/permissions:Permissions": "aws_lakeformation_permissions",
	"aws:lakeformation/resource:Resource":       "aws_lakeformation_resource",

	// ── Round 8 ──────────────────────────────────────────────────────────────

	"aws:iot/certificate:Certificate":                   "aws_iot_certificate",
	"aws:iot/policy:Policy":                             "aws_iot_policy",
	"aws:iot/policyAttachment:PolicyAttachment":         "aws_iot_policy_attachment",
	"aws:iot/thingType:ThingType":                       "aws_iot_thing_type",
	"aws:iot/provisioningTemplate:ProvisioningTemplate": "aws_iot_provisioning_template",

	"aws:route53/trafficPolicy:TrafficPolicy":                 "aws_route53_traffic_policy",
	"aws:route53/trafficPolicyInstance:TrafficPolicyInstance": "aws_route53_traffic_policy_instance",
	"aws:route53/queryLog:QueryLog":                           "aws_route53_query_log",

	"aws:codeartifact/domain:Domain":         "aws_codeartifact_domain",
	"aws:codeartifact/repository:Repository": "aws_codeartifact_repository",

	"aws:cfg/conformancePack:ConformancePack":                         "aws_config_conformance_pack",
	"aws:cfg/organizationConformancePack:OrganizationConformancePack": "aws_config_organization_conformance_pack",
	"aws:cfg/deliveryChannel:DeliveryChannel":                         "aws_config_delivery_channel",
	"aws:cfg/recorder:Recorder":                                       "aws_config_configuration_recorder",

	"aws:macie2/account:Account":                     "aws_macie2_account",
	"aws:macie2/classificationJob:ClassificationJob": "aws_macie2_classification_job",

	"aws:workspaces/directory:Directory": "aws_workspaces_directory",

	"aws:apigateway/authorizer:Authorizer":           "aws_api_gateway_authorizer",
	"aws:apigateway/domainName:DomainName":           "aws_api_gateway_domain_name",
	"aws:apigateway/apiKey:ApiKey":                   "aws_api_gateway_api_key",
	"aws:apigateway/usagePlan:UsagePlan":             "aws_api_gateway_usage_plan",
	"aws:apigateway/usagePlanKey:UsagePlanKey":       "aws_api_gateway_usage_plan_key",
	"aws:apigateway/vpcLink:VpcLink":                 "aws_api_gateway_vpc_link",
	"aws:apigateway/basePathMapping:BasePathMapping": "aws_api_gateway_base_path_mapping",

	"aws:apigatewayv2/domainName:DomainName": "aws_apigatewayv2_domain_name",
	"aws:apigatewayv2/authorizer:Authorizer": "aws_apigatewayv2_authorizer",
	"aws:apigatewayv2/vpcLink:VpcLink":       "aws_apigatewayv2_vpc_link",

	"aws:servicecatalog/portfolio:Portfolio": "aws_servicecatalog_portfolio",
	"aws:servicecatalog/product:Product":     "aws_servicecatalog_product",

	"aws:ssoadmin/permissionSet:PermissionSet": "aws_ssoadmin_permission_set",

	"aws:licensemanager/licenseConfiguration:LicenseConfiguration": "aws_licensemanager_license_configuration",

	"aws:imagebuilder/image:Image":                 "aws_imagebuilder_image",
	"aws:imagebuilder/imagePipeline:ImagePipeline": "aws_imagebuilder_image_pipeline",
	"aws:imagebuilder/imageRecipe:ImageRecipe":     "aws_imagebuilder_image_recipe",

	"aws:cloudformation/stack:Stack":       "aws_cloudformation_stack",
	"aws:cloudformation/stackSet:StackSet": "aws_cloudformation_stack_set",

	"aws:ses/domainIdentity:DomainIdentity": "aws_ses_domain_identity",
	"aws:ses/emailIdentity:EmailIdentity":   "aws_ses_email_identity",

	"aws:sesv2/configurationSet:ConfigurationSet": "aws_sesv2_configuration_set",

	"aws:organizations/account:Account":                       "aws_organizations_account",
	"aws:organizations/organizationalUnit:OrganizationalUnit": "aws_organizations_organizational_unit",
	"aws:organizations/policy:Policy":                         "aws_organizations_policy",

	"aws:batch/jobDefinition:JobDefinition": "aws_batch_job_definition",

	"aws:glue/trigger:Trigger": "aws_glue_trigger",

	"aws:transfer/user:User": "aws_transfer_user",

	"aws:pinpoint/app:App": "aws_pinpoint_app",

	"aws:chatbot/slackChannelConfiguration:SlackChannelConfiguration": "aws_chatbot_slack_channel_configuration",

	// ── Round 9 ──────────────────────────────────────────────────────────────

	"aws:appsync/resolver:Resolver":     "aws_appsync_resolver",
	"aws:appsync/dataSource:DataSource": "aws_appsync_datasource",
	"aws:appsync/function:Function":     "aws_appsync_function",

	"aws:mskconnect/connector:Connector": "aws_mskconnect_connector",

	"aws:mwaa/environment:Environment": "aws_mwaa_environment",

	"aws:connect/instance:Instance":       "aws_connect_instance",
	"aws:connect/contactFlow:ContactFlow": "aws_connect_contact_flow",

	"aws:quicksight/dataSource:DataSource": "aws_quicksight_data_source",
	"aws:quicksight/dataSet:DataSet":       "aws_quicksight_data_set",
	"aws:quicksight/dashboard:Dashboard":   "aws_quicksight_dashboard",

	"aws:ssm/patchBaseline:PatchBaseline": "aws_ssm_patch_baseline",

	// Pulumi's classic provider names the IPAM family "VpcIpam*", not "Ipam*"
	// like the raw EC2 API/Terraform -- verified against the actual Go SDK
	// source (sdk/go/aws/ec2/vpcIpam.go etc.), not assumed from the Terraform
	// naming pattern.
	"aws:ec2/vpcIpam:VpcIpam":           "aws_vpc_ipam",
	"aws:ec2/vpcIpamPool:VpcIpamPool":   "aws_vpc_ipam_pool",
	"aws:ec2/vpcIpamScope:VpcIpamScope": "aws_vpc_ipam_scope",

	"aws:fis/experimentTemplate:ExperimentTemplate": "aws_fis_experiment_template",

	"aws:globalaccelerator/listener:Listener":           "aws_globalaccelerator_listener",
	"aws:globalaccelerator/endpointGroup:EndpointGroup": "aws_globalaccelerator_endpoint_group",

	"aws:xray/group:Group":               "aws_xray_group",
	"aws:xray/samplingRule:SamplingRule": "aws_xray_sampling_rule",

	"aws:s3/accessPoint:AccessPoint":                                "aws_s3_access_point",
	"aws:s3control/objectLambdaAccessPoint:ObjectLambdaAccessPoint": "aws_s3control_object_lambda_access_point",

	// Route53 Profiles has no Pulumi classic-provider resource at all --
	// verified against the pulumi-aws repo's sdk/go/aws directory listing,
	// there's no "route53profiles" module (Route53 CIDR Collection, right
	// below, does exist and is mapped). Terraform/CFN only; documented gap,
	// not a missed mapping.
	"aws:route53/cidrCollection:CidrCollection": "aws_route53_cidr_collection",

	"aws:networkmanager/site:Site":     "aws_networkmanager_site",
	"aws:networkmanager/link:Link":     "aws_networkmanager_link",
	"aws:networkmanager/device:Device": "aws_networkmanager_device",

	"aws:verifiedpermissions/policyStore:PolicyStore": "aws_verifiedpermissions_policy_store",

	"aws:devopsguru/resourceCollection:ResourceCollection": "aws_devopsguru_resource_collection",

	"aws:appstream/directoryConfig:DirectoryConfig": "aws_appstream_directory_config",

	// ── Round 10 ─────────────────────────────────────────────────────────────

	"aws:glue/workflow:Workflow": "aws_glue_workflow",
	"aws:glue/registry:Registry": "aws_glue_registry",
	"aws:glue/schema:Schema":     "aws_glue_schema",

	"aws:sagemaker/pipeline:Pipeline":                   "aws_sagemaker_pipeline",
	"aws:sagemaker/modelPackageGroup:ModelPackageGroup": "aws_sagemaker_model_package_group",
	"aws:sagemaker/project:Project":                     "aws_sagemaker_project",

	"aws:rum/appMonitor:AppMonitor": "aws_rum_app_monitor",

	"aws:mediapackage/channel:Channel":             "aws_media_package_channel",
	"aws:mediapackagev2/channelGroup:ChannelGroup": "aws_media_packagev2_channel_group",

	"aws:iot/authorizer:Authorizer": "aws_iot_authorizer",
	"aws:iot/roleAlias:RoleAlias":   "aws_iot_role_alias",

	"aws:dms/replicationConfig:ReplicationConfig": "aws_dms_replication_config",

	// ── Round 11 ─────────────────────────────────────────────────────────────

	"aws:amplify/branch:Branch":                 "aws_amplify_branch",
	"aws:budgets/budgetAction:BudgetAction":     "aws_budgets_budget_action",
	"aws:codepipeline/webhook:Webhook":          "aws_codepipeline_webhook",
	"aws:cur/reportDefinition:ReportDefinition": "aws_cur_report_definition",

	"aws:elasticbeanstalk/applicationVersion:ApplicationVersion":          "aws_elastic_beanstalk_application_version",
	"aws:elasticbeanstalk/configurationTemplate:ConfigurationTemplate":    "aws_elastic_beanstalk_configuration_template",
	"aws:globalaccelerator/crossAccountAttachment:CrossAccountAttachment": "aws_globalaccelerator_cross_account_attachment",

	// Pulumi's classic provider names these "AgentAgent"/"AgentKnowledgeBase"
	// (doubled "Agent"), not "Agent"/"KnowledgeBase" -- verified against the
	// actual Go SDK source (sdk/go/aws/bedrock/agentAgent.go and
	// agentKnowledgeBase.go), not assumed from the CFN/Terraform naming.
	"aws:bedrock/agentAgent:AgentAgent":                 "aws_bedrockagent_agent",
	"aws:bedrock/agentKnowledgeBase:AgentKnowledgeBase": "aws_bedrockagent_knowledge_base",
	"aws:bedrock/guardrail:Guardrail":                   "aws_bedrock_guardrail",
	"aws:bedrock/customModel:CustomModel":               "aws_bedrock_custom_model",

	// Round 12: same doubled-"Agent" naming convention continues for the
	// rest of the bedrock-agent-backed resources -- verified against the
	// real Go SDK source (sdk/go/aws/bedrock/agentAgentAlias.go,
	// agentAgentActionGroup.go, agentDataSource.go, agentFlow.go,
	// agentPrompt.go). Guardrail Version does NOT get the doubled prefix
	// since it's backed by the plain "bedrock" API, not "bedrock-agent".
	"aws:bedrock/agentAgentAlias:AgentAgentAlias":             "aws_bedrockagent_agent_alias",
	"aws:bedrock/agentAgentActionGroup:AgentAgentActionGroup": "aws_bedrockagent_agent_action_group",
	"aws:bedrock/agentDataSource:AgentDataSource":             "aws_bedrockagent_data_source",
	"aws:bedrock/agentFlow:AgentFlow":                         "aws_bedrockagent_flow",
	"aws:bedrock/agentPrompt:AgentPrompt":                     "aws_bedrockagent_prompt",
	"aws:bedrock/guardrailVersion:GuardrailVersion":           "aws_bedrock_guardrail_version",

	"aws:apprunner/connection:Connection":               "aws_apprunner_connection",
	"aws:backup/reportPlan:ReportPlan":                  "aws_backup_report_plan",
	"aws:lakeformation/dataCellsFilter:DataCellsFilter": "aws_lakeformation_data_cells_filter",
	"aws:vpclattice/targetGroup:TargetGroup":            "aws_vpclattice_target_group",
	"aws:inspector2/filter:Filter":                      "aws_inspector2_filter",

	// Round 13. All tokens verified against the real pulumi-aws Go SDK
	// source (RegisterResource call in each sdk/go/aws/... file), not
	// assumed from the Terraform resource name.
	"aws:vpclattice/listener:Listener":                                                      "aws_vpclattice_listener",
	"aws:vpclattice/listenerRule:ListenerRule":                                              "aws_vpclattice_listener_rule",
	"aws:vpclattice/targetGroupAttachment:TargetGroupAttachment":                            "aws_vpclattice_target_group_attachment",
	"aws:fsx/ontapStorageVirtualMachine:OntapStorageVirtualMachine":                         "aws_fsx_ontap_storage_virtual_machine",
	"aws:fsx/ontapVolume:OntapVolume":                                                       "aws_fsx_ontap_volume",
	"aws:fsx/openZfsVolume:OpenZfsVolume":                                                   "aws_fsx_openzfs_volume",
	"aws:backup/vaultPolicy:VaultPolicy":                                                    "aws_backup_vault_policy",
	"aws:apprunner/vpcConnector:VpcConnector":                                               "aws_apprunner_vpc_connector",
	"aws:redshiftserverless/snapshot:Snapshot":                                              "aws_redshiftserverless_snapshot",
	"aws:redshiftserverless/usageLimit:UsageLimit":                                          "aws_redshiftserverless_usage_limit",
	"aws:route53/resolverFirewallRuleGroup:ResolverFirewallRuleGroup":                       "aws_route53_resolver_firewall_rule_group",
	"aws:route53/resolverFirewallRuleGroupAssociation:ResolverFirewallRuleGroupAssociation": "aws_route53_resolver_firewall_rule_group_association",
	"aws:route53/resolverFirewallDomainList:ResolverFirewallDomainList":                     "aws_route53_resolver_firewall_domain_list",
	"aws:route53/resolverFirewallRule:ResolverFirewallRule":                                 "aws_route53_resolver_firewall_rule",
	"aws:route53/resolverQueryLogConfig:ResolverQueryLogConfig":                             "aws_route53_resolver_query_log_config",
	"aws:route53/resolverQueryLogConfigAssociation:ResolverQueryLogConfigAssociation":       "aws_route53_resolver_query_log_config_association",
	"aws:cloudfront/vpcOrigin:VpcOrigin":                                                    "aws_cloudfront_vpc_origin",
	"aws:s3tables/tableBucket:TableBucket":                                                  "aws_s3tables_table_bucket",
	"aws:s3tables/namespace:Namespace":                                                      "aws_s3tables_namespace",
	"aws:s3tables/table:Table":                                                              "aws_s3tables_table",
	"aws:datazone/domain:Domain":                                                            "aws_datazone_domain",
	"aws:datazone/project:Project":                                                          "aws_datazone_project",
	// Pulumi's classic-provider module for Resource Explorer is named
	// "resourceexplorer" (no "-2"/"2" suffix) even though the underlying
	// service and Terraform resource names are "resourceexplorer2" --
	// verified against the real Go SDK source (sdk/go/aws/resourceexplorer/
	// index.go and view.go).
	"aws:resourceexplorer/index:Index": "aws_resourceexplorer2_index",
	"aws:resourceexplorer/view:View":   "aws_resourceexplorer2_view",

	// Round 14. All tokens verified against the real pulumi-aws Go SDK
	// source (RegisterResource call in each sdk/go/aws/... file), not
	// assumed from the Terraform resource name.
	"aws:cognito/userPoolClient:UserPoolClient":                         "aws_cognito_user_pool_client",
	"aws:cognito/userPoolDomain:UserPoolDomain":                         "aws_cognito_user_pool_domain",
	"aws:cognito/identityProvider:IdentityProvider":                     "aws_cognito_identity_provider",
	"aws:cognito/resourceServer:ResourceServer":                         "aws_cognito_resource_server",
	"aws:cognito/userGroup:UserGroup":                                   "aws_cognito_user_group",
	"aws:cognito/identityPoolRoleAttachment:IdentityPoolRoleAttachment": "aws_cognito_identity_pool_roles_attachment",

	"aws:glue/connection:Connection":                                       "aws_glue_connection",
	"aws:glue/classifier:Classifier":                                       "aws_glue_classifier",
	"aws:glue/securityConfiguration:SecurityConfiguration":                 "aws_glue_security_configuration",
	"aws:glue/dataCatalogEncryptionSettings:DataCatalogEncryptionSettings": "aws_glue_data_catalog_encryption_settings",
	"aws:glue/devEndpoint:DevEndpoint":                                     "aws_glue_dev_endpoint",

	"aws:securityhub/member:Member":                                     "aws_securityhub_member",
	"aws:securityhub/standardsSubscription:StandardsSubscription":       "aws_securityhub_standards_subscription",
	"aws:securityhub/actionTarget:ActionTarget":                         "aws_securityhub_action_target",
	"aws:securityhub/insight:Insight":                                   "aws_securityhub_insight",
	"aws:securityhub/organizationAdminAccount:OrganizationAdminAccount": "aws_securityhub_organization_admin_account",
	"aws:securityhub/findingAggregator:FindingAggregator":               "aws_securityhub_finding_aggregator",
	"aws:securityhub/productSubscription:ProductSubscription":           "aws_securityhub_product_subscription",

	"aws:sagemaker/notebookInstanceLifecycleConfiguration:NotebookInstanceLifecycleConfiguration": "aws_sagemaker_notebook_instance_lifecycle_configuration",
	"aws:sagemaker/codeRepository:CodeRepository":                                                 "aws_sagemaker_code_repository",
	"aws:sagemaker/featureGroup:FeatureGroup":                                                     "aws_sagemaker_feature_group",
	"aws:sagemaker/app:App":                                                                       "aws_sagemaker_app",
	"aws:sagemaker/appImageConfig:AppImageConfig":                                                 "aws_sagemaker_app_image_config",
	"aws:sagemaker/image:Image":                                                                   "aws_sagemaker_image",
	"aws:sagemaker/imageVersion:ImageVersion":                                                     "aws_sagemaker_image_version",

	// Round 15. All tokens verified against the real pulumi-aws Go SDK source
	// (RegisterResource call in each sdk/go/aws/... file), not assumed from
	// the Terraform resource name.
	"aws:securityhub/automationRule:AutomationRule":                                 "aws_securityhub_automation_rule",
	"aws:securityhub/configurationPolicy:ConfigurationPolicy":                       "aws_securityhub_configuration_policy",
	"aws:securityhub/configurationPolicyAssociation:ConfigurationPolicyAssociation": "aws_securityhub_configuration_policy_association",
	"aws:securityhub/inviteAccepter:InviteAccepter":                                 "aws_securityhub_invite_accepter",
	"aws:securityhub/organizationConfiguration:OrganizationConfiguration":           "aws_securityhub_organization_configuration",
	"aws:securityhub/standardsControl:StandardsControl":                             "aws_securityhub_standards_control",
	"aws:securityhub/standardsControlAssociation:StandardsControlAssociation":       "aws_securityhub_standards_control_association",
	"aws:securityhub/accountV2:AccountV2":                                           "aws_securityhub_account_v2",
	"aws:securityhub/aggregatorV2:AggregatorV2":                                     "aws_securityhub_aggregator_v2",
	"aws:securityhub/automationRuleV2:AutomationRuleV2":                             "aws_securityhub_automation_rule_v2",
	"aws:securityhub/connectorV2:ConnectorV2":                                       "aws_securityhub_connector_v2",
	"aws:securityhub/featureV2:FeatureV2":                                           "aws_securityhub_feature_v2",

	"aws:kms/keyPolicy:KeyPolicy":                   "aws_kms_key_policy",
	"aws:kms/externalKey:ExternalKey":               "aws_kms_external_key",
	"aws:kms/replicaKey:ReplicaKey":                 "aws_kms_replica_key",
	"aws:kms/replicaExternalKey:ReplicaExternalKey": "aws_kms_replica_external_key",

	"aws:ecr/repositoryPolicy:RepositoryPolicy":                           "aws_ecr_repository_policy",
	"aws:ecr/pullThroughCacheRule:PullThroughCacheRule":                   "aws_ecr_pull_through_cache_rule",
	"aws:ecr/registryScanningConfiguration:RegistryScanningConfiguration": "aws_ecr_registry_scanning_configuration",
	"aws:ecr/replicationConfiguration:ReplicationConfiguration":           "aws_ecr_replication_configuration",
	"aws:ecrpublic/repositoryPolicy:RepositoryPolicy":                     "aws_ecrpublic_repository_policy",

	"aws:efs/fileSystemPolicy:FileSystemPolicy":                 "aws_efs_file_system_policy",
	"aws:efs/replicationConfiguration:ReplicationConfiguration": "aws_efs_replication_configuration",

	// Note the Pulumi module for all of these is "cloudwatch" (not "logs" or
	// "events") -- confirmed against sdk/go/aws/cloudwatch/*.go, which is
	// where pulumi-aws actually places every CloudWatch Logs and EventBridge
	// resource, unlike the Terraform provider's "aws_cloudwatch_log_*" /
	// "aws_cloudwatch_event_*" naming which only looks like two services.
	"aws:cloudwatch/logResourcePolicy:LogResourcePolicy":       "aws_cloudwatch_log_resource_policy",
	"aws:cloudwatch/logDestination:LogDestination":             "aws_cloudwatch_log_destination",
	"aws:cloudwatch/logDestinationPolicy:LogDestinationPolicy": "aws_cloudwatch_log_destination_policy",
	"aws:cloudwatch/eventBusPolicy:EventBusPolicy":             "aws_cloudwatch_event_bus_policy",
	"aws:cloudwatch/eventArchive:EventArchive":                 "aws_cloudwatch_event_archive",
	"aws:cloudwatch/eventConnection:EventConnection":           "aws_cloudwatch_event_connection",

	// Round 16. All tokens verified against the real pulumi-aws Go SDK
	// source (RegisterResource calls), not assumed from naming convention.
	"aws:cfg/configurationAggregator:ConfigurationAggregator":           "aws_config_configuration_aggregator",
	"aws:cfg/aggregateAuthorization:AggregateAuthorization":             "aws_config_aggregate_authorization",
	"aws:cfg/remediationConfiguration:RemediationConfiguration":         "aws_config_remediation_configuration",
	"aws:cfg/organizationManagedRule:OrganizationManagedRule":           "aws_config_organization_managed_rule",
	"aws:cfg/organizationCustomRule:OrganizationCustomRule":             "aws_config_organization_custom_rule",
	"aws:cfg/organizationCustomPolicyRule:OrganizationCustomPolicyRule": "aws_config_organization_custom_policy_rule",
	"aws:cfg/retentionConfiguration:RetentionConfiguration":             "aws_config_retention_configuration",

	"aws:sfn/alias:Alias": "aws_sfn_alias",

	"aws:wafv2/apiKey:ApiKey":                                         "aws_wafv2_api_key",
	"aws:wafv2/ipSet:IpSet":                                           "aws_wafv2_ip_set",
	"aws:wafv2/regexPatternSet:RegexPatternSet":                       "aws_wafv2_regex_pattern_set",
	"aws:wafv2/webAclAssociation:WebAclAssociation":                   "aws_wafv2_web_acl_association",
	"aws:wafv2/webAclLoggingConfiguration:WebAclLoggingConfiguration": "aws_wafv2_web_acl_logging_configuration",
	"aws:wafv2/webAclRule:WebAclRule":                                 "aws_wafv2_web_acl_rule",
	"aws:wafv2/webAclRuleGroupAssociation:WebAclRuleGroupAssociation": "aws_wafv2_web_acl_rule_group_association",

	// Note the Pulumi module is "ec2transitgateway" (not "ec2") for every
	// Transit Gateway sub-resource -- confirmed against
	// sdk/go/aws/ec2transitgateway/*.go.
	"aws:ec2transitgateway/peeringAttachment:PeeringAttachment":                   "aws_ec2_transit_gateway_peering_attachment",
	"aws:ec2transitgateway/peeringAttachmentAccepter:PeeringAttachmentAccepter":   "aws_ec2_transit_gateway_peering_attachment_accepter",
	"aws:ec2transitgateway/vpcAttachmentAccepter:VpcAttachmentAccepter":           "aws_ec2_transit_gateway_vpc_attachment_accepter",
	"aws:ec2transitgateway/routeTableAssociation:RouteTableAssociation":           "aws_ec2_transit_gateway_route_table_association",
	"aws:ec2transitgateway/routeTablePropagation:RouteTablePropagation":           "aws_ec2_transit_gateway_route_table_propagation",
	"aws:ec2transitgateway/multicastDomain:MulticastDomain":                       "aws_ec2_transit_gateway_multicast_domain",
	"aws:ec2transitgateway/multicastDomainAssociation:MulticastDomainAssociation": "aws_ec2_transit_gateway_multicast_domain_association",
	"aws:ec2transitgateway/connect:Connect":                                       "aws_ec2_transit_gateway_connect",
	"aws:ec2transitgateway/connectPeer:ConnectPeer":                               "aws_ec2_transit_gateway_connect_peer",

	// aws_dx_lag's Pulumi source file is named linkAggregationGroup.go (not
	// lag.go) and its token/type name is "LinkAggregationGroup" -- confirmed
	// by listing the actual directconnect SDK directory rather than
	// guessing the filename from the Terraform resource name.
	"aws:directconnect/gateway:Gateway":                                       "aws_dx_gateway",
	"aws:directconnect/gatewayAssociation:GatewayAssociation":                 "aws_dx_gateway_association",
	"aws:directconnect/gatewayAssociationProposal:GatewayAssociationProposal": "aws_dx_gateway_association_proposal",
	"aws:directconnect/privateVirtualInterface:PrivateVirtualInterface":       "aws_dx_private_virtual_interface",
	"aws:directconnect/publicVirtualInterface:PublicVirtualInterface":         "aws_dx_public_virtual_interface",
	"aws:directconnect/transitVirtualInterface:TransitVirtualInterface":       "aws_dx_transit_virtual_interface",
	"aws:directconnect/linkAggregationGroup:LinkAggregationGroup":             "aws_dx_lag",
	"aws:directconnect/bgpPeer:BgpPeer":                                       "aws_dx_bgp_peer",
	"aws:directconnect/connectionAssociation:ConnectionAssociation":           "aws_dx_connection_association",
	"aws:directconnect/connectionConfirmation:ConnectionConfirmation":         "aws_dx_connection_confirmation",

	// Round 17. All tokens verified against the real pulumi-aws Go SDK
	// source (RegisterResource calls), not assumed from naming convention.
	"aws:rds/proxy:Proxy":                                     "aws_db_proxy",
	"aws:rds/proxyEndpoint:ProxyEndpoint":                     "aws_db_proxy_endpoint",
	"aws:rds/proxyDefaultTargetGroup:ProxyDefaultTargetGroup": "aws_db_proxy_default_target_group",
	"aws:rds/proxyTarget:ProxyTarget":                         "aws_db_proxy_target",
	"aws:rds/clusterInstance:ClusterInstance":                 "aws_rds_cluster_instance",
	"aws:rds/clusterEndpoint:ClusterEndpoint":                 "aws_rds_cluster_endpoint",
	"aws:rds/clusterRoleAssociation:ClusterRoleAssociation":   "aws_rds_cluster_role_association",
	// Note: the Pulumi module/token here is "roleAssociation" (not
	// "instanceRoleAssociation") -- confirmed by listing the actual rds SDK
	// directory (file is roleAssociation.go) rather than guessing from the
	// Terraform resource name.
	"aws:rds/roleAssociation:RoleAssociation":   "aws_db_instance_role_association",
	"aws:rds/reservedInstance:ReservedInstance": "aws_rds_reserved_instance",

	"aws:lambda/layerVersionPermission:LayerVersionPermission":       "aws_lambda_layer_version_permission",
	"aws:lambda/functionEventInvokeConfig:FunctionEventInvokeConfig": "aws_lambda_function_event_invoke_config",
	"aws:lambda/functionRecursionConfig:FunctionRecursionConfig":     "aws_lambda_function_recursion_config",
	"aws:lambda/runtimeManagementConfig:RuntimeManagementConfig":     "aws_lambda_runtime_management_config",
	"aws:lambda/functionScalingConfig:FunctionScalingConfig":         "aws_lambda_function_scaling_config",
	"aws:lambda/capacityProvider:CapacityProvider":                   "aws_lambda_capacity_provider",
	"aws:lambda/invocation:Invocation":                               "aws_lambda_invocation",

	"aws:apigatewayv2/apiMapping:ApiMapping":                   "aws_apigatewayv2_api_mapping",
	"aws:apigatewayv2/deployment:Deployment":                   "aws_apigatewayv2_deployment",
	"aws:apigatewayv2/model:Model":                             "aws_apigatewayv2_model",
	"aws:apigatewayv2/integrationResponse:IntegrationResponse": "aws_apigatewayv2_integration_response",
	"aws:apigatewayv2/routeResponse:RouteResponse":             "aws_apigatewayv2_route_response",
	"aws:apigatewayv2/routingRule:RoutingRule":                 "aws_apigatewayv2_routing_rule",

	"aws:elasticache/globalReplicationGroup:GlobalReplicationGroup": "aws_elasticache_global_replication_group",
	"aws:elasticache/reservedCacheNode:ReservedCacheNode":           "aws_elasticache_reserved_cache_node",
	"aws:elasticache/userGroupAssociation:UserGroupAssociation":     "aws_elasticache_user_group_association",
	"aws:memorydb/acl:Acl":                       "aws_memorydb_acl",
	"aws:memorydb/parameterGroup:ParameterGroup": "aws_memorydb_parameter_group",
	"aws:memorydb/subnetGroup:SubnetGroup":       "aws_memorydb_subnet_group",
	"aws:memorydb/user:User":                     "aws_memorydb_user",

	// Round 18. All tokens verified against the real pulumi-aws Go SDK
	// source (RegisterResource calls), not assumed from naming convention.
	// Note aws_docdbelastic_cluster's Go source file lives under
	// sdk/go/aws/docdb/elasticCluster.go (not a separate docdbelastic
	// package) even though its CFN type is AWS::DocDBElastic::Cluster and
	// its IAM action prefix is docdb-elastic: -- confirmed by listing the
	// actual pulumi-aws tree rather than guessing the path.
	"aws:rds/snapshot:Snapshot":                           "aws_db_snapshot",
	"aws:rds/snapshotCopy:SnapshotCopy":                   "aws_db_snapshot_copy",
	"aws:rds/clusterSnapshot:ClusterSnapshot":             "aws_db_cluster_snapshot",
	"aws:rds/clusterSnapshotCopy:ClusterSnapshotCopy":     "aws_rds_cluster_snapshot_copy",
	"aws:rds/exportTask:ExportTask":                       "aws_rds_export_task",
	"aws:rds/shardGroup:ShardGroup":                       "aws_rds_shard_group",
	"aws:rds/clusterActivityStream:ClusterActivityStream": "aws_rds_cluster_activity_stream",

	"aws:docdb/clusterParameterGroup:ClusterParameterGroup": "aws_docdb_cluster_parameter_group",
	"aws:docdb/clusterSnapshot:ClusterSnapshot":             "aws_docdb_cluster_snapshot",
	"aws:docdb/eventSubscription:EventSubscription":         "aws_docdb_event_subscription",
	"aws:docdb/globalCluster:GlobalCluster":                 "aws_docdb_global_cluster",
	"aws:docdb/elasticCluster:ElasticCluster":               "aws_docdbelastic_cluster",

	"aws:neptune/clusterEndpoint:ClusterEndpoint":             "aws_neptune_cluster_endpoint",
	"aws:neptune/clusterParameterGroup:ClusterParameterGroup": "aws_neptune_cluster_parameter_group",
	"aws:neptune/clusterSnapshot:ClusterSnapshot":             "aws_neptune_cluster_snapshot",
	"aws:neptune/eventSubscription:EventSubscription":         "aws_neptune_event_subscription",
	"aws:neptune/globalCluster:GlobalCluster":                 "aws_neptune_global_cluster",
	"aws:neptune/parameterGroup:ParameterGroup":               "aws_neptune_parameter_group",
	"aws:neptune/subnetGroup:SubnetGroup":                     "aws_neptune_subnet_group",

	"aws:cloudfront/originAccessIdentity:OriginAccessIdentity":               "aws_cloudfront_origin_access_identity",
	"aws:cloudfront/keyGroup:KeyGroup":                                       "aws_cloudfront_key_group",
	"aws:cloudfront/publicKey:PublicKey":                                     "aws_cloudfront_public_key",
	"aws:cloudfront/fieldLevelEncryptionConfig:FieldLevelEncryptionConfig":   "aws_cloudfront_field_level_encryption_config",
	"aws:cloudfront/fieldLevelEncryptionProfile:FieldLevelEncryptionProfile": "aws_cloudfront_field_level_encryption_profile",
	"aws:cloudfront/realtimeLogConfig:RealtimeLogConfig":                     "aws_cloudfront_realtime_log_config",
	"aws:cloudfront/monitoringSubscription:MonitoringSubscription":           "aws_cloudfront_monitoring_subscription",
	"aws:cloudfront/keyValueStore:KeyValueStore":                             "aws_cloudfront_key_value_store",
	"aws:cloudfront/continuousDeploymentPolicy:ContinuousDeploymentPolicy":   "aws_cloudfront_continuous_deployment_policy",

	// Round 19. All tokens verified against the real pulumi-aws Go SDK
	// source (RegisterResource calls in sdk/go/aws/.../*.go), not assumed
	// from naming convention. Two required listing the actual SDK directory
	// because the file name didn't match the obvious camelCase guess:
	// route53's DNSSEC config file is resolverDnsSecConfig.go (capital S in
	// "DnsSec"), and glue's ML transform file is mltransform.go (all
	// lowercase) even though its registered token is "mLTransform".
	"aws:route53/delegationSet:DelegationSet":                             "aws_route53_delegation_set",
	"aws:route53/vpcAssociationAuthorization:VpcAssociationAuthorization": "aws_route53_vpc_association_authorization",
	"aws:route53/zoneAssociation:ZoneAssociation":                         "aws_route53_zone_association",
	"aws:route53/hostedZoneDnsSec:HostedZoneDnsSec":                       "aws_route53_hosted_zone_dnssec",
	"aws:route53/keySigningKey:KeySigningKey":                             "aws_route53_key_signing_key",
	"aws:route53/cidrLocation:CidrLocation":                               "aws_route53_cidr_location",
	"aws:route53/recordsExclusive:RecordsExclusive":                       "aws_route53_records_exclusive",
	"aws:route53/resolverConfig:ResolverConfig":                           "aws_route53_resolver_config",
	"aws:route53/resolverDnsSecConfig:ResolverDnsSecConfig":               "aws_route53_resolver_dnssec_config",
	"aws:route53/resolverFirewallConfig:ResolverFirewallConfig":           "aws_route53_resolver_firewall_config",

	"aws:sns/platformApplication:PlatformApplication":   "aws_sns_platform_application",
	"aws:sns/smsPreferences:SmsPreferences":             "aws_sns_sms_preferences",
	"aws:sns/dataProtectionPolicy:DataProtectionPolicy": "aws_sns_topic_data_protection_policy",
	"aws:sqs/redriveAllowPolicy:RedriveAllowPolicy":     "aws_sqs_queue_redrive_allow_policy",
	"aws:sqs/redrivePolicy:RedrivePolicy":               "aws_sqs_queue_redrive_policy",

	"aws:iot/billingGroup:BillingGroup":                 "aws_iot_billing_group",
	"aws:iot/caCertificate:CaCertificate":               "aws_iot_ca_certificate",
	"aws:iot/thingGroup:ThingGroup":                     "aws_iot_thing_group",
	"aws:iot/thingGroupMembership:ThingGroupMembership": "aws_iot_thing_group_membership",
	"aws:iot/topicRuleDestination:TopicRuleDestination": "aws_iot_topic_rule_destination",

	"aws:athena/dataCatalog:DataCatalog":                 "aws_athena_data_catalog",
	"aws:athena/namedQuery:NamedQuery":                   "aws_athena_named_query",
	"aws:athena/preparedStatement:PreparedStatement":     "aws_athena_prepared_statement",
	"aws:athena/capacityReservation:CapacityReservation": "aws_athena_capacity_reservation",

	"aws:glue/resourcePolicy:ResourcePolicy":           "aws_glue_resource_policy",
	"aws:glue/userDefinedFunction:UserDefinedFunction": "aws_glue_user_defined_function",
	"aws:glue/mLTransform:MLTransform":                 "aws_glue_ml_transform",
	"aws:glue/dataQualityRuleset:DataQualityRuleset":   "aws_glue_data_quality_ruleset",

	// Round 20: S3 bucket configuration sub-resources. Pulumi kept the
	// original tokens AND added "V2" tokens when it mirrored Terraform's
	// split of aws_s3_bucket (same pattern as the existing bucketVersioningV2
	// entry above) -- both are mapped where both exist. All tokens verified
	// against RegisterResource calls in the real pulumi-aws Go SDK source
	// (sdk/go/aws/s3/*.go). Note bucketReplicationConfig (not
	// "bucketReplicationConfiguration") and the standalone
	// analyticsConfiguration / bucketMetric / inventory tokens.
	"aws:s3/bucketAcl:BucketAcl":                                                                 "aws_s3_bucket_acl",
	"aws:s3/bucketAclV2:BucketAclV2":                                                             "aws_s3_bucket_acl",
	"aws:s3/bucketLifecycleConfiguration:BucketLifecycleConfiguration":                           "aws_s3_bucket_lifecycle_configuration",
	"aws:s3/bucketLifecycleConfigurationV2:BucketLifecycleConfigurationV2":                       "aws_s3_bucket_lifecycle_configuration",
	"aws:s3/bucketLogging:BucketLogging":                                                         "aws_s3_bucket_logging",
	"aws:s3/bucketLoggingV2:BucketLoggingV2":                                                     "aws_s3_bucket_logging",
	"aws:s3/bucketNotification:BucketNotification":                                               "aws_s3_bucket_notification",
	"aws:s3/bucketCorsConfiguration:BucketCorsConfiguration":                                     "aws_s3_bucket_cors_configuration",
	"aws:s3/bucketCorsConfigurationV2:BucketCorsConfigurationV2":                                 "aws_s3_bucket_cors_configuration",
	"aws:s3/bucketWebsiteConfiguration:BucketWebsiteConfiguration":                               "aws_s3_bucket_website_configuration",
	"aws:s3/bucketWebsiteConfigurationV2:BucketWebsiteConfigurationV2":                           "aws_s3_bucket_website_configuration",
	"aws:s3/bucketServerSideEncryptionConfiguration:BucketServerSideEncryptionConfiguration":     "aws_s3_bucket_server_side_encryption_configuration",
	"aws:s3/bucketServerSideEncryptionConfigurationV2:BucketServerSideEncryptionConfigurationV2": "aws_s3_bucket_server_side_encryption_configuration",
	"aws:s3/bucketOwnershipControls:BucketOwnershipControls":                                     "aws_s3_bucket_ownership_controls",
	"aws:s3/bucketReplicationConfig:BucketReplicationConfig":                                     "aws_s3_bucket_replication_configuration",
	"aws:s3/bucketAccelerateConfiguration:BucketAccelerateConfiguration":                         "aws_s3_bucket_accelerate_configuration",
	"aws:s3/bucketAccelerateConfigurationV2:BucketAccelerateConfigurationV2":                     "aws_s3_bucket_accelerate_configuration",
	"aws:s3/bucketRequestPaymentConfiguration:BucketRequestPaymentConfiguration":                 "aws_s3_bucket_request_payment_configuration",
	"aws:s3/bucketRequestPaymentConfigurationV2:BucketRequestPaymentConfigurationV2":             "aws_s3_bucket_request_payment_configuration",
	"aws:s3/bucketObjectLockConfiguration:BucketObjectLockConfiguration":                         "aws_s3_bucket_object_lock_configuration",
	"aws:s3/bucketObjectLockConfigurationV2:BucketObjectLockConfigurationV2":                     "aws_s3_bucket_object_lock_configuration",
	"aws:s3/bucketIntelligentTieringConfiguration:BucketIntelligentTieringConfiguration":         "aws_s3_bucket_intelligent_tiering_configuration",
	"aws:s3/analyticsConfiguration:AnalyticsConfiguration":                                       "aws_s3_bucket_analytics_configuration",
	"aws:s3/bucketMetric:BucketMetric":                                                           "aws_s3_bucket_metric",
	"aws:s3/inventory:Inventory":                                                                 "aws_s3_bucket_inventory",
	"aws:s3/accountPublicAccessBlock:AccountPublicAccessBlock":                                   "aws_s3_account_public_access_block",
	"aws:s3/objectCopy:ObjectCopy":                                                               "aws_s3_object_copy",

	// Round 20: DynamoDB sub-resources.
	"aws:dynamodb/resourcePolicy:ResourcePolicy":                           "aws_dynamodb_resource_policy",
	"aws:dynamodb/tableItem:TableItem":                                     "aws_dynamodb_table_item",
	"aws:dynamodb/kinesisStreamingDestination:KinesisStreamingDestination": "aws_dynamodb_kinesis_streaming_destination",
	"aws:dynamodb/contributorInsights:ContributorInsights":                 "aws_dynamodb_contributor_insights",
	"aws:dynamodb/tableReplica:TableReplica":                               "aws_dynamodb_table_replica",
	"aws:dynamodb/globalTable:GlobalTable":                                 "aws_dynamodb_global_table",
	"aws:dynamodb/globalSecondaryIndex:GlobalSecondaryIndex":               "aws_dynamodb_global_secondary_index",

	// Round 21: CloudWatch Logs / EventBridge / CloudWatch metrics / ECS /
	// EC2 sub-resources. Pulumi keeps its entire CloudWatch-Logs and
	// EventBridge surface under the single "cloudwatch" module with
	// "log*"/"event*" token prefixes (same convention as the existing
	// logResourcePolicy / eventBusPolicy entries above). Tokens verified
	// against RegisterResource calls in the real pulumi-aws Go SDK source.
	"aws:cloudwatch/logStream:LogStream":                                       "aws_cloudwatch_log_stream",
	"aws:cloudwatch/logDataProtectionPolicy:LogDataProtectionPolicy":           "aws_cloudwatch_log_data_protection_policy",
	"aws:cloudwatch/logAccountPolicy:LogAccountPolicy":                         "aws_cloudwatch_log_account_policy",
	"aws:cloudwatch/logAnomalyDetector:LogAnomalyDetector":                     "aws_cloudwatch_log_anomaly_detector",
	"aws:cloudwatch/logDelivery:LogDelivery":                                   "aws_cloudwatch_log_delivery",
	"aws:cloudwatch/logDeliverySource:LogDeliverySource":                       "aws_cloudwatch_log_delivery_source",
	"aws:cloudwatch/logDeliveryDestination:LogDeliveryDestination":             "aws_cloudwatch_log_delivery_destination",
	"aws:cloudwatch/logDeliveryDestinationPolicy:LogDeliveryDestinationPolicy": "aws_cloudwatch_log_delivery_destination_policy",
	"aws:cloudwatch/logIndexPolicy:LogIndexPolicy":                             "aws_cloudwatch_log_index_policy",
	"aws:cloudwatch/logTransformer:LogTransformer":                             "aws_cloudwatch_log_transformer",
	"aws:cloudwatch/queryDefinition:QueryDefinition":                           "aws_cloudwatch_query_definition",
	"aws:cloudwatch/metricStream:MetricStream":                                 "aws_cloudwatch_metric_stream",
	"aws:cloudwatch/eventApiDestination:EventApiDestination":                   "aws_cloudwatch_event_api_destination",
	"aws:cloudwatch/eventPermission:EventPermission":                           "aws_cloudwatch_event_permission",
	"aws:cloudwatch/eventEndpoint:EventEndpoint":                               "aws_cloudwatch_event_endpoint",
	// No Pulumi resource for aws_cloudwatch_log_storage_tier_policy.

	"aws:ecs/clusterCapacityProviders:ClusterCapacityProviders": "aws_ecs_cluster_capacity_providers",
	"aws:ecs/accountSettingDefault:AccountSettingDefault":       "aws_ecs_account_setting_default",
	"aws:ecs/taskSet:TaskSet":                                   "aws_ecs_task_set",

	"aws:ec2/managedPrefixList:ManagedPrefixList":           "aws_ec2_managed_prefix_list",
	"aws:ec2/managedPrefixListEntry:ManagedPrefixListEntry": "aws_ec2_managed_prefix_list_entry",
	// Pulumi names the EC2 Dedicated Host resource "DedicatedHost", not
	// "Host" (verified in sdk/go/aws/ec2/dedicatedHost.go).
	"aws:ec2/dedicatedHost:DedicatedHost":                       "aws_ec2_host",
	"aws:ec2/serialConsoleAccess:SerialConsoleAccess":           "aws_ec2_serial_console_access",
	"aws:ec2/instanceMetadataDefaults:InstanceMetadataDefaults": "aws_ec2_instance_metadata_defaults",
	"aws:ec2/imageBlockPublicAccess:ImageBlockPublicAccess":     "aws_ec2_image_block_public_access",
	// Pulumi quirk: the EC2 Instance Connect Endpoint resource is filed
	// under the "ec2transitgateway" module, not "ec2" (it is the only
	// InstanceConnectEndpoint*.go file in the whole pulumi-aws SDK).
	"aws:ec2transitgateway/instanceConnectEndpoint:InstanceConnectEndpoint": "aws_ec2_instance_connect_endpoint",

	// Round 22: Redshift / Redshift-Serverless / Redshift-Data sub-resources.
	// All tokens verified against RegisterResource calls in the real
	// pulumi-aws Go SDK source (sdk/go/aws/{redshift,redshiftserverless,
	// redshiftdata}/*.go). Pulumi keeps the classic-service resources under
	// "redshift/", and the serverless / data-API resources under their own
	// "redshiftserverless/" and "redshiftdata/" modules -- mirroring the
	// Terraform aws_redshiftserverless_* / aws_redshiftdata_* split.
	"aws:redshift/parameterGroup:ParameterGroup":                             "aws_redshift_parameter_group",
	"aws:redshift/subnetGroup:SubnetGroup":                                   "aws_redshift_subnet_group",
	"aws:redshift/snapshotSchedule:SnapshotSchedule":                         "aws_redshift_snapshot_schedule",
	"aws:redshift/snapshotScheduleAssociation:SnapshotScheduleAssociation":   "aws_redshift_snapshot_schedule_association",
	"aws:redshift/usageLimit:UsageLimit":                                     "aws_redshift_usage_limit",
	"aws:redshift/scheduledAction:ScheduledAction":                           "aws_redshift_scheduled_action",
	"aws:redshift/eventSubscription:EventSubscription":                       "aws_redshift_event_subscription",
	"aws:redshift/snapshotCopyGrant:SnapshotCopyGrant":                       "aws_redshift_snapshot_copy_grant",
	"aws:redshift/authenticationProfile:AuthenticationProfile":               "aws_redshift_authentication_profile",
	"aws:redshift/hsmClientCertificate:HsmClientCertificate":                 "aws_redshift_hsm_client_certificate",
	"aws:redshift/hsmConfiguration:HsmConfiguration":                         "aws_redshift_hsm_configuration",
	"aws:redshift/resourcePolicy:ResourcePolicy":                             "aws_redshift_resource_policy",
	"aws:redshift/endpointAccess:EndpointAccess":                             "aws_redshift_endpoint_access",
	"aws:redshift/endpointAuthorization:EndpointAuthorization":               "aws_redshift_endpoint_authorization",
	"aws:redshift/clusterIamRoles:ClusterIamRoles":                           "aws_redshift_cluster_iam_roles",
	"aws:redshift/clusterSnapshot:ClusterSnapshot":                           "aws_redshift_cluster_snapshot",
	"aws:redshift/logging:Logging":                                           "aws_redshift_logging",
	"aws:redshift/snapshotCopy:SnapshotCopy":                                 "aws_redshift_snapshot_copy",
	"aws:redshift/dataShareAuthorization:DataShareAuthorization":             "aws_redshift_data_share_authorization",
	"aws:redshift/dataShareConsumerAssociation:DataShareConsumerAssociation": "aws_redshift_data_share_consumer_association",
	"aws:redshift/partner:Partner":                                           "aws_redshift_partner",
	"aws:redshift/integration:Integration":                                   "aws_redshift_integration",
	"aws:redshift/idcApplication:IdcApplication":                             "aws_redshift_idc_application",
	"aws:redshiftserverless/endpointAccess:EndpointAccess":                   "aws_redshiftserverless_endpoint_access",
	"aws:redshiftserverless/resourcePolicy:ResourcePolicy":                   "aws_redshiftserverless_resource_policy",
	"aws:redshiftserverless/customDomainAssociation:CustomDomainAssociation": "aws_redshiftserverless_custom_domain_association",
	"aws:redshiftdata/statement:Statement":                                   "aws_redshiftdata_statement",

	// Round 23: Lightsail sub-resources. Tokens verified against
	// RegisterResource calls in the real pulumi-aws Go SDK source
	// (sdk/go/aws/lightsail/*.go). Two quirks: the load balancer token is
	// "aws:lightsail/lb:Lb" (not "LoadBalancer"), and the disk attachment
	// token keeps a snake_case shape "aws:lightsail/disk_attachment:Disk_attachment".
	"aws:lightsail/bucket:Bucket":                                                       "aws_lightsail_bucket",
	"aws:lightsail/bucketAccessKey:BucketAccessKey":                                     "aws_lightsail_bucket_access_key",
	"aws:lightsail/bucketResourceAccess:BucketResourceAccess":                           "aws_lightsail_bucket_resource_access",
	"aws:lightsail/certificate:Certificate":                                             "aws_lightsail_certificate",
	"aws:lightsail/containerServiceDeploymentVersion:ContainerServiceDeploymentVersion": "aws_lightsail_container_service_deployment_version",
	"aws:lightsail/disk:Disk":                                                           "aws_lightsail_disk",
	"aws:lightsail/disk_attachment:Disk_attachment":                                     "aws_lightsail_disk_attachment",
	"aws:lightsail/distribution:Distribution":                                           "aws_lightsail_distribution",
	"aws:lightsail/domain:Domain":                                                       "aws_lightsail_domain",
	"aws:lightsail/domainEntry:DomainEntry":                                             "aws_lightsail_domain_entry",
	"aws:lightsail/instancePublicPorts:InstancePublicPorts":                             "aws_lightsail_instance_public_ports",
	"aws:lightsail/keyPair:KeyPair":                                                     "aws_lightsail_key_pair",
	"aws:lightsail/lb:Lb":                                                               "aws_lightsail_lb",
	"aws:lightsail/lbAttachment:LbAttachment":                                           "aws_lightsail_lb_attachment",
	"aws:lightsail/lbCertificate:LbCertificate":                                         "aws_lightsail_lb_certificate",
	"aws:lightsail/lbCertificateAttachment:LbCertificateAttachment":                     "aws_lightsail_lb_certificate_attachment",
	"aws:lightsail/lbHttpsRedirectionPolicy:LbHttpsRedirectionPolicy":                   "aws_lightsail_lb_https_redirection_policy",
	"aws:lightsail/lbStickinessPolicy:LbStickinessPolicy":                               "aws_lightsail_lb_stickiness_policy",
	"aws:lightsail/staticIp:StaticIp":                                                   "aws_lightsail_static_ip",
	"aws:lightsail/staticIpAttachment:StaticIpAttachment":                               "aws_lightsail_static_ip_attachment",

	// Round 23: SageMaker sub-resources. Quirk: the Human Task UI token is
	// "aws:sagemaker/humanTaskUI:HumanTaskUI" (all-caps "UI"), unlike the
	// CFN "AWS::SageMaker::HumanTaskUi" and the Terraform
	// "aws_sagemaker_human_task_ui".
	"aws:sagemaker/workteam:Workteam":                               "aws_sagemaker_workteam",
	"aws:sagemaker/workforce:Workforce":                             "aws_sagemaker_workforce",
	"aws:sagemaker/humanTaskUI:HumanTaskUI":                         "aws_sagemaker_human_task_ui",
	"aws:sagemaker/flowDefinition:FlowDefinition":                   "aws_sagemaker_flow_definition",
	"aws:sagemaker/modelPackageGroupPolicy:ModelPackageGroupPolicy": "aws_sagemaker_model_package_group_policy",
	"aws:sagemaker/monitoringSchedule:MonitoringSchedule":           "aws_sagemaker_monitoring_schedule",
	"aws:sagemaker/studioLifecycleConfig:StudioLifecycleConfig":     "aws_sagemaker_studio_lifecycle_config",
	"aws:sagemaker/space:Space":                                     "aws_sagemaker_space",
	"aws:sagemaker/mlflowTrackingServer:MlflowTrackingServer":       "aws_sagemaker_mlflow_tracking_server",
	"aws:sagemaker/hub:Hub":                                         "aws_sagemaker_hub",

	// Round 24: QuickSight sub-resources. Tokens verified against
	// RegisterResource calls in the real pulumi-aws Go SDK source. Two
	// tokens use different casing from the CFN type / IAM action: Pulumi
	// writes "iamPolicyAssignment:IamPolicyAssignment" and
	// "vpcConnection:VpcConnection", whereas CFN and the IAM actions keep
	// the all-caps "IAMPolicyAssignment" / "VPCConnection".
	"aws:quicksight/accountSettings:AccountSettings":           "aws_quicksight_account_settings",
	"aws:quicksight/accountSubscription:AccountSubscription":   "aws_quicksight_account_subscription",
	"aws:quicksight/analysis:Analysis":                         "aws_quicksight_analysis",
	"aws:quicksight/customPermissions:CustomPermissions":       "aws_quicksight_custom_permissions",
	"aws:quicksight/folder:Folder":                             "aws_quicksight_folder",
	"aws:quicksight/folderMembership:FolderMembership":         "aws_quicksight_folder_membership",
	"aws:quicksight/group:Group":                               "aws_quicksight_group",
	"aws:quicksight/groupMembership:GroupMembership":           "aws_quicksight_group_membership",
	"aws:quicksight/iamPolicyAssignment:IamPolicyAssignment":   "aws_quicksight_iam_policy_assignment",
	"aws:quicksight/ingestion:Ingestion":                       "aws_quicksight_ingestion",
	"aws:quicksight/ipRestriction:IpRestriction":               "aws_quicksight_ip_restriction",
	"aws:quicksight/keyRegistration:KeyRegistration":           "aws_quicksight_key_registration",
	"aws:quicksight/namespace:Namespace":                       "aws_quicksight_namespace",
	"aws:quicksight/refreshSchedule:RefreshSchedule":           "aws_quicksight_refresh_schedule",
	"aws:quicksight/roleCustomPermission:RoleCustomPermission": "aws_quicksight_role_custom_permission",
	"aws:quicksight/roleMembership:RoleMembership":             "aws_quicksight_role_membership",
	"aws:quicksight/template:Template":                         "aws_quicksight_template",
	"aws:quicksight/templateAlias:TemplateAlias":               "aws_quicksight_template_alias",
	"aws:quicksight/theme:Theme":                               "aws_quicksight_theme",
	"aws:quicksight/user:User":                                 "aws_quicksight_user",
	"aws:quicksight/userCustomPermission:UserCustomPermission": "aws_quicksight_user_custom_permission",
	"aws:quicksight/vpcConnection:VpcConnection":               "aws_quicksight_vpc_connection",

	// Round 25: App Mesh / VPC Lattice / EC2 traffic mirroring. All tokens
	// verified against RegisterResource calls in the real pulumi-aws Go SDK
	// source.
	"aws:appmesh/mesh:Mesh":                     "aws_appmesh_mesh",
	"aws:appmesh/gatewayRoute:GatewayRoute":     "aws_appmesh_gateway_route",
	"aws:appmesh/route:Route":                   "aws_appmesh_route",
	"aws:appmesh/virtualGateway:VirtualGateway": "aws_appmesh_virtual_gateway",
	"aws:appmesh/virtualNode:VirtualNode":       "aws_appmesh_virtual_node",
	"aws:appmesh/virtualRouter:VirtualRouter":   "aws_appmesh_virtual_router",
	"aws:appmesh/virtualService:VirtualService": "aws_appmesh_virtual_service",

	"aws:vpclattice/accessLogSubscription:AccessLogSubscription":                         "aws_vpclattice_access_log_subscription",
	"aws:vpclattice/authPolicy:AuthPolicy":                                               "aws_vpclattice_auth_policy",
	"aws:vpclattice/resourcePolicy:ResourcePolicy":                                       "aws_vpclattice_resource_policy",
	"aws:vpclattice/resourceConfiguration:ResourceConfiguration":                         "aws_vpclattice_resource_configuration",
	"aws:vpclattice/resourceGateway:ResourceGateway":                                     "aws_vpclattice_resource_gateway",
	"aws:vpclattice/serviceNetworkResourceAssociation:ServiceNetworkResourceAssociation": "aws_vpclattice_service_network_resource_association",
	"aws:vpclattice/serviceNetworkServiceAssociation:ServiceNetworkServiceAssociation":   "aws_vpclattice_service_network_service_association",
	"aws:vpclattice/serviceNetworkVpcAssociation:ServiceNetworkVpcAssociation":           "aws_vpclattice_service_network_vpc_association",
	"aws:vpclattice/domainVerification:DomainVerification":                               "aws_vpclattice_domain_verification",

	"aws:ec2/trafficMirrorFilter:TrafficMirrorFilter":         "aws_ec2_traffic_mirror_filter",
	"aws:ec2/trafficMirrorFilterRule:TrafficMirrorFilterRule": "aws_ec2_traffic_mirror_filter_rule",
	"aws:ec2/trafficMirrorSession:TrafficMirrorSession":       "aws_ec2_traffic_mirror_session",
	"aws:ec2/trafficMirrorTarget:TrafficMirrorTarget":         "aws_ec2_traffic_mirror_target",

	// Round 26: Cloud WAN / Network Manager. All tokens verified against
	// RegisterResource calls in the real pulumi-aws Go SDK source
	// (sdk/go/aws/networkmanager/*.go). Note "dxGatewayAttachment:DxGatewayAttachment"
	// (Pulumi's short "Dx", vs CFN's "DirectConnectGatewayAttachment").
	"aws:networkmanager/attachmentAccepter:AttachmentAccepter":                                     "aws_networkmanager_attachment_accepter",
	"aws:networkmanager/attachmentRoutingPolicyLabel:AttachmentRoutingPolicyLabel":                 "aws_networkmanager_attachment_routing_policy_label",
	"aws:networkmanager/connectAttachment:ConnectAttachment":                                       "aws_networkmanager_connect_attachment",
	"aws:networkmanager/connectPeer:ConnectPeer":                                                   "aws_networkmanager_connect_peer",
	"aws:networkmanager/connection:Connection":                                                     "aws_networkmanager_connection",
	"aws:networkmanager/coreNetworkPolicyAttachment:CoreNetworkPolicyAttachment":                   "aws_networkmanager_core_network_policy_attachment",
	"aws:networkmanager/customerGatewayAssociation:CustomerGatewayAssociation":                     "aws_networkmanager_customer_gateway_association",
	"aws:networkmanager/dxGatewayAttachment:DxGatewayAttachment":                                   "aws_networkmanager_dx_gateway_attachment",
	"aws:networkmanager/linkAssociation:LinkAssociation":                                           "aws_networkmanager_link_association",
	"aws:networkmanager/prefixListAssociation:PrefixListAssociation":                               "aws_networkmanager_prefix_list_association",
	"aws:networkmanager/siteToSiteVpnAttachment:SiteToSiteVpnAttachment":                           "aws_networkmanager_site_to_site_vpn_attachment",
	"aws:networkmanager/transitGatewayConnectPeerAssociation:TransitGatewayConnectPeerAssociation": "aws_networkmanager_transit_gateway_connect_peer_association",
	"aws:networkmanager/transitGatewayPeering:TransitGatewayPeering":                               "aws_networkmanager_transit_gateway_peering",
	"aws:networkmanager/transitGatewayRegistration:TransitGatewayRegistration":                     "aws_networkmanager_transit_gateway_registration",
	"aws:networkmanager/transitGatewayRouteTableAttachment:TransitGatewayRouteTableAttachment":     "aws_networkmanager_transit_gateway_route_table_attachment",
	"aws:networkmanager/vpcAttachment:VpcAttachment":                                               "aws_networkmanager_vpc_attachment",

	// Round 26: EC2 Transit Gateway (remaining). Pulumi files these under the
	// "ec2transitgateway" module.
	"aws:ec2transitgateway/defaultRouteTableAssociation:DefaultRouteTableAssociation": "aws_ec2_transit_gateway_default_route_table_association",
	"aws:ec2transitgateway/defaultRouteTablePropagation:DefaultRouteTablePropagation": "aws_ec2_transit_gateway_default_route_table_propagation",
	"aws:ec2transitgateway/meteringPolicy:MeteringPolicy":                             "aws_ec2_transit_gateway_metering_policy",
	"aws:ec2transitgateway/meteringPolicyEntry:MeteringPolicyEntry":                   "aws_ec2_transit_gateway_metering_policy_entry",
	"aws:ec2transitgateway/multicastGroupMember:MulticastGroupMember":                 "aws_ec2_transit_gateway_multicast_group_member",
	"aws:ec2transitgateway/multicastGroupSource:MulticastGroupSource":                 "aws_ec2_transit_gateway_multicast_group_source",
	"aws:ec2transitgateway/policyTable:PolicyTable":                                   "aws_ec2_transit_gateway_policy_table",
	"aws:ec2transitgateway/policyTableAssociation:PolicyTableAssociation":             "aws_ec2_transit_gateway_policy_table_association",
	"aws:ec2transitgateway/prefixListReference:PrefixListReference":                   "aws_ec2_transit_gateway_prefix_list_reference",

	// Round 27: SageMaker (remaining) / Bedrock / Glue. Tokens verified
	// against RegisterResource calls in the real pulumi-aws Go SDK source.
	"aws:sagemaker/algorithm:Algorithm":                                         "aws_sagemaker_algorithm",
	"aws:sagemaker/dataQualityJobDefinition:DataQualityJobDefinition":           "aws_sagemaker_data_quality_job_definition",
	"aws:sagemaker/device:Device":                                               "aws_sagemaker_device",
	"aws:sagemaker/deviceFleet:DeviceFleet":                                     "aws_sagemaker_device_fleet",
	"aws:sagemaker/hubContentReference:HubContentReference":                     "aws_sagemaker_hub_content_reference",
	"aws:sagemaker/hyperParameterTuningJob:HyperParameterTuningJob":             "aws_sagemaker_hyper_parameter_tuning_job",
	"aws:sagemaker/labelingJob:LabelingJob":                                     "aws_sagemaker_labeling_job",
	"aws:sagemaker/mlflowApp:MlflowApp":                                         "aws_sagemaker_mlflow_app",
	"aws:sagemaker/modelCard:ModelCard":                                         "aws_sagemaker_model_card",
	"aws:sagemaker/modelCardExportJob:ModelCardExportJob":                       "aws_sagemaker_model_card_export_job",
	"aws:sagemaker/servicecatalogPortfolioStatus:ServicecatalogPortfolioStatus": "aws_sagemaker_servicecatalog_portfolio_status",
	"aws:sagemaker/trainingJob:TrainingJob":                                     "aws_sagemaker_training_job",

	// aws_bedrock_foundation_model_agreement and
	// aws_bedrock_model_invocation_logging_configuration have no Pulumi
	// resource (verified: no matching *.go file in sdk/go/aws/bedrock).
	"aws:bedrock/evaluationJob:EvaluationJob":                           "aws_bedrock_evaluation_job",
	"aws:bedrock/inferenceProfile:InferenceProfile":                     "aws_bedrock_inference_profile",
	"aws:bedrock/provisionedModelThroughput:ProvisionedModelThroughput": "aws_bedrock_provisioned_model_throughput",
	"aws:bedrock/useCaseForModelAccess:UseCaseForModelAccess":           "aws_bedrock_use_case_for_model_access",

	"aws:glue/catalog:Catalog":                             "aws_glue_catalog",
	"aws:glue/catalogTableOptimizer:CatalogTableOptimizer": "aws_glue_catalog_table_optimizer",
	"aws:glue/partition:Partition":                         "aws_glue_partition",
	"aws:glue/partitionIndex:PartitionIndex":               "aws_glue_partition_index",

	// Round 28: SSM family. 12 of the round's 14 types have a Pulumi token
	// (there is no ssmcontacts/rotation and no ssmquicksetup module in
	// pulumi-aws). Tokens verified against RegisterResource calls.
	"aws:ssm/activation:Activation":                           "aws_ssm_activation",
	"aws:ssm/defaultPatchBaseline:DefaultPatchBaseline":       "aws_ssm_default_patch_baseline",
	"aws:ssm/maintenanceWindowTarget:MaintenanceWindowTarget": "aws_ssm_maintenance_window_target",
	"aws:ssm/maintenanceWindowTask:MaintenanceWindowTask":     "aws_ssm_maintenance_window_task",
	"aws:ssm/patchGroup:PatchGroup":                           "aws_ssm_patch_group",
	"aws:ssm/resourceDataSync:ResourceDataSync":               "aws_ssm_resource_data_sync",
	"aws:ssm/serviceSetting:ServiceSetting":                   "aws_ssm_service_setting",
	"aws:ssmcontacts/contact:Contact":                         "aws_ssmcontacts_contact",
	"aws:ssmcontacts/contactChannel:ContactChannel":           "aws_ssmcontacts_contact_channel",
	"aws:ssmcontacts/plan:Plan":                               "aws_ssmcontacts_plan",
	"aws:ssmincidents/replicationSet:ReplicationSet":          "aws_ssmincidents_replication_set",
	"aws:ssmincidents/responsePlan:ResponsePlan":              "aws_ssmincidents_response_plan",

	// Round 29: Amazon Connect / AWS AppConfig. All 21 have a Pulumi token
	// (verified against RegisterResource calls in the real pulumi-aws Go SDK
	// source).
	"aws:connect/botAssociation:BotAssociation":                                       "aws_connect_bot_association",
	"aws:connect/contactFlowModule:ContactFlowModule":                                 "aws_connect_contact_flow_module",
	"aws:connect/hoursOfOperation:HoursOfOperation":                                   "aws_connect_hours_of_operation",
	"aws:connect/instanceStorageConfig:InstanceStorageConfig":                         "aws_connect_instance_storage_config",
	"aws:connect/lambdaFunctionAssociation:LambdaFunctionAssociation":                 "aws_connect_lambda_function_association",
	"aws:connect/phoneNumber:PhoneNumber":                                             "aws_connect_phone_number",
	"aws:connect/phoneNumberContactFlowAssociation:PhoneNumberContactFlowAssociation": "aws_connect_phone_number_contact_flow_association",
	"aws:connect/queue:Queue":                                                         "aws_connect_queue",
	"aws:connect/quickConnect:QuickConnect":                                           "aws_connect_quick_connect",
	"aws:connect/routingProfile:RoutingProfile":                                       "aws_connect_routing_profile",
	"aws:connect/securityProfile:SecurityProfile":                                     "aws_connect_security_profile",
	"aws:connect/user:User":                                                           "aws_connect_user",
	"aws:connect/userHierarchyGroup:UserHierarchyGroup":                               "aws_connect_user_hierarchy_group",
	"aws:connect/userHierarchyStructure:UserHierarchyStructure":                       "aws_connect_user_hierarchy_structure",
	"aws:connect/vocabulary:Vocabulary":                                               "aws_connect_vocabulary",
	"aws:appconfig/configurationProfile:ConfigurationProfile":                         "aws_appconfig_configuration_profile",
	"aws:appconfig/deployment:Deployment":                                             "aws_appconfig_deployment",
	"aws:appconfig/deploymentStrategy:DeploymentStrategy":                             "aws_appconfig_deployment_strategy",
	"aws:appconfig/extension:Extension":                                               "aws_appconfig_extension",
	"aws:appconfig/extensionAssociation:ExtensionAssociation":                         "aws_appconfig_extension_association",
	"aws:appconfig/hostedConfigurationVersion:HostedConfigurationVersion":             "aws_appconfig_hosted_configuration_version",

	// Round 30: Amazon Managed Grafana / Cognito / DataZone. All 22 have a
	// Pulumi token. Note "userPoolUICustomization:UserPoolUICustomization"
	// (all-caps "UI"), vs the Terraform "aws_cognito_user_pool_ui_customization".
	"aws:grafana/licenseAssociation:LicenseAssociation":                                "aws_grafana_license_association",
	"aws:grafana/roleAssociation:RoleAssociation":                                      "aws_grafana_role_association",
	"aws:grafana/workspaceApiKey:WorkspaceApiKey":                                      "aws_grafana_workspace_api_key",
	"aws:grafana/workspaceSamlConfiguration:WorkspaceSamlConfiguration":                "aws_grafana_workspace_saml_configuration",
	"aws:grafana/workspaceServiceAccount:WorkspaceServiceAccount":                      "aws_grafana_workspace_service_account",
	"aws:grafana/workspaceServiceAccountToken:WorkspaceServiceAccountToken":            "aws_grafana_workspace_service_account_token",
	"aws:cognito/user:User":                                                            "aws_cognito_user",
	"aws:cognito/userInGroup:UserInGroup":                                              "aws_cognito_user_in_group",
	"aws:cognito/userPoolUICustomization:UserPoolUICustomization":                      "aws_cognito_user_pool_ui_customization",
	"aws:cognito/riskConfiguration:RiskConfiguration":                                  "aws_cognito_risk_configuration",
	"aws:cognito/managedUserPoolClient:ManagedUserPoolClient":                          "aws_cognito_managed_user_pool_client",
	"aws:cognito/managedLoginBranding:ManagedLoginBranding":                            "aws_cognito_managed_login_branding",
	"aws:cognito/logDeliveryConfiguration:LogDeliveryConfiguration":                    "aws_cognito_log_delivery_configuration",
	"aws:cognito/identityPoolProviderPrincipalTag:IdentityPoolProviderPrincipalTag":    "aws_cognito_identity_pool_provider_principal_tag",
	"aws:datazone/assetType:AssetType":                                                 "aws_datazone_asset_type",
	"aws:datazone/environment:Environment":                                             "aws_datazone_environment",
	"aws:datazone/environmentBlueprintConfiguration:EnvironmentBlueprintConfiguration": "aws_datazone_environment_blueprint_configuration",
	"aws:datazone/environmentProfile:EnvironmentProfile":                               "aws_datazone_environment_profile",
	"aws:datazone/formType:FormType":                                                   "aws_datazone_form_type",
	"aws:datazone/glossary:Glossary":                                                   "aws_datazone_glossary",
	"aws:datazone/glossaryTerm:GlossaryTerm":                                           "aws_datazone_glossary_term",
	"aws:datazone/userProfile:UserProfile":                                             "aws_datazone_user_profile",

	// Round 31: MediaStore / MediaLive / IoT / Verified Permissions /
	// Verified Access / OAM / EventBridge Schemas / OpenSearch Ingestion.
	// All 27 types have a Pulumi token. Note the OSIS resources live under
	// the "opensearchingest" module, not "osis".
	"aws:mediastore/container:Container":                                                 "aws_media_store_container",
	"aws:mediastore/containerPolicy:ContainerPolicy":                                     "aws_media_store_container_policy",
	"aws:medialive/inputSecurityGroup:InputSecurityGroup":                                "aws_medialive_input_security_group",
	"aws:medialive/multiplex:Multiplex":                                                  "aws_medialive_multiplex",
	"aws:medialive/multiplexProgram:MultiplexProgram":                                    "aws_medialive_multiplex_program",
	"aws:iot/domainConfiguration:DomainConfiguration":                                    "aws_iot_domain_configuration",
	"aws:iot/eventConfigurations:EventConfigurations":                                    "aws_iot_event_configurations",
	"aws:iot/indexingConfiguration:IndexingConfiguration":                                "aws_iot_indexing_configuration",
	"aws:iot/loggingOptions:LoggingOptions":                                              "aws_iot_logging_options",
	"aws:iot/thingPrincipalAttachment:ThingPrincipalAttachment":                          "aws_iot_thing_principal_attachment",
	"aws:verifiedpermissions/identitySource:IdentitySource":                              "aws_verifiedpermissions_identity_source",
	"aws:verifiedpermissions/policy:Policy":                                              "aws_verifiedpermissions_policy",
	"aws:verifiedpermissions/policyTemplate:PolicyTemplate":                              "aws_verifiedpermissions_policy_template",
	"aws:verifiedpermissions/schema:Schema":                                              "aws_verifiedpermissions_schema",
	"aws:verifiedaccess/trustProvider:TrustProvider":                                     "aws_verifiedaccess_trust_provider",
	"aws:verifiedaccess/instanceLoggingConfiguration:InstanceLoggingConfiguration":       "aws_verifiedaccess_instance_logging_configuration",
	"aws:verifiedaccess/instanceTrustProviderAttachment:InstanceTrustProviderAttachment": "aws_verifiedaccess_instance_trust_provider_attachment",
	"aws:oam/link:Link":                                      "aws_oam_link",
	"aws:oam/sink:Sink":                                      "aws_oam_sink",
	"aws:oam/sinkPolicy:SinkPolicy":                          "aws_oam_sink_policy",
	"aws:schemas/discoverer:Discoverer":                      "aws_schemas_discoverer",
	"aws:schemas/registry:Registry":                          "aws_schemas_registry",
	"aws:schemas/registryPolicy:RegistryPolicy":              "aws_schemas_registry_policy",
	"aws:schemas/schema:Schema":                              "aws_schemas_schema",
	"aws:opensearchingest/pipeline:Pipeline":                 "aws_osis_pipeline",
	"aws:opensearchingest/pipelineEndpoint:PipelineEndpoint": "aws_osis_pipeline_endpoint",
	"aws:opensearchingest/resourcePolicy:ResourcePolicy":     "aws_osis_resource_policy",

	// Round 32: Transfer Family / Network Firewall / Network Monitor /
	// Direct Connect hosted VIFs. All 27 types have a Pulumi token. Note
	// "hostedTransitVirtualInterfaceAcceptor" (spelled -or), whereas the
	// private/public variants and the Terraform resource names all use
	// "accepter" (-er).
	"aws:transfer/access:Access":                                    "aws_transfer_access",
	"aws:transfer/agreement:Agreement":                              "aws_transfer_agreement",
	"aws:transfer/certificate:Certificate":                          "aws_transfer_certificate",
	"aws:transfer/connector:Connector":                              "aws_transfer_connector",
	"aws:transfer/hostKey:HostKey":                                  "aws_transfer_host_key",
	"aws:transfer/profile:Profile":                                  "aws_transfer_profile",
	"aws:transfer/sshKey:SshKey":                                    "aws_transfer_ssh_key",
	"aws:transfer/tag:Tag":                                          "aws_transfer_tag",
	"aws:transfer/webApp:WebApp":                                    "aws_transfer_web_app",
	"aws:transfer/webAppCustomization:WebAppCustomization":          "aws_transfer_web_app_customization",
	"aws:transfer/workflow:Workflow":                                "aws_transfer_workflow",
	"aws:networkfirewall/containerAssociation:ContainerAssociation": "aws_networkfirewall_container_association",
	"aws:networkfirewall/firewallTransitGatewayAttachmentAccepter:FirewallTransitGatewayAttachmentAccepter": "aws_networkfirewall_firewall_transit_gateway_attachment_accepter",
	"aws:networkfirewall/loggingConfiguration:LoggingConfiguration":                                         "aws_networkfirewall_logging_configuration",
	"aws:networkfirewall/resourcePolicy:ResourcePolicy":                                                     "aws_networkfirewall_resource_policy",
	"aws:networkfirewall/tlsInspectionConfiguration:TlsInspectionConfiguration":                             "aws_networkfirewall_tls_inspection_configuration",
	"aws:networkfirewall/vpcEndpointAssociation:VpcEndpointAssociation":                                     "aws_networkfirewall_vpc_endpoint_association",
	"aws:networkmonitor/monitor:Monitor":                                                                    "aws_networkmonitor_monitor",
	"aws:networkmonitor/probe:Probe":                                                                        "aws_networkmonitor_probe",
	"aws:directconnect/hostedPrivateVirtualInterface:HostedPrivateVirtualInterface":                         "aws_dx_hosted_private_virtual_interface",
	"aws:directconnect/hostedPrivateVirtualInterfaceAccepter:HostedPrivateVirtualInterfaceAccepter":         "aws_dx_hosted_private_virtual_interface_accepter",
	"aws:directconnect/hostedPublicVirtualInterface:HostedPublicVirtualInterface":                           "aws_dx_hosted_public_virtual_interface",
	"aws:directconnect/hostedPublicVirtualInterfaceAccepter:HostedPublicVirtualInterfaceAccepter":           "aws_dx_hosted_public_virtual_interface_accepter",
	"aws:directconnect/hostedTransitVirtualInterface:HostedTransitVirtualInterface":                         "aws_dx_hosted_transit_virtual_interface",
	"aws:directconnect/hostedTransitVirtualInterfaceAcceptor:HostedTransitVirtualInterfaceAcceptor":         "aws_dx_hosted_transit_virtual_interface_accepter",
	"aws:directconnect/hostedConnection:HostedConnection":                                                   "aws_dx_hosted_connection",
	"aws:directconnect/macsecKeyAssociation:MacsecKeyAssociation":                                           "aws_dx_macsec_key_association",

	// Round 33: GuardDuty / Macie / Detective / Security Lake. All 29 types
	// have a Pulumi token. Quirks: guardduty ipset token is "iPSet:IPSet";
	// aws_macie2_custom_data_identifier and aws_macie2_findings_filter live
	// under the legacy "macie" Pulumi module, not "macie2".
	"aws:guardduty/detectorFeature:DetectorFeature":                                   "aws_guardduty_detector_feature",
	"aws:guardduty/filter:Filter":                                                     "aws_guardduty_filter",
	"aws:guardduty/inviteAccepter:InviteAccepter":                                     "aws_guardduty_invite_accepter",
	"aws:guardduty/iPSet:IPSet":                                                       "aws_guardduty_ipset",
	"aws:guardduty/malwareProtectionPlan:MalwareProtectionPlan":                       "aws_guardduty_malware_protection_plan",
	"aws:guardduty/member:Member":                                                     "aws_guardduty_member",
	"aws:guardduty/memberDetectorFeature:MemberDetectorFeature":                       "aws_guardduty_member_detector_feature",
	"aws:guardduty/organizationAdminAccount:OrganizationAdminAccount":                 "aws_guardduty_organization_admin_account",
	"aws:guardduty/organizationConfiguration:OrganizationConfiguration":               "aws_guardduty_organization_configuration",
	"aws:guardduty/organizationConfigurationFeature:OrganizationConfigurationFeature": "aws_guardduty_organization_configuration_feature",
	"aws:guardduty/publishingDestination:PublishingDestination":                       "aws_guardduty_publishing_destination",
	"aws:guardduty/threatIntelSet:ThreatIntelSet":                                     "aws_guardduty_threatintelset",
	"aws:macie2/classificationExportConfiguration:ClassificationExportConfiguration":  "aws_macie2_classification_export_configuration",
	"aws:macie/customDataIdentifier:CustomDataIdentifier":                             "aws_macie2_custom_data_identifier",
	"aws:macie/findingsFilter:FindingsFilter":                                         "aws_macie2_findings_filter",
	"aws:macie2/invitationAccepter:InvitationAccepter":                                "aws_macie2_invitation_accepter",
	"aws:macie2/member:Member":                                                        "aws_macie2_member",
	"aws:macie2/organizationAdminAccount:OrganizationAdminAccount":                    "aws_macie2_organization_admin_account",
	"aws:macie2/organizationConfiguration:OrganizationConfiguration":                  "aws_macie2_organization_configuration",
	"aws:detective/graph:Graph":                                                       "aws_detective_graph",
	"aws:detective/invitationAccepter:InvitationAccepter":                             "aws_detective_invitation_accepter",
	"aws:detective/member:Member":                                                     "aws_detective_member",
	"aws:detective/organizationAdminAccount:OrganizationAdminAccount":                 "aws_detective_organization_admin_account",
	"aws:detective/organizationConfiguration:OrganizationConfiguration":               "aws_detective_organization_configuration",
	"aws:securitylake/awsLogSource:AwsLogSource":                                      "aws_securitylake_aws_log_source",
	"aws:securitylake/customLogSource:CustomLogSource":                                "aws_securitylake_custom_log_source",
	"aws:securitylake/dataLake:DataLake":                                              "aws_securitylake_data_lake",
	"aws:securitylake/subscriber:Subscriber":                                          "aws_securitylake_subscriber",
	"aws:securitylake/subscriberNotification:SubscriberNotification":                  "aws_securitylake_subscriber_notification",

	// Round 34: DataSync / Storage Gateway. All 23 types have a Pulumi token.
	// Pulumi's DataSync location tokens are wildly inconsistent -- efsLocation,
	// nfsLocation, s3Location and fsxOpenZfsFileSystem drop or reorder the
	// "location" prefix; locationFsxLustre / locationFsxWindows drop the
	// "FileSystem" suffix. Storage Gateway's cached iSCSI volume token is the
	// plural "cachesIscsiVolume".
	"aws:datasync/agent:Agent":                                           "aws_datasync_agent",
	"aws:datasync/task:Task":                                             "aws_datasync_task",
	"aws:datasync/locationAzureBlob:LocationAzureBlob":                   "aws_datasync_location_azure_blob",
	"aws:datasync/efsLocation:EfsLocation":                               "aws_datasync_location_efs",
	"aws:datasync/locationFsxLustre:LocationFsxLustre":                   "aws_datasync_location_fsx_lustre_file_system",
	"aws:datasync/locationFsxOntapFileSystem:LocationFsxOntapFileSystem": "aws_datasync_location_fsx_ontap_file_system",
	"aws:datasync/fsxOpenZfsFileSystem:FsxOpenZfsFileSystem":             "aws_datasync_location_fsx_openzfs_file_system",
	"aws:datasync/locationFsxWindows:LocationFsxWindows":                 "aws_datasync_location_fsx_windows_file_system",
	"aws:datasync/locationHdfs:LocationHdfs":                             "aws_datasync_location_hdfs",
	"aws:datasync/nfsLocation:NfsLocation":                               "aws_datasync_location_nfs",
	"aws:datasync/locationObjectStorage:LocationObjectStorage":           "aws_datasync_location_object_storage",
	"aws:datasync/s3Location:S3Location":                                 "aws_datasync_location_s3",
	"aws:datasync/locationSmb:LocationSmb":                               "aws_datasync_location_smb",
	"aws:storagegateway/cache:Cache":                                     "aws_storagegateway_cache",
	"aws:storagegateway/cachesIscsiVolume:CachesIscsiVolume":             "aws_storagegateway_cached_iscsi_volume",
	"aws:storagegateway/fileSystemAssociation:FileSystemAssociation":     "aws_storagegateway_file_system_association",
	"aws:storagegateway/gateway:Gateway":                                 "aws_storagegateway_gateway",
	"aws:storagegateway/nfsFileShare:NfsFileShare":                       "aws_storagegateway_nfs_file_share",
	"aws:storagegateway/smbFileShare:SmbFileShare":                       "aws_storagegateway_smb_file_share",
	"aws:storagegateway/storedIscsiVolume:StoredIscsiVolume":             "aws_storagegateway_stored_iscsi_volume",
	"aws:storagegateway/tapePool:TapePool":                               "aws_storagegateway_tape_pool",
	"aws:storagegateway/uploadBuffer:UploadBuffer":                       "aws_storagegateway_upload_buffer",
	"aws:storagegateway/workingStorage:WorkingStorage":                   "aws_storagegateway_working_storage",

	// Round 35: Image Builder / Service Catalog / AppStream. All 21 types
	// have a Pulumi token, all following the standard camelCase convention.
	"aws:imagebuilder/component:Component":                                           "aws_imagebuilder_component",
	"aws:imagebuilder/containerRecipe:ContainerRecipe":                               "aws_imagebuilder_container_recipe",
	"aws:imagebuilder/distributionConfiguration:DistributionConfiguration":           "aws_imagebuilder_distribution_configuration",
	"aws:imagebuilder/infrastructureConfiguration:InfrastructureConfiguration":       "aws_imagebuilder_infrastructure_configuration",
	"aws:imagebuilder/lifecyclePolicy:LifecyclePolicy":                               "aws_imagebuilder_lifecycle_policy",
	"aws:imagebuilder/workflow:Workflow":                                             "aws_imagebuilder_workflow",
	"aws:servicecatalog/budgetResourceAssociation:BudgetResourceAssociation":         "aws_servicecatalog_budget_resource_association",
	"aws:servicecatalog/constraint:Constraint":                                       "aws_servicecatalog_constraint",
	"aws:servicecatalog/organizationsAccess:OrganizationsAccess":                     "aws_servicecatalog_organizations_access",
	"aws:servicecatalog/portfolioShare:PortfolioShare":                               "aws_servicecatalog_portfolio_share",
	"aws:servicecatalog/principalPortfolioAssociation:PrincipalPortfolioAssociation": "aws_servicecatalog_principal_portfolio_association",
	"aws:servicecatalog/productPortfolioAssociation:ProductPortfolioAssociation":     "aws_servicecatalog_product_portfolio_association",
	"aws:servicecatalog/provisionedProduct:ProvisionedProduct":                       "aws_servicecatalog_provisioned_product",
	"aws:servicecatalog/provisioningArtifact:ProvisioningArtifact":                   "aws_servicecatalog_provisioning_artifact",
	"aws:servicecatalog/serviceAction:ServiceAction":                                 "aws_servicecatalog_service_action",
	"aws:servicecatalog/tagOption:TagOption":                                         "aws_servicecatalog_tag_option",
	"aws:servicecatalog/tagOptionResourceAssociation:TagOptionResourceAssociation":   "aws_servicecatalog_tag_option_resource_association",
	"aws:appstream/fleetStackAssociation:FleetStackAssociation":                      "aws_appstream_fleet_stack_association",
	"aws:appstream/imageBuilder:ImageBuilder":                                        "aws_appstream_image_builder",
	"aws:appstream/user:User":                                                        "aws_appstream_user",
	"aws:appstream/userStackAssociation:UserStackAssociation":                        "aws_appstream_user_stack_association",

	// Round 36: WorkSpaces Web / Amazon Managed Prometheus. All 26 types
	// have a Pulumi token. Prometheus lives under the "amp" module, and its
	// rule-group-namespace token drops the plural: ruleGroupNamespace.
	"aws:workspacesweb/browserSettings:BrowserSettings":                                           "aws_workspacesweb_browser_settings",
	"aws:workspacesweb/browserSettingsAssociation:BrowserSettingsAssociation":                     "aws_workspacesweb_browser_settings_association",
	"aws:workspacesweb/dataProtectionSettings:DataProtectionSettings":                             "aws_workspacesweb_data_protection_settings",
	"aws:workspacesweb/dataProtectionSettingsAssociation:DataProtectionSettingsAssociation":       "aws_workspacesweb_data_protection_settings_association",
	"aws:workspacesweb/identityProvider:IdentityProvider":                                         "aws_workspacesweb_identity_provider",
	"aws:workspacesweb/ipAccessSettings:IpAccessSettings":                                         "aws_workspacesweb_ip_access_settings",
	"aws:workspacesweb/ipAccessSettingsAssociation:IpAccessSettingsAssociation":                   "aws_workspacesweb_ip_access_settings_association",
	"aws:workspacesweb/networkSettings:NetworkSettings":                                           "aws_workspacesweb_network_settings",
	"aws:workspacesweb/networkSettingsAssociation:NetworkSettingsAssociation":                     "aws_workspacesweb_network_settings_association",
	"aws:workspacesweb/portal:Portal":                                                             "aws_workspacesweb_portal",
	"aws:workspacesweb/sessionLogger:SessionLogger":                                               "aws_workspacesweb_session_logger",
	"aws:workspacesweb/sessionLoggerAssociation:SessionLoggerAssociation":                         "aws_workspacesweb_session_logger_association",
	"aws:workspacesweb/trustStore:TrustStore":                                                     "aws_workspacesweb_trust_store",
	"aws:workspacesweb/trustStoreAssociation:TrustStoreAssociation":                               "aws_workspacesweb_trust_store_association",
	"aws:workspacesweb/userAccessLoggingSettings:UserAccessLoggingSettings":                       "aws_workspacesweb_user_access_logging_settings",
	"aws:workspacesweb/userAccessLoggingSettingsAssociation:UserAccessLoggingSettingsAssociation": "aws_workspacesweb_user_access_logging_settings_association",
	"aws:workspacesweb/userSettings:UserSettings":                                                 "aws_workspacesweb_user_settings",
	"aws:workspacesweb/userSettingsAssociation:UserSettingsAssociation":                           "aws_workspacesweb_user_settings_association",
	"aws:amp/alertManagerDefinition:AlertManagerDefinition":                                       "aws_prometheus_alert_manager_definition",
	"aws:amp/anomalyDetector:AnomalyDetector":                                                     "aws_prometheus_anomaly_detector",
	"aws:amp/queryLoggingConfiguration:QueryLoggingConfiguration":                                 "aws_prometheus_query_logging_configuration",
	"aws:amp/resourcePolicy:ResourcePolicy":                                                       "aws_prometheus_resource_policy",
	"aws:amp/ruleGroupNamespace:RuleGroupNamespace":                                               "aws_prometheus_rule_group_namespace",
	"aws:amp/scraper:Scraper":                                                                     "aws_prometheus_scraper",
	"aws:amp/scraperLoggingConfiguration:ScraperLoggingConfiguration":                             "aws_prometheus_scraper_logging_configuration",
	"aws:amp/workspaceConfiguration:WorkspaceConfiguration":                                       "aws_prometheus_workspace_configuration",

	// Round 37: Amazon SES (v1 + v2). All 25 types have a Pulumi token.
	// Note aws_ses_domain_mail_from's token drops the "domain": ses/mailFrom.
	"aws:sesv2/accountSuppressionAttributes:AccountSuppressionAttributes":         "aws_sesv2_account_suppression_attributes",
	"aws:sesv2/accountVdmAttributes:AccountVdmAttributes":                         "aws_sesv2_account_vdm_attributes",
	"aws:sesv2/configurationSetEventDestination:ConfigurationSetEventDestination": "aws_sesv2_configuration_set_event_destination",
	"aws:sesv2/contactList:ContactList":                                           "aws_sesv2_contact_list",
	"aws:sesv2/dedicatedIpAssignment:DedicatedIpAssignment":                       "aws_sesv2_dedicated_ip_assignment",
	"aws:sesv2/dedicatedIpPool:DedicatedIpPool":                                   "aws_sesv2_dedicated_ip_pool",
	"aws:sesv2/emailIdentity:EmailIdentity":                                       "aws_sesv2_email_identity",
	"aws:sesv2/emailIdentityFeedbackAttributes:EmailIdentityFeedbackAttributes":   "aws_sesv2_email_identity_feedback_attributes",
	"aws:sesv2/emailIdentityMailFromAttributes:EmailIdentityMailFromAttributes":   "aws_sesv2_email_identity_mail_from_attributes",
	"aws:sesv2/emailIdentityPolicy:EmailIdentityPolicy":                           "aws_sesv2_email_identity_policy",
	"aws:sesv2/multiRegionEndpoint:MultiRegionEndpoint":                           "aws_sesv2_multi_region_endpoint",
	"aws:sesv2/tenant:Tenant":                                                     "aws_sesv2_tenant",
	"aws:sesv2/tenantResourceAssociation:TenantResourceAssociation":               "aws_sesv2_tenant_resource_association",
	"aws:ses/activeReceiptRuleSet:ActiveReceiptRuleSet":                           "aws_ses_active_receipt_rule_set",
	"aws:ses/configurationSet:ConfigurationSet":                                   "aws_ses_configuration_set",
	"aws:ses/domainDkim:DomainDkim":                                               "aws_ses_domain_dkim",
	"aws:ses/domainIdentityVerification:DomainIdentityVerification":               "aws_ses_domain_identity_verification",
	"aws:ses/mailFrom:MailFrom":                                                   "aws_ses_domain_mail_from",
	"aws:ses/eventDestination:EventDestination":                                   "aws_ses_event_destination",
	"aws:ses/identityNotificationTopic:IdentityNotificationTopic":                 "aws_ses_identity_notification_topic",
	"aws:ses/identityPolicy:IdentityPolicy":                                       "aws_ses_identity_policy",
	"aws:ses/receiptFilter:ReceiptFilter":                                         "aws_ses_receipt_filter",
	"aws:ses/receiptRule:ReceiptRule":                                             "aws_ses_receipt_rule",
	"aws:ses/receiptRuleSet:ReceiptRuleSet":                                       "aws_ses_receipt_rule_set",
	"aws:ses/template:Template":                                                   "aws_ses_template",

	// Round 38: AWS Backup / Amazon Location Service / Amazon MSK. All 20
	// types have a Pulumi token. Quirks: backup/logicallyAirGappedVault drops
	// "Backup"; location/routeCalculation (not "routeCalculator");
	// location/trackerAssociation (not "trackerConsumer").
	"aws:backup/framework:Framework":                                    "aws_backup_framework",
	"aws:backup/globalSettings:GlobalSettings":                          "aws_backup_global_settings",
	"aws:backup/logicallyAirGappedVault:LogicallyAirGappedVault":        "aws_backup_logically_air_gapped_vault",
	"aws:backup/regionSettings:RegionSettings":                          "aws_backup_region_settings",
	"aws:backup/restoreTestingPlan:RestoreTestingPlan":                  "aws_backup_restore_testing_plan",
	"aws:backup/restoreTestingSelection:RestoreTestingSelection":        "aws_backup_restore_testing_selection",
	"aws:backup/vaultLockConfiguration:VaultLockConfiguration":          "aws_backup_vault_lock_configuration",
	"aws:backup/vaultNotifications:VaultNotifications":                  "aws_backup_vault_notifications",
	"aws:location/geofenceCollection:GeofenceCollection":                "aws_location_geofence_collection",
	"aws:location/map:Map":                                              "aws_location_map",
	"aws:location/placeIndex:PlaceIndex":                                "aws_location_place_index",
	"aws:location/routeCalculation:RouteCalculation":                    "aws_location_route_calculator",
	"aws:location/tracker:Tracker":                                      "aws_location_tracker",
	"aws:location/trackerAssociation:TrackerAssociation":                "aws_location_tracker_association",
	"aws:msk/clusterPolicy:ClusterPolicy":                               "aws_msk_cluster_policy",
	"aws:msk/replicator:Replicator":                                     "aws_msk_replicator",
	"aws:msk/scramSecretAssociation:ScramSecretAssociation":             "aws_msk_scram_secret_association",
	"aws:msk/singleScramSecretAssociation:SingleScramSecretAssociation": "aws_msk_single_scram_secret_association",
	"aws:msk/topic:Topic":                                               "aws_msk_topic",
	"aws:msk/vpcConnection:VpcConnection":                               "aws_msk_vpc_connection",

	// Round 39: AppSync / Directory Service / Chime Voice Connector. All 22
	// types have a Pulumi token. Directory Service lives under the
	// "directoryservice" module -- note serviceRegion:ServiceRegion is
	// aws_directory_service_region.
	"aws:appsync/api:Api":                                                                 "aws_appsync_api",
	"aws:appsync/apiCache:ApiCache":                                                       "aws_appsync_api_cache",
	"aws:appsync/apiKey:ApiKey":                                                           "aws_appsync_api_key",
	"aws:appsync/channelNamespace:ChannelNamespace":                                       "aws_appsync_channel_namespace",
	"aws:appsync/domainName:DomainName":                                                   "aws_appsync_domain_name",
	"aws:appsync/domainNameApiAssociation:DomainNameApiAssociation":                       "aws_appsync_domain_name_api_association",
	"aws:appsync/sourceApiAssociation:SourceApiAssociation":                               "aws_appsync_source_api_association",
	"aws:appsync/type:Type":                                                               "aws_appsync_type",
	"aws:directoryservice/conditionalForwarder:ConditionalForwarder":                      "aws_directory_service_conditional_forwarder",
	"aws:directoryservice/logSubscription:LogSubscription":                                "aws_directory_service_log_subscription",
	"aws:directoryservice/radiusSettings:RadiusSettings":                                  "aws_directory_service_radius_settings",
	"aws:directoryservice/serviceRegion:ServiceRegion":                                    "aws_directory_service_region",
	"aws:directoryservice/sharedDirectory:SharedDirectory":                                "aws_directory_service_shared_directory",
	"aws:directoryservice/sharedDirectoryAccepter:SharedDirectoryAccepter":                "aws_directory_service_shared_directory_accepter",
	"aws:directoryservice/trust:Trust":                                                    "aws_directory_service_trust",
	"aws:chime/voiceConnector:VoiceConnector":                                             "aws_chime_voice_connector",
	"aws:chime/voiceConnectorGroup:VoiceConnectorGroup":                                   "aws_chime_voice_connector_group",
	"aws:chime/voiceConnectorLogging:VoiceConnectorLogging":                               "aws_chime_voice_connector_logging",
	"aws:chime/voiceConnectorOrigination:VoiceConnectorOrigination":                       "aws_chime_voice_connector_origination",
	"aws:chime/voiceConnectorStreaming:VoiceConnectorStreaming":                           "aws_chime_voice_connector_streaming",
	"aws:chime/voiceConnectorTermination:VoiceConnectorTermination":                       "aws_chime_voice_connector_termination",
	"aws:chime/voiceConnectorTerminationCredentials:VoiceConnectorTerminationCredentials": "aws_chime_voice_connector_termination_credentials",

	// Round 40: AWS Audit Manager / AWS Lake Formation. All 15 types have a
	// Pulumi token, all standard camelCase (LfTag / LfTagExpression).
	"aws:auditmanager/accountRegistration:AccountRegistration":                                   "aws_auditmanager_account_registration",
	"aws:auditmanager/assessment:Assessment":                                                     "aws_auditmanager_assessment",
	"aws:auditmanager/assessmentDelegation:AssessmentDelegation":                                 "aws_auditmanager_assessment_delegation",
	"aws:auditmanager/assessmentReport:AssessmentReport":                                         "aws_auditmanager_assessment_report",
	"aws:auditmanager/control:Control":                                                           "aws_auditmanager_control",
	"aws:auditmanager/framework:Framework":                                                       "aws_auditmanager_framework",
	"aws:auditmanager/frameworkShare:FrameworkShare":                                             "aws_auditmanager_framework_share",
	"aws:auditmanager/organizationAdminAccountRegistration:OrganizationAdminAccountRegistration": "aws_auditmanager_organization_admin_account_registration",
	"aws:lakeformation/dataLakeSettings:DataLakeSettings":                                        "aws_lakeformation_data_lake_settings",
	"aws:lakeformation/identityCenterConfiguration:IdentityCenterConfiguration":                  "aws_lakeformation_identity_center_configuration",
	"aws:lakeformation/lfTag:LfTag":                                                              "aws_lakeformation_lf_tag",
	"aws:lakeformation/lfTagExpression:LfTagExpression":                                          "aws_lakeformation_lf_tag_expression",
	"aws:lakeformation/optIn:OptIn":                                                              "aws_lakeformation_opt_in",
	"aws:lakeformation/resourceLfTag:ResourceLfTag":                                              "aws_lakeformation_resource_lf_tag",
	"aws:lakeformation/resourceLfTags:ResourceLfTags":                                            "aws_lakeformation_resource_lf_tags",

	// Round 41: WAF classic + WAF Regional. All 25 types have a Pulumi
	// token -- note ipSet:IpSet and webAcl:WebAcl (not IPSet/WebACL).
	"aws:waf/byteMatchSet:ByteMatchSet":                         "aws_waf_byte_match_set",
	"aws:waf/geoMatchSet:GeoMatchSet":                           "aws_waf_geo_match_set",
	"aws:waf/ipSet:IpSet":                                       "aws_waf_ipset",
	"aws:waf/rateBasedRule:RateBasedRule":                       "aws_waf_rate_based_rule",
	"aws:waf/regexMatchSet:RegexMatchSet":                       "aws_waf_regex_match_set",
	"aws:waf/regexPatternSet:RegexPatternSet":                   "aws_waf_regex_pattern_set",
	"aws:waf/rule:Rule":                                         "aws_waf_rule",
	"aws:waf/ruleGroup:RuleGroup":                               "aws_waf_rule_group",
	"aws:waf/sizeConstraintSet:SizeConstraintSet":               "aws_waf_size_constraint_set",
	"aws:waf/sqlInjectionMatchSet:SqlInjectionMatchSet":         "aws_waf_sql_injection_match_set",
	"aws:waf/webAcl:WebAcl":                                     "aws_waf_web_acl",
	"aws:waf/xssMatchSet:XssMatchSet":                           "aws_waf_xss_match_set",
	"aws:wafregional/byteMatchSet:ByteMatchSet":                 "aws_wafregional_byte_match_set",
	"aws:wafregional/geoMatchSet:GeoMatchSet":                   "aws_wafregional_geo_match_set",
	"aws:wafregional/ipSet:IpSet":                               "aws_wafregional_ipset",
	"aws:wafregional/rateBasedRule:RateBasedRule":               "aws_wafregional_rate_based_rule",
	"aws:wafregional/regexMatchSet:RegexMatchSet":               "aws_wafregional_regex_match_set",
	"aws:wafregional/regexPatternSet:RegexPatternSet":           "aws_wafregional_regex_pattern_set",
	"aws:wafregional/rule:Rule":                                 "aws_wafregional_rule",
	"aws:wafregional/ruleGroup:RuleGroup":                       "aws_wafregional_rule_group",
	"aws:wafregional/sizeConstraintSet:SizeConstraintSet":       "aws_wafregional_size_constraint_set",
	"aws:wafregional/sqlInjectionMatchSet:SqlInjectionMatchSet": "aws_wafregional_sql_injection_match_set",
	"aws:wafregional/webAcl:WebAcl":                             "aws_wafregional_web_acl",
	"aws:wafregional/xssMatchSet:XssMatchSet":                   "aws_wafregional_xss_match_set",
	"aws:wafregional/webAclAssociation:WebAclAssociation":       "aws_wafregional_web_acl_association",

	// Round 42: S3 Control + SSO Admin. All 28 types have a Pulumi token,
	// all under the s3control / ssoadmin modules with standard camelCase.
	"aws:s3control/accessGrant:AccessGrant":                                                            "aws_s3control_access_grant",
	"aws:s3control/accessGrantsInstance:AccessGrantsInstance":                                          "aws_s3control_access_grants_instance",
	"aws:s3control/accessGrantsInstanceResourcePolicy:AccessGrantsInstanceResourcePolicy":              "aws_s3control_access_grants_instance_resource_policy",
	"aws:s3control/accessGrantsLocation:AccessGrantsLocation":                                          "aws_s3control_access_grants_location",
	"aws:s3control/accessPointPolicy:AccessPointPolicy":                                                "aws_s3control_access_point_policy",
	"aws:s3control/bucket:Bucket":                                                                      "aws_s3control_bucket",
	"aws:s3control/bucketLifecycleConfiguration:BucketLifecycleConfiguration":                          "aws_s3control_bucket_lifecycle_configuration",
	"aws:s3control/bucketPolicy:BucketPolicy":                                                          "aws_s3control_bucket_policy",
	"aws:s3control/directoryBucketAccessPointScope:DirectoryBucketAccessPointScope":                    "aws_s3control_directory_bucket_access_point_scope",
	"aws:s3control/multiRegionAccessPoint:MultiRegionAccessPoint":                                      "aws_s3control_multi_region_access_point",
	"aws:s3control/multiRegionAccessPointPolicy:MultiRegionAccessPointPolicy":                          "aws_s3control_multi_region_access_point_policy",
	"aws:s3control/multiRegionAccessPointRoutes:MultiRegionAccessPointRoutes":                          "aws_s3control_multi_region_access_point_routes",
	"aws:s3control/objectLambdaAccessPointPolicy:ObjectLambdaAccessPointPolicy":                        "aws_s3control_object_lambda_access_point_policy",
	"aws:s3control/storageLensConfiguration:StorageLensConfiguration":                                  "aws_s3control_storage_lens_configuration",
	"aws:ssoadmin/accountAssignment:AccountAssignment":                                                 "aws_ssoadmin_account_assignment",
	"aws:ssoadmin/application:Application":                                                             "aws_ssoadmin_application",
	"aws:ssoadmin/applicationAccessScope:ApplicationAccessScope":                                       "aws_ssoadmin_application_access_scope",
	"aws:ssoadmin/applicationAssignment:ApplicationAssignment":                                         "aws_ssoadmin_application_assignment",
	"aws:ssoadmin/applicationAssignmentConfiguration:ApplicationAssignmentConfiguration":               "aws_ssoadmin_application_assignment_configuration",
	"aws:ssoadmin/customerManagedPolicyAttachment:CustomerManagedPolicyAttachment":                     "aws_ssoadmin_customer_managed_policy_attachment",
	"aws:ssoadmin/customerManagedPolicyAttachmentsExclusive:CustomerManagedPolicyAttachmentsExclusive": "aws_ssoadmin_customer_managed_policy_attachments_exclusive",
	"aws:ssoadmin/instanceAccessControlAttributes:InstanceAccessControlAttributes":                     "aws_ssoadmin_instance_access_control_attributes",
	"aws:ssoadmin/managedPolicyAttachment:ManagedPolicyAttachment":                                     "aws_ssoadmin_managed_policy_attachment",
	"aws:ssoadmin/managedPolicyAttachmentsExclusive:ManagedPolicyAttachmentsExclusive":                 "aws_ssoadmin_managed_policy_attachments_exclusive",
	"aws:ssoadmin/permissionSetInlinePolicy:PermissionSetInlinePolicy":                                 "aws_ssoadmin_permission_set_inline_policy",
	"aws:ssoadmin/permissionsBoundaryAttachment:PermissionsBoundaryAttachment":                         "aws_ssoadmin_permissions_boundary_attachment",
	"aws:ssoadmin/region:Region":                                                                       "aws_ssoadmin_region",
	"aws:ssoadmin/trustedTokenIssuer:TrustedTokenIssuer":                                               "aws_ssoadmin_trusted_token_issuer",

	// Round 43: VPC endpoint / peering / security-group sub-resources. 20 of
	// the 21 have a Pulumi token (aws_vpc_endpoint_security_group_association
	// has none). Some live under the newer "vpc" module rather than "ec2",
	// and vpcEndpointServiceAllowedPrinciple is spelled "-iple" (a pulumi typo).
	"aws:ec2/vpcEndpointConnectionAccepter:VpcEndpointConnectionAccepter":                     "aws_vpc_endpoint_connection_accepter",
	"aws:ec2/vpcEndpointConnectionNotification:VpcEndpointConnectionNotification":             "aws_vpc_endpoint_connection_notification",
	"aws:ec2/vpcEndpointPolicy:VpcEndpointPolicy":                                             "aws_vpc_endpoint_policy",
	"aws:vpc/endpointPrivateDns:EndpointPrivateDns":                                           "aws_vpc_endpoint_private_dns",
	"aws:ec2/vpcEndpointRouteTableAssociation:VpcEndpointRouteTableAssociation":               "aws_vpc_endpoint_route_table_association",
	"aws:ec2/vpcEndpointService:VpcEndpointService":                                           "aws_vpc_endpoint_service",
	"aws:ec2/vpcEndpointServiceAllowedPrinciple:VpcEndpointServiceAllowedPrinciple":           "aws_vpc_endpoint_service_allowed_principal",
	"aws:vpc/endpointServicePrivateDnsVerification:EndpointServicePrivateDnsVerification":     "aws_vpc_endpoint_service_private_dns_verification",
	"aws:ec2/vpcEndpointSubnetAssociation:VpcEndpointSubnetAssociation":                       "aws_vpc_endpoint_subnet_association",
	"aws:ec2/vpcIpv4CidrBlockAssociation:VpcIpv4CidrBlockAssociation":                         "aws_vpc_ipv4_cidr_block_association",
	"aws:ec2/vpcIpv6CidrBlockAssociation:VpcIpv6CidrBlockAssociation":                         "aws_vpc_ipv6_cidr_block_association",
	"aws:ec2/vpcPeeringConnectionAccepter:VpcPeeringConnectionAccepter":                       "aws_vpc_peering_connection_accepter",
	"aws:ec2/peeringConnectionOptions:PeeringConnectionOptions":                               "aws_vpc_peering_connection_options",
	"aws:vpc/securityGroupEgressRule:SecurityGroupEgressRule":                                 "aws_vpc_security_group_egress_rule",
	"aws:vpc/securityGroupIngressRule:SecurityGroupIngressRule":                               "aws_vpc_security_group_ingress_rule",
	"aws:ec2/vpcSecurityGroupRulesExclusive:VpcSecurityGroupRulesExclusive":                   "aws_vpc_security_group_rules_exclusive",
	"aws:vpc/securityGroupVpcAssociation:SecurityGroupVpcAssociation":                         "aws_vpc_security_group_vpc_association",
	"aws:ec2/vpcBlockPublicAccessOptions:VpcBlockPublicAccessOptions":                         "aws_vpc_block_public_access_options",
	"aws:ec2/vpcBlockPublicAccessExclusion:VpcBlockPublicAccessExclusion":                     "aws_vpc_block_public_access_exclusion",
	"aws:ec2/vpcNetworkPerformanceMetricSubscription:VpcNetworkPerformanceMetricSubscription": "aws_vpc_network_performance_metric_subscription",

	// Round 44: EC2 leftovers. 17 of the 18 have a Pulumi token
	// (aws_ec2_instance_state has none).
	"aws:ec2/allowedImagesSettings:AllowedImagesSettings":           "aws_ec2_allowed_images_settings",
	"aws:ec2/availabilityZoneGroup:AvailabilityZoneGroup":           "aws_ec2_availability_zone_group",
	"aws:ec2/capacityBlockReservation:CapacityBlockReservation":     "aws_ec2_capacity_block_reservation",
	"aws:ec2/carrierGateway:CarrierGateway":                         "aws_ec2_carrier_gateway",
	"aws:ec2/defaultCreditSpecification:DefaultCreditSpecification": "aws_ec2_default_credit_specification",
	"aws:ec2/fleet:Fleet":                                   "aws_ec2_fleet",
	"aws:ec2/localGatewayRoute:LocalGatewayRoute":           "aws_ec2_local_gateway_route",
	"aws:ec2/localGatewayRouteTable:LocalGatewayRouteTable": "aws_ec2_local_gateway_route_table",
	"aws:ec2/localGatewayRouteTableVirtualInterfaceGroupAssociation:LocalGatewayRouteTableVirtualInterfaceGroupAssociation": "aws_ec2_local_gateway_route_table_virtual_interface_group_association",
	"aws:ec2/localGatewayRouteTableVpcAssociation:LocalGatewayRouteTableVpcAssociation":                                     "aws_ec2_local_gateway_route_table_vpc_association",
	"aws:ec2/networkInsightsAccessScope:NetworkInsightsAccessScope":                                                         "aws_ec2_network_insights_access_scope",
	"aws:ec2/networkInsightsAnalysis:NetworkInsightsAnalysis":                                                               "aws_ec2_network_insights_analysis",
	"aws:ec2/networkInsightsPath:NetworkInsightsPath":                                                                       "aws_ec2_network_insights_path",
	"aws:ec2/secondaryNetwork:SecondaryNetwork":                                                                             "aws_ec2_secondary_network",
	"aws:ec2/secondarySubnet:SecondarySubnet":                                                                               "aws_ec2_secondary_subnet",
	"aws:ec2/subnetCidrReservation:SubnetCidrReservation":                                                                   "aws_ec2_subnet_cidr_reservation",
	"aws:ec2/tag:Tag": "aws_ec2_tag",

	// Round 45: IAM sub-resources. All 19 have a Pulumi token -- note
	// sshKey:SshKey and virtualMfaDevice:VirtualMfaDevice.
	"aws:iam/accountAlias:AccountAlias":                                       "aws_iam_account_alias",
	"aws:iam/groupMembership:GroupMembership":                                 "aws_iam_group_membership",
	"aws:iam/groupPolicy:GroupPolicy":                                         "aws_iam_group_policy",
	"aws:iam/groupPoliciesExclusive:GroupPoliciesExclusive":                   "aws_iam_group_policies_exclusive",
	"aws:iam/groupPolicyAttachmentsExclusive:GroupPolicyAttachmentsExclusive": "aws_iam_group_policy_attachments_exclusive",
	"aws:iam/organizationsFeatures:OrganizationsFeatures":                     "aws_iam_organizations_features",
	"aws:iam/outboundWebIdentityFederation:OutboundWebIdentityFederation":     "aws_iam_outbound_web_identity_federation",
	"aws:iam/rolePoliciesExclusive:RolePoliciesExclusive":                     "aws_iam_role_policies_exclusive",
	"aws:iam/rolePolicyAttachmentsExclusive:RolePolicyAttachmentsExclusive":   "aws_iam_role_policy_attachments_exclusive",
	"aws:iam/securityTokenServicePreferences:SecurityTokenServicePreferences": "aws_iam_security_token_service_preferences",
	"aws:iam/serviceLinkedRole:ServiceLinkedRole":                             "aws_iam_service_linked_role",
	"aws:iam/serviceSpecificCredential:ServiceSpecificCredential":             "aws_iam_service_specific_credential",
	"aws:iam/signingCertificate:SigningCertificate":                           "aws_iam_signing_certificate",
	"aws:iam/userGroupMembership:UserGroupMembership":                         "aws_iam_user_group_membership",
	"aws:iam/userLoginProfile:UserLoginProfile":                               "aws_iam_user_login_profile",
	"aws:iam/userPoliciesExclusive:UserPoliciesExclusive":                     "aws_iam_user_policies_exclusive",
	"aws:iam/userPolicyAttachmentsExclusive:UserPolicyAttachmentsExclusive":   "aws_iam_user_policy_attachments_exclusive",
	"aws:iam/sshKey:SshKey":                                                   "aws_iam_user_ssh_key",
	"aws:iam/virtualMfaDevice:VirtualMfaDevice":                               "aws_iam_virtual_mfa_device",

	// Round 46: OpenSearch / OpenSearch Serverless / App Runner. All 21 have
	// a Pulumi token -- the OpenSearch Serverless resources live under the
	// "opensearch" module with a "serverless" prefix.
	"aws:opensearch/application:Application":                                                      "aws_opensearch_application",
	"aws:opensearch/authorizeVpcEndpointAccess:AuthorizeVpcEndpointAccess":                        "aws_opensearch_authorize_vpc_endpoint_access",
	"aws:opensearch/domainPolicy:DomainPolicy":                                                    "aws_opensearch_domain_policy",
	"aws:opensearch/domainSamlOptions:DomainSamlOptions":                                          "aws_opensearch_domain_saml_options",
	"aws:opensearch/inboundConnectionAccepter:InboundConnectionAccepter":                          "aws_opensearch_inbound_connection_accepter",
	"aws:opensearch/outboundConnection:OutboundConnection":                                        "aws_opensearch_outbound_connection",
	"aws:opensearch/package:Package":                                                              "aws_opensearch_package",
	"aws:opensearch/packageAssociation:PackageAssociation":                                        "aws_opensearch_package_association",
	"aws:opensearch/vpcEndpoint:VpcEndpoint":                                                      "aws_opensearch_vpc_endpoint",
	"aws:opensearch/serverlessAccessPolicy:ServerlessAccessPolicy":                                "aws_opensearchserverless_access_policy",
	"aws:opensearch/serverlessCollectionGroup:ServerlessCollectionGroup":                          "aws_opensearchserverless_collection_group",
	"aws:opensearch/serverlessLifecyclePolicy:ServerlessLifecyclePolicy":                          "aws_opensearchserverless_lifecycle_policy",
	"aws:opensearch/serverlessSecurityConfig:ServerlessSecurityConfig":                            "aws_opensearchserverless_security_config",
	"aws:opensearch/serverlessSecurityPolicy:ServerlessSecurityPolicy":                            "aws_opensearchserverless_security_policy",
	"aws:opensearch/serverlessVpcEndpoint:ServerlessVpcEndpoint":                                  "aws_opensearchserverless_vpc_endpoint",
	"aws:apprunner/autoScalingConfigurationVersion:AutoScalingConfigurationVersion":               "aws_apprunner_auto_scaling_configuration_version",
	"aws:apprunner/customDomainAssociation:CustomDomainAssociation":                               "aws_apprunner_custom_domain_association",
	"aws:apprunner/defaultAutoScalingConfigurationVersion:DefaultAutoScalingConfigurationVersion": "aws_apprunner_default_auto_scaling_configuration_version",
	"aws:apprunner/deployment:Deployment":                                                         "aws_apprunner_deployment",
	"aws:apprunner/observabilityConfiguration:ObservabilityConfiguration":                         "aws_apprunner_observability_configuration",
	"aws:apprunner/vpcIngressConnection:VpcIngressConnection":                                     "aws_apprunner_vpc_ingress_connection",

	// Round 47: RAM / Organizations / User Notifications. All 20 have a Pulumi token.
	"aws:ram/permission:Permission":                                                                                     "aws_ram_permission",
	"aws:ram/principalAssociation:PrincipalAssociation":                                                                 "aws_ram_principal_association",
	"aws:ram/resourceAssociation:ResourceAssociation":                                                                   "aws_ram_resource_association",
	"aws:ram/resourceShareAccepter:ResourceShareAccepter":                                                               "aws_ram_resource_share_accepter",
	"aws:ram/resourceShareAssociationsExclusive:ResourceShareAssociationsExclusive":                                     "aws_ram_resource_share_associations_exclusive",
	"aws:ram/sharingWithOrganization:SharingWithOrganization":                                                           "aws_ram_sharing_with_organization",
	"aws:organizations/awsServiceAccess:AwsServiceAccess":                                                               "aws_organizations_aws_service_access",
	"aws:organizations/delegatedAdministrator:DelegatedAdministrator":                                                   "aws_organizations_delegated_administrator",
	"aws:organizations/organization:Organization":                                                                       "aws_organizations_organization",
	"aws:organizations/policyAttachment:PolicyAttachment":                                                               "aws_organizations_policy_attachment",
	"aws:organizations/resourcePolicy:ResourcePolicy":                                                                   "aws_organizations_resource_policy",
	"aws:organizations/tag:Tag":                                                                                         "aws_organizations_tag",
	"aws:notifications/channelAssociation:ChannelAssociation":                                                           "aws_notifications_channel_association",
	"aws:notifications/eventRule:EventRule":                                                                             "aws_notifications_event_rule",
	"aws:notifications/managedNotificationAccountContactAssociation:ManagedNotificationAccountContactAssociation":       "aws_notifications_managed_notification_account_contact_association",
	"aws:notifications/managedNotificationAdditionalChannelAssociation:ManagedNotificationAdditionalChannelAssociation": "aws_notifications_managed_notification_additional_channel_association",
	"aws:notifications/notificationConfiguration:NotificationConfiguration":                                             "aws_notifications_notification_configuration",
	"aws:notifications/notificationHub:NotificationHub":                                                                 "aws_notifications_notification_hub",
	"aws:notifications/organizationalUnitAssociation:OrganizationalUnitAssociation":                                     "aws_notifications_organizational_unit_association",
	"aws:notifications/organizationsAccess:OrganizationsAccess":                                                         "aws_notifications_organizations_access",

	// Round 48: Shield / Cost Explorer / Service Quotas / Kinesis. All 19
	// have a Pulumi token -- Cost Explorer is the "costexplorer" module, and
	// the Kinesis Video / Analytics resources are kinesis/videoStream and
	// kinesis/analyticsApplication.
	"aws:shield/applicationLayerAutomaticResponse:ApplicationLayerAutomaticResponse": "aws_shield_application_layer_automatic_response",
	"aws:shield/drtAccessLogBucketAssociation:DrtAccessLogBucketAssociation":         "aws_shield_drt_access_log_bucket_association",
	"aws:shield/drtAccessRoleArnAssociation:DrtAccessRoleArnAssociation":             "aws_shield_drt_access_role_arn_association",
	"aws:shield/proactiveEngagement:ProactiveEngagement":                             "aws_shield_proactive_engagement",
	"aws:shield/protectionHealthCheckAssociation:ProtectionHealthCheckAssociation":   "aws_shield_protection_health_check_association",
	"aws:shield/subscription:Subscription":                                           "aws_shield_subscription",
	"aws:costexplorer/anomalyMonitor:AnomalyMonitor":                                 "aws_ce_anomaly_monitor",
	"aws:costexplorer/anomalySubscription:AnomalySubscription":                       "aws_ce_anomaly_subscription",
	"aws:costexplorer/costAllocationTag:CostAllocationTag":                           "aws_ce_cost_allocation_tag",
	"aws:costexplorer/costCategory:CostCategory":                                     "aws_ce_cost_category",
	"aws:servicequotas/serviceQuota:ServiceQuota":                                    "aws_servicequotas_service_quota",
	"aws:servicequotas/template:Template":                                            "aws_servicequotas_template",
	"aws:servicequotas/templateAssociation:TemplateAssociation":                      "aws_servicequotas_template_association",
	"aws:servicequotas/autoManagement:AutoManagement":                                "aws_servicequotas_auto_management",
	"aws:kinesis/accountSettings:AccountSettings":                                    "aws_kinesis_account_settings",
	"aws:kinesis/resourcePolicy:ResourcePolicy":                                      "aws_kinesis_resource_policy",
	"aws:kinesis/streamConsumer:StreamConsumer":                                      "aws_kinesis_stream_consumer",
	"aws:kinesis/videoStream:VideoStream":                                            "aws_kinesis_video_stream",
	"aws:kinesis/analyticsApplication:AnalyticsApplication":                          "aws_kinesis_analytics_application",

	// Round 49: EBS account settings / EMR / EKS. All 19 have a Pulumi token
	// -- the EBS singletons live under the "ebs" module, EMR under "emr".
	"aws:ebs/defaultKmsKey:DefaultKmsKey":                                   "aws_ebs_default_kms_key",
	"aws:ebs/encryptionByDefault:EncryptionByDefault":                       "aws_ebs_encryption_by_default",
	"aws:ebs/fastSnapshotRestore:FastSnapshotRestore":                       "aws_ebs_fast_snapshot_restore",
	"aws:ebs/snapshotBlockPublicAccess:SnapshotBlockPublicAccess":           "aws_ebs_snapshot_block_public_access",
	"aws:ebs/snapshotCopy:SnapshotCopy":                                     "aws_ebs_snapshot_copy",
	"aws:ebs/snapshotImport:SnapshotImport":                                 "aws_ebs_snapshot_import",
	"aws:ebs/volumeCopy:VolumeCopy":                                         "aws_ebs_volume_copy",
	"aws:emr/blockPublicAccessConfiguration:BlockPublicAccessConfiguration": "aws_emr_block_public_access_configuration",
	"aws:emr/instanceFleet:InstanceFleet":                                   "aws_emr_instance_fleet",
	"aws:emr/instanceGroup:InstanceGroup":                                   "aws_emr_instance_group",
	"aws:emr/managedScalingPolicy:ManagedScalingPolicy":                     "aws_emr_managed_scaling_policy",
	"aws:emr/securityConfiguration:SecurityConfiguration":                   "aws_emr_security_configuration",
	"aws:emr/studio:Studio":                                                 "aws_emr_studio",
	"aws:emr/studioSessionMapping:StudioSessionMapping":                     "aws_emr_studio_session_mapping",
	"aws:eks/accessEntry:AccessEntry":                                       "aws_eks_access_entry",
	"aws:eks/accessPolicyAssociation:AccessPolicyAssociation":               "aws_eks_access_policy_association",
	"aws:eks/addon:Addon":                                                   "aws_eks_addon",
	"aws:eks/identityProviderConfig:IdentityProviderConfig":                 "aws_eks_identity_provider_config",
	"aws:eks/podIdentityAssociation:PodIdentityAssociation":                 "aws_eks_pod_identity_association",

	// Round 50: Auto Scaling / DMS / Transcribe / X-Ray. All 18 have a Pulumi token.
	"aws:autoscaling/attachment:Attachment":                           "aws_autoscaling_attachment",
	"aws:autoscaling/tag:Tag":                                         "aws_autoscaling_group_tag",
	"aws:autoscaling/lifecycleHook:LifecycleHook":                     "aws_autoscaling_lifecycle_hook",
	"aws:autoscaling/notification:Notification":                       "aws_autoscaling_notification",
	"aws:autoscaling/schedule:Schedule":                               "aws_autoscaling_schedule",
	"aws:autoscaling/trafficSourceAttachment:TrafficSourceAttachment": "aws_autoscaling_traffic_source_attachment",
	"aws:dms/certificate:Certificate":                                 "aws_dms_certificate",
	"aws:dms/eventSubscription:EventSubscription":                     "aws_dms_event_subscription",
	"aws:dms/replicationSubnetGroup:ReplicationSubnetGroup":           "aws_dms_replication_subnet_group",
	"aws:dms/s3Endpoint:S3Endpoint":                                   "aws_dms_s3_endpoint",
	"aws:transcribe/languageModel:LanguageModel":                      "aws_transcribe_language_model",
	"aws:transcribe/medicalVocabulary:MedicalVocabulary":              "aws_transcribe_medical_vocabulary",
	"aws:transcribe/vocabulary:Vocabulary":                            "aws_transcribe_vocabulary",
	"aws:transcribe/vocabularyFilter:VocabularyFilter":                "aws_transcribe_vocabulary_filter",
	"aws:xray/encryptionConfig:EncryptionConfig":                      "aws_xray_encryption_config",
	"aws:xray/indexingRule:IndexingRule":                              "aws_xray_indexing_rule",
	"aws:xray/resourcePolicy:ResourcePolicy":                          "aws_xray_resource_policy",
	"aws:xray/traceSegmentDestination:TraceSegmentDestination":        "aws_xray_trace_segment_destination",

	// Round 51: API Gateway v1 sub-resources. All 14 have a Pulumi token
	// (aws_api_gateway_gateway_response is aws:apigateway/response:Response).
	"aws:apigateway/account:Account":                                         "aws_api_gateway_account",
	"aws:apigateway/clientCertificate:ClientCertificate":                     "aws_api_gateway_client_certificate",
	"aws:apigateway/documentationPart:DocumentationPart":                     "aws_api_gateway_documentation_part",
	"aws:apigateway/documentationVersion:DocumentationVersion":               "aws_api_gateway_documentation_version",
	"aws:apigateway/domainNameAccessAssociation:DomainNameAccessAssociation": "aws_api_gateway_domain_name_access_association",
	"aws:apigateway/response:Response":                                       "aws_api_gateway_gateway_response",
	"aws:apigateway/integration:Integration":                                 "aws_api_gateway_integration",
	"aws:apigateway/integrationResponse:IntegrationResponse":                 "aws_api_gateway_integration_response",
	"aws:apigateway/methodResponse:MethodResponse":                           "aws_api_gateway_method_response",
	"aws:apigateway/methodSettings:MethodSettings":                           "aws_api_gateway_method_settings",
	"aws:apigateway/model:Model":                                             "aws_api_gateway_model",
	"aws:apigateway/requestValidator:RequestValidator":                       "aws_api_gateway_request_validator",
	"aws:apigateway/restApiPolicy:RestApiPolicy":                             "aws_api_gateway_rest_api_policy",
	"aws:apigateway/restApiPut:RestApiPut":                                   "aws_api_gateway_rest_api_put",

	// Round 52: Classic ELB + ELBv2 trust store. aws_proxy_protocol_policy lives
	// in the ec2 module; the classic LB + its policies are in the elb module;
	// trust store + revocation are in the lb module.
	"aws:elb/loadBalancer:LoadBalancer":                                             "aws_elb",
	"aws:elb/attachment:Attachment":                                                 "aws_elb_attachment",
	"aws:elb/appCookieStickinessPolicy:AppCookieStickinessPolicy":                   "aws_app_cookie_stickiness_policy",
	"aws:elb/loadBalancerCookieStickinessPolicy:LoadBalancerCookieStickinessPolicy": "aws_lb_cookie_stickiness_policy",
	"aws:elb/sslNegotiationPolicy:SslNegotiationPolicy":                             "aws_lb_ssl_negotiation_policy",
	"aws:elb/loadBalancerPolicy:LoadBalancerPolicy":                                 "aws_load_balancer_policy",
	"aws:elb/loadBalancerBackendServerPolicy:LoadBalancerBackendServerPolicy":       "aws_load_balancer_backend_server_policy",
	"aws:elb/listenerPolicy:ListenerPolicy":                                         "aws_load_balancer_listener_policy",
	"aws:ec2/proxyProtocolPolicy:ProxyProtocolPolicy":                               "aws_proxy_protocol_policy",
	"aws:lb/trustStore:TrustStore":                                                  "aws_lb_trust_store",
	"aws:lb/trustStoreRevocation:TrustStoreRevocation":                              "aws_lb_trust_store_revocation",

	// Round 53: ACM PCA + ACM + RDS. Pulumi maps aws_rds_instance_state to
	// InstanceDesiredState and aws_db_instance_automated_backups_replication to
	// InstanceAutomatedBackupsReplication (both in the rds module).
	"aws:acmpca/certificate:Certificate":                                              "aws_acmpca_certificate",
	"aws:acmpca/certificateAuthorityCertificate:CertificateAuthorityCertificate":      "aws_acmpca_certificate_authority_certificate",
	"aws:acmpca/permission:Permission":                                                "aws_acmpca_permission",
	"aws:acmpca/policy:Policy":                                                        "aws_acmpca_policy",
	"aws:acm/certificateValidation:CertificateValidation":                             "aws_acm_certificate_validation",
	"aws:rds/certificate:Certificate":                                                 "aws_rds_certificate",
	"aws:rds/customDbEngineVersion:CustomDbEngineVersion":                             "aws_rds_custom_db_engine_version",
	"aws:rds/instanceDesiredState:InstanceDesiredState":                               "aws_rds_instance_state",
	"aws:rds/integration:Integration":                                                 "aws_rds_integration",
	"aws:rds/instanceAutomatedBackupsReplication:InstanceAutomatedBackupsReplication": "aws_db_instance_automated_backups_replication",

	// Round 54: FSx + VPN. VPN route/attachment/propagation live in the ec2 module.
	"aws:fsx/dataRepositoryAssociation:DataRepositoryAssociation":   "aws_fsx_data_repository_association",
	"aws:fsx/fileCache:FileCache":                                   "aws_fsx_file_cache",
	"aws:fsx/openZfsSnapshot:OpenZfsSnapshot":                       "aws_fsx_openzfs_snapshot",
	"aws:fsx/s3AccessPointAttachment:S3AccessPointAttachment":       "aws_fsx_s3_access_point_attachment",
	"aws:ec2/vpnConnectionRoute:VpnConnectionRoute":                 "aws_vpn_connection_route",
	"aws:ec2/vpnGatewayAttachment:VpnGatewayAttachment":             "aws_vpn_gateway_attachment",
	"aws:ec2/vpnGatewayRoutePropagation:VpnGatewayRoutePropagation": "aws_vpn_gateway_route_propagation",

	// Round 55: CodeBuild + CodeCommit. All 9 have a Pulumi token.
	"aws:codebuild/fleet:Fleet":                                                      "aws_codebuild_fleet",
	"aws:codebuild/reportGroup:ReportGroup":                                          "aws_codebuild_report_group",
	"aws:codebuild/resourcePolicy:ResourcePolicy":                                    "aws_codebuild_resource_policy",
	"aws:codebuild/sourceCredential:SourceCredential":                                "aws_codebuild_source_credential",
	"aws:codebuild/webhook:Webhook":                                                  "aws_codebuild_webhook",
	"aws:codecommit/approvalRuleTemplate:ApprovalRuleTemplate":                       "aws_codecommit_approval_rule_template",
	"aws:codecommit/approvalRuleTemplateAssociation:ApprovalRuleTemplateAssociation": "aws_codecommit_approval_rule_template_association",
	"aws:codecommit/repository:Repository":                                           "aws_codecommit_repository",
	"aws:codecommit/trigger:Trigger":                                                 "aws_codecommit_trigger",

	// Round 56: IVS / IVS Chat.
	"aws:ivs/channel:Channel":                               "aws_ivs_channel",
	"aws:ivs/playbackKeyPair:PlaybackKeyPair":               "aws_ivs_playback_key_pair",
	"aws:ivs/recordingConfiguration:RecordingConfiguration": "aws_ivs_recording_configuration",
	"aws:ivschat/room:Room":                                 "aws_ivschat_room",
	"aws:ivschat/loggingConfiguration:LoggingConfiguration": "aws_ivschat_logging_configuration",

	// Round 57: Route 53 ARC. Pulumi module is route53recoverycontrol /
	// route53recoveryreadiness (no "config" suffix on the control one).
	"aws:route53recoverycontrol/cluster:Cluster":                 "aws_route53recoverycontrolconfig_cluster",
	"aws:route53recoverycontrol/controlPanel:ControlPanel":       "aws_route53recoverycontrolconfig_control_panel",
	"aws:route53recoverycontrol/routingControl:RoutingControl":   "aws_route53recoverycontrolconfig_routing_control",
	"aws:route53recoverycontrol/safetyRule:SafetyRule":           "aws_route53recoverycontrolconfig_safety_rule",
	"aws:route53recoveryreadiness/cell:Cell":                     "aws_route53recoveryreadiness_cell",
	"aws:route53recoveryreadiness/readinessCheck:ReadinessCheck": "aws_route53recoveryreadiness_readiness_check",
	"aws:route53recoveryreadiness/recoveryGroup:RecoveryGroup":   "aws_route53recoveryreadiness_recovery_group",
	"aws:route53recoveryreadiness/resourceSet:ResourceSet":       "aws_route53recoveryreadiness_resource_set",

	// Round 58: Inspector v2 / classic Inspector / FMS.
	"aws:inspector2/enabler:Enabler":                                     "aws_inspector2_enabler",
	"aws:inspector2/delegatedAdminAccount:DelegatedAdminAccount":         "aws_inspector2_delegated_admin_account",
	"aws:inspector2/memberAssociation:MemberAssociation":                 "aws_inspector2_member_association",
	"aws:inspector2/organizationConfiguration:OrganizationConfiguration": "aws_inspector2_organization_configuration",
	"aws:inspector/assessmentTarget:AssessmentTarget":                    "aws_inspector_assessment_target",
	"aws:inspector/assessmentTemplate:AssessmentTemplate":                "aws_inspector_assessment_template",
	"aws:inspector/resourceGroup:ResourceGroup":                          "aws_inspector_resource_group",
	"aws:fms/adminAccount:AdminAccount":                                  "aws_fms_admin_account",
	"aws:fms/policy:Policy":                                              "aws_fms_policy",
	"aws:fms/resourceSet:ResourceSet":                                    "aws_fms_resource_set",

	// Round 59: Pinpoint channels + template + event stream.
	"aws:pinpoint/admChannel:AdmChannel":                         "aws_pinpoint_adm_channel",
	"aws:pinpoint/apnsChannel:ApnsChannel":                       "aws_pinpoint_apns_channel",
	"aws:pinpoint/apnsSandboxChannel:ApnsSandboxChannel":         "aws_pinpoint_apns_sandbox_channel",
	"aws:pinpoint/apnsVoipChannel:ApnsVoipChannel":               "aws_pinpoint_apns_voip_channel",
	"aws:pinpoint/apnsVoipSandboxChannel:ApnsVoipSandboxChannel": "aws_pinpoint_apns_voip_sandbox_channel",
	"aws:pinpoint/baiduChannel:BaiduChannel":                     "aws_pinpoint_baidu_channel",
	"aws:pinpoint/emailChannel:EmailChannel":                     "aws_pinpoint_email_channel",
	"aws:pinpoint/gcmChannel:GcmChannel":                         "aws_pinpoint_gcm_channel",
	"aws:pinpoint/smsChannel:SmsChannel":                         "aws_pinpoint_sms_channel",
	"aws:pinpoint/emailTemplate:EmailTemplate":                   "aws_pinpoint_email_template",
	"aws:pinpoint/eventStream:EventStream":                       "aws_pinpoint_event_stream",

	// Round 60: Data Exchange + Glacier + Global Accelerator custom routing.
	"aws:dataexchange/dataSet:DataSet":                                            "aws_dataexchange_data_set",
	"aws:dataexchange/revision:Revision":                                          "aws_dataexchange_revision",
	"aws:dataexchange/revisionAssets:RevisionAssets":                              "aws_dataexchange_revision_assets",
	"aws:dataexchange/eventAction:EventAction":                                    "aws_dataexchange_event_action",
	"aws:glacier/vault:Vault":                                                     "aws_glacier_vault",
	"aws:glacier/vaultLock:VaultLock":                                             "aws_glacier_vault_lock",
	"aws:globalaccelerator/customRoutingAccelerator:CustomRoutingAccelerator":     "aws_globalaccelerator_custom_routing_accelerator",
	"aws:globalaccelerator/customRoutingListener:CustomRoutingListener":           "aws_globalaccelerator_custom_routing_listener",
	"aws:globalaccelerator/customRoutingEndpointGroup:CustomRoutingEndpointGroup": "aws_globalaccelerator_custom_routing_endpoint_group",

	// Round 61: EC2 VPC networking sub-resources (all in Pulumi's ec2 module).
	"aws:ec2/route:Route":                                                                     "aws_route",
	"aws:ec2/networkInterface:NetworkInterface":                                               "aws_network_interface",
	"aws:ec2/networkInterfaceAttachment:NetworkInterfaceAttachment":                           "aws_network_interface_attachment",
	"aws:ec2/networkInterfacePermission:NetworkInterfacePermission":                           "aws_network_interface_permission",
	"aws:ec2/networkInterfaceSecurityGroupAttachment:NetworkInterfaceSecurityGroupAttachment": "aws_network_interface_sg_attachment",
	"aws:ec2/egressOnlyInternetGateway:EgressOnlyInternetGateway":                             "aws_egress_only_internet_gateway",
	"aws:ec2/internetGatewayAttachment:InternetGatewayAttachment":                             "aws_internet_gateway_attachment",
	"aws:ec2/networkAclRule:NetworkAclRule":                                                   "aws_network_acl_rule",
	"aws:ec2/networkAclAssociation:NetworkAclAssociation":                                     "aws_network_acl_association",
	"aws:ec2/mainRouteTableAssociation:MainRouteTableAssociation":                             "aws_main_route_table_association",

	// Round 62: EIP associations + IPAM sub-resources (all in Pulumi's ec2 module).
	"aws:ec2/eipAssociation:EipAssociation":                                           "aws_eip_association",
	"aws:ec2/eipDomainName:EipDomainName":                                             "aws_eip_domain_name",
	"aws:ec2/natGatewayEipAssociation:NatGatewayEipAssociation":                       "aws_nat_gateway_eip_association",
	"aws:ec2/vpcIpamPoolCidr:VpcIpamPoolCidr":                                         "aws_vpc_ipam_pool_cidr",
	"aws:ec2/vpcIpamPoolCidrAllocation:VpcIpamPoolCidrAllocation":                     "aws_vpc_ipam_pool_cidr_allocation",
	"aws:ec2/vpcIpamResourceDiscovery:VpcIpamResourceDiscovery":                       "aws_vpc_ipam_resource_discovery",
	"aws:ec2/vpcIpamResourceDiscoveryAssociation:VpcIpamResourceDiscoveryAssociation": "aws_vpc_ipam_resource_discovery_association",
	"aws:ec2/vpcIpamOrganizationAdminAccount:VpcIpamOrganizationAdminAccount":         "aws_vpc_ipam_organization_admin_account",
	"aws:ec2/vpcIpamPreviewNextCidr:VpcIpamPreviewNextCidr":                           "aws_vpc_ipam_preview_next_cidr",

	// Round 63: EC2 default adopt-existing + Spot (all in Pulumi's ec2 module).
	"aws:ec2/defaultVpc:DefaultVpc":                             "aws_default_vpc",
	"aws:ec2/defaultSubnet:DefaultSubnet":                       "aws_default_subnet",
	"aws:ec2/defaultRouteTable:DefaultRouteTable":               "aws_default_route_table",
	"aws:ec2/defaultNetworkAcl:DefaultNetworkAcl":               "aws_default_network_acl",
	"aws:ec2/defaultSecurityGroup:DefaultSecurityGroup":         "aws_default_security_group",
	"aws:ec2/defaultVpcDhcpOptions:DefaultVpcDhcpOptions":       "aws_default_vpc_dhcp_options",
	"aws:ec2/spotFleetRequest:SpotFleetRequest":                 "aws_spot_fleet_request",
	"aws:ec2/spotInstanceRequest:SpotInstanceRequest":           "aws_spot_instance_request",
	"aws:ec2/spotDatafeedSubscription:SpotDatafeedSubscription": "aws_spot_datafeed_subscription",

	// Round 64: Identity Store / Roles Anywhere / Signer / Recycle Bin.
	"aws:identitystore/user:User":                                  "aws_identitystore_user",
	"aws:identitystore/group:Group":                                "aws_identitystore_group",
	"aws:identitystore/groupMembership:GroupMembership":            "aws_identitystore_group_membership",
	"aws:rolesanywhere/profile:Profile":                            "aws_rolesanywhere_profile",
	"aws:rolesanywhere/trustAnchor:TrustAnchor":                    "aws_rolesanywhere_trust_anchor",
	"aws:signer/signingJob:SigningJob":                             "aws_signer_signing_job",
	"aws:signer/signingProfile:SigningProfile":                     "aws_signer_signing_profile",
	"aws:signer/signingProfilePermission:SigningProfilePermission": "aws_signer_signing_profile_permission",
	"aws:rbin/rule:Rule":                                           "aws_rbin_rule",

	// Round 65: Cloud Map / Resource Groups / AppRegistry / License Manager.
	// Pulumi puts AppRegistry under the servicecatalog module (appregistry* names).
	"aws:servicediscovery/httpNamespace:HttpNamespace":                                             "aws_service_discovery_http_namespace",
	"aws:servicediscovery/publicDnsNamespace:PublicDnsNamespace":                                   "aws_service_discovery_public_dns_namespace",
	"aws:servicediscovery/instance:Instance":                                                       "aws_service_discovery_instance",
	"aws:resourcegroups/group:Group":                                                               "aws_resourcegroups_group",
	"aws:resourcegroups/resource:Resource":                                                         "aws_resourcegroups_resource",
	"aws:servicecatalog/appregistryApplication:AppregistryApplication":                             "aws_servicecatalogappregistry_application",
	"aws:servicecatalog/appregistryAttributeGroup:AppregistryAttributeGroup":                       "aws_servicecatalogappregistry_attribute_group",
	"aws:servicecatalog/appregistryAttributeGroupAssociation:AppregistryAttributeGroupAssociation": "aws_servicecatalogappregistry_attribute_group_association",
	"aws:licensemanager/association:Association":                                                   "aws_licensemanager_association",
	"aws:licensemanager/licenseGrant:LicenseGrant":                                                 "aws_licensemanager_grant",
	"aws:licensemanager/licenseGrantAccepter:LicenseGrantAccepter":                                 "aws_licensemanager_grant_accepter",

	// Round 66: Amplify / AppFlow / AppIntegrations / Comprehend. Pulumi files
	// aws_appintegrations_event_integration under the appconfig module (a bridge
	// quirk) while the data integration stays under appintegrations.
	"aws:amplify/backendEnvironment:BackendEnvironment":    "aws_amplify_backend_environment",
	"aws:amplify/domainAssociation:DomainAssociation":      "aws_amplify_domain_association",
	"aws:amplify/webhook:Webhook":                          "aws_amplify_webhook",
	"aws:appflow/flow:Flow":                                "aws_appflow_flow",
	"aws:appflow/connectorProfile:ConnectorProfile":        "aws_appflow_connector_profile",
	"aws:appintegrations/dataIntegration:DataIntegration":  "aws_appintegrations_data_integration",
	"aws:appconfig/eventIntegration:EventIntegration":      "aws_appintegrations_event_integration",
	"aws:comprehend/documentClassifier:DocumentClassifier": "aws_comprehend_document_classifier",
	"aws:comprehend/entityRecognizer:EntityRecognizer":     "aws_comprehend_entity_recognizer",

	// Round 67: Rekognition / Customer Profiles / Elastic Transcoder / Cloud9.
	"aws:rekognition/collection:Collection":                  "aws_rekognition_collection",
	"aws:rekognition/project:Project":                        "aws_rekognition_project",
	"aws:rekognition/streamProcessor:StreamProcessor":        "aws_rekognition_stream_processor",
	"aws:customerprofiles/domain:Domain":                     "aws_customerprofiles_domain",
	"aws:customerprofiles/profile:Profile":                   "aws_customerprofiles_profile",
	"aws:elastictranscoder/pipeline:Pipeline":                "aws_elastictranscoder_pipeline",
	"aws:elastictranscoder/preset:Preset":                    "aws_elastictranscoder_preset",
	"aws:cloud9/environmentEC2:EnvironmentEC2":               "aws_cloud9_environment_ec2",
	"aws:cloud9/environmentMembership:EnvironmentMembership": "aws_cloud9_environment_membership",

	// Round 68: CodeConnections / CodeStar / CodeArtifact / Keyspaces / DAX.
	// aws_codeartifact_domain_permissions_policy's Pulumi token is
	// aws:codeartifact/domainPermissions:DomainPermissions (no "Policy" suffix).
	"aws:codeconnections/connection:Connection":                                "aws_codeconnections_connection",
	"aws:codeconnections/host:Host":                                            "aws_codeconnections_host",
	"aws:codestarconnections/host:Host":                                        "aws_codestarconnections_host",
	"aws:codestarnotifications/notificationRule:NotificationRule":              "aws_codestarnotifications_notification_rule",
	"aws:codeartifact/domainPermissions:DomainPermissions":                     "aws_codeartifact_domain_permissions_policy",
	"aws:codeartifact/repositoryPermissionsPolicy:RepositoryPermissionsPolicy": "aws_codeartifact_repository_permissions_policy",
	"aws:keyspaces/keyspace:Keyspace":                                          "aws_keyspaces_keyspace",
	"aws:keyspaces/table:Table":                                                "aws_keyspaces_table",
	"aws:dax/parameterGroup:ParameterGroup":                                    "aws_dax_parameter_group",
	"aws:dax/subnetGroup:SubnetGroup":                                          "aws_dax_subnet_group",

	// Round 69: Access Analyzer / Athena / SWF / Batch / CodeDeploy / CodePipeline
	// / CodeGuru.
	"aws:accessanalyzer/analyzer:Analyzer":                             "aws_accessanalyzer_analyzer",
	"aws:accessanalyzer/archiveRule:ArchiveRule":                       "aws_accessanalyzer_archive_rule",
	"aws:athena/database:Database":                                     "aws_athena_database",
	"aws:swf/domain:Domain":                                            "aws_swf_domain",
	"aws:batch/schedulingPolicy:SchedulingPolicy":                      "aws_batch_scheduling_policy",
	"aws:codedeploy/deploymentConfig:DeploymentConfig":                 "aws_codedeploy_deployment_config",
	"aws:codepipeline/customActionType:CustomActionType":               "aws_codepipeline_custom_action_type",
	"aws:codeguruprofiler/profilingGroup:ProfilingGroup":               "aws_codeguruprofiler_profiling_group",
	"aws:codegurureviewer/repositoryAssociation:RepositoryAssociation": "aws_codegurureviewer_repository_association",

	// Round 70: Clean Rooms / M2 / Amazon MQ / MSK Connect.
	"aws:cleanrooms/collaboration:Collaboration":             "aws_cleanrooms_collaboration",
	"aws:cleanrooms/configuredTable:ConfiguredTable":         "aws_cleanrooms_configured_table",
	"aws:cleanrooms/membership:Membership":                   "aws_cleanrooms_membership",
	"aws:m2/application:Application":                         "aws_m2_application",
	"aws:m2/environment:Environment":                         "aws_m2_environment",
	"aws:m2/deployment:Deployment":                           "aws_m2_deployment",
	"aws:mq/configuration:Configuration":                     "aws_mq_configuration",
	"aws:mskconnect/customPlugin:CustomPlugin":               "aws_mskconnect_custom_plugin",
	"aws:mskconnect/workerConfiguration:WorkerConfiguration": "aws_mskconnect_worker_configuration",

	// Round 71: Application Auto Scaling / AMI / Auto Scaling Plans / CFKVS.
	// The CloudFront KeyValueStore key resources live in Pulumi's cloudfront module.
	"aws:appautoscaling/target:Target":                                      "aws_appautoscaling_target",
	"aws:appautoscaling/policy:Policy":                                      "aws_appautoscaling_policy",
	"aws:appautoscaling/scheduledAction:ScheduledAction":                    "aws_appautoscaling_scheduled_action",
	"aws:autoscalingplans/scalingPlan:ScalingPlan":                          "aws_autoscalingplans_scaling_plan",
	"aws:ec2/amiCopy:AmiCopy":                                               "aws_ami_copy",
	"aws:ec2/amiFromInstance:AmiFromInstance":                               "aws_ami_from_instance",
	"aws:ec2/amiLaunchPermission:AmiLaunchPermission":                       "aws_ami_launch_permission",
	"aws:ec2/snapshotCreateVolumePermission:SnapshotCreateVolumePermission": "aws_snapshot_create_volume_permission",
	"aws:cloudfront/keyvaluestoreKey:KeyvaluestoreKey":                      "aws_cloudfrontkeyvaluestore_key",
	"aws:cloudfront/keyvaluestoreKeysExclusive:KeyvaluestoreKeysExclusive":  "aws_cloudfrontkeyvaluestore_keys_exclusive",

	// Round 72: legacy Elasticsearch / CloudSearch / CloudTrail / Account.
	"aws:elasticsearch/domainPolicy:DomainPolicy":                                        "aws_elasticsearch_domain_policy",
	"aws:elasticsearch/domainSamlOptions:DomainSamlOptions":                              "aws_elasticsearch_domain_saml_options",
	"aws:elasticsearch/vpcEndpoint:VpcEndpoint":                                          "aws_elasticsearch_vpc_endpoint",
	"aws:cloudsearch/domain:Domain":                                                      "aws_cloudsearch_domain",
	"aws:cloudsearch/domainServiceAccessPolicy:DomainServiceAccessPolicy":                "aws_cloudsearch_domain_service_access_policy",
	"aws:cloudtrail/eventDataStore:EventDataStore":                                       "aws_cloudtrail_event_data_store",
	"aws:cloudtrail/organizationDelegatedAdminAccount:OrganizationDelegatedAdminAccount": "aws_cloudtrail_organization_delegated_admin_account",
	"aws:account/alternativeContact:AlternativeContact":                                  "aws_account_alternate_contact",
	"aws:account/primaryContact:PrimaryContact":                                          "aws_account_primary_contact",
	"aws:account/region:Region":                                                          "aws_account_region",

	// Round 73: Control Tower / Chime SDK Voice / Config / Application Insights.
	// Pulumi renames: controltower_control -> ControlTowerControl; the chimesdkvoice
	// resources live under the chime module as sdkvoice*; config recorder status
	// is aws:cfg/recorderStatus:RecorderStatus.
	"aws:controltower/landingZone:LandingZone":                          "aws_controltower_landing_zone",
	"aws:controltower/baseline:Baseline":                                "aws_controltower_baseline",
	"aws:controltower/controlTowerControl:ControlTowerControl":          "aws_controltower_control",
	"aws:chime/sdkvoiceGlobalSettings:SdkvoiceGlobalSettings":           "aws_chimesdkvoice_global_settings",
	"aws:chime/sdkvoiceSipMediaApplication:SdkvoiceSipMediaApplication": "aws_chimesdkvoice_sip_media_application",
	"aws:chime/sdkvoiceSipRule:SdkvoiceSipRule":                         "aws_chimesdkvoice_sip_rule",
	"aws:chime/sdkvoiceVoiceProfileDomain:SdkvoiceVoiceProfileDomain":   "aws_chimesdkvoice_voice_profile_domain",
	"aws:cfg/recorderStatus:RecorderStatus":                             "aws_config_configuration_recorder_status",
	"aws:applicationinsights/application:Application":                   "aws_applicationinsights_application",
	"aws:cloudcontrol/resource:Resource":                                "aws_cloudcontrolapi_resource",

	// Round 74: CloudFront edge / multi-tenant sub-resources.
	"aws:cloudfront/anycastIpList:AnycastIpList":                     "aws_cloudfront_anycast_ip_list",
	"aws:cloudfront/connectionGroup:ConnectionGroup":                 "aws_cloudfront_connection_group",
	"aws:cloudfront/connectionFunction:ConnectionFunction":           "aws_cloudfront_connection_function",
	"aws:cloudfront/distributionTenant:DistributionTenant":           "aws_cloudfront_distribution_tenant",
	"aws:cloudfront/multitenantDistribution:MultitenantDistribution": "aws_cloudfront_multitenant_distribution",
	"aws:cloudfront/trustStore:TrustStore":                           "aws_cloudfront_trust_store",

	// Round 75: CloudFormation StackSet instances / types + SAR + S3 Tables.
	"aws:cloudformation/stackInstances:StackInstances":                 "aws_cloudformation_stack_instances",
	"aws:cloudformation/stackSetInstance:StackSetInstance":             "aws_cloudformation_stack_set_instance",
	"aws:cloudformation/cloudFormationType:CloudFormationType":         "aws_cloudformation_type",
	"aws:serverlessrepository/cloudFormationStack:CloudFormationStack": "aws_serverlessapplicationrepository_cloudformation_stack",
	"aws:s3tables/tableBucketPolicy:TableBucketPolicy":                 "aws_s3tables_table_bucket_policy",
	"aws:s3tables/tablePolicy:TablePolicy":                             "aws_s3tables_table_policy",
	"aws:s3tables/tableBucketReplication:TableBucketReplication":       "aws_s3tables_table_bucket_replication",
	"aws:s3tables/tableReplication:TableReplication":                   "aws_s3tables_table_replication",

	// Round 76: End User Messaging SMS. Pulumi files these under the pinpoint
	// module with an "smsvoicev2" prefix on each token.
	"aws:pinpoint/smsvoicev2ConfigurationSet:Smsvoicev2ConfigurationSet": "aws_pinpointsmsvoicev2_configuration_set",
	"aws:pinpoint/smsvoicev2EventDestination:Smsvoicev2EventDestination": "aws_pinpointsmsvoicev2_event_destination",
	"aws:pinpoint/smsvoicev2Keyword:Smsvoicev2Keyword":                   "aws_pinpointsmsvoicev2_keyword",
	"aws:pinpoint/smsvoicev2OptOutList:Smsvoicev2OptOutList":             "aws_pinpointsmsvoicev2_opt_out_list",
	"aws:pinpoint/smsvoicev2PhoneNumber:Smsvoicev2PhoneNumber":           "aws_pinpointsmsvoicev2_phone_number",
	"aws:pinpoint/smsvoicev2Pool:Smsvoicev2Pool":                         "aws_pinpointsmsvoicev2_pool",
	"aws:pinpoint/smsvoicev2ResourcePolicy:Smsvoicev2ResourcePolicy":     "aws_pinpointsmsvoicev2_resource_policy",
	"aws:pinpoint/smsvoicev2SenderId:Smsvoicev2SenderId":                 "aws_pinpointsmsvoicev2_sender_id",

	// Round 77: WorkSpaces sub-resources + VPC Route Server family. Pulumi files
	// the route-server resources under the vpc module (not ec2).
	"aws:workspaces/connectionAlias:ConnectionAlias":              "aws_workspaces_connection_alias",
	"aws:workspaces/ipGroup:IpGroup":                              "aws_workspaces_ip_group",
	"aws:workspaces/pool:Pool":                                    "aws_workspaces_pool",
	"aws:vpc/routeServer:RouteServer":                             "aws_vpc_route_server",
	"aws:vpc/routeServerEndpoint:RouteServerEndpoint":             "aws_vpc_route_server_endpoint",
	"aws:vpc/routeServerPeer:RouteServerPeer":                     "aws_vpc_route_server_peer",
	"aws:vpc/routeServerPropagation:RouteServerPropagation":       "aws_vpc_route_server_propagation",
	"aws:vpc/routeServerVpcAssociation:RouteServerVpcAssociation": "aws_vpc_route_server_vpc_association",

	// Round 78: DevOps Guru / Data Pipeline / Payment Cryptography / Timestream
	// InfluxDB / ARC zonal shift.
	"aws:devopsguru/eventSourcesConfig:EventSourcesConfig":                                      "aws_devopsguru_event_sources_config",
	"aws:devopsguru/notificationChannel:NotificationChannel":                                    "aws_devopsguru_notification_channel",
	"aws:devopsguru/serviceIntegration:ServiceIntegration":                                      "aws_devopsguru_service_integration",
	"aws:datapipeline/pipeline:Pipeline":                                                        "aws_datapipeline_pipeline",
	"aws:datapipeline/pipelineDefinition:PipelineDefinition":                                    "aws_datapipeline_pipeline_definition",
	"aws:paymentcryptography/key:Key":                                                           "aws_paymentcryptography_key",
	"aws:paymentcryptography/keyAlias:KeyAlias":                                                 "aws_paymentcryptography_key_alias",
	"aws:timestreaminfluxdb/dbInstance:DbInstance":                                              "aws_timestreaminfluxdb_db_instance",
	"aws:timestreaminfluxdb/dbCluster:DbCluster":                                                "aws_timestreaminfluxdb_db_cluster",
	"aws:arczonalshift/zonalAutoshiftConfiguration:ZonalAutoshiftConfiguration":                 "aws_arczonalshift_zonal_autoshift_configuration",
	"aws:arczonalshift/autoshiftObserverNotificationStatus:AutoshiftObserverNotificationStatus": "aws_arczonalshift_autoshift_observer_notification_status",

	// Round 79: Route 53 Domains + Route 53 Profiles. Pulumi files the profile
	// associations under the route53 module (profiles* token names).
	"aws:route53domains/domain:Domain":                                    "aws_route53domains_domain",
	"aws:route53domains/registeredDomain:RegisteredDomain":                "aws_route53domains_registered_domain",
	"aws:route53domains/delegationSignerRecord:DelegationSignerRecord":    "aws_route53domains_delegation_signer_record",
	"aws:route53/profilesAssociation:ProfilesAssociation":                 "aws_route53profiles_association",
	"aws:route53/profilesResourceAssociation:ProfilesResourceAssociation": "aws_route53profiles_resource_association",

	// Round 80: CloudWatch Contributor Insights / RUM / Internet Monitor /
	// Network Flow Monitor. Pulumi files internetmonitor under the cloudwatch module.
	"aws:cloudwatch/alarmMuteRule:AlarmMuteRule":                                 "aws_cloudwatch_alarm_mute_rule",
	"aws:cloudwatch/contributorInsightRule:ContributorInsightRule":               "aws_cloudwatch_contributor_insight_rule",
	"aws:cloudwatch/contributorManagedInsightRule:ContributorManagedInsightRule": "aws_cloudwatch_contributor_managed_insight_rule",
	"aws:rum/metricsDestination:MetricsDestination":                              "aws_rum_metrics_destination",
	"aws:cloudwatch/internetMonitor:InternetMonitor":                             "aws_internetmonitor_monitor",
	"aws:networkflowmonitor/monitor:Monitor":                                     "aws_networkflowmonitor_monitor",
	"aws:networkflowmonitor/scope:Scope":                                         "aws_networkflowmonitor_scope",

	// Round 81: S3 Vectors / S3 Express / S3 Outposts / DynamoDB export.
	// Pulumi files the S3 Vectors + directory-bucket resources under the s3 module.
	"aws:s3/vectorsVectorBucket:VectorsVectorBucket":             "aws_s3vectors_vector_bucket",
	"aws:s3/vectorsIndex:VectorsIndex":                           "aws_s3vectors_index",
	"aws:s3/vectorsVectorBucketPolicy:VectorsVectorBucketPolicy": "aws_s3vectors_vector_bucket_policy",
	"aws:s3/directoryBucket:DirectoryBucket":                     "aws_s3_directory_bucket",
	// aws:s3/bucketObject:BucketObject already resolves to aws_s3_object (an
	// identical ActionSet) earlier in this map -- no separate entry needed.
	"aws:s3outposts/endpoint:Endpoint":     "aws_s3outposts_endpoint",
	"aws:dynamodb/tableExport:TableExport": "aws_dynamodb_table_export",

	// Round 82: ECR settings / Synthetics groups / Scheduler group / tag helpers.
	"aws:ecr/accountSetting:AccountSetting":                         "aws_ecr_account_setting",
	"aws:ecr/pullTimeUpdateExclusion:PullTimeUpdateExclusion":       "aws_ecr_pull_time_update_exclusion",
	"aws:ecr/repositoryCreationTemplate:RepositoryCreationTemplate": "aws_ecr_repository_creation_template",
	"aws:synthetics/group:Group":                                    "aws_synthetics_group",
	"aws:synthetics/groupAssociation:GroupAssociation":              "aws_synthetics_group_association",
	"aws:scheduler/scheduleGroup:ScheduleGroup":                     "aws_scheduler_schedule_group",
	"aws:ecs/tag:Tag":            "aws_ecs_tag",
	"aws:dynamodb/tag:Tag":       "aws_dynamodb_tag",
	"aws:secretsmanager/tag:Tag": "aws_secretsmanager_tag",

	// Round 83: SES Mail Manager / Kinesis Analytics v2 / MemoryDB extras.
	// aws_mailmanager_archive has no Pulumi resource yet.
	"aws:mailmanager/ingressPoint:IngressPoint":                      "aws_mailmanager_ingress_point",
	"aws:mailmanager/relay:Relay":                                    "aws_mailmanager_relay",
	"aws:mailmanager/ruleSet:RuleSet":                                "aws_mailmanager_rule_set",
	"aws:mailmanager/trafficPolicy:TrafficPolicy":                    "aws_mailmanager_traffic_policy",
	"aws:kinesisanalyticsv2/application:Application":                 "aws_kinesisanalyticsv2_application",
	"aws:kinesisanalyticsv2/applicationSnapshot:ApplicationSnapshot": "aws_kinesisanalyticsv2_application_snapshot",
	"aws:memorydb/multiRegionCluster:MultiRegionCluster":             "aws_memorydb_multi_region_cluster",
	"aws:memorydb/snapshot:Snapshot":                                 "aws_memorydb_snapshot",

	// Round 84: AWS AppFabric.
	"aws:appfabric/appAuthorization:AppAuthorization":                     "aws_appfabric_app_authorization",
	"aws:appfabric/appAuthorizationConnection:AppAuthorizationConnection": "aws_appfabric_app_authorization_connection",
	"aws:appfabric/appBundle:AppBundle":                                   "aws_appfabric_app_bundle",
	"aws:appfabric/ingestion:Ingestion":                                   "aws_appfabric_ingestion",
	"aws:appfabric/ingestionDestination:IngestionDestination":             "aws_appfabric_ingestion_destination",

	// Round 85: Aurora DSQL + EMR on EKS.
	"aws:dsql/cluster:Cluster":                        "aws_dsql_cluster",
	"aws:dsql/clusterPeering:ClusterPeering":          "aws_dsql_cluster_peering",
	"aws:dsql/clusterPolicy:ClusterPolicy":            "aws_dsql_cluster_policy",
	"aws:emrcontainers/jobTemplate:JobTemplate":       "aws_emrcontainers_job_template",
	"aws:emrcontainers/virtualCluster:VirtualCluster": "aws_emrcontainers_virtual_cluster",

	// Round 86: Billing & Cost Management family. Pulumi renames the
	// bcmdataexports module to "bcmdata".
	"aws:bcmdata/export:Export":                                                "aws_bcmdataexports_export",
	"aws:billing/view:View":                                                    "aws_billing_view",
	"aws:invoicing/invoiceUnit:InvoiceUnit":                                    "aws_invoicing_invoice_unit",
	"aws:savingsplans/savingsPlan:SavingsPlan":                                 "aws_savingsplans_savings_plan",
	"aws:computeoptimizer/enrollmentStatus:EnrollmentStatus":                   "aws_computeoptimizer_enrollment_status",
	"aws:computeoptimizer/recommendationPreferences:RecommendationPreferences": "aws_computeoptimizer_recommendation_preferences",

	// Round 87: Cost Optimization Hub / KMS extras / Chatbot Teams.
	"aws:costoptimizationhub/enrollmentStatus:EnrollmentStatus":       "aws_costoptimizationhub_enrollment_status",
	"aws:costoptimizationhub/preferences:Preferences":                 "aws_costoptimizationhub_preferences",
	"aws:kms/customKeyStore:CustomKeyStore":                           "aws_kms_custom_key_store",
	"aws:kms/ciphertext:Ciphertext":                                   "aws_kms_ciphertext",
	"aws:chatbot/teamsChannelConfiguration:TeamsChannelConfiguration": "aws_chatbot_teams_channel_configuration",

	// Round 88: Neptune Analytics + singletons. Pulumi folds
	// notificationscontacts into the "notifications" module (contactsEmailContact).
	"aws:neptunegraph/graph:Graph":                                              "aws_neptunegraph_graph",
	"aws:neptunegraph/privateGraphEndpoint:PrivateGraphEndpoint":                "aws_neptunegraph_private_graph_endpoint",
	"aws:drs/replicationConfigurationTemplate:ReplicationConfigurationTemplate": "aws_drs_replication_configuration_template",
	"aws:fis/targetAccountConfiguration:TargetAccountConfiguration":             "aws_fis_target_account_configuration",
	"aws:notifications/contactsEmailContact:ContactsEmailContact":               "aws_notificationscontacts_email_contact",
	"aws:outposts/capacityTask:CapacityTask":                                    "aws_outposts_capacity_task",
	"aws:timestreamquery/scheduledQuery:ScheduledQuery":                         "aws_timestreamquery_scheduled_query",

	// Round 89: S3 Files (File Gateway) — Pulumi folds every S3 Files resource
	// into the "s3" module with a "files" prefix on the token name.
	"aws:s3/filesFileSystem:FilesFileSystem":                                     "aws_s3files_file_system",
	"aws:s3/filesAccessPoint:FilesAccessPoint":                                   "aws_s3files_access_point",
	"aws:s3/filesMountTarget:FilesMountTarget":                                   "aws_s3files_mount_target",
	"aws:s3/filesFileSystemPolicy:FilesFileSystemPolicy":                         "aws_s3files_file_system_policy",
	"aws:s3/filesSynchronizationConfiguration:FilesSynchronizationConfiguration": "aws_s3files_synchronization_configuration",
	"aws:s3/bucketAbac:BucketAbac":                                               "aws_s3_bucket_abac",
	"aws:s3/bucketMetadataConfiguration:BucketMetadataConfiguration":             "aws_s3_bucket_metadata_configuration",

	// Round 90: ECS daemons / Express gateway, EKS capability, EC2 VPC encryption.
	"aws:ecs/daemon:Daemon":                               "aws_ecs_daemon",
	"aws:ecs/daemonTaskDefinition:DaemonTaskDefinition":   "aws_ecs_daemon_task_definition",
	"aws:ecs/expressGatewayService:ExpressGatewayService": "aws_ecs_express_gateway_service",
	"aws:eks/capability:Capability":                       "aws_eks_capability",
	"aws:ec2/vpcEncryptionControl:VpcEncryptionControl":   "aws_vpc_encryption_control",

	// Round 91: Bedrock Agent associations (Pulumi doubles the "agent" segment:
	// agentAgentCollaborator), CloudWatch S3-table integration / OTel enrichment
	// (Pulumi token casing "OtelEnrichment"), Redshift namespace registration,
	// ARC Region Switch, Chime media pipelines.
	"aws:bedrock/agentAgentCollaborator:AgentAgentCollaborator":                                        "aws_bedrockagent_agent_collaborator",
	"aws:bedrock/agentAgentKnowledgeBaseAssociation:AgentAgentKnowledgeBaseAssociation":                "aws_bedrockagent_agent_knowledge_base_association",
	"aws:cloudwatch/logS3TableIntegrationSource:LogS3TableIntegrationSource":                           "aws_cloudwatch_log_s3_table_integration_source",
	"aws:cloudwatch/otelEnrichment:OtelEnrichment":                                                     "aws_cloudwatch_otel_enrichment",
	"aws:redshift/namespaceRegistration:NamespaceRegistration":                                         "aws_redshift_namespace_registration",
	"aws:arcregionswitch/plan:Plan":                                                                    "aws_arcregionswitch_plan",
	"aws:chimesdkmediapipelines/mediaInsightsPipelineConfiguration:MediaInsightsPipelineConfiguration": "aws_chimesdkmediapipelines_media_insights_pipeline_configuration",

	// Round 92: Amazon GameLift.
	"aws:gamelift/alias:Alias":                       "aws_gamelift_alias",
	"aws:gamelift/build:Build":                       "aws_gamelift_build",
	"aws:gamelift/fleet:Fleet":                       "aws_gamelift_fleet",
	"aws:gamelift/gameServerGroup:GameServerGroup":   "aws_gamelift_game_server_group",
	"aws:gamelift/gameSessionQueue:GameSessionQueue": "aws_gamelift_game_session_queue",
	"aws:gamelift/script:Script":                     "aws_gamelift_script",

	// Round 93: Amazon Kendra.
	"aws:kendra/index:Index":                                         "aws_kendra_index",
	"aws:kendra/dataSource:DataSource":                               "aws_kendra_data_source",
	"aws:kendra/faq:Faq":                                             "aws_kendra_faq",
	"aws:kendra/experience:Experience":                               "aws_kendra_experience",
	"aws:kendra/thesaurus:Thesaurus":                                 "aws_kendra_thesaurus",
	"aws:kendra/querySuggestionsBlockList:QuerySuggestionsBlockList": "aws_kendra_query_suggestions_block_list",

	// Round 94: Amazon WorkMail — no CloudFormation types for any WorkMail resource.
	"aws:workmail/organization:Organization":   "aws_workmail_organization",
	"aws:workmail/user:User":                   "aws_workmail_user",
	"aws:workmail/group:Group":                 "aws_workmail_group",
	"aws:workmail/domain:Domain":               "aws_workmail_domain",
	"aws:workmail/defaultDomain:DefaultDomain": "aws_workmail_default_domain",

	// Round 95: AWS Device Farm — no CloudFormation types.
	"aws:devicefarm/project:Project":                 "aws_devicefarm_project",
	"aws:devicefarm/devicePool:DevicePool":           "aws_devicefarm_device_pool",
	"aws:devicefarm/instanceProfile:InstanceProfile": "aws_devicefarm_instance_profile",
	"aws:devicefarm/networkProfile:NetworkProfile":   "aws_devicefarm_network_profile",
	"aws:devicefarm/testGridProject:TestGridProject": "aws_devicefarm_test_grid_project",
	"aws:devicefarm/upload:Upload":                   "aws_devicefarm_upload",

	// Round 96: Amazon Lex. Pulumi keeps every Lex V2 resource under the "lex"
	// module with a "v2models" token prefix (v2modelsBot, v2modelsIntent, …).
	"aws:lex/bot:Bot":                               "aws_lex_bot",
	"aws:lex/botAlias:BotAlias":                     "aws_lex_bot_alias",
	"aws:lex/intent:Intent":                         "aws_lex_intent",
	"aws:lex/slotType:SlotType":                     "aws_lex_slot_type",
	"aws:lex/v2modelsBot:V2modelsBot":               "aws_lexv2models_bot",
	"aws:lex/v2modelsBotLocale:V2modelsBotLocale":   "aws_lexv2models_bot_locale",
	"aws:lex/v2modelsBotVersion:V2modelsBotVersion": "aws_lexv2models_bot_version",
	"aws:lex/v2modelsIntent:V2modelsIntent":         "aws_lexv2models_intent",
	"aws:lex/v2modelsSlot:V2modelsSlot":             "aws_lexv2models_slot",
	"aws:lex/v2modelsSlotType:V2modelsSlotType":     "aws_lexv2models_slot_type",

	// Round 97: Amazon FinSpace Managed kdb — no CloudFormation types.
	"aws:finspace/kxEnvironment:KxEnvironment":   "aws_finspace_kx_environment",
	"aws:finspace/kxCluster:KxCluster":           "aws_finspace_kx_cluster",
	"aws:finspace/kxDatabase:KxDatabase":         "aws_finspace_kx_database",
	"aws:finspace/kxDataview:KxDataview":         "aws_finspace_kx_dataview",
	"aws:finspace/kxScalingGroup:KxScalingGroup": "aws_finspace_kx_scaling_group",
	"aws:finspace/kxUser:KxUser":                 "aws_finspace_kx_user",
	"aws:finspace/kxVolume:KxVolume":             "aws_finspace_kx_volume",

	// Round 98: Amazon QLDB + AWS CloudHSM v2 (Pulumi module "cloudhsmv2").
	"aws:qldb/ledger:Ledger":         "aws_qldb_ledger",
	"aws:qldb/stream:Stream":         "aws_qldb_stream",
	"aws:cloudhsmv2/cluster:Cluster": "aws_cloudhsm_v2_cluster",
	"aws:cloudhsmv2/hsm:Hsm":         "aws_cloudhsm_v2_hsm",

	// Round 99: Oracle Database@AWS / ODB.
	"aws:odb/network:Network":                                       "aws_odb_network",
	"aws:odb/cloudVmCluster:CloudVmCluster":                         "aws_odb_cloud_vm_cluster",
	"aws:odb/cloudExadataInfrastructure:CloudExadataInfrastructure": "aws_odb_cloud_exadata_infrastructure",
	"aws:odb/cloudAutonomousVmCluster:CloudAutonomousVmCluster":     "aws_odb_cloud_autonomous_vm_cluster",
	"aws:odb/networkPeeringConnection:NetworkPeeringConnection":     "aws_odb_network_peering_connection",
	"aws:odb/iamRoleAssociation:IamRoleAssociation":                 "aws_odb_iam_role_association",

	// Round 100: AWS CloudWatch Observability Admin.
	"aws:observabilityadmin/telemetryRule:TelemetryRule":                                           "aws_observabilityadmin_telemetry_rule",
	"aws:observabilityadmin/telemetryRuleForOrganization:TelemetryRuleForOrganization":             "aws_observabilityadmin_telemetry_rule_for_organization",
	"aws:observabilityadmin/centralizationRuleForOrganization:CentralizationRuleForOrganization":   "aws_observabilityadmin_centralization_rule_for_organization",
	"aws:observabilityadmin/telemetryPipeline:TelemetryPipeline":                                   "aws_observabilityadmin_telemetry_pipeline",
	"aws:observabilityadmin/s3TableIntegration:S3TableIntegration":                                 "aws_observabilityadmin_s3_table_integration",
	"aws:observabilityadmin/telemetryEnrichment:TelemetryEnrichment":                               "aws_observabilityadmin_telemetry_enrichment",
	"aws:observabilityadmin/telemetryEvaluation:TelemetryEvaluation":                               "aws_observabilityadmin_telemetry_evaluation",
	"aws:observabilityadmin/telemetryEvaluationForOrganization:TelemetryEvaluationForOrganization": "aws_observabilityadmin_telemetry_evaluation_for_organization",

	// Round 101: AWS Resilience Hub. Pulumi folds the resiliencehubv2 resources
	// into the "resiliencehub" module with a "v2" token prefix.
	"aws:resiliencehub/resiliencyPolicy:ResiliencyPolicy":   "aws_resiliencehub_resiliency_policy",
	"aws:resiliencehub/v2Assertion:V2Assertion":             "aws_resiliencehubv2_assertion",
	"aws:resiliencehub/v2InputSource:V2InputSource":         "aws_resiliencehubv2_input_source",
	"aws:resiliencehub/v2Policy:V2Policy":                   "aws_resiliencehubv2_policy",
	"aws:resiliencehub/v2Service:V2Service":                 "aws_resiliencehubv2_service",
	"aws:resiliencehub/v2ServiceFunction:V2ServiceFunction": "aws_resiliencehubv2_service_function",
	"aws:resiliencehub/v2System:V2System":                   "aws_resiliencehubv2_system",
	"aws:resiliencehub/v2UserJourney:V2UserJourney":         "aws_resiliencehubv2_user_journey",

	// Round 102: Amazon Bedrock AgentCore (runtime / gateway / browser /
	// code-interpreter) — no CloudFormation types; Pulumi folds every AgentCore
	// resource into the "bedrock" module with an "agentcore" token prefix.
	"aws:bedrock/agentcoreAgentRuntime:AgentcoreAgentRuntime":                 "aws_bedrockagentcore_agent_runtime",
	"aws:bedrock/agentcoreAgentRuntimeEndpoint:AgentcoreAgentRuntimeEndpoint": "aws_bedrockagentcore_agent_runtime_endpoint",
	"aws:bedrock/agentcoreGateway:AgentcoreGateway":                           "aws_bedrockagentcore_gateway",
	"aws:bedrock/agentcoreGatewayRule:AgentcoreGatewayRule":                   "aws_bedrockagentcore_gateway_rule",
	"aws:bedrock/agentcoreGatewayTarget:AgentcoreGatewayTarget":               "aws_bedrockagentcore_gateway_target",
	"aws:bedrock/agentcoreBrowser:AgentcoreBrowser":                           "aws_bedrockagentcore_browser",
	"aws:bedrock/agentcoreBrowserProfile:AgentcoreBrowserProfile":             "aws_bedrockagentcore_browser_profile",
	"aws:bedrock/agentcoreCodeInterpreter:AgentcoreCodeInterpreter":           "aws_bedrockagentcore_code_interpreter",

	// Round 103: Amazon Bedrock AgentCore — identity / memory / resource policy.
	"aws:bedrock/agentcoreApiKeyCredentialProvider:AgentcoreApiKeyCredentialProvider": "aws_bedrockagentcore_api_key_credential_provider",
	"aws:bedrock/agentcoreOauth2CredentialProvider:AgentcoreOauth2CredentialProvider": "aws_bedrockagentcore_oauth2_credential_provider",
	"aws:bedrock/agentcoreWorkloadIdentity:AgentcoreWorkloadIdentity":                 "aws_bedrockagentcore_workload_identity",
	"aws:bedrock/agentcoreMemory:AgentcoreMemory":                                     "aws_bedrockagentcore_memory",
	"aws:bedrock/agentcoreMemoryStrategy:AgentcoreMemoryStrategy":                     "aws_bedrockagentcore_memory_strategy",
	"aws:bedrock/agentcoreTokenVaultCmk:AgentcoreTokenVaultCmk":                       "aws_bedrockagentcore_token_vault_cmk",
	"aws:bedrock/agentcoreResourcePolicy:AgentcoreResourcePolicy":                     "aws_bedrockagentcore_resource_policy",

	// Round 104: last Bedrock AgentCore resources + Amazon Q Business + EC2 VPN concentrator.
	"aws:bedrock/agentcorePolicy:AgentcorePolicy":                                 "aws_bedrockagentcore_policy",
	"aws:bedrock/agentcorePolicyEngine:AgentcorePolicyEngine":                     "aws_bedrockagentcore_policy_engine",
	"aws:bedrock/agentcoreRegistry:AgentcoreRegistry":                             "aws_bedrockagentcore_registry",
	"aws:bedrock/agentcoreEvaluator:AgentcoreEvaluator":                           "aws_bedrockagentcore_evaluator",
	"aws:bedrock/agentcoreHarness:AgentcoreHarness":                               "aws_bedrockagentcore_harness",
	"aws:bedrock/agentcoreOnlineEvaluationConfig:AgentcoreOnlineEvaluationConfig": "aws_bedrockagentcore_online_evaluation_config",
	"aws:qbusiness/application:Application":                                       "aws_qbusiness_application",
	"aws:ec2/vpnConcentrator:VpnConcentrator":                                     "aws_vpn_concentrator",

	// Round 105: preview services newly in the Service Authorization Reference.
	// aws_accountaccess_application, aws_datazone_policy_grant and
	// aws_lambdamicrovms_microvm are MISSING from the Pulumi bridge metadata.
	// Lambda Core / Lambda MicroVMs bridge into the "lambda" module.
	"aws:lambda/coreNetworkConnector:CoreNetworkConnector": "aws_lambdacore_network_connector",
	"aws:lambda/microvmsImage:MicrovmsImage":               "aws_lambdamicrovms_image",
	"aws:uxc/accountCustomizations:AccountCustomizations":  "aws_uxc_account_customizations",
}
