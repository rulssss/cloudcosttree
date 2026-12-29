package model

import "strings"

// Infrastructure represents a cloud environment described in a config file.
type Infrastructure struct {
	Name      string     `yaml:"name" json:"name"`
	Provider  string     `yaml:"provider" json:"provider"`
	Region    string     `yaml:"region" json:"region"`
	Resources []Resource `yaml:"resources" json:"resources"`

	// PendingDeletions lists resources a live Terraform plan will destroy,
	// read from the plan's own resource_changes (see
	// pkg/parser.extractPendingDeletions) — empty for every other input
	// format/state, since only a plan has a notion of a pending change.
	// Never priced or rendered in the cost tree; used only by
	// --with-usage's orphan-on-destroy check (pkg/usage.FetchOrphanedByDestroy)
	// to warn when a doomed resource has a dependent (an EBS volume/EIP)
	// that isn't itself being destroyed in the same plan.
	PendingDeletions []Resource `yaml:"pending_deletions,omitempty" json:"pending_deletions,omitempty"`
}

// Resource describes a billable cloud component and optional nested resources.
type Resource struct {
	Type         string `yaml:"type" json:"type"`
	Name         string `yaml:"name" json:"name"`
	InstanceType string `yaml:"instance_type,omitempty" json:"instance_type,omitempty"`
	// Tenancy is an "ec2" resource's real declared tenancy ("default"/
	// "dedicated"/"host" — Terraform's own real default is "default", i.e.
	// Shared) — only "dedicated" changes pricing (a real, separate SKU;
	// see pkg/cost.HourlyRate's "ec2" case). "host" (a specific Dedicated
	// Host, tracked as its own "ec2_dedicated_host" resource type) isn't
	// priced differently here — an instance declaring tenancy="host"
	// without its own EC2 charge (the host itself is what's billed) stays
	// unpriced rather than double-charged, a documented gap rather than a
	// guess.
	Tenancy string `yaml:"tenancy,omitempty" json:"tenancy,omitempty"`
	OS      string `yaml:"os,omitempty" json:"os,omitempty"`
	// ImageID is an "ec2" resource's AMI exactly as the configuration gives
	// it (aws_instance.ami, a launch template's image_id, a CloudFormation
	// ImageId): an "ami-..." ID, a "resolve:ssm:<path>" reference, or a
	// public SSM parameter path. Parser-internal: only read by the pass that
	// turns it into OS / OSUnsupported / OSAssumed (pkg/parser
	// ami_platform.go), never priced or exported.
	ImageID string `yaml:"-" json:"-"`
	// OSUnsupported is the AMI's billing platform (its platform_details,
	// e.g. "Windows with SQL Server Standard", "Ubuntu Pro Linux") when it
	// carries a license the price catalog has no rate for (it has Linux,
	// Windows, RHEL and SUSE only). The instance is left unpriced rather
	// than billed at a base OS rate.
	OSUnsupported string `yaml:"os_unsupported,omitempty" json:"os_unsupported,omitempty"`
	// OSAssumed is true when an "ec2" resource's operating system couldn't
	// be read (a literal AMI ID, or an image looked up outside the plan):
	// it's priced at the Linux rate and the report says so, pointing to
	// What-If's OS field / --os.
	OSAssumed bool `yaml:"os_assumed,omitempty" json:"os_assumed,omitempty"`
	// SizeGB is reused across several unrelated resource types the same way
	// InstanceType is elsewhere in this struct: "ebs"/"s3"/"efs" (their own
	// storage size), "fsx_windows_file_system"/"fsx_lustre_file_system"/
	// "fsx_openzfs_file_system"/"fsx_ontap_file_system" (real declared
	// storage_capacity), "opensearch_domain" (ebs_options.volume_size, its
	// per-data-node EBS volume — paired with VolumeType/IOPS/Throughput
	// below, same fields "ebs" itself uses), "ecs_service"/
	// "ecs_task_definition" (real declared ephemeral_storage.size_in_gib),
	// and "ec2" (aws_instance's real declared root_block_device.
	// volume_size/volume_type/iops/throughput — an aws_instance's separate
	// data volumes declared inline via ebs_block_device become their own
	// "ebs" Children resources instead, since AWS bills each as its own
	// independent volume, not folded into the instance's one root-volume
	// rate) — see each type's pkg/cost.HourlyRate case for how it's used.
	SizeGB       int     `yaml:"size_gb,omitempty" json:"size_gb,omitempty"`
	VolumeType   string  `yaml:"volume_type,omitempty" json:"volume_type,omitempty"`
	IOPS         int     `yaml:"iops,omitempty" json:"iops,omitempty"`
	Throughput   float64 `yaml:"throughput_mbps,omitempty" json:"throughput_mbps,omitempty"`
	SnapshotSize int     `yaml:"snapshot_size_gb,omitempty" json:"snapshot_size_gb,omitempty"`
	DataOutGB    float64 `yaml:"data_out_gb,omitempty" json:"data_out_gb,omitempty"`
	NATDataGB    float64 `yaml:"nat_data_gb,omitempty" json:"nat_data_gb,omitempty"`
	// DataOutGBStdDev/NATDataGBStdDev/TGWDataGBStdDev are the real measured
	// day-to-day standard deviation of the transfer volumes above, set only
	// by --with-usage's CloudWatch byte metrics (usage.FetchDataTransfer) —
	// same `yaml:"-"`, never-hand-declared posture as MonthlyUsageQuantityStdDev.
	// 0 means "unmeasured," never "confirmed steady." Feed the confidence
	// range on the tree total (see cost.PriceCatalog.DataTransferMonthlyStdDev).
	DataOutGBStdDev float64 `yaml:"-" json:"data_out_gb_stddev,omitempty"`
	NATDataGBStdDev float64 `yaml:"-" json:"nat_data_gb_stddev,omitempty"`
	TGWDataGBStdDev float64 `yaml:"-" json:"tgw_data_gb_stddev,omitempty"`
	// CrossAZDataGB / CrossAZDataGBStdDev carry the whole infrastructure's
	// measured cross-AZ / inter-AZ regional data transfer (both billed
	// directions already summed — see cost.RegionalPrices.CrossAZDataPricePerGB)
	// on the single synthetic "cross_az_data_transfer" node that
	// usage.FetchCrossAZDataTransfer builds from VPC Flow Logs under
	// --flow-logs. No IaC parser and no hand-written --usage file sets these;
	// same `yaml:"-"` / "0 means unmeasured, never confirmed zero" posture as
	// the *StdDev fields above.
	CrossAZDataGB       float64 `yaml:"-" json:"cross_az_data_gb,omitempty"`
	CrossAZDataGBStdDev float64 `yaml:"-" json:"cross_az_data_gb_stddev,omitempty"`
	// IGWEgressGB / IGWEgressGBStdDev carry the whole infrastructure's
	// measured direct-to-internet egress (public-subnet instances with a
	// public IP, reaching the internet via an Internet Gateway rather than a
	// NAT Gateway) on the synthetic "igw_internet_egress" node that
	// usage.FetchCrossAZDataTransfer builds from VPC Flow Logs under
	// --flow-logs. Billed one direction only. Priced against the tiered
	// egress rate ladder (cost.PriceCatalog.dataOutMonthly). Same
	// `yaml:"-"` / "0 means unmeasured" posture as the fields above.
	IGWEgressGB       float64 `yaml:"-" json:"igw_egress_gb,omitempty"`
	IGWEgressGBStdDev float64 `yaml:"-" json:"igw_egress_gb_stddev,omitempty"`
	// InterRegionEgressByRegionGB carries the whole infrastructure's measured
	// inter-region egress (a flow to a public IP that AWS ip-ranges.json
	// places in another region), keyed by DESTINATION region code, on the
	// synthetic "inter_region_egress" node --flow-logs builds. Priced per
	// destination against cost.RegionalPrices.InterRegionDataOutPerGB (rates
	// vary by region pair). Billed one direction only. Same `yaml:"-"` /
	// "0 means unmeasured" posture as the fields above.
	InterRegionEgressByRegionGB map[string]float64 `yaml:"-" json:"inter_region_egress_by_region_gb,omitempty"`
	InterRegionEgressGBStdDev   float64            `yaml:"-" json:"inter_region_egress_gb_stddev,omitempty"`
	// NATServiceGB is a nat_gateway resource's measured monthly GB forwarded
	// to S3 / DynamoDB, recovered from VPC Flow Logs (the pkt-dst-aws-service
	// field) under --flow-logs. Only set when that field is present in the
	// flow log's format. Upgrades the NAT-Gateway -> Gateway-VPC-endpoint
	// recommendation from a $0 ceiling nudge to a measured eliminable amount.
	NATServiceGB float64 `yaml:"-" json:"nat_service_gb,omitempty"`
	// TGWDataGB is a "transit_gateway" resource's real declared monthly
	// data processed (GB) -- same "own-schema-only, no IaC parser reads
	// this" posture as NATDataGB above (no Terraform/CloudFormation/Pulumi
	// attribute expresses expected traffic volume ahead of time; both are
	// purely usage-driven real AWS charges declared directly in this
	// tool's own YAML/JSON schema). See
	// pkg/cost.HourlyRate's "transit_gateway" case for how this combines
	// with the real per-GB rate (usagetype "TransitGateway-Bytes",
	// confirmed against the real bulk offer file as a genuinely separate
	// billed dimension from the per-hour VPC attachment fee).
	TGWDataGB float64 `yaml:"tgw_data_gb,omitempty" json:"tgw_data_gb,omitempty"`
	// CloudWANDataGB is a "cloudwan_vpc_attachment"/"cloudwan_s2s_vpn_attachment"
	// resource's real declared monthly data processed (GB) -- same
	// "own-schema-only, no IaC parser reads this" posture as TGWDataGB above.
	// Only these two attachment types have a real per-GB SKU (usagetype
	// "CloudWAN-Bytes", confirmed against the real bulk AWSCloudWAN offer
	// file) -- "cloudwan_connect_attachment"/"cloudwan_tgw_peering" have no
	// such SKU at all (confirmed: no "-Bytes" row exists for either
	// operation), so this field is simply unused/ignored for those two types
	// rather than silently double-counted. See pkg/cost.HourlyRate's
	// "cloudwan_vpc_attachment"/"cloudwan_s2s_vpn_attachment" cases for how
	// this combines with the real per-GB rate.
	CloudWANDataGB float64 `yaml:"cloudwan_data_gb,omitempty" json:"cloudwan_data_gb,omitempty"`
	// CloudWANCoreNetworkEdges is a "cloudwan_core_network" resource's real
	// number of regional edge locations, each its own separate $0.50/hr AWS
	// bulk-API SKU ("CloudWAN-CoreNetworkEdge-Hours", operation
	// "CloudWANCoreNetworkEdge" -- confirmed against the real AWSCloudWAN
	// offer file, and genuinely distinct from every attachment-type SKU
	// above). A core network's real edge count only ever lives inside its
	// policy -- either the resolved "edges" attribute Terraform/Pulumi
	// export post-apply, or the pre-apply base_policy_regions/
	// basePolicyRegions list, or (for CloudFormation) the PolicyDocument's
	// core_network_configuration.edge_locations array -- never a plain
	// static field, so all three parsers cross-reference what's actually
	// available and this stays 0 (pkg/cost.HourlyRate treats that as "1,
	// AWS's own single-region default") when none of those are resolvable
	// yet, same "known after apply" gap as launchTemplateIndex.
	CloudWANCoreNetworkEdges int     `yaml:"cloudwan_core_network_edges,omitempty" json:"cloudwan_core_network_edges,omitempty"`
	ElasticIPs               int     `yaml:"elastic_ips,omitempty" json:"elastic_ips,omitempty"`
	MultiAZ                  bool    `yaml:"multi_az,omitempty" json:"multi_az,omitempty"`
	BackupDays               int     `yaml:"rds_backup_retention_days,omitempty" json:"rds_backup_retention_days,omitempty"`
	BackupStorage            float64 `yaml:"backup_storage_gb,omitempty" json:"backup_storage_gb,omitempty"`
	// EFSOneZone/EFSThroughputMode/EFSProvisionedThroughputMibps are
	// "efs_file_system"'s real, always-statically-declared aws_efs_file_system
	// attributes (availability_zone_name's presence, throughput_mode,
	// provisioned_throughput_in_mibps) — unlike the resource's actual stored
	// data volume (genuinely usage-driven, see cost.AssumedFileSystemGB),
	// these three fully determine two real, separate billed dimensions: which
	// storage-class rate applies (One Zone vs regional Standard) and whether
	// a Provisioned Throughput surcharge (a flat $/MiBps-month rate,
	// independent of stored capacity) applies on top.
	EFSOneZone                    bool    `yaml:"efs_one_zone,omitempty" json:"efs_one_zone,omitempty"`
	EFSThroughputMode             string  `yaml:"efs_throughput_mode,omitempty" json:"efs_throughput_mode,omitempty"`
	EFSProvisionedThroughputMibps float64 `yaml:"efs_provisioned_throughput_mibps,omitempty" json:"efs_provisioned_throughput_mibps,omitempty"`
	// MSKProvisionedThroughputMibps is an msk_cluster's real declared
	// broker_node_group_info.storage_info.ebs_storage_info.provisioned_throughput.
	// volume_throughput (MiB/s) when that block's `enabled` is true — a
	// separate billed dimension ($0.08/MiBps-month, per broker, on the full
	// declared value, no baseline). 0 when not enabled.
	MSKProvisionedThroughputMibps int `yaml:"msk_provisioned_throughput_mibps,omitempty" json:"msk_provisioned_throughput_mibps,omitempty"`
	// FSxThroughputCapacity is "fsx_windows_file_system"/"fsx_openzfs_file_system"/
	// "fsx_ontap_file_system"'s real, required-in-practice declared TOTAL
	// throughput capacity (MBps) -- a genuinely separate billed dimension
	// from SizeGB's storage charge (confirmed against the real AmazonFSx
	// bulk offer file: distinct "ThroughputCapacity"/"ThroughputCapacity.*"
	// usagetypes, a flat $/MiBps-month rate independent of stored capacity,
	// same shape as EFSProvisionedThroughputMibps above). For ONTAP scale-out
	// / Gen-2 deployments that declare throughput_capacity_per_ha_pair +
	// ha_pairs instead of throughput_capacity, the parser stores the product
	// (per-HA-pair MBps x ha_pairs) here. fsx_lustre_file_system doesn't use
	// this field -- Lustre's throughput selection changes which per-GB
	// storage tier rate applies (see fsxLustrePerGBMonthly's doc comment)
	// rather than adding a separate flat surcharge.
	FSxThroughputCapacity int `yaml:"fsx_throughput_capacity,omitempty" json:"fsx_throughput_capacity,omitempty"`
	// FSxDeploymentType is the real declared deployment_type / DeploymentType
	// / deploymentType (upper-cased: "SINGLE_AZ_1", "SINGLE_AZ_2",
	// "SINGLE_AZ_HA_1", "MULTI_AZ_1", "MULTI_AZ_2", ...). The provisioned
	// throughput and provisioned-SSD-IOPS rates differ by deployment
	// generation and HA topology — e.g. ONTAP Single-AZ Gen-2
	// ($1.60/MBps-mo) is 2.2x Gen-1 ($0.72), OpenZFS Single-AZ-HA
	// ($0.52/MBps-mo) is 2x plain Single-AZ ($0.26) — which MultiAZ (a
	// bool) alone can't distinguish. Empty falls back to the coarse
	// single-vs-multi scalar rates. For FSx for Lustre it carries
	// "SCRATCH_1"/"SCRATCH_2"/"PERSISTENT_1"/"PERSISTENT_2", since Scratch
	// storage bills a rate of its own (empty means AWS's SCRATCH_1 default;
	// see pkg/cost.lustreIsScratch).
	FSxDeploymentType string `yaml:"fsx_deployment_type,omitempty" json:"fsx_deployment_type,omitempty"`
	// FSxProvisionedIOPS is the real declared
	// disk_iops_configuration.iops when its mode is "USER_PROVISIONED" — a
	// separate billed dimension: AWS includes 3 IOPS per GiB of SSD storage
	// free, then bills every provisioned IOPS above that baseline (confirmed
	// against the AmazonFSx bulk file's "Provisioned IOPS" productFamily and
	// AWS's own pricing page: "By default, 3 IOPS are included for every GB
	// of SSD storage"). 0 (unset, or mode "AUTOMATIC") adds nothing.
	FSxProvisionedIOPS int `yaml:"fsx_provisioned_iops,omitempty" json:"fsx_provisioned_iops,omitempty"`
	DynamoRCU          int `yaml:"dynamo_rcu,omitempty" json:"dynamo_rcu,omitempty"`
	DynamoWCU          int `yaml:"dynamo_wcu,omitempty" json:"dynamo_wcu,omitempty"`
	// DynamoGSIRCU/DynamoGSIWCU are the summed read/write capacity of every
	// global_secondary_index declared on a provisioned-mode dynamodb_table —
	// AWS bills each GSI's own provisioned throughput at the same per-RCU/
	// WCU rate as the table itself, on top of it, not instead of it (a base
	// table plus its GSIs each need enough WCU to absorb the write fan-out:
	// every base-table write that touches an indexed attribute also writes
	// to that GSI). Ignored on-demand mode, same as DynamoRCU/DynamoWCU.
	DynamoGSIRCU int    `yaml:"dynamo_gsi_rcu,omitempty" json:"dynamo_gsi_rcu,omitempty"`
	DynamoGSIWCU int    `yaml:"dynamo_gsi_wcu,omitempty" json:"dynamo_gsi_wcu,omitempty"`
	DynamoMode   string `yaml:"dynamo_mode,omitempty" json:"dynamo_mode,omitempty"`
	TableClass   string `yaml:"table_class,omitempty" json:"table_class,omitempty"`
	// DynamoReplicaCount is a Global Tables V2 table's number of replica
	// regions (Terraform's aws_dynamodb_table "replica" blocks; CloudFormation's
	// AWS::DynamoDB::GlobalTable "Replicas" list) — each one bills the
	// table's own DynamoWCU again as replicated write capacity, see
	// pkg/cost.HourlyRate's "dynamodb_table" case.
	DynamoReplicaCount int `yaml:"dynamo_replica_count,omitempty" json:"dynamo_replica_count,omitempty"`
	// DynamoDBOnDemandReadRequestUnits/WriteRequestUnits are a
	// dynamodb_table's real monthly consumed read/write request units — set
	// by a --usage file, or --with-usage's live CloudWatch
	// ConsumedReadCapacityUnits/ConsumedWriteCapacityUnits data (published
	// under those exact metric names regardless of billing mode: AWS's
	// on-demand Read/Write Request Units are defined identically to
	// provisioned RCU/WCU, just billed per-request instead of per
	// provisioned-hour). Only priced when DynamoMode is "on-demand" (see
	// PriceCatalog.UsageBasedMonthly's "dynamodb_table" case) — a
	// provisioned table's real cost already comes from its declared
	// DynamoRCU/DynamoWCU at the catalog's per-unit rate, not this. Left set
	// on a provisioned table's own resource anyway (not zeroed out), so
	// pkg/finops's ruleDynamoProvisionedHighCapacity can reprice a
	// hypothetical on-demand switch against this table's own real observed
	// traffic instead of the flat assumed-baseline fallback.
	DynamoDBOnDemandReadRequestUnits  float64 `yaml:"dynamodb_on_demand_read_request_units,omitempty" json:"dynamodb_on_demand_read_request_units,omitempty"`
	DynamoDBOnDemandWriteRequestUnits float64 `yaml:"dynamodb_on_demand_write_request_units,omitempty" json:"dynamodb_on_demand_write_request_units,omitempty"`
	// DynamoDBOnDemandReadRequestUnitsStdDev/WriteRequestUnitsStdDev are
	// read/write's own independent real measured variance — see
	// MonthlyUsageQuantityStdDev's doc comment for what "stddev" means
	// here and why 0 means "unmeasured," not "confirmed steady." Same
	// `yaml:"-"` posture: --with-usage-only, never hand-declared.
	DynamoDBOnDemandReadRequestUnitsStdDev  float64 `yaml:"-" json:"dynamodb_on_demand_read_request_units_stddev,omitempty"`
	DynamoDBOnDemandWriteRequestUnitsStdDev float64 `yaml:"-" json:"dynamodb_on_demand_write_request_units_stddev,omitempty"`
	DataInGB                                float64 `yaml:"data_in_gb,omitempty" json:"data_in_gb,omitempty"`
	NATType                                 string  `yaml:"nat_type,omitempty" json:"nat_type,omitempty"`
	LBType                                  string  `yaml:"lb_type,omitempty" json:"lb_type,omitempty"`
	LBScheme                                string  `yaml:"lb_scheme,omitempty" json:"lb_scheme,omitempty"`
	// VpcEndpointType is a "vpc_endpoint" resource's real declared
	// vpc_endpoint_type ("Gateway"/"Interface"/"GatewayLoadBalancer"/
	// "Resource"/"ServiceNetwork") — genuinely changes whether AWS charges
	// anything at all for it (Gateway endpoints, e.g. to S3/DynamoDB, have
	// no billing SKU whatsoever; the other types each have their own real
	// per-hour rate). See pkg/cost.HourlyRate's "vpc_endpoint" remap for how
	// this dispatches. Count carries the endpoint's real subnet_ids count
	// (one ENI billed per AZ for Interface/GatewayLoadBalancer types).
	VpcEndpointType string `yaml:"vpc_endpoint_type,omitempty" json:"vpc_endpoint_type,omitempty"`
	// Route53HealthCheckOptionalFeatures is a "route53_health_check"
	// resource's real count of AWS's separately-billed optional features
	// (HTTPS, string matching, fast request_interval, latency measurement
	// — each its own $1/mo AWS-endpoint surcharge, confirmed against the
	// real AmazonRoute53 bulk price list) — computed at parse time from
	// the real declared type/measure_latency/request_interval. See
	// pkg/cost.HourlyRate's "route53_health_check" case for how this
	// multiplies on top of the flat base rate.
	Route53HealthCheckOptionalFeatures int `yaml:"route53_health_check_optional_features,omitempty" json:"route53_health_check_optional_features,omitempty"`
	// Route53HealthCheckEndpoint is where a route53_health_check's endpoint
	// is: "aws" (no endpoint, a value computed from another resource, or an
	// AWS hostname), "non_aws" (declared in the usage file), or "" for a
	// domain or IP written by hand: priced as an AWS endpoint and
	// disclosed as an assumption (user decision 2026-12-02).
	Route53HealthCheckEndpoint string `yaml:"route53_health_check_endpoint,omitempty" json:"route53_health_check_endpoint,omitempty"`
	// KendraQueryCapacityUnits/KendraStorageCapacityUnits are a
	// "kendra_index" resource's real declared capacity_units block — extra
	// query and storage capacity units on an Enterprise-edition index, each
	// its own real hourly SKU ("Kendra-Query-Capacity-Unit" /
	// "Kendra-Storage-Capacity-Unit", additive on top of the flat base
	// edition rate). See pkg/cost.HourlyRate's "kendra_index" case.
	KendraQueryCapacityUnits   int `yaml:"kendra_query_capacity_units,omitempty" json:"kendra_query_capacity_units,omitempty"`
	KendraStorageCapacityUnits int `yaml:"kendra_storage_capacity_units,omitempty" json:"kendra_storage_capacity_units,omitempty"`
	// ACMCertificateWildcardDomains/ACMCertificateStandardDomains are an
	// "acm_certificate" resource's real count of wildcard vs. standard FQDNs
	// that AWS will actually bill for, computed at parse time from the
	// declared options.export ("ENABLED"), domain_name, and
	// subject_alternative_names — both zero unless export is explicitly
	// enabled (AWS's real default is DISABLED, free) and the certificate
	// isn't Private-CA-issued (certificate_authority_arn set — the real
	// bulk price list's "Certificate Exported"/"Certificate Issued"
	// Exportable SKUs only exist under certificateType "Amazon Public").
	// AWS charges this once at issuance and again at each renewal (its own
	// pricing page's wording, not an assumption); see
	// pkg/cost.HourlyRate's "acm_certificate" case for how the ~13-month
	// renewal cadence is amortized into a monthly figure.
	ACMCertificateWildcardDomains int `yaml:"acm_certificate_wildcard_domains,omitempty" json:"acm_certificate_wildcard_domains,omitempty"`
	ACMCertificateStandardDomains int `yaml:"acm_certificate_standard_domains,omitempty" json:"acm_certificate_standard_domains,omitempty"`
	// EngineMode is an "rds_cluster" resource's raw declared engine_mode
	// ("serverless" for Aurora Serverless v1, empty/"provisioned" for a
	// normal cluster) — the only way to distinguish a v1 serverless cluster
	// from a provisioned one, since v1 has no separate instance resource the
	// way v2's "db.serverless" rds_cluster_instance does. See MinCapacity
	// below for where v1's declared capacity lives.
	EngineMode     string `yaml:"engine_mode,omitempty" json:"engine_mode,omitempty"`
	Count          int    `yaml:"count,omitempty" json:"count,omitempty"`
	AutoScalingMin int    `yaml:"auto_scaling_min,omitempty" json:"auto_scaling_min,omitempty"`
	AutoScalingMax int    `yaml:"auto_scaling_max,omitempty" json:"auto_scaling_max,omitempty"`
	// AutoScaled is true for a resource that came from an Auto Scaling
	// group or EKS node group, whatever its declared sizing. It never
	// changes the price: Count (from desired capacity) or
	// AutoScalingMin/Max still decide how many instances are billed. It
	// only tells the FinOps rules that capacity is elastic, so a group
	// declared with an explicit desired capacity (which sets Count, not
	// AutoScalingMin/Max) isn't mistaken for fixed, always-on instances.
	AutoScaled bool `yaml:"-" json:"-"`
	// DesiredZero is true when an ASG/node group's desired_capacity (or
	// EKS's desired_size) was explicitly declared as 0 -- a real, common
	// "scaled to zero" configuration (e.g. a dev fleet parked overnight),
	// distinct from simply never declaring a desired count at all. Count's
	// own zero value can't carry this distinction (0 already means "not
	// set" for every non-ASG resource type), so pkg/cost.resourceCount
	// checks this flag first: without it, an explicit desired_capacity=0
	// was indistinguishable from "unset" and silently fell back to pricing
	// the fleet at min_size (or, for a malformed min_size=0, max_size)
	// instead of the real $0 -- a confirmed overcharge bug, not a
	// hypothetical one.
	DesiredZero   bool       `yaml:"-" json:"-"`
	RetentionDays int        `yaml:"retention_days,omitempty" json:"retention_days,omitempty"`
	HoursPerMonth float64    `yaml:"hours_per_month,omitempty" json:"hours_per_month,omitempty"`
	Region        string     `yaml:"region,omitempty" json:"region,omitempty"`
	Children      []Resource `yaml:"children,omitempty" json:"children,omitempty"`

	// MinCapacity is a Serverless v2 resource's real minimum capacity unit
	// (ACU for Aurora, NCU for Neptune) — cross-referenced from the owning
	// cluster's serverlessv2_scaling_configuration.min_capacity when the
	// parser can resolve it (Terraform only, see
	// pkg/parser/parser.go:clusterServerlessACUIndex). Left at 0 when
	// unresolved, in which case pkg/cost falls back to its documented
	// assumed-floor default instead. Also reused directly (no
	// cross-reference needed) for a "dms_replication_config" resource's own
	// real declared compute_config.min_capacity_units/MinCapacityUnits/
	// minCapacityUnits (DMS Serverless's DCU floor) — that field lives on
	// the same resource, unlike Aurora/Neptune's, since DMS Serverless has
	// no separate instance resource to join against.
	MinCapacity float64 `yaml:"min_capacity,omitempty" json:"min_capacity,omitempty"`

	// LifecycleConfigured is an "s3_bucket" resource's only governance
	// signal for pkg/finops's S3-without-lifecycle nudge (see
	// ruleS3NoLifecyclePolicy): whether a lifecycle/storage-class
	// transition rule is declared for it. Populated automatically for
	// Terraform input from either of the two ways the AWS provider
	// expresses this (see pkg/parser/parser.go's s3LifecycleConfigIndex) —
	// the modern, separate aws_s3_bucket_lifecycle_configuration resource
	// (provider v4+), cross-referenced by bucket name/ID the same way
	// launchTemplateIndex resolves an ASG's instance_type, or the older
	// deprecated lifecycle_rule block still accepted directly on
	// aws_s3_bucket itself (provider v3 and earlier). Checking only one of
	// the two would false-flag every bucket using whichever form isn't
	// checked — a false accusation this project's FinOps rules avoid
	// elsewhere (see ruleOrphanedEBSVolume's doc comment for the same
	// discipline). Always false for CloudFormation/Pulumi input and this
	// tool's own YAML/JSON schema unless set directly.
	LifecycleConfigured bool `yaml:"lifecycle_configured,omitempty" json:"lifecycle_configured,omitempty"`

	// ModulePath groups a resource under a named section in the cost tree
	// (see pkg/tree's module-grouped rendering), e.g. "module.vpc" for a
	// resource declared inside `module "vpc" { ... }`. Populated
	// automatically for Terraform plan/state input (parsed from the
	// resource address / state "module" field, see
	// pkg/parser/parser.go:terraformModulePath); may also be set directly
	// in this tool's own YAML/JSON schema, either as "module_path" or via
	// the "module" shorthand below.
	ModulePath string `yaml:"module_path,omitempty" json:"module_path,omitempty"`
	// Module is a shorthand accepted in this tool's own schema for
	// ModulePath (e.g. "module: vpc" instead of "module_path: module.vpc").
	// normalizeResource folds it into ModulePath and clears it; nothing
	// downstream reads Module directly.
	Module string `yaml:"module,omitempty" json:"module,omitempty"`

	// StackPath groups a resource under a named "unit" section (see
	// pkg/tree's stack-grouped rendering), e.g. "live/prod/us-east-1/mysql"
	// for a resource discovered under that terragrunt.hcl unit's own
	// plan/state, or "dev/webapp" ("<stack>/<component>") for a resource
	// discovered under that Atmos stack/component pair (see
	// pkg/parser/atmos.go). Populated automatically when the
	// infrastructure source is a Terragrunt (pkg/parser/terragrunt.go) or
	// Atmos (pkg/parser/atmos.go) root directory; empty for every other
	// input format, which keeps rendering byte-for-byte unchanged for them.
	// A resource can carry both StackPath (which unit/stack it came from)
	// and ModulePath (which Terraform module within that unit's own plan)
	// at once.
	StackPath string `yaml:"stack_path,omitempty" json:"stack_path,omitempty"`

	// Tags are arbitrary key/value labels attached to the resource (e.g.
	// Environment, Owner, Team, CostCenter). Populated automatically from
	// Terraform's "tags"/"tags_all" attributes for Terraform plan/state
	// input (see pkg/parser/parser.go:getTags); may also be set directly in
	// this tool's own YAML/JSON schema. Read by the policy engine
	// (pkg/policy) for tag-based governance rules, e.g. a condition like
	// "tags.Environment exists".
	Tags map[string]string `yaml:"tags,omitempty" json:"tags,omitempty"`
	// Untaggable is true when AWS's own schema for the resource's source
	// type has no way to carry tags (a bucket policy, a route table
	// association, an API Gateway v2 route): set by the parsers from
	// pkg/parser/untaggable_types_gen.go, or directly in this tool's own
	// YAML/JSON schema. The policy engine doesn't hold such a resource to a
	// tag condition it could never meet. False means taggable or unknown.
	Untaggable bool `yaml:"untaggable,omitempty" json:"untaggable,omitempty"`

	// ResourceID/ARN are the real AWS identifier ("id"/"arn") recorded for
	// this resource — populated automatically from a `.tfstate` file, or a
	// `terraform show -json` plan's planned_values, for Terraform input
	// (see pkg/parser/parser.go:getStringAttr, mirroring getTags'
	// extraction pattern), and from a `pulumi stack export`'s per-resource
	// Outputs map for Pulumi input (see pkg/parser/pulumi.go). Both only
	// know these for a resource that already exists: a Terraform plan's
	// planned_values, or a Pulumi resource with no Outputs yet, leaves
	// "id"/"arn" unknown (and thus absent here) for a brand-new resource
	// being created for the first time, so an empty ResourceID doubles as
	// "this resource doesn't exist yet" with no separate flag needed.
	// CloudFormation input never populates this: a plain template has no
	// post-apply state to read a physical ID from at all (unlike a
	// Terraform plan/state or a Pulumi stack export, both already
	// deployment-aware formats), and this tool makes no live
	// `describe-stacks` call to fetch one. Used by pkg/usage (the Roots-only
	// --with-usage flag) to correlate a resource with its real CloudWatch
	// metrics (EC2 InstanceId / RDS DBInstanceIdentifier dimension) — see
	// pkg/usage/cloudwatch.go.
	ResourceID string `yaml:"resource_id,omitempty" json:"resource_id,omitempty"`
	ARN        string `yaml:"arn,omitempty" json:"arn,omitempty"`

	// Address is the resource's full Terraform address
	// ("module.x.aws_lambda_function.api[0]") — populated automatically
	// for Terraform plan/state input (see pkg/parser/parser.go's
	// buildResourceTree, which already computes this for module-path
	// grouping but never copied it onto the model until now). Used by
	// pkg/usagefile (the --usage file overlay) to match a usage-file entry
	// to the right resource; empty for every non-Terraform input format,
	// same as ResourceID/ARN.
	Address string `yaml:"-" json:"address,omitempty"`

	// MonthlyUsageQuantity/LambdaAvgDurationMs/LambdaMemoryMB are real
	// inputs for resources AWS bills purely by request/GB/event, with no
	// fixed capacity charge at all (lambda_function, sqs, sns,
	// api_gateway, cloudfront(_distribution), guardduty, securityhub,
	// config, cloudtrail, kinesis_firehose) — see
	// cost.PriceCatalog.UsageBasedMonthly, which uses them instead of a
	// flat assumed-volume figure. MonthlyUsageQuantity is generic across
	// every one of those types (its unit depends on Type: requests for
	// lambda_function/sqs/sns/api_gateway, GB for
	// cloudfront(_distribution)/kinesis_firehose, events for guardduty/
	// cloudtrail, checks for securityhub, config items for config) —
	// populated from a --usage file (pkg/usagefile) or, for Lambda only,
	// --with-usage's live CloudWatch Invocations data (Roots). Zero means
	// "no override" — the tool falls back to its documented assumed
	// volume, exactly as before these fields existed.
	//
	// LambdaAvgDurationMs is Lambda-specific (AWS bills Lambda by memory ×
	// duration, not request count alone) — same override sources as
	// MonthlyUsageQuantity. LambdaMemoryMB is different in kind: it's
	// always a real, already-declared Terraform attribute
	// ("memory_size"), never a guess or a --usage override, so it's
	// populated automatically for Terraform input with no flag needed.
	MonthlyUsageQuantity float64 `yaml:"monthly_usage_quantity,omitempty" json:"monthly_usage_quantity,omitempty"`
	LambdaAvgDurationMs  float64 `yaml:"lambda_avg_duration_ms,omitempty" json:"lambda_avg_duration_ms,omitempty"`
	LambdaMemoryMB       int     `yaml:"lambda_memory_mb,omitempty" json:"lambda_memory_mb,omitempty"`
	// MonthlyUsageQuantityStdDev is MonthlyUsageQuantity's real, measured
	// day-to-day variance (population standard deviation, same unit and
	// monthly-equivalent scaling as MonthlyUsageQuantity itself) — see
	// usage.Stats.MonthlyUsageQuantityStdDev, its only source. Deliberately
	// `yaml:"-"`: unlike MonthlyUsageQuantity, which a hand-written --usage
	// file CAN declare (a stated assumption), a standard deviation is not
	// something a user types by hand — it only ever comes from
	// --with-usage's real CloudWatch measurement, never a declared
	// assumption. 0 means "no variance measured" (no --with-usage, or too
	// few daily datapoints) — see cost.PriceCatalog.UsageBasedMonthlyRange,
	// which never treats 0 here as "confirmed steady."
	MonthlyUsageQuantityStdDev float64 `yaml:"-" json:"monthly_usage_quantity_stddev,omitempty"`
	// LambdaArchitecture is a lambda_function's declared "architectures"
	// (Terraform)/"Architectures" (CloudFormation)/"architectures" (Pulumi)
	// value — "x86_64" or "arm64". Always real, same posture as
	// LambdaMemoryMB: it's a plain declared attribute, never a guess.
	// Empty means "not declared", which every one of these IaC tools
	// defaults to "x86_64" (confirmed against the aws_lambda_function
	// provider schema and the CloudFormation/Pulumi resource docs), so
	// callers should treat "" the same as "x86_64" rather than as unknown.
	LambdaArchitecture string `yaml:"lambda_architecture,omitempty" json:"lambda_architecture,omitempty"`
	// ECSCPUArchitecture/ECSOperatingSystemFamily are an ecs_task_definition's
	// real declared "runtime_platform.cpu_architecture"/"operating_system_
	// family" (Terraform)/"RuntimePlatform.CpuArchitecture"/
	// "OperatingSystemFamily" (CloudFormation)/"runtimePlatform.
	// cpuArchitecture"/"operatingSystemFamily" (Pulumi) — "X86_64"/"ARM64"
	// and "LINUX"/"WINDOWS_SERVER_*". Same posture as LambdaArchitecture:
	// always a real declared attribute, never a guess. Empty means "not
	// declared", which AWS's own real Fargate default treats as
	// "X86_64"/"LINUX". For aws_ecs_service (Terraform only), these are
	// inherited from its resolved task definition via the same
	// PodVCPU/PodMemoryGB cross-reference — see
	// pkg/parser.resolveTaskDefinitionFargateSize.
	ECSCPUArchitecture       string `yaml:"ecs_cpu_architecture,omitempty" json:"ecs_cpu_architecture,omitempty"`
	ECSOperatingSystemFamily string `yaml:"ecs_operating_system_family,omitempty" json:"ecs_operating_system_family,omitempty"`
	// ECSClusterName/ECSServiceName are an aws_ecs_service's real declared
	// cluster (short name — extracted from an ARN if the attribute is one)
	// and service name: the exact AWS/ECS CloudWatch dimensions
	// (ClusterName + ServiceName) its CPUUtilization/MemoryUtilization
	// metrics publish under. Both are statically declared, so they're
	// populated whether or not the service has been applied yet; pkg/usage
	// still only queries a service that also carries a ResourceID (applied).
	// Consumed by pkg/finops.ruleFargateOverProvisioned (--with-usage).
	ECSClusterName string `yaml:"ecs_cluster_name,omitempty" json:"ecs_cluster_name,omitempty"`
	ECSServiceName string `yaml:"ecs_service_name,omitempty" json:"ecs_service_name,omitempty"`
	// ECSEC2LaunchType is true when an ecs_service's real declared
	// launch_type is "EC2" or "EXTERNAL" — ECS on an EC2/external capacity
	// pool has NO per-task charge (you pay only for the EC2 instances,
	// which this tool prices separately as an ASG / aws_instance fleet), so
	// pkg/cost prices the service line at $0 rather than the flat
	// Fargate-derived assumed baseline.
	ECSEC2LaunchType bool `yaml:"ecs_ec2_launch_type,omitempty" json:"ecs_ec2_launch_type,omitempty"`
	// ECSFargateSpot is true when an ecs_service's capacity provider
	// strategy names FARGATE_SPOT. AWS's price list publishes no Fargate
	// Spot rate (AmazonECS has OnDemand terms only), so those tasks are
	// priced at the on-demand Fargate rate and pkg/cost discloses it.
	ECSFargateSpot bool `yaml:"ecs_fargate_spot,omitempty" json:"ecs_fargate_spot,omitempty"`
	// LambdaEphemeralStorageMB is a lambda_function's real declared
	// ephemeral_storage.size (Terraform)/EphemeralStorage.Size
	// (CloudFormation)/ephemeralStorage.size (Pulumi) — always a plain
	// declared attribute, same posture as LambdaMemoryMB/LambdaArchitecture,
	// never a guess. AWS's own real default when unset is 512MB, which is
	// also the free-tier allocation (see pkg/cost.UsageBasedMonthly's
	// "lambda_function" case for how only the amount above 512MB is
	// billed) — 0 here means "not declared", to be treated as 512, not as
	// "no ephemeral storage at all".
	LambdaEphemeralStorageMB int `yaml:"lambda_ephemeral_storage_mb,omitempty" json:"lambda_ephemeral_storage_mb,omitempty"`
	// DataSyncTaskMode is a "datasync_task" resource's real declared
	// task_mode ("BASIC", Terraform's own default, or "ENHANCED") — Basic
	// is priced from MonthlyUsageQuantity (GB copied) same as the other
	// usage-based types above; Enhanced adds a separate real per-task-
	// execution charge this tool doesn't have a usage input for yet, so
	// it's deliberately left unpriced rather than approximated (see
	// cost.PriceCatalog.HourlyRate's "datasync_task" case).
	DataSyncTaskMode string `yaml:"datasync_task_mode,omitempty" json:"datasync_task_mode,omitempty"`

	// WorkspacesRunningMode is an "aws_workspaces_workspace"'s
	// workspace_properties.running_mode ("ALWAYS_ON" or "AUTO_STOP" —
	// Terraform's own real schema default is ALWAYS_ON, confirmed from the
	// provider source, not assumed). InstanceType carries the sibling
	// compute_type_name attribute (e.g. "VALUE", "GRAPHICS_G6_4XLARGE"),
	// same reuse pattern as every other "InstanceType carries a
	// non-EC2-instance-type enum" case in this codebase — see
	// cost.PriceCatalog.HourlyRate's "lightsail_database" case's InstanceType reuse.
	WorkspacesRunningMode string `yaml:"workspaces_running_mode,omitempty" json:"workspaces_running_mode,omitempty"`

	// CodeBuild Fleet ("codebuild_fleet") reserved-capacity pricing is a
	// genuine 3-way branch on InstanceType (reused for compute_type, e.g.
	// "BUILD_GENERAL1_MEDIUM"/"CUSTOM_INSTANCE_TYPE"/
	// "ATTRIBUTE_BASED_COMPUTE" — see cost.PriceCatalog.HourlyRate's
	// "codebuild_fleet" case): CodeBuildFleetEnvironmentType (always
	// required, e.g. "LINUX_CONTAINER"/"ARM_EC2"/"MAC_ARM") selects which
	// OS/architecture family applies for the BUILD_GENERAL1_*/
	// ATTRIBUTE_BASED_COMPUTE branches; CodeBuildFleetInstanceType is the
	// real EC2 instance type (compute_configuration.instance_type, e.g.
	// "r7a.48xlarge") only meaningful for CUSTOM_INSTANCE_TYPE;
	// CodeBuildFleetVCPU/CodeBuildFleetMemoryGiB/CodeBuildFleetMachineType
	// (compute_configuration.{vcpu,memory,machine_type}) are only
	// meaningful for ATTRIBUTE_BASED_COMPUTE, where AWS itself resolves
	// them to the cheapest real instance shape satisfying both minimums —
	// see pkg/pricing's codebuildFleetAttributeBasedHourlyPrices doc
	// comment for the real confirmed shape table this replicates. Count
	// (generic, already used by several other resource types) carries
	// base_capacity, the real declared machine count.
	CodeBuildFleetEnvironmentType string `yaml:"codebuild_fleet_environment_type,omitempty" json:"codebuild_fleet_environment_type,omitempty"`
	CodeBuildFleetInstanceType    string `yaml:"codebuild_fleet_instance_type,omitempty" json:"codebuild_fleet_instance_type,omitempty"`
	CodeBuildFleetVCPU            int    `yaml:"codebuild_fleet_vcpu,omitempty" json:"codebuild_fleet_vcpu,omitempty"`
	CodeBuildFleetMemoryGiB       int    `yaml:"codebuild_fleet_memory_gib,omitempty" json:"codebuild_fleet_memory_gib,omitempty"`
	CodeBuildFleetMachineType     string `yaml:"codebuild_fleet_machine_type,omitempty" json:"codebuild_fleet_machine_type,omitempty"`

	// BatchComputeEnvironmentType is aws_batch_compute_environment's real
	// declared compute_resources.type ("EC2", "SPOT", "FARGATE", or
	// "FARGATE_SPOT"). Only "EC2" is priced today — see
	// pkg/cost.PriceCatalog.HourlyRate's "batch_compute_environment" case
	// for why SPOT/FARGATE/FARGATE_SPOT stay unpriced (SPOT needs a live
	// DescribeSpotPriceHistory call this project has no access to; Fargate
	// has no real per-task vCPU/memory breakdown in this resource's schema
	// to size against). InstanceType carries the real declared
	// instance_type (empty when it's literally "optimal", Batch's own
	// shorthand for "let Batch choose" — deliberately left unresolved
	// rather than guessed). MinCapacity carries compute_resources.min_vcpus
	// — the total vCPU floor AWS Batch always maintains, across all
	// instances (not an instance count, unlike AutoScalingMin/Max
	// elsewhere), which pricing converts to an instance count via a real
	// per-instance-type vCPU count. BatchDesiredVCPU carries desired_vcpus
	// for the JSON export only — it is NOT priced: AWS Batch scales it
	// between min and max on job-queue demand and returns it to min_vcpus
	// when the queue drains, so it's a transient hint, not a billable
	// floor.
	BatchComputeEnvironmentType string  `yaml:"batch_compute_environment_type,omitempty" json:"batch_compute_environment_type,omitempty"`
	BatchDesiredVCPU            float64 `yaml:"batch_desired_vcpu,omitempty" json:"batch_desired_vcpu,omitempty"`

	// SageMakerAppInstanceType is "aws_sagemaker_app"'s
	// resource_spec.instance_type — InstanceType itself carries app_type
	// (e.g. "KernelGateway", "TensorBoard"), so this real ml.* instance
	// type needs its own field. Only meaningful for the app_types that are
	// actually priced per-instance-type; see
	// cost.PriceCatalog.HourlyRate's "sagemaker_app" case and
	// pkg/pricing.sagemakerAppUsagetypeBucketToAppType's doc comment for
	// which app_types those are and why the rest (JupyterServer,
	// DetailedProfiler unpriced; TensorBoard fixed-size; Canvas session-
	// based) don't read this field at all.
	SageMakerAppInstanceType string `yaml:"sagemaker_app_instance_type,omitempty" json:"sagemaker_app_instance_type,omitempty"`

	// MediaConvertPricingPlan is "aws_media_convert_queue"'s pricing_plan
	// ("ON_DEMAND" or "RESERVED" — Terraform's own real default is
	// ON_DEMAND). Count is reused to carry
	// reservation_plan_settings.reserved_slots — see
	// cost.PriceCatalog.HourlyRate's "media_convert_queue" case for why
	// only RESERVED queues get priced.
	MediaConvertPricingPlan string `yaml:"media_convert_pricing_plan,omitempty" json:"media_convert_pricing_plan,omitempty"`

	// VPNTunnelBandwidth is a "vpn_connection"'s real declared
	// tunnel_bandwidth (Terraform)/TunnelBandwidth (CloudFormation)/
	// tunnelBandwidth (Pulumi) — "standard" (1.25 Gbps, AWS's own real
	// default) or "large" (5 Gbps, a genuinely separate, ~12x pricier SKU —
	// see pkg/pricing.vpnConnectionLargeBandwidthHourly's doc comment).
	// Empty means "not declared", treated the same as "standard".
	VPNTunnelBandwidth string `yaml:"vpn_tunnel_bandwidth,omitempty" json:"vpn_tunnel_bandwidth,omitempty"`

	// BackupVaultProtectedResourceType/BackupVaultStorageTier are
	// "backup_vault"'s real protected resource type ("aurora_dsql"/
	// "dynamodb"/"efs"/"eks"/"s3"/"sap_hana"/"timestream"/"vmware", or the
	// backup appliance's "vmware_vm"/"mssql_database"/"oracledb_database"/
	// "nas_filesystem"/"server_filesystem" — the
	// only resource types AWS Backup bills through its own per-GB storage
	// path; others like EBS/RDS are billed through their native snapshot
	// pricing instead) and storage tier ("warm", AWS's real default, or
	// "cold"). Neither is derivable from a backup_vault's own IaC
	// declaration (a vault names no resources of its own — that's
	// backup_plan/backup_selection's job, and even that doesn't give a real
	// stored-GB figure) — both are --usage-file-only, same posture as
	// MonthlyUsageQuantity. See pkg/cost.PriceCatalog.UsageBasedMonthly's
	// "backup_vault" case for the full reasoning.
	BackupVaultProtectedResourceType string `yaml:"backup_vault_protected_resource_type,omitempty" json:"backup_vault_protected_resource_type,omitempty"`
	BackupVaultStorageTier           string `yaml:"backup_vault_storage_tier,omitempty" json:"backup_vault_storage_tier,omitempty"`
	// BackupApplianceNodes, BackupApplianceMonthlySnapshots,
	// BackupApplianceLogBackupRecoveryPointHours and
	// BackupApplianceCopyToApplianceGB are the backup appliance's (AWS
	// Backup for on-premises and self-managed workloads) billed counts
	// beyond vault storage: appliance nodes (a per-node monthly fee, billed
	// per appliance, so declared on one vault only), local snapshots per
	// month (a fixed fee each), local log-backup recovery-point-hours per
	// month (MSSQL/Oracle) and GB copied from a vault back to the appliance
	// per month (incremental; copying to a vault is free).
	// --usage-file-only, like the two fields above.
	BackupApplianceNodes                       int     `yaml:"backup_appliance_nodes,omitempty" json:"backup_appliance_nodes,omitempty"`
	BackupApplianceMonthlySnapshots            float64 `yaml:"backup_appliance_monthly_snapshots,omitempty" json:"backup_appliance_monthly_snapshots,omitempty"`
	BackupApplianceLogBackupRecoveryPointHours float64 `yaml:"backup_appliance_log_backup_recovery_point_hours,omitempty" json:"backup_appliance_log_backup_recovery_point_hours,omitempty"`
	BackupApplianceCopyToApplianceGB           float64 `yaml:"backup_appliance_copy_to_appliance_gb,omitempty" json:"backup_appliance_copy_to_appliance_gb,omitempty"`

	// MediaLive channel ("medialive_channel") pricing has two real,
	// separately-billed components: the channel's own input ingestion
	// rate, and one rate per configured video output — see
	// cost.PriceCatalog.HourlyRate's "medialive_channel"/
	// "medialive_channel_output" cases. Each output becomes a synthetic
	// Children entry (Type "medialive_channel_output") rather than a
	// slice field here, reusing this codebase's existing
	// parent-plus-priced-children mechanism (see pkg/cost.calculator's
	// recursive Breakdown summing) — the real number of outputs is
	// unbounded and each needs several fields of its own, which doesn't
	// fit this struct's flat-scalar convention the way a fixed, small
	// tuple would.
	//
	// MediaLiveChannelClass is channel_class ("STANDARD" or
	// "SINGLE_PIPELINE"), copied onto every output child too — both the
	// input and every output's real rate depend on it (a redundant
	// second pipeline doubles the rate, already baked into the fetched
	// rate itself, not something this tool multiplies by 2 again).
	// MediaLiveInputCodec/MediaLiveInputResolution/MediaLiveInputMaxBitrate
	// are input_specification's three real fields, only meaningful on the
	// parent channel resource, not its output children.
	MediaLiveChannelClass    string `yaml:"medialive_channel_class,omitempty" json:"medialive_channel_class,omitempty"`
	MediaLiveInputCodec      string `yaml:"medialive_input_codec,omitempty" json:"medialive_input_codec,omitempty"`
	MediaLiveInputResolution string `yaml:"medialive_input_resolution,omitempty" json:"medialive_input_resolution,omitempty"`
	MediaLiveInputMaxBitrate string `yaml:"medialive_input_max_bitrate,omitempty" json:"medialive_input_max_bitrate,omitempty"`

	// MediaLiveOutputWidth/MediaLiveOutputHeight/MediaLiveOutputBitrateBps/
	// MediaLiveOutputFramerate/MediaLiveOutputQualityLevel are only
	// meaningful on a "medialive_channel_output" child resource — real
	// declared values read from one video_descriptions[] entry's own
	// fields (width/height in pixels, codec_settings.{h264,h265}_settings.
	// bitrate in bits/second, framerate computed from the real declared
	// framerate_numerator/framerate_denominator, quality_level only
	// meaningful for the AVC/h264_settings codec — HEVC/h265_settings has
	// no equivalent field, real bulk data confirms it only ever bills at
	// one quality tier). InstanceType is reused to carry the output's
	// codec ("avc"/"hevc" — video_description_name's referenced
	// codec_settings oneof key, lowercased like every other InstanceType
	// reuse in this codebase).
	MediaLiveOutputWidth        int     `yaml:"medialive_output_width,omitempty" json:"medialive_output_width,omitempty"`
	MediaLiveOutputHeight       int     `yaml:"medialive_output_height,omitempty" json:"medialive_output_height,omitempty"`
	MediaLiveOutputBitrateBps   int     `yaml:"medialive_output_bitrate_bps,omitempty" json:"medialive_output_bitrate_bps,omitempty"`
	MediaLiveOutputFramerate    float64 `yaml:"medialive_output_framerate,omitempty" json:"medialive_output_framerate,omitempty"`
	MediaLiveOutputQualityLevel string  `yaml:"medialive_output_quality_level,omitempty" json:"medialive_output_quality_level,omitempty"`

	// APIGatewayType/APIGatewayName distinguish an "api_gateway" resource's
	// real underlying API Gateway version — "REST" (aws_api_gateway_rest_api)
	// or "HTTP" (aws_apigatewayv2_api). Priced with genuinely different real
	// per-request rates (confirmed against the real bulk offer file: HTTP
	// API's "ApiGatewayHttpRequest" usagetype is ~3.5x cheaper than REST
	// API's "ApiGatewayRequest" — $1.00/million vs $3.50/million requests in
	// us-east-1) — see cost.PriceCatalog.UsageBasedMonthly's "api_gateway"
	// case, which redirects to the "api_gateway_http" rate key
	// (pkg/pricing's apiGatewayHttpPerRequest) for HTTP APIs instead of the
	// REST rate every "api_gateway" resource used to get regardless of type.
	// AWS's real CloudWatch metrics for the two also use genuinely
	// different dimensions: REST APIs scope by ApiName (the resource's own
	// declared "name" property — NOT its Terraform id/ResourceID, which is
	// a separate opaque API ID CloudWatch doesn't recognize as ApiName),
	// HTTP APIs scope by ApiId (which Terraform's id/ResourceID already
	// is). APIGatewayName is only ever populated for REST APIs; HTTP APIs
	// use ResourceID directly, same as every other supported type.
	APIGatewayType string `yaml:"api_gateway_type,omitempty" json:"api_gateway_type,omitempty"`
	APIGatewayName string `yaml:"api_gateway_name,omitempty" json:"api_gateway_name,omitempty"`

	// APIGatewayLambdaProxySimpleTarget is an "api_gateway" resource's real,
	// positively-confirmed single Lambda backend's declared function_name —
	// populated only when every one of these is independently confirmed
	// from the declared infrastructure itself (never guessed when any check
	// is merely inconclusive, per this project's standing "never guess"
	// rule):
	//   - every integration on this API (aws_api_gateway_integration's
	//     "type" / aws_apigatewayv2_integration's "integration_type") is
	//     "AWS_PROXY" (a simple Lambda proxy pass-through, not a custom
	//     request/response mapping) and targets the SAME single Lambda
	//     function — a mixed-backend or custom-mapping API is never
	//     populated;
	//   - a real aws_lambda_permission grants that same Lambda's invocation
	//     to principal "apigateway.amazonaws.com" with source_arn scoped to
	//     this same API (without it AWS would reject every real invocation
	//     at runtime, so its absence means this isn't really wired up);
	//   - no method/route on this API declares a non-"NONE" authorization
	//     (a custom Lambda/Cognito authorizer or IAM auth — none of which a
	//     Function URL identically replicates) and no
	//     aws_api_gateway_authorizer/aws_apigatewayv2_authorizer resource
	//     references this API at all;
	//   - the whole infrastructure has no aws_api_gateway_usage_plan (API
	//     keys/throttling), aws_api_gateway_domain_name/
	//     aws_apigatewayv2_domain_name (custom domain), or
	//     aws_wafv2_web_acl_association resource anywhere — checked
	//     infrastructure-wide rather than precisely correlated to just this
	//     API, a deliberately coarser (never-a-false-positive, occasionally
	//     a missed opportunity) simplification documented here rather than
	//     silently assumed away.
	// See pkg/finops's ruleLambdaFunctionURLInsteadOfAPIGateway and
	// pkg/parser's apiGatewayLambdaProxyTargets (Terraform),
	// cfnAPIGatewayLambdaProxyTargets (CloudFormation), and
	// pulumiAPIGatewayLambdaProxyTargets (Pulumi) for exactly how each
	// input format confirms this. Empty means "not confirmed" — either
	// genuinely not a simple single-Lambda proxy, or (Pulumi/older
	// CloudFormation without Fn::GetAtt-resolvable references) this input
	// format couldn't confirm it either way.
	APIGatewayLambdaProxySimpleTarget string `yaml:"-" json:"api_gateway_lambda_proxy_simple_target,omitempty"`

	// KinesisVideoStreamName/KinesisVideoRetentionHours are a
	// "kinesis_video_stream" resource's real declared "name" (CloudWatch's
	// StreamName dimension needs this, not ResourceID/id — which Terraform
	// sets to the stream's ARN, a different string) and
	// data_retention_in_hours (always real, Terraform-declared, no
	// override needed — same "always real, no extra step" posture as
	// Lambda's LambdaMemoryMB). Only ingestion (real per-GB rate ×
	// MonthlyUsageQuantity, itself sourced from real CloudWatch
	// PutMedia.IncomingBytes data or a --usage file) and storage (derived
	// from the ingestion rate × retention hours, not a separate usage
	// input) are priced — consumption ("GetMedia") is deliberately NOT
	// modeled: AWS bills it at 4+ different rates depending on which
	// specific read API is used (GetMedia/GetMediaForFragmentList/HLS/
	// DASH/GetClip), and nothing in a declared aws_kinesis_video_stream
	// says which one an application actually uses — approximating with
	// one of those rates would risk a confidently-wrong number. See
	// cost.PriceCatalog.UsageBasedMonthly's "kinesis_video_stream" case.
	KinesisVideoStreamName     string `yaml:"kinesis_video_stream_name,omitempty" json:"kinesis_video_stream_name,omitempty"`
	KinesisVideoRetentionHours int    `yaml:"kinesis_video_retention_hours,omitempty" json:"kinesis_video_retention_hours,omitempty"`

	// AuroraDSQLStorageGB is an "aurora_dsql_cluster" resource's real
	// current storage size — unlike every other usage input on this
	// struct, it's a live snapshot (CloudWatch's ClusterStorageSize
	// metric), not a monthly flow rate, and has no --usage-file
	// equivalent (there's no meaningful way to "declare" a not-yet-
	// existing cluster's future storage size the way you can declare
	// expected monthly traffic) — --with-usage (Roots) only. Aurora DSQL's
	// compute side (real DPU consumption) reuses the generic
	// MonthlyUsageQuantity field via the standard usageBasedNonLambdaRates
	// path; this field is purely additive on top of that, see
	// cost.PriceCatalog.UsageBasedMonthly's "aurora_dsql_cluster" case.
	AuroraDSQLStorageGB float64 `yaml:"aurora_dsql_storage_gb,omitempty" json:"aurora_dsql_storage_gb,omitempty"`

	// Engine is a database resource's real declared engine (e.g.
	// aws_rds_cluster's "engine" — "aurora"/"aurora-mysql"/
	// "aurora-postgresql", or "mysql"/"postgres" for the non-Aurora
	// "Multi-AZ DB cluster" variant that same resource can also model).
	// Only consumed today to gate AuroraStorageGB's real per-GB storage
	// rate to actual Aurora engines — a plain mysql/postgres Multi-AZ DB
	// cluster bills storage under ordinary EBS-style rates, not Aurora's
	// SKU, so applying Aurora's rate there would be a confident wrong
	// number rather than an honest gap.
	Engine string `yaml:"engine,omitempty" json:"engine,omitempty"`
	// DBEngineVersion is an RDS / Aurora / ElastiCache resource's declared
	// engine_version ("5.7.44", "13.9", "5.7.mysql_aurora.2.11.2", "5.0.6").
	// Aurora cluster instances and read replicas inherit it from their
	// cluster / source. Empty = AWS's default version, which is always one
	// under standard support. Drives the Extended Support surcharge.
	DBEngineVersion string `yaml:"db_engine_version,omitempty" json:"db_engine_version,omitempty"`
	// DBExtendedSupportDisabled is engine_lifecycle_support =
	// "open-source-rds-extended-support-disabled": no Extended Support
	// charge (AWS upgrades the database instead).
	DBExtendedSupportDisabled bool `yaml:"db_extended_support_disabled,omitempty" json:"db_extended_support_disabled,omitempty"`

	// AuroraStorageGB is an "rds_cluster" (aws_rds_cluster) resource's
	// real current storage size — same live-snapshot, --with-usage-only
	// posture as AuroraDSQLStorageGB above (Aurora's real Terraform schema
	// has no static size attribute at all; storage auto-scales). Purely
	// additive on top of the cluster's existing compute pricing (flat
	// instance rate or Serverless ACU) — see
	// cost.PriceCatalog.HourlyRate's "rds_cluster" case for how the real
	// per-GB rate (standard vs "aurora-iopt1" I/O-Optimized, keyed off
	// VolumeType reused from storage_type) is applied.
	AuroraStorageGB float64 `yaml:"aurora_storage_gb,omitempty" json:"aurora_storage_gb,omitempty"`

	// PublicIPv4 is an "ec2" resource's real declared
	// associate_public_ip_address — AWS has billed every public IPv4
	// address, Elastic or plain auto-assigned, at the same rate since Feb
	// 2024 (see the "eip" case's doc comment in
	// cost.PriceCatalog.HourlyRate), so this reuses that same rate rather
	// than a separate fetch.
	PublicIPv4 bool `yaml:"public_ipv4,omitempty" json:"public_ipv4,omitempty"`

	// PublicIPv4Count is how many public IPv4 addresses AWS assigns to each
	// unit of a load balancer (one per enabled Availability Zone when it is
	// internet-facing), an ECS task (assign_public_ip) or an RDS instance
	// (publicly_accessible). They are billed like any other public address and
	// appear nowhere else in the configuration. Zero when it can't be told.
	PublicIPv4Count int `yaml:"public_ipv4_count,omitempty" json:"public_ipv4_count,omitempty"`

	// ScheduledHours is true when HoursPerMonth was read from the start/stop
	// schedule the same configuration declares (pkg/parser/stop_schedule.go),
	// so the report can say where the figure comes from.
	ScheduledHours bool `yaml:"scheduled_hours,omitempty" json:"scheduled_hours,omitempty"`

	// EC2Stopped is true when an "ec2" resource's real declared instance_state
	// is "stopped" or "stopping" (Terraform aws_instance.instance_state /
	// Pulumi aws:ec2/instance:Instance's instanceState output). A stopped
	// instance bills AWS $0 for compute -- only its EBS volumes (and any
	// explicit Elastic IP, a separate aws_eip resource) keep accruing; the
	// auto-assigned public IPv4 address is released on stop. Pricing a
	// stopped instance at the full running compute rate is a confirmed
	// overcharge, common in real dev/test tfstate scans. CloudFormation has
	// no post-apply state concept, so this only comes from Terraform state /
	// Pulumi state, never a CFN template.
	EC2Stopped bool `yaml:"ec2_stopped,omitempty" json:"ec2_stopped,omitempty"`

	// SpotMarket is true when an "ec2" resource is Spot-market capacity:
	// aws_instance with instance_market_options { market_type = "spot" }, a
	// standalone aws_spot_instance_request, or an aws_eks_node_group /
	// aws_eks_cluster nodegroup with capacity_type = "SPOT" (and the CFN /
	// Pulumi equivalents). AWS bills these at the live per-AZ Spot price,
	// which varies continuously and is not in the price catalog, so
	// cost.PriceCatalog.HourlyRate leaves them unpriced rather than billing
	// the ~2-3x-higher on-demand rate — see that "ec2" case and
	// model.Resource.BatchComputeEnvironmentType (the same posture for AWS
	// Batch SPOT). --with-usage still surfaces a live Spot quote in the
	// recommendations.
	SpotMarket bool `yaml:"spot_market,omitempty" json:"spot_market,omitempty"`

	// SpotHourlyRate is a live, moment-specific per-hour USD Spot price for
	// this instance type, fetched by --with-usage from
	// ec2:DescribeSpotPriceHistory (the Linux/UNIX product description, most
	// recent entry across AZs — see pkg/usage.FetchSpotPrices). It is only
	// ever set on a SpotMarket resource, and only under --with-usage with Roots
	// + credentials; 0 means "no live quote available" (Free, no credentials,
	// call failed, or AWS has no recent Spot history for this type in the
	// region). When > 0, cost.PriceCatalog.HourlyRate prices the compute line
	// at this rate instead of leaving it unpriced; storage/IPv4/data-transfer
	// lines still bill at their on-demand rates (Spot only discounts compute).
	// Not persisted to this tool's own YAML/JSON schema — it is a transient
	// live measurement, not a declared property, the same reason usage.Stats
	// overrides aren't round-tripped.
	SpotHourlyRate float64 `yaml:"-" json:"-"`

	// WAFRuleCount is an "waf_web_acl" resource's real declared rule count
	// (Terraform's repeated "rule" block / CloudFormation's "Rules"
	// property / Pulumi's "rules" input) — each one is a real, separate
	// $1/mo AWS surcharge on top of the flat per-Web-ACL fee, not folded
	// into it. See cost.PriceCatalog.HourlyRate's "waf_web_acl" handling.
	WAFRuleCount int `yaml:"waf_rule_count,omitempty" json:"waf_rule_count,omitempty"`

	// KinesisFirehoseSourceType/KinesisFirehoseStreamName distinguish a
	// "kinesis_firehose" resource's real declared data source — ""
	// (Direct PUT, the default when neither block below is set), "KDS"
	// (a kinesis_source_configuration block is present), or "MSK" (a
	// msk_source_configuration block is present). This is a real pricing
	// fork, not just a --with-usage nicety: AWS does NOT separately
	// charge Firehose for ingestion when the source is Kinesis Data
	// Streams — that data is already billed via the source KDS stream —
	// so a KDS-sourced Firehose must price its own ingestion at exactly
	// $0, not the flat assumed-volume heuristic every other Firehose
	// stream gets (see cost.PriceCatalog.HourlyRate's "kinesis_firehose"
	// case; this was a real pre-existing pricing bug this field fixes,
	// not just new --with-usage coverage). MSK-sourced Firehose does bill
	// its own separate real rate, but isn't (yet) distinguished from
	// Direct-PUT's rate — a smaller, rarer-in-practice gap left as-is
	// rather than approximated. KinesisFirehoseStreamName is the real
	// declared "name" (CloudWatch's DeliveryStreamName dimension needs
	// this specifically; Terraform's own docs don't expose a plain "id"
	// distinct from name for this resource, so it's captured directly
	// rather than assumed to equal ResourceID).
	KinesisFirehoseSourceType string `yaml:"kinesis_firehose_source_type,omitempty" json:"kinesis_firehose_source_type,omitempty"`
	KinesisFirehoseStreamName string `yaml:"kinesis_firehose_stream_name,omitempty" json:"kinesis_firehose_stream_name,omitempty"`

	// SQSQueueName is an "sqs" resource's real declared "name" — Terraform's
	// own id/ResourceID for aws_sqs_queue is the queue's URL, not its
	// name, so CloudWatch's QueueName dimension needs this captured
	// separately (same pattern as KinesisFirehoseStreamName above).
	// --with-usage's real NumberOfMessagesSent has a known imprecision,
	// documented rather than hidden: AWS bills SQS per API *request*, not
	// per message — a single SendMessageBatch call carrying 10 messages
	// is 1 billable request but shows as 10 in this metric. For
	// applications that send/receive one message at a time (no batching),
	// this metric is exactly correct; for batching applications it
	// overstates real cost. Still a real, measured number, not an
	// invented one — just an imperfect proxy for the literal billing
	// unit, unlike every other --with-usage metric in this codebase.
	SQSQueueName string `yaml:"sqs_queue_name,omitempty" json:"sqs_queue_name,omitempty"`
	// SNSTopicName is an "sns" resource's real declared "name" —
	// Terraform's own id/ResourceID for aws_sns_topic is the topic's ARN,
	// not its name, so CloudWatch's TopicName dimension needs this
	// captured separately (same pattern as SQSQueueName above).
	SNSTopicName string `yaml:"sns_topic_name,omitempty" json:"sns_topic_name,omitempty"`
	// GuardDutyAccountID is a "guardduty" resource's real declared/
	// computed "account_id" — GuardDuty's real CloudWatch metrics have no
	// per-detector dimension at all (GuardDuty allows only one detector
	// per account per region), so AWS scopes them by AccountId instead.
	GuardDutyAccountID string `yaml:"guardduty_account_id,omitempty" json:"guardduty_account_id,omitempty"`

	// EMRCoreInstanceType/EMRCoreInstanceCount describe an emr_cluster
	// resource's core instance fleet — InstanceType above carries the
	// cluster's master node type instead. Populated from aws_emr_cluster's
	// core_instance_group block (or its CloudFormation/Pulumi equivalents);
	// a cluster configured via the newer instance-fleet API instead of
	// instance groups leaves both zero/empty, same as any other
	// unsupported-shape gap (see pkg/cost.HourlyRate's "emr_cluster" case).
	EMRCoreInstanceType  string `yaml:"emr_core_instance_type,omitempty" json:"emr_core_instance_type,omitempty"`
	EMRCoreInstanceCount int    `yaml:"emr_core_instance_count,omitempty" json:"emr_core_instance_count,omitempty"`
	// EMRMasterInstanceCount is master_instance_group.instance_count — AWS
	// only allows 1 (default) or 3, a 3-node group being a real
	// multi-master HA setup where every master is a billed EC2 instance
	// plus EMR's per-instance-hour markup (EMR 5.23.0+). 0/unset means the
	// single-master default.
	EMRMasterInstanceCount int `yaml:"emr_master_instance_count,omitempty" json:"emr_master_instance_count,omitempty"`
	// RDSProxyTargetInstanceClasses is the list of DB instance classes an
	// rds_proxy's targets resolve to (via aws_db_proxy_target →
	// aws_db_instance / aws_rds_cluster + aws_rds_cluster_instance,
	// cross-referenced in the same plan). AWS bills an RDS Proxy at
	// $0.015/vCPU-hour of the summed vCPU of its target instances (minimum
	// 2 vCPU), so pkg/cost sums these classes' vCPU counts rather than
	// assuming a flat 2. Empty (targets not declared in this plan, or a
	// CloudFormation/Pulumi input, which don't build this cross-reference)
	// falls back to the flat 2-vCPU assumed baseline.
	RDSProxyTargetInstanceClasses []string `yaml:"rds_proxy_target_instance_classes,omitempty" json:"rds_proxy_target_instance_classes,omitempty"`
	// MWAAMinWorkers/MWAASchedulers/MWAAMinWebservers are an
	// mwaa_environment's real declared always-on component counts. AWS's
	// environment fee already includes 1 worker + 2 schedulers + 2 web
	// servers; only counts above those baselines bill as separate
	// component-hours (see pkg/cost.HourlyRate's "mwaa_environment" case).
	// 0/unset means the default (1 / 2 / 2), i.e. no extra charge.
	MWAAMinWorkers    int `yaml:"mwaa_min_workers,omitempty" json:"mwaa_min_workers,omitempty"`
	MWAASchedulers    int `yaml:"mwaa_schedulers,omitempty" json:"mwaa_schedulers,omitempty"`
	MWAAMinWebservers int `yaml:"mwaa_min_webservers,omitempty" json:"mwaa_min_webservers,omitempty"`

	// PodVCPU/PodMemoryGB are a "k8s_workload" resource's total declared
	// compute request — summed across every container in the pod spec
	// (init containers excluded, a documented simplification), converted
	// from Kubernetes' own cpu ("500m"/"1") and memory ("512Mi"/"1Gi")
	// quantity notation into vCPU/GB units directly, since that's what AWS
	// Fargate bills in (see pkg/cost.PriceCatalog.HourlyRate's
	// "k8s_workload" case and pkg/cost/fargate_sizes.go's size-snapping).
	// Populated only by a rendered Kubernetes manifest input
	// (pkg/parser/kubernetes.go); zero for every other format.
	PodVCPU     float64 `yaml:"pod_vcpu,omitempty" json:"pod_vcpu,omitempty"`
	PodMemoryGB float64 `yaml:"pod_memory_gb,omitempty" json:"pod_memory_gb,omitempty"`

	// KinesisStreamShardCount/KinesisStreamMode describe a "kinesis_stream"
	// resource's real declared capacity — shard_count is only meaningful
	// for PROVISIONED mode (AWS's real per-shard-hour rate), while
	// ON_DEMAND mode bills a completely different flat per-stream-hour
	// base fee plus per-GB in/out (a separate real rate, confirmed via the
	// bulk offer file's "OnDemand-StreamHour" usagetype) rather than any
	// shard count. KinesisStreamMode empty defaults to PROVISIONED,
	// matching Terraform's own historical default (stream_mode_details is
	// optional; shard_count alone implies the classic provisioned model).
	// See pkg/cost.PriceCatalog.HourlyRate's "kinesis_stream" case.
	KinesisStreamShardCount int    `yaml:"kinesis_stream_shard_count,omitempty" json:"kinesis_stream_shard_count,omitempty"`
	KinesisStreamMode       string `yaml:"kinesis_stream_mode,omitempty" json:"kinesis_stream_mode,omitempty"`
	// KinesisRetentionHours is a "kinesis_stream" resource's real declared
	// retention_period (hours, Terraform's own real default is 24 -- no
	// surcharge until it's raised above that). Only the 24-168h band has a
	// flat, declarable rate (kinesisExtendedRetentionShardHourly,
	// pkg/pricing) -- beyond 168h AWS switches to a usage-based per-GB-stored
	// rate this catalog doesn't model, same "no Terraform attribute
	// expresses real stored bytes" reasoning as everywhere else in this
	// catalog. See pkg/cost.PriceCatalog.HourlyRate's "kinesis_stream" case.
	KinesisRetentionHours int `yaml:"kinesis_retention_hours,omitempty" json:"kinesis_retention_hours,omitempty"`
	// KinesisRetainedGB is a kinesis_stream's declared average GB kept past
	// 24 hours (usage file monthly_retained_gb). Without it the retained GB
	// is derived from the GB written (monthly_gb) and the retention period,
	// assuming a steady write rate, and disclosed.
	KinesisRetainedGB float64 `yaml:"kinesis_retained_gb,omitempty" json:"kinesis_retained_gb,omitempty"`
	// MSKStorageMode is an msk_cluster's declared storage_mode ("LOCAL" or
	// "TIERED"). MSKTieredStoredGB / MSKTieredReadGB are the cluster's
	// average GB in tiered storage and GB read back from it (usage file
	// monthly_tiered_stored_gb / monthly_tiered_read_gb).
	MSKStorageMode    string  `yaml:"msk_storage_mode,omitempty" json:"msk_storage_mode,omitempty"`
	MSKTieredStoredGB float64 `yaml:"msk_tiered_stored_gb,omitempty" json:"msk_tiered_stored_gb,omitempty"`
	MSKTieredReadGB   float64 `yaml:"msk_tiered_read_gb,omitempty" json:"msk_tiered_read_gb,omitempty"`
	// KinesisLongTermReadGB is the GB a PROVISIONED stream's GetRecords
	// consumers read from data older than 7 days (monthly_long_term_read_gb).
	KinesisLongTermReadGB float64 `yaml:"kinesis_long_term_read_gb,omitempty" json:"kinesis_long_term_read_gb,omitempty"`
	// KinesisEFOReadGB is the GB enhanced fan-out consumers read
	// (monthly_efo_read_gb), billed per GB in both capacity modes.
	KinesisEFOReadGB float64 `yaml:"kinesis_efo_read_gb,omitempty" json:"kinesis_efo_read_gb,omitempty"`
	// ReadGB is the monthly GB consumers read (usage file monthly_read_gb):
	// an ON_DEMAND kinesis_stream's GetRecords reads and an
	// msk_serverless_cluster's data out, both billed per GB. The GB written
	// come from MonthlyUsageQuantity (monthly_gb).
	ReadGB float64 `yaml:"read_gb,omitempty" json:"read_gb,omitempty"`
	// NeptuneGraphReplicas is a neptune_analytics_graph's declared
	// replica_count; nil means not declared, AWS's default of 1.
	NeptuneGraphReplicas *int `yaml:"neptune_graph_replicas,omitempty" json:"neptune_graph_replicas,omitempty"`
	// OpenSearchIOPS is an opensearch_domain's declared ebs_options.iops
	// per data node. Only io1 bills it here (every provisioned IOPS, no
	// baseline); gp3's included baseline isn't stated on any AWS page
	// read 2026-12-02, so gp3 IOPS are not priced rather than guessed.
	OpenSearchIOPS int `yaml:"opensearch_iops,omitempty" json:"opensearch_iops,omitempty"`
	// OpenSearchThroughput is an opensearch_domain's declared
	// ebs_options.throughput (MiB/s, gp3 only). Not priced: AWS doesn't
	// publish how much gp3 throughput OpenSearch includes with storage; a
	// declared value is disclosed instead.
	OpenSearchThroughput int `yaml:"opensearch_throughput,omitempty" json:"opensearch_throughput,omitempty"`
	// OpenSearchEngineVersion is an opensearch_domain's (and its master/warm
	// children's) engine version, "OpenSearch_X.Y" or "Elasticsearch_X.Y"
	// (the legacy Elasticsearch resources' bare "X.Y" is normalized to the
	// latter, with AWS's documented default 1.5 when unset). Empty = the
	// latest OpenSearch (AWS's default for the OpenSearch resources). Drives
	// the Extended Support surcharge.
	OpenSearchEngineVersion string `yaml:"opensearch_engine_version,omitempty" json:"opensearch_engine_version,omitempty"`
	// OpenSearchManagedStorageGB is an opensearch_domain's average GB in
	// managed storage (usage file monthly_managed_storage_gb): UltraWarm,
	// cold storage and OR1 remote store data, one rate for the domain.
	OpenSearchManagedStorageGB float64 `yaml:"opensearch_managed_storage_gb,omitempty" json:"opensearch_managed_storage_gb,omitempty"`
	// MSKPartitions is an msk_serverless_cluster's partition count (usage
	// file partitions; topics live in Kafka, not in the IaC), billed per
	// partition-hour.
	MSKPartitions float64 `yaml:"msk_partitions,omitempty" json:"msk_partitions,omitempty"`
	// KinesisPutPayloadUnits is a PROVISIONED "kinesis_stream"'s monthly PUT
	// payload units (usage file monthly_put_payload_units): each record
	// counts one unit per started 25 KB.
	KinesisPutPayloadUnits float64 `yaml:"kinesis_put_payload_units,omitempty" json:"kinesis_put_payload_units,omitempty"`
	// KinesisConsumerShardCount is a "kinesis_stream_consumer" (Enhanced
	// Fan-Out) resource's cross-referenced shard count, resolved from its
	// real declared stream_arn/streamArn against the owning
	// aws_kinesis_stream/aws:kinesis:Stream's own shard_count/shardCount --
	// the consumer resource itself carries no shard count of its own (see
	// pkg/parser's aws_kinesis_stream_consumer case for Terraform,
	// pulumiCrossRefIndex.kinesisStreamShardCount for Pulumi). Round 29:
	// CloudFormation's AWS::Kinesis::StreamConsumer is recognized (the
	// generic type-name fallback never matched it) but this field
	// deliberately stays unresolved there -- its required StreamARN
	// property is only ever reachable via Fn::GetAtt in a real template,
	// which this codebase leaves unresolved project-wide (see
	// cloudformation.go's loadCloudFormationBytes doc comment).
	// KinesisConsumerStream names that stream (its Terraform address, or its
	// Pulumi name), so a what-if on its shards reprices the consumer too.
	KinesisConsumerStream     string `yaml:"kinesis_consumer_stream,omitempty" json:"kinesis_consumer_stream,omitempty"`
	KinesisConsumerShardCount int    `yaml:"kinesis_consumer_shard_count,omitempty" json:"kinesis_consumer_shard_count,omitempty"`

	// ConsumedLCUs is an "alb"/"nlb"/"gwlb" resource's real average
	// consumed LCUs (Load Balancer Capacity Units) — AWS's own billing
	// unit for the traffic-driven half of a load balancer's bill (new/
	// active connections, bandwidth, and for ALB rule evaluations; the
	// real usagetype "LCUUsage", confirmed against the real bulk offer
	// file as a genuinely separate billed dimension from the flat
	// per-hour attachment fee this catalog already prices). Unlike this
	// tool's other usage-based fields, LCU consumption depends 100% on
	// real traffic with no meaningful assumed-baseline default (a
	// near-idle ALB and a saturated one differ by orders of magnitude),
	// so this is only ever set from a --usage file's declared
	// avg_lcus (pkg/usagefile) -- zero (no file, or no entry) leaves
	// pricing exactly as it was before this field existed, never a
	// guessed number.
	ConsumedLCUs float64 `yaml:"consumed_lcus,omitempty" json:"consumed_lcus,omitempty"`

	// ELBDataProcessedGB is an "elb" (Classic Load Balancer) resource's real
	// monthly GB of data processed — Classic ELB predates LCU-based billing
	// (see ConsumedLCUs above, alb/nlb/gwlb-only) and instead bills a real,
	// separate per-GB data-processing rate on top of its own flat per-hour
	// attachment fee (confirmed against the real bulk offer file: usagetype
	// "DataProcessing-Bytes", $0.008/GB in us-east-1 — see
	// pkg/pricing.elbDataProcessedPerGB's doc comment). Same "no meaningful
	// assumed-baseline default" reasoning as ConsumedLCUs: only ever set
	// from a --usage file's declared monthly_data_processed_gb
	// (pkg/usagefile) — zero (no file, or no entry) leaves pricing exactly
	// as it was before this field existed.
	ELBDataProcessedGB float64 `yaml:"elb_data_processed_gb,omitempty" json:"elb_data_processed_gb,omitempty"`

	// CapabilityType is an "eks_capability" resource's real declared "type"
	// (ACK/KRO/ARGOCD) — each has its own distinct real flat
	// per-capability-hour rate (see pkg/cost.HourlyRate's "eks_capability"
	// case).
	CapabilityType string `yaml:"eks_capability_type,omitempty" json:"eks_capability_type,omitempty"`

	// LambdaSnapStartApplyOn is a lambda_function's real declared
	// snap_start.apply_on ("PublishedVersions" is the only value Lambda
	// currently accepts). When set, AWS bills a real, separate GB-second
	// surcharge for keeping the function's initialized snapshot cached —
	// continuous, like Provisioned Concurrency's own GB-second charge (see
	// pkg/cost.PriceCatalog.HourlyRate's post-switch lambda_function
	// block), using this function's own real LambdaMemoryMB rather than an
	// assumed baseline. Only the Cached tier is priced here — the separate
	// per-cold-start Lambda-SnapStart-Restored-GB SKU needs real
	// invocation/restore-count data this tool has no static source for, so
	// it's deliberately left unpriced.
	LambdaSnapStartApplyOn string `yaml:"lambda_snapstart_apply_on,omitempty" json:"lambda_snapstart_apply_on,omitempty"`

	// DeployTimeOnly marks a Lambda that only runs while CloudFormation
	// deploys or deletes the stack: the ServiceToken of a custom resource
	// (CDK's BucketDeployment, S3 auto-delete and other framework handlers).
	// It has no steady monthly invocations, so it is not priced from the
	// assumed default volume (found with the FinanzasRosa examples: two such
	// handlers added $5/month that would never be billed).
	// AmplifyBuildMinutes/StoredGB/AmplifyServedGB/AmplifySSRRequests
	// are an amplify_app's monthly volumes (usage file only: no IaC
	// attribute states them).
	AmplifyBuildMinutes float64 `yaml:"amplify_build_minutes,omitempty" json:"amplify_build_minutes,omitempty"`
	// StoredGB is a declared stored amount for resources billed by stored
	// GB with no IaC attribute for it (Amplify, DocumentDB/Neptune cluster
	// storage, Redshift Serverless managed storage).
	StoredGB           float64 `yaml:"stored_gb,omitempty" json:"stored_gb,omitempty"`
	AmplifyServedGB    float64 `yaml:"amplify_served_gb,omitempty" json:"amplify_served_gb,omitempty"`
	AmplifySSRRequests float64 `yaml:"amplify_ssr_requests,omitempty" json:"amplify_ssr_requests,omitempty"`
	// AmplifySSRComputeGBHours is an amplify_app's monthly SSR compute in
	// GB-hours (usage file monthly_compute_gb_hours; AWS bills it per
	// GB-second as HostingComputeRequestDuration).
	AmplifySSRComputeGBHours float64 `yaml:"amplify_ssr_compute_gb_hours,omitempty" json:"amplify_ssr_compute_gb_hours,omitempty"`
	// AmplifyBuildComputeType is an amplify_app's declared build instance
	// size (job_config build_compute_type: STANDARD_8GB, LARGE_16GB or
	// XLARGE_72GB). Empty means not declared: AWS then uses STANDARD_8GB
	// (documented default in the Amplify API's JobConfig).
	// AmplifyBuildComputeTypeUnresolved marks a size that is set but could
	// not be read (a CloudFormation Fn::If, a parameter with no default, a
	// Pulumi secret): the app is then unpriced, never billed at Standard.
	AmplifyBuildComputeType string `yaml:"amplify_build_compute_type,omitempty" json:"amplify_build_compute_type,omitempty"`
	// AmplifyWAF is set when a WAFv2 web ACL association in the same
	// infrastructure targets this amplify_app (its resource ARN is the
	// app's): Amplify then bills its firewall fee per app per month, on top
	// of AWS WAF's own web ACL charges.
	AmplifyWAF bool `yaml:"amplify_waf,omitempty" json:"amplify_waf,omitempty"`

	// CognitoUserPoolTier is a Cognito user pool's feature plan as declared
	// (UserPoolTier / user_pool_tier: LITE, ESSENTIALS or PLUS). Empty
	// means not declared: AWS's default is ESSENTIALS (CreateUserPool API
	// reference, "Defaults to ESSENTIALS").
	CognitoUserPoolTier string `yaml:"cognito_user_pool_tier,omitempty" json:"cognito_user_pool_tier,omitempty"`

	// CloudMapRegisteredInstances is how many instances a Cloud Map service
	// has registered (AWS bills each one per month): for a service an ECS
	// service registers into, that service's task count. Valid only when
	// CloudMapInstancesKnown; otherwise the count isn't in the
	// configuration and the service isn't priced.
	CloudMapRegisteredInstances int  `yaml:"cloud_map_registered_instances,omitempty" json:"cloud_map_registered_instances,omitempty"`
	CloudMapInstancesKnown      bool `yaml:"-" json:"-"`

	// DirectConnectLocation is a dedicated Direct Connect connection's
	// facility code (aws_dx_connection `location`, e.g. "EqDC2"): a few
	// facilities charge a different port-hour fee than the rest of their
	// region.
	DirectConnectLocation string `yaml:"direct_connect_location,omitempty" json:"direct_connect_location,omitempty"`

	DeployTimeOnly bool `yaml:"-" json:"-"`

	// DeclaredZeroUsage: a --usage file declared this resource's traffic as
	// 0 (see usagefile.ResourceUsage.ZeroTraffic), so a usage-billed
	// resource costs a real $0 instead of the assumed default volume.
	DeclaredZeroUsage bool `yaml:"-" json:"-"`

	// GuardDutyFeatureName/GuardDutyFeatureStatus are a
	// "guardduty_detector_feature" resource's real declared "name"/"status"
	// (Terraform's aws_guardduty_detector_feature — e.g.
	// EKS_RUNTIME_MONITORING/MALWARE_PROTECTION/RDS_LOGIN_EVENTS,
	// ENABLED/DISABLED). Surfaced only as an informational finding
	// (pkg/finops), never a dollar figure — GuardDuty's real vCPU-hour/
	// GB-scanned usage for these has no static Terraform attribute or
	// bulk-API-derivable volume this tool can price from.
	GuardDutyFeatureName   string `yaml:"guardduty_feature_name,omitempty" json:"guardduty_feature_name,omitempty"`
	GuardDutyFeatureStatus string `yaml:"guardduty_feature_status,omitempty" json:"guardduty_feature_status,omitempty"`

	// EKSUpgradePolicySupportType is an "eks_cluster" resource's real
	// declared upgrade_policy.support_type ("EXTENDED" or "STANDARD",
	// Terraform's own real default). Only an explicit "EXTENDED" adds AWS's
	// real flat per-cluster-hour Extended Support surcharge (see
	// pkg/cost.PriceCatalog.HourlyRate's post-switch eks_cluster block) —
	// this deliberately does NOT infer extended-support status from the
	// cluster's Kubernetes version being past its standard-support
	// end-of-life date (that would need a maintained version->EOL table,
	// out of scope), so a cluster AWS auto-enrolled into extended support
	// without the Terraform config reflecting it stays under-counted here,
	// a documented gap rather than a guess.
	EKSUpgradePolicySupportType string `yaml:"eks_upgrade_policy_support_type,omitempty" json:"eks_upgrade_policy_support_type,omitempty"`

	// EKSAutoModeEnabled is an "eks_cluster" resource's real declared
	// compute_config.enabled — when true, EKS Auto Mode provisions EC2
	// Managed Instances dynamically outside Terraform's static config, so
	// their real cost (base EC2 rate + a per-instance-type management
	// surcharge) can't be computed from this config alone. Surfaced only as
	// an informational finding (pkg/finops), never a dollar figure.
	EKSAutoModeEnabled bool `yaml:"eks_auto_mode_enabled,omitempty" json:"eks_auto_mode_enabled,omitempty"`

	// CloudFrontOriginShieldEnabled is a "cloudfront_distribution"
	// resource's real declared origin[].origin_shield.enabled (true if ANY
	// origin has it on) — its real per-request surcharge (see
	// CloudFrontOriginShieldRequests' doc comment) only applies when this
	// is true.
	CloudFrontOriginShieldEnabled bool `yaml:"cloudfront_origin_shield_enabled,omitempty" json:"cloudfront_origin_shield_enabled,omitempty"`
	// CloudFrontOriginShieldRequests is a "cloudfront_distribution"
	// resource's real declared monthly Origin Shield request count —
	// genuinely usage-driven (no Terraform/CloudFormation/Pulumi attribute
	// expresses expected request volume ahead of time), same "own-schema/
	// --usage-file-only" posture as NATDataGB/TGWDataGB above. Only
	// meaningful alongside CloudFrontOriginShieldEnabled; see
	// pkg/cost.PriceCatalog.HourlyRate's post-switch cloudfront_distribution
	// block for the real confirmed per-request rate.
	CloudFrontOriginShieldRequests float64 `yaml:"cloudfront_origin_shield_requests,omitempty" json:"cloudfront_origin_shield_requests,omitempty"`

	// S3ReplicationEnabled/S3ReplicationTimeControlEnabled are an
	// "s3_bucket_replication" resource's real declared
	// rule[].status=="Enabled" (any rule) /
	// rule[].destination.replication_time.status=="Enabled" (any rule) —
	// Terraform's aws_s3_bucket_replication_configuration. Only the real,
	// region-pair-independent S3 Replication Time Control $/GB surcharge is
	// priced here (see S3ReplicatedGB's doc comment); plain cross-region
	// replication data transfer has no single confirmable flat rate (it
	// bills at ordinary inter-region data-transfer rates that genuinely
	// depend on the destination bucket's real region, which this tool
	// doesn't resolve), so it's a documented, deliberate scope-down rather
	// than a guessed number.
	S3ReplicationEnabled            bool `yaml:"s3_replication_enabled,omitempty" json:"s3_replication_enabled,omitempty"`
	S3ReplicationTimeControlEnabled bool `yaml:"s3_replication_time_control_enabled,omitempty" json:"s3_replication_time_control_enabled,omitempty"`
	// S3ReplicatedGB is an "s3_bucket_replication" resource's real declared
	// monthly GB replicated — same own-schema/--usage-file-only posture as
	// CloudFrontOriginShieldRequests above. Only billed (at the real,
	// confirmed $0.015/GB RTC rate, uniform across every real region pair
	// sampled in the bulk offer file) when S3ReplicationTimeControlEnabled
	// is also true.
	S3ReplicatedGB float64 `yaml:"s3_replicated_gb,omitempty" json:"s3_replicated_gb,omitempty"`

	// DynamoDBStreamEnabled/DynamoDBStreamViewType are a "dynamodb_table"
	// resource's real declared stream_enabled/stream_view_type. Its real
	// per-read-request-unit rate (beyond a 2.5M/month free tier) needs a
	// genuinely usage-driven read-request-count input, same own-schema/
	// --usage-file-only posture as CloudFrontOriginShieldRequests above —
	// see DynamoDBStreamReadRequestUnits' doc comment.
	DynamoDBStreamEnabled  bool   `yaml:"dynamodb_stream_enabled,omitempty" json:"dynamodb_stream_enabled,omitempty"`
	DynamoDBStreamViewType string `yaml:"dynamodb_stream_view_type,omitempty" json:"dynamodb_stream_view_type,omitempty"`
	// DynamoDBStreamReadRequestUnits is a "dynamodb_table" resource's real
	// declared/measured monthly DynamoDB Streams read request units
	// (GetRecords API) — a --usage file field, same posture as
	// DynamoDBOnDemandReadRequestUnits but a structurally separate real
	// AWS-billed dimension (Streams reads are billed independently of the
	// base table's own on-demand/provisioned capacity). AWS's real free
	// tier (2.5M/month) is applied at HourlyRate time, not here.
	DynamoDBStreamReadRequestUnits float64 `yaml:"dynamodb_stream_read_request_units,omitempty" json:"dynamodb_stream_read_request_units,omitempty"`

	// LicenseModel is an "rds" (aws_db_instance) resource's real declared
	// license_model (e.g. "bring-your-own-license"/"license-included") —
	// paired with Engine (above) to look up cost.PriceCatalog's real
	// per-engine/edition Multi-AZ premium (see RDSEngineLicenseKey below)
	// instead of the single flat region-wide multiplier every engine
	// otherwise falls back to. Only "rds" ever sets this; "rds_cluster"
	// (Aurora) has no SQL Server/Oracle edition concept, so it always uses
	// the flat fallback.
	LicenseModel string `yaml:"license_model,omitempty" json:"license_model,omitempty"`

	// RDSCrossRegionReplicaUnpriced is set on an "rds" node that is a
	// read replica of a DB in another region (replicate_source_db /
	// SourceDBInstanceIdentifier / replicateSourceDb is a full ARN, so the
	// source is definitionally outside this plan/template/stack) AND declared
	// no allocated_storage of its own to fall back on. The replica always
	// provisions its own full copy of the source's storage, so pricing it at
	// $0 storage plus a generic (no engine/edition premium) instance rate is
	// a silent, one-sided undercharge — cost.PriceCatalog.HourlyRate leaves
	// it [Not available] instead, the same "honest gap beats a wrong number"
	// posture as Spot capacity. A same-region replica whose source IS in the
	// tree is resolved normally (see pkg/parser's rdsReplicaSourceAttributes);
	// a cross-region replica that declares its own allocated_storage is
	// priced normally too.
	RDSCrossRegionReplicaUnpriced bool `yaml:"-" json:"-"`

	// StepFunctionsType is a "step_functions" (aws_sfn_state_machine)
	// resource's real declared type ("STANDARD"/"EXPRESS", Terraform's own
	// real default is "STANDARD" when omitted) — static and plan-declared,
	// same posture as KinesisFirehoseSourceType above. Selects which real,
	// structurally different per-unit rate applies: Standard workflows bill
	// per state transition, Express workflows bill per request (this
	// catalog's Express rate deliberately excludes the real GB-Second
	// duration/memory component — no reliable static or CloudWatch source
	// exists for the real memory footprint consumed per execution, so
	// pricing it would risk a confidently-wrong number; see
	// cost.PriceCatalog.UsageBasedMonthly's "step_functions" case).
	StepFunctionsType string `yaml:"step_functions_type,omitempty" json:"step_functions_type,omitempty"`
	// StepFunctionsMemoryMB is an Express workflow's declared memory (usage
	// file memory_mb); 0 means AWS's 64 MB minimum chunk.
	StepFunctionsMemoryMB float64 `yaml:"step_functions_memory_mb,omitempty" json:"step_functions_memory_mb,omitempty"`

	// CloudWatchLogGroupClass is a "cloudwatch_log_group"
	// (aws_cloudwatch_log_group) resource's real declared log_group_class
	// ("STANDARD" default / "INFREQUENT_ACCESS" / "DELIVERY") — static and
	// plan-declared, selects which real, separate per-GB ingest/storage
	// rate pair applies (Infrequent Access is genuinely cheaper for both).
	CloudWatchLogGroupClass string `yaml:"cloudwatch_log_group_class,omitempty" json:"cloudwatch_log_group_class,omitempty"`
	// CloudWatchLogGroupRetentionDays is a "cloudwatch_log_group" resource's
	// real declared retention_in_days. 0 means it was left unset — AWS then
	// keeps log events forever, so stored-bytes storage cost grows without
	// bound. Not a pricing input (retention doesn't correlate with ingest
	// volume), only a governance signal — see pkg/finops's
	// ruleCloudWatchLogsNoRetention.
	CloudWatchLogGroupRetentionDays int `yaml:"cloudwatch_log_group_retention_days,omitempty" json:"cloudwatch_log_group_retention_days,omitempty"`
	// CloudWatchLogGroupStorageGB is a "cloudwatch_log_group" resource's
	// real current stored size — --with-usage-only, same posture as
	// AuroraDSQLStorageGB above (no --usage-file equivalent; AWS's real
	// DescribeLogGroups API exposes storedBytes directly, no CloudWatch
	// metric exists for it at all). Purely additive on top of the
	// ingestion charge (MonthlyUsageQuantity × the real per-GB ingest
	// rate) — see UsageBasedMonthly's "cloudwatch_log_group" case.
	CloudWatchLogGroupStorageGB float64 `yaml:"cloudwatch_log_group_storage_gb,omitempty" json:"cloudwatch_log_group_storage_gb,omitempty"`

	// CloudWatchAlarmHighResolution is a "cloudwatch_alarm"
	// (aws_cloudwatch_metric_alarm) resource's real declared resolution —
	// true when its declared period is under 60 seconds (Terraform/
	// CloudFormation both allow 1/5/10/20/30-second periods for
	// high-resolution metrics, vs. any multiple of 60 for standard
	// resolution; confirmed against both real schemas). Static and
	// plan-declared, selects between two real, separate flat monthly rates
	// — see cost.PriceCatalog.HourlyRate's "cloudwatch_alarm" case. Only
	// "cloudwatch_alarm" ever sets this; "cloudwatch_composite_alarm" (a
	// structurally different resource, aws_cloudwatch_composite_alarm) has
	// no period/resolution concept at all — confirmed against its own real
	// schema — and always bills its own single flat rate.
	CloudWatchAlarmHighResolution bool `yaml:"cloudwatch_alarm_high_resolution,omitempty" json:"cloudwatch_alarm_high_resolution,omitempty"`

	// DirectoryServiceType is a "directory_service"
	// (aws_directory_service_directory) resource's real declared type
	// ("SimpleAD"/"ADConnector"/"MicrosoftAD" — Terraform's own real schema
	// default is "SimpleAD" when omitted). Confirmed against the real
	// AWSDirectoryService bulk offer file: each type carries its own
	// distinct hourly rate ($0.05-$0.325/hr in us-east-1, a 6.5x spread) —
	// previously every declared directory was priced at one flat "Microsoft
	// AD Standard" benchmark rate regardless of its real type, which didn't
	// even match Terraform's own default. See DirectoryServiceKey below.
	DirectoryServiceType string `yaml:"directory_service_type,omitempty" json:"directory_service_type,omitempty"`
	// DirectoryServiceSize is the real declared size ("Small"/"Large") for a
	// SimpleAD or ADConnector directory_service — Terraform's own real
	// default is "Large". Meaningless for MicrosoftAD, which uses
	// DirectoryServiceEdition instead (AWS's own schema keeps the two
	// mutually exclusive).
	DirectoryServiceSize string `yaml:"directory_service_size,omitempty" json:"directory_service_size,omitempty"`
	// DirectoryServiceEdition is the real declared edition
	// ("Standard"/"Enterprise"/"Hybrid") for a MicrosoftAD
	// directory_service — Terraform's own real default is "Enterprise".
	// Meaningless for SimpleAD/ADConnector (see DirectoryServiceSize).
	DirectoryServiceEdition string `yaml:"directory_service_edition,omitempty" json:"directory_service_edition,omitempty"`

	// QuickSightUserRole is a "quicksight_user" (aws_quicksight_user /
	// aws:quicksight/user:User) resource's real declared user_role/userRole
	// — a required enum with no default: READER, AUTHOR, ADMIN, READER_PRO,
	// AUTHOR_PRO, ADMIN_PRO, RESTRICTED_AUTHOR, RESTRICTED_READER (confirmed
	// against the real Terraform provider schema). Round 25: no CFN
	// resource type exists for this at all (confirmed: no
	// AWS::QuickSight::User in the CloudFormation registry), so this is
	// Terraform/Pulumi-only, unlike almost everything else in this catalog.
	// Confirmed against the real AmazonQuickSight bulk offer file: only
	// READER ($3/user/mo), READER_PRO ($20/user/mo), and AUTHOR_PRO
	// ($40/user/mo) Enterprise-edition subscription SKUs currently exist as
	// flat per-user rates — AUTHOR/ADMIN/ADMIN_PRO/RESTRICTED_AUTHOR/
	// RESTRICTED_READER have no real static SKU published (AWS's own
	// pricing page doesn't list a flat monthly figure for them either),
	// so pkg/cost.HourlyRate's "quicksight_user" case leaves those
	// genuinely unpriced rather than guessing a number.
	QuickSightUserRole string `yaml:"quicksight_user_role,omitempty" json:"quicksight_user_role,omitempty"`

	// MQEngineType is an "mq_broker" (aws_mq_broker) resource's real
	// declared engine_type ("ActiveMQ"/"RabbitMQ" — a required Terraform
	// argument with no default). Confirmed against the real AmazonMQ bulk
	// offer file: the same instance type and deployment mode prices
	// differently by engine (e.g. m5.large Multi-AZ: $0.576/hr ActiveMQ vs
	// $0.864/hr RabbitMQ in us-east-1) — previously mq_broker pricing picked
	// "whichever matching product for a given instance type was seen first"
	// during catalog generation, an arbitrary, non-deterministic choice
	// between the two. MultiAZ (reused from RDS/DMS above) carries the real
	// declared deployment_mode: false for "SINGLE_INSTANCE" (Terraform's own
	// real default), true for "ACTIVE_STANDBY_MULTI_AZ" or
	// "CLUSTER_MULTI_AZ" — both Multi-AZ variants map to the bulk file's
	// single "Multi-AZ" deploymentOption, so the 3-value Terraform enum
	// collapses safely into the 2 real billed configurations.
	MQEngineType string `yaml:"mq_engine_type,omitempty" json:"mq_engine_type,omitempty"`

	// ClusterStorageType is a "docdb_cluster_instance"/"neptune_cluster_instance"
	// resource's owning cluster's real declared storage_type
	// ("standard"/"iopt1" — both aws_docdb_cluster's and aws_neptune_cluster's
	// own real schema default is "standard"). The instance resource itself
	// has no storage_type concept of its own (confirmed against both real
	// schemas: it's a cluster-level argument only), so pkg/parser
	// cross-references it from the owning cluster at parse time — same
	// cluster_identifier join as clusterServerlessACUIndex already uses for
	// Aurora/Neptune Serverless v2's MinCapacity. Confirmed against the real
	// AmazonDocDB/AmazonNeptune bulk offer files: I/O-Optimized carries its
	// own real, separate compute rate (e.g. DocDB db.r5.large: $0.277/hr
	// Standard vs $0.3047/hr I/O-Optimized in us-east-1) — previously every
	// instance was priced at the Standard rate regardless of its real
	// cluster's declared storage_type.
	ClusterStorageType string `yaml:"cluster_storage_type,omitempty" json:"cluster_storage_type,omitempty"`

	// SyntheticsCanaryScheduleExpression is a "synthetics_canary"
	// (aws_synthetics_canary) resource's real declared schedule.expression
	// (Terraform)/Schedule.Expression (CloudFormation's
	// AWS::Synthetics::Canary, a Required property)/schedule.expression
	// (Pulumi's aws:synthetics/canary:Canary) — confirmed against all three
	// real schemas. Two real forms exist: "rate(N minute|minutes|hour|hours)"
	// (converted into a real runs/month figure — see
	// pkg/cost.canaryRunsPerMonth) or "cron(...)" (deliberately left
	// unpriced rather than guessed at a generic frequency — see that
	// function's doc comment). Empty means "couldn't be captured from this
	// particular input", not a real omitted declaration (every one of the
	// three schemas requires this field).
	SyntheticsCanaryScheduleExpression string `yaml:"synthetics_canary_schedule_expression,omitempty" json:"synthetics_canary_schedule_expression,omitempty"`

	// EMRServerlessArchitecture is an "emrserverless_application"
	// (aws_emrserverless_application) resource's real declared
	// "architecture" (Terraform's own real schema default is "X86_64" when
	// omitted; CloudFormation's AWS::EMRServerless::Application.Architecture
	// enum is ["ARM64","X86_64"] with no default, Pulumi's
	// aws:emrserverless/application:Application "architecture" input
	// likewise defaults to X86_64 per its own docs) — copied onto every
	// synthetic "emrserverless_application_worker_group" child too (see
	// EMRServerlessWorkerVCPU's doc comment for why children exist at all),
	// since each child is priced independently and needs its own copy to
	// select between the real, separate x86/ARM rate tables (see
	// pkg/cost.HourlyRate's "emrserverless_application_worker_group" case).
	// Empty is treated as X86_64, matching every one of the three schemas'
	// real default.
	EMRServerlessArchitecture string `yaml:"emrserverless_architecture,omitempty" json:"emrserverless_architecture,omitempty"`

	// EMRServerlessWorkerVCPU/EMRServerlessWorkerMemoryGB/
	// EMRServerlessWorkerDiskGB are only meaningful on a synthetic
	// "emrserverless_application_worker_group" child resource — one per
	// real declared initial_capacity entry (Terraform's repeated
	// "initial_capacity" block / CloudFormation's InitialCapacity list of
	// {Key,Value} pairs / Pulumi's "initialCapacities" input list — see
	// convertTerraformResource's "aws_emrserverless_application" case).
	// Parsed from that entry's own worker_configuration.{cpu,memory,disk}
	// strings ("2 vCPU"/"4 GB"/"20 GB" — vCPU/GB are the only units every
	// one of the three real schemas documents as supported, so a plain
	// numeric-prefix parse is safe). Disk is Optional in all three real
	// schemas (a server-side Computed default applies, not resolvable
	// statically), so EMRServerlessWorkerDiskGB may legitimately be 0 for a
	// real declared entry that simply omitted it — no storage charge is
	// added in that case rather than guessing AWS's default. Count
	// (generic, reused) carries the entry's own real declared worker_count.
	// AWS bills this initial capacity continuously from application
	// creation until the application is stopped (confirmed: the real
	// CloudFormation registry schema's own property description says so
	// explicitly), the same "genuinely guaranteed, not just a ceiling"
	// posture as Lambda Provisioned Concurrency — unlike maximum_capacity
	// (an autoscaling ceiling for on-demand job execution only), which is
	// deliberately never priced as guaranteed spend and isn't captured
	// here at all.
	EMRServerlessWorkerVCPU     float64 `yaml:"emrserverless_worker_vcpu,omitempty" json:"emrserverless_worker_vcpu,omitempty"`
	EMRServerlessWorkerMemoryGB float64 `yaml:"emrserverless_worker_memory_gb,omitempty" json:"emrserverless_worker_memory_gb,omitempty"`
	EMRServerlessWorkerDiskGB   float64 `yaml:"emrserverless_worker_disk_gb,omitempty" json:"emrserverless_worker_disk_gb,omitempty"`
}

// RDSEngineLicenseKey normalizes a Resource's real declared Engine+
// LicenseModel into the map key cost.PriceCatalog's real per-engine/edition
// Multi-AZ multiplier table (pkg/pricing/region.go's rdsEditionMultiAZCombos,
// pkg/cost.PriceCatalog.multiAZMultiplierByEngine) is keyed by — a single,
// shared normalizer so the package that writes the catalog (pkg/pricing) and
// the package that reads it (pkg/cost) can never drift apart on casing/
// whitespace, without either package importing the other.
func RDSEngineLicenseKey(engine, licenseModel string) string {
	return strings.ToLower(strings.TrimSpace(engine)) + "|" + strings.ToLower(strings.TrimSpace(licenseModel))
}

// DirectoryServiceKey normalizes a Resource's real declared
// DirectoryServiceType+Size+Edition into the map key
// cost.PriceCatalog's real per-type/size/edition hourly rate table
// (pkg/pricing/service_misc.go's directoryServiceHourlyPrices,
// pkg/cost.PriceCatalog.directoryServiceHourly) is keyed by — same
// shared-normalizer shape as RDSEngineLicenseKey above, and strips the
// space out of "Microsoft AD"/"Simple AD"/"AD Connector" so it matches
// Terraform's own compact "MicrosoftAD"/"SimpleAD"/"ADConnector" type
// values regardless of which side (the real bulk attribute or a real
// declared Terraform value) a caller has on hand. Size and edition are
// mutually exclusive in AWS's own real schema (Simple AD/AD Connector use
// size, Microsoft AD uses edition) — a caller only ever has one of the two
// to pass, and always passes "" for the other.
func DirectoryServiceKey(dsType, size, edition string) string {
	t := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(dsType), " ", ""))
	if t == "microsoftad" {
		return t + "|" + strings.ToLower(strings.TrimSpace(edition))
	}
	return t + "|" + strings.ToLower(strings.TrimSpace(size))
}

// MQBrokerKey normalizes an "mq_broker" (aws_mq_broker) resource's real
// declared MQEngineType+MultiAZ into the map key
// cost.PriceCatalog's real per-engine/deployment-mode broker hourly rate
// table (pkg/pricing/service_misc.go's mqBrokerHourlyPrices,
// pkg/cost.PriceCatalog.mqBrokerHourlyByEngine) is keyed by — same
// shared-normalizer shape as RDSEngineLicenseKey above. multiAZ collapses
// Terraform's 3-value deployment_mode enum ("SINGLE_INSTANCE" vs
// "ACTIVE_STANDBY_MULTI_AZ"/"CLUSTER_MULTI_AZ") into the 2 real
// deploymentOption values ("Single-AZ"/"Multi-AZ") the bulk offer file
// actually bills by — see MQEngineType's doc comment above.
func MQBrokerKey(engineType string, multiAZ bool) string {
	az := "single-az"
	if multiAZ {
		az = "multi-az"
	}
	return strings.ToLower(strings.TrimSpace(engineType)) + "|" + az
}

// AmplifyBuildComputeTypeUnresolved is the AmplifyBuildComputeType of an
// app whose build size is declared but could not be resolved to a value.
const AmplifyBuildComputeTypeUnresolved = "<unresolved>"
