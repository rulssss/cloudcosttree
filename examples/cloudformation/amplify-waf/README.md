# Amplify Hosting behind AWS WAF (CloudFormation)

The CloudFormation version of [`terraform/amplify-waf`](../../terraform/amplify-waf):
a Next.js SSR storefront on `LARGE_16GB` builds (`JobConfig`) with a WAFv2 web
ACL attached through `AWS::WAFv2::WebACLAssociation` (`ResourceArn` is
`Fn::GetAtt [Storefront, Arn]`; a `Ref` to the app works too), and a static docs
site with neither.

```
cloudcosttree examples/cloudformation/amplify-waf/template.json                                                       # fixed cost: $24.00
cloudcosttree examples/cloudformation/amplify-waf/template.json --usage examples/cloudformation/amplify-waf/usage.yaml  # $192.64
```

The line-by-line breakdown, and what it leaves out, is in the
[Terraform example's README](../../terraform/amplify-waf/README.md#what-it-costs).
