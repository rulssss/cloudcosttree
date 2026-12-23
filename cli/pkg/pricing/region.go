package pricing

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// fetchOptions carries the per-run tunables UpdateCatalog resolves from
// UpdateOptions (with defaults applied), passed down to fetchRegion.
type fetchOptions struct {
	EC2InstanceTypes   []string
	RDSInstanceClasses []string
}

// markResourceUnavailable records that AWS's Price List API was actually
// queried for key in this region and confirmed it has no rate here — as
// opposed to resource_hourly simply never having had an entry for key,
// which HourlyRate already treats as "not priced" (returns $0) rather than
// an error. It also clears any stale value resource_hourly might still hold
// for key (e.g. from before this project fetched real data at all, or from
// a region that used to sell this and stopped) so a wrong old number can
// never be shown as if it were current.
func markResourceUnavailable(out *cost.RegionalPrices, key string) {
	delete(out.ResourceHourly, key)
	for _, k := range out.UnavailableResourceTypes {
		if k == key {
			return
		}
	}
	out.UnavailableResourceTypes = append(out.UnavailableResourceTypes, key)
}

// markResourceAvailable is markResourceUnavailable's inverse, called on a
// successful fetch: it un-marks key in case a previous run recorded it
// unavailable and AWS has since started selling it here.
func markResourceAvailable(out *cost.RegionalPrices, key string) {
	for i, k := range out.UnavailableResourceTypes {
		if k == key {
			out.UnavailableResourceTypes = append(out.UnavailableResourceTypes[:i], out.UnavailableResourceTypes[i+1:]...)
			return
		}
	}
}

// isConfirmedUnavailable distinguishes the two very different reasons a
// fetch in this file can fail, so callers can call markResourceUnavailable
// only for the first one:
//
//  1. The bulk file (or, historically, the Query API call) was fetched
//     successfully and genuinely has zero matching products — every fetcher
//     in this package signals this with an error message containing "not
//     found" (see e.g. cloudWatchMetricMonthly, natGatewayPrices), the same
//     convention hasRetriableWarning already keys off of, including
//     bulkClient.region's own "no bulk price list found for region ..."
//     when AWS's index genuinely has no entry for a region (confirmed this
//     session: AmazonECRPublic has none for ap-southeast-1). This is AWS's
//     real, current answer: safe (and correct) to delete any stale cached
//     value and record the type as confirmed absent.
//  2. Anything else — a network error, a non-200 response, a malformed
//     download, ... — is a fetch that never got a real answer at all.
//     Treating this the same as case 1 was a real bug this project hit
//     under the old Query API (sustained pricing:GetProducts throttling
//     silently deleted ~48 previously-known-good resource_hourly rates
//     across most regions in one real update-prices run). fetchRegion's own
//     doc comment already promises "a failure fetching one dimension...
//     does not abort the region: base's existing value for that key is kept
//     as-is" — this function is what makes that actually true for the call
//     sites that touch markResourceUnavailable.
func isConfirmedUnavailable(err error) bool {
	return err != nil && strings.Contains(err.Error(), "not found")
}

// fetchRegion refreshes every AWS-sourced price dimension for one region,
// starting from base (that region's existing entry in the catalog file, or
// a zero-value RegionalPrices for a region not seen before) and overwriting
// only the fields this package knows how to fetch. Every other field —
// the heuristic resource_hourly entries this tool doesn't have a clean
// Price List mapping for (route53, kms, guardduty, ...), retention/backup
// scalars, dynamo_table_class_multiplier — is carried over from base
// untouched, so a partial or first-time catalog still ends up complete.
//
// A failure fetching one dimension (e.g. an instance type not sold in this
// region) is recorded as a warning and does not abort the region: base's
// existing value for that key is kept as-is.
//
// bc is AWS's public, credential-free Price List Bulk API — every service
// this catalog prices, including EC2 now (its bulk file is serialized
// across regions via bc's ec2Gate — see ec2BulkGate's doc comment — rather
// than fetched fully concurrently like every other service, since it's
// 47-480MB per region against a few MB for everything else).
func fetchRegion(ctx context.Context, bc *bulkClient, l *limiter, region string, base cost.RegionalPrices, opts fetchOptions) (cost.RegionalPrices, []string, []string) {
	out := cloneRegionalPrices(base)
	var warnings []string
	warn := func(format string, args ...any) {
		warnings = append(warnings, fmt.Sprintf(format, args...))
	}
	// Per-key price tables are rebuilt from what AWS publishes today, not
	// patched on top of the previous catalog: patching kept prices AWS no
	// longer publishes (found 2026-12-02: Reserved rates for g4ad, which AWS
	// stopped selling as RIs, survived every regeneration). A table that
	// comes back empty (a download that failed) keeps its previous values
	// below, with a warning.
	resetPerKeyMaps(&out)

	// EC2 (Linux baseline + OS multiplier). ec2Types widens opts.EC2InstanceTypes
	// with every current-generation type AWS actually sells here (see
	// effectiveEC2InstanceTypes) — same reasoning as RDS's widening below.
	ec2Types := effectiveEC2InstanceTypes(ctx, bc, region, opts.EC2InstanceTypes)
	var linuxBenchmarkPrice float64
	for _, instanceType := range ec2Types {
		var price float64
		err := l.do(ctx, func() error {
			var err error
			price, err = ec2LinuxPrice(ctx, bc, region, instanceType)
			return err
		})
		if err != nil {
			warn("%s: ec2 %s: %v", region, instanceType, err)
			continue
		}
		out.EC2Hourly[instanceType] = price
		if instanceType == ec2OSBenchmarkInstanceType {
			linuxBenchmarkPrice = price
		}
	}

	if vcpu, err := ec2InstanceVCPU(ctx, bc, region); err != nil {
		warn("%s: ec2 vcpu: %v", region, err)
	} else {
		out.EC2InstanceVCPU = vcpu
	}

	// EC2 Dedicated Instance tenancy (tenancy = "dedicated") — a real,
	// separate SKU from Shared tenancy's EC2Hourly above, see
	// ec2DedicatedLinuxPrice's doc comment. Not every instance type sells
	// dedicated tenancy (e.g. some newer/bare-metal types don't), so a
	// per-type failure here is expected and non-fatal, same as every other
	// per-dimension fetch in this function.
	for _, instanceType := range ec2Types {
		var price float64
		err := l.do(ctx, func() error {
			var err error
			price, err = ec2DedicatedLinuxPrice(ctx, bc, region, instanceType)
			return err
		})
		if err != nil {
			warn("%s: ec2 dedicated %s: %v", region, instanceType, err)
			continue
		}
		out.EC2DedicatedHourly[instanceType] = price
	}

	// EC2 1yr/no-upfront/standard Reserved Instance rates — the real
	// savings figure for ruleReservedCapacityCandidate (see
	// pkg/cost.PriceCatalog.ReservedSavingsHourly). A failure here just
	// leaves that instance type without a real reserved-savings number
	// (falls back to the unquantified nudge), same non-fatal treatment as
	// every other per-dimension fetch in this function.
	for _, instanceType := range ec2Types {
		var price float64
		err := l.do(ctx, func() error {
			var err error
			price, err = ec2LinuxReservedPrice(ctx, bc, region, instanceType)
			return err
		})
		if err != nil {
			warn("%s: ec2 reserved %s: %v", region, instanceType, err)
			continue
		}
		out.EC2ReservedHourly[instanceType] = price
	}

	// EMR's per-instance-hour markup fee, on top of EC2Hourly. Derived from
	// ec2Types (this run's actual, possibly-discovery-widened EC2 list),
	// not the static DefaultEMRInstanceTypes package var — the latter is
	// only ever as wide as the curated DefaultEC2InstanceTypes baseline
	// computed at package init, so it would silently miss whatever
	// effectiveEC2InstanceTypes discovered beyond that this run.
	for _, instanceType := range emrEligibleInstanceTypes(ec2Types) {
		var price float64
		err := l.do(ctx, func() error {
			var err error
			price, err = emrInstanceTypeHourly(ctx, bc, region, instanceType)
			return err
		})
		if err != nil {
			warn("%s: emr %s: %v", region, instanceType, err)
			continue
		}
		out.EMRInstanceTypeHourly[instanceType] = price
	}
	if linuxBenchmarkPrice == 0 {
		linuxBenchmarkPrice = out.EC2Hourly[ec2OSBenchmarkInstanceType]
	}
	if linuxBenchmarkPrice > 0 {
		var multipliers map[string]float64
		var osWarnings []string
		_ = l.do(ctx, func() error {
			multipliers, osWarnings = osMultipliers(ctx, bc, region, linuxBenchmarkPrice)
			return nil
		})
		for os, multiplier := range multipliers {
			out.OSHourlyMultiplier[os] = multiplier
		}
		warnings = append(warnings, osWarnings...)
	}

	// EC2 non-Linux (windows/rhel/sles) real per-instance-type rates — the
	// per-type counterpart to OSHourlyMultiplier's single m5.large-derived
	// scalar (see ec2NonLinuxHourlyPrices' doc comment). One pass over the
	// AmazonEC2 region file already fetched above; a failure leaves those
	// OSes unpriced in the region (HourlyRate never scales the Linux rate),
	// the same non-fatal treatment as every other per-dimension fetch here.
	if err := l.do(ctx, func() error {
		byOS, err := ec2NonLinuxHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		if out.EC2NonLinuxHourly == nil {
			out.EC2NonLinuxHourly = map[string]map[string]float64{}
		}
		for os, byType := range byOS {
			out.EC2NonLinuxHourly[os] = byType
		}
		return nil
	}); err != nil {
		warn("%s: ec2 non-linux os rates: %v", region, err)
	}

	// The same for Dedicated tenancy (aws_instance tenancy = "dedicated"):
	// its own real per-type rates, from the same region file.
	if err := l.do(ctx, func() error {
		byOS, err := ec2DedicatedNonLinuxHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		if out.EC2DedicatedNonLinuxHourly == nil {
			out.EC2DedicatedNonLinuxHourly = map[string]map[string]float64{}
		}
		for os, byType := range byOS {
			out.EC2DedicatedNonLinuxHourly[os] = byType
		}
		return nil
	}); err != nil {
		warn("%s: ec2 dedicated non-linux os rates: %v", region, err)
	}

	// EBS: volumes, provisioned IOPS, provisioned throughput, snapshots.
	if err := l.do(ctx, func() error {
		volumes, err := ebsMonthlyPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		for volumeType, price := range volumes {
			out.EBSMonthlyPerGB[volumeType] = price
		}
		return nil
	}); err != nil {
		warn("%s: ebs volumes: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := ebsIOPSPricePerUnitMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.IOPSPricePerUnitMonthly = price
		return nil
	}); err != nil {
		warn("%s: ebs iops: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := ebsThroughputPricePerMBpsMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.ThroughputPricePerMBpsMonthly = price
		return nil
	}); err != nil {
		warn("%s: ebs throughput: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := ebsGP3IOPSPricePerUnitMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.EBSGP3IOPSPricePerUnitMonthly = price
		return nil
	}); err != nil {
		warn("%s: ebs gp3 iops: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		tiers, err := ebsIO2IOPSTieredPricePerUnitMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.EBSIO2IOPSTieredPricePerUnitMonthly = tiers
		return nil
	}); err != nil {
		warn("%s: ebs io2 iops tiers: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := ebsSnapshotPricePerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.SnapshotSizePricePerGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: ebs snapshot: %v", region, err)
	}

	// RDS: per-class instance hourly + Multi-AZ multiplier. rdsClasses
	// widens opts.RDSInstanceClasses with every current-generation class
	// AWS actually sells here (see effectiveRDSInstanceClasses) — a bulk
	// file already carries the service's whole regional catalog, so
	// pricing every real class costs nothing extra beyond the one file
	// fetch rdsInstancePrice's first call already caches.
	rdsClasses := effectiveRDSInstanceClasses(ctx, bc, region, opts.RDSInstanceClasses, rdsMultiAZBenchmarkEngine, "Single-AZ")
	var singleAZBenchmarkPrice float64
	for _, instanceClass := range rdsClasses {
		var price float64
		err := l.do(ctx, func() error {
			var err error
			price, err = rdsInstancePrice(ctx, bc, region, instanceClass, rdsMultiAZBenchmarkEngine, "Single-AZ")
			return err
		})
		if err != nil {
			warn("%s: rds %s: %v", region, instanceClass, err)
			continue
		}
		out.RDSInstanceHourly[instanceClass] = price
		if instanceClass == rdsMultiAZBenchmarkClass {
			singleAZBenchmarkPrice = price
		}
	}

	// RDS 1yr/no-upfront/standard Reserved Instance rates, same benchmark
	// engine/Single-AZ basis as the on-demand loop above (see
	// rdsInstanceReservedPrice's doc comment) — the real savings
	// figure for ruleReservedCapacityCandidate.
	for _, instanceClass := range rdsClasses {
		var price float64
		err := l.do(ctx, func() error {
			var err error
			price, err = rdsInstanceReservedPrice(ctx, bc, region, instanceClass, rdsMultiAZBenchmarkEngine)
			return err
		})
		if err != nil {
			warn("%s: rds reserved %s: %v", region, instanceClass, err)
			continue
		}
		out.RDSReservedHourly[instanceClass] = price
	}
	if singleAZBenchmarkPrice == 0 {
		singleAZBenchmarkPrice = out.RDSInstanceHourly[rdsMultiAZBenchmarkClass]
	}
	if err := l.do(ctx, func() error {
		multiplier, err := rdsMultiAZMultiplier(ctx, bc, region, singleAZBenchmarkPrice)
		if err != nil {
			return err
		}
		out.MultiAZMultiplier = multiplier
		return nil
	}); err != nil {
		warn("%s: rds multi-az multiplier: %v", region, err)
	}

	// Real per-engine/edition Multi-AZ multipliers -- only for the specific
	// combinations round 15's research confirmed genuinely differ from the
	// MySQL-benchmarked global scalar above (see
	// rdsMultiAZMultiplierForEdition's doc comment). Each combo failing
	// independently (e.g. SQL Server Express genuinely has no Multi-AZ
	// offering to price) just leaves that one key out of the map -- callers
	// fall back to the global MultiAZMultiplier for any key not present,
	// same soft-fail posture as every other fetch in this file.
	for key, combo := range rdsEditionMultiAZCombos {
		if err := l.do(ctx, func() error {
			multiplier, err := rdsMultiAZMultiplierForEdition(ctx, bc, region, combo.dbEngine, combo.dbEdition, combo.licenseModel)
			if err != nil {
				return err
			}
			out.RDSMultiAZMultiplierByEngine[key] = multiplier
			return nil
		}); err != nil {
			warn("%s: rds multi-az multiplier (%s): %v", region, key, err)
		}
	}

	// Real per-engine/edition BASE compute rates (on-demand + 1yr no-upfront
	// Reserved) -- fixes the bigger, more fundamental bug rdsMultiAZ
	// MultiplierByEngine's fetch above doesn't touch at all: every non-MySQL
	// engine's whole compute rate, not just its Multi-AZ premium, was priced
	// against MySQL (see rdsBaseRateEngineCombos' doc comment). Reuses
	// rdsEditionInstanceClasses/rdsInstancePriceForEdition/
	// rdsInstanceReservedPriceForEdition, the exact same fetch machinery
	// rdsMultiAZMultiplierForEdition above already relies on, just called
	// across every class instead of one representative benchmark class.
	for key, combo := range rdsBaseRateEngineCombos {
		classes, err := rdsEditionInstanceClasses(ctx, bc, region, combo.dbEngine, combo.dbEdition, combo.licenseModel, "Single-AZ")
		if err != nil {
			warn("%s: rds base rate classes (%s): %v", region, key, err)
			continue
		}
		onDemand := make(map[string]float64, len(classes))
		reserved := make(map[string]float64, len(classes))
		for _, instanceClass := range classes {
			if err := l.do(ctx, func() error {
				price, err := rdsInstancePriceForEdition(ctx, bc, region, instanceClass, combo.dbEngine, combo.dbEdition, combo.licenseModel, "Single-AZ")
				if err != nil {
					return err
				}
				onDemand[instanceClass] = price
				return nil
			}); err != nil {
				warn("%s: rds base rate (%s/%s): %v", region, key, instanceClass, err)
			}
			if err := l.do(ctx, func() error {
				price, err := rdsInstanceReservedPriceForEdition(ctx, bc, region, instanceClass, combo.dbEngine, combo.dbEdition, combo.licenseModel)
				if err != nil {
					return err
				}
				reserved[instanceClass] = price
				return nil
			}); err != nil {
				warn("%s: rds base reserved rate (%s/%s): %v", region, key, instanceClass, err)
			}
		}
		if len(onDemand) > 0 {
			out.RDSInstanceHourlyByEngine[key] = onDemand
		}
		if len(reserved) > 0 {
			out.RDSReservedHourlyByEngine[key] = reserved
		}
	}

	// Real RDS Custom base compute rates -- a genuinely separate real SKU
	// axis (deploymentModel=="Custom") from every rdsBaseRateEngineCombos
	// entry above, confirmed against the real bulk offer file to run ~20%
	// higher than the identical standard engine/edition/license combo at
	// the same instance class (see rdsCustomBaseRateEngineCombos' doc
	// comment). Kept in its own RDSCustomInstanceHourly table, keyed by
	// engine string alone, rather than folded into RDSInstanceHourlyByEngine
	// above -- see that doc comment for why a license-keyed lookup is
	// unreliable for Custom specifically. Custom SKUs never set
	// currentGeneration at all (confirmed against the real bulk offer file),
	// so this uses rdsCustomEditionInstanceClasses/
	// rdsCustomInstancePriceForEdition instead of
	// rdsEditionInstanceClasses/rdsInstancePriceForEdition, which both
	// require it.
	for key, combo := range rdsCustomBaseRateEngineCombos {
		classes, err := rdsCustomEditionInstanceClasses(ctx, bc, region, combo)
		if err != nil {
			warn("%s: rds custom base rate classes (%s): %v", region, key, err)
			continue
		}
		onDemand := make(map[string]float64, len(classes))
		for _, instanceClass := range classes {
			if err := l.do(ctx, func() error {
				price, err := rdsCustomInstancePriceForEdition(ctx, bc, region, instanceClass, combo)
				if err != nil {
					return err
				}
				onDemand[instanceClass] = price
				return nil
			}); err != nil {
				warn("%s: rds custom base rate (%s/%s): %v", region, key, instanceClass, err)
			}
		}
		if len(onDemand) > 0 {
			out.RDSCustomInstanceHourly[key] = onDemand
		}
	}
	// Non-Aurora "Multi-AZ DB cluster" (aws_rds_cluster + db_cluster_instance_class,
	// MySQL/PostgreSQL) bundled whole-cluster compute rates — deploymentOption
	// "Multi-AZ (readable standbys)". A distinct real SKU from the Single-AZ
	// instance rate above (~2.8-3.0x it, family-dependent), previously unpriced
	// entirely — see RDSMultiAZClusterInstanceHourly's doc comment.
	if err := l.do(ctx, func() error {
		prices, err := rdsMultiAZClusterInstancePrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.RDSMultiAZClusterInstanceHourly = prices
		return nil
	}); err != nil {
		warn("%s: rds multi-az db cluster instance rates: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		perGBMonth, err := rdsBackupStoragePricePerGBMonth(ctx, bc, region)
		if err != nil {
			return err
		}
		// HourlyRate's rds/rds_cluster backup block treats this field as a
		// $/GB-day rate (multiplied directly by resource.BackupDays, a
		// retention-day count) -- convert AWS's real $/GB-month rate using
		// the same days-per-month basis cost.HoursPerMonth (730) already
		// implies (730/24), so this stays consistent with the rest of the
		// catalog's monthly-hours convention instead of introducing a
		// second, differently-rounded day-length constant.
		out.RDSBackupRetentionPricePerGBDay = perGBMonth / (cost.HoursPerMonth / 24.0)
		return nil
	}); err != nil {
		warn("%s: rds backup storage: %v", region, err)
	}

	// RDS Proxy: real $/vCPU-hour rate + the DB-instance-class -> vCPU
	// table HourlyRate's "rds_proxy" case sums the proxy's targets against.
	// Non-fatal like every other per-dimension fetch here — an absent rate
	// or table just leaves rds_proxy on its flat 2-vCPU assumed baseline.
	if err := l.do(ctx, func() error {
		rate, err := rdsProxyPerVCPUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.RDSProxyPerVCPUHourly = rate
		return nil
	}); err != nil {
		warn("%s: rds proxy per-vcpu rate: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := rdsExtendedSupportHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.RDSExtendedSupportHourly = prices
		return nil
	}); err != nil {
		warn("%s: rds extended support prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := elastiCacheExtendedSupportHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.ElastiCacheExtendedSupportHourly = prices
		return nil
	}); err != nil {
		warn("%s: elasticache extended support prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		vcpu, err := rdsInstanceVCPU(ctx, bc, region)
		if err != nil {
			return err
		}
		out.RDSInstanceVCPU = vcpu
		return nil
	}); err != nil {
		warn("%s: rds instance vcpu: %v", region, err)
	}

	// DocumentDB: per-class instance hourly (docdbStorageTypeBenchmark
	// basis, see its own doc comment) + real backup storage rate — replaces
	// the older single flat db.r5.large-only figure with a real per-class
	// map, same reasoning as RDS's own per-class loop above. Classes are
	// entirely discovered from the bulk file (no curated fallback list to
	// widen, unlike RDS/EC2) — DocumentDB's real instance class catalog is
	// small and stable enough that discovery alone is reliable.
	docdbClasses, err := docdbInstanceClassesInRegion(ctx, bc, region)
	if err != nil {
		warn("%s: docdb instance classes: %v", region, err)
	}
	for _, instanceClass := range docdbClasses {
		var price float64
		err := l.do(ctx, func() error {
			var err error
			price, err = documentDBInstancePrice(ctx, bc, region, instanceClass)
			return err
		})
		if err != nil {
			warn("%s: docdb %s: %v", region, instanceClass, err)
			continue
		}
		out.DocDBInstanceHourly[instanceClass] = price
	}
	// I/O-Optimized storage basis: a real, separate rate from the Standard
	// basis above (see documentDBInstanceIOOptimizedPrices' doc comment) —
	// consulted only when a docdb_cluster_instance's owning cluster's real
	// declared storage_type resolves to "iopt1" via pkg/parser's
	// ClusterStorageType cross-reference (see cost.PriceCatalog.HourlyRate's
	// "docdb_cluster_instance" case).
	if err := l.do(ctx, func() error {
		prices, err := documentDBInstanceIOOptimizedPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DocDBInstanceHourlyIOOptimized = prices
		return nil
	}); err != nil {
		warn("%s: docdb io-optimized: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		perGBMonth, err := docdbBackupStoragePricePerGBMonth(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DocDBBackupRetentionPricePerGBDay = perGBMonth / (cost.HoursPerMonth / 24.0)
		return nil
	}); err != nil {
		warn("%s: docdb backup storage: %v", region, err)
	}

	// Neptune: per-class instance hourly (neptuneVolumeTypeBenchmark basis,
	// see its own doc comment) — replaces the older single flat
	// db.r5.large-only figure with a real per-class map, same reasoning as
	// DocumentDB's own per-class loop above.
	neptuneClasses, err := neptuneInstanceClassesInRegion(ctx, bc, region)
	if err != nil {
		warn("%s: neptune instance classes: %v", region, err)
	}
	for _, instanceClass := range neptuneClasses {
		var price float64
		err := l.do(ctx, func() error {
			var err error
			price, err = neptuneInstancePrice(ctx, bc, region, instanceClass)
			return err
		})
		if err != nil {
			warn("%s: neptune %s: %v", region, instanceClass, err)
			continue
		}
		out.NeptuneInstanceHourly[instanceClass] = price
	}
	// I/O Optimized storage basis: a real, separate rate from the Standard
	// basis above (see neptuneInstanceIOOptimizedPrices' doc comment) —
	// same "consulted only via ClusterStorageType" posture as DocumentDB's
	// own I/O-Optimized fetch above.
	if err := l.do(ctx, func() error {
		prices, err := neptuneInstanceIOOptimizedPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.NeptuneInstanceHourlyIOOptimized = prices
		return nil
	}); err != nil {
		warn("%s: neptune io-optimized: %v", region, err)
	}

	// Provisioned Aurora per-instance-class rates (Standard + I/O-Optimized
	// bases) — rds_cluster_instance's real compute rate, ~1.12-1.21x the
	// RDS-MySQL rate it used to fall through to. One pass over the
	// AmazonRDS region file; non-fatal.
	if err := l.do(ctx, func() error {
		standard, ioOptimized, pgStandard, pgIOOptimized, err := auroraInstancePrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.AuroraInstanceHourly = standard
		out.AuroraInstanceHourlyIOOptimized = ioOptimized
		out.AuroraPostgreSQLInstanceHourly = pgStandard
		out.AuroraPostgreSQLInstanceHourlyIOOptimized = pgIOOptimized
		return nil
	}); err != nil {
		warn("%s: aurora instance rates: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		mysql, postgresql, err := auroraInstanceReservedPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.AuroraInstanceReservedHourly = mysql
		out.AuroraPostgreSQLInstanceReservedHourly = postgresql
		return nil
	}); err != nil {
		warn("%s: aurora reserved rates: %v", region, err)
	}
	// generate-prices updates an existing catalog in place (clones `base`,
	// only overwrites what it successfully re-fetches) rather than
	// rebuilding from scratch, so the old flat resource_hourly figure this
	// catalog used to fall back to for every neptune_cluster_instance would
	// otherwise linger indefinitely as dead, confusing data — HourlyRate's
	// "neptune_cluster_instance" case no longer reads it at all (see
	// neptuneInstanceHourly's doc comment), so it's safe to delete outright.
	delete(out.ResourceHourly, "neptune_cluster_instance")

	if err := l.do(ctx, func() error {
		gp3IOPS, gp3Throughput, io1IOPS, io2IOPS, err := rdsProvisionedIOPSThroughputPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.RDSGP3IOPSPricePerUnitMonthly = gp3IOPS
		out.RDSGP3ThroughputPricePerMBpsMonthly = gp3Throughput
		out.RDSIO1IOPSPricePerUnitMonthly = io1IOPS
		out.RDSIO2IOPSPricePerUnitMonthly = io2IOPS
		return nil
	}); err != nil {
		warn("%s: rds provisioned iops/throughput: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		singleAZ, multiAZ, err := rdsStoragePerGBMonthPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.RDSStorageSingleAZPerGBMonth = singleAZ
		out.RDSStorageMultiAZPerGBMonth = multiAZ
		return nil
	}); err != nil {
		warn("%s: rds storage: %v", region, err)
	}

	// Network: ELB family, NAT Gateway, Elastic IP, internet data transfer out.
	lbTypes := []string{"elb", "alb", "nlb", "gwlb"}
	if err := l.do(ctx, func() error {
		prices, err := elbHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for lbType, price := range prices {
			out.ResourceHourly[lbType] = price
			markResourceAvailable(&out, lbType)
		}
		return nil
	}); err != nil {
		warn("%s: load balancers: %v", region, err)
		if isConfirmedUnavailable(err) {
			for _, lbType := range lbTypes {
				markResourceUnavailable(&out, lbType)
			}
		}
	}
	if err := l.do(ctx, func() error {
		prices, err := elbLCUHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for lbType, price := range prices {
			out.LCUHourlyRate[lbType] = price
		}
		return nil
	}); err != nil {
		warn("%s: load balancer LCU: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := elbDataProcessedPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.ELBDataProcessedPerGB = price
		return nil
	}); err != nil {
		warn("%s: classic ELB data processing: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		hourly, perGB, err := natGatewayPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.ResourceHourly["nat_gateway"] = hourly
		out.NATDataPricePerGB = perGB
		markResourceAvailable(&out, "nat_gateway")
		return nil
	}); err != nil {
		warn("%s: nat gateway: %v", region, err)
		if isConfirmedUnavailable(err) {
			markResourceUnavailable(&out, "nat_gateway")
		}
	}
	if err := l.do(ctx, func() error {
		perGB, err := transitGatewayDataPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.TransitGatewayDataPricePerGB = perGB
		return nil
	}); err != nil {
		warn("%s: transit gateway data processing: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		perGB, err := cloudWANVPCDataPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.CloudWANVPCDataPricePerGB = perGB
		return nil
	}); err != nil {
		warn("%s: cloud wan vpc attachment data processing: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		perGB, err := cloudWANS2SVPNDataPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.CloudWANS2SVPNDataPricePerGB = perGB
		return nil
	}); err != nil {
		warn("%s: cloud wan site-to-site vpn attachment data processing: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		hourly, err := elasticIPHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.ResourceHourly["eip"] = hourly
		out.ElasticIPsPriceMonthly = hourly * cost.HoursPerMonth
		markResourceAvailable(&out, "eip")
		return nil
	}); err != nil {
		warn("%s: elastic ip: %v", region, err)
		if isConfirmedUnavailable(err) {
			markResourceUnavailable(&out, "eip")
		}
	}
	if err := l.do(ctx, func() error {
		price, err := dataOutPricePerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DataOutPricePerGB = price
		if tiers, err := dataOutTiers(ctx, bc, region); err == nil {
			out.DataOutTiersPerGB = tiers
		}
		return nil
	}); err != nil {
		warn("%s: data transfer out: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := crossAZDataPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.CrossAZDataPricePerGB = price
		return nil
	}); err != nil {
		warn("%s: cross-AZ regional data transfer: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		rates, err := interRegionDataOutPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.InterRegionDataOutPerGB = rates
		return nil
	}); err != nil {
		warn("%s: inter-region data transfer out: %v", region, err)
	}
	// Inbound data transfer: read from AWS like every other rate (it was a
	// hard-coded 0 before; AWS publishes it, $0.000 per GB in us-east-1,
	// 2026-12-01). If AWS ever charges for it, the next regeneration has it.
	if err := l.do(ctx, func() error {
		price, err := dataInPricePerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DataInPricePerGB = price
		return nil
	}); err != nil {
		warn("%s: data transfer in: %v", region, err)
	}

	// DynamoDB provisioned capacity.
	if err := l.do(ctx, func() error {
		price, err := dynamoRCUPriceMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DynamoRCUPricePerUnitMonthly = price
		return nil
	}); err != nil {
		warn("%s: dynamodb rcu: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := dynamoWCUPriceMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DynamoWCUPricePerUnitMonthly = price
		return nil
	}); err != nil {
		warn("%s: dynamodb wcu: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := dynamoRWCUPriceMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DynamoRWCUPricePerUnitMonthly = price
		return nil
	}); err != nil {
		warn("%s: dynamodb rwcu: %v", region, err)
	}
	// Standard-Infrequent-Access table class and table storage (see
	// dynamoIARCUPriceMonthly, dynamoStorageTiers).
	for _, f := range []struct {
		name  string
		fetch func(context.Context, *bulkClient, string) (float64, error)
		dst   *float64
	}{
		{"dynamodb ia rcu", dynamoIARCUPriceMonthly, &out.DynamoIARCUPricePerUnitMonthly},
		{"dynamodb ia wcu", dynamoIAWCUPriceMonthly, &out.DynamoIAWCUPricePerUnitMonthly},
		{"dynamodb ia rwcu", dynamoIARWCUPriceMonthly, &out.DynamoIARWCUPricePerUnitMonthly},
	} {
		if err := l.do(ctx, func() error {
			price, err := f.fetch(ctx, bc, region)
			if err != nil {
				return err
			}
			*f.dst = price
			return nil
		}); err != nil {
			warn("%s: %s: %v", region, f.name, err)
		}
	}
	if err := l.do(ctx, func() error {
		tiers, err := dynamoStorageTiers(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DynamoStorageTiers = tiers
		return nil
	}); err != nil {
		warn("%s: dynamodb storage: %v", region, err)
	}

	// S3 and EFS storage classes.
	if err := l.do(ctx, func() error {
		prices, err := s3MonthlyPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		for class, price := range prices {
			out.S3MonthlyPerGB[class] = price
		}
		return nil
	}); err != nil {
		warn("%s: s3: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		perThousand, err := s3IntelligentTieringMonitoringPer1kObjectsMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.S3IntelligentTieringMonitoringPer1kObjectsMonthly = perThousand
		return nil
	}); err != nil {
		warn("%s: s3 intelligent-tiering monitoring fee: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := efsMonthlyPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		for class, price := range prices {
			out.EFSMonthlyPerGB[class] = price
		}
		return nil
	}); err != nil {
		warn("%s: efs: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := efsProvisionedThroughputPerMibpsMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.EFSProvisionedThroughputPerMibpsMonthly = price
		return nil
	}); err != nil {
		warn("%s: efs provisioned throughput: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxWindowsPerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxWindowsPerGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx windows: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxWindowsMultiAZPerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxWindowsMultiAZPerGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx windows multi-az: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxWindowsThroughputCapacityPerMibpsMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxWindowsThroughputCapacityPerMibpsMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx windows throughput capacity: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxWindowsMultiAZThroughputCapacityPerMibpsMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxWindowsMultiAZThroughputCapacityPerMibpsMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx windows multi-az throughput capacity: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := lightsailBundleMonthlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for bundle, price := range prices {
			out.LightsailBundleMonthly[bundle] = price
		}
		return nil
	}); err != nil {
		warn("%s: lightsail: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := lightsailWindowsBundleMonthlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for bundle, price := range prices {
			out.LightsailWindowsBundleMonthly[bundle] = price
		}
		return nil
	}); err != nil {
		warn("%s: lightsail windows: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := lightsailDatabaseBundleMonthlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for bundle, price := range prices {
			out.LightsailDatabaseBundleMonthly[bundle] = price
		}
		return nil
	}); err != nil {
		warn("%s: lightsail database: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := workspacesMonthlyPrices(ctx, bc, region, "AlwaysOn")
		if err != nil {
			return err
		}
		for computeType, price := range prices {
			out.WorkspacesAlwaysOnMonthly[computeType] = price
		}
		return nil
	}); err != nil {
		warn("%s: workspaces always-on: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := workspacesMonthlyPrices(ctx, bc, region, "AutoStop")
		if err != nil {
			return err
		}
		for computeType, price := range prices {
			out.WorkspacesAutoStopBaseMonthly[computeType] = price
		}
		return nil
	}); err != nil {
		warn("%s: workspaces auto-stop: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := codebuildFleetGeneralHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.CodeBuildFleetGeneralHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: codebuild fleet general: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := codebuildFleetCustomInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.CodeBuildFleetCustomInstanceHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: codebuild fleet custom instance: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := codebuildFleetAttributeBasedHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.CodeBuildFleetAttributeBasedHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: codebuild fleet attribute-based: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := sagemakerAppInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.SageMakerAppInstanceHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: sagemaker app instance: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := sagemakerAppTensorBoardHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.SageMakerAppTensorBoardHourly = price
		return nil
	}); err != nil {
		warn("%s: sagemaker app tensorboard: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := sagemakerAppCanvasSessionHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.SageMakerAppCanvasSessionHourly = price
		return nil
	}); err != nil {
		warn("%s: sagemaker app canvas: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := mediaConvertReservedSlotMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.MediaConvertReservedSlotMonthly = price
		return nil
	}); err != nil {
		warn("%s: mediaconvert reserved slot: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := mediaLiveInputHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.MediaLiveInputHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: medialive input: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := mediaLiveOutputHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.MediaLiveOutputHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: medialive output: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := daxNodeHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for nodeType, price := range prices {
			out.DAXNodeHourly[nodeType] = price
		}
		return nil
	}); err != nil {
		warn("%s: dax: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := mqBrokerHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, instancePrices := range prices {
			out.MQBrokerHourlyByEngine[key] = instancePrices
		}
		return nil
	}); err != nil {
		warn("%s: mq: %v", region, err)
	}
	// Directory Service: real per-type/size/edition hourly rate table (see
	// directoryServiceHourlyPrices' doc comment) — replaces the older single
	// "Microsoft AD"/"Standard" resourceHourly benchmark, so directory_service
	// no longer appears in fetchMiscResourceHourly's generic flat-rate list.
	if err := l.do(ctx, func() error {
		prices, err := directoryServiceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DirectoryServiceHourly = prices
		return nil
	}); err != nil {
		warn("%s: directory service: %v", region, err)
	}
	// QuickSight: real flat per-user monthly rate table (see
	// quickSightUserRoleMonthlyPrices' doc comment) — round 25's new
	// resource type, no prior resourceHourly benchmark existed for it.
	if err := l.do(ctx, func() error {
		prices, err := quickSightUserRoleMonthlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.QuickSightUserMonthly = prices
		return nil
	}); err != nil {
		warn("%s: quicksight: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := backupVaultWarmStorageGBMonthlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for resourceType, price := range prices {
			out.BackupVaultWarmStorageGBMonthly[resourceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: backup vault warm storage: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := backupVaultColdStorageGBMonthlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for resourceType, price := range prices {
			out.BackupVaultColdStorageGBMonthly[resourceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: backup vault cold storage: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		rates, err := backupApplianceFees(ctx, bc, region)
		if err != nil {
			return err
		}
		out.BackupApplianceNodeMonthly = rates.NodeMonthly
		out.BackupApplianceSnapshotFee = rates.SnapshotFee
		out.BackupApplianceLogBackupRecoveryPointHourly = rates.LogBackupRecoveryPointHourly
		out.BackupApplianceCopyToAppliancePerGB = rates.CopyToAppliancePerGB
		return nil
	}); err != nil {
		warn("%s: backup appliance fees: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := sagemakerNotebookHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.SageMakerNotebookHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: sagemaker notebook: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := sagemakerEndpointHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.SageMakerEndpointHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: sagemaker endpoint: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := sagemakerMLStorageGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.SageMakerMLStorageGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: sagemaker ML storage: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := kinesisAnalyticsRunningStorageGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.KinesisAnalyticsRunningStorageGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: kinesis analytics running storage: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := cloudSearchInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.CloudSearchInstanceHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: cloudsearch: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := finSpaceKxNodeHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.FinSpaceKxNodeHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: finspace: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := lightsailContainerServicePowerHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for power, price := range prices {
			out.LightsailContainerServicePowerHourly[power] = price
		}
		return nil
	}); err != nil {
		warn("%s: lightsail container service: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := appStreamImageBuilderInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.AppStreamImageBuilderInstanceHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: appstream image builder: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := apiGatewayStageCacheHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for size, price := range prices {
			out.APIGatewayStageCacheHourly[size] = price
		}
		return nil
	}); err != nil {
		warn("%s: api gateway stage cache: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := directConnectPortHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for bandwidth, price := range prices {
			out.DirectConnectPortHourly[bandwidth] = price
		}
		return nil
	}); err != nil {
		warn("%s: direct connect: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := mwaaComponentHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.MWAAComponentHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: mwaa: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := ecrPerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.ECRPerGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: ecr: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxLustrePerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxLustrePerGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx lustre: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxLustreScratchPerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxLustreScratchPerGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx lustre scratch: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		rates, err := fsxLustreStorageTierPerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxLustreStorageTierPerGBMonthly = rates
		return nil
	}); err != nil {
		warn("%s: fsx lustre storage tiers: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, freeGB, err := ecrPublicStorageRate(ctx, bc, region)
		if err != nil {
			return err
		}
		out.ECRPublicPerGBMonthly = price
		out.ECRPublicFreeGBMonthly = freeGB
		return nil
	}); err != nil {
		warn("%s: ecr public: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxOpenZFSPerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxOpenZFSPerGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx openzfs: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxOpenZFSMultiAZPerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxOpenZFSMultiAZPerGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx openzfs multi-az: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxOpenZFSThroughputCapacityPerMibpsMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxOpenZFSThroughputCapacityPerMibpsMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx openzfs throughput capacity: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxOpenZFSMultiAZThroughputCapacityPerMibpsMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxOpenZFSMultiAZThroughputCapacityPerMibpsMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx openzfs multi-az throughput capacity: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxONTAPPerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxONTAPPerGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx ontap: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxONTAPMultiAZPerGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxONTAPMultiAZPerGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx ontap multi-az: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxONTAPThroughputCapacityPerMibpsMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxONTAPThroughputCapacityPerMibpsMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx ontap throughput capacity: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fsxONTAPMultiAZThroughputCapacityPerMibpsMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxONTAPMultiAZThroughputCapacityPerMibpsMonthly = price
		return nil
	}); err != nil {
		warn("%s: fsx ontap multi-az throughput capacity: %v", region, err)
	}

	// FSx per-deployment-option provisioned throughput + user-provisioned
	// SSD IOPS rates (the deployment-generation / HA-topology-aware
	// counterpart to the coarse single-vs-multi scalars above — see
	// fsxProvisionedRates' doc comment). One pass over the AmazonFSx region
	// file; non-fatal like every other per-dimension fetch here.
	if err := l.do(ctx, func() error {
		throughput, iops, err := fsxProvisionedRates(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FSxProvisionedThroughputPerMibpsMonthly = throughput
		out.FSxProvisionedIOPSPerMonthly = iops
		return nil
	}); err != nil {
		warn("%s: fsx provisioned throughput/iops: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := auroraServerlessV2ACUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.AuroraServerlessV2ACUHourly = price
		return nil
	}); err != nil {
		warn("%s: aurora serverless v2: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := auroraServerlessV2IOOptimizedACUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.AuroraServerlessV2ACUHourlyIOOptimized = price
		return nil
	}); err != nil {
		warn("%s: aurora serverless v2 io-optimized: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := auroraServerlessV1ACUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.AuroraServerlessV1ACUHourly = price
		return nil
	}); err != nil {
		warn("%s: aurora serverless v1: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		standard, memOptimized, err := glueDPUHourlyRates(ctx, bc, region)
		if err != nil {
			return err
		}
		out.GlueStandardDPUHourly = standard
		out.GlueMemoryOptimizedDPUHourly = memOptimized
		return nil
	}); err != nil {
		warn("%s: glue: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := mskBrokerInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.MSKBrokerInstanceHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: msk broker instance prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := mskStorageGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.MSKStorageGBMonthly = price
		return nil
	}); err != nil {
		warn("%s: msk storage: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := mskStorageThroughputPerMibpsMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.MSKStorageThroughputPerMibpsMonthly = price
		return nil
	}); err != nil {
		warn("%s: msk storage throughput: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		ecpuHourly, storageGBHourly, err := elastiCacheServerlessRates(ctx, bc, region)
		if err != nil {
			return err
		}
		for engine, price := range ecpuHourly {
			out.ElastiCacheServerlessECPUHourly[engine] = price
		}
		for engine, price := range storageGBHourly {
			out.ElastiCacheServerlessStorageGBHourly[engine] = price
		}
		return nil
	}); err != nil {
		warn("%s: elasticache serverless: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := redshiftNodeInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.RedshiftNodeInstanceHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: redshift node instance prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := redshiftNodeInstanceReservedPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.RedshiftNodeInstanceReservedHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: redshift reserved node prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := openSearchInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.OpenSearchInstanceHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: opensearch instance prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := openSearchExtendedSupportHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.OpenSearchExtendedSupportHourly = prices
		return nil
	}); err != nil {
		warn("%s: opensearch extended support prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := openSearchInstanceReservedPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.OpenSearchInstanceReservedHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: opensearch reserved instance prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := openSearchStorageGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		for volumeType, price := range prices {
			out.OpenSearchStorageGBMonthly[volumeType] = price
		}
		return nil
	}); err != nil {
		warn("%s: opensearch storage prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := elastiCacheNodeEngineHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.ElastiCacheNodeEngineHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: elasticache node/engine prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := elastiCacheNodeEngineReservedPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.ElastiCacheNodeEngineReservedHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: elasticache reserved node prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := m2InstanceEngineHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.M2InstanceEngineHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: m2 instance/engine prices: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := timestreamInfluxDBInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.TimestreamInfluxDBInstanceHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: timestream influxdb: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := timestreamInfluxDBInstanceMultiAZHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.TimestreamInfluxDBInstanceMultiAZHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: timestream influxdb multi-az: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		rates, err := timestreamInfluxDBStorageGBMonthly(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range rates {
			out.TimestreamInfluxDBStorageGBMonthly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: timestream influxdb storage: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := kendraIndexEditionHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for edition, price := range prices {
			out.KendraIndexEditionHourly[edition] = price
		}
		return nil
	}); err != nil {
		warn("%s: kendra: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		rates, err := kendraCapacityUnitHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for kind, price := range rates {
			out.KendraCapacityUnitHourly[kind] = price
		}
		return nil
	}); err != nil {
		warn("%s: kendra capacity units: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := memoryDBNodeEngineHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.MemoryDBNodeEngineHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: memorydb: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := memoryDBNodeEngineReservedPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.MemoryDBNodeEngineReservedHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: memorydb reserved: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := managedBlockchainNodeHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.ManagedBlockchainNodeHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: managed blockchain: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := gameliftInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.GameLiftInstanceHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: gamelift: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := neptuneServerlessNCUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.NeptuneServerlessNCUHourly = price
		return nil
	}); err != nil {
		warn("%s: neptune serverless: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fargateVCPUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FargateVCPUHourly = price
		return nil
	}); err != nil {
		warn("%s: fargate vcpu: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fargateGBHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FargateGBHourly = price
		return nil
	}); err != nil {
		warn("%s: fargate gb: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fargateARMVCPUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FargateARMVCPUHourly = price
		return nil
	}); err != nil {
		warn("%s: fargate arm vcpu: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fargateARMGBHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FargateARMGBHourly = price
		return nil
	}); err != nil {
		warn("%s: fargate arm gb: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fargateWindowsVCPUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FargateWindowsVCPUHourly = price
		return nil
	}); err != nil {
		warn("%s: fargate windows vcpu: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fargateWindowsGBHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FargateWindowsGBHourly = price
		return nil
	}); err != nil {
		warn("%s: fargate windows gb: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fargateWindowsOSHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FargateWindowsOSHourly = price
		return nil
	}); err != nil {
		warn("%s: fargate windows os license fee: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := fargateEphemeralStorageGBHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.FargateEphemeralStorageGBHourly = price
		return nil
	}); err != nil {
		warn("%s: fargate ephemeral storage: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := openSearchServerlessOCUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.OpenSearchServerlessOCUHourly = price
		return nil
	}); err != nil {
		warn("%s: opensearch serverless: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := dmsReplicationInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.DMSInstanceHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: dms: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := dmsReplicationInstanceMultiAZHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.DMSInstanceMultiAZHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: dms multi-az: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := dmsServerlessDCUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DMSServerlessDCUHourly = price
		return nil
	}); err != nil {
		warn("%s: dms serverless dcu: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := dmsServerlessDCUMultiAZHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.DMSServerlessDCUMultiAZHourly = price
		return nil
	}); err != nil {
		warn("%s: dms serverless dcu multi-az: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := appStreamFleetInstanceHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for instanceType, price := range prices {
			out.AppStreamFleetInstanceHourly[instanceType] = price
		}
		return nil
	}); err != nil {
		warn("%s: appstream: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := ec2DedicatedHostFamilyHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for family, price := range prices {
			out.EC2DedicatedHostFamilyHourly[family] = price
		}
		return nil
	}); err != nil {
		warn("%s: ec2 dedicated host: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := neptuneAnalyticsGraphNCUHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.NeptuneAnalyticsGraphNCUHourly = price
		return nil
	}); err != nil {
		warn("%s: neptune analytics: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := neptuneAnalyticsGraphHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		out.NeptuneAnalyticsGraphHourly = prices
		return nil
	}); err != nil {
		warn("%s: neptune analytics sizes: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := qBusinessIndexEditionHourlyPrices(ctx, bc, region)
		if err != nil {
			return err
		}
		for edition, price := range prices {
			out.QBusinessIndexEditionHourly[edition] = price
		}
		return nil
	}); err != nil {
		warn("%s: q business: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		prices, err := bedrockProvisionedThroughputModelHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		for key, price := range prices {
			out.BedrockProvisionedThroughputModelHourly[key] = price
		}
		return nil
	}); err != nil {
		warn("%s: bedrock provisioned throughput: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := lambdaProvisionedConcurrencyGBSecondHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.LambdaProvisionedConcurrencyGBSecondHourly = price
		return nil
	}); err != nil {
		warn("%s: lambda provisioned concurrency: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		price, err := lambdaProvisionedConcurrencyARMGBSecondHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.LambdaProvisionedConcurrencyARMGBSecondHourly = price
		return nil
	}); err != nil {
		warn("%s: lambda arm provisioned concurrency: %v", region, err)
	}

	// Flat-rate "resource_hourly" services that have a genuine fixed AWS
	// price (no assumed usage volume needed) — see fetchMiscResourceHourly.
	fetchMiscResourceHourly(ctx, bc, l, region, &out, warn)
	fetchUsageBasedResourceHourly(ctx, bc, l, region, &out, warn)
	// Before the fallbacks, which derive values from these tables.
	restored := restoreEmptyMaps(&out, base)
	for _, field := range restored {
		warn("%s: %s: nothing fetched this run, previous prices kept", region, field)
	}
	fetchFallbackResourceHourly(&out)

	return out, warnings, restored
}

// sharedRateMaps aren't rebuilt wholesale. ResourceHourly and
// UsageBasedPerUnitRates are filled by many independent fetchers, each of
// which removes its own key when AWS confirms it absent
// (markResourceUnavailable) and keeps it on a transient failure.
// DynamoTableClassMultiplier isn't fetched at all; it's carried over.
var sharedRateMaps = map[string]bool{"ResourceHourly": true, "UsageBasedPerUnitRates": true, "DynamoTableClassMultiplier": true}

// resetPerKeyMaps empties every per-key price table of out (every map field
// except sharedRateMaps), so it's rebuilt only from this run's AWS rows.
func resetPerKeyMaps(out *cost.RegionalPrices) {
	v := reflect.ValueOf(out).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if f.Kind() == reflect.Map && !sharedRateMaps[v.Type().Field(i).Name] {
			f.Set(reflect.MakeMap(f.Type()))
		}
	}
}

// restoreEmptyMaps puts back base's values for every per-key table this run
// left empty: nothing fetched means the file couldn't be read (or the table
// isn't fetched at all), not that AWS stopped selling everything in it.
// Returns the JSON names of the tables it restored.
func restoreEmptyMaps(out *cost.RegionalPrices, base cost.RegionalPrices) []string {
	ov, bv := reflect.ValueOf(out).Elem(), reflect.ValueOf(base)
	var restored []string
	for i := 0; i < ov.NumField(); i++ {
		f, field := ov.Field(i), ov.Type().Field(i)
		if f.Kind() != reflect.Map || sharedRateMaps[field.Name] || f.Len() > 0 || bv.Field(i).Len() == 0 {
			continue
		}
		f.Set(deepCopyValue(bv.Field(i)))
		restored = append(restored, strings.Split(field.Tag.Get("json"), ",")[0])
	}
	return restored
}

// deepCopyValue copies maps and slices recursively, so the restored table
// never shares memory with base.
func deepCopyValue(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Map:
		c := reflect.MakeMapWithSize(v.Type(), v.Len())
		for _, k := range v.MapKeys() {
			c.SetMapIndex(k, deepCopyValue(v.MapIndex(k)))
		}
		return c
	case reflect.Slice:
		c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(c, v)
		return c
	default:
		return v
	}
}

// fetchMiscResourceHourly refreshes the subset of resource_hourly entries
// that have a real, fixed AWS on-demand rate: a per-cluster/per-node/
// per-key/per-secret/per-zone/per-metric charge that doesn't depend on
// traffic or invocation volume, unlike services AWS bills purely per-request
// or per-GB (Lambda, SQS, SNS, API Gateway, CloudFront, GuardDuty,
// SecurityHub, Config, CloudTrail, Kinesis, ECS) — those stay as this
// catalog's pre-existing heuristic estimates, since a flat number for them
// would still hinge entirely on an assumed traffic volume this package has
// no real basis for (no more grounded than the heuristic it'd replace).
//
// cloudwatch_log_group is the one exception blending both worlds: its price
// dimension really is per-GB, but a modest, explicitly-documented ~1GB/month
// ingestion assumption converts it into this catalog's flat-rate model
// while still anchoring the per-GB price itself to a real AWS rate.
func fetchMiscResourceHourly(ctx context.Context, bc *bulkClient, l *limiter, region string, out *cost.RegionalPrices, warn func(format string, args ...any)) {
	assumedLogGBPerMonth := cost.AssumedLogGBPerMonth

	fetchers := []struct {
		key     string
		monthly bool
		fetch   func(context.Context, *bulkClient, string) (float64, error)
	}{
		{"eks_cluster", false, eksClusterHourly},
		{"transit_gateway", false, transitGatewayVPCAttachmentHourly},
		// transit_gateway_connect/transit_gateway_peering are real, separate
		// SKUs from the VPC attachment above (same $0.05/hr rate, but a
		// distinct "operation" attribute) — see their fetchers' doc comments
		// for why "operation" is used instead of the ambiguous
		// "attachmentType". Kept as their own resourceHourly keys (matching
		// their own model.Resource.Type) rather than folding into
		// "transit_gateway", so no pkg/cost changes are needed.
		{"transit_gateway_connect", false, transitGatewayConnectAttachmentHourly},
		{"transit_gateway_peering", false, transitGatewayPeeringAttachmentHourly},
		// AWS Cloud WAN attachments: same flat-per-attachment-hour shape as
		// Transit Gateway above (a genuinely separate SKU set from
		// "AWSCloudWAN", not a reuse of "AmazonVPC"'s TGW SKUs), one
		// resourceHourly key per real, separate operation. See
		// service_cloudwan.go's fetch functions for the confirmed bulk-API
		// evidence. cloudwan_vpc_attachment/cloudwan_s2s_vpn_attachment also
		// get a real per-GB data-processing rate (fetched separately below,
		// same two-part shape as transit_gateway/TGWDataGB) —
		// cloudwan_connect_attachment/cloudwan_tgw_peering have no such SKU
		// at all, so no pkg/cost changes are needed for either of those two.
		{"cloudwan_vpc_attachment", false, cloudWANVPCAttachmentHourly},
		{"cloudwan_connect_attachment", false, cloudWANConnectAttachmentHourly},
		{"cloudwan_s2s_vpn_attachment", false, cloudWANS2SVPNAttachmentHourly},
		{"cloudwan_tgw_peering", false, cloudWANTGWPeeringHourly},
		// cloudwan_core_network is the per-edge-location rate; pkg/cost.
		// HourlyRate's "cloudwan_core_network" case multiplies this by the
		// resource's real CloudWANCoreNetworkEdges count (defaulting to 1
		// when unresolved) -- see service_cloudwan.go's
		// cloudWANCoreNetworkEdgeHourly doc comment.
		{"cloudwan_core_network", false, cloudWANCoreNetworkEdgeHourly},
		// vpn_gateway (the Virtual Private Gateway itself) deliberately has
		// no entry here -- AWS never bills it separately from the
		// aws_vpn_connection attached to it, see pkg/cost.HourlyRate's
		// "vpn_gateway" case (a confirmed $0) for why a catalog entry here
		// used to double-bill every real VPN deployment.
		{"vpn_connection", false, vpnConnectionHourly},
		// vpn_connection_large is vpn_connection's real, separate "large"
		// tunnel_bandwidth SKU (~12x pricier) — see
		// pkg/pricing.vpnConnectionLargeBandwidthHourly's doc comment.
		// Deliberately its own resourceHourly key (not a new RegionalPrices
		// field) since HourlyRate's "vpn_connection" case just needs a
		// second flat lookup, same mechanism vpc_endpoint's 4 keys use.
		{"vpn_connection_large", false, vpnConnectionLargeBandwidthHourly},
		// vpc_endpoint_type genuinely changes both whether AWS charges
		// anything at all and, when it does, the exact rate — so this is 4
		// separate flat-rate entries, not 1, keyed by the "vpc_endpoint_"
		// + lowercased-type strings pkg/cost.HourlyRate's "vpc_endpoint"
		// case remaps a real declared vpc_endpoint_type into (see that
		// case's doc comment).
		{"vpc_endpoint_gateway", false, vpcGatewayEndpointHourly},
		{"vpc_endpoint_interface", false, vpcInterfaceEndpointHourly},
		{"vpc_endpoint_gatewayloadbalancer", false, vpcGatewayLoadBalancerEndpointHourly},
		{"vpc_endpoint_resource", false, vpcResourceEndpointHourly},
		{"route53_zone", true, route53HostedZoneMonthly},
		// servicediscovery_service: per registered instance; HourlyRate
		// multiplies it by model.Resource.CloudMapRegisteredInstances.
		{"servicediscovery_service", true, cloudMapInstanceMonthly},
		{"route53_health_check", true, route53HealthCheckMonthly},
		// route53_health_check_option is the real, separate per-optional-
		// feature surcharge (HTTPS/string matching/fast interval/latency
		// measurement each stack independently) — see
		// pkg/cost.HourlyRate's "route53_health_check" case for how a real
		// declared health check's feature count multiplies this on top of
		// the flat rate above.
		{"route53_health_check_option", true, route53HealthCheckOptionMonthly},
		{"route53_health_check_nonaws", true, route53NonAWSHealthCheckMonthly},
		{"route53_health_check_option_nonaws", true, route53NonAWSHealthCheckOptionMonthly},
		// fms_policy is real and identical across every protection type
		// (Round 7 sweep) — see fmsPolicyMonthly's doc comment for the one
		// documented exception (Shield Advanced subscribers) this can't
		// resolve from a declared resource alone.
		{"fms_policy", true, fmsPolicyMonthly},
		// route53recoverycontrolconfig_cluster matches Terraform's real
		// resource name (note CloudFormation/Pulumi both drop the "config"
		// suffix — AWS::Route53RecoveryControl::Cluster,
		// aws:route53recoverycontrol/cluster:Cluster — confirmed live, not
		// assumed from the Terraform name).
		{"route53recoverycontrolconfig_cluster", false, route53RecoveryControlClusterHourly},
		{"kms_key", true, kmsKeyMonthly},
		{"workmail_user", true, workMailUserMonthly},
		{"shield_subscription", true, shieldSubscriptionMonthly},
		{"athena_capacity_reservation", false, athenaCapacityReservationPerDPUHourly},
		{"secretsmanager", true, secretsManagerSecretMonthly},
		{"cloudwatch_metric_alarm", true, cloudWatchMetricMonthly},
		{"kinesis_stream", false, kinesisStreamShardHourly},
		{"kinesis_stream_ondemand", false, kinesisStreamOnDemandHourly},
		{"kinesis_stream_extended_retention", false, kinesisExtendedRetentionShardHourly},
		{"kinesis_stream_consumer", false, kinesisEnhancedFanoutConsumerShardHourly},
		{"ecs_service", false, fargateTaskHourly},
		{"ecs_task_definition", false, fargateTaskHourly},
		// eks_fargate_profile reuses ecs_service/ecs_task_definition's exact
		// same fargateTaskHourly fetch — EKS Fargate and ECS Fargate bill
		// the same underlying Fargate compute at the same per-vCPU/per-GB
		// rate and minimum task size (see fargateTaskHourly's doc comment),
		// so there's no separate EKS-specific rate to fetch.
		{"eks_fargate_profile", false, fargateTaskHourly},
		{"network_firewall", false, networkFirewallEndpointHourly},
		{"waf_web_acl", true, wafWebACLMonthly},
		// waf_web_acl_rule is the real, separate $1/mo-per-rule surcharge —
		// see PriceCatalog.HourlyRate's "waf_web_acl" handling for how a
		// real declared rule count (model.Resource.WAFRuleCount) multiplies
		// this on top of the flat rate above, same mechanism
		// route53_health_check_option already uses for route53_health_check.
		{"waf_web_acl_rule", true, wafWebACLRuleMonthly},
		{"cloudhsm", false, cloudHSMHourly},
		{"route53_resolver_endpoint", false, route53ResolverEndpointHourly},
		{"transfer_server", false, transferServerHourly},
		{"acm_pca_general_purpose", true, acmPCAGeneralPurposeMonthly},
		{"acm_pca_short_lived_certificate", true, acmPCAShortLivedCertificateMonthly},
		// acm_certificate_export_standard/wildcard are the real, separate
		// public-certificate export surcharge (a distinct "ACM" bulk
		// service code, not "AWSCertificateManager") — see
		// acmExportableCertificateStandardDomainMonthly's doc comment for
		// the former $7/$79 rates ($0 since 2026-12-01) and why they're
		// divided by 12 here.
		{"acm_certificate_export_standard", true, acmExportableCertificateStandardDomainMonthly},
		{"acm_certificate_export_wildcard", true, acmExportableCertificateWildcardDomainMonthly},
		{"kinesis_analytics_application", false, kinesisAnalyticsKPUHourly},
		{"apprunner_service", false, appRunnerServiceHourly},
		{"ssm_parameter_advanced", false, ssmAdvancedParameterHourly},
		{"mskconnect_connector", false, mskConnectMCUHourly},
		{"docdb_elastic_cluster", false, docdbElasticVCPUHourly},
		{"codepipeline", true, codePipelineActivePipelineMonthly},
		{"redshiftserverless_workgroup", false, redshiftServerlessRPUHourly},
		{"storagegateway_fsx_smb", false, storageGatewayFSxSMBHourly},
		{"msk_serverless_cluster", false, mskServerlessClusterHourly},
		{"ec2_client_vpn_endpoint", false, clientVPNEndpointHourly},
		{"verifiedaccess_endpoint", false, verifiedAccessHTTPEndpointHourly},
		{"verifiedaccess_endpoint_non_http", false, verifiedAccessNonHTTPEndpointHourly},
		{"vpclattice_service", false, vpcLatticeServiceHourly},
		{"prometheus_scraper", false, prometheusScraperHourly},
		{"eks_capability_ack", false, eksCapabilityACKHourly},
		{"eks_capability_kro", false, eksCapabilityKROHourly},
		{"eks_capability_argocd", false, eksCapabilityArgoCDHourly},
		{"eks_extended_support", false, eksExtendedSupportHourly},
		// cloudwatch_alarm/cloudwatch_alarm_highres/cloudwatch_composite_alarm
		// are real, flat per-resource monthly fees -- no --with-usage
		// wiring needed at all, unlike round 15's Step Functions/CloudWatch
		// Log Group (both genuinely usage-metered). See
		// PriceCatalog.HourlyRate's "cloudwatch_alarm" case for how a real
		// declared period under 60 seconds (model.Resource.
		// CloudWatchAlarmHighResolution) redirects to the highres rate.
		{"cloudwatch_alarm", true, cloudWatchAlarmStandardMonthly},
		{"cloudwatch_alarm_highres", true, cloudWatchAlarmHighResolutionMonthly},
		{"cloudwatch_composite_alarm", true, cloudWatchCompositeAlarmMonthly},
		// synthetics_canary_per_run is a real, flat $/run rate (not an
		// hourly figure) -- pkg/cost.HourlyRate's "synthetics_canary" case
		// multiplies it by a real runs/month figure derived from the
		// resource's own declared schedule.expression, same "raw per-unit
		// rate stored directly" mechanism kinesis_stream_extended_retention
		// above uses. See service_synthetics.go's syntheticsCanaryPerRun
		// doc comment for the confirmed SKUs/rates.
		{"synthetics_canary_per_run", false, syntheticsCanaryPerRun},
		// EMR Serverless's 5 real per-hour worker-capacity rates (x86 vCPU/
		// memory/storage, plus the separate ARM vCPU/memory rates -- storage
		// has no ARM variant, see service_emrserverless.go's doc comment).
		// pkg/cost.HourlyRate's "emrserverless_application_worker_group"
		// case sums worker_count * (cpu*vcpu_rate + memory*memory_rate +
		// disk*storage_rate) per real declared initial_capacity entry.
		{"emrserverless_vcpu", false, emrServerlessVCPUHourly},
		{"emrserverless_memory_gb", false, emrServerlessMemoryGBHourly},
		{"emrserverless_storage_gb", false, emrServerlessStorageGBHourly},
		{"emrserverless_arm_vcpu", false, emrServerlessARMVCPUHourly},
		{"emrserverless_arm_memory_gb", false, emrServerlessARMMemoryGBHourly},
	}

	for _, f := range fetchers {
		if err := l.do(ctx, func() error {
			price, err := f.fetch(ctx, bc, region)
			if err != nil {
				return err
			}
			if f.monthly {
				price = monthlyToHourly(price)
			}
			out.ResourceHourly[f.key] = price
			markResourceAvailable(out, f.key)
			return nil
		}); err != nil {
			warn("%s: %s: %v", region, f.key, err)
			if isConfirmedUnavailable(err) {
				markResourceUnavailable(out, f.key)
			}
		}
	}

	if err := l.do(ctx, func() error {
		perGB, err := cloudWatchLogIngestionPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.ResourceHourly["cloudwatch_log_group"] = monthlyToHourly(perGB * assumedLogGBPerMonth)
		markResourceAvailable(out, "cloudwatch_log_group")
		return nil
	}); err != nil {
		warn("%s: cloudwatch_log_group: %v", region, err)
		if isConfirmedUnavailable(err) {
			markResourceUnavailable(out, "cloudwatch_log_group")
		}
	}
}

func monthlyToHourly(monthly float64) float64 {
	return monthly / cost.HoursPerMonth
}

// fetchUsageBasedResourceHourly refreshes the resource_hourly entries for
// services AWS bills purely by request/event/GB, with no fixed capacity
// charge of any kind — Lambda, SQS, SNS, API Gateway, CloudFront, GuardDuty,
// SecurityHub, Config, CloudTrail, Kinesis Firehose. Each one's per-unit
// rate is always a real, freshly-fetched AWS price; the monthly figure it's
// turned into additionally assumes a modest usage volume (see the
// assumedMonthly* constants in service_usage.go) since this catalog only
// has room for one flat number per resource type, not a full usage-based
// cost model — the flat number is honest about being an estimate for a
// small workload, not a promise of what any specific account will pay.
func fetchUsageBasedResourceHourly(ctx context.Context, bc *bulkClient, l *limiter, region string, out *cost.RegionalPrices, warn func(format string, args ...any)) {
	perUnitFetchers := []struct {
		key            string
		assumedMonthly float64
		fetch          func(context.Context, *bulkClient, string) (float64, error)
	}{
		{"kinesis_firehose", cost.AssumedMonthlyGB, kinesisFirehosePerGB},
		{"api_gateway", cost.AssumedMonthlyRequests, apiGatewayPerRequest},
		{"api_gateway_http", cost.AssumedMonthlyRequests, apiGatewayHttpPerRequest},
		{"guardduty", cost.AssumedMonthlyEvents, guardDutyPerEvent},
		{"securityhub", cost.AssumedMonthlyComplianceChecks, securityHubPerCheck},
		{"config", cost.AssumedMonthlyConfigItems, configPerItem},
		{"cloudtrail", cost.AssumedMonthlyEvents, cloudTrailPerEvent},
		{"sqs", cost.AssumedMonthlyRequests, sqsPerRequest},
		{"sqs_fifo", cost.AssumedMonthlyRequests, sqsFifoPerRequest},
		{"sns", cost.AssumedMonthlyRequests, snsPerRequest},
		{"sns_fifo", cost.AssumedMonthlyRequests, snsFifoPerRequest},
	}

	if out.UsageRateTiers == nil {
		out.UsageRateTiers = map[string][]cost.DataTransferTier{}
	}
	for _, spec := range usageTierSpecs {
		if err := l.do(ctx, func() error {
			ladder, err := usageRateTiers(ctx, bc, region, spec)
			if err != nil {
				return err
			}
			if ladder != nil {
				out.UsageRateTiers[spec.key] = ladder
			}
			return nil
		}); err != nil {
			warn("%s: %v", region, err)
		}
	}

	for _, c := range []struct{ service, prefix string }{{"AmazonDocDB", "docdb_cluster"}, {"AmazonNeptune", "neptune_cluster"}} {
		if err := l.do(ctx, func() error {
			rates, err := clusterStorageRates(ctx, bc, region, c.service, c.prefix)
			if err != nil {
				return err
			}
			for k, v := range rates {
				out.UsageBasedPerUnitRates[k] = v
			}
			return nil
		}); err != nil {
			warn("%s: %s storage: %v", region, c.prefix, err)
		}
	}
	if err := l.do(ctx, func() error {
		perGB, err := redshiftServerlessStorageRate(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["redshiftserverless_storage"] = perGB
		return nil
	}); err != nil {
		warn("%s: redshift serverless storage: %v", region, err)
	}

	if err := l.do(ctx, func() error {
		rates, err := amplifyHostingRates(ctx, bc, region)
		if err != nil {
			return err
		}
		for k, v := range rates {
			out.UsageBasedPerUnitRates[k] = v
		}
		return nil
	}); err != nil {
		warn("%s: amplify: %v", region, err)
	}

	if err := l.do(ctx, func() error {
		perExecution, free, err := cloudFrontFunctionRate(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["cloudfront_function"] = perExecution
		out.CloudFrontFunctionFreeExecutions = free
		return nil
	}); err != nil {
		warn("%s: cloudfront functions: %v", region, err)
	}

	if err := l.do(ctx, func() error {
		tiers, freeMAU, err := cognitoMAUTiers(ctx, bc, region)
		if err != nil {
			return err
		}
		out.CognitoMAUTiers = tiers
		out.CognitoFreeMAU = freeMAU
		return nil
	}); err != nil {
		warn("%s: cognito: %v", region, err)
	}

	if err := l.do(ctx, func() error {
		perCall, err := cloudMapAPICallPrice(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["servicediscovery_service"] = perCall
		return nil
	}); err != nil {
		warn("%s: cloud map api calls: %v", region, err)
	}

	for _, f := range perUnitFetchers {
		if err := l.do(ctx, func() error {
			perUnit, err := f.fetch(ctx, bc, region)
			if err != nil {
				return err
			}
			out.ResourceHourly[f.key] = monthlyToHourly(perUnit * f.assumedMonthly)
			// Keep the raw per-unit rate too — PriceCatalog.UsageBasedMonthly
			// multiplies it by a real, resource-specific volume (a --usage
			// file, or --with-usage's live CloudWatch data for Lambda)
			// instead of this fetcher's own assumedMonthly baseline.
			out.UsageBasedPerUnitRates[f.key] = perUnit
			markResourceAvailable(out, f.key)
			return nil
		}); err != nil {
			warn("%s: %s: %v", region, f.key, err)
			if isConfirmedUnavailable(err) {
				markResourceUnavailable(out, f.key)
			}
		}
	}

	// datasync_task deliberately gets no ResourceHourly heuristic entry,
	// unlike every other usage-based type in perUnitFetchers above: it's a
	// brand-new resource type with no established "typical volume" to
	// assume, so a bare price without --with-usage would just be an
	// invented number. Only the raw per-unit rate is stored;
	// PriceCatalog.HourlyRate's "datasync_task" case returns ErrUnpriced
	// (not a heuristic guess) when no real MonthlyUsageQuantity is set.
	if err := l.do(ctx, func() error {
		perGB, err := dataSyncPerGBPrice(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["datasync_task"] = perGB
		markResourceAvailable(out, "datasync_task")
		return nil
	}); err != nil {
		warn("%s: datasync_task: %v", region, err)
		if isConfirmedUnavailable(err) {
			markResourceUnavailable(out, "datasync_task")
		}
	}

	// kinesis_video_stream: same "no ResourceHourly heuristic" posture as
	// datasync_task above, plus a second rate (storage, $/GB-month) on top
	// of the usual single per-unit rate — see
	// PriceCatalog.UsageBasedMonthly's "kinesis_video_stream" case for how
	// both combine with real ingestion data and the resource's own
	// declared retention hours.
	if err := l.do(ctx, func() error {
		perGB, err := kinesisVideoIngestPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["kinesis_video_stream"] = perGB
		markResourceAvailable(out, "kinesis_video_stream")
		return nil
	}); err != nil {
		warn("%s: kinesis_video_stream ingestion: %v", region, err)
		if isConfirmedUnavailable(err) {
			markResourceUnavailable(out, "kinesis_video_stream")
		}
	}
	if err := l.do(ctx, func() error {
		perGBMonth, err := kinesisVideoStoragePerGBMonth(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["kinesis_video_stream_storage"] = perGBMonth
		return nil
	}); err != nil {
		warn("%s: kinesis_video_stream storage: %v", region, err)
	}

	// Per-unit rates of declared usage (Kinesis Data Streams traffic, MSK
	// Express and Serverless data, storage and partitions).
	for _, spec := range usagePerUnitRateSpecs {
		if err := l.do(ctx, func() error {
			rate, err := usagePerUnitRate(ctx, bc, region, spec.service, spec.usageType, spec.operation)
			if err != nil {
				return err
			}
			out.UsageBasedPerUnitRates[spec.key] = rate
			return nil
		}); err != nil {
			warn("%s: %s: %v", region, spec.key, err)
		}
	}

	// step_functions: same "no ResourceHourly heuristic" posture as
	// datasync_task above -- a brand-new resource type with no established
	// "typical volume" to assume. Standard workflows go through the
	// standard usageBasedNonLambdaRates single-rate path (like sqs/sns/
	// api_gateway); "step_functions_express" is a second, structurally
	// separate rate for Express workflows (see UsageBasedMonthly's
	// "step_functions" case for the STANDARD/EXPRESS redirect).
	if err := l.do(ctx, func() error {
		perTransition, err := stepFunctionsStateTransitionPrice(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["step_functions"] = perTransition
		markResourceAvailable(out, "step_functions")
		return nil
	}); err != nil {
		warn("%s: step_functions state transition: %v", region, err)
		if isConfirmedUnavailable(err) {
			markResourceUnavailable(out, "step_functions")
		}
	}
	if err := l.do(ctx, func() error {
		perRequest, err := stepFunctionsExpressRequestPrice(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["step_functions_express"] = perRequest
		return nil
	}); err != nil {
		warn("%s: step_functions express request: %v", region, err)
	}

	// cloudwatch_log_group: same "no ResourceHourly heuristic" posture as
	// datasync_task above, plus a second rate (storage, $/GB-month) on top
	// of the usual single per-unit rate -- same two-rate shape as
	// kinesis_video_stream above. The "_ia" variants are the Infrequent
	// Access log class's genuinely separate, cheaper rates (see
	// UsageBasedMonthly's "cloudwatch_log_group" case for the STANDARD/
	// INFREQUENT_ACCESS redirect).
	if err := l.do(ctx, func() error {
		perGB, err := cloudWatchLogsIngestPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["cloudwatch_log_group"] = perGB
		markResourceAvailable(out, "cloudwatch_log_group")
		return nil
	}); err != nil {
		warn("%s: cloudwatch_log_group ingestion: %v", region, err)
		if isConfirmedUnavailable(err) {
			markResourceUnavailable(out, "cloudwatch_log_group")
		}
	}
	if err := l.do(ctx, func() error {
		perGBMonth, err := cloudWatchLogsStoragePerGBMonth(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["cloudwatch_log_group_storage"] = perGBMonth
		return nil
	}); err != nil {
		warn("%s: cloudwatch_log_group storage: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		perGB, err := cloudWatchLogsIAIngestPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["cloudwatch_log_group_ia"] = perGB
		return nil
	}); err != nil {
		warn("%s: cloudwatch_log_group IA ingestion: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		perGBMonth, err := cloudWatchLogsIAStoragePerGBMonth(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["cloudwatch_log_group_ia_storage"] = perGBMonth
		return nil
	}); err != nil {
		warn("%s: cloudwatch_log_group IA storage: %v", region, err)
	}

	// aurora_dsql_cluster: real per-DPU rate goes through the standard
	// usageBasedNonLambdaRates single-rate path (like sqs/sns/api_gateway
	// above); storage is a second, purely additive rate — see
	// PriceCatalog.UsageBasedMonthly's "aurora_dsql_cluster" case. No
	// ResourceHourly heuristic for either: a brand-new resource type with
	// no established "typical DPU consumption" to assume.
	if err := l.do(ctx, func() error {
		perDPU, err := auroraDSQLPerDPU(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["aurora_dsql_cluster"] = perDPU
		markResourceAvailable(out, "aurora_dsql_cluster")
		return nil
	}); err != nil {
		warn("%s: aurora_dsql_cluster DPU: %v", region, err)
		if isConfirmedUnavailable(err) {
			markResourceUnavailable(out, "aurora_dsql_cluster")
		}
	}
	if err := l.do(ctx, func() error {
		perGBMonth, err := auroraDSQLStoragePerGBMonth(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["aurora_dsql_cluster_storage"] = perGBMonth
		return nil
	}); err != nil {
		warn("%s: aurora_dsql_cluster storage: %v", region, err)
	}

	// rds_cluster (classic Aurora, not Aurora DSQL): real per-GB-month
	// storage rate, standard and I/O-Optimized — purely additive on top of
	// the cluster's existing compute pricing (flat instance rate or
	// Serverless ACU, both already priced without this), populated only
	// under --with-usage since Aurora's real Terraform schema has no
	// static size attribute at all. See PriceCatalog.HourlyRate's
	// "rds_cluster" case.
	if err := l.do(ctx, func() error {
		perGBMonth, err := auroraStoragePerGBMonth(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["rds_cluster_storage"] = perGBMonth
		return nil
	}); err != nil {
		warn("%s: rds_cluster storage: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		perGBMonth, err := auroraIOOptimizedStoragePerGBMonth(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["rds_cluster_storage_iopt1"] = perGBMonth
		return nil
	}); err != nil {
		warn("%s: rds_cluster I/O-Optimized storage: %v", region, err)
	}

	// dynamodb_table on-demand: real per-request-unit rates, stored as the
	// generic UsageBasedPerUnitRates["dynamodb_table"] (read) plus a
	// "_write" companion (write) — see PriceCatalog.UsageBasedMonthly's
	// "dynamodb_table" on-demand case. No separate ResourceHourly heuristic
	// needed: dynamodb_table already has one (built above from the assumed
	// RCU/WCU baseline), shared by both provisioned and on-demand mode as
	// their common "nothing real declared" fallback.
	if err := l.do(ctx, func() error {
		perRRU, err := dynamoOnDemandReadRequestUnitPrice(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["dynamodb_table"] = perRRU
		return nil
	}); err != nil {
		warn("%s: dynamodb_table on-demand read: %v", region, err)
	}
	if err := l.do(ctx, func() error {
		perWRU, err := dynamoOnDemandWriteRequestUnitPrice(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["dynamodb_table_write"] = perWRU
		return nil
	}); err != nil {
		warn("%s: dynamodb_table on-demand write: %v", region, err)
	}
	for key, fetch := range map[string]func(context.Context, *bulkClient, string) (float64, error){
		"dynamodb_table_ia":       dynamoIAOnDemandReadRequestUnitPrice,
		"dynamodb_table_ia_write": dynamoIAOnDemandWriteRequestUnitPrice,
	} {
		if err := l.do(ctx, func() error {
			price, err := fetch(ctx, bc, region)
			if err != nil {
				return err
			}
			out.UsageBasedPerUnitRates[key] = price
			return nil
		}); err != nil {
			if isConfirmedUnavailable(err) {
				delete(out.UsageBasedPerUnitRates, key)
			}
			warn("%s: %s on-demand: %v", region, key, err)
		}
	}

	if err := l.do(ctx, func() error {
		perGB, err := cloudFrontPerGBOut(ctx, bc, region)
		if err != nil {
			return err
		}
		monthly := monthlyToHourly(perGB * cost.AssumedMonthlyGB)
		out.ResourceHourly["cloudfront"] = monthly
		out.ResourceHourly["cloudfront_distribution"] = monthly
		out.UsageBasedPerUnitRates["cloudfront"] = perGB
		out.UsageBasedPerUnitRates["cloudfront_distribution"] = perGB
		markResourceAvailable(out, "cloudfront")
		markResourceAvailable(out, "cloudfront_distribution")
		return nil
	}); err != nil {
		warn("%s: cloudfront: %v", region, err)
		if isConfirmedUnavailable(err) {
			markResourceUnavailable(out, "cloudfront")
			markResourceUnavailable(out, "cloudfront_distribution")
		}
	}

	if err := l.do(ctx, func() error {
		perRequest, perGBSecond, perGBSecondARM, perEphemeralGBSecond, perEphemeralGBSecondARM, err := lambdaRatesUSD(ctx, bc, region)
		if err != nil {
			return err
		}
		monthly := float64(cost.AssumedMonthlyRequests)*perRequest + cost.AssumedLambdaGBSeconds*perGBSecond
		out.ResourceHourly["lambda_function"] = monthlyToHourly(monthly)
		out.UsageBasedPerUnitRates["lambda_function"] = perRequest
		out.LambdaPerGBSecondUSD = perGBSecond
		out.LambdaPerGBSecondARMUSD = perGBSecondARM
		out.LambdaEphemeralPerGBSecondUSD = perEphemeralGBSecond
		out.LambdaEphemeralPerGBSecondARMUSD = perEphemeralGBSecondARM
		markResourceAvailable(out, "lambda_function")
		return nil
	}); err != nil {
		warn("%s: lambda_function: %v", region, err)
		if isConfirmedUnavailable(err) {
			markResourceUnavailable(out, "lambda_function")
		}
	}

	// The four rates below are each consumed directly by
	// PriceCatalog.HourlyRate's own post-switch additive blocks (not the
	// generic single-rate-times-MonthlyUsageQuantity UsageBasedMonthly
	// dispatch every entry above goes through) — none gets a ResourceHourly
	// heuristic baseline, same "brand-new type, no established typical
	// volume" posture as datasync_task/kinesis_video_stream above; every
	// one stays a real $0 addition until a real --usage-file/explicit-flag
	// input is set.

	// Lambda SnapStart Cached tier: see model.Resource.LambdaSnapStartApplyOn.
	if err := l.do(ctx, func() error {
		perGBSecond, err := lambdaSnapStartCachedGBSecondHourly(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["lambda_snapstart_cached"] = perGBSecond
		return nil
	}); err != nil {
		warn("%s: lambda_snapstart_cached: %v", region, err)
	}

	// DynamoDB Streams: see model.Resource.DynamoDBStreamEnabled.
	if err := l.do(ctx, func() error {
		perRRU, err := dynamoDBStreamsReadRequestUnitPrice(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["dynamodb_table_streams"] = perRRU
		return nil
	}); err != nil {
		warn("%s: dynamodb_table_streams: %v", region, err)
	}

	// CloudFront Origin Shield: see model.Resource.CloudFrontOriginShieldEnabled.
	if err := l.do(ctx, func() error {
		perRequest, err := cloudFrontOriginShieldPerRequest(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["cloudfront_origin_shield"] = perRequest
		return nil
	}); err != nil {
		warn("%s: cloudfront_origin_shield: %v", region, err)
	}

	// S3 Replication Time Control: see model.Resource.S3ReplicationEnabled.
	if err := l.do(ctx, func() error {
		perGB, err := s3ReplicationRTCPerGB(ctx, bc, region)
		if err != nil {
			return err
		}
		out.UsageBasedPerUnitRates["s3_replication_rtc"] = perGB
		return nil
	}); err != nil {
		warn("%s: s3_replication_rtc: %v", region, err)
	}
}

// fetchFallbackResourceHourly refreshes the generic per-resource-type
// defaults that HourlyRate only falls back to when a resource is missing
// the more specific attribute this catalog already prices precisely
// elsewhere (an RDS/EFS/S3/DynamoDB resource with no instance_type/
// volume_type/storage_class/RCU-WCU given). Each is composed from fields
// this region already fetched for real — no new AWS calls — combined with
// the same kind of small, documented capacity assumption as the rest of
// this file (a minimal RDS instance class, a modest table/bucket/file
// system size).
func fetchFallbackResourceHourly(out *cost.RegionalPrices) {
	const (
		assumedTableRCU     = 5.0
		assumedTableWCU     = 5.0
		assumedBucketGB     = cost.AssumedBucketGB
		assumedFSxWindowsGB = 32.0                    // FSx for Windows File Server's minimum SSD capacity
		assumedECRGB        = cost.AssumedECRGB       // a modest image repository footprint
		assumedFSxLustreGB  = 1200.0                  // FSx for Lustre's minimum Persistent SSD capacity
		assumedECRPublicGB  = cost.AssumedECRPublicGB // a modest public image repository footprint
		assumedFSxOpenZFSGB = 64.0                    // FSx for OpenZFS's minimum SSD capacity
		assumedFSxONTAPGB   = 1024.0                  // FSx for NetApp ONTAP's minimum SSD capacity
		rdsProxyVCPUCount   = 2.0                     // matches db.t3.micro/db.t4g.micro's vCPU count
	)

	if perGB, ok := out.S3MonthlyPerGB["standard"]; ok {
		out.ResourceHourly["s3_bucket"] = monthlyToHourly(perGB * assumedBucketGB)
	}
	if perGB, ok := out.EFSMonthlyPerGB["standard"]; ok {
		out.ResourceHourly["efs_file_system"] = monthlyToHourly(perGB * cost.AssumedFileSystemGB)
	}
	if out.FSxWindowsPerGBMonthly > 0 {
		out.ResourceHourly["fsx_windows_file_system"] = monthlyToHourly(out.FSxWindowsPerGBMonthly * assumedFSxWindowsGB)
	}
	// backup_vault deliberately has no entry here anymore — see
	// cost.PriceCatalog.UsageBasedMonthly's "backup_vault" case for why a
	// single flat assumed-GB heuristic is no longer defensible (AWS's real
	// rate is per-protected-resource-type and per-tier, a confirmed 10x
	// spread) and this resource type is usage-only with no fallback now.
	if out.ECRPerGBMonthly > 0 {
		out.ResourceHourly["ecr_repository"] = monthlyToHourly(out.ECRPerGBMonthly * assumedECRGB)
	}
	if out.FSxLustrePerGBMonthly > 0 {
		out.ResourceHourly["fsx_lustre_file_system"] = monthlyToHourly(out.FSxLustrePerGBMonthly * assumedFSxLustreGB)
	}
	if out.ECRPublicPerGBMonthly > 0 {
		// The assumed size minus the always-free allowance (10 GB is
		// inside the 50 GB free tier: a real $0).
		// List price: the always-free 50 GB is per account and isn't
		// subtracted (see pkg/cost.listPriceTiers).
		out.ResourceHourly["ecr_public_repository"] = monthlyToHourly(out.ECRPublicPerGBMonthly * assumedECRPublicGB)
	}
	if out.FSxOpenZFSPerGBMonthly > 0 {
		out.ResourceHourly["fsx_openzfs_file_system"] = monthlyToHourly(out.FSxOpenZFSPerGBMonthly * assumedFSxOpenZFSGB)
	}
	if out.FSxONTAPPerGBMonthly > 0 {
		out.ResourceHourly["fsx_ontap_file_system"] = monthlyToHourly(out.FSxONTAPPerGBMonthly * assumedFSxONTAPGB)
	}
	if out.DynamoRCUPricePerUnitMonthly > 0 || out.DynamoWCUPricePerUnitMonthly > 0 {
		out.ResourceHourly["dynamodb_table"] = monthlyToHourly(
			assumedTableRCU*out.DynamoRCUPricePerUnitMonthly + assumedTableWCU*out.DynamoWCUPricePerUnitMonthly)
	}

	smallestRDSClass := ""
	for _, class := range []string{"db.t4g.micro", "db.t3.micro", "db.t4g.small", "db.t3.small"} {
		if _, ok := out.RDSInstanceHourly[class]; ok {
			smallestRDSClass = class
			break
		}
	}
	if smallestRDSClass != "" {
		base := out.RDSInstanceHourly[smallestRDSClass]
		out.ResourceHourly["rds"] = base
		// Aurora (rds_cluster) has its own, separate per-instance pricing in
		// reality; lacking a dedicated fetch for it, the smallest standard
		// RDS instance class's rate is used as a same-order-of-magnitude
		// stand-in rather than leaving the old, unrelated heuristic in place.
		out.ResourceHourly["rds_cluster"] = base
		// The region's real per-vCPU rate (fetched separately as
		// RDSProxyPerVCPUHourly); this fallback used a fixed $0.015 in every
		// region (sa-east-1 is $0.030, verified 2026-12-01).
		if out.RDSProxyPerVCPUHourly > 0 {
			out.ResourceHourly["rds_proxy"] = rdsProxyVCPUCount * out.RDSProxyPerVCPUHourly
		}
	}
}

// cloneRegionalPrices deep-copies base's maps so mutating the result never
// affects the catalog file loaded from disk (or another region sharing the
// same zero-value default).
func cloneRegionalPrices(base cost.RegionalPrices) cost.RegionalPrices {
	clone := base
	clone.EC2Hourly = cloneMap(base.EC2Hourly)
	clone.EC2DedicatedHourly = cloneMap(base.EC2DedicatedHourly)
	clone.EBSMonthlyPerGB = cloneMap(base.EBSMonthlyPerGB)
	clone.S3MonthlyPerGB = cloneMap(base.S3MonthlyPerGB)
	clone.EFSMonthlyPerGB = cloneMap(base.EFSMonthlyPerGB)
	clone.ResourceHourly = cloneMap(base.ResourceHourly)
	clone.RDSInstanceHourly = cloneMap(base.RDSInstanceHourly)
	clone.RDSMultiAZMultiplierByEngine = cloneMap(base.RDSMultiAZMultiplierByEngine)
	clone.RDSInstanceHourlyByEngine = cloneNestedMap(base.RDSInstanceHourlyByEngine)
	clone.RDSReservedHourlyByEngine = cloneNestedMap(base.RDSReservedHourlyByEngine)
	clone.RDSCustomInstanceHourly = cloneNestedMap(base.RDSCustomInstanceHourly)
	clone.RDSMultiAZClusterInstanceHourly = cloneMap(base.RDSMultiAZClusterInstanceHourly)
	clone.DocDBInstanceHourly = cloneMap(base.DocDBInstanceHourly)
	clone.NeptuneInstanceHourly = cloneMap(base.NeptuneInstanceHourly)
	clone.DocDBInstanceHourlyIOOptimized = cloneMap(base.DocDBInstanceHourlyIOOptimized)
	clone.NeptuneInstanceHourlyIOOptimized = cloneMap(base.NeptuneInstanceHourlyIOOptimized)
	clone.AuroraInstanceHourly = cloneMap(base.AuroraInstanceHourly)
	clone.AuroraInstanceHourlyIOOptimized = cloneMap(base.AuroraInstanceHourlyIOOptimized)
	clone.AuroraPostgreSQLInstanceHourly = cloneMap(base.AuroraPostgreSQLInstanceHourly)
	clone.AuroraPostgreSQLInstanceHourlyIOOptimized = cloneMap(base.AuroraPostgreSQLInstanceHourlyIOOptimized)
	clone.AuroraInstanceReservedHourly = cloneMap(base.AuroraInstanceReservedHourly)
	clone.AuroraPostgreSQLInstanceReservedHourly = cloneMap(base.AuroraPostgreSQLInstanceReservedHourly)
	clone.EC2InstanceVCPU = cloneMap(base.EC2InstanceVCPU)
	clone.RDSInstanceVCPU = cloneMap(base.RDSInstanceVCPU)
	clone.LightsailBundleMonthly = cloneMap(base.LightsailBundleMonthly)
	clone.LightsailWindowsBundleMonthly = cloneMap(base.LightsailWindowsBundleMonthly)
	clone.FSxProvisionedThroughputPerMibpsMonthly = cloneMap(base.FSxProvisionedThroughputPerMibpsMonthly)
	clone.FSxProvisionedIOPSPerMonthly = cloneMap(base.FSxProvisionedIOPSPerMonthly)
	clone.BackupVaultWarmStorageGBMonthly = cloneMap(base.BackupVaultWarmStorageGBMonthly)
	clone.BackupVaultColdStorageGBMonthly = cloneMap(base.BackupVaultColdStorageGBMonthly)
	clone.LightsailDatabaseBundleMonthly = cloneMap(base.LightsailDatabaseBundleMonthly)
	clone.WorkspacesAlwaysOnMonthly = cloneMap(base.WorkspacesAlwaysOnMonthly)
	clone.WorkspacesAutoStopBaseMonthly = cloneMap(base.WorkspacesAutoStopBaseMonthly)
	clone.CodeBuildFleetGeneralHourly = cloneMap(base.CodeBuildFleetGeneralHourly)
	clone.CodeBuildFleetCustomInstanceHourly = cloneMap(base.CodeBuildFleetCustomInstanceHourly)
	clone.CodeBuildFleetAttributeBasedHourly = cloneMap(base.CodeBuildFleetAttributeBasedHourly)
	clone.SageMakerAppInstanceHourly = cloneMap(base.SageMakerAppInstanceHourly)
	clone.MediaLiveInputHourly = cloneMap(base.MediaLiveInputHourly)
	clone.MediaLiveOutputHourly = cloneMap(base.MediaLiveOutputHourly)
	clone.DAXNodeHourly = cloneMap(base.DAXNodeHourly)
	clone.MQBrokerHourlyByEngine = cloneNestedMap(base.MQBrokerHourlyByEngine)
	clone.EC2NonLinuxHourly = cloneNestedMap(base.EC2NonLinuxHourly)
	clone.EC2DedicatedNonLinuxHourly = cloneNestedMap(base.EC2DedicatedNonLinuxHourly)
	clone.DirectoryServiceHourly = cloneMap(base.DirectoryServiceHourly)
	clone.QuickSightUserMonthly = cloneMap(base.QuickSightUserMonthly)
	clone.SageMakerNotebookHourly = cloneMap(base.SageMakerNotebookHourly)
	clone.SageMakerEndpointHourly = cloneMap(base.SageMakerEndpointHourly)
	clone.CloudSearchInstanceHourly = cloneMap(base.CloudSearchInstanceHourly)
	clone.FinSpaceKxNodeHourly = cloneMap(base.FinSpaceKxNodeHourly)
	clone.LightsailContainerServicePowerHourly = cloneMap(base.LightsailContainerServicePowerHourly)
	clone.AppStreamImageBuilderInstanceHourly = cloneMap(base.AppStreamImageBuilderInstanceHourly)
	clone.APIGatewayStageCacheHourly = cloneMap(base.APIGatewayStageCacheHourly)
	clone.DirectConnectPortHourly = cloneMap(base.DirectConnectPortHourly)
	clone.MWAAComponentHourly = cloneMap(base.MWAAComponentHourly)
	clone.MSKBrokerInstanceHourly = cloneMap(base.MSKBrokerInstanceHourly)
	clone.ElastiCacheServerlessECPUHourly = cloneMap(base.ElastiCacheServerlessECPUHourly)
	clone.ElastiCacheServerlessStorageGBHourly = cloneMap(base.ElastiCacheServerlessStorageGBHourly)
	clone.RedshiftNodeInstanceHourly = cloneMap(base.RedshiftNodeInstanceHourly)
	clone.RedshiftNodeInstanceReservedHourly = cloneMap(base.RedshiftNodeInstanceReservedHourly)
	clone.OpenSearchInstanceHourly = cloneMap(base.OpenSearchInstanceHourly)
	clone.OpenSearchInstanceReservedHourly = cloneMap(base.OpenSearchInstanceReservedHourly)
	clone.OpenSearchStorageGBMonthly = cloneMap(base.OpenSearchStorageGBMonthly)
	clone.ElastiCacheNodeEngineHourly = cloneMap(base.ElastiCacheNodeEngineHourly)
	clone.ElastiCacheNodeEngineReservedHourly = cloneMap(base.ElastiCacheNodeEngineReservedHourly)
	clone.TimestreamInfluxDBInstanceHourly = cloneMap(base.TimestreamInfluxDBInstanceHourly)
	clone.TimestreamInfluxDBInstanceMultiAZHourly = cloneMap(base.TimestreamInfluxDBInstanceMultiAZHourly)
	clone.TimestreamInfluxDBStorageGBMonthly = cloneMap(base.TimestreamInfluxDBStorageGBMonthly)
	clone.KendraIndexEditionHourly = cloneMap(base.KendraIndexEditionHourly)
	clone.KendraCapacityUnitHourly = cloneMap(base.KendraCapacityUnitHourly)
	clone.EMRInstanceTypeHourly = cloneMap(base.EMRInstanceTypeHourly)
	clone.MemoryDBNodeEngineHourly = cloneMap(base.MemoryDBNodeEngineHourly)
	clone.MemoryDBNodeEngineReservedHourly = cloneMap(base.MemoryDBNodeEngineReservedHourly)
	clone.ManagedBlockchainNodeHourly = cloneMap(base.ManagedBlockchainNodeHourly)
	clone.M2InstanceEngineHourly = cloneMap(base.M2InstanceEngineHourly)
	clone.GameLiftInstanceHourly = cloneMap(base.GameLiftInstanceHourly)
	clone.DMSInstanceHourly = cloneMap(base.DMSInstanceHourly)
	clone.DMSInstanceMultiAZHourly = cloneMap(base.DMSInstanceMultiAZHourly)
	clone.AppStreamFleetInstanceHourly = cloneMap(base.AppStreamFleetInstanceHourly)
	clone.EC2DedicatedHostFamilyHourly = cloneMap(base.EC2DedicatedHostFamilyHourly)
	clone.QBusinessIndexEditionHourly = cloneMap(base.QBusinessIndexEditionHourly)
	clone.BedrockProvisionedThroughputModelHourly = cloneMap(base.BedrockProvisionedThroughputModelHourly)
	clone.EC2ReservedHourly = cloneMap(base.EC2ReservedHourly)
	clone.RDSReservedHourly = cloneMap(base.RDSReservedHourly)
	clone.EBSIO2IOPSTieredPricePerUnitMonthly = cloneMap(base.EBSIO2IOPSTieredPricePerUnitMonthly)
	clone.RDSGP3IOPSPricePerUnitMonthly = cloneMap(base.RDSGP3IOPSPricePerUnitMonthly)
	clone.RDSGP3ThroughputPricePerMBpsMonthly = cloneMap(base.RDSGP3ThroughputPricePerMBpsMonthly)
	clone.RDSIO1IOPSPricePerUnitMonthly = cloneMap(base.RDSIO1IOPSPricePerUnitMonthly)
	clone.RDSIO2IOPSPricePerUnitMonthly = cloneMap(base.RDSIO2IOPSPricePerUnitMonthly)
	clone.RDSStorageSingleAZPerGBMonth = cloneMap(base.RDSStorageSingleAZPerGBMonth)
	clone.RDSStorageMultiAZPerGBMonth = cloneMap(base.RDSStorageMultiAZPerGBMonth)
	clone.UsageBasedPerUnitRates = cloneMap(base.UsageBasedPerUnitRates)
	clone.DynamoTableClassMultiplier = cloneMap(base.DynamoTableClassMultiplier)
	clone.OSHourlyMultiplier = cloneMap(base.OSHourlyMultiplier)
	clone.LCUHourlyRate = cloneMap(base.LCUHourlyRate)
	clone.UnavailableResourceTypes = append([]string(nil), base.UnavailableResourceTypes...)
	clone.DataOutTiersPerGB = append([]cost.DataTransferTier(nil), base.DataOutTiersPerGB...)
	if base.CognitoMAUTiers != nil {
		clone.CognitoMAUTiers = map[string][]cost.DataTransferTier{}
		for k, v := range base.CognitoMAUTiers {
			clone.CognitoMAUTiers[k] = append([]cost.DataTransferTier(nil), v...)
		}
	}
	clone.InterRegionDataOutPerGB = cloneMap(base.InterRegionDataOutPerGB)
	return clone
}

// cloneMap copies a previous run's rates as this run's starting point (a
// rate whose fetch fails keeps its last real value). A $0 is never carried
// over: a real $0 (gateway endpoints, ...) is re-fetched every run, while a
// stale one (e.g. trn2.48xlarge in us-east-2 from the old Capacity Block
// row, which AWS lists with no on-demand price at all) would otherwise
// survive every later regeneration and show as "(free)".
func cloneMap(m map[string]float64) map[string]float64 {
	clone := make(map[string]float64, len(m))
	for k, v := range m {
		if v == 0 {
			continue
		}
		clone[k] = v
	}
	return clone
}

// cloneNestedMap is cloneMap's counterpart for RDSInstanceHourlyByEngine/
// RDSReservedHourlyByEngine's map[string]map[string]float64 shape (outer key
// model.RDSEngineLicenseKey(engine, license), inner key instance class).
func cloneNestedMap(m map[string]map[string]float64) map[string]map[string]float64 {
	clone := make(map[string]map[string]float64, len(m))
	for k, v := range m {
		clone[k] = cloneMap(v)
	}
	return clone
}
