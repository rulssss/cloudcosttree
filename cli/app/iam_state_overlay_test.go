package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
)

// A resource the next apply creates must not get the ARN of a deployed one
// that shares its type and name.
func TestStateOverlayMatchesByAddress(t *testing.T) {
	const arnPrefix = "arn:aws:ec2:us-east-1:111122223333:instance/i-"
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("web/main.tf", `resource "aws_instance" "this" {
  ami = "ami-1"
}
`)
	write("main.tf", `module "a" {
  source = "./web"
}
module "b" {
  source = "./web"
}
resource "aws_instance" "this" {
  ami = "ami-1"
}
`)
	change := func(address, actions, extra string) string {
		return `{"address":"` + address + `","type":"aws_instance","name":"this",` + extra +
			`"change":{"actions":[` + actions + `],"before":{"ami":"ami-1"},"after":{"ami":"ami-2"},"after_unknown":{"arn":true}}}`
	}
	other := `{"mode":"managed","type":"aws_instance","name":"this","instances":[{"attributes":{"arn":"` + arnPrefix + `r","ami":"ami-1"}}]}`
	deployed := func(module, key, id string) string {
		return `{"module":"` + module + `","mode":"managed","type":"aws_instance","name":"this","instances":[{"index_key":` + key +
			`,"attributes":{"arn":"` + arnPrefix + id + `","ami":"ami-1"}}]}`
	}
	names := map[iam.Action]string{iam.ActionAll: "all", iam.ActionCreate: "create", iam.ActionUpdate: "update", iam.ActionDelete: "delete", iam.ActionRead: "read"}

	for _, tt := range []struct {
		name  string
		plan  []string
		state []string
		want  []string // "<action> <id in the ARN, or - when it has none>"
	}{
		{"only one address deployed, no plan", nil,
			[]string{deployed("module.a", "null", "a")}, []string{"all -", "all -", "all a"}},
		{"a module the code doesn't show, no plan", nil,
			[]string{other, deployed("module.registry", "null", "x")}, []string{"all -", "all r", "all x"}},
		{"the root and a module deployed, no plan", nil,
			[]string{deployed("", "null", "r"), deployed("module.a", "null", "a")}, []string{"all -", "all a", "all r"}},
		{"all three deployed, no plan", nil,
			[]string{deployed("", "null", "r"), deployed("module.a", "null", "a"), deployed("module.b", "null", "b")}, []string{"all a", "all b", "all r"}},
		{"the state of another root", nil,
			[]string{deployed("module.x", "null", "x")}, []string{"all x"}},
		{"a new for_each key", []string{change(`aws_instance.this[\"b.c\"]`, `"create"`, "")},
			[]string{deployed("", `"a"`, "a")}, []string{"create -", "read a"}},
		{"a key with characters HCL escapes", []string{change(`aws_instance.this[\"$${x}\"]`, `"update"`, "")},
			[]string{deployed("", `"${x}"`, "a")}, []string{"update a"}},
		{"a new count index", []string{change("aws_instance.this[1]", `"create"`, ""), change("aws_instance.this[0]", `"update"`, "")},
			[]string{deployed("", "0", "a")}, []string{"create -", "update a"}},
		{"a replacement", []string{change("aws_instance.this", `"delete","create"`, "")},
			[]string{deployed("", "null", "a")}, []string{"create -", "delete a"}},
		{"a moved block", []string{change("module.b.aws_instance.this", `"update"`, `"previous_address":"module.a.aws_instance.this",`)},
			[]string{deployed("module.a", "null", "a")}, []string{"update a"}},
		{"a new resource at the address another left", []string{change("aws_instance.this[1]", `"create"`, ""), change("aws_instance.this[0]", `"update"`, `"previous_address":"aws_instance.this[1]",`)},
			[]string{deployed("", "1", "a")}, []string{"create -", "update a"}},
		{"two that swap", []string{change("aws_instance.this[0]", `"update"`, `"previous_address":"aws_instance.this[1]",`), change("aws_instance.this[1]", `"delete"`, `"previous_address":"aws_instance.this[0]",`)},
			[]string{deployed("", "0", "zero"), deployed("", "1", "one")}, []string{"delete zero", "update one"}},
		{"one the plan leaves alone", []string{change("aws_instance.this[1]", `"update"`, "")},
			[]string{deployed("", "0", "a"), deployed("", "1", "b")}, []string{"read a", "update b"}},
	} {
		plan := ""
		if tt.plan != nil {
			plan = write("plan.json", `{"format_version":"1.2","resource_changes":[`+strings.Join(tt.plan, ",")+`]}`)
		}
		state := write("terraform.tfstate", `{"version":4,"resources":[`+strings.Join(tt.state, ",")+`]}`)
		scan, err := scanIAMTarget(dir, plan, state)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, in := range scan.Instances {
			id := strings.TrimPrefix(in.Attrs["arn"], arnPrefix)
			if id == "" {
				id = "-"
			}
			got = append(got, names[in.Action]+" "+id)
		}
		slices.Sort(got)
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

// A `moved` block says which deployed resource the code's is.
func TestStateOverlayFollowsMovedBlocks(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "app"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"app/main.tf": "resource \"aws_instance\" \"web\" {\n  ami = \"a\"\n}\n",
		"main.tf": `module "app" {
  source = "./app"
}
resource "aws_instance" "other" {
  ami = "a"
}
moved {
  from = aws_instance.www
  to   = aws_instance.web
}
moved {
  from = aws_instance.web
  to   = module.app.aws_instance.web
}
`,
		"terraform.tfstate": `{"version":4,"resources":[
{"mode":"managed","type":"aws_instance","name":"www","instances":[{"attributes":{"arn":"arn:aws:ec2:us-east-1:111122223333:instance/i-web"}}]},
{"mode":"managed","type":"aws_instance","name":"other","instances":[{"attributes":{"arn":"arn:aws:ec2:us-east-1:111122223333:instance/i-other"}}]}]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scan, err := scanIAMTarget(dir, "", filepath.Join(dir, "terraform.tfstate"))
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Instances) != 2 {
		t.Fatalf("got %d instances, want the two deployed ones: %+v", len(scan.Instances), scan.Instances)
	}
	for _, in := range scan.Instances {
		if in.Attrs["arn"] == "" || len(in.Sources) != 1 {
			t.Errorf("%s isn't linked to its deployed resource: %+v", in.Name, in)
		}
	}
}

func TestMovedAddress(t *testing.T) {
	moves := []iam.Move{{From: "module.a", To: "module.b"}, {From: "aws_x.y[0]", To: `aws_x.y["k"]`}, {From: "aws_x.p", To: "aws_x.q"}, {From: "aws_x.q", To: "aws_x.p"}, {Module: "module.c.module.d.", From: "aws_x.y", To: "aws_x.z"}}
	for from, want := range map[string]string{
		"module.a.aws_x.y":    "module.b.aws_x.y",
		`module.a["z"].aws_x`: `module.b["z"].aws_x`,
		"module.ab.aws_x.y":   "module.ab.aws_x.y",
		"aws_x.y[0]":          `aws_x.y["k"]`,
		"aws_x.y[1]":          "aws_x.y[1]",

		`module.c["k.1"].module.d[0].aws_x.y[2]`: `module.c["k.1"].module.d[0].aws_x.z[2]`,
		"module.c.module.d.aws_x.y":              "module.c.module.d.aws_x.z",
		"module.c.module.dd.aws_x.y":             "module.c.module.dd.aws_x.y",
	} {
		if got := iam.MovedAddress(from, moves); got != want {
			t.Errorf("%s moved to %s, want %s", from, got, want)
		}
	}
	iam.MovedAddress("aws_x.p", moves) // a cycle ends
}
