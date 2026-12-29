package app

import (
	"fmt"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/tree"
)

// mcpMaxCaveats caps each list of caveats in a tool's summary; the JSON
// report beside it has them all, per resource.
const mcpMaxCaveats = 10

// withCaveats appends, to a tool's summary, the resources left out of the
// total and the ones priced from an assumed volume, size or OS. The CLI
// prints them next to the total; in the JSON report they are only fields
// deep in each resource, easy for an assistant to miss. before is the other
// side of a comparison (nil for a single estimate): only what it doesn't
// share with after is added, marked "before".
func withCaveats(summary string, after tree.Caveats, before *tree.Caveats) string {
	var onlyBefore tree.Caveats
	if before != nil {
		onlyBefore = before.NotIn(after)
	}
	unpriced := append(caveatLines(after.Unpriced, "", "not_available"), caveatLines(onlyBefore.Unpriced, " (before)", "")...)
	assumed := append(caveatLines(after.Assumed, "", "assumed_volume"), caveatLines(onlyBefore.Assumed, " (before)", "")...)

	if len(unpriced) > 0 {
		summary += "\nNot priced, so left out of the total (they are not free):\n" + strings.Join(unpriced, "\n")
	}
	if len(assumed) > 0 {
		summary += "\nPriced from an assumed value, not a declared one (rough figures; ask the user for the real value, and usage_template gives a file to declare volumes in):\n" + strings.Join(assumed, "\n")
	}
	// Some reasons are written for the CLI's reader.
	if strings.Contains(strings.Join(append(unpriced, assumed...), "\n"), "--with-usage") {
		summary += "\n--with-usage is a flag of the cloudcosttree command (CloudCostTree Roots) that reads the user's AWS account. These tools don't have it: the user can run `cloudcosttree analyze <path> --with-usage`. usage_template lists the resources a usage file can price instead."
	}
	return summary
}

// caveatLines renders list as bullets. Past the cap it says how many are
// missing and, when field names it, where the report has them.
func caveatLines(list []tree.Caveat, side, field string) []string {
	var out []string
	for i, c := range list {
		if i == mcpMaxCaveats {
			more := fmt.Sprintf("- and %d more%s", len(list)-i, side)
			if field != "" {
				more += fmt.Sprintf(": the resources with %q in the report", field)
			}
			return append(out, more)
		}
		line := "- " + c.Label() + side
		if c.Reason != "" {
			line += ": " + c.Reason
		}
		out = append(out, line)
	}
	return out
}
