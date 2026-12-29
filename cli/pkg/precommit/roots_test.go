package precommit

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A repository with every layout the hook maps: plain roots calling local
// modules (two levels deep), a Terragrunt tree whose unit uses a local
// module, an Atmos root, and non-IaC files.
func fixtureIndex(t *testing.T) *Index {
	t.Helper()
	dir := writeTree(t, map[string]string{
		"stacks/app/main.tf":                        "module \"net\" {\n  source = \"../../modules/net\"\n}\n",
		"stacks/app/.terraform.lock.hcl":            "# lock\n",
		"stacks/other/main.tofu":                    "resource \"aws_sqs_queue\" \"q\" {}\n",
		"stacks/other/terraform.tfvars":             "size = 2\n",
		"stacks/json/main.tf.json":                  "{}\n",
		"tg/live/dev/remote/terragrunt.hcl":         "terraform {\n  source = \"git::https://example.com/m.git//app?ref=v1\"\n}\n",
		"tg/live/dev/subdir/terragrunt.hcl":         "terraform {\n  source = \"../../../../tgmodules//bucket\"\n}\n",
		".github/workflows/ci.yml":                  "on: push\njobs: {}\n",
		"cfn/real.json":                             "{\"Resources\": {\"Q\": {\"Type\": \"AWS::SQS::Queue\"}}}\n",
		"modules/net/main.tf":                       "module \"sub\" {\n  source = \"./sub\"\n}\n",
		"modules/net/sub/main.tf":                   "resource \"aws_vpc\" \"v\" {}\n",
		"modules/unused/main.tf":                    "resource \"aws_s3_bucket\" \"b\" {}\n",
		"tg/root.hcl":                               "locals {}\n",
		"tg/live/dev/app/terragrunt.hcl":            "terraform {\n  source = \"../../../../tgmodules/bucket\"\n}\n",
		"tg/live/prod/app/terragrunt.hcl":           "terraform {\n  source = \"../../../../tgmodules/bucket\"\n}\n",
		"tgmodules/bucket/main.tf":                  "resource \"aws_s3_bucket\" \"b\" {}\n",
		"platform/atmos.yaml":                       "components:\n  terraform:\n    base_path: components/terraform\n",
		"platform/components/terraform/vpc/main.tf": "resource \"aws_vpc\" \"v\" {}\n",
		"platform/stacks/dev.yaml":                  "components: {}\n",
		"platform/components/terraform/app/main.tf": "module \"shared\" {\n  source = \"../../../../modules/shared\"\n}\n",
		"modules/shared/main.tf":                    "resource \"aws_sqs_queue\" \"q\" {}\n",
		"cfn/real.yaml":                             "Resources:\n  Q:\n    Type: AWS::SQS::Queue\n",
		"cfn/template.yaml":                         "Resources: {}\n",
		"README.md":                                 "# docs\n",
		"envs/prod/terraform.tfvars":                "size = 9\n",
		"stacks/other/prod.tfvars":                  "size = 9\n",
		"tg/live/terragrunt.hcl":                    "terraform {\n  extra_arguments \"x\" {\n    commands = [\"plan\"]\n  }\n}\n",
		"tg/live/dev/tmpl/terragrunt.hcl":           "terraform {\n  source = \"${get_repo_root()}/tgmodules/bucket\"\n}\n",
		"tg/live/dev/local/terragrunt.hcl":          "locals {\n  base = \"../x\"\n}\nterraform {\n  source = \"${local.base}/y\"\n}\n",
		"tg/live/dev/inplace/terragrunt.hcl":        "terraform {}\n",
		"tg/live/dev/inplace/main.tf":               "resource \"aws_sqs_queue\" \"q\" {}\n",
		"tg/live/dev/broken/terragrunt.hcl":         "terraform {\n",
	})
	idx, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func TestRootsForFiles(t *testing.T) {
	idx := fixtureIndex(t)
	tf := func(p string) Root { return Root{KindTerraform, p} }
	tg := func(p string) Root { return Root{KindTerragrunt, p} }
	atmos := func(p string) Root { return Root{KindAtmos, p} }

	allUnits := []Root{tg("tg/live/dev/app"), tg("tg/live/dev/inplace"), tg("tg/live/dev/local"), tg("tg/live/dev/remote"), tg("tg/live/dev/subdir"), tg("tg/live/dev/tmpl"), tg("tg/live/prod/app")}

	cases := []struct {
		name  string
		files []string
		opts  Options
		want  []Root
	}{
		{"root module file", []string{"stacks/app/main.tf"}, Options{}, []Root{tf("stacks/app")}},
		{"tofu root", []string{"stacks/other/main.tofu"}, Options{}, []Root{tf("stacks/other")}},
		{"module reaches its root", []string{"modules/net/main.tf"}, Options{}, []Root{tf("stacks/app")}},
		{"nested module reaches its root", []string{"modules/net/sub/main.tf"}, Options{}, []Root{tf("stacks/app")}},
		{"module nobody calls is its own root", []string{"modules/unused/main.tf"}, Options{}, []Root{tf("modules/unused")}},
		{"lock file only", []string{"stacks/app/.terraform.lock.hcl"}, Options{}, nil},
		{"terragrunt unit", []string{"tg/live/dev/app/terragrunt.hcl"}, Options{}, []Root{tg("tg/live/dev/app")}},
		{"terragrunt shared hcl prices each unit", []string{"tg/root.hcl"}, Options{}, allUnits},
		{"terragrunt parent config prices each unit below it", []string{"tg/live/terragrunt.hcl"}, Options{}, allUnits},
		{"terragrunt module reaches every unit, // and get_repo_root() sources too", []string{"tgmodules/bucket/main.tf"}, Options{}, []Root{tg("tg/live/dev/app"), tg("tg/live/dev/subdir"), tg("tg/live/dev/tmpl"), tg("tg/live/prod/app")}},
		{"terragrunt.hcl without a source, .tf next to it: a unit planned in place", []string{"tg/live/dev/inplace/main.tf"}, Options{}, []Root{tg("tg/live/dev/inplace")}},
		{"terragrunt.hcl of a unit planned in place", []string{"tg/live/dev/inplace/terragrunt.hcl"}, Options{}, []Root{tg("tg/live/dev/inplace")}},
		{"terragrunt unit that no longer parses is still priced (and fails)", []string{"tg/live/dev/broken/terragrunt.hcl"}, Options{}, []Root{tg("tg/live/dev/broken")}},
		{"tfvars outside any root", []string{"envs/prod/terraform.tfvars"}, Options{}, nil},
		{"tfvars only a -var-file reads", []string{"stacks/other/prod.tfvars"}, Options{}, nil},
		{"terragrunt unit with a remote source", []string{"tg/live/dev/remote/terragrunt.hcl"}, Options{}, []Root{tg("tg/live/dev/remote")}},
		{"deleted terragrunt unit", []string{"tg/live/old/terragrunt.hcl"}, Options{}, []Root{tg("tg/live/old")}},
		{"tfvars prices its root", []string{"stacks/other/terraform.tfvars"}, Options{}, []Root{tf("stacks/other")}},
		{"tf.json prices its root", []string{"stacks/json/main.tf.json"}, Options{}, []Root{tf("stacks/json")}},
		{"unrecognized yaml skipped even with AnyFormat", []string{".github/workflows/ci.yml"}, Options{AnyFormat: true}, nil},
		{"recognized json with AnyFormat", []string{"cfn/real.json"}, Options{AnyFormat: true}, []Root{{KindFile, "cfn/real.json"}}},
		{"atmos component", []string{"platform/components/terraform/vpc/main.tf"}, Options{}, []Root{atmos("platform")}},
		{"shared module an Atmos component calls prices the Atmos root", []string{"modules/shared/main.tf"}, Options{}, []Root{atmos("platform")}},
		{"atmos stack yaml", []string{"platform/stacks/dev.yaml"}, Options{}, []Root{atmos("platform")}},
		{"atmos.yaml", []string{"platform/atmos.yaml"}, Options{}, []Root{atmos("platform")}},
		{"other yaml ignored by default", []string{"cfn/template.yaml"}, Options{}, nil},
		{"a template with no resources is nothing to price", []string{"cfn/template.yaml"}, Options{AnyFormat: true}, nil},
		{"YAML CloudFormation with AnyFormat", []string{"cfn/real.yaml"}, Options{AnyFormat: true}, []Root{{KindFile, "cfn/real.yaml"}}},
		{"deleted root module still reported", []string{"stacks/gone/main.tf"}, Options{}, []Root{tf("stacks/gone")}},
		{"duplicates merged", []string{"stacks/app/main.tf", "modules/net/main.tf", "README.md"}, Options{}, []Root{tf("stacks/app")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _ := idx.RootsForFiles(c.files, c.opts)
			if len(got) == 0 && len(c.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("RootsForFiles(%v) = %v, want %v", c.files, got, c.want)
			}
		})
	}
}

func TestRootsForFilesReportsSkipped(t *testing.T) {
	idx := fixtureIndex(t)
	_, skipped := idx.RootsForFiles([]string{"README.md", "stacks/app/main.tf", "envs/prod/terraform.tfvars", "stacks/other/prod.tfvars"}, Options{})
	if len(skipped) != 3 || skipped[0] != (Skipped{File: "README.md"}) {
		t.Fatalf("skipped = %v, want README.md (no reason) and the two .tfvars", skipped)
	}
	for _, sk := range skipped[1:] {
		if sk.Reason == "" {
			t.Errorf("%s: skipped without a reason; a .tfvars that changes nothing must say why", sk.File)
		}
	}
}

// A file the commit deletes is gone from the staged tree: with AnyFormat
// it is recognized in the last commit's tree.
func TestRootsForFilesDeletedFileUsesBaseTree(t *testing.T) {
	idx := fixtureIndex(t)
	base := writeTree(t, map[string]string{"cfn/old.json": "{\"Resources\": {\"Q\": {\"Type\": \"AWS::SQS::Queue\"}}}\n"})
	got, _ := idx.RootsForFiles([]string{"cfn/old.json"}, Options{AnyFormat: true, BaseTree: base})
	if want := []Root{{KindFile, "cfn/old.json"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCandidate(t *testing.T) {
	for f, want := range map[string]bool{
		"a/main.tf": true, "a/x.tofu": true, "a/terraform.tfvars": true, "a/x.tf.json": true,
		"live/root.hcl": true, "stacks/dev.yaml": true, "README.md": false, "cfn/x.json": false,
	} {
		if got := Candidate(f, false); got != want {
			t.Errorf("Candidate(%q) = %v, want %v", f, got, want)
		}
	}
	if !Candidate("cfn/x.json", true) {
		t.Error("Candidate(cfn/x.json, anyFormat) = false")
	}
}

func TestAllRoots(t *testing.T) {
	idx := fixtureIndex(t)
	want := []Root{
		{KindTerraform, "modules/unused"},
		{KindAtmos, "platform"},
		{KindTerraform, "stacks/app"},
		{KindTerraform, "stacks/json"},
		{KindTerraform, "stacks/other"},
		{KindTerragrunt, "tg/live/dev/app"},
		{KindTerragrunt, "tg/live/dev/inplace"},
		{KindTerragrunt, "tg/live/dev/local"},
		{KindTerragrunt, "tg/live/dev/remote"},
		{KindTerragrunt, "tg/live/dev/subdir"},
		{KindTerragrunt, "tg/live/dev/tmpl"},
		{KindTerragrunt, "tg/live/prod/app"},
	}
	if got := idx.AllRoots(); !reflect.DeepEqual(got, want) {
		t.Errorf("AllRoots() = %v, want %v", got, want)
	}
}

// A commit that deletes a module and the call to it: the module's files
// map to the root that called it in the last commit, so the drop shows
// once, on that root.
func TestDeletedModuleMapsToItsFormerCaller(t *testing.T) {
	base := writeTree(t, map[string]string{
		"stacks/app/main.tf":    "module \"cache\" {\n  source = \"../../modules/cache\"\n}\n",
		"modules/cache/main.tf": "resource \"aws_elasticache_cluster\" \"c\" {}\n",
	})
	staged := writeTree(t, map[string]string{
		"stacks/app/main.tf": "resource \"aws_sqs_queue\" \"q\" {}\n",
	})
	idx, err := Scan(staged)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := idx.RootsForFiles([]string{"stacks/app/main.tf", "modules/cache/main.tf"}, Options{BaseTree: base})
	if want := []Root{{KindTerraform, "stacks/app"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A unit with a terraform.source and its own .tf calling "./sub":
// Terragrunt copies the unit over the module, so the call also reads the
// module's sub/. That folder is the unit's, not a root of its own, and a
// change in it prices the unit.
func TestUnitOwnTFCallReachesTheModuleFolder(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"modules/app/main.tf":     "resource \"aws_sqs_queue\" \"q\" {}\n",
		"modules/app/sub/main.tf": "resource \"aws_sqs_queue\" \"s\" {}\n",
		"modules/other/main.tf":   "resource \"aws_sqs_queue\" \"o\" {}\n",
		"live/app/terragrunt.hcl": "terraform {\n  source = \"../../modules/app\"\n}\n",
		"live/app/own.tf":         "module \"sub\" {\n  source = \"./sub\"\n}\n",
	})
	idx, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []Root{
		{KindTerragrunt, "live/app"},
		{KindTerraform, "modules/other"},
	}
	if got := idx.AllRoots(); !reflect.DeepEqual(got, want) {
		t.Errorf("AllRoots() = %v, want %v", got, want)
	}
	got, _ := idx.RootsForFiles([]string{"modules/app/sub/main.tf"}, Options{})
	if want := []Root{{KindTerragrunt, "live/app"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("RootsForFiles(modules/app/sub/main.tf) = %v, want %v", got, want)
	}
}
