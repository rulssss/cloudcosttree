package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/ci"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
	"github.com/rulssss/cloudcosttree/cli/pkg/writeback"
)

// This file is the ci commands' -suggest: the savings --optimize would apply,
// as GitHub suggested changes on their lines of the pull request.

func cutSuggestFlag(args []string) (rest []string, found bool) {
	for _, a := range args {
		if a == "-suggest" || a == "--suggest" {
			found = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, found
}

// resolveSuggestTarget turns -suggest on in cfg. "ci comment" already knows its
// pull request; the others take it from GitHub Actions' environment.
// CLOUDCOSTTREE_GITHUB_TOKEN is for this process alone, so it's gone from the
// environment before Terraform and its providers inherit it.
func resolveSuggestTarget(cfg *cliConfig) bool {
	cfg.suggest = true
	if cfg.ciSubcommand == "comment" {
		if cfg.ciCommentTarget.Platform != ci.PlatformGitHub {
			printError("-suggest only works on GitHub pull requests")
			return false
		}
		return true
	}
	cfg.ciCommentTarget = ci.CommentTarget{
		Platform:    ci.PlatformGitHub,
		APIBase:     os.Getenv("GITHUB_API_URL"),
		Repo:        os.Getenv("GITHUB_REPOSITORY"),
		PullRequest: defaultGitHubPullRequest(),
		Token:       os.Getenv("CLOUDCOSTTREE_GITHUB_TOKEN"),
	}
	_ = os.Unsetenv("CLOUDCOSTTREE_GITHUB_TOKEN")
	if cfg.ciCommentTarget.APIBase == "" {
		cfg.ciCommentTarget.APIBase = "https://api.github.com"
	}
	if cfg.ciCommentTarget.Token == "" {
		cfg.ciCommentTarget.Token = os.Getenv("GITHUB_TOKEN")
	}
	return true
}

// postCISuggestions never fails the run: the report is already out, and a
// pull request from a fork has a token that can't comment.
func postCISuggestions(cfg cliConfig, inputPath string, infra model.Infrastructure, sel finops.Selection) {
	if !cfg.suggest {
		return
	}
	target := cfg.ciCommentTarget
	if target.PullRequest == "" {
		printNotice(os.Stderr, "note", "-suggest: this run isn't for a pull request, so there is nothing to comment on.")
		return
	}
	suggestions, scope, err := buildSuggestions(cfg, inputPath, infra, sel)
	if errors.Is(err, writeback.ErrNoSource) {
		printNotice(os.Stderr, "note", "-suggest: %v, so there are no lines to change.", err)
		return
	}
	if err != nil {
		printNotice(os.Stderr, "warning", "-suggest: %v", err)
		return
	}
	res, err := ci.PostSuggestions(context.Background(), target, scope, suggestions)
	if err != nil {
		printNotice(os.Stderr, "warning", "could not leave the suggested changes (the token needs to write to pull requests, and one from a fork can't): %v", err)
		return
	}
	line := i18n.T("Suggested changes: %d new, %d updated, %d removed", res.Posted, res.Updated, res.Deleted)
	if res.Elsewhere > 0 {
		line += "; " + i18n.T("%d saving(s) not on lines this pull request can take a suggestion on", res.Elsewhere)
	}
	if res.OverLimit > 0 {
		line += "; " + i18n.T("%d more over the limit of %d", res.OverLimit, ci.MaxSuggestions)
	}
	fmt.Fprintln(os.Stderr, line)
}

// buildSuggestions turns the recommendations --optimize applies on its own
// into line changes, largest saving first. Each one stands alone, so it is
// priced and written by itself. Removing a resource is never suggested, nor
// a schedule: it isn't an attribute in the source.
func buildSuggestions(cfg cliConfig, inputPath string, infra model.Infrastructure, sel finops.Selection) ([]ci.Suggestion, string, error) {
	root, err := gitRoot(inputPath)
	if err != nil {
		return nil, "", err
	}
	scope, err := repoPath(root, inputPath)
	if err != nil {
		return nil, "", err
	}

	var changes []tree.TargetChange
	var messages []string
	for _, rec := range sel.Uncapped() {
		for _, fix := range rec.Fixes() {
			if _, schedule := fix.Flags["hours-per-month"]; schedule || fix.Remove {
				continue
			}
			applied, _, _ := tree.BuildOptimizeChanges(infra, []finops.Recommendation{{Fix: fix}})
			for _, c := range applied {
				changes = append(changes, c)
				messages = append(messages, rec.Message)
			}
		}
	}
	if len(changes) == 0 {
		// Still tells an input without source apart, and lets the caller
		// clean up what an earlier run suggested.
		_, err := writeback.SourceEdits(inputPath, nil, infra, infra)
		return nil, scope, err
	}
	report, err := tree.RunWhatIfScenario(infra, changes, cfg.pricesPath, cfg.priceOverridesPath)
	if err != nil {
		return nil, "", err
	}
	savings := savingsByChange(changes, report.Changes)
	edits, err := writeback.SourceEdits(inputPath, changes, infra, report.SimulatedInfra)
	if err != nil {
		return nil, "", err
	}

	var out []ci.Suggestion
	for _, e := range edits {
		if savings[e.Change] < 0.005 {
			continue
		}
		path, err := repoPath(root, e.File)
		if err != nil {
			return nil, "", err
		}
		name := changes[e.Change].Target
		out = append(out, ci.Suggestion{
			Path: path, LocalFile: e.File, Line: e.Line, Old: e.Old, New: e.New,
			Target:  name,
			Text:    i18n.N("**Save ~$%.2f/month** on `%s`. %s", savings[e.Change], name, messages[e.Change]),
			Savings: savings[e.Change],
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Savings > out[j].Savings })
	return out, scope, nil
}

// savingsByChange adds up what each change of the scenario saved. The report
// lists one entry per flag it applied, in the scenario's order.
func savingsByChange(changes []tree.TargetChange, applied []tree.WhatIfChange) []float64 {
	out := make([]float64, len(changes))
	next := 0
	for i, c := range changes {
		for n := 0; n < len(c.Flags) && next < len(applied); n++ {
			if v, ok := c.Flags[applied[next].Flag]; !ok || strings.TrimSpace(v) != applied[next].Value {
				break
			}
			out[i] -= applied[next].DeltaMonthly
			next++
		}
	}
	return out
}

// gitRoot is the checkout path is in.
func gitRoot(path string) (string, error) {
	abs, err := realPath(path)
	if err != nil {
		return "", err
	}
	for dir := abs; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
		if dir == filepath.Dir(dir) {
			return "", i18n.Errorf("%s isn't in a git checkout", path)
		}
	}
}

// repoPath is path as GitHub names it: from the checkout, with slashes.
func repoPath(root, path string) (string, error) {
	abs, err := realPath(path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return "", err
	}
	if slices.Contains(strings.Split(rel, string(filepath.Separator)), "..") {
		return "", i18n.Errorf("%s is outside the checkout %s", path, root)
	}
	return filepath.ToSlash(rel), nil
}

func realPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
