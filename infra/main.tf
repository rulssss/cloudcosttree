# Example infrastructure for CloudCostTree's own pull request cost comments.
#
# A typical small production web shop on AWS: a VPC with public and private
# subnets, an Application Load Balancer in front of an Auto Scaling group,
# PostgreSQL on RDS, Redis for sessions and caching, and S3 + CloudFront for
# static assets. Nothing here is ever deployed: CloudCostTree only reads it
# (a `terraform plan` with placeholder credentials) to price it.
#
# Pull requests that change this directory get an automatic cost comment
# from .github/workflows/cloudcosttree.yml.

terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}

provider "aws" {
  region = "us-east-1"

  # Placeholder credentials: CloudCostTree never needs a real AWS account.
  access_key                  = "example"
  secret_key                  = "example"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_region_validation      = true
  skip_metadata_api_check     = true
}

locals {
  name = "shop"
  azs  = ["us-east-1a", "us-east-1b"]

  tags = {
    Project     = "shop"
    Environment = "production"
    ManagedBy   = "terraform"
  }
}
