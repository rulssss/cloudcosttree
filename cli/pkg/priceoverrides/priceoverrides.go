// Package priceoverrides implements CloudCostTree's "--price-overrides
// <file>" flag: a local, declarative YAML file letting anyone apply their
// own negotiated/EDP discount on top of the published price catalog,
// without an account or any hosted service — closing the gap this
// project's own README used to flag as "not implemented yet." Every
// dollar figure this tool computes still starts from a real, fetched AWS
// rate; this is a flat percentage multiplier applied on top of it, nothing
// more.
//
// Deliberately an MVP: a single flat discount_percent per service (and
// optionally region), not a model of how a real EDP's discount can vary by
// purchase type (on-demand vs. Reserved Instance vs. Savings Plan) — see
// the package's Load doc comment. A file absent, or a service/region this
// file says nothing about, changes nothing: cost.PriceCatalog.HourlyRate
// returns exactly the same on-demand rate it always has.
package priceoverrides

import (
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Override is one entry in a --price-overrides file: a flat discount for
// every resource of Service (a resource's own lowercased Type, e.g. "ec2",
// "rds", "ebs" — the same string cost.PriceCatalog.HourlyRate switches on),
// optionally scoped to one Region.
type Override struct {
	Service         string  `yaml:"service"`
	Region          string  `yaml:"region,omitempty"`
	DiscountPercent float64 `yaml:"discount_percent"`
}

// File is the parsed shape of a --price-overrides YAML file.
type File struct {
	Version   string     `yaml:"version"`
	Overrides []Override `yaml:"overrides"`
}

// Load reads and validates a --price-overrides file. Every entry must name
// a non-empty Service and a DiscountPercent in (0, 100] — a discount of
// exactly 0 is a no-op better expressed by omitting the entry, and nothing
// above 100% is meaningful (it would imply a negative price).
func Load(path string) (File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return File{}, i18n.Errorf("could not read price overrides file %s: %w", path, err)
	}

	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return File{}, i18n.Errorf("could not parse price overrides file %s: %w", path, err)
	}

	for i, o := range f.Overrides {
		label := strings.TrimSpace(o.Service)
		if label == "" {
			return File{}, i18n.Errorf("price overrides file %s: entry %d: missing \"service\"", path, i+1)
		}
		if o.DiscountPercent <= 0 || o.DiscountPercent > 100 {
			return File{}, i18n.Errorf("price overrides file %s: entry %d (service %q): discount_percent must be > 0 and <= 100, got %v", path, i+1, label, o.DiscountPercent)
		}
	}

	return f, nil
}

// ResolveForRegion collapses File down to the discount fraction (0-1, ready
// to multiply an hourly rate by) that actually applies to each service in
// pricingRegion — the one region a given analyze/tree/diff run's
// cost.PriceCatalog is already scoped to (see cost.LoadPriceCatalogForRegion).
// A region-specific entry always wins over a region-omitted (every-region)
// entry for the same service, regardless of which appears first in the
// file — resolved in two passes specifically so file order never matters.
func (f File) ResolveForRegion(pricingRegion string) map[string]float64 {
	pricingRegion = strings.ToLower(strings.TrimSpace(pricingRegion))
	result := make(map[string]float64, len(f.Overrides))

	for _, o := range f.Overrides {
		if strings.TrimSpace(o.Region) != "" {
			continue
		}
		result[normalizeService(o.Service)] = o.DiscountPercent / 100
	}
	for _, o := range f.Overrides {
		region := strings.ToLower(strings.TrimSpace(o.Region))
		if region == "" || region != pricingRegion {
			continue
		}
		result[normalizeService(o.Service)] = o.DiscountPercent / 100
	}

	return result
}

// UnusedServices are the services f discounts that no resource of any infra
// has, sorted: a misspelled one ("ec22") discounts nothing.
func (f File) UnusedServices(infras ...model.Infrastructure) []string {
	used := map[string]bool{}
	var walk func([]model.Resource)
	walk = func(resources []model.Resource) {
		for _, r := range resources {
			used[strings.ToLower(r.Type)] = true
			walk(r.Children)
		}
	}
	for _, infra := range infras {
		walk(infra.Resources)
	}
	var out []string
	for _, o := range f.Overrides {
		if s := normalizeService(o.Service); !used[s] {
			used[s] = true // listed once
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func normalizeService(service string) string {
	return strings.ToLower(strings.TrimSpace(service))
}
