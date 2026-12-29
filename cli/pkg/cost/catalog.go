package cost

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// PriceCatalogMetadata is the "metadata" section of the prices.json catalog
// file. LastUpdated is the machine-readable freshness marker (RFC3339, UTC)
// used both by "update-prices" (which writes it) and the startup staleness
// check (which reads it); Updated is kept alongside it as a human-readable
// date for anyone skimming the file by hand.
type PriceCatalogMetadata struct {
	Region                 string   `json:"region"`
	Currency               string   `json:"currency"`
	PricingModel           string   `json:"pricing_model"`
	Updated                string   `json:"updated"`
	LastUpdated            string   `json:"last_updated"`
	Source                 string   `json:"source,omitempty"`
	RegionsIncluded        []string `json:"regions_included,omitempty"`
	SpecialRegionsExcluded []string `json:"special_regions_excluded,omitempty"`
}

// DataTransferTier is one rung of a tiered per-GB rate ladder (internet
// egress). UpToGB is the monthly volume at which this tier ends and the
// next begins; the final tier uses +Inf. PricePerGB applies to every GB
// from the previous tier's UpToGB up to this one's.
type DataTransferTier struct {
	UpToGB     float64 `json:"up_to_gb"`
	PricePerGB float64 `json:"price_per_gb"`
}

// PriceCatalogFile is the full on-disk shape of prices.json: top-level
// fields are the legacy flat/default price set, Regions carries the
// per-region overrides that LoadPriceCatalogForRegion prefers when present.
type PriceCatalogFile struct {
	Metadata        PriceCatalogMetadata      `json:"metadata"`
	EC2Hourly       map[string]float64        `json:"ec2_hourly"`
	EBSMonthlyPerGB map[string]float64        `json:"ebs_monthly_per_gb"`
	S3MonthlyPerGB  map[string]float64        `json:"s3_monthly_per_gb"`
	EFSMonthlyPerGB map[string]float64        `json:"efs_monthly_per_gb"`
	ResourceHourly  map[string]float64        `json:"resource_hourly"`
	Regions         map[string]RegionalPrices `json:"regions"`
}

// RegionalPrices is one entry of PriceCatalogFile.Regions: the full price
// set (and what-if pricing dimensions) for a single AWS region.
type RegionalPrices struct {
	EC2Hourly map[string]float64 `json:"ec2_hourly"`
	// EC2DedicatedHourly is the same instance type's real Dedicated
	// Instance (tenancy = "dedicated") on-demand hourly rate, Linux
	// baseline — a genuinely separate, real SKU from EC2Hourly's
	// Shared-tenancy rate (see pkg/pricing.ec2DedicatedLinuxPrice's doc
	// comment for the real usagetype evidence). HourlyRate's "ec2" case
	// uses this instead of EC2Hourly when the resource's real declared
	// tenancy is "dedicated"; a non-Linux OS on Dedicated tenancy is priced
	// from EC2DedicatedNonLinuxHourly instead.
	EC2DedicatedHourly map[string]float64 `json:"ec2_dedicated_hourly,omitempty"`
	// EC2NonLinuxHourly is the real per-instance-type on-demand hourly rate
	// for each non-Linux OS this catalog prices (windows/rhel/sles),
	// AWS-provided-license Shared-tenancy basis, keyed
	// os -> instanceType -> USD/hr. AWS's OS premium is not a flat multiple
	// of the Linux rate (the Windows premium is a flat ~$0.046/vCPU-hr, so
	// the Windows/Linux ratio runs ~1.2x on memory-heavy families to ~2.1x
	// on compute; SUSE is a capped flat fee; RHEL a per-vCPU adder with a
	// cap), so HourlyRate's "ec2" case uses this table when the resource's
	// OS is non-Linux. A type absent here is one AWS doesn't sell with that
	// OS in the region (Windows on Graviton, for one): it's left unpriced,
	// never priced from the coarse OSHourlyMultiplier.
	EC2NonLinuxHourly map[string]map[string]float64 `json:"ec2_non_linux_hourly,omitempty"`
	// EC2DedicatedNonLinuxHourly is EC2NonLinuxHourly's Dedicated-tenancy
	// counterpart (usagetype "DedicatedUsage:<type>", the same basis as
	// EC2DedicatedHourly), keyed os -> instanceType -> USD/hr. The premium
	// isn't the Shared one: m7i.large in mx-central-1 is $0.11642 Linux and
	// $0.20842 Windows Dedicated (AWS bulk file, 2026-12-22).
	EC2DedicatedNonLinuxHourly map[string]map[string]float64 `json:"ec2_dedicated_non_linux_hourly,omitempty"`

	EBSMonthlyPerGB   map[string]float64 `json:"ebs_monthly_per_gb"`
	S3MonthlyPerGB    map[string]float64 `json:"s3_monthly_per_gb"`
	EFSMonthlyPerGB   map[string]float64 `json:"efs_monthly_per_gb"`
	ResourceHourly    map[string]float64 `json:"resource_hourly"`
	RDSInstanceHourly map[string]float64 `json:"rds_instance_hourly"`
	// RDSMultiAZMultiplierByEngine is a sparse, real per-engine/edition
	// Multi-AZ price multiplier — the per-combination counterpart to the
	// single flat MultiAZMultiplier below (see its doc comment), keyed by
	// model.RDSEngineLicenseKey(resource.Engine, resource.LicenseModel).
	// Only populated for the specific engine+edition+licenseModel
	// combinations confirmed (this session) to genuinely differ from the
	// MySQL-benchmarked global scalar — SQL Server Standard/Web/Enterprise,
	// Oracle Standard Two/Enterprise — see
	// pkg/pricing.rdsMultiAZMultiplierForEdition's doc comment for the real
	// measured ranges. An "rds" resource whose key isn't in this map (every
	// MySQL/PostgreSQL/MariaDB instance, plus any engine this catalog
	// wasn't regenerated with this field for) falls back to
	// MultiAZMultiplier unchanged — omitempty, so an older catalog file
	// missing this field entirely behaves identically to one with an empty
	// map.
	RDSMultiAZMultiplierByEngine map[string]float64 `json:"rds_multi_az_multiplier_by_engine,omitempty"`
	// RDSInstanceHourlyByEngine/RDSReservedHourlyByEngine are RDS's real
	// per-engine/edition/license BASE compute rate (on-demand and 1yr
	// no-upfront Reserved, respectively) — the per-combination counterpart
	// to the flat, MySQL-only RDSInstanceHourly/RDSReservedHourly above.
	// Outer key model.RDSEngineLicenseKey(resource.Engine,
	// resource.LicenseModel), inner key the RDS instance class. Fixes a
	// bigger bug than RDSMultiAZMultiplierByEngine above: before this field
	// existed, EVERY "rds" resource's base compute rate — not just its
	// Multi-AZ premium — was priced against MySQL's rate regardless of its
	// real declared engine (confirmed against the real bulk offer file:
	// PostgreSQL ~6% higher than MySQL, SQL Server/Oracle License Included
	// as much as ~2.4x higher, at the same instance class). Covers
	// PostgreSQL/MariaDB/Oracle Standard Two+Enterprise/SQL Server Express+
	// Web+Standard+Enterprise — see
	// pkg/pricing.rdsBaseRateEngineCombos' doc comment for the exact
	// combinations and real measured rates. An "rds" resource whose key
	// isn't in this map (MySQL itself, or any engine/license combo this
	// catalog wasn't regenerated with this field for) falls back to
	// RDSInstanceHourly/RDSReservedHourly unchanged — omitempty, so an older
	// catalog file missing this field entirely behaves identically to one
	// with an empty map.
	RDSInstanceHourlyByEngine map[string]map[string]float64 `json:"rds_instance_hourly_by_engine,omitempty"`
	RDSReservedHourlyByEngine map[string]map[string]float64 `json:"rds_reserved_hourly_by_engine,omitempty"`

	// RDSCustomInstanceHourly is RDS Custom's real per-engine on-demand BASE
	// compute rate -- a genuinely separate real bulk SKU axis
	// (deploymentModel=="Custom") from RDSInstanceHourlyByEngine above,
	// keyed by the Terraform-declared "custom-*" engine string alone (e.g.
	// "custom-oracle-ee"), NOT model.RDSEngineLicenseKey(engine,
	// licenseModel) -- see pkg/pricing.rdsCustomBaseRateEngineCombos' doc
	// comment for why a license-keyed lookup is unreliable here
	// specifically. Confirmed against the real bulk offer file (this
	// session, us-east-1): db.r5.16xlarge Oracle EE (BYOL) Custom is
	// $8.947/hr vs the identical standard, non-Custom instance's $7.456/hr
	// (~20% higher) -- a real, separate SKU, not a flat surcharge. Before
	// this field existed, a "custom-*" engine string never matched
	// RDSInstanceHourlyByEngine's keys at all (none of that map's keys
	// start with "custom-"), so it silently fell all the way through to the
	// flat, MySQL-only RDSInstanceHourly -- a confident wrong price, not
	// merely an unpriced gap. Inner key the RDS instance class. An "rds"
	// resource whose custom engine isn't covered here (e.g. a "metal"
	// instance class this round didn't curate) falls back to
	// RDSInstanceHourly unchanged -- omitempty, so an older catalog file
	// missing this field entirely behaves identically to one with an empty
	// map.
	RDSCustomInstanceHourly map[string]map[string]float64 `json:"rds_custom_instance_hourly,omitempty"`
	// RDSMultiAZClusterInstanceHourly is the non-Aurora "Multi-AZ DB cluster"
	// (aws_rds_cluster with db_cluster_instance_class — MySQL/PostgreSQL, 1
	// writer + 2 readable standbys) bundled whole-cluster compute rate:
	// deploymentOption "Multi-AZ (readable standbys)", usagetype
	// "Multi-AZClusterUsage:<class>" in the AmazonRDS bulk file. Keyed by the
	// declared instance class alone (MySQL and PostgreSQL price identically,
	// both licenseModel "No license required"). This is the price of all
	// three nodes together — NOT per-node, and NOT 3x the Single-AZ instance
	// rate (it runs ~2.8-3.0x depending on instance family) — so
	// HourlyRate's "rds_cluster" case uses it directly without the separate
	// rds MultiAZ multiplier. omitempty: a class not covered here (or a
	// pre-regen catalog) falls back to 3x the Single-AZ instance rate.
	RDSMultiAZClusterInstanceHourly map[string]float64 `json:"rds_multi_az_cluster_instance_hourly,omitempty"`
	// DocDBInstanceHourly is DocumentDB's real per-instance-class on-demand
	// hourly rate (e.g. "db.r5.large", "db.t3.medium") — replaces the older,
	// single flat db.r5.large-only figure this catalog used to fall back to
	// for every declared instance class regardless of what was actually
	// configured (see pkg/cost.HourlyRate's "docdb_cluster_instance" case).
	// DocumentDB instances have no separate Multi-AZ deployment dimension to
	// disambiguate (HA comes from the storage layer, not a priced
	// per-instance multiplier), unlike RDSInstanceHourly.
	DocDBInstanceHourly map[string]float64 `json:"docdb_instance_hourly,omitempty"`
	// NeptuneInstanceHourly is Neptune's real per-instance-class on-demand
	// hourly rate (e.g. "db.r5.large", "db.t3.medium") — replaces the older,
	// single flat db.r5.large-only figure this catalog used to fall back to
	// for every declared instance class regardless of what was actually
	// configured (see pkg/cost.HourlyRate's "neptune_cluster_instance" case).
	// Fetched at the neptuneVolumeTypeBenchmark ("Standard") storage basis,
	// same "one fixed, documented basis" posture as DocDBInstanceHourly.
	NeptuneInstanceHourly map[string]float64 `json:"neptune_instance_hourly,omitempty"`

	// DocDBInstanceHourlyIOOptimized/NeptuneInstanceHourlyIOOptimized carry
	// the real, separate on-demand hourly rate at the "I/O-Optimized"/
	// "I/O Optimized" storage basis (a genuinely different rate from
	// DocDBInstanceHourly/NeptuneInstanceHourly's "Standard" basis — see
	// model.Resource.ClusterStorageType's doc comment for the confirmed
	// real spread). Consulted only when a docdb_cluster_instance/
	// neptune_cluster_instance's owning cluster's real declared
	// storage_type resolves to "iopt1" via pkg/parser's ClusterStorageType
	// cross-reference; falls back to the Standard-basis map above
	// otherwise, same non-regression behavior as before this pair existed.
	DocDBInstanceHourlyIOOptimized   map[string]float64 `json:"docdb_instance_hourly_io_optimized,omitempty"`
	NeptuneInstanceHourlyIOOptimized map[string]float64 `json:"neptune_instance_hourly_io_optimized,omitempty"`

	// AuroraInstanceHourly/AuroraInstanceHourlyIOOptimized are provisioned
	// Aurora's real per-instance-class on-demand hourly rate at the
	// Standard and I/O-Optimized storage bases (Aurora MySQL == Aurora
	// PostgreSQL; deploymentOption "Single-AZ"; I/O-Optimized is a uniform
	// exact +30% over Standard). rds_cluster_instance is priced from these
	// — a plain provisioned Aurora node's compute rate is ~1.12-1.21x the
	// RDS-MySQL rate it previously fell through to. I/O-Optimized is
	// consulted when the owning aws_rds_cluster's real declared
	// storage_type is "aurora-iopt1" (cross-referenced onto the instance as
	// ClusterStorageType); both fall back to the RDS-MySQL rate table for a
	// class absent here (a catalog written before this pair existed).
	AuroraInstanceHourly            map[string]float64 `json:"aurora_instance_hourly,omitempty"`
	AuroraInstanceHourlyIOOptimized map[string]float64 `json:"aurora_instance_hourly_io_optimized,omitempty"`
	// AuroraPostgreSQLInstanceHourly(IOOptimized) are Aurora PostgreSQL's own
	// rates. AWS prices the two engines differently for some classes (e.g.
	// db.t3 in af-south-1 and ap-east-1), so since 2026-12-02 the two maps
	// above hold Aurora MySQL only. A catalog without these maps predates
	// the split; its maps above are then the old union of both engines.
	AuroraPostgreSQLInstanceHourly            map[string]float64 `json:"aurora_postgresql_instance_hourly,omitempty"`
	AuroraPostgreSQLInstanceHourlyIOOptimized map[string]float64 `json:"aurora_postgresql_instance_hourly_io_optimized,omitempty"`
	// AuroraInstanceReservedHourly / AuroraPostgreSQLInstanceReservedHourly
	// are Aurora's own 1-year no-upfront standard RI rates per engine (the
	// Standard storage basis), compared against the Aurora on-demand rate
	// for the Reserved Instance savings.
	AuroraInstanceReservedHourly           map[string]float64 `json:"aurora_instance_reserved_1yr_no_upfront_hourly,omitempty"`
	AuroraPostgreSQLInstanceReservedHourly map[string]float64 `json:"aurora_postgresql_instance_reserved_1yr_no_upfront_hourly,omitempty"`

	// EC2InstanceVCPU maps each EC2 instance type to its real declared vCPU
	// count — used only to convert AWS Batch's compute_resources budget
	// (total vCPUs, not an instance count) into a real instance count for
	// the declared instance_type (see pkg/cost.HourlyRate's "ec2" case
	// dispatch from aws_batch_compute_environment). Not itself a price.
	EC2InstanceVCPU map[string]float64 `json:"ec2_instance_vcpu,omitempty"`

	// RDSInstanceVCPU maps each RDS DB instance class ("db.m5.large") to its
	// real declared vCPU count, and RDSProxyPerVCPUHourly is RDS Proxy's
	// real $/vCPU-hour rate. HourlyRate's "rds_proxy" case bills the summed
	// vCPU of the proxy's target DB instances (min 2) x that rate — the
	// real model, vs the flat 2-vCPU assumed baseline in ResourceHourly
	// ["rds_proxy"] it falls back to when either is absent (pre-regen, or a
	// proxy whose targets couldn't be cross-referenced). Not themselves a
	// storage/compute price.
	RDSInstanceVCPU       map[string]float64 `json:"rds_instance_vcpu,omitempty"`
	RDSProxyPerVCPUHourly float64            `json:"rds_proxy_per_vcpu_hourly,omitempty"`

	// S3IntelligentTieringMonitoringPer1kObjectsMonthly is Intelligent-
	// Tiering's real monitoring/automation fee, converted to a
	// per-1,000-objects monthly figure — see
	// s3IntelligentTieringMonitoringPer1kObjectsMonthly's doc comment for
	// the real confirmed rate and cost.AssumedS3ObjectCount for the
	// assumed object count it's multiplied against.
	S3IntelligentTieringMonitoringPer1kObjectsMonthly float64 `json:"s3_intelligent_tiering_monitoring_per_1k_objects_monthly,omitempty"`

	// EC2ReservedHourly/RDSReservedHourly are 1-year, no-upfront, standard
	// Reserved Instance hourly rates — an enrichment of
	// EC2Hourly/RDSInstanceHourly (see pkg/finops's
	// ruleReservedCapacityCandidate and pkg/cost.PriceCatalog.
	// ReservedSavingsHourly). omitempty + a distinct JSON key keeps a
	// catalog file written before this field existed, and any consumer that
	// doesn't know about it, unaffected: an absent/empty map here just means
	// "no real Reserved Instance savings figure available yet" — the same
	// fallback behavior as before this field was added.
	EC2ReservedHourly map[string]float64 `json:"ec2_reserved_1yr_no_upfront_hourly,omitempty"`
	RDSReservedHourly map[string]float64 `json:"rds_reserved_1yr_no_upfront_hourly,omitempty"`

	// UsageBasedPerUnitRates is the real, per-unit AWS rate for every
	// resource type this catalog otherwise only stores as a pre-blended
	// flat monthly figure in ResourceHourly (lambda_function's per-request
	// rate, sqs/sns/api_gateway's per-request rate, cloudfront/
	// kinesis_firehose's per-GB rate, guardduty/cloudtrail's per-event
	// rate, config's per-item rate, securityhub's per-check rate) — keyed
	// by the same resource-type string as ResourceHourly. These services
	// have no fixed capacity charge at all (AWS bills purely by request/
	// GB/event), so ResourceHourly's number for them already assumes a
	// documented usage volume (see pkg/pricing's assumedMonthly*
	// constants) baked in at catalog-generation time; this map instead
	// keeps the raw rate around so a real, resource-specific volume
	// (--usage file, or --with-usage's live CloudWatch data for Lambda)
	// can be multiplied in at analyze time — see
	// PriceCatalog.UsageBasedMonthly. LambdaPerGBSecondUSD is Lambda's
	// second rate component (its compute charge scales with memory ×
	// duration, not request count alone); every other type here needs
	// only the one per-unit rate this map already carries.
	// LambdaPerGBSecondARMUSD is the same rate for arm64 (Graviton)
	// functions — confirmed against the real AWSLambda bulk offer file as
	// a distinct "Lambda-GB-Second-ARM" usagetype (cheaper than x86's
	// "Lambda-GB-Second" at every tier, e.g. $0.0000133334 vs
	// $0.0000166667/GB-s in us-east-1's first tier), used by
	// ruleLambdaGravitonMigration (pkg/finops) to compute a real dollar
	// delta for an x86→arm64 Lambda migration.
	UsageBasedPerUnitRates  map[string]float64 `json:"usage_based_per_unit_rates,omitempty"`
	LambdaPerGBSecondUSD    float64            `json:"lambda_per_gb_second_usd,omitempty"`
	LambdaPerGBSecondARMUSD float64            `json:"lambda_per_gb_second_arm_usd,omitempty"`
	// LambdaEphemeralPerGBSecondUSD/LambdaEphemeralPerGBSecondARMUSD are
	// ephemeral_storage's real, separate per-GB-second rate (confirmed
	// against the real bulk offer file: usagetype "Lambda-Storage-GB-Second"/
	// "-ARM", $0.0000000309/GB-s for both architectures in us-east-1) — a
	// distinct SKU from LambdaPerGBSecondUSD/ARMUSD's compute rate above,
	// see model.Resource.LambdaEphemeralStorageMB's doc comment.
	LambdaEphemeralPerGBSecondUSD    float64 `json:"lambda_ephemeral_per_gb_second_usd,omitempty"`
	LambdaEphemeralPerGBSecondARMUSD float64 `json:"lambda_ephemeral_per_gb_second_arm_usd,omitempty"`

	IOPSPricePerUnitMonthly       float64 `json:"iops_price_per_unit_monthly"`
	ThroughputPricePerMBpsMonthly float64 `json:"throughput_price_per_mbps_monthly"`
	// EBSGP3IOPSPricePerUnitMonthly is gp3's own provisioned-IOPS SKU
	// ("EBS:VolumeP-IOPS.gp3"), ~13x cheaper than io1/io2's per-IOPS rate in
	// IOPSPricePerUnitMonthly above — reusing that flat scalar for gp3
	// overcharged the billable excess (IOPS above the free 3,000 baseline)
	// by that factor. EBSIO2IOPSTieredPricePerUnitMonthly holds io2's
	// graduated brackets ("tier1"/"tier2"/"tier3" for 0–32k / 32k–64k / >64k
	// provisioned IOPS); io1 stays flat on IOPSPricePerUnitMonthly.
	EBSGP3IOPSPricePerUnitMonthly       float64            `json:"ebs_gp3_iops_price_per_unit_monthly,omitempty"`
	EBSIO2IOPSTieredPricePerUnitMonthly map[string]float64 `json:"ebs_io2_iops_tiered_price_per_unit_monthly,omitempty"`
	// RDSGP3IOPSPricePerUnitMonthly/RDSGP3ThroughputPricePerMBpsMonthly/
	// RDSIO1IOPSPricePerUnitMonthly/RDSIO2IOPSPricePerUnitMonthly are RDS's
	// own real Provisioned IOPS/throughput rates, each keyed "single-az"/
	// "multi-az" — genuinely separate SKUs from plain EC2 EBS's equivalent
	// (see pkg/pricing.rdsProvisionedIOPSThroughputPrices' doc comment for
	// the real usagetype evidence), so the "rds" case in HourlyRate can't
	// reuse IOPSPricePerUnitMonthly/ThroughputPricePerMBpsMonthly above the
	// way the generic "ebs" surcharge does.
	RDSGP3IOPSPricePerUnitMonthly       map[string]float64 `json:"rds_gp3_iops_price_per_unit_monthly,omitempty"`
	RDSGP3ThroughputPricePerMBpsMonthly map[string]float64 `json:"rds_gp3_throughput_price_per_mbps_monthly,omitempty"`
	RDSIO1IOPSPricePerUnitMonthly       map[string]float64 `json:"rds_io1_iops_price_per_unit_monthly,omitempty"`
	RDSIO2IOPSPricePerUnitMonthly       map[string]float64 `json:"rds_io2_iops_price_per_unit_monthly,omitempty"`
	// RDSStorageSingleAZPerGBMonth/RDSStorageMultiAZPerGBMonth are RDS's own
	// real per-GB-month database storage rates, keyed by storage_type
	// (gp2/gp3/io1/io2/standard) — genuinely separate, real SKUs from plain
	// EC2 EBS's equivalent volume type (see
	// pkg/pricing.rdsStoragePerGBMonthPrices' doc comment: reusing EBS's
	// rate silently underpriced gp3 storage ~44%), so the "rds" case in
	// HourlyRate can't reuse EBSMonthlyPerGB the way it used to.
	RDSStorageSingleAZPerGBMonth  map[string]float64 `json:"rds_storage_single_az_per_gb_month,omitempty"`
	RDSStorageMultiAZPerGBMonth   map[string]float64 `json:"rds_storage_multi_az_per_gb_month,omitempty"`
	SnapshotSizePricePerGBMonthly float64            `json:"snapshot_size_price_per_gb_monthly"`
	DataOutPricePerGB             float64            `json:"data_out_price_per_gb"`
	// DataOutTiersPerGB is the full tiered internet-egress rate ladder
	// (usagetype "DataTransfer-Out-Bytes", transferType "AWS Outbound"),
	// sorted by tier start: e.g. $0.09/GB for the first 10 TB/month, then
	// $0.085, $0.07, $0.05. DataOutPricePerGB above stays the first tier's
	// rate for back-compat; a catalog generated before this field existed
	// has it empty and HourlyRate falls back to the flat DataOutPricePerGB.
	// AWS's free 100 GB/month is a separate billing credit, not a tier, so
	// it is deliberately not modelled here.
	DataOutTiersPerGB []DataTransferTier `json:"data_out_tiers_per_gb,omitempty"`
	DataInPricePerGB  float64            `json:"data_in_price_per_gb"`
	// CrossAZDataPricePerGB is AWS's flat per-GB rate for regional data
	// transfer that crosses an Availability Zone boundary inside one region
	// (usagetype suffix "DataTransfer-Regional-Bytes", transferType
	// "IntraRegion" — $0.01/GB in every region checked). AWS bills it in
	// EACH direction, so a byte moving between two of your own ENIs in
	// different AZs costs $0.02/GB total; --flow-logs recovers that by
	// counting both the sender's egress record and the receiver's ingress
	// record, each priced at this rate. Same-AZ transfer is free and is
	// never counted. Empty in a catalog generated before this field existed.
	CrossAZDataPricePerGB float64 `json:"cross_az_data_price_per_gb,omitempty"`
	// InterRegionDataOutPerGB is AWS's per-GB rate for data leaving this
	// region for another AWS region (transferType "InterRegion Outbound",
	// both endpoints an "AWS Region"), keyed by DESTINATION region code.
	// Rates vary by pair — e.g. from us-east-1 it is $0.02/GB to most
	// regions but $0.01 to us-east-2 and $0.05 to the EU Sovereign region —
	// so the whole per-destination matrix is stored. Billed one direction
	// only (egress). --flow-logs uses this to price inter-region egress it
	// can identify from a public destination address; empty in a catalog
	// generated before this field existed.
	InterRegionDataOutPerGB map[string]float64 `json:"inter_region_data_out_per_gb,omitempty"`
	NATDataPricePerGB       float64            `json:"nat_data_price_per_gb,omitempty"`
	// TransitGatewayDataPricePerGB is Transit Gateway's real per-GB data
	// processing rate for a VPC attachment (usagetype
	// "TransitGateway-Bytes") -- see model.Resource.TGWDataGB's doc
	// comment for how this combines with a "transit_gateway" resource's
	// declared traffic.
	TransitGatewayDataPricePerGB float64 `json:"transit_gateway_data_price_per_gb,omitempty"`
	// CloudWANVPCDataPricePerGB/CloudWANS2SVPNDataPricePerGB are AWS Cloud
	// WAN's real per-GB data processing rates for a VPC attachment and a
	// Site-to-Site VPN attachment respectively (usagetype "CloudWAN-Bytes",
	// filtered by "operation" == "CloudWANVPC"/"CloudWANS2SVPN" -- two
	// genuinely separate SKUs, not one shared rate) -- see
	// model.Resource.CloudWANDataGB's doc comment for how these combine
	// with a resource's declared traffic. Connect/TGW-peering attachments
	// have no such SKU at all (confirmed against the real bulk offer file),
	// so there's no equivalent field for those two types.
	CloudWANVPCDataPricePerGB       float64 `json:"cloudwan_vpc_data_price_per_gb,omitempty"`
	CloudWANS2SVPNDataPricePerGB    float64 `json:"cloudwan_s2s_vpn_data_price_per_gb,omitempty"`
	ElasticIPsPriceMonthly          float64 `json:"elastic_ips_price_monthly"`
	MultiAZMultiplier               float64 `json:"multi_az_multiplier"`
	RDSBackupRetentionPricePerGBDay float64 `json:"rds_backup_retention_price_per_gb_day"`
	// DocDBBackupRetentionPricePerGBDay is DocumentDB's own real "beyond free
	// allocation" backup storage rate (AmazonDocDB's "Storage Snapshot"
	// product family, usagetype suffix "BackupUsage") — a genuinely
	// separate SKU/rate from RDSBackupRetentionPricePerGBDay above, not a
	// reuse of it (confirmed against the real bulk offer file: $0.021/GB-day
	// in us-east-1 vs RDS's own distinct rate).
	DocDBBackupRetentionPricePerGBDay float64 `json:"docdb_backup_retention_price_per_gb_day,omitempty"`
	RetentionPricePerDayMonthly       float64 `json:"retention_price_per_day_monthly"`
	DynamoRCUPricePerUnitMonthly      float64 `json:"dynamo_rcu_price_per_unit_monthly"`
	DynamoWCUPricePerUnitMonthly      float64 `json:"dynamo_wcu_price_per_unit_monthly"`
	// DynamoRWCUPricePerUnitMonthly is Global Tables' replicated write
	// capacity unit rate — billed per replica region on top of the origin
	// region's own WCU (see pkg/cost.HourlyRate's "dynamodb_table" case for
	// how resource.DynamoReplicaCount combines with this).
	DynamoRWCUPricePerUnitMonthly float64 `json:"dynamo_rwcu_price_per_unit_monthly"`
	// DynamoTableClassMultiplier is a fixed ratio that isn't fetched from
	// AWS; kept only for binaries up to v0.2.32, which read it. Newer ones
	// use the Standard-IA rates below.
	DynamoTableClassMultiplier map[string]float64 `json:"dynamo_table_class_multiplier"`
	// Standard-Infrequent-Access table class rates (see
	// pkg/pricing.dynamoIARCUPriceMonthly).
	DynamoIARCUPricePerUnitMonthly  float64 `json:"dynamo_ia_rcu_price_per_unit_monthly,omitempty"`
	DynamoIAWCUPricePerUnitMonthly  float64 `json:"dynamo_ia_wcu_price_per_unit_monthly,omitempty"`
	DynamoIARWCUPricePerUnitMonthly float64 `json:"dynamo_ia_rwcu_price_per_unit_monthly,omitempty"`
	// UsageRateTiers holds AWS's volume ladder for the per-unit rates in
	// UsageBasedPerUnitRates that have one (same keys: "api_gateway",
	// "sqs", "kinesis_firehose", ...). A rate without an entry is flat.
	UsageRateTiers map[string][]DataTransferTier `json:"usage_rate_tiers,omitempty"`
	// DynamoStorageTiers is table storage per GB-month by table class
	// ("standard", "standard-infrequent-access"), as AWS publishes it.
	DynamoStorageTiers map[string][]DataTransferTier `json:"dynamo_storage_gb_month_tiers,omitempty"`
	OSHourlyMultiplier map[string]float64            `json:"os_hourly_multiplier"`
	// LCUHourlyRate is Load Balancer Capacity Units' real per-LCU-hour rate
	// keyed by load balancer family ("alb"/"nlb"/"gwlb") -- see
	// model.Resource.ConsumedLCUs' doc comment.
	LCUHourlyRate map[string]float64 `json:"lcu_hourly_rate,omitempty"`

	// ELBDataProcessedPerGB is Classic ELB's real, separate per-GB data-
	// processing rate — see pkg/pricing.elbDataProcessedPerGB's doc comment.
	// Only ever applied on top of the flat "elb" resourceHourly rate when a
	// real declared value exists (model.Resource.ELBDataProcessedGB, from a
	// --usage file), same "real usage in, never an assumed baseline" posture
	// as LCUHourlyRate above.
	ELBDataProcessedPerGB float64 `json:"elb_data_processed_per_gb,omitempty"`

	// FSxWindowsPerGBMonthly is FSx for Windows File Server's SSD, Single-AZ
	// per-GB monthly storage rate — combined with an assumed capacity into
	// resource_hourly["fsx_windows_file_system"], the same
	// fetched-rate-times-assumed-capacity pattern s3_bucket/efs_file_system
	// already use (see pkg/pricing's fetchFallbackResourceHourly). A zero
	// value just means "no real FSx rate fetched yet", same absent-field
	// semantics as every other field added after this catalog's first
	// version.
	FSxWindowsPerGBMonthly float64 `json:"fsx_windows_per_gb_monthly,omitempty"`

	// FSxWindowsMultiAZPerGBMonthly is FSxWindowsPerGBMonthly's real,
	// separate Multi-AZ SSD rate (~1.77x Single-AZ's, confirmed against the
	// real bulk offer file) — selected instead of FSxWindowsPerGBMonthly
	// when a real declared deployment_type/DeploymentType/deploymentType is
	// Multi-AZ (see model.Resource.MultiAZ's reuse for FSx, and
	// pkg/pricing.fsxWindowsMultiAZPerGBMonthly's doc comment).
	FSxWindowsMultiAZPerGBMonthly float64 `json:"fsx_windows_multiaz_per_gb_monthly,omitempty"`

	// EFSProvisionedThroughputPerMibpsMonthly is EFS Provisioned Throughput's
	// real, flat $/MiBps-month rate — a separate billed dimension from
	// storage, independent of stored capacity (see
	// model.Resource.EFSProvisionedThroughputMibps' doc comment).
	EFSProvisionedThroughputPerMibpsMonthly float64 `json:"efs_provisioned_throughput_per_mibps_monthly,omitempty"`

	// LightsailBundleMonthly is Lightsail's fixed monthly price per bundle_id
	// (e.g. "nano_2_0", "micro_2_0") — unlike every other instance-type-like
	// map in this catalog (ec2_hourly, rds_instance_hourly, ...), Lightsail's
	// whole value proposition is a flat, all-inclusive monthly bundle price,
	// not a per-hour compute rate, so this is stored and looked up as a
	// monthly figure directly (see pkg/pricing's lightsailBundleMonthlyPrices
	// doc comment for the fetch/parsing caveats). Linux/Unix bundles only —
	// see LightsailWindowsBundleMonthly for the Windows counterpart.
	LightsailBundleMonthly map[string]float64 `json:"lightsail_bundle_monthly,omitempty"`

	// LightsailWindowsBundleMonthly is LightsailBundleMonthly's Windows
	// counterpart, keyed by the same tier names — aws_lightsail_instance's
	// blueprint_id (not bundle_id) determines which applies (see
	// pkg/pricing's lightsailWindowsBundleMonthlyPrices doc comment; a
	// Windows bundle is a genuinely separate, ~90%-pricier SKU at the same
	// memory size, not a shared rate).
	LightsailWindowsBundleMonthly map[string]float64 `json:"lightsail_windows_bundle_monthly,omitempty"`

	// LightsailDatabaseBundleMonthly is Lightsail Database's fixed monthly
	// price per bundle_id tier ("micro", "micro_ha", "small", "small_ha",
	// "medium", "medium_ha", "large", "large_ha" — Terraform's bundle_id
	// generation suffix stripped the same way LightsailBundleMonthly's is,
	// see pkg/pricing's lightsailDatabaseGBToTier doc comment for which
	// tiers are confirmed real). A separate map from LightsailBundleMonthly
	// because Database bundle_ids and instance bundle_ids are two entirely
	// different real catalogs that happen to share a naming style.
	LightsailDatabaseBundleMonthly map[string]float64 `json:"lightsail_database_bundle_monthly,omitempty"`

	// WorkspacesAlwaysOnMonthly/WorkspacesAutoStopBaseMonthly are Amazon
	// WorkSpaces' real monthly rate per compute_type_name enum value (e.g.
	// "VALUE", "GRAPHICS_G6_4XLARGE"), Windows-with-Included-license
	// benchmarked (see pkg/pricing's workspacesMonthlyPrices doc comment
	// for why). AlwaysOn is a genuine flat monthly rate; AutoStop is only
	// the always-billed "User" base fee — the real per-hour usage
	// component on top of it isn't modeled, same documented-floor posture
	// as this catalog's Kinesis Data Analytics/Lambda/SQS/SNS rates.
	WorkspacesAlwaysOnMonthly     map[string]float64 `json:"workspaces_always_on_monthly,omitempty"`
	WorkspacesAutoStopBaseMonthly map[string]float64 `json:"workspaces_auto_stop_base_monthly,omitempty"`

	// CodeBuildFleetGeneralHourly/CodeBuildFleetCustomInstanceHourly/
	// CodeBuildFleetAttributeBasedHourly are aws_codebuild_fleet reserved
	// capacity's real 3-branch hourly rates (see pkg/pricing's
	// codebuildFleetGeneralHourlyPrices doc comment for the key formats
	// and why 3 separate maps, not one).
	CodeBuildFleetGeneralHourly        map[string]float64 `json:"codebuild_fleet_general_hourly,omitempty"`
	CodeBuildFleetCustomInstanceHourly map[string]float64 `json:"codebuild_fleet_custom_instance_hourly,omitempty"`
	CodeBuildFleetAttributeBasedHourly map[string]float64 `json:"codebuild_fleet_attribute_based_hourly,omitempty"`

	// SageMakerAppInstanceHourly/SageMakerAppTensorBoardHourly/
	// SageMakerAppCanvasSessionHourly are aws_sagemaker_app's real rates —
	// see pkg/pricing's sagemakerAppInstanceHourlyPrices doc comment for
	// which app_types each map covers and why they're split 3 ways
	// (per-instance-type, one fixed instance size, and a flat
	// non-instance-based session rate are three genuinely different real
	// billing shapes, not the same shape modeled three times).
	SageMakerAppInstanceHourly      map[string]float64 `json:"sagemaker_app_instance_hourly,omitempty"`
	SageMakerAppTensorBoardHourly   float64            `json:"sagemaker_app_tensorboard_hourly,omitempty"`
	SageMakerAppCanvasSessionHourly float64            `json:"sagemaker_app_canvas_session_hourly,omitempty"`

	// MediaConvertReservedSlotMonthly is AWS Elemental MediaConvert's real
	// flat monthly price per Reserved Transcode Slot (RTS) — see
	// pkg/pricing's mediaConvertReservedSlotMonthly doc comment for why
	// only RESERVED queues are priced, not the default ON_DEMAND ones.
	MediaConvertReservedSlotMonthly float64 `json:"media_convert_reserved_slot_monthly,omitempty"`

	// MediaLiveInputHourly/MediaLiveOutputHourly are AWS Elemental
	// MediaLive channel's real On-Demand hourly rates — see pkg/pricing's
	// mediaLiveInputHourlyPrices/mediaLiveOutputHourlyPrices doc comments
	// for the key formats and what's deliberately out of scope (Reserved
	// pricing, CDI inputs, MPEG-2/AV1 outputs, multiplex).
	MediaLiveInputHourly  map[string]float64 `json:"medialive_input_hourly,omitempty"`
	MediaLiveOutputHourly map[string]float64 `json:"medialive_output_hourly,omitempty"`

	// DAXNodeHourly is DynamoDB Accelerator's on-demand hourly rate per node
	// type (e.g. "dax.r4.large") — node types range too widely in price
	// (t3.small to r5.24xlarge) for one shared rate, same reasoning as
	// LightsailBundleMonthly.
	DAXNodeHourly map[string]float64 `json:"dax_node_hourly,omitempty"`

	// MQBrokerHourlyByEngine is Amazon MQ's real on-demand hourly rate per
	// broker instance type (e.g. "m5.large"), nested under
	// model.MQBrokerKey(engine, multiAZ) — instance types range too widely
	// in price for one shared rate (same reasoning as DAXNodeHourly), and
	// the same instance type also varies by real declared engine_type/
	// deployment_mode (see model.Resource.MQEngineType's doc comment).
	MQBrokerHourlyByEngine map[string]map[string]float64 `json:"mq_broker_hourly_by_engine,omitempty"`

	// DirectoryServiceHourly is AWS Directory Service's real on-demand
	// hourly rate per model.DirectoryServiceKey(type, size, edition) — see
	// model.Resource.DirectoryServiceType's doc comment for the real
	// $0.05-$0.325/hr spread this replaces a single flat benchmark figure
	// with.
	DirectoryServiceHourly map[string]float64 `json:"directory_service_hourly,omitempty"`

	// QuickSightUserMonthly is Amazon QuickSight's real flat per-user
	// monthly subscription rate, keyed by the normalized (lowercased, same
	// as every other string-keyed map here — see normalizePriceMap) real
	// user_role/userRole this catalog understands ("reader"/"reader_pro"/
	// "author_pro" — see model.Resource.QuickSightUserRole's doc comment
	// for why the other real enum values have no entry here at all rather
	// than a $0/guessed one).
	QuickSightUserMonthly map[string]float64 `json:"quicksight_user_monthly,omitempty"`

	// BackupVaultWarmStorageGBMonthly/BackupVaultColdStorageGBMonthly are
	// AWS Backup's real per-GB-month storage rates, keyed by a normalized
	// protected-resource-type (see pkg/pricing.backupVaultResourceTypeKey's
	// doc comment). Round 19 replaced the old single flat
	// BackupVaultPerGBMonthly + assumed-capacity heuristic (the same
	// pattern FSxWindowsPerGBMonthly still uses) after discovering it was
	// silently broken — AWS's real rate is per-resource-type (a confirmed
	// 10x spread) and per-tier, not a single number, and the fetcher's old
	// usagetype filter no longer matched anything in the real bulk offer
	// file at all, so every backup_vault was silently priced $0 with no
	// error. No assumed-capacity
	// fallback exists now — see cost.PriceCatalog.UsageBasedMonthly's
	// "backup_vault" case and usageOnlyNoFallbackTypes.
	BackupVaultWarmStorageGBMonthly map[string]float64 `json:"backup_vault_warm_storage_gb_monthly,omitempty"`
	BackupVaultColdStorageGBMonthly map[string]float64 `json:"backup_vault_cold_storage_gb_monthly,omitempty"`

	// BackupApplianceNodeMonthly, BackupApplianceSnapshotFee,
	// BackupApplianceLogBackupRecoveryPointHourly and
	// BackupApplianceCopyToAppliancePerGB are the backup appliance's (AWS
	// Backup for on-premises and self-managed workloads) per-node monthly
	// fee, fixed fee per local snapshot, local log-backup fee per
	// recovery-point-hour and per-GB copy from a vault back to the
	// appliance, the last three keyed like the vault storage maps above (see
	// pkg/pricing.backupApplianceFees). Each is priced only from a --usage
	// file count.
	BackupApplianceNodeMonthly                  float64            `json:"backup_appliance_node_monthly,omitempty"`
	BackupApplianceSnapshotFee                  map[string]float64 `json:"backup_appliance_snapshot_fee,omitempty"`
	BackupApplianceLogBackupRecoveryPointHourly map[string]float64 `json:"backup_appliance_log_backup_recovery_point_hourly,omitempty"`
	BackupApplianceCopyToAppliancePerGB         map[string]float64 `json:"backup_appliance_copy_to_appliance_per_gb,omitempty"`

	// SageMakerNotebookHourly is SageMaker's on-demand hourly rate per
	// classic notebook instance type (e.g. "ml.t3.medium") — same
	// "range too widely for one shared rate" reasoning as DAXNodeHourly.
	SageMakerNotebookHourly map[string]float64 `json:"sagemaker_notebook_hourly,omitempty"`

	// SageMakerEndpointHourly is SageMaker's on-demand hourly rate per
	// real-time inference endpoint instance type (e.g. "ml.m5.xlarge") —
	// same "range too widely for one shared rate" reasoning as
	// SageMakerNotebookHourly. Only usable once the Terraform parser can
	// resolve an aws_sagemaker_endpoint's instance_type via its
	// aws_sagemaker_endpoint_configuration cross-reference (see
	// pkg/parser's sagemakerEndpointConfigIndex).
	SageMakerEndpointHourly map[string]float64 `json:"sagemaker_endpoint_hourly,omitempty"`

	// SageMakerMLStorageGBMonthly is SageMaker's per-GB-month ML storage
	// rate — the gp2 volume a classic notebook instance carries
	// (volume_size, default 5 GB) and an instance-based real-time endpoint
	// production variant optionally carries (volume_size_in_gb). Both bill
	// at the same real rate (usagetype "Notebk:VolumeUsage.gp2" /
	// "Host:VolumeUsage.gp2"). Zero when a pre-this-field catalog is loaded
	// — HourlyRate's sagemaker_notebook / sagemaker_endpoint cases then add
	// nothing, exactly as before.
	SageMakerMLStorageGBMonthly float64 `json:"sagemaker_ml_storage_gb_monthly,omitempty"`

	// KinesisAnalyticsRunningStorageGBMonthly is Amazon Managed Service for
	// Apache Flink's running-application-storage rate ($/GB-month, usagetype
	// "RunningApplicationStorage"). AWS allocates 50 GB per KPU; HourlyRate's
	// kinesis_analytics_application storage term multiplies this by 50 and
	// by the app's KPU count. Zero when a pre-this-field catalog is loaded —
	// the storage term then adds nothing, exactly as before.
	KinesisAnalyticsRunningStorageGBMonthly float64 `json:"kinesis_analytics_running_storage_gb_monthly,omitempty"`

	// CloudSearchInstanceHourly is CloudSearch's on-demand hourly rate per
	// search instance type (e.g. "search.small").
	CloudSearchInstanceHourly map[string]float64 `json:"cloudsearch_instance_hourly,omitempty"`

	// FinSpaceKxNodeHourly is FinSpace Managed kdb's on-demand hourly rate
	// per Kx cluster node type (e.g. "kx.s.2xlarge").
	FinSpaceKxNodeHourly map[string]float64 `json:"finspace_kx_node_hourly,omitempty"`

	// LightsailContainerServicePowerHourly is Lightsail Container Service's
	// hourly rate per power tier (e.g. "nano", "micro" ... "xlarge") for a
	// single node — multiplied by the real declared scale (node count) via
	// the generic resourceCount multiplier, same as Redshift's node_type/
	// number_of_nodes.
	LightsailContainerServicePowerHourly map[string]float64 `json:"lightsail_container_service_power_hourly,omitempty"`

	// AppStreamImageBuilderInstanceHourly is AppStream's on-demand hourly
	// rate per instance type for the ImageBuilder instance function
	// specifically (e.g. "stream.standard.large") — a separate real rate
	// from AppStreamFleetInstanceHourly's Fleet instance function, even for
	// the same instance type string.
	AppStreamImageBuilderInstanceHourly map[string]float64 `json:"appstream_image_builder_instance_hourly,omitempty"`

	// APIGatewayStageCacheHourly is API Gateway's hourly rate per stage
	// cache cluster size, keyed by the real declared cache_cluster_size
	// string exactly as Terraform's enum expresses it ("0.5", "1.6", "6.1",
	// "13.5", "28.4", "58.2", "118", "237") — matched directly against the
	// real bulk offer file's cacheMemorySizeGb attribute, not the
	// usagetype's own (slightly different, rounded) embedded GB label.
	APIGatewayStageCacheHourly map[string]float64 `json:"api_gateway_stage_cache_hourly,omitempty"`

	// DirectConnectPortHourly is a dedicated Direct Connect port's hourly
	// fee per bandwidth ("1g", "10g", "100g", "400g").
	DirectConnectPortHourly map[string]float64 `json:"direct_connect_port_hourly,omitempty"`

	// MWAAComponentHourly is Managed Workflows for Apache Airflow's hourly
	// rate per "<tier>_<component>" (e.g. "small_environment",
	// "small_scheduler") — an environment's real total is the sum of
	// whichever of its tier's Environment/Scheduler/WebServer/Worker keys
	// exist (see pkg/pricing.mwaaComponentHourlyPrices's doc comment for
	// why "micro" only ever has one).
	MWAAComponentHourly map[string]float64 `json:"mwaa_component_hourly,omitempty"`

	// ECRPerGBMonthly is Amazon ECR's standard per-GB monthly storage
	// rate — combined with an assumed capacity into
	// resource_hourly["ecr_repository"], same pattern as
	// FSxWindowsPerGBMonthly.
	ECRPerGBMonthly float64 `json:"ecr_per_gb_monthly,omitempty"`

	// FSxLustrePerGBMonthly is FSx for Lustre's Persistent/SSD/50MB-per-TiB
	// per-GB monthly storage rate — combined with an assumed capacity into
	// resource_hourly["fsx_lustre_file_system"], same pattern as
	// FSxWindowsPerGBMonthly. This is also the pre-regen / unrecognized-tier
	// fallback rate for a real declared storage_capacity (see the
	// "fsx_lustre_file_system" HourlyRate case) — FSxLustreStorageTierPerGBMonthly
	// below is preferred whenever the real declared storage_type/
	// per_unit_storage_throughput resolves a real tier.
	FSxLustrePerGBMonthly float64 `json:"fsx_lustre_per_gb_monthly,omitempty"`

	// FSxLustreStorageTierPerGBMonthly is FSx for Lustre's real per-GB
	// monthly storage rate, keyed by "<storage_type>|<per_unit_storage_
	// throughput>" (see fsxLustreStorageTierPerGBMonthly's doc comment for
	// the full key format including the "_read" drive-cache-type suffix) —
	// Lustre's declared throughput selects a genuinely different storage
	// rate outright, unlike Windows/OpenZFS/ONTAP where throughput is a
	// separate additive surcharge. Preferred over the flat
	// FSxLustrePerGBMonthly rate above whenever the real declared tier
	// resolves; falls back to it (today's pre-round-46 behavior) for
	// INTELLIGENT_TIERING storage, an unrecognized tier, or a pre-regen
	// catalog.
	FSxLustreStorageTierPerGBMonthly map[string]float64 `json:"fsx_lustre_storage_tier_per_gb_monthly,omitempty"`

	// FSxLustreScratchPerGBMonthly is FSx for Lustre's Scratch SSD per-GB
	// monthly storage rate (SCRATCH_1 and SCRATCH_2 share it), the rate a
	// Lustre file system bills under AWS's default deployment type. Absent
	// where AWS publishes no Scratch row (ap-east-2), and in a catalog
	// generated before this field existed: a Scratch file system is then
	// unpriced, never billed at a Persistent rate.
	FSxLustreScratchPerGBMonthly float64 `json:"fsx_lustre_scratch_per_gb_monthly,omitempty"`

	// ECRPublicPerGBMonthly is Amazon ECR Public's per-GB monthly storage
	// rate — combined with an assumed capacity into
	// resource_hourly["ecr_public_repository"], same pattern as
	// ECRPerGBMonthly (private ECR).
	ECRPublicPerGBMonthly float64 `json:"ecr_public_per_gb_monthly,omitempty"`
	// ECRPublicFreeGBMonthly is the always-free storage allowance before
	// ECRPublicPerGBMonthly applies (50 GB-month in us-east-1).
	ECRPublicFreeGBMonthly float64 `json:"ecr_public_free_gb_monthly,omitempty"`

	// CognitoMAUTiers is Cognito user pools' per-monthly-active-user
	// price ladder by feature plan ("lite", "essentials", "plus"), counted
	// after the free MAUs (AmazonCognito usagetypes CognitoLiteMAU,
	// CognitoEssentialsMAU, CognitoPlusMAU). UpToGB is the MAU count where
	// a rung ends. CognitoFreeMAU is the always-free allowance for Lite and
	// Essentials (10,000 per account; Plus has none).
	CognitoMAUTiers map[string][]DataTransferTier `json:"cognito_mau_tiers,omitempty"`
	CognitoFreeMAU  float64                       `json:"cognito_free_mau,omitempty"`
	// CloudFrontFunctionFreeExecutions is how many CloudFront Function
	// executions a month are free before usage_based_per_unit_rates
	// ["cloudfront_function"] applies (2,000,000).
	CloudFrontFunctionFreeExecutions float64 `json:"cloudfront_function_free_executions,omitempty"`

	// FSxOpenZFSPerGBMonthly/FSxONTAPPerGBMonthly are FSx for OpenZFS/NetApp
	// ONTAP's Single-AZ SSD per-GB monthly storage rates — combined with an
	// assumed capacity into resource_hourly["fsx_openzfs_file_system"]/
	// ["fsx_ontap_file_system"], same pattern as FSxWindowsPerGBMonthly.
	FSxOpenZFSPerGBMonthly float64 `json:"fsx_openzfs_per_gb_monthly,omitempty"`
	FSxONTAPPerGBMonthly   float64 `json:"fsx_ontap_per_gb_monthly,omitempty"`

	// FSxOpenZFSMultiAZPerGBMonthly/FSxONTAPMultiAZPerGBMonthly are
	// FSxOpenZFSPerGBMonthly/FSxONTAPPerGBMonthly's real, separate Multi-AZ
	// SSD rates — exactly 2x their Single-AZ counterparts, confirmed
	// against the real bulk offer file. Selected instead of the Single-AZ
	// fields above when a real declared deployment_type/DeploymentType/
	// deploymentType is Multi-AZ, same mechanism as
	// FSxWindowsMultiAZPerGBMonthly. FSx for Lustre has no Multi-AZ SKU in
	// the real bulk data, so there's no Lustre counterpart.
	FSxOpenZFSMultiAZPerGBMonthly float64 `json:"fsx_openzfs_multiaz_per_gb_monthly,omitempty"`
	FSxONTAPMultiAZPerGBMonthly   float64 `json:"fsx_ontap_multiaz_per_gb_monthly,omitempty"`

	// FSxWindowsThroughputCapacityPerMibpsMonthly/FSxOpenZFSThroughputCapacityPerMibpsMonthly/
	// FSxONTAPThroughputCapacityPerMibpsMonthly (and their MultiAZ
	// counterparts below) are FSx for Windows/OpenZFS/NetApp ONTAP's real,
	// separate provisioned-throughput rates ($/MiBps-month, confirmed
	// against the real bulk offer file as distinct "ThroughputCapacity"/
	// "ThroughputCapacity.*" usagetypes) — a genuinely separate billed
	// dimension from the per-GB storage rates above, applied against a real
	// declared throughput_capacity/ThroughputCapacity/throughputCapacity
	// (model.Resource.FSxThroughputCapacity's doc comment), independent of
	// stored capacity. FSx for Lustre has no counterpart: its throughput
	// selection changes which per-GB storage tier rate applies instead of
	// adding a separate flat surcharge (see fsxLustrePerGBMonthly's doc
	// comment).
	FSxWindowsThroughputCapacityPerMibpsMonthly float64 `json:"fsx_windows_throughput_capacity_per_mibps_monthly,omitempty"`
	FSxOpenZFSThroughputCapacityPerMibpsMonthly float64 `json:"fsx_openzfs_throughput_capacity_per_mibps_monthly,omitempty"`
	FSxONTAPThroughputCapacityPerMibpsMonthly   float64 `json:"fsx_ontap_throughput_capacity_per_mibps_monthly,omitempty"`

	// FSxWindowsMultiAZThroughputCapacityPerMibpsMonthly/FSxOpenZFSMultiAZThroughputCapacityPerMibpsMonthly/
	// FSxONTAPMultiAZThroughputCapacityPerMibpsMonthly are the above three's
	// real, separate Multi-AZ provisioned-throughput rates — confirmed
	// against the real bulk offer file (Windows: ~2x Single-AZ's rate,
	// $4.50/MiBps-mo vs $2.20/MiBps-mo in us-east-1).
	FSxWindowsMultiAZThroughputCapacityPerMibpsMonthly float64 `json:"fsx_windows_multiaz_throughput_capacity_per_mibps_monthly,omitempty"`
	FSxOpenZFSMultiAZThroughputCapacityPerMibpsMonthly float64 `json:"fsx_openzfs_multiaz_throughput_capacity_per_mibps_monthly,omitempty"`
	FSxONTAPMultiAZThroughputCapacityPerMibpsMonthly   float64 `json:"fsx_ontap_multiaz_throughput_capacity_per_mibps_monthly,omitempty"`

	// FSxProvisionedThroughputPerMibpsMonthly / FSxProvisionedIOPSPerMonthly
	// are the deployment-generation- and HA-topology-specific provisioned
	// throughput ($/MBps-month) and user-provisioned SSD IOPS
	// ($/IOPS-month) rates, keyed "<windows|openzfs|ontap>|<deploymentOption>"
	// (the AmazonFSx bulk file's raw lower-cased deploymentOption, e.g.
	// "single-az", "multi-az", "single-az_2n", "single-az_2n-2",
	// "multi-az-2", "single-az_2", "single-az_ha"). The scalar
	// Fsx*ThroughputCapacityPerMibpsMonthly fields above are a coarse
	// single-vs-multi collapse that misprices Gen-2 / HA deployments
	// (ONTAP Gen-2 Single-AZ is 2.2x Gen-1); HourlyRate prefers this map and
	// falls back to the scalars for a key absent pre-regen. The IOPS map has
	// no scalar predecessor — a key absent (pre-regen) means the surcharge
	// is simply not added.
	FSxProvisionedThroughputPerMibpsMonthly map[string]float64 `json:"fsx_provisioned_throughput_per_mibps_monthly,omitempty"`
	FSxProvisionedIOPSPerMonthly            map[string]float64 `json:"fsx_provisioned_iops_per_monthly,omitempty"`

	// AuroraServerlessV2ACUHourly is Aurora Serverless v2's per-ACU hourly
	// rate (identical for Aurora MySQL/PostgreSQL) — looked up directly at
	// HourlyRate time, combined with an assumed 0.5 ACU baseline, when an
	// rds/rds_cluster/rds_cluster_instance resource's instance_class is
	// "db.serverless" (see pkg/pricing.auroraServerlessV2ACUHourly's doc
	// comment).
	AuroraServerlessV2ACUHourly float64 `json:"aurora_serverless_v2_acu_hourly,omitempty"`
	// AuroraServerlessV2ACUHourlyIOOptimized is the same rate at the
	// I/O-Optimized storage basis (usagetype
	// "Aurora:ServerlessV2IOOptimizedUsage", an exact 1.333x over Standard)
	// — applied when the db.serverless instance's owning cluster's
	// storage_type is "aurora-iopt1". Falls back to the Standard rate when
	// absent (pre-regen).
	AuroraServerlessV2ACUHourlyIOOptimized float64 `json:"aurora_serverless_v2_acu_hourly_io_optimized,omitempty"`

	// AuroraServerlessV1ACUHourly is Aurora Serverless v1's per-ACU hourly
	// rate — a genuinely different, cheaper SKU from v2's above (confirmed
	// against the real bulk offer file: $0.06/ACU-hr vs v2's $0.12/ACU-hr in
	// us-east-1). Unlike v2, v1's capacity is declared directly on the
	// rds_cluster resource itself (engine_mode="serverless" +
	// scaling_configuration.min_capacity), not a separate
	// rds_cluster_instance — see pkg/cost.HourlyRate's "rds_cluster" case.
	AuroraServerlessV1ACUHourly float64 `json:"aurora_serverless_v1_acu_hourly,omitempty"`

	// GlueStandardDPUHourly/GlueMemoryOptimizedDPUHourly are AWS Glue's two
	// per-DPU-hour ETL job rates (see pkg/pricing.glueDPUHourlyRates' doc
	// comment) — a glue_job resource's worker_type determines both how many
	// DPUs it consumes per worker and which of these two rates applies (see
	// pkg/cost.HourlyRate's "glue_job" case).
	GlueStandardDPUHourly        float64 `json:"glue_standard_dpu_hourly,omitempty"`
	GlueMemoryOptimizedDPUHourly float64 `json:"glue_memory_optimized_dpu_hourly,omitempty"`

	// MSKBrokerInstanceHourly is MSK's real per-broker-type on-demand
	// hourly rate, keyed by instance type (e.g. "kafka.m5.large") — see
	// pkg/pricing.mskBrokerInstanceHourlyPrices' doc comment for why this
	// has to be parsed out of usagetype instead of read off a dedicated
	// attribute the way EC2/RDS instance types are. MSKStorageGBMonthly is
	// the separate, genuinely distinct per-broker EBS storage rate (GP2) —
	// see pkg/cost.HourlyRate's "msk_cluster" case for how both combine
	// with a cluster's real number_of_broker_nodes.
	MSKBrokerInstanceHourly map[string]float64 `json:"msk_broker_instance_hourly,omitempty"`
	MSKStorageGBMonthly     float64            `json:"msk_storage_gb_monthly,omitempty"`
	// MSKStorageThroughputPerMibpsMonthly is MSK's real provisioned storage
	// throughput rate ($/MiBps-month, usagetype "Kafka.Throughput") — a
	// separate billed dimension, only when a broker's EBS
	// provisioned_throughput block is enabled. AWS bills the full declared
	// volume_throughput per broker (no baseline subtraction — confirmed
	// against the MSK pricing page's own example: 3 brokers x 300 MB/s x
	// $0.08 = $72/mo). Requires kafka.m5.4xlarge or larger.
	MSKStorageThroughputPerMibpsMonthly float64 `json:"msk_storage_throughput_per_mibps_monthly,omitempty"`

	// ElastiCacheServerlessECPUHourly/ElastiCacheServerlessStorageGBHourly
	// are ElastiCache Serverless's two real per-engine on-demand rates
	// (ECPU-hour compute, GB-hour storage), each keyed by lowercased engine
	// ("redis"/"memcached"/"valkey" — genuinely different rates per engine,
	// see pkg/pricing.elastiCacheServerlessRates' doc comment). See
	// pkg/cost.HourlyRate's "elasticache_serverless" case for AWS's real
	// metering floors (no ECPU floor at all; a real, engine-dependent
	// storage floor).
	ElastiCacheServerlessECPUHourly      map[string]float64 `json:"elasticache_serverless_ecpu_hourly,omitempty"`
	ElastiCacheServerlessStorageGBHourly map[string]float64 `json:"elasticache_serverless_storage_gb_hourly,omitempty"`

	// RedshiftNodeInstanceHourly is Redshift's real per-node-type on-demand
	// hourly rate (e.g. "ra3.xlplus") — see
	// pkg/pricing.redshiftNodeInstanceHourlyPrices' doc comment. Replaces
	// the old flat ra3.large-only representative rate.
	RedshiftNodeInstanceHourly map[string]float64 `json:"redshift_node_instance_hourly,omitempty"`

	// RedshiftNodeInstanceReservedHourly is the 1-year no-upfront Reserved
	// Node rate, keyed identically to RedshiftNodeInstanceHourly — feeds
	// pkg/cost.PriceCatalog.ReservedSavingsHourly for a "redshift"
	// resource against the account's held Reserved Nodes. See
	// pkg/pricing.redshiftNodeInstanceReservedPrices.
	RedshiftNodeInstanceReservedHourly map[string]float64 `json:"redshift_node_instance_reserved_1yr_no_upfront_hourly,omitempty"`

	// OpenSearchInstanceHourly is OpenSearch/Elasticsearch's real
	// per-data-node-instance-type on-demand hourly rate (e.g.
	// "m5.large.search") — see pkg/pricing.openSearchInstanceHourlyPrices'
	// doc comment. Prices data nodes only; dedicated master nodes are a
	// real, separate AWS charge this catalog doesn't model. Replaces the
	// old flat m5.large.search-only representative rate.
	OpenSearchInstanceHourly map[string]float64 `json:"opensearch_instance_hourly,omitempty"`
	// OpenSearchExtendedSupportHourly is the per-instance-hour Extended
	// Support surcharge (usagetype EnhancedOSExtendedSupport:<type>), keyed
	// like OpenSearchInstanceHourly. Applied on top of the instance rate for
	// engine versions in an instance-priced Extended Support window (see
	// pkg/cost's openSearchExtendedSupport).
	OpenSearchExtendedSupportHourly map[string]float64 `json:"opensearch_extended_support_hourly,omitempty"`
	// RDSExtendedSupportHourly is RDS / Aurora Extended Support, keyed by
	// the usagetype part after "ExtendedSupport:" ("Yr1-Yr2:MySQL5.7",
	// "Yr3:ASv2:AuroraPostgreSQL13"): $ per vCPU-hour for provisioned
	// instances, per ACU-hour for Aurora Serverless v2 (ASv2 keys).
	RDSExtendedSupportHourly map[string]float64 `json:"rds_extended_support_hourly,omitempty"`
	// ElastiCacheExtendedSupportHourly is ElastiCache (Redis OSS) Extended
	// Support per node-hour, keyed "Yr1_Yr2:cache.m5.large" /
	// "Yr3:cache.m5.large".
	ElastiCacheExtendedSupportHourly map[string]float64 `json:"elasticache_extended_support_hourly,omitempty"`

	// OpenSearchInstanceReservedHourly is the 1-year no-upfront Reserved
	// Instance rate, keyed identically to OpenSearchInstanceHourly — feeds
	// pkg/cost.PriceCatalog.ReservedSavingsHourly for an "opensearch_domain"
	// resource against held Reserved Instances (es:DescribeReservedInstances).
	// See pkg/pricing.openSearchInstanceReservedPrices.
	OpenSearchInstanceReservedHourly map[string]float64 `json:"opensearch_instance_reserved_1yr_no_upfront_hourly,omitempty"`

	// OpenSearchStorageGBMonthly is OpenSearch/Elasticsearch's real
	// per-data-node EBS storage rate, keyed by ebs_options.volume_type
	// ("standard"/"gp2"/"io1"/"gp3") — see
	// pkg/pricing.openSearchStorageGBMonthly's doc comment. Combines with
	// OpenSearchInstanceHourly (and, separately,
	// dedicated_master_type/warm_type via the same instance map) in
	// pkg/cost.HourlyRate's "opensearch_domain" case.
	OpenSearchStorageGBMonthly map[string]float64 `json:"opensearch_storage_gb_monthly,omitempty"`

	// ElastiCacheNodeEngineHourly is ElastiCache (classic)'s real
	// per-node-type-per-engine on-demand hourly rate, keyed
	// "<node_type>_<engine>" (e.g. "cache.r6g.large_redis") — same
	// composed-key convention pkg/cost.HourlyRate's "memorydb_cluster"
	// case already uses, since engine changes the price for the same node
	// type. See pkg/pricing.elastiCacheNodeEngineHourlyPrices' doc
	// comment. Replaces the old flat cache.t3.micro/Redis-only
	// representative rate.
	ElastiCacheNodeEngineHourly map[string]float64 `json:"elasticache_node_engine_hourly,omitempty"`

	// ElastiCacheNodeEngineReservedHourly is the 1-year no-upfront Reserved
	// Cache Node rate, keyed identically to ElastiCacheNodeEngineHourly —
	// feeds pkg/cost.PriceCatalog.ReservedSavingsHourly for an
	// "elasticache_cluster" resource against held Reserved Cache Nodes. See
	// pkg/pricing.elastiCacheNodeEngineReservedPrices.
	ElastiCacheNodeEngineReservedHourly map[string]float64 `json:"elasticache_node_engine_reserved_1yr_no_upfront_hourly,omitempty"`

	// TimestreamInfluxDBInstanceHourly is Timestream for InfluxDB's
	// on-demand hourly rate per Single-AZ instance type (e.g.
	// "db.influx.medium") — instance types range too widely in price
	// (medium ~$0.12/hr to 24xlarge over $11/hr) for one shared rate, same
	// reasoning as DAXNodeHourly.
	TimestreamInfluxDBInstanceHourly map[string]float64 `json:"timestream_influxdb_instance_hourly,omitempty"`

	// TimestreamInfluxDBInstanceMultiAZHourly is
	// TimestreamInfluxDBInstanceHourly's real, separate Multi-AZ rate
	// (exactly 2x Single-AZ's for every instance type, confirmed against
	// the real bulk offer file) — selected instead when a real declared
	// deployment_type/DeploymentType/deploymentType is
	// "WITH_MULTIAZ_STANDBY" (see model.Resource.MultiAZ's reuse here and
	// pkg/pricing.timestreamInfluxDBInstanceMultiAZHourlyPrices's doc
	// comment).
	TimestreamInfluxDBInstanceMultiAZHourly map[string]float64 `json:"timestream_influxdb_instance_multiaz_hourly,omitempty"`

	// TimestreamInfluxDBStorageGBMonthly is Timestream for InfluxDB's
	// per-GB-month storage rate (the "Influx Optimized Storage" product
	// family), keyed "<t1|t2|t3>|<single-az|multi-az>" — db_storage_type
	// selects the IOPS tier (T1/T2/T3 = 3000/12000/16000 provisioned IOPS,
	// $0.10/$0.35/$0.50 Single-AZ, doubled Multi-AZ) and Multi-AZ doubles
	// it, so both dimensions key the map. Empty when a pre-this-field
	// catalog is loaded — HourlyRate's timestream_influxdb_instance case
	// then adds no storage term, exactly as before.
	TimestreamInfluxDBStorageGBMonthly map[string]float64 `json:"timestream_influxdb_storage_gb_monthly,omitempty"`

	// KendraIndexEditionHourly is Amazon Kendra's per-hour base capacity
	// fee keyed "developer"/"enterprise" (see
	// pkg/pricing.kendraIndexEditionHourlyPrices's doc comment for why
	// Enterprise Edition has two candidate usagetypes and which one this
	// picks).
	KendraIndexEditionHourly map[string]float64 `json:"kendra_index_edition_hourly,omitempty"`

	// KendraCapacityUnitHourly is Amazon Kendra's per-hour rate for an
	// additional query / storage capacity unit on an Enterprise-edition
	// index, keyed "query"/"storage" (both $0.70/hr in us-east-1, additive
	// on top of KendraIndexEditionHourly["enterprise"]). Empty when a
	// pre-this-field catalog is loaded — the kendra_index case then adds no
	// capacity-unit term.
	KendraCapacityUnitHourly map[string]float64 `json:"kendra_capacity_unit_hourly,omitempty"`

	// EMRInstanceTypeHourly is EMR's per-instance-hour markup fee keyed by
	// EC2 instance type (e.g. "m5.xlarge") — added on top of that type's
	// EC2Hourly rate at HourlyRate time for an emr_cluster resource (see
	// pkg/pricing.emrInstanceTypeHourly's doc comment).
	EMRInstanceTypeHourly map[string]float64 `json:"emr_instance_type_hourly,omitempty"`

	// MemoryDBNodeEngineHourly is MemoryDB's on-demand hourly rate keyed
	// "<node type>_<engine>" (e.g. "db.r6g.large_redis") — engine (Redis vs.
	// Valkey) genuinely changes the price for the same node type (see
	// pkg/pricing.memoryDBNodeEngineHourlyPrices's doc comment).
	MemoryDBNodeEngineHourly map[string]float64 `json:"memorydb_node_engine_hourly,omitempty"`

	// MemoryDBNodeEngineReservedHourly is MemoryDBNodeEngineHourly's 1-year
	// no-upfront Reserved Node counterpart, keyed identically. Empty when a
	// pre-this-field catalog is loaded — ReservedSavingsHourly's
	// "memorydb_cluster" case then returns (0, false) and
	// ruleReservedCapacityCandidate falls back to the unquantified nudge,
	// exactly as EC2/RDS already do when a reserved rate is missing.
	MemoryDBNodeEngineReservedHourly map[string]float64 `json:"memorydb_node_engine_reserved_1yr_no_upfront_hourly,omitempty"`

	// ManagedBlockchainNodeHourly is AWS Managed Blockchain's on-demand
	// hourly rate per peer node instance type (e.g. "bc.t3.small").
	ManagedBlockchainNodeHourly map[string]float64 `json:"managed_blockchain_node_hourly,omitempty"`

	// M2InstanceEngineHourly is AWS M2 (Mainframe Modernization)'s on-demand
	// environment hourly rate keyed "<instance_type>_<engine_type>" (e.g.
	// "m5.large_microfocus") — engine_type (Micro Focus's Enterprise Server
	// vs. Blu Age Runtime) genuinely changes the price for the same instance
	// type, same composed-key convention as MemoryDBNodeEngineHourly. See
	// pkg/pricing.m2InstanceEngineHourlyPrices' doc comment. Combined with a
	// real high_availability_config.desired_capacity instance count at
	// HourlyRate time via resource.Count, same as msk_cluster's
	// number_of_broker_nodes.
	M2InstanceEngineHourly map[string]float64 `json:"m2_instance_engine_hourly,omitempty"`

	// GameLiftInstanceHourly is GameLift's on-demand hourly rate per fleet
	// EC2 instance type — billed under GameLift's own service code, not a
	// markup on top of EC2Hourly the way EMR's is (see
	// pkg/pricing.gameliftInstanceHourlyPrices's doc comment).
	GameLiftInstanceHourly map[string]float64 `json:"gamelift_instance_hourly,omitempty"`

	// NeptuneServerlessNCUHourly is Neptune Serverless's per-NCU hourly rate
	// — combined with an assumed 1 NCU floor at HourlyRate time for a
	// neptune_cluster_instance whose instance_class is "db.serverless"
	// (same architecture as AuroraServerlessV2ACUHourly above).
	NeptuneServerlessNCUHourly float64 `json:"neptune_serverless_ncu_hourly,omitempty"`

	// FargateVCPUHourly/FargateGBHourly are Fargate's raw per-vCPU-hour and
	// per-GB-hour rates, un-combined — unlike ResourceHourly["ecs_service"]/
	// ["ecs_task_definition"]/["eks_fargate_profile"] (which bake in a fixed
	// 0.25vCPU/0.5GB assumed task size at fetch time, see
	// pkg/pricing.fargateTaskHourly), these two are multiplied directly
	// against a "k8s_workload" resource's real declared PodVCPU/PodMemoryGB
	// (a rendered Kubernetes manifest's pod spec, see
	// pkg/parser/kubernetes.go) — same "store the raw per-unit rate, apply
	// the real declared size at HourlyRate time" architecture as
	// AuroraServerlessV2ACUHourly/NeptuneServerlessNCUHourly above.
	FargateVCPUHourly float64 `json:"fargate_vcpu_hourly,omitempty"`
	FargateGBHourly   float64 `json:"fargate_gb_hourly,omitempty"`

	// FargateARMVCPUHourly/FargateARMGBHourly and
	// FargateWindowsVCPUHourly/FargateWindowsGBHourly/FargateWindowsOSHourly
	// are FargateVCPUHourly/FargateGBHourly's ARM64/Graviton and Windows
	// counterparts — genuinely separate real SKUs, not a multiplier applied
	// to the Linux/x86 rate (see pkg/pricing.fargateARMVCPUHourly/
	// fargateWindowsVCPUHourly's doc comments). FargateWindowsOSHourly is a
	// third, separate real per-vCPU Windows OS license fee billed on top of
	// the Windows vCPU/GB rates (see pkg/pricing.fargateWindowsOSHourly's
	// doc comment) — used only for "ecs_service"/"ecs_task_definition"
	// (never combined for k8s_workload, which has no AWS-specific
	// runtime_platform equivalent in a Kubernetes pod spec).
	FargateARMVCPUHourly     float64 `json:"fargate_arm_vcpu_hourly,omitempty"`
	FargateARMGBHourly       float64 `json:"fargate_arm_gb_hourly,omitempty"`
	FargateWindowsVCPUHourly float64 `json:"fargate_windows_vcpu_hourly,omitempty"`
	FargateWindowsGBHourly   float64 `json:"fargate_windows_gb_hourly,omitempty"`
	FargateWindowsOSHourly   float64 `json:"fargate_windows_os_hourly,omitempty"`

	// FargateEphemeralStorageGBHourly is Fargate's real per-GB-hour rate for
	// ecs_task_definition's ephemeral_storage.size_in_gib declared above the
	// always-free 20GB baseline — see
	// pkg/pricing.fargateEphemeralStorageGBHourly's doc comment.
	FargateEphemeralStorageGBHourly float64 `json:"fargate_ephemeral_storage_gb_hourly,omitempty"`

	// OpenSearchServerlessOCUHourly is OpenSearch Serverless's per-OCU
	// hourly rate — combined with an assumed 4 OCU floor (2 indexing + 2
	// search, AWS's own documented minimum for a standard collection) at
	// HourlyRate time for an opensearchserverless_collection resource.
	OpenSearchServerlessOCUHourly float64 `json:"opensearchserverless_ocu_hourly,omitempty"`

	// DMSInstanceHourly is AWS DMS's Single-AZ on-demand hourly rate keyed
	// "dms.<instance type>" (e.g. "dms.t3.medium"), matching
	// aws_dms_replication_instance's own replication_instance_class naming.
	DMSInstanceHourly map[string]float64 `json:"dms_instance_hourly,omitempty"`
	// DMSInstanceMultiAZHourly is the same instance type's real, separate
	// Multi-AZ on-demand hourly rate (confirmed against the real bulk offer
	// file: exactly 2x the Single-AZ rate for every checked instance type
	// in us-east-1, not the same rate) — used by HourlyRate's
	// "dms_replication_instance" case when the resource's real multi_az
	// attribute is set, instead of always pricing at the Single-AZ rate.
	DMSInstanceMultiAZHourly map[string]float64 `json:"dms_instance_multi_az_hourly,omitempty"`

	// DMSServerlessDCUHourly is DMS Serverless's real per-DCU (DMS Capacity
	// Unit) on-demand hourly rate -- a genuinely separate real bulk SKU from
	// DMSInstanceHourly above (aws_dms_replication_config's serverless
	// replication mode, priced per-DCU rather than per fixed instance
	// class). Confirmed against the real bulk offer file (this session,
	// us-east-1): usagetype "USE1-DMSServerlessRepCapacityUsg:<N>" prices at
	// exactly N x $0.0819344400/DCU-hr for every capacity tier checked (1,
	// 2, 4, ..., 384 DCU) -- a clean linear per-unit rate, not a set of
	// independent tier prices. Combined with the resource's real declared
	// compute_config.min_capacity_units (MinCapacity) at HourlyRate time,
	// falling back to an assumed 1 DCU floor when unset -- AWS's own real
	// default behavior when min_capacity_units is left unset (confirmed
	// against the real pulumi-aws schema doc: "If this value isn't set DMS
	// sets the lowest allowed value, 1"), not merely an estimation
	// assumption the way Aurora Serverless v2's 0.5 ACU baseline is.
	DMSServerlessDCUHourly float64 `json:"dms_serverless_dcu_hourly,omitempty"`
	// DMSServerlessDCUMultiAZHourly is DMSServerlessDCUHourly's real,
	// separate Multi-AZ rate (confirmed against the real bulk offer file:
	// usagetype "USE1-DMSServerlessRepMultiAZCapacityUsg:<N>", exactly 2x
	// DMSServerlessDCUHourly's rate for every capacity tier checked -- a
	// standby replica billed at the same per-DCU rate, not a flat
	// multiplier assumed without confirmation) -- selected instead when a
	// dms_replication_config resource's real declared
	// compute_config.multi_az/MultiAZ/multiAz is set, same mechanism as
	// DMSInstanceMultiAZHourly above.
	DMSServerlessDCUMultiAZHourly float64 `json:"dms_serverless_dcu_multi_az_hourly,omitempty"`

	// EC2DedicatedHostFamilyHourly is EC2 Dedicated Host's on-demand hourly
	// rate keyed by instance family (e.g. "m5", "r8ib") — a whole host is
	// billed by family, not by individual instance size.
	EC2DedicatedHostFamilyHourly map[string]float64 `json:"ec2_dedicated_host_family_hourly,omitempty"`

	// NeptuneAnalyticsGraphNCUHourly is Neptune Analytics's per-NCU hourly
	// rate — multiplied by the graph's declared provisioned_memory at
	// HourlyRate time (see pkg/pricing.neptuneAnalyticsGraphNCUHourly's doc
	// comment).
	NeptuneAnalyticsGraphNCUHourly float64 `json:"neptune_analytics_graph_ncu_hourly,omitempty"`
	// NeptuneAnalyticsGraphHourly is the hourly price of each graph size
	// AWS sells, keyed by its provisioned memory in m-NCU ("16", "32", ...;
	// usagetype MemoryOptimizedGraphUsage:<N>-m-NCU). Used instead of the
	// per-NCU rate above when present (that one stays for older binaries).
	NeptuneAnalyticsGraphHourly map[string]float64 `json:"neptune_analytics_graph_hourly,omitempty"`

	// QBusinessIndexEditionHourly is Amazon Q Business's per-index-capacity-
	// unit hourly rate keyed "starter"/"enterprise" — multiplied by the
	// index's declared capacity_configuration.units at HourlyRate time (see
	// pkg/pricing.qBusinessIndexEditionHourlyPrices's doc comment).
	QBusinessIndexEditionHourly map[string]float64 `json:"qbusiness_index_edition_hourly,omitempty"`

	// BedrockProvisionedThroughputModelHourly is Amazon Bedrock Provisioned
	// Throughput's per-model-unit hourly rate, keyed "<model>_<commitment
	// tier>" (e.g. "novalite_1month") — multiplied by the resource's declared
	// model_units at HourlyRate time (see
	// pkg/pricing.bedrockProvisionedThroughputModelHourly's doc comment for
	// which models are covered and why).
	BedrockProvisionedThroughputModelHourly map[string]float64 `json:"bedrock_provisioned_throughput_model_hourly,omitempty"`

	// LambdaProvisionedConcurrencyGBSecondHourly is Lambda's provisioned
	// concurrency standby rate per GB-second — multiplied by the function's
	// memory and the provisioned_concurrent_executions count at HourlyRate
	// time.
	LambdaProvisionedConcurrencyGBSecondHourly float64 `json:"lambda_provisioned_concurrency_gb_second_hourly,omitempty"`

	// LambdaProvisionedConcurrencyARMGBSecondHourly is
	// LambdaProvisionedConcurrencyGBSecondHourly's ARM/Graviton counterpart
	// — selected when the config's real declared function_name/functionName
	// resolves to an arm64 aws_lambda_function (see
	// pkg/parser.lambdaFunctionSpec and
	// pkg/pricing.lambdaProvisionedConcurrencyARMGBSecondHourly's doc
	// comments).
	LambdaProvisionedConcurrencyARMGBSecondHourly float64 `json:"lambda_provisioned_concurrency_arm_gb_second_hourly,omitempty"`

	// AppStreamFleetInstanceHourly is AppStream's on-demand hourly rate per
	// fleet instance type (single-session Windows Fleet products only —
	// see pkg/pricing.appStreamFleetInstanceHourlyPrices's doc comment).
	AppStreamFleetInstanceHourly map[string]float64 `json:"appstream_fleet_instance_hourly,omitempty"`

	// UnavailableResourceTypes lists resource_hourly keys AWS's Price List
	// API confirmed have no rate in this region (as opposed to one this
	// tool simply hasn't tried to price at all, which resource_hourly being
	// silently absent already handles) — see pkg/pricing's generator. A
	// resource of one of these types errors instead of silently pricing at
	// whatever stale estimate resource_hourly last happened to hold.
	UnavailableResourceTypes []string `json:"unavailable_resource_types,omitempty"`
}

// LoadCatalogFile reads and parses prices.json into its raw, unvalidated
// shape (no ec2_hourly/ebs_monthly_per_gb non-empty checks, unlike
// LoadPriceCatalogForRegion). Used by "update-prices" to merge freshly
// fetched regions into whatever the file already had.
func LoadCatalogFile(path string) (PriceCatalogFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return PriceCatalogFile{}, i18n.Errorf("read price catalog: %w", err)
	}
	var file PriceCatalogFile
	if err := json.Unmarshal(data, &file); err != nil {
		return PriceCatalogFile{}, i18n.Errorf("parse price catalog: %w", err)
	}
	return file, nil
}

// WriteCatalogFile writes file to path as indented JSON, via a temp file +
// rename so a crash or interrupt mid-write can never leave prices.json
// truncated or corrupt (the previous version stays readable until the new
// one is fully flushed).
func WriteCatalogFile(path string, file PriceCatalogFile) error {
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return i18n.Errorf("encode price catalog: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return i18n.Errorf("create price catalog directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".prices-*.json.tmp")
	if err != nil {
		return i18n.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return i18n.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return i18n.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return i18n.Errorf("replace price catalog: %w", err)
	}
	return nil
}

// LoadMetadata reads just the "metadata" section of prices.json. It's
// intentionally more tolerant than LoadPriceCatalogForRegion (no non-empty
// price map checks) since it's used for the startup staleness notice, which
// should still fire (or stay quiet) independent of whether the rest of the
// file would pass full validation.
func LoadMetadata(path string) (PriceCatalogMetadata, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return PriceCatalogMetadata{}, err
	}
	var wrapper struct {
		Metadata PriceCatalogMetadata `json:"metadata"`
	}
	if err := json.Unmarshal(data, &wrapper); err != nil {
		return PriceCatalogMetadata{}, err
	}
	return wrapper.Metadata, nil
}

// CatalogAge parses metadata's freshness marker (preferring the RFC3339
// LastUpdated field, falling back to the legacy date-only Updated field)
// and returns how long ago that was.
func CatalogAge(metadata PriceCatalogMetadata) (time.Duration, error) {
	t, err := CatalogUpdatedTime(metadata)
	if err != nil {
		return 0, err
	}
	return time.Since(t), nil
}

// CatalogUpdatedTime parses metadata's freshness marker: the RFC3339
// LastUpdated field, or the legacy date-only Updated field when
// LastUpdated is empty.
func CatalogUpdatedTime(metadata PriceCatalogMetadata) (time.Time, error) {
	raw := strings.TrimSpace(metadata.LastUpdated)
	if raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return time.Time{}, i18n.Errorf("parse last_updated %q: %w", raw, err)
		}
		return t, nil
	}

	raw = strings.TrimSpace(metadata.Updated)
	if raw == "" {
		return time.Time{}, i18n.Errorf("metadata has neither last_updated nor updated")
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, i18n.Errorf("parse updated %q: %w", raw, err)
	}
	return t, nil
}

// cwdPricesPath is "data/prices.json" relative to the process's current
// working directory — only ever correct when cloudcosttree is run from this
// project's own repo/checkout root (dev runs, CI jobs, "go test").
var cwdPricesPath = filepath.Join("data", "prices.json")

// DefaultPricesPath resolves the AWS price catalog path used whenever no
// explicit -prices flag is given. A bare "data/prices.json" only resolves
// against this project's own repo root — never true for a real installed
// binary or the VS Code extension, since a user's own Terraform project has
// no "data/" folder of its own. To actually keep the "no AWS account, no
// setup" promise for a real install, this checks:
//  1. "data/prices.json" relative to the cwd (dev/CI checkouts of this
//     repo): used whenever it exists.
//  2. "data/prices.json" next to the running executable (BundledPricesPath:
//     the Homebrew formula and the apt package ship the catalog there) and
//     ~/.cloudcosttree/prices.json (HomePricesPath). When both exist, the
//     one with the newer last_updated wins (the bundled one on a tie, or
//     when the home copy's marker can't be read): the apt package's copy is
//     root-owned, so the automatic refresh saves a newer catalog in the
//     home directory instead (see cli/app's autoRefreshPriceCatalogIfStale),
//     and a later package upgrade can in turn bring a newer bundled one.
//
// If neither exists yet (a genuinely first run), the home path is returned:
// not an existing file, but a real, writable, permanent location for a
// caller that's about to download the catalog (runUpdatePrices, or the
// CLI's own auto-refresh-if-missing check) to save it to, instead of
// silently depending on whatever the cwd happens to be.
func DefaultPricesPath() string {
	if fileExists(cwdPricesPath) {
		return cwdPricesPath
	}
	bundled, home := BundledPricesPath(), HomePricesPath()
	hasBundled := bundled != "" && fileExists(bundled)
	hasHome := home != "" && fileExists(home)
	switch {
	case hasBundled && hasHome:
		if newerCatalog(home, bundled) {
			return home
		}
		return bundled
	case hasBundled:
		return bundled
	case home != "":
		return home
	}
	return cwdPricesPath
}

// executablePath is os.Executable; tests replace it.
var executablePath = os.Executable

// BundledPricesPath is "data/prices.json" next to the running executable,
// where a release layout that ships the catalog with the binary puts it
// (Homebrew: the Cellar's bin/data; apt: /usr/bin/data). "" when the
// executable's path can't be resolved. It need not exist.
func BundledPricesPath() string {
	exe, err := executablePath()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "data", "prices.json")
}

// HomePricesPath is ~/.cloudcosttree/prices.json, or "" when the home
// directory can't be resolved. It need not exist.
func HomePricesPath() string {
	if dir := homeCatalogDir(); dir != "" {
		return filepath.Join(dir, "prices.json")
	}
	return ""
}

// newerCatalog reports whether a's last_updated is strictly later than
// b's. A catalog whose marker can't be read is never the newer one, and a
// readable one is newer than an unreadable one.
func newerCatalog(a, b string) bool {
	ta, errA := catalogUpdatedAt(a)
	if errA != nil {
		return false
	}
	tb, errB := catalogUpdatedAt(b)
	if errB != nil {
		return true
	}
	return ta.After(tb)
}

// catalogUpdatedAt reads only path's metadata freshness marker, streaming
// the JSON up to the "metadata" key (the catalog writer puts it first)
// instead of decoding the whole multi-megabyte file: DefaultPricesPath
// runs on every command.
func catalogUpdatedAt(path string) (time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return time.Time{}, i18n.Errorf("price catalog %q: not a JSON object", path)
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return time.Time{}, err
		}
		if key, _ := tok.(string); key == "metadata" {
			var metadata PriceCatalogMetadata
			if err := dec.Decode(&metadata); err != nil {
				return time.Time{}, err
			}
			return CatalogUpdatedTime(metadata)
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return time.Time{}, err
		}
	}
	return time.Time{}, i18n.Errorf("price catalog %q: no metadata", path)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// homeCatalogDir mirrors pkg/license/pkg/policy/pkg/history's own baseDir/
// GlobalDir — the same small duplication those packages already accept
// rather than taking a cross-package dependency for four lines. Returns ""
// when the home directory can't be resolved.
func homeCatalogDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".cloudcosttree")
}

// LoadPriceCatalog reads AWS pricing data from a JSON file into memory.
func LoadPriceCatalog(path string) (*PriceCatalog, error) {
	return LoadPriceCatalogForRegion(path, "")
}

// LoadPriceCatalogForRegion reads AWS pricing data and selects prices for a specific region.
func LoadPriceCatalogForRegion(path, region string) (*PriceCatalog, error) {
	file, err := LoadCatalogFile(path)
	if err != nil {
		return nil, err
	}
	return catalogForRegion(path, file, region)
}

// LoadPriceCatalogsForRegions reads path's catalog file from disk exactly
// once and builds one *PriceCatalog per distinct region among regions plus
// defaultRegion (case-insensitive, deduplicated) -- the multi-region
// counterpart to LoadPriceCatalogForRegion, used by callers that need to
// price resources declared/inferred across more than one AWS region in the
// same run instead of collapsing everything onto a single inferred default.
// defaultRegion is always included (even if not otherwise present in
// regions) since it's needed as the fallback catalog for resources with no
// region of their own. The returned map is keyed by lowercase region name;
// an empty defaultRegion (no region could be inferred at all) is keyed "".
func LoadPriceCatalogsForRegions(path string, regions []string, defaultRegion string) (map[string]*PriceCatalog, error) {
	file, err := LoadCatalogFile(path)
	if err != nil {
		return nil, err
	}

	wanted := map[string]bool{strings.TrimSpace(strings.ToLower(defaultRegion)): true}
	for _, r := range regions {
		wanted[strings.TrimSpace(strings.ToLower(r))] = true
	}

	catalogs := make(map[string]*PriceCatalog, len(wanted))
	for region := range wanted {
		catalog, err := catalogForRegion(path, file, region)
		if err != nil {
			return nil, err
		}
		catalogs[region] = catalog
	}
	return catalogs, nil
}

func catalogForRegion(path string, file PriceCatalogFile, region string) (*PriceCatalog, error) {
	region = strings.TrimSpace(strings.ToLower(region))
	if region == "" {
		// No region could be inferred from the infrastructure (common for
		// Terraform resources whose planned attributes don't expose a region,
		// e.g. aws_db_instance). Fall back to the catalog's own declared
		// default region instead of the flat top-level fields, which don't
		// carry what-if pricing (iops, throughput, multi-az, etc.) and would
		// silently price every what-if simulation at $0.
		region = strings.TrimSpace(strings.ToLower(file.Metadata.Region))
	}
	if region != "" && len(file.Regions) > 0 {
		regional, ok := file.Regions[region]
		if !ok {
			return nil, i18n.Errorf("price catalog %q: no prices found for region %q", path, region)
		}
		return regionCatalog(path, region, regional)
	}

	return regionCatalog(path, region, RegionalPrices{
		EC2Hourly:          file.EC2Hourly,
		EBSMonthlyPerGB:    file.EBSMonthlyPerGB,
		S3MonthlyPerGB:     file.S3MonthlyPerGB,
		EFSMonthlyPerGB:    file.EFSMonthlyPerGB,
		ResourceHourly:     file.ResourceHourly,
		MultiAZMultiplier:  1,
		OSHourlyMultiplier: map[string]float64{"linux": 1},
	})
}

func regionCatalog(path, region string, prices RegionalPrices) (*PriceCatalog, error) {
	catalog, err := buildCatalog(path, prices)
	if err != nil {
		return nil, err
	}
	catalog.region = region
	return catalog, nil
}

func buildCatalog(path string, regional RegionalPrices) (*PriceCatalog, error) {
	if len(regional.EC2Hourly) == 0 {
		return nil, i18n.Errorf("price catalog %q: ec2_hourly must not be empty", path)
	}
	if len(regional.EBSMonthlyPerGB) == 0 {
		return nil, i18n.Errorf("price catalog %q: ebs_monthly_per_gb must not be empty", path)
	}
	if len(regional.S3MonthlyPerGB) == 0 {
		return nil, i18n.Errorf("price catalog %q: s3_monthly_per_gb must not be empty", path)
	}
	if len(regional.EFSMonthlyPerGB) == 0 {
		return nil, i18n.Errorf("price catalog %q: efs_monthly_per_gb must not be empty", path)
	}
	if len(regional.ResourceHourly) == 0 {
		return nil, i18n.Errorf("price catalog %q: resource_hourly must not be empty", path)
	}

	catalog := &PriceCatalog{
		ec2HourlyUSD:                                      normalizePriceMap(regional.EC2Hourly),
		ec2DedicatedHourlyUSD:                             normalizePriceMap(regional.EC2DedicatedHourly),
		ec2NonLinuxHourly:                                 normalizeNestedPriceMap(regional.EC2NonLinuxHourly),
		ec2DedicatedNonLinuxHourly:                        normalizeNestedPriceMap(regional.EC2DedicatedNonLinuxHourly),
		ebsMonthlyPerGB:                                   normalizePriceMap(regional.EBSMonthlyPerGB),
		s3MonthlyPerGB:                                    normalizePriceMap(regional.S3MonthlyPerGB),
		ecrPerGBMonthly:                                   regional.ECRPerGBMonthly,
		ecrPublicPerGBMonthly:                             regional.ECRPublicPerGBMonthly,
		efsMonthlyPerGB:                                   normalizePriceMap(regional.EFSMonthlyPerGB),
		resourceHourly:                                    normalizePriceMap(regional.ResourceHourly),
		rdsInstanceHourly:                                 normalizePriceMap(regional.RDSInstanceHourly),
		docdbInstanceHourly:                               normalizePriceMap(regional.DocDBInstanceHourly),
		neptuneInstanceHourly:                             normalizePriceMap(regional.NeptuneInstanceHourly),
		docdbInstanceHourlyIOOptimized:                    normalizePriceMap(regional.DocDBInstanceHourlyIOOptimized),
		neptuneInstanceHourlyIOOptimized:                  normalizePriceMap(regional.NeptuneInstanceHourlyIOOptimized),
		auroraInstanceHourly:                              normalizePriceMap(regional.AuroraInstanceHourly),
		auroraInstanceHourlyIOOptimized:                   normalizePriceMap(regional.AuroraInstanceHourlyIOOptimized),
		auroraPGInstanceHourly:                            normalizePriceMap(regional.AuroraPostgreSQLInstanceHourly),
		auroraPGInstanceHourlyIOOptimized:                 normalizePriceMap(regional.AuroraPostgreSQLInstanceHourlyIOOptimized),
		auroraInstanceReservedHourly:                      normalizePriceMap(regional.AuroraInstanceReservedHourly),
		auroraPGInstanceReservedHourly:                    normalizePriceMap(regional.AuroraPostgreSQLInstanceReservedHourly),
		ec2InstanceVCPU:                                   normalizePriceMap(regional.EC2InstanceVCPU),
		rdsInstanceVCPU:                                   normalizePriceMap(regional.RDSInstanceVCPU),
		rdsProxyPerVCPUHourly:                             regional.RDSProxyPerVCPUHourly,
		s3IntelligentTieringMonitoringPer1kObjectsMonthly: regional.S3IntelligentTieringMonitoringPer1kObjectsMonthly,
		ec2ReservedHourly:                                 normalizePriceMap(regional.EC2ReservedHourly),

		lightsailBundleMonthly:                        normalizePriceMap(regional.LightsailBundleMonthly),
		lightsailWindowsBundleMonthly:                 normalizePriceMap(regional.LightsailWindowsBundleMonthly),
		lightsailDatabaseBundleMonthly:                normalizePriceMap(regional.LightsailDatabaseBundleMonthly),
		workspacesAlwaysOnMonthly:                     normalizePriceMap(regional.WorkspacesAlwaysOnMonthly),
		workspacesAutoStopBaseMonthly:                 normalizePriceMap(regional.WorkspacesAutoStopBaseMonthly),
		codebuildFleetGeneralHourly:                   normalizePriceMap(regional.CodeBuildFleetGeneralHourly),
		codebuildFleetCustomInstanceHourly:            normalizePriceMap(regional.CodeBuildFleetCustomInstanceHourly),
		codebuildFleetAttributeBasedHourly:            normalizePriceMap(regional.CodeBuildFleetAttributeBasedHourly),
		sagemakerAppInstanceHourly:                    normalizePriceMap(regional.SageMakerAppInstanceHourly),
		sagemakerAppTensorBoardHourly:                 regional.SageMakerAppTensorBoardHourly,
		sagemakerAppCanvasSessionHourly:               regional.SageMakerAppCanvasSessionHourly,
		mediaConvertReservedSlotMonthly:               regional.MediaConvertReservedSlotMonthly,
		mediaLiveInputHourly:                          normalizePriceMap(regional.MediaLiveInputHourly),
		mediaLiveOutputHourly:                         normalizePriceMap(regional.MediaLiveOutputHourly),
		daxNodeHourly:                                 normalizePriceMap(regional.DAXNodeHourly),
		mqBrokerHourlyByEngine:                        normalizeNestedPriceMap(regional.MQBrokerHourlyByEngine),
		directoryServiceHourly:                        normalizePriceMap(regional.DirectoryServiceHourly),
		quickSightUserMonthly:                         normalizePriceMap(regional.QuickSightUserMonthly),
		sagemakerNotebookHourly:                       normalizePriceMap(regional.SageMakerNotebookHourly),
		sagemakerEndpointHourly:                       normalizePriceMap(regional.SageMakerEndpointHourly),
		sagemakerMLStorageGBMonthly:                   regional.SageMakerMLStorageGBMonthly,
		kinesisAnalyticsRunningStorageGBMonthly:       regional.KinesisAnalyticsRunningStorageGBMonthly,
		cloudSearchInstanceHourly:                     normalizePriceMap(regional.CloudSearchInstanceHourly),
		finSpaceKxNodeHourly:                          normalizePriceMap(regional.FinSpaceKxNodeHourly),
		lightsailContainerServicePowerHourly:          normalizePriceMap(regional.LightsailContainerServicePowerHourly),
		appStreamImageBuilderInstanceHourly:           normalizePriceMap(regional.AppStreamImageBuilderInstanceHourly),
		apiGatewayStageCacheHourly:                    normalizePriceMap(regional.APIGatewayStageCacheHourly),
		directConnectPortHourly:                       normalizePriceMap(regional.DirectConnectPortHourly),
		mwaaComponentHourly:                           normalizePriceMap(regional.MWAAComponentHourly),
		auroraServerlessV2ACUHourly:                   regional.AuroraServerlessV2ACUHourly,
		auroraServerlessV2ACUHourlyIOOptimized:        regional.AuroraServerlessV2ACUHourlyIOOptimized,
		auroraServerlessV1ACUHourly:                   regional.AuroraServerlessV1ACUHourly,
		mskBrokerInstanceHourly:                       normalizePriceMap(regional.MSKBrokerInstanceHourly),
		mskStorageGBMonthly:                           regional.MSKStorageGBMonthly,
		mskStorageThroughputPerMibpsMonthly:           regional.MSKStorageThroughputPerMibpsMonthly,
		elastiCacheServerlessECPUHourly:               normalizePriceMap(regional.ElastiCacheServerlessECPUHourly),
		elastiCacheServerlessStorageGBHourly:          normalizePriceMap(regional.ElastiCacheServerlessStorageGBHourly),
		redshiftNodeInstanceHourly:                    normalizePriceMap(regional.RedshiftNodeInstanceHourly),
		redshiftNodeInstanceReservedHourly:            normalizePriceMap(regional.RedshiftNodeInstanceReservedHourly),
		openSearchInstanceHourly:                      normalizePriceMap(regional.OpenSearchInstanceHourly),
		openSearchExtendedSupportHourly:               normalizePriceMap(regional.OpenSearchExtendedSupportHourly),
		rdsExtendedSupportHourly:                      normalizePriceMap(regional.RDSExtendedSupportHourly),
		elastiCacheExtendedSupportHourly:              normalizePriceMap(regional.ElastiCacheExtendedSupportHourly),
		openSearchInstanceReservedHourly:              normalizePriceMap(regional.OpenSearchInstanceReservedHourly),
		openSearchStorageGBMonthly:                    normalizePriceMap(regional.OpenSearchStorageGBMonthly),
		elastiCacheNodeEngineHourly:                   normalizePriceMap(regional.ElastiCacheNodeEngineHourly),
		elastiCacheNodeEngineReservedHourly:           normalizePriceMap(regional.ElastiCacheNodeEngineReservedHourly),
		timestreamInfluxDBInstanceHourly:              normalizePriceMap(regional.TimestreamInfluxDBInstanceHourly),
		timestreamInfluxDBInstanceMultiAZHourly:       normalizePriceMap(regional.TimestreamInfluxDBInstanceMultiAZHourly),
		timestreamInfluxDBStorageGBMonthly:            normalizePriceMap(regional.TimestreamInfluxDBStorageGBMonthly),
		kendraIndexEditionHourly:                      normalizePriceMap(regional.KendraIndexEditionHourly),
		kendraCapacityUnitHourly:                      normalizePriceMap(regional.KendraCapacityUnitHourly),
		emrInstanceTypeHourly:                         normalizePriceMap(regional.EMRInstanceTypeHourly),
		memoryDBNodeEngineHourly:                      normalizePriceMap(regional.MemoryDBNodeEngineHourly),
		memoryDBNodeEngineReservedHourly:              normalizePriceMap(regional.MemoryDBNodeEngineReservedHourly),
		managedBlockchainNodeHourly:                   normalizePriceMap(regional.ManagedBlockchainNodeHourly),
		m2InstanceEngineHourly:                        normalizePriceMap(regional.M2InstanceEngineHourly),
		gameLiftInstanceHourly:                        normalizePriceMap(regional.GameLiftInstanceHourly),
		dmsInstanceHourly:                             normalizePriceMap(regional.DMSInstanceHourly),
		dmsInstanceMultiAZHourly:                      normalizePriceMap(regional.DMSInstanceMultiAZHourly),
		dmsServerlessDCUHourly:                        regional.DMSServerlessDCUHourly,
		dmsServerlessDCUMultiAZHourly:                 regional.DMSServerlessDCUMultiAZHourly,
		appStreamFleetInstanceHourly:                  normalizePriceMap(regional.AppStreamFleetInstanceHourly),
		ec2DedicatedHostFamilyHourly:                  normalizePriceMap(regional.EC2DedicatedHostFamilyHourly),
		neptuneAnalyticsGraphNCUHourly:                regional.NeptuneAnalyticsGraphNCUHourly,
		neptuneAnalyticsGraphHourly:                   regional.NeptuneAnalyticsGraphHourly,
		qBusinessIndexEditionHourly:                   normalizePriceMap(regional.QBusinessIndexEditionHourly),
		bedrockProvisionedThroughputModelHourly:       normalizePriceMap(regional.BedrockProvisionedThroughputModelHourly),
		lambdaProvisionedConcurrencyGBSecondHourly:    regional.LambdaProvisionedConcurrencyGBSecondHourly,
		lambdaProvisionedConcurrencyARMGBSecondHourly: regional.LambdaProvisionedConcurrencyARMGBSecondHourly,
		neptuneServerlessNCUHourly:                    regional.NeptuneServerlessNCUHourly,
		fargateVCPUHourly:                             regional.FargateVCPUHourly,
		fargateGBHourly:                               regional.FargateGBHourly,
		fargateARMVCPUHourly:                          regional.FargateARMVCPUHourly,
		fargateARMGBHourly:                            regional.FargateARMGBHourly,
		fargateWindowsVCPUHourly:                      regional.FargateWindowsVCPUHourly,
		fargateWindowsGBHourly:                        regional.FargateWindowsGBHourly,
		fargateWindowsOSHourly:                        regional.FargateWindowsOSHourly,
		fargateEphemeralStorageGBHourly:               regional.FargateEphemeralStorageGBHourly,
		fsxPerGBMonthly: map[string]float64{
			"fsx_windows_file_system": regional.FSxWindowsPerGBMonthly,
			"fsx_lustre_file_system":  regional.FSxLustrePerGBMonthly,
			"fsx_openzfs_file_system": regional.FSxOpenZFSPerGBMonthly,
			"fsx_ontap_file_system":   regional.FSxONTAPPerGBMonthly,
		},
		fsxMultiAZPerGBMonthly: map[string]float64{
			"fsx_windows_file_system": regional.FSxWindowsMultiAZPerGBMonthly,
			"fsx_openzfs_file_system": regional.FSxOpenZFSMultiAZPerGBMonthly,
			"fsx_ontap_file_system":   regional.FSxONTAPMultiAZPerGBMonthly,
		},
		fsxThroughputCapacityPerMibpsMonthly: map[string]float64{
			"fsx_windows_file_system": regional.FSxWindowsThroughputCapacityPerMibpsMonthly,
			"fsx_openzfs_file_system": regional.FSxOpenZFSThroughputCapacityPerMibpsMonthly,
			"fsx_ontap_file_system":   regional.FSxONTAPThroughputCapacityPerMibpsMonthly,
		},
		fsxMultiAZThroughputCapacityPerMibpsMonthly: map[string]float64{
			"fsx_windows_file_system": regional.FSxWindowsMultiAZThroughputCapacityPerMibpsMonthly,
			"fsx_openzfs_file_system": regional.FSxOpenZFSMultiAZThroughputCapacityPerMibpsMonthly,
			"fsx_ontap_file_system":   regional.FSxONTAPMultiAZThroughputCapacityPerMibpsMonthly,
		},
		fsxLustreStorageTierPerGBMonthly:        normalizePriceMap(regional.FSxLustreStorageTierPerGBMonthly),
		fsxLustreScratchPerGBMonthly:            regional.FSxLustreScratchPerGBMonthly,
		fsxProvisionedThroughputPerMibpsMonthly: normalizePriceMap(regional.FSxProvisionedThroughputPerMibpsMonthly),
		fsxProvisionedIOPSPerMonthly:            normalizePriceMap(regional.FSxProvisionedIOPSPerMonthly),
		backupVaultWarmStorageGBMonthly:         normalizePriceMap(regional.BackupVaultWarmStorageGBMonthly),
		backupVaultColdStorageGBMonthly:         normalizePriceMap(regional.BackupVaultColdStorageGBMonthly),
		backupApplianceNodeMonthly:              regional.BackupApplianceNodeMonthly,
		backupApplianceSnapshotFee:              normalizePriceMap(regional.BackupApplianceSnapshotFee),
		backupApplianceLogBackupRPHourly:        normalizePriceMap(regional.BackupApplianceLogBackupRecoveryPointHourly),
		backupApplianceCopyToAppliancePerGB:     normalizePriceMap(regional.BackupApplianceCopyToAppliancePerGB),
		openSearchServerlessOCUHourly:           regional.OpenSearchServerlessOCUHourly,
		rdsReservedHourly:                       normalizePriceMap(regional.RDSReservedHourly),

		usageBasedPerUnitRates:           normalizePriceMap(regional.UsageBasedPerUnitRates),
		lambdaPerGBSecondUSD:             regional.LambdaPerGBSecondUSD,
		lambdaPerGBSecondARMUSD:          regional.LambdaPerGBSecondARMUSD,
		lambdaEphemeralPerGBSecondUSD:    regional.LambdaEphemeralPerGBSecondUSD,
		lambdaEphemeralPerGBSecondARMUSD: regional.LambdaEphemeralPerGBSecondARMUSD,

		iopsPricePerUnitMonthly:                 regional.IOPSPricePerUnitMonthly,
		throughputPricePerMBpsMonthly:           regional.ThroughputPricePerMBpsMonthly,
		ebsGP3IOPSPricePerUnitMonthly:           regional.EBSGP3IOPSPricePerUnitMonthly,
		ebsIO2IOPSTieredPricePerUnitMonthly:     normalizePriceMap(regional.EBSIO2IOPSTieredPricePerUnitMonthly),
		efsProvisionedThroughputPerMibpsMonthly: regional.EFSProvisionedThroughputPerMibpsMonthly,
		rdsGP3IOPSPricePerUnitMonthly:           normalizePriceMap(regional.RDSGP3IOPSPricePerUnitMonthly),
		rdsGP3ThroughputPricePerMBpsMonthly:     normalizePriceMap(regional.RDSGP3ThroughputPricePerMBpsMonthly),
		rdsIO1IOPSPricePerUnitMonthly:           normalizePriceMap(regional.RDSIO1IOPSPricePerUnitMonthly),
		rdsIO2IOPSPricePerUnitMonthly:           normalizePriceMap(regional.RDSIO2IOPSPricePerUnitMonthly),
		rdsStorageSingleAZPerGBMonth:            normalizePriceMap(regional.RDSStorageSingleAZPerGBMonth),
		rdsStorageMultiAZPerGBMonth:             normalizePriceMap(regional.RDSStorageMultiAZPerGBMonth),
		snapshotSizePricePerGBMonthly:           regional.SnapshotSizePricePerGBMonthly,
		dataOutPricePerGB:                       regional.DataOutPricePerGB,
		dataOutTiersPerGB:                       regional.DataOutTiersPerGB,
		cognitoMAUTiers:                         regional.CognitoMAUTiers,
		cognitoFreeMAU:                          regional.CognitoFreeMAU,
		dataInPricePerGB:                        regional.DataInPricePerGB,
		crossAZDataPricePerGB:                   regional.CrossAZDataPricePerGB,
		interRegionDataOutPerGB:                 normalizePriceMap(regional.InterRegionDataOutPerGB),
		natDataPricePerGB:                       regional.NATDataPricePerGB,
		transitGatewayDataPricePerGB:            regional.TransitGatewayDataPricePerGB,
		cloudWANVPCDataPricePerGB:               regional.CloudWANVPCDataPricePerGB,
		cloudWANS2SVPNDataPricePerGB:            regional.CloudWANS2SVPNDataPricePerGB,
		elasticIPsPriceMonthly:                  regional.ElasticIPsPriceMonthly,
		multiAZMultiplier:                       regional.MultiAZMultiplier,
		multiAZMultiplierByEngine:               normalizePriceMap(regional.RDSMultiAZMultiplierByEngine),
		rdsInstanceHourlyByEngine:               normalizeNestedPriceMap(regional.RDSInstanceHourlyByEngine),
		rdsReservedHourlyByEngine:               normalizeNestedPriceMap(regional.RDSReservedHourlyByEngine),
		rdsCustomInstanceHourly:                 normalizeNestedPriceMap(regional.RDSCustomInstanceHourly),
		rdsMultiAZClusterInstanceHourly:         normalizePriceMap(regional.RDSMultiAZClusterInstanceHourly),
		rdsBackupRetentionPricePerGBDay:         regional.RDSBackupRetentionPricePerGBDay,
		docdbBackupRetentionPricePerGBDay:       regional.DocDBBackupRetentionPricePerGBDay,
		retentionPricePerDayMonthly:             regional.RetentionPricePerDayMonthly,
		dynamoRCUPricePerUnitMonthly:            regional.DynamoRCUPricePerUnitMonthly,
		dynamoWCUPricePerUnitMonthly:            regional.DynamoWCUPricePerUnitMonthly,
		dynamoRWCUPricePerUnitMonthly:           regional.DynamoRWCUPricePerUnitMonthly,
		dynamoIARCUPricePerUnitMonthly:          regional.DynamoIARCUPricePerUnitMonthly,
		dynamoIAWCUPricePerUnitMonthly:          regional.DynamoIAWCUPricePerUnitMonthly,
		dynamoIARWCUPricePerUnitMonthly:         regional.DynamoIARWCUPricePerUnitMonthly,
		dynamoStorageTiers:                      regional.DynamoStorageTiers,
		usageRateTiers:                          regional.UsageRateTiers,
		osHourlyMultiplier:                      normalizePriceMap(regional.OSHourlyMultiplier),
		lcuHourlyRate:                           normalizePriceMap(regional.LCUHourlyRate),
		elbDataProcessedPerGB:                   regional.ELBDataProcessedPerGB,
		unavailableResourceTypes:                toStringSet(regional.UnavailableResourceTypes),
	}

	if catalog.multiAZMultiplier <= 0 {
		catalog.multiAZMultiplier = 1
	}
	if len(catalog.osHourlyMultiplier) == 0 {
		catalog.osHourlyMultiplier = map[string]float64{"linux": 1}
	}

	return catalog, nil
}

func normalizePriceMap(values map[string]float64) map[string]float64 {
	normalized := make(map[string]float64, len(values))
	for key, value := range values {
		normalized[strings.ToLower(strings.TrimSpace(key))] = value
	}
	return normalized
}

// normalizeNestedPriceMap is normalizePriceMap's counterpart for
// RDSInstanceHourlyByEngine/RDSReservedHourlyByEngine's
// map[string]map[string]float64 shape — the outer key
// (model.RDSEngineLicenseKey) is already normalized by its own constructor,
// but the inner key (an RDS instance class) needs the same
// lowercase/trim normalization every other instance-class-keyed map here
// gets, matching how HourlyRate looks resource.InstanceType up elsewhere.
func normalizeNestedPriceMap(values map[string]map[string]float64) map[string]map[string]float64 {
	normalized := make(map[string]map[string]float64, len(values))
	for key, inner := range values {
		normalized[strings.ToLower(strings.TrimSpace(key))] = normalizePriceMap(inner)
	}
	return normalized
}

func toStringSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, v := range values {
		set[strings.ToLower(strings.TrimSpace(v))] = true
	}
	return set
}
