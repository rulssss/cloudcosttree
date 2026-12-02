#!/usr/bin/env bash
# Builds the open-source CloudCostTree CLI from cli/ into bin/cloudcosttree
# (bin/ is gitignored).
#
#   ./scripts/build.sh                    # reports "dev (open-source)"
#   VERSION=v0.2.32 ./scripts/build.sh    # stamps the version
#
# Cross-compile with the usual GOOS/GOARCH variables.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p bin
out="bin/cloudcosttree"
[ "${GOOS:-}" = "windows" ] && out="$out.exe"
(cd cli && go build -ldflags "-X github.com/rulssss/cloudcosttree/cli/internal/buildinfo.Version=${VERSION:-dev}" -o "../$out" ./cmd/cloudcosttree)
echo "built $out ($("$out" version 2>/dev/null || echo "cross-compiled"))"
