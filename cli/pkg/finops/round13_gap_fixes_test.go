package finops

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestRuleEKSAutoModeUncostedCompute confirms the $0/info nudge fires only
// for an eks_cluster with real declared compute_config.enabled, and stays
// silent for a plain cluster.
func TestRuleEKSAutoModeUncostedCompute(t *testing.T) {
	catalog := testCatalog(t)

	autoMode := model.Resource{Type: "eks_cluster", Name: "main", EKSAutoModeEnabled: true}
	rm := resourceMonthly{Resource: autoMode, Monthly: monthlyCost(autoMode, catalog)}
	rec := ruleEKSAutoModeUncostedCompute(rm, catalog)
	if rec == nil {
		t.Fatal("expected a recommendation for an EKS Auto Mode cluster, got nil")
	}
	if rec.EstimatedSavings != 0 || rec.Severity != "info" {
		t.Errorf("rec = %+v, want EstimatedSavings=0 Severity=info", rec)
	}

	plain := model.Resource{Type: "eks_cluster", Name: "main"}
	rm = resourceMonthly{Resource: plain, Monthly: monthlyCost(plain, catalog)}
	if got := ruleEKSAutoModeUncostedCompute(rm, catalog); got != nil {
		t.Errorf("expected no recommendation for a plain cluster, got %+v", got)
	}
}

// TestRuleGuardDutyProtectionPlanUncosted confirms the $0/info nudge fires
// only for an enabled guardduty_detector_feature, and stays silent for a
// disabled one or an unrelated resource type.
func TestRuleGuardDutyProtectionPlanUncosted(t *testing.T) {
	catalog := testCatalog(t)

	enabled := model.Resource{Type: "guardduty_detector_feature", Name: "eks", GuardDutyFeatureName: "EKS_RUNTIME_MONITORING", GuardDutyFeatureStatus: "ENABLED"}
	rm := resourceMonthly{Resource: enabled, Monthly: monthlyCost(enabled, catalog)}
	rec := ruleGuardDutyProtectionPlanUncosted(rm, catalog)
	if rec == nil {
		t.Fatal("expected a recommendation for an enabled protection plan, got nil")
	}
	if rec.EstimatedSavings != 0 || rec.Severity != "info" {
		t.Errorf("rec = %+v, want EstimatedSavings=0 Severity=info", rec)
	}

	disabled := model.Resource{Type: "guardduty_detector_feature", Name: "eks", GuardDutyFeatureName: "EKS_RUNTIME_MONITORING", GuardDutyFeatureStatus: "DISABLED"}
	rm = resourceMonthly{Resource: disabled, Monthly: monthlyCost(disabled, catalog)}
	if got := ruleGuardDutyProtectionPlanUncosted(rm, catalog); got != nil {
		t.Errorf("expected no recommendation for a disabled feature, got %+v", got)
	}

	other := model.Resource{Type: "guardduty", Name: "main"}
	rm = resourceMonthly{Resource: other, Monthly: monthlyCost(other, catalog)}
	if got := ruleGuardDutyProtectionPlanUncosted(rm, catalog); got != nil {
		t.Errorf("expected no recommendation for a plain guardduty detector, got %+v", got)
	}
}
