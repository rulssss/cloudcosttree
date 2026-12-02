package finops

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestRuleCloudWatchLogsNoRetention(t *testing.T) {
	catalog := testCatalog(t)

	t.Run("log group with no retention is flagged", func(t *testing.T) {
		r := model.Resource{Type: "cloudwatch_log_group", Name: "/aws/lambda/api"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleCloudWatchLogsNoRetention(rm, catalog)
		if rec == nil {
			t.Fatal("expected a governance nudge, got nil")
		}
		if rec.EstimatedSavings != 0 {
			t.Errorf("EstimatedSavings = %v, want 0 (governance nudge)", rec.EstimatedSavings)
		}
		if rec.Topic != topicLogsNoRetention {
			t.Errorf("Topic = %q, want %q", rec.Topic, topicLogsNoRetention)
		}
		if !strings.Contains(rec.Message, "retention_in_days") {
			t.Errorf("Message = %q, want it to name retention_in_days", rec.Message)
		}
	})

	t.Run("log group with a retention set is not flagged", func(t *testing.T) {
		r := model.Resource{Type: "cloudwatch_log_group", Name: "/aws/lambda/api", CloudWatchLogGroupRetentionDays: 90}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if rec := ruleCloudWatchLogsNoRetention(rm, catalog); rec != nil {
			t.Errorf("expected no nudge for a group with retention, got %+v", rec)
		}
	})

	t.Run("non log-group resource is not flagged", func(t *testing.T) {
		r := model.Resource{Type: "s3_bucket", Name: "data"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		if rec := ruleCloudWatchLogsNoRetention(rm, catalog); rec != nil {
			t.Errorf("expected no nudge for a non-log-group resource, got %+v", rec)
		}
	})

	t.Run("condensed as one grouped line", func(t *testing.T) {
		recs := []Recommendation{
			{Topic: topicLogsNoRetention, Message: "x"},
			{Topic: topicLogsNoRetention, Message: "y"},
			{Topic: topicLogsNoRetention, Message: "z"},
		}
		lines := condenseGovernance(recs)
		if len(lines) != 1 || !strings.Contains(lines[0], "3 CloudWatch log groups") {
			t.Errorf("condenseGovernance = %v, want one line naming 3 groups", lines)
		}
	})
}
