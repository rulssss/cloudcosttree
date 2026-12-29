# CI/CD Integration

CloudCostTree has a dedicated `ci` command group built for pipelines instead
of a human terminal: JSON on stdout by default, a rich Markdown summary
published automatically wherever the pipeline supports it, GitHub Actions
annotations on policy violations, a 0/1/2 exit-code convention a build can
gate on, and a `comment` subcommand that posts (and updates in place, on
later runs) a real PR/MR comment on GitHub, GitLab, Azure Repos, or
Bitbucket directly from the binary, no separate `gh`/`curl`/`jq` script
required.

```
cloudcosttree ci report  <infrastructure_file>              # cost report only, never fails the build
cloudcosttree ci check   <infrastructure_file>               # cost report + policy checks, fails on violations
cloudcosttree ci diff    <baseline> <current>                 # same as check, comparing base branch vs. PR branch
cloudcosttree ci diff    <plan.json>                          # the change one plan JSON makes (Atlantis, Spacelift)
cloudcosttree ci comment <platform> <infrastructure_file>     # same report, posted as a PR/MR comment
```

Run `cloudcosttree ci --help` (or `cloudcosttree ci comment --help`) for the
full flag reference. This document covers wiring these commands into GitHub
Actions, GitLab CI, Azure Pipelines, and Bitbucket Pipelines, and into the
Terraform automation tools that plan for you (Atlantis, Spacelift, env0,
Scalr, Terraform Cloud): GitLab,
Azure, and Bitbucket all post (and update in place, on later runs) a real
PR/MR comment via `ci comment`, not just log output, the same as the GitHub
Action does.

Earlier than CI, on each developer's machine: the `cloudcosttree`
[pre-commit](https://pre-commit.com) hook prices what every commit changes,
offline (no credentials), and can block a commit over a cap. See
[pre-commit hook](README.md#pre-commit-hook-precommit). A local hook can be
skipped (`git commit --no-verify`), so keep `ci diff` as the gate on pull
requests.

- [Quick start (GitHub Actions)](#quick-start-github-actions)
- [The `ci` command group](#the-ci-command-group)
- [GitHub Actions](#github-actions)
- [Using the CloudCostTree Action directly](#using-the-cloudcosttree-action-directly)
- [GitLab CI](#gitlab-ci)
- [Azure Pipelines](#azure-pipelines)
- [Bitbucket Pipelines](#bitbucket-pipelines)
- [A plan JSON as input](#a-plan-json-as-input)
- [Atlantis](#atlantis)
- [Spacelift](#spacelift)
- [env0 and Scalr](#env0-and-scalr)
- [Terraform Cloud](#terraform-cloud)
- [Other CI systems](#other-ci-systems)
- [CI detection and colored output](#ci-detection-and-colored-output)
- [Output in another language](#output-in-another-language)
- [Installing CloudCostTree in a pipeline](#installing-cloudcosttree-in-a-pipeline)

## Quick start (GitHub Actions)

Both example workflows are thin wrappers around the reusable composite
action at the repo root ([`action.yml`](action.yml)): see
[Using the CloudCostTree Action directly](#using-the-cloudcosttree-action-directly)
if you'd rather reference it yourself than copy a whole workflow file.

Copy
[`cloudcosttree.yml`](https://github.com/rulssss/cloudcosttree/blob/main/.github/workflows/cloudcosttree.yml)
(cost visibility on every PR, never blocks a merge) and/or
[`cost-guard.yml`](https://github.com/rulssss/cloudcosttree/blob/main/.github/workflows/cost-guard.yml)
(policy enforcement that fails the build), both from the public
[`rulssss/cloudcosttree`](https://github.com/rulssss/cloudcosttree) repo,
already wired to `uses: rulssss/cloudcosttree@v1` (downloads a prebuilt
binary; never touches CloudCostTree's private source), into your own
repository's `.github/workflows/`, then:

1. Edit the `INFRA_PATH`/`POLICIES_PATH` env vars near the top of each to
   point at your infrastructure files. That's the only required edit.
2. Optionally uncomment `license-key: ${{ secrets.CLOUDCOSTTREE_LICENSE_KEY }}`
   if you have a Roots license (after adding it as a repo secret): confirmed
   live on every run, no per-machine activation seat spent doing it (unlike
   `cloudcosttree license activate`). Leave it out to run as Free.

That's it. The action is also on the
[GitHub Marketplace](https://github.com/marketplace/actions/cloudcosttree),
but you don't have to go through it — `uses: rulssss/cloudcosttree@v1` (or
`@main` for the latest, or an exact version such as `@v1.2.0`) resolves
straight from the `uses:` line. No extra permissions beyond what's already
declared in the files, no signup, and (via the public action) no source
code exposed either way. Open a PR that touches infrastructure and you'll
get:

- a cost report + diff in the workflow run's **Summary** tab (GitHub's Step
  Summary, `cloudcosttree` writes it directly, nothing else to configure);
- inline warning/error annotations on the PR's "Files changed" tab for any
  policy violation, if you have a `policies.yaml` (see `cloudcosttree policy
  init`) **and** a CloudCostTree Roots license: cost guardrails and tag/FinOps
  policy evaluation are a Roots feature (see the root README's
  [Open source vs Roots](README.md#open-source-vs-roots) table); on Free the report is
  cost-only and never has violations to annotate;
- a failed check, specifically for `cost-guard.yml`, if any violation is
  blocking (`action: error` or `action: deny`), Roots only, for the same
  reason; or, on every plan, if the total is over a `max-monthly-cost`
  budget cap you set.

`ci report`/`ci check`/`ci diff`/`ci comment` are unlimited on every plan;
there is no run quota.

## The `ci` command group

### `ci report`

```
cloudcosttree ci report <infrastructure_file> [-prices <path>] [-policies <path>] [-format json|md|text]
```

A cost report, nothing more: it never fails the build over what it finds
(a bad/unreadable input file is still a hard error, exit 1). Use it for
"show me the numbers on every PR" without gating anything.

### `ci check`

```
cloudcosttree ci check <infrastructure_file> [-prices <path>] [-policies <path>] [-max-monthly-cost <n>] [-format json|md|text]
```

Computes the cost report **and** evaluates your `policies.yaml` against it
(resolved the same way as the rest of the CLI: the `-policies` flag, then
`./policies.yaml`, then `~/.cloudcosttree/policies.yaml`; no policy file
found just means "nothing to check", not an error). Policy evaluation itself
requires a CloudCostTree Roots license: on Free, `ci check` evaluates zero
`policies.yaml` rules. The total budget cap, `-max-monthly-cost <n>`, is the
exception: it works on every plan, Free included, and fails the run (exit
`2`) when the monthly total is over `<n>` dollars. Its exit code is the gate:

| Exit code | Meaning                                              |
| --------- | ----------------------------------------------------- |
| `0`       | No policy violations and no budget cap exceeded.       |
| `1`       | Only non-blocking violations (policies with `action: warn`). |
| `2`       | At least one blocking violation (`action: error` or `action: deny`) or an exceeded budget cap. |

### `ci diff`

```
cloudcosttree ci diff <baseline_file> <current_file> [-prices <path>] [-policies <path>] [-max-monthly-cost <n>] [-max-monthly-increase <n|n%>] [-format json|md|text]
cloudcosttree ci diff <current_file> -baseline <baseline_file>
cloudcosttree ci diff <plan.json>
```

Same idea as `ci check`, but for two infrastructure snapshots: typically
the base branch (`baseline`) and the PR branch (`current`). Policies are
evaluated against `current` only (the state the PR is proposing), and the
report shows the cost delta between the two. The exit-code table above
applies identically.

Given a single Terraform/OpenTofu plan JSON (`terraform show -json
<planfile>`), `ci diff` compares it with the state it was planned against
(the plan's own `prior_state`): the change that plan makes, from one file.
See [A plan JSON as input](#a-plan-json-as-input).

`-max-monthly-increase` caps what the change itself adds per month, either
in dollars (`200`) or as a percentage of the baseline (`15%`); it is a
CloudCostTree Roots feature (on Free it prints a note and isn't enforced).
A change that lowers cost never fails it, and a percentage limit on a $0
baseline is skipped with a note. `-max-monthly-cost` caps the PR branch's
total, on every plan. Both can be combined; see
[Budget caps](README.md#budget-caps-no-policiesyaml-needed) in the README.

FinOps recommendations are split the same way a reviewer reads a PR: the
ones on resources the PR adds or modifies come first (expanded in the PR
comment, with their own savings figure), the rest of the infrastructure after
(folded). JSON keeps the whole `finops` list, each entry marked `in_change`,
plus a `finops_change` section.

### `ci comment`

```
cloudcosttree ci comment <github|gitlab|azure|bitbucket> <infrastructure_file> [options]
cloudcosttree ci comment <platform> <baseline_file> <current_file> [options]
cloudcosttree ci comment <platform> <current_file> -baseline <baseline_file> [options]
cloudcosttree ci comment <platform> <plan.json> [options]
```

A plan JSON alone is compared with its own prior state, as in `ci diff`:
the comment shows the change the plan makes.

The same report+policy computation as `ci check` (one file) or `ci diff`
(two files / `-baseline`), posted directly as a PR/MR comment instead of
left for the pipeline script to publish itself: the built-in equivalent of
the curl/jq blocks earlier revisions of this document asked every
GitLab CI/Azure Pipelines/Bitbucket Pipelines job to hand-roll. GitHub
Actions jobs can use this too (handy on a self-hosted runner without `gh`
preinstalled), though the [quick-start Action](#quick-start-github-actions)
already posts via `gh pr comment` with nothing extra to configure.

Every flag needed to identify *which* PR/MR to comment on and how to
authenticate falls back to the environment variable that platform's CI
system already sets automatically: inside a real pipeline run, only
`-token` (and, on Azure, enabling **Allow scripts to access the OAuth
token** under the pipeline's Settings, same as the manual example further
down) ever needs wiring by hand:

| Flag | Platform | Falls back to |
| --- | --- | --- |
| `-token` | all | `$GITHUB_TOKEN` / `$GITLAB_TOKEN` / `$SYSTEM_ACCESSTOKEN` / `$BITBUCKET_STEP_OAUTH_TOKEN` |
| `-pull-request` | all | the PR/MR/thread ID from that platform's own CI environment (GitHub Actions' event payload, `$CI_MERGE_REQUEST_IID`, `$SYSTEM_PULLREQUEST_PULLREQUESTID`, `$BITBUCKET_PR_ID`) |
| `-github-repo` | GitHub | `$GITHUB_REPOSITORY` |
| `-gitlab-project`, `-gitlab-url` | GitLab | `$CI_PROJECT_ID`, `$CI_API_V4_URL` (else `https://gitlab.com/api/v4`) |
| `-azure-org-url`, `-azure-project`, `-azure-repo` | Azure | `$SYSTEM_COLLECTIONURI`, `$SYSTEM_TEAMPROJECT`, `$BUILD_REPOSITORY_NAME` |
| `-bitbucket-workspace`, `-bitbucket-repo` | Bitbucket | `$BITBUCKET_WORKSPACE`, `$BITBUCKET_REPO_SLUG` |

`-behavior` controls what happens when a previous CloudCostTree comment
(recognized by the same hidden `<!-- cloudcosttree-report -->` marker `ci
report`/`ci check`/`ci diff`'s Step Summary output uses) is already on the
PR/MR:

| Behavior | Effect |
| --- | --- |
| `update` (default) | Edit the existing comment in place, or create one if none exists yet; one CloudCostTree comment per PR/MR across every run. |
| `new` | Always post a fresh comment, leaving any previous one (and its now-stale numbers) untouched. |
| `delete-and-new` | Remove every previous CloudCostTree comment first, then post a new one: a fresh notification instead of a silent edit, without piling up history. |

Everything else (`-prices`/`-params`/`-policies`/`-max-monthly-cost`/
`-max-monthly-increase` (with a baseline),
`-format` for the primary stdout result, `-export`, the Step Summary
write, and the exit-code convention) is identical to `ci check`/`ci diff`
above. A failure to reach the platform's API (bad token, network error) is
a hard error (exit `1`), separate from the policy-verdict exit codes.

### `-suggest` (GitHub)

Any of the four commands, on a pull request: also leaves each saving that is
safe to apply as a suggested change on its line of the diff. `ci comment
github` uses its own `-token`/`-pull-request`/`-github-repo`; the other three
read `$CLOUDCOSTTREE_GITHUB_TOKEN` (else `$GITHUB_TOKEN`),
`$GITHUB_REPOSITORY` and GitHub Actions' event payload. The token needs
`pull-requests: write` and `contents: read`. A problem posting them is a
warning and never changes the exit code. What gets suggested and when:
[Savings as suggested changes](README.md#savings-as-suggested-changes).

### Outputs

All four commands, uniformly:

- **Stdout**: JSON by default: the exact same structured document
  `--export json` on the plain `tree`/`diff` commands produces, so anything
  that already parses that shape works here too. `ci check`/`ci diff`/`ci
  comment` wrap it in a small envelope:

  ```json
  {
    "status": "failure",
    "exit_code": 2,
    "report": { "...": "the full cost/violations report" }
  }
  ```

  Pass `-format md` to print a human-readable Markdown report instead
  (handy when running these commands locally rather than in a pipeline).
  Pass `-format text` for a few plain lines (totals, one `+`/`!`/`-` line
  per added/modified/removed resource, then one `BLOCKED`/`WARNING` line per
  cap or violation): made for output a tool shows as preformatted text,
  like Atlantis' PR comment, where Markdown would show raw.

- **GitHub Step Summary**: whenever `$GITHUB_STEP_SUMMARY` is set (GitHub
  Actions sets it on every step automatically), a PR-comment-flavored
  Markdown report (collapsible tables and all) is appended there. This is
  a no-op, not an error, outside GitHub Actions.

- **GitHub Actions annotations**: `ci check`/`ci diff`/`ci comment` print one
  `::warning::`/`::error::` line per policy violation when
  `GITHUB_ACTIONS=true` (set automatically by every GitHub-hosted or
  self-hosted Actions runner): these render as inline markers on the PR's
  "Files changed" tab. They're written to stderr, so they never interfere
  with a `| jq` pipe reading stdout.

- **`-export <format>[:<path>]`**: additionally write the report in another
  format (`md`, `csv`, `json`, `html`, `pr-comment`, `slack`) to a file:
  same syntax as the plain `tree`/`analyze`/`diff` commands' `--export`.
  Always pass a `<path>` here: stdout is already used for the primary
  result. For `slack`, `<path>` can instead be a Slack Incoming Webhook URL
  (`slack:https://hooks.slack.com/services/...`): the report POSTs there
  directly instead of writing a file, handy for turning `ci check` policy
  violations into a Slack alert with no extra service in the loop:
  `cloudcosttree ci check ./my-infra.json -export slack:$SLACK_WEBHOOK_URL`.

## GitHub Actions

The two ready-to-use workflows in this repository, both built on the
composite action at the repo root ([`action.yml`](action.yml)):

- **[`.github/workflows/cloudcosttree.yml`](.github/workflows/cloudcosttree.yml)**:
  basic analysis. Checks out both the PR and base branch, calls the action
  with `baseline-path` set (so it runs `ci diff` under the hood), and posts
  the result to the Step Summary plus a PR comment via `gh pr comment`, no
  third-party action needed, `gh` is preinstalled on every GitHub-hosted
  runner. `fail-on-blocking: "false"` means this workflow never blocks a
  merge.

- **[`.github/workflows/cost-guard.yml`](.github/workflows/cost-guard.yml)**:
  policy enforcement. Calls the action with `mode: check`, which fails the
  job specifically on exit code `2` (blocking violations) while letting
  exit code `1` (warnings only) pass with a visible `::notice::`.

  Not the same thing as the CLI's own `cloudcosttree guard -- terraform
  apply` (see the main README's "Local apply guard" section): this
  workflow gates a pull request on GitHub Actions; `guard` gates a real
  `terraform apply` locally, at the moment you'd actually run it, for
  projects that don't have a CI/CD pipeline like this one in the loop yet.
  Same policy engine, two different trigger points.

### Using the CloudCostTree Action directly

Both workflows above are just a `uses:` call to the action at this repo's
root: reference it yourself if you want a custom workflow instead of
copying one of the examples. Pin `@v1` for the current major (it moves
forward automatically on compatible releases), an exact version such as
`@v1.2.0`, or `@main` to always track the latest:

```yaml
- uses: actions/checkout@v4

- name: CloudCostTree
  uses: rulssss/cloudcosttree@v1
  with:
    infra-path: ./infra # required, unless org-file is set
    baseline-path: "" # optional, set it to run in "diff" mode
    policies-path: policies.yaml # optional, falls back like the CLI does
    mode: "" # "report" | "check" | "diff" | "org" | "org-diff"; inferred from org-file / baseline-path if empty
    comment-on-pr: "true" # post/update a PR comment when on a pull_request event
    suggest-savings: "false" # "true": also leave safe savings as suggested changes on the PR's lines
    max-monthly-cost: "" # optional, budget cap on the total in $, every plan
    max-monthly-increase: "" # optional, "200" or "15%" per change, needs baseline-path, Roots
    fail-on-blocking: "true" # fail the step on exit code 2 (blocking violations, exceeded caps)
    license-key: ${{ secrets.CLOUDCOSTTREE_LICENSE_KEY }} # optional, Roots, omit to run as Free
```

Organization report (Roots): give `org-file` instead of `infra-path` and
the action runs `cloudcosttree org report`, writes `index.html` +
`org-report.json` (to `org-out`, also the `org-report-dir` output) and puts
the report's Markdown in the Step Summary. `org-store`, `org-reconcile`
(+ `org-reconcile-days`), `org-notify: slack` and
`org-fail-on-over-budget` map to `--store`, `--reconcile`, `--notify slack`
and `--fail-on-over-budget`; pass the Slack webhook variables the org file
names from secrets in the step's `env:`. A weekly scheduled workflow is in
[`examples/org-report/weekly-org-report.yml`](examples/org-report/weekly-org-report.yml);
see the README's "Organization report" section for what each part does.

Cost by team on a pull request (Roots): give `org-file` (the pull
request's org file) and `baseline-path` (the base branch's checkout
folder) and the action runs `cloudcosttree org diff`: it estimates only
the stacks the change touches, on both sides, and posts one comment
grouped by team, each team's owners @-mentioned, with its total against
its budget. `org-head` (required) is the folder the pull request is checked
out in (`.` for the workspace root); `org-store`, `org-fail-on-team-budget` and
`org-mentions: "false"` map to `--store`, `--fail-on-team-budget` and
`--no-mentions`. A complete workflow is in
[`examples/org-report/org-diff-pr.yml`](examples/org-report/org-diff-pr.yml).

Outputs: `exit-code` (0/1/2, same convention as `ci check`/`ci diff`) and
`violations-found` (`"true"`/`"false"`), so a downstream step can branch on
the result:

```yaml
- name: CloudCostTree
  id: cost
  uses: rulssss/cloudcosttree@v1
  with:
    infra-path: ./infra

- if: steps.cost.outputs.violations-found == 'true'
  run: echo "Found something worth a second look."
```

Minimal inline example, if you'd rather not use the action at all and wire
the CLI up by hand:

```yaml
- name: Enforce cost & governance policies
  id: guard
  run: |
    set +e   # GitHub Actions runs steps with `bash -e`; we want the exit code, not an abort
    cloudcosttree ci check ./infra -policies policies.yaml
    echo "exit_code=$?" >> "$GITHUB_OUTPUT"

- name: Fail on blocking violations
  if: steps.guard.outputs.exit_code == '2'
  run: exit 1
```

That example only gates the build; it doesn't post anything. On a runner
without `gh` preinstalled (self-hosted runners aren't guaranteed to have
it, unlike GitHub-hosted ones), swap the `run:` step for [`ci comment
github`](#ci-comment) instead: it reads `$GITHUB_TOKEN` and the PR number
from the same environment GitHub Actions already sets, so only `env:
GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}` needs adding:

```yaml
- name: Enforce cost & governance policies, post as a PR comment
  run: cloudcosttree ci comment github ./infra -policies policies.yaml
  env:
    GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

## GitLab CI

GitLab sets `CI=true` and `GITLAB_CI=true` on every job automatically, so
`cloudcosttree` already detects it (colors off, structured output). There's
no GitLab equivalent of `$GITHUB_STEP_SUMMARY`, so publish the report as a
job artifact; for the merge request comment itself, use
[`ci comment gitlab`](#ci-comment): it already reads `$CI_PROJECT_ID`,
`$CI_MERGE_REQUEST_IID`, and `$CI_API_V4_URL` (all set automatically on a
merge-request pipeline), needing only a `$GITLAB_TOKEN` CI/CD variable
(a project access token with `api` scope, configured once) to authenticate.
It finds and updates CloudCostTree's own previous note on later runs
instead of piling up a new one every time: GitLab's plain REST API has no
built-in "edit my last comment" concept, so this is exactly the
find-by-hidden-marker-then-`PUT` logic a hand-written script would
otherwise need, just already built in.

```yaml
stages:
  - cost

variables:
  INFRA_PATH: infra
  POLICIES_PATH: policies.yaml
  CLOUDCOSTTREE_RELEASE: latest # or pin a tag, e.g. v0.1.3

cost-guard:
  stage: cost
  image: alpine:3.20
  rules:
    - if: '$CI_PIPELINE_SOURCE == "merge_request_event"'
  before_script:
    - apk add --no-cache curl
    - |
      tag="$CLOUDCOSTTREE_RELEASE"
      if [ "$tag" = "latest" ]; then
        tag=$(curl -fsSL https://api.github.com/repos/rulssss/cloudcosttree/releases/latest | grep '"tag_name"' | cut -d '"' -f4)
      fi
      curl -fsSL "https://github.com/rulssss/cloudcosttree/releases/download/${tag}/cloudcosttree-linux-amd64" -o /usr/local/bin/cloudcosttree
      chmod +x /usr/local/bin/cloudcosttree
      curl -fsSL "https://github.com/rulssss/cloudcosttree/releases/download/${tag}/prices.json" -o prices.json
    # Optional, Roots: set CLOUDCOSTTREE_LICENSE_KEY as a masked CI/CD
    # variable to get Roots entitlement confirmed live on every run, no
    # per-machine activation seat spent doing it.
    #
    # Required for the merge request comment below: a project access token
    # with `api` scope, as a masked CI/CD variable named GITLAB_TOKEN.
  script:
    - cloudcosttree ci comment gitlab "$INFRA_PATH" -policies "$POLICIES_PATH" -prices prices.json > cost-report.json; echo "CT_EXIT=$?" >> ct.env
    - source ct.env
    - if [ "$CT_EXIT" = "2" ]; then echo "Blocking policy violations found."; exit 1; fi
    - if [ "$CT_EXIT" = "1" ]; then echo "Only non-blocking (warn) violations, not failing the pipeline."; fi
  artifacts:
    when: always
    paths:
      - cost-report.json
```

## Azure Pipelines

Azure Pipelines sets `TF_BUILD=True` on every run, which `cloudcosttree`
also detects. Use `##vso[task.logissue ...]` logging commands (Azure's
equivalent of GitHub's annotations) for the fail/warn notices below. Posting
the report as an actual PR comment (an Azure Repos "PR thread") needs the
pipeline's own OAuth token: enable **Allow scripts to access the OAuth
token** under this pipeline's Settings first (off by default). Azure
auto-populates env vars for most of what [`ci comment
azure`](#ci-comment) needs (`SYSTEM_COLLECTIONURI`, `SYSTEM_TEAMPROJECT`,
`BUILD_REPOSITORY_NAME`, `SYSTEM_PULLREQUEST_PULLREQUESTID`), but not the
OAuth token itself (`System.AccessToken` has no automatic env-var mapping)
, that one still needs mapping by hand, below. It finds and replies to
CloudCostTree's own previous thread on later runs instead of opening a new
one every time.

```yaml
trigger: none
pr:
  branches:
    include:
      - "*"

variables:
  INFRA_PATH: infra
  POLICIES_PATH: policies.yaml
  CLOUDCOSTTREE_RELEASE: latest # or pin a tag, e.g. v0.1.3

pool:
  vmImage: ubuntu-latest

steps:
  - script: |
      tag="$(CLOUDCOSTTREE_RELEASE)"
      if [ "$tag" = "latest" ]; then
        tag=$(curl -fsSL https://api.github.com/repos/rulssss/cloudcosttree/releases/latest | grep '"tag_name"' | cut -d '"' -f4)
      fi
      curl -fsSL "https://github.com/rulssss/cloudcosttree/releases/download/${tag}/cloudcosttree-linux-amd64" -o $(Agent.TempDirectory)/cloudcosttree
      chmod +x $(Agent.TempDirectory)/cloudcosttree
      curl -fsSL "https://github.com/rulssss/cloudcosttree/releases/download/${tag}/prices.json" -o $(Agent.TempDirectory)/prices.json
      echo "##vso[task.prependpath]$(Agent.TempDirectory)"
    displayName: "Install CloudCostTree"

  # Optional, Roots: set CLOUDCOSTTREE_LICENSE_KEY as a secret pipeline
  # variable to get Roots entitlement confirmed live on every run, no
  # per-machine activation seat spent doing it.
  - script: |
      set +e
      cloudcosttree ci comment azure $(INFRA_PATH) -policies $(POLICIES_PATH) -prices $(Agent.TempDirectory)/prices.json
      echo "##vso[task.setvariable variable=exitCode]$?"
    env:
      # System.AccessToken has no automatic env-var mapping (unlike the
      # System.CollectionUri/System.TeamProject/Build.Repository.Name/
      # System.PullRequest.PullRequestId variables ci comment reads on its
      # own), it only becomes usable once mapped explicitly here, and only
      # once "Allow scripts to access the OAuth token" is enabled above.
      SYSTEM_ACCESSTOKEN: $(System.AccessToken)
    displayName: "Enforce cost & governance policies, post as a PR comment"

  - script: |
      echo "##vso[task.logissue type=error]CloudCostTree found blocking policy violations."
      exit 1
    condition: eq(variables['exitCode'], '2')
    displayName: "Fail on blocking violations"

  - script: echo "##vso[task.logissue type=warning]CloudCostTree found only non-blocking (warn) policy violations."
    condition: eq(variables['exitCode'], '1')
    displayName: "Note non-blocking warnings"
```

On a non-PR build (no `System.PullRequest.PullRequestId`, e.g. a push to
main), `ci comment` fails outright with a "missing pull request" error
instead of silently skipping the comment step; add a `condition:
eq(variables['Build.Reason'], 'PullRequest')` on the "Enforce cost &
governance policies" step above if this pipeline also runs on non-PR
triggers.

## Bitbucket Pipelines

Bitbucket Pipelines sets `CI=true` on every run, which `cloudcosttree`
already detects. Unlike GitLab/Azure Pipelines above, posting a PR comment
here needs no separate token or pipeline setting at all: every Bitbucket
Pipelines run gets a repository-scoped OAuth token for free in
`$BITBUCKET_STEP_OAUTH_TOKEN`, which [`ci comment
bitbucket`](#ci-comment) already reads by default, good enough to comment
on the pull request that triggered the run. It finds and updates
CloudCostTree's own previous comment on later runs instead of adding a new
one every time.

```yaml
pipelines:
  pull-requests:
    "**":
      - step:
          name: Cost & policy check
          image: alpine:3.20
          script:
            - apk add --no-cache curl
            - |
              tag="latest"
              if [ "$tag" = "latest" ]; then
                tag=$(curl -fsSL https://api.github.com/repos/rulssss/cloudcosttree/releases/latest | grep '"tag_name"' | cut -d '"' -f4)
              fi
              curl -fsSL "https://github.com/rulssss/cloudcosttree/releases/download/${tag}/cloudcosttree-linux-amd64" -o /usr/local/bin/cloudcosttree
              chmod +x /usr/local/bin/cloudcosttree
              curl -fsSL "https://github.com/rulssss/cloudcosttree/releases/download/${tag}/prices.json" -o prices.json
            # Optional, Roots: set CLOUDCOSTTREE_LICENSE_KEY as a secured
            # repository variable to get Roots entitlement confirmed live on
            # every run, no per-machine activation seat spent doing it.
            - set +e
            - cloudcosttree ci comment bitbucket infra -policies policies.yaml -prices prices.json > cost-report.json
            - export CT_EXIT=$?
            - if [ "$CT_EXIT" = "2" ]; then echo "Blocking policy violations found."; exit 1; fi
            - if [ "$CT_EXIT" = "1" ]; then echo "Only non-blocking (warn) violations, not failing the pipeline."; fi
          artifacts:
            - cost-report.json
```

## A plan JSON as input

Atlantis, Spacelift, env0, Scalr and Terraform Cloud already run `terraform
plan` with the workspace's real credentials and backend. CloudCostTree can
price that plan directly: give it the JSON `terraform show -json <planfile>`
(or `tofu show -json <planfile>`) prints.

```sh
cloudcosttree plan.json                           # the cost of what the plan leaves behind
cloudcosttree ci diff plan.json -format text      # what the plan changes, from this one file
```

- No `terraform` binary, no cloud credentials and no backend access on the
  CloudCostTree side: the plan already holds the resolved values, and its
  `prior_state` is the state it was planned against (refreshed, when the
  plan ran with credentials). That is the baseline `ci diff` uses when it
  gets only the plan. A first apply has no prior state: the baseline is $0.
- The result matches what CloudCostTree builds when it plans the directory
  itself, and the baseline matches the state file the plan was made
  against (both pinned by tests, for Terraform 1.15.6 and OpenTofu 1.13.11).
- Text before the JSON is skipped: Atlantis writes Terraform's warnings
  into the same file.
- The saved binary plan (`terraform plan -out tfplan`) can't be read: only
  Terraform/OpenTofu can. Pass the output of `show -json` instead. A plan
  that ended with an error (`"errored": true`) is refused, since it is
  incomplete.
- Budget caps work as anywhere else: `-max-monthly-cost` on every plan,
  `-max-monthly-increase` with CloudCostTree Roots.

## Atlantis

[Atlantis](https://www.runatlantis.io) runs a custom workflow step after its
own plan; the step's output goes into the comment Atlantis posts on the PR.
A server-side workflow (`atlantis server --repo-config repos.yaml`):

```yaml
repos:
  - id: /.*/
    workflow: cloudcosttree

workflows:
  cloudcosttree:
    plan:
      steps:
        - init
        - plan
        - show   # writes the plan as JSON to $SHOWFILE
        - run: cloudcosttree ci diff "$SHOWFILE" -format text -max-monthly-cost 5000
```

- `$SHOWFILE` is the plan JSON, so the step prices the change without
  credentials of its own and without planning again.
- Atlantis shows a step's output inside the `diff` code block of its
  comment. `-format text` is made for it: plain lines, with `+`, `-` and
  `!` lines colored by that block.
- Exit 2 (a cap exceeded) makes Atlantis mark the plan as failed, and it
  then refuses `atlantis apply` for that plan. Leave the cap out to only
  report. On a failed plan Atlantis shows the step's output first, under
  "Plan Error"; on a plan that passes, after the plan.
- Exit 1 also fails the plan; see
  [Exit 1 in Atlantis and Spacelift](#exit-1-in-atlantis-and-spacelift).
- Each Atlantis project runs the step on its own plan: one cost section per
  project, and a cap fails only the project over it.
- Defining the workflow in the repo's `atlantis.yaml` instead needs the
  server to allow it (`allow_custom_workflows`); Atlantis recommends the
  server-side form, since a repo-defined workflow runs commands on the
  server.

Tested live with Atlantis v0.50.0 and Terraform 1.15.6, with two projects
in one PR. A `repos.yaml`, an
`atlantis.yaml` and a Dockerfile that adds the binary and price catalog to
the Atlantis image are in
[`examples/atlantis`](examples/atlantis).

## Spacelift

> Written from Spacelift's documentation, **not tested on a live Spacelift
> account**. The CloudCostTree commands were run locally against a real
> plan, chained with `&&` the way Spacelift runs hooks.

[Spacelift](https://spacelift.io) runs `after_plan` hooks right after the
plan, joined to the plan command with `&&`: a hook that fails fails the run.
In `.spacelift/config.yml`:

```yaml
version: "2"
stack_defaults:
  after_plan:
    - ( cd /tmp && base=https://github.com/rulssss/cloudcosttree/releases/download/v0.2.45 && curl -fsSL -O "$base/cloudcosttree-linux-amd64" -O "$base/prices.json" -O "$base/checksums.txt" && grep -E ' (cloudcosttree-linux-amd64|prices\.json)$' checksums.txt | sha256sum -c - && mv cloudcosttree-linux-amd64 cloudcosttree && chmod +x cloudcosttree )
    - terraform show -json spacelift.plan > /tmp/plan.json
    - /tmp/cloudcosttree ci diff /tmp/plan.json -prices /tmp/prices.json -format text -export json:cloudcosttree.custom.spacelift.json
```

- The first hook downloads a pinned release and checks it against the
  release's `checksums.txt`; its subshell keeps the other hooks in the
  project root, where `spacelift.plan` is. The text report lands in the
  run log. OpenTofu stacks use `tofu show -json`.
- To stop a run from the hook (any Spacelift plan), add
  `-max-monthly-cost <n>`: exit 2 fails it. Exit 1 fails it too (see
  [Exit 1 in Atlantis and Spacelift](#exit-1-in-atlantis-and-spacelift)).
- `-export json:cloudcosttree.custom.spacelift.json` writes the full report
  at the project root. Spacelift merges every `<key>.custom.spacelift.json`
  file into the plan policy's input, so a plan policy (Spacelift's paid
  plans) can read it as `input.third_party_metadata.custom.cloudcosttree`
  and `deny` or `warn` on `delta_monthly_usd`, `current_monthly_usd` or
  `policy_violations`.

The config and an example policy are in
[`examples/spacelift`](examples/spacelift).

### Exit 1 in Atlantis and Spacelift

Both fail on any non-zero exit, not only on 2. On Free, `ci diff` exits 1
only when the run itself fails (a plan it can't read, no price catalog),
so failing then is what you want. With Roots policies (`policies.yaml`),
exit 1 also means warn-only violations, which then fail the plan as well.
To let warnings through and fail only on blocking violations and caps:

```sh
cloudcosttree ci diff "$SHOWFILE" -format text -max-monthly-cost 5000 || [ $? -ne 2 ]
```

That lets a failed run through too, so the cost report can then be
missing without the plan failing.

## env0 and Scalr

Neither was tested live; what follows is from their documentation.

- **Scalr** documents its plan file for custom hooks: run after the plan,
  `terraform show -json /opt/data/terraform.tfplan.bin > plan.json`, then
  `cloudcosttree ci diff plan.json -format text`. The hook's output shows in
  the run's console. Scalr's docs don't say whether a failing hook fails the
  run, so check that before relying on a cap to stop it.
- **env0** stops a deployment when a custom flow command (`env0.yml`, e.g.
  `terraformPlan: after:`) exits non-zero, but its docs don't give custom
  steps the plan file's path. A step can make its own plan
  (`terraform plan -out cct.tfplan && terraform show -json cct.tfplan >
  plan.json`) at the cost of planning twice, or price the plan JSON env0
  lets you download after the deployment (UI or API).

## Terraform Cloud

A Terraform Cloud/Enterprise workspace can be priced from its current state,
live (`cloudcosttree tfc://<org>/<workspace>`, auth via `TFE_TOKEN`), or
from a pulled state file:

```sh
terraform state pull > terraform.tfstate
cloudcosttree ci check terraform.tfstate -policies policies.yaml
```

That is deployed infrastructure, the last successful apply. To price a
change before it is applied, run `terraform show -json` on the plan in a CI
step and use [A plan JSON as input](#a-plan-json-as-input). Pricing inside
Terraform Cloud's own run (run tasks) isn't supported.

## Other CI systems

Jenkins, CircleCI, Buildkite, and anything else not covered above.
`cloudcosttree` already detects `JENKINS_URL`, `CIRCLECI`, and `BUILDKITE`
(see [CI detection and colored output](#ci-detection-and-colored-output)
below) alongside the generic `CI=true` convention nearly every CI system
sets, colors turn off and output stays clean automatically, no setup
needed for that part. There's no dedicated walkthrough for these three the
way there is for GitHub Actions/GitLab CI/Azure Pipelines/Bitbucket
Pipelines above, because the two things a platform-specific guide would
normally add are already covered generically:

- **Installing the binary**: identical everywhere; see [Installing
  CloudCostTree in a pipeline](#installing-cloudcosttree-in-a-pipeline)
  below. The same `curl`/`chmod` two-liner runs in a Jenkins agent, a
  CircleCI executor, or a Buildkite agent exactly as it does in the GitLab
  CI example above (Jenkins/CircleCI/Buildkite are all "bring your own
  shell script" platforms with no reusable-action equivalent, same as
  GitLab).
- **Gating the build**: `cloudcosttree ci check <path> -policies
  <path>` behaves identically regardless of what's invoking it: exit `0`
  clean, `1` warn-only, `2` blocking violations (see [`ci
  check`](#ci-check) above). Check `$?` after the command the same way the
  GitLab example does.

The one piece that's genuinely platform-specific is posting the result as
a PR/MR comment, and that's determined by **where your code is hosted**
(GitHub, GitLab, Bitbucket, ...), not by which CI system is running the
job. [`ci comment <platform>`](#ci-comment) already handles all four, so a
Jenkins job building a GitHub-hosted repo runs `cloudcosttree ci comment
github` with a `GITHUB_TOKEN` supplied as a Jenkins credential (mapped to
the `GITHUB_TOKEN` env var) instead of Actions' automatic one; a CircleCI
job building a GitLab-hosted repo runs `cloudcosttree ci comment gitlab`
the same way, with `$GITLAB_TOKEN`/`$CI_PROJECT_ID`/`$CI_MERGE_REQUEST_IID`
set as that CI system's own environment/context variables mirroring
GitLab's. Use whichever of the four `ci comment` platform names matches
your **git host**, not your CI system, and swap only the install/trigger
boilerplate for your platform's own syntax.

## CI detection and colored output

Every `cloudcosttree` command (not just `ci`) checks, at startup, whether
it looks like it's running in a pipeline:

- the generic `CI=true` convention (set by GitHub Actions, GitLab CI,
  Travis, Bitbucket Pipelines, and most others), or
- one of `GITHUB_ACTIONS`, `GITLAB_CI`, `TF_BUILD` (Azure Pipelines),
  `JENKINS_URL`, `CIRCLECI`, `BUILDKITE` being set, or
- the [`NO_COLOR`](https://no-color.org) convention (any non-empty value).

When any of those apply, ANSI color codes are omitted from every command's
output: raw escape codes only add noise to a log viewer that doesn't
render them, and structured output (JSON, annotations) is unaffected
either way.

## Output in another language

In CI everything is in English unless you ask for another language: set
`CLOUDCOSTTREE_LANG` (`es`, `pt`, `de` or `ja`) for the whole job, or pass
`--lang` to one command. The log, the pull request comment and suggestions,
the step summary, the annotations and Slack messages follow it. JSON, CSV
and exit codes never change, so a later step can keep reading them.

```yaml
env:
  CLOUDCOSTTREE_LANG: es
```

## Installing CloudCostTree in a pipeline

CloudCostTree's main source repository is private (its licensing/pricing
logic isn't open source), so nothing above ever clones it; every example
downloads a prebuilt binary instead, published as GitHub Releases on the
public [`rulssss/cloudcosttree`](https://github.com/rulssss/cloudcosttree)
repository (linux/darwin/windows, amd64/arm64, alongside the price catalog
each release was built with).

- The **GitHub Action** does this for you automatically: see
  [action.yml](https://github.com/rulssss/cloudcosttree/blob/main/action.yml)
  in that repo for exactly how (`gh release download`, no `git clone`, no
  Go toolchain needed on the runner).
- The **GitLab CI / Azure Pipelines** examples above, which have no
  equivalent of a reusable action, do it explicitly with `curl`:

  ```sh
  curl -fsSL "https://github.com/rulssss/cloudcosttree/releases/latest/download/cloudcosttree-linux-amd64" -o cloudcosttree
  chmod +x cloudcosttree
  curl -fsSL "https://github.com/rulssss/cloudcosttree/releases/latest/download/prices.json" -o prices.json
  ```

  (the examples above resolve the "latest" tag explicitly first, since
  `.../releases/latest/download/...` redirects rather than being a stable
  URL some `curl` setups won't follow by default; see either example's
  `before_script`/install step for the exact one-liner.)

No PAT, no authentication, no Go toolchain on the runner at all: this was
the "once binary releases exist" future this section used to describe;
they exist now.
