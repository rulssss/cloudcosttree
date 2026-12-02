package parser

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsTFCWorkspaceRef(t *testing.T) {
	cases := map[string]bool{
		"tfc://my-org/my-workspace":          true,
		"tfe://tfe.internal/my-org/my-space": true,
		"./my-infra.tf":                      false,
		"/abs/path/main.tf":                  false,
		"my-infra.tfstate":                   false,
	}
	for path, want := range cases {
		if got := IsTFCWorkspaceRef(path); got != want {
			t.Errorf("IsTFCWorkspaceRef(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestParseTFCWorkspaceRef(t *testing.T) {
	t.Run("tfc scheme defaults to app.terraform.io", func(t *testing.T) {
		hostname, org, workspace, err := parseTFCWorkspaceRef("tfc://my-org/my-workspace")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if hostname != defaultTFCHostname || org != "my-org" || workspace != "my-workspace" {
			t.Errorf("got (%q, %q, %q), want (%q, my-org, my-workspace)", hostname, org, workspace, defaultTFCHostname)
		}
	})

	t.Run("tfe scheme carries an explicit hostname", func(t *testing.T) {
		hostname, org, workspace, err := parseTFCWorkspaceRef("tfe://tfe.internal.example.com/my-org/my-workspace")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if hostname != "tfe.internal.example.com" || org != "my-org" || workspace != "my-workspace" {
			t.Errorf("got (%q, %q, %q), want (tfe.internal.example.com, my-org, my-workspace)", hostname, org, workspace)
		}
	})

	badRefs := []string{
		"tfc://only-org",
		"tfc:///missing-org",
		"tfe://only-hostname/org",
		"s3://wrong-scheme/org/workspace",
	}
	for _, ref := range badRefs {
		if _, _, _, err := parseTFCWorkspaceRef(ref); err == nil {
			t.Errorf("parseTFCWorkspaceRef(%q) = nil error, want an error", ref)
		}
	}
}

// TestTFCClientFetchesStateFromWorkspace exercises the real HTTP call chain
// (resolve workspace ID -> current-state-version -> download) against a
// fake TFC/TFE API, confirming the fetched bytes reach
// loadTerraformStateBytes unchanged — the same conversion path a local
// .tfstate file already uses (see TestLoadTerraformStateBytes in
// terraform_state_test.go).
func TestTFCClientFetchesStateFromWorkspace(t *testing.T) {
	const wantToken = "test-tfe-token"
	var stateDownloadURL string

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/organizations/my-org/workspaces/my-workspace", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+wantToken {
			t.Errorf("workspace lookup: Authorization header = %q, want Bearer %s", got, wantToken)
		}
		fmt.Fprint(w, `{"data": {"id": "ws-abc123"}}`)
	})
	mux.HandleFunc("/api/v2/workspaces/ws-abc123/current-state-version", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data": {"attributes": {"hosted-state-download-url": %q}}}`, stateDownloadURL)
	})
	mux.HandleFunc("/download/state", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, sampleStateWithID)
	})

	server := httptest.NewServer(mux)
	defer server.Close()
	stateDownloadURL = server.URL + "/download/state"

	client := &tfcClient{baseURL: server.URL, token: wantToken}

	workspaceID, err := client.workspaceID("my-org", "my-workspace")
	if err != nil {
		t.Fatalf("workspaceID: %v", err)
	}
	if workspaceID != "ws-abc123" {
		t.Fatalf("workspaceID = %q, want ws-abc123", workspaceID)
	}

	gotURL, err := client.currentStateDownloadURL(workspaceID)
	if err != nil {
		t.Fatalf("currentStateDownloadURL: %v", err)
	}
	if gotURL != stateDownloadURL {
		t.Fatalf("currentStateDownloadURL = %q, want %q", gotURL, stateDownloadURL)
	}

	data, err := client.download(gotURL)
	if err != nil {
		t.Fatalf("download: %v", err)
	}

	infra, err := loadTerraformStateBytes(data)
	if err != nil {
		t.Fatalf("loadTerraformStateBytes on fetched bytes: %v", err)
	}
	if len(infra.Resources) == 0 {
		t.Fatal("infra.Resources is empty, want at least the aws_instance from sampleStateWithID")
	}
}

func TestTFCClientMissingToken(t *testing.T) {
	t.Setenv("TFE_TOKEN", "")
	if _, err := LoadTFCWorkspace("tfc://my-org/my-workspace"); err == nil {
		t.Error("LoadTFCWorkspace with no TFE_TOKEN = nil error, want an error")
	}
}
