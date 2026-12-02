package priceoverrides

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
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
