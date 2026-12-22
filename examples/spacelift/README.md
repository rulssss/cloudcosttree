# Spacelift

> **Not tested on a live Spacelift account.** Written from Spacelift's
> documentation (runtime configuration, stack hooks, plan policies). The
> CloudCostTree commands were run locally against a real Terraform 1.15.6
> plan, chained with `&&` the way Spacelift runs hooks.

| File | What it is |
|---|---|
| [`.spacelift/config.yml`](.spacelift/config.yml) | Runtime configuration with an `after_plan` hook that prices the plan. Hooks are part of Spacelift's free plan. |
| [`cloudcosttree.rego`](cloudcosttree.rego) | A plan policy that fails or flags the run from the hook's report. Plan policies are on Spacelift's paid plans. |

## How it works

After the plan, the hook turns Spacelift's saved plan into JSON and prices
the change:

```sh
terraform show -json spacelift.plan > /tmp/plan.json
cloudcosttree ci diff /tmp/plan.json -format text -export json:cloudcosttree.custom.spacelift.json
```

- The plan JSON holds the state the plan was made against, so one file is
  enough to price the change. OpenTofu stacks use `tofu show -json`.
- The text report lands in the run log.
- `-export json:cloudcosttree.custom.spacelift.json` writes the full report
  at the project root. Spacelift merges every `<key>.custom.spacelift.json`
  file into the plan policy's input, here as
  `input.third_party_metadata.custom.cloudcosttree`; the policy reads
  `delta_monthly_usd`, `current_monthly_usd` and `policy_violations` from
  it.

Two ways to stop a run:

- **In the hook** (any Spacelift plan): add `-max-monthly-cost <n>`. Exit 2
  fails the hook, and Spacelift fails the run (hooks and the phase are
  joined with `&&`). Exit 1 fails it too: on Free only when the
  run itself fails (a plan it can't read, no price catalog); with Roots
  policies also on warn-only violations, which `|| [ $? -ne 2 ]` at the
  end of the line lets through (a failed run as well).
- **In a plan policy** (paid plans): leave the cap out of the hook and let
  [`cloudcosttree.rego`](cloudcosttree.rego) decide, with `deny` and `warn`
  rules on the numbers.

`-max-monthly-increase` (a cap on what the change adds) is a CloudCostTree
Roots feature; on Free it is shown, not enforced.
