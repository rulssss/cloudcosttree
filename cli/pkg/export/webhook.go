package export

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// WebhookTimeout bounds a single webhook POST: long enough for a slow
// network, short enough that a run never hangs on a dead webhook.
const WebhookTimeout = 10 * time.Second

// PostWebhook POSTs body (e.g. a FormatSlack rendering) to a webhook URL.
// Slack's Incoming Webhooks signal failure with the HTTP status plus a
// plain-text body ("invalid_payload", "channel_not_found", ...), so this
// checks the status and folds that body into the error.
//
// A webhook URL is a secret (whoever has it can post), so no error from
// here contains it: a network failure is reported by its cause only, not
// Go's *url.Error text, which repeats the full URL.
func PostWebhook(ctx context.Context, webhookURL string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return i18n.Errorf("build webhook request: the webhook URL is not valid")
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: WebhookTimeout}
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return i18n.Errorf("could not reach the webhook: %s", strings.ReplaceAll(err.Error(), webhookURL, "<webhook URL>"))
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if detail := strings.TrimSpace(string(respBody)); detail != "" {
			return i18n.Errorf("webhook returned %s: %s", resp.Status, detail)
		}
		return i18n.Errorf("webhook returned %s", resp.Status)
	}
	return nil
}
