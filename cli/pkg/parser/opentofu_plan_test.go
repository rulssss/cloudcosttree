package parser

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestOpenTofuPlanJSONMatchesTerraform pins that `tofu show -json` and
// `terraform show -json` of the same configuration (testdata/opentofu/
// main.tf.txt, planned credential-free by OpenTofu 1.13.11 and Terraform
// 1.15.6) build the same infrastructure. Both use plan format_version
// 1.2; OpenTofu leaves out "applyable"/"complete", which nothing here
// reads.
func TestOpenTofuPlanJSONMatchesTerraform(t *testing.T) {
	load := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata", "opentofu", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	tfBuilt, err := buildTerraformInfrastructure(load("terraform-1.15.6-plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	tofuBuilt, err := buildTerraformInfrastructure(load("tofu-1.13.11-plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	tf, err := finalizeInfrastructure(tfBuilt)
	if err != nil {
		t.Fatal(err)
	}
	tofu, err := finalizeInfrastructure(tofuBuilt)
	if err != nil {
		t.Fatal(err)
	}

	if len(tofu.Resources) != 10 {
		t.Fatalf("tofu plan: %d top-level resources, want 10", len(tofu.Resources))
	}
	if !reflect.DeepEqual(tf.Resources, tofu.Resources) {
		t.Fatalf("tofu and terraform plans built different resources:\nterraform: %+v\ntofu:      %+v", tf.Resources, tofu.Resources)
	}
	if tf.Provider != tofu.Provider {
		t.Fatalf("provider: terraform %q, tofu %q", tf.Provider, tofu.Provider)
	}
}
