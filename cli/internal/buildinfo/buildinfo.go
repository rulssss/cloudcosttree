// Package buildinfo holds the version stamped into a CloudCostTree binary at
// build time:
//
//	go build -ldflags "-X github.com/rulssss/cloudcosttree/cli/internal/buildinfo.Version=v0.2.32" ./cmd/cloudcosttree
//
// scripts/build.sh does this for the open build; the official release build
// stamps the release tag. An unstamped build reports "dev".
package buildinfo

import (
	"regexp"
	"runtime/debug"
)

// Version is the release this binary was built from, or "dev".
var Version = "dev"

// Resolved returns Version, or — for an unstamped binary installed with
// `go install …@vX.Y.Z` — the module version Go recorded, or "dev".
func Resolved() string {
	if Version != "dev" {
		return Version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return readable(info.Main.Version)
	}
	return "dev"
}

// pseudoVersion matches a Go pseudo-version (any of its three forms),
// capturing the commit; "+dirty" is what Go appends when the checkout has
// files of its own.
var pseudoVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+-(?:[0-9A-Za-z.]*\.)?\d{14}-([0-9a-f]{12})(?:\+dirty)?$`)

// readable turns a pseudo-version into "dev (commit <rev>)". pre-commit's
// "language: golang" builds from a clone fetched by commit, with no tags
// and with its own Go environment inside it, so Go can only record
// "v0.0.0-<time>-<rev>+dirty"; the commit is the part that identifies the
// build. A tagged version is returned as is.
func readable(v string) string {
	if m := pseudoVersion.FindStringSubmatch(v); m != nil {
		return "dev (commit " + m[1] + ")"
	}
	return v
}
