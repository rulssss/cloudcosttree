// Package usagefile implements CloudCostTree's "--usage <file>" overlay:
// a local, declarative YAML file (mirroring Infracost's usage-file
// pattern) that lets anyone — Free or Roots, no AWS credentials needed —
// declare the expected monthly traffic for a resource AWS bills purely by
// request/GB/event, with no fixed capacity charge Terraform could declare
// instead (lambda_function, sqs, sns, api_gateway,
// cloudfront(_distribution), guardduty, securityhub, config, cloudtrail,
// kinesis_firehose — see cost.PriceCatalog.UsageBasedMonthly's doc comment
// for the full reasoning). This is deliberately a separate package from
// pkg/usage: that one calls the user's own AWS credentials live
// (--with-usage, Roots-only); this one only ever reads a local file the user
// wrote by hand, and is available on every plan.
//
// A resource address absent from the file — or no file at all — is left
// completely untouched: pkg/cost falls back to its documented
// assumed-volume default exactly as it always has. This package can only
// ever add real numbers on top of that default, never change behavior for
// anyone who doesn't opt in.
package usagefile

import (
	"os"
	"reflect"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// File is the parsed shape of a --usage YAML file.
type File struct {
	Version   string                   `yaml:"version"`
	Resources map[string]ResourceUsage `yaml:"resources"`
	// UnknownFields are the names in the file this package doesn't know
	// ("aws_sqs_queue.jobs: monthly_request"), sorted. They are ignored, so
	// callers say so. Set by Load.
	UnknownFields []string `yaml:"-"`
}

// ResourceUsage is one resource's declared monthly usage. Only the field
// matching the resource's actual Type is meaningful — MonthlyInvocations
// for lambda_function, MonthlyRequests for sqs/sns/api_gateway, MonthlyGB
// for cloudfront(_distribution)/kinesis_firehose, MonthlyEvents for
// guardduty/cloudtrail, MonthlyChecks for securityhub, MonthlyConfigItems
// for config — named per-type in the YAML for readability, since a human
// writing "500 GB" reads more naturally than a bare, unitless number would.
// They all resolve to the same internal model.Resource.MonthlyUsageQuantity
// field (see quantity()) once applied. AvgDurationMs is Lambda-specific
// (model.Resource.LambdaAvgDurationMs) — AWS bills Lambda by memory ×
// duration, not request count alone.
type ResourceUsage struct {
	// ZeroTraffic is set by Load when the entry declares its volume and
	// every volume field it declares is 0: "no traffic", which a plain 0
	// can't say on its own (0 is also what an absent field decodes to).
	ZeroTraffic bool `yaml:"-"`

	MonthlyInvocations float64 `yaml:"monthly_invocations,omitempty"`
	MonthlyRequests    float64 `yaml:"monthly_requests,omitempty"`
	MonthlyGB          float64 `yaml:"monthly_gb,omitempty"`
	MonthlyEvents      float64 `yaml:"monthly_events,omitempty"`
	MonthlyChecks      float64 `yaml:"monthly_checks,omitempty"`
	MonthlyConfigItems float64 `yaml:"monthly_config_items,omitempty"`
	// MonthlyActiveUsers is a Cognito user pool's monthly active users.
	MonthlyActiveUsers float64 `yaml:"monthly_active_users,omitempty"`
	// Amplify Hosting (amplify_app) monthly volumes.
	MonthlyBuildMinutes float64 `yaml:"monthly_build_minutes,omitempty"`
	MonthlyStoredGB     float64 `yaml:"monthly_stored_gb,omitempty"`
	// MonthlyComputeGBHours is an Amplify app's SSR compute in GB-hours.
	MonthlyComputeGBHours float64 `yaml:"monthly_compute_gb_hours,omitempty"`
	// ScanIntended says a DynamoDB Scan this table (or this IAM policy)
	// allows is wanted: the Roots `iam` cost review stops flagging it.
	ScanIntended    bool    `yaml:"scan_intended,omitempty"`
	MonthlyServedGB float64 `yaml:"monthly_served_gb,omitempty"`
	AvgDurationMs   float64 `yaml:"avg_duration_ms,omitempty"`
	// MemoryMB is a Step Functions Express workflow's memory, billed in
	// 64 MB chunks (default: one chunk, AWS's minimum, since every
	// execution uses at least 50 MB).
	MemoryMB float64 `yaml:"memory_mb,omitempty"`
	// MonthlyReadGB is the GB consumers read: a kinesis_stream's GetRecords
	// reads (ON_DEMAND mode; monthly_gb is the GB written) and an
	// msk_serverless_cluster's data out. MonthlyPutPayloadUnits is a
	// PROVISIONED kinesis_stream's PUT payload units (one per started 25 KB
	// of each record). Partitions is an msk_serverless_cluster's partition
	// count.
	MonthlyReadGB          float64 `yaml:"monthly_read_gb,omitempty"`
	MonthlyPutPayloadUnits float64 `yaml:"monthly_put_payload_units,omitempty"`
	Partitions             float64 `yaml:"partitions,omitempty"`
	// Kinesis retention and enhanced fan-out (kinesis_stream):
	// MonthlyRetainedGB is the average GB kept past 24 hours (otherwise
	// derived from monthly_gb), MonthlyLongTermReadGB the GB read from data
	// older than 7 days (PROVISIONED), MonthlyEFOReadGB the GB enhanced
	// fan-out consumers read.
	MonthlyRetainedGB     float64 `yaml:"monthly_retained_gb,omitempty"`
	MonthlyLongTermReadGB float64 `yaml:"monthly_long_term_read_gb,omitempty"`
	MonthlyEFOReadGB      float64 `yaml:"monthly_efo_read_gb,omitempty"`
	// MSK tiered storage (msk_cluster with storage_mode TIERED): average GB
	// in the low-cost tier and GB read back from it.
	MonthlyTieredStoredGB float64 `yaml:"monthly_tiered_stored_gb,omitempty"`
	MonthlyTieredReadGB   float64 `yaml:"monthly_tiered_read_gb,omitempty"`
	// MonthlyManagedStorageGB is an opensearch_domain's average GB in
	// managed storage (UltraWarm, cold, OR1 remote store).
	MonthlyManagedStorageGB float64 `yaml:"monthly_managed_storage_gb,omitempty"`
	// Endpoint is a route53_health_check's endpoint: "aws" or "non_aws".
	Endpoint string `yaml:"endpoint,omitempty"`
	// MonthlyDynamoReadRequestUnits/WriteRequestUnits are dynamodb_table-
	// specific (on-demand mode only — see
	// model.Resource.DynamoDBOnDemandReadRequestUnits' doc comment): unlike
	// every field above, DynamoDB genuinely needs two independent real
	// numbers (read and write are billed at different per-unit rates), so
	// neither reuses quantity()'s single-field resolution.
	MonthlyDynamoReadRequestUnits  float64 `yaml:"monthly_dynamo_read_request_units,omitempty"`
	MonthlyDynamoWriteRequestUnits float64 `yaml:"monthly_dynamo_write_request_units,omitempty"`
	// AvgLCUs is alb/nlb/gwlb-specific (model.Resource.ConsumedLCUs) — an
	// average consumed-LCUs rate, not a monthly total the way every field
	// above is (AWS bills Load Balancer Capacity Units per hour, not per
	// month), so it deliberately doesn't go through quantity().
	AvgLCUs float64 `yaml:"avg_lcus,omitempty"`
	// MonthlyDataProcessedGB is the GB a Classic Load Balancer (elb) or a
	// VPC endpoint processes (model.Resource.ELBDataProcessedGB) — a real monthly GB total, unlike
	// AvgLCUs above (Classic ELB bills data processing per-GB, not per-hour
	// capacity unit), so it deliberately doesn't go through quantity()
	// either — sharing MonthlyGB there would ambiguously collide with the
	// generic per-type usage dimension other resource types already use it
	// for.
	MonthlyDataProcessedGB float64 `yaml:"monthly_data_processed_gb,omitempty"`
	// MonthlyOriginShieldRequests is cloudfront_distribution-specific
	// (model.Resource.CloudFrontOriginShieldRequests) — only meaningful
	// when the distribution has origin_shield.enabled declared; a separate
	// field from MonthlyGB (CloudFront's own generic data-transfer-out
	// usage above) since Origin Shield bills per-request, a genuinely
	// different real dimension.
	MonthlyOriginShieldRequests float64 `yaml:"monthly_origin_shield_requests,omitempty"`
	// MonthlyReplicatedGB is s3_bucket_replication-specific
	// (model.Resource.S3ReplicatedGB) — real declared monthly GB replicated,
	// only billed (at the real S3 RTC $/GB rate) when the replication
	// configuration's destination.replication_time.status is Enabled.
	MonthlyReplicatedGB float64 `yaml:"monthly_replicated_gb,omitempty"`
	// MonthlyStreamReadRequestUnits is dynamodb_table-specific
	// (model.Resource.DynamoDBStreamReadRequestUnits) — real declared/
	// measured monthly DynamoDB Streams read request units, only billed
	// (beyond AWS's real 2.5M/month free tier) when the table's
	// stream_enabled is true. A separate field from
	// MonthlyDynamoReadRequestUnits above: Streams reads are a
	// structurally distinct real AWS-billed dimension from the base
	// table's own on-demand/provisioned read capacity.
	MonthlyStreamReadRequestUnits float64 `yaml:"monthly_stream_read_request_units,omitempty"`
	// BackupResourceType/BackupStorageTier are backup_vault-specific
	// (model.Resource.BackupVaultProtectedResourceType/
	// BackupVaultStorageTier) — neither is derivable from a backup_vault's
	// own IaC declaration at all (a vault names no resources of its own),
	// so both are required overrides, not an assumed-volume refinement the
	// way every other field in this struct is. BackupResourceType is one of
	// "aurora_dsql"/"dynamodb"/"efs"/"eks"/"s3"/"sap_hana"/"timestream"/
	// "vmware" (VMware through the Backup gateway), or the backup
	// appliance's "vmware_vm"/"mssql_database"/"oracledb_database"/
	// "nas_filesystem"/"server_filesystem" (the only resource types AWS
	// Backup bills through its own per-GB storage path); MonthlyGB above supplies the real average
	// stored GB. BackupStorageTier is "warm" (AWS's real default) or
	// "cold".
	BackupResourceType string `yaml:"backup_resource_type,omitempty"`
	BackupStorageTier  string `yaml:"backup_storage_tier,omitempty"`
	// BackupApplianceNodes/MonthlySnapshots/
	// MonthlyLogBackupRecoveryPointHours/MonthlyCopyToApplianceGB are the
	// backup appliance's billed counts beyond vault storage
	// (model.Resource.BackupApplianceNodes and its three siblings).
	BackupApplianceNodes               int     `yaml:"backup_appliance_nodes,omitempty"`
	MonthlySnapshots                   float64 `yaml:"monthly_snapshots,omitempty"`
	MonthlyLogBackupRecoveryPointHours float64 `yaml:"monthly_log_backup_recovery_point_hours,omitempty"`
	MonthlyCopyToApplianceGB           float64 `yaml:"monthly_copy_to_appliance_gb,omitempty"`
}

// quantity returns whichever one of ResourceUsage's per-type volume fields
// is set (nonzero), in the fixed priority order below. A usage file only
// ever needs one of them per resource (a resource has exactly one Type),
// but nothing stops a hand-written file from setting more than one by
// mistake — picking deterministically beats an ambiguous result.
func (u ResourceUsage) quantity() float64 {
	switch {
	case u.MonthlyInvocations > 0:
		return u.MonthlyInvocations
	case u.MonthlyRequests > 0:
		return u.MonthlyRequests
	case u.MonthlyGB > 0:
		return u.MonthlyGB
	case u.MonthlyEvents > 0:
		return u.MonthlyEvents
	case u.MonthlyChecks > 0:
		return u.MonthlyChecks
	case u.MonthlyConfigItems > 0:
		return u.MonthlyConfigItems
	case u.MonthlyActiveUsers > 0:
		return u.MonthlyActiveUsers
	default:
		return 0
	}
}

// Load reads and parses a --usage file.
func Load(path string) (File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return File{}, i18n.Errorf("read usage file: %w", err)
	}
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return File{}, i18n.Errorf("parse usage file %q: %w", path, err)
	}
	markZeroTraffic(data, &f)
	f.UnknownFields = unknownFields(data)
	return f, nil
}

// unknownFields lists the keys of the file that no field reads: at the top
// level and in each resource's entry.
func unknownFields(data []byte) []string {
	var raw map[string]interface{}
	if yaml.Unmarshal(data, &raw) != nil {
		return nil
	}
	var out []string
	top := yamlFields(reflect.TypeOf(File{}))
	for name := range raw {
		if !top[name] {
			out = append(out, name)
		}
	}
	known := yamlFields(reflect.TypeOf(ResourceUsage{}))
	resources, _ := raw["resources"].(map[string]interface{})
	for key, entry := range resources {
		fields, _ := entry.(map[string]interface{})
		for name := range fields {
			if !known[name] {
				out = append(out, key+": "+name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// yamlFields is the YAML name of each of struct type t's fields.
func yamlFields(t reflect.Type) map[string]bool {
	names := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ","); name != "" && name != "-" {
			names[name] = true
		}
	}
	return names
}

// zeroableVolumeFields are the fields that declare how much traffic a
// usage-billed resource gets; an entry that declares only zeros among them
// means "no traffic".
var zeroableVolumeFields = map[string]bool{
	"monthly_invocations": true, "monthly_requests": true, "monthly_gb": true,
	"monthly_events": true, "monthly_checks": true, "monthly_config_items": true, "monthly_active_users": true, "monthly_build_minutes": true, "monthly_stored_gb": true, "monthly_served_gb": true, "monthly_compute_gb_hours": true,
	"monthly_read_gb": true, "monthly_put_payload_units": true, "partitions": true, "monthly_managed_storage_gb": true,
	"monthly_retained_gb": true, "monthly_long_term_read_gb": true, "monthly_efo_read_gb": true,
	"monthly_tiered_stored_gb": true, "monthly_tiered_read_gb": true,
	"monthly_dynamo_read_request_units": true, "monthly_dynamo_write_request_units": true,
	"monthly_snapshots": true, "monthly_log_backup_recovery_point_hours": true, "monthly_copy_to_appliance_gb": true,
}

// markZeroTraffic sets ZeroTraffic on every entry whose declared volume
// fields are all 0. It reads the raw YAML because a decoded 0 can't be told
// apart from a missing field.
func markZeroTraffic(data []byte, f *File) {
	var raw struct {
		Resources map[string]map[string]interface{} `yaml:"resources"`
	}
	if yaml.Unmarshal(data, &raw) != nil {
		return
	}
	for key, fields := range raw.Resources {
		declared, allZero := 0, true
		for name, v := range fields {
			if !zeroableVolumeFields[name] {
				continue
			}
			declared++
			switch n := v.(type) {
			case int:
				allZero = allZero && n == 0
			case float64:
				allZero = allZero && n == 0
			default:
				allZero = false
			}
		}
		if declared > 0 && allZero {
			u := f.Resources[key]
			u.ZeroTraffic = true
			f.Resources[key] = u
		}
	}
}

// Apply overlays file's declared usage onto infra's resources, matched by
// each resource's Terraform Address when one exists (see
// model.Resource.Address's doc comment) — Terraform's count/for_each can
// produce several instances of the same declared resource name, so Address
// is the only unambiguous key there. Every other input format (this tool's
// own YAML/JSON schema, CloudFormation, a CDK-synthesized template, a
// Pulumi stack export, a raw .tfstate) never sets Address at all, so a
// resource with no Address falls back to matching by Name instead — the
// natural, already-unique key for those formats, and in particular the one
// a hand-written own-schema file already declares (see
// examples/yaml/aws-basic.yaml). Returns a new Infrastructure with
// MonthlyUsageQuantity/LambdaAvgDurationMs set wherever a match exists. No
// match, or an empty/nil file.Resources, leaves every resource completely
// unchanged — this is the mechanism's "no file, no match → zero behavior
// change" guarantee.
func Apply(infra model.Infrastructure, file File) model.Infrastructure {
	infra.Resources = applyResources(infra.Resources, file)
	return infra
}

func applyResources(resources []model.Resource, file File) []model.Resource {
	if len(resources) == 0 {
		return resources
	}
	out := make([]model.Resource, len(resources))
	for i, r := range resources {
		key := r.Address
		if key == "" {
			key = r.Name
		}
		if key != "" {
			if usage, ok := file.Resources[key]; ok {
				r.DeclaredZeroUsage = usage.ZeroTraffic
				r.MonthlyUsageQuantity = usage.quantity()
				r.AmplifyBuildMinutes = usage.MonthlyBuildMinutes
				r.StoredGB = usage.MonthlyStoredGB
				r.AmplifyServedGB = usage.MonthlyServedGB
				r.AmplifySSRComputeGBHours = usage.MonthlyComputeGBHours
				if usage.AvgDurationMs > 0 {
					r.LambdaAvgDurationMs = usage.AvgDurationMs
				}
				switch strings.ToLower(r.Type) {
				case "kinesis_stream":
					r.ReadGB = usage.MonthlyReadGB
					r.KinesisPutPayloadUnits = usage.MonthlyPutPayloadUnits
					r.KinesisRetainedGB = usage.MonthlyRetainedGB
					r.KinesisLongTermReadGB = usage.MonthlyLongTermReadGB
					r.KinesisEFOReadGB = usage.MonthlyEFOReadGB
				case "route53_health_check":
					switch strings.ToLower(strings.TrimSpace(usage.Endpoint)) {
					case "aws":
						r.Route53HealthCheckEndpoint = "aws"
					case "non_aws", "non-aws", "nonaws":
						r.Route53HealthCheckEndpoint = "non_aws"
					}
				case "opensearch_domain":
					r.OpenSearchManagedStorageGB = usage.MonthlyManagedStorageGB
				case "msk_cluster":
					r.MSKTieredStoredGB = usage.MonthlyTieredStoredGB
					r.MSKTieredReadGB = usage.MonthlyTieredReadGB
				case "msk_serverless_cluster":
					r.ReadGB = usage.MonthlyReadGB
					r.MSKPartitions = usage.Partitions
				}
				if usage.MemoryMB > 0 && strings.EqualFold(r.Type, "step_functions") {
					r.StepFunctionsMemoryMB = usage.MemoryMB
				}
				if usage.MonthlyDynamoReadRequestUnits > 0 {
					r.DynamoDBOnDemandReadRequestUnits = usage.MonthlyDynamoReadRequestUnits
				}
				if usage.MonthlyDynamoWriteRequestUnits > 0 {
					r.DynamoDBOnDemandWriteRequestUnits = usage.MonthlyDynamoWriteRequestUnits
				}
				if usage.AvgLCUs > 0 {
					r.ConsumedLCUs = usage.AvgLCUs
				}
				if usage.MonthlyDataProcessedGB > 0 {
					r.ELBDataProcessedGB = usage.MonthlyDataProcessedGB
				}
				if usage.MonthlyOriginShieldRequests > 0 {
					r.CloudFrontOriginShieldRequests = usage.MonthlyOriginShieldRequests
				}
				if usage.MonthlyReplicatedGB > 0 {
					r.S3ReplicatedGB = usage.MonthlyReplicatedGB
				}
				if usage.MonthlyStreamReadRequestUnits > 0 {
					r.DynamoDBStreamReadRequestUnits = usage.MonthlyStreamReadRequestUnits
				}
				if usage.BackupResourceType != "" {
					r.BackupVaultProtectedResourceType = usage.BackupResourceType
				}
				if usage.BackupStorageTier != "" {
					r.BackupVaultStorageTier = usage.BackupStorageTier
				}
				if usage.BackupApplianceNodes > 0 {
					r.BackupApplianceNodes = usage.BackupApplianceNodes
				}
				if usage.MonthlySnapshots > 0 {
					r.BackupApplianceMonthlySnapshots = usage.MonthlySnapshots
				}
				if usage.MonthlyLogBackupRecoveryPointHours > 0 {
					r.BackupApplianceLogBackupRecoveryPointHours = usage.MonthlyLogBackupRecoveryPointHours
				}
				if usage.MonthlyCopyToApplianceGB > 0 {
					r.BackupApplianceCopyToApplianceGB = usage.MonthlyCopyToApplianceGB
				}
			}
		}
		r.Children = applyResources(r.Children, file)
		out[i] = r
	}
	return out
}

// MatchedAddresses returns every resource key (Address when set, else Name
// — see applyResources' doc comment for why; including Children,
// recursively) that file.Resources declares usage for and is actually
// present in infra — used by the CLI to tell a user-declared override
// apart from a stale usage-file entry that no longer matches anything
// (e.g. after a Terraform rename), and to know which usage-based resources
// in the tree still have *no* override for the disclosure note printed
// alongside the report (see cmd/cloudcosttree's usageAssumptionNote).
func MatchedAddresses(infra model.Infrastructure, file File) map[string]bool {
	matched := make(map[string]bool)
	var walk func([]model.Resource)
	walk = func(resources []model.Resource) {
		for _, r := range resources {
			key := r.Address
			if key == "" {
				key = r.Name
			}
			if _, ok := file.Resources[key]; ok && key != "" {
				matched[key] = true
			}
			walk(r.Children)
		}
	}
	walk(infra.Resources)
	return matched
}
