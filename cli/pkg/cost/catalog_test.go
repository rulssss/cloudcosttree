package cost

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func minimalRegionalFixture(t *testing.T, path string) {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1", "last_updated": "2026-01-01T00:00:00Z"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"s3_bucket": 0.01}
    }
  }
}`
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
}

func TestLoadCatalogFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prices.json")
	minimalRegionalFixture(t, path)

	file, err := LoadCatalogFile(path)
	if err != nil {
		t.Fatalf("LoadCatalogFile: %v", err)
	}
	if file.Metadata.Region != "us-east-1" {
		t.Errorf("Metadata.Region = %q, want us-east-1", file.Metadata.Region)
	}
	if _, ok := file.Regions["us-east-1"]; !ok {
		t.Error("Regions[us-east-1] missing")
	}
}

func TestLoadCatalogFileMissingFile(t *testing.T) {
	_, err := LoadCatalogFile(filepath.Join(t.TempDir(), "does-not-exist.json"))
	if err == nil {
		t.Fatal("LoadCatalogFile() = nil error, want an error for a missing file")
	}
}

func TestLoadCatalogFileInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	_, err := LoadCatalogFile(path)
	if err == nil {
		t.Fatal("LoadCatalogFile() = nil error, want an error for malformed JSON")
	}
}

func TestWriteCatalogFileThenLoadCatalogFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "prices.json")
	file := PriceCatalogFile{
		Metadata:  PriceCatalogMetadata{Region: "us-west-2"},
		EC2Hourly: map[string]float64{"t3.micro": 0.0104},
	}

	if err := WriteCatalogFile(path, file); err != nil {
		t.Fatalf("WriteCatalogFile: %v", err)
	}

	got, err := LoadCatalogFile(path)
	if err != nil {
		t.Fatalf("LoadCatalogFile after write: %v", err)
	}
	if got.Metadata.Region != "us-west-2" {
		t.Errorf("round-tripped Metadata.Region = %q, want us-west-2", got.Metadata.Region)
	}
	if got.EC2Hourly["t3.micro"] != 0.0104 {
		t.Errorf("round-tripped EC2Hourly[t3.micro] = %v, want 0.0104", got.EC2Hourly["t3.micro"])
	}
}

func TestWriteCatalogFileOverwritesExisting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := WriteCatalogFile(path, PriceCatalogFile{Metadata: PriceCatalogMetadata{Region: "first"}}); err != nil {
		t.Fatalf("first WriteCatalogFile: %v", err)
	}
	if err := WriteCatalogFile(path, PriceCatalogFile{Metadata: PriceCatalogMetadata{Region: "second"}}); err != nil {
		t.Fatalf("second WriteCatalogFile: %v", err)
	}

	got, err := LoadCatalogFile(path)
	if err != nil {
		t.Fatalf("LoadCatalogFile: %v", err)
	}
	if got.Metadata.Region != "second" {
		t.Errorf("Metadata.Region = %q, want second (overwrite must win, not append)", got.Metadata.Region)
	}
}

func TestLoadMetadataTolerantOfInvalidPriceMaps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prices.json")
	// No ec2_hourly/ebs_monthly_per_gb/etc at all -- would fail
	// LoadPriceCatalogForRegion's validation, but LoadMetadata should still
	// succeed since it only reads the metadata section.
	const fixture = `{"metadata": {"region": "eu-west-1", "updated": "2026-01-15"}}`
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	meta, err := LoadMetadata(path)
	if err != nil {
		t.Fatalf("LoadMetadata: %v", err)
	}
	if meta.Region != "eu-west-1" {
		t.Errorf("meta.Region = %q, want eu-west-1", meta.Region)
	}
}

func TestLoadMetadataMissingFile(t *testing.T) {
	_, err := LoadMetadata(filepath.Join(t.TempDir(), "missing.json"))
	if err == nil {
		t.Fatal("LoadMetadata() = nil error, want an error for a missing file")
	}
}

func TestCatalogAgePrefersLastUpdatedRFC3339(t *testing.T) {
	updated := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	age, err := CatalogAge(PriceCatalogMetadata{LastUpdated: updated, Updated: "2000-01-01"})
	if err != nil {
		t.Fatalf("CatalogAge: %v", err)
	}
	if age < 2*time.Hour || age > 2*time.Hour+time.Minute {
		t.Errorf("age = %v, want ~2h (LastUpdated should take priority over legacy Updated)", age)
	}
}

func TestCatalogAgeFallsBackToLegacyUpdated(t *testing.T) {
	// "Updated" is date-only (no time-of-day), so comparing against a 1-day
	// offset would be flaky depending on what time of day the test runs (the
	// lost time-of-day can shift the result by up to ~24h either way). Using
	// a 10-day offset keeps that same absolute slop while making it a small
	// fraction of the expected window, so the bounds below can't flake.
	tenDaysAgo := time.Now().Add(-10 * 24 * time.Hour).Format("2006-01-02")
	age, err := CatalogAge(PriceCatalogMetadata{Updated: tenDaysAgo})
	if err != nil {
		t.Fatalf("CatalogAge: %v", err)
	}
	if age < 8*24*time.Hour || age > 12*24*time.Hour {
		t.Errorf("age = %v, want between 8 and 12 days", age)
	}
}

func TestCatalogAgeNeitherFieldSet(t *testing.T) {
	_, err := CatalogAge(PriceCatalogMetadata{})
	if err == nil {
		t.Fatal("CatalogAge() = nil error, want an error when neither last_updated nor updated is set")
	}
}

func TestCatalogAgeMalformedLastUpdated(t *testing.T) {
	_, err := CatalogAge(PriceCatalogMetadata{LastUpdated: "not-a-timestamp"})
	if err == nil {
		t.Fatal("CatalogAge() = nil error, want an error for a malformed last_updated")
	}
}

func TestCatalogAgeMalformedLegacyUpdated(t *testing.T) {
	_, err := CatalogAge(PriceCatalogMetadata{Updated: "01/15/2026"})
	if err == nil {
		t.Fatal("CatalogAge() = nil error, want an error for a malformed updated date")
	}
}

func TestLoadPriceCatalogForRegionUnknownRegionErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prices.json")
	minimalRegionalFixture(t, path)

	_, err := LoadPriceCatalogForRegion(path, "ap-southeast-1")
	if err == nil {
		t.Fatal("LoadPriceCatalogForRegion() = nil error, want an error for a region absent from the catalog")
	}
}

func TestLoadPriceCatalogForRegionEmptyFallsBackToMetadataRegion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prices.json")
	minimalRegionalFixture(t, path)

	// "" should fall back to the catalog's own declared metadata.region
	// (us-east-1 in the fixture), not silently build an all-zero catalog.
	catalog, err := LoadPriceCatalogForRegion(path, "")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	if _, ok := catalog.ec2HourlyUSD["t3.micro"]; !ok {
		t.Error("catalog built with empty region arg didn't pick up metadata.region's prices")
	}
}

func TestLoadPriceCatalogDefaultsToNoRegion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prices.json")
	minimalRegionalFixture(t, path)

	catalog, err := LoadPriceCatalog(path)
	if err != nil {
		t.Fatalf("LoadPriceCatalog: %v", err)
	}
	if catalog == nil {
		t.Fatal("LoadPriceCatalog() = nil catalog")
	}
}

func TestBuildCatalogMissingRequiredMapsErrors(t *testing.T) {
	cases := []struct {
		name     string
		regional RegionalPrices
	}{
		{"missing ec2_hourly", RegionalPrices{EBSMonthlyPerGB: m(), S3MonthlyPerGB: m(), EFSMonthlyPerGB: m(), ResourceHourly: m()}},
		{"missing ebs_monthly_per_gb", RegionalPrices{EC2Hourly: m(), S3MonthlyPerGB: m(), EFSMonthlyPerGB: m(), ResourceHourly: m()}},
		{"missing s3_monthly_per_gb", RegionalPrices{EC2Hourly: m(), EBSMonthlyPerGB: m(), EFSMonthlyPerGB: m(), ResourceHourly: m()}},
		{"missing efs_monthly_per_gb", RegionalPrices{EC2Hourly: m(), EBSMonthlyPerGB: m(), S3MonthlyPerGB: m(), ResourceHourly: m()}},
		{"missing resource_hourly", RegionalPrices{EC2Hourly: m(), EBSMonthlyPerGB: m(), S3MonthlyPerGB: m(), EFSMonthlyPerGB: m()}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := buildCatalog("test.json", tc.regional); err == nil {
				t.Errorf("buildCatalog() = nil error, want an error for %s", tc.name)
			}
		})
	}
}

func m() map[string]float64 { return map[string]float64{"x": 1} }

func TestBuildCatalogDefaultsMultiAZMultiplierAndOSMultiplier(t *testing.T) {
	regional := RegionalPrices{
		EC2Hourly: m(), EBSMonthlyPerGB: m(), S3MonthlyPerGB: m(), EFSMonthlyPerGB: m(), ResourceHourly: m(),
		// MultiAZMultiplier and OSHourlyMultiplier deliberately left zero-value.
	}
	catalog, err := buildCatalog("test.json", regional)
	if err != nil {
		t.Fatalf("buildCatalog: %v", err)
	}
	if catalog.multiAZMultiplier != 1 {
		t.Errorf("multiAZMultiplier = %v, want 1 (default when catalog omits it)", catalog.multiAZMultiplier)
	}
	if catalog.osHourlyMultiplier["linux"] != 1 {
		t.Errorf("osHourlyMultiplier[linux] = %v, want 1 (default when catalog omits it)", catalog.osHourlyMultiplier["linux"])
	}
}

func TestBuildCatalogNormalizesKeysAndUnavailableSet(t *testing.T) {
	regional := RegionalPrices{
		EC2Hourly:                map[string]float64{"  T3.MICRO  ": 0.0104},
		EBSMonthlyPerGB:          m(),
		S3MonthlyPerGB:           m(),
		EFSMonthlyPerGB:          m(),
		ResourceHourly:           m(),
		UnavailableResourceTypes: []string{"  Managed_Grafana  "},
	}
	catalog, err := buildCatalog("test.json", regional)
	if err != nil {
		t.Fatalf("buildCatalog: %v", err)
	}
	if _, ok := catalog.ec2HourlyUSD["t3.micro"]; !ok {
		t.Error("ec2HourlyUSD key not normalized to lowercase/trimmed")
	}
	if !catalog.unavailableResourceTypes["managed_grafana"] {
		t.Error("unavailableResourceTypes not normalized to lowercase/trimmed")
	}
}

func TestFileExists(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "here.json")
	if err := os.WriteFile(existing, []byte("{}"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	if !fileExists(existing) {
		t.Error("fileExists() = false for a file that exists")
	}
	if fileExists(filepath.Join(dir, "missing.json")) {
		t.Error("fileExists() = true for a file that doesn't exist")
	}
}

func TestDefaultPricesPathFallsBackToHomeDirWhenNothingExists(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	home := t.TempDir()
	t.Setenv("HOME", home)

	got := DefaultPricesPath()
	want := filepath.Join(home, ".cloudcosttree", "prices.json")
	if got != want {
		t.Errorf("DefaultPricesPath() = %q, want %q when no data/prices.json exists anywhere", got, want)
	}
}

func TestDefaultPricesPathPrefersCwdDataDir(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatalf("mkdir data: %v", err)
	}
	cwdPrices := filepath.Join(dir, "data", "prices.json")
	if err := os.WriteFile(cwdPrices, []byte("{}"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	if got := DefaultPricesPath(); got != cwdPricesPath {
		t.Errorf("DefaultPricesPath() = %q, want %q (relative cwd path, since data/prices.json exists there)", got, cwdPricesPath)
	}
}
