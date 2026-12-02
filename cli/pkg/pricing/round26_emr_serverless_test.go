package pricing

import (
	"context"
	"testing"
)

// TestEMRServerlessUsagetypeHourlyDisambiguatesARM confirms
// emrServerlessVCPUHourly/emrServerlessMemoryGBHourly never accidentally
// pick up their ARM siblings' rates (or vice versa) -- the real bulk offer
// file's "USE1-EMR-SERVERLESS-vCPUHours" and
// "USE1-EMR-SERVERLESS-ARM-vCPUHours" usagetypes are both present
// side-by-side under the same "ElasticMapReduce" service code (confirmed
// this session), and hasUsageTypeSuffix's "-"+canonical matching is what
// keeps the plain suffix from also matching the ARM string.
func TestEMRServerlessUsagetypeHourlyDisambiguatesARM(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "X86_VCPU", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-EMR-SERVERLESS-vCPUHours"},
			onDemand: []fixtureDimension{{unit: "vCPU-Hours", beginRange: "0", endRange: "Inf", usd: "0.052624"}},
		},
		bulkFixtureProduct{
			sku: "ARM_VCPU", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-EMR-SERVERLESS-ARM-vCPUHours"},
			onDemand: []fixtureDimension{{unit: "vCPU-Hours", beginRange: "0", endRange: "Inf", usd: "0.042094"}},
		},
		bulkFixtureProduct{
			sku: "X86_MEMORY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-EMR-SERVERLESS-MemoryGBHours"},
			onDemand: []fixtureDimension{{unit: "GB-Hours", beginRange: "0", endRange: "Inf", usd: "0.0057785"}},
		},
		bulkFixtureProduct{
			sku: "ARM_MEMORY", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-EMR-SERVERLESS-ARM-MemoryGBHours"},
			onDemand: []fixtureDimension{{unit: "GB-Hours", beginRange: "0", endRange: "Inf", usd: "0.004628"}},
		},
		bulkFixtureProduct{
			sku: "STORAGE", attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "USE1-EMR-SERVERLESS-StorageGBHours"},
			onDemand: []fixtureDimension{{unit: "GB-Hours", beginRange: "0", endRange: "Inf", usd: "0.000111"}},
		},
	)
	bc := newTestBulkClient("ElasticMapReduce", "us-east-1", f)
	ctx := context.Background()

	if got, err := emrServerlessVCPUHourly(ctx, bc, "us-east-1"); err != nil || got != 0.052624 {
		t.Errorf("emrServerlessVCPUHourly = (%v, %v), want (0.052624, nil)", got, err)
	}
	if got, err := emrServerlessARMVCPUHourly(ctx, bc, "us-east-1"); err != nil || got != 0.042094 {
		t.Errorf("emrServerlessARMVCPUHourly = (%v, %v), want (0.042094, nil)", got, err)
	}
	if got, err := emrServerlessMemoryGBHourly(ctx, bc, "us-east-1"); err != nil || got != 0.0057785 {
		t.Errorf("emrServerlessMemoryGBHourly = (%v, %v), want (0.0057785, nil)", got, err)
	}
	if got, err := emrServerlessARMMemoryGBHourly(ctx, bc, "us-east-1"); err != nil || got != 0.004628 {
		t.Errorf("emrServerlessARMMemoryGBHourly = (%v, %v), want (0.004628, nil)", got, err)
	}
	if got, err := emrServerlessStorageGBHourly(ctx, bc, "us-east-1"); err != nil || got != 0.000111 {
		t.Errorf("emrServerlessStorageGBHourly = (%v, %v), want (0.000111, nil)", got, err)
	}
}
