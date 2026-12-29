package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
	"github.com/rulssss/cloudcosttree/cli/pkg/usagefile"
)

const bestPracticesDir = "../../examples/best-practices"

// loadedTemplate is a template as the parser reads it from its plan, kept in
// testdata so the checks below need no terraform and no network.
// pro/official's policy test reads it too.
type loadedTemplate struct {
	MainTFSHA256   string               `json:"main_tf_sha256"`
	Infrastructure model.Infrastructure `json:"infrastructure"`
}

// loadTemplate returns the template's infrastructure from testdata. With
// CCT_TEMPLATES_LIVE_TEST=1 it plans the template with the real terraform
// (which downloads its providers) and rewrites the testdata.
func loadTemplate(t *testing.T, name, env string) model.Infrastructure {
	t.Helper()
	dir := filepath.Join(bestPracticesDir, name)
	main, err := os.ReadFile(filepath.Join(dir, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(strings.ReplaceAll(string(main), "\r\n", "\n")))
	hash := hex.EncodeToString(sum[:])
	fixture := filepath.Join("testdata", "best-practices", name+"-"+env+".json")

	if os.Getenv("CCT_TEMPLATES_LIVE_TEST") != "" {
		work := t.TempDir()
		if err := os.CopyFS(work, os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TF_VAR_environment", env)
		infra, err := parser.LoadInfrastructureWith(work, "", parser.LoadOptions{Offline: true, Kind: "terraform"})
		if err != nil {
			t.Fatal(err)
		}
		infra.Name = name
		raw, err := json.MarshalIndent(loadedTemplate{hash, infra}, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fixture, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	var loaded loadedTemplate
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.MainTFSHA256 != hash {
		t.Fatalf("%s/main.tf changed: rewrite its testdata with CCT_TEMPLATES_LIVE_TEST=1 go test ./app -run TestBestPractice", name)
	}
	return loaded.Infrastructure
}

// The templates practice what the FinOps rules preach: the only savings the
// tool still finds are the ones their READMEs explain, and everything in them
// has a price.
func TestBestPracticeTemplates(t *testing.T) {
	if _, err := os.Stat(bestPracticesDir); os.IsNotExist(err) {
		t.Skip("no examples/ beside cli/")
	}
	// What the README of each template explains.
	explained := map[string][]string{
		"serverless-api-dev":  nil,
		"serverless-api-prod": nil,
		"static-site-dev":     nil,
		"static-site-prod":    nil,
		"web-app-dev":         nil,
		"web-app-prod":        {finops.TopicMultiAZCandidate},
	}
	dirs, err := filepath.Glob(filepath.Join(bestPracticesDir, "*", "main.tf"))
	if err != nil || len(dirs)*2 != len(explained) {
		t.Fatalf("templates = %v, %v; want each one in the list above", dirs, err)
	}
	catalog, err := cost.LoadPriceCatalogForRegion(mcpTestPrices, "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range dirs {
		name := filepath.Base(filepath.Dir(path))
		for _, env := range []string{"dev", "prod"} {
			t.Run(name+"-"+env, func(t *testing.T) {
				infra := loadTemplate(t, name, env)

				usage, err := usagefile.Load(filepath.Join(bestPracticesDir, name, "usage-"+env+".yaml"))
				if err != nil {
					t.Fatal(err)
				}
				if len(usage.UnknownFields) > 0 {
					t.Errorf("unknown usage fields: %v", usage.UnknownFields)
				}
				matched := usagefile.MatchedAddresses(infra, usage)
				for address := range usage.Resources {
					if !matched[address] {
						t.Errorf("the usage file names %s, which the template doesn't have", address)
					}
				}
				infra = usagefile.Apply(infra, usage)

				recs, err := finops.GenerateFinOpsRecommendations(infra, mcpTestPrices, "")
				if err != nil {
					t.Fatal(err)
				}
				var got []string
				for _, r := range recs {
					if r.EstimatedSavings > 0 {
						got = append(got, r.Topic)
					}
				}
				if want := explained[name+"-"+env]; !slices.Equal(got, want) {
					t.Errorf("savings found = %v, want only the explained %v", got, want)
				}

				var walk func([]model.Resource)
				walk = func(resources []model.Resource) {
					for _, r := range resources {
						if _, err := catalog.HourlyRate(r); err != nil {
							t.Errorf("%s has no price: %v", r.Address, err)
						}
						walk(r.Children)
					}
				}
				walk(infra.Resources)
			})
		}
	}
}
