package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// DefaultCatalogURL is where the maintainer-published price catalog lives:
// refreshed periodically by this project's own GitHub Action (using AWS
// credentials that only ever live in that automation, via UpdateCatalog)
// and served here as a plain public file — no AWS account needed to read
// it. This is what the public "update-prices" CLI command, and the
// automatic 15-day refresh, both fetch.
const DefaultCatalogURL = "https://raw.githubusercontent.com/rulssss/cloudcosttree/main/data/prices.json"

// FetchPublished downloads and parses the catalog published at url (an
// empty url defaults to DefaultCatalogURL).
func FetchPublished(ctx context.Context, url string) (cost.PriceCatalogFile, error) {
	if url == "" {
		url = DefaultCatalogURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return cost.PriceCatalogFile{}, fmt.Errorf("build request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return cost.PriceCatalogFile{}, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return cost.PriceCatalogFile{}, fmt.Errorf("fetch %s: unexpected status %s", url, resp.Status)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return cost.PriceCatalogFile{}, fmt.Errorf("read response from %s: %w", url, err)
	}

	var file cost.PriceCatalogFile
	if err := json.Unmarshal(body, &file); err != nil {
		return cost.PriceCatalogFile{}, fmt.Errorf("parse catalog from %s: %w", url, err)
	}
	if len(file.EC2Hourly) == 0 && len(file.Regions) == 0 {
		return cost.PriceCatalogFile{}, fmt.Errorf("catalog at %s looks empty or malformed", url)
	}

	return file, nil
}

// UpdatePublished downloads the catalog published at url and writes it to
// outputPath (atomically — see cost.WriteCatalogFile), leaving the existing
// file untouched if the download or parse fails. This is the no-AWS-account
// implementation behind the public "update-prices" command and the
// automatic 15-day refresh; the AWS-credentialed generator is UpdateCatalog.
func UpdatePublished(ctx context.Context, url, outputPath string) (cost.PriceCatalogMetadata, error) {
	file, err := FetchPublished(ctx, url)
	if err != nil {
		return cost.PriceCatalogMetadata{}, err
	}
	if err := cost.WriteCatalogFile(outputPath, file); err != nil {
		return cost.PriceCatalogMetadata{}, err
	}
	return file.Metadata, nil
}
