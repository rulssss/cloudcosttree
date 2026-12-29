package cost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// assumedVolumeTestCatalog is testCatalog's fixture plus resource_hourly
// entries for every type assumedVolumeReasons covers, so HourlyRate prices
// them successfully via the flat fallback (rather than returning
// ErrUnpriced, which would make assumedVolumeInfo's "err == nil" precondition
// moot).
func assumedVolumeTestCatalog(t *testing.T) *PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {
        "sqs": 0.0000005,
        "sns": 0.0000005,
        "guardduty": 0.000004,
        "kinesis_firehose": 0.00003,
        "cloudfront": 0.00007,
        "lambda_function": 0.0000007,
        "dynamodb_table": 0.0000015
      },
      "usage_based_per_unit_rates": {
        "sqs": 0.0000004
      },
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

func TestAssumedVolumeSQSWithNoRealUsage(t *testing.T) {
	catalog := assumedVolumeTestCatalog(t)
	calc := NewCalculator(catalog)
	breakdown, err := calc.Estimate(model.Infrastructure{
		Resources: []model.Resource{{Name: "jobs", Type: "sqs"}},
	})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	node := breakdown.Children[0]
	if !node.AssumedVolume {
		t.Fatalf("sqs with no --usage/--with-usage input should be AssumedVolume=true, got false (Unavailable=%v %q)", node.Unavailable, node.UnavailableReason)
	}
	if !strings.Contains(node.AssumedVolumeReason, "requests/month") {
		t.Errorf("AssumedVolumeReason = %q, want it to mention requests/month", node.AssumedVolumeReason)
	}
	if node.Monthly <= 0 {
		t.Errorf("Monthly = %v, want a real priced number even though it's assumed", node.Monthly)
	}
}

func TestAssumedVolumeSQSClearsWithRealUsage(t *testing.T) {
	catalog := assumedVolumeTestCatalog(t)
	calc := NewCalculator(catalog)
	breakdown, err := calc.Estimate(model.Infrastructure{
		Resources: []model.Resource{{Name: "jobs", Type: "sqs", MonthlyUsageQuantity: 5_000_000}},
	})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	node := breakdown.Children[0]
	if node.AssumedVolume {
		t.Errorf("sqs with a real declared MonthlyUsageQuantity should be AssumedVolume=false, got true (%q)", node.AssumedVolumeReason)
	}
}

func TestAssumedVolumeKinesisFirehoseKDSSourceIsRealZeroNotAssumed(t *testing.T) {
	catalog := assumedVolumeTestCatalog(t)
	calc := NewCalculator(catalog)
	breakdown, err := calc.Estimate(model.Infrastructure{
		Resources: []model.Resource{{Name: "s", Type: "kinesis_firehose", KinesisFirehoseSourceType: "KDS"}},
	})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	node := breakdown.Children[0]
	if node.AssumedVolume {
		t.Errorf("a KDS-sourced Firehose stream is a real, confirmed $0 -- should never be AssumedVolume, got reason %q", node.AssumedVolumeReason)
	}
	if node.Monthly != 0 {
		t.Errorf("Monthly = %v, want 0 for a KDS-sourced Firehose stream", node.Monthly)
	}
}

func TestAssumedVolumeKinesisFirehoseNonKDSIsAssumed(t *testing.T) {
	catalog := assumedVolumeTestCatalog(t)
	calc := NewCalculator(catalog)
	breakdown, err := calc.Estimate(model.Infrastructure{
		Resources: []model.Resource{{Name: "s", Type: "kinesis_firehose"}},
	})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	node := breakdown.Children[0]
	if !node.AssumedVolume {
		t.Fatalf("a non-KDS Firehose stream with no usage input should be AssumedVolume=true")
	}
}

func TestAssumedVolumeDynamoDBProvisionedWithNoDeclaredCapacity(t *testing.T) {
	catalog := assumedVolumeTestCatalog(t)
	calc := NewCalculator(catalog)
	breakdown, err := calc.Estimate(model.Infrastructure{
		Resources: []model.Resource{{Name: "t", Type: "dynamodb_table"}},
	})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	node := breakdown.Children[0]
	if !node.AssumedVolume {
		t.Fatalf("dynamodb_table with no declared RCU/WCU should be AssumedVolume=true")
	}
}

func TestAssumedVolumeDynamoDBProvisionedWithRealCapacityIsNotAssumed(t *testing.T) {
	catalog := assumedVolumeTestCatalog(t)
	calc := NewCalculator(catalog)
	breakdown, err := calc.Estimate(model.Infrastructure{
		Resources: []model.Resource{{Name: "t", Type: "dynamodb_table", DynamoRCU: 10, DynamoWCU: 10}},
	})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	node := breakdown.Children[0]
	if node.AssumedVolume {
		t.Errorf("dynamodb_table with real declared RCU/WCU should be AssumedVolume=false, got reason %q", node.AssumedVolumeReason)
	}
}

func TestAssumedVolumeLambdaFunctionWithNoRealUsage(t *testing.T) {
	catalog := assumedVolumeTestCatalog(t)
	calc := NewCalculator(catalog)
	breakdown, err := calc.Estimate(model.Infrastructure{
		Resources: []model.Resource{{Name: "f", Type: "lambda_function"}},
	})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	node := breakdown.Children[0]
	if !node.AssumedVolume {
		t.Fatalf("lambda_function with no usage input should be AssumedVolume=true")
	}
}

func TestAssumedVolumeNotSetForTypesOutsideTheEligibleSet(t *testing.T) {
	catalog := assumedVolumeTestCatalog(t)
	calc := NewCalculator(catalog)
	breakdown, err := calc.Estimate(model.Infrastructure{
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.micro"}},
	})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	node := breakdown.Children[0]
	if node.AssumedVolume {
		t.Errorf("ec2 is priced from real declared config, never an assumed volume -- got AssumedVolume=true, reason %q", node.AssumedVolumeReason)
	}
}

// A Terraform Lambda always declares its memory, which is enough to price it
// from its own size; the invocations are still assumed and must be said so.
func TestAssumedInfoLambdaNamesOnlyWhatIsAssumed(t *testing.T) {
	catalog, err := LoadPriceCatalogForRegion("../../../data/prices.json", "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		r    model.Resource
		want string
	}{
		{"nothing declared", model.Resource{}, "1M invocations/month, 256 MB memory, 300 ms avg duration"},
		{"memory declared", model.Resource{LambdaMemoryMB: 128}, "1M invocations/month, 300 ms avg duration"},
		{"memory and duration", model.Resource{LambdaMemoryMB: 128, LambdaAvgDurationMs: 50}, "1M invocations/month"},
		{"invocations declared", model.Resource{LambdaMemoryMB: 128, MonthlyUsageQuantity: 5}, ""},
		{"no traffic declared", model.Resource{LambdaMemoryMB: 128, DeclaredZeroUsage: true}, ""},
	} {
		tc.r.Type, tc.r.Name = "lambda_function", "f"
		if got, assumed, _ := catalog.AssumedInfo(tc.r); got != tc.want || assumed != (tc.want != "") {
			t.Errorf("%s: got %q assumed=%v, want %q", tc.name, got, assumed, tc.want)
		}
	}
}
