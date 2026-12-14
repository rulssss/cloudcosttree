# Marketing site and web app frontend, production: S3 origin behind
# CloudFront. Example for `cloudcosttree org report` -- never applied.
#
# This stack is in the org report as a SAVED SNAPSHOT
# (../../snapshots/web-prod.json), the way a team that saves its own
# snapshot in CI would share it. Regenerate it from this folder with:
#   cloudcosttree history save web-prod examples/org-report/sources/web-prod
#   cloudcosttree history export web-prod examples/org-report/snapshots/web-prod.json

provider "aws" {
  region = "us-east-1"
  default_tags {
    tags = {
      team        = "web"
      environment = "prod"
      service     = "website"
    }
  }
}

resource "aws_s3_bucket" "site" {
  bucket = "acme-website-prod"
}

resource "aws_cloudfront_distribution" "site" {
  enabled             = true
  default_root_object = "index.html"

  origin {
    domain_name = aws_s3_bucket.site.bucket_regional_domain_name
    origin_id   = "site"
  }

  default_cache_behavior {
    target_origin_id       = "site"
    viewer_protocol_policy = "redirect-to-https"
    allowed_methods        = ["GET", "HEAD"]
    cached_methods         = ["GET", "HEAD"]
  }

  restrictions {
    geo_restriction {
      restriction_type = "none"
    }
  }

  viewer_certificate {
    cloudfront_default_certificate = true
  }
}

resource "aws_lambda_function" "ssr" {
  function_name = "website-ssr"
  role          = "arn:aws:iam::111122223333:role/website-ssr"
  handler       = "index.handler"
  runtime       = "nodejs20.x"
  filename      = "ssr.zip"
  memory_size   = 512
}
