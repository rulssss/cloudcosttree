package usagefile

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadListsUnknownFields(t *testing.T) {
	for name, tc := range map[string]struct {
		yaml string
		want []string
	}{
		"right":      {"version: \"1.0\"\nresources:\n  q:\n    monthly_requests: 5\n    scan_intended: true\n", nil},
		"empty":      {"", nil},
		"null entry": {"resources:\n  q:\n", nil},
		"misspelled": {"resources:\n  q:\n    monthly_request: 5\n  a:\n    Monthly_GB: 1\n    monthly_gb: 1\n", []string{"a: Monthly_GB", "q: monthly_request"}},
		"top level":  {"resource:\n  q:\n    monthly_requests: 5\n", []string{"resource"}},
	} {
		path := filepath.Join(t.TempDir(), "u.yaml")
		if err := os.WriteFile(path, []byte(tc.yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		f, err := Load(path)
		if err != nil || !reflect.DeepEqual(f.UnknownFields, tc.want) {
			t.Errorf("%s: %q, %v; want %q", name, f.UnknownFields, err, tc.want)
		}
	}
}
