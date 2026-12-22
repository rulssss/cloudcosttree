package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A generate-prices run that fails (out of time) still writes every warning
// to the sidecar log, which update-prices.yml uploads.
func TestPrintGenerateWarningsWritesTheSidecarLog(t *testing.T) {
	prices := filepath.Join(t.TempDir(), "prices.json")
	warnings := make([]string, 12)
	for i := range warnings {
		warnings[i] = "us-east-1: ec2 c7i.large: context deadline exceeded"
	}
	printGenerateWarnings(prices, warnings)

	got, err := os.ReadFile(prices + ".warnings.log")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(got), "\n"); n != 12 {
		t.Errorf("log has %d lines, want all 12 warnings (the console shows only 10)", n)
	}
}
