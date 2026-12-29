package app

import (
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/resourcespec"
)

// whatIfFlagValues says what each what-if flag takes: a unit, or the allowed
// values separated by "|". Tests hold it to the flags the CLI accepts and to
// tree.ValidateWhatIfFlagsSyntax's own lists.
var whatIfFlagValues = map[string]string{
	"allocated-storage":    "GB",
	"auto-scaling-max":     "instances",
	"auto-scaling-min":     "instances",
	"backup-storage":       "GB",
	"count":                "instances or nodes",
	"data-in":              "GB, or e.g. 2TB",
	"data-out":             "GB, or e.g. 2TB",
	"desired-capacity":     "instances",
	"dynamo-mode":          "provisioned|on-demand",
	"dynamo-rcu":           "units",
	"dynamo-wcu":           "units",
	"ecs-memory":           "GB per task",
	"ecs-vcpu":             "vCPU per task",
	"elastic-ips":          "addresses",
	"hours-per-month":      "hours, 730 = always on",
	"instance-class":       "e.g. db.r6g.large, cache.r6g.large",
	"instance-type":        "e.g. m5.large, r6g.large.search, kafka.m5.large",
	"iops":                 "IOPS",
	"lambda-architecture":  "x86_64|arm64",
	"lambda-memory":        "MB",
	"lb-scheme":            "internet-facing|internal",
	"lb-type":              "application|network|gateway",
	"multi-az":             "true",
	"nat-data":             "GB processed per month",
	"nat-type":             "public|private",
	"no-multi-az":          "true",
	"os":                   "linux|windows|rhel|sles",
	"rds-backup-retention": "days",
	"region":               "region code, e.g. us-west-2",
	"retention-days":       "days",
	"root-volume-size":     "GB",
	"root-volume-type":     "gp2|gp3|io1|io2|st1|sc1",
	"shards":               "shards",
	"snapshot-size":        "GB",
	"storage-type":         "gp2|gp3|io1|io2",
	"table-class":          "standard|standard-infrequent-access",
	"throughput":           "MB/s",
	"volume-size":          "GB, per node on a cluster",
	"volume-type":          "gp2|gp3|io1|io2|st1|sc1",
}

// whatIfFlagGuide is the part of what_if's description that tells an
// assistant which flags each resource type takes and what values they
// accept. The types come from resourcespec, the table the simulator itself
// checks a target against, so a new flag or type shows up here on its own.
func whatIfFlagGuide() string {
	flags := sortedWhatIfFlags()

	byType := map[string][]string{}
	var anyType, values []string
	for _, f := range flags {
		types := resourcespec.TypesFor(f)
		if types == nil && f != "region" {
			anyType = append(anyType, f)
		}
		for _, t := range types {
			byType[t] = append(byType[t], f)
		}
		values = append(values, f+" ("+whatIfFlagValues[f]+")")
	}
	// Types taking the same flags share a line.
	typesOf := map[string][]string{}
	for t, fs := range byType {
		key := strings.Join(fs, ", ")
		typesOf[key] = append(typesOf[key], t)
	}
	lines := make([]string, 0, len(typesOf)+1)
	for fs, types := range typesOf {
		sort.Strings(types)
		lines = append(lines, "- "+strings.Join(types, ", ")+": "+fs)
	}
	sort.Strings(lines)
	lines = append(lines, "- any type: "+strings.Join(anyType, ", "))

	return "Flags by resource type (the report's \"type\"):\n" + strings.Join(lines, "\n") +
		"\nregion moves the whole infrastructure and takes no target; give every other flag one." +
		"\nValues are strings; a number sets the value and a signed one changes it (\"+100\", \"-2\"): " + strings.Join(values, "; ") + "." +
		"\nOpenSearch volumes are gp2|gp3|io1 only, and its dedicated nodes are their own targets: <domain>-master, <domain>-warm.\n"
}

func sortedWhatIfFlags() []string {
	flags := make([]string, 0, len(whatIfBooleanFlags)+len(whatIfValueFlags))
	for f := range whatIfBooleanFlags {
		flags = append(flags, f)
	}
	for f := range whatIfValueFlags {
		flags = append(flags, f)
	}
	sort.Strings(flags)
	return flags
}
