package parser

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// The fixtures under testdata/ecsmodref are real `terraform show -json`
// output (Terraform 1.15.6, AWS provider, first plan: no task definition
// ARN is known yet) next to the .tf they were planned from. The task
// definition reaches the service through a module: as an input variable
// (var.task_definition inside the service's module), as an output
// (module.td.arn), or both. api is 1024 cpu / 2048 MiB, worker 512 / 1024.

func loadECSModRefFixture(t *testing.T, name string) model.Infrastructure {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "ecsmodref", name, "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return infra
}

func TestECSTaskDefinitionThroughModule(t *testing.T) {
	cases := []struct {
		fixture string
		svcs    map[string]ecsSize // service address -> size it must get
		tds     []string           // priced through a service, not on their own
	}{
		{"direct", map[string]ecsSize{"aws_ecs_service.svc": sizeAPI}, []string{"aws_ecs_task_definition.api"}},
		{"var", map[string]ecsSize{"module.svc.aws_ecs_service.svc": sizeAPI}, []string{"aws_ecs_task_definition.api"}},
		{"output", map[string]ecsSize{"aws_ecs_service.svc": sizeAPI}, []string{"module.td.aws_ecs_task_definition.api"}},
		{"both", map[string]ecsSize{"module.svc.aws_ecs_service.svc": sizeAPI}, []string{"module.td.aws_ecs_task_definition.api"}},
		{"nested", map[string]ecsSize{"module.outer.module.inner.aws_ecs_service.svc": sizeAPI}, []string{"aws_ecs_task_definition.api"}},
		{"twocalls", map[string]ecsSize{
			"module.api.aws_ecs_service.svc":    sizeAPI,
			"module.worker.aws_ecs_service.svc": sizeWorker,
		}, []string{"aws_ecs_task_definition.api", "aws_ecs_task_definition.worker"}},
		// The module argument picks one of two by a variable, or each
		// module instance gets its own: which one runs isn't resolved
		// here, so the size isn't guessed; both are still priced only
		// through the service.
		{"conditional", map[string]ecsSize{"module.svc.aws_ecs_service.svc": unresolved}, []string{"aws_ecs_task_definition.api", "aws_ecs_task_definition.worker"}},
		{"foreachmod", map[string]ecsSize{
			`module.svc["api"].aws_ecs_service.svc`:    unresolved,
			`module.svc["worker"].aws_ecs_service.svc`: unresolved,
		}, []string{"aws_ecs_task_definition.api", "aws_ecs_task_definition.worker"}},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			infra := loadECSModRefFixture(t, c.fixture)
			for addr, want := range c.svcs {
				if got := ecsSizeAt(t, infra, addr); got != want {
					t.Errorf("%s size = %v, want %v", addr, got, want)
				}
			}
			for _, td := range c.tds {
				if got := ecsTypeAt(t, infra, td); got != "ecs_task_definition_referenced" {
					t.Errorf("%s type = %s, want ecs_task_definition_referenced (priced through its service)", td, got)
				}
			}
		})
	}
}

// Differential: the same service and task definition, wired directly or
// through a module variable/output, must price to the same total with the
// real catalog.
func TestECSTaskDefinitionThroughModuleSameTotal(t *testing.T) {
	catalog, err := cost.LoadPriceCatalogForRegion(filepath.Join("..", "..", "..", "data", "prices.json"), "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	calc := cost.NewCalculator(catalog)
	total := func(name string) float64 {
		b, err := calc.Estimate(loadECSModRefFixture(t, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return b.Monthly
	}
	want := total("direct")
	if want <= 0 {
		t.Fatalf("direct total = %v, want > 0", want)
	}
	for _, name := range []string{"var", "output", "both", "nested"} {
		if got := total(name); math.Abs(got-want) > 1e-9 {
			t.Errorf("%s total = %.6f, want %.6f (same as direct)", name, got, want)
		}
	}
}

// A data source reference reached from another module stays relative to
// that module: it is an unknown value from the service's, never a task
// definition of its own module or a managed one elsewhere.
func TestExpandModuleRefsCrossModuleDataIsUnknown(t *testing.T) {
	modules := map[string]configModuleEntry{
		"": {},
		"module.svc.": {parent: "", call: terraformConfigModuleCall{Expressions: map[string]terraformExpression{
			"task_definition": {References: []string{"data.aws_ecs_task_definition.x.arn", "data.aws_ecs_task_definition.x"}},
		}}},
	}
	got := expandModuleRefs([]string{"var.task_definition"}, "module.svc.", modules)
	for _, r := range got.refs {
		if r == "data.aws_ecs_task_definition.x" || r == "data.aws_ecs_task_definition.x.arn" {
			t.Errorf("cross-module data reference %q kept as if it were the service's module", r)
		}
		if tdPrefix := ecsModulePrefixBefore(r, "aws_ecs_task_definition"); tdPrefix != "" && !strings.HasPrefix(tdPrefix, "module.") {
			if _, _, ok := ecsTaskDefRefRel(r, "module.svc."); ok {
				t.Errorf("%q resolves to a task definition", r)
			}
		}
	}
	plan := readECSServicePlan(terraformConfigResource{
		Address:     "module.svc.aws_ecs_service.svc",
		Expressions: map[string]terraformExpression{"task_definition": {References: []string{"var.task_definition"}}},
	}, map[string]terraformConfigResource{}, nil, modules)
	if plan.rel != "" || plan.abs != "" || len(plan.candidates) != 0 {
		t.Errorf("plan = %+v, want no size and no candidates", plan)
	}
}

// A task definition from another module next to a data source in the
// service's own module: both the foreign one and the one the data source
// reads are priced through the service, and the size isn't picked.
func TestECSServicePlanForeignPlusDataSource(t *testing.T) {
	modules := map[string]configModuleEntry{
		"": {},
		"module.svc.": {parent: "", call: terraformConfigModuleCall{Expressions: map[string]terraformExpression{
			"task_definition": {References: []string{"aws_ecs_task_definition.api.arn", "aws_ecs_task_definition.api"}},
		}}},
	}
	configIndex := map[string]terraformConfigResource{
		"module.svc.data.aws_ecs_task_definition.cur": {
			Address:     "module.svc.data.aws_ecs_task_definition.cur",
			Expressions: map[string]terraformExpression{"task_definition": {References: []string{"module.svc.aws_ecs_task_definition.local.family", "module.svc.aws_ecs_task_definition.local"}}},
		},
	}
	plan := readECSServicePlan(terraformConfigResource{
		Address: "module.svc.aws_ecs_service.svc",
		Expressions: map[string]terraformExpression{"task_definition": {References: []string{
			"var.task_definition", "data.aws_ecs_task_definition.cur.revision", "data.aws_ecs_task_definition.cur",
		}}},
	}, configIndex, nil, modules)
	for _, want := range []string{"aws_ecs_task_definition.api", "module.svc.aws_ecs_task_definition.local"} {
		if _, ok := plan.candidates[want]; !ok {
			t.Errorf("candidates = %v, missing %s", plan.candidates, want)
		}
	}
	if plan.abs != "" || plan.rel != "" {
		t.Errorf("size target abs=%q rel=%q, want none (two different task definitions)", plan.abs, plan.rel)
	}
}
