package app

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/helpflags"
)

// TestEveryParsedFlagIsInItsHelp fails when a command starts accepting a
// flag its --help doesn't name. Each parse...CLI function is matched with
// the help it prints; the flags come from the parser's own source (see
// pkg/helpflags), so a new `case arg == "-x"` without a help line fails here.
func TestEveryParsedFlagIsInItsHelp(t *testing.T) {
	helps := map[string]func(){
		"parseTreeCLI":              printTreeUsage,
		"parseAnalyzeCLI":           printAnalyzeUsage,
		"parseDiffCLI":              printDiffUsage,
		"parseUpdatePricesCLI":      printUpdatePricesUsage,
		"parseGeneratePricesCLI":    printGeneratePricesUsage,
		"parseListInstanceTypesCLI": printListInstanceTypesUsage,
		"parseCICLI":                printCIUsage,
		"parseCIReportCLI":          printCIUsage,
		"parseCICheckCLI":           printCIUsage,
		"parseCIDiffCLI":            printCIUsage,
		"parseCICommentCLI":         printCICommentUsage,
		"parseHistoryCLI":           printHistoryUsage,
		"parseHistorySaveCLI":       printHistoryUsage,
		"parseHistoryListCLI":       printHistoryUsage,
		"parseHistoryTrendCLI":      printHistoryUsage,
		"parseHistoryCompareCLI":    printHistoryUsage,
		"parseHistoryDeleteCLI":     printHistoryUsage,
		"parseHistoryExportCLI":     printHistoryUsage,
		"parseHistoryImportCLI":     printHistoryUsage,
		"parseIAMCLI":               printIAMUsage,
		"parseMCPCLI":               printMCPHelp,
		"parseUsageFileCLI":         printUsageFileHelp,
		"parseUsageFileInitCLI":     printUsageFileHelp,
		"parseDemoCLI":              printDemoHelp,
		"parsePrecommitCLI":         printPrecommitUsage,
		"parseCLI":                  printUsage,
	}
	// Flags a parser accepts that its help leaves out on purpose.
	undocumented := map[string]map[string]string{}

	helpflags.Check(t, ".", helps, undocumented, func(print func()) string { return captureStdout(t, print) })
}
