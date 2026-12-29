package finops

import (
	"maps"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// testCatalog loads the repo's real bundled price catalog for us-east-1, so
// rule tests exercise the same monthly-cost math production runs use,
// instead of a hand-rolled stub (mirrors pkg/policy's engine_test.go).
func testCatalog(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	path := filepath.Join("..", "..", "..", "data", "prices.json")
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// testCatalogWithReservedRates builds a small, self-contained catalog (via
// cost.LoadPriceCatalogForRegion's real JSON-parsing path, not a hand-built
// struct literal — cost.PriceCatalog's fields are unexported to another
// package) that deterministically has 1yr-no-upfront Reserved Instance
// rates for m5.xlarge/db.t3.medium, independent of whatever data/prices.json
// happens to currently hold. ruleReservedCapacityCandidate's real-savings
// branch must not depend on the ambient state of the bundled catalog file —
// see TestRuleReservedCapacityCandidate for why (the bundled catalog will
// gain real reserved rates once "update-prices" is run for real, and this
// helper keeps that day from silently changing what this test asserts).
func testCatalogWithReservedRates(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.xlarge": 0.192, "t3.micro": 0.0104},
      "ec2_reserved_1yr_no_upfront_hourly": {"m5.xlarge": 0.129},
      "rds_instance_hourly": {"db.t3.medium": 0.30},
      "rds_reserved_1yr_no_upfront_hourly": {"db.t3.medium": 0.20},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture catalog: %v", err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// testCatalogWithoutReservedRates is testCatalogWithReservedRates' opposite
// number: a self-contained fixture that deterministically has no reserved
// rate for m5.xlarge, independent of whatever data/prices.json happens to
// currently hold. The "no reserved rate: unquantified nudge" branch of
// TestRuleReservedCapacityCandidate used to rely on the bundled catalog
// simply not having this data yet — exactly the assumption
// testCatalogWithReservedRates' doc comment warned would eventually go
// stale once "update-prices" ran for real, which it since has.
func testCatalogWithoutReservedRates(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.xlarge": 0.192, "t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture catalog: %v", err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// testCatalogWithLambdaArmRates is a self-contained fixture with real,
// deterministic Lambda x86_64/arm64 per-GB-second rates (the actual
// us-east-1 bulk offer file values confirmed for this feature: arm64 is
// cheaper at $0.0000133334 vs x86_64's $0.0000166667/GB-s) — independent of
// whether data/prices.json has been regenerated with the arm64 rate yet.
func testCatalogWithLambdaArmRates(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"lambda_function": 0.001},
      "usage_based_per_unit_rates": {"lambda_function": 0.0000002},
      "lambda_per_gb_second_usd": 0.0000166667,
      "lambda_per_gb_second_arm_usd": 0.0000133334,
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture catalog: %v", err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

func TestRuleLambdaGravitonMigration(t *testing.T) {
	catalog := testCatalogWithLambdaArmRates(t)

	t.Run("x86_64 (declared) gets a real arm64 recommendation", func(t *testing.T) {
		r := model.Resource{Type: "lambda_function", Name: "api", LambdaMemoryMB: 1024, LambdaArchitecture: "x86_64"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleLambdaGravitonMigration(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation for an x86_64 Lambda, got nil")
		}
		if rec.EstimatedSavings <= 0 {
			t.Errorf("EstimatedSavings = %v, want > 0", rec.EstimatedSavings)
		}
		if rec.Topic != TopicLambdaGravitonCandidate {
			t.Errorf("Topic = %q, want %q", rec.Topic, TopicLambdaGravitonCandidate)
		}
		if rec.Fix == nil {
			t.Fatal("expected a Fix")
		}
		if !rec.Fix.NeedsReview {
			t.Error("expected Fix.NeedsReview = true (architecture change, not a free repricing)")
		}
		if rec.Fix.Flags["lambda-architecture"] != "arm64" {
			t.Errorf("Fix.Flags[lambda-architecture] = %q, want arm64", rec.Fix.Flags["lambda-architecture"])
		}
	})

	t.Run("no architecture declared defaults to x86_64 and still gets flagged", func(t *testing.T) {
		r := model.Resource{Type: "lambda_function", Name: "api", LambdaMemoryMB: 1024}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if rec := ruleLambdaGravitonMigration(rm, catalog); rec == nil {
			t.Error("expected a recommendation when LambdaArchitecture is unset (defaults to x86_64), got nil")
		}
	})

	t.Run("already arm64 is never flagged", func(t *testing.T) {
		r := model.Resource{Type: "lambda_function", Name: "api", LambdaMemoryMB: 1024, LambdaArchitecture: "arm64"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if rec := ruleLambdaGravitonMigration(rm, catalog); rec != nil {
			t.Errorf("expected no recommendation for an already-arm64 Lambda, got %+v", rec)
		}
	})

	t.Run("non-Lambda resource is never flagged", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "web", InstanceType: "m5.large"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if rec := ruleLambdaGravitonMigration(rm, catalog); rec != nil {
			t.Errorf("expected no recommendation for a non-Lambda resource, got %+v", rec)
		}
	})

	t.Run("catalog with no confirmed arm64 rate never fires", func(t *testing.T) {
		const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"lambda_function": 0.001},
      "usage_based_per_unit_rates": {"lambda_function": 0.0000002},
      "lambda_per_gb_second_usd": 0.0000166667,
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
		path := filepath.Join(t.TempDir(), "prices.json")
		if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
			t.Fatalf("write fixture catalog: %v", err)
		}
		noArm, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
		if err != nil {
			t.Fatalf("LoadPriceCatalogForRegion: %v", err)
		}
		r := model.Resource{Type: "lambda_function", Name: "api", LambdaMemoryMB: 1024}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, noArm)}
		if rec := ruleLambdaGravitonMigration(rm, noArm); rec != nil {
			t.Errorf("expected no recommendation when the catalog has no confirmed arm64 rate, got %+v", rec)
		}
	})
}

func TestRuleLambdaFunctionURLInsteadOfAPIGateway(t *testing.T) {
	catalog := testCatalog(t)

	t.Run("confirmed simple Lambda proxy gets flagged with the full monthly cost as savings", func(t *testing.T) {
		r := model.Resource{Type: "api_gateway", Name: "api", APIGatewayType: "REST", APIGatewayLambdaProxySimpleTarget: "my-handler"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleLambdaFunctionURLInsteadOfAPIGateway(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation for a confirmed simple Lambda-proxy API Gateway, got nil")
		}
		if rec.EstimatedSavings != rm.Monthly {
			t.Errorf("EstimatedSavings = %v, want %v (the full monthly cost — Function URL has no charge of its own)", rec.EstimatedSavings, rm.Monthly)
		}
		if rec.Topic != TopicLambdaFunctionURLCandidate {
			t.Errorf("Topic = %q, want %q", rec.Topic, TopicLambdaFunctionURLCandidate)
		}
		if !strings.Contains(rec.Message, "my-handler") {
			t.Errorf("Message = %q, want it to name the real target Lambda", rec.Message)
		}
		if rec.Fix != nil {
			t.Errorf("expected no Fix (not a single-attribute what-if change), got %+v", rec.Fix)
		}
	})

	t.Run("no confirmed target is never flagged", func(t *testing.T) {
		r := model.Resource{Type: "api_gateway", Name: "api", APIGatewayType: "REST"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if rec := ruleLambdaFunctionURLInsteadOfAPIGateway(rm, catalog); rec != nil {
			t.Errorf("expected no recommendation when APIGatewayLambdaProxySimpleTarget is unset, got %+v", rec)
		}
	})

	t.Run("non-api_gateway resource is never flagged", func(t *testing.T) {
		r := model.Resource{Type: "lambda_function", Name: "fn", LambdaMemoryMB: 512}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if rec := ruleLambdaFunctionURLInsteadOfAPIGateway(rm, catalog); rec != nil {
			t.Errorf("expected no recommendation for a non-api_gateway resource, got %+v", rec)
		}
	})

	t.Run("zero monthly cost is never flagged", func(t *testing.T) {
		r := model.Resource{Type: "api_gateway", Name: "api", APIGatewayLambdaProxySimpleTarget: "my-handler"}
		rm := resourceMonthly{Resource: r, Monthly: 0}
		if rec := ruleLambdaFunctionURLInsteadOfAPIGateway(rm, catalog); rec != nil {
			t.Errorf("expected no recommendation when there's no real monthly cost to eliminate, got %+v", rec)
		}
	})
}

func TestRuleGP2ToGP3(t *testing.T) {
	catalog := testCatalog(t)
	r := model.Resource{Type: "ebs", Name: "data", VolumeType: "gp2", SizeGB: 500}
	rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}

	rec := ruleGP2ToGP3(rm, catalog)
	if rec == nil {
		t.Fatal("expected a recommendation for a gp2 volume, got nil")
	}
	if rec.EstimatedSavings <= 0 {
		t.Errorf("EstimatedSavings = %v, want > 0", rec.EstimatedSavings)
	}

	// gp3 itself should not be flagged again.
	r.VolumeType = "gp3"
	rm = resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
	if got := ruleGP2ToGP3(rm, catalog); got != nil {
		t.Errorf("expected no recommendation for an already-gp3 volume, got %+v", got)
	}
}

// A gp2 volume over 170 GiB is faster than what gp3 includes: the fix keeps
// that speed and the saving counts paying for it.
func TestRuleGP2ToGP3KeepsPerformance(t *testing.T) {
	catalog := testCatalog(t)
	for _, c := range []struct {
		size             int
		iops, throughput string
		review           bool
	}{
		{size: 100},
		{size: 170},
		{size: 200, review: true}, // the extra throughput costs more than the switch saves
		{size: 500, throughput: "250"},
		{size: 1000, throughput: "250"},
		{size: 2000, iops: "6000", throughput: "250"},
		{size: 8000, iops: "16000", throughput: "250"},
	} {
		r := model.Resource{Type: "ebs", Name: "data", VolumeType: "gp2", SizeGB: c.size}
		before := monthlyCost(r, catalog)
		rec := ruleGP2ToGP3(resourceMonthly{Resource: r, Monthly: before}, catalog)
		if rec == nil || rec.Fix == nil {
			t.Fatalf("%d GB: got %+v, want a recommendation with a fix", c.size, rec)
		}
		want := map[string]string{"volume-type": "gp3"}
		r.VolumeType = "gp3"
		if c.iops != "" {
			want["iops"] = c.iops
			r.IOPS, _ = strconv.Atoi(c.iops)
		}
		if c.throughput != "" {
			want["throughput"] = c.throughput
			r.Throughput = 250
		}
		if !maps.Equal(rec.Fix.Flags, want) || rec.Fix.NeedsReview != c.review {
			t.Errorf("%d GB: fix = %+v, want flags %v, review %v", c.size, rec.Fix, want, c.review)
		}
		if after := monthlyCost(r, catalog); rec.EstimatedSavings <= 0 || math.Abs(before-after-rec.EstimatedSavings) > 0.001 {
			t.Errorf("%d GB: saving %.2f, want %.2f - %.2f", c.size, rec.EstimatedSavings, before, after)
		}
		if faster := c.throughput != "" || c.review; faster != strings.Contains(rec.Message, "250 MiB/s") {
			t.Errorf("%d GB: message %q", c.size, rec.Message)
		}
	}
}

// TestRuleDynamoProvisionedHighCapacityCountsGSICapacity is a regression
// test for the same GSI-write-amplification gap TestHourlyRateDynamoDB
// AddsGSICapacityOnTopOfTable covers in pkg/cost: a table whose own RCU+WCU
// sits under dynamoHighCapacityUnits should still be flagged once its GSIs'
// own provisioned capacity (billed on top of the table's, not folded into
// it) pushes the combined total over the threshold — and the savings
// estimate/message should account for that GSI capacity too, not just the
// table's.
func TestRuleDynamoProvisionedHighCapacityCountsGSICapacity(t *testing.T) {
	catalog := testCatalog(t)

	// Table alone: 15+15=30, under the 50 threshold — no recommendation.
	tableOnly := model.Resource{Type: "dynamodb_table", Name: "orders", DynamoMode: "provisioned", DynamoRCU: 15, DynamoWCU: 15}
	rm := resourceMonthly{Resource: tableOnly, Monthly: monthlyCost(tableOnly, catalog)}
	if got := ruleDynamoProvisionedHighCapacity(rm, catalog); got != nil {
		t.Errorf("expected no recommendation for a table under threshold on its own, got %+v", got)
	}

	// Same table plus two GSIs: table (30) + GSIs (30) = 60, over threshold.
	withGSI := tableOnly
	withGSI.DynamoGSIRCU = 15
	withGSI.DynamoGSIWCU = 15
	rm = resourceMonthly{Resource: withGSI, Monthly: monthlyCost(withGSI, catalog)}
	rec := ruleDynamoProvisionedHighCapacity(rm, catalog)
	if rec == nil {
		t.Fatal("expected a recommendation once GSI capacity pushes the combined total over threshold, got nil")
	}
	if rec.EstimatedSavings <= 0 {
		t.Errorf("EstimatedSavings = %v, want > 0", rec.EstimatedSavings)
	}
	if !strings.Contains(rec.Message, "GSI") {
		t.Errorf("Message = %q, want it to mention the GSI capacity driving this recommendation", rec.Message)
	}
}

func TestRuleOldGenerationInstance(t *testing.T) {
	catalog := testCatalog(t)

	cases := []struct {
		name         string
		instanceType string
		wantNil      bool
	}{
		{"old generation t2", "t2.micro", false},
		{"current generation t3", "t3.micro", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := model.Resource{Type: "ec2", Name: "web", InstanceType: tc.instanceType}
			rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
			rec := ruleOldGenerationInstance(rm, catalog)
			if tc.wantNil && rec != nil {
				t.Errorf("expected no recommendation for %s, got %+v", tc.instanceType, rec)
			}
			if !tc.wantNil && rec == nil {
				t.Errorf("expected a recommendation for %s, got nil", tc.instanceType)
			}
			if rec != nil && rec.EstimatedSavings <= 0 {
				t.Errorf("EstimatedSavings = %v, want > 0", rec.EstimatedSavings)
			}
		})
	}
}

// TestRuleOldGenerationInstanceNewlyAddedFamilies exercises m4/c4/r4, the
// families widened onto pkg/pricing.DefaultEC2InstanceTypes specifically to
// close this rule's real gap: before that widening, HourlyRate had no rate
// for m4/c4/r4 at all, so a resource declaring one of them rendered
// unpriced rather than just missing this recommendation. This uses a
// self-contained fixture catalog (mirroring testCatalogWithReservedRates'
// rationale) rather than testCatalog's real bundled data/prices.json,
// because the bundled catalog only gains real m4/c4/r4 rates once
// "update-prices" is run for real against the widened list -- this test
// must pass before and after that happens.
func TestRuleOldGenerationInstanceNewlyAddedFamilies(t *testing.T) {
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {
        "m4.large": 0.10, "m5.large": 0.096,
        "c4.large": 0.10, "c5.large": 0.085,
        "r4.large": 0.133, "r5.large": 0.126
      },
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture catalog: %v", err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}

	for _, instanceType := range []string{"m4.large", "c4.large", "r4.large"} {
		t.Run(instanceType, func(t *testing.T) {
			r := model.Resource{Type: "ec2", Name: "web", InstanceType: instanceType}
			monthly := monthlyCost(r, catalog)
			if monthly <= 0 {
				t.Fatalf("monthlyCost(%s) = %v, want > 0 (this is exactly the 'unpriced' bug that motivated widening the catalog)", instanceType, monthly)
			}
			rm := resourceMonthly{Resource: r, Monthly: monthly}

			rec := ruleOldGenerationInstance(rm, catalog)
			if rec == nil {
				t.Fatalf("expected a recommendation for %s, got nil", instanceType)
			}
			if rec.EstimatedSavings <= 0 {
				t.Errorf("EstimatedSavings = %v, want > 0", rec.EstimatedSavings)
			}
		})
	}
}

func TestMapInstanceGeneration(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"t2.micro", "t3.micro", true},
		{"db.t2.medium", "db.t3.medium", true},
		{"cache.m4.large", "cache.m5.large", true},
		{"t3.micro", "", false},
		{"not-an-instance-type", "", false},
	}

	for _, tc := range cases {
		got, _, _, ok := mapInstanceGeneration(tc.in)
		if ok != tc.wantOK {
			t.Errorf("mapInstanceGeneration(%q) ok = %v, want %v", tc.in, ok, tc.wantOK)
			continue
		}
		if ok && got != tc.want {
			t.Errorf("mapInstanceGeneration(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMapInstanceGenerationForType_OpenSearch(t *testing.T) {
	cases := []struct {
		resourceType string
		in           string
		want         string
		wantOK       bool
	}{
		// OpenSearch: the ".search" suffix must survive the family swap, and
		// the family (not the size) is what gets swapped.
		{"opensearch_domain", "m4.large.search", "m5.large.search", true},
		{"opensearch_domain", "c4.2xlarge.search", "c5.2xlarge.search", true},
		{"opensearch_domain_master", "m3.medium.search", "m5.medium.search", true},
		{"opensearch_domain", "m5.large.search", "", false}, // already current gen
		{"opensearch_domain", "m4.large", "", false},        // not a real OpenSearch type (no suffix)
		// Non-OpenSearch types are unaffected — plain path.
		{"ec2", "t2.micro", "t3.micro", true},
		{"redshift", "dc2.large", "", false}, // dc2 is current gen; dc1->dc2 not in the table
	}
	for _, tc := range cases {
		got, _, _, ok := mapInstanceGenerationForType(tc.resourceType, tc.in)
		if ok != tc.wantOK {
			t.Errorf("mapInstanceGenerationForType(%q, %q) ok = %v, want %v", tc.resourceType, tc.in, ok, tc.wantOK)
			continue
		}
		if ok && got != tc.want {
			t.Errorf("mapInstanceGenerationForType(%q, %q) = %q, want %q", tc.resourceType, tc.in, got, tc.want)
		}
	}
}

func TestRuleOldGenerationInstance_OpenSearch(t *testing.T) {
	catalog := testCatalog(t)

	old := model.Resource{Type: "opensearch_domain", Name: "logs", InstanceType: "m4.large.search", Count: 3}
	rm := resourceMonthly{Resource: old, Monthly: monthlyCost(old, catalog)}
	if rm.Monthly <= 0 {
		t.Fatalf("monthlyCost(m4.large.search) = %v, want > 0", rm.Monthly)
	}
	rec := ruleOldGenerationInstance(rm, catalog)
	if rec == nil {
		t.Fatal("expected a previous-generation recommendation for m4.large.search, got nil")
	}
	if rec.EstimatedSavings <= 0 {
		t.Errorf("EstimatedSavings = %v, want > 0", rec.EstimatedSavings)
	}
	if !strings.Contains(rec.Message, "m5.large.search") {
		t.Errorf("Message = %q, want it to name the m5.large.search replacement", rec.Message)
	}

	current := model.Resource{Type: "opensearch_domain", Name: "logs", InstanceType: "m5.large.search", Count: 3}
	rmCur := resourceMonthly{Resource: current, Monthly: monthlyCost(current, catalog)}
	if rec := ruleOldGenerationInstance(rmCur, catalog); rec != nil {
		t.Errorf("expected no recommendation for current-gen m5.large.search, got %+v", rec)
	}
}

func TestMapInstanceFamily(t *testing.T) {
	cases := []struct {
		in     string
		table  map[string]string
		want   string
		wantOK bool
	}{
		{"m5.xlarge", x86ToGraviton, "m6g.xlarge", true},
		{"db.m5.large", x86ToGraviton, "db.m6g.large", true},
		{"t3.micro", x86ToGraviton, "t4g.micro", true},
		{"m6g.xlarge", x86ToGraviton, "", false},
		{"m4.large", x86ToGraviton, "", false},
		{"not-an-instance-type", x86ToGraviton, "", false},
	}

	for _, tc := range cases {
		got, _, _, ok := mapInstanceFamily(tc.in, tc.table)
		if ok != tc.wantOK {
			t.Errorf("mapInstanceFamily(%q) ok = %v, want %v", tc.in, ok, tc.wantOK)
			continue
		}
		if ok && got != tc.want {
			t.Errorf("mapInstanceFamily(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRuleGravitonMigration(t *testing.T) {
	catalog := testCatalog(t)

	cases := []struct {
		name         string
		resourceType string
		instanceType string
		wantNil      bool
	}{
		{"x86 m5 has a Graviton equivalent", "ec2", "m5.large", false},
		{"x86 t3 has a Graviton equivalent", "ec2", "t3.medium", false},
		{"already Graviton", "ec2", "m6g.large", true},
		{"old-generation x86 is out of scope for this rule", "ec2", "m4.large", true},
		{"RDS x86 has a Graviton equivalent", "rds", "db.m5.large", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := model.Resource{Type: tc.resourceType, Name: "api", InstanceType: tc.instanceType}
			rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
			rec := ruleGravitonMigration(rm, catalog)
			if tc.wantNil && rec != nil {
				t.Errorf("expected no recommendation for %s %s, got %+v", tc.resourceType, tc.instanceType, rec)
			}
			if !tc.wantNil && rec == nil {
				t.Errorf("expected a recommendation for %s %s, got nil", tc.resourceType, tc.instanceType)
			}
			if rec != nil {
				if rec.EstimatedSavings <= 0 {
					t.Errorf("EstimatedSavings = %v, want > 0", rec.EstimatedSavings)
				}
				if rec.Topic != TopicGravitonCandidate {
					t.Errorf("Topic = %q, want %q", rec.Topic, TopicGravitonCandidate)
				}
			}
		})
	}

	t.Run("elasticache_cluster on an x86 node type is flagged with a bare-node-type Fix", func(t *testing.T) {
		ecCatalog := elastiCacheGravitonCatalog(t)
		r := model.Resource{Type: "elasticache_cluster", Name: "sessions", InstanceType: "cache.r5.xlarge_redis", Count: 2}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, ecCatalog), Catalog: ecCatalog}
		rec := ruleGravitonMigration(rm, ecCatalog)
		if rec == nil {
			t.Fatal("expected a recommendation for an x86 ElastiCache node type, got nil")
		}
		// (0.548 - 0.347) per node × 2 nodes.
		want := (0.548 - 0.347) * 2 * cost.HoursPerMonth
		if diff := rec.EstimatedSavings - want; diff > 0.02 || diff < -0.02 {
			t.Errorf("EstimatedSavings = %v, want ~%v", rec.EstimatedSavings, want)
		}
		if rec.Topic != TopicGravitonCandidate {
			t.Errorf("Topic = %q, want %q", rec.Topic, TopicGravitonCandidate)
		}
		if rec.Fix == nil {
			t.Fatal("Fix = nil, want a node_type Fix (instance-class is now a registered flag for elasticache)")
		}
		if got := rec.Fix.Flags["instance-class"]; got != "cache.r6g.xlarge" {
			t.Errorf("Fix instance-class = %q, want the bare Graviton node type %q (no engine suffix)", got, "cache.r6g.xlarge")
		}
		if !rec.Fix.NeedsReview {
			t.Error("Fix.NeedsReview = false, want true (architecture change, review before applying)")
		}
		if !strings.Contains(rec.Message, "cache.r6g.xlarge") || strings.Contains(rec.Message, "_redis") {
			t.Errorf("Message = %q, want the bare Graviton node type, no engine suffix", rec.Message)
		}
	})

	t.Run("elasticache_cluster already on Graviton is not flagged", func(t *testing.T) {
		ecCatalog := elastiCacheGravitonCatalog(t)
		r := model.Resource{Type: "elasticache_cluster", Name: "sessions", InstanceType: "cache.r6g.xlarge_redis"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, ecCatalog), Catalog: ecCatalog}
		if rec := ruleGravitonMigration(rm, ecCatalog); rec != nil {
			t.Errorf("expected no recommendation for an already-Graviton node type, got %+v", rec)
		}
	})
}

func elastiCacheGravitonCatalog(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"m5.large": 0.096},
      "elasticache_node_engine_hourly": {"cache.r5.xlarge_redis": 0.548, "cache.r6g.xlarge_redis": 0.347},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

func TestRuleReservedCapacityCandidate(t *testing.T) {
	catalog := testCatalog(t)

	t.Run("steady-state high-cost EC2 is flagged (no reserved rate in catalog: unquantified nudge)", func(t *testing.T) {
		catalog := testCatalogWithoutReservedRates(t)
		r := model.Resource{Type: "ec2", Name: "api", InstanceType: "m5.xlarge"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if rm.Monthly < reservedCandidateMonthlyThreshold {
			t.Fatalf("fixture monthly cost %.2f is below the test threshold, adjust instance type", rm.Monthly)
		}
		rec := ruleReservedCapacityCandidate(rm, catalog)
		if rec == nil {
			t.Fatal("expected an informational recommendation, got nil")
		}
		if rec.EstimatedSavings != 0 {
			t.Errorf("EstimatedSavings = %v, want 0 (bundled test catalog has no reserved rate for this type)", rec.EstimatedSavings)
		}
		if rec.Severity != "info" {
			t.Errorf("Severity = %q, want %q", rec.Severity, "info")
		}
		if rec.Topic != TopicReservedCandidate {
			t.Errorf("Topic = %q, want %q", rec.Topic, TopicReservedCandidate)
		}
	})

	t.Run("steady-state high-cost EC2 with a reserved rate is quantified", func(t *testing.T) {
		reservedCatalog := testCatalogWithReservedRates(t)
		r := model.Resource{Type: "ec2", Name: "api", InstanceType: "m5.xlarge"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, reservedCatalog)}
		if rm.Monthly < reservedCandidateMonthlyThreshold {
			t.Fatalf("fixture monthly cost %.2f is below the test threshold, adjust instance type", rm.Monthly)
		}

		rec := ruleReservedCapacityCandidate(rm, reservedCatalog)
		if rec == nil {
			t.Fatal("expected a recommendation, got nil")
		}
		wantSavings := (0.192 - 0.129) * cost.HoursPerMonth
		if diff := rec.EstimatedSavings - wantSavings; diff > 0.01 || diff < -0.01 {
			t.Errorf("EstimatedSavings = %v, want ~%v", rec.EstimatedSavings, wantSavings)
		}
		if rec.Severity == "info" {
			t.Errorf("Severity = %q, want a real severity now that savings are quantified", rec.Severity)
		}
		if rec.Topic != TopicReservedCandidate {
			t.Errorf("Topic = %q, want %q", rec.Topic, TopicReservedCandidate)
		}
	})

	t.Run("steady-state high-cost RDS with a reserved rate is quantified", func(t *testing.T) {
		reservedCatalog := testCatalogWithReservedRates(t)
		r := model.Resource{Type: "rds", Name: "main", InstanceType: "db.t3.medium"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, reservedCatalog)}
		if rm.Monthly < reservedCandidateMonthlyThreshold {
			t.Fatalf("fixture monthly cost %.2f is below the test threshold, adjust instance class", rm.Monthly)
		}

		rec := ruleReservedCapacityCandidate(rm, reservedCatalog)
		if rec == nil {
			t.Fatal("expected a recommendation, got nil")
		}
		wantSavings := (0.30 - 0.20) * cost.HoursPerMonth
		if diff := rec.EstimatedSavings - wantSavings; diff > 0.01 || diff < -0.01 {
			t.Errorf("EstimatedSavings = %v, want ~%v", rec.EstimatedSavings, wantSavings)
		}
	})

	t.Run("resource with autoscaling is not flagged", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "api", InstanceType: "m5.xlarge", AutoScalingMin: 1, AutoScalingMax: 3}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if got := ruleReservedCapacityCandidate(rm, catalog); got != nil {
			t.Errorf("expected no recommendation for an autoscaled resource, got %+v", got)
		}
	})

	t.Run("low-cost resource is not flagged", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "api", InstanceType: "t3.micro"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if got := ruleReservedCapacityCandidate(rm, catalog); got != nil {
			t.Errorf("expected no recommendation for a low-cost resource, got %+v", got)
		}
	})
}

func TestIsNonProdEnvironment(t *testing.T) {
	cases := []struct {
		name string
		r    model.Resource
		want bool
	}{
		{"dev name", model.Resource{Name: "dev-web"}, true},
		{"staging name", model.Resource{Name: "web-staging"}, true},
		{"sandbox tag", model.Resource{Name: "web", Tags: map[string]string{"Environment": "Sandbox"}}, true},
		{"env tag lowercase key", model.Resource{Name: "web", Tags: map[string]string{"env": "qa"}}, true},
		{"prod name", model.Resource{Name: "prod-web"}, false},
		{"prod tag", model.Resource{Name: "web", Tags: map[string]string{"Environment": "production"}}, false},
		{"substring false positive: latest", model.Resource{Name: "latest-app"}, false},
		{"substring false positive: underdevelopment", model.Resource{Name: "underdevelopment-svc"}, false},
		{"no signal at all", model.Resource{Name: "billing-api"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isNonProdEnvironment(tc.r); got != tc.want {
				t.Errorf("isNonProdEnvironment(%+v) = %v, want %v", tc.r, got, tc.want)
			}
		})
	}
}

func TestRuleNonProdAlwaysOn(t *testing.T) {
	catalog := testCatalog(t)

	t.Run("non-prod EC2 running 24/7 is flagged with real savings", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "dev-web", InstanceType: "m5.xlarge"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleNonProdAlwaysOn(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation for a non-prod always-on EC2, got nil")
		}
		if rec.EstimatedSavings <= 0 {
			t.Errorf("EstimatedSavings = %v, want > 0", rec.EstimatedSavings)
		}
	})

	t.Run("non-prod RDS running 24/7 is flagged", func(t *testing.T) {
		r := model.Resource{Type: "rds", Name: "staging-db", InstanceType: "db.t3.medium"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleNonProdAlwaysOn(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation for a non-prod always-on RDS, got nil")
		}
	})

	t.Run("prod-named resource is not flagged", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "prod-web", InstanceType: "m5.xlarge"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if got := ruleNonProdAlwaysOn(rm, catalog); got != nil {
			t.Errorf("expected no recommendation for a prod-named resource, got %+v", got)
		}
	})

	t.Run("resource with no non-prod signal is not flagged", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "billing-api", InstanceType: "m5.xlarge"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if got := ruleNonProdAlwaysOn(rm, catalog); got != nil {
			t.Errorf("expected no recommendation without a non-prod signal, got %+v", got)
		}
	})

	t.Run("non-prod resource with an ASG is not flagged", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "dev-web", InstanceType: "m5.xlarge", AutoScalingMin: 1, AutoScalingMax: 3}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if got := ruleNonProdAlwaysOn(rm, catalog); got != nil {
			t.Errorf("expected no recommendation for an autoscaled resource, got %+v", got)
		}
	})

	t.Run("non-prod resource already scheduled to reduced hours is not re-flagged", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "dev-web", InstanceType: "m5.xlarge", HoursPerMonth: 173}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if got := ruleNonProdAlwaysOn(rm, catalog); got != nil {
			t.Errorf("expected no recommendation for an already-scheduled resource, got %+v", got)
		}
	})

	t.Run("non-ec2/rds resource type is not flagged", func(t *testing.T) {
		r := model.Resource{Type: "ebs", Name: "dev-data", VolumeType: "gp3", SizeGB: 100}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if got := ruleNonProdAlwaysOn(rm, catalog); got != nil {
			t.Errorf("expected no recommendation for a non-ec2/rds resource type, got %+v", got)
		}
	})
}

func TestRuleS3NoLifecyclePolicy(t *testing.T) {
	catalog := testCatalog(t)

	t.Run("bucket with no lifecycle configured is flagged, no dollar figure", func(t *testing.T) {
		r := model.Resource{Type: "s3_bucket", Name: "assets"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}

		rec := ruleS3NoLifecyclePolicy(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation, got nil")
		}
		if rec.EstimatedSavings != 0 {
			t.Errorf("EstimatedSavings = %v, want 0 (informational nudge only)", rec.EstimatedSavings)
		}
		if rec.Topic != topicS3NoLifecycle {
			t.Errorf("Topic = %q, want %q", rec.Topic, topicS3NoLifecycle)
		}
	})

	t.Run("bucket with lifecycle configured is never flagged", func(t *testing.T) {
		r := model.Resource{Type: "s3_bucket", Name: "assets", LifecycleConfigured: true}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}

		if got := ruleS3NoLifecyclePolicy(rm, catalog); got != nil {
			t.Errorf("expected nil for a bucket with a lifecycle rule declared, got %+v", got)
		}
	})

	t.Run("non-S3 type is never flagged", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "worker", InstanceType: "m5.large"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}

		if got := ruleS3NoLifecyclePolicy(rm, catalog); got != nil {
			t.Errorf("expected nil for a non-S3 resource, got %+v", got)
		}
	})
}

// TestRuleDynamoProvisionedHighCapacityUsesRealUsageWhenAvailable confirms
// the message honestly distinguishes a real, --with-usage/--usage-file-
// backed on-demand comparison from the flat assumed-baseline fallback,
// instead of always claiming the estimate is a guess even when it isn't.
func TestRuleDynamoProvisionedHighCapacityUsesRealUsageWhenAvailable(t *testing.T) {
	catalog := testCatalog(t)

	assumed := model.Resource{Type: "dynamodb_table", Name: "orders", DynamoMode: "provisioned", DynamoRCU: 30, DynamoWCU: 30}
	rm := resourceMonthly{Resource: assumed, Monthly: monthlyCost(assumed, catalog)}
	rec := ruleDynamoProvisionedHighCapacity(rm, catalog)
	if rec == nil {
		t.Fatal("expected a recommendation for a high-capacity table, got nil")
	}
	if !strings.Contains(rec.Message, "assumes a small baseline") {
		t.Errorf("Message = %q, want it to disclose the assumed-baseline estimate when no real usage data is present", rec.Message)
	}

	withUsage := assumed
	withUsage.DynamoDBOnDemandReadRequestUnits = 1_000_000
	withUsage.DynamoDBOnDemandWriteRequestUnits = 500_000
	rm = resourceMonthly{Resource: withUsage, Monthly: monthlyCost(withUsage, catalog)}
	rec = ruleDynamoProvisionedHighCapacity(rm, catalog)
	if rec == nil {
		t.Fatal("expected a recommendation for a high-capacity table with real usage data, got nil")
	}
	if !strings.Contains(rec.Message, "real observed traffic") {
		t.Errorf("Message = %q, want it to disclose the real-usage-backed estimate", rec.Message)
	}
	if rec.Fix == nil || !rec.Fix.NeedsReview {
		t.Error("expected Fix.NeedsReview = true even with real usage data (mode switch is a real operational change, not just a pricing guess)")
	}
}
