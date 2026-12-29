package parser

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser/awsmock"
	"github.com/rulssss/cloudcosttree/cli/pkg/tfsource"
)

// terragruntCacheDir is the folder Terragrunt copies a unit with a
// `terraform { source = ... }` into, by default.
const terragruntCacheDir = ".terragrunt-cache"

// retryTerragruntCredentialFree is retryPlanCredentialFree for a
// Terragrunt tree: the override goes into every unit's folder (Terragrunt
// copies a unit's own files next to its module in .terragrunt-cache, so it
// reaches the module wherever the source lives; checked with Terragrunt
// 1.1.4), one mock answers every unit, and the plan runs once more with
// -refresh=false and without the profile variables. It returns the live
// resources, or the error that keeps the caller on the static scan: the
// plan failed again (a `data` lookup only AWS can answer, a backend that
// needs credentials itself), or no unit's plan could be read back.
func retryTerragruntCredentialFree(rootDir string, units []terragruntUnit, cli terragruntCLI) ([]model.Resource, error) {
	setStandInData(nil)
	// The first plan already ran terraform init in every unit (it failed
	// authenticating, after init), so the modules each one installed can
	// be read now, before any unit asks the mock anything.
	roots, complete := terragruntMockRoots(units, os.Environ())
	if !complete {
		roots = nil
	}
	blocked := blockedMockActionsAcross(roots)
	lookups := lookupPolicyFor(roots)
	mock := startDataSourceMockFor(func() map[string]bool { return blocked }, func() awsmock.LookupPolicy { return lookups })
	if mock != nil {
		defer mock.Close()
	}

	dirs := make([]string, 0, len(units))
	for _, u := range units {
		dirs = append(dirs, u.Dir)
	}
	cleanup, err := writeCredentialFreeOverrides(dirs, func(d string) string {
		// The provider is wherever the unit plans: a `generate "provider"`
		// writes it only into the .terragrunt-cache working directory,
		// which the first plan already created.
		return credentialFreeOverride(mock, awsProviderBlocksIn(append(terragruntUnitWorkDirs(d), d)))
	})
	if err != nil {
		return nil, err
	}
	defer func() {
		cleanup()
		removeTerragruntCacheOverrides(units)
	}()

	planStart := time.Now()
	if err := runTerragruntCommandCredentialFree(rootDir, cli.runAllPlanArgs("-refresh=false")...); err != nil {
		return nil, err
	}
	live, err := collectLiveTerragruntResources(units, cli, planStart)
	if err != nil {
		return nil, err
	}
	if len(live) == 0 {
		return nil, i18n.Errorf("the credential-free terragrunt plan produced no resources for any unit")
	}
	setStandInData(mock)
	return live, nil
}

// terragruntMockRoots is every root module the units plan in: each folder
// under a unit's .terragrunt-cache that holds the unit's copied
// terragrunt.hcl or a .terraform folder (the working directory Terragrunt
// ran terraform in; a stale one from an earlier source only adds actions
// to block), or, for a unit planned in place, the unit's own folder.
// complete is false when a unit's working directory can't be found (a
// download_dir outside the unit): the caller then blocks every shared
// action, since that unit's modules can't be read.
func terragruntMockRoots(units []terragruntUnit, env []string) (roots []mockRoot, complete bool) {
	for _, u := range units {
		if work := terragruntUnitWorkDirs(u.Dir); len(work) > 0 {
			for _, p := range work {
				roots = append(roots, mockRoot{dir: p, dataDir: terraformDataDir(p, env)})
			}
			continue
		}
		if !hasTerraformSourceFiles(u.Dir) {
			return nil, false
		}
		roots = append(roots, mockRoot{dir: u.Dir, dataDir: terraformDataDir(u.Dir, env)})
	}
	return roots, true
}

// terragruntUnitWorkDirs is every folder under unitDir's .terragrunt-cache
// that holds the unit's copied terragrunt.hcl or a .terraform folder: the
// working directories Terragrunt ran terraform in (see
// terragruntMockRoots).
func terragruntUnitWorkDirs(unitDir string) []string {
	var out []string
	_ = filepath.WalkDir(filepath.Join(unitDir, terragruntCacheDir), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if d.Name() == ".terraform" {
			return filepath.SkipDir
		}
		if fileExists(filepath.Join(p, "terragrunt.hcl")) || dirExists(filepath.Join(p, ".terraform")) {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// removeTerragruntCacheOverrides deletes the copies of the override
// Terragrunt made in each unit's .terragrunt-cache. Terragrunt would drop
// them itself on its next run (its module manifest lists every file it
// copied), but until then a terraform command run by hand in that folder
// would still pick up the throwaway keys.
func removeTerragruntCacheOverrides(units []terragruntUnit) {
	for _, u := range units {
		_ = filepath.WalkDir(filepath.Join(u.Dir, terragruntCacheDir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == ".terraform" {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Name() == credentialFreeOverrideFile {
				_ = os.Remove(p)
			}
			return nil
		})
	}
}

// hasTerraformSourceFiles reports whether dir holds a .tf/.tofu file
// (or its JSON form) of its own.
func hasTerraformSourceFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if tfsource.IsSourceFile(name) || strings.HasSuffix(name, ".tf.json") || strings.HasSuffix(name, ".tofu.json") {
			return true
		}
	}
	return false
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// terragruntPlannedDir is the folder Terragrunt ran unit's Terraform in
// for the plan that started at since: the one folder, the unit's own or
// one under its .terragrunt-cache, whose plan file was written from then
// on (Terragrunt keeps older cache folders, plan file included, when a
// source changes). "" when there is none or more than one: nothing is
// read from the source then.
func terragruntPlannedDir(unit terragruntUnit, since time.Time) string {
	cutoff := since.Add(-time.Second) // filesystem timestamp granularity
	fresh := func(dir string) bool {
		info, err := os.Stat(filepath.Join(dir, terragruntPlanFile))
		return err == nil && info.Mode().IsRegular() && !info.ModTime().Before(cutoff)
	}
	var found []string
	if fresh(unit.Dir) {
		found = append(found, unit.Dir)
	}
	_ = filepath.WalkDir(filepath.Join(unit.Dir, terragruntCacheDir), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if d.Name() == ".terraform" {
			return filepath.SkipDir
		}
		if fresh(p) {
			found = append(found, p)
		}
		return nil
	})
	if len(found) != 1 {
		return ""
	}
	return found[0]
}
