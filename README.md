# CloudCostTree

Understand, question, and experiment with what your AWS infrastructure
will cost, before you `terraform apply` (or `tofu apply`). CloudCostTree
reads your infrastructure-as-code (Terraform or OpenTofu, CloudFormation,
Pulumi, a raw Terraform state file, or its own YAML/JSON) and renders a cost breakdown, FinOps
savings recommendations, governance/cost policy checks, and a what-if
simulator for testing changes before they hit your cloud bill. AWS-only by
design, CLI-only by design: no multi-cloud, no hosted dashboard, no account
required to see a cost tree.

**Open source.** The CLI core, the VS Code extension and the price-catalog
generator are open source under the Apache License 2.0; the CLI's code is in
[`cli/`](cli/). Everything that works from your own files is in it. Reading
your live AWS account, enforcing cost guardrails and policies, and scoping
IAM policies to exact ARNs make up **CloudCostTree Roots**, the plan for
teams, built into the official binaries (see [Open source vs
Roots](#open-source-vs-roots)).

**CloudCostTree never applies infrastructure changes.** Every simulated
change (a what-if, `--optimize`, a scenario) is written to a new file or
directory (`--write-changes`), never to your original source, and never
executed against AWS. `guard` gates or warns before your own `terraform
apply` runs; it never runs one itself. Nothing this tool does can create,
modify, or destroy a real cloud resource.

```
$ cloudcosttree main.tf

Provider: AWS
Resources: 26 (8 billable)
Current total: $669.62/mo
List price · AWS on-demand · before Savings Plans / Reserved Instances / credits / tax

terraform (AWS)                                 $669.62/mo
├── main      VPC + NAT gateway                  $36.50/mo
├── app       ALB                                $16.43/mo
├── app       EC2 m5.large                       $70.08/mo
├── app_data  EBS gp3 100GB                       $8.00/mo
├── cache     ElastiCache r6g.large             $150.38/mo
├── primary   RDS db.r5.large Multi-AZ          $388.00/mo
└── backups   S3 bucket                           $0.23/mo

Cost Score: A (93/100)

FinOps recommendations (save ~$194.00/mo)
→ primary: RDS Multi-AZ doubles compute cost: run Single-AZ if this DB doesn't need standby HA. −$194.00/mo
→ primary: db.r5.large has a Graviton equivalent (db.r6g.large): typically 20–40% less.
→ app: m5.large has a Graviton equivalent (m6g.large): typically 20–40% less.
```

## Quick start

```
$ cloudcosttree demo
```

No files of your own, no AWS account: `cloudcosttree demo` runs a small
bundled example through this tool's real pricing and FinOps engine (the
same rules and rates a real file gets), so there's something to see in
under a minute before pointing this at your own infrastructure. The VS
Code extension offers the same thing as a one-time "Run Demo" prompt on
first activation (dismissible, never runs automatically without a click;
see [VS Code extension](#vs-code-extension) below).

Starting something new? [`examples/best-practices`](examples/best-practices)
has three Terraform templates (a serverless API, a web app and a static site)
with the cost decisions already made and explained, for dev and prod.

## Who this is for

CloudCostTree is for anyone who wants to question a plan's cost impact
before committing to it, not just see a number after the fact. That
fits an individual estimating their own AWS bill just as well as it fits
a company's platform, DevOps, or FinOps team checking infrastructure-as-code
as part of their normal review workflow, backed by real breadth of
coverage, not a narrow calculator. Today that means AWS: its Terraform
reader recognises 147 AWS resource types and prices them with real,
fetched-from-AWS rates (see [Supported AWS resources](#supported-aws-resources)
below).

For context: AWS itself has 240+ services; everything this tool doesn't
price is either not a fixed-capacity "resource" a cost tree can represent
at all (most of AWS's usage-billed services: Textract, Rekognition, Step
Functions, and similar have no per-resource flat rate to price against,
only per-call/per-event billing), or just hasn't been mapped yet.

## Known limitations at a glance

The full picture lives in [Supported AWS resources](#supported-aws-resources)
and the sections below, but the short version: **AWS-only, no multi-cloud**;
an Auto Scaling Group using `mixed_instances_policy` stays unpriced from
declared config alone (`--with-usage` resolves it from real AWS data; see
below); CloudFormation input never carries a real post-apply
resource ID by itself (unlike Terraform/Pulumi input, which always does).
`--with-usage` enrichment needs the extra `--stack-name <name>` flag to
resolve one live, since a plain template has no state of its own to read it
from; and Amazon Managed Grafana isn't mapped: it bills per active
Viewer/Editor/Enterprise-Plugin user, and `aws_grafana_workspace` declares
no user count to price against at all. An EC2 instance's operating system
comes from its AMI (see [EC2 operating system](#ec2-operating-system-from-the-ami)):
when the AMI can't be identified (a literal AMI ID, or Pulumi input) it's
priced at the Linux rate and the report says so; an AMI with a license
the catalog has no rate for (SQL Server, Ubuntu Pro...) stays unpriced.
Everything else this tool doesn't
price is either genuinely free
(a VPC, a security group) or just hasn't been mapped yet; see below for the
full, honest list of what that covers and why. The [IAM policy
generator](#iam-policy-generator) has its own, separate coverage: 1702
resource types today, each with a real, correctly scoped `Action` list.
`Resource` is `"*"` on Free; Roots narrows it to the real per-instance ARNs a
deployment declares wherever a static scan can resolve them (88.4% of
mapped types today — the rest are AWS-assigned identifiers no static scan
can know ahead of a real deploy, and correctly stay wildcarded with a
labeled note, never guessed). An unmapped resource type shows up as a
clearly labeled warning, never a silent gap.

## Table of contents

- [Quick start](#quick-start)
- [Who this is for](#who-this-is-for)
- [Known limitations at a glance](#known-limitations-at-a-glance)
- [Install](#install)
- [Commands](#commands)
- [Input formats](#input-formats)
- [OpenTofu](#opentofu)
- [Supported AWS resources](#supported-aws-resources)
- [FinOps recommendations](#finops-recommendations)
- [Real usage volume (`--usage` file, every plan)](#real-usage-volume---usage-file)
- [Custom price books (every plan)](#custom-price-books)
- [Real Reserved Instance savings](#real-reserved-instance-savings)
- [Usage-aware FinOps (`--with-usage`, Roots)](#usage-aware-finops---with-usage)
- [Measured data transfer (`--flow-logs`, Roots)](#measured-data-transfer---flow-logs)
- [Reconcile with your real bill (`--reconcile`, Roots)](#reconcile-with-your-real-bill)
- [What CloudCostTree does not claim](#what-cloudcosttree-does-not-claim)
- [What-if simulator](#what-if-simulator)
- [Optimize (`--optimize`)](#optimize)
- [Policies](#policies)
- [pre-commit hook (`precommit`)](#pre-commit-hook-precommit)
- [Local apply guard (`guard`, Roots)](#local-apply-guard-guard)
- [Cost Score](#cost-score)
- [History](#history)
- [Organization report (`org`, Roots)](#organization-report-org-roots)
- [Exports](#exports)
- [CI/CD](#cicd)
- [IAM policy generator (`iam`)](#iam-policy-generator)
- [AI assistants (MCP server)](#ai-assistants-mcp-server)
- [VS Code extension](#vs-code-extension)
- [Open source vs Roots](#open-source-vs-roots)
- [Architecture](#architecture)
- [License](#license)

## Install

CloudCostTree is meant to be installed as the **VS Code extension** (see
[VS Code extension](#vs-code-extension) below) or via the `cloudcosttree`
CLI binary directly (or [built from source](#build-from-source)).

```sh
# macOS / Linux
curl -fsSL https://cloudcosttree.com/install.sh | sh
```

```powershell
# Windows (PowerShell)
irm https://cloudcosttree.com/install.ps1 | iex
```

Installs the binary matching your OS/CPU into a folder you own (`~/.local/bin`
on macOS/Linux, `%LOCALAPPDATA%\cloudcosttree\bin` on Windows), no admin/
sudo needed, and adds it to your `PATH` automatically if it isn't already
there. To install by hand instead, grab a binary directly from
[cloudcosttree releases](https://github.com/rulssss/cloudcosttree/releases).

### Verifying downloads

Every release publishes a `checksums.txt` (the SHA-256 of each binary and
`prices.json`) plus `checksums.txt.sigstore.json`, a
[Sigstore](https://www.sigstore.dev/) signature of that file made by this
project's own release workflow (keyless: no long-lived signing key exists to
leak). `install.sh`, `install.ps1`, the VS Code extension and the GitHub
Action all check the downloaded binary against `checksums.txt` and refuse to
install it on a mismatch; `install.sh` also verifies the signature itself
when [`cosign`](https://docs.sigstore.dev/cosign/system_config/installation/)
is on your `PATH`.

To verify a manual download yourself:

```sh
# 1. The signature: checksums.txt was produced by this project's release workflow
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/rulssss/Cost_tree/.github/workflows/release.yml@refs/heads/main" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com

# 2. The binary matches checksums.txt (shasum -a 256 -c on macOS)
sha256sum -c checksums.txt --ignore-missing
```

Together they prove a binary is the one this project's release workflow
built, and that it wasn't altered afterwards.

Also available via a real package manager, same binary either way:

```sh
# Homebrew (macOS/Linux)
brew install rulssss/cloudcosttree/cloudcosttree
```

```sh
# apt (Debian/Ubuntu, amd64/arm64) -- one-time repo setup, then a normal apt install
curl -fsSL https://rulssss.github.io/cloudcosttree-apt/cloudcosttree-archive-keyring.gpg \
  | sudo tee /etc/apt/keyrings/cloudcosttree-archive-keyring.gpg > /dev/null
echo "deb [signed-by=/etc/apt/keyrings/cloudcosttree-archive-keyring.gpg] https://rulssss.github.io/cloudcosttree-apt stable main" \
  | sudo tee /etc/apt/sources.list.d/cloudcosttree.list
sudo apt update && sudo apt install cloudcosttree
```

```sh
# pip (any OS with Python) -- a thin wrapper, downloads the same real binary on first run
pip install cloudcosttree
```

### Build from source

The open-source core builds with Go (the version in
[`cli/go.mod`](cli/go.mod)), no AWS account needed:

```sh
go install github.com/rulssss/cloudcosttree/cli/cmd/cloudcosttree@latest
```

or, from a clone of this repository, `./scripts/build.sh` (writes
`bin/cloudcosttree`). A source build is the open-source edition: every
command that works from your own files, the MCP server and the price
catalog generator. The [Roots](#open-source-vs-roots) features need the
official binaries above; `cloudcosttree version` says which one you have.

The CLI is self-contained: `data/prices.json` (the price catalog) travels
with it, and CloudCostTree itself never reads your AWS credentials or calls
AWS for an `analyze`/`tree`/`diff` run. What does touch the network:

- The price catalog: downloaded on first run when it's missing, and
  refreshed on its own when it's more than 15 days old (a public file from
  this project's GitHub, no account needed; a short timeout, and an
  offline run just keeps the catalog it has). `update-prices` fetches it
  on demand; a failed download is retried on the next run. Where
  the catalog that ships next to the binary can't be written (the apt
  package's `/usr/bin/data/prices.json` is owned by root), the refresh is
  saved to `~/.cloudcosttree/prices.json` instead and used from that run
  on ("Saved to ..." on stderr): with both present, the CLI reads the one
  with the newer `last_updated`, so a later `apt upgrade` that brings a
  newer bundled catalog takes over again. A read-only file passed with
  `-prices` is left as it is.
- `terraform plan` (or `tofu plan`), for a Terraform/OpenTofu folder,
  Terragrunt or Atmos: see [AWS credentials and the plan](#aws-credentials-and-the-plan).
- Opt-in: the Roots flags that read your own AWS account (`--with-usage`,
  `--reconcile`, the Flow Logs and S3-store options), the `license`
  commands (the license service: `buy`, `activate`, `status`, `machines`,
  `deactivate`, `add-machines`, `remove-machines`), and
  `--export slack:<https://...>` (POSTs to your own Slack webhook URL, if
  you pass one).

### AWS credentials and the plan

To price a Terraform or OpenTofu folder (Terragrunt and Atmos too),
CloudCostTree runs `terraform init` and `terraform plan` (or the `tofu`
ones) on your machine, and Terraform uses whatever AWS credentials are
active (environment variables, `AWS_PROFILE`, SSO, an instance role),
exactly as in any plan. This happens on the Free edition too: it is
Terraform reading, not CloudCostTree. With credentials, Terraform:

- resolves `data` blocks to their real values: `data "aws_ami"` looks up
  the AMI ID and its billing platform (which is how an instance's OS rate
  is known, see [EC2 operating system](#ec2-operating-system-from-the-ami)),
  `data "aws_vpc"` the VPC, `data "aws_caller_identity"` the
  account ID, `data "terraform_remote_state"` another stack's outputs;
- reads the state from the configuration's backend, when it has a remote
  one (an S3 bucket, for example), and refreshes the resources already in
  it.

These are reads: the plan creates and changes nothing in your account,
apart from the usual state lock while it runs (a lock entry in your
backend, released at the end). `init` downloads the providers and modules
from their registries and writes `.terraform/` and the lock file in the
folder, as it always does. The plan is written to a private temporary
folder outside your configuration (never your own `tfplan`), read on your
machine and deleted; nothing is sent to this project.

That is all the Free edition uses credentials for. Pricing with your real
usage (CloudWatch utilization, live Spot prices, your Savings Plans and
Reserved Instances, measured data transfer, what AWS billed you) is
[Roots](#open-source-vs-roots) (`--with-usage`, `--reconcile`,
`--flow-logs`): active credentials alone don't turn it on.

Without credentials, or when they fail (a role in the provider's
`assume_role` or `assume_role_with_web_identity` that can't be assumed
here counts, such as a CI token file this machine doesn't have), a plain
Terraform/OpenTofu folder, a Terragrunt tree or an Atmos stack is planned
again with throwaway keys,
the provider's `skip_*` flags and `-refresh=false` (a temporary
`zzzz_cloudcosttree_credential_override.tf` in the folder, each Terragrunt
unit or each Atmos component, removed afterwards, with Terragrunt's copies
in `.terragrunt-cache`; it sorts after any override file of your own, or
the `providers_override.tf.json` Atmos writes, so a `profile` set there
doesn't come back). The same override clears `allowed_account_ids`/
`forbidden_account_ids` and replaces the provider's `assume_role`/
`assume_role_with_web_identity` blocks with ones that assume nothing,
including those a Terragrunt `generate` block or an Atmos stack's
`providers` section adds. The provider's `ec2`, `sts`, `ssm`, `kms`, `acm`,
`iam`, `route53` and `secretsmanager` endpoints point at
a small local server inside CloudCostTree (127.0.0.1, only for that plan)
that answers the `data` lookups whose stand-in value gives the same
estimate as the real one; everything else still goes to AWS with the
throwaway keys and fails. Answered without credentials:

- `aws_availability_zones` / `aws_availability_zone`: the region's real
  zone list (35 regions, read on 2026-12-22/23), with its filters,
  `all_availability_zones` and `exclude_names`. It is the list an account
  sees by default; yours may differ (us-west-1 and ap-northeast-1 show
  each account a subset), and a count built from it would follow, so the
  run says when it was used. In me-south-1, ap-east-1, ap-east-2,
  ap-southeast-4, eu-south-2, il-central-1 and sa-west-1 the list comes
  from AWS's public region parameters, which hold Availability Zones only:
  there `all_availability_zones = true` (which adds Local Zones) keeps
  asking for credentials.
- `aws_ami`, only when the filter can only match Linux/UNIX images: a name
  starting with `al2023-ami-`, `amzn2-ami-`, `amzn-ami-` or
  `bottlerocket-` from Amazon (`amazon`, or the account that publishes
  them in that region), or `ubuntu/images/` from Canonical
  (`099720109477`). Every public image those match was checked to be
  billed as Linux/UNIX in 34 regions (all but me-south-1, whose endpoint
  didn't answer). Amazon's account IDs change per region: `137112412989`
  finds no Amazon Linux image in opt-in regions such as af-south-1, and
  Bottlerocket has one account per region. An ID that publishes nothing by
  that name in the region keeps asking for credentials; `amazon` works in
  all of them.
  Windows, RHEL, SUSE, SQL Server, Ubuntu Pro, your own or Marketplace
  images, a lookup by image ID, a broader pattern (`amzn2-*`) or an
  unknown filter keep asking for credentials: the EC2 rate comes from the
  AMI.
- `aws_ssm_parameter` for AWS's public AMI parameters
  (`/aws/service/ami-amazon-linux-latest/...`, `/aws/service/ami-windows-latest/...`,
  `.../image_id`, `.../ami-id`): the OS comes from the parameter's path.
- `aws_caller_identity` (stand-in account `123456789012`), and single
  `aws_vpc`, `aws_subnet` and `aws_security_group` lookups (stand-in IDs).
- Existing KMS, ACM, IAM, Route 53 and Secrets Manager resources looked up
  one at a time: `aws_kms_key`, `aws_kms_alias`, `aws_acm_certificate`,
  `aws_iam_role`, `aws_iam_policy`, `aws_iam_instance_profile`,
  `aws_route53_zone` and `aws_secretsmanager_secret` (its metadata, never
  its value). The stand-in echoes what the block names (the ARN, ID or
  name, with account `123456789012` when the block gives none), so it
  prices the same only when the configuration reads an identifier from
  it: `id`, `arn`, `name` (plus `key_id`, `target_key_id`/`target_key_arn`,
  `domain`, `zone_id`, `role_name`/`role_arn`/`role_id`). Anywhere a
  configuration reads anything else from one of them (`multi_region`,
  `private_zone`, `name_servers`, a policy document, a certificate body,
  the whole object, a splat), that service's lookups keep asking for
  credentials. An alias, a certificate by domain, a policy by name and a
  zone by name are only answered when the block writes the name as a
  literal (AWS lists them all and the provider filters on your machine,
  so the request doesn't say which one), and not for a certificate or
  zone filtered by `tags`, or a zone by `vpc_id`. While the configuration
  has `aws_iam_session_context`, `aws_route53_zones`,
  `aws_route53_records` or `aws_secretsmanager_secret_rotation` (they send
  one of those requests and read more from it), the lookup it shares
  isn't answered.

Whenever a lookup was answered this way, the run says which in a note
(on stderr; the MCP tools `estimate_cost`, `compare_cost` and `what_if`
add it to their summary, so an assistant knows which values were stand-ins).

Still needing credentials: `aws_subnets`, `aws_vpcs`, `aws_security_groups`,
`aws_ami_ids` and `aws_route_tables` (they count, and while one is anywhere
in the configuration, its singular sibling isn't answered either: AWS
can't tell the two requests apart), any other SSM parameter,
`aws_secretsmanager_secret_version` and the KMS encrypt/decrypt data
sources (their value could be anything), and every other data source
(`aws_ec2_instance_type`, `aws_iam_user`, ...). For those, CloudCostTree names the blocks
and the ways on (run with credentials, analyze the `.tfstate` instead, or
replace the blocks with fixed values). When that second plan fails,
Terragrunt and Atmos fall back to their static scan instead (so does a
Terragrunt or Atmos backend that needs credentials itself, such as an S3
`remote_state`: the override only changes the provider). `guard` does
neither: it applies the plan it priced, so it needs a real one.

To keep credentials away from the plan, unset them for the run, or
analyze the `.tfstate` instead. A `.tfstate` file, CloudFormation, CDK and
Pulumi inputs are read as they are, with no plan and no credentials.

## Commands

```
cloudcosttree demo                                                   # bundled example, no files or AWS account needed
cloudcosttree <infrastructure_file> [options]                        # tree view
cloudcosttree analyze <infrastructure_file> [what-if flags] [options] # what-if simulation, FinOps, policies
cloudcosttree diff <baseline_file> <current_file> [options]          # compare two states
cloudcosttree update-prices [options]                                # refresh the AWS price catalog (no AWS account)
cloudcosttree policy init|check|list|validate                        # governance/cost policies
cloudcosttree usage init                                             # scaffold a --usage volume-override file
cloudcosttree ci report|check|diff|comment                           # CI/CD-friendly output (see CI.md)
cloudcosttree history save|list|trend|compare|delete|export|import   # track cost over time
cloudcosttree license buy|activate|status|machines|deactivate         # CloudCostTree Roots
cloudcosttree license add-machines|remove-machines [packs]           # +5 machines per pack; you confirm from an emailed link first
cloudcosttree license billing                                        # email a link to the billing portal: card, invoices, cancel
cloudcosttree precommit [files...]                                   # price what a commit changes, offline (the pre-commit hook)
cloudcosttree guard -- terraform apply                               # local apply-time policy gate (not the CI Cost Guard workflow)
cloudcosttree guard -- tofu apply                                    # the same gate for OpenTofu
cloudcosttree org init [folder]                                      # find the stacks under a folder, write the org file (Roots)
cloudcosttree org report <org-file> [--check]                        # many stacks in one report: by team, account, env (Roots)
cloudcosttree org diff <org-file> --base <dir> [--head <dir>]        # what a pull request does to each team's cost and budget (Roots)
cloudcosttree iam <path> [--plan <planfile>] [--output text|json]    # least-privilege IAM policy this deployment needs, no AWS account
cloudcosttree iam <path> --used-by <role ARN>                        # what a role has and has used, against that policy (Roots)
cloudcosttree mcp                                                    # MCP server for AI assistants (see AI assistants below)
cloudcosttree version                                                # version and edition
cloudcosttree help [command]                                         # same as --help / <command> --help
```

Run `cloudcosttree --help` (or `<command> --help`) for the full flag
reference: every command documents its own options in detail. The three
report-producing commands (`tree` via the bare form, `analyze`, `diff`)
all share the same general options:

| Flag | Meaning |
|---|---|
| `-prices <path>` | AWS price catalog JSON (default: `./data/prices.json`, else the newer of `data/prices.json` next to the binary and `~/.cloudcosttree/prices.json`) |
| `-params <path>` | CloudFormation parameter overrides in JSON |
| `-d` / `--detailed` | Show Hour/Week/Month breakdown (tree mode) |
| `--dry-parse` | (`tree` mode only) Validate the parser recognizes the file and report resource count/types, no pricing; see [Commands](#commands) below |
| `--baseline <path>` | Baseline file for `diff` |
| `--policies <path>` | Governance/cost policies to check (falls back to `./policies.yaml`, then `~/.cloudcosttree/policies.yaml`) |
| `--usage <path>` | Declare real expected monthly traffic for request/GB/event-billed resources (Lambda, SQS, ...); see below. Every plan, no AWS account needed |
| `--price-overrides <path>` | Apply your own negotiated/EDP discount on top of the published catalog; see [Custom price books](#custom-price-books) below. Every plan, no AWS account needed |
| `--include-governance` | Also show governance-only FinOps findings (naming/tags) alongside real savings |
| `--with-usage` | (`analyze` and `diff`, **Roots**) enrich with real CloudWatch utilization + live Spot pricing; see below. On `diff`, applied to the baseline and current file independently |
| `--stack-name <name>` | (`analyze` and `diff`, with `--with-usage`, CloudFormation input only, **Roots**) the deployed stack name, needed to resolve real resource IDs for a CloudFormation template; see below. On `diff`, the same value is used for both files |
| `--accounts <path>` | (`analyze` and `diff`, with `--with-usage`) multi-account role mapping; see [Multi-region and multi-account](#multi-region-and-multi-account---accounts) below |
| `--reconcile` | (`analyze` and `diff`, **Roots**) read what AWS actually billed over the last 14 days (Cost Explorer, your own read-only credentials) and show it next to the list-price estimate; see [Reconcile with your real bill](#reconcile-with-your-real-bill) below. Cost Explorer bills you $0.01/request, so results are cached ~12h. With `--accounts`, reads every distinct role and merges |
| `--reconcile-refresh` | (with `--reconcile`) ignore the cache and re-query Cost Explorer now |
| `--reconcile-days <n>` | (with `--reconcile`) lookback window, default 14. A window over 14 days drops to service-level resolution — per-instance data isn't kept past 14 days |
| `--cost-allocation-tag <key>` | (with `--reconcile`) also break the comparison down by this cost-allocation tag key. The tag must be activated in the AWS billing console or Cost Explorer returns nothing for it |
| `--flow-logs` | (`analyze`, **Roots**, implies `--with-usage`) read your existing VPC Flow Logs (CloudWatch Logs destination) to price the data transfer CloudWatch can't isolate: cross-AZ / inter-AZ, direct-to-internet egress from public-subnet instances, and inter-region egress; see [Measured data transfer](#measured-data-transfer---flow-logs) below. Never enables Flow Logs; the Logs Insights scan is billed by AWS at ~$0.005/GB |
| `--scenario <path>` | (`analyze` only) Simulate changes to several resources at once from a YAML file; see [What-if simulator](#what-if-simulator) below |
| `--optimize` | (`analyze` only) Auto-build and simulate a what-if scenario from the FinOps recommendations, applying only the ones safe to apply mechanically; see [Optimize](#optimize) below |
| `--write-changes <dir>` | (`analyze` only) Write a what-if simulation's result to a new file/directory, never the original; see [What-if simulator](#what-if-simulator) below |
| `--max-monthly-cost <n>` | Fail the run (exit 1) if the total monthly cost exceeds `$n`; see [Budget caps](#budget-caps-no-policiesyaml-needed). Every plan |
| `--max-monthly-increase <n\|n%>` | (`diff` only, **Roots**) fail the run if the change adds more than `$n`/month or `n%` of the baseline; on Free it is shown, not enforced |
| `--lang <code>` | Language of the terminal output, the reports and the files it writes: `en`, `es`, `pt`, `de` or `ja`; works on every command, see [Language](#language---lang) below |
| `--export <format>[:path]` | Write a report in `md`/`csv`/`json`/`html`/`pr-comment`/`slack` (omit `:path` to print to stdout; a `slack:https://...` webhook URL posts directly instead) |

### Language (`--lang`)

The terminal output comes in English, Spanish, Portuguese, German and
Japanese: the cost report, the FinOps recommendations, the IAM review,
`--help`, notes and errors. So do the reports exported as Markdown, HTML or
`ci --format text`, and the comments in the files it writes (`usage init`,
`WHATIF_CHANGES.md`). The first of these that applies picks the language:

1. `--lang <code>`: `en`, `es`, `pt`, `de` or `ja`, on any command.
2. The `CLOUDCOSTTREE_LANG` environment variable, same codes.
3. The computer's language, only when run in a terminal (and not in CI):
   the locale variables (`LC_ALL`, `LC_MESSAGES`, `LANG`), else the macOS
   or Windows setting.
4. English, also when the language isn't one of the five.

```
cloudcosttree main.tf --lang es
export CLOUDCOSTTREE_LANG=ja
```

Without a terminal (a script, a pipe, CI) the output stays in English
unless you ask for another language, so nothing that reads it breaks.
What a whole team reads (the pull request comment, the pull request
suggestions, GitHub's step summary and annotations, Slack messages) is in
English whatever the computer's language is, until you ask for another one
with `--lang` or `CLOUDCOSTTREE_LANG`.

The [VS Code extension](#vs-code-extension) uses VS Code's own display
language for everything, the CLI it runs included; there is nothing to set.
For the texts inside the JSON it sets `CLOUDCOSTTREE_JSON_TRANSLATIONS=1`:
the document stays in English, and what is printed on stdout gets a
`translations` object at the end (English text → translated text). A JSON
file written to disk never has it.

Commands, flags, JSON, CSV, AWS names, IAM policies, the MCP server's
answers and what Terraform or AWS itself reports are the same in every
language, and amounts always read `$1234.56`.

`--dry-parse` (`cloudcosttree <file> --dry-parse`) skips pricing entirely:
useful in CI as a fast "does this tool even understand this file" check
before paying for a slower step like a live `terraform plan`:

```
$ cloudcosttree ./my-infra.tf --dry-parse
✓ Parsed ./my-infra.tf
  Provider: aws
  Region:   us-east-1
  Resources: 2
    ebs                            1
    ec2                            1
```

## Input formats

Auto-detected regardless of file extension:

- This tool's own YAML/JSON schema (see `examples/yaml/aws-basic.yaml`), the
  only format that can carry `resource_id`/`arn` by hand for `--with-usage`
  testing without a real Terraform state.
- Terraform (`.tf`, evaluated via a live `terraform plan` against whatever
  backend the config uses), or OpenTofu (`.tf`/`.tofu`, the same with
  `tofu plan`; see [OpenTofu](#opentofu) for how the binary is chosen).
  The plan uses your active AWS credentials when you have them; without
  them, a folder whose `data` blocks need nothing from AWS is planned
  again with throwaway keys and no AWS call, with nothing to change in
  your provider block. See
  [AWS credentials and the plan](#aws-credentials-and-the-plan). A
  `.tfstate` file (below) needs no plan and no credentials at all.
- A raw Terraform state file (`.tfstate`), no `terraform` binary or live
  plan needed, since the state is already a snapshot of deployed values.
- A plan made elsewhere: the JSON `terraform show -json <planfile>` (or
  `tofu show -json`) prints, as Atlantis, Spacelift or a CI step with its
  own credentials already have it. No `terraform` binary and no credentials
  needed; the result matches the plan CloudCostTree makes itself. Text
  before the JSON (Terraform warnings) is skipped. `ci diff plan.json`
  with only that file compares it with the state it was planned against
  (its `prior_state`; $0 on a first apply). The saved binary plan
  (`-out tfplan`) can't be read, only its `show -json` output, and a plan
  that ended with an error is refused. See
  [A plan JSON as input](CI.md#a-plan-json-as-input) in CI.md and
  `examples/plan-json/`.
- A CloudFormation template in JSON or YAML (`--params` for parameter
  overrides: a JSON object, `{"Size": "m5.large"}`, or the list the AWS CLI
  takes in `--parameters`, `[{"ParameterKey": "Size", "ParameterValue":
  "m5.large"}]`. An entry with `UsePreviousValue` doesn't say its value, so
  the template's default is used and a note names it). A YAML template, short tags included (`!Ref`, `!Sub`,
  `!GetAtt`...), gives the same result as its JSON form everywhere a template
  is accepted: estimates, `iam`, the MCP server, `precommit --any-format`
  and `org init`. What CloudFormation itself doesn't take (aliases, merge
  keys) is refused with its line. See `examples/cloudformation/yaml/`.
- A SAM template (`AWS::Serverless::*`): `Function`, `Api`, `HttpApi`,
  `SimpleTable`, `StateMachine` and `LayerVersion` are priced as the
  resources AWS makes of them, with the names AWS gives them, so there is no
  need to run `sam build` or `sam deploy` first. `Globals` (and
  `IgnoreGlobals`) are applied, and what SAM adds by itself is there too: the
  alias with its provisioned concurrency, the API of the events that name
  none (`ServerlessRestApi`, `ServerlessHttpApi`) with its stage and cache,
  the queues and topics of `DeadLetterConfig`, `SqsSubscription` and
  `EventInvokeConfig`, and what costs nothing: roles, permissions, event
  rules, function URLs, custom domains, usage plans and CodeDeploy groups.
  Where AWS ends a name with a hash of the code or the API (a function's
  version, an API's deployment), the name has no hash. The other types aren't priced (`Application`, whose
  template is somewhere else, `WebSocketApi`, `GraphQLApi`, `WebFunction`,
  `CapacityProvider`...): the rest of the template is, and a note names the
  ones left out (a template with nothing else is an error that says so).
  `iam` reads SAM templates the same way: see
  [its section](#iam-policy-generator). See also
  `examples/cloudformation/sam/`.
- What a template says without a deploy is worked out before pricing it:
  `Fn::ForEach` loops (`AWS::LanguageExtensions`), in resources and in
  properties, nested, with `${Name}` and `&{Name}`; `Fn::FindInMap`, its
  `DefaultValue` included; `Fn::Sub`, `Fn::Join`, `Fn::Split`, `Fn::Select`
  and `Fn::Length` when everything in them is known (literals, `Mappings`
  and parameters with a default or a `--params` value); and list parameters
  (`CommaDelimitedList`, `List<...>`) given as text (`"a, b"`), in the
  template or in `--params`. A loop over something known only at the deploy,
  such as a parameter with no value, isn't priced, and a note names it.
  `Conditions` aren't evaluated: a resource with one is priced. A map looked
  up by `AWS::Region` stays unresolved, because a template doesn't say its
  region. `iam` reads the same loops, but never narrows a policy to a name
  that comes from a parameter's default, and a loop it can't resolve still
  adds the permissions of what it repeats. See
  `examples/cloudformation/loops/`.
- A CDK-synthesized template: run `cdk synth`, then point this tool at the
  result (`cdk.out/<StackName>.template.json`). No CDK-specific parsing
  exists or is needed: CDK emits standard CloudFormation, read through the
  exact same converter as a hand-written template; CDK's extra `Metadata`/
  `Transform`/`Outputs` keys and the synthetic `AWS::CDK::Metadata` resource
  it always injects are all handled already. See `examples/cloudformation/cdk/`. One
  limitation carries over unchanged from plain CloudFormation: a property
  set via `Fn::GetAtt` (common in CDK's L2 constructs for cross-resource
  references, e.g. a security group ID from another construct) isn't
  resolved and reads as empty, the same as any other unresolved
  CloudFormation intrinsic (the ones that are resolved are listed above).
- A Pulumi stack export (`pulumi stack export`).
- A Terraform Cloud/Enterprise workspace's remote state, fetched live over
  the TFC/TFE API instead of a local file: `tfc://<org>/<workspace>` for
  app.terraform.io, or `tfe://<hostname>/<org>/<workspace>` for a
  self-hosted Terraform Enterprise install. Pass either in place of a file
  path to `tree`/`analyze`/`diff`/`ci`/`history save`/`policy check`. Auth is
  a Terraform Cloud/Enterprise API token in the `TFE_TOKEN` environment
  variable, the same variable `terraform login` and the official `go-tfe`
  client already use, so a shell or CI job already configured for the
  `terraform` CLI needs no new secret. The workspace's current state version
  is fetched and priced exactly like a local `.tfstate` file: no new
  parsing, just a new byte source. See `cli/pkg/parser/tfc.go`.
- A Terragrunt root directory: every runnable unit (a `terragrunt.hcl` with
  its own `terraform { source = ... }` block, or one with `.tf`/`.tofu` files
  next to it, which Terragrunt plans from that folder) is discovered and the output
  is grouped by stack automatically (tree/diff/what-if/CSV all render one
  heading per unit); see `examples/terragrunt/terragrunt-demo/`. When the `terragrunt`
  binary is in PATH, a real `terragrunt run-all plan` is evaluated (without
  AWS credentials, once more credential-free, with the `data` lookups
  [answered locally](#aws-credentials-and-the-plan) where the stand-in prices
  the same). A parent `terragrunt.hcl` that isn't a unit and has no
  `generate` block is left out of that plan (Terragrunt would run it as a
  unit and fail with "Did not find any Terraform files"); one with a
  `generate` block plans as usual. Otherwise it falls back to a static, credential-free scan of each unit's `inputs` merged over its
  module's `variable` defaults (a unit with a `terraform.source` and
  `.tf`/`.tofu` files of its own is read as Terragrunt runs it: the module
  with the unit's folder copied over it, a unit file replacing the
  module's file of the same name and a local `./` module call reaching
  both folders) — the same fallback the plain-Terraform
  loader uses, with one extra limit: a unit whose module `source` is remote
  (`git::`, a registry shorthand, an `s3::`/http URL) is skipped in static
  mode, since resolving it means letting `terragrunt` fetch it. A
  `run-all plan` that fails for any reason other than missing AWS
  credentials is surfaced, not silently downgraded to the static preview.
  Terragrunt picks its own Terraform/OpenTofu binary (see
  [OpenTofu](#opentofu)).
- An Atmos (Cloud Posse) stack directory: a root containing
  `atmos.yaml`/`atmos.yml`, with per-stack YAML under `stacks/` declaring
  `components.terraform.<name>.vars` for one or more real Terraform
  component modules under `components/terraform/<name>/`. Available on
  every plan. When the `atmos` binary
  is in PATH, every stack/component pair's real `atmos terraform plan` is
  evaluated (Atmos's own config resolution correctly handles `import:`
  catalog/mixin inheritance; a pair that can't authenticate to AWS is
  planned once more credential-free, like Terragrunt) and grouped into stack sections exactly like
  Terragrunt; without the binary, falls back to a static, credential-free
  scan of each stack YAML file's own directly-declared vars (`import:` is
  not followed in this mode) merged over each component module's variable
  defaults. The plan runs with the binary Atmos is configured with
  (`components.terraform.command`, e.g. `tofu`; see
  [OpenTofu](#opentofu)). See `examples/atmos/basic/` for a minimal dev/staging/prod
  fixture, or `examples/atmos/advanced/` for a larger, more realistic
  one: 7 components spanning 12 distinct billable AWS resource types
  across 4 stacks (dev, staging, and two prod regions), with a real
  multi-level `import:` hierarchy (a per-tier sizing catalog shared across
  stacks, plus per-region mixins).
- A rendered Kubernetes manifest: run `helm template ...` or `kustomize
  build ...` yourself, save the output to a file (or pipe it in), and point
  this tool at that, the same trust boundary CDK input already
  establishes above ("render it yourself, point this tool at the static
  result"): no `helm`/`kustomize` binary invocation happens inside this
  tool at all. AWS-only, not a multi-cloud move: every `Deployment`/
  `StatefulSet` document's real declared `resources.requests` (summed
  across every container, init containers excluded) is priced against real
  AWS Fargate per-vCPU/per-GB rates, same real-size pricing Terraform's own
  `aws_ecs_task_definition`/`aws_ecs_service` get too (see below) — a
  manifest never needs the fixed 0.25vCPU/0.5GB assumed baseline (that is
  for `eks_fargate_profile` and an ECS service whose size can't be known),
  since the real requested size is right there in
  the manifest. A declared request is rounded up to the nearest size AWS
  Fargate actually bills (its own published vCPU/memory combination table,
  never scaled linearly against an arbitrary value AWS would never accept).
  Every other kind (`Service`, `ConfigMap`, `Ingress`, `DaemonSet`, `Job`,
  `CronJob`, ...) is parsed and skipped, not shown at $0: a `Service`/
  `ConfigMap` genuinely has no separate compute cost of its own (same as a
  VPC or security group), while `DaemonSet`'s real pod count depends on
  live cluster node count (unknowable from a static manifest) and `Job`/
  `CronJob` have no steady "replicas" concept at all: real, disclosed
  gaps, not silently dropped resources. Pods scheduled onto EKS managed
  node group EC2 capacity instead of Fargate aren't priced either: bin-
  packing pods onto nodes is a real scheduling decision (affinity, taints)
  this tool has no way to reproduce without guessing, so it's out of scope
  entirely rather than a guessed approximation. Grouped by namespace
  (`metadata.namespace`, falling back to `default`) the same way
  Terragrunt/Atmos group by unit/stack. Available on every plan,
  same as Terraform/Terragrunt.

## OpenTofu

OpenTofu works everywhere Terraform does: `tree`, `analyze`, `diff`, `ci`,
`policy check`, `history save`, `guard`, `org`, `iam`, the MCP server, the
VS Code extension and the GitHub Action. A plan from `tofu show -json` has
the same format as one from `terraform show -json` (plan format 1.2), and
the same configuration priced through either one gives the same total,
resource for resource.

**Which binary plans a `.tf`/`.tofu` directory**, in this order:

1. `CLOUDCOSTTREE_TF_BINARY`, when set: `terraform`, `tofu`, or a path to
   either (a pinned version, say `/opt/tofu-1.13/tofu`). A value that names
   no executable is an error; it never falls back to the other binary.
2. With both `terraform` and `tofu` installed: `tofu` when the directory
   is an OpenTofu configuration, i.e. it or a local module it calls
   (`source = "./..."` or `"../..."`, followed all the way down) has
   `.tofu` files, or its `.terraform.lock.hcl` pins providers from
   `registry.opentofu.org`. Only committed files count: a `.terraform/`
   folder left over from one local `tofu init` does not. Otherwise
   `terraform`, exactly as before.
3. Whichever of the two is installed. A machine with only `tofu` needs no
   setting at all.

```sh
cloudcosttree analyze ./infra                          # only tofu installed: planned with tofu
CLOUDCOSTTREE_TF_BINARY=tofu cloudcosttree analyze ./infra
CLOUDCOSTTREE_TF_BINARY=/opt/tofu-1.13/tofu cloudcosttree ci check ./infra
```

The same binary runs `init`, `plan` and `show -json`: a saved plan is only
readable by the tool that wrote it. Switching a directory from one binary
to the other works: its `.terraform` folder is re-initialized
automatically when the providers don't match.

**`.tofu` files.** OpenTofu also reads `*.tofu` files, and when `x.tofu`
and `x.tf` sit in the same directory it reads only `x.tofu`. CloudCostTree
follows the same rule everywhere it reads configuration itself (the IAM
policy scan, the static Terragrunt scan, `--write-changes`), accepts a
`.tofu` file or a directory of them as input, and shows cost CodeLenses on
`.tofu` files in VS Code. Terraform ignores `.tofu` files, so a
configuration that has them (in the root or in a local module) needs
`tofu`: with only `terraform` installed it stops with a clear message
(set `CLOUDCOSTTREE_TF_BINARY=terraform` to plan it with Terraform
anyway).

**`guard`.** Wrap `tofu apply` instead of `terraform apply`:
`cloudcosttree guard --block -- tofu apply`. The wrapped command decides:
OpenTofu runs both the plan that is checked and the apply of that exact
plan. `CLOUDCOSTTREE_TF_BINARY` can still point at a specific `tofu`
binary; one naming `terraform` is ignored with a notice. `-- terraform
apply` on a configuration with `.tofu` files is refused (Terraform would
check and apply it without them), unless `CLOUDCOSTTREE_TF_BINARY=terraform`
is set.

**Terragrunt.** Terragrunt chooses its own binary (`TG_TF_PATH`, or
`terraform_binary` in `terragrunt.hcl`); Terragrunt 1.x prefers `tofu`
when both are installed. `CLOUDCOSTTREE_TF_BINARY` is passed on to it as
`TG_TF_PATH` (`TERRAGRUNT_TFPATH` for Terragrunt before v0.73, the name
newer releases deprecate), unless you already set either of those yourself,
which wins.

**Atmos.** The plan runs with the binary Atmos is configured with:
`components.terraform.command` (in `atmos.yaml`, its imports and `atmos.d/`,
or a stack), or `ATMOS_COMPONENTS_TERRAFORM_COMMAND`. CloudCostTree reads
each component's resolved command from `atmos describe stacks` and reads
the plan back with that same binary. Where none of those is set (Atmos's
own default, `terraform`), CloudCostTree picks the binary per component
with the rules above, taking the hints (`.tofu` files, an OpenTofu lock
file) from that component's folder: a machine with only `tofu` plans live
too, a component written in `.tofu` is never planned with Terraform, and
the other components keep Terraform. If a component a stack uses needs
OpenTofu and only Terraform is installed, the whole run uses the static
scan instead (with a warning), so every stack is counted the same way.

**GitHub Action.** Set `tofu-version` to install OpenTofu (checksum-verified
from its GitHub release) and plan with it (only inside the action: your
job's later steps keep their own setting); or set it up yourself with
`opentofu/setup-opentofu` before the action, which then skips installing
Terraform:

```yaml
- uses: rulssss/cloudcosttree@v1
  with:
    infra-path: infra
    tofu-version: "1.13.11"
```

**Docker (MCP image).** The image ships Terraform. For OpenTofu, build
`FROM` it, add the `tofu` binary, and set `CLOUDCOSTTREE_TF_BINARY=tofu`.

## Supported AWS resources

Priced natively (own `resource_hourly`/dimension entry, not a heuristic
fallback): EC2 instances (with root EBS volume, and the OS rate read from
the AMI: see [below](#ec2-operating-system-from-the-ami)), RDS
instances and RDS Cluster/Aurora (Multi-AZ, provisioned IOPS, backup
retention, the non-Aurora Multi-AZ DB cluster variant (`aws_rds_cluster`
with `db_cluster_instance_class` — MySQL/PostgreSQL, 1 writer + 2 readable
standbys, priced at ~3× the Single-AZ instance rate plus 3× storage/IOPS,
was a silent $0 before), separate Aurora writer/reader instances
priced against real Aurora — not plain-RDS — instance rates, with the
`I/O-Optimized` storage-configuration premium applied when the cluster
declares it, and Aurora
Serverless v2's `db.serverless` instance class priced against its real min
ACU, cross-referenced from the owning `aws_rds_cluster`'s
`serverlessv2_scaling_configuration` for Terraform input, falling back to an
assumed 0.5 ACU floor for CloudFormation/Pulumi input; Aurora Serverless
v1's own `engine_mode = "serverless"` + `scaling_configuration.min_capacity`
(read directly off the same `aws_rds_cluster` resource, since unlike v2's
it isn't split across a separate child instance) is priced the same way,
against its own real, separate SKU at half v2's per-ACU rate, falling back
to v1's real 1 ACU floor when `min_capacity` is unset), standalone
EBS volumes (gp2/gp3/io1/io2, provisioned IOPS and throughput, snapshots),
S3 buckets, EFS file systems, DynamoDB tables (provisioned RCU/WCU with
table-class multiplier, or on-demand; Global Tables' replicated write
capacity, a real, separate AWS charge billed per additional replica
region, on top of the table's own base WCU), NAT Gateway (fixed rate + data
processed), Transit Gateway (fixed per-attachment rate + data processed,
declarable via this tool's own schema the same way NAT Gateway's is),
Elastic IPs, ELB/ALB/NLB/GWLB, EKS clusters, AWS Verified
Access (priced per endpoint-hour, HTTP/HTTPS vs. non-HTTP `cidr` endpoints
at their real, different AWS rates), VPC Lattice (priced per associated
service-hour, the service network itself carries no separate AWS charge),
ElastiCache
(single-node and Redis/Memcached/Valkey replication groups, priced by
each node's real declared `node_type` × real node count — including
cluster-mode-enabled sharding's real `num_node_groups` ×
`(1 + replicas_per_node_group)` total, not just the cluster-mode-disabled
`num_cache_clusters` count — engine-aware since the same node type has a
genuinely different rate per engine; not a flat cache.t3.micro/Redis-only
representative rate) and ElastiCache
Serverless
(real per-engine ECPU-hour + GB-hour storage rates, Redis, Memcached, and
Valkey are each genuinely priced differently; AWS's own real metering
floors apply when `cache_usage_limits` isn't set: no ECPU minimum at all,
but a real 1GB/0.1GB storage minimum for non-Valkey/Valkey engines
respectively), VPN Gateway/Connection, Transit
Gateway VPC attachments, VPC Endpoints (priced by real declared
`vpc_endpoint_type`: Gateway endpoints, e.g. to S3/DynamoDB, correctly
price at a real $0, since AWS publishes no billing SKU for them at all;
Interface, Gateway Load Balancer, and Resource endpoints each get their own
real per-hour rate, multiplied by real declared `subnet_ids` count for
Interface/Gateway Load Balancer, one ENI billed per AZ; ServiceNetwork has
no confirmed real rate yet and is left unpriced), Redshift (priced by each
cluster's real declared `node_type` × `number_of_nodes`, defaulting to 1
node the same way Terraform's own schema does; not a flat ra3.large-only
representative rate), Kinesis (Streams
and Firehose), ECS/Fargate services and task definitions (Terraform: priced
by each Fargate task definition's own real declared `cpu`/`memory`, plus a
real per-GB-hour surcharge for any declared `ephemeral_storage.size_in_gib`
above the always-free 20GB baseline, multiplied by the service's real
`desired_count`, when `requires_compatibilities` is unambiguously
`["FARGATE"]`, with a genuinely separate real rate pair for an ARM64 or a
Windows `runtime_platform` (plus Windows Fargate's own per-vCPU OS-license
fee), not a multiplier; an explicit `launch_type = "EC2"`/`"EXTERNAL"`
service is a real **$0** instead (ECS on an EC2/external capacity pool has
no per-task charge at all — that cost is entirely in the EC2 instances,
priced separately as an ASG/`aws_instance` fleet). The service finds its
task definition through the reference itself (`aws_ecs_task_definition.api.arn`,
also inside modules and with a literal `count` index), and follows it across
module boundaries: a task definition passed into the service's module as an
input variable, or coming out of another module as an output
(`module.td.arn`), nested at any depth. So a fresh plan where the ARN is still
"known after apply" gets the real size; CloudFormation
(`Ref`) and Pulumi do the same. A `for_each` service with
`task_definition = each.value` (or `each.value.arn`) gets each instance's own
size when cloudcosttree plans the directory itself (a Terraform/OpenTofu
directory, a Terragrunt unit, read from the `.terragrunt-cache` folder
that run planned in, or an Atmos component) and the `for_each` says
which entry runs which task definition (in the root module or in any
module, remote ones included, read from where `terraform init` installed
them): a map literal
(`{ api = aws_ecs_task_definition.api.arn, ... }`), the task definition
resource itself (`for_each = aws_ecs_task_definition.app`), a `for` that
keeps the key (`{ for k, td in aws_ecs_task_definition.app : k => td.arn }`)
or renames it with fixed text (`"svc-${k}" => td.arn`) or with string
functions of the key (`lower`, `upper`, `format`, `trimprefix`,
`trimsuffix`, `trimspace`, `replace` without a regular expression; applied
to the task definitions' planned keys), a `merge()` of
those (the later argument wins a key, as in Terraform; the task definition
resource itself only as the first argument), a condition on the module's
variables (`var.env == "prod" ? { ... } : { ... }`, decided with the
plan's own variable values in the root module; in a child module with what
the module call passes, a literal or a template over known variables,
else the variable's literal default), or a local in the same module
holding one of those. A plan JSON passed as a file reads the `.tf` next to it, or in the
current folder (run it from the configuration's folder when the plan JSON
is elsewhere, or comes on standard input), only where that `.tf` agrees
with the plan: the same references and instance keys, and not changed
after the plan was written. A local (a plan JSON doesn't carry locals) is
read there only when the `for_each` is that local alone and it references
nothing but variables and task definitions the plan's module declares.
Without one, an instance whose value is still unknown takes the size of
the task definitions being created when they all share one. Either way, the task
definitions the `for_each` names aren't priced a second time on their own
line. A task definition created elsewhere and read
with `data "aws_ecs_task_definition"` gets its real size too when the plan
runs with AWS credentials and the AWS provider exposes `cpu`/`memory` on that
data source (recent versions do). When the size still can't be known (a
root variable or hard-coded ARN, an expression that can pick more than one task
definition (also in the module argument that passes it in, or a module
`for_each`/`count` giving each instance its own) or instances of different
sizes, no credentials, a task definition that allows both EC2 and FARGATE run
by a service that doesn't declare Fargate itself with
`launch_type = "FARGATE"` or a `capacity_provider_strategy` of only
`FARGATE`/`FARGATE_SPOT`),
the service is priced at the smallest Fargate task, 0.25 vCPU / 0.5 GB, and the
report says so next to it; set the real size with `--ecs-vcpu`/`--ecs-memory`
in What-If. A task definition declared only for EC2 (`requires_compatibilities
= ["EC2"]`) has no Fargate charge, and neither does a service that runs one:
its cost is the EC2 instances'. A service whose `capacity_provider_strategy`
names `FARGATE_SPOT` is priced at the on-demand Fargate rate, with a note
next to it: AWS's price list publishes no Fargate Spot rate, and Spot tasks
are billed at a discount that varies, so they cost less than shown), RDS Proxy (`$0.015` per
vCPU-hour of its target DB instances' summed vCPU, AWS's real 2-vCPU
per-proxy minimum applied), Lambda
(invocations + GB-seconds), CloudFront, CloudWatch (Logs ingestion, custom
metrics/alarms), API Gateway, GuardDuty, Security Hub, Config, CloudTrail,
SQS, SNS, Route 53 (hosted zone, health check, flat AWS-endpoint base rate
plus a real, separately-billed surcharge for each optional feature actually
declared: HTTPS, string matching, a fast 10s `request_interval`, and
`measure_latency`, each stacking independently at their own real rate;
resolver endpoint), Route 53 Application Recovery Controller (real flat
per-cluster hourly rate, `aws_route53recoverycontrolconfig_cluster` has no
capacity attribute of its own, matching AWS's own per-cluster-only billing),
AWS Firewall Manager (`aws_fms_policy`, real flat per-policy-per-Region
monthly rate, identical across every protection type per AWS's own
pricing, so no `security_service_policy_data.type` matching is needed; the
one documented exception, a $0 rate for accounts already subscribed to
Shield Advanced, can't be resolved from the resource alone and is priced at
the same real rate as every other policy type rather than guessed at $0),
KMS,
Secrets Manager, MSK (Kafka: priced by each broker's real declared
`instance_type` × `number_of_broker_nodes`, plus real per-broker EBS
storage and, when declared, the real per-MiBps-per-broker provisioned
storage-throughput surcharge; not a flat representative-instance rate;
Express brokers have no EBS volume and add the data written and stored
from a `--usage` file instead, with the data-written rate of their own
broker family: m7g at the region's rate, m8g at $0.01/GB everywhere),
OpenSearch/Elasticsearch
(priced by each domain's real declared data-node `instance_type` ×
`instance_count`, plus its own real per-data-node EBS storage when
`ebs_options` declares one; dedicated master nodes and UltraWarm nodes are
each priced as their own real declared `instance_type` × count, not folded
into the data-node total), Amazon DocumentDB (real per-instance-class rate, not a flat
representative-instance figure; the cluster resource itself carries a real
backup-storage surcharge when `backup_retention_period` is declared, its own
separate rate from RDS's) and Neptune (cluster instances only, the cluster
resource itself has no separate AWS charge), Network Firewall (billed per
real declared `subnet_mapping` endpoint, not a flat single unit), Route53
Resolver Endpoint (billed per real declared `ip_address` block, not a flat
single unit), WAFv2 Web ACL, FSx for Windows File
Server (SSD, Single-AZ baseline rate × real declared `storage_capacity`,
same "real value when available, documented assumed-capacity floor
otherwise" treatment as FSx for Lustre/OpenZFS/NetApp ONTAP above), AWS Lightsail (priced per bundle, General Purpose Linux bundles
only), Amazon Lightsail Database (real per-bundle-tier monthly price:
micro/small/medium/large, High Availability priced separately at its own
real rate; only these 4 confirmed active tiers, AWS's own published
bundle list), Amazon WorkSpaces (`aws_workspaces_workspace`'s
`compute_type_name` × `running_mode`, benchmarked against a Windows,
AWS-Included-license configuration, the real OS/license actually billed
comes from an opaque `bundle_id` this tool can't resolve without a live
API call, same class of gap as an AMI lookup; AlwaysOn is a real flat
monthly rate, AutoStop prices only the always-billed base fee, not the
additional real per-hour usage charge, a documented floor like Kinesis
Data Analytics/Lambda/SQS/SNS below; the legacy `GRAPHICS` compute type has
no real bundle left in AWS's own price list and stays unpriced;
`aws_workspaces_pool` isn't priced at all: it has no compute-tier
attribute whatsoever, only an opaque `bundle_id`), AWS CodeBuild reserved
capacity fleets (`aws_codebuild_fleet`'s real per-minute rate (always
billed, whether idle or building, since a reserved fleet's machines never
stop), converted to hourly and multiplied by the real declared
`base_capacity`; a genuine 3-way branch: `BUILD_GENERAL1_*` sizes resolve
against `environment_type` for the real OS/architecture family,
`CUSTOM_INSTANCE_TYPE` prices the real declared EC2 `instance_type`
directly, and `ATTRIBUTE_BASED_COMPUTE` replicates AWS's own real
behavior: picking the cheapest of a fixed real menu of shapes whose vCPU
and memory both meet the declared minimums, not just the closest by
vCPU alone), DynamoDB Accelerator
(DAX, priced per node type), AWS Managed
Microsoft AD, Amazon MQ (priced per broker instance type), AWS Backup
(vault storage, Warm or Cold, from a `--usage` file's `monthly_gb` and
`backup_resource_type`: aurora_dsql, dynamodb, efs, eks, s3, sap_hana,
timestream, vmware through the Backup gateway, or the backup appliance for
on-premises and self-managed workloads: vmware_vm, mssql_database,
oracledb_database, nas_filesystem, server_filesystem; the appliance's
own fees add on top from `backup_appliance_nodes` (per node per month;
AWS bills it per appliance, so when several vaults share one appliance
declare it on one vault only, or it is counted once per vault),
`monthly_snapshots` (per local snapshot),
`monthly_log_backup_recovery_point_hours` (MSSQL/Oracle log backups) and
`monthly_copy_to_appliance_gb` (GB copied from a vault back to the
appliance; copying to a vault is free); a declared count with no rate in
the region leaves the vault unpriced, never partly priced; an entry that
declares only zeros, such as `monthly_gb: 0`, is a vault that stores
nothing and costs $0, plus any `backup_appliance_nodes` declared with it),
CloudHSM, Amazon SageMaker (classic notebook instances;
real-time inference endpoints are priced too, see below), Amazon SageMaker
Studio/RStudio apps (`aws_sagemaker_app`'s real per-instance-type rate for
KernelGateway/CodeEditor/JupyterLab/RStudioServerPro/RSessionGateway,
each a genuinely separate real rate from every other SageMaker compute
type, not the generic notebook/endpoint rate; TensorBoard always runs on
one fixed real instance size regardless of any declared instance_type;
Canvas is priced at a flat real per-session-hour rate, not by instance
type at all; JupyterServer and DetailedProfiler aren't priced: real bulk
data confirms neither has a billable instance rate, JupyterServer only
ever running on an unbilled placeholder value per AWS's own docs), AWS
Elemental MediaConvert reserved queues (`aws_media_convert_queue`'s real
flat monthly rate per Reserved Transcode Slot, times the real declared
`reserved_slots`: the default `ON_DEMAND` pricing plan isn't priced, its
real rate is a large per-minute matrix keyed by codec/resolution/quality/
framerate this tool has no way to pick a single value from statically),
AWS Elemental MediaLive channels (`aws_medialive_channel`'s real input
ingestion rate, keyed by `channel_class` × `input_specification`'s real
codec/resolution/maximum_bitrate, plus one real rate per configured video
output, each output resolved by joining its `video_description_name`
back to the matching `video_descriptions` entry and reading its real
codec_settings, since MediaLive bills inputs and outputs as separate,
independently-metered components, not a single blended channel rate;
H264/H265 are the only two codecs modeled, the only two Terraform's real
schema exposes at all, MPEG-2/AV1 aren't reachable through it; a redundant
`STANDARD` channel_class's cost is already fully baked into its real rate,
not doubled by this tool), AWS
Transfer Family, AWS Direct Connect (dedicated connections, priced per
bandwidth), Amazon ECR (repository storage), Amazon Managed Workflows for
Apache Airflow (MWAA, priced as the environment-class fee — which AWS says
already covers 1 worker + 2 schedulers + 2 web servers — plus a per-hour
charge only for each worker/scheduler/web server declared *above* those
included baselines, not the sum of all four component rates
unconditionally), AWS Certificate
Manager Private CA (General-Purpose mode), AWS Certificate Manager public
certificate export (`aws_acm_certificate`'s `options.export = "ENABLED"`:
a separate per-domain charge AWS introduced in 2026 for exporting a public
certificate's private key, read from the real bulk price list; AWS set it
to $0.00 in every region effective 2026-12-01, so it currently prices at
$0 and follows AWS's rate if that changes; billed once at issuance and
again at each renewal per AWS's own pricing page, amortized here into a
monthly figure over that ~13-month cycle; counted per distinct FQDN across
`domain_name` + `subject_alternative_names`, standard vs. wildcard rated
separately; correctly $0 for Private-CA-issued certificates, which bill
under ACM Private CA's own SKUs instead), FSx for Lustre/OpenZFS/NetApp
ONTAP (Persistent/Single-AZ SSD baseline rate × each file system's real
declared `storage_capacity`, falling back to a documented assumed-capacity
floor only when that attribute isn't available, e.g. CloudFormation/Pulumi
input or a real restore-from-backup file system; plus, on top of storage,
real declared provisioned throughput capacity — rated per its actual
deployment generation and Single-AZ/Multi-AZ/HA topology, e.g. ONTAP Gen-2
Single-AZ is ~2.2× Gen-1 — and user-provisioned SSD IOPS above the free
3-IOPS-per-GiB baseline, each a genuinely separate FSx billing dimension.
Lustre is the exception to "throughput is an add-on surcharge": its real
declared `storage_type`/`per_unit_storage_throughput` (`drive_cache_type`
for an HDD file system's optional 20%-of-storage SSD read cache) select a
genuinely different per-GB storage rate outright — SSD 50/100/200 MB/s/TiB
(PERSISTENT_1) and 125/250/500/1000 (PERSISTENT_2), HDD 12/40
(PERSISTENT_1 only, with or without the read cache) — confirmed against
the real bulk offer file's distinct per-tier SKUs, up to 4.3× apart;
previously every Lustre file system was priced at the cheapest 50 MB/s/TiB
SSD tier regardless of its real declared throughput. A Scratch file system
(`deployment_type` SCRATCH_1/SCRATCH_2, and AWS's SCRATCH_1 default when it
is unset) bills its own Scratch storage rate, often different from that
Persistent tier (sa-east-1 $0.223 vs $0.248/GB-month); where the region
publishes no Scratch rate (or no tier for a Persistent one) the file system
is shown unpriced, never free),
Kinesis Data Analytics v2 (priced at the single-KPU
minimum every application runs at least, same "documented floor" posture as
Lambda/SQS/SNS below), AWS App Runner (priced at an assumed 1 vCPU/2GB
baseline configuration, same reasoning as ECS/Fargate below), Amazon
ECR Public (repository storage), AWS Systems Manager Parameter Store
(Advanced tier), Amazon Timestream for
InfluxDB (priced per DB instance type), Amazon Kendra (index base
capacity fee, Developer or Enterprise edition), Amazon EMR (master instance group + core instance group + task instance
groups (`aws_emr_instance_group`), each node priced
at its EC2 rate plus EMR's own per-instance-hour markup fee; a multi-master
HA config's master group is priced at its real declared instance count
(1 by default, 3 for HA); the instance-fleet configuration API isn't
modeled),
Amazon MemoryDB for Redis/Valkey (priced per node type and engine, since
engine changes the price for the same node type), AWS Managed Blockchain
(peer node instance type, Terraform-only, since this tool's Cloud
Formation/Pulumi support couldn't confidently map a dedicated node
resource for it), Amazon GameLift (fleet EC2 instance type, billed under
GameLift's own service code rather than a markup on EC2 the way EMR's is),
Amazon Neptune Serverless (priced against its real min NCU, cross-referenced
from the owning `aws_neptune_cluster`'s `serverlessv2_scaling_configuration`
for Terraform input, same mechanism and fallback-to-an-assumed-1-NCU-floor
posture as Aurora Serverless v2 above), Amazon MSK Connect (a flat per-MCU-hour rate
times the connector's declared mcu_count x worker_count, only when
configured with fixed/provisioned capacity, not the autoscaling capacity
mode), Amazon DocumentDB Elastic Clusters (a flat per-vCPU-hour rate times
shard_capacity x shard_count; storage/backup aren't modeled), and Amazon
OpenSearch Serverless (an assumed 4 OCU floor: 2 indexing + 2 search,
AWS's own documented minimum for a standard collection, since a
collection has no capacity attribute of its own to read), AWS Database
Migration Service (replication instance type, real Multi-AZ rate — a
genuinely separate SKU, not a multiplier — when the resource's own
`multi_az` is set), EC2 Capacity Reservations (priced at
the same rate as a normal running On-Demand instance of that type — its
real declared `instance_platform`/`tenancy` apply the same OS and
dedicated-tenancy rate a plain EC2 instance of that type would get, times
instance_count), AWS CodePipeline (a flat $1/month fee per
active pipeline), and Amazon OpenSearch Ingestion (a
pipeline's min_units, another real declared attribute needing no assumed
floor, times the same per-OCU rate as OpenSearch Serverless above,
confirmed identical across both services), and Amazon AppStream 2.0 (fleet
instance type x compute_capacity.desired_instances), and AWS Storage
Gateway's FSx File Gateway type (`gateway_type = "FILE_FSX_SMB"`), and
Amazon Kinesis Data Streams (real per-shard-hour rate x real declared
`shard_count` for PROVISIONED-mode streams, or a separate real flat
per-stream-hour rate for ON_DEMAND mode, a genuinely different billing
model, not the same rate applied differently; a real declared
`retention_period` above 24h adds the real extended-retention addon for
the 24h-7day band) and Kinesis Stream Consumer/Enhanced Fan-Out
(`aws_kinesis_stream_consumer`, its real shard count resolved from its
`stream_arn` reference to the owning stream), Amazon CloudSearch (real
per-search-instance-type rate), Amazon WorkMail (a flat per-user monthly
fee), Amazon QuickSight users (`aws_quicksight_user`'s real declared
`user_role`: Reader, Reader Pro, and Author Pro each have their own real
flat per-user monthly rate; Author, Admin, Admin Pro, Restricted Author,
and Restricted Reader have no flat rate published by AWS at all and are
left unpriced rather than guessed), AWS Shield Advanced (a flat
account-level monthly subscription fee),
Amazon Athena Capacity Reservations (real per-DPU-hour rate x real
declared `target_dpus`), Amazon FinSpace Managed kdb Kx Clusters (real
per-node-type rate x real declared `node_count`), Amazon Lightsail
Container Service (real per-power-tier rate x real declared `scale`),
AppStream Image Builder (a separate real rate from AppStream Fleet, even
for the identical `instance_type`), and API Gateway stage-level caching
(8 real discrete cache-size tiers, priced on top of the existing
per-request API Gateway rate; $0 when no cache is enabled, the common
case). EC2
Dedicated Hosts are also priced (per instance_family, a whole host is
billed by family, not individual instance size, or, for a host declared via
the mutually exclusive instance_type attribute instead, the same real rate
derived from that attribute's family prefix). Amazon Neptune Analytics
(a graph's provisioned_memory, in NCU, another real, already-declared
attribute needing no assumed floor, times a confirmed-flat $0.03/NCU-hr
rate). AWS MSK Serverless (a flat $0.75/hr per-cluster fee; ingress/egress/
storage/partition usage components aren't modeled). Amazon Q Business
(an index's edition, Starter or Enterprise, times its declared
capacity_configuration.units, another real attribute needing no assumed
floor). AWS Client VPN ($0.10/hr per associated subnet — the real bulk SKU
bills "per Client VPN Endpoint Association Hour", not per endpoint, so an HA
endpoint with `aws_ec2_client_vpn_network_association` resources for 2-3
AZs is priced at 2-3x an endpoint with none; an endpoint whose associations
can't be resolved in this same plan/state falls back to one endpoint-hour
rather than $0; per-connection usage isn't modeled). Standalone EBS snapshots (`aws_ebs_snapshot`'s
volume_size, a Computed attribute only known post-apply, reuses the
existing snapshot-size pricing this tool already had for RDS backups, no
new pricing wiring needed). AWS Lambda Provisioned Concurrency (the
memory and architecture of the function it refers to, times the real
provisioned_concurrent_executions count; with a function that isn't in the
configuration, Lambda's default 128 MB, and a note says so). Amazon Bedrock Provisioned
Throughput (`aws_bedrock_provisioned_model_throughput`'s model_units (a
real, already-declared attribute needing no assumed floor, same pattern as
OpenSearch Ingestion above), times a per-model-unit-hour rate). model_arn is
resolved against a hand-maintained model-ID lookup table (Terraform/Pulumi
only: no CloudFormation resource for this exists at all), since AWS's price
catalog indexes this by human-readable model name rather than the technical
model ID Terraform/Pulumi expose, and a Provisioned Throughput purchase
requires a context-window-qualified model ID (e.g.
`amazon.nova-lite-v1:0:300k`) that this tool strips back to the base model
before the lookup, since price doesn't vary by context window. Confirmed
region by region against AWS's own published list of
Provisioned-Throughput-eligible models and the real bulk offer file: Amazon's
own Nova/Titan models and Meta Llama 3.1/3.2 have a published rate, each
genuinely region-restricted (Nova/Titan mostly `us-east-1` and a handful of
others, Llama `us-west-2` only, a Llama resource still parses and resolves
its model everywhere, it just only prices in the one region AWS actually
sells it in). Anthropic Claude and Cohere models are purchasable via the
same API but have no corresponding price in AWS's Price List in any region
checked, consistent with those needing a negotiated/quote-only rate rather
than a self-service one, so this tool prices only what AWS actually
publishes. A
`model_arn` pointing at a custom/fine-tuned or imported model isn't resolved
either (`bedrock_provisioned_throughput_unresolved`, same honest-gap posture
as `autoscaling_group_unresolved`): resolving which base model it was
fine-tuned from would need a cross-reference this project deliberately
limits to its four existing cases, `aws_autoscaling_group`/
`aws_sagemaker_endpoint`/Aurora Serverless v2's cluster join/Neptune
Serverless's cluster join, below and above.

EC2 Auto Scaling groups (`aws_autoscaling_group`) are also priced: the
first of four resources this tool cross-references another declared
resource for (see `aws_sagemaker_endpoint` below for the second, Aurora
Serverless v2 above for the third, and Amazon Neptune Serverless above for
the fourth). An
ASG's own attributes never carry an instance_type: that lives entirely on
the separate `aws_launch_template`/`aws_launch_configuration` resource it
references (by real, post-apply ID for launch templates; by name for the
older launch configuration), so this parser does a single pre-pass over
every declared resource to resolve that reference before pricing, an
exception to this tool's otherwise strictly single-resource,
no-cross-referencing design (see Amazon Bedrock Provisioned Throughput
below for a case where that design is *not* bent: a `model_arn` pointing
at a custom/fine-tuned model stays unresolved rather than adding a fifth
cross-reference). When `desired_capacity` isn't set, the fleet is priced
at `min_size` — AWS's own documented default for the initial running
count (a refreshed state/plan carries the real running count instead), so
`min_size = 0` prices at $0 until a scaling policy scales it out, and a
`desired_capacity` left unknown by a plan (`null`) is treated the same as
unset rather than as a deliberate scale-to-zero. An
`instance_state` of `stopped`/`stopping` on a plain `aws_instance` drops
its compute (and its released public IPv4) to $0, keeping only its EBS
volumes.

**Start/stop schedules** in a Terraform plan or state, or a Pulumi stack, are read: a resource your own
configuration stops nights and weekends is priced for the hours it runs, and
its line says so (`main [RDS instance, 196 h/month]`). Read:
`aws_scheduler_schedule` calling RDS or EC2 directly
(`aws-sdk:rds:stopDBInstance`, `stopDBCluster`, `aws-sdk:ec2:stopInstances` and
their `start` pairs), `aws_appautoscaling_scheduled_action` taking an ECS
service to 0 and back, and `aws_autoscaling_schedule` doing it with an Auto
Scaling group. Only a weekly cron with exact times counts (`cron(0 9 ? *
MON-FRI *)`), with both a start and a stop in the same time zone; anything else
(a `rate()`, a day of the month, a disabled schedule) leaves the resource
priced as always on. A stopped resource keeps paying what AWS bills while it is
stopped: a database its storage, provisioned IOPS, backups and public IPv4; an
instance its volumes and Elastic IPs. `--hours-per-month` uses the same math.
CloudFormation templates and static scans don't say which resource a schedule
stops in a form this tool resolves: use `--hours-per-month` there.

**Spot-market capacity** is recognized (`aws_spot_instance_request`, an
`aws_instance` with `instance_market_options { market_type = "spot" }`, and
an EKS node group with `capacity_type = "SPOT"`, plus the
CloudFormation / Pulumi equivalents). The real Spot price is per-AZ and
time-varying — not in the bundled catalog — so without `--with-usage` a
Spot resource's compute line is `[Not available]` rather than billed at the
much higher on-demand rate (storage / EBS still price normally). With
`--with-usage` (Roots) a live `ec2:DescribeSpotPriceHistory` quote is folded
into the headline number; see [Usage-aware
FinOps](#usage-aware-finops---with-usage). `aws_spot_fleet_request` and
`aws_ec2_fleet` (+ CFN / Pulumi) are recognized too: a fleet whose
launch-template overrides resolve to a single instance type is treated as
that many Spot instances (the same live-quote rule above applies), while a
weighted multi-instance-type fleet has no single rate to bill and renders
`[Not available]` (`ec2_fleet_unresolved`) rather than the silent $0 an
unmapped type used to get.

An
ASG using `mixed_instances_policy`
(multiple possible instance types with weighted overrides) isn't resolved
from declared config alone: there's no way to know which override
actually gets used without asking AWS directly, so it stays unpriced
(`autoscaling_group_unresolved`) unless `--with-usage` is used (see
[below](#usage-aware-finops---with-usage)) to resolve it from the group's
real, currently-running instances. CloudFormation and Pulumi support this cross-reference too: a CFN
template resolves the join by logical ID (via the `LaunchTemplate.
LaunchTemplateId`/`LaunchConfigurationName` property's `Ref`, since a
static template has no live stack to fetch a real post-apply ID from), and
a Pulumi stack export resolves it by the referenced resource's real,
already-deployed id/name (from its own `Outputs`), same "post-apply ID"
join Terraform's `.tfstate` uses, just read from Pulumi's resource shape
instead.

EKS managed node groups (`aws_eks_node_group`) are priced too, unlike
ASGs, no cross-reference is needed here: `instance_types` and
`scaling_config` are declared directly on the node group resource itself.
Worker nodes are billed as plain EC2 instances (the EKS control plane's own
per-cluster fee is `eks_cluster`'s, fetched separately). Fargate-backed EKS
pods (`aws_eks_fargate_profile`/`AWS::EKS::FargateProfile`/
`aws:eks/fargateProfile:FargateProfile`) are priced too, at an assumed
Fargate baseline (0.25 vCPU/0.5 GB, the smallest Fargate task size, running
continuously), a profile only selects which pods get scheduled onto
Fargate by namespace/label selector; the real per-pod vCPU/memory request
lives in the Kubernetes pod spec, a data source no format this tool parses
exposes. Reuses the exact same fetched rate as ECS/Fargate below (both
services bill the same underlying Fargate compute at the same per-vCPU/
per-GB price), not App Runner's different compute-unit rate. That gap is
closed for a **rendered Kubernetes manifest** input specifically (see
[Input formats](#input-formats) above): a `k8s_workload` resource (a
`Deployment`/`StatefulSet` document, priced from its real declared
`resources.requests`) uses a separate pair of real per-vCPU/per-GB Fargate
rates, not this assumed baseline, the baseline above remains exactly as
accurate as it always was for `aws_eks_fargate_profile` itself (a
Terraform/CloudFormation/Pulumi resource never carries a pod spec), this
is purely additive for the new input format.

`aws_sagemaker_endpoint` (real-time inference) is priced too, the second of
four cross-references this tool's parsers make (see Aurora Serverless v2
and Amazon Neptune Serverless above for the third and fourth): its
`instance_type` lives on a separate
`aws_sagemaker_endpoint_configuration` resource, referenced by name via
`endpoint_config_name`, resolved by the same pre-pass-over-every-resource
pattern `aws_autoscaling_group` uses above. The first variant's
`initial_instance_count` is priced through — AWS bills every instance
behind an instance-based real-time endpoint, so a 2-instance HA endpoint
(the minimum for an SLA-backed deployment) costs twice a single-instance
one — defaulting to one instance when the count is unset. A multi-variant
endpoint configuration (`production_variants` with more than one entry, an
A/B test setup) is priced against its first declared variant only, since
this tool has no way to know real traffic split across variants.
CloudFormation and Pulumi support this cross-reference too, same join as
the ASG one above. Standalone Elastic IPs (`aws_eip`/`AWS::EC2::EIP`/
`aws:ec2/eip:Eip`) are also priced (public IPv4 addresses have billed the
same whether in use or not since Feb 2024, so an EIP resource is priced
identically regardless of association status). When an `aws_eip` is
associated to an `aws_instance` that *also* has an auto-assigned public IP
(`associate_public_ip_address`), the address is counted once, on the EIP —
the instance's own public-IPv4 line is cleared so the same real address
isn't billed twice.

The public IPv4 addresses AWS assigns by itself are priced inside the resource
that uses them, at the same $0.005/hour each: an internet-facing load balancer
(one per subnet or Availability Zone it is enabled in; when those can't be
read, the minimum: two for an ALB, one for the others), each ECS task with
`assign_public_ip`, and an RDS instance with `publicly_accessible`. Internal
load balancers, `dualstack-without-public-ipv4` ones and NLBs with their own
Elastic IPs (priced as `aws_eip`) add nothing, and neither does one whose
`internal` can't be resolved. In CloudCostTree's own YAML, declare
`public_ipv4_count`.

Any other AWS resource type (one this tool hasn't mapped a price for at
all) still shows up in the tree and counts toward the resource total,
priced $0 (indistinguishable from a resource that's genuinely free, like a
security group or a VPC, since neither has a resourceHourly entry to look
up). It never silently disappears from the report the way it used to for
CloudFormation/Pulumi templates before this existed.

Lambda, SQS, SNS, API Gateway, CloudFront(_distribution), GuardDuty,
Security Hub, Config, CloudTrail, and Kinesis Firehose are billed by AWS
purely per-request/GB/event, with no fixed capacity charge Terraform (or
any IaC format) could declare instead: this tool's per-unit rate for
every one of them is always real (freshly fetched from the AWS Price List
API), but the *volume* multiplied against it is a documented default
assumption unless you declare a real one; see
[Real usage volume](#real-usage-volume---usage-file) below. Lambda's
memory size is the one exception that's always real with no extra
step: it's a normal Terraform attribute (`memory_size`), read
automatically.

AWS DataSync (`aws_datasync_task`/`AWS::DataSync::Task`, Basic mode, the
real AWS default) is priced the same per-GB-transferred way, but
deliberately shows **`[Not available]`** rather than a guessed default
volume when no real usage figure is declared: it's a brand-new resource
type with no established "typical monthly transfer" to assume one from,
so a bare number would just be invented. Declare a real `monthly_gb` via
a [--usage file](#real-usage-volume---usage-file) or, on Roots, let
[`--with-usage`](#usage-aware-finops---with-usage) pull the real transferred-bytes
figure from CloudWatch. Enhanced mode isn't priced at all yet (its
separate per-task-execution charge has no usage input modeled).

Amazon Kinesis Video Streams (`aws_kinesis_video_stream`/
`AWS::KinesisVideo::Stream`) gets the same `[Not available]`-until-declared
treatment for its two unambiguous cost components: real per-GB
ingestion (`monthly_gb` in a `--usage` file, or `--with-usage`'s real
CloudWatch `PutMedia.IncomingBytes`) and storage, *derived* from that
ingestion rate × the stream's own declared `data_retention_in_hours`
(always real, no override needed: 0 hours, Terraform's own default,
correctly means $0 storage, matching AWS's real "doesn't persist data"
behavior). Consumption (`GetMedia` and its HLS/DASH/clip variants)
deliberately isn't priced at all: AWS bills it at 4+ different rates
depending on which specific read API an application uses, and nothing in
a declared stream says which one; approximating with any single rate
risked a confidently-wrong number.

Aurora DSQL (`aws_dsql_cluster`/`AWS::DSQL::Cluster`) gets the same
`[Not available]`-until-declared treatment for its real per-DPU compute
cost (`monthly_requests` in a `--usage` file, or `--with-usage`'s real
CloudWatch `TotalDPU`), AWS's single normalized billing unit covering
all query processing, reads, and writes. Storage is priced on top when
available, but **`--with-usage`/Roots only**, no `--usage`-file equivalent:
it's a live snapshot of the cluster's actual current size
(`ClusterStorageSize`), not a monthly volume you could sensibly declare
in advance for a not-yet-existing cluster the way expected traffic can
be.

AWS Glue jobs (`aws_glue_job`) and Amazon Redshift Serverless
(`aws_redshiftserverless_workgroup`) are both **left unpriced** (shown as
`[Not available]`), not billed against their declared capacity. Both are
purely usage-metered — Glue bills DPU-seconds only while a job run
executes, Redshift Serverless bills RPU-seconds only while a query runs,
and an idle one of either costs $0 — so `worker_type`/`number_of_workers`
and `base_capacity` are the ceiling a run can reach, not an hourly rate to
multiply out 24/7. Pricing them from declared config alone would overstate
a lightly-used job or workgroup by 10-25× or more, so it isn't done. (Glue
was previously priced from `worker_type` × `number_of_workers`, and
Redshift Serverless from `base_capacity` — both were a large, one-sided
overcharge and are now gone.)

A **cross-region RDS read replica** (`aws_db_instance` whose
`replicate_source_db` is a full ARN, with no `allocated_storage`/`engine`
of its own) is also left `[Not available]` rather than billed. Its storage
size and engine are set by a source DB in another region — definitionally
outside this configuration — so a generic instance rate plus $0 storage
would silently undercharge it (a replica always provisions a full copy of
the source's storage). Declare `allocated_storage`/`engine` on the replica,
or point CloudCostTree at the source region too, to price it. Previously
this was a silent partial charge.

Kinesis Firehose (`aws_kinesis_firehose_delivery_stream`) got a real
pricing **bug fix**, not just a `--with-usage` addition: a delivery
stream sourced from an existing Kinesis Data Stream
(`kinesis_source_configuration` declared) has no ingestion charge of its
own at all (that data is already billed via the source stream), but
this tool previously charged it the same flat assumed-volume heuristic
as every other Firehose stream. It now correctly prices at $0. A
Direct-PUT-sourced stream (the default, no source block declared) keeps
its existing heuristic and additionally gets real `--with-usage`
refinement from CloudWatch's `IncomingBytes`. MSK-sourced streams
(`msk_source_configuration`) aren't distinguished from Direct-PUT yet:
a real, separate AWS rate, left as a known gap rather than approximated.

SQS (`aws_sqs_queue`) also gets real `--with-usage` refinement, from
CloudWatch's real `NumberOfMessagesSent`, with one honestly-documented
imprecision: AWS bills SQS per API *request*, not per message, so a
`SendMessageBatch` call carrying 10 messages is 1 billable request but
shows as 10 in this metric. For applications that send/receive one
message at a time (no batching), the number is exactly correct; for
batching applications it overstates the real cost. Still a real,
measured number, not an invented one, just an imperfect proxy for the
literal billing unit in that one case.

CloudFront (`aws_cloudfront_distribution`) gets real `--with-usage`
refinement too, from CloudWatch's real `BytesDownloaded`. This one needs
extra plumbing under the hood most `--with-usage` types don't: CloudFront
is a global service, so its CloudWatch metrics only ever exist in the
`us-east-1` region's CloudWatch API (regardless of the infrastructure's
own pricing region), and every CloudFront metric needs a fixed
`Region=Global` dimension alongside `DistributionId`, both handled
automatically. The existing per-GB data-transfer-out rate this refines
covers `BytesDownloaded` only, matching the flat heuristic it replaces:
`Requests` and CloudFront's real edge-location price-class tiering
aren't modeled.

SNS (`aws_sns_topic`) gets real `--with-usage` refinement from
CloudWatch's real `NumberOfMessagesPublished`, dimensioned by the topic's
real declared `name` (Terraform's own `id` for this resource is the
topic's ARN, not a CloudWatch-compatible dimension value). This only
refines the publish side, matching what the existing flat heuristic
already assumed: SNS's real cost is usually dominated by per-protocol
delivery fanout (SMS/push/HTTP/email/SQS/Lambda), each billed at a very
different rate, which isn't measured or priced by this tool at all.

GuardDuty (`aws_guardduty_detector`) gets real `--with-usage` refinement
from CloudWatch's real `AnalyzedCount`. Unlike every other `--with-usage`
type, GuardDuty allows only one detector per account per region, so its
metrics carry no per-detector dimension at all: AWS scopes them by the
account's real `AccountId` (a computed attribute this tool reads directly
off the detector resource) plus a fixed `DataSource=CloudTrailEvents`
dimension instead. This only refines the CloudTrail-events component,
matching the existing flat heuristic's own scope: `AnalyzedBytes` (VPC
Flow Logs/DNS logs, the other Foundational Threat Detection component,
often the larger one) and every other protection plan (S3, EKS, Malware,
Runtime Monitoring, RDS, Lambda, AI) aren't priced by this tool at all
yet. CloudFormation input can't resolve `AccountId` at all (no such
property exists on `AWS::GuardDuty::Detector`, it's implicit to the
stack's deploy target, not something a static template declares), so this
refinement only activates for Terraform/Pulumi input.

DynamoDB (`aws_dynamodb_table`) on-demand tables get a real, exact price
from `--with-usage`'s live CloudWatch `ConsumedReadCapacityUnits`/
`ConsumedWriteCapacityUnits` (or `monthly_dynamo_read_request_units`/
`monthly_dynamo_write_request_units` in a `--usage` file), multiplied by
AWS's real per-Read/Write-Request-Unit rate — not an estimate, the same
metric names DynamoDB publishes under either billing mode, since
on-demand's Request Units are defined identically to provisioned RCU/WCU
consumption. Without either, an on-demand table still prices from the same
flat assumed-baseline heuristic it always has (never a bare $0). This also
fixed a real, unrelated bug found along the way: a *provisioned* table with
real declared `dynamo_rcu`/`dynamo_wcu` was getting that same flat baseline
added **on top of** its real capacity cost — a confirmed double-charge,
now gone regardless of `--with-usage`.

Amazon Managed Service for Prometheus' fully-managed collector
(`aws_prometheus_scraper`/`AWS::APS::Scraper`) is priced at its real flat
per-hour rate: a single "managed collector" charge with no capacity
attribute to size against. The workspace it scrapes into
(`aws_prometheus_workspace`) is deliberately left unpriced rather than
approximated: it has no capacity attribute either, and none of its 3 real
billing components (ingestion, storage, query processing) has a
CloudWatch metric with a per-workspace dimension (confirmed against
AWS's own CloudWatch metrics reference, not just unresearched), so the
real tiered billing can't be measured or declared for a single workspace,
only guessed, and this tool doesn't guess.

AWS M2/Mainframe Modernization (`aws_m2_environment`/
`AWS::M2::Environment`) is priced by each environment's real declared
`instance_type` × `engine_type` (Enterprise Server/Micro Focus and Blu Age
Runtime are genuinely priced ~18x apart per vCPU, not a typo), multiplied
by `high_availability_config.desired_capacity`'s real declared instance
count, defaulting to 1 the same way a real M2 environment with no HA
config does. The externally-provisioned EFS/FSx storage an environment can
attach isn't priced here; that capacity belongs to those resources' own
separate AWS charge, not M2's. Note this is a service AWS closed to new
customers on 2025-11-07; still fully priced for existing customers'
infrastructure, whose bulk rates remain live.

EKS Capabilities (`aws_eks_capability`, AWS's managed ACK/KRO/ArgoCD
add-ons) are priced by real declared `type`, each at its own real flat
per-capability-hour rate, nested under the owning `aws_eks_cluster` via
`cluster_name`. EKS Extended Support is priced as a real flat
per-cluster-hour surcharge, added only when `upgrade_policy.support_type`
is explicitly declared `"EXTENDED"` — a cluster AWS auto-enrolled into
extended support without the Terraform config reflecting it stays
under-counted, a documented limitation rather than an inferred guess from
Kubernetes version/EOL dates. Lambda SnapStart's Cached tier is priced as a
real, continuous GB-second surcharge (the same billing shape as Provisioned
Concurrency) using the function's own real `memory_size`, when
`snap_start.apply_on = "PublishedVersions"` is declared; the separate
per-cold-start Restored-GB charge needs real invocation/restore-count data
this tool has no static source for, so it's deliberately left unpriced.
DynamoDB Streams' real per-read-request-unit rate (beyond AWS's real
2.5M-request/month free tier) is priced from a declared `stream_enabled`
table plus a `--usage` file's `monthly_stream_read_request_units`.
CloudFront Origin Shield's real per-request rate is priced the same way,
from a declared `origin_shield.enabled` distribution plus
`monthly_origin_shield_requests`. S3 Replication Time Control's real,
region-pair-independent $/GB surcharge is priced from a declared
`aws_s3_bucket_replication_configuration` (nested under its source bucket)
whose `destination.replication_time.status` is `"Enabled"`, plus a
`--usage` file's `monthly_replicated_gb` — plain (non-RTC) cross-region
replication data transfer stays unpriced, since its real rate genuinely
depends on the destination bucket's region, which this tool doesn't
resolve. GuardDuty Protection Plans (`aws_guardduty_detector_feature`) and
EKS Auto Mode (`compute_config.enabled`) are both surfaced as $0
informational findings, never a dollar figure — their real usage (vCPU-
hours monitored, GB scanned, dynamically-provisioned EC2 Managed
Instances) has no static Terraform attribute or bulk-API-derivable volume
this tool can price from.


### EC2 operating system (from the AMI)

AWS bills an EC2 instance at its AMI's OS rate: on m5.large in us-east-1,
Linux $0.096/h, RHEL $0.125/h, SUSE $0.152/h, Windows $0.188/h. The OS is
read from the AMI, never from a name or a guess:

- **Terraform plan, plan JSON (Atlantis/Spacelift), `.tf` with
  credentials, `.tfstate`:** an `aws_instance` (or a launch template /
  launch configuration, and the Auto Scaling groups and EKS node groups
  that use it) whose AMI comes from a `data "aws_ami"` gets the OS from
  that data source's `usage_operation` billing code, which Terraform
  records in the plan and in the state. A `data "aws_ssm_parameter"`, or a
  `resolve:ssm:` image, pointing at one of AWS's public AMI parameters
  gets it from the parameter path (`/aws/service/ami-windows-latest/...`
  is Windows, `/aws/service/ami-amazon-linux-latest/...`, ECS/EKS Amazon
  Linux, Bottlerocket and Ubuntu server are Linux, `/aws/service/suse/sles/...`
  is SUSE).
- **EKS managed node groups:** `ami_type` (`WINDOWS_*` is Windows; `AL2*`,
  `AL2023_*`, `BOTTLEROCKET_*` or unset are Linux), unless a launch
  template supplies its own image.
- **CloudFormation:** `ImageId` as `{{resolve:ssm:/aws/service/...}}`, or a
  `Ref` to an `AWS::SSM::Parameter::Value<AWS::EC2::Image::Id>` parameter
  whose Default is such a path (what CDK's `MachineImage.latestAmazonLinux2023()`
  generates). `AmiType` for node groups.
- **Pulumi:** the stack state keeps no `getAmi` result, so only a
  `resolve:ssm:` AMI is read; other instances are assumed Linux.
- **Not read yet:** EC2 Fleet / Spot Fleet requests and AWS Batch compute
  environments stay at the Linux rate without the note (their launch
  templates' images aren't followed).

Billing codes priced: Linux/UNIX and Red Hat BYOL (Linux rate), Windows,
RHEL, SUSE. An AMI with any other license (Windows or RHEL with SQL
Server, RHEL with HA, Ubuntu Pro, Windows BYOL) is left **unpriced**, with
the license named in the report: the catalog has no rate for it, and the
base OS rate would understate it. An AMI that can't be identified (a
literal `ami-...` ID with no data source in the plan, a `Fn::FindInMap`
region map, an image only known after apply) is priced at the **Linux
rate with an "assumed" note** in the report (and `assumed_volume` /
`assumed_volume_reason` in `--export json`). Set the real OS with What-If
(`--os windows|rhel|sles|linux`, or the OS field in VS Code), which also
clears the note.

Each OS is priced from AWS's own rate for that instance type and tenancy
(Shared, or `tenancy = "dedicated"`: m7i.large in mx-central-1 is
$0.11642/h Linux and $0.20842/h Windows on Dedicated), never from the Linux
rate times a ratio: the premium isn't proportional (Windows adds about
$0.046 per vCPU-hour, SUSE a capped flat fee). A type AWS doesn't sell with
that OS in the region (Windows on Graviton, most accelerator families) is
left **unpriced** with the reason, and so is a Dedicated non-Linux
instance until the catalog carries the Dedicated rates
(`ec2_dedicated_non_linux_hourly`; `update-prices` fetches the newest).

Knock-on effects: no Graviton recommendation for a Windows instance
(Windows doesn't run on Graviton), and RHEL/SUSE get one only where the
catalog has their rate on the Graviton type. The Reserved Instance figure
is Linux-only (the catalog's reserved rates are Linux/UNIX), so a
non-Linux instance gets the unquantified Savings Plan / Reserved Instance
nudge instead of a dollar figure.

## FinOps recommendations

Every dollar figure is computed by re-pricing the actual resource against
the same price catalog used for the cost tree, never a flat guessed
percentage. Rules run against *declared* configuration by default (no
telemetry needed, no AWS account needed):

- **gp2 → gp3** (EBS and RDS/RDS Cluster storage): gp3 is cheaper per GB
  and includes 3000 IOPS and 125 MiB/s. A gp2 volume over 170 GiB reaches
  250 MiB/s, and one over 1000 GiB more than 3000 IOPS, so for those the
  switch comes with the IOPS and throughput that keep that speed, and the
  saving is what is left after paying for them. Where nothing is left (about
  170 to 250 GiB), it's offered for you to confirm, never applied on its own.
- **Provisioned IOPS (io1/io2) → gp3**: when more than 3000 IOPS are
  provisioned and gp3 can be provisioned to as many. An EBS io1 volume keeps
  its IOPS and throughput, and the saving is what is left after paying for
  them. io2 (more durable, lower latency) and RDS storage (its throughput
  isn't in the saving) are offered for you to confirm, never applied on their
  own. RDS databases under 400 GiB (Oracle: 200) are left alone, except SQL
  Server: gp3 can't be provisioned above 3000 IOPS there.
- **Older instance family** (t2→t3, m4→m5, c4→c5, r4→r5,
  m3/c3/r3→…5): same size class, cheaper (only suggested when the newer
  family costs less), across EC2/RDS/
  ElastiCache/OpenSearch (e.g. `m4.large.search` → `m5.large.search` — the
  `.search` suffix and size are preserved, only the family moves).
- **x86 → Graviton (ARM64)** (t3→t4g, m5→m6g, c5→c6g, r5→r6g, EC2/RDS):
  cheaper at the same size, but unlike every other repricing rule above
  this changes CPU architecture, so the message always asks you to confirm
  ARM64 compatibility (AMI/container base image, compiled dependencies)
  first; it's never framed as a free win. Quantified with a real $/mo
  figure on every plan when the catalog has a matching rate for that
  specific size (Graviton coverage in the published catalog is narrower
  than x86's: a size with no matching rate is silently skipped, same as any
  other repricing rule). Never for a Windows instance (Windows doesn't run
  on Graviton); RHEL/SUSE only where the catalog has their Graviton rate.
  Also
  applied to ElastiCache node types (`cache.m5`/`r5`/`c5`/`t3` →
  Graviton), with a softer message — ElastiCache runs the engine binary
  itself, so a `node_type` change is a managed migration with a brief
  failover, not an architecture port. `--write-changes` can splice the new
  `node_type` into the `aws_elasticache_cluster` /
  `aws_elasticache_replication_group` block, but (like the EC2/RDS Graviton
  rec) it's held back from a plain `--optimize` run for explicit review.
  Also applied to an x86_64 `aws_lambda_function` (`architectures = ["arm64"]`)
  — cheaper at the same `memory_size`, same "confirm compiled/native
  dependencies build for arm64 first" caveat, and held back from
  `--optimize` for explicit review; quantified when the catalog has a
  real arm64 rate for the region, silent otherwise.
- **API Gateway fronting a single Lambda → Lambda Function URL**: when an
  `api_gateway` resource is confirmed to be a pure single-Lambda
  pass-through (exactly one Lambda backend wired with a real
  `aws_lambda_permission`, only `AWS_PROXY` integrations, no custom
  authorizer / non-default method auth / usage plan / custom domain / WAF
  anywhere, no request limit declared on its stage), a `aws_lambda_function_url` gives that function a direct HTTPS
  endpoint at no AWS charge — eliminating the API Gateway's entire
  per-request cost. Full monthly cost is the saving; message-only (it's
  removing one resource and adding a different one, not a repriceable
  attribute), and the message names what you'd give up (request
  transformation, throttling, a Cognito/custom authorizer).
- **RDS Multi-AZ**: flags the doubled compute cost, asking you to confirm
  HA is genuinely needed.
- **RDS backup retention above 30 days**: re-priced at the 30-day cap.
- **NAT Gateway, low traffic**: compares the fixed hourly rate against a
  `t3.micro` NAT instance when monthly data processed is under 15GB.
- **EKS Extended Support**: an `eks_cluster` that opted into extended
  support (`upgrade_policy.support_type = "EXTENDED"`) pays a flat
  per-cluster surcharge roughly 6x the standard control-plane fee; the
  saving is that surcharge, re-priced away. The message is explicit that
  removing it means a real Kubernetes upgrade, not a config toggle.
- **DynamoDB provisioned, high capacity**: suggests on-demand when combined
  RCU+WCU is high. With `--with-usage` (or a `--usage` file) the comparison
  uses this table's own real observed `ConsumedRead/WriteCapacityUnits`; on
  the declared-only path it falls back to a flat assumed-low-capacity
  baseline, and the message says so — a busy table running near its
  provisioned RCU/WCU can genuinely cost *more* on-demand, so confirm your
  real utilization before switching. Never auto-applied by `--optimize`
  for exactly this reason.
- **EC2 fleet without an Auto Scaling Group**: a `count > 1` resource with
  no ASG settings; informational (elasticity, not a quantified saving).
- **Reserved Instance / Savings Plan candidate**: steady-state (no
  autoscaling, default 24/7 hours), high-cost EC2/RDS/Aurora, **and**
  ElastiCache / Redshift / OpenSearch / MemoryDB (Reserved Cache Nodes /
  Reserved Nodes / Reserved Instances — a $3k/mo Redshift warehouse
  running 24/7 gets the nudge now too). Quantified with a real $/mo figure
  when the catalog has a matching Reserved rate; with no catalog match it
  stays an unquantified nudge. See
  [below](#real-reserved-instance-savings).
- **Non-production resource running 24/7**: an EC2/RDS/RDS Cluster
  resource tagged or named as dev/staging/test/qa/sandbox (an `Environment`-
  style tag, or a whole `-`/`_`/`.`-separated token of its name, not a raw
  substring match, so `latest-app` or `underdevelopment-svc` don't
  false-positive) with no autoscaling and still priced at the full default
  24/7 hours (one your configuration already stops isn't flagged). The
  storage isn't part of the saving: AWS bills it while the resource is
  stopped. Re-priced exactly at an assumed business-hours-only schedule
  (~173h/month, 40hr/week) via the same `HoursPerMonth` math
  `--hours-per-month` already uses, so the savings figure is real, not a
  flat percentage guess, available on **every plan**, since unlike the
  Reserved/Graviton rules above it needs no new pricing data asset, just
  logic over what's already declared. A resource that already has a reduced
  `HoursPerMonth` set (already scheduled) is never re-flagged.
- **Uncosted dynamic compute** (no dollar figure): an `eks_cluster` with
  EKS Auto Mode (`compute_config.enabled`) or a `guardduty_detector_feature`
  protection plan — both bill for runtime resources (AWS-provisioned EC2
  Managed Instances, GB scanned) that no static config declares, so the
  tree can't price them. Flagged as an explicit "this cost isn't in the
  number above" note rather than a silent omission.
- **Governance nudges** (no dollar figure): missing tags/generic resource
  names, Terraform's implicit `default_*` resources (default security
  group, VPC, route table, network ACL) left unmanaged, and an S3 bucket
  with no lifecycle/storage-class transition rule declared (checked both
  ways the AWS provider expresses one: the modern, separate
  `aws_s3_bucket_lifecycle_configuration` resource, or the older
  deprecated `lifecycle_rule` block on `aws_s3_bucket` itself, no dollar
  figure, since this tool has no way to know a bucket's real object
  count/size/access pattern), and a CloudWatch log group with no
  `retention_in_days` set (AWS keeps the events forever, so storage cost
  grows without bound — no dollar figure for the same reason, retention
  doesn't correlate with ingest volume). Shown standalone only when
  there's no real cost saving elsewhere (condensed, one line per issue),
  or always alongside cost recommendations with `--include-governance`.

Only shown when `--with-usage` (**Roots**) actually fetched real telemetry;
never a guess: **real CPU-based right-sizing**, **live Spot pricing**,
**confirmed orphaned EBS volumes/snapshots**, **confirmed empty-target-group
load balancers**, **confirmed unassociated Elastic IPs**, **real Lambda
memory right-sizing**, and **NAT Gateway consolidation** (one-NAT-per-AZ
whose combined measured egress is low enough that the fixed-fee saving
beats the added cross-AZ transfer — with an explicit availability caveat);
see [below](#usage-aware-finops---with-usage).

The section header also shows the addressable share — `~28% of the
~$117.75/month estimate is addressable by the recommendations below` — so
the potential-savings figure carries a sense of scale, not just a bare
dollar amount (also in `--export json` as `addressable_share_percent` /
`monthly_total_usd`).

Display policy: cost recommendations always come first, ranked by impact
(top 15, on every plan). If there's no real economic saving
anywhere, the cost list is dropped entirely in favor of a condensed
governance nudge, so a "nothing to save" report never goes silent or lists
a dozen near-identical low-value findings.

In a diff (`diff`, `ci diff`, `ci comment` with a baseline or a plan JSON, the GitHub
Action's PR comment, MCP `compare_cost`), the recommendations are split in
two: **in this change** (resources the change adds or modifies, by the same
rule as the change summary) comes first with its own savings figure, and the
**rest of the infrastructure** comes after: folded in the PR comment, one
summary line on the console. A reviewer sees what the PR does, not every
finding the infrastructure already had. `--export json` keeps the whole
`finops` list (each entry marked `in_change`) and adds `finops_change`.

## Real usage volume (`--usage` file)

```
cloudcosttree usage init                                    # scaffold usage.yaml
cloudcosttree ./my-infra.tf --usage usage.yaml
```

Available on **every plan**: no AWS account needed. Lambda, SQS, SNS, API
Gateway, CloudFront(_distribution), GuardDuty, Security Hub, Config,
CloudTrail, and Kinesis Firehose are billed by AWS purely per-request/GB/
event; nothing in a Terraform/CloudFormation/Pulumi declaration says how
much traffic one of them will actually get, so by default this tool prices
them against a documented, conservative assumption (1,000,000 requests/
month, etc.). A `--usage` file lets you declare the real number you
actually expect, keyed by the resource's Terraform address:

```yaml
version: "1.0"
resources:
  aws_lambda_function.api:
    monthly_invocations: 5000000
    avg_duration_ms: 250
  aws_sqs_queue.jobs:
    monthly_requests: 2000000
  aws_cloudfront_distribution.cdn:
    monthly_gb: 500
  aws_lb.web:
    avg_lcus: 25
```

ALB/NLB/GWLB are a different shape from the purely usage-based types above:
AWS bills them a flat per-hour attachment fee *plus* a real, separate
per-LCU-hour charge (Load Balancer Capacity Units — driven by connections,
bandwidth, and for ALB rule evaluations) that Terraform/CloudFormation/
Pulumi can't know ahead of time either. `avg_lcus` declares your real
average consumed LCUs; with no entry, only the flat attachment fee is
priced, exactly as before this field existed.

Amplify Hosting (`aws_amplify_app`, CloudFormation `AWS::Amplify::App`,
Pulumi `aws:amplify/app:App`) is priced from `monthly_build_minutes`,
`monthly_stored_gb`, `monthly_served_gb`, `monthly_requests` (SSR
requests) and `monthly_compute_gb_hours` (SSR compute). Build minutes are
priced at the build size the app declares (`job_config` /
`JobConfig.BuildComputeType`: Standard, or the pricier Large 16 GB and
XLarge 72 GB; unset is AWS's Standard default; a size that is set but
can't be known, such as a CloudFormation `Fn::If`, a Pulumi secret without
its plaintext, or a Terraform value computed from another resource at
apply time, leaves the app unpriced rather than billed at Standard). When
a WAFv2 web ACL association in the same infrastructure targets the app,
Amplify's fixed per-app firewall fee is added on top of AWS WAF's own web
ACL charges, to that app instance only (`aws_amplify_app.site["prod"]`),
and not when the association is switched off (`count = 0`).

Cross-resource references in a Terraform plan (a Kinesis consumer's
stream, an Auto Scaling group's launch template, an RDS Proxy's targets,
Client VPN associations, Cloud Map registrations, Aurora and read-replica
sources, EIP associations, a WAF association's app) resolve to the exact
instance they name: `aws_kinesis_stream.s["prod"]` takes that stream's
shard count, never another instance's, including keys with a dot and
resources inside module instances. A reference to a `count`/`for_each`
block as a whole (through `each.key`) is resolved only when the block has a
single instance; otherwise it is left as unresolved rather than guessed.

An entry that matches no resource, or a field that doesn't exist
(`monthly_request`), changes nothing: the run goes on and a note names them.

No file, or no entry for a given resource, changes nothing: the
documented assumed volume applies exactly as it always has, so this is
purely additive. Lambda's `memory_size` is priced for real regardless of
whether you use this file at all (Terraform already declares it); a
`--usage` entry additionally lets you correct the invocation count and
average duration, the two inputs Terraform genuinely can't know. Run
`cloudcosttree <file>` without `--usage` and CloudCostTree tells you
directly, on that same run, when a shown figure still rests on the
assumed default rather than a real number: a one-line summary note fires
first, then a per-resource banner lists exactly which resources are
still on the assumed baseline and why — e.g. `jobs [SQS] — assumed 1M
requests/month.` — for SQS(_FIFO), SNS(_FIFO), API Gateway, GuardDuty,
Kinesis Firehose, CloudFront(_distribution), Lambda, and DynamoDB
(provisioned with no declared RCU/WCU, or on-demand with no real request
units) specifically — Security Hub/Config/CloudTrail still get the
one-line summary note above but no per-resource breakdown, since
`--with-usage` can't refine those three yet either way. An EC2 instance
whose AMI's operating system couldn't be read gets the same per-resource
note ("assumed Linux rates", see [EC2 operating system](#ec2-operating-system-from-the-ami));
`--with-usage` can't measure an OS, so its fix is What-If's `--os`. The disclosure
lives next to the number itself on every surface, not just this
README: the console tree, every export format (Markdown/HTML/
PR-comment/Slack each get one note per resource; CSV and `--export
json` carry it per-row as `assumed_volume`/`assumed_volume_reason`,
plus `with_usage`/`tier` at the JSON's top level), and the VS Code
extension (a `≈` marker on the tree row, a line in the detail panel,
and its own "Assumed Usage Volume" section). The trailing nudge is
tier/flag-aware: Free is told to upgrade, Roots without `--with-usage` is
told to pass it on this run, and Roots that already passed it is told no
real usage data landed for that specific resource this run — never a
nudge to add a flag that's already on. What-If (`analyze`) and `diff`
show the same banner and notes, and mark the same nodes in `--export
json` and in their CSV export (`assumed_volume`/`assumed_volume_reason`
on each row): What-If for the resources still on an assumed value after the
simulated change (setting the real value, e.g. `--ecs-vcpu`/`--ecs-memory`,
takes a resource off the list), `diff` for the current side.

On **Roots**, `--with-usage` (below) goes one step further for Lambda,
DataSync, API Gateway, Kinesis Video Streams, Aurora DSQL, Direct-PUT
Kinesis Firehose, SQS, CloudFront, SNS, GuardDuty, and on-demand DynamoDB
tables specifically: it replaces even a
`--usage` file's declared volume with what a *real, already-deployed*
resource's CloudWatch metrics show it actually did; see the
[Usage-aware FinOps](#usage-aware-finops---with-usage) section below for
exactly which real metric each one uses.

## Custom price books

```
cloudcosttree ./my-infra.tf --price-overrides discounts.yaml
```

Available on **every plan**: no AWS account, no hosted service. If your
org has a negotiated/EDP discount with AWS, declare a flat percentage off
per resource type (`service`, the same string as a policy's
`resource_type`, e.g. `ec2`/`rds`/`ebs`), optionally scoped to one region:

```yaml
version: "1.0"
overrides:
  - service: ec2
    discount_percent: 10
  - service: rds
    region: us-east-1
    discount_percent: 15
```

A region-specific entry wins over a region-omitted (every-region) one for
the same service, regardless of file order. No file, or no entry for a
given resource's type, changes nothing: the catalog's real on-demand rate
applies exactly as it always has. An infrastructure that doesn't say its
region is priced in the catalog's default one, and takes that region's
discounts.

A key the file doesn't have (`regoin`) is an error, since ignoring it would
give the discount to every region. A note names the entries that discount
nothing: a service no resource has (`ec22`), or a region where that service
has none (`ec2 (us-esat-1)`).

The discounts apply everywhere the report shows a cost: the total, the
recommendations, the what-ifs, the budget caps and the costs your
[policies](#policies) read, in `policy check` and `guard` too, and the
savings `history save` and `org report` keep. A Reserved Instance's rate
takes the same percentage as the on-demand one. A live Spot price
(`--with-usage`) and your Savings Plans' rates don't: AWS gives those as
they are.

This is deliberately an MVP: a flat percentage per service, not a model of
how a real EDP's discount can vary by purchase type (on-demand vs.
Reserved Instance vs. Savings Plan), every discounted figure still starts
from a real, fetched AWS rate, this is just a multiplier applied on top of
it.

## Real Reserved Instance savings

`ruleReservedCapacityCandidate`'s "this looks like a Savings Plan / Reserved
Instance candidate" nudge is quantified with a real dollar figure whenever
the price catalog has a 1-year, no-upfront Reserved Instance rate for the
resource's EC2 instance type or RDS instance class (EC2: Linux/UNIX
instances only, since those are the reserved rates the catalog holds; a
Windows/RHEL/SUSE instance keeps the unquantified nudge) (refreshed by the same
`update-prices`/`generate-prices` pipeline as on-demand rates, no extra AWS
account or credentials needed to see it, since the rate ships in the
public, published catalog).

**Savings Plans** are no longer just a nudge under `--with-usage` (Roots): the
tool reads your account's active plans (`savingsplans:DescribeSavingsPlans`)
and their real discounted per-usage-type rates
(`savingsplans:DescribeSavingsPlanRates` — AWS's own numbers, not inferred),
matches them (plus held EC2/RDS Reserved Instances, Reserved Cache Nodes,
Reserved Redshift Nodes, and Reserved OpenSearch Instances) against your
steady-state EC2 / RDS / ElastiCache / Redshift / OpenSearch capacity, and
prints a **commitment coverage**
section: list price, your effective rate, and what the commitment saves, as
separate figures. See [Usage-aware FinOps](#usage-aware-finops---with-usage).

The Reserved Instance figure is on every plan. The commitment coverage
section reads your own account, so it needs `--with-usage`, part of
CloudCostTree Roots.

## Usage-aware FinOps (`--with-usage`)

```
cloudcosttree analyze ./my-infra.tf --with-usage
```

A **CloudCostTree Roots**, opt-in flag that calls your own read-only AWS
credentials (the default credential chain: env vars, a shared profile, SSO,
or an EC2/ECS/Lambda instance role, independent of any `profile` argument
on the input `.tf` file's own `provider "aws"` block, which only Terraform
itself reads; export `AWS_PROFILE=<name>` to point this flag at a named
profile) to replace static-config guesses with
real numbers (and confirm facts no static config can know at all, like an
EBS volume's real attachment status), for resources this tool can resolve a
real AWS resource ID for: a `.tfstate` file, a `.tf` configuration whose
live plan covers already-applied infrastructure, a `pulumi stack export`'s
per-resource `outputs.id`/`outputs.arn`, or a CloudFormation template paired
with `--stack-name <name>` (below). A brand-new resource being `create`d for
the first time (Terraform), or one Pulumi hasn't deployed yet (empty
`outputs`), has no real ID and is silently skipped for this enrichment (the
rest of the report is unaffected).

CloudFormation input is the one format that can't carry a real resource ID
itself at parse time: a plain template has no post-apply state of its own,
unlike the two deployment-aware formats above, so it needs one extra
opt-in step: `--stack-name <name>`, the name of the stack this template was
actually deployed as (`aws cloudformation create-stack --stack-name <name>
...`). With it, `--with-usage` makes one extra, read-only
`cloudformation:DescribeStackResources` call to resolve every resource's
real physical ID from its logical ID (matched the same way this tool's own
CloudFormation parser already keys resources by logical ID, see
`cli/pkg/parser/cloudformation.go`), then every enrichment below runs exactly as
it would for a Terraform/Pulumi resource with a real ID. Without
`--stack-name`, CloudFormation input is skipped for `--with-usage` exactly
as before (a printed note, never a failure).

- **Real CPU-based right-sizing**: pulls each EC2/RDS/RDS Cluster
  resource's actual average CPU utilization from CloudWatch
  (`CPUUtilization`, 14-day lookback) and, when it's genuinely idle
  (under 10% average), recommends one size down within the same instance
  family/generation (e.g. `m5.xlarge` → `m5.large`) with an exact repriced
  dollar delta, instead of guessing anything from the declared instance
  type alone. Reserved-Instance-aware: also calls
  `ec2:DescribeReservedInstances` for every distinct EC2 instance type in
  your infrastructure, and when the account holds one or more active RIs of
  that exact type, the recommendation is caveated rather than silently
  suppressed: an RI existing doesn't confirm *this specific* instance is
  the one it covers (an account can run more instances of a type than it
  holds RIs for), so this tool never guesses either way. Stranding a paid
  RI commitment while paying on-demand for a smaller instance is often
  net-negative, which is exactly what the caveat asks you to check first.
- **gp3 IOPS / throughput over-provisioning**: for a gp3 EBS volume
  provisioned above gp3's free 3,000 IOPS / 125 MB/s baseline, pulls the
  volume's real peak sustained I/O from CloudWatch (`AWS/EBS`
  `VolumeReadOps`/`VolumeWriteOps` and `VolumeReadBytes`/`VolumeWriteBytes`
  at 5-minute resolution, taking the **window maximum** across buckets — a
  provisioned-capacity decision has to hold at the busiest interval, not an
  average). When the peak (padded for headroom) stayed under the free
  baseline, the provisioned excess isn't being used: repriced with it
  removed for an exact dollar delta. IOPS and throughput are judged
  independently. Message-only — gp3 `iops`/`throughput` isn't wired as an
  `--optimize` flag for EBS, so it's a volume-attribute edit by hand.
- **Live EC2 Spot pricing**: pulls the current Spot price
  (`ec2:DescribeSpotPriceHistory`, Linux/UNIX) for every distinct EC2
  instance type in your infrastructure. This feeds two things. For an
  **on-demand** instance, it's a recommendation quoting the real
  on-demand-vs-Spot delta. For an instance already declared as **Spot
  capacity** (`aws_spot_instance_request`, `instance_market_options {
  market_type = "spot" }`, or an EKS node group `capacity_type = "SPOT"`),
  the live quote is folded straight into the **cost tree's own headline
  number** — the compute line prices at the real current Spot rate instead
  of rendering `[Not available]`, which is what a Spot instance shows
  without this flag (it's never billed at the ~2-3× higher on-demand rate).
  Storage / public-IPv4 / data-transfer lines still bill at their
  on-demand rates — Spot only discounts compute — and a non-Linux Spot
  instance stays `[Not available]` (only the Linux/UNIX Spot rate is
  fetched). Interruption risk is always called out in the
  message (Spot capacity can be reclaimed with two minutes' notice), this
  tool has no way to know if your workload tolerates that, so it never
  hides the tradeoff.
- **Real usage-based cost correction** (Lambda, DataSync, API Gateway,
  Kinesis Video Streams, Aurora DSQL, Kinesis Firehose, SQS, CloudFront):
  unlike the two recommendations above, this corrects the cost tree's
  own headline number, not just a FinOps suggestion alongside it. Each
  type gets its own real CloudWatch metric in place of a `--usage`
  file's declared volume or the assumed default: the same
  real-vs-guessed gap [above](#real-usage-volume---usage-file), just
  backed by measurement: Lambda's `Invocations`/`Duration`; DataSync's
  (Basic mode) and Kinesis Video Streams' `BytesTransferred`/
  `PutMedia.IncomingBytes` (neither has an assumed-default fallback at
  all, so this is what turns a `[Not available]` into a real number, not
  just a correction to an already-real one); API Gateway's `Count` (AWS
  scopes this differently between REST and HTTP APIs, by the declared
  `name` vs. the `id`, which this tool resolves automatically); Aurora
  DSQL's `TotalDPU` plus, additively, its live `ClusterStorageSize` (the
  one input on this whole list with no `--usage`-file counterpart, since
  a live snapshot size can't be meaningfully pre-declared); Kinesis
  Firehose's `IncomingBytes` (Direct-PUT-sourced streams only: a
  KDS-sourced stream is already a hard $0, see above, not a volume guess
  to refine); SQS's real `NumberOfMessagesSent` (with one documented
  imprecision: AWS bills per API request, not per message, so a batching
  application's real cost is understated by this metric; see above);
  and CloudFront's real `BytesDownloaded` (its CloudWatch metrics only
  exist in `us-east-1` regardless of the infrastructure's own pricing
  region, handled automatically, not something you need to configure).
  EC2/RDS CloudWatch data stays recommendation-only, deliberately: an
  EC2 instance's on-demand rate is already a hard catalog fact, not a
  volume guess the way every type in this list's declared cost is.
- **Confidence range on usage-priced estimates**: every metric above is
  pulled as a real daily time series over the lookback window (not one
  window-wide average), so this tool can measure actual day-to-day
  variance instead of just a mean. When that variance is meaningful, the
  affected resource's `--export json` entry carries
  `monthly_range_low_usd`/`monthly_range_high_usd` alongside its single
  `monthly_usd` figure — a real measured spread, never an invented
  ±X% band, and the console run prints a one-line note pointing you at
  it. A `--usage` file value or the documented assumed default never
  gets a range (there's no measurement behind a number you typed by
  hand or a flat industry default) — only `--with-usage`'s real
  CloudWatch data does. [`history compare`'s "usage" cause
  attribution](#cost-delta-attribution) also uses this same measured
  variance, when both compared snapshots have it, instead of a flat
  percentage cutoff, to tell a genuine consumption change apart from
  ordinary day-to-day noise.
- **Real `mixed_instances_policy` resolution**: another headline-number
  correction, not just a recommendation. An Auto Scaling Group using
  `mixed_instances_policy` has no single declared `instance_type` at all
  (multiple possible overrides, weighted): declared config alone can't
  say which one actually got launched, so it renders unpriced
  (`autoscaling_group_unresolved`) without this. Calls
  `autoscaling:DescribeAutoScalingGroups` for every such ASG this tool can
  resolve a real ASG name for, which already reports each running
  instance's real `InstanceType` directly (no separate
  `ec2:DescribeInstances` call needed), and prices the group as the most
  common instance type among its currently `InService` instances, a
  mixed group can genuinely run more than one type at once, and this tool
  prices a resource as a single type × count, not a weighted mix.
- **Confirmed orphaned EBS volumes**: calls `ec2:DescribeVolumes` for every
  standalone EBS volume this tool can resolve a real volume ID for and flags
  the ones AWS confirms are genuinely unattached (`State: available`), at
  their full monthly cost. Deliberately not a static rule: a config-only
  check ("nothing in this file references this volume") would flag volumes
  that are actually attached via a separate Terraform root/module this tool
  never parsed, a false accusation this project's FinOps rules never make.
- **Confirmed orphaned EBS snapshots**: calls `ec2:DescribeSnapshots` for
  every standalone snapshot this tool can resolve a real snapshot ID for,
  then `ec2:DescribeVolumes` to confirm its source volume no longer
  exists, at the snapshot's full monthly cost. Same "AWS's own ground
  truth, not a config-only guess" discipline as the orphaned-volume check
  above.
- **Confirmed empty-target-group load balancers**: calls
  `elasticloadbalancing:DescribeTargetGroups` + `DescribeTargetHealth`
  for every ALB/NLB/GWLB this tool can resolve a real ARN for, and flags
  the ones with zero registered targets across every target group behind
  them, at the load balancer's full monthly cost. Classic ELB isn't
  covered (it predates ELBv2's target-group model entirely).
- **Idle Application Load Balancers**: reads CloudWatch
  `AWS/ApplicationELB` `RequestCount` for every ALB with a resolvable ARN
  and flags the ones that served almost nothing (a few hundred requests a
  month or less) over the last 14 days, at the ALB's full monthly cost — an
  ALB bills its fixed hourly charge whether it routes traffic or not. This
  is a weaker signal than the empty-target-group check above and about a
  different thing (an ALB can have healthy targets and still route nothing),
  so it steps aside when that check already fired for the same ALB. The
  message asks you to rule out a warm standby or a not-yet-launched
  endpoint before deleting.
- **Confirmed unassociated Elastic IPs**: calls `ec2:DescribeAddresses`
  for every standalone EIP this tool can resolve a real allocation ID
  for, and flags the ones confirmed unassociated, at the address's full
  monthly cost, AWS bills a public IPv4 address the same whether it's
  attached to anything or not (since Feb 2024), so an unassociated one is
  pure waste, not "used to be free."
- **Orphaned-on-destroy warnings**: when the input is a live Terraform
  plan that destroys an EC2 instance, calls `ec2:DescribeVolumes`/
  `DescribeAddresses` (filtered by the doomed instance's real ID, a
  discovery scan, not an ID lookup, since a dependent left outside this
  Terraform config was never going to have a resource ID this tool already
  knows) to check for an EBS volume/Elastic IP that's genuinely still
  attached/associated to it right now, and isn't itself being destroyed in
  the same plan. Unlike the confirmed-orphan checks above (which catch a
  dependent *already* unattached), this is a preview: the dependent is
  still in use today, but `apply`-ing this exact plan would silently leave
  it behind, unattached, still billing, caught before that happens instead
  of on the next `--with-usage` run after the fact. Needs no new IAM
  permission beyond `ec2:DescribeVolumes`/`DescribeAddresses`, already
  required above. `.tfstate`, CloudFormation, Pulumi, and this tool's own
  YAML/JSON schema have no "pending change" concept at all (they describe
  what exists, not what a plan is about to do), so this check only ever
  runs for a live Terraform plan.
- **Lambda memory over-provisioning**: CloudWatch Metrics has no
  `MemoryUtilization` metric for Lambda at all (unlike EC2/RDS
  `CPUUtilization`), so this queries CloudWatch Logs Insights
  (`logs:StartQuery`/`GetQueryResults`) against every function's own
  `/aws/lambda/<name>` log group for the real average max-memory-used AWS
  writes to every invocation's `REPORT` log line, genuinely measured, not
  a metric this tool had to approximate. When that average sits well under
  the function's currently configured `memory_size`, recommends a smaller
  value (with headroom above what was actually measured) at an exact
  repriced dollar delta, disclosing the one real tradeoff it can't
  quantify: Lambda's CPU allocation scales with `memory_size`, so Duration
  should be re-checked after lowering it.
- **Fargate task over-provisioning**: pulls an ECS Fargate service's real
  average CPU and memory utilization from CloudWatch (`AWS/ECS`
  `CPUUtilization` / `MemoryUtilization`, dimensioned by the service's
  cluster and name, 14-day lookback). When **both** sit well under what the
  task definition reserves, recommends the smallest real Fargate
  vCPU/memory combination (from AWS's fixed size table) that still covers
  the observed load with headroom, at an exact repriced dollar delta.
  Requires both dimensions to be low — a service that's CPU-idle but
  memory-tight (or the reverse) can't be shrunk without risking the one
  that's in use. EC2/EXTERNAL launch-type services are skipped (no per-task
  charge to reduce). Message-only: Fargate task `cpu`/`memory` isn't a
  `--optimize` flag, so the change is a task-definition edit you make by
  hand.
- **Fleet size outlier**: compares a plan's EC2/RDS resource against every
  other instance already running in that same AWS account/region
  (`ec2:DescribeInstances`/`rds:DescribeDBInstances`, grouped by instance
  family the same way `ruleOldGenerationInstance`/`ruleGravitonMigration`
  parse one), and flags it only when it's a genuine outlier against a real
  sample of at least 2 comparable instances: a different family than
  whichever one is most common in the fleet, or the largest size within a
  family it does share. No dollar figure: this tool has no way to know
  whether the new resource's size is a genuine business need, so it's a
  governance/consistency nudge, not a quantified saving, the same
  informational posture as `ruleEC2FleetWithoutASG`. Silent whenever there's
  no comparable fleet at all, or fewer than 2 other instances to compare
  against, this never guesses from a tiny sample. EC2 and RDS only for
  now; RDS Cluster/Aurora and ElastiCache aren't in scope yet.
- **Reserved coverage gap**: calls `ec2:DescribeReservedInstances`,
  `rds:DescribeReservedDBInstances`, `elasticache:DescribeReservedCacheNodes`,
  `redshift:DescribeReservedNodes` and `es:DescribeReservedInstances` (all
  already required above/free, unlike a hypothetical future Savings-Plans
  version of this check, which would need AWS Cost Explorer's API, billed
  per call; this one adds no AWS bill of its own) and compares real held
  reservation counts against every steady-state (no autoscaling, default
  24/7 hours, the same gate `ruleReservedCapacityCandidate` uses) EC2 / RDS /
  ElastiCache / Redshift / OpenSearch instance type / node type / class
  actually declared here. When declared count exceeds held count, flags the
  uncovered gap with a real repriced dollar figure: what buying enough more
  1-year no-upfront reservations to cover the rest would save. Unlike
  `ruleReservedCapacityCandidate` above (which only ever asks "would an RI
  help, hypothetically," blind to what the account already owns), this is
  the account's real inventory, so a team that's already fully RI-covered
  for a given type sees nothing here instead of a repeated nudge. Inherits
  one blind spot from the underlying fetch: an RI's OS/product-description
  and region-vs-availability-zone scope aren't captured, so a Windows RI
  and a Linux RI of the same instance type (or an AZ-pinned RI) are folded
  together as undifferentiated coverage for that type, a real, disclosed
  approximation, not a guess invented by this check.
- **NAT Gateway → Gateway VPC endpoint**: when a NAT Gateway processed a
  meaningful amount of data (measured, above 100 GB/month) and the
  infrastructure also has S3 and/or DynamoDB resources, flags that traffic to
  those two can go through a **Gateway VPC endpoint** — which AWS doesn't
  charge for — instead of the NAT Gateway's per-GB data-processing rate. An
  informational ($0) nudge, not a quantified saving: CloudWatch's NAT metrics
  don't split processed bytes by destination, so the eliminable S3/DynamoDB
  share can't be measured without VPC Flow Logs. The message states the full
  measured processing charge as the ceiling and is explicit that the real
  amount is a fraction of it. The offered what-if models the best case (all
  NAT processing gone) and is never auto-applied by `--optimize`.

### Multi-region and multi-account (`--accounts`)

Every call above is made once per distinct AWS region actually declared
across the infrastructure's resources (each resource's own `region` falling
back to the top-level one when unset), not just once for the whole run,
so a Terraform config spanning several regions gets real data for every
resource, not just whichever region happened to be checked first.

For an infrastructure whose resources span more than one AWS **account**
(e.g. several `provider` aliases, each assuming a different role), an
optional `accounts.yaml` maps a resource address/name pattern to the
`role_arn` that resource's calls should assume:

```yaml
version: "1.0"
accounts:
  - match: "module.prod.*"
    role_arn: "arn:aws:iam::111111111111:role/cloudcosttree-readonly"
  - match: "module.staging.*"
    role_arn: "arn:aws:iam::222222222222:role/cloudcosttree-readonly"
```

`--accounts <path>` points at it explicitly; without the flag, this tool
looks for `./accounts.yaml`, then `~/.cloudcosttree/accounts.yaml`, same
convention as `--policies`. `match` is matched against a Terraform
resource's own address when it has one (`module.prod.aws_instance.web`),
falling back to its plain name for every other input format. A resource
matching no entry (or when no `accounts.yaml` exists at all) uses the
default AWS credential chain, exactly as `--with-usage` always did; this is
purely additive. Needs `sts:AssumeRole` on the credentials running
`--with-usage`, plus a trust policy on each target `role_arn` allowing that
principal to assume it.

Needs `cloudwatch:GetMetricData`, `ec2:DescribeSpotPriceHistory`,
`ec2:DescribeVolumes`, `ec2:DescribeSnapshots`, `ec2:DescribeAddresses`,
`ec2:DescribeReservedInstances`, `ec2:DescribeInstances`,
`rds:DescribeDBInstances`, `rds:DescribeReservedDBInstances`,
`savingsplans:DescribeSavingsPlans`, `savingsplans:DescribeSavingsPlanRates`,
`elasticache:DescribeReservedCacheNodes`, `redshift:DescribeReservedNodes`,
`es:DescribeReservedInstances`,
`elasticloadbalancing:DescribeTargetGroups`/`DescribeTargetHealth`,
`logs:StartQuery`/`logs:GetQueryResults`,
`autoscaling:DescribeAutoScalingGroups`, and (with `--stack-name`,
CloudFormation input only) `cloudformation:DescribeStackResources` IAM
permissions. The `savingsplans:*` and `*DescribeReserved*` calls are all
free description calls (no Cost Explorer, no per-request billing); they feed
the **commitment coverage** section, which prints list price next to what
your held Savings Plans / Reserved Instances / Reserved Cache Nodes /
Reserved Redshift Nodes / Reserved OpenSearch Instances actually bill you —
as separate figures, never blended into the headline total. It also shows a
**whole-stack effective total**: the tree's list total minus only the real
commitment savings (covered EC2/RDS at their effective rate, everything else
still at list — labelled as such, not presented as a full effective bill).
A right-sizing recommendation for a covered instance also carries a
stranded-commitment
caveat.

`--with-usage` also measures **data transfer** for NAT Gateways and Transit
Gateways from the CloudWatch byte metrics AWS already publishes — data
processing plus NAT internet egress, priced against the real per-GB rate
cards, needing no extra permission beyond `cloudwatch:GetMetricData`.
NAT internet egress is priced against AWS's full tiered rate ladder (first
10 TB/month, then the $0.085 / $0.07 / $0.05 bands). Cross-AZ / inter-AZ
transfer, direct-to-IGW instance egress and inter-region egress are measured
separately with [`--flow-logs`](#measured-data-transfer---flow-logs) below.
`ec2:DescribeInstances`/`rds:DescribeDBInstances` are the one
pair above that scan the whole account/region rather than looking up
specific resources by ID (every other call here targets IDs this tool
already resolved), that's what the fleet size outlier check above needs to
see what else is already running. A
missing-credentials or missing-permission problem is
reported with an actionable message (not a raw SDK stack trace) and never
fails the run, the rest of the report still renders normally without the
extra recommendations. On Free, `--with-usage` is accepted but ignored
(prints a one-line upgrade note; the rest of the run is completely
unaffected). Deliberately **not** available during a `--<flag>` what-if
simulation: real CloudWatch data belongs to the resource as it exists
today, not to a hypothetically-resized simulated version of it.

### Confidence range on the total

Usage-priced resources (Lambda, SQS, SNS, DynamoDB on-demand, NAT/Transit
Gateway data transfer, …) carry real day-to-day variance, measured as the
standard deviation of their own daily CloudWatch datapoints over the
lookback window. Under `--with-usage`, those per-resource spreads are
combined — as independent variances (√Σσ²), not a linear sum — into a
single range shown under the headline:

```
Current Total: $509.23/month
  Range:       $480.12 – $540.44/month   (±1σ measured usage variance, --with-usage)
```

Resources with no variance signal (a `--usage` file value, the assumed
default, a fixed hourly rate) enter the total as a point and widen nothing.
The range only appears when there is real measurement behind it — it is
never a fabricated ±X% band. Per-resource spreads are in `--export json`
(`monthly_range_low_usd` / `monthly_range_high_usd`); the combined total is
`total_monthly_range_low_usd` / `_high_usd`.

### Measured data transfer (`--flow-logs`)

```
cloudcosttree analyze ./my-infra.tf --flow-logs
```

`--flow-logs` (**Roots**, implies `--with-usage`) prices the data-transfer
dimensions CloudWatch metrics can't isolate, from your infrastructure's
**existing** VPC Flow Logs (CloudWatch Logs destination) read via CloudWatch
Logs Insights:

- **Cross-AZ / inter-AZ transfer inside a region** ($0.01/GB each direction).
  Each flow's endpoints are mapped to their ENI's Availability Zone and the
  bytes that cross an AZ boundary are summed. Because AWS logs an intra-VPC
  flow from both ENIs, summing every matching record reproduces AWS's
  bill-both-directions model with no doubling assumption.
- **Direct-to-internet egress via an Internet Gateway** — a public-subnet
  instance with a public IP reaching the internet without a NAT hop. Priced
  against AWS's full tiered egress rate ladder, billed one direction only.
  Egress **through a NAT Gateway** is already measured from CloudWatch
  (`BytesOutToDestination`) and is explicitly excluded here, so nothing is
  double-counted. Load-balancer egress to internet clients is not included.
- **Inter-region egress** — a flow to a public IP that AWS's `ip-ranges.json`
  places in another region, priced per destination region (`InterRegion
  Outbound` rates vary by pair — e.g. $0.02/GB from us-east-1 to most regions,
  $0.01 to us-east-2). A destination pair the catalog has no rate for is
  disclosed, not guessed. Inter-region traffic over VPC peering / Transit
  Gateway / PrivateLink uses private addresses and is not visible to Flow
  Logs — disclosed too.

Traffic is measured over the last 14 days, or since the Flow Log was
enabled when that is more recent (the monthly figure is then labeled an
early estimate until 14 days of data exist).

Public destinations are classified using AWS's public `ip-ranges.json`,
fetched once and cached ~7 days under `~/.cloudcosttree/`.

It **never enables Flow Logs** — that's a change to your infrastructure with
its own ongoing cost, and your call to make in AWS. Reading them runs Logs
Insights queries, which AWS bills at ~$0.005/GB scanned, so it has its own
opt-in consent the same way `--reconcile` does. Needs a `vpc` resource with a
resolved ID in the IaC, plus `ec2:DescribeFlowLogs`,
`ec2:DescribeNetworkInterfaces`, `ec2:DescribeSubnets`, `ec2:DescribeVpcs`,
`logs:StartQuery` and `logs:GetQueryResults`.

Each measured total is folded into the headline monthly figure and its ±1σ
range as its own synthetic line (`cross_az_data_transfer`,
`igw_internet_egress`, `inter_region_egress`), with a dedicated **MEASURED
DATA TRANSFER** section breaking each down per source resource or destination
region (plus an "unattributed" line for ENIs that map to no resource in the
IaC). Same-AZ transfer is free and never
counted; traffic to public AWS endpoints in the same region (e.g. S3,
DynamoDB) is not counted — free or regional depending on the service, and
Flow Logs can't tell which. No usable Flow Log ⇒ these dimensions stay
unpriced and disclosed, exactly as without the flag. When a flow log's
format carries the `pkt-dst-aws-service` field, the NAT-Gateway →
Gateway-VPC-endpoint recommendation also upgrades from a $0 ceiling nudge to
a measured eliminable amount.

## Reconcile with your real bill

```
cloudcosttree analyze ./my-infra.tf --reconcile
```

`--reconcile` (**Roots**) is the backward-looking companion to `--with-usage`.
Where `--with-usage` asks *"what would the observed usage cost at list
price"*, `--reconcile` asks *"what did AWS actually charge"* — and lays that
next to the IaC estimate:

```
RECONCILIATION (estimate vs. actual)
Window: last 14 days (2026-08-17 to 2026-08-31), scaled to a monthly run-rate

IaC estimate (list price):  $509.23/month
AWS actually billed:        $472.80/month
Delta:                      -$36.43/month

Per EC2 instance:
  web-1                      est $61.32 → actual $54.10  (Δ -$7.22)

By service:
  Amazon Elastic Compute Cloud - Compute   est $180.00 → actual $150.00  (Δ -$30.00)
  Amazon Route 53                          est —        → actual $12.00   (Δ +$12.00)

Billed, but not in your IaC:
  Amazon Route 53 — $12.00/month

Drift breakdown — where the delta comes from:
  Total drift: -$36.43/month  (actual is 7% below the estimate)

  Largest contributors:
    Amazon Elastic Compute Cloud - Compute   est $180.00 → actual $150.00  (Δ -$30.00)  over-estimate
    Amazon Route 53                          est —        → actual $12.00   (Δ +$12.00)  unmodeled-service
    2 more services within ±3% (net -$0.10)

  Top resources by drift:
    web-1 / i-0abc123   est $61.32 → actual $54.10  (Δ -$7.22)
```

It reads **Cost Explorer** with your own read-only credentials:
`ce:GetCostAndUsage` (grouped by service — always available) and, for
per-EC2-instance detail, `ce:GetCostAndUsageWithResources` (needs your
account to have turned on resource-level Cost Explorer data in the Cost
Explorer settings page; without it, reconciliation is at service resolution
and says so). Cost Explorer bills **$0.01 per request**, so results are
cached ~12 h under `~/.cloudcosttree/actuals`; `--reconcile-refresh` forces
a re-query.

- `--reconcile-days <n>` widens the window past the default 14. Per-instance
  detail isn't retained past 14 days, so a longer window drops to
  service-level resolution (and says so).
- `--cost-allocation-tag <key>` adds a per-tag-value roll-up — your IaC's
  own resources bucketed by that tag key next to Cost Explorer's per-value
  total, with `(untagged)` for spend carrying no value for that key.
  Activate the tag as a cost-allocation tag in the AWS billing console
  first, or Cost Explorer returns nothing for it.
- With `--accounts`, `--reconcile` reads Cost Explorer once per distinct
  role and merges the reports (per-instance detail requires every account
  to have opted in).
- `--reconcile` also works on `diff`, lining the real bill up against the
  *current* (target) state.

The **drift breakdown** decomposes the headline delta into where it comes
from, biggest first. Every line is a real `actual − estimate` figure (the
per-service deltas sum to the total — no guessed percentages), and each is
labelled by the arithmetic relationship, not a diagnosed cause:
`unmodeled-service` (AWS bills it, nothing in your IaC maps to it — data
transfer, DNS, metrics), `under-estimate` (in your IaC, billed more than
list price — usage dimensions list price doesn't cover), `over-estimate`
(billed less — usually Savings Plans / RIs / credits, or a resource not
running full-time). Lines within ±3% are collapsed into a count. Resource-
level rows cover everything Cost Explorer breaks out under the EC2-Compute
service: instances, EBS volumes, NAT gateways, EIPs. The same breakdown is
in `--export json` under `reconciliation.drift`.

The estimate–vs–actual delta report is the point: continuous reconciliation
of what the IaC intends against what AWS is really charging, including the
services in your bill that no resource in the IaC maps to. The top-level
monthly total in the rest of the report stays the list-price estimate — the
actual is shown alongside it, never silently substituted. This is a v1:
Cost Explorer only. CUR (Cost & Usage Report) ingestion for true line-item /
amortized history is a planned follow-up.

## What CloudCostTree does not claim

Even with `--with-usage` and `--reconcile`, some things are structurally out
of reach. The tool frames these rather than guessing at them:

- **Non-constant future usage** (a launch, a campaign, virality): external
  knowledge no metric contains. The `--with-usage` number is a projection
  at *constant observed usage* — for an event you already know about, use
  the what-if simulator instead.
- **Per-tree-node attribution of shared cost**: the variable (per-GB /
  per-request) part of a shared NAT/ALB needs opt-in flow logs that can't be
  gathered retroactively; the fixed hourly part is an allocation *policy*,
  not a fact. Shared cost is shown as its own line, never split silently.
- **Cross-AZ / inter-AZ, direct-to-internet and inter-region data transfer**:
  no CloudWatch metric separates the billable portion from free traffic.
  `--flow-logs` (Roots) prices all three from your existing VPC Flow Logs;
  without them they're left unpriced, and said so. Inter-region transfer over
  VPC peering / Transit Gateway / PrivateLink uses private addresses and stays
  unpriced even with `--flow-logs`.
- **Tax, credits, EDP/PPA negotiated terms, org-level tier position,
  non-AWS cost**: out of scope. The list-price line says "before Savings
  Plans / Reserved Instances / credits / tax"; `--reconcile`'s actuals come
  straight from AWS and do include whatever AWS itself included.

## What-if simulator

```
cloudcosttree analyze ./my-infra.tf --target aws_instance.web --instance-type m5.large
```

Simulates a change to one resource (`--target <address or name>`) and shows
the before/after cost, without touching your Terraform code. Every
declared, priced attribute has a matching flag: `--instance-type`/
`--instance-class`, `--os` (the real OS when the AMI couldn't say;
clears the assumed-OS note), `--region`, `--count`, `--auto-scaling-min`/
`--auto-scaling-max`, `--root-volume-size`/`--root-volume-type` (EC2),
`--volume-size`/`--volume-type` (EBS), `--multi-az`/`--no-multi-az`,
`--rds-backup-retention`, `--allocated-storage`, `--iops`, `--throughput`,
`--snapshot-size`, `--nat-data`, `--nat-type`, `--data-out`/`--data-in`,
`--elastic-ips`, `--dynamo-rcu`/`--dynamo-wcu`/`--dynamo-mode`,
`--table-class`, `--lb-type`/`--lb-scheme`, `--retention-days`,
`--hours-per-month`, `--lambda-memory`, `--ecs-vcpu`/`--ecs-memory` (Fargate
task size), and more; run
`cloudcosttree analyze --help` for the complete, resource-scoped list. A
number sets the value and a signed one changes it (`--data-out +100`,
`--hours-per-month -200`, which starts from always on, 730, when the
resource declares no hours).

Sizes and node counts work on the managed services too, not only on EC2
and RDS:

| Service | Size | Nodes |
| --- | --- | --- |
| ElastiCache, MemoryDB | `--instance-class cache.r6g.large` | `--count` (total nodes) |
| OpenSearch, Redshift, MSK, DAX | `--instance-type r6g.large.search` | `--count` (data nodes or brokers) |
| DocumentDB, Neptune and DMS instances | `--instance-class db.r6g.large` | |
| Amazon MQ, SageMaker, AppStream, GameLift, Lightsail, Dedicated Hosts and the other types priced by instance type | `--instance-type` | |

Their storage and Kinesis shards too:

| Service | Flags |
| --- | --- |
| OpenSearch | `--volume-size` (per data node), `--volume-type gp2\|gp3\|io1`, `--iops` (io1 only) |
| MSK | `--volume-size`, `--throughput` (both per broker; not on Express brokers) |
| FSx for Windows, OpenZFS, ONTAP | `--volume-size`, `--throughput`, `--iops` |
| FSx for Lustre | `--volume-size`, `--throughput` (MB/s per TiB, Persistent only) |
| SageMaker notebooks and endpoints | `--volume-size` |
| Kinesis Data Streams, provisioned mode | `--shards` (its enhanced fan-out consumers are repriced with it) |

A flag that wouldn't change the bill (`--shards` on an on-demand stream,
`--iops` on a gp3 OpenSearch volume) is refused with the reason.

These need `--target`. OpenSearch's dedicated master and UltraWarm nodes are
their own targets, `<domain>-master` and `<domain>-warm`. A relative
`--count +2` starts from the count being priced, so a domain with no
`instance_count` goes from 1 to 3. A type with no rate in the catalog shows
as not available, never as $0. With
[`--write-changes`](#writing-simulated-changes-to-disk---write-changes),
`--count` is written to the service's own attribute
(`number_of_broker_nodes`, `num_cache_nodes`, `number_of_nodes`,
`replication_factor`, `cluster_config.instance_count`). A replication
group's or a MemoryDB cluster's count comes from several attributes, so it
is priced and listed as skipped.

### Multi-resource scenarios (`--scenario`)

```
cloudcosttree analyze ./my-infra.tf --scenario changes.yaml
```

`--target`/per-resource flags simulate a change to exactly one resource.
`--scenario <path>` simulates changes to **several** resources in one run,
applied in file order against the same evolving infrastructure: the
combined before/after reflects every entry together, not just the last
one:

```yaml
version: "1.0"
changes:
  - target: aws_instance.web
    flags:
      instance-type: m5.large
  - target: aws_ebs_volume.data
    flags:
      volume-type: gp3
      volume-size: 200
```

Every flag key/value under `flags:` is the same `--flag value` pair
accepted on the command line: nothing new to learn, just declared per
target instead of typed out as repeated `--target`/flag pairs (which the
CLI doesn't support directly: `--scenario` is the only way to change more
than one resource in a single what-if run). `--scenario` is mutually
exclusive with `-t`/`--target` and any individual what-if flag on the
command line: put every target's flags in the file instead.

### Structural changes (`add:`/`remove:`)

A `--scenario` entry can also synthesize a brand-new resource or delete an
existing one, instead of re-flagging one that's already declared:

```yaml
version: "1.0"
changes:
  - add:
      type: rds
      name: read-replica-1
      instance_type: db.r6g.large
      size_gb: 100
  - target: legacy-worker
    remove: true
```

`add:` declares the new resource with the exact same fields this tool's own
YAML/JSON schema uses for any resource (`type`, `name`, `instance_type`,
`size_gb`, ...): nothing new to learn there either. `type` and `name` are
required; `region` defaults to the infrastructure's own region if not given.
A field that doesn't exist (`shard_count` for `kinesis_stream_shard_count`)
is an error that suggests the real name.
The synthesized resource has no `resource_id`/`arn` (nothing real exists yet
to have one) and renders ungrouped in the what-if tree (no module/stack
grouping): acceptable for simulating "what if I add a read replica"-style
questions, where the point is the cost delta, not where it'd land in a real
module tree. `remove: true` (with a `target`) deletes that resource instead;
neither `add:` nor `remove:` can be combined with `flags:` in the same
entry. `--write-changes` materializes `remove:` for every supported input
format: this tool's own YAML/JSON schema (splicing the matching resource
out, including one nested under another's `children:`) and Terraform/
Terragrunt HCL (deleting the whole `resource` block, resolved and
disambiguated across the source tree the exact same way a flag change is,
see [above](#writing-simulated-changes-to-disk---write-changes)), except
a `count`/`for_each` resource, since one block backs every instance there
and deleting it would remove all of them, not just the one a `remove:` entry
names; that case is refused with a clear reason instead of guessed at.
`add:` stays unsupported for every format: an unsupported entry is listed
in `WHATIF_CHANGES.md`, the same way an unmapped flag or a non-literal
expression already is.

### Writing simulated changes to disk (`--write-changes`)

```
cloudcosttree analyze ./my-infra.tf --target aws_instance.web --instance-type m5.large --write-changes ./out
```

`--write-changes <dir>` goes one step further than the console report or
`--export`: it writes the simulated change into a **new** directory:
your original input is never opened for writing. Only the specific
attribute(s) that changed are patched; everything else (formatting,
comments, unrelated resources) is left untouched. Works with `-t`/`--target`
or `--scenario`, the same way `--export` does.

Not every input format this tool reads can be written back to, and even
within a supported format, not every change can be:

- **Supported**: Terraform (`.tf`, including local modules) and Terragrunt:
  both are, underneath, a directory of HCL this tool copies and then
  patches in place, so `<dir>` must be a new, empty directory (Terraform
  evaluates the whole directory as one config, so there's no such thing as
  copying "just the one changed file"); plus this tool's own YAML/JSON
  schema, which is actually the *easiest* of the three: it has no
  variables or expressions at all, so there's no ambiguity about what's
  safe to overwrite, and (unlike Terraform/Terragrunt) it writes a single
  new file, `<name>_cct.<ext>`, next to the original: `<dir>` can be the
  same directory the input already lives in, and doesn't need to be empty,
  since the `_cct` suffix can never collide with a file you actually
  authored. Two caveats specific to this schema: the output is a fresh
  re-marshal of the fully-resolved result, not a byte-for-byte patch of
  your original file, so hand-written comments aren't preserved, and a
  field this tool normalizes automatically (e.g. a per-resource `region`,
  backfilled from the top-level one) may show up explicitly in the output
  even if you never wrote it yourself.
- **Not supported, structurally** (not "not yet"): a raw `.tfstate` file, a
  `pulumi stack export`, and a CDK-synthesized template. None of these is
  code a person hand-edits and re-applies: they're deployed-state
  snapshots or build artifacts. A registry/remote Terraform module (a
  `module` block whose `source` isn't a local path) is out of scope for the
  same reason: there's no local file to patch.
- **Not supported yet, but plausible later**: a hand-written CloudFormation
  template (JSON/YAML, *not* CDK-synthesized output) is real source in
  principle, but needs its own intrinsics-aware patcher (`Ref`/`Fn::GetAtt`/
  `Fn::Sub` play the same "don't touch this" role `var.foo` plays for
  Terraform), a separate implementation, not shipped yet.
- **Even in a supported format**: only a plain literal attribute is ever
  overwritten. An attribute set to a variable, a reference, or any other
  expression is left exactly as-is. Every change that couldn't be safely
  written (wrong format, non-literal, unmapped flag, ambiguous match) is
  listed with a specific reason in `<dir>/WHATIF_CHANGES.md`
  (`WHATIF_CHANGES_cct.md` for the own-schema case, matching its `_cct`
  file-naming convention above), never silently dropped.
- **Terragrunt's idiomatic `inputs = { ... }` pattern** (a module declares
  `var.instance_type`, the unit's own `terragrunt.hcl` supplies the real
  value) is handled as a fallback: when a module attribute turns out to be
  exactly `var.<name>`, this tool checks whether the owning unit's
  `terragrunt.hcl` has a literal `inputs.<name>` and patches that instead
  of giving up. One trade-off worth knowing: since there's no way to edit
  a single key inside an `inputs = {...}` object without rebuilding the
  whole thing, this reformats the entire `inputs` block (key order can
  change) rather than touching one line: every *other* key's value is
  still required to already be a plain literal too, or this declines the
  whole fallback rather than guess.

Findings that read the same on several resources (`count` instances, the
same resource in two stacks) are one line. Its savings are the sum of all
of them, and it says how many they are: `Estimated savings: $6.00/month (3
resources)`; `resource_count` in `--export json` and CSV. In the JSON,
`target` is the first resource of the line and `more_targets` the others,
each with the `#N` a what-if needs when several resources have that name
(`aws_ebs_volume.data#2`); `unresolved_targets` lists the ones nothing tells
apart, which `--optimize` leaves out too.
Its severity is the one each resource has on its own. A diff counts in the
change only the ones it adds or modifies.

Available on every plan, including a build from source.

## Optimize

```
cloudcosttree analyze ./my-infra.tf --optimize
```

Every dollar figure in [FinOps recommendations](#finops-recommendations)
above is computed by re-pricing the resource with one specific attribute
changed: `--optimize` closes the loop between "here's a recommendation"
and "here's the change applied": it auto-builds a what-if scenario from the
FinOps recommendations of the report (all of them, also the ones past
the 15 it shows), keeps only the ones safe to apply mechanically, and runs it through the exact same simulation engine
`--scenario` uses, same combined before/after report, same
`--write-changes` to materialize it to a new file/directory. Nothing new to
learn: `--optimize` is sugar for a `--scenario` file this tool would have
written for you.

"Safe to apply mechanically" means a same-resource attribute change with no
architecture/availability trade-off to weigh, or a deletion AWS itself
already confirmed is unused:

- **Applied automatically**: gp2 → gp3 at the same performance (EBS and
  RDS/RDS Cluster storage),
  EBS io1 → gp3 at the same IOPS and throughput, older instance family → its
  newer, cheaper one, RDS backup retention capped at 30 days,
  non-production resources rescheduled to business hours, and, under
  `--with-usage` (Roots), confirmed orphaned EBS volumes/snapshots, confirmed
  empty-target-group load balancers, and confirmed unassociated Elastic IPs
  (deleted, at their full cost).
- **Offered, never auto-applied** (shown, but excluded from what
  `--optimize` runs, same "confirm this first" posture these already have
  in the plain FinOps list): EBS io2 and RDS io1/io2 → gp3 (it may be
  slower), x86 → Graviton (a CPU architecture change),
  removing RDS Multi-AZ (a high-availability change), DynamoDB provisioned →
  on-demand (this tool doesn't model on-demand's real per-request rate yet,
  so the estimate compares against a flat assumed-low-capacity baseline
  instead of your table's real traffic — a busy table can genuinely cost
  more on-demand, so this always needs a human to confirm real utilization
  first), real CPU-based right-sizing under `--with-usage` (a
  measured-but-inferred resize, with a possible Reserved Instance stranding
  trade-off), and Lambda memory right-sizing under `--with-usage` (a
  measured, real `--lambda-memory` what-if change, but Lambda's CPU
  allocation scales with memory_size, so a smaller function can run
  measurably slower, a trade-off worth confirming before applying).
- **Not representable as a single what-if change at all** (untouched,
  same as today): a Reserved Instance/Savings Plan candidate (a purchase
  decision, not an attribute), an EC2 fleet without an Auto Scaling Group, a
  NAT Gateway → NAT instance swap (a resource-type change, not a single
  attribute), a fleet size outlier, and every governance nudge (naming,
  tags, no dollar figure to act on).

`--optimize` finds nothing safe to apply → the run fails clearly (exit 1),
the same way an empty or no-match `--scenario` already does, never a
silent no-op. Mutually exclusive with `-t`/`--target`, an individual what-if
flag, and `--scenario`: put every other combination the what-if
[flags](#what-if-simulator)/[`--with-usage`](#usage-aware-finops---with-usage)/
[`--write-changes`](#writing-simulated-changes-to-disk---write-changes)
sections already document on top of it exactly as you would for a manual
scenario run.

**Free**, like every what-if simulation: `--optimize` only ever draws from
the recommendations the report already discloses for your plan, so it can
never apply more than a Free account can already see. `--write-changes` on
top works exactly as it does for a manual scenario; a confirmed-orphan
deletion previews, simulates, and now materializes to disk correctly under
`--optimize` for every supported input format, the same
`count`/`for_each` exception a hand-written `remove: true` scenario entry
has applies here too (see
[above](#writing-simulated-changes-to-disk---write-changes)).

The VS Code extension's what-if panel exposes the same thing as an
"⚡ Optimize" button; see [VS Code extension](#vs-code-extension) below.

## Policies

Define governance and cost rules in a `policies.yaml` (see the one at the
repo root for a live example) and check them against any tree/analyze/diff
run with `--policies`, or as their own command group:

```
cloudcosttree policy check ./my-infra.tf --policies policies.yaml
cloudcosttree policy init      # scaffold a commented, ready-to-run policies.yaml
cloudcosttree policy validate  # check syntax without evaluating anything
cloudcosttree policy list      # show every policy that would apply
```

`policy init --pack <name>` writes a curated, ready-to-run pack instead of
the default 6-policy template: same DSL, just different starting content:

| Pack | Focus |
|---|---|
| `well-architected` | Required tags, no generic names, RDS backup retention ≥7 days, an ownership-coverage cap (`count(...)`), a whole-infrastructure cost ceiling |
| `finops-guardrails` | Flags every EC2 type AWS [lists as previous generation](https://docs.aws.amazon.com/ec2/latest/instancetypes/pg.html) (A1, C1, C3, C4, G3, I2, M1, M2, M3, M4, P3dn, R3, R4, T1; T2 is current generation for AWS), a per-resource cost cap, NAT Gateway low traffic (only meaningful with `--with-usage`: without it a NAT Gateway's traffic is unknown and counts as 0), and a stricter, blocking (`action: error`) total-cost cap |

```
cloudcosttree policy init --pack well-architected
cloudcosttree policy init --pack finops-guardrails
```

An unrecognized pack name is rejected with the current list of valid names
rather than silently falling back to the default template.

Condition language (evaluated per-resource by default):

| | |
|---|---|
| Fields | any resource attribute (`instance_type`, `monthly_cost`, `region`, `size_gb`, `multi_az`, `is_generic_name`, …) or a tag via `tags.<Key>` |
| Logic | `and`, `or`, `not` |
| Comparisons | `==` `!=` `<` `<=` `>` `>=` |
| Membership | `in [...]` / `not in [...]` |
| Presence | `<field> exists` (e.g. `tags.Owner exists`) |

A condition that reads a tag (`tags.<Key>`) is skipped for resources AWS
gives no way to tag, such as an S3 bucket policy, a route table association
or an API Gateway v2 route, so a "required tags" rule never fails on
something no one can fix. `count(...)` over a tag condition doesn't count
them either. Which types can't be tagged comes from AWS's own schemas: the
Terraform AWS provider schema (no `tags` attribute) and the CloudFormation
registry schema (`tagging.taggable: false`). Pulumi resources follow their
Terraform equivalent. In this tool's own YAML/JSON format, set
`untaggable: true` on a resource yourself.

`resource_type` (optional) restricts a policy to one resource type; omit it
to check every resource. `action` is `warn` \| `error` \| `deny`: the
latter two fail the run with a non-zero exit code, which is what CI/CD
gating builds on. `severity` (`critical`/`high`/`medium`/`low`) controls
display order and the icon shown in the violations section.

`scope` (optional) is `resource` (the default above) or `aggregate`. An
`aggregate`-scoped policy is checked exactly once against
whole-infrastructure facts instead of per-resource: `total_monthly_cost`
and `resource_count`, plus, when two versions are compared (`diff`,
`ci diff`, `ci comment` with a baseline or a plan JSON, a what-if in
`analyze`: the infrastructure before and after it), `monthly_cost_increase` (dollars
the change adds per month) and `monthly_cost_increase_percent` (the same,
as a percentage of the baseline). It produces at most one violation, with
no single resource attached to it. Mutually exclusive with `resource_type` (there's no single resource to
match a type against):

```yaml
- name: "Total infrastructure cost cap"
  scope: "aggregate"
  condition: "total_monthly_cost < 10000"
  action: "warn"
  severity: "high"
```

An aggregate condition can also use `count(<condition>)`: the one
exception to "aggregate only sees whole-infrastructure numbers": it
evaluates `<condition>` against every resource individually (the same
condition language as a `resource`-scoped policy, `and`/`or`/`not`/`in`/
`exists` included) and yields how many matched, so a single aggregate policy
can cap *how many* resources fail an otherwise per-resource check:

```yaml
- name: "Most resources must have an Owner tag"
  scope: "aggregate"
  condition: "count(not (tags.Owner exists)) <= 5"
  action: "warn"
  severity: "medium"
```

`count(...)` is a special form, not a general function-call grammar: it's
only meaningful inside an aggregate condition (evaluating it in a
`resource`-scoped policy fails with an explicit error, rather than silently
returning 0).

Policy evaluation (`policies.yaml` cost guardrails, tag/FinOps rules) is a
**CloudCostTree Roots** feature: see [Open source vs Roots](#open-source-vs-roots). On Free, `policy check`
requires an upgrade, and policy checks embedded in tree/analyze/diff/ci
evaluate zero policies. The one exception is the total budget cap,
`--max-monthly-cost` (see [Budget caps](#budget-caps-no-policiesyaml-needed)
below), which is enforced on every plan.

An increase rule only makes sense when there is a "before": in a plain
`tree`/`analyze` run (no baseline, no what-if) it is skipped with a note, and a
`monthly_cost_increase_percent` rule is also skipped when the baseline
costs $0 (a percentage of nothing is meaningless; use a dollar rule):

```yaml
- name: "No single change may add more than 15%"
  scope: "aggregate"
  condition: "monthly_cost_increase_percent <= 15"
  action: "error"
  severity: "high"
```

### Budget caps (no `policies.yaml` needed)

Two flags cap cost without writing any policy file. Both fail the run the
same way a blocking policy does (exit `2` on `ci check`/`diff`/`comment`,
exit `1` on `tree`/`analyze`/`diff`; `ci report` shows the cap but never
fails), and both appear in the report's Policy
Violations table and the PR comment:

| Flag | What it caps | Commands | Plan |
| --- | --- | --- | --- |
| `--max-monthly-cost <n>` | The total monthly cost of the infrastructure, in dollars. | `tree`/`analyze`/`diff`/`what-if`, `ci report`/`check`/`diff`/`comment`, `guard` (Roots) | **Every plan**, Free included |
| `--max-monthly-increase <n>` | What a single change adds per month: a dollar amount (`200`, `$200`) or a percentage of the baseline (`15%`). | `diff`, `ci diff`, `ci comment` with a baseline or a plan JSON | Roots |

```
cloudcosttree ci diff main.tf pr.tf -max-monthly-cost 5000
cloudcosttree ci diff main.tf pr.tf -max-monthly-cost 5000 -max-monthly-increase 15%
```

Details that matter in a gate:

- A change that lowers cost never fails the increase cap, whatever the
  limit.
- A percentage limit on a $0 baseline is skipped with a note; a dollar
  limit still applies.
- Resources that couldn't be priced aren't counted in either total, and
  the violation message says so.
- On Free, `--max-monthly-increase` prints a note that it wasn't enforced
  and the run continues; the flag never *looks* like it worked when it
  didn't.

## pre-commit hook (`precommit`)

Prices what each commit changes, before it leaves your machine. With
[pre-commit](https://pre-commit.com), add this to your repository's
`.pre-commit-config.yaml` and run `pre-commit install`:

```yaml
repos:
  - repo: https://github.com/rulssss/cloudcosttree
    rev: vX.Y.Z            # a release tag; `pre-commit autoupdate` bumps it
    hooks:
      - id: cloudcosttree
        args: [--max-monthly-cost=5000]   # optional: block a commit over $5000/month
```

Every commit that touches (or deletes) a `.tf`, `.tofu`, `.tfvars`,
`.hcl`, `.yaml` or `.yml` file (or a `.tf.json`/`.tfvars.json`) then prints
one line per affected root, compared with the last commit; any other commit
passes at once, printing nothing:

```
CloudCostTree (cost of the change).......................................Passed
- hook id: cloudcosttree
- duration: 5.01s

stacks/webapp                            $2901.46/month   +$1462.92 vs last commit
```

and, when a cap you set is exceeded, fails the commit:

```
CloudCostTree (cost of the change).......................................Failed
- exit code: 1

stacks/webapp                            $2901.46/month   +$1462.92 vs last commit
✗ stacks/webapp: Total monthly cost $2901.46/month is over the $2500.00/month limit (--max-monthly-cost).
```

**Two hooks, same command** (`cloudcosttree precommit --hook`):

| Hook id | Installs | Use it when |
|---|---|---|
| `cloudcosttree` | pre-commit builds the open-source CLI from this repository (`language: golang`; it downloads Go itself if your machine has none). First install about 10-30 s, once. | You want nothing to install by hand. Free edition. |
| `cloudcosttree-system` | Uses the `cloudcosttree` on your `PATH` (Homebrew, apt, winget, the install script). Needs a release that has the `precommit` command; an older binary fails the commit and prints its general help. | You already install CloudCostTree, or you use **CloudCostTree Roots** (the official build enforces `--max-monthly-increase`). |

A source build reports its version as `dev (commit <rev>)`: pre-commit
fetches the hook repository by commit, without tags, so Go can't record the
release number.

**What it prices.** pre-commit passes the staged files, and the hook adds
the ones the commit deletes (pre-commit never passes those; the hook
definition sets `always_run`, so a commit that only deletes files is priced
too); each is mapped to what it belongs to:

| Changed file | Priced |
|---|---|
| `.tf`/`.tofu` (or `.tf.json`) in a root module, `terraform.tfvars` or `*.auto.tfvars` | that root module |
| any other `.tfvars` (only a `-var-file` reads it), or one in a directory with no `.tf` | nothing, with a note saying so: the offline plan doesn't read it |
| `.tf`/`.tofu` in a local module (`source = "../modules/x"`) | every root (Terragrunt unit, or Atmos root whose component calls it) that reaches it, through any number of module levels. A unit's `source` can be a relative path (`"../modules//x"` included) or use `get_repo_root()`, `get_terragrunt_dir()`, `get_path_to_repo_root()`, `find_in_parent_folders()` and `dirname()`; one built from `local`s or an `include` can't be traced |
| `terragrunt.hcl` of a unit, or a file inside it (a unit's own `.tf` too, when it has no `terraform.source`) | that unit (a deleted unit shows `removed`) |
| a parent `terragrunt.hcl` (no `terraform.source` and no `.tf` next to it), or another `.hcl` (`root.hcl`, `env.hcl`, ...) | every Terragrunt unit below it (for another `.hcl`: every unit), each as its own root (so a cap stays per unit) |
| a file under a directory with `atmos.yaml` (components or stacks) | that Atmos root |
| `.terraform.lock.hcl` | nothing (provider versions don't change cost) |
| any other file | nothing, unless `--any-format` (see below) |

A root added by the commit shows `new`; a root deleted by it shows
`removed (was $X/month)`; a root left with nothing priceable shows
`$0.00/month`. In the first commit of a repository every root is new. A
Terragrunt unit or an Atmos component the commit breaks (a module that no
longer parses, a `source` path that doesn't exist) is reported as not
priced, never as a drop to $0.

**Offline by default: no credentials, no state, no lock, nothing written.**
The hook prices the *staged* version (`git checkout-index` into a temporary
directory, so unstaged edits never count; files outside a sparse checkout
included) and the last commit (read the same way, so `.gitattributes`
`export-ignore` changes nothing), then deletes both copies. Checked-out Git
submodules are copied at the commit each side records. Smudge filters (Git
LFS, git-crypt) are turned off for the copies, so files they handle land as
Git stores them and a filter that can't run never fails the commit:

- Terraform/OpenTofu: `plan -refresh=false -lock=false` with the backend
  overridden to `local` (an S3 backend or a `cloud {}` block is never
  contacted, so the plan starts from empty state: the cost of the whole
  configuration as written) and the unaliased `provider "aws"` pointed at
  throwaway credentials (its `assume_role`/`assume_role_with_web_identity`
  blocks replaced by ones that assume nothing, `allowed_account_ids`/
  `forbidden_account_ids` cleared). `.terraform` goes to a temporary `TF_DATA_DIR`,
  never into your directory. The override file sorts after any
  `override.tf` of your own, so it always wins. Your own AWS credentials
  are never used: `AWS_PROFILE`, the `AWS_ACCESS_KEY_ID`/`AWS_SESSION_TOKEN`
  family, the shared credentials/config files and instance metadata are all
  hidden from the plan (a `terraform_remote_state` or an aliased provider
  is reported as not priced instead of reading real state).
  `TF_WORKSPACE` and `TF_CLI_ARGS*` are ignored. The region is kept: the
  provider's own `profile`'s region in `~/.aws/config`, else
  `AWS_REGION`/`AWS_DEFAULT_REGION`, else `AWS_PROFILE`'s.
- Terragrunt and Atmos: the static scan, even when `terragrunt`/`atmos` is
  installed (a live plan without credentials fails slowly: 52-56 s measured
  before falling back to the same scan). The static scan follows local
  module calls (`source = "./x"`/`"../x"`) inside a unit's or component's
  module, passing each call's literal and `var.x` arguments down; `count`
  and `for_each` on a module call aren't evaluated (it counts once).
- Providers are cached in `~/.cloudcosttree/tf-plugin-cache` (or your own
  `TF_PLUGIN_CACHE_DIR`): the first run downloads the AWS provider (about
  650 MB, ~25 s); after that a root takes about 2.5-3.5 s per version.
  Terraform's cache can't be written by two runs at once, so `init` runs one
  at a time even when several stacks are estimated together.

Measured on macOS arm64 with Terraform 1.15.6 / OpenTofu 1.13.11, provider
cache warm:

| Change | Time |
|---|---|
| one Terraform root (21 resources), staged + last commit | 4.7 s |
| three roots (new, removed, data-source error) | 8.9 s |
| Terragrunt module used by 2 units + an Atmos component | 0.7 s |
| no infrastructure in the commit (a workflow YAML, a README) | 0.5 s |

**What offline can't price.** Offline plans answer the same `data`
lookups as a run without credentials (Availability Zones, Linux-only AMI
filters, public AMI parameters, the account ID, single VPC/subnet/security
group lookups; see [AWS credentials and the plan](#aws-credentials-and-the-plan)),
and the hook adds a line when a root's Availability Zones came from the
region's default list. Any other `data` source that needs a real AWS
lookup (a Windows `data "aws_ami"`, `data "aws_subnets"`, ...) can't be
read without credentials: the root is reported (`⚠ couldn't be priced:
needs AWS credentials for data.aws_ami (try --live)`) and the commit goes
on. Add `--strict` to block instead.
Aliased AWS providers (`provider "aws" { alias = ... }`) keep their own
credential settings, so a root that uses one needs `--live` too. A
Terragrunt unit whose `terraform.source` is remote (`git::`, a registry) or
can't be worked out is reported as not priceable offline (the static scan
can't read a module that isn't in the repository); the static scan has
other limits too (see [Input formats](#input-formats)). A root whose
variables have no default and no value in an auto-loaded `.tfvars` (set
by `-var-file` or CI), or a module whose caller the hook can't see, is
reported as `has required variables with no value`.

**Options** (`cloudcosttree precommit --help`):

| Option | Effect |
|---|---|
| `--max-monthly-cost <n>` | Fail when a changed root costs more than $n/month. Checked per root. Every plan. |
| `--max-monthly-increase <n\|n%>` | Fail when the commit adds more than $n/month (or n% of its previous cost) to a root. Per root. **Roots** enforces it; on Free the increase is shown with a note, not enforced. When the last commit can't be priced it says so (and fails with `--strict`). |
| `--all-files` | Price every root in the repository, not only those the files touch (also what happens with no files, e.g. `pre-commit run --all-files`). |
| `--any-format` | Also price changed files that aren't Terraform, Terragrunt or Atmos, as their own input: CloudFormation/CDK templates (JSON or YAML), `pulumi stack export` files, state files, rendered Kubernetes manifests, this tool's YAML/JSON (a top-level `resources:` list). Anything else (a CI workflow, `.pre-commit-config.yaml`) is skipped. |
| `--no-diff` | Don't compare with the last commit. |
| `--live` | Plan in your working tree with your own credentials and backend (and the state lock). The last commit is still priced offline (its copy has no initialized backend), so a data source only `--live` can read leaves the change unpriced, and Terragrunt/Atmos compare a live plan with a static scan. Slower; for data sources, aliased providers and remote Terragrunt sources. Not in the `pre-push` stage (it would price your working tree, not the pushed commits). |
| `--strict` | Fail when a root can't be priced. |
| `--hook` | Set by the hook definitions: the files the commit deletes count too, and no files means nothing to price (by hand, no files means every root). |
| `--usage <path>`, `--price-overrides <path>`, `--prices <path>` | As on every other command. |

Exit code 0 when everything is within the caps (or nothing was priced), 1
when a cap is exceeded, a root can't be priced with `--strict`, or the run
itself fails (not inside a Git repository, a price catalog that can't be
downloaded or read, a bad `--usage`/`--price-overrides` file: no cap could
be checked, so the commit stops).

**Other formats, and a check of everything a push sends:**

```yaml
repos:
  - repo: https://github.com/rulssss/cloudcosttree
    rev: vX.Y.Z
    hooks:
      - id: cloudcosttree
        args: [--max-monthly-cost=5000]
      # CloudFormation/CDK templates: price them too
      - id: cloudcosttree
        alias: cloudcosttree-cfn
        files: ^cfn/.*\.(json|ya?ml)$
        args: [--any-format]
      # on git push: the pushed commits against where they branched off
      - id: cloudcosttree
        alias: cloudcosttree-push
        args: [--max-monthly-increase=500, --strict]
        stages: [pre-push]
```

In the `pre-push` stage (and with `pre-commit run --from-ref A --to-ref B`)
pre-commit names the range being pushed (`PRE_COMMIT_FROM_REF`,
`PRE_COMMIT_TO_REF`): the hook prices the files of `B` against the merge
base of `A` and `B` (where they branched off, the same commit pre-commit
picks the range's files from), so a budget per change covers several
commits at once and changes made on `A` since don't count. A ref that
isn't a commit fails the hook.

Run it by hand the same way, from anywhere in the repository:

```
cloudcosttree precommit stacks/app/main.tf
cloudcosttree precommit --all-files --max-monthly-cost 5000
```

A local hook is skipped by `git commit --no-verify`; keep `ci diff` (see
[CI/CD](#cicd)) as the gate on pull requests.

## Local apply guard (`guard`)

```
cloudcosttree guard -- terraform apply
cloudcosttree guard -- tofu apply        # OpenTofu: tofu plans and applies
```

Not the [CI/CD](#cicd) `Cost Guard` GitHub Actions workflow below: that
gates a pull request; this gates a real `terraform apply` on your own
machine, at the moment you'd actually run it, for the (common, for this
project's target audience) case where there's no CI/CD pipeline in the loop
at all yet. Run from the same directory you'd run `terraform apply` from:
`guard` runs `terraform plan` itself, checks that exact plan against your
policies, then applies that *same saved plan*, never a fresh one, so
nothing can drift between the check and the apply.

Default behavior is warn-only: a blocking policy violation (`action: error`
or `deny`) prints, but `terraform apply` still runs. `--block` opts into
actually gating it. This is deliberate: a plan-parsing edge case or a
false positive blocking a real infrastructure deploy is far more costly
than one appearing in a report, so blocking is opt-in, never the default:

```
cloudcosttree guard --block -- terraform apply
```

`--max-monthly-cost <n>` works here too, with or without a
`policies.yaml`: it checks the plan's total monthly cost before the apply
and, with `--block`, stops the apply when the total is over the cap:

```
cloudcosttree guard --block --max-monthly-cost 3000 -- terraform apply
```

`--price-overrides <path>` checks the policies and the cap at your
[discounted prices](#custom-price-books), as in `policy check`.

Same **CloudCostTree Roots** gate as `policy check`: `guard` is a Roots
command. The
wrapped command after `--` must be exactly `terraform apply` or `tofu apply`;
this isn't a generic subprocess wrapper. With `tofu apply`, OpenTofu runs
both the plan and the apply (see [OpenTofu](#opentofu)).

## Cost Score

Every `tree`/`analyze`/`diff` run computes a **Cost Score**: a 0-100 number
plus a letter grade (A-F) rolling up every FinOps recommendation and policy
violation found in that run, weighted by severity and normalized by resource
count so a 200-resource stack with a couple of low-severity nudges doesn't
score worse than a 3-resource stack with the same absolute findings:

```
$ cloudcosttree ./my-infra.tf

...
──────────────────────────────────────────────────────────────
COST SCORE: B (82/100)
──────────────────────────────────────────────────────────────
```

Unlike real Reserved Instance/Spot savings or policy enforcement, the Cost
Score is **available on every plan**: it's meant as a quick, shareable "is
this stack healthy" signal, not something gated behind an upgrade. It's
computed from each finding's *real* severity, not the Free-tier display
redaction some FinOps rules apply to their dollar figure (see
[FinOps recommendations](#finops-recommendations) above), a real issue's
severity doesn't soften just because its exact $/mo figure is hidden from a
Free report.

It appears in every report format this tool produces: the console (`tree`/
`analyze`/`diff`), every `--export` format (`md`/`csv`/`json`/`html`/
`pr-comment`/`slack`), and (most usefully) `history save`/`list`/`compare`
(see [History](#history) below), so a team can track whether a stack is
getting healthier or worse over time the same way it already tracks cost:

```
$ cloudcosttree history compare @previous @latest
...
Cost Score:         78/C -> 85/B (+7)
```

## History

```
cloudcosttree history save prod-2026-07 ./my-infra.tf
cloudcosttree history save prod-2026-07 ./my-infra.tf --usage usage.yaml
cloudcosttree history save prod-2026-07 ./my-infra.tf --with-usage
cloudcosttree history list
cloudcosttree history trend [-last <n>]
cloudcosttree history compare <name-or-id> <name-or-id>
cloudcosttree history compare <name-or-id> <name-or-id> --group-by-tag <key>
cloudcosttree history delete <name-or-id>
cloudcosttree history export <name> <path>
cloudcosttree history import <path>
```

Snapshots a cost tree locally (no account, no upload) so you can compare
cost (and [Cost Score](#cost-score)) over time the same way `diff`
compares two files. 180-day retention, auto-pruned, disk hygiene, not a
plan limit; identical on Free and Roots. Saving with `--usage <path>` (see
[Real usage volume](#real-usage-volume---usage-file) above) or `--with-usage`
(live CloudWatch data, Roots — see [Usage-aware
FinOps](#usage-aware-finops---with-usage) above) also records each
usage-billed resource's real consumption in the snapshot, which `compare`
can later attribute a delta to directly — see [Cost delta
attribution](#cost-delta-attribution) below.

While `compare` diffs two snapshots, `trend` reads every saved snapshot (or
just the last N, via `-last`) and prints an ASCII sparkline of total
monthly cost and Cost Score across all of them, so you can see the shape of
a stack's cost history at a glance instead of comparing pairs by hand:

```
$ cloudcosttree history trend
▁▂▂▄█  $850.00/month -> $1,340.00/month  (2026-06-01 -> 2026-08-01)
Delta:       +$490.00/month (+57.6%)   Range: $850.00 - $1,340.00/month
Cost Score:  █▆▅▃▁  92/A -> 68/D
```

`history export`/`history import` copy that same snapshot JSON file to/from
an arbitrary path, so a snapshot can be shared with a team via git, S3, or
any storage already in use, no hosted backend needed. Not to be confused
with the `--export <format>[:path]` flag on `list`/`compare`/`save`/`trend`
below, which renders a human-readable report instead of copying the raw
snapshot.

### Cost delta attribution

`history compare` labels each changed resource's delta with a **cause**,
where it can tell: a $/mo swing between two snapshots doesn't always mean
your infrastructure changed:

```
Changed (1):
  ~ web [ec2] (price change)          +$4.80/month
```

- **`config change`**: the resource's instance type (or, for EBS/RDS-style
  resources, its size) itself changed between snapshots.
- **`price change`**: the instance type is identical, but the AWS price
  catalog was refreshed between the two `history save` runs (this tool's
  published catalog updates on its own ~15-day cadence, see
  [Install](#install)): the resource didn't change, its rate did.
- **`usage change`**: for the resources AWS bills purely by consumption
  (Lambda, SQS, SNS, API Gateway, CloudFront, ...), real usage moved between
  snapshots enough to explain the delta on its own, with no config or
  catalog change in play. Requires both snapshots to have been saved with
  `history save --usage <path>` (see [Real usage
  volume](#real-usage-volume---usage-file) above) or `--with-usage` (Roots) —
  without one of those, these resources have no usage fingerprint recorded
  and a real consumption
  change falls back to unlabeled, same as before this bucket existed. When
  both snapshots were saved with `--with-usage`, "enough to explain the
  delta" is a real measured threshold — this tool's own confirmed
  day-to-day variance for that resource at each save time (see [Confidence
  range on usage-priced
  estimates](#usage-aware-finops---with-usage) above), not a flat
  percentage guess; a snapshot saved with a `--usage` file instead (no
  variance signal at all) still falls back to that flat guess.
- No label at all: the cause can't be determined (a snapshot saved before
  this attribution existed, one or both saved without `--usage` for a
  usage-billed resource, or a real change this tool doesn't fingerprint
  yet, like `iops`). Never guessed; an unlabeled delta is exactly as
  informative as before this feature existed, nothing is silently
  misattributed.

When the catalog itself changed between the two snapshots being compared, a
note above the resource list calls that out explicitly, since it affects
how to read every `price change`-labeled line below it. Config and price
are checked first, so a resource whose usage moved *and* whose catalog
also happened to refresh in the same window is still labeled `price change`
— usage is a fallback attribution, not a competing one.

### Cost allocation by tag

`history compare --group-by-tag <key>` answers a different question than
the cause attribution above: not "why did this resource's cost change,"
but "why did the total cost attributed to `<key>=<value>` change" — e.g.
`--group-by-tag team` for `team=payments`. A resource's own cost is
tag-independent, so re-tagging it never explains its own delta; this is a
separate, additive report alongside the usual compare output, not a new
value on the existing cause label:

```sh
cloudcosttree history compare before-migration after-migration --group-by-tag team
```

```
COST ALLOCATION BY TAG: team
  payments    $600.00/month -> $420.00/month (-$180.00/month)
  platform    $300.00/month -> $480.00/month (+$180.00/month)

Moved (1):
  ~ web [ec2] moved payments -> platform      $60.00/month -> $60.00/month
```

Four distinct things can move a group's total, reported separately:

- **Group totals**: each tag value's aggregate cost in both snapshots,
  independent of whether any individual resource moved between groups.
- **Moved**: a resource present in both snapshots whose tag value itself
  changed — a reallocation, not new spend.
- **Added / Removed**: genuine infrastructure changes (no match at all in
  the other snapshot), scoped to whichever group the resource's tag puts
  it in — never counted as a move.
- **Changed**: a resource that stayed in the same group both times, but
  whose own cost moved for the usual config/price/usage reasons (see [Cost
  delta attribution](#cost-delta-attribution) above — this reuses the same
  cause labels).

The tag key has no default and is never guessed — case-sensitive exact
match against each resource's tags, same as this tool's policy tag
conditions (`tags.<Key>`, see [Policies](#policies) above).
Resources missing the tag key entirely are grouped under `(untagged)`,
never silently dropped from the totals. Every export format carries the
breakdown: `json` as a nested `by_tag` object, and `md`/`csv`/`html`/
`pr-comment` as a "Cost Allocation by Tag" table (the group totals) plus a
"Tag Group Changes" table (the moves, adds, removes, and in-place changes).

### Cost drift alerts in CI

`history compare` can fail the run (exit 1) when total cost *increased*
past a threshold, a decrease never blocks, this is a regression gate, not
a general change alert:

```sh
cloudcosttree history save "run-$CI_COMMIT_SHA" ./my-infra.tf
cloudcosttree history compare @previous @latest --fail-on-drift-pct 20
```

`@latest`/`@previous` resolve to the most, and second-most, recently saved
snapshot, so a CI job that saves one new snapshot per run never has to
track two names itself. `--fail-on-drift-pct <n>` and `--fail-on-drift-abs
<n>` are independent and can be combined: the percent check alone can't see
a brand-new, previously-untracked stack (0 → nonzero is a 0% delta, not a
percentage), so pair it with an absolute dollar threshold to catch that
case too. Works on both plans: this isn't a policy-engine check, just a
threshold on `history compare`'s own output.

Pipe the same drift check straight to a Slack channel by exporting `slack`
to your Incoming Webhook URL instead of (or in addition to) failing the
build:

```sh
cloudcosttree history compare @previous @latest --fail-on-drift-pct 20 \
  --export slack:$SLACK_WEBHOOK_URL
```

## Organization report (`org`, Roots)

One CloudCostTree run covers one stack. `cloudcosttree org report` covers
many: every team's stacks in one report, with cost by **team**, **AWS
account**, **environment** and **stack**, team and stack **budgets**, and
the **biggest savings** across the organization. It writes a static
report (HTML + JSON) that you publish wherever you like (GitHub Pages, an
S3 bucket, a CI artifact). Nothing is hosted by CloudCostTree.

Run every week, it also shows how each team's cost **changed month over
month** (`--store`, in your own folder or S3 bucket), **compares each
team and account with what AWS actually billed** (`--reconcile`, Cost
Explorer) and **posts one Slack message per team** (`--notify slack`).
[Every week in GitHub Actions](#every-week-in-github-actions) puts the
three together.

The terminal shows the same figures as a summary: the totals and what they
leave out, the cost by team, account and environment, each stack with its
budget, and the top savings, each with its amount, its resource and what to
do.

```sh
cloudcosttree org init infra/                     # finds your stacks, writes infra/cloudcosttree-org.yaml
cloudcosttree org report infra/cloudcosttree-org.yaml --check   # every path/snapshot there? (seconds, nothing priced)
cloudcosttree org report infra/cloudcosttree-org.yaml
# -> infra/cloudcosttree-org-report/index.html  (next to the org file; one self-contained file: opens offline)
# -> infra/cloudcosttree-org-report/org-report.json
```

The org file lists the stacks. Each stack is either a **path**, estimated
now exactly like `history save` would, or a saved **snapshot** (what
`history save` + `history export` write), so each team can save its own
snapshot in its own CI and sync the files to one folder (S3, a shared
drive, a repository) for this report to read:

```yaml
version: 1
name: Acme platform
snapshots_dir: snapshots/          # optional, relative to this file
teams:                             # optional team budgets, USD/month
  payments: { budget: 1500 }
stacks:
  - name: payments-prod            # unique
    path: stacks/payments-prod     # estimate it now from its IaC...
    team: payments
    account: "111122223333"
    env: prod
    budget: 1200                   # optional, USD/month
    usage: usage.yaml              # optional --usage file (path stacks only)
  - name: web-prod
    snapshot: web-prod             # ...or read a saved snapshot: a name in
    team: web                      # snapshots_dir, or a path to a .json
    account: "111122223333"
    env: prod
```

[`examples/org-report`](examples/org-report) is a complete example: five
stacks of four teams in two accounts, one of them read from a snapshot.

### Building your org file, step by step

1. Run `cloudcosttree org init <folder>` on the folder that holds your
   stacks (the repository root, say). It writes
   `<folder>/cloudcosttree-org.yaml` with one entry per stack it finds
   (see [what `org init` finds](#what-org-init-finds)), or write the file
   by hand: `version: 1`, a `name` and a `stacks:` list.
2. Check each entry: a unique `name`, and either its `path` (relative to
   the org file) or the `snapshot` it saved. Fill in `team` and `account`;
   `org init` leaves them for you, it never guesses them. A stack with no
   `team`, `account` or `env` is still counted, under "(no team)", "(no
   account)" or "(no env)". Add stacks that live elsewhere, and saved
   snapshots, by hand.
3. Optionally add budgets: per team under `teams:`, per stack with
   `budget:`. Both are USD per month.
4. Run `cloudcosttree org report cloudcosttree-org.yaml --check`. In a
   couple of seconds, without pricing anything, it says for each stack
   whether its path, `params`/`usage` files or snapshot are there, and
   whether the price catalog can be read; it exits 1 listing every
   problem. A mistake in the file itself stops it with the key and line
   it is about (for example `line 12: unknown key "tem"`).
5. Run `cloudcosttree org report cloudcosttree-org.yaml`.

### What `org init` finds

`cloudcosttree org init [folder]` (default: the current folder) looks for
stacks with the same rules the estimate uses, and writes nothing else:

| Found | Becomes |
|---|---|
| A folder with `atmos.yaml` | One Atmos stack (the whole root) |
| A Terragrunt unit (`terragrunt.hcl` with a `terraform { source = ... }`, or with `.tf`/`.tofu` files next to it) | One stack per unit; a parent config only units include (no source, no `.tf` next to it) is not one |
| A folder with `.tf` files | One Terraform stack; folders under it (its local modules) are not scanned again |
| A CloudFormation template in JSON or YAML (CDK's `cdk.out/<Stack>.template.json` included) | One stack per template |
| A Pulumi stack export (`pulumi stack export > f.json`) | One stack |

It skips hidden folders, `modules/`, `node_modules/`, `vendor/`, Terraform
and Terragrunt caches and its own report folder. Kubernetes YAML and
CloudCostTree's own YAML/JSON are not picked up (any YAML file could look
like one): add those by hand. Each stack is named after its folder (or
template file); when two would share a name, each takes as many parent
folders as it needs to be told apart (`dev-storage`, `prod-storage`).
`env` is read from the folder names (`prod`/`production`/`prd`,
`staging`/`stage`/`stg`, `dev`, `qa`, `test`, `uat`, `sandbox`) and marked
"check it". It refuses to replace an existing org file unless you pass
`--force`.

Every key the file accepts:

| Key | Where | Meaning |
|---|---|---|
| `version` | top level | Always `1` |
| `name` | top level | The report's title |
| `snapshots_dir` | top level | Folder of saved snapshots (`*.json`), relative to the org file. Needed to name a snapshot instead of giving its path |
| `teams.<team>.budget` | top level | That team's monthly budget (USD) |
| `teams.<team>.slack_webhook_env` | top level | The **name** of the environment variable that holds that team's Slack webhook URL, for `--notify slack` (never the URL itself) |
| `teams.<team>.tag_value` | top level | For `--reconcile`: the value of the cost-allocation tag that marks this team's resources, when it isn't the team's name |
| `slack_webhook_env` | top level | Same as the team key, for the organization's summary message |
| `report_url` | top level | Where you publish `index.html`; the Slack messages link to it ("Full report") |
| `reconcile.tag` | top level | The cost-allocation tag key whose value names the team (e.g. `team`), for `--reconcile` per team |
| `name` | stack | Unique stack name |
| `path` | stack | Estimate the stack now. A **folder** for Terraform, Terragrunt or Atmos; the **file** itself for CloudFormation (JSON or YAML; a CDK app's `cdk.out/<Stack>.template.json`), a Pulumi stack export, Kubernetes YAML or CloudCostTree's own YAML/JSON |
| `snapshot` | stack | Read a saved snapshot instead: a `.json` path, or a name. A name means `snapshots_dir/<name>.json`, or the newest file in `snapshots_dir` saved under that name |
| `team`, `account`, `env` | stack | How the stack is grouped. Write `account` in quotes so the leading zeros stay |
| `budget` | stack | The stack's own monthly budget (USD) |
| `usage` | stack, `path` only | A [usage file](#real-usage-volume---usage-file) with real request/GB volumes (same as `--usage`) |
| `params` | stack, `path` only | CloudFormation parameters file (same as `-params`) |

Exactly one of `path` or `snapshot` per stack. The same snapshot file
can't be listed under two stacks.

How the numbers are built:

- **Every figure comes from the same estimate as a single-stack run.** A
  path stack's total and potential savings are exactly what `analyze`
  prints for that path. The report adds them up; it never prices anything
  on its own.
- **Several stacks are estimated at once** (4 by default, `--jobs`), each
  in its own process, with the same results as one at a time. Stacks in
  the same folder, or one inside the other (a file and its folder, a
  Terragrunt root and its units), never run at the same time, since
  Terraform writes its plan there. If your Terragrunt units
  read each other's outputs (`dependency` blocks), use `--jobs 1` so a
  unit isn't planned while another one reads it.
- **A stack that fails never counts as $0.** Its row shows the error, it
  is left out of every total (which then reads "≥"), and the rest of the
  report is still written. When a team's or stack's total is only a
  minimum (a failed stack, an unpriced resource, part of a template left
  out, an old snapshot) and
  what is known is under its budget, the budget check reads
  *incomplete*, never under budget.
- **Unpriced resources and old snapshots are disclosed.** A resource with
  no price for its configuration is left out of the totals and counted in
  its stack's row. Snapshots saved by an earlier version didn't record that
  or their individual recommendations: they are flagged, their potential
  savings still count. Re-save them to get both.
- **Snapshots are dated.** Each row shows its snapshot's age; older than
  `--max-snapshot-age` (default 14 days) is flagged as stale. Snapshot
  files in `snapshots_dir` that no stack points at are listed, not summed
  (their owner would be a guess), and two stacks can't count the same
  snapshot file.
- **A single run's warnings stay with their stack.** A path stack
  estimated without AWS credentials (a credential-free preview of the
  plan), or one that prices a Lambda, SQS queue or other usage-billed
  resource from an assumed monthly volume, is marked in its row and
  counted in the summary. Give the stack a `usage:` file for real volumes.
  A stack whose `data` lookups were answered with stand-in values is marked
  too, and `stand_in_data` (JSON and CSV) names them. So is one whose
  template has SAM resources that aren't priced: `sam_not_priced`; or
  `Fn::ForEach` loops over something known only at the deploy:
  `loops_not_priced`. Both make the totals a minimum. `notes` has what a
  single run says about the stack's `usage:` and `params:` files: a
  misspelled field, an entry for a resource that isn't there, a parameter
  with `UsePreviousValue`. A price override that discounts nothing in any
  stack is in the report's own notes.
- **Potential savings counts each saving once** (the same de-duplicated
  total `analyze` shows). The top-savings list ranks individual
  recommendations, which can overlap, so it doesn't add up to that total.
- **Paths in the report are relative to the org file**, so a published
  report doesn't carry the folders of the machine that built it.
- **Errors stay readable.** When Terraform or Terragrunt fails, the
  stack's row shows one line: what failed and the first error, for example
  `terraform init failed: Error accessing remote module registry`. The
  full log is in the JSON (`error`) and under "Full error" in the HTML.

### Sharing the report

`index.html` is one self-contained file: styles and charts are inside it,
with no scripts, fonts or links to anything online. It opens offline, prints
cleanly (light or dark, following the system), and can be mailed, attached
to a ticket or published as is. At the top it has a **Download this report
(HTML)** link, which saves it as `<org-name>-org-report-<date>.html`. In the
report folder there is also a **Download the data (JSON)** link to
`org-report.json`. On a published page (GitHub Pages, S3) both links download
the file.

`--export html:<path>` writes only the HTML file, wherever you want it. In
VS Code, "Save report…" does the same through a Save dialog, as HTML, JSON,
CSV or Markdown (the file type you pick).

| Flag | Meaning |
|---|---|
| `--out <dir>` | Where to write `index.html` + `org-report.json` (default `cloudcosttree-org-report/` next to the org file) |
| `--export <format>[:path]` | Write only `json`, `html`, `md` or `csv` (one row per stack); without a path, to stdout |
| `--group-by-tag <key>` | Also total cost by this tag's value across every stack (`(untagged)` when missing) |
| `--top <n>` | How many savings to list (default 10) |
| `--max-snapshot-age <days>` | Flag older snapshots as stale (default 14, `0` = never) |
| `--fail-on-over-budget` | Exit 2 when a team or stack is over its budget |
| `--strict` | Exit 2 when any stack could not be estimated |
| `--jobs <n>` | Estimate up to `n` path stacks at once (default 4, `1` = one after another) |
| `--store <folder \| s3://bucket/prefix>` | Keep each report there and show the [month-over-month trend](#month-over-month---store) |
| `--reconcile` | Compare each team and account with what AWS billed ([billed vs estimate](#billed-vs-estimate---reconcile)) |
| `--reconcile-days <n>` | Lookback window for `--reconcile` (default 30, 1 to 365) |
| `--notify slack` | Post one [Slack message](#slack-message-per-team---notify-slack) per team, plus the organization's summary |
| `--check` | Only check the org file and every stack's path, files and snapshot, plus the price catalog; writes nothing, exit 1 listing every problem |
| `-prices <path>`, `--price-overrides <path>` | Same as for `analyze` |

Exit status: `0` report written (even with failed stacks) or `--check`
found nothing, `1` usage or org-file error or a problem `--check` found,
`2` `--strict`/`--fail-on-over-budget` tripped, `3` needs CloudCostTree
Roots.

### Month over month (`--store`)

`--store <folder>` or `--store s3://your-bucket/prefix` keeps every report
in **your** folder or bucket (as `<org-name>/<time>.json`, the same
`org-report.json`), and each run compares itself with the reports kept
before:

- the total for each of the last 12 months plus this one (each month is
  that month's latest report), with the change from month to month;
- the change since the previous month and since the last report;
- each team's change against the previous month: a team with no stack
  this month, a new team, or a team that couldn't be estimated one of
  the two months is said in words, never shown as a $0 change.

A month whose report left costs out (a failed stack, an unpriced
resource, an old snapshot) is marked *incomplete*: part of its change can
be what was left out. Files in the store that aren't reports of this org
(another org file, an unreadable file, a newer CloudCostTree's) are
skipped and listed. Without `--store` the report has no trend and says
so. `--check` only reads the store, to confirm it can.

An S3 store uses your usual AWS credentials (`AWS_PROFILE`, environment
variables, a CI role) and finds the bucket's region by itself. They need
`s3:ListBucket` on the bucket and `s3:GetObject` + `s3:PutObject` on the
prefix:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    { "Effect": "Allow", "Action": "s3:ListBucket", "Resource": "arn:aws:s3:::your-bucket",
      "Condition": { "StringLike": { "s3:prefix": "cloudcosttree/*" } } },
    { "Effect": "Allow", "Action": ["s3:GetObject", "s3:PutObject"], "Resource": "arn:aws:s3:::your-bucket/cloudcosttree/*" }
  ]
}
```

The store is checked before anything is estimated, so a wrong bucket or a
missing permission fails in seconds, saying which permission is missing.
If the report was written but couldn't be kept, the run exits 1 so a
scheduled job doesn't silently lose its history.

### Billed vs estimate (`--reconcile`)

`--reconcile` reads what AWS actually billed over the last 30 days
(`--reconcile-days`) from Cost Explorer, with your credentials and
read-only (`ce:GetCostAndUsage`), scales it to a month and puts it next to
the estimate:

- **per account**, for every stack whose `account` is a 12-digit AWS
  account ID;
- **per team**, when the org file says which cost-allocation tag names
  the team (`reconcile: { tag: team }`; a team's `tag_value` overrides
  its name). Spend under a tag value no team uses, and spend without the
  tag, are listed too.

Each row is *on track* (within max($1, 3%)), *billed more than estimated*
or *billed less than estimated*. What can't be compared is said, never
counted as $0: a team or account whose stacks all failed, a tag value
with no spend, or an account missing from Cost Explorer's answer when
that answer has only the credentials' own account (a member account's
credentials only see their own account, and a management account's
linked accounts with no spend look the same; use the management, or
payer, account's credentials to tell them apart). The estimate is list price from
each stack's IaC and the bill is after credits and discounts, and
resources made by hand, data transfer and support are billed but never in
any stack, so the difference is where to look, not an error. A tag only
shows up in Cost Explorer after it is activated as a cost-allocation tag
(Billing → Cost allocation tags), and only from then on; the report says
so when no spend carries it. Each run makes 2 Cost Explorer requests, which
AWS charges at $0.01 each.

```yaml
reconcile:
  tag: team
teams:
  payments: { budget: 1500 }
  search: { budget: 1200, tag_value: search-team }
```

### Slack message per team (`--notify slack`)

After the report is written, `--notify slack` posts one message to each
team that has a webhook: its cost, budget, change since last month (with
`--store`), billed vs estimate (with `--reconcile`), its stacks (a failed
one with its reason) and its three biggest savings. With
`slack_webhook_env` at the top, the organization gets a summary too.
`report_url` adds a "Full report" link.

The org file holds only the **names** of the environment variables; the
webhook URLs stay in your CI secrets (an org file with a URL in it is
refused, without repeating the URL). A post that fails is a warning and
never changes the exit status; a team whose variable isn't set is
skipped and named. `--check` lists which variables are set, without their
values.

```yaml
slack_webhook_env: SLACK_ORG          # the organization's summary
report_url: https://costs.example.internal/
teams:
  payments: { budget: 1500, slack_webhook_env: SLACK_PAYMENTS }
```

```sh
SLACK_ORG=... SLACK_PAYMENTS=... cloudcosttree org report cloudcosttree-org.yaml --notify slack
```

Create the webhooks in your own Slack workspace (api.slack.com/apps → an
app → Incoming Webhooks → one per channel).

### Every week in GitHub Actions

The [GitHub Action](#github-action) runs the report when you give it
`org-file`, and puts its Markdown in the run's Step Summary.
[`examples/org-report/weekly-org-report.yml`](examples/org-report/weekly-org-report.yml)
is a complete workflow: every Monday it estimates every stack, keeps the
report in your bucket, compares it with the bill and posts to Slack, with
AWS credentials from OpenID Connect (no stored keys) and the webhooks
and license key from secrets. Then it uploads the report folder as an
artifact; publish it wherever your team can open it and put that address
in `report_url`.

```yaml
- uses: rulssss/cloudcosttree@v1
  env:
    SLACK_PAYMENTS: ${{ secrets.SLACK_PAYMENTS }}
  with:
    org-file: cloudcosttree-org.yaml
    org-store: s3://your-bucket/cloudcosttree
    org-reconcile: "true"
    org-notify: slack
    license-key: ${{ secrets.CLOUDCOSTTREE_LICENSE_KEY }}
```

| Input | Meaning |
|---|---|
| `org-file` | The org file; setting it runs `org report` instead of analyzing `infra-path` |
| `org-out` | Where to write `index.html` + `org-report.json` (default next to the org file); also the `org-report-dir` output |
| `org-store` | `--store` |
| `org-reconcile`, `org-reconcile-days` | `"true"` for `--reconcile`, and its window |
| `org-notify` | `slack` for `--notify slack` |
| `org-fail-on-over-budget` | `"true"` fails the step when a team or stack is over its budget |

### On every pull request: cost by team (`org diff`)

`org report` shows where the organization stands; `org diff` shows what
one pull request does to it. Give it the base branch's checkout and the
pull request's, side by side as a CI job checks them out:

```sh
cloudcosttree org diff current/cloudcosttree-org.yaml --base base --head current \
  --export md:comment.md --fail-on-team-budget
```

It writes one comment grouped by team, for monorepos where a change can
touch several teams' stacks at once:

- **Which stacks changed.** A stack counts as changed when a file its
  estimate reads differs between the two checkouts: everything under its
  `path` (the whole folder when the path names a `.tf` or `.hcl` file),
  its `usage` and `params` files, the local modules it sources (`./x`,
  `../modules/y`, Terragrunt's `../modules//vpc`, followed from module to
  module), the files it reads by name (`file()`, `templatefile()` and the
  other file functions, with `${path.module}` resolved; Terragrunt's
  `include` paths, `read_terragrunt_config()`, `dependency` `config_path`
  and `find_in_parent_folders("env.yaml")`) and Terragrunt's `*.hcl` files
  in the folders above it. Symlinks are followed; the provider lock file
  is left out (a version pin doesn't change a list price). A stack whose
  entry in the org file changed (path, team, account, env, usage) counts
  too, and so does a reference that can't be followed (built from a
  variable or a function, or outside the checkout): estimating a stack
  for nothing only costs time, skipping one that changed would hide its
  cost. Only changed stacks
  are estimated, on both sides. `--all-stacks` skips the comparison and
  estimates every stack.
- **Per stack:** before, after and the difference; a new stack, a removed
  one, and one that moved to another team are labeled as such. A stack
  that couldn't be estimated on either side says so with its reason and
  is never counted as $0.
- **Per team:** the difference, and the team's total before and after
  against its `budget` from the org file ("goes over budget", "over
  budget, as before", "within budget (47%)"). The total adds the team's
  stacks the change doesn't touch: estimated now, or, with `--store`, read
  from the latest report `org report --store` kept there (faster; the
  comment says which date). When a stack can't be estimated, the total is
  marked incomplete instead of guessed.
- **Who to tell:** each team's owners are @-mentioned. They come from
  `github` in the org file, or, without it, from the repository's
  `CODEOWNERS` (`.github/`, the root or `docs/`; the last matching rule
  for the stack's folder wins). A team that loses a stack (removed, or
  moved to another team) is mentioned too. `--no-mentions` writes them as
  code so nobody is notified (the JSON's `mentions` is then `false`).

```yaml
teams:
  payments: { budget: 1500, github: "@acme/payments" }
  search: { budget: 1200 }        # owners from CODEOWNERS
```

`--fail-on-team-budget` exits 2 when the change adds to the cost of a
team that is over its budget afterwards; a change that lowers the cost of
a team that was already over passes. `--export json` writes the same data
for your own tooling (`schema_version` 1).

In GitHub Actions, give the [Action](#github-action) `org-file` and
`baseline-path` (the base branch's checkout) and it runs `org diff` and
posts the comment on the pull request. Each run updates its own comment
(found by a hidden marker), so it sits next to the per-stack `diff`
comment without either overwriting the other.
[`examples/org-report/org-diff-pr.yml`](examples/org-report/org-diff-pr.yml)
is a complete workflow.

| Input | Meaning |
|---|---|
| `org-file` + `baseline-path` | The pull request's org file and the base branch's checkout folder; together they run `org diff` |
| `org-head` | The folder the pull request is checked out in (required; `.` for the workspace root) |
| `org-store` | `--store` |
| `org-fail-on-team-budget` | `"true"` fails the check like `--fail-on-team-budget` |
| `org-mentions` | `"false"` for `--no-mentions` |

The MCP server and the VS Code extension don't run `org diff`: it
compares two checkouts, which is a CI job's work.

### In CI, from each team's snapshots

In CI, every team keeps saving its own snapshot and the platform team
builds the report from the synced folder, with the AWS credentials the
pipeline already has (no extra tokens):

```sh
# in each team's pipeline
cloudcosttree history save "$STACK" ./infra
cloudcosttree history export "$STACK" "snapshots/$STACK.json"
aws s3 cp "snapshots/$STACK.json" "s3://your-bucket/cloudcosttree/snapshots/"

# in the platform team's scheduled job
aws s3 sync s3://your-bucket/cloudcosttree/snapshots/ snapshots/
cloudcosttree org report cloudcosttree-org.yaml --out site/costs
```

Assistants get the same report through the [MCP server](#ai-assistants-mcp-server)'s
`org_report` tool ("how much does each team spend?", "who is over budget?").
The tool estimates the org file as it is now, without `--store`,
`--reconcile` or `--notify`, so asking never adds to your history, reads
your bill or posts anything.

On the open-source/Free plan, `org init`, `org report` (with or
without `--check`) and `org diff` print what they are and exit 3.
Grouping one stack's cost changes by tag stays free:
`history compare <before> <after> --group-by-tag team` (see [Cost
allocation by tag](#cost-allocation-by-tag)).

## Exports

`--export <format>[:path]` on `tree`/`analyze`/`diff` (omit `:path` to
print to stdout, pipeable): `md`, `csv`, `json`, `html`, `pr-comment`
(GitHub-flavored, what `ci diff` posts to a PR), or `slack` (Slack Block
Kit JSON). Unlimited on both tiers.

`slack:<path>` writes the Block Kit payload to a local file, same as any
other format, handy for previewing the message before wiring it up for
real. `slack:<https://hooks.slack.com/services/...>` (anything starting
with `http://`/`https://`) instead **POSTs it directly** to that Slack
Incoming Webhook: no account, no OAuth app, nothing hosted by us in the
loop: the webhook URL is created entirely inside your own Slack workspace
and typically lives as a CI secret (`$SLACK_WEBHOOK_URL` above). Works
identically on every command that already supports `--export`
(`tree`/`analyze`/`diff`, `history save`/`list`/`compare`, `ci
report`/`check`/`diff`): pair it with `history compare
--fail-on-drift-pct` (cost drift) or `ci check` (policy violations) to
turn an actionable event into a Slack message instead of a passive digest
nobody reads. When a post fails, the error says what Slack answered, never
the webhook URL, so the URL doesn't end up in CI logs.

## CI/CD

See [CI.md](CI.md) for the full guide: GitHub Actions, GitLab CI, Azure
Pipelines, and Bitbucket Pipelines, JSON/Markdown/text output, and PR
annotations; and the Terraform automation tools that already plan with real
credentials:

- **Atlantis**: a workflow step after `show` runs
  `cloudcosttree ci diff "$SHOWFILE" -format text`, and the cost of the
  change appears in Atlantis' own PR comment, next to the plan (one
  section per Atlantis project). A cap
  (`-max-monthly-cost`) exceeded fails the plan, and Atlantis then refuses
  `atlantis apply`. Any non-zero exit fails it: exit 1 (a failed run, or
  warn-only Roots policy violations) too, see
  [CI.md](CI.md#exit-1-in-atlantis-and-spacelift). Tested live with
  Atlantis v0.50.0; see `examples/atlantis/`.
- **Spacelift**: an `after_plan` hook prices `spacelift.plan` and writes
  the report where a plan policy reads it
  (`cloudcosttree.custom.spacelift.json`). Written from Spacelift's docs,
  not tested on a live account; see `examples/spacelift/`.
- **env0 and Scalr**: what their docs allow, in
  [CI.md](CI.md#env0-and-scalr) (not tested live).

`-format text` (on `ci report`/`check`/`diff`/`comment`) prints a few plain
lines: totals, one `+`/`!`/`-` line per added/modified/removed resource,
and one `BLOCKED`/`WARNING` line per cap or violation, for output shown as
preformatted text, like Atlantis' comment, where Markdown would show raw.

### GitHub Action

A ready-to-use composite action lives at the root of the public
[`rulssss/cloudcosttree`](https://github.com/rulssss/cloudcosttree) repo
([`action.yml`](action.yml)) and is listed on the
[GitHub Marketplace](https://github.com/marketplace/actions/cloudcosttree).
It downloads a prebuilt `cloudcosttree` binary + price catalog from that
repo's Releases and runs `cloudcosttree ci report|check|diff` against your
infrastructure — it never builds from, exposes, or depends on the private
source. With `org-file` it runs the
[organization report](#every-week-in-github-actions) instead (Roots).

Using it is optional — the
[example workflows](.github/workflows/cloudcosttree.yml) call it, but you
can also install the CLI by hand (see [CI.md](CI.md)). Pin `@v1` for the
current major (moves forward automatically on compatible updates), an exact
version such as `@v1.2.0`, or `@main` to track the latest. The Marketplace's
"Use latest version" button gives the newest CLI release tag (`@v0.X.Y`),
which is also an exact pin.

```yaml
name: CloudCostTree
on:
  pull_request:
    paths: ["**.tf", "**.tfvars", "infra/**"]
permissions:
  contents: read
  pull-requests: write   # to post/update the PR comment and suggested changes
jobs:
  cost:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: rulssss/cloudcosttree@v1
        with:
          infra-path: ./infra
```

**Inputs** (all optional except `infra-path`):

| Input | Default | Description |
|---|---|---|
| `infra-path` | — | **Required.** Path to the infrastructure to analyze (Terraform root, `.tfstate`, CloudFormation template, Pulumi stack export). In `diff` mode this is the current/PR-branch side. |
| `baseline-path` | `""` | Baseline infra to compare `infra-path` against. Setting it switches the default mode to `diff`. |
| `policies-path` | `""` | Path to `policies.yaml`. Falls back to `./policies.yaml`, then `~/.cloudcosttree/policies.yaml`, same as the CLI. |
| `mode` | `""` | `report` (never fails the build), `check` (fails on blocking policy violations and budget caps), or `diff` (report + check against a baseline). Defaults to `diff` when `baseline-path` is set, otherwise `check` when `max-monthly-cost` is set, otherwise `report`. |
| `comment-on-pr` | `"true"` | Post (or update) the analysis as a PR comment on `pull_request` events. |
| `suggest-savings` | `"false"` | `"true"` also leaves each saving that is safe to apply as a [suggested change](#savings-as-suggested-changes) on its line of the pull request. |
| `max-monthly-cost` | `""` | Budget cap on the total, in dollars (e.g. `"3000"`): fails the build when the monthly total is over it. **Every plan.** Without `baseline-path` it switches the default mode to `check` so the cap can fail the build. |
| `max-monthly-increase` | `""` | Budget cap per change: `"200"` (dollars) or `"15%"` (of the baseline). Needs `baseline-path` (`diff` mode); ignored with a warning otherwise. **Roots.** |
| `fail-on-blocking` | `"true"` | Fail the step on a blocking (`error`/`deny`) policy violation (exit code 2). Non-blocking `warn` violations (exit code 1) never fail the step. |
| `release-version` | `latest` | Which `cloudcosttree` release tag to download the binary + price catalog from. |
| `terraform-version` | `1.9.8` | Terraform version to install when `infra-path` needs a live `terraform plan` and the runner has neither `terraform` nor `tofu` on `PATH`. Ignored if either is already installed (e.g. via `hashicorp/setup-terraform` or `opentofu/setup-opentofu`), or when `tofu-version` is set. |
| `tofu-version` | `""` | OpenTofu version (e.g. `1.13.11`) to plan `.tf`/`.tofu` inputs with instead of Terraform: installed from the OpenTofu GitHub release, checksum-verified, unless `tofu` is already on `PATH`, and used for the action's own analysis (`CLOUDCOSTTREE_TF_BINARY=tofu` is set inside the action only; your job's later steps are not changed). See [OpenTofu](#opentofu). |
| `license-key` | `""` | CloudCostTree Roots license key (pass a GitHub secret, never a literal value). Confirmed live on every run, no local state, no per-machine activation seat consumed. Omit to run as Free. |
| `github-token` | `${{ github.token }}` | Token used to download the release asset and post the PR comment. |

**Outputs:**

| Output | Description |
|---|---|
| `exit-code` | `cloudcosttree`'s own exit code: `0` clean, `1` non-blocking violations only, `2` a blocking violation. |
| `violations-found` | `"true"` when `exit-code` is non-zero (any violation, blocking or not). |

See [CI.md](CI.md#using-the-cloudcosttree-action-directly) for a `diff`-mode
example and for branching a downstream step on the outputs.

### Savings as suggested changes

With `suggest-savings: "true"` (or `-suggest` on any `ci` command), each
saving that [`--optimize`](#optimize) would apply on its own becomes a GitHub
suggested change on the exact lines, with its dollars per month. Whoever
reviews the pull request accepts it with one click, without installing
anything. On every plan.

- **What is suggested**: only changes that are safe to apply. The ones held
  for you to confirm (Graviton, Multi-AZ, io2) stay in the normal comment, and
  removing a resource is never suggested.
- **Where**: GitHub only takes suggestions on lines the pull request's diff
  shows. Savings anywhere else stay in the normal comment. So do values that
  come from a variable or a `count`/`for_each` resource, and files that differ
  from the pull request's own (the default checkout merges the base branch
  in; `ref: ${{ github.event.pull_request.head.sha }}` avoids that).
- **How many**: up to 10 open per pull request, largest saving first, in one
  review.
- **On the next push**: a suggestion is never repeated, so one you dismissed
  stays dismissed. A new amount edits it, and one that no longer applies is
  deleted unless somebody replied.
- **Input**: Terraform, Terragrunt or Atmos source. A plan JSON or a state has
  no lines to change.
- **Forks**: GitHub gives those pull requests a read-only token, so the run
  prints a warning and nothing is suggested. It never fails the build.

The dedicated `ci` command group (`report` never fails the build;
`check`/`diff` fail on a blocking policy violation; `comment` posts the
same report straight to the PR/MR on GitHub, GitLab, Azure Repos, or
Bitbucket — see [CI.md](CI.md)'s `ci comment` section) is unlimited on
every plan, with no run quota. With CloudCostTree Roots, a `license-key`
input turns on policy enforcement and the AWS-reading features in CI; the
key is confirmed live on every run and no per-machine activation seat is
spent doing this, unlike the normal desktop `license activate` flow.

## IAM policy generator

```
cloudcosttree iam ./infra/                          # Terraform directory (static scan, no init/plan/credentials)
cloudcosttree iam ./infra/ --plan plan.json          # + a real terraform show -json plan for precise per-resource actions
cloudcosttree iam ./infra/ --state terraform.tfstate # + an already-deployed state for the exact ARNs (Roots)
cloudcosttree iam ./infra/ --output json -o policy.json
cloudcosttree iam ./infra/ --output json -o policy.json --split  # over IAM's size limit: policy-1.json, policy-2.json, ...
cloudcosttree iam ./infra/ --account-id 111122223333 --region us-east-1  # fill the account/region ARN segments (Roots)
cloudcosttree iam template.yaml                      # CloudFormation or SAM (JSON or YAML)
cloudcosttree iam pulumi-export.json                 # `pulumi stack export > pulumi-export.json`
cloudcosttree iam ./infra/ --used-by arn:aws:iam::111122223333:role/deployer  # compare with what a role has and used (Roots)
```

Answers a different question than the rest of this tool: not "what will
this cost" but "what IAM permissions does deploying this actually need" —
the least-privilege policy for a deployer role, worked out from the same
Terraform/CloudFormation/Pulumi input, without ever contacting AWS (only
[`--used-by`](#comparing-with-a-role-that-already-deploys---used-by-roots)
does).
Terragrunt/Atmos aren't scanned separately: both resolve to a real
Terraform module directory, so pointing this at that resolved directory is
enough.

A plain directory scan (no `--plan`) can't tell create from update from
delete, so it grants a resource type's full CRUD action set; a real
Terraform plan (`--plan`, or a `terraform show -json` file passed directly)
narrows that to exactly the actions the actual planned change needs.
CloudFormation and Pulumi input are always scanned statically (a template
alone, or a stack export, carries no plan-level action detail the way a
Terraform plan does).

**`Resource` scoping (Roots):** the `Action` list is real and correctly
scoped to the specific IAM API calls each resource type needs, on both
tiers. On Free, `Resource` stays `"*"` (an `s3:DeleteBucket` grant works
against any bucket in the account, not just this one). On Roots, `Resource`
narrows to the real ARN each declared instance resolves to — every ARN
format is transcribed from the AWS Service Authorization Reference, never
guessed; a format that can't be confirmed there just stays `"*"` with a
labeled note rather than fabricated. A static scan (plain HCL, a
CloudFormation template, a bare Terraform plan) can resolve most of a
deployment's own declared names and dependency references, but not an
identifier AWS only assigns once a resource is actually created (an
`aws_instance`'s own instance id, for example) — those correctly narrow to
the resource *type* only (e.g. `arn:aws:ec2:us-east-1:111122223333:instance/*`,
still strictly narrower than a bare `*`) until scanned again against a real,
already-deployed state: `--state <path>` (or a Pulumi stack export) reads
an applied `terraform.tfstate`/`terraform show -json` and resolves the
exact ARN for every resource that carries one. `--account-id`/`--region`
fill the account/region segments of every scoped ARN when a static scan
can't otherwise know them; a scanned resource's own known region always
wins over `--region`. Across all 1702 mapped resource types, 88.4% get a
real ARN or type-scoped narrowing today; the remainder are resources with
literally no static or resource-level identity to scope to (an
`aws_iam_policy_attachment`'s real target varies per instance; a handful
of services expose no per-resource ARN at all) and correctly stay `"*"`.

A generated policy also ends with one trailing `{"Resource": "*"}`
statement that no input ever tightens — separate from resource scoping,
many AWS actions don't support resource-level permissions *at all*: the
read/enumeration calls (`ec2:DescribeInstances`, `ec2:DescribeVolumes`,
`logs:DescribeLogGroups`, `elasticache:DescribeCacheClusters`, …), plus a
few like `ec2:RunInstances` that IAM only accepts with `"*"`, or
`ec2:CreateTags`/`iam:PassRole` whose target (a not-yet-created resource,
a role ARN not declared in the tree) can't be resolved from a static
scan. `iam` groups every such action into this one statement; the
scopable actions sit in the specific statements above it.
`--state`/`--account-id`/`--region` don't touch it — re-running against a
deployed `terraform.tfstate` resolves the type-only ARNs (above) but
never these. When any `Resource` isn't a full per-instance ARN, the text
report prints an **ARN scoping notes** block (and `-o policy.json` also
writes a sibling `policy.scope-notes.txt`) saying, per resource, which of
the three cases it is and whether a `--state` rescan would tighten it.

`iam:PassRole` for an EC2 instance is only included when the instance
gets a role: an `iam_instance_profile` (or `IamInstanceProfile` /
`iamInstanceProfile`) or a launch template that carries one. AWS asks
for PassRole only to launch an instance with a role, so a stack whose
instances have none doesn't get it. When the profile or the template is in
the same configuration (or, with `--plan`, already deployed by it), `iam`
follows it to its role; one it can't find may carry any role, so the
permission stays. It also stays when a file can't be read.

The same goes for everything that launches instances: launch templates and
configurations, Auto Scaling groups, EC2 and Spot Fleets, Spot Instance
requests and Image Builder. An Auto Scaling group with a launch template also
gets `ec2:RunInstances`, and `ec2:CreateTags` when the template tags what it
launches, on every create and update: AWS makes a trial launch each time.

Every other resource type that takes a role follows the same rule, about 240
of them: Lambda, ECS, EKS, Glue, Step Functions, EventBridge, API Gateway,
Cognito, Firehose, CodeBuild, SageMaker, and so on. `iam:PassRole` comes with
the argument that holds the role (`role`, `task_role_arn`, API Gateway's
`credentials`, ...), wherever it is in the resource and in every input format,
so an ECS task definition with no roles doesn't get it. That includes a Batch
job definition's JSON and an RDS option group's `IAM_ROLE_ARN` setting. An update gets it too,
whatever changed, when the update call takes the role: most of them send it
again each time.

A function brings the actions of where its code is: `s3:GetObject` with
`s3_bucket`, `ecr:BatchGetImage` and `ecr:GetDownloadUrlForLayer` with
`image_uri`, `lambda:GetLayerVersion` with `layers`; with `--plan`, only when the code or the layers
change. `publish = true` brings `lambda:PublishVersion` to every update. A
role's update brings
the actions of the policies, the permissions boundary and the description it
declares. On Roots, an action on another service's resource is limited to that
one: the bucket or the repository the configuration names, or that kind of
resource when it doesn't name it.

A CloudFormation or SAM template also gets the actions of what CloudFormation
puts inside a resource: a rule's `Targets`, a bucket's
`NotificationConfiguration`, an alias's provisioned concurrency and the
deployments of its `UpdatePolicy`. An `AWS::Lambda::Version` or an
`AWS::StepFunctions::StateMachineVersion` brings its actions to its function
or state machine, which has to be in the same template.

A SAM template (`AWS::Serverless::*`) is read as the resources AWS makes of
it, so the policy covers them all: the role of each function and state
machine, with its policy templates (`DynamoDBCrudPolicy`...), managed policies
and `Policies`, and the roles, permissions, rules, subscriptions, queues,
aliases, CodeDeploy groups, function URLs, custom domains and usage plans that
come with the events and the settings. Those policies are in the review of the
declared policies too. A switch whose value only the deploy knows
(`Enabled: !Ref Deploy`) counts as on. The types that aren't read
(`Application`, `Connector`, `GraphQLApi`, `WebSocketApi`, `WebFunction`,
`CapacityProvider`, `MicrovmImage`, `NetworkConnector`) are listed as
unmapped, `Connectors` inside a resource included. What `sam deploy` itself
needs to upload the code to its bucket isn't in the policy.

On Roots, `iam:PassRole` is limited to the roles those arguments name: a
literal ARN or name, even if the configuration doesn't declare that role, and
a reference to an `aws_iam_role` (or, in CloudFormation, an `AWS::IAM::Role`)
of the same configuration. When a role can't be read (a variable, a data
source, one inside an instance profile of another configuration), it covers the roles the
configuration declares, with a note. A plan doesn't show a job definition's
JSON while one of its values is unknown, and a note says so. Not covered yet:
the roles in an SSM document, a Service Catalog constraint or an AWS Config
remediation.

The same goes for other calls the provider makes only for one setting:
they're included when the resource declares it. On `aws_instance`,
`ec2:ModifyVolume` comes with a `root_block_device`,
`ec2:ModifyInstanceMetadataOptions` with `metadata_options`, and so on;
stopping and starting it, which changing the instance type needs, is
always included. On `aws_db_instance`, creating a replica, restoring a
snapshot and restoring to a point in time each bring their own action, and
so does `blue_green_update`. With `--plan`, an update gets only the actions
of the settings that change: a tag change on an instance with a profile
doesn't bring `iam:PassRole`. Removing a setting from the code can need
its action one last time (promoting a replica, detaching a profile): run
`iam` with `--plan` for that change, since a plan shows the old value too.
A deployed state lists settings nobody wrote (every instance has
`metadata_options`), so `--state` without `--plan` includes the actions of
those too; add `--plan` for the tightest policy.

`--state` matches each deployed resource to the code by its Terraform
address, module path and `moved` blocks included, so a resource that isn't deployed yet keeps
its own scope and doesn't get the ARN of a deployed one with the same type
and name. A state alone doesn't say whether the next apply adds a
`count`/`for_each` instance or replaces one, so a note asks for `--plan`
there. With both, the new resource and the one being deleted are scoped
separately.

The RDS family follows the same rule for roles and Aurora. `iam:PassRole`
comes with `monitoring_role_arn`, `domain_iam_role_name`, `s3_import` or a
cluster's `iam_roles` (with `rds:AddRoleToDBCluster` and
`rds:RemoveRoleFromDBCluster`), RDS Custom's `custom_iam_instance_profile`,
and with a DB proxy, an export task and the
role associations, which always take a role. The Data API's
`rds:EnableHttpEndpoint`, `rds:PromoteReadReplicaDBCluster` and
`rds:RemoveFromGlobalCluster` come with the settings that need them.

With `--plan`, a resource created with tags (its own or the provider's
`default_tags`) also gets its tag action (`rds:AddTagsToResource`,
`ec2:CreateTags`, ...), which AWS checks on the create itself.

Some creates make a second call, and the policy includes it: a new
`aws_security_group` revokes the allow-all egress rule AWS gives it and then
adds its own rules, `aws_vpc` and `aws_subnet` set their DNS and public IP
options, `aws_lb` and `aws_lb_target_group` set their attributes, and an RDS
parameter group sets its parameters. When the call depends on a setting, it
comes with that setting: `logs:PutRetentionPolicy` with a log group's
`retention_in_days`, `kms:EnableKeyRotation` with `enable_key_rotation`,
`ec2:CreateRoute` with a route table's own `route` blocks,
`dynamodb:UpdateTimeToLive` with a table's `ttl`. About 200 resource types
make such a call; they were found by following every type's Create function
in the source of the AWS provider v6.75. Deleting a
security group or a subnet also needs `ec2:DescribeNetworkInterfaces`, which
the provider calls first. When the configuration also has something that
leaves network interfaces behind (a Lambda function in the VPC, RDS, DMS,
Comprehend, QuickSight), it also gets `ec2:DetachNetworkInterface` and
`ec2:DeleteNetworkInterface`: the provider removes them itself.

A DynamoDB table with replicas (`replica`, `aws_dynamodb_table_replica` or an
`AWS::DynamoDB::GlobalTable`) gets what AWS checks in the other regions:
`dynamodb:CreateTableReplica`, reading and writing items, and
`dynamodb:DeleteTableReplica` to remove one. On Roots its ARN covers every
region. The first global table of an account also needs a service-linked role,
and `iam` prints a note about it.

An OpenSearch domain in a VPC needs a service-linked role the account may
not have yet. The policy doesn't grant creating it; `iam` prints the
one-time command instead.

Some actions are also authorized against a second resource the request
names: `ec2:CreateSecurityGroup` against the VPC, `ec2:CreateFlowLogs`
against the subnet it logs, an ENI's security-group change against each
new group. When that resource comes from a reference, which a static
scan can't resolve, the action goes to the `"*"` statement. A rule on a
custom EventBridge bus is scoped as `rule/<bus>/<name>`.

For the other create and update actions AWS's Service Authorization
Reference lists with several resource types, Roots allows the extra ones as
a type, on that action alone: `ec2:CreateNatGateway` gets `subnet/*` and
`elastic-ip/*` next to the NAT gateway's own ARN, and
`network-firewall:CreateFirewall` the firewall policies. Every such action
was reviewed against that reference, and a test fails when a new one isn't.
A resource another account can share (a subnet, a transit gateway, a log
destination) is allowed in any account.

Creating or modifying an RDS, Aurora, DocumentDB or Neptune instance, and
modifying a cluster, is also authorized against its parameter, option and
subnet groups. Roots adds those ARNs to these actions alone, not to
delete or tags: the group's name when it's a literal, `pg:*` when it's a
reference, `pg:default*` (AWS's default group) when it's left out, or `pg:*` in a
replica or a restore, which take their source's group. With
`blue_green_update`, the actions that touch the staging instance,
`rds:DeleteDBInstance` included, go to the `"*"` statement: AWS names that
instance itself and accepts only a wildcard. A note says so.

**Refresh reads:** Terraform's AWS provider reads more than a resource's
own Describe/Get on every refresh and before a delete: tags, versions,
related configuration (an S3 bucket alone reads its CORS, website,
logging, lifecycle, replication, encryption and Object Lock settings).
Each type's read permissions include those calls, taken from the source
code of the AWS provider v6.75 and translated to IAM actions with AWS's
Service Authorization Reference, which also covers the reads a real
deploy using only the generated policy was denied. Only metadata reads
of the type's own service are added, never data reads (`s3:GetObject`,
`dynamodb:GetItem`, `sqs:ReceiveMessage`, …). A few are reads the
provider makes only in some configurations (a role's inline policies);
a static scan can't tell, so they're included. The same source gives each
type's tag actions, adding and removing, so changing a resource's tags
in place works too (`ec2:DeleteTags`, `events:UntagResource`, …).
One action comes from a live deploy alone: `apigateway:TagResource`, which
creating an API Gateway v2 stage with tags needs. AWS's reference doesn't
list it and IAM Access Analyzer reports it as an action that doesn't exist,
but IAM accepts the policy and denies the deploy without it.

**Policy size:** IAM caps a managed policy at 6,144 characters and all of
a role's inline policies together at 10,240, not counting whitespace. A
large stack can generate more than that, so `iam` says so whenever the
policy is over 6,144, with how many managed policies it takes. `--split`
(with `--output json -o <file>`) writes them: `<file>-1.json`,
`<file>-2.json`, and so on, each under the limit, together granting
exactly what the single policy grants. A statement too large on its own is
cut by actions (or, for one action, by resources). A policy that already
fits is written as one file. A role takes 20 managed policies by default
(25 with a quota increase).

Review the output before attaching it to any real IAM identity, same as
you would any least-privilege tool's starting point.

**Privilege-escalation review:** a least-privilege deployer policy still
grants real permissions, and some of them are the building blocks of
documented IAM privilege-escalation techniques — `iam:PassRole` alongside a
compute action (`lambda:CreateFunction`, `ec2:RunInstances`,
`ec2:AssociateIamInstanceProfile`,
`glue:CreateDevEndpoint`, `cloudformation:CreateStack`, SageMaker,
CodeBuild), or a direct principal-mutation action (`iam:AttachRolePolicy`,
`iam:PutRolePolicy`, `iam:CreateAccessKey`, `iam:UpdateAssumeRolePolicy`,
…), or one that changes code already running with a role
(`lambda:UpdateFunctionCode`, an instance's user data). Whenever the generated `Action` set contains such a combination, `iam`
prints a **Privilege-escalation review** block naming the technique, the
exact actions, and which input resource pulled them in. It's appended to
the text report; for `--output json` the policy document stays a clean,
attachable `{Version, Statement}` (a `Warnings` key would fail `aws iam
create-policy` validation), so the review goes to stderr — and, when the
policy was written with `-o policy.json`, also to a sibling
`policy.privesc.txt` beside it, so a consumer that keeps only the file (the
VS Code extension's **Generate IAM Policy**, a CI step) still gets the
disclosure. The technique list is curated from public, citable catalogs —
[Rhino Security Labs' IAM privilege-escalation research](https://rhinosecuritylabs.com/aws/aws-privilege-escalation-methods-mitigation-part-1/)
and [NCC Group's PMapper](https://github.com/nccgroup/PMapper) — and every
action in it is cross-checked against this tool's own mapping table. This
is a safety disclosure, not a Roots feature: it runs identically on both
tiers. It's expected output for a deployer that manages IAM or hands roles
to compute — the point is that you attach such a policy knowing it, having
restricted who can assume the deployer identity (`Resource` narrowing
above helps here on Roots, but doesn't replace it — a privesc technique
lives in the `Action` combination, not the `Resource` scope).

### Comparing with a role that already deploys (`--used-by`, Roots)

```
cloudcosttree iam ./infra/ --used-by arn:aws:iam::111122223333:role/deployer
cloudcosttree iam ./infra/ --used-by arn:aws:iam::111122223333:role/deployer --output json -o comparison.json
```

Instead of the policy, prints how it differs from what a role of your
account has and has used:

| Section | What it lists |
| --- | --- |
| Needed, and the role doesn't have them | The next apply or destroy can fail without them |
| 1. Extra | The role has them and the infrastructure doesn't need them: first the ones never used, then the ones AWS has no data on. Each service names the role's policies that allow it |
| 2. Used, but not in the generated policy | With the date and region of the last use. The role may have used them for something else, or the generated policy may be missing them: AWS's record can't tell which, so check each one before replacing the role's policies |
| 3. Needed, with no use recorded | Keep them: the delete actions, for example, are only used the day of a destroy |
| 4. Needed, with no data from AWS | Never counted as unused |

It changes nothing: not the role, not its policies. `--plan` and `--state`
work as usual, but a plan only needs what that one change does; for the
role's whole job, compare the directory alone.

The use comes from IAM's
[last accessed information](https://docs.aws.amazon.com/IAM/latest/UserGuide/access_policies_last-accessed.html),
so nothing has to be turned on and no CloudTrail trail is needed. AWS keeps
at least 400 days of it, counts denied attempts too, and can take about four
hours to show recent activity. It records the last use of about 10,300 of its
24,000 actions, and of 3,800 of the 6,300 this generator uses. The rest
(`iam:PassRole`, reading or writing objects and items, most
`ec2:Describe*`) show up as "no data". Which is which comes from AWS's
[Service Reference](https://docs.aws.amazon.com/service-authorization/latest/reference/service-reference.html).

An action the policies allow only on resources it doesn't act on
(`cloudformation:*` on one stack doesn't allow `CreateStackSet`) counts as
one the role doesn't have, when AWS records that action.

What it doesn't compare, which the report also says: the resources and
conditions each action is allowed on, a permissions boundary, the
organization's SCPs, resource policies, and a `Deny` limited to some
resources or conditions. The generated policy covers the infrastructure's
resources, so the bucket and lock table of the Terraform state, or
CloudFormation's own actions, can show up as extra or as used outside the
policy. `sts:GetCallerIdentity` is left out: AWS allows it without any
permission.

It reads with your own AWS credentials (the default chain, `AWS_PROFILE`
included), which must be of the role's own account and need these read-only
permissions:

```json
{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Action": [
      "iam:GetRole",
      "iam:ListRolePolicies",
      "iam:GetRolePolicy",
      "iam:ListAttachedRolePolicies",
      "iam:GetPolicy",
      "iam:GetPolicyVersion",
      "iam:GenerateServiceLastAccessedDetails",
      "iam:GetServiceLastAccessedDetails"
    ],
    "Resource": "*"
  }]
}
```

## AI assistants (MCP server)

`cloudcosttree mcp` is a [Model Context Protocol](https://modelcontextprotocol.io)
server, so an AI assistant (Claude Code, Claude Desktop, Codex, Cursor,
GitHub Copilot in agent mode, or any other MCP client) can ask CloudCostTree what
the infrastructure it just wrote costs, instead of guessing. Every number
comes from the same engine and price catalog as the CLI; the assistant only
relays it, along with the same notes: each answer's summary names the
resources left out of the total because they have no price, and the ones
priced from an assumed volume, size or OS, with the reason (up to 10 of
each; the JSON report beside it has them all).

[![rulssss/cloudcosttree MCP server](https://glama.ai/mcp/servers/rulssss/cloudcosttree/badges/score.svg)](https://glama.ai/mcp/servers/rulssss/cloudcosttree)

The assistant starts the server itself. Add it once:

```sh
# Claude Code
claude mcp add cloudcosttree -- cloudcosttree mcp

# Codex
codex mcp add cloudcosttree -- cloudcosttree mcp
```

For Cursor (`.cursor/mcp.json`) and Claude Desktop
(`claude_desktop_config.json`):

```json
{ "mcpServers": { "cloudcosttree": { "command": "cloudcosttree", "args": ["mcp"] } } }
```

For VS Code / Copilot (`.vscode/mcp.json`):

```json
{ "servers": { "cloudcosttree": { "command": "cloudcosttree", "args": ["mcp"] } } }
```

**Skill.** The [CloudCostTree plugin](plugins/cloudcosttree/) adds
`deploy-policy`, which tells the assistant how to write the IAM policy a
pipeline needs: from the tool and unchanged, with its risks and what is left
out. Costs, budgets and savings need no skill. Once the server is added:

```sh
# Claude Code
claude plugin marketplace add rulssss/cloudcosttree
claude plugin install cloudcosttree@cloudcosttree

# Codex
codex plugin marketplace add rulssss/cloudcosttree
codex plugin add cloudcosttree@cloudcosttree
```

In Cursor, open **Customize**, choose **From GitHub Repository** and give it
`https://github.com/rulssss/cloudcosttree`. In another assistant that reads
[Agent Skills](https://agentskills.io), copy the folder
`plugins/cloudcosttree/skills/deploy-policy` to where it looks for them
(often `.agents/skills/` in your project).

The skill works on every plan and needs a version newer than v0.2.50.

Tools, all read-only (nothing is written, applied, or read from your AWS
account; a `.tf` directory runs the same read-only `terraform plan` (or
`tofu plan`, see [OpenTofu](#opentofu)) the CLI does):

| Tool | What it answers |
| --- | --- |
| `estimate_cost` | Monthly cost per resource, FinOps recommendations and Cost Score (same report as `--export json`, without the indentation) |
| `compare_cost` | Cost difference between two versions of the same infrastructure. With only `current_path`, a Terraform/OpenTofu plan JSON, it compares what is deployed with what the plan leaves, like [`ci diff plan.json`](CI.md) |
| `what_if` | Before/after cost of a hypothetical change (instance type, count, storage, region, adding or removing a resource) without editing files; same flags and validation as `analyze --scenario`. The tool's description lists which flags each resource type takes, with their units and allowed values. `optimize: true` applies every safe recommendation at once, like `analyze --optimize` |
| `usage_template` | A usage file for your infrastructure, with the volume assumed today for each resource that has one and a commented entry for each one that has no price until its volume is declared, for the assistant to fill in with your real numbers (same content as `usage init --for`; it returns the file, it doesn't write it) |
| `iam_policy` | The least-privilege deploy policy plus its privilege-escalation review (same as `iam`) |
| `org_report` | The whole organization from its `cloudcosttree-org.yaml`: cost by team, account, environment and stack, who is over budget, stacks that couldn't be estimated (one-line error, never counted as $0) and the top savings (same as [`org report`](#organization-report-org-roots); Roots, and only in the official build) |

**Your numbers.** The same three tools take the CLI's local files, on every
plan: `usage_path` (`--usage`), `price_overrides_path`
(`--price-overrides`) and `params_path` (`--params`, CloudFormation). The
summary names what in them changed nothing: usage entries that match no
resource, usage fields that don't exist, discounted services no resource
has, and parameters set to `UsePreviousValue`.

**Budgets.** `estimate_cost`, `compare_cost` and `what_if` take the same
two [budget caps](#budget-caps-no-policiesyaml-needed) as the CLI, as
optional parameters, so an assistant writing your infrastructure knows
whether it fits before a pull request's CI gate tells it:

| Parameter | Tools | What the summary says | Plan |
| --- | --- | --- | --- |
| `max_monthly_cost` (dollars) | all three | Whether the total fits, and how much room is left or by how much it is over | Every plan |
| `max_monthly_increase` (`"200"` or `"15%"`) | `compare_cost`, `what_if` | Whether the change fits the budget per change, and the room left | Roots (on Free the summary says it wasn't checked) |

```
Monthly cost: $1903.30 now -> $2878.58 with these changes, +$975.28/month.
OVER BUDGET: the total $2878.58/month is over the $2500.00/month budget by $378.58/month.
```

Tell your assistant the budget ("we have $2,500 a month") and it passes it
along; when a version is over, it can use `what_if` to look for one that
fits. The verdicts are the same ones `ci diff` gives on the same files,
and a cap that fails also appears in the JSON report's
`policy_violations`. The MCP server never blocks anything: the gate is
still your CI.

**Policies (Roots).** The same three tools take `policies_path`, the
[`policies.yaml`](#policies) with your team's cost and tag rules. The
summary lists the ones the result breaks, which of them would fail the CI
check, and the ones that couldn't be checked and why; `compare_cost` and
`what_if` also check the rules on `monthly_cost_increase`. Only the file you
pass is read (never `./policies.yaml` or the global one by itself), a file
that can't be loaded is an error, and on Free the summary says the policies
weren't checked.

When a `.tf` input's plan ran [without credentials](#aws-credentials-and-the-plan)
and some `data` lookups were answered with stand-in values, the summary
gets a `Note:` line saying which (`Note (baseline):` / `Note (current):`
in `compare_cost`), the same note the CLI prints on stderr. `org_report`
says how many stacks that happened to and which; each one's
`stand_in_data` in the report names the lookups.

To run it in a container instead, build the image from this repository
(`docker build -t cloudcosttree-mcp .`, then `docker run -i --rm -v
"$PWD:/workspace" cloudcosttree-mcp`); it carries Terraform and the price
catalog, and prices whatever you mount at `/workspace`.

The MCP server is free. Each tool follows your plan the same way the CLI
does: Roots adds ARN-scoped IAM policies, the budget per change and
`policies_path`.
The live-AWS features (`--with-usage`, `--reconcile`, `--flow-logs`) are not
exposed over MCP because they read your AWS account, which is for you to
start, not an assistant; neither is `--write-changes`. Pass
`-prices <path>` to use a specific price catalog.

## VS Code extension

[vscode-extension/](vscode-extension/) adds an in-editor cost tree,
what-if panel, and diff view on top of the same CLI (every number comes
from a real `cloudcosttree analyze --export json:-` call, no re-implemented
pricing/parsing logic); see its own README for setup.

It follows VS Code's display language: commands, settings, notices, the
panel and the CLI's own texts come in English, Spanish, Portuguese
(Brazil), German and Japanese, and in English for any other. Change it
with VS Code's "Preferences: Configure Display Language". The CLI's texts
(recommendations, notes, errors) need CloudCostTree v0.2.51 or later; with
an older one they stay in English.

The first time the extension activates on a given machine, a one-time,
dismissible notification offers "Run Demo", the same bundled example the
CLI's own `cloudcosttree demo` runs, opened in the panel with zero files or
AWS account needed. Never auto-runs without a click; shown at most once
(tracked in `context.globalState`), and always reachable afterward via the
Command Palette ("CloudCostTree: Run Demo").

The what-if panel mirrors both CLI what-if modes: "Apply What-If" previews
one resource's change (the `-t`/`--target` flow), and "＋ Add to Scenario"
(offered once a preview is showing) stages that same change alongside
others: "Run Scenario" then applies them all together in one combined
report, the UI equivalent of `--scenario`. Re-staging a resource already in
the list replaces its entry rather than duplicating it.

An EC2 resource's "Instance type" field and an RDS/RDS-cluster resource's
"Instance class" field open a native, searchable picker (VS Code's own
QuickPick, filtering live as you type) instead of a plain dropdown: the
real catalogs are large (1,300+ EC2 instance types, 250+ RDS instance
classes) and a dropdown that size doesn't scroll well or filter at all. The
list itself comes from a small internal `cloudcosttree list-instance-types`
CLI command that reads the real, currently-priced set straight out of your
resolved price catalog, never a hardcoded subset.

"Generate File" materializes whichever what-if (single or scenario)
is currently showing as real file(s) via `--write-changes`: a new,
uniquely-named folder next to the original input, never the original
itself; see [What-if simulator](#what-if-simulator) for exactly which
input formats and attribute types this supports.

An "⚡ Optimize (N)" button appears above the FinOps list whenever at least
one recommendation carries a machine-actionable fix: the UI equivalent of
[`--optimize`](#optimize). Clicking it opens a checklist of every such
recommendation, pre-checked for the ones safe to apply mechanically and
left unchecked (with a "⚠ REVIEW FIRST" badge) for the ones that still ask
for your confirmation first (Graviton, Multi-AZ, an inference-based CPU
resize). "Apply Selected" builds a scenario from exactly what's checked and
runs it through the same "Run Scenario" pipeline above. A line that stands
for several resources changes all of them, the same resource in two stacks
included; the ones that share a name with nothing to tell them apart are left
out and the line says so. "Generate File" then
works on the result exactly as it would for a manually-staged
scenario.

The `cloudcosttree.withUsage` setting is the extension's opt-in bridge to
[`--with-usage`](#usage-aware-finops---with-usage) (Roots): turning it on
shows a one-time confirmation dialog (this is the one feature that calls
your own AWS account), then enriches Analyze/Compare the same way the CLI
flag does; see the extension's own README for the consent/credential
details.

A resource with a real [measured confidence
range](#usage-aware-finops---with-usage) shows a small `±` marker next to
its monthly cost in the tree (hover it for the real range) — in Analyze
mode, clicking the resource also shows the full range in the detail panel.
Compare's tree is read-only (no detail panel), so there the `±` marker's
tooltip is the only place the range appears.

"🛡️ Generate IAM Policy" is the UI for [the `iam` command](#iam-policy-generator)
above — reachable from the analysis panel's toolbar, the Command Palette,
and the explorer/editor right-click menu on any supported file or folder.
Unlike every other button here, it doesn't need a cost analysis open at
all (it's a fully standalone command); a click writes
`<name>_cct-iam-policy.json` next to the input and opens it, no save
dialog. Free on both tiers.

"CloudCostTree: Organization Report" (Command Palette, or right-click a
`cloudcosttree-org.yaml` in the Explorer) runs [`org
report`](#organization-report-org-roots) and shows it in the panel: the
totals and warnings, cost by team/account/environment (each team's budget
drawn as a gray track behind its bar), every stack with its error if it
failed (one line, the full log one click away) or the notes about its
stand-in `data` values and unpriced SAM resources, and the top savings. "Open
HTML report" writes the static report next to the org file and opens it in
your browser; "Save report…" saves it wherever you choose (HTML, JSON, CSV
or Markdown). Roots.

"CloudCostTree: Open Saved Organization Report" (Command Palette, or
right-click an `org-report.json`) shows a report that was already written,
for example the weekly workflow's artifact, with its month-over-month
trend and billed vs estimate. It reads the file and nothing else: nothing
is estimated, no AWS call is made. The panel's own run of the org file
never passes `--store`, so opening it doesn't add to your history.

## Open source vs Roots

Everything that works from your own files is open source and free, with no
usage limits, in a build from source and in the official binaries alike.
**CloudCostTree Roots** is the plan for teams: it connects the estimate to
your real AWS account, enforces your cost guardrails and policies (it can
fail a build), and scopes IAM policies to the exact ARNs a deployment
declares. See [cloudcosttree.com](https://cloudcosttree.com/#pricing) for
the price and the free trial (the 14-day trial is for an organization's
first subscription; subscribing again with the same billing email is billed
when it starts).

| | Open source (free) | CloudCostTree Roots (teams) |
|---|---|---|
| Analyses (tree/analyze/diff), what-if simulations, `--optimize` | Unlimited | Unlimited |
| Exports (md/csv/json/html/pr-comment/slack) | Unlimited | Unlimited |
| History (`history save`/`list`/`trend`/`compare`) | Unlimited, 180-day retention | Unlimited, 180-day retention |
| Cost Score (health grade rolling up FinOps + policy findings) | Included | Included |
| FinOps recommendations (real $/mo savings, Graviton and Reserved Instance included) | Top 15 by impact | Top 15 by impact |
| Real usage volume for request/GB/event-billed resources (`--usage` file: Lambda, SQS, SNS, ...) | Included | Included |
| Write simulated what-if changes to a new file/directory (`--write-changes`) | Included | Included |
| Input formats (Terraform, Terragrunt, Atmos, CloudFormation/CDK, Pulumi, Kubernetes, YAML/JSON) | All | All |
| CI/CD (`ci report`/`check`/`diff`/`comment`, GitHub Action) | Unlimited | Unlimited |
| MCP server for AI assistants (`mcp`: estimate, compare, what-if, IAM policy) | Included | Included |
| VS Code extension | Included | Included |
| IAM policy generator (`iam`, 1702 resource types) | Full policy, `Resource: "*"` | `Resource` scoped to the real per-instance ARNs (88.4% of mapped types; `--state`/`--account-id`/`--region` for full precision) |
| Usage-aware FinOps (`--with-usage`: CloudWatch right-sizing, live Spot pricing, real Lambda cost correction) | Not included | Included |
| Measured data transfer (`--with-usage`, `--flow-logs`) | Not included | Included |
| Commitment coverage (`--with-usage`: Savings Plan / Reserved Instance list-vs-effective, read from your account) | Not included | Included |
| Confidence range on the total (`--with-usage`: ±1σ measured usage variance) | Not included | Included |
| Reconcile against your real bill (`--reconcile`: Cost Explorer estimate-vs-actual) | Not included | Included |
| Compare the IAM policy with what a role has and has used (`iam --used-by`) | Not included | Included |
| Multiple AWS accounts (`--accounts`) | Not included | Included |
| Organization report (`org init` + `org report`: many stacks in one report, by team/account/env, team budgets, top savings; month-over-month trend, billed vs estimate, Slack message per team; `org diff`: a pull request's cost by team, owners mentioned, team budget gate) | Not included (grouping one stack's changes by tag stays free) | Included |
| Budget cap on the total (`--max-monthly-cost`, fails the build when the monthly total is over it) | Included | Included |
| Budget cap per change (`--max-monthly-increase`: $ or % a single PR may add) | Not included | Included |
| Cost guardrails & tag/FinOps policies (`policy check`, `policies.yaml`, `guard`, enforcement inside tree/analyze/diff/ci) | Not included: cost data stays informational | Included, can fail a build on violation |
| Cloud provider support | AWS | AWS |

History's 180-day retention (auto-pruned locally, see `cli/pkg/history`) is
disk hygiene, not a plan limit. Custom/negotiated [price
books](#custom-price-books) (`--price-overrides`) are available on every
plan too: a flat %-discount MVP, not a full purchase-type-aware model.

```
cloudcosttree license status     # see your current plan
cloudcosttree license buy        # start CloudCostTree Roots
cloudcosttree license activate <key>
```

A Roots license belongs to an organization: one key, plus unlimited CI
runs (which never use a machine slot). The license check is part of the
official binaries, not of this repository.

```
cloudcosttree license billing    # email a link to the billing portal
```

The billing portal (run by Paddle, the payment provider) is where you
update the payment method, download invoices or cancel. `license billing`
sends a link to the subscription's billing email, never to the terminal;
the link works for 24 hours, and each key can ask for 3 a day. The link in
every Paddle receipt email opens the same portal.

### Machines & seats

A license includes **10 machines** (each computer it is activated on).

```
cloudcosttree license machines                     # machines in use, "X of N in use, Y free", first activation date
cloudcosttree license deactivate                   # free this machine's slot
cloudcosttree license deactivate --machine <id>    # free another machine's slot (id from `machines`)
cloudcosttree license add-machines [packs]         # +5 machines per pack, $49.99/month each
cloudcosttree license remove-machines [packs]
```

- Adding or removing packs never charges or changes anything from the
  terminal: a single-use confirmation link (valid 24 hours) goes to the
  subscription's billing email, and the page shows Paddle's exact charge
  before you confirm.
- Want more machines? Add packs; don't buy Roots again. A second purchase is a
  separate subscription with its own key, billed when it starts (no trial),
  so `license buy` asks first on a machine that already has Roots active.
- Packs added during the 14-day trial work right away and are billed with
  the first payment. Packs are non-refundable: a removed pack's machines
  stay usable until the end of the period already paid for.
- A machine that hasn't checked its license for 30 days frees its slot on
  its own; if it comes back it needs `license activate` again.
- When the limit is lower than the machines in use (after removing packs),
  no machine is switched off, but no new one can be activated until you are
  back under it.
- If a renewal payment fails, Roots keeps working while Paddle retries it,
  with a payment notice on every run; packs can't be changed meanwhile. If
  the retries run out, the subscription is cancelled and the license drops
  to Free.
- The license key comes from `--key`, then this machine's activated
  license, then `CLOUDCOSTTREE_LICENSE_KEY`.

## Architecture

```
cli/                 The open-source core: one Go module, github.com/rulssss/cloudcosttree/cli
  cmd/cloudcosttree/   Entrypoint of a build from source (calls app.Main)
  app/               CLI: flag parsing, commands, help, the MCP server
  pkg/edition/       The seam between the core and the Roots features (a no-op in a build from source)
  pkg/parser/        Terraform (plan + state), Terragrunt, Atmos, CloudFormation, Pulumi, rendered K8s manifests → model.Infrastructure
  pkg/model/         The shared Resource/Infrastructure schema every parser/renderer speaks
  pkg/cost/          PriceCatalog + Calculator: prices.json → a resource's/tree's $/mo
  pkg/pricing/       update-prices/generate-prices: AWS Price List Bulk API → prices.json
  pkg/usagefile/     --usage file: local, declarative volume overrides
  pkg/finops/        Savings-recommendation rules, each optionally carrying a
                     machine-actionable Fix --optimize consumes
  pkg/policy/        Policy and violation types (the result shapes reports render)
  pkg/reconcile/     Estimate-vs-actual result types (the result shapes reports render)
  pkg/score/         Cost Score: FinOps + policy findings → a 0-100/A-F health grade
  pkg/resourcespec/  Per-resource-type registry: which what-if flags apply to which
                     resource type, and their Terraform HCL attribute path
  pkg/tree/          Rendering: tree/comparison/what-if views, every export format
  pkg/writeback/     --write-changes: patches a copy of the source with a
                     what-if simulation's result, never the original
  pkg/history/       Local cost-snapshot storage + comparison (including Cost Score trend)
  pkg/ci/            CI/CD-shaped report/check/diff output
  pkg/iam/           IAM policy generator: scanners, action mappings, privesc review
vscode-extension/    Thin UI layer over the CLI (no duplicated pricing/parsing logic)
examples/            Sample inputs by format, with the expected total of each (examples/README.md)
data/prices.json     The published price catalog
```

The Roots features (reading your AWS account, the policy engine, ARN
scoping, licensing) plug into `cli/pkg/edition` and ship in the official
binaries; they are not part of this repository. `scripts/check-core-purity.sh`
checks that `cli/` builds and passes its tests on its own and imports no
AWS SDK service client.

`data/prices.json` is the one artifact that ties `cli/pkg/pricing` (writer) and
`cli/pkg/cost` (reader) together: a per-region snapshot of on-demand +
Reserved Instance rates, refreshed periodically by this project's own
automation and fetched by end users as a plain public file: the only
CloudCostTree capability that needs an AWS account of its own is
`--with-usage`, and that account is always the end user's, never this
project's.

That automation itself (`generate-prices`, run on a schedule by this
project's own release automation) fetches
the entire catalog (EC2 included) from AWS's public, unauthenticated
**Price List Bulk API**: static per-region JSON files with no per-account
rate limit, in place of AWS's rate-limited `pricing:GetProducts` Query API
this project used until this pass. `generate-prices` itself now needs no
AWS account/credentials of its own at all. EC2's bulk file (47-480MB per
region, it also covers EBS, NAT Gateway, and Dedicated Hosts, since those
bill under the same `AmazonEC2` service code AWS-side) is large enough that
fetching every region's copy at once would spike memory well past what a
CI runner should need, so `cli/pkg/pricing/bulk.go`'s `ec2BulkGate` serializes
just that one service's downloads across regions; every other service
still fetches fully concurrently.

A refresh is published only when it is complete. `generate-prices` fetches
every region once, then re-fetches only the regions with a failure that
could be transient (a dropped connection, a non-200 download); a type AWS
doesn't sell in a region is not retried. A retry pass keeps every price an
earlier pass of the same run fetched (`fetchRegionsWithRetry` in
`cli/pkg/pricing/retry.go`), and running out of time in any pass fails the
run without writing the catalog, so the previous one stays live. The
scheduled refresh then compares the new catalog with the previous one,
table by table, and publishes nothing when a table lost a large share of
its prices. Added after the 2026-12-20 refresh lost part of four regions'
EC2 rates (c7i.large in us-east-1 showed as "[Not available]"); fixed by
the 2026-12-22 catalog.

Because a bulk file carries a service's *entire* regional catalog rather
than only the specific types this project happened to query for, instance
coverage widened across the board at no extra fetch cost, replacing
hand-curated lists with real discovery
(`effectiveRDSInstanceClasses`/`effectiveEC2InstanceTypes` in
`cli/pkg/pricing/service_rds.go`/`service_ec2.go`, `emrEligibleInstanceTypes`
in `cli/pkg/pricing/regions.go`):

| | Before | Now (us-east-1) |
|---|---|---|
| RDS instance classes | ~19 curated | 251 discovered |
| EC2 instance types | ~53 curated | 1,300+ discovered |
| EMR instance types | 10 curated | 42 (every current-gen, non-burstable, ≥.xlarge EC2 type, EMR's own real minimum) |

## Contributing

Issues and pull requests are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md)
(contributions are signed off under the Developer Certificate of Origin).
Security issues: see [SECURITY.md](SECURITY.md).

## License

Apache License 2.0; see [LICENSE](LICENSE) and [NOTICE](NOTICE).
Copyright The CloudCostTree Authors. The official binaries also contain the
CloudCostTree Roots features, which are not open source; using them is
covered by the [Terms of Service](https://cloudcosttree.com/terms.html).
