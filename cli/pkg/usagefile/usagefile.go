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
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// File is the parsed shape of a --usage YAML file.
type File struct {
	Version   string                   `yaml:"version"`
	Resources map[string]ResourceUsage `yaml:"resources"`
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
	MonthlyServedGB     float64 `yaml:"monthly_served_gb,omitempty"`
	AvgDurationMs       float64 `yaml:"avg_duration_ms,omitempty"`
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
	// MonthlyDataProcessedGB is elb (Classic Load Balancer)-specific
	// (model.Resource.ELBDataProcessedGB) — a real monthly GB total, unlike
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
	// "vmware" (the only resource types AWS Backup bills through its own
	// per-GB storage path); MonthlyGB above supplies the real average
	// stored GB. BackupStorageTier is "warm" (AWS's real default) or
	// "cold".
	BackupResourceType string `yaml:"backup_resource_type,omitempty"`
	BackupStorageTier  string `yaml:"backup_storage_tier,omitempty"`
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
		return File{}, fmt.Errorf("read usage file: %w", err)
	}
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return File{}, fmt.Errorf("parse usage file %q: %w", path, err)
	}
	markZeroTraffic(data, &f)
	return f, nil
}

// zeroableVolumeFields are the fields that declare how much traffic a
// usage-billed resource gets; an entry that declares only zeros among them
// means "no traffic".
var zeroableVolumeFields = map[string]bool{
	"monthly_invocations": true, "monthly_requests": true, "monthly_gb": true,
	"monthly_events": true, "monthly_checks": true, "monthly_config_items": true, "monthly_active_users": true, "monthly_build_minutes": true, "monthly_stored_gb": true, "monthly_served_gb": true,
	"monthly_dynamo_read_request_units": true, "monthly_dynamo_write_request_units": true,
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
				if usage.AvgDurationMs > 0 {
					r.LambdaAvgDurationMs = usage.AvgDurationMs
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
