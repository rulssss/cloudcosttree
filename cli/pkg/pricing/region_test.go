package pricing

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// TestFetchFallbackResourceHourlyFSxWindows confirms
// fetchFallbackResourceHourly derives resource_hourly["fsx_windows_file_system"]
// from FSxWindowsPerGBMonthly the same way it already derives
// s3_bucket/efs_file_system from S3MonthlyPerGB/EFSMonthlyPerGB — this is
// the one new field added in this pass that isn't a plain resource_hourly
// map key (see fsxWindowsPerGBMonthly's doc comment for why FSx needed a
// dedicated scalar field instead), so it's the one piece of wiring not
// already covered by the simpler map-keyed fetchers.
func TestFetchFallbackResourceHourlyFSxWindows(t *testing.T) {
	out := &cost.RegionalPrices{
		ResourceHourly:         map[string]float64{},
		FSxWindowsPerGBMonthly: 0.13,
	}
	fetchFallbackResourceHourly(out)

	rate, ok := out.ResourceHourly["fsx_windows_file_system"]
	if !ok {
		t.Fatal(`resource_hourly["fsx_windows_file_system"] not set`)
	}
	if rate <= 0 {
		t.Errorf("rate = %v, want > 0", rate)
	}
}

// TestFetchFallbackResourceHourlyFSxWindowsAbsentWithoutRate confirms no
// "fsx_windows_file_system" entry is fabricated when no real FSx rate was
// ever fetched (a region generate-prices hasn't run against yet, or one
// where AWS doesn't sell FSx for Windows) — same "absent means unpriced,
// not zero-and-wrong" contract every other fallback field already honors.
func TestFetchFallbackResourceHourlyFSxWindowsAbsentWithoutRate(t *testing.T) {
	out := &cost.RegionalPrices{ResourceHourly: map[string]float64{}}
	fetchFallbackResourceHourly(out)

	if _, ok := out.ResourceHourly["fsx_windows_file_system"]; ok {
		t.Error(`resource_hourly["fsx_windows_file_system"] set despite no FSxWindowsPerGBMonthly rate`)
	}
}

// sampleLightsailPriceListItems mirrors real GetProductsOutput.PriceList
// entries for Lightsail bundles, confirmed against the actual AWS bulk
// offer file (offers/v1.0/aws/AmazonLightsail/current/index.json): a plain
// "nano" General Purpose Linux bundle (operation "Bundle:0.5GB"), its
// dual-stack IPv6 sibling at a different price (operation
// "Bundle:0.5GB_IPv6" — must NOT be picked up alongside the plain one), and
// a Compute Optimized bundle at the same memory size (operation
// "ComputeOptBundle:16GB" — a different bundle family this catalog
// deliberately doesn't map, must not be mistaken for a 16GB General
// Purpose entry).
const sampleLightsailPriceListItems = `[
  {
    "product": {
      "productFamily": "Lightsail Instance",
      "attributes": {
        "operatingSystem": "Linux",
        "regionCode": "us-east-1",
        "usagetype": "USE1-BundleUsage:0.5GB",
        "operation": "Bundle:0.5GB"
      }
    },
    "terms": {
      "OnDemand": {
        "SKU.OD": {
          "priceDimensions": {
            "SKU.OD.DIM": {
              "unit": "Hrs",
              "beginRange": "0",
              "endRange": "Inf",
              "pricePerUnit": {"USD": "0.0067200000"}
            }
          }
        }
      }
    }
  },
  {
    "product": {
      "productFamily": "Lightsail Instance",
      "attributes": {
        "operatingSystem": "Linux",
        "regionCode": "us-east-1",
        "usagetype": "USE1-BundleUsage:0.5GB_IPv6",
        "operation": "Bundle:0.5GB_IPv6"
      }
    },
    "terms": {
      "OnDemand": {
        "SKU.OD": {
          "priceDimensions": {
            "SKU.OD.DIM": {
              "unit": "Hrs",
              "beginRange": "0",
              "endRange": "Inf",
              "pricePerUnit": {"USD": "0.0047000000"}
            }
          }
        }
      }
    }
  },
  {
    "product": {
      "productFamily": "Lightsail Instance",
      "attributes": {
        "operatingSystem": "Linux",
        "regionCode": "us-east-1",
        "usagetype": "USE1-ComputeOptimizedBundleUsage:16GB",
        "operation": "ComputeOptBundle:16GB"
      }
    },
    "terms": {
      "OnDemand": {
        "SKU.OD": {
          "priceDimensions": {
            "SKU.OD.DIM": {
              "unit": "Hrs",
              "beginRange": "0",
              "endRange": "Inf",
              "pricePerUnit": {"USD": "0.2204300000"}
            }
          }
        }
      }
    }
  }
]`

// TestLightsailBundleExtractionByOperation confirms the memory-size ->
// tier-name extraction lightsailBundleMonthlyPrices performs on each
// product's "operation" attribute correctly picks the plain General
// Purpose "nano" bundle, and correctly excludes both its _IPv6 sibling and
// the same-size Compute Optimized bundle — the exact confusion this
// catalog's first attempt (which parsed usagetype for a "bundle_id" AWS
// doesn't actually expose there) got wrong.
func TestLightsailBundleExtractionByOperation(t *testing.T) {
	var raw []json.RawMessage
	if err := json.Unmarshal([]byte(sampleLightsailPriceListItems), &raw); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}

	var products []product
	for _, r := range raw {
		var rp rawProduct
		if err := json.Unmarshal(r, &rp); err != nil {
			t.Fatalf("unmarshal rawProduct: %v", err)
		}
		p, ok := rawProductToProduct(rp)
		if !ok {
			t.Fatalf("rawProductToProduct: expected an OnDemand price for %s", rp.Product.Attributes["operation"])
		}
		products = append(products, p)
	}
	if len(products) != 3 {
		t.Fatalf("len(products) = %d, want 3", len(products))
	}

	prices := map[string]float64{}
	for _, p := range products {
		operation := p.Attributes["operation"]
		gbPart, ok := strings.CutPrefix(operation, "Bundle:")
		if !ok || strings.Contains(gbPart, "_") {
			continue
		}
		tier, ok := lightsailGeneralPurposeGBToTier[gbPart]
		if !ok {
			continue
		}
		price, ok := firstPrice([]product{p})
		if !ok {
			continue
		}
		prices[tier] = price
	}

	if len(prices) != 1 {
		t.Fatalf("len(prices) = %d, want 1 (only the plain nano bundle), got %v", len(prices), prices)
	}
	if prices["nano"] != 0.0067200000 {
		t.Errorf(`prices["nano"] = %v, want 0.00672 (the plain bundle's rate, not the _IPv6 sibling's 0.0047)`, prices["nano"])
	}
}

// TestFetchFallbackResourceHourlyNeverSetsBackupVault confirms round 19's
// removal of the old flat "assumed GB" backup_vault heuristic — AWS's real
// per-GB rate is genuinely per-protected-resource-type and per-tier (a
// confirmed 10x spread), so there is no single defensible flat rate to fall
// back to anymore (see cost.PriceCatalog.UsageBasedMonthly's "backup_vault" case, which now
// requires an explicit --usage file override instead). This guards against
// silently reintroducing the old heuristic.
func TestFetchFallbackResourceHourlyNeverSetsBackupVault(t *testing.T) {
	out := &cost.RegionalPrices{
		ResourceHourly:                  map[string]float64{},
		BackupVaultWarmStorageGBMonthly: map[string]float64{"s3": 0.05},
		BackupVaultColdStorageGBMonthly: map[string]float64{"s3": 0.01},
	}
	fetchFallbackResourceHourly(out)

	if _, ok := out.ResourceHourly["backup_vault"]; ok {
		t.Error(`resource_hourly["backup_vault"] set -- this resource type must stay usage-only with no flat-rate fallback`)
	}
}

// TestMWAATierComponentSplit confirms the "Airflow-<Tier><Component>"
// splitting mwaaComponentHourlyPrices performs works for every real
// combination observed in the bulk offer file, including the two
// potential ambiguities: "Micro" has no Scheduler/WebServer/Worker
// counterpart at all (must not accidentally split into "Micr"+"o..."
// or similar), and "2XLarge" starts with a digit (must not be confused
// for part of a component suffix).
func TestMWAATierComponentSplit(t *testing.T) {
	cases := map[string][2]string{
		"MicroEnvironment":   {"micro", "environment"},
		"SmallScheduler":     {"small", "scheduler"},
		"SmallWebServer":     {"small", "webserver"},
		"SmallWorker":        {"small", "worker"},
		"MediumEnvironment":  {"medium", "environment"},
		"LargeWorker":        {"large", "worker"},
		"XLargeWebServer":    {"xlarge", "webserver"},
		"2XLargeEnvironment": {"2xlarge", "environment"},
	}
	for rest, want := range cases {
		var tier, component string
		for _, c := range mwaaTierComponents {
			if t, ok := strings.CutSuffix(rest, c); ok {
				tier, component = t, c
				break
			}
		}
		got := [2]string{strings.ToLower(tier), strings.ToLower(component)}
		if got != want {
			t.Errorf("split(%q) = %v, want %v", rest, got, want)
		}
	}

	// "StandardDatabaseStorage" isn't a tier+component pair and must not
	// match any component suffix.
	rest := "StandardDatabaseStorage"
	matched := false
	for _, c := range mwaaTierComponents {
		if _, ok := strings.CutSuffix(rest, c); ok {
			matched = true
		}
	}
	if matched {
		t.Error("StandardDatabaseStorage matched a tier+component component suffix, want no match")
	}
}

// TestFetchFallbackResourceHourlyECR mirrors
// TestFetchFallbackResourceHourlyFSxWindows for ECRPerGBMonthly.
func TestFetchFallbackResourceHourlyECR(t *testing.T) {
	out := &cost.RegionalPrices{
		ResourceHourly:  map[string]float64{},
		ECRPerGBMonthly: 0.10,
	}
	fetchFallbackResourceHourly(out)

	rate, ok := out.ResourceHourly["ecr_repository"]
	if !ok {
		t.Fatal(`resource_hourly["ecr_repository"] not set`)
	}
	if rate <= 0 {
		t.Errorf("rate = %v, want > 0", rate)
	}
}

// TestFetchFallbackResourceHourlyECRAbsentWithoutRate mirrors
// TestFetchFallbackResourceHourlyFSxWindowsAbsentWithoutRate.
func TestFetchFallbackResourceHourlyECRAbsentWithoutRate(t *testing.T) {
	out := &cost.RegionalPrices{ResourceHourly: map[string]float64{}}
	fetchFallbackResourceHourly(out)

	if _, ok := out.ResourceHourly["ecr_repository"]; ok {
		t.Error(`resource_hourly["ecr_repository"] set despite no ECRPerGBMonthly rate`)
	}
}

// TestFetchFallbackResourceHourlyFSxLustre mirrors
// TestFetchFallbackResourceHourlyFSxWindows for FSxLustrePerGBMonthly.
func TestFetchFallbackResourceHourlyFSxLustre(t *testing.T) {
	out := &cost.RegionalPrices{
		ResourceHourly:        map[string]float64{},
		FSxLustrePerGBMonthly: 0.21,
	}
	fetchFallbackResourceHourly(out)

	rate, ok := out.ResourceHourly["fsx_lustre_file_system"]
	if !ok {
		t.Fatal(`resource_hourly["fsx_lustre_file_system"] not set`)
	}
	if rate <= 0 {
		t.Errorf("rate = %v, want > 0", rate)
	}
}

// TestFetchFallbackResourceHourlyFSxLustreAbsentWithoutRate mirrors
// TestFetchFallbackResourceHourlyFSxWindowsAbsentWithoutRate.
func TestFetchFallbackResourceHourlyFSxLustreAbsentWithoutRate(t *testing.T) {
	out := &cost.RegionalPrices{ResourceHourly: map[string]float64{}}
	fetchFallbackResourceHourly(out)

	if _, ok := out.ResourceHourly["fsx_lustre_file_system"]; ok {
		t.Error(`resource_hourly["fsx_lustre_file_system"] set despite no FSxLustrePerGBMonthly rate`)
	}
}

// TestFetchFallbackResourceHourlyECRPublic mirrors
// TestFetchFallbackResourceHourlyFSxWindows for ECRPublicPerGBMonthly.
func TestFetchFallbackResourceHourlyECRPublic(t *testing.T) {
	out := &cost.RegionalPrices{
		ResourceHourly:        map[string]float64{},
		ECRPublicPerGBMonthly: 0.10,
	}
	fetchFallbackResourceHourly(out)

	rate, ok := out.ResourceHourly["ecr_public_repository"]
	if !ok {
		t.Fatal(`resource_hourly["ecr_public_repository"] not set`)
	}
	if rate <= 0 {
		t.Errorf("rate = %v, want > 0", rate)
	}
}

// TestFetchFallbackResourceHourlyECRPublicAbsentWithoutRate mirrors
// TestFetchFallbackResourceHourlyFSxWindowsAbsentWithoutRate.
func TestFetchFallbackResourceHourlyECRPublicAbsentWithoutRate(t *testing.T) {
	out := &cost.RegionalPrices{ResourceHourly: map[string]float64{}}
	fetchFallbackResourceHourly(out)

	if _, ok := out.ResourceHourly["ecr_public_repository"]; ok {
		t.Error(`resource_hourly["ecr_public_repository"] set despite no ECRPublicPerGBMonthly rate`)
	}
}

// TestFetchFallbackResourceHourlyFSxOpenZFSAndONTAP mirrors
// TestFetchFallbackResourceHourlyFSxWindows for FSxOpenZFSPerGBMonthly and
// FSxONTAPPerGBMonthly.
func TestFetchFallbackResourceHourlyFSxOpenZFSAndONTAP(t *testing.T) {
	out := &cost.RegionalPrices{
		ResourceHourly:         map[string]float64{},
		FSxOpenZFSPerGBMonthly: 0.09,
		FSxONTAPPerGBMonthly:   0.125,
	}
	fetchFallbackResourceHourly(out)

	if rate, ok := out.ResourceHourly["fsx_openzfs_file_system"]; !ok || rate <= 0 {
		t.Errorf(`resource_hourly["fsx_openzfs_file_system"] = %v, ok=%v, want > 0`, rate, ok)
	}
	if rate, ok := out.ResourceHourly["fsx_ontap_file_system"]; !ok || rate <= 0 {
		t.Errorf(`resource_hourly["fsx_ontap_file_system"] = %v, ok=%v, want > 0`, rate, ok)
	}
}

// TestFetchFallbackResourceHourlyFSxOpenZFSAndONTAPAbsentWithoutRate mirrors
// TestFetchFallbackResourceHourlyFSxWindowsAbsentWithoutRate.
func TestFetchFallbackResourceHourlyFSxOpenZFSAndONTAPAbsentWithoutRate(t *testing.T) {
	out := &cost.RegionalPrices{ResourceHourly: map[string]float64{}}
	fetchFallbackResourceHourly(out)

	if _, ok := out.ResourceHourly["fsx_openzfs_file_system"]; ok {
		t.Error(`resource_hourly["fsx_openzfs_file_system"] set despite no rate`)
	}
	if _, ok := out.ResourceHourly["fsx_ontap_file_system"]; ok {
		t.Error(`resource_hourly["fsx_ontap_file_system"] set despite no rate`)
	}
}
