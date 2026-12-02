package ci

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const testMarker = "<!-- cloudcosttree-report -->"

func TestParseBehavior(t *testing.T) {
	cases := []struct {
		in      string
		want    Behavior
		wantErr bool
	}{
		{"", BehaviorUpdate, false},
		{"update", BehaviorUpdate, false},
		{"UPDATE", BehaviorUpdate, false},
		{"new", BehaviorNew, false},
		{"delete-and-new", BehaviorDeleteAndNew, false},
		{" delete-and-new ", BehaviorDeleteAndNew, false},
		{"hide-and-new", "", true},
		{"bogus", "", true},
	}
	for _, c := range cases {
		got, err := ParseBehavior(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseBehavior(%q): expected error, got %q", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseBehavior(%q): unexpected error: %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("ParseBehavior(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// recordingServer is a minimal in-memory mock of a git host's comment API:
// it stores comments keyed by id in creation order and answers list/create/
// update/delete the way each platformClient's requests expect, letting
// PostComment's behavior logic (find-by-marker, update-in-place, delete)
// be exercised without a real network call.
type recordingServer struct {
	mu       sync.Mutex
	nextID   int64
	comments map[int64]string // id -> body, in insertion order via order
	order    []int64
}

func newRecordingServer() *recordingServer {
	return &recordingServer{comments: map[int64]string{}}
}

func (s *recordingServer) create(body string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	id := s.nextID
	s.comments[id] = body
	s.order = append(s.order, id)
	return id
}

func (s *recordingServer) bodies() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.order))
	for _, id := range s.order {
		if b, ok := s.comments[id]; ok {
			out = append(out, b)
		}
	}
	return out
}

func TestGitHubPostComment(t *testing.T) {
	srv := newRecordingServer()
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/widgets/issues/42/comments", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok123" {
			t.Errorf("missing/wrong Authorization header: %q", r.Header.Get("Authorization"))
		}
		switch r.Method {
		case http.MethodGet:
			srv.mu.Lock()
			type item struct {
				ID   int64  `json:"id"`
				Body string `json:"body"`
			}
			var items []item
			for _, id := range srv.order {
				items = append(items, item{ID: id, Body: srv.comments[id]})
			}
			srv.mu.Unlock()
			_ = json.NewEncoder(w).Encode(items)
		case http.MethodPost:
			var body struct {
				Body string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			srv.create(body.Body)
			w.WriteHeader(http.StatusCreated)
		default:
			t.Fatalf("unexpected method %s on comments collection", r.Method)
		}
	})
	mux.HandleFunc("/repos/acme/widgets/issues/comments/", func(w http.ResponseWriter, r *http.Request) {
		idStr := strings.TrimPrefix(r.URL.Path, "/repos/acme/widgets/issues/comments/")
		id := mustParseInt64(t, idStr)
		switch r.Method {
		case http.MethodPatch:
			var body struct {
				Body string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			srv.mu.Lock()
			srv.comments[id] = body.Body
			srv.mu.Unlock()
		case http.MethodDelete:
			srv.mu.Lock()
			delete(srv.comments, id)
			srv.mu.Unlock()
		default:
			t.Fatalf("unexpected method %s on single comment", r.Method)
		}
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	target := CommentTarget{
		Platform:    PlatformGitHub,
		Token:       "tok123",
		APIBase:     ts.URL,
		Repo:        "acme/widgets",
		PullRequest: "42",
	}

	// First run: no existing comment, "update" behavior creates one.
	msg, err := PostComment(context.Background(), target, BehaviorUpdate, testMarker, testMarker+"\nv1")
	if err != nil {
		t.Fatalf("first PostComment: %v", err)
	}
	if !strings.Contains(msg, "none existed yet") {
		t.Errorf("expected a 'created' message, got %q", msg)
	}
	if got := srv.bodies(); len(got) != 1 || got[0] != testMarker+"\nv1" {
		t.Fatalf("after first post, bodies = %v", got)
	}

	// Second run: "update" should edit the existing comment, not add one.
	msg, err = PostComment(context.Background(), target, BehaviorUpdate, testMarker, testMarker+"\nv2")
	if err != nil {
		t.Fatalf("second PostComment: %v", err)
	}
	if !strings.Contains(msg, "updated") {
		t.Errorf("expected an 'updated' message, got %q", msg)
	}
	if got := srv.bodies(); len(got) != 1 || got[0] != testMarker+"\nv2" {
		t.Fatalf("after update, bodies = %v", got)
	}

	// "new" always adds another comment.
	msg, err = PostComment(context.Background(), target, BehaviorNew, testMarker, testMarker+"\nv3")
	if err != nil {
		t.Fatalf("new PostComment: %v", err)
	}
	if !strings.Contains(msg, "posted a new comment") {
		t.Errorf("expected a 'posted a new comment' message, got %q", msg)
	}
	if got := srv.bodies(); len(got) != 2 {
		t.Fatalf("after 'new', expected 2 comments, got %v", got)
	}

	// "delete-and-new" removes both previous marker comments and posts one.
	msg, err = PostComment(context.Background(), target, BehaviorDeleteAndNew, testMarker, testMarker+"\nv4")
	if err != nil {
		t.Fatalf("delete-and-new PostComment: %v", err)
	}
	if !strings.Contains(msg, "deleted 2 previous") {
		t.Errorf("expected a 'deleted 2 previous' message, got %q", msg)
	}
	if got := srv.bodies(); len(got) != 1 || got[0] != testMarker+"\nv4" {
		t.Fatalf("after delete-and-new, bodies = %v", got)
	}
}

func mustParseInt64(t *testing.T, s string) int64 {
	t.Helper()
	var n int64
	for _, r := range s {
		if r < '0' || r > '9' {
			t.Fatalf("not a plain integer id: %q", s)
		}
		n = n*10 + int64(r-'0')
	}
	return n
}

func TestGitLabPostComment(t *testing.T) {
	srv := newRecordingServer()
	mux := http.NewServeMux()
	// A plain numeric project ID sidesteps url.PathEscape entirely (a
	// namespace/project path like "group/proj" would need one, but
	// exercising the stdlib's own escaping isn't this test's job — Go
	// 1.22+'s ServeMux also treats a raw "%2F" in the request path
	// specially, which would make a mux pattern here fragile either way).
	notesPath := "/projects/123/merge_requests/7/notes"
	mux.HandleFunc(notesPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "glpat" {
			t.Errorf("missing/wrong PRIVATE-TOKEN header: %q", r.Header.Get("PRIVATE-TOKEN"))
		}
		switch r.Method {
		case http.MethodGet:
			type item struct {
				ID   int64  `json:"id"`
				Body string `json:"body"`
			}
			var items []item
			srv.mu.Lock()
			for _, id := range srv.order {
				items = append(items, item{ID: id, Body: srv.comments[id]})
			}
			srv.mu.Unlock()
			_ = json.NewEncoder(w).Encode(items)
		case http.MethodPost:
			var body struct {
				Body string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			srv.create(body.Body)
		default:
			t.Fatalf("unexpected method %s", r.Method)
		}
	})
	mux.HandleFunc(notesPath+"/", func(w http.ResponseWriter, r *http.Request) {
		idStr := strings.TrimPrefix(r.URL.Path, notesPath+"/")
		id := mustParseInt64(t, idStr)
		switch r.Method {
		case http.MethodPut:
			var body struct {
				Body string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			srv.mu.Lock()
			srv.comments[id] = body.Body
			srv.mu.Unlock()
		case http.MethodDelete:
			srv.mu.Lock()
			delete(srv.comments, id)
			srv.mu.Unlock()
		default:
			t.Fatalf("unexpected method %s", r.Method)
		}
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	target := CommentTarget{
		Platform:    PlatformGitLab,
		Token:       "glpat",
		APIBase:     ts.URL,
		ProjectID:   "123",
		PullRequest: "7",
	}

	if _, err := PostComment(context.Background(), target, BehaviorUpdate, testMarker, testMarker+"\nv1"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := PostComment(context.Background(), target, BehaviorUpdate, testMarker, testMarker+"\nv2"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if got := srv.bodies(); len(got) != 1 || got[0] != testMarker+"\nv2" {
		t.Fatalf("bodies = %v", got)
	}
}

func TestAzurePostComment(t *testing.T) {
	type comment struct {
		ID      int64  `json:"id"`
		Content string `json:"content"`
	}
	type thread struct {
		ID       int64     `json:"id"`
		Comments []comment `json:"comments"`
	}
	var mu sync.Mutex
	var threads []thread
	var nextThreadID, nextCommentID int64

	mux := http.NewServeMux()
	base := "/proj/_apis/git/repositories/repo/pullRequests/9/threads"
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			mu.Lock()
			resp := struct {
				Value []thread `json:"value"`
			}{Value: threads}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(resp)
		case http.MethodPost:
			var reqBody struct {
				Comments []struct {
					Content string `json:"content"`
				} `json:"comments"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			mu.Lock()
			nextThreadID++
			nextCommentID++
			threads = append(threads, thread{ID: nextThreadID, Comments: []comment{{ID: nextCommentID, Content: reqBody.Comments[0].Content}}})
			mu.Unlock()
		default:
			t.Fatalf("unexpected method %s on threads", r.Method)
		}
	})
	mux.HandleFunc(base+"/", func(w http.ResponseWriter, r *http.Request) {
		// Path shapes: {base}/{threadID}/comments or {base}/{threadID}/comments/{commentID}
		rest := strings.TrimPrefix(r.URL.Path, base+"/")
		parts := strings.Split(rest, "/")
		threadID := mustParseInt64(t, parts[0])

		mu.Lock()
		defer mu.Unlock()
		idx := -1
		for i, th := range threads {
			if th.ID == threadID {
				idx = i
				break
			}
		}
		if idx == -1 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		switch {
		case len(parts) == 2 && parts[1] == "comments" && r.Method == http.MethodPost:
			var reqBody struct {
				Content string `json:"content"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			nextCommentID++
			threads[idx].Comments = append(threads[idx].Comments, comment{ID: nextCommentID, Content: reqBody.Content})
		case len(parts) == 2 && parts[1] == "comments" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(struct {
				Value []comment `json:"comments"`
			}{Value: threads[idx].Comments})
		case len(parts) == 3 && parts[1] == "comments" && r.Method == http.MethodDelete:
			commentID := mustParseInt64(t, parts[2])
			kept := threads[idx].Comments[:0]
			for _, c := range threads[idx].Comments {
				if c.ID != commentID {
					kept = append(kept, c)
				}
			}
			threads[idx].Comments = kept
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	target := CommentTarget{
		Platform:     PlatformAzure,
		Token:        "azuretok",
		APIBase:      ts.URL,
		AzureProject: "proj",
		AzureRepo:    "repo",
		PullRequest:  "9",
	}

	// First run creates a new thread.
	msg, err := PostComment(context.Background(), target, BehaviorUpdate, testMarker, testMarker+"\nv1")
	if err != nil {
		t.Fatalf("first PostComment: %v", err)
	}
	if !strings.Contains(msg, "none existed yet") {
		t.Errorf("expected creation message, got %q", msg)
	}
	if len(threads) != 1 {
		t.Fatalf("expected 1 thread, got %d", len(threads))
	}

	// Second run finds the thread by its first comment's marker and adds a
	// reply instead of opening a new thread.
	msg, err = PostComment(context.Background(), target, BehaviorUpdate, testMarker, testMarker+"\nv2")
	if err != nil {
		t.Fatalf("second PostComment: %v", err)
	}
	if !strings.Contains(msg, "updated") {
		t.Errorf("expected update message, got %q", msg)
	}
	if len(threads) != 1 {
		t.Fatalf("expected still 1 thread, got %d", len(threads))
	}
	if len(threads[0].Comments) != 2 {
		t.Fatalf("expected 2 comments in the thread, got %d", len(threads[0].Comments))
	}
}

func TestBitbucketPostComment(t *testing.T) {
	srv := newRecordingServer()
	mux := http.NewServeMux()
	base := "/repositories/ws/repo/pullrequests/3/comments"
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer bbtok" {
			t.Errorf("missing/wrong Authorization header: %q", r.Header.Get("Authorization"))
		}
		switch r.Method {
		case http.MethodGet:
			type item struct {
				ID      int64 `json:"id"`
				Content struct {
					Raw string `json:"raw"`
				} `json:"content"`
			}
			var items []item
			srv.mu.Lock()
			for _, id := range srv.order {
				it := item{ID: id}
				it.Content.Raw = srv.comments[id]
				items = append(items, it)
			}
			srv.mu.Unlock()
			_ = json.NewEncoder(w).Encode(struct {
				Values []item `json:"values"`
			}{Values: items})
		case http.MethodPost:
			var reqBody struct {
				Content struct {
					Raw string `json:"raw"`
				} `json:"content"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			srv.create(reqBody.Content.Raw)
		default:
			t.Fatalf("unexpected method %s", r.Method)
		}
	})
	mux.HandleFunc(base+"/", func(w http.ResponseWriter, r *http.Request) {
		idStr := strings.TrimPrefix(r.URL.Path, base+"/")
		id := mustParseInt64(t, idStr)
		switch r.Method {
		case http.MethodPut:
			var reqBody struct {
				Content struct {
					Raw string `json:"raw"`
				} `json:"content"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			srv.mu.Lock()
			srv.comments[id] = reqBody.Content.Raw
			srv.mu.Unlock()
		default:
			t.Fatalf("unexpected method %s", r.Method)
		}
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	target := CommentTarget{
		Platform:    PlatformBitbucket,
		Token:       "bbtok",
		APIBase:     ts.URL,
		Workspace:   "ws",
		RepoSlug:    "repo",
		PullRequest: "3",
	}

	if _, err := PostComment(context.Background(), target, BehaviorUpdate, testMarker, testMarker+"\nv1"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := PostComment(context.Background(), target, BehaviorUpdate, testMarker, testMarker+"\nv2"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if got := srv.bodies(); len(got) != 1 || got[0] != testMarker+"\nv2" {
		t.Fatalf("bodies = %v", got)
	}
}

func TestNewPlatformClientValidation(t *testing.T) {
	if _, err := newPlatformClient(CommentTarget{Platform: PlatformGitHub}); err == nil {
		t.Error("expected error for github target missing repo/pr/token")
	}
	if _, err := newPlatformClient(CommentTarget{Platform: Platform("bogus")}); err == nil {
		t.Error("expected error for unknown platform")
	}
}
