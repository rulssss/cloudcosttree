package cost

import (
	"math"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// A Fargate service whose task size is unknown is priced at the smallest
// Fargate task (the flat resourceHourly fallback); that must be disclosed.
// A real size, the EC2 launch type and a scaled-to-zero service are not
// assumptions.
func TestECSAssumedTaskSizeIsDisclosed(t *testing.T) {
	c := realCatalog(t)
	unknown := model.Resource{Type: "ecs_service", Name: "api", Count: 4}
	if reason, ok := c.assumedSizeInfo(unknown); !ok || !strings.Contains(reason, "0.25 vCPU / 0.5 GB") || !strings.Contains(reason, "--ecs-vcpu") {
		t.Errorf("unknown size must be disclosed with the size and the What-If flags, got %q %v", reason, ok)
	}
	unreferencedTaskDef := model.Resource{Type: "ecs_task_definition", Name: "td"}
	if reason, ok := c.assumedSizeInfo(unreferencedTaskDef); !ok || strings.Contains(reason, "outside this configuration") {
		t.Errorf("a task definition priced at the fallback size must be disclosed with its own reason (it is in this configuration), got %q %v", reason, ok)
	}

	for name, r := range map[string]model.Resource{
		"real size":     {Type: "ecs_service", Name: "api", Count: 4, PodVCPU: 1, PodMemoryGB: 2},
		"EC2 launch":    {Type: "ecs_service", Name: "api", Count: 4, ECSEC2LaunchType: true},
		"scaled to 0":   {Type: "ecs_service", Name: "api", DesiredZero: true},
		"referenced td": {Type: "ecs_task_definition_referenced", Name: "td"},
	} {
		if reason, ok := c.assumedSizeInfo(r); ok {
			t.Errorf("%s: not an assumption, got %q", name, reason)
		}
	}

	// The fallback really is the smallest Fargate task's price, so the
	// disclosed size matches what was charged.
	fallback, err := c.HourlyRate(model.Resource{Type: "ecs_service", Name: "api", Count: 1})
	if err != nil {
		t.Fatal(err)
	}
	smallest, err := c.HourlyRate(model.Resource{Type: "ecs_service", Name: "api", Count: 1, PodVCPU: 0.25, PodMemoryGB: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(fallback-smallest) > 1e-9 {
		t.Errorf("fallback %.6f/h != 0.25 vCPU / 0.5 GB %.6f/h: the disclosed size would be wrong", fallback, smallest)
	}
}

// An EC2-only task definition (ECSEC2LaunchType set by the parser) costs
// nothing here and is not an assumption.
func TestECSTaskDefinitionEC2OnlyIsFreeAndNotAssumed(t *testing.T) {
	c := realCatalog(t)
	r := model.Resource{Type: "ecs_task_definition", Name: "batch", ECSEC2LaunchType: true}
	hourly, err := c.HourlyRate(r)
	if err != nil {
		t.Fatal(err)
	}
	if hourly != 0 {
		t.Errorf("EC2-only task definition = %v/h, want 0", hourly)
	}
	if reason, ok := c.assumedSizeInfo(r); ok {
		t.Errorf("EC2-only task definition flagged as assumed: %q", reason)
	}
}
