package parser

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// copyECSFixture copies testdata/ecsforeach/name into a temporary folder,
// with every .tf an hour older than plan.json (a git checkout gives the
// files no reliable order of their own).
func copyECSFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("testdata", "ecsforeach", name)
	dst := t.TempDir()
	tfTime, planTime := time.Now().Add(-time.Hour), time.Now()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.WriteFile(out, data, 0o644); err != nil {
			return err
		}
		mt := tfTime
		if strings.HasSuffix(p, ".json") {
			mt = planTime
		}
		return os.Chtimes(out, mt, mt)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func touch(t *testing.T, path string, mt time.Time) {
	t.Helper()
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatal(err)
	}
}

// A plan JSON passed as a file, with the .tf it was made from next to it:
// the for_each is read from the .tf because it agrees with the plan, and
// every instance gets its own size.
func TestECSForEachPlanJSONReadsAgreeingSource(t *testing.T) {
	cases := []struct{ fixture, api, worker string }{
		{"literal", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`},
		{"literal-object", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`},
		{"identity", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`},
		{"forexpr", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`},
		{"merge", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`},
		{"renamed-keys", `aws_ecs_service.svc["svc-api"]`, `aws_ecs_service.svc["svc-worker"]`},
		{"conditional", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`},
		{"module", `module.svc.aws_ecs_service.svc["api"]`, `module.svc.aws_ecs_service.svc["worker"]`},
		// The plan doesn't carry locals: a for_each that is one local
		// referencing only the module's task definitions is read.
		{"local", `aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			dir := copyECSFixture(t, c.fixture)
			infra, err := LoadInfrastructure(filepath.Join(dir, "plan.json"), "")
			if err != nil {
				t.Fatal(err)
			}
			if got := ecsSizeAt(t, infra, c.api); got != sizeAPI {
				t.Errorf("%s = %v, want %v", c.api, got, sizeAPI)
			}
			if got := ecsSizeAt(t, infra, c.worker); got != sizeWorker {
				t.Errorf("%s = %v, want %v", c.worker, got, sizeWorker)
			}
		})
	}
}

// A remote module next to a plan JSON: read from the folder's own
// .terraform/modules/modules.json, as terraform init left it.
func TestECSForEachPlanJSONRemoteModule(t *testing.T) {
	dir := copyECSFixture(t, "remote")
	if err := os.MkdirAll(filepath.Join(dir, ".terraform", "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"Modules":[{"Key":"","Source":"","Dir":"."},` +
		`{"Key":"svc","Source":"git::https://example.com/ecs-modules.git//svc","Dir":"installed/svc"},` +
		`{"Key":"svc.inner","Source":"./inner","Dir":"installed/svc/inner"}]}`
	if err := os.WriteFile(filepath.Join(dir, ".terraform", "modules", "modules.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	infra, err := LoadInfrastructure(filepath.Join(dir, "plan.json"), "")
	if err != nil {
		t.Fatal(err)
	}
	for addr, want := range map[string]ecsSize{
		`module.svc.aws_ecs_service.svc["worker"]`:              sizeWorker,
		`module.svc.module.inner.aws_ecs_service.svc["worker"]`: sizeWorker,
	} {
		if got := ecsSizeAt(t, infra, addr); got != want {
			t.Errorf("%s = %v, want %v", addr, got, want)
		}
	}
}

// Source that doesn't agree with the plan, or can't be checked against
// it, is not read: the plan-only rules keep the instances unresolved.
func TestECSForEachPlanJSONIgnoresDisagreeingSource(t *testing.T) {
	services := []string{`aws_ecs_service.svc["api"]`, `aws_ecs_service.svc["worker"]`}
	unresolvedAll := func(t *testing.T, dir string) {
		t.Helper()
		infra, err := LoadInfrastructure(filepath.Join(dir, "plan.json"), "")
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range services {
			if got := ecsSizeAt(t, infra, s); got != unresolved {
				t.Errorf("%s = %v, want unresolved", s, got)
			}
		}
	}
	edit := func(t *testing.T, dir, old, new string) {
		t.Helper()
		p := filepath.Join(dir, "main.tf")
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), old) {
			t.Fatalf("%q not in main.tf", old)
		}
		if err := os.WriteFile(p, []byte(strings.Replace(string(data), old, new, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		touch(t, p, time.Now().Add(-time.Hour))
	}
	literal := `{ api = aws_ecs_task_definition.api.arn, "worker" = aws_ecs_task_definition.worker.arn }`

	localMap := `task_definitions = { api = aws_ecs_task_definition.api.arn, worker = aws_ecs_task_definition.worker.arn }`
	t.Run("a local through another local", func(t *testing.T) {
		dir := copyECSFixture(t, "local")
		edit(t, dir, localMap, "inner = { api = aws_ecs_task_definition.api.arn, worker = aws_ecs_task_definition.worker.arn }\n  task_definitions = local.inner")
		unresolvedAll(t, dir)
	})
	t.Run("a local naming a task definition the plan doesn't have", func(t *testing.T) {
		dir := copyECSFixture(t, "local")
		edit(t, dir, localMap, "task_definitions = { api = aws_ecs_task_definition.api.arn, worker = aws_ecs_task_definition.web.arn }")
		unresolvedAll(t, dir)
	})
	t.Run("a local inside merge", func(t *testing.T) {
		dir := copyECSFixture(t, "local")
		edit(t, dir, "for_each        = local.task_definitions", "for_each        = merge(local.task_definitions, { api = aws_ecs_task_definition.api.arn })")
		unresolvedAll(t, dir)
	})
	t.Run("a key the plan doesn't have", func(t *testing.T) {
		dir := copyECSFixture(t, "literal")
		edit(t, dir, literal, "{ api = aws_ecs_task_definition.api.arn, web = aws_ecs_task_definition.worker.arn }")
		unresolvedAll(t, dir)
	})
	t.Run("one key fewer", func(t *testing.T) {
		dir := copyECSFixture(t, "literal")
		edit(t, dir, literal, "{ api = aws_ecs_task_definition.api.arn }")
		unresolvedAll(t, dir)
	})
	t.Run("other references", func(t *testing.T) {
		dir := copyECSFixture(t, "literal")
		edit(t, dir, literal, "{ api = aws_ecs_task_definition.api.arn, worker = aws_ecs_task_definition.api.arn }")
		unresolvedAll(t, dir)
	})
	t.Run("changed after the plan", func(t *testing.T) {
		// Same references and keys, values swapped: only the time tells.
		dir := copyECSFixture(t, "literal")
		edit(t, dir, literal, "{ api = aws_ecs_task_definition.worker.arn, worker = aws_ecs_task_definition.api.arn }")
		touch(t, filepath.Join(dir, "main.tf"), time.Now().Add(time.Minute))
		unresolvedAll(t, dir)
	})
	t.Run("no source", func(t *testing.T) {
		dir := copyECSFixture(t, "literal")
		if err := os.Remove(filepath.Join(dir, "main.tf")); err != nil {
			t.Fatal(err)
		}
		unresolvedAll(t, dir)
	})
}

// The plan JSON elsewhere (a CI artifact folder), run from the folder
// that holds the .tf: the current folder is read.
func TestECSForEachPlanJSONFromCurrentFolder(t *testing.T) {
	dir := copyECSFixture(t, "literal")
	elsewhere := t.TempDir()
	data, err := os.ReadFile(filepath.Join(dir, "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	plan := filepath.Join(elsewhere, "plan.json")
	if err := os.WriteFile(plan, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "plan.json")); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	infra, err := LoadInfrastructure(plan, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := ecsSizeAt(t, infra, `aws_ecs_service.svc["worker"]`); got != sizeWorker {
		t.Errorf(`svc["worker"] = %v, want %v`, got, sizeWorker)
	}
}
