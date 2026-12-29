package app

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/ci"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/writeback"
)

func TestBuildSuggestions(t *testing.T) {
	const src = `resource "aws_ebs_volume" "small" {
  type = "gp2"
  size = 100
}

resource "aws_ebs_volume" "large" {
  type = "io1"
  size = 2000
  iops = 10000
}

resource "aws_ebs_volume" "durable" {
  type = "io2"
  size = 500
  iops = 4000
}
`
	repo := t.TempDir()
	infraDir := filepath.Join(repo, "infra")
	for _, d := range []string{filepath.Join(repo, ".git"), infraDir} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(infraDir, "main.tf"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	infra := model.Infrastructure{Region: "us-east-1", Resources: []model.Resource{
		{Type: "ebs", Name: "small", Address: "aws_ebs_volume.small", VolumeType: "gp2", SizeGB: 100},
		{Type: "ebs", Name: "large", Address: "aws_ebs_volume.large", VolumeType: "io1", SizeGB: 2000, IOPS: 10000},
		{Type: "ebs", Name: "durable", Address: "aws_ebs_volume.durable", VolumeType: "io2", SizeGB: 500, IOPS: 4000},
	}}
	cfg := cliConfig{pricesPath: "../../data/prices.json"}
	sel, _, err := selectFinOps(infra, cfg.pricesPath, "", false, false, "")
	if err != nil {
		t.Fatal(err)
	}
	got, scope, err := buildSuggestions(cfg, infraDir, infra, sel)
	if err != nil {
		t.Fatal(err)
	}
	if scope != "infra" || len(got) != 2 {
		t.Fatalf("scope %q, suggestions %+v; want infra and the two safe ones", scope, got)
	}
	large, small := got[0], got[1]
	if large.Path != "infra/main.tf" || large.Line != 7 || len(large.Old) != 3 || !strings.Contains(strings.Join(large.New, "\n"), "throughput = 500") {
		t.Errorf("io1 suggestion = %+v", large)
	}
	// 900 on io1; 195 on gp3 plus 375 MiB/s x $0.04.
	if math.Abs(large.Savings-690) > 0.01 || !strings.HasPrefix(large.Text, "**Save ~$690.00/month** on `") {
		t.Errorf("io1 saving = %v, text %q", large.Savings, large.Text)
	}
	if small.Line != 2 || math.Abs(small.Savings-2) > 0.01 {
		t.Errorf("gp2 suggestion = %+v, want $2 on line 2", small)
	}

	plan := filepath.Join(infraDir, "infra.yaml")
	if err := os.WriteFile(plan, []byte("resources: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := buildSuggestions(cfg, plan, infra, sel); !errors.Is(err, writeback.ErrNoSource) {
		t.Errorf("err = %v, want ErrNoSource", err)
	}
}

func TestSuggestFlag(t *testing.T) {
	event := filepath.Join(t.TempDir(), "event.json")
	if err := os.WriteFile(event, []byte(`{"pull_request":{"number":7}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_EVENT_PATH", event)
	t.Setenv("GITHUB_REPOSITORY", "o/r")
	t.Setenv("GITHUB_API_URL", "")
	t.Setenv("GITHUB_TOKEN", "general")
	t.Setenv("CLOUDCOSTTREE_GITHUB_TOKEN", "own")

	cfg, ok := parseCICLI([]string{"report", "infra", "--suggest"})
	want := ci.CommentTarget{Platform: ci.PlatformGitHub, APIBase: "https://api.github.com", Repo: "o/r", PullRequest: "7", Token: "own"}
	if !ok || !cfg.suggest || cfg.configPath != "infra" || cfg.ciCommentTarget != want {
		t.Errorf("ok %v, cfg %+v", ok, cfg)
	}
	if _, set := os.LookupEnv("CLOUDCOSTTREE_GITHUB_TOKEN"); set {
		t.Error("Terraform would inherit CLOUDCOSTTREE_GITHUB_TOKEN")
	}
	if cfg, ok := parseCICLI([]string{"diff", "-suggest", "base", "infra"}); !ok || cfg.ciCommentTarget.Token != "general" {
		t.Errorf("ok %v, token %q, want GITHUB_TOKEN's", ok, cfg.ciCommentTarget.Token)
	}
	if cfg, ok := parseCICLI([]string{"report", "infra"}); !ok || cfg.suggest {
		t.Error("-suggest is on without asking for it")
	}
	if _, ok := parseCICLI([]string{"comment", "gitlab", "infra", "-suggest"}); ok {
		t.Error("ci comment gitlab took -suggest")
	}
}
