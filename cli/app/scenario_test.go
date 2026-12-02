package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeScenarioFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scenario.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestLoadScenarioFileValid(t *testing.T) {
	path := writeScenarioFile(t, `
version: "1.0"
changes:
  - target: web
    flags:
      instance-type: m5.large
  - target: data
    flags:
      volume-type: gp3
      volume-size: "200"
`)
	changes, err := loadScenarioFile(path)
	if err != nil {
		t.Fatalf("loadScenarioFile: %v", err)
	}
	if len(changes) != 2 {
		t.Fatalf("len(changes) = %d, want 2", len(changes))
	}
	if changes[0].Target != "web" || changes[0].Flags["instance-type"] != "m5.large" {
		t.Errorf("changes[0] = %+v, want target=web instance-type=m5.large", changes[0])
	}
	if changes[1].Target != "data" || changes[1].Flags["volume-type"] != "gp3" {
		t.Errorf("changes[1] = %+v, want target=data volume-type=gp3", changes[1])
	}
}

func TestLoadScenarioFileEmptyChangesErrors(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes: []
`)
	if _, err := loadScenarioFile(path); err == nil {
		t.Error("expected an error for a scenario file with no changes")
	}
}

func TestLoadScenarioFileEntryWithNoFlagsErrors(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - target: web
    flags: {}
`)
	_, err := loadScenarioFile(path)
	if err == nil {
		t.Fatal("expected an error for an entry with no flags")
	}
	if !strings.Contains(err.Error(), "web") {
		t.Errorf("error = %v, want it to name the entry's target", err)
	}
}

func TestLoadScenarioFileUnknownFlagErrors(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - target: web
    flags:
      not-a-real-flag: foo
`)
	_, err := loadScenarioFile(path)
	if err == nil {
		t.Fatal("expected an error for an unknown what-if flag")
	}
	if !strings.Contains(err.Error(), "not-a-real-flag") {
		t.Errorf("error = %v, want it to name the unknown flag", err)
	}
}

func TestLoadScenarioFileInvalidFlagValueErrors(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - target: web
    flags:
      volume-type: not-a-real-type
`)
	if _, err := loadScenarioFile(path); err == nil {
		t.Error("expected an error for an invalid enum value")
	}
}

func TestLoadScenarioFileMissingFileErrors(t *testing.T) {
	if _, err := loadScenarioFile(filepath.Join(t.TempDir(), "does-not-exist.yaml")); err == nil {
		t.Error("expected an error for a missing scenario file")
	}
}

func TestLoadScenarioFileAdd(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - add:
      type: rds
      name: read-replica-1
      instance_type: db.r6g.large
      size_gb: 100
`)
	changes, err := loadScenarioFile(path)
	if err != nil {
		t.Fatalf("loadScenarioFile: %v", err)
	}
	if len(changes) != 1 || changes[0].Add == nil {
		t.Fatalf("changes = %+v, want one add entry", changes)
	}
	if changes[0].Add.Type != "rds" || changes[0].Add.Name != "read-replica-1" || changes[0].Add.InstanceType != "db.r6g.large" || changes[0].Add.SizeGB != 100 {
		t.Errorf("changes[0].Add = %+v, want type=rds name=read-replica-1 instance_type=db.r6g.large size_gb=100", changes[0].Add)
	}
}

func TestLoadScenarioFileAddRequiresType(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - add:
      name: read-replica-1
`)
	if _, err := loadScenarioFile(path); err == nil {
		t.Error("expected an error for add: with no type")
	}
}

func TestLoadScenarioFileAddRequiresName(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - add:
      type: rds
`)
	if _, err := loadScenarioFile(path); err == nil {
		t.Error("expected an error for add: with no name")
	}
}

func TestLoadScenarioFileAddCannotCombineWithFlags(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - add:
      type: rds
      name: read-replica-1
    flags:
      instance-type: m5.large
`)
	if _, err := loadScenarioFile(path); err == nil {
		t.Error("expected an error combining add: with flags:")
	}
}

func TestLoadScenarioFileRemove(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - target: old-server
    remove: true
`)
	changes, err := loadScenarioFile(path)
	if err != nil {
		t.Fatalf("loadScenarioFile: %v", err)
	}
	if len(changes) != 1 || !changes[0].Remove || changes[0].Target != "old-server" {
		t.Errorf("changes = %+v, want one remove entry targeting old-server", changes)
	}
}

func TestLoadScenarioFileRemoveRequiresTarget(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - remove: true
`)
	if _, err := loadScenarioFile(path); err == nil {
		t.Error("expected an error for remove: with no target")
	}
}

func TestLoadScenarioFileRemoveCannotCombineWithFlags(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - target: old-server
    remove: true
    flags:
      instance-type: m5.large
`)
	if _, err := loadScenarioFile(path); err == nil {
		t.Error("expected an error combining remove: with flags:")
	}
}

func TestLoadScenarioFileAddAndRemoveMutuallyExclusive(t *testing.T) {
	path := writeScenarioFile(t, `version: "1.0"
changes:
  - target: old-server
    remove: true
    add:
      type: rds
      name: read-replica-1
`)
	if _, err := loadScenarioFile(path); err == nil {
		t.Error("expected an error combining add: with remove:")
	}
}
