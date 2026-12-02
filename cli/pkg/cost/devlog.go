package cost

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Development log (not a user feature, not documented): with
// CLOUDCOSTTREE_DEV_LOG=<file>, every resource priced at $0 only because
// the catalog has no rate for its type is appended to that file as
// "type<TAB>name<TAB>reason". The report itself still shows "(free)".
const devLogEnv = "CLOUDCOSTTREE_DEV_LOG"

var (
	devLogMu   sync.Mutex
	devLogSeen = map[string]bool{} // one line per resource per run
)

func devLogNoRate(resource model.Resource, lookupType string) {
	reason := "no rate in the catalog for this type"
	if r, ok := billedByUsageNotPriced[lookupType]; ok {
		reason = "billed by usage, no rate model: " + r
	} else if strings.HasSuffix(lookupType, "_unresolved") {
		reason = "capacity not resolvable from the configuration"
	}
	devLogZero(resource, reason)
}

// devLogZero records a resource priced $0 for reason (development only).
func devLogZero(resource model.Resource, reason string) {
	path := strings.TrimSpace(os.Getenv(devLogEnv))
	if path == "" {
		return
	}
	name := resource.Address
	if name == "" {
		name = resource.Name
	}
	devLogMu.Lock()
	defer devLogMu.Unlock()
	key := path + "\x00" + resource.Type + "\x00" + name
	if devLogSeen[key] {
		return
	}
	devLogSeen[key] = true
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s\t%s\t%s\n", resource.Type, name, reason)
}
