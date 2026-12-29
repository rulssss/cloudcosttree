package parser

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
)

// TFBinaryEnv names the binary that plans a .tf directory: "terraform",
// "tofu", or a path to either. Unset, the binary is picked by
// ResolveTFBinary's rules.
const TFBinaryEnv = "CLOUDCOSTTREE_TF_BINARY"

// TFBinary is the Terraform-compatible binary that plans (and, for guard,
// applies) a configuration.
type TFBinary struct {
	// Path is what exec.Command runs.
	Path string
	// Name is "terraform" or "tofu": the name messages show and the
	// command a user would type ("run tofu init in ...").
	Name string
}

// ExplicitTFBinary returns the binary CLOUDCOSTTREE_TF_BINARY names, with
// ok=false when the variable is unset or blank. A value that doesn't name
// an executable is an error, never a silent fall-back to the other binary.
func ExplicitTFBinary() (bin TFBinary, ok bool, err error) {
	v := strings.TrimSpace(os.Getenv(TFBinaryEnv))
	if v == "" {
		return TFBinary{}, false, nil
	}
	path, err := exec.LookPath(v)
	if err != nil {
		return TFBinary{}, true, i18n.Errorf("%s=%s: no such executable (set it to terraform, tofu, or the path to one of them)", TFBinaryEnv, v)
	}
	// Absolute: a relative value ("./bin/tofu") means relative to where
	// the user ran cloudcosttree, but every caller runs the binary with
	// Dir set to the module/unit/component folder, and Go resolves a
	// relative command path against Dir.
	if abs, absErr := filepath.Abs(path); absErr == nil {
		path = abs
	}
	return TFBinary{Path: path, Name: tfBinaryName(path)}, true, nil
}

// tfBinaryName maps an executable path to the command name messages show:
// "tofu" for OpenTofu ("tofu", "tofu.exe", "tofu-1.9", "opentofu"),
// "terraform" for anything else.
func tfBinaryName(path string) string {
	base := strings.ToLower(path)
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	base = strings.TrimSuffix(base, ".exe")
	if strings.HasPrefix(base, "tofu") || strings.HasPrefix(base, "opentofu") {
		return "tofu"
	}
	return "terraform"
}

// TFBinaryNamed looks name ("terraform" or "tofu") up in PATH. When
// CLOUDCOSTTREE_TF_BINARY points at a binary of that same kind (a pinned
// path to a specific version, say), that binary wins.
func TFBinaryNamed(name string) (TFBinary, error) {
	if explicit, ok, err := ExplicitTFBinary(); ok && err == nil && explicit.Name == name {
		return explicit, nil
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return TFBinary{}, i18n.Errorf("%s is not installed or not in PATH", name)
	}
	return TFBinary{Path: path, Name: name}, nil
}

// ResolveTFBinary picks the binary that plans dir:
//
//  1. CLOUDCOSTTREE_TF_BINARY, when set.
//  2. With both terraform and tofu installed: tofu when dir is an OpenTofu
//     configuration (.tofu files in it or in a local module it calls, or a
//     dependency lock file pinning OpenTofu-registry providers), terraform
//     otherwise.
//  3. Whichever one of the two is installed.
//
// A configuration with .tofu files needs OpenTofu: Terraform ignores those
// files, so planning it with Terraform would silently price a different
// configuration. That is an error unless the user named terraform on
// purpose.
func ResolveTFBinary(dir string) (TFBinary, error) {
	return resolveTFBinary(tofuHints{
		files: tfsource.UsesTofu(dir),
		lock:  lockPinsOpenTofu(dir),
	})
}

// tofuHints are the signs that a configuration is an OpenTofu one.
type tofuHints struct {
	// files: it has .tofu files, which only OpenTofu reads.
	files bool
	// lock: its .terraform.lock.hcl pins providers from the OpenTofu
	// registry (the lock file is committed, so it says what the team runs;
	// a leftover .terraform/ from one local `tofu init` does not).
	lock bool
}

func resolveTFBinary(h tofuHints) (TFBinary, error) {
	if bin, ok, err := ExplicitTFBinary(); ok {
		return bin, err
	}
	tfPath, tfErr := exec.LookPath("terraform")
	tofuPath, tofuErr := exec.LookPath("tofu")

	switch {
	case tfErr != nil && tofuErr != nil:
		if h.files {
			return TFBinary{}, i18n.Errorf("this configuration (or a local module it calls) has .tofu files, so it needs OpenTofu: install tofu, or set %s to its path", TFBinaryEnv)
		}
		return TFBinary{}, i18n.Errorf("neither terraform nor tofu is installed or in PATH: install one, or set %s to its path", TFBinaryEnv)
	case tofuErr != nil:
		if h.files {
			return TFBinary{}, NeedsOpenTofuError()
		}
		return TFBinary{Path: tfPath, Name: "terraform"}, nil
	case tfErr != nil:
		return TFBinary{Path: tofuPath, Name: "tofu"}, nil
	}
	if h.files || h.lock {
		return TFBinary{Path: tofuPath, Name: "tofu"}, nil
	}
	return TFBinary{Path: tfPath, Name: "terraform"}, nil
}

// NeedsOpenTofuError is the error for planning a configuration with .tofu
// files with Terraform, which would leave those files out.
func NeedsOpenTofuError() error {
	return i18n.Errorf("this configuration (or a local module it calls) has .tofu files, which Terraform ignores, so it needs OpenTofu: install tofu (or set %s=terraform to plan it with Terraform anyway)", TFBinaryEnv)
}

// lockPinsOpenTofu reports whether dir's dependency lock file pins
// providers from the OpenTofu registry.
func lockPinsOpenTofu(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, ".terraform.lock.hcl"))
	return err == nil && strings.Contains(string(data), "registry.opentofu.org/")
}
