# Amplify Hosting behind AWS WAF (Pulumi)

The Pulumi version of [`terraform/amplify-waf`](../../terraform/amplify-waf).
[`index.ts`](index.ts) is the program; CloudCostTree reads its stack export,
[`stack-export.json`](stack-export.json), a hand-written `pulumi stack export`
with the resolved ARNs a real export carries. The web ACL association's
`resourceArn` matches the storefront app's `arn` output, which is how the
firewall fee is found.

```
cloudcosttree examples/pulumi/amplify-waf/stack-export.json                                                  # fixed cost: $24.00
cloudcosttree examples/pulumi/amplify-waf/stack-export.json --usage examples/pulumi/amplify-waf/usage.yaml     # $192.64
```

The line-by-line breakdown, and what it leaves out, is in the
[Terraform example's README](../../terraform/amplify-waf/README.md#what-it-costs).
