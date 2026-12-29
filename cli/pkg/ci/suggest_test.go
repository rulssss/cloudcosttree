package ci

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakePR is a pull request on a GitHub API: its files, head and review
// comments, with what the client did to them.
type fakePR struct {
	state    string
	patch    string
	head     string // main.tf on the pull request's branch
	comments []map[string]any
	reviews  []map[string]any
	patched  map[string]string
	deleted  []string
}

func (f *fakePR) serve(t *testing.T) string {
	t.Helper()
	f.patched = map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/o/r/pulls/7":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": f.state, "head": map[string]string{"sha": "abc"}})
		case "GET /repos/o/r/pulls/7/comments":
			_ = json.NewEncoder(w).Encode(f.comments)
		case "GET /repos/o/r/pulls/7/files":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"filename": "infra/main.tf", "patch": f.patch}, {"filename": "logo.png"}})
		case "GET /repos/o/r/contents/infra/main.tf":
			if r.URL.Query().Get("ref") != "abc" {
				t.Errorf("file read at %q, want the head", r.URL.Query().Get("ref"))
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(f.head))})
		case "POST /repos/o/r/pulls/7/reviews":
			var review map[string]any
			_ = json.NewDecoder(r.Body).Decode(&review)
			f.reviews = append(f.reviews, review)
			fmt.Fprint(w, "{}")
		case "PATCH /repos/o/r/pulls/comments/" + id:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.patched[id] = body["body"]
			fmt.Fprint(w, "{}")
		case "DELETE /repos/o/r/pulls/comments/" + id:
			f.deleted = append(f.deleted, id)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

const suggestSource = "a\nb\nc\nd\ne\nf\ng\nh\n"

// The diff shows lines 2-4 (3 is new) and 7-8.
const suggestPatch = "@@ -2,2 +2,3 @@ x\n b\n+c\n-old\n d\n@@ -6,1 +7,2 @@\n g\n+h\n\\ No newline at end of file"

func suggestion(t *testing.T, line int, old, new string) Suggestion {
	t.Helper()
	file := filepath.Join(t.TempDir(), "main.tf")
	if err := os.WriteFile(file, []byte(suggestSource), 0o644); err != nil {
		t.Fatal(err)
	}
	return Suggestion{Path: "infra/main.tf", LocalFile: file, Line: line, Old: strings.Split(old, "\n"), New: strings.Split(new, "\n"), Target: old, Text: "Save $5", Savings: 5}
}

func post(t *testing.T, f *fakePR, s ...Suggestion) SuggestionsResult {
	t.Helper()
	if f.state == "" {
		f.state = "open"
	}
	if f.patch == "" {
		f.patch, f.head = suggestPatch, suggestSource
	}
	target := CommentTarget{Platform: PlatformGitHub, APIBase: f.serve(t), Repo: "o/r", PullRequest: "7", Token: "tok"}
	res, err := PostSuggestions(context.Background(), target, "infra", s)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPostSuggestionsOneReview(t *testing.T) {
	f := &fakePR{}
	res := post(t, f,
		suggestion(t, 2, "b\nc", "b\nC\nnew"),
		suggestion(t, 8, "h", "H"),
		suggestion(t, 3, "c", "other"), // the first one already changes line 3
		suggestion(t, 5, "e", "E"),     // not in the diff
		suggestion(t, 4, "d\ne", "D"),  // half in the diff
		suggestion(t, 7, "x", "X"),     // the diff has another text there
	)
	if want := (SuggestionsResult{Posted: 2, Elsewhere: 4}); res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}
	if len(f.reviews) != 1 || f.reviews[0]["event"] != "COMMENT" || f.reviews[0]["commit_id"] != "abc" {
		t.Fatalf("reviews = %+v, want one comment review on the head", f.reviews)
	}
	if body := f.reviews[0]["body"]; body != "CloudCostTree found 2 savings you can accept here: ~$10.00/month." {
		t.Errorf("review body = %q", body)
	}
	comments := f.reviews[0]["comments"].([]any)
	first, second := comments[0].(map[string]any), comments[1].(map[string]any)
	if first["path"] != "infra/main.tf" || first["start_line"] != 2.0 || first["line"] != 3.0 || first["side"] != "RIGHT" || first["start_side"] != "RIGHT" {
		t.Errorf("two-line comment = %+v", first)
	}
	if !strings.HasSuffix(first["body"].(string), " -->\nSave $5\n\n```suggestion\nb\nC\nnew\n```\n") {
		t.Errorf("body = %q", first["body"])
	}
	if _, ranged := second["start_line"]; ranged || second["line"] != 8.0 {
		t.Errorf("one-line comment = %+v", second)
	}
}

func TestPostSuggestionsLaterRuns(t *testing.T) {
	infra, other := shortHash("infra"), shortHash("other")
	kept, gone := suggestion(t, 3, "c", "C"), suggestion(t, 2, "b", "B")
	cheaper := kept
	cheaper.Text = "Save $4"
	line := 3
	comment := func(id int, s Suggestion, scope string, line *int) map[string]any {
		return map[string]any{"id": id, "body": s.body(scope), "line": line}
	}
	reply := map[string]any{"id": 99, "body": "no, thanks", "line": 3, "in_reply_to_id": 1}

	for _, c := range []struct {
		name     string
		comments []map[string]any
		want     SuggestionsResult
		deleted  int
	}{
		{"same", []map[string]any{comment(1, kept, infra, &line)}, SuggestionsResult{}, 0},
		{"new amount", []map[string]any{comment(1, cheaper, infra, &line)}, SuggestionsResult{Updated: 1}, 0},
		{"another folder's is left alone", []map[string]any{comment(1, cheaper, other, &line), comment(2, gone, other, &line)}, SuggestionsResult{}, 0},
		{"gone", []map[string]any{comment(1, kept, infra, &line), comment(2, gone, infra, &line)}, SuggestionsResult{Deleted: 1}, 1},
		{"gone, with a reply", []map[string]any{comment(1, gone, infra, &line), reply, comment(2, kept, infra, &line)}, SuggestionsResult{}, 0},
		{"accepted", []map[string]any{comment(1, gone, infra, nil), comment(2, kept, infra, &line)}, SuggestionsResult{}, 0},
		{"its lines moved on", []map[string]any{comment(1, kept, infra, nil)}, SuggestionsResult{Posted: 1}, 1},
		{"somebody else's comment", []map[string]any{{"id": 1, "body": "nice", "line": 3}}, SuggestionsResult{Posted: 1}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakePR{comments: c.comments}
			if res := post(t, f, kept); res != c.want || len(f.deleted) != c.deleted || len(f.patched) != c.want.Updated {
				t.Errorf("result = %+v, deleted %v, patched %v; want %+v, %d deleted", res, f.deleted, f.patched, c.want, c.deleted)
			}
		})
	}
}

func TestPostSuggestionsLeavesOut(t *testing.T) {
	s := suggestion(t, 3, "c", "C")
	if f := (&fakePR{state: "closed"}); post(t, f, s) != (SuggestionsResult{}) || f.reviews != nil {
		t.Error("posted on a closed pull request")
	}
	// The checkout is the merge with a base branch that has other lines.
	if f := (&fakePR{patch: suggestPatch, head: "a\nb\nc\nd\n"}); post(t, f, s) != (SuggestionsResult{Elsewhere: 1}) {
		t.Error("posted on a file that isn't the pull request's")
	}
	crlf := s
	crlf.New = []string{"C\r"}
	if f := (&fakePR{}); post(t, f, crlf) != (SuggestionsResult{Elsewhere: 1}) {
		t.Error("posted a change with Windows line endings")
	}
	var many []Suggestion
	for i := range MaxSuggestions + 2 {
		m := s
		m.Target, m.Line = fmt.Sprint(i), i+1
		m.Old = []string{"x"}
		many = append(many, m)
	}
	source := strings.Repeat("x\n", len(many))
	for i := range many {
		if err := os.WriteFile(many[i].LocalFile, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f := &fakePR{patch: "@@ -0,0 +1,12 @@\n" + strings.TrimSuffix(strings.Repeat("+x\n", len(many)), "\n"), head: source}
	if res := post(t, f, many...); res != (SuggestionsResult{Posted: MaxSuggestions, OverLimit: 2}) {
		t.Errorf("result = %+v, want the limit", res)
	}
}
