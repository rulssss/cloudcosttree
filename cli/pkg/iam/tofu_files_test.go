package iam

import (
	"path/filepath"
	"slices"
	"testing"
)

// OpenTofu .tofu files: resources, attributes and local module calls in
// them are scanned, and a .tf file shadowed by a .tofu twin is not.
func TestScanTerraformHCLReadsTofuFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "main.tofu"), `
resource "aws_s3_bucket" "assets" { bucket = "assets" }
module "queue" { source = "./modules/queue" }
`)
	// Twin: OpenTofu reads db.tofu, not db.tf.
	writeFile(t, filepath.Join(dir, "db.tf"), `resource "aws_dynamodb_table" "terraform_only" { name = "x" }`)
	writeFile(t, filepath.Join(dir, "db.tofu"), `resource "aws_db_instance" "orders" { engine = "postgres" }`)
	writeFile(t, filepath.Join(dir, "modules/queue/main.tofu"), `resource "aws_sqs_queue" "jobs" { name = "jobs" }`)

	s, err := ScanTerraformHCL(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, i := range s.Instances {
		if !i.DataSource {
			got = append(got, i.Type+"."+i.Name)
		}
	}
	slices.Sort(got)
	want := []string{"aws_db_instance.orders", "aws_s3_bucket.assets", "aws_sqs_queue.jobs"}
	if !slices.Equal(got, want) {
		t.Fatalf("resources = %v, want %v", got, want)
	}
	for _, i := range s.Instances {
		if i.Type == "aws_db_instance" && i.Attrs["engine"] != "postgres" {
			t.Errorf("aws_db_instance attrs = %v, want engine=postgres from db.tofu", i.Attrs)
		}
	}
}
