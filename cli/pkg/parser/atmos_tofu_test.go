package parser

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const atmosYAMLBase = "components:\n  terraform:\n    base_path: \"components/terraform\"\n"

func TestLoadAtmosConfigReadsCommand(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "atmos.yaml"), atmosYAMLBase+"    command: \" tofu \"\n")
	cfg, err := loadAtmosConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TerraformCommand != "tofu" {
		t.Fatalf("TerraformCommand = %q, want tofu", cfg.TerraformCommand)
	}
}

func TestAtmosShowBinary(t *testing.T) {
	dir := fakePATH(t, "terraform", "tofu")
	root := t.TempDir()
	local := filepath.Join(root, "bin", "tofu")
	writeFile(t, local, "#!/bin/sh\n")
	if err := chmodExec(local); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		command, wantPath, wantName string
	}{
		{"", filepath.Join(dir, "terraform"), "terraform"},
		{"terraform", filepath.Join(dir, "terraform"), "terraform"},
		{"tofu", filepath.Join(dir, "tofu"), "tofu"},
		{"./bin/tofu", local, "tofu"},
		{local, local, "tofu"},
	} {
		got, err := atmosShowBinary(root, tc.command)
		if err != nil || got.Path != tc.wantPath || got.Name != tc.wantName {
			t.Errorf("atmosShowBinary(%q) = %+v, %v; want %s (%s)", tc.command, got, err, tc.wantPath, tc.wantName)
		}
	}
	if _, err := atmosShowBinary(root, "terragrunt-nope"); err == nil || !strings.Contains(err.Error(), "components.terraform.command") {
		t.Fatalf("want a clear error, got %v", err)
	}
}

func TestCollectAtmosPairsCarryCommand(t *testing.T) {
	var out map[string]atmosDescribeStackEntry
	raw := `{"dev":{"components":{"terraform":{"web":{"command":"tofu","vars":{}},"db":{"vars":{}}}}}}`
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	pairs := collectAtmosStackComponentsFromDescribe(out)
	got := map[string]string{}
	for _, p := range pairs {
		got[p.Component] = p.Command
	}
	if got["web"] != "tofu" || got["db"] != "" {
		t.Fatalf("commands = %v", got)
	}
}

func TestLoadAtmosRejectsInvalidTFBinary(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "atmos.yaml"), atmosYAMLBase)
	fakePATH(t, "terraform")
	t.Setenv(TFBinaryEnv, "tofuu")
	_, err := loadAtmosInfrastructure(root)
	if err == nil || !strings.Contains(err.Error(), TFBinaryEnv+"=tofuu") {
		t.Fatalf("want the invalid-variable error, got %v", err)
	}
}

// copyAtmosExample copies examples/atmos/basic into a temp dir and turns
// the webapp component's main.tf into main.tofu.
func copyAtmosExample(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "..", "examples", "atmos", "basic")
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(dst, "components", "terraform", "webapp")
	if err := os.Rename(filepath.Join(web, "main.tf"), filepath.Join(web, "main.tofu")); err != nil {
		t.Fatal(err)
	}
	return dst
}

// The static scan runs neither terraform nor tofu, so a binary that can't
// plan a .tofu component must not stop it: the load falls back to static
// instead of failing.
func TestLoadAtmosStaticFallbackIgnoresTFBinary(t *testing.T) {
	t.Setenv(atmosCommandEnv, "")
	cases := map[string][]string{
		"no binaries at all":               nil,
		"atmos + only terraform (.tofu)":   {"atmos", "terraform"},
		"only terraform, no atmos (.tofu)": {"terraform"},
	}
	for name, bins := range cases {
		t.Run(name, func(t *testing.T) {
			root := copyAtmosExample(t)
			fakePATH(t, bins...)
			infra, err := loadAtmosInfrastructure(root)
			if err != nil {
				t.Fatalf("want the static fallback, got %v", err)
			}
			found := false
			for _, r := range infra.Resources {
				if r.Type == "ec2" {
					found = true
				}
			}
			if !found {
				t.Fatalf("the .tofu component was not scanned: %d resources", len(infra.Resources))
			}
		})
	}
}

func TestAtmosPairBinary(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "atmos.yaml"), atmosYAMLBase)
	tfDir := filepath.Join(root, "components", "terraform", "web")
	tofuDir := filepath.Join(root, "components", "terraform", "network", "vpc")
	writeFile(t, filepath.Join(tfDir, "main.tf"), "")
	writeFile(t, filepath.Join(tofuDir, "main.tofu"), "")
	pair := func(command string) atmosStackComponent {
		return atmosStackComponent{Stack: "dev", Component: "x", Command: command}
	}

	for _, tc := range []struct {
		name         string
		bins         []string
		env, tfEnv   string
		cfg          atmosConfig
		command      string
		dir          string
		wantOverride string // binary base name, "" for none
		wantBin      string
		wantErr      string
	}{
		{name: "default, only tofu installed", bins: []string{"tofu"}, command: "terraform", dir: tfDir, wantOverride: "tofu", wantBin: "tofu"},
		{name: "default, both installed: terraform", bins: []string{"terraform", "tofu"}, command: "terraform", dir: tfDir, wantOverride: "terraform", wantBin: "terraform"},
		{name: "default, both, a .tofu component: tofu for it only", bins: []string{"terraform", "tofu"}, command: "terraform", dir: tofuDir, wantOverride: "tofu", wantBin: "tofu"},
		{name: "default, only terraform, a .tofu component: needs OpenTofu", bins: []string{"terraform"}, command: "terraform", dir: tofuDir, wantErr: "needs OpenTofu"},
		{name: "CLOUDCOSTTREE_TF_BINARY=tofu", bins: []string{"terraform", "tofu"}, tfEnv: "tofu", command: "terraform", dir: tfDir, wantOverride: "tofu", wantBin: "tofu"},
		{name: "a configured command (atmos.d, import, stack) wins", bins: []string{"terraform", "tofu"}, command: "tofu", dir: tfDir, wantBin: "tofu"},
		{name: "configured, even with CLOUDCOSTTREE_TF_BINARY", bins: []string{"terraform", "tofu"}, tfEnv: "terraform", command: "tofu", dir: tfDir, wantBin: "tofu"},
		{name: "old atmos (no command reported): atmos.yaml's", bins: []string{"terraform", "tofu"}, cfg: atmosConfig{TerraformCommand: "tofu"}, dir: tfDir, wantBin: "tofu"},
		{name: "ATMOS_COMPONENTS_TERRAFORM_COMMAND: Atmos decides", bins: []string{"terraform", "tofu"}, env: "tofu", dir: tofuDir, wantBin: "tofu"},
		{name: "nothing installed", bins: nil, command: "terraform", dir: tfDir, wantErr: "neither"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakePATH(t, tc.bins...)
			t.Setenv(atmosCommandEnv, tc.env)
			t.Setenv(TFBinaryEnv, tc.tfEnv)
			override, bin, err := atmosPairBinary(root, tc.cfg, pair(tc.command), tc.dir)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("want %q error, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := filepath.Base(override); (tc.wantOverride == "" && override != "") || (tc.wantOverride != "" && got != tc.wantOverride) {
				t.Errorf("override = %q, want %q", override, tc.wantOverride)
			}
			if bin.Name != tc.wantBin {
				t.Errorf("bin = %+v, want %s", bin, tc.wantBin)
			}
		})
	}
}
