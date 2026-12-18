package precommit

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The staged copy is what the commit will contain (not the working tree),
// and the HEAD copy is the previous commit.
func TestCheckoutIndexAndExportHEAD(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	runGit(t, repo, "init", "-q")
	if HasHEAD(repo) {
		t.Fatal("HasHEAD = true before the first commit")
	}

	main := filepath.Join(repo, "stack", "main.tf")
	if err := os.MkdirAll(filepath.Dir(main), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(main, []byte("committed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-q", "-m", "base")
	if !HasHEAD(repo) {
		t.Fatal("HasHEAD = false after a commit")
	}

	if err := os.WriteFile(main, []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	if err := os.WriteFile(main, []byte("unstaged\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root, err := RepoRoot(filepath.Join(repo, "stack"))
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := filepath.EvalSymlinks(repo); mustEval(t, root) != want {
		t.Errorf("RepoRoot = %s, want %s", root, repo)
	}

	cur := t.TempDir()
	if err := CheckoutIndex(repo, cur); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(cur, "stack", "main.tf")); got != "staged\n" {
		t.Errorf("staged copy = %q, want the staged content", got)
	}

	base := t.TempDir()
	if err := ExportCommit(repo, "HEAD", base); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(base, "stack", "main.tf")); got != "committed\n" {
		t.Errorf("HEAD copy = %q, want the committed content", got)
	}
}

func mustEval(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// export-ignore in .gitattributes must not drop files from the last
// commit's copy (git archive would), or an existing root reads as new.
func TestExportCommitIgnoresExportIgnore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	runGit(t, repo, "init", "-q")
	for name, body := range map[string]string{
		".gitattributes":       "examples/ export-ignore\n",
		"examples/app/main.tf": "resource \"aws_sqs_queue\" \"q\" {}\n",
	} {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-q", "-m", "base")

	dest := t.TempDir()
	if err := ExportCommit(repo, "HEAD", dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "examples", "app", "main.tf")); err != nil {
		t.Errorf("export-ignored file missing from the commit copy: %v", err)
	}
}

func newRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	runGit(t, repo, "init", "-q")
	for name, body := range files {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-q", "-m", "base")
	return repo
}

// A smudge filter that can't run (LFS objects not downloaded, a locked
// git-crypt) must not fail the copy, and so the commit.
func TestCopiesIgnoreFailingSmudgeFilters(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := newRepo(t, map[string]string{
		".gitattributes": "*.bin filter=boom\n",
		"blob.bin":       "data\n",
		"app/main.tf":    "resource \"aws_sqs_queue\" \"q\" {}\n",
	})
	runGit(t, repo, "config", "filter.boom.smudge", "false")
	runGit(t, repo, "config", "filter.boom.clean", "cat")
	runGit(t, repo, "config", "filter.boom.required", "true")

	if err := CheckoutIndex(repo, t.TempDir()); err != nil {
		t.Errorf("CheckoutIndex: %v", err)
	}
	dest := t.TempDir()
	if err := ExportCommit(repo, "HEAD", dest); err != nil {
		t.Errorf("ExportCommit: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "app", "main.tf")); err != nil {
		t.Error(err)
	}
}

// A module in a checked-out submodule is in both copies, at the commit
// each side records.
func TestCopiesIncludeSubmodules(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	sub := newRepo(t, map[string]string{"vpc/main.tf": "resource \"aws_vpc\" \"v1\" {}\n"})
	repo := newRepo(t, map[string]string{"README.md": "x\n"})
	runGit(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "shared")
	runGit(t, repo, "commit", "-q", "-m", "add submodule")

	// Move the submodule on and stage that: the staged copy has v2, HEAD v1.
	subWT := filepath.Join(repo, "shared")
	if err := os.WriteFile(filepath.Join(subWT, "vpc", "main.tf"), []byte("resource \"aws_vpc\" \"v2\" {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, subWT, "commit", "-q", "-am", "v2")
	runGit(t, repo, "add", "shared")

	staged, head := t.TempDir(), t.TempDir()
	if err := CheckoutIndex(repo, staged); err != nil {
		t.Fatal(err)
	}
	if err := ExportCommit(repo, "HEAD", head); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(staged, "shared", "vpc", "main.tf")); !strings.Contains(got, "v2") {
		t.Errorf("staged submodule = %q, want v2", got)
	}
	if got := readFile(t, filepath.Join(head, "shared", "vpc", "main.tf")); !strings.Contains(got, "v1") {
		t.Errorf("HEAD submodule = %q, want v1", got)
	}
}

func TestDeletedFilesAndMergeBase(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := newRepo(t, map[string]string{
		"app/main.tf":           "x\n",
		"app/small.auto.tfvars": "y\n",
		"app/old.tf":            "z\n",
	})
	runGit(t, repo, "rm", "-q", "app/small.auto.tfvars")
	runGit(t, repo, "mv", "app/old.tf", "app/new.tf")
	got, err := DeletedFiles(repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	if want := []string{"app/old.tf", "app/small.auto.tfvars"}; !reflect.DeepEqual(got, want) {
		t.Errorf("staged deletions = %v, want %v (a rename deletes its old path)", got, want)
	}

	runGit(t, repo, "commit", "-q", "-m", "delete")
	base, err := MergeBase(repo, "HEAD~1", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	got, err = DeletedFiles(repo, base, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	if want := []string{"app/old.tf", "app/small.auto.tfvars"}; !reflect.DeepEqual(got, want) {
		t.Errorf("range deletions = %v, want %v", got, want)
	}
}

// `git commit -a` stages into a temporary index named by GIT_INDEX_FILE:
// the staged copy must come from it, not from .git/index.
func TestCheckoutIndexFollowsTheCommitsIndex(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := newRepo(t, map[string]string{"app/main.tf": "old\n"})
	if err := os.WriteFile(filepath.Join(repo, "app", "main.tf"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tmpIndex := filepath.Join(t.TempDir(), "index")
	cmd := exec.Command("git", "read-tree", "HEAD")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+tmpIndex)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	cmd = exec.Command("git", "add", "app/main.tf")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+tmpIndex)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	t.Setenv("GIT_INDEX_FILE", tmpIndex)
	dest := t.TempDir()
	if err := CheckoutIndex(repo, dest); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dest, "app", "main.tf")); got != "new\n" {
		t.Errorf("staged copy = %q, want the commit's index (new)", got)
	}
}
