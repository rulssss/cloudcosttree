package pricing

import (
	"bufio"
	"encoding/json"
	"os"
	"path"
	"sort"
	"strings"
	"testing"
)

// A rate of exactly $0 in the published catalog renders as "(free)". That's
// right only when AWS really publishes $0 there; a fetcher that picked a
// free-tier row (ECR Public did, see ecrPublicStorageRate) or a wrong row
// produces the same $0 silently. Every $0 in data/prices.json must match a
// line in testdata/zero-rates-allowed.txt ("<path glob> | <reason>"), so a
// new one fails here instead of reaching users.
func TestCatalogHasNoUnexplainedZeroRates(t *testing.T) {
	data, err := os.ReadFile("../../../data/prices.json")
	if err != nil {
		t.Skipf("no catalog: %v", err)
	}
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	allowed := loadAllowedZeroRates(t)
	var bad []string
	var walk func(v any, p string)
	walk = func(v any, p string) {
		switch x := v.(type) {
		case map[string]any:
			for k, c := range x {
				walk(c, strings.TrimPrefix(p+"/"+k, "/"))
			}
		case float64:
			if x == 0 && !zeroAllowed(allowed, p) {
				bad = append(bad, p)
			}
		}
	}
	walk(root, "")
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Errorf("%d catalog rates are $0 with no reason in testdata/zero-rates-allowed.txt (verify each against the AWS Price List; fix the fetcher or allow it with the reason):\n  %s", len(bad), strings.Join(bad, "\n  "))
	}
}

func loadAllowedZeroRates(t *testing.T) []string {
	t.Helper()
	f, err := os.Open("testdata/zero-rates-allowed.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var globs []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		glob, reason, ok := strings.Cut(line, "|")
		if !ok || strings.TrimSpace(reason) == "" {
			t.Fatalf("zero-rates-allowed.txt: every entry needs '| reason': %q", line)
		}
		globs = append(globs, strings.TrimSpace(glob))
	}
	return globs
}

func zeroAllowed(globs []string, p string) bool {
	for _, g := range globs {
		if ok, _ := path.Match(g, p); ok {
			return true
		}
	}
	return false
}
