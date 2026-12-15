package export

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPostWebhookNeverPutsTheURLInAnError(t *testing.T) {
	const secret = "/services/T000/B000/SECRETTOKEN"
	// Unreachable: Go's error text would carry the full URL.
	err := PostWebhook(context.Background(), "http://127.0.0.1:1"+secret, []byte(`{}`))
	if err == nil || strings.Contains(err.Error(), "SECRETTOKEN") || !strings.Contains(err.Error(), "could not reach the webhook") {
		t.Errorf("err = %v", err)
	}
	// Rejected by the server: its body is shown, the URL is not.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("Content-Type") != "application/json" || string(b) != `{"a":1}` {
			w.WriteHeader(http.StatusTeapot)
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "no_service")
	}))
	defer srv.Close()
	err = PostWebhook(context.Background(), srv.URL+secret, []byte(`{"a":1}`))
	if err == nil || strings.Contains(err.Error(), "SECRETTOKEN") || !strings.Contains(err.Error(), "404 Not Found: no_service") {
		t.Errorf("err = %v", err)
	}
	if err := PostWebhook(context.Background(), "::not a url::"+secret, nil); err == nil || strings.Contains(err.Error(), "SECRETTOKEN") {
		t.Errorf("err = %v", err)
	}

	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer empty.Close()
	if err := PostWebhook(context.Background(), empty.URL, nil); err == nil || err.Error() != "webhook returned 404 Not Found" {
		t.Errorf("empty body: %v", err)
	}
}
