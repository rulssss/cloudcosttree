package usagefile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Found with the FinanzasRosa examples: "no traffic" couldn't be declared,
// because 0 decodes the same as a missing field and fell back to the
// assumed default volume.
func TestExplicitZeroMeansNoTraffic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.yaml")
	body := `version: "1.0"
resources:
  idle_fn:
    monthly_invocations: 0
  idle_table:
    monthly_dynamo_read_request_units: 0
    monthly_dynamo_write_request_units: 0
  busy_fn:
    monthly_invocations: 1000
  half_table:
    monthly_dynamo_read_request_units: 0
    monthly_dynamo_write_request_units: 50
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{"idle_fn": true, "idle_table": true, "busy_fn": false, "half_table": false} {
		if got := f.Resources[key].ZeroTraffic; got != want {
			t.Errorf("%s: ZeroTraffic = %v, want %v", key, got, want)
		}
	}
	out := Apply(model.Infrastructure{Resources: []model.Resource{{Type: "lambda_function", Name: "idle_fn"}}}, f)
	if !out.Resources[0].DeclaredZeroUsage {
		t.Error("Apply: idle_fn should carry DeclaredZeroUsage")
	}
}
