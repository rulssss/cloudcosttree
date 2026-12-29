#!/usr/bin/env bash
#
# Lists every resource type that prices at $0 only because the catalog has
# no rate for it (or its usage isn't declared), across all examples/, using
# the development log (CLOUDCOSTTREE_DEV_LOG, see cli/pkg/cost/devlog.go).
# Users see those resources as "(free)"; this is how we keep track of them.
#
# Fails when a type appears that isn't in scripts/price-gaps-known.txt, so a
# new gap needs a decision (add a price, or record why there is none).
#
#   scripts/price-gaps.sh            check against the known list
#   scripts/price-gaps.sh --list     just print the current gaps
set -euo pipefail
cd "$(dirname "$0")/.."
root="$(pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/price-gaps.XXXXXX")"
trap 'rm -rf "$work"' EXIT

(cd cli && go build -o "$work/cct" ./cmd/cloudcosttree)
export HOME="$work/home" CHECKPOINT_DISABLE=1 CLOUDCOSTTREE_DEV_LOG="$work/dev.log"
mkdir -p "$HOME"
unset AWS_PROFILE AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN || true

inputs=(
  examples/yaml/aws-basic.yaml
  examples/yaml/ec2-basic.json
  examples/terraform/webapp
  examples/terraform/full-stack
  examples/terraform/complex-full-stack
  examples/terraform/amplify-waf
  examples/plan-json/plan.json
  examples/terragrunt/terragrunt-demo
  examples/atmos/basic
  examples/atmos/advanced
  examples/cloudformation/cdk/cdk.out/CdkDemoStack.template.json
  examples/cloudformation/finanzas-a/cdk.out/FinanzasRosa-arq-a.template.json
  examples/cloudformation/finanzas-a/amplify/main.tf
  examples/cloudformation/finanzas-b/cdk.out/FinanzasRosa-arq-b.template.json
  examples/cloudformation/finanzas-d/cdk.out/FinanzasRosa-arq-d.template.json
  examples/cloudformation/amplify-waf/template.json
  examples/cloudformation/loops/template.yaml
  examples/cloudformation/sam/template.yaml
  examples/pulumi/pulumi-demo/stack-export.json
  examples/pulumi/amplify-waf/stack-export.json
  examples/kubernetes/rendered.yaml
)
for in in "${inputs[@]}"; do
  "$work/cct" "$root/$in" -prices "$root/data/prices.json" >/dev/null 2>&1 || echo "warning: $in exited non-zero" >&2
done
touch "$work/dev.log"
gaps="$(cut -f1,3 "$work/dev.log" | sort -u)"

if [ "${1:-}" = "--list" ]; then
  printf '%s\n' "$gaps"
  exit 0
fi

known="scripts/price-gaps-known.txt"
new="$(printf '%s\n' "$gaps" | cut -f1 | sort -u | comm -23 - <(grep -v '^#' "$known" | cut -d'|' -f1 | sed 's/[[:space:]]*$//' | sort -u) || true)"
if [ -n "$new" ]; then
  echo "New resource types priced \$0 without a rate (add a price, or record why in $known):" >&2
  printf '%s\n' "$gaps" | grep -F -f <(printf '%s\n' "$new" | sed 's/$/\t/') >&2 || true
  exit 1
fi
echo "no new price gaps ($(printf '%s\n' "$gaps" | grep -c . || true) known)"
