package app

import (
	"fmt"
	"os"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/usagefile"
)

// This file implements the "cloudcosttree usage <subcommand>" command
// group: currently just "init" — scaffolds a --usage file (see pkg/usagefile).
// See printUsageFileHelp for the user-facing docs, and printUsage's
// "General Options" section for the shared -usage flag on tree/analyze/diff.

func printUsageFileHelp() {
	fmt.Fprintf(os.Stdout, `%sUsage file%s - declare real expected monthly traffic for resources AWS bills
purely by request/GB/event (lambda_function, sqs, sns, api_gateway,
cloudfront, guardduty, securityhub, config, cloudtrail, kinesis_firehose),
replacing this tool's documented assumed-volume guess with what you
actually expect. Available on every plan — no AWS credentials needed.

%sUsage:%s
	cloudcosttree usage init [path] [--for <infra>] [--force] [--prices <path>]

%sOptions:%s
	--for <infra>  Write entries for this infrastructure's own resources
	               (Terraform addresses or CloudFormation logical IDs),
	               only those priced from an assumed volume today, each
	               pre-filled with that assumption
	--force        Overwrite an existing usage file
	--prices <path>
	               AWS price catalog in JSON, used with --for (default:
	               ./data/prices.json, else data/prices.json next to the
	               binary, else ~/.cloudcosttree/prices.json)

%sExamples:%s
	cloudcosttree usage init
	cloudcosttree usage init --for ./my-infra
	cloudcosttree usage init usage.yaml --for template.json --force
	cloudcosttree ./my-infra.tf --usage usage.yaml
	cloudcosttree analyze ./my-infra.tf --usage usage.yaml

No file (or no matching entry for a resource) means it keeps using the
assumed default — this file only ever makes an estimate more accurate,
never less. See "cloudcosttree usage init"'s generated comments for the
full field reference per resource type.
`, colorBold, colorReset, colorBold, colorReset, colorBold, colorReset, colorBold, colorReset)
}

func parseUsageFileCLI(args []string) (cfg cliConfig, ok bool) {
	if len(args) == 0 {
		printUsageFileHelp()
		return cliConfig{}, false
	}

	sub := args[0]
	rest := normalizeLongFlags(args[1:])

	switch sub {
	case "init":
		return parseUsageFileInitCLI(rest)
	case "-h", "--help", "-help":
		printUsageFileHelp()
		return cliConfig{mode: modeHelp}, true
	default:
		printError("unknown usage subcommand: %s", sub)
		printUsageFileHelp()
		return cliConfig{}, false
	}
}

func parseUsageFileInitCLI(args []string) (cfg cliConfig, ok bool) {
	path := "usage.yaml"
	force := false
	forInfra := ""
	pricesPath := cost.DefaultPricesPath()
	positionals := make([]string, 0, 1)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-force":
			force = true
		case arg == "-for" || arg == "-prices":
			if i+1 >= len(args) {
				printError("%s needs a value", arg)
				printUsageFileHelp()
				return cliConfig{}, false
			}
			i++
			if arg == "-for" {
				forInfra = args[i]
			} else {
				pricesPath = args[i]
			}
		case strings.HasPrefix(strings.TrimPrefix(arg, "-"), "-for="):
			forInfra = strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-for=")
		case strings.HasPrefix(strings.TrimPrefix(arg, "-"), "-prices="):
			pricesPath = strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-prices=")
		case arg == "-h" || arg == "--help" || arg == "-help":
			printUsageFileHelp()
			return cliConfig{mode: modeHelp}, true
		case len(arg) > 0 && arg[0] == '-':
			printError("unknown flag for 'usage init': %s", arg)
			printUsageFileHelp()
			return cliConfig{}, false
		default:
			positionals = append(positionals, arg)
		}
	}
	if len(positionals) > 1 {
		printUsageFileHelp()
		return cliConfig{}, false
	}
	if len(positionals) == 1 {
		path = positionals[0]
	}

	return cliConfig{mode: modeUsageFile, usageFileSubcommand: "init", usageFilePath: path, usageFileForce: force, usageFileFor: forInfra, pricesPath: pricesPath}, true
}

func runUsageFile(cfg cliConfig) {
	switch cfg.usageFileSubcommand {
	case "init":
		if cfg.usageFileFor != "" {
			runUsageFileInitFor(cfg)
			return
		}
		if err := usagefile.Init(cfg.usageFilePath, cfg.usageFileForce); err != nil {
			printError("%v", err)
			os.Exit(1)
		}
		fmt.Printf("✓ Usage file scaffolded at %s\n", cfg.usageFilePath)
		fmt.Println("  Edit it, then run: cloudcosttree <infra_file> --usage " + cfg.usageFilePath)
	default:
		printError("unknown usage subcommand: %s", cfg.usageFileSubcommand)
		os.Exit(1)
	}
}

// runUsageFileInitFor writes a usage file for one infrastructure: its own
// resource names, only the ones priced from an assumed volume.
func runUsageFileInitFor(cfg cliConfig) {
	if err := validateConfigPath(cfg.usageFileFor); err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	_, breakdown, err := loadAndEstimate(cfg.usageFileFor, cfg.pricesPath, "", "", "", nil)
	if err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	content := usagefile.RenderForInfrastructure(cfg.usageFileFor, breakdown)
	if err := usagefile.WriteFile(cfg.usageFilePath, content, cfg.usageFileForce); err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	fmt.Printf("✓ Usage file for %s written to %s\n", cfg.usageFileFor, cfg.usageFilePath)
	fmt.Printf("  Edit it, then run: cloudcosttree %s --usage %s\n", cfg.usageFileFor, cfg.usageFilePath)
}
