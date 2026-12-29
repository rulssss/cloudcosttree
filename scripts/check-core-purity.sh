#!/usr/bin/env bash
# Proves the open core (cli/) stands on its own and carries nothing closed:
#
#   1. deps:    `go list -deps` of every cli/ package contains no package of
#               the official module, no AWS service SDK client / AWS config
#               loader, and no license package.
#   2. symbols: no identifier of the closed edition (ARN scoping, policy
#               engine, AWS account readers, license keys) appears anywhere
#               under cli/, not even in a comment.
#   3. alone:   a copy of cli/ plus the repo files its tests read (data/,
#               examples/) — the public repo's layout — builds and passes
#               every test with no parent module, no replace directive and
#               no go.work.
#
# usage: scripts/check-core-purity.sh        (SKIP_ALONE=1 skips step 3)
set -euo pipefail
repo="$(cd "$(dirname "$0")/.." && pwd)"
cd "$repo"
export GOTELEMETRY=off GOWORK=off
fail=0

echo "-- deps"
bad_deps="$(cd cli && go list -deps ./... | grep -E 'cloudcosttree-pro|aws-sdk-go-v2/service/|aws-sdk-go-v2/config|/license$' || true)"
if [ -n "$bad_deps" ]; then
  echo "cli/ depends on closed or AWS-account code:" >&2
  echo "$bad_deps" | sed 's/^/  /' >&2
  fail=1
else
  echo "clean"
fi

echo "-- symbols"
# ce:GetCostAndUsage is the IAM permission named in --reconcile's help text
# (what the user must grant), not code.
bad_syms="$(grep -rnE 'BuildScoped|CanScope|arnBuilders|CheckPolicies|FetchUtilization|GetCostAndUsage|signingKeyObfuscated|devLicenseKey|usageRules|MatchCoverage|cloudcosttree-pro' cli | grep -v 'ce:GetCostAndUsage' || true)"
if [ -n "$bad_syms" ]; then
  echo "closed-edition identifiers under cli/:" >&2
  echo "$bad_syms" | sed 's/^/  /' >&2
  fail=1
else
  echo "clean"
fi

if [ "${SKIP_ALONE:-}" != "1" ]; then
  echo "-- alone (cli/ + data/ + examples/, no parent module)"
  tmp_base="${TMPDIR:-/tmp}"
  W="$(mktemp -d "${tmp_base%/}/cct-purity.XXXXXX")" || { echo "mktemp failed" >&2; exit 2; }
  case "$(basename "$W")" in cct-purity.*) ;; *) echo "unexpected temp dir $W" >&2; exit 2 ;; esac
  trap 'rm -rf "$W"' EXIT
  # --no-mac-metadata exists only in macOS's bsdtar (keeps ._* files out);
  # GNU tar on the Linux CI runners rejects it.
  macflag=()
  tar --no-mac-metadata --version >/dev/null 2>&1 && macflag=(--no-mac-metadata)
  git ls-files -z -c -o --exclude-standard -- cli data examples | COPYFILE_DISABLE=1 tar ${macflag[@]+"${macflag[@]}"} --null -T - -cf - | (cd "$W" && tar ${macflag[@]+"${macflag[@]}"} -xf -)
  if (cd "$W/cli" && go build ./... && go test -timeout 30m ./... >"$W/test.log" 2>&1); then
    echo "builds and passes on its own"
  else
    echo "cli/ does not build or pass on its own:" >&2
    grep -E '^(--- FAIL|FAIL|panic)|cannot find|no required module' "$W/test.log" | head -40 >&2 || tail -40 "$W/test.log" >&2
    fail=1
  fi
fi

[ "$fail" -eq 0 ] && echo "core purity: OK"
exit "$fail"
