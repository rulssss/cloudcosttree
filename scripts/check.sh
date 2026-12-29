#!/usr/bin/env bash
#
# The full local check: formatting, vet, lint, build, tests (with -race),
# the core purity check, govulncheck, and the VS Code extension's lint,
# typecheck, bundle and unit tests. Run it before pushing. The heavy ExTester
# E2E suite is opt-in: RUN_E2E=1 ./scripts/check.sh, or see
# vscode-extension/test-e2e/README.md to run it directly.
#
# Flags:
#   SKIP_VSCODE=1   Go checks only
#   RUN_E2E=1       also run the VS Code ExTester E2E suite (slow, needs a display)
#   SKIP_VULN=1     skip govulncheck (it needs network for the vuln DB)
#   SKIP_PRICE_GAPS=1  skip the price-gaps check over examples/ (~2-3 min)

set -euo pipefail
cd "$(dirname "$0")/.."

step() { printf '\n\033[1m==> %s\033[0m\n' "$1"; }

step "gofmt"
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  echo "not gofmt-clean — run 'gofmt -w .':" >&2
  echo "$unformatted" >&2
  exit 1
fi
echo "clean"

# Go modules: cli/ (the open core, github.com/rulssss/cloudcosttree/cli)
# always; plus the repo root when it is a module of its own (a build that
# links an edition on top of the core requires cli/ via a replace
# directive). Every Go step runs in each.
repo_root="$(pwd)"
go_modules=(cli)
[ -f "$repo_root/go.mod" ] && go_modules+=(.)
in_modules() { # in_modules <label> <command...>: runs the command in each module
  local label="$1" mod rc=0 st; shift
  for mod in "${go_modules[@]}"; do
    echo "-- $label [$mod]"
    (cd "$repo_root/$mod" && "$@") && st=0 || st=$?
    [ "$st" -eq 0 ] || rc=$st
  done
  return "$rc"
}

golangci() {
  if command -v golangci-lint >/dev/null 2>&1; then
    golangci-lint run -c "$repo_root/.golangci.yml" ./...
  else
    # Build from source with this repo's Go toolchain — the prebuilt v1.64.8
    # binary is compiled with an older Go and rejects a newer go.mod.
    go run github.com/golangci/golangci-lint/cmd/golangci-lint@v1.64.8 run -c "$repo_root/.golangci.yml" ./...
  fi
}

step "go vet"
in_modules "go vet" go vet ./...

step "golangci-lint"
in_modules "golangci-lint" golangci

step "go build"
in_modules "go build" go build ./...

step "go test -race"
# -timeout: cli/app under -race takes about 10 minutes on a hosted CI runner,
# which is go test's default limit per package.
in_modules "go test" go test ./... -race -cover -timeout 30m

step "core purity (cli/ carries nothing closed and stands on its own)"
./scripts/check-core-purity.sh

if [ "${SKIP_PRICE_GAPS:-}" != "1" ]; then
  step "price gaps (resource types at \$0 with no rate; see scripts/price-gaps.sh)"
  ./scripts/price-gaps.sh
fi

if [ "${SKIP_VULN:-}" != "1" ]; then
  step "govulncheck"
  # Split the two failure modes: a vuln in one of our own dependencies is
  # actionable here and now (bump the module), so it fails the check; a
  # Go-stdlib advisory just means the local toolchain is a patch or two
  # behind (`brew upgrade go` / update your Go) — print it, don't block.
  vuln_out="$(in_modules govulncheck go run golang.org/x/vuln/cmd/govulncheck@latest ./... 2>&1)" && vuln_status=0 || vuln_status=$?
  echo "$vuln_out"
  if [ "$vuln_status" -ne 0 ]; then
    if echo "$vuln_out" | grep -qE '^ +Found in: .+@v[0-9]'; then
      echo "::error:: govulncheck found a vulnerable dependency (a '@vX.Y.Z' module above) — bump it and re-run." >&2
      exit "$vuln_status"
    fi
    echo "note: govulncheck's findings are all in the Go standard library — update your Go toolchain when convenient; not blocking the check." >&2
  fi
fi

if [ "${SKIP_VSCODE:-}" != "1" ]; then
  step "vscode-extension (lint, typecheck, bundle, unit tests)"
  (
    cd vscode-extension
    npm ci
    npm run lint
    npm run typecheck
    npm run compile
    npm test
  )

  if [ "${RUN_E2E:-}" = "1" ]; then
    step "vscode-extension E2E (ExTester — needs a real display; see test-e2e/README.md)"
    ( cd vscode-extension && npm run test:e2e )
  fi
fi

printf '\n\033[1;32mALL CHECKS PASSED\033[0m\n'
