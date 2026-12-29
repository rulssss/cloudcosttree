package app

import (
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
	"github.com/rulssss/cloudcosttree/cli/pkg/priceoverrides"
	"github.com/rulssss/cloudcosttree/cli/pkg/usagefile"
)

// inputNotes says what in the local files (--usage, --price-overrides,
// --params) changed nothing or isn't known: a misspelled name would
// otherwise be ignored in silence. infras are every version the run priced
// (both sides of a diff, a what-if's before and after), so an entry is
// reported only when none of them has its resource. A file that doesn't
// load gives no note: the estimate already failed on it.
func (f mcpFiles) inputNotes(pricesPath string, infras ...model.Infrastructure) []string {
	var notes []string
	if f.UsagePath != "" {
		if file, err := usagefile.Load(f.UsagePath); err == nil {
			notes = append(notes, unknownUsageFieldsNote(file)...)
			matched := map[string]bool{}
			for _, infra := range infras {
				for k := range usagefile.MatchedAddresses(infra, file) {
					matched[k] = true
				}
			}
			var unmatched []string
			for k := range file.Resources {
				if !matched[k] {
					unmatched = append(unmatched, k)
				}
			}
			if len(unmatched) > 0 {
				sort.Strings(unmatched)
				notes = append(notes, i18n.N("Usage file entries that match no resource, so they changed nothing: %s. A key is the resource's address, or its name when the report shows no address.", shortList(unmatched)))
			}
		}
	}
	if f.PriceOverridesPath != "" {
		if file, err := priceoverrides.Load(f.PriceOverridesPath); err == nil {
			// Read only when it decides something: the catalog is big.
			defaultRegion := ""
			if file.HasRegions() && slices.ContainsFunc(infras, func(i model.Infrastructure) bool { return i.Region == "" }) {
				if meta, err := cost.LoadMetadata(pricesPath); err == nil {
					defaultRegion = meta.Region
				}
			}
			services, regions := file.Unused(defaultRegion, infras...)
			if len(services) > 0 {
				notes = append(notes, i18n.N("Price overrides for services no resource here has, so they changed nothing: %s. A service is the resource's type as the report shows it (ec2, rds, ebs).", shortList(services)))
			}
			if len(regions) > 0 {
				notes = append(notes, i18n.N("Price overrides for a region with no resource of that service here, so they changed nothing: %s. Check the region's name if you expected a discount.", shortList(regions)))
			}
		}
	}
	if names, err := parser.PreviousValueParams(f.ParamsPath); err == nil && len(names) > 0 {
		notes = append(notes, i18n.N("The parameters file keeps the deployed value of %s (UsePreviousValue) without saying which it is: the template's default was used, or none if it has no default. Put the real value in the file if the price depends on it.", shortList(names)))
	}
	return notes
}

// unknownUsageFieldsNote is the note about the usage file's misspelled
// fields, empty when it has none.
func unknownUsageFieldsNote(file usagefile.File) []string {
	if len(file.UnknownFields) == 0 {
		return nil
	}
	return []string{i18n.N("Usage file fields that don't exist, so they changed nothing: %s. \"cloudcosttree usage init --for <path>\" writes the right ones for each resource.", shortList(file.UnknownFields))}
}

func shortList(names []string) string {
	shown := strings.Join(names[:min(len(names), mcpMaxCaveats)], ", ")
	if more := len(names) - mcpMaxCaveats; more > 0 {
		return i18n.N("%s and %d more", shown, more)
	}
	return shown
}

// printInputNotes prints inputNotes for a CLI run, on stderr.
func printInputNotes(cfg cliConfig, infras ...model.Infrastructure) {
	files := mcpFiles{UsagePath: cfg.usagePath, PriceOverridesPath: cfg.priceOverridesPath, ParamsPath: cfg.paramsPath}
	for _, n := range files.inputNotes(cfg.pricesPath, infras...) {
		printNotice(os.Stderr, "note", "%s", n)
	}
}

// withInputNotes adds inputNotes to an MCP tool's summary.
func (f mcpFiles) withInputNotes(summary, pricesPath string, infras ...model.Infrastructure) string {
	for _, n := range f.inputNotes(pricesPath, infras...) {
		summary += "\n" + n
	}
	return summary
}
