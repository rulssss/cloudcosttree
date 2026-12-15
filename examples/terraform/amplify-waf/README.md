# Amplify Hosting behind AWS WAF

Two Amplify apps in one account:

- **storefront**: a Next.js SSR site (`platform = "WEB_COMPUTE"`) that builds on
  the `LARGE_16GB` instance (`job_config`), protected by a WAFv2 web ACL with
  three AWS managed rule groups and a per-IP rate limit.
- **docs**: a static site on the default `STANDARD_8GB` build instance, with no
  WAF, for comparison.

The same design is in [CloudFormation](../../cloudformation/amplify-waf) and
[Pulumi](../../pulumi/amplify-waf), and all three price the same.

```
cloudcosttree examples/terraform/amplify-waf                                                 # fixed cost only
cloudcosttree examples/terraform/amplify-waf --usage examples/terraform/amplify-waf/usage.yaml
```

No AWS account needed (see the note on credentials in [examples/README.md](../../README.md)).

## What it costs

With [`usage.yaml`](usage.yaml), us-east-1 rates from the AWS Price List:

| Resource | Line | Monthly |
|---|---|---|
| storefront (Amplify app) | 1,200 build minutes × $0.025 (Large 16 GB) | $30.00 |
| | 5 GB stored × $0.023 | $0.12 |
| | 300 GB served × $0.15 | $45.00 |
| | 20M SSR requests × $0.30 per million | $6.00 |
| | 400 GB-hours of SSR compute × $0.20 | $80.00 |
| | firewall fee: a web ACL is attached | $15.00 |
| | **app total** | **$176.12** |
| storefront (WAF web ACL) | $5.00 per web ACL + 4 rules × $1.00 | $9.00 |
| docs (Amplify app) | 150 build minutes × $0.01 (Standard) + 1 GB stored × $0.023 + 40 GB served × $0.15 | $7.52 |
| branches, web ACL association | no charge of their own | $0.00 |
| **Total** | | **$192.64** |

Without a usage file the total is **$24.00**: what this design costs before
anyone visits it. That is the $15.00 firewall fee plus the $9.00 web ACL.
Amplify's other charges are all usage, so with no volumes declared the docs
app is $0.00.

## What to notice

- **The build size changes the build-minute rate.** The same 1,200 minutes
  cost $12.00 on Standard, $30.00 on Large 16 GB and $120.00 on XLarge 72 GB.
  Unset is AWS's Standard default.
- **Attaching WAF to Amplify costs more than the web ACL.** Amplify charges
  its own $15.00 per app per month for the firewall, on top of AWS WAF's $5.00
  per web ACL and $1.00 per rule. CloudCostTree finds the link from the
  `aws_wafv2_web_acl_association` whose `resource_arn` is the app's ARN.
- **AWS WAF's request charge is not included yet.** AWS WAF also bills per
  request the web ACL inspects: $0.60 per million in us-east-1 for a web ACL
  of up to 1,500 WCUs, more above that or with larger request-body
  inspection. This example's total leaves it out.

Prices move when AWS changes them (`cloudcosttree update-prices`), so treat
the figures as a sanity check, not a contract.
