package pricing

import (
	"context"
	"testing"
)

// TestCloudWatchAlarmFetchersIgnoreGlobalFreeTierAndDoNotCrossMatch
// confirms the three alarm-rate fetchers each pick their own real
// usagetype and none of them cross-match each other or the account-wide
// "Global-CW:AlarmMonitorUsage" free-tier SKU (empty regionCode).
func TestCloudWatchAlarmFetchersIgnoreGlobalFreeTierAndDoNotCrossMatch(t *testing.T) {
	f := newBulkFileFixture(
		bulkFixtureProduct{
			sku: "STANDARD", productFamily: "Alarm",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "CW:AlarmMonitorUsage"},
			onDemand:   []fixtureDimension{{unit: "Alarms", beginRange: "0", endRange: "Inf", usd: "0.10"}},
		},
		bulkFixtureProduct{
			sku: "HIGHRES", productFamily: "Alarm",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "CW:HighResAlarmMonitorUsage"},
			onDemand:   []fixtureDimension{{unit: "Alarms", beginRange: "0", endRange: "Inf", usd: "0.30"}},
		},
		bulkFixtureProduct{
			sku: "COMPOSITE", productFamily: "Alarm",
			attributes: map[string]string{"regionCode": "us-east-1", "usagetype": "CW:CompositeAlarmMonitorUsage"},
			onDemand:   []fixtureDimension{{unit: "Alarms", beginRange: "0", endRange: "Inf", usd: "0.50"}},
		},
		bulkFixtureProduct{
			sku: "GLOBAL_FREE_TIER", productFamily: "Bundle",
			attributes: map[string]string{"regionCode": "", "usagetype": "Global-CW:AlarmMonitorUsage"},
			onDemand:   []fixtureDimension{{unit: "Alarms", beginRange: "0", endRange: "10", usd: "0"}},
		},
	)
	bc := newTestBulkClient("AmazonCloudWatch", "us-east-1", f)

	standard, err := cloudWatchAlarmStandardMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWatchAlarmStandardMonthly: %v", err)
	}
	if standard != 0.10 {
		t.Errorf("standard = %v, want 0.10 (must not pick the Global- free-tier SKU's 0, or HighRes's 0.30)", standard)
	}

	highres, err := cloudWatchAlarmHighResolutionMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWatchAlarmHighResolutionMonthly: %v", err)
	}
	if highres != 0.30 {
		t.Errorf("highres = %v, want 0.30 (must not cross-match Standard's 0.10)", highres)
	}

	composite, err := cloudWatchCompositeAlarmMonthly(context.Background(), bc, "us-east-1")
	if err != nil {
		t.Fatalf("cloudWatchCompositeAlarmMonthly: %v", err)
	}
	if composite != 0.50 {
		t.Errorf("composite = %v, want 0.50", composite)
	}
}
