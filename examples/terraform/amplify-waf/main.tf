# Amplify Hosting behind AWS WAF.
#
# Two Amplify apps in one account:
#   - storefront: a Next.js SSR site (platform WEB_COMPUTE) built on the
#     LARGE_16GB build instance, protected by a WAFv2 web ACL. Amplify bills
#     a monthly firewall fee per app with a web ACL attached, on top of AWS
#     WAF's own web ACL and rule charges.
#   - docs: a static site on the default STANDARD_8GB build instance, no WAF,
#     for comparison.
#
# Price it (no AWS account needed):
#   cloudcosttree examples/terraform/amplify-waf --usage examples/terraform/amplify-waf/usage.yaml

terraform {
  required_providers {
    aws = { source = "hashicorp/aws", version = "~> 6.0" }
  }
}

# A web ACL for Amplify uses the CLOUDFRONT scope, which lives in us-east-1.
provider "aws" {
  region = "us-east-1"
}

# --- storefront: Next.js SSR, large builds, WAF ------------------------------

resource "aws_amplify_app" "storefront" {
  name       = "storefront"
  repository = "https://github.com/example-org/storefront"
  platform   = "WEB_COMPUTE"

  # The Next.js build needs more than the 8 GiB of the standard instance.
  job_config {
    build_compute_type = "LARGE_16GB"
  }

  environment_variables = {
    NEXT_PUBLIC_API_URL = "https://api.example.com"
  }

  tags = {
    team        = "web"
    environment = "prod"
  }
}

resource "aws_amplify_branch" "storefront_main" {
  app_id      = aws_amplify_app.storefront.id
  branch_name = "main"
  stage       = "PRODUCTION"
  framework   = "Next.js - SSR"
}

resource "aws_wafv2_web_acl" "storefront" {
  name  = "storefront"
  scope = "CLOUDFRONT"

  default_action {
    allow {}
  }

  rule {
    name     = "aws-common"
    priority = 1
    override_action {
      none {}
    }
    statement {
      managed_rule_group_statement {
        vendor_name = "AWS"
        name        = "AWSManagedRulesCommonRuleSet"
      }
    }
    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "aws-common"
      sampled_requests_enabled   = true
    }
  }

  rule {
    name     = "aws-known-bad-inputs"
    priority = 2
    override_action {
      none {}
    }
    statement {
      managed_rule_group_statement {
        vendor_name = "AWS"
        name        = "AWSManagedRulesKnownBadInputsRuleSet"
      }
    }
    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "aws-known-bad-inputs"
      sampled_requests_enabled   = true
    }
  }

  rule {
    name     = "aws-ip-reputation"
    priority = 3
    override_action {
      none {}
    }
    statement {
      managed_rule_group_statement {
        vendor_name = "AWS"
        name        = "AWSManagedRulesAmazonIpReputationList"
      }
    }
    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "aws-ip-reputation"
      sampled_requests_enabled   = true
    }
  }

  # At most 2,000 requests per 5 minutes from one IP.
  rule {
    name     = "rate-limit-per-ip"
    priority = 4
    action {
      block {}
    }
    statement {
      rate_based_statement {
        limit              = 2000
        aggregate_key_type = "IP"
      }
    }
    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "rate-limit-per-ip"
      sampled_requests_enabled   = true
    }
  }

  visibility_config {
    cloudwatch_metrics_enabled = true
    metric_name                = "storefront"
    sampled_requests_enabled   = true
  }

  tags = {
    team        = "web"
    environment = "prod"
  }
}

# Attaching the web ACL to the app is what turns on Amplify's firewall fee.
resource "aws_wafv2_web_acl_association" "storefront" {
  resource_arn = aws_amplify_app.storefront.arn
  web_acl_arn  = aws_wafv2_web_acl.storefront.arn
}

# --- docs: static site, standard builds, no WAF -------------------------------

resource "aws_amplify_app" "docs" {
  name       = "docs"
  repository = "https://github.com/example-org/docs"
  platform   = "WEB"

  custom_rule {
    source = "/<*>"
    target = "/index.html"
    status = "404-200"
  }

  tags = {
    team        = "web"
    environment = "prod"
  }
}

resource "aws_amplify_branch" "docs_main" {
  app_id      = aws_amplify_app.docs.id
  branch_name = "main"
  stage       = "PRODUCTION"
}
