package pricing

import (
	"context"
	"fmt"
)

// syntheticsCanaryPerRun fetches CloudWatch Synthetics' real flat
// per-canary-run rate (usagetype suffix "CW:Canary-runs", confirmed against
// the real AmazonCloudWatch bulk offer file: SKU 5UHPES8UN3HUSRZ5,
// $0.0012/run in us-east-1; SKU 99SHU43RCSXKUKHK, $0.0014/run in eu-west-1
// — a real, region-varying rate, not a flat global figure). AWS also
// publishes a separate account-wide free-tier decoy SKU
// ("Global-CW:Canary-runs", SKU CCC6XKS9YEDWTEX3, empty regionCode, $0/run,
// group "CW-MonthlyFree-Canaries" — the first 100 runs/month/account) — the
// plain regionCode==region product filter below already excludes it, same
// mechanism documented on cloudWatchAlarmStandardMonthly
// (service_cloudwatchalarms.go), no special case needed.
func syntheticsCanaryPerRun(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonCloudWatch", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "CW:Canary-runs")
	})
	if !ok {
		return 0, fmt.Errorf("CloudWatch Synthetics canary run price not found in %s", region)
	}
	return price, nil
}
