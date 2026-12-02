package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
)

func TestIsWebhookURL(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"https://hooks.slack.com/services/T00/B00/XXX", true},
		{"http://localhost:9000/webhook", true},
		{"", false},
		{"report.json", false},
		{"/tmp/out.json", false},
		{"ftp://example.com/x", false},
	}
	for _, c := range cases {
		if got := isWebhookURL(c.path); got != c.want {
			t.Errorf("isWebhookURL(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestPostWebhookSuccess(t *testing.T) {
	var gotMethod, gotContentType, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotContentType = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	if err := postWebhook(context.Background(), srv.URL, []byte(`{"text":"hi"}`)); err != nil {
		t.Fatalf("postWebhook: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if gotBody != `{"text":"hi"}` {
		t.Errorf("body = %q, want %q", gotBody, `{"text":"hi"}`)
	}
}

func TestPostWebhookNon2xxIncludesBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("invalid_payload"))
	}))
	defer srv.Close()

	err := postWebhook(context.Background(), srv.URL, []byte(`{}`))
	if err == nil {
		t.Fatal("expected an error for a 400 response, got nil")
	}
	if !strings.Contains(err.Error(), "invalid_payload") {
		t.Errorf("error %q does not include the response body", err.Error())
	}
}

func TestPostWebhookUnreachable(t *testing.T) {
	if err := postWebhook(context.Background(), "http://127.0.0.1:1", []byte(`{}`)); err == nil {
		t.Error("expected an error posting to an unreachable address, got nil")
	}
}

// TestExportReportPostsSlackToWebhookURL confirms exportReport, when given
// a "slack" format and a path that looks like a webhook URL, POSTs the
// rendered Block Kit payload there instead of trying to create a local file
// named after the URL.
func TestExportReportPostsSlackToWebhookURL(t *testing.T) {
	received := make(chan []byte, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		received <- b
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := cliConfig{exportFormat: string(export.FormatSlack), exportPath: srv.URL}
	doc := export.Document{Title: "CloudCostTree Report", GeneratedAt: time.Now()}

	exportReport(cfg, doc)

	select {
	case body := <-received:
		if !strings.Contains(string(body), "CloudCostTree Report") {
			t.Errorf("posted body does not contain the report title: %s", body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("exportReport did not POST to the webhook server")
	}
}

// TestWriteCIExportPostsSlackToWebhookURL is writeCIExport's counterpart to
// TestExportReportPostsSlackToWebhookURL — same routing decision, reached
// from the ci report/check/diff code path instead of tree/analyze/diff.
func TestWriteCIExportPostsSlackToWebhookURL(t *testing.T) {
	received := make(chan []byte, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		received <- b
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := cliConfig{exportFormat: string(export.FormatSlack), exportPath: srv.URL}
	doc := export.Document{Title: "CI Check", GeneratedAt: time.Now()}

	writeCIExport(cfg, doc)

	select {
	case body := <-received:
		if !strings.Contains(string(body), "CI Check") {
			t.Errorf("posted body does not contain the report title: %s", body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("writeCIExport did not POST to the webhook server")
	}
}
