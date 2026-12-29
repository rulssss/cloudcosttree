package tree

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestLabelSaysTheHoursOfAStopSchedule(t *testing.T) {
	for _, tc := range []struct {
		r    model.Resource
		want string
	}{
		{model.Resource{Type: "rds", Name: "main", HoursPerMonth: 195.54, ScheduledHours: true}, "main [RDS instance, 196 h/month]"},
		{model.Resource{Type: "rds", Name: "rds", HoursPerMonth: 195.54, ScheduledHours: true}, "RDS instance [196 h/month]"},
		// The user's own figure, which the report shows as their input.
		{model.Resource{Type: "rds", Name: "main", HoursPerMonth: 195.54}, "main [RDS instance]"},
	} {
		if got := resourceLabel(tc.r); got != tc.want {
			t.Errorf("label = %q, want %q", got, tc.want)
		}
	}
}
