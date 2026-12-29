package usagefile

import (
	"os"
	"path/filepath"

	"github.com/rulssss/cloudcosttree/cli/pkg/helptext"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// DefaultTemplate (a helptext.FilePage: "{=}" marks a comment that is the
// same in every language) is the commented, ready-to-edit usage.yaml "usage init"
// writes — mirrors pkg/policy's DefaultTemplate/Init pattern exactly.
const DefaultTemplate = `# CloudCostTree usage file.
#
# Some AWS services are billed purely by request/GB/event, with no fixed
# capacity charge at all — there's nothing in a Terraform declaration that
# says how much traffic they'll actually get, so CloudCostTree's cost tree
# otherwise assumes a modest fixed volume (1,000,000 requests/month, etc.)
# for all of them. This file lets you replace that guess with what you
# actually expect, resource by resource. No entry for a resource (or no
# file at all) means it keeps using the assumed default — this file only
# ever makes an estimate more accurate, never less.
#
# Key each entry by the resource's full Terraform address (the same one
# "terraform state list" or a plan's JSON output uses):
#   aws_lambda_function.api                 (root module)
#   module.orders.aws_sqs_queue.jobs        (inside a module)
#   aws_lambda_function.worker[0]           (count/for_each instance)
# For a CloudFormation or CDK template, use the resource's logical ID (the
# key under "Resources", e.g. ApiF70053CD).
#
# To get entries for your own infrastructure instead of this sample, run:
#   cloudcosttree usage init --for <your infra>
#
# A field set to 0 means no traffic: the usage part costs $0. A field that
# is missing keeps the assumed default.
#
# Only the field matching that resource's actual type is meaningful:
#   lambda_function          -> monthly_invocations (+ avg_duration_ms)
# {=}  sqs / sqs_fifo / sns / sns_fifo / api_gateway -> monthly_requests
# {=}  cloudfront(_distribution) -> monthly_gb
# {=}  kinesis_firehose          -> monthly_gb
#   cloudwatch_log_group      -> monthly_gb (GB ingested)
# {=}  cognito_user_pool         -> monthly_active_users
#   service_discovery_service -> monthly_requests (Cloud Map API calls)
# {=}  cloudfront_function       -> monthly_invocations
#   amplify_app               -> monthly_build_minutes, monthly_stored_gb,
#                                monthly_served_gb, monthly_requests (SSR),
#                                monthly_compute_gb_hours (SSR compute)
#   docdb_cluster / neptune_cluster -> monthly_stored_gb (+ monthly_requests
#                                for I/Os on standard storage)
#   redshiftserverless_namespace -> monthly_stored_gb (managed storage)
# {=}  guardduty / cloudtrail    -> monthly_events
# {=}  securityhub               -> monthly_checks
# {=}  config                    -> monthly_config_items
#   alb / nlb / gwlb          -> avg_lcus (on top of the flat attachment fee)
# {=}  elb (Classic)             -> monthly_data_processed_gb
#   vpc_endpoint (Interface / Resource / GatewayLoadBalancer) ->
#                                monthly_data_processed_gb (on top of the
#                                hourly fee; Gateway endpoints are free)
#   cloudfront(_distribution) -> monthly_origin_shield_requests (only with
#                                origin_shield enabled -- on top of monthly_gb)
#   s3_bucket_replication     -> monthly_replicated_gb (only bills when the
#                                replication rule's RTC is enabled)
#   dynamodb_table (on-demand) -> monthly_dynamo_read_request_units +
#                                monthly_dynamo_write_request_units
#   dynamodb_table            -> monthly_stream_read_request_units (only
#                                with stream_enabled)
#   step_functions (EXPRESS)  -> monthly_requests (executions) +
#                                avg_duration_ms, optional memory_mb (billed in
#                                64 MB chunks; default 64, AWS's minimum)
#   dynamodb_table            -> monthly_stored_gb (table storage, priced by
#                                its table_class: Standard or Standard-IA)
#   dynamodb_table or an IAM policy (its address) -> scan_intended: true
#                                (Roots iam cost review: a DynamoDB Scan you
#                                want stops being flagged)
#   kinesis_stream (ON_DEMAND) -> monthly_gb (GB written) + monthly_read_gb
#                                (GB read with GetRecords), on top of the
#                                stream-hour fee
#   kinesis_stream (PROVISIONED) -> monthly_put_payload_units (one unit per
#                                started 25 KB of each record), on top of
#                                the shard-hours
#   kinesis_stream (retention_period over 24h) -> monthly_retained_gb
#                                (average GB kept past 24 hours; without it,
#                                derived from monthly_gb assuming a steady
#                                write rate) + monthly_long_term_read_gb
#                                (PROVISIONED: GB read from data older than
#                                7 days)
#   kinesis_stream            -> monthly_efo_read_gb (GB read by enhanced
#                                fan-out consumers)
#   msk_cluster (express.* brokers) -> monthly_gb (GB written) +
#                                monthly_stored_gb (GB stored), for the whole
#                                cluster
#   msk_cluster (storage_mode TIERED) -> monthly_tiered_stored_gb (average GB
#                                in the low-cost tier) + monthly_tiered_read_gb
#                                (GB read back from it), for the whole cluster
#   route53_health_check      -> endpoint: non_aws for a check of an endpoint
#                                outside AWS (higher rates); aws otherwise
#   s3_bucket                 -> monthly_stored_gb (priced at S3 Standard)
# {=}  ecr_repository / ecr_public_repository -> monthly_stored_gb
# {=}  efs_file_system           -> monthly_stored_gb
#   opensearch_domain         -> monthly_managed_storage_gb (UltraWarm, cold
#                                and OR1 remote store data, for the domain)
#   msk_serverless_cluster    -> partitions, monthly_gb (data in),
#                                monthly_read_gb (data out),
#                                monthly_stored_gb, on top of the cluster-hour
#
# backup_vault is different from everything above: without an entry here it
# has NO price at all (not even an assumed default) -- AWS's real per-GB
# rate genuinely depends on what kind of resource the vault protects and
# there's no single number to guess. Requires THREE fields together:
#   backup_vault -> monthly_gb (real average stored GB)
#                   backup_resource_type (one of: aurora_dsql, dynamodb,
#                     efs, eks, s3, sap_hana, timestream, vmware (VMware
#                     through the Backup gateway), or, for the backup
#                     appliance (on-premises and self-managed workloads):
#                     vmware_vm, mssql_database, oracledb_database,
#                     nas_filesystem, server_filesystem -- the only
#                     types AWS Backup bills through this per-GB path; e.g.
#                     EBS/RDS are billed through their own native snapshot
#                     pricing instead, not here)
#                   backup_storage_tier (warm, the real AWS default, or cold
#                     -- optional, defaults to warm)
#                 backup appliance fees, each optional, on top of storage:
#                   backup_appliance_nodes (appliance nodes, a fee per
#                     node per month; it's billed per appliance, not per
#                     vault: when several vaults share one appliance,
#                     declare it on one of them only, or it's counted
#                     once per vault)
#                   monthly_snapshots (local snapshots per month, a fixed
#                     fee each)
#                   monthly_log_backup_recovery_point_hours (log-backup
#                     recovery-point-hours per month; mssql_database and
#                     oracledb_database only)
#                   monthly_copy_to_appliance_gb (GB copied from a vault
#                     back to the appliance per month; incremental, only
#                     what differs is transferred; copying to a vault is
#                     free)
#
# After editing this file, run any tree/analyze/diff command with
# --usage <this file> to see it applied.

version: "1.0"
resources:
  aws_lambda_function.api:
    monthly_invocations: 5000000
    avg_duration_ms: 250

  aws_sqs_queue.jobs:
    monthly_requests: 2000000

  aws_cloudfront_distribution.cdn:
    monthly_gb: 500
    monthly_origin_shield_requests: 1000000

  aws_lb.web:
    avg_lcus: 25

  aws_s3_bucket_replication_configuration.repl:
    monthly_replicated_gb: 200

  aws_dynamodb_table.events:
    monthly_stream_read_request_units: 4000000

  aws_backup_vault.main:
    monthly_gb: 500
    backup_resource_type: s3
    backup_storage_tier: warm
`

// Init writes DefaultTemplate to path, refusing to overwrite an existing
// file unless force is true — mirrors pkg/policy.Init exactly, for the
// same reason: "usage init" should never silently clobber a usage file
// someone has already customized.
func Init(path string, force bool) error {
	if !force {
		if _, err := os.Stat(path); err == nil {
			return i18n.Errorf("%s already exists (use --force to overwrite)", path)
		}
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return i18n.Errorf("could not create directory %s: %w", dir, err)
		}
	}
	return os.WriteFile(path, []byte(helptext.File(helptext.FilePage(DefaultTemplate))), 0o644)
}
