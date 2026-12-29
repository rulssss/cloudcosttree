package app

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
)

type fakeComparison struct {
	Actions []string `json:"actions"`
}

func (f fakeComparison) RenderText(w io.Writer) { _, _ = io.WriteString(w, "compared\n") }

type comparerEdition struct {
	edition.Edition
	role string
	err  error
}

func (e *comparerEdition) CompareRole(needed iam.Result, roleARN string) (edition.RoleComparison, error) {
	e.role = roleARN
	return fakeComparison{Actions: needed.Actions}, e.err
}

func TestIAMUsedBy(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`resource "aws_s3_bucket" "b" {}`), 0o644); err != nil {
		t.Fatal(err)
	}
	const role = "arn:aws:iam::111122223333:role/deployer"
	cfg, ok := parseIAMCLI([]string{dir, "--used-by", role})
	if !ok || cfg.iamUsedBy != role {
		t.Fatalf("ok = %v, cfg = %+v", ok, cfg)
	}

	// The open-source build says where the comparison is.
	if err := runIAMUsedBy(cfg, io.Discard); err == nil || !strings.Contains(err.Error(), edition.RootsURL) {
		t.Errorf("open-source error = %v", err)
	}

	e := &comparerEdition{Edition: edition.Current()}
	defer edition.Swap(edition.Swap(e))
	var out bytes.Buffer
	if err := runIAMUsedBy(cfg, &out); err != nil || out.String() != "compared\n" || e.role != role {
		t.Errorf("text = %q, role %q, %v", out.String(), e.role, err)
	}

	cfg.iamOutputFormat, cfg.iamOutputFile = "json", filepath.Join(dir, "out.json")
	if err := runIAMUsedBy(cfg, io.Discard); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(cfg.iamOutputFile); !strings.Contains(string(data), `"s3:CreateBucket"`) {
		t.Errorf("file = %s", data)
	}

	// A failure leaves an earlier report alone.
	e.err = errors.New("no access")
	before, _ := os.ReadFile(cfg.iamOutputFile)
	if err := runIAMUsedBy(cfg, io.Discard); err == nil {
		t.Error("the failure was lost")
	}
	if after, _ := os.ReadFile(cfg.iamOutputFile); !bytes.Equal(before, after) {
		t.Error("a failed run changed the output file")
	}

	cfg.configPath = t.TempDir()
	if err := runIAMUsedBy(cfg, io.Discard); err == nil {
		t.Error("nothing to compare should be an error")
	}
}

func TestIAMUsedByRejectsPolicyFlags(t *testing.T) {
	for _, extra := range [][]string{{"--split"}, {"--region", "us-east-1"}, {"--account-id=111122223333"}, {"--usage", "u.yaml"}} {
		if _, ok := parseIAMCLI(append([]string{".", "--used-by", "arn:aws:iam::111122223333:role/deployer"}, extra...)); ok {
			t.Errorf("%v accepted with --used-by", extra)
		}
	}
	for _, args := range [][]string{{".", "--used-by"}, {".", "--used-by="}, {".", "--used-by", ""}} {
		if _, ok := parseIAMCLI(args); ok {
			t.Errorf("%v accepted", args)
		}
	}
}

// --name=value used to be an unknown flag wherever only -name=value was read.
func TestLongFlagsWithEquals(t *testing.T) {
	for name := range equalsFlags {
		if whatIfValueFlags[strings.TrimPrefix(name, "--")] {
			t.Errorf("%s is also a what-if flag, which is read as --name=value", name)
		}
	}
	if cfg, ok := parseTreeCLI(normalizeLongFlags([]string{"infra.yaml", "--prices=p.json", "--usage=u.yaml"})); !ok || cfg.pricesPath != "p.json" || cfg.usagePath != "u.yaml" {
		t.Errorf("tree: ok = %v, prices %q, usage %q", ok, cfg.pricesPath, cfg.usagePath)
	}
	cfg, ok := parseIAMCLI([]string{".", "--output=json", "--account-id=111122223333", "--region=us-east-1", "--plan=p.json"})
	if !ok || cfg.iamOutputFormat != "json" || cfg.iamAccountID != "111122223333" || cfg.iamRegion != "us-east-1" || cfg.iamPlanPath != "p.json" {
		t.Errorf("iam: ok = %v, %+v", ok, cfg)
	}
}
