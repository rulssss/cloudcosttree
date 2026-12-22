# Atlantis

Adds the cost of each change to the comment Atlantis posts on the pull
request, under the plan, and can stop the apply when a budget cap is
exceeded.

| File | What it is |
|---|---|
| [`repos.yaml`](repos.yaml) | Server-side repo config (`atlantis server --repo-config repos.yaml`) with a `cloudcosttree` plan workflow. The recommended setup. |
| [`atlantis.yaml`](atlantis.yaml) | The same workflow defined in the repo, for servers that allow custom workflows. |
| [`Dockerfile`](Dockerfile) | The Atlantis image with the `cloudcosttree` binary and price catalog of a release, checked against its `checksums.txt`. |

## How it works

The workflow runs Atlantis' own `init`, `plan` and `show` steps, then:

```sh
cloudcosttree ci diff "$SHOWFILE" -format text -max-monthly-cost 5000
```

- `$SHOWFILE` is the plan as JSON, written by the `show` step. It holds
  the state the plan was made against, so one file is enough to price the
  change: no baseline file, no second plan, no cloud credentials for
  CloudCostTree (Atlantis already planned with its own).
- `-format text` prints a few plain lines. Atlantis puts a step's output
  inside the `diff` code block of its comment, where Markdown would show
  raw; `+`, `-` and `!` lines get the block's colors.
- Exit code 2 (a cap exceeded) makes Atlantis mark the plan as failed, and
  it then refuses `atlantis apply` for it. Leave the cap out to only
  report.
- Exit code 1 fails the plan too. On Free that only happens when the run
  itself fails (a plan it can't read, no price catalog). With Roots
  policies it also means warn-only violations; to let those through, end
  the step with `|| [ $? -ne 2 ]` (which lets a failed run through as
  well).
- Each Atlantis project runs the step on its own plan: a PR that touches
  several projects gets one cost section per project, and a cap fails only
  the project that exceeds it. `-max-monthly-increase` (a cap on what the change adds) is a
  CloudCostTree Roots feature; on Free it is shown, not enforced.

In the comment it looks like this (here with `-max-monthly-cost 200`). On a
plan that passes, it comes after Terraform's own plan output; on a plan the
cap fails, Atlantis shows it first, under "Plan Error", then the plan:

```diff
Plan: 2 to add, 1 to change, 1 to destroy.

CloudCostTree: $128.39/month -> $371.48/month (+$243.09/month, +189.3%)
+ nat [NAT Gateway]                +$32.85/month
! web [EC2 m5.large → m5.2xlarge]  +$210.24/month
BLOCKED (max-monthly-cost): Total monthly cost $371.48/month is over the $200.00/month limit (--max-monthly-cost).
Prices: AWS on-demand list price, before discounts, credits and tax.
```

## Tested

Live, with Atlantis v0.50.0 (its release binary) and Terraform 1.15.6, on a
throwaway GitHub repository and pull request: the variables the step gets
(`$SHOWFILE`, `$PLANFILE`, `$DIR`, `$WORKSPACE`, `$PROJECT_NAME`, ...), the
comment layout above, two projects in one PR (one over the cap, one under
it), and exit 2 failing that project's plan and blocking its
`atlantis apply` ("plan_errored and cannot be applied"). The Dockerfile was
not built there: the server ran from the release binary.
