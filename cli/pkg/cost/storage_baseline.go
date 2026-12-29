package cost

import "strings"

// The free gp3 baseline is applied here, when pricing, not by the parsers:
// model.Resource.IOPS/Throughput hold what the configuration declares
// (since 2026-12-02). Applying it in the parsers left every other way in
// (the YAML format, what-if --iops/--throughput, FinOps re-pricing an io1
// volume as gp3, --write-changes) handling a "billed" value as a declared
// one: a gp3 volume declared at 10,000 IOPS in YAML was charged for all
// 10,000.

// billedEBSIOPS/billedEBSThroughput compute the real, already-billable
// portion of a declared EBS iops/throughput value — shared by all three
// input formats (Terraform/CloudFormation/Pulumi) so the free-baseline math
// lives in one place rather than being duplicated per format. Confirmed
// against AWS's own EBS docs: gp3 volumes include 3,000 IOPS / 125 MiB/s at
// no extra charge, and AWS only bills the excess above that baseline (see
// ebsIOPSPricePerUnitMonthly/ebsThroughputPricePerMBpsMonthly in
// pkg/pricing/service_ebs.go for the real per-unit rate this excess is
// priced at). io1/io2 have no free baseline at all — Provisioned IOPS
// storage bills 100% of the declared amount regardless of use (AWS's own
// wording: "you are charged for the provisioned resources whether or not
// you use them"). gp2/st1/sc1 don't expose iops/throughput as separately
// billed dimensions on EBS at all (already folded into their per-GB rate),
// so any declared value for those volume types is ignored here.
func billedEBSIOPS(volumeType string, declaredIOPS int) int {
	switch strings.ToLower(strings.TrimSpace(volumeType)) {
	case "io1", "io2":
		return declaredIOPS
	case "gp3":
		if declaredIOPS > ebsGP3BaselineIOPS {
			return declaredIOPS - ebsGP3BaselineIOPS
		}
	}
	return 0
}

func billedEBSThroughput(volumeType string, declaredThroughput float64) float64 {
	if strings.EqualFold(strings.TrimSpace(volumeType), "gp3") && declaredThroughput > ebsGP3BaselineThroughputMBps {
		return declaredThroughput - ebsGP3BaselineThroughputMBps
	}
	// io1/io2 have no separately billed throughput dimension (their
	// throughput scales with provisioned IOPS instead, already captured by
	// billedEBSIOPS above); gp2/st1/sc1 don't expose one either.
	return 0
}

const (
	ebsGP3BaselineIOPS           = 3000
	ebsGP3BaselineThroughputMBps = 125
)

// billedRDSIOPS/billedRDSThroughput mirror billedEBSIOPS/billedEBSThroughput
// for RDS storage, which is genuinely more complex than plain EBS: gp3's
// free baseline depends on BOTH the declared engine AND the allocated
// storage size (confirmed against AWS's RDS storage docs). For Db2/MariaDB/
// MySQL/PostgreSQL the baseline jumps from 3,000 IOPS/125 MiB/s to 12,000
// IOPS/500 MiB/s once allocated storage reaches 400 GiB (AWS stripes the
// volume across 4 disks at that point); for Oracle the same jump happens at
// 200 GiB; SQL Server never stripes and always uses the 3,000/125 baseline
// regardless of size. io1/io2 have no free baseline on RDS either (same
// "billed whether used or not" real pricing as plain EBS Provisioned IOPS).
// An unrecognized/empty engine conservatively assumes the low, always-safe
// 3,000/125 baseline (never the higher one) — the higher baseline is a
// system-specific carve-out this project won't grant to a resource it can't
// positively identify the engine of, per the project's standing rule
// against guessing in a direction that could produce a confidently wrong
// number (here: silently undercharging by assuming a 400/200 GiB engine
// when the resource's real engine actually stripes lower).
func billedRDSIOPS(engine, volumeType string, allocatedStorageGB, declaredIOPS int) int {
	switch strings.ToLower(strings.TrimSpace(volumeType)) {
	case "io1", "io2":
		return declaredIOPS
	case "gp3":
		baseline, _ := rdsGP3Baseline(engine, allocatedStorageGB)
		if declaredIOPS > baseline {
			return declaredIOPS - baseline
		}
	}
	return 0
}

func billedRDSThroughput(engine, volumeType string, allocatedStorageGB int, declaredThroughput float64) float64 {
	if strings.EqualFold(strings.TrimSpace(volumeType), "gp3") {
		_, baselineThroughput := rdsGP3Baseline(engine, allocatedStorageGB)
		if declaredThroughput > baselineThroughput {
			return declaredThroughput - baselineThroughput
		}
	}
	return 0
}

// rdsGP3Baseline returns the free IOPS/throughput baseline for a gp3 RDS
// volume of the given engine and allocated storage size.
func rdsGP3Baseline(engine string, allocatedStorageGB int) (iops int, throughputMBps float64) {
	engine = strings.ToLower(strings.TrimSpace(engine))
	switch {
	case strings.HasPrefix(engine, "sqlserver"):
		return 3000, 125
	case strings.HasPrefix(engine, "oracle"):
		if allocatedStorageGB >= 200 {
			return 12000, 500
		}
		return 3000, 125
	case engine == "mysql", engine == "mariadb", strings.HasPrefix(engine, "postgres"), strings.HasPrefix(engine, "db2"):
		if allocatedStorageGB >= 400 {
			return 12000, 500
		}
		return 3000, 125
	default:
		return 3000, 125
	}
}

// RDSGP3Limits returns what gp3 storage includes on an RDS database, and the
// most IOPS it can be provisioned to, from AWS's RDS storage docs. Below 400
// GiB (Oracle: 200) every engine but SQL Server gets the included IOPS and no
// more. An engine it doesn't know is taken as one of those.
func RDSGP3Limits(engine string, allocatedStorageGB int) (includedIOPS int, includedThroughputMBps float64, maxIOPS int) {
	includedIOPS, includedThroughputMBps = rdsGP3Baseline(engine, allocatedStorageGB)
	switch {
	case strings.HasPrefix(strings.ToLower(strings.TrimSpace(engine)), "sqlserver"):
		maxIOPS = 80000
	case includedIOPS > 3000 || allocatedStorageGB >= 400:
		maxIOPS = 64000
	default:
		maxIOPS = includedIOPS
	}
	return includedIOPS, includedThroughputMBps, maxIOPS
}
