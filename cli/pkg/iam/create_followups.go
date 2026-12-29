package iam

// createFollowUps are the calls the Terraform AWS provider makes right after
// creating a resource, for a setting the create call itself doesn't take: a
// log group's retention, a DynamoDB table's TTL. Without them a first apply
// is denied halfway, with the resource already created. A call every create
// makes is in mappings.go's Create instead.
//
// Every entry was read in the source of the provider v6.75.0 (each type's
// Create function and what it calls), and each operation's action in AWS's
// Service Reference (servicereference.us-east-1.amazonaws.com). The names in
// CloudFormation's spelling come from its resource schemas. exceptLiteral is
// the value that makes no call, usually the default.
//
// Not here: iam:PassRole (pass_roles.go), and the calls made only to clean up a failed create.
//
// arncodegen reads this file with -extra-mappings: keep its layout.
var createFollowUps = map[string][]attributeRule{
	"aws_account_region": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"account:DisableRegion"}},
	},
	"aws_acm_certificate": {
		{on: ActionCreate, when: []string{"privatekey"}, actions: []string{"acm:ImportCertificate"}},
	},
	"aws_ami": {
		{on: ActionCreate, when: []string{"deprecationtime"}, actions: []string{"ec2:EnableImageDeprecation"}},
	},
	"aws_ami_copy": {
		{on: ActionCreate, when: []string{"deprecationtime"}, actions: []string{"ec2:EnableImageDeprecation"}},
	},
	"aws_ami_from_instance": {
		{on: ActionCreate, when: []string{"deprecationtime"}, actions: []string{"ec2:EnableImageDeprecation"}},
	},
	"aws_api_gateway_authorizer": {
		// Only for a COGNITO_USER_POOLS one.
		{on: ActionCreate, when: []string{"authorizercredentials"}, actions: []string{"apigateway:PATCH"}},
	},
	"aws_api_gateway_rest_api": {
		{on: ActionCreate, when: []string{"body"}, actions: []string{"apigateway:PUT", "apigateway:PATCH"}},
	},
	"aws_api_gateway_stage": {
		{on: ActionCreate, when: []string{"clientcertificateid", "accesslogsettings", "accesslogsetting"}, actions: []string{"apigateway:PATCH"}},
	},
	"aws_api_gateway_usage_plan": {
		{on: ActionCreate, when: []string{"productcode"}, actions: []string{"apigateway:PATCH"}},
	},
	"aws_apigatewayv2_api": {
		{on: ActionCreate, when: []string{"body"}, actions: []string{"apigateway:PUT", "apigateway:PATCH", "apigateway:DELETE"}},
	},
	"aws_appstream_user": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"appstream:DisableUser"}},
	},
	"aws_appsync_graphql_api": {
		{on: ActionCreate, when: []string{"schema"}, actions: []string{"appsync:StartSchemaCreation"}},
	},
	"aws_athena_workgroup": {
		{on: ActionCreate, when: []string{"state"}, exceptLiteral: "ENABLED", actions: []string{"athena:UpdateWorkGroup"}},
	},
	"aws_autoscaling_group": {
		{on: ActionCreate, when: []string{"enabledmetrics", "metricscollection"}, actions: []string{"autoscaling:EnableMetricsCollection"}},
		{on: ActionCreate, when: []string{"initiallifecyclehook", "lifecyclehookspecificationlist"}, actions: []string{"autoscaling:PutLifecycleHook", "autoscaling:UpdateAutoScalingGroup"}},
		{on: ActionCreate, when: []string{"warmpool"}, actions: []string{"autoscaling:PutWarmPool"}},
		{on: ActionCreate, when: []string{"suspendedprocesses"}, actions: []string{"autoscaling:SuspendProcesses"}},
	},
	"aws_batch_compute_environment": {
		{on: ActionCreate, when: []string{"updatepolicy"}, actions: []string{"batch:UpdateComputeEnvironment"}},
	},
	"aws_cloudfront_distribution_tenant": {
		{on: ActionCreate, when: []string{"managedcertificaterequest"}, actions: []string{"cloudfront:UpdateDistributionTenant"}},
	},
	"aws_cloudsearch_domain": {
		{on: ActionCreate, when: []string{"multiaz"}, actions: []string{"cloudsearch:UpdateAvailabilityOptions"}},
		{on: ActionCreate, when: []string{"endpointoptions"}, actions: []string{"cloudsearch:UpdateDomainEndpointOptions"}},
	},
	"aws_cloudtrail": {
		{on: ActionCreate, when: []string{"enablelogging", "islogging"}, exceptLiteral: "true", actions: []string{"cloudtrail:StopLogging"}},
		{on: ActionCreate, when: []string{"eventselector", "advancedeventselector", "eventselectors", "advancedeventselectors"}, actions: []string{"cloudtrail:PutEventSelectors"}},
		{on: ActionCreate, when: []string{"insightselector", "insightselectors"}, actions: []string{"cloudtrail:PutInsightSelectors"}},
	},
	"aws_cloudwatch_contributor_insight_rule": {
		{on: ActionCreate, when: []string{"rulestate"}, exceptLiteral: "ENABLED", actions: []string{"cloudwatch:DisableInsightRules"}},
	},
	"aws_cloudwatch_contributor_managed_insight_rule": {
		{on: ActionCreate, when: []string{"state"}, actions: []string{"cloudwatch:EnableInsightRules", "cloudwatch:DisableInsightRules"}},
	},
	"aws_cloudwatch_log_group": {
		{on: ActionCreate, when: []string{"retentionindays"}, exceptLiteral: "0", actions: []string{"logs:PutRetentionPolicy"}},
	},
	"aws_cloudwatch_otel_enrichment": {
		{on: ActionCreate, when: []string{"includefilter", "excludefilter"}, actions: []string{"cloudwatch:UpdateOTelEnrichment"}},
	},
	"aws_codebuild_project": {
		{on: ActionCreate, when: []string{"projectvisibility", "visibility"}, exceptLiteral: "PRIVATE", actions: []string{"codebuild:UpdateProjectVisibility"}},
	},
	"aws_codecommit_repository": {
		{on: ActionCreate, when: []string{"defaultbranch"}, actions: []string{"codecommit:UpdateDefaultBranch"}},
	},
	"aws_cognito_user": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"cognito-idp:AdminDisableUser"}},
		{on: ActionCreate, when: []string{"password"}, actions: []string{"cognito-idp:AdminSetUserPassword"}},
	},
	"aws_cognito_user_pool": {
		{on: ActionCreate, when: []string{"mfaconfiguration"}, exceptLiteral: "OFF", actions: []string{"cognito-idp:SetUserPoolMfaConfig"}},
		{on: ActionCreate, when: []string{"webauthnconfiguration", "webauthnrelyingpartyid"}, actions: []string{"cognito-idp:SetUserPoolMfaConfig"}},
	},
	"aws_connect_routing_profile": {
		{on: ActionCreate, when: []string{"queueconfigs"}, actions: []string{"connect:AssociateRoutingProfileQueues"}},
	},
	"aws_dataexchange_revision_assets": {
		{on: ActionCreate, when: []string{"finalized"}, exceptLiteral: "false", actions: []string{"dataexchange:UpdateRevision"}},
	},
	"aws_dax_parameter_group": {
		{on: ActionCreate, when: []string{"parameters", "parameternamevalues"}, actions: []string{"dax:UpdateParameterGroup"}},
	},
	"aws_db_cluster_snapshot": {
		{on: ActionCreate, when: []string{"sharedaccounts"}, actions: []string{"rds:ModifyDBClusterSnapshotAttribute"}},
	},
	"aws_db_option_group": {
		{on: ActionCreate, when: []string{"option", "optionconfigurations"}, actions: []string{"rds:ModifyOptionGroup"}},
	},
	"aws_db_snapshot": {
		{on: ActionCreate, when: []string{"sharedaccounts"}, actions: []string{"rds:ModifyDBSnapshotAttribute"}},
	},
	"aws_db_snapshot_copy": {
		{on: ActionCreate, when: []string{"sharedaccounts"}, actions: []string{"rds:ModifyDBSnapshotAttribute"}},
	},
	"aws_default_route_table": {
		{on: ActionCreate, when: []string{"propagatingvgws"}, actions: []string{"ec2:EnableVgwRoutePropagation"}},
	},
	"aws_directory_service_directory": {
		{on: ActionCreate, when: []string{"alias", "createalias"}, actions: []string{"ds:CreateAlias"}},
		{on: ActionCreate, when: []string{"enabledirectorydataaccess"}, exceptLiteral: "false", actions: []string{"ds:EnableDirectoryDataAccess"}},
		{on: ActionCreate, when: []string{"enablesso"}, exceptLiteral: "false", actions: []string{"ds:EnableSso"}},
		{on: ActionCreate, when: []string{"desirednumberofdomaincontrollers"}, actions: []string{"ds:UpdateNumberOfDomainControllers"}},
	},
	"aws_directory_service_region": {
		{on: ActionCreate, when: []string{"desirednumberofdomaincontrollers"}, actions: []string{"ds:UpdateNumberOfDomainControllers"}},
	},
	"aws_dms_replication_config": {
		{on: ActionCreate, when: []string{"startreplication"}, exceptLiteral: "false", actions: []string{"dms:StartReplication"}},
	},
	"aws_dms_replication_task": {
		{on: ActionCreate, when: []string{"startreplicationtask"}, exceptLiteral: "false", actions: []string{"dms:StartReplicationTask"}},
	},
	"aws_dms_s3_endpoint": {
		{on: ActionCreate, when: []string{"serversideencryptionkmskeyid"}, actions: []string{"dms:ModifyEndpoint"}},
	},
	"aws_docdb_cluster_parameter_group": {
		{on: ActionCreate, when: []string{"parameter", "parameters"}, actions: []string{"rds:ModifyDBClusterParameterGroup"}},
	},
	"aws_dynamodb_table": {
		{on: ActionCreate, when: []string{"pointintimerecovery", "pointintimerecoveryspecification"}, actions: []string{"dynamodb:UpdateContinuousBackups"}},
		{on: ActionCreate, when: []string{"ttl", "timetolivespecification"}, actions: []string{"dynamodb:UpdateTimeToLive"}},
		{on: ActionCreate, when: []string{"replica"}, actions: []string{"dynamodb:UpdateTable"}},
		{on: ActionCreate, when: []string{"importtable", "importsourcespecification"}, actions: []string{"dynamodb:ImportTable"}},
		{on: ActionCreate, when: []string{"restorebackuparn"}, actions: []string{"dynamodb:RestoreTableFromBackup", "dynamodb:BatchWriteItem", "dynamodb:DeleteItem", "dynamodb:PutItem", "dynamodb:UpdateItem"}},
		{on: ActionCreate, when: []string{"restoresourcename", "restoresourcetablearn"}, actions: []string{"dynamodb:RestoreTableToPointInTime", "dynamodb:BatchWriteItem", "dynamodb:DeleteItem", "dynamodb:PutItem", "dynamodb:UpdateItem"}},
	},
	"aws_dynamodb_table_replica": {
		{on: ActionCreate, when: []string{"pointintimerecovery"}, exceptLiteral: "false", actions: []string{"dynamodb:UpdateContinuousBackups"}},
	},
	"aws_ebs_encryption_by_default": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"ec2:DisableEbsEncryptionByDefault"}},
	},
	"aws_ebs_snapshot": {
		{on: ActionCreate, when: []string{"storagetier"}, exceptLiteral: "standard", actions: []string{"ec2:ModifySnapshotTier"}},
	},
	"aws_ebs_snapshot_copy": {
		{on: ActionCreate, when: []string{"storagetier"}, exceptLiteral: "standard", actions: []string{"ec2:ModifySnapshotTier"}},
	},
	"aws_ebs_snapshot_import": {
		{on: ActionCreate, when: []string{"storagetier"}, exceptLiteral: "standard", actions: []string{"ec2:ModifySnapshotTier"}},
	},
	"aws_ec2_traffic_mirror_filter": {
		{on: ActionCreate, when: []string{"networkservices"}, actions: []string{"ec2:ModifyTrafficMirrorFilterNetworkServices"}},
	},
	"aws_ec2_transit_gateway": {
		{on: ActionCreate, when: []string{"encryptionsupport"}, exceptLiteral: "disable", actions: []string{"ec2:ModifyTransitGateway"}},
	},
	"aws_ec2_transit_gateway_connect": {
		{on: ActionCreate, when: []string{"transitgatewaydefaultroutetableassociation"}, exceptLiteral: "true", actions: []string{"ec2:DisassociateTransitGatewayRouteTable"}},
		{on: ActionCreate, when: []string{"transitgatewaydefaultroutetablepropagation"}, exceptLiteral: "true", actions: []string{"ec2:DisableTransitGatewayRouteTablePropagation"}},
	},
	"aws_ec2_transit_gateway_route_table_association": {
		{on: ActionCreate, when: []string{"replaceexistingassociation"}, exceptLiteral: "false", actions: []string{"ec2:DisassociateTransitGatewayRouteTable"}},
	},
	"aws_ec2_transit_gateway_vpc_attachment": {
		{on: ActionCreate, when: []string{"transitgatewaydefaultroutetableassociation"}, exceptLiteral: "true", actions: []string{"ec2:DisassociateTransitGatewayRouteTable"}},
		{on: ActionCreate, when: []string{"transitgatewaydefaultroutetablepropagation"}, exceptLiteral: "true", actions: []string{"ec2:DisableTransitGatewayRouteTablePropagation"}},
	},
	"aws_ec2_transit_gateway_vpc_attachment_accepter": {
		{on: ActionCreate, when: []string{"transitgatewaydefaultroutetableassociation"}, exceptLiteral: "true", actions: []string{"ec2:DisassociateTransitGatewayRouteTable"}},
		{on: ActionCreate, when: []string{"transitgatewaydefaultroutetablepropagation"}, exceptLiteral: "true", actions: []string{"ec2:DisableTransitGatewayRouteTablePropagation"}},
	},
	"aws_efs_file_system": {
		{on: ActionCreate, when: []string{"lifecyclepolicy", "lifecyclepolicies"}, actions: []string{"elasticfilesystem:PutLifecycleConfiguration"}},
		{on: ActionCreate, when: []string{"protection", "filesystemprotection"}, actions: []string{"elasticfilesystem:UpdateFileSystemProtection"}},
	},
	"aws_eip": {
		{on: ActionCreate, when: []string{"instance", "networkinterface", "instanceid"}, actions: []string{"ec2:AssociateAddress"}},
	},
	"aws_elasticache_global_replication_group": {
		{on: ActionCreate, when: []string{"automaticfailoverenabled", "cachenodetype", "engine", "engineversion"}, actions: []string{"elasticache:ModifyGlobalReplicationGroup"}},
		{on: ActionCreate, when: []string{"numnodegroups", "globalnodegroupcount"}, actions: []string{"elasticache:IncreaseNodeGroupsInGlobalReplicationGroup", "elasticache:DecreaseNodeGroupsInGlobalReplicationGroup"}},
	},
	"aws_elasticache_parameter_group": {
		{on: ActionCreate, when: []string{"parameter", "properties"}, actions: []string{"elasticache:ModifyCacheParameterGroup"}},
	},
	"aws_elasticsearch_domain": {
		{on: ActionCreate, when: []string{"autotuneoptions"}, actions: []string{"es:UpdateElasticsearchDomainConfig"}},
	},
	"aws_elb": {
		{on: ActionCreate, when: []string{"instances"}, actions: []string{"elasticloadbalancing:RegisterInstancesWithLoadBalancer"}},
		{on: ActionCreate, when: []string{"availabilityzones"}, actions: []string{"elasticloadbalancing:EnableAvailabilityZonesForLoadBalancer"}},
	},
	"aws_fsx_lustre_file_system": {
		{on: ActionCreate, when: []string{"backupid"}, actions: []string{"fsx:CreateFileSystemFromBackup"}},
	},
	"aws_fsx_openzfs_file_system": {
		{on: ActionCreate, when: []string{"backupid"}, actions: []string{"fsx:CreateFileSystemFromBackup"}},
	},
	"aws_fsx_windows_file_system": {
		{on: ActionCreate, when: []string{"backupid"}, actions: []string{"fsx:CreateFileSystemFromBackup"}},
	},
	"aws_glacier_vault": {
		{on: ActionCreate, when: []string{"accesspolicy"}, actions: []string{"glacier:SetVaultAccessPolicy"}},
		{on: ActionCreate, when: []string{"notification"}, actions: []string{"glacier:SetVaultNotifications"}},
	},
	"aws_globalaccelerator_accelerator": {
		{on: ActionCreate, when: []string{"attributes"}, actions: []string{"globalaccelerator:UpdateAcceleratorAttributes"}},
	},
	"aws_globalaccelerator_custom_routing_accelerator": {
		{on: ActionCreate, when: []string{"attributes"}, actions: []string{"globalaccelerator:UpdateAcceleratorAttributes"}},
	},
	"aws_iam_access_key": {
		{on: ActionCreate, when: []string{"status"}, exceptLiteral: "Active", actions: []string{"iam:UpdateAccessKey"}},
	},
	"aws_iam_role": {
		{on: ActionCreate, when: []string{"managedpolicyarns"}, actions: []string{"iam:AttachRolePolicy"}},
		{on: ActionCreate, when: []string{"inlinepolicy", "policies"}, actions: []string{"iam:PutRolePolicy"}},
	},
	"aws_iam_service_specific_credential": {
		{on: ActionCreate, when: []string{"status"}, exceptLiteral: "Active", actions: []string{"iam:UpdateServiceSpecificCredential"}},
	},
	"aws_iam_signing_certificate": {
		{on: ActionCreate, when: []string{"status"}, exceptLiteral: "Active", actions: []string{"iam:UpdateSigningCertificate"}},
	},
	"aws_iam_user_ssh_key": {
		{on: ActionCreate, when: []string{"status"}, actions: []string{"iam:UpdateSSHPublicKey"}},
	},
	"aws_internetmonitor_monitor": {
		{on: ActionCreate, when: []string{"status"}, exceptLiteral: "ACTIVE", actions: []string{"internetmonitor:UpdateMonitor"}},
	},
	"aws_iot_certificate": {
		{on: ActionCreate, when: []string{"capem", "cacertificatepem"}, actions: []string{"iot:RegisterCertificate"}},
		{on: ActionCreate, when: []string{"certificatepem"}, actions: []string{"iot:RegisterCertificateWithoutCA"}},
	},
	"aws_iot_thing_type": {
		{on: ActionCreate, when: []string{"deprecated", "deprecatethingtype"}, exceptLiteral: "false", actions: []string{"iot:DeprecateThingType"}},
	},
	"aws_iot_topic_rule_destination": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"iot:UpdateTopicRuleDestination"}},
	},
	"aws_kendra_index": {
		{on: ActionCreate, when: []string{"capacityunits", "documentmetadataconfigurationupdates", "documentmetadataconfigurations"}, actions: []string{"kendra:UpdateIndex"}},
	},
	"aws_kinesis_firehose_delivery_stream": {
		{on: ActionCreate, when: []string{"serversideencryption", "deliverystreamencryptionconfigurationinput"}, actions: []string{"firehose:StartDeliveryStreamEncryption"}},
	},
	"aws_kinesis_stream": {
		{on: ActionCreate, when: []string{"shardlevelmetrics", "desiredshardlevelmetrics"}, actions: []string{"kinesis:EnableEnhancedMonitoring"}},
		{on: ActionCreate, when: []string{"encryptiontype", "streamencryption"}, exceptLiteral: "NONE", actions: []string{"kinesis:StartStreamEncryption"}},
	},
	"aws_kinesisanalyticsv2_application": {
		{on: ActionCreate, when: []string{"startapplication"}, exceptLiteral: "false", actions: []string{"kinesisanalytics:StartApplication"}},
	},
	"aws_kms_external_key": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"kms:DisableKey"}},
	},
	"aws_kms_key": {
		{on: ActionCreate, when: []string{"isenabled", "enabled"}, exceptLiteral: "true", actions: []string{"kms:DisableKey"}},
		{on: ActionCreate, when: []string{"enablekeyrotation"}, exceptLiteral: "false", actions: []string{"kms:EnableKeyRotation"}},
	},
	"aws_kms_replica_external_key": {
		{on: ActionCreate, when: []string{"keymaterialbase64"}, actions: []string{"kms:ImportKeyMaterial"}},
	},
	"aws_lambda_function": {
		{on: ActionCreate, when: []string{"reservedconcurrentexecutions"}, exceptLiteral: "-1", actions: []string{"lambda:PutFunctionConcurrency"}},
	},
	"aws_lambda_function_url": {
		{on: ActionCreate, when: []string{"authorizationtype"}, exceptLiteral: "AWS_IAM", actions: []string{"lambda:AddPermission"}},
	},
	"aws_lb": {
		{on: ActionCreate, when: []string{"minimumloadbalancercapacity"}, actions: []string{"elasticloadbalancing:ModifyCapacityReservation"}},
		{on: ActionCreate, when: []string{"enforcesecuritygroupinboundrulesonprivatelinktraffic"}, actions: []string{"elasticloadbalancing:SetSecurityGroups"}},
	},
	"aws_lb_listener": {
		{on: ActionCreate, when: []string{"tcpidletimeoutseconds", "routinghttprequestxamznmtlsclientcertheadername", "routinghttprequestxamznmtlsclientcertissuerheadername", "routinghttprequestxamznmtlsclientcertleafheadername", "routinghttprequestxamznmtlsclientcertserialnumberheadername", "routinghttprequestxamznmtlsclientcertsubjectheadername", "routinghttprequestxamznmtlsclientcertvalidityheadername", "routinghttprequestxamzntlsciphersuiteheadername", "routinghttprequestxamzntlsversionheadername", "routinghttpresponseaccesscontrolallowcredentialsheadervalue", "routinghttpresponseaccesscontrolallowheadersheadervalue", "routinghttpresponseaccesscontrolallowmethodsheadervalue", "routinghttpresponseaccesscontrolalloworiginheadervalue", "routinghttpresponseaccesscontrolexposeheadersheadervalue", "routinghttpresponseaccesscontrolmaxageheadervalue", "routinghttpresponsecontentsecuritypolicyheadervalue", "routinghttpresponseserverenabled", "routinghttpresponsestricttransportsecurityheadervalue", "routinghttpresponsexcontenttypeoptionsheadervalue", "routinghttpresponsexframeoptionsheadervalue", "listenerattributes"}, actions: []string{"elasticloadbalancing:ModifyListenerAttributes"}},
	},
	"aws_lightsail_container_service": {
		{on: ActionCreate, when: []string{"isdisabled"}, exceptLiteral: "false", actions: []string{"lightsail:UpdateContainerService"}},
	},
	"aws_lightsail_database": {
		{on: ActionCreate, when: []string{"backupretentionenabled", "backupretention"}, exceptLiteral: "true", actions: []string{"lightsail:UpdateRelationalDatabase"}},
	},
	"aws_lightsail_distribution": {
		{on: ActionCreate, when: []string{"isenabled"}, exceptLiteral: "true", actions: []string{"lightsail:UpdateDistribution"}},
	},
	"aws_lightsail_instance": {
		{on: ActionCreate, when: []string{"addon", "addons"}, actions: []string{"lightsail:EnableAddOn"}},
	},
	"aws_m2_deployment": {
		{on: ActionCreate, when: []string{"start"}, exceptLiteral: "false", actions: []string{"m2:StartApplication"}},
	},
	"aws_mailmanager_ingress_point": {
		{on: ActionCreate, when: []string{"statustoupdate"}, actions: []string{"ses:UpdateIngressPoint"}},
	},
	"aws_medialive_channel": {
		{on: ActionCreate, when: []string{"startchannel"}, exceptLiteral: "false", actions: []string{"medialive:StartChannel"}},
	},
	"aws_memorydb_parameter_group": {
		{on: ActionCreate, when: []string{"parameter", "parameters"}, actions: []string{"memorydb:UpdateParameterGroup"}},
	},
	"aws_mq_broker": {
		{on: ActionCreate, when: []string{"resourcesharearns"}, actions: []string{"mq:UpdateBroker", "mq:RebootBroker"}},
	},
	"aws_neptune_cluster_parameter_group": {
		{on: ActionCreate, when: []string{"parameter", "parameters"}, actions: []string{"rds:ModifyDBClusterParameterGroup"}},
	},
	"aws_neptune_parameter_group": {
		{on: ActionCreate, when: []string{"parameter", "parameters"}, actions: []string{"rds:ModifyDBParameterGroup"}},
	},
	"aws_network_acl": {
		{on: ActionCreate, when: []string{"ingress", "egress"}, actions: []string{"ec2:CreateNetworkAclEntry"}},
	},
	"aws_network_interface": {
		{on: ActionCreate, when: []string{"privateips"}, actions: []string{"ec2:AssignPrivateIpAddresses"}},
		{on: ActionCreate, when: []string{"attachment"}, actions: []string{"ec2:AttachNetworkInterface"}},
	},
	"aws_notifications_organizations_access": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"notifications:DisableNotificationsAccessForOrganization"}},
	},
	"aws_organizations_account": {
		{on: ActionCreate, when: []string{"creategovcloud"}, exceptLiteral: "false", actions: []string{"organizations:CreateGovCloudAccount"}},
		{on: ActionCreate, when: []string{"parentid", "parentids"}, actions: []string{"organizations:MoveAccount"}},
	},
	"aws_pinpoint_app": {
		{on: ActionCreate, when: []string{"campaignhook", "limits", "quiettime"}, actions: []string{"mobiletargeting:UpdateApplicationSettings"}},
	},
	"aws_pinpointsmsvoicev2_event_destination": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"sms-voice:UpdateEventDestination"}},
	},
	"aws_pinpointsmsvoicev2_phone_number": {
		{on: ActionCreate, when: []string{"selfmanagedoptoutsenabled", "twowaychannelenabled"}, exceptLiteral: "false", actions: []string{"sms-voice:UpdatePhoneNumber"}},
		{on: ActionCreate, when: []string{"twowaychannelarn", "twowaychannelrole"}, actions: []string{"sms-voice:UpdatePhoneNumber"}},
	},
	"aws_pinpointsmsvoicev2_pool": {
		{on: ActionCreate, when: []string{"optoutlistname", "selfmanagedoptoutsenabled", "sharedroutesenabled", "twowayenabled", "twowaychannelarn", "twowaychannelrole"}, actions: []string{"sms-voice:UpdatePool"}},
		{on: ActionCreate, when: []string{"originationidentities"}, actions: []string{"sms-voice:AssociateOriginationIdentity"}},
	},
	"aws_prometheus_workspace": {
		{on: ActionCreate, when: []string{"loggingconfiguration"}, actions: []string{"aps:CreateLoggingConfiguration"}},
	},
	"aws_quicksight_data_set": {
		{on: ActionCreate, when: []string{"refreshproperties", "datasetrefreshproperties"}, actions: []string{"quicksight:PutDataSetRefreshProperties"}},
	},
	"aws_rds_cluster_snapshot_copy": {
		{on: ActionCreate, when: []string{"sharedaccounts"}, actions: []string{"rds:ModifyDBClusterSnapshotAttribute"}},
	},
	"aws_redshift_cluster": {
		{on: ActionCreate, when: []string{"encrypted"}, exceptLiteral: "true", actions: []string{"redshift:ModifyCluster"}},
		{on: ActionCreate, when: []string{"snapshotidentifier", "snapshotarn"}, actions: []string{"redshift:RestoreFromClusterSnapshot", "redshift:ModifyCluster"}},
	},
	"aws_redshift_parameter_group": {
		{on: ActionCreate, when: []string{"parameter", "parameters"}, actions: []string{"redshift:ModifyClusterParameterGroup"}},
	},
	"aws_resourceexplorer2_index": {
		{on: ActionCreate, when: []string{"type"}, exceptLiteral: "LOCAL", actions: []string{"resource-explorer-2:UpdateIndexType"}},
	},
	"aws_resourceexplorer2_view": {
		{on: ActionCreate, when: []string{"defaultview"}, exceptLiteral: "false", actions: []string{"resource-explorer-2:AssociateDefaultView"}},
	},
	"aws_route53_hosted_zone_dnssec": {
		{on: ActionCreate, when: []string{"signingstatus"}, exceptLiteral: "SIGNING", actions: []string{"route53:DisableHostedZoneDNSSEC"}},
	},
	"aws_route53_resolver_firewall_domain_list": {
		{on: ActionCreate, when: []string{"domains"}, actions: []string{"route53resolver:UpdateFirewallDomains"}},
	},
	"aws_route53_zone": {
		{on: ActionCreate, when: []string{"vpc", "vpcs"}, actions: []string{"route53:AssociateVPCWithHostedZone"}},
		{on: ActionCreate, when: []string{"enableacceleratedrecovery"}, exceptLiteral: "false", actions: []string{"route53:UpdateHostedZoneFeatures"}},
	},
	"aws_route53domains_domain": {
		{on: ActionCreate, when: []string{"nameserver"}, actions: []string{"route53domains:UpdateDomainNameservers"}},
	},
	"aws_route_table": {
		{on: ActionCreate, when: []string{"route"}, actions: []string{"ec2:CreateRoute"}},
		{on: ActionCreate, when: []string{"propagatingvgws"}, actions: []string{"ec2:EnableVgwRoutePropagation"}},
	},
	"aws_s3_access_point": {
		{on: ActionCreate, when: []string{"policy"}, actions: []string{"s3:PutAccessPointPolicy"}},
	},
	"aws_s3_bucket": {
		{on: ActionCreate, when: []string{"policy"}, actions: []string{"s3:PutBucketPolicy"}},
		{on: ActionCreate, when: []string{"corsrule", "corsconfiguration"}, actions: []string{"s3:PutBucketCORS"}},
		{on: ActionCreate, when: []string{"website", "websiteconfiguration"}, actions: []string{"s3:PutBucketWebsite"}},
		{on: ActionCreate, when: []string{"versioning", "versioningconfiguration"}, actions: []string{"s3:PutBucketVersioning"}},
		{on: ActionCreate, when: []string{"grant"}, actions: []string{"s3:PutBucketAcl"}},
		{on: ActionCreate, when: []string{"logging", "loggingconfiguration"}, actions: []string{"s3:PutBucketLogging"}},
		{on: ActionCreate, when: []string{"lifecyclerule", "lifecycleconfiguration"}, actions: []string{"s3:PutLifecycleConfiguration"}},
		{on: ActionCreate, when: []string{"accelerationstatus", "accelerateconfiguration"}, actions: []string{"s3:PutAccelerateConfiguration"}},
		{on: ActionCreate, when: []string{"requestpayer"}, actions: []string{"s3:PutBucketRequestPayment"}},
		{on: ActionCreate, when: []string{"replicationconfiguration"}, actions: []string{"s3:PutReplicationConfiguration"}},
		{on: ActionCreate, when: []string{"serversideencryptionconfiguration", "bucketencryption"}, actions: []string{"s3:PutEncryptionConfiguration"}},
		{on: ActionCreate, when: []string{"objectlockenabled", "objectlockconfiguration"}, exceptLiteral: "false", actions: []string{"s3:PutBucketObjectLockConfiguration", "s3:PutBucketVersioning"}},
	},
	"aws_s3tables_table": {
		{on: ActionCreate, when: []string{"maintenanceconfiguration"}, actions: []string{"s3tables:PutTableMaintenanceConfiguration"}},
	},
	"aws_s3tables_table_bucket": {
		{on: ActionCreate, when: []string{"maintenanceconfiguration", "unreferencedfileremoval"}, actions: []string{"s3tables:PutTableBucketMaintenanceConfiguration"}},
	},
	"aws_secretsmanager_secret": {
		{on: ActionCreate, when: []string{"policy"}, actions: []string{"secretsmanager:PutResourcePolicy"}},
	},
	"aws_secretsmanager_secret_rotation": {
		{on: ActionCreate, when: []string{"rotationenabled"}, exceptLiteral: "true", actions: []string{"secretsmanager:CancelRotateSecret"}},
	},
	"aws_securityhub_feature_v2": {
		{on: ActionCreate, when: []string{"featurestatus"}, actions: []string{"securityhub:DisableSecurityHubFeatureV2"}},
	},
	"aws_securityhub_member": {
		{on: ActionCreate, when: []string{"invite"}, exceptLiteral: "false", actions: []string{"securityhub:InviteMembers"}},
	},
	"aws_servicecatalog_organizations_access": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"servicecatalog:DisableAWSOrganizationsAccess"}},
	},
	"aws_servicecatalog_tag_option": {
		{on: ActionCreate, when: []string{"active"}, exceptLiteral: "true", actions: []string{"servicecatalog:UpdateTagOption"}},
	},
	"aws_ses_configuration_set": {
		{on: ActionCreate, when: []string{"deliveryoptions"}, actions: []string{"ses:PutConfigurationSetDeliveryOptions"}},
		{on: ActionCreate, when: []string{"reputationmetricsenabled"}, exceptLiteral: "false", actions: []string{"ses:UpdateConfigurationSetReputationMetricsEnabled"}},
		{on: ActionCreate, when: []string{"sendingenabled"}, exceptLiteral: "true", actions: []string{"ses:UpdateConfigurationSetSendingEnabled"}},
	},
	"aws_shield_proactive_engagement": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"shield:DisableProactiveEngagement"}},
	},
	"aws_ssm_document": {
		{on: ActionCreate, when: []string{"permissions"}, actions: []string{"ssm:ModifyDocumentPermission"}},
	},
	"aws_ssm_maintenance_window": {
		{on: ActionCreate, when: []string{"enabled"}, exceptLiteral: "true", actions: []string{"ssm:UpdateMaintenanceWindow"}},
	},
	"aws_storagegateway_gateway": {
		{on: ActionCreate, when: []string{"smbactivedirectorysettings"}, actions: []string{"storagegateway:JoinDomain"}},
		{on: ActionCreate, when: []string{"smbguestpassword"}, actions: []string{"storagegateway:SetSMBGuestPassword"}},
		{on: ActionCreate, when: []string{"averagedownloadratelimitinbitspersec", "averageuploadratelimitinbitspersec"}, actions: []string{"storagegateway:UpdateBandwidthRateLimit"}},
		{on: ActionCreate, when: []string{"cloudwatchloggrouparn"}, actions: []string{"storagegateway:UpdateGatewayInformation"}},
		{on: ActionCreate, when: []string{"maintenancestarttime"}, actions: []string{"storagegateway:UpdateMaintenanceStartTime"}},
		{on: ActionCreate, when: []string{"smbfilesharevisibility"}, exceptLiteral: "false", actions: []string{"storagegateway:UpdateSMBFileShareVisibility"}},
		{on: ActionCreate, when: []string{"smbsecuritystrategy"}, actions: []string{"storagegateway:UpdateSMBSecurityStrategy"}},
	},
	"aws_synthetics_canary": {
		{on: ActionCreate, when: []string{"startcanary", "startcanaryaftercreation"}, exceptLiteral: "false", actions: []string{"synthetics:StartCanary"}},
	},
	"aws_timestreaminfluxdb_db_cluster": {
		{on: ActionCreate, when: []string{"restore"}, actions: []string{"timestream-influxdb:RestoreFromDbBackup"}},
	},
	"aws_timestreaminfluxdb_db_instance": {
		{on: ActionCreate, when: []string{"restore"}, actions: []string{"timestream-influxdb:RestoreFromDbBackup"}},
	},
	"aws_transfer_server": {
		{on: ActionCreate, when: []string{"endpointdetails"}, actions: []string{"transfer:UpdateServer", "transfer:StopServer", "transfer:StartServer"}},
	},
	"aws_vpc_encryption_control": {
		{on: ActionCreate, when: []string{"mode"}, exceptLiteral: "monitor", actions: []string{"ec2:ModifyVpcEncryptionControl"}},
	},
	"aws_vpc_endpoint": {
		{on: ActionCreate, when: []string{"autoaccept"}, exceptLiteral: "false", actions: []string{"ec2:AcceptVpcEndpointConnections"}},
	},
	"aws_vpc_endpoint_service": {
		{on: ActionCreate, when: []string{"allowedprincipals"}, actions: []string{"ec2:ModifyVpcEndpointServicePermissions"}},
	},
	"aws_vpc_ipam_resource_discovery": {
		{on: ActionCreate, when: []string{"organizationalunitexclusion", "organizationalunitexclusions"}, actions: []string{"ec2:ModifyIpamResourceDiscovery"}},
	},
	"aws_vpc_peering_connection": {
		{on: ActionCreate, when: []string{"autoaccept"}, exceptLiteral: "false", actions: []string{"ec2:AcceptVpcPeeringConnection"}},
		{on: ActionCreate, when: []string{"accepter", "requester"}, actions: []string{"ec2:ModifyVpcPeeringConnectionOptions"}},
	},
	"aws_vpc_peering_connection_accepter": {
		{on: ActionCreate, when: []string{"accepter", "requester"}, actions: []string{"ec2:ModifyVpcPeeringConnectionOptions"}},
	},
	"aws_vpn_gateway": {
		{on: ActionCreate, when: []string{"vpcid"}, actions: []string{"ec2:AttachVpnGateway"}},
	},
	"aws_waf_byte_match_set": {
		{on: ActionCreate, when: []string{"bytematchtuples"}, actions: []string{"waf:UpdateByteMatchSet"}},
	},
	"aws_waf_geo_match_set": {
		{on: ActionCreate, when: []string{"geomatchconstraint"}, actions: []string{"waf:UpdateGeoMatchSet"}},
	},
	"aws_waf_ipset": {
		{on: ActionCreate, when: []string{"ipsetdescriptors"}, actions: []string{"waf:UpdateIPSet"}},
	},
	"aws_waf_rate_based_rule": {
		{on: ActionCreate, when: []string{"predicates", "matchpredicates"}, actions: []string{"waf:UpdateRateBasedRule"}},
	},
	"aws_waf_regex_match_set": {
		{on: ActionCreate, when: []string{"regexmatchtuple"}, actions: []string{"waf:UpdateRegexMatchSet"}},
	},
	"aws_waf_regex_pattern_set": {
		{on: ActionCreate, when: []string{"regexpatternstrings"}, actions: []string{"waf:UpdateRegexPatternSet"}},
	},
	"aws_waf_rule": {
		{on: ActionCreate, when: []string{"predicates"}, actions: []string{"waf:UpdateRule"}},
	},
	"aws_waf_rule_group": {
		{on: ActionCreate, when: []string{"activatedrule"}, actions: []string{"waf:UpdateRuleGroup"}},
	},
	"aws_waf_size_constraint_set": {
		{on: ActionCreate, when: []string{"sizeconstraints"}, actions: []string{"waf:UpdateSizeConstraintSet"}},
	},
	"aws_waf_sql_injection_match_set": {
		{on: ActionCreate, when: []string{"sqlinjectionmatchtuples"}, actions: []string{"waf:UpdateSqlInjectionMatchSet"}},
	},
	"aws_waf_web_acl": {
		{on: ActionCreate, when: []string{"rules"}, actions: []string{"waf:UpdateWebACL"}},
		{on: ActionCreate, when: []string{"loggingconfiguration"}, actions: []string{"waf:PutLoggingConfiguration"}},
	},
	"aws_waf_xss_match_set": {
		{on: ActionCreate, when: []string{"xssmatchtuples"}, actions: []string{"waf:UpdateXssMatchSet"}},
	},
	"aws_wafregional_byte_match_set": {
		{on: ActionCreate, when: []string{"bytematchtuples"}, actions: []string{"waf-regional:UpdateByteMatchSet"}},
	},
	"aws_wafregional_geo_match_set": {
		{on: ActionCreate, when: []string{"geomatchconstraint", "geomatchconstraints"}, actions: []string{"waf-regional:UpdateGeoMatchSet"}},
	},
	"aws_wafregional_ipset": {
		{on: ActionCreate, when: []string{"ipsetdescriptor", "ipsetdescriptors"}, actions: []string{"waf-regional:UpdateIPSet"}},
	},
	"aws_wafregional_rate_based_rule": {
		{on: ActionCreate, when: []string{"predicate", "matchpredicates"}, actions: []string{"waf-regional:UpdateRateBasedRule"}},
	},
	"aws_wafregional_regex_match_set": {
		{on: ActionCreate, when: []string{"regexmatchtuple"}, actions: []string{"waf-regional:UpdateRegexMatchSet"}},
	},
	"aws_wafregional_regex_pattern_set": {
		{on: ActionCreate, when: []string{"regexpatternstrings"}, actions: []string{"waf-regional:UpdateRegexPatternSet"}},
	},
	"aws_wafregional_rule": {
		{on: ActionCreate, when: []string{"predicate", "predicates"}, actions: []string{"waf-regional:UpdateRule"}},
	},
	"aws_wafregional_rule_group": {
		{on: ActionCreate, when: []string{"activatedrule"}, actions: []string{"waf-regional:UpdateRuleGroup"}},
	},
	"aws_wafregional_size_constraint_set": {
		{on: ActionCreate, when: []string{"sizeconstraints"}, actions: []string{"waf-regional:UpdateSizeConstraintSet"}},
	},
	"aws_wafregional_sql_injection_match_set": {
		{on: ActionCreate, when: []string{"sqlinjectionmatchtuple", "sqlinjectionmatchtuples"}, actions: []string{"waf-regional:UpdateSqlInjectionMatchSet"}},
	},
	"aws_wafregional_web_acl": {
		{on: ActionCreate, when: []string{"rule", "rules"}, actions: []string{"waf-regional:UpdateWebACL"}},
		{on: ActionCreate, when: []string{"loggingconfiguration"}, actions: []string{"waf-regional:PutLoggingConfiguration"}},
	},
	"aws_wafregional_xss_match_set": {
		{on: ActionCreate, when: []string{"xssmatchtuple", "xssmatchtuples"}, actions: []string{"waf-regional:UpdateXssMatchSet"}},
	},
	"aws_workmail_user": {
		{on: ActionCreate, when: []string{"city", "company", "country", "department", "initials", "jobtitle", "office", "street", "telephone", "zipcode"}, actions: []string{"workmail:UpdateUser"}},
	},
	"aws_workspaces_directory": {
		{on: ActionCreate, when: []string{"ipgroupids"}, actions: []string{"workspaces:AssociateIpGroups"}},
		{on: ActionCreate, when: []string{"certificatebasedauthproperties"}, actions: []string{"workspaces:ModifyCertificateBasedAuthProperties"}},
		{on: ActionCreate, when: []string{"samlproperties"}, actions: []string{"workspaces:ModifySamlProperties"}},
		{on: ActionCreate, when: []string{"selfservicepermissions"}, actions: []string{"workspaces:ModifySelfservicePermissions"}},
		{on: ActionCreate, when: []string{"workspaceaccessproperties"}, actions: []string{"workspaces:ModifyWorkspaceAccessProperties"}},
		{on: ActionCreate, when: []string{"workspacecreationproperties"}, actions: []string{"workspaces:ModifyWorkspaceCreationProperties"}},
	},
}

func init() {
	for typ, rules := range createFollowUps {
		attributeActions[typ] = append(attributeActions[typ], rules...)
	}
}
