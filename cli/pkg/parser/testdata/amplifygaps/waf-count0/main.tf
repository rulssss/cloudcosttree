provider "aws" {
  region                      = "us-east-1"
  access_key                  = "mock"
  secret_key                  = "mock"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

resource "aws_wafv2_web_acl" "acl" {
  name  = "acl"
  scope = "REGIONAL"
  default_action {
    allow {}
  }
  visibility_config {
    cloudwatch_metrics_enabled = false
    metric_name                = "acl"
    sampled_requests_enabled   = false
  }
}

variable "waf" {
  type    = bool
  default = false
}

resource "aws_amplify_app" "site" {
  name = "site"
}

resource "aws_wafv2_web_acl_association" "wa" {
  count        = var.waf ? 1 : 0
  resource_arn = aws_amplify_app.site.arn
  web_acl_arn  = aws_wafv2_web_acl.acl.arn
}
