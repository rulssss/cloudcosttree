package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/ci"
)

// clearCommentEnv resets every environment variable parseCICommentCLI's
// per-platform defaults read from, so a test only sees the values it sets
// itself — not whatever's actually set in the process running `go test`
// (e.g. a real GITHUB_ACTIONS runner).
func clearCommentEnv(t *testing.T) {
	t.Helper()
	for _, v := range []string{
		"GITHUB_TOKEN", "GITHUB_REPOSITORY", "GITHUB_EVENT_PATH",
		"GITLAB_TOKEN", "CI_PROJECT_ID", "CI_API_V4_URL", "CI_MERGE_REQUEST_IID",
		"SYSTEM_ACCESSTOKEN", "SYSTEM_COLLECTIONURI", "SYSTEM_TEAMPROJECT",
		"BUILD_REPOSITORY_NAME", "SYSTEM_PULLREQUEST_PULLREQUESTID",
		"BITBUCKET_STEP_OAUTH_TOKEN", "BITBUCKET_WORKSPACE", "BITBUCKET_REPO_SLUG", "BITBUCKET_PR_ID",
	} {
		t.Setenv(v, "")
	}
}

func TestParseCICommentCLIUnknownPlatform(t *testing.T) {
	clearCommentEnv(t)
	_, ok := parseCICommentCLI([]string{"bogus", "main.tf"})
	if ok {
		t.Fatal("expected unknown platform to fail parsing")
	}
}

func TestParseCICommentCLINoArgs(t *testing.T) {
	clearCommentEnv(t)
	_, ok := parseCICommentCLI(nil)
	if ok {
		t.Fatal("expected no args to fail parsing")
	}
}

func TestParseCICommentCLIHelp(t *testing.T) {
	clearCommentEnv(t)
	cfg, ok := parseCICommentCLI([]string{"-h"})
	if !ok || cfg.mode != modeHelp {
		t.Fatalf("expected help mode, got cfg=%+v ok=%v", cfg, ok)
	}
}

func TestParseCICommentCLISingleFileCheckMode(t *testing.T) {
	clearCommentEnv(t)
	t.Setenv("GITHUB_TOKEN", "tok")
	t.Setenv("GITHUB_REPOSITORY", "acme/widgets")

	cfg, ok := parseCICommentCLI([]string{"github", "main.tf", "-pull-request", "5"})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	if cfg.configPath != "main.tf" || cfg.baselinePath != "" || cfg.currentPath != "" {
		t.Errorf("expected check-mode paths, got config=%q baseline=%q current=%q", cfg.configPath, cfg.baselinePath, cfg.currentPath)
	}
	if cfg.ciCommentTarget.PullRequest != "5" {
		t.Errorf("expected explicit -pull-request to win, got %q", cfg.ciCommentTarget.PullRequest)
	}
}

func TestParseCICommentCLITwoPositionalsDiffMode(t *testing.T) {
	clearCommentEnv(t)
	t.Setenv("GITHUB_TOKEN", "tok")

	cfg, ok := parseCICommentCLI([]string{"github", "base.tfstate", "current.tfstate", "-pull-request", "5"})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	if cfg.baselinePath != "base.tfstate" || cfg.currentPath != "current.tfstate" || cfg.configPath != "" {
		t.Errorf("expected diff-mode paths, got baseline=%q current=%q config=%q", cfg.baselinePath, cfg.currentPath, cfg.configPath)
	}
}

func TestParseCICommentCLIBaselineFlagDiffMode(t *testing.T) {
	clearCommentEnv(t)
	t.Setenv("GITHUB_TOKEN", "tok")

	cfg, ok := parseCICommentCLI([]string{"github", "current.tfstate", "-baseline", "base.tfstate", "-pull-request", "5"})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	if cfg.baselinePath != "base.tfstate" || cfg.currentPath != "current.tfstate" {
		t.Errorf("expected -baseline to set diff mode, got baseline=%q current=%q", cfg.baselinePath, cfg.currentPath)
	}
}

func TestParseCICommentCLITooManyPositionals(t *testing.T) {
	clearCommentEnv(t)
	_, ok := parseCICommentCLI([]string{"github", "a.tf", "b.tf", "c.tf"})
	if ok {
		t.Fatal("expected three positionals to fail parsing")
	}
}

func TestParseCICommentCLIBadBehavior(t *testing.T) {
	clearCommentEnv(t)
	_, ok := parseCICommentCLI([]string{"github", "main.tf", "-behavior", "hide-and-new"})
	if ok {
		t.Fatal("expected an unsupported -behavior to fail parsing")
	}
}

func TestParseCICommentCLIBehaviorDefaultsToUpdate(t *testing.T) {
	clearCommentEnv(t)
	cfg, ok := parseCICommentCLI([]string{"github", "main.tf"})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	if cfg.ciCommentBehavior != string(ci.BehaviorUpdate) {
		t.Errorf("expected default behavior %q, got %q", ci.BehaviorUpdate, cfg.ciCommentBehavior)
	}
}

func TestParseCICommentCLIUnknownFlag(t *testing.T) {
	clearCommentEnv(t)
	_, ok := parseCICommentCLI([]string{"github", "main.tf", "-does-not-exist"})
	if ok {
		t.Fatal("expected an unknown flag to fail parsing")
	}
}

func TestParseCICommentCLIGitHubDefaultsFromEnv(t *testing.T) {
	clearCommentEnv(t)
	t.Setenv("GITHUB_TOKEN", "envtok")
	t.Setenv("GITHUB_REPOSITORY", "acme/widgets")

	eventPath := filepath.Join(t.TempDir(), "event.json")
	payload, _ := json.Marshal(map[string]any{"pull_request": map[string]any{"number": 77}})
	if err := os.WriteFile(eventPath, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_EVENT_PATH", eventPath)

	cfg, ok := parseCICommentCLI([]string{"github", "main.tf"})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	target := cfg.ciCommentTarget
	if target.Token != "envtok" {
		t.Errorf("Token = %q, want envtok", target.Token)
	}
	if target.Repo != "acme/widgets" {
		t.Errorf("Repo = %q, want acme/widgets", target.Repo)
	}
	if target.PullRequest != "77" {
		t.Errorf("PullRequest = %q, want 77 (from GITHUB_EVENT_PATH)", target.PullRequest)
	}
	if target.APIBase != "https://api.github.com" {
		t.Errorf("APIBase = %q", target.APIBase)
	}
}

func TestParseCICommentCLIGitHubExplicitFlagsOverrideEnv(t *testing.T) {
	clearCommentEnv(t)
	t.Setenv("GITHUB_TOKEN", "envtok")
	t.Setenv("GITHUB_REPOSITORY", "env/repo")

	cfg, ok := parseCICommentCLI([]string{
		"github", "main.tf",
		"-token", "flagtok",
		"-github-repo", "flag/repo",
		"-pull-request", "99",
	})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	target := cfg.ciCommentTarget
	if target.Token != "flagtok" || target.Repo != "flag/repo" || target.PullRequest != "99" {
		t.Errorf("explicit flags did not override env: %+v", target)
	}
}

func TestParseCICommentCLIGitLabDefaultsFromEnv(t *testing.T) {
	clearCommentEnv(t)
	t.Setenv("GITLAB_TOKEN", "gltok")
	t.Setenv("CI_PROJECT_ID", "123")
	t.Setenv("CI_MERGE_REQUEST_IID", "9")
	t.Setenv("CI_API_V4_URL", "https://gitlab.example.com/api/v4")

	cfg, ok := parseCICommentCLI([]string{"gitlab", "main.tf"})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	target := cfg.ciCommentTarget
	if target.Token != "gltok" || target.ProjectID != "123" || target.PullRequest != "9" || target.APIBase != "https://gitlab.example.com/api/v4" {
		t.Errorf("unexpected gitlab target: %+v", target)
	}
}

func TestParseCICommentCLIGitLabDefaultURL(t *testing.T) {
	clearCommentEnv(t)
	t.Setenv("GITLAB_TOKEN", "gltok")

	cfg, ok := parseCICommentCLI([]string{"gitlab", "main.tf"})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	if cfg.ciCommentTarget.APIBase != "https://gitlab.com/api/v4" {
		t.Errorf("APIBase = %q, want the public GitLab default", cfg.ciCommentTarget.APIBase)
	}
}

func TestParseCICommentCLIAzureDefaultsFromEnv(t *testing.T) {
	clearCommentEnv(t)
	t.Setenv("SYSTEM_ACCESSTOKEN", "aztok")
	t.Setenv("SYSTEM_COLLECTIONURI", "https://dev.azure.com/myorg/")
	t.Setenv("SYSTEM_TEAMPROJECT", "MyProject")
	t.Setenv("BUILD_REPOSITORY_NAME", "myrepo")
	t.Setenv("SYSTEM_PULLREQUEST_PULLREQUESTID", "42")

	cfg, ok := parseCICommentCLI([]string{"azure", "main.tf"})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	target := cfg.ciCommentTarget
	if target.Token != "aztok" || target.APIBase != "https://dev.azure.com/myorg/" ||
		target.AzureProject != "MyProject" || target.AzureRepo != "myrepo" || target.PullRequest != "42" {
		t.Errorf("unexpected azure target: %+v", target)
	}
}

func TestParseCICommentCLIBitbucketDefaultsFromEnv(t *testing.T) {
	clearCommentEnv(t)
	t.Setenv("BITBUCKET_STEP_OAUTH_TOKEN", "bbtok")
	t.Setenv("BITBUCKET_WORKSPACE", "ws")
	t.Setenv("BITBUCKET_REPO_SLUG", "repo")
	t.Setenv("BITBUCKET_PR_ID", "3")

	cfg, ok := parseCICommentCLI([]string{"bitbucket", "main.tf"})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	target := cfg.ciCommentTarget
	if target.Token != "bbtok" || target.Workspace != "ws" || target.RepoSlug != "repo" || target.PullRequest != "3" {
		t.Errorf("unexpected bitbucket target: %+v", target)
	}
	if target.APIBase != "https://api.bitbucket.org/2.0" {
		t.Errorf("APIBase = %q", target.APIBase)
	}
}

func TestParseCICommentCLIMaxMonthlyCostFlag(t *testing.T) {
	clearCommentEnv(t)
	cfg, ok := parseCICommentCLI([]string{"github", "main.tf", "-max-monthly-cost", "5000"})
	if !ok {
		t.Fatal("expected parsing to succeed")
	}
	if !cfg.maxMonthlyCostSet || cfg.maxMonthlyCost != 5000 {
		t.Errorf("maxMonthlyCost = %v (set=%v), want 5000", cfg.maxMonthlyCost, cfg.maxMonthlyCostSet)
	}
}

func TestParseCICommentCLIBadFormat(t *testing.T) {
	clearCommentEnv(t)
	_, ok := parseCICommentCLI([]string{"github", "main.tf", "-format", "xml"})
	if ok {
		t.Fatal("expected an invalid -format to fail parsing")
	}
}
