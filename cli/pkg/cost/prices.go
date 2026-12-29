package cost

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

const (
	HoursPerWeek  = 168
	HoursPerMonth = 730
)

// ErrUnpriced marks a HourlyRate failure caused by a genuine gap in the
// price catalog for this resource's exact configuration in its pricing
// region — e.g. an instance type AWS doesn't sell there — as opposed to a
// malformed resource spec (a missing required field, an invalid enum
// value). Callers that want to degrade a single resource gracefully
// ("not available" instead of aborting the whole run) check for this with
// errors.Is; everything else is treated as a hard failure.
var ErrUnpriced = i18n.Errorf("no price available for this configuration")

// missingField is the error for a resource without a field its price needs.
func missingField(kind, name, field string) error {
	return i18n.Errorf("%s resource %q missing %s", kind, name, field)
}

// unpricedf builds an ErrUnpriced-wrapping error the same way fmt.Errorf
// builds a plain one.
func unpricedf(format string, args ...any) error {
	return i18n.Errorf("%s: %w", i18n.N(format, args...), ErrUnpriced)
}

// backupVaultMonthly prices a backup_vault from its --usage counts (see
// UsageBasedMonthly's "backup_vault" case). ok is false when nothing is
// declared, or when a declared count has no rate; reason then says which,
// for HourlyRate's unpriced message ("" when nothing is declared).
func (p *PriceCatalog) backupVaultMonthly(resource model.Resource) (monthly float64, ok bool, reason string) {
	resourceType := strings.ToLower(strings.TrimSpace(resource.BackupVaultProtectedResourceType))
	total, declared := 0.0, false
	if resource.MonthlyUsageQuantity > 0 {
		tier := "warm"
		rates := p.backupVaultWarmStorageGBMonthly
		if strings.EqualFold(strings.TrimSpace(resource.BackupVaultStorageTier), "cold") {
			tier, rates = "cold", p.backupVaultColdStorageGBMonthly
		}
		if resourceType == "" {
			return 0, false, i18n.N(needsBackupTypeReason)
		}
		perGBMonth, found := rates[resourceType]
		if !found {
			return 0, false, i18n.N("no AWS Backup %s storage rate for backup_resource_type %q in this region's price catalog", tier, resourceType)
		}
		total += resource.MonthlyUsageQuantity * perGBMonth
		declared = true
	}
	if resource.BackupApplianceNodes > 0 {
		if p.backupApplianceNodeMonthly <= 0 {
			return 0, false, i18n.N("no AWS Backup appliance node rate in this region's price catalog")
		}
		total += float64(resource.BackupApplianceNodes) * p.backupApplianceNodeMonthly
		declared = true
	}
	if resource.BackupApplianceMonthlySnapshots > 0 {
		fee, found := p.backupApplianceSnapshotFee[resourceType]
		if !found || fee <= 0 {
			return 0, false, i18n.N("no AWS Backup appliance snapshot fee for backup_resource_type %q in this region's price catalog (only the appliance types have one)", resourceType)
		}
		total += resource.BackupApplianceMonthlySnapshots * fee
		declared = true
	}
	if resource.BackupApplianceLogBackupRecoveryPointHours > 0 {
		rate, found := p.backupApplianceLogBackupRPHourly[resourceType]
		if !found || rate <= 0 {
			return 0, false, i18n.N("no AWS Backup log-backup rate for backup_resource_type %q in this region's price catalog (AWS bills log backups for mssql_database and oracledb_database only)", resourceType)
		}
		total += resource.BackupApplianceLogBackupRecoveryPointHours * rate
		declared = true
	}
	if resource.BackupApplianceCopyToApplianceGB > 0 {
		rate, found := p.backupApplianceCopyToAppliancePerGB[resourceType]
		if !found || rate <= 0 {
			return 0, false, i18n.N("no AWS Backup copy-to-appliance rate for backup_resource_type %q in this region's price catalog (only the appliance types have one)", resourceType)
		}
		total += resource.BackupApplianceCopyToApplianceGB * rate
		declared = true
	}
	// A usage entry that declares only zeros (usagefile's ZeroTraffic) is a
	// vault that stores nothing: a real $0, with no backup_resource_type
	// needed. Here and not in UsageBasedMonthly's zero-traffic shortcut,
	// which needs a usage_based_per_unit_rates entry backup_vault doesn't
	// have, and because backup_appliance_nodes isn't a volume field: a
	// zero-traffic entry may still declare nodes, priced above.
	if !declared && resource.DeclaredZeroUsage {
		return 0, true, ""
	}
	return total, declared, ""
}

// lustreMinimumCapacityGB is the smallest storage_capacity AWS accepts for
// every FSx for Lustre SSD deployment type (API_CreateFileSystem:
// "1200 GiB, 2400 GiB, and increments of ..."), priced when a Scratch file
// system's capacity isn't declared.
const lustreMinimumCapacityGB = 1200

// lustreIsScratch reports whether an FSx for Lustre file system is a
// Scratch one. An explicit SCRATCH_*/PERSISTENT_* deployment type decides.
// Otherwise (unset, or unresolved in a static scan) AWS's own default
// applies: SCRATCH_1 per the FSx API, CloudFormation and the Terraform
// provider, unless a per_unit_storage_throughput is declared, which only
// Persistent deployment types accept.
func lustreIsScratch(deploymentType string, throughput int) bool {
	dt := strings.ToUpper(strings.TrimSpace(deploymentType))
	switch {
	case strings.HasPrefix(dt, "SCRATCH"):
		return true
	case strings.HasPrefix(dt, "PERSISTENT"):
		return false
	}
	return throughput <= 0
}

// rdsStorageUnpriced is why an RDS storage type has no rate in a region
// whose RDS storage rates the catalog does have: one of RDS's own storage
// types means AWS doesn't sell it there; anything else is unknown.
func rdsStorageUnpriced(volumeType string) error {
	switch strings.ToLower(volumeType) {
	case "gp2", "gp3", "io1", "io2", "standard":
		return unpricedf("AWS doesn't sell RDS %q storage in this region (no rate in its price list)", volumeType)
	}
	return unpricedf("unknown rds storage type %q", volumeType)
}

// efsProvisionedThroughputHourly is EFS Provisioned Throughput's real,
// separate surcharge on top of storage (see
// model.Resource.EFSProvisionedThroughputMibps' doc comment) — 0 when the
// file system isn't in provisioned mode or the rate isn't available, not an
// error: bursting/elastic throughput modes genuinely have no separate flat
// charge to add here.
func efsProvisionedThroughputHourly(resource model.Resource, perMibpsMonthly float64) float64 {
	if strings.ToLower(strings.TrimSpace(resource.EFSThroughputMode)) != "provisioned" {
		return 0
	}
	if resource.EFSProvisionedThroughputMibps <= 0 || perMibpsMonthly <= 0 {
		return 0
	}
	return monthlyToHourly(resource.EFSProvisionedThroughputMibps * perMibpsMonthly)
}

// fsxTypeShortName maps an "fsx_*_file_system" resource type to the short
// name ("windows"/"openzfs"/"ontap"/"lustre") used in
// fsxProvisionedThroughputPerMibpsMonthly / fsxProvisionedIOPSPerMonthly
// keys (and the AmazonFSx bulk file's own "fileSystemType" attribute,
// lower-cased).
func fsxTypeShortName(resourceType string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(resourceType), "fsx_"), "_file_system")
}

// fsxDeploymentOptionKey maps a file system's short type plus its real
// declared deployment_type (and the MultiAZ bool as a fallback for an
// unset deployment_type) to the AmazonFSx bulk file's "deploymentOption"
// value (lower-cased) that fsxProvisionedThroughputPerMibpsMonthly /
// fsxProvisionedIOPSPerMonthly are keyed by. The bulk file distinguishes
// deployment generations and HA topologies that carry genuinely different
// provisioned-throughput / provisioned-IOPS rates.
func fsxDeploymentOptionKey(fsShort, deploymentType string, multiAZ bool) string {
	dt := strings.ToUpper(strings.TrimSpace(deploymentType))
	switch fsShort {
	case "ontap":
		switch dt {
		case "SINGLE_AZ_1":
			return "single-az_2n"
		case "SINGLE_AZ_2":
			return "single-az_2n-2"
		case "MULTI_AZ_1":
			return "multi-az"
		case "MULTI_AZ_2":
			return "multi-az-2"
		}
		if multiAZ {
			return "multi-az"
		}
		return "single-az_2n"
	case "openzfs":
		switch dt {
		case "SINGLE_AZ_1":
			return "single-az"
		case "SINGLE_AZ_2":
			return "single-az_2"
		case "SINGLE_AZ_HA_1":
			return "single-az_ha"
		case "SINGLE_AZ_HA_2":
			return "single-az_ha_2"
		case "MULTI_AZ_1":
			return "multi-az"
		}
		if multiAZ {
			return "multi-az"
		}
		return "single-az"
	case "windows":
		if multiAZ || strings.HasPrefix(dt, "MULTI_AZ") {
			return "multi-az"
		}
		return "single-az"
	}
	return ""
}

// PriceCatalog holds on-demand prices for AWS resources.
type PriceCatalog struct {
	ec2HourlyUSD                                      map[string]float64
	ec2DedicatedHourlyUSD                             map[string]float64
	ec2NonLinuxHourly                                 map[string]map[string]float64
	ec2DedicatedNonLinuxHourly                        map[string]map[string]float64
	ebsMonthlyPerGB                                   map[string]float64
	s3MonthlyPerGB                                    map[string]float64
	efsMonthlyPerGB                                   map[string]float64
	resourceHourly                                    map[string]float64
	rdsInstanceHourly                                 map[string]float64
	docdbInstanceHourly                               map[string]float64
	neptuneInstanceHourly                             map[string]float64
	docdbInstanceHourlyIOOptimized                    map[string]float64
	neptuneInstanceHourlyIOOptimized                  map[string]float64
	auroraInstanceHourly                              map[string]float64
	auroraInstanceHourlyIOOptimized                   map[string]float64
	auroraPGInstanceHourly                            map[string]float64
	auroraPGInstanceHourlyIOOptimized                 map[string]float64
	auroraInstanceReservedHourly                      map[string]float64
	auroraPGInstanceReservedHourly                    map[string]float64
	ec2InstanceVCPU                                   map[string]float64
	rdsInstanceVCPU                                   map[string]float64
	rdsExtendedSupportHourly                          map[string]float64
	elastiCacheExtendedSupportHourly                  map[string]float64
	rdsProxyPerVCPUHourly                             float64
	s3IntelligentTieringMonitoringPer1kObjectsMonthly float64
	ec2ReservedHourly                                 map[string]float64
	rdsReservedHourly                                 map[string]float64
	rdsInstanceHourlyByEngine                         map[string]map[string]float64
	rdsReservedHourlyByEngine                         map[string]map[string]float64
	rdsCustomInstanceHourly                           map[string]map[string]float64
	rdsMultiAZClusterInstanceHourly                   map[string]float64

	// lightsailBundleMonthly is Lightsail's flat monthly price per
	// bundle_id — unlike every map above, looked up and used directly as a
	// monthly figure, not an hourly rate (see cost.RegionalPrices.
	// LightsailBundleMonthly's doc comment for why).
	lightsailBundleMonthly                  map[string]float64
	lightsailWindowsBundleMonthly           map[string]float64
	lightsailDatabaseBundleMonthly          map[string]float64
	workspacesAlwaysOnMonthly               map[string]float64
	workspacesAutoStopBaseMonthly           map[string]float64
	codebuildFleetGeneralHourly             map[string]float64
	codebuildFleetCustomInstanceHourly      map[string]float64
	codebuildFleetAttributeBasedHourly      map[string]float64
	sagemakerAppInstanceHourly              map[string]float64
	sagemakerAppTensorBoardHourly           float64
	sagemakerAppCanvasSessionHourly         float64
	mediaConvertReservedSlotMonthly         float64
	mediaLiveInputHourly                    map[string]float64
	mediaLiveOutputHourly                   map[string]float64
	daxNodeHourly                           map[string]float64
	mqBrokerHourlyByEngine                  map[string]map[string]float64
	directoryServiceHourly                  map[string]float64
	quickSightUserMonthly                   map[string]float64
	sagemakerNotebookHourly                 map[string]float64
	sagemakerEndpointHourly                 map[string]float64
	sagemakerMLStorageGBMonthly             float64
	kinesisAnalyticsRunningStorageGBMonthly float64
	cloudSearchInstanceHourly               map[string]float64
	finSpaceKxNodeHourly                    map[string]float64
	lightsailContainerServicePowerHourly    map[string]float64
	appStreamImageBuilderInstanceHourly     map[string]float64
	apiGatewayStageCacheHourly              map[string]float64
	directConnectPortHourly                 map[string]float64
	mwaaComponentHourly                     map[string]float64
	auroraServerlessV2ACUHourly             float64
	auroraServerlessV2ACUHourlyIOOptimized  float64
	auroraServerlessV1ACUHourly             float64
	mskBrokerInstanceHourly                 map[string]float64
	mskStorageGBMonthly                     float64
	mskStorageThroughputPerMibpsMonthly     float64
	elastiCacheServerlessECPUHourly         map[string]float64
	elastiCacheServerlessStorageGBHourly    map[string]float64
	redshiftNodeInstanceHourly              map[string]float64
	redshiftNodeInstanceReservedHourly      map[string]float64
	openSearchInstanceHourly                map[string]float64
	openSearchExtendedSupportHourly         map[string]float64
	openSearchInstanceReservedHourly        map[string]float64
	openSearchStorageGBMonthly              map[string]float64
	elastiCacheNodeEngineHourly             map[string]float64
	elastiCacheNodeEngineReservedHourly     map[string]float64
	timestreamInfluxDBInstanceHourly        map[string]float64
	timestreamInfluxDBInstanceMultiAZHourly map[string]float64
	timestreamInfluxDBStorageGBMonthly      map[string]float64
	kendraIndexEditionHourly                map[string]float64
	kendraCapacityUnitHourly                map[string]float64
	emrInstanceTypeHourly                   map[string]float64
	memoryDBNodeEngineHourly                map[string]float64
	memoryDBNodeEngineReservedHourly        map[string]float64
	managedBlockchainNodeHourly             map[string]float64
	m2InstanceEngineHourly                  map[string]float64
	gameLiftInstanceHourly                  map[string]float64
	dmsInstanceHourly                       map[string]float64
	dmsInstanceMultiAZHourly                map[string]float64
	dmsServerlessDCUHourly                  float64
	dmsServerlessDCUMultiAZHourly           float64
	appStreamFleetInstanceHourly            map[string]float64
	ec2DedicatedHostFamilyHourly            map[string]float64
	neptuneAnalyticsGraphNCUHourly          float64
	neptuneAnalyticsGraphHourly             map[string]float64
	ecrPerGBMonthly                         float64
	ecrPublicPerGBMonthly                   float64
	neptuneServerlessNCUHourly              float64
	fargateVCPUHourly                       float64
	fargateGBHourly                         float64
	fargateARMVCPUHourly                    float64
	fargateARMGBHourly                      float64
	fargateWindowsVCPUHourly                float64
	fargateWindowsGBHourly                  float64
	fargateWindowsOSHourly                  float64
	fargateEphemeralStorageGBHourly         float64
	// fsxPerGBMonthly is FSx's real per-GB monthly storage rate, keyed by
	// resource.Type ("fsx_windows_file_system"/"fsx_lustre_file_system"/
	// "fsx_openzfs_file_system"/"fsx_ontap_file_system") — see
	// pkg/cost.HourlyRate's shared fsx_*_file_system case.
	fsxPerGBMonthly map[string]float64
	// fsxLustreStorageTierPerGBMonthly is FSx for Lustre's real per-GB
	// monthly storage rate, keyed "<storage_type>|<per_unit_storage_
	// throughput>" (see pkg/pricing.fsxLustreStorageTierPerGBMonthly's doc
	// comment) — Lustre's declared throughput selects a genuinely different
	// storage rate outright rather than adding a surcharge, so this
	// replaces fsxPerGBMonthly["fsx_lustre_file_system"] when the real
	// tier resolves; falls back to that flat rate otherwise (pre-regen, or
	// INTELLIGENT_TIERING storage / an unrecognized tier).
	fsxLustreStorageTierPerGBMonthly map[string]float64
	// fsxLustreScratchPerGBMonthly is FSx for Lustre's Scratch SSD per-GB
	// monthly rate (see RegionalPrices.FSxLustreScratchPerGBMonthly).
	fsxLustreScratchPerGBMonthly float64
	// fsxMultiAZPerGBMonthly mirrors fsxPerGBMonthly's keys, but carries
	// each type's real, separate Multi-AZ rate (no "fsx_lustre_file_system"
	// entry — Lustre has no Multi-AZ SKU) — selected instead of
	// fsxPerGBMonthly when resource.MultiAZ is true.
	fsxMultiAZPerGBMonthly map[string]float64
	// fsxThroughputCapacityPerMibpsMonthly/fsxMultiAZThroughputCapacityPerMibpsMonthly
	// mirror fsxPerGBMonthly/fsxMultiAZPerGBMonthly's keys and Single-AZ/
	// Multi-AZ selection, but carry each type's real, separate provisioned-
	// throughput rate (no "fsx_lustre_file_system" entry — see
	// model.Resource.FSxThroughputCapacity's doc comment) — applied against
	// resource.FSxThroughputCapacity on top of the storage charge above, not
	// instead of it.
	fsxThroughputCapacityPerMibpsMonthly        map[string]float64
	fsxMultiAZThroughputCapacityPerMibpsMonthly map[string]float64
	// fsxProvisionedThroughputPerMibpsMonthly/fsxProvisionedIOPSPerMonthly
	// are the deployment-generation- and HA-topology-specific provisioned
	// throughput ($/MBps-month) and user-provisioned SSD IOPS
	// ($/IOPS-month) rates, keyed "<windows|openzfs|ontap>|<deploymentOption>"
	// (see fsxDeploymentOptionKey). Throughput falls back to the coarse
	// scalars above for a key absent pre-regen; the IOPS surcharge (above
	// the free 3-IOPS-per-GiB baseline) simply isn't added when absent.
	fsxProvisionedThroughputPerMibpsMonthly map[string]float64
	fsxProvisionedIOPSPerMonthly            map[string]float64
	// backupVaultWarmStorageGBMonthly/backupVaultColdStorageGBMonthly are
	// AWS Backup's real per-GB-month storage rates, keyed by a normalized
	// protected-resource-type (see pkg/pricing.backupVaultResourceTypeKey's
	// doc comment) — see UsageBasedMonthly's "backup_vault" case.
	backupVaultWarmStorageGBMonthly map[string]float64
	backupVaultColdStorageGBMonthly map[string]float64
	// backupApplianceNodeMonthly/backupApplianceSnapshotFee/
	// backupApplianceLogBackupRPHourly: see RegionalPrices.
	// BackupApplianceNodeMonthly's doc comment.
	backupApplianceNodeMonthly                    float64
	backupApplianceSnapshotFee                    map[string]float64
	backupApplianceLogBackupRPHourly              map[string]float64
	backupApplianceCopyToAppliancePerGB           map[string]float64
	openSearchServerlessOCUHourly                 float64
	qBusinessIndexEditionHourly                   map[string]float64
	bedrockProvisionedThroughputModelHourly       map[string]float64
	lambdaProvisionedConcurrencyGBSecondHourly    float64
	lambdaProvisionedConcurrencyARMGBSecondHourly float64

	usageBasedPerUnitRates           map[string]float64
	lambdaPerGBSecondUSD             float64
	lambdaPerGBSecondARMUSD          float64
	lambdaEphemeralPerGBSecondUSD    float64
	lambdaEphemeralPerGBSecondARMUSD float64

	iopsPricePerUnitMonthly                 float64
	throughputPricePerMBpsMonthly           float64
	ebsGP3IOPSPricePerUnitMonthly           float64
	ebsIO2IOPSTieredPricePerUnitMonthly     map[string]float64
	efsProvisionedThroughputPerMibpsMonthly float64
	rdsGP3IOPSPricePerUnitMonthly           map[string]float64
	rdsGP3ThroughputPricePerMBpsMonthly     map[string]float64
	rdsIO1IOPSPricePerUnitMonthly           map[string]float64
	rdsIO2IOPSPricePerUnitMonthly           map[string]float64
	rdsStorageSingleAZPerGBMonth            map[string]float64
	rdsStorageMultiAZPerGBMonth             map[string]float64
	snapshotSizePricePerGBMonthly           float64
	dataOutPricePerGB                       float64
	dataOutTiersPerGB                       []DataTransferTier
	cognitoMAUTiers                         map[string][]DataTransferTier
	cognitoFreeMAU                          float64
	dataInPricePerGB                        float64
	crossAZDataPricePerGB                   float64
	interRegionDataOutPerGB                 map[string]float64
	natDataPricePerGB                       float64
	transitGatewayDataPricePerGB            float64
	cloudWANVPCDataPricePerGB               float64
	cloudWANS2SVPNDataPricePerGB            float64
	elasticIPsPriceMonthly                  float64
	multiAZMultiplier                       float64
	multiAZMultiplierByEngine               map[string]float64
	rdsBackupRetentionPricePerGBDay         float64
	docdbBackupRetentionPricePerGBDay       float64
	retentionPricePerDayMonthly             float64
	dynamoRCUPricePerUnitMonthly            float64
	dynamoWCUPricePerUnitMonthly            float64
	dynamoRWCUPricePerUnitMonthly           float64
	dynamoIARCUPricePerUnitMonthly          float64
	dynamoIAWCUPricePerUnitMonthly          float64
	dynamoIARWCUPricePerUnitMonthly         float64
	dynamoStorageTiers                      map[string][]DataTransferTier
	usageRateTiers                          map[string][]DataTransferTier
	osHourlyMultiplier                      map[string]float64
	lcuHourlyRate                           map[string]float64
	elbDataProcessedPerGB                   float64
	unavailableResourceTypes                map[string]bool

	// discountFraction is --price-overrides' resolved result (see
	// pkg/priceoverrides.File.ResolveForRegion): resource type (lowercase,
	// e.g. "ec2") -> a flat discount fraction (0-1) applied to HourlyRate's
	// result just before it returns. nil/empty by default — every rate this
	// catalog returns is the real, on-demand rate exactly as it always has
	// been, unless a caller explicitly opts in via ApplyPriceOverrides.
	discountFraction map[string]float64
	// region is the one these prices are for, "" when the file doesn't say.
	region string
}

// Region is the region these prices are for: the catalog's own default one
// when it was loaded without any.
func (p *PriceCatalog) Region() string { return p.region }

// discounted applies resourceType's --price-overrides discount to amount.
func (p *PriceCatalog) discounted(resourceType string, amount float64) float64 {
	return amount * (1 - p.discountFraction[strings.ToLower(resourceType)])
}

// ApplyPriceOverrides sets the flat, per-resource-type discount HourlyRate
// applies from here on — see pkg/priceoverrides. Safe to call with an empty
// or nil map (a no-op, same as never calling it at all).
func (p *PriceCatalog) ApplyPriceOverrides(discountFraction map[string]float64) {
	p.discountFraction = discountFraction
}

func (p *PriceCatalog) SupportedEC2InstanceTypes() []string {
	types := make([]string, 0, len(p.ec2HourlyUSD))
	for instanceType := range p.ec2HourlyUSD {
		types = append(types, instanceType)
	}
	sort.Strings(types)
	return types
}

// SupportedRDSInstanceClasses mirrors SupportedEC2InstanceTypes for RDS/
// Aurora's instance_class dimension (e.g. "db.r6g.large").
func (p *PriceCatalog) SupportedRDSInstanceClasses() []string {
	classes := make([]string, 0, len(p.rdsInstanceHourly))
	for instanceClass := range p.rdsInstanceHourly {
		classes = append(classes, instanceClass)
	}
	sort.Strings(classes)
	return classes
}

// ec2NonLinuxOS lists the non-Linux operating systems the catalog has
// per-type rates for (ec2_non_linux_hourly and
// ec2_dedicated_non_linux_hourly keys).
var ec2NonLinuxOS = map[string]bool{"windows": true, "rhel": true, "sles": true}

// osAdjustedHourly turns linuxHourly (the Shared- or Dedicated-tenancy
// Linux on-demand rate for instanceType) into the rate for os, from the
// real per-instance-type table for that tenancy (ec2NonLinuxHourly or
// ec2DedicatedNonLinuxHourly). AWS's OS premium is not a flat multiple of
// the Linux rate (the Windows premium is a flat ~$0.046/vCPU-hr, SUSE a
// capped flat fee), so a type the table doesn't have is left unpriced
// rather than scaled by the m5.large-derived osHourlyMultiplier: either AWS
// doesn't sell that OS on that type in the region (Windows on Graviton), or
// the catalog has no such table (one written before it existed).
func (p *PriceCatalog) osAdjustedHourly(linuxHourly float64, os, instanceType string, dedicated bool) (float64, error) {
	if os == "" || os == "linux" {
		return linuxHourly, nil
	}
	if !ec2NonLinuxOS[os] {
		return 0, unpricedf("unsupported os %q", os)
	}
	table, tenancy := p.ec2NonLinuxHourly, "Shared"
	if dedicated {
		table, tenancy = p.ec2DedicatedNonLinuxHourly, "Dedicated"
	}
	byType := table[os]
	if len(byType) == 0 {
		return 0, unpricedf("the price catalog has no %s-tenancy %s rates (run update-prices for a newer catalog)", tenancy, os)
	}
	if real, ok := byType[strings.ToLower(instanceType)]; ok && real > 0 {
		return real, nil
	}
	return 0, unpricedf("AWS doesn't sell %s on %s with %s tenancy in this region (no on-demand rate in its price list)", os, instanceType, tenancy)
}

// HourlyRate returns the estimated hourly cost in USD for a single resource.
func (p *PriceCatalog) HourlyRate(resource model.Resource) (float64, error) {
	var hourly float64
	// noBaseRate is set when no rate table knows this type at all; see the
	// end of this function.
	var noBaseRate string
	// liveSpotHourly is the --with-usage Spot quote in hourly, per instance.
	var liveSpotHourly float64

	// multiAZDBCluster is the non-Aurora "Multi-AZ DB cluster" (aws_rds_cluster
	// declaring db_cluster_instance_class — MySQL/PostgreSQL, 1 writer + 2
	// readable standbys). Unlike a provisioned Aurora cluster (whose compute
	// cost lives on the sibling rds_cluster_instance and leaves InstanceType
	// empty on the cluster resource), this variant carries its own bundled
	// whole-cluster compute + Multi-AZ-cluster storage/IOPS. Detected once
	// here because the storage/IOPS/multiplier blocks after the switch need it
	// too. db.serverless is Aurora Serverless v2, handled separately.
	multiAZDBCluster := strings.EqualFold(resource.Type, "rds_cluster") &&
		resource.InstanceType != "" && !strings.EqualFold(resource.InstanceType, "db.serverless")

	switch strings.ToLower(resource.Type) {
	case "ec2":
		if resource.InstanceType == "" {
			return 0, missingField("ec2", resource.Name, "instance_type")
		}
		// An AMI whose billing code carries a license the catalog has no
		// rate for (SQL Server, RHEL with HA, Ubuntu Pro, Windows BYOL...;
		// see model.Resource.OSUnsupported). Billing it at the plain
		// Windows/RHEL/Linux rate would be a guess, so the compute line
		// stays unpriced. A stopped instance or one on a Dedicated Host
		// bills no compute line at all, so nothing is missing there.
		if resource.OSUnsupported != "" && !resource.EC2Stopped && !strings.EqualFold(strings.TrimSpace(resource.Tenancy), "host") {
			return 0, unpricedf("ec2 resource %q runs %s (its AMI's billing code): the price catalog has Linux, Windows, RHEL and SUSE rates only, so it's left unpriced rather than billed at a base OS rate (What-If's OS field, or --os, would price it at that base rate, without the license)", resource.Name, resource.OSUnsupported)
		}

		// A Spot instance / Spot-capacity node group bills the current Spot
		// price for its AZ, which varies continuously and is not in the price
		// catalog (only ec2:DescribeSpotPriceHistory has it — a live,
		// --with-usage call). Spot is always <= on-demand, typically 50-70%
		// cheaper, so pricing it at the on-demand rate is a large, one-sided
		// overcharge. Left unpriced instead -- same posture as
		// batch_compute_environment's SPOT type and the project's rule that
		// an honest gap beats a confidently-wrong number. When --with-usage
		// fetched a live quote onto resource.SpotHourlyRate, price the compute
		// line there instead (storage/IPv4/data-transfer below still bill at
		// their on-demand rates — Spot only discounts compute).
		spotPriced := false
		if resource.SpotMarket && !resource.EC2Stopped {
			if resource.SpotHourlyRate <= 0 {
				return 0, unpricedf("ec2 resource %q is Spot-market capacity — the real Spot price is per-AZ, time-varying, and not in the price catalog; left unpriced rather than billed at the ~2-3x-higher on-demand rate (run --with-usage for a live Spot quote)", resource.Name)
			}
			os := strings.TrimSpace(strings.ToLower(resource.OS))
			if os != "" && os != "linux" {
				// FetchSpotPrices only queries the Linux/UNIX product
				// description; a Windows/RHEL/SLES Spot rate is neither fetched
				// nor derivable from the on-demand OS premium, so this stays
				// unpriced even with --with-usage.
				return 0, unpricedf("ec2 resource %q is non-Linux (%s) Spot-market capacity — only the Linux/UNIX Spot rate is fetched by --with-usage; left unpriced", resource.Name, os)
			}
			hourly = resource.SpotHourlyRate
			liveSpotHourly = hourly
			spotPriced = true
		}

		// tenancy="host" places the instance on a Dedicated Host the
		// caller already tracks (and pays for) as its own
		// "ec2_dedicated_host" resource -- AWS bills the whole host, not
		// the individual instances running on it, so this instance's own
		// compute line item is genuinely $0, not merely unknown. Skipping
		// straight past the rate lookup/OS multiplier below (rather than
		// returning unpricedf) reflects that: a real, confirmed $0, not
		// "we don't know".
		tenancy := strings.ToLower(strings.TrimSpace(resource.Tenancy))
		// A stopped/stopping instance bills $0 for compute -- AWS only keeps
		// charging for its EBS volumes (priced below) and any explicit
		// Elastic IP (its own separate "eip" resource). This is a real,
		// confirmed $0 for the compute line, not "unknown": skip straight
		// past the rate lookup/OS multiplier the same way tenancy="host"
		// does. The auto-assigned public IPv4 address is released when an
		// instance stops, so PublicIPv4 is skipped too (further below);
		// explicit Elastic IPs survive and are billed on their own resource.
		if tenancy != "host" && !resource.EC2Stopped && !spotPriced {
			// tenancy="dedicated" is a real, separate SKU from Shared's
			// ec2HourlyUSD (confirmed against the real bulk offer file:
			// usagetype "DedicatedUsage:<type>", not "DedicatedRes:<type>"
			// -- the latter is a distinct, $0-priced "Dedicated
			// Reservation" product, not the per-instance-hour rate a plain
			// dedicated instance actually bills). Empty/"default" tenancy
			// (Terraform's own real default) keeps the existing Shared rate.
			rates := p.ec2HourlyUSD
			if tenancy == "dedicated" {
				rates = p.ec2DedicatedHourlyUSD
			}
			price, ok := rates[strings.ToLower(resource.InstanceType)]
			if !ok {
				if strings.TrimSpace(resource.Tenancy) == "" {
					return 0, unpricedf("unsupported ec2 instance type %q", resource.InstanceType)
				}
				return 0, unpricedf("unsupported ec2 instance type %q (tenancy %q)", resource.InstanceType, resource.Tenancy)
			}
			hourly = price

			os := strings.TrimSpace(strings.ToLower(resource.OS))
			adjusted, err := p.osAdjustedHourly(hourly, os, resource.InstanceType, tenancy == "dedicated")
			if err != nil {
				return 0, err
			}
			hourly = adjusted
		}

		if resource.SizeGB > 0 {
			rootVolumeType := strings.ToLower(resource.VolumeType)
			if rootVolumeType == "" {
				// AWS's real default when RunInstances' BlockDeviceMapping
				// doesn't specify a volume type is "gp2", not "gp3" — gp3 is
				// ~20% cheaper per GB-month (see ebs_monthly_per_gb in the
				// price catalog), so defaulting to it here silently
				// underpriced every root volume with no declared type.
				rootVolumeType = "gp2"
			}
			monthlyPerGB, ok := p.ebsMonthlyPerGB[rootVolumeType]
			if !ok {
				return 0, unpricedf("unknown root volume type %q", resource.VolumeType)
			}
			hourly += monthlyToHourly(monthlyPerGB * float64(resource.SizeGB))
		}

		// AWS has billed every public IPv4 address, Elastic or plain
		// auto-assigned, at the same rate since Feb 2024 (see the "eip"
		// case's doc comment below) — reusing elasticIPsPriceMonthly rather
		// than a separate fetch, since it's genuinely the same AWS SKU.
		if resource.PublicIPv4 && !resource.EC2Stopped {
			hourly += monthlyToHourly(p.elasticIPsPriceMonthly)
		}

	// ec2_fleet_unresolved is a Spot Fleet / EC2 Fleet whose target capacity
	// is spread across two or more weighted instance types (the parser only
	// emits "ec2" for a fleet that resolves to a single type — see pkg/parser's
	// aws_spot_fleet_request / aws_ec2_fleet case). There's no single rate to
	// bill a weighted multi-type fleet at, and the fleet IS running instances,
	// so this surfaces as [Not available] rather than the silent $0 an
	// unsupported type used to get. Same posture as Spot EC2 without a live
	// --with-usage quote.
	case "ec2_fleet_unresolved":
		return 0, unpricedf("%q is a Spot Fleet / EC2 Fleet spread across multiple weighted instance types — there's no single rate to price a weighted multi-type fleet; see its launch-template overrides for the instance mix", resource.Name)

	// The other "_unresolved" types are resources that always run something
	// billable whose instance type or model isn't in the configuration.
	// They used to fall through to the default case and show as "(free)",
	// which told the user something false (2026-12-02): they're reported as
	// not priced instead, with the reason. A group explicitly scaled to 0
	// still runs nothing and stays a real $0.
	case "autoscaling_group_unresolved":
		if resourceCount(resource) == 0 {
			return 0, nil
		}
		return 0, unpricedf("%q: which instance type this Auto Scaling group runs can't be known from the configuration (a mixed_instances_policy lets AWS choose among several types, or the launch template isn't in this configuration), so its cost can't be known. Tip: try it in what-if with one of the instance types it can run (one of its mixed_instances_policy overrides) to see that price; --with-usage reads the types actually running in your account", resource.Name)
	case "elastic_beanstalk_environment_unresolved":
		if resourceCount(resource) == 0 {
			return 0, nil
		}
		return 0, unpricedf("%q: no instance type is declared for this Elastic Beanstalk environment, so its cost can't be known; declare the aws:autoscaling:launchconfiguration InstanceType (or aws:ec2:instances InstanceTypes) option", resource.Name)
	case "bedrock_provisioned_throughput_unresolved":
		return 0, unpricedf("%q: its model isn't one with a published Provisioned Throughput price this tool can map (a custom, fine-tuned or imported model, or an unmapped one), so its cost can't be known", resource.Name)

	// lightsail_instance's OS field carries "windows"/"" derived at parse
	// time from blueprint_id (not bundle_id — see
	// parser.lightsailBlueprintOS's doc comment): a Windows blueprint bills
	// the same bundle_id tier at a real, separate, ~90%-pricier rate, not
	// the Linux/Unix rate lightsailBundleMonthly holds.
	case "lightsail_instance":
		if resource.InstanceType == "" {
			return 0, missingField("lightsail", resource.Name, "bundle_id")
		}
		bundleMonthly := p.lightsailBundleMonthly
		if resource.OS == "windows" {
			bundleMonthly = p.lightsailWindowsBundleMonthly
		}
		monthly, ok := bundleMonthly[lightsailBaseBundleName(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported lightsail bundle_id %q", resource.InstanceType)
		}
		hourly = monthlyToHourly(monthly)

	// lightsail_database reuses InstanceType to carry bundle_id — the "_ha"
	// infix (e.g. "large_ha_2_0") already fully encodes the High
	// Availability variant, so no separate HA field is needed; the same
	// lightsailBaseBundleName generation-suffix stripping used for
	// lightsail_instance turns it into "large_ha", matching the catalog
	// key built by pkg/pricing's lightsailDatabaseBundleMonthlyPrices.
	case "lightsail_database":
		if resource.InstanceType == "" {
			return 0, missingField("lightsail_database", resource.Name, "bundle_id")
		}
		monthly, ok := p.lightsailDatabaseBundleMonthly[lightsailBaseBundleName(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported lightsail database bundle_id %q", resource.InstanceType)
		}
		hourly = monthlyToHourly(monthly)

	// workspaces_workspace reuses InstanceType to carry
	// workspace_properties.compute_type_name (defaults to "VALUE", matching
	// Terraform's own real schema default rather than requiring it
	// declared) and WorkspacesRunningMode to carry running_mode (defaults
	// to "ALWAYS_ON", same reasoning — both confirmed against the
	// aws_workspaces_workspace Terraform resource's real schema, not
	// assumed). AutoStop only prices the always-billed base fee, see
	// cost.RegionalPrices.WorkspacesAutoStopBaseMonthly's doc comment.
	case "workspaces_workspace":
		// InstanceType arrives already lowercased (pkg/parser's
		// normalizeResource lowercases it unconditionally for every
		// resource type), so the default and lookup below match
		// pkg/pricing's lowercased workspacesAlwaysOnMonthly/
		// workspacesAutoStopBaseMonthly keys, not Terraform's real
		// uppercase compute_type_name enum spelling.
		computeType := resource.InstanceType
		if computeType == "" {
			computeType = "value"
		}
		runningMode := resource.WorkspacesRunningMode
		if runningMode == "" {
			runningMode = "ALWAYS_ON"
		}
		var monthlyRates map[string]float64
		switch runningMode {
		case "ALWAYS_ON":
			monthlyRates = p.workspacesAlwaysOnMonthly
		case "AUTO_STOP":
			monthlyRates = p.workspacesAutoStopBaseMonthly
		default:
			return 0, unpricedf("unsupported workspaces running_mode %q", resource.WorkspacesRunningMode)
		}
		monthly, ok := monthlyRates[computeType]
		if !ok {
			return 0, unpricedf("unsupported workspaces compute_type_name %q", computeType)
		}
		hourly = monthlyToHourly(monthly)

	// codebuild_fleet reuses InstanceType to carry compute_type (already
	// lowercased by pkg/parser's normalizeResource) and reuses Count to
	// carry base_capacity — the real declared machine count, multiplied
	// into hourly automatically by the generic Count handling at the
	// bottom of this function, same reuse pattern as Redshift's
	// number_of_nodes. This is a genuine 3-way branch on compute_type —
	// see cost.RegionalPrices.CodeBuildFleetGeneralHourly's doc comment
	// and pkg/pricing.codebuildFleetGeneralHourlyPrices for the real bulk
	// data this is built from.
	case "codebuild_fleet":
		envFamily, envOK := codebuildFleetEnvironmentTypeFamily[resource.CodeBuildFleetEnvironmentType]
		switch resource.InstanceType {
		case "custom_instance_type":
			if resource.CodeBuildFleetInstanceType == "" {
				return 0, missingField("codebuild_fleet", resource.Name, "compute_configuration.instance_type")
			}
			if !envOK {
				return 0, unpricedf("unsupported codebuild fleet environment_type %q", resource.CodeBuildFleetEnvironmentType)
			}
			key := strings.ToLower(envFamily.os) + ":" + strings.ToLower(resource.CodeBuildFleetInstanceType)
			price, ok := p.codebuildFleetCustomInstanceHourly[key]
			if !ok {
				return 0, unpricedf("unsupported codebuild fleet instance_type %q", resource.CodeBuildFleetInstanceType)
			}
			hourly = price

		case "attribute_based_compute":
			if !envOK {
				return 0, unpricedf("unsupported codebuild fleet environment_type %q", resource.CodeBuildFleetEnvironmentType)
			}
			price, ok := p.codebuildFleetAttributeBasedRate(envFamily.os, envFamily.family, resource.CodeBuildFleetVCPU, resource.CodeBuildFleetMemoryGiB, resource.CodeBuildFleetMachineType)
			if !ok {
				return 0, unpricedf("no codebuild fleet shape satisfies vcpu=%d memory=%dGiB machine_type=%q for environment_type %q",
					resource.CodeBuildFleetVCPU, resource.CodeBuildFleetMemoryGiB, resource.CodeBuildFleetMachineType, resource.CodeBuildFleetEnvironmentType)
			}
			hourly = price

		default: // BUILD_GENERAL1_SMALL/MEDIUM/LARGE/XLARGE/2XLARGE
			size, sizeOK := codebuildFleetGeneral1SizeSuffix[strings.ToUpper(resource.InstanceType)]
			if !sizeOK {
				return 0, unpricedf("unsupported codebuild fleet compute_type %q", resource.InstanceType)
			}
			if !envOK {
				return 0, unpricedf("unsupported codebuild fleet environment_type %q", resource.CodeBuildFleetEnvironmentType)
			}
			generation := "g1"
			if envFamily.family == "arm.m2" {
				generation = "" // Mac's family already carries its own generation tag
			}
			computeType := envFamily.family
			if generation != "" {
				computeType += "." + generation
			}
			computeType += "." + size
			key := strings.ToLower(envFamily.os) + ":" + computeType
			price, ok := p.codebuildFleetGeneralHourly[key]
			if !ok {
				return 0, unpricedf("unsupported codebuild fleet compute_type %q for environment_type %q", resource.InstanceType, resource.CodeBuildFleetEnvironmentType)
			}
			hourly = price
		}

	// sagemaker_app reuses InstanceType to carry app_type (lowercased by
	// pkg/parser's normalizeResource) and SageMakerAppInstanceType to
	// carry resource_spec.instance_type — a genuine 3-shape branch, see
	// cost.RegionalPrices.SageMakerAppInstanceHourly's doc comment.
	// JupyterServer/DetailedProfiler are deliberately absent from every
	// branch below: real bulk data confirms neither has a billable
	// instance rate at all (JupyterServer only ever runs on the unbilled
	// "system" value per AWS's own CloudFormation docs), so both fall
	// through to unpriced rather than guessed at.
	case "sagemaker_app":
		switch resource.InstanceType {
		case "tensorboard":
			hourly = p.sagemakerAppTensorBoardHourly

		case "canvas":
			hourly = p.sagemakerAppCanvasSessionHourly

		case "kernelgateway", "codeeditor", "jupyterlab", "rstudioserverpro", "rsessiongateway":
			instanceType := resource.SageMakerAppInstanceType
			// "system" is a real, documented instance_type value —
			// AWS itself translates it to ml.t3.medium for
			// KernelGateway apps (the only app_type this translation
			// is confirmed for).
			if resource.InstanceType == "kernelgateway" && strings.EqualFold(instanceType, "system") {
				instanceType = "ml.t3.medium"
			}
			if instanceType == "" {
				return 0, missingField("sagemaker_app", resource.Name, "resource_spec.instance_type")
			}
			price, ok := p.sagemakerAppInstanceHourly[resource.InstanceType+":"+strings.ToLower(instanceType)]
			if !ok {
				return 0, unpricedf("unsupported sagemaker app %q instance_type %q", resource.InstanceType, resource.SageMakerAppInstanceType)
			}
			hourly = price

		default:
			return 0, unpricedf("unsupported sagemaker app_type %q", resource.InstanceType)
		}

	// media_convert_queue reuses Count to carry
	// reservation_plan_settings.reserved_slots, multiplied into the flat
	// per-slot rate generically at the bottom of this function, same
	// reuse pattern as Redshift's number_of_nodes. Only RESERVED queues
	// have a real flat rate — ON_DEMAND (Terraform's own real default)
	// bills per-minute by codec/resolution/quality/framerate, too granular
	// to resolve from static config, so it's deliberately left unpriced
	// rather than guessed at (see pkg/pricing's
	// mediaConvertReservedSlotMonthly doc comment).
	case "media_convert_queue":
		if resource.MediaConvertPricingPlan != "RESERVED" {
			return 0, unpricedf("media_convert_queue pricing_plan %q not priced (only RESERVED queues have a flat rate)", resource.MediaConvertPricingPlan)
		}
		hourly = monthlyToHourly(p.mediaConvertReservedSlotMonthly)

	// medialive_channel prices the channel's own real input ingestion
	// rate only — every configured video output is a separate synthetic
	// "medialive_channel_output" Children entry (see
	// model.Resource.MediaLiveChannelClass's doc comment for why), summed
	// in automatically by pkg/cost.calculator's recursive Breakdown, not
	// here.
	case "medialive_channel":
		pipeline, ok := medialiveChannelClassPipeline[resource.MediaLiveChannelClass]
		if !ok {
			return 0, unpricedf("unsupported medialive channel_class %q", resource.MediaLiveChannelClass)
		}
		codec, ok := medialiveInputCodecBulkName[resource.MediaLiveInputCodec]
		if !ok {
			return 0, unpricedf("unsupported medialive input codec %q", resource.MediaLiveInputCodec)
		}
		bitrateBucket, ok := medialiveInputBitrateBucket[resource.MediaLiveInputMaxBitrate]
		if !ok {
			return 0, unpricedf("unsupported medialive input maximum_bitrate %q", resource.MediaLiveInputMaxBitrate)
		}
		resolution := strings.ToLower(resource.MediaLiveInputResolution)
		key := pipeline + ":" + codec + ":" + resolution + ":" + bitrateBucket
		price, ok := p.mediaLiveInputHourly[key]
		if !ok {
			return 0, unpricedf("unsupported medialive input specification %q/%q/%q/%q", pipeline, codec, resolution, resource.MediaLiveInputMaxBitrate)
		}
		hourly = price

	// medialive_channel_output is a synthetic child this tool's Terraform
	// parser creates per real declared video output (see
	// convertTerraformResource's "aws_medialive_channel" case) — never a
	// resource type any real IaC format declares directly. InstanceType
	// carries the output's codec ("avc"/"hevc" — video_codec_settings'
	// oneof key, the only two real options aws_medialive_channel's schema
	// exposes; MPEG-2/AV1 have no equivalent Terraform block at all).
	case "medialive_channel_output":
		pipeline, ok := medialiveChannelClassPipeline[resource.MediaLiveChannelClass]
		if !ok {
			return 0, unpricedf("unsupported medialive channel_class %q", resource.MediaLiveChannelClass)
		}
		if resource.MediaLiveOutputHeight <= 0 {
			return 0, unpricedf("medialive_channel_output resource %q missing video_descriptions height (both height and width are optional in Terraform's schema, but a real resolution tier can't be classified without one)", resource.Name)
		}
		if resource.MediaLiveOutputFramerate <= 0 {
			return 0, unpricedf("medialive_channel_output resource %q missing a resolvable framerate (h264_settings' framerate fields are optional in Terraform's schema; declare framerate_numerator/framerate_denominator explicitly)", resource.Name)
		}
		resolution := medialiveResolutionTier(resource.MediaLiveOutputHeight)
		frameRate := medialiveFrameRateBucket(resource.MediaLiveOutputFramerate)

		var key string
		switch resource.InstanceType {
		case "avc":
			quality, ok := medialiveH264QualityLevel[resource.MediaLiveOutputQualityLevel]
			if !ok {
				return 0, unpricedf("medialive_channel_output resource %q missing/unsupported h264_settings.quality_level %q", resource.Name, resource.MediaLiveOutputQualityLevel)
			}
			bitrateBucket := "na"
			if quality == "standard" && (resolution == "sd" || resolution == "hd") {
				bitrateBucket, ok = medialiveOutputBitrateBucket(resource.MediaLiveOutputBitrateBps)
				if !ok {
					return 0, unpricedf("medialive_channel_output resource %q h264_settings.bitrate %d bps has no confirmed real rate", resource.Name, resource.MediaLiveOutputBitrateBps)
				}
			}
			key = pipeline + ":avc:" + resolution + ":" + quality + ":" + frameRate + ":" + bitrateBucket
		case "hevc":
			// Real bulk data confirms HEVC channel outputs only ever bill
			// at one video quality tier ("Standard") — h265_settings has
			// no quality_level-equivalent field to read one from anyway.
			key = pipeline + ":hevc:" + resolution + ":standard:" + frameRate + ":na"
		default:
			return 0, unpricedf("unsupported medialive output codec %q (only h264_settings/h265_settings are reachable via aws_medialive_channel)", resource.InstanceType)
		}
		price, ok := p.mediaLiveOutputHourly[key]
		if !ok {
			return 0, unpricedf("unsupported medialive output specification %q", key)
		}
		hourly = price

	// mq_broker is priced per real declared engine_type/deployment_mode
	// (model.MQBrokerKey) as well as instance_type — previously every real
	// combination collapsed into "whichever matching product for a given
	// instance type was seen first" during catalog generation, silently
	// mispricing up to 3 of every 4 real engine/deployment-mode combos (see
	// model.Resource.MQEngineType's doc comment for the confirmed real
	// rates). The bulk file's real "instanceType" attribute has no "mq."
	// prefix (e.g. "m5.large"), unlike Terraform's real host_instance_type
	// values (e.g. "mq.m5.large", confirmed against the real schema
	// examples) — stripped here before lookup, a second real bug this fix
	// also closes (every mq_broker was previously unpriced outright, since
	// the un-stripped "mq."-prefixed key never matched the un-prefixed
	// bulk-derived map key).
	case "mq_broker":
		if resource.InstanceType == "" {
			return 0, i18n.Errorf("mq_broker resource %q missing broker instance_type", resource.Name)
		}
		if resource.MQEngineType == "" {
			return 0, i18n.Errorf("mq_broker resource %q missing broker engine_type", resource.Name)
		}
		instanceType := strings.TrimPrefix(strings.ToLower(resource.InstanceType), "mq.")
		prices, ok := p.mqBrokerHourlyByEngine[model.MQBrokerKey(resource.MQEngineType, resource.MultiAZ)]
		if !ok {
			return 0, unpricedf("unsupported mq broker engine_type %q", resource.MQEngineType)
		}
		price, ok := prices[instanceType]
		if !ok {
			return 0, unpricedf("unsupported mq broker instance_type %q", resource.InstanceType)
		}
		hourly = price

	case "sagemaker_notebook":
		if resource.InstanceType == "" {
			return 0, missingField("sagemaker_notebook", resource.Name, "instance_type")
		}
		price, ok := p.sagemakerNotebookHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported sagemaker notebook instance_type %q", resource.InstanceType)
		}
		hourly = price

		// The ML storage volume (volume_size, default 5 GB) bills per
		// GB-month at its own real rate — added only once the catalog
		// carries that rate (a pre-this-field catalog leaves it at $0,
		// unchanged). SizeGB is 0 when volume_size wasn't in the parsed
		// input at all (a plan without an explicit volume_size).
		if resource.SizeGB > 0 && p.sagemakerMLStorageGBMonthly > 0 {
			hourly += monthlyToHourly(p.sagemakerMLStorageGBMonthly * float64(resource.SizeGB))
		}

	// "eip" is a standalone Elastic IP (aws_eip/AWS::EC2::EIP/aws:ec2/eip),
	// priced at the same elasticIPsPriceMonthly rate resource.ElasticIPs
	// (a count field on another resource, e.g. what-if's --elastic-ips)
	// already uses — one "eip" resource represents exactly one address.
	// AWS has billed all public IPv4 addresses at this same rate since Feb
	// 2024, in-use or not (see pkg/pricing's elasticIPHourly), so this
	// isn't a "used to be free while attached" case: an unassociated
	// address costs exactly as much as an associated one, for zero value.
	case "eip":
		hourly = monthlyToHourly(p.elasticIPsPriceMonthly)

	case "sagemaker_endpoint":
		if resource.InstanceType == "" {
			return 0, missingField("sagemaker_endpoint", resource.Name, "instance_type")
		}
		price, ok := p.sagemakerEndpointHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported sagemaker endpoint instance_type %q", resource.InstanceType)
		}
		hourly = price

		// A production variant's optional ML storage volume
		// (volume_size_in_gb — only valid for instance types without local
		// NVMe) bills per GB-month per instance, at the same rate as the
		// notebook volume above. The generic resourceCount multiplier at
		// the end of this function scales it by initial_instance_count.
		// Added only once the catalog carries the rate.
		if resource.SizeGB > 0 && p.sagemakerMLStorageGBMonthly > 0 {
			hourly += monthlyToHourly(p.sagemakerMLStorageGBMonthly * float64(resource.SizeGB))
		}

	// kinesis_stream: ON_DEMAND mode bills a flat per-stream-hour base fee
	// (resourceHourly["kinesis_stream_ondemand"]) regardless of shard
	// count — a completely different real rate from PROVISIONED mode's
	// per-shard charge, not a heuristic (see
	// pkg/pricing.kinesisStreamOnDemandHourly's doc comment). PROVISIONED
	// mode (the default when KinesisStreamMode is empty, matching
	// Terraform's own historical default) multiplies the real per-shard
	// rate by the real declared shard_count; a shard_count of 0 (should
	// never happen for a real PROVISIONED stream, but guards against a
	// missing/unparsed value) falls back to 1 shard rather than pricing at
	// $0.
	case "kinesis_stream":
		if resource.KinesisStreamMode == "ON_DEMAND" {
			hourly = p.resourceHourly["kinesis_stream_ondemand"]
			// Declared traffic (usage file): GB written (monthly_gb) and GB
			// read with GetRecords (monthly_read_gb), each per GB.
			// Retention past 24h (GB-month per band) and enhanced fan-out
			// reads (per GB) — see kinesisRetainedBands.
			extGB, longGB, _, _ := kinesisRetainedBands(resource)
			traffic, err := p.sumPerUnitUsage(
				perUnitItem{"kinesis_stream_ondemand_ingest", resource.MonthlyUsageQuantity},
				perUnitItem{"kinesis_stream_ondemand_read", resource.ReadGB},
				perUnitItem{"kinesis_ondemand_extended_retention", extGB},
				perUnitItem{"kinesis_ondemand_long_term_retention", longGB},
				perUnitItem{"kinesis_ondemand_efo_read", resource.KinesisEFOReadGB})
			if err != nil {
				return 0, err
			}
			hourly += monthlyToHourly(traffic)
		} else {
			shards := resource.KinesisStreamShardCount
			if shards <= 0 {
				shards = 1
			}
			hourly = p.resourceHourly["kinesis_stream"] * float64(shards)
			// Declared PUT payload units, data kept past 7 days and read
			// from it, and enhanced fan-out reads (usage file). The 24h-7d
			// band is the per-shard-hour addon below, not per GB.
			_, longGB, _, _ := kinesisRetainedBands(resource)
			usage, err := p.sumPerUnitUsage(
				perUnitItem{"kinesis_stream_put_payload_unit", resource.KinesisPutPayloadUnits},
				perUnitItem{"kinesis_long_term_retention", longGB},
				perUnitItem{"kinesis_long_term_read", resource.KinesisLongTermReadGB},
				perUnitItem{"kinesis_efo_read", resource.KinesisEFOReadGB})
			if err != nil {
				return 0, err
			}
			hourly += monthlyToHourly(usage)

			// Extended retention (Terraform's real default retention_period
			// is 24h — the free allocation) — a real PROVISIONED-mode-only
			// per-shard-hour addon on top of the base rate above, applied
			// whenever retention is raised past 24h at all (the flat addon
			// rate, confirmed against the real bulk offer file, covers the
			// 24h-7day band; beyond 7 days AWS adds a separate, usage-based
			// per-GB-stored charge on top, not modeled here — see
			// kinesisExtendedRetentionShardHourly's doc comment).
			if resource.KinesisRetentionHours > 24 {
				rate, ok := p.resourceHourly["kinesis_stream_extended_retention"]
				if !ok {
					return 0, unpricedf("no Kinesis extended-retention shard-hour price available in this region")
				}
				hourly += rate * float64(shards)
			}
		}

	// kinesis_stream_consumer (Enhanced Fan-Out) — priced by its real
	// cross-referenced shard count (KinesisConsumerShardCount, resolved by
	// pkg/parser from stream_arn against the owning stream's shard_count;
	// see kinesisConsumerShardCounts' doc comment) × the real per-
	// consumer-shard-hour rate. A consumer whose stream reference couldn't
	// be resolved (e.g. the stream isn't in this same plan/config) stays
	// unpriced rather than guessing a shard count.
	case "kinesis_stream_consumer":
		if resource.KinesisConsumerShardCount <= 0 {
			return 0, unpricedf("could not resolve %q's owning stream shard count", resource.Name)
		}
		rate, ok := p.resourceHourly["kinesis_stream_consumer"]
		if !ok {
			return 0, unpricedf("no Kinesis enhanced fan-out consumer price available")
		}
		hourly = rate * float64(resource.KinesisConsumerShardCount)

	case "cloudsearch_domain":
		if resource.InstanceType == "" {
			return 0, missingField("cloudsearch_domain", resource.Name, "instance_type")
		}
		price, ok := p.cloudSearchInstanceHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported cloudsearch instance_type %q", resource.InstanceType)
		}
		hourly = price

	// athena_capacity_reservation: real per-DPU-hour rate x real declared
	// target_dpus (resource.Count, same Count-reuse pattern as Redshift's
	// number_of_nodes — multiplied automatically by the generic
	// resourceCount at the bottom of this function, not here).
	case "athena_capacity_reservation":
		hourly = p.resourceHourly["athena_capacity_reservation"]

	// finspace_kx_cluster reuses InstanceType/Count to carry
	// capacity_configuration.node_type/.node_count — same reuse pattern as
	// Redshift's node_type/number_of_nodes.
	case "finspace_kx_cluster":
		if resource.InstanceType == "" {
			return 0, missingField("finspace_kx_cluster", resource.Name, "node_type")
		}
		price, ok := p.finSpaceKxNodeHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported finspace kx cluster node_type %q", resource.InstanceType)
		}
		hourly = price

	// lightsail_container_service reuses InstanceType/Count to carry
	// power/scale — same reuse pattern as Redshift's node_type/
	// number_of_nodes.
	case "lightsail_container_service":
		if resource.InstanceType == "" {
			return 0, missingField("lightsail_container_service", resource.Name, "power")
		}
		price, ok := p.lightsailContainerServicePowerHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported lightsail container service power %q", resource.InstanceType)
		}
		hourly = price

	case "appstream_image_builder":
		if resource.InstanceType == "" {
			return 0, missingField("appstream_image_builder", resource.Name, "instance_type")
		}
		price, ok := p.appStreamImageBuilderInstanceHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported appstream image builder instance_type %q", resource.InstanceType)
		}
		hourly = price

	// api_gateway_stage_cache reuses InstanceType to carry the real
	// declared cache_cluster_size string ("1.6", "118", ...) — an empty
	// InstanceType means cache_cluster_enabled is false/unset (the common
	// case), priced at exactly $0 rather than an error, since most stages
	// have no cache at all.
	case "api_gateway_stage_cache":
		if resource.InstanceType == "" {
			hourly = 0
			break
		}
		price, ok := p.apiGatewayStageCacheHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported api gateway stage cache_cluster_size %q", resource.InstanceType)
		}
		hourly = price

	case "direct_connect_connection":
		if resource.InstanceType == "" {
			return 0, missingField("direct_connect_connection", resource.Name, "bandwidth")
		}
		bandwidth := directConnectBandwidthKey(resource.InstanceType)
		// A facility that charges differently from the rest of its region
		// has its own "<location>:<bandwidth>" key (see the generator's
		// directConnectPortHourlyPrices).
		location := strings.ToLower(strings.TrimSpace(resource.DirectConnectLocation))
		price, ok := p.directConnectPortHourly[location+":"+bandwidth]
		if location == "" || !ok {
			price, ok = p.directConnectPortHourly[bandwidth]
		}
		if !ok {
			return 0, unpricedf("unsupported direct connect bandwidth %q", resource.InstanceType)
		}
		hourly = price

	// mwaa_environment's hourly cost is the tier's environment fee (which
	// AWS says covers the base infrastructure: 1 worker + 2 schedulers + 2
	// web servers) plus a per-hour charge for each worker/scheduler/web
	// server ABOVE those baselines — confirmed against AWS's MWAA pricing
	// examples ("N additional instances (M less K included with
	// environment)"). Summing all four component rates unconditionally, as
	// this did before, overcharged every environment by 30-60% (a large
	// environment: $1.54/hr vs the real $0.99/hr baseline). The parser
	// reads min_workers / schedulers / min_webservers; 0/unset means the
	// AWS defaults (1 / 2 / 2), i.e. no extra component charge.
	case "mwaa_environment":
		if resource.InstanceType == "" {
			return 0, missingField("mwaa_environment", resource.Name, "environment_class")
		}
		tier := mwaaTierName(resource.InstanceType)
		envFee, ok := p.mwaaComponentHourly[tier+"_environment"]
		if !ok {
			return 0, unpricedf("unsupported mwaa environment_class %q", resource.InstanceType)
		}
		hourly = envFee
		for _, extra := range []struct {
			component string
			over      int
			included  int
		}{
			{"worker", resource.MWAAMinWorkers, 1},
			{"scheduler", resource.MWAASchedulers, 2},
			{"webserver", resource.MWAAMinWebservers, 2},
		} {
			if extra.over > extra.included {
				hourly += float64(extra.over-extra.included) * p.mwaaComponentHourly[tier+"_"+extra.component]
			}
		}

	case "timestream_influxdb_instance":
		if resource.InstanceType == "" {
			return 0, missingField("timestream_influxdb_instance", resource.Name, "db_instance_type")
		}
		rates := p.timestreamInfluxDBInstanceHourly
		if resource.MultiAZ {
			rates = p.timestreamInfluxDBInstanceMultiAZHourly
		}
		price, ok := rates[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported timestream influxdb instance type %q", resource.InstanceType)
		}
		hourly = price

		// allocated_storage (GiB, carried on SizeGB) bills per GB-month at a
		// rate that depends on db_storage_type (the IOPS tier, carried on
		// VolumeType — default "InfluxIOIncludedT1") and, again, on
		// deployment_type (Multi-AZ doubles it). Added only once the catalog
		// carries the storage map; a pre-this-field catalog adds nothing.
		if resource.SizeGB > 0 && len(p.timestreamInfluxDBStorageGBMonthly) > 0 {
			tier := "t1"
			switch strings.ToLower(strings.TrimSpace(resource.VolumeType)) {
			case "influxioincludedt2":
				tier = "t2"
			case "influxioincludedt3":
				tier = "t3"
			}
			az := "single-az"
			if resource.MultiAZ {
				az = "multi-az"
			}
			if rate, ok := p.timestreamInfluxDBStorageGBMonthly[tier+"|"+az]; ok {
				hourly += monthlyToHourly(rate * float64(resource.SizeGB))
			}
		}

	// kendra_index reuses InstanceType to carry edition ("developer" or
	// "enterprise", normalized at parse time from Terraform/CloudFormation/
	// Pulumi's DEVELOPER_EDITION/ENTERPRISE_EDITION values) — same "resource
	// field of convenience" pattern as dax_cluster's node_type.
	case "kendra_index":
		if resource.InstanceType == "" {
			return 0, missingField("kendra_index", resource.Name, "edition")
		}
		price, ok := p.kendraIndexEditionHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported kendra index edition %q", resource.InstanceType)
		}
		hourly = price

		// capacity_units — extra query / storage capacity units on an
		// Enterprise index, each its own real hourly SKU, additive on top of
		// the base edition rate. Added only once the catalog carries the
		// per-unit rates; a pre-this-field catalog adds nothing.
		if resource.KendraQueryCapacityUnits > 0 {
			if rate, ok := p.kendraCapacityUnitHourly["query"]; ok {
				hourly += float64(resource.KendraQueryCapacityUnits) * rate
			}
		}
		if resource.KendraStorageCapacityUnits > 0 {
			if rate, ok := p.kendraCapacityUnitHourly["storage"]; ok {
				hourly += float64(resource.KendraStorageCapacityUnits) * rate
			}
		}

	// emr_cluster sums a master group (resource.EMRMasterInstanceCount
	// nodes — 1 by default, or 3 for a real multi-master HA setup) and a
	// core fleet (resource.EMRCoreInstanceCount nodes of resource.
	// EMRCoreInstanceType), each node's cost being its plain EC2Hourly rate
	// plus EMR's own per-instance-hour markup fee — task instance groups
	// aren't modeled (see model.Resource.EMRCoreInstanceType's doc comment).
	case "emr_cluster":
		if resource.InstanceType == "" {
			return 0, i18n.Errorf("emr_cluster resource %q missing master_instance_group instance_type (or uses unsupported instance fleets)", resource.Name)
		}
		masterType := strings.ToLower(resource.InstanceType)
		masterEC2, ok := p.ec2HourlyUSD[masterType]
		if !ok {
			return 0, unpricedf("unsupported emr master instance type %q", resource.InstanceType)
		}
		masterEMR, ok := p.emrInstanceTypeHourly[masterType]
		if !ok {
			return 0, unpricedf("unsupported emr master instance type %q", resource.InstanceType)
		}
		masterCount := resource.EMRMasterInstanceCount
		if masterCount <= 0 {
			masterCount = 1
		}
		hourly = float64(masterCount) * (masterEC2 + masterEMR)

		if resource.EMRCoreInstanceType != "" {
			coreType := strings.ToLower(resource.EMRCoreInstanceType)
			coreEC2, ok := p.ec2HourlyUSD[coreType]
			if !ok {
				return 0, unpricedf("unsupported emr core instance type %q", resource.EMRCoreInstanceType)
			}
			coreEMR, ok := p.emrInstanceTypeHourly[coreType]
			if !ok {
				return 0, unpricedf("unsupported emr core instance type %q", resource.EMRCoreInstanceType)
			}
			coreCount := resource.EMRCoreInstanceCount
			if coreCount <= 0 {
				coreCount = 1
			}
			hourly += float64(coreCount) * (coreEC2 + coreEMR)
		}

	// emr_task_instance_group (aws_emr_instance_group) reuses InstanceType/
	// Count to carry instance_type/instance_count — same per-instance-type
	// EC2 + EMR markup math as emr_cluster's core-node branch above, priced
	// for exactly one instance here (the generic
	// `hourly *= float64(resourceCount(resource))` at the bottom of this
	// function applies the real declared Count once, uniformly — computing
	// it again here would double-count, the same lesson aws_glue_job's
	// number_of_workers already established). Not nested under its owning
	// aws_emr_cluster: cluster_id is an ID-based reference (only known
	// after apply for a cluster declared in the same plan), unlike the
	// string-based cluster_identifier pattern RDS/Neptune/DocDB clusters
	// use — same "stays a top-level sibling rather than guessing a parent"
	// posture as an unresolved aws_autoscaling_group.
	case "emr_task_instance_group":
		if resource.InstanceType == "" {
			return 0, missingField("emr_task_instance_group", resource.Name, "instance_type")
		}
		taskType := strings.ToLower(resource.InstanceType)
		taskEC2, ok := p.ec2HourlyUSD[taskType]
		if !ok {
			return 0, unpricedf("unsupported emr task instance type %q", resource.InstanceType)
		}
		taskEMR, ok := p.emrInstanceTypeHourly[taskType]
		if !ok {
			return 0, unpricedf("unsupported emr task instance type %q", resource.InstanceType)
		}
		hourly = taskEC2 + taskEMR

	// dms_replication_instance reuses InstanceType to carry
	// replication_instance_class (e.g. "dms.t3.medium") — same reasoning as
	// aws_dax_cluster's node_type. Multi-AZ is a real, separate SKU here
	// (confirmed against the real bulk offer file: exactly 2x the Single-AZ
	// rate for every checked instance type in us-east-1) rather than a flat
	// multiplier — see dmsInstanceMultiAZHourly's doc comment.
	case "dms_replication_instance":
		if resource.InstanceType == "" {
			return 0, missingField("dms_replication_instance", resource.Name, "replication_instance_class")
		}
		rates := p.dmsInstanceHourly
		if resource.MultiAZ {
			rates = p.dmsInstanceMultiAZHourly
		}
		price, ok := rates[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported dms replication_instance_class %q", resource.InstanceType)
		}
		hourly = price

	// dms_replication_config is DMS Serverless (aws_dms_replication_config)
	// — billed per-DCU-hour instead of a fixed instance class, unlike
	// dms_replication_instance above. Reuses MinCapacity/MultiAZ to carry
	// compute_config.min_capacity_units/multi_az (see MinCapacity's doc
	// comment). Multi-AZ is a real, separate SKU here too (confirmed
	// against the real bulk offer file: exactly 2x the Single-AZ per-DCU
	// rate for every capacity tier checked), same "real separate rate, not
	// a flat multiplier" posture as dms_replication_instance's Multi-AZ
	// handling. With no min_capacity_units declared (or unresolvable via
	// CFN/Pulumi, which can express it directly on this same resource, no
	// cross-reference needed), falls back to an assumed 1 DCU floor — AWS's
	// own real default when the value is left unset, not just an
	// estimation assumption.
	case "dms_replication_config":
		rate := p.dmsServerlessDCUHourly
		if resource.MultiAZ {
			rate = p.dmsServerlessDCUMultiAZHourly
		}
		if rate <= 0 {
			return 0, unpricedf("no DMS Serverless DCU price available")
		}
		dcu := resource.MinCapacity
		if dcu <= 0 {
			const assumedDMSServerlessDCU = 1.0
			dcu = assumedDMSServerlessDCU
		}
		hourly = dcu * rate

	// synthetics_canary (aws_synthetics_canary) is CloudWatch Synthetics'
	// real flat per-run rate (resourceHourly["synthetics_canary_per_run"] —
	// see pkg/pricing/service_synthetics.go's syntheticsCanaryPerRun doc
	// comment for the confirmed SKUs/rates) multiplied by a real runs/month
	// figure derived from the resource's own declared schedule.expression.
	// See canaryRunsPerMonth's doc comment for exactly which expression
	// forms are supported, and why "cron(...)" (and anything unrecognized)
	// is deliberately left unpriced rather than guessed at. Previously this
	// resource type had no HourlyRate case at all, so it fell through to
	// the default branch's bare, silent $0 — not merely an unpriced gap.
	case "synthetics_canary":
		perRun := p.resourceHourly["synthetics_canary_per_run"]
		if perRun <= 0 {
			return 0, unpricedf("no CloudWatch Synthetics canary run price available")
		}
		runsPerMonth, err := canaryRunsPerMonth(resource.SyntheticsCanaryScheduleExpression)
		if err != nil {
			return 0, err
		}
		hourly = monthlyToHourly(runsPerMonth * perRun)

	// emrserverless_application (aws_emrserverless_application) itself has
	// no real per-application SKU of its own -- every real dollar it can
	// incur from static config comes from its initial_capacity worker
	// groups, each modeled as a synthetic
	// "emrserverless_application_worker_group" Children entry (see
	// convertTerraformResource's "aws_emrserverless_application" case and
	// model.Resource.EMRServerlessWorkerVCPU's doc comment for why),
	// summed in automatically by pkg/cost.calculator's recursive Breakdown,
	// same "parent-plus-priced-children" pattern medialive_channel/
	// medialive_channel_output already use. A parent with no
	// initial_capacity entries at all (fully on-demand, MaximumCapacity-only
	// usage) genuinely costs $0 in guaranteed continuous spend -- not an
	// error -- so this case returns 0 directly rather than unpriced.
	case "emrserverless_application":
		hourly = 0

	// emrserverless_application_worker_group is the synthetic child above:
	// worker_count * (cpu_vcpus*vcpu_rate + memory_gb*memory_rate +
	// disk_gb*storage_rate), selecting the ARM or x86 rate table by the
	// real declared architecture (empty/anything other than "arm64"/"ARM64"
	// defaults to x86_64, matching every one of the three real IaC
	// schemas' own real default -- see model.Resource.EMRServerlessArchitecture's
	// doc comment). Storage has no separate ARM rate at all (confirmed:
	// only one real StorageGBHours SKU exists in the bulk offer file, no
	// ARM/x86 variant), so emrserverless_storage_gb is shared by both
	// branches. worker_count defaults to 0 (Count's zero value) only when
	// genuinely absent from a raw partial scan -- Terraform/CloudFormation/
	// Pulumi all require it, so a real declared entry always has one.
	case "emrserverless_application_worker_group":
		vcpuRate := p.resourceHourly["emrserverless_vcpu"]
		memoryRate := p.resourceHourly["emrserverless_memory_gb"]
		if strings.EqualFold(strings.TrimSpace(resource.EMRServerlessArchitecture), "arm64") {
			if armVCPU := p.resourceHourly["emrserverless_arm_vcpu"]; armVCPU > 0 {
				vcpuRate = armVCPU
			}
			if armMemory := p.resourceHourly["emrserverless_arm_memory_gb"]; armMemory > 0 {
				memoryRate = armMemory
			}
		}
		storageRate := p.resourceHourly["emrserverless_storage_gb"]
		if vcpuRate <= 0 || memoryRate <= 0 {
			return 0, unpricedf("no EMR Serverless worker capacity price available")
		}
		// AWS includes the first 20 GB of (standard) ephemeral storage per
		// worker for free — "you pay only for any additional storage
		// configured per worker" — so only the excess bills. (Shuffle-
		// optimized storage bills from GB 0, but no IaC schema exposes the
		// storage type ahead of time; standard is AWS's default.)
		const freeEMRServerlessDiskGB = 20.0
		billableDiskGB := resource.EMRServerlessWorkerDiskGB - freeEMRServerlessDiskGB
		if billableDiskGB < 0 {
			billableDiskGB = 0
		}
		// Only the per-worker rate here -- resource.Count (worker_count) is
		// applied once, generically, by this function's trailing
		// "hourly *= float64(resourceCount(resource))" (same mechanism
		// "ec2_capacity_reservation"'s case above relies on for its own
		// InstanceType/Count reuse). Multiplying by Count here too would
		// double-count it.
		hourly = resource.EMRServerlessWorkerVCPU*vcpuRate + resource.EMRServerlessWorkerMemoryGB*memoryRate + billableDiskGB*storageRate

	// ec2_capacity_reservation reuses InstanceType/Count to carry
	// instance_type/instance_count — AWS bills an On-Demand Capacity
	// Reservation at exactly the same rate as a normal running On-Demand
	// instance of that type (whether or not it's actually running one), so
	// this reuses ec2HourlyUSD directly rather than needing its own fetcher.
	case "ec2_capacity_reservation":
		if resource.InstanceType == "" {
			return 0, missingField("ec2_capacity_reservation", resource.Name, "instance_type")
		}
		// tenancy="dedicated" is the same real, separate SKU the "ec2" case
		// above uses (ec2DedicatedHourlyUSD, usagetype "DedicatedUsage:<type>")
		// — a Capacity Reservation's schema only accepts "default"/"dedicated"
		// (no "host"), so no $0 host-tenancy skip is needed here.
		rates := p.ec2HourlyUSD
		if strings.ToLower(strings.TrimSpace(resource.Tenancy)) == "dedicated" {
			rates = p.ec2DedicatedHourlyUSD
		}
		price, ok := rates[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported ec2 instance type %q", resource.InstanceType)
		}
		hourly = price

		// A Capacity Reservation's real instance_platform (Linux/UNIX,
		// Windows, RHEL, ...) is billed at the same OS-specific rate as a
		// normal running instance of that type -- ec2HourlyUSD above is the
		// Linux baseline, same as the "ec2" case's, so the same OS
		// adjustment must apply here too, or a Windows/RHEL/SUSE
		// reservation is silently priced as if it were Linux.
		os := strings.TrimSpace(strings.ToLower(resource.OS))
		adjusted, err := p.osAdjustedHourly(hourly, os, resource.InstanceType,
			strings.ToLower(strings.TrimSpace(resource.Tenancy)) == "dedicated")
		if err != nil {
			return 0, err
		}
		hourly = adjusted

	// appstream_fleet reuses InstanceType/Count to carry instance_type/
	// compute_capacity.desired_instances — same reasoning as
	// dms_replication_instance above.
	case "appstream_fleet":
		if resource.InstanceType == "" {
			return 0, missingField("appstream_fleet", resource.Name, "instance_type")
		}
		price, ok := p.appStreamFleetInstanceHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported appstream instance type %q", resource.InstanceType)
		}
		hourly = price

	// ec2_dedicated_host reuses InstanceType to carry instance_family (a
	// whole host is billed by family, not individual instance size).
	case "ec2_dedicated_host":
		if resource.InstanceType == "" {
			return 0, missingField("ec2_dedicated_host", resource.Name, "instance_family")
		}
		price, ok := p.ec2DedicatedHostFamilyHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported ec2 dedicated host instance family %q", resource.InstanceType)
		}
		hourly = price

	// neptune_analytics_graph's provisioned_memory (NCU) is a real,
	// already-declared attribute — reused as resource.Count, same "no
	// assumed floor needed" pattern as OSIS above.
	//
	// Each replica (replica_count, AWS default 1) is billed "equivalent to
	// the m-NCUs selected for the graph" (CreateGraph API reference), so a
	// graph costs (1 + replicas) times its size's price. The price is the
	// one AWS publishes for that exact size; the trailing `hourly *=
	// resourceCount` multiplies by the NCU, so it's divided back here.
	case "neptune_analytics_graph":
		replicas := 1
		if resource.NeptuneGraphReplicas != nil {
			replicas = *resource.NeptuneGraphReplicas
		}
		ncu := resourceCount(resource)
		if len(p.neptuneAnalyticsGraphHourly) > 0 {
			price, ok := p.neptuneAnalyticsGraphHourly[strconv.Itoa(ncu)]
			if !ok {
				return 0, unpricedf("Neptune Analytics has no %d m-NCU graph size in this region", ncu)
			}
			hourly = price / float64(ncu) * float64(1+replicas)
			break
		}
		if p.neptuneAnalyticsGraphNCUHourly <= 0 {
			return 0, unpricedf("no Neptune Analytics NCU price available")
		}
		hourly = p.neptuneAnalyticsGraphNCUHourly * float64(1+replicas)

	// redshiftserverless_workgroup: base_capacity (RPU) is the capacity
	// level a query runs at, NOT a billing floor. Redshift Serverless
	// meters RPU-seconds only while queries actually execute (60s minimum
	// per query) and accrues exactly $0 when idle — unlike Aurora
	// Serverless v2's min_capacity, which really is billed continuously.
	// Pricing base_capacity × $0.375/RPU-hr × 730 assumes the workgroup is
	// saturated 24/7, which overstates every real workload (a default
	// 128-RPU workgroup would show ~$35k/mo). Same posture as Spot EC2
	// (round 36) and batch_compute_environment's SPOT type: an honest gap
	// beats a confidently-wrong number. The redshiftServerlessRPUHourly
	// catalog rate is kept for a future --with-usage RPU-hours path.
	case "redshiftserverless_workgroup":
		return 0, unpricedf("redshiftserverless_workgroup %q is usage-metered — Redshift Serverless bills RPU-seconds only while queries run (idle = $0), so base_capacity is not a billing floor; left unpriced rather than billed as if saturated 24/7 (run --with-usage for a real RPU figure)", resource.Name)

	// k8s_workload is a Deployment/StatefulSet parsed from an
	// already-rendered Kubernetes manifest (pkg/parser/kubernetes.go),
	// priced against Fargate at the resource's real declared
	// PodVCPU/PodMemoryGB (summed across every container in the pod spec)
	// — snapped up to the smallest real Fargate vCPU/memory combination
	// that covers both (see fargate_sizes.go), never scaled linearly
	// against an arbitrary declared value Fargate would never actually
	// bill exactly as stated.
	case "k8s_workload":
		if p.fargateVCPUHourly <= 0 || p.fargateGBHourly <= 0 {
			return 0, unpricedf("no Fargate vCPU/GB price available")
		}
		vcpu, memGB, ok := snapToValidFargateSize(resource.PodVCPU, resource.PodMemoryGB)
		if !ok {
			return 0, unpricedf("declared pod request (%.2f vCPU, %.2fGB memory) exceeds every real Fargate task size", resource.PodVCPU, resource.PodMemoryGB)
		}
		hourly = vcpu*p.fargateVCPUHourly + memGB*p.fargateGBHourly

	// ecs_task_definition/ecs_service reuse PodVCPU/PodMemoryGB (same
	// fields k8s_workload uses) when the parser could resolve a real,
	// Fargate-compatible declared cpu/memory (see pkg/parser's
	// aws_ecs_task_definition/aws_ecs_service cases) -- same Fargate
	// vCPU/GB rate and size-snapping as k8s_workload above. Falls back to
	// the flat, pre-combined 0.25vCPU/0.5GB resourceHourly rate (via the
	// generic default case below) when the real cpu/memory couldn't be
	// resolved (an unresolvable task_definition cross-reference) -- never a
	// regression from before this case existed, only an improvement when
	// the real value is known.
	//
	// An explicit launch_type "EC2"/"EXTERNAL" (ECSEC2LaunchType) is
	// different: ECS on an EC2/external capacity pool has NO per-task
	// charge at all — the cost is entirely in the EC2 instances, which
	// this tool prices separately as an ASG / aws_instance fleet — so the
	// service line is a real $0, not the flat Fargate-derived baseline
	// (which, x a large desired_count, was pure phantom cost).
	// resourceCount's generic `hourly *= float64(resourceCount(resource))`
	// at the bottom of this function applies resource.Count (ecs_service's
	// real declared desired_count) on top, same mechanism ASG/EKS node
	// group counts already use.
	//
	// SizeGB (only ever populated alongside PodVCPU/PodMemoryGB -- see
	// pkg/parser's taskDefinitionFargateSize) carries the task's real
	// declared ephemeral_storage.size_in_gib. AWS's real Fargate-EphemeralStorage
	// SKU only meters usage above the always-free 20GB baseline (confirmed
	// against the real AmazonECS bulk offer file -- see
	// pkg/pricing.fargateEphemeralStorageGBHourly's doc comment), so only
	// the excess is billed here.
	case "ecs_service", "ecs_task_definition":
		if resource.ECSEC2LaunchType {
			hourly = 0
			break
		}
		if resource.PodVCPU > 0 || resource.PodMemoryGB > 0 {
			// The task's real declared runtime_platform.cpu_architecture/
			// operating_system_family (model.Resource.ECSCPUArchitecture/
			// ECSOperatingSystemFamily) selects a genuinely separate real
			// rate pair -- see pkg/pricing.fargateARMVCPUHourly/
			// fargateWindowsVCPUHourly's doc comments for why ARM is ~20%
			// cheaper and Windows ~15% pricier than the Linux/x86 default,
			// not a multiplier applied to it. AWS doesn't offer an ARM64+
			// Windows Fargate combination (Windows containers require
			// x86_64) -- no such SKU exists, so that combination is left
			// unpriced rather than guessed.
			isARM := strings.EqualFold(strings.TrimSpace(resource.ECSCPUArchitecture), "ARM64")
			isWindows := strings.HasPrefix(strings.ToUpper(strings.TrimSpace(resource.ECSOperatingSystemFamily)), "WINDOWS")
			var vcpuRate, gbRate float64
			switch {
			case isARM && isWindows:
				return 0, unpricedf("ecs task %q: declared ARM64 + Windows runtime_platform is not a supported Fargate combination", resource.Name)
			case isARM:
				vcpuRate, gbRate = p.fargateARMVCPUHourly, p.fargateARMGBHourly
			case isWindows:
				vcpuRate, gbRate = p.fargateWindowsVCPUHourly, p.fargateWindowsGBHourly
			default:
				vcpuRate, gbRate = p.fargateVCPUHourly, p.fargateGBHourly
			}
			if vcpuRate <= 0 || gbRate <= 0 {
				return 0, unpricedf("no Fargate vCPU/GB price available")
			}
			vcpu, memGB, ok := snapToValidFargateSize(resource.PodVCPU, resource.PodMemoryGB)
			if !ok {
				return 0, unpricedf("declared task cpu/memory (%.2f vCPU, %.2fGB memory) exceeds every real Fargate task size", resource.PodVCPU, resource.PodMemoryGB)
			}
			hourly = vcpu*vcpuRate + memGB*gbRate
			// Windows Fargate bills a third, separate real per-vCPU OS
			// license fee on top of the vCPU/GB compute rates above (see
			// pkg/pricing.fargateWindowsOSHourly's doc comment) -- a real
			// billable dimension, not folded into fargateWindowsVCPUHourly.
			if isWindows && p.fargateWindowsOSHourly > 0 {
				hourly += vcpu * p.fargateWindowsOSHourly
			}
			const freeEphemeralStorageGB = 20.0
			if billableGB := float64(resource.SizeGB) - freeEphemeralStorageGB; billableGB > 0 && p.fargateEphemeralStorageGBHourly > 0 {
				hourly += billableGB * p.fargateEphemeralStorageGBHourly
			}
		} else {
			hourly = p.resourceHourly[strings.ToLower(resource.Type)]
		}

	// qbusiness_index reuses InstanceType to carry edition
	// ("starter"/"enterprise", normalized from Terraform's STARTER/
	// ENTERPRISE) — the rate is per index capacity unit, so it's multiplied
	// by capacity_configuration.units via resource.Count (a real declared
	// attribute, no assumed floor needed, same pattern as Redshift
	// Serverless above).
	case "qbusiness_index":
		if resource.InstanceType == "" {
			return 0, missingField("qbusiness_index", resource.Name, "edition")
		}
		price, ok := p.qBusinessIndexEditionHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported qbusiness index edition %q", resource.InstanceType)
		}
		hourly = price

	// bedrock_provisioned_throughput reuses InstanceType to carry
	// "<model>_<commitment tier>" (composed at parse time from model_arn's
	// foundation model ID plus commitment_duration — see pkg/parser's
	// aws_bedrock_provisioned_model_throughput doc comment for the model-ID
	// lookup table and which models/regions actually have a published
	// rate). model_units is a
	// real, already-declared attribute, reused as resource.Count — no
	// assumed floor needed, same pattern as Redshift Serverless/OSIS above.
	// A model_arn this tool couldn't resolve (an unmapped model, or a
	// custom/fine-tuned/imported model ARN) is dispatched as
	// bedrock_provisioned_throughput_unresolved instead, which falls
	// through to the default case below and prices at $0 — same posture as
	// autoscaling_group_unresolved.
	case "bedrock_provisioned_throughput":
		if resource.InstanceType == "" {
			return 0, unpricedf("bedrock_provisioned_throughput resource %q: model/commitment could not be resolved", resource.Name)
		}
		price, ok := p.bedrockProvisionedThroughputModelHourly[resource.InstanceType]
		if !ok {
			return 0, unpricedf("unsupported Bedrock model/commitment combination %q", resource.InstanceType)
		}
		hourly = price

	// lambda_provisioned_concurrency_config: its executions are
	// resource.Count, and its memory and architecture come from the function
	// it refers to (pkg/parser.lambdaFunctionSpec). A function that isn't in
	// the configuration is priced with AWS's default memory, and
	// assumedSizeInfo says so.
	case "lambda_provisioned_concurrency_config":
		rate := p.lambdaProvisionedConcurrencyGBSecondHourly
		if strings.EqualFold(strings.TrimSpace(resource.LambdaArchitecture), "arm64") && p.lambdaProvisionedConcurrencyARMGBSecondHourly > 0 {
			rate = p.lambdaProvisionedConcurrencyARMGBSecondHourly
		}
		if rate <= 0 {
			return 0, unpricedf("no Lambda provisioned concurrency price available")
		}
		memoryMB := float64(assumedProvisionedConcurrencyMB)
		if resource.LambdaMemoryMB > 0 {
			memoryMB = float64(resource.LambdaMemoryMB)
		}
		const secondsPerHour = 3600.0
		hourly = memoryMB / 1024 * secondsPerHour * rate

	// glue_job: AWS Glue ETL bills per DPU-second, 1-minute minimum, ONLY
	// while a job run is actually executing — a defined Glue job has zero
	// always-on cost. Pricing worker_type's DPU size x number_of_workers x
	// the DPU-hour rate as continuous 730-hour consumption overcharged by
	// 10-25x (a 10-worker G.2X job showed $6,424/mo billed vs ~$264/mo for
	// a job that runs ~1h/day). Same posture as Spot EC2 (round 36) and
	// redshiftserverless_workgroup (round 40): an honest gap beats a
	// confidently-wrong 24/7 number. Returning unpriced here (rather than
	// the old plain fmt.Errorf on a missing worker_type) also stops a
	// pythonshell Glue job — which declares max_capacity, not
	// worker_type/number_of_workers — from hard-aborting the whole
	// estimate. The catalog still carries Glue's DPU-hour rates
	// (RegionalPrices.GlueStandardDPUHourly/GlueMemoryOptimizedDPUHourly)
	// for a future --with-usage DPU-hours path.
	case "glue_job":
		return 0, unpricedf("glue_job %q is usage-metered — AWS Glue bills DPU-seconds only while a job run executes (idle = $0), not a fixed hourly capacity", resource.Name)

	// dax_cluster's real node_type is always "dax."-prefixed (e.g.
	// "dax.r4.large"), but the bulk file's "instanceType" attribute this
	// catalog's daxNodeHourly map is keyed by has no such prefix ("r4.large")
	// — same mismatch as mq_broker's "mq." prefix bug above. Without
	// stripping it, the un-prefixed map key never matched the un-stripped
	// lookup key, so every real dax_cluster was silently unpriced outright.
	case "dax_cluster":
		if resource.InstanceType == "" {
			return 0, missingField("dax_cluster", resource.Name, "node_type")
		}
		nodeType := strings.TrimPrefix(strings.ToLower(resource.InstanceType), "dax.")
		price, ok := p.daxNodeHourly[nodeType]
		if !ok {
			return 0, unpricedf("unsupported dax node type %q", resource.InstanceType)
		}
		hourly = price

	// directory_service is priced per real declared type/size/edition
	// (model.DirectoryServiceKey) — previously every declared directory was
	// priced at one flat "Microsoft AD"/"Standard" benchmark rate
	// regardless of its real declared type, which didn't even match
	// Terraform's own real schema default (see
	// model.Resource.DirectoryServiceType's doc comment). An empty
	// type/size/edition is defaulted here to Terraform's own real documented
	// defaults (type "SimpleAD", size "Large", edition "Enterprise") rather
	// than erroring — defensive against a raw state file or partial scan
	// where a schema default wasn't computed into Values, same posture as
	// rdsBaseRateEngineCombos' empty-license-suffix entries.
	case "directory_service":
		dsType := resource.DirectoryServiceType
		if dsType == "" {
			dsType = "SimpleAD"
		}
		size := resource.DirectoryServiceSize
		edition := resource.DirectoryServiceEdition
		if strings.EqualFold(dsType, "MicrosoftAD") {
			if edition == "" {
				edition = "Enterprise"
			}
		} else if size == "" {
			size = "Large"
		}
		price, ok := p.directoryServiceHourly[model.DirectoryServiceKey(dsType, size, edition)]
		if !ok {
			return 0, unpricedf("unsupported directory_service type/size/edition %q/%q/%q", dsType, size, edition)
		}
		hourly = price

	// quicksight_user is priced per real declared user_role/userRole — see
	// model.Resource.QuickSightUserRole's doc comment for why only READER/
	// READER_PRO/AUTHOR_PRO have a real static monthly SKU to look up here;
	// every other real enum value (AUTHOR, ADMIN, ADMIN_PRO,
	// RESTRICTED_AUTHOR, RESTRICTED_READER) genuinely has no flat AWS rate
	// published, so this errors rather than guessing one.
	case "quicksight_user":
		role := strings.ToLower(strings.TrimSpace(resource.QuickSightUserRole))
		price, ok := p.quickSightUserMonthly[role]
		if !ok {
			return 0, unpricedf("QuickSight user_role %q has no real flat monthly rate published by AWS", resource.QuickSightUserRole)
		}
		hourly = monthlyToHourly(price)

	// memorydb_cluster reuses InstanceType to carry "<node_type>_<engine>"
	// (composed at parse time, since engine genuinely changes the price —
	// see pkg/pricing.memoryDBNodeEngineHourlyPrices's doc comment).
	case "memorydb_cluster":
		if resource.InstanceType == "" {
			return 0, missingField("memorydb_cluster", resource.Name, "node_type")
		}
		price, ok := p.memoryDBNodeEngineHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported memorydb node_type/engine combination %q", resource.InstanceType)
		}
		hourly = price

	// m2_environment reuses InstanceType to carry "<instance_type>_<engine_type>"
	// (composed at parse time, since engine_type genuinely changes the price
	// — see pkg/pricing.m2InstanceEngineHourlyPrices' doc comment). Count
	// (high_availability_config.desired_capacity) is deliberately NOT
	// multiplied in-case — the generic resourceCount multiplication below
	// handles it, same as msk_cluster's number_of_broker_nodes. The API's
	// type names carry an "M2." prefix ("M2.m5.large") the price list's
	// don't.
	case "m2_environment":
		if resource.InstanceType == "" {
			return 0, i18n.Errorf("m2_environment resource %q missing instance_type/engine_type", resource.Name)
		}
		price, ok := p.m2InstanceEngineHourly[strings.TrimPrefix(strings.ToLower(resource.InstanceType), "m2.")]
		if !ok {
			return 0, unpricedf("unsupported AWS M2 instance_type/engine_type combination %q", resource.InstanceType)
		}
		hourly = price

	// managedblockchain_node reuses InstanceType to carry node_configuration's
	// instance_type — same reasoning as aws_dax_cluster's node_type.
	case "managedblockchain_node":
		if resource.InstanceType == "" {
			return 0, missingField("managedblockchain_node", resource.Name, "instance_type")
		}
		price, ok := p.managedBlockchainNodeHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported managed blockchain instance type %q", resource.InstanceType)
		}
		hourly = price

	// gamelift_fleet reuses InstanceType to carry ec2_instance_type — GameLift
	// bills this under its own service code, not a markup on top of
	// EC2Hourly the way emr_cluster's is.
	case "gamelift_fleet":
		if resource.InstanceType == "" {
			return 0, missingField("gamelift_fleet", resource.Name, "ec2_instance_type")
		}
		price, ok := p.gameLiftInstanceHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported gamelift instance type %q", resource.InstanceType)
		}
		hourly = price

	// rds_proxy bills $0.015/vCPU-hour of the summed vCPU of its target DB
	// instances, minimum 2 vCPU (confirmed against the AmazonRDS bulk file:
	// productFamily "RDSProxy", usagetype "RDS:ProxyUsage"). The parser
	// cross-references aws_db_proxy_target → aws_db_instance /
	// aws_rds_cluster_instance to resolve the target classes; when it can
	// (Terraform plans with the targets in the same plan) this prices a
	// proxy in front of a db.r5.4xlarge at ~$0.24/hr instead of the flat
	// 2-vCPU $0.03/hr. Falls back to the flat ResourceHourly["rds_proxy"]
	// assumed baseline when the targets weren't resolved (CloudFormation/
	// Pulumi, a cross-stack target) or the catalog predates the rate/table.
	case "rds_proxy":
		perVCPU := p.rdsProxyPerVCPUHourly
		if perVCPU <= 0 {
			// Pre-regen: the flat fallback is 2 vCPU x the real per-vCPU
			// rate, so halving it recovers that rate.
			perVCPU = p.resourceHourly["rds_proxy"] / 2.0
		}
		vcpuSum := 0.0
		for _, class := range resource.RDSProxyTargetInstanceClasses {
			vcpuSum += p.rdsInstanceVCPU[strings.ToLower(strings.TrimSpace(class))]
		}
		if vcpuSum < 2 {
			vcpuSum = 2 // AWS's per-proxy minimum
		}
		hourly = vcpuSum * perVCPU

	case "rds", "rds_cluster", "rds_cluster_instance":
		// A cross-region read replica that declared no allocated_storage of
		// its own: the source is in another region (definitionally outside
		// this plan), so its storage size and engine/edition couldn't be
		// resolved. The replica always provisions a full copy of the source's
		// storage, so $0 storage + a generic instance rate would be a silent
		// undercharge — left [Not available] instead. See
		// model.Resource.RDSCrossRegionReplicaUnpriced.
		if resource.RDSCrossRegionReplicaUnpriced {
			return 0, unpricedf("rds resource %q is a cross-region read replica — its storage size and engine are set by a source DB in another region, not in this configuration; left unpriced rather than billed at $0 storage + a generic instance rate. Declare allocated_storage/engine on the replica, or point CloudCostTree at the source region too", resource.Name)
		}
		// rds_cluster_instance has no flat resourceHourly entry of its own —
		// Aurora's real per-node cost always comes from InstanceType below
		// (instance_class is a required Terraform attribute for this
		// resource); resourceHourly["rds"]'s stand-in is only reached below
		// for an "rds" (aws_db_instance) somehow declared without one, same
		// "unpriced until we know more" posture as everything else missing a
		// required field.
		hourly = p.resourceHourly[strings.ToLower(resource.Type)]
		if resource.Type == "rds_cluster" {
			// aws_rds_cluster and aws_rds_cluster_instance are separate,
			// sibling resources in the tree (not parent/child), both priced
			// and summed independently by Calculator.Estimate. A provisioned
			// (non-Serverless-v1) Aurora cluster's real per-node cost lives
			// entirely on its rds_cluster_instance resource(s) below — the
			// cluster resource itself carries no separate AWS charge for
			// compute, same as Neptune/DocDB's own cluster resource. Without
			// this reset, resourceHourly["rds_cluster"]'s stand-in rate (the
			// smallest RDS instance class, used only as a same-order-of-
			// magnitude placeholder) was a real, confirmed bug: a phantom
			// charge added on top of the instance's own real price, double-
			// counting every provisioned Aurora deployment. Overwritten again
			// just below for Serverless v1, the one case where this resource
			// does carry its own real, separate ACU-based charge.
			hourly = 0
		}
		if resource.Type == "rds_cluster" && strings.ToLower(resource.EngineMode) == "serverless" {
			// Aurora Serverless v1: billed per-ACU like v2 below, but its
			// min/max capacity is declared directly on this same
			// aws_rds_cluster resource's scaling_configuration block (no
			// separate rds_cluster_instance/cross-reference needed — see
			// pkg/parser's aws_rds_cluster case). Without this branch a v1
			// cluster fell through to resourceHourly["rds_cluster"] above: a
			// flat stand-in equal to the smallest provisioned RDS instance
			// rate that has nothing to do with ACU billing — a real
			// mis-pricing bug (a confident wrong number), not just an
			// unpriced gap, found and fixed this session.
			if p.auroraServerlessV1ACUHourly <= 0 {
				return 0, unpricedf("no Aurora Serverless v1 ACU price available")
			}
			acu := resource.MinCapacity
			if acu <= 0 {
				// AWS's real v1 floor is 1 ACU (v2's is 0.5) — confirmed
				// against AWS's Aurora Serverless v1 documentation.
				const assumedServerlessV1ACU = 1.0
				acu = assumedServerlessV1ACU
			}
			hourly = acu * p.auroraServerlessV1ACUHourly
		} else if strings.ToLower(resource.InstanceType) == "db.serverless" {
			// Aurora Serverless v2 isn't a fixed instance class at all —
			// it's billed per-ACU, scaling within a min/max range declared
			// on the separate aws_rds_cluster resource (serverlessv2_
			// scaling_configuration), not this rds_cluster_instance. For
			// Terraform input, pkg/parser cross-references that resource
			// and sets resource.MinCapacity to the real min_capacity when
			// it can resolve the join (see clusterServerlessACUIndex);
			// otherwise (CloudFormation/Pulumi input, or an unresolvable
			// cross-reference) this falls back to the assumed 0.5 ACU
			// floor — the same "documented minimum, not a promise" posture
			// as Fargate/App Runner's assumed baseline configuration.
			if p.auroraServerlessV2ACUHourly <= 0 {
				return 0, unpricedf("no Aurora Serverless v2 ACU price available")
			}
			acu := resource.MinCapacity
			if acu <= 0 {
				const assumedServerlessV2ACU = 0.5
				acu = assumedServerlessV2ACU
			}
			// I/O-Optimized (owning cluster storage_type "aurora-iopt1",
			// cross-referenced onto this instance as ClusterStorageType) is
			// a genuinely separate ACU rate — an exact 1.333x over Standard
			// ($0.16 vs $0.12/ACU-hr in us-east-1). Falls back to the
			// Standard rate when that rate isn't in the catalog (pre-regen).
			acuRate := p.auroraServerlessV2ACUHourly
			if clusterStorageTypeIsIOOptimized(resource.ClusterStorageType) && p.auroraServerlessV2ACUHourlyIOOptimized > 0 {
				acuRate = p.auroraServerlessV2ACUHourlyIOOptimized
			}
			hourly = acu * acuRate
		} else if multiAZDBCluster {
			// AWS bills the whole 3-node Multi-AZ DB cluster at one bundled
			// "Multi-AZ (readable standbys)" rate (usagetype
			// Multi-AZClusterUsage:<class>) — NOT per-node and NOT the
			// Single-AZ instance rate times the rds MultiAZ multiplier (the
			// bundle runs ~2.8-3.0x Single-AZ depending on instance family,
			// not a clean 2x), so this is looked up directly and the multiplier
			// block after the switch skips it. Pre-regen (or a class the
			// catalog doesn't carry): fall back to 3x the Single-AZ instance
			// rate — the storage/IOPS dimensions below are provably exactly 3x
			// Single-AZ, and compute is within ~7% of 3x, so a 3x floor is a
			// reasonable documented approximation rather than a silent $0.
			if rate, ok := p.rdsMultiAZClusterInstanceHourly[strings.ToLower(resource.InstanceType)]; ok {
				hourly = rate
			} else if single, ok := p.rdsInstanceHourlyFor(resource); ok {
				hourly = 3 * single
			} else {
				return 0, unpricedf("unsupported rds Multi-AZ DB cluster instance class %q", resource.InstanceType)
			}
		} else if resource.InstanceType != "" {
			if p.auroraEngineAmbiguous(resource) {
				return 0, unpricedf("Aurora instance %q doesn't say whether it runs Aurora MySQL or Aurora PostgreSQL, and AWS prices %s differently for each; declare the engine (on the instance or its cluster)", resource.Name, resource.InstanceType)
			}
			price, ok := p.rdsInstanceHourlyFor(resource)
			if !ok {
				return 0, unpricedf("unsupported rds instance class %q", resource.InstanceType)
			}
			hourly = price
		}

		if resource.SizeGB > 0 {
			// RDS storage's real per-GB rate is priced after the MultiAZ
			// multiplier below (see that block's own comment on why —
			// same reasoning as the IOPS/Throughput surcharge just below
			// it), not here, so this only records the storage_type default;
			// the actual $ figure is added later.
			if strings.ToLower(resource.VolumeType) == "" {
				// RDS's real CreateDBInstance default StorageType is "gp2"
				// (or "io1" only when Iops is explicitly set) — see the
				// matching "ec2" case above for why "gp3" here silently
				// underpriced storage by ~20%.
				resource.VolumeType = "gp2"
			}
		}

		// AuroraStorageGB is a real, separate additive charge on top of the
		// compute pricing above (flat instance rate or Serverless ACU) —
		// unlike the SizeGB/VolumeType EBS-style block just above (which
		// only ever fires for "rds"/aws_db_instance: aws_rds_cluster never
		// sets SizeGB, since Aurora's real Terraform schema has no static
		// size attribute at all), --with-usage-only, gated to real Aurora
		// engines. A plain mysql/postgres "Multi-AZ DB cluster" (a
		// different aws_rds_cluster variant) bills storage under ordinary
		// EBS-style rates, not Aurora's SKU — applying Aurora's per-GB rate
		// there would be a confident wrong number, not an honest gap, so
		// this only fires when Engine is empty (Terraform's own real
		// default is "aurora") or actually prefixed "aurora".
		if resource.Type == "rds_cluster" && resource.AuroraStorageGB > 0 &&
			(resource.Engine == "" || strings.HasPrefix(strings.ToLower(resource.Engine), "aurora")) {
			rateKey := "rds_cluster_storage"
			if strings.EqualFold(resource.VolumeType, "aurora-iopt1") {
				rateKey = "rds_cluster_storage_iopt1"
			}
			if rate, ok := p.usageBasedPerUnitRates[rateKey]; ok && rate > 0 {
				hourly += monthlyToHourly(resource.AuroraStorageGB * rate)
			}
		}

	case "ebs":
		if resource.SizeGB <= 0 {
			return 0, i18n.Errorf("%s resource %q missing or invalid size_gb", "ebs", resource.Name)
		}
		volumeType := strings.ToLower(resource.VolumeType)
		if volumeType == "" {
			// AWS's real CreateVolume default VolumeType is "gp2" — see the
			// "ec2" case above for why "gp3" here silently underpriced
			// storage by ~20%.
			volumeType = "gp2"
		}
		monthlyPerGB, ok := p.ebsMonthlyPerGB[volumeType]
		if !ok {
			return 0, unpricedf("unknown ebs volume type %q", resource.VolumeType)
		}
		monthlyTotal := monthlyPerGB * float64(resource.SizeGB)
		hourly = monthlyTotal / HoursPerMonth

	case "s3":
		if resource.SizeGB <= 0 {
			return 0, i18n.Errorf("%s resource %q missing or invalid size_gb", "s3", resource.Name)
		}
		storageClass := strings.ToLower(resource.VolumeType)
		if storageClass == "" {
			storageClass = "standard"
		}
		monthlyPerGB, ok := p.s3MonthlyPerGB[storageClass]
		if !ok {
			return 0, unpricedf("unsupported s3 storage class %q", resource.VolumeType)
		}
		monthlyTotal := monthlyPerGB * float64(resource.SizeGB)
		// Intelligent-Tiering carries a real, separate per-object
		// monitoring/automation fee on top of its per-GB storage rate
		// (confirmed against the real AmazonS3 bulk offer file — see
		// s3IntelligentTieringMonitoringPer1kObjectsMonthly's doc comment),
		// billed on real object count with no Terraform-declarable size, so
		// it's applied against the same documented AssumedS3ObjectCount
		// baseline AssumedFileSystemGB already uses for EFS's analogous gap.
		if storageClass == "intelligent_tiering" && p.s3IntelligentTieringMonitoringPer1kObjectsMonthly > 0 {
			monthlyTotal += AssumedS3ObjectCount / 1000 * p.s3IntelligentTieringMonitoringPer1kObjectsMonthly
		}
		hourly = monthlyTotal / HoursPerMonth

	case "efs":
		if resource.SizeGB <= 0 {
			return 0, i18n.Errorf("%s resource %q missing or invalid size_gb", "efs", resource.Name)
		}
		storageClass := strings.ToLower(resource.VolumeType)
		if storageClass == "" {
			storageClass = "standard"
		}
		monthlyPerGB, ok := p.efsMonthlyPerGB[storageClass]
		if !ok {
			return 0, unpricedf("unsupported efs storage class %q", resource.VolumeType)
		}
		monthlyTotal := monthlyPerGB * float64(resource.SizeGB)
		hourly = monthlyTotal / HoursPerMonth
		hourly += efsProvisionedThroughputHourly(resource, p.efsProvisionedThroughputPerMibpsMonthly)

	// efs_file_system is aws_efs_file_system's real declared attributes
	// (see model.Resource.EFSOneZone's doc comment) combined with
	// cost.AssumedFileSystemGB the same way pkg/pricing's
	// fetchFallbackResourceHourly bakes ResourceHourly["efs_file_system"] at
	// catalog-generation time — computed per-resource here instead of using
	// that flat figure directly, so a real declared One Zone/Provisioned
	// Throughput can be reflected (the flat figure is always regional
	// Standard storage with no throughput surcharge).
	case "efs_file_system":
		storageClass := "standard"
		if resource.EFSOneZone {
			storageClass = "onezone"
		}
		monthlyPerGB, ok := p.efsMonthlyPerGB[storageClass]
		if !ok {
			return 0, unpricedf("no efs %q storage class price available", storageClass)
		}
		storedGB := AssumedFileSystemGB
		if resource.StoredGB > 0 || resource.DeclaredZeroUsage {
			storedGB = resource.StoredGB // usage file monthly_stored_gb
		}
		hourly = monthlyToHourly(monthlyPerGB * storedGB)
		hourly += efsProvisionedThroughputHourly(resource, p.efsProvisionedThroughputPerMibpsMonthly)

	// neptune_cluster_instance is priced per real declared instance_class
	// (neptuneInstanceHourly, keyed the same way docdbInstanceHourly is) —
	// previously this fell through to a single flat resourceHourly figure
	// benchmarked against db.r5.large regardless of what instance class was
	// actually declared, silently mispricing every other class (the same
	// bug docdb_cluster_instance above had before it was fixed) — except
	// "db.serverless", which isn't a real instance class at all and is
	// priced against its real min NCU when pkg/parser could cross-reference
	// it from the owning aws_neptune_cluster's
	// serverlessv2_scaling_configuration (Terraform input, same architecture
	// as Aurora Serverless v2 above), falling back to an assumed 1 NCU floor
	// otherwise.
	case "neptune_cluster_instance":
		if strings.ToLower(resource.InstanceType) == "db.serverless" {
			if p.neptuneServerlessNCUHourly <= 0 {
				return 0, unpricedf("no Neptune Serverless NCU price available")
			}
			ncu := resource.MinCapacity
			if ncu <= 0 {
				const assumedServerlessNCU = 1.0
				ncu = assumedServerlessNCU
			}
			hourly = ncu * p.neptuneServerlessNCUHourly
		} else {
			// ClusterStorageType == "iopt1" (the owning aws_neptune_cluster's
			// real declared storage_type, cross-referenced by pkg/parser --
			// see model.Resource.ClusterStorageType's doc comment) picks the
			// real, separate I/O-Optimized rate; anything else (including
			// unset, e.g. CFN input which cannot express this) stays on the
			// Standard-basis map, same non-regression behavior as before this
			// pair existed.
			rates := p.neptuneInstanceHourly
			if strings.EqualFold(resource.ClusterStorageType, "iopt1") {
				rates = p.neptuneInstanceHourlyIOOptimized
			}
			price, ok := rates[strings.ToLower(resource.InstanceType)]
			if !ok {
				return 0, unpricedf("unsupported Neptune instance class %q", resource.InstanceType)
			}
			hourly = price
		}

	// docdb_cluster_instance is priced per real declared instance_class
	// (docdbInstanceHourly, keyed the same way rdsInstanceHourly/ec2HourlyUSD
	// are) — previously this fell through to a single flat resourceHourly
	// figure benchmarked against db.r5.large regardless of what instance
	// class was actually declared, silently mispricing every other class.
	// ClusterStorageType == "iopt1" (see the neptune_cluster_instance case's
	// doc comment just above -- same cross-reference shape) picks the real,
	// separate I/O-Optimized rate.
	case "docdb_cluster_instance":
		rates := p.docdbInstanceHourly
		if strings.EqualFold(resource.ClusterStorageType, "iopt1") {
			rates = p.docdbInstanceHourlyIOOptimized
		}
		price, ok := rates[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported DocumentDB instance class %q", resource.InstanceType)
		}
		hourly = price

	// docdb_cluster itself carries no per-instance compute charge (that's
	// docdb_cluster_instance above) — only its own real, separately-billed
	// backup storage surcharge (see the BackupDays block below, which
	// branches on resource.Type to pick docdbBackupRetentionPricePerGBDay
	// instead of RDS's rate). Base cluster storage isn't modeled: it's
	// genuinely usage-driven (real stored GB at runtime), no Terraform
	// attribute expresses it ahead of time — same posture as Aurora's own
	// cluster storage.
	case "docdb_cluster":
		hourly = p.clusterStorageHourly(resource, "docdb_cluster")

	// batch_compute_environment has no charge of its own — AWS Batch bills
	// only the underlying EC2 compute it provisions. min_vcpus is the total
	// vCPU floor Batch always maintains, converted into a real instance
	// count via ec2InstanceVCPU (the declared instance type's real
	// vCPU-per-instance figure) rather than treated as Count. desired_vcpus
	// is NOT priced: AWS Batch scales it up on job-queue demand and back
	// down to min_vcpus when the queue drains, so at plan/steady state the
	// environment sits at min_vcpus — same "price the declared floor"
	// posture as ASG max_size (round 31) and desired_capacity:null (round
	// 32). min_vcpus of 0 (the common default) → a real $0, like an ASG
	// with min_size = 0. SPOT/FARGATE/FARGATE_SPOT and "optimal"/unspecified
	// instance types stay unpriced — see
	// model.Resource.BatchComputeEnvironmentType's doc comment.
	case "batch_compute_environment":
		if strings.ToUpper(strings.TrimSpace(resource.BatchComputeEnvironmentType)) != "EC2" {
			return 0, unpricedf("batch compute environment type %q is not priceable (needs a live Spot price or Fargate has no per-task sizing to resolve)", resource.BatchComputeEnvironmentType)
		}
		vcpuBudget := resource.MinCapacity
		if vcpuBudget <= 0 {
			// No maintained vCPU floor → the environment idles at 0 vCPUs
			// when its job queue is empty. A real $0, not "unknown".
			hourly = 0
			break
		}
		if resource.InstanceType == "" {
			return 0, unpricedf("batch compute environment %q declares instance_type \"optimal\" or none — real instance selection is a live Batch decision, not resolvable from Terraform", resource.Name)
		}
		vcpuPerInstance, ok := p.ec2InstanceVCPU[strings.ToLower(resource.InstanceType)]
		if !ok || vcpuPerInstance <= 0 {
			return 0, unpricedf("unknown real vCPU count for ec2 instance type %q", resource.InstanceType)
		}
		instanceRate, ok := p.ec2HourlyUSD[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported ec2 instance type %q", resource.InstanceType)
		}
		instanceCount := math.Ceil(vcpuBudget / vcpuPerInstance)
		hourly = instanceCount * instanceRate

	// opensearchserverless_collection has no per-resource capacity
	// attribute to read at all (OCU limits are set separately, at the
	// account level) — priced at an assumed 4 OCU floor (2 indexing + 2
	// search), AWS's own documented minimum for a standard collection.
	case "opensearchserverless_collection":
		if p.openSearchServerlessOCUHourly <= 0 {
			return 0, unpricedf("no OpenSearch Serverless OCU price available")
		}
		const assumedServerlessOCUFloor = 4.0
		hourly = assumedServerlessOCUFloor * p.openSearchServerlessOCUHourly

	// osis_pipeline (OpenSearch Ingestion) shares OpenSearch Serverless's
	// per-OCU rate (confirmed identical in the real bulk offer file — every
	// OCU type across both services is $0.24/OCU-hr in us-east-1). Unlike
	// opensearchserverless_collection, a pipeline's min_units is a real,
	// already-declared attribute (reused as resource.Count), so no assumed
	// floor is needed here either.
	case "osis_pipeline":
		if p.openSearchServerlessOCUHourly <= 0 {
			return 0, unpricedf("no OpenSearch OCU price available")
		}
		hourly = p.openSearchServerlessOCUHourly

	// msk_cluster prices real per-broker-type compute plus real per-broker
	// EBS storage — instance_type/number_of_broker_nodes/EBS volume_size
	// are all required Terraform attributes on a real aws_msk_cluster, so
	// there's no assumed-floor fallback here the way Aurora Serverless
	// needs one for a field Terraform can legitimately leave unset.
	// resource.Count (number_of_broker_nodes) is deliberately NOT
	// multiplied in here — HourlyRate's generic trailing
	// `hourly *= float64(resourceCount(resource))` already scales this
	// per-broker total by Count, the same lesson glue_job's
	// number_of_workers already established.
	case "msk_cluster":
		if resource.InstanceType == "" {
			return 0, missingField("msk_cluster", resource.Name, "broker_node_group_info.instance_type")
		}
		brokerHourly, ok := p.mskBrokerInstanceHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported msk broker instance type %q", resource.InstanceType)
		}
		hourly = brokerHourly
		if resource.SizeGB > 0 {
			if p.mskStorageGBMonthly <= 0 {
				return 0, unpricedf("no MSK storage price available")
			}
			hourly += monthlyToHourly(float64(resource.SizeGB) * p.mskStorageGBMonthly)
		}
		// Provisioned storage throughput (broker_node_group_info.storage_info.
		// ebs_storage_info.provisioned_throughput) is a real, separate
		// per-broker charge on the full declared volume_throughput (no
		// baseline) — same per-broker basis as compute/storage above, so the
		// generic trailing `hourly *= resourceCount` scales it by the broker
		// count. Absent pre-regen (no rate) simply adds nothing.
		if resource.MSKProvisionedThroughputMibps > 0 {
			if p.mskStorageThroughputPerMibpsMonthly <= 0 {
				return 0, unpricedf("no MSK provisioned storage throughput price available")
			}
			hourly += monthlyToHourly(float64(resource.MSKProvisionedThroughputMibps) * p.mskStorageThroughputPerMibpsMonthly)
		}
		// Tiered storage (storage_mode TIERED): the cluster's GB in the
		// low-cost tier and the GB read back from it (usage file), billed
		// once for the cluster and spread over the brokers like Express's
		// data below.
		if tiered, err := p.sumPerUnitUsage(
			perUnitItem{"msk_tiered_storage", resource.MSKTieredStoredGB},
			perUnitItem{"msk_tiered_read", resource.MSKTieredReadGB}); err != nil {
			return 0, err
		} else if n := resourceCount(resource); n > 0 {
			hourly += monthlyToHourly(tiered / float64(n))
		}
		// Express brokers (express.*) have no EBS volume: AWS bills the data
		// written (usage file monthly_gb) and the data stored
		// (monthly_stored_gb) per GB, for the whole cluster. The generic
		// trailing `hourly *= resourceCount` multiplies by the broker
		// count, so the cluster's total is spread over the brokers here.
		if strings.HasPrefix(strings.ToLower(resource.InstanceType), "express.") {
			// Data written: m8g brokers have their own rate ($0.01/GB in
			// every region); m7g brokers the regional one.
			ingestKey := "msk_express_ingest"
			if strings.HasPrefix(strings.ToLower(resource.InstanceType), "express.m8g.") {
				ingestKey = "msk_express_ingest_m8g"
			}
			data, err := p.sumPerUnitUsage(
				perUnitItem{ingestKey, resource.MonthlyUsageQuantity},
				perUnitItem{"msk_express_storage", resource.StoredGB})
			if err != nil {
				return 0, err
			}
			if n := resourceCount(resource); n > 0 {
				hourly += monthlyToHourly(data / float64(n))
			}
		}

	// msk_serverless_cluster: the cluster-hour, plus what the usage file
	// declares: partitions (billed per partition-hour), data in
	// (monthly_gb), data out (monthly_read_gb) and storage
	// (monthly_stored_gb). Topics and partitions live in Kafka, not in the
	// IaC, so nothing declared prices the cluster-hour alone.
	case "msk_serverless_cluster":
		rate, ok := p.resourceHourly["msk_serverless_cluster"]
		if !ok {
			return 0, unpricedf("no MSK Serverless cluster-hour price available")
		}
		usage, err := p.sumPerUnitUsage(
			perUnitItem{"msk_serverless_partition_hour", resource.MSKPartitions * HoursPerMonth},
			perUnitItem{"msk_serverless_ingest", resource.MonthlyUsageQuantity},
			perUnitItem{"msk_serverless_read", resource.ReadGB},
			perUnitItem{"msk_serverless_storage", resource.StoredGB})
		if err != nil {
			return 0, err
		}
		hourly = rate + monthlyToHourly(usage)

	// elasticache_serverless: AWS's real metering floors differ by
	// dimension — ECPUs have no minimum at all (idle costs $0), but data
	// storage does (1GB for Redis/Memcached, 0.1GB for Valkey; confirmed
	// against AWS's own ElastiCache Serverless pricing page), applied only
	// when cache_usage_limits.data_storage.minimum wasn't declared
	// (SizeGB <= 0). MinCapacity (ecpu_per_second.minimum) gets no such
	// substitution — a genuinely absent value really does mean $0 ECPU
	// cost, not an unknown one.
	case "elasticache_serverless":
		if resource.InstanceType == "" {
			return 0, missingField("elasticache_serverless", resource.Name, "engine")
		}
		engine := strings.ToLower(resource.InstanceType)
		ecpuRate, ok := p.elastiCacheServerlessECPUHourly[engine]
		if !ok {
			return 0, unpricedf("unsupported elasticache serverless engine %q", resource.InstanceType)
		}
		storageRate, ok := p.elastiCacheServerlessStorageGBHourly[engine]
		if !ok {
			return 0, unpricedf("no elasticache serverless storage price available for engine %q", resource.InstanceType)
		}
		storageGB := float64(resource.SizeGB)
		if storageGB <= 0 {
			const assumedRedisMemcachedStorageFloorGB = 1.0
			const assumedValkeyStorageFloorGB = 0.1
			if engine == "valkey" {
				storageGB = assumedValkeyStorageFloorGB
			} else {
				storageGB = assumedRedisMemcachedStorageFloorGB
			}
		}
		// The ECPU rate is per ECPU and the declared minimum is ECPUs per
		// second, billed continuously even when unused (AWS: "you are
		// charged for that limit even if your actual usage is lower";
		// 100,000 ECPUs/s is "at least $1.224 per hour" in us-east-1).
		// Before 2026-12-02 the seconds-to-hours factor was missing and the
		// minimum was priced 3,600 times too low.
		hourly = resource.MinCapacity*3600*ecpuRate + storageGB*storageRate

	// redshift prices real per-node-type compute — node_type/
	// number_of_nodes are Terraform's own real required/defaulted
	// attributes (default 1 node), so there's no assumed-floor fallback
	// needed here. resource.Count (number_of_nodes) is deliberately NOT
	// multiplied in here, same reason as msk_cluster above.
	case "redshift":
		if resource.InstanceType == "" {
			return 0, missingField("redshift", resource.Name, "node_type")
		}
		price, ok := p.redshiftNodeInstanceHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported redshift node_type %q", resource.InstanceType)
		}
		hourly = price

	// opensearch_domain prices real per-data-node-instance-type compute plus,
	// when ebs_options.ebs_enabled declared a real volume_type/volume_size,
	// that data node's own EBS storage (see
	// pkg/pricing.openSearchStorageGBMonthly's doc comment) — storage is
	// genuinely per-data-node (each data node has its own volume), so it's
	// folded into the same hourly total as compute here rather than modeled
	// as a separate resource, letting resourceCount's generic
	// `hourly *= float64(resourceCount(resource))` scale both together by
	// the real cluster_config.instance_count. Dedicated master nodes and
	// UltraWarm nodes have their OWN separate counts and must NOT be scaled
	// by the data node count here — see the "opensearch_domain_master"/
	// "opensearch_domain_warm" cases below, synthetic Children the parser
	// builds (see pkg/parser's aws_opensearch_domain case), same
	// parent-plus-priced-children pattern as medialive_channel/
	// medialive_channel_output.
	case "opensearch_domain":
		if resource.InstanceType == "" {
			return 0, missingField("opensearch_domain", resource.Name, "cluster_config.instance_type")
		}
		price, ok := p.openSearchInstanceHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported opensearch instance type %q", resource.InstanceType)
		}
		ext, err := p.openSearchExtendedSupportSurcharge(resource.OpenSearchEngineVersion, resource.InstanceType)
		if err != nil {
			return 0, err
		}
		hourly = price + ext
		if resource.SizeGB > 0 {
			volumeType := strings.ToLower(resource.VolumeType)
			if volumeType == "" {
				return 0, unpricedf("opensearch_domain resource %q declares ebs_options.volume_size but no volume_type", resource.Name)
			}
			storageRate, ok := p.openSearchStorageGBMonthly[volumeType]
			if !ok {
				return 0, unpricedf("unsupported opensearch ebs_options volume_type %q", resource.VolumeType)
			}
			hourly += monthlyToHourly(float64(resource.SizeGB) * storageRate)
			// io1 bills every provisioned IOPS per data-node volume ("Amazon
			// EBS Provisioned IOPS rate, regardless of IOPS consumed").
			if volumeType == "io1" && resource.OpenSearchIOPS > 0 {
				iops, err := p.perUnitUsageMonthly("opensearch_io1_iops", float64(resource.OpenSearchIOPS))
				if err != nil {
					return 0, err
				}
				hourly += monthlyToHourly(iops)
			}
		}
		// Managed storage (usage file) is billed once for the domain; the
		// trailing `hourly *= resourceCount` multiplies by the data nodes.
		if resource.OpenSearchManagedStorageGB > 0 {
			managed, err := p.perUnitUsageMonthly("opensearch_managed_storage", resource.OpenSearchManagedStorageGB)
			if err != nil {
				return 0, err
			}
			if n := resourceCount(resource); n > 0 {
				hourly += monthlyToHourly(managed / float64(n))
			}
		}

	// opensearch_domain_master/opensearch_domain_warm are synthetic children
	// the parser builds from cluster_config.dedicated_master_*/warm_* — both
	// real, separately-billed node pools that share the exact same real
	// per-instance-type rate as data nodes (UltraWarm's "ultrawarm1.*.search"
	// types live in the same bulk productFamily/map as data node types, no
	// separate fetch needed; see pkg/pricing.openSearchInstanceHourlyPrices'
	// doc comment). Count carries the real declared
	// dedicated_master_count/warm_count, scaled in generically by
	// resourceCount, same as every other synthetic-child case.
	case "opensearch_domain_master", "opensearch_domain_warm":
		if resource.InstanceType == "" {
			return 0, i18n.Errorf("%s resource %q missing instance type", resource.Type, resource.Name)
		}
		price, ok := p.openSearchInstanceHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported opensearch instance type %q", resource.InstanceType)
		}
		// Extended Support bills every instance of the domain, master and
		// UltraWarm nodes included (one per-type row each).
		ext, err := p.openSearchExtendedSupportSurcharge(resource.OpenSearchEngineVersion, resource.InstanceType)
		if err != nil {
			return 0, err
		}
		hourly = price + ext

	// elasticache_cluster reuses InstanceType to carry "<node_type>_<engine>"
	// (composed at parse time — engine genuinely changes the price for the
	// same node type, same reasoning and composition as memorydb_cluster
	// above). resource.Count (num_cache_nodes/num_cache_clusters)
	// deliberately NOT multiplied in-case, same reason as msk_cluster.
	case "elasticache_cluster":
		if resource.InstanceType == "" {
			return 0, missingField("elasticache_cluster", resource.Name, "node_type")
		}
		price, ok := p.elastiCacheNodeEngineHourly[strings.ToLower(resource.InstanceType)]
		if !ok {
			return 0, unpricedf("unsupported elasticache node_type/engine combination %q", resource.InstanceType)
		}
		hourly = price

	// dynamodb_table is priced entirely by the dedicated block below (after
	// this switch), not this default case's generic resourceHourly
	// fallback -- that fallback used to apply unconditionally by resource
	// TYPE alone (before the mode/RCU/WCU-specific block even ran), so a
	// provisioned table with real declared DynamoRCU/DynamoWCU got the flat
	// assumed-baseline heuristic added ON TOP of its real per-unit cost, a
	// confirmed real double-charge (e.g. 100 RCU + 100 WCU priced at
	// $0.0819/hr instead of the real $0.0780/hr -- the extra $0.0039/hr was
	// the leaked flat heuristic). See that block for the flat-heuristic
	// fallback dynamodb_table still gets when nothing real is declared, for
	// both provisioned and on-demand.
	case "dynamodb_table":

	// fsx_windows_file_system/fsx_lustre_file_system/fsx_openzfs_file_system/
	// fsx_ontap_file_system price the real declared storage_capacity (GiB)
	// against each type's real per-GB monthly rate (see
	// pkg/pricing.fsxWindowsPerGBMonthly's doc comment and its 3 siblings),
	// selecting the Multi-AZ rate over Single-AZ's when resource.MultiAZ is
	// true (Lustre has no Multi-AZ SKU, so its map lookup always misses and
	// falls through to Single-AZ). Falls back to the same fixed
	// assumed-floor rate this catalog used before storage_capacity was read
	// at all (resourceHourly, baked at fetch time from the same per-GB rate
	// times a documented minimum capacity — see
	// pkg/pricing.fetchFallbackResourceHourly) for a real restore-from-backup
	// FSx (where storage_capacity is legitimately left unset) — never a
	// regression, only an improvement when the real declared value is known.
	case "fsx_windows_file_system", "fsx_lustre_file_system", "fsx_openzfs_file_system", "fsx_ontap_file_system":
		perGBMonthly := p.fsxPerGBMonthly[resource.Type]
		if resource.Type == "fsx_lustre_file_system" && lustreIsScratch(resource.FSxDeploymentType, resource.FSxThroughputCapacity) {
			// Scratch (AWS's default deployment type) bills its own storage
			// rate, never a Persistent one (see pkg/pricing.
			// fsxLustreScratchPerGBMonthly's doc comment). No declared
			// storage_capacity prices AWS's 1200 GiB minimum, the smallest
			// valid capacity for every Lustre SSD deployment type.
			if p.fsxLustreScratchPerGBMonthly <= 0 {
				return 0, unpricedf("no FSx for Lustre Scratch storage rate in the price catalog for this region (AWS publishes none there, or the catalog predates it)")
			}
			sizeGB := resource.SizeGB
			if sizeGB <= 0 {
				sizeGB = lustreMinimumCapacityGB
			}
			hourly = monthlyToHourly(float64(sizeGB) * p.fsxLustreScratchPerGBMonthly)
			break
		}
		if resource.Type == "fsx_lustre_file_system" {
			// Lustre's declared storage_type/per_unit_storage_throughput
			// selects a real, different storage-tier rate outright (see
			// pkg/pricing.fsxLustreStorageTierPerGBMonthly's doc comment) —
			// resource.VolumeType carries storage_type here (Lustre has no
			// EBS-style VolumeType of its own to conflict with), resource.
			// FSxThroughputCapacity carries per_unit_storage_throughput.
			// Falls back to the flat perGBMonthly above (today's pre-round-46
			// behavior) for INTELLIGENT_TIERING storage, an unrecognized
			// tier, or a pre-regen catalog.
			if resource.FSxThroughputCapacity > 0 {
				key := strings.ToLower(resource.VolumeType) + "|" + strconv.Itoa(resource.FSxThroughputCapacity)
				if tier, ok := p.fsxLustreStorageTierPerGBMonthly[key]; ok && tier > 0 {
					perGBMonthly = tier
				}
			}
		} else if resource.MultiAZ {
			if maz := p.fsxMultiAZPerGBMonthly[resource.Type]; maz > 0 {
				perGBMonthly = maz
			}
		}
		if resource.SizeGB > 0 && perGBMonthly > 0 {
			hourly = monthlyToHourly(float64(resource.SizeGB) * perGBMonthly)
		} else {
			hourly = p.resourceHourly[strings.ToLower(resource.Type)]
		}
		if hourly == 0 && resource.Type == "fsx_lustre_file_system" {
			// A Persistent Lustre file system is never free: no rate here
			// means the region has no tier for it (il-central-1 and
			// ap-east-2 sell no PERSISTENT_1 SSD), not a $0 resource.
			return 0, unpricedf("no FSx for Lustre Persistent storage rate in the price catalog for this region for storage type %q at %d MB/s/TiB", resource.VolumeType, resource.FSxThroughputCapacity)
		}

		// Provisioned throughput capacity is a real, separate billed
		// dimension from storage above (see
		// model.Resource.FSxThroughputCapacity's doc comment) -- added on
		// top, never instead of the storage charge. Explicitly skipped for
		// Lustre (resource.Type == "fsx_lustre_file_system" excluded below):
		// its FSxThroughputCapacity carries per_unit_storage_throughput,
		// which already selected a real, different storage-tier rate above
		// rather than adding its own surcharge -- applying it again here
		// would double-charge.
		//
		// The rate is deployment-generation- and HA-topology-specific
		// (fsxProvisionedThroughputPerMibpsMonthly, keyed
		// "<type>|<deploymentOption>" — e.g. ONTAP Gen-2 Single-AZ is 2.2x
		// Gen-1, OpenZFS Single-AZ-HA is 2x plain Single-AZ), falling back to
		// the coarse Single-AZ/Multi-AZ scalar for a key absent pre-regen.
		fsShort := fsxTypeShortName(resource.Type)
		depKey := fsxDeploymentOptionKey(fsShort, resource.FSxDeploymentType, resource.MultiAZ)
		if resource.Type != "fsx_lustre_file_system" && resource.FSxThroughputCapacity > 0 {
			throughputPerMibpsMonthly := p.fsxProvisionedThroughputPerMibpsMonthly[fsShort+"|"+depKey]
			if throughputPerMibpsMonthly == 0 {
				throughputPerMibpsMonthly = p.fsxThroughputCapacityPerMibpsMonthly[resource.Type]
				if resource.MultiAZ {
					if maz := p.fsxMultiAZThroughputCapacityPerMibpsMonthly[resource.Type]; maz > 0 {
						throughputPerMibpsMonthly = maz
					}
				}
			}
			if throughputPerMibpsMonthly > 0 {
				hourly += monthlyToHourly(float64(resource.FSxThroughputCapacity) * throughputPerMibpsMonthly)
			}
		}

		// User-provisioned SSD IOPS above the free baseline (AWS includes
		// 3 IOPS per GiB of SSD storage; only the excess bills). Same
		// "<type>|<deploymentOption>" keying as throughput. A new billed
		// dimension with no scalar predecessor: absent (pre-regen) simply
		// adds nothing.
		if resource.FSxProvisionedIOPS > 0 {
			if rate := p.fsxProvisionedIOPSPerMonthly[fsShort+"|"+depKey]; rate > 0 {
				if billable := resource.FSxProvisionedIOPS - 3*resource.SizeGB; billable > 0 {
					hourly += monthlyToHourly(float64(billable) * rate)
				}
			}
		}

	// vpn_connection's real declared tunnel_bandwidth ("large" vs the
	// default "standard") selects a genuinely separate, ~12x pricier real
	// SKU (resourceHourly["vpn_connection_large"], see
	// pkg/pricing.vpnConnectionLargeBandwidthHourly's doc comment) rather
	// than a multiplier on the standard rate.
	case "vpn_connection":
		if strings.EqualFold(strings.TrimSpace(resource.VPNTunnelBandwidth), "large") && p.resourceHourly["vpn_connection_large"] > 0 {
			hourly = p.resourceHourly["vpn_connection_large"]
		} else {
			hourly = p.resourceHourly["vpn_connection"]
		}

	// aws_vpn_gateway (a Virtual Private Gateway) has no real hourly SKU of
	// its own -- AWS only bills the aws_vpn_connection attached to it (see
	// pkg/pricing/service_misc.go's vpnConnectionHourly doc comment). A
	// real deployment always has both declared together (a VPN connection
	// requires a gateway to attach to), so this is a confirmed $0, not
	// merely unknown -- priced through the generic default case's
	// resourceHourly lookup like any other unrecognized type would leave it
	// at 0 anyway, but stated explicitly here since "vpn_gateway" used to
	// be a real catalog key (reusing vpn_connection's rate "for
	// consistency"), which double-billed every real VPN deployment.
	case "vpn_gateway":
		hourly = 0

	default:
		lookupType := strings.ToLower(resource.Type)
		if IsLoadBalancerType(lookupType) && resource.LBType != "" {
			switch strings.ToLower(strings.TrimSpace(resource.LBType)) {
			case "application":
				lookupType = "alb"
			case "network":
				lookupType = "nlb"
			case "gateway":
				lookupType = "gwlb"
			default:
				return 0, i18n.Errorf("invalid lb-type %q (allowed: application|network|gateway)", resource.LBType)
			}
		}

		// vpc_endpoint_type genuinely changes both whether AWS charges
		// anything at all and, when it does, the exact rate — Gateway
		// endpoints (the real Terraform/CloudFormation default for an
		// unset vpc_endpoint_type, e.g. to S3/DynamoDB) have no billing SKU
		// at all in the real AWS bulk price list; Interface (tagged
		// "PrivateLink" in that bulk data), GatewayLoadBalancer, and
		// Resource each have their own distinct real per-hour rate. Count
		// (subnet_ids' real length) is deliberately NOT multiplied
		// in-case — the generic resourceCount multiplication below handles
		// it, same as msk_cluster's number_of_broker_nodes, and naturally
		// stays a no-op for Gateway endpoints ($0 x anything is still $0).
		// ServiceNetwork has no confirmed real SKU (Round 7 sweep) and is
		// left unpriced rather than guessed.
		if lookupType == "vpc_endpoint" {
			switch strings.ToLower(strings.TrimSpace(resource.VpcEndpointType)) {
			case "", "gateway":
				lookupType = "vpc_endpoint_gateway"
			case "interface":
				lookupType = "vpc_endpoint_interface"
			case "gatewayloadbalancer":
				lookupType = "vpc_endpoint_gatewayloadbalancer"
			case "resource":
				lookupType = "vpc_endpoint_resource"
			default:
				return 0, unpricedf("vpc_endpoint_type %q has no confirmed real AWS rate yet", resource.VpcEndpointType)
			}
		}

		// eks_capability's real declared "type" (ACK/KRO/ARGOCD) each have
		// their own distinct real flat per-capability-hour rate, confirmed
		// against the real AmazonEKS bulk offer file (usagetype
		// "...AmazonEKSCapabilities-{ACK,KRO,ArgoCD}-Hours:perCapability").
		if lookupType == "eks_capability" {
			switch strings.ToUpper(strings.TrimSpace(resource.CapabilityType)) {
			case "ACK":
				lookupType = "eks_capability_ack"
			case "KRO":
				lookupType = "eks_capability_kro"
			case "ARGOCD":
				lookupType = "eks_capability_argocd"
			default:
				return 0, unpricedf("eks_capability type %q has no confirmed real AWS rate (allowed: ACK|KRO|ARGOCD)", resource.CapabilityType)
			}
		}

		// api_gateway's flat, assumed-volume fallback (used when
		// UsageBasedMonthly's own call below has no MonthlyUsageQuantity
		// override to compute from) needs the same REST-vs-HTTP redirect as
		// UsageBasedMonthly's own real-per-unit-rate branch (this same
		// file, further down) — see that branch's comment for why the rate
		// genuinely differs.
		if lookupType == "api_gateway" && strings.EqualFold(strings.TrimSpace(resource.APIGatewayType), "HTTP") {
			lookupType = "api_gateway_http"
		}

		// cloudwatch_alarm's real declared period (under 60 seconds means
		// high-resolution, a real, separate, 3x-more-expensive rate) — see
		// model.Resource.CloudWatchAlarmHighResolution's doc comment.
		if lookupType == "cloudwatch_alarm" && resource.CloudWatchAlarmHighResolution {
			lookupType = "cloudwatch_alarm_highres"
		}

		// A Cloud Map DNS namespace creates (and bills as) a Route 53
		// hosted zone — private for a private namespace, public for a
		// public one — so it carries the hosted-zone rate. An HTTP
		// namespace creates no zone (see freeResourceTypes).
		switch lookupType {
		case "servicediscovery_privatednsnamespace", "servicediscovery_publicdnsnamespace",
			"service_discovery_private_dns_namespace", "service_discovery_public_dns_namespace":
			lookupType = "route53_zone"
		}

		// A Cloud Map service bills per registered instance (plus discovery
		// API calls from a usage file). The count comes from the ECS
		// service registering into it; when no configuration says it, the
		// service stays $0 and the development log records why.
		if lookupType == "servicediscovery_service" || lookupType == "service_discovery_service" {
			if perInstance, ok := p.resourceHourly["servicediscovery_service"]; ok {
				if resource.CloudMapInstancesKnown || resource.CloudMapRegisteredInstances > 0 {
					hourly = perInstance * float64(resource.CloudMapRegisteredInstances)
				} else {
					devLogZero(resource, "Cloud Map service: registered instance count not in the configuration")
				}
				if perCall, ok := p.usageBasedPerUnitRates["servicediscovery_service"]; ok && resource.MonthlyUsageQuantity > 0 {
					hourly += monthlyToHourly(resource.MonthlyUsageQuantity * perCall)
				}
				break
			}
		}

		// A Cognito user pool bills per monthly active user, by feature
		// plan, after the free MAUs (Lite/Essentials only). The MAU count
		// comes from a usage file (monthly_active_users); without it the
		// pool is $0 and the development log records why.
		// Neptune cluster storage/I-O and Redshift Serverless managed
		// storage bill by stored GB (and I/Os): from a usage file.
		if lookupType == "neptune_cluster" {
			if _, ok := p.usageBasedPerUnitRates["neptune_cluster_storage"]; ok {
				hourly = p.clusterStorageHourly(resource, "neptune_cluster")
				break
			}
		}
		if lookupType == "redshiftserverless_namespace" || lookupType == "redshift_serverless_namespace" {
			if rate, ok := p.usageBasedPerUnitRates["redshiftserverless_storage"]; ok {
				if resource.StoredGB == 0 && !resource.DeclaredZeroUsage {
					devLogZero(resource, "Redshift Serverless: managed storage not declared (usage file monthly_stored_gb)")
				}
				hourly = monthlyToHourly(resource.StoredGB * rate)
				break
			}
		}

		// Amplify Hosting bills by use: build minutes (at the declared
		// build size's rate), stored GB, GB served, SSR requests and SSR
		// compute GB-hours, all from a usage file; plus a fixed firewall fee
		// per app when a WAF web ACL is attached (AmplifyWAF, from IaC).
		if lookupType == "amplify_app" {
			if _, ok := p.usageBasedPerUnitRates["amplify_build_minute"]; ok {
				buildRate, err := p.amplifyBuildMinuteRate(resource)
				if err != nil {
					return 0, err
				}
				monthly := resource.AmplifyBuildMinutes*buildRate +
					resource.StoredGB*p.usageBasedPerUnitRates["amplify_storage_gb"] +
					resource.AmplifyServedGB*p.usageBasedPerUnitRates["amplify_served_gb"] +
					resource.MonthlyUsageQuantity*p.usageBasedPerUnitRates["amplify_ssr_request"]
				if resource.AmplifySSRComputeGBHours > 0 {
					perGBSecond, ok := p.usageBasedPerUnitRates["amplify_ssr_compute_gb_second"]
					if !ok {
						return 0, unpricedf("amplify_app %q: SSR compute rate (HostingComputeRequestDuration) not in the price catalog for this region", resource.Name)
					}
					monthly += resource.AmplifySSRComputeGBHours * 3600 * perGBSecond
				}
				if resource.AmplifyWAF {
					fee, ok := p.usageBasedPerUnitRates["amplify_waf_month"]
					if !ok {
						return 0, unpricedf("amplify_app %q has a WAF web ACL attached, but the Amplify firewall fee is not in the price catalog for this region", resource.Name)
					}
					monthly += fee
				}
				if monthly == 0 && !resource.DeclaredZeroUsage {
					devLogZero(resource, "Amplify: no usage declared (monthly_build_minutes, monthly_stored_gb, monthly_served_gb, monthly_requests, monthly_compute_gb_hours)")
				}
				hourly = monthlyToHourly(monthly)
				break
			}
			if resource.AmplifyWAF {
				return 0, unpricedf("amplify_app %q has a WAF web ACL attached, but Amplify Hosting rates are not in the price catalog for this region", resource.Name)
			}
		}

		// CloudFront Functions bill per execution; the count comes from a
		// usage file. List price: AWS's 2M-execution monthly allowance is
		// per account and isn't subtracted (see listPriceTiers).
		if lookupType == "cloudfront_function" {
			if perExecution, ok := p.usageBasedPerUnitRates["cloudfront_function"]; ok {
				if resource.MonthlyUsageQuantity > 0 {
					hourly = monthlyToHourly(resource.MonthlyUsageQuantity * perExecution)
				} else if !resource.DeclaredZeroUsage {
					devLogZero(resource, "CloudFront Function: executions not declared (usage file monthly_invocations)")
				}
				break
			}
		}

		if (lookupType == "cognito_user_pool" || lookupType == "cognito_userpool") && len(p.cognitoMAUTiers) > 0 {
			hourly = monthlyToHourly(p.cognitoMonthly(resource))
			break
		}

		if p.unavailableResourceTypes[lookupType] {
			return 0, unpricedf("AWS does not publish a rate for %q in this region (confirmed against the AWS Price List API itself, not a limitation of this tool)", resource.Type)
		}

		// datasync_task's Enhanced mode has a real, separate per-task-
		// execution charge on top of its (differently-rated) per-GB
		// transfer cost, which this tool has no usage input for — priced
		// as if it were Basic mode would understate the real bill, so this
		// deliberately returns unpriced rather than a confidently-wrong
		// number. Checked before UsageBasedMonthly below, which only knows
		// Basic mode's single per-GB rate.
		if lookupType == "datasync_task" && strings.EqualFold(strings.TrimSpace(resource.DataSyncTaskMode), "ENHANCED") {
			return 0, unpricedf("DataSync Enhanced mode isn't priced yet (its per-task-execution charge has no usage input) — only Basic mode's per-GB rate is")
		}

		// A KDS-sourced Firehose stream has no ingestion charge of its own
		// at all — that data is already billed via the source Kinesis
		// Data Stream — so this is a real $0, confirmed against AWS's own
		// billing docs, not "unknown"/heuristic like every other Firehose
		// stream gets. See model.Resource.KinesisFirehoseSourceType's doc
		// comment.
		if lookupType == "kinesis_firehose" && resource.KinesisFirehoseSourceType == "KDS" {
			hourly = 0
			break
		}

		// A Lambda that only runs while CloudFormation deploys the stack
		// (a custom-resource handler) has no steady monthly invocations.
		if resource.DeployTimeOnly {
			hourly = 0
			break
		}

		// A declared stored size (usage file monthly_stored_gb; no IaC
		// attribute says how much a bucket or repository holds) replaces
		// the assumed 10 GB: S3 at the Standard rate, ECR (private and
		// Public) at its per-GB-month rate. 0 means empty.
		if rate, ok := p.storedGBMonthlyRate(lookupType); ok && (resource.StoredGB > 0 || resource.DeclaredZeroUsage) {
			hourly = monthlyToHourly(resource.StoredGB * rate)
			break
		}

		// A real, resource-specific volume (--usage file, or --with-usage's
		// live CloudWatch data) takes priority over the flat, assumed-
		// volume resourceHourly figure — see UsageBasedMonthly's doc
		// comment for exactly which resource has which real input, and why
		// a resource with none of them set produces the identical number
		// either path would.
		if usageMonthly, ok := p.UsageBasedMonthly(resource); ok {
			hourly = monthlyToHourly(usageMonthly)
		} else if lambdaMonthly, ok := p.lambdaMonthlyAssumed(lookupType, resource); ok {
			hourly = monthlyToHourly(lambdaMonthly)
		} else if price, ok := p.resourceHourly[lookupType]; ok {
			hourly = price
		} else if usageOnlyNoFallbackTypes[lookupType] {
			if lookupType == "backup_vault" {
				if _, _, reason := p.backupVaultMonthly(resource); reason != "" {
					return 0, unpricedf("%s", reason)
				}
			}
			return 0, unpricedf("%s "+needsVolumeReason+", not a fixed capacity — pass --with-usage for a real price", resource.Type)
		} else {
			// No base rate. The add-ons below (and after this switch) may
			// still price it; if nothing does, the final return reports it
			// as free only when it is confirmed free (see noBaseRate).
			hourly = 0
			noBaseRate = lookupType
		}

		// LCU-hours (Load Balancer Capacity Units) are a real, separate
		// billed dimension on top of the flat per-hour attachment fee above
		// (confirmed against the real bulk offer file: usagetype
		// "LCUUsage", genuinely distinct from "LoadBalancerUsage") --
		// driven entirely by real traffic (new/active connections,
		// bandwidth, and for ALB rule evaluations), so this is only ever
		// applied from a real declared value (--usage file's monthly_lcus,
		// see model.Resource.ConsumedLCUs' doc comment), never an assumed
		// baseline. Zero (the default, no --usage file) leaves ALB/NLB/GWLB
		// pricing exactly as it was before this surcharge existed.
		if IsLoadBalancerType(lookupType) && resource.ConsumedLCUs > 0 {
			rate, ok := p.lcuHourlyRate[lookupType]
			if !ok {
				return 0, unpricedf("no LCU price available for %q", resource.Type)
			}
			hourly += resource.ConsumedLCUs * rate
		}

		// Classic ELB's real per-GB data-processing rate (see
		// model.Resource.ELBDataProcessedGB's doc comment) is Classic ELB's
		// own counterpart to the LCU surcharge above — same "real usage in,
		// never an assumed baseline" posture, just billed per-GB instead of
		// per-LCU-hour.
		if lookupType == "elb" && resource.ELBDataProcessedGB > 0 {
			if p.elbDataProcessedPerGB <= 0 {
				return 0, unpricedf("no Classic ELB data processing price available")
			}
			hourly += monthlyToHourly(resource.ELBDataProcessedGB * p.elbDataProcessedPerGB)
		}

		// VPC endpoints also bill each GB they process (usage file
		// monthly_data_processed_gb, the same field Classic ELB reads):
		// interface and resource endpoints on AWS's volume ladder ($0.01/GB
		// up to 1 PB in us-east-1; AWS counts the ladder per account and
		// region, here per endpoint), Gateway Load Balancer endpoints at a
		// flat rate. Gateway endpoints process for free. Count is the
		// endpoint's subnets (one hourly ENI each) and the generic trailing
		// `hourly *= resourceCount` multiplies by it, so the endpoint's
		// data is spread over them here.
		if key := vpcEndpointDataKey[lookupType]; key != "" && resource.ELBDataProcessedGB > 0 {
			monthly, err := p.tieredOrFlatUsageMonthly(key, resource.ELBDataProcessedGB)
			if err != nil {
				return 0, err
			}
			if n := resourceCount(resource); n > 0 {
				hourly += monthlyToHourly(monthly / float64(n))
			}
		}

		// route53_health_check's Route53HealthCheckOptionalFeatures (a real
		// count of HTTPS/string-matching/fast-interval/latency-measurement
		// features actually declared — see model.Resource's doc comment)
		// each add their own real, separate $1/mo AWS-endpoint surcharge on
		// top of the flat base rate above, not a single flat "any optional
		// feature" charge.
		//
		// A health check of an endpoint outside AWS (usage file endpoint:
		// non_aws) has its own, higher rates for both.
		if lookupType == "route53_health_check" {
			optionKey := "route53_health_check_option"
			if resource.Route53HealthCheckEndpoint == "non_aws" {
				base, ok := p.resourceHourly["route53_health_check_nonaws"]
				if !ok {
					return 0, unpricedf("no Route 53 non-AWS-endpoint health check price available")
				}
				hourly = base
				optionKey = "route53_health_check_option_nonaws"
			}
			if resource.Route53HealthCheckOptionalFeatures > 0 {
				option, ok := p.resourceHourly[optionKey]
				if !ok {
					return 0, unpricedf("no Route 53 health check optional-feature price available")
				}
				hourly += float64(resource.Route53HealthCheckOptionalFeatures) * option
			}
		}

		// waf_web_acl's WAFRuleCount (a real count of declared "rule"
		// blocks/Rules/rules — see model.Resource's doc comment) each add
		// their own real, separate $1/mo AWS surcharge on top of the flat
		// per-Web-ACL fee above, not folded into it.
		if lookupType == "waf_web_acl" && resource.WAFRuleCount > 0 {
			hourly += float64(resource.WAFRuleCount) * p.resourceHourly["waf_web_acl_rule"]
		}

		// cloudwan_core_network bills per real regional edge location, not a
		// single flat fee — the generic resourceHourly lookup above already
		// applied one edge's rate, so scale it by the resource's real,
		// cross-referenced CloudWANCoreNetworkEdges count (see its doc
		// comment); an unresolved count (0, no IaC parser could determine
		// it) falls back to AWS's own single-region default of 1 edge.
		if lookupType == "cloudwan_core_network" {
			edges := resource.CloudWANCoreNetworkEdges
			if edges < 1 {
				edges = 1
			}
			hourly *= float64(edges)
		}

		// acm_certificate is free by default (no resourceHourly entry, same
		// as VPC/subnet/security_group) — the real surcharge only exists
		// per exportable domain name declared, split standard-vs-wildcard
		// since AWS charges a different real rate for each. See
		// model.Resource.ACMCertificateWildcardDomains/
		// ACMCertificateStandardDomains' doc comment for how these are
		// computed at parse time. Uses the two-value map form rather than a
		// bare lookup (which would silently default to $0) because a real
		// region can have the whole "ACM" bulk service code missing
		// entirely (confirmed: me-central-2, whose bulk price list is
		// broadly sparse) — only erroring when the resource actually has a
		// domain in the affected category, so a normal non-exported
		// certificate stays correctly free everywhere.
		if lookupType == "acm_certificate" {
			if resource.ACMCertificateWildcardDomains > 0 {
				rate, ok := p.resourceHourly["acm_certificate_export_wildcard"]
				if !ok {
					return 0, unpricedf("AWS does not publish a public-certificate export rate for wildcard domains in this region")
				}
				hourly += float64(resource.ACMCertificateWildcardDomains) * rate
			}
			if resource.ACMCertificateStandardDomains > 0 {
				rate, ok := p.resourceHourly["acm_certificate_export_standard"]
				if !ok {
					return 0, unpricedf("AWS does not publish a public-certificate export rate for standard domains in this region")
				}
				hourly += float64(resource.ACMCertificateStandardDomains) * rate
			}
		}
	}

	if resource.MultiAZ && (resource.Type == "rds" || resource.Type == "rds_cluster") && !multiAZDBCluster {
		// multiAZDBCluster is excluded: its compute rate above is already the
		// bundled whole-cluster "Multi-AZ (readable standbys)" price — applying
		// the per-instance Multi-AZ multiplier on top would double-count the
		// premium.
		if multiplier := p.rdsMultiAZMultiplierFor(resource); multiplier > 0 {
			hourly *= multiplier
		}
	}

	// RDS / Aurora / ElastiCache Extended Support: its own per-vCPU (per-ACU,
	// per-node) charge, added after the Multi-AZ multiplier because it counts
	// the standby itself (see db_extended_support.go).
	if es, err := p.dbExtendedSupportHourly(resource, multiAZDBCluster); err != nil {
		return 0, err
	} else {
		hourly += es
	}

	// RDS's real per-GB database storage rate (see
	// pkg/pricing.rdsStoragePerGBMonthPrices' doc comment) is a real,
	// separate SKU from plain EC2 EBS's equivalent volume type -- added
	// here, after the multiAZMultiplier above, for the same reason as the
	// IOPS/Throughput surcharge just below: multiAZMultiplier only models
	// the real Multi-AZ premium on the instance-class compute rate (a ratio
	// that varies by engine/edition, e.g. SQL Server), which would apply
	// the WRONG multiplier to storage if this were priced inside the
	// switch's "rds" case instead -- storage's real Multi-AZ premium is a
	// clean, uniform 2x, selected directly via resource.MultiAZ below. Only
	// "rds" (aws_db_instance) ever carries resource.SizeGB populated this
	// way -- rds_cluster/rds_cluster_instance never do (Aurora bills
	// storage via AuroraStorageGB above instead), so this only ever fires
	// for a plain RDS instance.
	if resource.Type == "rds" && resource.SizeGB > 0 {
		rdsStorageRates := p.rdsStorageSingleAZPerGBMonth
		if resource.MultiAZ {
			rdsStorageRates = p.rdsStorageMultiAZPerGBMonth
		}
		monthlyPerGB, ok := rdsStorageRates[strings.ToLower(resource.VolumeType)]
		if !ok && len(rdsStorageRates) == 0 {
			// Falls back to the old EBS-reuse rate when the catalog doesn't
			// have RDS's own real storage rates yet (e.g. before a regen
			// picks up pkg/pricing.rdsStoragePerGBMonthPrices) -- never a
			// regression from before that fetcher existed, only an
			// improvement once the real declared rate is known, same
			// posture as every other "real rate when known, same old
			// fallback otherwise" field in this catalog (FSx's SizeGB
			// handling above is the same shape). When the region has RDS
			// rates but not this type, AWS doesn't sell it there (ap-east-2
			// has no magnetic storage): unpriced, never an EBS rate.
			monthlyPerGB, ok = p.ebsMonthlyPerGB[strings.ToLower(resource.VolumeType)]
			if !ok {
				return 0, unpricedf("unknown rds storage type %q", resource.VolumeType)
			}
		}
		if !ok {
			return 0, rdsStorageUnpriced(resource.VolumeType)
		}
		hourly += monthlyToHourly(monthlyPerGB * float64(resource.SizeGB))
	}

	// RDS's real Provisioned IOPS/throughput rates are separate SKUs from
	// plain EC2 EBS's equivalent (see
	// pkg/pricing.rdsProvisionedIOPSThroughputPrices' doc comment) -- added
	// here, after the multiAZMultiplier above, rather than inside the
	// switch's "rds" case, specifically so multiAZMultiplier (which only
	// models the real Multi-AZ premium on the instance-class rate) doesn't
	// also multiply this already-Multi-AZ-rate-selected surcharge a second
	// time. Only "rds" (aws_db_instance) ever carries resource.IOPS/
	// Throughput populated this way -- rds_cluster/rds_cluster_instance
	// never do (Aurora bills storage at the cluster level, not per-IOPS),
	// so this only ever fires for a plain RDS instance.
	// Declared IOPS/throughput minus gp3's free baseline (see
	// storage_baseline.go): what AWS bills.
	rdsIOPS := billedRDSIOPS(resource.Engine, resource.VolumeType, resource.SizeGB, resource.IOPS)
	rdsThroughput := billedRDSThroughput(resource.Engine, resource.VolumeType, resource.SizeGB, resource.Throughput)
	if resource.Type == "rds" && (rdsIOPS > 0 || rdsThroughput > 0) {
		deployment := "single-az"
		if resource.MultiAZ {
			deployment = "multi-az"
		}
		var iopsRates, throughputRates map[string]float64
		switch strings.ToLower(resource.VolumeType) {
		case "gp3":
			iopsRates, throughputRates = p.rdsGP3IOPSPricePerUnitMonthly, p.rdsGP3ThroughputPricePerMBpsMonthly
		case "io1":
			iopsRates = p.rdsIO1IOPSPricePerUnitMonthly
		case "io2":
			iopsRates = p.rdsIO2IOPSPricePerUnitMonthly
		}
		if rdsIOPS > 0 {
			rate, ok := iopsRates[deployment]
			if !ok {
				return 0, unpricedf("no RDS provisioned IOPS price available for %q (%s)", resource.VolumeType, deployment)
			}
			hourly += monthlyToHourly(float64(rdsIOPS) * rate)
		}
		if rdsThroughput > 0 {
			rate, ok := throughputRates[deployment]
			if !ok {
				return 0, unpricedf("no RDS provisioned throughput price available for %q (%s)", resource.VolumeType, deployment)
			}
			hourly += monthlyToHourly(rdsThroughput * rate)
		}
	}

	// Non-Aurora Multi-AZ DB cluster storage / provisioned IOPS / throughput.
	// Every one of these dimensions bills at exactly 3x the Single-AZ RDS rate
	// (confirmed against the real AmazonRDS us-east-1 bulk file across every
	// volume type: gp3 storage $0.345 vs $0.115, io1/io2 storage $0.375 vs
	// $0.125, gp3 IOPS $0.06 vs $0.02, io1/io2 IOPS $0.30 vs $0.10, gp3
	// throughput $0.24 vs $0.08) — the whole storage volume is replicated
	// across all three cluster instances. The 3x structural ratio (vs regular
	// Multi-AZ's 2x) is an AWS pricing-model constant, not a per-region rate,
	// so it reuses the already-fetched Single-AZ rate maps rather than a
	// fourth set of fetchers. Priced here rather than in the "rds" blocks
	// above so their "only ever an aws_db_instance" invariant stays intact.
	if multiAZDBCluster {
		const multiAZClusterStorageFactor = 3.0
		vt := strings.ToLower(resource.VolumeType)
		if resource.SizeGB > 0 {
			perGB, ok := p.rdsStorageSingleAZPerGBMonth[vt]
			if !ok && len(p.rdsStorageSingleAZPerGBMonth) == 0 {
				// Same rule as the plain instance above: EBS only for a
				// catalog with no RDS storage rates in the region at all.
				perGB, ok = p.ebsMonthlyPerGB[vt]
			}
			if !ok && len(p.rdsStorageSingleAZPerGBMonth) > 0 {
				return 0, rdsStorageUnpriced(resource.VolumeType)
			}
			if !ok {
				return 0, unpricedf("unknown rds Multi-AZ DB cluster storage type %q", resource.VolumeType)
			}
			hourly += monthlyToHourly(multiAZClusterStorageFactor * perGB * float64(resource.SizeGB))
		}
		if rdsIOPS > 0 {
			var rate float64
			var ok bool
			switch vt {
			case "gp3":
				rate, ok = p.rdsGP3IOPSPricePerUnitMonthly["single-az"]
			case "io1":
				rate, ok = p.rdsIO1IOPSPricePerUnitMonthly["single-az"]
			case "io2":
				rate, ok = p.rdsIO2IOPSPricePerUnitMonthly["single-az"]
			}
			if !ok {
				return 0, unpricedf("no RDS Multi-AZ DB cluster provisioned IOPS price available for %q", resource.VolumeType)
			}
			hourly += monthlyToHourly(multiAZClusterStorageFactor * float64(rdsIOPS) * rate)
		}
		if rdsThroughput > 0 {
			if rate, ok := p.rdsGP3ThroughputPricePerMBpsMonthly["single-az"]; ok {
				hourly += monthlyToHourly(multiAZClusterStorageFactor * rdsThroughput * rate)
			}
		}
	}

	if resource.Type != "rds" && !multiAZDBCluster {
		// "rds" already priced its own IOPS/Throughput above at RDS's real,
		// separate rate -- reusing the generic EC2-EBS rate here would
		// double-charge it at the wrong price. A Multi-AZ DB cluster
		// (rds_cluster, so not caught by the "rds" check) is the same story:
		// the multiAZDBCluster block just above already added its IOPS and
		// throughput at the 3x-Single-AZ RDS rate, so it must be excluded
		// here too -- otherwise a provisioned-IOPS cluster gets a second,
		// phantom IOPS charge at the generic io1 rate (~+$0.065/IOPS-month,
		// e.g. +$780/mo on a 12,000-IOPS io1 cluster) plus a duplicate gp3
		// throughput charge. Every sibling post-switch block that must skip
		// this variant is guarded the same way (see the Multi-AZ multiplier
		// block above).
		//
		// The per-IOPS rate is volume-type-specific: io1 is a single flat
		// rate (p.iopsPricePerUnitMonthly, fetched from io1's own SKU); gp3
		// has its own SKU ~13x cheaper (p.ebsGP3IOPSPricePerUnitMonthly),
		// billed only on the excess above the free 3,000 baseline that
		// billedEBSIOPS subtracts here (storage_baseline.go); io2 bills in three
		// graduated brackets (ebsIO2IOPSMonthly). resource.IOPS is 0 for
		// gp2/st1/sc1 (no separately billed IOPS dimension), so those fall
		// through the switch harmlessly.
		ebsIOPS := billedEBSIOPS(resource.VolumeType, resource.IOPS)
		switch strings.ToLower(resource.VolumeType) {
		case "gp3":
			rate := p.ebsGP3IOPSPricePerUnitMonthly
			if rate == 0 {
				// Pre-regen fallback: before the catalog carries gp3's own
				// IOPS SKU, keep the old (over-)estimate rather than drop the
				// charge entirely -- same "real rate when known, old
				// fallback otherwise" posture as the RDS storage block above.
				rate = p.iopsPricePerUnitMonthly
			}
			hourly += monthlyToHourly(float64(ebsIOPS) * rate)
		case "io2":
			hourly += monthlyToHourly(p.ebsIO2IOPSMonthly(ebsIOPS))
		default:
			hourly += monthlyToHourly(float64(ebsIOPS) * p.iopsPricePerUnitMonthly)
		}
		hourly += monthlyToHourly(billedEBSThroughput(resource.VolumeType, resource.Throughput) * p.throughputPricePerMBpsMonthly)
	}
	hourly += monthlyToHourly(float64(resource.SnapshotSize) * p.snapshotSizePricePerGBMonthly)
	hourly += monthlyToHourly(p.dataOutMonthly(resource.DataOutGB))
	hourly += monthlyToHourly(resource.DataInGB * p.dataInPricePerGB)
	hourly += monthlyToHourly(float64(resource.RetentionDays) * p.retentionPricePerDayMonthly)

	if strings.EqualFold(resource.Type, "nat_gateway") {
		hourly += monthlyToHourly(resource.NATDataGB * p.natDataPricePerGB)
	}
	if strings.EqualFold(resource.Type, "transit_gateway") {
		hourly += monthlyToHourly(resource.TGWDataGB * p.transitGatewayDataPricePerGB)
	}
	if strings.EqualFold(resource.Type, "cloudwan_vpc_attachment") {
		hourly += monthlyToHourly(resource.CloudWANDataGB * p.cloudWANVPCDataPricePerGB)
	}
	if strings.EqualFold(resource.Type, "cloudwan_s2s_vpn_attachment") {
		hourly += monthlyToHourly(resource.CloudWANDataGB * p.cloudWANS2SVPNDataPricePerGB)
	}
	// cross_az_data_transfer is the synthetic node --flow-logs injects for the
	// whole infrastructure's measured cross-AZ / inter-AZ regional transfer
	// (both directions already summed into CrossAZDataGB by
	// usage.FetchCrossAZDataTransfer — see CrossAZDataPricePerGB's doc
	// comment). No IaC parser ever emits this type; a resource of any other
	// type carrying CrossAZDataGB (there is none today) is intentionally not
	// priced here.
	if strings.EqualFold(resource.Type, "cross_az_data_transfer") {
		hourly += monthlyToHourly(resource.CrossAZDataGB * p.crossAZDataPricePerGB)
	}
	// igw_internet_egress is the synthetic node --flow-logs injects for the
	// whole infrastructure's measured direct-to-internet egress (public-subnet
	// instances reaching an Internet Gateway without a NAT hop). Priced against
	// the same tiered egress ladder as any resource's DataOutGB — but on its
	// own node so the disclosure line stays clean. Billed one direction only
	// (the measurement already counts only the egress half).
	if strings.EqualFold(resource.Type, "igw_internet_egress") {
		hourly += monthlyToHourly(p.dataOutMonthly(resource.IGWEgressGB))
	}
	// inter_region_egress is the synthetic node --flow-logs injects for the
	// whole infrastructure's measured egress to other AWS regions, priced per
	// destination region (rates differ by pair). A destination with no rate in
	// the catalog is left unpriced here and disclosed by the caller — never
	// charged at a guessed rate. Billed one direction only.
	if strings.EqualFold(resource.Type, "inter_region_egress") {
		var monthly float64
		for dstRegion, gb := range resource.InterRegionEgressByRegionGB {
			if rate, ok := p.interRegionDataOutPerGB[dstRegion]; ok {
				monthly += gb * rate
			}
		}
		hourly += monthlyToHourly(monthly)
	}

	hourly += monthlyToHourly(float64(resource.ElasticIPs+resource.PublicIPv4Count) * p.elasticIPsPriceMonthly)

	if resource.BackupDays > 0 && (resource.Type == "rds" || resource.Type == "rds_cluster" || resource.Type == "docdb_cluster") {
		// AWS includes automated-backup storage free up to 100% of the DB's
		// own provisioned/used storage while the instance is live, and bills
		// only the excess -- per GB-month, NOT multiplied by retention days
		// (snapshots are incremental, not N independent full-size copies).
		// So without a real BackupStorage figure (backup_storage_gb, a
		// --usage/--scenario input) above that free allocation, there is
		// nothing to charge -- pricing it as days*full-size was a large
		// phantom charge (e.g. a 500 GB / 30-day RDS instance showed ~$47/mo
		// of backup storage that AWS actually bills at $0).
		freeGB := float64(resource.SizeGB)
		if resource.AuroraStorageGB > freeGB {
			freeGB = resource.AuroraStorageGB
		}
		if excessGB := resource.BackupStorage - freeGB; excessGB > 0 {
			// docdb_cluster bills backup storage at its own real, separate
			// rate (docdbBackupRetentionPricePerGBDay) — a genuinely
			// different SKU from RDS's (see
			// DocDBBackupRetentionPricePerGBDay's doc comment). Both are
			// stored per-GB-day; convert to per-GB-month on the same
			// 730-hour basis the rest of the catalog uses.
			perGBDay := p.rdsBackupRetentionPricePerGBDay
			if resource.Type == "docdb_cluster" {
				perGBDay = p.docdbBackupRetentionPricePerGBDay
			}
			perGBMonth := perGBDay * (HoursPerMonth / 24.0)
			hourly += monthlyToHourly(perGBMonth * excessGB)
		}
	}

	if strings.EqualFold(resource.Type, "dynamodb_table") {
		mode := strings.ToLower(strings.TrimSpace(resource.DynamoMode))
		if mode == "" {
			mode = "provisioned"
		}
		if mode != "provisioned" && mode != "on-demand" {
			return 0, i18n.Errorf("invalid dynamo-mode %q (allowed: provisioned|on-demand)", resource.DynamoMode)
		}

		if mode == "provisioned" {
			if resource.DynamoRCU > 0 || resource.DynamoWCU > 0 || resource.DynamoGSIRCU > 0 || resource.DynamoGSIWCU > 0 {
				// Standard-Infrequent-Access has its own per-unit rates (AWS
				// groups DDB-ReadUnitsIA/WriteUnitsIA/ReplicatedWriteUnitsIA),
				// not a fixed ratio of Standard's (the fixed 1.25 this used was
				// off by up to 2% and the same in every region; 2026-12-02).
				rcuRate, wcuRate, rwcuRate := p.dynamoRCUPricePerUnitMonthly, p.dynamoWCUPricePerUnitMonthly, p.dynamoRWCUPricePerUnitMonthly
				switch dynamoTableClass(resource.TableClass) {
				case "standard":
				case "standard-infrequent-access":
					if p.dynamoIARCUPricePerUnitMonthly <= 0 || p.dynamoIAWCUPricePerUnitMonthly <= 0 {
						return 0, unpricedf("no Standard-Infrequent-Access capacity rate for DynamoDB in this region")
					}
					rcuRate, wcuRate, rwcuRate = p.dynamoIARCUPricePerUnitMonthly, p.dynamoIAWCUPricePerUnitMonthly, p.dynamoIARWCUPricePerUnitMonthly
					if resource.DynamoReplicaCount > 0 && rwcuRate <= 0 {
						return 0, unpricedf("no Standard-Infrequent-Access replicated write rate for DynamoDB in this region")
					}
				default:
					return 0, unpricedf("unsupported dynamo table-class %q", resource.TableClass)
				}
				hourly += monthlyToHourly(float64(resource.DynamoRCU) * rcuRate)
				hourly += monthlyToHourly(float64(resource.DynamoWCU) * wcuRate)
				// GSIs are billed on top of the table's own RCU/WCU, at the same
				// per-unit rate and table class — not instead of it (see
				// model.Resource.DynamoGSIRCU/DynamoGSIWCU's doc comment).
				hourly += monthlyToHourly(float64(resource.DynamoGSIRCU) * rcuRate)
				hourly += monthlyToHourly(float64(resource.DynamoGSIWCU) * wcuRate)
				// Global Tables: each replica region bills the table's own WCU
				// again as replicated write capacity units (rWCU) — a replica
				// has no independent WCU of its own (AWS's real Global Tables
				// V2 model: every replica processes the same writes as the
				// origin), so this reuses resource.DynamoWCU rather than a
				// separate per-replica figure. Not billed instead of the base
				// WCU above — on top of it, once per replica region.
				hourly += monthlyToHourly(float64(resource.DynamoWCU) * float64(resource.DynamoReplicaCount) * rwcuRate)
			} else if price, ok := p.resourceHourly["dynamodb_table"]; ok {
				// No real provisioned capacity declared at all (a plan not
				// yet applied, or hand-written config that omitted it) --
				// fall back to the flat assumed-baseline heuristic, same
				// posture as every other usage-based type in this catalog.
				hourly += price
			}
		} else if onDemandMonthly, ok := p.UsageBasedMonthly(resource); ok {
			hourly += monthlyToHourly(onDemandMonthly)
		} else if read, write, ok := p.dynamoOnDemandRates(resource.TableClass); ok {
			// No real request-unit data: an on-demand table bills per
			// request, so assume a modest request volume at the real
			// per-request-unit rates (disclosed by assumedVolumeInfo) —
			// not the provisioned 5 RCU/5 WCU baseline below, a capacity
			// an on-demand table doesn't have (found with the FinanzasRosa
			// examples: $2.85/month for an idle on-demand table).
			hourly += monthlyToHourly(AssumedMonthlyRequests*read + AssumedMonthlyRequests*write)
		} else if price, ok := p.resourceHourly["dynamodb_table"]; ok {
			// No real consumed request-unit data available (no --usage file,
			// no --with-usage) -- same flat-baseline fallback as provisioned
			// mode above, which is exactly what this on-demand table always
			// silently got before UsageBasedMonthly learned to price it for
			// real.
			hourly += price
		}

		// Table storage: only from a declared stored amount (usage file
		// monthly_stored_gb; no IaC attribute states it), priced on AWS's
		// own ladder for the table's class, at list price (Standard's first
		// 25 GB-month at $0 is the per-account free tier; see
		// listPriceTiers).
		if resource.StoredGB > 0 {
			if tiers, ok := p.dynamoStorageTiers[dynamoTableClass(resource.TableClass)]; ok {
				hourly += monthlyToHourly(tieredAmount(listPriceTiers(tiers, 0), resource.StoredGB))
			} else {
				devLogZero(resource, "no DynamoDB storage rate for this table class in the catalog")
			}
		}

		// DynamoDB Streams: a real, separate per-read-request-unit rate
		// (GetRecords API, usagetype "Streams-Requests"), at list price:
		// AWS's 2.5M-request monthly allowance is per account and isn't
		// subtracted (see listPriceTiers). Only ever computed from a real
		// declared/measured DynamoDBStreamReadRequestUnits (a --usage file,
		// see its doc comment) -- zero (no override) adds nothing, same "no
		// guess" posture as every other usage-based field in this catalog.
		if resource.DynamoDBStreamEnabled && resource.DynamoDBStreamReadRequestUnits > 0 {
			if rate, ok := p.usageBasedPerUnitRates["dynamodb_table_streams"]; ok {
				hourly += monthlyToHourly(resource.DynamoDBStreamReadRequestUnits * rate)
			}
		}
	}

	// EKS Extended Support: a real flat per-cluster-hour surcharge, only
	// added when upgrade_policy.support_type is EXPLICITLY declared
	// "EXTENDED" -- see model.Resource.EKSUpgradePolicySupportType's doc
	// comment for why this doesn't try to infer extended-support status
	// from the cluster's Kubernetes version.
	if strings.EqualFold(resource.Type, "eks_cluster") && strings.EqualFold(strings.TrimSpace(resource.EKSUpgradePolicySupportType), "EXTENDED") {
		if rate, ok := p.resourceHourly["eks_extended_support"]; ok {
			hourly += rate
		}
	}

	// Lambda SnapStart's Cached tier bills a real, separate GB-second
	// surcharge, continuous like Provisioned Concurrency's own GB-second
	// charge above -- see model.Resource.LambdaSnapStartApplyOn's doc
	// comment. Uses this function's own real LambdaMemoryMB (always
	// declared, no assumed floor needed) rather than an assumed baseline.
	if strings.EqualFold(resource.Type, "lambda_function") && strings.EqualFold(strings.TrimSpace(resource.LambdaSnapStartApplyOn), "PublishedVersions") {
		if rate, ok := p.usageBasedPerUnitRates["lambda_snapstart_cached"]; ok && rate > 0 {
			memoryGB := AssumedLambdaMemoryGB
			if resource.LambdaMemoryMB > 0 {
				memoryGB = float64(resource.LambdaMemoryMB) / 1024.0
			}
			const secondsPerHour = 3600.0
			hourly += memoryGB * secondsPerHour * rate
		}
	}

	// CloudFront Origin Shield: a real, separate per-request surcharge
	// (usagetype "Requests-OriginShield"), only added when at least one
	// origin has origin_shield.enabled and a real declared/measured
	// CloudFrontOriginShieldRequests volume exists (a --usage file, see
	// its doc comment) -- zero (no override) adds nothing.
	if strings.EqualFold(resource.Type, "cloudfront_distribution") && resource.CloudFrontOriginShieldEnabled && resource.CloudFrontOriginShieldRequests > 0 {
		if rate, ok := p.usageBasedPerUnitRates["cloudfront_origin_shield"]; ok {
			hourly += monthlyToHourly(resource.CloudFrontOriginShieldRequests * rate)
		}
	}

	// S3 Replication Time Control: a real, separate $/GB surcharge
	// (usagetype "S3RTC-Out-Bytes"), confirmed uniform across every real
	// region pair sampled in the bulk offer file -- see
	// model.Resource.S3ReplicationEnabled's doc comment for why plain
	// (non-RTC) replication data transfer stays unpriced. Only ever
	// computed from a real declared/measured S3ReplicatedGB (a --usage
	// file) -- zero adds nothing.
	if strings.EqualFold(resource.Type, "s3_bucket_replication") && resource.S3ReplicationTimeControlEnabled && resource.S3ReplicatedGB > 0 {
		if rate, ok := p.usageBasedPerUnitRates["s3_replication_rtc"]; ok {
			hourly += monthlyToHourly(resource.S3ReplicatedGB * rate)
		}
	}

	// Amazon Managed Service for Apache Flink allocates 50 GB of running
	// application storage per KPU (usagetype "RunningApplicationStorage",
	// $0.10/GB-month) — a real, separate charge on top of the per-KPU-hour
	// compute rate. resource.Count is the app's real KPU count (processing
	// + orchestration) set by the parser only for Flink apps; the 50 GB is
	// per-KPU, so this per-KPU storage figure is scaled by the same Count
	// via the trailing resourceCount multiplier. SQL/Studio apps (Count 0)
	// and any catalog without the rate add nothing.
	if strings.EqualFold(resource.Type, "kinesis_analytics_application") && resource.Count > 0 && p.kinesisAnalyticsRunningStorageGBMonthly > 0 {
		const runningStorageGBPerKPU = 50.0
		hourly += monthlyToHourly(runningStorageGBPerKPU * p.kinesisAnalyticsRunningStorageGBMonthly)
	}

	hourly *= float64(resourceCount(resource))

	// --price-overrides: a flat, negotiated-discount multiplier applied
	// last, after every other per-type calculation above — the one place
	// in this whole switch a discount needs to be threaded through, since
	// every case already funnels into this single return. See
	// ApplyPriceOverrides/pkg/priceoverrides.
	// A live Spot quote is already what this account pays: only the rest of
	// the resource (its volume, its address) takes the discount.
	spot := liveSpotHourly * float64(resourceCount(resource))
	hourly = p.discounted(resource.Type, hourly-spot) + spot

	// A type no rate table knows, that nothing above priced either: only a
	// type confirmed to carry no AWS charge is a real $0. Anything else is
	// reported as not priced instead of a bare $0 that reads as "free"
	// (found with the FinanzasRosa examples: a Cloud Map namespace's Route
	// 53 hosted zone, Cognito, Amplify and others showed as "(free)").
	if noBaseRate != "" && hourly == 0 && !IsFreeResourceType(noBaseRate) {
		// Shown as "(free)" like any $0 resource; the development log
		// records that it's $0 because the catalog has no rate for it.
		devLogNoRate(resource, noBaseRate)
	}

	return hourly, nil
}

// EffectiveCount is the number of units resource is priced at (see
// resourceCount): what a relative what-if (--count +2) starts from.
func EffectiveCount(resource model.Resource) int { return resourceCount(resource) }

// resourceCount is the "how many of this resource" multiplier HourlyRate and
// ReservedSavingsHourly both apply: an explicit count (Terraform count/
// for_each, or a resolved desired_capacity/desired_size), falling back to an
// ASG/node group's min_size when no explicit count is known, defaulting to 1.
func resourceCount(resource model.Resource) int {
	switch {
	case resource.DesiredZero:
		// An ASG/node group whose desired_capacity/desired_size was
		// explicitly declared as 0 (a deliberate scale-to-zero, not an
		// unset field) genuinely runs 0 instances right now -- must win
		// over the AutoScalingMin/Max fallback below, or a scaled-down
		// fleet gets silently priced as if it were running at max_size.
		return 0
	case resource.Count > 0:
		return resource.Count
	case resource.AutoScalingMin > 0:
		// AWS's own rule (CreateAutoScalingGroup API reference): "If you do
		// not specify a desired capacity, the default is the minimum size
		// of the group." A brand-new ASG/node group in a plan hasn't had
		// desired_capacity resolved yet, so price the fleet at what it
		// actually launches -- min_size -- not max_size. (A refreshed
		// state/plan carries the real running count in Count and never
		// reaches here.)
		return resource.AutoScalingMin
	case resource.AutoScalingMax > 0:
		// Reached only in the ASG/node-group fallback branch (min_size and
		// max_size were read because desired_capacity didn't resolve) with
		// min_size == 0. min_size is Required in every real IaC schema
		// (terraform-provider-aws, the CloudFormation registry, pulumi-aws),
		// so this is an explicit `min_size = 0` -- a valid, common
		// scale-from-zero fleet that launches 0 instances on apply (AWS's
		// "desired defaults to min_size" rule above), not a fleet running at
		// max_size. Pricing it at max_size was a large phantom overcharge
		// (round 31 fixed max->min but left this min==0 corner at max_size).
		// A real scaling policy may later scale it out, but at plan time 0
		// is the honest "what will actually be running", the same posture
		// the min_size and DesiredZero branches take.
		return 0
	default:
		return 1
	}
}

// canaryRateExpressionPattern matches CloudWatch Synthetics' real
// "rate(<value> <unit>)" schedule syntax -- confirmed against AWS's own
// Synthetics canary scheduling docs (the only two supported units are
// minute(s) and hour(s); "rate(1 minute)"/"rate(5 minutes)"/"rate(1 hour)"
// are all real, valid forms). Case-insensitive since neither Terraform,
// CloudFormation, nor Pulumi validates the casing of this plain string
// attribute client-side.
var canaryRateExpressionPattern = regexp.MustCompile(`(?i)^rate\(\s*([0-9]+(?:\.[0-9]+)?)\s*(minute|minutes|hour|hours)\s*\)$`)

// canaryRunsPerMonth converts a "synthetics_canary" resource's real
// declared schedule.expression into a real runs/month figure. Only
// "rate(N minute|minutes|hour|hours)" is supported (converted using this
// codebase's existing HoursPerMonth constant, e.g. "rate(5 minutes)" ->
// (730*60)/5 runs/month, "rate(1 hour)" -> 730/1 runs/month) --
// "cron(...)" expressions are deliberately NOT estimated: a cron schedule's
// real run frequency depends entirely on the specific fields declared
// (every minute vs. once a day vs. once a month all use the same
// "cron(...)" wrapper), and guessing a plausible-sounding generic frequency
// would risk a confidently wrong number rather than an honest gap -- this
// codebase's standing "never guess" rule (see e.g. Kinesis Video Streams'
// GetMedia consumption, deliberately left unmodeled for the same reason).
// A malformed or unrecognized expression string gets the same unpriced
// treatment, not a silent $0 or an assumed default frequency.
func canaryRunsPerMonth(expression string) (float64, error) {
	expr := strings.TrimSpace(expression)
	if expr == "" {
		return 0, unpricedf("synthetics_canary resource missing schedule.expression")
	}
	if strings.HasPrefix(strings.ToLower(expr), "cron(") {
		return 0, unpricedf("synthetics_canary schedule expression %q uses cron(...), which has no derivable fixed run frequency -- not estimated", expr)
	}
	m := canaryRateExpressionPattern.FindStringSubmatch(expr)
	if m == nil {
		return 0, unpricedf("synthetics_canary schedule expression %q is not a recognized rate(...) or cron(...) expression", expr)
	}
	value, err := strconv.ParseFloat(m[1], 64)
	if err != nil || value <= 0 {
		return 0, unpricedf("synthetics_canary schedule expression %q has an invalid rate value", expr)
	}
	unit := strings.ToLower(m[2])
	switch unit {
	case "minute", "minutes":
		return (HoursPerMonth * 60) / value, nil
	case "hour", "hours":
		return HoursPerMonth / value, nil
	default:
		// Unreachable given the pattern's own capture group, kept as an
		// explicit case rather than falling through to a silent default.
		return 0, unpricedf("synthetics_canary schedule expression %q has an unsupported rate unit %q", expr, unit)
	}
}

// rdsInstanceHourlyFor returns the real on-demand hourly rate for resource's
// declared InstanceType: RDS Custom's own real per-engine rate
// (rdsCustomInstanceHourly, keyed by resource.Engine alone — see
// RegionalPrices.RDSCustomInstanceHourly's doc comment for why) when
// resource is an "rds" (aws_db_instance) with a real declared "custom-*"
// engine prefix (the same signal AWS's own docs use to identify RDS
// Custom — confirmed against the real Terraform/CFN/Pulumi schemas that a
// "custom-*" engine string is always present, unlike the Optional
// custom_iam_instance_profile attribute, whose absence from a resolved
// plan/template can't be relied on the same way), then the per-engine/
// edition rate (rdsInstanceHourlyByEngine, keyed by
// model.RDSEngineLicenseKey(Engine, LicenseModel) — see RegionalPrices.
// RDSInstanceHourlyByEngine's doc comment for which combinations this
// covers) when resource is a non-Custom "rds" with a matching entry,
// otherwise the flat rdsInstanceHourly table every engine used to get
// unconditionally (still correct for MySQL itself, and the only real data
// available for "rds_cluster_instance"/Aurora, whose real databaseEngine
// values — "Aurora MySQL"/"Aurora PostgreSQL" — are deliberately not in the
// per-engine table at all, so this never mismatches Aurora against a
// plain-engine rate). ok is false only when none of the three tables has a
// price for this instance class at all, same "genuinely unpriced" signal
// HourlyRate's caller already expects.
func (p *PriceCatalog) rdsInstanceHourlyFor(resource model.Resource) (float64, bool) {
	if resource.Type == "rds" {
		engine := strings.ToLower(strings.TrimSpace(resource.Engine))
		if strings.HasPrefix(engine, "custom-") {
			if byEngine, ok := p.rdsCustomInstanceHourly[engine]; ok {
				if price, ok := byEngine[strings.ToLower(resource.InstanceType)]; ok {
					return price, true
				}
			}
		}
		key := model.RDSEngineLicenseKey(resource.Engine, resource.LicenseModel)
		if byEngine, ok := p.rdsInstanceHourlyByEngine[key]; ok {
			if price, ok := byEngine[strings.ToLower(resource.InstanceType)]; ok {
				return price, true
			}
		}
	}
	if resource.Type == "rds_cluster_instance" {
		// Provisioned Aurora's per-node compute rate is genuinely its own
		// (~1.12-1.21x a plain RDS instance of the same class), and
		// I/O-Optimized (owning cluster storage_type "aurora-iopt1", carried
		// here as ClusterStorageType) is a uniform +30% on top. Fall through
		// to the RDS-MySQL table below only when the class isn't in these
		// maps (a catalog written before round 44's fetcher, or a class AWS
		// doesn't sell for Aurora).
		if price, found, decided := p.auroraInstanceHourlyFor(resource); decided {
			return price, found
		}
	}
	price, ok := p.rdsInstanceHourly[strings.ToLower(resource.InstanceType)]
	return price, ok
}

// auroraInstanceHourlyFor picks a provisioned Aurora instance's rate from
// its engine's own table (Aurora MySQL and Aurora PostgreSQL are priced
// differently for some classes). decided is false only for a catalog with
// no Aurora rates at all (written before they were fetched), where the
// caller falls back to the RDS table as before. With the engine unknown,
// a class both engines sell at different prices is not guessed:
// found=false (auroraEngineAmbiguous says why).
func (p *PriceCatalog) auroraInstanceHourlyFor(resource model.Resource) (price float64, found, decided bool) {
	class := strings.ToLower(resource.InstanceType)
	iopt := clusterStorageTypeIsIOOptimized(resource.ClusterStorageType)
	lookup := func(standard, ioOptimized map[string]float64) (float64, bool) {
		if iopt {
			if v, ok := ioOptimized[class]; ok && v > 0 {
				return v, true
			}
		}
		v, ok := standard[class]
		return v, ok && v > 0
	}
	if len(p.auroraInstanceHourly) == 0 && len(p.auroraPGInstanceHourly) == 0 {
		return 0, false, false
	}
	my, myOK := lookup(p.auroraInstanceHourly, p.auroraInstanceHourlyIOOptimized)
	if len(p.auroraPGInstanceHourly) == 0 {
		// A catalog from before the per-engine split: one union table.
		return my, myOK, myOK
	}
	pg, pgOK := lookup(p.auroraPGInstanceHourly, p.auroraPGInstanceHourlyIOOptimized)
	switch auroraEngine(resource.Engine) {
	case "postgresql":
		return pg, pgOK, true
	case "mysql":
		return my, myOK, true
	}
	switch {
	case myOK && pgOK && samePriceCost(my, pg):
		return my, true, true
	case myOK && !pgOK:
		return my, true, true
	case pgOK && !myOK:
		return pg, true, true
	}
	return 0, false, true
}

// auroraReservedHourlyFor is a provisioned Aurora instance's own reserved
// rate, by engine like auroraInstanceHourlyFor. ok is false, so no RI
// savings are shown, for an I/O-Optimized cluster (AWS publishes no
// reserved row for that basis), an unknown engine with different prices,
// or a catalog without Aurora reserved rates: never the RDS for MySQL
// reserved rate, which isn't Aurora's.
func (p *PriceCatalog) auroraReservedHourlyFor(resource model.Resource) (float64, bool) {
	if clusterStorageTypeIsIOOptimized(resource.ClusterStorageType) {
		return 0, false
	}
	class := strings.ToLower(resource.InstanceType)
	my, myOK := p.auroraInstanceReservedHourly[class]
	pg, pgOK := p.auroraPGInstanceReservedHourly[class]
	switch auroraEngine(resource.Engine) {
	case "mysql":
		return my, myOK && my > 0
	case "postgresql":
		return pg, pgOK && pg > 0
	}
	switch {
	case myOK && pgOK && samePriceCost(my, pg):
		return my, my > 0
	case myOK && !pgOK:
		return my, my > 0
	case pgOK && !myOK:
		return pg, pg > 0
	}
	return 0, false
}

// auroraEngine is "mysql", "postgresql" or "" (not declared/unknown).
func auroraEngine(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "aurora-postgresql":
		return "postgresql"
	case "aurora-mysql", "aurora":
		return "mysql"
	}
	return ""
}

// auroraEngineAmbiguous reports a provisioned Aurora instance whose engine
// isn't declared and whose class AWS prices differently for Aurora MySQL
// and Aurora PostgreSQL.
func (p *PriceCatalog) auroraEngineAmbiguous(resource model.Resource) bool {
	if resource.Type != "rds_cluster_instance" || auroraEngine(resource.Engine) != "" || len(p.auroraPGInstanceHourly) == 0 {
		return false
	}
	class := strings.ToLower(resource.InstanceType)
	my, myOK := p.auroraInstanceHourly[class]
	pg, pgOK := p.auroraPGInstanceHourly[class]
	return myOK && pgOK && !samePriceCost(my, pg)
}

func samePriceCost(a, b float64) bool {
	return math.Abs(a-b) <= 1e-9*math.Max(math.Abs(a), math.Abs(b))
}

// clusterStorageTypeIsIOOptimized reports whether a cluster's declared
// storage_type selects the I/O-Optimized rate basis — "iopt1" (DocDB /
// Neptune) or "aurora-iopt1" (Aurora), case-insensitively.
func clusterStorageTypeIsIOOptimized(storageType string) bool {
	s := strings.ToLower(strings.TrimSpace(storageType))
	return s == "iopt1" || s == "aurora-iopt1"
}

// rdsReservedHourlyFor is rdsInstanceHourlyFor's 1yr-no-upfront-Reserved
// counterpart, used by ReservedSavingsHourly so a non-MySQL "rds" engine's
// on-demand and reserved rates are compared against each other (both real,
// both the same engine), not a mismatched MySQL baseline on one or both
// sides.
func (p *PriceCatalog) rdsReservedHourlyFor(resource model.Resource) (float64, bool) {
	if resource.Type == "rds_cluster_instance" {
		return p.auroraReservedHourlyFor(resource)
	}
	if resource.Type == "rds" {
		key := model.RDSEngineLicenseKey(resource.Engine, resource.LicenseModel)
		if byEngine, ok := p.rdsReservedHourlyByEngine[key]; ok {
			if price, ok := byEngine[strings.ToLower(resource.InstanceType)]; ok {
				return price, true
			}
		}
	}
	price, ok := p.rdsReservedHourly[strings.ToLower(resource.InstanceType)]
	return price, ok
}

// rdsMultiAZMultiplierFor returns the real Multi-AZ price multiplier to
// apply for resource: the per-engine/edition rate
// (multiAZMultiplierByEngine, keyed by model.RDSEngineLicenseKey(Engine,
// LicenseModel) — see RegionalPrices.RDSMultiAZMultiplierByEngine's doc
// comment for which combinations this covers) when resource is an "rds"
// (aws_db_instance) with a matching entry, otherwise the flat
// multiAZMultiplier every engine used to get unconditionally. Only "rds"
// ever consults the per-engine table — "rds_cluster"/"rds_cluster_instance"
// (Aurora) has no SQL Server/Oracle edition concept, so it always uses the
// flat fallback, same as before this table existed.
func (p *PriceCatalog) rdsMultiAZMultiplierFor(resource model.Resource) float64 {
	if resource.Type == "rds" {
		key := model.RDSEngineLicenseKey(resource.Engine, resource.LicenseModel)
		if multiplier, ok := p.multiAZMultiplierByEngine[key]; ok && multiplier > 0 {
			return multiplier
		}
	}
	return p.multiAZMultiplier
}

// ReservedSavingsHourly returns the estimated hourly USD savings from
// switching resource's compute rate (EC2 instance type / RDS instance
// class) from on-demand to a 1-year, no-upfront Reserved Instance, scaled
// by the same resourceCount HourlyRate applies. Every other priced
// dimension already folded into HourlyRate — EBS root volume, IOPS,
// backups, data transfer — is left at its on-demand rate, since EC2/RDS
// Reserved Instances only discount compute capacity, not those. ok is false
// when the catalog has no on-demand *and* reserved rate for this resource
// (an unpriced/unsupported instance type, or a resource kind Reserved
// Instances don't apply to) — callers should fall back to an
// unquantified nudge in that case rather than showing a $0 saving as if it
// were a real, confirmed number.
func (p *PriceCatalog) ReservedSavingsHourly(resource model.Resource) (float64, bool) {
	var onDemand, reserved float64
	var ok bool

	switch strings.ToLower(resource.Type) {
	case "ec2":
		if resource.InstanceType == "" || resource.EC2Stopped {
			// A stopped instance has no running compute to reserve --
			// surfacing a Reserved Instance "savings" figure for it would be
			// as misleading as HourlyRate charging it full compute.
			return 0, false
		}
		instanceType := strings.ToLower(resource.InstanceType)
		if onDemand, ok = p.ec2HourlyUSD[instanceType]; !ok {
			return 0, false
		}
		if reserved, ok = p.ec2ReservedHourly[instanceType]; !ok {
			return 0, false
		}
		// The catalog's reserved rates are Linux/UNIX only. Windows/RHEL/
		// SUSE reservations don't discount the license part the way the
		// Linux rate is discounted, so scaling both rates by the OS's
		// on-demand multiplier made up a figure: no figure instead (the
		// callers fall back to an unquantified nudge, or skip).
		if osKey := strings.TrimSpace(strings.ToLower(resource.OS)); resource.OSUnsupported != "" || (osKey != "" && osKey != "linux") {
			return 0, false
		}

	case "rds", "rds_cluster", "rds_cluster_instance":
		// rds_cluster_instance must be listed here too: Aurora's real
		// per-node instance class always lives on that resource, never on
		// the sibling rds_cluster (see HourlyRate's own "rds_cluster" case
		// above) -- without it, ReservedSavingsHourly returned (0, false)
		// unconditionally for every Aurora deployment, so
		// ruleReservedCapacityCandidate's Reserved Instance savings figure
		// never fired for Aurora, only for plain aws_db_instance.
		if resource.InstanceType == "" {
			return 0, false
		}
		if onDemand, ok = p.rdsInstanceHourlyFor(resource); !ok {
			return 0, false
		}
		if reserved, ok = p.rdsReservedHourlyFor(resource); !ok {
			return 0, false
		}
		if resource.MultiAZ {
			if multiplier := p.rdsMultiAZMultiplierFor(resource); multiplier > 0 {
				onDemand *= multiplier
				reserved *= multiplier
			}
		}

	case "elasticache_cluster":
		// InstanceType here is the composed "<node_type>_<engine>" key (see
		// HourlyRate's own "elasticache_cluster" case), so both the on-demand
		// and reserved lookups use it directly.
		key := strings.ToLower(resource.InstanceType)
		if key == "" {
			return 0, false
		}
		if onDemand, ok = p.elastiCacheNodeEngineHourly[key]; !ok {
			return 0, false
		}
		if reserved, ok = p.elastiCacheNodeEngineReservedHourly[key]; !ok {
			return 0, false
		}

	case "memorydb_cluster":
		// Same composed "<node_type>_<engine>" key as HourlyRate's
		// "memorydb_cluster" case. Reserved map empty on a pre-this-field
		// catalog -> (0, false) -> the caller falls back to the
		// unquantified nudge.
		key := strings.ToLower(resource.InstanceType)
		if key == "" {
			return 0, false
		}
		if onDemand, ok = p.memoryDBNodeEngineHourly[key]; !ok {
			return 0, false
		}
		if reserved, ok = p.memoryDBNodeEngineReservedHourly[key]; !ok {
			return 0, false
		}

	case "redshift":
		it := strings.ToLower(resource.InstanceType)
		if it == "" {
			return 0, false
		}
		if onDemand, ok = p.redshiftNodeInstanceHourly[it]; !ok {
			return 0, false
		}
		if reserved, ok = p.redshiftNodeInstanceReservedHourly[it]; !ok {
			return 0, false
		}

	case "opensearch_domain", "opensearch_domain_master", "opensearch_domain_warm":
		// All three carry a real per-instance-type rate in the same map
		// (data nodes, dedicated master nodes, and UltraWarm nodes — see
		// HourlyRate's opensearch cases). OpenSearch Reserved Instances
		// discount instance-hours of a given type regardless of node role,
		// so the same paired lookup applies. EBS storage folded into the
		// data-node hourly by HourlyRate is deliberately left at its
		// on-demand rate here, same as EC2's EBS / RDS's Multi-AZ storage.
		it := strings.ToLower(resource.InstanceType)
		if it == "" {
			return 0, false
		}
		if onDemand, ok = p.openSearchInstanceHourly[it]; !ok {
			return 0, false
		}
		if reserved, ok = p.openSearchInstanceReservedHourly[it]; !ok {
			return 0, false
		}

	default:
		return 0, false
	}

	// The file has one percentage per service, so both rates take it: what
	// is saved is the same share of the discounted cost.
	return p.discounted(resource.Type, onDemand-reserved) * float64(resourceCount(resource)), true
}

// SpotSavingsHourly returns the estimated hourly USD savings from running
// resource (an EC2 instance) on Spot at spotHourly instead of on-demand,
// scaled by the same resourceCount HourlyRate applies. spotHourly is a
// live, moment-specific rate this catalog never stores itself — see
// pkg/usage.FetchSpotPrices, the only source for it (--with-usage's Roots-
// only, live EC2 pricing call) — unlike ReservedSavingsHourly's catalog-
// backed reserved rate. Every other priced dimension (EBS root volume,
// IOPS, data transfer) is left at its on-demand rate, since Spot only
// discounts compute capacity. p.ec2HourlyUSD is already the Linux baseline
// rate (HourlyRate applies the OS multiplier separately, on top of it), the
// same product basis spotHourly is fetched against (Spot's
// "Linux/UNIX" product description) — so this deliberately does not apply
// an OS multiplier; callers should skip non-Linux resources rather than
// call this for them, since a Windows/RHEL/SLES Spot rate isn't fetched or
// compared here at all. ok is false when the catalog has no on-demand rate
// for this instance type, spotHourly isn't positive, or resource isn't an
// EC2 instance.
func (p *PriceCatalog) SpotSavingsHourly(resource model.Resource, spotHourly float64) (float64, bool) {
	if strings.ToLower(resource.Type) != "ec2" || resource.InstanceType == "" || spotHourly <= 0 || resource.EC2Stopped {
		return 0, false
	}
	onDemand, ok := p.ec2HourlyUSD[strings.ToLower(resource.InstanceType)]
	if !ok {
		return 0, false
	}
	// spotHourly is what AWS charges right now, so only on-demand has the
	// --price-overrides discount.
	return (p.discounted(resource.Type, onDemand) - spotHourly) * float64(resourceCount(resource)), true
}

// usageBasedNonLambdaRates lists the resource types (besides lambda_function,
// which needs its own two-part formula below) UsageBasedMonthly can price
// from a single per-unit rate × MonthlyUsageQuantity — the same set
// pkg/pricing's fetchUsageBasedResourceHourly fetches a raw rate for.
var usageBasedNonLambdaRates = map[string]bool{
	"sqs": true, "sqs_fifo": true, "sns": true, "sns_fifo": true, "api_gateway": true,
	"cloudfront": true, "cloudfront_distribution": true,
	"guardduty": true, "securityhub": true, "config": true,
	"cloudtrail": true, "kinesis_firehose": true,
	"datasync_task": true, "step_functions": true,
}

// The UnavailableReason of a resource that a usage file can price has one of
// these; see NeedsUsageFile.
const (
	needsVolumeReason     = "is billed by real usage"
	needsBackupTypeReason = "backup_vault monthly_gb needs a backup_resource_type in the --usage file"
)

// NeedsUsageFile reports whether a resource with this UnavailableReason has
// no price only for lack of what a usage file declares. With any other reason
// (no rate in the region, a mode with no rate) it stays unpriced whatever
// the file says.
func NeedsUsageFile(unavailableReason string) bool {
	return strings.Contains(unavailableReason, needsVolumeReason) || strings.Contains(unavailableReason, needsBackupTypeReason)
}

// usageOnlyNoFallbackTypes lists usage-based resource types with no
// resourceHourly heuristic fallback at all (unlike sqs/sns/api_gateway/
// etc. above, which all have an assumed-monthly-volume estimate baked
// into the catalog) — brand-new types with no established "typical
// volume" to assume one from. HourlyRate's default case returns
// ErrUnpriced for these when UsageBasedMonthly has nothing to compute
// from, instead of silently falling through to an absent resourceHourly
// entry (which would otherwise price them at a bare $0, indistinguishable
// from "genuinely free").
var usageOnlyNoFallbackTypes = map[string]bool{
	"datasync_task":        true,
	"kinesis_video_stream": true,
	"aurora_dsql_cluster":  true,
	"step_functions":       true,
	"cloudwatch_log_group": true,
	// backup_vault: round 19's fix for a previously silently-$0 resource
	// (the old flat "assumed GB" heuristic pointed at a usagetype AWS no
	// longer publishes, and the missing resourceHourly key fell through to
	// $0 with no error). AWS
	// Backup's real per-GB rate is genuinely per-protected-resource-type
	// and per-tier with no single defensible flat number, so this is
	// usage-only with no fallback rather than a new (necessarily guessed)
	// flat figure — see UsageBasedMonthly's "backup_vault" case.
	"backup_vault": true,
}

// lambdaMonthlyAssumed prices a Lambda function that declares no usage at
// the assumed volume, with its own architecture and ephemeral storage. The
// assumption stays disclosed: assumedVolumeInfo keys off UsageBasedMonthly,
// which this doesn't change.
func (p *PriceCatalog) lambdaMonthlyAssumed(lookupType string, resource model.Resource) (float64, bool) {
	if lookupType != "lambda_function" {
		return 0, false
	}
	// x86 with the free 512 MB of ephemeral storage is exactly what the
	// catalog's flat figure was computed for (pkg/pricing), so it keeps it.
	arm := strings.EqualFold(strings.TrimSpace(resource.LambdaArchitecture), "arm64")
	if !arm && resource.LambdaEphemeralStorageMB <= 512 {
		return 0, false
	}
	return p.lambdaMonthly(resource)
}

// lambdaMonthly is a Lambda function's monthly cost from its requests,
// duration, memory, architecture and ephemeral storage, each one the
// declared value or, when absent, the assumed default (usage_assumptions.go).
// It is also the price of a function that declares no usage at all: the
// catalog's flat lambda_function figure is the x86 rate, so an arm64
// function (or one with extra ephemeral storage) priced from it was off.
func (p *PriceCatalog) lambdaMonthly(resource model.Resource) (float64, bool) {
	perRequest, ok := p.usageBasedPerUnitRates["lambda_function"]
	if !ok || p.lambdaPerGBSecondUSD <= 0 {
		return 0, false
	}

	requests := float64(AssumedMonthlyRequests)
	if resource.MonthlyUsageQuantity > 0 {
		requests = resource.MonthlyUsageQuantity
	}
	durationSeconds := AssumedLambdaAvgDurationSeconds
	if resource.LambdaAvgDurationMs > 0 {
		durationSeconds = resource.LambdaAvgDurationMs / 1000.0
	}
	memoryGB := AssumedLambdaMemoryGB
	if resource.LambdaMemoryMB > 0 {
		memoryGB = float64(resource.LambdaMemoryMB) / 1024.0
	}

	arm := strings.EqualFold(strings.TrimSpace(resource.LambdaArchitecture), "arm64")
	perGBSecond := p.lambdaPerGBSecondUSD
	if arm && p.lambdaPerGBSecondARMUSD > 0 {
		perGBSecond = p.lambdaPerGBSecondARMUSD
	}

	gbSeconds := requests * memoryGB * durationSeconds
	monthly := requests*perRequest + gbSeconds*perGBSecond

	// Ephemeral storage is billed the same per-invocation-duration way as
	// compute above (GB-seconds = requests × duration × billable GB), but
	// only for the amount above AWS's real 512MB free allocation (also
	// the real default when ephemeral_storage isn't declared) — see
	// model.Resource.LambdaEphemeralStorageMB's doc comment.
	const freeEphemeralStorageMB = 512.0
	ephemeralMB := freeEphemeralStorageMB
	if resource.LambdaEphemeralStorageMB > 0 {
		ephemeralMB = float64(resource.LambdaEphemeralStorageMB)
	}
	if billableGB := (ephemeralMB - freeEphemeralStorageMB) / 1024.0; billableGB > 0 {
		perEphemeralGBSecond := p.lambdaEphemeralPerGBSecondUSD
		if arm && p.lambdaEphemeralPerGBSecondARMUSD > 0 {
			perEphemeralGBSecond = p.lambdaEphemeralPerGBSecondARMUSD
		}
		if perEphemeralGBSecond > 0 {
			monthly += requests * billableGB * durationSeconds * perEphemeralGBSecond
		}
	}

	return monthly, true
}

// UsageBasedMonthly returns the real monthly USD cost of a resource AWS
// bills purely by request/GB/event (no fixed capacity charge at all) —
// lambda_function, sqs, sns, api_gateway, cloudfront(_distribution),
// guardduty, securityhub, config, cloudtrail, kinesis_firehose — computed
// from resource-specific real inputs instead of the flat, assumed-volume
// figure resourceHourly[type] otherwise falls back to. Those inputs are
// resource.MonthlyUsageQuantity (set by a --usage file, or --with-usage's
// live CloudWatch data for Lambda) and, for Lambda only,
// resource.LambdaMemoryMB (always real — Terraform declares it, no
// override needed) and resource.LambdaAvgDurationMs (needs an override
// same as MonthlyUsageQuantity — AWS bills Lambda by memory × duration,
// not request count alone). Any input not overridden falls back to this
// package's Assumed* baseline (cost.AssumedMonthlyRequests etc.) — the
// exact same numbers pkg/pricing's catalog generator already assumed to
// produce resourceHourly[type], so a resource with nothing overridden at
// all produces the identical figure either path would.
//
// The returned figure is for one instance of the resource, *not* scaled by
// resource.Count/AutoScalingMax/Min — HourlyRate (its only caller) already
// applies that multiplier once, uniformly, for every resource type at the
// end of its own switch; scaling here too would double-count.
//
// ok is false when the catalog has no per-unit rate for this resource's
// type at all (an older catalog fetched before this field existed), or
// when there's genuinely nothing to compute from — no MonthlyUsageQuantity
// for the non-Lambda types, and for Lambda, none of MonthlyUsageQuantity/
// LambdaAvgDurationMs/LambdaMemoryMB set — in which case the caller
// (HourlyRate) keeps using resourceHourly[type] exactly as before this
// method existed.
func (p *PriceCatalog) UsageBasedMonthly(resource model.Resource) (float64, bool) {
	t := strings.ToLower(resource.Type)

	// A --usage file that declared no traffic for a usage-billed type: a
	// real $0, not the assumed default volume.
	if resource.DeclaredZeroUsage {
		if _, ok := p.usageBasedPerUnitRates[t]; ok {
			return 0, true
		}
	}

	if t == "lambda_function" {
		if resource.MonthlyUsageQuantity <= 0 && resource.LambdaAvgDurationMs <= 0 && resource.LambdaMemoryMB <= 0 {
			return 0, false
		}
		return p.lambdaMonthly(resource)
	}

	if usageBasedNonLambdaRates[t] {
		rateKey := t
		// api_gateway's real per-request rate genuinely differs by
		// APIGatewayType (REST vs HTTP, confirmed against the real bulk
		// offer file: HTTP API is ~3.5x cheaper than REST) — redirect to
		// the HTTP-specific rate this package fetches separately
		// (pkg/pricing's apiGatewayHttpPerRequest) instead of the REST rate
		// every "api_gateway" resource used to get regardless of its real
		// type.
		if t == "api_gateway" && strings.EqualFold(strings.TrimSpace(resource.APIGatewayType), "HTTP") {
			rateKey = "api_gateway_http"
		}
		// step_functions' real per-unit rate genuinely differs by
		// StepFunctionsType: Standard workflows bill per state transition,
		// Express workflows bill per request instead (a structurally
		// different, cheaper-per-unit rate — see
		// model.Resource.StepFunctionsType's doc comment for why the real
		// GB-Second duration component isn't priced at all).
		if t == "step_functions" && strings.EqualFold(strings.TrimSpace(resource.StepFunctionsType), "EXPRESS") {
			rateKey = "step_functions_express"
		}
		perUnit, ok := p.usageBasedPerUnitRates[rateKey]
		if !ok || resource.MonthlyUsageQuantity <= 0 {
			return 0, false
		}
		// A declared volume runs down AWS's volume ladder when it has one
		// (API Gateway, SQS, SNS, Security Hub, Firehose), at list price.
		monthly := resource.MonthlyUsageQuantity * perUnit
		if tiers, ok := p.usageRateTiers[rateKey]; ok && len(tiers) > 1 {
			monthly = tieredAmount(listPriceTiers(tiers, 0), resource.MonthlyUsageQuantity)
		}
		if rateKey == "step_functions_express" {
			monthly += p.stepFunctionsExpressDurationMonthly(resource)
		}
		return monthly, true
	}

	// kinesis_video_stream needs its own two-rate formula, same reason
	// Lambda does above: MonthlyUsageQuantity (real ingested GB/month, from
	// CloudWatch PutMedia.IncomingBytes or a --usage file) prices ingestion
	// directly, and also *derives* the average amount of data stored at any
	// given moment — ingestion-per-hour × the resource's own declared
	// KinesisVideoRetentionHours (always real, no override needed, same
	// posture as Lambda's LambdaMemoryMB) — which prices storage.
	// Consumption isn't modeled at all (see
	// model.Resource.KinesisVideoStreamName's doc comment), so this is
	// deliberately not the full real bill, just its two unambiguous parts.
	if t == "kinesis_video_stream" {
		ingestPerGB, ok1 := p.usageBasedPerUnitRates[t]
		storagePerGBMonth, ok2 := p.usageBasedPerUnitRates[t+"_storage"]
		if !ok1 || !ok2 || resource.MonthlyUsageQuantity <= 0 {
			return 0, false
		}
		ingestGB := resource.MonthlyUsageQuantity
		ingestCost := ingestGB * ingestPerGB
		avgStoredGB := (ingestGB / HoursPerMonth) * float64(resource.KinesisVideoRetentionHours)
		storageCost := avgStoredGB * storagePerGBMonth
		return ingestCost + storageCost, true
	}

	// dynamodb_table on-demand mode: real per-request-unit rates (RRU/WRU)
	// × real consumed request units (a --usage file, or --with-usage's live
	// CloudWatch ConsumedReadCapacityUnits/ConsumedWriteCapacityUnits —
	// published under those exact metric names even for on-demand tables,
	// see model.Resource.DynamoDBOnDemandReadRequestUnits' doc comment).
	// Provisioned mode is never handled here: its real cost comes from the
	// catalog's dedicated per-RCU/WCU-hour rates (HourlyRate's own
	// "dynamodb_table" block), a structurally different rate shape than
	// this per-request one.
	if t == "dynamodb_table" && strings.EqualFold(strings.TrimSpace(resource.DynamoMode), "on-demand") {
		readRate, writeRate, ok := p.dynamoOnDemandRates(resource.TableClass)
		if !ok {
			return 0, false
		}
		if resource.DynamoDBOnDemandReadRequestUnits <= 0 && resource.DynamoDBOnDemandWriteRequestUnits <= 0 {
			return 0, false
		}
		return resource.DynamoDBOnDemandReadRequestUnits*readRate + resource.DynamoDBOnDemandWriteRequestUnits*writeRate, true
	}

	// aurora_dsql_cluster: compute (real DPU consumption × the real
	// per-DPU rate) is required for this to price at all — no
	// MonthlyUsageQuantity means nothing to compute from, same as every
	// other usage-only type. Storage is purely additive on top, and
	// optional: AuroraDSQLStorageGB is --with-usage-only (a live
	// CloudWatch snapshot, no --usage-file equivalent — see its doc
	// comment), so a resource priced from a --usage file's declared DPU
	// figure alone (no live CloudWatch storage data) still prices
	// correctly, just without the storage component.
	if t == "aurora_dsql_cluster" {
		dpuRate, ok := p.usageBasedPerUnitRates[t]
		if !ok || resource.MonthlyUsageQuantity <= 0 {
			return 0, false
		}
		computeCost := resource.MonthlyUsageQuantity * dpuRate
		storageCost := 0.0
		if resource.AuroraDSQLStorageGB > 0 {
			if storagePerGBMonth, ok := p.usageBasedPerUnitRates[t+"_storage"]; ok {
				storageCost = resource.AuroraDSQLStorageGB * storagePerGBMonth
			}
		}
		return computeCost + storageCost, true
	}

	// cloudwatch_log_group: same "ingestion required, storage purely
	// additive and optional" shape as aurora_dsql_cluster above --
	// MonthlyUsageQuantity (real ingested GB/month, from CloudWatch
	// IncomingBytes or a --usage file) is required to price at all, since
	// retention_in_days doesn't correlate with volume (no flat-rate
	// heuristic exists to fall back to). CloudWatchLogGroupStorageGB is
	// --with-usage-only (AWS's DescribeLogGroups storedBytes, no
	// CloudWatch metric or --usage-file equivalent exists for it — see its
	// doc comment), so a resource priced from ingestion alone still prices
	// correctly, just without the storage component. CloudWatchLogGroupClass
	// redirects both rates to the Infrequent Access log class's genuinely
	// cheaper pair when declared.
	if t == "cloudwatch_log_group" {
		rateKey, storageKey := t, t+"_storage"
		if strings.EqualFold(strings.TrimSpace(resource.CloudWatchLogGroupClass), "INFREQUENT_ACCESS") {
			rateKey, storageKey = t+"_ia", t+"_ia_storage"
		}
		ingestRate, ok := p.usageBasedPerUnitRates[rateKey]
		if !ok || resource.MonthlyUsageQuantity <= 0 {
			return 0, false
		}
		ingestCost := resource.MonthlyUsageQuantity * ingestRate
		storageCost := 0.0
		if resource.CloudWatchLogGroupStorageGB > 0 {
			if storagePerGBMonth, ok := p.usageBasedPerUnitRates[storageKey]; ok {
				storageCost = resource.CloudWatchLogGroupStorageGB * storagePerGBMonth
			}
		}
		return ingestCost + storageCost, true
	}

	// backup_vault has no flat-rate heuristic fallback at all (see
	// usageOnlyNoFallbackTypes) -- AWS's real per-GB-month rate is genuinely
	// per-protected-resource-type (confirmed against the real AWSBackup
	// bulk offer file: Warm storage ranges 10x, $0.01/GB for EKS up to
	// $0.10/GB for DynamoDB/Timestream/Aurora DSQL) and per-tier
	// (Warm/Cold), and a bare vault resource declares neither on its own —
	// what it protects is only known via its backup_plan/backup_selection,
	// and even that doesn't give a real stored-GB figure for most resource
	// types. So both dimensions require an explicit --usage file entry:
	// BackupVaultProtectedResourceType (one of the 13 real resource types
	// AWS Backup bills through this per-GB path — see
	// backupVaultResourceTypeKey's doc comment) and MonthlyUsageQuantity
	// (the real average stored GB). Both missing/unmatched returns false,
	// same as every other usageOnlyNoFallbackTypes member with no override.
	//
	// The backup appliance's own fees add on top, each from its own usage
	// count: BackupApplianceNodes (per node per month, any type),
	// BackupApplianceMonthlySnapshots (per local snapshot),
	// BackupApplianceLogBackupRecoveryPointHours (MSSQL/Oracle log backups)
	// and BackupApplianceCopyToApplianceGB (copied from a vault back to the
	// appliance), the last three at the declared protected resource type's
	// rate. A
	// declared count with no rate for it makes the whole vault unpriced,
	// never a partial figure.
	if t == "backup_vault" {
		monthly, ok, _ := p.backupVaultMonthly(resource)
		return monthly, ok
	}

	return 0, false
}

// UsageBasedMonthlyRange returns a confidence range around pointMonthly
// (UsageBasedMonthly's own returned figure for the same resource),
// derived from real measured usage variance — never an invented +/-X%
// band. ok is false whenever there's no real variance to build a range
// from: a --usage file value or the documented assumed default leaves
// every StdDev field at its zero value (see model.Resource.
// MonthlyUsageQuantityStdDev's doc comment), which this method treats as
// "nothing measured," never as "confirmed zero variance" — only
// --with-usage's real CloudWatch daily measurements (usage.Stats, applied
// via cmd/cloudcosttree's overrideUsageBasedCloudWatchData) ever populate
// these fields.
//
// For every type but dynamodb_table, the whole monthly figure is one
// linear function of a single usage quantity — MonthlyUsageQuantity's own
// coefficient of variation (stddev/quantity) applies exactly to the whole
// point figure, even for a two-term formula like aurora_dsql_cluster's
// (compute + storage): storage never carries its own variance signal (a
// live CloudWatch snapshot, not a rate), so this scales only the
// usage-driven term's own dollar share, not the combined total — spreading
// uncertainty across a term that has none would overstate the range.
// dynamodb_table is the one genuinely two-independent-quantity type (real
// read AND write consumption, each separately measured): its combined
// standard deviation is the two terms' own dollar variances added as
// independent variances (the square root of the sum of squares), not
// their raw request-unit stddevs combined directly. low is clamped at 0 —
// a cost can't go negative.
func (p *PriceCatalog) UsageBasedMonthlyRange(resource model.Resource, pointMonthly float64) (low, high float64, ok bool) {
	t := strings.ToLower(resource.Type)
	clampLow := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		return v
	}

	switch t {
	case "dynamodb_table":
		if !strings.EqualFold(strings.TrimSpace(resource.DynamoMode), "on-demand") {
			return 0, 0, false
		}
		// Same per-class rates as the point estimate (Standard-IA has its
		// own, higher request rates).
		readRate, writeRate, ok := p.dynamoOnDemandRates(resource.TableClass)
		if !ok {
			return 0, 0, false
		}
		readDollarStdDev := resource.DynamoDBOnDemandReadRequestUnitsStdDev * readRate
		writeDollarStdDev := resource.DynamoDBOnDemandWriteRequestUnitsStdDev * writeRate
		if readDollarStdDev <= 0 && writeDollarStdDev <= 0 {
			return 0, 0, false
		}
		dollarStdDev := p.discounted(t, math.Sqrt(readDollarStdDev*readDollarStdDev+writeDollarStdDev*writeDollarStdDev))
		return clampLow(pointMonthly - dollarStdDev), pointMonthly + dollarStdDev, true

	case "kinesis_video_stream":
		if resource.MonthlyUsageQuantityStdDev <= 0 || resource.MonthlyUsageQuantity <= 0 {
			return 0, 0, false
		}
		ingestPerGB, ok := p.usageBasedPerUnitRates[t]
		if !ok {
			return 0, 0, false
		}
		dollarStdDev := resource.MonthlyUsageQuantityStdDev * p.discounted(t, ingestPerGB)
		return clampLow(pointMonthly - dollarStdDev), pointMonthly + dollarStdDev, true

	case "aurora_dsql_cluster":
		if resource.MonthlyUsageQuantityStdDev <= 0 || resource.MonthlyUsageQuantity <= 0 {
			return 0, 0, false
		}
		dpuRate, ok := p.usageBasedPerUnitRates[t]
		if !ok {
			return 0, 0, false
		}
		dollarStdDev := resource.MonthlyUsageQuantityStdDev * p.discounted(t, dpuRate)
		return clampLow(pointMonthly - dollarStdDev), pointMonthly + dollarStdDev, true

	case "cloudwatch_log_group":
		if resource.MonthlyUsageQuantityStdDev <= 0 || resource.MonthlyUsageQuantity <= 0 {
			return 0, 0, false
		}
		rateKey := t
		if strings.EqualFold(strings.TrimSpace(resource.CloudWatchLogGroupClass), "INFREQUENT_ACCESS") {
			rateKey = t + "_ia"
		}
		ingestRate, ok := p.usageBasedPerUnitRates[rateKey]
		if !ok {
			return 0, 0, false
		}
		dollarStdDev := resource.MonthlyUsageQuantityStdDev * p.discounted(t, ingestRate)
		return clampLow(pointMonthly - dollarStdDev), pointMonthly + dollarStdDev, true

	default:
		// Every other UsageBasedMonthly-priced type (lambda_function, sqs,
		// sns, api_gateway, cloudfront(_distribution), guardduty,
		// securityhub, config, cloudtrail, kinesis_firehose,
		// step_functions) is one linear function of MonthlyUsageQuantity
		// alone — including lambda_function, whose compute/ephemeral-
		// storage terms are each themselves linear in requests (memory/
		// duration held fixed, neither has a variance signal of its own),
		// so requests' own coefficient of variation applies exactly to
		// Lambda's full point figure too. No per-unit-rate lookup needed:
		// it's already baked into pointMonthly/quantity. backup_vault
		// always lands here too (never a UsageBasedMonthly-Sum type
		// CloudWatch covers — see model.Resource.MonthlyUsageQuantity's
		// doc comment on it), where MonthlyUsageQuantityStdDev is always 0
		// and this correctly returns ok=false.
		if resource.MonthlyUsageQuantityStdDev <= 0 || resource.MonthlyUsageQuantity <= 0 || pointMonthly <= 0 {
			return 0, 0, false
		}
		coefficientOfVariation := resource.MonthlyUsageQuantityStdDev / resource.MonthlyUsageQuantity
		dollarStdDev := pointMonthly * coefficientOfVariation
		return clampLow(pointMonthly - dollarStdDev), pointMonthly + dollarStdDev, true
	}
}

// dataOutMonthly prices gb of internet egress against the tiered rate ladder
// (dataOutTiersPerGB) when the catalog has one, falling back to the flat
// first-tier rate (dataOutPricePerGB) for a catalog generated before tiers
// were tracked. AWS's free 100 GB/month is a billing credit, not modelled
// here (a plan preview shows the pre-credit rate).
func (p *PriceCatalog) dataOutMonthly(gb float64) float64 {
	if gb <= 0 {
		return 0
	}
	if len(p.dataOutTiersPerGB) == 0 {
		return gb * p.dataOutPricePerGB
	}
	return tieredAmount(p.dataOutTiersPerGB, gb)
}

// tieredAmount prices qty units on a ladder (each rung's UpToGB is where
// it ends; the last applies to everything beyond).
func tieredAmount(tiers []DataTransferTier, qty float64) float64 {
	if qty <= 0 || len(tiers) == 0 {
		return 0
	}
	var cost, prevEnd float64
	remaining := qty
	for _, tier := range tiers {
		if remaining <= 0 {
			break
		}
		span := tier.UpToGB - prevEnd
		if span <= 0 { // final +Inf tier, or a malformed rung
			cost += remaining * tier.PricePerGB
			remaining = 0
			break
		}
		take := span
		if take > remaining {
			take = remaining
		}
		cost += take * tier.PricePerGB
		remaining -= take
		prevEnd = tier.UpToGB
	}
	if remaining > 0 {
		cost += remaining * tiers[len(tiers)-1].PricePerGB
	}
	return cost
}

// ebsIO2IOPSMonthly prices iops of provisioned io2 IOPS against AWS's three
// graduated brackets — 0–32,000 at the tier1 rate, 32,001–64,000 at tier2,
// everything above 64,000 at tier3 (each successively cheaper). io2 has no
// free baseline, so iops is the full provisioned amount. Falls back to the
// flat io1 rate (p.iopsPricePerUnitMonthly) for a catalog generated before
// the tiered io2 SKUs were tracked.
func (p *PriceCatalog) ebsIO2IOPSMonthly(iops int) float64 {
	if iops <= 0 {
		return 0
	}
	t1, ok1 := p.ebsIO2IOPSTieredPricePerUnitMonthly["tier1"]
	t2, ok2 := p.ebsIO2IOPSTieredPricePerUnitMonthly["tier2"]
	t3, ok3 := p.ebsIO2IOPSTieredPricePerUnitMonthly["tier3"]
	if !ok1 || !ok2 || !ok3 {
		return float64(iops) * p.iopsPricePerUnitMonthly
	}
	const (
		tier1Cap = 32000
		tier2Cap = 64000
	)
	n := float64(iops)
	var cost float64
	switch {
	case iops <= tier1Cap:
		cost = n * t1
	case iops <= tier2Cap:
		cost = tier1Cap*t1 + (n-tier1Cap)*t2
	default:
		cost = tier1Cap*t1 + (tier2Cap-tier1Cap)*t2 + (n-tier2Cap)*t3
	}
	return cost
}

// dataOutMarginalRate is the per-GB rate that applies to the last GB of gb
// egress — the rate a ±σ swing around that volume is billed at.
func (p *PriceCatalog) dataOutMarginalRate(gb float64) float64 {
	if len(p.dataOutTiersPerGB) == 0 {
		return p.dataOutPricePerGB
	}
	for _, tier := range p.dataOutTiersPerGB {
		if gb <= tier.UpToGB {
			return tier.PricePerGB
		}
	}
	return p.dataOutTiersPerGB[len(p.dataOutTiersPerGB)-1].PricePerGB
}

// InterRegionDataOutRate returns the per-GB egress rate from this catalog's
// region to dstRegion, and whether the catalog has one. Used by --flow-logs to
// price measured inter-region egress per destination and to disclose which
// destinations couldn't be priced.
func (p *PriceCatalog) InterRegionDataOutRate(dstRegion string) (float64, bool) {
	rate, ok := p.interRegionDataOutPerGB[dstRegion]
	return rate, ok
}

// CrossAZDataPricePerGB is AWS's per-GB charge for regional data transfer
// that crosses an Availability Zone boundary (the one-way rate — a
// round-trip crosses twice). Consumed by pkg/finops's NAT Gateway
// consolidation check, which needs to weigh the fixed per-gateway hourly
// fee it would remove against the new cross-AZ charge on traffic that would
// then route through a single gateway. 0 on a catalog that predates the
// field.
func (p *PriceCatalog) CrossAZDataPricePerGB() float64 {
	return p.discounted("cross_az_data_transfer", p.crossAZDataPricePerGB)
}

// DataTransferMonthlyStdDev returns the one-sigma dollar standard deviation
// of resource's measured data-transfer cost — NAT Gateway / Transit Gateway
// data processing plus NAT Gateway internet egress — or 0 when none was
// measured. The per-GB volume std-devs come only from --with-usage's real
// CloudWatch byte metrics (usage.FetchDataTransfer → model.Resource.
// DataOutGBStdDev / NATDataGBStdDev / TGWDataGBStdDev, all yaml:"-"); a
// hand-declared nat_data_gb / tgw_data_gb / data_out_gb has no variance
// signal and contributes nothing here. Each term is one linear function of
// its own measured quantity, so they combine as independent variances (the
// same √Σσ² rule cost.sumBreakdownStdDev uses for the whole tree). Used to
// widen the confidence range on the tree total alongside
// UsageBasedMonthlyRange.
func (p *PriceCatalog) DataTransferMonthlyStdDev(resource model.Resource) float64 {
	var variance float64
	if resource.DataOutGBStdDev > 0 {
		// Value the variance at the marginal egress rate for the resource's
		// current volume — a swing of ±σ GB is billed at whatever tier that
		// last GB falls in, not necessarily the first-tier rate.
		d := resource.DataOutGBStdDev * p.dataOutMarginalRate(resource.DataOutGB)
		variance += d * d
	}
	if resource.NATDataGBStdDev > 0 && strings.EqualFold(resource.Type, "nat_gateway") {
		d := resource.NATDataGBStdDev * p.natDataPricePerGB
		variance += d * d
	}
	if resource.TGWDataGBStdDev > 0 && strings.EqualFold(resource.Type, "transit_gateway") {
		d := resource.TGWDataGBStdDev * p.transitGatewayDataPricePerGB
		variance += d * d
	}
	if resource.CrossAZDataGBStdDev > 0 && strings.EqualFold(resource.Type, "cross_az_data_transfer") {
		d := resource.CrossAZDataGBStdDev * p.crossAZDataPricePerGB
		variance += d * d
	}
	if resource.IGWEgressGBStdDev > 0 && strings.EqualFold(resource.Type, "igw_internet_egress") {
		// A ±σ swing in egress volume is billed at whatever ladder tier the
		// current volume's last GB sits in.
		d := resource.IGWEgressGBStdDev * p.dataOutMarginalRate(resource.IGWEgressGB)
		variance += d * d
	}
	if resource.InterRegionEgressGBStdDev > 0 && strings.EqualFold(resource.Type, "inter_region_egress") {
		// Value the aggregate σ at the GB-weighted average of the matched
		// per-destination rates.
		var gbSum, weighted float64
		for dst, gb := range resource.InterRegionEgressByRegionGB {
			if rate, ok := p.interRegionDataOutPerGB[dst]; ok {
				gbSum += gb
				weighted += gb * rate
			}
		}
		if gbSum > 0 {
			d := resource.InterRegionEgressGBStdDev * (weighted / gbSum)
			variance += d * d
		}
	}
	return p.discounted(resource.Type, math.Sqrt(variance))
}

// IsLoadBalancerType reports whether a resource type is one of the
// load-balancer flavors whose base rate --lb-type can remap (elb is the
// generic/classic type and is left untouched since it has no application vs.
// network vs. gateway distinction).
func IsLoadBalancerType(resourceType string) bool {
	switch resourceType {
	case "alb", "nlb", "gwlb", "elb":
		return true
	default:
		return false
	}
}

// lightsailBaseBundleName strips a Lightsail bundle_id's trailing
// generation suffix ("_2_0", "_3_0", ...) so "nano_2_0" and "nano_3_0" both
// look up the same catalog entry ("nano") — AWS prices a given memory tier
// identically across bundle generations (see
// pkg/pricing.lightsailGeneralPurposeGBToTier's doc comment), so the
// generation suffix carries no separate price point to preserve.
func lightsailBaseBundleName(bundleID string) string {
	parts := strings.Split(strings.ToLower(bundleID), "_")
	for len(parts) > 1 && isAllDigits(parts[len(parts)-1]) {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, "_")
}

// codebuildFleetEnvironmentTypeFamily maps aws_codebuild_fleet's real
// environment_type enum value to the (OS, family prefix) pair the real
// bulk offer file's Reserved-capacity computeType strings are built from
// (e.g. "linux:x86-64.g1.medium", "linux:arm.2cpu.4gib") — confirmed by
// cross-referencing every pair below against a real bulk-data row that
// actually exists for at least one size (see pkg/pricing's
// codebuildFleetGeneralHourlyPrices/codebuildFleetAttributeBasedHourlyPrices
// doc comments). LINUX_LAMBDA_CONTAINER/ARM_LAMBDA_CONTAINER are
// deliberately absent: AWS Lambda compute mode doesn't support reserved
// capacity fleets at all (see AWS's own fleets guide), so a fleet
// declaring one falls through to unpriced rather than being guessed at.
var codebuildFleetEnvironmentTypeFamily = map[string]struct{ os, family string }{
	"LINUX_CONTAINER":               {"Linux", "x86-64"},
	"LINUX_EC2":                     {"Linux", "x86-64"},
	"ARM_CONTAINER":                 {"Linux", "arm"},
	"ARM_EC2":                       {"Linux", "arm"},
	"LINUX_GPU_CONTAINER":           {"Linux", "gpu"},
	"WINDOWS_CONTAINER":             {"Windows", "x86-64"},
	"WINDOWS_SERVER_2019_CONTAINER": {"Windows", "x86-64"},
	"WINDOWS_SERVER_2022_CONTAINER": {"Windows", "x86-64"},
	"WINDOWS_EC2":                   {"Windows", "x86-64"},
	"MAC_ARM":                       {"Mac", "arm.m2"},
}

// codebuildFleetGeneral1SizeSuffix maps aws_codebuild_fleet's real
// BUILD_GENERAL1_* compute_type enum values (real casing, looked up via
// strings.ToUpper since InstanceType arrives lowercased) to the size
// suffix their bulk computeType string ends with (e.g. "x86-64.g1.medium").
var codebuildFleetGeneral1SizeSuffix = map[string]string{
	"BUILD_GENERAL1_SMALL":   "small",
	"BUILD_GENERAL1_MEDIUM":  "medium",
	"BUILD_GENERAL1_LARGE":   "large",
	"BUILD_GENERAL1_XLARGE":  "xlarge",
	"BUILD_GENERAL1_2XLARGE": "2xlarge",
}

// codebuildFleetAttributeBasedRate replicates AWS's own real
// ATTRIBUTE_BASED_COMPUTE resolution: given a family's real fixed menu of
// shapes (fetched into codebuildFleetAttributeBasedHourly, keyed
// "<os>:<family>.<vcpu>cpu.<memoryGiB>gib[.nvme]"), pick the cheapest shape
// whose vcpu and memory both meet the declared minimums and whose machine
// type matches (an absent/empty machineType defaults to "GENERAL" — every
// real shape is GENERAL except the explicitly NVME-suffixed ones, and
// Terraform's compute_configuration.machine_type is fully optional with no
// documented default of its own, so GENERAL is this catalog's own
// best-effort default for the common case, not an AWS-confirmed default).
// A requested vcpu or memoryGiB of 0 means "no minimum on this dimension"
// (AWS itself allows specifying only one of the two attributes).
func (p *PriceCatalog) codebuildFleetAttributeBasedRate(os, family string, vcpu, memoryGiB int, machineType string) (float64, bool) {
	wantNVME := strings.EqualFold(machineType, "NVME")
	prefix := strings.ToLower(os) + ":" + family + "."

	best, found := 0.0, false
	for key, price := range p.codebuildFleetAttributeBasedHourly {
		rest, ok := strings.CutPrefix(key, prefix)
		if !ok {
			continue
		}
		isNVME := strings.HasSuffix(rest, ".nvme")
		if isNVME != wantNVME {
			continue
		}
		rest = strings.TrimSuffix(rest, ".nvme")
		cpuPart, memPart, ok := strings.Cut(rest, ".")
		if !ok {
			continue
		}
		shapeVCPU, ok := strings.CutSuffix(cpuPart, "cpu")
		if !ok {
			continue
		}
		shapeMem, ok := strings.CutSuffix(memPart, "gib")
		if !ok {
			continue
		}
		shapeVCPUInt, err1 := strconv.Atoi(shapeVCPU)
		shapeMemInt, err2 := strconv.Atoi(shapeMem)
		if err1 != nil || err2 != nil {
			continue
		}
		if shapeVCPUInt < vcpu || shapeMemInt < memoryGiB {
			continue
		}
		if !found || price < best {
			best, found = price, true
		}
	}
	return best, found
}

// medialiveChannelClassPipeline maps aws_medialive_channel's real
// channel_class enum ("STANDARD"/"SINGLE_PIPELINE" — confirmed against
// the real aws-sdk-go-v2 medialive.types.ChannelClass enum) to the bulk
// offer file's own "pipeline" attribute value. A redundant second
// pipeline's cost is already fully baked into the real "Standard" rate
// (confirmed higher than "Single" for the identical codec/resolution/
// bitrate combination — not simply double it), so this tool never
// multiplies by 2 itself.
var medialiveChannelClassPipeline = map[string]string{
	"STANDARD":        "standard",
	"SINGLE_PIPELINE": "single",
}

// medialiveInputCodecBulkName maps aws_medialive_channel's real
// input_specification.codec enum ("MPEG2"/"AVC"/"HEVC" — confirmed
// against the real aws-sdk-go-v2 medialive.types.InputCodec enum) to the
// bulk offer file's own "input" attribute spelling (lowercased to match
// this catalog's other lowercased keys; MPEG2 is spelled "MPEG-2" there,
// a hyphen Terraform's own enum value doesn't have).
var medialiveInputCodecBulkName = map[string]string{
	"MPEG2": "mpeg-2",
	"AVC":   "avc",
	"HEVC":  "hevc",
}

// medialiveInputBitrateBucket maps aws_medialive_channel's real
// input_specification.maximum_bitrate enum ("MAX_10_MBPS"/"MAX_20_MBPS"/
// "MAX_50_MBPS" — confirmed against the real aws-sdk-go-v2
// medialive.types.InputMaximumBitrate enum) to the bulk offer file's own
// "bitRate" attribute bucket spelling.
var medialiveInputBitrateBucket = map[string]string{
	"MAX_10_MBPS": "<10mbps",
	"MAX_20_MBPS": "10-20mbps",
	"MAX_50_MBPS": "20-50mbps",
}

// medialiveH264QualityLevel maps aws_medialive_channel's real
// video_descriptions[].codec_settings.h264_settings.quality_level enum
// ("STANDARD_QUALITY"/"ENHANCED_QUALITY" — confirmed against the real
// aws-sdk-go-v2 medialive.types.H264QualityLevel enum) to the bulk offer
// file's own "videoQuality" attribute spelling.
var medialiveH264QualityLevel = map[string]string{
	"STANDARD_QUALITY": "standard",
	"ENHANCED_QUALITY": "enhanced",
}

// medialiveResolutionTier classifies a real declared output height in
// pixels into the bulk offer file's SD/HD/UHD resolution tiers, confirmed
// against AWS's own published MediaLive pricing page definition: SD is
// below 720 vertical resolution, HD is 720 up to and including 1080, UHD
// is above 1080 up to and including 2160. (The bulk data's separate FHD
// tier only applies to CDI inputs and multiplex outputs, neither reachable
// through aws_medialive_channel's real schema — see
// mediaLiveOutputHourlyPrices' doc comment — so this function never
// returns it.)
func medialiveResolutionTier(height int) string {
	switch {
	case height < 720:
		return "sd"
	case height <= 1080:
		return "hd"
	default:
		return "uhd"
	}
}

// medialiveFrameRateBucket classifies a real declared output framerate
// (frames/second, computed from framerate_numerator/framerate_denominator)
// into the bulk offer file's two confirmed real framerate tiers — every
// CHANNEL_OUTPUT row in the real bulk data is either "<=30fps" or
// "30-60fps", with no tier above 60fps appearing anywhere in the dataset,
// so this treats any declared rate above 30fps as the "30-60fps" bucket
// (the only higher bucket AWS actually prices) rather than trying to
// invent a tier that doesn't exist.
func medialiveFrameRateBucket(fps float64) string {
	if fps <= 30 {
		return "<=30fps"
	}
	return "30-60fps"
}

// medialiveOutputBitrateBucket classifies a real declared H264Settings
// bitrate (bits/second) into the bulk offer file's bitRate buckets — only
// called for the one real combination bitrate tiering actually applies to
// (AVC, Standard quality, SD or HD resolution; see the
// "medialive_channel_output" HourlyRate case). Same three buckets and
// breakpoints as medialiveInputBitrateBucket's MAX_10_MBPS/MAX_20_MBPS/
// MAX_50_MBPS (1 Mbps = 1,000,000 bits/second); a bitrate above 50 Mbps
// has no confirmed real rate for this combination, so it deliberately
// returns false rather than guessing which bucket it might fall into.
func medialiveOutputBitrateBucket(bps int) (string, bool) {
	switch {
	case bps <= 0:
		return "", false
	case bps < 10_000_000:
		return "<10mbps", true
	case bps < 20_000_000:
		return "10-20mbps", true
	case bps <= 50_000_000:
		return "20-50mbps", true
	default:
		return "", false
	}
}

// directConnectBandwidthKey normalizes aws_dx_connection's bandwidth
// attribute ("1Gbps", "10Gbps", "100Gbps", "400Gbps") to the
// directConnectPortHourly map's key format ("1g", "10g", "100g", "400g").
func directConnectBandwidthKey(bandwidth string) string {
	normalized := strings.ToLower(strings.TrimSpace(bandwidth))
	normalized = strings.TrimSuffix(normalized, "bps")
	return normalized
}

// mwaaTierName strips aws_mwaa_environment's environment_class "mw1."
// prefix ("mw1.small" -> "small") to match mwaaComponentHourly's map keys.
func mwaaTierName(environmentClass string) string {
	tier := strings.ToLower(strings.TrimSpace(environmentClass))
	tier = strings.TrimPrefix(tier, "mw1.")
	return tier
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func monthlyToHourly(monthly float64) float64 {
	if monthly == 0 {
		return 0
	}
	return monthly / HoursPerMonth
}

// cognitoMonthly prices a user pool's declared monthly active users on its
// feature plan's ladder (ESSENTIALS when not declared, AWS's default).
func (p *PriceCatalog) cognitoMonthly(resource model.Resource) float64 {
	tier := strings.ToLower(strings.TrimSpace(resource.CognitoUserPoolTier))
	if tier == "" {
		tier = "essentials"
	}
	ladder, ok := p.cognitoMAUTiers[tier]
	if !ok {
		devLogZero(resource, "Cognito: no price for user pool tier "+tier)
		return 0
	}
	mau := resource.MonthlyUsageQuantity
	if mau <= 0 {
		if !resource.DeclaredZeroUsage {
			devLogZero(resource, "Cognito: monthly active users not declared (usage file monthly_active_users)")
		}
		return 0
	}
	// List price: the 10,000 free MAUs (Lite, Essentials) are per account
	// and aren't subtracted. AWS's ladder rungs count billable MAUs after
	// them, so the rungs shift back to total MAUs (Lite: MAUs 1-100,000 at
	// the first paid rate, the next rung from 100,001, as AWS's table
	// states them).
	freeMAU := 0.0
	if tier != "plus" {
		freeMAU = p.cognitoFreeMAU
	}
	return tieredAmount(listPriceTiers(ladder, freeMAU), mau)
}

// stepFunctionsExpressDurationMonthly prices an Express workflow's
// duration: executions x average duration (rounded up to 100 ms) x memory
// (64 MB chunks, at least one) in GB-seconds, down AWS's GB-second ladder.
// Without a declared average duration (usage file avg_duration_ms) only
// the requests are priced; the development log says so.
func (p *PriceCatalog) stepFunctionsExpressDurationMonthly(resource model.Resource) float64 {
	if resource.LambdaAvgDurationMs <= 0 {
		devLogZero(resource, "Step Functions Express: duration not declared (usage file avg_duration_ms), requests only")
		return 0
	}
	tiers, ok := p.usageRateTiers["step_functions_express_duration"]
	if !ok || len(tiers) == 0 {
		devLogZero(resource, "Step Functions Express: no duration rate in the catalog")
		return 0
	}
	chunks := math.Max(1, math.Ceil(resource.StepFunctionsMemoryMB/64))
	durationSeconds := math.Ceil(resource.LambdaAvgDurationMs/100) / 10
	gbSeconds := resource.MonthlyUsageQuantity * durationSeconds * chunks * 64 / 1024
	return tieredAmount(listPriceTiers(tiers, 0), gbSeconds)
}

// perUnitUsageMonthly prices a declared quantity at its per-unit rate
// (usagePerUnitRateSpecs in pkg/pricing). Nothing declared: $0. A declared
// quantity with no rate in this region's catalog can't be priced (never a
// silent $0 for something the user said happens).
func (p *PriceCatalog) perUnitUsageMonthly(rateKey string, qty float64) (float64, error) {
	if qty <= 0 {
		return 0, nil
	}
	rate, ok := p.usageBasedPerUnitRates[rateKey]
	if !ok {
		return 0, unpricedf("no %s rate available in this region", perUnitUsageLabel(rateKey))
	}
	return qty * rate, nil
}

// perUnitUsageLabel names a rate key of perUnitUsageMonthly.
func perUnitUsageLabel(rateKey string) string {
	switch rateKey {
	case "kinesis_stream_ondemand_ingest":
		return i18n.N("Kinesis Data Streams data-written")
	case "kinesis_stream_ondemand_read":
		return i18n.N("Kinesis Data Streams data-read")
	case "kinesis_stream_put_payload_unit":
		return i18n.N("Kinesis Data Streams PUT payload unit")
	case "kinesis_ondemand_extended_retention":
		return i18n.N("Kinesis Data Streams on-demand extended retention")
	case "kinesis_ondemand_long_term_retention":
		return i18n.N("Kinesis Data Streams on-demand long-term retention")
	case "kinesis_ondemand_efo_read":
		return i18n.N("Kinesis Data Streams on-demand enhanced fan-out read")
	case "kinesis_long_term_retention":
		return i18n.N("Kinesis Data Streams long-term retention")
	case "kinesis_long_term_read":
		return i18n.N("Kinesis Data Streams long-term data retrieval")
	case "kinesis_efo_read":
		return i18n.N("Kinesis Data Streams enhanced fan-out read")
	case "msk_express_ingest":
		return i18n.N("MSK Express data-written")
	case "msk_express_ingest_m8g":
		return i18n.N("MSK Express (m8g) data-written")
	case "msk_express_storage":
		return i18n.N("MSK Express storage")
	case "msk_tiered_storage":
		return i18n.N("MSK tiered storage")
	case "msk_tiered_read":
		return i18n.N("MSK tiered storage data retrieval")
	case "msk_serverless_partition_hour":
		return i18n.N("MSK Serverless partition-hour")
	case "msk_serverless_ingest":
		return i18n.N("MSK Serverless data-in")
	case "msk_serverless_read":
		return i18n.N("MSK Serverless data-out")
	case "msk_serverless_storage":
		return i18n.N("MSK Serverless storage")
	case "vpc_endpoint_interface_data":
		return i18n.N("VPC interface endpoint data-processing")
	case "vpc_endpoint_resource_data":
		return i18n.N("VPC resource endpoint data-processing")
	case "vpc_endpoint_gwlbe_data":
		return i18n.N("Gateway Load Balancer endpoint data-processing")
	case "opensearch_managed_storage":
		return i18n.N("OpenSearch managed storage")
	case "opensearch_io1_iops":
		return i18n.N("OpenSearch io1 provisioned IOPS")
	}
	return rateKey
}

// sumPerUnitUsage adds up several declared quantities (rate key, quantity
// pairs) priced by perUnitUsageMonthly.
func (p *PriceCatalog) sumPerUnitUsage(items ...perUnitItem) (float64, error) {
	total := 0.0
	for _, it := range items {
		m, err := p.perUnitUsageMonthly(it.key, it.qty)
		if err != nil {
			return 0, err
		}
		total += m
	}
	return total, nil
}

type perUnitItem struct {
	key string
	qty float64
}

var vpcEndpointDataKey = map[string]string{
	"vpc_endpoint_interface":           "vpc_endpoint_interface_data",
	"vpc_endpoint_resource":            "vpc_endpoint_resource_data",
	"vpc_endpoint_gatewayloadbalancer": "vpc_endpoint_gwlbe_data",
}

// tieredOrFlatUsageMonthly prices qty on rateKey's AWS volume ladder
// (usageRateTiers) when it has one, else at its flat per-unit rate. No
// rate at all can't be priced.
func (p *PriceCatalog) tieredOrFlatUsageMonthly(rateKey string, qty float64) (float64, error) {
	if tiers := p.usageRateTiers[rateKey]; len(tiers) > 0 {
		return tieredAmount(listPriceTiers(tiers, 0), qty), nil
	}
	return p.perUnitUsageMonthly(rateKey, qty)
}

// storedGBMonthlyRate is the per-GB-month rate a declared stored size
// (usage file monthly_stored_gb) is priced at, for the types otherwise
// priced from an assumed size.
func (p *PriceCatalog) storedGBMonthlyRate(t string) (float64, bool) {
	var rate float64
	switch t {
	case "s3_bucket":
		rate = p.s3MonthlyPerGB["standard"]
	case "ecr_repository":
		rate = p.ecrPerGBMonthly
	case "ecr_public_repository":
		rate = p.ecrPublicPerGBMonthly
	}
	return rate, rate > 0
}

// listPriceTiers turns an AWS price ladder into list price, with no
// per-account free allowance (user decision 2026-12-02: CloudCostTree
// never subtracts AWS free tiers, which are per account; the pricing-basis
// line says so). Leading $0 rungs are the free tier and go away, so the
// first paid rate starts at the first unit. freeAfter is a free allowance
// the ladder's rungs were counted after (Cognito's rungs start after its
// 10,000 free MAUs): every rung end moves back up by it.
func listPriceTiers(tiers []DataTransferTier, freeAfter float64) []DataTransferTier {
	out := make([]DataTransferTier, 0, len(tiers))
	for _, t := range tiers {
		if len(out) == 0 && t.PricePerGB == 0 && t.UpToGB > 0 {
			continue // a leading free rung
		}
		if t.UpToGB > 0 {
			t.UpToGB += freeAfter
		}
		out = append(out, t)
	}
	return out
}

// clusterStorageHourly prices a DocumentDB/Neptune cluster's storage from
// a declared stored GB (usage file monthly_stored_gb; no IaC attribute
// states it) and I/O requests (monthly_requests, standard storage only:
// I/O-Optimized has no per-I/O charge). Nothing declared: $0, logged.
func (p *PriceCatalog) clusterStorageHourly(resource model.Resource, prefix string) float64 {
	rateKey := prefix + "_storage"
	iopt := clusterStorageTypeIsIOOptimized(resource.ClusterStorageType)
	if iopt {
		rateKey = prefix + "_storage_iopt1"
	}
	rate, ok := p.usageBasedPerUnitRates[rateKey]
	if !ok {
		return 0
	}
	monthly := resource.StoredGB * rate
	if !iopt {
		monthly += resource.MonthlyUsageQuantity * p.usageBasedPerUnitRates[prefix+"_io"]
	}
	if monthly == 0 && !resource.DeclaredZeroUsage {
		devLogZero(resource, prefix+": storage not declared (usage file monthly_stored_gb, monthly_requests for I/Os)")
	}
	return monthlyToHourly(monthly)
}

// amplifyBuildMinuteRate is the per-minute build rate for an amplify_app's
// declared build size (job_config build_compute_type). Unset means
// STANDARD_8GB, AWS's documented default. An unrecognized size, or a size
// whose rate the catalog lacks for this region, is unpriced when build
// minutes are declared: never billed at another size's rate.
func (p *PriceCatalog) amplifyBuildMinuteRate(resource model.Resource) (float64, error) {
	if resource.AmplifyBuildMinutes == 0 {
		return 0, nil
	}
	size := strings.ToUpper(strings.TrimSpace(resource.AmplifyBuildComputeType))
	key := map[string]string{
		"":             "amplify_build_minute",
		"STANDARD_8GB": "amplify_build_minute",
		"LARGE_16GB":   "amplify_build_minute_large16gb",
		"XLARGE_72GB":  "amplify_build_minute_xlarge72gb",
	}[size]
	if resource.AmplifyBuildComputeType == model.AmplifyBuildComputeTypeUnresolved {
		return 0, unpricedf("amplify_app %q: build_compute_type is set but its value is not known here (computed at apply, an unresolved intrinsic, or a secret), so the build-minute rate is unknown", resource.Name)
	}
	if key == "" {
		return 0, unpricedf("amplify_app %q: unknown build_compute_type %q", resource.Name, resource.AmplifyBuildComputeType)
	}
	rate, ok := p.usageBasedPerUnitRates[key]
	if !ok {
		return 0, unpricedf("amplify_app %q: %s build rate not in the price catalog for this region", resource.Name, size)
	}
	return rate, nil
}

// GravitonOSPriced reports whether an "ec2" resource's operating system can
// be priced on newType (a Graviton type) from a real catalog rate: Linux
// always; RHEL/SUSE only when the catalog holds that OS's own rate for
// newType; Windows never (it doesn't run on Graviton, and the catalog has
// no such rate); an unsupported license never.
func (p *PriceCatalog) GravitonOSPriced(r model.Resource, newType string) bool {
	if r.OSUnsupported != "" {
		return false
	}
	os := strings.TrimSpace(strings.ToLower(r.OS))
	switch os {
	case "", "linux":
		return true
	case "windows":
		return false
	}
	if p == nil {
		return false
	}
	rate, ok := p.ec2NonLinuxHourly[os][strings.ToLower(newType)]
	return ok && rate > 0
}
