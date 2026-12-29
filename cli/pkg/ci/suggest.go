package ci

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// Suggestion is a saving as a replacement of lines in a file of the pull
// request, posted as a GitHub suggested change.
type Suggestion struct {
	Path      string // in the repository, with slashes
	LocalFile string // the same file on disk, as it was analyzed
	Line      int    // first line replaced
	Old, New  []string
	Target    string // the resource
	Text      string // Markdown shown above the change, made by i18n.N
	Savings   float64
}

// SuggestionsResult is what PostSuggestions did.
type SuggestionsResult struct {
	Posted, Updated, Deleted int
	// Elsewhere: savings whose lines aren't in the pull request's diff, or
	// whose file isn't the one the pull request has.
	Elsewhere int
	// OverLimit: savings left out by MaxSuggestions.
	OverLimit int
}

// MaxSuggestions is the most open suggestions a pull request gets.
const MaxSuggestions = 10

const suggestionMarkerPrefix = "<!-- cloudcosttree-suggestion "

var suggestionMarkerRE = regexp.MustCompile(`^<!-- cloudcosttree-suggestion ([0-9a-f]+) ([0-9a-f]+) -->`)

// key identifies a suggestion between runs: the same change to the same
// resource. The amount isn't in it, so a new price updates the comment.
func (s Suggestion) key() string {
	return shortHash(s.Path, s.Target, strings.Join(s.Old, "\n"), strings.Join(s.New, "\n"))
}

// forTeam is a text in the language of what the pull request's readers get.
func forTeam(text func() string) (out string) {
	_ = i18n.ForTeam(func() error { out = text(); return nil })
	return out
}

func shortHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:8])
}

func (s Suggestion) body(scope string) string {
	return fmt.Sprintf("%s%s %s -->\n%s\n\n```suggestion\n%s\n```\n",
		suggestionMarkerPrefix, scope, s.key(), forTeam(func() string { return i18n.Tr(s.Text) }), strings.Join(s.New, "\n"))
}

// suggestable: GitHub's fence and line endings can carry the change as is.
func (s Suggestion) suggestable() bool {
	text := strings.Join(append(append([]string{}, s.Old...), s.New...), "\n")
	return len(s.Old) > 0 && !strings.Contains(text, "```") && !strings.Contains(text, "\r")
}

// PostSuggestions leaves suggestions, most valuable first, as one review on
// the pull request, and brings the ones from earlier runs up to date: a new
// amount edits the comment, and a saving that is gone deletes it, unless
// somebody replied or its lines have changed since (as when it was accepted).
// One that is still there is never posted twice, so one that was dismissed
// stays dismissed. scope names what was analyzed (the folder): a run only
// edits or deletes its own scope's comments.
func PostSuggestions(ctx context.Context, target CommentTarget, scope string, suggestions []Suggestion) (SuggestionsResult, error) {
	var res SuggestionsResult
	if target.Platform != PlatformGitHub {
		return res, i18n.Errorf("suggested changes only work on GitHub")
	}
	if target.Repo == "" || target.PullRequest == "" || target.Token == "" {
		return res, i18n.Errorf("suggested changes need a repo, a pull request number and a token")
	}
	g := &githubClient{target: target}
	client := &http.Client{Timeout: commentRequestTimeout}
	scope = shortHash(scope)

	var pr struct {
		State string `json:"state"`
		Head  struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := doJSON(ctx, client, http.MethodGet, g.pullURL(""), g.headers(), nil, &pr); err != nil {
		return res, err
	}
	if pr.State != "open" {
		return res, nil
	}
	comments, err := g.reviewComments(ctx, client)
	if err != nil {
		return res, err
	}

	replied := map[int64]bool{}
	for _, c := range comments {
		if c.InReplyTo != 0 {
			replied[c.InReplyTo] = true
		}
	}
	wanted := map[string]Suggestion{}
	for _, s := range suggestions {
		wanted[s.key()] = s
	}
	posted := map[string]bool{}
	open := 0
	for _, c := range comments {
		m := suggestionMarkerRE.FindStringSubmatch(c.Body)
		if m == nil || c.InReplyTo != 0 {
			continue
		}
		outdated := c.Line == nil
		s, still := wanted[m[2]]
		switch own := m[1] == scope; {
		case own && still && outdated && !replied[c.ID]:
			// It can't be accepted any more: replace it.
			if err := g.deleteReviewComment(ctx, client, c.ID); err != nil {
				return res, err
			}
		case own && !still && !outdated && !replied[c.ID]:
			if err := g.deleteReviewComment(ctx, client, c.ID); err != nil {
				return res, err
			}
			res.Deleted++
		default:
			posted[m[2]] = true
			if outdated {
				continue
			}
			open++
			if body := s.body(scope); own && still && strings.TrimSpace(body) != strings.TrimSpace(strings.ReplaceAll(c.Body, "\r\n", "\n")) {
				if err := doJSON(ctx, client, http.MethodPatch, g.reviewCommentURL(c.ID), g.headers(), map[string]string{"body": body}, nil); err != nil {
					return res, err
				}
				res.Updated++
			}
		}
	}

	var pending []Suggestion
	for _, s := range suggestions {
		if posted[s.key()] {
			continue
		}
		posted[s.key()] = true
		pending = append(pending, s)
	}
	if len(pending) == 0 {
		return res, nil
	}
	diff, err := g.diffLines(ctx, client)
	if err != nil {
		return res, err
	}

	sameFile := map[string]bool{}
	taken := map[string]bool{}
	var review []map[string]any
	var total float64
	for _, s := range pending {
		if !s.suggestable() || !diff[s.Path].holds(s) {
			res.Elsewhere++
			continue
		}
		same, checked := sameFile[s.Path]
		if !checked {
			if same, err = g.headFileIs(ctx, client, s, pr.Head.SHA); err != nil {
				return res, err
			}
			sameFile[s.Path] = same
		}
		if !same {
			res.Elsewhere++
			continue
		}
		if open+len(review) >= MaxSuggestions {
			res.OverLimit++
			continue
		}
		// Two changes to the same line can't both be accepted.
		clash := false
		for i := range s.Old {
			clash = clash || taken[s.Path+":"+strconv.Itoa(s.Line+i)]
		}
		if clash {
			res.Elsewhere++
			continue
		}
		for i := range s.Old {
			taken[s.Path+":"+strconv.Itoa(s.Line+i)] = true
		}
		comment := map[string]any{"path": s.Path, "body": s.body(scope), "side": "RIGHT", "line": s.Line + len(s.Old) - 1}
		if len(s.Old) > 1 {
			comment["start_line"], comment["start_side"] = s.Line, "RIGHT"
		}
		review = append(review, comment)
		total += s.Savings
	}
	if len(review) == 0 {
		return res, nil
	}
	found := forTeam(func() string {
		return i18n.Plural(len(review), "CloudCostTree found %d saving you can accept here: ~$%.2f/month.", "CloudCostTree found %d savings you can accept here: ~$%.2f/month.", len(review), total)
	})
	err = doJSON(ctx, client, http.MethodPost, g.pullURL("/reviews"), g.headers(), map[string]any{
		"commit_id": pr.Head.SHA,
		"event":     "COMMENT",
		"body":      found,
		"comments":  review,
	}, nil)
	if err != nil {
		return res, err
	}
	res.Posted = len(review)
	return res, nil
}

func (g *githubClient) pullURL(path string) string {
	return fmt.Sprintf("%s/repos/%s/pulls/%s%s", g.target.APIBase, g.target.Repo, g.target.PullRequest, path)
}

func (g *githubClient) reviewCommentURL(id int64) string {
	return fmt.Sprintf("%s/repos/%s/pulls/comments/%d", g.target.APIBase, g.target.Repo, id)
}

func (g *githubClient) deleteReviewComment(ctx context.Context, client *http.Client, id int64) error {
	return doJSON(ctx, client, http.MethodDelete, g.reviewCommentURL(id), g.headers(), nil, nil)
}

type reviewComment struct {
	ID        int64  `json:"id"`
	Body      string `json:"body"`
	Line      *int   `json:"line"` // null once the lines have changed
	InReplyTo int64  `json:"in_reply_to_id"`
}

func (g *githubClient) reviewComments(ctx context.Context, client *http.Client) ([]reviewComment, error) {
	return allPages[reviewComment](ctx, g, client, g.pullURL("/comments"))
}

// allPages reads a list until a page isn't full. 30 pages of 100 is what
// GitHub gives of a pull request's files.
func allPages[T any](ctx context.Context, g *githubClient, client *http.Client, listURL string) ([]T, error) {
	var all []T
	for page := 1; page <= 30; page++ {
		var items []T
		if err := doJSON(ctx, client, http.MethodGet, fmt.Sprintf("%s?per_page=100&page=%d", listURL, page), g.headers(), nil, &items); err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) < 100 {
			break
		}
	}
	return all, nil
}

// diffLine is a line of the pull request's version of a file that its diff
// shows, changed or not: the ones a comment can be on.
type diffLine struct {
	hunk int
	text string
}

type fileDiff map[int]diffLine

// holds: the diff shows every line s replaces, in one hunk and with the text
// s expects.
func (d fileDiff) holds(s Suggestion) bool {
	for i, old := range s.Old {
		l, ok := d[s.Line+i]
		if !ok || l.text != old || l.hunk != d[s.Line].hunk {
			return false
		}
	}
	return true
}

func (g *githubClient) diffLines(ctx context.Context, client *http.Client) (map[string]fileDiff, error) {
	type file struct {
		Filename string `json:"filename"`
		Patch    string `json:"patch"` // missing when it's binary or too large
	}
	files, err := allPages[file](ctx, g, client, g.pullURL("/files"))
	if err != nil {
		return nil, err
	}
	out := make(map[string]fileDiff, len(files))
	for _, f := range files {
		out[f.Filename] = parsePatch(f.Patch)
	}
	return out, nil
}

var hunkRE = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

func parsePatch(patch string) fileDiff {
	lines := fileDiff{}
	hunk, next := 0, 0
	for _, l := range strings.Split(patch, "\n") {
		if m := hunkRE.FindStringSubmatch(l); m != nil {
			hunk++
			next, _ = strconv.Atoi(m[1])
			continue
		}
		if hunk == 0 || l == "" {
			continue
		}
		if l[0] == ' ' || l[0] == '+' {
			lines[next] = diffLine{hunk: hunk, text: l[1:]}
			next++
		}
	}
	return lines
}

// headFileIs: the file analyzed is the pull request's own. A checkout of the
// merge with the base branch can have other lines, and the numbers wouldn't
// be the pull request's.
func (g *githubClient) headFileIs(ctx context.Context, client *http.Client, s Suggestion, sha string) (bool, error) {
	local, err := os.ReadFile(s.LocalFile)
	if err != nil {
		return false, err
	}
	segments := strings.Split(s.Path, "/")
	for i := range segments {
		segments[i] = url.PathEscape(segments[i])
	}
	var file struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"` // "none" over 1 MB
	}
	u := fmt.Sprintf("%s/repos/%s/contents/%s?ref=%s", g.target.APIBase, g.target.Repo, strings.Join(segments, "/"), url.QueryEscape(sha))
	if err := doJSON(ctx, client, http.MethodGet, u, g.headers(), nil, &file); err != nil {
		return false, err
	}
	if file.Encoding != "base64" {
		return false, nil
	}
	head, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(file.Content, "\n", ""))
	return err == nil && string(head) == string(local), nil
}
