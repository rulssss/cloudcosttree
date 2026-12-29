terraform {
  required_version = ">= 1.5"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.75"
    }
  }
}

provider "aws" {
  region = var.region
  # Tags on every resource: Cost Explorer can only split the bill by tags the
  # resources have (activate them as cost allocation tags in Billing).
  default_tags {
    tags = {
      Project     = var.name
      Environment = var.environment
      Owner       = var.owner
    }
  }
}

variable "name" {
  type        = string
  default     = "docs-site"
  description = "Prefix of every resource name."
}

variable "environment" {
  type        = string
  default     = "dev"
  description = "dev or prod: decides the sizes and what is kept for how long."
  validation {
    condition     = contains(["dev", "prod"], var.environment)
    error_message = "environment must be dev or prod."
  }
}

variable "owner" {
  type        = string
  default     = "platform-team"
  description = "Who answers for the cost."
}

variable "region" {
  type    = string
  default = "us-east-1"
}

variable "budget_email" {
  type        = string
  default     = ""
  description = "Gets an email when the month is forecast to pass the budget. Empty creates no budget."
}

locals {
  id = "${var.name}-${var.environment}"
  size = {
    dev  = { old_version_days = 7, budget_usd = "5" }
    prod = { old_version_days = 30, budget_usd = "50" }
  }[var.environment]
}

# --- Files ------------------------------------------------------------------

# A bucket name is unique across AWS: the prefix gets a random suffix.
resource "aws_s3_bucket" "site" {
  bucket_prefix = "${local.id}-"
}

# Private: only CloudFront reads it, so no one downloads from S3 at the
# internet rate.
resource "aws_s3_bucket_public_access_block" "site" {
  bucket                  = aws_s3_bucket.site.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_versioning" "site" {
  bucket = aws_s3_bucket.site.id
  versioning_configuration {
    status = "Enabled"
  }
}

# With versioning, every deploy leaves the old files behind, and they are billed
# like the current ones. Same for uploads that never finished.
resource "aws_s3_bucket_lifecycle_configuration" "site" {
  bucket = aws_s3_bucket.site.id
  rule {
    id     = "clean-up"
    status = "Enabled"
    filter {}
    noncurrent_version_expiration {
      noncurrent_days = local.size.old_version_days
    }
    abort_incomplete_multipart_upload {
      days_after_initiation = 7
    }
  }
  depends_on = [aws_s3_bucket_versioning.site]
}

resource "aws_s3_bucket_policy" "site" {
  bucket = aws_s3_bucket.site.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "s3:GetObject"
      Resource  = "${aws_s3_bucket.site.arn}/*"
      Principal = { Service = "cloudfront.amazonaws.com" }
      Condition = { StringEquals = { "AWS:SourceArn" = aws_cloudfront_distribution.site.arn } }
    }]
  })
}

# --- CDN --------------------------------------------------------------------

resource "aws_cloudfront_origin_access_control" "site" {
  name                              = local.id
  origin_access_control_origin_type = "s3"
  signing_behavior                  = "always"
  signing_protocol                  = "sigv4"
}

resource "aws_cloudfront_distribution" "site" {
  enabled             = true
  comment             = local.id
  default_root_object = "index.html"
  http_version        = "http2and3"

  # Only the edge locations of North America and Europe, the cheapest ones.
  # Visitors elsewhere still get the site, from farther away.
  price_class = "PriceClass_100"

  origin {
    origin_id                = "s3"
    domain_name              = aws_s3_bucket.site.bucket_regional_domain_name
    origin_access_control_id = aws_cloudfront_origin_access_control.site.id
  }

  default_cache_behavior {
    target_origin_id       = "s3"
    viewer_protocol_policy = "redirect-to-https"
    allowed_methods        = ["GET", "HEAD"]
    cached_methods         = ["GET", "HEAD"]

    # Fewer GB out: that is what CloudFront bills most for.
    compress = true

    # AWS's CachingOptimized policy: it ignores cookies and query strings, so
    # each file is cached once.
    cache_policy_id = "658327ea-f89d-4fab-a63d-7e88639e58f6"
  }

  restrictions {
    geo_restriction {
      restriction_type = "none"
    }
  }

  # For your own domain: aliases and an ACM certificate (free) in us-east-1.
  viewer_certificate {
    cloudfront_default_certificate = true
  }
}

# --- Budget -----------------------------------------------------------------

# An alert, not a limit: AWS keeps running and billing past it. The Project tag
# must be active as a cost allocation tag for the filter to match.
resource "aws_budgets_budget" "monthly" {
  count        = var.budget_email == "" ? 0 : 1
  name         = "${local.id}-monthly"
  budget_type  = "COST"
  limit_amount = local.size.budget_usd
  limit_unit   = "USD"
  time_unit    = "MONTHLY"

  cost_filter {
    name   = "TagKeyValue"
    values = [format("user:Project$%s", var.name)]
  }

  notification {
    comparison_operator        = "GREATER_THAN"
    threshold                  = 100
    threshold_type             = "PERCENTAGE"
    notification_type          = "FORECASTED"
    subscriber_email_addresses = [var.budget_email]
  }
}

output "bucket" {
  value = aws_s3_bucket.site.bucket
}

output "url" {
  value = "https://${aws_cloudfront_distribution.site.domain_name}"
}
