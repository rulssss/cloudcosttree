package parser

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Terraform Cloud/Enterprise remote state input: `tfc://<org>/<workspace>`
// for app.terraform.io, or `tfe://<hostname>/<org>/<workspace>` for a
// self-hosted Terraform Enterprise install. This is treated as a positional
// config-path value, the same slot a local file path or directory already
// occupies — not a separate flag — so every command that already threads
// configPath/baselinePath/currentPath through unchanged (tree, analyze,
// diff, ci report/check/diff, history save, policy check) picks it up with
// no per-command wiring.
//
// The auth token comes from the TFE_TOKEN environment variable — the same
// variable `terraform login` and the official go-tfe client already use, so
// a shell or CI job already configured for the `terraform` CLI needs no new
// secret.
//
// No new parsing logic is needed: a workspace's current state version is a
// plain schema-v4 .tfstate file, so once fetched it's handed to
// loadTerraformStateBytes exactly like a local .tfstate file (see
// terraform_state.go) — the only new code is fetching those bytes.
const defaultTFCHostname = "app.terraform.io"

// IsTFCWorkspaceRef reports whether path is a tfc://.../... or
// tfe://.../.../... reference rather than a real filesystem path. Callers
// that would otherwise os.Stat the path (LoadInfrastructure, cmd/
// cloudcosttree's validateConfigPath) must check this first.
func IsTFCWorkspaceRef(path string) bool {
	return strings.HasPrefix(path, "tfc://") || strings.HasPrefix(path, "tfe://")
}

func parseTFCWorkspaceRef(path string) (hostname, org, workspace string, err error) {
	scheme, rest, _ := strings.Cut(path, "://")
	switch scheme {
	case "tfc":
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return "", "", "", i18n.Errorf("invalid %q — expected tfc://<org>/<workspace>", path)
		}
		return defaultTFCHostname, parts[0], parts[1], nil
	case "tfe":
		parts := strings.SplitN(rest, "/", 3)
		if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
			return "", "", "", i18n.Errorf("invalid %q — expected tfe://<hostname>/<org>/<workspace>", path)
		}
		return parts[0], parts[1], parts[2], nil
	default:
		return "", "", "", i18n.Errorf("unrecognized scheme in %q", path)
	}
}

// LoadTFCWorkspace fetches a Terraform Cloud/Enterprise workspace's current
// state version over the TFC/TFE HTTP API and prices it exactly like a local
// .tfstate file — see the package doc comment above.
func LoadTFCWorkspace(path string) (model.Infrastructure, error) {
	hostname, org, workspace, err := parseTFCWorkspaceRef(path)
	if err != nil {
		return model.Infrastructure{}, err
	}

	token := os.Getenv("TFE_TOKEN")
	if token == "" {
		return model.Infrastructure{}, i18n.Errorf("%s needs a Terraform Cloud/Enterprise API token in the TFE_TOKEN environment variable", path)
	}

	client := &tfcClient{baseURL: "https://" + hostname, token: token}

	workspaceID, err := client.workspaceID(org, workspace)
	if err != nil {
		return model.Infrastructure{}, i18n.Errorf("resolve workspace %s/%s on %s: %w", org, workspace, hostname, err)
	}

	stateURL, err := client.currentStateDownloadURL(workspaceID)
	if err != nil {
		return model.Infrastructure{}, i18n.Errorf("find current state version for workspace %s/%s: %w", org, workspace, err)
	}

	data, err := client.download(stateURL)
	if err != nil {
		return model.Infrastructure{}, i18n.Errorf("download state for workspace %s/%s: %w", org, workspace, err)
	}

	return loadTerraformStateBytes(data)
}

type tfcClient struct {
	baseURL string
	token   string
}

func (c *tfcClient) do(url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/vnd.api+json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, i18n.Errorf("%s: %s: %s", resp.Status, url, strings.TrimSpace(string(body)))
	}
	return resp, nil
}

func (c *tfcClient) workspaceID(org, workspace string) (string, error) {
	resp, err := c.do(fmt.Sprintf("%s/api/v2/organizations/%s/workspaces/%s", c.baseURL, org, workspace))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var body struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", i18n.Errorf("decode workspace response: %w", err)
	}
	if body.Data.ID == "" {
		return "", i18n.Errorf("workspace not found")
	}
	return body.Data.ID, nil
}

func (c *tfcClient) currentStateDownloadURL(workspaceID string) (string, error) {
	resp, err := c.do(fmt.Sprintf("%s/api/v2/workspaces/%s/current-state-version", c.baseURL, workspaceID))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var body struct {
		Data struct {
			Attributes struct {
				HostedStateDownloadURL string `json:"hosted-state-download-url"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", i18n.Errorf("decode state version response: %w", err)
	}
	if body.Data.Attributes.HostedStateDownloadURL == "" {
		return "", i18n.Errorf("workspace has no current state version yet — has it ever been applied?")
	}
	return body.Data.Attributes.HostedStateDownloadURL, nil
}

func (c *tfcClient) download(url string) ([]byte, error) {
	resp, err := c.do(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}
