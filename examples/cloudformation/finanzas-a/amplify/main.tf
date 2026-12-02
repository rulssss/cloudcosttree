# FinanzasRosa, model A: the Amplify Hosting app for the SPA (React + Vite).
# It lives outside the CDK stack (created before `cdk deploy`, because the
# API's CORS needs its URL), so it is priced on its own:
#   cloudcosttree examples/cloudformation/finanzas-a/amplify

terraform {
  required_providers {
    aws = { source = "hashicorp/aws", version = "~> 5.0" }
  }
}

provider "aws" {
  region = "us-east-1"
}

resource "aws_amplify_app" "spa" {
  name     = "finanzas-arq-a"
  platform = "WEB"

  custom_rule {
    source = "/<*>"
    target = "/index.html"
    status = "404-200"
  }
}

resource "aws_amplify_branch" "main" {
  app_id      = aws_amplify_app.spa.id
  branch_name = "main"
  stage       = "PRODUCTION"
}
