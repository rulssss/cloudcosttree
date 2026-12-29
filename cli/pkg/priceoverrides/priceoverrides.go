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
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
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
// above 100% is meaningful (it would imply a negative price). A key it
// doesn't know is an error too: ignoring a misspelled "region" would give
// the discount to every region.
func Load(path string) (File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return File{}, i18n.Errorf("could not read price overrides file %s: %w", path, err)
	}

	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return File{}, i18n.Errorf("could not parse price overrides file %s: %w", path, err)
	}

	if err := checkKeys(path, data); err != nil {
		return File{}, err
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

var (
	fileKeys     = []string{"version", "overrides"}
	overrideKeys = []string{"service", "region", "discount_percent"}
)

// checkKeys returns an error naming the first key of the file it doesn't
// know.
func checkKeys(path string, data []byte) error {
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return i18n.Errorf("could not parse price overrides file %s: %w", path, err)
	}
	if k := unknownKey(raw, fileKeys); k != "" {
		return i18n.Errorf("price overrides file %s: unknown key %q (the keys are %s)", path, k, strings.Join(fileKeys, ", "))
	}
	entries, _ := raw["overrides"].([]any)
	for i, e := range entries {
		entry, _ := e.(map[string]any)
		if k := unknownKey(entry, overrideKeys); k != "" {
			return i18n.Errorf("price overrides file %s: entry %d: unknown key %q (the keys are %s)", path, i+1, k, strings.Join(overrideKeys, ", "))
		}
	}
	return nil
}

// unknownKey is the first key of m, in order, that isn't one of known.
func unknownKey(m map[string]any, known []string) string {
	first := ""
	for k := range m {
		if !slices.Contains(known, k) && (first == "" || k < first) {
			first = k
		}
	}
	return first
}

// Apply loads the file at path and gives each catalog the discounts of its
// region. Without a path it does nothing.
func Apply(path string, catalogs map[string]*cost.PriceCatalog) error {
	if path == "" {
		return nil
	}
	f, err := Load(path)
	if err != nil {
		return err
	}
	for _, c := range catalogs {
		// Not the map's key: that one is "" when nothing says the region,
		// and the prices are then the default region's.
		c.ApplyPriceOverrides(f.ResolveForRegion(c.Region()))
	}
	return nil
}

// ResolveForRegion collapses File down to the discount fraction (0-1, ready
// to multiply an hourly rate by) that actually applies to each service in
// pricingRegion — the one region a given analyze/tree/diff run's
// cost.PriceCatalog is already scoped to (see cost.LoadPriceCatalogForRegion).
// A region-specific entry always wins over a region-omitted (every-region)
// entry for the same service, regardless of which appears first in the
// file — resolved in two passes specifically so file order never matters.
func (f File) ResolveForRegion(pricingRegion string) map[string]float64 {
	pricingRegion = normalize(pricingRegion)
	result := make(map[string]float64, len(f.Overrides))

	for _, o := range f.Overrides {
		if strings.TrimSpace(o.Region) != "" {
			continue
		}
		result[normalize(o.Service)] = o.DiscountPercent / 100
	}
	for _, o := range f.Overrides {
		region := normalize(o.Region)
		if region == "" || region != pricingRegion {
			continue
		}
		result[normalize(o.Service)] = o.DiscountPercent / 100
	}

	return result
}

// Unused are the entries of f that discount nothing in infras, sorted: the
// services no resource has (a misspelled "ec22"), and "ec2 (us-esat-1)" for
// a service that has resources but none in that region. defaultRegion is the
// one of an infrastructure that doesn't say its own.
func (f File) Unused(defaultRegion string, infras ...model.Infrastructure) (services, regions []string) {
	usedServices, used := map[string]bool{}, map[[2]string]bool{}
	for _, infra := range infras {
		infraRegion := normalize(infra.Region)
		if infraRegion == "" {
			infraRegion = normalize(defaultRegion)
		}
		var walk func([]model.Resource)
		walk = func(resources []model.Resource) {
			for _, r := range resources {
				region := normalize(r.Region)
				if region == "" {
					region = infraRegion
				}
				usedServices[normalize(r.Type)] = true
				used[[2]string{normalize(r.Type), region}] = true
				walk(r.Children)
			}
		}
		walk(infra.Resources)
	}
	for _, o := range f.Overrides {
		service, region := normalize(o.Service), normalize(o.Region)
		switch {
		case !usedServices[service]:
			services = append(services, service)
		case region != "" && !used[[2]string{service, region}]:
			regions = append(regions, service+" ("+region+")")
		}
	}
	sort.Strings(services)
	sort.Strings(regions)
	return slices.Compact(services), slices.Compact(regions)
}

// HasRegions reports whether an entry is for one region only.
func (f File) HasRegions() bool {
	return slices.ContainsFunc(f.Overrides, func(o Override) bool { return normalize(o.Region) != "" })
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
