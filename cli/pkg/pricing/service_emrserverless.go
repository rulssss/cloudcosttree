package pricing

import (
	"context"
	"fmt"
)

// EMR Serverless (aws_emrserverless_application) bills 3 real, separate
// per-hour dimensions for its "initial_capacity" (the worker count AWS
// keeps running continuously from application creation until the
// application is stopped — confirmed against the real CloudFormation
// registry schema's own property description for
// AWS::EMRServerless::Application.InitialCapacityConfig.WorkerCount:
// "This count will be continued to be maintained until the Application is
// stopped"): vCPU-hours, memory GB-hours, and storage GB-hours, each its
// own bulk-API usagetype under the "ElasticMapReduce" service code.
// Confirmed against the real bulk offer file (this session, us-east-1):
//
//	USE1-EMR-SERVERLESS-vCPUHours        $0.052624/vCPU-hr   (SKU BUBXH2SDZ7KNYCR5)
//	USE1-EMR-SERVERLESS-MemoryGBHours    $0.0057785/GB-hr    (SKU FGBXCQKNA66397Q6)
//	USE1-EMR-SERVERLESS-StorageGBHours   $0.000111/GB-hr     (SKU 5EFW86B395YCZ8ZT)
//	USE1-EMR-SERVERLESS-ARM-vCPUHours    $0.042094/vCPU-hr   (SKU A8XCPNMUC3JNV7HY)
//	USE1-EMR-SERVERLESS-ARM-MemoryGBHours $0.004628/GB-hr    (SKU H79V4WCUMGUD67UU)
//
// There is no separate "EMR-SERVERLESS-ARM-StorageGBHours" SKU anywhere in
// the real bulk offer file (confirmed: only one StorageGBHours usagetype
// exists at all, with no ARM/x86 variant) — storage is genuinely
// architecture-independent, so emrServerlessStorageGBHourly is shared by
// both the x86_64 and arm64 pricing paths in pkg/cost.HourlyRate's
// "emrserverless_application_worker_group" case.
func emrServerlessVCPUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return emrServerlessUsagetypeHourly(ctx, bc, region, "EMR-SERVERLESS-vCPUHours")
}

func emrServerlessMemoryGBHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return emrServerlessUsagetypeHourly(ctx, bc, region, "EMR-SERVERLESS-MemoryGBHours")
}

func emrServerlessStorageGBHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return emrServerlessUsagetypeHourly(ctx, bc, region, "EMR-SERVERLESS-StorageGBHours")
}

func emrServerlessARMVCPUHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return emrServerlessUsagetypeHourly(ctx, bc, region, "EMR-SERVERLESS-ARM-vCPUHours")
}

func emrServerlessARMMemoryGBHourly(ctx context.Context, bc *bulkClient, region string) (float64, error) {
	return emrServerlessUsagetypeHourly(ctx, bc, region, "EMR-SERVERLESS-ARM-MemoryGBHours")
}

// emrServerlessUsagetypeHourly is the shared fetch used by all 5 EMR
// Serverless functions above — each usagetype suffix is a distinct, real
// bulk-API row under the "ElasticMapReduce" service code (see the doc
// comment above this block for confirmed SKUs/rates). hasUsageTypeSuffix's
// stricter "-"+canonical matching (vs. a plain string suffix check) is what
// keeps the non-ARM vCPU/Memory suffixes from ever matching their ARM
// siblings' usagetype strings (e.g. "...EMR-SERVERLESS-vCPUHours" is not a
// "-"-prefixed suffix of "...EMR-SERVERLESS-ARM-vCPUHours").
func emrServerlessUsagetypeHourly(ctx context.Context, bc *bulkClient, region, usagetypeSuffix string) (float64, error) {
	f, err := bc.region(ctx, "ElasticMapReduce", region)
	if err != nil {
		return 0, err
	}
	products := f.products(func(a map[string]string) bool {
		return a["regionCode"] == region
	})
	price, ok := findProduct(products, func(p product) bool {
		return hasUsageTypeSuffix(p.Attributes["usagetype"], usagetypeSuffix)
	})
	if !ok {
		return 0, fmt.Errorf("EMR Serverless %s price not found in %s", usagetypeSuffix, region)
	}
	return price, nil
}
