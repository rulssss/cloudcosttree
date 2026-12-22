package pricing

import (
	"context"
	"fmt"
)

// ec2OnDemandMarket reports whether a, an AmazonEC2 product's attributes,
// is the regular on-demand market. AWS also lists GPU types (p4d, p5, p6,
// trn2 ...) under marketoption "CapacityBlock" (operation
// "RunInstances:CB") with a $0.00 placeholder price and otherwise
// identical attributes; picking that row priced p5.4xlarge in us-east-1 at
// $0 instead of its real $6.88/hour (found with the catalog zero-rate
// check, TestCatalogHasNoUnexplainedZeroRates). Older rows have no
// marketoption at all, which also means on-demand.
func ec2OnDemandMarket(a map[string]string) bool {
	m := a["marketoption"]
	return m == "" || m == "OnDemand"
}

// ec2LinuxPrice fetches the on-demand hourly price of instanceType running
// shared-tenancy Linux (no license, no pre-installed software) in region —
// the same basis pkg/cost.HourlyRate assumes for its "ec2_hourly" table.
func ec2LinuxPrice(ctx context.Context, bc *bulkClient, region, instanceType string) (float64, error) {
	return ec2OSPrice(ctx, bc, region, instanceType, "Linux")
}

func ec2OSPrice(ctx context.Context, bc *bulkClient, region, instanceType, operatingSystem string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] == instanceType && a["operatingSystem"] == operatingSystem &&
			a["tenancy"] == "Shared" && a["preInstalledSw"] == "NA" && a["capacitystatus"] == "Used" && a["licenseModel"] == "No License required" && ec2OnDemandMarket(a)
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("no on-demand price found for %s/%s in %s", instanceType, operatingSystem, region)
	}
	return price, nil
}

// ec2DedicatedLinuxPrice fetches instanceType's real Dedicated Instance
// (tenancy = "dedicated") on-demand hourly price for shared-tenancy Linux's
// same OS/license/pre-installed-software basis — a genuinely separate,
// real SKU from ec2LinuxPrice's Shared-tenancy rate (confirmed against the
// real bulk offer file: usagetype "DedicatedUsage:<type>", not
// "DedicatedRes:<type>" — the latter is a distinct, $0-priced "Dedicated
// Reservation" product family, not the per-instance-hour rate a plain
// aws_instance with tenancy="dedicated" actually bills; e.g. m5.large in
// us-east-1 bills $0.102/hr Dedicated vs $0.096/hr Shared, confirmed a
// real, modest premium rather than the commonly-cited ~10% rule of thumb).
// A non-Linux OS on Dedicated tenancy has its own real rates
// (ec2DedicatedNonLinuxHourlyPrices).
func ec2DedicatedLinuxPrice(ctx context.Context, bc *bulkClient, region, instanceType string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] == instanceType && a["operatingSystem"] == "Linux" &&
			a["tenancy"] == "Dedicated" && a["preInstalledSw"] == "NA" && a["capacitystatus"] == "Used" && a["licenseModel"] == "No License required" && ec2OnDemandMarket(a)
	})
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("no dedicated-tenancy on-demand price found for %s in %s", instanceType, region)
	}
	return price, nil
}

// ec2LinuxReservedPrice fetches instanceType's 1-year, no-upfront, standard
// Reserved Instance hourly rate for shared-tenancy Linux in region — the
// same product basis ec2LinuxPrice uses for on-demand, so the two rates are
// directly comparable (see pkg/cost.PriceCatalog.ReservedSavingsHourly).
func ec2LinuxReservedPrice(ctx context.Context, bc *bulkClient, region, instanceType string) (float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return 0, err
	}
	products := f.reservedProducts(func(a map[string]string) bool {
		return a["regionCode"] == region && a["instanceType"] == instanceType && a["operatingSystem"] == "Linux" &&
			a["tenancy"] == "Shared" && a["preInstalledSw"] == "NA" && a["capacitystatus"] == "Used" && a["licenseModel"] == "No License required" && ec2OnDemandMarket(a)
	}, "1yr", "standard", "No Upfront")
	price, ok := firstPrice(products)
	if !ok {
		return 0, fmt.Errorf("no 1yr no-upfront reserved price found for %s in %s", instanceType, region)
	}
	return price, nil
}

// ec2NonLinuxAWSOS maps this catalog's non-Linux OS keys to the AmazonEC2
// bulk file's "operatingSystem" attribute values.
var ec2NonLinuxAWSOS = map[string]string{
	"windows": "Windows",
	"rhel":    "RHEL",
	"sles":    "SUSE",
}

// ec2NonLinuxHourlyPrices returns the real per-instance-type on-demand
// hourly rate for each non-Linux OS (windows/rhel/sles) on the same
// Shared-tenancy / AWS-provided-license / no-pre-installed-software /
// used-capacity basis ec2LinuxPrice uses, keyed
// os -> instanceType -> USD/hr, in one pass over the AmazonEC2 region file
// (no extra bulk fetch). AWS's real OS premium is NOT a flat multiple of
// the Linux rate — the Windows premium is a flat ~$0.046/vCPU-hr (so the
// Windows/Linux ratio ranges from ~1.2x on memory- and storage-heavy
// families up to ~2.1x on compute families), SUSE is a capped flat fee,
// RHEL a per-vCPU adder with a cap — so osMultipliers' single
// m5.large-derived scalar over- or under-charges every other family. This
// table lets HourlyRate price the exact rate; a type absent here is one AWS
// doesn't sell with that OS, left unpriced.
func ec2NonLinuxHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]map[string]float64, error) {
	return ec2NonLinuxHourlyPricesForTenancy(ctx, bc, region, "Shared")
}

// ec2DedicatedNonLinuxHourlyPrices is ec2NonLinuxHourlyPrices for
// Dedicated tenancy: the "Used" capacity status keeps only the
// "DedicatedUsage:<type>" rows, the per-instance-hour rate a dedicated
// instance bills, and drops "DedicatedRes" ($0, a Capacity Reservation's
// allocated hours) and "UnusedDed" (its unused hours). Checked against the
// mx-central-1 bulk file (2026-12-22): m7i.large Dedicated is $0.11642
// Linux, $0.14522 RHEL, $0.17272 SUSE and $0.20842 Windows.
func ec2DedicatedNonLinuxHourlyPrices(ctx context.Context, bc *bulkClient, region string) (map[string]map[string]float64, error) {
	return ec2NonLinuxHourlyPricesForTenancy(ctx, bc, region, "Dedicated")
}

func ec2NonLinuxHourlyPricesForTenancy(ctx context.Context, bc *bulkClient, region, tenancy string) (map[string]map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return nil, err
	}
	awsToKey := map[string]string{}
	for key, aws := range ec2NonLinuxAWSOS {
		awsToKey[aws] = key
	}
	out := map[string]map[string]float64{}
	products := f.products(func(a map[string]string) bool {
		if a["regionCode"] != region || a["tenancy"] != tenancy || a["preInstalledSw"] != "NA" ||
			a["capacitystatus"] != "Used" || a["licenseModel"] != "No License required" || !ec2OnDemandMarket(a) {
			return false
		}
		_, ok := awsToKey[a["operatingSystem"]]
		return ok
	})
	for _, p := range products {
		key := awsToKey[p.Attributes["operatingSystem"]]
		instanceType := p.Attributes["instanceType"]
		if key == "" || instanceType == "" {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok || price <= 0 {
			continue
		}
		if out[key] == nil {
			out[key] = map[string]float64{}
		}
		setPrice(out[key], instanceType, price)
	}
	if len(out) == 0 {
		if tenancy == "Shared" {
			return nil, fmt.Errorf("no non-Linux EC2 prices found in %s", region)
		}
		return nil, fmt.Errorf("no dedicated-tenancy non-Linux EC2 prices found in %s", region)
	}
	return out, nil
}

// osMultipliers derives a flat, region-wide OS price multiplier for
// windows/rhel/sles by comparing each OS's price for ec2OSBenchmarkInstanceType
// against that same type's Linux price (linuxBenchmarkPrice). "linux" itself
// is always 1. Kept as HourlyRate's fallback for instance types absent from
// ec2NonLinuxHourlyPrices' per-type table.
func osMultipliers(ctx context.Context, bc *bulkClient, region string, linuxBenchmarkPrice float64) (map[string]float64, []string) {
	multipliers := map[string]float64{"linux": 1}
	var warnings []string

	if linuxBenchmarkPrice <= 0 {
		warnings = append(warnings, fmt.Sprintf("%s: no Linux reference price (%s), could not derive OS multiplier", region, ec2OSBenchmarkInstanceType))
		return multipliers, warnings
	}

	for catalogOS, awsOS := range map[string]string{
		"windows": "Windows",
		"rhel":    "RHEL",
		"sles":    "SUSE",
	} {
		price, err := ec2OSPrice(ctx, bc, region, ec2OSBenchmarkInstanceType, awsOS)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: OS multiplier %q: %v", region, catalogOS, err))
			continue
		}
		multipliers[catalogOS] = price / linuxBenchmarkPrice
	}
	return multipliers, warnings
}

// discoveredEC2InstanceTypes returns every current-generation, standard
// (non-bare-metal, non-burstable-credit-specification-variant) Linux/Shared
// instance type AWS actually sells in region, per the real bulk data —
// replacing a hand-picked list with the same "ask AWS what it actually
// sells" approach effectiveRDSInstanceClasses already uses. Filtered to the
// exact same OS/tenancy/license/capacity basis ec2LinuxPrice already prices
// against, so every returned type is guaranteed priceable, not just present
// in the catalog under some other billing combination.
func discoveredEC2InstanceTypes(ctx context.Context, bc *bulkClient, region string) ([]string, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var types []string
	for _, p := range f.Products {
		a := p.Attributes
		if a["regionCode"] != region || a["operatingSystem"] != "Linux" || a["tenancy"] != "Shared" ||
			a["preInstalledSw"] != "NA" || a["capacitystatus"] != "Used" || a["licenseModel"] != "No License required" ||
			a["currentGeneration"] != "Yes" {
			continue
		}
		t := a["instanceType"]
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		types = append(types, t)
	}
	return types, nil
}

// ec2InstanceVCPU maps every current-generation EC2 instance type sold in
// region to its real declared vCPU count (the bulk offer file's "vcpu"
// attribute, e.g. "2" for m5.large) — used to convert AWS Batch's
// compute_resources.desired_vcpus/min_vcpus (a total vCPU
// budget, not an instance count) into a real number of instances of the
// declared instance_type, instead of guessing. One pass over the same
// AmazonEC2 region file discoveredEC2InstanceTypes already reads, so no
// extra bulk fetch.
func ec2InstanceVCPU(ctx context.Context, bc *bulkClient, region string) (map[string]float64, error) {
	f, err := bc.region(ctx, "AmazonEC2", region)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, p := range f.Products {
		a := p.Attributes
		if a["regionCode"] != region || a["operatingSystem"] != "Linux" || a["tenancy"] != "Shared" ||
			a["preInstalledSw"] != "NA" || a["capacitystatus"] != "Used" || a["licenseModel"] != "No License required" ||
			a["currentGeneration"] != "Yes" {
			continue
		}
		t := a["instanceType"]
		if t == "" {
			continue
		}
		if _, exists := out[t]; exists {
			continue
		}
		var vcpu float64
		if _, err := fmt.Sscanf(a["vcpu"], "%f", &vcpu); err != nil || vcpu <= 0 {
			continue
		}
		out[t] = vcpu
	}
	return out, nil
}

// effectiveEC2InstanceTypes is discoveredEC2InstanceTypes' fail-soft merge
// with curated — see effectiveRDSInstanceClasses' doc comment for the same
// pattern and reasoning (a transient discovery failure falls back to
// curated unchanged, never a broken run).
func effectiveEC2InstanceTypes(ctx context.Context, bc *bulkClient, region string, curated []string) []string {
	discovered, err := discoveredEC2InstanceTypes(ctx, bc, region)
	if err != nil || len(discovered) == 0 {
		return curated
	}
	seen := make(map[string]bool, len(curated)+len(discovered))
	merged := make([]string, 0, len(curated)+len(discovered))
	for _, t := range curated {
		if !seen[t] {
			seen[t] = true
			merged = append(merged, t)
		}
	}
	for _, t := range discovered {
		if !seen[t] {
			seen[t] = true
			merged = append(merged, t)
		}
	}
	return merged
}
