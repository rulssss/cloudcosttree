package iam

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
)

// passedRoles says how a type hands IAM roles to AWS, which then checks
// iam:PassRole on them. Creating always passes the ones the resource sets.
type passedRoles struct {
	// args are the arguments holding a role's ARN or name, by path.
	args []string
	// profiles are those holding an instance profile: the role is inside it.
	profiles []string
	// templates are those naming a launch template: the instance profile is
	// inside it.
	templates []string
	// required marks a type that always has one, at the top level: a scan that
	// finds none read an incomplete file.
	required bool
	// update marks an update call that takes the role. Most providers' update
	// functions send it again whatever changed, so any change counts.
	update bool
	// remove marks a delete that sends the role too.
	remove bool
	// prior marks a call that also names the roles an update takes away, and
	// priorArgs does for these arguments alone.
	prior     bool
	priorArgs []string
	// rules marks a type whose attributeActions say when the roles are
	// passed; these are only which.
	rules bool
}

// old returns the arguments whose previous roles a call may name, or an empty
// passedRoles.
func (p passedRoles) old() passedRoles {
	if p.prior || p.remove {
		return p
	}
	return passedRoles{args: p.priorArgs}
}

// roleArguments lists every mapped type with a role argument whose calls
// AWS's Service Reference lists iam:PassRole for
// (servicereference.us-east-1.amazonaws.com, Operations[].AuthorizedActions).
// The arguments come from the provider's schema (v6.75.0),
// and each delete was read in its source.
//
// An Auto Scaling group passes the role of its launch template on every
// create and update, and not its launch configuration's, which is passed when
// that one is created
// (docs.aws.amazon.com/autoscaling/ec2/userguide/ec2-auto-scaling-launch-template-permissions.html).
//
// A path may go into a JSON string (a Batch job definition), and
// "settings=NAME" is the setting called NAME of a list of names and values.
//
// Left out: an argument with "role" in its name that isn't an IAM role of
// this account passed to the service (pass_roles_test.go lists each one and
// why). Test and table are checked against testdata/pass_role_reference.json;
// scripts/gen-pass-role-reference.py rebuilds it for a new provider version.
var roleArguments = map[string]passedRoles{
	"aws_instance":                                  {profiles: []string{"iam_instance_profile"}, templates: []string{"launch_template.id", "launch_template.name"}, rules: true},
	"aws_launch_configuration":                      {profiles: []string{"iam_instance_profile"}},
	"aws_launch_template":                           {profiles: []string{"iam_instance_profile.arn", "iam_instance_profile.name"}, update: true},
	"aws_spot_instance_request":                     {profiles: []string{"iam_instance_profile"}, templates: []string{"launch_template.id", "launch_template.name"}},
	"aws_ec2_fleet":                                 {templates: []string{"launch_template_config.launch_template_specification.launch_template_id", "launch_template_config.launch_template_specification.launch_template_name"}},
	"aws_imagebuilder_infrastructure_configuration": {profiles: []string{"instance_profile_name"}, update: true},
	"aws_batch_job_definition":                      {args: []string{"container_properties.executionRoleArn", "container_properties.jobRoleArn", "ecs_properties.taskProperties.executionRoleArn", "ecs_properties.taskProperties.taskRoleArn", "node_properties.nodeRangeProperties.container.executionRoleArn", "node_properties.nodeRangeProperties.container.jobRoleArn", "node_properties.nodeRangeProperties.ecsProperties.taskProperties.executionRoleArn", "node_properties.nodeRangeProperties.ecsProperties.taskProperties.taskRoleArn"}, update: true},
	"aws_db_instance":                               {args: []string{"domain_iam_role_name", "monitoring_role_arn", "s3_import.ingestion_role"}, profiles: []string{"custom_iam_instance_profile"}, rules: true},
	"aws_rds_cluster":                               {args: []string{"domain_iam_role_name", "iam_roles", "monitoring_role_arn", "s3_import.ingestion_role"}, priorArgs: []string{"iam_roles"}, rules: true},
	"aws_rds_cluster_instance":                      {args: []string{"monitoring_role_arn"}, profiles: []string{"custom_iam_instance_profile"}, rules: true},
	"aws_neptune_cluster":                           {args: []string{"iam_roles"}, prior: true, rules: true},
	"aws_rds_cluster_role_association":              {args: []string{"role_arn"}, required: true, remove: true},
	"aws_db_instance_role_association":              {args: []string{"role_arn"}, required: true, remove: true},
	"aws_db_proxy":                                  {args: []string{"role_arn"}, required: true, update: true},
	"aws_rds_export_task":                           {args: []string{"iam_role_arn"}, required: true},
	"aws_db_option_group":                           {args: []string{"option.option_settings=IAM_ROLE_ARN.value"}, update: true},
	"aws_api_gateway_authorizer":                    {args: []string{"authorizer_credentials"}, update: true},
	"aws_api_gateway_integration":                   {args: []string{"credentials"}, update: true},
	// CloudFormation only: the integration is part of the method there.
	"aws_api_gateway_method":                                           {update: true},
	"aws_apigatewayv2_api":                                             {args: []string{"credentials_arn"}, update: true},
	"aws_apigatewayv2_authorizer":                                      {args: []string{"authorizer_credentials_arn"}, update: true},
	"aws_apigatewayv2_integration":                                     {args: []string{"credentials_arn"}, update: true},
	"aws_cognito_user_pool":                                            {args: []string{"sms_configuration.sns_caller_arn"}, update: true},
	"aws_dms_replication_instance":                                     {args: []string{"kerberos_authentication_settings.key_cache_secret_iam_arn"}, update: true},
	"aws_amplify_app":                                                  {args: []string{"compute_role_arn", "iam_service_role_arn"}, update: true},
	"aws_api_gateway_account":                                          {args: []string{"cloudwatch_role_arn"}, update: true},
	"aws_appautoscaling_target":                                        {args: []string{"role_arn"}, update: true},
	"aws_appconfig_configuration_profile":                              {args: []string{"retrieval_role_arn"}, update: true},
	"aws_appconfig_environment":                                        {args: []string{"monitor.alarm_role_arn"}, update: true},
	"aws_appconfig_extension":                                          {args: []string{"action_point.action.role_arn"}, update: true},
	"aws_appflow_connector_profile":                                    {args: []string{"connector_profile_config.connector_profile_properties.redshift.data_api_role_arn", "connector_profile_config.connector_profile_properties.redshift.role_arn"}, update: true},
	"aws_appflow_flow":                                                 {args: []string{"metadata_catalog_config.glue_data_catalog.role_arn"}, update: true},
	"aws_apprunner_service":                                            {args: []string{"instance_configuration.instance_role_arn", "source_configuration.authentication_configuration.access_role_arn"}, update: true},
	"aws_appstream_fleet":                                              {args: []string{"iam_role_arn"}, update: true},
	"aws_appstream_image_builder":                                      {args: []string{"iam_role_arn"}},
	"aws_appsync_api":                                                  {args: []string{"event_config.log_config.cloudwatch_logs_role_arn"}, update: true},
	"aws_appsync_datasource":                                           {args: []string{"service_role_arn"}, update: true},
	"aws_appsync_graphql_api":                                          {args: []string{"merged_api_execution_role_arn", "log_config.cloudwatch_logs_role_arn"}, update: true},
	"aws_arcregionswitch_plan":                                         {args: []string{"execution_role"}, update: true, required: true},
	"aws_athena_workgroup":                                             {args: []string{"configuration.execution_role"}, update: true},
	"aws_autoscaling_group":                                            {args: []string{"service_linked_role_arn", "initial_lifecycle_hook.role_arn"}, templates: []string{"launch_template.id", "launch_template.name", "mixed_instances_policy.launch_template.launch_template_specification.launch_template_id", "mixed_instances_policy.launch_template.launch_template_specification.launch_template_name", "mixed_instances_policy.launch_template.override.launch_template_specification.launch_template_id", "mixed_instances_policy.launch_template.override.launch_template_specification.launch_template_name"}, update: true},
	"aws_autoscaling_lifecycle_hook":                                   {args: []string{"role_arn"}, update: true},
	"aws_backup_plan":                                                  {args: []string{"scan_setting.scanner_role_arn"}, update: true},
	"aws_backup_restore_testing_selection":                             {args: []string{"iam_role_arn"}, update: true, required: true},
	"aws_backup_selection":                                             {args: []string{"iam_role_arn"}, required: true},
	"aws_batch_compute_environment":                                    {args: []string{"service_role", "compute_resources.spot_iam_fleet_role"}, profiles: []string{"compute_resources.instance_role"}, update: true},
	"aws_bedrock_custom_model":                                         {args: []string{"role_arn"}, required: true},
	"aws_bedrock_evaluation_job":                                       {args: []string{"role_arn"}, required: true},
	"aws_bedrock_model_invocation_logging_configuration":               {args: []string{"logging_config.cloudwatch_config.role_arn"}, update: true},
	"aws_bedrockagent_agent":                                           {args: []string{"agent_resource_role_arn"}, update: true, required: true},
	"aws_bedrockagent_flow":                                            {args: []string{"execution_role_arn"}, update: true, required: true},
	"aws_bedrockagent_knowledge_base":                                  {args: []string{"role_arn"}, update: true, required: true},
	"aws_bedrockagentcore_agent_runtime":                               {args: []string{"role_arn"}, update: true, required: true},
	"aws_bedrockagentcore_browser":                                     {args: []string{"execution_role_arn"}},
	"aws_bedrockagentcore_code_interpreter":                            {args: []string{"execution_role_arn"}},
	"aws_bedrockagentcore_gateway":                                     {args: []string{"role_arn"}, update: true, required: true},
	"aws_bedrockagentcore_harness":                                     {args: []string{"execution_role_arn"}, update: true, required: true},
	"aws_bedrockagentcore_memory":                                      {args: []string{"memory_execution_role_arn"}, update: true},
	"aws_bedrockagentcore_memory_strategy":                             {args: []string{"memory_execution_role_arn"}, update: true},
	"aws_bedrockagentcore_online_evaluation_config":                    {args: []string{"evaluation_execution_role_arn"}, update: true, required: true},
	"aws_budgets_budget_action":                                        {args: []string{"execution_role_arn"}, update: true, required: true},
	"aws_chatbot_slack_channel_configuration":                          {args: []string{"iam_role_arn"}, update: true, required: true},
	"aws_chatbot_teams_channel_configuration":                          {args: []string{"iam_role_arn"}, update: true, required: true},
	"aws_chimesdkmediapipelines_media_insights_pipeline_configuration": {args: []string{"resource_access_role_arn", "elements.amazon_transcribe_call_analytics_processor_configuration.post_call_analytics_settings.data_access_role_arn"}, update: true, required: true},
	"aws_cleanrooms_membership":                                        {args: []string{"default_result_configuration.role_arn"}, update: true},
	"aws_cloudcontrolapi_resource":                                     {args: []string{"role_arn"}, update: true, remove: true},
	"aws_cloudformation_stack":                                         {args: []string{"iam_role_arn"}, update: true},
	"aws_cloudformation_stack_set":                                     {args: []string{"administration_role_arn"}, update: true},
	"aws_cloudformation_type":                                          {args: []string{"execution_role_arn", "logging_config.log_role_arn"}},
	"aws_cloudfront_realtime_log_config":                               {args: []string{"endpoint.kinesis_stream_config.role_arn"}, update: true},
	"aws_cloudtrail":                                                   {args: []string{"cloud_watch_logs_role_arn"}, update: true},
	"aws_cloudwatch_event_endpoint":                                    {args: []string{"role_arn"}, update: true},
	"aws_cloudwatch_event_rule":                                        {args: []string{"role_arn"}, update: true},
	"aws_cloudwatch_event_target":                                      {args: []string{"role_arn"}, update: true},
	"aws_cloudwatch_log_destination":                                   {args: []string{"role_arn"}, update: true, required: true},
	"aws_cloudwatch_log_subscription_filter":                           {args: []string{"role_arn"}, update: true},
	"aws_cloudwatch_metric_stream":                                     {args: []string{"role_arn"}, update: true, required: true},
	"aws_codebuild_fleet":                                              {args: []string{"fleet_service_role"}, update: true},
	"aws_codebuild_project":                                            {args: []string{"resource_access_role", "service_role", "build_batch_config.service_role"}, update: true, required: true},
	"aws_codedeploy_deployment_group":                                  {args: []string{"service_role_arn"}, update: true, required: true},
	"aws_codepipeline":                                                 {args: []string{"role_arn", "stage.action.role_arn", "stage.before_entry.condition.rule.role_arn", "stage.on_failure.condition.rule.role_arn", "stage.on_success.condition.rule.role_arn"}, update: true, required: true},
	"aws_cognito_identity_pool_roles_attachment":                       {args: []string{"roles", "role_mapping.mapping_rule.role_arn"}, update: true, required: true},
	"aws_cognito_managed_user_pool_client":                             {args: []string{"analytics_configuration.role_arn"}, update: true},
	"aws_cognito_user_group":                                           {args: []string{"role_arn"}, update: true},
	"aws_cognito_user_pool_client":                                     {args: []string{"analytics_configuration.role_arn"}, update: true},
	"aws_comprehend_document_classifier":                               {args: []string{"data_access_role_arn"}, update: true, required: true},
	"aws_comprehend_entity_recognizer":                                 {args: []string{"data_access_role_arn"}, update: true, required: true},
	"aws_config_configuration_aggregator":                              {args: []string{"organization_aggregation_source.role_arn"}, update: true},
	"aws_config_configuration_recorder":                                {args: []string{"role_arn"}, update: true, required: true},
	"aws_datasync_location_efs":                                        {args: []string{"file_system_access_role_arn"}},
	"aws_datasync_location_s3":                                         {args: []string{"s3_config.bucket_access_role_arn"}},
	"aws_datasync_task":                                                {args: []string{"task_report_config.s3_destination.bucket_access_role_arn"}, update: true},
	"aws_datazone_domain":                                              {args: []string{"domain_execution_role", "service_role"}, update: true, required: true},
	"aws_datazone_environment_blueprint_configuration":                 {args: []string{"manage_access_role_arn", "provisioning_role_arn"}, update: true},
	"aws_dax_cluster":                                                  {args: []string{"iam_role_arn"}, required: true},
	"aws_dlm_lifecycle_policy":                                         {args: []string{"execution_role_arn"}, update: true, required: true},
	"aws_dms_endpoint":                                                 {args: []string{"secrets_manager_access_role_arn", "service_access_role", "elasticsearch_settings.service_access_role_arn", "kinesis_settings.service_access_role_arn", "mysql_settings.service_access_role_arn", "oracle_settings.secrets_manager_oracle_asm_access_role_arn", "postgres_settings.service_access_role_arn", "redshift_settings.service_access_role_arn"}, update: true},
	"aws_dms_s3_endpoint":                                              {args: []string{"service_access_role_arn"}, update: true, required: true},
	"aws_ecr_pull_through_cache_rule":                                  {args: []string{"custom_role_arn"}, update: true},
	"aws_ecr_repository_creation_template":                             {args: []string{"custom_role_arn"}, update: true},
	"aws_ecs_capacity_provider":                                        {args: []string{"managed_instances_provider.infrastructure_role_arn"}, profiles: []string{"managed_instances_provider.instance_launch_template.ec2_instance_profile_arn"}, update: true},
	"aws_ecs_daemon_task_definition":                                   {args: []string{"execution_role_arn", "task_role_arn"}, update: true},
	"aws_ecs_express_gateway_service":                                  {args: []string{"execution_role_arn", "infrastructure_role_arn", "task_role_arn"}, update: true, required: true},
	"aws_ecs_service":                                                  {args: []string{"iam_role", "deployment_configuration.lifecycle_hook.role_arn", "load_balancer.advanced_configuration.role_arn", "service_connect_configuration.service.tls.role_arn", "volume_configuration.managed_ebs_volume.role_arn", "vpc_lattice_configurations.role_arn"}, update: true},
	"aws_ecs_task_definition":                                          {args: []string{"execution_role_arn", "task_role_arn"}, update: true},
	"aws_eks_addon":                                                    {args: []string{"service_account_role_arn", "pod_identity_association.role_arn"}, update: true},
	"aws_eks_capability":                                               {args: []string{"role_arn"}, update: true, required: true},
	"aws_eks_cluster":                                                  {args: []string{"role_arn", "compute_config.node_role_arn"}, update: true, required: true},
	"aws_eks_fargate_profile":                                          {args: []string{"pod_execution_role_arn"}, required: true},
	"aws_eks_node_group":                                               {args: []string{"node_role_arn"}, required: true},
	"aws_eks_pod_identity_association":                                 {args: []string{"role_arn", "target_role_arn"}, update: true, required: true},
	"aws_elasticsearch_domain":                                         {args: []string{"cognito_options.role_arn"}, update: true},
	"aws_emr_cluster":                                                  {args: []string{"autoscaling_role", "service_role"}, profiles: []string{"ec2_attributes.instance_profile"}, required: true},
	"aws_emr_studio":                                                   {args: []string{"service_role", "user_role"}, update: true, required: true},
	"aws_finspace_kx_cluster":                                          {args: []string{"execution_role"}},
	"aws_finspace_kx_user":                                             {args: []string{"iam_role"}, required: true},
	"aws_fis_experiment_template":                                      {args: []string{"role_arn"}, update: true, required: true},
	"aws_flow_log":                                                     {args: []string{"deliver_cross_account_role", "iam_role_arn"}},
	"aws_gamelift_build":                                               {args: []string{"storage_location.role_arn"}},
	"aws_gamelift_fleet":                                               {args: []string{"instance_role_arn"}},
	"aws_gamelift_game_server_group":                                   {args: []string{"role_arn"}, update: true, required: true},
	"aws_gamelift_script":                                              {args: []string{"storage_location.role_arn"}, update: true},
	"aws_glue_catalog":                                                 {args: []string{"catalog_properties.data_lake_access_properties.data_transfer_role", "catalog_properties.iceberg_optimization_properties.role_arn"}, update: true},
	"aws_glue_catalog_table_optimizer":                                 {args: []string{"configuration.role_arn"}, update: true},
	"aws_glue_crawler":                                                 {args: []string{"role"}, update: true, required: true},
	"aws_glue_data_catalog_encryption_settings":                        {args: []string{"data_catalog_encryption_settings.encryption_at_rest.catalog_encryption_service_role"}, update: true},
	"aws_glue_dev_endpoint":                                            {args: []string{"role_arn"}, required: true},
	"aws_glue_job":                                                     {args: []string{"role_arn"}, update: true, required: true},
	"aws_glue_ml_transform":                                            {args: []string{"role_arn"}, update: true, required: true},
	"aws_grafana_workspace":                                            {args: []string{"role_arn"}, update: true},
	"aws_guardduty_malware_protection_plan":                            {args: []string{"role"}, update: true, required: true},
	"aws_iam_instance_profile":                                         {args: []string{"role"}},
	"aws_imagebuilder_distribution_configuration":                      {args: []string{"distribution.s3_export_configuration.role_name"}, update: true},
	"aws_imagebuilder_image":                                           {args: []string{"execution_role"}},
	"aws_imagebuilder_image_pipeline":                                  {args: []string{"execution_role"}, update: true},
	"aws_imagebuilder_lifecycle_policy":                                {args: []string{"execution_role"}, update: true, required: true},
	"aws_iot_ca_certificate":                                           {args: []string{"registration_config.role_arn"}, update: true},
	"aws_iot_logging_options":                                          {args: []string{"role_arn"}, update: true, required: true},
	"aws_iot_provisioning_template":                                    {args: []string{"provisioning_role_arn"}, update: true, required: true},
	"aws_iot_role_alias":                                               {args: []string{"role_arn"}, update: true, required: true},
	"aws_iot_topic_rule":                                               {args: []string{"cloudwatch_alarm.role_arn", "cloudwatch_logs.role_arn", "cloudwatch_metric.role_arn", "dynamodb.role_arn", "dynamodbv2.role_arn", "elasticsearch.role_arn", "error_action.cloudwatch_alarm.role_arn", "error_action.cloudwatch_logs.role_arn", "error_action.cloudwatch_metric.role_arn", "error_action.dynamodb.role_arn", "error_action.dynamodbv2.role_arn", "error_action.elasticsearch.role_arn", "error_action.firehose.role_arn", "error_action.iot_analytics.role_arn", "error_action.iot_events.role_arn", "error_action.kinesis.role_arn", "error_action.republish.role_arn", "error_action.s3.role_arn", "error_action.sns.role_arn", "error_action.sqs.role_arn", "error_action.step_functions.role_arn", "error_action.timestream.role_arn", "firehose.role_arn", "iot_analytics.role_arn", "iot_events.role_arn", "kinesis.role_arn", "republish.role_arn", "s3.role_arn", "sns.role_arn", "sqs.role_arn", "step_functions.role_arn", "timestream.role_arn"}, update: true},
	"aws_iot_topic_rule_destination":                                   {args: []string{"vpc_configuration.role_arn"}},
	"aws_kendra_data_source":                                           {args: []string{"role_arn", "custom_document_enrichment_configuration.role_arn"}, update: true},
	"aws_kendra_experience":                                            {args: []string{"role_arn"}, update: true, required: true},
	"aws_kendra_faq":                                                   {args: []string{"role_arn"}, required: true},
	"aws_kendra_index":                                                 {args: []string{"role_arn"}, update: true, required: true},
	"aws_kendra_query_suggestions_block_list":                          {args: []string{"role_arn"}, update: true, required: true},
	"aws_kendra_thesaurus":                                             {args: []string{"role_arn"}, update: true, required: true},
	"aws_kinesis_analytics_application":                                {args: []string{"cloudwatch_logging_options.role_arn", "inputs.kinesis_firehose.role_arn", "inputs.kinesis_stream.role_arn", "inputs.processing_configuration.lambda.role_arn", "outputs.kinesis_firehose.role_arn", "outputs.kinesis_stream.role_arn", "outputs.lambda.role_arn", "reference_data_sources.s3.role_arn"}, update: true},
	"aws_kinesis_firehose_delivery_stream":                             {args: []string{"elasticsearch_configuration.role_arn", "elasticsearch_configuration.s3_configuration.role_arn", "elasticsearch_configuration.vpc_config.role_arn", "extended_s3_configuration.role_arn", "extended_s3_configuration.data_format_conversion_configuration.schema_configuration.role_arn", "extended_s3_configuration.s3_backup_configuration.role_arn", "http_endpoint_configuration.role_arn", "http_endpoint_configuration.s3_configuration.role_arn", "http_endpoint_configuration.secrets_manager_configuration.role_arn", "iceberg_configuration.role_arn", "iceberg_configuration.s3_configuration.role_arn", "kinesis_source_configuration.role_arn", "msk_source_configuration.authentication_configuration.role_arn", "opensearch_configuration.role_arn", "opensearch_configuration.s3_configuration.role_arn", "opensearch_configuration.vpc_config.role_arn", "opensearchserverless_configuration.role_arn", "opensearchserverless_configuration.s3_configuration.role_arn", "opensearchserverless_configuration.vpc_config.role_arn", "redshift_configuration.role_arn", "redshift_configuration.s3_backup_configuration.role_arn", "redshift_configuration.s3_configuration.role_arn", "redshift_configuration.secrets_manager_configuration.role_arn", "snowflake_configuration.role_arn", "snowflake_configuration.s3_configuration.role_arn", "snowflake_configuration.secrets_manager_configuration.role_arn", "splunk_configuration.s3_configuration.role_arn", "splunk_configuration.secrets_manager_configuration.role_arn"}, update: true},
	"aws_kinesisanalyticsv2_application":                               {args: []string{"service_execution_role"}, update: true, required: true},
	"aws_lambda_capacity_provider":                                     {args: []string{"permissions_config.capacity_provider_operator_role_arn"}},
	"aws_lambda_function":                                              {args: []string{"role"}, update: true, required: true},
	"aws_lambdacore_network_connector":                                 {args: []string{"operator_role"}, update: true, required: true},
	"aws_lambdamicrovms_image":                                         {args: []string{"build_role_arn"}, update: true, required: true},
	"aws_lambdamicrovms_microvm":                                       {args: []string{"execution_role_arn"}},
	"aws_lexv2models_bot":                                              {args: []string{"role_arn"}, update: true, required: true},
	"aws_m2_application":                                               {args: []string{"role_arn"}},
	"aws_mailmanager_rule_set":                                         {args: []string{"rule.action.bounce.role_arn", "rule.action.deliver_to_mailbox.role_arn", "rule.action.deliver_to_q_business.role_arn", "rule.action.invoke_lambda.role_arn", "rule.action.publish_to_sns.role_arn", "rule.action.send.role_arn", "rule.action.write_to_s3.role_arn"}, update: true},
	"aws_medialive_channel":                                            {args: []string{"role_arn"}, update: true},
	"aws_medialive_input":                                              {args: []string{"role_arn"}, update: true},
	"aws_msk_replicator":                                               {args: []string{"service_execution_role_arn"}, required: true},
	"aws_mskconnect_connector":                                         {args: []string{"service_execution_role_arn"}, required: true},
	"aws_mwaa_environment":                                             {args: []string{"execution_role_arn"}, update: true, required: true},
	"aws_observabilityadmin_s3_table_integration":                      {args: []string{"role_arn"}, required: true},
	"aws_odb_iam_role_association":                                     {args: []string{"iam_role_arn"}, required: true},
	"aws_opensearch_application":                                       {args: []string{"iam_identity_center_options.iam_role_for_identity_center_application_arn"}},
	"aws_opensearch_domain":                                            {args: []string{"cognito_options.role_arn"}, update: true},
	"aws_osis_pipeline":                                                {args: []string{"pipeline_role_arn"}, update: true},
	"aws_pinpoint_email_channel":                                       {args: []string{"orchestration_sending_role_arn", "role_arn"}, update: true},
	"aws_pinpoint_event_stream":                                        {args: []string{"role_arn"}, update: true, required: true},
	"aws_pinpointsmsvoicev2_event_destination":                         {args: []string{"cloudwatch_logs_destination.iam_role_arn", "kinesis_firehose_destination.iam_role_arn"}, update: true},
	"aws_pinpointsmsvoicev2_phone_number":                              {args: []string{"two_way_channel_role"}, update: true},
	"aws_pinpointsmsvoicev2_pool":                                      {args: []string{"two_way_channel_role"}, update: true},
	"aws_pipes_pipe":                                                   {args: []string{"role_arn", "target_parameters.ecs_task_parameters.overrides.execution_role_arn", "target_parameters.ecs_task_parameters.overrides.task_role_arn"}, update: true, required: true},
	"aws_prometheus_scraper":                                           {args: []string{"role_configuration.source_role_arn"}, update: true},
	"aws_qbusiness_application":                                        {args: []string{"iam_service_role_arn"}, update: true, required: true},
	"aws_qldb_stream":                                                  {args: []string{"role_arn"}, required: true},
	"aws_quicksight_data_source":                                       {args: []string{"parameters.athena.role_arn", "parameters.s3.role_arn"}, update: true},
	"aws_quicksight_vpc_connection":                                    {args: []string{"role_arn"}, update: true, required: true},
	"aws_redshift_cluster":                                             {args: []string{"default_iam_role_arn", "iam_roles"}, prior: true},
	"aws_redshift_cluster_iam_roles":                                   {args: []string{"default_iam_role_arn", "iam_role_arns"}, update: true, remove: true, prior: true},
	"aws_redshift_scheduled_action":                                    {args: []string{"iam_role"}, update: true, required: true},
	"aws_redshiftserverless_namespace":                                 {args: []string{"default_iam_role_arn", "iam_roles"}, update: true},
	"aws_rekognition_stream_processor":                                 {args: []string{"role_arn"}, required: true},
	"aws_resiliencehubv2_service":                                      {args: []string{"permission_model.invoker_role_name"}, update: true},
	"aws_rolesanywhere_profile":                                        {args: []string{"role_arns"}, update: true},
	"aws_rum_metrics_destination":                                      {args: []string{"iam_role_arn"}, update: true},
	"aws_s3_bucket":                                                    {args: []string{"replication_configuration.role"}},
	"aws_s3_bucket_replication_configuration":                          {args: []string{"role"}, update: true, required: true},
	"aws_s3control_access_grants_location":                             {args: []string{"iam_role_arn"}, required: true},
	"aws_s3files_file_system":                                          {args: []string{"role_arn"}, required: true},
	"aws_s3tables_table_bucket_replication":                            {args: []string{"role"}, update: true, required: true},
	"aws_s3tables_table_replication":                                   {args: []string{"role"}, update: true, required: true},
	"aws_sagemaker_algorithm":                                          {args: []string{"validation_specification.validation_role"}},
	"aws_sagemaker_data_quality_job_definition":                        {args: []string{"role_arn"}, required: true},
	"aws_sagemaker_domain":                                             {args: []string{"default_space_settings.execution_role", "default_space_settings.jupyter_lab_app_settings.emr_settings.execution_role_arns", "default_user_settings.execution_role", "default_user_settings.canvas_app_settings.emr_serverless_settings.execution_role_arn", "default_user_settings.canvas_app_settings.generative_ai_settings.amazon_bedrock_role_arn", "default_user_settings.canvas_app_settings.time_series_forecasting_settings.amazon_forecast_role_arn", "default_user_settings.jupyter_lab_app_settings.emr_settings.execution_role_arns", "domain_settings.r_studio_server_pro_domain_settings.domain_execution_role_arn"}, update: true},
	"aws_sagemaker_endpoint_configuration":                             {args: []string{"execution_role_arn"}},
	"aws_sagemaker_feature_group":                                      {args: []string{"role_arn"}, required: true},
	"aws_sagemaker_flow_definition":                                    {args: []string{"role_arn"}, required: true},
	"aws_sagemaker_hyper_parameter_tuning_job":                         {args: []string{"training_job_definition.role_arn", "training_job_definitions.role_arn"}},
	"aws_sagemaker_image":                                              {args: []string{"role_arn"}, update: true, required: true},
	"aws_sagemaker_labeling_job":                                       {args: []string{"role_arn"}, required: true},
	"aws_sagemaker_mlflow_app":                                         {args: []string{"role_arn"}, required: true},
	"aws_sagemaker_mlflow_tracking_server":                             {args: []string{"role_arn"}, required: true},
	"aws_sagemaker_model":                                              {args: []string{"execution_role_arn"}, required: true},
	"aws_sagemaker_monitoring_schedule":                                {args: []string{"monitoring_schedule_config.monitoring_job_definition.role_arn"}, update: true},
	"aws_sagemaker_notebook_instance":                                  {args: []string{"role_arn"}, update: true, required: true},
	"aws_sagemaker_pipeline":                                           {args: []string{"role_arn"}, update: true},
	"aws_sagemaker_training_job":                                       {args: []string{"role_arn"}, required: true},
	"aws_sagemaker_user_profile":                                       {args: []string{"user_settings.execution_role", "user_settings.canvas_app_settings.emr_serverless_settings.execution_role_arn", "user_settings.canvas_app_settings.generative_ai_settings.amazon_bedrock_role_arn", "user_settings.canvas_app_settings.time_series_forecasting_settings.amazon_forecast_role_arn", "user_settings.jupyter_lab_app_settings.emr_settings.execution_role_arns"}, update: true},
	"aws_scheduler_schedule":                                           {args: []string{"target.role_arn"}, update: true},
	"aws_secretsmanager_secret_rotation":                               {args: []string{"external_secret_rotation_role_arn"}, update: true},
	"aws_securitylake_custom_log_source":                               {args: []string{"configuration.crawler_configuration.role_arn"}},
	"aws_securitylake_data_lake":                                       {args: []string{"meta_store_manager_role_arn", "configuration.replication_configuration.role_arn"}, update: true, required: true},
	"aws_securitylake_subscriber_notification":                         {args: []string{"configuration.https_notification_configuration.target_role_arn"}, update: true},
	"aws_servicecatalog_service_action":                                {args: []string{"definition.assume_role"}, update: true},
	"aws_ses_event_destination":                                        {args: []string{"kinesis_destination.role_arn"}},
	"aws_ses_receipt_rule":                                             {args: []string{"s3_action.iam_role_arn"}, update: true},
	"aws_sesv2_configuration_set_event_destination":                    {args: []string{"event_destination.kinesis_firehose_destination.iam_role_arn"}, update: true},
	"aws_sfn_state_machine":                                            {args: []string{"role_arn"}, update: true, required: true},
	"aws_shield_drt_access_role_arn_association":                       {args: []string{"role_arn"}, update: true, required: true},
	"aws_sns_platform_application":                                     {args: []string{"failure_feedback_role_arn", "success_feedback_role_arn"}, update: true},
	"aws_sns_sms_preferences":                                          {args: []string{"delivery_status_iam_role_arn"}, update: true},
	"aws_sns_topic":                                                    {args: []string{"application_failure_feedback_role_arn", "application_success_feedback_role_arn", "firehose_failure_feedback_role_arn", "firehose_success_feedback_role_arn", "http_failure_feedback_role_arn", "http_success_feedback_role_arn", "lambda_failure_feedback_role_arn", "lambda_success_feedback_role_arn", "sqs_failure_feedback_role_arn", "sqs_success_feedback_role_arn"}, update: true},
	"aws_sns_topic_subscription":                                       {args: []string{"subscription_role_arn"}, update: true},
	"aws_spot_fleet_request":                                           {args: []string{"iam_fleet_role"}, profiles: []string{"launch_specification.iam_instance_profile", "launch_specification.iam_instance_profile_arn"}, templates: []string{"launch_template_config.launch_template_specification.id", "launch_template_config.launch_template_specification.name"}, required: true},
	"aws_ssm_activation":                                               {args: []string{"iam_role"}, required: true},
	"aws_ssm_maintenance_window_task":                                  {args: []string{"service_role_arn", "task_invocation_parameters.run_command_parameters.service_role_arn"}, update: true},
	"aws_ssmincidents_response_plan":                                   {args: []string{"action.ssm_automation.role_arn"}, update: true},
	"aws_ssmquicksetup_configuration_manager":                          {args: []string{"configuration_definition.local_deployment_administration_role_arn", "configuration_definition.local_deployment_execution_role_name"}, update: true},
	"aws_storagegateway_nfs_file_share":                                {args: []string{"role_arn"}, required: true},
	"aws_storagegateway_smb_file_share":                                {args: []string{"role_arn"}, required: true},
	"aws_synthetics_canary":                                            {args: []string{"execution_role_arn"}, update: true, required: true},
	"aws_timestreamquery_scheduled_query":                              {args: []string{"execution_role_arn"}, required: true},
	"aws_transcribe_language_model":                                    {args: []string{"input_data_config.data_access_role_arn"}},
	"aws_transfer_access":                                              {args: []string{"role"}, update: true},
	"aws_transfer_agreement":                                           {args: []string{"access_role"}, update: true, required: true},
	"aws_transfer_connector":                                           {args: []string{"access_role", "logging_role"}, update: true, required: true},
	"aws_transfer_server":                                              {args: []string{"invocation_role", "logging_role", "workflow_details.on_partial_upload.execution_role", "workflow_details.on_upload.execution_role"}, update: true},
	"aws_transfer_user":                                                {args: []string{"role"}, update: true, required: true},
	"aws_transfer_web_app":                                             {args: []string{"identity_provider_details.identity_center_config.role"}, update: true},
}

// cfnRoleArguments is roleArguments in CloudFormation's spelling, by its type.
// "*" is any key.
var cfnRoleArguments = map[string]passedRoles{
	"AWS::EC2::Instance":                               {profiles: []string{"IamInstanceProfile"}, templates: []string{"LaunchTemplate.LaunchTemplateId", "LaunchTemplate.LaunchTemplateName"}},
	"AWS::AutoScaling::LaunchConfiguration":            {profiles: []string{"IamInstanceProfile"}},
	"AWS::EC2::LaunchTemplate":                         {profiles: []string{"LaunchTemplateData.IamInstanceProfile"}},
	"AWS::EC2::EC2Fleet":                               {profiles: []string{"LaunchTemplateConfigs.Overrides.IamInstanceProfile"}, templates: []string{"LaunchTemplateConfigs.LaunchTemplateSpecification.LaunchTemplateId", "LaunchTemplateConfigs.LaunchTemplateSpecification.LaunchTemplateName"}},
	"AWS::ImageBuilder::InfrastructureConfiguration":   {profiles: []string{"InstanceProfileName"}},
	"AWS::Batch::JobDefinition":                        {args: []string{"ContainerProperties.ExecutionRoleArn", "ContainerProperties.JobRoleArn", "EcsProperties.TaskProperties.ExecutionRoleArn", "EcsProperties.TaskProperties.TaskRoleArn", "NodeProperties.NodeRangeProperties.Container.ExecutionRoleArn", "NodeProperties.NodeRangeProperties.Container.JobRoleArn", "NodeProperties.NodeRangeProperties.EcsProperties.TaskProperties.ExecutionRoleArn", "NodeProperties.NodeRangeProperties.EcsProperties.TaskProperties.TaskRoleArn"}},
	"AWS::RDS::DBInstance":                             {args: []string{"AssociatedRoles.RoleArn", "DomainIAMRoleName", "MonitoringRoleArn"}, profiles: []string{"CustomIAMInstanceProfile"}},
	"AWS::RDS::DBCluster":                              {args: []string{"AssociatedRoles.RoleArn", "DomainIAMRoleName", "MonitoringRoleArn"}},
	"AWS::Neptune::DBCluster":                          {args: []string{"AssociatedRoles.RoleArn"}},
	"AWS::RDS::DBProxy":                                {args: []string{"RoleArn"}},
	"AWS::RDS::OptionGroup":                            {args: []string{"OptionConfigurations.OptionSettings=IAM_ROLE_ARN.Value"}},
	"AWS::ApiGateway::Authorizer":                      {args: []string{"AuthorizerCredentials"}},
	"AWS::ApiGateway::Method":                          {args: []string{"Integration.Credentials"}},
	"AWS::ApiGatewayV2::Api":                           {args: []string{"CredentialsArn"}},
	"AWS::ApiGatewayV2::Authorizer":                    {args: []string{"AuthorizerCredentialsArn"}},
	"AWS::ApiGatewayV2::Integration":                   {args: []string{"CredentialsArn"}},
	"AWS::Cognito::UserPool":                           {args: []string{"SmsConfiguration.EumsSms.CallerArn", "SmsConfiguration.SnsCallerArn"}},
	"AWS::APS::Scraper":                                {args: []string{"RoleConfiguration.SourceRoleArn"}},
	"AWS::ARCRegionSwitch::Plan":                       {args: []string{"ExecutionRole"}},
	"AWS::Amplify::App":                                {args: []string{"ComputeRoleArn", "IAMServiceRole"}},
	"AWS::ApiGateway::Account":                         {args: []string{"CloudWatchRoleArn"}},
	"AWS::AppConfig::ConfigurationProfile":             {args: []string{"RetrievalRoleArn"}},
	"AWS::AppConfig::Environment":                      {args: []string{"Monitors.AlarmRoleArn"}},
	"AWS::AppConfig::Extension":                        {args: []string{"Actions.*.RoleArn"}},
	"AWS::AppFlow::ConnectorProfile":                   {args: []string{"ConnectorProfileConfig.ConnectorProfileProperties.Redshift.DataApiRoleArn", "ConnectorProfileConfig.ConnectorProfileProperties.Redshift.RoleArn"}},
	"AWS::AppFlow::Flow":                               {args: []string{"MetadataCatalogConfig.GlueDataCatalog.RoleArn"}},
	"AWS::AppRunner::Service":                          {args: []string{"InstanceConfiguration.InstanceRoleArn", "SourceConfiguration.AuthenticationConfiguration.AccessRoleArn"}},
	"AWS::AppStream::Fleet":                            {args: []string{"IamRoleArn"}},
	"AWS::AppStream::ImageBuilder":                     {args: []string{"IamRoleArn"}},
	"AWS::AppSync::Api":                                {args: []string{"EventConfig.LogConfig.CloudWatchLogsRoleArn"}},
	"AWS::AppSync::DataSource":                         {args: []string{"ServiceRoleArn"}},
	"AWS::AppSync::GraphQLApi":                         {args: []string{"LogConfig.CloudWatchLogsRoleArn", "MergedApiExecutionRoleArn"}},
	"AWS::ApplicationAutoScaling::ScalableTarget":      {args: []string{"RoleARN"}},
	"AWS::Athena::WorkGroup":                           {args: []string{"WorkGroupConfiguration.ExecutionRole", "WorkGroupConfigurationUpdates.ExecutionRole"}},
	"AWS::AutoScaling::AutoScalingGroup":               {args: []string{"LifecycleHookSpecificationList.RoleARN", "ServiceLinkedRoleARN"}, templates: []string{"LaunchTemplate.LaunchTemplateId", "LaunchTemplate.LaunchTemplateName", "MixedInstancesPolicy.LaunchTemplate.LaunchTemplateSpecification.LaunchTemplateId", "MixedInstancesPolicy.LaunchTemplate.LaunchTemplateSpecification.LaunchTemplateName", "MixedInstancesPolicy.LaunchTemplate.Overrides.LaunchTemplateSpecification.LaunchTemplateId", "MixedInstancesPolicy.LaunchTemplate.Overrides.LaunchTemplateSpecification.LaunchTemplateName"}},
	"AWS::AutoScaling::LifecycleHook":                  {args: []string{"RoleARN"}},
	"AWS::Backup::BackupPlan":                          {args: []string{"BackupPlan.ScanSettings.ScannerRoleArn"}},
	"AWS::Backup::BackupSelection":                     {args: []string{"BackupSelection.IamRoleArn"}},
	"AWS::Backup::RestoreTestingSelection":             {args: []string{"IamRoleArn"}},
	"AWS::Batch::ComputeEnvironment":                   {args: []string{"ComputeResources.ManagedInstancesProvider.InfrastructureRoleArn", "ComputeResources.SpotIamFleetRole", "ServiceRole"}, profiles: []string{"ComputeResources.InstanceRole", "ComputeResources.ManagedInstancesProvider.InstanceLaunchTemplate.Ec2InstanceProfileArn"}},
	"AWS::Bedrock::Agent":                              {args: []string{"AgentResourceRoleArn"}},
	"AWS::Bedrock::Flow":                               {args: []string{"ExecutionRoleArn"}},
	"AWS::Bedrock::KnowledgeBase":                      {args: []string{"RoleArn"}},
	"AWS::Budgets::BudgetsAction":                      {args: []string{"ExecutionRoleArn"}},
	"AWS::Chatbot::MicrosoftTeamsChannelConfiguration": {args: []string{"IamRoleArn"}},
	"AWS::Chatbot::SlackChannelConfiguration":          {args: []string{"IamRoleArn"}},
	"AWS::CleanRooms::Membership":                      {args: []string{"DefaultJobResultConfiguration.RoleArn", "DefaultResultConfiguration.RoleArn"}},
	"AWS::CloudFormation::Stack":                       {args: []string{"RoleARN"}},
	"AWS::CloudFormation::StackSet":                    {args: []string{"AdministrationRoleARN"}},
	"AWS::CloudFront::RealtimeLogConfig":               {args: []string{"EndPoints.KinesisStreamConfig.RoleArn"}},
	"AWS::CloudTrail::Trail":                           {args: []string{"CloudWatchLogsRoleArn"}},
	"AWS::CloudWatch::MetricStream":                    {args: []string{"RoleArn"}},
	"AWS::CodeBuild::Fleet":                            {args: []string{"FleetServiceRole"}},
	"AWS::CodeBuild::Project":                          {args: []string{"BuildBatchConfig.ServiceRole", "ResourceAccessRole", "ServiceRole"}},
	"AWS::CodeDeploy::DeploymentGroup":                 {args: []string{"ServiceRoleArn"}},
	"AWS::CodePipeline::Pipeline":                      {args: []string{"RoleArn", "Stages.Actions.RoleArn", "Stages.BeforeEntry.Conditions.Rules.RoleArn", "Stages.OnFailure.Conditions.Rules.RoleArn", "Stages.OnSuccess.Conditions.Rules.RoleArn"}},
	"AWS::Cognito::IdentityPoolRoleAttachment":         {args: []string{"RoleMappings.*.RulesConfiguration.Rules.RoleARN", "Roles"}},
	"AWS::Cognito::UserPoolClient":                     {args: []string{"AnalyticsConfiguration.RoleArn"}},
	"AWS::Cognito::UserPoolGroup":                      {args: []string{"RoleArn"}},
	"AWS::Config::ConfigurationAggregator":             {args: []string{"OrganizationAggregationSource.RoleArn"}},
	"AWS::Config::ConfigurationRecorder":               {args: []string{"RoleARN"}},
	"AWS::DAX::Cluster":                                {args: []string{"IAMRoleARN"}},
	"AWS::DLM::LifecyclePolicy":                        {args: []string{"ExecutionRoleArn"}},
	"AWS::DMS::Endpoint":                               {args: []string{"DocDbSettings.SecretsManagerAccessRoleArn", "DynamoDbSettings.ServiceAccessRoleArn", "ElasticsearchSettings.ServiceAccessRoleArn", "GcpMySQLSettings.SecretsManagerAccessRoleArn", "IbmDb2Settings.SecretsManagerAccessRoleArn", "KinesisSettings.ServiceAccessRoleArn", "MicrosoftSqlServerSettings.SecretsManagerAccessRoleArn", "MongoDbSettings.SecretsManagerAccessRoleArn", "MySqlSettings.SecretsManagerAccessRoleArn", "NeptuneSettings.ServiceAccessRoleArn", "OracleSettings.SecretsManagerAccessRoleArn", "OracleSettings.SecretsManagerOracleAsmAccessRoleArn", "PostgreSqlSettings.SecretsManagerAccessRoleArn", "RedshiftSettings.SecretsManagerAccessRoleArn", "RedshiftSettings.ServiceAccessRoleArn", "S3Settings.ServiceAccessRoleArn", "SybaseSettings.SecretsManagerAccessRoleArn"}},
	"AWS::DataSync::LocationEFS":                       {args: []string{"FileSystemAccessRoleArn"}},
	"AWS::DataSync::LocationS3":                        {args: []string{"S3Config.BucketAccessRoleArn"}},
	"AWS::DataSync::Task":                              {args: []string{"ManifestConfig.Source.S3.BucketAccessRoleArn", "TaskReportConfig.Destination.S3.BucketAccessRoleArn"}},
	"AWS::DataZone::Domain":                            {args: []string{"DomainExecutionRole", "ServiceRole"}},
	"AWS::DataZone::EnvironmentBlueprintConfiguration": {args: []string{"ManageAccessRoleArn", "ProvisioningConfigurations.LakeFormationConfiguration.LocationRegistrationRole", "ProvisioningRoleArn"}},
	"AWS::EC2::FlowLog":                                {args: []string{"DeliverCrossAccountRole", "DeliverLogsPermissionArn"}},
	"AWS::EC2::SpotFleet":                              {args: []string{"SpotFleetRequestConfigData.IamFleetRole"}, profiles: []string{"SpotFleetRequestConfigData.LaunchSpecifications.IamInstanceProfile"}, templates: []string{"SpotFleetRequestConfigData.LaunchTemplateConfigs.LaunchTemplateSpecification.LaunchTemplateId", "SpotFleetRequestConfigData.LaunchTemplateConfigs.LaunchTemplateSpecification.LaunchTemplateName"}},
	"AWS::ECR::PullThroughCacheRule":                   {args: []string{"CustomRoleArn"}},
	"AWS::ECR::RepositoryCreationTemplate":             {args: []string{"CustomRoleArn"}},
	"AWS::ECS::CapacityProvider":                       {args: []string{"ManagedInstancesProvider.InfrastructureRoleArn"}, profiles: []string{"ManagedInstancesProvider.InstanceLaunchTemplate.Ec2InstanceProfileArn"}},
	"AWS::ECS::DaemonTaskDefinition":                   {args: []string{"ExecutionRoleArn", "TaskRoleArn"}},
	"AWS::ECS::ExpressGatewayService":                  {args: []string{"ExecutionRoleArn", "InfrastructureRoleArn", "TaskRoleArn"}},
	"AWS::ECS::Service":                                {args: []string{"DeploymentConfiguration.LifecycleHooks.RoleArn", "LoadBalancers.AdvancedConfiguration.RoleArn", "Role", "ServiceConnectConfiguration.Services.Tls.RoleArn", "VolumeConfigurations.ManagedEBSVolume.RoleArn", "VpcLatticeConfigurations.RoleArn"}},
	"AWS::ECS::TaskDefinition":                         {args: []string{"ExecutionRoleArn", "TaskRoleArn"}},
	"AWS::EKS::Addon":                                  {args: []string{"PodIdentityAssociations.RoleArn", "ServiceAccountRoleArn"}},
	"AWS::EKS::Capability":                             {args: []string{"RoleArn"}},
	"AWS::EKS::Cluster":                                {args: []string{"ComputeConfig.NodeRoleArn", "RoleArn"}},
	"AWS::EKS::FargateProfile":                         {args: []string{"PodExecutionRoleArn"}},
	"AWS::EKS::Nodegroup":                              {args: []string{"NodeRole"}},
	"AWS::EKS::PodIdentityAssociation":                 {args: []string{"RoleArn", "TargetRoleArn"}},
	"AWS::EMR::Cluster":                                {args: []string{"AutoScalingRole", "ServiceRole"}, profiles: []string{"JobFlowRole"}},
	"AWS::EMR::Studio":                                 {args: []string{"ServiceRole", "UserRole"}},
	"AWS::Elasticsearch::Domain":                       {args: []string{"CognitoOptions.RoleArn"}},
	"AWS::Events::Endpoint":                            {args: []string{"RoleArn"}},
	"AWS::Events::Rule":                                {args: []string{"RoleArn", "Targets.RoleArn"}},
	"AWS::FIS::ExperimentTemplate":                     {args: []string{"RoleArn"}},
	"AWS::GameLift::Build":                             {args: []string{"StorageLocation.RoleArn"}},
	"AWS::GameLift::Fleet":                             {args: []string{"InstanceRoleARN"}},
	"AWS::GameLift::GameServerGroup":                   {args: []string{"RoleArn"}},
	"AWS::GameLift::Script":                            {args: []string{"StorageLocation.RoleArn"}},
	"AWS::Glue::Catalog":                               {args: []string{"CatalogProperties.DataLakeAccessProperties.DataTransferRole", "FederatedCatalog.SyncConfiguration.RoleArn"}},
	"AWS::Glue::Crawler":                               {args: []string{"Role"}},
	"AWS::Glue::DataCatalogEncryptionSettings":         {args: []string{"DataCatalogEncryptionSettings.EncryptionAtRest.CatalogEncryptionServiceRole"}},
	"AWS::Glue::DevEndpoint":                           {args: []string{"RoleArn"}},
	"AWS::Glue::Job":                                   {args: []string{"Role"}},
	"AWS::Glue::MLTransform":                           {args: []string{"Role"}},
	"AWS::Grafana::Workspace":                          {args: []string{"RoleArn"}},
	"AWS::GuardDuty::MalwareProtectionPlan":            {args: []string{"Role"}},
	"AWS::IAM::InstanceProfile":                        {args: []string{"Roles"}},
	"AWS::ImageBuilder::Image":                         {args: []string{"DeletionSettings.ExecutionRole", "ExecutionRole"}},
	"AWS::ImageBuilder::ImagePipeline":                 {args: []string{"ExecutionRole"}},
	"AWS::ImageBuilder::LifecyclePolicy":               {args: []string{"ExecutionRole"}},
	"AWS::IoT::CACertificate":                          {args: []string{"RegistrationConfig.RoleArn"}},
	"AWS::IoT::Logging":                                {args: []string{"RoleArn"}},
	"AWS::IoT::ProvisioningTemplate":                   {args: []string{"ProvisioningRoleArn"}},
	"AWS::IoT::RoleAlias":                              {args: []string{"RoleArn"}},
	"AWS::IoT::TopicRule":                              {args: []string{"TopicRulePayload.Actions.CloudwatchAlarm.RoleArn", "TopicRulePayload.Actions.CloudwatchLogs.RoleArn", "TopicRulePayload.Actions.CloudwatchMetric.RoleArn", "TopicRulePayload.Actions.DynamoDB.RoleArn", "TopicRulePayload.Actions.DynamoDBv2.RoleArn", "TopicRulePayload.Actions.Elasticsearch.RoleArn", "TopicRulePayload.Actions.Firehose.RoleArn", "TopicRulePayload.Actions.Http.Auth.Sigv4.RoleArn", "TopicRulePayload.Actions.InfluxDB.RoleArn", "TopicRulePayload.Actions.IotAnalytics.RoleArn", "TopicRulePayload.Actions.IotEvents.RoleArn", "TopicRulePayload.Actions.IotSiteWise.RoleArn", "TopicRulePayload.Actions.Kinesis.RoleArn", "TopicRulePayload.Actions.Location.RoleArn", "TopicRulePayload.Actions.OpenSearch.RoleArn", "TopicRulePayload.Actions.Republish.RoleArn", "TopicRulePayload.Actions.S3.RoleArn", "TopicRulePayload.Actions.Sns.RoleArn", "TopicRulePayload.Actions.Sqs.RoleArn", "TopicRulePayload.Actions.StepFunctions.RoleArn", "TopicRulePayload.Actions.Timestream.RoleArn", "TopicRulePayload.ErrorAction.CloudwatchAlarm.RoleArn", "TopicRulePayload.ErrorAction.CloudwatchLogs.RoleArn", "TopicRulePayload.ErrorAction.CloudwatchMetric.RoleArn", "TopicRulePayload.ErrorAction.DynamoDB.RoleArn", "TopicRulePayload.ErrorAction.DynamoDBv2.RoleArn", "TopicRulePayload.ErrorAction.Elasticsearch.RoleArn", "TopicRulePayload.ErrorAction.Firehose.RoleArn", "TopicRulePayload.ErrorAction.Http.Auth.Sigv4.RoleArn", "TopicRulePayload.ErrorAction.InfluxDB.RoleArn", "TopicRulePayload.ErrorAction.IotAnalytics.RoleArn", "TopicRulePayload.ErrorAction.IotEvents.RoleArn", "TopicRulePayload.ErrorAction.IotSiteWise.RoleArn", "TopicRulePayload.ErrorAction.Kinesis.RoleArn", "TopicRulePayload.ErrorAction.Location.RoleArn", "TopicRulePayload.ErrorAction.OpenSearch.RoleArn", "TopicRulePayload.ErrorAction.Republish.RoleArn", "TopicRulePayload.ErrorAction.S3.RoleArn", "TopicRulePayload.ErrorAction.Sns.RoleArn", "TopicRulePayload.ErrorAction.Sqs.RoleArn", "TopicRulePayload.ErrorAction.StepFunctions.RoleArn", "TopicRulePayload.ErrorAction.Timestream.RoleArn"}},
	"AWS::IoT::TopicRuleDestination":                   {args: []string{"VpcProperties.RoleArn"}},
	"AWS::KafkaConnect::Connector":                     {args: []string{"ServiceExecutionRoleArn"}},
	"AWS::Kendra::DataSource":                          {args: []string{"CustomDocumentEnrichmentConfiguration.RoleArn", "RoleArn"}},
	"AWS::Kendra::Faq":                                 {args: []string{"RoleArn"}},
	"AWS::Kendra::Index":                               {args: []string{"RoleArn"}},
	"AWS::Kendra::QuerySuggestionsBlockList":           {args: []string{"RoleArn"}},
	"AWS::Kendra::Thesaurus":                           {args: []string{"RoleArn"}},
	"AWS::KinesisAnalyticsV2::Application":             {args: []string{"ServiceExecutionRole"}},
	"AWS::KinesisFirehose::DeliveryStream":             {args: []string{"AmazonOpenSearchServerlessDestinationConfiguration.RoleARN", "AmazonOpenSearchServerlessDestinationConfiguration.S3Configuration.RoleARN", "AmazonOpenSearchServerlessDestinationConfiguration.VpcConfiguration.RoleARN", "AmazonopensearchserviceDestinationConfiguration.RoleARN", "AmazonopensearchserviceDestinationConfiguration.S3Configuration.RoleARN", "AmazonopensearchserviceDestinationConfiguration.VpcConfiguration.RoleARN", "DatabaseSourceConfiguration.DatabaseSourceAuthenticationConfiguration.SecretsManagerConfiguration.RoleARN", "ElasticsearchDestinationConfiguration.RoleARN", "ElasticsearchDestinationConfiguration.S3Configuration.RoleARN", "ElasticsearchDestinationConfiguration.VpcConfiguration.RoleARN", "ExtendedS3DestinationConfiguration.DataFormatConversionConfiguration.SchemaConfiguration.RoleARN", "ExtendedS3DestinationConfiguration.RoleARN", "ExtendedS3DestinationConfiguration.S3BackupConfiguration.RoleARN", "HttpEndpointDestinationConfiguration.RoleARN", "HttpEndpointDestinationConfiguration.S3Configuration.RoleARN", "HttpEndpointDestinationConfiguration.SecretsManagerConfiguration.RoleARN", "IcebergDestinationConfiguration.RoleARN", "IcebergDestinationConfiguration.S3Configuration.RoleARN", "KinesisStreamSourceConfiguration.RoleARN", "MSKSourceConfiguration.AuthenticationConfiguration.RoleARN", "RedshiftDestinationConfiguration.RoleARN", "RedshiftDestinationConfiguration.S3BackupConfiguration.RoleARN", "RedshiftDestinationConfiguration.S3Configuration.RoleARN", "RedshiftDestinationConfiguration.SecretsManagerConfiguration.RoleARN", "S3DestinationConfiguration.RoleARN", "SnowflakeDestinationConfiguration.RoleARN", "SnowflakeDestinationConfiguration.S3Configuration.RoleARN", "SnowflakeDestinationConfiguration.SecretsManagerConfiguration.RoleARN", "SplunkDestinationConfiguration.S3Configuration.RoleARN", "SplunkDestinationConfiguration.SecretsManagerConfiguration.RoleARN"}},
	"AWS::Lambda::CapacityProvider":                    {args: []string{"PermissionsConfig.CapacityProviderOperatorRoleArn"}},
	"AWS::Lambda::Function":                            {args: []string{"Role"}},
	"AWS::Lambda::MicrovmImage":                        {args: []string{"BuildRoleArn"}},
	"AWS::Lambda::NetworkConnector":                    {args: []string{"OperatorRole"}},
	"AWS::Lex::Bot":                                    {args: []string{"RoleArn"}},
	"AWS::Logs::Destination":                           {args: []string{"RoleArn"}},
	"AWS::Logs::SubscriptionFilter":                    {args: []string{"RoleArn"}},
	"AWS::M2::Application":                             {args: []string{"RoleArn"}},
	"AWS::MSK::Replicator":                             {args: []string{"ServiceExecutionRoleArn"}},
	"AWS::MWAA::Environment":                           {args: []string{"ExecutionRoleArn"}},
	"AWS::MediaLive::Channel":                          {args: []string{"RoleArn"}},
	"AWS::MediaLive::Input":                            {args: []string{"RoleArn"}},
	"AWS::OSIS::Pipeline":                              {args: []string{"PipelineRoleArn"}},
	"AWS::ObservabilityAdmin::S3TableIntegration":      {args: []string{"RoleArn"}},
	"AWS::OpenSearchService::Application":              {args: []string{"IamIdentityCenterOptions.IamRoleForIdentityCenterApplicationArn"}},
	"AWS::OpenSearchService::Domain":                   {args: []string{"CognitoOptions.RoleArn"}},
	"AWS::Pinpoint::EmailChannel":                      {args: []string{"OrchestrationSendingRoleArn", "RoleArn"}},
	"AWS::Pinpoint::EventStream":                       {args: []string{"RoleArn"}},
	"AWS::Pipes::Pipe":                                 {args: []string{"RoleArn", "TargetParameters.EcsTaskParameters.Overrides.ExecutionRoleArn", "TargetParameters.EcsTaskParameters.Overrides.TaskRoleArn"}},
	"AWS::QBusiness::Application":                      {args: []string{"RoleArn"}},
	"AWS::QLDB::Stream":                                {args: []string{"RoleArn"}},
	"AWS::QuickSight::DataSource":                      {args: []string{"AlternateDataSourceParameters.AthenaParameters.RoleArn", "AlternateDataSourceParameters.RedshiftParameters.IAMParameters.RoleArn", "AlternateDataSourceParameters.S3Parameters.RoleArn", "Credentials.CredentialPair.AlternateDataSourceParameters.AthenaParameters.RoleArn", "Credentials.CredentialPair.AlternateDataSourceParameters.RedshiftParameters.IAMParameters.RoleArn", "Credentials.CredentialPair.AlternateDataSourceParameters.S3Parameters.RoleArn", "DataSourceParameters.AthenaParameters.RoleArn", "DataSourceParameters.RedshiftParameters.IAMParameters.RoleArn", "DataSourceParameters.S3Parameters.RoleArn"}},
	"AWS::QuickSight::VPCConnection":                   {args: []string{"RoleArn"}},
	"AWS::Redshift::Cluster":                           {args: []string{"IamRoles"}},
	"AWS::Redshift::ScheduledAction":                   {args: []string{"IamRole"}},
	"AWS::RedshiftServerless::Namespace":               {args: []string{"DefaultIamRoleArn", "IamRoles"}},
	"AWS::Rekognition::StreamProcessor":                {args: []string{"RoleArn"}},
	"AWS::RolesAnywhere::Profile":                      {args: []string{"RoleArns"}},
	"AWS::S3::AccessGrantsLocation":                    {args: []string{"IamRoleArn"}},
	"AWS::S3::Bucket":                                  {args: []string{"MetadataConfiguration.AnnotationTableConfiguration.Role", "ReplicationConfiguration.Role"}},
	"AWS::S3Files::FileSystem":                         {args: []string{"RoleArn"}},
	"AWS::SES::MailManagerRuleSet":                     {args: []string{"Rules.Actions.Bounce.RoleArn", "Rules.Actions.DeliverToMailbox.RoleArn", "Rules.Actions.DeliverToQBusiness.RoleArn", "Rules.Actions.InvokeLambda.RoleArn", "Rules.Actions.PublishToSns.RoleArn", "Rules.Actions.Reply.RoleArn", "Rules.Actions.Send.RoleArn", "Rules.Actions.WriteToS3.RoleArn"}},
	"AWS::SES::ReceiptRule":                            {args: []string{"Rule.Actions.ConnectAction.IAMRoleARN", "Rule.Actions.S3Action.IamRoleArn"}},
	"AWS::SMSVOICE::PhoneNumber":                       {args: []string{"TwoWay.ChannelRole"}},
	"AWS::SMSVOICE::Pool":                              {args: []string{"TwoWay.ChannelRole"}},
	"AWS::SNS::Subscription":                           {args: []string{"SubscriptionRoleArn"}},
	"AWS::SNS::Topic":                                  {args: []string{"DeliveryStatusLogging.FailureFeedbackRoleArn", "DeliveryStatusLogging.SuccessFeedbackRoleArn"}},
	"AWS::SSM::MaintenanceWindowTask":                  {args: []string{"ServiceRoleArn", "TaskInvocationParameters.MaintenanceWindowRunCommandParameters.ServiceRoleArn"}},
	"AWS::SSMIncidents::ResponsePlan":                  {args: []string{"Actions.SsmAutomation.RoleArn"}},
	"AWS::SSMQuickSetup::ConfigurationManager":         {args: []string{"ConfigurationDefinitions.LocalDeploymentAdministrationRoleArn", "ConfigurationDefinitions.LocalDeploymentExecutionRoleName"}},
	"AWS::SageMaker::DataQualityJobDefinition":         {args: []string{"RoleArn"}},
	"AWS::SageMaker::Domain":                           {args: []string{"DefaultSpaceSettings.ExecutionRole", "DefaultUserSettings.ExecutionRole", "DomainSettings.RStudioServerProDomainSettings.DomainExecutionRoleArn"}},
	"AWS::SageMaker::EndpointConfig":                   {args: []string{"ExecutionRoleArn"}},
	"AWS::SageMaker::FeatureGroup":                     {args: []string{"RoleArn"}},
	"AWS::SageMaker::Image":                            {args: []string{"ImageRoleArn"}},
	"AWS::SageMaker::MlflowTrackingServer":             {args: []string{"RoleArn"}},
	"AWS::SageMaker::Model":                            {args: []string{"ExecutionRoleArn"}},
	"AWS::SageMaker::MonitoringSchedule":               {args: []string{"MonitoringScheduleConfig.MonitoringJobDefinition.RoleArn"}},
	"AWS::SageMaker::NotebookInstance":                 {args: []string{"RoleArn"}},
	"AWS::SageMaker::Pipeline":                         {args: []string{"RoleArn"}},
	"AWS::SageMaker::UserProfile":                      {args: []string{"UserSettings.ExecutionRole", "UserSettings.JupyterLabAppSettings.EmrSettings.ExecutionRoleArns"}},
	"AWS::Scheduler::Schedule":                         {args: []string{"Target.RoleArn"}},
	"AWS::SecretsManager::RotationSchedule":            {args: []string{"ExternalSecretRotationRoleArn", "HostedRotationLambda.RoleArn"}},
	"AWS::SecurityLake::DataLake":                      {args: []string{"MetaStoreManagerRoleArn", "ReplicationConfiguration.RoleArn"}},
	"AWS::SecurityLake::SubscriberNotification":        {args: []string{"NotificationConfiguration.HttpsNotificationConfiguration.TargetRoleArn"}},
	"AWS::StepFunctions::StateMachine":                 {args: []string{"RoleArn"}},
	"AWS::Synthetics::Canary":                          {args: []string{"ExecutionRoleArn"}},
	"AWS::Timestream::ScheduledQuery":                  {args: []string{"ScheduledQueryExecutionRoleArn"}},
	"AWS::Transfer::Agreement":                         {args: []string{"AccessRole"}},
	"AWS::Transfer::Connector":                         {args: []string{"AccessRole", "LoggingRole"}},
	"AWS::Transfer::Server":                            {args: []string{"IdentityProviderDetails.InvocationRole", "LoggingRole", "WorkflowDetails.OnPartialUpload.ExecutionRole", "WorkflowDetails.OnUpload.ExecutionRole"}},
	"AWS::Transfer::User":                              {args: []string{"Role"}},
	"AWS::Transfer::WebApp":                            {args: []string{"IdentityProviderDetails.Role"}},
}

// These stand in Roles, with UnreadRole, for what isn't a literal: ':' is in
// no role name, and an ARN starts with "arn:".
const (
	// DeclaredRole comes before the name of an aws_iam_role of the same scan.
	DeclaredRole = "declared:"
	// ProfileRole is whatever role an instance profile has, when the scan
	// doesn't have the profile.
	ProfileRole = "profile:"
	// UnreadRole is a role the scan can't read.
	UnreadRole = "?"

	// templateRole and ProfileRole come before a launch template's or an
	// instance profile's name (or DeclaredRole and a name) until
	// linkProfiles finds its role.
	templateRole = "template:"
)

// jsonRoles are the types whose roles are inside a JSON string, which a plan
// doesn't show at all while any of its values is unknown.
var jsonRoles = map[string]bool{"aws_batch_job_definition": true}

// HidesRoles reports whether inst's plan may have a role it doesn't show.
func (inst ResourceInstance) HidesRoles() bool {
	return jsonRoles[inst.Type] && slices.Contains(inst.PassedRoles(), UnreadRole)
}

// launchRole is aws_servicecatalog_service_action's "the launch role".
const launchRole = "LAUNCH_ROLE"

// PassesRoles reports whether t is in roleArguments.
func PassesRoles(t string) bool {
	_, ok := roleArguments[t]
	return ok
}

// PassedRoles returns the roles applying inst hands to AWS, sorted: ARNs,
// names, UnreadRole, ProfileRole, or DeclaredRole and a name.
func (inst ResourceInstance) PassedRoles() []string {
	spec, ok := roleArguments[inst.Type]
	if !ok {
		return nil
	}
	versions := inst.Sources
	if len(versions) == 0 || inst.Planned == nil {
		// With a plan for a deployed instance, the plan has both sides.
		versions = append([]ResourceInstance{inst}, versions...)
	}
	var out []string
	for _, v := range versions {
		if v.Declared == nil || (spec.required && len(v.Roles) == 0 && v.Action != ActionDelete) {
			out = append(out, UnreadRole)
		}
		out = append(out, v.Roles...)
		out = append(out, v.PriorRoles...)
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// passRoleActions returns iam:PassRole when applying inst passes a role.
func passRoleActions(inst ResourceInstance) []string {
	spec, ok := roleArguments[inst.Type]
	if !ok || spec.rules || inst.Action == ActionRead || len(inst.PassedRoles()) == 0 {
		return nil
	}
	creates := inst.Action == ActionCreate || inst.Action == ActionAll
	updates := spec.update && inst.UpdatesInPlace()
	deletes := spec.remove && (inst.Action == ActionDelete || inst.Action == ActionAll)
	if creates || updates || deletes {
		return []string{"iam:PassRole"}
	}
	return nil
}

// passesNone reports whether inst is given no role at all, so whatever
// attributeActions says of the argument, there's nothing to pass: an instance
// from a launch template with no instance profile.
func passesNone(inst ResourceInstance) bool {
	return PassesRoles(inst.Type) && len(inst.PassedRoles()) == 0
}

// unreadValue is a value the scan can't work out.
type unreadValue struct{}

// reference is a value read from another resource of the scan.
type reference struct{ tfType, name string }

// roleFinder collects the roles set at a type's role arguments.
type roleFinder struct {
	// plural also matches Pulumi's names, which put a list in the plural.
	plural bool
	// filledIn marks values AWS may have filled in.
	filledIn bool
	// value reads an object that stands for a value (a CloudFormation
	// intrinsic); ok is false for a plain object.
	value func(obj map[string]interface{}, walk func(interface{})) (ok bool)
	// config is the plan's code for the resource, when it has it.
	config map[string]*tfjson.Expression

	// ref is the type a reference must be to.
	ref string
	out []string
}

// find returns the roles in obj, whose unknown values, when it's a plan's,
// unknown marks. The ones in an instance profile or a launch template still
// need linkProfiles.
func (f roleFinder) find(spec passedRoles, obj, unknown interface{}) []string {
	for _, kind := range []struct {
		paths       []string
		ref, prefix string
	}{
		{spec.args, "aws_iam_role", ""},
		{spec.profiles, "aws_iam_instance_profile", ProfileRole},
		{spec.templates, "aws_launch_template", templateRole},
	} {
		for _, p := range kind.paths {
			path := strings.Split(p, ".")
			g := f
			g.out, g.ref = nil, kind.ref
			g.walk(obj, unknown, path)
			if f.config != nil && len(g.out) > 0 && !configSets(f.config, path) {
				// Nobody wrote it: AWS, or the provider, filled it in.
				g.out = slices.DeleteFunc(g.out, func(r string) bool { return r == UnreadRole || isServiceLinked(r) })
			}
			if slices.Contains(g.out, UnreadRole) {
				if names, ok := configRoles(f.config, path, kind.ref); ok {
					g.out = slices.DeleteFunc(g.out, func(r string) bool { return r == UnreadRole })
					g.out = append(g.out, names...)
				}
			}
			for _, role := range g.out {
				f.out = append(f.out, kind.prefix+role)
			}
		}
	}
	sort.Strings(f.out)
	return slices.Compact(f.out)
}

func (f *roleFinder) add(role string) {
	role = strings.TrimPrefix(role, "/")
	switch {
	case role == "" || role == launchRole:
	case strings.Contains(role, ":user/") || role == "null":
		// API Gateway: the caller's own identity, or none.
	case f.filledIn && isServiceLinked(role):
	default:
		f.out = append(f.out, role)
	}
}

// isServiceLinked reports whether role is one AWS makes for a service, which
// it uses without being passed. EC2 Auto Scaling takes one of the user's
// own, with a suffix, and that one is passed
// (docs.aws.amazon.com/autoscaling/ec2/userguide/autoscaling-service-linked-role.html).
func isServiceLinked(role string) bool {
	return strings.Contains(role, "aws-service-role/") && !strings.Contains(role, "/AWSServiceRoleForAutoScaling_")
}

func (f *roleFinder) walk(v, unknown interface{}, path []string) {
	if unknown == true {
		f.add(UnreadRole)
		return
	}
	switch t := v.(type) {
	case unreadValue:
		f.add(UnreadRole)
	case reference:
		if len(path) == 0 && t.tfType == f.ref {
			f.add(DeclaredRole + t.name)
		} else {
			f.add(UnreadRole)
		}
	case []interface{}:
		marks, _ := unknown.([]interface{})
		for i, e := range t {
			var mark interface{}
			if i < len(marks) {
				mark = marks[i]
			}
			f.walk(e, mark, path)
		}
	case map[string]interface{}:
		if f.value != nil && f.value(t, func(e interface{}) { f.walk(e, nil, path) }) {
			return
		}
		marks, _ := unknown.(map[string]interface{})
		for _, k := range keysOf(t, marks) {
			switch {
			case len(path) == 0:
				f.walk(t[k], marks[k], nil) // a map of roles
			case f.matches(path[0], k):
				if _, setting, ok := strings.Cut(path[0], "="); ok {
					f.walkSetting(t[k], marks[k], setting, path[1:])
				} else {
					f.walk(t[k], marks[k], path[1:])
				}
			}
		}
	case string:
		var decoded interface{}
		if len(path) == 0 {
			f.add(t)
		} else if json.Unmarshal([]byte(t), &decoded) == nil {
			f.walk(decoded, nil, path)
		}
	case nil:
		if marks, ok := unknown.(map[string]interface{}); ok {
			f.walk(map[string]interface{}{}, marks, path)
		} else if marks, ok := unknown.([]interface{}); ok {
			for _, m := range marks {
				f.walk(nil, m, path)
			}
		}
	}
}

// walkSetting walks the settings of a list that may be the one called name.
func (f *roleFinder) walkSetting(v, unknown interface{}, name string, path []string) {
	switch t := v.(type) {
	case []interface{}:
		marks, _ := unknown.([]interface{})
		for i, e := range t {
			var mark interface{}
			if i < len(marks) {
				mark = marks[i]
			}
			f.walkSetting(e, mark, name, path)
		}
		return
	case map[string]interface{}:
		if f.value != nil && f.value(t, func(e interface{}) { f.walkSetting(e, nil, name, path) }) {
			return
		}
		for k, e := range t {
			if s, ok := e.(string); ok && normAttrKey(k) == "name" && s != name {
				return
			}
		}
	}
	f.walk(v, unknown, path)
}

// keysOf returns the keys of both maps, sorted.
func keysOf(a, b map[string]interface{}) []string {
	keys := make([]string, 0, len(a)+len(b))
	for k := range a {
		keys = append(keys, k)
	}
	for k := range b {
		if _, dup := a[k]; !dup {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

func (f *roleFinder) matches(name, key string) bool {
	name, _, _ = strings.Cut(name, "=")
	name, key = normAttrKey(name), normAttrKey(key)
	if name == key || name == "*" {
		return true
	}
	if !f.plural {
		return false
	}
	plural := name + "s"
	switch {
	case strings.HasSuffix(name, "y"):
		plural = strings.TrimSuffix(name, "y") + "ies"
	case strings.HasSuffix(name, "is"): // iot topic rule's kinesis -> kineses
		plural = strings.TrimSuffix(name, "is") + "es"
	}
	return key == plural
}

// configSets reports whether a plan's code sets the argument at path. A
// block that isn't there may be a dynamic one, which a plan leaves out of
// its configuration, so only an argument missing from the resource, or from
// a block that is there, counts as not set.
func configSets(exprs map[string]*tfjson.Expression, path []string) bool {
	name, setting, _ := strings.Cut(path[0], "=")
	e := exprs[name]
	if len(path) == 1 {
		return e != nil
	}
	if e == nil || e.ExpressionData == nil || len(e.NestedBlocks) == 0 {
		return true
	}
	for _, block := range e.NestedBlocks {
		if maybeSetting(block, setting) && configSets(block, path[1:]) {
			return true
		}
	}
	return false
}

// maybeSetting reports whether a block of the plan's code may be the setting
// called name; "" is any block.
func maybeSetting(block map[string]*tfjson.Expression, name string) bool {
	e := block["name"]
	if name == "" || e == nil || e.ExpressionData == nil {
		return true
	}
	s, literal := e.ConstantValue.(string)
	return !literal || s == name
}

// configRoles returns, as DeclaredRole, the resources of type ref the plan's
// code sets the argument at path to. ok is false when the code may use
// anything else.
func configRoles(exprs map[string]*tfjson.Expression, path []string, ref string) (names []string, ok bool) {
	name, setting, _ := strings.Cut(path[0], "=")
	e := exprs[name]
	if e == nil || e.ExpressionData == nil {
		return nil, false
	}
	if len(path) > 1 {
		for _, block := range e.NestedBlocks {
			next, _, _ := strings.Cut(path[1], "=")
			if block[next] == nil || !maybeSetting(block, setting) {
				continue // this one doesn't set it
			}
			more, ok := configRoles(block, path[1:], ref)
			if !ok {
				return nil, false
			}
			names = append(names, more...)
		}
		return names, len(names) > 0
	}
	for _, from := range e.References {
		parts := strings.SplitN(from, ".", 3)
		if parts[0] != ref || len(parts) < 2 {
			return nil, false
		}
		name, _, _ := strings.Cut(parts[1], "[")
		names = append(names, DeclaredRole+name)
	}
	return names, len(names) > 0
}
