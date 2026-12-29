package ci

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// commentRequestTimeout bounds a single PR/MR-comment API call — long
// enough for a slow network, short enough that a CI job never hangs
// indefinitely on an unreachable git host.
const commentRequestTimeout = 15 * time.Second

// Platform identifies which git host's PR/MR comment API "ci comment"
// should talk to. The four values here are exactly the four platforms
// CI.md already documents manual curl/jq scripts for — this package is
// that same logic, moved into the binary instead of copy-pasted per repo.
type Platform string

const (
	PlatformGitHub    Platform = "github"
	PlatformGitLab    Platform = "gitlab"
	PlatformAzure     Platform = "azure"
	PlatformBitbucket Platform = "bitbucket"
)

// Behavior controls what PostComment does when a previous CloudCostTree
// comment (identified by export.PRCommentMarker) already exists on the
// PR/MR.
type Behavior string

const (
	// BehaviorUpdate edits the existing comment in place, or creates one if
	// none exists yet — the default. Keeps a PR/MR at exactly one
	// CloudCostTree comment across every pipeline run, the same
	// find-by-marker-then-PUT-or-POST logic CI.md's own GitLab/Azure/
	// Bitbucket examples already implement by hand.
	BehaviorUpdate Behavior = "update"
	// BehaviorNew always posts a fresh comment, leaving any previous one
	// (and its now-stale numbers) in place.
	BehaviorNew Behavior = "new"
	// BehaviorDeleteAndNew removes every previous CloudCostTree comment
	// before posting a new one: a fresh comment (with its own
	// notification) instead of a silent edit, without piling up history.
	BehaviorDeleteAndNew Behavior = "delete-and-new"
)

// ParseBehavior normalizes a user-supplied -behavior flag value.
func ParseBehavior(raw string) (Behavior, error) {
	switch Behavior(strings.ToLower(strings.TrimSpace(raw))) {
	case "":
		return BehaviorUpdate, nil
	case BehaviorUpdate, BehaviorNew, BehaviorDeleteAndNew:
		return Behavior(strings.ToLower(strings.TrimSpace(raw))), nil
	default:
		return "", i18n.Errorf("unknown -behavior %q (use: update, new, delete-and-new)", raw)
	}
}

// CommentTarget names which PR/MR to post to and how to authenticate.
// Which fields matter depends on Platform — see the doc comment on each
// field. The CLI layer (cmd/cloudcosttree) is responsible for resolving
// every field's default from the platform's conventional CI environment
// variables (documented in CI.md) before building this struct; this
// package only ever sees final values, which keeps it directly testable
// against an httptest.Server via APIBase.
type CommentTarget struct {
	Platform Platform
	// Token authenticates the request: a GITHUB_TOKEN/GitHub App token, a
	// GitLab personal/project access token, an Azure DevOps OAuth access
	// token, or a Bitbucket Pipelines OAuth token, depending on Platform.
	Token string
	// APIBase is the REST API root: GitHub's "https://api.github.com" (or
	// a GitHub Enterprise Server root), GitLab's $CI_API_V4_URL, Azure
	// DevOps's collection URI ($SYSTEM_COLLECTIONURI), or Bitbucket's
	// "https://api.bitbucket.org/2.0". Always required — never defaulted
	// inside this package.
	APIBase string
	// PullRequest is the PR number (GitHub, Bitbucket), merge request IID
	// (GitLab), or pull request ID (Azure DevOps) to comment on.
	PullRequest string

	// Repo is GitHub's "owner/repo".
	Repo string

	// ProjectID is GitLab's numeric project ID or URL-encodable
	// "namespace/project" path.
	ProjectID string

	// AzureProject and AzureRepo are Azure DevOps's team project name and
	// repository name — APIBase (the collection URI) plus these two
	// together locate the repository the way a single "owner/repo" string
	// does for GitHub.
	AzureProject string
	AzureRepo    string

	// Workspace and RepoSlug are Bitbucket's workspace ID and repository
	// slug.
	Workspace string
	RepoSlug  string
}

// existingComment is one previously-posted comment/note/thread found by a
// platformClient's list, trimmed to the two things PostComment needs: an
// opaque ID to update/delete, and the body to check against
// export.PRCommentMarker.
type existingComment struct {
	ID   string
	Body string
}

// platformClient is the small set of operations every supported platform's
// comment API reduces to. Comment bodies are passed as plain strings — the
// caller (cmd/cloudcosttree) is responsible for rendering the report to
// Markdown (via pkg/export's FormatPRComment, whose PRCommentMarker this
// package's callers use to recognize "our" comments) before calling
// PostComment.
type platformClient interface {
	list(ctx context.Context, client *http.Client) ([]existingComment, error)
	create(ctx context.Context, client *http.Client, body string) error
	update(ctx context.Context, client *http.Client, id, body string) error
	delete(ctx context.Context, client *http.Client, id string) error
}

func newPlatformClient(target CommentTarget) (platformClient, error) {
	switch target.Platform {
	case PlatformGitHub:
		if target.Repo == "" || target.PullRequest == "" || target.Token == "" {
			return nil, i18n.Errorf("github comment target needs a repo, pull request number, and token")
		}
		return &githubClient{target: target}, nil
	case PlatformGitLab:
		if target.ProjectID == "" || target.PullRequest == "" || target.Token == "" {
			return nil, i18n.Errorf("gitlab comment target needs a project ID, merge request IID, and token")
		}
		return &gitlabClient{target: target}, nil
	case PlatformAzure:
		if target.AzureProject == "" || target.AzureRepo == "" || target.PullRequest == "" || target.Token == "" {
			return nil, i18n.Errorf("azure comment target needs an org URL, team project, repo, pull request ID, and token")
		}
		return &azureClient{target: target}, nil
	case PlatformBitbucket:
		if target.Workspace == "" || target.RepoSlug == "" || target.PullRequest == "" || target.Token == "" {
			return nil, i18n.Errorf("bitbucket comment target needs a workspace, repo slug, pull request ID, and token")
		}
		return &bitbucketClient{target: target}, nil
	default:
		return nil, i18n.Errorf("unknown comment platform %q (use: github, gitlab, azure, bitbucket)", target.Platform)
	}
}

// PostComment posts body (a rendered pr-comment Markdown report, expected
// to start with export.PRCommentMarker) to the PR/MR identified by target,
// applying behavior when a previous CloudCostTree comment is already
// present. Returns a short human-readable summary of what happened, for
// the CLI to print as a confirmation line.
func PostComment(ctx context.Context, target CommentTarget, behavior Behavior, marker, body string) (string, error) {
	pc, err := newPlatformClient(target)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: commentRequestTimeout}

	switch behavior {
	case BehaviorNew:
		if err := pc.create(ctx, client, body); err != nil {
			return "", err
		}
		return i18n.N("posted a new comment"), nil

	case BehaviorDeleteAndNew:
		existing, err := findAll(ctx, pc, client, marker)
		if err != nil {
			return "", err
		}
		for _, c := range existing {
			if err := pc.delete(ctx, client, c.ID); err != nil {
				return "", i18n.Errorf("deleting previous comment %s: %w", c.ID, err)
			}
		}
		if err := pc.create(ctx, client, body); err != nil {
			return "", err
		}
		if len(existing) == 0 {
			return i18n.N("posted a new comment (none existed yet)"), nil
		}
		return i18n.N("deleted %d previous comment(s) and posted a new one", len(existing)), nil

	default: // BehaviorUpdate
		id, found, err := findLatest(ctx, pc, client, marker)
		if err != nil {
			return "", err
		}
		if found {
			if err := pc.update(ctx, client, id, body); err != nil {
				return "", err
			}
			return i18n.N("updated the existing comment"), nil
		}
		if err := pc.create(ctx, client, body); err != nil {
			return "", err
		}
		return i18n.N("posted a new comment (none existed yet)"), nil
	}
}

// findLatest returns the most recently posted comment whose body starts
// with marker, if any — "most recent" meaning last in list order, which
// every platform below returns in creation order.
func findLatest(ctx context.Context, pc platformClient, client *http.Client, marker string) (id string, found bool, err error) {
	all, err := findAll(ctx, pc, client, marker)
	if err != nil {
		return "", false, err
	}
	if len(all) == 0 {
		return "", false, nil
	}
	return all[len(all)-1].ID, true, nil
}

func findAll(ctx context.Context, pc platformClient, client *http.Client, marker string) ([]existingComment, error) {
	all, err := pc.list(ctx, client)
	if err != nil {
		return nil, err
	}
	matches := make([]existingComment, 0, len(all))
	for _, c := range all {
		if strings.HasPrefix(c.Body, marker) {
			matches = append(matches, c)
		}
	}
	return matches, nil
}

// doJSON is the shared HTTP-plus-JSON plumbing every platformClient below
// uses: build a request with the given method/URL/JSON body, set headers,
// run it, and decode a JSON response into out (when non-nil). A non-2xx
// status becomes an error carrying the response body, the same way
// notify.go's postWebhook surfaces a Slack webhook failure.
func doJSON(ctx context.Context, client *http.Client, method, rawURL string, headers map[string]string, reqBody, out any) error {
	var reader io.Reader
	if reqBody != nil {
		buf, err := json.Marshal(reqBody)
		if err != nil {
			return i18n.Errorf("encoding request body: %w", err)
		}
		reader = bytes.NewReader(buf)
	}

	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return i18n.Errorf("build request: %w", err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		return i18n.Errorf("could not reach %s: %w", rawURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return i18n.Errorf("%s %s returned %s: %s", method, rawURL, resp.Status, strings.TrimSpace(string(respBody)))
	}

	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return i18n.Errorf("decoding response from %s: %w", rawURL, err)
	}
	return nil
}

// ---- GitHub ----

type githubClient struct{ target CommentTarget }

func (g *githubClient) headers() map[string]string {
	return map[string]string{
		"Authorization":        "Bearer " + g.target.Token,
		"Accept":               "application/vnd.github+json",
		"X-GitHub-Api-Version": "2022-11-28",
	}
}

func (g *githubClient) issueCommentsURL() string {
	return fmt.Sprintf("%s/repos/%s/issues/%s/comments?per_page=100", g.target.APIBase, g.target.Repo, g.target.PullRequest)
}

func (g *githubClient) list(ctx context.Context, client *http.Client) ([]existingComment, error) {
	var raw []struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
	}
	if err := doJSON(ctx, client, http.MethodGet, g.issueCommentsURL(), g.headers(), nil, &raw); err != nil {
		return nil, err
	}
	out := make([]existingComment, 0, len(raw))
	for _, c := range raw {
		out = append(out, existingComment{ID: strconv.FormatInt(c.ID, 10), Body: c.Body})
	}
	return out, nil
}

func (g *githubClient) create(ctx context.Context, client *http.Client, body string) error {
	return doJSON(ctx, client, http.MethodPost, g.issueCommentsURL(), g.headers(), map[string]string{"body": body}, nil)
}

func (g *githubClient) update(ctx context.Context, client *http.Client, id, body string) error {
	u := fmt.Sprintf("%s/repos/%s/issues/comments/%s", g.target.APIBase, g.target.Repo, id)
	return doJSON(ctx, client, http.MethodPatch, u, g.headers(), map[string]string{"body": body}, nil)
}

func (g *githubClient) delete(ctx context.Context, client *http.Client, id string) error {
	u := fmt.Sprintf("%s/repos/%s/issues/comments/%s", g.target.APIBase, g.target.Repo, id)
	return doJSON(ctx, client, http.MethodDelete, u, g.headers(), nil, nil)
}

// ---- GitLab ----

type gitlabClient struct{ target CommentTarget }

func (g *gitlabClient) headers() map[string]string {
	return map[string]string{"PRIVATE-TOKEN": g.target.Token}
}

func (g *gitlabClient) notesURL() string {
	return fmt.Sprintf("%s/projects/%s/merge_requests/%s/notes?per_page=100",
		g.target.APIBase, url.PathEscape(g.target.ProjectID), g.target.PullRequest)
}

func (g *gitlabClient) list(ctx context.Context, client *http.Client) ([]existingComment, error) {
	var raw []struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
	}
	if err := doJSON(ctx, client, http.MethodGet, g.notesURL(), g.headers(), nil, &raw); err != nil {
		return nil, err
	}
	out := make([]existingComment, 0, len(raw))
	for _, c := range raw {
		out = append(out, existingComment{ID: strconv.FormatInt(c.ID, 10), Body: c.Body})
	}
	return out, nil
}

func (g *gitlabClient) create(ctx context.Context, client *http.Client, body string) error {
	return doJSON(ctx, client, http.MethodPost, g.notesURL(), g.headers(), map[string]string{"body": body}, nil)
}

func (g *gitlabClient) noteURL(id string) string {
	return fmt.Sprintf("%s/projects/%s/merge_requests/%s/notes/%s",
		g.target.APIBase, url.PathEscape(g.target.ProjectID), g.target.PullRequest, id)
}

func (g *gitlabClient) update(ctx context.Context, client *http.Client, id, body string) error {
	return doJSON(ctx, client, http.MethodPut, g.noteURL(id), g.headers(), map[string]string{"body": body}, nil)
}

func (g *gitlabClient) delete(ctx context.Context, client *http.Client, id string) error {
	return doJSON(ctx, client, http.MethodDelete, g.noteURL(id), g.headers(), nil, nil)
}

// ---- Azure DevOps ----
//
// Azure Repos PR threads have no documented "delete a whole thread" or
// "edit a thread's original comment" REST endpoint (only individual
// comments can be added to/removed from a thread), so this client's
// semantics differ slightly from the other three: update() adds a new
// reply comment onto the existing thread rather than editing it in place
// (the same approach CI.md's own Azure Pipelines script already uses), and
// delete() removes every comment CloudCostTree itself posted into a
// thread rather than the thread object.
type azureClient struct{ target CommentTarget }

func (a *azureClient) headers() map[string]string {
	return map[string]string{"Authorization": "Bearer " + a.target.Token}
}

func (a *azureClient) threadsBase() string {
	base := strings.TrimSuffix(a.target.APIBase, "/")
	return fmt.Sprintf("%s/%s/_apis/git/repositories/%s/pullRequests/%s/threads",
		base, a.target.AzureProject, a.target.AzureRepo, a.target.PullRequest)
}

func (a *azureClient) list(ctx context.Context, client *http.Client) ([]existingComment, error) {
	var raw struct {
		Value []struct {
			ID       int64 `json:"id"`
			Comments []struct {
				ID      int64  `json:"id"`
				Content string `json:"content"`
			} `json:"comments"`
		} `json:"value"`
	}
	u := a.threadsBase() + "?api-version=7.1"
	if err := doJSON(ctx, client, http.MethodGet, u, a.headers(), nil, &raw); err != nil {
		return nil, err
	}
	out := make([]existingComment, 0, len(raw.Value))
	for _, t := range raw.Value {
		if len(t.Comments) == 0 {
			continue
		}
		out = append(out, existingComment{ID: strconv.FormatInt(t.ID, 10), Body: t.Comments[0].Content})
	}
	return out, nil
}

func (a *azureClient) create(ctx context.Context, client *http.Client, body string) error {
	u := a.threadsBase() + "?api-version=7.1"
	reqBody := map[string]any{
		"comments": []map[string]any{{"content": body, "commentType": 1}},
		"status":   1,
	}
	return doJSON(ctx, client, http.MethodPost, u, a.headers(), reqBody, nil)
}

// threadCommentsBase returns the un-query-stringed "…/threads/{id}/comments"
// URL for threadID, shared by update (POST to it) and delete (GET, then
// DELETE each "…/comments/{commentID}" under it).
func (a *azureClient) threadCommentsBase(threadID string) string {
	return fmt.Sprintf("%s/%s/comments", a.threadsBase(), threadID)
}

func (a *azureClient) update(ctx context.Context, client *http.Client, id, body string) error {
	u := a.threadCommentsBase(id) + "?api-version=7.1"
	reqBody := map[string]any{"content": body, "commentType": 1, "parentCommentId": 1}
	return doJSON(ctx, client, http.MethodPost, u, a.headers(), reqBody, nil)
}

func (a *azureClient) delete(ctx context.Context, client *http.Client, id string) error {
	var raw struct {
		Value []struct {
			ID int64 `json:"id"`
		} `json:"comments"`
	}
	base := a.threadCommentsBase(id)
	if err := doJSON(ctx, client, http.MethodGet, base+"?api-version=7.1", a.headers(), nil, &raw); err != nil {
		return err
	}
	for _, c := range raw.Value {
		u := fmt.Sprintf("%s/%d?api-version=7.1", base, c.ID)
		if err := doJSON(ctx, client, http.MethodDelete, u, a.headers(), nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// ---- Bitbucket ----

type bitbucketClient struct{ target CommentTarget }

func (b *bitbucketClient) headers() map[string]string {
	return map[string]string{"Authorization": "Bearer " + b.target.Token}
}

func (b *bitbucketClient) commentsURL() string {
	return fmt.Sprintf("%s/repositories/%s/%s/pullrequests/%s/comments?pagelen=100",
		b.target.APIBase, b.target.Workspace, b.target.RepoSlug, b.target.PullRequest)
}

func (b *bitbucketClient) list(ctx context.Context, client *http.Client) ([]existingComment, error) {
	var raw struct {
		Values []struct {
			ID      int64 `json:"id"`
			Content struct {
				Raw string `json:"raw"`
			} `json:"content"`
		} `json:"values"`
	}
	if err := doJSON(ctx, client, http.MethodGet, b.commentsURL(), b.headers(), nil, &raw); err != nil {
		return nil, err
	}
	out := make([]existingComment, 0, len(raw.Values))
	for _, c := range raw.Values {
		out = append(out, existingComment{ID: strconv.FormatInt(c.ID, 10), Body: c.Content.Raw})
	}
	return out, nil
}

func (b *bitbucketClient) create(ctx context.Context, client *http.Client, body string) error {
	reqBody := map[string]any{"content": map[string]string{"raw": body}}
	return doJSON(ctx, client, http.MethodPost, b.commentsURL(), b.headers(), reqBody, nil)
}

func (b *bitbucketClient) commentURL(id string) string {
	return fmt.Sprintf("%s/repositories/%s/%s/pullrequests/%s/comments/%s",
		b.target.APIBase, b.target.Workspace, b.target.RepoSlug, b.target.PullRequest, id)
}

func (b *bitbucketClient) update(ctx context.Context, client *http.Client, id, body string) error {
	reqBody := map[string]any{"content": map[string]string{"raw": body}}
	return doJSON(ctx, client, http.MethodPut, b.commentURL(id), b.headers(), reqBody, nil)
}

func (b *bitbucketClient) delete(ctx context.Context, client *http.Client, id string) error {
	return doJSON(ctx, client, http.MethodDelete, b.commentURL(id), b.headers(), nil, nil)
}
