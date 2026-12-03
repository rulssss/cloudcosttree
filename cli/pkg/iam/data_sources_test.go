package iam

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func dataSources(s ScanResult) []string {
	var out []string
	for _, i := range s.Instances {
		if i.DataSource {
			out = append(out, i.Type+"."+i.Name)
		}
	}
	slices.Sort(out)
	return out
}

// The bug found in the 2026-12-02 live test: a stack with data "aws_ami"
// got a deployer policy without ec2:DescribeImages.
func TestScanTerraformHCLReadsDataSources(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "main.tf"), `
data "aws_ami" "al2023" {
  most_recent = true
  owners      = ["amazon"]
}
data "aws_vpc" "main" { default = true }
resource "aws_vpc" "main" { cidr_block = "10.0.0.0/16" }
module "net" { source = "./net" }
`)
	writeFile(t, filepath.Join(dir, "net", "main.tf"), `data "aws_availability_zones" "all" {}`)

	s, err := ScanTerraformHCL(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"aws_ami.al2023", "aws_availability_zones.all", "aws_vpc.main"}
	if got := dataSources(s); !slices.Equal(got, want) {
		t.Fatalf("data sources = %v, want %v", got, want)
	}

	r := LookupInstances(s.Instances)
	for _, a := range []string{"ec2:DescribeImages", "ec2:DescribeAvailabilityZones", "ec2:DescribeVpcAttribute", "ec2:CreateVpc"} {
		if !slices.Contains(r.Actions, a) {
			t.Errorf("policy lacks %s", a)
		}
	}
	// The data source never pulls in the managed resource's write actions.
	for _, ia := range r.PerInstance {
		if ia.Instance.DataSource && slices.Contains(ia.Actions, "ec2:CreateVpc") {
			t.Errorf("data.%s got a write action: %v", ia.Instance.Type, ia.Actions)
		}
	}
}

func TestScanTerraformPlanReadsDataSourcesFromConfiguration(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "plan.json")
	writeFile(t, plan, `{
  "format_version": "1.2",
  "resource_changes": [],
  "configuration": {
    "root_module": {
      "resources": [
        {"address": "data.aws_ami.al2023", "mode": "data", "type": "aws_ami", "name": "al2023"},
        {"address": "aws_instance.web", "mode": "managed", "type": "aws_instance", "name": "web"}
      ],
      "module_calls": {
        "net": {"source": "./net", "module": {"resources": [
          {"address": "data.aws_region.current", "mode": "data", "type": "aws_region", "name": "current"}
        ]}}
      }
    }
  }
}`)
	s, err := ScanTerraformPlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"aws_ami.al2023", "aws_region.current"}
	if got := dataSources(s); !slices.Equal(got, want) {
		t.Fatalf("data sources = %v, want %v", got, want)
	}
}

func TestScanTerraformStateReadsDataSources(t *testing.T) {
	dir := t.TempDir()
	raw := filepath.Join(dir, "terraform.tfstate")
	writeFile(t, raw, `{"version": 4, "resources": [
  {"mode": "data", "type": "aws_ami", "name": "al2023", "instances": [{"attributes": {"id": "ami-1"}}]},
  {"mode": "managed", "type": "aws_instance", "name": "web", "instances": [{"attributes": {"id": "i-1"}}]}
]}`)
	s, err := ScanTerraformState(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := dataSources(s); !slices.Equal(got, []string{"aws_ami.al2023"}) {
		t.Fatalf("raw state data sources = %v", got)
	}

	show := filepath.Join(dir, "show.json")
	writeFile(t, show, `{"format_version": "1.0", "values": {"root_module": {"resources": [
  {"mode": "data", "type": "aws_ami", "name": "al2023", "values": {"id": "ami-1"}},
  {"mode": "managed", "type": "aws_instance", "name": "web", "values": {"id": "i-1"}}
]}}}`)
	s, err = ScanTerraformState(show)
	if err != nil {
		t.Fatal(err)
	}
	if got := dataSources(s); !slices.Equal(got, []string{"aws_ami.al2023"}) {
		t.Fatalf("show-json state data sources = %v", got)
	}
}

// A data source not in DataSourceMappings is reported, never guessed from
// the managed resource of the same name.
func TestUnknownDataSourceIsUnmapped(t *testing.T) {
	r := LookupInstances([]ResourceInstance{
		{Type: "aws_dynamodb_table", Name: "t", DataSource: true},
		{Type: "aws_region", Name: "current", DataSource: true},
	})
	if !slices.Equal(r.Unmapped, []string{"data.aws_dynamodb_table"}) {
		t.Fatalf("unmapped = %v", r.Unmapped)
	}
	if len(r.Actions) != 0 {
		t.Fatalf("actions = %v, want none (aws_region calls no API)", r.Actions)
	}
}

func TestDataSourceMappingsShape(t *testing.T) {
	if got := len(DataSourceMappings); got != 40 {
		t.Fatalf("DataSourceMappings has %d entries, want 40 (update this pin when adding verified entries)", got)
	}
	for name, e := range DataSourceMappings {
		if e.Source == "" {
			t.Errorf("%s: no provider source cited", name)
		}
		if !slices.IsSorted(e.Actions) {
			t.Errorf("%s: actions not sorted: %v", name, e.Actions)
		}
	}
}
