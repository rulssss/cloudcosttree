package parser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// The fixtures under testdata/ecsforeach are real `terraform show -json`
// output (Terraform 1.15.6, AWS provider, first plan: no task definition
// ARN is known yet) next to the main.tf they were planned from. api is
// 1024 cpu / 2048 MiB, worker 512 / 1024: different sizes, so a service
// instance gets its own only when the mapping is known.

type ecsSize struct{ vcpu, mem float64 }

var (
	sizeAPI    = ecsSize{1, 2}
	sizeWorker = ecsSize{0.5, 1}
	unresolved = ecsSize{0, 0}
)

func loadECSForEachFixture(t *testing.T, name string, withSource bool) model.Infrastructure {
	t.Helper()
	dir := filepath.Join("testdata", "ecsforeach", name)
	data, err := os.ReadFile(filepath.Join(dir, "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	src := ""
	if withSource {
		src = dir
	}
	infra, err := buildTerraformInfrastructureInDir(data, src)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return infra
}

func ecsSizeAt(t *testing.T, infra model.Infrastructure, address string) ecsSize {
	t.Helper()
	r, ok := findResourceByAddress(infra.Resources, address)
	if !ok {
		t.Fatalf("no resource %s", address)
	}
	return ecsSize{r.PodVCPU, r.PodMemoryGB}
}

func ecsTypeAt(t *testing.T, infra model.Infrastructure, address string) string {
	t.Helper()
	r, ok := findResourceByAddress(infra.Resources, address)
	if !ok {
		t.Fatalf("no resource %s", address)
	}
	return r.Type
}

func TestECSForEachEachValueFromSource(t *testing.T) {
	cases := []struct {
		fixture, prefix string
		api, worker     string // service instance addresses
		tds             []string
	}{
		{"literal", "", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`, []string{"aws_ecs_task_definition.api", "aws_ecs_task_definition.worker"}},
		{"literal-object", "", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`, []string{"aws_ecs_task_definition.api", "aws_ecs_task_definition.worker"}},
		{"identity", "", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`, []string{`aws_ecs_task_definition.app["api"]`, `aws_ecs_task_definition.app["worker"]`}},
		{"forexpr", "", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`, []string{`aws_ecs_task_definition.app["api"]`, `aws_ecs_task_definition.app["worker"]`}},
		{"local", "", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`, []string{"aws_ecs_task_definition.api", "aws_ecs_task_definition.worker"}},
		{"module", "module.svc.", `module.svc.aws_ecs_service.svc["api"]`, `module.svc.aws_ecs_service.svc["worker"]`, []string{"module.svc.aws_ecs_task_definition.api", "module.svc.aws_ecs_task_definition.worker"}},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			infra := loadECSForEachFixture(t, c.fixture, true)
			if got := ecsSizeAt(t, infra, c.api); got != sizeAPI {
				t.Errorf("%s size = %v, want %v", c.api, got, sizeAPI)
			}
			if got := ecsSizeAt(t, infra, c.worker); got != sizeWorker {
				t.Errorf("%s size = %v, want %v", c.worker, got, sizeWorker)
			}
			for _, td := range c.tds {
				if got := ecsTypeAt(t, infra, td); got != "ecs_task_definition_referenced" {
					t.Errorf("%s type = %s, want ecs_task_definition_referenced (priced through its service)", td, got)
				}
			}
		})
	}
}

// Forms the source doesn't map exactly keep the disclosed smallest size
// (sizes differ, so "one of the new ones" can't pick), but every task
// definition the for_each references is still priced through the service.
func TestECSForEachUnmappedFormsStayUnresolved(t *testing.T) {
	cases := []struct {
		fixture  string
		services []string
		tds      []string
	}{
		{"merge", []string{`aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`}, []string{"aws_ecs_task_definition.api", "aws_ecs_task_definition.worker"}},
		{"renamed-keys", []string{`aws_ecs_service.svc["svc-api"]`, `aws_ecs_service.svc["svc-worker"]`}, []string{`aws_ecs_task_definition.app["api"]`, `aws_ecs_task_definition.app["worker"]`}},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			infra := loadECSForEachFixture(t, c.fixture, true)
			for _, s := range c.services {
				if got := ecsSizeAt(t, infra, s); got != unresolved {
					t.Errorf("%s size = %v, want unresolved (not guessed)", s, got)
				}
			}
			for _, td := range c.tds {
				if got := ecsTypeAt(t, infra, td); got != "ecs_task_definition_referenced" {
					t.Errorf("%s type = %s, want ecs_task_definition_referenced", td, got)
				}
			}
		})
	}
}

// A plan JSON on its own (no .tf at hand): the mapping is unknown, so a
// first plan with two different sizes stays unresolved; the task
// definitions are still not priced twice when the for_each names them.
// A local hides them from the plan, so there they stay priced on their own,
// as before.
func TestECSForEachPlanOnlyFirstPlan(t *testing.T) {
	infra := loadECSForEachFixture(t, "literal", false)
	for _, s := range []string{`aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`} {
		if got := ecsSizeAt(t, infra, s); got != unresolved {
			t.Errorf("%s size = %v, want unresolved", s, got)
		}
	}
	if got := ecsTypeAt(t, infra, "aws_ecs_task_definition.api"); got != "ecs_task_definition_referenced" {
		t.Errorf("api type = %s, want ecs_task_definition_referenced", got)
	}
	local := loadECSForEachFixture(t, "local", false)
	if got := ecsTypeAt(t, local, "aws_ecs_task_definition.api"); got != "ecs_task_definition" {
		t.Errorf("local, plan only: api type = %s, want ecs_task_definition (the plan can't see what the local holds)", got)
	}
}

// When every task definition being created has the same size, an instance
// whose value is unknown runs one of them: that size, even without source.
func TestECSForEachPlanOnlyNewTaskDefinitionsShareOneSize(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "ecsforeach", "literal", "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	var show map[string]any
	if err := json.Unmarshal(data, &show); err != nil {
		t.Fatal(err)
	}
	// Make worker the same size as api in planned_values.
	for _, r := range show["planned_values"].(map[string]any)["root_module"].(map[string]any)["resources"].([]any) {
		rm := r.(map[string]any)
		if rm["address"] == "aws_ecs_task_definition.worker" {
			v := rm["values"].(map[string]any)
			v["cpu"], v["memory"] = "1024", "2048"
		}
	}
	edited, _ := json.Marshal(show)
	infra, err := buildTerraformInfrastructureInDir(edited, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`} {
		if got := ecsSizeAt(t, infra, s); got != sizeAPI {
			t.Errorf("%s size = %v, want %v", s, got, sizeAPI)
		}
	}
}

// The real re-plan measured on 2026-12-21: svc["a"] keeps small (its ARN
// is known), svc["b"] is new with an unknown task_definition, and big is
// the only task definition being created: b runs big. Neither is priced
// on its own.
func TestECSForEachReplanNewServiceRunsNewTaskDefinition(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "planjson", "terraform-1.15.6-ecs-foreach-add.json"))
	if err != nil {
		t.Fatal(err)
	}
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := ecsSizeAt(t, infra, `aws_ecs_service.svc["a"]`); got != (ecsSize{0.25, 0.5}) {
		t.Errorf(`svc["a"] = %v, want small (0.25/0.5)`, got)
	}
	if got := ecsSizeAt(t, infra, `aws_ecs_service.svc["b"]`); got != (ecsSize{4, 8}) {
		t.Errorf(`svc["b"] = %v, want big (4/8)`, got)
	}
	for _, td := range []string{"aws_ecs_task_definition.small", "aws_ecs_task_definition.big"} {
		if got := ecsTypeAt(t, infra, td); got != "ecs_task_definition_referenced" {
			t.Errorf("%s type = %s, want ecs_task_definition_referenced", td, got)
		}
	}
}

// A local defined twice is a Terraform error: never pick one of them.
func TestECSForEachDuplicateLocalMapsNothing(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"a.tf": "locals {\n  tds = { api = aws_ecs_task_definition.api.arn }\n}\n",
		"b.tf": "locals {\n  tds = { api = aws_ecs_task_definition.worker.arn }\n}\nresource \"aws_ecs_service\" \"svc\" {\n  for_each = local.tds\n  task_definition = each.value\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := readModuleHCL(dir).serviceMapping("svc"); ok {
		t.Error("a duplicated local mapped a service")
	}
}

// An override file merges into the block: Terraform's result isn't read
// here, so the service maps nothing.
func TestECSForEachOverrideFileMapsNothing(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"main.tf":     "resource \"aws_ecs_service\" \"svc\" {\n  for_each = { api = aws_ecs_task_definition.api.arn }\n  task_definition = each.value\n}\n",
		"override.tf": "resource \"aws_ecs_service\" \"svc\" {\n  for_each = { api = aws_ecs_task_definition.worker.arn }\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := readModuleHCL(dir).serviceMapping("svc"); ok {
		t.Error("a service with an override file was mapped")
	}
}
