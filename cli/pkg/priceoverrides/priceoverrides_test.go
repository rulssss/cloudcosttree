package priceoverrides

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func writeFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "discounts.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestLoadValidFile(t *testing.T) {
	path := writeFile(t, `
version: "1.0"
overrides:
  - service: ec2
    discount_percent: 10
  - service: rds
    region: us-east-1
    discount_percent: 15
`)
	f, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(f.Overrides) != 2 {
		t.Fatalf("len(Overrides) = %d, want 2", len(f.Overrides))
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "does-not-exist.yaml"))
	if err == nil {
		t.Fatal("expected an error for a missing file, got nil")
	}
}

func TestLoadMalformedYAML(t *testing.T) {
	path := writeFile(t, "overrides: [this is not: valid: yaml")
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected an error for malformed YAML, got nil")
	}
}

func TestLoadEmptyFile(t *testing.T) {
	path := writeFile(t, "")
	f, err := Load(path)
	if err != nil {
		t.Fatalf("Load(empty file): %v", err)
	}
	if len(f.Overrides) != 0 {
		t.Errorf("len(Overrides) = %d, want 0", len(f.Overrides))
	}
}

func TestLoadRejectsMissingService(t *testing.T) {
	path := writeFile(t, `
overrides:
  - discount_percent: 10
`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected an error for an entry with no service, got nil")
	}
}

func TestLoadRejectsInvalidDiscountPercent(t *testing.T) {
	cases := []float64{0, -5, 100.01, 250}
	for _, pct := range cases {
		t.Run("", func(t *testing.T) {
			path := writeFile(t, fmt.Sprintf(`
overrides:
  - service: ec2
    discount_percent: %v
`, pct))
			_, err := Load(path)
			if err == nil {
				t.Fatalf("expected an error for discount_percent=%v, got nil", pct)
			}
		})
	}
}

func TestLoadAcceptsBoundaryDiscountPercent(t *testing.T) {
	for _, pct := range []float64{0.01, 100} {
		path := writeFile(t, fmt.Sprintf(`
overrides:
  - service: ec2
    discount_percent: %v
`, pct))
		if _, err := Load(path); err != nil {
			t.Errorf("Load(discount_percent=%v): unexpected error: %v", pct, err)
		}
	}
}

func TestResolveForRegion(t *testing.T) {
	f := File{Overrides: []Override{
		{Service: "ec2", DiscountPercent: 10},                      // any region
		{Service: "rds", Region: "us-east-1", DiscountPercent: 15}, // region-specific
		{Service: "rds", Region: "eu-west-1", DiscountPercent: 5},  // different region
		{Service: "ebs", DiscountPercent: 20},                      // any region
		{Service: "ebs", Region: "us-east-1", DiscountPercent: 25}, // region-specific override
	}}

	got := f.ResolveForRegion("us-east-1")

	if got["ec2"] != 0.10 {
		t.Errorf(`got["ec2"] = %v, want 0.10`, got["ec2"])
	}
	if got["rds"] != 0.15 {
		t.Errorf(`got["rds"] = %v, want 0.15 (region-specific entry for us-east-1)`, got["rds"])
	}
	if got["ebs"] != 0.25 {
		t.Errorf(`got["ebs"] = %v, want 0.25 (region-specific entry must win over the any-region one)`, got["ebs"])
	}
}

func TestResolveForRegionNoMatchingRegionEntry(t *testing.T) {
	f := File{Overrides: []Override{
		{Service: "rds", Region: "eu-west-1", DiscountPercent: 5},
	}}
	got := f.ResolveForRegion("us-east-1")
	if _, ok := got["rds"]; ok {
		t.Error(`got["rds"] should be absent — the only entry is scoped to a different region`)
	}
}

func TestResolveForRegionIsCaseInsensitive(t *testing.T) {
	f := File{Overrides: []Override{
		{Service: "EC2", Region: "US-EAST-1", DiscountPercent: 10},
	}}
	got := f.ResolveForRegion("us-east-1")
	if got["ec2"] != 0.10 {
		t.Errorf(`got["ec2"] = %v, want 0.10`, got["ec2"])
	}
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	for body, want := range map[string]string{
		"overrides:\n  - service: ec2\n    regoin: eu-west-1\n    discount_percent: 10\n":                                             `entry 1: unknown key "regoin"`,
		"overrides:\n  - service: ec2\n    discount_percent: 10\n  - service: rds\n    Region: eu-west-1\n    discount_percent: 10\n": `entry 2: unknown key "Region"`,
		"override:\n  - service: ec2\n    discount_percent: 10\n":                                                                     `unknown key "override"`,
	} {
		if _, err := Load(writeFile(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Load(%q) = %v, want %s", body, err, want)
		}
	}
	// A YAML merge only brings the keys it holds.
	merged := "overrides:\n  - &base\n    service: ec2\n    discount_percent: 10\n  - <<: *base\n    region: eu-west-1\n"
	if f, err := Load(writeFile(t, merged)); err != nil || f.Overrides[1].DiscountPercent != 10 {
		t.Errorf("Load(merge key) = %+v, %v", f, err)
	}
}

func TestUnused(t *testing.T) {
	f := File{Overrides: []Override{
		{Service: "EC22", DiscountPercent: 10},
		{Service: "ec2", DiscountPercent: 10},
		{Service: "ec2", Region: "us-esat-1", DiscountPercent: 10},
		{Service: "ec2", Region: "US-EAST-1", DiscountPercent: 10},
		{Service: "rds", Region: "eu-west-1", DiscountPercent: 10},
	}}
	infra := model.Infrastructure{Resources: []model.Resource{
		{Type: "vpc", Children: []model.Resource{{Type: "ec2"}}},
		{Type: "rds", Region: "eu-west-1"},
	}}
	services, regions := f.Unused("us-east-1", infra)
	if !slices.Equal(services, []string{"ec22"}) || !slices.Equal(regions, []string{"ec2 (us-esat-1)"}) {
		t.Errorf("services %v, regions %v", services, regions)
	}
	// The infrastructure's own region wins over the catalog's default.
	infra.Region = "eu-west-1"
	if _, regions = f.Unused("us-east-1", infra); len(regions) != 2 {
		t.Errorf("regions = %v, want us-east-1 too", regions)
	}
}

// An infrastructure that doesn't say its region is priced at the catalog's
// default one, so that region's discounts are its own.
func TestApplyWithoutRegion(t *testing.T) {
	const prices = "../../../data/prices.json"
	catalogs, err := cost.LoadPriceCatalogsForRegions(prices, []string{"eu-west-1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	r := model.Resource{Type: "ec2", InstanceType: "m5.large"}
	list, _ := catalogs[""].HourlyRate(r)
	other, _ := catalogs["eu-west-1"].HourlyRate(r)
	path := writeFile(t, "overrides:\n  - service: ec2\n    region: "+catalogs[""].Region()+"\n    discount_percent: 50\n")
	if err := Apply(path, catalogs); err != nil {
		t.Fatal(err)
	}
	if got, _ := catalogs[""].HourlyRate(r); got != list/2 {
		t.Errorf("default region: %v, want half of %v", got, list)
	}
	if got, _ := catalogs["eu-west-1"].HourlyRate(r); got != other {
		t.Errorf("eu-west-1: %v, want %v", got, other)
	}
	if err := Apply("", nil); err != nil {
		t.Errorf("no file: %v", err)
	}
}
