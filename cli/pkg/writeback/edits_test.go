package writeback

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

func TestSourceEdits(t *testing.T) {
	const src = `resource "aws_ebs_volume" "data" {
  type = "gp2"
  size = 1000
}

resource "aws_instance" "web" {
  instance_type = "t2.large" # web
}

resource "aws_instance" "many" {
  count         = 2
  instance_type = "t2.large"
}
`
	dir := t.TempDir()
	file := filepath.Join(dir, "main.tf")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	infra := model.Infrastructure{Resources: []model.Resource{
		{Type: "ebs", Name: "data", Address: "aws_ebs_volume.data", VolumeType: "gp3", SizeGB: 1000, Throughput: 250},
		{Type: "ec2", Name: "web", Address: "aws_instance.web", InstanceType: "t3.large"},
		{Type: "ec2", Name: "many", Address: "aws_instance.many[0]", InstanceType: "t3.large"},
	}}
	changes := []tree.TargetChange{
		{Target: "aws_instance.many[0]", Flags: map[string]string{"instance-type": "t3.large"}},
		{Target: "aws_ebs_volume.data", Flags: map[string]string{"volume-type": "gp3", "throughput": "250"}},
		// Half of it can't be written: the volume declares no snapshot.
		{Target: "aws_ebs_volume.data", Flags: map[string]string{"volume-type": "gp3", "hours-per-month": "220"}},
		{Target: "aws_instance.web", Flags: map[string]string{"instance-type": "t3.large"}},
	}
	got, err := SourceEdits(dir, changes, infra, infra)
	if err != nil {
		t.Fatal(err)
	}
	want := []SourceEdit{
		{Change: 1, File: file, Line: 2, Old: []string{`  type = "gp2"`, `  size = 1000`}, New: []string{`  type       = "gp3"`, `  size       = 1000`, `  throughput = 250`}},
		{Change: 3, File: file, Line: 7, Old: []string{`  instance_type = "t2.large" # web`}, New: []string{`  instance_type = "t3.large" # web`}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if after, _ := os.ReadFile(file); string(after) != src {
		t.Error("the original file changed")
	}

	plan := filepath.Join(dir, "infra.yaml")
	if err := os.WriteFile(plan, []byte("resources: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SourceEdits(plan, nil, infra, infra); !errors.Is(err, ErrNoSource) {
		t.Errorf("err = %v, want ErrNoSource", err)
	}
}

func TestLineEditAddedLinesTakeTheOneAbove(t *testing.T) {
	got, ok := lineEdit("a\nb\nc\n", "a\nb\nnew\nc\n")
	if want := (SourceEdit{Line: 2, Old: []string{"b"}, New: []string{"b", "new"}}); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
