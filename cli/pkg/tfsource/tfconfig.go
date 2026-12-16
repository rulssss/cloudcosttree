package tfsource

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/terraform-config-inspect/tfconfig"
)

// LoadModule is tfconfig.LoadModule with OpenTofu's file rules: a ".tofu"
// file is read as configuration, and a ".tf" file with a ".tofu" twin is
// left out. terraform-config-inspect itself only knows ".tf"/".tf.json".
//
// Positions (in diagnostics and on the module's blocks) name the real file:
// the loader saw "x.tofu" as "x.tf", which would send the user to the
// wrong file, the shadowed twin when there is one.
func LoadModule(dir string) (*tfconfig.Module, tfconfig.Diagnostics) {
	module, diags := tfconfig.LoadModuleFromFilesystem(tofuFS{}, dir)
	for i := range diags {
		if diags[i].Pos != nil {
			pos := *diags[i].Pos
			pos.Filename = realPath(pos.Filename)
			diags[i].Pos = &pos
		}
	}
	if module != nil {
		fix := func(pos *tfconfig.SourcePos) { pos.Filename = realPath(pos.Filename) }
		for _, r := range module.ManagedResources {
			fix(&r.Pos)
		}
		for _, r := range module.DataResources {
			fix(&r.Pos)
		}
		for _, v := range module.Variables {
			fix(&v.Pos)
		}
		for _, o := range module.Outputs {
			fix(&o.Pos)
		}
		for _, m := range module.ModuleCalls {
			fix(&m.Pos)
		}
	}
	return module, diags
}

// DiagnosticsError is diags as one line that names where the first error
// is ("net.tofu:2: Invalid expression: ..."), when the loader knows.
func DiagnosticsError(diags tfconfig.Diagnostics) string {
	for _, d := range diags {
		if d.Severity != tfconfig.DiagError {
			continue
		}
		msg := d.Summary
		if d.Detail != "" {
			msg += ": " + d.Detail
		}
		if d.Pos != nil && d.Pos.Filename != "" {
			msg = fmt.Sprintf("%s:%d: %s", filepath.Base(d.Pos.Filename), d.Pos.Line, msg)
		}
		if n := len(diags) - 1; n > 0 {
			msg += fmt.Sprintf(" (and %d other messages)", n)
		}
		return msg
	}
	return diags.Error()
}

// tofuFS shows the loader each "x.tofu" under the name "x.tf". The real
// "x.tf", if any, is the shadowed twin OpenTofu ignores, so it is hidden
// and the names never clash; "x_override.tofu" keeps its override name.
type tofuFS struct{}

// realPath maps a "x.tf" name tofuFS listed back to "x.tofu" when that
// twin exists.
func realPath(name string) string {
	if !strings.EqualFold(filepath.Ext(name), ".tf") {
		return name
	}
	if twin := strings.TrimSuffix(name, filepath.Ext(name)) + TofuExt; fileExactlyExists(twin) {
		return twin
	}
	return name
}

func (tofuFS) Open(name string) (tfconfig.File, error) { return os.Open(realPath(name)) }

func (tofuFS) ReadFile(name string) ([]byte, error) { return os.ReadFile(realPath(name)) }

func (tofuFS) ReadDir(dirname string) ([]os.FileInfo, error) {
	entries, err := os.ReadDir(dirname)
	if err != nil {
		return nil, err
	}
	out := make([]os.FileInfo, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		name := e.Name()
		switch {
		case e.IsDir():
			out = append(out, info)
		case IsTofuFile(name):
			out = append(out, renamedInfo{info, strings.TrimSuffix(name, filepath.Ext(name)) + ".tf"})
		case Shadowed(filepath.Join(dirname, name)):
			// OpenTofu reads the .tofu twin instead.
		default:
			out = append(out, info)
		}
	}
	return out, nil
}

// renamedInfo is an os.FileInfo under another name.
type renamedInfo struct {
	os.FileInfo
	name string
}

func (r renamedInfo) Name() string { return r.name }

// UsesTofu reports whether the configuration rooted at dir has .tofu
// files: in dir itself or in any local module it calls ("./x", "../x"),
// followed recursively. Terraform ignores those files, so such a
// configuration needs OpenTofu to be planned as written. A module that
// can't be read is skipped: this is a hint, and loading errors surface
// when the configuration is planned.
func UsesTofu(dir string) bool {
	return usesTofu(dir, map[string]bool{})
}

func usesTofu(dir string, visited map[string]bool) bool {
	abs, err := filepath.Abs(dir)
	if err != nil || visited[abs] {
		return false
	}
	visited[abs] = true
	if DirHasTofu(abs) {
		return true
	}
	mod, _ := LoadModule(abs)
	if mod == nil {
		return false
	}
	for _, mc := range mod.ModuleCalls {
		if !strings.HasPrefix(mc.Source, "./") && !strings.HasPrefix(mc.Source, "../") {
			continue
		}
		if usesTofu(filepath.Join(abs, mc.Source), visited) {
			return true
		}
	}
	return false
}
