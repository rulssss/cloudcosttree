package pricing

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// rdsInstancePrice fetches instanceClass's on-demand hourly price running
// engine (e.g. "MySQL") in the given deployment option ("Single-AZ" or
// "Multi-AZ") from AWS's Price List Bulk API (bulk.go). The regionCode
// check is kept even though bc.region already requests region's file
// specifically: confirmed (this session, comparing real us-east-1 vs
// eu-west-1 RDS downloads) that RDS's bulk files genuinely are
// region-scoped, but AWSDataTransfer's are not — its "us-east-1" file
// contains every region's products, "fromRegionCode" and all (see
// dataOutPricePerGB in service_network.go) — so every migrated fetcher
// re-applies whatever regionCode-shaped filter its original GetProducts
// call used, rather than trusting per-service file scoping to hold.
func rdsInstancePrice(ctx context.Context, bc *bulkClient, region, instanceClass, engine, deploymentOption string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] == instanceClass && a["databaseEngine"] == engine && a["deploymentOption"] == deploymentOption &&
			a["deploymentModel"] != "Custom"
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("no on-demand price found for RDS %s/%s/%s in %s", instanceClass, engine, deploymentOption, region)
	}
	return price, nil
}

// rdsMultiAZClusterInstancePrices fetches every non-Aurora "Multi-AZ DB
// cluster" instance class's bundled whole-cluster on-demand hourly rate:
// deploymentOption "Multi-AZ (readable standbys)" in the AmazonRDS bulk file
// (usagetype "Multi-AZClusterUsage:<class>"). Only MySQL and PostgreSQL
// support this deployment and they price identically (both licenseModel
// "No license required"), so this fetches MySQL alone and keys by instance
// class. Returns the price of all three nodes together — NOT per-node — so
// pkg/cost doesn't multiply it by an instance count or a Multi-AZ premium.
func rdsMultiAZClusterInstancePrices(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region &&
			a["databaseEngine"] == "MySQL" &&
			a["deploymentOption"] == "Multi-AZ (readable standbys)" &&
			a["deploymentModel"] != "Custom" &&
			a["instanceType"] != ""
	})
	out := map[string]float64{}
	for _, p := range products {
		class := p.Attributes["instanceType"]
		if _, seen := out[class]; seen {
			continue
		}
		if price, ok := firstPrice([]product{p}); ok {
			setPrice(out, class, price)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no RDS Multi-AZ DB cluster instance prices found in %s", region)
	}
	return out, nil
}

// auroraInstancePrices fetches every provisioned Aurora instance class's
// real on-demand hourly rate, returning two maps keyed by lower-cased
// instance class: the "Standard" storage-basis rate and the
// "I/O-Optimized" rate. Aurora's per-instance compute rate is genuinely
// different from a plain RDS instance of the same class (~1.12-1.21x the
// RDS MySQL Single-AZ rate, family-dependent), and I/O-Optimized is a
// uniform, exact +30% on top of Aurora Standard (confirmed against the
// AmazonRDS bulk file: databaseEngine "Aurora MySQL" == "Aurora
// PostgreSQL" price identically; deploymentOption "Single-AZ"; usagetype
// "InstanceUsage:<class>" vs "InstanceUsageIOOptimized:<class>"). Before
// this, rds_cluster_instance fell through to the RDS-MySQL rate table and
// undercharged every provisioned Aurora deployment by ~17-21% (Standard)
// or ~36-57% (I/O-Optimized). Both engines are scanned and unioned to
// maximise class coverage; the first price seen for a class wins.
//
// 2026-12-02: the two engines are NOT always priced identically (af-south-1
// db.t3.large: Aurora MySQL $0.208, Aurora PostgreSQL $0.210; several db.t3
// classes in ap-east-1), and the old union kept whichever row came first,
// so the rate flipped between regens. Each engine now has its own maps:
// standard/ioOptimized are Aurora MySQL, pgStandard/pgIOOptimized Aurora
// PostgreSQL.
func auroraInstancePrices(ctx context.Context, bc *bulkClient, region string) (standard, ioOptimized, pgStandard, pgIOOptimized map[string]float64, err error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region &&
			(a["databaseEngine"] == "Aurora MySQL" || a["databaseEngine"] == "Aurora PostgreSQL") &&
			a["deploymentOption"] == "Single-AZ" &&
			a["deploymentModel"] != "Custom" &&
			a["instanceType"] != ""
	})
	standard, ioOptimized = map[string]float64{}, map[string]float64{}
	pgStandard, pgIOOptimized = map[string]float64{}, map[string]float64{}
	for _, p := range products {
		a := p.Attributes
		class := strings.ToLower(a["instanceType"])
		ut := a["usagetype"]
		pg := a["databaseEngine"] == "Aurora PostgreSQL"
		var target map[string]float64
		switch {
		case strings.Contains(ut, "InstanceUsageIOOptimized"):
			target = ioOptimized
			if pg {
				target = pgIOOptimized
			}
		case strings.Contains(ut, "InstanceUsage"):
			target = standard
			if pg {
				target = pgStandard
			}
		default:
			continue
		}
		if _, seen := target[class]; seen {
			continue
		}
		if price, ok := firstPrice([]product{p}); ok && price > 0 {
			target[class] = price
		}
	}
	if len(standard) == 0 && len(pgStandard) == 0 {
		return nil, nil, nil, nil, fmt.Errorf("no Aurora provisioned instance prices found in %s", region)
	}
	return standard, ioOptimized, pgStandard, pgIOOptimized, nil
}

// auroraInstanceReservedPrices fetches provisioned Aurora's own 1-year,
// no-upfront, standard Reserved Instance hourly rate per class, one map per
// engine (Aurora MySQL, Aurora PostgreSQL), from the "InstanceUsage" rows
// (the Standard storage basis; AWS publishes no separate I/O-Optimized
// reserved row). Before 2026-12-02 an Aurora instance's reserved rate was
// read from the RDS for MySQL table, which overstated the RI savings
// (db.r6g.large us-east-1: Aurora $0.26 on demand vs $0.17 reserved, but
// the RDS MySQL reserved rate is $0.124).
func auroraInstanceReservedPrices(ctx context.Context, bc *bulkClient, region string) (mysql, postgresql map[string]float64, err error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return nil, nil, err
	}
	products := f.reservedProducts(func(a map[string]string) bool {
		return a["regionCode"] == region &&
			(a["databaseEngine"] == "Aurora MySQL" || a["databaseEngine"] == "Aurora PostgreSQL") &&
			a["deploymentOption"] == "Single-AZ" && a["deploymentModel"] != "Custom" &&
			a["instanceType"] != "" && regionPrefixedUsageType(a["usagetype"], "InstanceUsage:"+a["instanceType"])
	}, "1yr", "standard", "No Upfront")
	mysql, postgresql = map[string]float64{}, map[string]float64{}
	for _, p := range products {
		target := mysql
		if p.Attributes["databaseEngine"] == "Aurora PostgreSQL" {
			target = postgresql
		}
		if price, ok := firstPrice([]product{p}); ok && price > 0 {
			setPrice(target, strings.ToLower(p.Attributes["instanceType"]), price)
		}
	}
	if len(mysql) == 0 && len(postgresql) == 0 {
		return nil, nil, fmt.Errorf("no Aurora reserved instance prices found in %s", region)
	}
	return mysql, postgresql, nil
}

// rdsInstanceReservedPrice fetches instanceClass's 1-year, no-upfront,
// standard Reserved Instance hourly rate running engine in Single-AZ — the
// same product basis rdsInstancePrice's on-demand Single-AZ call uses (see
// its call site in fetchRegion, which always passes rdsMultiAZBenchmarkEngine
// as the one engine this catalog prices RDS instance classes against), so
// the two rates are directly comparable.
func rdsInstanceReservedPrice(ctx context.Context, bc *bulkClient, region, instanceClass, engine string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.reservedProducts(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] == instanceClass && a["databaseEngine"] == engine && a["deploymentOption"] == "Single-AZ" &&
			a["deploymentModel"] != "Custom"
	}, "1yr", "standard", "No Upfront")
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("no 1yr no-upfront reserved price found for RDS %s/%s in %s", instanceClass, engine, region)
	}
	return price, nil
}

// rdsInstanceReservedPriceForEdition is rdsInstanceReservedPrice's edition/
// license-aware counterpart -- see rdsInstancePriceForEdition's doc comment
// for why databaseEngine alone can't distinguish real RDS editions/license
// models. Used alongside rdsInstancePriceForEdition so a non-MySQL engine's
// Reserved Instance savings estimate (pkg/cost.PriceCatalog.
// ReservedSavingsHourly) compares that engine's own real on-demand and
// reserved rates against each other, not a mismatched MySQL baseline on
// either side.
func rdsInstanceReservedPriceForEdition(ctx context.Context, bc *bulkClient, region, instanceClass, dbEngine, dbEdition, licenseModel string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.reservedProducts(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] == instanceClass &&
			a["databaseEngine"] == dbEngine && a["databaseEdition"] == dbEdition &&
			a["licenseModel"] == licenseModel && a["deploymentOption"] == "Single-AZ" &&
			a["deploymentModel"] != "Custom"
	}, "1yr", "standard", "No Upfront")
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("no 1yr no-upfront reserved price found for RDS %s/%s/%s/%s in %s", instanceClass, dbEngine, dbEdition, licenseModel, region)
	}
	return price, nil
}

// rdsMultiAZMultiplier derives the region's Multi-AZ price multiplier from
// the ratio between Multi-AZ and Single-AZ prices for a single benchmark
// instance class+engine (the catalog models this as one flat scalar per
// region rather than per instance class).
func rdsMultiAZMultiplier(ctx context.Context, bc *bulkClient, region string, singleAZBenchmarkPrice float64) (float64, error) {
	if singleAZBenchmarkPrice <= 0 {
		return 0, fmt.Errorf("no Single-AZ reference price for %s/%s in %s", rdsMultiAZBenchmarkClass, rdsMultiAZBenchmarkEngine, region)
	}
	multiAZPrice, err := rdsInstancePrice(ctx, bc, region, rdsMultiAZBenchmarkClass, rdsMultiAZBenchmarkEngine, "Multi-AZ")
	if err != nil {
		return 0, err
	}
	return multiAZPrice / singleAZBenchmarkPrice, nil
}

// rdsInstanceClassesInRegion returns every current-generation RDS instance
// class actually sold for engine/deploymentOption in bc's region — the
// coverage-widening counterpart to rdsInstancePrice's fixed-class lookup:
// since a bulk file already carries the service's entire regional catalog,
// there's no extra fetch cost to pricing every class AWS actually sells
// instead of only the ones DefaultRDSInstanceClasses hardcodes. Returned
// classes are a superset of DefaultRDSInstanceClasses whenever AWS still
// sells all of them in this region; a class this project doesn't
// specifically curate but AWS does sell just means broader coverage, not a
// behavior change for existing classes.
func rdsInstanceClassesInRegion(ctx context.Context, bc *bulkClient, region, engine, deploymentOption string) ([]string, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var classes []string
	for _, p := range f.Products {
		a := p.Attributes
		if a["regionCode"] != region || a["databaseEngine"] != engine || a["deploymentOption"] != deploymentOption || a["currentGeneration"] != "Yes" {
			continue
		}
		class := a["instanceType"]
		if class == "" || seen[class] {
			continue
		}
		seen[class] = true
		classes = append(classes, class)
	}
	return classes, nil
}

// rdsInstanceVCPU maps every RDS DB instance class sold in region to its
// real declared vCPU count (the AmazonRDS bulk file's "vcpu" attribute,
// e.g. "2" for db.m5.large), keyed by the lower-cased class. One pass over
// the AmazonRDS region file. Used to size an RDS Proxy's per-hour charge:
// AWS bills $0.015 per vCPU-hour of the DB instances the proxy targets
// (minimum 2 vCPU), so a proxy in front of a db.r5.4xlarge (16 vCPU) is
// ~$0.24/hr, not the flat 2-vCPU $0.03/hr the assumed-baseline fallback
// uses. "db.serverless" (Aurora Serverless v2) is absent — it has no vcpu
// attribute (it's ACU-metered) and falls back to the 2-vCPU minimum.
func rdsInstanceVCPU(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, p := range f.Products {
		a := p.Attributes
		if a["regionCode"] != region || p.ProductFamily != "Database Instance" {
			continue
		}
		class := strings.ToLower(a["instanceType"])
		if class == "" {
			continue
		}
		var vcpu float64
		if _, err := fmt.Sscanf(a["vcpu"], "%f", &vcpu); err != nil || vcpu <= 0 {
			continue
		}
		// The hardware's vCPU count: SQL Server rows list fewer (e.g. 4 for
		// db.m8i.2xlarge, optimized CPU) than every other engine (8); the
		// first row seen used to win at random.
		if vcpu > out[class] {
			out[class] = vcpu
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no RDS instance vCPU counts found in %s", region)
	}
	return out, nil
}

// rdsProxyPerVCPUHourly fetches RDS Proxy's real per-vCPU-hour rate
// (productFamily "RDSProxy", usagetype suffix "RDS:ProxyUsage" —
// $0.015/vCPU-hr in us-east-1, a single flat rate across every engine and
// the generic "DB instance" row). Multiplied by the summed vCPU count of
// the proxy's target DB instances at HourlyRate time.
func rdsProxyPerVCPUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "RDSProxy"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "RDS:ProxyUsage")
	})
	if !ok {
		return 0, fmt.Errorf("RDS Proxy per-vCPU price not found in %s", region)
	}
	return price, nil
}

// rdsBackupStoragePricePerGBMonth fetches AWS's real, flat "beyond free
// allocation" backup storage rate (usagetype "RDS:ChargedBackupUsage",
// confirmed against the real bulk offer file: $0.095/GB-month in us-east-1)
// -- one uniform rate regardless of database engine, matched via
// databaseEngine "Any" (engineCode "0"), the generic Single-AZ/AmazonS3
// product every engine-specific SKU in the group otherwise duplicates at
// the identical price. This field previously had no fetcher at all in this
// package (cost.RegionalPrices.RDSBackupRetentionPricePerGBDay was only
// ever set by a since-lost manual/historical edit to data/prices.json,
// confirmed stale and ~4x too low against the real current rate) -- every
// region regenerated without this fetcher silently zeroed the field,
// making ruleRDSBackupRetention's savings estimate (and the actual backup
// storage line HourlyRate's "rds"/"rds_cluster" case adds) $0.
func rdsBackupStoragePricePerGBMonth(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region &&
			a["databaseEngine"] == "Any" && a["deploymentOption"] == "Single-AZ" && a["storageMedia"] == "AmazonS3"
	})
	// usagetype needs the suffix check (not exact equality): every region
	// but us-east-1 prefixes it with an internal region code (e.g.
	// "APS1-RDS:ChargedBackupUsage") -- see hasUsageTypeSuffix's own doc
	// comment.
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "RDS:ChargedBackupUsage")
	})
	if !ok {
		return 0, fmt.Errorf("RDS backup storage price not found in %s", region)
	}
	return price, nil
}

// auroraStoragePerGBMonth fetches Aurora's real standard per-GB-month
// storage rate (usagetype suffix "Aurora:StorageUsage", confirmed against
// the real bulk offer file: $0.10/GB-month in us-east-1) — a genuinely
// separate SKU/dimension from rds_cluster's compute pricing above; this
// package previously had no fetcher for it at all, so every Aurora
// deployment's real storage cost silently priced at $0. No databaseEngine
// filter: confirmed identical price across every engine variant in every
// region sampled (us-east-1/eu-west-1/ap-southeast-1/sa-east-1) — matching
// only on regionCode is deliberate, not a shortcut, since not every region
// publishes the generic "Any" row this usagetype otherwise has (sa-east-1's
// real offer file, notably, has Aurora MySQL/PostgreSQL rows but no "Any"
// row for this specific usagetype, unlike its own I/O-Optimized sibling —
// filtering on databaseEngine=="Any" here previously left this rate
// permanently unavailable in at least that one region).
func auroraStoragePerGBMonth(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Aurora:StorageUsage")
	})
	if !ok {
		return 0, fmt.Errorf("Aurora storage price not found in %s", region)
	}
	return price, nil
}

// auroraIOOptimizedStoragePerGBMonth fetches Aurora's real I/O-Optimized
// per-GB-month storage rate (storage_type = "aurora-iopt1", usagetype
// suffix "Aurora:IO-OptimizedStorageUsage", confirmed: $0.225/GB-month in
// us-east-1 — no separate per-I/O charge in this mode, unlike standard
// storage's Aurora:StorageIOUsage, which this catalog deliberately doesn't
// price at all: it needs a real I/O-request-count usage metric this tool
// doesn't collect, and approximating it would risk a confidently-wrong
// number rather than an honest gap). No databaseEngine filter, same
// reasoning as auroraStoragePerGBMonth above.
func auroraIOOptimizedStoragePerGBMonth(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Aurora:IO-OptimizedStorageUsage")
	})
	if !ok {
		return 0, fmt.Errorf("Aurora I/O-Optimized storage price not found in %s", region)
	}
	return price, nil
}

// rdsProvisionedIOPSThroughputPrices fetches RDS's own real Provisioned
// IOPS/throughput rates — genuinely separate SKUs from plain EC2 EBS's
// equivalent (confirmed against the real bulk offer file: RDS charges
// "RDS:GP3-PIOPS"/"RDS:GP3-Throughput"/"RDS:PIOPS"/"RDS:IO2-PIOPS", all at
// different per-unit prices than AmazonEC2's "EBS:VolumeP-IOPS.piops"/
// "EBS:VolumeP-Throughput.gp3" — e.g. us-east-1 charges $0.02/IOPS-mo for
// RDS gp3 vs a materially different rate for plain EBS gp3), so this
// catalog can't reuse ebsIOPSPricePerUnitMonthly/
// ebsThroughputPricePerMBpsMonthly for RDS the way pkg/cost.HourlyRate's
// generic IOPS/Throughput surcharge does for "ebs" resources. Each rate is
// uniform across every database engine (confirmed: "Any"/Db2/MariaDB/MySQL/
// Oracle/PostgreSQL/SQL Server all price identically, the one documented
// exception being Oracle RAC's own deploymentOption variant, deliberately
// excluded by matching "Single-AZ"/"Multi-AZ" exactly rather than by
// prefix) but genuinely doubles between Single-AZ and Multi-AZ — returned
// keyed by lowercase deployment ("single-az"/"multi-az") for each of the
// four real billed dimensions this covers: gp3 IOPS, gp3 throughput, io1
// IOPS ("RDS:PIOPS"), io2 IOPS ("RDS:IO2-PIOPS"). io1/io2 have no separate
// throughput SKU on RDS (same as plain EBS — throughput scales with
// provisioned IOPS instead).
func rdsProvisionedIOPSThroughputPrices(ctx context.Context, bc *bulkClient, region string) (gp3IOPS, gp3Throughput, io1IOPS, io2IOPS map[string]float64, err error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	// Single-AZ and Multi-AZ use genuinely different usagetype strings for
	// the same billed dimension (confirmed against the real offer file:
	// "RDS:GP3-PIOPS" vs "RDS:Multi-AZ-GP3-PIOPS", not the same suffix with
	// a different deploymentOption attribute) -- each dimension therefore
	// needs its own explicit pair rather than one shared suffix.
	fetch := func(singleAZSuffix, multiAZSuffix string) (map[string]float64, error) {
		out := map[string]float64{}
		for deployment, suffix := range map[string]string{"single-az": singleAZSuffix, "multi-az": multiAZSuffix} {
			products := f.products(func(a map[string]string) bool {
				return a["regionCode"] == region && a["databaseEngine"] == "Any"
			})
			price, ok := findProduct(products, func(p product) bool {
				return hasUsageTypeSuffix(p.Attributes["usagetype"], suffix)
			})
			if !ok {
				return nil, fmt.Errorf("RDS %s price not found in %s", suffix, region)
			}
			setPrice(out, deployment, price)
		}
		return out, nil
	}

	if gp3IOPS, err = fetch("RDS:GP3-PIOPS", "RDS:Multi-AZ-GP3-PIOPS"); err != nil {
		return nil, nil, nil, nil, err
	}
	if gp3Throughput, err = fetch("RDS:GP3-Throughput", "RDS:Multi-AZ-GP3-Throughput"); err != nil {
		return nil, nil, nil, nil, err
	}
	if io1IOPS, err = fetch("RDS:PIOPS", "RDS:Multi-AZ-PIOPS"); err != nil {
		return nil, nil, nil, nil, err
	}
	if io2IOPS, err = fetch("RDS:IO2-PIOPS", "RDS:Multi-AZ-IO2-PIOPS"); err != nil {
		return nil, nil, nil, nil, err
	}
	return gp3IOPS, gp3Throughput, io1IOPS, io2IOPS, nil
}

// rdsStoragePerGBMonthPrices fetches RDS's own real per-GB-month database
// storage rate for each storage_type (gp2/gp3/io1/io2/standard — matching
// aws_db_instance's real Terraform values), Single-AZ and Multi-AZ
// separately (same "genuinely different usagetype strings, not just a
// deploymentOption attribute" shape as rdsProvisionedIOPSThroughputPrices
// above). Confirmed against the real bulk offer file: RDS bills storage
// under its own "RDS:*-Storage" SKUs, a real, separate, and NOT numerically
// identical rate from plain EC2 EBS's equivalent volume type (e.g. gp3: RDS
// $0.115/GB-mo vs EC2 EBS $0.08/GB-mo in us-east-1) — reusing EBS's rate
// (this catalog's posture before this fetcher existed) silently underpriced
// gp3 storage ~44% and gp2 ~15%. Multi-AZ's rate is exactly 2x Single-AZ's
// for every type. Uniform across every real database engine, same as
// rdsProvisionedIOPSThroughputPrices (databaseEngine "Any" matches
// identically to every specific engine's own duplicate SKU). Each type is
// kept on its own: a region that doesn't sell one of them (ap-east-2 and
// ap-southeast-6 have no magnetic "standard" rows, checked 2026-12-23)
// still gets the rest; the error is only for a region with none at all.
func rdsStoragePerGBMonthPrices(ctx context.Context, bc *bulkClient, region string) (singleAZ, multiAZ map[string]float64, err error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return nil, nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["databaseEngine"] == "Any"
	})

	// storageTypeSuffixes' Single-AZ/Multi-AZ usagetype suffix pairs per
	// storage_type -- "standard" (magnetic) confirmed to still have a real,
	// separate Multi-AZ SKU ("RDS:Multi-AZ-StorageUsage") despite being the
	// legacy pre-SSD storage class.
	storageTypeSuffixes := map[string][2]string{
		"gp2":      {"RDS:GP2-Storage", "RDS:Multi-AZ-GP2-Storage"},
		"gp3":      {"RDS:GP3-Storage", "RDS:Multi-AZ-GP3-Storage"},
		"io1":      {"RDS:PIOPS-Storage", "RDS:Multi-AZ-PIOPS-Storage"},
		"io2":      {"RDS:PIOPS-Storage-IO2", "RDS:Multi-AZ-PIOPS-Storage-IO2"},
		"standard": {"RDS:StorageUsage", "RDS:Multi-AZ-StorageUsage"},
	}
	singleAZ = map[string]float64{}
	multiAZ = map[string]float64{}
	for storageType, suffixes := range storageTypeSuffixes {
		if price, ok := findProduct(products, func(p product) bool {
			return hasUsageTypeSuffix(p.Attributes["usagetype"], suffixes[0])
		}); ok {
			singleAZ[storageType] = price
		}
		if price, ok := findProduct(products, func(p product) bool {
			return hasUsageTypeSuffix(p.Attributes["usagetype"], suffixes[1])
		}); ok {
			multiAZ[storageType] = price
		}
	}
	if len(singleAZ) == 0 && len(multiAZ) == 0 {
		return nil, nil, fmt.Errorf("RDS storage price not found in %s", region)
	}
	return singleAZ, multiAZ, nil
}

// effectiveRDSInstanceClasses returns curated ∪ every current-generation
// class rdsInstanceClassesInRegion finds for engine/deploymentOption in
// region, deduplicated — the coverage-widening merge fetchRegion's RDS
// block uses instead of curated alone (confirmed this session: AWS
// currently sells 243 current-generation MySQL Single-AZ classes in
// us-east-1 alone, against DefaultRDSInstanceClasses' curated ~19).
// Discovery failing (a transient bulk fetch error, or a region genuinely
// returning nothing) just falls back to curated unchanged — matching this
// package's existing fail-soft philosophy: no discovered classes this run
// means the same coverage as before, not a broken one.
func effectiveRDSInstanceClasses(ctx context.Context, bc *bulkClient, region string, curated []string, engine, deploymentOption string) []string {
	discovered, err := rdsInstanceClassesInRegion(ctx, bc, region, engine, deploymentOption)
	if err != nil || len(discovered) == 0 {
		return curated
	}
	seen := make(map[string]bool, len(curated)+len(discovered))
	merged := make([]string, 0, len(curated)+len(discovered))
	for _, c := range curated {
		if !seen[c] {
			seen[c] = true
			merged = append(merged, c)
		}
	}
	for _, c := range discovered {
		if !seen[c] {
			seen[c] = true
			merged = append(merged, c)
		}
	}
	return merged
}

// rdsInstancePriceForEdition is rdsInstancePrice's edition/license-aware
// counterpart: the bulk catalog's real databaseEngine attribute alone
// (e.g. "SQL Server", "Oracle") isn't enough to price a specific engine --
// it also publishes a separate databaseEdition ("Standard"/"Web"/
// "Enterprise"/"Standard Two"/...) and licenseModel ("License included"/
// "Bring your own license"/...) attribute, confirmed against the real bulk
// offer file: "SQL Server"/db.r5.large alone matches dozens of rows across
// every edition and license model at genuinely different prices, with no
// single "Any" row to fall back on the way rdsInstancePrice's plain
// databaseEngine match works for MySQL/PostgreSQL/MariaDB.
//
// deploymentModel != "Custom" is required: RDS Custom for Oracle publishes
// its own, ~20%-pricier SKUs under the identical databaseEngine/
// databaseEdition/licenseModel ("Bring your own license") tuple, marked only
// by deploymentModel "Custom" (and engineMediaType "Customer-provided", no
// currentGeneration key). Without this filter, firstPrice -- which reads
// products in Go's randomized map order -- would nondeterministically return
// the Custom rate for a plain aws_db_instance, and rdsMultiAZMultiplierFor
// Edition's Multi-AZ/Single-AZ division could straddle the two SKU families
// (confirmed: the shipped catalog's oracle-ee|byol Multi-AZ multiplier was
// 2.400 = CustomMultiAZ/standardSingleAZ, vs the real uniform 2.000).
// SQL Server Custom is unaffected -- it uses licenseModel "NA".
func rdsInstancePriceForEdition(ctx context.Context, bc *bulkClient, region, instanceClass, dbEngine, dbEdition, licenseModel, deploymentOption string) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] == instanceClass &&
			a["databaseEngine"] == dbEngine && a["databaseEdition"] == dbEdition &&
			a["licenseModel"] == licenseModel && a["deploymentOption"] == deploymentOption &&
			a["deploymentModel"] != "Custom"
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("no on-demand price found for RDS %s/%s/%s/%s/%s in %s", instanceClass, dbEngine, dbEdition, licenseModel, deploymentOption, region)
	}
	return price, nil
}

// rdsEditionInstanceClasses is rdsInstanceClassesInRegion's edition/license-
// aware counterpart -- see rdsInstancePriceForEdition's doc comment for why
// databaseEngine alone can't distinguish real RDS editions/license models.
func rdsEditionInstanceClasses(ctx context.Context, bc *bulkClient, region, dbEngine, dbEdition, licenseModel, deploymentOption string) ([]string, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var classes []string
	for _, p := range f.Products {
		a := p.Attributes
		if a["regionCode"] != region || a["databaseEngine"] != dbEngine || a["databaseEdition"] != dbEdition ||
			a["licenseModel"] != licenseModel || a["deploymentOption"] != deploymentOption || a["currentGeneration"] != "Yes" {
			continue
		}
		class := a["instanceType"]
		if class == "" || seen[class] {
			continue
		}
		seen[class] = true
		classes = append(classes, class)
	}
	return classes, nil
}

// rdsCustomEditionInstanceClasses is rdsEditionInstanceClasses' RDS Custom
// counterpart: filters on the real deploymentModel=="Custom" attribute and
// combo's real engineMediaType (see rdsCustomBaseRateEngineCombos' doc
// comment) instead of currentGeneration=="Yes" -- confirmed against the
// real bulk offer file that RDS Custom SKUs never set currentGeneration at
// all (always absent, never "Yes"), so reusing rdsEditionInstanceClasses'
// filter unmodified would silently discard every Custom instance class.
func rdsCustomEditionInstanceClasses(ctx context.Context, bc *bulkClient, region string, combo rdsCustomEditionCombo) ([]string, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var classes []string
	for _, p := range f.Products {
		a := p.Attributes
		if a["regionCode"] != region || a["deploymentModel"] != "Custom" ||
			a["databaseEngine"] != combo.dbEngine || a["databaseEdition"] != combo.dbEdition ||
			a["licenseModel"] != combo.licenseModel || a["engineMediaType"] != combo.engineMediaType ||
			a["deploymentOption"] != "Single-AZ" {
			continue
		}
		class := a["instanceType"]
		if class == "" || seen[class] {
			continue
		}
		seen[class] = true
		classes = append(classes, class)
	}
	return classes, nil
}

// rdsCustomInstancePriceForEdition is rdsInstancePriceForEdition's RDS
// Custom counterpart -- same extra deploymentModel/engineMediaType filter
// as rdsCustomEditionInstanceClasses above.
func rdsCustomInstancePriceForEdition(ctx context.Context, bc *bulkClient, region, instanceClass string, combo rdsCustomEditionCombo) (float64, error) {
	f, err := bc.region(ctx, "AmazonRDS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] == instanceClass && a["deploymentModel"] == "Custom" &&
			a["databaseEngine"] == combo.dbEngine && a["databaseEdition"] == combo.dbEdition &&
			a["licenseModel"] == combo.licenseModel && a["engineMediaType"] == combo.engineMediaType &&
			a["deploymentOption"] == "Single-AZ"
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("no on-demand price found for RDS Custom %s/%s/%s/%s/%s in %s", instanceClass, combo.dbEngine, combo.dbEdition, combo.licenseModel, combo.engineMediaType, region)
	}
	return price, nil
}

// rdsMultiAZMultiplierForEdition derives the real Multi-AZ price multiplier
// for one specific RDS engine+edition+licenseModel combination -- the
// per-engine counterpart to rdsMultiAZMultiplier's single flat region-wide
// scalar. Confirmed against the real bulk offer file (this session): unlike
// MySQL/PostgreSQL/MariaDB/Oracle Standard Two/SQL Server Standard (all
// ~2.000x uniform, matching rdsMultiAZMultiplier's MySQL benchmark), SQL
// Server Web ranges 1.514x-2.000x, SQL Server Enterprise 1.317x-2.000x, and
// Oracle Enterprise BYOL 1.667x-2.401x across real instance classes -- so
// this is only fetched for the specific combinations known to differ (see
// rdsEditionMultiAZCombos in region.go), not every engine.
//
// The representative class is picked deterministically (sort.Strings,
// first) rather than by size: this models one real, measured ratio for the
// combination, not a promise that every instance class in it shares the
// exact same ratio (round 15's own research found the ratio drifts some
// within a single edition too) -- picking the alphabetically-first class
// keeps a stable, reproducible catalog across regen runs without needing to
// parse/sort by vCPU or memory size.
func rdsMultiAZMultiplierForEdition(ctx context.Context, bc *bulkClient, region, dbEngine, dbEdition, licenseModel string) (float64, error) {
	classes, err := rdsEditionInstanceClasses(ctx, bc, region, dbEngine, dbEdition, licenseModel, "Single-AZ")
	if err != nil {
		return 0, err
	}
	if len(classes) == 0 {
		return 0, fmt.Errorf("no Single-AZ RDS instance classes found for %s/%s/%s in %s", dbEngine, dbEdition, licenseModel, region)
	}
	sort.Strings(classes)
	class := classes[0]

	singleAZ, err := rdsInstancePriceForEdition(ctx, bc, region, class, dbEngine, dbEdition, licenseModel, "Single-AZ")
	if err != nil {
		return 0, err
	}
	if singleAZ <= 0 {
		return 0, fmt.Errorf("no Single-AZ reference price for %s/%s/%s/%s in %s", class, dbEngine, dbEdition, licenseModel, region)
	}
	multiAZ, err := rdsInstancePriceForEdition(ctx, bc, region, class, dbEngine, dbEdition, licenseModel, "Multi-AZ")
	if err != nil {
		return 0, err
	}
	return multiAZ / singleAZ, nil
}
