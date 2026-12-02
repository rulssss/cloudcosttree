// Package buildinfo holds the version stamped into a CloudCostTree binary at
// build time:
//
//	go build -ldflags "-X github.com/rulssss/cloudcosttree/cli/internal/buildinfo.Version=v0.2.32" ./cmd/cloudcosttree
//
// scripts/build.sh does this for the open build; the official release build
// stamps the release tag. An unstamped build reports "dev".
package buildinfo

import "runtime/debug"

// Version is the release this binary was built from, or "dev".
var Version = "dev"

// Resolved returns Version, or — for an unstamped binary installed with
// `go install …@vX.Y.Z` — the module version Go recorded, or "dev".
func Resolved() string {
	if Version != "dev" {
		return Version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
