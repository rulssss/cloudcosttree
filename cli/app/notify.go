package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// webhookRequestTimeout bounds a single Slack webhook POST — long enough for
// a slow network, short enough that a CLI run never hangs indefinitely on a
// dead/unreachable webhook.
const webhookRequestTimeout = 10 * time.Second

// isWebhookURL reports whether an --export path is a webhook URL rather
// than a local file path — e.g. "slack:https://hooks.slack.com/services/..."
// (parseExportSpec splits on the first ":", so path already holds the full
// "https://..." string intact here).
func isWebhookURL(path string) bool {
	return strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://")
}

// postWebhook POSTs body (a rendered export.Document, e.g. Slack Block Kit
// JSON) to url. Slack's Incoming Webhooks signal failure via HTTP status
// plus a plain-text body ("invalid_payload", "channel_not_found", ...), not
// a JSON error envelope, so — unlike pkg/license's client — this checks
// resp.StatusCode directly and folds the response body into the error.
func postWebhook(ctx context.Context, url string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: webhookRequestTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach the webhook: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("webhook returned %s: %s", resp.Status, strings.TrimSpace(string(respBody)))
	}
	return nil
}
