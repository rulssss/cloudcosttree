package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// findResourceByAddress walks the resource tree (children included) for the
// node with exactly this Terraform address.
func findResourceByAddress(rs []model.Resource, address string) (model.Resource, bool) {
	for _, r := range rs {
		if r.Address == address {
			return r, true
		}
		if found, ok := findResourceByAddress(r.Children, address); ok {
			return found, true
		}
	}
	return model.Resource{}, false
}

// A fresh plan: the service's task_definition is aws_ecs_task_definition.api.arn,
// which is "known after apply", so planned_values carries no task_definition
// value at all. The service must still get the task definition's real size
// through the plan's reference graph, not the 0.25 vCPU / 0.5 GB minimum.
func TestECSServiceTakesReferencedTaskDefinitionSizeOnFreshPlan(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "name": "api",
				"values": {"family": "api", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"],
					"runtime_platform": [{"cpu_architecture": "ARM64", "operating_system_family": "LINUX"}]}},
			{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "name": "api",
				"values": {"name": "api", "desired_count": 4, "launch_type": "FARGATE"}},
			{"address": "aws_ecs_service.worker", "type": "aws_ecs_service", "name": "worker",
				"values": {"name": "worker", "desired_count": 2, "launch_type": "EC2"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "expressions": {
				"family": {"constant_value": "api"}}},
			{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api.arn", "aws_ecs_task_definition.api"]}}},
			{"address": "aws_ecs_service.worker", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api.arn", "aws_ecs_task_definition.api"]}}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	svc, ok := findResourceByAddress(infra.Resources, "aws_ecs_service.api")
	if !ok {
		t.Fatal("aws_ecs_service.api not found")
	}
	if svc.PodVCPU != 1 || svc.PodMemoryGB != 2 || svc.Count != 4 {
		t.Errorf("service = %v vCPU / %v GB x %d, want 1 vCPU / 2 GB x 4 (from the referenced task definition)", svc.PodVCPU, svc.PodMemoryGB, svc.Count)
	}
	if svc.ECSCPUArchitecture != "ARM64" || svc.ECSOperatingSystemFamily != "LINUX" {
		t.Errorf("service runtime platform = %q/%q, want ARM64/LINUX", svc.ECSCPUArchitecture, svc.ECSOperatingSystemFamily)
	}
	worker, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.worker")
	if worker.PodVCPU != 0 || worker.PodMemoryGB != 0 || !worker.ECSEC2LaunchType {
		t.Errorf("EC2 launch type service = %v vCPU / %v GB (EC2 launch %v), want 0/0 and EC2 launch type", worker.PodVCPU, worker.PodMemoryGB, worker.ECSEC2LaunchType)
	}
	td, _ := findResourceByAddress(infra.Resources, "aws_ecs_task_definition.api")
	if td.Type != "ecs_task_definition_referenced" {
		t.Errorf("task definition Type = %q, want ecs_task_definition_referenced (priced through its service, not twice)", td.Type)
	}
}

// The same pattern declared inside a child module: planned_values carries
// fully qualified addresses, the configuration module-relative ones.
func TestECSServiceTakesReferencedTaskDefinitionSizeInModule(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"child_modules": [{"address": "module.ecs", "resources": [
			{"address": "module.ecs.aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "name": "api",
				"values": {"family": "api", "cpu": "2048", "memory": "4096", "requires_compatibilities": ["FARGATE"]}},
			{"address": "module.ecs.aws_ecs_service.api", "type": "aws_ecs_service", "name": "api",
				"values": {"name": "api", "desired_count": 3, "launch_type": "FARGATE"}}
		]}]}},
		"configuration": {"root_module": {"module_calls": {"ecs": {"module": {"resources": [
			{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api.arn", "aws_ecs_task_definition.api"]}}}
		]}}}}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	svc, ok := findResourceByAddress(infra.Resources, "module.ecs.aws_ecs_service.api")
	if !ok {
		t.Fatal("module.ecs.aws_ecs_service.api not found")
	}
	if svc.PodVCPU != 2 || svc.PodMemoryGB != 4 || svc.Count != 3 {
		t.Errorf("service = %v vCPU / %v GB x %d, want 2 vCPU / 4 GB x 3", svc.PodVCPU, svc.PodMemoryGB, svc.Count)
	}
}

// task_definition = data.aws_ecs_task_definition.x.arn: a task definition
// created elsewhere. With credentials Terraform reads the data source during
// the plan and records it in prior_state (never planned_values; confirmed
// against a real plan's JSON). Recent AWS providers expose cpu/memory there
// with the resource's own shapes (provider 6.75.0 schema). Root and module.
func TestECSServiceTakesSizeFromTaskDefinitionDataSource(t *testing.T) {
	data := []byte(`{
		"prior_state": {"values": {"root_module": {
			"resources": [
				{"address": "data.aws_ecs_task_definition.shared", "mode": "data", "type": "aws_ecs_task_definition", "name": "shared",
					"values": {"task_definition": "shared", "cpu": "512", "memory": "1024", "requires_compatibilities": ["FARGATE"],
						"runtime_platform": [{"cpu_architecture": "X86_64", "operating_system_family": "LINUX"}]}}
			],
			"child_modules": [{"address": "module.web", "resources": [
				{"address": "module.web.data.aws_ecs_task_definition.shared", "mode": "data", "type": "aws_ecs_task_definition", "name": "shared",
					"values": {"task_definition": "web", "cpu": "2048", "memory": "4096", "requires_compatibilities": ["FARGATE"]}}
			]}]
		}}},
		"planned_values": {"root_module": {
			"resources": [
				{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "name": "api",
					"values": {"name": "api", "desired_count": 2, "launch_type": "FARGATE",
						"task_definition": "arn:aws:ecs:us-east-1:123456789012:task-definition/shared:7"}},
				{"address": "aws_ecs_service.old_provider", "type": "aws_ecs_service", "name": "old_provider",
					"values": {"name": "old_provider", "desired_count": 1, "launch_type": "FARGATE"}}
			],
			"child_modules": [{"address": "module.web", "resources": [
				{"address": "module.web.aws_ecs_service.web", "type": "aws_ecs_service", "name": "web",
					"values": {"name": "web", "desired_count": 3, "launch_type": "FARGATE"}}
			]}]
		}},
		"configuration": {"root_module": {
			"resources": [
				{"address": "data.aws_ecs_task_definition.shared", "mode": "data", "type": "aws_ecs_task_definition", "expressions": {}},
				{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "expressions": {
					"task_definition": {"references": ["data.aws_ecs_task_definition.shared.arn", "data.aws_ecs_task_definition.shared"]}}},
				{"address": "aws_ecs_service.old_provider", "type": "aws_ecs_service", "expressions": {
					"task_definition": {"references": ["data.aws_ecs_task_definition.legacy.arn", "data.aws_ecs_task_definition.legacy"]}}}
			],
			"module_calls": {"web": {"module": {"resources": [
				{"address": "data.aws_ecs_task_definition.shared", "mode": "data", "type": "aws_ecs_task_definition", "expressions": {}},
				{"address": "aws_ecs_service.web", "type": "aws_ecs_service", "expressions": {
					"task_definition": {"references": ["data.aws_ecs_task_definition.shared.arn", "data.aws_ecs_task_definition.shared"]}}}
			]}}}
		}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	api, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.api")
	if api.PodVCPU != 0.5 || api.PodMemoryGB != 1 || api.ECSCPUArchitecture != "X86_64" {
		t.Errorf("api = %v vCPU / %v GB (%q), want 0.5 / 1 X86_64 from the root data source", api.PodVCPU, api.PodMemoryGB, api.ECSCPUArchitecture)
	}
	web, _ := findResourceByAddress(infra.Resources, "module.web.aws_ecs_service.web")
	if web.PodVCPU != 2 || web.PodMemoryGB != 4 {
		t.Errorf("module.web service = %v vCPU / %v GB, want 2 / 4 from the module's own data source", web.PodVCPU, web.PodMemoryGB)
	}
	old, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.old_provider")
	if old.PodVCPU != 0 || old.PodMemoryGB != 0 {
		t.Errorf("old_provider (data source not in prior_state) = %v / %v, want 0/0 (unknown)", old.PodVCPU, old.PodMemoryGB)
	}
}

// A task definition with count whose instances declare different sizes. A
// literal index (api[1]) names one instance exactly, so it resolves; a
// variable index (api[var.slot]) only references the bare block, and which
// instance runs is a runtime value, so nothing is resolved.
func TestECSServiceCountedTaskDefinitionLiteralVsVariableIndex(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.api[0]", "type": "aws_ecs_task_definition", "name": "api", "index": 0,
				"values": {"family": "api-a", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_task_definition.api[1]", "type": "aws_ecs_task_definition", "name": "api", "index": 1,
				"values": {"family": "api-b", "cpu": "4096", "memory": "8192", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.fixed", "type": "aws_ecs_service", "name": "fixed",
				"values": {"name": "fixed", "desired_count": 1, "launch_type": "FARGATE"}},
			{"address": "aws_ecs_service.dynamic", "type": "aws_ecs_service", "name": "dynamic",
				"values": {"name": "dynamic", "desired_count": 1, "launch_type": "FARGATE"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.fixed", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api[1].arn", "aws_ecs_task_definition.api[1]", "aws_ecs_task_definition.api"]}}},
			{"address": "aws_ecs_service.dynamic", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api", "var.slot"]}}}
		]}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	fixed, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.fixed")
	if fixed.PodVCPU != 4 || fixed.PodMemoryGB != 8 {
		t.Errorf("fixed (api[1]) = %v vCPU / %v GB, want 4/8 from instance [1]", fixed.PodVCPU, fixed.PodMemoryGB)
	}
	dynamic, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.dynamic")
	if dynamic.PodVCPU != 0 || dynamic.PodMemoryGB != 0 {
		t.Errorf("dynamic (api[var.slot]) = %v vCPU / %v GB, want 0/0: the instances differ in size", dynamic.PodVCPU, dynamic.PodMemoryGB)
	}
}

// A module called with for_each plans one service and one task definition
// per instance, each with its own size. Every service must resolve against
// the task definition in its own instance, and every task definition must
// be marked free (priced through its service, not twice).
func TestECSServiceResolvesPerModuleInstance(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"child_modules": [
			{"address": "module.svc[\"small\"]", "resources": [
				{"address": "module.svc[\"small\"].aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "name": "api",
					"values": {"family": "small", "cpu": "512", "memory": "1024", "requires_compatibilities": ["FARGATE"]}},
				{"address": "module.svc[\"small\"].aws_ecs_service.api", "type": "aws_ecs_service", "name": "api",
					"values": {"name": "small", "desired_count": 2, "launch_type": "FARGATE"}}
			]},
			{"address": "module.svc[\"big\"]", "resources": [
				{"address": "module.svc[\"big\"].aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "name": "api",
					"values": {"family": "big", "cpu": "4096", "memory": "8192", "requires_compatibilities": ["FARGATE"]}},
				{"address": "module.svc[\"big\"].aws_ecs_service.api", "type": "aws_ecs_service", "name": "api",
					"values": {"name": "big", "desired_count": 3, "launch_type": "FARGATE"}}
			]}
		]}},
		"configuration": {"root_module": {"module_calls": {"svc": {"module": {"resources": [
			{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api.arn", "aws_ecs_task_definition.api"]}}}
		]}}}}}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	for addr, want := range map[string][2]float64{
		`module.svc["small"].aws_ecs_service.api`: {0.5, 1},
		`module.svc["big"].aws_ecs_service.api`:   {4, 8},
	} {
		svc, ok := findResourceByAddress(infra.Resources, addr)
		if !ok {
			t.Fatalf("%s not found", addr)
		}
		if svc.PodVCPU != want[0] || svc.PodMemoryGB != want[1] {
			t.Errorf("%s = %v vCPU / %v GB, want %v / %v from its own module instance", addr, svc.PodVCPU, svc.PodMemoryGB, want[0], want[1])
		}
	}
	for _, addr := range []string{`module.svc["small"].aws_ecs_task_definition.api`, `module.svc["big"].aws_ecs_task_definition.api`} {
		td, _ := findResourceByAddress(infra.Resources, addr)
		if td.Type != "ecs_task_definition_referenced" {
			t.Errorf("%s Type = %q, want ecs_task_definition_referenced", addr, td.Type)
		}
	}
}

// A task definition declared only for EC2/EXTERNAL can't run on Fargate:
// no Fargate charge of its own (its cost is the instances').
func TestECSTaskDefinitionEC2OnlyHasNoFargateCharge(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.batch", "type": "aws_ecs_task_definition", "name": "batch",
				"values": {"family": "batch", "cpu": "2048", "memory": "4096", "requires_compatibilities": ["EC2"]}},
			{"address": "aws_ecs_task_definition.mixed", "type": "aws_ecs_task_definition", "name": "mixed",
				"values": {"family": "mixed", "cpu": "2048", "memory": "4096", "requires_compatibilities": ["EC2", "FARGATE"]}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	batch, _ := findResourceByAddress(infra.Resources, "aws_ecs_task_definition.batch")
	if !batch.ECSEC2LaunchType {
		t.Error(`requires_compatibilities ["EC2"] must be EC2-only (no Fargate charge)`)
	}
	mixed, _ := findResourceByAddress(infra.Resources, "aws_ecs_task_definition.mixed")
	if mixed.ECSEC2LaunchType {
		t.Error(`["EC2","FARGATE"] can run on Fargate: not EC2-only`)
	}
}

func TestStripAllIndexes(t *testing.T) {
	for in, want := range map[string]string{
		`aws_ecs_service.api`:                              `aws_ecs_service.api`,
		`aws_ecs_service.api[0]`:                           `aws_ecs_service.api`,
		`module.svc["a"].aws_ecs_service.api[0]`:           `module.svc.aws_ecs_service.api`,
		`module.a[1].module.b["x.y"].aws_ecs_service.api`:  `module.a.module.b.aws_ecs_service.api`,
		`module.svc["we]ird \"key\""].aws_ecs_service.api`: `module.svc.aws_ecs_service.api`,
	} {
		if got := stripAllIndexes(in); got != want {
			t.Errorf("stripAllIndexes(%s) = %s, want %s", in, got, want)
		}
	}
}

// A service with no launch_type (an EC2 capacity provider, say) running a
// task definition declared only for EC2 is on EC2 capacity: no Fargate
// charge, not the Fargate minimum.
func TestECSServiceRunningEC2OnlyTaskDefinitionIsNotFargate(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.batch", "mode": "managed", "type": "aws_ecs_task_definition", "name": "batch",
				"values": {"family": "batch", "cpu": "2048", "memory": "4096", "requires_compatibilities": ["EC2"]}},
			{"address": "aws_ecs_service.batch", "mode": "managed", "type": "aws_ecs_service", "name": "batch",
				"values": {"name": "batch", "desired_count": 2}},
			{"address": "aws_ecs_service.known", "mode": "managed", "type": "aws_ecs_service", "name": "known",
				"values": {"name": "known", "desired_count": 1, "task_definition": "batch"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.batch", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.batch", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.batch.arn", "aws_ecs_task_definition.batch"]}}},
			{"address": "aws_ecs_service.known", "type": "aws_ecs_service", "expressions": {}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	for _, addr := range []string{"aws_ecs_service.batch", "aws_ecs_service.known"} {
		svc, _ := findResourceByAddress(infra.Resources, addr)
		if !svc.ECSEC2LaunchType || svc.PodVCPU != 0 {
			t.Errorf("%s: ECSEC2LaunchType=%v PodVCPU=%v, want EC2 (no Fargate charge)", addr, svc.ECSEC2LaunchType, svc.PodVCPU)
		}
	}
}

// A module named "data" is not a data source: its managed task definition
// (module.data.aws_ecs_task_definition.api) must still resolve the service.
func TestECSServiceInModuleNamedData(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"child_modules": [{"address": "module.data", "resources": [
			{"address": "module.data.aws_ecs_task_definition.api", "mode": "managed", "type": "aws_ecs_task_definition", "name": "api",
				"values": {"family": "api", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}},
			{"address": "module.data.aws_ecs_service.api", "mode": "managed", "type": "aws_ecs_service", "name": "api",
				"values": {"name": "api", "desired_count": 1, "launch_type": "FARGATE"}}
		]}]}},
		"configuration": {"root_module": {"module_calls": {"data": {"module": {"resources": [
			{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api.arn", "aws_ecs_task_definition.api"]}}}
		]}}}}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	svc, _ := findResourceByAddress(infra.Resources, "module.data.aws_ecs_service.api")
	if svc.PodVCPU != 1 || svc.PodMemoryGB != 2 {
		t.Errorf("service = %v vCPU / %v GB, want 1/2", svc.PodVCPU, svc.PodMemoryGB)
	}
}

// task_definition = aws_ecs_task_definition.api[count.index].arn: the
// plan's references can't tell it from api[count.index + 1], so instances
// of different sizes stay unresolved (never guess), while instances that
// all share one size resolve.
func TestECSServiceOwnIndexResolvesOnlyUniformSizes(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.api[0]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "api", "index": 0,
				"values": {"family": "a", "cpu": "512", "memory": "1024", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_task_definition.api[1]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "api", "index": 1,
				"values": {"family": "b", "cpu": "4096", "memory": "8192", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.api[0]", "mode": "managed", "type": "aws_ecs_service", "name": "api", "index": 0,
				"values": {"name": "a", "desired_count": 1, "launch_type": "FARGATE"}},
			{"address": "aws_ecs_task_definition.web[\"x.v2\"]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "web", "index": "x.v2",
				"values": {"family": "x", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_task_definition.web[\"y\"]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "web", "index": "y",
				"values": {"family": "y", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.web[\"y\"]", "mode": "managed", "type": "aws_ecs_service", "name": "web", "index": "y",
				"values": {"name": "y", "desired_count": 1, "launch_type": "FARGATE"}},
			{"address": "aws_ecs_service.dotted", "mode": "managed", "type": "aws_ecs_service", "name": "dotted",
				"values": {"name": "dotted", "desired_count": 1, "launch_type": "FARGATE"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api", "count.index"]}}},
			{"address": "aws_ecs_task_definition.web", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.web", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.web", "each.key"]}}},
			{"address": "aws_ecs_service.dotted", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.web[\"x.v2\"].arn", "aws_ecs_task_definition.web[\"x.v2\"]", "aws_ecs_task_definition.web"]}}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	api, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.api[0]")
	if api.PodVCPU != 0 {
		t.Errorf("api[count.index] over different sizes resolved to %v vCPU, want unresolved", api.PodVCPU)
	}
	web, _ := findResourceByAddress(infra.Resources, `aws_ecs_service.web["y"]`)
	if web.PodVCPU != 1 || web.PodMemoryGB != 2 {
		t.Errorf("web[each.key] over one shared size = %v/%v, want 1/2", web.PodVCPU, web.PodMemoryGB)
	}
	dotted, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.dotted")
	if dotted.PodVCPU != 1 || dotted.PodMemoryGB != 2 {
		t.Errorf(`web["x.v2"] (dot in the key) = %v/%v, want 1/2`, dotted.PodVCPU, dotted.PodMemoryGB)
	}
	td, _ := findResourceByAddress(infra.Resources, `aws_ecs_task_definition.web["x.v2"]`)
	if td.Type != "ecs_task_definition_referenced" {
		t.Errorf(`web["x.v2"] Type = %q, want referenced`, td.Type)
	}
}

// Two literal instances in one expression (var.big ? api[1].arn : api[0].arn)
// stay unresolved; Terraform's docs pattern family:max(revision,
// data.revision) resolves to the managed task definition.
func TestECSServiceTwoLiteralIndexesAndDocsRevisionPattern(t *testing.T) {
	data := []byte(`{
		"prior_state": {"values": {"root_module": {"resources": [
			{"address": "data.aws_ecs_task_definition.api", "mode": "data", "type": "aws_ecs_task_definition", "name": "api",
				"values": {"task_definition": "api"}}
		]}}},
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.api", "mode": "managed", "type": "aws_ecs_task_definition", "name": "api",
				"values": {"family": "api", "cpu": "2048", "memory": "4096", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.docs", "mode": "managed", "type": "aws_ecs_service", "name": "docs",
				"values": {"name": "docs", "desired_count": 1, "launch_type": "FARGATE"}},
			{"address": "aws_ecs_task_definition.pick[0]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "pick", "index": 0,
				"values": {"family": "p0", "cpu": "256", "memory": "512", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_task_definition.pick[1]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "pick", "index": 1,
				"values": {"family": "p1", "cpu": "4096", "memory": "8192", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.pick", "mode": "managed", "type": "aws_ecs_service", "name": "pick",
				"values": {"name": "pick", "desired_count": 1, "launch_type": "FARGATE"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "data.aws_ecs_task_definition.api", "mode": "data", "type": "aws_ecs_task_definition", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api.family", "aws_ecs_task_definition.api"]}}},
			{"address": "aws_ecs_service.docs", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api.family", "aws_ecs_task_definition.api", "aws_ecs_task_definition.api.revision", "data.aws_ecs_task_definition.api.revision", "data.aws_ecs_task_definition.api"]}}},
			{"address": "aws_ecs_task_definition.pick", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.pick", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["var.big", "aws_ecs_task_definition.pick[0].arn", "aws_ecs_task_definition.pick[0]", "aws_ecs_task_definition.pick", "aws_ecs_task_definition.pick[1].arn", "aws_ecs_task_definition.pick[1]"]}}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	docs, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.docs")
	if docs.PodVCPU != 2 || docs.PodMemoryGB != 4 {
		t.Errorf("family:max(revision, data.revision) = %v/%v, want 2/4 from the managed task definition", docs.PodVCPU, docs.PodMemoryGB)
	}
	pick, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.pick")
	if pick.PodVCPU != 0 {
		t.Errorf("pick[0] vs pick[1] resolved to %v vCPU, want unresolved", pick.PodVCPU)
	}
}

// Third review: expressions the resolver must not over-read.
func TestECSServiceTaskDefinitionAmbiguousExpressions(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.big", "mode": "managed", "type": "aws_ecs_task_definition", "name": "big",
				"values": {"family": "big", "cpu": "4096", "memory": "8192", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_task_definition.small", "mode": "managed", "type": "aws_ecs_task_definition", "name": "small",
				"values": {"family": "small", "cpu": "256", "memory": "512", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.cond", "mode": "managed", "type": "aws_ecs_service", "name": "cond",
				"values": {"name": "cond", "desired_count": 1, "launch_type": "FARGATE"}},
			{"address": "aws_ecs_task_definition.api[\"web\"]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "api", "index": "web",
				"values": {"family": "web", "cpu": "256", "memory": "512", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_task_definition.api[\"large\"]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "api", "index": "large",
				"values": {"family": "large", "cpu": "8192", "memory": "16384", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.mapped[\"web\"]", "mode": "managed", "type": "aws_ecs_service", "name": "mapped", "index": "web",
				"values": {"name": "web", "desired_count": 1, "launch_type": "FARGATE"}},
			{"address": "aws_ecs_task_definition.one", "mode": "managed", "type": "aws_ecs_task_definition", "name": "one",
				"values": {"family": "one", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.rev[0]", "mode": "managed", "type": "aws_ecs_service", "name": "rev", "index": 0,
				"values": {"name": "rev0", "desired_count": 1, "launch_type": "FARGATE"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.big", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_task_definition.small", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.cond", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["var.large", "aws_ecs_task_definition.big.arn", "aws_ecs_task_definition.big", "aws_ecs_task_definition.small.arn", "aws_ecs_task_definition.small"]}}},
			{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.mapped", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.api", "local.td_for", "each.key"]}}},
			{"address": "aws_ecs_task_definition.one", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.rev", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.one.family", "aws_ecs_task_definition.one", "count.index"]}}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	cond, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.cond")
	if cond.PodVCPU != 0 {
		t.Errorf("conditional between two task definitions resolved to %v vCPU, want unresolved", cond.PodVCPU)
	}
	for _, addr := range []string{"aws_ecs_task_definition.big", "aws_ecs_task_definition.small"} {
		td, _ := findResourceByAddress(infra.Resources, addr)
		if td.Type != "ecs_task_definition_referenced" {
			t.Errorf("%s Type = %q, want referenced (priced through the service)", addr, td.Type)
		}
	}
	mapped, _ := findResourceByAddress(infra.Resources, `aws_ecs_service.mapped["web"]`)
	if mapped.PodVCPU != 0 {
		t.Errorf(`api[local.td_for[each.key]] paired by own key: %v vCPU, want unresolved`, mapped.PodVCPU)
	}
	rev, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.rev[0]")
	if rev.PodVCPU != 1 || rev.PodMemoryGB != 2 {
		t.Errorf("count.index outside the index, uncounted task definition: %v/%v, want 1/2", rev.PodVCPU, rev.PodMemoryGB)
	}
}

func TestECSCompatExcludesFargate(t *testing.T) {
	for _, c := range []struct {
		compat []string
		want   bool
	}{
		{nil, false},
		{[]string{"EC2"}, true},
		{[]string{"EXTERNAL"}, true},
		{[]string{"EC2", "EXTERNAL"}, true},
		{[]string{"FARGATE"}, false},
		{[]string{"EC2", "FARGATE"}, false},
		{[]string{"MANAGED_INSTANCES"}, false},
		{[]string{"EC2", "MANAGED_INSTANCES"}, false},
	} {
		if got := ecsCompatExcludesFargate(c.compat); got != c.want {
			t.Errorf("ecsCompatExcludesFargate(%v) = %v, want %v", c.compat, got, c.want)
		}
	}
}

// Fifth review.
func TestECSServiceFifthReviewCases(t *testing.T) {
	data := []byte(`{
		"prior_state": {"values": {"root_module": {"resources": [
			{"address": "data.aws_ecs_task_definition.lit", "mode": "data", "type": "aws_ecs_task_definition", "name": "lit",
				"values": {"task_definition": "lit", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}},
			{"address": "data.aws_ecs_task_definition.other", "mode": "data", "type": "aws_ecs_task_definition", "name": "other",
				"values": {"task_definition": "p1"}}
		]}}},
		"planned_values": {"root_module": {
			"resources": [
				{"address": "aws_ecs_task_definition.lit", "mode": "managed", "type": "aws_ecs_task_definition", "name": "lit",
					"values": {"family": "lit", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}},
				{"address": "aws_ecs_service.viadata", "mode": "managed", "type": "aws_ecs_service", "name": "viadata",
					"values": {"name": "viadata", "desired_count": 3, "launch_type": "FARGATE"}},
				{"address": "aws_ecs_task_definition.p[0]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "p", "index": 0,
					"values": {"family": "p0", "cpu": "256", "memory": "512", "requires_compatibilities": ["FARGATE"]}},
				{"address": "aws_ecs_task_definition.p[1]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "p", "index": 1,
					"values": {"family": "p1", "cpu": "4096", "memory": "8192", "requires_compatibilities": ["FARGATE"]}},
				{"address": "aws_ecs_service.pin[0]", "mode": "managed", "type": "aws_ecs_service", "name": "pin", "index": 0,
					"values": {"name": "pin0", "desired_count": 1, "launch_type": "FARGATE"}},
				{"address": "aws_ecs_service.wrongds", "mode": "managed", "type": "aws_ecs_service", "name": "wrongds",
					"values": {"name": "wrongds", "desired_count": 1, "launch_type": "FARGATE"}}
			],
			"child_modules": [{"address": "module.svc[\"b\"]", "resources": [
				{"address": "module.svc[\"b\"].aws_ecs_task_definition.api", "mode": "managed", "type": "aws_ecs_task_definition", "name": "api",
					"values": {"family": "b", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}}
			]}]
		}},
		"configuration": {"root_module": {
			"resources": [
				{"address": "aws_ecs_task_definition.lit", "type": "aws_ecs_task_definition", "expressions": {}},
				{"address": "data.aws_ecs_task_definition.lit", "mode": "data", "type": "aws_ecs_task_definition", "expressions": {
					"task_definition": {"constant_value": "lit"}}},
				{"address": "aws_ecs_service.viadata", "type": "aws_ecs_service", "expressions": {
					"task_definition": {"references": ["data.aws_ecs_task_definition.lit.arn", "data.aws_ecs_task_definition.lit"]}}},
				{"address": "aws_ecs_task_definition.p", "type": "aws_ecs_task_definition", "expressions": {}},
				{"address": "aws_ecs_service.pin", "type": "aws_ecs_service", "expressions": {
					"task_definition": {"references": ["var.pin", "aws_ecs_task_definition.p[0].arn", "aws_ecs_task_definition.p[0]", "aws_ecs_task_definition.p", "count.index"]}}},
				{"address": "data.aws_ecs_task_definition.other", "mode": "data", "type": "aws_ecs_task_definition", "expressions": {
					"task_definition": {"references": ["aws_ecs_task_definition.p[1].family", "aws_ecs_task_definition.p[1]", "aws_ecs_task_definition.p"]}}},
				{"address": "aws_ecs_service.wrongds", "type": "aws_ecs_service", "expressions": {
					"task_definition": {"references": ["aws_ecs_task_definition.p[0].family", "aws_ecs_task_definition.p[0]", "aws_ecs_task_definition.p", "data.aws_ecs_task_definition.other.revision", "data.aws_ecs_task_definition.other"]}}}
			],
			"module_calls": {"svc": {"module": {"resources": [
				{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "expressions": {}},
				{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "expressions": {
					"task_definition": {"references": ["aws_ecs_task_definition.api.arn", "aws_ecs_task_definition.api"]}}}
			]}}}
		}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	viadata, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.viadata")
	if viadata.PodVCPU != 1 || viadata.PodMemoryGB != 2 {
		t.Errorf("service through the data source = %v/%v, want 1/2", viadata.PodVCPU, viadata.PodMemoryGB)
	}
	lit, _ := findResourceByAddress(infra.Resources, "aws_ecs_task_definition.lit")
	if lit.Type != "ecs_task_definition_referenced" {
		t.Errorf("the managed task definition the data source reads by family must not be charged again: Type %q", lit.Type)
	}
	pin, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.pin[0]")
	if pin.PodVCPU != 0 {
		t.Errorf("p[0] next to count.index resolved to %v vCPU, want unresolved", pin.PodVCPU)
	}
	for _, addr := range []string{"aws_ecs_task_definition.p[0]", "aws_ecs_task_definition.p[1]"} {
		td, _ := findResourceByAddress(infra.Resources, addr)
		if td.Type != "ecs_task_definition_referenced" {
			t.Errorf("%s may run through pin: Type %q, want referenced", addr, td.Type)
		}
	}
	wrongds, _ := findResourceByAddress(infra.Resources, "aws_ecs_service.wrongds")
	if wrongds.PodVCPU != 0 {
		t.Errorf("p[0] with a data source reading p[1] resolved to %v vCPU, want unresolved", wrongds.PodVCPU)
	}
	b, _ := findResourceByAddress(infra.Resources, `module.svc["b"].aws_ecs_task_definition.api`)
	if b.Type != "ecs_task_definition_referenced" {
		t.Errorf("service switched off everywhere: task definition Type %q, want referenced (a task definition alone isn't billed)", b.Type)
	}
}

func TestECSModulePrefixBeforeIgnoresKeys(t *testing.T) {
	for in, want := range map[string]string{
		`aws_ecs_service.api`:                                    ``,
		`aws_ecs_service.api["aws_ecs_service.legacy"]`:          ``,
		`module.svc["a"].aws_ecs_service.api[0]`:                 `module.svc["a"].`,
		`module.m["aws_ecs_service.x"].aws_ecs_service.api["k"]`: `module.m["aws_ecs_service.x"].`,
	} {
		if got := ecsServiceModulePrefix(in); got != want {
			t.Errorf("ecsServiceModulePrefix(%s) = %q, want %q", in, got, want)
		}
	}
}

// Sixth review: one pass decides both the size and the free task
// definitions, so they can't disagree.
func TestECSServiceSixthReviewCases(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.this", "mode": "managed", "type": "aws_ecs_task_definition", "name": "this",
				"values": {"family": "this", "cpu": "256", "memory": "512", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.override", "mode": "managed", "type": "aws_ecs_service", "name": "override",
				"values": {"name": "override", "desired_count": 1, "launch_type": "FARGATE"}},
			{"address": "aws_ecs_task_definition.idle", "mode": "managed", "type": "aws_ecs_task_definition", "name": "idle",
				"values": {"family": "idle", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_task_definition.deferred", "mode": "managed", "type": "aws_ecs_task_definition", "name": "deferred",
				"values": {"family": "deferred", "cpu": "2048", "memory": "4096", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.deferred", "mode": "managed", "type": "aws_ecs_service", "name": "deferred",
				"values": {"name": "deferred", "desired_count": 1, "launch_type": "FARGATE"}},
			{"address": "aws_ecs_task_definition.litfam", "mode": "managed", "type": "aws_ecs_task_definition", "name": "litfam",
				"values": {"family": "litfam", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.litfam", "mode": "managed", "type": "aws_ecs_service", "name": "litfam",
				"values": {"name": "litfam", "desired_count": 1, "launch_type": "FARGATE"}},
			{"address": "aws_ecs_task_definition.blue", "mode": "managed", "type": "aws_ecs_task_definition", "name": "blue",
				"values": {"family": "web", "cpu": "512", "memory": "1024", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_task_definition.green", "mode": "managed", "type": "aws_ecs_task_definition", "name": "green",
				"values": {"family": "web", "cpu": "512", "memory": "1024", "requires_compatibilities": ["FARGATE"]}},
			{"address": "aws_ecs_service.web", "mode": "managed", "type": "aws_ecs_service", "name": "web",
				"values": {"name": "web", "desired_count": 1, "launch_type": "FARGATE"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_ecs_task_definition.this", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.override", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["var.task_definition_arn", "aws_ecs_task_definition.this.arn", "aws_ecs_task_definition.this"]}}},
			{"address": "aws_ecs_task_definition.idle", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "aws_ecs_service.idle", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.idle.arn", "aws_ecs_task_definition.idle"]}}},
			{"address": "aws_ecs_task_definition.deferred", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "data.aws_ecs_task_definition.deferred", "mode": "data", "type": "aws_ecs_task_definition", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.deferred.family", "aws_ecs_task_definition.deferred"]}}},
			{"address": "aws_ecs_service.deferred", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["data.aws_ecs_task_definition.deferred.arn", "data.aws_ecs_task_definition.deferred"]}}},
			{"address": "aws_ecs_task_definition.litfam", "type": "aws_ecs_task_definition", "expressions": {}},
			{"address": "data.aws_ecs_task_definition.litfam", "mode": "data", "type": "aws_ecs_task_definition", "expressions": {
				"task_definition": {"constant_value": "litfam"}}},
			{"address": "aws_ecs_service.litfam", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["aws_ecs_task_definition.litfam.family", "aws_ecs_task_definition.litfam", "aws_ecs_task_definition.litfam.revision", "data.aws_ecs_task_definition.litfam.revision", "data.aws_ecs_task_definition.litfam"]}}},
			{"address": "data.aws_ecs_task_definition.live", "mode": "data", "type": "aws_ecs_task_definition", "expressions": {
				"task_definition": {"constant_value": "web"}}},
			{"address": "aws_ecs_service.web", "type": "aws_ecs_service", "expressions": {
				"task_definition": {"references": ["data.aws_ecs_task_definition.live.arn", "data.aws_ecs_task_definition.live"]}}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	check := func(addr string, vcpu, mem float64) {
		t.Helper()
		r, ok := findResourceByAddress(infra.Resources, addr)
		if !ok {
			t.Fatalf("%s not found", addr)
		}
		if r.PodVCPU != vcpu || r.PodMemoryGB != mem {
			t.Errorf("%s = %v/%v, want %v/%v", addr, r.PodVCPU, r.PodMemoryGB, vcpu, mem)
		}
	}
	checkType := func(addr, want string) {
		t.Helper()
		r, _ := findResourceByAddress(infra.Resources, addr)
		if r.Type != want {
			t.Errorf("%s Type = %q, want %q", addr, r.Type, want)
		}
	}
	check("aws_ecs_service.override", 0, 0)                                     // var.x ? var.x : this.arn: unresolved
	checkType("aws_ecs_task_definition.idle", "ecs_task_definition_referenced") // service switched off: a task definition alone isn't billed
	check("aws_ecs_service.deferred", 2, 4)                                     // data source not read yet: the managed one it reads
	checkType("aws_ecs_task_definition.deferred", "ecs_task_definition_referenced")
	check("aws_ecs_service.litfam", 1, 2) // docs revision pattern, data source names the family
	checkType("aws_ecs_task_definition.litfam", "ecs_task_definition_referenced")
	check("aws_ecs_service.web", 0.5, 1) // blue/green share family "web" and size
	checkType("aws_ecs_task_definition.blue", "ecs_task_definition_referenced")
	checkType("aws_ecs_task_definition.green", "ecs_task_definition_referenced")
}

// Seventh review.
func TestECSServiceSeventhReviewCases(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {
			"resources": [
				{"address": "aws_ecs_task_definition.default", "mode": "managed", "type": "aws_ecs_task_definition", "name": "default",
					"values": {"family": "default", "cpu": "4096", "memory": "8192", "requires_compatibilities": ["FARGATE"]}},
				{"address": "aws_ecs_service.ev[\"a\"]", "mode": "managed", "type": "aws_ecs_service", "name": "ev", "index": "a",
					"values": {"name": "a", "desired_count": 1, "launch_type": "FARGATE"}}
			],
			"child_modules": [
				{"address": "module.svc[\"a\"]", "resources": [
					{"address": "module.svc[\"a\"].aws_ecs_task_definition.api[0]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "api", "index": 0,
						"values": {"family": "a0", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}},
					{"address": "module.svc[\"a\"].aws_ecs_service.api[0]", "mode": "managed", "type": "aws_ecs_service", "name": "api", "index": 0,
						"values": {"name": "a0", "desired_count": 1, "launch_type": "FARGATE"}}
				]},
				{"address": "module.svc[\"b\"]", "resources": [
					{"address": "module.svc[\"b\"].aws_ecs_task_definition.api[0]", "mode": "managed", "type": "aws_ecs_task_definition", "name": "api", "index": 0,
						"values": {"family": "b0", "cpu": "1024", "memory": "2048", "requires_compatibilities": ["FARGATE"]}}
				]}
			]
		}},
		"configuration": {"root_module": {
			"resources": [
				{"address": "aws_ecs_task_definition.default", "type": "aws_ecs_task_definition", "expressions": {}},
				{"address": "aws_ecs_service.ev", "type": "aws_ecs_service", "expressions": {
					"task_definition": {"references": ["each.value", "aws_ecs_task_definition.default.arn", "aws_ecs_task_definition.default"]}}}
			],
			"module_calls": {"svc": {"module": {"resources": [
				{"address": "aws_ecs_task_definition.api", "type": "aws_ecs_task_definition", "expressions": {}},
				{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "expressions": {
					"task_definition": {"references": ["aws_ecs_task_definition.api", "count.index"]}}}
			]}}}
		}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	ev, _ := findResourceByAddress(infra.Resources, `aws_ecs_service.ev["a"]`)
	if ev.PodVCPU != 0 {
		t.Errorf("coalesce(each.value, default.arn) resolved to %v vCPU, want unresolved", ev.PodVCPU)
	}
	a, _ := findResourceByAddress(infra.Resources, `module.svc["a"].aws_ecs_service.api[0]`)
	if a.PodVCPU != 1 || a.PodMemoryGB != 2 {
		t.Errorf("api[count.index] in a module instance = %v/%v, want 1/2", a.PodVCPU, a.PodMemoryGB)
	}
	b, _ := findResourceByAddress(infra.Resources, `module.svc["b"].aws_ecs_task_definition.api[0]`)
	if b.Type != "ecs_task_definition" {
		t.Errorf("instance b has no service while a has one: Type %q, want priced on its own", b.Type)
	}
}
