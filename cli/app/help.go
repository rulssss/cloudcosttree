package app

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/helptext"
)

// This file holds the per-command help pages for the four "core" commands
// that predate the subcommand groups (policy/ci/history/license/usage/guard/
// demo/iam), each of which already carries its own printXxxUsage. Before
// this, `cloudcosttree`, `cloudcosttree analyze --help`, `cloudcosttree diff
// --help` and `cloudcosttree update-prices --help` all dumped one ~580-line
// monolith (the old printUsage). Now the top-level printUsage in cli.go is a
// short Docker-style overview and each command documents only its own flags
// here — see parseCLI's dispatch and the hasHelpFlag check at the top of
// parseTreeCLI/parseAnalyzeCLI/parseDiffCLI/parseUpdatePricesCLI.

// writeHelp renders a help template to w. The template uses {B}/{R} markers
// for the bold section-header on/off codes instead of the "%s...%s" +
// trailing colorBold/colorReset argument pairs the older help functions use
// — with a dozen-plus sections per page, hand-counting those pairs is how a
// stray "%!(EXTRA string=)" ends up in shipped help output. {B}/{R} can't
// miscount, and colors are still stripped correctly because colorBold/
// colorReset are already "" under NO_COLOR / a detected CI (see init in
// cli.go).
func writeHelp(w io.Writer, template string) {
	fmt.Fprint(w, helptext.Render(template, colorBold, colorReset))
}

// writeInternalHelp is writeHelp for a command only this project uses, in
// English in every language.
func writeInternalHelp(w io.Writer, template string) {
	fmt.Fprint(w, strings.NewReplacer("{B}", colorBold, "{R}", colorReset).Replace(template))
}

// inputFormatsHelpBlock is the compact "what can I point this at" reference
// shared verbatim by tree/analyze/diff help, so the three can never drift
// apart. The exhaustive version (every intrinsic, -params, TFE_TOKEN, the
// live-plan/static-fallback rules for Terragrunt and Atmos) lives in
// README.md — this is deliberately just the shape.
const inputFormatsHelpBlock = `{B}Input Formats{R} (auto-detected from file content, not the extension):
	- this tool's own YAML/JSON schema
	- Terraform or OpenTofu: a .tf/.tofu directory or a single .tf file,
	  evaluated via a live "terraform plan" or "tofu plan"
	  (CLOUDCOSTTREE_TF_BINARY picks the binary). Required variables must
	  be set. Active AWS credentials are used when present (data blocks,
	  remote state); without them a plain folder is retried
	  credential-free unless a data block needs AWS.
	- a raw terraform.tfstate file (read directly, no binary/credentials)
	- a plan JSON: what "terraform show -json <planfile>" (or tofu) prints,
	  e.g. from Atlantis or Spacelift (read directly, no binary/credentials)
	- CloudFormation template, including a "cdk synth" output template
	- a "pulumi stack export" deployment
	- Kubernetes manifests, e.g. "helm template" or "kustomize build" output
	- tfc://<org>/<workspace> or tfe://<host>/<org>/<workspace> to fetch a
	  Terraform Cloud/Enterprise workspace's remote state live (auth: TFE_TOKEN)
	- a Terragrunt or Atmos root DIRECTORY (never a single .hcl/.yaml file):
	  a live plan is tried first, then a static credential-free scan.

	Full reference (every intrinsic function, -params, the live-plan vs
	static-fallback rules): see README.md.
`

// printTreeUsage documents the bare `cloudcosttree <infrastructure_file>`
// form -- the default command, a hierarchical cost tree for one file.
func printTreeUsage() {
	writeHelp(os.Stdout, `{B}CloudCostTree{R} - a hierarchical cost estimate for one infrastructure file.

{B}Usage:{R}
	cloudcosttree <infrastructure_file> [options]

{B}Arguments:{R}
	infrastructure_file    The file (or Terraform/Terragrunt/Atmos directory)
	                       to price. See "Input Formats" below.

{B}Options:{R}
	-h, --help             Show this help and exit
	-d, --detailed         Show a detailed per-resource breakdown (Hour/Week/Month)
	--dry-parse            Validate that the parser recognizes the input and
	                       report what it found (resource count, per-type
	                       breakdown, provider/region) without pricing anything
	                       -- no price catalog is loaded. Fast CI pre-check.
	-prices <path>         AWS price catalog in JSON (default: ./data/prices.json,
	                       else the newer of data/prices.json next to the
	                       binary and ~/.cloudcosttree/prices.json)
	-params <path>         CloudFormation parameter overrides in JSON (see README)
	--usage <path>         Declare real expected monthly traffic for resources
	                       AWS bills by request/GB/event (Lambda, SQS, SNS, API
	                       Gateway, CloudFront, ...). No AWS account needed. See
	                       "cloudcosttree usage --help".
	--price-overrides <path>
	                       Apply your own negotiated/EDP discount (a flat % per
	                       resource type, optionally per region) on top of the
	                       published catalog. No AWS account needed.
	--policies <path>      Check governance/cost policies. Without it, looks for
	                       ./policies.yaml then ~/.cloudcosttree/policies.yaml.
	                       See "cloudcosttree policy --help".
	--max-monthly-cost <n> Fail the run (exit 1) if total monthly cost exceeds
	                       <n>: a blocking budget cap, on every plan.
	--include-governance   Also show governance-only FinOps recommendations
	                       (missing tags/naming) alongside real cost savings.
	--export <format>[:<path>]
	                       Export the report. Formats: md, csv, json, html,
	                       pr-comment, slack. Without <path>: writes only the
	                       export to stdout (pipe-friendly). With slack:<url>:
	                       POSTs to that Slack Incoming Webhook.

	Colors are dropped automatically when NO_COLOR is set or a CI system is
	detected.

`+inputFormatsHelpBlock+`
{B}Examples:{R}
	cloudcosttree ./my-infra.json
	cloudcosttree ./my-infra.json -d
	cloudcosttree ./main.tf
	cloudcosttree ./terraform.tfstate
	cloudcosttree ./plan.json
	cloudcosttree tfc://my-org/my-workspace
	cloudcosttree ./live/prod/us-east-1
	cloudcosttree ./my-infra.json --export csv:cost-tree.csv
	cloudcosttree ./my-infra.json --policies policies.yaml --max-monthly-cost 5000
`)
}

// printAnalyzeUsage documents `cloudcosttree analyze` -- the what-if /
// FinOps / policy command and every per-resource simulation flag.
func printAnalyzeUsage() {
	writeHelp(os.Stdout, `{B}analyze{R} - what-if simulation, FinOps recommendations, and policy checks.

{B}Usage:{R}
	cloudcosttree analyze <infrastructure_file> [what-if flags] [options]

{B}Options:{R}
	-h, --help             Show this help and exit
	-d, --detailed         Show hourly and weekly prices per resource
	-prices <path>         AWS price catalog in JSON (default: ./data/prices.json,
	                       else the newer of data/prices.json next to the
	                       binary and ~/.cloudcosttree/prices.json)
	-params <path>         CloudFormation parameter overrides in JSON (see README)
	--usage <path>         Real per-resource traffic overlay (see "usage --help")
	--price-overrides <path>
	                       Flat % negotiated/EDP discount per resource type
	--policies <path>      Check governance/cost policies (see "policy --help")
	--max-monthly-cost <n> Fail the run if total monthly cost exceeds <n>
	--include-governance   Also show governance-only FinOps recommendations
	--export <format>[:<path>]
	                       Export the report (md, csv, json, html, pr-comment,
	                       slack). See "Export" below.

{B}Live AWS data (CloudCostTree Roots, your own read-only credentials):{R}
	--with-usage           Real CloudWatch utilization (EC2/RDS right-sizing) and
	                       live EC2 Spot pricing, in place of config-only guesses.
	                       Calls are made once per distinct region declared.
	                       Needs cloudwatch:GetMetricData and
	                       ec2:DescribeSpotPriceHistory. Only enriches resources
	                       with a resolvable AWS resource ID (.tfstate, or a plan
	                       against already-applied infra). Never fails the run.
	--reconcile            Read what AWS actually billed over the last 14 days
	                       (Cost Explorer) and show it next to the estimate.
	                       Needs ce:GetCostAndUsage (+
	                       ce:GetCostAndUsageWithResources for per-instance
	                       detail). Cost Explorer bills $0.01/request; cached ~12h.
	--reconcile-refresh    Ignore the cache and re-query Cost Explorer now.
	--reconcile-days <n>   Lookback window (default 14). Over 14 drops to
	                       service-level resolution.
	--cost-allocation-tag <key>
	                       Also break the reconcile comparison down by this
	                       cost-allocation tag key (must be activated in billing).
	--flow-logs            Read the infrastructure's EXISTING VPC Flow Logs to
	                       measure cross-AZ / direct-to-internet / inter-region
	                       data transfer. Never enables Flow Logs. Implies
	                       --with-usage. Needs a vpc with a resolved ID plus
	                       ec2:Describe*/logs:StartQuery/logs:GetQueryResults.
	--stack-name <name>    CloudFormation input only: the deployed stack name,
	                       so --with-usage can resolve real resource IDs.
	--accounts <path>      Multi-account role mapping for --with-usage's AWS
	                       calls (falls back to ./accounts.yaml then
	                       ~/.cloudcosttree/accounts.yaml). Needs sts:AssumeRole.

	Without usable AWS credentials these flags print one note and the report
	uses estimates only. CLOUDCOSTTREE_DEBUG=1 shows the raw AWS error behind
	any warning.

{B}What-If Target:{R}
	-t, --target <name>    Exact resource name the per-resource flags apply to.
	                       Optional for: data-out, data-in, elastic-ips, os,
	                       instance-type, count, desired-capacity,
	                       auto-scaling-min, auto-scaling-max. Not allowed with
	                       --region.
	-t <name>#<N>          Disambiguate when several resources share a name
	                       (Terraform count/for_each): pick the Nth match.

	Numeric what-if values accept an optional sign:
	  --iops 3000    set to 3000
	  --iops +3000   add 3000
	  --iops -3000   subtract 3000

{B}What-If Scenario:{R}
	--scenario <path>      Simulate changes to SEVERAL resources in one run,
	                       applied in file order against the same evolving infra.
	                       Mutually exclusive with -t/--target and any individual
	                       what-if flag. Supports "add:" (synthesize a new
	                       resource) and "remove: true" entries. Example
	                       scenario.yaml:

{=}	                         version: "1.0"
{=}	                         changes:
{=}	                           - target: aws_instance.web
{=}	                             flags: { instance-type: m5.large }
{=}	                           - target: aws_ebs_volume.data
{=}	                             flags: { volume-type: gp3, volume-size: 200 }
{=}	                           - add: { type: rds, name: replica-1, instance_type: db.r6g.large, size_gb: 100 }
{=}	                           - target: legacy-worker
{=}	                             remove: true

{B}Optimize:{R}
	--optimize             Auto-build a what-if scenario from the FinOps
	                       recommendations currently shown and simulate applying
	                       every one that's safe to apply mechanically (a
	                       same-resource attribute change or a confirmed-orphan
	                       deletion -- never a Graviton/Multi-AZ/Reserved-Instance
	                       decision). Mutually exclusive with -t/--target, an
	                       individual what-if flag, and --scenario.

{B}Write What-If Changes to Disk:{R}
	--write-changes <dir>  Write the simulated change into a NEW directory -- the
	                       original input is never modified. Requires -t/--target
	                       with a flag, --scenario, or --optimize. Terraform (incl.
	                       local modules), Terragrunt, and this tool's own
	                       YAML/JSON only. Only plain literal attributes are
	                       overwritten; anything else is listed in
	                       <dir>/WHATIF_CHANGES.md.

{B}What-If Flags by Resource Type:{R}
	ec2 (--target optional where noted):
	  --instance-type <type>          (no target needed) instance type
	  --os <linux|windows|rhel|sles>  (no target needed) OS multiplier
	  --count <number>                (no target needed) identical instance count
	  --desired-capacity <number>     (no target needed) alias of --count
	  --auto-scaling-min <number>     (no target needed) ASG minimum size
	  --auto-scaling-max <number>     (no target needed) ASG maximum size
	  --root-volume-size <GB>         root EBS volume size
	  --root-volume-type <gp2|gp3|io1|io2|st1|sc1>
	  --iops <number>                 root volume provisioned IOPS
	  --throughput <MB/s>             root volume provisioned throughput

{=}	rds, rds_cluster:
	  --instance-class <type>         e.g. db.t3.medium
	  --multi-az / --no-multi-az      enable/disable Multi-AZ
	  --storage-type <gp2|gp3|io1|io2>
	  --allocated-storage <GB>
	  --iops <number>                 provisioned IOPS
	  --throughput <MB/s>             provisioned throughput
	  --snapshot-size <GB>
	  --rds-backup-retention <days>
	  --backup-storage <GB>

{=}	elasticache_cluster, memorydb_cluster, docdb_cluster_instance,
{=}	neptune_cluster_instance, dms_replication_instance:
	  --instance-class <type>         node type or class, e.g. cache.r6g.large
	  --count <number>                total nodes (ElastiCache and MemoryDB only)

{=}	opensearch_domain, redshift, msk_cluster, dax_cluster:
	  --instance-type <type>          node or broker type, e.g. r6g.large.search
	  --count <number>                nodes or brokers (OpenSearch: data nodes;
	                                  target <domain>-master / <domain>-warm for
	                                  the dedicated master / UltraWarm nodes)

{=}	opensearch_domain, msk_cluster, fsx_*_file_system, sagemaker_notebook,
{=}	sagemaker_endpoint:
	  --volume-size <GB>              storage per node, or of the file system
	  --volume-type <gp2|gp3|io1>     OpenSearch only
	  --iops <number>                 OpenSearch io1 volumes, FSx (not Lustre)
	  --throughput <MB/s>             MSK (per broker) and FSx (Lustre: per TiB)

	kinesis_stream (provisioned mode):
	  --shards <number>               shard count; its enhanced fan-out consumers
	                                  are repriced with it

	mq_broker, sagemaker_notebook, sagemaker_endpoint, sagemaker_app,
	appstream_fleet, gamelift_fleet, ec2_dedicated_host and the other types
	priced by instance type:
	  --instance-type <type>          a type the flag doesn't apply to is refused
	                                  with the full list

{=}	ebs:
	  --volume-size <GB>
	  --volume-type <gp2|gp3|io1|io2|st1|sc1>
	  --iops <number>
	  --throughput <MB/s>
	  --snapshot-size <GB>

{=}	dynamodb_table:
	  --dynamo-rcu <number>           provisioned RCU
	  --dynamo-wcu <number>           provisioned WCU
	  --dynamo-mode <provisioned|on-demand>
	  --table-class <standard|standard-infrequent-access>

{=}	nat_gateway:
	  --nat-data <GB>                 NAT data processing
	  --nat-type <public|private>     (informational)

	vpc, ec2, nat_gateway (no target needed):
	  --data-out <GB|TB>              internet data transfer out
	  --data-in <GB|TB>               internet data transfer in

	vpc, eip (no target needed):
	  --elastic-ips <count>           allocated Elastic IPs

{=}	elb, alb, nlb, gwlb:
	  --lb-type <application|network|gateway>
	  --lb-scheme <internet-facing|internal>   (informational)

{=}	cloudwatch_log_group, s3_bucket, ebs, dynamodb_table:
	  --retention-days <days>         data/log retention period

{=}	lambda_function:
	  --lambda-memory <MB>            memory_size (also scales allocated CPU)
	  --lambda-architecture <x86_64|arm64>
	                                  CPU architecture (arm64 = Graviton pricing)

	ecs_service, ecs_task_definition (Fargate):
	  --ecs-vcpu <vCPU>               task cpu, e.g. 1 (= 1024 CPU units)
	  --ecs-memory <GB>               task memory, e.g. 2 (= 2048 MiB)
	                                  (rounded up to the next real Fargate size)

	any resource type:
	  --hours-per-month <hours>       partial-month usage (default 730h)

{B}What-If Flags (Global):{R}
	--region <code>        Simulate region migration for the whole infrastructure

{B}Export:{R}
	--export <format>[:<path>]
	                       Formats: md, csv, json, html, pr-comment (GitHub
	                       PR-comment Markdown), slack (Block Kit JSON).
	                       Without <path>: writes only the export to stdout, so it
	                       can be piped (e.g. into 'gh pr comment --body-file -').
	                       With <path>: writes the file and still prints the
	                       console report. With slack:<https://...>: POSTs to that
	                       Slack Incoming Webhook directly.

`+inputFormatsHelpBlock+`
{B}Examples:{R}
	cloudcosttree analyze ./my-infra.json --region us-west-2
	cloudcosttree analyze ./my-infra.json -t database_extra --multi-az --iops 3000
	cloudcosttree analyze ./my-infra.json -t database_extra --iops +3000
	cloudcosttree analyze ./my-infra.json -t web_server --instance-type m5.xlarge --root-volume-size 100
	cloudcosttree analyze ./my-infra.json --instance-type t3.large --count 5
	cloudcosttree analyze ./my-infra.json -t app#2 --count 5
	cloudcosttree analyze ./my-infra.json --scenario changes.yaml
	cloudcosttree analyze ./my-infra.json --optimize
	cloudcosttree analyze ./my-infra.tf --with-usage
	cloudcosttree analyze ./my-infra.tf --reconcile
	cloudcosttree analyze ./my-infra.json -t app --instance-type m5.xlarge --export json:whatif.json
`)
}

// printDiffUsage documents `cloudcosttree diff` -- compare two states.
func printDiffUsage() {
	writeHelp(os.Stdout, `{B}diff{R} - compare the cost of two infrastructure states.

{B}Usage:{R}
	cloudcosttree diff <baseline_file> <current_file> [options]
	cloudcosttree diff <current_file> --baseline <baseline_file> [options]

{B}Options:{R}
	-h, --help             Show this help and exit
	--baseline <path>      Baseline file (alternative to the two-positional form)
	-prices <path>         AWS price catalog in JSON (default: ./data/prices.json,
	                       else the newer of data/prices.json next to the
	                       binary and ~/.cloudcosttree/prices.json)
	-params <path>         CloudFormation parameter overrides in JSON (see README)
	--usage <path>         Real per-resource traffic overlay (see "usage --help")
	--price-overrides <path>
	                       Flat % negotiated/EDP discount per resource type
	--policies <path>      Check governance/cost policies against the current
	                       (target) state (see "policy --help")
	--max-monthly-cost <n> Fail the run if the current total exceeds <n>
	--max-monthly-increase <n|n%>
	                       Fail the run if the change adds more than $<n>/month,
	                       or <n>% of the baseline (CloudCostTree Roots)
	--include-governance   Also show governance-only FinOps recommendations
	--export <format>[:<path>]
	                       Export the comparison (md, csv, json, html,
	                       pr-comment, slack). Without <path>: stdout only.

{B}Live AWS data (CloudCostTree Roots, applied to baseline and current independently):{R}
	--with-usage           Real CloudWatch utilization + live EC2 Spot pricing.
	--reconcile            Line the real bill (Cost Explorer, last 14 days) up
	                       against the current state's estimate.
	--reconcile-refresh    Ignore the cache and re-query Cost Explorer now.
	--reconcile-days <n>   Lookback window (default 14).
	--cost-allocation-tag <key>
	                       Break the reconcile comparison down by this tag key.
	--stack-name <name>    CloudFormation input only: the deployed stack name.
	--accounts <path>      Multi-account role mapping for --with-usage.

`+inputFormatsHelpBlock+`
{B}Examples:{R}
	cloudcosttree diff baseline.json current.json
	cloudcosttree diff current.json --baseline baseline.json
	cloudcosttree diff ./live-before ./live-after
	cloudcosttree diff base.tfstate current.tfstate --with-usage
	cloudcosttree diff baseline.json current.json --export pr-comment | gh pr comment --body-file -
`)
}

// printUpdatePricesUsage documents `cloudcosttree update-prices` -- the
// public, no-AWS-account catalog refresh.
func printUpdatePricesUsage() {
	writeHelp(os.Stdout, `{B}update-prices{R} - refresh the AWS price catalog (no AWS account or credentials).

Downloads the project's published catalog over plain HTTPS. That published
file is itself kept current from the real AWS Price List API by this
project's own automation, on a ~15-day cadence.

{B}Usage:{R}
	cloudcosttree update-prices [options]

{B}Options:{R}
	-h, --help        Show this help and exit
	-prices <path>    Catalog file to write (default: ./data/prices.json,
	                  else the newer of data/prices.json next to the
	                  binary and ~/.cloudcosttree/prices.json)
	-url <url>        Override the published catalog URL (advanced/testing)

{B}Auto-refresh:{R}
	On every run (not just this command), if the catalog is more than 15 days
	old (or missing) the CLI refreshes it automatically the same way and
	prints one line to stderr when it does. If offline it silently keeps
	the existing file. It never stops the command in progress; the download
	is capped at 8 seconds.

{B}Examples:{R}
	cloudcosttree update-prices
	cloudcosttree update-prices -prices /tmp/prices.json
`)
}

// printGeneratePricesUsage documents the maintainer-only "generate-prices"
// command (left out of printUsage on purpose, see parseGeneratePricesCLI).
func printGeneratePricesUsage() {
	writeInternalHelp(os.Stdout, `{B}generate-prices{R} - rebuild the price catalog from the AWS Price List API (maintainers).

Not needed by users: "update-prices" downloads the published catalog this
command builds. It calls the AWS Price List API with your active AWS
credentials.

{B}Usage:{R}
	cloudcosttree generate-prices [options]

{B}Options:{R}
	-h, --help              Show this help and exit
	-prices <path>          Catalog file to write (default: ./data/prices.json,
	                        else the newer of data/prices.json next to the
	                        binary and ~/.cloudcosttree/prices.json)
	-regions <r1,r2,...>    Only these regions (default: every region the CLI supports)
`)
}

// printListInstanceTypesUsage documents the internal "list-instance-types"
// command the VS Code extension's What-If picker calls.
func printListInstanceTypesUsage() {
	writeInternalHelp(os.Stdout, `{B}list-instance-types{R} - list the EC2 instance types and RDS instance classes in the catalog, as JSON.

Used by the VS Code extension's What-If picker.

{B}Usage:{R}
	cloudcosttree list-instance-types [options]

{B}Options:{R}
	-h, --help        Show this help and exit
	-prices <path>    AWS price catalog in JSON (default: ./data/prices.json,
	                  else the newer of data/prices.json next to the
	                  binary and ~/.cloudcosttree/prices.json)
	-region <region>  Region to list (default: the catalog's default region)
`)
}
