package cost

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func testUsageBasedCatalog() *PriceCatalog {
	return &PriceCatalog{
		usageBasedPerUnitRates: map[string]float64{
			"lambda_function": 0.0000002, // $/request
			"sqs":             0.0000004,
			// cloudfront/cloudfront_distribution are populated with the
			// same rate together, mirroring how the real fetch
			// (pkg/pricing/region.go) writes both ResourceHourly keys too.
			"cloudfront":              0.085,
			"cloudfront_distribution": 0.085,
			// Real us-east-1 rates: REST API $3.50/million, HTTP API
			// $1.00/million requests (confirmed against the bulk offer
			// file's ApiGatewayRequest/ApiGatewayHttpRequest usagetypes).
			"api_gateway":      0.0000035,
			"api_gateway_http": 0.0000010,
		},
		lambdaPerGBSecondUSD:    0.0000166667,
		lambdaPerGBSecondARMUSD: 0.0000133334,
	}
}

func TestUsageBasedMonthlyLambdaNoOverrideFallsBack(t *testing.T) {
	catalog := testUsageBasedCatalog()
	r := model.Resource{Type: "lambda_function"}

	if _, ok := catalog.UsageBasedMonthly(r); ok {
		t.Fatal("expected ok=false with no MonthlyUsageQuantity/LambdaAvgDurationMs/LambdaMemoryMB set")
	}
}

func TestUsageBasedMonthlyLambdaRealMemoryOnly(t *testing.T) {
	catalog := testUsageBasedCatalog()
	r := model.Resource{Type: "lambda_function", LambdaMemoryMB: 1024}

	monthly, ok := catalog.UsageBasedMonthly(r)
	if !ok {
		t.Fatal("expected ok=true when only LambdaMemoryMB is set")
	}
	// Assumed requests (1,000,000) and assumed duration (0.3s), but real
	// 1024MB (1GB) memory instead of the assumed 0.25GB.
	wantGBSeconds := float64(AssumedMonthlyRequests) * 1.0 * AssumedLambdaAvgDurationSeconds
	want := float64(AssumedMonthlyRequests)*0.0000002 + wantGBSeconds*0.0000166667
	if diff := monthly - want; diff > 1e-6 || diff < -1e-6 {
		t.Errorf("monthly = %v, want %v", monthly, want)
	}
}

func TestUsageBasedMonthlyLambdaFullOverride(t *testing.T) {
	catalog := testUsageBasedCatalog()
	r := model.Resource{
		Type:                 "lambda_function",
		MonthlyUsageQuantity: 5_000_000,
		LambdaAvgDurationMs:  800,
		LambdaMemoryMB:       512,
	}

	monthly, ok := catalog.UsageBasedMonthly(r)
	if !ok {
		t.Fatal("expected ok=true")
	}
	requests := 5_000_000.0
	memoryGB := 512.0 / 1024.0
	durationSeconds := 0.8
	want := requests*0.0000002 + (requests*memoryGB*durationSeconds)*0.0000166667
	if diff := monthly - want; diff > 1e-6 || diff < -1e-6 {
		t.Errorf("monthly = %v, want %v", monthly, want)
	}
}

func TestUsageBasedMonthlyLambdaARM64UsesCheaperRate(t *testing.T) {
	catalog := testUsageBasedCatalog()
	x86 := model.Resource{Type: "lambda_function", LambdaMemoryMB: 1024, LambdaArchitecture: "x86_64"}
	arm := model.Resource{Type: "lambda_function", LambdaMemoryMB: 1024, LambdaArchitecture: "arm64"}

	x86Monthly, ok := catalog.UsageBasedMonthly(x86)
	if !ok {
		t.Fatal("expected ok=true for x86_64")
	}
	armMonthly, ok := catalog.UsageBasedMonthly(arm)
	if !ok {
		t.Fatal("expected ok=true for arm64")
	}
	if armMonthly >= x86Monthly {
		t.Errorf("arm64 monthly = %v, want < x86_64 monthly (%v) — arm64's real per-GB-second rate is cheaper", armMonthly, x86Monthly)
	}

	wantGBSeconds := float64(AssumedMonthlyRequests) * 1.0 * AssumedLambdaAvgDurationSeconds
	wantARM := float64(AssumedMonthlyRequests)*0.0000002 + wantGBSeconds*0.0000133334
	if diff := armMonthly - wantARM; diff > 1e-6 || diff < -1e-6 {
		t.Errorf("arm64 monthly = %v, want %v", armMonthly, wantARM)
	}
}

func TestUsageBasedMonthlyLambdaNoArchitectureDefaultsToX86Rate(t *testing.T) {
	catalog := testUsageBasedCatalog()
	noArch := model.Resource{Type: "lambda_function", LambdaMemoryMB: 1024}
	x86 := model.Resource{Type: "lambda_function", LambdaMemoryMB: 1024, LambdaArchitecture: "x86_64"}

	noArchMonthly, ok := catalog.UsageBasedMonthly(noArch)
	if !ok {
		t.Fatal("expected ok=true")
	}
	x86Monthly, ok := catalog.UsageBasedMonthly(x86)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if noArchMonthly != x86Monthly {
		t.Errorf("no-architecture monthly = %v, want %v (same as explicit x86_64, AWS's real default)", noArchMonthly, x86Monthly)
	}
}

func TestUsageBasedMonthlyAPIGatewayRESTvsHTTPRate(t *testing.T) {
	catalog := testUsageBasedCatalog()
	rest := model.Resource{Type: "api_gateway", APIGatewayType: "REST", MonthlyUsageQuantity: 1_000_000}
	http := model.Resource{Type: "api_gateway", APIGatewayType: "HTTP", MonthlyUsageQuantity: 1_000_000}

	restMonthly, ok := catalog.UsageBasedMonthly(rest)
	if !ok {
		t.Fatal("expected ok=true for REST")
	}
	httpMonthly, ok := catalog.UsageBasedMonthly(http)
	if !ok {
		t.Fatal("expected ok=true for HTTP")
	}
	if httpMonthly >= restMonthly {
		t.Errorf("HTTP monthly = %v, want < REST monthly (%v) — HTTP API's real per-request rate is cheaper", httpMonthly, restMonthly)
	}
	if diff := restMonthly - 3.5; diff > 1e-6 || diff < -1e-6 {
		t.Errorf("REST monthly = %v, want 3.5 (1,000,000 * 0.0000035)", restMonthly)
	}
	if diff := httpMonthly - 1.0; diff > 1e-6 || diff < -1e-6 {
		t.Errorf("HTTP monthly = %v, want 1.0 (1,000,000 * 0.0000010)", httpMonthly)
	}
}

func TestUsageBasedMonthlyAPIGatewayNoTypeDefaultsToRESTRate(t *testing.T) {
	catalog := testUsageBasedCatalog()
	noType := model.Resource{Type: "api_gateway", MonthlyUsageQuantity: 1_000_000}
	rest := model.Resource{Type: "api_gateway", APIGatewayType: "REST", MonthlyUsageQuantity: 1_000_000}

	noTypeMonthly, ok := catalog.UsageBasedMonthly(noType)
	if !ok {
		t.Fatal("expected ok=true")
	}
	restMonthly, ok := catalog.UsageBasedMonthly(rest)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if noTypeMonthly != restMonthly {
		t.Errorf("no-APIGatewayType monthly = %v, want %v (defaults to REST rate)", noTypeMonthly, restMonthly)
	}
}

func TestUsageBasedMonthlyLambdaMissingCatalogRate(t *testing.T) {
	catalog := &PriceCatalog{} // no usageBasedPerUnitRates, no lambdaPerGBSecondUSD
	r := model.Resource{Type: "lambda_function", MonthlyUsageQuantity: 5_000_000}

	if _, ok := catalog.UsageBasedMonthly(r); ok {
		t.Fatal("expected ok=false when the catalog has no lambda rate at all (an older catalog)")
	}
}

func TestUsageBasedMonthlyNonLambdaTypes(t *testing.T) {
	catalog := testUsageBasedCatalog()

	t.Run("sqs with override", func(t *testing.T) {
		r := model.Resource{Type: "sqs", MonthlyUsageQuantity: 2_000_000}
		monthly, ok := catalog.UsageBasedMonthly(r)
		if !ok {
			t.Fatal("expected ok=true")
		}
		want := 2_000_000.0 * 0.0000004
		if diff := monthly - want; diff > 1e-9 || diff < -1e-9 {
			t.Errorf("monthly = %v, want %v", monthly, want)
		}
	})

	t.Run("sqs with no override falls back", func(t *testing.T) {
		r := model.Resource{Type: "sqs"}
		if _, ok := catalog.UsageBasedMonthly(r); ok {
			t.Fatal("expected ok=false with no MonthlyUsageQuantity set")
		}
	})

	t.Run("cloudfront_distribution shares cloudfront's rate key", func(t *testing.T) {
		r := model.Resource{Type: "cloudfront_distribution", MonthlyUsageQuantity: 500}
		monthly, ok := catalog.UsageBasedMonthly(r)
		if !ok {
			t.Fatal("expected ok=true")
		}
		want := 500.0 * 0.085
		if diff := monthly - want; diff > 1e-9 || diff < -1e-9 {
			t.Errorf("monthly = %v, want %v", monthly, want)
		}
	})

	t.Run("unrelated resource type is never usage-based", func(t *testing.T) {
		r := model.Resource{Type: "ec2", MonthlyUsageQuantity: 1_000_000}
		if _, ok := catalog.UsageBasedMonthly(r); ok {
			t.Fatal("expected ok=false for a resource type outside the usage-based set")
		}
	})
}

func TestUsageBasedMonthlyNotScaledByCount(t *testing.T) {
	catalog := testUsageBasedCatalog()
	r := model.Resource{Type: "sqs", MonthlyUsageQuantity: 2_000_000, Count: 5}

	monthly, ok := catalog.UsageBasedMonthly(r)
	if !ok {
		t.Fatal("expected ok=true")
	}
	// Deliberately NOT multiplied by Count here — HourlyRate applies that
	// once, uniformly, itself.
	want := 2_000_000.0 * 0.0000004
	if diff := monthly - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("monthly = %v, want %v (unscaled by Count)", monthly, want)
	}
}
