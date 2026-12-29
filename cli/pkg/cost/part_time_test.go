package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func monthlyOf(t *testing.T, p *PriceCatalog, r model.Resource) float64 {
	t.Helper()
	hourly, err := p.HourlyRate(r)
	if err != nil {
		t.Fatalf("%s: %v", r.Type, err)
	}
	return p.MonthlyFromHourly(r, hourly)
}

// A stopped database or instance still pays its storage; a task or an Auto
// Scaling group that went to zero pays nothing.
func TestPartTimeResourceKeepsPayingWhatAWSBillsWhileStopped(t *testing.T) {
	p := realCatalog(t)
	const half = HoursPerMonth / 2.0
	for name, tc := range map[string]struct {
		full, storageOnly model.Resource
	}{
		"rds": {
			model.Resource{Type: "rds", InstanceType: "db.t4g.micro", Engine: "postgres", SizeGB: 100},
			model.Resource{Type: "rds", InstanceType: "db.t4g.micro", Engine: "postgres"},
		},
		"public rds": {
			model.Resource{Type: "rds", InstanceType: "db.t4g.micro", Engine: "postgres", SizeGB: 100, PublicIPv4Count: 1},
			model.Resource{Type: "rds", InstanceType: "db.t4g.micro", Engine: "postgres"},
		},
	} {
		full, compute := monthlyOf(t, p, tc.full), monthlyOf(t, p, tc.storageOnly)
		if full <= compute || compute <= 0 {
			t.Fatalf("%s: full %v, compute %v", name, full, compute)
		}
		part := tc.full
		part.HoursPerMonth = half
		if got, want := monthlyOf(t, p, part), (full-compute)+compute/2; math.Abs(got-want) > 1e-6 {
			t.Errorf("%s at half the month: %v, want %v (all the storage, half the compute)", name, got, want)
		}
	}

	task := model.Resource{Type: "ecs_service", PodVCPU: 0.25, PodMemoryGB: 0.5, PublicIPv4Count: 1}
	part := task
	part.HoursPerMonth = half
	if got, want := monthlyOf(t, p, part), monthlyOf(t, p, task)/2; math.Abs(got-want) > 1e-6 {
		t.Errorf("Fargate task at half the month: %v, want %v", got, want)
	}
}

func TestPublicIPv4CountIsBilled(t *testing.T) {
	p := realCatalog(t)
	for _, r := range []model.Resource{
		{Type: "alb"},
		{Type: "ecs_service", PodVCPU: 0.25, PodMemoryGB: 0.5, Count: 3},
		{Type: "rds", InstanceType: "db.t4g.micro", Engine: "postgres", SizeGB: 20},
	} {
		units := float64(max(r.Count, 1))
		without := monthlyOf(t, p, r)
		r.PublicIPv4Count = 2
		// $0.005 an hour each, for every unit.
		if got, want := monthlyOf(t, p, r)-without, 2*units*0.005*HoursPerMonth; math.Abs(got-want) > 0.01 {
			t.Errorf("%s: two addresses add %v, want %v", r.Type, got, want)
		}
	}
}
