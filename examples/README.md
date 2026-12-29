# Examples

One folder per input format. Every example runs with no AWS account: point
`cloudcosttree` at it and you get the cost tree, FinOps recommendations and
the Cost Score.

The totals below were measured with the bundled price catalog of
**2026-12-23**, with no AWS credentials. They move when AWS prices change
(`cloudcosttree update-prices`), so treat them as a sanity check, not a
contract. The three `amplify-waf` rows also use the Amplify Hosting rates
added to the catalog on 2026-12-09 (Large/XLarge builds, SSR compute, the
WAF fee).

| Example | Shows | Command | Monthly total |
|---|---|---|---|
| [`yaml/aws-basic.yaml`](yaml/aws-basic.yaml) | CloudCostTree's own YAML format: an EC2 instance with its EBS volume | `cloudcosttree examples/yaml/aws-basic.yaml` | $38.37 |
| [`yaml/ec2-basic.json`](yaml/ec2-basic.json) | The same format in JSON | `cloudcosttree examples/yaml/ec2-basic.json` | $15.59 |
| [`yaml/usage-dev.yaml`](yaml/usage-dev.yaml), [`yaml/usage-prod.yaml`](yaml/usage-prod.yaml) | `--usage` files: your real traffic volumes instead of the default assumptions | `cloudcosttree <your-infra> --usage examples/yaml/usage-prod.yaml` | — |
| [`terraform/webapp`](terraform/webapp) | A typical web app in Terraform (EC2, RDS, ElastiCache, DynamoDB, S3, CloudWatch Logs) plus a `policies.yaml` | `cloudcosttree examples/terraform/webapp` | $1,645.86 |
| [`terraform/full-stack`](terraform/full-stack) | A full stack: VPC/NAT, ALB, EC2, Lambda, RDS, ElastiCache, DynamoDB, EFS, S3, CloudFront | `cloudcosttree examples/terraform/full-stack` | $270.37 |
| [`terraform/complex-full-stack`](terraform/complex-full-stack) | A large, multi-service stack (150+ resources) | `cloudcosttree examples/terraform/complex-full-stack` | $132,117.31 |
| [`terraform/learn-terraform-outputs`](terraform/learn-terraform-outputs) | HashiCorp's "learn" tutorial (MPL-2.0, see its LICENSE), with registry modules | `cloudcosttree examples/terraform/learn-terraform-outputs` | needs network to download its registry modules |
| [`terraform/amplify-waf`](terraform/amplify-waf) | Amplify Hosting behind AWS WAF: a Next.js SSR app on large builds with a WAFv2 web ACL, and a static site without, plus a usage file | `cloudcosttree examples/terraform/amplify-waf --usage examples/terraform/amplify-waf/usage.yaml` | $192.64 (no usage file: $24.00) |
| [`plan-json/plan.json`](plan-json/plan.json) | A plan made elsewhere: the JSON `terraform show -json <planfile>` prints (a module with `count`, planned against a state). `ci diff` with only this file prices the change against the state it was planned against | `cloudcosttree examples/plan-json/plan.json`, `cloudcosttree ci diff examples/plan-json/plan.json -format text` | $512.50 (the change: +$343.83) |
| [`atlantis`](atlantis) | An Atlantis workflow that adds the cost of each change to its PR comment and can stop the apply on a budget cap | see its README | — |
| [`spacelift`](spacelift) | A Spacelift `after_plan` hook and plan policy (written from Spacelift's docs, not tested on a live account) | see its README | — |
| [`terragrunt/terragrunt-demo`](terragrunt/terragrunt-demo) | A Terragrunt root with several units (dev/prod); costs grouped per unit | `cloudcosttree examples/terragrunt/terragrunt-demo` | $0.46 |
| [`atmos/basic`](atmos/basic) | An Atmos (Cloud Posse) root: dev/staging/prod stacks | `cloudcosttree examples/atmos/basic` | $123.46 |
| [`atmos/advanced`](atmos/advanced) | A larger Atmos root: mixins, catalogs, several regions | `cloudcosttree examples/atmos/advanced` | $2,326.20 |
| [`cloudformation/cdk`](cloudformation/cdk) | An AWS CDK app; the input is its synthesized template | `cloudcosttree examples/cloudformation/cdk/cdk.out/CdkDemoStack.template.json` | $223.80 |
| [`cloudformation/finanzas-a`](cloudformation/finanzas-a) | A small web app as a CDK app: Amplify Hosting + HTTP API + Lambda + DynamoDB on-demand + Cognito, with a "no traffic" usage file | `cloudcosttree examples/cloudformation/finanzas-a/cdk.out/FinanzasRosa-arq-a.template.json` | $2.95 (no traffic: $0.00) |
| [`cloudformation/finanzas-b`](cloudformation/finanzas-b) | The same app with S3 + CloudFront instead of Amplify (CDK's deploy-time Lambdas are recognized as $0) | `cloudcosttree examples/cloudformation/finanzas-b/cdk.out/FinanzasRosa-arq-b.template.json` | $3.27 (no traffic: $0.23) |
| [`cloudformation/finanzas-d`](cloudformation/finanzas-d) | The API on ECS Fargate behind a VPC Link and Cloud Map, in a VPC with interface endpoints and no NAT | `cloudcosttree examples/cloudformation/finanzas-d/cdk.out/FinanzasRosa-arq-d.template.json` | $71.58 (no traffic: $69.24) |
| [`cloudformation/amplify-waf`](cloudformation/amplify-waf) | The same Amplify + WAF design as a CloudFormation template | `cloudcosttree examples/cloudformation/amplify-waf/template.json --usage examples/cloudformation/amplify-waf/usage.yaml` | $192.64 (no usage file: $24.00) |
| [`cloudformation/yaml`](cloudformation/yaml) | A template written by hand in YAML, with short tags (`!Ref`, `!Sub`, `!GetAtt`) | `cloudcosttree examples/cloudformation/yaml/template.yaml` | $144.09 |
| [`cloudformation/loops`](cloudformation/loops) | A template with `Fn::ForEach` loops, mappings and list parameters | `cloudcosttree examples/cloudformation/loops/template.yaml` | $233.34 |
| [`cloudformation/sam`](cloudformation/sam) | A SAM template: 5 `AWS::Serverless::*` resources that become 20 (functions, APIs, queues, a table, roles) | `cloudcosttree examples/cloudformation/sam/template.yaml` | $47.14 |
| [`pulumi/pulumi-demo`](pulumi/pulumi-demo) | A Pulumi program; the input is its `pulumi stack export` | `cloudcosttree examples/pulumi/pulumi-demo/stack-export.json` | $203.91 |
| [`pulumi/amplify-waf`](pulumi/amplify-waf) | The same Amplify + WAF design as a Pulumi program and its stack export | `cloudcosttree examples/pulumi/amplify-waf/stack-export.json --usage examples/pulumi/amplify-waf/usage.yaml` | $192.64 (no usage file: $24.00) |
| [`kubernetes/rendered.yaml`](kubernetes/rendered.yaml) | Rendered Kubernetes manifests (`helm template` / `kustomize build` output) | `cloudcosttree examples/kubernetes/rendered.yaml` | $75.33 |
| [`iam/serverless`](iam/serverless) | A serverless app for the IAM policy generator | `cloudcosttree iam examples/iam/serverless` | — (IAM policy, not a cost) |
| [`org-report`](org-report) | **CloudCostTree Roots.** One report for a whole organization: 5 stacks of 4 teams in 2 accounts (prod and staging), team budgets, one stack read from a saved snapshot | `cloudcosttree org report examples/org-report/cloudcosttree-org.yaml` | $3,197.90 (all 5 stacks) |
| [`best-practices`](best-practices) | Three Terraform templates to start from (serverless API, web app, static site), with the cost decisions made and explained, for dev and prod | see its README | $0.11 to $182.94 |
| [`policies/policies.yaml`](policies/policies.yaml) | A sample governance policy file (required tags, allowed instance types, a per-resource cost cap) | `cloudcosttree examples/terraform/webapp --policies examples/policies/policies.yaml` | — |

Notes:

- Terraform and Terragrunt examples try a live `terraform plan` first. With no
  AWS credentials CloudCostTree falls back to a credential-free preview, which
  is what the totals above come from.
- `org-report` writes `org-report/cloudcosttree-org-report/index.html` (a static page
  that opens offline) and `org-report.json`. Its `web-prod` stack is the
  snapshot in `org-report/snapshots/`, saved from `org-report/sources/web-prod`
  with its `usage.yaml`; the snapshot is flagged as stale 14 days after it
  was saved (`--max-snapshot-age 0` turns that off).
  `cloudcosttree org report examples/org-report/cloudcosttree-org.yaml --check`
  checks every stack's path and snapshot without pricing anything. To try
  `org init` on these examples, point it at a copy
  (`cp -R examples /tmp/ex && cloudcosttree org init /tmp/ex`): it writes
  `cloudcosttree-org.yaml` into the folder it scans.
- Each FinanzasRosa folder has a `usage-no-traffic.yaml` made with
  `cloudcosttree usage init --for <template>` and every value set to 0: pass
  it with `--usage` to see the fixed cost of the design.
- Try a what-if on any of them, e.g.
  `cloudcosttree analyze examples/terraform/webapp -t "web#2" --instance-type t3.large`.
