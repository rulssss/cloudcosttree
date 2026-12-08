package iam

import (
	"os"
	"path/filepath"
	"testing"
)

// An aws_instance with no instance profile (directly or through a launch
// template) doesn't need iam:PassRole: AWS asks for it only to launch an
// instance with a role. Found running IAM Access Analyzer on the policies
// generated for the examples: PASS_ROLE_WITH_STAR_IN_RESOURCE on stacks
// that pass no role at all. Every input format must agree, and a scan that
// can't see the attributes must keep the permission.
func TestPassRoleOnlyWhenInstanceGetsARole(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	hclDir := filepath.Dir(write("hcl/main.tf", `
resource "aws_instance" "plain" {
  ami           = "ami-123"
  instance_type = "t3.micro"
}
resource "aws_instance" "with_profile" {
  ami                  = "ami-123"
  instance_type        = "t3.micro"
  iam_instance_profile = aws_iam_instance_profile.p.name
}
resource "aws_instance" "with_template" {
  launch_template {
    id = aws_launch_template.t.id
  }
}
resource "aws_instance" "explicit_null" {
  ami                  = "ami-123"
  iam_instance_profile = null
}
`))
	plan := write("plan.json", `{"format_version":"1.2","resource_changes":[
  {"address":"aws_instance.plain","type":"aws_instance","name":"plain","change":{"actions":["create"],
    "after":{"ami":"ami-123","iam_instance_profile":null,"launch_template":[]},"after_unknown":{"id":true,"arn":true}}},
  {"address":"aws_instance.computed","type":"aws_instance","name":"computed","change":{"actions":["create"],
    "after":{"ami":"ami-123"},"after_unknown":{"iam_instance_profile":true}}}
]}`)
	state := write("terraform.tfstate", `{"version":4,"resources":[
  {"mode":"managed","type":"aws_instance","name":"plain","instances":[{"attributes":{"id":"i-1","iam_instance_profile":"","launch_template":[]}}]},
  {"mode":"managed","type":"aws_instance","name":"with_profile","instances":[{"attributes":{"id":"i-2","iam_instance_profile":"web"}}]}
]}`)
	cfn := write("template.json", `{"Resources":{
  "Plain":{"Type":"AWS::EC2::Instance","Properties":{"ImageId":"ami-123"}},
  "WithProfile":{"Type":"AWS::EC2::Instance","Properties":{"ImageId":"ami-123","IamInstanceProfile":{"Ref":"Profile"}}}
}}`)
	pulumi := write("stack.json", `{"deployment":{"resources":[
  {"urn":"urn:pulumi:dev::p::aws:ec2/instance:Instance::plain","custom":true,"type":"aws:ec2/instance:Instance","inputs":{"ami":"ami-123"}},
  {"urn":"urn:pulumi:dev::p::aws:ec2/instance:Instance::withTemplate","custom":true,"type":"aws:ec2/instance:Instance","inputs":{"launchTemplate":{"id":"lt-1"}}}
]}}`)

	scans := map[string]func() (ScanResult, error){
		"hcl":            func() (ScanResult, error) { return ScanTerraformHCL(hclDir) },
		"plan":           func() (ScanResult, error) { return ScanTerraformPlan(plan) },
		"state":          func() (ScanResult, error) { return ScanTerraformState(state) },
		"cloudformation": func() (ScanResult, error) { return ScanCloudFormation(cfn) },
		"pulumi":         func() (ScanResult, error) { return ScanPulumi(pulumi) },
	}
	want := map[string]map[string]bool{ // format -> instance name -> needs PassRole
		"hcl":            {"plain": false, "with_profile": true, "with_template": true, "explicit_null": false},
		"plan":           {"plain": false, "computed": true},
		"state":          {"plain": false, "with_profile": true},
		"cloudformation": {"Plain": false, "WithProfile": true},
		"pulumi":         {"plain": false, "withTemplate": true},
	}

	for format, scan := range scans {
		res, err := scan()
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		got := map[string]bool{}
		for _, ia := range LookupInstances(res.Instances).PerInstance {
			got[ia.Instance.Name] = contains(ia.Actions, "iam:PassRole")
		}
		for name, needs := range want[format] {
			has, ok := got[name]
			if !ok {
				t.Errorf("%s: instance %q not scanned (got %v)", format, name, got)
				continue
			}
			if has != needs {
				t.Errorf("%s: %q has iam:PassRole = %v, want %v", format, name, has, needs)
			}
		}
	}

	// No attribute information at all (the type-only Lookup path): keep it.
	if r := Lookup(map[string]Action{"aws_instance": ActionCreate}); !contains(r.Actions, "iam:PassRole") {
		t.Error("Lookup without attributes dropped iam:PassRole")
	}
}
