package precommit

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// RepoRoot is the top of the Git working tree that holds dir.
func RepoRoot(dir string) (string, error) {
	out, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", i18n.Errorf("not inside a Git repository (the pre-commit check compares against the previous commit): %w", err)
	}
	return filepath.FromSlash(strings.TrimSpace(string(out))), nil
}

// CheckoutIndex writes the staged version of every tracked file (what the
// commit will contain, whatever the working tree holds) under dest.
// Files a sparse checkout leaves out of the working tree are written too:
// a root module can call one that lives outside the sparse cone.
func CheckoutIndex(repo, dest string) error {
	args := append(noFilters(repo, false), "checkout-index", "--all", "--force", "--ignore-skip-worktree-bits", "--prefix="+checkoutPrefix(dest))
	// Keep the index git gave the hook: `git commit -a` and `git commit
	// <paths>` stage into a temporary one named by GIT_INDEX_FILE.
	extra := []string{"GIT_LFS_SKIP_SMUDGE=1"}
	if idx := os.Getenv("GIT_INDEX_FILE"); idx != "" {
		extra = append(extra, "GIT_INDEX_FILE="+idx)
	}
	if _, err := gitEnv(repo, extra, args...); err != nil {
		return i18n.Errorf("could not copy the staged files: %w", err)
	}
	return StagedSubmodules(repo, dest)
}

// HasHEAD reports whether the repository has a commit yet.
func HasHEAD(repo string) bool { return HasCommit(repo, "HEAD") }

// HasCommit reports whether ref names a commit in the repository.
func HasCommit(repo, ref string) bool {
	_, err := git(repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	return err == nil
}

// ExportCommit writes the files of commit ref under dest. It reads the
// commit into a throwaway index and checks that out, the same way as the
// staged side (git archive would apply .gitattributes export-ignore and
// export-subst, and the two sides would differ).
func ExportCommit(repo, ref, dest string) error { return exportCommit(repo, ref, dest, false) }

// exportCommit is ExportCommit; isolated runs git with none of the
// repository-locating variables a hook inherits (GIT_DIR, ...), for a
// submodule, which must not resolve to the superproject.
func exportCommit(repo, ref, dest string, isolated bool) error {
	index, err := os.CreateTemp("", "cloudcosttree-index-")
	if err != nil {
		return err
	}
	indexPath := index.Name()
	_ = index.Close()
	_ = os.Remove(indexPath) // read-tree creates it
	defer os.Remove(indexPath)

	env := []string{"GIT_INDEX_FILE=" + indexPath, "GIT_LFS_SKIP_SMUDGE=1"}
	if _, err := gitRun(repo, env, isolated, "read-tree", ref); err != nil {
		return i18n.Errorf("could not read %s: %w", ref, err)
	}
	args := append(noFilters(repo, isolated), "checkout-index", "--all", "--force", "--prefix="+checkoutPrefix(dest))
	if _, err := gitRun(repo, env, isolated, args...); err != nil {
		return i18n.Errorf("could not copy the files of %s: %w", ref, err)
	}
	return exportSubmodules(repo, ref, dest, isolated)
}

// noFilters is the -c options that turn off every smudge filter the
// repository configures (Git LFS, git-crypt, ...) for one git call: a
// filter that can't run (LFS objects not downloaded, a locked git-crypt)
// would fail the copy, and so the commit. Files land as Git stores them
// (an LFS pointer, an encrypted blob), which is fine for .tf files that
// are never stored that way.
func noFilters(repo string, isolated bool) []string {
	out, err := gitRun(repo, nil, isolated, "config", "--name-only", "--get-regexp", `^filter\.`)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var args []string
	for _, key := range strings.Fields(string(out)) {
		i := strings.LastIndexByte(key, '.')
		if i <= len("filter.") {
			continue
		}
		name := key[len("filter."):i]
		if seen[name] {
			continue
		}
		seen[name] = true
		args = append(args,
			"-c", "filter."+name+".smudge=",
			"-c", "filter."+name+".process=",
			"-c", "filter."+name+".required=false")
	}
	return args
}

// exportSubmodules writes, for every submodule (gitlink) in commit ref
// that is checked out in the working tree and has the recorded commit,
// that commit's files into its directory under dest: checkout-index only
// leaves an empty directory where a submodule is, and a root calling a
// module in one could not be planned. Submodules not checked out stay
// empty, as before.
func exportSubmodules(repo, ref, dest string, isolated bool) error {
	out, err := gitRun(repo, nil, isolated, "ls-tree", "-r", "-z", ref)
	if err != nil {
		return nil
	}
	for _, entry := range strings.Split(string(out), "\x00") {
		// "<mode> <type> <object>\t<path>"
		tab := strings.IndexByte(entry, '\t')
		if tab < 0 {
			continue
		}
		fields := strings.Fields(entry[:tab])
		if len(fields) != 3 || fields[1] != "commit" {
			continue
		}
		if err := exportSubmodule(repo, entry[tab+1:], fields[2], dest); err != nil {
			return err
		}
	}
	return nil
}

// StagedSubmodules is exportSubmodules for the staged tree: the commits
// the index records for submodules.
func StagedSubmodules(repo, dest string) error {
	out, err := git(repo, "ls-files", "-s", "-z")
	if err != nil {
		return nil
	}
	for _, entry := range strings.Split(string(out), "\x00") {
		// "<mode> <object> <stage>\t<path>"
		tab := strings.IndexByte(entry, '\t')
		if tab < 0 {
			continue
		}
		fields := strings.Fields(entry[:tab])
		if len(fields) != 3 || fields[0] != "160000" {
			continue
		}
		if err := exportSubmodule(repo, entry[tab+1:], fields[1], dest); err != nil {
			return err
		}
	}
	return nil
}

// exportSubmodule writes commit sha of the submodule at sub (relative to
// repo) under dest/sub, when it is checked out (has its own .git) and has
// that commit.
func exportSubmodule(repo, sub, sha, dest string) error {
	subRepo := filepath.Join(repo, filepath.FromSlash(sub))
	if _, err := os.Stat(filepath.Join(subRepo, ".git")); err != nil {
		return nil
	}
	if _, err := gitRun(subRepo, nil, true, "rev-parse", "--verify", "--quiet", sha+"^{commit}"); err != nil {
		return nil
	}
	subDest := filepath.Join(dest, filepath.FromSlash(sub))
	if err := os.MkdirAll(subDest, 0o755); err != nil {
		return err
	}
	return exportCommit(subRepo, sha, subDest, true)
}

// MergeBase is the best common ancestor of a and b, the commit a pushed
// range is compared with (pre-commit picks the range's files the same way,
// from...to).
func MergeBase(repo, a, b string) (string, error) {
	out, err := git(repo, "merge-base", a, b)
	if err != nil {
		return "", i18n.Errorf("could not find where %s and %s meet: %w", a, b, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// DeletedFiles lists the repository-relative paths the commit deletes:
// staged deletions against HEAD (none before the first commit), or with
// from/to set, files present at from and gone at to. pre-commit never
// passes a deleted file to a hook, but deleting a .tfvars or a module
// file changes a root's cost all the same. Renames count as a deletion of
// the old path.
func DeletedFiles(repo, from, to string) ([]string, error) {
	var args []string
	switch {
	case from != "" && to != "":
		args = []string{"diff", "--name-only", "--no-renames", "--diff-filter=D", "-z", from, to}
	case HasHEAD(repo):
		args = []string{"diff", "--cached", "--name-only", "--no-renames", "--diff-filter=D", "-z", "HEAD"}
	default:
		return nil, nil
	}
	out, err := git(repo, args...)
	if err != nil {
		return nil, i18n.Errorf("could not list the deleted files: %w", err)
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// checkoutPrefix is dest as checkout-index's --prefix: slash-separated,
// ending in a slash so the files land inside dest.
func checkoutPrefix(dest string) string {
	prefix := filepath.ToSlash(dest)
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix
}

func git(dir string, args ...string) ([]byte, error) {
	return gitRun(dir, nil, false, args...)
}

// gitEnv runs git in dir with extra environment entries added.
func gitEnv(dir string, extra []string, args ...string) ([]byte, error) {
	return gitRun(dir, extra, false, args...)
}

// gitRun runs git in dir. With extra entries the inherited GIT_INDEX_FILE
// is dropped (extra names its own index, or the call must not follow the
// commit's); isolated also drops the variables that locate a repository,
// for a git call in a submodule.
func gitRun(dir string, extra []string, isolated bool, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if len(extra) > 0 || isolated {
		env := envWithoutIndex(os.Environ())
		if isolated {
			env = envWithoutRepo(env)
		}
		cmd.Env = append(env, extra...)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return out, i18n.Errorf("git %s: %w: %s", strings.Join(args, " "), err, msg)
		}
		return out, i18n.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

// envWithoutRepo drops the variables a hook inherits that tie git to the
// superproject.
func envWithoutRepo(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		switch strings.SplitN(kv, "=", 2)[0] {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_PREFIX":
			continue
		}
		out = append(out, kv)
	}
	return out
}

// envWithoutIndex drops GIT_INDEX_FILE, which git sets for hooks during
// "git commit -a" and which a throwaway index must replace, not follow.
func envWithoutIndex(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_INDEX_FILE=") {
			out = append(out, kv)
		}
	}
	return out
}
