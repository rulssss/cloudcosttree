package app

import (
	_ "embed"
	"fmt"
	"os"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// This file implements "cloudcosttree demo" — a zero-input command that
// runs a small, bundled example infrastructure (demo.yaml, embedded below)
// through the exact same tree pipeline a real file goes through, so a
// brand-new install has something real to try before bringing its own IaC.
// See printDemoHelp for the user-facing docs.

//go:embed demo.yaml
var demoInfraYAML []byte

func printDemoHelp() {
	writeHelp(os.Stdout, `{B}Demo{R} - run a small, bundled example infrastructure through CloudCostTree.
No files of your own, no AWS account, no credentials needed: a real cost
tree, Cost Score, and real FinOps recommendations, computed by this tool's
own pricing/rules engine against a fixed example (see
cli/app/demo.yaml in the source repo).

{B}Usage:{R}
	cloudcosttree demo

{B}Examples:{R}
	cloudcosttree demo

Once you've seen it, try it on your own infrastructure:
	cloudcosttree ./your-infra.tf
`)
}

func parseDemoCLI(args []string) (cfg cliConfig, ok bool) {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" || arg == "-help" {
			printDemoHelp()
			return cliConfig{mode: modeHelp}, true
		}
	}
	if len(args) > 0 {
		printError("'demo' takes no arguments, got %q", args[0])
		printDemoHelp()
		return cliConfig{}, false
	}
	return cliConfig{mode: modeDemo}, true
}

func runDemo(cfg cliConfig) {
	tmp, err := os.CreateTemp("", "cloudcosttree-demo-*.yaml")
	if err != nil {
		printError("could not prepare the demo: %v", err)
		os.Exit(1)
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(demoInfraYAML); err != nil {
		tmp.Close()
		printError("could not prepare the demo: %v", err)
		os.Exit(1)
	}
	if err := tmp.Close(); err != nil {
		printError("could not prepare the demo: %v", err)
		os.Exit(1)
	}

	fmt.Println(i18n.T("Demo mode - a small, simulated infrastructure. No AWS account, no files of your own needed."))
	fmt.Println()

	demoCfg := cfg
	demoCfg.configPath = tmp.Name()
	demoCfg.pricesPath = cost.DefaultPricesPath()

	demoCfg.pricesPath = autoRefreshPriceCatalogIfStale(demoCfg.pricesPath)
	fmt.Println(i18n.T("Please wait..."))
	fmt.Println()
	runTree(demoCfg, false)

	fmt.Println()
	fmt.Println(i18n.T("This was simulated demo infrastructure - nothing above touched AWS."))
	fmt.Println(i18n.T("Try it on your own: cloudcosttree ./your-infra.tf"))
}
