// Amplify Hosting behind AWS WAF: the Pulumi version of
// examples/terraform/amplify-waf/main.tf (same apps, same web ACL).
// CloudCostTree reads the stack export, not this program: stack-export.json
// is a hand-written `pulumi stack export` of it, with the resolved ARNs a
// real export carries, so it prices with no AWS account and no Pulumi login.
import * as aws from "@pulumi/aws";

// A web ACL for Amplify uses the CLOUDFRONT scope, which lives in us-east-1:
// run this stack with `pulumi config set aws:region us-east-1`.
const tags = { team: "web", environment: "prod" };

// --- storefront: Next.js SSR, large builds, WAF ------------------------------

const storefront = new aws.amplify.App("storefront", {
  name: "storefront",
  repository: "https://github.com/example-org/storefront",
  platform: "WEB_COMPUTE",
  // The Next.js build needs more than the 8 GiB of the standard instance.
  jobConfig: { buildComputeType: "LARGE_16GB" },
  environmentVariables: { NEXT_PUBLIC_API_URL: "https://api.example.com" },
  tags,
});

new aws.amplify.Branch("storefront-main", {
  appId: storefront.id,
  branchName: "main",
  stage: "PRODUCTION",
  framework: "Next.js - SSR",
});

const managedRule = (name: string, priority: number, group: string) => ({
  name,
  priority,
  overrideAction: { none: {} },
  statement: { managedRuleGroupStatement: { vendorName: "AWS", name: group } },
  visibilityConfig: { cloudwatchMetricsEnabled: true, metricName: name, sampledRequestsEnabled: true },
});

const storefrontWaf = new aws.wafv2.WebAcl("storefront-waf", {
  name: "storefront",
  scope: "CLOUDFRONT",
  defaultAction: { allow: {} },
  rules: [
    managedRule("aws-common", 1, "AWSManagedRulesCommonRuleSet"),
    managedRule("aws-known-bad-inputs", 2, "AWSManagedRulesKnownBadInputsRuleSet"),
    managedRule("aws-ip-reputation", 3, "AWSManagedRulesAmazonIpReputationList"),
    {
      // At most 2,000 requests per 5 minutes from one IP.
      name: "rate-limit-per-ip",
      priority: 4,
      action: { block: {} },
      statement: { rateBasedStatement: { limit: 2000, aggregateKeyType: "IP" } },
      visibilityConfig: { cloudwatchMetricsEnabled: true, metricName: "rate-limit-per-ip", sampledRequestsEnabled: true },
    },
  ],
  visibilityConfig: { cloudwatchMetricsEnabled: true, metricName: "storefront", sampledRequestsEnabled: true },
  tags,
});

// Attaching the web ACL to the app is what turns on Amplify's firewall fee.
new aws.wafv2.WebAclAssociation("storefront-waf-association", {
  resourceArn: storefront.arn,
  webAclArn: storefrontWaf.arn,
});

// --- docs: static site, standard builds, no WAF -------------------------------

const docs = new aws.amplify.App("docs", {
  name: "docs",
  repository: "https://github.com/example-org/docs",
  platform: "WEB",
  customRules: [{ source: "/<*>", target: "/index.html", status: "404-200" }],
  tags,
});

new aws.amplify.Branch("docs-main", {
  appId: docs.id,
  branchName: "main",
  stage: "PRODUCTION",
});
