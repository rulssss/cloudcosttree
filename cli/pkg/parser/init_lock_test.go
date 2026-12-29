package parser

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

// Two inits at once break Terraform's shared provider cache.
func TestTerraformInitsRunOneAtATime(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in terraform is a shell script")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "terraform")
	// mkdir fails when another run is between its mkdir and its rmdir.
	script := "#!/bin/sh\nmkdir '" + dir + "/busy' || exit 1\nsleep 0.05\nrmdir '" + dir + "/busy'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := runTerraformCommand(dir, TFBinary{Name: "terraform", Path: bin}, "init"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}
