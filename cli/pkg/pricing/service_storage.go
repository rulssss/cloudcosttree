package pricing

import (
	"context"
	"fmt"
	"strings"
)

// s3StorageClass identifies one S3 storage class by AWS's two attributes
// that jointly select it (storageClass alone is ambiguous — e.g.
// "Infrequent Access" covers both standard and one-zone IA).
type s3StorageClass struct {
	storageClass string
	volumeType   string
}

// s3ClassToCatalogKey maps this catalog's s3_monthly_per_gb keys to the AWS
// attributes that identify them. deep_archive is sourced from the
// Intelligent-Tiering Deep Archive Access tier: AWS's Price List "Storage"
// product family has no standalone non-staging line item for plain S3
// Glacier Deep Archive, but this tier bills the identical per-GB rate.
var s3ClassToCatalogKey = map[string]s3StorageClass{
	"standard":            {"General Purpose", "Standard"},
	"intelligent_tiering": {"Intelligent-Tiering", "Intelligent-Tiering Frequent Access"},
	"standard_ia":         {"Infrequent Access", "Standard - Infrequent Access"},
	"one_zone_ia":         {"Infrequent Access", "One Zone - Infrequent Access"},
	"glacier":             {"Archive", "Amazon Glacier"},
	"deep_archive":        {"Intelligent-Tiering", "IntelligentTieringDeepArchiveAccess"},
}

// s3MonthlyPerGB fetches every S3 storage class's per-GB monthly price in
// one call.
func s3MonthlyPerGB(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonS3", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Storage"
	})

	prices := make(map[string]float64, len(s3ClassToCatalogKey))
	for catalogKey, class := range s3ClassToCatalogKey {
		price, ok := findProduct(products, func(p product) bool {
			return p.Attributes["storageClass"] == class.storageClass && p.Attributes["volumeType"] == class.volumeType
		})
		if !ok {
			return nil, fmt.Errorf("S3 storage class %q not found in %s", catalogKey, region)
		}
		setPrice(prices, catalogKey, price)
	}
	return prices, nil
}

// s3IntelligentTieringMonitoringPer1kObjectsMonthly fetches Intelligent-
// Tiering's real per-object monitoring/automation fee, converted to a
// per-1,000-objects monthly figure. Confirmed against the real AmazonS3
// bulk offer file (usagetype "Monitoring-Automation-INT",
// feeDescription "Per object per month monitoring and automation fee for
// objects in Intelligent-Tiering"): $0.0000025/object/month in us-east-1
// ($0.0025 per 1,000 objects/month) — a separate, real charge on top of
// Intelligent-Tiering's own per-GB storage rate (s3MonthlyPerGB above),
// billed on real object count with no Terraform-declarable size (same
// "assumed baseline" posture as AssumedFileSystemGB, see
// cost.AssumedS3ObjectCount's doc comment).
func s3IntelligentTieringMonitoringPer1kObjectsMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonS3", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	perObject, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "Monitoring-Automation-INT")
	})
	if !ok {
		return 0, fmt.Errorf("S3 Intelligent-Tiering monitoring fee not found in %s", region)
	}
	return perObject * 1000, nil
}

// efsMonthlyPerGB fetches Standard and Standard-Infrequent Access's
// per-GB monthly price in one call.
func efsMonthlyPerGB(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonEFS", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})

	standard, ok := findProduct(products, func(p product) bool {
		return p.Attributes["storageClass"] == "General Purpose" && hasUsageTypeSuffix(p.Attributes["usagetype"], "TimedStorage-ByteHrs")
	})
	if !ok {
		return nil, fmt.Errorf("EFS standard storage price not found in %s", region)
	}

	infrequent, ok := findProduct(products, func(p product) bool {
		return p.Attributes["storageClass"] == "Infrequent Access" && hasUsageTypeSuffix(p.Attributes["usagetype"], "IATimedStorage-ByteHrs")
	})
	if !ok {
		return nil, fmt.Errorf("EFS infrequent access storage price not found in %s", region)
	}

	prices := map[string]float64{
		"standard":          standard,
		"infrequent_access": infrequent,
	}

	// oneZone/oneZoneInfrequent are One Zone EFS's own real, separate rates
	// (confirmed against the real bulk offer file: "One Zone-General
	// Purpose"/"TimedStorage-Z-ByteHrs" = $0.16/GB-mo,
	// "One Zone-Infrequent Access"/"IATimedStorage-Z-ByteHrs" = $0.0133/
	// GB-mo in us-east-1 — both genuinely cheaper than their regional
	// Standard/Infrequent Access counterparts above, not a discount applied
	// to them) — selected when aws_efs_file_system declares
	// availability_zone_name (see model.Resource.EFSOneZone). Unlike
	// standard/infrequent above, One Zone genuinely isn't offered in every
	// region (confirmed: several regions' real bulk data has no One
	// Zone-General Purpose product at all) — best-effort, not required, so
	// a region missing it still gets a real standard/infrequent_access
	// price instead of failing this whole fetch.
	if oneZone, ok := findProduct(products, func(p product) bool {
		return p.Attributes["storageClass"] == "One Zone-General Purpose" && hasUsageTypeSuffix(p.Attributes["usagetype"], "TimedStorage-Z-ByteHrs")
	}); ok {
		prices["onezone"] = oneZone
	}
	if oneZoneInfrequent, ok := findProduct(products, func(p product) bool {
		return p.Attributes["storageClass"] == "One Zone-Infrequent Access" && hasUsageTypeSuffix(p.Attributes["usagetype"], "IATimedStorage-Z-ByteHrs")
	}); ok {
		prices["onezone_infrequent_access"] = oneZoneInfrequent
	}

	return prices, nil
}

// efsProvisionedThroughputPerMibpsMonthly fetches Provisioned Throughput's
// real, flat $/MiBps-month rate (usagetype suffix "ProvisionedTP-MiBpsHrs",
// confirmed against the real bulk offer file: $6.00/MiBps-month in
// us-east-1) — a separate billed dimension from storage, independent of
// stored capacity (see model.Resource.EFSProvisionedThroughputMibps).
func efsProvisionedThroughputPerMibpsMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEFS", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "ProvisionedTP-MiBpsHrs")
	})
	if !ok {
		return 0, fmt.Errorf("EFS provisioned throughput price not found in %s", region)
	}
	return price, nil
}

// s3ReplicationRTCPerGB fetches S3 Replication Time Control's real $/GB
// surcharge (usagetype "...S3RTC-Out-Bytes", filtered to this source
// region's own outbound leg via fromRegionCode) — confirmed against the
// real bulk offer file as $0.015/GB to every other region. Only
// cross-region rows are read: Asia Pacific (Hyderabad) publishes its
// same-region row at $0 (every other region charges it), so taking any row
// made Hyderabad's rate depend on row order (2026-12-02). Cross-region is
// also the common case, and this tool can't resolve the destination
// bucket's region (see model.Resource.S3ReplicationEnabled's doc comment
// for why plain, non-RTC replication data transfer stays unpriced).
func s3ReplicationRTCPerGB(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonS3", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["fromRegionCode"] == region && a["toRegionCode"] != region && strings.Contains(a["usagetype"], "S3RTC-Out-Bytes")
	})
	price, ok := findProduct(products, func(product) bool { return true })
	if !ok {
		return 0, fmt.Errorf("S3 Replication Time Control price not found in %s", region)
	}
	return price, nil
}
