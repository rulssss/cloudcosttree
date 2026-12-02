package pricing

import (
	"context"
	"fmt"
	"strings"
)

// ebsVolumeTypes maps the AWS "volumeApiName" attribute to this catalog's
// volume-type keys. AWS also returns "standard" (the old, non-SSD magnetic
// type this tool doesn't model) alongside these, which is simply ignored.
var ebsVolumeTypes = []string{"gp2", "gp3", "io1", "io2", "st1", "sc1"}

// ebsMonthlyPerGB fetches every EBS volume type's per-GB monthly price in
// one call (AmazonEC2's "Storage" product family for a region contains all
// of them together, so there's no need for one request per volume type).
func ebsMonthlyPerGB(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Storage"
	})

	prices := make(map[string]float64, len(ebsVolumeTypes))
	for _, volumeType := range ebsVolumeTypes {
		price, ok := findProduct(products, func(p product) bool {
			// Not the Multi-AZ volumes AWS added
			// ("EBS:VolumeUsage.MULTI_AZ_1.gp3", twice the price).
			return p.Attributes["volumeApiName"] == volumeType && !strings.Contains(p.Attributes["usagetype"], "MULTI_AZ")
		})
		if !ok {
			return nil, fmt.Errorf("volume type %q not found in %s", volumeType, region)
		}
		setPrice(prices, volumeType, price)
	}
	return prices, nil
}

// ebsIOPSPricePerUnitMonthly fetches io1's provisioned-IOPS price (io1 and
// io2 are billed identically per provisioned IOPS), the basis for this
// catalog's single iops_price_per_unit_monthly scalar.
func ebsIOPSPricePerUnitMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["volumeApiName"] == "io1" && a["productFamily"] == "System Operation"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "EBS:VolumeP-IOPS.piops")
	})
	if !ok {
		return 0, fmt.Errorf("io1 provisioned IOPS price not found in %s", region)
	}
	return price, nil
}

// ebsGP3IOPSPricePerUnitMonthly fetches gp3's own provisioned-IOPS price
// (usagetype "EBS:VolumeP-IOPS.gp3"), a genuinely separate SKU roughly 13x
// cheaper than io1/io2's "EBS:VolumeP-IOPS.piops"/".io2" rate that
// ebsIOPSPricePerUnitMonthly returns (~$0.005 vs ~$0.065 per IOPS-month in
// us-east-1). gp3 bills only the IOPS provisioned above its free 3,000
// baseline — billedEBSIOPS applies that in the parser, so the value reaching
// pkg/cost is already the billable excess.
func ebsGP3IOPSPricePerUnitMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["volumeApiName"] == "gp3" && a["productFamily"] == "System Operation"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "EBS:VolumeP-IOPS.gp3")
	})
	if !ok {
		return 0, fmt.Errorf("gp3 provisioned IOPS price not found in %s", region)
	}
	return price, nil
}

// ebsIO2IOPSTieredPricePerUnitMonthly fetches io2's graduated
// provisioned-IOPS rates. Unlike io1 (a single flat
// "EBS:VolumeP-IOPS.piops" rate), io2 bills in three brackets, each
// successively cheaper: 0–32,000 IOPS ("EBS:VolumeP-IOPS.io2"),
// 32,001–64,000 (".io2.tier2") and above 64,000 (".io2.tier3"). Returned
// keyed "tier1"/"tier2"/"tier3"; tier1 equals io1's flat rate, but is
// fetched from io2's own SKU so a future divergence is picked up.
func ebsIO2IOPSTieredPricePerUnitMonthly(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return nil, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["volumeApiName"] == "io2" && a["productFamily"] == "System Operation"
	})
	suffixes := map[string]string{
		"tier1": "EBS:VolumeP-IOPS.io2",
		"tier2": "EBS:VolumeP-IOPS.io2.tier2",
		"tier3": "EBS:VolumeP-IOPS.io2.tier3",
	}
	out := make(map[string]float64, len(suffixes))
	for tier, suffix := range suffixes {
		price, ok := findProduct(products, func(p product) bool {
			return hasUsageTypeSuffix(p.Attributes["usagetype"], suffix)
		})
		if !ok {
			return nil, fmt.Errorf("io2 provisioned IOPS price %q not found in %s", suffix, region)
		}
		setPrice(out, tier, price)
	}
	return out, nil
}

// ebsThroughputPricePerMBpsMonthly fetches gp3's provisioned-throughput
// price. AWS bills it per GiBps-month (1024 MiBps); this catalog tracks
// $/MiBps-month, hence the /1024.
func ebsThroughputPricePerMBpsMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Provisioned Throughput"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "EBS:VolumeP-Throughput.gp3")
	})
	if !ok {
		return 0, fmt.Errorf("gp3 provisioned throughput price not found in %s", region)
	}
	return price / 1024, nil
}

// ebsSnapshotPricePerGBMonthly fetches the plain EBS snapshot storage rate,
// excluding the Glacier-archive/Outposts/underbilling variants that share
// the same product family.
func ebsSnapshotPricePerGBMonthly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["productFamily"] == "Storage Snapshot"
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "EBS:SnapshotUsage")
	})
	if !ok {
		return 0, fmt.Errorf("EBS snapshot price not found in %s", region)
	}
	return price, nil
}
