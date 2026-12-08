package app

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

// captureStderr redirects os.Stderr for the duration of fn and returns
// everything written to it. Several gates in gates.go print directly
// to os.Stderr via fmt.Fprintln/printNotice rather than taking an io.Writer,
// so this is the only way to assert on their output.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stderr = w
	defer func() { os.Stderr = orig }()

	fn()

	w.Close()
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	return buf.String()
}

// TestWriteWhatIfChangesWritesOnFree: --write-changes is free. With no paid
// edition active, the simulated change is written to a new directory.
func TestWriteWhatIfChangesWritesOnFree(t *testing.T) {
	withTempHome(t)
	setLicenseTier(t, false)

	srcDir := t.TempDir()
	configPath := filepath.Join(srcDir, "infra.yaml")
	const src = `name: write-free
provider: aws
region: us-east-1
resources:
  - type: ebs
    name: data
    volume_type: gp2
    size_gb: 100
`
	if err := os.WriteFile(configPath, []byte(src), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	outDir := filepath.Join(srcDir, "out")
	cfg := cliConfig{configPath: configPath, writeChangesPath: outDir}
	changes := []tree.TargetChange{{Target: "data", Flags: map[string]string{"volume-type": "gp3"}}}
	stderr := captureStderr(t, func() {
		writeWhatIfChanges(cfg, changes, model.Infrastructure{
			Name: "write-free", Provider: "aws", Region: "us-east-1",
			Resources: []model.Resource{{Type: "ebs", Name: "data", VolumeType: "gp3", SizeGB: 100}},
		}, model.Infrastructure{
			Name: "write-free", Provider: "aws", Region: "us-east-1",
			Resources: []model.Resource{{Type: "ebs", Name: "data", VolumeType: "gp3", SizeGB: 100}},
		})
	})
	data, err := os.ReadFile(filepath.Join(outDir, "infra_cct.yaml"))
	if err != nil {
		t.Fatalf("expected a written file (stderr: %q): %v", stderr, err)
	}
	if !strings.Contains(string(data), "gp3") {
		t.Errorf("written file = %q, want the patched gp3 value", data)
	}
	if strings.Contains(stderr, "Roots") {
		t.Errorf("stderr = %q, want no Roots gate", stderr)
	}
}
