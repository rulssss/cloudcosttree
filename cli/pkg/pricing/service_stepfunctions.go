package pricing

import (
	"context"
	"fmt"
)

// stepFunctionsStateTransitionPrice fetches Step Functions Standard
// workflows' real per-state-transition rate (usagetype suffix
// "StateTransition", confirmed against the real bulk offer file:
// $0.000025/transition in us-east-1). AWS also publishes a separate
// "Global-StateTransition" SKU for the account-wide free tier (first
// 4,000/month) -- it carries an empty regionCode (confirmed: unlike every
// real per-region SKU here), so the plain regionCode==region filter below
// already excludes it without a special case, the same way
// auroraDSQLPerDPU's doc comment describes for its own "Global-" sibling.
func stepFunctionsStateTransitionPrice(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonStates", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "StateTransition")
	})
	if !ok {
		return 0, fmt.Errorf("Step Functions state transition price not found in %s", region)
	}
	return price, nil
}

// stepFunctionsExpressRequestPrice fetches Step Functions Express
// workflows' real per-request rate (usagetype suffix
// "StepFunctions-Request", confirmed against the real bulk offer file:
// $0.000001/request in us-east-1). This deliberately excludes Express's
// separate GB-Second duration/memory charge ("StepFunctions-GB-Second") --
// see model.Resource.StepFunctionsType's doc comment for why no reliable
// real usage source exists for it.
func stepFunctionsExpressRequestPrice(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	f, err := bc.region(ctx, "AmazonStates", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], "StepFunctions-Request")
	})
	if !ok {
		return 0, fmt.Errorf("Step Functions Express request price not found in %s", region)
	}
	return price, nil
}
