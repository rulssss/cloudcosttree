package app

import (
	"context"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
)

// isWebhookURL reports whether an --export path is a webhook URL rather
// than a local file path — e.g. "slack:https://hooks.slack.com/services/..."
// (parseExportSpec splits on the first ":", so path already holds the full
// "https://..." string intact here).
func isWebhookURL(path string) bool {
	return strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://")
}

// postWebhook POSTs body to url; see export.PostWebhook (which never puts
// the secret URL in an error).
func postWebhook(ctx context.Context, url string, body []byte) error {
	return export.PostWebhook(ctx, url, body)
}
