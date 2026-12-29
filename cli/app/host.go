package app

import (
	"io"

	"github.com/rulssss/cloudcosttree/cli/internal/buildinfo"
	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/edition"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// cliHost lends the linked edition the CLI's own error/notice printing,
// colors, flag normalization and estimate pipeline (see edition.Host), so
// edition code reports exactly like the rest of the CLI.
type cliHost struct{}

func init() { edition.SetHost(cliHost{}) }

func (cliHost) PrintError(format string, args ...any) { printError(format, args...) }

func (cliHost) PrintNotice(w io.Writer, label, format string, args ...any) {
	printNotice(w, label, format, args...)
}

func (cliHost) Colors() edition.Colors {
	return edition.Colors{Bold: colorBold, Yellow: colorYellow, Reset: colorReset}
}

func (cliHost) NormalizeLongFlags(args []string) []string { return normalizeLongFlags(args) }

func (cliHost) OpenURL(rawURL string) error { return openURL(rawURL) }

func (cliHost) AutoRefreshPriceCatalog(pricesPath string) string {
	return autoRefreshPriceCatalogIfStale(pricesPath)
}

func (cliHost) ValidateConfigPath(path string) error { return validateConfigPath(path) }

func (cliHost) LoadAndEstimate(configPath, pricesPath, paramsPath, usagePath, priceOverridesPath string, override edition.PreEstimateFunc) (model.Infrastructure, cost.Breakdown, error) {
	var fn func(model.Infrastructure, string) (model.Infrastructure, error)
	if override != nil {
		fn = override
	}
	return loadAndEstimate(configPath, pricesPath, paramsPath, usagePath, priceOverridesPath, fn)
}

func (cliHost) LoadAndEstimateNoted(configPath, pricesPath, paramsPath, usagePath, priceOverridesPath string) (model.Infrastructure, cost.Breakdown, string, error) {
	return loadAndEstimateNoted(configPath, pricesPath, mcpFiles{ParamsPath: paramsPath, UsagePath: usagePath, PriceOverridesPath: priceOverridesPath})
}

func (cliHost) InputNotes(pricesPath, paramsPath, usagePath, priceOverridesPath string, infras ...model.Infrastructure) []string {
	return mcpFiles{ParamsPath: paramsPath, UsagePath: usagePath, PriceOverridesPath: priceOverridesPath}.inputNotes(pricesPath, infras...)
}

func (cliHost) InferRegion(infra model.Infrastructure) string {
	return inferInfrastructureRegion(infra)
}

func (cliHost) CollectRegions(infra model.Infrastructure) []string {
	return collectDistinctResourceRegions(infra)
}

func (cliHost) Version() string { return buildinfo.Resolved() }

// parseEditionCommand dispatches "license"/"policy"/"guard"/"org" to the linked
// edition. The returned config runs the command after Startup (mode
// modeEditionCommand); help and usage errors finish here, exactly like
// every other command's parser.
func parseEditionCommand(name string, args []string) (cliConfig, bool) {
	cmd, ok := edition.Current().Command(name)
	if !ok {
		printError("'cloudcosttree %s' is available in the official CloudCostTree build: %s", name, edition.RootsURL)
		return cliConfig{}, false
	}
	run, ok := cmd.Parse(args)
	if run == nil {
		if ok {
			return cliConfig{mode: modeHelp}, true
		}
		return cliConfig{}, false
	}
	return cliConfig{mode: modeEditionCommand, editionRun: run}, true
}
