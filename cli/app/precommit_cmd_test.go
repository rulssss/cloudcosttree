package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func precommitGit(t *testing.T, dir string, args ...string) {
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

const precommitInfra = `name: app
provider: aws
region: us-east-1
resources:
  - type: ec2
    name: web
    instance_type: %s
`

// precommitRepo is a repository whose last commit has a t3.micro and whose
// index has `staged` instead; returns it with cwd moved into it.
func precommitRepo(t *testing.T, staged string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	file := filepath.Join(repo, "infra", "app.yaml")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(it string) {
		if err := os.WriteFile(file, []byte(strings.Replace(precommitInfra, "%s", it, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	precommitGit(t, repo, "init", "-q")
	write("t3.micro")
	precommitGit(t, repo, "add", "-A")
	precommitGit(t, repo, "commit", "-q", "-m", "base")
	write(staged)
	precommitGit(t, repo, "add", "-A")
	t.Chdir(repo)
	return repo
}

func precommitTestConfig(t *testing.T, args ...string) cliConfig {
	t.Helper()
	prices, err := filepath.Abs(filepath.Join("..", "..", "data", "prices.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(prices); err != nil {
		t.Skipf("no price catalog at %s", prices)
	}
	orig := precommitRefreshPrices
	precommitRefreshPrices = func(p string) string { return p }
	t.Cleanup(func() { precommitRefreshPrices = orig })

	cfg, ok := parsePrecommitCLI(append([]string{"--prices=" + prices}, args...))
	if !ok {
		t.Fatalf("parsePrecommitCLI(%v) failed", args)
	}
	return cfg
}

func TestPrecommitShowsTheChangeAgainstTheLastCommit(t *testing.T) {
	cfg := precommitTestConfig(t, "--any-format", "infra/app.yaml")
	precommitRepo(t, "m5.4xlarge")

	var code int
	out := captureStdout(t, func() { code = precommitRun(cfg) })
	if code != 0 {
		t.Fatalf("exit %d, want 0 (no cap set)\n%s", code, out)
	}
	if !strings.Contains(out, "infra/app.yaml (file)") || !strings.Contains(out, "+$") || !strings.Contains(out, "vs last commit") {
		t.Errorf("want the file's cost and its increase vs the last commit, got:\n%s", out)
	}
}

func TestPrecommitMaxMonthlyCostBlocks(t *testing.T) {
	cfg := precommitTestConfig(t, "--any-format", "--max-monthly-cost=50", "infra/app.yaml")
	precommitRepo(t, "m5.4xlarge")

	var code int
	out := captureStdout(t, func() { code = precommitRun(cfg) })
	if code != 1 {
		t.Fatalf("exit %d, want 1 (over --max-monthly-cost)\n%s", code, out)
	}
	if !strings.Contains(out, "✗ infra/app.yaml") || !strings.Contains(out, "--max-monthly-cost") {
		t.Errorf("want the cap violation named, got:\n%s", out)
	}
}

// Without --any-format a YAML file that isn't part of an Atmos root is not
// priced: nothing to do, the commit goes on.
func TestPrecommitIgnoresOtherFormatsByDefault(t *testing.T) {
	cfg := precommitTestConfig(t, "--max-monthly-cost=50", "infra/app.yaml")
	precommitRepo(t, "m5.4xlarge")

	var code int
	out := captureStdout(t, func() { code = precommitRun(cfg) })
	if code != 0 || !strings.Contains(out, "no infrastructure in these changes") {
		t.Errorf("exit %d, want 0 and nothing priced, got:\n%s", code, out)
	}
}

func TestParsePrecommitCLIFlags(t *testing.T) {
	cfg, ok := parsePrecommitCLI([]string{"--max-monthly-cost", "100", "-max-monthly-increase=10%", "--live", "--strict", "--no-diff", "--all-files", "a.tf", "--", "-odd.tf"})
	if !ok {
		t.Fatal("parse failed")
	}
	if !cfg.maxMonthlyCostSet || cfg.maxMonthlyCost != 100 || !cfg.maxMonthlyIncreaseSet || !cfg.maxMonthlyIncrease.Percent {
		t.Errorf("caps not parsed: %+v", cfg)
	}
	if !cfg.precommitLive || !cfg.precommitStrict || !cfg.precommitNoDiff || !cfg.precommitAllFiles {
		t.Errorf("switches not parsed: %+v", cfg)
	}
	if strings.Join(cfg.precommitFiles, ",") != "a.tf,-odd.tf" {
		t.Errorf("files = %v", cfg.precommitFiles)
	}
	if _, ok := parsePrecommitCLI([]string{"--nope"}); ok {
		t.Error("an unknown option must fail")
	}
}

// In pre-commit's pre-push stage the hook prices the pushed range
// (PRE_COMMIT_FROM_REF..PRE_COMMIT_TO_REF), not the index against HEAD.
func TestPrecommitPricesThePushedRange(t *testing.T) {
	cfg := precommitTestConfig(t, "--any-format", "infra/app.yaml")
	repo := precommitRepo(t, "m5.4xlarge")
	precommitGit(t, repo, "commit", "-q", "-m", "upsize")
	// The index now differs from the pushed commit; it must not count.
	if err := os.WriteFile(filepath.Join(repo, "infra", "app.yaml"), []byte(strings.Replace(precommitInfra, "%s", "t3.nano", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	precommitGit(t, repo, "add", "-A")

	t.Setenv("PRE_COMMIT_FROM_REF", "HEAD~1")
	t.Setenv("PRE_COMMIT_TO_REF", "HEAD")
	var code int
	out := captureStdout(t, func() { code = precommitRun(cfg) })
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "+$") {
		t.Errorf("want the pushed upsize priced as an increase, got:\n%s", out)
	}

	cfg.precommitLive = true
	if code := precommitRun(cfg); code != 1 {
		t.Errorf("--live in the pre-push stage: exit %d, want 1 (refused)", code)
	}
}

// pre-commit never passes a deleted file to a hook; with --hook (set by
// the hook definition) the deletion is found in git and priced.
func TestPrecommitHookPricesADeletion(t *testing.T) {
	cfg := precommitTestConfig(t, "--hook", "--any-format")
	repo := precommitRepo(t, "t3.micro")
	precommitGit(t, repo, "rm", "-q", "infra/app.yaml")

	var code int
	out := captureStdout(t, func() { code = precommitRun(cfg) })
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "removed (was $") {
		t.Errorf("want the deleted file priced as removed, got:\n%s", out)
	}
}

// The hook runs on every commit (always_run): with no matching file and
// nothing deleted it does nothing and prints nothing.
func TestPrecommitHookWithNothingChangedIsSilent(t *testing.T) {
	cfg := precommitTestConfig(t, "--hook")
	precommitRepo(t, "t3.micro")

	var code int
	out := captureStdout(t, func() { code = precommitRun(cfg) })
	if code != 0 || strings.TrimSpace(out) != "" {
		t.Errorf("exit %d, output %q; want 0 and nothing", code, out)
	}
}

// A pushed branch is compared with where it branched off, not with the
// remote branch's tip: the remote branch's own later changes don't count.
func TestPrecommitPushRangeUsesTheMergeBase(t *testing.T) {
	cfg := precommitTestConfig(t, "--any-format", "infra/app.yaml")
	repo := precommitRepo(t, "t3.micro") // index == HEAD: t3.micro
	write := func(it string) {
		if err := os.WriteFile(filepath.Join(repo, "infra", "app.yaml"), []byte(strings.Replace(precommitInfra, "%s", it, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		precommitGit(t, repo, "add", "-A")
	}
	precommitGit(t, repo, "checkout", "-q", "-b", "trunk")
	precommitGit(t, repo, "branch", "-q", "feature")
	write("m5.24xlarge")
	precommitGit(t, repo, "commit", "-q", "-m", "trunk upsizes a lot")
	precommitGit(t, repo, "checkout", "-q", "feature")
	write("m5.4xlarge")
	precommitGit(t, repo, "commit", "-q", "-m", "feature upsizes a little")

	t.Setenv("PRE_COMMIT_FROM_REF", "trunk")
	t.Setenv("PRE_COMMIT_TO_REF", "feature")
	out := captureStdout(t, func() { precommitRun(cfg) })
	if !strings.Contains(out, "+$") {
		t.Errorf("want an increase vs the merge base (t3.micro), not a drop vs trunk's tip, got:\n%s", out)
	}

	t.Setenv("PRE_COMMIT_FROM_REF", "no-such-branch")
	if code := precommitRun(cfg); code != 1 {
		t.Errorf("unknown PRE_COMMIT_FROM_REF: exit %d, want 1", code)
	}
}

func TestInRepoTermsDropsTheTemporaryCopy(t *testing.T) {
	tree := filepath.Join(t.TempDir(), "staged")
	inner := fmt.Errorf("could not read module %s: %w", filepath.Join(tree, "modules", "q"), os.ErrNotExist)
	got := inRepoTerms(inner, tree)
	if want := "could not read module " + filepath.Join("modules", "q") + ": " + os.ErrNotExist.Error(); got.Error() != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if !errors.Is(got, os.ErrNotExist) {
		t.Error("the rewritten error lost what it wraps")
	}
}

// A price catalog that can't be read fails the run (every root would be
// unpriced and no cap checked), instead of passing the commit.
func TestPrecommitMissingCatalogFailsTheRun(t *testing.T) {
	cfg := precommitTestConfig(t, "--any-format", "--prices="+filepath.Join(t.TempDir(), "none.json"), "infra/app.yaml")
	precommitRepo(t, "m5.4xlarge")
	var code int
	captureStdout(t, func() { code = precommitRun(cfg) })
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
}

// A Terragrunt unit with a terraform.source gains a .tf of its own:
// Terragrunt plans it with the module (it copies the unit's files over
// it), so the hook prices the new instance. m5.large in us-east-1 is
// $0.096/hour in data/prices.json: $70.08/month.
func TestPrecommitPricesATerragruntUnitsOwnTF(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	cfg := precommitTestConfig(t, "live/app/own.tf")
	repo := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("modules/app/main.tf", "provider \"aws\" {\n  region = \"us-east-1\"\n}\nresource \"aws_sqs_queue\" \"q\" {}\n")
	write("live/app/terragrunt.hcl", "terraform {\n  source = \"../../modules/app\"\n}\n")
	precommitGit(t, repo, "init", "-q")
	precommitGit(t, repo, "add", "-A")
	precommitGit(t, repo, "commit", "-q", "-m", "base")
	write("live/app/own.tf", "resource \"aws_instance\" \"own\" {\n  ami           = \"ami-12345678\"\n  instance_type = \"m5.large\"\n}\n")
	precommitGit(t, repo, "add", "-A")
	t.Chdir(repo)

	var code int
	out := captureStdout(t, func() { code = precommitRun(cfg) })
	if code != 0 {
		t.Fatalf("exit %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "live/app") || !strings.Contains(out, "+$70.08") {
		t.Errorf("want the unit priced with the new m5.large (+$70.08/month), got:\n%s", out)
	}
}
